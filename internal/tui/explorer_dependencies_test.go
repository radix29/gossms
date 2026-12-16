package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	mssql "github.com/microsoft/go-mssqldb"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/tuikittest"
)

func TestUsedByHostsSharePaneAndNavigation(t *testing.T) {
	const metadataQuery = "SCHEMA_NAME(o.schema_id) COLLATE DATABASE_DEFAULT = @p1"
	for _, typ := range []NodeType{NodeTable, NodeView, NodeStoredProcedure, NodeFunction} {
		t.Run(nodeTypeName(typ), func(t *testing.T) {
			const definition = "SELECT 'owner definition';"
			const referenceDefinition = "CREATE VIEW sales.report AS SELECT 1;"
			name := "Example"
			responses := tablePaneResponses()
			if typ == NodeTable {
				name = idxTable
			} else {
				columns := typedColumnResp()
				columns.match, columns.arg = "c.object_id = OBJECT_ID(@p1)", "[sales].[Example]"
				responses = append(responses, moduleDefinitionResponse("[sales].[Example]", definition), columns)
			}
			responses = append(responses,
				fakeResponse{match: "sys.dm_sql_referencing_entities", arg: "[sales].[" + name + "]", cols: 5,
					rows: [][]driver.Value{{"sales", "report", "VIEW", false, false}}},
				fakeResponse{match: "FROM   sys.all_objects o", arg: "report", db: idxDatabase, cols: 10,
					rows: [][]driver.Value{{int64(1), "sales", "report", "V", "VIEW", "", "",
						treeFamilyCreated, treeFamilyCreated, false}}},
				moduleDefinitionResponse("[sales].[report]", referenceDefinition))
			sc, inst := newGConn(t, responses...)
			a := newTestApp()
			a.connections = append(a.connections, sc)
			owner := &explorerNode{label: "sales." + name, data: nodeData{
				Type: typ, DBName: idxDatabase, Schema: "sales", Name: name, FuncType: "FN", conn: sc,
			}}
			root := a.explorer.AddRoot("test", sc)
			root.Expanded = true
			a.explorer.SetChildren(root, []*explorerNode{owner})
			a.explorer.SetChildren(owner, a.fetchChildren(t.Context(), owner))
			var realFolder *explorerNode
			for _, child := range owner.Children {
				if child.data.Type == NodeUsedBy {
					realFolder = child
				}
			}
			if realFolder == nil {
				t.Fatal("object does not expose the shared Used by folder")
			}
			a.explorer.SetChildren(realFolder, a.fetchChildren(t.Context(), realFolder))
			browser := a.newDetailBrowser()
			a.detailBrowser = browser
			t.Cleanup(browser.Close)
			browser.SetBounds(0, 0, 110, 35)
			browser.SetActive(true)
			browser.ShowNodeDetails(a, owner)
			drainUntil(t, a, func() bool {
				return browser.run.Idle() && browser.objectPane.child.run.Idle()
			}, "owner details")
			pane := browser.objectPane
			row := slices.IndexFunc(browser.rowObjs, func(n nodeData) bool { return n.Type == NodeUsedBy })
			if row < 0 || pane.child.grid.Bounds().H == 0 {
				t.Fatal("Used by does not use the shared lower grid")
			}
			if typ != NodeTable && (pane.definition == nil || pane.definition.Text() != definition ||
				pane.config.definitionOnly || pane.definition.Bounds() == browser.bodyRect()) {
				t.Fatal("SQL module did not retain its definition beside the common selector")
			}
			browser.Draw(core.NewBuffer(110, 35))
			if typ == NodeTable {
				r := browser.grid.Bounds()
				browser.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+2+row, tcell.Button1, 0))
				browser.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+2+row, tcell.ButtonNone, 0))
			} else {
				if browser.grid.Bounds().W != 0 || pane.definition.Bounds() != pane.split.FirstRect() {
					t.Fatal("module selector remained beside full-width source")
				}
				pane.tabs.SetActiveIndex(row)
			}
			drainUntil(t, a, pane.child.run.Idle, "clicked Used by")
			want := [][]string{{"sales.report", "View", formatSQLDate(treeFamilyCreated), formatSQLDate(treeFamilyCreated)}}
			if !slices.Equal(pane.child.base.cols, []string{"Name", "Type", "Created", "Modified"}) ||
				!slices.EqualFunc(pane.child.base.rows, want, slices.Equal) {
				t.Fatalf("shared Used by details = %v %v", pane.child.base.cols, pane.child.base.rows)
			}
			steps := len(pane.tabStops())
			if pane.summary != nil {
				steps += len(pane.summary.Rows())
			}
			for range steps {
				if pane.childFocused {
					break
				}
				browser.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
			}
			if !pane.child.grid.Focused() {
				t.Fatal("normal Tab routing did not focus the dependency grid")
			}
			before := len(inst.Reads(metadataQuery))
			browser.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
			drainUntil(t, a, func() bool { return browser.run.Idle() && pane.child.run.Idle() }, "Used by refresh")
			if pane.child.currentNode.data.Type != NodeUsedBy ||
				len(inst.Reads(metadataQuery)) != before+1 {
				t.Fatalf("normal F5 routing: child=%s metadata reads=%d, want %d",
					nodeTypeName(pane.child.currentNode.data.Type), len(inst.Reads(metadataQuery)), before+1)
			}
			pane.child.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
			drainUntil(t, a, func() bool {
				return browser.currentNode.data.Type == NodeUsedByObject && browser.run.Idle()
			}, "reference definition")
			if browser.currentNode.data.Type != NodeUsedByObject || browser.objectPane.definition == nil ||
				browser.objectPane.definition.Text() != referenceDefinition ||
				hasChildren(browser.currentNode.data.Type) || objectOpFor(browser.currentNode.data.Type) != nil {
				t.Fatal("normal Enter routing did not open the same read-only reference definition")
			}
		})
	}
}

