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

// bottomSectionHeight caps the Properties/Summary section's rows, even on a
// tall terminal; it's supplementary.
const bottomSectionHeight = 12

// bottomMode selects what the Tree tab's bottom section shows; 'o' cycles it.
type bottomMode int

const (
	bottomHidden bottomMode = iota
	bottomProperties
	bottomSummary
)

// treeRow is one visible row of the flattened operator tree.
type treeRow struct {
	node    *showplan.Node
	depth   int
	lastSib bool // true if this is the last child of its parent
	// continuation has length depth-1 (empty for depth 0 and 1): for each
	// ancestor strictly between the root and this node's parent, whether it
	// still has a pending sibling, i.e. "│" (true) or blank (false) there.
	continuation []bool

	widthKey  treeWidthKey
	textWidth int
	title     string
}

type treeWidthKey struct {
	op, logical, badge string
	object             showplan.Object
	cost               float64
	parallel           bool
}

var treePrefixLayout = core.TreePrefixLayout{ChildLeaf: 3, LevelWidth: 3}

// treeState holds the Tree tab's view state: flattened rows, scroll, collapsed
// operators.
type treeState struct {
	rows         []treeRow
	vp           core.Viewport
	collapsed    map[int]bool // NodeID -> collapsed; absent = expanded (default)
	realOverflow bool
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
	vp.View = v.treePaneRect
	// Tiny panes keep the operator cell; keys and wheel still scroll without bars.
	vp.BarsInside = vp.View.W > 2 && vp.View.H > 1
	vp.FrameRight = true
	vp.FrameBottom = v.frameBottom && v.treePaneRect.Bottom() == v.contentRect.Bottom()
	vp.ContentW, vp.ContentH = 0, len(v.treeSt.rows)
	for i := range v.treeSt.rows {
		row := &v.treeSt.rows[i]
		n := row.node
		cost := v.nodeCostPct(n)
		key := treeWidthKey{op: n.DisplayOp(), badge: operatorBadge(n, cost),
			object: n.Object, cost: cost, parallel: n.Parallel}
		if n.LogicalOp != n.PhysicalOp {
			key.logical = n.LogicalOp
		}
		if row.textWidth == 0 || row.widthKey != key {
			// Cache formatting, not identity: callers can replace node fields in place.
			row.widthKey = key
			row.title = v.treeRowTitle(*row)
			row.textWidth = core.DisplayWidth(v.treeRowText(treeRow{node: n}))
		}
		start, width := treePrefixLayout.PrefixColumns(core.TreePrefixRow{Depth: row.depth})
		vp.ContentW = max(vp.ContentW, start+width+row.textWidth)
	}
	w, _ := vp.Visible()
	realOverflow := vp.ContentW > w
	if v.liveOn && vp.View.W >= liveTreeMinW {
		if !realOverflow && v.treeLiveColumnClipsText(w) {
			if v.treeSt.realOverflow {
				// Real overflow ended; do not turn resize-induced pan into live-column pan.
				vp.X = 0
			}
			// Allow panning to dismiss a live column that alone hides text.
			vp.ContentW = w + 1
			if coupledW, _ := vp.Visible(); coupledW < w {
				for _, row := range v.treeSt.rows {
					if v.treeRowKeepsLiveColumn(row, w) && !v.treeRowKeepsLiveColumn(row, coupledW) {
						// Synthetic bars must not remove any fitting live column.
						vp.BarsInside = false
						break
					}
				}
			}
		}
	}
	v.treeSt.realOverflow = realOverflow
	vp.Clamp()
	w, h := vp.Visible()
	if wasVisible && h < oldH {
		// A new horizontal bar must not cover the previously visible selection.
		vp.EnsureVisible(core.Rect{X: vp.X, Y: idx, W: 1, H: 1})
	}
	if wasVisible && w > 0 && w < oldW && title.W > 0 {
		vp.EnsureVisible(title)
	}
	return vp
}

