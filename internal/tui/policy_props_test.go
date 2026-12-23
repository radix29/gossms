package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

const (
	policyObjectSetRead = "FROM   msdb.dbo.syspolicy_object_sets os"
	policyTargetSetRead = "FROM   msdb.dbo.syspolicy_target_sets ts"
	policyCategoryRead  = "FROM   msdb.dbo.syspolicy_policy_categories"
	scheduleRead        = "FROM   msdb.dbo.sysschedules sch"
)

// policyTestConditions are conditions of every kind a policy can use.
func policyTestConditions(t *testing.T) fakeResponse {
	t.Helper()
	row := func(id int64, name, facet string, e gosmo.PolicyExpr, system bool) []driver.Value {
		xml, err := gosmo.FormatPolicyExpr(e)
		if err != nil {
			t.Fatal(err)
		}
		return []driver.Value{id, name, facet, xml, "", system, int64(0), "", "sa", policyCreated, "", nil}
	}
	name := policyCmp(t, "Name", "=", "sales")
	id := policyCmp(t, "ID", "=", "5")
	in := &gosmo.PolicyOperator{Op: "IN", Left: name.(*gosmo.PolicyOperator).Left,
		Right: &gosmo.PolicyFunction{Name: "Array", Args: []gosmo.PolicyExpr{policyString("a")}}}
	return fakeResponse{match: policyConditionRead, cols: 12, rows: [][]driver.Value{
		row(1, "sys_db", "Database", name, true),
		row(2, "sys_server", "Server", name, true),
		row(30, "autoclose_off", "IDatabaseOptions", policyCmp(t, "AutoClose", "=", "False"), false),
		row(31, "big_table", "Table", name, false),
		row(32, "db_by_id", "Database", id, false),
		row(33, "db_in", "Database", in, false),
		row(34, "db_sales", "Database", name, false),
		row(35, "multi", "IMultipartNameFacet", name, false),
		row(36, "prod_server", "Server", name, false),
	}}
}

func policySchedules() fakeResponse {
	return fakeResponse{match: scheduleRead, cols: 17, rows: [][]driver.Value{
		scheduleRow(3, "Daily", 4, 1, 0, "sa"), scheduleRow(4, "Daily", 4, 1, 0, "sa"), scheduleRow(5, "Weekly", 8, 1, 1, "sa"),
	}}
}

// noObjectSets answers the read that picks a free name for an object set.
var noObjectSets = fakeResponse{match: "SELECT object_set_name", cols: 1}

const (
	policySched3 = "00000000-0000-0000-0000-000000000003"
	policySched5 = "00000000-0000-0000-0000-000000000005"
)

func policyCategories() fakeResponse {
	return fakeResponse{match: policyCategoryRead, cols: 3, rows: [][]driver.Value{{int64(1), "Naming", true}, {int64(2), "Safety", false}}}
}

// storedPolicy is the policy the Properties tests open: autoclose_off on every
// database, as mode, with its texts.
func storedPolicy(mode gosmo.PolicyEvaluationMode, enabled, system bool, schedule, root string) fakeResponse {
	return fakeResponse{match: policyListRead, cols: 23, rows: [][]driver.Value{{int64(20), "pol", enabled, system, int64(mode),
		int64(30), "autoclose_off", "IDatabaseOptions", int64(0), root, int64(1), "Naming", int64(7), "pol_ObjectSet",
		schedule, "", "old text", "help", "http://example.com", "sa", policyCreated, "", nil}}}
}

func policyTargetSets(levelCondition string) []fakeResponse {
	id := int64(0)
	if levelCondition != "" {
		id = 32
	}
	return []fakeResponse{
		{match: policyObjectSetRead, cols: 4, rows: [][]driver.Value{{int64(7), "pol_ObjectSet", "IDatabaseOptions", false}}},
		{match: policyTargetSetRead, cols: 10, rows: [][]driver.Value{
			{int64(7), int64(70), "Server/Database", "DATABASE", true, int64(700), "Server/Database", "Database", id, levelCondition}}},
	}
}

func loadPolicy(t *testing.T, page int, policy fakeResponse, levelCondition string) (*propsheet.Form, propApply, *gFake) {
	t.Helper()
	// The condition read is last: the policy and target reads join its table.
	responses := append([]fakeResponse{policy}, policyTargetSets(levelCondition)...)
	sc, inst := newGConn(t, append(responses, noObjectSets, policySchedules(), policyCategories(), policyTestConditions(t))...)
	f, apply := loadPageG(t, policyPropPages(sc, "pol")[page], inst)
	return f, apply, inst
}

