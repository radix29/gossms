package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	dbconn "github.com/radix29/gossms/internal/db"
)

type blockedListingMaterialization struct {
	listingRecords
	entered chan struct{}
	release chan struct{}
}

func (r blockedListingMaterialization) children() []*explorerNode {
	close(r.entered)
	<-r.release
	return r.listingRecords.children()
}

func TestTablesSharedInvalidationRejectsMaterializingRaw(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, treeFamilyDatabaseRow(), tablesListResp(tableRow(1, "dbo", "Old")))
		a, node := sharedTableApp(t, sc, NodeGraphTables)
		node.Expanded = true
		primary := listingProviders[NodeGraphTables]
		entered, release := make(chan struct{}), make(chan struct{})
		calls := 0
		listingProviders[NodeGraphTables] = func(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (listingRecords, error) {
			records, err := primary(ctx, sc, data)
			calls++
			if calls == 1 {
				return blockedListingMaterialization{records, entered, release}, err
			}
			return records, err
		}
		t.Cleanup(func() { listingProviders[NodeGraphTables] = primary })
		a.loadChildren(node)
		drainUntil(t, a, func() bool {
			select {
			case <-entered:
				return true
			default:
				return false
			}
		}, "raw materialization to start")
		old := a.listings.trees[node]
		inst.Rescript([]fakeResponse{treeFamilyDatabaseRow(), tablesListResp(tableRow(2, "dbo", "Fresh"))})
		a.explorer.Reload(node)
		drainUntil(t, a, func() bool { return node.Loaded }, "fresh generation")
		if old.ctx.Err() == nil || node.Children[0].data.Name != "Fresh" {
			t.Fatal("data refresh reused materializing old source")
		}
		fresh := node.Children[0]
		close(release)
		synctest.Wait()
		a.drainPending()
		if node.Children[0] != fresh || calls != 2 {
			t.Fatal("stale materialization replaced fresh generation")
		}
	})
}

func TestTablesSharedQueuedOldResultBeforeFilterRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, treeFamilyDatabaseRow(), tablesListResp(tableRow(1, "dbo", "Old")))
		a, node := sharedTableApp(t, sc, NodeGraphTables)
		node.Expanded = true
		node.data.Filter = nameFilter("Old")
		a.loadChildren(node)
		synctest.Wait() // producer's old publication is now actually queued
		old := a.listings.trees[node]
		if a.wake.Pending() == 0 {
			t.Fatal("fixture did not queue the old result")
		}
		inst.Rescript([]fakeResponse{treeFamilyDatabaseRow(), tablesListResp(tableRow(2, "dbo", "Fresh"))})
		a.applyNodeFilter(node, nameFilter("Fresh"))
		if !old.lease.source.retired || old.ctx.Err() == nil {
			t.Fatal("filter overwrite hid the old captured source")
		}
		drainUntil(t, a, func() bool { return node.Loaded }, "new filter")
		if len(node.Children) != 1 || node.Children[0].data.Name != "Fresh" ||
			len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")) != 2 {
			t.Fatal("old queued callback contaminated new filter")
		}
	})
}

func TestTablesSharedFallbackRetiredWhileSDKIgnoresCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, _ := newGConn(t, treeFamilyDatabaseRow(), tablesListResp(tableRow(2, "dbo", "Fresh")))
		a, node := sharedTableApp(t, sc, NodeGraphTables)
		node.Expanded = true
		primary, legacy := listingProviders[NodeGraphTables], listingLegacyChildren
		listingProviders[NodeGraphTables] = func(context.Context, *dbconn.ServerConn, nodeData) (listingRecords, error) {
			return nil, errors.New("primary unavailable")
		}
		entered, release := make(chan struct{}), make(chan struct{})
		var oldCtx context.Context
		listingLegacyChildren = func(a *App, ctx context.Context, snap *explorerNode) []*explorerNode {
			if oldCtx == nil {
				oldCtx = ctx
				close(entered)
				<-release
				return []*explorerNode{{label: "Old", data: nodeData{Type: NodeTable, Name: "Old"}}}
			}
			return legacy(a, ctx, snap)
		}
		t.Cleanup(func() { listingProviders[NodeGraphTables], listingLegacyChildren = primary, legacy })
		a.loadChildren(node)
		drainUntil(t, a, func() bool {
			select {
			case <-entered:
				return true
			default:
				return false
			}
		}, "fallback to start")
		a.explorer.Reload(node)
		drainUntil(t, a, func() bool { return node.Loaded }, "replacement fallback")
		if oldCtx.Err() == nil || node.Children[0].data.Name != "Fresh" {
			t.Fatal("retired fallback retained its context or installed old data")
		}
		close(release)
		synctest.Wait()
		a.drainPending()
		if node.Children[0].data.Name != "Fresh" {
			t.Fatal("late old fallback replaced fresh result")
		}
	})
}

