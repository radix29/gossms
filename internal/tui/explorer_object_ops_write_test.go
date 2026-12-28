package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/db"
)

// Delete and Move to Schema driven end to end against the scripted instance:
// the confirmation is answered the way a user answers it, and what reaches the
// server is read back. What these pin is the pairing between the answer and
// the statement — a cascade box that changes nothing, or a transfer that moves
// the object the menu was not opened on, are both invisible from the UI.

func opTestConn(t *testing.T) (*db.ServerConn, *gFake) {
	t.Helper()
	return newGConn(t,
		fakeResponse{match: "FROM sys.databases", arg: "appdb", cols: 11, rows: [][]driver.Value{
			{"appdb", int64(5), "ONLINE", "FULL", int64(160), "SQL_Latin1_General_CP1_CI_AS", "SQL_Latin1_General_CP1_CI_AS", false, time.Now(), int64(0), false},
		}},
	)
}

// opTestNode builds a node of type typ wired to sc, with a parent to refresh.
func opTestNode(sc *db.ServerConn, typ NodeType, schema, name, table string) *explorerNode {
	parent := &explorerNode{label: "folder"}
	n := opNode(typ, schema, name, table)
	n.data.DBName = "appdb"
	n.data.conn = sc
	n.Parent = parent
	parent.Children = []*explorerNode{n}
	return n
}

// answerConfirm answers the open confirmation, optionally ticking its
// checkbox first — Tab twice from Yes reaches the box on a two-button prompt.
func answerConfirm(t *testing.T, a *App, tickOption bool) {
	t.Helper()
	if !a.confirmDialog().Visible() {
		t.Fatal("no confirmation is open")
	}
	if tickOption {
		// Backtab, not Tab: the checkbox sits last in the cycle, so one step
		// back reaches it whatever the button count is — Tab's distance to it
		// changed when Delete grew its Script button. The Tab afterwards lands
		// back on the first button, which is Yes in every showing.
		a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModNone))
		a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModNone))
		a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	}
	a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
}

// answerDelete answers Yes to a delete question. Those open on No, so Yes is one
// Left away; on a question opening on Yes that Left lands elsewhere and the
// caller's assertion fails, which pins the default at every use.
func answerDelete(t *testing.T, a *App, tickOption bool) {
	t.Helper()
	a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
	answerConfirm(t, a, tickOption)
}

// Enter pressed straight through a delete question must delete nothing, for one
// object, for a selection and for an Agent object, which asks separately.
func TestEnterOnAnOpeningDeleteQuestionDeletesNothing(t *testing.T) {
	for _, c := range []struct {
		name string
		ask  func(a *App, sc *db.ServerConn)
	}{
		{"one", func(a *App, sc *db.ServerConn) {
			a.deleteObject(opTestNode(sc, NodeTable, "sales", "Orders", ""))
		}},
		{"several", func(a *App, sc *db.ServerConn) {
			a.confirmDeleteObjects(sc, []nodeData{
				opTestNode(sc, NodeTable, "sales", "Orders", "").data,
				opTestNode(sc, NodeTable, "sales", "Archive", "").data,
			}, func() {})
		}},
		{"agent job", func(a *App, sc *db.ServerConn) { a.deleteAgentJob(sc, agentJobTestNode(sc)) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := newTestApp()
			sc, inst := opTestConn(t)
			c.ask(a, sc)
			answerConfirm(t, a, false) // Enter on the opening focus
			if a.confirmDialog().Visible() || a.progressDialog().Visible() || len(inst.Statements()) != 0 {
				t.Errorf("Enter started the delete: %q", inst.Statements())
			}
		})
	}
}

func TestDeleteTableCascadeFollowsTheCheckbox(t *testing.T) {
	for _, c := range []struct {
		name       string
		tick       bool
		wantFKDrop bool
	}{
		{"left unticked", false, false},
		{"ticked", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := newTestApp()
			sc, inst := opTestConn(t)
			node := opTestNode(sc, NodeTable, "sales", "Orders", "")

			a.deleteObject(node)
			answerDelete(t, a, c.tick)
			waitAndDrain(t, a)

			stmts := inst.StatementsIn("appdb")
			joined := strings.Join(stmts, "\n---\n")
			if !strings.Contains(joined, "DROP TABLE [sales].[Orders]") {
				t.Errorf("the table was not dropped:\n%s", joined)
			}
			// The cascade half is a separate statement that drops the foreign
			// keys pointing *at* this table — the reason the option exists.
			gotFKDrop := strings.Contains(joined, "sys.foreign_keys")
			if gotFKDrop != c.wantFKDrop {
				t.Errorf("referencing foreign keys dropped = %v, want %v:\n%s", gotFKDrop, c.wantFKDrop, joined)
			}
		})
	}
}

