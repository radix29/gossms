package tui

import (
	"database/sql/driver"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	gosmo "github.com/radix29/gosmo"
)

const databasesListMatch = "compatibility_level, collation_name"

func databaseSizeResp() fakeResponse {
	return databaseSizesResp(databaseSizeRow(7, 80, 20), databaseSizeRow(8, 8, 2))
}

func childLabels(n *explorerNode) []string {
	var labels []string
	for _, c := range n.Children {
		labels = append(labels, c.label)
	}
	return labels
}

func detailNames(db *DetailBrowser) []string {
	var names []string
	for _, row := range db.base.rows {
		names = append(names, row[0])
	}
	return names
}

func TestDatabasesSharedListingServesTreeAndDetails(t *testing.T) {
	for _, first := range []string{"together", "details"} {
		t.Run(first, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				sc, inst := newGConn(t, databasesListResp(databaseRow(1, "master", 0), databaseRow(7, "app_a", 0)),
					databaseSizeResp())
				a, node := sharedTableApp(t, sc, NodeDatabases)
				db := a.detailBrowser
				switch first {
				case "details":
					db.ShowNodeDetails(a, node)
					drainUntil(t, a, func() bool { return db.cache[node] != nil }, "Details first")
					a.loadChildren(node)
				default:
					db.ShowNodeDetails(a, node)
					a.loadChildren(node)
				}
				drainUntil(t, a, func() bool { return node.Loaded && db.cache[node] != nil }, "shared listing")

				want := []string{"System Databases", "Database Snapshots", "app_a"}
				if got := childLabels(node); !slices.Equal(got, want) {
					t.Fatalf("tree children = %v, want %v", got, want)
				}
				if got := detailNames(db); !slices.Equal(got, want) {
					t.Fatalf("Details rows = %v, want %v", got, want)
				}
				if got := db.base.rows[2][3]; got != "100 MB" {
					t.Fatalf("app_a size = %q, want backfilled 100 MB", got)
				}
				if app := node.Children[2].data; app.Type != NodeDatabase || app.DBName != "app_a" || app.conn != sc {
					t.Fatalf("tree database node data = %+v", app)
				}
				if reads := len(inst.Reads(databasesListMatch)); reads != 1 {
					t.Fatalf("sys.databases reads = %d, want 1 shared between tree and Details", reads)
				}

				db.ShowNodeDetails(a, nil)
				db.ShowNodeDetails(a, node)
				synctest.Wait()
				a.drainPending()
				if reads := len(inst.Reads(databasesListMatch)); reads != 1 {
					t.Fatalf("cached Details revisit re-read the listing: %d reads", reads)
				}
			})
		})
	}
}

// The tree and the Details rows share the listing, not the size read: a
// stalled DatabaseSizes leaves the tree complete and the Details names on screen.
func TestDatabasesTreeDoesNotWaitForSizeBackfill(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		size := databaseSizeResp()
		size.block = gate
		sc, _ := newGConn(t, databasesListResp(databaseRow(7, "app_a", 0)), size)
		a, node := sharedTableApp(t, sc, NodeDatabases)
		db := a.detailBrowser
		db.ShowNodeDetails(a, node)
		a.loadChildren(node)
		drainUntil(t, a, func() bool { return node.Loaded && len(db.base.rows) == 2 }, "tree and names")
		if got := childLabels(node); !slices.Equal(got, []string{"Database Snapshots", "app_a"}) {
			t.Fatalf("tree children = %v", got)
		}
		if db.cache[node] != nil || db.base.rows[1][3] != "…" {
			t.Fatalf("Details finished before its size backfill: %v", db.base.rows)
		}
		close(gate)
		drainUntil(t, a, func() bool { return db.cache[node] != nil }, "size backfill")
		if got := db.base.rows[1][3]; got != "100 MB" {
			t.Fatalf("app_a size = %q after backfill", got)
		}
	})
}

