package planview

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func namedKey(k tcell.Key) *tcell.EventKey { return tcell.NewEventKey(k, "", tcell.ModNone) }

func newTreeTabView(t *testing.T) *PlanView {
	t.Helper()
	v := New()
	v.SetBounds(0, 0, 120, 40)
	v.SetPlan(loadTestPlan(t))
	v.setActiveTab(TabTree)
	return v
}

func TestTreeSelectedNodeColors(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	v := newTreeTabView(t)
	v.SetBounds(0, 0, 160, 40)
	v.currentStatement().Root.Warnings = []string{"Review warning"}
	s := tuikittest.NewScreen(160, 40)
	for _, live := range []bool{false, true} {
		mode := "static"
		if live {
			mode = "live"
			counters := liveCountersFor(v.Plan())
			root := v.currentStatement().Root
			counters[root.ID] = showplan.LiveCounters{
				NodeID: root.ID, Rows: 500, EstRows: 1000, State: showplan.LiveRunning,
			}
			v.SetLive(v.Plan(), counters)
		}
		for name, p := range map[string]theme.Palette{
			"Default": theme.Default, "Light": theme.Light, "MC": theme.MC, "MCRetro": theme.MCRetro,
		} {
			t.Run(name+"/"+mode, func(t *testing.T) {
				theme.SetPalette(p)
				wantText, wantBg := tcell.NewRGBColor(255, 255, 255), tcell.NewRGBColor(0, 122, 204)
				if name == "MCRetro" {
					wantText, wantBg = tcell.NewRGBColor(12, 12, 12), tcell.NewRGBColor(58, 150, 221)
				}
				for _, focused := range []bool{false, true} {
					v.SetActive(focused)
					v.Draw(s)
					x, y := v.treePaneRect.X, v.treePaneRect.Y
					if live {
						var found bool
						x, y, found = s.Find("500 of 1000")
						if !found || y != v.treePaneRect.Y {
							t.Fatal("selected root's live counters are not visible")
						}
					}
					st := s.StyleAt(x, y)
					if st.GetForeground() != wantText ||
						st.GetBackground() != wantBg {
						t.Fatalf("focused=%t: selected operator colors = %v, want %v on %v", focused, st, wantText, wantBg)
					}
				}
			})
		}
	}
}

// TestTreeScrollbarDragScrolls confirms dragging the tree pane's scrollbar
// scrolls it instead of being read as a click that selects whatever row
// sits under it.
func TestTreeScrollbarDragScrolls(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 120, 8) // short enough that all 12 rows can't fit
	v.SetPlan(loadTestPlan(t))
	v.setActiveTab(TabTree)

	r := v.treePaneRect
	if len(v.treeSt.rows) <= r.H {
		t.Fatalf("test needs more tree rows than treePaneRect.H (%d) to exercise scrolling, got %d rows", r.H, len(v.treeSt.rows))
	}
	selBefore := v.selectedID

	sbX := r.Right() - 1
	if !v.HandleMouse(tcell.NewEventMouse(sbX, r.Y+r.H-1, tcell.Button1, tcell.ModNone)) {
		t.Fatal("handling a click on the tree pane's scrollbar column should return true")
	}
	if z, held := v.drag.Owner(); !held || z != pzTreeBar {
		t.Fatalf("drag owner = %v (held %v) after pressing on the scrollbar, want pzTreeBar", z, held)
	}
	if v.treeSt.vp.Y == 0 {
		t.Error("treeSt.vp.Y should have jumped forward when clicking near the bottom of the track")
	}
	if v.selectedID != selBefore {
		t.Errorf("selectedID changed, clicking the scrollbar must not select a node")
	}

	// Held, the bar keeps the drag across the rows and off the pane: back to
	// the top over the row column, then below the view to the end.
	v.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y, tcell.Button1, tcell.ModNone))
	if v.treeSt.vp.Y != 0 {
		t.Errorf("dragging the thumb to the top over the rows left scroll = %d, want 0", v.treeSt.vp.Y)
	}
	v.HandleMouse(tcell.NewEventMouse(r.X+2, r.Bottom()+5, tcell.Button1, tcell.ModNone))
	_, visibleH := v.treeView().Visible()
	if want := len(v.treeSt.rows) - visibleH; v.treeSt.vp.Y != want {
		t.Errorf("dragging the thumb below the pane left scroll = %d, want %d", v.treeSt.vp.Y, want)
	}
	if v.selectedID != selBefore {
		t.Errorf("selectedID changed, dragging the thumb over the rows must not select a node")
	}

	v.HandleMouse(tcell.NewEventMouse(sbX, r.Y, tcell.ButtonNone, tcell.ModNone))
	if _, held := v.drag.Owner(); held {
		t.Error("the gesture should end on release")
	}
}

