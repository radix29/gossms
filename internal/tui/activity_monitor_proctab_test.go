package tui

import (
	"database/sql/driver"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"unicode"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
)

func TestBlockDisplaySetSwapsHostAndElapsedTimeWithoutChangingRawResult(t *testing.T) {
	for _, waitColumn := range []string{"waittime", "waittime (ms)"} {
		t.Run(waitColumn, func(t *testing.T) {
			cases := []struct{ ms, want string }{
				{"0", "00:00:00"}, {"999", "00:00:00"}, {"83000", "00:01:23"},
				{"97510000", "27:05:10"}, {"NULL", "NULL"}, {"N/A", "N/A"},
			}
			set := query.ResultSet{
				Columns:     []string{"blktree", "type", "hostname", "sql text", "wait resource", "command", waitColumn, "blocking_spid"},
				ColumnTypes: []string{"nvarchar", "nvarchar", "nvarchar", "xml", "nvarchar", "nvarchar", "bigint", "int"},
				Truncated:   true,
			}
			for i, tc := range cases {
				set.Rows = append(set.Rows, []string{"193", "LCK_M_S", "host", "<?query --select 1--?>", "OBJECT", "SELECT", tc.ms, "192"})
				if tc.ms == "NULL" {
					set.MarkNull(i, 6)
				}
			}
			display := blockDisplaySet(set)
			if display.Columns[2] != "wait time" || display.Columns[3] != "sql text" || display.Columns[6] != "hostname" {
				t.Fatalf("unexpected display columns: %v", display.Columns)
			}
			for i, tc := range cases {
				if display.Rows[i][2] != tc.want || display.Rows[i][6] != "host" ||
					display.IsNull(i, 2) != (tc.ms == "NULL") {
					t.Fatalf("display row %d = %v, NULL=%v", i, display.Rows[i], display.IsNull(i, 2))
				}
				if set.Rows[i][6] != tc.ms || set.Rows[i][2] != "host" || set.Columns[6] != waitColumn {
					t.Fatal("presentation changed the original millisecond result")
				}
			}
			if display.ColumnTypes[3] != "xml" || display.ColumnTypes[2] != "nvarchar" || !display.Truncated {
				t.Fatal("projection lost XML type, display type or truncation metadata")
			}
		})
	}
}

func TestBlockCellHoverIsSharedAcrossEnginesButNotOtherTabs(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fabric bool
		tab    amTab
		want   bool
	}{
		{"SQL Server Block", false, amTabBlock, true},
		{"Fabric Block", true, amTabBlock, true},
		{"Sessions unchanged", false, amTabSessions, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var am *ActivityMonitor
			if tc.fabric {
				am = newFabricActivityMonitor(t)
				am.tab = amTabBlock
				am.blk.grid = am.blk.newGrid()
			} else {
				am = hostedProcMonitor(t, tc.tab)
			}
			am.app.cfg.MaxCellLength = 12
			am.SetBounds(0, 0, 110, 30)
			pt := am.procTab()
			pt.applyResult(&query.Result{Sets: []query.ResultSet{{
				Columns: []string{"blktree", "type", "hostname", "sql text", "wait resource", "command", "waittime", "blocking_spid"},
				Rows:    [][]string{{"193", "LCK_M_S", "host", "SELECT some_really_long_command FROM table_name LAST_TOKEN", "OBJECT", "SELECT", "83000", "192"}},
			}}})
			rows := amRender(am, 110, 30)
			header := rows[pt.gridRect.Y]
			at := strings.Index(header, "sql text")
			if at < 0 {
				t.Fatalf("SQL text header is not visible: %q", header)
			}
			x := core.DisplayWidth(header[:at])
			if am.HandleMouse(tcell.NewEventMouse(x, pt.gridRect.Y+2, tcell.ButtonNone, 0)) {
				t.Fatal("hover claimed the panel's input")
			}
			if got := amRowsContain(amRender(am, 110, 30), "LAST_TOKEN"); got != tc.want {
				t.Fatalf("full command hover visible=%v, want %v", got, tc.want)
			}
			if am.OverlayActive() || pt.grid.SelectedRow() != 0 {
				t.Fatal("hover interfered with panel routing or selection")
			}
		})
	}
}

