package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gdamore/tcell/v3"
	mssql "github.com/microsoft/go-mssqldb"
	"github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/tuikittest"
)

func TestTablesDetailsDisplaysBeforeSlowTreeListing(t *testing.T) {
	primary := listingProviders[NodeTables]
	listingProviders[NodeTables] = nil
	t.Cleanup(func() { listingProviders[NodeTables] = primary })
	for _, fabric := range []bool{false, true} {
		for _, delay := range []time.Duration{0, 3 * time.Second} {
			t.Run(fmt.Sprintf("fabric=%v/delay=%v", fabric, delay), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					const listing = "ORDER  BY SCHEMA_NAME(t.schema_id)"
					responses := append(capabilityResponses(true, nil, nil, nil, nil),
						treeFamilyDatabaseRow(), tablesPresenceResp(false, false, false, false),
						fakeResponse{match: "SUM(p.rows)", cols: 2, rows: [][]driver.Value{{int64(1), int64(123)}}},
						fakeResponse{match: "AS reserved_kb", cols: 7, rows: [][]driver.Value{
							{int64(1), int64(6144), int64(1024), int64(2048), int64(0), int64(3072), "PRIMARY"},
						}})
					sc, inst := newGConnFabric(t, fabric, responses...)
					if !sc.DatabaseCapabilities(t.Context(), "appdb").Accessible {
						t.Fatal("fixture database is inaccessible")
					}
					treeRead := new(int)
					load := childLoaders[NodeTables]
					childLoaders[NodeTables] = func(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
						l.ctx = context.WithValue(l.ctx, treeRead, true)
						return load(l, node)
					}
					defer func() { childLoaders[NodeTables] = load }()
					respond := gResponder(tablesListResp(tableRow(1, "dbo", "Orders")))
					inst.OnFunc(func(q gosmotest.Query) bool { return strings.Contains(q.Text, listing) },
						func(q gosmotest.Query) gosmotest.Result {
							if q.Ctx.Value(treeRead) == true {
								time.Sleep(delay)
							}
							return respond(q)
						})
					a := newTestApp()
					a.cfg.Theme, a.cfg.IconStyle = config.ThemeMCRetro, config.IconStyleNone
					a.connections = append(a.connections, sc)
					root := a.explorer.AddRoot("server", sc)
					root.Expanded = true
					node := &explorerNode{label: "Tables", data: nodeData{Type: NodeTables, DBName: "appdb", conn: sc}}
					a.explorer.SetChildren(root, []*explorerNode{node})
					browser := a.newDetailBrowser()
					a.detailBrowser = browser
					defer browser.Close()
					a.explorer.SetBounds(0, 0, 40, 20)
					browser.SetBounds(40, 0, 80, 20)
					screen := tuikittest.NewScreen(120, 20)
					detailsScreen := tuikittest.NewScreen(120, 20)
					a.explorer.Draw(screen)
					if len(browser.cache) != 0 || len(inst.Reads(listing)) != 0 {
						t.Fatal("first click must not use previously loaded table details")
					}
					start := time.Now()
					if !a.explorer.HandleMouse(tcell.NewEventMouse(2, 2, tcell.Button1, tcell.ModNone)) {
						t.Fatal("Tables expander click was not handled")
					}
					a.explorer.HandleMouse(tcell.NewEventMouse(2, 2, tcell.ButtonNone, tcell.ModNone))
					synctest.Wait()
					a.drainPending()
					synctest.Wait()
					a.drainPending()
					a.explorer.Draw(screen)
					browser.Draw(detailsScreen)
					if x, _, found := detailsScreen.Find("dbo.Orders"); !found || x < 40 ||
						browser.cache[node] == nil || a.explorer.Selected() != node || !node.Expanded ||
						time.Since(start) != 0 {
						t.Fatalf("cold click did not immediately show Details:\n%s", detailsScreen.Snapshot())
					}
					if _, _, loading := screen.Find("Loading..."); loading != (delay != 0) ||
						node.Loaded != (delay == 0) {
						t.Fatalf("unexpected tree before delayed read:\n%s", screen.Snapshot())
					}
					if delay != 0 {
						t.Log("t=0: Details displays dbo.Orders; tree displays Loading...; no prewarmed Details cache")
						time.Sleep(delay)
						synctest.Wait()
						a.drainPending()
					}
					a.explorer.Draw(screen)
					if x, _, found := screen.Find("dbo.Orders"); !found || x >= 40 ||
						!node.Loaded || len(inst.Reads(listing)) != 2 {
						t.Fatalf("tree did not finish its independent listing:\n%s", screen.Snapshot())
					}
					if _, _, loading := screen.Find("Loading..."); loading {
						t.Fatalf("completed tree retained Loading:\n%s", screen.Snapshot())
					}
					t.Logf("t=%v: tree displays dbo.Orders; exactly two independent table-list reads", time.Since(start))
				})
			})
		}
	}
}

