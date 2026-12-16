package planview

import (
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/tuikittest"
)

// planViewScreenW/H match newTreeTabView's SetBounds, so DrawOverlay
// centres the popup for a view of exactly this size.
const planViewScreenW, planViewScreenH = 120, 40

func TestSummaryCancellationDiscardsHeldInputAndAllowsFreshSelection(t *testing.T) {
	for _, transition := range []string{"refresh", "hide", "resize"} {
		t.Run(transition, func(t *testing.T) {
			root := &showplan.Node{ID: 0, PhysicalOp: "Root", EstSubtreeCost: 10}
			for i := 1; i < 30; i++ {
				root.Children = append(root.Children, &showplan.Node{ID: i, PhysicalOp: "Scan"})
			}
			v := summaryPageFixture(root)
			grid := v.summarySt.grid
			r := grid.Bounds()
			v.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+2, tcell.Button1, 0))
			switch transition {
			case "refresh":
				v.refreshSummary(true)
			case "hide":
				v.SetActive(false)
				v.SetActive(true)
			case "resize":
				v.SetBounds(0, 0, 90, 22)
				v.SetBounds(0, 0, 150, 35)
			}
			r = grid.Bounds()
			before := grid.SelectedRow()
			v.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+5, tcell.Button1, 0))
			if grid.SelectedRow() != before {
				t.Fatal("held input selected replacement Summary content")
			}
			v.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+5, tcell.ButtonNone, 0))
			v.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+4, tcell.Button1, 0))
			r0, c0, r1, c1 := grid.SelectionBounds()
			if grid.SelectedRow() != 2 || r0 != r1 || c0 != c1 {
				t.Fatal("fresh press continued a retired Summary drag")
			}
		})
	}
}

// openShowValueDrawn opens the cell viewer and draws one frame, returning
// the popup's centre, inside its read-only editor.
func openShowValueDrawn(t *testing.T, v *PlanView) (int, int) {
	t.Helper()
	openShowValue(t, v)
	v.DrawOverlay(tuikittest.NewScreen(planViewScreenW, planViewScreenH))
	cx, cy := planViewScreenW/2, planViewScreenH/2
	return cx, cy
}

// A gesture inside the "Show Value" popup ends with a release, and that
// release has to reach the grid: DataGrid hands it to the popup's editor,
// whose HandleMouse clears mouseDragging on a release regardless of
// position, precisely so a drag terminates cleanly wherever it ends.
// Losing the release would leave the latch armed, making the next press
// look like more of the
// same drag, extending the selection instead of re-anchoring it.
func TestSummaryViewerReleaseClearsDragLatch(t *testing.T) {
	v := newSummaryTabView(t)
	cx, cy := openShowValueDrawn(t, v)

	// Baseline: with no latch armed, a press re-anchors the selection onto
	// the click, so nothing stays selected. This is what the press after
	// the release must also do.
	v.SelectAll()
	v.HandleMouse(tcell.NewEventMouse(cx, cy, tcell.Button1, tcell.ModNone))
	if v.summarySt.grid.HasSelection() {
		t.Fatal("a press with no drag in progress failed to re-anchor the selection")
	}

	v.HandleMouse(tcell.NewEventMouse(cx, cy, tcell.ButtonNone, tcell.ModNone))

	// The popup holds one short cell value, so every click in it lands on the
	// same text position: press two of them and the editor reads a
	// double-click and selects the word, which would mask what this test is
	// checking. A double-click doesn't pair with a third press (see
	// Editor.pressIsDouble), so spending one here leaves the press below a
	// fresh one.
	v.HandleMouse(tcell.NewEventMouse(cx, cy, tcell.Button1, tcell.ModNone))
	v.HandleMouse(tcell.NewEventMouse(cx, cy, tcell.ButtonNone, tcell.ModNone))

	v.SelectAll()
	v.HandleMouse(tcell.NewEventMouse(cx, cy, tcell.Button1, tcell.ModNone))
	if v.summarySt.grid.HasSelection() {
		t.Error("a fresh press in the cell viewer extended the previous selection — the release never reached the grid, leaving its drag latch armed")
	}
}

// The release must not disturb the popup on its way through, and
// PlanView's own tab-row/statement-bar latch has to come down with it —
// it's the same physical gesture.
func TestSummaryViewerReleaseKeepsPopupAndClearsOwnLatch(t *testing.T) {
	v := newSummaryTabView(t)
	cx, cy := openShowValueDrawn(t, v)

	v.HandleMouse(tcell.NewEventMouse(cx, cy, tcell.Button1, tcell.ModNone))
	v.HandleMouse(tcell.NewEventMouse(cx, cy, tcell.ButtonNone, tcell.ModNone))

	if !v.summarySt.grid.OverlayActive() {
		t.Error("releasing inside the cell viewer closed it")
	}
	if _, held := v.operators.drag.Owner(); held {
		t.Error("PlanView kept its own drag latch armed after the release")
	}
}
