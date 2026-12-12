package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/tuikittest"
)

func userDetailsNode() *explorerNode {
	return &explorerNode{label: principalUser, data: nodeData{
		Type: NodeUser, DBName: principalDatabase, Name: principalUser,
	}}
}

func TestUserDetailsUsesExistingSQLData(t *testing.T) {
	responses := []fakeResponse{
		dbByNameResp(principalDatabase, 5),
		userByNameResponse(principalUser, "dbo", principalUser),
		{match: "FROM   sys.database_permissions dp", cols: 6, rows: [][]driver.Value{
			{"SCHEMA", "SELECT", "GRANT", "sales", "", ""},
			{"OBJECT_OR_COLUMN", "UPDATE", "DENY", "sales", "Orders", "U"},
		}},
		{match: "dp.minor_id > 0", cols: 9, rows: [][]driver.Value{
			{principalUser, "SQL_USER", "dbo", "sales", "Orders", "U", "Secret", "SELECT", "REVOKE"},
		}},
	}
	// The narrower column query must precede the common permissions match.
	responses[2], responses[3] = responses[3], responses[2]
	responses = append(responses, databaseRoleResponses()...)
	for i := range responses {
		if responses[i].match == "FROM   sys.database_principals r" {
			responses[i].rows[1][3] = principalUser
		}
	}
	responses = append(responses, databaseSchemaResponses()...)
	sc, inst := newGConn(t, responses...)
	node := userDetailsNode()
	node.data.conn = sc
	for _, typ := range []NodeType{NodeUser, NodeUserMembership, NodeUserPermissions, NodeUserOwnership} {
		node.data.Type = typ
		got := userDetailsResult(t.Context(), sc, node)
		if got.err != nil || got.uncacheable || len(got.rows) == 0 || len(got.objs) != 0 {
			t.Fatalf("type %v: unusable or writable result: %+v", typ, got)
		}
		text := ""
		for _, row := range got.rows {
			text += strings.Join(row, "|") + "\n"
		}
		want := map[NodeType][]string{
			NodeUser:            {"User name|appuser", "Default schema|dbo", "Principal ID|5"},
			NodeUserMembership:  {"app_admin", "Direct", "public", "Implicit"},
			NodeUserPermissions: {"sales", "Orders", "DENY", "Secret|SELECT|REVOKE"},
			NodeUserOwnership:   {"Schema|staging|appuser", "Database role|audit_reader|appuser"},
		}[typ]
		for _, part := range want {
			if !strings.Contains(text, part) {
				t.Errorf("type %v missing %q in %s", typ, part, text)
			}
		}
		if typ == NodeUserMembership && strings.Contains(text, "report_reader") {
			t.Fatal("unrelated role shown as a membership")
		}
		if typ == NodeUserOwnership && strings.Contains(text, "sales") {
			t.Fatal("another principal's schema shown as user-owned")
		}
	}
	if len(inst.Statements()) != 0 {
		t.Fatal("browsing user details performed a write")
	}
}

func TestUserDetailsKeepsReadablePermissionsOnPartialFailure(t *testing.T) {
	sc, _ := newGConn(t, dbByNameResp(principalDatabase, 5),
		fakeResponse{match: "dp.minor_id > 0", err: errors.New("column metadata denied")},
		fakeResponse{match: "FROM   sys.database_permissions dp", cols: 6, rows: [][]driver.Value{
			{"SCHEMA", "SELECT", "GRANT", "sales", "", ""},
		}})
	node := userDetailsNode()
	node.data.Type = NodeUserPermissions
	result := userDetailsResult(t.Context(), sc, node)
	if result.err != nil || !result.uncacheable || len(result.rows) != 2 {
		t.Fatalf("partial data was lost or cached: %+v", result)
	}
	if !strings.Contains(strings.Join(result.rows[0], "|"), "GRANT") ||
		!strings.Contains(strings.Join(result.rows[1], "|"), "column metadata denied") {
		t.Fatalf("missing data or visible failure: %v", result.rows)
	}
}

