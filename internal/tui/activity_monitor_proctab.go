package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/db"
	fabricdata "github.com/radix29/gossms/internal/fabricdw"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/theme"
)

// procRunTimeout bounds one procedure run. Both read sysprocesses or request
// DMVs and cross-apply dm_exec_sql_text per row, which can be slow on a
// troubled server; giving up beats never returning. Also bounds the install
// (sp_WhoIsActive is a 5,500-line CREATE).
const procRunTimeout = 60 * time.Second

var errKillIdentityChanged = errors.New("session identity changed since confirmation")

// whoIsActiveCredit is the Sessions tab's header line. sp_WhoIsActive is
// someone else's GPL-3.0 work, so it's credited author first on the tab that
// runs it; a narrow terminal clips the URL, not the name.
func whoIsActiveCredit() string {
	return "sp_WhoIsActive " + activity.WhoIsActiveVersion() +
		" — © " + activity.WhoIsActiveAuthor + ", " + activity.WhoIsActiveLicense +
		" — " + activity.WhoIsActiveRepo
}

// amProcTab is an Activity Monitor tab backed by a helper procedure: Block
// (sp_block), Sessions (sp_WhoIsActive). Runs once when first shown and on
// Refresh; no timer.
//
// Each tab has its own connection so a slow procedure doesn't delay the
// 2-second sample tick.
type amProcTab struct {
	am   *ActivityMonitor
	proc *activity.Proc

	// credit is drawn on its own row above the grid; empty for goSSMS's own
	// procedure. frame owns that row (creditBar) and the grid's body below it.
	credit    string
	creditBar controls.HeaderBar
	frame     *layout.TitleFrame

	conn   *db.ServerConn
	grid   *controls.DataGrid
	result *query.Result // kept only for the column types the XML handoff needs
	loc    activity.ProcLocation
	// masterStale is set when loc is ProcMaster and master's copy is not this
	// build's (activity.Proc.Current), which offers Update in master.
	masterStale bool
	// on is which of proc.Options are switched on, by index; all off at first.
	// Per panel, not saved: a switch changes what the next run shows.
	on       []bool
	status   string
	busy     bool
	sampleAt time.Time
	// A read already in flight may predate a session termination.
	refreshPending bool

	// rect is the content area, gridRect the grid's part; they differ by the
	// credit row.
	rect     core.Rect
	gridRect core.Rect
	focused  bool
}

// newProcTab creates a tab over proc; nothing connects or runs until first
// shown.
func (am *ActivityMonitor) newProcTab(proc *activity.Proc, credit string) *amProcTab {
	pt := &amProcTab{am: am, proc: proc, credit: credit, on: make([]bool, len(proc.Options))}
	pt.frame = layout.NewTitleFrame(procTabGrid{pt})
	pt.frame.SetHeader(&pt.creditBar)
	return pt
}

// optionsOn is the procedure's switched-on options, in toolbar order.
func (pt *amProcTab) optionsOn() []activity.ProcOption {
	var on []activity.ProcOption
	for i, o := range pt.proc.Options {
		if pt.on[i] {
			on = append(on, o)
		}
	}
	return on
}

// toggleOption flips option i and re-runs, so the grid always shows what the
// switches say.
func (pt *amProcTab) toggleOption(i int) {
	if pt.busy {
		return
	}
	pt.on[i] = !pt.on[i]
	pt.am.buildTools()
	pt.refresh()
}

// optionByKey is the index of the option whose shortcut is r, either case;
// -1 for none.
func (pt *amProcTab) optionByKey(r rune) int {
	return slices.IndexFunc(pt.proc.Options, func(o activity.ProcOption) bool {
		return o.Key == unicode.ToLower(r)
	})
}

// optionID names option i's toolbar cell (ToolCell.ID), for its letter.
func (pt *amProcTab) optionID(i int) string {
	return "option:" + pt.proc.Options[i].Param
}

// optionLabel is option i's toolbar label, its state as a check box.
func (pt *amProcTab) optionLabel(i int) string {
	return controls.CheckMark(pt.on[i]) + pt.proc.Options[i].Label
}

// OverlayActive implements layout.OverlayPanel: the shown tab's grid has its
// menu or popup open.
func (am *ActivityMonitor) OverlayActive() bool {
	return am.group.OverlayActive()
}

