package tui

import (
	"database/sql/driver"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func TestStatusAndToolbarToggleRenderingStaysInSyncAfterActions(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	for _, path := range []string{"bar-click", "bar-alt", "more-click", "more-alt", "toolbar", "menu"} {
		for _, palette := range []struct {
			name  string
			value theme.Palette
		}{{"Dark", theme.Default}, {"Light", theme.Light}, {"MC", theme.MC}, {"Retro", theme.MCRetro}, {"Classic", theme.Classic}, {"Norton", theme.Norton}} {
			t.Run(path+"/"+palette.name, func(t *testing.T) {
				theme.SetPalette(palette.value)
				a, s := newStatusTestApp(t, 240, 35)
				a.panels.SetActiveIndex(a.panels.AddPanel(NewQueryPanel(a, "Query")))
				a.focusPanels()
				menus := a.buildMenus()
				assertState := func(actual, live, meta bool) {
					t.Helper()
					a.layoutAll()
					a.draw()
					if a.actualPlanEnabled != actual || a.liveStatsEnabled != live || a.metaEnabled != meta {
						t.Fatalf("toggle state = %v/%v/%v, want %v/%v/%v",
							a.actualPlanEnabled, a.liveStatsEnabled, a.metaEnabled, actual, live, meta)
					}
					for _, toggle := range []struct {
						icon, menu string
						on         bool
					}{
						{"Act.Plan", "Actual Execution Plan", actual},
						{"Live", "Live Query Statistics", live},
						{"Meta", "Output Column Metadata", meta},
					} {
						if findMenuBarItem(t, menus, "Query", toggle.menu).Checked() != toggle.on {
							t.Fatalf("%s menu check did not follow its action", toggle.menu)
						}
						x := strings.Index(s.Row(0), toggle.icon)
						if x < 0 {
							t.Fatalf("toolbar button %q was not rendered", toggle.icon)
						}
						_, style, _ := s.Get(core.DisplayWidth(s.Row(0)[:x]), 0)
						if style.HasBold() != toggle.on {
							t.Fatalf("%s toolbar rendering did not follow on=%v", toggle.icon, toggle.on)
						}
					}
					row := s.Row(a.statusMenuRect.Y)
					x := strings.Index(row, "ActP")
					if x < 0 {
						t.Fatal("Actual Plan footer action was not rendered")
					}
					_, style, _ := s.Get(core.DisplayWidth(row[:x]), a.statusMenuRect.Y)
					if style.HasBold() != actual {
						t.Fatalf("footer rendering did not follow Actual Plan on=%v", actual)
					}
				}
				toggleActual := func() {
					t.Helper()
					a.layoutAll()
					a.draw()
					switch path {
					case "bar-click":
						row := s.Row(a.statusMenuRect.Y)
						x := strings.Index(row, "ActP")
						if x < 0 {
							t.Fatal("Actual Plan footer action was not rendered")
						}
						a.testClickAt(core.DisplayWidth(row[:x]), a.statusMenuRect.Y)
					case "bar-alt":
						a.handleKey(tcell.NewEventKey(tcell.KeyRune, "5", tcell.ModAlt))
					case "more-click", "more-alt":
						runStatusTestMoreAction(t, a, "actual", path)
					case "toolbar":
						clickActionLink(t, a, s, path, "Query", "Include Actual Execution Plan")
					case "menu":
						clickActionLink(t, a, s, path, "Query", "Actual Execution Plan")
					}
				}
				assertState(false, false, false)
				toggleActual()
				assertState(true, false, false)
				toggleActual()
				assertState(false, false, false)
				clickActionLink(t, a, s, "toolbar", "Query", "Include Live Query Statistics")
				assertState(true, true, false)
				toggleActual()
				assertState(false, false, false)
				clickActionLink(t, a, s, "toolbar", "Query", "Show Output Column Metadata")
				assertState(false, false, true)
				toggleActual()
				assertState(true, false, true)
				clickActionLink(t, a, s, "menu", "Query", "Actual Execution Plan")
				assertState(false, false, true)
				clickActionLink(t, a, s, "toolbar", "Query", "Include Actual Execution Plan")
				assertState(true, false, true)
				toggleActual()
				assertState(false, false, true)
				clickActionLink(t, a, s, "menu", "Query", "Live Query Statistics")
				assertState(true, true, true)
				clickActionLink(t, a, s, "menu", "Query", "Live Query Statistics")
				assertState(true, false, true)
				toggleActual()
				assertState(false, false, true)
				clickActionLink(t, a, s, "menu", "Query", "Output Column Metadata")
				assertState(false, false, false)
			})
		}
	}
}

func TestMenuAndToolbarLinksActivateTheirOriginalTargets(t *testing.T) {
	for _, path := range []string{"menu", "toolbar"} {
		t.Run(path, func(t *testing.T) {
			t.Run("estimated", func(t *testing.T) {
				a, s := newStatusTestApp(t, 240, 35)
				a.wake.SetScreen(nil)
				qp, inst := hostedSessionPanel(t, a, 0,
					fakeResponse{match: "SET SHOWPLAN_XML"},
					fakeResponse{match: "SELECT 1", cols: 1,
						colNames: []string{"Microsoft SQL Server 2005 XML Showplan"},
						rows:     [][]driver.Value{{testPlanXML}}})
				defer qp.Close()
				a.panels.SetActiveIndex(a.panels.Count() - 1)
				a.focusPanels()
				qp.editor.SetText("SELECT 1")
				clickActionLink(t, a, s, "toolbar", "Query", "Include Live Query Statistics")
				clickActionLink(t, a, s, "toolbar", "Query", "Show Output Column Metadata")
				label := "Estimated Execution Plan"
				if path == "toolbar" {
					label = "Show Estimated Execution Plan"
				}
				clickActionLink(t, a, s, path, "Query", label)
				drainUntil(t, a, func() bool { return !qp.executing }, "estimated-plan link")
				if len(inst.Reads("SELECT 1")) != 1 || !sentStatement(inst, "SET SHOWPLAN_XML ON") ||
					!qp.planTabActive() || qp.planView.Plan() == nil || qp.result != nil {
					t.Fatal("Est. Plan did not fetch and display the estimated plan on the query session")
				}
				if !a.actualPlanEnabled || !a.liveStatsEnabled || !a.metaEnabled {
					t.Fatal("estimated-plan command changed persistent query toggles")
				}
			})
			t.Run("actual", func(t *testing.T) {
				a, s := newStatusTestApp(t, 240, 35)
				a.panels.SetActiveIndex(a.panels.AddPanel(NewQueryPanel(a, "Query")))
				a.focusPanels()
				label := "Actual Execution Plan"
				if path == "toolbar" {
					label = "Include Actual Execution Plan"
				}
				clickActionLink(t, a, s, path, "Query", label)
				item := findMenuBarItem(t, a.buildMenus(), "Query", "Actual Execution Plan")
				if !a.actualPlanEnabled || !item.Checked() || a.metaEnabled || a.liveStatsEnabled {
					t.Fatal("ActPlan did not turn on actual-plan capture independently of the other toggles")
				}
				a.liveStatsEnabled = true
				clickActionLink(t, a, s, path, "Query", label)
				if a.actualPlanEnabled || a.liveStatsEnabled || item.Checked() {
					t.Fatal("turning ActPlan off did not clear capture and its dependent live-statistics toggle")
				}
			})
			t.Run("monitor", func(t *testing.T) {
				a, s := newStatusTestApp(t, 240, 35)
				details := a.detailBrowser
				a.detailBrowser = nil
				first, _ := newGConn(t)
				second, _ := newGConn(t)
				first.Opts.Server, second.Opts.Server = "first", "selected"
				addTestConnOf(a, first)
				addTestConnOf(a, second)
				a.detailBrowser = details
				other := NewActivityMonitor(a, first)
				target := NewActivityMonitor(a, second)
				defer other.Close()
				defer target.Close()
				a.panels.AddPanel(other)
				a.panels.AddPanel(target)
				a.panels.SetActiveIndex(a.panels.AddPanel(NewQueryPanel(a, "Query")))
				a.focusExplorer()
				before := a.panels.Count()
				clickActionLink(t, a, s, path, "Tools", "Activity Monitor")
				if a.panels.ActivePanel() != target || a.panels.Count() != before || !a.panels.Focused() {
					t.Fatal("Monitor did not raise the selected server's existing monitor without duplicating it")
				}
			})
			if path == "menu" {
				t.Run("details", func(t *testing.T) {
					a, s := newStatusTestApp(t, 240, 35)
					target := a.detailBrowser
					a.panels.SetActiveIndex(a.panels.AddPanel(NewQueryPanel(a, "Query")))
					a.focusExplorer()
					before := a.panels.Count()
					clickActionLink(t, a, s, path, "View", "Object Explorer Details")
					if a.panels.ActivePanel() != target || a.panels.Count() != before || !a.panels.Focused() {
						t.Fatal("OE Details did not raise the existing Details panel")
					}
				})
			}
		})
	}
}

func clickActionLink(t *testing.T, a *App, s *tuikittest.Screen, path, menu, label string) {
	t.Helper()
	a.layoutAll()
	if path == "toolbar" {
		for _, button := range a.buildToolbar() {
			if button.Tooltip != label {
				continue
			}
			if button.Enabled != nil && !button.Enabled() {
				t.Fatalf("toolbar link %q is unexpectedly disabled", label)
			}
			a.draw()
			col := strings.Index(s.Row(0), button.Icon)
			if col < 0 {
				t.Fatalf("toolbar link %q is not rendered on the toolbar row", label)
			}
			a.testClickAt(core.DisplayWidth(s.Row(0)[:col]), 0)
			return
		}
		t.Fatalf("missing toolbar link %q", label)
	}
	menus := a.buildMenus()
	index := slices.IndexFunc(menus, func(m controls.Menu) bool { return m.Label == menu })
	if index < 0 {
		t.Fatalf("missing menu %q", menu)
	}
	item := findMenuBarItem(t, menus, menu, label)
	if item.Enabled != nil && !item.Enabled() {
		t.Fatalf("menu link %q is unexpectedly disabled", label)
	}
	a.menuBar.Open()
	for range index {
		a.handleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModNone))
	}
	a.draw()
	for row := a.menuBar.Bounds().Y + 2; row < a.statusRect.Y; row++ {
		if col := strings.Index(s.Row(row), label); col >= 0 {
			a.testClickAt(core.DisplayWidth(s.Row(row)[:col]), row)
			return
		}
	}
	t.Fatalf("menu link %q is not rendered in the open dropdown", label)
}