func TestTablesSharedWholeBatchDropsBeforeAcquire(t *testing.T) {
	for _, withBrowser := range []bool{false, true} {
		t.Run(fmt.Sprint(withBrowser), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				sc, inst := newGConn(t, treeFamilyDatabaseRow(), tablesListResp(tableRow(1, "dbo", "Old")),
					fakeResponse{match: "SUM(p.rows)", cols: 2},
					fakeResponse{match: "AS reserved_kb", cols: 7})
				a, node := sharedTableApp(t, sc, NodeGraphTables)
				node.Expanded = true
				db := a.detailBrowser
				if withBrowser {
					db.ShowNodeDetails(a, node)
				} else {
					a.detailBrowser = nil
				}
				a.loadChildren(node)
				drainUntil(t, a, func() bool { return node.Loaded && (!withBrowser || db.run.Idle()) }, "first generation")
				before := len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)"))
				events := []string{}
				primary := listingProviders[NodeGraphTables]
				listingProviders[NodeGraphTables] = func(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (listingRecords, error) {
					events = append(events, "acquire")
					return primary(ctx, sc, data)
				}
				t.Cleanup(func() { listingProviders[NodeGraphTables] = primary })
				inst.Rescript([]fakeResponse{treeFamilyDatabaseRow(), tablesListResp(tableRow(2, "dbo", "Fresh")),
					{match: "SUM(p.rows)", cols: 2}, {match: "AS reserved_kb", cols: 7}})
				db.batchInvalidations(a, func() {
					if !a.explorer.ReloadFolders(sc, sameNodeAs(node)) {
						t.Fatal("ReloadFolders changed its immediate hit contract")
					}
					if a.explorer.ReloadFolders(sc, folderOf("missing", NodeTables)) {
						t.Fatal("ReloadFolders reported a miss as a hit")
					}
					events = append(events, "drop1")
					db.batchInvalidations(a, func() {
						db.Invalidate(a, node)
						a.explorer.Reload(node)
						events = append(events, "drop2")
					})
					if len(a.listings.trees) != 0 || len(a.listings.jobs) != 0 {
						t.Fatal("nested batch acquired before all drops")
					}
				})
				drainUntil(t, a, func() bool { return node.Loaded && (!withBrowser || db.run.Idle()) }, "one fresh generation")
				if !slices.Equal(events, []string{"drop1", "drop2", "acquire"}) ||
					len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")) != before+1 ||
					node.Children[0].data.Name != "Fresh" {
					t.Fatalf("batch order/read count lost: %v", events)
				}
			})
		})
	}
}

func TestTablesSharedGroupPendingHandoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		response := tablesListResp(tableRow(1, "dbo", "One"), tableRow(2, "sales", "Two"))
		response.block = gate
		sc, inst := newGConn(t, treeFamilyDatabaseRow(), response,
			fakeResponse{match: "SUM(p.rows)", cols: 2},
			fakeResponse{match: "AS reserved_kb", cols: 7})
		a, node := sharedTableApp(t, sc, NodeGraphTables)
		a.groupBySchema = true
		node.Expanded = true
		a.explorer.SetChildren(node, []*explorerNode{
			{label: "dbo.One", data: nodeData{Type: NodeTable, DBName: "appdb", Schema: "dbo", Name: "One", conn: sc}},
			{label: "sales.Two", data: nodeData{Type: NodeTable, DBName: "appdb", Schema: "sales", Name: "Two", conn: sc}},
		})
		group := node.groups[0]
		a.explorer.tree.Select(group)
		synctest.Wait()
		job := a.detailBrowser.listing.job
		a.toggleGroupBySchema()
		if !group.Retired() || job.ctx.Err() != nil {
			t.Fatal("retiring schema projection canceled canonical pending source")
		}
		close(gate)
		drainUntil(t, a, a.detailBrowser.run.Idle, "canonical projection handoff")
		if len(a.detailBrowser.base.rows) != 2 || len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")) != 1 {
			t.Fatal("group toggle lost pending parent list")
		}
	})
}

func TestTablesSharedReadySuccessBeatsCleanupCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		producers, fallbacks := countTableListingRoutes(t, NodeGraphTables)
		sc, _ := newGConn(t, treeFamilyDatabaseRow(), tablesListResp(tableRow(1, "dbo", "Committed")))
		a, node := sharedTableApp(t, sc, NodeGraphTables)
		a.loadChildren(node)
		synctest.Wait()
		job := a.listings.trees[node].lease.job
		select {
		case <-job.done:
		default:
			t.Fatal("fixture did not commit producer outcome")
		}
		if job.ctx.Err() == nil || job.outcome.raw == nil {
			t.Fatal("fixture lacks committed success plus cleanup cancel")
		}
		drainUntil(t, a, func() bool { return node.Loaded }, "committed outcome")
		if *producers != 1 || *fallbacks != 0 || node.Children[0].data.Name != "Committed" {
			t.Fatal("cleanup cancel defeated committed outcome")
		}
	})
}

func TestTablesSharedCanceledProducerIsNotJoinable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, treeFamilyDatabaseRow(), tablesListResp(tableRow(1, "dbo", "Old")),
			fakeResponse{match: "SUM(p.rows)", cols: 2},
			fakeResponse{match: "AS reserved_kb", cols: 7})
		a, node := sharedTableApp(t, sc, NodeGraphTables)
		primary := listingProviders[NodeGraphTables]
		gate, entered := make(chan struct{}), make(chan struct{})
		calls := 0
		listingProviders[NodeGraphTables] = func(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (listingRecords, error) {
			records, err := primary(ctx, sc, data)
			calls++
			if calls == 1 {
				close(entered)
				<-gate
			}
			return records, err
		}
		t.Cleanup(func() { listingProviders[NodeGraphTables] = primary })
		db := a.detailBrowser
		db.ShowNodeDetails(a, node)
		<-entered
		old := db.listing.job
		db.ShowNodeDetails(a, nil)
		if old.ctx.Err() == nil || len(a.listings.jobs) != 0 {
			t.Fatal("zero-owner producer stayed registered")
		}
		inst.Rescript([]fakeResponse{treeFamilyDatabaseRow(), tablesListResp(tableRow(2, "dbo", "Fresh")),
			{match: "SUM(p.rows)", cols: 2}, {match: "AS reserved_kb", cols: 7}})
		db.ShowNodeDetails(a, node)
		drainUntil(t, a, db.run.Idle, "new producer")
		if calls != 2 || db.base.rows[0][0] != "dbo.Fresh" {
			t.Fatal("new acquire joined canceled draining producer")
		}
		close(gate)
		synctest.Wait()
		a.drainPending()
		if db.base.rows[0][0] != "dbo.Fresh" {
			t.Fatal("late canceled producer polluted new cache")
		}
	})
}