// Always On labels are tree decoration the Details list never shows: Details
// completes, sizes included, while the availability-group read is stalled, and
// the tree gets plain database names after agLabelBudget instead of failing.
func TestDatabasesListingDoesNotWaitForStalledAGLabels(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		defer close(gate)
		groups := agGroupResponse()
		groups.block = gate
		sc, inst := newGConn(t, databasesListResp(databaseRow(7, "app_a", 0)), groups, databaseSizeResp())
		sc.Server.Info().IsHADREnabled = true
		a, node := sharedTableApp(t, sc, NodeDatabases)
		db := a.detailBrowser
		db.ShowNodeDetails(a, node)
		drainUntil(t, a, func() bool { return db.cache[node] != nil }, "Details without the AG read")
		if n := len(inst.Reads("FROM sys.availability_groups ag")); n != 0 || db.base.rows[1][3] != "100 MB" {
			t.Fatalf("Details issued %d AG reads, rows = %v", n, db.base.rows)
		}
		a.loadChildren(node)
		synctest.Wait()
		a.drainPending()
		time.Sleep(agLabelBudget)
		synctest.Wait()
		drainUntil(t, a, func() bool { return node.Loaded }, "tree past the AG stall")
		if len(inst.Reads("FROM sys.availability_groups ag")) == 0 {
			t.Fatal("the tree did not issue the availability-group read")
		}
		want := []string{"Database Snapshots", "app_a"}
		if got := childLabels(node); !slices.Equal(got, want) {
			t.Fatalf("tree children = %v, want %v", got, want)
		}
		if got := detailNames(db); !slices.Equal(got, want) || db.cache[node].err != nil {
			t.Fatalf("Details rows = %v, err = %v", got, db.cache[node].err)
		}
	})
}

// A catalog read that used most of the listing deadline leaves the label
// lookup only half of the rest, so a stalled AG read still cannot time out
// the listing.
func TestDatabasesListingAfterSlowCatalogDoesNotWaitForStalledAGLabels(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		agGate, listGate := make(chan struct{}), make(chan struct{})
		defer close(agGate)
		groups := agGroupResponse()
		groups.block = agGate
		list := databasesListResp(databaseRow(7, "app_a", 0))
		list.block = listGate
		sc, _ := newGConn(t, list, groups, databaseSizeResp())
		sc.Server.Info().IsHADREnabled = true
		a, node := sharedTableApp(t, sc, NodeDatabases)
		db := a.detailBrowser
		db.ShowNodeDetails(a, node)
		a.loadChildren(node)
		time.Sleep(childFetchTimeout - 2*time.Second)
		close(listGate)
		time.Sleep(time.Second)
		synctest.Wait()
		drainUntil(t, a, func() bool { return node.Loaded && db.cache[node] != nil }, "listing after a slow catalog")
		if got := childLabels(node); !slices.Equal(got, []string{"Database Snapshots", "app_a"}) {
			t.Fatalf("tree children = %v, want plain database names", got)
		}
		if got := detailNames(db); !slices.Equal(got, []string{"Database Snapshots", "app_a"}) || db.cache[node].err != nil {
			t.Fatalf("Details rows = %v, err = %v", got, db.cache[node].err)
		}
	})
}

// A database node keeps the state its parent listing read. Its own Refresh
// re-reads that state, so a database brought back ONLINE shows its folders
// instead of "(Database is offline)" without refreshing the Databases folder.
func TestDatabaseRefreshRereadsItsOfflineState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, append([]fakeResponse{databasesListResp(databaseRow(7, "appdb", 0))},
			capabilityResponses(false, nil, nil, nil, nil)...)...)
		// Selecting the node while it was offline cached "cannot be opened".
		if sc.DatabaseCapabilities(t.Context(), "appdb").Accessible {
			t.Fatal("fixture did not cache an inaccessible answer")
		}
		inst.Rescript([]fakeResponse{databasesListResp(databaseRow(7, "appdb", 0))})
		a := newTestApp()
		root := a.explorer.AddRoot("server", sc)
		root.Expanded = true
		node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", conn: sc,
			IsOffline: true, DBState: gosmo.DatabaseOffline}}
		a.explorer.SetChildren(root, []*explorerNode{node})
		a.explorer.ExpandNode(node)
		synctest.Wait()
		a.drainPending()
		if got := childLabels(node); !slices.Equal(got, []string{"(Database is offline)"}) {
			t.Fatalf("offline children = %v", got)
		}

		before := len(inst.Reads(databasesListMatch))
		a.explorer.Reload(node)
		drainUntil(t, a, func() bool {
			return !node.data.IsOffline && node.Loaded && len(node.Children) > 1
		}, "database folders after Refresh")
		synctest.Wait()
		a.drainPending()
		if got := len(inst.Reads(databasesListMatch)) - before; got != 1 {
			t.Fatalf("a changed-state Refresh read the state %d times, want 1", got)
		}
		if node.data.DBState != gosmo.DatabaseOnline || !slices.Contains(childLabels(node), "Tables") {
			t.Fatalf("state = %q, children = %v", node.data.DBState, childLabels(node))
		}
		reads := len(inst.Reads(databasesListMatch))
		a.explorer.Reload(node)
		synctest.Wait()
		a.drainPending()
		if got := len(inst.Reads(databasesListMatch)) - reads; got != 1 {
			t.Fatalf("unchanged-state Refresh read the state %d times, want 1", got)
		}
	})
}