func TestUsedByRefreshOpensNewReferenceFromLoadedEmptyFolder(t *testing.T) {
	const definition = "SELECT 'owner definition';"
	const referenceDefinition = "CREATE VIEW sales.report AS SELECT 1;"
	const dependencyQuery = "sys.dm_sql_referencing_entities"
	responses := []fakeResponse{
		dbByNameResp(idxDatabase, 5),
		moduleDefinitionResponse("[sales].[Example]", definition),
		{match: dependencyQuery, cols: 5},
		{match: "HAS_PERMS_BY_NAME(DB_NAME(), 'DATABASE', @p1)", arg: "VIEW DEFINITION",
			cols: 1, rows: [][]driver.Value{{true}}},
		{match: "FROM   sys.all_objects o", arg: "report", db: idxDatabase, cols: 10,
			rows: [][]driver.Value{{int64(1), "sales", "report", "V", "VIEW", "", "",
				treeFamilyCreated, treeFamilyCreated, false}}},
		moduleDefinitionResponse("[sales].[report]", referenceDefinition),
	}
	sc, inst := newGConn(t, responses...)
	a := newTestApp()
	a.connections = append(a.connections, sc)
	root := a.explorer.AddRoot("test", sc)
	root.Expanded = true
	owner := &explorerNode{label: "sales.Example", data: nodeData{
		Type: NodeStoredProcedure, DBName: idxDatabase, Schema: "sales", Name: "Example", conn: sc,
	}}
	a.explorer.SetChildren(root, []*explorerNode{owner})
	a.explorer.SetChildren(owner, a.fetchChildren(t.Context(), owner))
	folder := findDescendantByType(owner, NodeUsedBy)
	if folder == nil {
		t.Fatal("procedure has no Used by folder")
	}
	folder.Expanded = true
	a.explorer.SetChildren(folder, a.fetchChildren(t.Context(), folder))
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	t.Cleanup(browser.Close)
	browser.SetBounds(0, 0, 110, 35)
	browser.SetActive(true)
	browser.ShowNodeDetails(a, owner)
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "initial empty Used by")
	if !folder.Loaded || len(folder.Children) != 0 || !browser.objectPane.usedByHidden {
		t.Fatal("fixture did not start with a loaded empty tree folder and source-only Details")
	}

	responses[2].rows = [][]driver.Value{{"sales", "report", "VIEW", false, false}}
	inst.Rescript(responses)
	browser.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "new Used by reference")
	pane := browser.objectPane
	if pane.usedByHidden || len(pane.child.base.rows) != 1 || pane.child.base.rows[0][0] != "sales.report" {
		t.Fatal("Details F5 did not reveal the new reference")
	}
	for range len(pane.tabStops()) {
		if pane.childFocused {
			break
		}
		browser.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	}
	if !pane.child.grid.Focused() {
		t.Fatal("new dependency grid did not receive focus")
	}
	pane.child.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	drainUntil(t, a, func() bool {
		return browser.currentNode.data.Type == NodeUsedByObject && browser.run.Idle()
	}, "fresh reference definition")
	if selected := a.explorer.Selected(); selected.Parent != folder || selected.data.Name != "report" ||
		browser.objectPane.definition == nil || browser.objectPane.definition.Text() != referenceDefinition {
		t.Fatal("fresh reference did not open its definition under the original Used by folder")
	}
}

