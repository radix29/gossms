package tui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/widgets"

	"github.com/gdamore/tcell/v3"
)

// ssis_operations_panel.go is the Integration Services catalog's Active
// Operations and reports in one panel per server: a list of operations, and for
// one of them its messages, executables or parameters. SSMS has a dialog for the
// first and a web report for each of the rest. The rows are in
// ssis_operations_rows.go.

// ssisOpsLimit is how many operations one read returns, newest first.
const ssisOpsLimit = 1000

// ssisMessageLimit is how many of an operation's messages opening it reads, the
// newest. Following it adds to them.
const ssisMessageLimit = 5000

// ssisFollowPeriod is how often an operation still running is read again while
// it is open.
const ssisFollowPeriod = 3 * time.Second

// ssisOpsKind is what the list holds.
type ssisOpsKind int

const (
	ssisOpsActive ssisOpsKind = iota
	ssisOpsExecutions
	ssisOpsValidations
	ssisOpsAll
)

func (k ssisOpsKind) String() string {
	return [...]string{"Active operations", "Executions", "Validations", "All operations"}[k]
}

// ssisActiveStatuses are an operation's from its start until it has ended. One
// only created is not active: an execution whose start was refused stays so.
var ssisActiveStatuses = []gosmo.SSISStatus{gosmo.SSISStatusRunning, gosmo.SSISStatusPending, gosmo.SSISStatusStopping}

// ssisOpsView is what the list is of: a kind, and for executions and
// validations a folder, a project or a package they are narrowed to.
type ssisOpsView struct {
	kind                 ssisOpsKind
	folder, project, pkg string
}

func (v ssisOpsView) scope() string {
	parts := []string{}
	for _, s := range []string{v.folder, v.project, v.pkg} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\\")
}

// ssisOpsPeriods are the list's periods; zero is all.
var ssisOpsPeriods = []time.Duration{time.Hour, 24 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour, 0}

func ssisPeriodText(d time.Duration) string {
	switch {
	case d == 0:
		return "All"
	case d == time.Hour:
		return "Last hour"
	case d == 24*time.Hour:
		return "Last 24 hours"
	}
	return fmt.Sprintf("Last %d days", d/(24*time.Hour))
}

// ssisOpsDrill is what is shown of the one operation opened.
type ssisOpsDrill int

const (
	ssisDrillMessages ssisOpsDrill = iota
	ssisDrillErrors
	ssisDrillExecutables
	ssisDrillParameters
)

func (d ssisOpsDrill) String() string {
	return [...]string{"All messages", "Errors and warnings", "Executables", "Parameters"}[d]
}

// Toolbar cell indexes, in the order NewSSISOperationsPanel builds them.
const (
	soToolBack = iota
	soToolKind
	soToolPeriod
	soToolDrill
	soToolRefresh
	soToolStop
	soToolExport
)

const soIDRefresh = "refresh"

// SSISOperationsPanel is the Integration Services operations panel.
type SSISOperationsPanel struct {
	*containers.GridDetailView

	app  *App
	conn *db.ServerConn

	view   ssisOpsView
	period time.Duration

	// open is the operation shown, 0 for the list; op is it as last read, and
	// drill what of it.
	open  int64
	op    *ssisOpRow
	drill ssisOpsDrill

	// entries is what the last read returned, shown the part the filter keeps.
	columns        []string
	entries, shown []ssisRowText
	truncated      bool
	messages       ssisMessageSpan // the ones in entries

	filter *widgets.InputField

	// read guards the read in flight; Close cancels it. follow is the timer that
	// reads a running operation again.
	read   latest
	follow *time.Timer
	busy   bool
	closed bool
}

