package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/tuikittest"
)

func TestUseDatabasePreservesQuerySessionAndResults(t *testing.T) {
	for _, edition := range []gosmo.EngineEdition{gosmo.EngineEnterprise, gosmo.EngineAzureManagedInst, gosmo.EngineAzureSynapseSrvls} {
		t.Run(edition.String(), func(t *testing.T) {
			a := newTestApp()
			qp, inst := hostedSessionPanelOn(t, a, edition == gosmo.EngineAzureSynapseSrvls, 2)
			qp.conn.Server.Info().EngineEdition = edition
			inst.Rescript([]fakeResponse{
				{match: "USE [Sa]]les]"},
				{match: "@@TRANCOUNT", cols: 3, rows: [][]driver.Value{{int64(61), "Sa]les", int64(2)}}},
			})
			sc := &db.ServerConn{Opts: qp.conn.Opts, Server: qp.conn.Server}
			node := &explorerNode{data: nodeData{Type: NodeDatabase, DBName: "Sa]les", conn: sc}}
			oldSession := qp.session
			qp.editor.SetText("SELECT * FROM #kept")
			qp.setResult(&query.Result{Database: "master", Messages: []query.Message{{Text: "previous results"}}}, false)
			oldResult, oldMessages := qp.result, qp.messages.Text()
			qp.resultsNotice = "previous notice"
			qp.resultsShown = false
			item := a.contextMenuItemsForNode(node)[0]
			if item.Label != "Use Database" || !item.Enabled() {
				t.Fatalf("first menu item = %+v, want enabled Use Database", item)
			}
			item.Action()
			if !qp.executing || item.Enabled() || qp.resultsShown {
				t.Fatal("switch did not hold the run latch or exposed the results pane")
			}
			drainUntil(t, a, func() bool { return !qp.executing }, "database change")
			if len(inst.Reads("USE [Sa]]les]")) != 1 || qp.database != "Sa]les" {
				t.Fatalf("database=%q, queries=%v", qp.database, inst.Queries())
			}
			if qp.session != oldSession || qp.session.SPID() != 61 || qp.tranCount != 2 {
				t.Fatal("changing database replaced the session or its transaction state")
			}
			if qp.result != oldResult || qp.messages.Text() != oldMessages || qp.editor.Text() != "SELECT * FROM #kept" || qp.resultsNotice != "previous notice" {
				t.Fatal("changing database changed the query text or previous results")
			}
			if item.Enabled() || item.Checked != nil {
				t.Fatal("the current database was not disabled, or Use Database is a toggle")
			}
		})
	}
}

func clickApp(a *App, x, y int) {
	a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
}

func TestQueryDatabasePickerUsesTheSharedListAndChangesTheActiveSession(t *testing.T) {
	a, screen := newStatusTestApp(t, 100, 30)
	a.wake.SetScreen(nil) // the test screen has no event queue; drainUntil drains
	qp, inst := hostedSessionPanel(t, a, 0)
	a.jumpToPanel(a.panels.Count() - 1)
	a.focusPanels()
	a.layoutAll()
	inst.Rescript([]fakeResponse{
		{match: "FROM sys.databases", cols: 11, rows: append(agentDatabaseListResponse().rows, []driver.Value{
			"offlinedb", int64(7), "OFFLINE", "FULL", int64(160), "SQL_Latin1_General_CP1_CI_AS",
			"SQL_Latin1_General_CP1_CI_AS", false, agentEpoch, int64(0), false})},
		{match: "USE [appdb]"},
		{match: "@@TRANCOUNT", cols: 3, rows: [][]driver.Value{{int64(61), "appdb", int64(0)}}},
	})
	session := qp.session
	qp.setResult(&query.Result{Database: "master"}, false)
	a.draw()
	action := qp.connectionHeader.ActionRect()
	if action.IsZero() || !strings.Contains(screen.Row(action.Y), "fake | sa (61) | master ▾") {
		t.Fatalf("header row %q has no database action", screen.Row(action.Y))
	}
	clickApp(a, action.X, action.Y)
	items := a.contextMenu.Items()
	if !a.contextMenu.OverlayActive() || len(items) != 2 || items[0].Label != controls.ChoiceMark+"master" ||
		items[1].Label != "Loading..." || items[1].Enabled() {
		t.Fatalf("picker before the list is read = %+v, want the current database and a disabled Loading...", items)
	}
	dir := a.completion.directories[sysCompletionInventoryKey(qp.conn.Opts)]
	drainUntil(t, a, func() bool { return !dir.loading }, "the shared database list")
	if items := a.contextMenu.Items(); len(items) != 2 || items[1].Label != "Loading..." {
		t.Fatalf("open picker = %+v, want it kept as shown until reopened", items)
	}

	a.contextMenu.Hide()
	clickApp(a, action.X, action.Y)
	a.draw()
	x, y, found := screen.Find("appdb")
	items = a.contextMenu.Items()
	if !found || y <= action.Y || len(items) != 3 || items[0].Label != controls.ChoiceMark+"master" ||
		items[1].Label != "appdb" || items[2].Label != "salesdb" || !items[1].Enabled() {
		t.Fatalf("database choices = %+v, want online master/appdb/salesdb, no offline offlinedb", items)
	}
	oldResult := qp.result
	clickApp(a, x, y)
	drainUntil(t, a, func() bool { return !qp.executing }, "database picker selection")
	if qp.session != session || qp.database != "appdb" || qp.result != oldResult {
		t.Fatal("picker selection did not preserve the session/results or change the database")
	}
	if len(inst.Reads("USE [appdb]")) != 1 {
		t.Fatalf("USE statements = %v, want one on the query session", inst.Queries())
	}

	// Another query on the same server+login opens with the list at once.
	other, _ := hostedSessionPanel(t, a, 0)
	a.jumpToPanel(a.panels.Count() - 1)
	other.openDatabasePicker()
	if items := a.contextMenu.Items(); len(items) != 3 || items[0].Label != controls.ChoiceMark+"master" || items[1].Label != "appdb" {
		t.Fatalf("second query's choices = %+v, want the shared master/appdb/salesdb", items)
	}
	if len(inst.Reads("SELECT name, database_id, state_desc")) != 1 {
		t.Fatalf("the picker repeated the catalog read: %v", inst.Queries())
	}
}

