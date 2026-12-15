package tui

import (
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo/gosmotest"
	dbconn "github.com/radix29/gossms/internal/db"
)

func loginDetailsResponses() []fakeResponse {
	responses := append(serverRoleResponses(), mappingResponses()...)
	return append(responses, fakeResponse{
		match: "sp.class_desc = 'SERVER'", cols: 5, rows: [][]driver.Value{
			{principalUser, "SQL_LOGIN", "sa", "CONNECT SQL", "DENY"},
			{principalUser, "SQL_LOGIN", "sa", "VIEW SERVER STATE", "GRANT"},
			{"otheruser", "SQL_LOGIN", "sa", "CONTROL SERVER", "GRANT"},
			{principalSrvRole, "SERVER_ROLE", "sa", "ALTER ANY LOGIN", "GRANT"},
		},
	})
}

func newLoginDetailsBrowser(t *testing.T) (*App, *DetailBrowser) {
	t.Helper()
	sc, _ := newGConn(t, loginDetailsResponses()...)
	return newLoginDetailsBrowserOn(t, sc)
}

func newLoginDetailsBrowserOn(t *testing.T, sc *dbconn.ServerConn) (*App, *DetailBrowser) {
	t.Helper()
	a := newTestApp()
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	t.Cleanup(browser.Close)
	browser.SetBounds(0, 0, 110, 28)
	browser.SetActive(true)
	node := &explorerNode{label: principalUser, data: nodeData{Type: NodeLogin, Name: principalUser, conn: sc}}
	browser.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool {
		return browser.principalPane != nil && browser.principalPane.pages[0].run.Idle()
	}, "login General tab")
	return a, browser
}

func TestLoginDetailsUsesExistingSQLData(t *testing.T) {
	responses := loginDetailsResponses()
	for i := range responses {
		if responses[i].match == "sp.class_desc = 'SERVER'" {
			responses[i].rows = append(responses[i].rows,
				[]driver.Value{principalUser, "SQL_LOGIN", "sa", "VIEW ANY DATABASE", "GRANT_WITH_GRANT_OPTION"})
		}
	}
	sc, inst := newGConn(t, responses...)
	node := &explorerNode{data: nodeData{Name: principalUser, conn: sc}}
	for _, tc := range []struct {
		typ  NodeType
		want []string
	}{
		{NodeLogin, []string{"Login name|appuser", "SID|0x0102", "Default database|master", "SQL Server Authentication"}},
		{NodeLoginServerRoles, []string{"public|Implicit|Public", "app_operators|Direct|User-defined|sa"}},
		{NodeLoginUserMapping, []string{"appdb|appuser|sales|public (implicit), db_datareader"}},
		{NodeLoginPermissions, []string{"CONNECT SQL|sa|DENY", "VIEW SERVER STATE|sa|GRANT", "VIEW ANY DATABASE|sa|GRANT_WITH_GRANT_OPTION"}},
		{NodeLoginStatus, []string{"Login status|Enabled", "Password expired|False", "Last visible login|Unknown (no visible session)"}},
	} {
		node.data.Type = tc.typ
		result := loginDetailsResult(t.Context(), sc, node)
		if result.err != nil || result.uncacheable || len(result.objs) != 0 {
			t.Fatalf("%v: unusable or writable metadata: %+v", tc.typ, result)
		}

		var text string
		for _, row := range result.rows {
			text += strings.Join(row, "|") + "\n"
		}
		for _, want := range tc.want {
			if !strings.Contains(text, want) {
				t.Errorf("%v: missing %q in %s", tc.typ, want, text)
			}
		}
		if tc.typ == NodeLoginPermissions && (strings.Contains(text, "CONTROL SERVER") || strings.Contains(text, "ALTER ANY LOGIN")) {
			t.Fatal("another login's or an inherited role's permission appeared as explicit")
		}
		if tc.typ == NodeLoginServerRoles && strings.Contains(text, "app_readers") {
			t.Fatal("a role owned by a member role appeared as direct membership")
		}
	}
	if len(inst.Statements()) != 0 || len(inst.Reads("FROM   sys.database_permissions")) != 0 {
		t.Fatal("browsing Login Details wrote data or confused server and database permissions")
	}
}

