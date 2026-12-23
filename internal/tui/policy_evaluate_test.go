package tui

import (
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
)

const evaluatedDatabasesRead = "SELECT dtb.name, ISNULL(dtb.collation_name"

// evaluationResponses is a server with one policy per outcome: no_autoclose,
// which a database violates and another meets; elsewhere, whose restriction
// leaves the server out; nowhere, whose category no database subscribes to; and
// on_tables, on a facet gosmo does not evaluate.
func evaluationResponses(t *testing.T) []fakeResponse {
	t.Helper()
	policy := func(id, condition int64, name, facet string, root, category int64) []driver.Value {
		row := policyRow(id, name, false, name == "on_tables", gosmo.PolicyOnDemand)
		row[5], row[7], row[8], row[9], row[10], row[12], row[13] = condition, facet, root, "old servers", category, int64(5), "set"
		row[16], row[18] = "Closing is slow.", "https://example.com/why"
		return row
	}
	condition := func(id int64, facet string, e gosmo.PolicyExpr) []driver.Value {
		xml, err := gosmo.FormatPolicyExpr(e)
		if err != nil {
			t.Fatal(err)
		}
		return []driver.Value{id, "c", facet, xml, "", false, int64(0), "", "sa", policyCreated, "", nil}
	}
	old := &gosmo.PolicyOperator{Op: "<", Left: &gosmo.PolicyAttribute{Name: "VersionMajor", TypeClass: "Numeric"},
		Right: &gosmo.PolicyConstant{Type: "System.Double", Value: "9"}}
	return []fakeResponse{
		{match: policyListRead, cols: 23, rows: [][]driver.Value{
			policy(1, 1, "elsewhere", "IDatabaseOptions", 2, 0),
			policy(2, 1, "no_autoclose", "IDatabaseOptions", 0, 0),
			policy(3, 1, "nowhere", "IDatabaseOptions", 0, 7),
			policy(4, 3, "on_tables", "Table", 0, 0),
		}},
		{match: policyConditionRead, cols: 12, rows: [][]driver.Value{
			condition(1, "IDatabaseOptions", policyCmp(t, "AutoClose", "=", "False")),
			condition(2, "Server", old),
			condition(3, "Table", policyCmp(t, "Name", "=", "x")),
		}},
		{match: "FROM   msdb.dbo.syspolicy_object_sets os", cols: 4, rows: [][]driver.Value{{int64(5), "set", "IDatabaseOptions", false}}},
		{match: "FROM   msdb.dbo.syspolicy_target_sets ts", cols: 10, rows: [][]driver.Value{
			{int64(5), int64(6), "Server/Database", "DATABASE", true, int64(8), "Server/Database", "Database", int64(0), ""}}},
		{match: "FROM   msdb.dbo.syspolicy_policy_categories", cols: 3, rows: [][]driver.Value{{int64(7), "cat", false}}},
		{match: "FROM   msdb.dbo.syspolicy_policy_category_subscriptions s", cols: 5},
		{match: "SELECT GETDATE()", cols: 1, rows: [][]driver.Value{{policyCreated}}},
		{match: "SELECT CONVERT(nvarchar(128), ISNULL(SERVERPROPERTY('ServerName')", cols: 3, rows: [][]driver.Value{{"srv", "Latin1_General_CI_AS", int64(17)}}},
		{match: evaluatedDatabasesRead, cols: 4, rows: [][]driver.Value{
			{"a_good", "Latin1_General_CI_AS", false, false}, {"bad", "Latin1_General_CI_AS", true, true}}},
	}
}

func waitForEvaluation(t *testing.T, a *App, p *PolicyEvaluationPanel) {
	t.Helper()
	for range 400 {
		a.drainPending()
		if !p.busy {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the evaluation did not finish")
}

func evaluationCells(rows []*policyEvaluationRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, strings.Join(r.cells(), "|"))
	}
	return out
}

