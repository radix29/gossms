package tui

import (
	"database/sql/driver"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
)

func TestReviewColumnDeleteUsesOwnerAlterGrant(t *testing.T) {
	for _, granted := range []int64{0, 1} {
		sc := classOneConn(t, nil, false, map[string]int64{"O:ALTER": granted})
		a := newTestApp()
		pane := newOpsPane(a, sc, []nodeData{{
			Type: NodeColumn, DBName: "appdb", Schema: "sales", TableName: "Thing", Name: "legacy_note",
		}})
		_, enabled, note, _ := paneDeleteItem(t, a, pane)
		if enabled != (granted == 1) {
			t.Fatalf("owner ALTER=%d: enabled=%v, note=%s", granted, enabled, note)
		}
	}
}

func TestReviewChildDeleteUsesOwnerAlterGrant(t *testing.T) {
	for _, typ := range []NodeType{NodeColumn, NodeIndex, NodeStatistic, NodeKey, NodeForeignKey, NodeCheck} {
		for _, grant := range []int64{0, 1} {
			sc := classOneConn(t, nil, false, map[string]int64{"O:ALTER": grant})
			a := newTestApp()
			data := nodeData{Type: typ, DBName: "appdb", Schema: "sales", TableName: "Thing", Name: "Child", conn: sc}
			pane := newOpsPane(a, sc, []nodeData{data})
			_, enabled, note, _ := paneDeleteItem(t, a, pane)
			pane.Close()
			if enabled != (grant == 1) {
				t.Errorf("type=%v owner ALTER=%d: Details enabled=%v, note=%s", typ, grant, enabled, note)
			}
			found := false
			for _, item := range a.objectOpsMenuItems(&explorerNode{data: data}) {
				if item.Label == "Delete..." {
					found = true
					if (item.Enabled == nil || item.Enabled()) != (grant == 1) {
						t.Errorf("type=%v owner ALTER=%d: wrong tree Delete gate", typ, grant)
					}
				}
			}
			if !found {
				t.Fatalf("type=%v had no tree Delete control", typ)
			}
		}
	}
}

func TestReviewRetiredOwnerRejectsCapturedDelete(t *testing.T) {
	for _, confirmationOpen := range []bool{false, true} {
		t.Run(map[bool]string{false: "menu", true: "confirmation"}[confirmationOpen], func(t *testing.T) {
			sc, inst := newGConn(t, tablePaneResponses()...)
			a := newTestApp()
			addTestConnOf(a, sc)
			a.explorer.tree.Load = func(*explorerNode) {}
			root := a.explorer.tree.Roots()[0]
			owner := tablePaneNode(nodeData{conn: sc})
			a.explorer.SetChildren(root, []*explorerNode{owner})
			browser := a.newDetailBrowser()
			a.detailBrowser = browser
			defer browser.Close()
			browser.ShowNodeDetails(a, owner)
			drainUntil(t, a, func() bool {
				return browser.run.Idle() && browser.objectPane.child.run.Idle()
			}, "embedded Columns")
			_, enabled, _, run := paneDeleteItem(t, a, browser.objectPane.child)
			if !enabled {
				t.Fatal("live owner Delete was withheld")
			}
			if confirmationOpen {
				run()
			}
			a.explorer.tree.Reload(root)
			if !owner.Retired() {
				t.Fatal("test did not retire the owner")
			}
			if confirmationOpen {
				answerDelete(t, a, false)
				settleDetails(a)
			} else {
				run()
				if a.confirmDialog().Visible() {
					t.Fatal("captured menu opened Delete for a retired owner")
				}
			}
			if len(inst.StatementsIn(idxDatabase)) != 0 {
				t.Fatalf("retired owner dispatched a write: %v", inst.StatementsIn(idxDatabase))
			}
		})
	}
}

func TestReviewReplacementRejectsCapturedDelete(t *testing.T) {
	a := newTestApp()
	sc, _ := opTestConn(t)
	pane := newOpsPane(a, sc, opsPaneObjects())
	pane.showRows([]string{"Name"}, [][]string{{"Alpha"}, {"Beta"}, {"Gamma"}}, opsPaneObjects())
	selectPaneRows(pane, 1, 2)
	_, _, _, run := paneDeleteItem(t, a, pane)
	pane.grid.HandleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl))
	if !pane.grid.OverlayActive() {
		t.Fatal("context menu did not open")
	}
	pane.showRows([]string{"Name"}, [][]string{{"Alpha"}}, opsPaneObjects()[:1])
	if pane.grid.OverlayActive() {
		t.Error("replacement left a source-bound menu open")
	}
	run()
	if a.confirmDialog().Visible() {
		t.Fatal("replacement retained the old Delete selection")
	}
}

func TestReviewProgressiveResortRejectsCapturedDelete(t *testing.T) {
	a := newTestApp()
	sc, _ := opTestConn(t)
	pane := newOpsPane(a, sc, opsPaneObjects())
	defer pane.Close()
	rows := [][]string{{"Alpha", "1"}, {"Beta", "2"}, {"Gamma", "3"}}
	pane.showRows([]string{"Name", "Row Count"}, rows, opsPaneObjects())
	pane.grid.SetSort(controls.GridSort{Column: "Row Count"})
	selectPaneRows(pane, 1, 2)
	label, enabled, _, run := paneDeleteItem(t, a, pane)
	if !enabled || label != "Delete 2 Tables..." {
		t.Fatal("test did not capture a two-table Delete")
	}
	pane.grid.HandleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl))
	if !pane.grid.OverlayActive() {
		t.Fatal("context menu did not open")
	}
	_, seq := pane.run.begin(t.Context(), pane.currentNode)
	rows[0][1] = "4"
	pane.cacheOnlyObjects(a, pane.currentNode, seq, pane.base.cols, rows, pane.base.objs, nil)
	a.drainPending()
	if pane.grid.OverlayActive() {
		t.Error("progressive resort left the captured menu open")
	}
	run()
	if a.confirmDialog().Visible() {
		t.Fatal("progressive resort retained the old Delete selection")
	}
	if got := pane.grid.Row(pane.grid.SelectedRow())[0]; got != "Gamma" {
		t.Fatalf("resort lost the cursor's object: %q", got)
	}
}

