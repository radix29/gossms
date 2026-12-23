package tui

import (
	"context"
	"database/sql/driver"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

// conditionResp is one condition on Database Options, for by-name reads.
func conditionResp(t *testing.T, e gosmo.PolicyExpr, system bool) fakeResponse {
	t.Helper()
	xml, err := gosmo.FormatPolicyExpr(e)
	if err != nil {
		t.Fatal(err)
	}
	return fakeResponse{match: policyConditionRead, cols: 12, rows: [][]driver.Value{
		{int64(30), "cond", "IDatabaseOptions", xml, "old text", system, int64(0), "", "sa", policyCreated, "", nil}}}
}

func loadCondition(t *testing.T, page int, e gosmo.PolicyExpr, system bool) (*propsheet.Form, propApply, *gFake) {
	t.Helper()
	sc, inst := newGConn(t, conditionResp(t, e, system), policyRows())
	f, apply := loadPageG(t, policyConditionPropPages(sc, "cond")[page], inst)
	return f, apply, inst
}

func TestConditionPropertiesWritesTheEditedExpression(t *testing.T) {
	f, apply, inst := loadCondition(t, 0, policyJoin("AND",
		policyCmp(t, "AutoClose", "=", "True"), policyCmp(t, "Name", "=", "x")), false)
	if f.Dirty() {
		t.Fatal("the page is dirty as loaded")
	}
	if err := apply(context.Background()); err != nil || len(inst.Statements()) != 0 {
		t.Fatalf("an unedited page wrote %q, %v", inst.Statements(), err)
	}

	g := plainGrid(t, f)
	selectGridRow(t, g, 2, "@Name")
	typeInto(t, f, "Value", "it's")
	chooseSelect(t, f, "Operator", "!=")
	chooseSelect(t, f, "Join with", "OR")
	if !f.Dirty() {
		t.Fatal("the page is not dirty after an edit")
	}
	if got, want := staticValue(t, f, "Reads as"), "@AutoClose = True OR @Name != 'it''s'"; got != want {
		t.Errorf("reads as %q, want %q", got, want)
	}
	if err := apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	stmts := strings.Join(inst.Statements(), "\n")
	for _, want := range []string{"sp_syspolicy_update_condition @name = N'cond'", "<OpType>OR</OpType>", "<OpType>NE</OpType>", "@is_name_condition = 0"} {
		if !strings.Contains(stmts, want) {
			t.Errorf("no %q in %s", want, stmts)
		}
	}
	if strings.Contains(stmts, "@description") {
		t.Error("the General page wrote the description")
	}

	f.Revert()
	if f.Dirty() || !strings.Contains(staticValue(t, f, "Reads as"), "AND @Name = 'x'") {
		t.Errorf("after Revert: dirty %v, %q", f.Dirty(), staticValue(t, f, "Reads as"))
	}
}

// Which of the two value fields can be used follows the property.
func TestConditionEditorValueFieldsFollowTheProperty(t *testing.T) {
	f, _, _ := loadCondition(t, 0, policyCmp(t, "AutoClose", "=", "False"), false)
	value, pick := textRow(t, f, "Value"), selectRow(t, f, "Value from list")
	check := func(what string, typed bool, items []string, selected string) {
		t.Helper()
		if value.Enabled() != typed || pick.Enabled() == typed {
			t.Errorf("%s: Value enabled %v, list enabled %v", what, value.Enabled(), pick.Enabled())
		}
		if !slices.Equal(pick.Items(), items) || value.Value() != selected {
			t.Errorf("%s: list %q, value %q", what, pick.Items(), value.Value())
		}
	}
	check("Boolean", false, []string{"True", "False"}, "False")
	chooseSelect(t, f, "Field", "@RecoveryModel")
	check("enum", false, []string{"Full", "BulkLogged", "Simple"}, pick.Value())
	chooseSelect(t, f, "Value from list", "Simple")
	if got := staticValue(t, f, "Reads as"); got != "@RecoveryModel = Simple" {
		t.Errorf("reads as %q", got)
	}
	chooseSelect(t, f, "Field", "@ID")
	check("number", true, nil, "")
	if err := f.Validate(); err == nil || !strings.Contains(err.Error(), "clause 1 (@ID)") {
		t.Errorf("Validate with no value = %v", err)
	}
	typeInto(t, f, "Value", "five")
	if err := f.Validate(); err == nil || !strings.Contains(err.Error(), "not a number") {
		t.Errorf("Validate with a bad number = %v", err)
	}
	if plainGrid(t, f).Row(0)[4] != "five" {
		t.Error("the grid does not show what was typed")
	}
	typeInto(t, f, "Value", "5")
	chooseSelect(t, f, "Operator", "IN")
	typeInto(t, f, "Value", "5, 6")
	if got := staticValue(t, f, "Reads as"); got != "@ID IN (5, 6)" {
		t.Errorf("reads as %q", got)
	}
	// Going back to a property brings its comparison back.
	chooseSelect(t, f, "Field", "@RecoveryModel")
	if got := staticValue(t, f, "Reads as"); got != "@RecoveryModel = Simple" {
		t.Errorf("back on the enum: %q", got)
	}
	chooseSelect(t, f, "Field", "@ID")
	if got := staticValue(t, f, "Reads as"); got != "@ID IN (5, 6)" {
		t.Errorf("back on the number: %q", got)
	}
}

// Browsing the Field or the Operator list past other items and back loses
// nothing that was typed, whether or not it is a value yet.
func TestConditionEditorKeepsTypedValuesWhileBrowsing(t *testing.T) {
	for _, tc := range []struct{ field, op, typed, shown string }{
		{"@ID", ">", "five", "five"},
		{"@ID", ">", "", ""},
		{"@ID", "IN", "5, 6", "5, 6"},
		{"@ID", "IN", "5, x", "5, x"},
		{"@Name", "=", "a, b", "a, b"},
		{"@Name", "IN", "a, 'b,c'", "'a', 'b,c'"},
		{"@Name", "IN", "a,,b", "a,,b"},
		{"@Name", "NOT IN", "'a", "'a"},
	} {
		t.Run(tc.field+" "+tc.op+" "+tc.typed, func(t *testing.T) {
			f, _, _ := loadCondition(t, 0, policyCmp(t, "AutoClose", "=", "True"), false)
			chooseSelect(t, f, "Field", tc.field)
			chooseSelect(t, f, "Operator", tc.op)
			typeInto(t, f, "Value", tc.typed)
			reads := staticValue(t, f, "Reads as")
			check := func(after string) {
				t.Helper()
				if got := textRow(t, f, "Value").Value(); got != tc.shown {
					t.Errorf("after %s: value %q, want %q", after, got, tc.shown)
				}
				if got := staticValue(t, f, "Reads as"); got != reads {
					t.Errorf("after %s: reads as %q, want %q", after, got, reads)
				}
			}
			ops := slices.Clone(selectRow(t, f, "Operator").Items())
			walk := func() {
				for _, op := range ops {
					chooseSelect(t, f, "Operator", op)
				}
				for _, op := range slices.Backward(ops) {
					chooseSelect(t, f, "Operator", op)
				}
				chooseSelect(t, f, "Operator", tc.op)
			}
			walk()
			check("the operators")
			chooseSelect(t, f, "Field", "@AutoShrink")
			chooseSelect(t, f, "Field", "@CreateDate")
			chooseSelect(t, f, "Field", tc.field)
			check("the fields")
			walk()
			check("the operators again")
		})
	}
}

// A value typed after the change of operator is the one that carries over.
func TestConditionEditorOperatorKeepsTheNewerValue(t *testing.T) {
	f, _, _ := loadCondition(t, 0, policyCmp(t, "ID", "IN", "5, 6"), false)
	chooseSelect(t, f, "Operator", "=")
	typeInto(t, f, "Value", "7")
	chooseSelect(t, f, "Operator", "IN")
	if got := staticValue(t, f, "Reads as"); got != "@ID IN (7)" {
		t.Errorf("reads as %q", got)
	}
}

func TestConditionEditorButtons(t *testing.T) {
	f, _, _ := loadCondition(t, 0, policyCmp(t, "AutoClose", "=", "True"), false)
	reads := func(want string) {
		t.Helper()
		if got := staticValue(t, f, "Reads as"); got != want {
			t.Errorf("reads as %q, want %q", got, want)
		}
	}
	clickButton(t, f, "Add")
	chooseSelect(t, f, "Field", "@AutoShrink")
	clickButton(t, f, "Add")
	chooseSelect(t, f, "Join with", "OR")
	chooseSelect(t, f, "Field", "@Trustworthy")
	reads("(@AutoClose = True AND @AutoShrink = True) OR @Trustworthy = True")
	// Shift+Up extends the selection to the two last clauses.
	g := plainGrid(t, f)
	if !g.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModShift)) {
		t.Fatal("the grid refused Shift+Up")
	}
	if got := g.SelectedRows(); !slices.Equal(got, []int{1, 2}) {
		t.Fatalf("selected %v", got)
	}
	// On the way to the button Tab passes through the grid, which must not drop
	// the selection.
	g.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	clickButton(t, f, "Group")
	reads("@AutoClose = True AND (@AutoShrink = True OR @Trustworthy = True)")
	clickButton(t, f, "Ungroup")
	reads("(@AutoClose = True AND @AutoShrink = True) OR @Trustworthy = True")
	clickButton(t, f, "Group") // one clause
	reads("(@AutoClose = True AND @AutoShrink = True) OR @Trustworthy = True")
	clickButton(t, f, "Remove")
	reads("@AutoClose = True OR @Trustworthy = True")
	clickButton(t, f, "Remove")
	clickButton(t, f, "Remove")
	reads("(no clauses)")
	clickButton(t, f, "Remove")
	clickButton(t, f, "Insert")
	if got := plainGrid(t, f).Row(0); got == nil {
		t.Error("Insert into an empty expression added nothing")
	}
}

