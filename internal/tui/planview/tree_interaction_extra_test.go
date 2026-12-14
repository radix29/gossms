package planview

import (
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func treeRowIDs(v *PlanView) []int {
	ids := make([]int, len(v.treeSt.rows))
	for i, r := range v.treeSt.rows {
		ids[i] = r.node.ID
	}
	return ids
}

func rectText(s *tuikittest.Screen, r core.Rect) string {
	var sb strings.Builder
	for y := r.Y; y < r.Bottom(); y++ {
		for x := r.X; x < r.Right(); x++ {
			sb.WriteRune(s.RuneAt(x, y))
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

func firstExpandableNonRoot(t *testing.T, v *PlanView) int {
	t.Helper()
	for i, r := range v.treeSt.rows {
		if i > 0 && len(r.node.Children) > 0 {
			return i
		}
	}
	t.Fatal("fixture has no expandable non-root operator")
	return -1
}

func TestTreeCollapseExpandKeepsSelectionIndexAndRestoresSubtree(t *testing.T) {
	v := newTreeTabView(t)
	idx := firstExpandableNonRoot(t, v)
	id := v.treeSt.rows[idx].node.ID
	v.selectNode(id)
	before := treeRowIDs(v)

	v.HandleKey(namedKey(tcell.KeyLeft))
	if len(v.treeSt.rows) >= len(before) {
		t.Fatalf("Left did not hide descendants: rows %d -> %d", len(before), len(v.treeSt.rows))
	}
	if v.selectedID != id || v.selectedRowIndex() != idx {
		t.Fatalf("collapse moved selection: id %d idx %d, want id %d idx %d", v.selectedID, v.selectedRowIndex(), id, idx)
	}
	v.HandleKey(namedKey(tcell.KeyRight))
	after := treeRowIDs(v)
	if len(after) != len(before) {
		t.Fatalf("expand restored %d rows, want %d", len(after), len(before))
	}
	for i := range after {
		if after[i] != before[i] {
			t.Fatalf("row %d = node %d after re-expand, want %d", i, after[i], before[i])
		}
	}
	if v.selectedID != id || v.selectedRowIndex() != idx {
		t.Fatalf("expand moved selection: id %d idx %d, want id %d idx %d", v.selectedID, v.selectedRowIndex(), id, idx)
	}
}

func TestTreeEndScrollsLastRowIntoViewAndDrawsItSelected(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	theme.SetPalette(theme.Default)
	v := newTreeTabView(t)
	v.SetBounds(0, 0, 120, 8)
	if len(v.treeSt.rows) <= v.treePaneRect.H {
		t.Fatalf("fixture needs scrolling: %d rows, pane height %d", len(v.treeSt.rows), v.treePaneRect.H)
	}
	v.HandleKey(namedKey(tcell.KeyEnd))
	last := len(v.treeSt.rows) - 1
	if v.selectedRowIndex() != last {
		t.Fatalf("End selected row %d, want %d", v.selectedRowIndex(), last)
	}
	_, visibleH := v.treeView().Visible()
	if want := len(v.treeSt.rows) - visibleH; v.treeSt.vp.Y != want {
		t.Fatalf("scroll = %d, want %d (last row on the pane's bottom line)", v.treeSt.vp.Y, want)
	}
	s := tuikittest.NewScreen(120, 8)
	v.Draw(s)
	y := v.treePaneRect.Y + visibleH - 1
	if !strings.Contains(rectText(s, core.Rect{X: v.treePaneRect.X, Y: y, W: v.treePaneRect.W, H: 1}), v.treeSt.rows[last].node.DisplayOp()) {
		t.Fatalf("last operator is not drawn on the bottom tree line\n%s", s.Snapshot())
	}
	if st := s.StyleAt(v.treePaneRect.X, y); st.GetBackground() != tcell.NewRGBColor(0, 122, 204) {
		t.Fatalf("bottom row is not drawn selected: %v", st)
	}
}

func TestTreeMouseAndKeyboardSelectionDriveSamePanes(t *testing.T) {
	v := newTreeTabView(t)
	v.HandleKey(keyRune('o')) // Properties
	s := tuikittest.NewScreen(120, 40)

	target := 2
	if len(v.treeSt.rows) <= target {
		t.Fatalf("fixture has %d rows", len(v.treeSt.rows))
	}
	v.Draw(s)
	rootDetails, rootProps := rectText(s, v.detailsContentRect), rectText(s, v.bottomRect)

	v.HandleMouse(tcell.NewEventMouse(v.treePaneRect.X+1, v.treePaneRect.Y+target, tcell.Button1, tcell.ModNone))
	v.HandleMouse(tcell.NewEventMouse(v.treePaneRect.X+1, v.treePaneRect.Y+target, tcell.ButtonNone, tcell.ModNone))
	if v.selectedRowIndex() != target {
		t.Fatalf("mouse selected row %d, want %d", v.selectedRowIndex(), target)
	}
	v.Draw(s)
	mouseDetails, mouseProps := rectText(s, v.detailsContentRect), rectText(s, v.bottomRect)

	v.HandleKey(namedKey(tcell.KeyHome))
	v.HandleKey(namedKey(tcell.KeyDown))
	v.HandleKey(namedKey(tcell.KeyDown))
	if v.selectedRowIndex() != target {
		t.Fatalf("keyboard selected row %d, want %d", v.selectedRowIndex(), target)
	}
	v.Draw(s)
	if got := rectText(s, v.detailsContentRect); got != mouseDetails {
		t.Errorf("details differ between mouse and keyboard selection\nmouse:\n%s\nkey:\n%s", mouseDetails, got)
	}
	if got := rectText(s, v.bottomRect); got != mouseProps {
		t.Errorf("properties differ between mouse and keyboard selection")
	}
	if mouseDetails == rootDetails || mouseProps == rootProps {
		t.Error("details/properties did not change from the root's after selecting another operator")
	}
}

func TestTreeLivePollsKeepCollapsedDeepNodeAndSelection(t *testing.T) {
	v := newTreeTabView(t)
	p := v.Plan()
	v.SetLive(p, liveCountersFor(p))
	idx := firstExpandableNonRoot(t, v)
	id := v.treeSt.rows[idx].node.ID
	v.selectNode(id)
	v.HandleKey(namedKey(tcell.KeyLeft))
	collapsed := treeRowIDs(v)

	for i := 0; i < 3; i++ {
		counters := liveCountersFor(p)
		counters[id] = showplan.LiveCounters{NodeID: id, Rows: int64(10 * (i + 1)), EstRows: 100, State: showplan.LiveRunning}
		v.SetLive(p, counters)
		v.Draw(tuikittest.NewScreen(120, 40))
		got := treeRowIDs(v)
		if !slices.Equal(got, collapsed) {
			t.Fatalf("poll %d changed visible rows: %v, want %v", i, got, collapsed)
		}
		if v.selectedID != id || v.selectedRowIndex() != idx || !v.treeSt.collapsed[id] {
			t.Fatalf("poll %d lost selection/collapse: id %d idx %d collapsed %v", i, v.selectedID, v.selectedRowIndex(), v.treeSt.collapsed[id])
		}
	}
}

func TestTreeNarrowRedrawKeepsSelectedAndWarningRowStyles(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	theme.SetPalette(theme.Default)
	v := newTreeTabView(t)
	warn := v.treeSt.rows[1].node
	warn.Warnings = []string{"w"}
	s := tuikittest.NewScreen(120, 40)
	for _, w := range []int{120, 50, 24} {
		v.SetBounds(0, 0, w, 40)
		v.Draw(s)
		r := v.treePaneRect
		if st := s.StyleAt(r.X, r.Y); st.GetBackground() != tcell.NewRGBColor(0, 122, 204) {
			t.Fatalf("width %d: selected root lost its style: %v", w, st)
		}
		if st := s.StyleAt(r.X, r.Y+1); st.GetForeground() != theme.Active().Warning {
			t.Fatalf("width %d: warning row lost its foreground: %v", w, st)
		}
	}
}

func newHorizontalTreeView(t *testing.T) *PlanView {
	t.Helper()
	v := newTreeTabView(t)
	root := v.currentStatement().Root
	root.PhysicalOp = "WideOperator_" + strings.Repeat("abcdef", 24) + "_TAIL"
	root.LogicalOp = ""
	v.rebuildTreeRows()
	return v
}

func TestTreeHorizontalKeysAndWheelPreserveSelection(t *testing.T) {
	v := newHorizontalTreeView(t)
	r := v.treePaneRect
	s := tuikittest.NewScreen(120, 40)
	v.Draw(s)
	before := rectText(s, core.Rect{X: r.X, Y: r.Y, W: r.W, H: 1})
	details := rectText(s, v.detailsPaneRect)
	selected := v.selectedID
	for _, ev := range []*tcell.EventKey{
		tcell.NewEventKey(tcell.KeyRight, "", tcell.ModShift),
		tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModShift),
	} {
		if !v.HandleKey(ev) {
			t.Fatal("horizontal key was not handled")
		}
		v.Draw(s)
		after := rectText(s, core.Rect{X: r.X, Y: r.Y, W: r.W, H: 1})
		if ev.Key() == tcell.KeyRight && after == before {
			t.Fatal("Shift+Right did not scroll the clipped operator")
		}
		if ev.Key() == tcell.KeyLeft && after != before {
			t.Fatal("Shift+Left did not restore the operator's start")
		}
		if v.selectedID != selected || rectText(s, v.detailsPaneRect) != details {
			t.Fatal("horizontal scrolling changed the selection or Details")
		}
	}
	for _, ev := range []*tcell.EventMouse{
		tcell.NewEventMouse(r.X+1, r.Y, tcell.WheelRight, tcell.ModNone),
		tcell.NewEventMouse(r.X+1, r.Y, tcell.WheelDown, tcell.ModShift),
	} {
		v.HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModShift))
		if !v.HandleMouse(ev) {
			t.Fatal("horizontal wheel was not handled")
		}
		v.Draw(s)
		if rectText(s, core.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}) == before {
			t.Fatal("horizontal wheel did not scroll the operator")
		}
		if v.selectedID != selected {
			t.Fatal("horizontal wheel changed selection")
		}
	}
}