func TestReviewDefinitionMenuReleasesDisposedEditor(t *testing.T) {
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.prepareObjectPane(a, &explorerNode{data: nodeData{Type: NodeView}})
	p := browser.objectPane
	p.definition.SetText("SELECT 123")
	p.definition.SelectAll()
	p.definition.OnRightClick(2, 2)
	if !a.contextMenu.OverlayActive() {
		t.Fatal("definition menu did not open")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
	if len(a.contextMenu.Items()) != 0 {
		t.Error("dismissed menu retained its definition editor")
	}
	p.definition.OnRightClick(2, 2)
	browser.prepareObjectPane(a, nil)
	if a.contextMenu.OverlayActive() || len(a.contextMenu.Items()) != 0 {
		t.Fatal("disposed definition retained its source-bound menu")
	}
	// Clearing a definition must not dismiss a later, unrelated popup.
	browser.prepareObjectPane(a, &explorerNode{data: nodeData{Type: NodeView}})
	a.contextMenu.Show(1, 1, []controls.MenuItem{{Label: "unrelated"}})
	browser.prepareObjectPane(a, nil)
	if !a.contextMenu.OverlayActive() {
		t.Fatal("definition disposal dismissed an unrelated menu")
	}
}

func TestReviewDefinitionCopyRejectsReplacedTarget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var writes []string
		old := clipboardWriter
		clipboardWriter = func(text string) bool {
			writes = append(writes, text)
			return true
		}
		defer func() { clipboardWriter = old }()

		a := newClipboardTestApp()
		browser := a.newDetailBrowser()
		defer browser.Close()
		a.panels.AddPanel(browser)
		browser.prepareObjectPane(a, &explorerNode{data: nodeData{Type: NodeView}})
		definition := browser.objectPane.definition
		browser.SetBounds(0, 0, 80, 24)
		a.focusPanels()
		definition.SetText("SELECT 123")
		definition.SelectAll()
		if a.activeClipboardTarget() != clipboardTarget(definition) {
			t.Fatal("definition is not the active clipboard target")
		}
		copyAction := func() func() {
			t.Helper()
			for _, item := range a.contextMenu.Items() {
				if item.Label == "Copy" && (item.Enabled == nil || item.Enabled()) {
					return item.Action
				}
			}
			t.Fatal("no enabled Copy action")
			return nil
		}
		definition.OnRightClick(2, 2)
		staleCopy := copyAction()
		staleCopy()
		synctest.Wait()
		if len(writes) != 1 || writes[0] != "SELECT 123" {
			t.Fatalf("live definition Copy wrote %q", writes)
		}

		browser.prepareObjectPane(a, nil)
		qp := focusedQueryPanel(t, a)
		a.jumpToPanel(a.panels.Count() - 1)
		qp.editor.SetText("SELECT 456")
		qp.editor.SelectAll()
		if a.activeClipboardTarget() != clipboardTarget(qp.editor) {
			t.Fatal("replacement editor is not the active clipboard target")
		}
		qp.editor.OnRightClick(2, 2)
		currentCopy := copyAction()
		status, copies := a.statusText, a.clip().Copies()
		staleCopy()
		synctest.Wait()
		if len(writes) != 1 || a.clip().Copies() != copies || a.statusText != status {
			t.Fatalf("orphaned Copy acted on the replacement target: writes=%q", writes)
		}
		if !a.contextMenu.OverlayActive() || a.clipboardMenuTarget != clipboardTarget(qp.editor) {
			t.Fatal("orphaned Copy disturbed the replacement menu")
		}
		currentCopy()
		synctest.Wait()
		if len(writes) != 2 || writes[1] != "SELECT 456" {
			t.Fatalf("replacement menu Copy stopped working: %q", writes)
		}
	})
}

func TestReviewReplacedRowsRejectScriptConfirmation(t *testing.T) {
	for _, replaced := range []bool{false, true} {
		t.Run(map[bool]string{false: "live", true: "replaced"}[replaced], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := newTestApp()
				sc, inst := opTestConn(t)
				pane := newOpsPane(a, sc, opsPaneObjects())
				defer pane.Close()
				selectPaneRows(pane, 1, 1)
				_, enabled, _, run := paneDeleteItem(t, a, pane)
				if !enabled {
					t.Fatal("live row Delete was withheld")
				}
				run()
				before := a.panels.Count()
				if replaced {
					pane.showRows([]string{"Name"}, [][]string{{"Alpha"}}, opsPaneObjects()[:1])
				}
				answerScript(t, a, false)
				synctest.Wait()
				a.drainPending()
				if stmts := inst.Statements(); len(stmts) != 0 {
					t.Fatalf("Script executed statements: %q", stmts)
				}
				if a.confirmDialog().Visible() {
					t.Fatal("Script left the confirmation open")
				}
				if replaced {
					if a.panels.Count() != before {
						t.Fatal("stale confirmation opened a query for the replaced row")
					}
				} else if text := scriptedText(t, a, before); !strings.Contains(text, "DROP TABLE [sales].[Beta]") {
					t.Fatalf("live Script did not preserve the selected row: %s", text)
				}
			})
		})
	}
}

