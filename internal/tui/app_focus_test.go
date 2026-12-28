package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

type reviewResizeScreen struct{ *tuikittest.Screen }

type workspaceFocusProbe struct {
	*QueryPanel
	activations []bool
	// explorerFocused is Explorer's focus at each SetActive delivery, which
	// pins the order of App's root focus calls.
	explorerFocused []bool
}

func (p *workspaceFocusProbe) SetActive(active bool) {
	p.activations = append(p.activations, active)
	p.explorerFocused = append(p.explorerFocused, p.app.explorer.view.Focused())
	p.QueryPanel.SetActive(active)
}

func TestWorkspaceFocusHasOneActivationOwner(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 30)
	first := &workspaceFocusProbe{QueryPanel: NewQueryPanel(a, "First")}
	second := &workspaceFocusProbe{QueryPanel: NewQueryPanel(a, "Second")}
	a.jumpToPanel(a.panels.AddPanel(first))
	secondIndex := a.panels.AddPanel(second)
	for _, step := range []struct {
		name   string
		run    func()
		panel  *workspaceFocusProbe
		active bool
	}{
		{"focus panels", a.focusPanels, first, true},
		{"next panel", a.nextPanel, second, true},
		{"focus explorer", a.focusExplorer, second, false},
		{"previous panel", a.prevPanel, first, false},
		{"jump from explorer", func() { a.jumpToPanel(secondIndex) }, second, false},
		{"return to panels", a.focusPanels, second, true},
	} {
		first.activations, second.activations = nil, nil
		first.explorerFocused, second.explorerFocused = nil, nil
		step.run()
		if a.panels.ActivePanel() != step.panel || step.panel.editor.Focused() != step.active {
			t.Fatalf("%s: selected editor did not receive workspace focus", step.name)
		}
		if !slices.Equal(step.panel.activations, []bool{step.active}) {
			t.Fatalf("%s: duplicated activation delivery: %v", step.name, step.panel.activations)
		}
		// Entering the panels blurs Explorer before the active panel's
		// SetActive(true); entering Explorer focuses it before SetActive(false).
		if !slices.Equal(step.panel.explorerFocused, []bool{!step.active}) {
			t.Fatalf("%s: Explorer focus during SetActive(%v) = %v, want %v",
				step.name, step.active, step.panel.explorerFocused, !step.active)
		}
		if a.panels.Focused() != step.active || a.explorer.view.Focused() == step.active {
			t.Fatalf("%s: root selection out of step with the active panel", step.name)
		}
	}
}

func TestEmbeddedPlanResizeRetainsOnlyVisibleFocusedCaret(t *testing.T) {
	for _, hidden := range []bool{false, true} {
		t.Run(fmt.Sprintf("hidden=%v", hidden), func(t *testing.T) {
			a, s := newStatusTestApp(t, 140, 32)
			qp := NewQueryPanel(a, "Query")
			a.jumpToPanel(a.panels.AddPanel(qp))
			a.focusPanels()
			qp.setResult(newTestResult(1, false), false)
			plan := loadTestPlan(t)
			plan.XML = "<!--" + strings.Repeat("x", 73) + "-->\n<ShowPlanXML/>"
			qp.planView = qp.newPlanView()
			qp.planView.SetPlan(plan)
			qp.bindResultTabs(0)
			qp.tabs.SetActiveIndex(1)
			qp.setResultsFocused(true)
			clickPlanViewTab(t, qp.planView, "XML", qp.HandleMouse)
			qp.planView.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModNone))
			if hidden {
				qp.tabs.SetActiveIndex(0)
			}
			s.SetSize(90, 32)
			a.layoutAll()
			if hidden {
				qp.setResultsFocused(false)
				qp.tabs.SetActiveIndex(1)
			}
			a.draw()
			if hidden {
				visible := false
				for y := range 30 {
					visible = visible || strings.Contains(s.Row(y), "<ShowPlanXML")
				}
				if !visible {
					t.Fatal("resizing Results scrolled the hidden plan XML sideways")
				}
			} else if _, _, shown := s.Cursor(); !shown {
				t.Fatal("visible focused XML stopped retaining its caret")
			}
		})
	}
}

func TestSwitchingResizedReadOnlyEditorsFromExplorerPreservesViewport(t *testing.T) {
	for _, kind := range []string{"plan", "live-plan", "definition"} {
		for _, action := range []string{"next", "previous", "jump"} {
			t.Run(kind+"/"+action, func(t *testing.T) {
				a, s := newStatusTestApp(t, 140, 26)
				var panel layout.Panel
				marker := "<ShowPlanXML"
				plan := loadTestPlan(t)
				plan.XML = "<!--" + strings.Repeat("x", 73) + "-->\n<ShowPlanXML/>"
				switch kind {
				case "plan":
					panel = NewPlanPanel(a, "Plan", plan)
				case "live-plan":
					lp := newLivePlanPanel(a, nil, 1)
					lp.planView.SetPlan(plan)
					panel = lp
				case "definition":
					d := a.newDetailBrowser()
					t.Cleanup(d.Close)
					d.prepareObjectPane(a, &explorerNode{data: nodeData{Type: NodeStoredProcedure}})
					d.objectPane.definition.SetText("--" + strings.Repeat("x", 78) + "\nSELECT 1\nGO")
					panel, marker = d, "GO"
				}
				i := a.panels.AddPanel(panel)
				a.jumpToPanel(i)
				a.focusPanels()
				if kind != "definition" {
					switch p := panel.(type) {
					case *PlanPanel:
						clickPlanViewTab(t, p.planView, "XML", p.HandleMouse)
					case *LivePlanPanel:
						clickPlanViewTab(t, p.planView, "XML", p.HandleMouse)
					}
				}
				panel.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModNone))
				a.nextPanel()
				a.focusExplorer()
				s.SetSize(100, 26)
				a.layoutAll()
				switch action {
				case "next":
					for a.panels.ActiveIndex() != i {
						a.nextPanel()
					}
				case "previous":
					a.prevPanel()
				case "jump":
					a.jumpToPanel(i)
				}
				a.draw()
				visible := false
				for y := range 24 {
					visible = visible || strings.Contains(s.Row(y), marker)
				}
				if a.panels.ActivePanel() != panel || a.panels.Focused() || !visible {
					t.Fatal("unfocused read-only editor relayout hid the original left edge")
				}
			})
		}
	}
}

