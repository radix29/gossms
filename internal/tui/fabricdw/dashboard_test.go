package fabricdw

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	fabricdata "github.com/radix29/gossms/internal/fabricdw"
	"github.com/radix29/gossms/internal/tui/dashboard"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

func testSeries(label string, values ...float64) []charts.Series {
	return []charts.Series{{Label: label, Color: tcell.NewRGBColor(9, 9, 9), Values: values}}
}

func rowsContain(rows []string, want string) bool {
	for _, row := range rows {
		if strings.Contains(row, want) {
			return true
		}
	}
	return false
}

func testFabricView(n int) FabricView {
	times := make([]time.Time, n)
	values := make([]float64, n)
	cpu, io := make([]float64, n), make([]float64, n)
	for i := range n {
		times[i] = time.Date(2026, 12, 1, 0, i, 0, 0, time.UTC)
		values[i] = float64(i)
		cpu[i] = float64(i * 100)
		io[i] = float64(i+1) * 0.00001
	}
	return FabricView{
		Header:   dashboard.Header{Instance: "Fabric test", Version: "Fabric DW"},
		Database: "Warehouse A", Capacity: "F64", Interval: time.Minute, Times: times,
		Pools: []FabricPoolView{
			{Name: "SELECT", Times: times, Series: testSeries("Usage %", values...), Used: testSeries("Used", values...)},
			{Name: "NONSELECT", Times: times, Series: testSeries("Usage %", values...), Used: testSeries("Used", values...)},
		},
		CPU:   testSeries("SELECT", cpu...),
		IO:    testSeries("Remote", io...),
		Cache: testSeries("Memory %", values...),
	}
}

