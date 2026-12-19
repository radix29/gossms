package planview

import (
	"testing"

	"github.com/gdamore/tcell/v3"
)

// newSummaryTabView opens the independent full-page native operator grid.
func newSummaryTabView(t *testing.T) *PlanView {
	t.Helper()
	v := newTreeTabView(t)
	v.setActiveTab(TabSummary)
	if v.tabs.Rects().Content.H <= 0 || v.tabs.Rects().Content.W <= 0 {
		t.Fatalf("summary page has no area to click in: %+v", v.tabs.Rects().Content)
	}
	return v
}

// summaryDataRowY is the first row of the grid that holds data rather than
// the header/separator the DataGrid draws at the top of its rect.
const summaryDataRowY = 2

// rightClickSummary opens the summary grid's context menu the way a user
// would — a right-click on one of its rows, routed through PlanView.
func rightClickSummary(t *testing.T, v *PlanView) {
	t.Helper()
	r := v.summarySt.grid.Bounds()
	v.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+summaryDataRowY, tcell.Button2, tcell.ModNone))
	v.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+summaryDataRowY, tcell.ButtonNone, tcell.ModNone))
	if !v.OverlayActive() {
		t.Fatal("right-click on an Operator Summary row did not open the grid's context menu")
	}
}

// PlanView must report an open summary popup to its host, which is what
// gets it drawn at all: nothing called DrawOverlay on this grid, so a menu
// opened here would have been invisible and then silently swallowed every
// later key and mouse event.
func TestSummaryContextMenuIsReportedAsAnActiveOverlay(t *testing.T) {
	v := newSummaryTabView(t)
	if v.OverlayActive() {
		t.Fatal("OverlayActive should be false before anything is opened")
	}
	rightClickSummary(t, v)
}

// An open overlay gets first refusal, without activating background commands.
func TestSummaryOverlayTakesKeysBeforeTabSwitching(t *testing.T) {
	v := newSummaryTabView(t)
	rightClickSummary(t, v)

	v.HandleKey(tcell.NewEventKey(tcell.KeyRune, "1", tcell.ModNone))
	if v.activeTab() != TabSummary {
		t.Errorf("a key typed at the open overlay switched to tab %v, want it consumed by the overlay", v.activeTab())
	}
}

// Escape must reach the grid and close its native menu.
func TestSummaryOverlayClosesOnEscape(t *testing.T) {
	v := newSummaryTabView(t)
	rightClickSummary(t, v)

	v.HandleKey(namedKey(tcell.KeyEscape))
	if v.OverlayActive() {
		t.Error("Escape did not close the summary grid's context menu")
	}
}

func TestSummaryMenuDoesNotReturnAfterHiddenStatementSwitch(t *testing.T) {
	for _, height := range []int{8, 2} {
		v := newSummaryTabView(t)
		if err := v.SetPlanXML(twoStatementPlanXML); err != nil {
			t.Fatal(err)
		}
		v.setActiveTab(TabSummary)
		rightClickSummary(t, v)
		v.SetBounds(0, 0, 120, height)
		v.HandleKey(namedKey(tcell.KeyEscape))
		v.stepStatement(1)
		v.SetBounds(0, 0, 120, 40)
		if v.stmtIdx != 1 || v.OverlayActive() {
			t.Fatalf("height %d: hidden Summary menu survived a statement change", height)
		}
		v.setActiveTab(TabPlan)
		if v.activeTab() != TabPlan {
			t.Fatal("the previous statement's menu intercepted tab navigation")
		}
	}
}

// Switching pages retires the grid's popup rather than starving host input.
func TestSummaryOverlayNotReportedOutsideSummaryMode(t *testing.T) {
	v := newSummaryTabView(t)
	rightClickSummary(t, v)

	v.setActiveTab(TabPlan)
	if v.OverlayActive() {
		t.Error("OverlayActive stayed true after leaving Summary")
	}
	v.setActiveTab(TabTree)
	if v.OverlayActive() {
		t.Error("OverlayActive stayed true on Tree")
	}
}

// The cell cursor is what makes "Show Value" reachable at all, and the
// Status column carries an operator's full warning text — the exact thing
// that gets clipped to the column width. Right-clicking a row must select
// that cell and open the menu.
func TestSummaryRightClickSelectsCellAndOpensMenu(t *testing.T) {
	v := newSummaryTabView(t)
	rightClickSummary(t, v)

	if focusOf(v) != "surface" || !v.summarySt.grid.Focused() {
		t.Errorf("Summary right-click lacks native focus: focus=%v grid.Focused()=%v active=%v",
			focusOf(v), v.summarySt.grid.Focused(), v.active)
	}
}

