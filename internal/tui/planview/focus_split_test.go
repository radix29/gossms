package planview

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

// focusOf names PlanView's selected focus stop for assertions.
func focusOf(v *PlanView) string {
	switch {
	case v.findSelected:
		return "find"
	case v.operators.side == sideDetails:
		return "details"
	}
	return "surface"
}

// focusSide moves the keyboard to the operator page's given side.
func focusSide(v *PlanView, side operatorSide) {
	v.findSelected = false
	v.tabs.FocusContent(true)
	v.operators.setSide(side)
	v.syncFocus()
}

// operatorSlotHeight sizes an active Tree view of width w so that its operator
// slot has exactly rows rows.
func operatorSlotHeight(t *testing.T, v *PlanView, w, rows int) {
	t.Helper()
	for h := 1; h < 40; h++ {
		v.SetBounds(0, 0, w, h)
		if v.operators.rect.H == rows {
			return
		}
	}
	t.Fatalf("no height gives a %d-row operator slot at width %d", rows, w)
}

// Opening Find at a width too narrow for its field reserves the row but does
// not take focus or the clipboard from Details; Escape still closes it.
func TestIneligibleFindKeepsDetailsFocus(t *testing.T) {
	v := newTreeTabView(t)
	v.SetBounds(0, 0, 9, 20)
	if !v.HandleKey(namedKey(tcell.KeyEnter)) || !v.operators.details.Focused() {
		t.Fatal("fixture did not focus Details")
	}
	v.operators.details.FocusFirst()
	want, ok := v.operators.details.CopyText()
	if !ok || want == "" || v.SelectedText() != want {
		t.Fatal("fixture needs a focused copyable property")
	}
	v.openFind()
	if v.findRect.H != 1 || v.findRect.W >= 10 {
		t.Fatalf("Find row = %+v, want one reserved row narrower than 10", v.findRect)
	}
	if v.find.Focused() || focusOf(v) != "details" || !v.operators.details.Focused() || v.SelectedText() != want {
		t.Fatal("an ineligible Find took focus or the clipboard from Details")
	}
	if !v.HandleKey(namedKey(tcell.KeyEscape)) || v.findRect.H != 0 || v.searchSt.active ||
		!v.operators.details.Focused() || focusOf(v) != "details" {
		t.Fatal("Escape did not close the narrow Find row and keep Details")
	}
}

// From a two-row operator slot, the Find row leaves one row: Details cannot
// fit, so the first draw paints the Surface.
func TestIneligibleFindInTwoRowSlotPaintsSurface(t *testing.T) {
	v := newTreeTabView(t)
	operatorSlotHeight(t, v, 9, 2)
	if !v.HandleKey(namedKey(tcell.KeyEnter)) || !v.operators.details.Focused() {
		t.Fatal("fixture did not focus Details")
	}
	v.operators.details.FocusFirst()
	v.openFind()
	if v.operators.rect.H != 1 {
		t.Fatalf("operator slot = %+v, want one row", v.operators.rect)
	}
	s := tuikittest.NewScreen(9, v.rect.H)
	v.Draw(s)
	if v.operators.surfaceRect.H != 1 || v.operators.surfaceRect.W <= 0 ||
		strings.TrimSpace(rectText(s, v.operators.surfaceRect)) == "" {
		t.Fatalf("first draw did not paint the Surface: %+v\n%s", v.operators.surfaceRect, s.Snapshot())
	}
	if v.find.Focused() || v.operators.details.Focused() || v.SelectedText() != v.operatorText() {
		t.Fatal("Find took focus, or copy did not return the operator text")
	}
}