func TestUsedByExplorerRefreshReusesFreshTree(t *testing.T) {
	const dependencyQuery = "sys.dm_sql_referencing_entities"
	const referenceDefinition = "CREATE VIEW sales.report AS SELECT 1;"
	sc, inst := newGConn(t, dbByNameResp(idxDatabase, 5),
		fakeResponse{match: dependencyQuery, cols: 5,
			rows: [][]driver.Value{{"sales", "report", "VIEW", false, false}}},
		fakeResponse{match: "FROM   sys.all_objects o", arg: "report", cols: 10,
			rows: [][]driver.Value{{int64(1), "sales", "report", "V", "VIEW", "", "",
				treeFamilyCreated, treeFamilyCreated, false}}},
		moduleDefinitionResponse("[sales].[report]", referenceDefinition))
	a := newTestApp()
	a.connections = append(a.connections, sc)
	root := a.explorer.AddRoot("test", sc)
	root.Expanded = true
	owner := &explorerNode{label: "sales.Example", Expanded: true, data: nodeData{
		Type: NodeStoredProcedure, DBName: idxDatabase, Schema: "sales", Name: "Example", conn: sc,
	}}
	folder := &explorerNode{label: "Used by", Expanded: true, data: nodeData{
		Type: NodeUsedBy, DBName: idxDatabase, Schema: "sales", Name: "Example", conn: sc,
	}}
	a.explorer.SetChildren(root, []*explorerNode{owner})
	a.explorer.SetChildren(owner, []*explorerNode{folder})
	a.explorer.SetChildren(folder, a.fetchChildren(t.Context(), folder))
	a.explorer.tree.Select(folder)
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	t.Cleanup(browser.Close)
	browser.SetBounds(0, 0, 110, 35)
	browser.SetActive(true)
	browser.ShowNodeDetails(a, folder)
	drainUntil(t, a, browser.run.Idle, "initial Used by folder")
	old := folder.Children[0]
	a.explorer.RefreshSelected()
	drainUntil(t, a, func() bool {
		return folder.Loaded && len(folder.Children) == 1 && folder.Children[0] != old && browser.run.Idle()
	}, "Explorer and Details refresh")
	fresh := folder.Children[0]
	reads := len(inst.Reads(dependencyQuery))
	inst.Rescript([]fakeResponse{
		dbByNameResp(idxDatabase, 5),
		{match: dependencyQuery, err: errors.New("unnecessary dependency read failed")},
		moduleDefinitionResponse("[sales].[report]", referenceDefinition),
	})
	browser.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	drainUntil(t, a, func() bool {
		return browser.currentNode.data.Type == NodeUsedByObject && browser.run.Idle()
	}, "already refreshed reference definition")
	if a.explorer.Selected() != fresh || len(inst.Reads(dependencyQuery)) != reads ||
		browser.objectPane.definition == nil || browser.objectPane.definition.Text() != referenceDefinition {
		t.Fatal("Enter discarded the fresh tree child or performed another dependency-list read")
	}
}

func TestUsedByDrillRetriesFailedExplorerRefresh(t *testing.T) {
	const dependencyQuery = "sys.dm_sql_referencing_entities"
	const definition = "CREATE VIEW sales.report AS SELECT 1;"
	responses := []fakeResponse{
		dbByNameResp(idxDatabase, 5),
		{match: dependencyQuery, cols: 5,
			rows: [][]driver.Value{{"sales", "report", "VIEW", false, false}}},
		{match: "FROM   sys.all_objects o", arg: "report", cols: 10,
			rows: [][]driver.Value{{int64(1), "sales", "report", "V", "VIEW", "", "",
				treeFamilyCreated, treeFamilyCreated, false}}},
		moduleDefinitionResponse("[sales].[report]", definition),
	}
	sc, inst := newGConn(t, responses...)
	a := newTestApp()
	a.connections = append(a.connections, sc)
	root := a.explorer.AddRoot("test", sc)
	root.Expanded = true
	folder := &explorerNode{label: "Used by", Expanded: true, data: nodeData{
		Type: NodeUsedBy, DBName: idxDatabase, Schema: "sales", Name: "Example", conn: sc,
	}}
	a.explorer.SetChildren(root, []*explorerNode{folder})
	a.explorer.SetChildren(folder, a.fetchChildren(t.Context(), folder))
	a.explorer.tree.Select(folder)
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	t.Cleanup(browser.Close)
	browser.SetBounds(0, 0, 110, 35)
	browser.SetActive(true)
	failed := slices.Clone(responses)
	failed[1].err = errors.New("tree dependencies temporarily unavailable")
	inst.Rescript(failed)
	a.explorer.RefreshSelected()
	drainUntil(t, a, func() bool {
		return folder.Loaded && len(folder.Children) == 1 && folder.Children[0].data.Type == NodeError
	}, "failed Used by Explorer refresh")
	inst.Rescript(responses)
	browser.ShowNodeDetails(a, folder)
	drainUntil(t, a, browser.run.Idle, "recovered Used by Details")
	if len(browser.base.rows) != 1 || browser.base.rows[0][0] != "sales.report" {
		t.Fatal("Details did not recover its visible reference")
	}
	reads := len(inst.Reads(dependencyQuery))
	browser.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	drainUntil(t, a, func() bool {
		return folder.load.Idle() && browser.run.Idle() && a.explorer.drill == nil
	}, "retry and open the visible reference")
	selected := a.explorer.Selected()
	if selected == nil || selected.data.Type != NodeUsedByObject || selected.Parent != folder ||
		browser.objectPane == nil || browser.objectPane.definition.Text() != definition ||
		len(inst.Reads(dependencyQuery)) != reads+1 {
		t.Fatal("Enter did not retry the failed tree exactly once and open the visible reference")
	}
}