// DataGrid offers its "Copy" item only when its own hook is set, and
// PlanView mirrors the host's OnCopyRequest across on every input event. A
// host that wires one must get a working Copy; one that doesn't must not be
// offered a menu entry that silently does nothing.
func TestSummaryCopyHookMirrorsHost(t *testing.T) {
	v := newSummaryTabView(t)
	if v.summarySt.grid.OnCopyRequest != nil {
		t.Fatal("grid started with a copy hook the host never set")
	}

	var copied string
	v.OnCopyRequest = func(s string) { copied = s }
	rightClickSummary(t, v)
	if v.summarySt.grid.OnCopyRequest == nil {
		t.Fatal("host's OnCopyRequest was not mirrored onto the grid, so Copy is missing from the menu")
	}

	// Drive the hook the way the menu item does, and check it reaches the host.
	v.summarySt.grid.OnCopyRequest("Hash Match")
	if copied != "Hash Match" {
		t.Errorf("copy hook delivered %q to the host, want %q", copied, "Hash Match")
	}

	v.OnCopyRequest = nil
	v.HandleKey(namedKey(tcell.KeyEscape))
	r := v.summarySt.grid.Bounds()
	v.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+summaryDataRowY, tcell.ButtonNone, tcell.ModNone))
	if v.summarySt.grid.OnCopyRequest != nil {
		t.Error("grid kept a copy hook after the host cleared its own, so Copy would appear and do nothing")
	}
}

// While the "Show Value" popup is open it owns the clipboard, so Ctrl+C
// copies its text rather than the closed grid's native cell selection.
func TestSummaryViewerOwnsClipboardWhileOpen(t *testing.T) {
	v := newSummaryTabView(t)
	gridText := v.summarySt.grid.SelectedCellsText()
	if v.SelectedText() != gridText || gridText == "" {
		t.Fatal("closed Summary must use native cell selection")
	}

	openShowValue(t, v)

	// SelectAll + HasSelection only report true through the viewer's own
	// read-only editor, so together they prove the viewer really is what's
	// open — OverlayActive alone would also be true for the context menu.
	v.SelectAll()
	if !v.summarySt.grid.HasSelection() {
		t.Fatal("the cell viewer holds no selection after SelectAll, so it never opened")
	}
	if !v.HasSelection() {
		t.Fatal("PlanView reported no selection while the cell viewer holds one")
	}
	if got := v.SelectedText(); got == "" || got != v.summarySt.grid.SelectedText() {
		t.Error("Ctrl+C did not return the viewer's text")
	}
}

func TestSummaryClipboardUsesNativeUnselectedViewerFallback(t *testing.T) {
	v := newSummaryTabView(t)
	want := v.summarySt.grid.SelectedCellsText()
	if want == "" {
		t.Fatal("fixture has no source cell")
	}
	v.summarySt.grid.ShowText("Preview", "viewer text")
	if got := v.SelectedText(); got != want {
		t.Fatalf("unselected viewer Copy = %q, want the native cell fallback %q", got, want)
	}
	v.SelectAll()
	if got := v.SelectedText(); got != "viewer text" {
		t.Fatalf("selected viewer Copy = %q, want viewer text", got)
	}
}

// Walk the native menu until Enter opens a selectable viewer, without
// assuming an item index around the optional Copy and native sort entries.
func openShowValue(t *testing.T, v *PlanView) {
	t.Helper()
	for steps := 1; steps < 20; steps++ {
		rightClickSummary(t, v)
		for range steps {
			v.HandleKey(namedKey(tcell.KeyDown))
		}
		tab, id := v.activeTab(), v.selectedID
		v.HandleKey(namedKey(tcell.KeyEnter))
		if v.activeTab() != tab || v.selectedID != id {
			t.Fatal("native Show Value must precede operator navigation items")
		}
		v.SelectAll()
		if v.summarySt.grid.HasSelection() {
			return
		}
		v.HandleKey(namedKey(tcell.KeyEscape))
	}
	t.Fatal("native menu did not offer Show Value")
}

// Enter while the cell menu is open must activate the highlighted item, not
// the summary's own jump-to-tree-node shortcut — which used to swallow it,
// leaving the menu open and the tree selection moved instead.
func TestSummaryMenuEnterActivatesItemNotNodeJump(t *testing.T) {
	v := newSummaryTabView(t)
	nodeBefore := v.selectedID

	openShowValue(t, v)
	v.SelectAll()
	if !v.summarySt.grid.HasSelection() {
		t.Error("Enter did not activate Show Value — the cell viewer never opened")
	}
	if v.selectedID != nodeBefore {
		t.Errorf("Enter jumped the tree selection (%d → %d) instead of driving the menu",
			nodeBefore, v.selectedID)
	}
}