// The checkbox must not carry over: it widens what the drop touches, so every
// showing starts unticked even right after one that was ticked.
func TestDeleteTableOptionStartsUntickedEachTime(t *testing.T) {
	a := newTestApp()
	sc, inst := opTestConn(t)

	first := opTestNode(sc, NodeTable, "sales", "Orders", "")
	a.deleteObject(first)
	answerDelete(t, a, true)
	waitAndDrain(t, a)

	second := opTestNode(sc, NodeTable, "sales", "Archive", "")
	a.deleteObject(second)
	answerDelete(t, a, false)
	waitAndDrain(t, a)

	var archive []string
	for _, s := range inst.StatementsIn("appdb") {
		if strings.Contains(s, "Archive") || strings.Contains(s, "sys.foreign_keys") {
			archive = append(archive, s)
		}
	}
	joined := strings.Join(archive, "\n---\n")
	if strings.Count(joined, "sys.foreign_keys") != 1 {
		t.Errorf("the second delete inherited the first showing's cascade:\n%s", joined)
	}
}

func TestDeleteColumnDropsFromItsOwnTable(t *testing.T) {
	a := newTestApp()
	sc, inst := opTestConn(t)
	// The column's Schema is the table's; its Name is the column's own.
	node := opTestNode(sc, NodeColumn, "sales", "flagged", "Orders")
	a.detailBrowser = NewDetailBrowser("Details")
	stats := &explorerNode{data: nodeData{Type: NodeStatistics, DBName: "appdb", Schema: "sales", Name: "Orders", conn: sc}}
	a.detailBrowser.cache[stats] = &detailResult{}

	a.deleteObject(node)
	answerDelete(t, a, false)
	waitAndDrain(t, a)

	stmts := inst.StatementsIn("appdb")
	if len(stmts) != 1 {
		t.Fatalf("statements = %q, want exactly the ALTER TABLE", stmts)
	}
	if got := stmts[0]; got != "ALTER TABLE [sales].[Orders] DROP COLUMN [flagged]" {
		t.Errorf("statement = %q; the owning table comes from TableName, not Name", got)
	}
	if _, cached := a.detailBrowser.cache[stats]; cached {
		t.Error("Statistics still lists the dropped column's auto-created statistics")
	}
}

func TestMoveToSchemaListsAlternativesBeforeTransfer(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows [][]driver.Value
		err  error
		want string
	}{
		{"select another schema", [][]driver.Value{{"SALES", int64(1), "dbo"}, {"archive", int64(2), "dbo"}}, nil, ""},
		{"only current schema", [][]driver.Value{{"SALES", int64(1), "dbo"}}, nil, "nowhere to move"},
		{"schema list denied", nil, errors.New("schema list denied"), "schema list denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			sc, inst := newGConn(t, dbByNameResp("appdb", 5),
				fakeResponse{match: "FROM   sys.schemas s", db: "appdb", cols: 3, rows: tc.rows, err: tc.err})
			node := opTestNode(sc, NodeView, "sales", "vOrders", "")
			a.moveObjectToSchema(node)
			waitAndDrain(t, a)
			if tc.want != "" {
				if !strings.Contains(a.statusText, tc.want) || a.contextMenu.OverlayActive() || a.confirmDialog().Visible() {
					t.Fatalf("schema-list failure opened a write action: status=%q", a.statusText)
				}
			} else {
				labels, _ := menuState(a)
				if len(labels) != 1 || labels[0] != "archive" || !a.contextMenu.OverlayActive() {
					t.Fatalf("schema choices = %v, want only archive, excluding SALES case-insensitively", labels)
				}
				chooseMenuItem(t, a, "archive")
				if !a.confirmDialog().Visible() || len(inst.StatementsIn("appdb")) != 0 {
					t.Fatal("choosing a schema bypassed the confirmation")
				}
				answerConfirm(t, a, false)
				waitAndDrain(t, a)
			}
			statements := inst.StatementsIn("appdb")
			if tc.want == "" {
				if len(statements) != 1 || statements[0] != "ALTER SCHEMA [archive] TRANSFER [sales].[vOrders]" {
					t.Fatalf("schema selection transferred the wrong object: %q", statements)
				}
			} else if len(statements) != 0 {
				t.Fatalf("unavailable schema choices issued a write: %q", statements)
			}
		})
	}
}

func waitSchemaPickerPending(t *testing.T, a *App) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for a.wake.Pending() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if a.wake.Pending() == 0 {
		t.Fatal("schema lookup did not post its result")
	}
}