// Refreshing the database Details shows reads its row once: the state read's row
// serves the Details load too. A RECOVERING row is transient and is not handed
// over, and a later load reads its own.
func TestSelectedDatabaseRefreshReadsItsRowOnce(t *testing.T) {
	for _, tc := range []struct {
		state string
		want  int
	}{{"ONLINE", 1}, {"OFFLINE", 1}, {"RECOVERING", 2}} {
		t.Run(tc.state, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				usage := fakeResponse{match: "f.data_files_mb", cols: 7,
					rows: [][]driver.Value{{100.0, 50.0, 40.0, 30.0, 40.0, 10.0, 10.0}}}
				sc, inst := newGConn(t, databasesListResp(databaseRow(7, "appdb", 0)), usage)
				a := newTestApp()
				root := a.explorer.AddRoot("server", sc)
				root.Expanded = true
				node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", conn: sc,
					DBState: gosmo.DatabaseOnline}}
				a.explorer.SetChildren(root, []*explorerNode{node})
				a.explorer.view.SelectID(node.ID())
				// Last, so selecting the server node loads no server Details.
				db := NewDetailBrowser("Details")
				a.detailBrowser = db
				settle := func() {
					for range 4 {
						synctest.Wait()
						a.drainPending()
					}
				}
				db.ShowNodeDetails(a, node)
				settle()

				fresh := databaseRow(7, "appdb", 0)
				fresh[2] = tc.state
				inst.Rescript([]fakeResponse{databasesListResp(fresh), usage})
				before := len(inst.Reads(databasesListMatch))
				a.explorer.Reload(node)
				settle()
				if got := len(inst.Reads(databasesListMatch)) - before; got != tc.want {
					t.Errorf("Refresh read the row %d times, want %d", got, tc.want)
				}
				if !slices.ContainsFunc(db.base.rows, func(r []string) bool { return r[0] == "State" && r[1] == tc.state }) {
					t.Errorf("Details rows = %v, want State %s", db.base.rows, tc.state)
				}

				before = len(inst.Reads(databasesListMatch))
				db.RefreshCurrent(a)
				settle()
				if got := len(inst.Reads(databasesListMatch)) - before; got != 1 {
					t.Errorf("a later Details load read the row %d times, want 1", got)
				}
			})
		})
	}
}

// A database Refresh that finds a new state drops the Databases folder's
// cached Details too: revisiting the folder shows the new state, not the row
// its first listing read.
func TestDatabaseRefreshInvalidatesParentDetails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, databasesListResp(databaseRow(7, "app_a", 0)), databaseSizeResp())
		a, folder := sharedTableApp(t, sc, NodeDatabases)
		db := a.detailBrowser
		db.ShowNodeDetails(a, folder)
		a.loadChildren(folder)
		drainUntil(t, a, func() bool { return folder.Loaded && db.cache[folder] != nil }, "first listing")
		db.ShowNodeDetails(a, nil)
		offline := databaseRow(7, "app_a", 0)
		offline[2] = "OFFLINE"
		inst.Rescript([]fakeResponse{databasesListResp(offline), databaseSizeResp()})
		node := folder.Children[len(folder.Children)-1]
		a.explorer.Reload(node)
		drainUntil(t, a, func() bool { return node.data.IsOffline }, "offline state")
		if db.cache[folder] != nil {
			t.Fatal("the folder's Details kept the stale rows")
		}
		db.ShowNodeDetails(a, folder)
		drainUntil(t, a, func() bool { return db.cache[folder] != nil }, "revisited folder")
		if got := db.base.rows[len(db.base.rows)-1][1]; got != "OFFLINE" {
			t.Fatalf("revisited folder state = %q, want OFFLINE", got)
		}
	})
}

