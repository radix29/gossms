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
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func roleDetailsNode() *explorerNode {
	return &explorerNode{label: principalRole, data: nodeData{
		Type: NodeDatabaseRole, DBName: principalDatabase, Name: principalRole,
	}}
}

func roleDetailsResponses() []fakeResponse {
	responses := []fakeResponse{
		dbByNameResp(principalDatabase, 5),
		{match: "SELECT m.name, m.type_desc", cols: 2, rows: [][]driver.Value{
			{principalUser, "SQL_USER"}, {"DOMAIN\\readers", "WINDOWS_GROUP"}, {"nested_reader", "DATABASE_ROLE"},
		}},
		{match: "dp.minor_id > 0", cols: 9, rows: [][]driver.Value{
			{principalRole, "DATABASE_ROLE", "dbo", "sales", "Beta", "U", "Secret", "SELECT", "REVOKE"},
		}},
		{match: "FROM   sys.database_permissions dp", cols: 6, rows: [][]driver.Value{
			{"SCHEMA", "SELECT", "GRANT", "sales", "", ""},
			{"OBJECT_OR_COLUMN", "SELECT", "GRANT", "sales", "Alpha", "U"},
			{"OBJECT_OR_COLUMN", "UPDATE", "DENY", "sales", "Beta", "U"},
		}},
		databaseUsersResponse(),
	}
	responses = append(responses, databaseRoleResponses()...)
	for i := range responses {
		if responses[i].match == "FROM   sys.database_principals r" {
			responses[i].rows[1][4] = jsonNames(principalRole)
		}
	}
	return append(responses, databaseSchemaResponses()...)
}

func TestRoleDetailsUsesExistingSQLData(t *testing.T) {
	sc, inst := newGConn(t, roleDetailsResponses()...)
	node := roleDetailsNode()
	node.data.conn = sc
	for _, typ := range []NodeType{NodeDatabaseRole, NodeRoleMembers, NodeRoleMembership, NodeRolePermissions, NodeRoleOwnership} {
		node.data.Type = typ
		got := roleDetailsResult(t.Context(), sc, node)
		if got.err != nil || got.uncacheable || len(got.rows) == 0 || len(got.objs) != 0 {
			t.Fatalf("type %v: unusable or writable result: %+v", typ, got)
		}
		text := ""
		for _, row := range got.rows {
			text += strings.Join(row, "|") + "\n"
		}
		want := map[NodeType][]string{
			NodeDatabaseRole:    {"Role name|app_admin", "Role type|User-defined", "Owner|dbo", "Principal ID|11", "SID|0x0A", "Created|2026"},
			NodeRoleMembers:     {"appuser|SQL_USER|Direct", "DOMAIN\\readers|WINDOWS_GROUP|Direct", "nested_reader|DATABASE_ROLE|Direct"},
			NodeRoleMembership:  {"audit_reader|User-defined|app_admin"},
			NodeRolePermissions: {"sales", "Alpha", "Beta", "DENY", "Secret|SELECT|REVOKE"},
			NodeRoleOwnership:   {"Schema|sales|app_admin", "Schema|archive|app_admin", "Database role|audit_reader|app_admin"},
		}[typ]
		for _, part := range want {
			if !strings.Contains(text, part) {
				t.Errorf("type %v missing %q in %s", typ, part, text)
			}
		}
		if typ == NodeRoleMembership && (strings.Contains(text, "public") || strings.Contains(text, "appuser") || strings.Contains(text, "report_reader")) {
			t.Fatal("members, implicit public or an unrelated role appeared as a parent role")
		}
		if typ == NodeRoleOwnership && strings.Contains(text, "staging") {
			t.Fatal("another principal's schema appeared as role-owned")
		}
	}
	if len(inst.Statements()) != 0 {
		t.Fatal("browsing role details performed a write")
	}
}

func TestRoleDetailsPublicAndFixedRoles(t *testing.T) {
	responses := append([]fakeResponse{
		{match: "WHERE  r.type = 'R' AND r.name = @p1", arg: publicRoleName, cols: 8, rows: [][]driver.Value{
			{publicRoleName, int64(0), false, "dbo", nil, principalEpoch, principalEpoch, nil},
		}},
	}, roleDetailsResponses()...)
	sc, inst := newGConn(t, responses...)
	node := roleDetailsNode()
	node.data.Name = publicRoleName
	general := roleDetailsResult(t.Context(), sc, node)
	if general.err != nil || !slices.ContainsFunc(general.rows, func(row []string) bool {
		return row[0] == "Membership" && strings.Contains(row[1], "implicit")
	}) {
		t.Fatalf("public was described as an ordinary empty role: %+v", general)
	}
	node.data.Type = NodeRoleMembers
	members := roleDetailsResult(t.Context(), sc, node)
	if members.err != nil || len(members.rows) != 3 || len(inst.Reads("SELECT m.name, m.type_desc")) != 0 {
		t.Fatalf("public did not use visible database users for implicit membership: %+v", members)
	}
	for _, row := range members.rows {
		if row[2] != "Implicit" {
			t.Fatalf("public membership labeled explicit: %v", row)
		}
	}
	node.data.Type, node.data.Name = NodeDatabaseRole, "db_owner"
	fixed := roleDetailsResult(t.Context(), sc, node)
	if fixed.err != nil || !slices.ContainsFunc(fixed.rows, func(row []string) bool {
		return row[0] == "Role type" && row[1] == "Fixed"
	}) {
		t.Fatalf("fixed role identity lost: %+v", fixed)
	}
	if !strings.Contains(roleDetailsInfo(node, 3), "Excludes fixed-role and inherited rights") {
		t.Fatal("empty explicit permissions could be mistaken for no built-in rights")
	}
}