func TestReviewTableAggregateFailuresRetryOnRevisit(t *testing.T) {
	for _, metric := range []string{"counts", "space"} {
		for _, mode := range []string{"available", "permanent", "transient", "deadline", "expired"} {
			t.Run(metric+"/"+mode, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					counts := fakeResponse{match: "SUM(p.rows)", cols: 2, rows: [][]driver.Value{{int64(1), int64(123)}}}
					space := fakeResponse{match: "AS reserved_kb", cols: 7, rows: [][]driver.Value{
						{int64(1), int64(6144), int64(1024), int64(2048), int64(0), int64(3072), "PRIMARY"},
					}}
					bad := &counts
					if metric == "space" {
						bad = &space
					}
					switch mode {
					case "permanent":
						bad.err = mssql.Error{Number: 229}
					case "transient":
						bad.err = mssql.Error{Number: 1205}
					case "deadline":
						bad.err = context.DeadlineExceeded
					case "expired":
						gate := make(chan struct{})
						defer close(gate)
						bad.block = gate
					}
					sc, inst := newGConn(t, treeFamilyDatabaseRow(), counts, space,
						tablesListResp(tableRow(1, "dbo", "Orders")))
					a := newTestApp()
					browser := a.newDetailBrowser()
					a.detailBrowser = browser
					defer browser.Close()
					node := &explorerNode{data: nodeData{Type: NodeGraphTables, DBName: "appdb", conn: sc}}
					browser.ShowNodeDetails(a, node)
					if mode == "expired" {
						time.Sleep(childFetchTimeout + time.Second)
					}
					drainUntil(t, a, func() bool { return browser.run.Idle() }, "partial aggregates")
					cacheable := mode == "available" || mode == "permanent"
					if (browser.cache[node] != nil) != cacheable || len(browser.base.rows) != 1 {
						t.Fatal("aggregate cache policy lost retryability or useful table rows")
					}
					before := len(inst.Reads("SUM(p.rows)"))
					first := slices.Clone(browser.base.rows[0])
					counts.rows = [][]driver.Value{{int64(1), int64(456)}}
					space.rows[0][2] = int64(2048)
					counts.err, counts.block, space.err, space.block = nil, nil, nil, nil
					inst.Rescript([]fakeResponse{treeFamilyDatabaseRow(), counts, space,
						tablesListResp(tableRow(1, "dbo", "Orders"))})
					browser.ShowNodeDetails(a, nil)
					browser.ShowNodeDetails(a, node)
					drainUntil(t, a, func() bool { return browser.run.Idle() }, "recovered aggregate revisit")
					if cacheable {
						if len(inst.Reads("SUM(p.rows)")) != before || !slices.Equal(browser.base.rows[0], first) {
							t.Fatal("healthy/permanent aggregate cache was unnecessarily retried")
						}
					} else if len(inst.Reads("SUM(p.rows)")) != before+1 ||
						browser.base.rows[0][1] != "456" || browser.base.rows[0][2] != "2 MB" {
						t.Fatal("recovered aggregate result remained stuck behind retryable N/A")
					}
				})
			})
		}
	}
}

