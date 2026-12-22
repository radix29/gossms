package dashboard

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

func TestMonitorHeaderParenthesizesServerDescription(t *testing.T) {
	for _, description := range []string{"SQL Server 17.0", "Fabric DW", ""} {
		t.Run(description, func(t *testing.T) {
			c := core.NewBuffer(130, 1)
			header := MonitorHeader(Header{
				Instance: "SQLDEMO01", Version: description, SampleTime: "12:34:56 +01:00", Resolution: "15 min",
			})
			header.SetBounds(0, 0, 130, 1)
			header.Draw(c)
			want := "SQLDEMO01"
			if description != "" {
				want += " (" + description + ")"
			}
			row := c.Row(0)
			if !strings.HasPrefix(strings.TrimSpace(row), want+" ") || strings.Contains(row, "()") {
				t.Fatalf("want server description in parentheses without an empty suffix: %q", row)
			}
			if !strings.Contains(row, "Refresh time: 12:34:56 +01:00") || strings.Contains(row, "(15 min)") {
				t.Fatalf("server description disturbed the refresh timestamp: %q", row)
			}
		})
	}
}

func testSeries(label string, values ...float64) []charts.Series {
	return []charts.Series{{Label: label, Color: tcell.NewRGBColor(9, 9, 9), Values: values}}
}

func fullHistory() HistoryView {
	return HistoryView{
		Header:      Header{Instance: "SQLDEMO01", SampleTime: "11:56:23", Resolution: "2 sec"},
		Activity:    testSeries("Batches", 1, 2, 3),
		Lookups:     testSeries("Index searches", 10, 20),
		Backup:      testSeries("Backup MB/sec", 0, 1),
		CPU:         testSeries("SQL Server %", 20, 30),
		Waits:       testSeries("Network", 5, 6),
		Memory:      testSeries("Buffer", 100, 120),
		CacheRatios: testSeries("Buffer cache hit ratio", 90, 91),
		Pages:       testSeries("Read", 3, 4),
		DatabaseIO:  testSeries("ms/Read", 2, 3),
		LogFlushes:  testSeries("Log flushes", 40, 50),
		Checkpoints: testSeries("Checkpoint pages", 1, 0),
	}
}

func renderHistory(v HistoryView) *core.Buffer {
	c := core.NewBuffer(HistoryCanvasW, HistoryCanvasH)
	DrawHistory(c, c.Rect(), v)
	return c
}

func rowsContain(rows []string, want string) bool {
	for _, r := range rows {
		if strings.Contains(r, want) {
			return true
		}
	}
	return false
}

func TestDrawHistoryDrawsEverySectionAndPanel(t *testing.T) {
	rows := renderHistory(fullHistory()).Rows()

	for _, want := range []string{
		"SQL SERVER ACTIVITY", "Index searches / Forwarded recs", "BACKUP THROUGHPUT",
		"CPU usage", "SQL SERVER WAITS",
		"SQL SERVER MEMORY", "CACHE HIT RATIOS / PLE", "PAGES READ / WRITE",
		"DATABASE IO", "LOG FLUSHES", "CHECKPOINTS / LAZY WRITES",
	} {
		if !rowsContain(rows, want) {
			t.Errorf("History dashboard is missing %q", want)
		}
	}
}

// The section bars have to land on fixed rows: the panel's scroll maths and
// its mouse hit-testing both assume this geometry.
func TestDrawHistorySectionGeometry(t *testing.T) {
	rows := renderHistory(fullHistory()).Rows()

	wantAt := map[int]string{
		0:  "SQLDEMO01",           // header
		1:  "SQL SERVER ACTIVITY", // first section bar
		16: "SQL SERVER WAITS",
		31: "SQL SERVER MEMORY",
		46: "DATABASE IO",
	}
	for row, want := range wantAt {
		if !strings.Contains(rows[row], want) {
			t.Errorf("row %d = %q, want it to carry %q", row, rows[row], want)
		}
	}
	// The last section's body has to fit inside the canvas.
	if got := 46 + historySectionH; got > HistoryCanvasH {
		t.Errorf("sections end at row %d, past the %d-row canvas", got, HistoryCanvasH)
	}
}

func TestDrawHistoryHeaderShowsSampleTimeAndResolution(t *testing.T) {
	rows := renderHistory(fullHistory()).Rows()
	if !strings.Contains(rows[0], "11:56:23") || !strings.Contains(rows[0], "2 sec") {
		t.Errorf("header = %q, want the sample time and resolution", rows[0])
	}
}

// A paused collector must say so next to the timestamp: a frozen dashboard
// showing a plausible time is the one way this display can mislead.
func TestDrawHistoryHeaderMarksPaused(t *testing.T) {
	v := fullHistory()
	v.Header.Paused = true
	rows := renderHistory(v).Rows()
	if !strings.Contains(rows[0], "PAUSED") {
		t.Errorf("header = %q, want it to mark the collector paused", rows[0])
	}
}