func applied(t *testing.T, apply propApply, inst *gFake) string {
	t.Helper()
	if err := apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	return strings.Join(inst.Statements(), "\n")
}

func TestPolicyPropertiesUneditedWritesNothing(t *testing.T) {
	for _, tc := range []struct {
		name           string
		mode           gosmo.PolicyEvaluationMode
		schedule, root string
	}{
		{"on demand", gosmo.PolicyOnDemand, "", ""},
		// Only T-SQL stores these two; opening one must not make it dirty.
		{"on demand with a schedule", gosmo.PolicyOnDemand, policySched3, ""},
		{"on change with a restriction", gosmo.PolicyOnChangeLogOnly, "", "prod_server"},
		{"a mode the facet does not have", gosmo.PolicyOnChangePrevent, "", ""},
	} {
		for page := range 2 {
			f, apply, inst := loadPolicy(t, page, storedPolicy(tc.mode, tc.mode != 0, false, tc.schedule, tc.root), "db_by_id")
			if got := applied(t, apply, inst); f.Dirty() || got != "" {
				t.Errorf("%s, page %d: dirty %v, wrote %q", tc.name, page, f.Dirty(), got)
			}
			if page == 0 && selectRow(t, f, "Evaluation mode").Value() != tc.mode.String() {
				t.Errorf("%s: shows %q", tc.name, selectRow(t, f, "Evaluation mode").Value())
			}
		}
	}
}

func TestPolicyPropertiesWritesOnlyWhatChanged(t *testing.T) {
	f, apply, inst := loadPolicy(t, 0, storedPolicy(gosmo.PolicyOnDemand, false, false, "", ""), "")
	if checkRow(t, f, "Enabled").Enabled() || selectRow(t, f, "Schedule").Enabled() {
		t.Error("Enabled or Schedule is offered on demand")
	}
	chooseSelect(t, f, "Evaluation mode", "On schedule")
	if err := f.Validate(); err == nil || !strings.Contains(err.Error(), "needs a schedule") {
		t.Errorf("Validate without a schedule = %v", err)
	}
	if got, want := selectRow(t, f, "Schedule").Items(), []string{"<None>", "Daily (ID 3)", "Daily (ID 4)", "Weekly"}; !slices.Equal(got, want) {
		t.Errorf("schedules %q, want %q", got, want)
	}
	chooseSelect(t, f, "Schedule", "Weekly")
	checkRow(t, f, "Enabled").Edit(true)
	chooseSelect(t, f, "Server restriction", "prod_server")
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	got := applied(t, apply, inst)
	for _, want := range []string{"@execution_mode = 4", policySched5, "@is_enabled = 1", "@root_condition_name = N'prod_server'"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %s", want, got)
		}
	}
	for _, bad := range []string{"@condition_name", "@object_set", "update_target_set", "@description"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q written in %s", bad, got)
		}
	}
}

// Passing through a mode or facet on the way to another loses nothing, and
// Revert brings all of it back.
func TestPolicyEditorKeepsWhatAModeRulesOut(t *testing.T) {
	f, _, _ := loadPolicy(t, 0, storedPolicy(gosmo.PolicyOnSchedule, true, false, policySched5, "prod_server"), "")
	shown := func() []string {
		return []string{selectRow(t, f, "Evaluation mode").Value(), selectRow(t, f, "Schedule").Value(),
			selectRow(t, f, "Server restriction").Value(), yesNo(checkRow(t, f, "Enabled").Checked()), plainGrid(t, f).Row(0)[0]}
	}
	stored := shown()
	if want := []string{"On schedule", "Weekly", "prod_server", "Yes", "[x]"}; !slices.Equal(stored, want) {
		t.Fatalf("shows %q, want %q", stored, want)
	}
	chooseSelect(t, f, "Evaluation mode", "On demand")
	if got, want := shown(), []string{"On demand", "<None>", "prod_server", "No", "[x]"}; !slices.Equal(got, want) {
		t.Errorf("on demand shows %q, want %q", got, want)
	}
	chooseSelect(t, f, "Evaluation mode", "On change: log only")
	if got, want := shown(), []string{"On change: log only", "<None>", "None", "Yes", "[x]"}; !slices.Equal(got, want) {
		t.Errorf("on change shows %q, want %q", got, want)
	}
	chooseSelect(t, f, "Evaluation mode", "On schedule")
	if got := shown(); !slices.Equal(got, stored) || f.Dirty() {
		t.Errorf("back on schedule: %q, dirty %v", got, f.Dirty())
	}

	activateGridCell(t, plainGrid(t, f), 1, "Database", 0)
	chooseSelect(t, f, "Check condition", "Multipart Name: multi")
	if got := shown(); got[4] != "[ ]" {
		t.Errorf("a facet with several targets starts with %q", got[4])
	}
	chooseSelect(t, f, "Check condition", "Database Options: autoclose_off")
	if got := shown(); got[4] != "[ ]" || !f.Dirty() {
		t.Errorf("the unticked target came back as %q, dirty %v", got[4], f.Dirty())
	}
	checkRow(t, f, "Enabled").Edit(false)
	chooseSelect(t, f, "Evaluation mode", "On demand")
	f.Revert()
	if got := shown(); !slices.Equal(got, stored) || f.Dirty() {
		t.Errorf("after Revert: %q, dirty %v", got, f.Dirty())
	}
}

