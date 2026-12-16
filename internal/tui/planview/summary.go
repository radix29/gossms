package planview

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

type summaryState struct {
	grid     *controls.DataGrid
	source   *summarySource
	revision uint64
}

type summaryColumn uint8

const (
	summaryCost summaryColumn = iota
	summaryEstimate
	summaryOperator
	summaryObject
	summaryWarnings
	summaryActualRows
	summaryElapsed
	summaryLiveRows
	summaryLiveState
)

var summaryHeaders = [...]string{
	"Cost %", "Estimated rows / execution", "Operator", "Object", "Warnings",
	"Actual rows (total)", "Elapsed (ms)", "Live rows (total)", "State",
}

type summaryRowKey struct {
	generation uint64
	statement  int
	nodeID     int
}

// summarySource borrows the installed, immutable plan and freezes one accepted
// counter sample. Formatting never consults PlanView's advancing live state.
type summarySource struct {
	generation uint64
	statement  int
	nodes      []*showplan.Node
	total      float64
	columns    []summaryColumn
	live       bool
	counters   map[int]showplan.LiveCounters
	acceptedAt time.Time
}

func (s *summarySource) Len() int { return len(s.nodes) }

func (s *summarySource) Row(i int) []string {
	row := make([]string, len(s.columns))
	for col, field := range s.columns {
		value := s.value(i, field)
		switch {
		case value.missing:
			row[col] = "-"
			if field == summaryLiveState {
				row[col] = "unavailable"
			}
		case value.textual:
			row[col] = value.text
		case field == summaryCost:
			row[col] = strconv.FormatFloat(value.floating, 'f', 1, 64)
		case field == summaryEstimate:
			row[col] = strconv.FormatFloat(value.floating, 'g', -1, 64)
		default:
			row[col] = strconv.FormatInt(value.integer, 10)
			if value.partial {
				row[col] += " (partial)"
			}
		}
	}
	return row
}

func (s *summarySource) data() controls.GridData {
	headers := make([]string, len(s.columns))
	for i, field := range s.columns {
		headers[i] = summaryHeaders[field]
	}
	return controls.GridData{
		Columns: headers, Rows: s, Sortable: true,
		RowKey: func(i int) any {
			return summaryRowKey{s.generation, s.statement, s.nodes[i].ID}
		},
	}
}

type summaryValue struct {
	floating float64
	integer  int64
	text     string
	textual  bool
	missing  bool
	partial  bool
}

func summaryMetric(value int64, presence showplan.MetricPresence) summaryValue {
	return summaryValue{integer: value, missing: presence == showplan.MetricUnavailable,
		partial: presence == showplan.MetricPartial}
}

func (s *summarySource) value(i int, field summaryColumn) summaryValue {
	n := s.nodes[i]
	switch field {
	case summaryCost:
		value := n.Cost(s.total) * 100
		return summaryValue{floating: value, missing: math.IsNaN(value) || math.IsInf(value, 0)}
	case summaryEstimate:
		return summaryValue{floating: n.EstRows, missing: math.IsNaN(n.EstRows) || math.IsInf(n.EstRows, 0)}
	case summaryOperator:
		return summaryValue{text: n.DisplayOp(), textual: true}
	case summaryObject:
		text := n.Object.Short()
		return summaryValue{text: text, textual: true, missing: text == ""}
	case summaryWarnings:
		if len(n.Warnings) > 0 {
			return summaryValue{text: n.Warnings[0], textual: true}
		}
		return summaryValue{missing: true}
	case summaryActualRows:
		if n.Runtime != nil {
			return summaryMetric(n.Runtime.Rows, n.Runtime.RowsPresence)
		}
	case summaryElapsed:
		if s.live {
			if counter, ok := s.counters[n.ID]; ok && counter.Timed {
				return summaryValue{integer: counter.ElapsedMS}
			}
		} else if n.Runtime != nil {
			return summaryMetric(n.Runtime.ElapsedMS, n.Runtime.ElapsedPresence)
		}
	case summaryLiveRows:
		if counter, ok := s.counters[n.ID]; ok {
			return summaryValue{integer: counter.Rows}
		}
	case summaryLiveState:
		if counter, ok := s.counters[n.ID]; ok {
			return summaryValue{text: counter.State.String(), textual: true}
		}
	}
	return summaryValue{missing: true}
}

// order compares typed counters without a float64 conversion, and always
// starts from preorder so ties cannot inherit a previous column's ordering.
func (s *summarySource) order(column int, descending bool) []int {
	if column < 0 || column >= len(s.columns) {
		return nil
	}
	field := s.columns[column]
	order := make([]int, len(s.nodes))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(i, j int) int {
		a, b := s.value(i, field), s.value(j, field)
		if a.missing || b.missing {
			if a.missing == b.missing {
				return 0
			}
			if a.missing {
				return 1
			}
			return -1
		}
		if a.textual {
			return controls.CompareTextCells(controls.NewTextCellKey(a.text),
				controls.NewTextCellKey(b.text), descending)
		}
		result := cmp.Compare(a.integer, b.integer)
		if field == summaryCost || field == summaryEstimate {
			result = cmp.Compare(a.floating, b.floating)
		}
		if descending {
			return -result
		}
		return result
	})
	return order
}

