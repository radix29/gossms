package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/vt"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/tuikittest"
)

// stripCharts is a two-panel strip like the disk-usage one, without needing
// a server to produce it.
func stripCharts() []detailChart {
	return diskUsageCharts(gosmo.DiskUsage{
		DataFilesMB: 72, LogFilesMB: 72,
		DataMB: 13, IndexMB: 3.5, UnusedMB: 2.2, UnallocatedMB: 53.25,
		LogUsedMB: 64, LogUnusedMB: 8,
	})
}

// The strip and the grid are one split: whatever rows the charts take, the
// grid must give up, and neither may reach into the other. A grid drawn over
// the strip is invisible in a unit test and obvious on screen.
func TestDetailChartStripAndGridDoNotOverlap(t *testing.T) {
	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	db.setCharts(stripCharts())

	strip := db.chartsRect()
	if strip.IsZero() {
		t.Fatal("no chart strip in a 100x30 panel, want one")
	}
	if strip.Bottom() != 30 {
		t.Errorf("strip bottom = %d, want the panel's own bottom (30)", strip.Bottom())
	}
	if strip.H != detailChartsH {
		t.Errorf("strip height = %d, want %d", strip.H, detailChartsH)
	}
	grid := db.grid.Bounds()
	if grid.Bottom() != strip.Y {
		t.Errorf("grid bottom = %d, strip top = %d — want them to meet exactly", grid.Bottom(), strip.Y)
	}
	if grid.Y != 1 {
		t.Errorf("grid top = %d, want row 1, under the title bar", grid.Y)
	}
}

// Without charts the grid keeps the whole body, and dropping the charts must
// give the rows back — a node selected after a database is the common path.
func TestDetailChartStripReleasesItsRows(t *testing.T) {
	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	full := db.grid.Bounds()

	db.setCharts(stripCharts())
	if db.grid.Bounds().H >= full.H {
		t.Fatalf("grid height with charts = %d, want less than %d", db.grid.Bounds().H, full.H)
	}

	db.setCharts(nil)
	if got := db.grid.Bounds(); got != full {
		t.Errorf("grid bounds after dropping the charts = %+v, want %+v", got, full)
	}
	if !db.chartsRect().IsZero() {
		t.Error("chartsRect is non-zero with no charts")
	}
}

// A panel too short for both, or too narrow for one readable bar, drops the
// strip rather than crowding the properties out.
func TestDetailChartStripDroppedWhenItWouldCrowdTheGrid(t *testing.T) {
	cases := []struct {
		name string
		w, h int
	}{
		{"too short", 100, detailChartsH + detailChartMinGridH}, // one row short of the body it needs
		{"too narrow", detailChartMinPanelW - 1, 30},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := NewDetailBrowser("test")
			db.SetBounds(0, 0, c.w, c.h)
			db.setCharts(stripCharts())
			if !db.chartsRect().IsZero() {
				t.Errorf("chartsRect = %+v in a %dx%d panel, want none", db.chartsRect(), c.w, c.h)
			}
			if got := db.grid.Bounds().H; got != c.h-1 {
				t.Errorf("grid height = %d, want the whole body (%d)", got, c.h-1)
			}
		})
	}
}

// A press anywhere on a panel — its title, bar or legend — pins that panel,
// as tuikit lays the strip out: both panels when they fit, else the data
// files across the whole width. The section heading and the gutter between
// the panels pin nothing. No Draw first: the data can arrive before it.
func TestDetailChartClickTargetsAreTheWholePanels(t *testing.T) {
	const data, log = "DATA FILES SPACE USAGE", "TRANSACTION LOG SPACE USAGE"
	for _, w := range []int{2*detailChartMinPanelW + 2, 2*detailChartMinPanelW + 1, 2 * detailChartMinPanelW, detailChartMinPanelW} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			db := NewDetailBrowser("test")
			db.SetBounds(3, 2, 100, 30)
			db.setCharts(stripCharts())
			db.SetBounds(3, 2, w+100-db.chartsRect().W, 30)
			r := db.chartsRect()
			if r.W != w {
				t.Fatalf("setup: strip width %d, want %d", r.W, w)
			}
			pin := func(x, y int) string {
				if p := db.pinChartTooltip(x, y); p != nil {
					return p.Caption
				}
				return ""
			}
			title, legend := r.Y+detailChartSectionH, r.Bottom()-1
			type press struct {
				x, y int
				name string
			}
			want := []press{{r.X, r.Y, ""}, {r.X - 1, title, ""}, {r.X, title, data}, {r.X, legend, data}}
			if w > 2*detailChartMinPanelW {
				// Equal halves, the second taking an odd column.
				gutter := r.X + (r.W-1)/2
				want = append(want, press{gutter - 1, legend, data}, press{gutter, title + 1, ""},
					press{gutter + 1, title, log}, press{r.Right() - 1, legend, log})
			} else {
				want = append(want, press{r.Right() - 1, title, data})
			}
			for _, c := range want {
				if got := pin(c.x, c.y); got != c.name {
					t.Errorf("press (%d,%d) pinned %q, want %q", c.x, c.y, got, c.name)
				}
			}
		})
	}
}