// Sessions hovers sp_WhoIsActive's sql_text as the bare statement: the XML
// wrapper's "<?query --" line stays out of the hint. Other columns don't hover.
func TestSessionsSQLTextHoverDropsTheQueryWrapper(t *testing.T) {
	am := hostedProcMonitor(t, amTabSessions)
	am.app.cfg.MaxCellLength = 12
	am.SetBounds(0, 0, 110, 30)
	pt := am.procTab()
	pt.applyResult(&query.Result{Sets: []query.ResultSet{{
		Columns:     []string{"session_id", "sql_text", "login_name"},
		ColumnTypes: []string{"smallint", "xml", "nvarchar(128)"},
		Rows: [][]string{{"57", "<?query --\r\nSELECT some_really_long_command FROM table_name LAST_TOKEN\r\n--?>",
			"a_really_long_login_name_TAIL"}},
	}}})
	hover := func(column string) []string {
		header := amRender(am, 110, 30)[pt.gridRect.Y]
		at := strings.Index(header, column)
		if at < 0 {
			t.Fatalf("%s header is not visible: %q", column, header)
		}
		am.HandleMouse(tcell.NewEventMouse(core.DisplayWidth(header[:at])+1, pt.gridRect.Y+2, tcell.ButtonNone, 0))
		return amRender(am, 110, 30)
	}
	rows := hover("sql_text")
	if !amRowsContain(rows, "LAST_TOKEN") {
		t.Fatal("sql_text hover does not show the full statement")
	}
	// Below the hovered row: the cell itself still shows the raw XML.
	if tip := rows[pt.gridRect.Y+3:]; amRowsContain(tip, "?query") || amRowsContain(tip, "--?>") {
		t.Fatalf("sql_text hover kept the XML wrapper:\n%s", strings.Join(rows, "\n"))
	}
	if amRowsContain(hover("login_name"), "_TAIL") {
		t.Fatal("a column other than sql_text hovers")
	}
}

// Show Value on Sessions' sql_text opens the statement, unwrapped from
// sp_WhoIsActive's "<?query --" … "--?>", in an unconnected SQL editor.
func TestSessionsSQLTextShowValueOpensTheUnwrappedStatement(t *testing.T) {
	am := hostedProcMonitor(t, amTabSessions)
	text := "SELECT 1\r\nFROM sys.objects"
	am.sess.applyResult(&query.Result{Sets: []query.ResultSet{{
		Columns: []string{"session_id", "sql_text"}, ColumnTypes: []string{"smallint", "xml"},
		Rows: [][]string{{"57", "<?query --\r\n" + text + "\r\n--?>"}},
	}}})
	am.sess.grid.SetSelectedCell(0, 1)
	before := am.app.panels.Count()
	am.sess.grid.ShowValue()
	if am.app.panels.Count() != before+1 || am.sess.grid.OverlayActive() {
		t.Fatal("Show Value on sql_text did not open a new editor pane")
	}
	qp, ok := am.app.panels.ActivePanel().(*QueryPanel)
	if !ok {
		t.Fatalf("active panel is %T, want *QueryPanel", am.app.panels.ActivePanel())
	}
	if qp.conn != nil {
		t.Fatal("the statement's editor pane was connected to a server")
	}
	if got := qp.editor.Text(); strings.Contains(got, "?query") || strings.Contains(got, "--?>") ||
		!strings.Contains(got, "FROM sys.objects") {
		t.Fatalf("editor text = %q, want the statement without its XML wrapper", got)
	}
	if qp.lang != format.LangSQL {
		t.Fatalf("editor language = %v, want SQL", qp.lang)
	}
}

// procResult is one run shaped like sp_block's.
func procResult() *query.Result {
	return &query.Result{Sets: []query.ResultSet{{
		Columns:     []string{"blktree", "type", "sql text"},
		ColumnTypes: []string{"nvarchar(10)", "nvarchar(32)", "xml"},
		Rows: [][]string{
			{"0053", "LCK_M_X", "<?query --select 1--?>"},
			{"|------  0057", "LCK_M_S", "<?query --select 2--?>"},
		},
	}}}
}

// hostedProcMonitor is a panel App.panelHosted accepts, showing tab, so
// postAndWake callbacks run.
func hostedProcMonitor(t *testing.T, tab amTab) *ActivityMonitor {
	t.Helper()
	am := newTestActivityMonitor(100, 30)
	am.app.panels.AddPanel(am) // relays out the panel, so re-bound after
	am.SetBounds(0, 0, 100, 30)
	am.app.cfg.MaxCellLength = config.DefaultMaxCellLength
	am.setTab(tab)
	if am.procTab() == nil {
		t.Fatalf("tab %d is not procedure-backed", tab)
	}
	if am.procTab().grid == nil {
		t.Fatalf("showing tab %d built no result grid", tab)
	}
	return am
}

// procTabs are both procedure tabs; the rules below hold for both.
var procTabs = []struct {
	name string
	tab  amTab
}{
	{"Block", amTabBlock},
	{"Sessions", amTabSessions},
}