func TestTreeHorizontalBarOwnsDragAndRevealsTail(t *testing.T) {
	v := newHorizontalTreeView(t)
	v.SetBounds(0, 0, 120, 7)
	r := v.treePaneRect
	selected := v.selectedID
	vertical := v.treeSt.vp.Y
	if v.treeView().MaxY() == 0 {
		t.Fatal("fixture needs both scrollbars")
	}
	v.HandleMouse(tcell.NewEventMouse(r.X+r.W/2, r.Bottom()-1, tcell.Button1, tcell.ModNone))
	if z, held := v.drag.Owner(); !held || z != pzTreeBar {
		t.Fatal("horizontal bar did not claim the drag")
	}
	v.HandleMouse(tcell.NewEventMouse(r.Right()+30, r.Y, tcell.Button1, tcell.ModNone))
	s := tuikittest.NewScreen(120, 40)
	v.Draw(s)
	if !strings.Contains(rectText(s, core.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}), "_TAIL") {
		t.Fatalf("horizontal drag did not reveal the operator's end\n%s", s.Snapshot())
	}
	if v.selectedID != selected || v.treeSt.vp.Y != vertical {
		t.Fatal("horizontal bar drag changed the selection or vertical offset")
	}
	v.HandleMouse(tcell.NewEventMouse(r.Right()+30, r.Y, tcell.ButtonNone, tcell.ModNone))
	if _, held := v.drag.Owner(); held {
		t.Fatal("horizontal scrollbar gesture did not end outside the pane")
	}
	v.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y+1, tcell.Button1, tcell.ModNone))
	v.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y+1, tcell.ButtonNone, tcell.ModNone))
	if v.selectedID != v.treeSt.rows[1].node.ID {
		t.Fatal("row click after horizontal scrolling selected the wrong operator")
	}
}