func TestDrawHistoryStatusIsShownWithoutReplacingData(t *testing.T) {
	v := fullHistory()
	v.Header.Status = "collection failed: timeout"
	rows := renderHistory(v).Rows()

	if !rowsContain(rows, "collection failed") {
		t.Error("collector status is missing from the header")
	}
	if !rowsContain(rows, "SQL SERVER WAITS") {
		t.Error("a status message replaced the dashboard instead of annotating it")
	}
}

// One unavailable metric blanks its own panel and nothing else.
func TestDrawHistoryEmptySeriesKeepOtherPanels(t *testing.T) {
	v := fullHistory()
	v.Waits = nil
	v.Backup = nil
	rows := renderHistory(v).Rows()

	for _, want := range []string{"SQL SERVER WAITS", "BACKUP THROUGHPUT", "SQL SERVER MEMORY", "LOG FLUSHES"} {
		if !rowsContain(rows, want) {
			t.Errorf("missing %q after emptying two series", want)
		}
	}
}

func TestDrawHistoryEmptyViewDrawsChrome(t *testing.T) {
	c := core.NewBuffer(HistoryCanvasW, HistoryCanvasH)
	DrawHistory(c, c.Rect(), HistoryView{})

	if !rowsContain(c.Rows(), "SQL SERVER WAITS") {
		t.Error("an empty view drew no sections at all")
	}
}

// A dashboard drawn into a sub-rect must stay inside it — the panel draws
// into a canvas it shares with nothing, but the same rule keeps a future
// caller from having its surroundings overwritten.
func TestDrawHistoryStaysInsideItsRect(t *testing.T) {
	c := core.NewBuffer(HistoryCanvasW, HistoryCanvasH)
	DrawHistory(c, core.Rect{X: 4, Y: 3, W: 100, H: 30}, fullHistory())

	rows := c.Rows()
	for y := range 3 {
		if strings.TrimSpace(rows[y]) != "" {
			t.Errorf("row %d above the rect was written: %q", y, rows[y])
		}
	}
	for y := 33; y < len(rows); y++ {
		if strings.TrimSpace(rows[y]) != "" {
			t.Errorf("row %d below the rect was written: %q", y, rows[y])
		}
	}
	for y := 3; y < 33; y++ {
		if strings.TrimSpace(rows[y][:4]) != "" {
			t.Errorf("row %d wrote left of the rect: %q", y, rows[y][:8])
		}
	}
}

func TestDrawHistoryTinyRect(t *testing.T) {
	c := core.NewBuffer(40, 6)
	DrawHistory(c, c.Rect(), fullHistory())

	if !rowsContain(c.Rows(), "SQL SERVER ACTIVITY") {
		t.Error("a short rect should still draw the sections that fit")
	}
}

func TestDrawHistoryNarrowKeepsWaitsAndRestoresCPUOnGrow(t *testing.T) {
	v := fullHistory()
	c := core.NewBuffer(HistoryCanvasW, HistoryCanvasH)
	for _, width := range []int{40, 49, 150, 40} {
		c.Clear()
		hits := DrawHistory(c, core.Rect{W: width, H: HistoryCanvasH}, v)
		var waits, cpu *charts.PlotHit
		for i := range hits {
			switch hits[i].Title {
			case "SQL SERVER WAITS":
				waits = &hits[i]
			case "CPU usage":
				cpu = &hits[i]
			}
		}
		if waits == nil || &waits.Series[0] != &v.Waits[0] || waits.Plot.W <= 0 || waits.Plot.H <= 0 ||
			!strings.Contains(c.Row(waits.TimeRow.Y+1), "Network") {
			t.Fatalf("width %d lost the actual wait chart or its source: %+v", width, waits)
		}
		if width == 40 {
			if cpu != nil || waits.Plot.Right() >= width {
				t.Fatalf("narrow section retained CPU or escaped its bounds: %+v, %+v", cpu, waits)
			}
		} else if cpu == nil || cpu.Plot.X >= waits.Plot.X || &cpu.Series[0] != &v.CPU[0] {
			t.Fatalf("wide section lost original CPU/wait ordering or source: %+v, %+v", cpu, waits)
		}
	}
}

func TestDrawHistoryReplacedWaitsRetiresOldHitWithoutHidingHeading(t *testing.T) {
	v := fullHistory()
	c := core.NewBuffer(40, HistoryCanvasH)
	if hits := DrawHistory(c, c.Rect(), v); len(hits) != 4 {
		t.Fatalf("populated narrow report has %d hits, want one per section", len(hits))
	}
	v.Waits = nil
	c.Clear()
	hits := DrawHistory(c, c.Rect(), v)
	for _, hit := range hits {
		if hit.Title == "SQL SERVER WAITS" || hit.Title == "CPU usage" {
			t.Fatalf("empty wait source retained a hit or substituted CPU: %+v", hit)
		}
	}
	if !strings.Contains(c.Row(16), "SQL SERVER WAITS") {
		t.Fatal("empty wait source hid the section heading")
	}
	v.Waits = testSeries("New wait", 8, 9)
	c.Clear()
	for _, hit := range DrawHistory(c, c.Rect(), v) {
		if hit.Title == "SQL SERVER WAITS" {
			if &hit.Series[0] != &v.Waits[0] || !rowsContain(c.Rows(), "New wait") {
				t.Fatal("recovered wait chart does not show its replacement source")
			}
			return
		}
	}
	t.Fatal("wait chart did not recover after source replacement")
}