// Another facet replaces the object set, and only the ticked targets apply.
func TestPolicyConditionOnAnotherFacet(t *testing.T) {
	f, apply, inst := loadPolicy(t, 0, storedPolicy(gosmo.PolicyOnDemand, false, false, "", ""), "")
	chooseSelect(t, f, "Check condition", "Multipart Name: multi")
	g := plainGrid(t, f)
	activateGridCell(t, g, 1, "Table", 0)
	if g.Row(g.SelectedRow() + 1)[1] != "  in Database" {
		t.Fatalf("below Table: %q", g.Row(g.SelectedRow()+1))
	}
	if got, want := selectRow(t, f, "Selected line applies to").Items(), []string{"Every", "big_table"}; !slices.Equal(got, want) {
		t.Errorf("a table can be restricted by %q, want %q", got, want)
	}
	gridKey(t, g, tcell.KeyDown)
	if got, want := selectRow(t, f, "Selected line applies to").Items(), []string{"Every", "db_by_id", "db_sales"}; !slices.Equal(got, want) {
		t.Errorf("a database can be restricted by %q, want %q", got, want)
	}
	chooseSelect(t, f, "Selected line applies to", "db_sales")
	if g.Row(g.SelectedRow())[2] != "db_sales" {
		t.Error("the grid does not show the restriction")
	}
	got := applied(t, apply, inst)
	for _, want := range []string{"sp_syspolicy_add_object_set", "@facet = N'IMultipartNameFacet'", "@condition_name = N'multi'",
		"@type_skeleton = N'Server/Database/Table', @type = N'TABLE', @enabled = 1",
		"@type_skeleton = N'Server/Database', @level_name = N'Database', @condition_name = N'db_sales'",
		"@type_skeleton = N'Server/Database/View', @type = N'VIEW', @enabled = 0"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %s", want, got)
		}
	}
	if n := strings.Count(got, "@enabled = 1"); n != 1 {
		t.Errorf("%d targets enabled, want 1", n)
	}
}

// The server refuses an on-change policy any restriction but a database's name,
// but looks only as the levels are written.
func TestPolicyOnChangeRestrictions(t *testing.T) {
	f, _, _ := loadPolicy(t, 0, storedPolicy(gosmo.PolicyOnDemand, false, false, "", ""), "db_by_id")
	chooseSelect(t, f, "Evaluation mode", "On change: log only")
	if err := f.Validate(); err == nil || !strings.Contains(err.Error(), `Database cannot be restricted by "db_by_id"`) {
		t.Errorf("Validate = %v", err)
	}
	f, apply, inst := loadPolicy(t, 0, storedPolicy(gosmo.PolicyOnDemand, false, false, "", ""), "db_sales")
	chooseSelect(t, f, "Evaluation mode", "On change: log only")
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := applied(t, apply, inst); !strings.Contains(got, "sp_syspolicy_update_target_set_level") {
		t.Errorf("the levels were not written again: %s", got)
	}
}