func TestQueryDatabasePickerRetriesAFailedList(t *testing.T) {
	a := newTestApp()
	qp, inst := hostedSessionPanel(t, a, 0)
	inst.Rescript([]fakeResponse{{match: "SELECT name, database_id, state_desc", err: errors.New("catalog unavailable")}})
	qp.openDatabasePicker()
	dir := a.completion.directories[sysCompletionInventoryKey(qp.conn.Opts)]
	drainUntil(t, a, func() bool { return !dir.loading }, "the failed database list")

	inst.Rescript([]fakeResponse{agentDatabaseListResponse()})
	qp.openDatabasePicker()
	if items := a.contextMenu.Items(); items[len(items)-1].Label != "Loading..." {
		t.Fatalf("choices after a failed list = %+v, want it read again", items)
	}
	drainUntil(t, a, func() bool { return !dir.loading }, "the retried database list")
	qp.openDatabasePicker()
	if items := a.contextMenu.Items(); len(items) != 3 || items[1].Label != "appdb" {
		t.Fatalf("retried database choices = %+v, want master/appdb/salesdb", items)
	}
}
func TestUseDatabaseFailureKeepsContextAndResults(t *testing.T) {
	a := newTestApp()
	installDialog(a, dialogs.NewAlertDialog())
	qp, inst := hostedSessionPanel(t, a, 1,
		fakeResponse{match: "USE [denied]", err: errors.New("database access denied")})
	qp.setResult(&query.Result{Database: "master"}, false)
	oldResult := qp.result
	sc := &db.ServerConn{Opts: qp.conn.Opts}
	node := &explorerNode{data: nodeData{Type: NodeDatabase, DBName: "denied", conn: sc}}
	a.contextMenuItemsForNode(node)[0].Action()
	drainUntil(t, a, func() bool { return !qp.executing }, "failed database change")
	if len(inst.Reads("USE [denied]")) != 1 || qp.database != "master" || qp.result != oldResult || qp.tranCount != 1 {
		t.Fatal("failed change lost the old context, results or transaction state")
	}
	if !a.alertDialog().Visible() {
		t.Fatal("database access error was not reported")
	}
}

func TestUseDatabaseCancellationKeepsContextAndResults(t *testing.T) {
	a := newTestApp()
	installDialog(a, dialogs.NewAlertDialog())
	block := make(chan struct{})
	qp, inst := hostedSessionPanel(t, a, 1,
		fakeResponse{match: "USE [Sales]", block: block})
	t.Cleanup(func() { close(block) })
	qp.setResult(&query.Result{Database: "master"}, false)
	oldResult := qp.result
	sc := &db.ServerConn{Opts: qp.conn.Opts}
	node := &explorerNode{data: nodeData{Type: NodeDatabase, DBName: "Sales", conn: sc}}
	item := a.contextMenuItemsForNode(node)[0]
	item.Action()
	drainUntil(t, a, func() bool { return len(inst.Reads("USE [Sales]")) != 0 }, "USE to start")
	qp.CancelExecution()
	drainUntil(t, a, func() bool { return !qp.executing }, "cancelled database change")
	if qp.database != "master" || qp.result != oldResult || qp.tranCount != 1 || !qp.connected() {
		t.Fatal("cancellation lost the query's context, results or session")
	}
	if a.alertDialog().Visible() {
		t.Fatal("a user cancellation was reported as a database-access error")
	}
}

func TestUseDatabaseWithoutPostRunState(t *testing.T) {
	a := newTestApp()
	qp, inst := hostedSessionPanel(t, a, 1)
	inst.Rescript([]fakeResponse{
		{match: "USE [Sales]"},
		{match: "@@TRANCOUNT", err: errors.New("state read unavailable")},
	})
	qp.setResult(&query.Result{Database: "master"}, false)
	oldResult, oldSession := qp.result, qp.session
	qp.changeDatabase("Sales")
	drainUntil(t, a, func() bool { return !qp.executing }, "database change without state read")
	if qp.database != "Sales" || qp.result != oldResult || qp.session != oldSession || qp.tranCount != 1 {
		t.Fatal("successful USE without a state read lost the new context or previous session state")
	}
}

func TestUseDatabaseCancellationUsesReportedContext(t *testing.T) {
	a := newTestApp()
	installDialog(a, dialogs.NewAlertDialog())
	qp, inst := hostedSessionPanel(t, a, 1)
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	inst.Rescript([]fakeResponse{
		{match: "USE [Sales]", block: block},
		{match: "@@TRANCOUNT", cols: 3, rows: [][]driver.Value{{int64(61), "Sales", int64(1)}}},
	})
	qp.setResult(&query.Result{Database: "master"}, false)
	oldResult := qp.result
	qp.changeDatabase("Sales")
	drainUntil(t, a, func() bool { return len(inst.Reads("USE [Sales]")) != 0 }, "USE to start")
	qp.CancelExecution()
	drainUntil(t, a, func() bool { return !qp.executing }, "cancelled USE state refresh")
	if qp.database != "Sales" || qp.result != oldResult || qp.tranCount != 1 || !qp.connected() {
		t.Fatal("cancellation ignored the authoritative database or lost previous results/session state")
	}
	if a.alertDialog().Visible() {
		t.Fatal("cancellation with a changed database was reported as an access error")
	}
}