// rebuildTreeRows re-flattens the statement's tree, respecting collapsed state,
// on any plan, statement or expand/collapse change.
func (v *PlanView) rebuildTreeRows() {
	v.treeSt.rows = v.treeSt.rows[:0]
	st := v.currentStatement()
	if st == nil || st.Root == nil {
		return
	}
	var walk func(n *showplan.Node, depth int, lastSib bool, cont []bool)
	walk = func(n *showplan.Node, depth int, lastSib bool, cont []bool) {
		v.treeSt.rows = append(v.treeSt.rows, treeRow{node: n, depth: depth, lastSib: lastSib, continuation: cont})
		if v.treeSt.collapsed[n.ID] {
			return
		}
		var childCont []bool
		if depth > 0 { // the root contributes no continuation column — see the doc above
			childCont = append(append([]bool(nil), cont...), !lastSib)
		}
		for i, c := range n.Children {
			walk(c, depth+1, i == len(n.Children)-1, childCont)
		}
	}
	walk(st.Root, 0, true, nil)
	// A collapse can remove either overflow; clamp both offsets to a full page.
	v.treeView()
}

// layoutTree computes the Tree tab's layout: a 1-row metrics header, a
// tree|details split, and (unless bottomMode is hidden) a bottom section.
func (v *PlanView) layoutTree() {
	r := v.contentRect
	if r.H <= 0 || r.W <= 0 {
		v.treeHeaderRect, v.treePaneRect, v.detailsPaneRect = core.Rect{}, core.Rect{}, core.Rect{}
		v.detailsHeaderRect, v.detailsContentRect = core.Rect{}, core.Rect{}
		v.bottomHeaderRect, v.bottomRect = core.Rect{}, core.Rect{}
		v.bottomFocused = false
		if v.summarySt.grid.OverlayActive() {
			v.summarySt.grid.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
		}
		return
	}
	y := r.Y
	v.treeHeaderRect = core.Rect{X: r.X, Y: y, W: r.W, H: 1}
	y++

	remaining := r.Bottom() - y
	bottomTotal := 0
	if v.bottomMode != bottomHidden && remaining > 4 {
		bottomTotal = min(core.Clamp(remaining/3, 4, bottomSectionHeight), remaining-2)
	}
	midH := remaining - bottomTotal

	v.treeSplit.SetBounds(r.X, y, r.W, midH)
	v.treePaneRect = v.treeSplit.FirstRect()
	// A taller pane can fit rows the old scroll offset still hides above it
	// (End in a short pane, then grow it): clamp to the last full page, as
	// rebuildTreeRows does. The selection stays: it was below the old offset,
	// so it is below the clamped one too.
	v.treeView()
	v.detailsPaneRect = v.treeSplit.SecondRect()
	v.detailsHeaderRect, v.detailsContentRect = core.Rect{}, core.Rect{}
	if dr := v.detailsPaneRect; dr.H > 1 {
		v.detailsHeaderRect = core.Rect{X: dr.X, Y: dr.Y, W: dr.W, H: 1}
		v.detailsContentRect = core.Rect{X: dr.X, Y: dr.Y + 1, W: dr.W, H: dr.H - 1}
	} else {
		v.detailsContentRect = dr
	}
	y += midH

	v.bottomHeaderRect, v.bottomRect = core.Rect{}, core.Rect{}
	if bottomTotal > 1 {
		v.bottomHeaderRect = core.Rect{X: r.X, Y: y, W: r.W, H: 1}
		v.bottomRect = core.Rect{X: r.X, Y: y + 1, W: r.W, H: bottomTotal - 1}
	}
	// The summary grid is bounded here, not in drawSummary: mouse routing
	// hit-tests the grid's rect, so a click before the first frame would hit
	// stale bounds.
	v.summarySt.grid.SetBounds(v.bottomRect.X, v.bottomRect.Y, v.bottomRect.W, v.bottomRect.H)
	if !v.summaryVisible() {
		v.bottomFocused = false
		if v.summarySt.grid.OverlayActive() {
			v.summarySt.grid.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
		}
	}
}

