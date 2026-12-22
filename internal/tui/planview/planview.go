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

// PlanView renders a parsed execution plan as a tabbed control: a
// graphical plan, an expandable tree, raw XML and an operator Summary. See doc.go.
type PlanView struct {
	rect              core.Rect
	stmtRect          core.Rect
	liveRect          core.Rect // live mode's progress row; zero outside live mode
	findRect          core.Rect
	findToolsRect     core.Rect
	metricsRect       core.Rect
	summaryHeaderRect core.Rect
	banner            controls.HeaderBar // missing-index banner; zero bounds when the statement has none

	plan            *showplan.Plan
	err             error // set by SetPlanXML on a parse failure
	stmtIdx         int
	active          bool
	tabs            *controls.TabGroup
	operators       *operatorPage
	frameBottom     bool
	generation      uint64
	findSelected    bool // Find versus Tabs; operatorPage owns Surface versus Details
	menu            controls.ContextMenu
	commandRow      controls.ToolRow
	findToolRow     controls.ToolRow
	stmtToolRow     controls.ToolRow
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
	treeSt    treeState
	summarySt summaryState

	// Plan tab (TabPlan) state — see graph.go, graph_layout.go.
	graphSt graphState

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
	// OnTextContextMenu opens the host's Copy / Select All menu for the actual
	// XML editor, even when the host has not yet focused the clicked child.
	OnTextContextMenu func(target core.ClipboardTarget, x, y int)

	chromeDrag core.Gesture[chromeZone]
}

// New creates an empty PlanView. Call SetPlanXML or SetPlan to load a plan.
func New() *PlanView {
	v := new(PlanView{selectedID: -1, frameBottom: true, propertiesShown: true})
	v.operators = &operatorPage{
		view: v, details: propsheet.NewForm(),
		split: layout.NewSplitter(layout.SplitterVertical, 0.7),
	}
	v.operators.split.SetLimits(0.1, 0.8)
	v.commandRow = controls.ToolRow{KeepFirst: true, Status: v.notify, Menu: &v.menu}
	v.findToolRow = controls.ToolRow{Status: v.notify, Menu: &v.menu}
	v.stmtToolRow = controls.ToolRow{Status: v.notify, Menu: &v.menu}
	v.initFind()
	v.xml = editor.NewEditor(editor.XMLHighlighter(theme.Active()))
	v.xml.SetReadOnly(true)
	// Flush against the frame of the panel the view sits in, like the summary
	// grid below: its right side, and by default the bottom border too
	// (SetFrameBottom).
	v.xml.SetFrameEdges(true, true)
	v.xml.OnRightClick = func(x, y int) {
		if v.OnTextContextMenu != nil {
			v.OnTextContextMenu(v.xml, x, y)
		}
	}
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
	v.tabs = controls.NewTabGroupWithPages([]controls.TabPage{
		{Label: tabLabels[TabPlan]},
		{Label: tabLabels[TabTree]},
		{Label: tabLabels[TabXML], Content: v.xml},
		{Label: tabLabels[TabSummary], Content: v.summarySt.grid},
	}, v.onTabSelected)
	v.tabs.Layout = controls.TabGroupLayout{}
	v.tabs.Navigation = controls.TabNavigation{Arrows: true, ConsumeBoundary: true}
	v.tabs.ActiveSummary = false
	v.tabs.SetSharedContent(v.operators)
	v.tabs.Tools, v.tabs.Menu = &v.commandRow, &v.menu
	v.tabs.FocusContent(true)
	return v
}

func (v *PlanView) activeTab() Tab { return Tab(v.tabs.ActiveIndex()) }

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
	v.tabs.SetActiveIndex(int(TabPlan))
	v.tabs.FocusContent(true)
	text := ""
	if p != nil {
		text = showplan.Indent(p.XML)
	}
	v.xml.SetText(text)
	v.resetFocus()
	v.selectFirstNode()
	v.layout()
	v.syncFocus()
}

