package dashboard

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/core"
)

// Fixed scales for the History panels. Most panels auto-scale since data varies
// by orders of magnitude between servers; these are meaningful only against a
// known range (a hit ratio is a percentage; a latency chart rescaling to its
// worst sample hides the difference between fast and slow servers).
var (
	cacheRatioScale = charts.Scale{Min: 0, Max: 100}
	cpuPercentScale = charts.Scale{Min: 0, Max: 100}
	latencyScale    = charts.Scale{Min: 0, Max: 250} // milliseconds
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

func historySections(v HistoryView) containers.ChartSections {
	file := v.File
	if file == "" {
		file = "Total"
	}
	return containers.ChartSections{
		Header: headerBar(v.Header), HeaderRows: historyHeaderH,
		Sections: []containers.ChartSection{
			{
				Title: "SQL SERVER ACTIVITY", BodyRows: historyBodyH, KPIs: v.ActivityKPIs,
				Panels: []charts.Panel{
					{Title: "SQL SERVER ACTIVITY", Plot: (charts.StackedHistoryChart{
						Series: v.Activity, TimeLabel: v.Header.SampleTime, Interval: v.Interval,
					}).DrawHit},
					{Title: "Index searches / Forwarded recs", Plot: (charts.StackedHistoryChart{
						Series: v.Lookups, TimeLabel: v.Header.SampleTime, Interval: v.Interval,
					}).DrawHit},
					{Title: "BACKUP THROUGHPUT", Plot: (charts.HistoryChart{
						Series: v.Backup, TimeLabel: v.Header.SampleTime, Interval: v.Interval,
					}).DrawHit},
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
					{Title: "SQL SERVER MEMORY", Plot: (charts.HistoryChart{
						Series: v.Memory, TimeLabel: v.Header.SampleTime, Interval: v.Interval,
					}).DrawHit},
					{Title: "CACHE HIT RATIOS / PLE", Plot: (charts.HistoryChart{
						Series: v.CacheRatios, Scale: cacheRatioScale,
						TimeLabel: v.Header.SampleTime, Interval: v.Interval,
					}).DrawHit},
					{Title: "PAGES READ / WRITE", Plot: (charts.HistoryChart{
						Series: v.Pages, TimeLabel: v.Header.SampleTime, Interval: v.Interval,
					}).DrawHit},
				},
			},
			{
				Title: "DATABASE IO", BodyRows: historyBodyH, KPIs: []charts.KPI{kpi("File", file)},
				Panels: []charts.Panel{
					{Title: "DATABASE IO", Plot: (charts.HistoryChart{
						Series: v.DatabaseIO, Scale: latencyScale,
						TimeLabel: v.Header.SampleTime, Interval: v.Interval,
					}).DrawHit},
					{Title: "LOG FLUSHES", Plot: (charts.HistoryChart{
						Series: v.LogFlushes, TimeLabel: v.Header.SampleTime, Interval: v.Interval,
					}).DrawHit},
					{Title: "CHECKPOINTS / LAZY WRITES", Plot: (charts.HistoryChart{
						Series: v.Checkpoints, TimeLabel: v.Header.SampleTime, Interval: v.Interval,
					}).DrawHit},
				},
			},
		},
	}
}