func TestUsedByDetailsShowsObjectMetadata(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		t.Run(map[bool]string{false: "SQL Server", true: "Fabric"}[fabric], func(t *testing.T) {
			query := "sys.dm_sql_referencing_entities"
			if fabric {
				query = "sys.sql_expression_dependencies sed"
			}
			deps := fakeResponse{match: query, db: "appdb", cols: 5}
			responses := []fakeResponse{dbByNameResp("appdb", 5)}
			var want [][]string
			created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
			for i, object := range []struct{ name, typ, desc, label string }{
				{"report", "V", "VIEW", "View"},
				{"process", "P", "SQL_STORED_PROCEDURE", "Stored Procedure"},
				{"lines", "IF", "SQL_INLINE_TABLE_VALUED_FUNCTION", "Function"},
				{"audit", "TR", "SQL_TRIGGER", "Trigger"},
				{"related", "U", "USER_TABLE", "Table"},
			} {
				start := created.Add(time.Duration(i) * time.Hour)
				modified := start.Add(24 * time.Hour)
				deps.rows = append(deps.rows, []driver.Value{"sales", object.name, object.desc, false, false})
				responses = append(responses, fakeResponse{
					match: "FROM   sys.all_objects o", arg: object.name, db: "appdb", cols: 10,
					rows: [][]driver.Value{{int64(i + 1), "sales", object.name, object.typ, object.desc,
						"", "", start, modified, false}},
				})
				want = append(want, []string{"sales." + object.name, object.label,
					formatSQLDate(start), formatSQLDate(modified)})
			}
			sc, inst := newGConnFabric(t, fabric, append(responses, deps)...)
			a := newTestApp()
			a.connections = append(a.connections, sc)
			browser := a.newDetailBrowser()
			t.Cleanup(browser.Close)
			browser.embedded = true
			browser.SetBounds(0, 0, 110, 30)
			owner := &explorerNode{data: nodeData{
				Type: NodeTable, DBName: "appdb", Schema: "sales", Name: "Orders", conn: sc,
			}}
			node := &explorerNode{label: "Used by", Parent: owner, data: nodeData{
				Type: NodeUsedBy, DBName: "appdb", Schema: "sales", Name: "Orders", conn: sc,
			}}
			for range 2 {
				browser.ShowNodeDetails(a, node)
				drainUntil(t, a, browser.run.Idle, "Used by metadata")
				if !slices.Equal(browser.base.cols, []string{"Name", "Type", "Created", "Modified"}) ||
					!slices.EqualFunc(browser.base.rows, want, slices.Equal) {
					t.Fatalf("Used by = %v %v, want %v", browser.base.cols, browser.base.rows, want)
				}
				for i, obj := range browser.rowObjs {
					if obj.Type != NodeUsedByObject || obj.DBName != "appdb" || obj.Schema != "sales" ||
						"sales."+obj.Name != want[i][0] || objectOpFor(obj.Type) != nil {
						t.Fatalf("reference identity or read-only behavior changed: %+v", obj)
					}
				}
			}
			if len(browser.rowObjs) != len(want) || len(inst.Reads(query)) != 1 ||
				len(inst.Reads("FROM   sys.all_objects o")) != len(want) ||
				len(inst.Reads("OBJECT_DEFINITION")) != 0 {
				t.Fatal("metadata fetch lost references, bypassed its cache or fetched definitions")
			}
		})
	}
}