// NewSSISOperationsPanel creates the panel. Nothing is read until Load runs.
func NewSSISOperationsPanel(app *App, sc *db.ServerConn, view ssisOpsView) *SSISOperationsPanel {
	p := new(SSISOperationsPanel{
		GridDetailView: newViewerPanel(app, "─── Selected row ─── "+layout.ResizeHint, 0.7),
		app:            app,
		conn:           sc,
		view:           view,
		period:         ssisOpsPeriods[2],
		filter:         widgets.NewInputField(logFilterLabel, logFilterWidth, false),
	})
	p.Field = p.filter
	p.filter.OnChange = func(string) { p.applyFilter() }
	p.ToolsDisabled = func() bool { return p.busy }
	p.OnFieldMenu = func(field *widgets.InputField, x, y int) {
		app.showClipboardMenu(field, x, y)
		app.contextMenu.MarkContext()
	}
	p.Details.Empty = "Nothing selected"
	p.Details.Key = func() any {
		if row, ok := p.selected(); ok {
			return row.key
		}
		return nil
	}
	p.Details.Lines = func(width int) []string {
		if row, ok := p.selected(); ok {
			return row.lines(width)
		}
		return nil
	}
	p.Grid.SetFillLastColumn(true)
	p.Grid.SetMaxCellWidth(60) // a folder\project\package path whole
	p.Grid.OnRowDoubleClick = func(int) { p.openSelected() }
	p.Grid.OnMenuItems = func() []controls.MenuItem {
		row, ok := p.selected()
		if !ok || row.op == nil {
			return nil
		}
		return []controls.MenuItem{
			{Label: "Messages", Action: p.openSelected},
			{Label: "Stop...", Action: p.stop, Enabled: func() bool { return row.op.stoppable() }},
		}
	}
	p.Tools.Cells = []controls.ToolCell{
		{Label: "◂ Back", Action: p.back},
		{Action: p.showKindMenu},
		{Action: p.showPeriodMenu},
		{Action: p.showDrillMenu},
		{ID: soIDRefresh, Label: "Refresh", Action: p.Load},
		{Label: "Stop...", Action: p.stop, Gate: func() (bool, string) {
			op := p.target()
			return op != nil && op.stoppable(), "Select an execution or a validation that is running"
		}},
		{Label: "Export...", Action: p.export},
	}
	p.Tools.Disabled = func(int) bool { return p.busy }
	p.Tools.Status = p.Grid.SetStatus
	p.labelTools()
	return p
}

// Title returns the panel's tab title (Panel interface).
func (p *SSISOperationsPanel) Title() string { return "SSIS Operations — " + p.conn.Opts.Server }

// SetActive marks this panel focused (Activatable interface).
func (p *SSISOperationsPanel) SetActive(v bool) { p.Focus(v) }

// Close cancels any read in flight and rejects its queued result.
func (p *SSISOperationsPanel) Close() {
	p.closed = true
	p.CancelMouseDrag()
	p.stopFollowing()
	p.read.Abandon()
}

// Draw renders the panel (Panel interface).
func (p *SSISOperationsPanel) Draw(s tcell.Screen) {
	p.DrawContent(s)
	p.DrawOverlay(s)
}

// HandleKey opens the selected operation on Enter and goes back to the list on
// Escape or Backspace, ahead of the grid's own keys.
func (p *SSISOperationsPanel) HandleKey(ev *tcell.EventKey) bool {
	if !p.OverlayActive() && !p.FieldFocused() {
		switch ev.Key() {
		case tcell.KeyEnter:
			if p.open == 0 {
				p.openSelected()
				return true
			}
		case tcell.KeyEscape, tcell.KeyBackspace:
			if p.open != 0 {
				p.back()
				return true
			}
		}
	}
	return viewerHandleKey(p.GridDetailView, ev, soIDRefresh, p.applyFilter)
}

// labelTools names the selectors by what they are on, and leaves out the cells
// the list, or the one operation, has no use for.
func (p *SSISOperationsPanel) labelTools() {
	cells := p.Tools.Cells
	back, kind, period, drill := "", "", "", ""
	if p.open != 0 {
		back = "◂ Back"
		drill = "Show: " + p.drill.String() + " ▾"
	} else {
		kind = "Show: " + p.view.kind.String() + " ▾"
		if p.view.kind != ssisOpsActive {
			period = "Period: " + ssisPeriodText(p.period) + " ▾"
		}
	}
	cells[soToolBack].Label, cells[soToolKind].Label = back, kind
	cells[soToolPeriod].Label, cells[soToolDrill].Label = period, drill
}

