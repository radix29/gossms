package tui

import (
	"context"
	"database/sql/driver"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	dbconn "github.com/radix29/gossms/internal/db"
)

// The Detail Browser's fetches run on the shared connection pool, and seq only
// discards a superseded fetch's *result*: the fetch itself ran on, so arrowing
// through N nodes left the one the user stopped on queued behind N fetches.
// These pin that moving on cancels the fetch it replaces, and that nothing a
// cancelled fetch still produces is cached.
//
// Each gated read ignores its context (fakeResponse.block), so the superseded
// fetch genuinely finishes afterwards with a good answer — the worst case for
// the cache, and the one a guard on the error alone would let through.

const loginsListMatch = "WHERE sp.type IN ('S','U','G','E','X','C','K')\n\tORDER BY sp.name"

// settleDetails drains the UI queue for a while, for a test waiting on a post
// that is supposed to change nothing — there is no condition to wait for.
func settleDetails(a *App) {
	for deadline := time.Now().Add(200 * time.Millisecond); time.Now().Before(deadline); {
		a.drainPending()
		time.Sleep(time.Millisecond)
	}
}

// readContexts is every context a read matching want ran under, in order.
func readContexts(inst *gFake, want string) []context.Context {
	var out []context.Context
	for _, q := range inst.Queries() {
		if !q.Exec && strings.Contains(q.Text, want) {
			out = append(out, q.Ctx)
		}
	}
	return out
}

func TestImmediateDatabaseFolderDetailsSupersedeDatabaseDetails(t *testing.T) {
	for _, queued := range []bool{false, true} {
		t.Run(fmt.Sprintf("database completion queued=%v", queued), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				databaseGate, folderGate := make(chan struct{}), make(chan struct{})
				releaseDatabase := sync.OnceFunc(func() { close(databaseGate) })
				releaseFolder := sync.OnceFunc(func() { close(folderGate) })
				defer releaseDatabase()
				defer releaseFolder()
				const usageQuery = "a.unused_mb"
				list := tablesListResp(tableRow(1, "dbo", "Orders"))
				list.block = folderGate
				responses := append(capabilityResponses(true, nil, nil, nil, nil),
					treeFamilyDatabaseRow(),
					fakeResponse{match: usageQuery, cols: 7, rows: [][]driver.Value{{
						100.0, 20.0, 30.0, 5.0, 40.0, 20.0, 10.0,
					}}, block: databaseGate},
					tablesPresenceResp(false, false, false, false), list,
					fakeResponse{match: "SUM(p.rows)", cols: 2, rows: [][]driver.Value{{int64(1), int64(123)}}},
					fakeResponse{match: "AS reserved_kb", cols: 7, rows: [][]driver.Value{{
						int64(1), int64(6144), int64(1024), int64(2048), int64(0), int64(3072), "PRIMARY",
					}}})
				sc, inst := newGConn(t, responses...)
				sc.DatabaseCapabilities(t.Context(), "appdb")
				a := newTestApp()
				addTestConnOf(a, sc)
				root := a.explorer.Selected()
				root.Expanded = true
				node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", conn: sc}}
				a.explorer.SetChildren(root, []*explorerNode{node})
				a.detailBrowser = a.newDetailBrowser()
				browser := a.detailBrowser
				a.explorer.view.SelectID(node.ID())
				synctest.Wait()
				oldContext, ok := inst.ReadContext(usageQuery)
				if !ok || browser.run.Idle() {
					t.Fatal("database Details did not reach its blocked disk usage read")
				}
				a.explorer.ExpandNode(node)
				synctest.Wait()
				a.drainPending()
				if !node.Loaded || len(node.Children) == 0 || !node.load.Idle() {
					t.Fatal("static folders did not finish independently of database Details")
				}
				tables := node.Children[0]
				if queued {
					releaseDatabase()
					synctest.Wait()
					if a.wake.Pending() == 0 {
						t.Fatal("old database completion was not queued before selection changed")
					}
				}

				a.explorer.view.SelectID(tables.ID())
				synctest.Wait()
				if oldContext.Err() == nil || browser.run.pending[node] != 0 {
					t.Fatal("selecting the immediate folder did not cancel and evict database Details")
				}
				if len(inst.Reads(list.match)) != 1 {
					t.Fatal("new folder Details did not start while the database result was pending")
				}
				releaseDatabase()
				synctest.Wait()
				if a.wake.Pending() == 0 {
					t.Fatal("obsolete database completion was not actually queued")
				}
				a.drainPending()
				if browser.currentNode != tables || browser.run.Idle() || browser.cache[node] != nil ||
					len(browser.base.rows) != 0 || len(browser.charts) != 0 || browser.grid.Status() != "Loading..." {
					t.Fatal("obsolete database completion overwrote or ended the newer folder Details")
				}

				releaseFolder()
				synctest.Wait()
				a.drainPending()
				result := browser.cache[tables]
				if !browser.run.Idle() || browser.currentNode != tables || result == nil || result.err != nil ||
					len(browser.charts) != 0 || browser.cache[node] != nil {
					t.Fatal("new folder Details did not finish independently of the obsolete database request")
				}
				found := false
				for _, row := range browser.base.rows {
					if row[0] == "dbo.Orders" && row[1] == "123" {
						found = true
					}
				}
				if !found {
					t.Fatalf("new folder's actual table and backfill are missing: %v", browser.base.rows)
				}
				before := len(inst.Reads(usageQuery))
				a.explorer.view.SelectID(node.ID())
				synctest.Wait()
				a.drainPending()
				if len(inst.Reads(usageQuery)) != before+1 || !browser.run.Idle() || len(browser.charts) != 2 {
					t.Fatal("reselecting the database reused an obsolete result instead of a fresh complete Details load")
				}
			})
		})
	}
}

