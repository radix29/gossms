package planview

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/controls"
)

func summaryPageFixture(root *showplan.Node) *PlanView {
	v := New()
	v.SetBounds(0, 0, 150, 35)
	v.SetPlan(&showplan.Plan{Statements: []*showplan.Statement{{Root: root, SubTreeCost: 10}}})
	v.SetActive(true)
	v.setActiveTab(TabSummary)
	return v
}

func summaryPageColumn(t *testing.T, grid *controls.DataGrid, header string) int {
	t.Helper()
	column := slices.Index(grid.Data().Columns, header)
	if column < 0 {
		t.Fatalf("missing Summary column %q in %v", header, grid.Data().Columns)
	}
	return column
}

func summaryPageIDs(v *PlanView) []int {
	source, grid := v.summarySt.source, v.summarySt.grid
	ids := make([]int, source.Len())
	for i := range ids {
		ids[i] = source.nodes[grid.SourceRow(i)].ID
	}
	return ids
}

func TestSummaryPageNavigationRevealsDestination(t *testing.T) {
	for _, route := range []string{"menu-tree", "menu-plan", "enter-plan"} {
		for _, same := range []bool{false, true} {
			t.Run(route+"/"+map[bool]string{false: "new", true: "selected"}[same], func(t *testing.T) {
				root := &showplan.Node{ID: 0, PhysicalOp: "Root", EstSubtreeCost: 1}
				for id := 1; id <= 80; id++ {
					root.Children = append(root.Children, &showplan.Node{ID: id, PhysicalOp: "Scan"})
				}
				v := summaryPageFixture(root)
				v.SetBounds(0, 0, 100, 18)
				target := 70
				if same {
					target = root.ID
					v.setActiveTab(TabPlan)
					v.graphView().ScrollTo(0, 300)
					v.setActiveTab(TabSummary)
				}
				grid := v.summarySt.grid
				found := false
				for row := range v.summarySt.source.Len() {
					if v.summarySt.source.nodes[grid.SourceRow(row)].ID == target {
						grid.SetCursorCell(row, 0)
						found = true
						break
					}
				}
				if !found {
					t.Fatal("target operator is absent from Summary")
				}
				tab := TabPlan
				switch route {
				case "menu-tree":
					tab = TabTree
					grid.OnMenuItems()[1].Action()
				case "menu-plan":
					grid.OnMenuItems()[0].Action()
				case "enter-plan":
					v.HandleKey(namedKey(tcell.KeyEnter))
				}
				if v.activeTab() != tab || v.selectedID != target {
					t.Fatal("Summary navigation selected the wrong destination or operator")
				}
				if tab == TabTree {
					vp := v.treeView()
					_, height := vp.Visible()
					row := v.selectedRowIndex()
					if row < vp.Y || row >= vp.Y+height {
						t.Fatalf("selected row %d is outside [%d,%d)", row, vp.Y, vp.Y+height)
					}
				} else {
					vp := v.graphView()
					width, height := vp.Visible()
					r := v.graphSt.layout.rects[target]
					if r.Right() <= vp.X || r.X >= vp.X+width || r.Bottom() <= vp.Y || r.Y >= vp.Y+height {
						t.Fatalf("selected tile %v is outside viewport %v", r, vp)
					}
				}
			})
		}
	}
}

