package dashboard

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/core"
)

// The Waits canvas width and the space given to its metric groups.
const (
	WaitsCanvasW    = 150
	waitsHistoryH   = 14
	waitsBreakdownH = 12
	waitsHeaderH    = 1
)

// DrawWaits draws the Waits tab's chart pane; its two grids are the host's.
// Returned hits are the actual native plots, in canvas coordinates.
func DrawWaits(s tcell.Screen, r core.Rect, v WaitsView) []charts.PlotHit {
	return waitsSections(v).Draw(s, r)
}

// WaitsHeight is the chart pane's canvas height.
func WaitsHeight(v WaitsView) int { return waitsSections(v).Height() }

func waitsSections(v WaitsView) containers.ChartSections {
	stacked := func(series []charts.Series) func(tcell.Screen, core.Rect) charts.PlotHit {
		return charts.StackedHistoryChart{
			Series: series, TimeLabel: v.Header.SampleTime, Interval: v.Interval, LegendRows: 2,
		}.DrawHit
	}
	return containers.ChartSections{
		Header: headerBar(v.Header), HeaderRows: waitsHeaderH,
		Sections: []containers.ChartSection{
			{
				Title: "WAIT TIME", BodyRows: waitsHistoryH, KPIs: v.TimeKPIs,
				Panels: []charts.Panel{
					{Title: "WAITS BY CATEGORY (ms/sec)", Plot: stacked(v.Categories)},
					{Title: "TOP WAIT TYPES (ms/sec)", Plot: stacked(v.TopTypes)},
				},
			},
			{
				Title: "CPU OR RESOURCE?", BodyRows: waitsBreakdownH, KPIs: v.SplitKPIs,
				Panels: []charts.Panel{
					{
						Title: "RESOURCE / SIGNAL BY CATEGORY (ms/sec, now)", Legend: v.SplitLegend,
						Content: (charts.BarChart{Bars: v.Split.Bars, Scale: v.Split.Scale, ShowValues: true}).Draw,
					},
					{Title: "SIGNAL WAIT % (time queued for CPU)", Plot: (charts.HistoryChart{
						Series: v.Signal, Scale: cpuPercentScale, TimeLabel: v.Header.SampleTime, Interval: v.Interval,
					}).DrawHit},
				},
			},
		},
	}
}