func TestFocusingHiddenExplorerPreservesQueryViewport(t *testing.T) {
	a, s := newStatusTestApp(t, 120, 26)
	qp := NewQueryPanel(a, "Query")
	qp.editor.SetText("--" + strings.Repeat("x", 98) + "\nSELECT 1\nGO")
	a.jumpToPanel(a.panels.AddPanel(qp))
	a.hideExplorer()
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModNone))
	if _, col := qp.editor.ScrollPos(); col != 0 {
		t.Fatal("control editor was not showing its left edge")
	}
	a.focusExplorer()
	if a.panels.Focused() || qp.editor.Focused() || a.explorerHidden() {
		t.Fatal("Object Explorer did not take focus and become visible")
	}
	if _, col := qp.editor.ScrollPos(); col != 0 {
		t.Fatalf("focus-changing Explorer reveal scrolled query to %d", col)
	}
	a.draw()
	if !strings.Contains(s.Row(qp.editor.Bounds().Y+2), "GO") {
		t.Fatal("focusing Explorer hid the short SQL lines")
	}
}

func TestSwitchingResizedQueryFromExplorerPreservesHorizontalViewport(t *testing.T) {
	for _, action := range []string{"next", "previous", "jump"} {
		t.Run(action, func(t *testing.T) {
			a, s := newStatusTestApp(t, 140, 26)
			qp := NewQueryPanel(a, "Query")
			qp.editor.SetText("--" + strings.Repeat("x", 78) + "\nSELECT 1\nGO")
			i := a.panels.AddPanel(qp)
			a.jumpToPanel(i)
			a.focusPanels()
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModNone))
			a.nextPanel()
			a.focusExplorer()
			s.SetSize(100, 26)
			a.layoutAll()
			switch action {
			case "next":
				for a.panels.ActiveIndex() != i {
					a.nextPanel()
				}
			case "previous":
				a.prevPanel()
			case "jump":
				a.jumpToPanel(i)
			}
			if a.panels.ActivePanel() != qp || qp.editor.Focused() || a.panels.Focused() {
				t.Fatal("tab switch changed real keyboard focus")
			}
			if _, col := qp.editor.ScrollPos(); col != 0 {
				t.Fatalf("unfocused tab relayout scrolled horizontally to %d", col)
			}
			a.draw()
			r := qp.editor.Bounds()
			if !strings.Contains(s.Row(r.Y+2), "GO") {
				t.Fatal("returning to the unfocused tab hid its short SQL lines")
			}
		})
	}
}

func TestRightWorkspaceFrameTracksLayoutAndRealFocus(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	a, s := newStatusTestApp(t, 100, 30)
	check := func(focused bool) {
		t.Helper()
		a.draw()
		r := a.panels.Bounds()
		if r != a.explorerSplit.SecondRect() {
			t.Fatal("frame changed the splitter's outer workspace rectangle")
		}
		style := theme.StyleBorder()
		if focused {
			style = theme.StyleActiveBorder()
		}
		type point struct {
			x, y  int
			ch    rune
			style tcell.Style
		}
		// The left edge is the splitter bar the explorer's frame shares, which
		// belongs to whichever frame is focused: its ends are that frame's
		// corners, so the other frame's border is not drawn focused. Once the
		// explorer is hidden it is the panels' own.
		left := []point{{r.X, r.Y, '┐', theme.StyleActiveBorder()}, {r.X, r.Bottom() - 1, '┘', theme.StyleActiveBorder()}}
		if focused {
			left = []point{{r.X, r.Y, '┌', theme.StyleActiveBorder()}, {r.X, r.Bottom() - 1, '└', theme.StyleActiveBorder()}}
		}
		if a.explorerHidden() {
			left = []point{{r.X, r.Y, '┌', style}, {r.X, r.Bottom() - 1, '└', style}}
		}
		for _, p := range append(left,
			point{r.Right() - 1, r.Y, '┐', style}, point{r.Right() - 1, r.Bottom() - 1, '┘', style},
			point{r.X + r.W/2, r.Bottom() - 1, '─', style},
		) {
			if s.RuneAt(p.x, p.y) != p.ch || s.StyleAt(p.x, p.y) != p.style {
				t.Fatalf("workspace frame/focus missing at (%d,%d), bounds %v", p.x, p.y, r)
			}
		}
		if r.W > 10 && r.H > 3 && a.panels.ActivePanel() != nil {
			// Without focus the selected tab is the last-active tab.
			titleStyle := theme.StyleTabLastActive()
			if focused {
				titleStyle = theme.StyleTitleActive()
			}
			// The panel header is a static info bar where the palette has one.
			if s.StyleAt(r.X+2, r.Y) != titleStyle ||
				s.StyleAt(r.X+2, r.Y+1) != theme.StylePanelTitle(focused) {
				t.Fatal("selected workspace tab and panel header must share the real focus style")
			}
		}
	}
	check(false)
	for _, palette := range []theme.Palette{theme.Default, theme.Light, theme.MC, theme.MCRetro, theme.Classic, theme.Norton} {
		theme.SetPalette(palette)
		for _, size := range []core.Rect{{W: 100, H: 30}, {W: 60, H: 18}, {W: 20, H: 5}} {
			s.SetSize(size.W, size.H)
			a.layoutAll()
			a.focusExplorer()
			check(false)
			a.focusPanels()
			check(true)
			a.hideExplorer()
			check(true)
			if a.panels.Bounds().X != 0 {
				t.Fatal("collapsed explorer left a redundant workspace inset")
			}
			a.showExplorer()
			check(true)
		}
	}
	a.panels.RemovePanel(0)
	s.SetSize(100, 30)
	a.layoutAll()
	a.focusExplorer()
	check(false)
	a.focusPanels()
	check(true)
}

