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
	if want := len(v.treeSt.rows) - v.treePaneRect.H; v.treeSt.scroll != want {
		t.Fatalf("scroll = %d, want %d (last row on the pane's bottom line)", v.treeSt.scroll, want)
	}
	s := tuikittest.NewScreen(120, 8)
	v.Draw(s)
	y := v.treePaneRect.Bottom() - 1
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
