package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
)

func TestBottomResultsMenuStaysVisibleAndClickableOverTheFooter(t *testing.T) {
	a, s := newStatusTestApp(t, 180, 30)
	a.cfg.MaxCellLength = 80
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	rows := make([][]string, 30)
	for i := range rows {
		rows[i] = []string{"value"}
	}
	qp.setResult(&query.Result{Sets: []query.ResultSet{{Columns: []string{"Value"}, Rows: rows}}}, false)
	a.draw()
	g := qp.results.Bounds()
	x, y := -1, -1
	for row := g.Bottom() - 1; row >= g.Y; row-- {
		if col := strings.Index(s.Row(row), "value"); col >= 0 {
			x, y = core.DisplayWidth(s.Row(row)[:col]), row
			break
		}
	}
	if y < 0 {
		t.Fatal("fixture did not render a results data row")
	}
	a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button2, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	if !qp.results.OverlayActive() {
		t.Fatal("fixture did not open the bottom data row's menu")
	}
	clickVisible := func(label string) {
		t.Helper()
		a.draw()
		for y := range 30 {
			if x := strings.Index(s.Row(y), label); x >= 0 {
				a.testClickAt(core.DisplayWidth(s.Row(y)[:x]), y)
				return
			}
		}
		t.Fatalf("open panel menu's %q was painted over by the footer", label)
	}
	clickVisible("Export Results")
	clickVisible("To CSV File...")
	if !a.fileDialog().Visible() {
		t.Fatal("clicking the visible export cascade did not open its save dialog")
	}
	a.fileDialog().Hide()
}

func TestTinyTerminalRetainsPanelMenuWithoutDispatchingHiddenInput(t *testing.T) {
	for _, size := range []struct {
		name string
		w, h int
	}{{"narrow", 19, 30}, {"short", 180, 4}} {
		inputs := []string{"keyboard", "mouse", "quit"}
		if size.w < 20 {
			inputs = append(inputs, "hover")
		}
		for _, input := range inputs {
			t.Run(size.name+"/"+input, func(t *testing.T) {
				a, s := newStatusTestApp(t, 180, 30)
				a.cfg.MaxCellLength = 80
				qp := NewQueryPanel(a, "Query")
				a.panels.SetActiveIndex(a.panels.AddPanel(qp))
				a.focusPanels()
				a.hideExplorer()
				qp.setResult(&query.Result{Sets: []query.ResultSet{{
					Columns: []string{"Value"}, Rows: [][]string{{"value"}},
				}}}, false)
				copied := ""
				qp.results.OnCopyRequest = func(text string) { copied = text }
				a.draw()
				for y := range 30 {
					if x := strings.Index(s.Row(y), "value"); x >= 0 {
						a.handleMouse(tcell.NewEventMouse(core.DisplayWidth(s.Row(y)[:x]), y, tcell.Button2, 0))
						a.handleMouse(tcell.NewEventMouse(0, 0, tcell.ButtonNone, 0))
						break
					}
				}
				if !qp.results.OverlayActive() {
					t.Fatal("fixture did not open the results cell menu")
				}
				a.handleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
				a.draw()
				hoverX, hoverY := -1, -1
				for y := range 30 {
					if x := strings.Index(s.Row(y), "Show Value"); x >= 0 {
						hoverX, hoverY = core.DisplayWidth(s.Row(y)[:x]), y
						break
					}
				}
				if input == "hover" && (hoverX < 0 || hoverX >= size.w || hoverY >= size.h) {
					t.Fatal("fixture's alternate menu item is not inside the resized terminal")
				}
				s.SetSize(size.w, size.h)
				a.layoutAll()
				a.draw()
				if input == "quit" {
					qp.editor.SetText("SELECT 1")
					if a.handleKey(tcell.NewEventKey(tcell.KeyCtrlQ, "", 0)) || !a.confirmDialog().Visible() {
						t.Fatal("hidden panel menu prevented the unsaved-changes quit prompt")
					}
					return
				} else if input == "keyboard" {
					a.handleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
					a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
				} else if input == "hover" {
					a.handleMouse(tcell.NewEventMouse(hoverX, hoverY, tcell.ButtonNone, 0))
				} else {
					a.testClickAt(2, 0)
				}
				if copied != "" || !qp.results.OverlayActive() {
					t.Fatal("hidden panel menu processed input in a too-small terminal")
				}
				// Undersize input is limited to Escape and Ctrl+Q
				// (screenTooSmall); Escape must still reach the top modal.
				a.alertDialog().ShowAlert("Alert", "Visible modal")
				a.modals.Sync()
				a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
				a.modals.Sync()
				if a.alertDialog().Visible() || !qp.results.OverlayActive() {
					t.Fatal("hidden panel menu interfered with the visible modal")
				}
				s.SetSize(180, 30)
				a.layoutAll()
				a.draw()
				a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
				if copied != "value" || qp.results.OverlayActive() {
					t.Fatal("restored menu did not retain and activate its original selection")
				}
			})
		}
	}
}