func (*reviewResizeScreen) Sync()                    {}
func (*reviewResizeScreen) Show()                    {}
func (*reviewResizeScreen) Fini()                    {}
func (*reviewResizeScreen) EventQ() chan tcell.Event { return nil }

func reviewSizedTableApp(t *testing.T) (*App, *explorerNode, *explorerNode, *tuikittest.Screen) {
	t.Helper()
	sc, _ := newGConn(t, tablePaneResponses()...)
	tree := parentRouterTree(t)
	a := tree.a
	a.setScreen(nil)
	a.connections = append(a.connections, sc)
	node := tablePaneNode(nodeData{conn: sc})
	a.explorer.SetChildren(tree.root, []*explorerNode{node})
	a.explorer.tree.Select(node)
	browser := a.detailBrowser
	t.Cleanup(browser.Close)
	drainUntil(t, a, func() bool {
		return browser.objectPane != nil && browser.run.Idle() && browser.objectPane.child.run.Idle()
	}, "Table Details")
	screen := tuikittest.NewScreen(100, 30)
	a.setScreen(&reviewResizeScreen{screen})
	a.layoutAll()
	a.focusPanels()
	return a, node, tree.root, screen
}

func TestReviewCompactFolderTabsAcceptKeyboardNavigation(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	theme.SetPalette(theme.MCRetro)
	for _, h := range []int{16, 14} {
		t.Run(fmt.Sprint(h), func(t *testing.T) {
			a, owner, _, screen := reviewSizedTableApp(t)
			screen.SetSize(100, h)
			a.handleEvent(tcell.NewEventResize(100, h))
			a.draw()
			browser := a.detailBrowser
			p := browser.objectPane
			r := p.tabs.Rects().Tabs
			if r.H != 1 || !strings.Contains(screen.Row(r.Y), "Columns") || browser.grid.Bounds().W != 0 {
				t.Fatal("compact Details did not render native tabs without a selector")
			}
			a.handleEvent(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
			drainUntil(t, a, p.child.run.Idle, "compact Keys tab")
			if p.child.currentNode.data.Type != NodeKeys || a.explorer.Selected() != owner || p.focusGroup.Selected() != objectSummary {
				t.Fatal("compact paging changed the owner or stole summary focus")
			}
			a.handleEvent(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
			if a.panels.Focused() {
				t.Fatal("first summary row did not return focus to Explorer")
			}
		})
	}
}

func TestReviewCompactSummaryDoesNotActivateHiddenSelectorData(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	theme.SetPalette(theme.MCRetro)
	a, owner, _, screen := reviewSizedTableApp(t)
	browser := a.detailBrowser
	selectTablePaneFolder(browser, slices.IndexFunc(browser.rowObjs, func(n nodeData) bool { return n.Type == NodeKeys }))
	child := browser.objectPane.child
	drainUntil(t, a, func() bool { return child.run.Idle() }, "Keys")
	selected := browser.objectPane.tabs.ActiveIndex()
	current := child.currentNode
	screen.SetSize(100, 14)
	a.handleEvent(tcell.NewEventResize(100, 14))
	if browser.grid.Bounds().H != 0 || browser.grid.Focused() || browser.grid.SelectedRowCount() != 0 ||
		!browser.objectPane.summary.Focused() {
		t.Fatal("compact summary exposed a hidden selector or lost focus")
	}
	for _, key := range []tcell.Key{tcell.KeyDown, tcell.KeyHome, tcell.KeyEnd, tcell.KeyPgUp, tcell.KeyPgDn} {
		a.handleEvent(tcell.NewEventKey(key, "", 0))
		if browser.grid.SelectedRowCount() != 0 || child.currentNode != current || a.explorer.Selected() != owner {
			t.Fatal("parent-only navigation selected or activated an invisible data row")
		}
	}
	screen.SetSize(100, 30)
	a.handleEvent(tcell.NewEventResize(100, 30))
	if browser.objectPane.tabs.ActiveIndex() != selected || child.currentNode != current {
		t.Fatal("compact resize lost the accepted tab or current child")
	}
}

func TestReviewCompactResizePreservesHostedChildOverlay(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	theme.SetPalette(theme.MCRetro)
	for _, resize := range []bool{false, true} {
		for _, showValue := range []bool{false, true} {
			t.Run(fmt.Sprintf("resize=%v/value=%v", resize, showValue), func(t *testing.T) {
				a, owner, _, screen := reviewSizedTableApp(t)
				browser := a.detailBrowser
				browser.FocusEntry(true)
				a.handleEvent(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl))
				if !browser.OverlayActive() {
					t.Fatal("hosted child cell menu did not open")
				}
				if resize {
					screen.SetSize(100, 14)
					a.handleEvent(tcell.NewEventResize(100, 14))
				}
				if showValue {
					a.handleEvent(tcell.NewEventKey(tcell.KeyEnter, "", 0))
					if browser.objectPane.child.grid.Sort().Column != "" || !browser.OverlayActive() {
						t.Fatal("resize changed Show Value into a different menu action")
					}
				}
				a.handleEvent(tcell.NewEventKey(tcell.KeyEscape, "", 0))
				if browser.OverlayActive() || a.explorer.Selected() != owner {
					t.Fatal("overlay did not dismiss without navigating away")
				}
				if resize && browser.grid.SelectedRowCount() != 0 {
					t.Fatal("closing the overlay exposed hidden selector data")
				}
			})
		}
	}
}

func TestReviewUndersizeAppBlocksHiddenInput(t *testing.T) {
	for _, size := range [][2]int{{10, 4}, {19, 30}, {100, 4}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			a, owner, _, screen := reviewSizedTableApp(t)
			browser := a.detailBrowser
			row := browser.objectPane.summary.FocusedRow()
			refreshes := 0
			browser.OnRefresh = func() { refreshes++ }
			screen.SetSize(size[0], size[1])
			a.handleEvent(tcell.NewEventResize(size[0], size[1]))
			for _, key := range []tcell.Key{tcell.KeyDown, tcell.KeyEnter, tcell.KeyF5, tcell.KeyCtrlC, tcell.KeyCtrlV} {
				a.handleEvent(tcell.NewEventKey(key, "", 0))
			}
			if browser.objectPane.summary.FocusedRow() != row || browser.currentNode != owner ||
				a.explorer.Selected() != owner || refreshes != 0 || a.activeClipboardTarget() != nil {
				t.Fatal("undersize App accepted offscreen navigation, refresh or clipboard input")
			}
			a.draw()
			if !strings.HasPrefix(screen.Row(0), "Resize") {
				t.Fatal("undersize App did not explain how to restore the UI")
			}
			screen.SetSize(100, 30)
			a.handleEvent(tcell.NewEventResize(100, 30))
			a.handleEvent(tcell.NewEventKey(tcell.KeyDown, "", 0))
			if browser.objectPane.summary.FocusedRow() == row {
				t.Fatal("normal navigation was not restored after growing the terminal")
			}
		})
	}
}