// expensiveCostThreshold is the cost-percentage cutoff above which an operator
// is flagged expensive (🔴 badge, red border/text) on Plan tiles and Tree rows,
// as in SSMS. Half and a quarter of it add 🟠 and 🟡 badges only (no border or
// text color), and lose to a ⚠ warning badge where 🔴 wins over it.
const expensiveCostThreshold = 0.80

// costAtLeast reports whether cost fraction pct reaches threshold as the
// views display it: the whole percent "%.0f" prints, not the raw fraction.
// Compared raw, a 19.6% operator showed "(20%)" without its 🟡 and a 79.6% one
// "80%" without 🔴. RoundToEven is fmt's own rounding of an exact half.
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

// nodeCostPct returns n's cost as a fraction of the statement's total, 0 if no
// statement.
func (v *PlanView) nodeCostPct(n *showplan.Node) float64 {
	st := v.currentStatement()
	if st == nil {
		return 0
	}
	return n.Cost(st.SubTreeCost)
}

// tileRowsText renders a tile's row-count line: the actual count when
// available unless showEstimated ('p'); an estimated-only node shows its estimate.
func (v *PlanView) tileRowsText(n *showplan.Node) string {
	if !v.showEstimated && n.Runtime != nil {
		return fmt.Sprintf("%d rows", n.Runtime.Rows)
	}
	return "~" + formatCount(n.EstRows) + " rows"
}

// drawTreeTab renders the statement metrics header, the tree|details
// split, and the bottom section (if shown).
func (v *PlanView) drawTreeTab(s tcell.Screen) {
	st := v.currentStatement()
	if st == nil || st.Root == nil {
		v.drawMessage(s, "No plan tree for this statement")
		return
	}
	v.drawTreeHeader(s, st)
	v.drawTreePane(s)
	v.treeSplit.Draw(s)
	n := v.selectedNode()
	live := v.liveCountersPtr(n)
	// Content first: its Draw clamps a scroll left stale by a resize, which the
	// header's ▲/▼ then reflects.
	drawDetails(s, v.detailsContentRect, &v.detailsPane, n, st, live)
	total := len(detailLines(n, st, live))
	p := &v.detailsPane
	drawDetailsHeader(s, v.detailsHeaderRect, "Operator Details", p.CanUp(), p.CanDown(total, v.detailsContentRect.H))
	v.drawBottomSection(s)
}

// drawTreeHeader renders the statement-level metrics row.
func (v *PlanView) drawTreeHeader(s tcell.Screen, st *showplan.Statement) {
	hs := tcell.StyleDefault.Background(theme.Active().PanelBg).Foreground(theme.Active().TextHighlight)
	core.FillRect(s, v.treeHeaderRect, ' ', hs)

	cpu, elapsed := "—", "—"
	// An in-flight plan's QueryTimeStats is stale by the next poll; the live
	// row carries the running figures.
	if st.TimeStats != nil && !v.liveOn {
		cpu = fmt.Sprintf("%d ms", st.TimeStats.CPUMS)
		elapsed = fmt.Sprintf("%d ms", st.TimeStats.ElapsedMS)
	}
	mem := "—"
	if st.MemoryGrant != nil {
		mem = fmt.Sprintf("%d KB", st.MemoryGrant.GrantedKB)
	}
	text := fmt.Sprintf("Est Cost: %.4f  DOP: %d  CPU: %s  Elapsed: %s  Mem: %s  Hash: %s",
		st.SubTreeCost, st.DOP, cpu, elapsed, mem, orDash(st.QueryHash))
	core.DrawTextClipped(s, v.treeHeaderRect.X+1, v.treeHeaderRect.Y, v.treeHeaderRect.W-2, hs, text)
}

