package tui

import (
	"fmt"
	"slices"
	"testing"
	"testing/synctest"

	gosmo "github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
)

var sharedModuleKinds = []NodeType{
	NodeStoredProcedures, NodeSystemProcedures,
	NodeFunctions, NodeSystemFunctions, NodeExternalFunctions,
}

func sharedModuleResponse(kind NodeType) fakeResponse {
	response := sharedViewsResponse()
	for i, row := range response.rows {
		if kind == NodeSystemProcedures || kind == NodeSystemFunctions {
			row[1] = "sys"
		}
		switch kind {
		case NodeStoredProcedures, NodeSystemProcedures:
			response.rows[i] = row[:5]
			response.cols = 5
		case NodeExternalFunctions:
			row[5] = string(gosmo.FunctionTypeExternal)
		default:
			row[5] = []string{"FN", "IF"}[i]
		}
	}
	return response
}

func sharedModuleFixedFolder(kind NodeType) NodeType {
	switch kind {
	case NodeStoredProcedures:
		return NodeSystemProcedures
	case NodeFunctions:
		return NodeSystemFunctions
	default:
		return NodeError
	}
}

func TestModulesSharedEmptyListing(t *testing.T) {
	for _, kind := range sharedModuleKinds {
		t.Run(nodeTypeName(kind), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				response := sharedModuleResponse(kind)
				response.rows = nil
				sc, inst := newGConnFabric(t, kind == NodeExternalFunctions, treeFamilyDatabaseRow(), response)
				a, folder := sharedTableApp(t, sc, kind)
				a.detailBrowser.ShowNodeDetails(a, folder)
				a.loadChildren(folder)
				drainUntil(t, a, func() bool {
					return folder.Loaded && a.detailBrowser.run.Idle()
				}, "empty modules")
				want := 0
				if sharedModuleFixedFolder(kind) != NodeError {
					want = 1
				}
				if len(folder.Children) != want || len(a.detailBrowser.base.rows) != want ||
					a.detailBrowser.cache[folder].raw == nil || len(inst.Reads("o.object_id")) != 1 {
					t.Fatal("empty module listing lost its complete fixed-folder shape")
				}
			})
		})
	}
}

func TestModulesSharedColdAndCachedListing(t *testing.T) {
	for _, kind := range sharedModuleKinds {
		for _, platform := range []string{"native", "13", "azure", "fabric"} {
			if kind == NodeExternalFunctions && platform != "fabric" {
				continue
			}
			for _, first := range []string{"together", "details"} {
				t.Run(fmt.Sprintf("%v/%s/%s", kind, platform, first), func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						response := sharedModuleResponse(kind)
						responses := []fakeResponse{treeFamilyDatabaseRow(), response}
						var sc *dbconn.ServerConn
						var reads func() int
						switch platform {
						case "13":
							conn, inst := newGConnAtVersion(t, "13.0.6300.2", responses...)
							sc, reads = conn, func() int { return len(inst.Reads("o.object_id")) }
						case "azure":
							conn, inst := newGConnOnAzure(t, 5, responses...)
							sc, reads = conn, func() int { return len(inst.Reads("o.object_id")) }
						case "fabric":
							conn, inst := newGConnFabric(t, true, responses...)
							sc, reads = conn, func() int { return len(inst.Reads("o.object_id")) }
						default:
							conn, inst := newGConn(t, responses...)
							sc, reads = conn, func() int { return len(inst.Reads("o.object_id")) }
						}
						a, folder := sharedTableApp(t, sc, kind)
						db := a.detailBrowser
						db.ShowNodeDetails(a, folder)
						if first == "details" {
							drainUntil(t, a, db.run.Idle, "module Details before first expansion")
						}
						a.loadChildren(folder)
						drainUntil(t, a, func() bool { return folder.Loaded && db.run.Idle() }, "shared modules")
						offset := 0
						if fixed := sharedModuleFixedFolder(kind); fixed != NodeError {
							offset = 1
							if len(folder.Children) == 0 || folder.Children[0].data.Type != fixed {
								t.Fatal("lost the fixed system folder")
							}
						}
						if len(folder.Children) != offset+2 || len(db.base.rows) != offset+2 {
							t.Fatalf("incomplete module projection: %v", db.base.rows)
						}
						for i, row := range response.rows {
							want := []string{row[1].(string) + "." + row[2].(string), "", ""}
							if i == 0 {
								want[1], want[2] = "2026-10-20 09:15:00", "2026-10-22 09:15:00"
							}
							if !slices.Equal(db.base.rows[offset+i], want) {
								t.Fatalf("module dates/identity=%v, want %v", db.base.rows[offset+i], want)
							}
							child := folder.Children[offset+i]
							if child.ID() == 0 || child.data.conn != sc ||
								child.data.IsSystem != (kind == NodeSystemProcedures || kind == NodeSystemFunctions) {
								t.Fatalf("lost tree identity: %+v", child.data)
							}
							leaf := NodeStoredProcedure
							if response.cols == 6 {
								leaf = NodeFunction
								wantType := gosmo.FunctionType(row[5].(string))
								if child.data.FuncType != wantType || db.base.objs[offset+i].FuncType != wantType {
									t.Fatalf("lost function type %s", wantType)
								}
							}
							if child.data.Type != leaf || db.base.objs[offset+i].Type != leaf {
								t.Fatal("module row lost its typed action identity")
							}
						}
						if reads() != 1 || db.cache[folder].raw == nil {
							t.Fatalf("module-list reads=%d, want one shared read with reusable raw", reads())
						}
						db.ShowNodeDetails(a, nil)
						db.ShowNodeDetails(a, folder)
						a.loadChildren(folder)
						drainUntil(t, a, func() bool { return folder.Loaded && db.run.Idle() }, "cached modules")
						if reads() != 1 {
							t.Fatal("cached revisit queried the module again")
						}
					})
				})
			}
		}
	}
}