func TestUserDetailsTabsNavigateAndRefresh(t *testing.T) {
	responses := []fakeResponse{dbByNameResp(principalDatabase, 5),
		userByNameResponse(principalUser, "dbo", principalUser)}
	responses = append(responses, databaseRoleResponses()...)
	sc, inst := newGConn(t, responses...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	browser.SetBounds(0, 0, 100, 25)
	node := userDetailsNode()
	node.data.conn = sc
	browser.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane != nil && browser.objectPane.child.run.Idle()
	}, "user General tab")
	p := browser.objectPane
	if !slices.Equal(p.config.tabs, userDetailTabs) || p.child.currentNode.data.Type != NodeUser {
		t.Fatal("user tabs did not replace the generic details view")
	}
	if len(browser.selectedRowObjects()) != 0 || len(p.child.selectedRowObjects()) != 0 {
		t.Fatal("read-only user views exposed a deletable object")
	}
	browser.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
	drainUntil(t, a, func() bool { return p.child.run.Idle() }, "user Roles tab")
	if p.child.currentNode.data.Type != NodeUserMembership || !strings.Contains(p.detailTabInfo(), "Direct") {
		t.Fatal("keyboard did not select the Roles tab and explanation")
	}
	before := len(inst.Reads("FROM   sys.database_principals r"))
	browser.RefreshCurrent(a)
	drainUntil(t, a, func() bool { return browser.run.Idle() && p.child.run.Idle() }, "user refresh")
	if len(inst.Reads("FROM   sys.database_principals r")) != before+1 ||
		p.child.currentNode.data.Type != NodeUserMembership {
		t.Fatal("refresh did not reload and preserve the selected tab")
	}
	browser.SetActive(true)
	browser.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	if !p.childFocused || !p.child.grid.Focused() {
		t.Fatal("Enter from tabs did not focus the table")
	}
	browser.HandleKey(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
	if p.childFocused {
		t.Fatal("Shift+Tab did not return to the tab strip")
	}
	bar := p.detailTabBar()
	segments := bar.Segments()
	first, second := segments[0][0], segments[1][0]
	y := bar.Bounds().Y
	browser.HandleMouse(tcell.NewEventMouse(first.X+1, y, tcell.Button1, 0))
	browser.HandleMouse(tcell.NewEventMouse(second.X+1, y, tcell.Button1, 0))
	if browser.grid.SelectedRow() != 0 {
		t.Fatal("a held tab press activated another tab")
	}
	browser.HandleMouse(tcell.NewEventMouse(second.X+1, y, tcell.ButtonNone, 0))
	browser.HandleMouse(tcell.NewEventMouse(second.X+1, y, tcell.Button1, 0))
	browser.HandleMouse(tcell.NewEventMouse(second.X+1, y, tcell.ButtonNone, 0))
	if browser.grid.SelectedRow() != 1 {
		t.Fatal("a fresh click did not select Roles")
	}
	browser.SetBounds(0, 0, 25, 16)
	bar = p.detailTabBar()
	if len(bar.Segments()) != 1 || !strings.Contains(bar.Labels[0], "2/4 Roles") {
		t.Fatal("narrow tab strip lost the active tab")
	}
	drainUntil(t, a, func() bool { return p.child.run.Idle() }, "mouse tab selection")
}

func TestUserDetailsOwnershipPartialFailure(t *testing.T) {
	sc, _ := newGConn(t, dbByNameResp(principalDatabase, 5),
		fakeResponse{match: "FROM   sys.database_principals r", err: errors.New("roles unavailable")},
		databaseSchemaResponses()[2])
	node := userDetailsNode()
	node.data.Type = NodeUserOwnership
	result := userDetailsResult(t.Context(), sc, node)
	if result.err != nil || !result.uncacheable || len(result.rows) != 2 ||
		result.rows[0][1] != "staging" || !strings.Contains(result.rows[1][1], "roles unavailable") {
		t.Fatalf("owned schemas or partial error lost: %+v", result)
	}
}