func TestTreeHorizontalScrollSurvivesRelayoutAndResetsForNewPlan(t *testing.T) {
	v := newHorizontalTreeView(t)
	s := tuikittest.NewScreen(120, 40)
	v.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModShift))
	v.Draw(s)
	r := v.treePaneRect
	scrolled := rectText(s, core.Rect{X: r.X, Y: r.Y, W: r.W, H: 1})
	v.SetBounds(0, 0, 120, 40)
	v.Draw(s)
	if got := rectText(s, core.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}); got != scrolled {
		t.Fatal("unchanged bounds reset manual horizontal scrolling")
	}
	v.SetPlan(loadTestPlan(t))
	v.setActiveTab(TabTree)
	v.Draw(s)
	root := v.currentStatement().Root.DisplayOp()
	if !strings.Contains(rectText(s, core.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}), root) {
		t.Fatal("a new plan inherited the previous horizontal offset")
	}
}

func TestTreeHorizontalScrollClampsOnCollapseAndResize(t *testing.T) {
	v := newHorizontalTreeView(t)
	root := v.currentStatement().Root
	root.Children[0].PhysicalOp = root.PhysicalOp
	root.PhysicalOp = "Root"
	v.rebuildTreeRows()
	vp := v.treeView()
	vp.ScrollTo(vp.MaxX(), vp.MaxY())
	if vp.X == 0 {
		t.Fatal("fixture did not overflow horizontally")
	}
	if !v.collapseSelected() {
		t.Fatal("root did not collapse")
	}
	w, h := vp.Visible()
	if vp.X != 0 || vp.Y != 0 || w != v.treePaneRect.W || h != v.treePaneRect.H {
		t.Fatal("collapse left stale offsets or scrollbars")
	}
	v.expandSelected()
	vp.ScrollTo(vp.MaxX(), 0)
	v.SetBounds(0, 0, 800, 40)
	if vp.X != 0 || v.selectedID != root.ID {
		t.Fatal("growing the pane did not clamp the horizontal offset without changing selection")
	}
}

func TestTreeHorizontalScrollHandlesWideGraphemeAtLeftEdge(t *testing.T) {
	v := newTreeTabView(t)
	v.treeSt.rows = []treeRow{{node: &showplan.Node{
		ID: 9001, PhysicalOp: "A界e\u0301_" + strings.Repeat("x", 100),
	}}}
	r := core.Rect{X: 3, Y: 2, W: 18, H: 3}
	v.treePaneRect = r
	v.treeView().ScrollTo(2, 0)
	s := tuikittest.NewScreen(30, 8)
	core.FillRect(s, core.Rect{W: 30, H: 8}, 'Z', theme.StylePanel())
	v.drawTreePane(s)
	if got, _, _ := s.Get(r.X, r.Y); got != " " {
		t.Fatalf("partially scrolled wide character left a fragment: %q", got)
	}
	if got, _, _ := s.Get(r.X+1, r.Y); got != "e\u0301" {
		t.Fatalf("combining grapheme after the wide character = %q", got)
	}
	if s.RuneAt(r.X-1, r.Y) != 'Z' || s.RuneAt(r.Right(), r.Y) != 'Z' || s.RuneAt(r.X, r.Bottom()) != 'Z' {
		t.Fatal("scrolled text or scrollbars escaped the tree pane")
	}
}

