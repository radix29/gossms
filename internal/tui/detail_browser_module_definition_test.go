package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func moduleDetailsResponses(responses ...fakeResponse) []fakeResponse {
	return append(responses,
		fakeResponse{match: "p.parameter_id = 0", cols: 16},
		fakeResponse{match: "sys.dm_sql_referencing_entities", cols: 5},
		fakeResponse{match: "sys.sql_expression_dependencies sed", cols: 5},
		fakeResponse{match: "HAS_PERMS_BY_NAME(DB_NAME(), 'DATABASE', @p1)", arg: "VIEW DEFINITION",
			cols: 1, rows: [][]driver.Value{{true}}})
}

func TestFabricFunctionDetailsParametersBeforeUsedBy(t *testing.T) {
	const body = "CREATE FUNCTION sales.Example(@input nvarchar(16), @count int) RETURNS int AS EXTERNAL NAME [Example];"
	const query = "p.parameter_id > 0"
	for _, state := range []string{"populated", "empty", "failed", "server error"} {
		t.Run(state, func(t *testing.T) {
			parameters := fakeResponse{match: query, arg: "Example", db: idxDatabase, cols: 16,
				rows: [][]driver.Value{
					{"@input", int64(1), "nvarchar", int64(32), int64(0), int64(0), false, false,
						"sys", false, "", "", false, int64(0), "", false},
					{"@count", int64(2), "int", int64(4), int64(10), int64(0), true, true,
						"sys", false, "", "", false, int64(0), "", false},
				}}
			if state == "empty" {
				parameters.rows = nil
			} else if state == "failed" {
				parameters.err = context.DeadlineExceeded
			} else if state == "server error" {
				parameters.err = errors.New("parameter metadata denied")
			}
			sc, inst := newGConnFabric(t, true, moduleDetailsResponses(
				dbByNameResp(idxDatabase, 5), moduleDefinitionResponse("[sales].[Example]", body),
				parameters,
			)...)
			a := newTestApp()
			browser := a.newDetailBrowser()
			t.Cleanup(browser.Close)
			browser.SetBounds(3, 3, 110, 35)
			browser.SetActive(true)
			node := &explorerNode{label: "Example", data: nodeData{
				Type: NodeFunction, FuncType: "XF", DBName: idxDatabase, Schema: idxSchema, Name: "Example", conn: sc,
			}}
			root := a.explorer.AddRoot("test", sc)
			a.explorer.SetChildren(root, []*explorerNode{node})
			browser.ShowNodeDetails(a, node)
			pane := browser.objectPane
			drainUntil(t, a, func() bool { return browser.run.Idle() && pane.child.run.Idle() }, "function parameters")
			if pane.tabs == nil || pane.tabs.ActiveContent() != pane.child ||
				pane.child.Bounds() != pane.tabs.Rects().Content {
				t.Fatal("function tabs did not host the actual shared child")
			}
			if strings.Join(pane.config.tabs, "|") != "Parameters|Used by" ||
				pane.definition.Text() != body || pane.detailTabsRect().H != 1 ||
				pane.child.grid.Bounds().H == 0 || browser.grid.Bounds().W != 0 ||
				nodeTypeName(pane.child.currentNode.data.Type) != "Parameters" {
				t.Fatal("external function did not show Parameters before Used by beneath the definition")
			}
			if state == "populated" {
				browser.grid.SetData([]string{"Unused selector"}, [][]string{{"Used by"}, {"Parameters"}})
				browser.grid.SetSelectedRow(1)
				pane.selectFolder()
				if pane.tabs.ActiveIndex() != 0 || pane.child.currentNode.data.Type != NodeFunctionParameters {
					t.Fatal("hidden selector still controlled the function's active page")
				}
				if a.enterDetailRow(pane.child, 0) || a.explorer.drill != nil ||
					len(pane.child.selectedRowObjects()) != 0 {
					t.Fatal("parameter metadata exposed object navigation or writes")
				}
				shown := 0
				pane.child.grid.OnShowValue = func(_ int, column, value string) bool {
					shown++
					if column != "Name" || value != "@input" {
						t.Fatalf("parameter Show Value = (%q, %q)", column, value)
					}
					return false
				}
				pane.child.grid.OnRowDoubleClick(0)
				if shown != 1 || a.explorer.drill != nil || !pane.child.grid.OverlayActive() {
					t.Fatal("parameter double-click swallowed Show Value")
				}
				screen := tuikittest.NewScreen(130, 45)
				browser.DrawContent(screen)
				browser.DrawOverlay(screen)
				var frame strings.Builder
				for y := range 45 {
					frame.WriteString(screen.Row(y))
				}
				if !strings.Contains(frame.String(), "Esc or Close to dismiss") {
					t.Fatal("the bound module child popup was not drawn through its owner")
				}
				browser.HandleMouse(tcell.NewEventMouse(5, 5, tcell.ButtonNone, 0))
				browser.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
				if pane.child.grid.OverlayActive() {
					t.Fatal("parameter Show Value did not close on Escape")
				}
				want := [][]string{{"@input", "nvarchar(16)", "No", "No"}, {"@count", "int", "Yes", "Yes"}}
				if len(pane.child.base.rows) != len(want) {
					t.Fatalf("parameter rows = %v", pane.child.base.rows)
				}
				for i, row := range want {
					if strings.Join(pane.child.base.rows[i], "|") != strings.Join(row, "|") {
						t.Fatalf("parameter row %d = %v, want %v", i, pane.child.base.rows[i], row)
					}
				}
			} else if state == "empty" && len(pane.child.base.rows) != 0 {
				t.Fatalf("empty parameters = %v", pane.child.base.rows)
			} else if state == "failed" && (pane.child.grid.Status() != "Error" ||
				pane.child.cache[pane.child.currentNode] != nil) {
				t.Fatal("failed parameter load was hidden or cached")
			} else if state == "server error" && (pane.child.grid.Status() != "Error" ||
				pane.child.cache[pane.child.currentNode] == nil) {
				t.Fatal("server parameter error was hidden or lost the existing cache policy")
			}
			reads := inst.Reads(query)
			if len(reads) != 1 || !strings.Contains(reads[0], "p.parameter_id > 0") ||
				!strings.Contains(reads[0], "ORDER  BY p.parameter_id") ||
				!strings.Contains(reads[0], "OBJECT_ID(QUOTENAME(@p1) + N'.' + QUOTENAME(@p2))") {
				t.Fatalf("parameter lookup lost function scope or declaration order: %v", reads)
			}
			pane.definition.SelectAll()
			browser.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
			drainUntil(t, a, pane.child.run.Idle, "function Used by")
			if pane.child.currentNode.data.Type != NodeUsedBy || pane.definition.SelectedText() != body ||
				pane.detailTabsRect().H != 1 {
				t.Fatal("empty Used by hid Parameters or changed source selection")
			}
			browser.HandleKey(tcell.NewEventKey(tcell.KeyPgUp, "", tcell.ModCtrl))
			drainUntil(t, a, pane.child.run.Idle, "return to Parameters")
			wantReads := 1
			if state == "failed" {
				wantReads = 2
			}
			if len(inst.Reads(query)) != wantReads {
				t.Fatal("parameter tab cache/retry policy is incorrect")
			}
			if state == "populated" {
				browser.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
				pane.child.grid.SetColumnWidth(0, 37)
				browser.RefreshCurrent(a)
				drainUntil(t, a, func() bool { return browser.run.Idle() && pane.child.run.Idle() }, "parameter refresh")
				if len(inst.Reads(query)) != 2 || pane.child.grid.ColumnWidthOverrides()[0] != 37 ||
					pane.definition.SelectedText() != body ||
					nodeTypeName(pane.child.currentNode.data.Type) != "Parameters" {
					t.Fatal("refresh lost Parameters state or did not reread the catalog")
				}
				browser.SetBounds(3, 3, 12, 25)
				buffer := core.NewBuffer(120, 40)
				browser.Draw(buffer)
				if !strings.HasPrefix(pane.tabs.BarView().Labels[0], "1/2") {
					t.Fatal("narrow Parameters tab lost its ordinal fallback")
				}
				browser.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
				drainUntil(t, a, pane.child.run.Idle, "narrow function Used by")
				if pane.child.currentNode.data.Type != NodeUsedBy {
					t.Fatal("narrow tabs lost keyboard access to Used by")
				}
			}
		})
	}
}

func TestFabricFunctionDetailsDropsQueuedParametersAfterSwitch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const query = "p.parameter_id > 0"
		const secondBody = "CREATE FUNCTION sales.Second AS EXTERNAL FUNCTION [example].[second];"
		parameter := func(name, value string) fakeResponse {
			return fakeResponse{match: query, arg: name, db: idxDatabase, cols: 16,
				rows: [][]driver.Value{{value, int64(1), "int", int64(4), int64(10), int64(0),
					false, false, "sys", false, "", "", false, int64(0), "", false}}}
		}
		sc, inst := newGConnFabric(t, true, moduleDetailsResponses(
			dbByNameResp(idxDatabase, 5),
			moduleDefinitionResponse("[sales].[First]", "SELECT 'obsolete';"),
			moduleDefinitionResponse("[sales].[Second]", secondBody),
			parameter("First", "obsolete"), parameter("Second", "current"),
		)...)
		a := newTestApp()
		browser := a.newDetailBrowser()
		defer browser.Close()
		browser.SetBounds(0, 0, 110, 35)
		node := func(name string) *explorerNode {
			return &explorerNode{data: nodeData{Type: NodeFunction, FuncType: "XF",
				DBName: idxDatabase, Schema: idxSchema, Name: name, conn: sc}}
		}
		browser.ShowNodeDetails(a, node("First"))
		synctest.Wait()
		a.drainPending()
		synctest.Wait()
		previous := browser.objectPane.child
		folder := previous.currentNode
		if len(inst.Reads(query)) != 1 || previous.run.Idle() ||
			previous.base.cols != nil || a.wake.Pending() == 0 {
			t.Fatal("obsolete Parameters result was not queued before switching owners")
		}
		browser.ShowNodeDetails(a, node("Second"))
		drainUntil(t, a, func() bool {
			p := browser.objectPane
			return browser.run.Idle() && p.child.run.Idle() &&
				len(p.child.base.rows) == 1 && p.definition.Text() == secondBody
		}, "replacement function Parameters")
		if browser.objectPane.child.base.rows[0][0] != "current" || previous.cache[folder] != nil {
			t.Fatal("queued obsolete parameters leaked into the replacement or shared cache")
		}
		for _, q := range inst.Queries() {
			if strings.Contains(q.Text, query) &&
				(q.Database != idxDatabase || len(q.Args) < 2 || q.Args[0] != idxSchema) {
				t.Fatalf("parameter read lost selected database/schema: %v", q)
			}
		}
	})
}