func TestActivityMonitorProcRefreshRetriesPreparation(t *testing.T) {
	for _, tab := range procTabs {
		for _, installFailure := range []bool{false, true} {
			name := tab.name + "/lookup"
			if installFailure {
				name = tab.name + "/install"
			}
			t.Run(name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					am := hostedProcMonitor(t, tab.tab)
					pt := am.procTab()
					lookup := "object_id('master.dbo." + pt.proc.MasterName + "', 'P')"
					failed := []fakeResponse{{match: lookup, err: errors.New("preparation denied")}}
					if installFailure {
						failed = []fakeResponse{
							{match: lookup, cols: 2, rows: [][]driver.Value{{false, false}}},
							{match: "exec tempdb.sys.sp_executesql @stmt", err: errors.New("installation denied")},
						}
					}
					conn, inst := newGConn(t, failed...)
					pt.conn = conn
					pt.resolveProc()
					drainUntil(t, am.app, func() bool { return !pt.busy }, "failed preparation")
					if pt.loc != activity.ProcNone || len(inst.Reads(lookup)) != 1 {
						t.Fatal("fixture did not fail one preparation attempt")
					}
					amRune(am, 'r')
					drainUntil(t, am.app, func() bool { return !pt.busy }, "explicit preparation retry")
					if len(inst.Reads(lookup)) != 2 {
						t.Fatal("Refresh did not retry preparation on the retained connection")
					}
					synctest.Wait()
					am.app.drainPending()
					if len(inst.Reads(lookup)) != 2 {
						t.Fatal("failed preparation retried without an explicit Refresh")
					}
					gate := make(chan struct{})
					release := sync.OnceFunc(func() { close(gate) })
					defer release()
					inst.Rescript([]fakeResponse{
						{match: lookup, cols: 2, rows: [][]driver.Value{{true, false}}, block: gate},
						{match: "from master.sys.sql_modules", cols: 1, rows: [][]driver.Value{{pt.proc.Script(activity.ProcMaster)}}},
						{match: pt.proc.Exec(activity.ProcMaster, pt.optionsOn()...), cols: 1, rows: [][]driver.Value{{"recovered"}}},
					})
					amRune(am, 'r')
					synctest.Wait()
					amRune(am, 'r')
					if !pt.busy || len(inst.Reads(lookup)) != 3 {
						t.Fatal("busy preparation accepted a duplicate Refresh")
					}
					release()
					drainUntil(t, am.app, func() bool { return !pt.busy && !pt.sampleAt.IsZero() }, "recovered procedure result")
					if pt.loc != activity.ProcMaster || pt.conn != conn || pt.result == nil ||
						len(pt.result.Sets) != 1 || pt.result.Sets[0].Rows[0][0] != "recovered" {
						t.Fatal("Refresh did not recover and execute using the existing connection")
					}
				})
			})
		}
	}
}

// A run's rows and row count reach the screen.
func TestActivityMonitorProcTabRendersResult(t *testing.T) {
	for _, tc := range procTabs {
		t.Run(tc.name, func(t *testing.T) {
			am := hostedProcMonitor(t, tc.tab)
			am.procTab().loc = activity.ProcTempDB
			am.procTab().applyResult(procResult())

			rows := amRender(am, 100, 30)
			if !amRowsContain(rows, "blktree") {
				t.Error("the tab drew no column headers")
			}
			if !amRowsContain(rows, "LCK_M_X") {
				t.Error("the tab drew no rows")
			}
			if !amRowsContain(rows, "2 row(s)") {
				t.Error("the tab reported no row count")
			}
		})
	}
}

// A failed run keeps what's on screen.
func TestActivityMonitorProcTabKeepsRowsOnError(t *testing.T) {
	for _, tc := range procTabs {
		t.Run(tc.name, func(t *testing.T) {
			am := hostedProcMonitor(t, tc.tab)
			pt := am.procTab()
			pt.loc = activity.ProcTempDB
			pt.applyResult(procResult())

			pt.applyResult(&query.Result{Messages: []query.Message{{Text: "boom", IsError: true}}})
			rows := amRender(am, 100, 30)
			if !amRowsContain(rows, "LCK_M_X") {
				t.Error("a failed refresh cleared the previous result")
			}
			if !amRowsContain(rows, "boom") {
				t.Error("a failed refresh reported nothing")
			}
		})
	}
}

func TestActivityMonitorProcedureRefreshTimesAreIndependent(t *testing.T) {
	am := hostedProcMonitor(t, amTabSessions)
	defer am.Close()
	collectorAt := time.Now().Add(-time.Hour)
	am.act.setSampleTime(collectorAt)
	am.act.paused = true
	before := time.Now()
	am.sess.applyResult(&query.Result{})
	sessionsAt := am.header().SampleAt
	if sessionsAt.Before(before) || am.header().Paused {
		t.Fatal("Sessions inherited the activity collector's time or pause state")
	}
	am.sess.applyResult(&query.Result{Messages: []query.Message{{Text: "failed", IsError: true}}})
	if !am.header().SampleAt.Equal(sessionsAt) {
		t.Fatal("a failed refresh replaced the successful Sessions time")
	}
	if am.refreshRect.IsZero() {
		t.Fatal("loaded Sessions did not retain Refresh after a failed reload")
	}
	am.setTab(amTabBlock)
	if !am.header().SampleAt.IsZero() || am.header().Paused || !am.refreshRect.IsZero() {
		t.Fatal("unread Block inherited another tab's header")
	}
	am.setTab(amTabHistory)
	am.blk.applyResult(procResult())
	if !am.header().SampleAt.Equal(collectorAt) {
		t.Fatal("a late Block result overwrote History's collector time")
	}
	am.setTab(amTabBlock)
	blockAt := am.header().SampleAt
	if blockAt.Before(sessionsAt) {
		t.Fatal("the late Block result did not record its own time")
	}
	am.setTab(amTabSessions)
	if !am.header().SampleAt.Equal(sessionsAt) {
		t.Fatal("returning to Sessions changed its stored time")
	}
}