func fullSample() SampleView {
	bars := []charts.Bar{{Label: "Batches", Short: "Btch", Value: 10, Color: tcell.NewRGBColor(9, 9, 9)}}
	return SampleView{
		Header:              Header{Instance: "SQLDEMO01", SampleTime: "11:56:23"},
		UserConnections:     "1519",
		BlockedProcesses:    "92",
		Activity:            BarPanel{Bars: bars},
		Lookups:             BarPanel{Bars: bars},
		Backup:              BarPanel{Bars: bars, Scale: charts.Scale{Min: 0, Max: 1.2}},
		CPUPctOfWaits:       "19",
		Waits:               BarPanel{Bars: bars},
		WaitLegend:          []charts.LegendItem{{Label: "Resource", Color: tcell.NewRGBColor(1, 1, 1)}},
		PageLifeExpectancy:  "5761",
		MemoryGrantsPending: "0",
		Memory:              testSeries("Buffer", 100),
		CacheRatios:         BarPanel{Bars: bars},
		Pages:               BarPanel{Bars: bars},
		LogFlushes:          "512",
		CheckpointPages:     "0",
		LazyWrites:          "0",
		DatabaseIO:          BarPanel{Bars: bars},
	}
}

// loadFactorBars is one bar per core, the way the panel is fed live.
func loadFactorBars(cores int) []charts.Bar {
	bars := make([]charts.Bar, 0, cores)
	for i := range cores {
		bars = append(bars, charts.Bar{Label: strconv.Itoa(i), Value: float64(i), Color: tcell.NewRGBColor(2, 2, 2)})
	}
	return bars
}

// The Load Factor panel is sized by the core count, not by the section: a
// four-core box must not give half the waits chart away, and a 64-core box
// must not push the waits chart off the canvas.
func TestDrawSampleCoreCountPreservesBothPlots(t *testing.T) {
	for _, tc := range []struct{ width, cores, sideWidth int }{
		{150, 0, 0}, {150, 4, 23}, {150, 8, 39}, {150, 64, 75},
		{21, 4, 0}, {22, 4, 11},
	} {
		t.Run(fmt.Sprintf("%d/%d", tc.width, tc.cores), func(t *testing.T) {
			v := fullSample()
			v.LoadFactor.Bars = loadFactorBars(tc.cores)
			actual, expected := core.NewBuffer(160, 55), core.NewBuffer(160, 55)
			DrawSample(actual, core.Rect{X: 2, Y: 1, W: tc.width, H: 50}, v)
			waits := core.Rect{X: 2, Y: 14, W: tc.width, H: 13}
			if tc.sideWidth > 0 {
				r := core.Rect{X: 2, Y: 14, W: tc.sideWidth, H: 13}
				(charts.VBarChart{Bars: v.LoadFactor.Bars, ShowLabels: true}).Draw(expected, charts.DrawPanelTitle(expected, r, "Load Factor"))
				waits.X += tc.sideWidth + 1
				waits.W -= tc.sideWidth + 1
			}
			waits.X++
			waits.W -= 2
			(charts.VBarChart{Bars: v.Waits.Bars, ShowLabels: true, Legend: v.WaitLegend}).Draw(expected, waits)
			for y := 14; y < 27; y++ {
				for x := 2; x < tc.width+2; x++ {
					text, style, w := actual.Get(x, y)
					want, wantStyle, wantW := expected.Get(x, y)
					if text != want || style != wantStyle || w != wantW {
						t.Fatalf("core-sized plot differs at %d,%d: %q, want %q", x, y, text, want)
					}
				}
			}
		})
	}
}