// A collapse that lets every row fit scrolls back to the top: clamping only
// to len(rows) left the first row hidden with no scrollbar drawn.
func TestTreeCollapseClampsScroll(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 120, 8)
	v.SetPlan(loadTestPlan(t))
	v.setActiveTab(TabTree)
	if len(v.treeSt.rows) <= v.treePaneRect.H {
		t.Fatalf("test needs more tree rows (%d) than treePaneRect.H (%d)", len(v.treeSt.rows), v.treePaneRect.H)
	}
	v.selectNode(v.currentStatement().Root.ID)
	v.treeSt.vp.Y = 1 // selectNode may scroll the root into view
	if !v.collapseSelected() {
		t.Fatal("collapsing the root should collapse something")
	}
	if len(v.treeSt.rows) > v.treePaneRect.H {
		t.Fatalf("after collapsing the root %d rows remain, want them all to fit in %d", len(v.treeSt.rows), v.treePaneRect.H)
	}
	if v.treeSt.vp.Y != 0 {
		t.Errorf("scroll = %d after a collapse that fits every row, want 0", v.treeSt.vp.Y)
	}
}

// A press on a row, held and dragged onto the scrollbar column, is still the
// row's: it must not grab the thumb and jump the scroll.
func TestTreeRowDragOntoScrollbarDoesNotScroll(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 120, 8)
	v.SetPlan(loadTestPlan(t))
	v.setActiveTab(TabTree)
	r := v.treePaneRect
	if len(v.treeSt.rows) <= r.H {
		t.Fatalf("test needs more tree rows (%d) than treePaneRect.H (%d)", len(v.treeSt.rows), r.H)
	}

	v.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+1, tcell.Button1, tcell.ModNone))
	sel := v.selectedID
	v.HandleMouse(tcell.NewEventMouse(r.Right()-1, r.Y+r.H-1, tcell.Button1, tcell.ModNone))
	if v.treeSt.vp.Y != 0 {
		t.Errorf("a row press dragged onto the scrollbar scrolled to %d, want 0", v.treeSt.vp.Y)
	}
	v.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+3, tcell.Button1, tcell.ModNone))
	if v.selectedID != sel {
		t.Errorf("a row press dragged over another row selected %d, want %d kept", v.selectedID, sel)
	}
}

// A drag that began in the operator summary grid selects no tree row when it
// enters the tree pane.
func TestSummaryDragIntoTreeSelectsNoRow(t *testing.T) {
	v := newSummaryTabView(t)
	b, r := v.bottomRect, v.treePaneRect
	sel := v.selectedID

	v.HandleMouse(tcell.NewEventMouse(b.X+2, b.Y+summaryDataRowY, tcell.Button1, tcell.ModNone))
	if z, held := v.drag.Owner(); !held || z != pzSummary {
		t.Fatalf("drag owner = %v (held %v) after pressing in the summary grid, want pzSummary", z, held)
	}
	v.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+3, tcell.Button1, tcell.ModNone))
	if v.selectedID != sel {
		t.Errorf("a summary drag entering the tree selected %d, want %d kept", v.selectedID, sel)
	}
	if !v.bottomFocused {
		t.Error("a summary drag entering the tree moved focus to the tree")
	}
	v.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+3, tcell.ButtonNone, tcell.ModNone))
}

func TestTree_DefaultSelectionIsRoot(t *testing.T) {
	v := newTreeTabView(t)
	root := v.currentStatement().Root
	if v.selectedID != root.ID {
		t.Errorf("selectedID = %d, want root ID %d", v.selectedID, root.ID)
	}
	if len(v.treeSt.rows) != 12 {
		t.Fatalf("len(treeSt.rows) = %d, want 12 (fully expanded)", len(v.treeSt.rows))
	}
}