func TestUserDetailsInvalidatesRelatedSecurityChanges(t *testing.T) {
	for _, source := range []NodeType{NodeUser, NodeLogin, NodeDatabaseRole, NodeSchema} {
		match := principalDetailDependents(nodeData{Type: source, DBName: principalDatabase})
		for _, section := range []NodeType{NodeUser, NodeUserMembership, NodeUserPermissions, NodeUserOwnership} {
			if !match(nodeData{Type: section, DBName: principalDatabase}) {
				t.Errorf("%v failed to invalidate user section %v", source, section)
			}
			if source != NodeLogin && match(nodeData{Type: section, DBName: "another_db"}) {
				t.Errorf("%v invalidated another database", source)
			}
		}

	}
}

func newUserDetailsReviewBrowser(t *testing.T) (*App, *DetailBrowser) {
	t.Helper()
	sc, _ := newGConn(t, dbByNameResp(principalDatabase, 5),
		userByNameResponse(principalUser, "dbo", principalUser),
		fakeResponse{match: "dp.minor_id > 0", cols: 9},
		fakeResponse{match: "FROM   sys.database_permissions dp", cols: 6, rows: [][]driver.Value{
			{"OBJECT_OR_COLUMN", "SELECT", "GRANT", "sales", "Alpha", "U"},
			{"OBJECT_OR_COLUMN", "SELECT", "GRANT", "sales", "Beta", "U"},
		}},
		fakeResponse{match: "FROM   sys.schemas s", cols: 3, rows: [][]driver.Value{
			{"alpha", int64(7), principalUser},
			{"beta", int64(8), principalUser},
		}},
		fakeResponse{match: "FROM   sys.database_principals r", cols: 5})
	a := newTestApp()
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	t.Cleanup(browser.Close)
	browser.SetBounds(0, 0, 100, 25)
	browser.SetActive(true)
	node := userDetailsNode()
	node.data.conn = sc
	browser.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool {
		return browser.run.Idle() && browser.objectPane != nil && browser.objectPane.child.run.Idle()
	}, "user General tab")
	return a, browser
}

func TestUserDetailsPermissionsInvalidatedAfterPropertiesSave(t *testing.T) {
	for _, capturedNode := range []bool{false, true} {
		t.Run(map[bool]string{false: "without captured Details", true: "Table Properties"}[capturedNode], func(t *testing.T) {
			a := newTestApp()
			a.detailBrowser = NewDetailBrowser("Details")
			sc, otherConn := &dbconn.ServerConn{}, &dbconn.ServerConn{}
			d := &PropDialog{app: a, sc: sc, database: principalDatabase}
			if capturedNode {
				d.detailNode = &explorerNode{data: nodeData{
					Type: NodeTable, DBName: principalDatabase, Schema: "sales", Name: "Alpha", conn: sc,
				}}
			}
			nodes := []*explorerNode{
				{data: nodeData{Type: NodeUserPermissions, DBName: principalDatabase, Name: "alice", conn: sc}},
				{data: nodeData{Type: NodeUserPermissions, DBName: principalDatabase, Name: "bob", conn: sc}},
				{data: nodeData{Type: NodeUserPermissions, DBName: "another_db", Name: "alice", conn: sc}},
				{data: nodeData{Type: NodeUserPermissions, DBName: principalDatabase, Name: "alice", conn: otherConn}},
				{data: nodeData{Type: NodeUserOwnership, DBName: principalDatabase, Name: "alice", conn: sc}},
			}
			for _, n := range nodes {
				a.detailBrowser.cache[n] = &detailResult{}
				a.detailBrowser.childCache[n] = &detailResult{}
			}
			d.saved()
			for i, n := range nodes {
				wantCached := i >= 2
				_, cached := a.detailBrowser.cache[n]
				_, childCached := a.detailBrowser.childCache[n]
				if cached != wantCached || childCached != wantCached {
					t.Errorf("node %d: cached=%v childCached=%v, want %v", i, cached, childCached, wantCached)
				}
			}
		})
	}
}

