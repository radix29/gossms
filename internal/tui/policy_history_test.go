package tui

import (
	"database/sql/driver"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
)

const (
	policyHistoryRead = "FROM   msdb.dbo.syspolicy_policy_execution_history h"
	policyTargetsRead = "FROM   msdb.dbo.syspolicy_policy_execution_history_details d"
)

// evaluatedXML is a result as the server stores it: AutoClose was False where
// True was expected.
const evaluatedXML = `<Operator><TypeClass>Bool</TypeClass><OpType>EQ</OpType><ResultObjType>System.Boolean</ResultObjType><ResultValue>False</ResultValue><Count>2</Count>` +
	`<Attribute><TypeClass>Bool</TypeClass><Name>AutoClose</Name><ResultObjType>System.Boolean</ResultObjType><ResultValue>False</ResultValue></Attribute>` +
	`<Function><TypeClass>Bool</TypeClass><FunctionType>True</FunctionType><ReturnType>Bool</ReturnType><ResultObjType>System.Boolean</ResultObjType><ResultValue>True</ResultValue><Count>0</Count></Function></Operator>`

func historyAt(minute int) time.Time { return policyCreated.Add(time.Duration(minute) * time.Minute) }

// testPolicyHistory is an evaluation still running, a failed one stopped by an
// error, and a finished one of a policy since deleted.
func testPolicyHistory() []*gosmo.PolicyExecution {
	return []*gosmo.PolicyExecution{
		{ID: 9, PolicyName: "running", StartDate: historyAt(9)},
		{ID: 8, PolicyName: "broken", StartDate: historyAt(8), EndDate: historyAt(8), ExceptionMessage: "no login", Exception: "System.Exception: no login"},
		{ID: 7, StartDate: historyAt(7), EndDate: historyAt(7), Succeeded: true},
	}
}

func TestPolicyHistoryRows(t *testing.T) {
	const target = `SQLSERVER:\SQL\host\DEFAULT\Databases\Sales`
	targets := []*gosmo.PolicyExecutionDetail{
		{ID: 3, ExecutionID: 7, ExecutionDate: historyAt(20), Target: target, ResultDetail: evaluatedXML},
		{ID: 2, ExecutionID: 7, ExecutionDate: historyAt(6), Target: "Server", Succeeded: true, ResultDetail: "<broken"},
	}
	rows := policyHistoryRows(testPolicyHistory(), targets, false)
	want := [][]string{
		{"Failed", "(deleted)", `Databases\Sales`, "", "@AutoClose = True: is False"},
		{"Not finished", "running", "", "", ""},
		{"Failed", "broken", "", "no login", ""},
		{"Passed", "(deleted)", "Server", "", ""},
	}
	if len(rows) != len(want) {
		t.Fatalf("%d rows, want %d", len(rows), len(want))
	}
	for i, r := range rows {
		if !slices.Equal(r.cells[1:], want[i]) {
			t.Errorf("row %d = %q, want %q", i, r.cells[1:], want[i])
		}
	}

	details := func(r policyHistoryRow) string { return strings.Join(r.lines(200), "\n") }
	for i, wants := range [][]string{
		{target, "Failed: @AutoClose = True — actual False, compared with True", "Run "},
		{"(not finished)"},
		{"no login", "System.Exception"},
		{"Recorded result", "<broken"},
	} {
		for _, w := range wants {
			if got := details(rows[i]); !strings.Contains(got, w) {
				t.Errorf("row %d details lack %q:\n%s", i, w, got)
			}
		}
	}
	if got := (policyHistoryRow{}).lines(80); got != nil {
		t.Errorf("no row has details %q", got)
	}

	// The target results read were cut off at evaluation 8, so 7's may exist
	// unread: it must not be listed as having none.
	cut := policyHistoryRows(testPolicyHistory(), []*gosmo.PolicyExecutionDetail{{ExecutionID: 8, ExecutionDate: historyAt(8)}}, true)
	for _, r := range cut {
		if r.evaluation != nil && r.evaluation.ID == 7 {
			t.Error("an evaluation older than the targets read is listed as having none")
		}
	}
	if len(cut) != 2 {
		t.Errorf("%d rows, want the running evaluation and the target", len(cut))
	}
}