// The arrow keys walk an open list: no row may be given its items on the way.
func TestPolicyEditorListsStayOpenWhileBrowsed(t *testing.T) {
	f, _, _ := loadPolicy(t, 0, storedPolicy(gosmo.PolicyOnSchedule, true, false, policySched5, ""), "")
	f.SetBounds(0, 0, 90, 60)
	for _, label := range []string{"Server restriction", "Schedule", "Selected line applies to", "Evaluation mode", "Check condition"} {
		row := selectRow(t, f, label)
		row.SetSelected(0)
		row.Focus(true)
		row.HandleKey(tcell.NewEventKey(tcell.KeyF4, "", tcell.ModNone))
		for i := range min(2, len(row.Items())-1) {
			row.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
			if !row.OverlayActive() || row.Selected() != i+1 {
				t.Errorf("%s: after %d Down: open %v, item %d", label, i+1, row.OverlayActive(), row.Selected())
			}
		}
		row.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
		row.Focus(false)
	}
}

func TestPolicyDescriptionPage(t *testing.T) {
	f, apply, inst := loadPolicy(t, 1, storedPolicy(gosmo.PolicyOnDemand, false, false, "", ""), "")
	if got := selectRow(t, f, "Category").Value(); got != "Naming" {
		t.Errorf("category %q", got)
	}
	editSelect(t, f, "Category", policyDefaultCategory)
	editText(t, f, "Address", strings.Repeat("x", 2084))
	if err := f.Validate(); err == nil || !strings.Contains(err.Error(), "the server keeps 2083") {
		t.Errorf("Validate = %v", err)
	}
	editText(t, f, "Address", "")
	editEditor(t, f, "Description", "one\ntwo")
	got := applied(t, apply, inst)
	if !strings.Contains(got, "@policy_category = N''") || !strings.Contains(got, "@help_link = N''") ||
		strings.Contains(got, "@help_text") || !strings.Contains(got, "@description = N'one\r\ntwo'") {
		t.Errorf("wrote %s", got)
	}
}

func TestSystemPolicyIsReadOnly(t *testing.T) {
	for page := range 2 {
		f, apply, _ := loadPolicy(t, page, storedPolicy(gosmo.PolicyOnDemand, false, true, "", ""), "")
		if !f.ReadOnly() || apply != nil || !strings.Contains(formNotes(f), "SQL Server installed this policy") {
			t.Errorf("page %d: read-only %v, apply %v", page, f.ReadOnly(), apply != nil)
		}
	}
}

// newPolicyDialogOn builds New Policy from the reads show would make.
func newPolicyDialogOn(t *testing.T, responses ...fakeResponse) *NewPolicyDialog {
	t.Helper()
	sc, _ := newGConn(t, responses...)
	pf, err := fetchPolicyPrefetch(t.Context(), sc)
	if err != nil {
		t.Fatal(err)
	}
	d := &NewPolicyDialog{}
	buildNew(t, &d.newObjectDialog, 2, func() { d.sc = sc; d.buildPages(pf) })
	return d
}

func TestNewPolicyCreatesWithTargets(t *testing.T) {
	d := newPolicyDialogOn(t, policyRows(), noObjectSets, policySchedules(), policyCategories(), policyTestConditions(t))
	f := d.forms[0]
	refused := func(want string) {
		t.Helper()
		if err := d.preflight(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("preflight = %v, want %q", err, want)
		}
	}
	refused("name is required")
	editText(t, f, "Policy name", "no_xp")
	refused("already exists")
	editText(t, f, "Policy name", "p1")
	refused("choose a check condition")
	if selectRow(t, f, "Evaluation mode").Enabled() {
		t.Error("a mode is offered before a condition")
	}
	if row := selectRow(t, f, "Check condition"); row.Selected() != 0 || row.Value() != "" {
		t.Errorf("nothing chosen yet is item %d, %q: Down would not reach the conditions", row.Selected(), row.Value())
	}
	for _, item := range selectRow(t, f, "Check condition").Items() {
		if strings.Contains(item, "sys_") {
			t.Errorf("system condition offered: %q", item)
		}
	}
	if items := selectRow(t, f, "Server restriction").Items(); !slices.Equal(items, []string{"None", "sys_server", "prod_server"}) {
		t.Errorf("server restrictions %q", items)
	}
	chooseSelect(t, f, "Check condition", "Database Options: autoclose_off")
	if plainGrid(t, f).Row(0)[0] != "[x]" {
		t.Error("the facet's only target is not ticked")
	}
	if items := selectRow(t, f, "Evaluation mode").Items(); slices.Contains(items, "On change: prevent") || len(items) != 3 {
		t.Errorf("modes %q", items)
	}
	chooseSelect(t, f, "Evaluation mode", "On change: log only")
	checkRow(t, f, "Enabled").Edit(true)
	editSelect(t, d.forms[1], "Category", "Safety")
	editEditor(t, d.forms[1], "Description", "why\nnot")
	d.applyFns = d.applyFns[:1] // Description has no write of its own; the pipeline skips it
	got := strings.Join(scriptRun(t, &d.newObjectDialog), "\n")
	for _, want := range []string{"sp_syspolicy_add_policy @name = N'p1', @condition_name = N'autoclose_off', @policy_category = N'Safety', @description = N'why\r\nnot'",
		"@execution_mode = 2", "@facet = N'IDatabaseOptions'", "@type = N'DATABASE', @enabled = 1", "@is_enabled = 1"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %s", want, got)
		}
	}
	createRefusesLongName(t, &d.newObjectDialog, "Policy name")
}