func TestFabricFunctionTabsRejectQueuedParameterCompletion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const query = "p.parameter_id > 0"
		const body = "CREATE FUNCTION sales.Example AS EXTERNAL FUNCTION [example].[handler];"
		sc, inst := newGConnFabric(t, true, moduleDetailsResponses(
			dbByNameResp(idxDatabase, 5), moduleDefinitionResponse("[sales].[Example]", body),
			fakeResponse{match: query, arg: "Example", cols: 16,
				rows: [][]driver.Value{{"@input", int64(1), "int", int64(4), int64(10), int64(0),
					false, false, "sys", false, "", "", false, int64(0), "", false}}},
		)...)
		a := newTestApp()
		browser := a.newDetailBrowser()
		defer browser.Close()
		browser.SetBounds(0, 0, 110, 35)
		browser.SetActive(true)
		browser.ShowNodeDetails(a, &explorerNode{data: nodeData{Type: NodeFunction, FuncType: "XF",
			DBName: idxDatabase, Schema: idxSchema, Name: "Example", conn: sc}})
		synctest.Wait()
		a.drainPending()
		synctest.Wait()
		pane := browser.objectPane
		child := pane.child
		parameters := child.currentNode
		if len(inst.Reads(query)) != 1 || child.run.Idle() ||
			child.base.cols != nil || a.wake.Pending() == 0 {
			t.Fatal("Parameters completion was not queued before switching the shared child")
		}
		pane.definition.SelectAll()
		browser.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
		drainUntil(t, a, child.run.Idle, "shared child Used by")
		if pane.tabs.ActiveIndex() != 1 || pane.tabs.ActiveContent() != child ||
			child.currentNode.data.Type != NodeUsedBy || len(child.base.rows) != 0 ||
			child.cache[parameters] != nil || pane.definition.SelectedText() != body {
			t.Fatal("queued Parameters completion reached Used by, its cache or the definition selection")
		}
		browser.HandleKey(tcell.NewEventKey(tcell.KeyPgUp, "", tcell.ModCtrl))
		drainUntil(t, a, child.run.Idle, "retried Parameters")
		if pane.tabs.ActiveContent() != child || child.currentNode != parameters ||
			len(inst.Reads(query)) != 2 || len(child.base.rows) != 1 || child.base.rows[0][0] != "@input" {
			t.Fatal("returning to Parameters replaced the child or failed to retry the cancelled load")
		}
	})
}

func TestFabricFunctionDetailsReturnTypeInHeading(t *testing.T) {
	const body = "CREATE FUNCTION sales.Example AS EXTERNAL FUNCTION [example].[handler];"
	for _, state := range []string{"available", "empty", "failed"} {
		t.Run(state, func(t *testing.T) {
			result := fakeResponse{match: "p.parameter_id = 0", arg: "Example", db: idxDatabase, cols: 16,
				rows: [][]driver.Value{{"", int64(0), "decimal", int64(9), int64(18), int64(4),
					false, false, "sys", false, "", "", false, int64(0), "", false}}}
			if state == "empty" {
				result.rows = nil
			} else if state == "failed" {
				result.err = context.DeadlineExceeded
			}
			responses := func() []fakeResponse {
				return moduleDetailsResponses(dbByNameResp(idxDatabase, 5),
					moduleDefinitionResponse("[sales].[Example]", body), result,
					fakeResponse{match: "p.parameter_id > 0", cols: 16})
			}
			sc, inst := newGConnFabric(t, true, responses()...)
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			browser.SetBounds(0, 0, 110, 35)
			node := &explorerNode{label: "sales.Example", data: nodeData{
				Type: NodeFunction, FuncType: "XF", DBName: idxDatabase, Schema: idxSchema, Name: "Example", conn: sc,
			}}
			show := func() {
				browser.ShowNodeDetails(a, node)
				drainUntil(t, a, func() bool {
					return browser.run.Idle() && browser.objectPane.child.run.Idle()
				}, "function return type")
			}
			show()
			if browser.objectPane.definition.Text() != body {
				t.Fatal("return metadata changed or hid the function definition")
			}
			if state != "available" {
				if strings.Contains(browser.title, " RETURNING ") {
					t.Fatal("unavailable return type appeared in the heading")
				}
				if state == "failed" && browser.cache[node] != nil {
					t.Fatal("timed-out return type was cached")
				}
				return
			}
			check := func() {
				if !strings.HasSuffix(browser.title, " — sales.Example RETURNING decimal(18,4)") {
					t.Fatalf("function heading = %q", browser.title)
				}
			}
			check()
			browser.Retitle(a, node)
			check()
			browser.ShowNodeDetails(a, nil)
			show()
			check()
			if len(inst.Reads("p.parameter_id = 0")) != 1 {
				t.Fatal("cached heading refetched the return type")
			}
			browser.objectPane.definition.SelectAll()
			result.rows = nil
			inst.Rescript(responses())
			browser.RefreshCurrent(a)
			drainUntil(t, a, func() bool {
				return browser.run.Idle() && browser.objectPane.child.run.Idle()
			}, "refresh without a return type")
			if strings.Contains(browser.title, " RETURNING ") ||
				browser.objectPane.definition.SelectedText() != body {
				t.Fatal("refresh retained an obsolete return type or lost source selection")
			}
		})
	}
}

func TestFabricFunctionTabsRowReplacementRetiresHeldPress(t *testing.T) {
	for _, overlay := range []bool{false, true} {
		t.Run(map[bool]string{false: "grid", true: "overlay"}[overlay], func(t *testing.T) {
			const query = "p.parameter_id > 0"
			sc, inst := newGConnFabric(t, true, moduleDetailsResponses(
				dbByNameResp(idxDatabase, 5), moduleDefinitionResponse("[sales].[Example]", "SELECT 1;"),
				fakeResponse{match: query, arg: "Example", cols: 16,
					rows: [][]driver.Value{
						{"@first", int64(1), "int", int64(4), int64(10), int64(0),
							false, false, "sys", false, "", "", false, int64(0), "", false},
						{"@second", int64(2), "int", int64(4), int64(10), int64(0),
							false, false, "sys", false, "", "", false, int64(0), "", false},
					}},
			)...)
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			browser.SetBounds(0, 0, 110, 35)
			browser.SetActive(true)
			browser.ShowNodeDetails(a, &explorerNode{data: nodeData{Type: NodeFunction, FuncType: "XF",
				DBName: idxDatabase, Schema: idxSchema, Name: "Example", conn: sc}})
			drainUntil(t, a, func() bool {
				return browser.run.Idle() && browser.objectPane.child.run.Idle()
			}, "Parameters before row replacement")
			pane := browser.objectPane
			child := pane.child
			r := child.grid.Bounds()
			if overlay {
				child.grid.ShowText("Parameter", "old parameter value")
				browser.Draw(core.NewBuffer(120, 40))
			}
			browser.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+2, tcell.Button1, 0))
			if !pane.tabs.MouseCaptured() || child.grid.SelectedRow() != 0 {
				t.Fatal("initial Parameters press did not select and capture the first row")
			}
			child.showRows(child.base.cols, [][]string{
				{"@replacement", "int", "No", "No"}, {"@another", "int", "No", "No"},
			}, nil)
			before := child.grid.SelectedRow()
			browser.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+3, tcell.Button1, 0))
			if !pane.tabs.MouseCaptured() || child.grid.SelectedRow() != before ||
				child.grid.Row(0)[0] != "@replacement" {
				t.Fatalf("row replacement replayed held input: captured=%v row=%d want=%d first=%q",
					pane.tabs.MouseCaptured(), child.grid.SelectedRow(), before, child.grid.Row(0)[0])
			}
			browser.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
			if pane.tabs.MouseCaptured() || child.OverlayActive() {
				t.Fatal("physical release or row replacement retained the old capture or overlay")
			}
			browser.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+3, tcell.Button1, 0))
			browser.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
			if child.grid.SelectedRow() != 1 || len(inst.Reads(query)) != 1 ||
				pane.tabs.ActiveIndex() != 0 || pane.tabs.ActiveContent() != child {
				t.Fatal("a fresh press did not resume on the same Parameters page without reloading")
			}
		})
	}
}

