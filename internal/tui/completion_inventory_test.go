package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls/editor"
)

func TestCompletionInventoryLoadsFabricQueryInsights(t *testing.T) {
	for _, visible := range []bool{true, false} {
		name := "visible"
		if !visible {
			name = "metadata hidden"
		}
		t.Run(name, func(t *testing.T) {
			f := gosmotest.New(t)
			f.Info.EngineEdition = gosmo.EngineAzureSynapseSrvls
			srv := f.Server()
			f.OnFunc(func(q gosmotest.Query) bool {
				return q.Database == "warehouse" && strings.Contains(q.Text, "o.type IN ('U','V')")
			}, func(q gosmotest.Query) gosmotest.Result {
				objects := gosmotest.Set{
					Columns: []string{"object_id", "schema", "name", "type"},
					Rows:    [][]any{{int64(1), "dbo", "Orders", "U"}},
				}
				columns := gosmotest.Set{
					Columns: []string{"object_id", "name", "type", "length", "precision", "scale", "nullable", "hidden"},
					Rows:    [][]any{{int64(1), "OrderID", "int", int64(4), int64(10), int64(0), false, false}},
				}
				if visible && strings.Contains(q.Text, "sys.all_objects") &&
					strings.Contains(q.Text, "sys.all_columns") && strings.Contains(q.Text, "queryinsights") {
					objects.Rows = append(objects.Rows,
						[]any{int64(10), "queryinsights", "exec_requests_history", "V"},
						[]any{int64(20), "queryinsights", "sql_pool_insights", "V"})
					columns.Rows = append(columns.Rows,
						[]any{int64(10), "distributed_statement_id", "varchar", int64(64), int64(0), int64(0), false, false},
						[]any{int64(20), "current_workspace_capacity", "nvarchar", int64(32), int64(0), int64(0), true, false})
				}
				empty := gosmotest.Set{Columns: []string{"unused"}}
				return gosmotest.Sets(objects, columns, empty, empty, empty, empty)(q)
			})
			f.OnFunc(func(gosmotest.Query) bool { return true }, gosmotest.Fail(errors.New("optional metadata unavailable")))
			qp := newTestQueryPanelWithInventory(t, "warehouse", nil)
			qp.conn.Server = srv
			inv := qp.currentInventory()
			qp.app.refreshCompletionInventory(qp.conn, qp.database)
			drainUntil(t, qp.app, func() bool { return !inv.loading }, "the Fabric catalog to load")
			if inv.err != nil {
				t.Fatalf("catalog load failed: %v", inv.err)
			}
			for _, tt := range []struct {
				sql   string
				label string
				want  bool
			}{
				{"SELECT * FROM |", "dbo.Orders", true},
				{"SELECT * FROM query|", "queryinsights", visible},
				{"SELECT * FROM queryinsights.|", "queryinsights.exec_requests_history", visible},
				{"SELECT * FROM [queryinsights].sql_|", "queryinsights.sql_pool_insights", visible},
				{"SELECT h.| FROM queryinsights.exec_requests_history AS h", "distributed_statement_id", visible},
				{"SELECT p.| FROM queryinsights.sql_pool_insights AS p", "current_workspace_capacity", visible},
			} {
				lines, row, col := linesAndCursor(t, tt.sql)
				items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				if got := containsLabel(items, tt.label); got != tt.want {
					t.Errorf("%s: %q present = %v, want %v; items = %v", tt.sql, tt.label, got, tt.want, labels(items))
				}
			}
			if visible {
				qp.editor.SetText("SELECT * FROM queryinsights.")
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
				for _, r := range "sql_p" {
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
				}
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
				if got, want := qp.editor.Text(), "SELECT * FROM queryinsights.sql_pool_insights"; got != want {
					t.Fatalf("accepting view produced %q, want %q", got, want)
				}
			}
		})
	}
}