func TestNarrowQueryGuttersPreserveWorkspaceSides(t *testing.T) {
	a, s := newStatusTestApp(t, 120, 26)
	a.cfg.MaxCellLength = 80
	a.explorerSplit.SetRatio(0.8)
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	rows := make([][]string, 40)
	for i := range rows {
		rows[i] = []string{"value"}
	}
	for _, results := range []bool{false, true} {
		if results {
			qp.setResult(&query.Result{Sets: []query.ResultSet{{
				Columns: []string{"Value"}, Rows: rows,
			}}}, false)
		}
		for _, wrap := range []bool{false, true} {
			qp.editor.SetWrapMode(wrap)
			for _, width := range []int{120, 35, 30, 20, 60} {
				s.SetSize(width, 26)
				a.layoutAll()
				a.draw()
				r := a.panels.Bounds()
				for y := r.Y + 1; y < r.Bottom()-1; y++ {
					for _, x := range []int{r.X, r.Right() - 1} {
						sides := "│┤"
						if x == r.X {
							sides = "│├┤┼"
						}
						if got := s.RuneAt(x, y); !strings.ContainsRune(sides, got) {
							t.Fatalf("results=%v wrap=%v terminal=%d: workspace side (%d,%d) = %q",
								results, wrap, width, x, y, got)
						}
					}
				}
			}
		}
	}
}

func TestMinimumHeightKeepsResultsPopupVisibleAndActionable(t *testing.T) {
	a, s := newStatusTestApp(t, 100, 30)
	a.cfg.MaxCellLength = 80
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	qp.setResult(&query.Result{Sets: []query.ResultSet{{
		Columns: []string{"Value"}, Rows: [][]string{{"value"}},
	}}}, false)
	copied := ""
	qp.results.OnCopyRequest = func(text string) { copied = text }
	a.draw()
	for y := range 30 {
		if x := strings.Index(s.Row(y), "value"); x >= 0 {
			a.handleMouse(tcell.NewEventMouse(core.DisplayWidth(s.Row(y)[:x]), y, tcell.Button2, 0))
			a.handleMouse(tcell.NewEventMouse(0, 0, tcell.ButtonNone, 0))
			break
		}
	}
	if !qp.results.OverlayActive() {
		t.Fatal("fixture did not open the native results menu")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
	s.SetSize(100, 5)
	a.layoutAll()
	a.draw()
	visible := false
	for y := range 5 {
		visible = visible || strings.Contains(s.Row(y), "Copy")
	}
	if !visible {
		t.Fatal("supported minimum height hid the still-active results popup")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	if copied != "value" || qp.results.OverlayActive() {
		t.Fatal("visible Copy action did not copy the selected cell and dismiss the menu")
	}
	a.draw()
	r := a.panels.Bounds()
	// The left corner is on the splitter bar the explorer's frame shares.
	if s.RuneAt(r.X, r.Bottom()-1) != '┴' || s.RuneAt(r.Right()-1, r.Bottom()-1) != '┘' {
		t.Fatal("dismissing the popup did not restore the empty workspace frame")
	}
}

// Every panel whose HandleMouse gives a child overlay first refusal reports it
// through layout.OverlayPanel, or App.handleMouse routes a press outside the
// panel by position and the overlay never sees it.
var (
	_ layout.OverlayPanel = (*ActivityMonitor)(nil)
	_ layout.OverlayPanel = (*AGDashboard)(nil)
	_ layout.OverlayPanel = (*DetailBrowser)(nil)
	_ layout.OverlayPanel = (*LivePlanPanel)(nil)
	_ layout.OverlayPanel = (*LogViewer)(nil)
	_ layout.OverlayPanel = (*PlanComparePanel)(nil)
	_ layout.OverlayPanel = (*PlanPanel)(nil)
	_ layout.OverlayPanel = (*QueryPanel)(nil)
	_ layout.OverlayPanel = (*QueryStorePanel)(nil)
	_ layout.OverlayPanel = (*ReplicationMonitorPanel)(nil)
	_ layout.OverlayPanel = (*XEventViewer)(nil)
)

// The Details pane's cell menu stayed open when a press landed in Object
// Explorer: App.handleMouse routed by position, so the grid never saw the
// press that core.MouseHandler says dismisses it. It must close; a right-click
// then falls through to the tree row (to open the next menu there), a left
// click stops at the dismissal (controls.ContextMenu.HandleMouse).
func TestAPressInTheExplorerClosesTheDetailsCellMenu(t *testing.T) {
	for _, button := range []tcell.ButtonMask{tcell.Button1, tcell.Button2} {
		a := newDragTestApp(t, 3)
		db := NewDetailBrowser("Details")
		a.panels.AddPanel(db)
		right := a.explorerSplit.SecondRect()
		a.panels.SetBounds(right.X, right.Y, right.W, right.H)
		db.grid.SetData([]string{"Name"}, [][]string{{"a"}, {"b"}, {"c"}})

		g := db.grid.Bounds()
		a.handleMouse(tcell.NewEventMouse(g.X+2, g.Y+2, tcell.Button2, 0))
		a.handleMouse(tcell.NewEventMouse(g.X+2, g.Y+2, tcell.ButtonNone, 0))
		if !db.OverlayActive() {
			t.Fatal("setup: the right-click opened no cell menu")
		}

		y := draggableChildRow(t, a)
		before := a.explorer.Selected()
		a.handleMouse(tcell.NewEventMouse(dragTestLabelX, y, button, 0))
		a.handleMouse(tcell.NewEventMouse(dragTestLabelX, y, tcell.ButtonNone, 0))
		if db.OverlayActive() {
			t.Errorf("button %v in Object Explorer left the Details cell menu open", button)
		}
		want := before
		if button == tcell.Button2 {
			want = a.explorer.NodeAt(dragTestLabelX, y)
		}
		if got := a.explorer.Selected(); got != want {
			t.Errorf("button %v: tree selection = %q, want %q (Button2 falls through, Button1 stops)",
				button, got.label, want.label)
		}
	}
}
