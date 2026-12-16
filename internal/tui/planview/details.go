package planview

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/theme"
)

const additionalAttributes = "XML attributes"

func drawDetailsHeader(s tcell.Screen, rect core.Rect, title string) {
	if rect.H <= 0 || rect.W <= 0 {
		return
	}
	hs := theme.StyleMenuBar()
	core.FillRect(s, rect, ' ', hs)
	core.DrawTextClipped(s, rect.X+1, rect.Y, max(0, rect.W-2), hs, title)
}

func (v *PlanView) releaseDetailsMouse() {
	v.details.CancelMouseDrag()
	if zone, held := v.drag.Owner(); held && zone == pzDetails {
		v.drag.Cancel()
	}
}

func (v *PlanView) currentDetails() []showplan.KV {
	return detailKVs(v.selectedNode(), v.currentStatement(), v.liveCountersPtr(v.selectedNode()), v.liveOn)
}

func (v *PlanView) rebuildDetails() {
	v.releaseDetailsMouse()
	var rows []propsheet.Row
	v.detailRows = nil
	for _, kv := range v.currentDetails() {
		if kv.Key == additionalAttributes {
			rows = append(rows, propsheet.Section(additionalAttributes))
			v.detailRows = append(v.detailRows, nil)
		} else {
			row := propsheet.Static(kv.Key, kv.Value)
			rows = append(rows, row)
			v.detailRows = append(v.detailRows, row)
		}
	}
	v.details = propsheet.NewForm(rows...)
	v.details.SetAutoLabelWidth(true)
	v.details.SetFrameRight(true)
	v.layoutDetails()
}

func (v *PlanView) refreshDetails() {
	kvs := v.currentDetails()
	if len(kvs) != len(v.detailRows) {
		v.rebuildDetails()
		return
	}
	for i, kv := range kvs {
		row := v.detailRows[i]
		if row == nil && kv.Key == additionalAttributes {
			continue
		}
		if row == nil || row.Label() != kv.Key {
			v.rebuildDetails()
			return
		}
		row.SetValue(kv.Value)
	}
}

func (v *PlanView) layoutOperators() {
	v.treePaneRect, v.graphCanvasRect = core.Rect{}, core.Rect{}
	v.detailsPaneRect, v.detailsHeaderRect, v.detailsContentRect = core.Rect{}, core.Rect{}, core.Rect{}
	if v.activeTab == TabPlan || v.activeTab == TabTree {
		r := v.contentRect
		v.treeSplit.SetBounds(r.X, r.Y, r.W, r.H)
		collapse := layout.CollapseNone
		switch {
		case !v.propertiesShown:
			collapse = layout.CollapseSecond
		case r.W < 51 && v.focus == focusDetails:
			collapse = layout.CollapseFirst
		case r.W < 51:
			collapse = layout.CollapseSecond
		}
		v.treeSplit.SetCollapsed(collapse)
		v.treePaneRect, v.graphCanvasRect = v.treeSplit.FirstRect(), v.treeSplit.FirstRect()
		v.detailsPaneRect = v.treeSplit.SecondRect()
		if dr := v.detailsPaneRect; dr.W > 0 && dr.H > 1 {
			v.detailsHeaderRect = core.Rect{X: dr.X, Y: dr.Y, W: dr.W, H: 1}
			v.detailsContentRect = core.Rect{X: dr.X, Y: dr.Y + 1, W: dr.W, H: dr.H - 1}
		}
		v.treeView()
		v.graphView()
	}
	if v.rect.W > 0 && v.rect.H > 0 && (v.focus == focusCommands && !v.commandTools().HasVisibleCells() ||
		v.focus == focusStatement && v.stmtRect.H <= 0 ||
		v.focus == focusBanner && v.bannerRect.H <= 0 ||
		v.focus == focusFind && (v.findRect.H <= 0 || v.findRect.W < 10) ||
		v.focus == focusFindTools && v.findToolsRect.W <= 0 ||
		v.focus == focusDetails && (v.detailsContentRect.W <= 0 || v.detailsContentRect.H <= 0)) {
		v.focus = focusSurface
	}
	if v.focus == focusSurface && v.tabRect.H > 0 && (v.contentRect.W <= 0 || v.contentRect.H <= 0) {
		v.focus = focusTabs
	}
	v.layoutDetails()
}

func (v *PlanView) layoutDetails() {
	r := v.detailsContentRect
	v.details.SetBounds(r.X, r.Y, r.W, r.H)
	v.syncFocus()
}

func (v *PlanView) drawDetails(s tcell.Screen) {
	v.details.Draw(s)
	drawDetailsHeader(s, v.detailsHeaderRect, "Operator Properties")
	v.treeSplit.Draw(s)
}

func metricText(value int64, presence showplan.MetricPresence, unit string) string {
	if presence == showplan.MetricUnavailable {
		return "—"
	}
	text := strconv.FormatInt(value, 10) + unit
	if presence == showplan.MetricPartial {
		text += " (partial)"
	}
	return text
}

// Only direct RelOp attributes have proven identity. Equal flattened keys from
// operator/Object elements must not disappear behind a friendly field.
var relOpAliases = map[string]string{
	"NodeId": "Node ID", "PhysicalOp": "Physical Operator", "LogicalOp": "Logical Operator",
	"EstimateRows": "Estimated Rows", "EstimateIO": "Estimated I/O", "EstimateCPU": "Estimated CPU",
	"EstimatedTotalSubtreeCost": "Est. Subtree Cost", "AvgRowSize": "Estimated Row Size",
	"EstimateRebinds": "Estimated Rebinds", "EstimateRewinds": "Estimated Rewinds",
	"EstimatedRowsRead": "Estimated Rows Read", "Parallel": "Parallel",
}