func (am *ActivityMonitor) FocusedClipboardTarget() core.ClipboardTarget {
	return am.group.FocusedClipboardTarget()
}

// procTab is the showing procedure tab, nil otherwise.
func (am *ActivityMonitor) procTab() *amProcTab {
	switch am.tab {
	case amTabBlock:
		return am.blk
	case amTabSessions:
		return am.sess
	}
	return nil
}

// newGrid builds the result grid with query-panel behaviour: cell cursor, row
// numbers, clipboard, and XML/JSON cells opening in their own highlighted
// panel.
func (pt *amProcTab) newGrid() *controls.DataGrid {
	g := controls.NewDataGrid()
	g.Focus(pt.focused)
	g.OnSourceChanging = func() {
		tab := amTabBlock
		if pt == pt.am.sess {
			tab = amTabSessions
		}
		pt.am.group.CancelPageInput(slices.Index(pt.am.tabs, tab))
	}
	g.SetCellCursor(true)
	g.SetRowNumbers(true)
	g.SetCellTooltips(pt.proc == activity.BlockProc || pt.proc == activity.WhoIsActiveProc)
	switch pt.proc {
	case activity.WhoIsActiveProc:
		g.CanShowCellTooltip = func(_, col int) bool {
			return col == g.ColumnIndex("sql_text")
		}
	}
	g.SetFrameEdges(true, true) // flush in the panel frame: docs/ui-rules.md § Panels
	g.SetFrameBottom(true)      // above the frame's bottom border
	g.SetStatusStyle(theme.StyleGridStatus)
	g.OnCopyRequest = pt.am.app.copyWithStatus
	g.SetMaxCellWidth(pt.am.app.cfg.MaxCellLength + 2)
	g.OnShowValue = func(col int, column, value string) bool {
		// Block's statement opens in its own SQL editor pane, connected to
		// nothing: it is there to read or rework, not to run against the
		// monitored server by accident.
		if pt.proc == activity.BlockProc && column == "sql text" && strings.TrimSpace(value) != "" {
			return pt.am.app.openValuePanel(column, format.LangSQL, value)
		}
		// Sessions' sql_text is sp_WhoIsActive's XML wrapper; the editor gets
		// the statement inside it, as Block's does.
		if pt.proc == activity.WhoIsActiveProc && column == "sql_text" {
			if body, ok := blockSQLText(value); ok && strings.TrimSpace(body) != "" {
				return pt.am.app.openValuePanel(column, format.LangSQL, body)
			}
		}
		return pt.am.app.openCellValuePanel(pt.columnType(col), column, value)
	}
	g.OnMenuItems = pt.menuItems
	return g
}

// Block puts Kill Process immediately after the grid's Copy and Show Value.
// Live plans remain native-only; Fabric uses its warehouse-scoped session read.
func (pt *amProcTab) menuItems() []controls.MenuItem {
	spid, ok := pt.selectedSession()
	plan := controls.MenuItem{Label: "Show Live Execution Plan"}
	kill := controls.MenuItem{Label: "Kill Process..."}
	sc := pt.am.conn
	if !ok || sc == nil || sc.Server == nil {
		for _, it := range []*controls.MenuItem{&plan, &kill} {
			it.Enabled = func() bool { return false }
			it.Note = "no session"
		}
	} else {
		kill.Action = func() { pt.lookUpSessionToKill(spid) }
		if !pt.fabricBlock() {
			plan.Action = func() { pt.am.app.openLivePlanPanel(sc, spid) }
			// Native permission probes belong to the panel's original connection.
			// Fabric's Monitor/workspace permission is enforced by its KILL command.
			kill = gate.Item(kill, sc, "", gate.AlterAnyConnection)
		}
	}
	if pt.fabricBlock() {
		return []controls.MenuItem{kill}
	}
	if pt.proc == activity.BlockProc {
		return []controls.MenuItem{kill, plan}
	}
	return []controls.MenuItem{plan, kill}
}

