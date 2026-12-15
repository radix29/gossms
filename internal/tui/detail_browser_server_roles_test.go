package tui

import (
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo/gosmotest"
	dbconn "github.com/radix29/gossms/internal/db"
)

func serverRoleDetailsResponses() []fakeResponse {
	responses := serverRoleResponses()
	for i := range responses {
		if responses[i].match == "FROM sys.server_principals r" {
			responses[i].rows[0][4] = jsonNames(principalUser, "DOMAIN\\readers", "nested_role")
			responses[i].rows[1][4] = jsonNames(principalSrvRole)
		}
		if responses[i].arg == principalSrvRole {
			responses[i].rows[0][7] = jsonNames(principalUser, "DOMAIN\\readers", "nested_role")
		}
	}
	permissions := serverRolePermissionsResponse()
	permissions.rows = append(permissions.rows,
		[]driver.Value{principalSrvRole, "SERVER_ROLE", "sa", "ALTER ANY LOGIN", "DENY"},
		[]driver.Value{principalSrvRole, "SERVER_ROLE", "delegator", "VIEW ANY DATABASE", "GRANT_WITH_GRANT_OPTION"},
		[]driver.Value{principalUser, "SQL_LOGIN", "sa", "CONTROL SERVER", "GRANT"})
	return append(responses,
		fakeResponse{match: "FROM   sys.server_role_members rm", cols: 2, rows: [][]driver.Value{
			{principalUser, "SQL_LOGIN"}, {"DOMAIN\\readers", "WINDOWS_GROUP"}, {"nested_role", "SERVER_ROLE"},
		}},
		permissions, loginListResponse())
}

func newServerRoleDetailsBrowser(t *testing.T) (*App, *DetailBrowser) {
	t.Helper()
	sc, _ := newGConn(t, serverRoleDetailsResponses()...)
	return newServerRoleDetailsBrowserOn(t, sc)
}

func newServerRoleDetailsBrowserOn(t *testing.T, sc *dbconn.ServerConn) (*App, *DetailBrowser) {
	t.Helper()
	a := newTestApp()
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	t.Cleanup(browser.Close)
	browser.SetBounds(0, 0, 110, 28)
	browser.SetActive(true)
	node := &explorerNode{label: principalSrvRole,
		data: nodeData{Type: NodeServerRole, Name: principalSrvRole, conn: sc}}
	browser.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool {
		return browser.principalPane != nil && browser.principalPane.pages[0].run.Idle()
	}, "server role General")
	return a, browser
}