func TestModuleDetailsLowerTabsShareQueryLayoutAndEvents(t *testing.T) {
	previous := *theme.Active()
	defer theme.SetPalette(previous)
	for _, palette := range []struct {
		name  string
		value theme.Palette
	}{{"Default", theme.Default}, {"MC Retro", theme.MCRetro}} {
		for _, typ := range []NodeType{NodeView, NodeStoredProcedure, NodeFunction} {
			for _, fabric := range []bool{false, true} {
				t.Run(palette.name+"/"+nodeTypeName(typ)+map[bool]string{false: "/SQL", true: "/Fabric"}[fabric], func(t *testing.T) {
					const body = "SELECT 'read-only module source';"
					query := "sys.dm_sql_referencing_entities"
					if fabric {
						query = "sys.sql_expression_dependencies sed"
					}
					columns := typedColumnResp()
					columns.match, columns.arg = "c.object_id = OBJECT_ID(@p1)", "[sales].[Example]"
					sc, inst := newGConnFabric(t, fabric, moduleDetailsResponses(
						dbByNameResp(idxDatabase, 5), moduleDefinitionResponse("[sales].[Example]", body),
						columns,
						fakeResponse{match: query, cols: 5, rows: [][]driver.Value{{idxSchema, "report", "VIEW", false, false}}},
						fakeResponse{match: "SCHEMA_NAME(o.schema_id) COLLATE DATABASE_DEFAULT = @p1",
							arg: "report", cols: 10, rows: [][]driver.Value{
								{int64(1), idxSchema, "report", "V", "VIEW", "", "", treeFamilyCreated, treeFamilyCreated, false},
							}},
					)...)
					a, screen := newStatusTestApp(t, 140, 40)
					a.setScreen(&reviewResizeScreen{screen})
					theme.SetPalette(palette.value)
					var copied string
					a.clip().Go = func(_ string, fn func()) { fn() }
					a.clip().Post = func(fn func()) { fn() }
					a.clip().NativeWrite = func(text string) bool { copied = text; return true }
					a.connections = append(a.connections, sc)
					a.showObjectExplorerDetails()
					browser := a.detailBrowser
					defer browser.Close()
					node := &explorerNode{data: nodeData{
						Type: typ, DBName: idxDatabase, Schema: idxSchema, Name: "Example", FuncType: "FN", conn: sc,
					}}
					browser.ShowNodeDetails(a, node)
					drainUntil(t, a, func() bool {
						return browser.run.Idle() && browser.objectPane.child.run.Idle()
					}, "module lower tabs")
					p := browser.objectPane
					if p.tabs == nil || p.tabs.ActiveContent() != p.child ||
						p.child.Bounds() != p.tabs.Rects().Content || browser.grid.SelectedRow() != -1 {
						t.Fatal("module still used selector-grid presentation instead of a hosted child")
					}
					wantTabs := "Used by"
					if typ == NodeView {
						wantTabs = "Columns|Used by"
					}
					tab := p.detailTabsRect()
					if strings.Join(p.config.tabs, "|") != wantTabs ||
						browser.grid.Bounds().W != 0 || p.definition.Bounds() != p.split.FirstRect() ||
						tab.Y != p.definition.Bounds().Bottom()+1 ||
						p.child.grid.Bounds().Y != tab.Y+1 || p.child.grid.OnParentClick != nil ||
						!p.definition.Focused() || !p.definition.ReadOnly() {
						t.Fatal("module did not use full-width source and lower results tabs without parent chrome")
					}
					buffer := core.NewBuffer(140, 40)
					browser.Draw(buffer)
					var rendered strings.Builder
					for y := tab.Y; y < tab.Bottom(); y++ {
						for x := tab.X; x < tab.Right(); x++ {
							text, _, _ := buffer.Get(x, y)
							rendered.WriteString(text)
						}
					}
					if !strings.Contains(rendered.String(), "Used by") ||
						(typ == NodeView && !strings.Contains(rendered.String(), "Columns")) {
						t.Fatal("lower tab labels were not rendered at their mouse targets")
					}
					a.handleEvent(tcell.NewEventKey(tcell.KeyCtrlA, "", 0))
					a.handleEvent(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
					drainUntil(t, a, p.child.run.Idle, "keyboard Used by tab")
					if p.child.currentNode.data.Type != NodeUsedBy || !p.definition.Focused() ||
						p.definition.SelectedText() != body {
						t.Fatal("tab switching changed source focus/selection or failed to select Used by")
					}
					a.handleEvent(tcell.NewEventKey(tcell.KeyCtrlC, "", 0))
					if copied != body {
						t.Fatal("source Copy stopped working with lower tabs")
					}
					a.handleEvent(tcell.NewEventKey(tcell.KeyPgUp, "", tcell.ModCtrl))
					drainUntil(t, a, p.child.run.Idle, "previous module tab")
					wantIndex := len(p.config.tabs) - 1
					x := -1
					for col := tab.X; col < tab.Right(); col++ {
						if p.tabs.BarView().TabAt(col, tab.Y) == wantIndex {
							x = col
							break
						}
					}
					if x < 0 {
						t.Fatal("no rendered Used by tab mouse target")
					}
					copied = ""
					a.handleEvent(tcell.NewEventMouse(x, tab.Y, tcell.Button2, 0))
					a.handleEvent(tcell.NewEventMouse(x, tab.Y, tcell.ButtonNone, 0))
					a.handleEvent(tcell.NewEventKey(tcell.KeyCtrlC, "", 0))
					if copied != body || !p.definition.Focused() {
						t.Fatal("right-clicking the lower tab strip stole source focus or Copy")
					}
					a.handleEvent(tcell.NewEventMouse(x, tab.Y, tcell.Button1, 0))
					drainUntil(t, a, p.child.run.Idle, "clicked Used by tab")
					r := p.definition.Bounds()
					a.handleEvent(tcell.NewEventMouse(r.X+10, r.Y, tcell.Button1, 0))
					a.handleEvent(tcell.NewEventMouse(tab.X+1, tab.Y, tcell.Button1, 0))
					a.handleEvent(tcell.NewEventMouse(r.X+10, r.Y, tcell.ButtonNone, 0))
					if p.child.currentNode.data.Type != NodeUsedBy || !p.definition.Focused() ||
						p.definition.SelectedText() != body || len(inst.Reads(query)) != 1 {
						t.Fatal("tab press leaked into source/another tab or refetched cached Used by")
					}
					a.handleEvent(tcell.NewEventKey(tcell.KeyTab, "", 0))
					if !p.child.grid.Focused() {
						t.Fatal("Tab did not move from source into lower results")
					}
					for _, clickX := range []int{x, tab.Right() - 1} {
						a.handleEvent(tcell.NewEventMouse(clickX, tab.Y, tcell.Button1, 0))
						a.handleEvent(tcell.NewEventMouse(clickX, tab.Y, tcell.ButtonNone, 0))
						if !p.child.grid.Focused() || !p.tabs.ContentFocused() || len(inst.Reads(query)) != 1 {
							t.Fatal("active-tab or blank-strip click lost lower content focus or reloaded its data")
						}
					}
					p.child.grid.SetColumnWidth(0, 37)
					a.handleEvent(tcell.NewEventKey(tcell.KeyF5, "", 0))
					drainUntil(t, a, func() bool { return browser.run.Idle() && p.child.run.Idle() }, "selected module tab refresh")
					if p.child.currentNode.data.Type != NodeUsedBy ||
						p.child.grid.ColumnWidthOverrides()[0] != 37 ||
						p.definition.SelectedText() != body || len(inst.Reads(query)) != 2 ||
						len(inst.Reads("OBJECT_DEFINITION")) != 2 {
						t.Fatal("F5 lost active tab, source selection, manual width or issued extra reads")
					}
					browser.HandleKey(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
					ratio := p.split.Ratio()
					browser.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModCtrl))
					if !p.definition.Focused() || p.split.Ratio() != ratio {
						t.Fatal("source Ctrl+Up resized results instead of reaching the editor")
					}
					browser.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
					if !browser.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModCtrl)) || p.split.Ratio() == ratio {
						t.Fatal("lower results splitter lost its keyboard resize behavior")
					}
					if p.definition.Bounds().W != browser.bodyRect().W || browser.grid.Focused() {
						t.Fatal("splitter resize restored a hidden selector")
					}
					browser.SetBounds(3, 3, 100, 24)
					for range 20 {
						a.handleEvent(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModCtrl))
						if !p.child.grid.Focused() {
							t.Fatal("keyboard shrinking stranded the lower grid and lost resize focus")
						}
					}
					minimumHeight := p.child.grid.Bounds().H
					a.handleEvent(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModCtrl))
					if !p.child.grid.Focused() || p.child.grid.Bounds().H <= minimumHeight {
						t.Fatal("reverse keyboard resize could not grow the lower grid")
					}
					if typ == NodeView {
						browser.SetBounds(3, 3, 12, 25)
						buffer.Clear()
						browser.Draw(buffer)
						bar := p.tabs.BarView()
						if len(bar.Labels) != 1 || !strings.HasPrefix(bar.Labels[0], "2/2") {
							t.Fatal("narrow lower tabs did not show the active tab ordinal")
						}
						rendered.Reset()
						narrowTab := p.detailTabsRect()
						for x := narrowTab.X; x < narrowTab.Right(); x++ {
							text, _, _ := buffer.Get(x, narrowTab.Y)
							rendered.WriteString(text)
						}
						if !strings.Contains(rendered.String(), "2/2") {
							t.Fatal("narrow lower tab fallback was blank on screen")
						}
						browser.HandleKey(tcell.NewEventKey(tcell.KeyPgUp, "", tcell.ModCtrl))
						drainUntil(t, a, p.child.run.Idle, "narrow Columns tab")
						if p.child.currentNode.data.Type != NodeViewColumns || browser.grid.Focused() {
							t.Fatal("narrow lower tabs lost keyboard access to Columns")
						}
						browser.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
						drainUntil(t, a, p.child.run.Idle, "narrow Used by tab")
						if p.child.currentNode.data.Type != NodeUsedBy || len(inst.Reads(query)) != 2 {
							t.Fatal("narrow tab switch lost cached Used by")
						}
					}
					p.tabs.SetActiveIndex(0)
					drainUntil(t, a, p.child.run.Idle, "first module tab before shrinking")
					p.split.SetRatio(0.5)
					browser.SetBounds(3, 3, 100, 5)
					if p.detailTabsRect().H != 0 || !p.definition.Focused() {
						t.Fatal("tiny module did not hide the tab strip and retain source focus")
					}
					longSource := strings.Repeat("SELECT 1;\n", 100)
					p.definition.SetText(longSource)
					ev := tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl)
					if !p.definition.HandleKey(ev) {
						t.Fatal("tiny editor control did not handle source paging")
					}
					wantRow, wantCol := p.definition.CursorPos()
					p.definition.SetText(longSource)
					browser.HandleKey(ev)
					gotRow, gotCol := p.definition.CursorPos()
					if gotRow != wantRow || gotCol != wantCol || p.tabs.ActiveIndex() != 0 {
						t.Fatal("size-hidden tab strip swallowed source paging or switched invisible tabs")
					}
					browser.SetBounds(3, 3, 100, 30)
					browser.HandleKey(ev)
					drainUntil(t, a, p.child.run.Idle, "grown module tabs")
					if p.child.currentNode.data.Type != NodeUsedBy {
						t.Fatal("growing the module did not restore visible tab shortcuts")
					}
				})
			}
		}
	}
}