func TestTreeRowText_PrefixesAlignUnderParentText(t *testing.T) {
	for _, c := range []struct {
		name         string
		depth        int
		last         bool
		continuation []bool
		branch       bool
		collapsed    bool
		prefix       string
	}{
		{"root leaf", 0, true, nil, false, false, ""},
		{"root collapsed", 0, true, nil, true, true, ""},
		{"root expanded", 0, true, nil, true, false, ""},
		{"child leaf", 1, false, nil, false, false, "├─ "},
		{"last child", 1, true, nil, false, false, "└─ "},
		{"child collapsed", 1, false, nil, true, true, "├─ "},
		{"child expanded", 1, true, nil, true, false, "└─ "},
		{"grandchild leaf", 2, true, []bool{true}, false, false, "│  └─ "},
		{"grandchild expanded", 2, false, []bool{false}, true, false, "   ├─ "},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := New()
			n := &showplan.Node{ID: 9000, PhysicalOp: "Op"}
			if c.branch {
				n.Children = []*showplan.Node{{ID: 9001}}
			}
			v.treeSt.collapsed[n.ID] = c.collapsed
			row := treeRow{node: n, depth: c.depth, lastSib: c.last, continuation: c.continuation}
			if got, want := v.treeRowText(row), c.prefix+"Op (0%)"; got != want {
				t.Fatalf("row = %q, want %q", got, want)
			}
		})
	}
}

func TestLiveTreeKeepsDeepOperatorVisible(t *testing.T) {
	v := newTreeTabView(t)
	v.liveOn = true
	v.treePaneRect = core.Rect{X: 3, Y: 2, W: 50, H: 3}
	v.treeSt.rows = []treeRow{
		{node: &showplan.Node{ID: 9002, PhysicalOp: "Shallow"}},
		{node: &showplan.Node{ID: 9000, PhysicalOp: "DeepScan"}, depth: 7},
		{node: &showplan.Node{ID: 9001, PhysicalOp: "Other"}},
	}
	s := tuikittest.NewScreen(60, 10)
	v.drawTreePane(s)
	if _, _, found := s.Find("DeepScan"); !found {
		t.Fatalf("live column hid operator name\n%s", s.Snapshot())
	}
	v.treeSt.rows[1].depth = 17
	v.drawTreePane(s)
	liveX := v.treePaneRect.Right() - liveTreeColW - 1
	if s.RuneAt(liveX, v.treePaneRect.Y) != '—' {
		t.Fatalf("unreachable operator name unnecessarily hid live metrics\n%s", s.Snapshot())
	}
	v.treeSt.rows[1].depth = 16
	v.drawTreePane(s)
	if s.RuneAt(v.treePaneRect.Right()-2, v.treePaneRect.Y+1) != 'D' {
		t.Fatalf("last usable column did not reveal operator text\n%s", s.Snapshot())
	}
	v.treeSt.rows[1].node.PhysicalOp = "\u754cScan"
	v.drawTreePane(s)
	if s.RuneAt(liveX, v.treePaneRect.Y) != '—' {
		t.Fatalf("clipped wide operator unnecessarily hid live metrics\n%s", s.Snapshot())
	}
	v.treePaneRect.W++
	v.drawTreePane(s)
	if s.RuneAt(v.treePaneRect.X+48, v.treePaneRect.Y+1) != '\u754c' {
		t.Fatalf("complete wide operator grapheme was not revealed\n%s", s.Snapshot())
	}
	v.treeSt.vp.Y = 1
	v.drawTreePane(s)
	if s.RuneAt(v.treePaneRect.X+48, v.treePaneRect.Y) != '\u754c' {
		t.Fatalf("scrolled viewport did not keep the same prefix geometry\n%s", s.Snapshot())
	}
	v.treeSt.vp.Y = len(v.treeSt.rows) + 1
	v.drawTreePane(s)
	if v.treeSt.vp.Y != v.treeView().MaxY() {
		t.Fatalf("out-of-range scroll was not clamped to the last page\n%s", s.Snapshot())
	}
}

// TestTreeRowText_CostBadgeTakesPriorityOverWarning checks the 🔴 (expensive
// operator, cost >= expensiveCostThreshold) badge wins over ⚠ (warning) when
// both apply, the same priority the border/text color switches already use.
func TestTreeRowText_CostBadgeTakesPriorityOverWarning(t *testing.T) {
	v := newTreeTabView(t)
	st := v.currentStatement()
	n := &showplan.Node{
		ID:             9001,
		PhysicalOp:     "Expensive Scan",
		EstSubtreeCost: st.SubTreeCost, // 100% of the statement, well over the threshold
		Warnings:       []string{"Missing Index"},
	}
	text := v.treeRowText(treeRow{node: n})
	if !strings.Contains(text, "🔴") {
		t.Errorf("treeRowText = %q, want a 🔴 badge for a node over expensiveCostThreshold", text)
	}
	if strings.Contains(text, "⚠") {
		t.Errorf("treeRowText = %q, should not also show ⚠ when 🔴 applies", text)
	}
}

