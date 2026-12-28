package tui

import (
	"database/sql/driver"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/config"
	fabricdata "github.com/radix29/gossms/internal/fabricdw"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/gossms/internal/query"
	fabricui "github.com/radix29/gossms/internal/tui/fabricdw"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
)

func TestFabricBlockResultUsesSharedBlockPresentation(t *testing.T) {
	const resource = "OBJECT: 27:532353111:0"
	sqlText := "ALTER TABLE dbo.items ADD value int; -- SQL_PREVIEW_MARKER\n" + strings.Repeat("-- complete SQL\n", 80)
	for _, engine := range []string{"native", "fabric"} {
		t.Run(engine, func(t *testing.T) {
			am := hostedProcMonitor(t, amTabBlock)
			if engine == "fabric" {
				am = newFabricActivityMonitor(t)
				am.tab = amTabBlock
				am.blk.grid = am.blk.newGrid()
			}
			am.app.cfg.MaxCellLength = 14
			am.SetBounds(0, 0, 220, 35)
			res := fabricui.BlockingResult(&fabricdata.BlockingSnapshot{Sessions: []*gosmo.ActiveSession{
				{SessionID: 200, Status: "sleeping", RecentText: "idle holder SQL"},
				{SessionID: 201, BlockingSessionID: 200, WaitType: "LCK_M_SCH_M",
					WaitTimeMS: 83000, WaitResource: resource, Command: "ALTER TABLE", CommandText: sqlText},
			}})
			if engine == "native" {
				res.Sets[0].Rows[1][0] = "|------  201"
				res.Sets[0].ColumnTypes[slices.Index(res.Sets[0].Columns, "sql text")] = "xml"
				res.Sets[0].Rows[1][slices.Index(res.Sets[0].Columns, "sql text")] = "<?query --\n" + sqlText + "\n--?>"
			}
			pt := am.blk
			pt.applyResult(res)
			frame := amRender(am, 220, 35)
			if !amRowsContain(frame, "└─ 201") {
				t.Fatal("shared grid lost the producer's tree")
			}
			for _, tc := range []struct {
				column, want string
			}{{"blktree", "201"}, {"wait time", "00:01:23"}, {"wait resource", resource}, {"sql text", sqlText}} {
				pt.grid.SetSelectedCell(1, pt.grid.ColumnIndex(tc.column))
				if got := pt.grid.SelectedCellsText(); got != tc.want {
					t.Fatalf("%s copy = %q, want %q", tc.column, got, tc.want)
				}
			}
			header := frame[pt.gridRect.Y]
			for _, tc := range []struct {
				column, marker string
				want           bool
			}{
				{"type", "Session 200", true},
				{"sql text", "SQL_PREVIEW_MARKER", true},
				{"wait resource", "532353111", false},
			} {
				at := strings.Index(header, tc.column)
				if at < 0 {
					t.Fatalf("missing actual header %q: %s", tc.column, header)
				}
				x := core.DisplayWidth(header[:at]) + 1
				am.HandleMouse(tcell.NewEventMouse(x, pt.gridRect.Y+3, tcell.ButtonNone, 0))
				if got := amRowsContain(amRender(am, 220, 35), tc.marker); got != tc.want {
					t.Fatalf("%s passive hint visible = %v, want %v", tc.column, got, tc.want)
				}
			}
			pt.grid.SetSelectedCell(1, pt.grid.ColumnIndex("sql text"))
			pt.grid.ShowValue()
			panel, ok := am.app.panels.ActivePanel().(*QueryPanel)
			if !ok || panel.conn != nil || panel.lang != format.LangSQL || panel.editor.Text() != sqlText {
				t.Fatal("SQL Show Value did not preserve the complete text in an unconnected SQL editor")
			}
		})
	}
}