func TestReviewUndersizeAppPreservesEscapeAndQuit(t *testing.T) {
	a, _, _, screen := reviewSizedTableApp(t)
	help := a.helpDialog()
	help.Show()
	a.modals.Sync()
	screen.SetSize(10, 4)
	a.handleEvent(tcell.NewEventResize(10, 4))
	a.handleEvent(tcell.NewEventKey(tcell.KeyEscape, "", 0))
	if help.Visible() {
		t.Fatal("small terminal trapped an already open dialog")
	}
	if quit, _ := a.handleEvent(tcell.NewEventKey(tcell.KeyCtrlQ, "", 0)); !quit {
		t.Fatal("small terminal trapped the application's quit shortcut")
	}
}

// Ctrl+Q with unsaved work below the minimum size opens the Save prompt where
// it cannot be drawn: the hint must say a dialog is waiting and how to back
// out, Tab/Enter must not answer the invisible prompt, Escape cancels it with
// the work kept, and growing the terminal shows the prompt still asking.
func TestReviewUndersizeDirtyQuitShowsWaitingDialog(t *testing.T) {
	for _, size := range [][2]int{{19, 4}, {10, 4}, {100, 4}, {19, 30}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			a, _, _, screen := reviewSizedTableApp(t)
			// newTestApp installs the prompt without registering it; the
			// real one is in the Stack, which routes keys and the hint.
			a.modals.Register(a.confirmDialog())
			panel := NewQueryPanel(a, "Script")
			a.panels.SetActiveIndex(a.panels.AddPanel(panel))
			panel.editor.SetText("SELECT 1")
			screen.SetSize(size[0], size[1])
			a.handleEvent(tcell.NewEventResize(size[0], size[1]))
			a.draw()
			if strings.Contains(screenText(screen, size[1]), "Esc") {
				t.Fatal("undersize hint mentioned a dialog with none open")
			}
			if quit, _ := a.handleEvent(tcell.NewEventKey(tcell.KeyCtrlQ, "", 0)); quit || !a.confirmDialog().Visible() {
				t.Fatal("dirty Ctrl+Q did not open the unsaved-work prompt")
			}
			for _, key := range []tcell.Key{tcell.KeyTab, tcell.KeyEnter, tcell.KeyRight, tcell.KeyEnter} {
				if quit, _ := a.handleEvent(tcell.NewEventKey(key, "", 0)); quit {
					t.Fatalf("%v answered the hidden prompt and quit", key)
				}
			}
			if !a.confirmDialog().Visible() || a.wake.Closed() {
				t.Fatal("hidden keys answered the invisible prompt")
			}
			a.draw()
			text := screenText(screen, size[1])
			if !strings.HasPrefix(screen.Row(0), "Resize") ||
				(size[0] >= 19 && !strings.Contains(text, "Esc")) {
				t.Fatalf("undersize screen gave no sign of the waiting prompt:\n%s", text)
			}
			screen.SetSize(100, 30)
			a.handleEvent(tcell.NewEventResize(100, 30))
			a.draw()
			if !a.confirmDialog().Visible() || !strings.Contains(screenText(screen, 30), "unsaved changes") {
				t.Fatal("growing the terminal did not show the pending prompt")
			}
			screen.SetSize(size[0], size[1])
			a.handleEvent(tcell.NewEventResize(size[0], size[1]))
			a.handleEvent(tcell.NewEventKey(tcell.KeyEscape, "", 0))
			if a.confirmDialog().Visible() || a.wake.Closed() || !panel.Dirty() {
				t.Fatal("Escape did not cancel the quit with the work kept")
			}
			a.draw()
			if strings.Contains(screenText(screen, size[1]), "Esc") {
				t.Fatal("hint still reports a dialog after Escape closed it")
			}
		})
	}
}

// screenText joins the first h rows of s.
func screenText(s interface{ Row(int) string }, h int) string {
	rows := make([]string, h)
	for y := range h {
		rows[y] = s.Row(y)
	}
	return strings.Join(rows, "\n")
}

