package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/tuikittest"
)

// Object Explorer geometry for the drag-arming tests: a 100x30 screen whose
// explorer pane is the splitter's first rect, columns [0, 30]. The tree
// box's border takes columns 0 and 30 — the splitter bar, which the panels'
// frame shares (SetJoinedFrames) — and its top/bottom rows, so nodes are
// drawn inside rect.Inner(1) and the vertical scrollbar, inset, over column
// 29: inside the pane, and distinct from the bar.
const (
	dragTestScreenW = 100
	dragTestScreenH = 30
	dragTestSplitX  = 30 // explorerSplit.SplitPos() at ratio 0.3
	dragTestLabelX  = 10 // well clear of the expander glyph at either depth
)

// eventQScreen is a tuikittest.Screen plus a real EventQ, so a background load
// kicked off by a click (postAndWake → wakeEventLoop) writes to a channel
// instead of dereferencing the embedded nil tcell.Screen.
type eventQScreen struct {
	*tuikittest.Screen
	q chan tcell.Event
}

func (s *eventQScreen) EventQ() chan tcell.Event { return s.q }

// newDragTestApp builds an App laid out like the real one, with an Object
// Explorer holding one expanded server root and childCount draggable
// children. Columns are used for the children: they're draggable
// (isDraggableNode) but childless (hasChildren), so clicking one can't
// trigger an expand and a background fetch.
func newDragTestApp(t *testing.T, childCount int) *App {
	t.Helper()
	a := newTestApp()
	a.menuBar = controls.NewMenuBar()
	a.toolbar = controls.NewToolbar()
	a.menuBar.SetToolbar(a.toolbar)
	a.contextMenu = &controls.ContextMenu{}
	installDialog(a, dialogs.NewAlertDialog())
	a.modals.Register(a.alertDialog())
	a.setScreen(&eventQScreen{
		Screen: tuikittest.NewScreen(dragTestScreenW, dragTestScreenH),
		q:      make(chan tcell.Event, 16),
	})
	a.explorerSplit = newVerticalSplitter()
	a.explorerSplit.SetBounds(0, 1, dragTestScreenW, dragTestScreenH-2)
	a.explorerSplit.SetRatio(0.3)

	// Bounds before content: the tree scrolls to keep its selection visible
	// on every SetNodes, and doing that against a still-zero-sized rect
	// leaves the scroll offset somewhere far past the end.
	left := a.explorerSplit.FirstRect()
	a.explorer.SetBounds(left.X, left.Y, left.W, left.H)
	if got := left.Right(); got != dragTestSplitX+1 {
		t.Fatalf("explorer pane right edge = %d, want %d (test geometry drifted)", got, dragTestSplitX+1)
	}

	sc := addTestConn(a, "testsrv")
	root := a.explorer.Selected()
	if root == nil {
		t.Fatal("AddRoot did not select the new root")
	}
	kids := make([]*explorerNode, childCount)
	for i := range kids {
		kids[i] = &explorerNode{
			label: "col",
			data:  nodeData{Type: NodeColumn, Schema: "dbo", Name: "col", conn: sc},
		}
	}
	root.Expanded = true
	a.explorer.SetChildren(root, kids)
	return a
}

func TestExplorerDropRejectsWorkspaceFrameButAcceptsInsetEditor(t *testing.T) {
	a := newDragTestApp(t, 1)
	a.panels.SetFramed(true)
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.layoutAll()
	n := a.explorer.NodeAt(dragTestLabelX, draggableChildRow(t, a))
	r := a.panels.Bounds()
	for _, point := range [][2]int{
		{r.X, r.Y + 3}, {r.Right() - 1, r.Y + 3},
		{r.X + 3, r.Y}, {r.X + 3, r.Bottom() - 1},
	} {
		a.dropExplorerNode(n, point[0], point[1])
		if qp.editor.Text() != "" {
			t.Fatal("Object Explorer drop inserted text through the workspace frame")
		}
	}
	editor := qp.editor.Bounds()
	if editor.X <= r.X || editor.Right() >= r.Right() || editor.Bottom() >= r.Bottom() {
		t.Fatal("query editor does not respect the shared frame inset")
	}
	a.dropExplorerNode(n, editor.X+1, editor.Y)
	if qp.editor.Text() != explorerDragText(n) {
		t.Fatal("drop inside the inset editor did not insert the quoted identifier")
	}
}

