package fabricdw

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/tui/dashboard"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

const fabricChartHeight = 9
const FabricHeaderHeight = 3

// FabricView supplies unchanged charts with Query Insights buckets in display time.
type FabricView struct {
	Header                    dashboard.Header
	Database                  string
	PoolStatus, RequestStatus string
	Interval                  time.Duration
	Times                     []time.Time
	Pools                     []FabricPoolView
	CPU, IO, Cache            []charts.Series
	MinGutter                 int
	WarehouseActivity         bool
}

type FabricPoolView struct {
	Name   string
	Series []charts.Series
}

type fabricChart struct {
	title string
	chart charts.StackedHistoryChart
}

func FabricCanvasHeight(pools int, warehouse bool) int {
	if warehouse {
		return 1 + 3*fabricChartHeight
	}
	return 1 + max(pools, 1)*fabricChartHeight
}

func (v FabricView) charts() []fabricChart {
	label := ""
	interval := v.Interval
	unit := time.Minute
	if len(v.Times) > 0 {
		label = v.Times[len(v.Times)-1].Add(v.Interval).Format("15:04")
	} else {
		interval = 0
	}
	switch span := time.Duration(len(v.Times)) * v.Interval; {
	case span > 24*time.Hour:
		unit = 24 * time.Hour
	case span > time.Hour:
		unit = time.Hour
	}
	var out []fabricChart
	add := func(title string, series []charts.Series, percent bool) {
		c := charts.StackedHistoryChart{Series: series, Interval: interval, TimeLabel: label, AgeUnit: unit}
		if percent {
			c.Scale = charts.Scale{Min: 0, Max: 100}
		}
		out = append(out, fabricChart{title, c})
	}
	if v.WarehouseActivity {
		add("CPU Allocation (est. CPU-s/s)", v.CPU, false)
		add("Data Read (MB)", v.IO, false)
		add("Memory Cache Hit (% scan MB)", v.Cache, true)
	} else {
		for _, p := range v.Pools {
			add(p.Name+" Pool Usage (%)", p.Series, true)
		}
	}
	return out
}

// FabricColumns measures the common plot capacity, not the outer panel width.
func FabricColumns(width int, v FabricView) int {
	if width < 12 {
		return 0
	}
	inner := core.Rect{W: width - 2, H: fabricChartHeight - charts.PanelTitleHeight}
	gutter := v.MinGutter
	for _, c := range v.charts() {
		gutter = max(gutter, c.chart.Plot(inner).X)
	}
	return max(inner.W-gutter, 0)
}

// FabricColumnInterval covers the full history when columns expand or fit buckets.
func FabricColumnInterval(interval time.Duration, buckets, columns int) time.Duration {
	if interval <= 0 || buckets <= 0 || columns <= 0 {
		return 0
	}
	return interval * time.Duration(buckets) / time.Duration(columns)
}

func DrawFabricHeader(s tcell.Screen, r core.Rect, v FabricView) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	clip := core.NewClipScreen(s)
	clip.SetClip(r)
	s = clip
	header := v.Header
	status := header.Status
	style := theme.StyleChartSectionText()
	valueStyle := theme.StyleChartSection().Bold(true)
	core.FillRect(s, r, ' ', style)
	dashboard.DrawMonitorHeader(s, r, header)
	const warehouseLabel = "Warehouse: "
	const note = "(local; latest 15 min excluded)"
	warehouseWidth := max(r.W-2, 0)
	if available := warehouseWidth - core.DisplayWidth(note) - 1; available > core.DisplayWidth(warehouseLabel) {
		warehouseWidth = available
		core.DrawTextRight(s, r.X+1, r.Y+1, max(r.W-2, 0), style, note)
	}
	core.DrawTextClipped(s, r.X+1, r.Y+1, warehouseWidth, style, warehouseLabel)
	core.DrawTextClipped(s, r.X+1+core.DisplayWidth(warehouseLabel), r.Y+1,
		max(warehouseWidth-core.DisplayWidth(warehouseLabel), 0), valueStyle, v.Database)
	if status != "" {
		row := core.Rect{X: r.X, Y: r.Y + min(r.H-1, FabricHeaderHeight-1), W: r.W, H: 1}
		core.FillRect(s, row, ' ', style)
		core.DrawTextClipped(s, row.X+1, row.Y, max(row.W-2, 0), style.Bold(true), status)
	} else {
		period := "N/A"
		if len(v.Times) > 0 {
			from := v.Times[0]
			to := v.Times[len(v.Times)-1].Add(v.Interval)
			period = fmt.Sprintf("%s - %s", from.Format("02 Jan 15:04 -07:00"), to.Format("02 Jan 15:04 -07:00"))
		}
		const periodLabel = "Period: "
		core.DrawTextClipped(s, r.X+1, r.Y+2, max(r.W-2, 0), style, periodLabel)
		core.DrawTextClipped(s, r.X+1+core.DisplayWidth(periodLabel), r.Y+2,
			max(r.W-2-core.DisplayWidth(periodLabel), 0), valueStyle, period)
	}
}

