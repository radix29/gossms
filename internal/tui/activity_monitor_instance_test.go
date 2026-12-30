package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/dashboard"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

// The Instance tab reads MI views, so these tests ask which connections see it.
// The tab bar is a filtered slice, scroll arrays stay amTabCount-sized,
// and setTab is the gate (docs/decisions.md § Activity Monitor).

// newAzureActivityMonitor is newTestActivityMonitor against a Managed Instance;
// the fake answers a real MI's connect-time row.
func newAzureActivityMonitor(t *testing.T, w, h int) *ActivityMonitor {
	t.Helper()
	sc, _ := newGConnOnAzureMI(t)
	am := NewActivityMonitor(newTestApp(), sc)
	am.SetBounds(0, 0, w, h)
	return am
}

func tabLabels(am *ActivityMonitor) []string {
	tabs := am.visibleTabs()
	out := make([]string, len(tabs))
	for i, t := range tabs {
		out[i] = amTabLabels[t]
	}
	return out
}

func TestInstanceTabIsOfferedOnlyOnManagedInstance(t *testing.T) {
	onPrem := newTestActivityMonitor(100, 40)
	want := []string{"History", "Sample", "TempDB", "Waits", "Sessions", "Block", "Progress"}
	if got := tabLabels(onPrem); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("on-premises tabs = %v, want %v", got, want)
	}
	if onPrem.tabVisible(amTabInstance) {
		t.Error("the Instance tab is offered on an on-premises server")
	}

	azure := newAzureActivityMonitor(t, 100, 40)
	if got := tabLabels(azure); strings.Join(got, ",") != strings.Join(append(want, "Instance"), ",") {
		t.Errorf("Managed Instance tabs = %v, want the on-premises tabs plus Instance", got)
	}
	rows := amRender(azure, 100, 40)
	if !strings.Contains(rows[azure.tabBar().Bounds().Y], "Instance") {
		t.Fatal("Instance tab was not painted on Managed Instance")
	}
	for _, edition := range []int{5, 6, 12} {
		t.Run(fmt.Sprint(edition), func(t *testing.T) {
			sc, _ := newGConnOnAzure(t, edition)
			am := NewActivityMonitor(newTestApp(), sc)
			t.Cleanup(am.Close)
			am.SetBounds(0, 0, 120, 40)
			if got := tabLabels(am); !slices.Equal(got, want) {
				t.Fatalf("tabs = %v, want %v", got, want)
			}
			rows := amRender(am, 120, 40)
			if strings.Contains(rows[am.tabBar().Bounds().Y], "Instance") {
				t.Fatal("Instance tab was painted on a non-MI Azure connection")
			}
			am.setTab(amTabInstance)
			if am.tab != amTabHistory {
				t.Fatal("setTab accepted a withheld Instance tab")
			}
		})
	}
}

// setTab is the gate: nothing may land the panel on an undrawn tab.
func TestSetTabRefusesAWithheldTab(t *testing.T) {
	am := newTestActivityMonitor(100, 40)
	am.setTab(amTabInstance)
	if am.tab == amTabInstance {
		t.Error("setTab moved to the Instance tab on an on-premises server")
	}
	am.setTab(amTab(99))
	if am.tab != amTabHistory {
		t.Errorf("setTab(99) left the panel on tab %d", am.tab)
	}
}

// Tab/Backtab walk the visible list; amTab constants aren't contiguous once one
// is withheld.
func TestTabCyclingVisitsEveryVisibleTabAndNoOther(t *testing.T) {
	for _, tc := range []struct {
		name string
		am   *ActivityMonitor
	}{
		{"on-premises", newTestActivityMonitor(100, 40)},
		{"managed instance", newAzureActivityMonitor(t, 100, 40)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			am := tc.am
			want := am.visibleTabs()
			seen := make([]amTab, 0, len(want))
			for range want {
				seen = append(seen, am.tab)
				am.tabBar().Step(1, true)
			}
			if am.tab != want[0] {
				t.Errorf("a full cycle ended on %q, not back at %q",
					amTabLabels[am.tab], amTabLabels[want[0]])
			}
			for i, tab := range want {
				if seen[i] != tab {
					t.Fatalf("step %d landed on %q, want %q", i, amTabLabels[seen[i]], amTabLabels[tab])
				}
			}
			// And backwards, where a modulo off-by-one shows first.
			am.tabBar().Step(-1, true)
			if am.tab != want[len(want)-1] {
				t.Errorf("Backtab from the first tab landed on %q, want the last (%q)",
					amTabLabels[am.tab], amTabLabels[want[len(want)-1]])
			}
		})
	}
}

