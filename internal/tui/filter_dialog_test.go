package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/tuikittest"
)

func TestFilterDialogRefusesReplacedFolder(t *testing.T) {
	st := newReloadTree(t)
	a := st.a
	installDialog(a, withScreen(NewFilterDialog(a), a.screen))
	d := a.filterDialog()
	d.show(st.logins, filterProps(NodeLogins), "testsrv")
	a.modals.Sync()
	d.rows[0].value.SetValue("alice")

	st.security.Expanded = false
	a.explorer.Reload(st.security)
	fresh := &explorerNode{label: "Logins", data: nodeData{Type: NodeLogins, conn: st.sc}}
	a.explorer.SetChildren(st.security, []*explorerNode{fresh})
	if !st.logins.Retired() {
		t.Fatal("setup: old folder was not retired")
	}
	d.applyAndClose()
	a.modals.Sync()
	if st.logins.data.Filter != nil || fresh.data.Filter != nil || len(a.savedFilters) != 0 {
		t.Error("stale dialog changed a filter instead of refusing the replaced folder")
	}
	if !strings.Contains(a.statusText, "reopen Filter Settings") {
		t.Errorf("status = %q, want an explicit stale-folder refusal", a.statusText)
	}
}

// showTestFilterDialog opens the dialog on a Tables folder (the widest set
// of properties: Name, Schema, Creation Date, Is Memory Optimized).
func showTestFilterDialog(t *testing.T) (*App, *FilterDialog, *explorerNode) {
	t.Helper()
	a := newTestApp()
	sc := addTestConn(a, "server-one")
	installDialog(a, withScreen(NewFilterDialog(a), a.screen))
	node := &explorerNode{label: "Tables", data: nodeData{Type: NodeTables, DBName: "HealthClinic", conn: sc}}
	a.filterDialog().show(node, filterProps(node.data.Type), "server-one")
	return a, a.filterDialog(), node
}

// showTestFilterDialogOnScreen opens the dialog on a Tables folder against a
// terminal of the given size, so the geometry can be checked at widths where
// ModalDialog clamps the dialog narrower than it asked for.
func showTestFilterDialogOnScreen(t *testing.T, w, h int) *FilterDialog {
	t.Helper()
	a := newTestApp()
	sc := addTestConn(a, "server-one")
	a.setScreen(tuikittest.NewScreen(w, h))
	installDialog(a, withScreen(NewFilterDialog(a), a.screen))
	node := &explorerNode{label: "Tables", data: nodeData{Type: NodeTables, DBName: "HealthClinic", conn: sc}}
	a.filterDialog().show(node, filterProps(NodeTables), "server-one")
	a.filterDialog().Draw(a.screen) // lays the rows out
	return a.filterDialog()
}

// filterFocusStop is the flat Tab stop holding focus: row i's operator is 2i,
// its value 2i+1, the button row 2*len(rows); -1 for none.
func filterFocusStop(d *FilterDialog) int {
	if d.FocusedButton() >= 0 {
		return 2 * len(d.rows)
	}
	for i, r := range d.rows {
		switch {
		case r.op.Focused():
			return 2 * i
		case r.value.Focused():
			return 2*i + 1
		}
	}
	return -1
}

// focusFilterStop focuses flat stop i of a row (filterFocusStop's numbering).
func focusFilterStop(d *FilterDialog, i int) {
	r := d.rows[i/2].row
	r.FocusField(i % 2)
	d.FocusRow(slices.Index(d.Form.Rows(), propsheet.Row(r)))
}

// Every row's widgets must stay inside the dialog's borders at any terminal
// width. recentre clamps the dialog to the screen, and the columns were laid
// out from fixed constants sized for the full 74 — so on a narrow window the
// value fields, the widest column, drew straight through the right border.
func TestFilterDialogRowsFitInsideBorders(t *testing.T) {
	for _, w := range []int{120, 80, 74, 66, 55, 44} {
		d := showTestFilterDialogOnScreen(t, w, 30)
		inner := d.InnerRect()
		last := inner.X + inner.W - 1
		if len(d.rows) == 0 {
			t.Fatalf("width %d: dialog has no rows", w)
		}
		for i := range d.rows {
			r := &d.rows[i]
			// The closing bracket is one past the input area (see
			// InputField.Draw), and the value field is the rightmost widget.
			if right := r.value.Bounds().X + r.value.Width() + 1; right > last {
				t.Errorf("terminal %d: row %d's value field ends at column %d, past the dialog's last inside column %d",
					w, i, right, last)
			}
			if r.op.Bounds().X < inner.X {
				t.Errorf("terminal %d: row %d's operator starts at column %d, left of the dialog at %d", w, i, r.op.Bounds().X, inner.X)
			}
		}
	}
}