// L6 dispatch: in a narrow one-row operator slot Enter cannot show the form;
// the first draw paints the Tree row and the form never takes focus.
func TestEnterInNarrowOneRowSlotKeepsSurfacePainted(t *testing.T) {
	v := newTreeTabView(t)
	operatorSlotHeight(t, v, 40, 1)
	if v.operators.surfaceRect.H != 1 {
		t.Fatal("fixture needs a painted one-row Surface")
	}
	v.HandleKey(namedKey(tcell.KeyEnter))
	if v.operators.details.Focused() || focusOf(v) != "surface" {
		t.Fatal("the form took focus in a one-row slot")
	}
	s := tuikittest.NewScreen(40, v.rect.H)
	v.Draw(s)
	if v.operators.surfaceRect.H != 1 || !strings.Contains(rectText(s, v.operators.surfaceRect), v.selectedNode().PhysicalOp) {
		t.Fatalf("first draw after Enter did not paint the Tree row\n%s", s.Snapshot())
	}
}

// A wholly hidden operator page keeps its side but owns neither focus nor copy.
func TestHiddenOperatorPageKeepsSideWithoutFocusOrCopy(t *testing.T) {
	v := newTreeTabView(t)
	if !v.HandleKey(namedKey(tcell.KeyEnter)) || !v.operators.details.Focused() {
		t.Fatal("fixture did not focus Details")
	}
	// What remains of a 20x5 terminal for a hosted view: no operator rows.
	v.SetBounds(0, 0, 20, 3)
	if r := v.operators.rect; r.W > 0 && r.H > 0 {
		t.Fatalf("fixture needs a hidden operator slot, got %+v", r)
	}
	if v.operators.details.Focused() || v.SelectedText() != "" {
		t.Fatal("hidden operator content took focus or clipboard ownership")
	}
	v.SetBounds(0, 0, 120, 40)
	if focusOf(v) != "details" || !v.operators.details.Focused() {
		t.Fatal("the hidden page did not restore its Details side")
	}
}

// SelectNode across statements clears Find but keeps usable Details; explicit
// statement stepping resets to Surface.
func TestSelectNodeKeepsDetailsButStatementStepResets(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 100, 30)
	if err := v.SetPlanXML(twoStatementPlanXML); err != nil {
		t.Fatal(err)
	}
	v.setActiveTab(TabTree)
	v.SetActive(true)
	v.openFind()
	if focusOf(v) != "find" {
		t.Fatal("fixture did not select Find")
	}
	if !v.SelectNode(1, 2) || v.searchSt.active || v.find.Focused() || focusOf(v) != "surface" {
		t.Fatal("SelectNode across statements did not clear Find selection")
	}
	if !v.HandleKey(namedKey(tcell.KeyEnter)) || !v.operators.details.Focused() {
		t.Fatal("fixture did not focus Details")
	}
	if !v.SelectNode(0, 0) || focusOf(v) != "details" || !v.operators.details.Focused() {
		t.Fatal("SelectNode across statements dropped a usable Details selection")
	}
	v.stepStatement(1)
	if focusOf(v) != "surface" || v.operators.details.Focused() || !v.tabs.ContentFocused() {
		t.Fatal("statement stepping did not reset to Surface")
	}
}

// A Plan-to-Tree tab change from focused Details returns to Surface.
func TestTabChangeFromDetailsReturnsToSurface(t *testing.T) {
	v := newTreeTabView(t)
	v.setActiveTab(TabPlan)
	if !v.HandleKey(namedKey(tcell.KeyEnter)) || !v.operators.details.Focused() {
		t.Fatal("fixture did not focus Details")
	}
	strip := v.tabs.Rects().Tabs
	x := -1
	for cx := strip.X; cx < strip.Right(); cx++ {
		if v.tabs.TabAt(cx, strip.Y) == int(TabTree) {
			x = cx
			break
		}
	}
	if x < 0 {
		t.Fatal("Tree tab label not found")
	}
	v.HandleMouse(tcell.NewEventMouse(x, strip.Y, tcell.Button1, 0))
	v.HandleMouse(tcell.NewEventMouse(x, strip.Y, tcell.ButtonNone, 0))
	if v.activeTab() != TabTree || focusOf(v) != "surface" || v.operators.details.Focused() {
		t.Fatal("the tab change did not return to Surface")
	}
	v.tabs.FocusContent(true)
	v.syncFocus()
	if v.operators.details.Focused() || v.SelectedText() != v.operatorText() {
		t.Fatal("returning to content after a tab change restored Details")
	}
}

