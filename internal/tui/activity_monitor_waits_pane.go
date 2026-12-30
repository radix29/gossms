package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/theme"
)

// waitsFocus names the Waits tab's panes, in F6 order.
type waitsFocus int

const (
	waitsFocusCharts waitsFocus = iota
	waitsFocusTypes
	waitsFocusTasks
	waitsFocusCount
)

// waitsAllTypes is the wait-type grid's total row: no filter on the tasks.
const waitsAllTypes = "(All waits)"

// waitsStatementCol is the task grid's column that hovers and opens as SQL.
const waitsStatementCol = "statement"

// waitsRatioCol is the wait-type grid's rate now as a multiple of its average.
const waitsRatioCol = "now/avg"

var (
	waitTypeSet = query.ResultSet{
		Columns:     []string{"wait type", "category", "waiting", "avg ms/s", "% total", "now ms/s", waitsRatioCol, "waits/s", "ms/wait", "signal %", "what it means"},
		ColumnTypes: []string{"nvarchar", "nvarchar", "int", "int", "decimal", "int", "decimal", "decimal", "decimal", "int", "nvarchar"},
	}
	waitTaskSet = query.ResultSet{
		Columns:     []string{"session", "wait type", "tasks", "waited ms", "blocked by", "database", "application", waitsStatementCol},
		ColumnTypes: []string{"int", "nvarchar", "int", "int", "int", "nvarchar", "nvarchar", "nvarchar"},
	}
)

// amWaitsPane is the Waits tab: the chart canvas over the ranked wait types over
// the tasks waiting now. The highlighted wait type filters the tasks; choosing
// it again goes back to the total row, which filters nothing.
//
// Both grids refresh on a timer, which would close an open menu or hover and
// drop a selection being copied, so a grid in use keeps its rows until it is let
// go (held, sync).
type amWaitsPane struct {
	*containers.ReportRegions[waitsFocus]
	am     *ActivityMonitor
	killer *sessionKiller
	charts *amWaitsCharts
	types  *controls.DataGrid
	tasks  *controls.DataGrid

	// selected is the filtering wait type, waitsAllTypes for none. Kept by name:
	// the ranking moves under the highlight as samples arrive.
	selected string
	// stats, all and seconds are the newest statistics, which rankTypes turns
	// into rows with the tasks in read, the newest reading of those; the dirty
	// flags say a grid does not show its own yet. view is the reading the task
	// grid shows, older than read while it is held, and shown the grid's rows of
	// it.
	stats                 []*waitTypeStat
	all                   *waitTypeStat
	seconds               float64
	read, view            activity.WaitingTasks
	typesDirty, taskDirty bool
	shown                 []gosmo.WaitingTaskGroup

	// split is the bar under the charts, and autoRatio where SetBounds last put
	// it: at another ratio the user has moved it.
	split     *layout.Splitter
	autoRatio float64

	// chartTypes are the wait types TOP WAIT TYPES plots, by colour
	// (topWaitSeries).
	chartTypes [waitTopTypes]string
}

func newAMWaitsPane(am *ActivityMonitor) *amWaitsPane {
	p := &amWaitsPane{am: am, selected: waitsAllTypes, charts: &amWaitsCharts{amCanvasPage: newAMCanvasPage(am, amTabWaits)}}
	p.killer = am.newDashboardKiller()
	p.types, p.tasks = am.newLiveGrid(), am.newLiveGrid()
	p.types.SetRowSelect(true)
	p.types.OnSelectRow = p.selectType
	p.types.OnSelectedRowClick = func(int) { p.clearFilter() }
	p.tasks.OnMenuItems = func() []controls.MenuItem { return p.killer.menuItems(p.selectedSession()) }

	split := layout.NewStackSplitter("")
	p.split = split
	chartNode := &containers.ReportNode{Child: p.charts}
	typeNode := &containers.ReportNode{Child: p.types, Title: p.typesTitle, Compact: true, TitleMinRows: 6}
	taskNode := &containers.ReportNode{Child: p.tasks}
	p.ReportRegions = containers.NewReportRegions(&containers.ReportNode{
		Splitter: split, First: chartNode,
		Second: &containers.ReportNode{
			Splitter: layout.NewStackSplitter(""), First: typeNode,
			Second: &containers.ReportNode{
				Measure: p.adviceRows, MinRows: 2, MaxShare: 0.4, ShowAbove: 6, First: &containers.ReportNode{Title: p.tasksTitle, TitleMinRows: 2, Paint: p.drawAdvice},
				Second: taskNode,
			},
		},
	},
		containers.ReportStop[waitsFocus]{ID: waitsFocusCharts, Node: chartNode},
		containers.ReportStop[waitsFocus]{ID: waitsFocusTypes, Node: typeNode},
		containers.ReportStop[waitsFocus]{ID: waitsFocusTasks, Node: taskNode})
	return p
}