func TestCompletionInventoryLoadsProcedureSuggestions(t *testing.T) {
	for _, tt := range []struct {
		name   string
		denied bool
	}{{"available", false}, {"denied", true}} {
		t.Run(tt.name, func(t *testing.T) {
			f := gosmotest.New(t)
			srv := f.Server()
			empty := gosmotest.Set{Columns: []string{"unused"}}
			f.OnFunc(func(q gosmotest.Query) bool {
				return strings.Contains(q.Text, "o.type IN ('U','V')")
			}, gosmotest.Sets(empty, empty, empty, empty, empty, empty))
			procedures := gosmotest.Rows([]any{int64(10), "dbo", "GetCustomers", time.Unix(0, 0), time.Unix(0, 0)})
			if tt.denied {
				procedures = gosmotest.Fail(errors.New("procedure metadata denied"))
			}
			f.OnFunc(func(q gosmotest.Query) bool {
				return q.Database == "testdb" && strings.Contains(q.Text, "sys.procedures")
			}, procedures)
			f.OnFunc(func(gosmotest.Query) bool { return true }, gosmotest.Fail(errors.New("optional metadata unavailable")))
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			qp.conn.Server = srv
			inv := qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, qp.database)]
			qp.app.refreshCompletionInventory(qp.conn, qp.database)
			drainUntil(t, qp.app, func() bool { return !inv.loading }, "the procedure inventory to load")
			if inv.err != nil || inv.catalog == nil {
				t.Fatalf("procedure read disabled the catalog: %v", inv.err)
			}
			lines, row, col := linesAndCursor(t, "|")
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if got := containsLabel(items, "dbo.GetCustomers"); got == tt.denied {
				t.Fatalf("items %v: procedure present = %v, want %v", labels(items), got, !tt.denied)
			}
			if !tt.denied {
				qp.editor.SetText("EXEC dbo.")
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
				for _, r := range "get" {
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
				}
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
				if got, want := qp.editor.Text(), "EXEC dbo.GetCustomers "; got != want {
					t.Fatalf("accepting procedure produced %q, want %q", got, want)
				}
			}
		})
	}
}

// evictInventory must only drop the entry the finishing load actually
// belongs to. The sys-schema loader used to delete unconditionally, so this
// sequence stranded a live load: disconnect (purgeCompletionInventories
// drops the entry) → reconnect to the same server (a new entry goes in under
// the same key, with its own fetch in flight) → the old connection's fetch
// finally fails and evicts the *new* entry. Its load then completed into an
// object no longer in the map, leaving sys completion unavailable until some
// later lookup started a third load.
func TestEvictInventoryOnlyDropsItsOwnEntry(t *testing.T) {
	stale := &completionInventory{}
	live := &completionInventory{}
	const key = "srv,1433,,sa"

	m := map[string]*completionInventory{key: live}

	evictInventory(m, key, stale)
	if m[key] != live {
		t.Fatal("a stale load's eviction removed the newer entry installed after a reconnect")
	}

	evictInventory(m, key, live)
	if _, ok := m[key]; ok {
		t.Error("the current entry's own eviction did not remove it, so the next lookup won't retry")
	}
}

// Eviction of a key that isn't there at all (both entries already purged)
// must be a no-op rather than panicking or inserting anything.
func TestEvictInventoryMissingKeyIsNoOp(t *testing.T) {
	m := map[string]*completionInventory{}
	evictInventory(m, "gone", &completionInventory{})
	if len(m) != 0 {
		t.Errorf("evicting a missing key left the map with %d entries, want 0", len(m))
	}
}

// A disconnect must supersede every load it purges, not merely stop it. The
// purge deletes the entry, so a fetch that completed just before the
// disconnect has nowhere to land — but Cancel leaves seq untouched, so its
// callback still passed Done, applied the catalog to an entry no longer in the
// map, and called setStatus, replacing "Disconnected" on the status bar with
// "Autocomplete ready for <db>". Abandon is the one that supersedes; see
// latest, and ARCHITECTURE.md § Latest-only loads.
//
// Mutation check: put either Abandon back to Cancel and the matching subtest
// fails.
func TestPurgeCompletionInventoriesAbandonsInFlightLoads(t *testing.T) {
	opts := config.Connection{Server: "srv", User: "sa"}
	sc := &db.ServerConn{Opts: opts}
	serverKey := sysCompletionInventoryKey(opts)

	perDB := &completionInventory{loading: true, serverKey: serverKey}
	sys := &completionInventory{loading: true, serverKey: serverKey}

	// Each entry has a fetch in flight, exactly as loadCompletionInventory
	// leaves it: a token the callback will hand back to Done.
	_, perDBToken := perDB.load.Begin(context.Background())
	_, sysToken := sys.load.Begin(context.Background())

	a := newTestApp()
	a.completion.inventories = map[string]*completionInventory{
		completionInventoryKey(opts, "AdventureWorks"): perDB,
	}
	a.completion.sysInventories = map[string]*completionInventory{serverKey: sys}

	a.purgeCompletionInventories(sc)

	if len(a.completion.inventories) != 0 || len(a.completion.sysInventories) != 0 {
		t.Fatalf("purge left %d per-database and %d sys entries, want 0 and 0",
			len(a.completion.inventories), len(a.completion.sysInventories))
	}

	if perDB.load.Done(perDBToken) {
		t.Error("a purged per-database load is still current, so its result would apply a catalog to a dropped entry and overwrite the Disconnected status")
	}
	if sys.load.Done(sysToken) {
		t.Error("a purged sys-schema load is still current, so its result would apply a catalog to a dropped entry and overwrite the Disconnected status")
	}
}