func TestTablesSharedRichOnlyAndCopyOnWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, treeFamilyDatabaseRow(), tablesListResp(tableRow(1, "dbo", "Orders")),
			fakeResponse{match: "SUM(p.rows)", cols: 2},
			fakeResponse{match: "AS reserved_kb", cols: 7})
		a, node := sharedTableApp(t, sc, NodeGraphTables)
		db := a.detailBrowser
		db.ShowNodeDetails(a, node)
		drainUntil(t, a, db.run.Idle, "initial rich data")
		original := db.cache[node]
		alias := &explorerNode{data: node.data}
		db.cache[alias] = original
		db.ShowNodeDetails(a, nil)
		db.invalidateProjection(a, func(n *explorerNode) bool { return n == node })
		if db.cache[node] == original || !db.cache[node].rawOnly || original.rawOnly || db.cache[alias] != original {
			t.Fatal("projection invalidation mutated shared rich wrapper")
		}
		db.ShowNodeDetails(a, node)
		drainUntil(t, a, db.run.Idle, "raw-only reprojected")
		if len(db.base.rows) != 1 || len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")) != 1 ||
			len(inst.Reads("SUM(p.rows)")) != 2 {
			t.Fatal("raw-only slot was rendered as rich or re-read listing")
		}
		a.staleObjectSummary(sc, nodeData{Type: NodeIndex, DBName: "appdb", Schema: "dbo", TableName: "Orders"})
		drainUntil(t, a, db.run.Idle, "summary-only reprojected")
		if len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")) != 1 {
			t.Fatal("summary-only invalidation retired valid listing")
		}
	})
}

func TestTablesSharedAggregatesUseRemainingRequestBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		response := tablesListResp(tableRow(1, "dbo", "Orders"))
		response.block = gate
		countGate := make(chan struct{})
		defer close(countGate)
		sc, _ := newGConn(t, treeFamilyDatabaseRow(), response,
			fakeResponse{match: "SUM(p.rows)", cols: 2, block: countGate},
			fakeResponse{match: "AS reserved_kb", cols: 7})
		a, node := sharedTableApp(t, sc, NodeGraphTables)
		a.detailBrowser.ShowNodeDetails(a, node)
		synctest.Wait()
		time.Sleep(29 * time.Second)
		close(gate)
		synctest.Wait()
		a.drainPending()
		time.Sleep(2 * time.Second)
		drainUntil(t, a, a.detailBrowser.run.Idle, "remaining aggregate budget")
		if a.detailBrowser.cache[node] != nil || len(a.detailBrowser.base.rows) != 1 ||
			a.detailBrowser.base.rows[0][1] != "N/A" || a.detailBrowser.listing.raw == nil {
			t.Fatal("aggregate deadline restarted or discarded valid raw")
		}
	})
}

func TestTablesSharedSavedBatchesWholeRefreshOperation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		producers, fallbacks := countTableListingRoutes(t, NodeGraphTables)
		sc, inst := newGConn(t, treeFamilyDatabaseRow(), tablesListResp(tableRow(1, "dbo", "Old")),
			fakeResponse{match: "SUM(p.rows)", cols: 2},
			fakeResponse{match: "AS reserved_kb", cols: 7})
		a, folder := sharedTableApp(t, sc, NodeGraphTables)
		folder.Expanded = true
		db := a.detailBrowser
		db.ShowNodeDetails(a, folder)
		a.loadChildren(folder)
		drainUntil(t, a, func() bool { return folder.Loaded && db.run.Idle() }, "initial table listing")
		d := NewPropDialog(a)
		d.detailNode, d.sc, d.database = folder.Children[0], sc, "appdb"
		d.onSaved = func() {
			a.explorer.ReloadFolders(sc, sameNodeAs(folder))
			db.InvalidateWhere(a, func(n *explorerNode) bool { return n == folder })
		}
		inst.Rescript([]fakeResponse{treeFamilyDatabaseRow(), tablesListResp(tableRow(2, "dbo", "Fresh")),
			{match: "SUM(p.rows)", cols: 2}, {match: "AS reserved_kb", cols: 7}})
		d.saved()
		drainUntil(t, a, func() bool { return folder.Loaded && db.run.Idle() }, "saved refresh")
		if *producers != 2 || *fallbacks != 0 || folder.Children[0].data.Name != "Fresh" ||
			db.base.rows[0][0] != "dbo.Fresh" {
			t.Fatalf("whole saved operation P/F=%d/%d did not drop before acquiring", *producers, *fallbacks)
		}
	})
}

func TestTablesSharedEmptyAndFailedFallback(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(fmt.Sprint(empty), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				response := tablesListResp()
				if !empty {
					response.err = errors.New("catalog unavailable")
				}
				sc, _ := newGConn(t, treeFamilyDatabaseRow(), response,
					fakeResponse{match: "SUM(p.rows)", cols: 2},
					fakeResponse{match: "AS reserved_kb", cols: 7})
				a, node := sharedTableApp(t, sc, NodeGraphTables)
				producers, fallbacks := countTableListingRoutes(t, NodeGraphTables)
				a.loadChildren(node)
				drainUntil(t, a, func() bool { return node.Loaded }, "empty/error listing")
				if empty {
					if *producers != 1 || *fallbacks != 0 || len(node.Children) != 0 {
						t.Fatal("complete empty was mistaken for unsupported")
					}
				} else if *producers != 1 || *fallbacks != 1 || len(node.Children) != 1 || node.Children[0].data.Type != NodeError {
					t.Fatal("failed fallback did not finish once with standard error")
				}
			})
		})
	}
}

