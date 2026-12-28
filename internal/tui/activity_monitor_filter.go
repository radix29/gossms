package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gokit/slicex"
	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/widgets"
)

// activity_monitor_filter.go is the filter of the Activity Monitor's Sessions
// and Block tabs: the field "/" opens over the grid's status bar, which
// filters as it is typed. It narrows the read on screen, runs nothing, and
// outlives a refresh, as does the order a Sessions header click picks.

const (
	amFilterWidth    = 48
	amFilterMinWidth = 8
	amFilterHint     = "Enter apply · Esc cancel"
)

// amFilterID names the Filter cell, for /.
const amFilterID = "filter"

// procFilterTerm is one word of a filter: value, lower-cased, looked for in
// column col, or in every column for -1.
type procFilterTerm struct {
	col   int
	value string
}

// procFilterTerms reads a filter's words. column:value looks in that column,
// its name written without the spaces and underscores a word cannot hold or
// need not repeat (sqltext, wait_resource); spid is the session's column on
// either tab. A colon after anything else (a time, a wait resource) is part of
// the word.
func procFilterTerms(filter string, columns []string) []procFilterTerm {
	plain := strings.NewReplacer(" ", "", "_", "")
	find := func(name string) int {
		return slices.IndexFunc(columns, func(c string) bool {
			c = strings.ToLower(c)
			return plain.Replace(c) == plain.Replace(name) ||
				name == "spid" && (c == "blktree" || c == "session_id")
		})
	}
	var terms []procFilterTerm
	for _, word := range strings.Fields(strings.ToLower(filter)) {
		term := procFilterTerm{col: -1, value: word}
		if name, value, ok := strings.Cut(word, ":"); ok && name != "" {
			if col := find(name); col >= 0 {
				term = procFilterTerm{col: col, value: value}
			}
		}
		if term.value != "" { // else a column's name still being typed
			terms = append(terms, term)
		}
	}
	return terms
}

// procRowMatches reports whether row has every term, in any case. A NULL has
// none, and a statement is matched without the XML it comes wrapped in.
func procRowMatches(set query.ResultSet, row int, terms []procFilterTerm) bool {
	has := func(col int, value string) bool {
		if col >= len(set.Rows[row]) || set.IsNull(row, col) {
			return false
		}
		cell := set.Rows[row][col]
		if body, ok := blockSQLText(cell); ok {
			cell = body
		}
		return strings.Contains(strings.ToLower(cell), value)
	}
	for _, t := range terms {
		if t.col >= 0 {
			if !has(t.col, t.value) {
				return false
			}
		} else if !slices.ContainsFunc(columnIndexes(set), func(col int) bool { return has(col, t.value) }) {
			return false
		}
	}
	return true
}

func columnIndexes(set query.ResultSet) []int {
	cols := make([]int, len(set.Columns))
	for i := range cols {
		cols[i] = i
	}
	return cols
}

// filterProcRows returns the rows of set the filter keeps, and how many of
// them it found: with depths, a tree's, the rows above a found one stay, so a
// blocked session keeps its chain.
func filterProcRows(set query.ResultSet, depths []int, filter string) (keep []int, matched int) {
	terms := procFilterTerms(filter, set.Columns)
	kept := make([]bool, len(set.Rows))
	for row := range set.Rows {
		if !procRowMatches(set, row, terms) {
			continue
		}
		matched++
		kept[row] = true
		if depths == nil {
			continue
		}
		for at, depth := row-1, depths[row]; at >= 0 && depth > 0; at-- {
			if depths[at] < depth {
				kept[at], depth = true, depths[at]
			}
		}
	}
	for row, k := range kept {
		if k {
			keep = append(keep, row)
		}
	}
	return keep, matched
}

// resultRows is set with only rows, in that order.
func resultRows(set query.ResultSet, rows []int) query.ResultSet {
	out := query.ResultSet{Columns: set.Columns, ColumnTypes: set.ColumnTypes, Truncated: set.Truncated,
		Rows: make([][]string, len(rows))}
	for i, row := range rows {
		out.Rows[i] = set.Rows[row]
		for col := range set.Columns {
			if set.IsNull(row, col) {
				out.MarkNull(i, col)
			}
		}
	}
	return out
}

// setRead takes set as the read on screen, for showRows.
func (pt *amProcTab) setRead(set query.ResultSet) {
	pt.read, pt.depths, pt.branches = set, nil, nil
	if pt.proc == activity.BlockProc {
		source := newBlockGridRows(blockDisplaySet(set))
		pt.read, pt.branches = source.ResultSet, source.prefixes
		pt.depths = make([]int, len(source.prefixes))
		for i, prefix := range source.prefixes {
			pt.depths[i] = core.DisplayWidth(prefix) / blockTreePrefixes.LevelWidth
		}
	}
}