func TestTreeSelectionRevealsDeepOperatorHorizontally(t *testing.T) {
	v := newTreeTabView(t)
	leaf := &showplan.Node{ID: 9001, PhysicalOp: "DeepOperator"}
	n := leaf
	for id := 9002; id < 9030; id++ {
		n = &showplan.Node{ID: id, PhysicalOp: "Parent", Children: []*showplan.Node{n}}
	}
	v.currentStatement().Root.Children = []*showplan.Node{n}
	v.rebuildTreeRows()
	v.selectNode(leaf.ID)
	s := tuikittest.NewScreen(120, 40)
	v.Draw(s)
	if v.treeSt.vp.X == 0 || !strings.Contains(rectText(s, v.treePaneRect), leaf.PhysicalOp) {
		t.Fatalf("selecting a deep operator did not reveal its title\n%s", s.Snapshot())
	}
	v.HandleKey(namedKey(tcell.KeyHome))
	if v.treeSt.vp.X != 0 || v.selectedID != v.currentStatement().Root.ID {
		t.Fatal("Home did not reveal the root at the origin")
	}
}

func TestTreeHorizontalScrollSurvivesLivePoll(t *testing.T) {
	v := newHorizontalTreeView(t)
	p := v.Plan()
	v.SetLive(p, liveCountersFor(p))
	v.treeView().ScrollTo(10, 0)
	v.SetLive(p, liveCountersFor(p))
	v.Draw(tuikittest.NewScreen(120, 40))
	if v.treeSt.vp.X != 10 {
		t.Fatal("a live counters update reset manual horizontal scrolling")
	}
}

func TestTreeScrollbarReleaseAfterTabSwitch(t *testing.T) {
	v := newHorizontalTreeView(t)
	r := v.treePaneRect
	v.HandleMouse(tcell.NewEventMouse(r.X+1, r.Bottom()-1, tcell.Button1, tcell.ModNone))
	if !v.treeSt.vp.Dragging() {
		t.Fatal("fixture did not start a scrollbar drag")
	}
	v.HandleKey(keyRune('1'))
	v.HandleMouse(tcell.NewEventMouse(r.X, r.Y, tcell.ButtonNone, tcell.ModNone))
	if v.treeSt.vp.Dragging() {
		t.Fatal("switching tabs stranded the tree scrollbar's drag latch")
	}
}

func TestTreeExpandingWideSubtreeKeepsBottomSelectionVisible(t *testing.T) {
	for name, key := range map[string]tcell.Key{"Right": tcell.KeyRight, "Enter": tcell.KeyEnter} {
		t.Run(name, func(t *testing.T) {
			v := newTreeTabView(t)
			root := v.currentStatement().Root
			root.PhysicalOp, root.LogicalOp = "Root", ""
			root.Children = nil
			for id := 100; id < 117; id++ {
				root.Children = append(root.Children, &showplan.Node{ID: id, PhysicalOp: "Short"})
			}
			n := root.Children[8]
			n.PhysicalOp = "Expandable"
			n.Children = []*showplan.Node{{ID: 200, PhysicalOp: strings.Repeat("Wide", 30)}}
			v.treeSt.collapsed[n.ID] = true
			v.rebuildTreeRows()
			v.SetBounds(0, 0, 120, 8)
			v.selectNode(n.ID)
			vp := v.treeView()
			_, beforeH := vp.Visible()
			if vp.MaxX() != 0 || v.selectedRowIndex() != vp.Y+beforeH-1 {
				t.Fatal("fixture must start with the collapsed selection on the last row")
			}
			v.HandleKey(namedKey(key))
			_, h := vp.Visible()
			idx := v.selectedRowIndex()
			if vp.MaxX() == 0 || idx < vp.Y || idx >= vp.Y+h {
				t.Fatal("new horizontal scrollbar covered the expanded selection")
			}
			s := tuikittest.NewScreen(120, 8)
			v.Draw(s)
			y := v.treePaneRect.Y + idx - vp.Y
			if !strings.Contains(rectText(s, core.Rect{X: v.treePaneRect.X, Y: y, W: v.treePaneRect.W, H: 1}), n.PhysicalOp) {
				t.Fatal("expanded selection was not drawn")
			}
			v.HandleMouse(tcell.NewEventMouse(v.treePaneRect.X+2, y, tcell.Button1, tcell.ModNone))
			v.HandleMouse(tcell.NewEventMouse(v.treePaneRect.X+2, y, tcell.ButtonNone, tcell.ModNone))
			if !v.treeSt.collapsed[n.ID] {
				t.Fatal("clicking the selected row grabbed the scrollbar instead of collapsing it")
			}
		})
	}
}