func TestImmediateDatabaseAccessDenialRetiresFolderDetails(t *testing.T) {
	for _, queued := range []bool{false, true} {
		t.Run(fmt.Sprintf("folder completion queued=%v", queued), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				accessGate, folderGate := make(chan struct{}), make(chan struct{})
				databaseGate := make(chan struct{})
				releaseAccess := sync.OnceFunc(func() { close(accessGate) })
				releaseFolder := sync.OnceFunc(func() { close(folderGate) })
				releaseDatabase := sync.OnceFunc(func() { close(databaseGate) })
				defer releaseAccess()
				defer releaseFolder()
				defer releaseDatabase()
				const oldFailure = "obsolete folder access refusal"
				list := tablesListResp()
				list.block, list.err = folderGate, fmt.Errorf("%s", oldFailure)
				responses := capabilityResponses(false, nil, nil, nil, nil)
				responses[0].block = accessGate
				responses = append(responses, treeFamilyDatabaseRow(), list,
					fakeResponse{match: "a.unused_mb", err: fmt.Errorf("database access refused"), block: databaseGate})
				sc, inst := newGConn(t, responses...)
				a := newTestApp()
				addTestConnOf(a, sc)
				root := a.explorer.Selected()
				root.Expanded = true
				node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", conn: sc}}
				a.explorer.SetChildren(root, []*explorerNode{node})
				a.detailBrowser = a.newDetailBrowser()
				browser := a.detailBrowser
				a.explorer.ExpandNode(node)
				synctest.Wait()
				if !node.Loaded || len(node.Children) == 0 || sc.HasDatabaseCapabilities("appdb") {
					t.Fatal("database folders were not available during the access probe")
				}
				tables := node.Children[0]
				a.explorer.view.SelectID(tables.ID())
				synctest.Wait()
				folderContext, ok := inst.ReadContext(list.match)
				if !ok {
					t.Fatal("folder Details did not reach its blocked read")
				}
				releaseAccess()
				synctest.Wait()
				if a.wake.Pending() == 0 {
					t.Fatal("database access denial was not queued")
				}
				if queued {
					releaseFolder()
					synctest.Wait()
					if a.wake.Pending() < 2 {
						t.Fatal("folder completion was not queued behind the access denial")
					}
				}
				a.drainPending()
				if folderContext.Err() == nil || !tables.Retired() || browser.currentNode != node ||
					a.explorer.Selected() != node {
					t.Fatal("late access denial did not cancel folder Details and return selection to the database")
				}
				releaseFolder()
				synctest.Wait()
				a.drainPending()
				// The database's folders and properties are already shown; its
				// sizes wait for DiskUsage.
				if browser.run.Idle() || len(browser.charts) != 0 ||
					!slices.ContainsFunc(browser.base.rows, func(row []string) bool {
						return len(row) == 2 && row[0] == "Size (MB)" && row[1] == "…"
					}) {
					t.Fatal("retired folder completion overwrote the replacement database's loading state")
				}
				releaseDatabase()
				synctest.Wait()
				a.drainPending()
				if browser.currentNode != node || !browser.run.Idle() || browser.cache[tables] != nil ||
					browser.run.pending[tables] != 0 || len(node.Children) != 1 || node.Children[0].data.Type != NodeError {
					t.Fatal("obsolete folder completion survived retirement or replaced the database Details")
				}
				if strings.Contains(fmt.Sprint(browser.base.rows)+browser.grid.Status(), oldFailure) {
					t.Fatal("retired folder's error appeared in the surviving database Details")
				}
			})
		})
	}
}