func TestDrawSampleSnapshotFollowsSourceClippingAndResize(t *testing.T) {
	v := fullSample()
	v.Memory = testSeries("Replacement memory", 321)
	c := core.NewBuffer(160, 55)
	for _, tc := range []struct{ width, height, rows int }{
		{150, 50, 3}, {40, 50, 3}, {150, 33, 2}, {40, 30, 1},
		{150, 28, 0}, {1, 50, 0}, {150, 50, 3},
	} {
		c.Clear()
		hits := DrawSample(c, core.Rect{W: tc.width, H: tc.height}, v)
		if tc.rows == 0 {
			if len(hits) != 0 {
				t.Fatalf("hidden snapshot retained a hit: %+v", hits)
			}
			continue
		}
		if len(hits) != 1 {
			t.Fatalf("snapshot returned %d hits", len(hits))
		}
		hit := hits[0]
		if hit.Title != "MEMORY COMPOSITION" || !hit.Snapshot || hit.Plot.H != tc.rows ||
			hit.Plot.Y != 28 || hit.Plot.Right() > tc.width || hit.Plot.Bottom() > tc.height ||
			&hit.Series[0] != &v.Memory[0] {
			t.Fatalf("%+v: snapshot geometry/source drifted: %+v", tc, hit)
		}
		for _, x := range []int{hit.Plot.X, hit.Plot.Right() - 1} {
			if hit.Bucket(x) != 0 || hit.Value(hit.Series[0], hit.Bucket(x)) != 321 {
				t.Fatal("snapshot pin no longer maps the visible replacement data")
			}
		}
	}
	v.Memory = nil
	if hits := DrawSample(c, c.Rect(), v); len(hits) != 0 {
		t.Fatalf("empty memory source retained hits: %+v", hits)
	}
	v.Memory = testSeries("Recovered", 123)
	hits := DrawSample(c, c.Rect(), v)
	if len(hits) != 1 || &hits[0].Series[0] != &v.Memory[0] || hits[0].Value(hits[0].Series[0], 0) != 123 {
		t.Fatal("snapshot did not recover its actual source")
	}
}

// Both charts have to be on screen: the load factor panel on the left and
// the waits chart in what's left, neither drawn over the other.
func TestDrawSampleWaitsSectionCarriesLoadFactor(t *testing.T) {
	v := fullSample()
	v.LoadFactor = BarPanel{Bars: loadFactorBars(4)}
	c := core.NewBuffer(SampleCanvasW, SampleCanvasH)
	DrawSample(c, c.Rect(), v)
	rows := c.Rows()

	if !rowsContain(rows, "Load Factor") {
		t.Error("the waits section is missing the Load Factor panel")
	}
	if !rowsContain(rows, "SQL SERVER WAITS") {
		t.Error("the Load Factor panel drew over the waits chart")
	}
}

// No cores collected — an instance that hasn't answered yet — leaves the
// section exactly as it was before the panel existed.
func TestDrawSampleWithoutCoresKeepsTheWaitsChart(t *testing.T) {
	c := core.NewBuffer(SampleCanvasW, SampleCanvasH)
	DrawSample(c, c.Rect(), fullSample())

	if rowsContain(c.Rows(), "Load Factor") {
		t.Error("the Load Factor panel was drawn with no cores to show")
	}
}

func TestDrawSampleDrawsSectionsAndKPIs(t *testing.T) {
	c := core.NewBuffer(SampleCanvasW, SampleCanvasH)
	DrawSample(c, c.Rect(), fullSample())
	rows := c.Rows()

	for _, want := range []string{
		"SQL SERVER ACTIVITY", "SQL SERVER WAITS", "SQL SERVER MEMORY", "DATABASE IO",
		"User Connections", "1519", "Blocked Processes", "92",
		"CPU % of Total Waits", "Page Life Expectancy", "5761", "Log Flushes", "512",
	} {
		if !rowsContain(rows, want) {
			t.Errorf("Sample dashboard is missing %q", want)
		}
	}
}

func TestDrawSampleSectionGeometry(t *testing.T) {
	c := core.NewBuffer(SampleCanvasW, SampleCanvasH)
	DrawSample(c, c.Rect(), fullSample())
	rows := c.Rows()

	// Activity is two rows shorter than the other sections and Waits two
	// rows taller, so the four still add up to the canvas.
	wantAt := map[int]string{
		0:  "SQLDEMO01",
		2:  "SQL SERVER ACTIVITY",
		12: "SQL SERVER WAITS",
		26: "SQL SERVER MEMORY",
		38: "DATABASE IO",
	}
	for row, want := range wantAt {
		if !strings.Contains(rows[row], want) {
			t.Errorf("row %d = %q, want it to carry %q", row, rows[row], want)
		}
	}
	if got := 38 + sampleSectionH; got > SampleCanvasH {
		t.Errorf("sections end at row %d, past the %d-row canvas", got, SampleCanvasH)
	}
}

func TestDrawSampleEmptyView(t *testing.T) {
	c := core.NewBuffer(SampleCanvasW, SampleCanvasH)
	DrawSample(c, c.Rect(), SampleView{})

	if !rowsContain(c.Rows(), "DATABASE IO") {
		t.Error("an empty Sample view drew no sections")
	}
	// An absent KPI reads as absent, not as zero.
	if !rowsContain(c.Rows(), "—") {
		t.Error("missing KPI values should render as a dash")
	}
}