func TestFabricBlockLoadsReadOnlyAndKeepsLastSnapshotOnFailure(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.app.cfg.MaxCellLength = config.DefaultMaxCellLength
	conn, fake := newGConnFabric(t, true,
		fakeResponse{match: "SELECT DB_NAME()", cols: 1, rows: [][]driver.Value{{"Warehouse A"}}},
		fakeResponse{match: "FROM sys.dm_exec_sessions AS s", cols: 10, rows: [][]driver.Value{
			{int64(99), int64(0), "sleeping", int64(1), "host", "", "", int64(0), "", ""},
			{int64(100), int64(99), "running", int64(0), "host", "ALTER TABLE", "LCK_M_SCH_S", int64(28), "OBJECT: 5:1:0", "waiting ALTER"},
			{int64(101), int64(100), "running", int64(0), "host", "ALTER TABLE", "LCK_M_SCH_M", int64(12), "OBJECT: 5:1:0", "next waiting ALTER"},
		}},
		fakeResponse{match: "FROM sys.dm_exec_connections AS c", cols: 2, rows: [][]driver.Value{{int64(99), "idle holder ALTER"}}},
	)
	pt := am.blk
	pt.conn = conn // activation must not dial the fake server's address
	am.setTab(amTabBlock)
	pt.conn = nil
	pt.connected(conn, nil)
	drainUntil(t, am.app, func() bool { return !pt.busy }, "Fabric Block snapshot")
	if pt.loc != activity.ProcNone || pt.result == nil || len(pt.result.Sets[0].Rows) != 3 {
		t.Fatalf("Fabric did not load a procedure-free blocking snapshot: location=%v status=%q", pt.loc, pt.status)
	}
	if am.contentRect.Y != am.toolRect.Y+1 || pt.gridRect.Y != am.contentRect.Y+1 {
		t.Fatal("leaving the Fabric canvas retained its extra controls row")
	}
	if !strings.Contains(pt.status, "Fabric DW blocking (Warehouse A)") ||
		!amRowsContain(amRender(am, 110, 30), "idle holder ALTER") {
		t.Fatalf("Fabric Block lost its warehouse identity or idle head text: status=%q rows=%v",
			pt.status, amRender(am, 110, 30))
	}
	if items := pt.menuItems(); len(am.tools.Cells) != 1 || am.tools.Cells[0].ID != amFilterID || len(items) != 1 || items[0].Label != "Kill Process..." {
		t.Fatal("Fabric Block did not offer just its supported session action")
	}
	for _, branch := range []string{"└─ 100", "   └─ 101"} {
		if !amRowsContain(amRender(am, 110, 30), branch) {
			t.Fatalf("blocking tree branch %q is not visible in the grid", branch)
		}
	}
	pt.grid.SetSelectedRow(2)
	if spid, ok := pt.selectedSession(); !ok || spid != 101 {
		t.Fatalf("tree session selection = %d, %v", spid, ok)
	}
	pt.confirmInstallInMaster()
	pt.installInMaster()
	oldResult, oldTime := pt.result, pt.sampleAt
	fake.Rescript([]fakeResponse{
		{match: "SELECT DB_NAME()", cols: 1, rows: [][]driver.Value{{"Warehouse A"}}},
		{match: "FROM sys.dm_exec_sessions AS s", err: errors.New("sessions denied")},
	})
	pt.refresh()
	drainUntil(t, am.app, func() bool { return !pt.busy }, "Fabric Block denial")
	if pt.result != oldResult || !pt.sampleAt.Equal(oldTime) || !strings.Contains(pt.status, "sessions denied") {
		t.Fatal("a denied refresh replaced the last successful data/time or concealed its error")
	}
	if writes := fake.Statements(); len(writes) != 0 {
		t.Fatalf("Fabric Block installed or executed a native procedure: %v", writes)
	}
	am.setTab(amTabFabricPools)
	if am.contentRect.Y != am.toolRect.Y+2 {
		t.Fatal("returning to a Fabric canvas did not restore its controls row")
	}
}

func TestFabricBlockKillConfirmsExecutesThenClosesAndRefreshes(t *testing.T) {
	synctest.Test(t, testFabricBlockKillConfirmsExecutesThenClosesAndRefreshes)
}