func TestTablesDetailsKeepsFoldersAndOffsetsAggregateBackfill(t *testing.T) {
	for _, c := range []struct {
		name       string
		edition    int
		version    string
		folder     NodeType
		external   bool
		countsFail bool
		spaceFail  bool
		want       []string
	}{
		{"sql", 0, "", NodeTables, false, false, false, []string{"System Tables", "FileTables", "Graph Tables"}},
		{"external", 0, "", NodeTables, true, false, false, []string{"System Tables", "FileTables", "External Tables", "Graph Tables"}},
		{"azure", int(gosmo.EngineAzureSQLDatabase), "", NodeTables, false, false, false, []string{"System Tables", "Graph Tables"}},
		{"fabric", 11, "", NodeTables, false, false, false, nil},
		{"legacy", 0, "13.0.6300.2", NodeTables, false, false, false, []string{"System Tables", "FileTables"}},
		{"counts fail", 0, "", NodeTables, false, true, false, []string{"System Tables", "FileTables", "Graph Tables"}},
		{"space fail", 0, "", NodeTables, false, false, true, []string{"System Tables", "FileTables", "Graph Tables"}},
		{"system contents", 0, "", NodeSystemTables, false, false, false, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			counts := fakeResponse{match: "SUM(p.rows)", cols: 2, rows: [][]driver.Value{{int64(1), int64(123)}}}
			space := fakeResponse{match: "AS reserved_kb", cols: 7, rows: [][]driver.Value{
				{int64(1), int64(6144), int64(1024), int64(2048), int64(0), int64(3072), "PRIMARY"},
			}}
			if c.countsFail {
				counts.err = errors.New("row counts unavailable")
			}
			if c.spaceFail {
				space.err = errors.New("space unavailable")
			}
			responses := []fakeResponse{treeFamilyDatabaseRow(),
				tablesPresenceResp(false, false, c.external, false),
				tablesListResp(tableRow(1, "dbo", "Orders")), counts, space}
			var sc *db.ServerConn
			var inst *gFake
			switch {
			case c.edition == 11:
				sc, inst = newGConnFabric(t, true, responses...)
			case c.edition != 0:
				sc, inst = newGConnOnAzure(t, c.edition, responses...)
			case c.version != "":
				sc, inst = newGConnAtVersion(t, c.version, responses...)
			default:
				sc, inst = newGConn(t, responses...)
			}
			a := newTestApp()
			addTestConnOf(a, sc)
			pane := NewDetailBrowser("Details")
			a.detailBrowser = pane
			node := &explorerNode{data: nodeData{Type: c.folder, DBName: "appdb", conn: sc, Filter: nameFilter("Orders")}}
			pane.ShowNodeDetails(a, node)
			drainUntil(t, a, func() bool { return pane.cache[node] != nil }, "table Details to finish")
			result := pane.cache[node]
			if result.err != nil {
				t.Fatal(result.err)
			}
			want := append(append([]string(nil), c.want...), "dbo.Orders")
			var got []string
			for i, row := range result.rows {
				got = append(got, row[0])
				if i < len(c.want) {
					for _, value := range row[1:] {
						if value != "" {
							t.Fatalf("folder received aggregate data: %v", row)
						}
					}
					if !isFixedExplorerFolder(result.objs[i].Type) || result.objs[i].DBName != "appdb" {
						t.Fatal("folder lost its navigation identity")
					}
				}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("Details rows = %v, want %v", got, want)
			}
			last := len(result.rows) - 1
			wantCounts := "123"
			wantSpace := []string{"1 MB", "2 MB", "3 MB"}
			if c.countsFail {
				wantCounts = "N/A"
			}
			if c.spaceFail {
				wantSpace = []string{"N/A", "N/A", "N/A"}
			}
			if c.edition == 11 {
				// Fabric DW keeps neither in sys.partitions: nothing is asked.
				wantCounts, wantSpace = "N/A", []string{"N/A", "N/A", "N/A"}
				if n := len(inst.Reads("SUM(p.rows)")) + len(inst.Reads("AS reserved_kb")); n != 0 {
					t.Fatalf("Fabric DW issued %d Tables aggregate reads", n)
				}
			}
			if result.rows[last][1] != wantCounts || !slices.Equal(result.rows[last][2:], wantSpace) {
				t.Fatalf("aggregate backfill landed on the wrong row: %v", result.rows)
			}
			if result.objs[last].IsSystem != (c.folder == NodeSystemTables) {
				t.Fatal("table Details lost the system-object protection")
			}
			probes := len(inst.Reads("MAX(CASE WHEN t.is_ms_shipped = 1"))
			wantProbes := 1
			if c.edition == 11 || c.folder != NodeTables {
				wantProbes = 0
			}
			if probes != wantProbes {
				t.Fatalf("presence probes = %d, want %d", probes, wantProbes)
			}
		})
	}
}

