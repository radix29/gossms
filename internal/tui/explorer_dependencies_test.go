package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"testing"

	"github.com/gdamore/tcell/v3"
	mssql "github.com/microsoft/go-mssqldb"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/tuikittest"
)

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