func TestReviewUndersizeAppRejectsBufferedPaste(t *testing.T) {
	a, _, _, screen := reviewSizedTableApp(t)
	panel := NewQueryPanel(a, "Script")
	a.panels.SetActiveIndex(a.panels.AddPanel(panel))
	a.focusPanels()
	target, token := a.activeClipboardTarget(), clipboardTargetToken(a.modals.Top())
	a.handleEvent(tcell.NewEventPaste(true))
	a.handleEvent(tcell.NewEventKey(tcell.KeyRune, "hidden", 0))
	screen.SetSize(10, 4)
	a.handleEvent(tcell.NewEventResize(10, 4))
	a.handleEvent(tcell.NewEventPaste(false))
	a.clip().Deliver(target, token, "late delivery")
	if panel.editor.Text() != "" {
		t.Fatal("buffered terminal or asynchronous paste edited an offscreen editor")
	}
	screen.SetSize(100, 30)
	a.handleEvent(tcell.NewEventResize(100, 30))
	a.handleEvent(tcell.NewEventPaste(true))
	a.handleEvent(tcell.NewEventKey(tcell.KeyRune, "restored", 0))
	a.handleEvent(tcell.NewEventPaste(false))
	if panel.editor.Text() != "restored" {
		t.Fatal("normal bracketed paste was not restored after growing the terminal")
	}
}

func TestReviewUndersizeMouseRequiresFreshPress(t *testing.T) {
	for _, startedOutside := range []bool{false, true} {
		t.Run(fmt.Sprint(startedOutside), func(t *testing.T) {
			a, owner, _, screen := reviewSizedTableApp(t)
			browser := a.detailBrowser
			grid := browser.objectPane.child.grid
			r := grid.Bounds()
			if startedOutside {
				a.handleEvent(tcell.NewEventMouse(r.X+1, r.Y+2, tcell.Button1, 0))
			}
			// Resize neither changes the selected root region nor activates
			// the other one: the panels stay selected and Explorer blurred.
			rootUnchanged := func(when string) {
				t.Helper()
				if !a.panels.Focused() || a.explorer.view.Focused() || !browser.active {
					t.Fatalf("%s: resize changed the selected root region", when)
				}
			}
			rootUnchanged("before resize")
			screen.SetSize(10, 4)
			a.handleEvent(tcell.NewEventResize(10, 4))
			rootUnchanged("after shrinking")
			a.handleEvent(tcell.NewEventMouse(1, 2, tcell.Button1, 0))
			if a.explorer.Selected() != owner || browser.currentNode != owner {
				t.Fatal("undersize press activated hidden Explorer or Details content")
			}
			rootUnchanged("after an undersize press")
			screen.SetSize(100, 30)
			a.handleEvent(tcell.NewEventResize(100, 30))
			rootUnchanged("after growth")
			r = grid.Bounds()
			a.handleEvent(tcell.NewEventMouse(r.X+1, r.Y, tcell.Button1, 0))
			if grid.Sort().Column != "" {
				t.Fatal("held undersize press activated the newly visible header")
			}
			rootUnchanged("after the held press moved")
			a.handleEvent(tcell.NewEventMouse(r.X+1, r.Y, tcell.ButtonNone, 0))
			a.handleEvent(tcell.NewEventMouse(r.X+1, r.Y, tcell.Button1, 0))
			a.handleEvent(tcell.NewEventMouse(r.X+1, r.Y, tcell.ButtonNone, 0))
			if grid.Sort().Column != "Name" {
				t.Fatal("fresh visible header click was not restored after release")
			}
		})
	}
}

func TestTabRemovesInactiveExplorerSelectionHighlight(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	for name, palette := range map[string]theme.Palette{
		"Dark": theme.Default, "Light": theme.Light, "MC": theme.MC, "MCRetro": theme.MCRetro, "Classic": theme.Classic, "Norton": theme.Norton,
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
				if st, ok := theme.StyleTreeInactiveSelected(); ok {
					want = st
				}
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
				if !a.panels.Focused() || a.explorer.view.Focused() ||
					!a.detailBrowser.grid.Focused() || !strings.Contains(s.Row(29), "2Enter") {
					t.Fatal("Tab did not enter Details with exclusive focus")
				}
				a.handleKey(tcell.NewEventKey(tc.key, "", tc.mod))
				a.draw()
				if a.panels.Focused() || !a.explorer.view.Focused() ||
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
	if !a.panels.Focused() || qp.editor.Text() == sql {
		t.Fatal("Tab left the editor instead of indenting SQL")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModNone))
	if !a.panels.Focused() || qp.editor.Text() != sql {
		t.Fatal("Shift+Tab left the editor instead of restoring SQL indentation")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModNone))
	if !a.panels.Focused() || qp.editor.Text() != sql {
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
				if !a.panels.Focused() || qp.resultsFocused != resultsFocused ||
					a.panels.ActivePanel() != qp || !a.panels.OverlayActive() {
					t.Fatal("Tab escaped an open panel menu into the main focus ring")
				}
			}
		})
	}
}