func TestUsedByDetailsEmptyDoesNotFetchMetadata(t *testing.T) {
	for _, visible := range []bool{false, true} {
		t.Run(map[bool]string{false: "hidden", true: "empty"}[visible], func(t *testing.T) {
			sc, inst := newGConn(t, dbByNameResp("appdb", 5),
				fakeResponse{match: "sys.dm_sql_referencing_entities", cols: 5},
				fakeResponse{match: "HAS_PERMS_BY_NAME(DB_NAME(), 'DATABASE', @p1)", arg: "VIEW DEFINITION",
					cols: 1, rows: [][]driver.Value{{visible}}})
			a := newTestApp()
			a.connections = append(a.connections, sc)
			browser := a.newDetailBrowser()
			t.Cleanup(browser.Close)
			node := &explorerNode{label: "Used by", data: nodeData{
				Type: NodeUsedBy, DBName: "appdb", Schema: "sales", Name: "Orders", conn: sc,
			}}
			browser.ShowNodeDetails(a, node)
			drainUntil(t, a, browser.run.Idle, "empty Used by details")
			var want [][]string
			if !visible {
				want = [][]string{{"N/A", "", "", ""}}
			}
			if !slices.EqualFunc(browser.base.rows, want, slices.Equal) ||
				len(inst.Reads("FROM   sys.all_objects o")) != 0 {
				t.Fatalf("empty metadata fetch changed visibility behavior: %v", browser.base.rows)
			}
		})
	}
}

func TestUsedByDetailsUnavailableMetadataKeepsReferences(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"denied", mssql.Error{Number: 229, Class: 14, Message: "metadata denied"}},
		{"timeout", context.DeadlineExceeded},
		{"no-longer-visible", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, inst := newGConn(t, dbByNameResp("appdb", 5),
				fakeResponse{match: "sys.dm_sql_referencing_entities", cols: 5, rows: [][]driver.Value{
					{"sales", "report", "VIEW", false, false},
				}},
				fakeResponse{match: "FROM   sys.all_objects o", arg: "report", db: "appdb", cols: 10, err: tc.err})
			a := newTestApp()
			a.connections = append(a.connections, sc)
			browser := a.newDetailBrowser()
			t.Cleanup(browser.Close)
			node := &explorerNode{label: "Used by", data: nodeData{
				Type: NodeUsedBy, DBName: "appdb", Schema: "sales", Name: "Orders", conn: sc,
			}}
			browser.ShowNodeDetails(a, node)
			drainUntil(t, a, browser.run.Idle, "unavailable Used by metadata")
			want := [][]string{{"sales.report", "View", "N/A", "N/A"}}
			if !slices.EqualFunc(browser.base.rows, want, slices.Equal) || len(browser.rowObjs) != 1 {
				t.Fatalf("metadata failure hid its reference: %v", browser.base.rows)
			}
			if tc.name == "timeout" {
				if browser.cache[node] != nil {
					t.Fatal("temporary metadata failure was cached")
				}
				now := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
				inst.Rescript([]fakeResponse{dbByNameResp("appdb", 5),
					{match: "sys.dm_sql_referencing_entities", cols: 5, rows: [][]driver.Value{
						{"sales", "report", "VIEW", false, false},
					}},
					{match: "FROM   sys.all_objects o", arg: "report", cols: 10, rows: [][]driver.Value{
						{int64(1), "sales", "report", "V", "VIEW", "", "", now, now, false},
					}}})
				browser.ShowNodeDetails(a, node)
				drainUntil(t, a, browser.run.Idle, "recovered Used by metadata")
				if got := browser.base.rows[0]; got[2] != formatSQLDate(now) || got[3] != formatSQLDate(now) {
					t.Fatalf("metadata did not recover: %v", got)
				}
			} else {
				browser.ShowNodeDetails(a, node)
				if !slices.EqualFunc(browser.base.rows, want, slices.Equal) {
					t.Fatal("cached metadata failure hid its reference")
				}
			}
		})
	}
}

func TestUsedByDetailsPublishesBeforeMetadataAndCancelsOnSelection(t *testing.T) {
	gate := make(chan struct{})
	defer close(gate)
	sc, inst := newGConn(t, dbByNameResp("appdb", 5),
		fakeResponse{match: "sys.dm_sql_referencing_entities", cols: 5, rows: [][]driver.Value{
			{"sales", "report", "VIEW", false, false},
		}},
		fakeResponse{match: "FROM   sys.all_objects o", arg: "report", cols: 10, block: gate})
	a := newTestApp()
	a.connections = append(a.connections, sc)
	browser := a.newDetailBrowser()
	t.Cleanup(browser.Close)
	node := &explorerNode{label: "Used by", data: nodeData{
		Type: NodeUsedBy, DBName: "appdb", Schema: "sales", Name: "Orders", conn: sc,
	}}
	browser.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool {
		return len(browser.base.rows) == 1 && len(readContexts(inst, "FROM   sys.all_objects o")) == 1
	}, "references visible while dates load")
	if got := browser.base.rows[0]; len(got) != 4 || got[0] != "sales.report" || got[1] != "View" {
		t.Fatalf("references waited for metadata: %v", got)
	}
	ctx := readContexts(inst, "FROM   sys.all_objects o")[0]
	browser.ShowNodeDetails(a, &explorerNode{label: "other", data: nodeData{
		Type: NodeColumn, Name: "other", conn: sc,
	}})
	if ctx.Err() == nil || browser.cache[node] != nil {
		t.Fatal("selection change failed to cancel metadata or cached a partial list")
	}
}

