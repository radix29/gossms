package planview

import (
	"time"

	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/widgets"
)

// Tab selects which visualization PlanView is currently showing.
type Tab int

const (
	TabPlan    Tab = iota // graphical operator plan (default)
	TabTree               // expandable operator tree
	TabXML                // raw plan XML, read-only
	TabSummary            // current-statement operator table
)

var tabLabels = [...]string{"Plan", "Tree", "XML", "Summary"}

type planFocus int

const (
	focusSurface planFocus = iota
	focusCommands
	focusFind
	focusDetails
	focusTabs
	focusStatement
	focusBanner
	focusFindTools
)

// PlanView renders a parsed execution plan as a tabbed control: a
// graphical plan, an expandable tree, raw XML and an operator Summary. See doc.go.
type PlanView struct {
	rect              core.Rect
	tabRect           core.Rect
	stmtRect          core.Rect
	bannerRect        core.Rect // missing-index banner; zero when the statement has none
	liveRect          core.Rect // live mode's progress row; zero outside live mode
	contentRect       core.Rect
	commandRect       core.Rect
	findRect          core.Rect
	findToolsRect     core.Rect
	metricsRect       core.Rect
	summaryHeaderRect core.Rect

	plan            *showplan.Plan
	err             error // set by SetPlanXML on a parse failure
	stmtIdx         int
	activeTab       Tab
	active          bool
	frameBottom     bool
	generation      uint64
	focus           planFocus
	menu            controls.ContextMenu
	toolIndex       int
	find            *widgets.InputField
	propertiesShown bool
	detailRows      []*propsheet.StaticRow
	notice          string

	xml *editor.Editor // backs TabXML

	// liveOn and live are live mode's state (see live.go): set by SetLive,
	// cleared by SetPlan/SetPlanXML. live may be empty while liveOn — the
	// plan has arrived but no counters yet.
	liveOn         bool
	live           map[int]showplan.LiveCounters
	liveNote       string // SetLiveNote's text, "" for the waiting notes
	liveAcceptedAt time.Time

	// selectedID is the selected operator's ID, shared by the Tree and Plan
	// tabs so switching keeps it highlighted. -1 = none.
	selectedID       int
	selectionPending bool

	searchSt searchState

	// Tree tab (TabTree) state — see tree.go, details.go, summary.go.
	treeSt             treeState
	treeSplit          *layout.Splitter // shared operator surface / Properties split
	treePaneRect       core.Rect
	detailsPaneRect    core.Rect // whole right-of-splitter pane (header + content)
	detailsHeaderRect  core.Rect
	detailsContentRect core.Rect
	details            *propsheet.Form
	summarySt          summaryState

	// Plan tab (TabPlan) state — see graph.go, graph_layout.go.
	graphSt         graphState
	graphCanvasRect core.Rect

	// OnExpand offers Open Source Plan in New Panel through the toolbar.
	OnExpand func()
	// OnStatus, when set, is called with a one-line status message on
	// notable actions (statement switch, tab switch, ...).
	OnStatus func(msg string)
	// OnMissingIndex, when set, is called with the CREATE INDEX script for
	// every suggestion on the statement when the banner or command is activated:
	// SSMS's "Missing Index Details...". The banner is drawn even
	// when nil; it just can't be opened.
	OnMissingIndex func(script string)
	// OnCopyRequest receives clipboard-ready text from the plan context menu
	// and Summary's native cell menu, and enables those copy items.
	OnCopyRequest func(text string)
	// OnContextMenu receives an anchor and selected-operator copy items from
	// Plan/Tree or Properties. The host adds them to its existing Save/Compare
	// menu. Summary and XML retain their native cell/text context menus.
	OnContextMenu func(x, y int, items []controls.MenuItem)
	// OnTextContextMenu, when set, is called with the pointer's screen position
	// on a right-click in the XML tab's text: the host's Copy / Select All menu,
	// acting on this view as its clipboard target.
	OnTextContextMenu func(x, y int)

	// drag owns a Button1 press from the press to its release: every held
	// resend goes back to the zone that claimed the press (planZone,
	// routeDrag), never hit-tested again. Without it a twitching click on the
	// tab bar re-fired OnExpand per motion event, and a drag from a tile or
	// tree row grabbed a scrollbar it crossed.
	drag core.Gesture[planZone]

	// mouseDragging latches a right-button press on the operators, which
	// resends Button2 on every motion while held, so the host's menu opens once
	// per press (drag arms on Button1 only).
	mouseDragging bool
}