// lookUpSessionToKill reads the session afresh before asking: the grid may be
// minutes old and a session id is reused once its session ends, so the
// confirmation names its current login, host and database. Those are checked
// again after Yes because the confirmation can also be left open.
// Block's grid has no login or database column anyway. It runs on the tab's
// own connection, which is also the one the KILL is sent on.
func (pt *amProcTab) lookUpSessionToKill(spid int) {
	conn, app := pt.conn, pt.am.app
	if conn == nil || conn.Server == nil || app.confirmDialog().Visible() {
		return
	}
	app.setStatus(fmt.Sprintf("Reading session %d...", spid))
	fabric, warehouse := pt.fabricBlock(), pt.am.warehouse
	ctx, token := pt.am.killLookup.BeginTimeout(conn.Server.Context(), procRunTimeout)
	app.safegoRepair("reading session "+strconv.Itoa(spid), func() {
		pt.am.killLookup.Done(token)
	}, func() {
		as, err := readKillSession(ctx, conn, fabric, warehouse, spid)
		app.postAndWake(func() {
			if pt.am.killLookup.Done(token) && pt.conn == conn && pt.am.warehouse == warehouse &&
				!app.confirmDialog().Visible() {
				pt.confirmKill(spid, as, err)
			}
		})
	})
}

func readKillSession(ctx context.Context, conn *db.ServerConn, fabric bool, warehouse string, spid int) (*gosmo.ActiveSession, error) {
	var session *gosmo.ActiveSession
	var err error
	if fabric {
		session, err = fabricdata.ReadSessionForKill(ctx, conn.Server, warehouse, spid)
	} else {
		session, err = conn.Server.SessionByID(ctx, spid)
	}
	if err == nil && (session == nil || session.SessionID != spid) {
		return nil, fmt.Errorf("session identity mismatch for requested session %d", spid)
	}
	return session, err
}

// confirmKill asks before the KILL, or says why there is none to ask about.
func (pt *amProcTab) confirmKill(spid int, as *gosmo.ActiveSession, err error) {
	if !pt.am.app.panelHosted(pt.am) || pt.conn == nil {
		return
	}
	app := pt.am.app
	app.setStatus("")
	switch {
	case errors.Is(err, gosmo.ErrNotFound):
		app.alertDialog().ShowAlert("Kill Process", fmt.Sprintf("Session %d was not found or is no longer visible in this scope.", spid))
		pt.refreshAfterSessionChange()
		return
	case err != nil:
		app.alertDialog().ShowAlert("Kill Process", fmt.Sprintf("Session %d could not be read: %v", spid, err))
		return
	case isOwnActivityMonitorSession(as):
		// Every Activity Monitor connection of this process, not only the one
		// the KILL would go out on: the server refuses that one (Msg 6104), and
		// killing another leaves a tab or the dashboard failing on its next run.
		app.alertDialog().ShowAlert("Kill Process", fmt.Sprintf(
			"Session %d is this Activity Monitor's own connection and cannot be killed from here.", spid))
		return
	}
	conn, warehouse := pt.conn, pt.am.warehouse
	app.confirmDialog().ShowConfirmDefaultNo("Kill Process", killPrompt(as), func(confirmed bool) {
		if confirmed && pt.conn == conn && pt.am.warehouse == warehouse && app.panelHosted(pt.am) {
			pt.kill(spid, as)
		}
	})
}

// isOwnActivityMonitorSession reports whether as is one of this process's
// Activity Monitor connections: the program name the role reports, from this
// process id on the reading connection's own host (gosmo.BlockedRequests
// identifies a client process the same way).
func isOwnActivityMonitorSession(as *gosmo.ActiveSession) bool {
	return as.ProgramName == db.RoleActivityMonitor.ApplicationName() &&
		as.HostProcessID == os.Getpid() && as.FromCallerHost
}

// killPrompt names what is about to be killed. A system session (no login)
// says so rather than showing blanks.
func killPrompt(as *gosmo.ActiveSession) string {
	orNone := func(s string) string {
		if s == "" {
			return "(none)"
		}
		return s
	}
	return fmt.Sprintf("Kill session %d?\n\nLogin: %s\nHost: %s\nProgram: %s\nDatabase: %s\n\n"+
		"Any open transaction it has is rolled back, which can take as long as the work it undoes.",
		as.SessionID, orNone(as.LoginName), orNone(as.HostName), orNone(as.ProgramName), orNone(as.DatabaseName))
}