func TestRoleDetailsPreservesPartialResults(t *testing.T) {
	for _, tc := range []struct {
		name, match, want string
		kind              NodeType
	}{
		{"column permissions", "dp.minor_id > 0", "GRANT", NodeRolePermissions},
		{"other permissions", "FROM   sys.database_permissions dp", "REVOKE", NodeRolePermissions},
		{"owned roles", "FROM   sys.database_principals r", "Schema|sales", NodeRoleOwnership},
		{"owned schemas", "FROM   sys.schemas s", "Database role|audit_reader", NodeRoleOwnership},
	} {
		t.Run(tc.name, func(t *testing.T) {
			responses := roleDetailsResponses()
			for i := range responses {
				if responses[i].match == tc.match {
					responses[i].err = errors.New("metadata denied")
				}
			}
			sc, _ := newGConn(t, responses...)
			node := roleDetailsNode()
			node.data.Type = tc.kind
			got := roleDetailsResult(t.Context(), sc, node)
			var text string
			for _, row := range got.rows {
				text += strings.Join(row, "|") + "\n"
			}
			if got.err != nil || !got.uncacheable || !strings.Contains(text, tc.want) ||
				!strings.Contains(text, "Unavailable") || !strings.Contains(text, "metadata denied") {
				t.Fatalf("partial results lost, failure hidden or partial data cached: %+v", got)
			}
		})
	}
}

func newRoleDetailsBrowser(t *testing.T) (*App, *DetailBrowser) {
	t.Helper()
	sc, _ := newGConn(t, roleDetailsResponses()...)
	a := newTestApp()
	browser := a.newDetailBrowser()
	a.detailBrowser = browser
	t.Cleanup(browser.Close)
	browser.SetBounds(0, 0, 110, 28)
	browser.SetActive(true)
	node := roleDetailsNode()
	node.data.conn = sc
	browser.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool {
		return browser.principalPane != nil && browser.principalPane.pages[0].run.Idle()
	}, "role General tab")
	return a, browser
}

func TestRoleDetailsFooterPropertiesAlwaysTargetsRole(t *testing.T) {
	for tab, label := range roleDetailTabs {
		for _, focus := range []string{"tabs", "table"} {
			t.Run(label+"/"+focus, func(t *testing.T) {
				sc, inst := newGConn(t, roleDetailsResponses()...)
				responses := append(roleDetailsResponses(), fakeResponse{
					match: "", err: errors.New("optional Properties metadata unavailable"),
				})
				inst.Rescript(responses)
				a, _ := newStatusTestApp(t, 180, 30)
				a.setScreen(nil)
				browser := a.detailBrowser
				t.Cleanup(browser.Close)
				a.detailBrowser = nil
				addTestConnOf(a, sc)
				root := a.explorer.Selected()
				a.explorer.tree.OnSelect = nil
				node := roleDetailsNode()
				node.data.conn = sc
				a.explorer.SetChildren(root, []*explorerNode{node})
				a.explorer.tree.Select(node)
				a.detailBrowser = browser
				a.focusPanels()
				browser.ShowNodeDetails(a, node)
				drainUntil(t, a, func() bool {
					return browser.principalPane != nil && browser.principalPane.pages[0].run.Idle()
				}, "role General tab")
				for range tab {
					browser.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
				}
				p := browser.principalPane
				drainUntil(t, a, p.pages[tab].run.Idle, label)
				if len(principalPageRows(p, tab)) == 0 {
					t.Fatal("fixture did not populate the selected tab")
				}
				if focus == "table" {
					browser.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
					if !p.group.ContentFocused() {
						t.Fatal("Enter did not focus the metadata table")
					}
				}
				if target := a.statusDetailsPropertyTarget(browser); target != node {
					t.Fatalf("Properties targets %v instead of the owner role", target)
				}
				const roleRead = "WHERE  r.type = 'R' AND r.name = @p1"
				before := len(inst.Reads(roleRead))
				runStatusTestAction(t, a, "properties")
				dialog := a.propDialog()
				t.Cleanup(dialog.onClose)
				drainUntil(t, a, func() bool { return len(dialog.pageRuns) == 0 }, "role Properties")
				if !dialog.Visible() || dialog.sc != sc || dialog.database != principalDatabase {
					t.Fatal("footer opened Properties for a different connection or database")
				}
				args := inst.LastReadArgs(roleRead)
				if len(inst.Reads(roleRead)) <= before || len(args) != 1 || args[0] != principalRole {
					t.Fatalf("footer did not load Properties for the owner role: %v", args)
				}
			})
		}
	}
}