// T9: two identities on one server — Windows and Entra Default, both with an
// empty User — get their own catalogs and saved OE filters, and disconnecting
// one leaves the other's alone. They shared one key when it was built from
// User: the second connection was served a catalog filtered by the first's
// metadata visibility, and a disconnect purged both.
func TestTwoIdentitiesOnOneServerKeepTheirOwnCaches(t *testing.T) {
	win := &db.ServerConn{Opts: config.Connection{Server: "srv", AuthMethod: config.AuthWindows}}
	entra := &db.ServerConn{Opts: config.Connection{Server: "srv", AuthMethod: config.AuthEntraDefault}}
	if sysCompletionInventoryKey(win.Opts) == sysCompletionInventoryKey(entra.Opts) {
		t.Error("Windows and Entra Default on one server share a completion key")
	}

	a := newTestApp()
	a.completion.inventories = map[string]*completionInventory{}
	a.completion.sysInventories = map[string]*completionInventory{}
	for _, sc := range []*db.ServerConn{win, entra} {
		k := sysCompletionInventoryKey(sc.Opts)
		a.completion.inventories[completionInventoryKey(sc.Opts, "appdb")] = &completionInventory{serverKey: k}
		a.completion.sysInventories[k] = &completionInventory{serverKey: k}
	}
	folder := nodeData{Type: NodeTables, DBName: "appdb"}
	a.rememberFilter(entra, folder, nameFilter("cust"))

	a.purgeCompletionInventories(win)

	if _, ok := a.completion.sysInventories[sysCompletionInventoryKey(entra.Opts)]; !ok {
		t.Error("disconnecting the Windows login purged the Entra login's sys catalog")
	}
	if _, ok := a.completion.inventories[completionInventoryKey(entra.Opts, "appdb")]; !ok {
		t.Error("disconnecting the Windows login purged the Entra login's appdb catalog")
	}
	if len(a.completion.inventories) != 1 || len(a.completion.sysInventories) != 1 {
		t.Errorf("after the purge: %d per-database and %d sys entries, want 1 and 1 (the Entra login's)",
			len(a.completion.inventories), len(a.completion.sysInventories))
	}

	winTables := []*explorerNode{{data: folder}}
	a.restoreFilters(win, winTables)
	if winTables[0].data.Filter != nil {
		t.Error("the Entra login's saved filter was restored on the Windows login's Tables folder")
	}
	entraTables := []*explorerNode{{data: folder}}
	a.restoreFilters(entra, entraTables)
	if entraTables[0].data.Filter == nil {
		t.Error("the Entra login's saved filter was not restored on its own Tables folder")
	}
}

// openPlaceholderPopup hosts qp, points it at a database whose inventory is
// still loading, and types a FROM-clause prefix so its popup opens on the
// "Loading suggestions..." row. It returns a pointer to the items the
// provider answered last, which the editor keeps no public view of.
func openPlaceholderPopup(t *testing.T, qp *QueryPanel, database string) *[]editor.CompletionItem {
	t.Helper()
	qp.app.panels.AddPanel(qp)
	qp.database = database
	qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, database)] = &completionInventory{
		loading: true, serverKey: sysCompletionInventoryKey(qp.conn.Opts),
	}
	last := new([]editor.CompletionItem)
	qp.editor.SetCompletionProvider(func(req editor.CompletionRequest) ([]editor.CompletionItem, int) {
		items, from := qp.sqlCompletionCandidates(req)
		*last = items
		return items, from
	})
	for _, r := range "SELECT * FROM C" {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	if !qp.editor.OverlayActive() || len(*last) != 1 || !(*last)[0].Placeholder {
		t.Fatalf("setup: popup open = %v, items = %+v; want the placeholder alone", qp.editor.OverlayActive(), *last)
	}
	return last
}