func TestSummaryPageNativeSortPreservesInt64AndMissingLast(t *testing.T) {
	const low int64 = 1 << 53
	root := &showplan.Node{ID: 0, PhysicalOp: "Root", Children: []*showplan.Node{
		{ID: 1, PhysicalOp: "Z", Runtime: &showplan.Runtime{Rows: low, RowsPresence: showplan.MetricComplete}},
		{ID: 2, PhysicalOp: "A", Runtime: &showplan.Runtime{
			Rows: low + 1, RowsPresence: showplan.MetricPartial, ElapsedPresence: showplan.MetricComplete,
		}},
		{ID: 3, PhysicalOp: "B", Runtime: &showplan.Runtime{Rows: low, RowsPresence: showplan.MetricComplete}},
	}}
	v := summaryPageFixture(root)
	grid := v.summarySt.grid
	rows := summaryPageColumn(t, grid, "Actual rows (total)")
	grid.SortByColumn(summaryPageColumn(t, grid, "Operator"))
	grid.SortByColumn(rows)
	if got := summaryPageIDs(v); !slices.Equal(got, []int{1, 3, 2, 0}) {
		t.Fatalf("ascending actual rows = %v; want exact integers, preorder ties, unavailable last", got)
	}
	grid.SortByColumn(rows)
	if got := summaryPageIDs(v); !slices.Equal(got, []int{2, 1, 3, 0}) {
		t.Fatalf("descending actual rows = %v; want exact integers, preorder ties, unavailable last", got)
	}
	if got := v.summarySt.source.Row(2)[rows]; got != "9007199254740993 (partial)" {
		t.Fatalf("partial counter lost its exact value or label: %q", got)
	}
	elapsed := summaryPageColumn(t, grid, "Elapsed (ms)")
	if got := v.summarySt.source.Row(2)[elapsed]; got != "0" {
		t.Fatalf("measured zero elapsed time = %q, want 0", got)
	}
	if got := v.summarySt.source.Row(1)[elapsed]; got != "-" {
		t.Fatalf("unavailable elapsed time = %q, want dash", got)
	}
}

func TestSummaryPageNativeSortUsesUnroundedCostAndFractionalEstimate(t *testing.T) {
	root := &showplan.Node{ID: 0, EstRows: 1e-8, EstSubtreeCost: 1.0000001,
		Children: []*showplan.Node{{ID: 1, EstRows: 2e-8, EstSubtreeCost: 0.5000001}}}
	v := summaryPageFixture(root)
	if got := summaryPageIDs(v); !slices.Equal(got, []int{1, 0}) {
		t.Fatalf("default Cost descending = %v; rounded percentages hid the larger child", got)
	}
	grid := v.summarySt.grid
	estimate := summaryPageColumn(t, grid, "Estimated rows / execution")
	grid.SortByColumn(estimate)
	if got := summaryPageIDs(v); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("fractional estimate order = %v", got)
	}
	if got := v.summarySt.source.Row(0)[estimate]; got != "1e-08" {
		t.Fatalf("exact estimate = %q", got)
	}
	if slices.Contains(grid.Data().Columns, "Actual rows (total)") || slices.Contains(grid.Data().Columns, "Elapsed (ms)") {
		t.Fatal("estimated-only Summary fabricated actual counters")
	}
}

func TestSummaryPageJumpsUseDisplayedSourceRow(t *testing.T) {
	child := &showplan.Node{ID: 7, PhysicalOp: "Scan", EstRows: 100}
	root := &showplan.Node{ID: 3, PhysicalOp: "Root", EstRows: 1, Children: []*showplan.Node{child}}
	v := summaryPageFixture(root)
	grid := v.summarySt.grid
	estimate := summaryPageColumn(t, grid, "Estimated rows / execution")
	grid.SortByColumn(estimate)
	grid.SortByColumn(estimate)
	grid.SetCursorCell(0, estimate)
	if got := v.selectedSummaryNode(); got != child {
		t.Fatalf("selected displayed row resolves to %v, want child", got)
	}
	if v.selectedID != root.ID {
		t.Fatal("moving/sorting the Summary cursor committed operator selection")
	}
	v.treeSt.collapsed[root.ID] = true
	v.rebuildTreeRows()
	v.showSummaryNode(TabTree)
	if v.activeTab() != TabTree || v.selectedID != child.ID || v.treeSt.collapsed[root.ID] {
		t.Fatal("Show in Tree did not reveal the sorted row's collapsed ancestor")
	}
	v.setActiveTab(TabSummary)
	grid.SetCursorCell(0, estimate)
	v.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if v.activeTab() != TabPlan || v.selectedID != child.ID {
		t.Fatal("plain Enter did not show the displayed sorted operator in Plan")
	}
}