func (v *PlanView) clearPlan() {
	tab := v.activeTab()
	v.installPlan(nil)
	v.tabs.SetActiveIndex(int(tab))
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

// layout binds domain rows; TabGroup owns the strip, toolbar and page bounds.
func (v *PlanView) layout() {
	rows := 0
	for _, show := range []bool{
		v.plan != nil && len(v.plan.Statements) > 1,
		len(v.missingIndexes()) > 0, v.liveOn,
		v.searchSt.active && v.searchEligibleTab(),
		v.plan != nil && v.activeTab() != TabXML, v.activeTab() == TabSummary,
	} {
		if show {
			rows++
		}
	}
	v.tabs.Layout.ExtraRows = rows
	v.tabs.SetBounds(v.rect.X, v.rect.Y, v.rect.W, v.rect.H)
	v.commandTools()
	extra := v.tabs.Rects().Extra
	y := extra.Y
	row := func(show bool) core.Rect {
		if !show || y >= extra.Bottom() || extra.W <= 0 {
			return core.Rect{}
		}
		r := core.Rect{X: extra.X, Y: y, W: extra.W, H: 1}
		y++
		return r
	}
	if v.plan != nil && len(v.plan.Statements) > 1 {
		v.stmtRect = row(true)
	} else {
		v.stmtRect = core.Rect{}
	}
	// The banner belongs to the statement on screen, so stepStatement re-runs
	// layout rather than leave a row reserved for one with no suggestion.
	banner := row(len(v.missingIndexes()) > 0)
	v.banner.SetBounds(banner.X, banner.Y, banner.W, banner.H)
	if v.liveOn {
		v.liveRect = row(true)
	} else {
		v.liveRect = core.Rect{}
	}
	v.findRect = row(v.searchSt.active && v.searchEligibleTab())
	v.findToolsRect = core.Rect{}
	if v.findRect.H > 0 && v.findRect.W >= 10 {
		countWidth := 0
		if v.findRect.W >= 40 {
			countWidth = min(24, v.findRect.W/3)
		}
		// The field's own label and brackets, not a copy of their width: the
		// tools must start after them and still end inside the row.
		chrome := v.find.Bounds().W - v.find.Width()
		free := v.findRect.W - chrome - countWidth
		// Tools take only what leaves the box two columns: one is the end
		// caret, so a single column would hide everything typed.
		toolsWidth := min(12, max(0, free-findMinBox-1))
		box := free
		if toolsWidth > 0 {
			box -= toolsWidth + 1
		}
		v.find.SetWidth(max(1, box))
		v.find.SetBounds(v.findRect.X, v.findRect.Y)
		if toolsWidth > 0 {
			v.findToolsRect = core.Rect{X: v.find.Bounds().Right() + 1, Y: v.findRect.Y, W: toolsWidth, H: 1}
		}
	}
	v.metricsRect = row(v.plan != nil && v.activeTab() != TabXML)
	v.summaryHeaderRect = row(v.activeTab() == TabSummary)
	if v.tabs.ActiveContent() == v.operators {
		v.operators.layout()
	}
	if v.findSelected && !v.findEligible() {
		v.findSelected = false
	}
	// Reveal a new plan/statement after its first usable layout, not when a
	// hosted page is hidden and shown again after the user deliberately panned.
	if v.selectionPending && v.operators.graphRect.W > 0 && v.operators.graphRect.H > 0 &&
		v.operators.surfaceRect.W > 0 && v.operators.surfaceRect.H > 0 {
		v.ensureTreeRowVisible()
		v.ensureTileVisible(v.selectedID)
		v.selectionPending = false
	}
	v.syncFocus()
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
	v.tabs.Focus(v.active && !v.findSelected)
	v.find.Focus(v.active && v.findSelected && v.findRect.H > 0)
}

// resetFocus clears Find selection and returns the operator page to Surface:
// plan install and clear, tab change and statement stepping.
func (v *PlanView) resetFocus() {
	v.findSelected = false
	v.operators.side = sideSurface
}

// setActiveTab switches tabs, if t differs from the current one.
func (v *PlanView) setActiveTab(t Tab) {
	if t < TabPlan || t > TabSummary {
		return
	}
	v.tabs.SetActiveIndex(int(t))
	v.tabs.FocusContent(true)
}

func (v *PlanView) onTabSelected(i int) {
	v.retireInput()
	v.resetFocus()
	if Tab(i) == TabSummary {
		v.refreshSummary(true)
	}
	v.layout()
	if v.OnStatus != nil {
		v.OnStatus(tabLabels[i] + " view selected")
	}
}

// stepStatement moves the statement selector by delta, wrapping around.
// A no-op for a plan with fewer than two statements.
func (v *PlanView) stepStatement(delta int) {
	if v.plan == nil || len(v.plan.Statements) < 2 {
		return
	}
	v.retireInput()
	v.resetFocus()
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
