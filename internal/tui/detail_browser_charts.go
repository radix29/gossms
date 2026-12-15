package tui

import (
	"fmt"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

// detailChart is one composition bar shown under the detail grid: a title
// and the series it stacks. A node type whose loader produces none — every
// one but NodeDatabase today — leaves the grid the whole panel.
type detailChart struct {
	Title  string
	Series []charts.Series

	// Format renders one segment's value for the tooltip. The bar's legend
	// has room for the names only, so the megabytes exist nowhere else on
	// screen. nil formats with charts.FormatValue.
	Format func(float64) string

	// TotalFormat renders the bar's total, drawn after it. nil formats with
	// charts.FormatValue, which carries no unit.
	TotalFormat func(float64) string
}

// detailTooltip is the readout a click on a chart pins: every segment of one
// bar, named, coloured and valued.
//
// Nothing moves under it — the strip is drawn at a fixed place from data that
// only a refetch replaces — so the rows are read once, at the click, and the
// pin is dropped outright by anything that could stale them (setCharts) or
// move them (layout).
type detailTooltip struct {
	title string
	rows  []charts.ReadoutRow
	// x and y are the screen position of the click, which the box is placed
	// against.
	x, y int
}

// Chart-strip geometry. The strip is a section bar like a dashboard's, then
// one row of panels: a heading, the bar itself, and two rows of legend,
// which is what a four-segment legend needs at the width half a detail
// panel gives it.
const (
	detailChartSectionH = charts.SectionBarHeight
	detailChartTitleH   = charts.PanelTitleHeight
	detailChartBarH     = 2
	detailChartLegendH  = 2
	detailChartsH       = detailChartSectionH + detailChartTitleH + detailChartBarH + detailChartLegendH

	// detailChartMinGridH is how many rows the grid keeps for itself — a
	// header and a few rows. Below that the strip is dropped entirely: the
	// properties are what the panel is for, and a chart that squeezes them
	// to one row costs more than it shows.
	detailChartMinGridH = 6

	// detailChartMinPanelW is the narrowest a single chart panel is worth
	// drawing at. Two of them below this share the strip's width only by
	// making both unreadable, so the strip is dropped instead.
	detailChartMinPanelW = 24

	detailChartGutter = 1
)

// chartsRect is the bottom strip of the panel the charts occupy, or the zero
// Rect when there are none or the panel is too small to give them room
// without crowding the grid out. layout() is the only caller: the grid's
// bounds and this rect are two halves of one split and must not be able to
// disagree.
func (db *DetailBrowser) chartsRect() core.Rect {
	if len(db.charts) == 0 {
		return core.Rect{}
	}
	body := db.bodyRect()
	if body.H < detailChartsH+detailChartMinGridH || body.W < detailChartMinPanelW {
		return core.Rect{}
	}
	return core.Rect{X: body.X, Y: body.Bottom() - detailChartsH, W: body.W, H: detailChartsH}
}

// layout splits the panel between the title bar, the grid and the chart
// strip. Called by SetBounds and by every path that changes db.charts, since
// whether there is a strip at all is what decides the grid's height.
func (db *DetailBrowser) layout() {
	// The pin is anchored to the spot clicked, and both callers move the
	// charts out from under it: a resize, and setCharts replacing the
	// numbers it reports.
	db.tooltip = nil
	body := db.bodyRect()
	db.grid.SetFrameEdges(true, true)
	if db.principalPane != nil {
		db.grid.SetBounds(body.X, body.Y, 0, 0)
		db.syncPrincipalPane()
		return
	}
	if db.objectPane != nil {
		db.objectPane.layout(body)
		return
	}
	strip := db.chartsRect()
	if !strip.IsZero() {
		body.H -= strip.H
	}
	// The frame's bottom is the next row down unless the chart strip, which
	// opens with a text section bar, is.
	db.grid.SetFrameBottom(strip.IsZero())
	db.grid.SetBounds(body.X, body.Y, body.W, body.H)
}

func (db *DetailBrowser) bodyRect() core.Rect {
	r := db.rect
	if !db.embedded {
		r.Y++
		r.H--
	}
	r.W, r.H = max(r.W, 0), max(r.H, 0)
	return r
}

// pinChartTooltip is the readout for a click at (mx, my), or nil when the
// click missed every chart panel. The whole panel answers, not just the bar:
// the segments of a composition bar are as small as one column each, and a
// click that lands on the wrong side of a boundary would open nothing at
// all.
func (db *DetailBrowser) pinChartTooltip(mx, my int) *detailTooltip {
	r := db.chartsRect()
	if r.IsZero() {
		return nil
	}
	_, panels := detailChartPanels(r, len(db.charts))
	for i, panel := range panels {
		if !panel.Contains(mx, my) {
			continue
		}
		return &detailTooltip{title: db.charts[i].Title, rows: db.charts[i].tooltipRows(), x: mx, y: my}
	}
	return nil
}

// tooltipRows is one row per segment, in the order the bar stacks them, each
// carrying the segment's own value and its share of the bar — the share is
// what the bar shows and the value is what it cannot.
//
// Segments the bar drops are dropped here too: StackedBar plots only
// positive values, and a row for one it never drew names a colour that is
// not in the picture.
func (c detailChart) tooltipRows() []charts.ReadoutRow {
	format := c.Format
	if format == nil {
		format = charts.FormatValue
	}
	total := 0.0
	for _, ser := range c.Series {
		if v := ser.At(0); v > 0 {
			total += v
		}
	}
	// DrawReadout right-aligns each Value whole, so the percentages line up
	// on their own but the sizes in front of them end wherever the
	// percentage starts. Both columns are padded to their widest instead.
	rows := make([]charts.ReadoutRow, 0, len(c.Series))
	shares := make([]string, 0, len(c.Series))
	sizeW, shareW := 0, 0
	for _, ser := range c.Series {
		v := ser.At(0)
		if v <= 0 {
			continue
		}
		size, share := format(v), ""
		if total > 0 {
			share = fmt.Sprintf("%.1f%%", v/total*100)
		}
		sizeW = max(sizeW, core.DisplayWidth(size))
		shareW = max(shareW, core.DisplayWidth(share))
		rows = append(rows, charts.ReadoutRow{Label: ser.Label, Value: size, Color: ser.Color})
		shares = append(shares, share)
	}
	for i := range rows {
		value := core.PadLeft(rows[i].Value, sizeW)
		if shareW > 0 {
			value += "  " + core.PadLeft(shares[i], shareW)
		}
		rows[i].Value = value
	}
	return rows
}

// drawChartTooltip renders the pinned readout over the strip. The whole
// panel is the placement view, not the strip: the box is taller than the
// five rows the strip has and belongs over the grid above it.
func (db *DetailBrowser) drawChartTooltip(s tcell.Screen) {
	if db.tooltip == nil {
		return
	}
	w, h := charts.ReadoutSize(db.tooltip.title, db.tooltip.rows)
	if w > db.rect.W || h > db.rect.H {
		return // no room to show it honestly
	}
	charts.DrawReadout(s, charts.PlaceReadout(w, h, db.tooltip.x, db.tooltip.y, db.rect, -1),
		db.tooltip.title, db.tooltip.rows)
}

// drawCharts renders the chart strip. Two panels share the width side by
// side; a strip too narrow for both draws only the first, which is the data
// files — the half a database's size is normally read for.
func (db *DetailBrowser) drawCharts(s tcell.Screen) {
	r := db.chartsRect()
	if r.IsZero() {
		return
	}
	charts.DrawSectionBar(s, core.Rect{X: r.X, Y: r.Y, W: r.W, H: detailChartSectionH}, "DISK USAGE", nil)

	body, panels := detailChartPanels(r, len(db.charts))
	// The panel ground first: the gutter and the bars' margins are never
	// drawn, and would otherwise show the screen's ground.
	core.FillRect(s, body, ' ', theme.StylePanel())
	for i, panel := range panels {
		c := db.charts[i]
		charts.StackedBar{
			Series:     c.Series,
			Rows:       detailChartBarH,
			LegendRows: detailChartLegendH,
			ShowTotal:  true,
			Format:     c.TotalFormat,
		}.Draw(s, charts.DrawPanelTitle(s, panel, c.Title))
	}
}

// detailChartPanels is the chart strip r's geometry below its section bar:
// the body, and the body divided between n charts side by side, dropping the
// ones that would not fit rather than shrinking every panel below what its
// legend can be read at. Drawing and the click hit-test (pinChartTooltip) both
// take it from here, so a click always lands on the panel drawn under it.
func detailChartPanels(r core.Rect, n int) (body core.Rect, panels []core.Rect) {
	body = core.Rect{X: r.X, Y: r.Y + detailChartSectionH, W: r.W, H: r.H - detailChartSectionH}
	return body, core.SplitColumns(body, n, detailChartGutter, detailChartMinPanelW)
}