// TestTreeRowText_WarningBadgeWhenNotExpensive checks ⚠ still shows for a
// warned node that isn't over the cost threshold.
func TestTreeRowText_WarningBadgeWhenNotExpensive(t *testing.T) {
	v := newTreeTabView(t)
	v.currentStatement().SubTreeCost = 100
	n := &showplan.Node{ID: 9002, PhysicalOp: "Cheap Scan", Warnings: []string{"Missing Index"}}
	v.treeSt.rows = []treeRow{{node: n}}
	v.selectedID = -1
	for _, cost := range []float64{0, 20, 40, 79.4} {
		n.EstSubtreeCost = cost
		text := v.treeRowText(treeRow{node: n})
		if !strings.Contains(text, "⚠") {
			t.Errorf("treeRowText = %q, want a ⚠ badge for a warned, inexpensive node", text)
		}
		if strings.ContainsAny(text, "🔴🟠🟡") {
			t.Errorf("treeRowText = %q, should not show cost badges instead of a warning", text)
		}
		s := tuikittest.NewScreen(120, 40)
		v.drawTreePane(s)
		if _, style, _ := s.Get(v.treePaneRect.X, v.treePaneRect.Y); style.GetForeground() != theme.Active().Warning {
			t.Errorf("cost %.2f: row color = %v, want Warning", cost, style.GetForeground())
		}
	}
}

func TestTreeRowText_CostThresholds(t *testing.T) {
	v := newTreeTabView(t)
	v.currentStatement().SubTreeCost = 100
	v.selectedID = -1
	s := tuikittest.NewScreen(120, 40)
	for _, tt := range []struct {
		cost float64
		want string
	}{{19.4, ""}, {19.6, "🟡"}, {39.4, "🟡"}, {39.6, "🟠"}, {79.4, "🟠"}, {79.6, "🔴"}, {80, "🔴"}} {
		n := &showplan.Node{ID: 9001, PhysicalOp: "Scan", EstSubtreeCost: tt.cost}
		text := v.treeRowText(treeRow{node: n})
		for _, badge := range []string{"🔴", "🟠", "🟡"} {
			if strings.Contains(text, badge) != (badge == tt.want) {
				t.Errorf("cost %.2f: treeRowText = %q, want badge %q", tt.cost, text, tt.want)
			}
		}
		if tt.want != "" && !strings.HasPrefix(text, tt.want+" Scan") {
			t.Errorf("treeRowText = %q, want badge before the operator", text)
		}
		v.treeSt.rows = []treeRow{{node: n}}
		v.drawTreePane(s)
		want := theme.Active().Text
		if tt.want == "🔴" {
			want = theme.Active().Error
		}
		if _, style, _ := s.Get(v.treePaneRect.X, v.treePaneRect.Y); style.GetForeground() != want {
			t.Errorf("cost %.2f: row color = %v, want %v", tt.cost, style.GetForeground(), want)
		}
	}
}

func TestTreeBadgePrecedesOperatorInNarrowPane(t *testing.T) {
	for _, tt := range []struct {
		name  string
		cost  float64
		warn  bool
		badge string
	}{
		{"yellow", 20, false, "🟡"},
		{"orange", 40, false, "🟠"},
		{"red", 80, false, "🔴"},
		{"warning", 40, true, "⚠"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, live := range []bool{false, true} {
				v := newTreeTabView(t)
				v.currentStatement().SubTreeCost = 100
				v.liveOn = live
				n := &showplan.Node{ID: 9001, PhysicalOp: "Clustered Index Scan", EstSubtreeCost: tt.cost}
				if tt.warn {
					n.Warnings = []string{"Missing Index"}
				}
				v.treeSt.rows = []treeRow{{node: n, depth: 1, lastSib: true}}
				want := "└─ " + tt.badge + " Clustered"
				if got := v.treeRowText(v.treeSt.rows[0]); !strings.HasPrefix(got, want) {
					t.Fatalf("row = %q, want prefix %q", got, want)
				}
				for _, width := range []int{18, 50} {
					v.treePaneRect = core.Rect{W: width, H: 2}
					s := tuikittest.NewScreen(width+10, 3)
					v.drawTreePane(s)
					if x, y, ok := s.Find(tt.badge); !ok || x != 3 || y != 0 {
						t.Fatalf("live=%t width=%d: badge not before the operator\n%s", live, width, s.Snapshot())
					}
					if x, _, ok := s.Find("Clustered"); !ok || x != 4+core.DisplayWidth(tt.badge) {
						t.Fatalf("live=%t width=%d: operator not visible after badge\n%s", live, width, s.Snapshot())
					}
					if s.RuneAt(width, 0) != ' ' {
						t.Fatalf("drawing escaped the tree pane\n%s", s.Snapshot())
					}
				}
			}
		})
	}
}

