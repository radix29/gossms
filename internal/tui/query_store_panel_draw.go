package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

// query_store_panel_draw.go renders the Query Store panel: the two toolbar
// rows, the chart, and the two grids on either side of the splitters.

// Draw renders the panel (Panel interface).
func (p *QueryStorePanel) Draw(s tcell.Screen) {
	p.DrawContent(s)
	p.DrawOverlay(s)
}

func (p *QueryStorePanel) DrawContent(s tcell.Screen) {
	// Every selector is labelled with what it points at, so labels change without a
	// resize, and a rect laid out for the old label would let the next button
	// overpaint its tail. Relaying out here is a few width measurements.
	p.refreshToolLabels()
	p.layoutToolRows()
	p.drawToolRow(s, p.selRect, &p.sel)
	p.drawToolRow(s, p.actRect, &p.acts)
	p.drawChart(s)
	p.chartSplit.Draw(s)
	p.planSplit.Draw(s)
	p.grid.Draw(s)
	p.plansGrid.Draw(s)
}

func (p *QueryStorePanel) DrawOverlay(s tcell.Screen) {
	// Last, over both grids: a cell's context menu or value popup is drawn outside the
	// grid's own rect, and without this a right-click's menu is invisible while still
	// eating every key until Escape.
	p.grid.DrawOverlay(s)
	p.plansGrid.DrawOverlay(s)
}

// drawToolRow paints one toolbar row, dimming each cell the panel would refuse a
// click on. The dimmed state and the refusal are the same predicate (the row's
// Disabled), so a cell that looks inert is. More is dimmed only while the whole
// row is; its items are gated one by one once the menu is open.
func (p *QueryStorePanel) drawToolRow(s tcell.Screen, r core.Rect, row *controls.ToolRow) {
	row.Draw(s, r, nil, p.busy)
}

// drawChart plots the report's rows in the order the loader produced them:
// tallest first for the five that rank, chronologically for Overall Resource
// Consumption, and most recently executed first for Tracked Queries, a pinned list
// rather than a ranking, so its bars are deliberately unsorted. Bars beyond the
// pane's height are dropped by BarChart itself.
func (p *QueryStorePanel) drawChart(s tcell.Screen) {
	r := p.chartRect
	if r.W <= 0 || r.H <= 0 {
		return
	}
	pal := theme.Active()
	core.FillRect(s, r, ' ', theme.StylePanel())
	if p.seriesMode {
		p.drawSeriesChart(s, r)
		return
	}
	p.barBuf = p.res.bars(p.barBuf, pal.ChartCyan)
	bars := p.barBuf
	if len(bars) == 0 {
		core.DrawTextClipped(s, r.X+1, r.Y, r.W-2, theme.StylePanel().Foreground(pal.TextDim),
			"Nothing to plot for "+p.viewTitle())
		return
	}
	// The value column is what the grid's own value column says, so a bar and its
	// row can be read against each other without converting units.
	core.DrawTextClipped(s, r.X+1, r.Y, r.W-2, theme.StyleChartAxis(), p.chartTitle())
	charts.BarChart{
		Bars:       bars,
		ShowValues: true,
	}.Draw(s, core.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 1})
}

// chartTitle names what the bars measure: the report, and the quantity the loader
// plotted (not always the value column, so it comes from the result, not the
// toolbar).
func (p *QueryStorePanel) chartTitle() string {
	if p.res.chartLabel == "" {
		return p.viewTitle()
	}
	return p.viewTitle() + " — " + p.res.chartLabel
}

// drawSeriesChart plots the selected query's per-plan history in place of the
// report's bars (query_store_series.go). A read still out, one that failed, and a
// query with no intervals in the window all draw their note here rather than an
// empty plot: an axis with no lines reads as "this query did nothing", which is
// one of the three.
func (p *QueryStorePanel) drawSeriesChart(s tcell.Screen, r core.Rect) {
	pal := theme.Active()
	core.DrawTextClipped(s, r.X+1, r.Y, r.W-2, theme.StyleChartAxis(), p.seriesTitle())
	if p.series.empty() {
		core.DrawTextClipped(s, r.X+1, r.Y+1, r.W-2, theme.StylePanel().Foreground(pal.TextDim), p.seriesNote)
		return
	}
	p.series.chart().Draw(s, core.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 1})
}