func TestPolicyEvaluationPanel(t *testing.T) {
	a := newTestApp()
	sc, inst := newGConn(t, evaluationResponses(t)...)
	a.connections = append(a.connections, sc)

	// From the folder: the policies are offered, the user's chosen, none evaluated.
	a.showPolicyEvaluationFor(sc, "")
	p := a.panels.ActivePanel().(*PolicyEvaluationPanel)
	waitForEvaluation(t, a, p)
	if want := []string{"elsewhere", "no_autoclose", "nowhere"}; !slices.Equal(p.chosen, want) {
		t.Errorf("chose %q, want %q", p.chosen, want)
	}
	if len(p.entries) != 0 || strings.Contains(sentText(inst), evaluatedDatabasesRead) || !strings.Contains(p.Grid.Status(), "3 policies chosen") {
		t.Errorf("the folder evaluated: %q, status %q", evaluationCells(p.entries), p.Grid.Status())
	}
	if last := p.offered[len(p.offered)-1]; last != (offeredPolicy{"on_tables", true}) {
		t.Errorf("the system policy is not offered last: %v", p.offered)
	}

	p.chosen = append(p.chosen, "on_tables", "gone")
	p.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	waitForEvaluation(t, a, p)
	want := []string{
		"elsewhere|Does not apply||the server restriction old servers leaves this server out",
		"no_autoclose|Failed|Database bad|@AutoClose = False: is True",
		"no_autoclose|Passed|Database a_good|",
		"nowhere|No targets||nothing on the server is a target of the policy",
		"on_tables|Not supported||the facet Table is not supported",
		"gone|Error||the policy no longer exists",
	}
	if got := evaluationCells(p.shown); !slices.Equal(got, want) {
		t.Errorf("rows\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got, want := p.Grid.Status(), "1 failed, 1 error, 1 not supported, 1 does not apply, 1 no targets, 1 passed"; got != want {
		t.Errorf("status %q, want %q", got, want)
	}
	if len(inst.Statements()) != 0 {
		t.Errorf("evaluating wrote %q", inst.Statements())
	}
	details := strings.Join(p.shown[1].lines(200), "\n")
	for _, w := range []string{"Failed: @AutoClose = False — actual True, compared with False", "Closing is slow.", "https://example.com/why"} {
		if !strings.Contains(details, w) {
			t.Errorf("details lack %q:\n%s", w, details)
		}
	}

	// Filtering keeps the selected target selected.
	p.Grid.SetSelectedRow(3)
	p.notPassedOnly = true
	p.applyFilter()
	if len(p.shown) != 5 || p.selected() == nil || p.selected().name != "nowhere" || !strings.HasPrefix(p.Grid.Status(), "5 of 6 shown") {
		t.Errorf("not passed: %q, selected %v, status %q", evaluationCells(p.shown), p.selected(), p.Grid.Status())
	}
	if lines := strings.Split(strings.TrimSpace(p.exportText()), "\n"); len(lines) != 6 {
		t.Errorf("exported %q", lines)
	}

	// A column fits rows past those the grid samples, unless the user sized it.
	many := slices.Repeat([]*policyEvaluationRow{{name: "p", outcome: policyPassed}}, 300)
	p.entries = append(many, &policyEvaluationRow{name: "p", outcome: policyNotSupported})
	p.notPassedOnly = false
	p.applyFilter()
	if w := p.Grid.ColumnWidth(1); w < len(policyNotSupported) {
		t.Errorf("the Result column is %d wide", w)
	}
	p.Grid.SetColumnWidth(1, 9)
	p.applyFilter()
	if w := p.Grid.ColumnWidth(1); w != 9 {
		t.Errorf("a rebuild changed the width the user set to %d", w)
	}

	// Evaluate on one policy re-points the same panel.
	a.showPolicyEvaluationFor(sc, "no_autoclose")
	waitForEvaluation(t, a, p)
	if a.panels.ActivePanel() != p || len(p.entries) != 2 {
		t.Errorf("a second Evaluate: %q", evaluationCells(p.entries))
	}
}

// Stop keeps what was found, says so, and takes nothing more from the run.
func TestPolicyEvaluationStop(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t, evaluationResponses(t)...)
	a.connections = append(a.connections, sc)
	p := NewPolicyEvaluationPanel(a, sc)
	a.panels.AddPanel(p)
	if !p.toolDisabled(peToolEvaluate) || !p.toolDisabled(peToolStop) {
		t.Error("Evaluate or Stop is offered with nothing chosen or running")
	}
	p.EvaluatePolicy("no_autoclose")
	if !p.toolDisabled(peToolEvaluate) || p.toolDisabled(peToolStop) {
		t.Error("a run offers Evaluate, or no Stop")
	}
	p.Stop()
	waitAndDrain(t, a)
	if p.busy || len(p.entries) != 0 || p.Grid.Status() != "Evaluation stopped" {
		t.Errorf("stopped: busy %v, %q, status %q", p.busy, evaluationCells(p.entries), p.Grid.Status())
	}
	p.Evaluate()
	waitForEvaluation(t, a, p)
	if len(p.entries) != 2 || p.note != "" {
		t.Errorf("after a stop: %q, note %q", evaluationCells(p.entries), p.note)
	}
}

