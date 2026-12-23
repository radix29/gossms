package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/tuikittest"
)

func countTableListingRoutes(t *testing.T, kind NodeType) (*int, *int) {
	t.Helper()
	producer, fallback := new(int), new(int)
	primary, legacy := listingProviders[kind], listingLegacyChildren
	listingProviders[kind] = func(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (listingRecords, error) {
		*producer++
		return primary(ctx, sc, data)
	}
	listingLegacyChildren = func(a *App, ctx context.Context, node *explorerNode) []*explorerNode {
		*fallback++
		return legacy(a, ctx, node)
	}
	t.Cleanup(func() {
		listingProviders[kind], listingLegacyChildren = primary, legacy
	})
	return producer, fallback
}

func sharedTableApp(t *testing.T, sc *dbconn.ServerConn, kind NodeType) (*App, *explorerNode) {
	t.Helper()
	a := newTestApp()
	root := a.explorer.AddRoot("server", sc)
	root.Expanded = true
	node := &explorerNode{label: nodeTypeName(kind), data: nodeData{Type: kind, DBName: "appdb", conn: sc}}
	a.explorer.SetChildren(root, []*explorerNode{node})
	a.detailBrowser = a.newDetailBrowser()
	t.Cleanup(a.detailBrowser.Close)
	return a, node
}

func TestTablesSharedColdAndCachedListing(t *testing.T) {
	for _, first := range []string{"together", "details"} {
		t.Run(first, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				producers, fallbacks := countTableListingRoutes(t, NodeTables)
				sc, inst := newGConn(t, treeFamilyDatabaseRow(),
					tablesPresenceResp(false, false, true, true),
					tablesListResp(tableRow(1, "dbo", "Orders")),
					fakeResponse{match: "SUM(p.rows)", cols: 2, rows: [][]driver.Value{{int64(1), int64(123)}}},
					fakeResponse{match: "AS reserved_kb", cols: 7})
				a := newTestApp()
				root := a.explorer.AddRoot("server", sc)
				root.Expanded = true
				node := &explorerNode{label: "Tables", data: nodeData{Type: NodeTables, DBName: "appdb", conn: sc}}
				a.explorer.SetChildren(root, []*explorerNode{node})
				a.detailBrowser = a.newDetailBrowser()
				t.Cleanup(a.detailBrowser.Close)
				browser := a.detailBrowser
				browser.ShowNodeDetails(a, node)
				if first == "details" {
					drainUntil(t, a, func() bool { return browser.cache[node] != nil }, "Details")
				}
				a.loadChildren(node)
				drainUntil(t, a, func() bool { return node.Loaded && browser.run.Idle() }, "shared listing")
				if *producers != 1 || *fallbacks != 0 || len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")) != 1 {
					t.Fatalf("P/F/L=%d/%d/%d, want 1/0/1", *producers, *fallbacks, len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")))
				}

				if len(node.Children) != 5 || node.Children[4].data.Name != "Orders" {
					t.Fatalf("tree lost family shape: %#v", node.Children)
				}
				browser.SetBounds(0, 0, 90, 12)
				screen := tuikittest.NewScreen(90, 12)
				browser.Draw(screen)
				if _, _, found := screen.Find("dbo.Orders"); !found {
					t.Fatal(screen.Snapshot())
				}
				browser.ShowNodeDetails(a, nil)
				browser.ShowNodeDetails(a, node)
				a.loadChildren(node)
				synctest.Wait()
				a.drainPending()
				if len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")) != 1 {
					t.Fatal("cached revisit issued another listing")
				}
			})
		})
	}
}

func TestTablesSharedRawBeforeAggregatesAndSupersede(t *testing.T) {
	for _, action := range []string{"same", "other", "close"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				producers, fallbacks := countTableListingRoutes(t, NodeGraphTables)
				gate := make(chan struct{})
				t.Cleanup(func() { close(gate) })
				sc, inst := newGConn(t, treeFamilyDatabaseRow(),
					tablesListResp(tableRow(1, "dbo", "Orders", false, false, false, true)),
					fakeResponse{match: "SUM(p.rows)", cols: 2, block: gate},
					fakeResponse{match: "AS reserved_kb", cols: 7})
				a, node := sharedTableApp(t, sc, NodeGraphTables)
				db := a.detailBrowser
				db.ShowNodeDetails(a, node)
				a.loadChildren(node)
				drainUntil(t, a, func() bool {
					return node.Loaded && len(db.base.rows) == 1
				}, "raw before aggregates")
				if db.cache[node] != nil || db.base.rows[0][1] != "…" {
					t.Fatal("blocked aggregate incorrectly finalized rich cache")
				}
				if node.Children[0].label != "dbo.Orders (node)" {
					t.Fatal("raw graph identity lost")
				}
				switch action {
				case "same":
					db.ShowNodeDetails(a, node)
					a.loadChildren(node)
					synctest.Wait()
					a.drainPending()
					if *producers != 1 || *fallbacks != 0 {
						t.Fatal("same-node reselect discarded current raw")
					}
				case "other":
					db.ShowNodeDetails(a, nil)
					if db.listing != nil || len(db.cache) != 0 {
						t.Fatal("different-node selection retained uncached raw")
					}
				case "close":
					db.Close()
					if !node.Loaded || len(a.listings.trees) != 0 {
						t.Fatal("browser close disturbed completed tree")
					}
				}
				if len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")) != 1 {
					t.Fatal("aggregate work caused duplicate listing")
				}
			})
		})
	}
}

