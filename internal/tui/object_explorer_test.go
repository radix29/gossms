package tui

import (
	"database/sql/driver"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func TestExplorerConnectedBranchesAppearance(t *testing.T) {
	for _, color := range config.AllColorThemes() {
		for _, style := range config.AllIconStyles() {
			t.Run(fmt.Sprintf("%v/%v", color, style), func(t *testing.T) {
				st := newSelectionTree(t)
				a := st.a
				a.cfg.Theme, a.cfg.IconStyle = color, style
				mc := color == config.ThemeMC || color == config.ThemeMCRetro || color == config.ThemeNorton
				wantRoot := "testsrv"
				if mc {
					wantRoot = "/ testsrv"
				}
				if row := a.explorer.row(st.root, 0); row.Label != wantRoot {
					t.Fatalf("unsaved root label = %q, want %q", row.Label, wantRoot)
				}
				a.cfg.AddOrUpdate(st.sc.Opts)
				if err := a.cfg.SetProfile(st.sc.Opts.GeneratedName(), "Daily", config.AllowRead); err != nil {
					t.Fatal(err)
				}
				st.logins.data.Filter = nameFilter("a")
				a.explorer.tree.Load = func(*explorerNode) { t.Fatal("appearance started a load") }
				id := st.root.ID()
				a.explorer.rebuild()
				s := tuikittest.NewScreen(40, 30)
				a.explorer.Draw(s)
				for _, c := range []struct {
					node  *explorerNode
					depth int
				}{{st.root, 0}, {st.security, 1}, {st.logins, 2}, {st.alice, 3}} {
					n := c.node
					label := n.label
					if n == st.root {
						label = "Daily (" + label + ")"
					}
					if n == st.logins {
						label += " (filtered)"
					}
					hasKids := hasChildren(n.data.Type)
					if mc && n == st.root {
						label = "/ " + label
					} else if mc && ((style == config.IconStyleSymbols && isContainerNode(n.data.Type)) ||
						(style == config.IconStylePortable && hasKids)) {
						label = "/" + label
					}
					row := a.explorer.row(n, c.depth)
					if row.Label != label {
						t.Fatalf("projected label = %q, want %q", row.Label, label)
					}
					icon := nodeIcon(n.data, style, n.Expanded)
					if mc && (n == st.root || style == config.IconStyleNone || style == config.IconStylePortable ||
						(style == config.IconStyleSymbols && isContainerNode(n.data.Type))) {
						icon = 0
					}
					if row.Icon != icon || row.IconText != nodeIconText(icon, style) {
						t.Fatalf("wrong icon projection: %+v", row)
					}
					x := 2 + c.depth*2 + 4
					if mc {
						x = 2 + c.depth*3
					}
					if c.depth == 0 {
						x--
					}
					if row.IconText != "" {
						x += core.DisplayWidth(row.IconText) + 1
					} else if icon != 0 {
						x += core.RuneWidth(icon) + 1
					}
					gx, gy, found := s.Find(label)
					if !found || gx != x {
						t.Fatalf("label %q at %d, want %d\n%s", label, gx, x, s.Snapshot())
					}
					if c.depth > 0 && (s.RuneAt(1, gy) != ' ' || s.StyleAt(1, gy) != s.StyleAt(x, gy)) {
						t.Fatalf("fixed padding lost its row background\n%s", s.Snapshot())
					}
					if c.depth == 0 && !mc {
						marker := '-'
						markerX := 2
						if got := s.RuneAt(markerX, gy); got != marker {
							t.Fatalf("root marker = %q, want %q\n%s", got, marker, s.Snapshot())
						}
					}
					if mc && c.depth > 0 {
						stem := 2 + (c.depth-1)*3
						if c.depth == 1 {
							rootX, _, rootFound := s.Find(a.explorer.row(st.root, 0).Label)
							if !rootFound {
								t.Fatal("profile root is missing")
							}
							stem = rootX + 1
						}
						if r := s.RuneAt(stem, gy); r != '├' && r != '└' {
							t.Fatalf("connector lost its branch gutter or parent alignment\n%s", s.Snapshot())
						}
					}
				}
				placeholder := a.explorer.tree.Placeholder(st.logins)
				wantIcon := nodeIcon(nodeData{Type: NodeLoading}, style, false)
				if mc && (style == config.IconStyleNone || style == config.IconStylePortable) {
					wantIcon = 0
				}
				if placeholder.Icon != wantIcon || placeholder.IconText != "" {
					t.Fatalf("placeholder icon policy differs: %+v", placeholder)
				}
				if st.root.ID() != id || a.explorer.Selected() != st.root ||
					!st.root.Expanded || !st.security.Expanded || !st.logins.Expanded ||
					st.root.label != "testsrv" || st.logins.label != "Logins" ||
					st.alice.label != "alice" || len(st.selects) != 0 {
					t.Fatal("appearance changed source labels, IDs, expansion or selection")
				}
				if mc {
					st.root.Expanded = false
					a.explorer.rebuild()
					a.explorer.Draw(s)
					x, y, found := s.Find("/ Daily (testsrv)")
					if !found || x != 1 || y != 1 || st.root.label != "testsrv" ||
						st.root.ID() != id || len(st.selects) != 0 {
						t.Fatalf("collapsed root lost its slash-space profile label\n%s", s.Snapshot())
					}
				}
			})
		}
	}
}

func TestExplorerStoppedEventSessionProjection(t *testing.T) {
	for _, color := range config.AllColorThemes() {
		for _, style := range config.AllIconStyles() {
			t.Run(fmt.Sprintf("%v/%v", color, style), func(t *testing.T) {
				a := newTestApp()
				a.cfg.Theme, a.cfg.IconStyle = color, style
				n := &explorerNode{label: "capture", data: nodeData{
					Type: NodeEventSession, Name: "capture", IsEnabled: true,
				}}
				running := a.explorer.row(n, 1)
				n.data.IsEnabled = false
				stopped := a.explorer.row(n, 1)
				wantRunning, wantStopped := "capture", "capture"
				if (color == config.ThemeMC || color == config.ThemeMCRetro || color == config.ThemeNorton) && style == config.IconStylePortable {
					wantRunning, wantStopped = "/capture", "/capture (Stopped)"
				}
				if running.Label != wantRunning || stopped.Label != wantStopped {
					t.Fatalf("running=%q stopped=%q, want %q and %q",
						running.Label, stopped.Label, wantRunning, wantStopped)
				}
				if stopped.Dim || running.HasKids != stopped.HasKids ||
					n.label != "capture" || n.data.Name != "capture" {
					t.Fatal("status projection changed dimming, structure or source names")
				}
				if (color == config.ThemeMC || color == config.ThemeMCRetro || color == config.ThemeNorton) && style == config.IconStyleSymbols &&
					(running.Icon != '✦' || stopped.Icon != '✧') {
					t.Fatal("Symbols lost the running/stopped session glyphs")
				}
			})
		}
	}
}

func TestExplorerMCSymbolsKeepOnlyFixedFoldersSlashed(t *testing.T) {
	for _, color := range []config.ColorTheme{config.ThemeMC, config.ThemeMCRetro} {
		for _, style := range []config.IconStyle{config.IconStyleSymbols, config.IconStylePortable} {
			t.Run(fmt.Sprintf("%v/%v", color, style), func(t *testing.T) {
				st := newSelectionTree(t)
				st.a.cfg.Theme, st.a.cfg.IconStyle = color, style
				for _, c := range []struct {
					label      string
					data       nodeData
					folder     bool
					expandable bool
					symbol     rune
				}{
					{"Databases", nodeData{Type: NodeDatabases}, true, true, 0},
					{"System Databases", nodeData{Type: NodeSystemDatabases}, true, true, 0},
					{"Tables", nodeData{Type: NodeTables}, true, true, 0},
					{"SQL Server Agent", nodeData{Type: NodeAgentJobs}, true, true, 0},
					{"appdb", nodeData{Type: NodeDatabase, DBName: "appdb", conn: st.sc}, false, true, '⛁'},
					{"Orders", nodeData{Type: NodeTable}, false, true, '▦'},
					{"alice", nodeData{Type: NodeLogin}, false, false, '⚿'},
					{"dbo", nodeData{Type: NodeSchemaGroup}, false, true, '▧'},
					{"id", nodeData{Type: NodeColumn, IsPrimaryKey: true}, false, false, '⚿'},
				} {
					n := &explorerNode{label: c.label, data: c.data}
					for _, expanded := range []bool{false, true} {
						n.Expanded = expanded
						row := st.a.explorer.row(n, 1)
						label, icon := c.label, c.symbol
						if style == config.IconStylePortable {
							icon = 0
							if c.expandable {
								label = "/" + label
							}
						} else if c.folder {
							label = "/" + label
						}
						if row.Label != label || row.Icon != icon || row.IconText != "" ||
							row.HasKids != c.expandable || n.label != c.label {
							t.Fatalf("%s expanded=%t: row=%+v, want label=%q icon=%q",
								c.label, expanded, row, label, icon)
						}
					}
				}
			})
		}
	}
}

func TestExplorerThemeRebuildPreservesHorizontalTail(t *testing.T) {
	st := newSelectionTree(t)
	a := st.a
	a.cfg.Theme, a.cfg.IconStyle = config.ThemeMC, config.IconStylePortable
	a.explorer.SetBounds(0, 0, 22, 12)
	parent := st.root
	for depth := 1; depth <= 6; depth++ {
		n := &explorerNode{label: "short", data: nodeData{Type: NodeSecurity, conn: st.sc}}
		if depth == 6 {
			n.label = strings.Repeat("x", 39) + "Z"
			n.data.Type = NodeColumn
		}
		parent.Expanded = true
		a.explorer.SetChildren(parent, []*explorerNode{n})
		parent = n
	}
	s := tuikittest.NewScreen(22, 12)
	for _, color := range []config.ColorTheme{config.ThemeDark, config.ThemeMC} {
		for range 20 {
			a.explorer.HandleMouse(tcell.NewEventMouse(10, 7, tcell.WheelRight, tcell.ModNone))
		}
		a.explorer.Draw(s)
		if s.RuneAt(20, 7) != 'Z' {
			t.Fatalf("fixture did not reach horizontal tail\n%s", s.Snapshot())
		}
		a.cfg.Theme = color
		a.explorer.rebuild()
		a.explorer.Draw(s)
		if s.RuneAt(20, 7) != 'Z' || a.explorer.Selected() != st.root || len(st.selects) != 0 {
			t.Fatalf("theme rebuild discarded tail or changed selection\n%s", s.Snapshot())
		}
	}
}

func TestExplorerSelectionColorsAllModes(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	a := newTestApp()
	qp, _ := hostedSessionPanel(t, a, 0)
	sc := &db.ServerConn{Opts: qp.conn.Opts}
	sc.Opts.Database = "initial"
	addTestConnOf(a, sc)
	root := a.explorer.Selected()
	root.Expanded = true
	master := &explorerNode{label: "master", data: nodeData{Type: NodeDatabase, DBName: "master", conn: sc}}
	sales := &explorerNode{label: "Sales", data: nodeData{Type: NodeDatabase, DBName: "Sales", conn: sc}}
	disabled := testLogin(sc, "disabled")
	disabled.data.LoginDisabled = true
	a.explorer.SetChildren(root, []*explorerNode{master, sales, disabled})
	a.explorer.tree.OnSelect = nil
	a.explorer.SetBounds(0, 0, 55, 12)
	s := tuikittest.NewScreen(55, 12)
	for _, color := range config.AllColorThemes() {
		a.cfg.Theme = color
		applyColorTheme(nil, color)
		for _, icons := range config.AllIconStyles() {
			t.Run(config.ColorThemeName(color)+"/"+config.IconStyleName(icons), func(t *testing.T) {
				a.cfg.IconStyle = icons
				qp.setResult(&query.Result{Database: "master"}, false)
				a.handleEvent(tcell.NewEventInterrupt(nil))
				a.explorer.rebuild()
				check := func(n *explorerNode, current bool) {
					t.Helper()
					a.explorer.Draw(s)
					x, y, found := s.Find(n.label)
					if !found || a.explorer.Selected() != n {
						t.Fatalf("selected node %q is missing or changed", n.label)
					}
					fg, bg := tcell.NewRGBColor(255, 255, 255), tcell.NewRGBColor(0, 122, 204)
					if color == config.ThemeClassic || color == config.ThemeNorton {
						p := theme.Active()
						fg, bg = p.TreeSelectedText, p.TreeSelectedBg
						if current {
							fg, bg = p.TreeCurrentSelectedText, p.TreeCurrentSelectedBg
						}
					} else if current {
						fg, bg = tcell.NewRGBColor(255, 255, 0), tcell.NewRGBColor(0, 114, 191)
					} else if color == config.ThemeMCRetro {
						fg, bg = tcell.NewRGBColor(12, 12, 12), tcell.NewRGBColor(58, 150, 221)
					}
					if !a.explorer.view.Focused() {
						p := theme.Active()
						fg, bg = p.Text, p.PanelBg
						if current {
							fg = p.TreeCurrentText
						} else if n.data.LoginDisabled {
							fg = theme.StyleDisabled().GetForeground()
						}
						if st, ok := theme.StyleTreeInactiveSelected(); ok {
							fg, bg = st.GetForeground(), st.GetBackground()
						}
					}
					for _, col := range []int{x, 52} {
						st := s.StyleAt(col, y)
						// Classic selects the label only: past it the row keeps the panel.
						if col != x && theme.Active().TreeSelectionLabelOnly {
							if st != theme.StylePanel() {
								t.Fatalf("%s at column %d: %v, want the panel ground past the label", n.label, col, st)
							}
							continue
						}
						// The selected database (as last synced) adds bold to its label.
						bold := current || col == x && n == a.explorer.selectedDB
						if st.GetForeground() != fg || st.GetBackground() != bg || st.HasBold() != bold {
							t.Fatalf("%s at column %d: unexpected selected style %v", n.label, col, st)
						}
					}
				}
				for _, focused := range []bool{false, true} {
					a.explorer.Focus(focused)
					for _, n := range []*explorerNode{master, sales, disabled} {
						a.explorer.tree.Select(n)
						check(n, n == master)
					}
				}
				a.explorer.tree.Select(master)
				qp.setResult(&query.Result{Database: "Sales"}, false)
				a.handleEvent(tcell.NewEventInterrupt(nil))
				check(master, false)
				a.explorer.tree.Select(sales)
				check(sales, true)
			})
		}
	}
}

func TestExplorerActiveDatabaseMarker(t *testing.T) {
	a := newTestApp()
	qp, _ := hostedSessionPanel(t, a, 0)
	sc := &db.ServerConn{Opts: qp.conn.Opts}
	sc.Opts.Database = "initial"
	addTestConnOf(a, sc)
	root := a.explorer.Selected()
	root.Expanded = true
	master := &explorerNode{label: "master", data: nodeData{Type: NodeDatabase, DBName: "master", IsSystem: true, conn: sc}}
	sales := &explorerNode{label: "Sales", data: nodeData{Type: NodeDatabase, DBName: "Sales", conn: sc}}
	a.explorer.SetChildren(root, []*explorerNode{master, sales})
	a.explorer.SetBounds(0, 0, 55, 12)
	a.explorer.Focus(true)
	s := tuikittest.NewScreen(55, 12)
	// marked reports whether name's row is drawn in theme.StyleTreeCurrent (bold).
	// The label itself carries no marker.
	title := theme.StyleTreeCurrent()
	marked := func(name string) bool {
		x, y, ok := s.Find(name)
		if !ok {
			t.Fatalf("%s is not drawn:\n%s", name, s.Snapshot())
		}
		st := s.StyleAt(x, y)
		return st.HasBold() && st.GetForeground() == title.GetForeground() && st.GetBackground() == title.GetBackground()
	}

	for _, style := range config.AllIconStyles() {
		a.cfg.IconStyle = style
		a.explorer.rebuild()
		a.explorer.Draw(s)
		if !marked("master") || marked("Sales") {
			t.Fatalf("%s: wrong active marker:\n%s", config.IconStyleName(style), s.Snapshot())
		}
		if s.RowOf("✓") >= 0 {
			t.Fatal("the checkmark is still drawn")
		}
		if master.label != "master" || a.explorer.Selected() != root {
			t.Fatal("marking changed the node's name or selection")
		}
		onSelect := a.explorer.tree.OnSelect
		a.explorer.tree.OnSelect = nil
		a.explorer.tree.Select(master)
		a.explorer.Draw(s)
		x, y, _ := s.Find("master")
		if got, want := s.StyleAt(x, y), theme.StyleTreeCurrentSelected(); !got.HasBold() || got.GetForeground() != want.GetForeground() || got.GetBackground() != want.GetBackground() {
			t.Fatal("the selected current database lost its current selection style")
		}
		a.explorer.tree.Select(root)
		a.explorer.tree.OnSelect = onSelect
	}

	// settle is the event loop's post-step, where the marker follows the
	// active panel, then a frame.
	settle := func() {
		a.handleEvent(tcell.NewEventInterrupt(nil))
		a.explorer.Draw(s)
	}
	qp.setResult(&query.Result{Database: "Sales"}, false)
	// Draw alone changes nothing (docs/ui-rules.md § Mouse): the marker moves
	// in handleEvent, not in a frame.
	a.explorer.Draw(s)
	if !marked("master") || marked("Sales") {
		t.Fatalf("Draw alone moved the marker:\n%s", s.Snapshot())
	}
	settle()
	if !marked("Sales") || marked("master") {
		t.Fatalf("manual USE did not move the marker:\n%s", s.Snapshot())
	}
	a.panels.AddPanel(NewQueryPanel(a, "Disconnected"))
	a.panels.SetActiveIndex(1)
	settle()
	if marked("Sales") || marked("master") {
		t.Fatal("a disconnected active tab left a database marked")
	}
	a.panels.SetActiveIndex(0)
	settle()
	if !marked("Sales") {
		t.Fatal("returning to the connected query tab did not restore its marker")
	}
	hostedSessionPanel(t, a, 0)
	a.panels.SetActiveIndex(2)
	settle()
	if !marked("master") || marked("Sales") {
		t.Fatal("a second connected tab did not show its own database")
	}
	a.panels.SetActiveIndex(0)
	sc.Opts.User = "another-login"
	a.explorer.rebuild()
	a.explorer.Draw(s)
	if marked("Sales") || marked("master") {
		t.Fatal("a different connection identity was marked")
	}
}

// The database the Object Explorer selection is on or inside is drawn bold —
// colours untouched — and so is the active query tab's database (in its
// current style), each on its own server only, following the selection, the
// tab's database and the tab closing. Unfocused with the inactive selection
// hidden (Norton), the bold row is the only sign of the selected database.
func TestExplorerSelectedDatabaseIsBold(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	a := newTestApp()
	qp, _ := hostedSessionPanel(t, a, 0) // in master
	sc1 := addTestConnOf(a, &db.ServerConn{Opts: qp.conn.Opts})
	root1 := a.explorer.Selected()
	sc2 := addTestConn(a, "other")
	root2 := a.explorer.Selected()
	dbNode := func(sc *db.ServerConn, name string) *explorerNode {
		return &explorerNode{label: name, data: nodeData{Type: NodeDatabase, DBName: name, conn: sc}}
	}
	master1, sales1, master2, sales2 := dbNode(sc1, "master"), dbNode(sc1, "Sales"), dbNode(sc2, "master"), dbNode(sc2, "Sales")
	tables1 := &explorerNode{label: "Tables", data: nodeData{Type: NodeTables, DBName: "Sales", conn: sc1}}
	root1.Expanded, root2.Expanded, sales1.Expanded = true, true, true
	a.explorer.SetChildren(root1, []*explorerNode{master1, sales1})
	a.explorer.SetChildren(sales1, []*explorerNode{tables1})
	a.explorer.SetChildren(root2, []*explorerNode{master2, sales2})
	a.explorer.tree.OnSelect = nil
	a.explorer.SetBounds(0, 0, 50, 12)
	s := tuikittest.NewScreen(50, 12)
	// Row order: root1, master1, Sales1, Tables, root2, master2, Sales2.
	rows := []*explorerNode{root1, master1, sales1, tables1, root2, master2, sales2}
	labelAt := func(n *explorerNode) (x, y int) {
		y = 1 + slices.Index(rows, n)
		var line []rune
		for cx := range 50 {
			line = append(line, s.RuneAt(cx, y))
		}
		i := strings.Index(string(line), n.label)
		if i < 0 {
			t.Fatalf("%s not on row %d:\n%s", n.label, y, s.Snapshot())
		}
		return len([]rune(string(line)[:i])), y
	}
	bold := func(n *explorerNode) bool {
		x, y := labelAt(n)
		return s.StyleAt(x, y).HasBold()
	}
	settle := func() {
		a.handleEvent(tcell.NewEventInterrupt(nil))
		a.explorer.Draw(s)
	}
	want := func(step string, marked ...*explorerNode) {
		t.Helper()
		for _, n := range []*explorerNode{master1, sales1, tables1, master2, sales2} {
			if got := bold(n); got != slices.Contains(marked, n) {
				t.Fatalf("%s: %s (%s) bold = %t\n%s", step, n.label, n.data.conn.Opts.Server, got, s.Snapshot())
			}
		}
	}

	for _, color := range config.AllColorThemes() {
		t.Run(config.ColorThemeName(color), func(t *testing.T) {
			a.cfg.Theme = color
			applyColorTheme(nil, color)
			for _, focused := range []bool{false, true} {
				for _, target := range []*explorerNode{sales1, tables1} {
					a.explorer.Focus(focused)
					a.explorer.tree.Select(root2)
					settle()
					// Before the post-event sync the tree is drawn as it was;
					// after it, the selected database's label gains bold and
					// nothing else changes, in any theme.
					a.explorer.tree.Select(target)
					before := tuikittest.NewScreen(50, 12)
					a.explorer.Draw(before)
					settle()
					x, y := labelAt(sales1)
					for cy := range 12 {
						for cx := range 50 {
							b, got := before.StyleAt(cx, cy), s.StyleAt(cx, cy)
							// The label and its icon (two cells and a space) gain bold.
							inLabel := cy == y && cx >= x-3 && cx < x+len("Sales")
							if before.RuneAt(cx, cy) != s.RuneAt(cx, cy) ||
								(inLabel && got != b.Bold(true)) || (!inLabel && got != b) {
								t.Fatalf("focused=%t on %s: cell %d,%d = %v, was %v\n%s",
									focused, target.label, cx, cy, got, b, s.Snapshot())
							}
						}
					}
					want("selection in Sales", master1, sales1)
				}
			}
		})
	}

	a.explorer.tree.Select(sales2)
	settle()
	want("selection on the other server's Sales", master1, sales2)
	a.explorer.tree.Select(root2)
	settle()
	want("selection outside every database", master1)
	qp.setResult(&query.Result{Database: "Sales"}, false)
	settle()
	want("USE Sales in the query tab", sales1)
	a.panels.RemovePanel(a.panels.ActiveIndex())
	settle()
	want("query tab closed")
}

// selectionTree is a connected server with its Databases folder and a
// Security > Logins folder holding three logins, everything expanded — the
// shape the selection tests below work on. None of the nodes carry a DBName,
// so selecting one never starts a capability probe against the nil server.
type selectionTree struct {
	a                           *App
	sc                          *db.ServerConn
	root, dbs, security, logins *explorerNode
	alice, bob, carol           *explorerNode
	selects                     []*explorerNode // every node OnSelect reported, in order
}

func newSelectionTree(t *testing.T) *selectionTree {
	t.Helper()
	a := newTestApp()
	// A real height, so the tree has screen lines to keep a row on.
	a.explorer.SetBounds(0, 0, 40, 30)
	st := &selectionTree{a: a, sc: addTestConn(a, "testsrv")}
	st.root = a.explorer.Selected()
	st.dbs = &explorerNode{label: "Databases", data: nodeData{Type: NodeDatabases, conn: st.sc}}
	st.security = &explorerNode{label: "Security", data: nodeData{Type: NodeSecurity, conn: st.sc}}
	st.logins = &explorerNode{label: "Logins", data: nodeData{Type: NodeLogins, conn: st.sc}}
	st.root.Expanded = true
	a.explorer.SetChildren(st.root, []*explorerNode{st.dbs, st.security})
	st.security.Expanded = true
	a.explorer.SetChildren(st.security, []*explorerNode{st.logins})
	st.logins.Expanded = true
	st.alice, st.bob, st.carol = testLogin(st.sc, "alice"), testLogin(st.sc, "bob"), testLogin(st.sc, "carol")
	a.explorer.SetChildren(st.logins, []*explorerNode{st.alice, st.bob, st.carol})

	orig := a.explorer.view.OnSelect
	a.explorer.view.OnSelect = func(id controls.TreeNodeID) {
		st.selects = append(st.selects, a.explorer.nodeByID(id))
		orig(id)
	}
	return st
}

func testLogin(sc *db.ServerConn, name string) *explorerNode {
	return &explorerNode{label: name, data: nodeData{Type: NodeLogin, Name: name, conn: sc}}
}

// selectNode selects n as a click would, then forgets that OnSelect so the
// assertions see only what the rebuild under test fired.
func (st *selectionTree) selectNode(t *testing.T, n *explorerNode) {
	t.Helper()
	st.a.explorer.view.SelectID(n.ID())
	if got := st.a.explorer.Selected(); got != n {
		t.Fatalf("setup: selected %v, want %q", got, n.label)
	}
	st.selects = nil
}

// reload is what every Refresh does to a folder (ObjectExplorer.Reload): drop
// its children, then install whatever the background fetch returned.
func (st *selectionTree) reload(n *explorerNode, children ...*explorerNode) {
	n.Loaded = false
	st.a.explorer.tree.DropChildren(n)
	st.a.explorer.SetChildren(n, children)
}

// screenLine is the selected row's position within the tree's viewport.
func (st *selectionTree) screenLine() int {
	_, y, _ := st.a.explorer.SelectionAnchor()
	return y
}

// Children arriving for a folder above the selection must not move the
// selection onto one of them. They did: TreeView kept the selection by index,
// so after Databases' three databases landed Selected() returned db2 while
// the highlight and the Details pane were still about Security — and Delete,
// Rename and Properties went to db2.
func TestExplorerSelectionSurvivesLoadAboveIt(t *testing.T) {
	st := newSelectionTree(t)
	// A view shorter than the tree, so keeping Security's line after the load
	// leaves no blank rows; in a taller one the tree rightly scrolls up to fill.
	st.a.explorer.SetBounds(0, 0, 40, 6)
	st.dbs.Expanded = true // expanded, still showing "Loading..."
	st.a.explorer.rebuild()
	st.selectNode(t, st.security)
	line := st.screenLine()

	st.a.explorer.SetChildren(st.dbs, []*explorerNode{
		{label: "db1", data: nodeData{Type: NodeDatabase, Name: "db1"}},
		{label: "db2", data: nodeData{Type: NodeDatabase, Name: "db2"}},
		{label: "db3", data: nodeData{Type: NodeDatabase, Name: "db3"}},
	})

	if got := st.a.explorer.Selected(); got != st.security {
		t.Fatalf("Selected() after a load above it = %v, want Security", got)
	}
	if got := st.screenLine(); got != line {
		t.Errorf("selected row moved from screen line %d to %d", line, got)
	}
	if len(st.selects) != 0 {
		t.Errorf("OnSelect fired %d times though the selection did not change", len(st.selects))
	}
}

// A load below the selection changes nothing about it.
func TestExplorerSelectionUnchangedByLoadBelowIt(t *testing.T) {
	st := newSelectionTree(t)
	st.selectNode(t, st.dbs)
	st.dbs.Expanded = true
	st.a.explorer.rebuild()

	st.a.explorer.SetChildren(st.dbs, []*explorerNode{
		{label: "db1", data: nodeData{Type: NodeDatabase, Name: "db1"}},
	})

	if got := st.a.explorer.Selected(); got != st.dbs {
		t.Fatalf("Selected() after a load below it = %v, want Databases", got)
	}
	if len(st.selects) != 0 {
		t.Errorf("OnSelect fired %d times though the selection did not change", len(st.selects))
	}
}

// A Refresh re-creates every child, so the selected node is replaced by a new
// one for the same object — which the selection must follow, even when a new
// sibling sorted in above it shifts its row, and report through OnSelect: the
// Details pane is keyed by node pointer and still holds the old one.
func TestExplorerSelectionFollowsRecreatedNode(t *testing.T) {
	st := newSelectionTree(t)
	st.selectNode(t, st.bob)

	st.reload(st.logins, testLogin(st.sc, "aaron"), testLogin(st.sc, "alice"),
		testLogin(st.sc, "bob"), testLogin(st.sc, "carol"))

	got := st.a.explorer.Selected()
	if got == nil || got == st.bob || got.data.Name != "bob" {
		t.Fatalf("Selected() after a refresh = %v, want the re-created bob", got)
	}
	if len(st.selects) != 1 || st.selects[0] != got {
		t.Errorf("OnSelect reported %v, want exactly the re-created bob", st.selects)
	}
}

// A rename changes the object's key, so survivor can't recognise the node the
// folder reload re-creates for it, and the selection fell to the folder: the
// next Delete or Properties went to Logins. Follow, set by the rename, forwards
// it to the renamed node.
func TestExplorerSelectionFollowsRenamedObject(t *testing.T) {
	renamed := func(st *selectionTree) []*explorerNode {
		return []*explorerNode{testLogin(st.sc, "alice"), testLogin(st.sc, "carol"), testLogin(st.sc, "robert")}
	}
	check := func(t *testing.T, st *selectionTree) {
		t.Helper()
		got := st.a.explorer.Selected()
		if got == nil || got.data.Name != "robert" || got.Retired() {
			t.Fatalf("Selected() after the rename's reload = %v, want the renamed robert", got)
		}
		if n := len(st.selects); n == 0 || st.selects[n-1] != got {
			t.Errorf("OnSelect reported %v, want robert last", st.selects)
		}
		if st.a.explorer.follow != nil {
			t.Error("the follow hint outlived the reload it was for")
		}
	}

	t.Run("reload lands", func(t *testing.T) {
		st := newSelectionTree(t)
		st.selectNode(t, st.bob)
		st.a.explorer.Follow(st.bob, renamedKey(st.bob.data, "robert"))
		st.reload(st.logins, renamed(st)...)
		check(t, st)
	})
	t.Run("a rebuild while Loading... parks it on the folder", func(t *testing.T) {
		st := newSelectionTree(t)
		st.selectNode(t, st.bob)
		st.a.explorer.Follow(st.bob, renamedKey(st.bob.data, "robert"))
		st.logins.Loaded = false
		st.a.explorer.tree.DropChildren(st.logins)
		st.a.explorer.rebuild()
		if got := st.a.explorer.Selected(); got != st.logins {
			t.Fatalf("setup: Selected() while loading = %v, want Logins", got)
		}
		st.a.explorer.SetChildren(st.logins, renamed(st))
		check(t, st)
	})
	t.Run("the user moved on first", func(t *testing.T) {
		st := newSelectionTree(t)
		st.selectNode(t, st.bob)
		st.a.explorer.Follow(st.bob, renamedKey(st.bob.data, "robert"))
		st.selectNode(t, st.alice)
		st.reload(st.logins, renamed(st)...)
		if got := st.a.explorer.Selected(); got == nil || got.data.Name != "alice" {
			t.Errorf("Selected() = %v, want the re-created alice the user picked", got)
		}
	})
	t.Run("the user left the parked folder and came back", func(t *testing.T) {
		st := newSelectionTree(t)
		st.selectNode(t, st.bob)
		st.a.explorer.Follow(st.bob, renamedKey(st.bob.data, "robert"))
		st.logins.Loaded = false
		st.a.explorer.tree.DropChildren(st.logins)
		st.a.explorer.rebuild() // parks on Logins
		st.selectNode(t, st.dbs)
		st.selectNode(t, st.logins)
		st.a.explorer.SetChildren(st.logins, renamed(st))
		if got := st.a.explorer.Selected(); got != st.logins {
			t.Errorf("Selected() = %v, want Logins, which the user picked", got)
		}
	})
	t.Run("selection elsewhere: the hint still ends with the reload", func(t *testing.T) {
		st := newSelectionTree(t)
		st.selectNode(t, st.dbs)
		st.a.explorer.Follow(st.bob, renamedKey(st.bob.data, "robert"))
		st.reload(st.logins, renamed(st)...)
		if got := st.a.explorer.Selected(); got != st.dbs {
			t.Errorf("Selected() = %v, want Databases untouched", got)
		}
		if st.a.explorer.follow != nil {
			t.Error("the follow hint outlived its folder's reload; a later Refresh would jump to robert")
		}
	})
}

func TestRenamedKey(t *testing.T) {
	d := nodeData{Type: NodeDatabase, DBName: "old", Name: "old"}
	if k := renamedKey(d, "new"); k.DBName != "new" || k.Name != "new" {
		t.Errorf("database: %+v, want DBName and Name renamed", k)
	}
	tb := nodeData{Type: NodeTable, DBName: "db1", Schema: "dbo", Name: "t"}
	if k := renamedKey(tb, "u"); k.DBName != "db1" || k.Schema != "dbo" || k.Name != "u" {
		t.Errorf("table: %+v, want only Name renamed", k)
	}
}

// Schedule names are not unique. Matched by name, a reload moved the
// selection from the second of two schedules named Daily to the first, and
// Delete, Enable/Disable and Properties then acted on the one not picked.
func TestExplorerSelectionFollowsScheduleByID(t *testing.T) {
	st := newSelectionTree(t)
	sched := func(id int) *explorerNode {
		return &explorerNode{label: "Daily", data: nodeData{Type: NodeAgentSchedule, Name: "Daily", AgentScheduleID: id, conn: st.sc}}
	}
	first, second := sched(7), sched(9)
	st.a.explorer.SetChildren(st.logins, []*explorerNode{first, second})
	st.selectNode(t, second)

	st.reload(st.logins, sched(7), sched(9))

	got := st.a.explorer.Selected()
	if got == nil || got == second {
		t.Fatalf("Selected() after a refresh = %v, want the re-created schedule 9", got)
	}
	if id := got.data.AgentScheduleID; id != 9 {
		t.Errorf("selection moved to schedule %d, want the re-created 9", id)
	}
}

func TestSameObjectTellsNamesakeSchedulesApart(t *testing.T) {
	sched := func(id int) *explorerNode {
		return &explorerNode{label: "Daily", data: nodeData{Type: NodeAgentSchedule, Name: "Daily", AgentScheduleID: id}}
	}
	if !sameObject(sched(7), sched(7)) {
		t.Error("the same schedule was not matched")
	}
	if sameObject(sched(7), sched(9)) {
		t.Error("two schedules named alike were matched")
	}
	if sameNodeAs(sched(7))(sched(9).data) {
		t.Error("sameNodeAs matched a namesake schedule")
	}
}

// Deleting the selected object moves the selection to its parent folder,
// not onto whichever sibling slid into its row.
func TestExplorerSelectionMovesToParentWhenNodeRemoved(t *testing.T) {
	st := newSelectionTree(t)
	st.selectNode(t, st.bob)
	st.a.statusText = FormatNodePath(st.bob)

	st.reload(st.logins, testLogin(st.sc, "alice"), testLogin(st.sc, "carol"))

	if got := st.a.explorer.Selected(); got != st.logins {
		t.Fatalf("Selected() after the selected login was dropped = %v, want Logins", got)
	}
	if len(st.selects) != 1 || st.selects[0] != st.logins {
		t.Errorf("OnSelect reported %v, want exactly Logins", st.selects)
	}
	// The status bar described bob, so it follows the selection.
	if want := FormatNodePath(st.logins); st.a.statusText != want {
		t.Errorf("status = %q, want %q", st.a.statusText, want)
	}
}

// The reload that moves the selection lands just after the write's own status
// message. Replacing that with the new selection's path would wipe "deleted"
// before anyone could read it, so only a status still describing the old
// selection is replaced.
func TestExplorerReselectionKeepsWriteStatus(t *testing.T) {
	st := newSelectionTree(t)
	st.selectNode(t, st.bob)
	st.a.statusText = `"bob" deleted`

	st.reload(st.logins, testLogin(st.sc, "alice"), testLogin(st.sc, "carol"))

	if got := st.a.explorer.Selected(); got != st.logins {
		t.Fatalf("Selected() = %v, want Logins", got)
	}
	if st.a.statusText != `"bob" deleted` {
		t.Errorf("status = %q, want the delete's own message kept", st.a.statusText)
	}
}

// When the parent was re-created too (a Refresh one level higher), the new
// parent comes back collapsed, so the selection lands on it: the nearest
// surviving ancestor, matched by identity.
func TestExplorerSelectionFallsBackToRecreatedAncestor(t *testing.T) {
	st := newSelectionTree(t)
	st.selectNode(t, st.bob)

	newLogins := &explorerNode{label: "Logins", data: nodeData{Type: NodeLogins, conn: st.sc}}
	st.reload(st.security, newLogins)

	if got := st.a.explorer.Selected(); got != newLogins {
		t.Fatalf("Selected() after Security was refreshed = %v, want the new Logins folder", got)
	}
}

// A selection parked on a "Loading..." row stays on it while rows above change
// — the row keeps one ID across rebuilds for that — and goes to the folder it
// belongs to when the load replaces it, not onto whichever child lands in its
// row.
func TestExplorerSelectionOnLoadingRowGoesToOwner(t *testing.T) {
	st := newSelectionTree(t)
	st.security.Loaded = false // Security mid-Refresh, showing "Loading..."
	st.security.Children = nil
	st.a.explorer.rebuild()
	st.selectNode(t, st.security)
	st.a.explorer.view.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	onLoadingRow := func() bool {
		tn := st.a.explorer.view.SelectedNode()
		row, ok := tn.Tag.(controls.TreePlaceholder[*explorerNode])
		return ok && row.Owner == st.security
	}
	if !onLoadingRow() {
		t.Fatalf("setup: Down from a loading folder should land on its Loading row")
	}

	st.dbs.Expanded = true // Databases' children arrive above it
	st.a.explorer.SetChildren(st.dbs, []*explorerNode{
		{label: "db1", data: nodeData{Type: NodeDatabase, Name: "db1"}},
		{label: "db2", data: nodeData{Type: NodeDatabase, Name: "db2"}},
	})
	if !onLoadingRow() {
		t.Fatalf("a load above moved the selection off Security's Loading row to %+v", st.a.explorer.view.SelectedNode())
	}

	st.a.explorer.SetChildren(st.security, []*explorerNode{st.logins})
	if got := st.a.explorer.Selected(); got != st.security {
		t.Fatalf("Selected() after the load replaced the Loading row = %v, want Security", got)
	}
}

// Nodes with no Name — folders, log entries — are matched by label, or a
// Refresh would move a selection on the second of several same-typed siblings
// onto the first.
func TestExplorerSelectionMatchesNamelessNodeByLabel(t *testing.T) {
	st := newSelectionTree(t)
	logNode := func(label string) *explorerNode {
		return &explorerNode{label: label, data: nodeData{Type: NodeSQLServerLog, conn: st.sc}}
	}
	current, archive1 := logNode("Current"), logNode("Archive #1")
	st.reload(st.logins, current, archive1) // any expanded folder will do
	st.selectNode(t, archive1)

	st.reload(st.logins, logNode("Current"), logNode("Archive #1"))

	if got := st.a.explorer.Selected(); got == nil || got == archive1 || got.label != "Archive #1" {
		t.Fatalf("Selected() after a refresh = %v, want the re-created Archive #1", got)
	}
}

func TestReloadFoldersCanMatchTheConnectionRoot(t *testing.T) {
	st := newSelectionTree(t)
	other := addTestConn(st.a, "other-server")
	otherRoot := st.a.explorer.Selected()
	child := &explorerNode{label: "Other databases", data: nodeData{Type: NodeDatabases, conn: other}}
	st.a.explorer.SetChildren(otherRoot, []*explorerNode{child})
	st.root.Expanded = false

	reloaded := st.a.explorer.ReloadFolders(st.sc, func(data nodeData) bool { return data.Type == NodeServer })
	if !reloaded || st.root.Loaded || len(st.root.Children) != 0 || st.root.Retired() ||
		!st.dbs.Retired() || !st.alice.Retired() {
		t.Fatal("matching a connection root did not retire and reload its subtree")
	}
	if len(otherRoot.Children) != 1 || otherRoot.Children[0] != child || child.Retired() {
		t.Fatal("root reload changed another connection's folders")
	}
}

// Disconnecting removes the selected server's whole root, so nothing related
// to it survives: the selection is reported on whichever root is left, and
// removing the last one leaves an empty tree with nothing selected.
func TestExplorerSelectionAfterRootRemoved(t *testing.T) {
	st := newSelectionTree(t)
	other := addTestConn(st.a, "othersrv")
	st.selectNode(t, st.bob)

	st.a.explorer.RemoveRootByConn(st.sc)
	got := st.a.explorer.Selected()
	if got == nil || got.data.conn != other {
		t.Fatalf("Selected() after the selected server's root was removed = %v, want othersrv's root", got)
	}
	if len(st.selects) != 1 || st.selects[0] != got {
		t.Errorf("OnSelect reported %v, want exactly othersrv's root", st.selects)
	}

	st.a.explorer.RemoveRootByConn(other)
	if got := st.a.explorer.Selected(); got != nil {
		t.Errorf("Selected() with no roots left = %v, want nil", got)
	}
}

func TestDatabaseExpansionShowsFoldersBeforeCapabilities(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		t.Run(fmt.Sprintf("fabric=%v", fabric), func(t *testing.T) {
			release := make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			t.Cleanup(unblock)
			responses := capabilityResponses(true, nil, nil, nil, nil)
			responses[0].block = release
			sc, inst := newGConnFabric(t, fabric, responses...)
			a := newTestApp()
			root := a.explorer.AddRoot("test-server", sc)
			root.Expanded = true
			node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", conn: sc}}
			a.explorer.SetChildren(root, []*explorerNode{node})
			a.primeDatabaseCapabilities(node)
			drainUntil(t, a, func() bool { return len(inst.Reads("HAS_DBACCESS")) == 1 }, "blocked capability probe")

			a.explorer.ExpandNode(node)

			want := "Tables,Views,External Resources,Programmability,Query Store,Service Broker,Security,Storage"
			if fabric {
				want = "Tables,Views,External Data Sources,Programmability,Query Insights,Security"
			}
			if !node.Loaded || strings.Join(labelsOfNodes(node.Children), ",") != want {
				t.Fatalf("folders before capability completion = %v (loaded=%v), want %s", labelsOfNodes(node.Children), node.Loaded, want)
			}
			if sc.HasDatabaseCapabilities("appdb") {
				t.Fatal("capability probe completed despite its blocked response")
			}
			a.explorer.SetBounds(0, 0, 40, 24)
			screen := tuikittest.NewScreen(80, 24)
			a.explorer.Draw(screen)
			for _, label := range strings.Split(want, ",") {
				if _, _, found := screen.Find(label); !found {
					t.Errorf("immediate tree does not render %q", label)
				}
			}
			if _, _, found := screen.Find("Loading..."); found {
				t.Error("static database folders still render a Loading placeholder")
			}

			tables := node.Children[0]
			tables.Expanded = true
			patient := &explorerNode{label: "dbo.Patient", data: nodeData{Type: NodeTable, Schema: "dbo", Name: "Patient", DBName: "appdb", conn: sc}}
			a.explorer.SetChildren(tables, []*explorerNode{patient})
			a.explorer.view.SelectID(patient.ID())
			unblock()
			waitAndDrain(t, a)
			if node.Children[0] != tables || tables.Retired() || a.explorer.Selected() != patient {
				t.Fatal("successful access probe replaced folders or disturbed the selected descendant")
			}
			if got := len(inst.Reads("HAS_DBACCESS")); got != 1 {
				t.Fatalf("database access probed %d times, want one shared probe", got)
			}
		})
	}
}

