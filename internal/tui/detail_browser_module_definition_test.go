package tui

import (
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
)

func TestModuleDetailsShowsFullPanelDefinition(t *testing.T) {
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
		{name: "external function", data: nodeData{Type: NodeFunction, FuncType: "XF"}, fabric: true},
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
			sc, inst := newGConnFabric(t, tc.fabric, dbByNameResp(idxDatabase, 5), response)
			data.conn = sc
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			browser.SetBounds(3, 3, 90, 25)
			node := &explorerNode{label: "Example", data: data}
			browser.ShowNodeDetails(a, node)
			drainUntil(t, a, func() bool { return browser.run.Idle() }, "module definition")
			pane := browser.objectPane
			if pane == nil || pane.definition == nil || pane.definition.Text() != body ||
				!pane.definition.ReadOnly() || pane.definition.Bounds() != browser.bodyRect() {
				t.Fatal("module did not show its definition in a full-panel read-only editor")
			}
			if browser.grid.Bounds().W != 0 || pane.child.grid.Bounds().H != 0 ||
				pane.child.currentNode != nil || len(browser.rowObjs) != 0 {
				t.Fatal("definition-only Details loaded or exposed a child grid")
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
				t.Fatal("definition-only panel did not focus the editor exclusively")
			}
			pane.definition.SelectAll()
			browser.HandleKey(tcell.NewEventKey(tcell.KeyRune, "x", 0))
			if pane.definition.Text() != body || pane.definition.SelectedText() != body {
				t.Fatal("definition editor accepted an edit or lost its copy selection")
			}
			if browser.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0)) {
				t.Fatal("definition-only panel trapped Tab in a hidden grid")
			}
			for _, size := range [][2]int{{90, 25}, {1, 3}, {0, 0}} {
				browser.SetBounds(3, 3, size[0], size[1])
				screen := core.NewBuffer(100, 35)
				core.FillRect(screen, core.Rect{W: 100, H: 35}, '#', tcell.StyleDefault)
				browser.Draw(screen)
				for y := range 35 {
					for x := range 100 {
						if !browser.rect.Contains(x, y) {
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

func TestModuleDefinitionAppClipboardAndRefresh(t *testing.T) {
	const body = "CREATE PROCEDURE sales.Example AS\nSELECT 'original';"
	definitionResponse := moduleDefinitionResponse("["+idxSchema+"].[Example]", body)
	responses := []fakeResponse{dbByNameResp(idxDatabase, 5), definitionResponse}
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
	drainUntil(t, a, func() bool { return browser.run.Idle() }, "procedure definition")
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
	drainUntil(t, a, func() bool { return browser.run.Idle() }, "unchanged procedure definition")
	gotRow, gotCol := definition.CursorPos()
	if definition.SelectedText() != body || row != gotRow || col != gotCol ||
		browser.objectPane.definition != definition || len(inst.Reads("OBJECT_DEFINITION")) != 2 {
		t.Fatal("unchanged F5 did not preserve the editor or refetch exactly once")
	}
	const changed = "ALTER PROCEDURE sales.Example AS SELECT 'changed';"
	responses[1] = moduleDefinitionResponse("["+idxSchema+"].[Example]", changed)
	inst.Rescript(responses)
	browser.RefreshCurrent(a)
	drainUntil(t, a, func() bool { return browser.run.Idle() }, "changed procedure definition")
	if definition.Text() != changed || definition.HasSelection() {
		t.Fatal("changed SQL did not replace the definition and clear the old selection")
	}
	definition.SelectAll()
	responses[1].err = errors.New("VIEW DEFINITION denied")
	inst.Rescript(responses)
	browser.RefreshCurrent(a)
	drainUntil(t, a, func() bool { return browser.run.Idle() }, "denied procedure definition")
	if !strings.Contains(definition.Text(), "VIEW DEFINITION denied") || definition.HasSelection() {
		t.Fatal("failed refresh left stale SQL or a stale copy selection")
	}
	a.setScreen(screen)
	a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if a.focus != focusOnExplorer || definition.Focused() {
		t.Fatal("Tab did not return focus from the full-panel definition to Explorer")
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
			sc, _ := newGConn(t, dbByNameResp(idxDatabase, 5), response)
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			browser.ShowNodeDetails(a, &explorerNode{data: nodeData{
				Type: NodeFunction, FuncType: "XF", Schema: idxSchema, Name: "Example", DBName: idxDatabase, conn: sc,
			}})
			drainUntil(t, a, func() bool { return browser.run.Idle() }, "unavailable module definition")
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
			sc, _ := newGConn(t, dbByNameResp(idxDatabase, 5), response)
			a := newTestApp()
			browser := a.newDetailBrowser()
			defer browser.Close()
			browser.ShowNodeDetails(a, &explorerNode{data: nodeData{
				Type: NodeStoredProcedure, Schema: idxSchema, Name: "Example", DBName: idxDatabase, conn: sc,
			}})
			drainUntil(t, a, func() bool { return browser.run.Idle() }, "multiline definition error")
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
			sc, inst := newGConnOnAzure(t, map[bool]int{false: 3, true: 5}[azure], responses...)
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
				drainUntil(t, a, func() bool { return browser.run.Idle() }, "database-scoped module definition")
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
				sc, _ := newGConn(t, dbByNameResp(idxDatabase, 5),
					moduleDefinitionResponse("[sales].[First]", firstBody),
					moduleDefinitionResponse("[sales].[Second]", secondBody))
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