func TestFabricPoolShowsUsedHistoryAndLatestLabels(t *testing.T) {
	state := NewState(Host{})
	view := state.BuildView(dashboard.Header{}, "dw", false)
	if len(view.PoolKPIs) != 2 {
		t.Fatal("only maximum usage and read optimization should be shown")
	}
	canvas := core.NewBuffer(90, FabricCanvasHeight(1, false))
	canvas.Fill(' ', theme.StylePanel())
	hits, _ := DrawFabric(canvas, canvas.Rect(), view)
	if len(hits) != 2 || hits[0].Title != "SELECT Pool Usage (%)" ||
		hits[1].Title != "SELECT Pool Vnodes Used" {
		t.Fatalf("want utilization followed by absolute vnode history, got %+v", hits)
	}
	if hits[1].Plot.Y <= hits[0].TimeRow.Y || hits[1].TimeRow.Y >= canvas.Rect().Bottom() {
		t.Fatal("vnode history overlaps utilization or falls outside the canvas")
	}
	for i, labels := range [][]string{
		{"100", "80", "60", "40", "20", "0.0"},
		{"1.0", "0.80", "0.60", "0.40", "0.20", "0.0"},
	} {
		for y, want := range labels {
			hit := hits[i]
			row := []rune(canvas.Row(hit.Plot.Y + y))
			if got := strings.TrimSpace(string(row[:hit.Plot.X])); got != want {
				t.Errorf("%s row %d: empty-history axis = %q, want %q", hit.Title, y, got, want)
			}
		}
	}
	for _, label := range []string{"Read optimized:", "Max usage:"} {
		found := false
		for _, row := range canvas.Rows() {
			if strings.Contains(row, label) && strings.Contains(row, "N/A") {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing latest pool metadata must show N/A beside %q", label)
		}
	}
	if rowsContain(canvas.Rows(), "Pressure:") {
		t.Fatal("delayed pool pressure must not be shown")
	}
}

func TestFabricPoolYAxisLabelsMatchVnodeAndPercentBars(t *testing.T) {
	v := testFabricView(5)
	v.Pools = v.Pools[:1]
	v.Pools[0].Series = testSeries("Usage %", 0, 25, 50, 75, 100)
	for _, width := range []int{32, 90} {
		c := core.NewBuffer(width, FabricCanvasHeight(1, false))
		c.Fill(' ', theme.StylePanel())
		hits, _ := DrawFabric(c, c.Rect(), v)
		if len(hits) != 2 {
			t.Fatalf("width %d: got %d charts, want percent and count", width, len(hits))
		}
		for i, hit := range hits {
			if hit.Plot.H != 6 {
				t.Fatalf("%s: plot height = %d, want screenshot's six rows", hit.Title, hit.Plot.H)
			}
			labels := []string{"4.0", "3.2", "2.4", "1.6", "0.80", "0.0"}
			value, x := 1.0, -1
			if i == 0 {
				labels = []string{"100", "80", "60", "40", "20", "0.0"}
				value = 25
			}
			for y, want := range labels {
				row := []rune(c.Row(hit.Plot.Y + y))
				if got := strings.TrimSpace(string(row[:hit.Plot.X])); got != want {
					t.Errorf("width %d %s row %d: axis = %q, want %q", width, hit.Title, y, got, want)
				}
			}
			for col, got := range hit.Series[0].Values {
				if got == value {
					x = hit.Plot.X + col
					break
				}
			}
			if x < 0 {
				t.Fatalf("%s: source value %g missing", hit.Title, value)
			}
			top, style, _ := c.Get(x, hit.Plot.Y+4)
			bottom, _, _ := c.Get(x, hit.Plot.Y+5)
			if top != "▄" || bottom != "█" || style.GetForeground() != hit.Series[0].Color {
				t.Errorf("%s: quarter-scale bar changed: top=%q bottom=%q", hit.Title, top, bottom)
			}
		}
	}
}

func TestFabricWarehouseYAxisPrecision(t *testing.T) {
	for _, tc := range []struct {
		peak   float64
		labels []string
	}{
		{0.004, []string{"0.0040", "0.0032", "0.0024", "0.0016", "0.0008", "0.0000"}},
		{0.025, []string{"0.025", "0.020", "0.015", "0.010", "0.005", "0.000"}},
		{0.04, []string{"0.040", "0.032", "0.024", "0.016", "0.008", "0.000"}},
	} {
		for _, width := range []int{16, 32, 90} {
			v := testFabricView(3)
			v.WarehouseActivity = true
			v.CPU = testSeries("CPU", tc.peak, tc.peak, tc.peak)
			v.IO = testSeries("Read MB", tc.peak, tc.peak, tc.peak)
			c := core.NewBuffer(width, FabricCanvasHeight(0, true))
			c.Fill(' ', theme.StylePanel())
			hits, _ := DrawFabric(c, c.Rect(), v)
			if len(hits) != 3 {
				t.Fatalf("width %d: got %d charts, want 3", width, len(hits))
			}
			for _, hit := range hits[:2] {
				if hit.Plot.H != len(tc.labels) {
					t.Fatalf("%s: plot height = %d, want %d", hit.Title, hit.Plot.H, len(tc.labels))
				}
				for y, want := range tc.labels {
					row := []rune(c.Row(hit.Plot.Y + y))
					if got := strings.TrimSpace(string(row[:hit.Plot.X])); got != want {
						t.Errorf("peak %g width %d %s row %d: axis = %q, want %q",
							tc.peak, width, hit.Title, y, got, want)
					}
				}
			}
		}
	}
}

func TestFabricPoolMetadataAndVnodesFollowSelection(t *testing.T) {
	state := NewState(Host{})
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	state.Snapshot = &fabricdata.FabricSnapshot{
		Window: fabricdata.FabricWindow{Interval: Interval},
		Times:  []time.Time{at, at.Add(Interval), at.Add(2 * Interval)},
		Pools: []fabricdata.FabricPool{
			{Name: "SELECT", Times: []time.Time{at, at.Add(Interval), at.Add(2 * Interval)}, Usage: []float64{25, 0, math.NaN()}, Used: []float64{512, 0, math.NaN()}},
			{Name: "custom", Times: []time.Time{at, at.Add(Interval), at.Add(2 * Interval)}, Usage: []float64{75, 0, math.NaN()}, Used: []float64{12, 0, math.NaN()}},
		},
		PoolMetadata: map[string]fabricdata.FabricPoolMetadata{
			"SELECT":      {OptimizedForReads: new(true), MaxResourcePercentage: new(float64(0))},
			"custom":      {OptimizedForReads: new(false), MaxResourcePercentage: new(float64(80))},
			"latest-only": {OptimizedForReads: new(true)},
		},
	}
	for _, tc := range []struct {
		pool       string
		used       float64
		properties []string
	}{
		{"SELECT", 512, []string{"0%", "Yes"}},
		{"custom", 12, []string{"80%", "No"}},
		{"missing", math.NaN(), []string{"N/A", "N/A"}},
	} {
		state.Pool = tc.pool
		view := state.BuildView(dashboard.Header{}, "dw", false)
		values := view.Pools[0].Used[0].Values
		if view.Pools[0].Name != tc.pool ||
			(math.IsNaN(tc.used) && len(values) != 0) || (!math.IsNaN(tc.used) && (len(values) != 3 || values[0] != tc.used)) {
			t.Fatalf("%s: wrong selected-pool vnode history: %v", tc.pool, values)
		}
		if !math.IsNaN(tc.used) && (values[1] != 0 || !math.IsNaN(values[2])) {
			t.Fatal("vnode history lost measured zero or a missing bucket")
		}
		if all := view.charts(); all[0].chart.Scale.Max != 100 || all[1].chart.Scale.Max == 100 {
			t.Fatal("absolute vnode count inherited the percent axis")
		}
		for i, want := range tc.properties {
			if view.PoolKPIs[i].Value != want {
				t.Fatalf("%s property %d = %q, want %q", tc.pool, i, view.PoolKPIs[i].Value, want)
			}
		}
		for _, width := range []int{32, 90} {
			canvas := core.NewBuffer(width, FabricCanvasHeight(1, false))
			canvas.Fill(' ', theme.StylePanel())
			hits, _ := DrawFabric(canvas, canvas.Rect(), view)
			if len(hits) != 2 || hits[0].Plot.X != hits[1].Plot.X ||
				hits[1].TimeRow.Y >= canvas.Rect().Bottom() {
				t.Fatalf("%s width %d: second chart is clipped or misaligned", tc.pool, width)
			}
			for i, kpi := range view.PoolKPIs {
				if width < 90 {
					continue
				}
				row := canvas.Rows()[1]
				found := strings.Contains(row, kpi.Label) && strings.Contains(row, tc.properties[i])
				if !found {
					t.Fatalf("%s width %d: missing readable property %q", tc.pool, width, kpi.Label)
				}
			}
		}
	}
	state.Snapshot.Pools = nil
	if !slices.Contains(state.PoolNames(), "latest-only") {
		t.Fatal("a pool with latest metadata but no historical rows is not selectable")
	}
}

func TestFabricVnodesPinUsesItsOwnSourceBucketAndPoolDetails(t *testing.T) {
	state := NewState(Host{})
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	const count = 120
	times, percent, used := make([]time.Time, count), make([]float64, count), make([]float64, count)
	for i := range times {
		times[i] = at.Add(time.Duration(i) * Interval)
	}
	percent[0], used[count-1] = 100, 512
	state.Snapshot = &fabricdata.FabricSnapshot{
		Window: fabricdata.FabricWindow{Interval: Interval},
		Times:  times,
		Pools: []fabricdata.FabricPool{{Name: "SELECT", Times: times, Usage: percent, Used: used,
			Available: make([]float64, count), CacheVnodes: make([]bool, count)}},
		Details: make([][]fabricdata.FabricDetail, count),
	}
	state.Snapshot.Details[count-1] = []fabricdata.FabricDetail{
		{Group: "pool:SELECT", Label: "Selected pool detail", Value: "kept"},
		{Group: "pool:NONSELECT", Label: "Other pool detail", Value: "excluded"},
	}
	view := state.BuildView(dashboard.Header{}, "dw", false)
	canvas := core.NewBuffer(32, FabricCanvasHeight(1, false))
	hits, buckets := DrawFabric(canvas, canvas.Rect(), view)
	state.Buckets = buckets
	hit := hits[1]
	pin := charts.PinAt(hits, &core.Viewport{View: canvas.Rect()}, hit.Plot.Right()-1, hit.Plot.Y,
		func(i int) string { return state.DisplayTime(hit.Title, i) })
	if pin == nil || pin.Chart != hit.Title || pin.Time != times[count-1].Format(time.RFC3339Nano) ||
		hit.Value(hit.Series[0], hit.Bucket(hit.Plot.Right()-1)) != 512 {
		t.Fatalf("absolute vnode peak used another chart's bucket or value: %+v", pin)
	}
	state.PinDetails(pin)
	selected := false
	for _, row := range pin.Rows {
		selected = selected || (row.Label == "Vnodes used" && row.Value == "512")
		if row.Label == "Other pool detail" {
			t.Fatal("vnode pin includes another pool's details")
		}
	}
	if !selected {
		t.Fatal("vnode pin lost the exact source event value")
	}
}

func TestFabricHeaderLabelsAndValuesUseSharedChromeStyles(t *testing.T) {
	v := testFabricView(3)
	v.Header.SampleTime, v.Header.Resolution = "12:34:56", "15 min"
	v.Header.Paused = true
	c := core.NewBuffer(160, FabricHeaderHeight)
	c.Fill(' ', theme.StylePanel())
	DrawFabricHeader(c, c.Rect(), v)
	for _, field := range []struct {
		y            int
		label, value string
	}{
		{0, "", v.Header.Instance + " (" + v.Header.Version + ")"},
		{0, "Refresh time: ", "PAUSED  12:34:56"},
		{1, "Period: ", "01 Dec 00:00 +00:00 - 01 Dec 00:03 +00:00"},
	} {
		row := c.Rows()[field.y]
		index := strings.Index(row, field.label+field.value)
		if index < 0 {
			t.Fatalf("missing header field %q", field.label+field.value)
		}
		x := core.DisplayWidth(row[:index])
		for offset := range core.DisplayWidth(field.label + field.value) {
			want := theme.StyleChartSectionText()
			if offset >= core.DisplayWidth(field.label) {
				want = theme.StyleChartSection().Bold(true)
			}
			_, style, _ := c.Get(x+offset, field.y)
			if style != want {
				t.Fatalf("%s column %d: want the shared chrome's label/value style", field.label, offset)
			}
		}
	}
	for _, duplicate := range []string{"Server:", "Warehouse:", "History:", "Bucket:", "Refresh:", "15 min/bucket"} {
		if strings.Contains(strings.Join(c.Rows(), "\n"), duplicate) {
			t.Fatalf("shared header contains an unwanted label or repeated control: %s", duplicate)
		}
	}
}

func TestFabricHeaderTitleStyleChangesOnlyFirstRow(t *testing.T) {
	v := testFabricView(3)
	v.Header.SampleTime, v.Header.Paused = "12:34:56", true
	for _, status := range []string{"", "Pool: permission denied"} {
		v.Header.Status = status
		for _, height := range []int{0, 1, FabricHeaderHeight} {
			for _, titleStyle := range []tcell.Style{theme.StyleTitleInactive(), theme.StyleTitleActive()} {
				before, after := core.NewBuffer(160, height), core.NewBuffer(160, height)
				DrawFabricHeader(before, before.Rect(), v)
				DrawFabricHeader(after, after.Rect(), v, titleStyle)
				if !slices.Equal(before.Rows(), after.Rows()) {
					t.Fatal("the title style changed the header text")
				}
				for y := range height {
					for x := range 160 {
						_, got, _ := after.Get(x, y)
						_, want, _ := before.Get(x, y)
						if y == 0 {
							want = titleStyle
						}
						if got != want {
							t.Fatalf("status %q height %d: style at %d,%d = %v, want %v",
								status, height, x, y, got, want)
						}
					}
				}
			}
		}
	}
}

func TestFabricHeaderRefreshTimeLabelRequiresSampleTime(t *testing.T) {
	for _, paused := range []bool{false, true} {
		for _, sample := range []string{"", "12:34:56"} {
			v := testFabricView(3)
			v.Header.SampleTime, v.Header.Paused = sample, paused
			c := core.NewBuffer(160, FabricHeaderHeight)
			c.Fill(' ', theme.StylePanel())
			DrawFabricHeader(c, c.Rect(), v)
			row := c.Rows()[0]
			if strings.Contains(row, "Refresh time: ") != (sample != "") {
				t.Fatalf("sample %q, paused %v: unexpected refresh-time label: %q", sample, paused, row)
			}
			if sample != "" && !strings.HasSuffix(row, sample+" ") {
				t.Fatal("refresh time is no longer right-aligned")
			}
			if strings.Contains(row, "PAUSED") != paused {
				t.Fatal("refresh-time label changed the paused marker")
			}
		}
	}
}

func TestFabricHeaderPeriodOmitsYearAndKeepsOffsets(t *testing.T) {
	v := testFabricView(3)
	zone := time.FixedZone("local", 60*60)
	v.Times = []time.Time{
		time.Date(2026, 12, 2, 10, 0, 0, 0, zone),
		time.Date(2026, 12, 3, 9, 45, 0, 0, zone),
	}
	v.Interval = 15 * time.Minute
	c := core.NewBuffer(160, FabricHeaderHeight)
	c.Fill(' ', theme.StylePanel())
	DrawFabricHeader(c, c.Rect(), v)
	want := "Period: 02 Dec 10:00 +01:00 - 03 Dec 10:00 +01:00"
	if got := strings.TrimSpace(c.Rows()[1]); got != want {
		t.Fatalf("period = %q, want %q", got, want)
	}
	if strings.Contains(c.Rows()[1], "latest 15 min excluded") {
		t.Fatal("period metadata still contains the relocated ingestion note")
	}
}

func TestFabricHeaderKeepsPausedTimestampClearOfStatus(t *testing.T) {
	v := testFabricView(3)
	v.Header.SampleTime, v.Header.Paused = "12:34:56", true
	v.Header.Status = "Pool: permission denied"
	c := core.NewBuffer(160, FabricHeaderHeight)
	c.Fill(' ', theme.StylePanel())
	DrawFabricHeader(c, c.Rect(), v)
	if !strings.Contains(c.Rows()[0], "PAUSED  12:34:56") ||
		strings.Contains(c.Rows()[0], v.Header.Status) || !strings.Contains(c.Rows()[1], v.Header.Status) {
		t.Fatal("collector status overwrote the paused timestamp instead of using the range/status row")
	}
}

func TestFabricLabelsRemainReadableInAllPalettes(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	luminance := func(color tcell.Color) float64 {
		r, g, b := color.RGB()
		total := 0.0
		for i, channel := range []int32{r, g, b} {
			v := float64(channel) / 255
			if v <= 0.04045 {
				v /= 12.92
			} else {
				v = math.Pow((v+0.055)/1.055, 2.4)
			}
			total += v * []float64{0.2126, 0.7152, 0.0722}[i]
		}
		return total
	}
	readable := func(t *testing.T, c *core.Buffer, x, y int, floor float64) {
		t.Helper()
		_, style, _ := c.Get(x, y)
		a, b := luminance(style.GetForeground()), luminance(style.GetBackground())
		ratio := (max(a, b) + 0.05) / (min(a, b) + 0.05)
		if ratio < floor {
			t.Fatalf("label contrast %.2f:1 is below %.2f:1", ratio, floor)
		}
	}
	for name, palette := range map[string]theme.Palette{
		"Dark": theme.Default, "Light": theme.Light, "MC": theme.MC, "MC Retro": theme.MCRetro, "Classic": theme.Classic, "Norton": theme.Norton,
	} {
		t.Run(name, func(t *testing.T) {
			theme.SetPalette(palette)
			floor := 4.5
			if name == "MC" {
				floor = 3.58
			}
			v := testFabricView(3)
			v.Header.SampleTime, v.Header.Paused = "12:34:56", true
			var c *core.Buffer
			for _, status := range []string{"", "Pool: permission denied"} {
				v.Header.Status = status
				for _, height := range []int{1, FabricHeaderHeight} {
					c = core.NewBuffer(160, height)
					c.Fill(' ', theme.StylePanel())
					DrawFabricHeader(c, c.Rect(), v)
					for y, row := range c.Rows() {
						for x, char := range row {
							if char != ' ' {
								readable(t, c, x, y, floor)
							}
						}
					}
				}
			}
			v.PoolStatus, v.RequestStatus = "No pool rows in window", "Unavailable: request access denied"
			for _, warehouse := range []bool{false, true} {
				v.WarehouseActivity = warehouse
				c = core.NewBuffer(160, FabricCanvasHeight(len(v.Pools), warehouse))
				c.Fill(' ', theme.StylePanel())
				DrawFabric(c, c.Rect(), v)
				readable(t, c, 1, 0, floor)
			}
		})
	}
}

func TestFabricHeaderReservesSpaceForHostControls(t *testing.T) {
	for _, status := range []string{"", strings.Repeat("read failed ", 12)} {
		v := testFabricView(3)
		v.Header.Status, v.HeaderRight = status, 10
		c := core.NewBuffer(40, 2)
		DrawFabricHeader(c, c.Rect(), v)
		for x := 30; x < 40; x++ {
			if text, _, _ := c.Get(x, 1); text != " " {
				t.Fatal("Period or status text overlaps the reserved Refresh area")
			}
		}
	}
}

func TestFabricHeaderValuesFollowPaletteAndStayClipped(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	for _, width := range []int{32, 90, 160} {
		v := testFabricView(3)
		v.Header.Instance = "finance-prod"
		v.Header.Status = ""
		for _, green := range []bool{false, true} {
			p := saved
			if green {
				p.ChartHeading = p.ChartYellow
			}
			theme.SetPalette(p)
			c := core.NewBuffer(width+6, 18)
			c.Fill('!', theme.StylePanel())
			r := core.Rect{X: 3, Y: 2, W: width, H: 14}
			DrawFabricHeader(c, r, v)
			if !strings.HasPrefix(c.Rows()[r.Y][r.X+1:], "finance-prod (Fabric DW)") {
				t.Fatalf("missing readable server header at width %d: %v", width, c.Rows()[r.Y:r.Y+2])
			}
			for _, pos := range []struct{ x, y int }{
				{r.X + 1, r.Y},
			} {
				_, style, _ := c.Get(pos.x, pos.y)
				if style != theme.StyleChartSection().Bold(true) {
					t.Fatal("name is not using emphasis paired with the current header background")
				}
			}
			v.Header.Instance = strings.Repeat("LongName", 30)
			v.Database = strings.Repeat("LongDatabase", 30)
			DrawFabricHeader(c, r, v)
			for _, y := range []int{r.Y, r.Y + 1} {
				for _, x := range []int{r.X - 1, r.Right()} {
					if value, _, _ := c.Get(x, y); value != "!" {
						t.Fatal("long header name escaped the dashboard bounds")
					}
				}
			}
			v = testFabricView(3)
			v.Header.Instance = "finance-prod"
		}
	}
}

func TestFabricSectionHeadingsAreLocalAndUseNativeSectionStyle(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	for _, palette := range []theme.Palette{theme.Default, theme.Light, theme.MC, theme.MCRetro, theme.Classic, theme.Norton} {
		theme.SetPalette(palette)
		for _, warehouse := range []bool{false, true} {
			v := testFabricView(3)
			v.WarehouseActivity = warehouse
			c := core.NewBuffer(110, FabricCanvasHeight(len(v.Pools), warehouse))
			c.Fill(' ', theme.StylePanel())
			hits, _ := DrawFabric(c, c.Rect(), v)
			if rowsContain(c.Rows(), "Warehouse: Warehouse A") != warehouse {
				t.Fatal("Warehouse heading must appear only in Warehouse Activity")
			}
			heading, firstChart := "Pool capacity: F64", "SELECT Pool Usage (%)"
			if warehouse {
				heading, firstChart = "Warehouse: Warehouse A", "CPU Allocation"
			}
			if !strings.Contains(c.Rows()[0], heading) || !strings.Contains(c.Rows()[1], firstChart) {
				t.Fatal("section heading must start without a blank row and immediately precede its chart")
			}
			for x := range c.Rect().W {
				if _, style, _ := c.Get(x, 0); style != theme.StyleChartSection() {
					t.Fatal("heading does not use the native section bar surface")
				}
			}
			if last := hits[len(hits)-1]; last.TimeRow.Y >= c.Rect().Bottom() {
				t.Fatal("heading clipped the last chart's time axis")
			}
			v.RequestStatus = "Unavailable: request access denied"
			v.PoolStatus = v.RequestStatus
			c.Fill(' ', theme.StylePanel())
			hits, _ = DrawFabric(c, c.Rect(), v)
			if !strings.Contains(c.Rows()[0], v.RequestStatus) ||
				!strings.Contains(c.Rows()[1], heading) ||
				!strings.Contains(c.Rows()[2], firstChart) {
				t.Fatal("source warnings must not be hidden or separate the heading from its chart")
			}
			if last := hits[len(hits)-1]; last.TimeRow.Y >= c.Rect().Bottom() {
				t.Fatal("source warning clipped the last chart's time axis")
			}
		}
	}
}

func TestFabricLoadedHeaderKeepsIdentificationSeparateFromRefresh(t *testing.T) {
	for _, width := range []int{55, 110} {
		for _, paused := range []bool{false, true} {
			v := testFabricView(3)
			v.Header.Instance, v.Header.Status = "finance-prod", ""
			v.Header.SampleTime, v.Header.Resolution, v.Header.Paused = "12:34:56 +01:00", "15 min", paused
			c := core.NewBuffer(width+6, 8)
			r := core.Rect{X: 3, Y: 2, W: width, H: FabricHeaderHeight}
			DrawFabricHeader(c, r, v)
			row := c.Row(r.Y)
			if !strings.HasPrefix(row[r.X+1:], "finance-prod") ||
				!strings.Contains(row, v.Header.SampleTime) ||
				strings.Contains(row, "PAUSED") != paused ||
				strings.Contains(row, "Refresh time:") != (width == 110) {
				t.Fatalf("width=%d paused=%v: header fields overlap or disappear: %q", width, paused, row)
			}
		}
	}
}

func TestFabricChartsAlignPlotsAcrossTheFullWidth(t *testing.T) {
	v := testFabricView(30)
	for _, warehouse := range []bool{false, true} {
		v.WarehouseActivity = warehouse
		for _, width := range []int{32, 90, 160} {
			c := core.NewBuffer(width, FabricCanvasHeight(len(v.Pools), warehouse))
			c.Fill(' ', theme.StylePanel())
			hits, _ := DrawFabric(c, c.Rect(), v)
			wantPlots := 4
			if warehouse {
				wantPlots = 3
			}
			if len(hits) != wantPlots {
				t.Fatalf("width %d: %d plots, want %d", width, len(hits), wantPlots)
			}
			want := FabricColumns(width, v)
			for _, h := range hits {
				if h.Plot.W != want || h.Plot.X != hits[0].Plot.X || h.TimeRow.W != want {
					t.Errorf("width %d: %s plot %v, want common X=%d W=%d",
						width, h.Title, h.Plot, hits[0].Plot.X, want)
				}
			}
			if rowsContain(c.Rows(), "Warehouse Activity") || rowsContain(c.Rows(), "Pool Activity (workspace)") {
				t.Fatal("chart content repeats the tab heading")
			}
			if warehouse {
				if !rowsContain(c.Rows(), "CPU Allocation") || !rowsContain(c.Rows(), "Memory Cache Hit (% scan MB)") ||
					rowsContain(c.Rows(), "Pool Usage (%)") {
					t.Fatal("warehouse charts are missing or mixed with pool charts")
				}
			} else if !rowsContain(c.Rows(), "Pool Usage (%)") || rowsContain(c.Rows(), "CPU Allocation") {
				t.Fatal("pool charts are missing or mixed with warehouse charts")
			}
		}
	}
}

func TestFabricFitSelectsLargestStackNotLargestComponent(t *testing.T) {
	series := []charts.Series{
		{Label: "A", Values: []float64{100, 60}},
		{Label: "B", Values: []float64{0, 60}},
	}
	indices := fabricDisplayBuckets(series, 2, 1)
	if len(indices) != 1 || indices[0] != 1 {
		t.Fatalf("the 100-point component beat the 120-point real stack: %v", indices)
	}
	fitted := fabricDisplaySeries(series, 2, indices)
	if fitted[0].Values[0] != 60 || fitted[1].Values[0] != 60 {
		t.Fatal("the selected stack did not retain both values from its source")
	}
}

func TestFabricPoolStepsKeepExactNonDivisibleColumnBoundary(t *testing.T) {
	from := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	times := []time.Time{from.Add(-time.Hour), from.Add(400 * time.Second)}
	indices := fabricStepColumns(testSeries("Used", 4, 6), times, from, from.Add(time.Hour), 81)
	if indices[8] != 0 || indices[9] != 1 {
		t.Fatalf("event on the ninth column's exclusive edge appeared early: %v", indices[7:11])
	}
}

func TestFabricPoolStepsKeepFractionalColumnOverlap(t *testing.T) {
	from := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name                  string
		span, event, duration time.Duration
		columns, column       int
	}{
		{"nanosecond pulse", 10 * time.Nanosecond, 3 * time.Nanosecond, time.Nanosecond, 3, 0},
		{"microsecond source", 24 * time.Hour, 40_999_000_999_000 * time.Nanosecond, time.Minute, 1001, 474},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := []time.Time{from.Add(-time.Hour), from.Add(tc.event), from.Add(tc.event + tc.duration)}
			indices := fabricStepColumns(testSeries("Used", 0, 3, 0), events, from, from.Add(tc.span), tc.columns)
			if indices[tc.column] != 1 || indices[tc.column+1] != 1 {
				t.Fatalf("fractional boundary lost an overlapping state: %v", indices[tc.column:tc.column+2])
			}
			state := NewState(Host{})
			state.Snapshot = &fabricdata.FabricSnapshot{
				Window: fabricdata.FabricWindow{Interval: tc.span}, Times: []time.Time{from},
				Pools: []fabricdata.FabricPool{{Name: "SELECT", Times: events}},
			}
			const chart = "SELECT Pool Vnodes Used"
			state.Buckets = map[string][]int{chart: indices}
			if at := state.PoolColumnTime(chart, tc.column); !at.Equal(events[1]) {
				t.Fatalf("fractional-boundary pin is outside its original state: %s", at)
			}
		})
	}
}