func TestRoleDetailsTabsNavigateAndRefresh(t *testing.T) {
	a, browser := newRoleDetailsBrowser(t)
	p := browser.principalPane
	if browser.objectPane != nil || !slices.Equal(p.group.Labels, roleDetailTabs) || p.pages[0].currentNode.data.Type != NodeDatabaseRole {
		t.Fatal("role tabs did not replace the generic details view")
	}
	if len(browser.selectedRowObjects()) != 0 || len(a.detailMenuItems(browser)) != 0 {
		t.Fatal("read-only role views exposed actionable row objects")
	}
	browser.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
	drainUntil(t, a, p.pages[1].run.Idle, "Members")
	if p.pages[1].currentNode.data.Type != NodeRoleMembers || !strings.Contains(p.group.Caption, "Direct") {
		t.Fatal("Ctrl+PgDn did not select Members and its explanation")
	}
	browser.RefreshCurrent(a)
	drainUntil(t, a, p.pages[1].run.Idle, "role refresh")
	if p.group.ActiveIndex() != 1 || p.group.Grid(1).Data().Rows.Len() != 3 {
		t.Fatal("refresh lost the selected role tab or its data")
	}
	browser.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	if !p.group.ContentFocused() || !p.group.Grid(1).Focused() {
		t.Fatal("Enter from tabs did not focus the table")
	}
	browser.HandleKey(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
	if p.group.ContentFocused() {
		t.Fatal("Shift+Tab did not return to the tab strip")
	}
	browser.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", 0))
	drainUntil(t, a, p.pages[4].run.Idle, "Ownership")
	if p.pages[4].currentNode.data.Type != NodeRoleOwnership || p.group.ActiveIndex() != 4 {
		t.Fatal("End did not select the last tab")
	}
	browser.SetBounds(0, 0, 25, 16)
	bar := p.group.BarView()
	if len(bar.Segments()) != 1 || !strings.Contains(bar.Labels[0], "5/5 Ownership") {
		t.Fatal("narrow tab strip lost the active tab")
	}
	browser.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
	drainUntil(t, a, p.pages[0].run.Idle, "wrapped General")
	if p.group.ActiveIndex() != 0 {
		t.Fatal("narrow tab strip lost keyboard navigation")
	}
	browser.HandleKey(tcell.NewEventKey(tcell.KeyPgUp, "", tcell.ModCtrl))
	drainUntil(t, a, p.pages[4].run.Idle, "wrapped Ownership")
	if p.group.ActiveIndex() != 4 {
		t.Fatal("Ctrl+PgUp did not wrap to the last tab")
	}
}

func TestPrincipalDetailsRetainsHostedPages(t *testing.T) {
	for _, tc := range []struct {
		name       string
		new        func(*testing.T) (*App, *DetailBrowser)
		properties []int
	}{
		{"user", newUserDetailsReviewBrowser, []int{0}},
		{"login", newLoginDetailsBrowser, []int{0, 4}},
		{"database role", newRoleDetailsBrowser, []int{0}},
		{"server role", newServerRoleDetailsBrowser, []int{0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, browser := tc.new(t)
			p := browser.principalPane
			if p == nil || browser.objectPane != nil {
				t.Fatal("principal still uses a selector and embedded browser instead of hosted grids")
			}
			children := make([]controls.TabContent, len(p.pages))
			for index, page := range p.pages {
				p.group.SetActiveIndex(index)
				drainUntil(t, a, page.run.Idle, p.group.Labels[index])
				grid := p.group.Grid(index)
				if len(principalPageRows(p, index)) == 0 {
					t.Fatal("selected page has no properties or table rows")
				}
				if slices.Contains(tc.properties, index) {
					if page.form == nil || grid != nil || p.group.ActiveContent() != page.form {
						t.Fatal("property page is not the actual form or retained a hidden grid")
					}
				} else {
					if grid == nil || page.form != nil || grid != p.group.ActiveContent() {
						t.Fatal("list page is not the directly hosted grid")
					}
					grid.SetCursorCell(0, 0)
					grid.SetColumnWidth(0, 31+index)
				}
				children[index] = p.group.ActiveContent()
			}
			for index := range p.pages {
				p.group.SetActiveIndex(index)
				grid := p.group.Grid(index)
				if p.group.ActiveContent() != children[index] || !p.pages[index].ready ||
					grid != nil && grid.ColumnWidthOverrides()[0] != 31+index {
					t.Fatal("revisiting a ready page rebuilt its child, lost state or restarted loading")
				}
			}
		})
	}
}

func TestPrincipalDetailsKeepsEmbeddedLoadsFlat(t *testing.T) {
	for _, tc := range []struct {
		name string
		new  func(*testing.T) (*App, *DetailBrowser)
	}{
		{"user", newUserDetailsReviewBrowser},
		{"login", newLoginDetailsBrowser},
		{"database role", newRoleDetailsBrowser},
		{"server role", newServerRoleDetailsBrowser},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, browser := tc.new(t)
			for _, mode := range []struct {
				embedded bool
				index    int
			}{{true, 0}, {true, 1}, {false, 1}} {
				child := a.newDetailBrowser()
				child.setEmbedded(mode.embedded)
				t.Cleanup(child.Close)
				child.SetBounds(0, 0, 100, 24)
				node := browser.principalPane.pages[mode.index].currentNode
				child.ShowNodeDetails(a, node)
				drainUntil(t, a, child.run.Idle, "embedded principal metadata")
				if child.principalPane != nil || child.objectPane != nil || len(child.base.rows) == 0 ||
					child.currentNode != node || len(child.selectedRowObjects()) != 0 {
					t.Fatal("shared loader changed the flat embedded/read-only contract")
				}
			}
		})
	}
}

