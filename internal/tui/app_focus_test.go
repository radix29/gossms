package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func TestTabRemovesInactiveExplorerSelectionHighlight(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	for name, palette := range map[string]theme.Palette{
		"Dark": theme.Default, "Light": theme.Light, "MC": theme.MC, "MCRetro": theme.MCRetro,
	} {
		t.Run(name, func(t *testing.T) {
			a, s := newStatusTestApp(t, 180, 30)
			onSelect := a.explorer.tree.OnSelect
			a.explorer.tree.OnSelect = nil
			root := a.addServerRoot(&db.ServerConn{Opts: config.Connection{Server: "server"}})
			folder := &explorerNode{label: "Databases", data: nodeData{Type: NodeDatabases}}
			root.Expanded = true
			a.explorer.SetChildren(root, []*explorerNode{folder})
			a.explorer.tree.Select(folder)
			a.explorer.tree.OnSelect = onSelect
			a.detailBrowser.currentNode = folder
			a.detailBrowser.showRows([]string{"Name"}, [][]string{{"System Databases"}},
				[]nodeData{{Type: NodeSystemDatabases}})
			a.focusExplorer()
			theme.SetPalette(palette)
			for step := range 5 {
				if step > 0 {
					a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
				}
				a.draw()
				x, y, found := s.Find("Databases")
				if !found || x >= a.panels.Bounds().X {
					t.Fatal("Databases is not visible in Explorer")
				}
				explorerFocused := step%2 == 0
				want := theme.StylePanel()
				if explorerFocused {
					want = theme.StyleTreeSelected()
				}
				if got := s.StyleAt(x, y); got != want {
					t.Fatalf("step %d: Explorer selection style = %v, want %v", step, got, want)
				}
				if a.explorer.view.Focused() != explorerFocused ||
					a.detailBrowser.grid.Focused() == explorerFocused {
					t.Fatalf("step %d: selection highlight disagrees with widget focus", step)
				}
				if a.explorer.Selected() != folder || a.detailBrowser.currentNode != folder ||
					!strings.Contains(s.Snapshot(), "System Databases") {
					t.Fatalf("step %d: focus change lost the selected node or its Details", step)
				}
			}
		})
	}
}

func TestDetailsTabCycleReturnsToExplorerAfterEveryDraw(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  tcell.Key
		mod  tcell.ModMask
	}{
		{"Tab", tcell.KeyTab, tcell.ModNone},
		{"Backtab", tcell.KeyBacktab, tcell.ModNone},
		{"ShiftTab", tcell.KeyTab, tcell.ModShift},
		{"CtrlTab", tcell.KeyTab, tcell.ModCtrl},
		{"CtrlShiftTab", tcell.KeyTab, tcell.ModCtrl | tcell.ModShift},
		{"CtrlBacktab", tcell.KeyBacktab, tcell.ModCtrl},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, s := newStatusTestApp(t, 180, 30)
			a.focusExplorer()
			for range 3 {
				a.handleKey(tcell.NewEventKey(tc.key, "", tc.mod))
				a.draw()
				if a.focus != focusOnPanels || a.explorer.view.Focused() ||
					!a.detailBrowser.grid.Focused() || !strings.Contains(s.Row(29), "2Enter") {
					t.Fatal("Tab did not enter Details with exclusive focus")
				}
				a.handleKey(tcell.NewEventKey(tc.key, "", tc.mod))
				a.draw()
				if a.focus != focusOnExplorer || !a.explorer.view.Focused() ||
					a.detailBrowser.grid.Focused() || !strings.Contains(s.Row(29), "Connect") {
					t.Fatal("Tab did not return to Explorer; focus or footer remained in Details")
				}
			}
		})
	}
}