func TestLoginDetailsResolvesCertificateAndKeyMappings(t *testing.T) {
	for _, typ := range []string{"CERTIFICATE_MAPPED_LOGIN", "ASYMMETRIC_KEY_MAPPED_LOGIN"} {
		t.Run(typ, func(t *testing.T) {
			responses := loginDetailsResponses()
			for i := range responses {
				if responses[i].match == "type IN ('S','U','G','E','X','C','K') AND sp.name" {
					responses[i].rows[0][2] = typ
				}
			}
			responses = append(responses, fakeResponse{match: "master.sys.certificates", cols: 1,
				rows: [][]driver.Value{{"signing_identity"}}})
			sc, _ := newGConn(t, responses...)
			result := loginDetailsResult(t.Context(), sc, &explorerNode{data: nodeData{Type: NodeLogin, Name: principalUser}})
			if result.err != nil || result.uncacheable || !slices.ContainsFunc(result.rows, func(row []string) bool {
				return row[0] == "Mapped object" && row[1] == "signing_identity"
			}) {
				t.Fatalf("certificate/key mapping not resolved: %+v", result)
			}
		})
	}
}

func TestLoginDetailsMissingLoginDoesNotInventMetadata(t *testing.T) {
	sc, _ := newGConn(t, append([]fakeResponse{{
		match: "type IN ('S','U','G','E','X','C','K') AND sp.name", cols: 10,
	}}, loginDetailsResponses()...)...)
	for _, typ := range []NodeType{NodeLogin, NodeLoginServerRoles, NodeLoginUserMapping, NodeLoginPermissions, NodeLoginStatus} {
		result := loginDetailsResult(t.Context(), sc, &explorerNode{data: nodeData{Type: typ, Name: principalUser}})
		if result.err == nil || !result.uncacheable || len(result.rows) != 0 {
			t.Fatalf("%v: missing login became an empty/implicit/healthy result: %+v", typ, result)
		}
	}
}

func TestLoginDetailsRespectsServerCollation(t *testing.T) {
	for _, collation := range []string{"SQL_Latin1_General_CP1_CI_AS", "Latin1_General_CS_AS"} {
		t.Run(collation, func(t *testing.T) {
			responses := loginDetailsResponses()
			for i := range responses {
				switch responses[i].match {
				case "FROM sys.server_principals r":
					responses[i].rows[0][4] = jsonNames("APPUSER")
				case "sp.class_desc = 'SERVER'":
					responses[i].rows[0][0] = "APPUSER"
				}
			}
			sc, _ := newGConnWith(t, func(info *gosmotest.Info) { info.Collation = collation }, responses...)
			for _, typ := range []NodeType{NodeLoginServerRoles, NodeLoginPermissions} {
				result := loginDetailsResult(t.Context(), sc, &explorerNode{data: nodeData{Type: typ, Name: principalUser}})
				if result.err != nil || result.uncacheable {
					t.Fatalf("unusable result: %+v", result)
				}
				want := 2
				if collation == "Latin1_General_CS_AS" {
					want = 1
				}
				if len(result.rows) != want {
					t.Errorf("%v: got %v, want %d rows under %s", typ, result.rows, want, collation)
				}
			}
		})
	}
}