func (p *SSISOperationsPanel) showKindMenu() {
	kinds := []ssisOpsKind{ssisOpsActive, ssisOpsExecutions, ssisOpsValidations, ssisOpsAll}
	p.Tools.ShowMenu(p.app.contextMenu, soToolKind, p.Bounds(), controls.ChoiceItems(kinds, p.view.kind,
		ssisOpsKind.String, func(k ssisOpsKind) {
			// The whole catalog's: a list narrowed to a package comes from its menu.
			p.Show(ssisOpsView{kind: k}, 0)
		}))
}

func (p *SSISOperationsPanel) showPeriodMenu() {
	p.Tools.ShowMenu(p.app.contextMenu, soToolPeriod, p.Bounds(), controls.ChoiceItems(ssisOpsPeriods, p.period,
		ssisPeriodText, func(d time.Duration) {
			p.period = d
			p.Load()
		}))
}

func (p *SSISOperationsPanel) showDrillMenu() {
	drills := []ssisOpsDrill{ssisDrillMessages, ssisDrillErrors}
	if p.op != nil && p.op.typ == gosmo.SSISOpExecute {
		drills = append(drills, ssisDrillExecutables, ssisDrillParameters)
	}
	p.Tools.ShowMenu(p.app.contextMenu, soToolDrill, p.Bounds(), controls.ChoiceItems(drills, p.drill,
		ssisOpsDrill.String, func(d ssisOpsDrill) {
			p.drill = d
			p.clear()
			p.Load()
		}))
}

// Show points the panel at a list, or at one operation of it.
func (p *SSISOperationsPanel) Show(view ssisOpsView, open int64) {
	p.view, p.open, p.op, p.drill = view, open, nil, ssisDrillMessages
	p.filter.SetValue("")
	p.clear()
	p.Load()
}

// clear empties the grid, before a read of something else.
func (p *SSISOperationsPanel) clear() {
	p.columns, p.entries, p.shown, p.truncated, p.messages = nil, nil, nil, false, ssisMessageSpan{}
	p.Details.Invalidate()
	p.Grid.SetData(nil, nil)
}

func (p *SSISOperationsPanel) back() { p.Show(p.view, 0) }

func (p *SSISOperationsPanel) openSelected() {
	if row, ok := p.selected(); ok && row.op != nil && !p.busy {
		p.Show(p.view, row.op.id)
	}
}

// target is the operation Stop acts on: the open one, or the selected.
func (p *SSISOperationsPanel) target() *ssisOpRow {
	if p.open != 0 {
		return p.op
	}
	if row, ok := p.selected(); ok {
		return row.op
	}
	return nil
}

func (p *SSISOperationsPanel) stopFollowing() {
	if p.follow != nil {
		p.follow.Stop()
		p.follow = nil
	}
}

// Load reads what the panel shows, in the background. A read of the same rows
// keeps the cursor where it is.
func (p *SSISOperationsPanel) Load() { p.load(ssisMessageSpan{}) }

// load is Load, reading of a running operation only the messages after the ones
// shown: all of them again every few seconds is slow on a long run.
func (p *SSISOperationsPanel) load(shown ssisMessageSpan) {
	p.stopFollowing()
	p.labelTools()
	if !p.app.isConnected(p.conn) {
		p.read.Abandon() // its messages may go after the ones cleared here
		p.busy = false
		p.clear()
		p.Grid.SetStatus("Not connected")
		return
	}
	ctx, seq := p.read.BeginTimeout(p.conn.Server.Context(), logReadTimeout)
	p.busy = true
	if len(p.entries) == 0 {
		p.Grid.SetStatus("Reading the catalog...")
	}
	sc, view, period, open, drill := p.conn, p.view, p.period, p.open, p.drill
	// safegoRepair for LogViewer.Load's reason: a panic never reaches the callback
	// that clears busy, which gates the toolbar.
	p.app.safegoRepair("reading Integration Services operations", func() {
		if p.read.Done(seq) {
			p.busy = false
			p.Grid.SetStatus("Read stopped unexpectedly — see the log for details")
		}
	}, func() {
		var r ssisOpsRead
		var err error
		if open != 0 {
			r, err = readSSISOperation(ctx, sc, open, drill, shown)
		} else {
			r, err = readSSISOperations(ctx, sc, view, period)
		}
		p.app.postAndWake(func() {
			if !p.read.Done(seq) {
				return
			}
			p.busy = false
			if err != nil {
				p.clear()
				p.Grid.SetError(displayError(err))
				return
			}
			// The Details reread when it started say that it runs.
			ended := p.op != nil && r.op != nil && p.op.id == r.op.id && p.op.status.Active() && !r.op.status.Active()
			if r.more {
				r.rows = append(p.entries, r.rows...)
			}
			p.op, p.columns, p.entries, p.truncated, p.messages = r.op, r.columns, r.rows, r.truncated, r.messages
			if ended {
				p.app.staleSSISRuns(p.conn)
			}
			p.applyFilter()
			if p.op != nil && p.op.status.Active() {
				p.followSoon()
			}
		})
	})
}