func TestUserDetailsDatabaseOwnerSaveInvalidatesDbo(t *testing.T) {
	a := newTestApp()
	a.detailBrowser = NewDetailBrowser("Details")
	sc, _ := newGConn(t, dbByNameResp(principalDatabase, 5))
	otherConn := &dbconn.ServerConn{}
	a.detailBrowser.currentNode = &explorerNode{
		data: nodeData{Type: NodeDatabase, DBName: principalDatabase, Name: principalDatabase, conn: sc},
	}
	nodes := []*explorerNode{
		{data: nodeData{Type: NodeUser, DBName: principalDatabase, Name: "dbo", conn: sc}},
		{data: nodeData{Type: NodeUser, DBName: principalDatabase, Name: principalUser, conn: sc}},
		{data: nodeData{Type: NodeUser, DBName: "another_db", Name: "dbo", conn: sc}},
		{data: nodeData{Type: NodeUser, DBName: principalDatabase, Name: "dbo", conn: otherConn}},
	}
	for _, n := range nodes {
		a.detailBrowser.cache[n] = &detailResult{}
		a.detailBrowser.childCache[n] = &detailResult{}
	}
	a.showDatabasePropertiesFor(sc, principalDatabase)
	d := a.propDialog()
	t.Cleanup(d.Hide)
	d.saved()
	for i, n := range nodes {
		_, cached := a.detailBrowser.cache[n]
		_, childCached := a.detailBrowser.childCache[n]
		if wantCached := i != 0; cached != wantCached || childCached != wantCached {
			t.Errorf("node %d cached=%v childCached=%v, want %v", i, cached, childCached, wantCached)
		}
	}
}

func TestUserDetailsRefreshKeepsDistinctRows(t *testing.T) {
	for _, tab := range []int{2, 3} {
		for _, sorted := range []bool{false, true} {
			name := userDetailTabs[tab]
			if sorted {
				name += "/sorted"
			}
			t.Run(name, func(t *testing.T) {
				a, browser := newUserDetailsReviewBrowser(t)
				p := browser.objectPane
				p.selectDetailTab(tab)
				drainUntil(t, a, func() bool { return p.child.run.Idle() }, "selected tab")
				if len(p.child.base.rows) != 2 {
					t.Fatal("expected two distinct rows with the same scope/type")
				}
				if sorted {
					p.child.sortByColumn(1)
					p.child.sortByColumn(1)
				}
				p.child.grid.SetSelectedRow(1)
				want := strings.Join(p.child.grid.Row(1), "|")
				browser.RefreshCurrent(a)
				drainUntil(t, a, func() bool { return browser.run.Idle() && p.child.run.Idle() }, "refresh")
				got := strings.Join(p.child.grid.Row(p.child.grid.SelectedRow()), "|")
				if got != want {
					t.Errorf("refresh selected %q, want %q", got, want)
				}
				if len(p.child.selectedRowObjects()) != 0 {
					t.Fatal("row identity enabled object actions on read-only data")
				}
			})
		}
	}
}

func TestUserDetailsPermissionStateChangeKeepsLogicalRow(t *testing.T) {
	a, browser := newUserDetailsReviewBrowser(t)
	child := browser.objectPane.child
	browser.objectPane.selectDetailTab(2)
	drainUntil(t, a, func() bool { return child.run.Idle() }, "permission rows")
	child.grid.SetSelectedRow(1)
	child.reload = child.cursorForReload()
	alpha := append([]string(nil), child.grid.Row(0)...)
	beta := append([]string(nil), child.grid.Row(1)...)
	beta[4] = "DENY"
	child.applyResult(&detailResult{cols: child.base.cols, rows: [][]string{beta, alpha}})
	if got := strings.Join(child.grid.Row(child.grid.SelectedRow()), "|"); got != strings.Join(beta, "|") {
		t.Errorf("a reordered permission with a changed state lost selection: %q", got)
	}
}