func principalGridRows(grid *controls.DataGrid) [][]string {
	source := grid.Data().Rows
	rows := make([][]string, source.Len())
	for i := range rows {
		rows[i] = source.Row(i)
	}
	return rows
}

func principalPageRows(p *principalDetailPane, index int) [][]string {
	if form := p.pages[index].form; form != nil {
		var rows [][]string
		for _, row := range form.Rows() {
			if property, ok := row.(*propsheet.StaticRow); ok {
				rows = append(rows, []string{property.Label(), property.CopyText()})
			}
		}
		return rows
	}
	return principalGridRows(p.group.Grid(index))
}

func principalChromeFixture(browser *DetailBrowser) (*controls.TabGroup, controls.TabContent, func(tcell.Screen), func() bool) {
	p := browser.principalPane
	browser.syncPrincipalPane()
	return p.group.TabGroup, p.group.ActiveContent(), func(s tcell.Screen) {
		clip := core.NewClipScreen(s)
		clip.SetClip(browser.bodyRect())
		p.group.DrawContent(clip)
	}, p.pages[p.group.ActiveIndex()].run.Idle
}

func TestPrincipalDetailsTabsShareMonitorChrome(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	for _, tc := range []struct {
		name string
		new  func(*testing.T) (*App, *DetailBrowser)
	}{
		{"role", newRoleDetailsBrowser},
		{"user", newUserDetailsReviewBrowser},
		{"login", newLoginDetailsBrowser},
		{"server role", newServerRoleDetailsBrowser},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, browser := tc.new(t)
			monitors := []*ActivityMonitor{newFabricActivityMonitor(t), newTestActivityMonitor(110, 28)}
			for _, am := range monitors {
				t.Cleanup(am.Close)
			}
			for _, palette := range []theme.Palette{theme.Default, theme.Light, theme.MC, theme.MCRetro, theme.Classic, theme.Norton} {
				theme.SetPalette(palette)
				for _, width := range []int{25, 110} {
					for _, height := range []int{2, 3, 7, 9, 10, 28} {
						browser.SetBounds(3, 2, width, height)
						group, grid, draw, _ := principalChromeFixture(browser)
						body := browser.bodyRect()
						c := core.NewBuffer(width+6, height+4)
						c.Fill('!', theme.StylePanel())
						draw(c)
						bar := group.BarView()
						wantTabY := body.Y
						if body.H > 1 {
							wantTabY++
						}
						if bar.Bounds().Y != wantTabY {
							t.Fatal("tabs must follow the spacer when both rows fit")
						}
						for i, segments := range bar.Segments() {
							_, got, _ := c.Get(segments[0].X, wantTabY)
							for _, am := range monitors {
								want := am.tabBar().BarView().BarStyle
								if i == bar.Active {
									want = theme.StyleTitleActive()
									if palette.TabGroupAsTabBar {
										want = theme.StyleTabBarActive()
									}
								}
								if got != want {
									t.Fatalf("%dx%d tab %d Fabric=%v: style %v, want monitor style %v",
										width, height, i, am.conn.IsFabricDW(), got, want)
								}
							}
						}
						for i := range min(2, max(body.H-6, 0)) {
							for x := body.X; x < body.Right(); x++ {
								if _, style, _ := c.Get(x, body.Y+2+i); style != theme.StyleMenuDim() {
									t.Fatalf("%dx%d: summary background does not span row %d at column %d", width, height, i+1, x)
								}
							}
						}
						if body.H > 1 {
							for x := body.X; x < body.Right(); x++ {
								text, style, _ := c.Get(x, body.Y)
								if text != " " || style != theme.StyleTabGroupBar() {
									t.Fatalf("%dx%d: separator at %d must be blank and match inactive tabs", width, height, x)
								}
							}
						}
						for y := range height + 4 {
							for x := range width + 6 {
								if !body.Contains(x, y) {
									if text, _, _ := c.Get(x, y); text != "!" {
										t.Fatalf("%dx%d: painted outside body at %d,%d", width, height, x, y)
									}
								}
							}
						}
						if height == 28 {
							if !strings.HasPrefix(c.Rows()[body.Y+2][body.X:], strings.Fields(group.Caption)[0]) {
								t.Fatal("scope explanation must follow the separator")
							}
							if grid.Bounds().Y <= body.Y+2 || grid.Bounds().Bottom() != body.Bottom() {
								t.Fatal("metadata table overlaps the tab chrome or loses the bottom row")
							}
						}
					}
				}
			}
		})
	}
}