func TestTablesDetailsPresenceFailureClearsObjectTargets(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		t.Run(fmt.Sprint(grouped), func(t *testing.T) {
			sc, inst := newGConn(t, treeFamilyDatabaseRow(),
				tablesListResp(tableRow(1, "dbo", "Orders")),
				fakeResponse{match: "MAX(CASE WHEN t.is_ms_shipped = 1", err: errors.New("presence unavailable")})
			a := newTestApp()
			addTestConnOf(a, sc)
			a.groupBySchema = grouped
			pane := a.newDetailBrowser()
			node := &explorerNode{data: nodeData{Type: NodeTables, DBName: "appdb", conn: sc}}
			pane.currentNode = node
			pane.showRows(tablesFolderColumns, [][]string{{"dbo.Old", "1", "", "", ""}},
				[]nodeData{{Type: NodeTable, DBName: "appdb", Schema: "dbo", Name: "Old"}})
			pane.RefreshCurrent(a)
			drainUntil(t, a, func() bool { return pane.cache[node] != nil }, "presence failure to finish")
			if pane.cache[node].err == nil || len(pane.base.rows) != 0 ||
				len(pane.rowObjs) != 0 || len(pane.selectedRowObjects()) != 0 {
				t.Fatal("a failed folder-presence read retained stale rows or object targets")
			}
			if len(inst.Reads("SUM(p.rows)")) != 0 || len(inst.Reads("AS reserved_kb")) != 0 {
				t.Fatal("aggregate backfill ran after folder presence failed")
			}
		})
	}
}

// The Tables folder's four sub-folders — System Tables, FileTables, External
// Tables and Graph Tables — and the exclusions that keep a table in exactly
// one of them.
//
// These sub-folders change existing, well-covered behaviour rather than
// adding beside it: the same loader that listed every user table now lists
// only the plain ones, and a mistake there shows up as a table listed twice
// or not at all.

// tablesPresenceResp answers Database.TableKindsPresent. It is matched
// on the aggregate's own text and must be scripted *before* the listing
// answer: responses match by substring in order, and both queries read
// "FROM   sys.tables t".
func tablesPresenceResp(system, fileTable, external, graph bool) fakeResponse {
	return fakeResponse{
		match: "MAX(CASE WHEN t.is_ms_shipped = 1",
		cols:  4,
		rows:  [][]driver.Value{{system, fileTable, external, graph}},
	}
}

// tablesListResp answers a table listing of any kind with the rows given.
// Each row is a whole sys.tables row in tableSelect's order.
func tablesListResp(rows ...[]driver.Value) fakeResponse {
	return fakeResponse{match: "FROM   sys.tables t", cols: 12, rows: rows}
}

// tableRow builds one sys.tables row. flags are, in order, is_ms_shipped,
// is_filetable, is_external, is_node, is_edge.
func tableRow(id int, schema, name string, flags ...bool) []driver.Value {
	f := make([]driver.Value, 5)
	for i := range f {
		f[i] = i < len(flags) && flags[i]
	}
	created := time.Date(2026, 7, 4, 12, 0, 0, 0, time.UTC)
	return append([]driver.Value{
		int64(id), schema, name, created, created, false, false,
	}, f...)
}

// newTablesConn is newFamilyConn with a presence answer ahead of the listing.
func newTablesConn(t *testing.T, presence fakeResponse, responses ...fakeResponse) *db.ServerConn {
	t.Helper()
	return newFamilyConn(t, append([]fakeResponse{presence}, responses...)...)
}

// The sub-folders come before the user tables, the way System Databases
// precedes the user databases.
func TestTablesFolderListsItsSubFoldersFirst(t *testing.T) {
	sc := newTablesConn(t, tablesPresenceResp(true, true, true, true),
		tablesListResp(tableRow(1, "dbo", "Orders"), tableRow(2, "sales", "Invoice")))

	children := loadFamily(t, sc, NodeTables)
	got := labelsOfNodes(children)
	want := []string{"System Tables", "FileTables", "External Tables", "Graph Tables",
		"dbo.Orders", "sales.Invoice"}
	if !slices.Equal(got, want) {
		t.Fatalf("Tables = %v, want %v", got, want)
	}
	for i, typ := range []NodeType{NodeSystemTables, NodeFileTables, NodeExternalTables, NodeGraphTables} {
		if children[i].data.Type != typ {
			t.Errorf("%q is typed %v, want %v", children[i].label, children[i].data.Type, typ)
		}
		if children[i].data.DBName != "appdb" {
			t.Errorf("%q lost the database name", children[i].label)
		}
	}
	assertCarriesDatabase(t, children[4:], NodeTable)
}