// The data-file bar's segments are the four SSMS reports, in its order, and
// the log bar's two — pinned by name so a reordered or relabelled segment
// can't pass as the one it replaced.
func TestDiskUsageChartSegments(t *testing.T) {
	cs := stripCharts()
	if len(cs) != 2 {
		t.Fatalf("charts = %d, want 2", len(cs))
	}
	want := [][]string{
		{"Data", "Index", "Unused", "Unallocated"},
		{"Used", "Unused"},
	}
	for i, w := range want {
		if len(cs[i].Series) != len(w) {
			t.Errorf("chart %q has %d segments, want %d", cs[i].Title, len(cs[i].Series), len(w))
			continue
		}
		for j, label := range w {
			if cs[i].Series[j].Label != label {
				t.Errorf("chart %q segment %d = %q, want %q", cs[i].Title, j, cs[i].Series[j].Label, label)
			}
		}
	}
	if got := cs[0].Series[3].Values[0]; got != 53.25 {
		t.Errorf("unallocated value = %v, want the DiskUsage figure (53.25)", got)
	}
	if got := cs[1].Series[0].Values[0]; got != 64 {
		t.Errorf("log used value = %v, want 64", got)
	}
}

// clickAt sends one whole press-release gesture at (x, y), the way a real
// click arrives — a press alone leaves the mouseDragging latch armed and the
// next press does nothing.
func clickAt(db *DetailBrowser, x, y int) bool {
	handled := db.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
	db.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	return handled
}

// chartPoint is a point inside the first chart panel of the strip.
func chartPoint(db *DetailBrowser) (int, int) {
	r := db.chartsRect()
	return r.X + 2, r.Y + detailChartSectionH + 1
}

// A click on a bar pins the readout the legend has no room for: every
// segment named, valued and shared.
func TestDetailChartClickPinsTheSegmentValues(t *testing.T) {
	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	db.setCharts(stripCharts())

	x, y := chartPoint(db)
	if !clickAt(db, x, y) {
		t.Fatal("a click on the chart strip was not handled")
	}
	tip := db.tooltip
	if tip == nil {
		t.Fatal("no tooltip pinned by a click on the data-files bar")
	}
	if tip.Caption != "DATA FILES SPACE USAGE" {
		t.Errorf("tooltip title = %q, want the panel clicked", tip.Caption)
	}
	if len(tip.Rows) != 4 {
		t.Fatalf("tooltip rows = %d, want one per segment (4)", len(tip.Rows))
	}
	// Unallocated is 53.25 of 71.95 MB — the megabytes the bar cannot show
	// and the share it can, so the box and the bar can be read against
	// each other.
	last := tip.Rows[3]
	if last.Label != "Unallocated" {
		t.Errorf("last row = %q, want Unallocated", last.Label)
	}
	if want := "53 MB  74.0%"; last.Value != want {
		t.Errorf("Unallocated value = %q, want %q", last.Value, want)
	}
	if last.Color != db.charts[0].Series[3].Color {
		t.Error("row colour differs from the segment's, so box and bar can't be matched by eye")
	}
}

// The second panel answers for itself — a strip that pinned the first
// chart's numbers wherever it was clicked would look right until read.
func TestDetailChartClickPinsThePanelClicked(t *testing.T) {
	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	db.setCharts(stripCharts())

	r := db.chartsRect()
	clickAt(db, r.Right()-3, r.Y+detailChartSectionH+1)
	if db.tooltip == nil {
		t.Fatal("no tooltip pinned by a click on the log bar")
	}
	if db.tooltip.Caption != "TRANSACTION LOG SPACE USAGE" {
		t.Errorf("tooltip title = %q, want the log panel", db.tooltip.Caption)
	}
}