func TestPrincipalDetailsHeaderAndTabsSharePanelFocus(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	for name, create := range map[string]func(*testing.T) (*App, *DetailBrowser){
		"user": newUserDetailsReviewBrowser, "login": newLoginDetailsBrowser,
		"database role": newRoleDetailsBrowser, "server role": newServerRoleDetailsBrowser,
	} {
		t.Run(name, func(t *testing.T) {
			_, browser := create(t)
			for _, palette := range []theme.Palette{theme.Default, theme.Light, theme.MC, theme.MCRetro, theme.Classic, theme.Norton} {
				theme.SetPalette(palette)
				for _, focused := range []bool{false, true, false} {
					browser.SetActive(focused)
					for _, width := range []int{110, 25} {
						browser.SetBounds(3, 2, width, 28)
						screen := core.NewBuffer(width+6, 32)
						browser.DrawContent(screen)
						group := browser.principalPane.group
						if len(principalPageRows(browser.principalPane, 0)) == 0 {
							t.Fatal("principal focus fixture has no catalog data")
						}
						_, headerStyle, _ := screen.Get(4, 2)
						if headerStyle != theme.StylePanelTitle(focused) {
							t.Fatal("principal header does not follow panel focus")
						}
						want := theme.StyleTitleInactive()
						if focused {
							want = theme.StyleTitleActive()
						}
						if palette.TabGroupAsTabBar {
							want = theme.StyleTabBarActive()
						}
						bar := group.BarView()
						drawn := 0
						for i, segments := range bar.Segments() {
							if i == bar.Active {
								drawn++
								_, style, _ := screen.Get(segments[0].X, bar.Bounds().Y)
								if style != want {
									t.Fatalf("width=%d focused=%v: principal tab differs from its header", width, focused)
								}
							}
						}
						if drawn != 1 {
							t.Fatal("principal selected tab was not rendered")
						}
					}
				}
			}
		})
	}
}

func TestPrincipalDetailsTabSummariesReserveTwoRows(t *testing.T) {
	for _, tc := range []struct {
		name string
		new  func(*testing.T) (*App, *DetailBrowser)
	}{
		{"role", newRoleDetailsBrowser},
		{"user", newUserDetailsReviewBrowser},
		{"login", newLoginDetailsBrowser},
		{"server role", newServerRoleDetailsBrowser},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, browser := tc.new(t)
			group, _, _, _ := principalChromeFixture(browser)
			for tab, name := range group.Labels {
				t.Run(name, func(t *testing.T) {
					browser.principalPane.group.SetActiveIndex(tab)
					_, _, _, idle := principalChromeFixture(browser)
					drainUntil(t, a, idle, name)
					group, _, _, _ := principalChromeFixture(browser)
					if n := core.DisplayWidth(strings.ReplaceAll(group.Caption, "\n", " ")); n < 110 || n > 140 {
						t.Fatalf("summary length %d is outside 125 +/-15 characters", n)
					}
					for _, width := range []int{110, 70, 25} {
						browser.SetBounds(0, 0, width, 28)
						body := browser.bodyRect()
						group, grid, draw, _ := principalChromeFixture(browser)
						if grid.Bounds().Y != body.Y+4 || grid.Bounds().Bottom() != body.Bottom() {
							t.Fatalf("width %d: metadata starts at %d, want %d after two summary rows",
								width, grid.Bounds().Y, body.Y+4)
						}
						c := core.NewBuffer(width, 28)
						draw(c)
						if width != 25 {
							lines := strings.Split(group.Caption, "\n")
							if len(lines) != 2 {
								t.Fatal("a full-width summary must contain two concise lines")
							}
							for i, line := range lines {
								if !strings.HasPrefix(c.Rows()[body.Y+2+i][body.X:], line) {
									t.Fatalf("summary line %d was clipped at full width: %q", i+1, line)
								}
							}
						} else {
							text, _, _ := c.Get(body.Right()-1, body.Y+3)
							if text != "\u2026" {
								t.Fatal("a narrow summary must indicate omitted text on its second line")
							}
						}
					}
				})
			}
			p := browser.principalPane
			p.group.SetPageText(p.group.ActiveIndex(), "Loading...")
			browser.SetBounds(0, 0, 110, 28)
			body := browser.bodyRect()
			c := core.NewBuffer(110, 28)
			_, _, draw, _ := principalChromeFixture(browser)
			draw(c)
			for x := body.X; x < body.Right(); x++ {
				text, style, _ := c.Get(x, body.Y+3)
				if text != " " || style != theme.StyleMenuDim() {
					t.Fatalf("blank second summary row is not filled at column %d", x)
				}
			}
		})
	}
}