func TestTabRoutingPreservesQueryIndentAndDedent(t *testing.T) {
	a, _ := newStatusTestApp(t, 180, 30)
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	const sql = "SELECT 1\nSELECT 2"
	qp.editor.SetText(sql)
	qp.editor.SelectAll()
	a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	if a.focus != focusOnPanels || qp.editor.Text() == sql {
		t.Fatal("Tab left the editor instead of indenting SQL")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModNone))
	if a.focus != focusOnPanels || qp.editor.Text() != sql {
		t.Fatal("Shift+Tab left the editor instead of restoring SQL indentation")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModNone))
	if a.focus != focusOnPanels || qp.editor.Text() != sql {
		t.Fatal("Shift+Tab on unindented SQL moved focus out of the editor")
	}
}

func TestTabFocusShortcutsDoNotEscapePanelOverlays(t *testing.T) {
	for _, menu := range []string{"results", "tabs"} {
		t.Run(menu, func(t *testing.T) {
			a, _ := newStatusTestApp(t, 180, 30)
			qp := NewQueryPanel(a, "Query")
			a.panels.SetActiveIndex(a.panels.AddPanel(qp))
			qp.setResult(newTestResult(1, false), false)
			a.focusPanels()
			a.draw()
			if menu == "results" {
				r := qp.results.Bounds()
				a.handleMouse(tcell.NewEventMouse(r.X+4, r.Y+2, tcell.Button2, tcell.ModNone))
				a.handleMouse(tcell.NewEventMouse(r.X+4, r.Y+2, tcell.ButtonNone, tcell.ModNone))
			} else {
				r := a.panels.Bounds()
				a.testClickAt(r.Right()-2, r.Y)
			}
			if !a.panels.OverlayActive() {
				t.Fatal("fixture did not open the panel menu")
			}
			resultsFocused := qp.resultsFocused
			for _, ev := range []*tcell.EventKey{
				tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone),
				tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModNone),
				tcell.NewEventKey(tcell.KeyTab, "", tcell.ModCtrl),
				tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModCtrl),
			} {
				a.handleKey(ev)
				a.draw()
				if a.focus != focusOnPanels || qp.resultsFocused != resultsFocused ||
					a.panels.ActivePanel() != qp || !a.panels.OverlayActive() {
					t.Fatal("Tab escaped an open panel menu into the main focus ring")
				}
			}
		})
	}
}

// With the explorer hidden, Ctrl+Tab and Ctrl+Shift+Tab cycle editor ↔ results only.
func TestHiddenExplorerIsSkippedByFocusCycles(t *testing.T) {
	a := newDragTestApp(t, 0)
	qp := NewQueryPanel(a, "Query 1")
	a.panels.AddPanel(qp)
	qp.setResult(newTestResult(1, false), false)
	a.hideExplorer()
	for _, cycle := range []func(){a.cycleFocus, a.cycleFocusReverse} {
		qp.setResultsFocused(false)
		cycle()
		if !qp.resultsFocused || a.focus != focusOnPanels || !a.explorerHidden() {
			t.Fatal("hidden-explorer focus cycle did not move from editor to results")
		}
		cycle()
		if qp.resultsFocused || a.focus != focusOnPanels || !a.explorerHidden() {
			t.Fatal("hidden-explorer focus cycle did not return to the editor")
		}
	}
}

func TestHiddenExplorerIsNotReopenedByTabFallback(t *testing.T) {
	a := newDragTestApp(t, 0)
	a.hideExplorer()
	a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	if !a.explorerHidden() || a.focus != focusOnPanels {
		t.Fatal("Tab from an empty panel area reopened the hidden explorer")
	}
}