func TestMovingOnCancelsTheSupersededDetailFetch(t *testing.T) {
	logins := loginListResponse()
	gate := make(chan struct{})
	logins.block = gate
	released := false
	release := func() {
		if !released {
			released = true
			close(gate)
		}
	}
	defer release()

	a := newTestApp()
	sc, inst := newGConn(t, logins)
	a.detailBrowser = a.newDetailBrowser()
	db := a.detailBrowser

	nodeA := &explorerNode{label: "Logins", data: nodeData{Type: NodeLogins, conn: sc}}
	nodeB := &explorerNode{label: "my_col", data: nodeData{Type: NodeColumn, Name: "my_col", conn: sc}}

	db.ShowNodeDetails(a, nodeA)
	drainUntil(t, a, func() bool { _, ok := inst.ReadContext(loginsListMatch); return ok },
		"the logins read to reach the server")
	ctxA, _ := inst.ReadContext(loginsListMatch)
	if err := ctxA.Err(); err != nil {
		t.Fatalf("the logins read was cancelled while it was still the current one: %v", err)
	}

	db.ShowNodeDetails(a, nodeB)
	if ctxA.Err() == nil {
		t.Error("the superseded logins read is still running against the server")
	}
	drainUntil(t, a, func() bool {
		r := db.grid.Row(0)
		return len(r) == 2 && r[1] == "my_col"
	}, "the second node's details to show")

	// The superseded fetch now finishes, with a perfectly good answer.
	release()
	settleDetails(a)
	if _, ok := db.cache[nodeA]; ok {
		t.Error("the cancelled fetch's result was cached")
	}
	if r := db.grid.Row(0); len(r) != 2 || r[1] != "my_col" {
		t.Errorf("grid row 0 = %v, want the second node's details still showing", r)
	}

	// Back on A it is fetched afresh, and this time it lands and is cached.
	db.ShowNodeDetails(a, nodeA)
	if got := db.grid.Status(); got != "Loading..." {
		t.Errorf("status = %q, want a fresh fetch for the node whose fetch was cancelled", got)
	}
	drainUntil(t, a, func() bool { _, ok := db.cache[nodeA]; return ok }, "the refetch to be cached")
	if !db.run.Idle() {
		t.Error("a fetch that landed kept its context registered")
	}
}

// A folder whose sizes are still loading is cancelled when the selection moves
// on, and its part-filled rows are not cached — cached, a reselect would be a
// hit that never refetches.
func TestMovingOnCancelsAFoldersBackfill(t *testing.T) {
	const n = 20
	rows := make([][]driver.Value, n)
	for i := range rows {
		rows[i] = []driver.Value{fmt.Sprintf("db%02d", i), int64(5 + i), "ONLINE", "FULL", int64(160),
			"SQL_Latin1_General_CP1_CI_AS", "SQL_Latin1_General_CP1_CI_AS", false, time.Time{}, int64(0), false}
	}
	gate := make(chan struct{})
	const spaceMatch = "SUM(CASE WHEN mf.type = 1 THEN 0"

	a := newTestApp()
	sc, inst := newGConn(t,
		fakeResponse{match: "FROM sys.databases", cols: 11, rows: rows},
		fakeResponse{match: spaceMatch, cols: 3, rows: [][]driver.Value{{int64(5), int64(1024), int64(0)}}, block: gate})
	a.detailBrowser = a.newDetailBrowser()
	db := a.detailBrowser

	folder := &explorerNode{label: "Databases", data: nodeData{Type: NodeDatabases, conn: sc}}
	other := &explorerNode{label: "my_col", data: nodeData{Type: NodeColumn, Name: "my_col", conn: sc}}

	db.ShowNodeDetails(a, folder)
	drainUntil(t, a, func() bool { return len(readContexts(inst, spaceMatch)) == 1 },
		"the single size read to reach the server")

	db.ShowNodeDetails(a, other)
	for i, ctx := range readContexts(inst, spaceMatch) {
		if ctx.Err() == nil {
			t.Errorf("size read %d is still running after the selection moved on", i)
		}
	}
	if _, ok := db.run.pending[folder]; ok {
		t.Error("the cancelled fetch kept its pending entry, so its final stage can still cache")
	}

	// The size read now answers, and the loader runs on to its final stage.
	close(gate)
	settleDetails(a)
	if _, ok := db.cache[folder]; ok {
		t.Error("the cancelled fetch's part-filled rows were cached")
	}
}