func TestFabricDWTablesHideUnsupportedFamiliesWithoutProbingThem(t *testing.T) {
	for _, fabric := range []bool{true, false} {
		sc, inst := newGConnFabric(t, fabric, treeFamilyDatabaseRow(),
			tablesPresenceResp(true, true, true, true), tablesListResp(tableRow(1, "dbo", "Orders")))
		children := loadFamily(t, sc, NodeTables)
		want := []string{"dbo.Orders"}
		wantProbes := 0
		if !fabric {
			want = append([]string{"System Tables", "FileTables", "External Tables", "Graph Tables"}, want...)
			wantProbes = 1
		}
		if got := labelsOfNodes(children); !slices.Equal(got, want) {
			t.Fatalf("IsFabricDW = %v: Tables = %v, want %v", fabric, got, want)
		}
		if got := len(inst.Reads("MAX(CASE WHEN t.is_ms_shipped = 1")); got != wantProbes {
			t.Errorf("IsFabricDW = %v: table-family presence reads = %d, want %d", fabric, got, wantProbes)
		}
		assertCarriesDatabase(t, children[len(children)-1:], NodeTable)
	}
}

// External Tables is PolyBase-specific and empty on every instance without
// it. SSMS lists it only where the database has one, and that is what the
// presence read is for — the folder must follow the answer, both ways.
func TestExternalTablesFolderFollowsThePresenceRead(t *testing.T) {
	for _, present := range []bool{true, false} {
		sc := newTablesConn(t, tablesPresenceResp(false, false, present, false), tablesListResp())
		labels := labelsOfNodes(loadFamily(t, sc, NodeTables))
		if got := slices.Contains(labels, "External Tables"); got != present {
			t.Errorf("with external tables present = %v, Tables = %v", present, labels)
		}
		// System Tables and FileTables are listed whatever the answer —
		// SSMS's own call, and both are families any database can grow.
		for _, always := range []string{"System Tables", "FileTables"} {
			if !slices.Contains(labels, always) {
				t.Errorf("Tables = %v, with no %s", labels, always)
			}
		}
	}
}

// sys.tables has no is_node/is_edge before 2017, so gosmo refuses the graph
// listing there. A folder whose only possible answer is that refusal is worse
// than no folder — the same call External Libraries gets.
func TestGraphTablesFolderIsAbsentBefore2017(t *testing.T) {
	load := func(version string) []string {
		sc, _ := newGConnAtVersion(t, version, treeFamilyDatabaseRow(),
			tablesPresenceResp(false, false, false, false), tablesListResp())
		return labelsOfNodes(loadFamily(t, sc, NodeTables))
	}
	if labels := load("13.0.6300.2"); slices.Contains(labels, "Graph Tables") {
		t.Errorf("Tables on major 13 = %v — the folder can only error", labels)
	}
	if labels := load("14.0.3465.1"); !slices.Contains(labels, "Graph Tables") {
		t.Errorf("Tables on major 14 = %v, with no Graph Tables", labels)
	}
}

// The whole point of the sub-folders: a table listed under one of them must
// not also be listed under Tables itself. The exclusion is gosmo's clause, so
// what is asserted here is that the loader asked for TableKindUser at all.
func TestTablesFolderAsksForPlainUserTablesOnly(t *testing.T) {
	sc, inst := newGConn(t, treeFamilyDatabaseRow(),
		tablesPresenceResp(false, false, false, false), tablesListResp())
	loadFamily(t, sc, NodeTables)

	listings := inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")
	if len(listings) != 1 {
		t.Fatalf("the Tables folder ran %d listings, want 1", len(listings))
	}
	for _, want := range []string{
		"t.is_ms_shipped = 0", "t.is_filetable = 0", "t.is_external = 0", "NOT (",
	} {
		if !strings.Contains(listings[0], want) {
			t.Errorf("the Tables listing does not exclude %s:\n%s", want, listings[0])
		}
	}
}