func testFabricBlockKillConfirmsExecutesThenClosesAndRefreshes(t *testing.T) {
	am := newFabricActivityMonitor(t)
	a := am.app
	installDialog(a, dialogs.NewAlertDialog())
	conn, fake := newGConnFabric(t, true,
		fakeResponse{match: "SELECT DB_NAME()", cols: 1, rows: [][]driver.Value{{"Warehouse A"}}},
		fakeResponse{match: "CROSS JOIN sys.dm_exec_sessions AS caller", arg: "57", cols: 8, rows: [][]driver.Value{
			{int64(57), "appuser", "ws7", "SSMS", "Warehouse A", int64(4242), true, true},
		}},
		fakeResponse{match: "LEFT JOIN sys.dm_exec_requests AS r", cols: 10},
	)
	am.conn, am.tab = conn, amTabBlock
	pt := am.blk
	pt.conn, pt.grid = conn, pt.newGrid()
	pt.applyResult(&query.Result{Sets: []query.ResultSet{{
		Columns: []string{"blktree", "sql text"}, Rows: [][]string{{"│  └─ 0057", "ALTER TABLE"}},
	}}})
	original := pt.result
	killItem(t, pt).Action()
	drainUntil(t, a, a.confirmDialog().Visible, "Fabric kill confirmation")
	if !strings.Contains(a.confirmDialog().Message(), "appuser") ||
		!strings.Contains(a.confirmDialog().Message(), "Warehouse A") {
		t.Fatal("confirmation did not use the freshly read Fabric session identity")
	}
	beforeNo := len(fake.Queries())
	answerConfirm(t, a, false)
	if a.progressDialog().Running() {
		t.Fatal("default No started a termination job")
	}
	synctest.Wait()
	a.drainPending()
	synctest.Wait()
	if len(fake.Queries()) != beforeNo || pt.result != original || pt.busy {
		t.Fatal("default No read an identity, wrote, refreshed or removed a row")
	}
	killItem(t, pt).Action()
	drainUntil(t, a, a.confirmDialog().Visible, "second Fabric kill confirmation")
	a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", 0))
	a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	drainUntil(t, a, func() bool {
		return pt.result != original && !pt.busy && !a.progressDialog().Running()
	}, "actual Fabric KILL and automatic refresh")
	if got := killStatements(fake); len(got) != 1 || got[0] != "KILL 57" {
		t.Fatalf("session termination = %q; expected the clean numeric SPID", got)
	}
	if a.confirmDialog().Visible() || a.progressDialog().Visible() || len(pt.result.Sets[0].Rows) != 0 {
		t.Fatal("kill popup stayed open or the refreshed grid retained a removed server row")
	}
}

func TestBlockKillUsesTheSoleSelectedRowInsteadOfTheCursor(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		engine := "native"
		if fabric {
			engine = "fabric"
		}
		for _, selection := range []string{"sole mark", "multiple marks", "no marks"} {
			t.Run(engine+"/"+selection, func(t *testing.T) {
				am := hostedProcMonitor(t, amTabBlock)
				if fabric {
					am = newFabricActivityMonitor(t)
					am.tab = amTabBlock
				}
				a, pt := am.app, am.blk
				installDialog(a, dialogs.NewAlertDialog())
				identity := "WHERE  s.session_id = @p1"
				responses := []fakeResponse{
					{match: "usp_block", cols: 2, colNames: []string{"blktree", "sql text"}},
				}
				if fabric {
					identity = "CROSS JOIN sys.dm_exec_sessions AS caller"
					responses = []fakeResponse{
						{match: "SELECT DB_NAME()", cols: 1, rows: [][]driver.Value{{"Warehouse A"}}},
						{match: "LEFT JOIN sys.dm_exec_requests AS r", cols: 10},
					}
				}
				for _, id := range []int{57, 58} {
					row := sessionRow("SSMS", 4242)
					row[0] = int64(id)
					if fabric {
						row = []driver.Value{int64(id), "appuser", "ws7", "SSMS", "Warehouse A", int64(4242), true, true}
					}
					responses = append(responses, fakeResponse{
						match: identity, arg: strconv.Itoa(id), cols: len(row), rows: [][]driver.Value{row},
					})
				}
				conn, fake := newGConnFabric(t, fabric, responses...)
				am.conn = conn
				if !fabric {
					am.conn = probedConn(t, "", []string{"ALTER ANY CONNECTION"}, nil, nil, nil)
				}
				pt.conn, pt.grid, pt.loc = conn, pt.newGrid(), activity.ProcTempDB
				pt.applyResult(&query.Result{Sets: []query.ResultSet{{
					Columns: []string{"blktree", "sql text"}, Rows: [][]string{{"57", "first"}, {"58", "second"}},
				}}})
				g := pt.grid
				g.SetBounds(0, 0, 100, 12)
				click := func(row int, modifiers tcell.ModMask) {
					g.HandleMouse(tcell.NewEventMouse(6, row+2, tcell.Button1, modifiers))
					g.HandleMouse(tcell.NewEventMouse(6, row+2, tcell.ButtonNone, 0))
				}
				click(0, 0)
				click(1, tcell.ModCtrl)
				if selection != "multiple marks" {
					click(1, tcell.ModCtrl)
				}
				if selection == "no marks" {
					click(0, tcell.ModCtrl)
				}
				if selection != "sole mark" {
					item := killItem(t, pt)
					if item.Action != nil || item.Enabled == nil || item.Enabled() {
						t.Fatalf("ambiguous %s offered session termination", selection)
					}
					return
				}
				if !slices.Equal(g.SelectedRows(), []int{0}) || g.SelectedRow() != 1 {
					t.Fatal("fixture did not leave the cursor on the deselected row")
				}
				g.HandleMouse(tcell.NewEventMouse(6, 2, tcell.Button2, 0))
				g.HandleMouse(tcell.NewEventMouse(6, 2, tcell.ButtonNone, 0))
				if !g.OverlayActive() {
					t.Fatal("right-click did not open the actual grid menu")
				}
				for range 3 {
					g.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
				}
				g.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
				drainUntil(t, a, a.confirmDialog().Visible, "selected-row menu confirmation")
				a.modals.Sync()
				if !strings.Contains(a.confirmDialog().Message(), "Kill session 57?") {
					t.Fatalf("menu targeted the deselected cursor: %q", a.confirmDialog().Message())
				}
				original := pt.result
				a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", 0))
				a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
				drainUntil(t, a, func() bool {
					return !a.progressDialog().Running() && !pt.busy && pt.result != original
				}, "selected-row termination and refresh")
				if got := killStatements(fake); !slices.Equal(got, []string{"KILL 57"}) {
					t.Fatalf("selected-row termination = %v", got)
				}
				reads := 0
				for _, q := range fake.Queries() {
					if strings.Contains(q.Text, identity) {
						reads++
						if q.Arg(0) != int64(57) {
							t.Fatalf("identity read targeted a deselected session: %+v", q.Args)
						}
					}
				}
				if reads != 2 {
					t.Fatalf("got %d identity reads, want before confirmation and after Yes", reads)
				}
			})
		}
	}
}