// followSoon reads the open operation again shortly, for as long as it runs and
// the panel stays on it.
func (p *SSISOperationsPanel) followSoon() {
	open := p.open
	p.follow = time.AfterFunc(ssisFollowPeriod, func() {
		p.app.postAndWake(func() {
			if !p.closed && !p.busy && p.open == open {
				p.load(p.messages)
			}
		})
	})
}

// applyFilter rebuilds the grid from the rows holding the filter's text in any
// column.
func (p *SSISOperationsPanel) applyFilter() {
	before, had := p.selected()
	p.Details.Invalidate()
	needle := strings.ToLower(strings.TrimSpace(p.filter.Value()))
	p.shown = nil
	var rows [][]string
	for _, r := range p.entries {
		if needle == "" || strings.Contains(strings.ToLower(strings.Join(r.cells, "\n")), needle) {
			p.shown = append(p.shown, r)
			rows = append(rows, r.cells)
		}
	}
	if p.columns != nil {
		redrawGrid(p.Grid, p.columns, rows)
	}
	// The list is newest first and drops what has ended, so an operation moves:
	// the cursor goes with it, or Stop would name another one.
	if had {
		if i := slices.IndexFunc(p.shown, before.same); i >= 0 && i != p.Grid.SelectedRow() {
			p.Grid.SetSelectedRow(i)
		}
	}
	// A running operation is read again every few seconds: the row being read
	// must not jump to its top each time.
	if now, ok := p.selected(); !had || !ok || !now.same(before) {
		p.Details.Scroll = 0
	}
	p.Grid.SetStatus(p.summary())
}

func (p *SSISOperationsPanel) summary() string {
	var s string
	if p.open != 0 && p.op != nil {
		s = p.op.summary()
		if len(p.entries) == 0 {
			s += " — " + strings.ToLower(p.drill.String()) + ": none recorded"
		}
	} else {
		s = p.view.kind.String()
		if scope := p.view.scope(); scope != "" {
			s += " of " + scope
		}
		if p.view.kind != ssisOpsActive && p.period != 0 {
			s += ", " + strings.ToLower(ssisPeriodText(p.period))
		}
		if len(p.entries) == 0 {
			return s + " — none"
		}
		s += " — Enter shows the messages"
	}
	if n := len(p.entries); n > 0 {
		s += fmt.Sprintf(" — %d rows", n)
		if len(p.shown) != n {
			s += fmt.Sprintf(", %d match the filter", len(p.shown))
		}
	}
	if p.truncated {
		s += " (the newest; the server has more)"
	}
	return s
}

func (p *SSISOperationsPanel) selected() (ssisRowText, bool) {
	i := p.Grid.SelectedRow()
	if i < 0 || i >= len(p.shown) {
		return ssisRowText{}, false
	}
	return p.shown[i], true
}