// A database Refresh drops the cached access answer even when the state it
// reads matches the tree's: a listing read just before the database went
// offline leaves both the tree state and the denial stale.
func TestDatabaseRefreshForgetsDenialWithUnchangedState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, append([]fakeResponse{databasesListResp(databaseRow(7, "appdb", 0))},
			capabilityResponses(false, nil, nil, nil, nil)...)...)
		if sc.DatabaseCapabilities(t.Context(), "appdb").Accessible {
			t.Fatal("fixture did not cache an inaccessible answer")
		}
		inst.Rescript([]fakeResponse{databasesListResp(databaseRow(7, "appdb", 0))})
		a := newTestApp()
		root := a.explorer.AddRoot("server", sc)
		root.Expanded = true
		node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", conn: sc,
			DBState: gosmo.DatabaseOnline}}
		a.explorer.SetChildren(root, []*explorerNode{node})
		a.explorer.ExpandNode(node)
		synctest.Wait()
		a.drainPending()
		if slices.Contains(childLabels(node), "Tables") {
			t.Fatalf("fixture children = %v, want the cached denial", childLabels(node))
		}
		a.explorer.Reload(node)
		drainUntil(t, a, func() bool { return node.Loaded && slices.Contains(childLabels(node), "Tables") },
			"folders after Refresh")
	})
}

// A database's Details reads its fresh row. When that row is ONLINE and the
// tree still shows the listing's OFFLINE, the tree adopts the new state, so
// the folders Details offers are there to drill.
func TestDatabaseDetailsSyncsTreeState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, append([]fakeResponse{databasesListResp(databaseRow(7, "appdb", 0))},
			capabilityResponses(false, nil, nil, nil, nil)...)...)
		if sc.DatabaseCapabilities(t.Context(), "appdb").Accessible {
			t.Fatal("fixture did not cache an inaccessible answer")
		}
		inst.Rescript([]fakeResponse{databasesListResp(databaseRow(7, "appdb", 0)),
			{match: "a.unused_mb", cols: 7, rows: [][]driver.Value{{100.0, 20.0, 30.0, 5.0, 40.0, 20.0, 10.0}}}})
		a := newTestApp()
		addTestConnOf(a, sc)
		pane := NewDetailBrowser("Details")
		a.detailBrowser = pane
		root := a.explorer.Selected()
		root.Expanded = true
		node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", Name: "appdb", conn: sc,
			IsOffline: true, DBState: gosmo.DatabaseOffline}}
		a.explorer.SetChildren(root, []*explorerNode{node})
		a.explorer.ExpandNode(node)
		synctest.Wait()
		a.drainPending()
		before := len(inst.Reads(databasesListMatch))
		pane.ShowNodeDetails(a, node)
		drainUntil(t, a, func() bool {
			return pane.cache[node] != nil && !node.data.IsOffline && slices.Contains(childLabels(node), "Tables")
		}, "tree adopting the Details state")
		if node.data.DBState != gosmo.DatabaseOnline {
			t.Fatalf("tree state = %q", node.data.DBState)
		}
		if names := detailNames(pane); !slices.Contains(names, "Tables") {
			t.Fatalf("Details kept the offline-time denial: %v", names)
		}
		synctest.Wait()
		a.drainPending()
		if got := len(inst.Reads(databasesListMatch)) - before; got != 1 {
			t.Fatalf("Details and adopting its state read the state %d times, want 1", got)
		}
	})
}

// Selecting an AUTO_CLOSE database wakes it, and its Details row can read
// RECOVERING meanwhile. The tree keeps its state, and neither the Details
// answer nor the access denial probed meanwhile is cached, so reselecting
// reads both again.
func TestRecoveringDatabaseDetailsKeepsTreeState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		row := databaseRow(7, "appdb", 0)
		row[2] = "RECOVERING"
		// HAS_DBACCESS reads 0 while the database recovers.
		sc, _ := newGConn(t, append([]fakeResponse{databasesListResp(row)},
			capabilityResponses(false, nil, nil, nil, nil)...)...)
		a := newTestApp()
		addTestConnOf(a, sc)
		pane := NewDetailBrowser("Details")
		a.detailBrowser = pane
		root := a.explorer.Selected()
		node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", Name: "appdb", conn: sc,
			DBState: gosmo.DatabaseOnline}}
		a.explorer.SetChildren(root, []*explorerNode{node})
		pane.ShowNodeDetails(a, node)
		drainUntil(t, a, func() bool { return pane.run.Idle() && len(pane.base.rows) > 0 }, "RECOVERING Details")
		synctest.Wait()
		a.drainPending()
		if node.data.IsOffline || node.data.DBState != gosmo.DatabaseOnline {
			t.Fatalf("tree took the transient state: offline = %v, state = %q", node.data.IsOffline, node.data.DBState)
		}
		if pane.cache[node] != nil {
			t.Fatal("a RECOVERING answer was cached")
		}
		if sc.HasDatabaseCapabilities("appdb") {
			t.Fatal("the access denial probed during recovery was cached")
		}
	})
}