func TestUsedByListsDependentsAsLeaves(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		t.Run(map[bool]string{false: "SQL Server", true: "Fabric"}[fabric], func(t *testing.T) {
			query := "sys.dm_sql_referencing_entities"
			if fabric {
				query = "sys.sql_expression_dependencies sed"
			}
			sc, inst := newGConnFabric(t, fabric, dbByNameResp("appdb", 5),
				fakeResponse{match: query, arg: "[sales].[Orders]", db: "appdb", cols: 5, rows: [][]driver.Value{
					{"reporting", "OrderSummary", "VIEW", false, false},
					{"sales", "ProcessOrder", "SQL_STORED_PROCEDURE", false, false},
					{"sales", "OrderLines", "SQL_INLINE_TABLE_VALUED_FUNCTION", true, false},
				}})
			a := newTestApp()
			node := &explorerNode{data: nodeData{
				Type: NodeUsedBy, DBName: "appdb", Schema: "sales", Name: "Orders", conn: sc,
			}}
			children, err := childLoaders[NodeUsedBy](loaderCtx{ctx: t.Context(), sc: sc}, node)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"reporting.OrderSummary", "sales.ProcessOrder", "sales.OrderLines"}
			if !slices.Equal(labelsOfNodes(children), want) {
				t.Fatalf("Used by = %v, want %v", labelsOfNodes(children), want)
			}
			for _, child := range children {
				if child.data.Type != NodeUsedByObject || hasChildren(child.data.Type) ||
					child.data.DBName != "appdb" || child.data.conn != sc {
					t.Errorf("dependency is not an owned leaf: %+v", child.data)
				}
				if got := a.fetchChildren(t.Context(), child); len(got) != 0 {
					t.Errorf("%s expanded to %v", child.label, got)
				}
				if objectOpFor(child.data.Type) != nil {
					t.Error("dependency reference inherited object write operations")
				}
			}
			for i, target := range []nodeData{
				{Type: NodeView}, {Type: NodeStoredProcedure},
				{Type: NodeFunction, FuncType: gosmo.FunctionTypeInlineTable},
			} {
				for _, style := range config.AllIconStyles() {
					if got, want := nodeIcon(children[i].data, style, false), nodeIcon(target, style, false); got != want {
						t.Errorf("%s style %v icon = %q, want %q", children[i].label, style, got, want)
					}
				}
			}
			if len(inst.Reads(query)) != 1 || len(inst.Reads("OBJECT_DEFINITION")) != 0 {
				t.Fatal("listing dependencies read definitions or duplicated its listing")
			}
		})
	}
}

func TestUsedByEmptyChecksMetadataVisibility(t *testing.T) {
	for _, allowed := range []bool{false, true} {
		t.Run(map[bool]string{false: "hidden", true: "empty"}[allowed], func(t *testing.T) {
			sc, _ := newGConn(t, dbByNameResp("appdb", 5),
				fakeResponse{match: "sys.dm_sql_referencing_entities", cols: 5},
				fakeResponse{match: "HAS_PERMS_BY_NAME(DB_NAME(), 'DATABASE', @p1)", arg: "VIEW DEFINITION",
					cols: 1, rows: [][]driver.Value{{allowed}}})
			node := &explorerNode{data: nodeData{Type: NodeUsedBy, DBName: "appdb", Schema: "sales", Name: "Orders"}}
			children, err := loadUsedByChildren(loaderCtx{ctx: t.Context(), sc: sc}, node)
			if err != nil {
				t.Fatal(err)
			}
			if allowed && len(children) != 0 {
				t.Fatalf("empty Used by = %v", labelsOfNodes(children))
			}
			if !allowed && (len(children) != 1 || children[0].label != "N/A" || children[0].data.Type != NodeError) {
				t.Fatalf("hidden dependencies = %v, want N/A", labelsOfNodes(children))
			}
		})
	}
}