func TestDatabaseExpansionPreservesUnavailableStates(t *testing.T) {
	for _, state := range []string{"offline", "cached denial", "late denial", "retired before denial", "dropped", "dropped, cached denial"} {
		t.Run(state, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				unblock := sync.OnceFunc(func() { close(release) })
				defer unblock()
				responses := capabilityResponses(false, nil, nil, nil, nil)
				if state == "late denial" || state == "retired before denial" {
					responses[0].block = release
				}
				dropped := strings.HasPrefix(state, "dropped")
				rows := [][]driver.Value{databaseRow(7, "appdb", 0)}
				if dropped {
					rows = nil
				}
				responses = append(responses, databasesListResp(rows...))
				sc, inst := newGConn(t, responses...)
				if strings.HasSuffix(state, "cached denial") {
					sc.DatabaseCapabilities(t.Context(), "appdb")
				}
				a := newTestApp()
				root := a.explorer.AddRoot("test-server", sc)
				root.Expanded = true
				node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", conn: sc, IsOffline: state == "offline"}}
				a.explorer.SetChildren(root, []*explorerNode{node})
				a.explorer.ExpandNode(node)
				if !node.Loaded {
					t.Fatal("database expansion still waits for an asynchronous result")
				}
				if (state == "offline" || state == "cached denial") &&
					(len(node.Children) != 1 || node.Children[0].data.Type != NodeError) {
					t.Fatal("known unavailability was not shown immediately")
				}
				if state == "retired before denial" {
					unblock()
					synctest.Wait()
					if a.wake.Pending() == 0 {
						t.Fatal("access denial was not queued before retirement")
					}
					a.explorer.SetChildren(root, nil)
					a.drainPending()
					if !node.Retired() || a.explorer.tree.Len() != 1 {
						t.Fatal("queued denial revived a retired database subtree")
					}
					return
				}
				unblock()
				synctest.Wait()
				a.drainPending()
				want := accessDeniedLabel + "CONNECT permission on this database is required."
				if dropped {
					want = "(Database no longer exists)"
				}
				if state == "offline" {
					want = "(Database is offline)"
					if len(inst.Reads("HAS_DBACCESS")) != 0 {
						t.Error("offline database triggered an access probe")
					}
				}
				if len(node.Children) != 1 || node.Children[0].data.Type != NodeError || node.Children[0].label != want {
					t.Fatalf("children = %v, want the single %q error leaf", labelsOfNodes(node.Children), want)
				}
			})
		})
	}
}