func TestReviewIndexDeleteInvalidatesMatchingTableAggregates(t *testing.T) {
	sc, inst := newGConn(t, dbByNameResp(idxDatabase, 5), idxTableResp(),
		idxListResp("IX_Orders_CustomerID", 3, plainIndex()), idxColumnsResp())
	a := newTestApp()
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	defer browser.Close()
	stale := map[*explorerNode]bool{}
	for _, data := range []nodeData{
		{Type: NodeTables, DBName: idxDatabase},
		{Type: NodeSchemaGroup, GroupOf: NodeTables, DBName: idxDatabase, Schema: idxSchema},
		{Type: NodeSchemaGroup, GroupOf: NodeTables, DBName: idxDatabase, Schema: "other"},
		{Type: NodeGraphTables, DBName: idxDatabase},
		{Type: NodeSchemaGroup, GroupOf: NodeGraphTables, DBName: idxDatabase, Schema: idxSchema},
		{Type: NodeSchemaGroup, GroupOf: NodeGraphTables, DBName: idxDatabase, Schema: "other"},
		{Type: NodeFileTables, DBName: idxDatabase},
		{Type: NodeSchemaGroup, GroupOf: NodeFileTables, DBName: idxDatabase, Schema: idxSchema},
		{Type: NodeSchemaGroup, GroupOf: NodeFileTables, DBName: idxDatabase, Schema: "other"},
		{Type: NodeTables, DBName: "otherdb"},
		{Type: NodeGraphTables, DBName: "otherdb"},
		{Type: NodeFileTables, DBName: "otherdb"},
		{Type: NodeViews, DBName: idxDatabase},
		{Type: NodeSchemaGroup, GroupOf: NodeViews, DBName: idxDatabase, Schema: idxSchema},
	} {
		for _, conn := range []*db.ServerConn{sc, {}} {
			data.conn = conn
			n := &explorerNode{data: data}
			browser.cache[n], browser.run.pending[n] = &detailResult{}, 123
			stale[n] = conn == sc && data.DBName == idxDatabase &&
				(data.Type == NodeTables || data.Type == NodeGraphTables || data.Type == NodeFileTables ||
					data.Type == NodeSchemaGroup && data.GroupOf != NodeViews && data.Schema == idxSchema)
		}
	}
	a.confirmDeleteObjects(sc, []nodeData{{
		Type: NodeIndex, DBName: idxDatabase, Schema: idxSchema, TableName: idxTable, Name: "IX_Orders_CustomerID",
	}}, func() {})
	answerDelete(t, a, false)
	drainUntil(t, a, func() bool { return !a.progressDialog().Visible() }, "index Delete")
	if len(inst.StatementsIn(idxDatabase)) != 1 {
		t.Fatal("index Delete was not executed")
	}
	for node, wantStale := range stale {
		_, cached := browser.cache[node]
		_, pending := browser.run.pending[node]
		if cached == wantStale || pending == wantStale {
			t.Errorf("aggregate %+v: cached=%v pending=%v, stale=%v", node.data, cached, pending, wantStale)
		}
	}
}

// The Details pane's Delete, driven the way a user drives it: rows selected in
// the grid, the item taken off the cell menu, the confirmation answered, and
// the statements read back off the scripted instance. What these pin is that
// the batch acts on the rows that are selected and on nothing else — a pane
// that deleted the first row, or the whole folder, looks identical from the
// menu.

// opsPaneObjects is three tables in two schemas, so a test can select a middle
// row and a selection can span schemas.
func opsPaneObjects() []nodeData {
	return []nodeData{
		{Type: NodeTable, DBName: "appdb", Schema: "dbo", Name: "Alpha"},
		{Type: NodeTable, DBName: "appdb", Schema: "sales", Name: "Beta"},
		{Type: NodeTable, DBName: "appdb", Schema: "sales", Name: "Gamma"},
	}
}

// newOpsPane builds the Details pane showing objs as a folder's rows, wired to
// sc through a real App so the menu, the confirmation and the drops all run.
func newOpsPane(a *App, sc *db.ServerConn, objs []nodeData) *DetailBrowser {
	pane := a.newDetailBrowser()
	pane.SetBounds(0, 0, 80, 20)
	folder := &explorerNode{label: "Tables", data: nodeData{Type: NodeTables, DBName: "appdb", conn: sc}}
	rows := make([][]string, len(objs))
	for i, n := range objs {
		rows[i] = []string{objectDataName(n)}
	}
	pane.currentNode = folder
	pane.grid.SetData([]string{"Name"}, rows)
	pane.setRowObjects(rows, objs)
	return pane
}

// selectPaneRows puts the cell cursor on first and extends the block selection
// down to last with Shift+Down, the way the keyboard does — SetSelectedCell
// alone leaves blockSelecting false, so a test that assigned the bounds would
// pass against a pane that only ever sees one row.
func selectPaneRows(pane *DetailBrowser, first, last int) {
	// Home first, and plain arrows down to the anchor: any unshifted key
	// collapses a block selection, and SetSelectedCell does not — it moves the
	// cursor and leaves the previous selection's anchor where it was, so a
	// second call in one test would silently select from the old anchor.
	pane.grid.HandleKey(tcell.NewEventKey(tcell.KeyHome, "", tcell.ModNone))
	for range first {
		pane.grid.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	}
	for range last - first {
		pane.grid.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModShift))
	}
}

// paneDeleteItem is the pane's Delete entry, as the cell menu would build it.
func paneDeleteItem(t *testing.T, a *App, pane *DetailBrowser) (label string, enabled bool, note string, run func()) {
	t.Helper()
	items := a.detailMenuItems(pane)
	if len(items) != 1 {
		t.Fatalf("the pane contributed %d menu items, want the one Delete", len(items))
	}
	it := items[0]
	on := it.Enabled == nil || it.Enabled()
	return it.Label, on, it.Note, it.Action
}