func TestUseDatabaseMenuGuards(t *testing.T) {
	for _, reason := range []string{"running", "connecting", "disconnected", "different server", "different login", "offline", "current", "Azure SQL", "Fabric SQL", "Synapse dedicated"} {
		t.Run(reason, func(t *testing.T) {
			a := newTestApp()
			qp, inst := hostedSessionPanel(t, a, 0)
			sc := &db.ServerConn{Opts: qp.conn.Opts, Server: qp.conn.Server}
			node := &explorerNode{data: nodeData{Type: NodeDatabase, DBName: "Sales", conn: sc}}
			item := a.contextMenuItemsForNode(node)[0]
			if !item.Enabled() {
				t.Fatal("the initial database switch was not enabled")
			}
			switch reason {
			case "running":
				qp.executing = true
			case "connecting":
				qp.connectingTo = "fake"
			case "disconnected":
				a.panels.AddPanel(NewQueryPanel(a, "Disconnected"))
				a.panels.SetActiveIndex(1)
			case "different server":
				sc.Opts.Server = "other"
			case "different login":
				sc.Opts.User = "other"
			case "offline":
				node.data.IsOffline = true
			case "current":
				node.data.DBName = "master"
			case "Azure SQL":
				qp.conn.Server.Info().EngineEdition = gosmo.EngineAzureSQLDatabase
			case "Fabric SQL":
				qp.conn.Server.Info().EngineEdition = gosmo.EngineFabricSQLDatabase
			case "Synapse dedicated":
				qp.conn.Server.Info().EngineEdition = gosmo.EngineAzureSynapse
			}
			active := a.activeQueryPanel()
			conn, session, database := active.conn, active.session, active.database
			connecting, executing := active.connectingTo, active.executing
			if item.Label != "Use Database" || item.Enabled() {
				t.Fatal("ineligible database switch was enabled")
			}
			if reason == "Synapse dedicated" && !item.NoteWhen() {
				t.Fatal("the connection-required explanation was hidden")
			}
			if reason == "Synapse dedicated" {
				qp.openDatabasePicker()
				if _, action := qp.connInfoParts(); action != "" || a.contextMenu.OverlayActive() {
					t.Fatal("an engine that cannot USE offered the header database picker")
				}
			}
			if reason == "Azure SQL" || reason == "Fabric SQL" {
				if item.NoteWhen() {
					t.Fatal("the connection-required explanation widens the database-scoped menu")
				}
				s := tuikittest.NewScreen(100, 4)
				menu := controls.ContextMenu{}
				menu.Show(0, 0, []controls.MenuItem{item})
				menu.DrawOverlay(s)
				if x, _, found := s.Find("Use Database"); !found || x != 2 {
					t.Fatalf("Use Database label is missing or indented:\n%s", s.Snapshot())
				}
				top := strings.Split(s.Snapshot(), "\n")[0]
				if len([]rune(strings.TrimRight(top, " "))) > 32 {
					t.Fatalf("Use Database menu is too wide:\n%s", s.Snapshot())
				}
			}
			item.Action()
			if a.activeQueryPanel() != active || active.conn != conn || active.session != session ||
				active.database != database || active.connectingTo != connecting || active.executing != executing {
				t.Fatal("blocked database action changed or reconnected the active query")
			}
			if len(inst.Reads("USE [")) != 0 {
				t.Fatal("ineligible menu action sent USE")
			}
		})
	}
}

// hostedSessionPanel adds a query panel connected the way connectForQueryPanel
// connects one — a pool plus a query.Session opened on it — over the scripted
// driver, with the session reporting tranCount open transactions until a
// COMMIT or ROLLBACK ends them (gFake.tranCount). extra is the script, answered
// first, for a COMMIT that should fail.
func hostedSessionPanel(t *testing.T, a *App, tranCount int64, extra ...fakeResponse) (*QueryPanel, *gFake) {
	t.Helper()
	return hostedSessionPanelOn(t, a, false, tranCount, extra...)
}

// hostedSessionPanelOn is hostedSessionPanel on a Fabric Warehouse when fabric
// is set (newGConnFabric).
func hostedSessionPanelOn(t *testing.T, a *App, fabric bool, tranCount int64, extra ...fakeResponse) (*QueryPanel, *gFake) {
	t.Helper()
	sc, inst := newGConnFabric(t, fabric, extra...)
	inst.tranCount.Store(tranCount)
	// After the scripted answers, so a scripted COMMIT failure or state answer
	// wins. The ending statement first: it mentions @@TRANCOUNT too.
	inst.OnFunc(func(q gosmotest.Query) bool { return q.Exec && strings.Contains(q.Text, " TRANSACTION") },
		func(gosmotest.Query) gosmotest.Result { inst.tranCount.Store(0); return gosmotest.Result{} })
	inst.OnFunc(func(q gosmotest.Query) bool { return strings.Contains(q.Text, "@@TRANCOUNT") },
		func(q gosmotest.Query) gosmotest.Result {
			return gResponder(fakeResponse{cols: 3, rows: [][]driver.Value{{int64(61), "master", inst.tranCount.Load()}}})(q)
		})
	sc.Opts = config.Connection{Server: "fake", User: "sa"}
	sess, st, err := query.Open(context.Background(), sc.Server.DB(), "")
	if err != nil {
		t.Fatalf("query.Open: %v", err)
	}
	qp := NewQueryPanel(a, "Query 1")
	qp.conn, qp.session, qp.tranCount, qp.database = sc, sess, st.TranCount, st.Database
	a.panels.AddPanel(qp)
	return qp, inst
}

func sentStatement(inst *gFake, text string) bool {
	return slices.ContainsFunc(inst.Statements(), func(s string) bool { return strings.Contains(s, text) })
}

// BUG-1 step 5: closing a window whose session holds a transaction asks, as
// SSMS does, and Yes commits before the session ends — ending it silently
// would roll the work back.
func TestCloseWithOpenTransactionCommitsOnYes(t *testing.T) {
	a := newTestApp()
	qp, inst := hostedSessionPanel(t, a, 1)

	a.requestClosePanel(0)
	if !a.confirmDialog().Visible() {
		t.Fatal("closed a panel holding an open transaction without asking")
	}
	answer(a, 0)
	drainUntil(t, a, func() bool { return !a.panelHosted(qp) }, "the panel to close after the commit")
	if !sentStatement(inst, "COMMIT TRANSACTION") {
		t.Errorf("statements = %q, want a COMMIT before the close", inst.Statements())
	}
}

func TestCloseWithOpenTransactionRollsBackOnNo(t *testing.T) {
	a := newTestApp()
	qp, inst := hostedSessionPanel(t, a, 2)

	a.requestClosePanel(0)
	answer(a, 1)
	drainUntil(t, a, func() bool { return !a.panelHosted(qp) }, "the panel to close after the rollback")
	if !sentStatement(inst, "ROLLBACK TRANSACTION") || sentStatement(inst, "COMMIT") {
		t.Errorf("statements = %q, want a ROLLBACK and no COMMIT", inst.Statements())
	}
}

func TestCloseWithOpenTransactionCancelKeepsEverything(t *testing.T) {
	a := newTestApp()
	qp, inst := hostedSessionPanel(t, a, 1)

	a.requestClosePanel(0)
	answer(a, 2)
	if !a.panelHosted(qp) || !qp.connected() || qp.tranCount != 1 {
		t.Fatal("Cancel closed the panel or ended its session")
	}
	if sentStatement(inst, "TRANSACTION") {
		t.Errorf("statements = %q, want nothing sent on Cancel", inst.Statements())
	}
}