func TestLiveTreeBadgeWidthKeepsOperatorVisible(t *testing.T) {
	v := newTreeTabView(t)
	v.currentStatement().SubTreeCost = 100
	v.liveOn = true
	v.treePaneRect = core.Rect{W: liveTreeMinW, H: 1}
	nameWidth := v.treePaneRect.W - liveTreeColW - 1 - 3
	name := strings.Repeat("X", nameWidth-2) + "界"
	n := &showplan.Node{ID: 9001, PhysicalOp: name, EstSubtreeCost: 40}
	v.treeSt.rows = []treeRow{{node: n, depth: 1, lastSib: true}}
	s := tuikittest.NewScreen(liveTreeMinW, 2)
	v.drawTreePane(s)
	if _, _, ok := s.Find("🟠 " + name); !ok {
		t.Fatalf("live column hid the operator after adding its badge\n%s", s.Snapshot())
	}
}

// TestTreeRowText_ParallelIcon checks ⇄ shows for a parallel operator,
// independent of the cost/warning badge.
func TestTreeRowText_ParallelIcon(t *testing.T) {
	v := newTreeTabView(t)
	n := &showplan.Node{ID: 9003, PhysicalOp: "Gather Streams", Parallel: true}
	text := v.treeRowText(treeRow{node: n})
	if !strings.Contains(text, "⇄") {
		t.Errorf("treeRowText = %q, want a ⇄ parallelism icon", text)
	}
}

func TestTree_ArrowNavigationMovesSelection(t *testing.T) {
	v := newTreeTabView(t)
	start := v.selectedID
	if !v.HandleKey(namedKey(tcell.KeyDown)) {
		t.Fatal("HandleKey(Down) returned false")
	}
	if v.selectedID == start {
		t.Error("selectedID did not change after Down")
	}
	if !v.HandleKey(namedKey(tcell.KeyUp)) {
		t.Fatal("HandleKey(Up) returned false")
	}
	if v.selectedID != start {
		t.Errorf("selectedID = %d after Up, want back to %d", v.selectedID, start)
	}
}

func TestTree_CollapseHidesChildren(t *testing.T) {
	v := newTreeTabView(t)
	full := len(v.treeSt.rows)
	v.HandleKey(namedKey(tcell.KeyDown)) // select node 1 (Nested Loops, has children)
	v.HandleKey(namedKey(tcell.KeyLeft))
	if len(v.treeSt.rows) >= full {
		t.Errorf("row count = %d after collapsing a node with children, want fewer than %d", len(v.treeSt.rows), full)
	}
	v.HandleKey(namedKey(tcell.KeyRight))
	if len(v.treeSt.rows) != full {
		t.Errorf("row count = %d after re-expanding, want back to %d", len(v.treeSt.rows), full)
	}
}

func TestTree_BottomModeCycles(t *testing.T) {
	v := newTreeTabView(t)
	if v.bottomMode != bottomHidden {
		t.Fatalf("bottomMode = %v, want bottomHidden initially", v.bottomMode)
	}
	v.HandleKey(keyRune('o'))
	if v.bottomMode != bottomProperties {
		t.Errorf("bottomMode = %v, want bottomProperties after one 'o'", v.bottomMode)
	}
	v.HandleKey(keyRune('o'))
	if v.bottomMode != bottomSummary {
		t.Errorf("bottomMode = %v, want bottomSummary after two 'o'", v.bottomMode)
	}
	v.HandleKey(keyRune('o'))
	if v.bottomMode != bottomHidden {
		t.Errorf("bottomMode = %v, want bottomHidden after three 'o'", v.bottomMode)
	}
}