// TestTheDetailPaneDeletesEverySelectedRowAndNothingElse is the whole feature:
// two of three rows selected, both dropped, the third untouched. The selection
// deliberately starts at row 1 — a pane that ignored it and acted on the first
// row would pass a test that selected row 0.
func TestTheDetailPaneDeletesEverySelectedRowAndNothingElse(t *testing.T) {
	a := newTestApp()
	sc, inst := opTestConn(t)
	pane := newOpsPane(a, sc, opsPaneObjects())
	selectPaneRows(pane, 1, 2)

	label, enabled, _, run := paneDeleteItem(t, a, pane)
	if label != "Delete 2 Tables..." {
		t.Errorf("menu label = %q, want it to name the two rows selected", label)
	}
	if !enabled {
		t.Fatal("Delete is withheld on an unprobed connection — unknown must fail open")
	}
	run()
	answerDelete(t, a, false)
	waitAndDrain(t, a)

	joined := strings.Join(inst.StatementsIn("appdb"), "\n---\n")
	for _, want := range []string{"DROP TABLE [sales].[Beta]", "DROP TABLE [sales].[Gamma]"} {
		if !strings.Contains(joined, want) {
			t.Errorf("%s did not reach the server:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "[dbo].[Alpha]") {
		t.Errorf("the unselected row was dropped too:\n%s", joined)
	}
}

// A single row goes through the same path as the tree's Delete, checkbox
// included: the option the tables' op carries must still be offered and must
// still drive the drop.
func TestTheDetailPaneKeepsTheDropOptionOnASingleRow(t *testing.T) {
	a := newTestApp()
	sc, inst := opTestConn(t)
	pane := newOpsPane(a, sc, opsPaneObjects())
	selectPaneRows(pane, 2, 2)

	label, _, _, run := paneDeleteItem(t, a, pane)
	if label != "Delete..." {
		t.Errorf("menu label = %q, want the plain verb for one row", label)
	}
	run()
	answerDelete(t, a, true) // tick "Also drop the foreign keys that reference it"
	waitAndDrain(t, a)

	joined := strings.Join(inst.StatementsIn("appdb"), "\n---\n")
	if !strings.Contains(joined, "DROP TABLE [sales].[Gamma]") {
		t.Errorf("the table was not dropped:\n%s", joined)
	}
	if !strings.Contains(joined, "sys.foreign_keys") {
		t.Errorf("the ticked cascade did not reach the server:\n%s", joined)
	}
}

// The checkbox is one tick for the whole batch, so it is offered only when
// every selected object answers to it — and when it is offered, it drives every
// drop, not just the first.
func TestTheDetailPaneCascadeAppliesToEverySelectedTable(t *testing.T) {
	a := newTestApp()
	sc, inst := opTestConn(t)
	pane := newOpsPane(a, sc, opsPaneObjects())
	selectPaneRows(pane, 1, 2)

	_, _, _, run := paneDeleteItem(t, a, pane)
	run()
	answerDelete(t, a, true)
	waitAndDrain(t, a)

	joined := strings.Join(inst.StatementsIn("appdb"), "\n---\n")
	if n := strings.Count(joined, "sys.foreign_keys"); n != 2 {
		t.Errorf("the cascade ran %d times for two selected tables:\n%s", n, joined)
	}
}

// A typed confirmation asks for one object's name, so it cannot stand for a
// selection. The refusal has to be a stated one — a Delete that silently
// dropped two databases after a Yes on a plain prompt is exactly what the
// typed confirmation exists to prevent.
func TestTheDetailPaneRefusesAMultiRowDeleteOfATypedObject(t *testing.T) {
	a := newTestApp()
	sc, inst := opTestConn(t)
	pane := newOpsPane(a, sc, []nodeData{
		{Type: NodeDatabase, DBName: "one", Name: "one"},
		{Type: NodeDatabase, DBName: "two", Name: "two"},
	})
	selectPaneRows(pane, 0, 1)

	_, enabled, note, _ := paneDeleteItem(t, a, pane)
	if enabled {
		t.Fatal("two databases were offered a batch Delete")
	}
	if !strings.Contains(note, "on its own") || !strings.Contains(note, `"one"`) {
		t.Errorf("note = %q, want it to name the row to keep", note)
	}
	if len(inst.Statements()) != 0 {
		t.Fatalf("something was dropped: %v", inst.Statements())
	}
}

// Principals and databases are deleted one at a time; schema-scoped objects are
// deleted in a set. A login's drop orphans users elsewhere, a database's closes
// every connection to it — consequences the batch confirmation's one shared
// warning cannot carry per object, and the reason multi-select stops at the
// schema boundary rather than covering everything with a drop.
func TestOnlySchemaScopedObjectsAreDeletedAsASelection(t *testing.T) {
	solo := []NodeType{NodeDatabase, NodeLogin, NodeServerRole, NodeUser, NodeDatabaseRole,
		NodeColumnEncryptionKey}
	batch := []NodeType{NodeTable, NodeView, NodeStoredProcedure, NodeFunction,
		NodeSequence, NodeSynonym, NodeIndex, NodeTrigger}

	for _, tp := range solo {
		if op := objectOpFor(tp); !deletedAlone(op, nodeData{Type: tp, Name: "x"}) {
			t.Errorf("%s takes part in a multi-object delete, want it deleted on its own", op.noun)
		}
	}
	for _, tp := range batch {
		if op := objectOpFor(tp); deletedAlone(op, nodeData{Type: tp, Name: "x"}) {
			t.Errorf("%s is refused in a selection, want it deletable as a set", op.noun)
		}
	}
}

// The menu half of that rule, driven through the pane: two logins selected in
// the Logins folder offer a withheld Delete naming one of them.
func TestTheDetailPaneWithholdsABatchDeleteOfPrincipals(t *testing.T) {
	a := newTestApp()
	sc, inst := opTestConn(t)
	pane := newOpsPane(a, sc, []nodeData{
		{Type: NodeLogin, Name: "app_reader"},
		{Type: NodeLogin, Name: "app_writer"},
	})
	selectPaneRows(pane, 0, 1)

	label, enabled, note, _ := paneDeleteItem(t, a, pane)
	if label != "Delete 2 Logins..." {
		t.Errorf("menu label = %q, want it to name the two rows selected", label)
	}
	if enabled {
		t.Fatal("two logins were offered a batch Delete")
	}
	if !strings.Contains(note, "app_reader") {
		t.Errorf("note = %q, want it to name the row to keep", note)
	}
	if len(inst.Statements()) != 0 {
		t.Fatalf("something was dropped: %v", inst.Statements())
	}
}

// The rule is about a selection, not about the type: one login selected in the
// pane still deletes, the same way the tree's Delete does.
func TestTheDetailPaneStillDeletesOnePrincipal(t *testing.T) {
	a := newTestApp()
	// The delete refreshes the pane's folder in the background; it must be
	// answered and awaited, or its read lands on a finished test.
	sc, inst := newGConn(t, dbByNameResp("appdb", 5),
		tablesPresenceResp(false, false, false, false), tablesListResp(),
		fakeResponse{match: "SUM(p.rows)", cols: 2},
		fakeResponse{match: "AS reserved_kb", cols: 7})
	pane := newOpsPane(a, sc, []nodeData{
		{Type: NodeLogin, Name: "app_reader"},
		{Type: NodeLogin, Name: "app_writer"},
	})
	defer pane.Close()
	a.detailBrowser = pane
	roles := &explorerNode{data: nodeData{Type: NodeServerRoles, conn: sc}}
	other := &explorerNode{data: nodeData{Type: NodeServerRoles, conn: &db.ServerConn{}}}
	pane.cache[roles], pane.cache[other] = &detailResult{}, &detailResult{}
	selectPaneRows(pane, 1, 1)

	label, enabled, _, run := paneDeleteItem(t, a, pane)
	if label != "Delete..." || !enabled {
		t.Fatalf("one login offered label %q enabled=%v, want the plain Delete", label, enabled)
	}
	run()
	answerDelete(t, a, false) // a login carries no checkbox, only its warning
	waitAndDrain(t, a)
	drainUntil(t, a, pane.run.Idle, "post-delete Details refresh")

	joined := strings.Join(inst.Statements(), "\n---\n")
	if !strings.Contains(joined, "app_writer") {
		t.Errorf("the selected login was not dropped:\n%s", joined)
	}
	if strings.Contains(joined, "app_reader") {
		t.Errorf("the unselected login was dropped too:\n%s", joined)
	}
	if _, cached := pane.cache[roles]; cached {
		t.Error("server role Members still cached after deleting a login")
	}
	if _, cached := pane.cache[other]; !cached {
		t.Error("deleting a login invalidated another connection")
	}
}

// The menu is the half a user sees; confirmDeleteObjects is the half that
// issues the DROP, and it refuses the batch on its own — a caller reaching it
// with two logins must not get a plain Yes/No prompt over them.
func TestTheDeletePathItselfRefusesABatchOfPrincipals(t *testing.T) {
	a := newTestApp()
	sc, inst := opTestConn(t)
	objs := []nodeData{{Type: NodeLogin, Name: "app_reader"}, {Type: NodeLogin, Name: "app_writer"}}

	a.confirmDeleteObjects(sc, objs, func() {})

	if a.confirmDialog().Visible() {
		t.Fatal("two logins were offered a plain Yes/No confirmation")
	}
	if len(inst.Statements()) != 0 {
		t.Fatalf("something was dropped: %v", inst.Statements())
	}
	if !strings.Contains(a.statusText, "on its own") {
		t.Errorf("status = %q, want it to say the login has to be deleted on its own", a.statusText)
	}
}

// A system object in the selection withholds the whole item, and the note names
// which row is the problem: "needs ALTER" over a forty-row selection says
// nothing about what to deselect.
func TestTheDetailPaneWithholdsDeleteForASystemObjectInTheSelection(t *testing.T) {
	a := newTestApp()
	sc, _ := opTestConn(t)
	objs := opsPaneObjects()
	objs[2].IsSystem = true
	pane := newOpsPane(a, sc, objs)
	selectPaneRows(pane, 1, 2)

	_, enabled, note, _ := paneDeleteItem(t, a, pane)
	if enabled {
		t.Error("Delete is offered over a selection containing a system object")
	}
	if !strings.Contains(note, "sales.Gamma") {
		t.Errorf("note = %q, want it to name the system object", note)
	}

	// The same selection without that row is offered again — the gate is the
	// selection's, not the folder's.
	selectPaneRows(pane, 0, 1)
	if _, enabled, _, _ := paneDeleteItem(t, a, pane); !enabled {
		t.Error("Delete stayed withheld over a selection with no system object in it")
	}
}

// The rights are asked per object, because a schema-scoped right answers about
// one securable: a selection spanning two schemas can be permitted in one and
// refused in the other.
func TestTheDetailPaneWithholdsDeleteWhenOneRowLacksTheRight(t *testing.T) {
	a := newTestApp()
	// ALTER on sales and nothing else: the fixture's rows straddle the grant.
	sc := schemaProbedConn(t, "appdb", []string{"sales"}, []string{"dbo"})
	pane := newOpsPane(a, sc, opsPaneObjects())

	selectPaneRows(pane, 0, 1) // dbo.Alpha (refused) and sales.Beta (allowed)
	_, enabled, note, _ := paneDeleteItem(t, a, pane)
	if enabled {
		t.Error("Delete is offered over a selection holding an object the server refused")
	}
	if !strings.Contains(note, "dbo.Alpha") || !strings.Contains(note, "ALTER") {
		t.Errorf("note = %q, want the refused object and the right it needs", note)
	}

	// The two rows inside the grant are still offered — a single answer for
	// the whole folder would have withheld these too.
	selectPaneRows(pane, 1, 2)
	if _, enabled, _, _ := paneDeleteItem(t, a, pane); !enabled {
		t.Error("Delete was withheld from two objects in a schema the login holds ALTER on")
	}
}

// A view whose rows are not objects offers nothing — a Property/Value grid, a
// Query Store report, an error-log listing. Without this the pane would carry a
// Delete keyed off whatever row index the cursor happened to be on.
func TestTheDetailPaneOffersNothingWhereRowsAreNotObjects(t *testing.T) {
	a := newTestApp()
	sc, _ := opTestConn(t)
	pane := newOpsPane(a, sc, opsPaneObjects())

	pane.grid.SetData([]string{"Property", "Value"}, [][]string{{"Name", "appdb"}})
	pane.setRowObjects([][]string{{"Name", "appdb"}}, nil)
	if items := a.detailMenuItems(pane); items != nil {
		t.Errorf("a Property/Value view offered %v", items)
	}
}

// A mapping that does not line up with the rows is refused outright: the pane
// deletes by row index, so one row short would drop the object the *next* row
// describes. Losing Delete is the safe failure.
func TestRowObjectsThatDoNotLineUpAreDropped(t *testing.T) {
	a := newTestApp()
	sc, _ := opTestConn(t)
	pane := newOpsPane(a, sc, opsPaneObjects())
	if len(pane.rowObjs) != 3 {
		t.Fatalf("the fixture itself did not line up: %d objects for 3 rows", len(pane.rowObjs))
	}

	rows := [][]string{{"a"}, {"b"}, {"c"}}
	pane.grid.SetData([]string{"Name"}, rows)
	pane.setRowObjects(rows, opsPaneObjects()[:2])
	if pane.rowObjs != nil {
		t.Error("a mapping one object short was kept")
	}
	if items := a.detailMenuItems(pane); items != nil {
		t.Error("Delete was offered over a mapping that does not line up with the rows")
	}
}

func TestSortedMixedKeyDeleteStalesEveryBackingCatalog(t *testing.T) {
	a := newTestApp()
	responses := tablePaneResponses()
	for i := range responses {
		if responses[i].match == detailsKeysRead {
			responses[i].rows = nil
		}
	}
	// The table stays after its keys are dropped, so the empty refresh is not ErrNotFound.
	responses = append(responses, fakeResponse{match: "OBJECT_ID(@p1) IS NULL THEN 0", db: idxDatabase, cols: 1, rows: [][]driver.Value{{true}}})
	sc, inst := newGConn(t, responses...)
	objs := []nodeData{
		{Type: NodeKey, DBName: "appdb", Schema: "sales", TableName: "Orders", Name: "PK_Orders"},
		{Type: NodeForeignKey, DBName: "appdb", Schema: "sales", TableName: "Orders", Name: "FK_Self"},
	}
	pane := newOpsPane(a, sc, objs)
	defer pane.Close()
	a.detailBrowser = pane
	pane.currentNode.data.Type, pane.currentNode.data.Schema, pane.currentNode.data.Name = NodeKeys, "sales", "Orders"
	pane.applyResult(&detailResult{cols: []string{"Name"}, rows: [][]string{{"PK_Orders"}, {"FK_Self"}}, objs: objs})
	clickHeader(pane, 0)
	selectPaneRows(pane, 0, 1)
	if selected := pane.selectedRowObjects(); len(selected) != 2 || selected[0].Type != NodeForeignKey {
		t.Fatalf("the sorted selection did not put the foreign key first: %+v", selected)
	}
	var related []*explorerNode
	for _, typ := range []NodeType{NodeIndexes, NodeStatistics, NodeColumns} {
		n := &explorerNode{data: nodeData{Type: typ, DBName: "appdb", Schema: "sales", Name: "Orders", conn: sc}}
		pane.cache[n] = &detailResult{}
		related = append(related, n)
	}
	_, enabled, note, run := paneDeleteItem(t, a, pane)
	if !enabled {
		t.Fatalf("the mixed key delete was refused: %s", note)
	}
	run()
	answerDelete(t, a, false)
	drainUntil(t, a, func() bool { return !a.progressDialog().Visible() }, "the mixed key delete")
	drainUntil(t, a, func() bool {
		return pane.run.Idle() && len(pane.base.rows) == 0
	}, "the refreshed Keys source")
	stmts := inst.StatementsIn("appdb")
	if len(stmts) != 2 || !strings.Contains(stmts[0], "DROP CONSTRAINT [FK_Self]") || !strings.Contains(stmts[1], "DROP CONSTRAINT [PK_Orders]") {
		t.Fatalf("the sorted delete did not execute both constraints in order: %q", stmts)
	}
	for _, n := range related {
		if _, cached := pane.cache[n]; cached {
			t.Errorf("backing folder %v stayed cached because the first row was a foreign key", n.data.Type)
		}
	}
}

// A delete has to make the folder read itself again, or the pane goes on
// listing objects that are gone.
func TestTheDetailPaneDeleteRefreshesTheFolder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestApp()
		gate := make(chan struct{})
		release := sync.OnceFunc(func() { close(gate) })
		defer release()
		list := tablesListResp(tableRow(2, "sales", "Beta"), tableRow(3, "sales", "Gamma"))
		list.block = gate
		sc, inst := newGConn(t, dbByNameResp("appdb", 5),
			tablesPresenceResp(false, false, false, false), list,
			fakeResponse{match: "SUM(p.rows)", cols: 2},
			fakeResponse{match: "AS reserved_kb", cols: 7})
		root := a.explorer.AddRoot("testsrv", sc) // selects the root: before the pane
		pane := newOpsPane(a, sc, opsPaneObjects())
		defer pane.Close()
		a.detailBrowser = pane
		folder := pane.currentNode
		// In the tree, as the pane's node always is: the refresh finds the folder
		// by what it is, under sc's root.
		a.explorer.SetChildren(root, []*explorerNode{folder})
		folder.Loaded = true
		pane.cache[folder] = &detailResult{cols: []string{"Name"}, rows: [][]string{{"stale"}}}
		selectPaneRows(pane, 0, 0)

		_, _, _, run := paneDeleteItem(t, a, pane)
		run()
		answerDelete(t, a, false)
		waitAndDrain(t, a)
		synctest.Wait()
		if len(inst.Reads(list.match)) != 1 || pane.run.Idle() {
			t.Fatal("delete did not start the gated Details refresh")
		}

		if folder.Loaded {
			t.Error("the folder still claims to be loaded after a delete from the pane")
		}
		if _, ok := pane.cache[folder]; ok {
			t.Error("the folder's cached detail rows survived a delete from the pane")
		}
		release()
		drainUntil(t, a, pane.run.Idle, "post-delete Details refresh")
		result := pane.cache[folder]
		if result != nil && result.err != nil {
			t.Fatalf("post-delete Details refresh: %v", result.err)
		}
		if result == nil {
			t.Fatal("post-delete Details refresh did not cache its completed result")
		}
		var tables []string
		for i, obj := range result.objs {
			if obj.Type == NodeTable {
				tables = append(tables, result.rows[i][0])
			}
		}
		if len(tables) != 2 || tables[0] != "sales.Beta" || tables[1] != "sales.Gamma" {
			t.Fatalf("refreshed folder did not replace the deleted row: %v", tables)
		}
	})
}