func TestLoginDetailsNonSQLPasswordStatusIsNotApplicable(t *testing.T) {
	for _, typ := range []string{"WINDOWS_LOGIN", "WINDOWS_GROUP", "EXTERNAL_LOGIN", "EXTERNAL_GROUP", "CERTIFICATE_MAPPED_LOGIN", "ASYMMETRIC_KEY_MAPPED_LOGIN"} {
		t.Run(typ, func(t *testing.T) {
			responses := loginDetailsResponses()
			for i := range responses {
				if responses[i].match == "type IN ('S','U','G','E','X','C','K') AND sp.name" {
					responses[i].rows[0][2] = typ
				}
			}
			sc, _ := newGConn(t, responses...)
			result := loginDetailsResult(t.Context(), sc, &explorerNode{data: nodeData{Type: NodeLoginStatus, Name: principalUser}})
			if result.err != nil || result.uncacheable {
				t.Fatalf("unusable status: %+v", result)
			}
			for _, label := range []string{"Is locked out", "Password expired", "Must change password",
				"Password policy checked", "Password expiration checked", "Last password set", "Failed login count", "Last failed login"} {
				if !slices.ContainsFunc(result.rows, func(row []string) bool { return row[0] == label && row[1] == "N/A" }) {
					t.Errorf("%s was presented as SQL password status for %s", label, typ)
				}
			}
		})
	}
}

func TestLoginDetailsFailuresRemainVisibleAndRetryable(t *testing.T) {
	for _, tc := range []struct {
		name, match, retained string
		tab                   int
	}{
		{"certificate mapping", "master.sys.certificates", "Login name", 0},
		{"roles", "FROM sys.server_principals r", "public", 1},
		{"mappings", "EXEC @proc @q", "", 2},
		{"permissions", "sp.class_desc = 'SERVER'", "", 3},
		{"status", "LOGINPROPERTY(@p1, 'IsLocked')", "Login status", 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			responses := loginDetailsResponses()
			if tc.tab == 0 {
				for i := range responses {
					if responses[i].match == "type IN ('S','U','G','E','X','C','K') AND sp.name" {
						responses[i].rows[0][2] = "CERTIFICATE_MAPPED_LOGIN"
					}
				}
			}
			sc, inst := newGConn(t, responses...)
			responses = append([]fakeResponse{{match: tc.match, err: errors.New("metadata denied")}}, responses...)
			inst.Rescript(responses)
			a, browser := newLoginDetailsBrowserOn(t, sc)
			p := browser.principalPane
			p.group.SetActiveIndex(tc.tab)
			page, grid := p.pages[tc.tab], p.group.Grid(tc.tab)
			drainUntil(t, a, page.run.Idle, tc.name)
			rows := principalGridRows(grid)
			if !slices.ContainsFunc(rows, func(row []string) bool {
				return row[0] == "Unavailable" && strings.Contains(row[1], "metadata denied")
			}) {
				t.Fatalf("failure hidden: %v", rows)
			}
			if tc.retained != "" && !slices.ContainsFunc(rows, func(row []string) bool { return row[0] == tc.retained }) {
				t.Fatalf("good rows lost: %v", rows)
			}
			if p.cache[page.currentNode] != nil {
				t.Fatal("failed or partial metadata was cached")
			}
			inst.Rescript(loginDetailsResponses())
			browser.RefreshCurrent(a)
			drainUntil(t, a, page.run.Idle, "metadata recovery")
			rows = principalGridRows(grid)
			if p.cache[page.currentNode] == nil || slices.ContainsFunc(rows, func(row []string) bool {
				return row[0] == "Unavailable"
			}) {
				t.Fatal("refresh did not recover after a metadata failure")
			}
		})
	}
}

func TestLoginDetailsRefreshPreservesCompositeIdentity(t *testing.T) {
	for _, tc := range []struct {
		tab             int
		sibling, target []string
	}{
		{3, []string{"VIEW ANY DATABASE", "sa", "GRANT"}, []string{"VIEW ANY DATABASE", "security_admin", "DENY"}},
		{2, []string{"appdb", "alice", "sales", "public (implicit)"}, []string{"appdb", "bob", "audit", "db_datareader"}},
	} {
		t.Run(loginDetailTabs[tc.tab], func(t *testing.T) {
			a, browser := newLoginDetailsBrowser(t)
			p := browser.principalPane
			p.group.SetActiveIndex(tc.tab)
			page, grid := p.pages[tc.tab], p.group.Grid(tc.tab)
			drainUntil(t, a, page.run.Idle, "metadata")
			cols := grid.Data().Columns
			p.install(tc.tab, &detailResult{cols: cols, rows: [][]string{tc.sibling, tc.target}})
			grid.SetCursorCell(1, 2)
			target := slices.Clone(tc.target)
			if tc.tab == 3 {
				target[2] = "GRANT_WITH_GRANT_OPTION"
			} else {
				target[2], target[3] = "dbo", "public (implicit), db_owner"
			}
			extra := slices.Clone(tc.sibling)
			extra[0] = "another"
			p.install(tc.tab, &detailResult{cols: cols, rows: [][]string{extra, tc.sibling, target}})
			if !slices.Equal(grid.Row(grid.SelectedRow()), target) {
				t.Fatal("refresh selected a sibling after mutable values changed")
			}
			if _, col := grid.CursorCell(); col != 2 {
				t.Fatal("refresh lost the selected metadata column")
			}
		})
	}
}