func TestViewDetailsWidthHiddenTabsKeepSourcePaging(t *testing.T) {
	body := strings.Repeat("SELECT 1;\n", 100)
	columns := typedColumnResp()
	columns.match, columns.arg = "c.object_id = OBJECT_ID(@p1)", "[sales].[Example]"
	sc, inst := newGConn(t, moduleDetailsResponses(
		dbByNameResp(idxDatabase, 5),
		moduleDefinitionResponse("[sales].[Example]", body), columns,
	)...)
	a, screen := newStatusTestApp(t, 20, 25)
	a.setScreen(&reviewResizeScreen{screen})
	a.connections = append(a.connections, sc)
	a.showObjectExplorerDetails()
	a.explorerSplit.SetRatio(0.8)
	a.layoutAll()
	browser := a.detailBrowser
	t.Cleanup(browser.Close)
	browser.ShowNodeDetails(a, &explorerNode{data: nodeData{
		Type: NodeView, DBName: idxDatabase, Schema: idxSchema, Name: "Example", conn: sc,
	}})
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "narrow View Columns")
	p := browser.objectPane
	ev := tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl)
	for _, width := range []int{20, 25} {
		screen.SetSize(width, 25)
		a.handleEvent(tcell.NewEventResize(width, 25))
		if got := browser.bodyRect().W; got != width/5-2 || !p.definition.Focused() {
			t.Fatalf("width %d: unexpected Details width/focus: %d", width, got)
		}
		p.definition.SetText(body)
		if !p.definition.HandleKey(ev) {
			t.Fatal("narrow source control did not handle paging")
		}
		wantRow, wantCol := p.definition.CursorPos()
		if wantRow == 0 {
			t.Fatal("control did not move the source cursor")
		}
		p.definition.SetText(body)
		a.handleEvent(ev)
		drainUntil(t, a, p.child.run.Idle, "narrow source paging")
		gotRow, gotCol := p.definition.CursorPos()
		if gotRow != wantRow || gotCol != wantCol || p.tabs.ActiveIndex() != 0 ||
			p.child.currentNode.data.Type != NodeViewColumns || len(inst.Reads("sys.dm_sql_referencing_entities")) != 0 {
			t.Fatalf("width %d: invisible tabs swallowed paging or fetched Used by: cursor %d,%d, want %d,%d",
				width, gotRow, gotCol, wantRow, wantCol)
		}
		if p.detailTabsRect().H != 0 || p.child.grid.Bounds() != p.split.SecondRect() {
			t.Fatal("undrawable strip reserved a lower content row")
		}
	}
	screen.SetSize(30, 25)
	a.handleEvent(tcell.NewEventResize(30, 25))
	if browser.bodyRect().W != 4 || p.detailTabsRect().H != 1 || len(p.tabs.BarView().Segments()) != 1 {
		t.Fatal("first drawable width did not restore the lower tab strip")
	}
	a.handleEvent(ev)
	drainUntil(t, a, p.child.run.Idle, "widened View Used by")
	if p.child.currentNode.data.Type != NodeUsedBy || !p.definition.Focused() ||
		len(inst.Reads("sys.dm_sql_referencing_entities")) != 1 {
		t.Fatal("widening did not restore visible tab switching")
	}
}