// An AUTO_CLOSE database the selection finds closed is ONLINE with a NULL
// collation_name in sys.databases: Details asks the database for it instead
// of showing an empty Collation.
func TestDatabaseDetailsReadsTheCollationOfAClosedDatabase(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		row := databaseRow(7, "appdb", 0)
		row[5], row[6] = nil, nil
		sc, _ := newGConn(t, databasesListResp(row),
			fakeResponse{match: "DATABASEPROPERTYEX(DB_NAME(), 'Collation')", cols: 1,
				rows: [][]driver.Value{{"Latin1_General_CS_AS"}}},
			fakeResponse{match: "f.data_files_mb", cols: 7,
				rows: [][]driver.Value{{100.0, 50.0, 40.0, 30.0, 40.0, 10.0, 10.0}}})
		a := newTestApp()
		addTestConnOf(a, sc)
		pane := NewDetailBrowser("Details")
		a.detailBrowser = pane
		root := a.explorer.Selected()
		node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", Name: "appdb", conn: sc,
			DBState: gosmo.DatabaseOnline}}
		a.explorer.SetChildren(root, []*explorerNode{node})
		pane.ShowNodeDetails(a, node)
		drainUntil(t, a, func() bool { return pane.run.Idle() && len(pane.base.rows) > 0 }, "database Details")
		for _, r := range pane.base.rows {
			if r[0] == "Collation" {
				if r[1] != "Latin1_General_CS_AS" {
					t.Fatalf("Collation = %q, want the in-database read", r[1])
				}
				return
			}
		}
		t.Fatalf("no Collation row: %v", pane.base.rows)
	})
}

// Details reading OFFLINE for a node the tree still has ONLINE takes the tree
// there too: its folders give way to "(Database is offline)". A Details load
// no longer current (the selection moved) changes nothing.
func TestDatabaseDetailsSyncsOfflineStateWhenCurrent(t *testing.T) {
	for _, current := range []bool{true, false} {
		t.Run(fmt.Sprintf("current=%v", current), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				row := databaseRow(7, "appdb", 0)
				row[2] = "OFFLINE"
				sc, _ := newGConn(t, databasesListResp(row))
				a := newTestApp()
				addTestConnOf(a, sc)
				pane := NewDetailBrowser("Details")
				a.detailBrowser = pane
				root := a.explorer.Selected()
				root.Expanded = true
				node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", Name: "appdb",
					conn: sc, DBState: gosmo.DatabaseOnline}}
				a.explorer.SetChildren(root, []*explorerNode{node})
				a.explorer.ExpandNode(node)
				synctest.Wait()
				a.drainPending()
				pane.ShowNodeDetails(a, node)
				// The read completes; its callbacks wait for the UI goroutine.
				synctest.Wait()
				if !current {
					pane.ShowNodeDetails(a, nil)
				}
				a.drainPending()
				synctest.Wait()
				a.drainPending()
				offline := slices.Equal(childLabels(node), []string{"(Database is offline)"})
				if node.data.IsOffline != current || offline != current {
					t.Fatalf("offline = %v, children = %v; want the OFFLINE state adopted = %v",
						node.data.IsOffline, childLabels(node), current)
				}
			})
		})
	}
}

// Selecting an offline database does not probe its access: HAS_DBACCESS says
// 0 there, a denial that would outlive Bring Online. Refreshing its folder
// forgets the answers of the databases it lists.
func TestOfflineDatabaseIsNotProbedAndFolderRefreshForgets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, append([]fakeResponse{databasesListResp(databaseRow(7, "appdb", 0))},
			capabilityResponses(false, nil, nil, nil, nil)...)...)
		a := newTestApp()
		node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", conn: sc, IsOffline: true}}
		a.primeDatabaseCapabilities(node)
		synctest.Wait()
		if sc.HasDatabaseCapabilities("appdb") {
			t.Fatal("selecting an offline database probed its access")
		}
		sc.DatabaseCapabilities(t.Context(), "appdb")
		inst.Rescript([]fakeResponse{databasesListResp(databaseRow(7, "appdb", 0))})
		a2, folder := sharedTableApp(t, sc, NodeDatabases)
		a2.loadChildren(folder)
		folder.Expanded = true
		drainUntil(t, a2, func() bool { return folder.Loaded }, "Databases listing")
		if !sc.HasDatabaseCapabilities("appdb") {
			t.Fatal("fixture lost the cached answer before the Refresh")
		}
		a2.explorer.Reload(folder)
		drainUntil(t, a2, func() bool { return folder.Loaded }, "refreshed Databases")
		if sc.HasDatabaseCapabilities("appdb") {
			t.Fatal("refreshing Databases kept appdb's access answer")
		}
	})
}

