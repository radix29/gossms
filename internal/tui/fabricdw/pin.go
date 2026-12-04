package fabricdw

import (
	"slices"
	"strings"
	"time"

	"github.com/gdamore/tcell/v3"
	fabricdata "github.com/radix29/gossms/internal/fabricdw"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

func BucketTime(at time.Time, interval time.Duration) string {
	return at.Local().Format("2006-01-02 15:04 -07:00") + " - " +
		at.Add(interval).Local().Format("2006-01-02 15:04 -07:00")
}

func (f *State) Times(chart string) []string {
	s := f.Snapshot
	if s == nil {
		return nil
	}
	indices := f.Buckets[chart]
	if len(indices) == 0 {
		out := make([]string, len(s.Times))
		for i, at := range s.Times {
			out[i] = BucketTime(at, s.Window.Interval)
		}
		return out
	}
	out := make([]string, len(indices))
	for i := range indices {
		out[i] = f.DisplayTime(chart, i)
	}
	return out
}

func (f *State) DisplayTime(chart string, index int) string {
	s := f.Snapshot
	indices := f.Buckets[chart]
	if s == nil || index < 0 || index >= len(indices) || indices[index] >= len(s.Times) {
		return ""
	}
	return BucketTime(s.Times[indices[index]], s.Window.Interval)
}

func (f *State) sourceIndex(at string) int {
	if f.Snapshot == nil {
		return -1
	}
	return slices.IndexFunc(f.Snapshot.Times, func(t time.Time) bool {
		return BucketTime(t, f.Snapshot.Window.Interval) == at
	})
}

func (f *State) UTCSourceTime(at string) string {
	if i := f.sourceIndex(at); i >= 0 {
		return f.Snapshot.Times[i].UTC().Format("01-06 15:04:05") + " (UTC)"
	}
	return "N/A (UTC)"
}

func (f *State) TimeAxis(columns int) (time.Time, time.Duration) {
	s := f.Snapshot
	if s == nil || len(s.Times) == 0 || s.Window.Interval <= 0 {
		return time.Time{}, 0
	}
	return s.Times[len(s.Times)-1].Add(s.Window.Interval),
		FabricColumnInterval(s.Window.Interval, len(s.Times), columns)
}

// Keep the clicked instant while the shared pin identifies its source bucket.
// Repeated columns and pixel rounding resolve to the nearest matching column.
func (f *State) PinIndex(pin *charts.Pin, hits []charts.PlotHit, at string, times []string) int {
	for _, hit := range hits {
		if hit.Title != pin.Chart {
			continue
		}
		end, interval := f.TimeAxis(hit.Plot.W)
		if interval <= 0 || end.Before(f.PinTime) {
			return -1
		}
		age := end.Sub(f.PinTime)
		col := hit.Plot.Right() - 1 - int((age+interval/2)/interval)
		col = min(max(col, hit.Plot.X), hit.Plot.Right()-1)
		best, distance := -1, hit.Plot.W
		for i, timestamp := range times {
			if timestamp != at {
				continue
			}
			x := hit.Column(i)
			if x < 0 {
				continue
			}
			if d := max(x-col, col-x); d < distance {
				best, distance = i, d
			}
		}
		return best
	}
	return -1
}

func (f *State) PinDetails(p *charts.Pin) {
	if p == nil || f.Snapshot == nil {
		return
	}
	s := f.Snapshot
	i := f.sourceIndex(p.Time)
	if i < 0 {
		return
	}
	p.Caption = s.Times[i].Local().Format("02 Jan 15:04")
	if i >= len(s.Details) {
		return
	}
	group := "pool:" + strings.TrimSuffix(p.Chart, " Pool Usage (%)")
	switch p.Chart {
	case "CPU Allocation (est. CPU-s/s)":
		group = "CPU"
	case "Data Read (MB)":
		group = "IO"
	case "Memory Cache Hit (% scan MB)":
		group = "Cache"
	}
	for _, d := range s.Details[i] {
		if d.Group == "" || d.Group == group {
			p.Rows = append(p.Rows, charts.ReadoutRow{Label: d.Label, Value: d.Value, Color: theme.Active().TextDim})
		}
	}
	p.Rows = append(p.Rows, charts.ReadoutRow{Label: "Query Insights lag", Value: "Latest 15 min excluded; later arrivals possible", Color: theme.Active().TextDim})
}

func (f *State) DrawPin(s tcell.Screen, c *core.Buffer, pin *charts.Pin, viewport *core.Viewport, hits []charts.PlotHit) {
	p := *pin
	if i := f.sourceIndex(pin.Time); i >= 0 {
		p.Time = f.Snapshot.Times[i].Local().Format("15:04")
	}
	for _, hit := range hits {
		if hit.Title == p.Chart {
			p.Rows = slices.Clone(p.Rows[:len(hit.Series)])
			for i := range p.Rows {
				p.Rows[i].Value = fabricdata.FormatFabricNumber(hit.Value(hit.Series[i], hit.Bucket(p.Col)))
			}
			break
		}
	}
	p.Rows = append([]charts.ReadoutRow{{Label: f.UTCSourceTime(pin.Time), Color: theme.Active().TooltipFg}}, p.Rows...)
	p.DrawFitted(s, c, viewport, charts.ReadoutRow{Label: "Press D for details", Color: theme.Active().TextDim})
}