func TestBlockKillRejectsAMismatchedLookupIdentity(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		name := "native"
		if fabric {
			name = "fabric"
		}
		t.Run(name, func(t *testing.T) {
			am := hostedProcMonitor(t, amTabBlock)
			row := sessionRow("SSMS", 4242)
			row[0] = int64(58)
			identity := fakeResponse{match: "WHERE  s.session_id = @p1", arg: "57", cols: len(row), rows: [][]driver.Value{row}}
			if fabric {
				am = newFabricActivityMonitor(t)
				am.tab = amTabBlock
				identity = fakeResponse{match: "CROSS JOIN sys.dm_exec_sessions AS caller", arg: "57", cols: 8,
					rows: [][]driver.Value{{int64(58), "appuser", "ws7", "SSMS", "Warehouse A", int64(4242), true, true}}}
			}
			conn, fake := newGConnFabric(t, fabric,
				fakeResponse{match: "SELECT DB_NAME()", cols: 1, rows: [][]driver.Value{{"Warehouse A"}}},
				identity,
			)
			a, pt := am.app, am.blk
			installDialog(a, dialogs.NewAlertDialog())
			am.conn, pt.conn, pt.grid = conn, conn, pt.newGrid()
			pt.applyResult(&query.Result{Sets: []query.ResultSet{{
				Columns: []string{"blktree"}, Rows: [][]string{{"57"}},
			}}})
			killItem(t, pt).Action()
			drainUntil(t, a, func() bool {
				return a.alertDialog().Visible() || a.confirmDialog().Visible()
			}, "mismatched identity response")
			if a.confirmDialog().Visible() || !strings.Contains(a.alertDialog().Message(), "identity") ||
				len(killStatements(fake)) != 0 {
				t.Fatal("a different returned session identity was offered for termination")
			}
		})
	}
}

