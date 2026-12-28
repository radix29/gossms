package tui

import (
	"fmt"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

// query_store_panel_toolbar.go is the panel's two tool rows: what each cell says,
// when it is disabled and why, and the menu each selector pops. The panel is in
// query_store_panel.go.

// Selector-row cell indexes, in buildTools' layout order.
// HandleKey runs the Refresh cell for F5.
const (
	qsToolReport = iota
	qsToolMetric
	qsToolStatistic
	qsToolWindow
	qsToolTop
	qsToolRefresh
)

// Action-row cell indexes. The two filters lead the row rather than sit with the
// other selectors: the selector row is already 130 columns wide with a long
// report title, and a cell that does not fit is not drawn, which took Refresh off
// the toolbar of every pane narrower than 150.
const (
	qsActMinExec = iota
	qsActRegression
	qsActForce
	qsActUnforce
	qsActShowPlan
	qsActScript
	qsActTrack
	qsActCompare
	qsActPlot
)

// qsIDRefresh is the Refresh cell's ID, which F5 and the status menu run.
const qsIDRefresh = "refresh"

// buildTools defines the two toolbar rows in the order the qsTool*/qsAct*
// constants name. refreshToolLabels rebuilds the selector labels every draw, since
// each shows what it points at.
func (p *QueryStorePanel) buildTools() {
	p.bindChoices()
	p.sel.Cells = []controls.ToolCell{
		{},
		{},
		{},
		{},
		{},
		{ID: qsIDRefresh, Label: "Refresh", Action: p.Refresh},
	}
	p.acts.Cells = []controls.ToolCell{
		{},
		{},
		{Label: "Force Plan", Action: func() { p.setPlanForced(true) }},
		{Label: "Unforce Plan", Action: func() { p.setPlanForced(false) }},
		{Label: "Show Plan", Action: p.showPlan},
		{Label: "Script", Action: p.scriptPlanForce},
		{Label: "Track Query", Action: p.toggleTracked},
		{Label: "Compare Plans", Action: p.comparePlans},
		{Label: "Plot History", Action: p.toggleSeriesMode},
	}
	for i := qsActForce; i <= qsActPlot; i++ {
		p.acts.Cells[i].LiveID = func() string { return p.actID(i) }
	}
	p.sel.Disabled, p.sel.Reason, p.sel.Status = p.selDisabled, p.selReason, p.setStatus
	p.acts.Disabled, p.acts.Reason, p.acts.Status = p.actDisabled, p.actReason, p.setStatus
	// The reasons are whole sentences naming what to do, and the selectors'
	// labels carry their value: "Metric: Duration: Query Store records..." reads
	// as nonsense.
	p.sel.ReasonOnly, p.acts.ReasonOnly = true, true
	p.refreshToolLabels()
}

// actID names action cell i's command and the query or plan it would act on now
// (ToolCell.LiveID). A report or plan read moves the selection without a click,
// so a cell painted, or a More item opened, for one query would otherwise act on
// the next. The two filters are not here: ChoiceSelector retires its own.
func (p *QueryStorePanel) actID(i int) string {
	switch i {
	case qsActTrack:
		id := p.selectedQueryID()
		return fmt.Sprintf("track:%d:%t", id, p.isTracked(id))
	case qsActPlot:
		if p.seriesMode {
			return "plot:report"
		}
		return fmt.Sprintf("plot:%d", p.selectedQueryID())
	}
	var queryID, planID int64
	forced := false
	if plan := p.selectedPlan(); plan != nil {
		queryID, planID, forced = plan.QueryID, plan.PlanID, plan.IsForced
	}
	switch i {
	case qsActScript:
		return fmt.Sprintf("script:%d:%d:%t", queryID, planID, forced)
	case qsActCompare:
		return fmt.Sprintf("compare:%d:%d:%d", p.cmpPlanID, queryID, planID)
	}
	return fmt.Sprintf("act%d:%d:%d", i, queryID, planID)
}

// refreshToolLabels updates the five selectors from the current selection.
func (p *QueryStorePanel) refreshToolLabels() {
	bounds := func() core.Rect { return p.rect }
	menu := p.app.contextMenu
	p.sel.Cells[qsToolReport] = p.choices.report.Button(&p.sel, qsToolReport, menu, bounds)
	p.sel.Cells[qsToolMetric] = p.choices.metric.Button(&p.sel, qsToolMetric, menu, bounds)
	p.sel.Cells[qsToolStatistic] = p.choices.statistic.Button(&p.sel, qsToolStatistic, menu, bounds)
	p.sel.Cells[qsToolWindow] = p.choices.window.Button(&p.sel, qsToolWindow, menu, bounds)
	p.sel.Cells[qsToolTop] = p.choices.top.Button(&p.sel, qsToolTop, menu, bounds)
	p.acts.Cells[qsActMinExec] = p.choices.minimum.Button(&p.acts, qsActMinExec, menu, bounds)
	p.acts.Cells[qsActRegression] = p.choices.regression.Button(&p.acts, qsActRegression, menu, bounds)
	// The action row's one stateful label. Refreshed every draw with the selectors
	// because it follows the report grid's cursor rather than a click: a button
	// reading "Track Query" over an already-tracked query would untrack it.
	p.acts.Cells[qsActTrack].Label = "Track Query"
	if p.isTracked(p.selectedQueryID()) {
		p.acts.Cells[qsActTrack].Label = "Untrack Query"
	}
	// Script scripts whichever of Force/Unforce applies to the selected plan, so the
	// label says which. Same reason as Track Query's label.
	p.acts.Cells[qsActScript].Label = "Script"
	if plan := p.selectedPlan(); plan != nil {
		if plan.IsForced {
			p.acts.Cells[qsActScript].Label = "Script Unforce"
		} else {
			p.acts.Cells[qsActScript].Label = "Script Force"
		}
	}
	// The chart mode toggle says what the press does, not what is on screen: "Plot
	// History" while the history is plotted would put the ranking back.
	p.acts.Cells[qsActPlot].Label = "Plot History"
	if p.seriesMode {
		p.acts.Cells[qsActPlot].Label = "Plot Report"
	}
	// Compare takes two presses, and the button says which one it is on.
	p.acts.Cells[qsActCompare].Label = "Compare Plans"
	if p.cmpPlanID != 0 {
		p.acts.Cells[qsActCompare].Label = fmt.Sprintf("Compare with %d", p.cmpPlanID)
	}
}

// qsMinExecLabel and qsRegressionLabel name one entry of each filter's table.
// Index 0 reads "off" rather than "0", which in a count-labelled selector would
// read as a floor that admits nothing.
func qsMinExecLabel(i int) string {
	if qsMinExecCounts[i] <= 0 {
		return "off"
	}
	return core.FormatThousands(qsMinExecCounts[i])
}

func qsRegressionLabel(i int) string {
	if qsRegressionPcts[i] <= 0 {
		return "off"
	}
	return fmt.Sprintf("≥%g%%", qsRegressionPcts[i])
}

// selDisabled reports whether selector cell i is inert now. The whole row is
// while a read or write is in flight; Metric and Top are also inert on a report
// whose query they do not reach, as are the two action-row filters.
func (p *QueryStorePanel) selDisabled(i int) bool {
	if p.busy {
		return true
	}
	switch i {
	case qsToolMetric:
		return !p.report().honours(qsFilterMetric)
	case qsToolTop:
		return !p.report().honours(qsFilterTop)
	}
	return false
}

// selReason is what to tell the user who clicks a dimmed selector. A disabled
// cell swallows its click, and doing so silently is what the context-gating rule
// exists to prevent.
func (p *QueryStorePanel) selReason(i int) string {
	switch {
	case p.busy:
		return "" // the whole row is grey while a read is out; that speaks for itself
	case i == qsToolMetric:
		return "Query Store records wait time and nothing else per category, so a metric does not apply to " +
			p.report().Title
	case i == qsToolTop && p.report().honours(qsFilterTracked):
		return "Tracked Queries shows every query you pinned, so there is no row cap to apply"
	case i == qsToolTop:
		return p.report().Title + " reports every interval in the window, so there is no row cap to apply"
	}
	return ""
}

// actDisabled reports whether action cell i is inert: the panel is busy, the
// action has no plan to act on, or the login may not force one.
//
// Asked on demand rather than latched into ToolCell.Disabled: the toolbar is built
// in NewQueryStorePanel, before the capability probe has necessarily run. Same as
// LogViewer.recycleDenied.
func (p *QueryStorePanel) actDisabled(i int) bool {
	if p.busy {
		return true
	}
	// The two filters are inert on a report whose query does not carry them; a
	// selector changing a number the next read ignores is the silent wrong-thing the
	// context-gating rule prevents.
	switch i {
	case qsActMinExec:
		return !p.report().honours(qsFilterExecs)
	case qsActRegression:
		return !p.report().honours(qsFilterRegression)
	}
	// Track acts on the report grid's query, not a plan: a tracked query with no plan
	// left in the window is the case the view exists to show, so requiring a plan
	// would refuse it.
	if i == qsActTrack {
		return p.selectedQueryID() == 0
	}
	// Plot acts on the report grid's query too, and only on the way in: the mode must
	// always be switchable off, including from a row that could not have turned it on
	// (an arrow key can leave the cursor on one).
	if i == qsActPlot {
		return !p.seriesMode && p.selectedQueryID() == 0
	}
	plan := p.selectedPlan()
	if plan == nil {
		return true
	}
	switch i {
	case qsActCompare:
		// Nothing to compare a plan with no XML against, as the mark or the second half.
		return plan.QueryPlanXML == ""
	case qsActForce:
		return plan.IsForced || p.forceDenied()
	case qsActUnforce:
		return !plan.IsForced || p.forceDenied()
	}
	// Script is deliberately not gated on forceDenied. It writes nothing (it opens the
	// statement in a query panel), and Object Explorer's whole "Script <Noun> as"
	// cascade is ungated for the same reason: reading the T-SQL a write would issue
	// is how someone without the permission asks for it. Gating it withheld the text
	// from exactly the login that needed to send it to a DBA.
	return false
}

// forceDenied reports whether the connected login may not force a plan.
// sp_query_store_force_plan is an ALTER-shaped write on the database, gated like
// every Database Properties page's writes.
func (p *QueryStorePanel) forceDenied() bool {
	return !gate.Allows(p.conn, p.dbName, gate.DatabaseWriteRights()...)
}

// actReason is what to tell the user who clicks a dimmed action cell; swallowing
// the click silently is what the context-gating rule exists to prevent.
func (p *QueryStorePanel) actReason(i int) string {
	switch {
	case p.busy:
		return "" // the whole row is grey while a read is out; that speaks for itself
	case i == qsActMinExec:
		return "An execution floor applies to the reports that rank queries, not to " + p.report().Title
	case i == qsActRegression:
		return "A regression threshold applies to Regressed Queries only"
	case i == qsActTrack:
		return "Select a query in the report above first"
	case i == qsActPlot:
		return "Select a query in the report above first — this row is not a query, so it has no history to plot"
	case p.selectedPlan() == nil:
		return "Select a plan in the plan pane first"
	case (i == qsActForce || i == qsActUnforce) && p.forceDenied():
		return gate.RequiresText(gate.DatabaseWriteRights()...)
	}
	switch i {
	case qsActForce:
		return "That plan is already forced"
	case qsActUnforce:
		return "That plan is not forced"
	case qsActCompare:
		return fmt.Sprintf("Query Store holds no plan XML for plan %d", p.selectedPlan().PlanID)
	}
	return ""
}

// availableMetrics is what this instance's Query Store can rank by. The panel
// asks gosmo rather than listing the enum, so a metric whose column the server
// lacks is never offered.
func (p *QueryStorePanel) availableMetrics() []gosmo.QSMetric {
	if d := p.database(); d != nil {
		if ms := d.QueryStore().Metrics(); len(ms) > 0 {
			return ms
		}
	}
	return []gosmo.QSMetric{gosmo.QSMetricDuration}
}

// database is the lightweight handle every read and write here goes through.
// DatabaseRef, not DatabaseByName: this needs no metadata, and a by-name read on
// every menu open would put a query behind every click.
func (p *QueryStorePanel) database() *gosmo.Database {
	if p.conn == nil || p.conn.Server == nil {
		return nil
	}
	return p.conn.Server.DatabaseRef(p.dbName)
}
