package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/tui/dashboard"
	"github.com/radix29/tuikit/charts"
)

// The Waits tab draws what the History tab plots: one collector, one rate and
// Pause. Each sample also brings what waits now, for the pane's second grid.

// waitTypeStat is one wait type over the stored samples: totals in ms and
// waits, and its newest rate.
type waitTypeStat struct {
	name              string
	ms, signal, waits float64
	now               float64
}

// waitTypeStats totals every wait type the store holds, most wait time first,
// and the seconds the samples cover. Rates are weighted by their interval: a
// sample taken after a pause covers more time than the others.
func waitTypeStats(samples []activity.Sample) (stats []*waitTypeStat, seconds float64) {
	byName := map[string]*waitTypeStat{}
	for i, s := range samples {
		sec := s.Interval.Seconds()
		seconds += sec
		for _, r := range s.WaitTypes {
			st := byName[r.Type]
			if st == nil {
				st = &waitTypeStat{name: r.Type}
				byName[r.Type] = st
				stats = append(stats, st)
			}
			st.ms += r.MsSec * sec
			st.signal += r.SignalMsSec * sec
			st.waits += r.WaitsSec * sec
			if i == len(samples)-1 {
				st.now = r.MsSec
			}
		}
	}
	slices.SortFunc(stats, func(a, b *waitTypeStat) int {
		return cmp.Or(cmp.Compare(b.ms, a.ms), cmp.Compare(a.name, b.name))
	})
	return stats, seconds
}

// row is the stat in waitTypeSet's columns, given the tasks waiting on it now and
// the wait time of all types.
func (st *waitTypeStat) row(category, meaning string, waiting int, totalMs, seconds float64) []string {
	share := func(part, whole float64, format string) string {
		if whole <= 0 {
			return ""
		}
		return fmt.Sprintf(format, part/whole)
	}
	avg := 0.0
	if seconds > 0 {
		avg = st.ms / seconds
	}
	return []string{
		st.name, category, strconv.Itoa(waiting), waitNumber(avg), share(st.ms*100, totalMs, "%.1f"), waitNumber(st.now),
		timesAverage(st.now, avg), share(st.waits, seconds, "%.1f"), share(st.ms, st.waits, "%.1f"),
		share(st.signal*100, st.ms, "%.0f"), meaning,
	}
}

// waitNumber formats a wait rate; a quiet server's are below one.
func waitNumber(v float64) string {
	if v > 0 && v < 10 {
		return fmt.Sprintf("%.1f", v)
	}
	return number(v)
}

// timesAverage is now as a multiple of its average.
func timesAverage(now, avg float64) string {
	if avg <= 0 {
		return ""
	}
	return fmt.Sprintf("%.1fx", now/avg)
}

// buildWaitsView turns the store into the Waits tab's charts, and hands its
// ranking to the pane's grid.
func (am *ActivityMonitor) buildWaitsView() dashboard.WaitsView {
	latest, ok := am.store.Latest()
	if !ok {
		return dashboard.WaitsView{}
	}
	stats, seconds := waitTypeStats(am.store.Samples())
	all := &waitTypeStat{name: waitsAllTypes}
	for _, st := range stats {
		all.ms += st.ms
		all.signal += st.signal
		all.waits += st.waits
		all.now += st.now
	}
	am.waitsPane.setTypes(stats, all, seconds)

	_, green, _, _, _, _, _ := chartColors()
	v := dashboard.WaitsView{
		Times:      am.sampleTimes(),
		Categories: am.waitSeries(),
		TopTypes:   am.topWaitSeries(stats),
		Split:      dashboard.BarPanel{Bars: waitBars(latest)}, SplitLegend: waitLegend(),
		Signal: []charts.Series{{Label: "Signal %", Color: green,
			Values: am.store.Series(func(s activity.Sample) float64 { return s.CPUPctOfWaits })}},
		SplitKPIs: []charts.KPI{{Label: "Signal %", Value: number(latest.CPUPctOfWaits)}},
	}
	avg := 0.0
	if seconds > 0 {
		avg = all.ms / seconds
	}
	v.TimeKPIs = []charts.KPI{{Label: "Wait ms/sec", Value: waitNumber(all.now)}}
	if cores := latest.Sched.Schedulers; cores > 0 {
		v.TimeKPIs = append(v.TimeKPIs, charts.KPI{Label: "Per core", Value: waitNumber(all.now / float64(cores))})
	}
	v.TimeKPIs = append(v.TimeKPIs,
		charts.KPI{Label: "Average", Value: waitNumber(avg)},
		charts.KPI{Label: "Now/avg", Value: cmp.Or(timesAverage(all.now, avg), "-")})
	return v
}

// waitTopTypes is how many wait types the TOP WAIT TYPES chart names.
const waitTopTypes = 7

// topWaitSeries plots the largest wait types and the rest as one. A type keeps
// its place and colour while it stays among them: by rank, two types trading
// places would swap colours on every refresh.
func (am *ActivityMonitor) topWaitSeries(stats []*waitTypeStat) []charts.Series {
	slots := &am.waitsPane.chartTypes
	top := make([]string, 0, waitTopTypes)
	for _, st := range stats[:min(waitTopTypes, len(stats))] {
		top = append(top, st.name)
	}
	for i, name := range slots {
		if !slices.Contains(top, name) {
			slots[i] = ""
		}
	}
	for _, name := range top {
		if !slices.Contains(slots[:], name) {
			slots[slices.Index(slots[:], "")] = name
		}
	}

	cyan, green, yellow, blue, red, purple, neutral := chartColors()
	colors := [waitTopTypes]tcell.Color{yellow, red, blue, cyan, green, neutral, purple}
	samples := am.store.Samples()
	values := map[string][]float64{}
	for _, name := range top {
		values[name] = make([]float64, len(samples))
	}
	other := make([]float64, len(samples))
	for i, s := range samples {
		for _, r := range s.WaitTypes {
			if v := values[r.Type]; v != nil {
				v[i] = r.MsSec
			} else {
				other[i] += r.MsSec
			}
		}
	}
	var out []charts.Series
	for i, name := range slots {
		if name != "" {
			out = append(out, charts.Series{Label: name, Color: colors[i], Values: values[name]})
		}
	}
	return append(out, charts.Series{Label: "Other types", Color: waitColors()[activity.WaitOther], Values: other})
}

// waitSpan names the time the samples cover: "30 MINUTES", "40 SECONDS".
func waitSpan(seconds float64) string {
	d := time.Duration(seconds * float64(time.Second)).Round(time.Second)
	if d < 2*time.Minute {
		return fmt.Sprintf("%.0f SECONDS", d.Seconds())
	}
	return fmt.Sprintf("%.0f MINUTES", d.Minutes())
}

// waitCheck is the advice line for a wait type.
func waitCheck(waitType string) string {
	if a, ok := activity.WaitAdviceFor(waitType); ok {
		return "Check: " + a.Check
	}
	return "No advice for this wait type here; see sqlskills.com/help/waits/" + strings.ToLower(waitType)
}