func TestSummary_SortAndJumpToTree(t *testing.T) {
	v := newTreeTabView(t)
	v.HandleKey(keyRune('o'))
	v.HandleKey(keyRune('o')) // bottomSummary

	v.HandleKey(keyRune('r')) // sort by rows
	if v.summarySt.sort != sortByRows {
		t.Fatalf("sort = %v, want sortByRows", v.summarySt.sort)
	}
	if len(v.summarySt.rows) != 12 {
		t.Fatalf("len(summarySt.rows) = %d, want 12", len(v.summarySt.rows))
	}
	for i := 1; i < len(v.summarySt.rows); i++ {
		if v.summarySt.rows[i-1].Rows() < v.summarySt.rows[i].Rows() {
			t.Fatalf("summary rows not sorted descending by rows at index %d", i)
		}
	}

	v.summarySt.grid.SetSelectedRow(0)
	focusSummary(t, v)
	v.HandleKey(namedKey(tcell.KeyEnter))
	if v.selectedID != v.summarySt.rows[0].ID {
		t.Errorf("selectedID = %d after Enter, want %d (top summary row)", v.selectedID, v.summarySt.rows[0].ID)
	}
	if v.bottomFocused {
		t.Error("bottomFocused should return to false after Enter jumps to the tree")
	}
}

func TestTree_HasSelectionAndSelectedText(t *testing.T) {
	v := newTreeTabView(t)
	if !v.HasSelection() {
		t.Fatal("HasSelection() = false on the Tree tab with a selected root")
	}
	text := v.SelectedText()
	if !strings.Contains(text, "Physical Operator") || !strings.Contains(text, "Top") {
		t.Errorf("SelectedText() = %q, want it to mention the selected operator's type", text)
	}
}

// TestSplitter_ClickAfterDragSelectsTree pins down that handleTreeTabMouse
// forwards the release (ButtonNone) event to treeSplit.HandleMouse: without
// it layout.Splitter's "dragging" flag stays stuck true after a divider
// drag, and the next plain click anywhere in the tab is misread as a drag
// continuation, moving the divider instead of selecting the clicked row.
func TestSplitter_ClickAfterDragSelectsTree(t *testing.T) {
	v := newTreeTabView(t)
	r0 := v.treeSplit.Ratio()

	pos, barY := v.treeSplit.SplitPos(), v.treePaneRect.Y
	v.HandleMouse(tcell.NewEventMouse(pos, barY, tcell.Button1, tcell.ModNone))       // press on the bar
	v.HandleMouse(tcell.NewEventMouse(pos+10, barY, tcell.Button1, tcell.ModNone))    // drag
	v.HandleMouse(tcell.NewEventMouse(pos+10, barY, tcell.ButtonNone, tcell.ModNone)) // release
	r1 := v.treeSplit.Ratio()
	if r1 == r0 {
		t.Fatal("ratio unchanged after a drag — test setup didn't actually drag the splitter")
	}

	// A plain click well inside the tree pane, away from the bar, at the row
	// that should select treeSt.rows[3].
	row := 3
	clickY := v.treePaneRect.Y + row
	v.HandleMouse(tcell.NewEventMouse(2, clickY, tcell.Button1, tcell.ModNone))

	if got := v.treeSplit.Ratio(); got != r1 {
		t.Errorf("ratio changed to %v after a plain tree click, want unchanged %v — splitter is still eating clicks", got, r1)
	}
	want := v.treeSt.rows[row].node.ID
	if v.selectedID != want {
		t.Errorf("selectedID = %d after clicking tree row %d, want %d — click was swallowed by the splitter", v.selectedID, row, want)
	}
}

// A press on a tree row belongs to that press alone. All-motion tracking
// resends Button1 on every motion while the button is down, and the row click
// toggles: a press held over the selected row expanded and collapsed it once
// per resent event, and a press on any other row selected it and then toggled
// it on the very next one — so a click that so much as twitched collapsed
// whatever it had just selected.
func TestTreeRowClickIsOnePerPhysicalPress(t *testing.T) {
	v := newTreeTabView(t)
	r := v.treePaneRect

	// Row 1 is a child of the root, which starts selected and expanded.
	target := v.treeSt.rows[1].node
	y := r.Y + 1
	collapsedBefore := v.treeSt.collapsed[target.ID]

	v.HandleMouse(tcell.NewEventMouse(r.X+2, y, tcell.Button1, tcell.ModNone))
	if v.selectedID != target.ID {
		t.Fatalf("selectedID = %d after clicking row 1, want %d", v.selectedID, target.ID)
	}
	for range 3 {
		v.HandleMouse(tcell.NewEventMouse(r.X+2, y, tcell.Button1, tcell.ModNone))
	}
	if v.treeSt.collapsed[target.ID] != collapsedBefore {
		t.Errorf("holding the press over row 1 toggled its expand state; collapsed = %v, want %v",
			v.treeSt.collapsed[target.ID], collapsedBefore)
	}

	// After the release the next press is a fresh one, and on the row that
	// is now selected it toggles — exactly once.
	v.HandleMouse(tcell.NewEventMouse(r.X+2, y, tcell.ButtonNone, tcell.ModNone))
	v.HandleMouse(tcell.NewEventMouse(r.X+2, y, tcell.Button1, tcell.ModNone))
	if v.treeSt.collapsed[target.ID] == collapsedBefore {
		t.Errorf("a fresh press on the selected row did not toggle it; collapsed = %v",
			v.treeSt.collapsed[target.ID])
	}
	for range 3 {
		v.HandleMouse(tcell.NewEventMouse(r.X+2, y, tcell.Button1, tcell.ModNone))
	}
	if v.treeSt.collapsed[target.ID] == collapsedBefore {
		t.Errorf("holding that press toggled row 1 back; collapsed = %v, want it left toggled",
			v.treeSt.collapsed[target.ID])
	}
}