// A commit the server refuses must not be followed by the close: that ends
// the session and rolls back exactly the work the user asked to keep.
func TestFailedCommitKeepsThePanelOpen(t *testing.T) {
	a := newTestApp()
	installDialog(a, dialogs.NewAlertDialog())
	qp, _ := hostedSessionPanel(t, a, 1,
		fakeResponse{match: "COMMIT TRANSACTION", err: errors.New("commit refused")})

	a.requestClosePanel(0)
	answer(a, 0)
	drainUntil(t, a, func() bool { return !qp.executing }, "the commit to come back")
	if !a.panelHosted(qp) || !qp.connected() {
		t.Fatal("the panel was closed after its commit failed")
	}
	if qp.tranCount != 1 {
		t.Errorf("tranCount = %d after a failed commit, want it still 1", qp.tranCount)
	}
	if !a.alertDialog().Visible() {
		t.Error("a failed commit was not reported")
	}
}

// A COMMIT under SET NOEXEC ON is compiled, not run, and returns no error; the
// state read after it answers no row. That is a failed commit, not "Committed":
// the close would end the session and roll the work back.
func TestCommitUnderNoexecKeepsThePanelOpen(t *testing.T) {
	a := newTestApp()
	installDialog(a, dialogs.NewAlertDialog())
	qp, inst := hostedSessionPanel(t, a, 1)
	inst.Rescript([]fakeResponse{stateEmpty}) // after Open, whose read must answer

	a.requestClosePanel(0)
	answer(a, 0)
	drainUntil(t, a, func() bool { return !qp.executing }, "the commit to come back")
	if !sentStatement(inst, "COMMIT TRANSACTION") {
		t.Fatalf("statements = %q, want the COMMIT sent", inst.Statements())
	}
	if !a.panelHosted(qp) || !qp.connected() || qp.tranCount != 1 {
		t.Fatalf("hosted = %v, connected = %v, tranCount = %d; want the panel kept open with its transaction",
			a.panelHosted(qp), qp.connected(), qp.tranCount)
	}
	if !a.alertDialog().Visible() || !strings.Contains(a.alertDialog().Message(), "NOEXEC") {
		t.Errorf("alert = %q, want the unrun commit reported", a.alertDialog().Message())
	}
	if strings.HasPrefix(a.statusText, "Committed") {
		t.Errorf("status = %q, want no claim of a commit", a.statusText)
	}
}

// No open transaction, nothing unsaved: Ctrl+W closes at once, as before.
func TestCloseWithoutOpenTransactionDoesNotAsk(t *testing.T) {
	a := newTestApp()
	qp, _ := hostedSessionPanel(t, a, 0)
	qp.markSaved()

	a.requestClosePanel(0)
	if a.confirmDialog().Visible() || a.panelHosted(qp) {
		t.Fatal("asked about, or failed to close, a panel with nothing to lose")
	}
}

// Quit goes through the same prompt for every panel holding a transaction,
// and only quits once the commit is done.
func TestQuitAsksAboutOpenTransactions(t *testing.T) {
	a := newTestApp()
	qp, inst := hostedSessionPanel(t, a, 1)
	qp.markSaved()

	if a.requestQuit() {
		t.Fatal("quit without asking about an open transaction")
	}
	answer(a, 0)
	drainUntil(t, a, func() bool { return a.wake.Closed() }, "the quit to go ahead after the commit")
	if !sentStatement(inst, "COMMIT TRANSACTION") {
		t.Errorf("statements = %q, want the transaction committed before quitting", inst.Statements())
	}
}

// A run that lost its session leaves the panel disconnected, pointing at
// Reconnect, and says what went with it — never a silent redial.
func TestLostSessionDisconnectsThePanel(t *testing.T) {
	a := newTestApp()
	qp, _ := hostedSessionPanel(t, a, 1)

	res := &query.Result{SessionLost: true}
	if !qp.noteSessionState(res) {
		t.Fatal("noteSessionState did not report the loss")
	}
	if qp.connected() || qp.session != nil || qp.tranCount != 0 {
		t.Errorf("connected = %v, session = %v, tranCount = %d; want a disconnected panel",
			qp.connected(), qp.session, qp.tranCount)
	}
	if !strings.Contains(qp.notConnectedMessage(), "Reconnect") {
		t.Errorf("notConnectedMessage = %q, want it to point at Reconnect", qp.notConnectedMessage())
	}
	if n := len(res.Messages); n == 0 || !strings.Contains(res.Messages[n-1].Text, "temp tables") {
		t.Errorf("messages = %+v, want the lost session state explained", res.Messages)
	}
}

// With Options' auto-reconnect on, a lost run's panel dials a new session in the
// database it was in, and Messages says the session is new and its temp tables
// gone.
func TestLostSessionReconnectsWhenAsked(t *testing.T) {
	a := newTestApp()
	a.cfg.AutoReconnect = true
	qp, _ := hostedSessionPanel(t, a, 0)
	defer qp.Close()
	qp.database = "HealthClinic"
	use := fakeResponse{match: "USE [", cols: 1, rows: [][]driver.Value{{"HealthClinic"}}}
	state := fakeResponse{match: "@@TRANCOUNT", cols: 3, rows: [][]driver.Value{{int64(62), "HealthClinic", int64(0)}}}
	next, inst := newGConn(t, use, state)
	var asked string
	dial := func(_ context.Context, opts config.Connection, _ db.Role) (*db.ServerConn, error) {
		asked = opts.Database
		inst.Rescript([]fakeResponse{use, state, {match: ""}}) // IntelliSense's catalog reads
		next.Opts = opts
		return next, nil
	}
	res := &query.Result{SessionLost: true}
	qp.result = res
	qp.noteSessionState(res)
	if !strings.Contains(res.Messages[len(res.Messages)-1].Text, "reconnecting") {
		t.Errorf("lost message = %q, want it to say a new session is coming", res.Messages[len(res.Messages)-1].Text)
	}
	qp.reconnectLost(res, dial)
	drainUntil(t, a, func() bool { return !qp.connecting() }, "the reconnect dial")
	if last := res.Messages[len(res.Messages)-1]; asked != "HealthClinic" || !qp.connected() || qp.session.SPID() != 62 ||
		!strings.Contains(last.Text, "Reconnected") || !strings.Contains(last.Text, "temp tables") {
		t.Errorf("dialed %q, connected=%v, last message %+v; want HealthClinic, SPID 62 and the lost state named",
			asked, qp.connected(), last)
	}
}