func TestDrawSampleTinyHeaderDoesNotPaintOutsideCanvas(t *testing.T) {
	c := core.NewBuffer(35, 10)
	c.Fill('!', theme.StylePanel())
	v := fullSample()
	v.Header.Host = "host must be clipped"
	r := core.Rect{X: 3, Y: 2, W: 25, H: 1}
	if hits := DrawSample(c, r, v); len(hits) != 0 || !strings.Contains(c.Row(2), "SQLDEMO01") {
		t.Fatal("one-row Sample lost its header or retained hidden plot hits")
	}
	for y := range 10 {
		for x := range 35 {
			if cell, _, _ := c.Get(x, y); !r.Contains(x, y) && cell != "!" {
				t.Fatalf("Sample painted outside its clipped header at %d,%d", x, y)
			}
		}
	}
}

func TestSplitColumnsDividesAndCollapses(t *testing.T) {
	r := core.Rect{X: 0, Y: 0, W: 150, H: 10}
	cols := containers.SplitChartPanels(r, 3)
	if len(cols) != 3 {
		t.Fatalf("splitColumns(150, 3) returned %d columns, want 3", len(cols))
	}
	if cols[0].X != 0 || cols[2].Right() != r.Right() {
		t.Errorf("columns %+v don't span the rect", cols)
	}
	for i := 1; i < len(cols); i++ {
		if gap := cols[i].X - cols[i-1].Right(); gap != panelGutter {
			t.Errorf("gap between columns %d and %d = %d, want %d", i-1, i, gap, panelGutter)
		}
	}

	// Too narrow for three readable panels: one full-width panel instead of
	// three unreadable slivers.
	narrow := containers.SplitChartPanels(core.Rect{X: 0, Y: 0, W: 40, H: 10}, 3)
	if len(narrow) != 1 || narrow[0].W != 40 {
		t.Errorf("narrow split = %+v, want a single full-width panel", narrow)
	}
}

// DrawHistory reports where it drew, so a click can be turned back into the
// sample under it. Every hit has to sit inside the canvas and carry series;
// a hit whose rect is stale points the reader at the wrong numbers.
func TestDrawHistoryReportsChartHits(t *testing.T) {
	c := core.NewBuffer(HistoryCanvasW, HistoryCanvasH)
	hits := DrawHistory(c, c.Rect(), fullHistory())

	if len(hits) != 11 {
		t.Fatalf("DrawHistory reported %d hits, want one per chart panel (11)", len(hits))
	}
	for _, h := range hits {
		if len(h.Series) == 0 {
			t.Errorf("%s reported a hit with no series", h.Title)
		}
		if h.Plot.X < 0 || h.Plot.Y < 0 || h.Plot.Right() > HistoryCanvasW || h.Plot.Bottom() > HistoryCanvasH {
			t.Errorf("%s plot %+v falls outside the canvas", h.Title, h.Plot)
		}
	}
}

// drawLatencyHistory draws History with the given latency samples and returns
// the latency plot's hit and its topmost axis label.
func drawLatencyHistory(t *testing.T, width int, values ...float64) (*core.Buffer, charts.PlotHit, string) {
	t.Helper()
	v := fullHistory()
	v.DatabaseIO = testSeries("ms/Read", values...)
	c := core.NewBuffer(width, HistoryCanvasH)
	for _, h := range DrawHistory(c, c.Rect(), v) {
		if len(h.Series) == 1 && h.Series[0].Label == "ms/Read" {
			return c, h, strings.TrimSpace(c.Text(0, h.Plot.Y, h.Plot.X))
		}
	}
	t.Fatal("no latency plot was reported")
	return nil, charts.PlotHit{}, ""
}

// barCells counts the cells of a bucket's plot column holding a bar glyph.
func barCells(c *core.Buffer, h charts.PlotHit, bucket int) int {
	x := charts.ColumnAt(h.Plot, bucket, charts.BucketCount(h.Series))
	n := 0
	for y := h.Plot.Y; y < h.Plot.Bottom(); y++ {
		if strings.ContainsAny(c.Text(x, y, 1), "▁▂▃▄▅▆▇█") {
			n++
		}
	}
	return n
}

// The axis follows the data at every magnitude: on a fixed range,
// sub-millisecond latency drew flat and anything above it was clipped.
func TestHistoryLatencyAxisAcrossMagnitudes(t *testing.T) {
	for _, tc := range []struct {
		value float64
		top   string
	}{
		{0, "1.0"}, {0.001, "0.001"}, {0.005, "0.005"}, {0.01, "0.01"}, {0.05, "0.05"},
		{0.1, "0.10"}, {1, "1.0"}, {10, "10"}, {50, "50"}, {100, "100"}, {1000, "1.0K"},
	} {
		t.Run(fmt.Sprint(tc.value), func(t *testing.T) {
			c, h, axis := drawLatencyHistory(t, HistoryCanvasW, tc.value, math.NaN(), tc.value)
			if !strings.HasPrefix(axis, tc.top) {
				t.Errorf("top axis label = %q, want %q", axis, tc.top)
			}
			if got := barCells(c, h, 2); (got > 0) != (tc.value > 0) {
				t.Errorf("a %v ms sample drew %d bar cells", tc.value, got)
			}
		})
	}
}