// drawTreePane renders the visible tree rows, highlighting the selected
// operator and color-coding expensive/warned ones.
func (v *PlanView) drawTreePane(s tcell.Screen) {
	pal := theme.Active()
	bg := theme.StylePanel()
	r := v.treePaneRect
	core.FillRect(s, r, ' ', bg)
	if r.H <= 0 || r.W <= 0 {
		return
	}
	vp := v.treeView()
	w, h := vp.Visible()
	rows := v.treeSt.rows[min(vp.Y, len(v.treeSt.rows)):]
	rows = rows[:min(len(rows), h)]
	// The live column sits left of the scrollbar column, when there is one.
	// Panning gives the full width to text; Details keeps the live figures.
	textW, liveX, usableW := w, 0, w
	if v.liveOn && vp.X == 0 && r.W >= liveTreeMinW {
		liveX = r.X + usableW - liveTreeColW
		textW = liveX - r.X - 1
	}
	for row, tr := range rows {
		// Per row, not pane-wide: an operator name the column would clip, and
		// the full width would show more of, takes the row and gives up only
		// its own figures (Details keeps them). Deciding for the whole pane hid
		// every visible row's figures whenever one deep row scrolled in.
		rowTextW, rowLiveX := textW, liveX
		if liveX > 0 && !v.treeRowKeepsLiveColumn(tr, usableW) {
			rowTextW, rowLiveX = usableW, 0
		}
		y := r.Y + row
		style := bg
		switch {
		case tr.node.ID == v.selectedID:
			style = theme.StyleTreeSelected()
		case costAtLeast(v.nodeCostPct(tr.node), expensiveCostThreshold):
			style = tcell.StyleDefault.Background(pal.PanelBg).Foreground(pal.Error)
		case len(tr.node.Warnings) > 0:
			style = tcell.StyleDefault.Background(pal.PanelBg).Foreground(pal.Warning)
		}
		core.FillRect(s, core.Rect{X: r.X, Y: y, W: w, H: 1}, ' ', style)
		core.DrawTextOffset(s, r.X, y, vp.X, rowTextW, style, v.treeRowText(tr))
		if rowLiveX > 0 {
			c, ok := v.liveFor(tr.node)
			colStyle := style
			if tr.node.ID != v.selectedID {
				colStyle = bg.Foreground(liveStateColor(pal, c, ok))
			}
			core.DrawTextClipped(s, rowLiveX, y, liveTreeColW, colStyle, liveTreeColumn(c, ok))
		}
	}
	sbStyle := tcell.StyleDefault.Background(pal.PanelBg).Foreground(pal.Border)
	sbThumb := tcell.StyleDefault.Background(pal.BorderActive).Foreground(pal.BorderActive)
	if vp.BarsInside {
		vp.DrawScrollbars(s, sbStyle, sbThumb)
	}
}

func (v *PlanView) treeRowTitle(tr treeRow) string {
	title := tr.node.DisplayOp()
	if badge := operatorBadge(tr.node, v.nodeCostPct(tr.node)); badge != "" {
		title = badge + " " + title
	}
	return title
}

func (v *PlanView) treeRowKeepsLiveColumn(tr treeRow, w int) bool {
	start, width := treePrefixLayout.PrefixColumns(core.TreePrefixRow{Depth: tr.depth})
	return core.ClippedTextWidth(tr.title, w-start-width) <= max(0, w-liveTreeColW-1-start-width)
}

func (v *PlanView) treeLiveColumnClipsText(w int) bool {
	for _, row := range v.treeSt.rows {
		start, width := treePrefixLayout.PrefixColumns(core.TreePrefixRow{Depth: row.depth})
		if v.treeRowKeepsLiveColumn(row, w) && start+width+row.textWidth > w-liveTreeColW-1 {
			return true
		}
	}
	return false
}