// A run that comes back lost dials again only when Options asks: through the real
// launch, to a port that refuses at once, so the attempt shows as a failed one, in
// the run's Messages, or in an alert for a run whose result is not shown (a USE).
func TestLostRunReconnectsOnlyWhenAsked(t *testing.T) {
	for _, c := range []struct {
		auto, shown bool
	}{{false, true}, {true, true}, {true, false}} {
		a := newTestApp()
		a.cfg.AutoReconnect = c.auto
		installDialog(a, dialogs.NewAlertDialog())
		qp, _ := hostedSessionPanel(t, a, 0)
		qp.conn.Opts.Server = "127.0.0.1,1"
		finished := false
		qp.launch("a lost run", "Executing...", nil,
			func(context.Context, *query.Session) *query.Result { return &query.Result{SessionLost: true} },
			func(res *query.Result, _ bool) {
				if finished = true; c.shown {
					qp.setResult(res, false)
				}
			})
		drainUntil(t, a, func() bool { return finished && !qp.connecting() }, "the lost run")
		switch {
		case !c.auto:
			if n := len(qp.result.Messages); n != 1 || !strings.Contains(qp.result.Messages[0].Text, "use Query > Reconnect") {
				t.Errorf("without auto-reconnect: messages %+v, want only the pointer at Reconnect", qp.result.Messages)
			}
		case c.shown:
			drainUntil(t, a, func() bool { return strings.Contains(qp.messages.Text(), "use Query > Reconnect to try again") },
				"the Messages pane to show the reconnect attempt failing")
		default:
			drainUntil(t, a, func() bool { return strings.Contains(a.alertDialog().Message(), "Could not connect") },
				"an alert for the reconnect attempt failing")
		}
		qp.Close()
	}
}

// The connection row carries the SPID, while transaction warnings go to the
// header's badge rather than adding another connection-row field.
func TestConnInfoShowsSPIDAndOpenTransactions(t *testing.T) {
	a := newTestApp()
	qp, _ := hostedSessionPanel(t, a, 0)
	qp.updateConnectionHeader()
	if qp.connectionHeader.Left != "fake | sa (61) |" || qp.connectionHeader.ActionLabel != "master ▾" || qp.connectionHeader.Badge != "" {
		t.Errorf("header = %+v, want the connection identity and database action", qp.connectionHeader)
	}
	qp.noteSessionState(&query.Result{State: &query.SessionState{Database: "master", TranCount: 2}})
	qp.updateConnectionHeader()
	if qp.connectionHeader.Left != "fake | sa (61) |" || qp.connectionHeader.ActionLabel != "master ▾" {
		t.Errorf("transaction warning changed the connection header: %+v", qp.connectionHeader)
	}
	if got := qp.connectionHeader.Badge; got != "TRAN 2" {
		t.Errorf("HeaderBar badge = %q, want the open transactions called out", got)
	}
	qp.connectingTo = "other" // a replacement dial: the old session's count no longer applies
	qp.updateConnectionHeader()
	if got := qp.connectionHeader.Badge; got != "" {
		t.Errorf("HeaderBar badge while connecting = %q, want none", got)
	}
}

// A connect that fails or is cancelled keeps the panel's previous
// connection, so it must keep that connection's database too — Reconnect,
// IntelliSense and the next Connect prompt all pair the two.
func TestFailedQueryPanelDialKeepsTheDatabase(t *testing.T) {
	for _, wanted := range []bool{true, false} {
		a := newTestApp()
		installDialog(a, dialogs.NewAlertDialog())
		qp, _ := hostedSessionPanel(t, a, 0)
		qp.closeConnection()

		ctx, cancel := context.WithCancel(context.Background())
		cancel() // the dial fails at once, without touching the network
		answered := false
		a.dialQueryPanel(ctx, qp, config.Connection{Server: "elsewhere", Database: "OtherDB"}, "",
			nil, func(error) bool { answered = true; return wanted }, nil)
		qp.updateConnectionHeader()
		if h, want := qp.connectionHeader, "Connecting to elsewhere | OtherDB..."; h.Left != want || h.ActionLabel != "" || h.Badge != "" {
			t.Errorf("header while dialling = %+v, want only %q", h, want)
		}
		drainUntil(t, a, func() bool { return answered && qp.connectingTo == "" }, "the dial to come back")
		if qp.database != "master" {
			t.Errorf("wanted = %v: database = %q after a failed dial, want the previous %q", wanted, qp.database, "master")
		}
		qp.updateConnectionHeader()
		if h := qp.connectionHeader; !strings.HasPrefix(h.Left, "fake |") || !strings.HasSuffix(h.Left, "| master (disconnected)") ||
			h.ActionLabel != "" || h.Badge != "" {
			t.Errorf("wanted = %v: header = %+v, want the previous server and database", wanted, h)
		}
	}
}

// A COMMIT that failed because the connection dropped cannot be retried —
// the session is gone — so the panel goes disconnected, instead of "the
// transaction is still there". The answer was lost, not the COMMIT, so the
// alert sends the user to the data rather than calling it rolled back.
func TestCommitFailedOnALostSessionDisconnectsThePanel(t *testing.T) {
	a := newTestApp()
	installDialog(a, dialogs.NewAlertDialog())
	qp, _ := hostedSessionPanel(t, a, 1,
		fakeResponse{match: "COMMIT TRANSACTION", err: errors.New("connection reset"), dropsConn: true})

	a.requestClosePanel(0)
	answer(a, 0)
	drainUntil(t, a, func() bool { return !qp.executing }, "the commit to come back")
	if !a.panelHosted(qp) {
		t.Fatal("the panel was closed after its commit failed")
	}
	if qp.connected() || qp.session != nil || qp.tranCount != 0 {
		t.Errorf("connected = %v, session = %v, tranCount = %d; want a disconnected panel",
			qp.connected(), qp.session, qp.tranCount)
	}
	if !a.alertDialog().Visible() {
		t.Fatal("a failed commit was not reported")
	}
	msg := a.alertDialog().Message()
	if !strings.Contains(msg, "may have been committed or rolled back: check the data") ||
		strings.Contains(msg, "server rolled") || strings.Contains(msg, "still there") {
		t.Errorf("alert = %q, want it to say the outcome is unknown", msg)
	}
}