func TestPrincipalDetailsSummaryTruncatesOnResize(t *testing.T) {
	_, browser := newRoleDetailsBrowser(t)
	p := browser.principalPane
	p.group.SetPageText(0, "Alpha beta gamma delta.\nWide \u754c text stays intact.")
	for _, tc := range []struct {
		width, height int
		want          []string
	}{
		{40, 28, []string{"Alpha beta gamma delta.", "Wide \u754c text stays intact."}},
		{12, 28, []string{"Alpha beta", "gamma delta\u2026"}},
		{12, 8, []string{"Alpha beta \u2026"}},
		{12, 7, nil},
		{40, 28, []string{"Alpha beta gamma delta.", "Wide \u754c text stays intact."}},
	} {
		browser.SetBounds(3, 2, tc.width, tc.height)
		body := browser.bodyRect()
		if p.group.ActiveContent().Bounds().Y != body.Y+2+len(tc.want) {
			t.Fatalf("%dx%d: metadata overlaps or leaves unused summary rows", tc.width, tc.height)
		}
		c := core.NewBuffer(tc.width+6, tc.height+4)
		_, _, draw, _ := principalChromeFixture(browser)
		draw(c)
		for i, want := range tc.want {
			got := strings.TrimRight(c.Text(body.X, body.Y+2+i, body.W), " ")
			if got != want {
				t.Fatalf("%dx%d row %d: got %q, want %q", tc.width, tc.height, i+1, got, want)
			}
		}
	}
}

func TestRoleDetailsMousePressOwnsTheGesture(t *testing.T) {
	for _, origin := range []string{"tab", "spacer", "info", "title"} {
		for _, refresh := range []bool{false, true} {
			t.Run(origin+map[bool]string{false: "/tab", true: "/refresh"}[refresh], func(t *testing.T) {
				a, browser := newRoleDetailsBrowser(t)
				p := browser.principalPane
				count := 0
				browser.OnRefresh = func() { count++ }
				browser.DrawContent(tuikittest.NewScreen(110, 28))
				body := browser.bodyRect()
				startX, startY := body.X+1, body.Y
				if origin == "tab" {
					startY = p.group.Rects().Tabs.Y
				} else if origin == "info" {
					startY = body.Y + 2
				} else if origin == "title" {
					startY = browser.frame.Bounds().Y
				}
				bar := p.group.BarView()
				destX, destY := bar.Segments()[1][0].X+1, bar.Bounds().Y
				if refresh {
					r := p.group.Header.ActionRect()
					destX, destY = r.X+1, r.Y
				}
				mouse := func(x, y int, button tcell.ButtonMask) {
					browser.HandleMouse(tcell.NewEventMouse(x, y, button, 0))
				}
				mouse(startX, startY, tcell.Button1)
				mouse(destX, destY, tcell.Button1)
				mouse(destX, destY, tcell.ButtonNone)
				drainUntil(t, a, p.pages[p.group.ActiveIndex()].run.Idle, "held press")
				if p.group.ActiveIndex() != 0 || count != 0 {
					t.Fatal("a held tab/inert press activated its destination")
				}
				mouse(destX, destY, tcell.Button1)
				mouse(destX, destY, tcell.ButtonNone)
				drainUntil(t, a, p.pages[p.group.ActiveIndex()].run.Idle, "fresh action")
				if refresh && count != 1 || !refresh && p.group.ActiveIndex() != 1 {
					t.Fatal("a subsequent fresh press did not activate its target")
				}
			})
		}
	}
}