func TestOnlyStatusMenuUsesAbbreviatedActionLabels(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t)
	addTestConnOf(a, sc)
	a.panels.AddPanel(NewQueryPanel(a, "Query"))
	menus, buttons := a.buildMenus(), a.buildToolbar()
	for _, entry := range []struct {
		status, menu, label, icon, tooltip string
	}{
		{"ObjectExplorerDetails", "View", "Object Explorer Details", "", ""},
		{"Monitor", "Tools", "Activity Monitor", "📈", "Activity Monitor"},
		{"EstPlan", "Query", "Estimated Execution Plan", "Est.Plan", "Show Estimated Execution Plan"},
		{"ActPlan", "Query", "Actual Execution Plan", "Act.Plan", "Include Actual Execution Plan"},
	} {
		items := findMenu(t, menus, entry.menu).Items
		if findMenuItem(items, entry.label) == nil {
			t.Fatalf("%s menu did not use %q", entry.menu, entry.label)
		}
		if findMenuItem(items, entry.status) != nil {
			t.Fatalf("status abbreviation %q leaked into the %s menu", entry.status, entry.menu)
		}
		if entry.status == "Monitor" {
			a.focusExplorer()
			contextItems := a.contextMenuItemsForNode(a.explorer.Selected())
			if findMenuItem(contextItems, entry.label) == nil || findMenuItem(contextItems, entry.status) != nil {
				t.Fatal("Explorer context menu must keep the full Activity Monitor label")
			}
		} else {
			a.focusPanels()
		}
		if !slices.Contains(statusLabels(a), entry.status) || slices.Contains(statusLabels(a), entry.label) {
			t.Fatalf("status menu must use %q, not %q", entry.status, entry.label)
		}
		if entry.icon != "" {
			found := false
			for _, b := range buttons {
				if b.Icon == entry.icon {
					found = true
					if b.Tooltip != entry.tooltip {
						t.Fatalf("toolbar %q tooltip = %q, want %q", entry.icon, b.Tooltip, entry.tooltip)
					}
				}
			}
			if !found {
				t.Fatalf("toolbar did not keep its original %q icon", entry.icon)
			}
		}
	}
}