// The label says what will go. A mixed selection cannot name one noun and must
// not pick the first row's.
func TestTheDeleteLabelNamesWhatIsSelected(t *testing.T) {
	tbl := nodeData{Type: NodeTable, Schema: "dbo", Name: "T"}
	idx := nodeData{Type: NodeIndex, Schema: "dbo", Name: "IX", TableName: "T"}
	for _, c := range []struct {
		name string
		objs []nodeData
		want string
	}{
		{"one", []nodeData{tbl}, "Delete..."},
		{"two of a kind", []nodeData{tbl, tbl}, "Delete 2 Tables..."},
		{"mixed", []nodeData{tbl, idx}, "Delete 2 Objects..."},
	} {
		if got := deleteItemLabel(c.objs); got != c.want {
			t.Errorf("%s: label = %q, want %q", c.name, got, c.want)
		}
	}
}

// TestEveryObjectOpNounPluralises keeps pluralNoun's two rules honest as the
// op table grows: a new noun ending in -y or -x reaches the menu as
// "Security Policys" or "Indexs" otherwise.
func TestEveryObjectOpNounPluralises(t *testing.T) {
	// Written out rather than derived: a rule checked against itself proves
	// nothing, and "Indexs" is exactly what a derived expectation would allow.
	want := map[string]string{
		"Alert":                        "Alerts",
		"Column":                       "Columns",
		"Column Encryption Key":        "Column Encryption Keys",
		"Column Master Key":            "Column Master Keys",
		"Constraint":                   "Constraints",
		"Credential":                   "Credentials",
		"Backup Device":                "Backup Devices",
		"Database":                     "Databases",
		"Database Snapshot":            "Database Snapshots",
		"Database Role":                "Database Roles",
		"Foreign Key":                  "Foreign Keys",
		"Function":                     "Functions",
		"Index":                        "Indexes",
		"Job":                          "Jobs",
		"Key":                          "Keys",
		"Login":                        "Logins",
		"Operator":                     "Operators",
		"Partition Function":           "Partition Functions",
		"Partition Scheme":             "Partition Schemes",
		"Schedule":                     "Schedules",
		"Schema":                       "Schemas",
		"Security Policy":              "Security Policies",
		"Sequence":                     "Sequences",
		"Server Role":                  "Server Roles",
		"Endpoint":                     "Endpoints",
		"Event Session":                "Event Sessions",
		"Server Trigger":               "Server Triggers",
		"Audit":                        "Audits",
		"Server Audit Specification":   "Server Audit Specifications",
		"Database Audit Specification": "Database Audit Specifications",
		"Database Trigger":             "Database Triggers",
		"Database Scoped Credential":   "Database Scoped Credentials",
		"Statistic":                    "Statistics",
		"Stored Procedure":             "Stored Procedures",
		"Synonym":                      "Synonyms",
		"Table":                        "Tables",
		"Trigger":                      "Triggers",
		"User":                         "Users",
		"View":                         "Views",
		"User-Defined Data Type":       "User-Defined Data Types",
		"User-Defined Table Type":      "User-Defined Table Types",
		"User-Defined Type":            "User-Defined Types",
		"XML Schema Collection":        "XML Schema Collections",
		"Rule":                         "Rules",
		"Default":                      "Defaults",
		"Assembly":                     "Assemblies",
		"Plan Guide":                   "Plan Guides",
		"External Data Source":         "External Data Sources",
		"External File Format":         "External File Formats",
		"External Library":             "External Libraries",
		"Message Type":                 "Message Types",
		"Contract":                     "Contracts",
		"Certificate":                  "Certificates",
		"Asymmetric Key":               "Asymmetric Keys",
		"Symmetric Key":                "Symmetric Keys",
		"Queue":                        "Queues",
		"Service":                      "Services",
		"Route":                        "Routes",
		"Remote Service Binding":       "Remote Service Bindings",
		"Broker Priority":              "Broker Priorities",
		"Resource Pool":                "Resource Pools",
		"Workload Group":               "Workload Groups",
		"External Resource Pool":       "External Resource Pools",
		"Full-Text Catalog":            "Full-Text Catalogs",
		"Full-Text Stoplist":           "Full-Text Stoplists",
		"Search Property List":         "Search Property Lists",
		"Application Role":             "Application Roles",
		"Policy":                       "Policies",
		"Condition":                    "Conditions",
		"Integration Services Catalog": "Integration Services Catalogs",
		"Folder":                       "Folders",
		"Project":                      "Projects",
		"Environment":                  "Environments",
	}
	for _, op := range objectOps {
		w, ok := want[op.noun]
		if !ok {
			t.Errorf("objectOps has a new noun %q with no plural pinned here", op.noun)
			continue
		}
		if got := pluralNoun(op.noun); got != w {
			t.Errorf("pluralNoun(%q) = %q, want %q", op.noun, got, w)
		}
	}
}