func TestPolicyTargetText(t *testing.T) {
	for in, want := range map[string]string{
		`SQLSERVER:\SQL\h\DEFAULT\Databases\a\Tables\dbo.t`: `Databases\a\Tables\dbo.t`,
		`SQLSERVER:\SQL\h\DEFAULT`:                          `SQLSERVER:\SQL\h\DEFAULT`,
		`Server[@Name='h']/Database[@Name='a\b\c\d\e\f']`:   `Server[@Name='h']/Database[@Name='a\b\c\d\e\f']`,
	} {
		if got := policyTargetText(in); got != want {
			t.Errorf("%s = %s, want %s", in, got, want)
		}
	}
}

func policyHistoryResponses() []fakeResponse {
	return []fakeResponse{
		{match: policyHistoryRead, cols: 8, rows: [][]driver.Value{
			{int64(7), int64(21), "no_xp", historyAt(7), historyAt(7), false, "", ""},
		}},
		{match: policyTargetsRead, cols: 10, rows: [][]driver.Value{
			{int64(2), int64(7), int64(21), "no_xp", `SQLSERVER:\SQL\h\DEFAULT\Databases\a`, historyAt(7), false, evaluatedXML, "", ""},
			{int64(1), int64(7), int64(21), "no_xp", `SQLSERVER:\SQL\h\DEFAULT\Databases\b`, historyAt(7), true, "", "", ""},
		}},
		policyRows(),
	}
}

func sentText(inst *gFake) string {
	var out []string
	for _, q := range inst.Queries() {
		out = append(out, q.Text)
	}
	return strings.Join(out, "\n")
}

func TestPolicyHistoryPanel(t *testing.T) {
	a := newTestApp()
	sc, inst := newGConn(t, policyHistoryResponses()...)
	a.connections = append(a.connections, sc)
	a.showPolicyHistoryFor(sc, "no_xp")
	waitAndDrain(t, a)
	p, ok := a.panels.ActivePanel().(*PolicyHistoryPanel)
	if !ok {
		t.Fatalf("active panel is %T", a.panels.ActivePanel())
	}
	if len(p.shown) != 2 || p.busy || !strings.Contains(p.Grid.Status(), "no_xp — 2 results") {
		t.Fatalf("%d rows, busy %v, status %q", len(p.shown), p.busy, p.Grid.Status())
	}
	queries := sentText(inst)
	if !strings.Contains(queries, "h.policy_id = @p1") || strings.Contains(queries, "result = 0") {
		t.Errorf("one policy, any result, was read with\n%s", queries)
	}

	p.filter.SetValue(`databases\B`)
	p.applyFilter()
	if len(p.shown) != 1 || !strings.Contains(p.Grid.Status(), "1 of 2") {
		t.Errorf("filter keeps %d, status %q", len(p.shown), p.Grid.Status())
	}
	p.SetBounds(0, 0, 160, 40)
	p.SetFieldFocused(true)
	if !p.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0)) || len(p.shown) != 2 {
		t.Errorf("Escape left %d rows of the filtered grid", len(p.shown))
	}

	// Another policy re-points the same panel, and the failures are the server's
	// to pick.
	p.failedOnly = true
	a.showPolicyHistoryFor(sc, "")
	waitAndDrain(t, a)
	if a.panels.ActivePanel() != p || p.policy != "" {
		t.Error("a second View History did not re-point the panel")
	}
	q := inst.Queries()
	if last := q[len(q)-1].Text; !strings.Contains(last, "d.result = 0") || strings.Contains(last, "policy_id = @p") {
		t.Errorf("failures of every policy were read with\n%s", last)
	}

	// A policy dropped since the tree listed it.
	p.ShowPolicy("gone")
	waitAndDrain(t, a)
	if len(p.shown) != 0 || p.busy {
		t.Errorf("a missing policy shows %d rows, busy %v", len(p.shown), p.busy)
	}
	if !slices.Contains(p.policies, "no_xp") {
		t.Errorf("the selector lost its policies: %q", p.policies)
	}
}

// Export writes the rows the filter keeps.
func TestPolicyHistoryExport(t *testing.T) {
	a := newTestApp()
	p := NewPolicyHistoryPanel(a, nil, "")
	p.entries = policyHistoryRows(testPolicyHistory(), nil, false)
	p.filter.SetValue("broken")
	p.applyFilter()
	lines := strings.Split(strings.TrimSpace(p.exportText()), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "Date\tResult") || !strings.Contains(lines[1], "no login") {
		t.Errorf("exported %q", lines)
	}
}