func TestRoleDetailsRefreshKeepsDistinctRows(t *testing.T) {
	for _, tab := range []int{3, 4} {
		for _, sorted := range []bool{false, true} {
			t.Run(roleDetailTabs[tab]+map[bool]string{false: "", true: "/sorted"}[sorted], func(t *testing.T) {
				a, browser := newRoleDetailsBrowser(t)
				p := browser.principalPane
				p.group.SetActiveIndex(tab)
				page, grid := p.pages[tab], p.group.Grid(tab)
				drainUntil(t, a, page.run.Idle, "selected tab")
				if sorted {
					grid.SortByColumn(1)
					grid.SortByColumn(1)
				}
				target := "sales"
				if tab == 3 {
					target = "Beta"
				}
				for i := range grid.Data().Rows.Len() {
					row := grid.Row(i)
					if strings.Contains(row[1], target) {
						grid.SetSelectedRow(i)
						break
					}
				}
				want := strings.Join(grid.Row(grid.SelectedRow()), "|")
				browser.RefreshCurrent(a)
				drainUntil(t, a, page.run.Idle, "refresh")
				if got := strings.Join(grid.Row(grid.SelectedRow()), "|"); got != want {
					t.Errorf("refresh selected %q, want %q", got, want)
				}
				if len(browser.selectedRowObjects()) != 0 || len(a.detailMenuItems(browser)) != 0 {
					t.Fatal("row identity enabled object actions on read-only data")
				}
			})
		}
	}
}

func TestRoleDetailsPermissionStateChangeKeepsLogicalRow(t *testing.T) {
	a, browser := newRoleDetailsBrowser(t)
	p := browser.principalPane
	p.group.SetActiveIndex(3)
	page, grid := p.pages[3], p.group.Grid(3)
	drainUntil(t, a, page.run.Idle, "permission rows")
	grid.SetSelectedRow(2)
	alpha := slices.Clone(grid.Row(1))
	beta := slices.Clone(grid.Row(2))
	beta[4] = "GRANT"
	p.install(3, &detailResult{cols: grid.Data().Columns, rows: [][]string{beta, alpha}})
	if got := strings.Join(grid.Row(grid.SelectedRow()), "|"); got != strings.Join(beta, "|") {
		t.Errorf("a reordered permission with a changed state lost selection: %q", got)
	}
}

func TestRoleDetailsPermissionRefreshKeepsSiblingRows(t *testing.T) {
	for _, tc := range []struct {
		name            string
		sibling, target []string
	}{
		{"permissions on one object",
			[]string{"TABLE", "[sales].[Orders]", "", "SELECT", "GRANT"},
			[]string{"TABLE", "[sales].[Orders]", "", "UPDATE", "DENY"}},
		{"columns on one object",
			[]string{"COLUMN", "[sales].[Orders]", "Public", "SELECT", "GRANT"},
			[]string{"COLUMN", "[sales].[Orders]", "Secret", "SELECT", "DENY"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, browser := newRoleDetailsBrowser(t)
			p := browser.principalPane
			p.group.SetActiveIndex(3)
			page, grid := p.pages[3], p.group.Grid(3)
			drainUntil(t, a, page.run.Idle, "permission rows")
			cols := grid.Data().Columns
			p.install(3, &detailResult{cols: cols, rows: [][]string{tc.sibling, tc.target}})
			grid.SetSelectedRow(1)
			target := slices.Clone(tc.target)
			target[4] = "GRANT"
			p.install(3, &detailResult{cols: cols, rows: [][]string{
				{"SCHEMA", "[sales]", "", "SELECT", "GRANT"}, tc.sibling, target,
			}})
			if got := grid.Row(grid.SelectedRow()); !slices.Equal(got, target) {
				t.Errorf("refresh selected sibling %v instead of logical permission %v", got, target)
			}
		})
	}
}

func TestRoleDetailsInvalidatesRelatedSecurityChanges(t *testing.T) {
	for _, source := range []NodeType{NodeUser, NodeLogin, NodeDatabaseRole, NodeSchema, NodeSchemas, NodeApplicationRole} {
		match := principalDetailDependents(nodeData{Type: source, DBName: principalDatabase})
		for _, section := range []NodeType{NodeDatabaseRole, NodeRoleMembers, NodeRoleMembership, NodeRolePermissions, NodeRoleOwnership} {
			if !match(nodeData{Type: section, DBName: principalDatabase}) {
				t.Errorf("%v failed to invalidate role section %v", source, section)
			}
			if source != NodeLogin && match(nodeData{Type: section, DBName: "another_db"}) {
				t.Errorf("%v invalidated another database", source)
			}
		}
	}
}