// TestBuildToolbarHasMetaAfterActualPlan pins the toolbar's order and each
// button's label: Est.Plan, Act.Plan, Live, Meta in a row (SSMS's order for
// the plan buttons), and the plan buttons keep their compact, space-free text.
func TestBuildToolbarHasMetaAfterActualPlan(t *testing.T) {
	a := new(App{})
	buttons := a.buildToolbar()
	idx := func(icon string) int {
		for i, b := range buttons {
			if b.Icon == icon {
				return i
			}
		}
		return -1
	}
	est, act, live, meta := idx("Est.Plan"), idx("Act.Plan"), idx("Live"), idx("Meta")
	if est < 0 || act < 0 || live < 0 || meta < 0 {
		t.Fatalf("toolbar missing a button: Est.Plan=%d Act.Plan=%d Live=%d Meta=%d", est, act, live, meta)
	}
	if act != est+1 || live != act+1 || meta != live+1 {
		t.Errorf("toolbar order = Est.Plan@%d, Act.Plan@%d, Live@%d, Meta@%d; want them consecutive in that order", est, act, live, meta)
	}
	if buttons[meta].Action == nil {
		t.Error("the Meta button has no action — it would silently do nothing when clicked")
	}
	// The Meta toggle applies to any result set, connected or not, so unlike
	// Est.Plan it must not be context-gated into permanent grey-out.
	if buttons[meta].Enabled != nil && !buttons[meta].Enabled() {
		t.Error("the Meta button should not be disabled with no query panel open")
	}
}

