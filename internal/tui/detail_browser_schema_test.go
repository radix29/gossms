package tui

import (
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	mssql "github.com/microsoft/go-mssqldb"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

func schemaDetailResponses() []fakeResponse {
	tables := tablesListResp(tableRow(1, "sales", "Orders"))
	tables.arg, tables.db = "sales", "appdb"
	return []fakeResponse{
		dbByNameResp("appdb", 5),
		{match: "WHERE  s.name = @p1", arg: "sales", db: "appdb", cols: 3,
			rows: [][]driver.Value{{"sales", int64(7), "schema_owner"}}},
		tables,
		{match: "FROM   sys.views o", db: "appdb", cols: 6, rows: [][]driver.Value{
			{int64(2), "sales", "Report", treeFamilyCreated, treeFamilyCreated, false},
			{int64(3), "Sales", "OtherCase", treeFamilyCreated, treeFamilyCreated, false},
			{int64(4), "other", "OtherSchema", treeFamilyCreated, treeFamilyCreated, false},
		}},
		{match: "FROM   sys.procedures o", db: "appdb", cols: 5, rows: [][]driver.Value{
			{int64(5), "sales", "Process", treeFamilyCreated, treeFamilyCreated},
			{int64(6), "other", "OtherProcess", treeFamilyCreated, treeFamilyCreated},
		}},
		{match: "o.type IN ('FN','TF','IF','FS','FT')", db: "appdb", cols: 6, rows: [][]driver.Value{
			{int64(7), "sales", "Scalar", treeFamilyCreated, treeFamilyCreated, "FN"},
			{int64(8), "sales", "Inline", treeFamilyCreated, treeFamilyCreated, "IF"},
			{int64(9), "sales", "Multi", treeFamilyCreated, treeFamilyCreated, "TF"},
			{int64(10), "sales", "CLRScalar", treeFamilyCreated, treeFamilyCreated, "FS"},
			{int64(11), "sales", "CLRTable", treeFamilyCreated, treeFamilyCreated, "FT"},
			{int64(12), "other", "OtherFunction", treeFamilyCreated, treeFamilyCreated, "FN"},
		}},
		{match: "o.type = 'XF'", db: "appdb", cols: 6, rows: [][]driver.Value{
			{int64(13), "sales", "External", treeFamilyCreated, treeFamilyCreated, "XF"},
			{int64(14), "other", "OtherExternal", treeFamilyCreated, treeFamilyCreated, "XF"},
		}},
		{match: "dp.class_desc = 'SCHEMA' AND dp.major_id = SCHEMA_ID(@p1)", arg: "sales", db: "appdb", cols: 5,
			rows: [][]driver.Value{
				{"report_reader", "DATABASE_ROLE", "dbo", "SELECT", "GRANT"},
				{"restricted_user", "SQL_USER", "dbo", "INSERT", "DENY"},
			}},
	}
}

func TestSchemaDetailsReportsSystemStatus(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   int64
		want string
	}{
		{"sales", 7, "False"},
		{"sys", 4, "True"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			responses := schemaDetailResponses()[:2]
			responses[1].arg = tc.name
			responses[1].rows = [][]driver.Value{{tc.name, tc.id, "schema_owner"}}
			sc, _ := newGConn(t, responses...)
			node := &explorerNode{label: tc.name, data: nodeData{
				Type: NodeSchema, DBName: "appdb", Name: tc.name, conn: sc,
			}}
			rows, err := schemaSummaryRows(t.Context(), sc, node)
			if err != nil {
				t.Fatal(err)
			}
			if got := tablePaneValue(rows, "Is System"); got != tc.want {
				t.Fatalf("Is System = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSchemaDetailsReusesPaneAndListsOnlyItsObjects(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		t.Run(map[bool]string{false: "SQL Server", true: "Fabric"}[fabric], func(t *testing.T) {
			sc, inst := newGConnFabric(t, fabric, schemaDetailResponses()...)
			a := newTestApp()
			a.connections = append(a.connections, sc)
			a.groupBySchema = true
			browser := a.newDetailBrowser()
			t.Cleanup(browser.Close)
			browser.SetBounds(0, 0, 100, 35)
			node := &explorerNode{label: "sales", data: nodeData{
				Type: NodeSchema, DBName: "appdb", Schema: "sales", Name: "sales", conn: sc,
			}}
			root := a.explorer.AddRoot("test", sc)
			a.explorer.SetChildren(root, []*explorerNode{node})
			browser.ShowNodeDetails(a, node)
			wantProperties := []string{"Name", "Schema ID", "Owner", "Is System"}
			checkProperties := func() {
				t.Helper()
				var labels []string
				for _, row := range browser.objectPane.properties {
					labels = append(labels, row[0])
				}
				if !slices.Equal(labels, wantProperties) {
					t.Fatalf("schema properties = %v, want %v", labels, wantProperties)
				}
			}
			if browser.objectPane == nil {
				t.Fatal("schema has no object detail pane")
			}
			checkProperties()
			drainUntil(t, a, func() bool {
				return browser.run.Idle() && (browser.objectPane == nil || browser.objectPane.child.run.Idle())
			}, "schema details")
			pane := browser.objectPane
			if pane == nil || pane.definition != nil || pane.propsRect.W == 0 || pane.child.grid.Bounds().W == 0 {
				t.Fatal("schema did not use the existing selector/properties/child-table layout")
			}
			if got := tablePaneValue(pane.properties, "Owner"); got != "schema_owner" {
				t.Fatalf("Owner = %q", got)
			}
			if got := tablePaneValue(pane.properties, "Schema ID"); got != "7" {
				t.Fatalf("Schema ID = %q", got)
			}
			checkProperties()
			wantFolders := []string{"Tables", "Views", "Procedures", "Functions", "Permissions"}
			var folders []string
			for _, row := range browser.base.rows {
				folders = append(folders, row[0])
			}
			if !slices.Equal(folders, wantFolders) || hasChildren(NodeSchema) {
				t.Fatalf("schema categories = %v; schema must remain a tree leaf", folders)
			}
			wantNames := [][]string{
				{"sales.Orders"}, {"sales.Report"}, {"sales.Process"},
				{"sales.Scalar", "sales.Inline", "sales.Multi", "sales.CLRScalar", "sales.CLRTable"},
				{"report_reader", "restricted_user"},
			}
			if fabric {
				wantNames[3] = append(wantNames[3], "sales.External")
			}
			for i, name := range wantFolders {
				if name == "Views" {
					browser.SetActive(true)
					browser.Draw(core.NewBuffer(100, 35))
					r := pane.tabs.Rects().Tabs
					x := r.X
					for x < r.Right() && pane.tabs.BarView().TabAt(x, r.Y) != i {
						x++
					}
					if x == r.Right() {
						t.Fatal("Views tab has no visible native mouse target")
					}
					browser.HandleMouse(tcell.NewEventMouse(x, r.Y, tcell.Button1, 0))
					browser.HandleMouse(tcell.NewEventMouse(x, r.Y, tcell.ButtonNone, 0))
				} else {
					selectTablePaneFolder(browser, i)
				}
				drainUntil(t, a, pane.child.run.Idle, name)
				var names []string
				for _, row := range pane.child.base.rows {
					names = append(names, row[0])
				}
				if !slices.Equal(names, wantNames[i]) {
					t.Fatalf("%s = %v, want %v", name, names, wantNames[i])
				}
				if len(pane.child.rowObjs) != 0 || a.enterDetailRow(pane.child, 0) || a.explorer.drill != nil {
					t.Fatalf("%s exposed object actions or drill-down", name)
				}
				if name == "Functions" {
					if got := pane.child.base.cols; !slices.Equal(got, []string{"Name", "Created", "Modified", "Type"}) {
						t.Fatalf("function columns = %v", got)
					}
					wantTypes := []string{"FN", "IF", "TF", "FS", "FT"}
					if fabric {
						wantTypes = append(wantTypes, "XF")
					}
					for j, typ := range wantTypes {
						if got := pane.child.base.rows[j][3]; got != typ {
							t.Fatalf("function type = %q, want %q", got, typ)
						}
					}
				}
			}
			for i, wantPerm := range [][]string{
				{"report_reader", "DATABASE_ROLE", "SELECT", "GRANT", "dbo"},
				{"restricted_user", "SQL_USER", "INSERT", "DENY", "dbo"},
			} {
				if !slices.Equal(pane.child.base.rows[i], wantPerm) {
					t.Fatalf("schema permission row %d = %v, want %v", i, pane.child.base.rows[i], wantPerm)
				}
			}
			if got := len(inst.Reads("o.type = 'XF'")); got != map[bool]int{false: 0, true: 1}[fabric] {
				t.Fatalf("external function listing reads = %d", got)
			}
			if len(inst.Reads("OBJECT_DEFINITION")) != 0 || len(inst.Reads("fn_my_permissions")) != 0 {
				t.Fatal("schema listing fetched definitions or effective permissions")
			}
		})
	}
}

func TestSchemaDetailsRefreshesSelectedCategory(t *testing.T) {
	sc, inst := newGConn(t, schemaDetailResponses()...)
	a := newTestApp()
	a.connections = append(a.connections, sc)
	browser := a.newDetailBrowser()
	t.Cleanup(browser.Close)
	browser.SetBounds(0, 0, 100, 35)
	node := &explorerNode{label: "sales", data: nodeData{
		Type: NodeSchema, DBName: "appdb", Schema: "sales", Name: "sales", conn: sc,
	}}
	browser.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && (browser.objectPane == nil || browser.objectPane.child.run.Idle())
	}, "schema details")
	if browser.objectPane == nil {
		t.Fatal("schema has no object detail pane")
	}
	selectTablePaneFolder(browser, 4)
	child := browser.objectPane.child
	drainUntil(t, a, child.run.Idle, "schema permissions")
	before := len(inst.Reads("dp.class_desc = 'SCHEMA'"))
	if before != 1 {
		t.Fatal("selected permissions were not loaded before refresh")
	}
	browser.RefreshCurrent(a)
	drainUntil(t, a, func() bool { return browser.run.Idle() && child.run.Idle() }, "schema refresh")
	if browser.objectPane.tabs.ActiveIndex() != 4 || len(inst.Reads("dp.class_desc = 'SCHEMA'")) != before+1 {
		t.Fatal("refresh did not retain and reload the selected schema category")
	}
}