// shortAttr abbreviates the long camel-case XML attribute names shown under
// the XML attributes heading (EstimatedRowsWithoutRowGoal -> Est.RowsWithoutRowGoal)
// so they don't widen the label column.
var shortAttr = strings.NewReplacer(
	"Estimated", "Est.", "Execution", "Exec.", "Optimization", "Opt.",
	"Cardinality", "Card.", "Parameter", "Param.", "Statistics", "Stats",
	"Memory", "Mem.", "Maximum", "Max", "Minimum", "Min",
)

func detailKVs(n *showplan.Node, st *showplan.Statement, live *showplan.LiveCounters, liveOn bool) []showplan.KV {
	if n == nil {
		return nil
	}
	var kvs []showplan.KV
	add := func(k, value string) { kvs = append(kvs, showplan.KV{Key: k, Value: value}) }
	add("Physical Operator", n.PhysicalOp)
	if n.LogicalOp != "" {
		add("Logical Operator", n.LogicalOp)
	}
	add("Node ID", strconv.Itoa(n.ID))
	if st != nil {
		add("Cost %", fmt.Sprintf("%.1f%%", n.Cost(st.SubTreeCost)*100))
	}
	if !n.Object.IsZero() {
		add("Object", n.Object.Short())
	}
	if len(n.OutputColumns) > 0 {
		add("Output Columns", strings.Join(n.OutputColumns, ", "))
	}
	if n.Predicate != "" {
		add("Predicate", n.Predicate)
	}
	if n.SeekPredicate != "" {
		add("Seek Predicate", n.SeekPredicate)
	}
	add("Estimated Rows", strconv.FormatFloat(n.EstRows, 'g', -1, 64))
	add("Estimated I/O", strconv.FormatFloat(n.EstIO, 'g', -1, 64))
	add("Estimated CPU", strconv.FormatFloat(n.EstCPU, 'g', -1, 64))
	rt := n.Runtime
	if liveOn {
		rt = nil
		if live != nil {
			kvs = append(kvs, liveKVs(*live)...)
		} else {
			for _, label := range []string{"Live State", "Live Rows", "Live Elapsed", "Live CPU", "Live Logical Reads"} {
				add(label, "—")
			}
		}
	}
	if rt != nil {
		add("Actual Rows", metricText(rt.Rows, rt.RowsPresence, ""))
		add("Actual CPU", metricText(rt.CPUMS, rt.CPUPresence, " ms"))
		add("Actual Duration", metricText(rt.ElapsedMS, rt.ElapsedPresence, " ms"))
	}
	parallel := "No"
	if n.Parallel {
		parallel = "Yes"
	}
	add("Parallel", parallel)
	warn := "—"
	if len(n.Warnings) > 0 {
		warn = strings.Join(n.Warnings, ", ")
	}
	add("Warnings", warn)
	if st != nil && st.Root == n {
		add("Stmt Estimated Cost", strconv.FormatFloat(st.SubTreeCost, 'g', -1, 64))
		add("Stmt DOP", strconv.Itoa(st.DOP))
		add("Stmt Query Hash", orDash(st.QueryHash))
		if st.TimeStats != nil && !liveOn {
			add("Stmt CPU", metricText(st.TimeStats.CPUMS, st.TimeStats.CPUPresence, " ms"))
			add("Stmt Elapsed", metricText(st.TimeStats.ElapsedMS, st.TimeStats.ElapsedPresence, " ms"))
		}
		if st.MemoryGrant != nil {
			add("Memory Grant", fmt.Sprintf("%d KB", st.MemoryGrant.GrantedKB))
		}
	}
	consumed := make([]bool, len(n.Props))
	seen := make(map[string]bool)
	for i, raw := range n.Props[:min(max(n.RelOpAttrCount, 0), len(n.Props))] {
		label, alias := relOpAliases[raw.Key]
		if !alias || seen[label] {
			continue
		}
		seen[label], consumed[i] = true, true
		found := false
		for j := range kvs {
			if kvs[j].Key == label {
				kvs[j].Value, found = raw.Value, true
				break
			}
		}
		if !found {
			add(label, raw.Value)
		}
	}
	threads := 0
	if liveOn && live != nil {
		threads = live.Threads
	} else if rt != nil {
		threads = rt.Threads
	}
	if n.Parallel {
		value := "—"
		if live != nil || threads > 0 {
			value = strconv.Itoa(threads)
		}
		add("Threads", value)
	}
	counts := make(map[string]int)
	for i, raw := range n.Props {
		if consumed[i] {
			continue
		}
		if len(counts) == 0 {
			add(additionalAttributes, "")
		}
		counts[raw.Key]++
		label := shortAttr.Replace(raw.Key)
		if counts[raw.Key] > 1 {
			label += fmt.Sprintf(" #%d", counts[raw.Key])
		}
		add(label, raw.Value)
	}
	return kvs
}

func detailLines(n *showplan.Node, st *showplan.Statement, live *showplan.LiveCounters, liveOn bool) []string {
	kvs := detailKVs(n, st, live, liveOn)
	width := 0
	for _, kv := range kvs {
		if kv.Key != additionalAttributes {
			width = max(width, core.DisplayWidth(kv.Key))
		}
	}
	var lines []string
	for _, kv := range kvs {
		if kv.Key == additionalAttributes {
			lines = append(lines, additionalAttributes)
		} else {
			lines = append(lines, core.PadRight(kv.Key, width)+" : "+kv.Value)
		}
	}
	return lines
}

func formatDetailsText(n *showplan.Node, st *showplan.Statement, live *showplan.LiveCounters, liveOn bool) string {
	return strings.Join(detailLines(n, st, live, liveOn), "\n")
}

func formatCount(f float64) string { return fmt.Sprintf("%.0f", f) }