func TestActivityMonitorBusyProcedureGatesBothRefreshPaths(t *testing.T) {
	am := hostedProcMonitor(t, amTabBlock)
	defer am.Close()
	am.blk.busy = true
	am.buildTools()
	calls := 0
	am.refreshTools.Cells[0].Action = func() { calls++ }
	click := func() {
		x, y := am.rect.Right()-3, am.rect.Y
		am.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
		am.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	}
	amRune(am, 'r')
	click()
	if calls != 0 || !strings.Contains(amRender(am, 100, 30)[0], "Refreshing") {
		t.Fatal("a busy first procedure load must show progress and refuse both Refresh paths")
	}
	clock := am.loadingDone
	am.blk.panicRepair()
	if clock != nil {
		select {
		case <-clock:
		default:
			t.Fatal("a procedure panic left the animation clock running")
		}
	}
	amRune(am, 'r')
	click()
	if calls != 1 {
		t.Fatal("a failed first load must restore R without exposing an unread Refresh button")
	}
	am.blk.applyResult(&query.Result{})
	am.blk.busy = true
	am.buildTools()
	amRune(am, 'r')
	click()
	if calls != 1 {
		t.Fatal("a loaded procedure accepted another Refresh during its reload")
	}
	am.blk.panicRepair()
	amRune(am, 'r')
	click()
	if calls != 3 {
		t.Fatal("the loaded procedure did not re-enable both Refresh paths")
	}
}

// Refresh keeps a dragged column width (SetData would recompute and snap it
// back) but not the cursor, since the sessions differ.
func TestActivityMonitorProcTabRefreshKeepsADraggedColumnWidth(t *testing.T) {
	for _, tc := range procTabs {
		t.Run(tc.name, func(t *testing.T) {
			am := hostedProcMonitor(t, tc.tab)
			pt := am.procTab()
			pt.loc = activity.ProcTempDB
			pt.applyResult(procResult())

			pt.grid.SetColumnWidth(2, 40)
			pt.grid.SetSelectedCell(1, 0)

			pt.applyResult(procResult())

			if got := pt.grid.ColumnWidth(2); got != 40 {
				t.Errorf("the dragged width of the sql text column is %d after a refresh, want 40", got)
			}
			if row, _ := pt.grid.SelectedCell(); row != 0 {
				t.Errorf("the cursor sits on row %d after a refresh, want the top row", row)
			}
		})
	}
}

// "Install in master" is offered only when master lacks the procedure.
func TestActivityMonitorProcTabInstallButtonGating(t *testing.T) {
	for _, tc := range procTabs {
		t.Run(tc.name, func(t *testing.T) {
			am := hostedProcMonitor(t, tc.tab)

			toolbar := func() string { return amRender(am, 100, 30)[am.toolRect.Y] }
			if !strings.Contains(toolbar(), "Install in master") {
				t.Error("the toolbar offered no Install in master button")
			}
			if strings.Contains(amRender(am, 100, 30)[am.rect.Y], refreshButtonLabel) {
				t.Error("an unread procedure already offers the Refresh button")
			}
			am.procTab().applyResult(&query.Result{})
			if am.refreshRect.IsZero() {
				t.Error("a successful empty result did not expose Refresh")
			}
			if strings.Contains(toolbar(), "Pause") || strings.Contains(toolbar(), "rate:") {
				t.Errorf("toolbar = %q, want no auto-refresh controls", toolbar())
			}

			am.procTab().loc = activity.ProcMaster
			am.buildTools()
			if strings.Contains(toolbar(), "Install in master") {
				t.Error("Install in master survived the procedure already being in master")
			}
		})
	}
}

// An open More item for Install acts only on the tab and write it was opened
// for: not on the other procedure's Install, nor on an Update.
func TestActivityMonitorInstallItemIsForItsOwnProcedure(t *testing.T) {
	install := func(am *ActivityMonitor) *controls.ToolCell {
		t.Helper()
		am.procTab().conn, am.procTab().busy = am.conn, false
		am.buildTools()
		for i := range am.tools.Cells {
			if c := &am.tools.Cells[i]; strings.HasSuffix(c.Label, " in master") {
				return c
			}
		}
		t.Fatal("no Install or Update cell")
		return nil
	}
	am := hostedProcMonitor(t, amTabBlock)
	block := install(am).ID
	am.setTab(amTabSessions)
	sessions := install(am).ID
	am.procTab().loc, am.procTab().masterStale = activity.ProcMaster, true
	update := install(am).ID
	if block == "" || sessions == "" || update == "" || block == sessions || sessions == update {
		t.Errorf("IDs block %q, sessions %q, update %q; want three commands", block, sessions, update)
	}
}