// showRows puts the read's rows that pass the filter in the grid, and in
// pt.result, which the row actions index by grid row.
func (pt *amProcTab) showRows() {
	pt.shown, pt.matched = filterProcRows(pt.read, pt.depths, pt.filterText)
	set := resultRows(pt.read, pt.shown)
	var rows controls.RowSource = set
	switch pt.proc {
	case activity.BlockProc:
		source := newBlockGridRows(set)
		source.prefixes = pt.branches
		if len(pt.shown) < len(pt.read.Rows) {
			source.prefixes = blockTreePrefixes.Prefixes(slicex.Map(pt.shown, func(row int) int { return pt.depths[row] }))
		}
		set, rows = source.ResultSet, source
	case activity.WhoIsActiveProc:
		if col := slices.Index(set.Columns, pt.sortCol); col >= 0 {
			pt.shown = slicex.Map(sortSessions(set, col, pt.sortDesc), func(i int) int { return pt.shown[i] })
			set = resultRows(pt.read, pt.shown)
		}
		rows = sessionGridRows{ResultSet: set, sqlCol: slices.Index(set.Columns, "sql_text")}
	}
	display := *pt.result
	display.Sets = slices.Clone(display.Sets)
	display.Sets[0] = set
	pt.result = &display
	// Re-applied per result, like QueryPanel.renderActiveTab, so Options' max
	// cell length reaches this grid.
	pt.grid.SetMaxCellWidth(pt.am.app.cfg.MaxCellLength + 2)
	// Preserving the view, not SetSource: keep dragged widths and the scroll;
	// the caller places the cursor. The source
	// preserves NULLs and keeps Block tree decoration separate from SPIDs.
	// An option can change the
	// columns (Additional Info adds one mid-row); the grid keeps each
	// column's state by name, so the others keep theirs.
	if pt.proc == activity.WhoIsActiveProc {
		pt.showSortable(set.Columns, rows)
	} else {
		pt.grid.SetSourcePreservingView(set.Columns, rows)
	}
	// Re-derived each time: a changed column set (an option toggled) has its
	// numeric columns elsewhere.
	pt.grid.SetColumnAlignments(resultColumnAligns(set))
}

// showSortable gives the Sessions grid rows already in pt's order, so grid row
// i is pt.shown[i]. The grid starts a view of other columns afresh, so the
// widths and cursor column are carried over an option's column here.
func (pt *amProcTab) showSortable(columns []string, rows controls.RowSource) {
	old := pt.grid.Data().Columns
	widths := pt.grid.ColumnWidthOverrides()
	row, col := pt.grid.SelectedCell()
	pt.grid.SetSortedViewPreservingView(controls.GridData{Columns: columns, Rows: rows, Sortable: true},
		slices.Index(columns, pt.sortCol), pt.sortDesc, nil)
	if slices.Equal(old, columns) {
		return
	}
	for i, w := range widths {
		if at := slices.Index(columns, old[i]); w > 0 && at >= 0 {
			pt.grid.SetColumnWidth(at, w)
		}
	}
	if col >= 0 && col < len(old) {
		pt.grid.SetSelectedCell(row, max(0, slices.Index(columns, old[col])))
	}
}

// sortSessions is sortResultSet for sp_WhoIsActive's columns: one of text whose
// every value is a number ("  1,234") sorts as numbers.
func sortSessions(set query.ResultSet, col int, desc bool) []int {
	numbers := query.ResultSet{Columns: []string{""}, ColumnTypes: []string{"decimal"}, Rows: make([][]string, len(set.Rows))}
	all := true
	for i, row := range set.Rows {
		numbers.Rows[i] = []string{""}
		if set.IsNull(i, col) {
			numbers.MarkNull(i, 0)
			continue
		}
		n := strings.ReplaceAll(strings.TrimSpace(row[col]), ",", "")
		_, _, ok := decimalSortKey(n)
		all = all && ok
		numbers.Rows[i][0] = n
	}
	if all {
		set, col = numbers, 0
	}
	perm, _ := sortResultSet(context.Background(), set, col, desc) // fails only on a cancel
	return perm
}

// summary is the status line of the rows on screen: how many and when.
func (pt *amProcTab) summary() string {
	rows := fmt.Sprintf("%d row(s)", len(pt.shown))
	if f := strings.TrimSpace(pt.filterText); f != "" {
		rows = fmt.Sprintf("%d of %d row(s) match %q", pt.matched, len(pt.read.Rows), f)
	}
	return fmt.Sprintf("%s  %s  (%s)", rows, pt.sampleAt.Format("15:04:05"), pt.runName())
}