// treeRowText builds one row: ancestor continuation bars, the node's connector,
// status badge, name, cost%, and parallelism icon.
func (v *PlanView) treeRowText(tr treeRow) string {
	var sb strings.Builder
	core.AppendTreePrefix(&sb, core.TreePrefixRow{
		Depth: tr.depth, LastSibling: tr.lastSib,
		Continuation: tr.continuation,
	}, treePrefixLayout)
	sb.WriteString(v.treeRowTitle(tr))
	if tr.node.LogicalOp != "" && tr.node.LogicalOp != tr.node.PhysicalOp {
		sb.WriteString(" (")
		sb.WriteString(tr.node.LogicalOp)
		sb.WriteByte(')')
	}
	fmt.Fprintf(&sb, " (%.0f%%)", v.nodeCostPct(tr.node)*100)
	if tr.node.Parallel {
		sb.WriteString(" ⇄")
	}
	if !tr.node.Object.IsZero() {
		sb.WriteString("  ")
		sb.WriteString(tr.node.Object.Short())
	}
	return sb.String()
}

// drawBottomSection renders the Properties/Summary title row and the
// active bottom view, while bottomMode isn't hidden.
func (v *PlanView) drawBottomSection(s tcell.Screen) {
	if v.bottomMode == bottomHidden || v.bottomHeaderRect.H == 0 {
		return
	}
	hs := theme.StyleMenuBar()
	title := "Properties  ('o' to cycle)"
	if v.bottomMode == bottomSummary {
		hs, title = v.summaryHeaderStyleAndText()
	}
	// Content first: drawProperties clamps a scroll left stale by a resize, which
	// the header's ▲/▼ then reflects.
	switch v.bottomMode {
	case bottomProperties:
		drawProperties(s, v.bottomRect, &v.propsPane, v.selectedNode())
	case bottomSummary:
		v.drawSummary(s, v.bottomRect)
	}
	core.FillRect(s, v.bottomHeaderRect, ' ', hs)
	text := title
	if v.bottomMode == bottomProperties {
		total := len(nodePropsForDisplay(v.selectedNode()))
		p := &v.propsPane
		text = detailsHeaderText(title, v.bottomHeaderRect.W-2, p.CanUp(), p.CanDown(total, v.bottomRect.H))
	}
	core.DrawTextClipped(s, v.bottomHeaderRect.X+1, v.bottomHeaderRect.Y, v.bottomHeaderRect.W-2, hs, text)
}

// cycleBottomMode advances the bottom section hidden → properties →
// summary → hidden, and re-lays-out to match.
func (v *PlanView) cycleBottomMode() {
	switch v.bottomMode {
	case bottomHidden:
		v.bottomMode = bottomProperties
	case bottomProperties:
		v.bottomMode = bottomSummary
	default:
		v.bottomMode = bottomHidden
	}
	v.bottomFocused = false
	v.layoutTree()
}

// selectedRowIndex returns the flat-row index of the current selection,
// or -1 if it isn't in the (possibly collapsed) visible list.
func (v *PlanView) selectedRowIndex() int {
	for i, r := range v.treeSt.rows {
		if r.node.ID == v.selectedID {
			return i
		}
	}
	return -1
}

// moveTreeSelection shifts the selection by delta rows in the flattened
// list, clamping at both ends.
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

// ensureTreeRowVisible scrolls the tree pane so the current selection is
// on-screen — called whenever the selection changes (see selectNode).
func (v *PlanView) ensureTreeRowVisible() {
	idx := v.selectedRowIndex()
	if idx < 0 || v.treePaneRect.H <= 0 {
		return
	}
	v.treeView().EnsureVisible(v.treeRowTitleRect(idx))
}

func (v *PlanView) treeRowTitleRect(idx int) core.Rect {
	row := v.treeSt.rows[idx]
	start, width := treePrefixLayout.PrefixColumns(core.TreePrefixRow{Depth: row.depth})
	return core.Rect{X: start + width, Y: idx, W: core.DisplayWidth(v.treeRowTitle(row)), H: 1}
}

// expandSelected, collapseSelected, and toggleSelectedExpand change the
// selected operator's collapsed state, if it has children, and
// re-flatten the row list to match.
func (v *PlanView) expandSelected() {
	n := v.selectedNode()
	if n == nil || len(n.Children) == 0 || !v.treeSt.collapsed[n.ID] {
		return
	}
	delete(v.treeSt.collapsed, n.ID)
	v.rebuildTreeRows()
}