func TestTablesSharedPendingDetailsSupersedeAndReexpand(t *testing.T) {
	for _, action := range []string{"supersede", "reexpand", "browser-close"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				producers, fallbacks := countTableListingRoutes(t, NodeTables)
				gate := make(chan struct{})
				response := tablesListResp(tableRow(1, "dbo", "Orders"))
				response.block = gate
				sc, inst := newGConn(t, treeFamilyDatabaseRow(), tablesPresenceResp(false, false, false, false),
					response, fakeResponse{match: "SUM(p.rows)", cols: 2},
					fakeResponse{match: "AS reserved_kb", cols: 7})
				a, node := sharedTableApp(t, sc, NodeTables)
				db := a.detailBrowser
				db.ShowNodeDetails(a, node)
				a.loadChildren(node)
				synctest.Wait()
				first := a.listings.trees[node].lease.job
				switch action {
				case "supersede":
					db.ShowNodeDetails(a, nil)
				case "reexpand":
					ctx := a.listings.trees[node].ctx
					a.loadChildren(node)
					if ctx.Err() == nil || a.listings.trees[node].lease.job != first {
						t.Fatal("re-expand failed exact lease handoff")
					}
				case "browser-close":
					db.Close()
				}
				if first.ctx.Err() != nil {
					t.Fatal("one consumer canceled a still-owned producer")
				}
				close(gate)
				drainUntil(t, a, func() bool { return node.Loaded }, "retained tree consumer")
				synctest.Wait()
				a.drainPending()
				if *producers != 1 || *fallbacks != 0 || len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")) != 1 {
					t.Fatalf("pending transfer P/F=%d/%d", *producers, *fallbacks)
				}
				if action != "reexpand" && db.cache[node] != nil {
					t.Fatal("superseded Details created a ghost cache")
				}
			})
		})
	}
}

func TestTablesSharedFamilyParity(t *testing.T) {
	for _, kind := range []NodeType{NodeTables, NodeSystemTables, NodeFileTables, NodeExternalTables, NodeGraphTables} {
		for _, platform := range []string{"native", "13", "azure", "fabric"} {
			t.Run(fmt.Sprintf("%v/%s", kind, platform), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					row := tableRow(7, "a.b", "Orders", kind == NodeSystemTables, kind == NodeFileTables, kind == NodeExternalTables, kind == NodeGraphTables)
					if kind == NodeTables && platform == "native" {
						row[6] = true // tableSelect's is_memory_optimized
					}
					response := tablesListResp(row)
					responses := []fakeResponse{treeFamilyDatabaseRow(), tablesPresenceResp(true, true, true, true), response}
					var sc *dbconn.ServerConn
					switch platform {
					case "13":
						if kind == NodeGraphTables {
							return // unsupported by the original SDK, no tree folder
						}
						sc, _ = newGConnAtVersion(t, "13.0.6300.2", responses...)
					case "azure":
						sc, _ = newGConnOnAzure(t, 5, responses...)
					case "fabric":
						if kind != NodeTables {
							return // no unsupported folders fabricated on Fabric
						}
						sc, _ = newGConnFabric(t, true, responses...)
					default:
						sc, _ = newGConn(t, responses...)
					}
					a, node := sharedTableApp(t, sc, kind)
					legacy := a.fetchChildren(t.Context(), node.snapshot())
					a.loadChildren(node)
					drainUntil(t, a, func() bool { return node.Loaded }, "primary parity")
					if len(legacy) != len(node.Children) {
						t.Fatalf("shape=%d want %d", len(node.Children), len(legacy))
					}
					for i, child := range node.Children {
						want := legacy[i]
						if child.label != want.label || child.data != want.data || child.ID() == 0 || want.ID() != 0 {
							t.Fatalf("child %d primary=%#v legacy=%#v", i, child, want)
						}
					}
					if len(a.detailBrowser.cache) != 0 || len(a.listings.jobs) != 0 {
						t.Fatal("tree-only completion became a completed cache/index")
					}
				})
			})
		}
	}
}