// Each sub-folder lists its own family, and a System Tables leaf is marked
// IsSystem — which is what keeps Delete and Rename off its menu (see
// objectOpsMenuItems). Every leaf is a NodeTable whatever folder it came
// from: the folder is where the families differ, not the object.
func TestTableSubFolderLoaders(t *testing.T) {
	for _, c := range []struct {
		folder   NodeType
		clause   string
		row      []driver.Value
		wantName string
		system   bool
	}{
		{NodeSystemTables, "t.is_ms_shipped = 1", tableRow(1, "dbo", "sysdiagrams", true), "dbo.sysdiagrams", true},
		{NodeFileTables, "t.is_filetable = 1", tableRow(2, "dbo", "Docs", false, true), "dbo.Docs", false},
		{NodeExternalTables, "t.is_external = 1", tableRow(3, "ext", "Remote", false, false, true), "ext.Remote", false},
		{NodeGraphTables, "t.is_node = 1", tableRow(4, "dbo", "Person", false, false, false, true), "dbo.Person (node)", false},
	} {
		t.Run(nodeTypeName(c.folder), func(t *testing.T) {
			sc, inst := newGConn(t, treeFamilyDatabaseRow(), tablesListResp(c.row))
			children := loadFamily(t, sc, c.folder)
			if got := labelsOfNodes(children); !slices.Equal(got, []string{c.wantName}) {
				t.Fatalf("children = %v, want %v", got, []string{c.wantName})
			}
			assertCarriesDatabase(t, children, NodeTable)
			if children[0].data.IsSystem != c.system {
				t.Errorf("IsSystem = %v, want %v", children[0].data.IsSystem, c.system)
			}
			listings := inst.Reads("ORDER  BY SCHEMA_NAME(t.schema_id)")
			if len(listings) != 1 || !strings.Contains(listings[0], c.clause) {
				t.Errorf("listing does not select %s:\n%v", c.clause, listings)
			}
		})
	}
}

// A graph table's label says which half of the graph it is: node and edge
// tables share one folder, and nothing else in the row distinguishes them.
func TestGraphTableLabelsSayNodeOrEdge(t *testing.T) {
	sc, _ := newGConn(t, treeFamilyDatabaseRow(), tablesListResp(
		tableRow(1, "dbo", "Person", false, false, false, true),
		tableRow(2, "dbo", "Knows", false, false, false, false, true),
	))
	got := labelsOfNodes(loadFamily(t, sc, NodeGraphTables))
	want := []string{"dbo.Person (node)", "dbo.Knows (edge)"}
	if !slices.Equal(got, want) {
		t.Errorf("Graph Tables = %v, want %v", got, want)
	}
}

// A folder with no filterProps entry offers a Filter menu that does nothing.
// The sub-folders are listings of sys.tables like the parent, so they offer
// what the parent offers.
func TestTableSubFoldersOfferTheSameFilterAsTables(t *testing.T) {
	want := filterProps(NodeTables)
	if len(want) == 0 {
		t.Fatal("the Tables folder itself offers no filter properties")
	}
	for _, folder := range []NodeType{NodeSystemTables, NodeFileTables, NodeExternalTables, NodeGraphTables} {
		got := filterProps(folder)
		if len(got) != len(want) {
			t.Errorf("%s offers %d filter properties, want %d", nodeTypeName(folder), len(got), len(want))
			continue
		}
		for i := range got {
			if got[i].id != want[i].id {
				t.Errorf("%s filter property %d = %v, want %v", nodeTypeName(folder), i, got[i].name, want[i].name)
			}
		}
	}
}

// The Detail Browser has to make the same split as the tree, or the two panes
// disagree about which folder a table belongs to.
func TestDetailBrowserAsksForTheFolderSOwnKind(t *testing.T) {
	for folder, want := range map[NodeType]string{
		NodeTables:         "user",
		NodeSystemTables:   "system",
		NodeFileTables:     "filetable",
		NodeExternalTables: "external",
		NodeGraphTables:    "graph",
	} {
		if got := tableKindForNode(folder).String(); got != want {
			t.Errorf("%s shows the %s tables, want %s", nodeTypeName(folder), got, want)
		}
	}
}