func TestRoleDetailsPermissionsInvalidatedAfterPropertiesSave(t *testing.T) {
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
				{data: nodeData{Type: NodeRolePermissions, DBName: principalDatabase, Name: "readers", conn: sc}},
				{data: nodeData{Type: NodeRolePermissions, DBName: principalDatabase, Name: "writers", conn: sc}},
				{data: nodeData{Type: NodeRolePermissions, DBName: "another_db", Name: "readers", conn: sc}},
				{data: nodeData{Type: NodeRolePermissions, DBName: principalDatabase, Name: "readers", conn: otherConn}},
				{data: nodeData{Type: NodeRoleOwnership, DBName: principalDatabase, Name: "readers", conn: sc}},
			}
			for _, n := range nodes {
				a.detailBrowser.cache[n] = &detailResult{}
				a.detailBrowser.childCache[n] = &detailResult{}
			}
			d.saved()
			for i, n := range nodes {
				_, cached := a.detailBrowser.cache[n]
				_, childCached := a.detailBrowser.childCache[n]
				if wantCached := i >= 2; cached != wantCached || childCached != wantCached {
					t.Errorf("node %d cached=%v childCached=%v, want %v", i, cached, childCached, wantCached)
				}
			}
		})
	}
}

func TestRoleDetailsBatchDeleteInvalidationFollowsWrites(t *testing.T) {
	for _, kind := range []NodeType{NodeSchema, NodeTable} {
		for _, outcome := range []string{"success", "partial", "cancelled", "first failure"} {
			t.Run(kindOf(kind).name+"/"+outcome, func(t *testing.T) {
				a := newTestApp()
				a.detailBrowser = NewDetailBrowser("Details")
				prefix := "DROP SCHEMA ["
				if kind == NodeTable {
					prefix = "DROP TABLE [sales].["
				}
				var responses []fakeResponse
				switch outcome {
				case "partial", "first failure":
					name := "Beta"
					if outcome == "first failure" {
						name = "Alpha"
					}
					responses = append(responses, fakeResponse{match: prefix + name + "]", err: errors.New("delete denied")})
				case "cancelled":
					hold := make(chan struct{})
					defer close(hold)
					responses = append(responses, fakeResponse{match: prefix + "Beta]", blockExec: hold})
				}
				sc, inst := newGConn(t, responses...)
				otherConn := &dbconn.ServerConn{}
				nodes := []*explorerNode{
					{data: nodeData{Type: NodeRoleOwnership, DBName: principalDatabase, Name: principalRole, conn: sc}},
					{data: nodeData{Type: NodeRolePermissions, DBName: principalDatabase, Name: principalRole, conn: sc}},
					{data: nodeData{Type: NodeRoleOwnership, DBName: "another_db", Name: principalRole, conn: sc}},
					{data: nodeData{Type: NodeRolePermissions, DBName: principalDatabase, Name: principalRole, conn: otherConn}},
				}
				for _, n := range nodes {
					a.detailBrowser.cache[n] = &detailResult{}
					a.detailBrowser.childCache[n] = &detailResult{}
				}
				objs := []nodeData{
					{Type: kind, DBName: principalDatabase, Schema: "sales", Name: "Alpha", conn: sc},
					{Type: kind, DBName: principalDatabase, Schema: "sales", Name: "Beta", conn: sc},
				}
				op := objectOpFor(kind)
				a.runDeletes(sc, objs, []*objectOp{op, op}, false, func() {})
				if outcome == "cancelled" {
					waitForStatement(t, inst, prefix+"Beta]")
					a.progressDialog().HandleKey(escapeKey())
				}
				drainUntil(t, a, func() bool { return !a.progressDialog().Running() }, "batch delete completion")
				for i, n := range nodes {
					wantCached := i >= 2 || outcome == "first failure" || kind == NodeTable && i == 0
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
}

func TestRoleDetailsCreatePermissionsInvalidationFollowsWrites(t *testing.T) {
	for _, kind := range []NodeType{NodeSequences, NodeSynonyms} {
		for _, outcome := range []string{"success", "partial failure", "cancelled", "first failure", "script"} {
			t.Run(nodeKinds[kind].name+"/"+outcome, func(t *testing.T) {
				a := newTestApp()
				a.detailBrowser = NewDetailBrowser("Details")
				sc, otherConn := &dbconn.ServerConn{}, &dbconn.ServerConn{}
				d := &NewNewSequenceDialog(a).dbFolderDialog
				if kind == NodeSynonyms {
					d = &NewNewSynonymDialog(a).dbFolderDialog
				}
				d.sc, d.dbName = sc, principalDatabase
				d.node = &explorerNode{data: nodeData{Type: kind, DBName: principalDatabase, conn: sc}}
				d.objectName = func() string { return "new_object" }
				nodes := []*explorerNode{
					{data: nodeData{Type: NodeRolePermissions, DBName: principalDatabase, Name: principalRole, conn: sc}},
					{data: nodeData{Type: NodeRolePermissions, DBName: "another_db", Name: principalRole, conn: sc}},
					{data: nodeData{Type: NodeRolePermissions, DBName: principalDatabase, Name: principalRole, conn: otherConn}},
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