func TestRestoredPanelViewerOwnsKeysAboveExplorerFocus(t *testing.T) {
	for _, action := range []struct {
		name string
		key  tcell.Key
		mod  tcell.ModMask
	}{
		{"escape", tcell.KeyEscape, 0},
		{"down", tcell.KeyDown, 0},
		{"resize", tcell.KeyRight, tcell.ModCtrl},
		{"refresh", tcell.KeyF5, 0},
		{"no popup", tcell.KeyDown, 0},
	} {
		t.Run(action.name, func(t *testing.T) {
			a, _ := newStatusTestApp(t, 100, 30)
			onSelect := a.explorer.tree.OnSelect
			a.explorer.tree.OnSelect = nil
			root := a.explorer.AddRoot("server", nil)
			first := &explorerNode{label: "Databases", data: nodeData{Type: NodeDatabases}}
			second := &explorerNode{label: "Other", data: nodeData{Type: NodeDatabases, Name: "Other"}}
			root.Expanded = true
			a.explorer.SetChildren(root, []*explorerNode{first, second})
			a.explorer.tree.Select(first)
			a.explorer.tree.OnSelect = onSelect
			browser := a.detailBrowser
			browser.currentNode = first
			browser.showRows([]string{"Value"}, [][]string{{"retained value"}}, nil)
			first.flat = []*explorerNode{{label: "refresh must not clear this"}}
			qp := NewQueryPanel(a, "Query")
			a.panels.AddPanel(qp)
			a.focusPanels()
			a.draw()
			if action.name != "no popup" {
				browser.grid.ShowValue()
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModCtrl|tcell.ModShift))
			if a.panels.ActivePanel() != qp || a.panels.OverlayActive() {
				t.Fatal("background tab switch did not retain and hide the Details popup")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModCtrl))
			a.handleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModCtrl|tcell.ModShift))
			a.draw()
			if a.panels.Focused() || a.panels.ActivePanel() != browser ||
				a.explorer.Selected() != first || browser.currentNode != first {
				t.Fatal("fixture did not restore Details above unchanged Explorer focus")
			}
			if action.name != "no popup" && !browser.grid.OverlayActive() {
				t.Fatal("fixture lost the retained real Show Value viewer")
			}
			split := a.explorerSplit.SplitPos()
			a.handleKey(tcell.NewEventKey(action.key, "", action.mod))
			if action.name == "no popup" {
				if a.panels.Focused() || a.explorer.Selected() != second ||
					browser.currentNode != second {
					t.Fatal("normal Explorer keyboard navigation stopped following background tab switches")
				}
				return
			}
			if a.panels.Focused() || a.explorer.Selected() != first ||
				browser.currentNode != first || a.explorerSplit.SplitPos() != split ||
				len(first.flat) != 1 {
				t.Error("key reached Explorer behind its visible modal panel viewer")
			}
			if browser.grid.OverlayActive() != (action.name != "escape") {
				t.Error("Escape must dismiss the viewer; other modal keys must leave it open")
			}
		})
	}
}