// collapseSelected reports whether it collapsed anything, so Left can fall
// back to selectParent.
func (v *PlanView) collapseSelected() bool {
	n := v.selectedNode()
	if n == nil || len(n.Children) == 0 || v.treeSt.collapsed[n.ID] {
		return false
	}
	v.treeSt.collapsed[n.ID] = true
	v.rebuildTreeRows()
	return true
}

// selectParent moves the selection to the selected operator's parent: the
// nearest row above with a smaller depth, since rows is the flattened visible
// tree and a shown child's parent always precedes it. A no-op on the root.
func (v *PlanView) selectParent() {
	idx := v.selectedRowIndex()
	if idx < 0 {
		return
	}
	d := v.treeSt.rows[idx].depth
	for i := idx - 1; i >= 0; i-- {
		if v.treeSt.rows[i].depth < d {
			v.selectNode(v.treeSt.rows[i].node.ID)
			return
		}
	}
}

func (v *PlanView) toggleSelectedExpand() {
	n := v.selectedNode()
	if n == nil || len(n.Children) == 0 {
		return
	}
	if v.treeSt.collapsed[n.ID] {
		delete(v.treeSt.collapsed, n.ID)
	} else {
		v.treeSt.collapsed[n.ID] = true
	}
	v.rebuildTreeRows()
}

// expandAncestorsOf clears the collapsed flag on every ancestor of node id
// (found walking down from n) so it appears in rebuildTreeRows' list: search/
// warning jumps (search.go) can land on an operator hidden under a collapsed
// ancestor. The target itself is left as-is (its row is always emitted; its
// collapsed flag hides only its children). Reports whether id was found in n's
// subtree; callers rebuildTreeRows afterward if true.
func (v *PlanView) expandAncestorsOf(n *showplan.Node, id int) bool {
	if n == nil {
		return false
	}
	if n.ID == id {
		return true
	}
	for _, c := range n.Children {
		if v.expandAncestorsOf(c, id) {
			delete(v.treeSt.collapsed, n.ID)
			return true
		}
	}
	return false
}

// handleTreeTabKey handles navigation, expand/collapse, and the bottom section's
// own key handling while the Tree tab is active.
//
// The Summary table's sort keys (c/r/t) work whichever pane has focus; they
// collide with nothing the tree binds. Tab switches focus between the tree and
// the summary table (Properties has nothing to navigate); while the summary has
// focus, arrow/PgUp/PgDn/Enter drive its grid and row-jump instead of the tree's
// (see trySummarySort/bottomFocused).
func (v *PlanView) handleTreeTabKey(ev *tcell.EventKey) bool {
	if core.EvRune(ev) == 'o' {
		v.cycleBottomMode()
		return true
	}
	if v.summaryVisible() {
		if v.trySummarySort(ev) {
			return true
		}
		if ev.Key() == tcell.KeyTab {
			v.bottomFocused = !v.bottomFocused
			return true
		}
		if v.bottomFocused {
			return v.handleSummaryKey(ev)
		}
	}
	if ev.Modifiers() == tcell.ModShift && (ev.Key() == tcell.KeyLeft || ev.Key() == tcell.KeyRight) {
		vp := v.treeView()
		w, _ := vp.Visible()
		vp.ScrollKey(ev, min(core.WheelCells, max(1, w-1)))
		return true
	}
	switch ev.Key() {
	case tcell.KeyUp:
		v.moveTreeSelection(-1)
		return true
	case tcell.KeyDown:
		v.moveTreeSelection(1)
		return true
	case tcell.KeyPgUp:
		_, h := v.treeView().Visible()
		v.moveTreeSelection(-max(1, h))
		return true
	case tcell.KeyPgDn:
		_, h := v.treeView().Visible()
		v.moveTreeSelection(max(1, h))
		return true
	case tcell.KeyHome:
		if len(v.treeSt.rows) > 0 {
			v.selectNode(v.treeSt.rows[0].node.ID)
		}
		return true
	case tcell.KeyEnd:
		if len(v.treeSt.rows) > 0 {
			v.selectNode(v.treeSt.rows[len(v.treeSt.rows)-1].node.ID)
		}
		return true
	case tcell.KeyRight:
		v.expandSelected()
		return true
	case tcell.KeyLeft, tcell.KeyBackspace, tcell.KeyBackspace2:
		// As in Windows Explorer: collapse an expanded operator, otherwise go to
		// its parent.
		if !v.collapseSelected() {
			v.selectParent()
		}
		return true
	case tcell.KeyEnter:
		v.toggleSelectedExpand()
		return true
	}
	return false
}