func TestUserDetailsDeleteInvalidationFollowsPartialSuccess(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(map[bool]string{false: "first delete fails", true: "second delete fails"}[partial], func(t *testing.T) {
			a := newTestApp()
			a.detailBrowser = NewDetailBrowser("Details")
			failName := "Alpha"
			if partial {
				failName = "Beta"
			}
			sc, inst := newGConn(t, dbByNameResp(principalDatabase, 5),
				fakeResponse{match: "DROP TABLE [sales].[" + failName + "]", err: errors.New("delete denied")})
			alpha := opTestNode(sc, NodeTable, "sales", "Alpha", "").data
			beta := opTestNode(sc, NodeTable, "sales", "Beta", "").data
			permissions := &explorerNode{data: nodeData{
				Type: NodeUserPermissions, DBName: principalDatabase, Name: "alice", conn: sc,
			}}
			a.detailBrowser.childCache[permissions] = &detailResult{}
			op := objectOpFor(NodeTable)
			a.runDeletes(sc, []nodeData{alpha, beta}, []*objectOp{op, op}, false, func() {})
			drainUntil(t, a, func() bool { return !a.progressDialog().Running() }, "delete completion")
			if _, cached := a.detailBrowser.childCache[permissions]; cached == partial {
				t.Errorf("partial success=%v: user permissions cached=%v", partial, cached)
			}
			if got, want := len(inst.Statements()), 1; partial && got != want+1 || !partial && got != want {
				t.Errorf("partial success=%v: executed %d deletes", partial, got)
			}
		})
	}
}

func TestUserDetailsBatchSchemaDeleteInvalidation(t *testing.T) {
	for _, outcome := range []string{"success", "partial", "cancelled", "first failure"} {
		t.Run(outcome, func(t *testing.T) {
			a := newTestApp()
			a.detailBrowser = NewDetailBrowser("Details")
			var responses []fakeResponse
			switch outcome {
			case "partial", "first failure":
				name := "Beta"
				if outcome == "first failure" {
					name = "Alpha"
				}
				responses = append(responses, fakeResponse{match: "DROP SCHEMA [" + name + "]", err: errors.New("delete denied")})
			case "cancelled":
				hold := make(chan struct{})
				defer close(hold)
				responses = append(responses, fakeResponse{match: "DROP SCHEMA [Beta]", blockExec: hold})
			}
			sc, inst := newGConn(t, responses...)
			otherConn := &dbconn.ServerConn{}
			nodes := []*explorerNode{
				{data: nodeData{Type: NodeUserOwnership, DBName: principalDatabase, Name: "alice", conn: sc}},
				{data: nodeData{Type: NodeUserPermissions, DBName: principalDatabase, Name: "alice", conn: sc}},
				{data: nodeData{Type: NodeUserOwnership, DBName: "another_db", Name: "alice", conn: sc}},
				{data: nodeData{Type: NodeUserOwnership, DBName: principalDatabase, Name: "alice", conn: otherConn}},
			}
			for _, n := range nodes {
				a.detailBrowser.cache[n] = &detailResult{}
				a.detailBrowser.childCache[n] = &detailResult{}
			}
			objs := []nodeData{
				{Type: NodeSchema, DBName: principalDatabase, Name: "Alpha", conn: sc},
				{Type: NodeSchema, DBName: principalDatabase, Name: "Beta", conn: sc},
			}
			op := objectOpFor(NodeSchema)
			a.runDeletes(sc, objs, []*objectOp{op, op}, false, func() {})
			if outcome == "cancelled" {
				waitForStatement(t, inst, "DROP SCHEMA [Beta]")
				a.progressDialog().HandleKey(escapeKey())
			}
			drainUntil(t, a, func() bool { return !a.progressDialog().Running() }, "schema batch delete completion")
			for i, n := range nodes {
				wantCached := i >= 2 || outcome == "first failure"
				_, cached := a.detailBrowser.cache[n]
				_, childCached := a.detailBrowser.childCache[n]
				if cached != wantCached || childCached != wantCached {
					t.Errorf("node %d cached=%v childCached=%v, want %v", i, cached, childCached, wantCached)
				}
			}
			wantStatements := 2
			if outcome == "first failure" {
				wantStatements = 1
			}
			if got := len(inst.Statements()); got != wantStatements {
				t.Errorf("executed %d deletes, want %d", got, wantStatements)
			}
		})
	}
}