// createRefusesLongName gives a dialog that is otherwise ready a name the
// procedures would cut short.
func createRefusesLongName[P any](t *testing.T, d *newObjectDialog[P], label string) {
	t.Helper()
	editText(t, d.forms[0], label, strings.Repeat("n", 129))
	err := d.preflight()
	ctx, script := gosmo.WithScript(t.Context())
	if err == nil {
		err = d.applyFns[0](ctx)
	}
	if err == nil || !strings.Contains(err.Error(), "longer than 128") || len(script.Statements()) != 0 {
		t.Errorf("129 characters: %v, sent %q", err, script.Statements())
	}
}

// A policy administrator need not be able to list Agent schedules, and a server
// need not have a condition yet: the dialog opens and says so.
func TestNewPolicyWithoutSchedulesOrConditions(t *testing.T) {
	refused := fakeResponse{match: "sysschedules", err: errors.New("Msg 229")}
	d := newPolicyDialogOn(t, policyRows(), refused, policyCategories(), policyTestConditions(t))
	chooseSelect(t, d.forms[0], "Check condition", "Database Options: autoclose_off")
	chooseSelect(t, d.forms[0], "Evaluation mode", "On schedule")
	if got := staticValue(t, d.forms[0], "Schedule details"); !strings.Contains(got, "cannot be read") || !strings.Contains(got, "229") {
		t.Errorf("Schedule details = %q", got)
	}
	d = newPolicyDialogOn(t, policyRows(), policySchedules(), policyCategories(), fakeResponse{match: policyConditionRead, cols: 12})
	found := false
	for _, r := range d.forms[0].Rows() {
		n, ok := r.(*propsheet.NoteRow)
		found = found || ok && strings.Contains(n.Text(), "no condition to check yet")
	}
	if !found {
		t.Error("nothing says a condition is needed")
	}
}

func TestPolicyMenus(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t)
	denied := deniedEverythingConn(t)
	const create, props = "New Policy...", "Properties..."
	for _, tc := range []struct {
		name          string
		node          func(sc *db.ServerConn) *explorerNode
		create, props bool
	}{
		{"folder", func(sc *db.ServerConn) *explorerNode { return policyLeaf(sc, NodePolicies, "", false) }, true, false},
		{"system folder", func(sc *db.ServerConn) *explorerNode { return policyLeaf(sc, NodeSystemPolicies, "", false) }, false, false},
		{"user", func(sc *db.ServerConn) *explorerNode { return policyLeaf(sc, NodePolicy, "p", false) }, true, true},
		{"system", func(sc *db.ServerConn) *explorerNode { return policyLeaf(sc, NodePolicy, "p", true) }, false, true},
	} {
		labels := labelsOf(a.contextMenuItemsForNode(tc.node(sc)))
		if slices.Contains(labels, create) != tc.create || slices.Contains(labels, props) != tc.props {
			t.Errorf("%s: menu %q", tc.name, labels)
		}
		if tc.create && itemEnabled(itemNamed(t, tc.node(denied), create)) {
			t.Errorf("%s: New Policy is offered to a login without the role", tc.name)
		}
		// Import writes and is the folder's; Export only reads, system or not.
		if folder := tc.name == "folder"; slices.Contains(labels, "Import Policy...") != folder ||
			folder && itemEnabled(itemNamed(t, tc.node(denied), "Import Policy...")) {
			t.Errorf("%s: Import Policy is wrongly offered, missing or not gated: %q", tc.name, labels)
		}
		if slices.Contains(labels, "Export Policy...") != tc.props || tc.props && !itemEnabled(itemNamed(t, tc.node(denied), "Export Policy...")) {
			t.Errorf("%s: Export Policy is wrongly offered, missing or withheld: %q", tc.name, labels)
		}
	}
}
