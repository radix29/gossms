package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/propsheet"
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
		return browser.principalPane != nil && browser.principalPane.pages[0].run.Idle()
	}, "user General tab")
	p := browser.principalPane
	if browser.objectPane != nil || len(p.pages) != 4 || p.pages[0].currentNode.data.Type != NodeUser ||
		p.group.ActiveContent() != p.pages[0].form || p.group.Grid(0) != nil || browser.grid.Bounds().W != 0 {
		t.Fatal("user tabs did not replace the generic details view")
	}
	if len(browser.selectedRowObjects()) != 0 {
		t.Fatal("read-only user views exposed a deletable object")
	}
	browser.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
	drainUntil(t, a, func() bool { return p.pages[1].run.Idle() }, "user Roles tab")
	if p.group.ActiveIndex() != 1 || p.pages[1].currentNode.data.Type != NodeUserMembership || !strings.Contains(p.group.Caption, "Direct") {
		t.Fatal("keyboard did not select the Roles tab and explanation")
	}
	before := len(inst.Reads("FROM   sys.database_principals r"))
	browser.RefreshCurrent(a)
	drainUntil(t, a, func() bool { return p.pages[1].run.Idle() }, "user refresh")
	if len(inst.Reads("FROM   sys.database_principals r")) != before+1 ||
		p.group.ActiveIndex() != 1 {
		t.Fatal("refresh did not reload and preserve the selected tab")
	}
	browser.SetActive(true)
	browser.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	if !p.group.ContentFocused() || !p.group.Grid(1).Focused() {
		t.Fatal("Enter from tabs did not focus the table")
	}
	browser.HandleKey(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
	if p.group.ContentFocused() {
		t.Fatal("Shift+Tab did not return to the tab strip")
	}
	bar := p.group.BarView()
	segments := bar.Segments()
	first, second := segments[0][0], segments[1][0]
	y := bar.Bounds().Y
	browser.HandleMouse(tcell.NewEventMouse(first.X+1, y, tcell.Button1, 0))
	browser.HandleMouse(tcell.NewEventMouse(second.X+1, y, tcell.Button1, 0))
	if p.group.ActiveIndex() != 0 {
		t.Fatal("a held tab press activated another tab")
	}
	browser.HandleMouse(tcell.NewEventMouse(second.X+1, y, tcell.ButtonNone, 0))
	browser.HandleMouse(tcell.NewEventMouse(second.X+1, y, tcell.Button1, 0))
	browser.HandleMouse(tcell.NewEventMouse(second.X+1, y, tcell.ButtonNone, 0))
	if p.group.ActiveIndex() != 1 {
		t.Fatal("a fresh click did not select Roles")
	}
	browser.SetBounds(0, 0, 25, 16)
	bar = p.group.BarView()
	if len(bar.Segments()) != 1 || !strings.Contains(bar.Labels[0], "2/4 Roles") {
		t.Fatal("narrow tab strip lost the active tab")
	}
	drainUntil(t, a, func() bool { return p.pages[1].run.Idle() }, "mouse tab selection")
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
		return browser.principalPane != nil && browser.principalPane.pages[0].run.Idle()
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
	synctest.Test(t, func(t *testing.T) {
		a := newTestApp()
		a.detailBrowser = NewDetailBrowser("Details")
		gate := make(chan struct{})
		release := sync.OnceFunc(func() { close(gate) })
		defer release()
		responses := append(capabilityResponses(true, nil, nil, nil, nil), databaseGeneralResponses(principalUser)...)
		for i := range responses {
			if responses[i].match == "AS total_mb" {
				responses[i].block = gate
			}
		}
		responses = append(responses, fakeResponse{match: "a.unused_mb", cols: 7,
			rows: [][]driver.Value{{12.0, 8.0, 4.0, 3.0, 2.0, 1.0, 1.0}}})
		sc, inst := newGConn(t, responses...)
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
		synctest.Wait()
		if len(inst.Reads("AS total_mb")) != 1 || len(d.pageRuns) == 0 {
			t.Fatal("General page did not reach the gated storage read")
		}
		d.saved()
		for i, n := range nodes {
			_, cached := a.detailBrowser.cache[n]
			_, childCached := a.detailBrowser.childCache[n]
			if wantCached := i != 0; cached != wantCached || childCached != wantCached {
				t.Errorf("node %d cached=%v childCached=%v, want %v", i, cached, childCached, wantCached)
			}
		}
		release()
		drainUntil(t, a, func() bool { return len(d.pageRuns) == 0 }, "Database General page")
		if d.PageForm(0) == nil {
			t.Fatal("General page did not finish with its scripted catalog data")
		}
	})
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
				p := browser.principalPane
				p.group.SetActiveIndex(tab)
				page := p.pages[tab]
				drainUntil(t, a, page.run.Idle, "selected tab")
				grid := p.group.Grid(tab)
				if p.group.Grid(tab).Data().Rows.Len() != 2 {
					t.Fatal("expected two distinct rows with the same scope/type")
				}
				if sorted {
					grid.SortByColumn(1)
					grid.SortByColumn(1)
				}
				grid.SetSelectedRow(1)
				want := strings.Join(grid.Row(1), "|")
				browser.RefreshCurrent(a)
				drainUntil(t, a, page.run.Idle, "refresh")
				got := strings.Join(grid.Row(grid.SelectedRow()), "|")
				if got != want {
					t.Errorf("refresh selected %q, want %q", got, want)
				}
				if len(browser.selectedRowObjects()) != 0 || grid.OnActivateCell != nil {
					t.Fatal("row identity enabled object actions on read-only data")
				}
			})
		}
	}
}