func TestMoveToSchemaLookupAbandonedAfterNavigation(t *testing.T) {
	for _, stage := range []string{"lookup", "picker", "confirmation"} {
		for _, newerMenu := range []bool{false, true} {
			t.Run(stage+"/"+map[bool]string{false: "selection", true: "context menu"}[newerMenu], func(t *testing.T) {
				a := newTestApp()
				sc, inst := newGConn(t, dbByNameResp("appdb", 5),
					fakeResponse{match: "FROM   sys.schemas s", cols: 3, rows: [][]driver.Value{{"archive", int64(2), "dbo"}}})
				node := opTestNode(sc, NodeView, "sales", "vOrders", "")
				a.moveObjectToSchema(node)
				waitSchemaPickerPending(t, a)
				var chooseOld func()
				if stage != "lookup" {
					a.drainPending()
					chooseOld = a.contextMenu.Items()[0].Action
				}
				if stage == "confirmation" {
					chooseMenuItem(t, a, "archive")
				}
				other := opNode(NodeServer, "", "other server", "")
				if newerMenu {
					a.showContextMenu(other, 17, 8)
				} else {
					a.detailBrowser = NewDetailBrowser("Details")
					a.explorer.handleSelect(other)
				}
				before, _ := menuState(a)
				status := a.statusText
				a.drainPending()
				if stage == "picker" {
					chooseOld()
				}
				if stage == "confirmation" {
					answerConfirm(t, a, false)
					if a.progressDialog().Running() {
						waitAndDrain(t, a)
					}
				}
				after, _ := menuState(a)
				if strings.Join(after, "\n") != strings.Join(before, "\n") || a.statusText != status {
					t.Fatalf("abandoned lookup replaced newer navigation: menu=%v, status=%q", after, a.statusText)
				}
				if a.confirmDialog().Visible() || len(inst.StatementsIn("appdb")) != 0 {
					t.Fatal("abandoned lookup reached a write")
				}
			})
		}
	}
}

func TestMoveToSchemaNewerPickerWins(t *testing.T) {
	a := newTestApp()
	first, inst := newGConn(t, dbByNameResp("appdb", 5))
	started := make(chan context.Context, 1)
	release := make(chan struct{}, 1)
	defer close(release)
	inst.On("FROM   sys.schemas s", func(q gosmotest.Query) gosmotest.Result {
		started <- q.Ctx
		// Deliberately finish late even if the request was cancelled.
		<-release
		return gResponder(fakeResponse{cols: 3, rows: [][]driver.Value{{"old_archive", int64(2), "dbo"}}})(q)
	})
	a.moveObjectToSchema(opTestNode(first, NodeView, "sales", "oldView", ""))
	var ctx context.Context
	select {
	case ctx = <-started:
	case <-time.After(time.Second):
		t.Fatal("first lookup did not start")
	}
	second, _ := newGConn(t, dbByNameResp("appdb", 5),
		fakeResponse{match: "FROM   sys.schemas s", cols: 3, rows: [][]driver.Value{{"new_archive", int64(2), "dbo"}}})
	a.moveObjectToSchema(opTestNode(second, NodeView, "sales", "newView", ""))
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Error("newer picker did not cancel the old lookup")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		a.drainPending()
		labels, _ := menuState(a)
		if len(labels) == 1 && labels[0] == "new_archive" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	// Release the older request only after the new menu is installed.
	release <- struct{}{}
	waitSchemaPickerPending(t, a)
	a.drainPending()
	labels, _ := menuState(a)
	if len(labels) != 1 || labels[0] != "new_archive" {
		t.Fatalf("older lookup replaced newer schema picker: %v", labels)
	}
}

func TestMoveToSchemaDoesNotReplaceNewerAppInteraction(t *testing.T) {
	for _, interaction := range []string{"editor menu", "help", "dismissed help", "initiating release"} {
		t.Run(interaction, func(t *testing.T) {
			a := newLatchTestApp()
			a.wake.SetScreen(nil)
			sc, inst := newGConn(t, dbByNameResp("appdb", 5))
			started := make(chan context.Context, 1)
			release := make(chan struct{})
			released := false
			defer func() {
				if !released {
					close(release)
				}
			}()
			inst.On("FROM   sys.schemas s", func(q gosmotest.Query) gosmotest.Result {
				started <- q.Ctx
				<-release
				return gResponder(fakeResponse{cols: 3, rows: [][]driver.Value{{"archive", int64(2), "dbo"}}})(q)
			})
			a.moveObjectToSchema(opTestNode(sc, NodeView, "sales", "vOrders", ""))
			ctx := <-started
			switch interaction {
			case "editor menu":
				p := focusedQueryPanel(t, a)
				p.editor.OnRightClick(30, 8)
			case "help", "dismissed help":
				a.handleKey(tcell.NewEventKey(tcell.KeyF1, "", 0))
				a.modals.Sync()
				if interaction == "dismissed help" {
					a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
					a.modals.Sync()
				}
				if ctx.Err() != context.Canceled {
					t.Error("new interaction did not cancel the pending read")
				}
			case "initiating release":
				a.handleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
			}
			before, _ := menuState(a)
			close(release)
			released = true
			waitAndDrain(t, a)
			after, _ := menuState(a)
			if interaction == "initiating release" {
				if len(after) != 1 || after[0] != "archive" || !a.contextMenu.OverlayActive() {
					t.Fatal("initiating mouse release canceled the uninterrupted picker")
				}
			} else if strings.Join(before, "\n") != strings.Join(after, "\n") {
				t.Fatalf("late picker replaced newer interaction: %v", after)
			}
			if a.confirmDialog().Visible() || len(inst.StatementsIn("appdb")) != 0 {
				t.Fatal("late picker reached a confirmation or transfer")
			}
		})
	}
}