// Wide enough for the full dialog means the full column widths — the reflow
// must not shrink anything it doesn't have to.
func TestFilterDialogKeepsFullColumnsWhenItFits(t *testing.T) {
	d := showTestFilterDialogOnScreen(t, 120, 30)
	if d.propColW != filterPropColW || d.opW != filterOpW || d.valueW != filterValueW {
		t.Errorf("columns on a wide terminal = %d/%d/%d, want the full %d/%d/%d",
			d.propColW, d.opW, d.valueW, filterPropColW, filterOpW, filterValueW)
	}
}

func TestFilterDialogBuildsCriteriaFromFilledRowsOnly(t *testing.T) {
	_, d, _ := showTestFilterDialog(t)
	d.rows[0].value.SetValue("cust") // Name contains cust
	d.rows[1].op.SetSelected(2)      // Schema equals
	d.rows[1].value.SetValue("Sales")

	f, badRow, err := d.buildFilter()
	if err != nil {
		t.Fatalf("buildFilter: %v (row %d)", err, badRow)
	}
	if len(f.criteria) != 2 {
		t.Fatalf("got %d criteria, want 2 — empty rows must not become criteria", len(f.criteria))
	}
	if f.criteria[0].op != opContains || f.criteria[0].value != "cust" {
		t.Errorf("criteria[0] = %+v, want Name contains cust", f.criteria[0])
	}
	if f.criteria[1].prop.id != fpSchema || f.criteria[1].op != opEquals {
		t.Errorf("criteria[1] = %+v, want Schema equals", f.criteria[1])
	}
}

// An unparseable date or boolean must be refused before it reaches the
// folder: matching treats one as "nothing matches", so a typo would come
// back as an empty folder rather than an error.
func TestFilterDialogRejectsUnparseableValues(t *testing.T) {
	_, d, _ := showTestFilterDialog(t)
	d.rows[2].value.SetValue("March 4th")
	if _, row, err := d.buildFilter(); err == nil {
		t.Error("a bad Creation Date was accepted")
	} else if row != 2 {
		t.Errorf("bad row = %d, want 2", row)
	}

	d.rows[2].value.SetValue("")
	d.rows[3].value.SetValue("sometimes")
	if _, row, err := d.buildFilter(); err == nil {
		t.Error("a bad Is Memory Optimized value was accepted")
	} else if row != 3 {
		t.Errorf("bad row = %d, want 3", row)
	}
}

// OK with every row empty means "no filter", which applyNodeFilter takes as
// a removal — that's how a filter is cleared with Clear Filter + OK.
func TestFilterDialogEmptyRowsProduceNoFilter(t *testing.T) {
	_, d, node := showTestFilterDialog(t)
	node.data.Filter = &nodeFilter{criteria: []filterCriterion{{prop: nameProp(), op: opContains, value: "x"}}}
	d.clearRows()
	f, _, err := d.buildFilter()
	if err != nil {
		t.Fatalf("buildFilter: %v", err)
	}
	if f.active() {
		t.Fatalf("empty rows produced %v, want no filter", f)
	}
	d.applyAndClose()
	if node.data.Filter != nil {
		t.Error("OK with empty rows must remove the folder's filter")
	}
	if d.Visible() {
		t.Error("OK must close the dialog")
	}
}