func TestModuleDetailsTerminalResizeKeepsResultsKeyboardReachable(t *testing.T) {
	for _, typ := range []NodeType{NodeView, NodeStoredProcedure, NodeFunction} {
		t.Run(nodeTypeName(typ), func(t *testing.T) {
			columns := typedColumnResp()
			columns.match, columns.arg = "c.object_id = OBJECT_ID(@p1)", "[sales].[Example]"
			sc, _ := newGConn(t, moduleDetailsResponses(
				dbByNameResp(idxDatabase, 5),
				moduleDefinitionResponse("[sales].[Example]", "SELECT 'module source';"),
				columns,
				fakeResponse{match: "sys.dm_sql_referencing_entities", cols: 5,
					rows: [][]driver.Value{{idxSchema, "report", "VIEW", false, false}}},
				fakeResponse{match: "SCHEMA_NAME(o.schema_id) COLLATE DATABASE_DEFAULT = @p1", cols: 10,
					rows: [][]driver.Value{{int64(1), idxSchema, "report", "V", "VIEW", "", "",
						treeFamilyCreated, treeFamilyCreated, false}}},
			)...)
			a, screen := newStatusTestApp(t, 80, 17)
			a.setScreen(&reviewResizeScreen{screen})
			a.connections = append(a.connections, sc)
			a.showObjectExplorerDetails()
			browser := a.detailBrowser
			t.Cleanup(browser.Close)
			browser.ShowNodeDetails(a, &explorerNode{data: nodeData{
				Type: typ, DBName: idxDatabase, Schema: idxSchema, Name: "Example", FuncType: "FN", conn: sc,
			}})
			drainUntil(t, a, func() bool {
				return browser.run.Idle() && browser.objectPane.child.run.Idle()
			}, "module before terminal shrink")
			pane := browser.objectPane
			a.handleEvent(tcell.NewEventKey(tcell.KeyTab, "", 0))
			if !pane.child.grid.Focused() {
				t.Fatal("fixture did not focus the lower grid before resizing")
			}
			screen.SetSize(80, 16)
			a.handleEvent(tcell.NewEventResize(80, 16))
			if !pane.child.grid.Focused() || pane.child.grid.Bounds().H <= 3 {
				t.Fatalf("terminal shrink stranded the lower grid: bounds=%+v, focused=%v",
					pane.child.grid.Bounds(), pane.child.grid.Focused())
			}
			a.handleEvent(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
			if !pane.definition.Focused() {
				t.Fatal("Shift+Tab did not return to the visible source")
			}
			a.handleEvent(tcell.NewEventKey(tcell.KeyTab, "", 0))
			if !pane.child.grid.Focused() {
				t.Fatal("Tab could not reach the lower grid after terminal shrink")
			}
			height := pane.child.grid.Bounds().H
			a.handleEvent(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModCtrl))
			if !pane.child.grid.Focused() || pane.child.grid.Bounds().H <= height {
				t.Fatal("Ctrl+Up could not grow the lower grid after terminal shrink")
			}
			t.Run("shrinking past the tab strip", func(t *testing.T) {
				screen.SetSize(80, 46)
				a.handleEvent(tcell.NewEventResize(80, 46))
				pane.split.SetRatio(0.5)
				pane.layout(browser.bodyRect())
				for range 6 {
					a.handleEvent(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModCtrl))
				}
				if !pane.child.grid.Focused() {
					t.Fatal("keyboard resizing lost focus before the terminal shrink")
				}
				screen.SetSize(80, 14)
				a.handleEvent(tcell.NewEventResize(80, 14))
				if !pane.child.grid.Focused() || pane.child.grid.Bounds().H <= 3 {
					t.Fatalf("large shrink hid reachable Properties: bounds=%+v, focused=%v",
						pane.child.grid.Bounds(), pane.child.grid.Focused())
				}
			})
			t.Run("restoring the preferred split", func(t *testing.T) {
				screen.SetSize(80, 30)
				a.handleEvent(tcell.NewEventResize(80, 30))
				pane.split.SetRatio(0.5)
				pane.layout(browser.bodyRect())
				for i := range 2 {
					if i > 0 {
						a.handleEvent(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModCtrl))
					}
					source := pane.definition.Bounds().H
					for _, height := range []int{14, 30} {
						screen.SetSize(80, height)
						a.handleEvent(tcell.NewEventResize(80, height))
					}
					if got := pane.definition.Bounds().H; got != source {
						t.Fatalf("temporary terminal shrink changed the preferred split: source height %d -> %d", source, got)
					}
				}
			})
			t.Run("small preferred source stays reachable", func(t *testing.T) {
				screen.SetSize(80, 30)
				a.handleEvent(tcell.NewEventResize(80, 30))
				pane.split.SetRatio(0.5)
				pane.layout(browser.bodyRect())
				for range 20 {
					a.handleEvent(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModCtrl))
				}
				if pane.definition.Bounds().H != 2 {
					t.Fatal("fixture did not reduce the preferred source to two rows")
				}
				a.handleEvent(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
				for _, height := range []int{13, 12} {
					screen.SetSize(80, height)
					a.handleEvent(tcell.NewEventResize(80, height))
					source := pane.definition.Bounds()
					if source.H < 1 || pane.child.grid.Bounds().H < 4 || !pane.definition.Focused() {
						t.Fatalf("%d-row terminal hid the preferred small source: source=%+v, grid=%+v, focused=%v",
							height, source, pane.child.grid.Bounds(), pane.definition.Focused())
					}
					buffer := core.NewBuffer(80, height)
					browser.Draw(buffer)
					if !strings.Contains(buffer.Text(source.X, source.Y, source.W), "module source") {
						t.Fatal("the remaining source row did not render the SQL")
					}
					a.handleEvent(tcell.NewEventKey(tcell.KeyTab, "", 0))
					if !pane.child.grid.Focused() {
						t.Fatal("Tab did not reach Properties beside the small source")
					}
					a.handleEvent(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModCtrl))
					if pane.definition.Bounds().H != 1 || !pane.child.grid.Focused() {
						t.Fatal("a blocked upward divider move hid the source or lost Properties focus")
					}
					a.handleEvent(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
					if !pane.definition.Focused() {
						t.Fatal("Shift+Tab did not return to the small source")
					}
				}
				screen.SetSize(80, 30)
				a.handleEvent(tcell.NewEventResize(80, 30))
				if pane.definition.Bounds().H != 2 {
					t.Fatal("a blocked upward divider move replaced the preferred source split")
				}
			})
			t.Run("divider motion preserves the intended split", func(t *testing.T) {
				resize := func(height int) {
					screen.SetSize(80, height)
					a.handleEvent(tcell.NewEventResize(80, height))
				}
				resize(30)
				pane.split.SetRatio(0.5)
				pane.layout(browser.bodyRect())
				source := pane.definition.Bounds().H
				resize(14)
				x, y := browser.bodyRect().X+5, pane.split.SplitPos()
				a.handleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0))
				a.handleEvent(tcell.NewEventMouse(x+4, y, tcell.Button1, 0))
				a.handleEvent(tcell.NewEventMouse(x+4, y, tcell.ButtonNone, 0))
				resize(30)
				if got := pane.definition.Bounds().H; got != source {
					t.Fatalf("sideways divider motion replaced the preferred split: source height %d -> %d", source, got)
				}
				resize(14)
				y = pane.split.SplitPos()
				a.handleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0))
				a.handleEvent(tcell.NewEventMouse(x, y+1, tcell.Button1, 0))
				a.handleEvent(tcell.NewEventMouse(x, y+1, tcell.ButtonNone, 0))
				if got := pane.split.SplitPos(); got != y {
					t.Fatalf("fixture drag was not blocked by the minimum: divider %d -> %d", y, got)
				}
				resize(30)
				if got := pane.definition.Bounds().H; got != source {
					t.Fatalf("blocked divider motion replaced the preferred split: source height %d -> %d", source, got)
				}
				y = pane.split.SplitPos()
				a.handleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0))
				a.handleEvent(tcell.NewEventMouse(x, y+1, tcell.Button1, 0))
				a.handleEvent(tcell.NewEventMouse(x, y+1, tcell.ButtonNone, 0))
				moved := pane.definition.Bounds().H
				if moved == source {
					t.Fatal("vertical divider drag did not change the source allocation")
				}
				resize(14)
				resize(30)
				if got := pane.definition.Bounds().H; got != moved {
					t.Fatalf("vertical divider preference was not restored: source height %d -> %d", moved, got)
				}
			})
			t.Run("dragging into the minimum stores the accepted split", func(t *testing.T) {
				for _, intermediate := range []bool{true, false} {
					t.Run(map[bool]string{true: "intermediate motion", false: "coalesced motion"}[intermediate], func(t *testing.T) {
						resize := func(height int) {
							screen.SetSize(80, height)
							a.handleEvent(tcell.NewEventResize(80, height))
						}
						resize(14)
						pane.split.SetRatio(0.125)
						pane.layout(browser.bodyRect())
						if pane.definition.Bounds().H != 1 {
							t.Fatal("fixture divider did not start below the minimum-height limit")
						}
						x, y := browser.bodyRect().X+5, pane.split.SplitPos()
						a.handleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0))
						if intermediate {
							a.handleEvent(tcell.NewEventMouse(x, y+1, tcell.Button1, 0))
						}
						a.handleEvent(tcell.NewEventMouse(x, y+3, tcell.Button1, 0))
						a.handleEvent(tcell.NewEventMouse(x, y+3, tcell.ButtonNone, 0))
						if pane.definition.Bounds().H != 2 || pane.child.grid.Bounds().H <= 3 {
							t.Fatal("drag did not stop at the visible Properties minimum")
						}
						resize(30)
						if got := pane.definition.Bounds().H; got != 6 {
							t.Fatalf("event delivery changed the accepted split: source height %d, want 6", got)
						}
					})
				}
			})
			t.Run("dragging into the source minimum stores the accepted split", func(t *testing.T) {
				for _, intermediate := range []bool{true, false} {
					t.Run(map[bool]string{true: "intermediate motion", false: "coalesced motion"}[intermediate], func(t *testing.T) {
						resize := func(height int) {
							screen.SetSize(80, height)
							a.handleEvent(tcell.NewEventResize(80, height))
						}
						resize(14)
						pane.split.SetRatio(0.25)
						pane.layout(browser.bodyRect())
						if pane.definition.Bounds().H != 2 {
							t.Fatal("fixture divider did not start above the source minimum")
						}
						x, y := browser.bodyRect().X+5, pane.split.SplitPos()
						a.handleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0))
						if intermediate {
							a.handleEvent(tcell.NewEventMouse(x, y-1, tcell.Button1, 0))
						}
						a.handleEvent(tcell.NewEventMouse(x, y-2, tcell.Button1, 0))
						a.handleEvent(tcell.NewEventMouse(x, y-2, tcell.ButtonNone, 0))
						if pane.definition.Bounds().H != 1 || pane.child.grid.Bounds().H < 4 {
							t.Fatal("drag did not retain both visible pane minimums")
						}
						resize(30)
						if got := pane.definition.Bounds().H; got != 4 {
							t.Fatalf("event delivery changed the accepted source minimum: source height %d, want 4", got)
						}
					})
				}
			})
			t.Run("dragging into native limits stores the accepted cell", func(t *testing.T) {
				for _, tc := range []struct {
					name                                    string
					height, grownHeight, stop, target, want int
				}{
					{"lower", 26, 46, 2, 1, 5},
					{"upper", 90, 146, 75, 76, 125},
				} {
					t.Run(tc.name, func(t *testing.T) {
						for _, intermediate := range []bool{true, false} {
							t.Run(map[bool]string{true: "intermediate motion", false: "coalesced motion"}[intermediate], func(t *testing.T) {
								resize := func(height int) {
									screen.SetSize(80, height)
									a.handleEvent(tcell.NewEventResize(80, height))
								}
								resize(tc.height)
								pane.split.SetRatio(0.5)
								pane.layout(browser.bodyRect())
								x, y := browser.bodyRect().X+5, pane.split.SplitPos()
								origin := browser.bodyRect().Y
								a.handleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0))
								if intermediate {
									a.handleEvent(tcell.NewEventMouse(x, origin+tc.stop, tcell.Button1, 0))
								}
								a.handleEvent(tcell.NewEventMouse(x, origin+tc.target, tcell.Button1, 0))
								a.handleEvent(tcell.NewEventMouse(x, origin+tc.target, tcell.ButtonNone, 0))
								if pane.definition.Bounds().H != tc.stop || pane.child.grid.Bounds().H < 4 {
									t.Fatal("drag did not stop at the expected native limit with a usable grid")
								}
								resize(tc.grownHeight)
								if got := pane.definition.Bounds().H; got != tc.want {
									t.Fatalf("event delivery changed the accepted %s limit: source height %d, want %d", tc.name, got, tc.want)
								}
							})
						}
					})
				}
			})
			t.Run("hiding the strip preserves reachable grid rows", func(t *testing.T) {
				a.explorerSplit.SetRatio(0.8)
				for _, width := range []int{25, 20} {
					t.Run(map[int]string{25: "25 columns", 20: "20 columns"}[width], func(t *testing.T) {
						resize := func(width, height int) {
							screen.SetSize(width, height)
							a.handleEvent(tcell.NewEventResize(width, height))
						}
						resize(80, 30)
						pane.split.SetRatio(0.5)
						pane.layout(browser.bodyRect())
						resize(30, 14)
						if pane.definition.Focused() {
							a.handleEvent(tcell.NewEventKey(tcell.KeyTab, "", 0))
						}
						if browser.bodyRect().W != 4 || pane.detailTabsRect().H != 1 ||
							!pane.child.grid.Focused() || pane.child.grid.Bounds().H != 4 {
							t.Fatal("fixture did not focus the minimum-height grid beside a visible strip")
						}
						resize(width, 14)
						if pane.detailTabsRect().H != 0 || !pane.child.grid.Focused() ||
							pane.child.grid.Bounds().H < 4 {
							t.Fatalf("width-only shrink stranded Properties: body=%+v, grid=%+v, focused=%v",
								browser.bodyRect(), pane.child.grid.Bounds(), pane.child.grid.Focused())
						}
						height := pane.child.grid.Bounds().H
						a.handleEvent(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModCtrl))
						if !pane.child.grid.Focused() || pane.child.grid.Bounds().H <= height {
							t.Fatal("Ctrl+Up could not grow the width-hidden lower grid")
						}
						a.handleEvent(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
						if !pane.definition.Focused() {
							t.Fatal("Shift+Tab did not return to the narrow source")
						}
						a.handleEvent(tcell.NewEventKey(tcell.KeyTab, "", 0))
						resize(30, 14)
						if !pane.child.grid.Focused() || pane.detailTabsRect().H != 1 {
							t.Fatal("widening lost grid focus or did not restore the strip")
						}
					})
				}
			})
		})
	}
}

