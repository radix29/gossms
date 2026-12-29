package tui

import (
	"testing"
	"time"

	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

// amBenchWidth keeps the History canvas at its fixed width, as on a normal
// terminal.
const amBenchWidth = 120

// A cache hit must equal a fresh render; any difference is an unnoticeable
// stale dashboard.
func TestActivityMonitorCachedCanvasMatchesAFreshRender(t *testing.T) {
	am := newTestActivityMonitor(amBenchWidth, 40)
	amWithSamples(am, 900)

	cached := am.canvas().Render()
	if am.canvas().Render() != cached {
		t.Fatal("a second draw with nothing changed re-rendered the canvas")
	}
	want := cached.Rows()

	am.canvas().Invalidate()
	got := am.canvas().Render().Rows()
	if len(got) != len(want) {
		t.Fatalf("fresh render has %d rows, cached one has %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row %d differs\ncached: %q\nfresh:  %q", i, want[i], got[i])
		}
	}
}

// The cache must not outlive its data.
func TestActivityMonitorCanvasCacheInvalidation(t *testing.T) {
	am := newTestActivityMonitor(amBenchWidth, 40)
	amWithSamples(am, 30)
	before := am.canvas().Render().Rows()

	last, _ := am.store.Latest()
	am.store.Append(activity.Sample{At: last.At.Add(2 * time.Second), BatchesSec: 4000})
	am.rebuild()
	after := am.canvas().Render().Rows()
	if rowsEqual(before, after) {
		t.Error("a new sample left the cached canvas in place")
	}

	// The header shows collector state, so pausing redraws without a new
	// sample.
	paused := am.canvas().Render()
	am.setPaused(true)
	if am.canvas().Render() == paused {
		t.Error("pausing left the cached canvas in place")
	}

	// A tab change draws a different dashboard at a different size.
	sample := am.canvas().Render()
	am.setTab(amTabSample)
	if am.canvas().Render() == sample {
		t.Error("switching tabs left the cached canvas in place")
	}
}

func rowsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// BenchmarkDashboardCanvas is one full History render — the uncached per-event
// cost.
func BenchmarkDashboardCanvas(b *testing.B) {
	am := newTestActivityMonitor(amBenchWidth, 40)
	amWithSamples(am, 900)
	for b.Loop() {
		am.canvas().Invalidate()
		am.canvas().Render()
	}
}

// BenchmarkActivityMonitorDraw is a frame from cache: blit, scrollbars, chrome
// — the per-keystroke cost.
func BenchmarkActivityMonitorDraw(b *testing.B) {
	am := newTestActivityMonitor(amBenchWidth, 40)
	amWithSamples(am, 900)
	s := core.NewBuffer(amBenchWidth, 40)

	for b.Loop() {
		am.Draw(s)
	}
}

// Every canvas cell must carry a background. Blit copies cells as they are, so a
// colourless one (a column gutter, the corner under a Y axis) showed the
// screen's default ground as a strip, and DimArea skipped it behind a dialog.
func TestActivityMonitorCanvasLeavesNoCellColourless(t *testing.T) {
	for _, tab := range []amTab{amTabHistory, amTabSample, amTabTempDB, amTabWaits, amTabInstance} {
		am := newTestActivityMonitor(amBenchWidth, 40)
		amWithSamples(am, 30)
		am.tab = tab
		cw, ch := am.canvas().CanvasSize()
		c := am.canvas().Render()
		for y := range ch {
			for x := range cw {
				if _, st, _ := c.Get(x, y); !st.GetBackground().Valid() {
					t.Fatalf("tab %v: cell (%d,%d) has no background", tab, x, y)
				}
			}
		}
	}
}

// A theme switch must re-render: a paused monitor gets no new sample to do it.
func TestActivityMonitorCanvasFollowsAPaletteSwitch(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)

	theme.SetPalette(theme.Default)
	am := newTestActivityMonitor(amBenchWidth, 40)
	amWithSamples(am, 30)
	before := am.canvas().Render()
	theme.SetPalette(theme.Light)
	if am.canvas().Render() == before {
		t.Error("switching to Light left the cached canvas in place")
	}
}
