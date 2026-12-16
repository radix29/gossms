package planview

import (
	"fmt"
	"math"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

type treeRow struct {
	node         *showplan.Node
	depth        int
	lastSib      bool
	continuation []bool
	widthKey     treeWidthKey
	textWidth    int
}

type treeWidthKey struct {
	op, logical, badge, rows string
	object                   showplan.Object
	cost                     float64
	parallel, collapsed      bool
}

// Indent 1 and LevelWidth 4 put each child's connector under the parent's +/- sign
// (the row text is "[-] ", so the sign sits one column right of the "[").
var treePrefixLayout = core.TreePrefixLayout{Indent: 1, ChildLeaf: 3, LevelWidth: 4}

type treeState struct {
	rows      []treeRow
	vp        core.Viewport
	collapsed map[int]bool
}

func (v *PlanView) treeView() *core.Viewport {
	vp := &v.treeSt.vp
	oldW, oldH := vp.Visible()
	idx := v.selectedRowIndex()
	wasVisible := idx >= vp.Y && idx < vp.Y+oldH
	var title core.Rect
	if wasVisible {
		title = v.treeRowTitleRect(idx)
		right := min(title.Right(), vp.X+oldW)
		title.X = max(title.X, vp.X)
		title.W = right - title.X
	}
	vp.View = v.operators.surfaceRect
	vp.BarsInside = vp.View.W > 2 && vp.View.H > 1
	vp.FrameRight, vp.FrameBottom = true, v.frameBottom
	vp.ContentW, vp.ContentH = 0, len(v.treeSt.rows)
	for i := range v.treeSt.rows {
		row := &v.treeSt.rows[i]
		n := row.node
		cost := v.nodeCostPct(n)
		key := treeWidthKey{op: n.DisplayOp(), logical: n.LogicalOp, badge: operatorBadge(n, cost),
			rows: v.operatorRowsText(n), object: n.Object, cost: cost, parallel: n.Parallel,
			collapsed: v.treeSt.collapsed[n.ID]}
		if row.textWidth == 0 || row.widthKey != key {
			row.widthKey = key
			row.textWidth = core.DisplayWidth(v.treeRowText(*row))
		}
		vp.ContentW = max(vp.ContentW, row.textWidth)
	}
	vp.Clamp()
	w, h := vp.Visible()
	if wasVisible && h < oldH {
		vp.EnsureVisible(core.Rect{X: vp.X, Y: idx, W: 1, H: 1})
	}
	if wasVisible && w > 0 && w < oldW && title.W > 0 {
		vp.EnsureVisible(title)
	}
	return vp
}

func (v *PlanView) rebuildTreeRows() {
	v.treeSt.rows = nil
	st := v.currentStatement()
	if st == nil || st.Root == nil {
		return
	}
	var walk func(*showplan.Node, int, bool, []bool)
	walk = func(n *showplan.Node, depth int, last bool, cont []bool) {
		v.treeSt.rows = append(v.treeSt.rows, treeRow{node: n, depth: depth, lastSib: last, continuation: cont})
		if v.treeSt.collapsed[n.ID] {
			return
		}
		var childCont []bool
		if depth > 0 {
			childCont = append(append([]bool(nil), cont...), !last)
		}
		for i, child := range n.Children {
			walk(child, depth+1, i == len(n.Children)-1, childCont)
		}
	}
	walk(st.Root, 0, true, nil)
	v.treeView()
}

const expensiveCostThreshold = 0.80

func costAtLeast(pct, threshold float64) bool {
	return math.RoundToEven(pct*100) >= math.RoundToEven(threshold*100)
}

func operatorBadge(n *showplan.Node, costPct float64) string {
	switch {
	case costAtLeast(costPct, expensiveCostThreshold):
		return "🔴"
	case len(n.Warnings) > 0:
		return "⚠"
	case costAtLeast(costPct, expensiveCostThreshold/2):
		return "🟠"
	case costAtLeast(costPct, expensiveCostThreshold/4):
		return "🟡"
	default:
		return ""
	}
}

func (v *PlanView) nodeCostPct(n *showplan.Node) float64 {
	if st := v.currentStatement(); st != nil {
		return n.Cost(st.SubTreeCost)
	}
	return 0
}

func (v *PlanView) tileRowsText(n *showplan.Node) string {
	if n.Runtime != nil {
		return metricText(n.Runtime.Rows, n.Runtime.RowsPresence, "") + " rows"
	}
	return "~" + formatCount(n.EstRows) + " rows"
}

func (v *PlanView) operatorRowsText(n *showplan.Node) string {
	if !v.liveOn {
		return v.tileRowsText(n)
	}
	if c, ok := v.liveFor(n); ok {
		return c.State.String() + "  " + liveRowsText(c, math.MaxInt) + "  " + liveTimeText(c, c.ElapsedMS)
	}
	return "live unavailable"
}

func (v *PlanView) drawTreeTab(s tcell.Screen) {
	if st := v.currentStatement(); st == nil || st.Root == nil {
		v.drawMessage(s, "No plan tree for this statement")
		return
	}
	v.drawTreePane(s)
	v.drawDetails(s)
}

func (v *PlanView) drawStatementMetrics(s tcell.Screen, st *showplan.Statement) {
	r := v.metricsRect
	hs := tcell.StyleDefault.Background(theme.Active().PanelBg).Foreground(theme.Active().TextHighlight)
	core.FillRect(s, r, ' ', hs)
	cpu, elapsed := "—", "—"
	if st.TimeStats != nil && !v.liveOn {
		cpu = metricText(st.TimeStats.CPUMS, st.TimeStats.CPUPresence, " ms")
		elapsed = metricText(st.TimeStats.ElapsedMS, st.TimeStats.ElapsedPresence, " ms")
	}
	mem := "—"
	if st.MemoryGrant != nil {
		mem = fmt.Sprintf("%d KB", st.MemoryGrant.GrantedKB)
	}
	text := fmt.Sprintf("Est Cost: %.4f  DOP: %d  CPU: %s  Elapsed: %s  Mem: %s  Hash: %s",
		st.SubTreeCost, st.DOP, cpu, elapsed, mem, orDash(st.QueryHash))
	core.DrawTextClipped(s, r.X+1, r.Y, max(0, r.W-2), hs, text)
}

func (v *PlanView) drawTreePane(s tcell.Screen) {
	pal := theme.Active()
	bg, r := theme.StylePanel(), v.operators.surfaceRect
	core.FillRect(s, r, ' ', bg)
	if r.H <= 0 || r.W <= 0 {
		return
	}
	vp := v.treeView()
	w, h := vp.Visible()
	rows := v.treeSt.rows[min(vp.Y, len(v.treeSt.rows)):]
	rows = rows[:min(len(rows), h)]
	for row, tr := range rows {
		style := bg
		switch {
		case tr.node.ID == v.selectedID:
			style = theme.StyleTreeSelected()
		case costAtLeast(v.nodeCostPct(tr.node), expensiveCostThreshold):
			style = bg.Foreground(pal.Error)
		case len(tr.node.Warnings) > 0:
			style = bg.Foreground(pal.Warning)
		case v.liveOn:
			c, ok := v.liveFor(tr.node)
			style = bg.Foreground(liveStateColor(pal, c, ok))
		}
		core.FillRect(s, core.Rect{X: r.X, Y: r.Y + row, W: w, H: 1}, ' ', style)
		core.DrawTextOffset(s, r.X, r.Y+row, vp.X, w, style, v.treeRowText(tr))
	}
	if vp.BarsInside {
		vp.DrawScrollbars(s, bg.Foreground(pal.Border), bg.Foreground(pal.BorderActive).Background(pal.BorderActive))
	}
}

func (v *PlanView) treeRowTitle(tr treeRow) string {
	title := tr.node.DisplayOp()
	if badge := operatorBadge(tr.node, v.nodeCostPct(tr.node)); badge != "" {
		title = badge + " " + title
	}
	return title
}

func (v *PlanView) treeRowText(tr treeRow) string {
	var sb strings.Builder
	core.AppendTreePrefix(&sb, core.TreePrefixRow{Depth: tr.depth, LastSibling: tr.lastSib,
		Continuation: tr.continuation}, treePrefixLayout)
	if len(tr.node.Children) > 0 {
		if v.treeSt.collapsed[tr.node.ID] {
			sb.WriteString("[+] ")
		} else {
			sb.WriteString("[-] ")
		}
	} else {
		sb.WriteString("    ")
	}
	sb.WriteString(v.treeRowTitle(tr))
	if tr.node.LogicalOp != "" && tr.node.LogicalOp != tr.node.PhysicalOp {
		sb.WriteString(" (" + tr.node.LogicalOp + ")")
	}
	fmt.Fprintf(&sb, " (%.0f%%)", v.nodeCostPct(tr.node)*100)
	if tr.node.Parallel {
		sb.WriteString(" ⇄")
	}
	if !tr.node.Object.IsZero() {
		sb.WriteString("  " + tr.node.Object.Short())
	}
	sb.WriteString("  " + v.operatorRowsText(tr.node))
	return sb.String()
}

func (v *PlanView) selectedRowIndex() int {
	for i, row := range v.treeSt.rows {
		if row.node.ID == v.selectedID {
			return i
		}
	}
	return -1
}

func (v *PlanView) moveTreeSelection(delta int) {
	if len(v.treeSt.rows) == 0 {
		return
	}
	idx := v.selectedRowIndex()
	if idx < 0 {
		idx = 0
	} else {
		idx = core.Clamp(idx+delta, 0, len(v.treeSt.rows)-1)
	}
	v.selectNode(v.treeSt.rows[idx].node.ID)
}

func (v *PlanView) ensureTreeRowVisible() {
	if idx := v.selectedRowIndex(); idx >= 0 && v.operators.surfaceRect.H > 0 {
		v.treeView().EnsureVisible(v.treeRowTitleRect(idx))
	}
}

func (v *PlanView) treeRowTitleRect(idx int) core.Rect {
	row := v.treeSt.rows[idx]
	start, width := treePrefixLayout.PrefixColumns(core.TreePrefixRow{Depth: row.depth})
	return core.Rect{X: start + width + 4, Y: idx, W: core.DisplayWidth(v.treeRowTitle(row)), H: 1}
}

func (v *PlanView) expandSelected() {
	n := v.selectedNode()
	if n != nil && len(n.Children) > 0 && v.treeSt.collapsed[n.ID] {
		delete(v.treeSt.collapsed, n.ID)
		v.rebuildTreeRows()
	}
}

func (v *PlanView) collapseSelected() bool {
	n := v.selectedNode()
	if n == nil || len(n.Children) == 0 || v.treeSt.collapsed[n.ID] {
		return false
	}
	v.treeSt.collapsed[n.ID] = true
	v.rebuildTreeRows()
	return true
}

func (v *PlanView) selectParent() {
	idx := v.selectedRowIndex()
	if idx < 0 {
		return
	}
	for i := idx - 1; i >= 0; i-- {
		if v.treeSt.rows[i].depth < v.treeSt.rows[idx].depth {
			v.selectNode(v.treeSt.rows[i].node.ID)
			return
		}
	}
}

func (v *PlanView) toggleSelectedExpand() {
	if n := v.selectedNode(); n != nil && len(n.Children) > 0 {
		if !v.collapseSelected() {
			v.expandSelected()
		}
	}
}

func (v *PlanView) expandAncestorsOf(n *showplan.Node, id int) bool {
	if n == nil {
		return false
	}
	if n.ID == id {
		return true
	}
	for _, child := range n.Children {
		if v.expandAncestorsOf(child, id) {
			delete(v.treeSt.collapsed, n.ID)
			return true
		}
	}
	return false
}

func (v *PlanView) handleTreeTabKey(ev *tcell.EventKey) bool {
	switch ev.Key() {
	case tcell.KeyUp:
		v.moveTreeSelection(-1)
	case tcell.KeyDown:
		v.moveTreeSelection(1)
	case tcell.KeyPgUp:
		_, h := v.treeView().Visible()
		v.moveTreeSelection(-max(1, h))
	case tcell.KeyPgDn:
		_, h := v.treeView().Visible()
		v.moveTreeSelection(max(1, h))
	case tcell.KeyHome:
		if len(v.treeSt.rows) > 0 {
			v.selectNode(v.treeSt.rows[0].node.ID)
		}
	case tcell.KeyEnd:
		if len(v.treeSt.rows) > 0 {
			v.selectNode(v.treeSt.rows[len(v.treeSt.rows)-1].node.ID)
		}
	case tcell.KeyRight:
		v.expandSelected()
	case tcell.KeyLeft, tcell.KeyBackspace, tcell.KeyBackspace2:
		if !v.collapseSelected() {
			v.selectParent()
		}
	default:
		return false
	}
	return true
}

func (v *PlanView) handleTreeTabMouse(ev *tcell.EventMouse) bool {
	mx, my := ev.Position()
	vp := v.treeView()
	if !v.operators.surfaceRect.Contains(mx, my) {
		return false
	}
	if wheel, _ := vp.Wheel(ev, core.WheelCells, core.WheelRows); wheel {
		return true
	}
	if ev.Buttons() != tcell.Button1 {
		return false
	}
	if vp.BarsInside && vp.HandleScrollbars(ev, true) {
		v.operators.drag.Arm(ev, pzTreeBar)
		return true
	}
	v.operators.drag.Arm(ev, pzTreeRow)
	_, h := vp.Visible()
	idx := vp.Y + my - v.operators.surfaceRect.Y
	if my >= v.operators.surfaceRect.Y+h || idx < 0 || idx >= len(v.treeSt.rows) {
		return true
	}
	row := v.treeSt.rows[idx]
	start, width := treePrefixLayout.PrefixColumns(core.TreePrefixRow{Depth: row.depth})
	x := mx - v.operators.surfaceRect.X + vp.X
	v.selectNode(row.node.ID)
	if x >= start+width && x < start+width+3 && len(row.node.Children) > 0 {
		v.toggleSelectedExpand()
	}
	return true
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