func TestSummaryPageSnapshotRefreshFreezesCountersAndPreservesKey(t *testing.T) {
	root := &showplan.Node{ID: 1, Children: []*showplan.Node{{ID: 2}}}
	v := summaryPageFixture(root)
	firstTime := time.Date(2026, 12, 16, 11, 12, 13, 0, time.Local)
	v.liveOn = true
	v.live = map[int]showplan.LiveCounters{
		1: {Rows: 0, State: showplan.LiveNotStarted},
	}
	v.liveAcceptedAt = firstTime
	v.rebuildSummaryRows()
	grid := v.summarySt.grid
	rows := summaryPageColumn(t, grid, "Live rows (total)")
	state := summaryPageColumn(t, grid, "State")
	elapsed := summaryPageColumn(t, grid, "Elapsed (ms)")
	source := v.summarySt.source
	oldData := grid.Data()
	key := oldData.RowKey(1)
	if got := source.Row(0); got[rows] != "0" || got[elapsed] != "-" || got[state] != "not started" {
		t.Fatalf("lightweight zero sample = %v", got)
	}
	if got := source.Row(1); got[rows] != "-" || got[state] != "unavailable" {
		t.Fatalf("missing sample is not unavailable: %v", got)
	}
	grid.SortByColumn(rows)
	grid.SetCursorCell(1, rows)
	v.live[1] = showplan.LiveCounters{Rows: 900, Timed: true, ElapsedMS: 15, State: showplan.LiveRunning}
	v.live[2] = showplan.LiveCounters{Rows: 50}
	v.liveAcceptedAt = firstTime.Add(time.Minute)
	if got := source.Row(0)[rows]; got != "0" {
		t.Fatalf("counter poll mutated inspected snapshot: %q", got)
	}
	if caption := v.summaryCaption(); !strings.Contains(caption, "accepted 11:12:13") {
		t.Fatalf("caption uses tab-open or latest poll time: %q", caption)
	}
	v.refreshSummary(true)
	if got := v.selectedSummaryNode(); got == nil || got.ID != 2 {
		t.Fatal("snapshot refresh lost the selected operator's stable key")
	}
	if got := grid.Sort(); got.Column != "Live rows (total)" || got.Descending {
		t.Fatalf("snapshot refresh lost native sort: %+v", got)
	}
	if got := v.summarySt.source.Row(0)[rows]; got != "900" {
		t.Fatalf("explicit Refresh did not accept latest counters: %q", got)
	}
	if oldData.RowKey(1) != key {
		t.Fatal("retained old RowKey closure read the replacement source")
	}
	if caption := v.summaryCaption(); !strings.Contains(caption, "accepted 11:13:13") {
		t.Fatalf("refreshed caption has wrong acceptance time: %q", caption)
	}
}