func TestFabricPoolUsageAboveCapacityHasDistinctRenderedHeight(t *testing.T) {
	view := testFabricView(2)
	view.Pools[0].Series = testSeries("Usage %", 100, 150)
	canvas := core.NewBuffer(100, FabricCanvasHeight(2, false))
	canvas.Fill(' ', theme.StylePanel())
	hits, _ := DrawFabric(canvas, canvas.Rect(), view)
	hit := hits[0]
	heights := [2]int{}
	for i, x := range []int{hit.Plot.X, hit.Plot.Right() - 1} {
		for y := hit.Plot.Y; y < hit.Plot.Bottom(); y++ {
			_, style, _ := canvas.Get(x, y)
			if style.GetForeground() == hit.Series[0].Color {
				heights[i]++
			}
		}
	}
	if heights[0] >= heights[1] || view.charts()[0].chart.Scale.Max < 150 ||
		hit.Value(hit.Series[0], hit.Bucket(hit.Plot.Right()-1)) != 150 {
		t.Fatalf("100%% and 150%% were clipped to the same chart height: %v", heights)
	}
	view.WarehouseActivity = true
	if view.charts()[2].chart.Scale.Max != 100 {
		t.Fatal("pool autoscaling changed the Warehouse cache percent axis")
	}
}