// Stop while a close prompt's COMMIT or ROLLBACK runs says it cannot be
// stopped, not that nothing is executing, and cancels nothing.
func TestCancelDuringEndTransactionsSaysItCannotStop(t *testing.T) {
	for _, c := range []struct {
		commit bool
		want   string
	}{
		{true, "Committing open transactions — this cannot be stopped"},
		{false, "Rolling back open transactions — this cannot be stopped"},
	} {
		a := newTestApp()
		qp, _ := hostedSessionPanel(t, a, 1)
		done := false
		qp.endTransactions(c.commit, func() { done = true })
		if qp.cancellable() {
			t.Errorf("commit=%v: cancellable() = true while ending transactions; Cancel and Stop must be disabled", c.commit)
		}
		qp.CancelExecution()
		if a.statusText != c.want {
			t.Errorf("commit=%v: status = %q, want %q", c.commit, a.statusText, c.want)
		}
		drainUntil(t, a, func() bool { return done }, "the transactions to end")
		qp.CancelExecution()
		if a.statusText != "No query is currently executing" {
			t.Errorf("commit=%v: after the end, status = %q, want no query executing", c.commit, a.statusText)
		}
	}
}

// A panic on endTransactions' goroutine clears ending with the latch, so the next
// run's Cancel cancels it rather than saying a COMMIT cannot be stopped.
func TestExecPanickedClearsEnding(t *testing.T) {
	a := newTestApp()
	qp, _ := hostedSessionPanel(t, a, 1)
	qp.executing, qp.ending = true, "Committing"
	qp.execPanicked()

	cancelled := false
	qp.executing, qp.cancel = true, func() { cancelled = true }
	if !qp.cancellable() {
		t.Error("cancellable() = false for a run after the panic, want true")
	}
	qp.CancelExecution()
	if !cancelled || a.statusText != "Cancelling query..." {
		t.Errorf("cancelled = %v, status = %q; want the run cancelled", cancelled, a.statusText)
	}
}

// A run whose post-run state read fails (a deadline, or an empty answer as
// SET NOEXEC ON gives) leaves the transaction count unknown, not at the zero
// from before the run, which may have opened a transaction.
func runWithUnreadableState(t *testing.T, a *App, inst *gFake, qp *QueryPanel, state fakeResponse) {
	t.Helper()
	inst.Rescript([]fakeResponse{{match: "BEGIN TRAN"}, state})
	qp.editor.SetText("BEGIN TRAN")
	qp.markSaved() // nothing unsaved to ask about: only the transaction prompt is under test
	qp.Execute()
	drainUntil(t, a, func() bool { return !qp.executing }, "the run to come back")
	if !qp.connected() || qp.tranCount != 0 || !qp.tranUnknown {
		t.Fatalf("connected = %v, tranCount = %d, tranUnknown = %v; want a connected panel whose state is unknown",
			qp.connected(), qp.tranCount, qp.tranUnknown)
	}
}

var (
	stateDeadline = fakeResponse{match: "SELECT @@SPID", err: context.DeadlineExceeded}
	stateEmpty    = fakeResponse{match: "SELECT @@SPID", cols: 3}
)

func stateAnswer(tranCount int64) fakeResponse {
	return fakeResponse{match: "SELECT @@SPID", cols: 3, rows: [][]driver.Value{{int64(61), "master", tranCount}}}
}

// The close re-reads the state, sending only the state query, and an answer of
// one open transaction earns the ordinary prompt, whose Yes commits.
func TestCloseAfterUnreadableStateRechecksAndPrompts(t *testing.T) {
	for name, failed := range map[string]fakeResponse{"deadline": stateDeadline, "empty": stateEmpty} {
		t.Run(name, func(t *testing.T) {
			a := newTestApp()
			qp, inst := hostedSessionPanel(t, a, 0)
			qp.markSaved()
			runWithUnreadableState(t, a, inst, qp, failed)
			qp.updateConnectionHeader()
			if got := qp.connectionHeader.Badge; got != "TRAN ?" {
				t.Errorf("HeaderBar = %+v, want the unknown state called out", qp.connectionHeader)
			}
			inst.Rescript(nil)
			inst.tranCount.Store(1) // the run opened one, and the COMMIT ends it

			a.requestClosePanel(0)
			drainUntil(t, a, func() bool { return !qp.executing }, "the state re-read")
			if !a.confirmDialog().Visible() {
				t.Fatal("closed a panel whose session holds a transaction without asking")
			}
			if strings.Contains(a.confirmDialog().Message(), "could not be read") {
				t.Errorf("prompt = %q, want the ordinary wording once the count is known", a.confirmDialog().Message())
			}
			if qp.tranUnknown || qp.tranCount != 1 {
				t.Errorf("tranUnknown = %v, tranCount = %d after the re-read, want false, 1", qp.tranUnknown, qp.tranCount)
			}
			answer(a, 0)
			drainUntil(t, a, func() bool { return !a.panelHosted(qp) }, "the panel to close after the commit")
			if !sentStatement(inst, "COMMIT TRANSACTION") {
				t.Errorf("statements = %q, want a COMMIT before the close", inst.Statements())
			}
			if n := len(inst.Reads("BEGIN TRAN")); n != 1 {
				t.Errorf("the user's script ran %d times, want once", n)
			}
		})
	}
}

// A re-read that also fails asks conservatively; Cancel keeps the session.
func TestCloseAfterUnreadableStateAsksConservatively(t *testing.T) {
	a := newTestApp()
	qp, inst := hostedSessionPanel(t, a, 0)
	qp.markSaved()
	runWithUnreadableState(t, a, inst, qp, stateDeadline)

	a.requestClosePanel(0)
	drainUntil(t, a, func() bool { return !qp.executing }, "the state re-read")
	if !a.confirmDialog().Visible() || !strings.Contains(a.confirmDialog().Message(), "may have uncommitted transactions") {
		t.Fatalf("visible = %v, prompt = %q; want the conservative prompt", a.confirmDialog().Visible(), a.confirmDialog().Message())
	}
	answer(a, 2)
	if !a.panelHosted(qp) || !qp.connected() || !qp.tranUnknown {
		t.Fatal("Cancel closed the panel, ended its session, or forgot the state is unknown")
	}
	if n := len(inst.Reads("BEGIN TRAN")); n != 1 || sentStatement(inst, "TRANSACTION") {
		t.Errorf("script runs = %d, statements = %q; want the script once and nothing ended", n, inst.Statements())
	}
}