// The grid gets arrows, but Tab stays the panel's so the keyboard can leave.
func TestActivityMonitorProcTabKeyRouting(t *testing.T) {
	am := hostedProcMonitor(t, amTabBlock)
	am.procTab().loc = activity.ProcTempDB
	am.procTab().applyResult(procResult())

	if !amKey(am, tcell.KeyDown) {
		t.Fatal("Down did not reach the Block grid")
	}
	if row, _ := am.blk.grid.SelectedCell(); row != 1 {
		t.Errorf("Block grid selected row = %d, want 1", row)
	}
	if !amKey(am, tcell.KeyTab) {
		t.Fatal("Tab was not handled on the Block tab")
	}
	if am.tab != amTabHistory {
		t.Errorf("Tab from Block landed on tab %d, want History", am.tab)
	}
}

// Without a connection the tab says so.
func TestActivityMonitorProcTabWithoutConnection(t *testing.T) {
	for _, tc := range procTabs {
		t.Run(tc.name, func(t *testing.T) {
			am := hostedProcMonitor(t, tc.tab)
			pt := am.procTab()
			if pt.status != "Not connected" {
				t.Errorf("status = %q, want %q", pt.status, "Not connected")
			}
			if pt.conn != nil {
				t.Error("the tab opened a connection it had no server for")
			}
		})
	}
}

// sp_WhoIsActive is someone else's GPL-3.0 work; the credit row must be drawn
// and not covered by the grid.
func TestActivityMonitorSessionsCreditsWhoIsActive(t *testing.T) {
	am := hostedProcMonitor(t, amTabSessions)
	am.sess.loc = activity.ProcTempDB
	am.sess.applyResult(procResult())

	rows := amRender(am, 120, 30)
	credit := rows[am.contentRect.Y]
	for _, want := range []string{"sp_WhoIsActive", activity.WhoIsActiveAuthor} {
		if !strings.Contains(credit, want) {
			t.Errorf("the Sessions credit row = %q, missing %q", credit, want)
		}
	}
	if am.sess.gridRect.Y <= am.contentRect.Y {
		t.Error("the grid was laid out over the credit row")
	}
	if !amRowsContain(rows, "blktree") {
		t.Error("the credit row cost the grid its headers")
	}
}

// Sessions runs sp_WhoIsActive under its non-sp_ tempdb name.
func TestActivityMonitorSessionsUsesWhoIsActive(t *testing.T) {
	am := newTestActivityMonitor(100, 30)
	if am.sess.proc != activity.WhoIsActiveProc {
		t.Fatal("the Sessions tab is not backed by sp_WhoIsActive")
	}
	if got := am.sess.proc.Exec(activity.ProcTempDB); !strings.HasPrefix(got, "exec tempdb.dbo.usp_WhoIsActive") {
		t.Errorf("Sessions Exec = %q", got)
	}
}

// A tempdb copy an earlier gossms installed is replaced when its stored
// definition differs, and left alone when it matches: the copy lives until a
// restart, so without this a fixed body never reaches a server that already
// has one (review plan 2026-10-16, U1).
func TestActivityMonitorProcTabReplacesAStaleTempDBCopy(t *testing.T) {
	for _, tc := range []struct {
		name    string
		stored  string
		install bool
	}{
		{"stale", "create   procedure dbo.usp_block as select 1", true},
		{"current", activity.BlockProc.Script(activity.ProcTempDB), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			am := hostedProcMonitor(t, amTabBlock)
			conn, inst := newGConn(t,
				fakeResponse{match: "object_id('master.dbo.sp_block', 'P')", cols: 2, rows: [][]driver.Value{{false, true}}},
				fakeResponse{match: "from tempdb.sys.sql_modules", cols: 1, rows: [][]driver.Value{{tc.stored}}},
			)
			pt := am.procTab()
			pt.conn = conn
			pt.resolveProc()
			drainUntil(t, am.app, func() bool { return pt.loc == activity.ProcTempDB }, "the procedure resolved")

			installed := false
			for _, s := range inst.Statements() {
				if strings.Contains(s, "exec tempdb.sys.sp_executesql @stmt") {
					installed = true
				}
			}
			if installed != tc.install {
				t.Errorf("installed = %v, want %v; statements: %v", installed, tc.install, inst.Statements())
			}
		})
	}
}