func TestModulesSharedGroupFilterAndCanonicalProperties(t *testing.T) {
	for _, kind := range sharedModuleKinds {
		t.Run(nodeTypeName(kind), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				response := sharedModuleResponse(kind)
				sc, inst := newGConnFabric(t, kind == NodeExternalFunctions, treeFamilyDatabaseRow(), response)
				a, folder := sharedTableApp(t, sc, kind)
				folder.data.Filter = nameFilter("Second")
				a.groupBySchema = true
				db := a.detailBrowser
				db.ShowNodeDetails(a, folder)
				a.loadChildren(folder)
				drainUntil(t, a, func() bool { return folder.Loaded && db.run.Idle() }, "filtered grouped modules")
				if len(folder.groups) != 1 || len(folder.groups[0].Children) != 1 {
					t.Fatal("module provider lost residual filtering or schema groups")
				}
				group := folder.groups[0]
				child := group.Children[0]
				id := child.ID()
				db.ShowNodeDetails(a, group)
				drainUntil(t, a, db.run.Idle, "schema module projection")
				if len(db.base.rows) != 1 || db.base.objs[0].Name != "Second" ||
					db.base.objs[0].FuncType != child.data.FuncType || len(inst.Reads("o.object_id")) != 1 {
					t.Fatal("schema projection changed module identity or queried again")
				}
				a.loadChildren(child)
				drainUntil(t, a, func() bool { return child.Loaded }, "actual module children")
				if len(child.Children) != 1 || child.Children[0].data.Type != NodeUsedBy {
					t.Fatal("module did not load its actual dependency folder")
				}
				dependency := child.Children[0]
				child.Expanded = true
				db.ShowNodeDetails(a, folder)
				a.toggleGroupBySchema()
				drainUntil(t, a, db.run.Idle, "flat module handoff")
				if child.ID() != id || child.Retired() || child.Parent != folder ||
					!child.Loaded || child.Children[0] != dependency {
					t.Fatal("group toggle replaced the actual module")
				}
				var found *explorerNode
				a.explorer.drillInto(folder, func(n *explorerNode) bool { return n == child },
					func(n *explorerNode) { found = n })
				if found != child || child.Children[0] != dependency {
					t.Fatal("module drill lost the loaded dependency subtree")
				}
				a.toggleGroupBySchema()
				drainUntil(t, a, db.run.Idle, "regroup modules")
				raw := db.cache[folder].raw
				db.ShowNodeDetails(a, nil)
				(&PropDialog{app: a, sc: sc, database: "appdb", detailNode: child}).staleDetails()
				if raw == nil || !raw.source.retired {
					t.Fatal("module Properties left canonical-only raw reusable")
				}

				db.ShowNodeDetails(a, folder.groups[0])
				drainUntil(t, a, db.run.Idle, "fresh schema modules after Properties")
				if len(db.base.rows) != 1 || db.base.objs[0].Name != "Second" ||
					len(inst.Reads("o.object_id")) != 2 {
					t.Fatal("Properties did not refetch the typed filtered module")
				}
			})
		})
	}
}