func TestMoveToSchemaRejectsStaleSource(t *testing.T) {
	for _, stage := range []string{"lookup", "picker", "confirmation"} {
		for _, change := range []string{"retired", "identity", "connection", "disconnect"} {
			t.Run(stage+"/"+change, func(t *testing.T) {
				a := newTestApp()
				sc, inst := newGConn(t, dbByNameResp("appdb", 5),
					fakeResponse{match: "FROM   sys.schemas s", cols: 3, rows: [][]driver.Value{{"archive", int64(2), "dbo"}}})
				node := opTestNode(sc, NodeView, "sales", "vOrders", "")
				a.moveObjectToSchema(node)
				waitSchemaPickerPending(t, a)
				if stage != "lookup" {
					a.drainPending()
				}
				if stage == "confirmation" {
					chooseMenuItem(t, a, "archive")
				}
				switch change {
				case "retired":
					a.explorer.tree.Retire(node.Parent)
				case "identity":
					node.data.Name = "aDifferentView"
				case "connection":
					node.data.conn = &db.ServerConn{}
				case "disconnect":
					sc.Close()
				}
				switch stage {
				case "lookup":
					a.drainPending()
					if a.contextMenu.OverlayActive() {
						t.Error("stale lookup opened the schema picker")
					}
				case "picker":
					chooseMenuItem(t, a, "archive")
					if a.confirmDialog().Visible() {
						t.Error("stale picker opened confirmation")
					}
				case "confirmation":
					answerConfirm(t, a, false)
					if a.progressDialog().Running() {
						waitAndDrain(t, a)
					}
				}
				if statements := inst.StatementsIn("appdb"); len(statements) != 0 {
					t.Errorf("stale source executed transfer: %q", statements)
				}
			})
		}
	}
}

func TestMoveToSchemaTransfersTheObject(t *testing.T) {
	for _, tc := range []struct {
		typ  NodeType
		name string
	}{{NodeView, "vOrders"}, {NodeTable, "Orders"}} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			sc, inst := opTestConn(t)
			node := opTestNode(sc, tc.typ, "sales", tc.name, "")
			a.detailBrowser = NewDetailBrowser("Details")
			related := map[*explorerNode]bool{}
			for _, conn := range []*db.ServerConn{sc, {}} {
				for _, database := range []string{"appdb", "otherdb"} {
					for _, typ := range []NodeType{NodeKeys, NodeUserPermissions, NodeRolePermissions} {
						n := &explorerNode{data: nodeData{Type: typ, DBName: database, Schema: "dbo", Name: "Child", conn: conn}}
						if typ == NodeUserPermissions || typ == NodeRolePermissions {
							n.data.Schema, n.data.Name = "", "readers"
						}
						a.detailBrowser.cache[n] = &detailResult{}
						a.detailBrowser.childCache[n] = &detailResult{}
						related[n] = (typ == NodeUserPermissions || typ == NodeRolePermissions || tc.typ == NodeTable) && conn == sc && database == "appdb"
					}
				}
			}

			a.confirmMoveToSchema(sc, node, objectOpFor(tc.typ), "archive")
			answerConfirm(t, a, false)
			drainUntil(t, a, func() bool { return !a.progressDialog().Running() }, "schema transfer completion")

			stmts := inst.StatementsIn("appdb")
			if len(stmts) != 1 {
				t.Fatalf("statements = %q, want exactly the ALTER SCHEMA", stmts)
			}
			if got := stmts[0]; got != "ALTER SCHEMA [archive] TRANSFER [sales].["+tc.name+"]" {
				t.Errorf("statement = %q", got)
			}
			for n, stale := range related {
				if _, cached := a.detailBrowser.cache[n]; cached == stale {
					t.Errorf("related type=%v db=%s cached=%v, want %v", n.data.Type, n.data.DBName, cached, !stale)
				}
				if _, cached := a.detailBrowser.childCache[n]; cached == stale {
					t.Errorf("related type=%v db=%s childCached=%v, want %v", n.data.Type, n.data.DBName, cached, !stale)
				}
			}
		})
	}
}