// A connect while the explorer is hidden reveals it with the new root drawn,
// and leaves focus on the panels (connectServer's addServerRoot).
func TestConnectRevealsHiddenExplorer(t *testing.T) {
	a := newDragTestApp(t, 0)
	a.panels.AddPanel(NewQueryPanel(a, "Query 1"))
	a.hideExplorer()
	n := a.addServerRoot(&db.ServerConn{Opts: config.Connection{Server: "newsrv"}})
	if a.explorerHidden() || a.focus != focusOnPanels || a.explorer.view.Focused() {
		t.Fatal("connect did not reveal the explorer, or took focus from the panels")
	}
	if a.explorer.Selected() != n || a.explorer.view.Bounds().W == 0 {
		t.Fatal("new root not selected in a visible explorer")
	}
	a.explorer.Draw(a.screen)
	r := a.explorer.view.Bounds()
	var text strings.Builder
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			str, _, _ := a.screen.Get(x, y)
			text.WriteString(str)
		}
	}
	if !strings.Contains(text.String(), "newsrv") {
		t.Fatal("new server root not drawn")
	}
}

// View > Refresh is greyed while the explorer is hidden; Group by Schema is not.
func TestHiddenExplorerGreysViewRefresh(t *testing.T) {
	a := newDragTestApp(t, 0)
	menus := a.buildMenus()
	refresh := findMenuBarItem(t, menus, "View", "Refresh")
	if !refresh.Enabled() {
		t.Fatal("Refresh disabled with a visible selected node")
	}
	a.hideExplorer()
	if refresh.Enabled() {
		t.Fatal("Refresh enabled while the explorer is hidden")
	}
	if group := findMenuBarItem(t, menus, "View", "Group by Schema"); group.Enabled != nil && !group.Enabled() {
		t.Fatal("Group by Schema greyed while the explorer is hidden")
	}
}

// Ctrl+Tab (App.cycleFocus) steps Explorer → editor → results → Explorer when
// the panel has results.
func TestCycleFocusThreeWay(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	a.panels.AddPanel(qp)
	qp.setResult(newTestResult(1, false), false)

	a.focusExplorer()

	a.cycleFocus() // explorer -> editor
	if a.focus != focusOnPanels || qp.resultsFocused {
		t.Fatalf("after 1st cycleFocus: focus=%q resultsFocused=%v, want panels/false (editor)", a.focus, qp.resultsFocused)
	}

	a.cycleFocus() // editor -> results
	if a.focus != focusOnPanels || !qp.resultsFocused {
		t.Fatalf("after 2nd cycleFocus: focus=%q resultsFocused=%v, want panels/true (results)", a.focus, qp.resultsFocused)
	}

	a.cycleFocus() // results -> explorer
	if a.focus != focusOnExplorer {
		t.Fatalf("after 3rd cycleFocus: focus=%q, want explorer", a.focus)
	}
}

// Without results, it degrades to the Explorer/editor toggle.
func TestCycleFocusTwoWayWithoutResults(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	a.panels.AddPanel(qp)

	a.focusExplorer()

	a.cycleFocus() // explorer -> editor
	if a.focus != focusOnPanels {
		t.Fatalf("focus = %q, want panels", a.focus)
	}
	a.cycleFocus() // editor -> explorer directly: no results pane to stop at
	if a.focus != focusOnExplorer {
		t.Fatalf("focus = %q, want explorer (no results pane to cycle through)", a.focus)
	}
}

// A non-query panel (e.g. Object Explorer Details) degrades to the
// Explorer/panel toggle.
func TestCycleFocusTwoWayForNonQueryPanel(t *testing.T) {
	a := newTestApp()
	a.panels.AddPanel(NewDetailBrowser("Object Explorer Details"))

	a.focusExplorer()

	a.cycleFocus()
	if a.focus != focusOnPanels {
		t.Fatalf("focus = %q, want panels", a.focus)
	}
	a.cycleFocus()
	if a.focus != focusOnExplorer {
		t.Fatalf("focus = %q, want explorer", a.focus)
	}
}

