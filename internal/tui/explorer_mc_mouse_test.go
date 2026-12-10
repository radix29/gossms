package tui

import (
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/tuikittest"
)

// mcMouseTree is the shared selectionTree under an MC theme, drawn once so the
// tree has measured its content, with loads forbidden: every assertion below
// is about the gesture reaching the real ObjectExplorer.HandleMouse, not the
// lower TreeView helpers.
func mcMouseTree(t *testing.T, theme config.ColorTheme, w, h int) *selectionTree {
	t.Helper()
	st := newSelectionTree(t)
	st.a.cfg.Theme, st.a.cfg.IconStyle = theme, config.IconStyleNone
	st.a.explorer.SetBounds(0, 0, w, h)
	st.a.explorer.tree.Load = func(*explorerNode) { t.Fatal("mouse gesture started a load") }
	st.a.explorer.rebuild()
	st.a.explorer.Draw(tuikittest.NewScreen(w, h))
	st.selects = nil
	return st
}

func mcThemes() map[string]config.ColorTheme {
	return map[string]config.ColorTheme{"MC": config.ThemeMC, "MCRetro": config.ThemeMCRetro}
}

// mcClock stamps every synthetic mouse event so the tree's double-click rule
// (two presses within core.DoubleClickInterval) never reads the wall clock:
// tcell stamps NewEventMouse with time.Now(), so a stalled runner (-race, CI)
// could otherwise turn "within the interval" into "too late" or a pair of
// separate gestures into a double-click. press/release advance it past the
// interval; pressQuick stays inside it. Tests here are not parallel.
var mcClock = time.Unix(1700000000, 0)

func mcStamp(ev *tcell.EventMouse, step time.Duration) *tcell.EventMouse {
	mcClock = mcClock.Add(step)
	ev.SetEventTime(mcClock)
	return ev
}

func press(oe *ObjectExplorer, x, y int) bool {
	return oe.HandleMouse(mcStamp(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone), 2*core.DoubleClickInterval))
}

// pressQuick is press inside the double-click interval of the previous event.
func pressQuick(oe *ObjectExplorer, x, y int) bool {
	return oe.HandleMouse(mcStamp(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone), core.DoubleClickInterval/10))
}

func release(oe *ObjectExplorer, x, y int) {
	oe.HandleMouse(mcStamp(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone), core.DoubleClickInterval/10))
}

// In MC a press on a child's connector columns toggles it, a press on its text
// only selects, the press is acted on once however many resends follow, and
// the release re-arms it.
func TestExplorerMCConnectorToggleVersusText(t *testing.T) {
	for name, theme := range mcThemes() {
		t.Run(name, func(t *testing.T) {
			st := mcMouseTree(t, theme, 40, 30)
			oe := st.a.explorer
			// Rows: root y=1, Databases 2, Security 3 (depth 1: connector x 2..4, text from 5).
			if !press(oe, 5, 3) || oe.Selected() != st.security || !st.security.Expanded {
				t.Fatalf("text press must only select Security (expanded=%v)", st.security.Expanded)
			}
			release(oe, 5, 3)
			if len(st.selects) != 1 {
				t.Fatalf("selects = %d, want 1", len(st.selects))
			}
			for _, x := range []int{2, 4} { // first and last connector column
				if !press(oe, x, 3) || st.security.Expanded {
					t.Fatalf("connector x=%d must collapse Security", x)
				}
				// A resend of the held press, even drifting to the text, never re-toggles.
				press(oe, 5, 3)
				release(oe, x, 3)
				if st.security.Expanded {
					t.Fatalf("resend or release re-toggled at x=%d", x)
				}
				if !press(oe, x, 3) || !st.security.Expanded {
					t.Fatalf("second gesture at x=%d must expand again", x)
				}
				release(oe, x, 3)
			}
			if len(st.selects) != 1 {
				t.Fatalf("toggling the selected node refired OnSelect: %d", len(st.selects))
			}
		})
	}
}