// Answering No must leave the server untouched — the confirmation is the only
// thing between the menu item and an irreversible write.
func TestDeleteAndMoveDoNothingWhenRefused(t *testing.T) {
	a := newTestApp()
	sc, inst := opTestConn(t)

	a.deleteObject(opTestNode(sc, NodeTable, "sales", "Orders", ""))
	a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))

	node := opTestNode(sc, NodeView, "sales", "vOrders", "")
	a.confirmMoveToSchema(sc, node, objectOpFor(NodeView), "archive")
	a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))

	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Errorf("a refused delete/move executed %q", stmts)
	}
}

// The menu item is gated on the connection as well as on the type: with none,
// the action must report that rather than dereference it.
func TestMoveToSchemaWithoutAConnectionDoesNothing(t *testing.T) {
	a := newTestApp()
	node := opNode(NodeView, "sales", "vOrders", "")
	a.moveObjectToSchema(node)
	if a.confirmDialog().Visible() {
		t.Error("a disconnected Move to Schema opened its confirmation")
	}
}

// Belt and braces on the menu wiring: the item a user clicks has to be the one
// that runs, so the labels are matched against the actions they carry.
func TestObjectOpsMenuActionsAreWired(t *testing.T) {
	a := newTestApp()
	node := opNode(NodeTable, "dbo", "Orders", "")
	for _, it := range a.objectOpsMenuItems(node) {
		if it.Action == nil {
			t.Errorf("menu item %q has no action", it.Label)
		}
	}
}