// New creates an empty PlanView. Call SetPlanXML or SetPlan to load a plan.
func New() *PlanView {
	v := new(PlanView{activeTab: TabPlan, selectedID: -1, frameBottom: true, propertiesShown: true})
	v.details = propsheet.NewForm()
	v.initFind()
	v.xml = editor.NewEditor(editor.XMLHighlighter(theme.Active()))
	v.xml.SetReadOnly(true)
	// Flush against the frame of the panel the view sits in, like the summary
	// grid below: its right side, and by default the bottom border too
	// (SetFrameBottom).
	v.xml.SetFrameEdges(true, true)
	v.xml.OnRightClick = func(x, y int) {
		if v.OnTextContextMenu != nil {
			v.OnTextContextMenu(x, y)
		}
	}
	v.treeSplit = layout.NewSplitter(layout.SplitterVertical, 0.55) // tree gets more room than the details pane
	v.treeSplit.SetLimits(0.1, 0.8)
	v.treeSt.collapsed = make(map[int]bool)
	v.initSummary()
	// Flush against the frame of the panel the view sits in (each PlanView
	// user is a framed tui panel): no bars doubling its side borders.
	v.summarySt.grid.SetFrameEdges(true, true)
	v.summarySt.grid.SetFrameBottom(true) // the view's last rows: see SetFrameBottom
	// A cell cursor, as every read-only grid: it enables per-cell selection,
	// the right-click / Ctrl+Space menu and "Show Value" (the Status column's
	// full warning text gets clipped). Copy goes through OnCopyRequest.
	v.summarySt.grid.SetCellCursor(true)
	return v
}

// SetFrameBottom says whether the row below the view is a border line (the
// default: the frame's bottom in the Plan and Live Execution Plan panels) or
// not (a query panel's results status row). The views whose last row meets
// it, the XML editor, Tree and Summary, shade their
// horizontal scrollbar track (░) or draw it as a line (─), docs/ui-rules.md §
// Panels.
func (v *PlanView) SetFrameBottom(onBorder bool) {
	v.frameBottom = onBorder
	v.xml.SetFrameEdges(true, onBorder)
	v.summarySt.grid.SetFrameBottom(onBorder)
}

// SetPlanXML parses xml and installs it as the displayed plan. On a parse
// error, the error is kept and rendered inline instead of the plan.
func (v *PlanView) SetPlanXML(xml string) error {
	v.clearLive()
	plan, err := showplan.Parse([]byte(xml))
	if err != nil {
		v.clearPlan()
		v.err = err
		return err
	}
	v.installPlan(plan)
	return nil
}

// SetPlan installs an already-parsed plan (e.g. "[ Expand ]" hands the same
// *showplan.Plan to a new PlanView).
func (v *PlanView) SetPlan(p *showplan.Plan) {
	v.clearLive()
	v.installPlan(p)
}

func (v *PlanView) installPlan(p *showplan.Plan) {
	v.retireInput()
	v.generation++
	v.plan = p
	v.err = nil
	v.stmtIdx = 0
	v.activeTab = TabPlan
	text := ""
	if p != nil {
		text = showplan.Indent(p.XML)
	}
	v.xml.SetText(text)
	v.focus = focusSurface
	v.selectFirstNode()
	v.layout()
	v.syncFocus()
}

func (v *PlanView) clearPlan() {
	tab := v.activeTab
	v.installPlan(nil)
	v.activeTab = tab
	v.layout()
}

// Plan returns the currently displayed plan, or nil.
func (v *PlanView) Plan() *showplan.Plan { return v.plan }

// currentStatement returns the selected statement, or nil if no plan is loaded.
func (v *PlanView) currentStatement() *showplan.Statement {
	if v.plan == nil || v.stmtIdx < 0 || v.stmtIdx >= len(v.plan.Statements) {
		return nil
	}
	return v.plan.Statements[v.stmtIdx]
}

// selectedNode resolves selectedID against the statement's tree, or nil if
// none or it no longer exists (e.g. after changing statement).
func (v *PlanView) selectedNode() *showplan.Node {
	st := v.currentStatement()
	if st == nil || v.selectedID < 0 {
		return nil
	}
	return nodeByID(st.Root, v.selectedID)
}

