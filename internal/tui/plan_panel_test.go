package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/gossms/internal/tui/planview"
	"github.com/radix29/tuikit/core"
)

func TestPlanRightReleaseWhileAnotherPanelOwnsInput(t *testing.T) {
	a, _ := newStatusTestApp(t, 150, 40)
	first := NewPlanPanel(a, "First", loadTestPlan(t))
	second := NewPlanPanel(a, "Second", loadTestPlan(t))
	firstIndex := a.panels.AddPanel(first)
	a.panels.AddPanel(second)
	a.jumpToPanel(firstIndex)
	a.focusPanels()
	a.layoutAll()
	key := func(k tcell.Key, mods tcell.ModMask) {
		a.handleEvent(tcell.NewEventKey(k, "", mods))
		a.modals.Sync()
	}
	r := first.planView.Bounds()
	mouse := func(button tcell.ButtonMask) {
		a.handleEvent(tcell.NewEventMouse(r.X+2, r.Y+5, button, 0))
		a.modals.Sync()
	}
	mouse(tcell.Button2)
	if !a.contextMenu.OverlayActive() {
		t.Fatal("fixture did not open the first plan's host menu")
	}
	key(tcell.KeyEscape, 0)
	key(tcell.KeyRight, tcell.ModCtrl|tcell.ModShift)
	if a.panels.ActivePanel() != second || first.planView.Focused() {
		t.Fatal("panel shortcut did not hide the first PlanView")
	}
	mouse(tcell.ButtonNone)
	key(tcell.KeyLeft, tcell.ModCtrl|tcell.ModShift)
	if a.panels.ActivePanel() != first || !first.planView.Focused() {
		t.Fatal("panel shortcut did not reactivate the first PlanView")
	}
	mouse(tcell.Button2)
	if !a.contextMenu.OverlayActive() {
		t.Fatal("first fresh right press was ignored after release in another panel")
	}
}

func TestPlanXMLContextMenuTargetsActualEditor(t *testing.T) {
	for _, host := range []string{"plan", "query", "live"} {
		t.Run(host, func(t *testing.T) {
			a, _ := newStatusTestApp(t, 140, 35)
			var view *planview.PlanView
			switch host {
			case "plan":
				view = addPlanPanel(t, a, "Plan", testPlanXML).planView
			case "query":
				p := NewQueryPanel(a, "Query")
				t.Cleanup(p.Close)
				a.jumpToPanel(a.panels.AddPanel(p))
				p.setEstimatedPlan(testPlanResult(), false)
				p.setResultsFocused(true)
				view = p.planView
			case "live":
				p := newLivePlanPanel(a, nil, 1)
				p.planView.SetPlan(loadTestPlan(t))
				a.jumpToPanel(a.panels.AddPanel(p))
				view = p.planView
			}
			a.focusPanels()
			a.layoutAll()
			clickPlanViewTab(t, view, "XML", func(ev *tcell.EventMouse) bool {
				a.handleMouse(ev)
				return true
			})
			target := a.activeClipboardTarget()
			if target == nil || target == view || target.HasSelection() {
				t.Fatal("fixture did not enter the actual unselected XML editor")
			}
			if query, ok := a.panels.ActivePanel().(*QueryPanel); ok {
				query.setResultsFocused(false)
			}
			r := view.Bounds()
			a.handleMouse(tcell.NewEventMouse(r.X+8, r.Y+2, tcell.Button2, 0))
			a.modals.Sync()
			a.handleMouse(tcell.NewEventMouse(r.X+8, r.Y+2, tcell.ButtonNone, 0))
			if !a.contextMenu.OverlayActive() || a.clipboardMenuTarget != target {
				t.Fatal("the XML menu did not bind the actual editor")
			}
			activated := false
			for _, item := range a.contextMenu.Items() {
				if item.Label == "Select All" {
					item.Action()
					activated = true
				}
			}
			if !activated || !strings.Contains(target.SelectedText(), "ShowPlanXML") {
				t.Fatal("Select All from the XML menu did not select the actual source")
			}
		})
	}
}