func TestFabricBlockMissingKillIdentityDoesNotClaimTermination(t *testing.T) {
	am := newFabricActivityMonitor(t)
	a := am.app
	installDialog(a, dialogs.NewAlertDialog())
	conn, fake := newGConnFabric(t, true,
		fakeResponse{match: "SELECT DB_NAME()", cols: 1, rows: [][]driver.Value{{"Warehouse A"}}},
		fakeResponse{match: "CROSS JOIN sys.dm_exec_sessions AS caller", arg: "57", cols: 8},
		fakeResponse{match: "LEFT JOIN sys.dm_exec_requests AS r", cols: 10, rows: [][]driver.Value{
			{int64(59), int64(0), "running", int64(1), "host", "UPDATE", "", int64(0), "", "fresh holder"},
			{int64(58), int64(59), "running", int64(1), "host", "UPDATE", "LCK_M_X", int64(28), "KEY: 5:1", "fresh waiter"},
		}},
	)
	am.conn, am.tab = conn, amTabBlock
	pt := am.blk
	pt.conn, pt.grid = conn, pt.newGrid()
	pt.applyResult(&query.Result{Sets: []query.ResultSet{{
		Columns: []string{"blktree", "sql text"}, Rows: [][]string{{"57", "previously visible holder"}},
	}}})
	original := pt.result
	killItem(t, pt).Action()
	drainUntil(t, a, func() bool {
		return a.alertDialog().Visible() && !pt.busy && pt.result != original
	}, "unavailable Fabric identity alert and fresh scoped snapshot")
	message := a.alertDialog().Message()
	if !strings.Contains(message, "Session 57 was not found") ||
		!strings.Contains(message, "visible in this scope") || strings.Contains(message, "has ended") {
		t.Fatalf("scoped identity absence became confirmed termination: %q", message)
	}
	if a.confirmDialog().Visible() || len(killStatements(fake)) != 0 {
		t.Fatal("a session with no fresh in-scope identity was offered for termination")
	}
	pt.grid.SetSelectedRow(0)
	if id, ok := pt.selectedSession(); !ok || id != 59 || len(pt.result.Sets[0].Rows) != 2 {
		t.Fatal("missing identity did not refresh from the server's new scoped snapshot")
	}
}

func TestFabricBlockRequiresWarehouseBeforeDialling(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.warehouse = ""
	am.setTab(amTabBlock)
	if am.blk.busy || am.blk.conn != nil || !strings.Contains(am.blk.status, "Select a warehouse") {
		t.Fatalf("Fabric Block attempted an implicit master connection: %q", am.blk.status)
	}

	if len(am.tools.Cells) != 1 || am.tools.Cells[0].ID != amFilterID {
		t.Fatal("unbound Fabric Block offered procedure installation")
	}
}

func TestBlockKillRechecksIdentityAfterConfirmation(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		name := "native"
		if fabric {
			name = "fabric"
		}
		for _, scenario := range []string{"changed", "missing", "unreadable"} {
			t.Run(name+"/"+scenario, func(t *testing.T) {
				am := hostedProcMonitor(t, amTabBlock)
				identity := fakeResponse{match: "WHERE  s.session_id = @p1", arg: "57", cols: 29,
					rows: [][]driver.Value{sessionRow("SSMS", 4242)}}
				if fabric {
					am = newFabricActivityMonitor(t)
					am.tab = amTabBlock
					identity = fakeResponse{match: "CROSS JOIN sys.dm_exec_sessions AS caller", arg: "57", cols: 8,
						rows: [][]driver.Value{{int64(57), "appuser", "ws7", "SSMS", "Warehouse A", int64(4242), true, true}}}
				}
				responses := func(identity fakeResponse) []fakeResponse {
					return []fakeResponse{
						{match: "SELECT DB_NAME()", cols: 1, rows: [][]driver.Value{{"Warehouse A"}}},
						identity,
						{match: "LEFT JOIN sys.dm_exec_requests AS r", cols: 10},
						{match: "usp_block", cols: 2, colNames: []string{"blktree", "sql text"}},
					}
				}
				conn, fake := newGConnFabric(t, fabric, responses(identity)...)
				a, pt := am.app, am.blk
				am.conn, pt.conn, pt.grid, pt.loc = conn, conn, pt.newGrid(), activity.ProcTempDB
				pt.applyResult(&query.Result{Sets: []query.ResultSet{{
					Columns: []string{"blktree", "sql text"}, Rows: [][]string{{"57", "old holder"}},
				}}})
				original := pt.result
				killItem(t, pt).Action()
				drainUntil(t, a, a.confirmDialog().Visible, "initial session identity confirmation")
				if !strings.Contains(a.confirmDialog().Message(), "appuser") {
					t.Fatal("confirmation did not name the initial identity")
				}
				fresh := identity
				switch scenario {
				case "changed":
					fresh.rows = [][]driver.Value{slices.Clone(identity.rows[0])}
					fresh.rows[0][1] = "different-login"
				case "missing":
					fresh.rows = nil
				case "unreadable":
					fresh.err = errors.New("identity read failed")
				}
				fake.Rescript(responses(fresh))
				a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
				a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
				drainUntil(t, a, func() bool {
					return !a.progressDialog().Running() && !pt.busy && pt.result != original
				}, "confirmed identity refusal and server refresh")
				if statements := killStatements(fake); len(statements) != 0 {
					t.Fatalf("%s identity changed while confirmation was open, but KILL was sent: %v", scenario, statements)
				}
				want := "not killed"
				if scenario == "unreadable" {
					want = "identity read failed"
				}
				if !strings.Contains(a.statusText, want) {
					t.Errorf("refusal reason is not visible: %q", a.statusText)
				}
			})
		}
	}
}

