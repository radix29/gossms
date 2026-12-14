package planview

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

// detailsHeaderText builds a details header's title plus right-aligned scroll
// indicator, shared by the Tree tab's "Operator Details" and the Plan tab's
// "Properties".
func detailsHeaderText(title string, w int, canUp, canDown bool) string {
	var indicator string
	switch {
	case canUp && canDown:
		indicator = "Scroll ▲▼"
	case canUp:
		indicator = "Scroll ▲"
	case canDown:
		indicator = "Scroll ▼"
	default:
		return title
	}
	pad := w - core.DisplayWidth(title) - core.DisplayWidth(indicator)
	if pad < 1 {
		return title
	}
	return title + strings.Repeat(" ", pad) + indicator
}

// drawDetailsHeader renders a details-style pane's title row.
func drawDetailsHeader(s tcell.Screen, rect core.Rect, title string, canUp, canDown bool) {
	if rect.H == 0 {
		return
	}
	hs := theme.StyleMenuBar()
	core.FillRect(s, rect, ' ', hs)
	core.DrawTextClipped(s, rect.X+1, rect.Y, rect.W-2, hs, detailsHeaderText(title, rect.W-2, canUp, canDown))
}

// scrollDetails shifts the Operator Details pane's scroll offset by delta
// rows, clamped to the current selection's line count.
func (v *PlanView) scrollDetails(delta int) {
	n := v.selectedNode()
	total := len(detailLines(n, v.currentStatement(), v.liveCountersPtr(n)))
	v.detailsPane.ScrollBy(delta, total, v.detailsContentRect.H)
}

// scrollBottomProps shifts the bottom Properties scroll by delta rows, clamped
// to its (Warnings-inclusive) row count; mirrors scrollDetails.
func (v *PlanView) scrollBottomProps(delta int) {
	total := len(nodePropsForDisplay(v.selectedNode()))
	v.propsPane.ScrollBy(delta, total, v.bottomRect.H)
}

func (v *PlanView) detailValueAt(x, y int) (showplan.KV, bool) {
	n := v.selectedNode()
	if n == nil || v.OverlayActive() {
		return showplan.KV{}, false
	}
	var rect core.Rect
	var scroll int
	switch v.activeTab {
	case TabTree:
		rect, scroll = v.detailsContentRect, v.detailsPane.Scroll
	case TabPlan:
		if v.graphSt.detailOpen {
			rect, scroll = v.graphPropsRect, v.graphPropsPane.Scroll
		}
	}
	if !rect.Contains(x, y) || x >= rect.Right()-1 {
		return showplan.KV{}, false
	}
	kvs := detailKVs(n, v.currentStatement(), v.liveCountersPtr(n))
	width := 0
	for _, kv := range kvs {
		width = max(width, core.DisplayWidth(kv.Key))
	}
	if x < rect.X+1+width+3 {
		return showplan.KV{}, false
	}
	row := core.Clamp(scroll, 0, max(0, len(kvs)-rect.H)) + y - rect.Y
	if row < 0 || row >= len(kvs) || kvs[row].Value == "" {
		return showplan.KV{}, false
	}
	return kvs[row], true
}

func (v *PlanView) detailTooltipText() string {
	if v.detailTip.visible {
		if kv, ok := v.detailValueAt(v.detailTip.x, v.detailTip.y); ok {
			return kv.Value
		}
	}
	return ""
}

func (v *PlanView) drawDetailTooltip(s tcell.Screen) {
	text := v.detailTooltipText()
	sw, sh := s.Size()
	if text == "" || sw < 6 || sh < 5 {
		return
	}
	// Bound wrapping work too; Show Value still receives the original value.
	runes := 0
	for at := range text {
		if runes == 512 {
			text = text[:at] + "…"
			break
		}
		runes++
	}
	innerWidth := min(76, sw-4)
	lines := core.WrapParagraphsLimit(text, innerWidth, min(6, sh-4))
	width := 0
	for _, line := range lines {
		width = max(width, core.DisplayWidth(line))
	}
	width += 2
	height := len(lines) + 2
	x := core.Clamp(v.detailTip.x, 1, sw-width-1)
	y := v.detailTip.y + 1
	if y+height > sh {
		y = v.detailTip.y - height
	}
	y = core.Clamp(y, 0, sh-height)
	rect := core.Rect{X: x, Y: y, W: width, H: height}
	style := theme.StyleTooltip()
	core.FillRect(s, rect, ' ', style)
	core.DrawBox(s, rect, style)
	for i, line := range lines {
		core.DrawTextClipped(s, x+1, y+1+i, width-2, style, line)
	}
}

// drawDetails renders n's aligned key/value lines in pane, shared by the Tree
// tab's right pane and the Plan tab's strip. live is n's live counters, else
// nil (see detailKVs).
func drawDetails(s tcell.Screen, rect core.Rect, pane *core.LinePane, n *showplan.Node, st *showplan.Statement, live *showplan.LiveCounters) {
	bg := theme.StylePanel()
	if n == nil {
		pane.DrawEmpty(s, rect, bg, "(no operator selected)")
		return
	}
	lines := detailLines(n, st, live)
	pane.Draw(s, rect, bg, lines, func(i int) tcell.Style {
		if strings.HasPrefix(lines[i], "Warnings") && len(n.Warnings) > 0 {
			return warningStyle()
		}
		return bg
	})
}