// A master copy that is not this build's is offered for update, not replaced:
// master's may be a DBA's own. One that matches offers nothing.
func TestActivityMonitorProcTabOffersUpdateForAStaleMasterCopy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stored string
		offer  bool
	}{
		{"stale", "create   procedure dbo.sp_block as select 1", true},
		{"current", activity.BlockProc.Script(activity.ProcMaster), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			am := hostedProcMonitor(t, amTabBlock)
			conn, inst := newGConn(t,
				fakeResponse{match: "object_id('master.dbo.sp_block', 'P')", cols: 2, rows: [][]driver.Value{{true, false}}},
				fakeResponse{match: "from master.sys.sql_modules", cols: 1, rows: [][]driver.Value{{tc.stored}}},
			)
			pt := am.procTab()
			pt.conn = conn
			pt.resolveProc()
			drainUntil(t, am.app, func() bool { return pt.loc == activity.ProcMaster }, "the procedure resolved")

			for _, s := range inst.Statements() {
				if strings.Contains(s, "sp_executesql @stmt") {
					t.Errorf("master's copy was replaced without asking: %v", s)
				}
			}
			if pt.masterStale != tc.offer {
				t.Errorf("masterStale = %v, want %v", pt.masterStale, tc.offer)
			}
			am.buildTools()
			bar := amRender(am, 100, 30)[am.toolRect.Y]
			if got := strings.Contains(bar, "Update in master"); got != tc.offer {
				t.Errorf("Update in master offered = %v, want %v; toolbar %q", got, tc.offer, bar)
			}
			if strings.Contains(bar, "Install in master") {
				t.Errorf("Install in master offered over master's own copy; toolbar %q", bar)
			}
		})
	}
}

// Update in master is hidden without CONTROL SERVER: such a login may not read
// the definition, which reads as differing, so the offer would be unfounded.
func TestActivityMonitorProcTabUpdateInMasterNeedsControlServer(t *testing.T) {
	for _, tc := range []struct {
		name    string
		granted bool
	}{{"denied", false}, {"granted", true}} {
		t.Run(tc.name, func(t *testing.T) {
			am := hostedProcMonitor(t, amTabBlock)
			pt := am.procTab()
			// The gate asks the panel's probed connection; the tab's own is an
			// unprobed clone that would fail open.
			if tc.granted {
				am.conn = serverRoleConn(t, []string{"CONTROL SERVER"}, nil, nil, []string{"sysadmin"})
			} else {
				am.conn = serverRoleConn(t, nil, []string{"CONTROL SERVER"}, nil, []string{"sysadmin"})
			}
			pt.conn, _ = newGConn(t)
			pt.loc, pt.masterStale = activity.ProcMaster, true
			am.buildTools()
			if got := strings.Contains(amRender(am, 100, 30)[am.toolRect.Y], "Update in master"); got != tc.granted {
				t.Errorf("Update in master offered = %v, want %v", got, tc.granted)
			}
		})
	}
}

// killTarget is the Block tab of a hosted panel with row 1 (session 57)
// selected, its own connection answering the session read with session.
func killTarget(t *testing.T, session []driver.Value) (*ActivityMonitor, *amProcTab, *gFake) {
	t.Helper()
	am := hostedProcMonitor(t, amTabBlock)
	installDialog(am.app, dialogs.NewAlertDialog())
	am.conn = probedConn(t, "", []string{"ALTER ANY CONNECTION"}, nil, nil, nil)
	var rows [][]driver.Value
	if session != nil {
		rows = [][]driver.Value{session}
	}
	sc, inst := newGConn(t, fakeResponse{match: "WHERE  s.session_id = @p1", arg: "57", cols: 29, rows: rows})
	pt := am.procTab()
	pt.conn = sc
	pt.loc = activity.ProcTempDB
	pt.applyResult(procResult())
	pt.grid.SetSelectedRow(1)
	return am, pt, inst
}

// sessionRow is a session read row: id 57 from program, client process pid,
// on the reading connection's host.
func sessionRow(program string, pid int) []driver.Value {
	return []driver.Value{int64(57), "appuser", "ws7", program, "appdb", "sleeping",
		int64(0), int64(0), int64(0), nil, nil, "", "",
		int64(0), int64(0), int64(0), int64(0),
		int64(0), nil, int64(0), "", int64(pid), true, true,
		int64(0), int64(0), int64(0), int64(0), int64(0)}
}

// killItem is the grid menu's Kill Process item.
func killItem(t *testing.T, pt *amProcTab) controls.MenuItem {
	t.Helper()
	for _, it := range pt.menuItems() {
		if it.Label == "Kill Process..." {
			return it
		}
	}
	t.Fatal("no Kill Process item")
	return controls.MenuItem{}
}

func killStatements(inst *gFake) []string {
	return slices.DeleteFunc(inst.Statements(), func(s string) bool { return !strings.Contains(s, "KILL") })
}

