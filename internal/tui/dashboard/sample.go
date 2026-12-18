package dashboard

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/core"
)

// DrawSample renders the Sample dashboard into r: History's four sections
// showing the current sample. Numbers better read as figures sit in the
// section bars as KPIs.
//
// r is normally a canvas of SampleCanvasW × SampleCanvasH. The returned hits
// are the panels a click resolves against: the memory composition bar, whose
// segments the legend has no room to give values for.
func DrawSample(s tcell.Screen, r core.Rect, v SampleView) []charts.PlotHit {
	if r.W <= 0 || r.H <= 0 {
		return nil
	}
	DrawHeader(s, core.Rect{X: r.X, Y: r.Y, W: r.W, H: sampleHeaderH}, v.Header)

	hits := make([]charts.PlotHit, 0, 1)
	y := r.Y + sampleHeaderH
	y = sampleActivity(s, r, y, v)
	y = sampleWaits(s, r, y, v)
	y = sampleMemory(s, r, y, v, &hits)
	sampleDatabaseIO(s, r, y, v)
	return hits
}

func sampleActivity(s tcell.Screen, r core.Rect, y int, v SampleView) int {
	body, next := containers.DrawChartSectionBody(s, r, y, sampleActivityBodyH, "SQL SERVER ACTIVITY", []charts.KPI{
		kpi("User Connections", v.UserConnections),
		kpi("Blocked Processes", v.BlockedProcesses),
	})
	cols := containers.SplitChartPanels(body, 3)

	(charts.Panel{Title: "SQL SERVER ACTIVITY", Content: (charts.BarChart{Bars: (v.Activity).Bars, Scale: (v.Activity).Scale, ShowValues: true, LabelWidth: -1}).Draw, Legend: charts.BarLegendItems((v.Activity).Bars)}).Draw(s, cols[0])
	if len(cols) > 1 {
		(charts.Panel{Title: "Index searches / Forwarded recs", Content: (charts.BarChart{Bars: (v.Lookups).Bars, Scale: (v.Lookups).Scale, ShowValues: true, LabelWidth: -1}).Draw, Legend: charts.BarLegendItems((v.Lookups).Bars)}).Draw(s, cols[1])
	}
	if len(cols) > 2 {
		(charts.Panel{Title: "BACKUP THROUGHPUT", Content: (charts.BarChart{Bars: (v.Backup).Bars, Scale: (v.Backup).Scale, ShowValues: true, LabelWidth: -1}).Draw, Legend: charts.BarLegendItems((v.Backup).Bars)}).Draw(s, cols[2])
	}
	return next
}

func sampleWaits(s tcell.Screen, r core.Rect, y int, v SampleView) int {
	body, next := containers.DrawChartSectionBody(s, r, y, sampleWaitsBodyH, "SQL SERVER WAITS", []charts.KPI{
		kpi("CPU % of Total Waits", v.CPUPctOfWaits),
	})
	// The load factor panel takes only the width its cores need, so waits
	// keeps the rest rather than being halved on a four-core box.
	waitsBody := body
	if w := loadFactorWidth(len(v.LoadFactor.Bars), body.W); w > 0 {
		lf := core.Rect{X: body.X, Y: body.Y, W: w, H: body.H}
		charts.VBarChart{Bars: v.LoadFactor.Bars, Scale: v.LoadFactor.Scale, ShowLabels: true}.
			Draw(s, charts.DrawPanelTitle(s, lf, "Load Factor"))
		waitsBody = core.Rect{X: lf.Right() + panelGutter, Y: body.Y,
			W: body.Right() - lf.Right() - panelGutter, H: body.H}
	}

	// One bar per wait category, split into resource and signal parts.
	plot := waitsBody
	if len(v.WaitLegend) > 0 && plot.H > 1 {
		plot.H--
		charts.DrawLegend(s, core.Rect{X: waitsBody.X + 1, Y: plot.Bottom(), W: waitsBody.W - 2, H: 1}, v.WaitLegend)
	}
	charts.VBarChart{Bars: v.Waits.Bars, Scale: v.Waits.Scale, ShowLabels: true}.Draw(s, core.Rect{
		X: plot.X + 1, Y: plot.Y, W: plot.W - 2, H: plot.H,
	})
	return next
}

// Load Factor panel geometry: one slot per core (a two-column bar, a gap and
// the cpu_id under it), plus panel padding and the Y-axis gutter.
const (
	loadFactorSlotW   = 4
	loadFactorChromeW = 7
)

// loadFactorWidth is how many columns the Load Factor panel gets in a body
// of width bodyW, or 0 when there are no cores or no room. It never takes more
// than half the section: waits is the section's namesake, and a 64-core server
// would otherwise push it off the canvas.
func loadFactorWidth(cores, bodyW int) int {
	if cores <= 0 || bodyW <= 0 {
		return 0
	}
	// Not held to minPanelW: deliberately narrow on a small box; widening it
	// would take room from waits for empty columns.
	w := min(loadFactorChromeW+cores*loadFactorSlotW, bodyW/2)
	if w < loadFactorChromeW+loadFactorSlotW {
		return 0
	}
	return w
}

func sampleMemory(s tcell.Screen, r core.Rect, y int, v SampleView, hits *[]charts.PlotHit) int {
	body, next := containers.DrawChartSectionBody(s, r, y, sampleBodyH, "SQL SERVER MEMORY", []charts.KPI{
		kpi("Page Life Expectancy", v.PageLifeExpectancy),
		kpi("Memory Grants Pending", v.MemoryGrantsPending),
	})
	cols := containers.SplitChartPanels(body, 3)

	// The composition bar is the centrepiece: several rows for legible
	// segments, with its own legend beneath.
	panel := charts.Panel{Title: "MEMORY COMPOSITION", Plot: (charts.StackedBar{
		Series:     v.Memory,
		Rows:       max(cols[0].H/3, 1),
		LegendRows: 2,
		ShowTotal:  true,
	}).DrawHit}
	*hits = append(*hits, panel.Draw(s, cols[0])...)

	if len(cols) > 1 {
		ratios := v.CacheRatios
		if ratios.Scale.IsZero() {
			ratios.Scale = cacheRatioScale
		}
		(charts.Panel{Title: "CACHE HIT RATIOS", Content: (charts.BarChart{Bars: (ratios).Bars, Scale: (ratios).Scale, ShowValues: true, LabelWidth: -1}).Draw, Legend: charts.BarLegendItems((ratios).Bars)}).Draw(s, cols[1])
	}
	if len(cols) > 2 {
		charts.VBarChart{Bars: v.Pages.Bars, Scale: v.Pages.Scale, ShowLabels: true}.
			Draw(s, charts.DrawPanelTitle(s, cols[2], "PAGES READ / WRITE"))
	}
	return next
}

func sampleDatabaseIO(s tcell.Screen, r core.Rect, y int, v SampleView) int {
	body, next := containers.DrawChartSectionBody(s, r, y, sampleBodyH, "DATABASE IO", []charts.KPI{
		kpi("Log Flushes", v.LogFlushes),
		kpi("Checkpoint Pages", v.CheckpointPages),
		kpi("Lazy Writes", v.LazyWrites),
	})
	charts.VBarChart{Bars: v.DatabaseIO.Bars, Scale: v.DatabaseIO.Scale, ShowLabels: true}.
		Draw(s, charts.DrawPanelTitle(s, body, "ms/Read and ms/Write by file"))
	return next
}