func TestSchemaDetailsPermissionFailureKeepsProperties(t *testing.T) {
	responses := schemaDetailResponses()
	denied := mssql.Error{Number: 229, Class: 14, Message: "permission metadata denied"}
	responses[len(responses)-1].err = denied
	sc, _ := newGConn(t, responses...)
	a := newTestApp()
	a.connections = append(a.connections, sc)
	browser := a.newDetailBrowser()
	t.Cleanup(browser.Close)
	browser.SetBounds(0, 0, 100, 35)
	node := &explorerNode{label: "sales", data: nodeData{
		Type: NodeSchema, DBName: "appdb", Schema: "sales", Name: "sales", conn: sc,
	}}
	browser.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && (browser.objectPane == nil || browser.objectPane.child.run.Idle())
	}, "schema details")
	if browser.objectPane == nil {
		t.Fatal("schema has no object detail pane")
	}
	pane := browser.objectPane
	selectTablePaneFolder(browser, 4)
	drainUntil(t, a, pane.child.run.Idle, "denied schema permissions")
	result := pane.child.cache[pane.child.currentNode]
	var actual mssql.Error
	if result == nil || !errors.As(result.err, &actual) || actual.Number != 229 ||
		tablePaneValue(pane.properties, "Owner") != "schema_owner" || len(pane.child.rowObjs) != 0 {
		t.Fatal("permission failure was hidden or damaged the schema properties")
	}
}