func TestUsedByDefinitionOnly(t *testing.T) {
	for _, tc := range []struct {
		desc      string
		predicate string
	}{
		{"VIEW", "o.type = 'V'"},
		{"SQL_STORED_PROCEDURE", "o.type IN ('P','PC')"},
		{"SQL_SCALAR_FUNCTION", "o.type IN ('FN','TF','IF','FS','FT','XF')"},
		{"SQL_INLINE_TABLE_VALUED_FUNCTION", "o.type IN ('FN','TF','IF','FS','FT','XF')"},
		{"SQL_TABLE_VALUED_FUNCTION", "o.type IN ('FN','TF','IF','FS','FT','XF')"},
		{"SQL_TRIGGER", "o.type IN ('TR','TA')"},
	} {
		t.Run(tc.desc, func(t *testing.T) {
			const body = "\nCREATE VIEW sales.report AS SELECT 1;\n"
			response := moduleDefinitionResponse("[sales].[report]", body)
			response.match = tc.predicate
			sc, inst := newGConn(t, dbByNameResp("appdb", 5), response)
			a := newTestApp()
			a.connections = append(a.connections, sc)
			browser := a.newDetailBrowser()
			t.Cleanup(browser.Close)
			browser.SetBounds(0, 0, 100, 30)
			node := &explorerNode{label: "sales.report", data: nodeData{
				Type: NodeUsedByObject, DependencyType: tc.desc, DBName: "appdb", Schema: "sales", Name: "report", conn: sc,
			}}
			browser.ShowNodeDetails(a, node)
			drainUntil(t, a, browser.run.Idle, "dependency definition")
			pane := browser.objectPane
			if pane == nil || pane.definition == nil || pane.definition.Text() != body ||
				browser.grid.Bounds().W != 0 || pane.child.grid.Bounds().W != 0 {
				t.Fatal("dependency did not show only its SQL definition")
			}
			browser.SetActive(true)
			pane.definition.SelectAll()
			browser.HandleKey(tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone))
			if pane.definition.Text() != body {
				t.Error("dependency definition is editable")
			}
			browser.Draw(core.NewBuffer(100, 30))
			if len(inst.Reads("OBJECT_DEFINITION")) != 1 {
				t.Fatal("definition was not loaded exactly once")
			}
		})
	}
}

func TestUsedByUnavailableDefinitionIsNA(t *testing.T) {
	for _, tc := range []struct {
		name string
		body driver.Value
		err  error
	}{
		{"hidden-or-encrypted", nil, nil},
		{"blank", " \r\n ", nil},
		{"denied", nil, mssql.Error{Number: 229, Class: 14, Message: "VIEW DEFINITION denied"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := moduleDefinitionResponse("[sales].[report]", tc.body)
			response.err = tc.err
			sc, _ := newGConn(t, dbByNameResp("appdb", 5), response)
			node := &explorerNode{data: nodeData{
				Type: NodeUsedByObject, DependencyType: "VIEW", DBName: "appdb", Schema: "sales", Name: "report",
			}}
			rows, err := usedByDefinitionRows(t.Context(), sc, node)
			if !slices.EqualFunc(rows, [][]string{{"Definition", "N/A"}}, slices.Equal) {
				t.Fatalf("unavailable definition = %v, want only N/A", rows)
			}
			if (err == nil) != (tc.err == nil) {
				t.Errorf("error = %v, want %v", err, tc.err)
			}
			if tc.err != nil {
				var denied mssql.Error
				if !errors.As(err, &denied) || denied.Number != 229 {
					t.Errorf("definition error did not preserve the permission denial: %v", err)
				}
			}
			node.data.conn = sc
			a := newTestApp()
			a.connections = append(a.connections, sc)
			browser := a.newDetailBrowser()
			t.Cleanup(browser.Close)
			browser.SetBounds(0, 0, 100, 30)
			browser.ShowNodeDetails(a, node)
			drainUntil(t, a, browser.run.Idle, "unavailable dependency definition")
			if browser.objectPane == nil || browser.objectPane.definition == nil ||
				browser.objectPane.definition.Text() != "N/A" {
				t.Fatal("unavailable definition did not render as exactly N/A")
			}
		})
	}
}