// TestTree_LeftJumpsToParent pins Explorer-style Left in the operator tree: a
// leaf moves to its parent, an expanded operator collapses in place, and a
// collapsed one moves to its parent in turn.
func TestTree_LeftJumpsToParent(t *testing.T) {
	v := newTreeTabView(t)
	leaf := -1
	for i, r := range v.treeSt.rows {
		if r.depth >= 2 && len(r.node.Children) == 0 {
			leaf = i
			break
		}
	}
	if leaf < 0 {
		t.Fatal("test plan needs a leaf operator at depth >= 2")
	}
	parentOf := func(i int) int {
		for j := i - 1; j >= 0; j-- {
			if v.treeSt.rows[j].depth < v.treeSt.rows[i].depth {
				return v.treeSt.rows[j].node.ID
			}
		}
		return -1
	}
	parent := parentOf(leaf)
	v.selectNode(v.treeSt.rows[leaf].node.ID)

	v.HandleKey(namedKey(tcell.KeyLeft))
	if v.selectedID != parent {
		t.Fatalf("Left on a leaf: selectedID = %d, want parent %d", v.selectedID, parent)
	}
	rows := len(v.treeSt.rows)
	v.HandleKey(namedKey(tcell.KeyLeft))
	if v.selectedID != parent || !v.treeSt.collapsed[parent] || len(v.treeSt.rows) >= rows {
		t.Fatalf("Left on expanded parent: selectedID = %d, collapsed = %v; want it collapsed in place",
			v.selectedID, v.treeSt.collapsed[parent])
	}
	grand := parentOf(v.selectedRowIndex())
	v.HandleKey(namedKey(tcell.KeyLeft))
	if v.selectedID != grand {
		t.Errorf("Left on collapsed parent: selectedID = %d, want grandparent %d", v.selectedID, grand)
	}
}

// treeShowsSelection reports whether the Tree pane's flattened rows hold the
// selected operator inside the visible window.
func treeShowsSelection(v *PlanView) bool {
	idx := v.selectedRowIndex()
	_, h := v.treeView().Visible()
	return idx >= 0 && idx >= v.treeSt.vp.Y && idx < v.treeSt.vp.Y+h
}

// A Summary Enter on an operator under a collapsed Tree root expands its
// ancestors, so the Tree shows the selected row Details and Properties
// describe.
func TestSummaryEnterRevealsCollapsedAncestors(t *testing.T) {
	v := newTreeTabView(t)
	root := v.currentStatement().Root
	v.selectNode(root.ID)
	if !v.collapseSelected() {
		t.Fatal("collapsing the root should collapse something")
	}
	v.HandleKey(keyRune('o'))
	v.HandleKey(keyRune('o')) // bottomSummary
	row := -1
	for i, n := range v.summarySt.rows {
		if n.ID != root.ID {
			row = i
			break
		}
	}
	if row < 0 {
		t.Fatal("summary has no non-root operator")
	}
	v.summarySt.grid.SetSelectedRow(row)
	focusSummary(t, v)
	v.HandleKey(namedKey(tcell.KeyEnter))
	if v.selectedID != v.summarySt.rows[row].ID {
		t.Fatalf("selectedID = %d, want %d", v.selectedID, v.summarySt.rows[row].ID)
	}
	if !treeShowsSelection(v) {
		t.Errorf("Tree shows no selected row for %d after Summary Enter (row index %d)", v.selectedID, v.selectedRowIndex())
	}
}