// KILL needs ALTER ANY CONNECTION, which processadmin carries; a login
// without it gets the item disabled and told what is missing.
func TestKillProcessIsGatedOnAlterAnyConnection(t *testing.T) {
	_, pt, _ := killTarget(t, nil)
	if it := killItem(t, pt); it.Enabled != nil && !it.Enabled() {
		t.Error("Kill Process withheld from a login holding ALTER ANY CONNECTION")
	}
	pt.am.conn = probedConn(t, "", nil, []string{"ALTER ANY CONNECTION"}, nil, nil)
	it := killItem(t, pt)
	if it.Enabled == nil || it.Enabled() {
		t.Error("Kill Process offered to a login without ALTER ANY CONNECTION")
	}
	if it.Note != "needs ALTER ANY CONNECTION" {
		t.Errorf("note = %q", it.Note)
	}
}

// The confirmation names the session the server reports now, opens on No,
// and Yes sends KILL for the selected row's session.
func TestKillProcessConfirmsThenKills(t *testing.T) {
	synctest.Test(t, testKillProcessConfirmsThenKills)
}

func testKillProcessConfirmsThenKills(t *testing.T) {
	am, pt, inst := killTarget(t, sessionRow("SSMS", 4242))
	a := am.app
	killItem(t, pt).Action()
	drainUntil(t, a, a.confirmDialog().Visible, "the kill confirmation")
	for _, want := range []string{"session 57", "appuser", "ws7", "appdb"} {
		if !strings.Contains(a.confirmDialog().Message(), want) {
			t.Errorf("confirmation %q does not name %q", a.confirmDialog().Message(), want)
		}
	}
	beforeNo := len(inst.Queries())
	original := pt.result
	answerConfirm(t, a, false) // Enter on the opening focus
	if a.progressDialog().Running() {
		t.Fatal("Enter on the opening focus started a termination job")
	}
	synctest.Wait()
	a.drainPending()
	synctest.Wait()
	if len(inst.Queries()) != beforeNo || pt.result != original || pt.busy {
		t.Fatal("default No read an identity, wrote, refreshed or removed a row")
	}

	killItem(t, pt).Action()
	drainUntil(t, a, a.confirmDialog().Visible, "the kill confirmation")
	fresh := sessionRow("SSMS", 4242)
	fresh[5], fresh[6], fresh[8], fresh[10] = "running", int64(17), int64(12345), "SELECT another batch"
	inst.Rescript([]fakeResponse{
		{match: "WHERE  s.session_id = @p1", arg: "57", cols: 29, rows: [][]driver.Value{fresh}},
		{match: "usp_block", cols: 2, colNames: []string{"blktree", "sql text"}},
	})
	a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
	a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	drainUntil(t, a, func() bool { return a.statusText == "Session 57 killed" }, "the kill to finish")
	if got := killStatements(inst); len(got) != 1 || got[0] != "KILL 57" {
		t.Errorf("statements = %q, want KILL 57", got)
	}
}

// The panel's own connections are refused before the server's Msg 6104 —
// and so is any other Activity Monitor connection of this process, whose
// loss would break a tab. The same program from another process is fair game.
func TestKillProcessRefusesTheMonitorsOwnSession(t *testing.T) {
	for _, c := range []struct {
		name    string
		session []driver.Value
		refused bool
	}{
		{"own", sessionRow(db.RoleActivityMonitor.ApplicationName(), os.Getpid()), true},
		{"another gossms", sessionRow(db.RoleActivityMonitor.ApplicationName(), os.Getpid()+1), false},
		{"own query window", sessionRow(db.RoleQuery.ApplicationName(), os.Getpid()), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			am, pt, inst := killTarget(t, c.session)
			a := am.app
			killItem(t, pt).Action()
			drainUntil(t, a, func() bool { return a.alertDialog().Visible() || a.confirmDialog().Visible() }, "an answer")
			if got := a.alertDialog().Visible(); got != c.refused {
				t.Errorf("refused = %v, want %v (alert %q)", got, c.refused, a.alertDialog().Message())
			}
			if len(killStatements(inst)) != 0 {
				t.Error("KILL sent before a confirmation")
			}
		})
	}

	// From another host the same pid is another process.
	other := sessionRow(db.RoleActivityMonitor.ApplicationName(), os.Getpid())
	other[22] = false
	am, pt, _ := killTarget(t, other)
	killItem(t, pt).Action()
	drainUntil(t, am.app, am.app.confirmDialog().Visible, "the kill confirmation")
}

// A missing fresh identity may mean termination, visibility loss or a scope
// change. None of those allows killing the cached session ID.
func TestKillProcessOfAnUnavailableSession(t *testing.T) {
	am, pt, inst := killTarget(t, nil)
	a := am.app
	killItem(t, pt).Action()
	drainUntil(t, a, func() bool { return a.alertDialog().Visible() && !pt.busy }, "the unavailable-session alert and refresh")
	if !strings.Contains(a.alertDialog().Message(), "Session 57 was not found") ||
		strings.Contains(a.alertDialog().Message(), "has ended") {
		t.Errorf("alert = %q", a.alertDialog().Message())
	}
	if a.confirmDialog().Visible() || len(killStatements(inst)) != 0 {
		t.Error("an unavailable session was offered for killing")
	}
}