// The confirmation is one flowing sentence, because ConfirmDialog wraps and
// centres what it is given: a list laid out with newlines arrives as prose with
// the names run into it, which is how the first version read live. And a
// warning written about one object ("All of its data is deleted with it") has
// to be introduced before it can stand for a batch.
func TestTheMultiDeleteConfirmationReadsAsOneSentence(t *testing.T) {
	objs := []nodeData{
		{Type: NodeTable, Schema: "sales", Name: "Beta"},
		{Type: NodeTable, Schema: "sales", Name: "Gamma"},
	}
	list := deleteListText(objs)
	if list != "sales.Beta, sales.Gamma" {
		t.Errorf("object list = %q, want the names separated for a wrapped line", list)
	}
	if strings.Contains(list, "\n") {
		t.Error("the object list carries newlines the dialog cannot render")
	}

	// The cap counts the rest rather than listing four hundred names.
	many := make([]nodeData, maxDeleteListNames+3)
	for i := range many {
		many[i] = nodeData{Type: NodeTable, Schema: "dbo", Name: string(rune('A' + i))}
	}
	if got := deleteListText(many); !strings.HasSuffix(got, ", and 3 more") {
		t.Errorf("a long list ends %q, want the remainder counted", got)
	}

	if got := sharedDeleteWarning([]*objectOp{objectOpFor(NodeTable), objectOpFor(NodeTable)}); got == "" {
		t.Error("two tables lost the warning they share")
	}
	if got := sharedDeleteWarning([]*objectOp{objectOpFor(NodeTable), objectOpFor(NodeView)}); got != "" {
		t.Errorf("a mixed selection carried %q, a warning true of only some of it", got)
	}
}