// A whitespace-only value must count as an empty row, not as a criterion.
// matchText trims the value it compares, so " " arrived as an empty needle and
// `Contains` matched every row: the folder was labelled "(filtered)" and
// nothing was filtered out.
func TestFilterDialogWhitespaceValueIsNotACriterion(t *testing.T) {
	_, d, node := showTestFilterDialog(t)
	d.rows[0].value.SetValue("   ") // Name contains <spaces>

	f, badRow, err := d.buildFilter()
	if err != nil {
		t.Fatalf("buildFilter: %v (row %d)", err, badRow)
	}
	if f.active() {
		t.Fatalf("a whitespace-only value produced %v, want no filter", f.criteria)
	}

	// The same value through the whole path: OK must leave the folder
	// unfiltered rather than installing a filter that keeps every child.
	d.applyAndClose()
	if node.data.Filter != nil {
		t.Errorf("OK with a whitespace-only value installed %v, want no filter", node.data.Filter.criteria)
	}
}

// A value with real text keeps it, but loses the padding — so the criterion
// the folder holds is the one the summary line and a reopened dialog show.
func TestFilterDialogTrimsCriterionValues(t *testing.T) {
	_, d, _ := showTestFilterDialog(t)
	d.rows[0].value.SetValue("  cust  ")
	f, badRow, err := d.buildFilter()
	if err != nil {
		t.Fatalf("buildFilter: %v (row %d)", err, badRow)
	}
	if len(f.criteria) != 1 || f.criteria[0].value != "cust" {
		t.Errorf("criteria = %+v, want one Name criterion with value %q", f.criteria, "cust")
	}
}

// Reopening the dialog must offer back the filter actually in force,
// operator included — otherwise OK silently rewrites it to the defaults.
func TestFilterDialogSeedsFromExistingFilter(t *testing.T) {
	_, d, node := showTestFilterDialog(t)
	node.data.Filter = &nodeFilter{criteria: []filterCriterion{
		{prop: schemaProp(), op: opNotEquals, value: "dbo"},
	}}
	d.show(node, filterProps(node.data.Type), "server-one")
	if got := d.rows[1].value.Value(); got != "dbo" {
		t.Errorf("Schema value = %q, want dbo", got)
	}
	if got := d.rows[1].ops[d.rows[1].op.Selected()]; got != opNotEquals {
		t.Errorf("Schema operator = %v, want %v", got, opNotEquals)
	}
}

// Tab must reach every widget and the button row and come back round — a
// dialog whose cycle strands focus can only be escaped with the mouse. The
// row is one stop: Right walks it, and leaving it resets OK as the default.
func TestFilterDialogTabCyclesEveryStop(t *testing.T) {
	_, d, _ := showTestFilterDialog(t)
	want := len(d.rows)*2 + 1
	key := func(k tcell.Key) { d.HandleKey(tcell.NewEventKey(k, "", tcell.ModNone)) }
	seen := make(map[int]bool)
	for range want {
		seen[filterFocusStop(d)] = true
		if d.FocusedButton() >= 0 {
			if d.FocusedButton() != filterButtonsOK {
				t.Errorf("the button row was entered on %d, want OK", d.FocusedButton())
			}
			key(tcell.KeyRight) // onto Cancel; Tab off must reset it
		}
		key(tcell.KeyTab)
	}
	if len(seen) != want || seen[-1] {
		t.Errorf("Tab visited %d of %d stops: %v", len(seen), want, seen)
	}
	if filterFocusStop(d) != 0 {
		t.Errorf("after a full cycle stop=%d, want 0", filterFocusStop(d))
	}
	key(tcell.KeyBacktab)
	if d.FocusedButton() != filterButtonsOK {
		t.Errorf("Backtab from the first stop = %d, want the button row on OK", filterFocusStop(d))
	}
}

// Enter opens the focused operator dropdown rather than pressing OK, and
// Escape closes the list rather than the whole dialog — an open list gets
// first refusal of both.
func TestFilterDialogOpenDropDownTakesKeysFirst(t *testing.T) {
	_, d, _ := showTestFilterDialog(t)
	d.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if d.openDropDown() == nil {
		t.Fatal("Enter on the operator dropdown did not open its list")
	}
	if !d.Visible() {
		t.Fatal("Enter pressed OK instead of opening the list")
	}
	d.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
	if d.openDropDown() != nil {
		t.Error("Escape did not close the open list")
	}
	if !d.Visible() {
		t.Error("Escape closed the dialog instead of the open list")
	}
}
