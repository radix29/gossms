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
const FabricHeaderHeight = 2

// FabricView supplies Query Insights history to the shared charts.
type FabricView struct {
	Header                    dashboard.Header
	HeaderRight               int // second-row space reserved by the host's controls
	Database, Capacity        string
	PoolStatus, RequestStatus string
	Interval                  time.Duration
	Times                     []time.Time
	Pools                     []FabricPoolView
	PoolKPIs                  []charts.KPI
	CPU, IO, Cache            []charts.Series
	MinGutter                 int
	WarehouseActivity         bool
}

type FabricPoolView struct {
	Name   string
	Times  []time.Time
	Series []charts.Series
	Used   []charts.Series
}

type fabricChart struct {
	title string
	chart charts.StackedHistoryChart
	times []time.Time
}

func FabricCanvasHeight(pools int, warehouse bool) int {
	if warehouse {
		return 2 + 3*fabricChartHeight
	}
	return 2 + 2*max(pools, 1)*fabricChartHeight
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
	add := func(title string, series []charts.Series, percent bool, times []time.Time) {
		c := charts.StackedHistoryChart{Series: series, Interval: interval, TimeLabel: label, AgeUnit: unit, YLevels: 6}
		if percent {
			c.Scale = charts.Scale{Min: 0, Max: 100}
			if !v.WarehouseActivity {
				for _, s := range series {
					for _, value := range s.Values {
						if value > c.Scale.Max {
							c.Scale = charts.AutoScale(value)
						}
					}
				}
			}
		}
		out = append(out, fabricChart{title: title, chart: c, times: times})
	}
	if v.WarehouseActivity {
		add("CPU Allocation (est. CPU-s/s)", v.CPU, false, nil)
		add("Data Read (MB)", v.IO, false, nil)
		add("Memory Cache Hit (% scan MB)", v.Cache, true, nil)
	} else {
		for _, p := range v.Pools {
			add(p.Name+" Pool Usage (%)", p.Series, true, p.Times)
			add(p.Name+" Pool Vnodes Used", p.Used, false, p.Times)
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

// FabricColumnTime is the instant just before a display column's right edge.
func FabricColumnTime(from, to time.Time, column, columns int) time.Time {
	if columns <= 0 || column < 0 || column >= columns || !to.After(from) {
		return time.Time{}
	}
	span := to.Sub(from)
	n, i := time.Duration(columns), time.Duration(column+1)
	// Preserve exact boundaries without overflowing span * (column+1).
	remainder := span % n * i
	offset := span/n*i + remainder/n
	if remainder%n == 0 {
		offset -= time.Nanosecond
	}
	return from.Add(offset)
}

func DrawFabricHeader(s tcell.Screen, r core.Rect, v FabricView, headerStyle ...tcell.Style) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	clip := core.NewClipScreen(s)
	clip.SetClip(r)
	s = clip
	header := v.Header
	status := header.Status
	style := theme.StyleTabGroupBar()
	valueStyle := style.Foreground(theme.StyleChartSection().GetForeground()).Bold(true)
	core.FillRect(s, r, ' ', style)
	dashboard.DrawMonitorHeader(s, r, header, headerStyle...)
	textWidth := max(r.W-2-v.HeaderRight, 0)
	if status != "" {
		row := core.Rect{X: r.X, Y: r.Y + min(r.H-1, FabricHeaderHeight-1), W: r.W, H: 1}
		statusStyle := style.Bold(true)
		if row.Y == r.Y && len(headerStyle) > 0 {
			style = headerStyle[0]
			statusStyle = style
		}
		core.FillRect(s, row, ' ', style)
		core.DrawTextClipped(s, row.X+1, row.Y, textWidth, statusStyle, status)
	} else {
		period := "N/A"
		if len(v.Times) > 0 {
			from := v.Times[0]
			to := v.Times[len(v.Times)-1].Add(v.Interval)
			period = fmt.Sprintf("%s - %s", from.Format("02 Jan 15:04 -07:00"), to.Format("02 Jan 15:04 -07:00"))
		}
		const periodLabel = "Period: "
		core.DrawTextClipped(s, r.X+1, r.Y+1, textWidth, style, periodLabel)
		core.DrawTextClipped(s, r.X+1+core.DisplayWidth(periodLabel), r.Y+1,
			max(textWidth-core.DisplayWidth(periodLabel), 0), valueStyle, period)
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
	if status != "" {
		core.DrawTextClipped(s, r.X+1, y, max(r.W-2, 0), style, status)
		y++
	}
	title := "Pool capacity: " + v.Capacity
	kpis := v.PoolKPIs
	if v.WarehouseActivity {
		title = "Warehouse: " + v.Database
		kpis = nil
	}
	charts.DrawSectionBar(s, core.Rect{X: r.X, Y: y, W: r.W, H: 1}, title, kpis)
	y++
	for _, c := range all {
		var indices []int
		count := len(v.Times)
		if v.WarehouseActivity {
			indices = fabricDisplayBuckets(c.chart.Series, count, columns)
		} else {
			from, to := time.Time{}, time.Time{}
			if len(v.Times) > 0 {
				from, to = v.Times[0], v.Times[len(v.Times)-1].Add(v.Interval)
			}
			indices = fabricStepColumns(c.chart.Series, c.times, from, to, columns)
			count = len(c.times)
		}
		series := fabricDisplaySeries(c.chart.Series, count, indices)
		c.chart.Series = series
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

// Rasterize event periods, preserving the largest original state that overlaps
// each display column so short activity cannot fall between sample instants.
func fabricStepColumns(series []charts.Series, times []time.Time, from, to time.Time, columns int) []int {
	if columns <= 0 {
		return nil
	}
	out := make([]int, columns)
	active := -1
	span, n := to.Sub(from), time.Duration(columns)
	for col := range out {
		out[col] = -1
		if !to.After(from) {
			continue
		}
		i := time.Duration(col)
		left := from.Add(span/n*i + span%n*i/n)
		right := FabricColumnTime(from, to, col, columns).Add(time.Nanosecond)
		for active+1 < len(times) && !times[active+1].After(left) {
			active++
		}
		first, end := max(active, 0), active+1
		for end < len(times) && times[end].Before(right) {
			end++
		}
		if end > first {
			out[col] = fabricPeakIndex(series, len(times), first, end)
		}
	}
	return out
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
		out[col] = fabricPeakIndex(series, buckets, first, end)
	}
	return out
}

func fabricPeakIndex(series []charts.Series, buckets, first, end int) int {
	index, peak := first, math.Inf(-1)
	for i := first; i < end; i++ {
		total, valid := 0.0, false
		for _, s := range series {
			if value := s.AtBucket(i, buckets); !math.IsNaN(value) && !math.IsInf(value, 0) {
				total += value
				valid = true
			}
		}
		if valid && total > peak {
			index, peak = i, total
		}
	}
	return index
}

func fabricDisplaySeries(series []charts.Series, buckets int, indices []int) []charts.Series {
	if buckets == 0 {
		return series
	}
	out := slices.Clone(series)
	for i, s := range series {
		out[i].Values = make([]float64, len(indices))
		for col, bucket := range indices {
			if bucket < 0 {
				out[i].Values[col] = math.NaN()
			} else {
				out[i].Values[col] = s.AtBucket(bucket, buckets)
			}
		}
	}
	return out
}