// waitsChartRatio is the charts' share of the tab: the first chart row whole on a
// 50-row terminal.
const waitsChartRatio = 0.42

// waitsGridRows is the height both grids and the bar between them get before the
// charts take their share, and waitsChartMinRows what stays for the charts.
const (
	waitsGridRows     = 14
	waitsChartMinRows = 4
)

// SetBounds places the bar under the charts until the user moves it. By share
// alone the grids had no room for a row on an 80x24 terminal, only headers and
// status; the charts scroll.
func (p *amWaitsPane) SetBounds(x, y, w, h int) {
	if h > 0 && (p.autoRatio == 0 || p.split.Ratio() == p.autoRatio) {
		ratio := waitsChartRatio
		if at := max(waitsChartMinRows, h-waitsGridRows-1); at < int(float64(h)*ratio) {
			ratio = (float64(at) + 0.5) / float64(h) // the cell's middle, as a drag sets it
		}
		p.split.SetRatio(ratio)
		p.autoRatio = p.split.Ratio()
	}
	p.ReportRegions.SetBounds(x, y, w, h)
}

// newLiveGrid builds a grid the collector refreshes, with the Sessions
// tab's behaviour: cell cursor, hover,
// clipboard, and a statement opening in its own SQL editor.
func (am *ActivityMonitor) newLiveGrid() *controls.DataGrid {
	g := controls.NewDataGrid()
	g.SetCellCursor(true)
	g.SetCellTooltips(true)
	g.SetFrameEdges(true, true)
	g.SetFrameBottom(true)
	g.SetStatusStyle(theme.StyleGridStatus)
	g.OnCopyRequest = am.app.copyWithStatus
	g.OnShowValue = func(_ int, column, value string) bool {
		if column == waitsStatementCol && strings.TrimSpace(value) != "" {
			return am.app.openValuePanel(column, format.LangSQL, value)
		}
		return am.app.openCellValuePanel("", column, value)
	}
	return g
}

// HandleKey keeps Tab for the Activity Monitor's tabs, as on its other pages,
// moves between the panes with F6, and lets Enter or Space drop the filter as a
// second click does.
func (p *amWaitsPane) HandleKey(ev *tcell.EventKey) bool {
	if !p.OverlayActive() {
		if core.TabDirection(ev) != 0 {
			return false
		}
		if ev.Key() == tcell.KeyF6 {
			p.Select((p.Selected() + 1) % waitsFocusCount)
			return true
		}
		if p.Selected() == waitsFocusTypes && (ev.Key() == tcell.KeyEnter || core.EvRune(ev) == ' ') &&
			!core.IsContextMenuKey(ev) { // Ctrl+Space opens the grid's menu
			p.clearFilter()
			return true
		}
	}
	return p.ReportRegions.HandleKey(ev)
}

// release drops the readings, which hold statement texts.
func (p *amWaitsPane) release() {
	p.stats, p.all, p.shown = nil, nil, nil
	p.read, p.view = activity.WaitingTasks{}, activity.WaitingTasks{}
	p.typesDirty, p.taskDirty = false, false
	p.types.SetView(controls.GridData{})
	p.tasks.SetView(controls.GridData{})
}

// Focus passes on losing the focus once. The tab group repeats it on every draw
// of an unfocused panel, and each time would close the hover being read.
func (p *amWaitsPane) Focus(on bool) {
	if on || p.Focused() {
		p.ReportRegions.Focus(on)
	}
}

// DrawContent installs what arrived while a grid was held, then draws.
func (p *amWaitsPane) DrawContent(s tcell.Screen) {
	p.sync()
	p.ReportRegions.DrawContent(s)
}

// setTypes takes the wait types' newest statistics and their total.
func (p *amWaitsPane) setTypes(stats []*waitTypeStat, all *waitTypeStat, seconds float64) {
	p.stats, p.all, p.seconds, p.typesDirty = stats, all, seconds, true
	p.sync()
}

// setTasks takes a new reading of what waits now.
func (p *amWaitsPane) setTasks(w activity.WaitingTasks) {
	p.read, p.taskDirty = w, true
	p.typesDirty = p.all != nil // their waiting counts
	p.sync()
}