func TestServerRoleDetailsUsesSharedPrincipalTabs(t *testing.T) {
	a, browser := newServerRoleDetailsBrowser(t)
	p := browser.principalPane
	tabs := []string{"General", "Members", "Member of", "Permissions", "Ownership"}
	if p == nil || browser.objectPane != nil || !slices.Equal(p.group.Labels, tabs) {
		t.Fatal("Server Role Details must use the existing principal tab host")
	}
	for index, label := range tabs {
		page, grid := p.pages[index], p.group.Grid(index)
		drainUntil(t, a, page.run.Idle, label)
		if grid.Data().Rows.Len() == 0 || p.cache[page.currentNode] == nil ||
			len(browser.selectedRowObjects()) != 0 || len(a.detailMenuItems(browser)) != 0 {
			t.Fatalf("%s: metadata missing, unavailable or exposed as writable objects", label)
		}
		if a.statusDetailsPropertyTarget(browser) != browser.currentNode {
			t.Fatal("Properties must target the owning server role on every tab")
		}
		browser.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
		if !p.group.ContentFocused() {
			t.Fatal("Enter did not focus the metadata table")
		}
		browser.HandleKey(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
		if p.group.ContentFocused() {
			t.Fatal("Shift+Tab did not return to the tab strip")
		}
		browser.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
	}
	drainUntil(t, a, p.pages[0].run.Idle, "wrapped General")
	if p.group.ActiveIndex() != 0 {
		t.Fatal("Ctrl+PgDn did not wrap to General")
	}
	browser.HandleKey(tcell.NewEventKey(tcell.KeyPgUp, "", tcell.ModCtrl))
	drainUntil(t, a, p.pages[4].run.Idle, "Ownership")
	browser.SetBounds(0, 0, 25, 16)
	if bar := p.group.BarView(); len(bar.Segments()) != 1 || !strings.Contains(bar.Labels[0], "5/5 Ownership") {
		t.Fatal("narrow pane did not retain active tab and ordinal")
	}
	browser.RefreshCurrent(a)
	drainUntil(t, a, p.pages[4].run.Idle, "server role refresh")
	if p.group.ActiveIndex() != 4 || p.cache[p.pages[4].currentNode] == nil {
		t.Fatal("refresh lost the active server-role tab or usable metadata")
	}
}

func TestServerRoleDetailsUsesExistingSQLData(t *testing.T) {
	sc, inst := newGConn(t, serverRoleDetailsResponses()...)
	for _, tc := range []struct {
		typ  NodeType
		want []string
	}{
		{NodeServerRole, []string{"Role name|app_operators", "Role type|User-defined", "Owner|sa",
			"Principal ID|20", "SID|0x0C", "Visible direct members|3"}},
		{NodeServerRoleMembers, []string{"appuser|SQL_LOGIN|Direct", "DOMAIN\\readers|WINDOWS_GROUP|Direct", "nested_role|SERVER_ROLE|Direct"}},
		{NodeServerRoleMembership, []string{"app_readers|User-defined|app_operators"}},
		{NodeServerRolePermissions, []string{"VIEW ANY DATABASE|sa|GRANT", "ALTER ANY LOGIN|sa|DENY",
			"VIEW ANY DATABASE|delegator|GRANT_WITH_GRANT_OPTION"}},
		{NodeServerRoleOwnership, []string{"Server role|app_readers|app_operators", "Server role|app_writers|app_operators"}},
	} {
		r := serverRoleDetailsResult(t.Context(), sc, &explorerNode{
			data: nodeData{Type: tc.typ, Name: principalSrvRole}})
		if r.err != nil || r.uncacheable || len(r.objs) != 0 {
			t.Fatalf("%v: metadata failed or became writable: %+v", tc.typ, r)
		}
		text := ""
		for _, row := range r.rows {
			text += strings.Join(row, "|") + "\n"
		}
		for _, want := range tc.want {
			if !strings.Contains(text, want) {
				t.Errorf("%v: missing %q in %s", tc.typ, want, text)
			}
		}
		if tc.typ == NodeServerRoleMembership && (len(r.rows) != 1 || strings.Contains(text, "app_writers")) {
			t.Fatal("ownership was confused with direct parent-role membership")
		}
		if tc.typ == NodeServerRolePermissions && strings.Contains(text, "CONTROL SERVER") {
			t.Fatal("another principal's permission appeared as this role's explicit permission")
		}
	}
	if len(inst.Statements()) != 0 || len(inst.Reads("sys.database_permissions")) != 0 {
		t.Fatal("browsing server roles wrote data or queried database permissions")
	}
}

func TestServerRoleDetailsPublicAndFixedRoles(t *testing.T) {
	responses := append([]fakeResponse{{
		match: "\tWHERE r.type = 'R' AND r.name = @p1", arg: publicRoleName, cols: 8,
		rows: [][]driver.Value{{publicRoleName, int64(2), false, "", nil, principalEpoch, principalEpoch, nil}},
	}}, serverRoleDetailsResponses()...)
	sc, inst := newGConn(t, responses...)
	node := &explorerNode{data: nodeData{Type: NodeServerRole, Name: publicRoleName}}
	r := serverRoleDetailsResult(t.Context(), sc, node)
	if r.err != nil || !slices.ContainsFunc(r.rows, func(row []string) bool {
		return row[0] == "Membership" && row[1] == "All logins (implicit)"
	}) || !slices.ContainsFunc(r.rows, func(row []string) bool {
		return row[0] == "Owner" && row[1] == "N/A (not visible)"
	}) {
		t.Fatalf("public or invisible owner was misrepresented: %+v", r)
	}
	node.data.Type = NodeServerRoleMembers
	r = serverRoleDetailsResult(t.Context(), sc, node)
	if r.err != nil || r.uncacheable || len(r.rows) != 2 || len(inst.Reads("SELECT m.name, m.type_desc")) != 0 {
		t.Fatalf("public did not use visible logins: %+v", r)
	}
	for _, row := range r.rows {
		if row[2] != "Implicit" {
			t.Fatalf("public membership was labeled direct: %v", row)
		}
	}
	node.data.Type, node.data.Name = NodeServerRole, "sysadmin"
	r = serverRoleDetailsResult(t.Context(), sc, node)
	if r.err != nil || !slices.ContainsFunc(r.rows, func(row []string) bool {
		return row[0] == "Role type" && row[1] == "Fixed"
	}) {
		t.Fatalf("fixed-role classification lost: %+v", r)
	}
}

func TestServerRoleDetailsMissingRoleDoesNotInventMetadata(t *testing.T) {
	responses := append([]fakeResponse{{
		match: "\tWHERE r.type = 'R' AND r.name = @p1", cols: 8,
	}}, serverRoleDetailsResponses()...)
	sc, _ := newGConn(t, responses...)
	for _, typ := range []NodeType{NodeServerRole, NodeServerRoleMembers, NodeServerRoleMembership,
		NodeServerRolePermissions, NodeServerRoleOwnership} {
		r := serverRoleDetailsResult(t.Context(), sc, &explorerNode{data: nodeData{Type: typ, Name: principalSrvRole}})
		if r.err == nil || !r.uncacheable || len(r.rows) != 0 {
			t.Fatalf("%v: missing role became usable/implicit metadata: %+v", typ, r)
		}
	}
}

func TestServerRoleDetailsRespectsServerCollation(t *testing.T) {
	for _, collation := range []string{"SQL_Latin1_General_CP1_CI_AS", "Latin1_General_CS_AS"} {
		t.Run(collation, func(t *testing.T) {
			responses := serverRoleDetailsResponses()
			for i := range responses {
				switch responses[i].match {
				case "FROM sys.server_principals r":
					responses[i].rows[1][4] = jsonNames(strings.ToUpper(principalSrvRole))
					responses[i].rows[1][3] = strings.ToUpper(principalSrvRole)
					responses[i].rows[2][3] = strings.ToUpper(principalSrvRole)
				case "sp.class_desc = 'SERVER'":
					for _, row := range responses[i].rows[:3] {
						row[0] = strings.ToUpper(principalSrvRole)
					}
				}
			}
			sc, _ := newGConnWith(t, func(info *gosmotest.Info) { info.Collation = collation }, responses...)
			for _, tc := range []struct {
				typ   NodeType
				count int
			}{{NodeServerRoleMembership, 1}, {NodeServerRoleOwnership, 2}, {NodeServerRolePermissions, 3}} {
				want := tc.count
				if collation == "Latin1_General_CS_AS" {
					want = 0
				}
				r := serverRoleDetailsResult(t.Context(), sc, &explorerNode{data: nodeData{Type: tc.typ, Name: principalSrvRole}})
				if r.err != nil || r.uncacheable || len(r.rows) != want {
					t.Fatalf("%v: incorrect matching under %s: %+v", tc.typ, collation, r)
				}
			}
		})
	}
}

func TestServerRoleDetailsFailuresRemainRetryable(t *testing.T) {
	for _, tc := range []struct {
		tab   int
		match string
	}{{1, "FROM   sys.server_role_members rm"}, {2, "FROM sys.server_principals r"},
		{3, "sp.class_desc = 'SERVER'"}, {4, "FROM sys.server_principals r"}} {
		t.Run(serverRoleDetailTabs[tc.tab], func(t *testing.T) {
			responses := serverRoleDetailsResponses()
			for i := range responses {
				if responses[i].match == tc.match {
					responses[i].err = errors.New("metadata denied")
				}
			}
			sc, inst := newGConn(t, responses...)
			a, browser := newServerRoleDetailsBrowserOn(t, sc)
			p := browser.principalPane
			p.group.SetActiveIndex(tc.tab)
			page, grid := p.pages[tc.tab], p.group.Grid(tc.tab)
			drainUntil(t, a, page.run.Idle, "failed metadata")
			node := page.currentNode
			rows := principalGridRows(grid)
			if p.cache[node] != nil || !slices.ContainsFunc(rows, func(row []string) bool {
				return len(row) == len(grid.Data().Columns) && row[0] == "Unavailable" &&
					strings.Contains(row[1], "metadata denied")
			}) {
				t.Fatal("failure was hidden, malformed or cached")
			}
			inst.Rescript(serverRoleDetailsResponses())
			browser.RefreshCurrent(a)
			drainUntil(t, a, page.run.Idle, "metadata recovery")
			rows = principalGridRows(grid)
			if p.cache[node] == nil || len(rows) == 0 ||
				slices.ContainsFunc(rows, func(row []string) bool { return row[0] == "Unavailable" }) {
				t.Fatal("refresh did not recover usable metadata")
			}
		})
	}
}

func TestServerRoleDetailsRefreshPreservesCompositeIdentity(t *testing.T) {
	for _, tc := range []struct {
		tab             int
		sibling, target []string
	}{{3, []string{"VIEW ANY DATABASE", "sa", "GRANT"}, []string{"VIEW ANY DATABASE", "delegator", "DENY"}},
		{4, []string{"Server role", "app_readers", "sa"}, []string{"Server role", "app_writers", "sa"}}} {
		t.Run(serverRoleDetailTabs[tc.tab], func(t *testing.T) {
			a, browser := newServerRoleDetailsBrowser(t)
			p := browser.principalPane
			p.group.SetActiveIndex(tc.tab)
			page, grid := p.pages[tc.tab], p.group.Grid(tc.tab)
			drainUntil(t, a, page.run.Idle, "identity fixture")
			cols := grid.Data().Columns
			p.install(tc.tab, &detailResult{cols: cols, rows: [][]string{tc.sibling, tc.target}})
			grid.SetSelectedRow(1)
			target := slices.Clone(tc.target)
			target[2] = "new_owner"
			extra := []string{"Server role", "extra_role", "sa"}
			if tc.tab == 3 {
				target[2] = "GRANT"
				extra = []string{"VIEW SERVER STATE", "sa", "GRANT"}
			}
			p.install(tc.tab, &detailResult{cols: cols, rows: [][]string{extra, tc.sibling, target}})
			if got := grid.Row(grid.SelectedRow()); !slices.Equal(got, target) {
				t.Fatalf("reload selected a sibling after mutable state/owner changed: %v", got)
			}
		})
	}
}

func TestServerRoleDetailsPropertiesInvalidateOnlyRelatedViews(t *testing.T) {
	for _, captured := range []bool{false, true} {
		a := newTestApp()
		a.detailBrowser = NewDetailBrowser("Details")
		t.Cleanup(a.detailBrowser.Close)
		sc, other := &dbconn.ServerConn{}, &dbconn.ServerConn{}
		d := &PropDialog{app: a, sc: sc}
		if captured {
			d.detailNode = &explorerNode{data: nodeData{Type: NodeServerRole, Name: principalSrvRole, conn: sc}}
		}
		for _, typ := range []NodeType{NodeServerRole, NodeServerRoleMembers, NodeServerRoleMembership,
			NodeServerRolePermissions, NodeServerRoleOwnership, NodeUserPermissions, NodeRolePermissions} {
			for _, conn := range []*dbconn.ServerConn{sc, other} {
				node := &explorerNode{data: nodeData{Type: typ, Name: principalSrvRole, conn: conn}}
				a.detailBrowser.cache[node] = &detailResult{}
				a.detailBrowser.childCache[node] = &detailResult{}
			}
		}
		d.saved()
		for _, cache := range []map[*explorerNode]*detailResult{a.detailBrowser.cache, a.detailBrowser.childCache} {
			if len(cache) != 9 {
				t.Fatalf("captured=%v: did not evict exactly five affected server-role views", captured)
			}
			for node := range cache {
				if node.data.conn == sc && isServerRoleDetailType(node.data.Type) {
					t.Fatal("stale server-role metadata survived Properties save")
				}
			}
		}
	}
	for _, source := range []NodeType{NodeLogin, NodeLogins, NodeServerRole, NodeServerRoles} {
		a := newTestApp()
		a.detailBrowser = NewDetailBrowser("Details")
		t.Cleanup(a.detailBrowser.Close)
		sc, other := &dbconn.ServerConn{}, &dbconn.ServerConn{}
		for _, conn := range []*dbconn.ServerConn{sc, other} {
			node := &explorerNode{data: nodeData{Type: NodeServerRoleMembership, Name: "other_role", conn: conn}}
			a.detailBrowser.cache[node] = &detailResult{}
		}
		a.stalePrincipalDetails(sc, nodeData{Type: source})
		if len(a.detailBrowser.cache) != 1 {
			t.Fatalf("%v: principal write failed to invalidate related server-role metadata", source)
		}
		for node := range a.detailBrowser.cache {
			if node.data.conn != other {
				t.Fatal("principal invalidation targeted the wrong connection")
			}
		}
	}
}

func TestServerRoleDetailsSupersedesSlowTab(t *testing.T) {
	responses := serverRoleDetailsResponses()
	block := make(chan struct{})
	release := sync.OnceFunc(func() { close(block) })
	t.Cleanup(release)
	for i := range responses {
		if responses[i].match == "FROM   sys.server_role_members rm" {
			responses[i].block = block
		}
	}
	sc, inst := newGConn(t, responses...)
	a, browser := newServerRoleDetailsBrowserOn(t, sc)
	p := browser.principalPane
	p.group.SetActiveIndex(1)
	drainUntil(t, a, func() bool { return len(inst.Reads("SELECT m.name, m.type_desc")) > 0 }, "blocked members")
	oldCtx, ok := inst.ReadContext("SELECT m.name, m.type_desc")
	if !ok {
		t.Fatal("fixture did not capture the blocked membership context")
	}
	p.group.SetActiveIndex(3)
	if oldCtx.Err() == nil {
		t.Fatal("switching tabs did not cancel the old membership read")
	}
	drainUntil(t, a, p.pages[3].run.Idle, "newer permissions")
	release()
	settleDetails(a)
	if p.pages[3].currentNode.data.Type != NodeServerRolePermissions || p.group.Grid(3).Data().Columns[0] != "Permission" ||
		p.cache[p.pages[3].currentNode] == nil {
		t.Fatal("superseded membership read replaced the newer Permissions tab")
	}
}

func TestServerRoleDetailsFooterOpensOwnerProperties(t *testing.T) {
	for tab, label := range serverRoleDetailTabs {
		t.Run(label, func(t *testing.T) {
			sc, inst := newGConn(t, serverRoleDetailsResponses()...)
			inst.Rescript(append(serverRoleDetailsResponses(), fakeResponse{
				match: "", err: errors.New("optional Properties metadata unavailable"),
			}))
			a, _ := newStatusTestApp(t, 180, 30)
			a.setScreen(nil)
			browser := a.detailBrowser
			t.Cleanup(browser.Close)
			a.detailBrowser = nil
			addTestConnOf(a, sc)
			root := a.explorer.Selected()
			a.explorer.tree.OnSelect = nil
			node := &explorerNode{label: principalSrvRole,
				data: nodeData{Type: NodeServerRole, Name: principalSrvRole, conn: sc}}
			a.explorer.SetChildren(root, []*explorerNode{node})
			a.explorer.tree.Select(node)
			a.detailBrowser = browser
			a.focusPanels()
			browser.ShowNodeDetails(a, node)
			drainUntil(t, a, func() bool {
				return browser.principalPane != nil && browser.principalPane.pages[0].run.Idle()
			}, "server role General")
			p := browser.principalPane
			p.group.SetActiveIndex(tab)
			drainUntil(t, a, p.pages[tab].run.Idle, label)
			browser.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
			const lookup = "\tWHERE r.type = 'R' AND r.name = @p1"
			before := len(inst.Reads(lookup))
			runStatusTestAction(t, a, "properties")
			dialog := a.propDialog()
			t.Cleanup(dialog.onClose)
			drainUntil(t, a, func() bool { return len(dialog.pageRuns) == 0 }, "server role Properties")
			args := inst.LastReadArgs(lookup)
			if !dialog.Visible() || dialog.sc != sc || dialog.database != "" ||
				len(inst.Reads(lookup)) <= before || len(args) != 1 || args[0] != principalSrvRole {
				t.Fatalf("footer did not open the server-scoped owning role: %v", args)
			}
			if len(inst.Statements()) != 0 {
				t.Fatal("browsing or opening Properties wrote SQL")
			}
		})
	}
}