func TestFabricPoolStepsHoldExactStatesAtIrregularTimestamps(t *testing.T) {
	from := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	to := from.Add(10 * time.Minute)
	times := []time.Time{from.Add(-time.Hour), from.Add(2*time.Minute + 17*time.Second),
		from.Add(6*time.Minute + 2*time.Second), from.Add(8 * time.Minute), to}
	want := []int{0, 0, 1, 1, 1, 1, 1, 2, 3, 3}
	source := testSeries("Used", 4, 6, math.NaN(), 0, 999)
	indices := fabricStepColumns(source, times, from, to, 10)
	if !slices.Equal(indices, want) {
		t.Fatalf("events were bucketized, interpolated, or included at the exclusive end: %v", indices)
	}
	display := fabricDisplaySeries(source, len(times), indices)
	for col, index := range want {
		got, value := display[0].Values[col], source[0].Values[index]
		if !(math.IsNaN(got) && math.IsNaN(value)) && got != value {
			t.Fatalf("column %d fabricated a value: got %v, want %v", col, got, value)
		}
	}
	source = testSeries("Used", 6, math.NaN(), 0, 999)
	withoutPrior := fabricStepColumns(source, times[1:], from, to, 10)
	display = fabricDisplaySeries(source, 4, withoutPrior)
	if withoutPrior[0] != -1 || withoutPrior[1] != -1 ||
		!math.IsNaN(display[0].Values[0]) || !math.IsNaN(display[0].Values[1]) {
		t.Fatal("an unknown state before the first event became measured zero")
	}
	if got := fabricStepColumns(source, times, from, to, 0); len(got) != 0 {
		t.Fatal("a zero-width plot has display columns")
	}
}