// sameKillIdentity excludes volatile requests and counters, which can change
// normally while the user reads the confirmation.
func sameKillIdentity(a, b *gosmo.ActiveSession) bool {
	return a != nil && b != nil &&
		a.SessionID == b.SessionID && a.LoginName == b.LoginName &&
		a.HostName == b.HostName && a.ProgramName == b.ProgramName &&
		a.DatabaseName == b.DatabaseName && a.HostProcessID == b.HostProcessID &&
		a.FromCallerHost == b.FromCallerHost && a.IsUserProcess == b.IsUserProcess
}

// kill rechecks the confirmed identity, sends KILL, then refreshes the tab.
func (pt *amProcTab) kill(spid int, confirmed *gosmo.ActiveSession) {
	conn := pt.conn
	if conn == nil || conn.Server == nil || confirmed == nil {
		return
	}
	expected := *confirmed
	fabric, warehouse := pt.fabricBlock(), pt.am.warehouse
	pt.am.app.runWithProgress(progressJob{
		title:   "Kill Process",
		message: fmt.Sprintf("Checking session %d...", spid),
		what:    "killing session " + strconv.Itoa(spid),
		sc:      conn,
	}, func(ctx context.Context, report progressReport) error {
		lookupCtx, stopLookup := context.WithTimeout(ctx, procRunTimeout)
		current, err := readKillSession(lookupCtx, conn, fabric, warehouse, spid)
		stopLookup()
		if err != nil {
			return fmt.Errorf("session identity recheck: %w", err)
		}
		if !sameKillIdentity(&expected, current) {
			return errKillIdentityChanged
		}
		report(fmt.Sprintf("Killing session %d...", spid))
		return conn.Server.KillSession(ctx, spid)
	}, func(err error, cancelled bool) {
		if !pt.am.app.panelHosted(pt.am) || pt.conn != conn || pt.am.warehouse != warehouse {
			return
		}
		switch {
		case cancelled:
			// The KILL may have reached the server before the cancel; the
			// refresh shows which.
			pt.am.app.setStatus(fmt.Sprintf("Kill of session %d cancelled", spid))
		case errors.Is(err, errKillIdentityChanged):
			pt.am.app.setStatus(fmt.Sprintf("Session %d changed since confirmation; not killed", spid))
		case errors.Is(err, gosmo.ErrNotFound):
			pt.am.app.setStatus(fmt.Sprintf("Session %d not found or no longer visible; not killed", spid))
		case err != nil:
			pt.am.app.setStatus(fmt.Sprintf("Failed to kill session %d: %v", spid, err))
		default:
			pt.am.app.setStatus(fmt.Sprintf("Session %d killed", spid))
		}
		pt.refreshAfterSessionChange()
	})
}

// selectedSession is the session id of the grid's sole selected row: Sessions'
// session_id column, or the number that ends Block's blktree cell (the tree's
// indent drawing comes first).
func (pt *amProcTab) selectedSession() (int, bool) {
	if pt.result == nil || len(pt.result.Sets) == 0 || pt.grid == nil {
		return 0, false
	}
	set := pt.result.Sets[0]
	rows := pt.grid.SelectedRows()
	if len(rows) != 1 {
		return 0, false
	}
	row := rows[0]
	if row < 0 || row >= len(set.Rows) {
		return 0, false
	}
	for i, c := range set.Columns {
		if (c == "session_id" || c == "blktree") && i < len(set.Rows[row]) && !set.IsNull(row, i) {
			if c == "blktree" {
				id, err := strconv.Atoi(set.Rows[row][i])
				return id, err == nil && id > 0
			}
			return sessionIDIn(set.Rows[row][i])
		}
	}
	return 0, false
}

// sessionIDIn reads the session id a cell ends with, past any tree drawing
// and padding: "57", "  57", "|         |------  57".
func sessionIDIn(cell string) (int, bool) {
	fields := strings.Fields(cell)
	if len(fields) == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimLeft(fields[len(fields)-1], "|-"))
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// columnType is column col's declared SQL Server type, which identifies XML
// columns.
func (pt *amProcTab) columnType(col int) string {
	if pt.result == nil || len(pt.result.Sets) == 0 {
		return ""
	}
	types := pt.result.Sets[0].ColumnTypes
	if col < 0 || col >= len(types) {
		return ""
	}
	return types[col]
}