func TestTablesSharedRejectedPushdownStaysExactScope(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, treeFamilyDatabaseRow(),
			tablesListResp(tableRow(1, "dbo", "Orders "), tableRow(2, "sales", "Other")),
			fakeResponse{match: "SUM(p.rows)", cols: 2},
			fakeResponse{match: "AS reserved_kb", cols: 7})
		a, node := sharedTableApp(t, sc, NodeGraphTables)
		// The local matcher deliberately falls back to Contains, while the
		// pushdown rejects this operator; equal contents still define scope.
		node.data.Filter = &nodeFilter{criteria: []filterCriterion{{prop: nameProp(), op: opOn, value: "Orders"}}}
		if !serverFilter(node.data.Filter).Empty() {
			t.Fatal("fixture did not refuse pushdown")
		}
		db := a.detailBrowser
		db.ShowNodeDetails(a, node)
		a.loadChildren(node)
		drainUntil(t, a, func() bool { return node.Loaded && db.run.Idle() }, "local filter")
		if len(node.Children) != 1 || node.Children[0].data.Name != "Orders " {
			t.Fatal("primary skipped the local filter")
		}
		twin := &explorerNode{data: node.data}
		twin.data.Filter = &nodeFilter{criteria: slices.Clone(node.data.Filter.criteria)}
		a.loadChildren(twin)
		drainUntil(t, a, func() bool { return twin.Loaded }, "equal copied filter")
		if len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")) != 1 {
			t.Fatal("copied equal criteria did not share")
		}
		different := &explorerNode{data: node.data}
		different.data.Filter = nameFilter("Orders")
		a.loadChildren(different)
		drainUntil(t, a, func() bool { return different.Loaded }, "different equivalent-result filter")
		if len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")) != 2 {
			t.Fatal("different criteria reused raw based on coincidentally equal contents")
		}
	})
}

func TestTablesSharedInvalidateWhereRestartsPendingTree(t *testing.T) {
	for _, withBrowser := range []bool{false, true} {
		t.Run(fmt.Sprint(withBrowser), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gate := make(chan struct{})
				defer close(gate)
				old := tablesListResp(tableRow(1, "dbo", "Old"))
				old.block = gate
				sc, inst := newGConn(t, treeFamilyDatabaseRow(), old)
				a, node := sharedTableApp(t, sc, NodeGraphTables)
				node.Expanded = true
				if !withBrowser {
					a.detailBrowser = nil
				}
				a.loadChildren(node)
				synctest.Wait()
				first := a.listings.trees[node]
				inst.Rescript([]fakeResponse{treeFamilyDatabaseRow(), tablesListResp(tableRow(2, "dbo", "Fresh"))})
				a.detailBrowser.InvalidateWhere(a, func(n *explorerNode) bool { return n == node })
				drainUntil(t, a, func() bool { return node.Loaded }, "invalidated pending tree")
				if first.ctx.Err() == nil || len(node.Children) != 1 || node.Children[0].data.Name != "Fresh" {
					t.Fatal("data invalidation abandoned the pending tree without a replacement")
				}
			})
		})
	}
}

func TestTablesSharedCanonicalPointerInvalidatesCurrentGroup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, treeFamilyDatabaseRow(), tablesListResp(tableRow(1, "dbo", "Old")),
			fakeResponse{match: "SUM(p.rows)", cols: 2},
			fakeResponse{match: "AS reserved_kb", cols: 7})
		a, folder := sharedTableApp(t, sc, NodeGraphTables)
		a.groupBySchema = true
		folder.Expanded = true
		a.loadChildren(folder)
		drainUntil(t, a, func() bool { return folder.Loaded }, "schema groups")
		group := folder.groups[0]
		a.explorer.tree.Select(group)
		drainUntil(t, a, a.detailBrowser.run.Idle, "group Details")
		inst.Rescript([]fakeResponse{treeFamilyDatabaseRow(), tablesListResp(tableRow(2, "dbo", "Fresh")),
			{match: "SUM(p.rows)", cols: 2}, {match: "AS reserved_kb", cols: 7}})
		a.detailBrowser.InvalidateWhere(a, func(n *explorerNode) bool { return n == folder })
		drainUntil(t, a, a.detailBrowser.run.Idle, "canonical pointer invalidation")
		if len(a.detailBrowser.base.rows) != 1 || a.detailBrowser.base.rows[0][0] != "dbo.Fresh" {
			t.Fatal("pointer predicate retired source but left its current group stale/loading")
		}
	})
}

func TestTablesSharedDetailsRefreshDrillsNewObjectFromRaw(t *testing.T) {
	for _, kind := range []NodeType{NodeTables, NodeSystemTables, NodeFileTables, NodeExternalTables, NodeGraphTables} {
		t.Run(nodeTypeName(kind), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				responses := []fakeResponse{
					treeFamilyDatabaseRow(), tablesPresenceResp(false, false, false, false),
					tablesListResp(tableRow(1, "sales", "Old")),
					{match: "SUM(p.rows)", cols: 2},
					{match: "AS reserved_kb", cols: 7},
				}
				sc, inst := newGConn(t, responses...)
				a, folder := sharedTableApp(t, sc, kind)
				folder.Expanded = true
				db := a.detailBrowser
				db.ShowNodeDetails(a, folder)
				a.loadChildren(folder)
				drainUntil(t, a, func() bool { return folder.Loaded && db.run.Idle() }, "old listing")
				old := folder.Children[len(folder.Children)-1]
				responses[2] = tablesListResp(tableRow(2, "sales", "Fresh"))
				inst.Rescript(responses)
				db.RefreshCurrent(a)
				drainUntil(t, a, db.run.Idle, "fresh Details only")
				raw := db.cache[folder].raw
				row := slices.IndexFunc(db.base.objs, func(data nodeData) bool { return data.Name == "Fresh" })
				if row < 0 || folder.Children[len(folder.Children)-1] != old {
					t.Fatal("fixture did not leave the old tree beside fresh Details")
				}
				var found *explorerNode
				a.explorer.drillInto(folder, db.drillMatch(row), func(child *explorerNode) { found = child })
				drainUntil(t, a, func() bool {
					return a.explorer.drill == nil && len(a.listings.trees) == 0
				}, "new Details row drill")
				if found == nil || found.data.Name != "Fresh" || !old.Retired() {
					t.Fatal("Details Refresh could not navigate its new object in the stale tree")
				}
				if db.cache[folder].raw != raw || len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")) != 2 {
					t.Fatal("drill discarded the fresh Details source or re-read its listing")
				}
				a.explorer.Reload(folder)
				drainUntil(t, a, func() bool { return folder.Loaded && db.run.Idle() }, "explicit F5")
				if folder.detailsStale {
					t.Fatal("completed explicit tree refresh still requires a redundant drill reload")
				}
			})
		})
	}
}