func TestSummaryPagePreparedRefreshReplacesSourceOnce(t *testing.T) {
	const low int64 = 1 << 53
	root := &showplan.Node{ID: 0, PhysicalOp: "Root", Children: []*showplan.Node{
		{ID: 1, PhysicalOp: "Scan"}, {ID: 2, PhysicalOp: "Scan"}, {ID: 3, PhysicalOp: "Scan"},
	}}
	v := summaryPageFixture(root)
	v.liveOn = true
	v.live = map[int]showplan.LiveCounters{
		1: {Rows: low}, 2: {Rows: low + 1}, 3: {Rows: low},
	}
	v.rebuildSummaryRows()
	grid := v.summarySt.grid
	column := summaryPageColumn(t, grid, "Live rows (total)")
	grid.SortByColumn(column)
	grid.SortByColumn(column)
	if got := summaryPageIDs(v); !slices.Equal(got, []int{2, 1, 3, 0}) {
		t.Fatalf("initial exact counter order = %v", got)
	}
	grid.SetCursorCell(0, column)
	grid.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModShift))
	if grid.SelectedRowCount() != 2 {
		t.Fatal("fixture has no block selection")
	}
	grid.SetColumnWidth(column, 25)
	grid.ShowText("Old counters", "inspected snapshot")
	replacements := 0
	cancel := grid.OnSourceChanging
	grid.OnSourceChanging = func() { replacements++; cancel() }
	v.live[1] = showplan.LiveCounters{Rows: low + 2}
	v.refreshSummary(true)
	if replacements != 1 {
		t.Fatalf("refresh replaced the source %d times, want one prepared installation", replacements)
	}
	if got := summaryPageIDs(v); !slices.Equal(got, []int{1, 2, 3, 0}) {
		t.Fatalf("refreshed exact counters/missing-last order = %v", got)
	}
	if node := v.selectedSummaryNode(); node == nil || node.ID != 1 || grid.SelectedRow() != 0 {
		t.Fatal("refreshed Summary cursor no longer identifies the selected operator")
	}
	if grid.ColumnWidthOverrides()[column] != 25 || grid.SelectedRowCount() != 1 || grid.OverlayActive() {
		t.Fatal("refresh lost dragged width or retained obsolete selection/popup state")
	}
	grid.SortByColumn(column)
	if got := summaryPageIDs(v); !slices.Equal(got, []int{3, 2, 1, 0}) {
		t.Fatalf("native sort did not resume from the accepted descending order: %v", got)
	}
}

func TestSummaryPagePreparedRefreshFallsBackWhenMetricDisappears(t *testing.T) {
	root := &showplan.Node{ID: 0, EstSubtreeCost: 10, Children: []*showplan.Node{
		{ID: 1, EstSubtreeCost: 7}, {ID: 2, EstSubtreeCost: 2},
	}}
	v := summaryPageFixture(root)
	grid := v.summarySt.grid
	grid.SetSort(controls.GridSort{Column: "Actual rows (total)"})
	v.refreshSummary(true)
	if got := grid.Sort(); got != (controls.GridSort{Column: "Cost %", Descending: true}) {
		t.Fatalf("unavailable metric did not restore the Summary fallback: %+v", got)
	}
	if got := summaryPageIDs(v); !slices.Equal(got, []int{1, 2, 0}) {
		t.Fatalf("fallback did not use typed operator costs: %v", got)
	}
}

func TestSummaryPagePopupEnterAndRetiredMenuNeverJump(t *testing.T) {
	v := summaryPageFixture(&showplan.Node{ID: 9, PhysicalOp: "Root"})
	grid := v.summarySt.grid
	actions := grid.OnMenuItems()
	if len(actions) != 2 {
		t.Fatal("Summary cell menu lacks named Plan and Tree actions")
	}
	r := grid.Bounds()
	v.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+summaryDataRowY, tcell.Button2, tcell.ModNone))
	v.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+summaryDataRowY, tcell.ButtonNone, tcell.ModNone))
	if !grid.OverlayActive() {
		t.Fatal("native Summary cell menu did not open")
	}
	v.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	v.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if v.activeTab() != TabSummary {
		t.Fatal("Enter in native popup activated the background operator jump")
	}
	v.refreshSummary(true)
	if grid.OverlayActive() {
		t.Fatal("source refresh retained the old popup")
	}
	actions[0].Action()
	if v.activeTab() != TabSummary {
		t.Fatal("detached menu action navigated the replacement Summary source")
	}
	oldKey := grid.Data().RowKey(0)
	v.SetPlan(&showplan.Plan{Statements: []*showplan.Statement{{Root: &showplan.Node{ID: 9}}}})
	if grid.Data().RowKey(0) == oldKey {
		t.Fatal("same NodeID from a new plan reused an obsolete row identity")
	}
}