func TestSchemaDetailsPermissionRefreshKeepsLogicalRow(t *testing.T) {
	for _, grantor := range []string{"dbo", "schema_owner"} {
		for _, change := range []string{"unchanged", "reordered", "state changed"} {
			for _, sorted := range []bool{false, true} {
				name := grantor + "/" + change
				if sorted {
					name += "/sorted"
				}
				t.Run(name, func(t *testing.T) {
					responses := schemaDetailResponses()
					rows := [][]driver.Value{
						{"audit_reader", "DATABASE_ROLE", "dbo", "UPDATE", "GRANT"},
						{"audit_reader", "DATABASE_ROLE", "schema_owner", "UPDATE", "GRANT"},
						{"report_reader", "DATABASE_ROLE", "dbo", "SELECT", "GRANT"},
						{"report_reader", "DATABASE_ROLE", "dbo", "UPDATE", "GRANT"},
						{"report_reader", "DATABASE_ROLE", "schema_owner", "UPDATE", "GRANT"},
					}
					responses[len(responses)-1].rows = rows
					sc, inst := newGConn(t, responses...)
					a := newTestApp()
					browser := a.newDetailBrowser()
					t.Cleanup(browser.Close)
					browser.SetBounds(0, 0, 100, 35)
					browser.SetActive(true)
					node := &explorerNode{label: "sales", data: nodeData{
						Type: NodeSchema, DBName: "appdb", Schema: "sales", Name: "sales", conn: sc,
					}}
					browser.ShowNodeDetails(a, node)
					drainUntil(t, a, func() bool {
						return browser.run.Idle() && browser.objectPane.child.run.Idle()
					}, "schema details")
					pane := browser.objectPane
					selectTablePaneFolder(browser, 4)
					child := pane.child
					drainUntil(t, a, child.run.Idle, "schema permissions")
					if sorted {
						child.grid.SortByColumn(4)
						child.grid.SortByColumn(4)
					}
					browser.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
					index := -1
					for row := range len(child.base.rows) {
						cells := child.grid.Row(row)
						if cells[0] == "report_reader" && cells[2] == "UPDATE" && cells[4] == grantor {
							index = row
							break
						}
					}
					if index < 0 {
						t.Fatal("fixture is missing the selected permission")
					}
					child.grid.SetSelectedRow(index)
					want := slices.Clone(child.grid.Row(index))
					switch change {
					case "reordered":
						slices.Reverse(rows)
					case "state changed":
						for _, row := range rows {
							if row[0] == "report_reader" && row[2] == grantor && row[3] == "UPDATE" {
								row[4] = "DENY"
							}
						}
						want[3] = "DENY"
					}
					inst.Rescript(responses)
					before := len(inst.Reads("dp.class_desc = 'SCHEMA'"))
					browser.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
					drainUntil(t, a, func() bool {
						return browser.run.Idle() && child.run.Idle()
					}, "schema permissions refresh")
					if len(inst.Reads("dp.class_desc = 'SCHEMA'")) != before+1 {
						t.Fatal("F5 did not refetch schema permissions")
					}
					if got := child.grid.Row(child.grid.SelectedRow()); !slices.Equal(got, want) {
						t.Fatalf("refresh selected %v, want %v", got, want)
					}
					if len(child.selectedRowObjects()) != 0 {
						t.Fatal("permission identity exposed actionable object rows")
					}
				})
			}
		}
	}
}