// selectFirstNode selects the statement's root (or clears the selection if no
// plan tree) and rebuilds dependent tab state, on load and statement switch.
func (v *PlanView) selectFirstNode() {
	v.selectionPending = true
	// NodeIDs restart per statement; search and collapsed state cannot cross it.
	v.treeSt.collapsed = make(map[int]bool)
	v.clearSearch()
	v.treeSt.vp.X, v.treeSt.vp.Y = 0, 0
	v.treeSt.vp.Release()
	v.graphSt.vp.X, v.graphSt.vp.Y = 0, 0
	v.graphSt.vp.Release()
	st := v.currentStatement()
	if st != nil && st.Root != nil {
		v.selectedID = st.Root.ID
	} else {
		v.selectedID = -1
	}
	v.rebuildTreeRows()
	v.rebuildSummaryRows()
	v.rebuildGraphLayout()
	v.rebuildDetails()
}

// nodeByID returns the node with the given ID in root's subtree, or nil.
func nodeByID(root *showplan.Node, id int) *showplan.Node {
	if root == nil {
		return nil
	}
	if root.ID == id {
		return root
	}
	for _, c := range root.Children {
		if n := nodeByID(c, id); n != nil {
			return n
		}
	}
	return nil
}

// SelectNode shows statement stmt (an index into Plan().Statements) and selects
// its operator id, expanding any collapsed ancestor so the Tree tab shows it
// (how a host opens a plan "at" an operator, e.g. Compare Showplan's Enter).
// Both are needed because NodeIds are numbered per statement. It reports false,
// changing nothing, when the statement or operator doesn't exist.
func (v *PlanView) SelectNode(stmt, id int) bool {
	if v.plan == nil || stmt < 0 || stmt >= len(v.plan.Statements) ||
		nodeByID(v.plan.Statements[stmt].Root, id) == nil {
		return false
	}
	if stmt != v.stmtIdx {
		v.retireInput()
		v.stmtIdx = stmt
		v.selectFirstNode()
		v.layout() // the missing-index banner row; see stepStatement
	}
	v.selectNode(id)
	return true
}

// SelectedOperator returns the statement on screen and the operator selected in
// it — what SelectNode sets — with id -1 when the statement has no operator.
func (v *PlanView) SelectedOperator() (stmt, id int) { return v.stmtIdx, v.selectedID }

// selectNode changes the selected operator and syncs dependent tab state
// (tree and properties scroll). Every route goes through it — Tree, Plan-tab
// graph, Summary's Enter, search — so it first expands any collapsed ancestor
// (revealSelection): a Summary or graph pick under a collapsed Tree node
// otherwise updated Details and Properties with no Tree row selected.
func (v *PlanView) selectNode(id int) {
	v.revealSelection(id)
	if v.selectedID == id {
		v.ensureTreeRowVisible() // a reveal may have moved its row
		return
	}
	v.selectedID = id
	v.rebuildDetails()
	v.ensureTreeRowVisible()
	v.ensureTileVisible(id)
}

// Bounds returns the control's complete rectangle.
func (v *PlanView) Bounds() core.Rect { return v.rect }

// SetBounds positions the control and lays out its tab/statement bars and
// content area.
func (v *PlanView) SetBounds(x, y, w, h int) {
	r := core.Rect{X: x, Y: y, W: w, H: h}
	if v.rect == r {
		return
	}
	v.retireInput()
	v.rect = r
	v.layout()
}