func TestUserDetailsPermissionStateChangeKeepsLogicalRow(t *testing.T) {
	a, browser := newUserDetailsReviewBrowser(t)
	p := browser.principalPane
	child := p.pages[2]
	p.group.SetActiveIndex(2)
	drainUntil(t, a, func() bool { return child.run.Idle() }, "permission rows")
	grid := p.group.Grid(2)
	grid.SetSelectedRow(1)
	alpha := append([]string(nil), grid.Row(0)...)
	beta := append([]string(nil), grid.Row(1)...)
	beta[4] = "DENY"
	p.install(2, &detailResult{cols: p.group.Grid(2).Data().Columns, rows: [][]string{beta, alpha}})
	if got := strings.Join(grid.Row(grid.SelectedRow()), "|"); got != strings.Join(beta, "|") {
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
				p := browser.principalPane
				count := 0
				browser.OnRefresh = func() { count++ }
				browser.DrawContent(tuikittest.NewScreen(100, 25))
				body := browser.bodyRect()
				startX, startY := body.X+1, body.Y
				if origin == "info" {
					startY = body.Y + 2
				} else if origin == "title" {
					startY = browser.frame.Bounds().Y
				}
				bar := p.group.BarView()
				destX, destY := bar.Segments()[1][0].X+1, bar.Bounds().Y
				if refresh {
					destX, destY = browser.refreshButton().X+1, browser.refreshButton().Y
				}
				mouse := func(x, y int, button tcell.ButtonMask) {
					browser.HandleMouse(tcell.NewEventMouse(x, y, button, 0))
				}
				mouse(startX, startY, tcell.Button1)
				mouse(destX, destY, tcell.Button1)
				mouse(destX, destY, tcell.ButtonNone)
				drainUntil(t, a, func() bool { return p.pages[p.group.ActiveIndex()].run.Idle() }, "held inert press")
				if p.group.ActiveIndex() != 0 || count != 0 {
					t.Errorf("inert drag selected tab %d and refreshed %d times", p.group.ActiveIndex(), count)
				}
				mouse(destX, destY, tcell.Button1)
				mouse(destX, destY, tcell.ButtonNone)
				drainUntil(t, a, func() bool { return p.pages[p.group.ActiveIndex()].run.Idle() }, "fresh action")
				if refresh && count != 1 || !refresh && p.group.ActiveIndex() != 1 {
					t.Fatal("the subsequent fresh press did not activate its target")
				}
			})
		}
	}
}