// rankTypes ranks the wait types by the time waited, then by the tasks waiting
// now: on the first sample no time is known yet. A selected type with neither
// stays, rather than leave the filter without its row; so it is ranked when
// shown, by the selection of that moment.
func (p *amWaitsPane) rankTypes() [][]string {
	waiting := map[string]int{}
	total := 0
	stats := slices.Clone(p.stats)
	add := func(name string) {
		if name != waitsAllTypes && !slices.ContainsFunc(stats, func(st *waitTypeStat) bool { return st.name == name }) {
			stats = append(stats, &waitTypeStat{name: name})
		}
	}
	for _, t := range p.read.Rows {
		waiting[t.WaitType] += t.Tasks
		total += t.Tasks
		add(t.WaitType)
	}
	add(p.selected)
	slices.SortStableFunc(stats, func(a, b *waitTypeStat) int {
		return cmp.Or(cmp.Compare(b.ms, a.ms), cmp.Compare(waiting[b.name], waiting[a.name]), cmp.Compare(a.name, b.name))
	})
	rows := [][]string{p.all.row("", "Every wait type, idle waits left out", total, p.all.ms, p.seconds)}
	for _, st := range stats {
		a, _ := activity.WaitAdviceFor(st.name)
		rows = append(rows, st.row(activity.WaitCategoryNames[activity.WaitCategoryOf(st.name)], a.Meaning,
			waiting[st.name], p.all.ms, p.seconds))
	}
	return rows
}

// held reports whether replacing g's rows would take something from the user: a
// menu, a hover, a drag, or a selection of several cells.
func (p *amWaitsPane) held(g *controls.DataGrid) bool {
	_, c0, _, c1 := g.SelectionBounds()
	return liveGridHeld(p.InteractionBusy(), g) ||
		(g == p.tasks && c0 != c1) // the types grid always selects a row whole
}

// liveGridHeld is held for any grid of a timed page; busy is its page's
// InteractionBusy. A selection across columns is the caller's to add.
func liveGridHeld(busy bool, g *controls.DataGrid) bool {
	return busy || g.CellTooltipShown() || g.SelectedRowCount() > 1
}

// sync shows the newest readings in the grids that are not held.
func (p *amWaitsPane) sync() {
	if p.typesDirty && !p.held(p.types) {
		p.showTypes()
	}
	if p.taskDirty && !p.held(p.tasks) {
		p.showTasks()
	}
	p.types.SetStatus(p.typesStatus())
	p.tasks.SetStatus(p.tasksStatus())
}

func (p *amWaitsPane) showTypes() {
	set, rows := waitTypeSet, p.rankTypes()
	set.Rows = rows
	p.types.SetMaxCellWidth(p.am.app.cfg.MaxCellLength + 2)
	p.types.SetView(controls.GridData{
		Columns: set.Columns, Rows: set, RowKey: func(i int) any { return rows[i][0] }, Sortable: true, FillLastColumn: true,
		Compare: waitTypeCompare,
	})
	p.types.SetColumnAlignments(resultColumnAligns(set))
	p.typesDirty = false
}

// selectType filters the waiting tasks to the wait type on row.
func (p *amWaitsPane) selectType(row int) {
	cells := p.types.Row(row)
	if len(cells) == 0 || cells[0] == p.selected {
		return
	}
	p.selected = cells[0]
	p.showTasks()
	p.tasks.SetStatus(p.tasksStatus())
}

// clearFilter highlights the total row, which filters nothing.
func (p *amWaitsPane) clearFilter() {
	if p.selected == waitsAllTypes {
		return
	}
	for i := range p.types.Data().Rows.Len() {
		if p.types.Row(i)[0] == waitsAllTypes {
			p.types.SetSelectedRow(i)
			p.selectType(i)
			return
		}
	}
}

// showTasks puts the newest reading's tasks of the selected type in the grid.
func (p *amWaitsPane) showTasks() {
	set := waitTaskSet
	p.view, p.shown = p.read, nil
	for _, t := range p.view.Rows {
		if p.selected == waitsAllTypes || t.WaitType == p.selected {
			p.shown = append(p.shown, t)
			set.Rows = append(set.Rows, waitTaskRow(t))
		}
	}
	shown := p.shown
	p.tasks.SetMaxCellWidth(p.am.app.cfg.MaxCellLength + 2)
	p.tasks.SetView(controls.GridData{
		Columns: set.Columns, Rows: waitTaskRows{set}, Sortable: true, FillLastColumn: true,
		RowKey: func(i int) any {
			return struct {
				session, request int
				wait             string
			}{shown[i].SessionID, shown[i].RequestID, shown[i].WaitType}
		},
	})
	p.tasks.SetColumnAlignments(resultColumnAligns(set))
	p.taskDirty = false
}

