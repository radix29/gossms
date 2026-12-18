package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/charts"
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
	p.sel.Draw(s, p.selRect, nil, p.busy)
	p.acts.Draw(s, p.actRect, nil, p.busy)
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
	p.focusGroup.DrawOverlay(s)
}

// drawChart plots the report's rows in the order the loader produced them:
// tallest first for the five that rank, chronologically for Overall Resource
// Consumption, and most recently executed first for Tracked Queries, a pinned list
// rather than a ranking, so its bars are deliberately unsorted. Bars beyond the
// pane's height are dropped by BarChart itself.
func (p *QueryStorePanel) drawChart(s tcell.Screen) {
	panel := charts.Panel{Title: p.chartTitle(), Clear: true}
	if p.seriesMode {
		panel.Title = p.seriesTitle()
		// Pending, failed and empty histories show their note rather than an
		// empty axis that would imply the query did nothing.
		if p.series.empty() {
			panel.Message = p.seriesNote
		} else {
			panel.Plot = p.series.chart().DrawHit
		}
	} else {
		p.barBuf = p.res.bars(p.barBuf, theme.Active().ChartCyan)
		if len(p.barBuf) == 0 {
			panel.Message = "Nothing to plot for " + p.viewTitle()
		} else {
			panel.Content = (charts.BarChart{Bars: p.barBuf, ShowValues: true}).Draw
		}
	}
	panel.Draw(s, p.chartRect)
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