// stop asks, and then stops the operation. The server only marks it Stopping:
// it is Canceled once its process has ended, which the re-read shows.
func (p *SSISOperationsPanel) stop() {
	op := p.target()
	if op == nil || !op.stoppable() {
		p.Grid.SetStatus("Select an execution or a validation that is running to stop it")
		return
	}
	a, sc := p.app, p.conn
	a.confirmDialog().ShowConfirmDefaultNo("Stop Operation", fmt.Sprintf("Stop %s? What it has done so far is not undone.", op.name()), func(ok bool) {
		if !ok {
			return
		}
		a.runWithProgress(progressJob{title: "Stop Operation", message: "Stopping " + op.name() + "...", what: "stopping a catalog operation", sc: sc},
			func(ctx context.Context, _ progressReport) error {
				return sc.Server.IntegrationServices().OperationRef(op.id).Stop(ctx)
			},
			func(err error, cancelled bool) {
				switch {
				case cancelled:
					a.setStatus("Stop cancelled")
				case err != nil:
					a.setStatus(fmt.Sprintf("Stop failed: %v", withPermissionAdvice(err)))
				default:
					a.setStatus("Stopping " + op.name())
				}
				if !p.closed {
					p.Load()
				}
			})
	})
}

func (p *SSISOperationsPanel) export() {
	if len(p.shown) == 0 {
		p.app.setStatus("Nothing to export")
		return
	}
	name := "ssis-operations.txt"
	if p.open != 0 {
		name = fmt.Sprintf("ssis-operation-%d.txt", p.open)
	}
	p.app.exportRows("Export Operations", name, func() (string, int) { return p.exportText(), len(p.shown) })
}

// exportText renders the shown rows as the tab-separated file's contents.
func (p *SSISOperationsPanel) exportText() string {
	var b strings.Builder
	b.WriteString(strings.Join(p.columns, "\t"))
	b.WriteByte('\n')
	for _, r := range p.shown {
		b.WriteString(strings.Join(r.cells, "\t"))
		b.WriteByte('\n')
	}
	return b.String()
}

// showSSISOperations opens the panel on sc's catalog at a list, or at the one
// operation open. One panel per server: another view re-points it.
func (a *App) showSSISOperations(sc *db.ServerConn, view ssisOpsView, open int64) {
	if !a.requireConn(sc) {
		return
	}
	idx := a.panels.FindIndex(func(p layout.Panel) bool {
		o, ok := p.(*SSISOperationsPanel)
		return ok && o.conn == sc
	})
	if idx < 0 {
		idx = a.panels.AddPanel(NewSSISOperationsPanel(a, sc, view))
	}
	a.panels.PanelAt(idx).(*SSISOperationsPanel).Show(view, open)
	a.panels.SetActiveIndex(idx)
	a.focusPanels()
}

// ssisOpRow is one operation, whichever list it came from.
type ssisOpRow struct {
	id                  int64
	typ                 gosmo.SSISOperationType
	object              string // folder\project\package, or what the operation names
	status              gosmo.SSISStatus
	created, start, end time.Time
	caller, stoppedBy   string
	environment         string
	use32Bit            bool
	processID           int
	machine             string
}

func (o *ssisOpRow) name() string {
	return fmt.Sprintf("%s %d (%s)", strings.ToLower(o.typ.String()), o.id, cmp.Or(o.object, "no object"))
}

// stoppable is whether the catalog would stop it: a run or a validation that is
// running. It refuses one still pending (Msg 27124).
func (o *ssisOpRow) stoppable() bool {
	switch o.typ {
	case gosmo.SSISOpExecute, gosmo.SSISOpValidateProject, gosmo.SSISOpValidatePackage:
		return o.status == gosmo.SSISStatusRunning
	}
	return false
}

func (o *ssisOpRow) duration(now time.Time) string {
	if o.start.IsZero() {
		return ""
	}
	end := o.end
	if end.IsZero() {
		if o.status.Finished() {
			return ""
		}
		end = now
	}
	return core.FormatClock(end.Sub(o.start))
}

func (o *ssisOpRow) summary() string {
	s := fmt.Sprintf("%s %d, %s: %s", o.typ, o.id, cmp.Or(o.object, "no object"), o.status)
	if d := o.duration(time.Now()); d != "" {
		s += " (" + d + ")"
	}
	return s
}