func TestLiveTreeCanPanTextHiddenByCounters(t *testing.T) {
	v := newTreeTabView(t)
	root := v.currentStatement().Root
	root.PhysicalOp, root.LogicalOp, root.Children = "Seek", strings.Repeat("L", 20)+"_TAIL", nil
	v.rebuildTreeRows()
	v.SetLive(v.Plan(), map[int]showplan.LiveCounters{
		root.ID: {NodeID: root.ID, Rows: 123, EstRows: 456, State: showplan.LiveRunning},
	})
	v.treePaneRect = core.Rect{W: 60, H: 5}
	s := tuikittest.NewScreen(70, 8)
	v.drawTreePane(s)
	before := rectText(s, core.Rect{W: 60, H: 1})
	if !strings.Contains(before, "123 of 456") || strings.Contains(before, "_TAIL") {
		t.Fatal("fixture needs counters to obscure a mid-length row's tail")
	}
	if !v.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModShift)) {
		t.Fatal("Shift+Right was not handled")
	}
	v.drawTreePane(s)
	if v.treeSt.vp.X == 0 || !strings.Contains(rectText(s, core.Rect{W: 60, H: 1}), "_TAIL") {
		t.Fatal("horizontal scrolling cannot reach text hidden only by live counters")
	}
}

func TestTreeSplitterKeepsBottomSelectionAboveNewScrollbar(t *testing.T) {
	v := newTreeTabView(t)
	v.SetBounds(0, 0, 240, 10)
	vp := v.treeView()
	_, h := vp.Visible()
	if vp.MaxX() != 0 || len(v.treeSt.rows) <= h {
		t.Fatal("fixture needs vertical overflow without horizontal overflow")
	}
	id := v.treeSt.rows[h-1].node.ID
	v.selectNode(id)
	r := v.treePaneRect
	v.HandleMouse(tcell.NewEventMouse(r.Right(), r.Y+1, tcell.Button1, tcell.ModNone))
	v.HandleMouse(tcell.NewEventMouse(r.X+30, r.Y+1, tcell.Button1, tcell.ModNone))
	v.HandleMouse(tcell.NewEventMouse(r.X+30, r.Y+1, tcell.ButtonNone, tcell.ModNone))
	_, h = vp.Visible()
	idx := v.selectedRowIndex()
	if vp.MaxX() == 0 || idx < vp.Y || idx >= vp.Y+h || v.selectedID != id {
		t.Fatal("splitter-created scrollbar hid or changed the selection")
	}
}

func TestTreeSingleRowKeepsOperatorAndScrollsWithoutBars(t *testing.T) {
	v := newHorizontalTreeView(t)
	r := core.Rect{X: 3, Y: 2, W: 40, H: 1}
	v.treePaneRect = r
	s := tuikittest.NewScreen(50, 6)
	core.FillRect(s, core.Rect{W: 50, H: 6}, 'Z', theme.StylePanel())
	v.drawTreePane(s)
	if !strings.Contains(rectText(s, r), "WideOperator") {
		t.Fatal("scrollbar consumed the only operator row")
	}
	v.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModShift))
	v.drawTreePane(s)
	if v.treeSt.vp.X == 0 || s.RuneAt(r.X, r.Bottom()) != 'Z' {
		t.Fatal("single-row panning failed or painted outside the pane")
	}
	id := v.treeSt.rows[1].node.ID
	v.treeView().ScrollTo(0, 1)
	v.handleTreeTabMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.Button1, tcell.ModNone))
	if v.selectedID != id {
		t.Fatal("single-row click grabbed a scrollbar instead of selecting the visible operator")
	}
}

func TestTreeEmptyPaneCannotCaptureHeaderClick(t *testing.T) {
	v := newHorizontalTreeView(t)
	v.treePaneRect = core.Rect{X: 3, Y: 3, W: 40}
	ev := tcell.NewEventMouse(5, 2, tcell.Button1, tcell.ModNone)
	if v.handleTreeTabMouse(ev) || v.treeSt.vp.Dragging() || v.treeSt.vp.X != 0 {
		t.Fatal("an invisible scrollbar captured the metrics-header click")
	}
}

func TestTreeBottomSectionLeavesRoomForAnOperatorAndBar(t *testing.T) {
	v := newHorizontalTreeView(t)
	v.contentRect = core.Rect{W: 82, H: 6}
	v.bottomMode = bottomProperties
	v.layoutTree()
	s := tuikittest.NewScreen(82, 6)
	v.drawTreePane(s)
	if !strings.Contains(rectText(s, v.treePaneRect), "WideOperator") || v.bottomRect.H == 0 {
		t.Fatal("supplementary Properties section left no operator above the horizontal bar")
	}
}