func TestPlanHostsRejectDeferredPasteAfterFindChanges(t *testing.T) {
	for _, host := range []string{"plan", "query", "live"} {
		for _, transition := range []string{"surface", "reopen", "replacement"} {
			t.Run(host+"/"+transition, func(t *testing.T) {
				a, screen := newStatusTestApp(t, 140, 35)
				var view *planview.PlanView
				switch host {
				case "plan":
					p := addPlanPanel(t, a, "Plan", testPlanXML)
					view = p.planView
				case "query":
					p := NewQueryPanel(a, "Query")
					t.Cleanup(p.Close)
					a.jumpToPanel(a.panels.AddPanel(p))
					p.setEstimatedPlan(testPlanResult(), false)
					p.setResultsFocused(true)
					view = p.planView
				case "live":
					p := newLivePlanPanel(a, nil, 1)
					p.planView.SetPlan(loadTestPlan(t))
					a.jumpToPanel(a.panels.AddPanel(p))
					view = p.planView
				}
				a.focusPanels()
				a.layoutAll()
				clickPlanViewTab(t, view, "Plan", func(ev *tcell.EventMouse) bool {
					a.handleMouse(ev)
					return true
				})
				find := func(open bool) {
					t.Helper()
					a.draw()
					label := "Find Operators [+]"
					if open {
						label = "Find Operators [-]"
					}
					y := view.Bounds().Y + 1
					line := screen.Row(y)
					at := strings.Index(line, label)
					if at < 0 {
						t.Fatalf("Find toolbar target %q is absent from %q", label, line)
					}
					x := core.DisplayWidth(line[:at])
					a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
					a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
				}
				if transition != "surface" {
					find(false)
				}
				var finish func()
				dispatcher := a.clip()
				dispatcher.Go = func(_ string, run func()) { finish = run }
				dispatcher.Post = func(run func()) { run() }
				dispatcher.NativeRead = func() (string, bool) { return "index", true }
				a.handleKey(tcell.NewEventKey(tcell.KeyCtrlV, "", tcell.ModCtrl))
				if finish == nil {
					t.Fatal("clipboard read was not queued")
				}
				switch transition {
				case "reopen":
					find(true)
				case "replacement":
					view.SetPlan(loadTestPlan(t))
				}
				find(false)
				finish()
				target := a.activeClipboardTarget()
				target.SelectAll()
				if got := target.SelectedText(); got != "" {
					t.Fatalf("deferred paste reached the new Find: %q", got)
				}
				a.handleKey(tcell.NewEventKey(tcell.KeyCtrlV, "", tcell.ModCtrl))
				finish()
				target.SelectAll()
				if got := target.SelectedText(); got != "index" {
					t.Fatalf("paste into the unchanged Find = %q, want index", got)
				}
			})
		}
	}
}

// clickPlanViewTab selects the native strip and enters its content stop.
func clickPlanViewTab(t *testing.T, view *planview.PlanView, label string, mouse func(*tcell.EventMouse) bool) {
	t.Helper()
	r := view.Bounds()
	s := core.NewBuffer(r.Right()+1, r.Bottom()+1)
	view.Draw(s)
	line := s.Row(r.Y)
	at := strings.Index(line, label)
	if at < 0 {
		t.Fatalf("%q is not on the actual plan strip: %q", label, line)
	}
	x := core.DisplayWidth(line[:at])
	mouse(tcell.NewEventMouse(x, r.Y, tcell.Button1, 0))
	mouse(tcell.NewEventMouse(x, r.Y, tcell.ButtonNone, 0))
	view.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
}

func TestOpenSourcePlanTransfersOnlyStatementAndOperator(t *testing.T) {
	for _, live := range []bool{false, true} {
		a := newTestApp()
		qp := NewQueryPanel(a, "Source")
		t.Cleanup(qp.Close)
		qp.setEstimatedPlan(testPlanResult(), false)
		source := qp.planView
		p := mustParsePlan(t, twoStatementPlanXML("IX_date"))
		source.SetPlan(p)
		source.SetBounds(0, 0, 160, 40)
		if live {
			source.SetLive(p, map[int]showplan.LiveCounters{1: {Rows: 42, State: showplan.LiveRunning}})
		}
		if !source.SelectNode(1, 1) {
			t.Fatal("fixture did not select a non-default statement/operator")
		}
		clickPlanViewTab(t, source, "Tree", source.HandleMouse)
		source.OnExpand()
		opened, ok := a.panels.ActivePanel().(*PlanPanel)
		if !ok || opened.planView.Plan() != p || opened.planView.Live() {
			t.Fatal("source opening did not reuse the parsed plan without acquiring live counters")
		}
		if stmt, id := opened.planView.SelectedOperator(); stmt != 1 || id != 1 {
			t.Fatalf("destination selection = (%d,%d), want (1,1)", stmt, id)
		}
		if stmt, id := source.SelectedOperator(); stmt != 1 || id != 1 {
			t.Fatal("opening a new panel mutated source selection")
		}
		opened.SetBounds(0, 0, 160, 40)
		s := core.NewBuffer(160, 40)
		opened.Draw(s)
		if !strings.Contains(strings.Join(s.Rows(), "\n"), "Operator Properties") {
			t.Fatal("the opened plan lacks its real shared Properties child")
		}
	}
}