// setStatus shows the tab's state in the grid's status bar.
func (pt *amProcTab) setStatus(s string) {
	pt.status = s
	if pt.grid != nil {
		pt.grid.SetStatus(s)
	}
}

// activate is first-show work: open a connection, find or install the
// procedure, run it once. Called from setTab; cheap afterwards.
func (pt *amProcTab) activate() {
	if pt.grid == nil {
		pt.grid = pt.newGrid()
		pt.SetBounds(pt.rect.X, pt.rect.Y, pt.rect.W, pt.rect.H)
	}
	if pt.conn != nil || pt.busy {
		return
	}
	// The tab clones the panel's connection; without one, say so.
	if pt.am.conn == nil || pt.am.conn.Server == nil {
		pt.setStatus("Not connected")
		return
	}
	pt.busy = true
	pt.setStatus("Connecting...")
	pt.am.buildTools()

	opts := pt.am.conn.CloneOpts()
	if pt.fabricBlock() {
		if pt.am.warehouse == "" {
			pt.am.bindFabricWarehouse(pt.am.app.explorer.Selected())
		}
		if pt.am.warehouse == "" {
			pt.busy = false
			pt.setStatus("Select a warehouse for Fabric blocking, then Refresh")
			pt.am.buildTools()
			return
		}
		opts.Database = pt.am.warehouse
	}
	// The dial is scoped to the panel's connection, per ARCHITECTURE.md
	// § Threading model: closing the Activity Monitor's connection aborts this
	// clone's attempt rather than leaving it to the 15 s connect timeout. The
	// tab's own connection is unaffected once the dial has returned —
	// Connect roots it at Background.
	parent := pt.am.conn.Server.Context()
	pt.am.app.safegoRepair("connecting Activity Monitor "+pt.proc.MasterName+" tab", pt.panicRepair, func() {
		conn, err := db.Connect(parent, opts, db.RoleActivityMonitor)
		pt.am.app.postAndWake(func() { pt.connected(conn, err) })
	})
}

// panicRepair releases the busy latch after a panic in a background step (see
// App.safegoRepair). Each step clears busy in its completion callback, which a
// panic skips, leaving the tab frozen with Refresh and install dimmed.
func (pt *amProcTab) panicRepair() {
	if !pt.am.app.panelHosted(pt.am) {
		return
	}
	pt.busy = false
	pt.setStatus("Stopped unexpectedly — see the log for details")
	pt.am.buildTools()
	if pt.refreshPending {
		pt.refresh()
	}
}

// connected adopts the tab's connection and moves on to the procedure.
func (pt *amProcTab) connected(conn *db.ServerConn, err error) {
	if !pt.am.app.panelHosted(pt.am) {
		// Closed while dialling; nothing else references conn, so close it
		// here.
		if conn != nil {
			conn.Close()
		}
		return
	}
	if err != nil {
		pt.busy = false
		pt.setStatus("Connection failed: " + firstErrorLine(err.Error()))
		pt.am.buildTools()
		return
	}
	pt.am.adopt(conn)
	pt.conn = conn
	pt.setStatus("Locating " + pt.proc.MasterName + "...")
	pt.resolveProc()
}

// resolveProc finds the procedure, installing into tempdb when neither database
// has it. master wins when present (deliberately installed, survives restarts).
// The tempdb copy is left on teardown; a restart removes it. A tempdb copy
// that is not this build's is replaced; master's may be hand-installed, so a
// copy that differs is only flagged (masterStale) for Update in master.
func (pt *amProcTab) resolveProc() {
	if pt.fabricBlock() {
		pt.busy = false
		pt.refresh()
		return
	}
	conn := pt.conn
	pt.busy = true
	pt.am.app.safegoRepair("preparing "+pt.proc.MasterName, pt.panicRepair, func() {
		ctx, cancel := context.WithTimeout(conn.Server.Context(), procRunTimeout)
		defer cancel()
		loc, err := pt.proc.Find(ctx, conn.Server.DB())
		stale := false
		if err == nil && loc == activity.ProcNone {
			if err = pt.proc.Install(ctx, conn.Server.DB(), activity.ProcTempDB); err == nil {
				loc = activity.ProcTempDB
			}
		} else if err == nil && loc == activity.ProcTempDB {
			// The tempdb copy is gossms's own and lives until a restart, so an
			// earlier gossms's body would outlive every fix to it (U1's Block
			// tab showed no parallel blocking). Replace it when it differs;
			// if that fails (another login installed it), the old copy still
			// runs, so the error is not the tab's.
			if cur, cerr := pt.proc.Current(ctx, conn.Server.DB(), loc); cerr == nil && !cur {
				_ = pt.proc.Install(ctx, conn.Server.DB(), loc)
			}
		} else if err == nil && loc == activity.ProcMaster {
			// An earlier gossms's master copy keeps its old body forever,
			// but master's may be a DBA's own, so it is offered for
			// update rather than replaced. A failed check offers nothing.
			cur, cerr := pt.proc.Current(ctx, conn.Server.DB(), loc)
			stale = cerr == nil && !cur
		}
		pt.am.app.postAndWake(func() { pt.procResolved(loc, stale, err) })
	})
}