// Ctrl+Shift+Tab: Explorer → Results → Editor → Explorer.
func TestCycleFocusReverseThreeWay(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	a.panels.AddPanel(qp)
	qp.setResult(newTestResult(1, false), false)

	a.focusExplorer()

	a.cycleFocusReverse() // explorer -> results
	if a.focus != focusOnPanels || !qp.resultsFocused {
		t.Fatalf("after 1st cycleFocusReverse: focus=%q resultsFocused=%v, want panels/true (results)", a.focus, qp.resultsFocused)
	}

	a.cycleFocusReverse() // results -> editor
	if a.focus != focusOnPanels || qp.resultsFocused {
		t.Fatalf("after 2nd cycleFocusReverse: focus=%q resultsFocused=%v, want panels/false (editor)", a.focus, qp.resultsFocused)
	}

	a.cycleFocusReverse() // editor -> explorer
	if a.focus != focusOnExplorer {
		t.Fatalf("after 3rd cycleFocusReverse: focus=%q, want explorer", a.focus)
	}
}

// The reverse of TestCycleFocusTwoWayWithoutResults.
func TestCycleFocusReverseTwoWayWithoutResults(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	a.panels.AddPanel(qp)

	a.focusExplorer()

	a.cycleFocusReverse() // explorer -> editor directly: no results to stop at
	if a.focus != focusOnPanels || qp.resultsFocused {
		t.Fatalf("focus=%q resultsFocused=%v, want panels/false (editor)", a.focus, qp.resultsFocused)
	}
	a.cycleFocusReverse() // editor -> explorer
	if a.focus != focusOnExplorer {
		t.Fatalf("focus = %q, want explorer", a.focus)
	}
}

// Forward then reverse the same number of times returns to the start, so the
// two are true inverses.
func TestCycleFocusThenReverseReturnsToStart(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	a.panels.AddPanel(qp)
	qp.setResult(newTestResult(1, false), false)
	a.focusExplorer()

	a.cycleFocus() // explorer -> editor
	if a.focus != focusOnPanels || qp.resultsFocused {
		t.Fatalf("after cycleFocus: focus=%q resultsFocused=%v, want panels/false", a.focus, qp.resultsFocused)
	}
	a.cycleFocusReverse() // editor -> explorer
	if a.focus != focusOnExplorer {
		t.Fatalf("after cycleFocusReverse: focus=%q, want explorer", a.focus)
	}
}

// Ctrl+Shift+Right/Left (nextPanel/prevPanel) re-sync the new panel's
// Activatable state to a.focus: switching while Explorer has focus must not
// make the new panel look focused (see syncActivePanelFocus).
func TestNextPrevPanelSyncActiveFocusFromExplorer(t *testing.T) {
	a := newTestApp()
	qp1 := NewQueryPanel(a, "Query 1")
	qp2 := NewQueryPanel(a, "Query 2")
	a.panels.AddPanel(qp1)
	a.panels.AddPanel(qp2)

	a.focusExplorer()
	if qp1.active {
		t.Fatalf("qp1.active = true right after focusExplorer, want false")
	}

	a.nextPanel()
	if a.panels.ActiveIndex() != 1 {
		t.Fatalf("ActiveIndex = %d, want 1 after nextPanel", a.panels.ActiveIndex())
	}
	if qp2.active {
		t.Fatalf("qp2.active = true after nextPanel while explorer has focus, want false")
	}
	if a.focus != focusOnExplorer {
		t.Fatalf("focus = %q after nextPanel, want explorer (unchanged)", a.focus)
	}

	a.prevPanel()
	if a.panels.ActiveIndex() != 0 {
		t.Fatalf("ActiveIndex = %d, want 0 after prevPanel", a.panels.ActiveIndex())
	}
	if qp1.active {
		t.Fatalf("qp1.active = true after prevPanel while explorer has focus, want false")
	}
}

// Switching while a panel has focus keeps the new one focused.
func TestNextPanelKeepsActiveFocusFromPanels(t *testing.T) {
	a := newTestApp()
	qp1 := NewQueryPanel(a, "Query 1")
	qp2 := NewQueryPanel(a, "Query 2")
	a.panels.AddPanel(qp1)
	a.panels.AddPanel(qp2)

	a.focusPanels()
	a.nextPanel()
	if !qp2.active {
		t.Fatalf("qp2.active = false after nextPanel while panels have focus, want true")
	}
	if a.focus != focusOnPanels {
		t.Fatalf("focus = %q after nextPanel, want panels", a.focus)
	}
}