func loadTestPlan(t *testing.T) *showplan.Plan {
	t.Helper()
	plan, err := showplan.Parse([]byte(testPlanXML))
	if err != nil {
		t.Fatalf("showplan.Parse(testPlanXML) failed: %v", err)
	}
	return plan
}

// TestNewPlanPanelTitle checks the title passed to NewPlanPanel comes back
// unchanged from Title() — PanelManager's tab bar and combo dropdown read
// it directly.
func TestNewPlanPanelTitle(t *testing.T) {
	pp := NewPlanPanel(newTestApp(), "Execution Plan — Query 1", loadTestPlan(t))
	if got := pp.Title(); got != "Execution Plan — Query 1" {
		t.Errorf("Title() = %q, want %q", got, "Execution Plan — Query 1")
	}
}

// TestPlanPanelDelegatesToWrappedPlanView checks SetActive and SetBounds
// forward to the wrapped PlanView without panicking, and that the clipboard
// goes to its actual focused child.
func TestPlanPanelDelegatesToWrappedPlanView(t *testing.T) {
	a := newTestApp()
	a.focus = focusOnPanels
	pp := NewPlanPanel(a, "Execution Plan — Query 1", loadTestPlan(t))
	pp.SetBounds(0, 0, 80, 24)
	pp.SetActive(true)
	pp.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	if got := pp.FocusedClipboardTarget(); got == nil || got != pp.planView.FocusedClipboardTarget() || !got.CanCopy() {
		t.Errorf("FocusedClipboardTarget() = %T, want the copyable operator child", got)
	}
}

// TestOpenPlanPanelAddsAndActivatesPanel checks App.openPlanPanel — the
// Execution Plan tab's "[ Expand ]" button's action — adds a new panel to
// a.panels, makes it the active one, and preserves the title it was given.
func TestOpenPlanPanelAddsAndActivatesPanel(t *testing.T) {
	a := newTestApp()
	before := a.panels.Count()

	a.openPlanPanel("Execution Plan — Query 1", loadTestPlan(t))

	if got := a.panels.Count(); got != before+1 {
		t.Fatalf("panels.Count() = %d, want %d", got, before+1)
	}
	active := a.panels.ActivePanel()
	if active == nil {
		t.Fatal("ActivePanel() = nil, want the newly opened plan panel")
	}
	if got := active.Title(); got != "Execution Plan — Query 1" {
		t.Errorf("ActivePanel().Title() = %q, want %q", got, "Execution Plan — Query 1")
	}
	if _, ok := active.(*PlanPanel); !ok {
		t.Errorf("ActivePanel() = %T, want *PlanPanel", active)
	}
}

// TestOpenPlanPanelAlwaysCreatesNew checks two calls from what would be the
// same originating query panel add two independent panels, not one reused
// panel — the confirmed "always create new" behavior (see the plan file),
// matching how newQueryPanel always adds a new panel too.
func TestOpenPlanPanelAlwaysCreatesNew(t *testing.T) {
	a := newTestApp()
	plan := loadTestPlan(t)

	a.openPlanPanel("Execution Plan — Query 1", plan)
	first := a.panels.ActivePanel()
	a.openPlanPanel("Execution Plan — Query 1", plan)
	second := a.panels.ActivePanel()

	if first == second {
		t.Error("second openPlanPanel call reused the first panel, want a distinct new one")
	}
	if got := a.panels.Count(); got != 2 {
		t.Errorf("panels.Count() = %d, want 2", got)
	}
}