func TestUsedByTreeClickShowsDefinitionWithoutExpanding(t *testing.T) {
	const body = "CREATE VIEW sales.report AS SELECT * FROM sales.Orders;"
	responses := append(capabilityResponses(true, nil, nil, nil, nil),
		dbByNameResp("appdb", 5),
		fakeResponse{match: "sys.dm_sql_referencing_entities", cols: 5, rows: [][]driver.Value{
			{"sales", "report", "VIEW", false, false},
		}},
		moduleDefinitionResponse("[sales].[report]", body))
	sc, inst := newGConn(t, responses...)
	sc.DatabaseCapabilities(t.Context(), "appdb")
	a := newTestApp()
	a.connections = append(a.connections, sc)
	oe := a.explorer
	oe.SetBounds(0, 0, 40, 30)
	root := oe.AddRoot("test", sc)
	root.Expanded = true
	folder := &explorerNode{label: "Used by", data: nodeData{
		Type: NodeUsedBy, DBName: "appdb", Schema: "sales", Name: "Orders", conn: sc,
	}}
	oe.SetChildren(root, []*explorerNode{folder})
	folder.Expanded = true
	children := a.fetchChildren(t.Context(), folder)
	if len(children) != 1 || children[0].data.Type != NodeUsedByObject {
		t.Fatalf("dependency listing = %v", labelsOfNodes(children))
	}
	child := children[0]
	oe.SetChildren(folder, children)
	a.detailBrowser = a.newDetailBrowser()
	browser := a.detailBrowser
	t.Cleanup(browser.Close)
	browser.SetBounds(40, 0, 70, 30)
	screen := tuikittest.NewScreen(110, 30)
	oe.Draw(screen)
	y := -1
	for row := range 30 {
		if oe.NodeAt(20, row) == child {
			y = row
			break
		}
	}
	if y < 0 {
		t.Fatal("dependency was not drawn in the tree")
	}
	oe.HandleMouse(tcell.NewEventMouse(20, y, tcell.Button1, 0))
	oe.HandleMouse(tcell.NewEventMouse(20, y, tcell.ButtonNone, 0))
	drainUntil(t, a, browser.run.Idle, "clicked dependency")
	if oe.Selected() != child || browser.objectPane == nil ||
		browser.objectPane.definition == nil || browser.objectPane.definition.Text() != body {
		t.Fatal("one tree click did not select the reference and show its definition")
	}
	oe.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", 0))
	if child.Expanded || len(child.Children) != 0 || oe.Selected() != child {
		t.Fatal("dependency reference expanded or navigated to child folders")
	}
	if len(inst.Reads("OBJECT_DEFINITION")) != 1 {
		t.Fatal("one click did not load exactly one definition")
	}
}

func TestUsedByDefinitionRecoversAfterTemporaryFailure(t *testing.T) {
	response := moduleDefinitionResponse("[sales].[report]", nil)
	response.err = context.DeadlineExceeded
	sc, inst := newGConn(t, dbByNameResp("appdb", 5), response)
	a := newTestApp()
	a.connections = append(a.connections, sc)
	browser := a.newDetailBrowser()
	t.Cleanup(browser.Close)
	browser.SetBounds(0, 0, 100, 30)
	node := &explorerNode{label: "sales.report", data: nodeData{
		Type: NodeUsedByObject, DependencyType: "VIEW", DBName: "appdb", Schema: "sales", Name: "report", conn: sc,
	}}
	browser.ShowNodeDetails(a, node)
	drainUntil(t, a, browser.run.Idle, "temporary dependency definition failure")
	if browser.objectPane == nil || browser.objectPane.definition == nil ||
		browser.objectPane.definition.Text() != "N/A" {
		t.Fatal("temporary definition failure did not render as N/A")
	}
	if browser.cache[node] != nil {
		t.Fatal("temporary failure permanently cached N/A")
	}

	const body = "CREATE VIEW sales.report AS SELECT * FROM sales.Orders;"
	inst.Rescript([]fakeResponse{dbByNameResp("appdb", 5), moduleDefinitionResponse("[sales].[report]", body)})
	browser.ShowNodeDetails(a, node)
	drainUntil(t, a, browser.run.Idle, "recovered dependency definition")
	if browser.objectPane.definition.Text() != body || browser.cache[node] == nil {
		t.Fatal("revisiting did not replace temporary N/A with the recovered definition")
	}
}

func TestUsedByRefreshKeepsReferenceUnderOwningTable(t *testing.T) {
	st := newSelectionTree(t)
	folders := make([]*explorerNode, 2)
	refs := make([]*explorerNode, 2)
	for i, table := range []string{"Orders", "ArchivedOrders"} {
		folders[i] = &explorerNode{label: "Used by", Expanded: true, data: nodeData{
			Type: NodeUsedBy, Schema: "sales", Name: table, conn: st.sc,
		}}
		refs[i] = &explorerNode{label: "reporting.report", data: nodeData{
			Type: NodeUsedByObject, DependencyType: "VIEW", Schema: "reporting", Name: "report", conn: st.sc,
		}}
	}
	st.a.explorer.SetChildren(st.root, folders)
	for i, folder := range folders {
		st.a.explorer.SetChildren(folder, []*explorerNode{refs[i]})
	}
	if !sameObject(refs[0], refs[1]) {
		t.Fatal("fixture does not contain two references to the same database object")
	}
	st.selectNode(t, refs[1])
	replacement := &explorerNode{label: refs[1].label, data: refs[1].data}
	st.reload(folders[1], replacement)
	if st.a.explorer.Selected() != replacement || replacement.Parent != folders[1] {
		t.Fatal("refresh moved selection to the same reference under another table")
	}
}