func TestTablesSharedClosedConnectionFinishesSurvivingTree(t *testing.T) {
	for _, kind := range []NodeType{NodeTables, NodeSystemTables, NodeFileTables, NodeExternalTables, NodeGraphTables} {
		for _, timing := range []string{"before-load", "before-publication"} {
			t.Run(fmt.Sprintf("%s/%s", nodeTypeName(kind), timing), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					sc, _ := newGConn(t, treeFamilyDatabaseRow(), tablesPresenceResp(false, false, false, false),
						tablesListResp(tableRow(1, "dbo", "Old")))
					producers, fallbacks := countTableListingRoutes(t, kind)
					a, folder := sharedTableApp(t, sc, kind)
					folder.Expanded = true
					if timing == "before-publication" {
						a.loadChildren(folder)
						synctest.Wait()
					}
					sc.Close()
					if timing == "before-load" {
						a.loadChildren(folder)
					}
					synctest.Wait()
					a.drainPending()
					synctest.Wait()
					a.drainPending()
					if !folder.Loaded || !folder.load.Idle() || len(folder.Children) != 1 ||
						folder.Children[0].data.Type != NodeError {
						t.Fatal("surviving closed-connection folder retained Loading instead of an error")
					}
					if len(a.listings.jobs) != 0 || len(a.listings.trees) != 0 {
						t.Fatal("closed connection retained listing registrations")
					}
					if timing == "before-load" && (*producers != 0 || *fallbacks != 0) {
						t.Fatal("closed connection dispatched a producer or fallback")
					}
				})
			})
		}
	}
}