func TestSchemaDetailsObjectRefreshInvalidatesCombinedLists(t *testing.T) {
	for _, source := range []struct {
		typ, category NodeType
		schema        string
	}{
		{NodeTables, NodeTables, ""},
		{NodeFileTables, NodeTables, ""},
		{NodeExternalTables, NodeTables, ""},
		{NodeGraphTables, NodeTables, ""},
		{NodeViews, NodeViews, ""},
		{NodeStoredProcedures, NodeStoredProcedures, ""},
		{NodeFunctions, NodeFunctions, ""},
		{NodeExternalFunctions, NodeFunctions, ""},
		{NodeTable, NodeTables, "sales"},
		{NodeView, NodeViews, "sales"},
		{NodeStoredProcedure, NodeStoredProcedures, "sales"},
		{NodeFunction, NodeFunctions, "sales"},
		{NodeSchemaGroup, NodeViews, "sales"},
	} {
		t.Run(nodeTypeName(source.typ)+"/"+source.schema, func(t *testing.T) {
			sc, _ := newGConn(t)
			other, _ := newGConn(t)
			a := newTestApp()
			browser := NewDetailBrowser("Details")
			a.detailBrowser = browser
			t.Cleanup(browser.Close)
			sourceNode := &explorerNode{data: nodeData{
				Type: source.typ, DBName: "appdb", Schema: source.schema, conn: sc,
			}}
			if source.typ == NodeSchemaGroup {
				sourceNode.data.GroupOf = source.category
			}
			want := map[*explorerNode]bool{}
			for _, conn := range []*db.ServerConn{sc, other} {
				for _, database := range []string{"appdb", "otherdb"} {
					for _, schema := range []string{"sales", "Sales", "other"} {
						owner := &explorerNode{data: nodeData{
							Type: NodeSchema, DBName: database, Schema: schema, Name: schema, conn: conn,
						}}
						for _, category := range []NodeType{NodeTables, NodeViews, NodeStoredProcedures, NodeFunctions, NodeSchemaPermissions} {
							node := &explorerNode{Parent: owner, data: nodeData{
								Type: category, DBName: database, Schema: schema, conn: conn,
							}}
							want[node] = conn == sc && database == "appdb" && category == source.category &&
								(source.schema == "" || schema == source.schema)
						}
					}
				}
			}
			for _, action := range []string{"Refresh", "Properties Apply"} {
				for node := range want {
					browser.childCache[node] = &detailResult{}
				}
				if action == "Refresh" {
					browser.Invalidate(a, sourceNode)
				} else {
					d := &PropDialog{app: a, detailNode: sourceNode}
					d.staleDetails()
				}
				for node, stale := range want {
					if _, cached := browser.childCache[node]; cached == stale {
						t.Errorf("%s: type=%s db=%s schema=%s conn=%p cached=%v, want %v",
							action, nodeTypeName(node.data.Type), node.data.DBName, node.data.Schema, resolveConn(node), cached, !stale)
					}
				}
			}
		})
	}
}