// A node with no connection above it reads as "not connected" rather than
// panicking: loadChildren roots its read in the connection's lifetime, and
// there is none to root it in.
func TestLoadChildrenWithoutAConnectionShowsNotConnected(t *testing.T) {
	a := newTestApp()
	addTestConn(a, "server-one")
	node := a.explorer.Selected()
	if node == nil {
		t.Fatal("setup: no root node selected")
	}
	node.data.conn = nil

	a.loadChildren(node)
	if len(node.Children) != 1 || node.Children[0].label != errNotConnected.Error() {
		t.Fatalf("children = %v, want the one %q error node", node.Children, errNotConnected)
	}
}

// nodeByID is the node the tree answers id with, nil when none.
func (oe *ObjectExplorer) nodeByID(id controls.TreeNodeID) *explorerNode {
	n, _ := oe.tree.ByID(id)
	return n
}

// A key that opens a node's context menu — Shift+F10, the Menu key,
// Ctrl+Space — leaves it on its first item, as the grids' Ctrl+Space does:
// one Down fewer than the items before Refresh reaches it.
func TestKeyboardContextMenuStartsOnTheFirstItem(t *testing.T) {
	for _, ev := range []*tcell.EventKey{
		tcell.NewEventKey(tcell.KeyF10, "", tcell.ModShift),
		tcell.NewEventKey(tcell.KeyMenu, "", tcell.ModNone),
		tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl),
	} {
		st := newSelectionTree(t)
		st.a.explorer.SetBounds(0, 0, 60, 20)
		st.selectNode(t, st.logins)
		menu := st.a.contextMenu
		if !st.a.explorer.HandleKey(ev) || !menu.OverlayActive() {
			t.Fatalf("%s opened no context menu", ev.Name())
		}
		selectable := 0
		for _, it := range menu.Items() {
			if !it.Divider && (it.Enabled == nil || it.Enabled()) {
				selectable++
			}
		}
		if !st.logins.Loaded {
			t.Fatal("fixture: the folder starts unloaded")
		}
		if last := menu.Items()[len(menu.Items())-1]; last.Label != refreshMenuLabel {
			t.Fatalf("last item %q, want Refresh", last.Label)
		}
		for range selectable - 1 {
			menu.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
		}
		menu.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
		if st.logins.Loaded {
			t.Errorf("%s: %d Downs from the first item did not reach Refresh", ev.Name(), selectable-1)
		}
	}
}

// A right-click leaves the highlight to the pointer: Enter picks nothing.
func TestRightClickContextMenuHighlightsNothing(t *testing.T) {
	st := newSelectionTree(t)
	st.selectNode(t, st.logins)
	x, y, ok := st.a.explorer.SelectionAnchor()
	if !ok {
		t.Fatal("fixture: no selected row on screen")
	}
	st.a.explorer.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button2, tcell.ModNone))
	menu := st.a.contextMenu
	if !menu.OverlayActive() {
		t.Fatal("a right-click opened no context menu")
	}
	menu.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if !menu.OverlayActive() {
		t.Error("Enter ran an item the right-click had highlighted")
	}
}
