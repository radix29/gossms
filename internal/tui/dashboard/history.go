package dashboard

import (
	"cmp"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/core"
)

// Fixed scales for the History panels with a known range: percentages. Every
// other panel auto-scales, since data varies by orders of magnitude between
// servers. That includes I/O latency: a fixed range drew sub-millisecond storage
// flat and clipped spikes. The cost is that one spike compresses the rest until
// it leaves history; the Sample latency bars keep a fixed reference scale.
var (
	cacheRatioScale = charts.Scale{Min: 0, Max: 100}
	cpuPercentScale = charts.Scale{Min: 0, Max: 100}
)

// DrawHistory renders the History dashboard into r, top to bottom: activity,
// waits, memory, database I/O. Each section is a title bar plus a row of panels;
// waits is full width since wait patterns need horizontal history.
//
// Native ChartSections owns stacking, clipping and narrow-panel selection.
// Returned hits describe the actual plots in canvas coordinates.
func DrawHistory(s tcell.Screen, r core.Rect, v HistoryView) []charts.PlotHit {
	return historySections(v).Draw(s, r)
}

// linePlot draws series as lines, auto-scaled.
func linePlot(h Header, interval time.Duration, series []charts.Series) func(tcell.Screen, core.Rect) charts.PlotHit {
	return charts.HistoryChart{Series: series, TimeLabel: h.SampleTime, Interval: interval}.DrawHit
}

// stackedPlot is linePlot for series that add up to a total.
func stackedPlot(h Header, interval time.Duration, series []charts.Series) func(tcell.Screen, core.Rect) charts.PlotHit {
	return charts.StackedHistoryChart{Series: series, TimeLabel: h.SampleTime, Interval: interval}.DrawHit
}

func historySections(v HistoryView) containers.ChartSections {
	file := cmp.Or(v.File, "Total")
	return containers.ChartSections{
		Header: headerBar(v.Header), HeaderRows: historyHeaderH,
		Sections: []containers.ChartSection{
			{
				Title: "SQL SERVER ACTIVITY", BodyRows: historyBodyH, KPIs: v.ActivityKPIs,
				Panels: []charts.Panel{
					{Title: "SQL SERVER ACTIVITY", Plot: stackedPlot(v.Header, v.Interval, v.Activity)},
					{Title: "Index searches / Forwarded recs", Plot: stackedPlot(v.Header, v.Interval, v.Lookups)},
					{Title: "BACKUP THROUGHPUT", Plot: linePlot(v.Header, v.Interval, v.Backup)},
				},
			},
			{
				Title: "SQL SERVER WAITS", BodyRows: historyBodyH, KPIs: v.WaitsKPIs, NarrowPanel: 1,
				Panels: []charts.Panel{
					// CPU parts share one fixed percentage scale; waits wins at narrow widths.
					{Title: "CPU usage", Plot: (charts.StackedHistoryChart{
						Series: v.CPU, Scale: cpuPercentScale,
						TimeLabel: v.Header.SampleTime, Interval: v.Interval, LegendRows: 1,
					}).DrawHit},
					{Title: "SQL SERVER WAITS", Plot: (charts.StackedHistoryChart{
						Series: v.Waits, TimeLabel: v.Header.SampleTime, Interval: v.Interval, LegendRows: 1,
					}).DrawHit},
				},
			},
			{
				Title: "SQL SERVER MEMORY", BodyRows: historyBodyH, KPIs: v.MemoryKPIs,
				Panels: []charts.Panel{
					// Memory readings and cache ratios overlap: stacking would add unrelated totals.
					{Title: "SQL SERVER MEMORY", Plot: linePlot(v.Header, v.Interval, v.Memory)},
					{Title: "CACHE HIT RATIOS / PLE", Plot: (charts.HistoryChart{
						Series: v.CacheRatios, Scale: cacheRatioScale,
						TimeLabel: v.Header.SampleTime, Interval: v.Interval,
					}).DrawHit},
					{Title: "PAGES READ / WRITE", Plot: linePlot(v.Header, v.Interval, v.Pages)},
				},
			},
			{
				Title: "DATABASE IO", BodyRows: historyBodyH, KPIs: []charts.KPI{kpi("File", file)},
				Panels: []charts.Panel{
					{Title: "DATABASE IO", Plot: linePlot(v.Header, v.Interval, v.DatabaseIO)},
					{Title: "LOG FLUSHES", Plot: linePlot(v.Header, v.Interval, v.LogFlushes)},
					{Title: "CHECKPOINTS / LAZY WRITES", Plot: linePlot(v.Header, v.Interval, v.Checkpoints)},
				},
			},
		},
	}
}