// procResolved records where the procedure is and runs it.
func (pt *amProcTab) procResolved(loc activity.ProcLocation, stale bool, err error) {
	if !pt.am.app.panelHosted(pt.am) {
		return
	}
	pt.busy = false
	pt.loc = loc
	pt.masterStale = stale
	if err != nil {
		pt.setStatus(err.Error())
		pt.am.buildTools()
		return
	}
	pt.setStatus(pt.proc.Qualified(loc))
	pt.am.buildTools()
	pt.refresh()
}

func (pt *amProcTab) refreshAfterSessionChange() {
	pt.refreshPending = true
	pt.refresh()
}

// refresh runs the procedure into the grid.
func (pt *amProcTab) refresh() {
	if pt.conn == nil {
		pt.activate()
		return
	}
	if pt.busy {
		return
	}
	pt.refreshPending = false
	if pt.fabricBlock() {
		pt.refreshFabricBlock()
		return
	}
	if pt.loc == activity.ProcNone {
		pt.setStatus("Locating " + pt.proc.MasterName + "...")
		pt.resolveProc()
		pt.am.buildTools()
		return
	}
	pt.busy = true
	qualified := pt.runName()
	pt.setStatus("Running " + qualified + "...")
	pt.am.buildTools()

	conn, script := pt.conn, pt.proc.Exec(pt.loc, pt.optionsOn()...)
	pt.am.app.safegoRepair("running "+qualified, pt.panicRepair, func() {
		ctx, cancel := context.WithTimeout(conn.Server.Context(), procRunTimeout)
		defer cancel()
		res := query.Execute(ctx, conn.Server.DB(), script)
		pt.am.app.postAndWake(func() { pt.applyResult(res) })
	})
}

// applyResult loads the first result set into the grid. Errors go to the status
// line, keeping the previous rows as the last true picture.
func (pt *amProcTab) applyResult(res *query.Result) {
	if !pt.am.app.panelHosted(pt.am) {
		return
	}
	pt.busy = false
	defer func() {
		pt.am.buildTools()
		if pt.refreshPending {
			pt.refresh()
		}
	}()
	qualified := pt.runName()
	if res.HasErrors() {
		for _, m := range res.Messages {
			if m.IsError {
				pt.setStatus(m.Text)
				return
			}
		}
		pt.setStatus(qualified + " failed")
		return
	}
	pt.sampleAt = time.Now()
	pt.result = res
	if len(res.Sets) == 0 {
		pt.grid.SetData(nil, nil)
		pt.setStatus("No result returned")
		return
	}
	set := res.Sets[0]
	var rows controls.RowSource = set
	if pt.proc == activity.BlockProc {
		source := newBlockGridRows(blockDisplaySet(set))
		set, rows = source.ResultSet, source
		display := *res
		display.Sets = slices.Clone(res.Sets)
		display.Sets[0] = set
		pt.result = &display
	} else if pt.proc == activity.WhoIsActiveProc {
		rows = sessionGridRows{ResultSet: set, sqlCol: slices.Index(set.Columns, "sql_text")}
	}
	// Re-applied per result, like QueryPanel.renderActiveTab, so Options' max
	// cell length reaches this grid.
	pt.grid.SetMaxCellWidth(pt.am.app.cfg.MaxCellLength + 2)
	// Preserving the view, not SetSource: keep dragged widths and the sort
	// arrow; different sessions, so don't keep the cursor row. The source
	// preserves NULLs and keeps Block tree decoration separate from SPIDs.
	// An option can change the
	// columns (Additional Info adds one mid-row); the grid keeps each
	// column's state by name, so the others keep theirs.
	pt.grid.SetSourcePreservingView(set.Columns, rows)
	// Re-derived each time: a changed column set (an option toggled) has its
	// numeric columns elsewhere.
	pt.grid.SetColumnAlignments(resultColumnAligns(set))
	pt.grid.SetSelectedRow(0)
	pt.setStatus(fmt.Sprintf("%d row(s)  %s  (%s)",
		len(set.Rows), pt.sampleAt.Format("15:04:05"), qualified))
}