func TestUserDetailsNewObjectGrantInvalidation(t *testing.T) {
	for _, kind := range []NodeType{NodeSequences, NodeSynonyms} {
		for _, outcome := range []string{"success", "partial", "cancelled", "first failure", "script"} {
			t.Run(kindOf(kind).name+"/"+outcome, func(t *testing.T) {
				a := newTestApp()
				a.detailBrowser = NewDetailBrowser("Details")
				sc, otherConn := &dbconn.ServerConn{}, &dbconn.ServerConn{}
				var d *dbFolderDialog[schemaObjectPrefetch]
				if kind == NodeSequences {
					d = &NewNewSequenceDialog(a).dbFolderDialog
				} else {
					d = &NewNewSynonymDialog(a).dbFolderDialog
				}
				d.sc, d.dbName = sc, principalDatabase
				d.node = &explorerNode{data: nodeData{Type: kind, DBName: principalDatabase, conn: sc}}
				d.objectName = func() string { return "new_object" }
				nodes := []*explorerNode{
					{data: nodeData{Type: NodeUserPermissions, DBName: principalDatabase, Name: "alice", conn: sc}},
					{data: nodeData{Type: NodeUserPermissions, DBName: "another_db", Name: "alice", conn: sc}},
					{data: nodeData{Type: NodeUserPermissions, DBName: principalDatabase, Name: "alice", conn: otherConn}},
				}
				for _, n := range nodes {
					a.detailBrowser.childCache[n] = &detailResult{}
				}
				ctx := t.Context()
				progress := applyProgress{completed: 1, stopped: 1}
				switch outcome {
				case "success":
					d.refresh(sc)
				case "cancelled":
					d.run.cancelled = true
					d.createFailed(ctx, context.Canceled, applyProgress{})
				case "first failure":
					d.createFailed(ctx, errors.New("create denied"), applyProgress{})
				case "script":
					ctx, _ = gosmo.WithScript(ctx)
					d.createFailed(ctx, errors.New("script failed"), progress)
				default:
					d.createFailed(ctx, errors.New("grant denied"), progress)
				}
				for i, n := range nodes {
					wantCached := i != 0 || outcome == "first failure" || outcome == "script"
					if _, cached := a.detailBrowser.childCache[n]; cached != wantCached {
						t.Errorf("node %d cached=%v, want %v", i, cached, wantCached)
					}
				}
			})
		}
	}
}

func TestUserDetailsInertMousePressOwnsTheGesture(t *testing.T) {
	for _, origin := range []string{"spacer", "info", "title"} {
		for _, refresh := range []bool{false, true} {
			name := origin + "/" + map[bool]string{false: "tab", true: "refresh"}[refresh]
			t.Run(name, func(t *testing.T) {
				a, browser := newUserDetailsReviewBrowser(t)
				p := browser.objectPane
				count := 0
				browser.OnRefresh = func() { count++ }
				browser.DrawContent(tuikittest.NewScreen(100, 25))
				body := browser.bodyRect()
				startX, startY := body.X+1, body.Y
				if origin == "info" {
					startY = body.Y + 2
				} else if origin == "title" {
					startY = browser.rect.Y
				}
				bar := p.detailTabBar()
				destX, destY := bar.Segments()[1][0].X+1, bar.Bounds().Y
				if refresh {
					destX, destY = browser.refreshRect.X+1, browser.refreshRect.Y
				}
				mouse := func(x, y int, button tcell.ButtonMask) {
					browser.HandleMouse(tcell.NewEventMouse(x, y, button, 0))
				}
				mouse(startX, startY, tcell.Button1)
				mouse(destX, destY, tcell.Button1)
				mouse(destX, destY, tcell.ButtonNone)
				drainUntil(t, a, func() bool { return p.child.run.Idle() }, "held inert press")
				if browser.grid.SelectedRow() != 0 || count != 0 {
					t.Errorf("inert drag selected tab %d and refreshed %d times", browser.grid.SelectedRow(), count)
				}
				mouse(destX, destY, tcell.Button1)
				mouse(destX, destY, tcell.ButtonNone)
				drainUntil(t, a, func() bool { return p.child.run.Idle() }, "fresh action")
				if refresh && count != 1 || !refresh && browser.grid.SelectedRow() != 1 {
					t.Fatal("the subsequent fresh press did not activate its target")
				}
			})
		}
	}
}