func TestSchemaDetailsPrincipalWritesInvalidateOwnerAndPermissions(t *testing.T) {
	for _, typ := range []NodeType{NodeUser, NodeApplicationRole, NodeDatabaseRole} {
		t.Run(nodeTypeName(typ), func(t *testing.T) {
			sc, _ := newGConn(t)
			other, _ := newGConn(t)
			a := newTestApp()
			browser := NewDetailBrowser("Details")
			a.detailBrowser = browser
			t.Cleanup(browser.Close)
			want := map[*explorerNode]bool{}
			for _, conn := range []*db.ServerConn{sc, other} {
				for _, database := range []string{"appdb", "otherdb"} {
					owner := &explorerNode{data: nodeData{
						Type: NodeSchema, DBName: database, Schema: "sales", Name: "sales", conn: conn,
					}}
					browser.cache[owner] = &detailResult{}
					want[owner] = conn == sc && database == "appdb"
					for _, category := range []NodeType{NodeViews, NodeSchemaPermissions} {
						node := &explorerNode{Parent: owner, data: nodeData{
							Type: category, DBName: database, Schema: "sales", conn: conn,
						}}
						browser.childCache[node] = &detailResult{}
						want[node] = conn == sc && database == "appdb" && category == NodeSchemaPermissions
					}
				}
			}
			a.stalePrincipalDetails(sc, nodeData{Type: typ, DBName: "appdb"})
			for node, stale := range want {
				cache := browser.childCache
				if node.data.Type == NodeSchema {
					cache = browser.cache
				}
				if _, cached := cache[node]; cached == stale {
					t.Errorf("type=%s db=%s conn=%p cached=%v, want %v",
						nodeTypeName(node.data.Type), node.data.DBName, resolveConn(node), cached, !stale)
				}
			}
		})
	}
}