// draggableChildRow finds the screen row of the first draggable child, so
// the tests don't hard-code the tree's internal row arithmetic.
func draggableChildRow(t *testing.T, a *App) int {
	t.Helper()
	for y := range dragTestScreenH {
		if n := a.explorer.NodeAt(dragTestLabelX, y); n != nil && isDraggableNode(n.data.Type) {
			return y
		}
	}
	t.Fatal("no draggable child row found in the explorer pane")
	return 0
}

// draggedNode is the node a.drag carries, nil when none is armed.
func draggedNode(a *App) *explorerNode {
	n, _ := a.drag.Payload()
	return n
}

// selectDraggableChild leaves the selection on a draggable node — the
// precondition for the bug, since arming used to read Selected() rather than
// what the press actually landed on.
func selectDraggableChild(t *testing.T, a *App) {
	t.Helper()
	y := draggableChildRow(t, a)
	a.handleMouse(tcell.NewEventMouse(dragTestLabelX, y, tcell.Button1, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(dragTestLabelX, y, tcell.ButtonNone, tcell.ModNone))
	a.drag.Cancel() // that press legitimately armed one; clear it for the real assertion
	if n := a.explorer.Selected(); n == nil || !isDraggableNode(n.data.Type) {
		t.Fatalf("setup: selection is not a draggable node, got %+v", n)
	}
}

// A press on the tree's vertical scrollbar must not arm a node drag. It used
// to: arming was conditioned only on the press landing somewhere in the
// explorer pane and on Selected() being draggable. Because handleMouse's
// armed-drag branch swallows every later event, that killed the scrollbar drag
// outright — the thumb jumped to the press and then never followed the mouse.
func TestScrollbarPressDoesNotArmNodeDrag(t *testing.T) {
	a := newDragTestApp(t, 60) // far more rows than the pane's height
	selectDraggableChild(t, a)

	sbX := dragTestSplitX - 1 // tree rect.Right()-2, where the inset scrollbar paints
	a.handleMouse(tcell.NewEventMouse(sbX, 10, tcell.Button1, tcell.ModNone))
	if draggedNode(a) != nil {
		t.Errorf("press on the explorer scrollbar armed a node drag (%q)", draggedNode(a).label)
	}
	a.handleMouse(tcell.NewEventMouse(sbX, 10, tcell.ButtonNone, tcell.ModNone))
}

// A press on blank space below the last node leaves the selection untouched,
// so arming from Selected() picked up a node the user never grabbed —
// dropping it on the editor then inserted the wrong object.
func TestBlankAreaPressDoesNotArmNodeDrag(t *testing.T) {
	a := newDragTestApp(t, 2) // a couple of rows; the rest of the pane is blank
	selectDraggableChild(t, a)

	a.handleMouse(tcell.NewEventMouse(dragTestLabelX, 20, tcell.Button1, tcell.ModNone))
	if draggedNode(a) != nil {
		t.Errorf("press on blank space below the tree armed a drag of %q", draggedNode(a).label)
	}
	a.handleMouse(tcell.NewEventMouse(dragTestLabelX, 20, tcell.ButtonNone, tcell.ModNone))
}

// The real gesture must still work: a press on a draggable node's own row
// arms a drag of that node.
func TestNodeRowPressArmsNodeDrag(t *testing.T) {
	a := newDragTestApp(t, 5)
	y := draggableChildRow(t, a)

	a.handleMouse(tcell.NewEventMouse(dragTestLabelX, y, tcell.Button1, tcell.ModNone))
	if draggedNode(a) == nil {
		t.Fatal("press on a draggable node row did not arm a drag")
	}
	if draggedNode(a).data.Type != NodeColumn {
		t.Errorf("armed a drag of %v, want the column node under the cursor", draggedNode(a).data.Type)
	}
	a.handleMouse(tcell.NewEventMouse(dragTestLabelX, y, tcell.ButtonNone, tcell.ModNone))
}

func TestNodeRowPaddingPressArmsNodeDrag(t *testing.T) {
	a := newDragTestApp(t, 5)
	y := draggableChildRow(t, a)
	a.handleMouse(tcell.NewEventMouse(1, y, tcell.Button1, tcell.ModNone))
	if draggedNode(a) == nil || draggedNode(a) != a.explorer.NodeAt(1, y) {
		t.Fatal("press on row padding did not arm that node's drag")
	}
	a.handleMouse(tcell.NewEventMouse(1, y, tcell.ButtonNone, tcell.ModNone))
}

// Arming is not starting: a press held still, or nudged less than
// the drag threshold, must not start the drag (no ghost, nothing dropped).
// It used to start on the press itself, so every held click on a node showed
// the ghost. Moving past the threshold starts it.
func TestNodeDragStartsOnlyPastThreshold(t *testing.T) {
	a := newDragTestApp(t, 5)
	y := draggableChildRow(t, a)

	a.handleMouse(tcell.NewEventMouse(dragTestLabelX, y, tcell.Button1, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(dragTestLabelX, y, tcell.Button1, tcell.ModNone)) // held still
	a.handleMouse(tcell.NewEventMouse(dragTestLabelX+core.DefaultDragThreshold-1, y, tcell.Button1, tcell.ModNone))
	if draggedNode(a) == nil {
		t.Fatal("press on a draggable node row did not arm a drag")
	}

	if a.drag.Active() {
		t.Fatal("drag started before the pointer moved the drag threshold")
	}

	a.handleMouse(tcell.NewEventMouse(dragTestLabelX+core.DefaultDragThreshold, y, tcell.Button1, tcell.ModNone))
	if !a.drag.Active() {
		t.Error("drag did not start after the pointer moved the drag threshold")
	}
	a.handleMouse(tcell.NewEventMouse(dragTestLabelX, y, tcell.ButtonNone, tcell.ModNone))
	if draggedNode(a) != nil || a.drag.Active() {
		t.Error("release left the drag armed or active")
	}
}

func TestCollapsePressKeepsOriginalDragSource(t *testing.T) {
	a := newDragTestApp(t, 0)
	root := a.explorer.Selected()
	sc := resolveConn(root)
	a.explorer.SetBounds(0, 1, 30, 10)
	a.explorer.view.SetConnectedBranches(false)
	var siblings []*explorerNode
	for i := range 19 {
		name := fmt.Sprintf("before%d", i)
		siblings = append(siblings, &explorerNode{label: name, data: nodeData{Type: NodeTable, Name: name, Schema: "dbo", conn: sc}})
	}
	original := &explorerNode{label: "original", data: nodeData{Type: NodeTable, Name: "original", Schema: "dbo", conn: sc}}
	original.Expanded = true
	siblings = append(siblings, original, testLogin(sc, "tail"))
	a.explorer.SetChildren(root, siblings)
	children := make([]*explorerNode, 30)
	for i := range children {
		children[i] = testLogin(sc, fmt.Sprintf("descendant%d", i))
	}
	a.explorer.SetChildren(original, children)
	a.explorer.view.SelectID(original.ID())
	for range 3 {
		a.explorer.HandleMouse(tcell.NewEventMouse(10, 6, tcell.WheelDown, 0))
	}
	a.explorer.Draw(a.screen)
	const pressY = 6
	x := strings.Index(a.screen.(*eventQScreen).Row(pressY), "[-]")
	if x < 0 || a.explorer.NodeAt(x, pressY) != original {
		t.Fatal("setup: original expander is not on content line four")
	}
	right := a.explorerSplit.SecondRect()
	a.panels.SetBounds(right.X, right.Y, right.W, right.H)
	qp := NewQueryPanel(a, "Drop target")
	a.panels.AddPanel(qp)
	a.handleMouse(tcell.NewEventMouse(x, pressY, tcell.Button1, 0))
	if original.Expanded || a.explorer.Selected() != original || a.explorer.NodeAt(x, pressY) == original {
		t.Fatal("setup: collapse did not move another row under the original press")
	}
	if payload := draggedNode(a); payload != nil && payload != original {
		t.Errorf("collapse armed %q instead of the physical press source", payload.label)
	}
	target := qp.editor.Bounds()
	a.handleMouse(tcell.NewEventMouse(target.X+2, target.Y+1, tcell.Button1, 0))
	a.handleMouse(tcell.NewEventMouse(target.X+2, target.Y+1, tcell.ButtonNone, 0))
	if got := qp.editor.Text(); got != "" && got != "[dbo].[original]" {
		t.Errorf("collapse drag inserted a different object's identifier: %q", got)
	}
}

func TestNodeDragInterruptedByKeyboardOverlayDoesNotDrop(t *testing.T) {
	for _, overlay := range []string{"main menu", "context menu", "dismissed help", "none"} {
		t.Run(overlay, func(t *testing.T) {
			a := newDragTestApp(t, 3)
			a.menuBar.SetBounds(0, 0, dragTestScreenW)
			a.menuBar.SetMenus([]controls.Menu{{Label: "File", Items: []controls.MenuItem{{Label: "New"}}}})
			right := a.explorerSplit.SecondRect()
			a.panels.SetBounds(right.X, right.Y, right.W, right.H)
			qp := NewQueryPanel(a, "Drop target")
			a.panels.AddPanel(qp)
			y := draggableChildRow(t, a)
			target := qp.editor.Bounds()
			x, dropY := target.X+2, target.Y+1
			start := func(row int) {
				a.handleMouse(tcell.NewEventMouse(dragTestLabelX, row, tcell.Button1, 0))
				a.handleMouse(tcell.NewEventMouse(x, dropY, tcell.Button1, 0))
				if !a.drag.Active() {
					t.Fatal("setup: pointer did not start a tree drag")
				}
			}
			start(y)
			row, col := qp.editor.CursorPos()
			switch overlay {
			case "main menu":
				a.handleKey(tcell.NewEventKey(tcell.KeyF10, "", 0))
				if !a.menuBar.OverlayActive() {
					t.Fatal("setup: main menu did not open")
				}
			case "context menu":
				a.handleKey(tcell.NewEventKey(tcell.KeyF10, "", tcell.ModShift))
				if !a.contextMenu.OverlayActive() {
					t.Fatal("setup: context menu did not open")
				}
			case "dismissed help":
				a.handleKey(tcell.NewEventKey(tcell.KeyF1, "", 0))
				a.modals.Sync()
				a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
				a.modals.Sync()
			}
			a.handleMouse(tcell.NewEventMouse(x, dropY, tcell.ButtonNone, 0))
			want := ""
			if overlay == "none" {
				want = "[col]"
			}
			if got := qp.editor.Text(); got != want {
				t.Fatalf("drop after %s inserted %q, want %q", overlay, got, want)
			}
			if overlay != "none" {
				if r, c := qp.editor.CursorPos(); r != row || c != col || a.focus != focusOnExplorer {
					t.Fatal("interrupted drop changed the editor cursor or application focus")
				}
			}
			if a.drag.Armed() {
				t.Fatal("release left the drag armed")
			}
			a.contextMenu.Hide()
			a.menuBar.Close()
			start(y + 1)
			a.handleMouse(tcell.NewEventMouse(x, dropY, tcell.ButtonNone, 0))
			if got := qp.editor.Text(); got != want+"[col]" {
				t.Errorf("fresh drag after dismissal inserted %q, want %q", got, want+"[col]")
			}
		})
	}
}