// Segments are indexed by position in visibleTabs, so a withheld tab mustn't
// shift clicks.
func TestTabSegmentsPairWithTheVisibleTabs(t *testing.T) {
	for _, am := range []*ActivityMonitor{
		newTestActivityMonitor(120, 40),
		newAzureActivityMonitor(t, 120, 40),
	} {
		tabs := am.visibleTabs()
		segs := am.tabBar().Segments()
		if len(segs) != len(tabs) {
			t.Fatalf("%d segments for %d visible tabs", len(segs), len(tabs))
		}
		for i, seg := range segs {
			am.setTab(amTabHistory)
			am.HandleMouse(tcell.NewEventMouse(seg[0].X, am.tabRect.Y, tcell.Button1, tcell.ModNone))
			am.HandleMouse(tcell.NewEventMouse(seg[0].X, am.tabRect.Y, tcell.ButtonNone, tcell.ModNone))
			if am.tab != tabs[i] {
				t.Errorf("a click on segment %d selected %q, want %q",
					i, amTabLabels[am.tab], amTabLabels[tabs[i]])
			}
		}
	}
}

// The Instance tab is a canvas tab with its own feed and rates.
func TestInstanceTabHasItsOwnFeed(t *testing.T) {
	am := newAzureActivityMonitor(t, 120, 40)
	if !amTabInstance.canvasTab() {
		t.Error("the Instance tab does not draw a canvas, so every scroll key would be dead on it")
	}
	if amTabInstance.dashboardTab() {
		t.Error("the Instance tab claims the shared activity collector, whose rate and Pause are not its own")
	}
	am.setTab(amTabInstance)
	if am.feed() != &am.inst.amFeed {
		t.Fatal("the Instance tab reads another tab's feed")
	}
	if got := am.feed().rate(); got != amInstanceRates[defaultInstanceRateIdx] {
		t.Errorf("default rate = %v, want %v", got, amInstanceRates[defaultInstanceRateIdx])
	}
	// Polling faster than the source window can't produce a new row.
	if amInstanceRates[0] < instanceWindow {
		t.Errorf("the fastest rate is %v, shorter than the server's own %v window",
			amInstanceRates[0], instanceWindow)
	}
}

// A plotted column is the server's window, not the poll rate (which would
// double every label at the default).
func TestInstanceColumnsKeepTheServersResolution(t *testing.T) {
	am := newAzureActivityMonitor(t, 120, 40)
	am.setTab(amTabInstance)
	am.inst.setRate(2) // 60 s
	if got := am.drawInterval(); got != instanceWindow {
		t.Errorf("drawInterval = %v at a 60 s poll rate, want the server's %v window", got, instanceWindow)
	}
	am.setTab(amTabHistory)
	if got := am.drawInterval(); got != am.act.rate() {
		t.Errorf("History's interval = %v, want its own collection rate %v", got, am.act.rate())
	}
}

// instStat builds one 15-second window.
func instStat(end time.Time, cpu float64, usedMB float64, reserved int64, reqs, read, written int64) *gosmo.ServerResourceStat {
	return &gosmo.ServerResourceStat{
		StartTime: end.Add(-15 * time.Second), EndTime: end,
		SKU: "GeneralPurpose", HardwareGeneration: "Gen5", VirtualCoreCount: 4,
		AvgCPUPercent: cpu, ReservedStorageMB: reserved, StorageSpaceUsedMB: usedMB,
		IORequests: reqs, IOBytesRead: read, IOBytesWritten: written,
	}
}