func TestLoginDetailsPropertiesSavesInvalidateRelatedMetadata(t *testing.T) {
	for _, source := range []NodeType{NodeLogin, NodeServerRole, NodeUser, NodeDatabaseRole, NodeDatabase} {
		t.Run(nodeTypeName(source), func(t *testing.T) {
			for _, captured := range []bool{false, true} {
				a := newTestApp()
				a.detailBrowser = NewDetailBrowser("Details")
				t.Cleanup(a.detailBrowser.Close)
				sc, other := &dbconn.ServerConn{}, &dbconn.ServerConn{}
				d := &PropDialog{app: a, sc: sc}
				if source != NodeLogin && source != NodeServerRole {
					d.database = principalDatabase
				}
				if captured {
					d.detailNode = &explorerNode{data: nodeData{Type: source, Name: principalUser, DBName: d.database, conn: sc}}
				}
				for _, typ := range []NodeType{NodeLogin, NodeLoginServerRoles, NodeLoginUserMapping, NodeLoginPermissions, NodeLoginStatus} {
					for _, conn := range []*dbconn.ServerConn{sc, other} {
						node := &explorerNode{data: nodeData{Type: typ, Name: principalUser, conn: conn}}
						a.detailBrowser.cache[node] = &detailResult{}
						a.detailBrowser.childCache[node] = &detailResult{}
					}
				}
				d.saved()
				for node := range a.detailBrowser.cache {
					if node.data.conn == sc && (d.database == "" || node.data.Type == NodeLoginUserMapping) {
						t.Errorf("%v captured=%v: stale Login Details cache survived", node.data.Type, captured)
					}
				}
				for node := range a.detailBrowser.childCache {
					if node.data.conn == sc && (d.database == "" || node.data.Type == NodeLoginUserMapping) {
						t.Errorf("%v captured=%v: stale embedded cache survived", node.data.Type, captured)
					}
				}
				for _, cache := range []map[*explorerNode]*detailResult{a.detailBrowser.cache, a.detailBrowser.childCache} {
					count := 0
					for node := range cache {
						if node.data.conn == other {
							count++
						}
					}
					if count != 5 {
						t.Fatal("Properties save invalidated another connection")
					}
				}
			}
		})
	}
}

func TestLoginDetailsInvalidatesOnlyAffectedHostedPage(t *testing.T) {
	a, browser := newLoginDetailsBrowser(t)
	p := browser.principalPane
	before := make([]*detailResult, len(p.pages))
	for index, page := range p.pages {
		p.group.SetActiveIndex(index)
		drainUntil(t, a, page.run.Idle, p.group.Labels[index])
		before[index] = p.cache[page.currentNode]
		if !page.ready || before[index] == nil {
			t.Fatal("fixture did not populate every cached page")
		}
	}
	p.group.SetActiveIndex(0)
	source := nodeData{Type: NodeUser, DBName: principalDatabase}
	a.stalePrincipalDetails(&dbconn.ServerConn{}, source)
	for index, page := range p.pages {
		if !page.ready || p.cache[page.currentNode] != before[index] {
			t.Fatal("another connection invalidated this login's hosted pages")
		}
	}
	a.stalePrincipalDetails(resolveConn(browser.currentNode), source)
	if p.group.ActiveIndex() != 0 {
		t.Fatal("an inactive mapping invalidation changed the selected tab")
	}
	for index, page := range p.pages {
		if index == 2 {
			if page.ready || p.cache[page.currentNode] != nil || p.group.Grid(index).Data().Rows.Len() == 0 {
				t.Fatal("inactive mappings were not retired while keeping their readable rows")
			}
		} else if !page.ready || p.cache[page.currentNode] != before[index] {
			t.Fatal("a database user change invalidated unrelated login metadata")
		}
	}
	p.group.SetActiveIndex(2)
	drainUntil(t, a, p.pages[2].run.Idle, "invalidated mappings")
	if !p.pages[2].ready || p.cache[p.pages[2].currentNode] == before[2] {
		t.Fatal("revisiting invalidated mappings did not load fresh metadata")
	}
}