// waitTaskRow is t in waitTaskSet's columns.
func waitTaskRow(t gosmo.WaitingTaskGroup) []string {
	session, blocker := "", ""
	if t.SessionID != 0 { // 0: a task no worker thread has taken yet
		session = strconv.Itoa(t.SessionID)
	}
	// -4 and -5 are latch owners the server cannot name.
	if t.BlockingSessionID != 0 && t.BlockingSessionID > -4 {
		blocker = strconv.Itoa(t.BlockingSessionID)
	}
	return []string{session, t.WaitType, strconv.Itoa(t.Tasks), strconv.FormatInt(t.WaitDurationMs, 10), blocker,
		t.DatabaseName, t.ProgramName, strings.TrimSpace(t.Statement)}
}

// selectedSession is the session of the task grid's sole selected row.
func (p *amWaitsPane) selectedSession() (int, bool) {
	rows := p.tasks.SelectedRows()
	if len(rows) != 1 {
		return 0, false
	}
	i := p.tasks.SourceRow(rows[0])
	if i < 0 || i >= len(p.shown) || p.shown[i].SessionID == 0 {
		return 0, false
	}
	return p.shown[i].SessionID, true
}

// waitTypeCompare orders the now/avg column, whose "10.0x" is no number to the
// grid's own order.
func waitTypeCompare(col int) func(a, b string) int {
	if waitTypeSet.Columns[col] != waitsRatioCol {
		return nil
	}
	ratio := func(s string) float64 {
		v, _ := strconv.ParseFloat(strings.TrimSuffix(s, "x"), 64)
		return v
	}
	return func(a, b string) int { return cmp.Compare(ratio(a), ratio(b)) }
}

// waitsHeld is what a grid's status adds while newer rows wait for it.
const waitsHeld = " (held while in use)"

func (p *amWaitsPane) typesStatus() string {
	if p.all == nil {
		return ""
	}
	status := fmt.Sprintf("%d wait types", p.types.Data().Rows.Len()-1)
	if p.typesDirty {
		status += waitsHeld
	}
	return status
}

// tasksStatus is the task grid's status: how many wait and when that was read. A
// failed read is the collector's, reported above the tabs' content.
func (p *amWaitsPane) tasksStatus() string {
	if p.view.At.IsZero() {
		return "Not read yet"
	}
	status := fmt.Sprintf("%d waiting", len(p.shown))
	if len(p.shown) == 0 {
		status = "Nothing is waiting"
	}
	// Also with rows: a short pane has no title to say they are filtered.
	if p.selected != waitsAllTypes {
		status += " on " + p.selected
	}
	status += " at " + p.view.At.Format("15:04:05")
	if p.taskDirty {
		status += waitsHeld
	}
	return status
}

func (p *amWaitsPane) typesTitle() string {
	if p.seconds == 0 { // rates need a second sample
		return "TOP WAIT TYPES"
	}
	return "TOP WAIT TYPES - LAST " + waitSpan(p.seconds)
}

func (p *amWaitsPane) tasksTitle() string {
	if p.selected == waitsAllTypes {
		return "WAITING NOW"
	}
	return fmt.Sprintf("WAITING NOW - %s (%d of %d)", p.selected, len(p.shown), len(p.view.Rows))
}

// advice says what to look at for the selected wait type.
func (p *amWaitsPane) advice() string {
	if p.selected == waitsAllTypes {
		return "Select a wait type above to see only its tasks and what to check; click it again to see them all."
	}
	return waitCheck(p.selected)
}

// adviceRows is the height of the tasks' title and the advice under it, wrapped:
// beside Object Explorer it is wider than the pane.
func (p *amWaitsPane) adviceRows(width int) int {
	return 1 + len(core.WrapParagraphs(p.advice(), width-2))
}

func (p *amWaitsPane) drawAdvice(s tcell.Screen, r core.Rect) {
	core.FillRect(s, r, ' ', theme.StylePanel())
	for i, line := range core.WrapParagraphsLimit(p.advice(), r.W-2, r.H) {
		core.DrawTextClipped(s, r.X+1, r.Y+i, r.W-2, theme.StylePanel(), line)
	}
}

// waitTaskRows hovers a statement in full even when its cell fits, as Sessions
// does.
type waitTaskRows struct{ query.ResultSet }

func (t waitTaskRows) CellTooltip(row, col int) string {
	if row < 0 || row >= len(t.Rows) || col < 0 || col >= len(t.Columns) || t.Columns[col] != waitsStatementCol {
		return ""
	}
	return t.Rows[row][col]
}

var _ controls.CellTooltipSource = waitTaskRows{}

// amWaitsCharts makes the dashboard canvas a focus stop beside the grids.
type amWaitsCharts struct {
	*amCanvasPage
	focused bool
}

func (c *amWaitsCharts) Focus(v bool)  { c.focused = v }
func (c *amWaitsCharts) Focused() bool { return c.focused }
