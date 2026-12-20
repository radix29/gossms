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
	return sampleSections(v).Draw(s, r)
}

func sampleSections(v SampleView) containers.ChartSections {
	loadFactor := charts.VBarChart{Bars: v.LoadFactor.Bars, Scale: v.LoadFactor.Scale, ShowLabels: true}
	preferred, minimum := loadFactor.PreferredPanelWidth()
	ratios := v.CacheRatios
	if ratios.Scale.IsZero() {
		ratios.Scale = cacheRatioScale
	}
	return containers.ChartSections{
		Header: headerBar(v.Header), HeaderRows: sampleHeaderH,
		Sections: []containers.ChartSection{
			{
				Title: "SQL SERVER ACTIVITY", BodyRows: sampleActivityBodyH,
				KPIs: []charts.KPI{kpi("User Connections", v.UserConnections), kpi("Blocked Processes", v.BlockedProcesses)},
				Panels: []charts.Panel{
					{Title: "SQL SERVER ACTIVITY", Content: (charts.BarChart{Bars: v.Activity.Bars, Scale: v.Activity.Scale, ShowValues: true, LabelWidth: -1}).Draw, Legend: charts.BarLegendItems(v.Activity.Bars)},
					{Title: "Index searches / Forwarded recs", Content: (charts.BarChart{Bars: v.Lookups.Bars, Scale: v.Lookups.Scale, ShowValues: true, LabelWidth: -1}).Draw, Legend: charts.BarLegendItems(v.Lookups.Bars)},
					{Title: "BACKUP THROUGHPUT", Content: (charts.BarChart{Bars: v.Backup.Bars, Scale: v.Backup.Scale, ShowValues: true, LabelWidth: -1}).Draw, Legend: charts.BarLegendItems(v.Backup.Bars)},
				},
			},
			{
				Title: "SQL SERVER WAITS", BodyRows: sampleWaitsBodyH,
				KPIs: []charts.KPI{kpi("CPU % of Total Waits", v.CPUPctOfWaits)},
				SidePanel: &containers.ChartSidePanel{
					Panel: charts.Panel{Title: "Load Factor", Content: loadFactor.Draw}, PreferredWidth: preferred, MinWidth: minimum,
				},
				Panels: []charts.Panel{
					{PaddingX: 1, Content: (charts.VBarChart{Bars: v.Waits.Bars, Scale: v.Waits.Scale, ShowLabels: true, Legend: v.WaitLegend}).Draw},
				},
			},
			{
				Title: "SQL SERVER MEMORY", BodyRows: sampleBodyH,
				KPIs: []charts.KPI{kpi("Page Life Expectancy", v.PageLifeExpectancy), kpi("Memory Grants Pending", v.MemoryGrantsPending)},
				Panels: []charts.Panel{
					(charts.StackedBar{Series: v.Memory, LegendRows: 2, ShowTotal: true}).Panel("MEMORY COMPOSITION", 3),
					{Title: "CACHE HIT RATIOS", Content: (charts.BarChart{Bars: ratios.Bars, Scale: ratios.Scale, ShowValues: true, LabelWidth: -1}).Draw, Legend: charts.BarLegendItems(ratios.Bars)},
					{Title: "PAGES READ / WRITE", Content: (charts.VBarChart{Bars: v.Pages.Bars, Scale: v.Pages.Scale, ShowLabels: true}).Draw},
				},
			},
			{
				Title: "DATABASE IO", BodyRows: sampleBodyH,
				KPIs: []charts.KPI{kpi("Log Flushes", v.LogFlushes), kpi("Checkpoint Pages", v.CheckpointPages), kpi("Lazy Writes", v.LazyWrites)},
				Panels: []charts.Panel{
					{Title: "ms/Read and ms/Write by file", Content: (charts.VBarChart{Bars: v.DatabaseIO.Bars, Scale: v.DatabaseIO.Scale, ShowLabels: true}).Draw},
				},
			},
		},
	}
}
