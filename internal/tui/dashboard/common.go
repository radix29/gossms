package dashboard

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

// Canvas sizes. A dashboard is always laid out at these dimensions and the
// caller scrolls a viewport over it, so proportions don't reflow on resize.
// Widths are the narrowest fitting three side-by-side panels; heights are the
// sections' sum. Extra terminal width only buys more time buckets, which a
// caller gets by passing a wider canvas.
const (
	HistoryCanvasW = 150
	HistoryCanvasH = 61
	SampleCanvasW  = 150
	SampleCanvasH  = 50
)

// Section geometry. A section is a one-row title bar plus a body of panels;
// History's bodies are taller because each of their panels carries a time
// axis and a legend under the plot.
const (
	sectionBarH     = charts.SectionBarHeight
	historyBodyH    = 14
	historySectionH = sectionBarH + historyBodyH
	sampleBodyH     = 11
	sampleSectionH  = sectionBarH + sampleBodyH
	// Activity gives two extra rows to Waits: activity's four labelled bars
	// read fine short, while waits carries a bar per category plus a legend
	// and runs out of room first. The totals still sum to the same canvas.
	sampleActivityBodyH = sampleBodyH - 2
	sampleWaitsBodyH    = sampleBodyH + 2
	panelGutter         = 1
	historyHeaderH      = 1
	sampleHeaderH       = 2
)

// ConnectionTitle formats the profile/server and edition for panel headers.
func ConnectionTitle(h Header) string {
	if h.Version != "" {
		return h.Instance + " (" + h.Version + ")"
	}
	return h.Instance
}

// DrawMonitorHeader draws the shared, fixed server/refresh-time row.
func DrawMonitorHeader(s tcell.Screen, r core.Rect, h Header, override ...tcell.Style) {
	bar := MonitorHeader(h, override...)
	bar.SetBounds(r.X, r.Y, r.W, min(r.H, 1))
	bar.Draw(s)
}

// MonitorHeader formats domain identification and refresh data for tuikit.
func MonitorHeader(h Header, override ...tcell.Style) *controls.HeaderBar {
	h.Instance, h.Version = ConnectionTitle(h), ""
	h.SampleTimeLabel = "Refresh time"
	h.Status = ""
	h.Resolution = ""
	if !h.SampleAt.IsZero() {
		h.SampleTime = h.SampleAt.Local().Format("15:04:05 -07:00")
	}
	if len(override) == 0 {
		override = []tcell.Style{theme.StyleChartSectionText(), theme.StyleChartSection().Bold(true)}
	}
	return headerBar(h, override...)
}

// DrawHeader draws the identification strip at the top of a dashboard:
// instance and version on the left, sample position on the right, and the
// collector's status in between when it has something to say.
func DrawHeader(s tcell.Screen, r core.Rect, h Header, override ...tcell.Style) {
	bar := headerBar(h, override...)
	bar.SetBounds(r.X, r.Y, r.W, r.H)
	bar.Draw(s)
}

func headerBar(h Header, override ...tcell.Style) *controls.HeaderBar {
	left := h.Instance
	if h.Version != "" {
		left += "  " + h.Version
	}
	right := h.SampleTime
	switch {
	case h.Paused && right != "":
		// Say so beside the timestamp: a frozen dashboard showing a plausible
		// time is the one way this display actively misleads.
		right = "PAUSED  " + right
	case h.Paused:
		right = "PAUSED"
	}
	if h.Resolution != "" {
		right += "  (" + h.Resolution + ")"
	}
	bar := &controls.HeaderBar{Left: left, Right: right, SecondLine: h.Host, Status: h.Status}
	if h.SampleTime != "" {
		bar.RightCaption = h.SampleTimeLabel
	}
	if len(override) > 0 {
		bar.Style, bar.LeftStyle, bar.RightStyle = override[0], override[0], override[0]
	}
	if len(override) > 1 {
		bar.LeftStyle, bar.RightStyle = override[1], override[1]
	}
	return bar
}

// splitColumns divides r into n equal-width columns separated by a gutter.
// A rect too narrow for n usable columns returns r whole as one panel: fewer
// readable panels beat n unreadable slivers.
func splitColumns(r core.Rect, n int) []core.Rect {
	cols := core.SplitColumns(r, n, panelGutter, minPanelW)
	if len(cols) < n {
		return []core.Rect{r}
	}
	return cols
}

// minPanelW is the narrowest a side-by-side chart panel may get before the
// section collapses to a single full-width panel: an axis gutter, a legend
// square, and enough plot to read a trend.
const minPanelW = 24

// kpi builds a section-bar readout; an empty value renders as a dash so a
// missing metric doesn't read as zero.
func kpi(label, value string) charts.KPI {
	if value == "" {
		value = "—"
	}
	return charts.KPI{Label: label, Value: value}
}

// addHit records where one chart's plot landed so a click maps to a sample. A
// zero-sized plot or a chart with no series is dropped: a hit over nothing
// would pin a tooltip with no numbers.
//
// snapshot marks a current-sample chart (see charts.PlotHit.Snapshot). timeRow
// is the time-scale row, zero for a chart that draws none.
func addHit(hits *[]charts.PlotHit, title string, plot, timeRow core.Rect, series []charts.Series, snapshot bool) {
	if hits == nil || plot.W <= 0 || plot.H <= 0 || len(series) == 0 {
		return
	}
	*hits = append(*hits, charts.PlotHit{Title: title, Plot: plot, TimeRow: timeRow, Series: series, Snapshot: snapshot})
}
