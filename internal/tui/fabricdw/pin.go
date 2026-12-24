package fabricdw

import (
	"slices"
	"strings"
	"time"

	"github.com/gdamore/tcell/v3"
	fabricdata "github.com/radix29/gossms/internal/fabricdw"
	"github.com/radix29/gossms/internal/slicex"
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
		return slicex.Map(s.Times, func(at time.Time) string { return BucketTime(at, s.Window.Interval) })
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
	if s == nil || index < 0 || index >= len(indices) || indices[index] < 0 {
		return ""
	}
	if pool := f.poolChart(chart); pool != nil {
		if indices[index] < len(pool.Times) {
			return pool.Times[indices[index]].UTC().Format(time.RFC3339Nano)
		}
		return ""
	}
	if indices[index] >= len(s.Times) {
		return ""
	}
	return BucketTime(s.Times[indices[index]], s.Window.Interval)
}

func (f *State) PoolColumnTime(chart string, column int) time.Time {
	pool, indices := f.poolChart(chart), f.Buckets[chart]
	if pool == nil || len(f.Snapshot.Times) == 0 || column < 0 ||
		column >= len(indices) || indices[column] < 0 {
		return time.Time{}
	}
	end, _ := f.TimeAxis(len(indices))
	at := FabricColumnTime(f.Snapshot.Times[0], end, column, len(indices))
	// A short peak may end before the pixel does; pin its actual event period.
	if next := indices[column] + 1; next < len(pool.Times) && !at.Before(pool.Times[next]) {
		at = pool.Times[next].Add(-time.Nanosecond)
	}
	return at
}

func (f *State) poolChart(chart string) *fabricdata.FabricPool {
	if f.Snapshot == nil {
		return nil
	}
	name, pool := strings.CutSuffix(chart, " Pool Usage (%)")
	if !pool {
		name, pool = strings.CutSuffix(chart, " Pool Vnodes Used")
	}
	if pool {
		for i := range f.Snapshot.Pools {
			if f.Snapshot.Pools[i].Name == name {
				return &f.Snapshot.Pools[i]
			}
		}
	}
	return nil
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
	if event, err := time.Parse(time.RFC3339Nano, at); err == nil {
		return event.UTC().Format("01-06 15:04:05") + " (UTC)"
	}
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
		if interval <= 0 || end.Before(f.PinTime) ||
			(len(f.Snapshot.Times) > 0 && f.PinTime.Before(f.Snapshot.Times[0])) {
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
	if pool := f.poolChart(p.Chart); pool != nil {
		i := slices.IndexFunc(pool.Times, func(at time.Time) bool {
			return at.UTC().Format(time.RFC3339Nano) == p.Time
		})
		if i < 0 {
			return
		}
		until, _ := f.TimeAxis(1)
		if i+1 < len(pool.Times) {
			until = pool.Times[i+1]
		}
		p.Caption = pool.Times[i].Local().Format("02 Jan 15:04")
		for _, row := range []charts.ReadoutRow{
			{Label: "Reported UTC", Value: pool.Times[i].UTC().Format(time.RFC3339Nano)},
			{Label: "Held until UTC", Value: until.UTC().Format(time.RFC3339Nano)},
			{Label: "Vnodes used", Value: fabricdata.FormatPoolNumber(pool.Used[i])},
			{Label: "Vnodes available", Value: fabricdata.FormatPoolNumber(pool.Available[i])},
			{Label: "Usage (%)", Value: fabricdata.FormatPoolNumber(pool.Usage[i])},
			{Label: "Pool scope", Value: "Workspace; all warehouses and SQL endpoints"},
			{Label: "Interpretation", Value: "Reported interval maximum held until the next event; not live CPU"},
			{Label: "Query Insights lag", Value: "Latest 15 min excluded; later arrivals possible"},
		} {
			row.Color = theme.Active().TextDim
			p.Rows = append(p.Rows, row)
		}
		if pool.CacheVnodes[i] {
			p.Rows = append(p.Rows, charts.ReadoutRow{Label: "Cache-warm vnodes", Value: "Included; not pure active-query work", Color: theme.Active().TextDim})
		}
		return
	}
	i := f.sourceIndex(p.Time)
	if i < 0 {
		return
	}
	p.Caption = s.Times[i].Local().Format("02 Jan 15:04")
	if i >= len(s.Details) {
		return
	}
	group := ""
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
	if event, err := time.Parse(time.RFC3339Nano, pin.Time); err == nil {
		p.Time = event.Local().Format("15:04")
	} else if i := f.sourceIndex(pin.Time); i >= 0 {
		p.Time = f.Snapshot.Times[i].Local().Format("15:04")
	}
	for _, hit := range hits {
		if hit.Title == p.Chart {
			p.Rows = slices.Clone(p.Rows[:len(hit.Series)])
			for i := range p.Rows {
				value := hit.Value(hit.Series[i], hit.Bucket(p.Col))
				if f.poolChart(p.Chart) != nil {
					p.Rows[i].Value = fabricdata.FormatPoolNumber(value)
				} else {
					p.Rows[i].Value = fabricdata.FormatFabricNumber(value)
				}
			}
			break
		}
	}
	p.Rows = append([]charts.ReadoutRow{{Label: f.UTCSourceTime(pin.Time), Color: theme.Active().TooltipFg}}, p.Rows...)
	p.DrawFitted(s, c, viewport, charts.ReadoutRow{Label: "Press D for details", Color: theme.Active().TextDim})
}
