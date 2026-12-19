package tui

import (
	"database/sql/driver"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	dbconn "github.com/radix29/gossms/internal/db"
)

func TestViewsSharedLegacyGroupingKeepsResolvedConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, _ := newGConn(t, treeFamilyDatabaseRow(), fakeResponse{
			match: "o.object_id", cols: 5,
			rows: [][]driver.Value{{int64(1), "dbo", "Proc", time.Time{}, time.Time{}}},
		})
		a, folder := sharedTableApp(t, sc, NodeStoredProcedures)
		folder.data.conn = nil // The tree parent supplies the actual connection.
		a.groupBySchema = true
		a.detailBrowser.ShowNodeDetails(a, folder)
		drainUntil(t, a, a.detailBrowser.run.Idle, "legacy grouped folder")
		objects := a.detailBrowser.base.objs
		if len(objects) != 2 || objects[1].Type != NodeSchemaGroup {
			t.Fatalf("legacy grouped rows=%v", objects)
		}
		for _, object := range objects {
			if object.conn != sc {
				t.Fatal("shared group projection lost the inherited connection")
			}
		}
	})
}

func sharedViewsResponse() fakeResponse {
	created := time.Date(2026, 10, 20, 9, 15, 0, 0, time.UTC)
	return fakeResponse{match: "o.object_id", cols: 6, rows: [][]driver.Value{
		{int64(1), "dbo", "First", created, created.Add(48 * time.Hour), false},
		{int64(2), "sales", "Second", time.Time{}, time.Time{}, true},
	}}
}

func TestViewsSharedColdAndCachedListing(t *testing.T) {
	for _, kind := range []NodeType{NodeViews, NodeSystemViews} {
		for _, platform := range []string{"native", "13", "azure", "fabric"} {
			for _, first := range []string{"together", "details"} {
				t.Run(fmt.Sprintf("%v/%s/%s", kind, platform, first), func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						responses := []fakeResponse{treeFamilyDatabaseRow(), sharedViewsResponse()}
						var sc *dbconn.ServerConn
						var instReads func() int
						switch platform {
						case "13":
							conn, inst := newGConnAtVersion(t, "13.0.6300.2", responses...)
							sc, instReads = conn, func() int { return len(inst.Reads("o.object_id")) }
						case "azure":
							conn, inst := newGConnOnAzure(t, 5, responses...)
							sc, instReads = conn, func() int { return len(inst.Reads("o.object_id")) }
						case "fabric":
							conn, inst := newGConnFabric(t, true, responses...)
							sc, instReads = conn, func() int { return len(inst.Reads("o.object_id")) }
						default:
							conn, inst := newGConn(t, responses...)
							sc, instReads = conn, func() int { return len(inst.Reads("o.object_id")) }
						}
						a, folder := sharedTableApp(t, sc, kind)
						db := a.detailBrowser
						db.ShowNodeDetails(a, folder)
						if first == "details" {
							drainUntil(t, a, db.run.Idle, "Views Details before first expansion")
						}
						a.loadChildren(folder)
						drainUntil(t, a, func() bool { return folder.Loaded && db.run.Idle() }, "shared Views")
						if got := instReads(); got != 1 {
							t.Fatalf("view-list reads=%d, want one shared read", got)
						}
						offset := 0
						if kind == NodeViews {
							offset = 1
							if folder.Children[0].data.Type != NodeSystemViews || db.base.rows[0][0] != "System Views" {
								t.Fatal("lost the fixed System Views folder")
							}
						}
						want := [][]string{
							{"dbo.First", "2026-10-20 09:15:00", "2026-10-22 09:15:00"},
							{"sales.Second", "", ""},
						}
						if !slices.EqualFunc(db.base.rows[offset:], want, slices.Equal) {
							t.Fatalf("View fields changed: %v", db.base.rows)
						}
						for i, child := range folder.Children[offset:] {
							if child.data.Type != NodeView || child.data.IsSystem != (kind == NodeSystemViews) ||
								child.data.conn != sc || child.ID() == 0 || child.data.Name != []string{"First", "Second"}[i] {
								t.Fatalf("lost typed View identity: %+v", child.data)
							}
						}
						if db.cache[folder].raw == nil {
							t.Fatal("Details did not own reusable raw")
						}
						db.ShowNodeDetails(a, nil)
						db.ShowNodeDetails(a, folder)
						a.loadChildren(folder)
						drainUntil(t, a, func() bool { return folder.Loaded && db.run.Idle() }, "cached Views")
						if instReads() != 1 {
							t.Fatal("cached revisit queried the Views again")
						}
					})
				})
			}
		}
	}
}