// A retained outlier fits the axis rather than being clipped, the same data
// picks the same scale at any width, and an unavailable sample stays a gap.
func TestHistoryLatencyOutlierResizeAndGap(t *testing.T) {
	for _, width := range []int{120, HistoryCanvasW, 180} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			c, h, axis := drawLatencyHistory(t, width, 0.01, math.NaN(), 400)
			if !strings.HasPrefix(axis, "400") {
				t.Errorf("top axis label = %q, want the 400 ms outlier", axis)
			}
			if !math.IsNaN(h.Series[0].Values[1]) {
				t.Error("the unavailable sample was changed")
			}
			if got := barCells(c, h, 1); got != 0 {
				t.Errorf("the gap drew %d bar cells", got)
			}
			if got := barCells(c, h, 2); got != h.Plot.H {
				t.Errorf("the outlier drew %d of %d cells", got, h.Plot.H)
			}
		})
	}
}

// The rightmost column of a plot is the newest bucket, and a column left of
// the data reports no bucket at all.
func TestDrawHistoryHitBucketMapsColumnsToSamples(t *testing.T) {
	c := core.NewBuffer(HistoryCanvasW, HistoryCanvasH)
	hits := DrawHistory(c, c.Rect(), fullHistory())
	h := hits[0]

	buckets := charts.BucketCount(h.Series)
	if got := h.Bucket(h.Plot.Right() - 1); got != buckets-1 {
		t.Errorf("rightmost column = bucket %d, want the newest (%d)", got, buckets-1)
	}
	if got := h.Bucket(h.Plot.X - 1); got != -1 {
		t.Errorf("a column outside the plot = bucket %d, want -1", got)
	}
	if buckets < h.Plot.W {
		if got := h.Bucket(h.Plot.X); got != -1 {
			t.Errorf("a column predating the data = bucket %d, want -1", got)
		}
	}
}

func fullTempDB() TempDBView {
	return TempDBView{
		Header:       Header{Instance: "SQLDEMO01", SampleTime: "20:05:00", Resolution: "30 sec"},
		Space:        testSeries("Version store MB", 1, 2, 3),
		TempTables:   testSeries("Active temp tables", 8, 9),
		VersionTx:    testSeries("Snapshot transactions", 0, 1),
		VersionRates: testSeries("Generation KB/sec", 10, 20),
		ObjectSpace:  testSeries("Local temp tables", 0.5, 0.6),
		ObjectCounts: BarPanel{Bars: []charts.Bar{{Label: "Local temp tables", Value: 8, Color: tcell.NewRGBColor(3, 3, 3)}}},
		Files: BarPanel{Bars: []charts.Bar{
			{Label: "tempdev", Parts: []charts.BarPart{{Value: 4, Color: tcell.NewRGBColor(4, 4, 4)}, {Value: 68, Color: tcell.NewRGBColor(5, 5, 5)}}},
		}},
		FileNote: "2 data files for 8 cores — one file per core up to 8 is the usual recommendation.",
		Sessions: []SessionRow{
			{Session: "57", Login: "sa", Host: "APP01", Application: "loadtest", UserMB: "3.00", InternalMB: "1.00", TotalMB: "4.00"},
		},
	}
}

func TestDrawTempDBDrawsEverySection(t *testing.T) {
	c := core.NewBuffer(TempDBCanvasW, TempDBCanvasH)
	DrawTempDB(c, c.Rect(), fullTempDB())
	rows := c.Rows()

	for _, want := range []string{
		"TEMPDB SPACE", "TEMPDB ACTIVITY", "TEMP TABLES", "VERSION STORE TRANSACTIONS",
		"TEMPDB OBJECTS", "OBJECT COUNT", "TEMPDB FILES", "TEMPDB SESSION USAGE",
	} {
		if !rowsContain(rows, want) {
			t.Errorf("the TempDB dashboard is missing %q", want)
		}
	}
	// The advisory is a recommendation, and it has to survive the panel it
	// shares a body with rather than being overdrawn by the bars.
	if !rowsContain(rows, "one file per core") {
		t.Error("the file advisory was not drawn")
	}
}

// The session grid is the one place this dashboard reports rows rather than
// levels: the headings and the row have to line up in the same columns.
func TestDrawTempDBSessionGrid(t *testing.T) {
	c := core.NewBuffer(TempDBCanvasW, TempDBCanvasH)
	DrawTempDB(c, c.Rect(), fullTempDB())
	rows := c.Rows()

	head, row := -1, -1
	for i, r := range rows {
		if strings.Contains(r, "Application") && strings.Contains(r, "Internal MB") {
			head = i
		}
		if strings.Contains(r, "loadtest") {
			row = i
		}
	}
	if head < 0 || row != head+1 {
		t.Fatalf("grid heading at row %d, session at row %d — want the session directly under the heading", head, row)
	}
	if strings.Index(rows[row], "APP01") != strings.Index(rows[head], "Host") {
		t.Errorf("the Host column and its heading are not in the same place:\n%q\n%q", rows[head], rows[row])
	}
	for _, field := range []struct {
		start int
		value string
	}{{7, "57"}, {10, "sa"}, {30, "APP01"}, {50, "loadtest"}, {90, "3.00"}, {103, "1.00"}, {114, "4.00"}} {
		if got := rows[row][field.start : field.start+len(field.value)]; got != field.value {
			t.Errorf("session field at %d = %q, want %q", field.start, got, field.value)
		}
	}
}