// A re-read finding no transaction closes without a prompt.
func TestCloseAfterUnreadableStateWithNoTransactionDoesNotAsk(t *testing.T) {
	a := newTestApp()
	qp, inst := hostedSessionPanel(t, a, 0)
	qp.markSaved()
	runWithUnreadableState(t, a, inst, qp, stateEmpty)
	inst.Rescript([]fakeResponse{stateAnswer(0)})

	a.requestClosePanel(0)
	drainUntil(t, a, func() bool { return !a.panelHosted(qp) }, "the panel to close")
	if a.confirmDialog().Visible() {
		t.Error("asked about a session the re-read found without a transaction")
	}
}

// Quit and Reconnect take the same route as close.
func TestQuitAndReconnectAfterUnreadableStateAsk(t *testing.T) {
	a := newTestApp()
	qp, inst := hostedSessionPanel(t, a, 0)
	qp.markSaved()
	runWithUnreadableState(t, a, inst, qp, stateDeadline)

	if a.requestQuit() {
		t.Fatal("quit without asking about a session whose state is unknown")
	}
	drainUntil(t, a, func() bool { return !qp.executing }, "the state re-read")
	if !a.confirmDialog().Visible() {
		t.Fatal("quit did not ask about a session whose state is unknown")
	}
	answer(a, 2)
	if a.wake.Closed() || !qp.connected() {
		t.Fatal("Cancel did not abandon the quit")
	}

	qp.Reconnect()
	drainUntil(t, a, func() bool { return !qp.executing }, "the state re-read")
	if !a.confirmDialog().Visible() {
		t.Fatal("reconnect did not ask about a session whose state is unknown")
	}
	answer(a, 2)
	if !qp.connected() || len(inst.Reads("BEGIN TRAN")) != 1 {
		t.Fatal("Cancel did not keep the session, or the script was re-run")
	}
}

// Control: a readable post-run state of zero is trusted, as before.
func TestCloseAfterReadableZeroStateDoesNotAsk(t *testing.T) {
	a := newTestApp()
	qp, inst := hostedSessionPanel(t, a, 0)
	qp.markSaved()
	inst.Rescript([]fakeResponse{{match: "SELECT 1"}, stateAnswer(0)})
	qp.editor.SetText("SELECT 1")
	qp.markSaved()
	qp.Execute()
	drainUntil(t, a, func() bool { return !qp.executing }, "the run to come back")
	if qp.tranUnknown {
		t.Fatal("a readable state was marked unknown")
	}
	a.requestClosePanel(0)
	if a.confirmDialog().Visible() || a.panelHosted(qp) {
		t.Fatal("asked about, or failed to close, a panel with nothing to lose")
	}
}

// A connection without a profile shows its server, often a long URL; the
// header keeps the name to 20 columns so the user and database picker still fit.
func TestConnectionHeaderShortensALongServerName(t *testing.T) {
	a := newTestApp()
	qp, _ := hostedSessionPanelOn(t, a, false, 2)
	qp.profile = ""
	qp.conn.Opts.Server = "myserver.database.windows.net,1433"
	if text, _ := qp.connInfoParts(); !strings.HasPrefix(text, "myserver.dat...,1433 | ") {
		t.Errorf("header = %q, want the host cut and the port kept", text)
	}
	qp.profile = "SqlServer"
	if text, _ := qp.connInfoParts(); !strings.HasPrefix(text, "SqlServer | ") {
		t.Errorf("header = %q, want a short profile whole", text)
	}
}

// Instances on one host differ only in the end of the server name, so the
// header and the tab drop-down cut the host and keep the instance or port. A
// profile name has no such end, even one spelled like an address.
func TestShortServerNamesKeepInstancesOnOneHostApart(t *testing.T) {
	for _, tc := range []struct{ server, header, list string }{
		{`win10cli\SQL2016`, `win10cli\SQL2016`, `win...\SQL2016`},
		{`win10cli\SQL2017`, `win10cli\SQL2017`, `win...\SQL2017`},
		{"sqlprod01.corp.example.com,1433", "sqlprod01.co...,1433", "sqlpro...,1433"},
		{"sqlprod01.corp.example.com,1434", "sqlprod01.co...,1434", "sqlpro...,1434"},
		{"sqlprod01.corp.example.com:1434", "sqlprod01.co...:1434", "sqlpro...:1434"},
		{"[2001:db8:85a3::8a2e:370]:1434", "[2001:db8:85...:1434", "[2001:...:1434"},
		{"2001:db8:85a3::8a2e:370:7334", "2001:db8:85a3::8a...", "2001:db8:85..."}, // no port
		{"sqlprod01.corp.example.com", "sqlprod01.corp.ex...", "sqlprod01.c..."},
		{`win10cli\SQL2016,50110`, `win...\SQL2016,50110`, `\SQL2016,50110`},
		// The instance alone passes the limit: its end is what differs.
		{`win10cli\PRODUCTION_SQL01`, `...\PRODUCTION_SQL01`, "...CTION_SQL01"},
		{`win10cli\PRODUCTION_SQL01,50110`, "...CTION_SQL01,50110", "...SQL01,50110"},
		{"数据库服务器数据库服务器,1433", "数据库服务器...,1433", "数据库...,1433"},
	} {
		qp := &QueryPanel{conn: &db.ServerConn{Opts: config.Connection{Server: tc.server}}}
		for _, c := range []struct {
			limit int
			want  string
		}{{headerProfileMax, tc.header}, {listProfileMax, tc.list}} {
			got := qp.shortServerName(c.limit)
			if got != c.want {
				t.Errorf("%s in %d columns = %q, want %q", tc.server, c.limit, got, c.want)
			}
			if w := core.DisplayWidth(got); w > c.limit {
				t.Errorf("%s: %q is %d columns, limit %d", tc.server, got, w, c.limit)
			}
		}
	}
	// The Connect dialog keeps the port apart from the server.
	for port, want := range map[int]string{1433: "win10cli.fri...", 50110: "win10c...:50110", 55253: "win10c...:55253"} {
		qp := &QueryPanel{conn: &db.ServerConn{Opts: config.Connection{Server: "win10cli.fritz.box", Port: port}}}
		if got := qp.shortServerName(15); got != want {
			t.Errorf("port %d = %q, want %q", port, got, want)
		}
	}
	qp := &QueryPanel{profile: `Production\Warehouse,1433`, conn: &db.ServerConn{}}
	if got, want := qp.shortServerName(listProfileMax), `Production\...`; got != want {
		t.Errorf("profile = %q, want %q", got, want)
	}
}