// One click never both closes a box and opens another, and Escape closes
// one without reaching the grid.
func TestDetailChartTooltipDismissal(t *testing.T) {
	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	db.setCharts(stripCharts())
	x, y := chartPoint(db)

	clickAt(db, x, y)
	clickAt(db, x, y)
	if db.tooltip != nil {
		t.Error("a second click on the strip left a box showing, want it dismissed")
	}

	clickAt(db, x, y)
	if !clickAt(db, db.frame.Bounds().X+2, db.frame.Bounds().Y+3) {
		t.Error("a click on the grid with a box showing was not claimed to dismiss it")
	}
	if db.tooltip != nil {
		t.Error("a click away from the strip left the box showing")
	}

	clickAt(db, x, y)
	if !db.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone)) {
		t.Error("Escape with a box showing was not claimed")
	}
	if db.tooltip != nil {
		t.Error("Escape left the box showing")
	}
	// With no box, Escape is not the panel's to take.
	if db.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone)) {
		t.Error("Escape with no box was claimed, want it left to the panel's container")
	}
}

// A pin reports numbers that are on screen: anything that replaces them, or
// moves them, drops it.
func TestDetailChartTooltipDroppedWhenItsChartsGo(t *testing.T) {
	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	db.setCharts(stripCharts())
	x, y := chartPoint(db)

	clickAt(db, x, y)
	db.setCharts(nil)
	if db.tooltip != nil {
		t.Error("the box outlived the charts it reports")
	}

	db.setCharts(stripCharts())
	clickAt(db, x, y)
	db.SetBounds(0, 0, 80, 30)
	if db.tooltip != nil {
		t.Error("the box outlived a resize that moved the strip under it")
	}
}

// A segment the bar never drew must not appear in the box naming a colour
// that is nowhere in the picture — an empty log, say, whose used half is 0.
func TestDetailChartTooltipSkipsEmptySegments(t *testing.T) {
	c := detailChart{Title: "LOG", Format: formatMB, Series: []charts.Series{
		{Label: "Used", Values: []float64{0}},
		{Label: "Unused", Values: []float64{8}},
	}}
	rows := c.tooltipRows()
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want only the segment with a value", len(rows))
	}
	if rows[0].Label != "Unused" || rows[0].Value != "8 MB  100.0%" {
		t.Errorf("row = %q %q, want Unused at the whole bar", rows[0].Label, rows[0].Value)
	}
}

// DrawReadout right-aligns each value whole, so "786 MB  92.5%" over
// "8 MB  0.9%" lined up the percentages and left the sizes ragged. Both
// columns are padded: every size ends in the same column.
func TestDetailChartTooltipAlignsSizes(t *testing.T) {
	c := detailChart{Title: "DATA", Format: formatMB, Series: []charts.Series{
		{Label: "Data", Values: []float64{12345}},
		{Label: "Index", Values: []float64{8}},
		{Label: "Unused", Values: []float64{786}},
	}}
	rows := c.tooltipRows()
	want := []string{"12,345 MB  94.0%", "     8 MB   0.1%", "   786 MB   6.0%"}
	for i, row := range rows {
		if row.Value != want[i] {
			t.Errorf("row %d value = %q, want %q", i, row.Value, want[i])
		}
	}
}

// T3: the strip took events before the grid's overlay, so with the cell menu
// open over the chart rows a click there pinned a readout instead of reaching
// the menu. The open overlay gets first refusal.
func TestDetailChartStripYieldsToAnOpenCellMenu(t *testing.T) {
	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	db.grid.SetData([]string{"Name"}, [][]string{{"a"}, {"b"}})
	db.setCharts(stripCharts())
	r := db.grid.Bounds()
	db.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+2, tcell.Button2, tcell.ModNone))
	db.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+2, tcell.ButtonNone, tcell.ModNone))
	if !db.grid.OverlayActive() {
		t.Fatal("setup: the right-click opened no cell menu")
	}
	x, y := chartPoint(db)
	clickAt(db, x, y)
	if db.tooltip != nil {
		t.Fatal("a click with the cell menu open pinned a chart readout")
	}
	if db.grid.OverlayActive() {
		t.Error("the click outside the menu did not reach it (still open)")
	}
}

// C9-1: clearing the rows closes an open cell menu through the grid's own
// DismissOverlay, so the menu cannot act on rows that are gone.
func TestDetailClearRowsDismissesAnOpenCellMenu(t *testing.T) {
	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	db.grid.SetData([]string{"Name"}, [][]string{{"a"}, {"b"}})
	r := db.grid.Bounds()
	db.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+2, tcell.Button2, tcell.ModNone))
	db.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+2, tcell.ButtonNone, tcell.ModNone))
	if !db.grid.OverlayActive() {
		t.Fatal("setup: the right-click opened no cell menu")
	}
	rev := db.rowRevision
	db.clearRows()
	if db.grid.OverlayActive() || db.rowRevision != rev+1 {
		t.Errorf("clearRows left overlay=%v revision=%d, want closed and %d", db.grid.OverlayActive(), db.rowRevision, rev+1)
	}
}