// A denial cached while the tree had the database ONLINE (probed during an
// AUTO_CLOSE recovery, when HAS_DBACCESS reads 0) is asked again once Details
// reads ONLINE, so both panes get their folders back without a Refresh.
func TestOnlineDatabaseDetailsReasksCachedDenial(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, append([]fakeResponse{databasesListResp(databaseRow(7, "appdb", 0))},
			capabilityResponses(false, nil, nil, nil, nil)...)...)
		if sc.DatabaseCapabilities(t.Context(), "appdb").Accessible {
			t.Fatal("fixture did not cache an inaccessible answer")
		}
		inst.Rescript([]fakeResponse{databasesListResp(databaseRow(7, "appdb", 0)),
			{match: "a.unused_mb", cols: 7, rows: [][]driver.Value{{100.0, 20.0, 30.0, 5.0, 40.0, 20.0, 10.0}}}})
		a := newTestApp()
		addTestConnOf(a, sc)
		pane := NewDetailBrowser("Details")
		a.detailBrowser = pane
		node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", Name: "appdb", conn: sc,
			DBState: gosmo.DatabaseOnline}}
		root := a.explorer.Selected()
		root.Expanded = true
		a.explorer.SetChildren(root, []*explorerNode{node})
		a.explorer.ExpandNode(node)
		synctest.Wait()
		a.drainPending()
		if slices.Contains(childLabels(node), "Tables") {
			t.Fatalf("fixture tree children = %v, want the denial leaf", childLabels(node))
		}
		pane.ShowNodeDetails(a, node)
		drainUntil(t, a, func() bool {
			return pane.cache[node] != nil && slices.Contains(childLabels(node), "Tables")
		}, "ONLINE Details and tree folders")
		if names := detailNames(pane); !slices.Contains(names, "Tables") {
			t.Fatalf("Details kept the cached denial: %v", names)
		}
	})
}

// A Details read landing while the node's own Refresh is still reading the
// state leaves the tree to that Refresh.
func TestDatabaseDetailsSyncYieldsToPendingRefresh(t *testing.T) {
	sc, _ := newGConn(t)
	a := newTestApp()
	root := a.explorer.AddRoot("server", sc)
	node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", conn: sc,
		DBState: gosmo.DatabaseOnline}}
	a.explorer.SetChildren(root, []*explorerNode{node})
	_, seq := node.stateLoad.Begin(t.Context())
	a.syncDatabaseState(node, sc, &gosmo.Database{Name: "appdb", State: gosmo.DatabaseOffline}, false)
	if node.data.IsOffline {
		t.Fatal("Details adopted a state while the node's Refresh was pending")
	}
	node.stateLoad.Done(seq)
	a.syncDatabaseState(node, sc, &gosmo.Database{Name: "appdb", State: gosmo.DatabaseOffline}, false)
	if !node.data.IsOffline {
		t.Fatal("Details did not adopt the state once the Refresh landed")
	}
}

// One state change drops the cached access answer once. Details drops it itself
// before asking again (reasked), so adopting the state must keep the new answer.
func TestDatabaseStateChangeDropsTheAccessAnswerOnce(t *testing.T) {
	for _, reasked := range []bool{true, false} {
		sc, _ := newGConn(t, capabilityResponses(true, nil, nil, nil, nil)...)
		a := newTestApp()
		root := a.explorer.AddRoot("server", sc)
		node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", conn: sc,
			DBState: gosmo.DatabaseOffline, IsOffline: true}}
		a.explorer.SetChildren(root, []*explorerNode{node})
		sc.DatabaseCapabilities(t.Context(), "appdb")
		if !sc.HasDatabaseCapabilities("appdb") {
			t.Fatal("fixture: the access answer was not cached")
		}
		a.syncDatabaseState(node, sc, &gosmo.Database{Name: "appdb", State: gosmo.DatabaseOnline}, reasked)
		if node.data.IsOffline {
			t.Fatal("the state was not adopted")
		}
		if got := sc.HasDatabaseCapabilities("appdb"); got != reasked {
			t.Errorf("reasked=%v: answer still cached = %v, want %v", reasked, got, reasked)
		}
	}
}

