package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/widgets"

	"github.com/radix29/gossms/internal/slicex"
)

// FilterDialog is Object Explorer's "Filter Settings" dialog: one row per
// property the folder offers (see filterProps), each an operator dropdown and a
// value field. Which rows it shows depends on the folder it was opened on, so
// the widgets are rebuilt on every showing.
//
// Applying is the folder's business: OK hands the assembled filter to
// App.applyNodeFilter, which reloads the folder.
type FilterDialog struct {
	*propsheet.FormDialog
	app *App

	// node is captured at Show time; background refreshes may retire it while
	// the dialog is open, so applyNodeFilter must recheck it.
	node *explorerNode

	rows []filterDialogRow

	// Column widths for this showing, from columnWidths. Fields rather than the
	// constants because a dialog clamped to a narrow terminal lays its rows out
	// inside the width it got.
	propColW int
	opW      int
	valueW   int

	serverName string
	dbName     string
}

// filterDialogRow is one property's widgets plus the operators its kind offers:
// the dropdown shows their names, so the selected index maps back through this
// slice to the operator. row is the form's stop over the pair: Tab walks the
// operator dropdown, then the value field, then the next row's.
type filterDialogRow struct {
	prop  filterProp
	ops   []filterOp
	op    *widgets.DropDown
	value *widgets.InputField
	row   *propsheet.FieldsRow
}

// Column geometry, in columns from the dialog's left text margin: property
// name, operator dropdown, value field. Widths fit the longest property and
// operator names; they apply on a terminal wide enough for the whole dialog,
// and columnWidths shrinks from them on a narrower one.
const (
	filterPropColW  = 21
	filterOpW       = 18
	filterValueW    = 24
	filterDialogW   = 74
	filterButtonsOK = 1 // index of OK in buttons(), the Enter default
)

// Column floors for a dialog clamped narrower than filterDialogW: a property
// name and an operator clip to something still recognisable, and the value field
// keeps enough room to see what was typed.
const (
	filterPropMinW  = 10
	filterOpMinW    = 8
	filterValueMinW = 8
)

// filterRowFixedW is what a FieldsRow puts around the three columns on a row:
// the dropdown's two brackets, the value field's two, and the gap between them.
const filterRowFixedW = 5

// filterButtons are the dialog's buttons; filterButtonsOK indexes OK.
var filterButtons = []string{"Clear Filter", "OK", "Cancel"}

func NewFilterDialog(app *App) *FilterDialog {
	d := &FilterDialog{app: app}
	// No top padding: the Server line sits on the box's first inner row.
	d.FormDialog = propsheet.NewFormDialog("Filter Settings", filterDialogW, 16, propsheet.NewForm(), filterButtons)
	d.PaddingTop = 0
	d.StatusLine = true
	d.DefaultButton = filterButtonsOK
	d.OnButton = d.pressButton
	return d
}

// showFilterDialog opens Filter Settings on a folder node. Folders with no
// filterable properties never reach here — the menu item isn't offered.
func (a *App) showFilterDialog(node *explorerNode) {
	props := filterProps(node.data.Type)
	if len(props) == 0 {
		a.setStatus("This folder can't be filtered")
		return
	}
	sc := resolveConn(node)
	if !a.requireConn(sc) {
		return
	}
	a.filterDialog().show(node, props, sc.Opts.Server)
}

func (d *FilterDialog) show(node *explorerNode, props []filterProp, server string) {
	d.node = node
	d.serverName = server
	d.dbName = node.data.DBName
	d.setMessage("")

	// Sized before the widgets are built: recentre clamps the dialog to the
	// terminal and a widget's width is fixed at construction, so rows built at full
	// width would draw value fields past a clamped dialog's right border.
	d.SetSize(filterDialogW, d.heightFor(len(props)))
	d.propColW, d.opW, d.valueW = d.columnWidths()

	d.rows = make([]filterDialogRow, 0, len(props))
	formRows := []propsheet.Row{d.headerRow()}
	for _, p := range props {
		ops := filterOps(p.kind)
		names := slicex.Map(ops, func(op filterOp) string { return op.String() })
		r := filterDialogRow{
			prop:  p,
			ops:   ops,
			op:    widgets.NewDropDown("", names, d.opW),
			value: widgets.NewInputField("", d.valueW, false),
		}
		r.row = propsheet.NewFieldsRow(p.name, d.propColW, r.op, r.value)
		d.rows = append(d.rows, r)
		formRows = append(formRows, r.row)
	}
	d.seedFrom(node.data.Filter)

	d.Form.Reset()
	d.Form.SetRows(formRows...)
	d.Show()
}

// headerRow is the lines above the criteria: Server (and Database inside one),
// a blank, the "Filter Criteria:" caption and the column captions, which line
// up with the FieldsRow columns.
func (d *FilterDialog) headerRow() *styledLinesRow {
	dim := theme.StyleDialogDim
	h := &styledLinesRow{lines: [][]textSpan{{
		{style: dim, text: "Server:"}, {x: 11, w: max(0, d.InnerRect().W-12), style: theme.StyleDialog, text: d.serverName},
	}}}
	if d.dbName != "" {
		h.lines = append(h.lines, []textSpan{
			{style: dim, text: "Database:"}, {x: 11, w: max(0, d.InnerRect().W-12), style: theme.StyleDialog, text: d.dbName},
		})
	}
	h.lines = append(h.lines, nil, []textSpan{{style: dim, text: "Filter Criteria:"}}, []textSpan{
		{style: dim, text: "Property"},
		{x: d.propColW, w: d.opW + 2, style: dim, text: "Operator"},
		{x: d.propColW + d.opW + 3, w: d.valueW + 2, style: dim, text: "Value"},
	})
	return h
}