func TestTablesSharedScopeAndLocalFilter(t *testing.T) {
	sc, _ := newGConn(t)
	base := nodeData{Type: NodeTables, DBName: "appdb", Filter: nameFilter("Orders")}
	scope := captureListingScope(sc, base)
	copy := base
	copy.Filter = nameFilter("Orders")
	if !scope.equal(captureListingScope(sc, copy)) {
		t.Fatal("equal copied criteria must share")
	}
	for _, change := range []func(*nodeData){
		func(n *nodeData) { n.Type = NodeGraphTables },
		func(n *nodeData) { n.DBName = "APPDB" },
		func(n *nodeData) { n.TableName = "owner" },
		func(n *nodeData) { n.Schema = "dbo" },
		func(n *nodeData) { n.OnView = true },
		func(n *nodeData) { n.Filter = nameFilter("orders") },
		func(n *nodeData) { n.Filter.criteria[0].op = opNotContains },
	} {
		next := base
		next.Filter = nameFilter("Orders")
		change(&next)
		if scope.equal(captureListingScope(sc, next)) {
			t.Fatalf("different query reused scope: %#v", next)
		}
	}
	base.Filter.criteria[0].value = "changed"
	if scope.filter[0].value != "Orders" || scope.query.Filter.criteria[0].value != "Orders" {
		t.Fatal("scope borrowed mutable criteria")
	}
	if scope.equal(captureListingScope(&dbconn.ServerConn{}, copy)) {
		t.Fatal("connection identity was ignored")
	}
}

func TestTablesSharedPrimaryFailureFallback(t *testing.T) {
	for _, failure := range []string{"error", "incomplete", "panic"} {
		t.Run(failure, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				sc, _ := newGConn(t, treeFamilyDatabaseRow(), tablesListResp(tableRow(2, "dbo", "Fallback")))
				a, node := sharedTableApp(t, sc, NodeGraphTables)
				primary := listingProviders[NodeGraphTables]
				listingProviders[NodeGraphTables] = func(context.Context, *dbconn.ServerConn, nodeData) (listingRecords, error) {
					switch failure {
					case "error":
						return nil, errors.New("primary failed")
					case "panic":
						panic("producer panic")
					default:
						return nil, nil
					}
				}
				t.Cleanup(func() { listingProviders[NodeGraphTables] = primary })
				producers, fallbacks := countTableListingRoutes(t, NodeGraphTables)
				a.loadChildren(node)
				drainUntil(t, a, func() bool { return node.Loaded }, "fallback")
				if *producers != 1 || *fallbacks != 1 || node.Children[0].data.Name != "Fallback" {
					t.Fatalf("P/F=%d/%d children=%v", *producers, *fallbacks, node.Children)
				}
				if len(a.listings.trees) != 0 || len(a.listings.jobs) != 0 {
					t.Fatal("terminal fallback retained registration")
				}
			})
		})
	}
}

func TestTablesSharedDetailsRetriesProducerPanic(t *testing.T) {
	for _, mode := range []string{"flat", "grouped", "schema"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				sc, _ := newGConn(t, treeFamilyDatabaseRow(),
					tablesListResp(tableRow(1, "dbo", "Orders", false, false, false, true)),
					fakeResponse{match: "SUM(p.rows)", cols: 2},
					fakeResponse{match: "AS reserved_kb", cols: 7})
				a, folder := sharedTableApp(t, sc, NodeGraphTables)
				a.groupBySchema = mode != "flat"
				folder.Expanded = true
				a.loadChildren(folder)
				drainUntil(t, a, func() bool { return folder.Loaded }, "initial tree")
				node := folder
				if mode == "schema" {
					node = folder.groups[0]
				}
				primary := listingProviders[NodeGraphTables]
				var calls atomic.Int32
				listingProviders[NodeGraphTables] = func(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (listingRecords, error) {
					if calls.Add(1) == 1 {
						panic("transient producer panic")
					}
					return primary(ctx, sc, data)
				}
				t.Cleanup(func() { listingProviders[NodeGraphTables] = primary })
				db := a.detailBrowser
				db.ShowNodeDetails(a, node)
				drainUntil(t, a, db.run.Idle, "panicked Details")
				if db.cache[node] != nil {
					t.Fatal("producer panic was cached instead of allowing a retry")
				}
				db.ShowNodeDetails(a, nil)
				db.ShowNodeDetails(a, node)
				drainUntil(t, a, db.run.Idle, "reselected Details")
				want := "dbo.Orders (node)"
				if mode == "grouped" {
					want = "dbo"
				}
				if calls.Load() != 2 || len(db.base.rows) != 1 || db.base.rows[0][0] != want ||
					db.cache[node] == nil || db.cache[node].raw == nil {
					t.Fatalf("reselect did not retry and show real rows: calls=%d rows=%v", calls.Load(), db.base.rows)
				}
			})
		})
	}
}