func TestFabricShortPoolActivityRemainsVisibleAcrossRefresh(t *testing.T) {
	from := time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC)
	event := time.Date(2026, 12, 8, 8, 26, 13, 0, time.UTC)
	for _, duration := range []time.Duration{time.Nanosecond, 3 * time.Minute} {
		times := []time.Time{from.Add(-time.Hour), event, event.Add(duration)}
		for minute := range 16 {
			start := from.Add(time.Duration(minute) * time.Minute)
			for _, peak := range []float64{3, 100 * 3.0 / 96} {
				source := testSeries("Pool", 0, peak, 0)
				indices := fabricStepColumns(source, times, start, start.Add(24*time.Hour), 100)
				values := fabricDisplaySeries(source, len(times), indices)[0].Values
				if !slices.Contains(values, peak) {
					t.Fatalf("duration %s, shift %dm: unchanged activity %v disappeared", duration, minute, peak)
				}
				for _, value := range values {
					if value != 0 && value != peak {
						t.Fatalf("source values were averaged: %v", value)
					}
				}
			}
		}
	}
}

func TestFabricShortPoolPeaksPinTheirOwnOriginalEvents(t *testing.T) {
	from := time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC)
	event := from.Add(8*time.Hour + 13*time.Minute + time.Second)
	events := []time.Time{from.Add(-time.Hour), event, event.Add(time.Minute), event.Add(2 * time.Minute)}
	state := NewState(Host{})
	state.Snapshot = &fabricdata.FabricSnapshot{
		Window: fabricdata.FabricWindow{From: from, To: from.Add(24 * time.Hour), Interval: 12 * time.Hour},
		Times:  []time.Time{from, from.Add(12 * time.Hour)},
		Pools: []fabricdata.FabricPool{{
			Name: "SELECT", Times: events, Used: []float64{0, 3, 6, 0},
			Available: []float64{96, 4, 100, 96}, Usage: []float64{0, 75, 6, 0},
			CacheVnodes: make([]bool, len(events)),
		}},
	}
	canvas := core.NewBuffer(40, FabricCanvasHeight(1, false))
	hits, buckets := DrawFabric(canvas, canvas.Rect(), state.BuildView(dashboard.Header{}, "dw", false))
	state.Buckets = buckets
	for chart, source := range []int{1, 2} {
		hit := hits[chart]
		column := slices.Index(buckets[hit.Title], source)
		if column < 0 {
			t.Fatalf("%s lost its short peak", hit.Title)
		}
		at := state.PoolColumnTime(hit.Title, column)
		if at.Before(events[source]) || !at.Before(events[source+1]) {
			t.Fatalf("%s pin escaped its selected event period: %s", hit.Title, at)
		}
		pin := charts.PinAt(hits, &core.Viewport{View: canvas.Rect()}, hit.Plot.X+column, hit.Plot.Y,
			func(i int) string { return state.DisplayTime(hit.Title, i) })
		if pin == nil || pin.Time != events[source].Format(time.RFC3339Nano) {
			t.Fatalf("%s pin lost the original timestamp: %+v", hit.Title, pin)
		}
		state.PinDetails(pin)
		want := []string{"3", "6"}[chart]
		if !slices.ContainsFunc(pin.Rows, func(row charts.ReadoutRow) bool {
			return row.Label == "Vnodes used" && row.Value == want
		}) {
			t.Fatalf("%s pin mixed observations: %+v", hit.Title, pin.Rows)
		}
	}
}