func blockDisplaySet(set query.ResultSet) query.ResultSet {
	wait := slices.IndexFunc(set.Columns, func(name string) bool {
		return strings.EqualFold(name, "waittime") || strings.EqualFold(name, "waittime (ms)")
	})
	if wait < 0 {
		return set
	}
	host := slices.IndexFunc(set.Columns, func(name string) bool {
		return strings.EqualFold(name, "hostname")
	})
	order := make([]int, len(set.Columns))
	for i := range order {
		order[i] = i
	}
	if host >= 0 {
		order[host], order[wait] = order[wait], order[host]
	}
	display := query.ResultSet{
		Columns: make([]string, len(order)), ColumnTypes: make([]string, len(order)),
		Rows: make([][]string, len(set.Rows)), Truncated: set.Truncated,
	}
	for col, source := range order {
		display.Columns[col] = set.Columns[source]
		if source < len(set.ColumnTypes) {
			display.ColumnTypes[col] = set.ColumnTypes[source]
		}
		if source == wait {
			display.Columns[col], display.ColumnTypes[col] = "wait time", "nvarchar"
		}
	}
	for row, cells := range set.Rows {
		display.Rows[row] = make([]string, len(order))
		for col, source := range order {
			if source >= len(cells) {
				continue
			}
			value := cells[source]
			if set.IsNull(row, source) {
				display.MarkNull(row, col)
			} else if source == wait {
				if ms, err := strconv.ParseInt(value, 10, 64); err == nil && ms >= 0 {
					value = core.FormatClockSeconds(ms / 1000)
				}
			}
			display.Rows[row][col] = value
		}
	}
	return display
}

// confirmInstallInMaster asks before writing to master, the one thing these
// tabs do that outlives the session and touches a system database. Over a
// stale master copy it is Update in master, which overwrites that copy.
func (pt *amProcTab) confirmInstallInMaster() {
	if pt.fabricBlock() {
		return
	}
	title := "Install " + pt.proc.MasterName + " in master"
	text := "Create " + pt.proc.Qualified(activity.ProcMaster) + "? This writes a stored procedure into a system database."
	if pt.loc == activity.ProcMaster {
		title = "Update " + pt.proc.MasterName + " in master"
		text = "Replace " + pt.proc.Qualified(activity.ProcMaster) +
			" with this build's version? Its current definition differs and is overwritten."
	}
	pt.am.app.confirmDialog().ShowConfirm(title, text,
		func(confirmed bool) {
			if confirmed {
				pt.installInMaster()
			}
		})
}

// installInMaster creates the procedure in master and switches the tab to it.
func (pt *amProcTab) installInMaster() {
	if pt.fabricBlock() || pt.conn == nil || pt.busy {
		return
	}
	pt.busy = true
	qualified := pt.proc.Qualified(activity.ProcMaster)
	pt.setStatus("Installing " + qualified + "...")
	pt.am.buildTools()

	conn := pt.conn
	pt.am.app.runWithProgress(progressJob{
		title:   "Install " + pt.proc.MasterName + " in master",
		message: "Creating " + qualified + "...",
		what:    "installing " + qualified,
		sc:      conn,
		timeout: procRunTimeout,
		repair:  pt.panicRepair,
	}, func(ctx context.Context, _ progressReport) error {
		return pt.proc.Install(ctx, conn.Server.DB(), activity.ProcMaster)
	}, func(err error, cancelled bool) {
		pt.masterInstalled(err, cancelled)
	})
}