// An Entra sign-in's user field is empty or only a client id: the header names
// the login the server authenticated, not the method or the id.
func TestConnectionHeaderNamesTheEntraLogin(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConnWith(t, func(i *gosmotest.Info) { i.Login = "jovan@contoso.com" })
	qp := NewQueryPanel(a, "Query 1")
	qp.conn = sc
	for _, opts := range []config.Connection{
		{Server: "srv", AuthMethod: config.AuthEntraInteractive},
		{Server: "srv", AuthMethod: config.AuthEntraServicePrincipal, User: "0f2c6d1e-client-id"},
	} {
		sc.Opts = opts
		if text, _ := qp.connInfoParts(); !strings.HasPrefix(text, "srv | jovan@contoso.com |") {
			t.Errorf("%s header = %q, want the server's login", config.AuthMethodName(opts.AuthMethod), text)
		}
	}
	sc.Opts = config.Connection{Server: "srv", User: "sa"}
	if text, _ := qp.connInfoParts(); !strings.HasPrefix(text, "srv | sa |") {
		t.Errorf("SQL login header = %q, want its user", text)
	}
}

// "Q4" alone picks nothing out of the tab drop-down: its row names the session
// and the profile, shortened, and hovering it previews the query's first lines.
func TestTabDropDownNamesTheSessionAndPreviewsTheQuery(t *testing.T) {
	a, s := newStatusTestApp(t, 120, 30)
	qp, _ := hostedSessionPanelOn(t, a, false, 0)
	qp.SetTitle("Q1")
	qp.profile = "Production-Warehouse-East"
	qp.editor.SetText("SELECT name\nFROM sys.databases\nWHERE state = 0\n4\n5\n6\n7\n8\n9\n10\neleventh line")
	a.panels.SetActiveIndex(a.panels.FindIndex(func(p layout.Panel) bool { return p == qp }))
	a.focusPanels()
	a.draw()
	x, y, ok := s.Find("[v]")
	if !ok {
		t.Fatal("setup: the tab list arrow is not drawn")
	}
	a.handleEvent(tuikittest.Press(x+1, y))
	a.handleEvent(tuikittest.Release(x+1, y))
	a.draw()
	label := "Q1 (61) Production-..."
	rx, ry, ok := s.Find(label)
	if !ok {
		t.Fatalf("tab drop-down lacks %q", label)
	}
	a.handleEvent(tcell.NewEventMouse(rx+1, ry, tcell.ButtonNone, tcell.ModNone))
	a.draw()
	if !strings.Contains(s.Row(ry), "SELECT name") || !strings.Contains(s.Row(ry+1), "FROM sys.databases") ||
		strings.Count(s.Row(ry+10), "eleventh line") > 1 { // the editor's own line only
		t.Fatalf("hovered row does not preview the first ten query lines:\n%s\n%s", s.Row(ry), s.Row(ry+1))
	}
}

// Long names and wide text are cut, never spill: a long file title (kept whole
// ahead of the session and profile, which may be cut off), a long
// profile and a query of wide, tabbed lines keep the drop-down and its preview
// inside the workspace frame, at a roomy and at a cramped terminal size.
func TestTabDropDownLongNamesKeepTheLayout(t *testing.T) {
	for _, size := range []struct{ w, h int }{{120, 30}, {60, 16}, {40, 12}} {
		a, s := newStatusTestApp(t, size.w, size.h)
		qp, _ := hostedSessionPanelOn(t, a, false, 0)
		qp.filePath = filepath.Join(t.TempDir(), "quarterly revenue by region and product line.sql")
		qp.profile = strings.Repeat("very-long-profile-name-", 4)
		qp.editor.SetText(strings.Repeat("数据库\t", 40) + "\n" + strings.Repeat("x", 500) + "\n\n\n" + strings.Repeat("y\n", 30))
		a.panels.SetActiveIndex(a.panels.FindIndex(func(p layout.Panel) bool { return p == qp }))
		a.focusPanels()
		a.draw()
		x, y, ok := s.Find("[v]")
		if !ok {
			t.Fatalf("%dx%d: the tab list arrow is not drawn", size.w, size.h)
		}
		a.handleEvent(tuikittest.Press(x+1, y))
		a.handleEvent(tuikittest.Release(x+1, y))
		a.draw()
		name := "quarterly revenue by"
		if size.w >= 120 { // room for the list to widen to the whole name
			name = "quarterly revenue by region and product line.sql (61)"
		}
		if _, _, ok := s.Find(name); !ok {
			t.Fatalf("%dx%d: the drop-down lacks %q", size.w, size.h, name)
		}
		r := a.panels.Bounds()
		// Where the row clips the name, hovering it shows the whole name:
		// files differing only near the end stay distinguishable.
		a.handleEvent(tcell.NewEventMouse(r.Right()-6, y+2, tcell.ButtonNone, tcell.ModNone))
		a.draw()
		if _, _, ok := s.Find("line.sql (61)"); !ok {
			t.Fatalf("%dx%d: hovering the file's row does not show its whole name", size.w, size.h)
		}
		for row := y + 1; row < r.Bottom()-1; row++ {
			a.handleEvent(tcell.NewEventMouse(r.Right()-6, row, tcell.ButtonNone, tcell.ModNone))
			a.draw()
			if _, ty, ok := s.Find("[v]"); !ok || ty != y {
				t.Fatalf("%dx%d: hovering row %d covered the tab row", size.w, size.h, row)
			}
			for fy := y + 1; fy < r.Bottom()-1; fy++ {
				if s.RuneAt(r.Right()-1, fy) != '│' || s.RuneAt(r.X, fy) != '│' {
					t.Fatalf("%dx%d: hovering row %d broke the frame at row %d: %q", size.w, size.h, row, fy, s.Row(fy))
				}
			}
			if s.RuneAt(r.X, r.Bottom()-1) == ' ' || s.RuneAt(r.Right()-1, r.Bottom()-1) != '┘' {
				t.Fatalf("%dx%d: hovering row %d broke the frame's bottom: %q", size.w, size.h, row, s.Row(r.Bottom()-1))
			}
		}
	}
}