// setFilter shows the rows text finds, the cursor staying on its row while
// that is one of them.
func (pt *amProcTab) setFilter(text string) {
	if text != pt.filterText {
		pt.filterText = text
		pt.reshow()
	}
}

// sortBy is the Sessions grid's sort request: a header click or its cell menu.
func (pt *amProcTab) sortBy(col int, desc bool) {
	if col < 0 || col >= len(pt.read.Columns) {
		return
	}
	pt.sortCol, pt.sortDesc = pt.read.Columns[col], desc
	pt.reshow()
}

// reshow shows the read on screen again after a change of filter or order.
func (pt *amProcTab) reshow() {
	if pt.grid == nil || pt.result == nil || len(pt.result.Sets) == 0 {
		return // for the first read
	}
	row, col := pt.grid.SelectedCell()
	source := -1
	if row >= 0 && row < len(pt.shown) {
		source = pt.shown[row]
	}
	pt.showRows()
	pt.grid.SetSelectedCell(max(0, slices.Index(pt.shown, source)), col)
	status := pt.status // the run in flight's
	if !pt.busy {
		status = pt.summary()
	}
	pt.setStatus(status)
}

// openFilter opens the field on the filter in force.
func (pt *amProcTab) openFilter() {
	pt.filterBefore = pt.filterText
	pt.filter.SetValue(pt.filterText)
	pt.filterEditing = true
	// The strip or the toolbar may have the tab group's focus.
	pt.am.tabBar().FocusContent(true)
	pt.Focus(pt.focused)
}

// closeFilter gives the keyboard back to the grid, the filter staying.
func (pt *amProcTab) closeFilter() {
	if !pt.filterEditing {
		return
	}
	pt.filterEditing = false
	pt.filter.CancelMouseDrag()
	pt.Focus(pt.focused)
}

// handleFilterKey offers the open field ev. done is false for a key the panel
// handles as ever: Up and Down move through the rows found, F5 refreshes, Tab
// leaves the field.
func (pt *amProcTab) handleFilterKey(ev *tcell.EventKey) (handled, done bool) {
	switch {
	case ev.Key() == tcell.KeyEscape:
		pt.closeFilter()
		pt.setFilter(pt.filterBefore)
		return true, true
	case ev.Key() == tcell.KeyEnter:
		pt.closeFilter()
		return true, true
	case core.TabDirection(ev) != 0:
		pt.closeFilter()
		return false, false
	case pt.filter.HandleKey(ev):
		return true, true
	}
	return false, ev.Key() == tcell.KeyRune // never a tab's shortcut
}

// handleFilterMouse offers the open field ev.
func (pt *amProcTab) handleFilterMouse(ev *tcell.EventMouse) bool {
	if !pt.filterEditing {
		return false
	}
	if pt.filter.HandleMouse(ev) {
		return ev.Buttons() != tcell.ButtonNone // the grid gets every release
	}
	x, y := ev.Position()
	if ev.Buttons() == tcell.ButtonNone || !pt.filter.Bounds().Contains(x, y) {
		return false
	}
	if ev.Buttons() == tcell.Button2 {
		pt.am.app.showClipboardMenu(pt.filter, x, y)
	}
	return true
}

// placeFilter puts the field on the tab's last row, leaving room for its hint
// where it can.
func (pt *amProcTab) placeFilter() {
	pt.filter.SetBounds(pt.rect.X+1, pt.rect.Bottom()-1)
	chrome := pt.filter.Bounds().W - pt.filter.Width()
	pt.filter.SetWidth(max(amFilterMinWidth,
		min(amFilterWidth, pt.rect.W-2-chrome-core.DisplayWidth(amFilterHint)-2)))
}

func (pt *amProcTab) drawFilter(s tcell.Screen) {
	row := core.Rect{X: pt.rect.X, Y: pt.rect.Bottom() - 1, W: pt.rect.W, H: 1}
	ground := theme.StyleGridStatus()
	clipped := core.NewClipScreen(s)
	clipped.SetClip(row)
	core.FillRect(clipped, row, ' ', ground)
	pt.filter.SetToolbarGround(ground)
	pt.filter.Draw(clipped)
	x := pt.filter.Bounds().Right() + 2
	core.DrawTextClipped(clipped, x, row.Y, max(0, row.Right()-1-x), ground, amFilterHint)
}

func (pt *amProcTab) newFilter() *widgets.InputField {
	f := widgets.NewInputField("Filter:", amFilterWidth, false)
	f.OnChange = pt.setFilter
	return f
}