// ctrlClickPaneRow Ctrl+clicks one of the pane's rows, as the mouse does: press
// and release on the row's first cell with Ctrl held.
func ctrlClickPaneRow(pane *DetailBrowser, row int) {
	// The grid sits one row below the pane's own rect (the title bar), and its
	// data rows two below its top (header plus separator).
	x, y := pane.frame.Bounds().X+1, pane.frame.Bounds().Y+1+2+row
	pane.grid.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModCtrl))
	pane.grid.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModCtrl))
}

// TestTheDetailPaneDeletesACtrlClickedSelection is the discontiguous case: the
// first and last of three rows, with the middle one left alone. A pane reading
// the grid's selection *bounds* instead of its rows would drop all three, and
// nothing else in the delete path can tell the difference.
func TestTheDetailPaneDeletesACtrlClickedSelection(t *testing.T) {
	a := newTestApp()
	sc, inst := opTestConn(t)
	objs := append(opsPaneObjects(),
		nodeData{Type: NodeTable, DBName: "appdb", Schema: "sales", Name: "Delta"})
	pane := newOpsPane(a, sc, objs)

	// Rows 1 and 3 of four: a row skipped between them, and a row before them
	// that was never selected at all. Starting at row 1 also keeps the row
	// folded in with the first Ctrl+click off row 0, where a selection that came
	// out wrong could still look right.
	selectPaneRows(pane, 1, 1)
	ctrlClickPaneRow(pane, 3)

	label, enabled, _, run := paneDeleteItem(t, a, pane)
	if label != "Delete 2 Tables..." {
		t.Errorf("menu label = %q, want it to name the two Ctrl+clicked rows", label)
	}
	if !enabled {
		t.Fatal("Delete is withheld on an unprobed connection — unknown must fail open")
	}
	run()
	answerDelete(t, a, false)
	waitAndDrain(t, a)

	joined := strings.Join(inst.StatementsIn("appdb"), "\n---\n")
	for _, want := range []string{"DROP TABLE [sales].[Beta]", "DROP TABLE [sales].[Delta]"} {
		if !strings.Contains(joined, want) {
			t.Errorf("%s did not reach the server:\n%s", want, joined)
		}
	}
	for _, unwanted := range []string{"[sales].[Gamma]", "[dbo].[Alpha]"} {
		if strings.Contains(joined, unwanted) {
			t.Errorf("%s was dropped, and it was never selected:\n%s", unwanted, joined)
		}
	}
}