func TestBlockKillQueuesRefreshBehindAnInflightRead(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		name := "native"
		if fabric {
			name = "fabric"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				defer func() {
					if release != nil {
						close(release)
					}
				}()
				am := hostedProcMonitor(t, amTabBlock)
				if fabric {
					am = newFabricActivityMonitor(t)
					am.tab = amTabBlock
				}
				a, pt := am.app, am.blk
				installDialog(a, dialogs.NewAlertDialog())
				responses := []fakeResponse{{
					match: "usp_block", cols: 2, colNames: []string{"blktree", "sql text"},
					rows: [][]driver.Value{{"57", "old holder"}}, block: release,
				}, {match: "WHERE  s.session_id = @p1", arg: "57", cols: 29,
					rows: [][]driver.Value{sessionRow("SSMS", 4242)}}}
				expected := &gosmo.ActiveSession{SessionID: 57, LoginName: "appuser", HostName: "ws7",
					ProgramName: "SSMS", DatabaseName: "appdb", HostProcessID: 4242, FromCallerHost: true, IsUserProcess: true}
				if fabric {
					expected.DatabaseName = "Warehouse A"
					responses = []fakeResponse{
						{match: "SELECT DB_NAME()", cols: 1, rows: [][]driver.Value{{"Warehouse A"}}},
						{match: "CROSS JOIN sys.dm_exec_sessions AS caller", arg: "57", cols: 8,
							rows: [][]driver.Value{{int64(57), "appuser", "ws7", "SSMS", "Warehouse A", int64(4242), true, true}}},
						{match: "FROM sys.dm_exec_sessions AS s", cols: 10, rows: [][]driver.Value{
							{int64(57), int64(0), "sleeping", int64(1), "host", "", "", int64(0), "", ""},
							{int64(58), int64(57), "running", int64(0), "host", "SELECT", "LCK_M_SCH_S", int64(1), "OBJECT: 5:1:0", "waiting read"},
						}},
						{match: "FROM sys.dm_exec_connections AS c", cols: 2,
							rows: [][]driver.Value{{int64(57), "old holder"}}, block: release},
					}
				}

				conn, fake := newGConnFabric(t, fabric, responses...)
				am.conn, pt.conn, pt.grid, pt.loc = conn, conn, pt.newGrid(), activity.ProcTempDB
				pt.applyResult(&query.Result{Sets: []query.ResultSet{{
					Columns: []string{"blktree", "sql text"}, Rows: [][]string{{"57", "old holder"}},
				}}})
				settle := func() {
					for range 4 {
						synctest.Wait()
						a.drainPending()
					}
				}
				pt.refresh()
				settle()
				if !pt.busy {
					t.Fatal("the old snapshot was not held in flight")
				}
				pt.kill(57, expected)
				settle()
				if len(killStatements(fake)) != 1 || a.progressDialog().Running() || !pt.busy {
					t.Fatal("KILL did not complete independently of the old snapshot")
				}
				fake.Rescript([]fakeResponse{
					{match: "SELECT DB_NAME()", cols: 1, rows: [][]driver.Value{{"Warehouse A"}}},
					{match: "FROM sys.dm_exec_sessions AS s", cols: 10},
					{match: "usp_block", cols: 2, colNames: []string{"blktree", "sql text"}},
				})
				close(release)
				release = nil
				settle()
				if pt.busy || pt.result == nil || len(pt.result.Sets) != 1 ||
					len(pt.result.Sets[0].Rows) != 0 {
					t.Fatal("a pre-KILL snapshot replaced the required post-KILL refresh")
				}
			})
		})
	}
}