// Invalidate on the node on screen refetches it, and the fetch it replaces is
// cancelled rather than left to finish beside the new one.
func TestInvalidateCancelsTheFetchItReplaces(t *testing.T) {
	logins := loginListResponse()
	gate := make(chan struct{})
	logins.block = gate
	defer close(gate)

	a := newTestApp()
	sc, inst := newGConn(t, logins)
	a.detailBrowser = a.newDetailBrowser()
	db := a.detailBrowser
	node := &explorerNode{label: "Logins", data: nodeData{Type: NodeLogins, conn: sc}}

	db.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool { _, ok := inst.ReadContext(loginsListMatch); return ok },
		"the logins read to reach the server")
	first, _ := inst.ReadContext(loginsListMatch)

	db.Invalidate(a, node)
	if first.Err() == nil {
		t.Error("the fetch Invalidate replaced is still running")
	}
	if db.run.node != node || db.run.Idle() {
		t.Error("the refetch is not the fetch in flight")
	}
}

// Disconnecting cancels a fetch in flight on that connection.
func TestPurgeConnCancelsTheFetchInFlight(t *testing.T) {
	logins := loginListResponse()
	gate := make(chan struct{})
	logins.block = gate
	defer close(gate)

	a := newTestApp()
	sc, inst := newGConn(t, logins)
	a.detailBrowser = a.newDetailBrowser()
	db := a.detailBrowser
	node := &explorerNode{label: "Logins", data: nodeData{Type: NodeLogins, conn: sc}}

	db.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool { _, ok := inst.ReadContext(loginsListMatch); return ok },
		"the logins read to reach the server")
	ctx, _ := inst.ReadContext(loginsListMatch)

	db.PurgeConn(sc)
	if ctx.Err() == nil {
		t.Error("the fetch outlived its connection's purge")
	}
	if !db.run.Idle() {
		t.Error("PurgeConn left the cancelled fetch as the one in flight")
	}
}

// A backfill whose fetch was cancelled before a row started skips the row
// outright: each would otherwise take a pool connection only to fail.
func TestBackfillRowsSkipsRowsOnceCancelled(t *testing.T) {
	a := newTestApp()
	a.detailBrowser = NewDetailBrowser("Details")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	started := 0
	a.detailBrowser.backfillRows(a, ctx, 1, 5, "test backfill",
		func(context.Context, int) func() { started++; return func() {} },
		func(int) {})
	if started != 0 {
		t.Errorf("%d rows started after the fetch was cancelled, want 0", started)
	}
}

// A Reload that retires the node whose fetch is in flight cancels it: the node
// has left the tree, and nothing it fetches can be shown or cached.
func TestForgetCancelsARetiredNodesFetch(t *testing.T) {
	logins := loginListResponse()
	gate := make(chan struct{})
	logins.block = gate
	defer close(gate)

	a := newTestApp()
	sc, inst := newGConn(t, logins)
	a.detailBrowser = a.newDetailBrowser()
	db := a.detailBrowser
	node := &explorerNode{label: "Logins", data: nodeData{Type: NodeLogins, conn: sc}}

	db.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool { _, ok := inst.ReadContext(loginsListMatch); return ok },
		"the logins read to reach the server")
	ctx, _ := inst.ReadContext(loginsListMatch)

	db.Forget([]*explorerNode{{label: "unrelated"}})
	if ctx.Err() != nil {
		t.Fatal("forgetting another node cancelled this one's fetch")
	}
	db.Forget([]*explorerNode{node})
	if ctx.Err() == nil {
		t.Error("the retired node's fetch is still running")
	}
}

// PurgeConn must supersede the run it stops, not merely cancel it. The run
// belongs to a connection being torn down, so its result has nowhere to go —
// but Cancel (detailRuns.stop) leaves seq untouched, so the run stays current
// and a result already on its way would paint the disconnected server's rows
// over whatever is displayed.
//
// The divergent case below — run.node on the purged connection while
// currentNode is on another — is not reachable today, because ShowNodeDetails
// assigns currentNode in the same call that begins the run. That is exactly
// why it is pinned here: the old code was correct only by way of that
// invariant, via the currentNode branch, and nothing said so.
//
// Mutation check: put supersede back to stop and this fails.
func TestPurgeConnSupersedesTheRunItStops(t *testing.T) {
	a := newTestApp()
	a.detailBrowser = a.newDetailBrowser()
	db := a.detailBrowser

	scGone := &dbconn.ServerConn{}
	scOther := &dbconn.ServerConn{}
	gone := &explorerNode{label: "Logins", data: nodeData{Type: NodeLogins, conn: scGone}}
	other := &explorerNode{label: "Logins", data: nodeData{Type: NodeLogins, conn: scOther}}

	// The divergence: the run is for scGone's node, the pane is showing
	// scOther's, so PurgeConn(scGone) takes the first branch and not the
	// currentNode one.
	_, token := db.run.begin(context.Background(), gone)
	db.currentNode = other

	db.PurgeConn(scGone)

	if db.run.Done(token) {
		t.Error("the purged run is still current, so its result would paint the disconnected server's rows over the pane")
	}
	if db.currentNode != other {
		t.Error("PurgeConn cleared the node belonging to the connection that is still up")
	}
}
