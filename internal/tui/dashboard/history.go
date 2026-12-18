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
// r is normally HistoryCanvasW × HistoryCanvasH. A smaller rect loses the
// sections and panels that don't fit, which is why the caller scrolls a viewport
// rather than shrinking the rect. The returned hits give each chart's plot area
// and what it plotted, so a click maps to a sample; they are in r's coordinates,
// so a caller drawing off-screen must translate them as it does the pixels.
func DrawHistory(s tcell.Screen, r core.Rect, v HistoryView) []charts.PlotHit {
	if r.W <= 0 || r.H <= 0 {
		return nil
	}
	DrawHeader(s, core.Rect{X: r.X, Y: r.Y, W: r.W, H: historyHeaderH}, v.Header)

	hits := make([]charts.PlotHit, 0, 10)
	y := r.Y + historyHeaderH
	y = historyActivity(s, r, y, v, &hits)
	y = historyWaits(s, r, y, v, &hits)
	y = historyMemory(s, r, y, v, &hits)
	historyDatabaseIO(s, r, y, v, &hits)
	return hits
}

func historyActivity(s tcell.Screen, r core.Rect, y int, v HistoryView, hits *[]charts.PlotHit) int {
	body, next := containers.DrawChartSectionBody(s, r, y, historyBodyH, "SQL SERVER ACTIVITY", v.ActivityKPIs)
	cols := containers.SplitChartPanels(body, 3)

	*hits = append(*hits, (charts.Panel{Title: "SQL SERVER ACTIVITY", Plot: (charts.StackedHistoryChart{
		Series:    v.Activity,
		TimeLabel: v.Header.SampleTime,
		Interval:  v.Interval,
	}).DrawHit}).Draw(s, cols[0])...)

	if len(cols) > 1 {
		*hits = append(*hits, (charts.Panel{Title: "Index searches / Forwarded recs", Plot: (charts.StackedHistoryChart{
			Series:    v.Lookups,
			TimeLabel: v.Header.SampleTime,
			Interval:  v.Interval,
		}).DrawHit}).Draw(s, cols[1])...)
	}
	if len(cols) > 2 {
		*hits = append(*hits, (charts.Panel{Title: "BACKUP THROUGHPUT", Plot: (charts.HistoryChart{
			Series:    v.Backup,
			TimeLabel: v.Header.SampleTime,
			Interval:  v.Interval,
		}).DrawHit}).Draw(s, cols[2])...)
	}
	return next
}

func historyWaits(s tcell.Screen, r core.Rect, y int, v HistoryView, hits *[]charts.PlotHit) int {
	body, next := containers.DrawChartSectionBody(s, r, y, historyBodyH, "SQL SERVER WAITS", v.WaitsKPIs)
	cols := containers.SplitChartPanels(body, 2)

	// Stacked on a fixed 0-100: the parts are one machine's CPU split, so the
	// column is always full height and only the mix moves. Dropped when the
	// body is too narrow to split; waits is the section's namesake.
	waits := cols[0]
	if len(cols) > 1 {
		*hits = append(*hits, (charts.Panel{Title: "CPU usage", Plot: (charts.StackedHistoryChart{
			Series:     v.CPU,
			Scale:      cpuPercentScale,
			TimeLabel:  v.Header.SampleTime,
			Interval:   v.Interval,
			LegendRows: 1,
		}).DrawHit}).Draw(s, cols[0])...)
		waits = cols[1]
	}
	*hits = append(*hits, (charts.Panel{Title: "SQL SERVER WAITS", Plot: (charts.StackedHistoryChart{
		Series:     v.Waits,
		TimeLabel:  v.Header.SampleTime,
		Interval:   v.Interval,
		LegendRows: 1,
	}).DrawHit}).Draw(s, waits)...)
	return next
}

func historyMemory(s tcell.Screen, r core.Rect, y int, v HistoryView, hits *[]charts.PlotHit) int {
	body, next := containers.DrawChartSectionBody(s, r, y, historyBodyH, "SQL SERVER MEMORY", v.MemoryKPIs)
	cols := containers.SplitChartPanels(body, 3)

	// Overlaid, not stacked: total and target server memory, target being a
	// ceiling the total sits under; a combined height would mean nothing.
	*hits = append(*hits, (charts.Panel{Title: "SQL SERVER MEMORY", Plot: (charts.HistoryChart{
		Series:    v.Memory,
		TimeLabel: v.Header.SampleTime,
		Interval:  v.Interval,
	}).DrawHit}).Draw(s, cols[0])...)

	if len(cols) > 1 {
		// Overlaid, not stacked: two readings of one 0-100 scale; stacking draws
		// a 200% column pinned to the ceiling that hides both.
		*hits = append(*hits, (charts.Panel{Title: "CACHE HIT RATIOS / PLE", Plot: (charts.HistoryChart{
			Series:    v.CacheRatios,
			Scale:     cacheRatioScale,
			TimeLabel: v.Header.SampleTime,
			Interval:  v.Interval,
		}).DrawHit}).Draw(s, cols[1])...)
	}
	if len(cols) > 2 {
		*hits = append(*hits, (charts.Panel{Title: "PAGES READ / WRITE", Plot: (charts.HistoryChart{
			Series:    v.Pages,
			TimeLabel: v.Header.SampleTime,
			Interval:  v.Interval,
		}).DrawHit}).Draw(s, cols[2])...)
	}
	return next
}

func historyDatabaseIO(s tcell.Screen, r core.Rect, y int, v HistoryView, hits *[]charts.PlotHit) int {
	file := v.File
	if file == "" {
		file = "Total"
	}
	body, next := containers.DrawChartSectionBody(s, r, y, historyBodyH, "DATABASE IO", []charts.KPI{kpi("File", file)})
	cols := containers.SplitChartPanels(body, 3)

	*hits = append(*hits, (charts.Panel{Title: "DATABASE IO", Plot: (charts.HistoryChart{
		Series:    v.DatabaseIO,
		Scale:     latencyScale,
		TimeLabel: v.Header.SampleTime,
		Interval:  v.Interval,
	}).DrawHit}).Draw(s, cols[0])...)

	if len(cols) > 1 {
		*hits = append(*hits, (charts.Panel{Title: "LOG FLUSHES", Plot: (charts.HistoryChart{
			Series:    v.LogFlushes,
			TimeLabel: v.Header.SampleTime,
			Interval:  v.Interval,
		}).DrawHit}).Draw(s, cols[1])...)
	}
	if len(cols) > 2 {
		*hits = append(*hits, (charts.Panel{Title: "CHECKPOINTS / LAZY WRITES", Plot: (charts.HistoryChart{
			Series:    v.Checkpoints,
			TimeLabel: v.Header.SampleTime,
			Interval:  v.Interval,
		}).DrawHit}).Draw(s, cols[2])...)
	}
	return next
}