func TestPrincipalPropertyRefreshPreservesNativeSelectionAndFullValueCopy(t *testing.T) {
	_, browser := newUserDetailsReviewBrowser(t)
	p := browser.principalPane
	form := p.pages[0].form
	browser.SetActive(true)
	p.group.FocusContent(true)
	value := strings.Repeat("wide \u754c e\u0301 ", 12)
	p.install(0, &detailResult{cols: []string{"Property", "Value"}, rows: [][]string{
		{"Identity", "first"}, {"Details", value},
	}})
	form.FocusRow(2)
	screen := tuikittest.NewScreen(110, 30)
	browser.SetBounds(0, 0, 110, 28)
	browser.Draw(screen)
	if text, ok := core.ClipboardCopyText(browser.FocusedClipboardTarget()); !ok || text != value {
		t.Fatal("native form copy lost the full wrapped property value")
	}
	p.install(0, &detailResult{cols: []string{"Property", "Value"}, rows: [][]string{
		{"Identity", "second"}, {"Details", "updated property"},
	}})
	browser.Draw(screen)
	if p.pages[0].form != form || !form.Focused() ||
		form.FocusedRow().(*propsheet.StaticRow).Label() != "Details" {
		t.Fatal("accepted refresh replaced the form or lost the selected property")
	}
	if text, ok := core.ClipboardCopyText(browser.FocusedClipboardTarget()); !ok || text != "updated property" {
		t.Fatal("accepted refresh retained the previous property value")
	}
	for _, width := range []int{25, 1, 110} {
		browser.SetBounds(0, 0, width, 28)
		browser.Draw(screen)
	}
	if _, _, visible := screen.Find("updated property"); !visible {
		t.Fatal("growing the native readout did not restore its selected value")
	}
	p.install(0, &detailResult{err: errors.New("property read failed"), uncacheable: true})
	browser.Draw(screen)
	if !strings.Contains(screen.Snapshot(), "property read failed") ||
		strings.Contains(screen.Snapshot(), "updated property") || p.pages[0].ready {
		t.Fatal("a failed refresh retained retired properties or became non-retryable")
	}
	p.install(0, &detailResult{cols: []string{"Property", "Value"}, rows: [][]string{{"Identity", "recovered"}}})
	browser.Draw(screen)
	if !strings.Contains(screen.Snapshot(), "recovered") ||
		strings.Contains(screen.Snapshot(), "property read failed") {
		t.Fatal("successful recovery retained its old error")
	}
}