func TestTablesSharedStorageWritePreservesExpandedTree(t *testing.T) {
	for _, kind := range []NodeType{NodeTables, NodeSystemTables, NodeFileTables, NodeExternalTables, NodeGraphTables} {
		for _, grouped := range []bool{false, true} {
			for _, action := range []string{"index-folder", "cached-index-folder", "index-row", "maintenance", "properties",
				"table-properties", "table-properties-apply", "row-table-properties", "table-permissions", "permissions-apply",
				"mixed-properties", "table-change", "mixed-sources"} {
				t.Run(fmt.Sprintf("%s/grouped=%t/%s", nodeTypeName(kind), grouped, action), func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						responses := []fakeResponse{
							treeFamilyDatabaseRow(), tablesPresenceResp(false, false, false, false),
							tablesListResp(tableRow(1, "dbo", "Orders", kind == NodeSystemTables,
								kind == NodeFileTables, kind == NodeExternalTables, kind == NodeGraphTables)),
							{match: "SUM(p.rows)", cols: 2, rows: [][]driver.Value{{int64(1), int64(7)}}},
							{match: "AS reserved_kb", cols: 7},
						}
						sc, inst := newGConn(t, responses...)
						a, folder := sharedTableApp(t, sc, kind)
						a.groupBySchema = grouped
						folder.Expanded = true
						a.loadChildren(folder)
						drainUntil(t, a, func() bool { return folder.Loaded }, "initial tree")
						target := folder
						if grouped {
							target = folder.groups[0]
						}
						owner := target.Children[len(target.Children)-1]
						owner.Expanded = true
						indexes := &explorerNode{label: "Indexes", Expanded: true, data: nodeData{
							Type: NodeIndexes, DBName: "appdb", Schema: "dbo", Name: "Orders", conn: sc,
						}}
						statistics := &explorerNode{label: "Statistics", data: nodeData{
							Type: NodeStatistics, DBName: "appdb", Schema: "dbo", Name: "Orders", conn: sc,
						}}
						index := &explorerNode{label: "IX", data: nodeData{
							Type: NodeIndex, DBName: "appdb", Schema: "dbo", TableName: "Orders", Name: "IX", conn: sc,
						}}
						a.explorer.SetChildren(owner, []*explorerNode{indexes, statistics})
						a.explorer.SetChildren(indexes, []*explorerNode{index})
						ownerID, indexID := owner.ID(), index.ID()
						db := a.detailBrowser
						db.ShowNodeDetails(a, target)
						drainUntil(t, a, db.run.Idle, "initial Details")
						raw := db.cache[target].raw
						db.cache[statistics] = &detailResult{rows: [][]string{{"old statistic"}}}
						listings := len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)"))
						aggregates := len(inst.Reads("SUM(p.rows)"))
						responses[3].rows = [][]driver.Value{{int64(1), int64(42)}}
						inst.Rescript(responses)
						if action == "cached-index-folder" {
							db.ShowNodeDetails(a, nil)
						}
						switch action {
						case "index-folder", "cached-index-folder":
							a.staleTableChildDetails(sc, false, indexes.data)
						case "index-row":
							a.staleTableChildDetails(sc, false, index.data)
						case "maintenance":
							a.staleMaintenanceDetails(sc, index.data, true)
						case "properties":
							dialog := &PropDialog{app: a, sc: sc, database: "appdb", detailNode: index}
							dialog.staleDetails()
						case "table-properties", "table-properties-apply", "row-table-properties", "table-permissions", "permissions-apply", "mixed-properties":
							titles := []string{"Extended Properties"}
							if action == "table-permissions" || action == "permissions-apply" || action == "mixed-properties" {
								titles = []string{"Permissions"}
								if action == "mixed-properties" {
									titles = append(titles, "Extended Properties")
								}
							}
							var pages []propPage
							applies := make(map[int]propApply)
							for _, page := range tablePropPages(sc, "appdb", "dbo", "Orders") {
								if slices.Contains(titles, page.title) {
									applies[len(pages)] = func(context.Context) error { return nil }
									pages = append(pages, page)
								}
							}
							if len(pages) != len(titles) {
								t.Fatal("fixture did not find the real Table Properties pages")
							}
							dialog := newSheetDialog(t, pages, applies, nil)
							dialog.OnLoadPage = func(page, seq int) {
								form, row := dirtyForm(t, "saved")
								row.SetValue(row.Value())
								dialog.SetPageForm(page, seq, form)
							}
							dialog.app, dialog.sc, dialog.database = a, sc, "appdb"
							dialog.detailNode, dialog.ctx = owner, t.Context()
							if action == "row-table-properties" {
								dialog.detailNode = target
							}
							runAndWait(t, dialog, func() {
								dialog.runApply(action != "table-properties-apply" && action != "permissions-apply")
							})
							if dialog.keepsListings {
								t.Fatal("apply completion leaked its listing classification")
							}
						case "table-change":
							a.staleTableChildDetails(sc, true, owner.data)
						case "mixed-sources":
							a.staleTableChildDetails(sc, true, index.data, owner.data)
						}
						if action == "cached-index-folder" {
							cached := db.cache[target]
							if cached == nil || !cached.rawOnly || cached.raw != raw ||
								len(inst.Reads("SUM(p.rows)")) != aggregates {
								t.Fatal("inactive parent lost its raw-only cache or refetched while hidden")
							}
							db.ShowNodeDetails(a, target)
						}
						drainUntil(t, a, db.run.Idle, "post-write Details")
						if action == "table-change" || action == "mixed-sources" ||
							action == "table-permissions" || action == "permissions-apply" || action == "mixed-properties" {
							if !folder.detailsStale || !raw.source.retired ||
								len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")) != listings+1 {
								t.Fatal("real table catalog change lost its data invalidation")
							}
							return
						}
						if action != "row-table-properties" && db.cache[statistics] != nil {
							t.Fatal("changed child catalog kept its cached rows")
						}
						if folder.detailsStale || raw.source.retired {
							t.Error("storage-only write invalidated the table listing")
						}
						row := slices.IndexFunc(db.base.objs, func(data nodeData) bool { return data.Name == "Orders" })
						if row < 0 {
							t.Fatal("storage refresh lost the table row")
						}
						if len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")) != listings ||
							len(inst.Reads("SUM(p.rows)")) != aggregates+1 || db.base.rows[row][1] != "42" {
							t.Errorf("storage refresh did not retain raw and refresh aggregates: rows=%v", db.base.rows)
						}
						var found *explorerNode
						a.explorer.drillInto(target, db.drillMatch(row), func(child *explorerNode) { found = child })
						drainUntil(t, a, func() bool {
							return a.explorer.drill == nil && len(a.listings.trees) == 0
						}, "post-write drill")
						if found != owner || owner.Retired() || owner.ID() != ownerID || !owner.Expanded ||
							!owner.Loaded || len(owner.Children) != 2 || owner.Children[0] != indexes ||
							!indexes.Expanded || !indexes.Loaded || len(indexes.Children) != 1 ||
							indexes.Children[0] != index || index.Retired() || index.ID() != indexID {
							t.Fatal("storage-only write/drill replaced the loaded object subtree")
						}
					})
				})
			}
		}
	}
}

func TestTablesSharedGroupRefreshDrillsNewObjectFromRaw(t *testing.T) {
	for _, kind := range []NodeType{NodeTables, NodeSystemTables, NodeFileTables, NodeExternalTables, NodeGraphTables} {
		for _, state := range []string{"current", "cached", "changed-row"} {
			t.Run(fmt.Sprintf("%s/%s", nodeTypeName(kind), state), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					responses := []fakeResponse{
						treeFamilyDatabaseRow(), tablesPresenceResp(false, false, false, false),
						tablesListResp(tableRow(1, "sales", "Old")),
						{match: "SUM(p.rows)", cols: 2},
						{match: "AS reserved_kb", cols: 7},
					}
					sc, inst := newGConn(t, responses...)
					a, folder := sharedTableApp(t, sc, kind)
					a.groupBySchema = true
					folder.Expanded = true
					db := a.detailBrowser
					db.ShowNodeDetails(a, folder)
					a.loadChildren(folder)
					drainUntil(t, a, func() bool { return folder.Loaded && db.run.Idle() }, "old grouped listing")
					group := folder.groups[0]
					a.explorer.tree.Select(group)
					drainUntil(t, a, db.run.Idle, "group Details")
					old := group.Children[0]
					responses[2] = tablesListResp(tableRow(2, "sales", "Fresh"), tableRow(3, "sales", "Other"))
					inst.Rescript(responses)
					db.RefreshCurrent(a)
					drainUntil(t, a, db.run.Idle, "fresh group Details only")
					row := slices.IndexFunc(db.base.objs, func(data nodeData) bool { return data.Name == "Fresh" })
					if row < 0 || group.Children[0] != old {
						t.Fatal("fixture did not retain the old group beside fresh Details")
					}
					if state == "cached" {
						db.ShowNodeDetails(a, nil)
						db.ShowNodeDetails(a, group)
						if db.listing != nil {
							t.Fatal("cached group revisit unexpectedly acquired a current lease")
						}
					}

					var selected *explorerNode
					selectNode := a.explorer.tree.OnSelect
					a.explorer.tree.OnSelect = func(node *explorerNode) {
						if node.data.Type == NodeTable {
							selected = node
							return
						}
						selectNode(node)
					}
					db.grid.SetSelectedCell(row, 0)
					if !a.enterDetailRow(db, row) {
						t.Fatal("fresh group row was not navigable")
					}
					if state == "changed-row" {
						other := slices.IndexFunc(db.base.objs, func(data nodeData) bool { return data.Name == "Other" })
						db.grid.SetSelectedCell(other, 0)
					}
					drainUntil(t, a, func() bool {
						return a.explorer.drill == nil && len(a.listings.trees) == 0 && db.run.Idle()
					}, "new group Details row drill")
					if state == "changed-row" && selected != nil {
						t.Fatal("group replacement ignored the user's changed drill row")
					}
					if state != "changed-row" && (selected == nil || selected.data.Name != "Fresh") {
						t.Fatal("group Details Refresh could not navigate its new object")
					}
					if !old.Retired() {
						t.Fatal("group drill retained its obsolete tree object")
					}
					if len(inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")) != 2 {
						t.Fatal("group drill discarded its fresh source or re-read the listing")
					}
				})
			})
		}
	}
}