func TestFabricFitKeepsPeaksAndWholeSourceBuckets(t *testing.T) {
	for _, buckets := range []int{12, 72, 288} {
		for _, width := range []int{32, 110} {
			v := testFabricView(buckets)
			v.Interval, v.WarehouseActivity = 5*time.Minute, true
			a, b := make([]float64, buckets), make([]float64, buckets)
			a[0], b[1] = 200, 180
			v.CPU = []charts.Series{{Label: "A", Values: a}, {Label: "B", Values: b}}
			for i := range v.Times {
				v.Times[i] = v.Times[0].Add(time.Duration(i) * v.Interval)
			}
			c := core.NewBuffer(width, FabricCanvasHeight(0, true))
			hits, _ := DrawFabric(c, c.Rect(), v)
			hit := hits[0]
			peak := 0.0
			for col := hit.Plot.X; col < hit.Plot.Right(); col++ {
				index := hit.Bucket(col)
				first, second := hit.Value(hit.Series[0], index), hit.Value(hit.Series[1], index)
				total := first + second
				peak = max(peak, total)
				if total > 200 || first > 0 && second > 0 {
					t.Fatal("fitting synthesized a CPU sample from different source buckets")
				}
			}
			if peak != 200 {
				t.Errorf("%d buckets, width %d: original peak became %v", buckets, width, peak)
			}
			if len(hit.Series[0].Values) != hit.Plot.W || a[0] != 200 || b[1] != 180 {
				t.Fatal("fitting clipped the history or changed its source values")
			}
		}
	}
}