func focusSummary(t *testing.T, v *PlanView) {
	t.Helper()
	for i := 0; i <= len(v.details.Rows()) && !v.bottomFocused; i++ {
		if !v.HandleKey(namedKey(tcell.KeyTab)) {
			t.Fatal("Tab left PlanView before reaching Summary")
		}
	}
	if !v.bottomFocused {
		t.Fatal("Tab did not reach the visible Summary")
	}
}

// The Plan tab's → onto a child of a node collapsed in the Tree expands it,
// so switching back to the Tree shows the selection.
func TestGraphSelectionRevealsCollapsedAncestors(t *testing.T) {
	v := newTreeTabView(t)
	root := v.currentStatement().Root
	v.selectNode(root.ID)
	if !v.collapseSelected() {
		t.Fatal("collapsing the root should collapse something")
	}
	v.setActiveTab(TabPlan)
	v.HandleKey(namedKey(tcell.KeyRight))
	if v.selectedID != root.Children[0].ID {
		t.Fatalf("selectedID = %d after →, want first child %d", v.selectedID, root.Children[0].ID)
	}
	v.setActiveTab(TabTree)
	if !treeShowsSelection(v) {
		t.Errorf("Tree shows no selected row for %d after a graph selection (row index %d)", v.selectedID, v.selectedRowIndex())
	}
}

// Growing the pane until every row fits scrolls back to the top: End in a
// short pane left an offset that hid the root above a pane with room for it.
func TestTreeGrowingPaneClampsScroll(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 120, 8)
	v.SetPlan(loadTestPlan(t))
	v.setActiveTab(TabTree)
	if len(v.treeSt.rows) <= v.treePaneRect.H {
		t.Fatalf("test needs more tree rows (%d) than treePaneRect.H (%d)", len(v.treeSt.rows), v.treePaneRect.H)
	}
	v.HandleKey(namedKey(tcell.KeyEnd))
	sel := v.selectedID
	if v.treeSt.vp.Y == 0 {
		t.Fatal("End in a short pane should scroll")
	}
	v.SetBounds(0, 0, 120, 60)
	if len(v.treeSt.rows) > v.treePaneRect.H {
		t.Fatalf("pane %d rows high still can't fit %d rows", v.treePaneRect.H, len(v.treeSt.rows))
	}
	if v.treeSt.vp.Y != 0 {
		t.Errorf("scroll = %d after growing the pane to fit every row, want 0", v.treeSt.vp.Y)
	}
	if v.selectedID != sel {
		t.Errorf("selectedID = %d after the resize, want %d unchanged", v.selectedID, sel)
	}
}

// One deep operator scrolled into a three-row live pane gives up its own
// figures to show its name, and only its own: the other visible rows keep
// theirs, which a pane-wide decision used to hide.
func TestLiveTreeDeepRowKeepsOtherRowsFigures(t *testing.T) {
	v := newTreeTabView(t)
	v.liveOn = true
	v.treePaneRect = core.Rect{X: 3, Y: 2, W: 50, H: 4}
	v.treeSt.rows = []treeRow{
		{node: &showplan.Node{ID: 9100, PhysicalOp: "Top"}},
		{node: &showplan.Node{ID: 9101, PhysicalOp: "Nested Loops"}, depth: 1},
		{node: &showplan.Node{ID: 9102, PhysicalOp: "Nested Loops"}, depth: 2},
		{node: &showplan.Node{ID: 9103, PhysicalOp: "Compute Scalar"}, depth: 3},
	}
	liveX := v.treePaneRect.Right() - 1 - liveTreeColW // left of the scrollbar
	s := tuikittest.NewScreen(60, 10)
	v.treeSt.vp.Y = 0
	v.drawTreePane(s)
	for row := range 3 {
		if s.RuneAt(liveX, v.treePaneRect.Y+row) != '—' {
			t.Fatalf("scroll 0: row %d lost its live column\n%s", row, s.Snapshot())
		}
	}
	v.treeSt.vp.Y = 1
	v.drawTreePane(s)
	for row := range 2 {
		if s.RuneAt(liveX, v.treePaneRect.Y+row) != '—' {
			t.Errorf("scroll 1: row %d lost its live column to the deep row below\n%s", row, s.Snapshot())
		}
	}
	if !strings.Contains(screenLine(s, v.treePaneRect.Y+2), "Compute Scalar") {
		t.Errorf("deep row's name not shown whole\n%s", s.Snapshot())
	}
}