// handleTreeTabMouse handles tree pane scrolling/clicks, the tree|details
// splitter, and forwards to the summary grid while it's shown.
func (v *PlanView) handleTreeTabMouse(ev *tcell.EventMouse) bool {
	mx, my := ev.Position()
	vp := v.treeView()
	if d, ok := core.LineWheel(ev, v.detailsPaneRect); ok {
		v.scrollDetails(d)
		return true
	}
	if v.bottomMode == bottomProperties {
		if d, ok := core.LineWheel(ev, v.bottomRect); ok {
			v.scrollBottomProps(d)
			return true
		}
	}
	if v.treePaneRect.Contains(mx, my) {
		w, _ := vp.Visible()
		if wheel, _ := vp.Wheel(ev, min(core.WheelCells, max(1, w-1)), 1); wheel {
			return true
		}
	}
	switch ev.Buttons() {
	case tcell.ButtonNone:
		// The splitter needs its own release to clear sp.dragging; otherwise
		// the next plain click anywhere in the tab is read as a drag
		// continuation and moves the divider instead of selecting. The summary
		// grid's selection drag likewise ends wherever the release lands.
		bars := vp.Release()
		split := v.treeSplit.HandleMouse(ev)
		if split {
			v.layoutTree()
		}
		grid := v.handleSummaryMouse(ev)
		return bars || split || grid
	case tcell.Button1:
		// Every Button1 here is a fresh press: PlanView.HandleMouse routes a
		// held one to the zone this press arms (routeDrag), so a row click
		// toggles once per press and a drag from a row grabs no scrollbar.
		if v.treeSplit.HandleMouse(ev) {
			v.drag.Arm(ev, pzTreeSplit)
			v.layoutTree()
			return true
		}
		// Both inside bars outrank row hit-testing and own the full drag.
		if vp.BarsInside && v.treePaneRect.Contains(mx, my) && vp.HandleScrollbars(ev, true) {
			v.drag.Arm(ev, pzTreeBar)
			return true
		}
		w, h := vp.Visible()
		if (core.Rect{X: v.treePaneRect.X, Y: v.treePaneRect.Y, W: w, H: h}).Contains(mx, my) {
			v.drag.Arm(ev, pzTreeRow)
			v.bottomFocused = false
			idx := vp.Y + (my - v.treePaneRect.Y)
			if idx >= 0 && idx < len(v.treeSt.rows) {
				n := v.treeSt.rows[idx].node
				if n.ID == v.selectedID {
					v.toggleSelectedExpand()
				} else {
					v.selectNode(n.ID)
				}
			}
			return true
		}
		if v.summaryVisible() && v.bottomRect.Contains(mx, my) {
			v.drag.Arm(ev, pzSummary)
			v.bottomFocused = true
		}
	}
	if v.bottomMode == bottomSummary && v.bottomRect.Contains(mx, my) {
		if !v.summaryVisible() {
			return ev.Buttons() == tcell.Button1 || ev.Buttons() == tcell.Button2
		}
		// A right-click opens the grid's cell menu, so it takes focus too, or
		// the tree would still own the menu's keys.
		if ev.Buttons() == tcell.Button2 {
			v.bottomFocused = true
		}
		return v.handleSummaryMouse(ev)
	}
	return false
}

// orDash returns s, or "—" if empty (metrics absent from estimated-only plans).
func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