// An access-denied leaf the tree built while the database recovered goes when
// Details reads ONLINE, even with the denial no longer cached.
func TestOnlineDatabaseDetailsReplacesRecoveryDenialLeaf(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, append([]fakeResponse{databasesListResp(databaseRow(7, "appdb", 0))},
			capabilityResponses(false, nil, nil, nil, nil)...)...)
		a := newTestApp()
		addTestConnOf(a, sc)
		pane := NewDetailBrowser("Details")
		a.detailBrowser = pane
		root := a.explorer.Selected()
		root.Expanded = true
		node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", Name: "appdb", conn: sc,
			DBState: gosmo.DatabaseOnline}}
		a.explorer.SetChildren(root, []*explorerNode{node})
		a.explorer.ExpandNode(node)
		synctest.Wait()
		a.drainPending()
		if !showsAccessDenied(node) {
			t.Fatalf("fixture tree children = %v, want the denial leaf", childLabels(node))
		}
		sc.ForgetDatabaseCapabilities("appdb")
		inst.Rescript([]fakeResponse{databasesListResp(databaseRow(7, "appdb", 0)),
			{match: "a.unused_mb", cols: 7, rows: [][]driver.Value{{100.0, 20.0, 30.0, 5.0, 40.0, 20.0, 10.0}}}})
		pane.ShowNodeDetails(a, node)
		drainUntil(t, a, func() bool {
			return pane.cache[node] != nil && slices.Contains(childLabels(node), "Tables")
		}, "tree folders after an ONLINE Details read")
	})
}

// Refresh of a selected, collapsed database asks its access again at once:
// its menu reads the answer, and no child load would ask it.
func TestSelectedCollapsedDatabaseRefreshReprimesAccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, _ := newGConn(t, append([]fakeResponse{databasesListResp(databaseRow(7, "appdb", 0))},
			capabilityResponses(true, nil, nil, nil, nil)...)...)
		a := newTestApp()
		addTestConnOf(a, sc)
		root := a.explorer.Selected()
		root.Expanded = true
		node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", conn: sc,
			DBState: gosmo.DatabaseOnline}}
		a.explorer.SetChildren(root, []*explorerNode{node})
		a.explorer.view.SelectID(node.ID())
		sc.DatabaseCapabilities(t.Context(), "appdb")
		if a.explorer.Selected() != node || !sc.HasDatabaseCapabilities("appdb") {
			t.Fatal("fixture: appdb not selected with a cached answer")
		}
		a.explorer.Reload(node)
		synctest.Wait()
		a.drainPending()
		synctest.Wait()
		a.drainPending()
		if node.Loaded || !sc.HasDatabaseCapabilities("appdb") {
			t.Fatalf("loaded = %v, access cached = %v; want a collapsed node re-primed", node.Loaded,
				sc.HasDatabaseCapabilities("appdb"))
		}
	})
}

// A collapsed database node starts no child load on Refresh, yet its dimming
// still follows the state the Refresh read.
func TestCollapsedDatabaseRefreshUndims(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, databasesListResp(databaseRow(7, "appdb", 0)))
		a := newTestApp()
		root := a.explorer.AddRoot("server", sc)
		root.Expanded = true
		node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", conn: sc,
			IsOffline: true, DBState: gosmo.DatabaseOffline}}
		a.explorer.SetChildren(root, []*explorerNode{node})
		a.explorer.Reload(node)
		drainUntil(t, a, func() bool { return !node.data.dimmed() }, "undimmed collapsed node")
		synctest.Wait()
		a.drainPending()
		if node.Loaded {
			t.Fatal("a collapsed Refresh loaded the children")
		}
		if n := len(inst.Reads(databasesListMatch)); n != 1 {
			t.Fatalf("state reads = %d, want 1", n)
		}
	})
}