func TestDrawTempDBNativeSectionsAndPlotsUseTheSameGeometry(t *testing.T) {
	b := core.NewBuffer(160, 76)
	hits := DrawTempDB(b, core.Rect{X: 3, Y: 2, W: 150, H: 68}, fullTempDB())
	for y, title := range map[int]string{
		3: "TEMPDB SPACE", 18: "TEMPDB ACTIVITY", 33: "TEMPDB OBJECTS",
		48: "TEMPDB FILES", 57: "TEMPDB SESSION USAGE",
	} {
		if !strings.Contains(b.Row(y), title) {
			t.Fatalf("section at %d = %q, want %q", y, b.Row(y), title)
		}
	}
	if len(hits) != 5 {
		t.Fatalf("got %d hits, want only the five time-series plots", len(hits))
	}
	for _, hit := range hits {
		if hit.TimeRow.H != 1 || hit.TimeRow.Y != hit.Plot.Bottom() ||
			hit.Snapshot || hit.Bucket(hit.Plot.Right()-1) != charts.BucketCount(hit.Series)-1 {
			t.Fatalf("plot/readout geometry diverged for %q: %+v", hit.Title, hit)
		}
	}
	b = core.NewBuffer(160, 76)
	hits = DrawTempDB(b, core.Rect{X: 3, Y: 2, W: 40, H: 68}, fullTempDB())
	if len(hits) != 3 || hits[1].Title != "TEMP TABLES" ||
		rowsContain(b.Rows(), "VERSION GENERATION") {
		t.Fatalf("narrow sections did not retain only their first readable panel: %+v", hits)
	}
}

func TestDrawTempDBKeepsEveryDisplayedFileAndSession(t *testing.T) {
	for _, fileCount := range []int{9, 12} {
		for _, note := range []string{"", "file advisory"} {
			v := fullTempDB()
			v.FileNote = note
			v.Files.Bars = make([]charts.Bar, fileCount)
			for i := range v.Files.Bars {
				v.Files.Bars[i] = charts.Bar{Label: fmt.Sprintf("temp-%02d", i), Value: 1}
			}
			v.Files.Bars[fileCount-1].Label = "templog (log)"
			v.Sessions = make([]SessionRow, 10)
			for i := range v.Sessions {
				v.Sessions[i] = SessionRow{Session: strconv.Itoa(70 + i), Application: fmt.Sprintf("session-%02d", i)}
			}
			b := core.NewBuffer(150, TempDBHeight(v))
			DrawTempDB(b, b.Rect(), v)
			for _, text := range []string{"templog (log)", "TEMPDB SESSION USAGE", "session-09"} {
				if !rowsContain(b.Rows(), text) {
					t.Fatalf("%d files, advisory %q: lost %q", fileCount, note, text)
				}
			}
			if note != "" && !rowsContain(b.Rows(), note) {
				t.Fatal("the last file overwrote its advisory")
			}
		}
	}
}

// Nothing holding tempdb space says so, rather than leaving an empty box the
// reader can't tell from a grid that failed to load.
func TestDrawTempDBEmptySessionGrid(t *testing.T) {
	v := fullTempDB()
	v.Sessions = nil
	c := core.NewBuffer(TempDBCanvasW, TempDBCanvasH)
	DrawTempDB(c, c.Rect(), v)

	if !rowsContain(c.Rows(), "No session is holding tempdb space.") {
		t.Error("an empty session grid drew no explanation")
	}
}

func TestDrawTempDBEmptyViewDrawsChrome(t *testing.T) {
	c := core.NewBuffer(TempDBCanvasW, TempDBCanvasH)
	hits := DrawTempDB(c, c.Rect(), TempDBView{})

	if !rowsContain(c.Rows(), "TEMPDB SESSION USAGE") {
		t.Error("an empty TempDB view drew no sections")
	}
	if len(hits) != 0 {
		t.Errorf("an empty view reported %d chart hits, want none", len(hits))
	}
}

// -- the Instance dashboard ---------------------------------------------------

