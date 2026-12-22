package tui

import (
	"fmt"
	"slices"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// policy_condition_editor.go is the Expression editor New Condition and
// Condition Properties share: a grid of clauses, the buttons that add, remove
// and group them, and the selected clause's fields below. The model is
// policy_condition_clauses.go.
//
// Every edit goes into the model at once, so nothing is left to commit when the
// grid moves or the dialog applies.

// policyConditionEditor edits one condition's expression on one facet.
type policyConditionEditor struct {
	facet  *gosmo.PolicyFacetInfo // nil for a facet the catalogue does not have
	m      policyClauses
	loaded policyClauses
	// byFacet keeps the clauses written on each facet while New Condition's
	// facet is changed, by internal name: the Facet list reports every item the
	// arrow keys pass.
	byFacet map[string]policyClauses

	grid    *controls.DataGrid
	gridRow *propsheet.GridRow
	text    *propsheet.StaticRow
	hint    *propsheet.HintRow

	join, field, op, pick *propsheet.SelectRow
	value                 *propsheet.TextRow
	about                 *propsheet.NoteRow
}

func newPolicyConditionEditor(facet *gosmo.PolicyFacetInfo, e gosmo.PolicyExpr) *policyConditionEditor {
	ed := &policyConditionEditor{facet: facet, m: policyClausesOf(e), byFacet: map[string]policyClauses{}}
	ed.loaded = ed.m.clone()

	ed.grid = controls.NewDataGrid()
	ed.grid.SetCellCursor(true)
	ed.grid.SetData(policyClauseColumns, ed.m.cells())
	// No redraw here: it would collapse the rows being selected for Group.
	ed.grid.OnSelectRow = func(int) { ed.show() }
	ed.gridRow = propsheet.NewGridRow(ed.grid, 9)
	ed.gridRow.DirtyFn = func() bool { return !ed.m.equal(ed.loaded) }
	ed.gridRow.RevertFn = func() {
		ed.m = ed.loaded.clone()
		ed.reselect(0)
	}
	ed.gridRow.ValidateFn = func() error {
		_, err := ed.m.expr()
		return err
	}

	ed.text = propsheet.Static("Reads as", "")
	ed.hint = propsheet.Hint()

	ed.join = propsheet.Select("Join with", []string{"AND", "OR"}, 0)
	ed.join.SetOnChange(func(v string) { ed.edit(func(c *policyClause) { c.join = v }) })
	ed.field = propsheet.Select("Field", nil, 0)
	ed.field.SetFitItems(true)
	ed.field.SetOnChange(func(v string) {
		ed.edit(func(c *policyClause) {
			if !c.setField(v) {
				if p := ed.property(strings.TrimPrefix(v, "@")); p != nil {
					c.setProperty(p)
				}
			}
		})
		// Not show: giving this row its items again would close the open list.
		ed.showComparison()
	})
	ed.op = propsheet.Select("Operator", nil, 0)
	ed.op.SetOnChange(func(v string) {
		if p := ed.currentProperty(); p != nil {
			ed.edit(func(c *policyClause) { c.setOperator(p.Type, v) })
			ed.showValue()
		}
	})
	ed.pick = propsheet.Select("Value from list", nil, 0)
	ed.pick.SetFitItems(true)
	ed.pick.SetOnChange(func(v string) {
		if p := ed.currentProperty(); p != nil {
			ed.edit(func(c *policyClause) { c.right, c.typed, c.err = policyChoice(p.Type, v), "", nil })
			ed.value.SetValue(v)
		}
	})
	ed.value = propsheet.Text("Value", "", 40)
	ed.value.SetOnChange(func(v string) {
		if p := ed.currentProperty(); p != nil {
			ed.edit(func(c *policyClause) { c.setValue(p.Type, v) })
		}
	})
	ed.about = propsheet.DynamicNote("")
	// The grid row carries the dirt; these only show the selected clause.
	for _, r := range []*propsheet.SelectRow{ed.join, ed.field, ed.op, ed.pick} {
		r.SetDirtyTracked(false)
	}
	ed.value.SetDirtyTracked(false)

	ed.showText()
	ed.show()
	return ed
}

// rows are the editor's form rows.
func (ed *policyConditionEditor) rows() []propsheet.Row {
	return []propsheet.Row{
		propsheet.Section("Expression"),
		ed.gridRow,
		propsheet.Buttons(
			widgets.NewButton("Add", ed.add),
			widgets.NewButton("Insert", ed.insert),
			widgets.NewButton("Remove", ed.remove),
			widgets.NewButton("Group", ed.group),
			widgets.NewButton("Ungroup", ed.ungroup),
		),
		ed.hint,
		ed.text,
		propsheet.Section("Selected clause"),
		ed.join, ed.field,
		ed.about, // not last: a note takes no focus, so nothing would scroll to it
		ed.op, ed.value, ed.pick,
	}
}

// setFacet moves the editor to another facet, whose own clauses come back.
func (ed *policyConditionEditor) setFacet(f *gosmo.PolicyFacetInfo) {
	if ed.facet != nil {
		ed.byFacet[ed.facet.Name] = ed.m
	}
	ed.facet = f
	ed.m = ed.byFacet[f.Name]
	ed.hint.Clear()
	ed.reselect(0)
}

func (ed *policyConditionEditor) property(name string) *gosmo.PolicyFacetProperty {
	if ed.facet == nil {
		return nil
	}
	p, _ := ed.facet.Property(name)
	return p
}

// current is the selected clause, or nil.
func (ed *policyConditionEditor) current() *policyClause {
	if i := ed.grid.SelectedRow(); i >= 0 && i < len(ed.m.items) {
		return &ed.m.items[i]
	}
	return nil
}

// currentProperty is the property the selected clause compares, or nil when it
// compares something else, or a property the catalogue does not have.
func (ed *policyConditionEditor) currentProperty() *gosmo.PolicyFacetProperty {
	if c := ed.current(); c != nil {
		if a, ok := c.left.(*gosmo.PolicyAttribute); ok {
			return ed.property(a.Name)
		}
	}
	return nil
}

// edit changes the selected clause and shows it in the grid.
func (ed *policyConditionEditor) edit(change func(*policyClause)) {
	c := ed.current()
	if c == nil {
		return
	}
	change(c)
	ed.hint.Clear()
	redrawGrid(ed.grid, policyClauseColumns, ed.m.cells())
	ed.showText()
}

// reselect shows a changed set of clauses with row selected.
func (ed *policyConditionEditor) reselect(row int) {
	resetGrid(ed.grid, policyClauseColumns, ed.m.cells(), max(0, min(row, len(ed.m.items)-1)))
	ed.showText()
	ed.show()
}

// showText shows the whole expression, AND and OR nested in one another in
// parentheses, or what is missing from it.
func (ed *policyConditionEditor) showText() {
	if len(ed.m.items) == 0 {
		ed.text.SetValue("(no clauses)")
		return
	}
	e, err := ed.m.expr()
	if err != nil {
		ed.text.SetValue("Not complete: " + err.Error())
		return
	}
	ed.text.SetValue(flattenLogText(e.Text()))
}

// show fills the fields below the grid from the selected clause.
func (ed *policyConditionEditor) show() {
	c := ed.current()
	if c == nil || c.whole != nil {
		about := "Add starts a clause: a property of the facet, an operator and a value."
		if c != nil {
			about = "goSSMS cannot edit this clause. It is kept as it is stored; Remove takes it out."
		}
		for _, r := range []*propsheet.SelectRow{ed.join, ed.field, ed.op, ed.pick} {
			r.SetItems(nil)
			r.SetEnabled(false)
		}
		ed.value.SetValue("")
		ed.value.SetEnabled(false)
		if c != nil {
			ed.showJoin(c)
		}
		ed.about.SetText(about)
		return
	}
	ed.showJoin(c)

	var names []string
	if ed.facet != nil {
		for _, p := range ed.facet.Properties {
			names = append(names, "@"+p.Name)
		}
	}
	setPreserving(ed.field, names, c.fieldText())
	ed.field.SetEnabled(len(names) > 0)
	ed.showComparison()
}

// showComparison fills the fields that follow from the clause's left side.
func (ed *policyConditionEditor) showComparison() {
	c, p := ed.current(), ed.currentProperty()
	if c == nil || c.whole != nil {
		return
	}
	var ops []string
	if p != nil {
		ops = p.Type.Operators
	}
	setPreserving(ed.op, ops, c.op)
	ed.op.SetEnabled(p != nil)
	ed.showValue()
}

func (ed *policyConditionEditor) showJoin(c *policyClause) {
	setPreserving(ed.join, []string{"AND", "OR"}, c.join)
	ed.join.SetEnabled(ed.grid.SelectedRow() > 0)
}

// setPreserving gives a row items and selects value, listed or not.
func setPreserving(r *propsheet.SelectRow, items []string, value string) {
	items, i := propsheet.PreservingItems(items, value)
	r.SetItems(items)
	r.SetSelected(i)
}

// showValue fills the two value fields, of which one at most can be used: the
// list for a property with a fixed set of values, the text for any other. A
// value that is neither, such as a function, is only shown.
func (ed *policyConditionEditor) showValue() {
	c, p := ed.current(), ed.currentProperty()
	text, typed, picked := c.valueText(), false, false
	if p != nil {
		if choices := policyValueChoices(p.Type); choices != nil {
			var name string
			if name, picked = chosenPolicyValue(p.Type, c.right); picked {
				setPreserving(ed.pick, choices, name)
			}
		} else if c.right == nil {
			typed = true
		} else if t, ok := typedPolicyValue(p.Type, c.op, c.right); ok {
			text, typed = t, true
		}
	}
	if !picked {
		ed.pick.SetItems(nil)
	}
	ed.pick.SetEnabled(picked)
	if !typed {
		text = flattenLogText(text)
	}
	ed.value.SetValue(text)
	ed.value.ShowFromStart()
	ed.value.SetEnabled(typed)
	ed.about.SetText(policyClauseAbout(p, c.op, typed || picked))
}

// policyClauseAbout describes the selected clause's property, and how to type
// its value.
func policyClauseAbout(p *gosmo.PolicyFacetProperty, op string, editable bool) string {
	if p == nil {
		return "goSSMS cannot edit the two sides of this clause. They are kept as they are stored; pick a field to replace them."
	}
	how := ""
	switch {
	case !editable:
		how = "The value is an expression goSSMS only shows. To replace it, remove the clause and add another."
	case policyValueChoices(p.Type) != nil:
	case takesPolicyList(p.Type, op):
		how = "Separate the values with commas; put one that has a comma in single quotes."
	case op == "LIKE" || op == "NOT LIKE":
		how = "% stands for any text and _ for one character. Type '' for an empty text."
	case p.Type.Class == "String":
		how = "Quotes are not needed. Type '' for an empty text."
	case p.Type.Class == "DateTime":
		how = "Type a date as 2026-12-31 or 2026-12-31 23:59:59."
	}
	about := p.DisplayName + " (" + p.Type.Name[strings.LastIndexByte(p.Type.Name, '.')+1:] + ")."
	if d := strings.TrimSpace(flattenLogText(p.Description)); d != "" {
		about += " " + d
	}
	return strings.TrimSpace(about + " " + how)
}

// newClause is the clause Add and Insert start with: on the selected clause's
// property, or the facet's first.
func (ed *policyConditionEditor) newClause() (policyClause, bool) {
	if ed.facet == nil || len(ed.facet.Properties) == 0 {
		ed.hint.SetError("goSSMS does not know this facet's properties, so no clause can be added.")
		return policyClause{}, false
	}
	p := ed.currentProperty()
	if p == nil {
		p = &ed.facet.Properties[0]
	}
	ed.hint.Clear()
	return newPolicyClause(p), true
}

func (ed *policyConditionEditor) add() {
	if c, ok := ed.newClause(); ok {
		ed.m.insert(len(ed.m.items), c)
		ed.reselect(len(ed.m.items) - 1)
	}
}

func (ed *policyConditionEditor) insert() {
	if c, ok := ed.newClause(); ok {
		i := max(0, ed.grid.SelectedRow())
		ed.m.insert(i, c)
		ed.reselect(i)
	}
}

func (ed *policyConditionEditor) remove() {
	rows := ed.selectedClauses()
	if len(rows) == 0 {
		ed.hint.Set("There is no clause to remove.")
		return
	}
	ed.hint.Clear()
	for _, i := range slices.Backward(rows) {
		ed.m.remove(i)
	}
	ed.reselect(rows[0])
}

// selectedClauses are the grid's selected rows that hold a clause.
func (ed *policyConditionEditor) selectedClauses() []int {
	return slices.DeleteFunc(ed.grid.SelectedRows(), func(i int) bool { return i < 0 || i >= len(ed.m.items) })
}

func (ed *policyConditionEditor) group() {
	rows := ed.selectedClauses()
	if len(rows) == 0 {
		ed.hint.Set("There are no clauses to group.")
		return
	}
	lo, hi := rows[0], rows[len(rows)-1]
	if hi-lo+1 != len(rows) {
		ed.hint.SetError("Only clauses next to each other can be grouped.")
		return
	}
	ed.regrouped(ed.m.group(lo, hi), lo)
}

func (ed *policyConditionEditor) ungroup() {
	if ed.current() == nil {
		ed.hint.Set("There are no clauses to ungroup.")
		return
	}
	i := ed.grid.SelectedRow()
	ed.regrouped(ed.m.ungroup(i), i)
}

func (ed *policyConditionEditor) regrouped(err error, row int) {
	if err != nil {
		msg := err.Error()
		ed.hint.SetError(strings.ToUpper(msg[:1]) + msg[1:] + ".")
		return
	}
	ed.hint.Clear()
	ed.reselect(row)
}

// expression is the edited expression, for a write.
func (ed *policyConditionEditor) expression() (gosmo.PolicyExpr, error) {
	e, err := ed.m.expr()
	if err != nil {
		return nil, err
	}
	if _, err := gosmo.FormatPolicyExpr(e); err != nil {
		return nil, fmt.Errorf("the expression cannot be stored: %w", err)
	}
	return e, nil
}