func DrawFabric(s tcell.Screen, r core.Rect, v FabricView) ([]charts.PlotHit, map[string][]int) {
	if r.W <= 0 || r.H <= 0 {
		return nil, nil
	}
	clip := core.NewClipScreen(s)
	clip.SetClip(r)
	s = clip
	style := theme.StylePanel()
	columns := FabricColumns(r.W, v)
	plotX := r.Right() - 1 - columns
	all := v.charts()
	var hits []charts.PlotHit
	buckets := make(map[string][]int)
	y := r.Y
	status := v.PoolStatus
	if v.WarehouseActivity {
		status = v.RequestStatus
	}
	core.DrawTextClipped(s, r.X+1, y, max(r.W-2, 0), style, status)
	y++
	for _, c := range all {
		indices := fabricDisplayBuckets(c.chart.Series, len(v.Times), columns)
		series := fabricDisplaySeries(c.chart.Series, len(v.Times), indices)
		c.chart.Series = fabricStackSeries(series)
		panel := core.Rect{X: r.X, Y: y, W: r.W, H: fabricChartHeight}
		inner := charts.DrawPanelTitle(s, panel, c.title)
		if columns > 0 {
			c.chart.Interval = FabricColumnInterval(v.Interval, len(v.Times), columns)
			plot := c.chart.Plot(inner)
			// Insets align real plots despite independently formatted Y axes.
			gutter := plot.X - inner.X
			inner.X = plotX - gutter
			inner.W = columns + gutter
			plot, timeRow := c.chart.DrawFrame(s, inner)
			if plot.W > 0 && plot.H > 0 && len(series) > 0 {
				hits = append(hits, charts.PlotHit{Title: c.title, Plot: plot, TimeRow: timeRow, Series: series})
			}
			buckets[c.title] = indices
		}
		y += fabricChartHeight
	}
	return hits, buckets
}

// Select one complete source observation per column. Independent series maxima
// would invent stacked CPU/IO peaks that never occurred together.
func fabricDisplayBuckets(series []charts.Series, buckets, columns int) []int {
	if buckets <= 0 || columns <= 0 {
		return nil
	}
	out := make([]int, columns)
	for col := range out {
		first, end := col*buckets/columns, (col+1)*buckets/columns
		out[col] = first
		peak := math.Inf(-1)
		for i := first; i < end; i++ {
			total, valid := 0.0, false
			for _, s := range series {
				if value := s.AtBucket(i, buckets); !math.IsNaN(value) && !math.IsInf(value, 0) {
					total += value
					valid = true
				}
			}
			if valid && total > peak {
				out[col], peak = i, total
			}
		}
	}
	return out
}

func fabricDisplaySeries(series []charts.Series, buckets int, indices []int) []charts.Series {
	if buckets == 0 {
		return series
	}
	out := slices.Clone(series)
	for i, s := range series {
		out[i].Values = make([]float64, len(indices))
		for col, bucket := range indices {
			out[i].Values[col] = s.AtBucket(bucket, buckets)
		}
	}
	return out
}

func fabricStackSeries(series []charts.Series) []charts.Series {
	if len(series) < 2 {
		return series
	}
	out := slices.Clone(series)
	for i, s := range series {
		out[i].Values = slices.Clone(s.Values)
		for j, v := range out[i].Values {
			// Missing contributions add no area; source and pin values stay NaN.
			if math.IsNaN(v) {
				out[i].Values[j] = 0
			}
		}
	}
	return out
}