func TestTablesSharedTreeTimeoutAndLateSDK(t *testing.T) {
	for _, treeLater := range []bool{false, true} {
		t.Run(fmt.Sprint(treeLater), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				sc, inst := newGConn(t, treeFamilyDatabaseRow(),
					tablesListResp(tableRow(1, "dbo", "Old")),
					fakeResponse{match: "SUM(p.rows)", cols: 2},
					fakeResponse{match: "AS reserved_kb", cols: 7})
				a, node := sharedTableApp(t, sc, NodeGraphTables)
				primary := listingProviders[NodeGraphTables]
				gate, entered := make(chan struct{}), make(chan struct{})
				listingProviders[NodeGraphTables] = func(ctx context.Context, sc *dbconn.ServerConn, n nodeData) (listingRecords, error) {
					records, err := primary(ctx, sc, n)
					close(entered)
					<-gate // emulate an SDK which ignores cancellation
					return records, err
				}
				t.Cleanup(func() { listingProviders[NodeGraphTables] = primary })
				producers, fallbacks := countTableListingRoutes(t, NodeGraphTables)
				a.detailBrowser.ShowNodeDetails(a, node)
				<-entered
				if treeLater {
					time.Sleep(10 * time.Second)
				}
				a.loadChildren(node)
				inst.Rescript([]fakeResponse{treeFamilyDatabaseRow(), tablesListResp(tableRow(2, "dbo", "Fresh"))})
				time.Sleep(21 * time.Second)
				synctest.Wait()
				a.drainPending()
				synctest.Wait()
				a.drainPending()
				if !treeLater {
					time.Sleep(10 * time.Second)
				}
				drainUntil(t, a, func() bool { return node.Loaded }, "deadline without SDK drain")
				if treeLater {
					if *fallbacks != 1 || node.Children[0].data.Name != "Fresh" {
						t.Fatal("producer timeout did not use remaining tree budget")
					}
				} else if *fallbacks != 0 || node.Children[0].data.Type != NodeError {
					t.Fatal("expired tree dispatched fallback or retained Loading")
				}
				if *producers != 1 {
					t.Fatal("deadline restarted primary")
				}
				before := slices.Clone(node.Children)
				close(gate)
				synctest.Wait()
				a.drainPending()
				if !slices.Equal(before, node.Children) || a.detailBrowser.cache[node] != nil {
					t.Fatal("late success replaced deadline/fallback or created cache")
				}
			})
		})
	}
}

func TestTablesSharedShutdownWithoutDrain(t *testing.T) {
	for _, action := range []string{"quit", "disconnect"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				sc, _ := newGConn(t, treeFamilyDatabaseRow(), tablesListResp(tableRow(1, "dbo", "Late")))
				a, node := sharedTableApp(t, sc, NodeGraphTables)
				gate, entered := make(chan struct{}), make(chan struct{})
				primary := listingProviders[NodeGraphTables]
				listingProviders[NodeGraphTables] = func(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (listingRecords, error) {
					result, err := primary(ctx, sc, data)
					close(entered)
					<-gate
					return result, err
				}
				t.Cleanup(func() { listingProviders[NodeGraphTables] = primary })
				a.detailBrowser.ShowNodeDetails(a, node)
				a.loadChildren(node)
				<-entered
				job := a.listings.trees[node].lease.job
				if action == "quit" {
					a.quit()
				} else {
					a.disconnect(sc)
				}
				if len(a.listings.jobs) != 0 || len(a.listings.trees) != 0 || job.ctx.Err() == nil {
					t.Fatal("shutdown required UI drain")
				}
				close(gate)
				synctest.Wait()
				// Poster.Close still permits queued callbacks and later Drain.
				a.drainPending()
				if len(a.listings.jobs) != 0 || len(a.listings.trees) != 0 || len(a.detailBrowser.cache) != 0 || node.Loaded {
					t.Fatal("late callback resurrected closed ownership")
				}
			})
		})
	}
}