func TestFabricPinsPreserveUnknownAndZeroSlots(t *testing.T) {
	v := testFabricView(3)
	v.Pools[0].Series = testSeries("Usage %", math.NaN(), 0, 50)
	c := core.NewBuffer(100, FabricCanvasHeight(2, false))
	hits, buckets := DrawFabric(c, c.Rect(), v)
	vp := &core.Viewport{View: c.Rect()}
	for i, want := range []string{"n/a", "0.0", "50"} {
		mapping := buckets[hits[0].Title]
		col := slices.Index(mapping, i)
		pin := charts.PinAt(hits, vp, hits[0].Plot.X+col, hits[0].Plot.Y,
			func(i int) string { return v.Times[mapping[i]].Format(time.RFC3339) })
		if pin == nil || len(pin.Rows) != 1 || pin.Rows[0].Value != want {
			t.Fatalf("bucket %d pin = %+v, want %s", i, pin, want)
		}
		for x := col; x < len(mapping) && mapping[x] == i; x++ {
			value := hits[0].Value(hits[0].Series[0], hits[0].Bucket(hits[0].Plot.X+x))
			if (i == 0 && !math.IsNaN(value)) || (i == 1 && value != 0) || (i == 2 && value != 50) {
				t.Fatalf("expanded bucket %d column %d has a different value: %v", i, x, value)
			}
		}
	}
}

func TestFabricFitPreservesUnknownAndMeasuredZero(t *testing.T) {
	source := []charts.Series{{Values: []float64{math.NaN(), math.NaN(), math.NaN(), 0, 7, 7}}}
	indices := fabricDisplayBuckets(source, 6, 3)
	fitted := fabricDisplaySeries(source, 6, indices)
	if !math.IsNaN(fitted[0].Values[0]) || fitted[0].Values[1] != 0 || fitted[0].Values[2] != 7 {
		t.Fatal("fitting confused missing observations with measured zero or lost a peak")
	}
	if indices[1] != 3 || indices[2] != 4 || !math.IsNaN(source[0].Values[2]) {
		t.Fatal("fitting changed the source identity, tie order, or original observations")
	}
}

func TestFabricDailyPlotFillsWidthWithoutAddingHistory(t *testing.T) {
	v := testFabricView(29)
	v.Interval = 24 * time.Hour
	for i := range v.Times {
		v.Times[i] = time.Date(2026, 11, 2+i, 0, 0, 0, 0, time.UTC)
	}
	c := core.NewBuffer(160, FabricCanvasHeight(2, false))
	hits, _ := DrawFabric(c, c.Rect(), v)
	for _, h := range hits {
		if h.Plot.W != FabricColumns(160, v) || h.Column(0) != h.Plot.X {
			t.Errorf("daily plot does not fill the available width: %+v", h)
		}
	}
	header := core.NewBuffer(160, FabricHeaderHeight)
	DrawFabricHeader(header, header.Rect(), v)
	if !rowsContain(header.Rows(), "Period: 02 Nov 00:00 +00:00") ||
		!rowsContain(header.Rows(), "01 Dec 00:00 +00:00") {
		t.Fatal("header does not identify the exact range and time-zone offsets")
	}
}

func TestFabricShortHistoryKeepsPlotsBesideTheirTitles(t *testing.T) {
	for _, warehouse := range []bool{false, true} {
		for _, buckets := range []int{3, 29} {
			v := testFabricView(buckets)
			v.WarehouseActivity = warehouse
			v.MinGutter = 12
			c := core.NewBuffer(170, FabricCanvasHeight(2, warehouse)+2)
			r := core.Rect{X: 7, Y: 2, W: 160, H: FabricCanvasHeight(2, warehouse)}
			hits, _ := DrawFabric(c, r, v)
			for _, hit := range hits {
				if hit.Plot.X != r.X+1+v.MinGutter || hit.Plot.W != FabricColumns(r.W, v) {
					t.Errorf("warehouse=%t buckets=%d: %s plot=%v, want X=%d W=%d",
						warehouse, buckets, hit.Title, hit.Plot, r.X+1+v.MinGutter, FabricColumns(r.W, v))
				}
				if hit.TimeRow.X != hit.Plot.X || hit.TimeRow.W != hit.Plot.W ||
					hit.Column(0) != hit.Plot.X {
					t.Errorf("axis or bucket hit map detached from plot: %+v", hit)
				}
			}
		}
	}
}

func TestFabricTimeAxesUsePeriodEndAndScaledRelativeAges(t *testing.T) {
	for _, tc := range []struct {
		name     string
		interval time.Duration
		buckets  int
		age      string
		origin   string
		suffix   string
	}{
		{"one hour", time.Minute, 60, "-15min", "-60min", "min"},
		{"six hours", 15 * time.Minute, 24, "-1.5h", "-6h", "h"},
		{"24 hours across midnight", time.Hour, 24, "-6h", "-24h", "h"},
		{"seven days", 2 * time.Hour, 84, "-1.8day", "-7day", "day"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := testFabricView(tc.buckets)
			v.Interval = tc.interval
			start := time.Date(2026, 11, 2, 0, 30, 0, 0, time.FixedZone("offset", 2*60*60))
			if tc.interval == time.Hour {
				start = start.Add(20 * time.Hour)
			}
			for i := range v.Times {
				v.Times[i] = start.Add(time.Duration(i) * tc.interval)
			}
			for _, width := range []int{106, 206} {
				c := core.NewBuffer(width, FabricCanvasHeight(2, false))
				hits, _ := DrawFabric(c, c.Rect(), v)
				for _, hit := range hits {
					row := strings.TrimSpace(c.Rows()[hit.TimeRow.Y])
					want := v.Times[len(v.Times)-1].Add(v.Interval).Format("15:04")
					if !strings.HasPrefix(row, tc.origin+" ") {
						t.Fatalf("width %d: axis = %q, want full-window origin %q", width, row, tc.origin)
					}
					if !strings.HasSuffix(row, want) || !slices.Contains(strings.Fields(row), tc.age) {
						t.Fatalf("width %d: axis = %q, want period end %q and quarter-window offset %q", width, row, want, tc.age)
					}
					for _, label := range strings.Fields(row) {
						if label != want && (strings.Contains(label, ":") || !strings.HasSuffix(label, tc.suffix)) {
							t.Fatalf("relative axis is missing its unit or contains another clock time: %q", row)
						}
					}
				}
			}
		})
	}
}

