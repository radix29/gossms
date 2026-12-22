package planview

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/theme"
)

const additionalAttributes = "XML attributes"

// closeButtonLabel is the Operator Properties header's close action, the
// pane-local counterpart of Object Explorer's [x].
const closeButtonLabel = "[x]"

// paneHeader is a Properties or Summary caption row; action, when non-empty,
// is the right-aligned button label.
func paneHeader(rect core.Rect, title, action string) controls.HeaderBar {
	header := controls.HeaderBar{Left: title, LeftStyle: theme.StyleMenuBar(), ActionLabel: action}
	header.SetBounds(rect.X, rect.Y, rect.W, rect.H)
	return header
}

// drawPaneHeader paints a Properties or Summary caption row.
func drawPaneHeader(s tcell.Screen, rect core.Rect, title, action string) {
	header := paneHeader(rect, title, action)
	header.Draw(s)
}

// detailsHeader is the Operator Properties caption row; its [x] action hides
// the pane. Draw and the mouse route share it, so the press lands on the
// button that was drawn.
func (p *operatorPage) detailsHeader() *controls.HeaderBar {
	header := paneHeader(p.detailsHeaderRect, "Operator Properties", closeButtonLabel)
	header.OnAction = func() { p.view.setPropertiesShown(false) }
	return &header
}

func (v *PlanView) releaseDetailsMouse() {
	v.operators.details.CancelMouseDrag()
	if zone, held := v.operators.drag.Owner(); held && zone == pzDetails {
		v.operators.drag.Cancel()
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
	v.operators.details = propsheet.NewForm(rows...)
	v.operators.details.SetAutoLabelWidth(true)
	v.operators.details.SetFrameRight(true)
	v.operators.details.SetPane(true)
	v.operators.layoutDetails()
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

func (v *PlanView) drawDetails(s tcell.Screen) {
	v.operators.details.Draw(s)
	v.operators.detailsHeader().Draw(s)
	v.operators.split.Draw(s)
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
	"EstimateRows": "Est. Rows", "EstimateIO": "Est. I/O", "EstimateCPU": "Est. CPU",
	"EstimatedTotalSubtreeCost": "Est. Subtree Cost", "AvgRowSize": "Est. Row Size",
	"EstimateRebinds": "Est. Rebinds", "EstimateRewinds": "Est. Rewinds",
	"EstimatedRowsRead": "Est. Rows Read", "Parallel": "Parallel",
}

// shortAttr abbreviates the long camel-case XML attribute names shown under
// the XML attributes heading (EstimateRowsWithoutRowGoal -> Est.RowsW/oRowGoal)
// so they don't widen the label column.
var shortAttr = strings.NewReplacer(
	"Estimated", "Est.", "Estimate", "Est.", "Without", "W/o", "Execution", "Exec.", "Optimization", "Opt.",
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
	add("Est. Rows", strconv.FormatFloat(n.EstRows, 'g', -1, 64))
	add("Est. I/O", strconv.FormatFloat(n.EstIO, 'g', -1, 64))
	add("Est. CPU", strconv.FormatFloat(n.EstCPU, 'g', -1, 64))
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
		add("Stmt Est. Cost", strconv.FormatFloat(st.SubTreeCost, 'g', -1, 64))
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