// A disconnect ends the run in flight, keeps what it found and says so: the
// panel stayed on "Evaluating..." until Stop.
func TestPolicyEvaluationDisconnect(t *testing.T) {
	for _, tc := range []struct {
		name, held string
		run        func(*PolicyEvaluationPanel)
		rows       []string
		status     string
	}{
		{"evaluating", evaluatedDatabasesRead, (*PolicyEvaluationPanel).Evaluate,
			[]string{"elsewhere|Does not apply||the server restriction old servers leaves this server out"},
			"1 does not apply — stopped by the disconnect"},
		{"reading the policies to evaluate", policyListRead, (*PolicyEvaluationPanel).Evaluate, nil, "Evaluation stopped by the disconnect"},
		{"listing", policyListRead, (*PolicyEvaluationPanel).ChoosePolicies, nil, "Evaluation stopped by the disconnect"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			responses := evaluationResponses(t)
			i := slices.IndexFunc(responses, func(r fakeResponse) bool { return r.match == tc.held })
			responses[i].block = make(chan struct{}) // never released: only the disconnect ends the read
			sc, inst := newGConn(t, responses...)
			a.connections = append(a.connections, sc)
			p := NewPolicyEvaluationPanel(a, sc)
			a.panels.AddPanel(p)
			p.chosen = []string{"elsewhere", "no_autoclose", "nowhere"}
			tc.run(p)
			for range 400 {
				if len(inst.Reads(tc.held)) > 0 {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			if len(inst.Reads(tc.held)) == 0 || !p.busy {
				t.Fatalf("no read in flight to disconnect: busy %v", p.busy)
			}

			a.disconnect(sc)
			waitForEvaluation(t, a, p)
			if got := evaluationCells(p.shown); !slices.Equal(got, tc.rows) {
				t.Errorf("rows %q, want %q", got, tc.rows)
			}
			if got := p.Grid.Status(); got != tc.status {
				t.Errorf("status %q, want %q", got, tc.status)
			}
			if !p.toolDisabled(peToolStop) {
				t.Error("Stop is still offered")
			}
		})
	}
}

// A target that could not be read is an error, not a violation.
func TestPolicyEvaluationErrorRow(t *testing.T) {
	r := &policyEvaluationRow{name: "p", outcome: policyError, message: "denied",
		target: &gosmo.PolicyTargetResult{Object: "Table", Database: "d", Schema: "s", Name: "t", Err: errors.New("denied")}}
	if got := strings.Join(r.cells(), "|"); got != "p|Error|Table d.s.t|denied" {
		t.Errorf("cells %q", got)
	}
	var none *policyEvaluationRow
	if none.lines(80) != nil {
		t.Error("no row has details")
	}
}