// layout recomputes tabRect/stmtRect/contentRect from rect and the plan (the
// statement bar exists only for multi-statement plans), then re-bounds the XML
// editor.
func (v *PlanView) layout() {
	y := v.rect.Y
	row := func(show bool) core.Rect {
		if !show || y >= v.rect.Bottom() || v.rect.W <= 0 {
			return core.Rect{}
		}
		r := core.Rect{X: v.rect.X, Y: y, W: v.rect.W, H: 1}
		y++
		return r
	}
	v.tabRect = row(true)
	v.commandRect = row(true)
	if v.plan != nil && len(v.plan.Statements) > 1 {
		v.stmtRect = row(true)
	} else {
		v.stmtRect = core.Rect{}
	}
	// The banner belongs to the statement on screen, so stepStatement re-runs
	// layout rather than leave a row reserved for one with no suggestion.
	if len(v.missingIndexes()) > 0 {
		v.bannerRect = row(true)
	} else {
		v.bannerRect = core.Rect{}
	}
	if v.liveOn {
		v.liveRect = row(true)
	} else {
		v.liveRect = core.Rect{}
	}
	v.findRect = row(v.searchSt.active && v.searchEligibleTab())
	v.findToolsRect = core.Rect{}
	if v.findRect.H > 0 && v.findRect.W >= 10 {
		toolsWidth := min(12, max(0, v.findRect.W-10))
		countWidth := 0
		if v.findRect.W >= 40 {
			countWidth = min(24, v.findRect.W/3)
		}
		v.find.SetWidth(max(1, v.findRect.W-8-toolsWidth-countWidth-2))
		v.find.SetBounds(v.findRect.X, v.findRect.Y)
		if toolsWidth > 0 {
			v.findToolsRect = core.Rect{X: v.find.Bounds().Right() + 1, Y: v.findRect.Y, W: toolsWidth, H: 1}
		}
	}
	v.metricsRect = row(v.plan != nil && v.activeTab != TabXML)
	v.summaryHeaderRect = row(v.activeTab == TabSummary)
	h := max(v.rect.Bottom()-y, 0)
	v.contentRect = core.Rect{X: v.rect.X, Y: y, W: v.rect.W, H: h}
	v.xml.SetBounds(v.contentRect.X, v.contentRect.Y, v.contentRect.W, v.contentRect.H)
	v.summarySt.grid.SetBounds(v.contentRect.X, v.contentRect.Y, v.contentRect.W, v.contentRect.H)
	v.layoutOperators()
	// Reveal a new plan/statement after its first usable layout, not when a
	// hosted page is hidden and shown again after the user deliberately panned.
	if v.selectionPending && v.graphCanvasRect.W > 0 && v.graphCanvasRect.H > 0 &&
		v.treePaneRect.W > 0 && v.treePaneRect.H > 0 {
		v.ensureTreeRowVisible()
		v.ensureTileVisible(v.selectedID)
		v.selectionPending = false
	}
}

// SetActive marks the control focused; the XML cursor shows only when focused
// and XML is the active tab.
func (v *PlanView) SetActive(active bool) {
	if v.active && !active {
		v.retireInput()
	}
	v.active = active
	v.syncFocus()
}

// Focus and Focused expose the same focus state to child-hosting containers.
func (v *PlanView) Focus(active bool) { v.SetActive(active) }
func (v *PlanView) Focused() bool     { return v.active }

func (v *PlanView) syncFocus() {
	v.xml.Focus(v.active && v.focus == focusSurface && v.activeTab == TabXML)
	v.summarySt.grid.Focus(v.active && v.focus == focusSurface && v.summaryVisible())
	v.find.Focus(v.active && v.focus == focusFind && v.findRect.H > 0)
	r := v.details.Bounds()
	v.details.Focus(v.active && v.focus == focusDetails && r.W > 0 && r.H > 0)
	v.treeSplit.Focus(v.active && (v.focus == focusSurface || v.focus == focusDetails))
}

// setActiveTab switches tabs, if t differs from the current one.
func (v *PlanView) setActiveTab(t Tab) {
	if t < TabPlan || t > TabSummary {
		return
	}
	if v.activeTab == t {
		return
	}
	v.retireInput()
	v.activeTab = t
	v.focus = focusSurface
	if t == TabSummary {
		v.refreshSummary(true)
	}
	v.layout()
	if v.OnStatus != nil {
		v.OnStatus(tabLabels[t] + " view selected")
	}
}

// stepStatement moves the statement selector by delta, wrapping around.
// A no-op for a plan with fewer than two statements.
func (v *PlanView) stepStatement(delta int) {
	if v.plan == nil || len(v.plan.Statements) < 2 {
		return
	}
	v.retireInput()
	v.focus = focusSurface
	n := len(v.plan.Statements)
	v.stmtIdx = ((v.stmtIdx+delta)%n + n) % n
	v.selectFirstNode()
	// layout, not just its trailing ensure* calls: the missing-index banner
	// belongs to the statement on screen, so its row must be reclaimed when the
	// next statement has none. The ensure* tail is needed either way:
	// selectFirstNode alone can leave the new root scrolled out of view, since an
	// unbalanced tree's root tile isn't necessarily near (0,0) and a rebuild that
	// still fits the pane doesn't reset scroll.
	v.layout()
}

// statementCostPct returns statement i's percentage of the batch's total
// estimated subtree cost, 0 if that total is zero.
func (v *PlanView) statementCostPct(i int) float64 {
	var total float64
	for _, st := range v.plan.Statements {
		total += st.SubTreeCost
	}
	if total <= 0 {
		return 0
	}
	return v.plan.Statements[i].SubTreeCost / total * 100
}