// Pins the Properties and Summary header paint: menu-bar fill, text from the
// second column, clipped one column before the right edge or, on Properties,
// before its [x], which ends one column before the right edge.
func TestDetailsHeadersPaintTextFillAndClip(t *testing.T) {
	style := theme.StyleMenuBar()
	check := func(t *testing.T, s *tuikittest.Screen, r core.Rect, title string, action core.Rect) {
		t.Helper()
		if r.H != 1 || r.W <= 0 {
			t.Fatalf("header rect = %+v", r)
		}
		textEnd := r.Right()
		if !action.IsZero() {
			if action.Right() != r.Right()-1 || rectText(s, action) != closeButtonLabel+"\n" {
				t.Fatalf("close button %+v = %q\nrow: %q", action, rectText(s, action), rectText(s, r))
			}
			textEnd = action.X
		}
		runes := []rune(title)
		for x := r.X; x < textEnd; x++ {
			want := ' '
			if i := x - r.X - 1; i >= 0 && x < textEnd-1 && i < len(runes) {
				want = runes[i]
			}
			got, st, _ := s.Get(x, r.Y)
			if got != string(want) || st != style {
				t.Fatalf("header cell %d = %q %v, want %q %v\nrow: %q", x-r.X, got, st, string(want), style, rectText(s, r))
			}
		}
	}
	for _, width := range []int{120, 60, 9} {
		t.Run("Properties", func(t *testing.T) {
			v := newTreeTabView(t)
			v.SetBounds(0, 0, width, 20)
			if width < 51 {
				v.HandleKey(namedKey(tcell.KeyEnter))
			}
			s := tuikittest.NewScreen(width, 20)
			v.Draw(s)
			closeRect := v.operators.detailsHeader().ActionRect()
			if closeRect.IsZero() {
				t.Fatal("Operator Properties header has no [x]")
			}
			check(t, s, v.operators.detailsHeaderRect, "Operator Properties", closeRect)
		})
		t.Run("Summary", func(t *testing.T) {
			v := newTreeTabView(t)
			v.SetBounds(0, 0, width, 20)
			v.setActiveTab(TabSummary)
			s := tuikittest.NewScreen(width, 20)
			v.Draw(s)
			check(t, s, v.summaryHeaderRect, v.summaryCaption()+"  |  Enter: Show in Plan", core.Rect{})
		})
	}
}

// The Operator Properties header's [x] hides the pane like the Properties
// tool, returns focus to the surface, and a held drag after the press
// reaches nothing underneath.
func TestDetailsCloseButtonHidesProperties(t *testing.T) {
	for _, tab := range []Tab{TabTree, TabPlan} {
		t.Run(tabLabels[tab], func(t *testing.T) {
			v := newTreeTabView(t)
			v.setActiveTab(tab)
			v.SetBounds(0, 0, 120, 20)
			v.HandleKey(namedKey(tcell.KeyEnter))
			if !v.operators.details.Focused() {
				t.Fatal("Enter did not focus Details")
			}
			r := v.operators.detailsHeader().ActionRect()
			if r.IsZero() {
				t.Fatal("no [x] on the Operator Properties header")
			}
			selected := v.selectedID
			if !v.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.Button1, 0)) {
				t.Fatal("[x] press not consumed")
			}
			if v.propertiesShown || v.operators.detailsRect.W > 0 {
				t.Fatalf("[x] left Properties shown: %+v", v.operators.detailsRect)
			}
			v.HandleMouse(tcell.NewEventMouse(r.X-10, r.Y+3, tcell.Button1, 0))
			v.HandleMouse(tcell.NewEventMouse(r.X-10, r.Y+3, tcell.ButtonNone, 0))
			if v.selectedID != selected {
				t.Fatal("the drag after [x] reached the surface")
			}
			if focusOf(v) != "surface" || v.operators.details.Focused() {
				t.Fatal("[x] did not return focus to the surface")
			}
			if !v.operators.detailsHeader().ActionRect().IsZero() {
				t.Fatal("hidden Properties still has a hit-testable [x]")
			}
		})
	}
}