// Ctrl+0..9 (jumpToPanel) switches to that index from the left; out-of-range is
// a no-op.
func TestJumpToPanelByDigit(t *testing.T) {
	a := newTestApp()
	a.panels.AddPanel(NewDetailBrowser("Object Explorer Details")) // index 0
	qp1 := NewQueryPanel(a, "Query 1")
	a.panels.AddPanel(qp1) // index 1
	a.focusPanels()

	a.jumpToPanel(1)
	if a.panels.ActiveIndex() != 1 {
		t.Fatalf("ActiveIndex = %d, want 1", a.panels.ActiveIndex())
	}
	if !qp1.active {
		t.Fatalf("qp1.active = false after jumpToPanel(1) while panels have focus, want true")
	}

	a.jumpToPanel(0)
	if a.panels.ActiveIndex() != 0 {
		t.Fatalf("ActiveIndex = %d, want 0 (Object Explorer Details)", a.panels.ActiveIndex())
	}

	a.jumpToPanel(9) // out of range — only 2 panels exist
	if a.panels.ActiveIndex() != 0 {
		t.Fatalf("ActiveIndex = %d after out-of-range jumpToPanel(9), want unchanged 0", a.panels.ActiveIndex())
	}
}

// editorHasFocus/resultsHasFocus across every active/resultsFocused
// combination; they decide which sub-region's bar is highlighted (see
// syncFocusVisuals).
func TestQueryPanelFocusHelpers(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")

	cases := []struct {
		active, resultsFocused  bool
		wantEditor, wantResults bool
	}{
		{false, false, false, false},
		{false, true, false, false},
		{true, false, true, false},
		{true, true, false, true},
	}
	for _, c := range cases {
		qp.active = c.active
		qp.resultsFocused = c.resultsFocused
		if got := qp.editorHasFocus(); got != c.wantEditor {
			t.Errorf("active=%v resultsFocused=%v: editorHasFocus() = %v, want %v", c.active, c.resultsFocused, got, c.wantEditor)
		}
		if got := qp.resultsHasFocus(); got != c.wantResults {
			t.Errorf("active=%v resultsFocused=%v: resultsHasFocus() = %v, want %v", c.active, c.resultsFocused, got, c.wantResults)
		}
	}
}

// A frame drawn after focus leaves the query editor, or with a dialog open over
// it, shows no terminal cursor.
// The editor shows it while it draws active and nothing hid it afterwards, so
// it stayed at the abandoned caret on every later frame (Ctrl+Tab to the
// Explorer; Connect's Custom Properties after Tab). App.draw hides it first.
func TestCursorHiddenOnceTheEditorLosesFocus(t *testing.T) {
	a := &App{cfg: &config.Config{}}
	scr := tuikittest.NewScreen(110, 40)
	a.setScreen(presentingScreen{scr})
	a.buildUI()
	a.layoutAll()
	a.newQueryPanel()

	a.draw()
	if _, _, visible := scr.Cursor(); !visible {
		t.Fatal("setup: the focused query editor drew no cursor")
	}
	a.focusExplorer()
	a.draw()
	if x, y, visible := scr.Cursor(); visible {
		t.Errorf("cursor still shown at %d,%d with the Explorer focused", x, y)
	}

	// A modal dialog over the still-focused editor has the keyboard: the
	// editor's caret must not blink inside it.
	a.focusPanels()
	a.helpDialog().Show()
	a.modals.Sync()
	a.draw()
	if x, y, visible := scr.Cursor(); visible {
		t.Errorf("cursor shown at %d,%d under the open Help dialog", x, y)
	}
}

// presentingScreen lets App.draw run against a tuikittest.Screen, which draws
// but has no terminal to present to (Show).
type presentingScreen struct{ *tuikittest.Screen }

func (presentingScreen) Show() {}