// T3: a grid drag released over the strip never reached the grid, leaving it
// latched; and a held grid press drifting onto the strip pinned a readout.
// The gesture belongs to the grid until the release, wherever it lands.
func TestDetailGridDragEndingOverTheStripReleasesTheGrid(t *testing.T) {
	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	rows := make([][]string, 5)
	for i := range rows {
		rows[i] = []string{fmt.Sprint(i), "x"}
	}
	db.grid.SetData([]string{"N", "V"}, rows)
	db.setCharts(stripCharts())
	r := db.grid.Bounds()
	x, y := chartPoint(db)

	db.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+2, tcell.Button1, tcell.ModNone))
	db.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone)) // held, over the strip
	if db.tooltip != nil {
		t.Fatal("a held grid press drifting onto the strip pinned a readout")
	}
	db.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))

	// A fresh click on data row 2 selects it: the grid's gesture was let go. (The
	// drag onto the strip below the grid extended the selection toward it, so the
	// row is checked absolutely, not relative to where the drag left it.)
	clickAt(db, r.X+2, r.Y+4)
	if got := db.grid.SelectedRow(); got != 2 {
		t.Fatalf("SelectedRow() = %d after a fresh click on data row 2, want 2 (grid still latched?)", got)
	}
	// And a fresh click on the strip still pins.
	clickAt(db, x, y)
	if db.tooltip == nil {
		t.Error("a fresh click on the strip pinned nothing")
	}
}

// Every cell of the strip must be painted: the gutter between panels, the
// rounding remainder and the bars' margins showed whatever was beneath (the
// screen's ground, a shade off the panel's) as strips. 100 wide leaves a
// remainder column on the right.
func TestDetailChartStripPaintsEveryCell(t *testing.T) {
	s, err := tcell.NewTerminfoScreenFromTty(vt.NewMockTerm(vt.MockOptSize{X: 100, Y: 30}))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Fini)

	db := NewDetailBrowser("test")
	db.SetBounds(0, 0, 100, 30)
	db.setCharts(stripCharts())
	strip := db.chartsRect()
	sentinel := tcell.NewRGBColor(255, 0, 255)
	core.FillRect(s, strip, ' ', tcell.StyleDefault.Background(sentinel))
	db.drawCharts(s)

	for y := strip.Y; y < strip.Bottom(); y++ {
		for x := strip.X; x < strip.Right(); x++ {
			if _, st, _ := s.Get(x, y); st.GetBackground() == sentinel {
				t.Fatalf("cell (%d,%d) of the chart strip was left unpainted", x, y)
			}
		}
	}
}

// A click pins a readout that is actually drawn: the chart's title as its
// caption and every segment's MB and share, placed against the click inside
// the panel. A panel narrower than the box still draws it, labels shortened
// and values whole, inside the panel.
func TestDetailChartPinnedReadoutIsDrawn(t *testing.T) {
	db := NewDetailBrowser("test")
	db.SetBounds(4, 2, 100, 30)
	db.setCharts(stripCharts())
	x, y := chartPoint(db)
	clickAt(db, x, y)
	if db.tooltip == nil {
		t.Fatal("no readout pinned")
	}
	s := tuikittest.NewScreen(110, 34)
	db.drawBodyOverlay(s)
	screen := strings.Join(s.Rows(), "\n")
	for _, want := range []string{"DATA FILES SPACE USAGE", "Unallocated", "53 MB  74.0%"} {
		if !strings.Contains(screen, want) {
			t.Errorf("drawn readout is missing %q", want)
		}
	}
	w, h := charts.ReadoutSize(db.tooltip.Caption, db.tooltip.Rows)
	frame := db.frame.Bounds()
	for row, line := range s.Rows() {
		if trimmed := strings.TrimSpace(line); trimmed != "" && (row < frame.Y || row >= frame.Bottom()) {
			t.Fatalf("readout drew outside the panel on row %d: %q", row, line)
		}
	}

	small := NewDetailBrowser("test")
	small.SetBounds(0, 0, w-1, 30)
	small.tooltip = db.tooltip
	s = tuikittest.NewScreen(w+10, 34)
	small.drawChartTooltip(s)
	screen = strings.Join(s.Rows(), "\n")
	if !strings.Contains(screen, "53 MB  74.0%") || strings.Contains(screen, "Unallocated") {
		t.Errorf("a %d-wide panel drew no fitted %dx%d readout (value whole, label shortened):\n%s", w-1, w, h, screen)
	}
	for _, line := range s.Rows() {
		if core.DisplayWidth(strings.TrimRight(line, " ")) > w-1 {
			t.Fatalf("fitted readout drew past the %d-wide panel: %q", w-1, line)
		}
	}
}