func TestTreeNarrowScrollDoesNotSkipText(t *testing.T) {
	for _, input := range []string{"key", "wheel", "shift-wheel"} {
		t.Run(input, func(t *testing.T) {
			v := newTreeTabView(t)
			v.currentStatement().Root = &showplan.Node{ID: v.selectedID, PhysicalOp: "Index Scan"}
			v.rebuildTreeRows()
			v.treePaneRect = core.Rect{W: 3, H: 1}
			v.treeView()
			switch input {
			case "key":
				v.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModShift))
			case "wheel":
				v.handleTreeTabMouse(tcell.NewEventMouse(1, 0, tcell.WheelRight, tcell.ModNone))
			default:
				v.handleTreeTabMouse(tcell.NewEventMouse(1, 0, tcell.WheelDown, tcell.ModShift))
			}
			s := tuikittest.NewScreen(3, 1)
			v.drawTreePane(s)
			if !strings.Contains(rectText(s, v.treePaneRect), "e") {
				t.Fatal("narrow panning skipped an unreachable character")
			}
		})
	}
}

func TestTreeHiddenSummaryCannotKeepOrAcquireFocus(t *testing.T) {
	for _, height := range []int{6, 7} {
		v := newHorizontalTreeView(t)
		v.HandleKey(keyRune('o'))
		v.HandleKey(keyRune('o'))
		v.HandleKey(namedKey(tcell.KeyTab))
		if !v.bottomFocused {
			t.Fatal("fixture did not focus the visible Summary")
		}
		v.SetBounds(0, 0, 120, height)
		if v.bottomFocused {
			t.Fatalf("height %d: hidden Summary kept focus", height)
		}
		v.HandleKey(namedKey(tcell.KeyTab))
		if v.bottomFocused {
			t.Fatal("Tab focused an unavailable Summary")
		}
		v.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModShift))
		if v.treeSt.vp.X == 0 {
			t.Fatal("hidden Summary swallowed horizontal Tree navigation")
		}
	}
}

func TestTreeSplitterRevealsDeepTitleWithoutResettingManualPan(t *testing.T) {
	for _, manual := range []bool{false, true} {
		v := newHorizontalTreeView(t)
		if !manual {
			v.selectNode(7)
		} else {
			v.treeView().ScrollTo(v.treeSt.vp.MaxX(), 0)
		}
		before := v.treeSt.vp.X
		r := v.treePaneRect
		v.HandleMouse(tcell.NewEventMouse(r.Right(), r.Y+1, tcell.Button1, tcell.ModNone))
		v.HandleMouse(tcell.NewEventMouse(20, r.Y+1, tcell.Button1, tcell.ModNone))
		v.HandleMouse(tcell.NewEventMouse(20, r.Y+1, tcell.ButtonNone, tcell.ModNone))
		if manual {
			if v.treeSt.vp.X != before {
				t.Fatal("splitter resize undid deliberate horizontal panning")
			}
		} else {
			s := tuikittest.NewScreen(120, 40)
			v.drawTreePane(s)
			firstWord := strings.Fields(v.selectedNode().DisplayOp())[0]
			y := v.treePaneRect.Y + v.selectedRowIndex() - v.treeSt.vp.Y
			if !strings.Contains(rectText(s, core.Rect{X: v.treePaneRect.X, Y: y, W: v.treePaneRect.W, H: 1}), firstWord) {
				t.Fatal("narrowed Tree pane shows only indentation for the selected operator")
			}
		}
	}
}

func TestTreeSplitterReleaseSurvivesTabSwitch(t *testing.T) {
	v := newHorizontalTreeView(t)
	r := v.treePaneRect
	v.HandleMouse(tcell.NewEventMouse(r.Right(), r.Y+1, tcell.Button1, tcell.ModNone))
	v.HandleKey(keyRune('1'))
	v.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, tcell.ModNone))
	v.HandleKey(keyRune('2'))
	v.HandleMouse(tcell.NewEventMouse(r.X+10, r.Bottom()-1, tcell.Button1, tcell.ModNone))
	if owner, held := v.drag.Owner(); !held || owner != pzTreeBar {
		t.Fatal("inactive splitter's stale drag stole the next scrollbar press")
	}
}

func TestTreeBarUsesActualBottomEdgeWhenSectionDoesNotFit(t *testing.T) {
	for _, mode := range []bottomMode{bottomProperties, bottomSummary} {
		v := newHorizontalTreeView(t)
		v.bottomMode = mode
		v.SetBounds(0, 0, 40, 6)
		if v.bottomHeaderRect.H != 0 {
			t.Fatal("fixture must leave the requested bottom section unrendered")
		}

		s := tuikittest.NewScreen(40, 6)
		v.Draw(s)
		r := v.treePaneRect
		if got := s.RuneAt(r.Right()-2, r.Bottom()-1); got != '░' {
			t.Fatalf("tree track over frame = %q, want shaded track", got)
		}
	}
}