func fullInstance() InstanceView {
	return InstanceView{
		Header:       Header{Instance: "t-qmi-01", SampleTime: "01:42:15", Resolution: "15 sec"},
		Interval:     15 * time.Second,
		Times:        []string{"01:42:00", "01:42:15"},
		Shape:        []charts.KPI{{Label: "SKU", Value: "GeneralPurpose"}, {Label: "vCores", Value: "4"}},
		CPU:          testSeries("CPU %", 1.5, 2.5),
		CPUKPIs:      []charts.KPI{{Label: "CPU %", Value: "2.5"}},
		Storage:      testSeries("Storage used MB", 190, 192),
		StorageScale: charts.Scale{Min: 0, Max: 65536},
		StorageKPIs:  []charts.KPI{{Label: "Reserved", Value: "65,536 MB"}},
		IORequests:   testSeries("IO requests/sec", 2, 10),
		IOBytes:      testSeries("Bytes read/sec", 0, 102400),
		IOKPIs:       []charts.KPI{{Label: "Local IOPS limit", Value: "6,000"}},
		Limits: []LimitRow{
			{Label: "Instance CPU cap", Value: "100 %"},
			{Label: "Max worker threads", Value: "1,220"},
			{Label: "Working set limit", Value: "not set"},
		},
	}
}

func TestDrawInstanceDrawsEverySection(t *testing.T) {
	c := core.NewBuffer(InstanceCanvasW, InstanceCanvasH)
	DrawInstance(c, c.Rect(), fullInstance())
	rows := c.Rows()

	for _, want := range []string{
		"INSTANCE", "CPU %", "INSTANCE STORAGE", "STORAGE USED",
		"INSTANCE IO", "IO REQUESTS/SEC", "IO BYTES/SEC", "INSTANCE LIMITS",
	} {
		if !rowsContain(rows, want) {
			t.Errorf("the Instance dashboard is missing %q", want)
		}
	}
	// The instance's shape rides on the first section's bar rather than a
	// strip of its own — three static facts do not earn a line.
	if !rowsContain(rows, "GeneralPurpose") {
		t.Error("the instance's SKU was not drawn")
	}
	for _, want := range []string{"Instance CPU cap", "100 %", "not set"} {
		if !rowsContain(rows, want) {
			t.Errorf("the limits grid is missing %q", want)
		}
	}
}

// The storage axis is the reserved quota, not the data's own high-water mark:
// 192 MB used of 65,536 MB has to draw as a sliver, because that is what it is.
func TestDrawInstanceStorageAxisIsTheQuota(t *testing.T) {
	c := core.NewBuffer(InstanceCanvasW, InstanceCanvasH)
	DrawInstance(c, c.Rect(), fullInstance())
	if !rowsContain(c.Rows(), "65.5K") {
		t.Error("the storage chart's axis does not reach the reserved quota")
	}
	// The CPU axis is fixed at 0-100 for the same reason in reverse: an
	// auto-scaled percentage makes a 2% idle instance look busy.
	if !rowsContain(c.Rows(), "100") {
		t.Error("the CPU chart's axis is not fixed at 100 %")
	}
}

// The canvas is sized from the section spec it draws: a section added or
// resized without its canvas would be scrolled off or leave a blank tail.
func TestInstanceCanvasHeightIsItsSections(t *testing.T) {
	if got := instanceSections(fullInstance()).Height(); got != InstanceCanvasH {
		t.Errorf("Instance sections are %d rows tall, InstanceCanvasH is %d", got, InstanceCanvasH)
	}
}

// A grid with nothing in it says so, rather than leaving an empty box the
// reader cannot tell from one that failed to load.
func TestDrawInstanceEmptyViewDrawsChrome(t *testing.T) {
	c := core.NewBuffer(InstanceCanvasW, InstanceCanvasH)
	hits := DrawInstance(c, c.Rect(), InstanceView{})

	if !rowsContain(c.Rows(), "INSTANCE LIMITS") {
		t.Error("an empty Instance view drew no sections")
	}
	if !rowsContain(c.Rows(), "No limits reported yet.") {
		t.Error("an empty limits grid drew no explanation")
	}
	if len(hits) != 0 {
		t.Errorf("an empty view reported %d chart hits, want none", len(hits))
	}
}

// Nothing may be drawn outside the rect it was given — the canvas is blitted
// into a viewport, and a section bar that overran would stripe the panel
// around it.
func TestDrawInstanceStaysInsideItsRect(t *testing.T) {
	c := core.NewBuffer(InstanceCanvasW, InstanceCanvasH)
	r := core.Rect{X: 2, Y: 1, W: InstanceCanvasW - 4, H: InstanceCanvasH - 3}
	DrawInstance(c, r, fullInstance())
	for y, row := range c.Rows() {
		if y < r.Y || y >= r.Bottom() {
			if strings.TrimSpace(row) != "" {
				t.Fatalf("row %d is outside the rect but not blank: %q", y, row)
			}
			continue
		}
		if strings.TrimSpace(string([]rune(row)[:r.X])) != "" {
			t.Fatalf("row %d has content left of the rect: %q", y, row)
		}
	}
}

// A rect too small for anything must draw nothing rather than panic.
func TestDrawInstanceTinyRect(t *testing.T) {
	c := core.NewBuffer(20, 6)
	for _, r := range []core.Rect{{}, {W: 1, H: 1}, {W: 20, H: 1}, {W: 3, H: 6}} {
		DrawInstance(c, r, fullInstance())
	}
}
