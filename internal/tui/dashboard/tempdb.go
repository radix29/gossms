package dashboard

import (
	"strconv"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/widgets"
)

// TempDB's minimum canvas dimensions and space assigned to its metric groups.
const (
	TempDBCanvasW   = 150
	TempDBCanvasH   = 68
	tempdbBodyH     = 14
	tempdbFilesH    = 8
	tempdbSessionsH = 12
	tempdbHeaderH   = 1
)

// Fixed widths keep the session readout stable between samples.
var sessionColumns = []widgets.PassiveColumn{
	{Title: "Session", Width: 9, Right: true},
	{Title: "Login", Width: 20},
	{Title: "Host", Width: 20},
	{Title: "Application", Width: 34},
	{Title: "User MB", Width: 11, Right: true},
	{Title: "Internal MB", Width: 13, Right: true},
	{Title: "Total MB", Width: 11, Right: true},
}

// DrawTempDB declares metric groups over native section, chart and table
// presentation. Returned hits are the actual native plots, in canvas coordinates.
func DrawTempDB(s tcell.Screen, r core.Rect, v TempDBView) []charts.PlotHit {
	return tempDBSections(v).Draw(s, r)
}

// TempDBHeight includes every displayed file, its advisory and session rows.
func TempDBHeight(v TempDBView) int {
	return tempDBSections(v).Height()
}

func tempDBSections(v TempDBView) containers.ChartSections {
	sessions := widgets.PassiveTable{
		Columns: sessionColumns, Rows: len(v.Sessions), PaddingX: 1,
		Empty: "No session is holding tempdb space.",
		Row: func(index int) []string {
			row := v.Sessions[index]
			return []string{row.Session, row.Login, row.Host, row.Application, row.UserMB, row.InternalMB, row.TotalMB}
		},
	}
	return containers.ChartSections{
		Header: headerBar(v.Header), HeaderRows: tempdbHeaderH,
		Sections: []containers.ChartSection{
			{
				Title: "TEMPDB SPACE", BodyRows: tempdbBodyH, KPIs: v.SpaceKPIs,
				Panels: []charts.Panel{{
					Title: "TEMPDB SPACE (MB)",
					Plot: (charts.StackedHistoryChart{
						Series: v.Space, TimeLabel: v.Header.SampleTime, Interval: v.Interval, LegendRows: 1,
					}).DrawHit,
				}},
			},
			{
				Title: "TEMPDB ACTIVITY", BodyRows: tempdbBodyH, KPIs: v.ActivityKPIs,
				Panels: []charts.Panel{
					{Title: "TEMP TABLES", Plot: (charts.HistoryChart{
						Series: v.TempTables, TimeLabel: v.Header.SampleTime, Interval: v.Interval,
					}).DrawHit},
					{Title: "VERSION STORE TRANSACTIONS", Plot: (charts.HistoryChart{
						Series: v.VersionTx, TimeLabel: v.Header.SampleTime, Interval: v.Interval,
					}).DrawHit},
					{Title: "VERSION GENERATION / CLEANUP KB/s", Plot: (charts.HistoryChart{
						Series: v.VersionRates, TimeLabel: v.Header.SampleTime, Interval: v.Interval,
					}).DrawHit},
				},
			},
			{
				Title: "TEMPDB OBJECTS", BodyRows: tempdbBodyH, KPIs: v.ObjectKPIs,
				Panels: []charts.Panel{
					{Title: "RESERVED SPACE BY OBJECT KIND (MB)", Plot: (charts.StackedHistoryChart{
						Series: v.ObjectSpace, TimeLabel: v.Header.SampleTime, Interval: v.Interval, LegendRows: 1,
					}).DrawHit},
					{
						Title: "OBJECT COUNT",
						Content: (charts.BarChart{
							Bars: v.ObjectCounts.Bars, Scale: v.ObjectCounts.Scale, ShowValues: true, LabelWidth: -1,
						}).Draw,
						Legend: charts.BarLegendItems(v.ObjectCounts.Bars),
					},
				},
			},
			{
				Title: "TEMPDB FILES", BodyRows: tempdbFilesH, KPIs: v.FileKPIs,
				Panels: []charts.Panel{{
					Title: "SIZE AND USED SPACE BY FILE (MB)", Warning: v.FileNote, ContentRows: len(v.Files.Bars),
					Content: (charts.BarChart{
						Bars: v.Files.Bars, Scale: v.Files.Scale, ShowValues: true,
					}).Draw,
				}},
			},
			{
				Title: "TEMPDB SESSION USAGE", BodyRows: tempdbSessionsH,
				KPIs: []charts.KPI{kpi("Sessions", strconv.Itoa(len(v.Sessions)))},
				// The passive table already has its own column heading.
				Panels: []charts.Panel{{Content: sessions.Draw}},
			},
		},
	}
}