func TestTreeTwoColumnPaneKeepsBadgeAndCanReachTitle(t *testing.T) {
	v := New()
	if err := v.SetPlanXML(twoStatementPlanXML); err != nil {
		t.Fatal(err)
	}
	v.SetBounds(0, 0, 20, 5)
	v.setActiveTab(TabTree)
	r := v.treePaneRect
	v.HandleMouse(tcell.NewEventMouse(r.Right(), r.Y, tcell.Button1, tcell.ModNone))
	v.HandleMouse(tcell.NewEventMouse(2, r.Y, tcell.Button1, tcell.ModNone))
	v.HandleMouse(tcell.NewEventMouse(2, r.Y, tcell.ButtonNone, tcell.ModNone))
	s := tuikittest.NewScreen(20, 5)
	v.Draw(s)
	r = v.treePaneRect
	if r.W != 2 || s.RuneAt(r.X, r.Y) != '🟠' {
		t.Fatal("two-column pane's bars hid the selected operator badge")
	}
	var seen strings.Builder
	for range 10 {
		v.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModShift))
		v.Draw(s)
		seen.WriteString(rectText(s, core.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}))
	}
	if !strings.Contains(seen.String(), "Ne") {
		t.Fatal("two-column keyboard scrolling could not reach the operator name")
	}
}

func TestTreeUnchangedViewportDoesNotReformatEveryRow(t *testing.T) {
	v := newTreeTabView(t)
	root := v.currentStatement().Root
	root.Children = nil
	for id := 100; id < 1124; id++ {
		root.Children = append(root.Children, &showplan.Node{
			ID: id, PhysicalOp: "Index Seek",
			Object: showplan.Object{Schema: "dbo", Table: "Appointments", Index: "IX_Appointments_Patient"},
		})
	}
	v.rebuildTreeRows()
	v.SetLive(v.Plan(), nil)
	v.SetBounds(0, 0, 300, 30)
	allocations := testing.AllocsPerRun(5, func() { v.treeView() })
	t.Logf("unchanged %d-row viewport: %.0f allocations", len(v.treeSt.rows), allocations)
	if allocations >= float64(len(v.treeSt.rows)) {
		t.Fatalf("unchanged viewport reconstructs all %d rows: %.0f allocations", len(v.treeSt.rows), allocations)
	}
	// The measurement cannot become stale when an existing row changes in place.
	row := &v.treeSt.rows[len(v.treeSt.rows)-1]
	row.node.PhysicalOp = strings.Repeat("Long", 100)
	row.depth = 25
	vp := v.treeView()
	if vp.ContentW != core.DisplayWidth(v.treeRowText(*row)) {
		t.Fatal("in-place operator/depth changes left a stale measured width")
	}
}

func TestLiveTreeSyntheticBarDoesNotRemoveFittingCounters(t *testing.T) {
	for _, root := range []struct{ physical, logical string }{
		{physical: "Sort"},
		{physical: "Hash Match", logical: "Aggregate"},
		{physical: "Stream Aggregate", logical: "Aggregate"},
	} {
		t.Run(root.physical, func(t *testing.T) {
			v := newTreeTabView(t)
			st := v.currentStatement()
			st.SubTreeCost = 1
			child := &showplan.Node{
				ID: 100, PhysicalOp: "Clustered Index Scan", EstSubtreeCost: 0.9,
				Object: showplan.Object{Schema: "dbo", Table: "T", Index: "PK_T"},
			}
			st.Root = &showplan.Node{
				ID: 0, PhysicalOp: root.physical, LogicalOp: root.logical,
				EstSubtreeCost: 1, Children: []*showplan.Node{child},
			}
			v.SetPlan(v.Plan())
			counters := map[int]showplan.LiveCounters{
				child.ID: {NodeID: child.ID, Rows: 123, EstRows: 456, State: showplan.LiveRunning},
			}
			v.SetLive(v.Plan(), counters)
			v.setActiveTab(TabTree)
			v.treePaneRect = core.Rect{W: 54, H: 2}
			s := tuikittest.NewScreen(54, 2)
			for range 3 {
				v.SetLive(v.Plan(), counters)
				v.drawTreePane(s)
				if !strings.Contains(rectText(s, core.Rect{Y: 1, W: 54, H: 1}), "123 of 456") {
					t.Fatal("synthetic scrollbar removed counters from an otherwise fitting live row")
				}
			}
			v.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModShift))
			v.drawTreePane(s)
			if v.treeSt.vp.X == 0 || !strings.Contains(rectText(s, v.treePaneRect), "PK_T") {
				t.Fatal("barless panning no longer reveals the text hidden by live counters")
			}
			for range 3 {
				v.SetLive(v.Plan(), counters)
				v.drawTreePane(s)
				if v.treeSt.vp.X == 0 {
					t.Fatal("live polling reset deliberate barless panning")
				}
			}
			v.HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModShift))
			v.drawTreePane(s)
			if !strings.Contains(rectText(s, core.Rect{Y: 1, W: 54, H: 1}), "123 of 456") {
				t.Fatal("returning to the left edge did not restore live counters")
			}
			v.SetBounds(0, 0, 99, 5)
			s = tuikittest.NewScreen(99, 5)
			v.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
			v.drawTreePane(s)
			v.SetBounds(0, 0, 46, 5)
			v.drawTreePane(s)
			v.SetBounds(0, 0, 99, 5)
			for range 3 {
				v.SetLive(v.Plan(), counters)
				v.drawTreePane(s)
				if v.treeSt.vp.X != 0 || !strings.Contains(rectText(s, v.treePaneRect), "123 of 456") {
					t.Fatal("restoring a fitting pane retained automatic pan and hid live counters")
				}
			}
		})
	}
}