// The view is built from the reading, not accumulated: each series is as long
// as the returned history, and the storage axis is the quota.
func TestBuildInstanceViewPlotsTheServersHistory(t *testing.T) {
	am := newAzureActivityMonitor(t, 120, 40)
	base := time.Date(2026, 9, 9, 12, 0, 0, 0, time.UTC)
	am.inst.sample = amInstanceSample{
		At: base,
		Stats: []*gosmo.ServerResourceStat{
			instStat(base.Add(15*time.Second), 1.5, 192, 65536, 30, 0, 15360),
			instStat(base.Add(30*time.Second), 2.5, 200, 65536, 150, 1536000, 0),
		},
		Governance: &gosmo.InstanceResourceGovernance{
			CapCPU: 100, MaxWorkerThreads: 1220, MaxLogRate: 18874368,
			LocalIOPS: 6000, LocalMaxOutstandingIO: 500,
			DataDirectoryQuotaMB: 4944465, DataDirectoryUsageMB: 272,
		},
		JobObject: &gosmo.OSJobObject{
			CPURate: 400, MemoryLimitMB: 20892, ProcessMemoryLimitMB: 20892,
			WorkingSetLimitMB:   0, // NULL on a live General Purpose instance
			PeakJobMemoryUsedMB: 1462, TotalUserTime: 784687500,
			ReadOperationCount: 13992, WriteOperationCount: 26018,
		},
	}
	v := am.buildInstanceView()

	if got := len(v.CPU); got != 1 || len(v.CPU[0].Values) != 2 {
		t.Fatalf("CPU has %d series over %d buckets, want 1 over 2", got, len(v.CPU[0].Values))
	}
	if got := v.CPU[0].Values[1]; got != 2.5 {
		t.Errorf("newest CPU bucket = %v, want 2.5 — the history must be oldest first", got)
	}
	if v.StorageScale.Max != 65536 {
		t.Errorf("storage axis maximum = %v, want the 65536 MB reserved quota", v.StorageScale.Max)
	}
	// 150 requests per 15-second window is 10/sec.
	if got := v.IORequests[0].Values[1]; got != 10 {
		t.Errorf("IO requests/sec = %v, want 10 — the column is a total over its window", got)
	}
	if got := v.IOBytes[0].Values[1]; got != 102400 {
		t.Errorf("bytes read/sec = %v, want 102400", got)
	}
	if len(v.Times) != 2 || v.Times[1] != "12:00:30" {
		t.Errorf("Times = %v, want each bucket labelled by its end", v.Times)
	}
	if got := v.Interval; got != instanceWindow {
		t.Errorf("Interval = %v, want the server's window", got)
	}
}

func TestInstanceLimitRowsNameBothLayers(t *testing.T) {
	rows := instanceLimitRows(
		&gosmo.InstanceResourceGovernance{CapCPU: 100, MaxWorkerThreads: 1220, MaxLogRate: 18874368, LocalIOPS: 6000},
		&gosmo.OSJobObject{CPURate: 400, MemoryLimitMB: 20892, WorkingSetLimitMB: 0})
	byLabel := map[string]string{}
	for _, r := range rows {
		byLabel[r.Label] = r.Value
	}
	for label, want := range map[string]string{
		"Instance CPU cap":   "100 %",
		"Max worker threads": "1,220",
		"Local volume IOPS":  "6,000",
		"Job memory limit":   "20,892 MB",
		"Working set limit":  "not set", // NULL, and said outright rather than "0 MB"
		"Job CPU rate":       "400",
	} {
		if got := byLabel[label]; got != want {
			t.Errorf("%s = %q, want %q", label, got, want)
		}
	}

	// Neither limit view is fatal; the history alone draws.
	if got := instanceLimitRows(nil, nil); len(got) != 0 {
		t.Errorf("both limit views missing produced %d rows, want none", len(got))
	}
}