// The root has no single-click expander (its prefix is zero wide); double-click
// on its text and the keyboard still collapse it.
func TestExplorerMCRootNeedsDoubleClickOrKeyboard(t *testing.T) {
	for name, theme := range mcThemes() {
		t.Run(name, func(t *testing.T) {
			st := mcMouseTree(t, theme, 40, 30)
			oe := st.a.explorer
			// The root's first text column is where a classic expander would sit.
			press(oe, 1, 1)
			release(oe, 1, 1)
			if !st.root.Expanded || oe.Selected() != st.root {
				t.Fatal("single click on the root toggled it")
			}
			pressQuick(oe, 2, 1) // second press on the same node inside the interval
			release(oe, 2, 1)
			if st.root.Expanded {
				t.Fatal("double-click on root text did not collapse it")
			}
			if !oe.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModNone)) || !st.root.Expanded {
				t.Fatal("keyboard Right did not re-expand the root")
			}
			if !oe.HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone)) || st.root.Expanded {
				t.Fatal("keyboard Left did not collapse the root")
			}
		})
	}
}

// Vertical scroll: the press resolves the row against the scrolled offset, and
// both the right-click callback and the context anchor are screen positions of
// that row.
func TestExplorerMCScrolledRowsAndContextAnchor(t *testing.T) {
	for name, theme := range mcThemes() {
		t.Run(name, func(t *testing.T) {
			st := mcMouseTree(t, theme, 40, 6) // inner height 4 of 7 rows
			oe := st.a.explorer
			st.selectNode(t, st.carol)
			oe.Draw(tuikittest.NewScreen(40, 6))
			for range 3 {
				oe.HandleMouse(tcell.NewEventMouse(5, 2, tcell.WheelDown, tcell.ModNone))
			}
			var gotID controls.TreeNodeID
			var gx, gy int
			oe.view.OnRightClick = func(id controls.TreeNodeID, x, y int) { gotID, gx, gy = id, x, y }
			// Bottom of a 4-row window over 7 rows is rows 3..6: logins, alice, bob, carol.
			press(oe, 8, 1) // logins' own row at the top: depth 2, connector x 5..7, text from 8
			release(oe, 8, 1)
			if oe.Selected() != st.logins {
				t.Fatalf("scrolled press selected %v, want Logins", oe.Selected().label)
			}
			if !oe.HandleMouse(tcell.NewEventMouse(12, 2, tcell.Button2, tcell.ModNone)) {
				t.Fatal("right click not handled")
			}
			if oe.nodeByID(gotID) != st.alice || gx != 12 || gy != 2 || oe.Selected() != st.alice {
				t.Fatalf("right click reported %v at %d,%d, selected %v", oe.nodeByID(gotID), gx, gy, oe.Selected().label)
			}
			x, y, ok := oe.SelectionAnchor()
			if !ok || x != 8 || y != 2 {
				t.Fatalf("anchor = %d,%d,%v, want 8,2 (alice depth 3: connector at column 8)", x, y, ok)
			}
		})
	}
}

// Horizontal scroll: the connector is a virtual column, so the press is
// translated by scrollX and the context anchor follows the scrolled connector.
func TestExplorerMCHorizontalScrollConnectorHit(t *testing.T) {
	for name, theme := range mcThemes() {
		t.Run(name, func(t *testing.T) {
			st := mcMouseTree(t, theme, 8, 30) // narrow enough that content scrolls by a full wheel step
			oe := st.a.explorer
			oe.HandleMouse(tcell.NewEventMouse(5, 4, tcell.WheelRight, tcell.ModNone)) // scrollX = 4
			// Logins (y=4) is depth 2: virtual connector 3..5 -> screen 1..3, text from screen 4.
			press(oe, 4, 4)
			release(oe, 4, 4)
			if oe.Selected() != st.logins || !st.logins.Expanded {
				t.Fatal("text press under scrollX must only select Logins")
			}
			press(oe, 3, 4)
			release(oe, 3, 4)
			if st.logins.Expanded {
				t.Fatal("connector press under scrollX did not collapse Logins")
			}
			if x, y, ok := oe.SelectionAnchor(); !ok || x != 2 || y != 4 {
				t.Fatalf("anchor under scrollX = %d,%d,%v, want 2,4", x, y, ok)
			}
		})
	}
}