// TestQueryMenuOutputColumnMetaItem pins the Query menu's metadata toggle:
// it sits in the same group as Actual Execution Plan and Live Query
// Statistics (no divider between them) and is a Checked toggle.
func TestQueryMenuOutputColumnMetaItem(t *testing.T) {
	a := newTestApp()
	items := queryMenuItems(t, a.buildMenus())
	act, live, meta := -1, -1, -1
	for i, it := range items {
		switch it.Label {
		case "Actual Execution Plan":
			act = i
		case "Live Query Statistics":
			live = i
		case "Output Column Metadata":
			meta = i
		}
	}
	if act < 0 || live < 0 || meta < 0 {
		t.Fatalf("Query menu missing an item: Actual Execution Plan=%d, Live Query Statistics=%d, Output Column Metadata=%d", act, live, meta)
	}
	if live != act+1 || meta != live+1 {
		t.Errorf("Actual Execution Plan at %d, Live Query Statistics at %d, Output Column Metadata at %d; want consecutive, same group", act, live, meta)
	}
	if items[meta].Action == nil {
		t.Fatal("the Output Column Metadata item has no action — it would silently do nothing")
	}
}

// TestQueryTogglesFollowStateWithoutRebuild: the five menu toggles and three
// toolbar toggles read their state at draw time (MenuItem.Checked,
// ToolbarButton.On), so a menu and toolbar built once show every flip. They
// used to fold ON/OFF into the label and needed a rebuild after each toggle;
// a toggle that forgot it showed a stale state.
func TestQueryTogglesFollowStateWithoutRebuild(t *testing.T) {
	a := newTestApp()
	menus, buttons := a.buildMenus(), a.buildToolbar()
	type toggle struct {
		menu, label, icon string
		set               func(bool)
	}
	toggles := []toggle{
		{"Edit", "Word Wrap", "", func(on bool) { a.wordWrap = on }},
		{"View", "Group by Schema", "", func(on bool) { a.groupBySchema = on }},
		{"Query", "Actual Execution Plan", "Act.Plan", func(on bool) { a.actualPlanEnabled = on }},
		{"Query", "Live Query Statistics", "Live", func(on bool) { a.liveStatsEnabled = on }},
		{"Query", "Output Column Metadata", "Meta", func(on bool) { a.metaEnabled = on }},
	}
	for _, tg := range toggles {
		item := findMenuItem(findMenu(t, menus, tg.menu).Items, tg.label)
		if item == nil || item.Checked == nil {
			t.Fatalf("%s > %s is not a Checked toggle", tg.menu, tg.label)
		}
		var button *controls.ToolbarButton
		if tg.icon != "" {
			for i := range buttons {
				if buttons[i].Icon == tg.icon {
					button = &buttons[i]
				}
			}
			if button == nil || button.On == nil {
				t.Fatalf("toolbar %q is not an On toggle", tg.icon)
			}
		}
		for _, on := range []bool{true, false} {
			tg.set(on)
			if item.Checked() != on {
				t.Errorf("%s: Checked()=%v after setting %v", tg.label, !on, on)
			}
			if button != nil && button.On() != on {
				t.Errorf("%s: On()=%v after setting %v", tg.icon, !on, on)
			}
		}
	}
}