func TestUserDetailsContainerPopulatesEveryPage(t *testing.T) {
	a, browser := newUserDetailsReviewBrowser(t)
	p := browser.principalPane
	screen := tuikittest.NewScreen(110, 28)
	browser.SetBounds(0, 0, 110, 28)
	expected := []string{"appuser", "public", "Alpha", "alpha"}
	for index, text := range expected {
		if index > 0 {
			browser.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
		}
		page := p.pages[index]
		grid := p.group.Grid(index)
		var child controls.TabContent = grid
		if page.form != nil {
			child = page.form
		}
		drainUntil(t, a, page.run.Idle, userDetailTabs[index])
		screen.Fill(' ', tcell.Style{})
		browser.Draw(screen)
		if browser.objectPane != nil || len(browser.rowObjs) != 0 ||
			p.group.ActiveIndex() != index || p.group.ActiveContent() != child ||
			!strings.Contains(screen.Snapshot(), text) ||
			!strings.Contains(screen.Row(p.group.Rects().Tabs.Y), userDetailTabs[index]) ||
			!strings.Contains(screen.Row(p.group.Rects().Caption.Y), strings.Split(userDetailsInfo(p.node, index), "\n")[0]) {
			t.Fatalf("page %s is not a populated direct-control composition:\n%s", userDetailTabs[index], screen.Snapshot())
		}
		t.Logf("%s offline populated capture:\n%s", userDetailTabs[index], screen.Snapshot())
		for _, other := range p.pages[index+1:] {
			if other.ready || !other.run.Idle() {
				t.Fatal("an unvisited page was loaded eagerly")
			}
		}
		browser.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
		if page.form != nil {
			if !page.form.Focused() || browser.FocusedClipboardTarget() != page.form.FocusedClipboardTarget() {
				t.Fatal("actual form did not receive focus and property-copy ownership")
			}
		} else if browser.FocusedClipboardTarget() != grid || !grid.Focused() {
			t.Fatal("actual grid did not receive focus and cell-copy ownership")
		}
		browser.HandleKey(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
		if browser.FocusedClipboardTarget() != nil {
			t.Fatal("strip focus still exposes a clipboard target")
		}
	}
	if target := a.statusDetailsPropertyTarget(browser); target != p.node {
		t.Fatal("Properties stopped targeting the owner user")
	}
}

func TestUserDetailsRetainsEachPageGridWithoutReload(t *testing.T) {
	a, browser := newUserDetailsReviewBrowser(t)
	p := browser.principalPane
	for index := range p.pages {
		rows := make([][]string, 50)
		for row := range rows {
			rows[row] = []string{fmt.Sprintf("%02d", row), fmt.Sprintf("page-%d", index)}
		}
		p.install(index, &detailResult{cols: []string{"Name", "Value"}, rows: rows})
		p.group.SetActiveIndex(index)
		if form := p.pages[index].form; form != nil {
			form.FocusRow(16)
			continue
		}
		grid := p.group.Grid(index)
		grid.SetSelectedCell(15+index, 1)
		grid.SetColumnWidth(0, 20+index)
		grid.SetScroll(10, 0)
	}
	for index, page := range p.pages {
		p.group.SetActiveIndex(index)
		p.activate(index)
		p.activate(index)
		if form := page.form; form != nil {
			if p.group.ActiveContent() != form || form.FocusedRow().(*propsheet.StaticRow).Label() != "15" ||
				!page.run.Idle() {
				t.Fatal("page switch rebuilt or reset the property form")
			}
			continue
		}
		grid := p.group.Grid(index)
		if row, col := grid.SelectedCell(); row != 15+index || col != 1 {
			t.Fatalf("page %d lost its own cursor", index)
		}
		if grid.ColumnWidthOverrides()[0] != 20+index || grid.ScrollRow() != 10 || !page.run.Idle() {
			t.Fatal("page switch rebuilt a grid or reloaded a ready page")
		}
	}
	drainUntil(t, a, p.pages[0].run.Idle, "ready page")
}

func TestPrincipalPageCompletionGuards(t *testing.T) {
	for _, changed := range []string{"generation", "owner"} {
		t.Run(changed, func(t *testing.T) {
			a, browser := newUserDetailsReviewBrowser(t)
			p := browser.principalPane
			page := p.pages[0]
			delete(p.cache, page.currentNode)
			_, seq := page.run.begin(t.Context(), page.currentNode)
			if changed == "generation" {
				page.run.supersede()
			} else {
				// Isolate owner identity from the independent cancellation guard.
				browser.principalPane = &principalDetailPane{}
				defer func() { browser.principalPane = p }()
			}
			before := principalPageRows(p, 0)[0][0]
			a.postAndWake(func() {
				p.finish(0, seq, &detailResult{cols: []string{"Name"}, rows: [][]string{{"obsolete"}}})
			})
			waitAndDrain(t, a)
			if principalPageRows(p, 0)[0][0] != before || p.cache[page.currentNode] != nil {
				t.Fatal("an obsolete completion installed or cached its result")
			}
			page.run.supersede()
		})
	}
}

func TestUserDetailsInvalidatesInactivePagesAndOverlays(t *testing.T) {
	a, browser := newUserDetailsReviewBrowser(t)
	p := browser.principalPane
	p.group.SetActiveIndex(2)
	page := p.pages[2]
	drainUntil(t, a, page.run.Idle, "permissions")
	grid := p.group.Grid(2)
	grid.ShowText("Old permission", "old immutable snapshot")
	p.group.SetActiveIndex(0)
	if !grid.OverlayActive() || p.group.OverlayActive() {
		t.Fatal("programmatic selection did not retain an inactive page's popup")
	}
	browser.InvalidateWhere(a, func(node *explorerNode) bool { return node.data.Type == NodeUserPermissions })
	if page.ready || grid.OverlayActive() || p.cache[page.currentNode] != nil || !page.run.Idle() {
		t.Fatal("inactive invalidation kept data ready, a popup, or started a background load")
	}
	screen := tuikittest.NewScreen(100, 25)
	p.group.SetActiveIndex(2)
	browser.Draw(screen)
	if !strings.Contains(screen.Snapshot(), "Loading") {
		t.Fatal("stale rows were shown as current while reloading")
	}
	drainUntil(t, a, page.run.Idle, "reloaded permissions")
	if !page.ready || grid.OverlayActive() {
		t.Fatal("revisited invalid page did not replace its data cleanly")
	}
}

func TestUserDetailsRetryablePageRetriesOnlyOnActivation(t *testing.T) {
	sc, inst := newGConn(t, dbByNameResp(principalDatabase, 5),
		userByNameResponse(principalUser, "dbo", principalUser),
		fakeResponse{match: "dp.minor_id > 0", err: errors.New("columns denied")},
		fakeResponse{match: "FROM   sys.database_permissions dp", cols: 6, rows: [][]driver.Value{
			{"SCHEMA", "SELECT", "GRANT", "sales", "", ""},
		}})
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	node := userDetailsNode()
	node.data.conn = sc
	browser.SetBounds(0, 0, 110, 28)
	browser.ShowNodeDetails(a, node)
	p := browser.principalPane
	drainUntil(t, a, p.pages[0].run.Idle, "general")
	p.group.SetActiveIndex(2)
	page := p.pages[2]
	drainUntil(t, a, page.run.Idle, "partial permissions")
	if page.ready || p.cache[page.currentNode] != nil || p.group.Grid(2).Data().Rows.Len() != 2 {
		t.Fatal("partial results were lost or promoted to a complete cache entry")
	}
	before := len(inst.Reads("dp.minor_id > 0"))
	browser.SetActive(true)
	for range 3 {
		browser.Draw(tuikittest.NewScreen(110, 28))
		browser.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
		p.group.SetActiveIndex(2)
	}
	if len(inst.Reads("dp.minor_id > 0")) != before {
		t.Fatal("draw, focus or same-page activation retried a failed page")
	}
	p.group.SetActiveIndex(0)
	p.group.SetActiveIndex(2)
	drainUntil(t, a, page.run.Idle, "retry on revisit")
	if len(inst.Reads("dp.minor_id > 0")) != before+1 {
		t.Fatal("fresh revisit did not perform exactly one retry")
	}
}

func TestDetailGridSharedReloadIdentity(t *testing.T) {
	a, browser := newUserDetailsReviewBrowser(t)
	p := browser.principalPane
	page := p.pages[2]
	cols := []string{"Scope", "Securable", "Column", "Permission", "State"}
	alpha := []string{"OBJECT", "Alpha", "", "SELECT", "GRANT"}
	beta := []string{"OBJECT", "Beta", "", "SELECT", "GRANT"}
	old := &detailResult{cols: cols, rows: [][]string{alpha, beta}}
	p.install(2, old)
	legacy := NewDetailBrowser("Legacy")
	defer legacy.Close()
	legacy.currentNode = page.currentNode
	legacy.applyResult(old)
	p.group.Grid(2).SetSelectedCell(1, 4)
	legacy.grid.SetSelectedCell(1, 4)
	legacy.reload = legacy.currentNode
	changed := append([]string(nil), beta...)
	changed[4] = "DENY"
	next := &detailResult{cols: cols, rows: [][]string{changed, alpha}}
	legacy.applyResult(next)
	p.install(2, next)
	for _, grid := range []*controls.DataGrid{legacy.grid, p.group.Grid(2)} {
		if row, col := grid.SelectedCell(); row != 0 || col != 4 ||
			grid.Row(row)[1] != "Beta" || grid.Row(row)[4] != "DENY" {
			t.Fatal("shared installation lost composite identity or selected a repeated Scope")
		}
	}
	drainUntil(t, a, p.pages[0].run.Idle, "initial load")
}

func TestUserDetailsOwnerReplacementDropsHeldInput(t *testing.T) {
	a, browser := newUserDetailsReviewBrowser(t)
	old := browser.principalPane
	r := old.group.Rects().Content
	browser.HandleMouse(tcell.NewEventMouse(r.X+5, r.Y+2, tcell.Button1, 0))
	browser.ShowNodeDetails(a, nil)
	browser.ShowNodeDetails(a, old.node)
	p := browser.principalPane
	drainUntil(t, a, p.pages[0].run.Idle, "reopened user")
	tabs := p.group.BarView()
	second := tabs.Segments()[1][0]
	browser.HandleMouse(tcell.NewEventMouse(second.X+1, tabs.Bounds().Y, tcell.Button1, 0))
	if p == old || p.group.ActiveIndex() != 0 {
		t.Fatal("old owner's held press reached the replacement view")
	}
	browser.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
	browser.HandleMouse(tcell.NewEventMouse(second.X+1, tabs.Bounds().Y, tcell.Button1, 0))
	browser.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
	if p.group.ActiveIndex() != 1 {
		t.Fatal("fresh press after replacement was swallowed")
	}
	drainUntil(t, a, p.pages[1].run.Idle, "fresh roles activation")
}

func TestUserDetailsGridOverlayDrawsAfterWorkspaceFrames(t *testing.T) {
	a, browser := newUserDetailsReviewBrowser(t)
	screen := tuikittest.NewScreen(100, 25)
	p := browser.principalPane
	p.group.SetActiveIndex(1)
	drainUntil(t, a, p.pages[1].run.Idle, "Roles")
	grid := p.group.Grid(1)
	grid.ShowText("Value", "principal popup")
	browser.DrawContent(screen)
	expected := tuikittest.NewScreen(100, 25)
	screen.Blit(expected, core.Rect{W: 100, H: 25}, core.Rect{W: 100, H: 25})
	grid.DrawOverlay(expected)
	browser.DrawOverlay(screen)
	if screen.Snapshot() != expected.Snapshot() {
		t.Fatal("principal overlay rendering was missing or duplicated")
	}
	browser.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
	if browser.principalPane.group.ActiveIndex() != 1 {
		t.Fatal("popup navigation leaked to the tab selection")
	}
}

func TestUserDetailsCancelsAndRestartsOnlyTheActivePage(t *testing.T) {
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	responses := []fakeResponse{
		dbByNameResp(principalDatabase, 5),
		userByNameResponse(principalUser, "dbo", principalUser),
		{match: "dp.minor_id > 0", cols: 9},
		{match: "FROM   sys.database_permissions dp", cols: 6},
	}
	for _, response := range databaseRoleResponses() {
		if response.match == "FROM   sys.database_principals r" {
			response.block = block
		}
		responses = append(responses, response)
	}
	sc, inst := newGConn(t, responses...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	node := userDetailsNode()
	node.data.conn = sc
	browser.ShowNodeDetails(a, node)
	p := browser.principalPane
	drainUntil(t, a, p.pages[0].run.Idle, "General")
	if len(inst.Reads("FROM   sys.database_principals r")) != 0 || !p.pages[1].run.Idle() {
		t.Fatal("unvisited Roles loaded eagerly")
	}
	p.group.SetActiveIndex(1)
	roles := p.pages[1]
	const read = "FROM   sys.database_principals r"
	drainUntil(t, a, func() bool { return len(inst.Reads(read)) == 1 }, "blocked Roles")
	old := roles.run.token
	for range 3 {
		p.activate(1)
	}
	if len(inst.Reads(read)) != 1 {
		t.Fatal("Loading activation launched duplicate reads")
	}
	p.group.SetActiveIndex(2)
	drainUntil(t, a, p.pages[2].run.Idle, "Permissions")
	if !roles.run.Idle() || roles.run.Current(old) || roles.ready {
		t.Fatal("leaving the page did not cancel its incomplete generation")
	}
	p.group.SetActiveIndex(1)
	drainUntil(t, a, func() bool { return len(inst.Reads(read)) == 2 }, "restarted Roles")
	current := roles.run.token
	p.finish(1, old, &detailResult{cols: []string{"Name"}, rows: [][]string{{"obsolete"}}})
	if roles.ready || p.cache[roles.currentNode] != nil || roles.run.token != current {
		t.Fatal("A -> B -> A accepted the first A completion")
	}
	browser.InvalidateWhere(a, func(n *explorerNode) bool { return n.data.Type == NodeUserMembership })
	drainUntil(t, a, func() bool { return len(inst.Reads(read)) == 3 }, "invalidated active Roles")
	p.finish(1, current, &detailResult{cols: []string{"Name"}, rows: [][]string{{"stale"}}})
	if roles.ready || p.cache[roles.currentNode] != nil {
		t.Fatal("invalidation accepted the previous active generation")
	}
}

func TestPrincipalDetailsAppRendersHostedGridAndOwnerCommands(t *testing.T) {
	userResponses := []fakeResponse{dbByNameResp(principalDatabase, 5),
		userByNameResponse(principalUser, "dbo", principalUser),
		{match: "dp.minor_id > 0", cols: 9},
		{match: "FROM   sys.database_permissions dp", cols: 6, rows: [][]driver.Value{
			{"OBJECT_OR_COLUMN", "SELECT", "GRANT", "sales", "Alpha", "U"},
		}},
		{match: "FROM   sys.schemas s", cols: 3, rows: [][]driver.Value{
			{"alpha", int64(7), principalUser},
		}},
		{match: "FROM   sys.database_principals r", cols: 5},
	}
	for _, tc := range []struct {
		name      string
		data      nodeData
		responses []fakeResponse
		info      func(*explorerNode, int) string
		want      []string
	}{
		{"user", nodeData{Type: NodeUser, DBName: principalDatabase, Name: principalUser},
			userResponses, userDetailsInfo, []string{"User name", "public", "[sales].[Alpha]", "alpha"}},
		{"login", nodeData{Type: NodeLogin, Name: principalUser},
			loginDetailsResponses(), loginDetailsInfo, []string{"Login name", "public", "appdb", "CONNECT SQL", "Login status"}},
		{"database role", nodeData{Type: NodeDatabaseRole, DBName: principalDatabase, Name: principalRole},
			roleDetailsResponses(), roleDetailsInfo, []string{"Role name", principalUser, "audit_reader", "[sales].[Alpha]", "sales"}},
		{"server role", nodeData{Type: NodeServerRole, Name: principalSrvRole},
			serverRoleDetailsResponses(), serverRoleDetailsInfo, []string{"Role name", principalUser, "app_readers", "VIEW ANY DATABASE", "app_readers"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, _ := newGConn(t, tc.responses...)
			a, screen := newStatusTestApp(t, 140, 32)
			a.setScreen(nil)
			browser := a.detailBrowser
			t.Cleanup(browser.Close)
			a.detailBrowser = nil
			addTestConnOf(a, sc)
			root := a.explorer.Selected()
			a.explorer.tree.OnSelect = nil
			node := &explorerNode{label: tc.data.Name, data: tc.data}
			node.data.conn = sc
			a.explorer.SetChildren(root, []*explorerNode{node})
			a.explorer.tree.Select(node)
			a.detailBrowser = browser
			a.focusPanels()
			browser.ShowNodeDetails(a, node)
			p := browser.principalPane
			drainUntil(t, a, p.pages[0].run.Idle, "App General")
			a.setScreen(&reviewResizeScreen{screen})
			a.modals.Sync()
			a.layoutAll()
			a.draw()
			if !strings.Contains(screen.Snapshot(), tc.want[0]) || browser.objectPane != nil ||
				a.statusDetailsPropertyTarget(browser) != node {
				t.Fatal("real App path did not present the direct grid with owner commands")
			}
			for index, text := range tc.want {
				if index > 0 {
					a.handleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
				}
				drainUntil(t, a, p.pages[index].run.Idle, p.group.Labels[index])
				a.draw()
				rows := principalPageRows(p, index)
				hasData := false
				for _, row := range rows {
					hasData = hasData || slices.Contains(row, text)
				}
				if !hasData || p.group.ActiveIndex() != index || !strings.Contains(screen.Snapshot(), text) ||
					!strings.Contains(screen.Row(p.group.Rects().Tabs.Y), p.group.Labels[index]) ||
					!strings.Contains(screen.Row(p.group.Rects().Caption.Y), strings.Split(tc.info(node, index), "\n")[0]) {
					t.Fatalf("App did not render populated %s:\n%s", p.group.Labels[index], screen.Snapshot())
				}
				t.Logf("%s offline App capture:\n%s", p.group.Labels[index], screen.Snapshot())
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
			a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
			form := p.pages[0].form
			a.draw()
			bar := p.group.BarView()
			x, y := bar.Segments()[0][0].X+1, bar.Bounds().Y
			a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
			if p.group.ContentFocused() || form.Focused() || browser.FocusedClipboardTarget() != nil {
				t.Fatal("App strip click retained grid focus or its clipboard target")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyRight, "", 0))
			if p.group.ActiveIndex() != 1 {
				t.Fatal("App arrow after a strip click did not navigate tabs")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyLeft, "", 0))
			a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
			if p.group.ActiveIndex() != 0 || !form.Focused() {
				t.Fatal("App could not return from the strip to its original form")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
			a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
			grid := p.group.Grid(1)
			grid.ShowText("Hosted value", "App principal popup")
			a.draw()
			if !a.panels.OverlayActive() || !strings.Contains(screen.Snapshot(), "App principal popup") {
				t.Fatal("workspace did not render the hosted grid's overlay")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
			if p.group.ActiveIndex() != 1 {
				t.Fatal("App navigation escaped the hosted overlay")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
			if p.group.OverlayActive() {
				t.Fatal("App could not dismiss the hosted overlay")
			}
		})
	}
}

func TestUserDetailsLargePagesShareCachedRows(t *testing.T) {
	sc, inst := newGConn(t, dbByNameResp(principalDatabase, 5),
		userByNameResponse(principalUser, "dbo", principalUser))
	a := newTestApp()
	browser := a.newDetailBrowser()
	defer browser.Close()
	node := userDetailsNode()
	node.data.conn = sc
	browser.ShowNodeDetails(a, node)
	p := browser.principalPane
	drainUntil(t, a, p.pages[0].run.Idle, "General")
	reads := len(inst.Reads(""))
	for index, page := range p.pages {
		if page.form != nil {
			continue
		}
		result := &detailResult{cols: []string{"Name", "Value"}, rows: make([][]string, 10_000)}
		for row := range result.rows {
			result.rows[row] = []string{fmt.Sprintf("page-%d-row-%05d", index, row), "cached catalog value"}
		}
		p.cache[page.currentNode] = result
		p.install(index, result)
		for row := range result.rows {
			if &p.group.Grid(index).Row(row)[0] != &result.rows[row][0] {
				t.Fatal("a presenter copied cached cell data")
			}
		}
	}
	for range 2 {
		for index := range p.pages {
			p.group.SetActiveIndex(index)
			p.activate(index)
		}
	}
	if len(inst.Reads("")) != reads {
		t.Fatal("revisiting large ready pages issued extra SQL reads")
	}
	t.Log("30,000 grid rows shared without copied cells; ready-revisit reads: 0")
}
