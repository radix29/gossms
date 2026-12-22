package dashboard

import (
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/widgets"
)

// Instance canvas size. Same width as the other dashboards so horizontal
// scrolling behaves identically; the height is the header row plus its four
// sections (instanceSections' Height).
const (
	InstanceCanvasW = 150
	InstanceCanvasH = 59
)

// Instance section geometry: three chart sections at the history bodies'
// height, then the limits grid.
const (
	instanceHeaderH = 1
	instanceBodyH   = historyBodyH
	instanceLimitsH = 12
)

// InstanceView is everything the Instance dashboard draws: an Azure SQL Managed
// Instance's own accounting of the resources it is allowed and has used.
//
// Unlike the other dashboards (per-second deltas between counter readings),
// every series comes from sys.server_resource_stats, which the *server*
// pre-aggregates into fixed 15-second windows kept about two weeks. One tick
// reads the whole history, and Interval is the server's window, not the panel's
// refresh rate.
//
// Every field may be empty; an empty one blanks only its own panel.
type InstanceView struct {
	Header Header

	// Interval is one bucket's time: 15 seconds, the server's own window.
	Interval time.Duration
	// Times are the clock times of the plotted buckets, oldest first.
	Times []string

	// Shape is the instance's identity, drawn along the first section bar:
	// SKU, hardware generation, vCores.
	Shape []charts.KPI

	// INSTANCE CPU section: avg_cpu_percent on a fixed 0-100 axis, the only
	// honest scale (auto-scaling makes a 3% idle instance look busy).
	CPU     []charts.Series
	CPUKPIs []charts.KPI

	// INSTANCE STORAGE section: storage used against the instance's reserved
	// quota. StorageScale carries the quota as its maximum, so the plot reads
	// as a proportion of what's provisioned, not of its own high-water mark.
	StorageScale charts.Scale
	Storage      []charts.Series
	StorageKPIs  []charts.KPI

	// INSTANCE IO section: requests per second on the left, bytes per second
	// on the right. Both auto-scale and the ceilings live on the section bar:
	// an axis pinned to a 6,000 IOPS limit renders an ordinary workload as a
	// flat baseline.
	IORequests []charts.Series
	IOBytes    []charts.Series
	IOKPIs     []charts.KPI

	// INSTANCE LIMITS section: the fixed ceilings, as a key/value grid.
	// Pre-formatted: this package draws text, not byte-rate spelling.
	Limits []LimitRow
}

// LimitRow is one key/value pair of the limits grid.
type LimitRow struct {
	Label string
	Value string
}

// DrawInstance renders the Instance dashboard into r, top to bottom: CPU,
// storage, IO, limits. The returned hits describe where each chart plotted, in
// r's coordinates — see DrawHistory.
func DrawInstance(s tcell.Screen, r core.Rect, v InstanceView) []charts.PlotHit {
	return instanceSections(v).Draw(s, r)
}

func instanceSections(v InstanceView) containers.ChartSections {
	history := func(series []charts.Series, scale charts.Scale) func(tcell.Screen, core.Rect) charts.PlotHit {
		return charts.HistoryChart{
			Series: series, Scale: scale, TimeLabel: v.Header.SampleTime, Interval: v.Interval,
		}.DrawHit
	}
	limits := widgets.FactList{
		Rows: len(v.Limits),
		Row: func(i int) (string, string) {
			return v.Limits[i].Label, v.Limits[i].Value
		},
		ColumnWidth: 48, LabelWidth: 30, PaddingX: 1,
		Empty: "No limits reported yet.",
	}
	return containers.ChartSections{
		Header: headerBar(v.Header), HeaderRows: instanceHeaderH,
		Sections: []containers.ChartSection{
			{
				// The shape rides on the CPU section's bar, not a strip of its own:
				// SKU, generation and cores are what the CPU percentage is read
				// against, and three static things don't earn a line on a
				// scrolling canvas.
				Title: "INSTANCE", BodyRows: instanceBodyH,
				KPIs:   append(append([]charts.KPI{}, v.Shape...), v.CPUKPIs...),
				Panels: []charts.Panel{{Title: "CPU %", Plot: history(v.CPU, charts.Scale{Min: 0, Max: 100})}},
			},
			{
				Title: "INSTANCE STORAGE", BodyRows: instanceBodyH, KPIs: v.StorageKPIs,
				Panels: []charts.Panel{{Title: "STORAGE USED (MB) AGAINST THE RESERVED QUOTA", Plot: history(v.Storage, v.StorageScale)}},
			},
			{
				Title: "INSTANCE IO", BodyRows: instanceBodyH, KPIs: v.IOKPIs,
				Panels: []charts.Panel{
					{Title: "IO REQUESTS/SEC", Plot: history(v.IORequests, charts.Scale{})},
					{Title: "IO BYTES/SEC", Plot: history(v.IOBytes, charts.Scale{})},
				},
			},
			{
				Title: "INSTANCE LIMITS", BodyRows: instanceLimitsH,
				Panels: []charts.Panel{{Content: limits.Draw}},
			},
		},
	}
}