func TestLiveTreeSyntheticPanSurvivesCoupledBars(t *testing.T) {
	v := newTreeTabView(t)
	st := v.currentStatement()
	st.SubTreeCost = 1
	child := &showplan.Node{
		ID: 100, PhysicalOp: "Index Scan", EstSubtreeCost: 0.9,
		Object: showplan.Object{Schema: "dbo", Table: "Customers", Index: "IX_Email"},
		Props:  []showplan.KV{{Key: "Storage", Value: "ColumnStore"}},
	}
	st.Root = &showplan.Node{ID: 0, PhysicalOp: "Sort", EstSubtreeCost: 1, Children: []*showplan.Node{child}}
	v.SetPlan(v.Plan())
	counters := map[int]showplan.LiveCounters{
		child.ID: {NodeID: child.ID, Rows: 123, EstRows: 456, State: showplan.LiveRunning},
	}
	v.SetLive(v.Plan(), counters)
	v.setActiveTab(TabTree)
	v.treePaneRect = core.Rect{W: 54, H: 2}
	s := tuikittest.NewScreen(54, 2)
	v.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	v.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModShift))
	for range 3 {
		v.SetLive(v.Plan(), counters)
		v.drawTreePane(s)
		if v.treeSt.vp.X == 0 || !strings.Contains(rectText(s, v.treePaneRect), "IX_Email") {
			t.Fatal("coupled synthetic bars reset deliberate pan before revealing the row tail")
		}
	}
}

func TestLiveTreeCollapseEndsAutomaticPan(t *testing.T) {
	v := newTreeTabView(t)
	st := v.currentStatement()
	st.SubTreeCost = 1
	child := &showplan.Node{ID: 11, PhysicalOp: "Clustered Index Scan", EstSubtreeCost: 0.9}
	for id := 10; id >= 2; id-- {
		child = &showplan.Node{ID: id, PhysicalOp: "Sort", EstSubtreeCost: 0.9, Children: []*showplan.Node{child}}
	}
	parent := &showplan.Node{
		ID: 1, PhysicalOp: "Hash Match", LogicalOp: "Aggregate",
		EstSubtreeCost: 1, Children: []*showplan.Node{child},
	}
	st.Root = &showplan.Node{ID: 0, PhysicalOp: "Sort", EstSubtreeCost: 1, Children: []*showplan.Node{parent}}
	v.SetPlan(v.Plan())
	counters := map[int]showplan.LiveCounters{
		parent.ID: {NodeID: parent.ID, Rows: 123, EstRows: 456, State: showplan.LiveRunning},
	}
	v.SetLive(v.Plan(), counters)
	v.setActiveTab(TabTree)
	v.treePaneRect = core.Rect{W: 54, H: 13}
	s := tuikittest.NewScreen(54, 13)
	v.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModNone))
	if v.treeSt.vp.X == 0 {
		t.Fatal("fixture did not automatically pan to the deep selected title")
	}
	for range 10 {
		v.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModNone))
	}
	v.HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
	for range 3 {
		v.SetLive(v.Plan(), counters)
		v.drawTreePane(s)
		if v.treeSt.vp.X != 0 || !strings.Contains(rectText(s, v.treePaneRect), "123 of 456") {
			t.Fatal("collapse retained automatic pan after real overflow ended")
		}
	}
}

func TestTreeZeroWidthSelectionRemainsVisibleWhenReopened(t *testing.T) {
	v := newTreeTabView(t)
	st := v.currentStatement()
	st.MissingIndexes = nil
	root := &showplan.Node{ID: 0, PhysicalOp: "Sort"}
	for id := 1; id < 6; id++ {
		root.Children = append(root.Children, &showplan.Node{ID: id, PhysicalOp: "Scan"})
	}
	st.Root = root
	v.SetPlan(v.Plan())
	v.setActiveTab(TabTree)
	v.SetBounds(0, 0, 9, 6)
	y := v.treePaneRect.Y
	for _, event := range []struct {
		x      int
		button tcell.ButtonMask
	}{
		{v.treePaneRect.Right(), tcell.Button1}, {0, tcell.Button1}, {0, tcell.ButtonNone},
	} {
		v.HandleMouse(tcell.NewEventMouse(event.x, y, event.button, tcell.ModNone))
	}
	if v.treePaneRect.W != 0 {
		t.Fatal("fixture did not close the Tree pane")
	}
	v.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModNone))
	for _, event := range []struct {
		x      int
		button tcell.ButtonMask
	}{
		{0, tcell.Button1}, {7, tcell.Button1}, {7, tcell.ButtonNone},
	} {
		v.HandleMouse(tcell.NewEventMouse(event.x, y, event.button, tcell.ModNone))
	}
	vp := v.treeView()
	_, h := vp.Visible()
	idx := v.selectedRowIndex()
	if v.treePaneRect.W <= 0 || idx != 5 || idx < vp.Y || idx >= vp.Y+h {
		t.Fatal("reopening the zero-width Tree pane hid the keyboard selection")
	}
}