func TestBlockKillLookupKeepsLatestConfirmation(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		name := "native"
		if fabric {
			name = "fabric"
		}
		for _, scenario := range []string{"older-read-held", "older-result-queued", "other-question", "tab-left", "panel-inactive", "closed"} {
			t.Run(name+"/"+scenario, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					am := hostedProcMonitor(t, amTabBlock)
					if fabric {
						am = newFabricActivityMonitor(t)
						am.tab = amTabBlock
					}
					a, pt := am.app, am.blk
					release := make(chan struct{})
					defer func() {
						if release != nil {
							close(release)
						}
					}()
					identity := func(id int64) fakeResponse {
						row := sessionRow("SSMS", 4242)
						row[0] = id
						response := fakeResponse{match: "WHERE  s.session_id = @p1", arg: strconv.FormatInt(id, 10),
							cols: 29, rows: [][]driver.Value{row}}
						if fabric {
							response.match, response.cols = "CROSS JOIN sys.dm_exec_sessions AS caller", 8
							response.rows = [][]driver.Value{{id, "appuser", "ws7", "SSMS", "Warehouse A", int64(4242), true, true}}
						}
						return response
					}
					older, newer := identity(57), identity(58)
					switch scenario {
					case "older-read-held":
						older.block = release
					case "older-result-queued":
						newer.block = release
					}
					conn, fake := newGConnFabric(t, fabric,
						fakeResponse{match: "SELECT DB_NAME()", cols: 1, rows: [][]driver.Value{{"Warehouse A"}}},
						older, newer,
						fakeResponse{match: "LEFT JOIN sys.dm_exec_requests AS r", cols: 10},
						fakeResponse{match: "usp_block", cols: 2, colNames: []string{"blktree", "sql text"}},
					)
					am.conn, pt.conn, pt.grid, pt.loc = conn, conn, pt.newGrid(), activity.ProcTempDB
					settle := func() {
						for range 4 {
							synctest.Wait()
							a.drainPending()
						}
					}
					pt.lookUpSessionToKill(57)
					synctest.Wait()
					oldContext, ok := fake.ReadContext(older.match)
					if !ok {
						t.Fatal("older lookup never reached the driver")
					}
					switch scenario {
					case "other-question":
						a.confirmDialog().ShowConfirmDefaultNo("Other action", "Keep this question", func(bool) {})
					case "tab-left":
						am.setTab(am.visibleTabs()[0])
					case "panel-inactive":
						am.SetActive(false)
					case "closed":
						am.Close()
					default:
						pt.lookUpSessionToKill(58)
					}
					if scenario == "older-read-held" && oldContext.Err() == nil {
						t.Fatal("newer lookup left the older query running")
					}
					settle()
					switch scenario {
					case "older-read-held":
						if message := a.confirmDialog().Message(); !a.confirmDialog().Visible() || !strings.Contains(message, "Kill session 58?") {
							t.Fatalf("newest lookup did not show session 58: %q", message)
						}
					case "older-result-queued":
						if a.confirmDialog().Visible() {
							t.Fatalf("queued obsolete result opened a question while session 58 was loading: %q", a.confirmDialog().Message())
						}
					case "other-question":
						if a.confirmDialog().Message() != "Keep this question" || len(killStatements(fake)) != 0 {
							t.Fatal("late KILL lookup replaced another action's question")
						}
						return
					default:
						if a.confirmDialog().Visible() || a.alertDialog().Visible() || len(killStatements(fake)) != 0 {
							t.Fatal("abandoned session lookup opened a dialog or sent KILL")
						}
						return
					}
					close(release)
					release = nil
					settle()
					if message := a.confirmDialog().Message(); !a.confirmDialog().Visible() || !strings.Contains(message, "Kill session 58?") {
						t.Fatalf("older lookup replaced the displayed session 58 question: %q", message)
					}
					a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
					a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
					settle()
					if got := killStatements(fake); len(got) != 1 || got[0] != "KILL 58" {
						t.Fatalf("Yes did not terminate only the displayed latest session: %v", got)
					}
				})
			})
		}
	}
}