func (v *PlanView) initSummary() {
	grid := controls.NewDataGrid()
	v.summarySt.grid = grid
	grid.SetFrameEdges(true, true)
	grid.SetFrameBottom(v.frameBottom)
	grid.SetCellCursor(true)
	grid.OnSourceChanging = func() {
		v.releaseSummaryMouse()
		grid.DismissOverlay()
	}
	grid.OnSortRequest = func(column int, descending bool) {
		if source := v.summarySt.source; source != nil {
			grid.ApplySort(column, descending, source.order(column, descending))
		}
	}
	grid.OnMenuItems = func() []controls.MenuItem {
		source, node := v.summarySt.source, v.selectedSummaryNode()
		if node == nil {
			return nil
		}
		generation, statement, id, revision := source.generation, source.statement, node.ID, v.summarySt.revision
		show := func(tab Tab) func() {
			return func() {
				if v.summarySt.revision == revision && v.summaryVisible() &&
					generation == v.generation && statement == v.stmtIdx {
					v.showSummaryOperator(tab, id)
				}
			}
		}
		return []controls.MenuItem{
			{Label: "Show in Plan", Shortcut: "Enter", Action: show(TabPlan)},
			{Label: "Show in Tree", Action: show(TabTree)},
		}
	}
}

func (v *PlanView) rebuildSummaryRows() { v.refreshSummary(false) }

func (v *PlanView) refreshSummary(preserve bool) {
	v.summarySt.revision++
	source := &summarySource{
		generation: v.generation, statement: v.stmtIdx,
		columns: []summaryColumn{summaryCost, summaryEstimate, summaryOperator, summaryObject, summaryWarnings},
		live:    v.liveOn,
	}
	if st := v.currentStatement(); st != nil {
		source.nodes, source.total = st.Nodes(), st.SubTreeCost
	}
	if source.live {
		source.counters, source.acceptedAt = maps.Clone(v.live), v.liveAcceptedAt
		source.columns = append(source.columns, summaryLiveRows, summaryElapsed, summaryLiveState)
	} else {
		for _, node := range source.nodes {
			if node.Runtime != nil {
				source.columns = append(source.columns, summaryActualRows, summaryElapsed)
				break
			}
		}
	}
	grid, old := v.summarySt.grid, v.summarySt.source
	if preserve && old != nil && old.generation == source.generation &&
		old.statement == source.statement && old.live == source.live {
		order := grid.Sort()
		// Clear on the OLD binding so SetView can capture its correct row key,
		// without ever applying native float/text ordering to the new counters.
		grid.SetSort(controls.GridSort{})
		v.summarySt.source = source
		data := source.data()
		grid.SetView(data)
		column := slices.Index(data.Columns, order.Column)
		if column < 0 {
			column, order.Descending = 0, true
		}
		grid.ApplySort(column, order.Descending, source.order(column, order.Descending))
		return
	}
	v.summarySt.source = source
	grid.SetSortedView(source.data(), 0, true, source.order(0, true))
}

func (v *PlanView) selectedSummaryNode() *showplan.Node {
	source := v.summarySt.source
	if source == nil || source.generation != v.generation || source.statement != v.stmtIdx {
		return nil
	}
	row := v.summarySt.grid.SourceRow(v.summarySt.grid.SelectedRow())
	if row < 0 || row >= len(source.nodes) {
		return nil
	}
	return source.nodes[row]
}

func (v *PlanView) showSummaryNode(tab Tab) {
	if node := v.selectedSummaryNode(); node != nil {
		v.showSummaryOperator(tab, node.ID)
	}
}

func (v *PlanView) showSummaryOperator(tab Tab, id int) {
	if tab != TabPlan && tab != TabTree {
		return
	}
	v.setActiveTab(tab)
	v.selectNode(id)
	if tab == TabPlan {
		v.ensureTileVisible(id)
	}
}

func (v *PlanView) summaryCaption() string {
	source := v.summarySt.source
	if source == nil {
		return "Operator Summary"
	}
	caption := fmt.Sprintf("Statement %d · %d operators", source.statement+1, source.Len())
	if source.live {
		if source.acceptedAt.IsZero() {
			return caption + " · Live snapshot - no accepted counters"
		}
		return caption + " · Live snapshot - accepted " + source.acceptedAt.Format("15:04:05")
	}
	return caption
}

func (v *PlanView) drawSummary(s tcell.Screen, rect core.Rect) {
	v.summarySt.grid.SetBounds(rect.X, rect.Y, rect.W, rect.H)
	v.summarySt.grid.Draw(s)
}

func (v *PlanView) summaryVisible() bool {
	return v.plan != nil && v.activeTab == TabSummary && v.contentRect.W > 0 && v.contentRect.H > 0
}

func (v *PlanView) summaryOverlayActive() bool {
	return v.summaryVisible() && v.summarySt.grid.OverlayActive()
}

func (v *PlanView) drawSummaryOverlay(s tcell.Screen) {
	if v.summaryVisible() {
		v.summarySt.grid.DrawOverlay(s)
	}
}

// Copy is offered only when the host really has a clipboard callback.
func (v *PlanView) syncSummaryCopyHook() {
	v.summarySt.grid.OnCopyRequest = v.OnCopyRequest
}

func (v *PlanView) handleSummaryOverlayKey(ev *tcell.EventKey) bool {
	v.syncSummaryCopyHook()
	return v.summarySt.grid.HandleKey(ev)
}

func (v *PlanView) handleSummaryKey(ev *tcell.EventKey) bool {
	v.syncSummaryCopyHook()
	if v.summarySt.grid.OverlayActive() {
		return v.summarySt.grid.HandleKey(ev)
	}
	if ev.Key() == tcell.KeyEnter && ev.Modifiers() == tcell.ModNone {
		v.showSummaryNode(TabPlan)
		return true
	}
	return v.summarySt.grid.HandleKey(ev)
}

func (v *PlanView) handleSummaryMouse(ev *tcell.EventMouse) bool {
	v.syncSummaryCopyHook()
	return v.summarySt.grid.HandleMouse(ev)
}