// answerPrompt types a new name into the open rename prompt and accepts it,
// the way a user does — the prompt's own input, not the callback, so the
// trimming and the "unchanged name" check are exercised too.
func answerPrompt(t *testing.T, a *App, name string) {
	t.Helper()
	if !a.promptDialog().Visible() {
		t.Fatal("no prompt is open")
	}
	a.promptDialog().HandleKey(tcell.NewEventKey(tcell.KeyCtrlU, "", tcell.ModNone))
	for _, r := range name {
		a.promptDialog().HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	a.promptDialog().HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
}

// Renaming a column addresses sp_rename's three-part table.column form, built
// from the table the node hangs off rather than from the column's own Schema
// and Name — the same distinction the column Delete gets wrong if TableName is
// dropped. The rename is also gated on a warning, since nothing that names the
// column is updated by it.
func TestRenameColumnRenamesInItsOwnTable(t *testing.T) {
	a := newTestApp()
	sc, inst := opTestConn(t)
	node := opTestNode(sc, NodeColumn, "sales", "flagged", "Orders")
	a.detailBrowser = NewDetailBrowser("Details")
	related := map[*explorerNode]bool{}
	for _, typ := range []NodeType{NodeKeys, NodeIndexes, NodeChecks, NodeUserPermissions, NodeRolePermissions} {
		for _, conn := range []*db.ServerConn{sc, {}} {
			for _, database := range []string{"appdb", "otherdb"} {
				n := &explorerNode{data: nodeData{Type: typ, DBName: database, Schema: "sales", Name: "Orders", conn: conn}}
				if typ == NodeUserPermissions || typ == NodeRolePermissions {
					n.data.Schema, n.data.Name = "", "readers"
				}
				a.detailBrowser.cache[n] = &detailResult{}
				a.detailBrowser.childCache[n] = &detailResult{}
				related[n] = conn == sc && database == "appdb"
			}
		}
	}
	other := &explorerNode{data: nodeData{Type: NodeIndexes, DBName: "appdb", Schema: "sales", Name: "Other", conn: sc}}
	a.detailBrowser.cache[other], related[other] = &detailResult{}, false
	a.detailBrowser.childCache[other] = &detailResult{}

	a.renameObject(node)
	answerPrompt(t, a, "is_flagged")
	if !a.confirmDialog().Visible() {
		t.Fatal("the column rename went ahead without asking about dependent objects")
	}
	answerConfirm(t, a, false)
	drainUntil(t, a, func() bool { return !a.progressDialog().Running() }, "column rename completion")

	stmts := inst.StatementsIn("appdb")
	if len(stmts) != 1 {
		t.Fatalf("statements = %q, want exactly the sp_rename", stmts)
	}
	got := stmts[0]
	for _, want := range []string{"sp_rename", "COLUMN"} {
		if !strings.Contains(got, want) {
			t.Errorf("statement = %q, want it to contain %q", got, want)
		}
	}
	if args, ok := inst.ExecArgs("sp_rename"); !ok || len(args) != 2 || args[0] != "[sales].[Orders].[flagged]" || args[1] != "is_flagged" {
		t.Errorf("sp_rename args = %v (ran %v), want [[sales].[Orders].[flagged]] [is_flagged]", args, ok)
	}
	for n, stale := range related {
		if _, cached := a.detailBrowser.cache[n]; cached == stale {
			t.Errorf("related folder %v %s cached=%v, want %v", n.data.Type, n.data.Name, cached, !stale)
		}
		if _, cached := a.detailBrowser.childCache[n]; cached == stale {
			t.Errorf("related folder %v %s child cached=%v, want %v", n.data.Type, n.data.Name, cached, !stale)
		}
	}
}

func TestDeletingKeyStalesItsBackingIndexAndStatisticDetails(t *testing.T) {
	a := newTestApp()
	sc, inst := opTestConn(t)
	a.detailBrowser = NewDetailBrowser("Details")
	var related []*explorerNode
	for _, typ := range []NodeType{NodeIndexes, NodeStatistics, NodeColumns} {
		n := &explorerNode{data: nodeData{Type: typ, DBName: "appdb", Schema: "sales", Name: "Orders", conn: sc}}
		a.detailBrowser.cache[n] = &detailResult{}
		related = append(related, n)
	}
	a.deleteObject(opTestNode(sc, NodeKey, "sales", "PK_Orders", "Orders"))
	answerDelete(t, a, false)
	drainUntil(t, a, func() bool { return !a.progressDialog().Visible() }, "the key delete")
	if !strings.Contains(strings.Join(inst.StatementsIn("appdb"), "\n"), "ALTER TABLE [sales].[Orders] DROP CONSTRAINT [PK_Orders]") {
		t.Fatalf("the key delete did not run: %q", inst.StatementsIn("appdb"))
	}
	for _, n := range related {
		if _, cached := a.detailBrowser.cache[n]; cached {
			t.Errorf("folder %v kept its pre-delete key metadata", n.data.Type)
		}
	}
}

func TestRenamingLoginStalesRelatedDetailsWithoutReloadingTheirTree(t *testing.T) {
	a := newTestApp()
	sc, inst := opTestConn(t)
	node := opTestNode(sc, NodeLogin, "", "app_reader", "")
	node.data.DBName = ""
	node.Parent.data = nodeData{Type: NodeLogins, conn: sc}
	a.explorer.AddRoot("testsrv", sc)
	root := a.explorer.Selected()
	a.detailBrowser = NewDetailBrowser("Details")
	want := map[*explorerNode]bool{}
	folders := []*explorerNode{node.Parent}
	for _, data := range []nodeData{
		{Type: NodeServerRoles}, {Type: NodeDatabaseRoles, DBName: "appdb"},
		{Type: NodeDatabaseRoles, DBName: "otherdb"}, {Type: NodeUsers, DBName: "appdb"},
		{Type: NodeSchemas, DBName: "appdb"},
	} {
		for _, conn := range []*db.ServerConn{sc, {}} {
			data.conn = conn
			n := &explorerNode{data: data}
			a.explorer.SetChildren(n, []*explorerNode{{label: "unchanged child"}})
			folders = append(folders, n)
			a.detailBrowser.cache[n] = &detailResult{}
			want[n] = conn == sc && data.Type != NodeSchemas
		}
	}
	a.explorer.SetChildren(root, folders)

	a.renameObject(node)
	answerPrompt(t, a, "renamed_reader")
	drainUntil(t, a, func() bool { return !a.progressDialog().Visible() }, "the login rename to finish")
	if got := strings.Join(inst.Statements(), "\n"); !strings.Contains(got, "ALTER LOGIN [app_reader] WITH NAME = [renamed_reader]") {
		t.Fatalf("the login was not renamed: %s", got)
	}
	for n, stale := range want {
		if _, cached := a.detailBrowser.cache[n]; cached == stale {
			t.Errorf("type=%v database=%q conn=%p cached=%v, want %v", n.data.Type, n.data.DBName, n.data.conn, cached, !stale)
		}
		if n.Children[0].Retired() {
			t.Errorf("renaming a login reloaded related tree folder %v", n.data.Type)
		}
	}
}

// Declining the warning must leave the column alone: the prompt has already
// been answered by then, so a rename that runs anyway is invisible until the
// next Refresh.
func TestDecliningTheColumnRenameWarningWritesNothing(t *testing.T) {
	a := newTestApp()
	sc, inst := opTestConn(t)
	node := opTestNode(sc, NodeColumn, "sales", "flagged", "Orders")

	a.renameObject(node)
	answerPrompt(t, a, "is_flagged")
	if !a.confirmDialog().Visible() {
		t.Fatal("no confirmation is open")
	}
	// Tab moves off Yes to No, Enter answers it.
	a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	// No wait: declining posts no callback, so there is nothing to drain and
	// waiting for one is what would fail here.
	if stmts := inst.StatementsIn("appdb"); len(stmts) != 0 {
		t.Errorf("statements = %q, want none after declining", stmts)
	}
}

// Every database-scoped drop addresses its object by name in the statement
// text and reads nothing off the *gosmo.Database, so every one of them goes
// through dbOf and none should touch sys.databases. Two entries did not until
// 2026-09-18 (review plan P2), spending a round trip each and failing with
// "database not found" where the sibling would have emitted the DROP. The
// assertion is a *read* count: assertNoStatementsIn sees writes only, and the
// bug here was an extra read.
func TestDropsThroughDbOfReadNoCatalog(t *testing.T) {
	for _, tc := range []struct {
		nt NodeType
		n  nodeData
		// resp is what the drop legitimately reads on its way — never
		// sys.databases. Only the audit specification has one: it reads its
		// own state first, because dropping an enabled specification fails.
		resp []fakeResponse
		want string
	}{
		{nt: NodeDatabaseScopedCredential,
			n:    nodeData{Type: NodeDatabaseScopedCredential, DBName: "appdb", Name: "app_cred"},
			want: "DROP DATABASE SCOPED CREDENTIAL [app_cred]"},
		{nt: NodeCertificate,
			n:    nodeData{Type: NodeCertificate, DBName: "appdb", Name: "app_cert"},
			want: "DROP CERTIFICATE [app_cert]"},
		{nt: NodeDatabaseAuditSpecification,
			n: nodeData{Type: NodeDatabaseAuditSpecification, DBName: "appdb", Name: "app_audit_spec"},
			resp: []fakeResponse{{
				match: "is_state_enabled FROM sys.database_audit_specifications",
				cols:  1, rows: [][]driver.Value{{false}},
			}},
			want: "DROP DATABASE AUDIT SPECIFICATION [app_audit_spec]"},
		{nt: NodeDatabaseTrigger,
			n:    nodeData{Type: NodeDatabaseTrigger, DBName: "appdb", Name: "ddl_audit"},
			want: "DROP TRIGGER [ddl_audit] ON DATABASE"},
	} {
		t.Run(nodeTypeName(tc.nt), func(t *testing.T) {
			// No scripted sys.databases row: a drop that looks one up gets no
			// answer and fails, which is the second half of what this pins.
			sc, inst := newGConn(t, tc.resp...)
			if err := objectOps[tc.nt].drop(t.Context(), sc, tc.n); err != nil {
				t.Fatalf("drop: %v", err)
			}
			if reads := inst.Reads("sys.databases"); len(reads) != 0 {
				t.Errorf("drop read sys.databases, want no catalog read:\n%s", strings.Join(reads, "\n"))
			}
			assertOneStatementIn(t, inst, "appdb", tc.want)
			assertNoStatementsIn(t, inst, "master")
		})
	}
}

// Every schema-scoped entry of objectOps calls a method on its own gosmo
// handle. The generic adapters (dropIn, renameIn, transferIn) take the handle
// constructor as a value, so wiring a node type to a sibling family's
// constructor compiles and sends the wrong statement — DROP VIEW for a
// procedure, an sp_rename without USERDATATYPE for an alias type, a TRANSFER
// without TYPE:: for a table type. These pin each entry to its statement.
func TestSchemaScopedObjectOpsSendTheirOwnStatement(t *testing.T) {
	type opCase struct {
		nt   NodeType
		op   string // "drop", "rename" or "transfer"
		want string // a substring of the one statement sent
		// objtype is sp_rename's @objtype, for a rename.
		objtype string
	}
	var cases []opCase
	for nt, kw := range map[NodeType]string{
		NodeView: "VIEW", NodeStoredProcedure: "PROCEDURE", NodeFunction: "FUNCTION",
		NodeSequence: "SEQUENCE", NodeSynonym: "SYNONYM",
		NodeRule: "RULE", NodeDefault: "DEFAULT", NodeBrokerQueue: "QUEUE",
		NodeUserDefinedDataType: "TYPE", NodeUserDefinedTableType: "TYPE", NodeUserDefinedType: "TYPE",
		NodeXMLSchemaCollection: "XML SCHEMA COLLECTION",
	} {
		cases = append(cases, opCase{nt: nt, op: "drop", want: "DROP " + kw + " [sales].[obj]"})
	}
	for _, nt := range []NodeType{NodeTable, NodeView, NodeStoredProcedure, NodeFunction,
		NodeSequence, NodeSynonym, NodeRule, NodeDefault} {
		cases = append(cases, opCase{nt: nt, op: "rename", want: "sp_rename", objtype: "OBJECT"})
	}
	cases = append(cases, opCase{nt: NodeUserDefinedDataType, op: "rename", want: "sp_rename", objtype: "USERDATATYPE"})
	for _, nt := range []NodeType{NodeTable, NodeView, NodeStoredProcedure, NodeFunction,
		NodeSequence, NodeSynonym, NodeRule, NodeDefault, NodeBrokerQueue} {
		cases = append(cases, opCase{nt: nt, op: "transfer", want: "ALTER SCHEMA [archive] TRANSFER [sales].[obj]"})
	}
	for _, nt := range []NodeType{NodeUserDefinedDataType, NodeUserDefinedTableType, NodeUserDefinedType} {
		cases = append(cases, opCase{nt: nt, op: "transfer", want: "ALTER SCHEMA [archive] TRANSFER TYPE::[sales].[obj]"})
	}
	cases = append(cases, opCase{nt: NodeXMLSchemaCollection, op: "transfer",
		want: "ALTER SCHEMA [archive] TRANSFER XML SCHEMA COLLECTION::[sales].[obj]"})

	for _, tc := range cases {
		t.Run(nodeTypeName(tc.nt)+"/"+tc.op, func(t *testing.T) {
			sc, inst := newGConn(t)
			op := objectOps[tc.nt]
			n := nodeData{Type: tc.nt, DBName: "appdb", Schema: "sales", Name: "obj"}
			var err error
			switch tc.op {
			case "drop":
				err = op.drop(t.Context(), sc, n)
			case "rename":
				err = op.rename(t.Context(), sc, n, "obj2")
			case "transfer":
				err = op.transfer(t.Context(), sc, n, "archive")
			}
			if err != nil {
				t.Fatalf("%s: %v", tc.op, err)
			}
			stmts := inst.StatementsIn("appdb")
			if len(stmts) != 1 || !strings.Contains(stmts[0], tc.want) {
				t.Fatalf("statements = %q, want one containing %q", stmts, tc.want)
			}
			if tc.objtype == "" {
				return
			}
			args, _ := inst.ExecArgs("sp_rename")
			if len(args) != 2 || args[0] != "[sales].[obj]" || args[1] != "obj2" {
				t.Errorf("sp_rename args = %v, want [[sales].[obj] obj2]", args)
			}
			if !strings.Contains(stmts[0], "@objtype = N'"+tc.objtype+"'") {
				t.Errorf("statement = %q, want @objtype %s", stmts[0], tc.objtype)
			}
		})
	}
}

// A trigger's drop and rename name the table or view its node was listed
// under, so the server refuses one recreated on another object since. No
// catalog read looks the parent up again.
func TestTriggerDropAndRenameNameTheListedParent(t *testing.T) {
	n := nodeData{Type: NodeTrigger, DBName: "appdb", Schema: "Sales", Name: "trg_guard", TableName: "Orders"}
	op := objectOps[NodeTrigger]
	for _, tc := range []struct {
		name string
		run  func(sc *db.ServerConn, n nodeData) error
		want []string
	}{
		{"drop", func(sc *db.ServerConn, n nodeData) error { return op.drop(t.Context(), sc, n) },
			[]string{"DISABLE TRIGGER [Sales].[trg_guard] ON [Sales].[Orders];\nDROP TRIGGER [Sales].[trg_guard]"}},
		{"rename", func(sc *db.ServerConn, n nodeData) error { return op.rename(t.Context(), sc, n, "trg_new") },
			[]string{"EXEC sp_rename @objname = N'[Sales].[trg_guard]', @newname = N'trg_new', @objtype = N'OBJECT'",
				"object_id = OBJECT_ID(N'[Sales].[trg_new]') AND parent_id = OBJECT_ID(N'[Sales].[Orders]')"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, inst := newGConn(t)
			if err := tc.run(sc, n); err != nil {
				t.Fatal(err)
			}
			stmts := inst.StatementsIn("appdb")
			if len(stmts) != 1 {
				t.Fatalf("statements = %q, want one", stmts)
			}
			for _, want := range tc.want {
				if !strings.Contains(stmts[0], want) {
					t.Errorf("statement = %q, want it to contain %q", stmts[0], want)
				}
			}
			if len(inst.Reads("sys.triggers")) != 0 {
				t.Error("the parent was looked up")
			}
			unlisted := n
			unlisted.TableName = ""
			if err := tc.run(sc, unlisted); !errors.Is(err, gosmo.ErrInvalidRequest) {
				t.Errorf("with no parent: %v, want ErrInvalidRequest", err)
			}
		})
	}
}

// A foreign key or CHECK constraint is renamed in its table's schema. The
// node's TableName names the table; Schema/Name name the constraint.
func TestRenameConstraintAddressesTheConstraint(t *testing.T) {
	for _, nt := range []NodeType{NodeForeignKey, NodeCheck} {
		t.Run(nodeTypeName(nt), func(t *testing.T) {
			sc, inst := newGConn(t)
			n := nodeData{Type: nt, DBName: "appdb", Schema: "sales", Name: "FK_a", TableName: "Orders"}
			if err := objectOps[nt].rename(t.Context(), sc, n, "FK_b"); err != nil {
				t.Fatalf("rename: %v", err)
			}
			args, ok := inst.ExecArgs("sp_rename")
			if !ok || len(args) != 2 || args[0] != "[sales].[FK_a]" || args[1] != "FK_b" {
				t.Errorf("sp_rename args = %v, want [[sales].[FK_a] FK_b]", args)
			}
		})
	}
}