func TestModuleDetailsTinyHeightKeepsDependencyErrorReachable(t *testing.T) {
	for _, typ := range []NodeType{NodeView, NodeStoredProcedure, NodeFunction} {
		t.Run(nodeTypeName(typ), func(t *testing.T) {
			const message = "denied"
			columns := typedColumnResp()
			columns.match, columns.arg = "c.object_id = OBJECT_ID(@p1)", "[sales].[Example]"
			sc, _ := newGConn(t, moduleDetailsResponses(
				dbByNameResp(idxDatabase, 5),
				moduleDefinitionResponse("[sales].[Example]", "SELECT 'module source';"),
				columns,
				fakeResponse{match: "sys.dm_sql_referencing_entities", cols: 5, err: errors.New(message)},
			)...)
			a, screen := newStatusTestApp(t, 80, 30)
			a.setScreen(&reviewResizeScreen{screen})
			a.connections = append(a.connections, sc)
			a.showObjectExplorerDetails()
			browser := a.detailBrowser
			t.Cleanup(browser.Close)
			browser.ShowNodeDetails(a, &explorerNode{data: nodeData{
				Type: typ, DBName: idxDatabase, Schema: idxSchema, Name: "Example", FuncType: "FN", conn: sc,
			}})
			drainUntil(t, a, func() bool {
				return browser.run.Idle() && browser.objectPane.child.run.Idle()
			}, "module before failed dependency resize")
			pane := browser.objectPane
			if typ == NodeView {
				a.handleEvent(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
				drainUntil(t, a, pane.child.run.Idle, "failed Used by tab")
			}
			preferred := pane.definition.Bounds().H
			a.handleEvent(tcell.NewEventKey(tcell.KeyTab, "", 0))
			for _, height := range []int{13, 12, 13, 30} {
				screen.SetSize(80, height)
				a.handleEvent(tcell.NewEventResize(80, height))
				wantTabH := 1
				if height == 12 {
					wantTabH = 0
				}
				r := pane.child.grid.Bounds()
				if pane.detailTabsRect().H != wantTabH || r.H < 4 || !pane.child.grid.Focused() {
					t.Fatalf("%d-row terminal hid the dependency error or stranded its grid: body=%+v, tab=%+v, grid=%+v, focused=%v",
						height, browser.bodyRect(), pane.detailTabsRect(), r, pane.child.grid.Focused())
				}
				buffer := core.NewBuffer(80, height)
				browser.Draw(buffer)
				var rendered strings.Builder
				for y := r.Y; y < r.Bottom(); y++ {
					for x := r.X; x < r.Right(); x++ {
						text, _, _ := buffer.Get(x, y)
						rendered.WriteString(text)
					}
				}
				if !strings.Contains(rendered.String(), message) || !strings.Contains(rendered.String(), "Error") {
					t.Fatalf("%d-row terminal did not render the dependency failure: %q", height, rendered.String())
				}
				a.handleEvent(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
				if !pane.definition.Focused() {
					t.Fatal("Shift+Tab did not reach the source beside the dependency error")
				}
				a.handleEvent(tcell.NewEventKey(tcell.KeyTab, "", 0))
				if !pane.child.grid.Focused() {
					t.Fatal("Tab did not return to the dependency error grid")
				}
			}
			if pane.definition.Bounds().H != preferred {
				t.Fatal("hiding the tab strip replaced the preferred source split")
			}
		})
	}
}

func TestModuleDetailsWithoutDependentsShowsOnlyDefinition(t *testing.T) {
	const body = "CREATE PROCEDURE sales.Example AS\nSELECT 'definition';"
	for _, tc := range []struct {
		name      string
		data      nodeData
		fabric    bool
		query     string
		predicate string
	}{
		{name: "procedure", data: nodeData{Type: NodeStoredProcedure}, predicate: "o.type IN ('P','PC')"},
		{name: "scalar function", data: nodeData{Type: NodeFunction, FuncType: "FN"}},
		{name: "inline function", data: nodeData{Type: NodeFunction, FuncType: "IF"}},
		{name: "table function", data: nodeData{Type: NodeFunction, FuncType: "TF"}},
		{name: "CLR scalar function", data: nodeData{Type: NodeFunction, FuncType: "FS"}},
		{name: "CLR table function", data: nodeData{Type: NodeFunction, FuncType: "FT"}},
		{name: "DML trigger", data: nodeData{Type: NodeTrigger}, predicate: "o.type IN ('TR','TA')"},
		{name: "database trigger", data: nodeData{Type: NodeDatabaseTrigger}, query: "tr.parent_class = 0"},
		{name: "server trigger", data: nodeData{Type: NodeServerTrigger}, query: "FROM   sys.server_triggers"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := tc.data
			data.DBName, data.Schema, data.Name = idxDatabase, idxSchema, "Example"
			response := moduleDefinitionResponse("["+idxSchema+"].[Example]", body)
			response.db = idxDatabase
			query := tc.query
			if query == "" {
				query = "OBJECT_DEFINITION"
			}
			switch data.Type {
			case NodeDatabaseTrigger:
				data.Schema, data.Name = "", "ddl_audit"
				response = dbTriggerRows()
				response.rows = response.rows[1:2]
				response.rows[0][5] = body
				response.arg, response.db = data.Name, idxDatabase
			case NodeServerTrigger:
				data.DBName, data.Schema, data.Name = "", "", serverTriggerUnderTest
				response = serverTriggerPropResponses(body)[0]
			}
			sc, inst := newGConnFabric(t, tc.fabric, moduleDetailsResponses(dbByNameResp(idxDatabase, 5), response)...)
			data.conn = sc
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			browser.SetBounds(3, 3, 90, 25)
			node := &explorerNode{label: "Example", data: data}
			browser.ShowNodeDetails(a, node)
			drainUntil(t, a, func() bool {
				return browser.run.Idle() && browser.objectPane.child.run.Idle()
			}, "module definition")
			pane := browser.objectPane
			if pane == nil || pane.definition == nil || pane.definition.Text() != body ||
				!pane.definition.ReadOnly() {
				t.Fatal("module did not show its read-only definition")
			}
			if browser.grid.Bounds().W != 0 {
				t.Fatal("module exposed a left selector")
			}
			if pane.child.grid.Bounds().H != 0 || pane.definition.Bounds() != browser.bodyRect() ||
				pane.detailTabsRect().H != 0 {
				t.Fatal("module without dependencies did not retain definition-only layout")
			}
			reads := inst.Reads(query)
			if len(reads) != 1 || (tc.predicate != "" && !strings.Contains(reads[0], tc.predicate)) {
				t.Fatalf("definition read used the wrong object family: %v", reads)
			}
			if data.Type == NodeFunction && !strings.Contains(reads[0], "'XF'") {
				t.Fatal("function definition read excluded external functions")
			}
			browser.SetActive(true)
			if browser.FocusedClipboardTarget() != pane.definition || browser.grid.Focused() || pane.child.active {
				t.Fatal("definition zone did not focus the editor exclusively")
			}
			pane.definition.SelectAll()
			browser.HandleKey(tcell.NewEventKey(tcell.KeyRune, "x", 0))
			if pane.definition.Text() != body || pane.definition.SelectedText() != body {
				t.Fatal("definition editor accepted an edit or lost its copy selection")
			}
			handled := browser.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
			if handled {
				t.Fatal("Tab did not leave the full-size source for Explorer")
			}
			for _, size := range [][2]int{{90, 25}, {1, 3}, {0, 0}} {
				browser.SetBounds(3, 3, size[0], size[1])
				screen := core.NewBuffer(100, 35)
				core.FillRect(screen, core.Rect{W: 100, H: 35}, '#', tcell.StyleDefault)
				browser.Draw(screen)
				for y := range 35 {
					for x := range 100 {
						if !browser.frame.Bounds().Contains(x, y) {
							text, _, _ := screen.Get(x, y)
							if text != "#" {
								t.Fatalf("small definition panel drew outside bounds at (%d,%d)", x, y)
							}
						}
					}
				}
			}
			browser.ShowNodeDetails(a, nil)
			if browser.objectPane != nil || browser.FocusedClipboardTarget() == pane.definition {
				t.Fatal("leaving the object retained its definition or clipboard target")
			}
		})
	}
}

func TestModuleDetailsHiddenUsedByKeepsSourcePaging(t *testing.T) {
	const body = "SELECT 1;\n"
	for _, typ := range []NodeType{NodeStoredProcedure, NodeFunction} {
		t.Run(nodeTypeName(typ), func(t *testing.T) {
			source := strings.Repeat(body, 100)
			sc, _ := newGConn(t, moduleDetailsResponses(
				dbByNameResp(idxDatabase, 5), moduleDefinitionResponse("[sales].[Example]", source),
			)...)
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			browser.SetBounds(0, 0, 100, 30)
			browser.ShowNodeDetails(a, &explorerNode{data: nodeData{
				Type: typ, DBName: idxDatabase, Schema: idxSchema, Name: "Example", FuncType: "FN", conn: sc,
			}})
			drainUntil(t, a, func() bool {
				return browser.run.Idle() && browser.objectPane.child.run.Idle()
			}, "source without Used by")
			browser.SetActive(true)
			pane := browser.objectPane
			for _, key := range []tcell.Key{tcell.KeyPgDn, tcell.KeyPgUp} {
				if key == tcell.KeyPgUp {
					pane.definition.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
				}
				startRow, startCol := pane.definition.CursorPos()
				ev := tcell.NewEventKey(key, "", tcell.ModCtrl)
				if !pane.definition.HandleKey(ev) {
					t.Fatal("editor control did not handle paging")
				}
				wantRow, wantCol := pane.definition.CursorPos()
				pane.definition.SetText(source)
				if key == tcell.KeyPgUp {
					pane.definition.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
				}
				if row, col := pane.definition.CursorPos(); row != startRow || col != startCol {
					t.Fatal("paging control did not reset to the original cursor")
				}
				browser.HandleKey(ev)
				if row, col := pane.definition.CursorPos(); row != wantRow || col != wantCol {
					t.Fatalf("hidden Used by swallowed source paging: cursor=(%d,%d), want=(%d,%d)", row, col, wantRow, wantCol)
				}
			}
		})
	}
}

func TestModuleDefinitionAppClipboardAndRefresh(t *testing.T) {
	const body = "CREATE PROCEDURE sales.Example AS\nSELECT 'original';"
	definitionResponse := moduleDefinitionResponse("["+idxSchema+"].[Example]", body)
	responses := moduleDetailsResponses(dbByNameResp(idxDatabase, 5), definitionResponse)
	sc, inst := newGConn(t, responses...)
	st := parentRouterTree(t)
	a, screen := st.a, st.a.screen
	a.setScreen(nil)
	a.connections = append(a.connections, sc)
	node := &explorerNode{label: "sales.Example", data: nodeData{
		Type: NodeStoredProcedure, Schema: idxSchema, Name: "Example", DBName: idxDatabase, conn: sc,
	}}
	a.explorer.SetChildren(st.root, []*explorerNode{node})
	a.explorer.tree.Select(node)
	browser := a.detailBrowser
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "procedure definition")
	defer browser.Close()
	a.setScreen(screen)
	a.focusPanels()
	definition := browser.objectPane.definition
	bounds := definition.Bounds()
	a.handleMouse(tcell.NewEventMouse(bounds.X+4, bounds.Y, tcell.Button1, 0))
	a.handleMouse(tcell.NewEventMouse(bounds.X+4, bounds.Y, tcell.ButtonNone, 0))
	a.handleKey(tcell.NewEventKey(tcell.KeyCtrlA, "", 0))
	copied := ""
	dispatcher := a.clip()
	dispatcher.Go = func(_ string, fn func()) { fn() }
	dispatcher.Post = func(fn func()) { fn() }
	dispatcher.NativeWrite = func(text string) bool { copied = text; return true }
	dispatcher.NativeRead = func() (string, bool) { return "replacement", true }
	a.handleKey(tcell.NewEventKey(tcell.KeyCtrlC, "", 0))
	a.handleKey(tcell.NewEventKey(tcell.KeyCtrlX, "", 0))
	a.handleKey(tcell.NewEventKey(tcell.KeyCtrlV, "", 0))
	if copied != body || definition.Text() != body || definition.SelectedText() != body {
		t.Fatal("App clipboard routing lost the selection or changed read-only SQL")
	}
	row, col := definition.CursorPos()
	a.setScreen(nil)
	a.handleKey(tcell.NewEventKey(tcell.KeyF5, "", 0))
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "unchanged procedure definition")
	gotRow, gotCol := definition.CursorPos()
	if definition.SelectedText() != body || row != gotRow || col != gotCol ||
		browser.objectPane.definition != definition || len(inst.Reads("OBJECT_DEFINITION")) != 2 {
		t.Fatal("unchanged F5 did not preserve the editor or refetch exactly once")
	}
	const changed = "ALTER PROCEDURE sales.Example AS SELECT 'changed';"
	responses[1] = moduleDefinitionResponse("["+idxSchema+"].[Example]", changed)
	inst.Rescript(responses)
	browser.RefreshCurrent(a)
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "changed procedure definition")
	if definition.Text() != changed || definition.HasSelection() {
		t.Fatal("changed SQL did not replace the definition and clear the old selection")
	}
	definition.SelectAll()
	responses[1].err = errors.New("VIEW DEFINITION denied")
	inst.Rescript(responses)
	browser.RefreshCurrent(a)
	drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "denied procedure definition")
	if !strings.Contains(definition.Text(), "VIEW DEFINITION denied") || definition.HasSelection() {
		t.Fatal("failed refresh left stale SQL or a stale copy selection")
	}
	a.setScreen(screen)
	a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if a.focus != focusOnExplorer || definition.Focused() {
		t.Fatal("Tab did not return focus from the full definition to Explorer")
	}
}