// A database that is not ONLINE answers only its sys.databases row: its
// Details shows the properties with N/A sizes and never asks DiskUsage. The
// fresh row decides, not the node's listing state, which here is stale.
func TestOfflineDatabaseDetailsSkipsDiskUsage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		row := databaseRow(7, "app_a", 0)
		row[2] = "OFFLINE"
		sc, inst := newGConn(t, databasesListResp(row))
		a := newTestApp()
		addTestConnOf(a, sc)
		pane := NewDetailBrowser("Details")
		a.detailBrowser = pane
		node := &explorerNode{label: "app_a", data: nodeData{Type: NodeDatabase, DBName: "app_a", Name: "app_a", conn: sc}}
		pane.ShowNodeDetails(a, node)
		drainUntil(t, a, func() bool { return pane.cache[node] != nil }, "offline database Details")
		props := map[string]string{}
		for _, r := range pane.base.rows {
			props[r[0]] = r[1]
		}
		if props["State"] != "OFFLINE" || props["Size (MB)"] != "N/A" {
			t.Fatalf("offline Details = %v", pane.base.rows)
		}
		if n := len(inst.Reads("a.unused_mb")); n != 0 {
			t.Fatalf("offline database asked DiskUsage %d times", n)
		}
		if _, ok := props["Tables"]; ok {
			t.Fatalf("offline database offers navigation folders: %v", pane.base.rows)
		}
	})
}

// Refresh retires the shared listing, so neither pane keeps the old database
// list: a database created since the first read appears in both.
func TestDatabasesRefreshReplacesSharedListing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, databasesListResp(databaseRow(7, "app_a", 0)), databaseSizeResp())
		a, node := sharedTableApp(t, sc, NodeDatabases)
		db := a.detailBrowser
		db.ShowNodeDetails(a, node)
		a.loadChildren(node)
		node.Expanded = true
		drainUntil(t, a, func() bool { return node.Loaded && db.cache[node] != nil }, "first listing")

		inst.Rescript([]fakeResponse{
			databasesListResp(databaseRow(7, "app_a", 0), databaseRow(8, "app_b", 0)), databaseSizeResp(),
		})
		a.explorer.Reload(node)
		want := []string{"Database Snapshots", "app_a", "app_b"}
		drainUntil(t, a, func() bool {
			return node.Loaded && db.cache[node] != nil && slices.Equal(childLabels(node), want) &&
				slices.Equal(detailNames(db), want)
		}, "refreshed tree and Details")
		if reads := len(inst.Reads(databasesListMatch)); reads != 2 {
			t.Fatalf("listing reads = %d, want 2: one shared read per load", reads)
		}
	})
}

// A Fabric DW warehouse has no database files: the Databases list shows its
// catalog facts instead of sizes and asks neither SpaceUsed nor DiskUsage.
func TestFabricDatabasesShowCatalogColumnsWithoutSizeReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConnFabric(t, true, databasesListResp(databaseRow(7, "Sales_DW", 0)))
		if !sc.IsFabricDW() {
			t.Fatal("fixture is not Fabric DW")
		}
		a, node := sharedTableApp(t, sc, NodeDatabases)
		db := a.detailBrowser
		db.ShowNodeDetails(a, node)
		a.loadChildren(node)
		drainUntil(t, a, func() bool { return node.Loaded && db.cache[node] != nil }, "Fabric listing")
		if !slices.Equal(db.base.cols, []string{"Name", "Created", "Collation", "Compatibility"}) {
			t.Fatalf("columns = %v", db.base.cols)
		}
		want := []string{"Sales_DW", formatSQLDate(snapshotCreated), "SQL_Latin1_General_CP1_CI_AS", "160"}
		if last := db.base.rows[len(db.base.rows)-1]; !slices.Equal(last, want) {
			t.Fatalf("warehouse row = %v, want %v", last, want)
		}
		if got := childLabels(node); got[len(got)-1] != "Sales_DW" {
			t.Fatalf("tree children = %v", got)
		}

		warehouse := node.Children[len(node.Children)-1]
		db.ShowNodeDetails(a, warehouse)
		drainUntil(t, a, func() bool { return db.cache[warehouse] != nil }, "warehouse Details")
		rows := db.base.rows
		var props []string
		for _, row := range rows[max(0, len(rows)-4):] {
			props = append(props, row[0])
		}
		if want := []string{"Name", "Create Date", "Collation", "Compatibility Level"}; !slices.Equal(props, want) {
			t.Fatalf("warehouse properties end = %v, want %v", props, want)
		}
		for _, row := range rows {
			if strings.Contains(row[0], "(MB)") || row[0] == "State" || row[0] == "Read Only" || row[0] == "Recovery Model" {
				t.Fatalf("warehouse Details shows %v", row)
			}
		}
		if n := len(inst.Reads("sys.database_files")) + len(inst.Reads("a.unused_mb")) +
			len(inst.Reads("FROM   sys.master_files")); n != 0 {
			t.Fatalf("Fabric issued %d database size reads", n)
		}
	})
}