// The arrow keys walk an open list, one change an item: neither the Field nor
// any other list may be given its items again on the way, which closes it.
func TestConditionEditorListsStayOpenWhileBrowsed(t *testing.T) {
	f, _, _ := loadCondition(t, 0, policyCmp(t, "RecoveryModel", "=", "Full"), false)
	f.SetBounds(0, 0, 90, 60)
	for _, label := range []string{"Field", "Operator", "Value from list"} {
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

// A left side that is not a property can be left and come back to.
func TestConditionEditorKeepsAFunctionField(t *testing.T) {
	name := policyCmp(t, "Name", "=", "x").(*gosmo.PolicyOperator)
	f, _, _ := loadCondition(t, 0, &gosmo.PolicyOperator{Op: ">",
		Left:  &gosmo.PolicyFunction{Name: "Len", Args: []gosmo.PolicyExpr{name.Left}},
		Right: &gosmo.PolicyConstant{Type: "System.Double", Value: "5"}}, false)
	chooseSelect(t, f, "Field", "@AutoClose")
	if got := staticValue(t, f, "Reads as"); got != "@AutoClose = True" {
		t.Errorf("reads as %q", got)
	}
	chooseSelect(t, f, "Field", "Len(@Name)")
	if got := staticValue(t, f, "Reads as"); got != "Len(@Name) > 5" || f.Dirty() {
		t.Errorf("back on the function: %q, dirty %v", got, f.Dirty())
	}
}

// What the grid cannot take apart is shown and stored back unchanged.
func TestConditionEditorKeepsWhatItCannotEdit(t *testing.T) {
	const odd = `<Odd kind="x">1</Odd>`
	name := policyCmp(t, "Name", "=", "x").(*gosmo.PolicyOperator)
	upper := &gosmo.PolicyOperator{Op: "=", Left: name.Left,
		Right: &gosmo.PolicyFunction{Name: "Upper", Args: []gosmo.PolicyExpr{policyString("x")}}}
	f, apply, inst := loadCondition(t, 0, policyJoin("AND", policyJoin("AND",
		&gosmo.PolicyUnknownExpr{Name: "Odd", XML: odd}, upper), policyCmp(t, "AutoClose", "=", "True")), false)
	for _, label := range []string{"Field", "Operator", "Value from list"} {
		if selectRow(t, f, label).Enabled() {
			t.Errorf("%s is offered on an unknown clause", label)
		}
	}
	g := plainGrid(t, f)
	gridKey(t, g, tcell.KeyDown)
	if textRow(t, f, "Value").Enabled() {
		t.Error("a function is offered for typing")
	}
	gridKey(t, g, tcell.KeyDown)
	chooseSelect(t, f, "Value from list", "False")
	if err := apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	stmts := strings.Join(inst.Statements(), "\n")
	for _, want := range []string{odd, "<FunctionType>Upper</FunctionType>", "<FunctionType>False</FunctionType>"} {
		if !strings.Contains(stmts, want) {
			t.Errorf("no %q in %s", want, stmts)
		}
	}
}

func TestConditionDescriptionPage(t *testing.T) {
	f, apply, inst := loadCondition(t, 1, policyCmp(t, "AutoClose", "=", "True"), false)
	if got := editorRow(t, f, "Description").Value(); got != "old text" {
		t.Errorf("description = %q", got)
	}
	editEditor(t, f, "Description", "")
	if err := apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(inst.Statements(), "\n"); !strings.Contains(got, "@description = N''") || strings.Contains(got, "@expression") {
		t.Errorf("wrote %q", got)
	}

	editEditor(t, f, "Description", "one\ntwo")
	if err := apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(inst.Statements(), "\n"); !strings.Contains(got, "@description = N'one\r\ntwo'") {
		t.Errorf("wrote %q, want SSMS's line ends", got)
	}
}

func TestSystemConditionIsReadOnly(t *testing.T) {
	for page := range 2 {
		f, apply, _ := loadCondition(t, page, policyCmp(t, "AutoClose", "=", "True"), true)
		if !f.ReadOnly() || apply != nil || !strings.Contains(formNotes(f), "SQL Server installed this condition") {
			t.Errorf("page %d: read-only %v, apply %v, notes %q", page, f.ReadOnly(), apply != nil, formNotes(f))
		}
	}
}

func TestConditionDependentPolicies(t *testing.T) {
	f, _, _ := loadCondition(t, 2, policyCmp(t, "AutoClose", "=", "True"), false)
	i := gridRowIndex(t, plainGrid(t, f), 0, "no_xp")
	if got := plainGrid(t, f).Row(i); got[1] != enabledText(true) || got[2] != gosmo.PolicyOnChangePrevent.String() {
		t.Errorf("row = %q", got)
	}
}

func newConditionDialog(t *testing.T) *NewPolicyConditionDialog {
	t.Helper()
	d := &NewPolicyConditionDialog{}
	taken := newNameSet("")
	taken.Add("Taken")
	buildNew(t, &d.newObjectDialog, 2, func() { d.buildPages(&policyConditionPrefetch{existingNames: taken}) })
	return d
}

func TestNewConditionCreatesInOneStatement(t *testing.T) {
	d := newConditionDialog(t)
	f := d.forms[0]
	refused := func(want string) {
		t.Helper()
		if err := d.preflight(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("preflight = %v, want %q", err, want)
		}
	}
	refused("name is required")
	editText(t, f, "Condition name", "taken")
	refused("already exists")
	editText(t, f, "Condition name", "c1")
	refused("at least one clause")

	editSelect(t, f, "Facet", "Database Options")
	clickButton(t, f, "Add")
	chooseSelect(t, f, "Field", "@Name")
	refused("type a value")
	typeInto(t, f, "Value", "sales%")
	chooseSelect(t, f, "Operator", "LIKE")

	// Another facet starts its own expression, and does not lose this one.
	chooseSelect(t, f, "Facet", "Login")
	refused("at least one clause")
	chooseSelect(t, f, "Facet", "Database Options")

	editEditor(t, d.forms[1], "Description", "why\nnot")
	if err := d.preflight(); err != nil {
		t.Fatal(err)
	}
	ctx, script := gosmo.WithScript(context.Background())
	if err := d.applyFns[0](ctx); err != nil {
		t.Fatal(err)
	}
	stmts := script.Statements()
	if len(stmts) != 1 {
		t.Fatalf("%d statements: %q", len(stmts), stmts)
	}
	for _, want := range []string{"sp_syspolicy_add_condition @name = N'c1', @description = N'why\r\nnot', @facet = N'IDatabaseOptions'",
		"<OpType>LIKE</OpType>", "@is_name_condition = 2, @obj_name = N'sales%'"} {
		if !strings.Contains(stmts[0], want) {
			t.Errorf("no %q in %s", want, stmts[0])
		}
	}
	createRefusesLongName(t, &d.newObjectDialog, "Condition name")
}

func TestPolicyConditionMenus(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t)
	denied := deniedEverythingConn(t)
	const create, props = "New Condition...", "Properties..."
	for _, tc := range []struct {
		name          string
		node          func(sc *db.ServerConn) *explorerNode
		create, props bool
	}{
		{"folder", func(sc *db.ServerConn) *explorerNode { return policyLeaf(sc, NodePolicyConditions, "", false) }, true, false},
		{"system folder", func(sc *db.ServerConn) *explorerNode { return policyLeaf(sc, NodeSystemPolicyConditions, "", false) }, false, false},
		{"user", func(sc *db.ServerConn) *explorerNode { return policyLeaf(sc, NodePolicyCondition, "c", false) }, true, true},
		{"system", func(sc *db.ServerConn) *explorerNode { return policyLeaf(sc, NodePolicyCondition, "c", true) }, false, true},
	} {
		labels := labelsOf(a.contextMenuItemsForNode(tc.node(sc)))
		if slices.Contains(labels, create) != tc.create || slices.Contains(labels, props) != tc.props {
			t.Errorf("%s: menu %q", tc.name, labels)
		}
		if tc.create && itemEnabled(itemNamed(t, tc.node(denied), create)) {
			t.Errorf("%s: New Condition is offered to a login without the role", tc.name)
		}
	}
}