func TestModuleDetailsEmptyUsedByRefreshAndCache(t *testing.T) {
	const body = "SELECT 'module definition';"
	for _, typ := range []NodeType{NodeStoredProcedure, NodeFunction} {
		for _, fabric := range []bool{false, true} {
			t.Run(nodeTypeName(typ)+map[bool]string{false: "/SQL Server", true: "/Fabric"}[fabric], func(t *testing.T) {
				query := "sys.dm_sql_referencing_entities"
				if fabric {
					query = "sys.sql_expression_dependencies sed"
				}
				sc, inst := newGConnFabric(t, fabric)
				a := newTestApp()
				browser := a.newDetailBrowser()
				t.Cleanup(browser.Close)
				browser.SetBounds(0, 0, 110, 35)
				browser.SetActive(true)
				node := &explorerNode{data: nodeData{
					Type: typ, DBName: idxDatabase, Schema: idxSchema, Name: "Example", FuncType: "FN", conn: sc,
				}}
				for i, state := range []string{"empty", "populated", "empty", "failed", "empty", "unavailable", "empty"} {
					collapsing := i > 0 && state == "empty" && browser.objectPane.focusGroup.Selected() == objectChild
					if collapsing {
						browser.Draw(core.NewBuffer(110, 35))
						r := browser.objectPane.child.grid.Bounds()
						browser.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+2, tcell.Button1, 0))
					}
					deps := fakeResponse{match: query, cols: 5}
					permission := fakeResponse{
						match: "HAS_PERMS_BY_NAME(DB_NAME(), 'DATABASE', @p1)", arg: "VIEW DEFINITION",
						cols: 1, rows: [][]driver.Value{{state != "unavailable"}},
					}
					if state == "populated" {
						deps.rows = [][]driver.Value{{idxSchema, "report", "VIEW", false, false}}
					}
					if state == "failed" {
						deps.err = errors.New("dependency read denied")
					}
					inst.Rescript([]fakeResponse{
						dbByNameResp(idxDatabase, 5),
						moduleDefinitionResponse("[sales].[Example]", body),
						deps, permission,
						{match: "SCHEMA_NAME(o.schema_id) COLLATE DATABASE_DEFAULT = @p1", cols: 10,
							rows: [][]driver.Value{{int64(1), idxSchema, "report", "V", "VIEW", "", "",
								treeFamilyCreated, treeFamilyCreated, false}}},
					})
					before := len(inst.Reads(query))
					if i == 0 {
						browser.ShowNodeDetails(a, node)
					} else if !browser.HandleKey(tcell.NewEventKey(tcell.KeyF5, "", 0)) {
						t.Fatal("F5 was not handled from the current module layout")
					}
					drainUntil(t, a, func() bool {
						return browser.run.Idle() && browser.objectPane.child.run.Idle()
					}, state+" Used by")
					pane := browser.objectPane
					if len(inst.Reads(query)) != before+1 {
						t.Fatal("module refresh did not perform exactly one dependency read")
					}
					if pane.definition.Text() != body {
						t.Fatalf("%s lost the module definition", state)
					}
					if state == "empty" {
						if browser.grid.Bounds().W != 0 || pane.child.grid.Bounds().H != 0 ||
							pane.definition.Bounds() != browser.bodyRect() || pane.detailTabsRect().H != 0 ||
							pane.focusGroup.Selected() == objectChild || !pane.definition.Focused() ||
							browser.FocusedClipboardTarget() != pane.definition {
							t.Fatal("empty Used by did not collapse to the focused full-size definition")
						}
						if source, row := statusDetailsSource(browser); source != browser || row != -1 ||
							a.statusDetailsPropertyTarget(browser) != node {
							t.Fatal("hidden Used by selector became a footer action target")
						}
						if collapsing {
							if !browser.discardMouseGesture {
								t.Fatal("disappearing Used by did not cancel its held mouse gesture")
							}
							pane.definition.SelectAll()
							r := pane.definition.Bounds()
							browser.HandleMouse(tcell.NewEventMouse(r.X+8, r.Y, tcell.Button1, 0))
							if pane.definition.SelectedText() != body {
								t.Fatal("held Used by press leaked into the enlarged definition")
							}
							browser.HandleMouse(tcell.NewEventMouse(r.X+8, r.Y, tcell.ButtonNone, 0))
							if _, held := pane.gesture.Owner(); held || browser.discardMouseGesture {
								t.Fatal("release did not clear the disappearing Used by gesture")
							}
							browser.HandleMouse(tcell.NewEventMouse(r.X+8, r.Y, tcell.Button1, 0))
							browser.HandleMouse(tcell.NewEventMouse(r.X+8, r.Y, tcell.ButtonNone, 0))
							if !pane.definition.Focused() || pane.definition.SelectedText() == body {
								t.Fatal("release did not allow a fresh click in the definition")
							}
						}
						for _, key := range []tcell.Key{tcell.KeyTab, tcell.KeyBacktab} {
							if browser.HandleKey(tcell.NewEventKey(key, "", 0)) {
								t.Fatal("empty Used by trapped focus in a hidden control")
							}
						}
						reads := len(inst.Reads(query))
						browser.ShowNodeDetails(a, nil)
						browser.ShowNodeDetails(a, node)
						if !browser.run.Idle() || !browser.objectPane.child.run.Idle() ||
							browser.objectPane.definition.Bounds() != browser.bodyRect() ||
							len(inst.Reads(query)) != reads {
							t.Fatal("cached empty Used by lost its source-only layout or refetched")
						}
						continue
					}
					if browser.grid.Bounds().W != 0 || pane.child.grid.Bounds().H == 0 ||
						pane.definition.Bounds() == browser.bodyRect() {
						t.Fatalf("%s Used by was hidden as if it were empty", state)
					}
					if state == "unavailable" && (len(pane.child.base.rows) != 1 ||
						pane.child.base.rows[0][0] != "N/A") {
						t.Fatal("hidden dependency metadata lost its unavailable row")
					}
					if state == "failed" && pane.child.grid.Status() != "Error" {
						t.Fatal("dependency failure was not displayed")
					}
					if state == "populated" {
						for range 3 {
							if pane.focusGroup.Selected() == objectChild {
								break
							}
							browser.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
						}
						if !pane.child.grid.Focused() {
							t.Fatal("populated Used by could not receive focus")
						}
					}
				}
			})
		}
	}
}

func TestModuleDetailsUnavailableDefinition(t *testing.T) {
	for _, tc := range []struct {
		name string
		body driver.Value
		err  error
	}{
		{name: "encrypted or CLR", body: nil},
		{name: "empty", body: " \r\n\t"},
		{name: "denied", err: errors.New("VIEW DEFINITION denied")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := moduleDefinitionResponse("["+idxSchema+"].[Example]", tc.body)
			response.err = tc.err
			sc, _ := newGConn(t, moduleDetailsResponses(dbByNameResp(idxDatabase, 5), response)...)
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			browser.ShowNodeDetails(a, &explorerNode{data: nodeData{
				Type: NodeFunction, FuncType: "XF", Schema: idxSchema, Name: "Example", DBName: idxDatabase, conn: sc,
			}})
			drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "unavailable module definition")
			text := browser.objectPane.definition.Text()
			if !strings.HasPrefix(text, "-- Definition unavailable") ||
				(tc.err != nil && !strings.Contains(text, tc.err.Error())) {
				t.Fatalf("unavailable definition left blank/loading text: %q", text)
			}
		})
	}
}

func TestModuleDetailsErrorLinesStayCommented(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ending string
	}{
		{name: "LF", ending: "\n"},
		{name: "CRLF", ending: "\r\n"},
		{name: "CR", ending: "\r"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := moduleDefinitionResponse("["+idxSchema+"].[Example]", nil)
			response.err = errors.New("definition read failed" + tc.ending + "second line" + tc.ending + "third line")
			sc, _ := newGConn(t, moduleDetailsResponses(dbByNameResp(idxDatabase, 5), response)...)
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			browser.ShowNodeDetails(a, &explorerNode{data: nodeData{
				Type: NodeStoredProcedure, Schema: idxSchema, Name: "Example", DBName: idxDatabase, conn: sc,
			}})
			drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "multiline definition error")
			text := browser.objectPane.definition.Text()
			if len(strings.Split(text, "\n")) != 3 ||
				!strings.HasSuffix(text, "\n-- second line\n-- third line") {
				t.Fatalf("error lines escaped their comments or gained extra line breaks: %q", text)
			}
			if !strings.HasPrefix(text, "-- Definition unavailable: ") {
				t.Fatalf("missing definition error comment: %q", text)
			}
		})
	}
}