// queryMenuItems returns the Query menu's items from a buildMenus() result.
func queryMenuItems(t *testing.T, menus []controls.Menu) []controls.MenuItem {
	t.Helper()
	for _, m := range menus {
		if m.Label == "Query" {
			return m.Items
		}
	}
	t.Fatal("no Query menu in buildMenus()")
	return nil
}

// TestRunCommandsGreyWhileThePanelConnects: the run commands are greyed, and
// F5 is a no-op, while the panel's dial is in flight; a panel with no
// connection keeps them (running there opens the Connect dialog).
func TestRunCommandsGreyWhileThePanelConnects(t *testing.T) {
	a, _ := newStatusTestApp(t, 160, 40)
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	menus, buttons := a.buildMenus(), a.buildToolbar()
	query := findMenu(t, menus, "Query").Items
	check := func(connecting bool) {
		t.Helper()
		for _, label := range []string{"Execute", "Estimated Execution Plan"} {
			item := findMenuItem(query, label)
			if got := (gatedItem{item.Enabled}).enabledNow(); got == connecting {
				t.Errorf("connecting=%v: Query > %s enabled = %v", connecting, label, got)
			}
		}
		for _, tip := range []string{"Execute", "Execute Selection", "Show Estimated Execution Plan"} {
			if got := toolbarButtonTipped(t, buttons, tip).enabledNow(); got == connecting {
				t.Errorf("connecting=%v: toolbar %s enabled = %v", connecting, tip, got)
			}
		}
		for _, act := range a.queryStatusActions(qp) {
			if act.key != "execute" && act.key != "execute-selection" && act.key != "estimated" {
				continue
			}
			if got := (gatedItem{act.Enabled}).enabledNow(); got == connecting {
				t.Errorf("connecting=%v: status %s enabled = %v", connecting, act.key, got)
			}
		}
	}
	check(false)
	qp.connectingTo = "pending"
	check(true)
	qp.editor.SetText("SELECT 1")
	qp.editor.SelectAll()
	check(true)
	a.handleEvent(tcell.NewEventKey(tcell.KeyF5, "", tcell.ModNone))
	if qp.executing || qp.resultsNotice != "" {
		t.Errorf("F5 while connecting: executing=%v notice=%q, want nothing", qp.executing, qp.resultsNotice)
	}
	qp.connectingTo = ""
	check(false)
}