func TestTablesSharedGroupedTablePropertiesInvalidateCanonicalOnlyRaw(t *testing.T) {
	for _, title := range []string{"Permissions", "Extended Properties"} {
		t.Run(title, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				listing := tablesListResp(tableRow(int(idxTableObjectID), idxSchema, idxTable))
				listing.match = "ORDER  BY SCHEMA_NAME(t.schema_id)"
				responses := append([]fakeResponse{
					tablesPresenceResp(false, false, false, false), listing,
					{match: "p.object_id, SUM(p.rows)", cols: 2},
					{match: "MIN(fg.name) AS filegroup", cols: 7},
				}, tablePaneResponses()...)
				sc, inst := newGConn(t, responses...)
				a, folder := sharedTableApp(t, sc, NodeTables)
				a.groupBySchema = true
				folder.Expanded = true
				a.loadChildren(folder)
				drainUntil(t, a, func() bool { return folder.Loaded }, "grouped tree")
				group := folder.groups[0]
				owner := group.Children[0]
				db := a.detailBrowser
				db.ShowNodeDetails(a, folder)
				drainUntil(t, a, db.run.Idle, "canonical grouped Details")
				raw := db.cache[folder].raw
				group.Expanded = true
				a.explorer.SetChildren(owner, []*explorerNode{{
					label: "Columns", data: nodeData{
						Type: NodeColumns, DBName: idxDatabase, Schema: idxSchema, Name: idxTable, conn: sc,
					},
				}})
				child := owner.Children[0]
				owner.Expanded = true
				ownerID, childID := owner.ID(), child.ID()
				db.ShowNodeDetails(a, owner)
				drainUntil(t, a, func() bool {
					return db.run.Idle() && db.objectPane.child.run.Idle()
				}, "tree Table Details")
				if db.cache[group] != nil || db.listing != nil || raw == nil || raw.source.owner != folder {
					t.Fatal("fixture requires canonical-folder-only raw and an uncached, unleased schema group")
				}
				reads := len(inst.Reads(listing.match))
				listing.rows = append(listing.rows, tableRow(99, idxSchema, "NewlyVisible"))
				responses[1] = listing
				inst.Rescript(responses)
				var page propPage
				for _, candidate := range tablePropPages(sc, idxDatabase, idxSchema, idxTable) {
					if candidate.title == title {
						page = candidate
					}
				}
				if page.title != title {
					t.Fatal("fixture did not find the real Table Properties page")
				}
				applied := false
				d := newSheetDialog(t, []propPage{page}, map[int]propApply{
					0: func(context.Context) error { applied = true; return nil },
				}, nil)
				d.app, d.sc, d.database, d.detailNode, d.ctx = a, sc, idxDatabase, owner, t.Context()
				runAndWait(t, d, func() { d.runApply(true) })
				if !applied {
					t.Fatal("Properties apply did not execute")
				}
				drainUntil(t, a, func() bool {
					return db.run.Idle() && db.objectPane.child.run.Idle()
				}, "saved tree Table Details")
				db.ShowNodeDetails(a, group)
				drainUntil(t, a, db.run.Idle, "uncached schema group after Properties")
				if title == "Permissions" {
					if !raw.source.retired || len(inst.Reads(listing.match)) != reads+1 ||
						len(db.base.rows) != 2 || db.base.rows[1][0] != idxSchema+".NewlyVisible" {
						t.Fatalf("Permissions reused canonical raw: retired=%t reads=%d want=%d rows=%v",
							raw.source.retired, len(inst.Reads(listing.match)), reads+1, db.base.rows)
					}
				} else {
					if raw.source.retired || db.cache[group].raw != raw || folder.detailsStale ||
						len(inst.Reads(listing.match)) != reads || len(db.base.rows) != 1 {
						t.Fatalf("neutral Properties discarded the canonical listing: retired=%t reads=%d rows=%v",
							raw.source.retired, len(inst.Reads(listing.match)), db.base.rows)
					}
					var found *explorerNode
					a.explorer.drillInto(group, db.drillMatch(0), func(n *explorerNode) { found = n })
					if found != owner || owner.Retired() || owner.ID() != ownerID || child.Retired() ||
						child.ID() != childID || !owner.Expanded || !owner.Loaded || owner.Children[0] != child {
						t.Fatal("neutral Properties replaced the loaded tree Table or child identity")
					}
				}
			})
		})
	}
}