func TestFabricTimeAxisFitsFullHistoryWhenBucketsExceedPlot(t *testing.T) {
	v := testFabricView(120)
	v.Interval = time.Minute
	start := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	for i := range v.Times {
		v.Times[i] = start.Add(time.Duration(i) * time.Minute)
	}
	c := core.NewBuffer(106, FabricCanvasHeight(2, false))
	hits, _ := DrawFabric(c, c.Rect(), v)
	for _, hit := range hits {
		row := strings.TrimSpace(c.Row(hit.TimeRow.Y))
		if !strings.HasSuffix(row, "02:00") || !slices.Contains(strings.Fields(row), "-0.5h") ||
			!strings.HasPrefix(row, "-2h ") {
			t.Fatalf("fitted history lost its complete time span: %q", row)
		}
	}
}

func TestFabricEmptyTimeAxisDoesNotInventAges(t *testing.T) {
	v := testFabricView(0)
	c := core.NewBuffer(106, FabricCanvasHeight(2, false))
	hits, _ := DrawFabric(c, c.Rect(), v)
	for _, hit := range hits {
		if row := strings.TrimSpace(c.Rows()[hit.TimeRow.Y]); row != "" {
			t.Fatalf("empty history has a misleading time axis: %q", row)
		}
	}
}

func TestFabricPositiveMeasurementsActuallyPaintChartColumns(t *testing.T) {
	v := testFabricView(3)
	v.Pools[0].Series = testSeries("Usage %", math.NaN(), 0, 50)
	c := core.NewBuffer(100, FabricCanvasHeight(2, false))
	hits, _ := DrawFabric(c, c.Rect(), v)
	hit := hits[0]
	_, style, _ := c.Get(hit.Plot.Right()-1, hit.Plot.Bottom()-1)
	if style.GetForeground() != hit.Series[0].Color {
		t.Fatal("measured nonzero pool usage did not paint its actual plot column")
	}
}

func TestFabricAdditiveSeriesStackWithoutFloatingCapsOrLosingGaps(t *testing.T) {
	v := testFabricView(4)
	v.WarehouseActivity = true
	first, second := theme.Active().ChartGreen, theme.Active().ChartYellow
	series := []charts.Series{
		{Label: "A", Color: first, Values: []float64{2, math.NaN(), 2, math.NaN()}},
		{Label: "B", Color: second, Values: []float64{1, 3, math.NaN(), math.NaN()}},
	}
	v.CPU, v.IO = series, series
	c := core.NewBuffer(100, FabricCanvasHeight(2, true))
	c.Fill(' ', theme.StylePanel())
	hits, _ := DrawFabric(c, c.Rect(), v)
	for _, hit := range hits[:2] {
		x := hit.Plot.X
		_, bottom, _ := c.Get(x, hit.Plot.Bottom()-1)
		_, top, _ := c.Get(x, hit.Plot.Y)
		if bottom.GetForeground() != first || top.GetForeground() != second {
			t.Fatalf("%s overlaid its series instead of stacking 2 + 1: bottom=%v top=%v",
				hit.Title, bottom.GetForeground(), top.GetForeground())
		}
		x += (hit.Plot.W + 3) / 4
		_, bottom, _ = c.Get(x, hit.Plot.Bottom()-1)
		_, top, _ = c.Get(x, hit.Plot.Y)
		if bottom.GetForeground() != second || top.GetForeground() != second {
			t.Fatalf("%s let an unavailable lower series hide the known upper series", hit.Title)
		}
		if !math.IsNaN(hit.Series[0].Values[(hit.Plot.W+3)/4]) ||
			!math.IsNaN(series[0].Values[1]) {
			t.Fatal("stacking turned missing source values or pin values into measured zeros")
		}
		for y := hit.Plot.Y; y < hit.Plot.Bottom(); y++ {
			_, style, _ := c.Get(hit.Plot.Right()-1, y)
			if style.GetForeground() == first || style.GetForeground() == second ||
				style.GetBackground() == first || style.GetBackground() == second {
				t.Fatal("an entirely missing bucket painted a CPU/IO contribution")
			}
		}
	}
}

func TestFabricCustomPoolAndSmallClippedView(t *testing.T) {
	v := testFabricView(15)
	v.Pools = append(v.Pools, FabricPoolView{Name: "Custom analytics", Times: v.Times[:1],
		Series: testSeries("Usage %", 90), Used: testSeries("Used", 512)})
	c := core.NewBuffer(100, FabricCanvasHeight(3, false))
	hits, _ := DrawFabric(c, c.Rect(), v)
	if len(hits) != 6 || !rowsContain(c.Rows(), "Custom analytics Pool Usage (%)") ||
		!rowsContain(c.Rows(), "Custom analytics Pool Vnodes Used") {
		t.Fatal("custom pool lost its own chart/identity")
	}
	c.Fill('x', theme.StylePanel())
	DrawFabric(c, core.Rect{X: 2, Y: 2, W: 5, H: 4}, v)
	if row := c.Rows()[6]; row != strings.Repeat("x", 100) {
		t.Fatalf("small view painted outside its rectangle: %q", row)
	}
}

// gossms passes NaN ("no Query Insights sample") straight to tuikit's stacked
// chart, relying on tuikit treating a non-finite value as a gap: the series
// stacked above it draw exactly the cells they draw when the lower value is 0.
// Before tuikit did, NaN poisoned the running total and hid the upper series.
func TestFabricNaNInLowerSeriesStacksLikeZero(t *testing.T) {
	first, second := theme.Active().ChartGreen, theme.Active().ChartYellow
	draw := func(lower float64) (*core.Buffer, core.Rect) {
		v := testFabricView(4)
		v.WarehouseActivity = true
		v.CPU = []charts.Series{
			{Label: "A", Color: first, Values: []float64{2, lower, 1, lower}},
			{Label: "B", Color: second, Values: []float64{1, 3, 2, 4}},
		}
		c := core.NewBuffer(100, FabricCanvasHeight(2, true))
		c.Fill(' ', theme.StylePanel())
		hits, _ := DrawFabric(c, c.Rect(), v)
		return c, hits[0].Plot
	}
	upper := func(c *core.Buffer, plot core.Rect) []bool {
		var out []bool
		for y := plot.Y; y < plot.Bottom(); y++ {
			for x := plot.X; x < plot.Right(); x++ {
				st := c.StyleAt(x, y)
				out = append(out, st.GetForeground() == second || st.GetBackground() == second)
			}
		}
		return out
	}
	want := upper(draw(0))
	if !slices.Contains(want, true) {
		t.Fatal("zero-filled baseline drew no upper series")
	}
	if got := upper(draw(math.NaN())); !slices.Equal(got, want) {
		t.Error("a NaN lower value changed the upper series' cells from the zero-filled case")
	}
}