func TestTablesSharedPresenceFailureNeverPublishesRaw(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		presence := tablesPresenceResp(false, false, false, false)
		presence.err = errors.New("presence refused")
		sc, inst := newGConn(t, treeFamilyDatabaseRow(), tablesListResp(tableRow(1, "dbo", "Orders")), presence)
		a, node := sharedTableApp(t, sc, NodeTables)
		a.detailBrowser.ShowNodeDetails(a, node)
		drainUntil(t, a, a.detailBrowser.run.Idle, "incomplete parent")
		if a.detailBrowser.listing != nil || len(inst.Reads("SUM(p.rows)")) != 0 {
			t.Fatal("partial parent was certified or aggregates dispatched")
		}
	})
}

func TestTablesSharedActualGatewayLegacyDefault(t *testing.T) {
	for kind := range childLoaders {
		switch kind {
		case NodeTables, NodeSystemTables, NodeFileTables, NodeExternalTables, NodeGraphTables,
			NodeViews, NodeSystemViews, NodeStoredProcedures, NodeSystemProcedures,
			NodeFunctions, NodeSystemFunctions, NodeExternalFunctions, NodeDatabases, NodeUsers:
			if listingProviderFor(kind) == nil {
				t.Fatalf("missing listing provider %v", kind)
			}
		default:
			if listingProviderFor(kind) != nil {
				t.Fatalf("unverified provider enabled: %v", kind)
			}
		}
	}
	synctest.Test(t, func(t *testing.T) {
		sc, _ := newGConn(t)
		a, node := sharedTableApp(t, sc, NodeTable)
		legacy, calls := listingLegacyChildren, 0
		listingLegacyChildren = func(a *App, ctx context.Context, snap *explorerNode) []*explorerNode {
			calls++
			return legacy(a, ctx, snap)
		}
		t.Cleanup(func() { listingLegacyChildren = legacy })
		a.loadChildren(node)
		drainUntil(t, a, func() bool { return node.Loaded }, "legacy static host")
		if calls != 1 || len(node.Children) == 0 || len(a.listings.jobs) != 0 {
			t.Fatal("legacy default bypassed the gateway or created a producer")
		}
	})
}

func TestTablesSharedGroupProjectionKeepsParentAndTreeIdentity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, treeFamilyDatabaseRow(), tablesPresenceResp(false, false, false, false),
			tablesListResp(tableRow(1, "dbo", "One"), tableRow(2, "sales", "Two")),
			fakeResponse{match: "SUM(p.rows)", cols: 2},
			fakeResponse{match: "AS reserved_kb", cols: 7})
		a, node := sharedTableApp(t, sc, NodeTables)
		db := a.detailBrowser
		db.ShowNodeDetails(a, node)
		a.loadChildren(node)
		drainUntil(t, a, func() bool { return node.Loaded && db.run.Idle() }, "flat source")
		objects := slices.Clone(node.flat)
		one := objects[len(objects)-2]
		one.Expanded = true
		columns := &explorerNode{label: "Columns", data: nodeData{Type: NodeColumns, DBName: "appdb", Schema: "dbo", Name: "One", conn: sc}}
		a.explorer.SetChildren(one, []*explorerNode{columns})
		id := one.ID()
		a.toggleGroupBySchema()
		drainUntil(t, a, db.run.Idle, "group projection")
		if len(node.groups) != 2 || one.ID() != id || !one.Loaded || one.Children[0] != columns {
			t.Fatal("group toggle rematerialized object subtree")
		}
		group := node.groups[0]
		db.ShowNodeDetails(a, group)
		drainUntil(t, a, db.run.Idle, "schema subset")
		if len(db.base.rows) != 1 || !strings.Contains(db.base.rows[0][0], "One") {
			t.Fatal("schema projection contains sibling schema")
		}
		db.ShowNodeDetails(a, node.groups[1])
		drainUntil(t, a, db.run.Idle, "sibling schema")
		if len(db.base.rows) != 1 || !strings.Contains(db.base.rows[0][0], "Two") {
			t.Fatal("schema projection destructively narrowed shared records")
		}
		db.ShowNodeDetails(a, node)
		a.toggleGroupBySchema()
		drainUntil(t, a, db.run.Idle, "flat projection")
		if len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")) != 1 || one.ID() != id || one.Children[0] != columns {
			t.Fatalf("projection toggle listing=%d ID=%v/%v subtree=%v", len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")), one.ID(), id, one.Children[0] == columns)
		}
		var found *explorerNode
		a.explorer.drillInto(node, func(child *explorerNode) bool { return child == one },
			func(child *explorerNode) { found = child })
		if found != one || one.Retired() || one.ID() != id || !one.Loaded || one.Children[0] != columns {
			t.Fatal("first drill after projection toggle discarded the preserved object subtree")
		}
	})
}