func TestTablesSharedClosedConnectionFinishesSurvivingDetails(t *testing.T) {
	for _, timing := range []string{"producer-pending", "grouped-success-queued", "aggregates-pending", "aggregates-queued"} {
		t.Run(timing, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gate := make(chan struct{})
				release := sync.OnceFunc(func() { close(gate) })
				defer release()
				counts := fakeResponse{match: "SUM(p.rows)", cols: 2}
				if timing == "aggregates-pending" {
					counts.block = gate
				}
				sc, inst := newGConn(t, treeFamilyDatabaseRow(),
					tablesListResp(tableRow(1, "dbo", "Orders")), counts,
					fakeResponse{match: "AS reserved_kb", cols: 7})
				a, folder := sharedTableApp(t, sc, NodeGraphTables)
				if timing == "producer-pending" {
					primary := listingProviders[NodeGraphTables]
					listingProviders[NodeGraphTables] = func(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (listingRecords, error) {
						records, err := primary(ctx, sc, data)
						<-gate
						return records, err
					}
					defer func() { listingProviders[NodeGraphTables] = primary }()
				}
				a.groupBySchema = timing == "grouped-success-queued"
				db := a.detailBrowser
				db.ShowNodeDetails(a, folder)
				lease := db.listing
				synctest.Wait()
				if timing == "aggregates-pending" {
					drainUntil(t, a, func() bool { return len(db.base.rows) == 1 }, "partial Details")
					if db.base.rows[0][1] != "…" {
						t.Fatal("fixture did not block aggregate backfill")
					}
				} else if a.wake.Pending() == 0 && timing != "producer-pending" {
					t.Fatal("fixture did not queue a Details result")
				}
				if timing == "producer-pending" {
					if _, ready := lease.ready(); ready {
						t.Fatal("fixture producer was not pending")
					}
				} else if out, ready := lease.ready(); !ready || out.raw == nil {
					t.Fatal("fixture did not commit the shared listing")
				}
				if timing == "aggregates-queued" && len(inst.Reads("AS reserved_kb")) != 1 {
					t.Fatal("fixture did not queue the aggregate completion")
				}
				sc.Close()
				synctest.Wait()
				a.drainPending()
				synctest.Wait()
				a.drainPending()
				if !db.run.Idle() || len(db.run.pending) != 0 || db.listing != nil {
					t.Errorf("closed connection retained current Details lifecycle: idle=%t pending=%d lease=%t",
						db.run.Idle(), len(db.run.pending), db.listing != nil)
				}
				if _, retained := lease.job.leases[lease]; retained {
					t.Error("closed connection retained the exact consumer lease")
				}
				if len(db.cache) != 0 || len(db.base.rows) != 0 || len(db.rowObjs) != 0 {
					t.Errorf("closed connection published or cached stale Details: cache=%d rows=%v",
						len(db.cache), db.base.rows)
				}
				terminal := slices.ContainsFunc(db.grid.Row(0), func(cell string) bool {
					return strings.Contains(strings.ToLower(cell), "not connected") ||
						strings.Contains(strings.ToLower(cell), "cancel")
				})
				if db.grid.Status() == "Loading..." || !terminal {
					t.Errorf("closed connection did not show a terminal error: status=%q row=%v",
						db.grid.Status(), db.grid.Row(0))
				}
				release()
				synctest.Wait()
				a.drainPending()
				if !db.run.Idle() || db.listing != nil || len(db.cache) != 0 || len(db.base.rows) != 0 {
					t.Fatal("late closed-connection completion left nonterminal or published Details")
				}
			})
		})
	}
}

func TestTablesSharedClosedConnectionRejectsObsoleteDetails(t *testing.T) {
	for _, action := range []string{"replacement", "browser-close"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				sc, _ := newGConn(t, treeFamilyDatabaseRow(), tablesListResp(tableRow(1, "dbo", "Old")))
				a, folder := sharedTableApp(t, sc, NodeGraphTables)
				a.groupBySchema = true
				db := a.detailBrowser
				db.ShowNodeDetails(a, folder)
				synctest.Wait()
				if a.wake.Pending() == 0 {
					t.Fatal("fixture did not queue the obsolete success")
				}
				gate := make(chan struct{})
				release := sync.OnceFunc(func() { close(gate) })
				defer release()
				var fresh *explorerNode
				var next *listingLease
				if action == "replacement" {
					sc2, _ := newGConn(t, treeFamilyDatabaseRow(), tablesListResp(tableRow(2, "dbo", "Fresh")))
					primary := listingProviders[NodeGraphTables]
					listingProviders[NodeGraphTables] = func(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (listingRecords, error) {
						records, err := primary(ctx, sc, data)
						<-gate
						return records, err
					}
					defer func() { listingProviders[NodeGraphTables] = primary }()
					fresh = &explorerNode{data: nodeData{Type: NodeGraphTables, DBName: "appdb", conn: sc2}}
					db.ShowNodeDetails(a, fresh)
					next = db.listing
					synctest.Wait()
				} else {
					db.Close()
				}
				sc.Close()
				synctest.Wait()
				a.drainPending()
				if db.cache[folder] != nil {
					t.Fatal("obsolete connection completion created a cache entry")
				}
				if action == "replacement" {
					if db.currentNode != fresh || db.listing != next || db.run.Idle() ||
						db.run.pending[fresh] != db.run.token || next.ctx.Err() != nil ||
						len(db.base.rows) != 0 || db.grid.Status() != "Loading..." {
						t.Fatal("obsolete connection completion disturbed the newer pending Details request")
					}
					release()
					drainUntil(t, a, db.run.Idle, "new connection Details")
					if len(db.base.rows) != 1 || db.base.rows[0][0] != "dbo" || db.cache[fresh] == nil {
						t.Fatalf("new connection did not complete after obsolete close: rows=%v", db.base.rows)
					}
					records := db.cache[fresh].raw.records.(*tableListing)
					if len(records.tables) != 1 || records.tables[0].data.Name != "Fresh" {
						t.Fatal("replacement cached the obsolete connection's table")
					}
				} else if !db.closed || !db.run.Idle() || len(db.run.pending) != 0 || db.listing != nil || len(db.cache) != 0 {
					t.Fatal("obsolete completion reopened the closed browser")
				}
			})
		})
	}
}