func TestInstancePollerDoesNotStartWithoutManagedInstance(t *testing.T) {
	am := newTestActivityMonitor(100, 40)
	am.feedConn = &db.ServerConn{}
	am.startInstancePoller()
	if am.inst.runner != nil {
		t.Error("the Instance poller started on a connection with no server info")
	}
	if am.inst.started {
		t.Error("the Instance feed reports a started collector")
	}
	for _, edition := range []int{3, 5, 6, 12} {
		t.Run(fmt.Sprint(edition), func(t *testing.T) {
			sc, _ := newGConnOnAzure(t, edition)
			am := NewActivityMonitor(newTestApp(), sc)
			t.Cleanup(am.Close)
			am.feedConn = sc
			am.startInstancePoller()
			if am.inst.runner != nil || am.inst.started || am.inst.done != nil {
				t.Fatal("Instance poller started on a non-MI connection")
			}
		})
	}
}

// The dashboard renders from an empty view, since the tab draws before the
// first tick.
func TestInstanceDashboardDrawsBeforeItsFirstTick(t *testing.T) {
	am := newAzureActivityMonitor(t, 120, 40)
	am.setTab(amTabInstance)
	rows := amRender(am, 120, 40)
	if !amRowsContain(rows, "Instance") {
		t.Error("the Instance tab is not on the tab bar")
	}
	for _, want := range []string{"INSTANCE", "INSTANCE STORAGE", "INSTANCE IO"} {
		if !amRowsContain(rows, want) {
			t.Errorf("the %q section is missing from an empty Instance dashboard", want)
		}
	}

	// The limits grid ends a 59-row canvas, so a 40-row viewport needs a scroll
	// — proving the tab scrolls.
	if !am.viewport().ScrollTo(0, dashboard.InstanceCanvasH) {
		t.Fatal("the Instance canvas does not scroll, so its last section is unreachable")
	}
	bottom := amRender(am, 120, 40)
	if !amRowsContain(bottom, "INSTANCE LIMITS") {
		t.Error("the limits section is missing from the bottom of the dashboard")
	}
	if !amRowsContain(bottom, "No limits reported yet.") {
		t.Error("an empty limits grid says nothing about being empty")
	}
}