func TestViewsSharedGroupingKeepsLoadedChildren(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, treeFamilyDatabaseRow(), sharedViewsResponse())
		a, folder := sharedTableApp(t, sc, NodeViews)
		db := a.detailBrowser
		folder.Expanded = true
		db.ShowNodeDetails(a, folder)
		a.loadChildren(folder)
		drainUntil(t, a, func() bool { return folder.Loaded && db.run.Idle() }, "flat Views")
		view := folder.Children[1]
		columns := &explorerNode{label: "Columns", data: nodeData{Type: NodeViewColumns,
			DBName: "appdb", Schema: "dbo", Name: "First", conn: sc}}
		a.explorer.SetChildren(view, []*explorerNode{columns})
		view.Expanded = true
		id := view.ID()
		a.toggleGroupBySchema()
		drainUntil(t, a, db.run.Idle, "grouped Views")
		if !slices.EqualFunc(db.base.rows, [][]string{{"System Views", ""}, {"dbo", "1"}, {"sales", "1"}}, slices.Equal) {
			t.Fatalf("group projection=%v", db.base.rows)
		}
		for i, name := range []string{"dbo.First", "sales.Second"} {
			db.ShowNodeDetails(a, folder.groups[i])
			drainUntil(t, a, db.run.Idle, "schema Views")
			if len(db.base.rows) != 1 || db.base.rows[0][0] != name {
				t.Fatalf("schema projection=%v, want %s", db.base.rows, name)
			}
		}
		db.ShowNodeDetails(a, folder)
		a.toggleGroupBySchema()
		drainUntil(t, a, db.run.Idle, "flat Views again")
		var found *explorerNode
		a.explorer.drillInto(folder, func(n *explorerNode) bool { return n == view },
			func(n *explorerNode) { found = n })
		if found != view || view.ID() != id || view.Retired() || !view.Loaded || view.Children[0] != columns {
			t.Fatal("projection toggle lost loaded View descendants on next drill")
		}
		if got := len(inst.Reads("o.object_id")); got != 1 {
			t.Fatalf("projection changes issued %d reads", got)
		}
	})
}

func TestViewsSharedFilterAndCanonicalProperties(t *testing.T) {
	for _, kind := range []NodeType{NodeViews, NodeSystemViews} {
		t.Run(nodeTypeName(kind), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				sc, inst := newGConn(t, treeFamilyDatabaseRow(), sharedViewsResponse())
				a, folder := sharedTableApp(t, sc, kind)
				folder.data.Filter = nameFilter("Second")
				a.groupBySchema = true
				db := a.detailBrowser
				db.ShowNodeDetails(a, folder)
				a.loadChildren(folder)
				drainUntil(t, a, func() bool { return folder.Loaded && db.run.Idle() }, "filtered Views")
				if len(folder.groups) != 1 || folder.groups[0].data.Schema != "sales" {
					t.Fatal("shared provider trusted pushdown instead of residual filtering")
				}

				raw := db.cache[folder].raw
				if raw == nil {
					t.Fatal("missing canonical raw")
				}
				group := folder.groups[0]
				view := group.Children[0]
				db.ShowNodeDetails(a, nil)
				d := &PropDialog{app: a, sc: sc, database: "appdb", detailNode: view}
				d.staleDetails()
				if !raw.source.retired {
					t.Fatal("grouped View Properties left canonical-only raw reusable")
				}
				db.ShowNodeDetails(a, group)
				drainUntil(t, a, db.run.Idle, "fresh schema Views after Properties")
				if len(db.base.rows) != 1 || db.base.rows[0][0] != "sales.Second" ||
					len(inst.Reads("o.object_id")) != 2 {
					t.Fatalf("Properties did not refetch the filtered listing: %v", db.base.rows)
				}
			})
		})
	}
}

func TestViewsSharedRejectsQueuedCompletion(t *testing.T) {
	for _, action := range []string{"replace", "close"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				sc, _ := newGConn(t, treeFamilyDatabaseRow(), sharedViewsResponse())
				a, folder := sharedTableApp(t, sc, NodeViews)
				db := a.detailBrowser
				db.ShowNodeDetails(a, folder)
				synctest.Wait() // Queue the real worker's completion before replacement.
				if len(a.listings.jobs) != 1 {
					t.Fatal("fixture did not leave the completed producer queued")
				}
				if action == "close" {
					db.Close()
				} else {
					db.ShowNodeDetails(a, nil)
				}
				a.drainPending()
				if db.cache[folder] != nil || db.listing != nil || len(a.listings.jobs) != 0 {
					t.Fatal("obsolete View completion resurrected a cache or lease")
				}
			})
		})
	}
}

func TestViewsSharedEmptyListing(t *testing.T) {
	for _, kind := range []NodeType{NodeViews, NodeSystemViews} {
		t.Run(nodeTypeName(kind), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				response := sharedViewsResponse()
				response.rows = nil
				sc, inst := newGConn(t, treeFamilyDatabaseRow(), response)
				a, folder := sharedTableApp(t, sc, kind)
				a.detailBrowser.ShowNodeDetails(a, folder)
				a.loadChildren(folder)
				drainUntil(t, a, func() bool {
					return folder.Loaded && a.detailBrowser.run.Idle()
				}, "empty Views")
				want := 0
				if kind == NodeViews {
					want = 1
				}
				if len(folder.Children) != want || len(a.detailBrowser.base.rows) != want ||
					a.detailBrowser.cache[folder].raw == nil || len(inst.Reads("o.object_id")) != 1 {
					t.Fatal("empty shared listing lost its complete fixed-folder shape")
				}
			})
		})
	}
}