// B12: a run's USE moves the panel to another database while its popup waits
// on the old one's load. When that load lands, the popup must be re-asked and
// fill from the panel's new database. The refresh used to match panels by
// server+database, so the moved panel matched neither and the placeholder
// stayed until Escape.
//
// Mutation check: make forServerQueryPanels match on
// completionInventoryKey(qp.conn.Opts, qp.database), the old per-database
// rule, and this fails.
func TestInventoryLoadRefreshesPopupAfterUSEMovedDatabase(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "tempdb", testCustomersOrders())
	last := openPlaceholderPopup(t, qp, "master")

	qp.database = "tempdb" // the run's USE, via setResult
	masterKey := completionInventoryKey(qp.conn.Opts, "master")
	qp.app.completion.inventories[masterKey].applyCatalog(&gosmo.Catalog{}, "")
	qp.app.refreshSysCompletionPopups(qp.app.completion.inventories[masterKey].serverKey)

	if !qp.editor.OverlayActive() {
		t.Fatal("popup closed; want it filled from tempdb's inventory")
	}
	if got := labels(*last); !slices.Contains(got, "dbo.Customers") {
		t.Errorf("items = %v (%+v), want tempdb's tables in place of the placeholder", got, *last)
	}
}

// Running is never a completion gesture: every run entry point closes the
// popup before anything else, refused runs included, so a placeholder can't
// outlive the keystroke that opened it.
func TestRunEntryPointsCloseCompletion(t *testing.T) {
	for name, run := range map[string]func(*QueryPanel){
		"Execute":           (*QueryPanel).Execute,
		"ExecuteSelection":  (*QueryPanel).ExecuteSelection,
		"ShowEstimatedPlan": (*QueryPanel).ShowEstimatedPlan,
	} {
		t.Run(name, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "tempdb", testCustomersOrders())
			openPlaceholderPopup(t, qp, "master")
			qp.executing = true // refuse the run: the fake connection has no session

			run(qp)
			if qp.editor.OverlayActive() {
				t.Fatalf("%s left the completion popup open", name)
			}
			// The load landing after the run must not reopen it...
			qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, "master")].applyCatalog(&gosmo.Catalog{}, "")
			qp.app.refreshSysCompletionPopups(sysCompletionInventoryKey(qp.conn.Opts))
			if qp.editor.OverlayActive() {
				t.Errorf("a refresh after %s reopened the popup", name)
			}
			// ...but it is closed, not Escape-dismissed: typing on in the
			// same token reopens it (in tempdb, which has a Customers).
			qp.database = "tempdb"
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, "u", tcell.ModNone))
			if !qp.editor.OverlayActive() {
				t.Errorf("typing after %s didn't reopen the popup — the token was suppressed", name)
			}
		})
	}
}

// A load that panics evicts its entry and must not leave a popup on the
// placeholder it would have replaced. It closes rather than refreshes: a
// refresh would start a fresh load that panics the same way, in a loop.
func TestLoadPanickedClosesWaitingPopup(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "tempdb", testCustomersOrders())
	openPlaceholderPopup(t, qp, "master")
	key := completionInventoryKey(qp.conn.Opts, "master")
	inv := qp.app.completion.inventories[key]
	_, seq := inv.load.Begin(context.Background())

	m := qp.app.completion.inventories
	qp.app.completionLoadPanicked(&inv.load, seq, inv.serverKey, func() bool { return m[key] == inv }, func() { evictInventory(m, key, inv) })
	if _, ok := qp.app.completion.inventories[key]; ok {
		t.Error("the panicked load's entry is still cached")
	}
	if qp.editor.OverlayActive() {
		t.Error("popup still open on the placeholder after its load panicked")
	}
}