// warningStyle is a Warnings row's style on the panel background.
func warningStyle() tcell.Style {
	pal := theme.Active()
	return tcell.StyleDefault.Background(pal.PanelBg).Foreground(pal.Warning)
}

// detailKVs builds n's ordered key/value pairs, matching SSMS's Properties grid.
// st supplies the statement-level Memory Grant, shown only on the root operator
// as SSMS does. live, when non-nil, adds a Live block after the estimates and
// stands in for the Actual figures, which in an in-flight plan are a partial
// snapshot older than the counters.
func detailKVs(n *showplan.Node, st *showplan.Statement, live *showplan.LiveCounters) []showplan.KV {
	var kvs []showplan.KV
	add := func(k, v string) { kvs = append(kvs, showplan.KV{Key: k, Value: v}) }

	add("Physical Operator", n.PhysicalOp)
	if n.LogicalOp != "" {
		add("Logical Operator", n.LogicalOp)
	}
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
	add("Estimated Rows", formatCount(n.EstRows))
	rt := n.Runtime
	if live != nil {
		rt = nil
	}
	if rt != nil {
		add("Actual Rows", fmt.Sprintf("%d", n.Runtime.Rows))
	}
	add("Estimated I/O", fmt.Sprintf("%.2f", n.EstIO))
	add("Estimated CPU", fmt.Sprintf("%.2f", n.EstCPU))
	if live != nil {
		kvs = append(kvs, liveKVs(*live)...)
	}
	if rt != nil {
		add("Actual CPU", fmt.Sprintf("%d ms", n.Runtime.CPUMS))
		add("Actual Duration", fmt.Sprintf("%d ms", n.Runtime.ElapsedMS))
	}
	if st != nil && st.Root == n && st.MemoryGrant != nil {
		add("Memory Grant", fmt.Sprintf("%d KB", st.MemoryGrant.GrantedKB))
	}
	if n.Parallel {
		threads := ""
		switch {
		case live != nil && live.Threads > 0:
			threads = fmt.Sprintf(" (%d threads)", live.Threads)
		case rt != nil && rt.Threads > 0:
			threads = fmt.Sprintf(" (%d threads)", rt.Threads)
		}
		add("Parallel", "Yes"+threads)
	} else {
		add("Parallel", "No")
	}
	warn := "—"
	if len(n.Warnings) > 0 {
		warn = strings.Join(n.Warnings, ", ")
	}
	add("Warnings", warn)
	return kvs
}

// detailLines renders detailKVs as "Label : Value" lines, labels padded so the
// colons align; shared by drawDetails and formatDetailsText (Copy).
func detailLines(n *showplan.Node, st *showplan.Statement, live *showplan.LiveCounters) []string {
	if n == nil {
		return nil
	}
	kvs := detailKVs(n, st, live)
	width := 0
	for _, kv := range kvs {
		if w := core.DisplayWidth(kv.Key); w > width {
			width = w
		}
	}
	lines := make([]string, len(kvs))
	for i, kv := range kvs {
		lines[i] = core.PadRight(kv.Key, width) + " : " + kv.Value
	}
	return lines
}

// formatDetailsText renders detailLines as Copy-ready plain text.
func formatDetailsText(n *showplan.Node, st *showplan.Statement, live *showplan.LiveCounters) string {
	return strings.Join(detailLines(n, st, live), "\n")
}

// formatCount renders an estimate (a float in the XML, integral in practice)
// without a decimal point.
func formatCount(f float64) string {
	return fmt.Sprintf("%.0f", f)
}

// nodePropsForDisplay returns n's attribute list with a synthetic "Warnings"
// entry prepended when n has any. n.Props stays a literal mirror of the XML
// attributes (decodeWarnings moves <Warnings> into n.Warnings), so this list is
// built at render/scroll time.
func nodePropsForDisplay(n *showplan.Node) []showplan.KV {
	if n == nil {
		return nil
	}
	if len(n.Warnings) == 0 {
		return n.Props
	}
	kvs := make([]showplan.KV, 0, len(n.Props)+1)
	kvs = append(kvs, showplan.KV{Key: "Warnings", Value: strings.Join(n.Warnings, ", ")})
	return append(kvs, n.Props...)
}

// drawProperties renders n's full ordered attribute list — the bottom
// section's "Properties" mode — in pane.
func drawProperties(s tcell.Screen, rect core.Rect, pane *core.LinePane, n *showplan.Node) {
	bg := theme.StylePanel()
	kvs := nodePropsForDisplay(n)
	lines := make([]string, len(kvs))
	for i, kv := range kvs {
		lines[i] = kv.Key + " : " + kv.Value
	}
	pane.Draw(s, rect, bg, lines, func(i int) tcell.Style {
		if kvs[i].Key == "Warnings" && len(n.Warnings) > 0 {
			return warningStyle()
		}
		return bg
	})
}