func TestHiddenExplorerIsNotReopenedByTabFallback(t *testing.T) {
	a := newDragTestApp(t, 0)
	a.hideExplorer()
	a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	if !a.explorerHidden() || !a.panels.Focused() {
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
	if a.explorerHidden() || !a.panels.Focused() || a.explorer.view.Focused() {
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

// Hiding Explorer during an Explorer-origin drag cancels the payload and
// focuses the panels; the held press still belongs to Explorer, so motion
// resent over the now wider panels does not retarget it, the release drops
// nothing, and the existing release route clears the latches for a fresh press.
func TestHideExplorerCancelsExplorerDrag(t *testing.T) {
	a := newDragTestApp(t, 3)
	qp := NewQueryPanel(a, "Drop target")
	t.Cleanup(qp.Close)
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.layoutAll()
	const sql = "SELECT 1\nSELECT 2\nSELECT 3"
	qp.editor.SetText(sql)
	qp.editor.GoToLine(0)
	row, col := qp.editor.CursorPos()
	y := draggableChildRow(t, a)
	target := qp.editor.Bounds()
	a.handleMouse(tcell.NewEventMouse(dragTestLabelX, y, tcell.Button1, 0))
	a.handleMouse(tcell.NewEventMouse(target.X+2, target.Y+1, tcell.Button1, 0))
	if !a.drag.Active() || a.panels.Focused() {
		t.Fatal("setup: pointer did not start an Explorer drag with Explorer focused")
	}
	a.hideExplorer()
	if !a.explorerHidden() || a.drag.Armed() || a.drag.Active() {
		t.Fatal("hiding Explorer did not cancel the drag payload")
	}
	if !a.panels.Focused() || a.explorer.view.Focused() || !qp.active {
		t.Fatal("hiding Explorer did not focus the panels")
	}
	target = qp.editor.Bounds()
	a.handleMouse(tcell.NewEventMouse(target.X+12, target.Y+2, tcell.Button1, 0))
	a.handleMouse(tcell.NewEventMouse(target.X+12, target.Y+2, tcell.ButtonNone, 0))
	if qp.editor.Text() != sql || qp.editor.HasSelection() {
		t.Fatal("the cancelled drag dropped or the held press retargeted the editor")
	}
	if r, c := qp.editor.CursorPos(); r != row || c != col {
		t.Fatalf("held press moved the editor caret to %d,%d", r, c)
	}
	if a.drag.Armed() || a.drag.Active() || !a.explorerHidden() {
		t.Fatal("release re-armed the drag or revealed Explorer")
	}
	a.handleMouse(tcell.NewEventMouse(target.X+12, target.Y+2, tcell.Button1, 0))
	a.handleMouse(tcell.NewEventMouse(target.X+12, target.Y+2, tcell.ButtonNone, 0))
	if r, _ := qp.editor.CursorPos(); r == row {
		t.Fatal("a fresh press after the release did not reach the editor")
	}
}

// Run's startup order: buildUI, layoutAll, openStartupFile, then show and sync
// Connect. Below the minimum size layoutAll skips Explorer and panel bounds,
// and neither growth nor Connect's dismissal reapplies root focus: the startup
// query stays the focused panel with Explorer blurred throughout.
func TestUndersizeStartupFileKeepsPanelFocus(t *testing.T) {
	path := filepath.Join(t.TempDir(), "script.sql")
	if err := os.WriteFile(path, []byte("select 1;\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &App{cfg: &config.Config{}}
	a.wireTasks()
	screen := tuikittest.NewScreen(19, 5)
	a.setScreen(&reviewResizeScreen{screen})
	a.OpenAtStartup(path)
	a.buildUI()
	a.layoutAll()
	if !a.screenTooSmall() {
		t.Fatal("setup: 19x5 is not below the minimum size")
	}
	a.openStartupFile()
	qp := a.startupPanel
	if qp == nil {
		t.Fatal("setup: the startup file did not open a query panel")
	}
	t.Cleanup(qp.Close)
	startupFocused := func(when string) {
		t.Helper()
		if a.panels.ActivePanel() != qp || !qp.active || !a.panels.Focused() || a.explorer.view.Focused() {
			t.Fatalf("%s: startup query lost root focus (active=%v panels=%v explorer=%v)",
				when, qp.active, a.panels.Focused(), a.explorer.view.Focused())
		}
	}
	startupFocused("after openStartupFile")
	connect := a.connectDialog()
	connect.Show()
	a.modals.Sync()
	a.draw()
	startupFocused("with Connect open below the minimum")
	screen.SetSize(100, 30)
	a.handleEvent(tcell.NewEventResize(100, 30))
	a.draw()
	if !connect.Visible() {
		t.Fatal("setup: growth closed Connect")
	}
	startupFocused("after growth with Connect open")
	a.handleEvent(tcell.NewEventKey(tcell.KeyEscape, "", 0))
	a.modals.Sync()
	if connect.Visible() {
		t.Fatal("setup: Escape did not dismiss Connect")
	}
	startupFocused("after Connect dismissal")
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

// TestCtrlTabCycleDispatch characterizes Ctrl+Tab and Ctrl+Shift+Tab through
// App.handleKey. The ring is Object Explorer, then the active Query editor, then
// its results when qp.result != nil; a hidden Explorer is skipped and stays
// hidden, and a non-Query or missing panel is one panels stop. Each subtest
// walks the whole ring back to its start.
func TestCtrlTabCycleDispatch(t *testing.T) {
	const (
		explorer = "explorer"
		editor   = "editor"
		results  = "results"
		panels   = "panels"
	)
	type variant struct {
		name  string
		setup func(*App) *QueryPanel // nil: the active panel is not a Query
		inner []string               // the panels-side stops, forward order
	}
	newQuery := func(install func(*QueryPanel)) func(*App) *QueryPanel {
		return func(a *App) *QueryPanel {
			qp := NewQueryPanel(a, "Query 1")
			t.Cleanup(qp.Close)
			a.jumpToPanel(a.panels.AddPanel(qp))
			qp.editor.SetText("SELECT 1")
			if install != nil {
				install(qp)
			}
			return qp
		}
	}
	variants := []variant{
		{"row set", newQuery(func(qp *QueryPanel) { qp.setResult(newTestResult(1, false), false) }), []string{editor, results}},
		{"messages only", newQuery(func(qp *QueryPanel) { qp.setResult(newTestResult(0, false), false) }), []string{editor, results}},
		{"estimated plan", newQuery(func(qp *QueryPanel) { qp.setEstimatedPlan(testPlanResult(), false) }), []string{editor}},
		{"failed estimated plan", newQuery(func(qp *QueryPanel) {
			qp.setEstimatedPlan(&query.Result{Messages: query.ErrorMessages(errors.New("boom"))}, false)
		}), []string{editor, results}},
		{"no result", newQuery(nil), []string{editor}},
		{"non-query panel", func(*App) *QueryPanel { return nil }, []string{panels}},
		{"no active panel", func(a *App) *QueryPanel { a.panels.RemovePanel(0); return nil }, []string{panels}},
	}

	type press struct {
		reverse bool
		want    string
	}
	run := func(t *testing.T, w, h int, hidden bool, setup func(*App) *QueryPanel,
		start func(*App, *QueryPanel), presses []press) (*App, *QueryPanel) {
		t.Helper()
		a, _ := newStatusTestApp(t, w, h)
		qp := setup(a)
		a.layoutAll()
		if hidden {
			a.hideExplorer()
		} else {
			a.focusExplorer()
		}
		if start != nil {
			start(a, qp)
		}
		if qp != nil && qp.result != nil && !qp.resultsShown {
			t.Fatal("fixture did not show the results pane")
		}
		for i, p := range presses {
			mod := tcell.ModCtrl
			if p.reverse {
				mod |= tcell.ModShift
			}
			if a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", mod)) {
				t.Fatalf("press %d quit the App", i+1)
			}
			got := panels
			switch {
			case !a.panels.Focused():
				got = explorer
			case qp != nil && qp.resultsFocused:
				got = results
			case qp != nil:
				got = editor
			}
			if got != p.want {
				t.Fatalf("press %d (reverse=%v): focus at %s, want %s", i+1, p.reverse, got, p.want)
			}
			onExplorer := !a.panels.Focused()
			if a.explorer.view.Focused() != onExplorer || a.panels.Focused() == onExplorer {
				t.Fatalf("press %d: root focus calls out of step with panels focused=%v", i+1, a.panels.Focused())
			}
			if qp != nil && (qp.resultsHasFocus() != (got == results) || qp.editor.Text() != "SELECT 1") {
				t.Fatalf("press %d: Query focus visuals out of step, or the chord reached the editor", i+1)
			}
			if a.explorerHidden() != hidden {
				t.Fatalf("press %d: Explorer hidden=%v, want %v", i+1, a.explorerHidden(), hidden)
			}
		}
		return a, qp
	}
	// ring walks the full ring once from its first stop.
	ring := func(stops []string, reverse bool) []press {
		var out []press
		for i := range stops {
			next := (i + 1) % len(stops)
			if reverse {
				next = (len(stops) - 1 - i + len(stops)) % len(stops)
			}
			out = append(out, press{reverse, stops[next]})
		}
		return out
	}

	// Anchors folded here: TestCycleFocusThreeWay, TestCycleFocusReverseThreeWay,
	// TestCycleFocusTwoWayWithoutResults, TestCycleFocusReverseTwoWayWithoutResults,
	// TestCycleFocusTwoWayForNonQueryPanel and TestHiddenExplorerIsSkippedByFocusCycles.
	for _, hidden := range []bool{false, true} {
		t.Run(map[bool]string{false: "visible explorer", true: "hidden explorer"}[hidden], func(t *testing.T) {
			for _, v := range variants {
				t.Run(v.name, func(t *testing.T) {
					stops := v.inner
					if !hidden {
						stops = append([]string{explorer}, v.inner...)
					}
					for _, reverse := range []bool{false, true} {
						t.Run(map[bool]string{false: "forward", true: "reverse"}[reverse], func(t *testing.T) {
							run(t, 100, 30, hidden, v.setup, nil, ring(stops, reverse))
						})
					}
				})
			}
		})
	}

	// Formerly TestCycleFocusThenReverseReturnsToStart: the two directions are
	// inverses.
	t.Run("forward then reverse returns to start", func(t *testing.T) {
		run(t, 100, 30, false, variants[0].setup, nil,
			[]press{{false, editor}, {true, explorer}, {true, results}, {false, explorer}})
	})

	// Reverse leaves a focused results region for the editor even with a nil
	// result (a successful Estimated Plan shows the pane without one); forward
	// leaves it for Explorer, or wraps to the editor when Explorer is hidden.
	estimated := variants[2].setup
	focusResults := func(a *App, qp *QueryPanel) {
		if qp.result != nil || !qp.resultsShown {
			t.Fatal("fixture has a result, or no results pane")
		}
		a.focusPanels()
		qp.setResultsFocused(true)
	}
	t.Run("reverse from results with nil result", func(t *testing.T) {
		t.Run("visible explorer", func(t *testing.T) {
			run(t, 100, 30, false, estimated, focusResults, []press{{true, editor}, {true, explorer}})
		})
		t.Run("hidden explorer", func(t *testing.T) {
			run(t, 100, 30, true, estimated, focusResults, []press{{true, editor}, {true, editor}})
		})
	})
	t.Run("forward from results with nil result", func(t *testing.T) {
		t.Run("visible explorer", func(t *testing.T) {
			run(t, 100, 30, false, estimated, focusResults, []press{{false, explorer}, {false, editor}})
		})
		t.Run("hidden explorer", func(t *testing.T) {
			run(t, 100, 30, true, estimated, focusResults, []press{{false, editor}, {false, editor}})
		})
	})

	// Entry depends on qp.result, not geometry: at the 20x5 minimum a row set
	// leaves no usable Results row, and the cycle still enters it.
	t.Run("constrained layout", func(t *testing.T) {
		for _, hidden := range []bool{false, true} {
			t.Run(map[bool]string{false: "visible explorer", true: "hidden explorer"}[hidden], func(t *testing.T) {
				stops := []string{editor, results}
				if !hidden {
					stops = append([]string{explorer}, stops...)
				}
				for _, reverse := range []bool{false, true} {
					a, qp := run(t, 20, 5, hidden, variants[0].setup, nil, ring(stops, reverse))
					if a.screenTooSmall() || qp.result == nil {
						t.Fatal("fixture is not a constrained layout with a result")
					}
					if r := qp.results.Bounds(); r.W > 0 && r.H > 0 {
						t.Fatalf("results grid has a usable row: %+v", r)
					}
				}
			})
		}
	})
}

type activationCountPanel struct {
	*QueryPanel
	activations []bool
}

func (p *activationCountPanel) SetActive(active bool) {
	p.activations = append(p.activations, active)
	p.QueryPanel.SetActive(active)
}

func TestWorkspaceFocusActivatesSelectedChildOnce(t *testing.T) {
	a, _ := newStatusTestApp(t, 100, 30)
	first := &activationCountPanel{QueryPanel: NewQueryPanel(a, "First")}
	second := &activationCountPanel{QueryPanel: NewQueryPanel(a, "Second")}
	a.panels.AddPanel(first)
	a.panels.AddPanel(second)
	a.panels.SetActiveIndex(1)

	if first.active || second.active {
		t.Fatal("adding and selecting panels stole startup focus from Explorer")
	}
	for _, focused := range []bool{true, false, true} {
		first.activations, second.activations = nil, nil
		if focused {
			a.focusPanels()
		} else {
			a.focusExplorer()
		}
		if !slices.Equal(first.activations, []bool{focused}) || len(second.activations) != 0 {
			t.Fatalf("focused=%v: selected child notifications=%v, inactive child notifications=%v",
				focused, first.activations, second.activations)
		}
		if first.active != focused || second.active {
			t.Fatal("workspace focus did not reach only the selected real query panel")
		}
	}

	a.focusExplorer()
	first.activations, second.activations = nil, nil
	a.nextPanel()
	if first.active || second.active || a.panels.ActivePanel() != second {
		t.Fatal("switching while Explorer has focus activated a query panel")
	}
	if !slices.Equal(first.activations, []bool{false}) || !slices.Equal(second.activations, []bool{false}) {
		t.Fatalf("document switching duplicated activation: old=%v new=%v", first.activations, second.activations)
	}
	a.focusPanels()
	a.panels.RemovePanel(2)
	if !first.active || a.panels.ActivePanel() != first {
		t.Fatal("closing the selected panel did not restore its focused neighbor")
	}
	a.focusExplorer()
	if first.active {
		t.Fatal("the restored panel retained focus after returning to Explorer")
	}
}

// Switching panels while Explorer has focus must not focus the selected child.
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
	if a.panels.Focused() {
		t.Fatal("panels took root focus after nextPanel, want explorer (unchanged)")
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
	if !a.panels.Focused() {
		t.Fatal("Explorer took root focus after nextPanel, want panels")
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

func (presentingScreen) Show()                {}
func (presentingScreen) Sync()                {}
func (presentingScreen) SetStyle(tcell.Style) {}
