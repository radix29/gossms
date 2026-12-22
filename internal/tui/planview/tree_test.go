package planview

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func namedKey(k tcell.Key) *tcell.EventKey { return tcell.NewEventKey(k, "", tcell.ModNone) }

func newTreeTabView(t *testing.T) *PlanView {
	t.Helper()
	v := New()
	v.SetBounds(0, 0, 120, 40)
	v.operators.split.SetRatio(0.55) // pre-narrowing Properties width: these tests read full-width detail rows
	v.SetPlan(loadTestPlan(t))
	v.setActiveTab(TabTree)
	v.SetActive(true)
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
			"Default": theme.Default, "Light": theme.Light, "MC": theme.MC, "MCRetro": theme.MCRetro, "Classic": theme.Classic, "Norton": theme.Norton,
		} {
			t.Run(name+"/"+mode, func(t *testing.T) {
				theme.SetPalette(p)
				wantText, wantBg := tcell.NewRGBColor(255, 255, 255), tcell.NewRGBColor(0, 122, 204)
				if name == "MCRetro" {
					wantText, wantBg = tcell.NewRGBColor(12, 12, 12), tcell.NewRGBColor(58, 150, 221)
				}
				if name == "Classic" {
					wantText, wantBg = tcell.NewRGBColor(255, 255, 255), tcell.NewRGBColor(51, 153, 255)
				}
				if name == "Norton" {
					wantText, wantBg = theme.Norton.SelectedRowText, theme.Norton.GridSelected
				}
				for _, focused := range []bool{false, true} {
					v.SetActive(focused)
					v.Draw(s)
					x, y := v.operators.surfaceRect.X, v.operators.surfaceRect.Y
					if live {
						var found bool
						x, y, found = s.Find("500 of 1000")
						if !found || y != v.operators.surfaceRect.Y {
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

	r := v.operators.surfaceRect
	if len(v.treeSt.rows) <= r.H {
		t.Fatalf("test needs more tree rows than treePaneRect.H (%d) to exercise scrolling, got %d rows", r.H, len(v.treeSt.rows))
	}
	selBefore := v.selectedID

	sbX := r.Right() - 1
	if !v.HandleMouse(tcell.NewEventMouse(sbX, r.Y+r.H-1, tcell.Button1, tcell.ModNone)) {
		t.Fatal("handling a click on the tree pane's scrollbar column should return true")
	}
	if z, held := v.operators.drag.Owner(); !held || z != pzTreeBar {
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
	if _, held := v.operators.drag.Owner(); held {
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
	if len(v.treeSt.rows) <= v.operators.surfaceRect.H {
		t.Fatalf("test needs more tree rows (%d) than treePaneRect.H (%d)", len(v.treeSt.rows), v.operators.surfaceRect.H)
	}
	v.selectNode(v.currentStatement().Root.ID)
	v.treeSt.vp.Y = 1 // selectNode may scroll the root into view
	if !v.collapseSelected() {
		t.Fatal("collapsing the root should collapse something")
	}
	if len(v.treeSt.rows) > v.operators.surfaceRect.H {
		t.Fatalf("after collapsing the root %d rows remain, want them all to fit in %d", len(v.treeSt.rows), v.operators.surfaceRect.H)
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
	r := v.operators.surfaceRect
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
	b, r := v.summarySt.grid.Bounds(), v.tabs.Rects().Tools
	sel := v.selectedID

	v.HandleMouse(tcell.NewEventMouse(b.X+2, b.Y+summaryDataRowY, tcell.Button1, tcell.ModNone))
	if !v.tabs.MouseCaptured() {
		t.Fatal("native TabGroup did not capture the Summary grid press")
	}
	v.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+3, tcell.Button1, tcell.ModNone))
	if v.selectedID != sel {
		t.Errorf("a summary drag entering the tree selected %d, want %d kept", v.selectedID, sel)
	}
	if focusOf(v) != "surface" || v.activeTab() != TabSummary {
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

func TestTreePrefixesFollowVisibleRows(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 160, 35)
	v.SetPlan(&showplan.Plan{Statements: []*showplan.Statement{{Root: &showplan.Node{
		ID: 0, PhysicalOp: "Nested Loops",
		Children: []*showplan.Node{
			{ID: 1, PhysicalOp: "Sort", Children: []*showplan.Node{
				{ID: 2, PhysicalOp: "Index Seek"},
			}},
			{ID: 3, PhysicalOp: "Table Scan"},
		},
	}}}})
	v.setActiveTab(TabTree)
	check := func(want ...string) {
		t.Helper()
		if len(v.treeSt.rows) != len(want) {
			t.Fatalf("visible rows = %d, want %d", len(v.treeSt.rows), len(want))
		}
		s := tuikittest.NewScreen(160, 35)
		v.Draw(s)
		frame := strings.Split(s.Snapshot(), "\n")
		for i, prefix := range want {
			if got := v.treeRowText(v.treeSt.rows[i]); !strings.HasPrefix(got, prefix) {
				t.Fatalf("row %d = %q, want prefix %q", i, got, prefix)
			}
			if !strings.Contains(frame[v.operators.surfaceRect.Y+i], prefix) {
				t.Fatalf("row %d not drawn with prefix %q\n%s", i, prefix, s.Snapshot())
			}
		}
	}
	check("[-] Nested Loops", " ├─ [-] Sort", " │   └─     Index Seek", " └─     Table Scan")
	v.selectNode(1)
	if !v.collapseSelected() {
		t.Fatal("Sort did not collapse")
	}
	check("[-] Nested Loops", " ├─ [+] Sort", " └─     Table Scan")
	v.expandSelected()
	check("[-] Nested Loops", " ├─ [-] Sort", " │   └─     Index Seek", " └─     Table Scan")
	v.selectNode(0)
	if !v.collapseSelected() {
		t.Fatal("root did not collapse")
	}
	check("[+] Nested Loops")
	v.expandSelected()
	check("[-] Nested Loops", " ├─ [-] Sort", " │   └─     Index Seek", " └─     Table Scan")
	v.SetPlan(&showplan.Plan{Statements: []*showplan.Statement{{
		Root: &showplan.Node{ID: 9, PhysicalOp: "Table Scan"},
	}}})
	v.setActiveTab(TabTree)
	check("    Table Scan")
	v.SetPlan(nil)
	check()
}

func TestLiveTreeInlineMetricsPanWithOperator(t *testing.T) {
	v := newTreeTabView(t)
	v.liveOn = true
	v.live = map[int]showplan.LiveCounters{
		9000: {NodeID: 9000, Rows: 123, EstRows: 1000, State: showplan.LiveRunning, Timed: true, ElapsedMS: 77},
	}
	v.operators.surfaceRect = core.Rect{X: 3, Y: 2, W: 35, H: 3}
	v.treeSt.rows = []treeRow{
		{node: &showplan.Node{ID: 9002, PhysicalOp: "Shallow"}},
		{node: &showplan.Node{ID: 9000, PhysicalOp: "DeepScan"}, depth: 3, prefix: "         ├─ "},
		{node: &showplan.Node{ID: 9001, PhysicalOp: "Other"}},
	}
	s := tuikittest.NewScreen(60, 10)
	v.drawTreePane(s)
	if _, _, found := s.Find("DeepScan"); !found {
		t.Fatalf("operator name missing\n%s", s.Snapshot())
	}
	row := v.treeRowText(v.treeSt.rows[1])
	for _, want := range []string{"DeepScan", "running", "123 of 1000", "0.077s"} {
		if !strings.Contains(row, want) {
			t.Errorf("inline row %q omits %q", row, want)
		}
	}
	vp := v.treeView()
	vp.X = vp.MaxX()
	v.drawTreePane(s)
	if !strings.Contains(rectText(s, v.operators.surfaceRect), "0.077s") {
		t.Fatalf("native horizontal pan cannot reveal inline time\n%s", s.Snapshot())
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
		if _, style, _ := s.Get(v.operators.surfaceRect.X, v.operators.surfaceRect.Y); style.GetForeground() != theme.Active().Warning {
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
		if tt.want != "" && !strings.HasPrefix(text, "    "+tt.want+" Scan") {
			t.Errorf("treeRowText = %q, want badge before the operator", text)
		}
		v.treeSt.rows = []treeRow{{node: n}}
		v.drawTreePane(s)
		want := theme.Active().Text
		if tt.want == "🔴" {
			want = theme.Active().Error
		}
		if _, style, _ := s.Get(v.operators.surfaceRect.X, v.operators.surfaceRect.Y); style.GetForeground() != want {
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
				v.treeSt.rows = []treeRow{{node: n, depth: 1, prefix: " └─ "}}
				want := " └─     " + tt.badge + " Clustered"
				if got := v.treeRowText(v.treeSt.rows[0]); !strings.HasPrefix(got, want) {
					t.Fatalf("row = %q, want prefix %q", got, want)
				}
				for _, width := range []int{24, 50} {
					v.operators.surfaceRect = core.Rect{W: width, H: 2}
					s := tuikittest.NewScreen(width+10, 3)
					v.drawTreePane(s)
					if x, y, ok := s.Find(tt.badge); !ok || x != 8 || y != 0 {
						t.Fatalf("live=%t width=%d: badge not before the operator\n%s", live, width, s.Snapshot())
					}
					if x, _, ok := s.Find("Clustered"); !ok || x != 9+core.DisplayWidth(tt.badge) {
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
	v.operators.surfaceRect = core.Rect{W: 50, H: 1}
	nameWidth := v.operators.surfaceRect.W - 8 - core.DisplayWidth("🟠 ")
	name := strings.Repeat("X", nameWidth-2) + "界"
	n := &showplan.Node{ID: 9001, PhysicalOp: name, EstSubtreeCost: 40}
	v.treeSt.rows = []treeRow{{node: n, depth: 1, prefix: " └─ "}}
	s := tuikittest.NewScreen(50, 2)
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

func TestTreePropertiesCommandTogglesOnlyProperties(t *testing.T) {
	v := newTreeTabView(t)
	for _, shown := range []bool{false, true, false} {
		tools := v.commandTools()
		for i, item := range tools.Cells {
			if item.Label == propertiesCommand || item.Label == propertiesOpenCommand {
				tools.RunCell(i)
			}
		}
		if v.propertiesShown != shown || v.activeTab() != TabTree {
			t.Fatalf("Properties command: shown=%v tab=%v, want shown=%v Tree", v.propertiesShown, v.activeTab(), shown)
		}
	}
}

// A statement without a plan tree (WHILE 1=1 in a batch) has nothing for
// Properties or Find to show: both tools are disabled there, not toggles that
// only change their own color.
func TestNoTreeStatementDisablesPropertiesAndFind(t *testing.T) {
	plan, err := showplan.Parse([]byte(`<ShowPlanXML Version="1.599" Build="17.0.1125.2">
<BatchSequence><Batch><Statements>
<StmtCond StatementText="WHILE 1=1" StatementType="COND"/>
<StmtSimple StatementText="SELECT 1" StatementSubTreeCost="1">
<QueryPlan><RelOp NodeId="0" PhysicalOp="Table Scan" LogicalOp="Table Scan"/></QueryPlan>
</StmtSimple>
</Statements></Batch></BatchSequence></ShowPlanXML>`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	v := New()
	v.SetPlan(plan)
	v.SetBounds(0, 0, 100, 24)
	if st := v.currentStatement(); st == nil || st.Root != nil {
		t.Fatalf("first statement must have no plan tree: %+v", st)
	}
	tools := func() map[string]controls.ToolCell {
		cells := map[string]controls.ToolCell{}
		for _, c := range v.commandTools().Cells {
			cells[c.Label] = c
		}
		return cells
	}
	cells := tools()
	if p := cells[propertiesCommand]; !p.Disabled || p.Selected {
		t.Errorf("no-tree Properties: disabled=%v selected=%v, want disabled and unselected", p.Disabled, p.Selected)
	}
	if !cells[findCommand].Disabled {
		t.Error("no-tree Find is enabled")
	}
	v.stepStatement(1)
	cells = tools()
	if p := cells[propertiesOpenCommand]; p.Disabled || !p.Selected || cells[findCommand].Disabled {
		t.Errorf("plan statement: Properties %+v Find disabled=%v", p, cells[findCommand].Disabled)
	}
}

func TestSummary_SortAndJumpToTree(t *testing.T) {
	v := newSummaryTabView(t)
	grid := v.summarySt.grid
	grid.SortByColumn(grid.ColumnIndex("Estimated rows / execution"))
	if len(v.summarySt.source.nodes) != 12 {
		t.Fatalf("summary source has %d rows, want 12", len(v.summarySt.source.nodes))
	}
	for i := 1; i < len(v.summarySt.source.nodes); i++ {
		prev := v.summarySt.source.nodes[grid.SourceRow(i-1)]
		next := v.summarySt.source.nodes[grid.SourceRow(i)]
		if prev.EstRows > next.EstRows {
			t.Fatalf("native summary estimate order not ascending at %d", i)
		}
	}
	grid.SetSelectedRow(0)
	want := v.selectedSummaryNode().ID
	v.showSummaryNode(TabTree)
	if v.selectedID != want || v.activeTab() != TabTree {
		t.Errorf("Show in Tree selected %d on %v, want %d Tree", v.selectedID, v.activeTab(), want)
	}
	if focusOf(v) != "surface" {
		t.Error("Show in Tree must focus operator surface")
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
	r0 := v.operators.split.Ratio()

	pos, barY := v.operators.split.SplitPos(), v.operators.surfaceRect.Y
	v.HandleMouse(tcell.NewEventMouse(pos, barY, tcell.Button1, tcell.ModNone))       // press on the bar
	v.HandleMouse(tcell.NewEventMouse(pos+10, barY, tcell.Button1, tcell.ModNone))    // drag
	v.HandleMouse(tcell.NewEventMouse(pos+10, barY, tcell.ButtonNone, tcell.ModNone)) // release
	r1 := v.operators.split.Ratio()
	if r1 == r0 {
		t.Fatal("ratio unchanged after a drag — test setup didn't actually drag the splitter")
	}

	// A plain click well inside the tree pane, away from the bar, at the row
	// that should select treeSt.rows[3].
	row := 3
	clickY := v.operators.surfaceRect.Y + row
	v.HandleMouse(tcell.NewEventMouse(2, clickY, tcell.Button1, tcell.ModNone))

	if got := v.operators.split.Ratio(); got != r1 {
		t.Errorf("ratio changed to %v after a plain tree click, want unchanged %v — splitter is still eating clicks", got, r1)
	}
	want := v.treeSt.rows[row].node.ID
	if v.selectedID != want {
		t.Errorf("selectedID = %d after clicking tree row %d, want %d — click was swallowed by the splitter", v.selectedID, row, want)
	}
}

// Row presses select only; an explicit expander toggles once per physical press.
func TestTreeRowClickIsOnePerPhysicalPress(t *testing.T) {
	v := newTreeTabView(t)
	r := v.operators.surfaceRect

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

	// Repeated row clicks remain selection-only.
	v.HandleMouse(tcell.NewEventMouse(r.X+2, y, tcell.ButtonNone, tcell.ModNone))
	v.HandleMouse(tcell.NewEventMouse(r.X+2, y, tcell.Button1, tcell.ModNone))
	if v.treeSt.collapsed[target.ID] != collapsedBefore {
		t.Errorf("a fresh press on the selected row toggled it; collapsed = %v",
			v.treeSt.collapsed[target.ID])
	}
	for range 3 {
		v.HandleMouse(tcell.NewEventMouse(r.X+2, y, tcell.Button1, tcell.ModNone))
	}
	if v.treeSt.collapsed[target.ID] != collapsedBefore {
		t.Errorf("holding another row press toggled it; collapsed = %v",
			v.treeSt.collapsed[target.ID])
	}
	v.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
	x := r.X + 4 - v.treeSt.vp.X
	v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	if v.treeSt.collapsed[target.ID] == collapsedBefore {
		t.Fatal("explicit drawn expander did not toggle")
	}
	for range 3 {
		v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	}
	if v.treeSt.collapsed[target.ID] == collapsedBefore {
		t.Fatal("held expander press toggled more than once")
	}
	v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	if v.treeSt.collapsed[target.ID] != collapsedBefore {
		t.Fatal("fresh expander press did not restore expansion")
	}
	v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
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
	v.setActiveTab(TabSummary)
	row := -1
	for i := range v.summarySt.source.nodes {
		n := v.summarySt.source.nodes[v.summarySt.grid.SourceRow(i)]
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
	want := v.selectedSummaryNode().ID
	v.showSummaryNode(TabTree)
	if v.selectedID != want {
		t.Fatalf("selectedID = %d, want %d", v.selectedID, want)
	}
	if !treeShowsSelection(v) {
		t.Errorf("Tree shows no selected row for %d after Summary Enter (row index %d)", v.selectedID, v.selectedRowIndex())
	}
}

func focusSummary(t *testing.T, v *PlanView) {
	t.Helper()
	v.setActiveTab(TabSummary)
	focusSide(v, sideSurface)
	if !v.summaryVisible() {
		t.Fatal("Summary page is not visible")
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
	if len(v.treeSt.rows) <= v.operators.surfaceRect.H {
		t.Fatalf("test needs more tree rows (%d) than treePaneRect.H (%d)", len(v.treeSt.rows), v.operators.surfaceRect.H)
	}
	v.HandleKey(namedKey(tcell.KeyEnd))
	sel := v.selectedID
	if v.treeSt.vp.Y == 0 {
		t.Fatal("End in a short pane should scroll")
	}
	v.SetBounds(0, 0, 120, 60)
	if len(v.treeSt.rows) > v.operators.surfaceRect.H {
		t.Fatalf("pane %d rows high still can't fit %d rows", v.operators.surfaceRect.H, len(v.treeSt.rows))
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
	v.operators.surfaceRect = core.Rect{X: 3, Y: 2, W: 50, H: 4}
	v.treeSt.rows = []treeRow{
		{node: &showplan.Node{ID: 9100, PhysicalOp: "Top"}},
		{node: &showplan.Node{ID: 9101, PhysicalOp: "Nested Loops"}, depth: 1},
		{node: &showplan.Node{ID: 9102, PhysicalOp: "Nested Loops"}, depth: 2},
		{node: &showplan.Node{ID: 9103, PhysicalOp: "Compute Scalar"}, depth: 3},
	}
	s := tuikittest.NewScreen(60, 10)
	v.treeSt.vp.Y = 0
	v.drawTreePane(s)
	for row := range 3 {
		if !strings.Contains(v.treeRowText(v.treeSt.rows[row]), "live unavailable") {
			t.Fatalf("row %d lost its inline live state", row)
		}
	}
	v.treeSt.vp.Y = 1
	v.drawTreePane(s)
	for row := range 2 {
		if !strings.Contains(v.treeRowText(v.treeSt.rows[row]), "live unavailable") {
			t.Errorf("row %d lost its inline live state after scroll", row)
		}
	}
	if !strings.Contains(rectText(s, v.operators.surfaceRect), "Compute Scalar") {
		t.Errorf("deep row's name not shown whole\n%s", s.Snapshot())
	}
}