func (d *FilterDialog) setMessage(msg string) { d.Status, d.StatusError = msg, msg != "" }

// columnWidths divides the row's usable width between the three columns: the
// full constants when they fit, otherwise shrinking in the order a narrow dialog
// can best afford: property name first (the header still says what it is), then
// the operator, then the value field. Every column stops at its floor, so a
// terminal too narrow even for those overflows; that is ModalDialog's limit.
func (d *FilterDialog) columnWidths() (propColW, opW, valueW int) {
	propColW, opW, valueW = filterPropColW, filterOpW, filterValueW
	// -2 for the text margins either side (FormDialog's PaddingX).
	short := propColW + opW + valueW + filterRowFixedW - (d.InnerRect().W - 2)
	for _, c := range []struct {
		w   *int
		min int
	}{{&propColW, filterPropMinW}, {&opW, filterOpMinW}, {&valueW, filterValueMinW}} {
		if short <= 0 {
			break
		}
		give := min(short, *c.w-c.min)
		*c.w -= give
		short -= give
	}
	return propColW, opW, valueW
}

// seedFrom fills the rows from the folder's current filter, so reopening the
// dialog offers back what is in force. A criterion whose property the folder no
// longer offers is dropped.
func (d *FilterDialog) seedFrom(f *nodeFilter) {
	if !f.active() {
		return
	}
	for _, c := range f.criteria {
		for i := range d.rows {
			r := &d.rows[i]
			if r.prop.id != c.prop.id {
				continue
			}
			for j, op := range r.ops {
				if op == c.op {
					r.op.SetSelected(j)
					break
				}
			}
			r.value.SetValue(c.value)
		}
	}
}

// headerLines is 2 for a folder inside a database (Server + Database), 1 for
// a server-level one (Logins, Databases) that has no database to name.
func (d *FilterDialog) headerLines() int {
	if d.dbName == "" {
		return 1
	}
	return 2
}

// heightFor sizes the dialog to a row count: the header, a blank row, the
// "Filter Criteria:" caption and its column header, one row per property, a
// blank row, the status line and the blank under it, plus the 5 rows
// ModalDialog reserves below. Takes the count rather than len(d.rows) since
// show sizes the dialog before building the rows.
func (d *FilterDialog) heightFor(rows int) int {
	return d.headerLines() + 4 + rows + 2 + 5
}

// openDropDown returns the row's dropdown whose list is open, or nil. An open
// list is drawn last and gets first refusal of every event.
func (d *FilterDialog) openDropDown() *widgets.DropDown {
	for i := range d.rows {
		if d.rows[i].op.OverlayActive() {
			return d.rows[i].op
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Actions
// ---------------------------------------------------------------------------

// buildFilter assembles the rows into a filter, or reports the first row whose
// value the criterion's kind can't parse. A nil filter with no error means
// every row was empty: "no filter", which OK applies as a removal.
//
// Values are trimmed here, making a whitespace-only row count as empty.
// Matching trims too, so an untrimmed " " would reach matchText as an empty
// needle, making `Contains` true of every row: the folder would get the
// "(filtered)" label and filter nothing.
func (d *FilterDialog) buildFilter() (*nodeFilter, int, error) {
	f := &nodeFilter{}
	for i := range d.rows {
		r := &d.rows[i]
		val := strings.TrimSpace(r.value.Value())
		if val == "" {
			continue
		}
		op := r.ops[r.op.Selected()]
		switch r.prop.kind {
		case filterDate:
			if _, err := parseFilterDate(val); err != nil {
				return nil, i, fmt.Errorf("%s: enter a date as %s", r.prop.name, filterDateLayout)
			}
		case filterBool:
			if _, err := parseFilterBool(val); err != nil {
				return nil, i, fmt.Errorf("%s: enter True or False", r.prop.name)
			}
		}
		f.criteria = append(f.criteria, filterCriterion{prop: r.prop, op: op, value: val})
	}
	if !f.active() {
		return nil, -1, nil
	}
	return f, -1, nil
}

func (d *FilterDialog) applyAndClose() {
	f, badRow, err := d.buildFilter()
	if err != nil {
		d.setMessage(err.Error())
		d.focusValue(badRow)
		return
	}
	d.app.applyNodeFilter(d.node, f)
	d.Hide()
}

// clearRows empties every value field. The filter itself isn't touched until OK,
// as in SSMS.
func (d *FilterDialog) clearRows() {
	for i := range d.rows {
		d.rows[i].value.SetValue("")
		d.rows[i].op.SetSelected(0)
	}
	d.setMessage("")
}

// focusValue moves focus to row i's value field, off the button row too.
func (d *FilterDialog) focusValue(i int) {
	r := d.rows[i].row
	r.FocusField(1)
	d.FocusRow(slices.Index(d.Form.Rows(), propsheet.Row(r)))
}

func (d *FilterDialog) pressButton(i int) {
	switch i {
	case 0:
		d.clearRows()
	case filterButtonsOK:
		d.applyAndClose()
	default:
		d.Hide()
	}
}