func TestLoginDetailsSupersedesSlowTab(t *testing.T) {
	responses := loginDetailsResponses()
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	for i := range responses {
		if responses[i].match == "FROM sys.server_principals r" {
			responses[i].block = block
		}
	}
	sc, inst := newGConn(t, responses...)
	a, browser := newLoginDetailsBrowserOn(t, sc)
	p := browser.principalPane
	p.group.SetActiveIndex(1)
	drainUntil(t, a, func() bool { return len(inst.Reads("FROM sys.server_principals r")) > 0 }, "blocked membership read")
	p.group.SetActiveIndex(2)
	drainUntil(t, a, p.pages[2].run.Idle, "newer mapping tab")
	if p.pages[2].currentNode.data.Type != NodeLoginUserMapping || p.group.Grid(2).Data().Columns[0] != "Database" {
		t.Fatal("superseded membership read replaced the newer mapping tab")
	}
}

func TestLoginDetailsUsesSharedPrincipalTabs(t *testing.T) {
	a, browser := newLoginDetailsBrowser(t)
	p := browser.principalPane
	wantTabs := []string{"General", "Server Roles", "User Mapping", "Permissions", "Status"}
	if p == nil || browser.objectPane != nil || !slices.Equal(p.group.Labels, wantTabs) {
		t.Fatal("Login Details must use the shared read-only principal tab host")
	}
	for index, label := range wantTabs {
		page, grid := p.pages[index], p.group.Grid(index)
		drainUntil(t, a, page.run.Idle, label)
		if grid.Data().Rows.Len() == 0 || len(browser.selectedRowObjects()) != 0 || p.cache[page.currentNode] == nil {
			t.Fatalf("%s: missing metadata or exposed writable row objects", label)
		}
		if a.statusDetailsPropertyTarget(browser) != browser.currentNode {
			t.Fatal("Properties must target the owning login on every tab")
		}
		browser.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
		if !p.group.ContentFocused() {
			t.Fatal("Enter did not enter the metadata table")
		}
		browser.HandleKey(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
		if p.group.ContentFocused() {
			t.Fatal("Shift+Tab did not return to the tabs")
		}
		browser.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
	}
	drainUntil(t, a, p.pages[0].run.Idle, "wrapped General")
	if p.group.ActiveIndex() != 0 {
		t.Fatal("Ctrl+PgDn did not wrap to General")
	}
	browser.HandleKey(tcell.NewEventKey(tcell.KeyPgUp, "", tcell.ModCtrl))
	drainUntil(t, a, p.pages[4].run.Idle, "Status")
	browser.SetBounds(0, 0, 25, 16)
	if bar := p.group.BarView(); len(bar.Segments()) != 1 || !strings.Contains(bar.Labels[0], "5/5 Status") {
		t.Fatal("narrow panes must retain the active tab and keyboard navigation")
	}
	browser.RefreshCurrent(a)
	drainUntil(t, a, p.pages[4].run.Idle, "login refresh")
	if p.group.ActiveIndex() != 4 || p.group.Grid(4).Data().Rows.Len() == 0 {
		t.Fatal("refresh lost the selected Login Details tab")
	}
}