// masterInstalled reports the install and re-runs against the new copy. The
// cancelled message is built here, not as an error, so it can start with a
// capital the way every other status line does (staticcheck ST1005).
func (pt *amProcTab) masterInstalled(err error, cancelled bool) {
	if !pt.am.app.panelHosted(pt.am) {
		return
	}
	pt.busy = false
	if cancelled {
		pt.setStatus("Install of " + pt.proc.Qualified(activity.ProcMaster) + " cancelled")
		pt.am.buildTools()
		return
	}
	if err != nil {
		pt.setStatus(err.Error())
		pt.am.buildTools()
		return
	}
	pt.loc = activity.ProcMaster
	pt.masterStale = false
	pt.am.app.setStatus(pt.proc.Qualified(activity.ProcMaster) + " installed")
	pt.am.buildTools()
	pt.refresh()
}

// SetBounds gives the grid the content area, minus the credit row while there
// is a credit and room for a grid row under it. The grid draws its own status
// bar.
func (pt *amProcTab) SetBounds(x, y, w, h int) {
	pt.rect = core.Rect{X: x, Y: y, W: w, H: h}
	if pt == pt.am.procTab() {
		pt.am.contentRect = pt.rect
	}
	pt.frame.SetTitleRow(pt.credit != "" && h > 1)
	pt.frame.SetBounds(x, y, w, h)
	pt.gridRect = pt.frame.Body()
}

// procTabGrid is the frame's body: the grid, once the tab has one.
type procTabGrid struct{ pt *amProcTab }

func (g procTabGrid) SetBounds(x, y, w, h int) {
	if g.pt.grid != nil {
		g.pt.grid.SetBounds(x, y, w, h)
	}
}

func (g procTabGrid) Draw(s tcell.Screen) {
	if g.pt.grid != nil {
		g.pt.grid.Draw(s)
	}
}

func (g procTabGrid) DrawOverlay(s tcell.Screen) {
	if g.pt.grid != nil {
		g.pt.grid.DrawOverlay(s)
	}
}

func (pt *amProcTab) Bounds() core.Rect { return pt.rect }

func (pt *amProcTab) Focused() bool { return pt.focused }

func (pt *amProcTab) Focus(v bool) {
	pt.focused = v
	if pt.grid != nil {
		pt.grid.Focus(v)
	}
}

func (pt *amProcTab) FocusedClipboardTarget() core.ClipboardTarget {
	return gridClipboardTarget(pt.grid)
}

func (pt *amProcTab) Draw(s tcell.Screen) {
	pt.DrawContent(s)
	pt.DrawOverlay(s)
}

func (pt *amProcTab) DrawContent(s tcell.Screen) {
	core.FillRect(s, pt.rect, ' ', theme.StylePanel())
	if pt.grid == nil {
		return
	}
	pt.creditBar.Left = pt.credit
	pt.creditBar.Style = theme.StylePanel()
	pt.creditBar.LeftStyle = theme.StylePanel().Foreground(theme.Active().TextDim)
	pt.frame.DrawContent(s, "")
}

func (pt *amProcTab) DrawOverlay(s tcell.Screen) { pt.frame.DrawOverlay(s) }

func (pt *amProcTab) OverlayActive() bool {
	return pt.grid != nil && pt.grid.OverlayActive()
}

func (pt *amProcTab) HandleKey(ev *tcell.EventKey) bool {
	return pt.grid != nil && pt.grid.HandleKey(ev)
}

func (pt *amProcTab) HandleMouse(ev *tcell.EventMouse) bool {
	return pt.grid != nil && pt.grid.HandleMouse(ev)
}

// sessionGridRows is the Sessions grid's source: sp_WhoIsActive's sql_text
// stays the XML it returns (Show Value opens it as such), but its hover shows
// the statement without the <?query -- … --?> wrapper.
type sessionGridRows struct {
	query.ResultSet
	sqlCol int
}

func (s sessionGridRows) CellTooltip(row, col int) string {
	if col != s.sqlCol || row < 0 || row >= len(s.Rows) ||
		col < 0 || col >= len(s.Rows[row]) || s.IsNull(row, col) {
		return ""
	}
	if body, ok := blockSQLText(s.Rows[row][col]); ok {
		return body
	}
	return ""
}

var _ controls.CellTooltipSource = sessionGridRows{}