func TestInstanceFactsStayPassiveThroughAppScrollResizeAndReplacement(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	a, screen := newStatusTestApp(t, 200, 36)
	a.setScreen(&reviewResizeScreen{screen})
	sc, _ := newGConnOnAzureMI(t)
	am := NewActivityMonitor(a, sc)
	t.Cleanup(am.Close)
	am.blk.conn, am.sess.conn = sc, sc
	a.panels.SetActiveIndex(a.panels.AddPanel(am))
	a.focusPanels()
	a.modals.Sync()
	a.layoutAll()
	a.draw()
	bar := am.group.BarView()
	segments := bar.Segments()
	if !strings.Contains(screen.Row(bar.Bounds().Y), "Instance") {
		t.Fatal("Managed Instance tab was not actually painted")
	}
	target := segments[len(segments)-1][0]
	a.handleMouse(tcell.NewEventMouse(target.X, bar.Bounds().Y, tcell.Button1, 0))
	a.handleMouse(tcell.NewEventMouse(target.X, bar.Bounds().Y, tcell.ButtonNone, 0))
	if am.tab != amTabInstance {
		t.Fatal("App click did not activate the real Instance page")
	}
	sample := amInstanceSample{
		At:         time.Date(2026, 12, 18, 19, 0, 0, 0, time.UTC),
		Governance: &gosmo.InstanceResourceGovernance{CapCPU: 100, MaxWorkerThreads: 1220},
		JobObject:  &gosmo.OSJobObject{MemoryLimitMB: 20892, ReadOperationCount: 12345, WriteOperationCount: 67890},
	}
	am.applyInstanceSample(sample)
	checkFacts := func() {
		t.Helper()
		a.handleKey(tcell.NewEventKey(tcell.KeyEnd, "", 0))
		a.draw()
		for _, label := range []string{"INSTANCE LIMITS", "Instance CPU cap", "Max worker threads", "Job memory limit", "Working set limit", "Job IO writes"} {
			if _, _, ok := screen.Find(label); !ok {
				t.Fatalf("populated App is missing %q:\n%s", label, screen.Snapshot())
			}
		}
		for label, value := range map[string]string{
			"Instance CPU cap": "100 %", "Max worker threads": "1,220",
			"Job memory limit": "20,892 MB", "Working set limit": "not set", "Job IO writes": "67,890",
		} {
			x, y, _ := screen.Find(label)
			if got := strings.TrimSpace(screen.Text(x+30, y, 17)); got != value {
				t.Fatalf("%s = %q, want %q", label, got, value)
			}
			if _, style, _ := screen.Get(x, y); style != theme.StylePanel().Foreground(theme.Active().TextDim) {
				t.Fatalf("%s reused a previous label palette", label)
			}
			if _, style, _ := screen.Get(x+30, y); style != theme.StylePanel() {
				t.Fatalf("%s reused a previous value palette", label)
			}
		}
		if a.activeClipboardTarget() != nil {
			t.Fatal("passive facts acquired a clipboard target")
		}
	}
	for _, palette := range []theme.Palette{theme.Default, theme.Light, theme.Default} {
		theme.SetPalette(palette)
		checkFacts()
	}
	x, y, _ := screen.Find("Instance CPU cap")
	before := am.viewport().Y
	a.handleMouse(tcell.NewEventMouse(x, y, tcell.WheelUp, 0))
	if am.viewport().Y >= before {
		t.Fatal("wheel over a fact did not scroll the parent canvas")
	}
	for _, size := range []core.Rect{{W: 100, H: 25}, {W: 20, H: 8}, {W: 200, H: 36}} {
		screen.SetSize(size.W, size.H)
		a.handleEvent(tcell.NewEventResize(size.W, size.H))
		a.draw()
		if am.tab != amTabInstance || a.activeClipboardTarget() != nil {
			t.Fatal("resize changed the passive page's identity or capabilities")
		}
		if size.W == 100 {
			a.handleKey(tcell.NewEventKey(tcell.KeyEnd, "", 0))
			a.draw()
			x, y, ok := screen.Find("Instance CPU cap")
			if !ok || strings.TrimSpace(screen.Text(x+30, y, 5)) != "100 %" {
				t.Fatal("narrow viewport lost the first fact")
			}
			for range 50 {
				before := am.viewport().X
				a.handleKey(tcell.NewEventKey(tcell.KeyRight, "", 0))
				if am.viewport().X == before {
					break
				}
			}
			a.draw()
			x, y, ok = screen.Find("Job IO writes")
			if am.viewport().X == 0 || !ok || strings.TrimSpace(screen.Text(x+30, y, 6)) != "67,890" {
				t.Fatal("parent horizontal keys could not reach the last fact")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyHome, "", 0))
		}
	}
	checkFacts()
	am.applyInstanceSample(amInstanceSample{At: sample.At, Governance: sample.Governance})
	a.draw()
	if !strings.Contains(screen.Snapshot(), "Instance CPU cap") ||
		strings.Contains(screen.Snapshot(), "Job memory limit") {
		t.Fatal("partial replacement did not retire the missing source's facts")
	}
	am.applyInstanceSample(amInstanceSample{At: sample.At.Add(time.Second)})
	a.draw()
	if !strings.Contains(screen.Snapshot(), "No limits reported yet.") ||
		strings.Contains(screen.Snapshot(), "Job memory limit") {
		t.Fatal("empty replacement did not retire the old facts")
	}
	sample.JobObject.MemoryLimitMB = 4096
	am.applyInstanceSample(sample)
	a.draw()
	x, y, ok := screen.Find("Job memory limit")
	if !ok || strings.TrimSpace(screen.Text(x+30, y, 17)) != "4,096 MB" {
		t.Fatal("replacement did not rebuild the native facts from the new values")
	}
}