// A refused Install says why as "Label: reason", naming CONTROL SERVER only
// when that is the reason: while a read is out the grey speaks for itself, and
// the right would be named to a login whose rights are not what stopped it.
func TestActivityMonitorProcTabInstallRefusalNamesTheRightOnlyWhenDenied(t *testing.T) {
	am := hostedProcMonitor(t, amTabBlock)
	pt := am.procTab()
	am.conn = serverRoleConn(t, nil, []string{"CONTROL SERVER"}, nil, []string{"sysadmin"})
	pt.conn, _ = newGConn(t) // the tab's own clone, never probed: must not be what the gate asks
	pt.loc = activity.ProcTempDB
	install := func() {
		t.Helper()
		am.buildTools()
		i := slices.IndexFunc(am.tools.Cells, func(c controls.ToolCell) bool { return c.Label == "Install in master" })
		if i < 0 {
			t.Fatal("no Install in master cell")
		}
		am.app.setStatus("")
		am.tools.RunCell(i)
	}

	install()
	if got, want := am.app.statusText, "Install in master: "+gate.RequiresText(gate.ControlServer); got != want {
		t.Errorf("denied: status = %q, want %q", got, want)
	}
	if am.app.confirmDialog().Visible() {
		t.Error("a withheld Install still asked for confirmation")
	}

	pt.busy = true
	install()
	if got := am.app.statusText; got != "" {
		t.Errorf("busy: status = %q, want nothing — a read in flight is not a missing right", got)
	}
}

// Sessions offers its switches, off at first; Block has none. Turning one on
// re-runs with its parameter and shows it checked.
func TestActivityMonitorSessionsOptionSwitches(t *testing.T) {
	am := hostedProcMonitor(t, amTabSessions)
	toolbar := func() string { return amRender(am, 120, 30)[am.toolRect.Y] }
	for _, o := range activity.WhoIsActiveProc.Options {
		if !strings.Contains(toolbar(), "☐ "+o.Label) {
			t.Errorf("toolbar = %q, want %q off", toolbar(), o.Label)
		}
	}
	pt := am.procTab()
	if got := pt.proc.Exec(activity.ProcTempDB, pt.optionsOn()...); got != pt.proc.Exec(activity.ProcTempDB) {
		t.Errorf("with every switch off the run is %q, want no option parameters", got)
	}

	// Its letter, either case, flips it (the re-run finds no connection here).
	if !amRune(am, unicode.ToUpper(pt.proc.Options[1].Key)) {
		t.Fatalf("%q did not reach the switch", unicode.ToUpper(pt.proc.Options[1].Key))
	}
	if !strings.Contains(toolbar(), "☑ "+pt.proc.Options[1].Label) {
		t.Errorf("toolbar = %q, want %q checked", toolbar(), pt.proc.Options[1].Label)
	}
	if got := pt.proc.Exec(activity.ProcTempDB, pt.optionsOn()...); !strings.Contains(got, pt.proc.Options[1].Param) ||
		strings.Contains(got, pt.proc.Options[0].Param) {
		t.Errorf("the run is %q, want only %s", got, pt.proc.Options[1].Param)
	}

	pt.busy = true
	am.buildTools()
	for _, c := range am.tools.Cells[1 : 1+len(pt.proc.Options)] {
		if !c.Disabled {
			t.Errorf("%q stays live while a run is in flight", c.Label)
		}
	}

	pt.busy = false
	am.setTab(amTabBlock)
	if strings.Contains(toolbar(), "☐") || strings.Contains(toolbar(), "☑") {
		t.Errorf("Block's toolbar = %q, want no switches", toolbar())
	}
	if amRune(am, pt.proc.Options[0].Key) {
		t.Errorf("%q acted on Block, which has no switches", pt.proc.Options[0].Key)
	}
}

// A run whose columns differ (Additional Info adds one mid-row) keeps each
// dragged width on its column: kept by index, it landed on another column.
func TestActivityMonitorProcTabColumnChangeKeepsWidthsByColumn(t *testing.T) {
	am := hostedProcMonitor(t, amTabSessions)
	pt := am.procTab()
	pt.loc = activity.ProcTempDB
	pt.applyResult(procResult())
	pt.grid.SetColumnWidth(2, 40)

	wider := procResult()
	set := &wider.Sets[0]
	set.Columns = slices.Insert(set.Columns, 2, "additional_info")
	set.ColumnTypes = slices.Insert(set.ColumnTypes, 2, "xml")
	for i := range set.Rows {
		set.Rows[i] = slices.Insert(set.Rows[i], 2, "<additional_info/>")
	}
	pt.applyResult(wider)
	if got := pt.grid.ColumnWidth(2); got == 40 {
		t.Error("sql text's dragged width moved onto additional_info")
	}
	if got := pt.grid.ColumnWidth(3); got != 40 {
		t.Errorf("sql text's width = %d after the insert, want its dragged 40", got)
	}
}