func TestSchemaDetailsTabsKeepPropertiesFullWidth(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	for _, palette := range []theme.Palette{theme.Default, theme.MCRetro} {
		theme.SetPalette(palette)
		sc, _ := newGConn(t, schemaDetailResponses()...)
		a := newTestApp()
		browser := a.newDetailBrowser()
		t.Cleanup(browser.Close)
		node := &explorerNode{label: "sales", data: nodeData{
			Type: NodeSchema, DBName: "appdb", Schema: "sales", Name: "sales", conn: sc,
		}}
		browser.SetBounds(0, 0, 64, 35)
		browser.ShowNodeDetails(a, node)
		drainUntil(t, a, func() bool {
			return browser.run.Idle() && browser.objectPane.child.run.Idle()
		}, "schema tab layout")
		for _, width := range []int{52, 64, 100} {
			browser.SetBounds(0, 0, width, 35)
			screen := core.NewBuffer(width, 35)
			p := browser.objectPane
			for i, label := range p.tabs.Labels {
				selectTablePaneFolder(browser, i)
				drainUntil(t, a, p.child.run.Idle, label)
				browser.Draw(screen)
				var top strings.Builder
				for y := p.propsRect.Y; y < p.propsRect.Bottom(); y++ {
					top.WriteString(screen.Row(y))
				}
				if p.propsRect.W != browser.bodyRect().W || !strings.Contains(top.String(), "schema_owner") ||
					!strings.Contains(screen.Row(p.tabs.Rects().Tabs.Y), label) {
					t.Fatalf("schema Properties/tab clipped at width %d:\n%s", width, strings.Join(screen.Rows(), "\n"))
				}
			}
		}
	}
}

func TestSchemaDetailsFolderReloadRefreshesVisibleCategoryOnce(t *testing.T) {
	sc, inst := newGConn(t, schemaDetailResponses()...)
	a := newTestApp()
	a.connections = append(a.connections, sc)
	node := &explorerNode{label: "sales", data: nodeData{
		Type: NodeSchema, DBName: "appdb", Schema: "sales", Name: "sales", conn: sc,
	}}
	folder := &explorerNode{label: "Views", data: nodeData{
		Type: NodeViews, DBName: "appdb", conn: sc,
	}}
	root := a.explorer.AddRoot("test", sc)
	a.explorer.SetChildren(root, []*explorerNode{node, folder})
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	t.Cleanup(browser.Close)
	browser.SetBounds(0, 0, 100, 35)
	browser.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "schema details")
	selectTablePaneFolder(browser, 1)
	child := browser.objectPane.child
	drainUntil(t, a, child.run.Idle, "schema views")
	before := len(inst.Reads("FROM   sys.views o"))
	if before != 1 {
		t.Fatal("schema views were not read before folder reload")
	}
	a.explorer.Reload(folder)
	drainUntil(t, a, func() bool { return browser.run.Idle() && child.run.Idle() }, "folder reload")
	if got := len(inst.Reads("FROM   sys.views o")); got != before+1 ||
		browser.objectPane.tabs.ActiveIndex() != 1 || child.currentNode.data.Type != NodeViews {
		t.Fatalf("folder reload: views reads=%d; selected category=%d", got, browser.objectPane.tabs.ActiveIndex())
	}
}