func TestModuleDetailsKeepsDefinitionsInTheirDatabase(t *testing.T) {
	const qualified = "[sales].[Example]"
	bodies := map[string]string{
		"firstdb":  "CREATE FUNCTION sales.Example() RETURNS int AS BEGIN RETURN 1; END;",
		"seconddb": "CREATE FUNCTION sales.Example() RETURNS int AS BEGIN RETURN 2; END;",
	}
	var responses []fakeResponse
	for database, body := range bodies {
		response := moduleDefinitionResponse(qualified, body)
		response.db = database
		responses = append(responses, dbByNameResp(database, 5), response)
	}
	for _, azure := range []bool{false, true} {
		t.Run(map[bool]string{false: "SQL Server", true: "database scoped"}[azure], func(t *testing.T) {
			sc, inst := newGConnOnAzure(t, map[bool]int{false: 3, true: 5}[azure], moduleDetailsResponses(responses...)...)
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			first := &explorerNode{data: nodeData{
				Type: NodeFunction, FuncType: "FN", DBName: "firstdb", Schema: "sales", Name: "Example", conn: sc,
			}}
			second := &explorerNode{data: first.data}
			second.data.DBName = "seconddb"
			for _, node := range []*explorerNode{first, second, first} {
				browser.ShowNodeDetails(a, node)
				drainUntil(t, a, func() bool { return browser.run.Idle() && browser.objectPane.child.run.Idle() }, "database-scoped module definition")
				if got := browser.objectPane.definition.Text(); got != bodies[node.data.DBName] {
					t.Fatalf("%s showed another database's definition: %q", node.data.DBName, got)
				}
			}
			if len(inst.Reads("OBJECT_DEFINITION")) != 2 {
				t.Fatal("reselecting a cached function refetched its definition")
			}
		})
	}
}

func TestModuleDetailsDropsQueuedResultsAfterLeaving(t *testing.T) {
	for _, action := range []string{"another module", "empty selection", "close"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const firstBody = "CREATE PROCEDURE sales.First AS SELECT 'stale';"
				const secondBody = "CREATE FUNCTION sales.Second() RETURNS int AS BEGIN RETURN 2; END;"
				sc, _ := newGConn(t, moduleDetailsResponses(dbByNameResp(idxDatabase, 5),
					moduleDefinitionResponse("[sales].[First]", firstBody),
					moduleDefinitionResponse("[sales].[Second]", secondBody))...)
				a := newTestApp()
				browser := a.newDetailBrowser()
				defer browser.Close()
				first := &explorerNode{data: nodeData{
					Type: NodeStoredProcedure, DBName: idxDatabase, Schema: "sales", Name: "First", conn: sc,
				}}
				browser.ShowNodeDetails(a, first)
				synctest.Wait()
				previous := browser.objectPane.definition
				switch action {
				case "another module":
					browser.ShowNodeDetails(a, &explorerNode{data: nodeData{
						Type: NodeFunction, DBName: idxDatabase, Schema: "sales", Name: "Second", conn: sc,
					}})
				case "empty selection":
					browser.ShowNodeDetails(a, nil)
				case "close":
					browser.Close()
				}
				synctest.Wait()
				a.drainPending()
				if _, cached := browser.cache[first]; cached || previous.Text() == firstBody {
					t.Fatal("a superseded module completion reached the editor or cache")
				}
				if action == "another module" && browser.objectPane.definition.Text() != secondBody {
					t.Fatal("the queued old procedure overwrote the newly selected function")
				}
				if action == "empty selection" && browser.objectPane != nil {
					t.Fatal("a queued definition recreated the cleared pane")
				}
			})
		})
	}
}

func TestModuleDetailsDropsQueuedUsedByAfterSwitch(t *testing.T) {
	for _, typ := range []NodeType{NodeStoredProcedure, NodeFunction} {
		for _, fabric := range []bool{false, true} {
			t.Run(nodeTypeName(typ)+map[bool]string{false: "/SQL Server", true: "/Fabric"}[fabric], func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					query := "sys.dm_sql_referencing_entities"
					if fabric {
						query = "sys.sql_expression_dependencies sed"
					}
					const metadataQuery = "SCHEMA_NAME(o.schema_id) COLLATE DATABASE_DEFAULT = @p1"
					const secondBody = "SELECT 'replacement definition';"
					sc, inst := newGConnFabric(t, fabric, moduleDetailsResponses(
						dbByNameResp(idxDatabase, 5),
						moduleDefinitionResponse("[sales].[First]", "SELECT 'obsolete definition';"),
						moduleDefinitionResponse("[sales].[Second]", secondBody),
						fakeResponse{match: query, arg: "[sales].[First]", cols: 5,
							rows: [][]driver.Value{{idxSchema, "report", "VIEW", false, false}}},
						fakeResponse{match: metadataQuery, cols: 10,
							rows: [][]driver.Value{{int64(1), idxSchema, "report", "V", "VIEW", "", "",
								treeFamilyCreated, treeFamilyCreated, false}}},
					)...)
					a := newTestApp()
					browser := a.newDetailBrowser()
					defer browser.Close()
					browser.SetBounds(0, 0, 110, 35)
					browser.ShowNodeDetails(a, &explorerNode{data: nodeData{
						Type: typ, DBName: idxDatabase, Schema: idxSchema, Name: "First", FuncType: "FN", conn: sc,
					}})
					synctest.Wait()
					a.drainPending()
					synctest.Wait()
					previous := browser.objectPane
					if len(readContexts(inst, metadataQuery)) != 1 || previous.child.run.Idle() ||
						previous.child.base.cols != nil || a.wake.Pending() == 0 {
						t.Fatal("obsolete Used by result was not queued before switching owners")
					}
					a.postAndWake(func() {
						if browser.grid.Bounds().W != 0 ||
							browser.objectPane.definition.Bounds() != browser.bodyRect() {
							t.Fatal("obsolete Used by callback changed the replacement module layout")
						}
					})
					next := NodeFunction
					if typ == NodeFunction {
						next = NodeStoredProcedure
					}
					browser.ShowNodeDetails(a, &explorerNode{data: nodeData{
						Type: next, DBName: idxDatabase, Schema: idxSchema, Name: "Second", FuncType: "FN", conn: sc,
					}})
					drainUntil(t, a, func() bool {
						return browser.run.Idle() && browser.objectPane.child.run.Idle()
					}, "replacement module and obsolete dependency callbacks")
					if browser.objectPane.definition.Text() != secondBody || browser.grid.Bounds().W != 0 ||
						len(previous.child.base.rows) != 0 || len(browser.childCache) != 1 {
						t.Fatal("obsolete Used by result reached the replacement module or shared cache")
					}
				})
			})
		}
	}
}

func TestModuleDetailsShowsSourceBeforeUsedByLoads(t *testing.T) {
	const body = "SELECT 'module definition';"
	for _, typ := range []NodeType{NodeStoredProcedure, NodeFunction} {
		for _, fabric := range []bool{false, true} {
			for _, populated := range []bool{false, true} {
				name := nodeTypeName(typ) + map[bool]string{false: "/SQL Server", true: "/Fabric"}[fabric] +
					map[bool]string{false: "/empty", true: "/populated"}[populated]
				t.Run(name, func(t *testing.T) {
					query := "sys.dm_sql_referencing_entities"
					if fabric {
						query = "sys.sql_expression_dependencies sed"
					}
					gate := make(chan struct{}, 1)
					defer close(gate)
					deps := fakeResponse{match: query, cols: 5, block: gate}
					if populated {
						deps.rows = [][]driver.Value{{idxSchema, "report", "VIEW", false, false}}
					}
					sc, inst := newGConnFabric(t, fabric, moduleDetailsResponses(
						dbByNameResp(idxDatabase, 5),
						moduleDefinitionResponse("[sales].[Example]", body), deps,
						fakeResponse{match: "SCHEMA_NAME(o.schema_id) COLLATE DATABASE_DEFAULT = @p1", cols: 10,
							rows: [][]driver.Value{{int64(1), idxSchema, "report", "V", "VIEW", "", "",
								treeFamilyCreated, treeFamilyCreated, false}}},
					)...)
					a := newTestApp()
					browser := a.newDetailBrowser()
					defer browser.Close()
					browser.SetBounds(0, 0, 110, 35)
					browser.ShowNodeDetails(a, &explorerNode{data: nodeData{
						Type: typ, DBName: idxDatabase, Schema: idxSchema, Name: "Example", FuncType: "FN", conn: sc,
					}})
					pane := browser.objectPane
					sourceOnly := func() bool {
						return browser.grid.Bounds().W == 0 && pane.child.grid.Bounds().H == 0 &&
							pane.definition.Bounds() == browser.bodyRect() && pane.detailTabsRect().H == 0
					}
					if !sourceOnly() {
						t.Fatal("loading module exposed a lower properties pane before dependencies were known")
					}
					drainUntil(t, a, func() bool {
						return browser.run.Idle() && pane.definition.Text() == body &&
							len(readContexts(inst, query)) == 1
					}, "source definition while dependencies are blocked")
					if !sourceOnly() || pane.child.run.Idle() {
						t.Fatal("pending dependency read shrank the full-size source")
					}
					browser.SetActive(true)
					if populated {
						source := pane.definition.Bounds()
						browser.HandleMouse(tcell.NewEventMouse(source.X+8, source.Bottom()-2, tcell.Button1, 0))
					}
					pane.definition.SelectAll()
					gate <- struct{}{}
					drainUntil(t, a, pane.child.run.Idle, "dependency result")
					if populated {
						if browser.grid.Bounds().W != 0 || pane.child.grid.Bounds().H == 0 ||
							pane.definition.Bounds() == browser.bodyRect() || len(pane.child.base.rows) != 1 {
							t.Fatal("confirmed dependencies did not populate the lower table")
						}
					} else if !sourceOnly() {
						t.Fatal("empty dependencies exposed the properties pane")
					}
					if populated {
						target := pane.child.grid.Bounds()
						browser.HandleMouse(tcell.NewEventMouse(target.X+2, target.Y+2, tcell.Button1, 0))
						browser.HandleMouse(tcell.NewEventMouse(target.X+2, target.Y+2, tcell.ButtonNone, 0))
					}
					if !pane.definition.Focused() || pane.definition.SelectedText() != body {
						t.Fatal("dependency completion redirected a held source gesture or lost its selection")
					}
				})
			}
		}
	}
}
