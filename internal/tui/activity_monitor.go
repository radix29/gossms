package tui

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/db"
	fabricdata "github.com/radix29/gossms/internal/fabricdw"
	"github.com/radix29/gossms/internal/tui/dashboard"
	fabricui "github.com/radix29/gossms/internal/tui/fabricdw"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

// amTab identifies an Activity Monitor tab. Which tabs a connection offers is
// visibleTabs' concern.
type amTab int

const (
	amTabHistory amTab = iota
	amTabSample
	amTabTempDB
	amTabSessions
	amTabBlock
	amTabInstance
	amTabFabricPools
	amTabFabricWarehouse
	amTabCount
)

// amTabLabels are the tab-bar labels, indexed by amTab.
var amTabLabels = [amTabCount]string{"History", "Sample", "TempDB", "Sessions", "Block", "Instance", "Pool Activity", "Warehouse Activity"}

// amAllTabs is every tab in bar order. Per-tab arrays stay indexed by amTab and
// sized amTabCount (an unoffered tab just keeps an unreachable scroll
// position); only the bar is a slice.
var amAllTabs = []amTab{amTabHistory, amTabSample, amTabTempDB, amTabSessions, amTabBlock, amTabInstance, amTabFabricPools, amTabFabricWarehouse}

// dashboardTab reports whether t is fed by the shared activity collector
// (History and Sample, one rate and Pause). TempDB and Instance have their own
// feeds.
func (t amTab) dashboardTab() bool { return t == amTabHistory || t == amTabSample }

func (t amTab) fabricTab() bool { return t == amTabFabricPools || t == amTabFabricWarehouse }

// canvasTab reports whether t draws a scrolling canvas rather than a grid;
// gates scrolling input and the toolbar's rate/Pause arm.
func (t amTab) canvasTab() bool {
	return t.dashboardTab() || t == amTabTempDB || t == amTabInstance || t.fabricTab()
}

// azureOnly reports whether t needs an Azure engine edition. Instance reads
// sys.server_resource_stats, sys.dm_instance_resource_governance and
// sys.dm_os_job_object, which exist only there (gosmo refuses them elsewhere).
func (t amTab) azureOnly() bool { return t == amTabInstance }

// amRates are the refresh intervals the rate selector offers.
var amRates = []time.Duration{
	2 * time.Second,
	3 * time.Second,
	5 * time.Second,
	10 * time.Second,
}

// amRateLabels label the amRates entries.
var amRateLabels = []string{"2 s", "3 s", "5 s", "10 s"}

// defaultRateIdx is a new panel's interval.
const defaultRateIdx = 0

// collectionStoppedStatus is the header text when Run returned without a reason
// (cancelled context). Reported exits go through applyError.
const collectionStoppedStatus = "Collection stopped."

// noSamplesStatus is what a feed reports before its first tick lands.
const noSamplesStatus = "No samples collected yet."

// amTempDBRates are the TempDB tab's intervals, far longer than activity rates:
// tempdb space moves over minutes, and each tick reads tempdb metadata, which a
// contended tempdb lacks.
var amTempDBRates = []time.Duration{
	10 * time.Second,
	30 * time.Second,
	60 * time.Second,
}

var amTempDBRateLabels = []string{"10 s", "30 s", "60 s"}

// defaultTempDBRateIdx is 30 seconds: enough to watch a version store grow
// without the metadata read becoming the problem.
const defaultTempDBRateIdx = 1

// ActivityMonitor is a multi-tab view of one server's live activity, hosted by
// layout.PanelManager. History, Sample and TempDB render internal/tui/dashboard
// into a fixed-size off-screen canvas scrolled by a viewport; Sessions and
// Block are grids over sp_WhoIsActive and sp_block (read-only DMV SQL on Fabric).
//
// One collector feeds History and Sample (Sample draws History's newest
// sample), so one rate and Pause govern both. TempDB has its own collector,
// store and rate.
type ActivityMonitor struct {
	app  *App
	conn *db.ServerConn // the server being watched; owned by App, not by this panel

	rect   core.Rect
	active bool

	tab amTab

	// vp is per tab, so returning to a tab restores its position; viewport
	// sets the active one's geometry. Each holds its scrollbar drag latches.
	vp [amTabCount]core.Viewport

	// act, td and inst own the native dashboard feeds. Fabric reads Query
	// Insights instead; feed() selects the active feed.
	act       amFeed
	td        amFeed
	inst      amInstanceFeed
	fabric    amFabricFeed
	warehouse string

	// store holds collected samples; collector fills it. History plots the
	// store, Sample draws its newest entry.
	store activity.Store

	history dashboard.HistoryView
	sample  dashboard.SampleView

	// The TempDB tab's own store (slow ticks, hours retained).
	tdStore activity.TempDBStore
	tempdb  dashboard.TempDBView

	// The Instance tab's view. No store: the server keeps the history and one
	// tick reads it whole (see activity_monitor_instance.go).
	instance dashboard.InstanceView

	// blk and sess are grids over one run of sp_block and sp_WhoIsActive. Each
	// opens its own connection when first shown; neither auto-refreshes.
	blk  *amProcTab
	sess *amProcTab

	// Only the latest session lookup may open a termination question.
	killLookup latest

	// feedConn is the dashboard collectors' connection (also in owned), kept so a
	// stopped collector can restart without reopening the panel.
	feedConn   *db.ServerConn
	connecting bool

	// owned are connections this panel opened and must close on teardown.
	owned []*db.ServerConn

	tabRect     core.Rect
	toolRect    core.Rect
	contentRect core.Rect // everything below the toolbar, scrollbars included
	viewRect    core.Rect // the dashboard viewport, scrollbars excluded

	// tools is the panel's toolbar row (not App's icon strip). Rate controls
	// disable only once their collector has started and stopped
	// (amFeed.stopped): Pause is a preference carried into
	// startActivityCollector, so a connecting panel keeps them live. Its More
	// cell holds controls the row is too narrow for: a dashboard row needs 47
	// columns and the pane gets 70% of the terminal, so Pause (no key binding)
	// would vanish below 68 columns.
	tools      controls.ToolRow
	toolPrefix string
	// toolsEnd is the column past the last control (More included); the
	// collector state fits into what's left.
	toolsEnd     int
	refreshTools controls.ToolRow
	refreshRect  core.Rect
	loadingDone  chan struct{}
	loadingAt    time.Time

	// hits records where each History chart's plot landed, in canvas
	// coordinates, on the last draw.
	hits []charts.PlotHit

	// canvas is the last rendered dashboard and canvasKey its inputs. Draw runs
	// every event and a full render costs milliseconds, while views change only per
	// sample.
	canvas    *core.Buffer
	canvasKey amCanvasKey

	// viewGen counts view-model rebuilds and marks the canvas stale: store Len
	// stops changing once pruning starts, but contents keep moving.
	viewGen uint64

	// tooltip is the readout pinned by the last click, nil if none. Survives
	// redraws, so a paused dashboard keeps it; refreshTooltip moves it onto its
	// sample's column each draw.
	tooltip *charts.Pin

	dragZone core.Gesture[amDragZone]
}

// amFeed is one dashboard's collector state: rates, Pause, running, last
// report. The feeds differ only in rates and in what runner reads.
type amFeed struct {
	rates      []time.Duration
	rateLabels []string

	rateIdx int
	paused  bool

	// started is true once a collector exists. The toolbar gate is started &&
	// !collecting: paused carries into the start, so a connecting panel keeps
	// controls live.
	started bool

	// collecting is true while the collector goroutine runs.
	collecting bool

	// status is the collector's last non-fatal message, shown in the dashboard
	// header.
	status string

	// sampleTime is the on-screen sample's clock time, empty until the first.
	sampleTime string
	sampleAt   time.Time

	// runner is the feed's collector or poller, nil until started; startFeed
	// replaces it on every start.
	runner amRunner

	// restart starts a new collector on the panel's connection (the Retry
	// control).
	restart func()
	cancel  context.CancelFunc
	done    <-chan struct{}
}

// rate is this feed's tick interval.
func (f *amFeed) rate() time.Duration { return f.rates[f.rateIdx] }

func (f *amFeed) setSampleTime(at time.Time) {
	f.sampleAt = at
	f.sampleTime = ""
	if !at.IsZero() {
		f.sampleTime = at.Format("15:04:05")
	}
}

// setRate selects an interval by index and reports whether it changed.
// Out-of-range is a no-op, not a wrap.
func (f *amFeed) setRate(i int) bool {
	if i < 0 || i >= len(f.rates) || i == f.rateIdx {
		return false
	}
	f.rateIdx = i
	if f.runner != nil {
		f.runner.SetRate(f.rate())
	}
	return true
}

// setPaused pauses or resumes this feed's collector.
func (f *amFeed) setPaused(v bool) {
	f.paused = v
	if f.runner != nil {
		f.runner.SetPaused(v)
	}
}

// stopped reports a collector that started and has returned; Pause then does
// nothing.
func (f *amFeed) stopped() bool { return f.started && !f.collecting }

// amRunner is what a feed runs: an activity.Collector, TempDBCollector or
// Poller.
type amRunner interface {
	Run(ctx context.Context, rate time.Duration)
	SetRate(time.Duration)
	SetPaused(bool)
	Trigger()
	Stop()
}

// amInstanceFeed is the Instance tab's feed plus its single reading. No
// activity.Store: sys.server_resource_stats is the history and each tick
// replaces it.
type amInstanceFeed struct {
	amFeed
	sample amInstanceSample
}

// amCanvasKey is everything a rendered canvas depends on; any change forces a
// redraw.
type amCanvasKey struct {
	tab      amTab
	w, h     int
	gen      uint64
	header   dashboard.Header
	interval time.Duration
	// palette re-renders on a theme switch; without it a paused monitor (no new
	// gen) keeps the old theme's colours.
	palette theme.Palette
}

// NewActivityMonitor creates the panel for one server connection.
func NewActivityMonitor(app *App, sc *db.ServerConn) *ActivityMonitor {
	am := new(ActivityMonitor{
		app:  app,
		conn: sc,
		act: amFeed{
			rates:      amRates,
			rateLabels: amRateLabels,
			rateIdx:    defaultRateIdx,
			status:     noSamplesStatus,
		},
		td: amFeed{
			rates:      amTempDBRates,
			rateLabels: amTempDBRateLabels,
			rateIdx:    defaultTempDBRateIdx,
			status:     noSamplesStatus,
		},
		inst: amInstanceFeed{amFeed: amFeed{
			rates:      amInstanceRates,
			rateLabels: amInstanceRateLabels,
			rateIdx:    defaultInstanceRateIdx,
			status:     noSamplesStatus,
		}},
	})
	am.act.restart = am.startActivityCollector
	am.td.restart = am.startTempDBCollector
	am.inst.restart = am.startInstancePoller
	if sc.IsFabricDW() {
		am.initFabric()
	}
	am.blk = am.newProcTab(activity.BlockProc, "")
	am.sess = am.newProcTab(activity.WhoIsActiveProc, whoIsActiveCredit())
	if sc.IsFabricDW() {
		am.blk.credit = fabricui.BlockingCredit
	}
	// The gate is the cells' own Disabled and Reason, which buildTools latches.
	am.tools.Status = app.setStatus
	am.refreshTools = controls.ToolRow{
		NoOverflow: true,
		Status:     app.setStatus,
		Cells:      []controls.ToolCell{{Label: "Refresh", Action: am.refresh}},
	}
	am.buildTools()
	return am
}

// Title implements Panel.
func (am *ActivityMonitor) Title() string { return "Activity Monitor" }

// SetActive implements Activatable.
func (am *ActivityMonitor) SetActive(v bool) {
	if !v {
		am.killLookup.Abandon()
	}
	am.active = v
	am.syncLoading()
	if am.conn.IsFabricDW() {
		am.fabric.State.SetActive(v)
	}
}

// Close releases the collector goroutines, per-tab connections and samples.
func (am *ActivityMonitor) Close() {
	am.SetActive(false)
	if am.fabric.stopDial != nil {
		am.fabric.stopDial()
		am.fabric.stopDial = nil
	}
	for _, f := range am.feeds() {
		if f.cancel != nil {
			f.cancel()
		}
		if f.runner != nil {
			f.runner.Stop()
			f.runner = nil
		}
		f.collecting = false
	}
	for _, sc := range am.owned {
		sc.Close()
	}
	am.owned = nil
	am.feedConn = nil
	// The tempdb procedure copies stay: harmless, gone at restart, and dropping
	// them means reinstalling on every reopen.
	for _, pt := range []*amProcTab{am.blk, am.sess} {
		pt.conn = nil
		pt.grid = nil
		pt.result = nil
		pt.sampleAt = time.Time{}
	}
	am.store.Reset()
	am.tdStore.Reset()
	am.inst.sample = amInstanceSample{}
	am.history = dashboard.HistoryView{}
	am.sample = dashboard.SampleView{}
	am.tempdb = dashboard.TempDBView{}
	am.instance = dashboard.InstanceView{}
	am.fabric.State.Close()
	am.fabric.refreshPending = false
	am.invalidateView()
	// The views are empty now, so drop it outright.
	am.tooltip = nil
	am.canvas = nil
}

// startCollector takes ownership of the connection and starts its engine's
// feeds. Called once from the connect callback; each restarts independently.
func (am *ActivityMonitor) startCollector(conn *db.ServerConn) {
	am.adopt(conn)
	am.feedConn = conn
	if am.conn.IsFabricDW() {
		if !am.fabric.paused || am.fabric.refreshPending {
			am.startFabricPoller()
		}
		return
	}
	am.startActivityCollector()
	am.startTempDBCollector()
	am.startInstancePoller()
}

// feeds lists the panel's feeds, for what is done to each alike.
func (am *ActivityMonitor) feeds() []*amFeed {
	if am.conn.IsFabricDW() {
		return []*amFeed{&am.fabric.amFeed}
	}
	return []*amFeed{&am.act, &am.td, &am.inst.amFeed}
}

// startActivityCollector starts the History/Sample collector.
func (am *ActivityMonitor) startActivityCollector() {
	conn := am.feedConn
	if conn == nil || conn.Server == nil {
		return
	}
	startFeed(am, &am.act, conn.Server.Context(), "collecting server activity",
		func(onSample func(activity.Sample), onError func(error)) amRunner {
			return activity.NewCollector(conn.Server, onSample, onError)
		}, am.applySample)
}

// startTempDBCollector starts the TempDB collector on the same pool; its own
// physical connection means slow tempdb ticks never delay activity ticks.
func (am *ActivityMonitor) startTempDBCollector() {
	conn := am.feedConn
	if conn == nil || conn.Server == nil {
		return
	}
	startFeed(am, &am.td, conn.Server.Context(), "collecting tempdb activity",
		func(onSample func(activity.TempDBSample), onError func(error)) amRunner {
			return activity.NewTempDBCollector(conn.Server, onSample, onError)
		}, am.applyTempDBSample)
}

// startInstancePoller starts the Instance tab's poller on the same pool. A
// Poller, not a Collector, because the reading is already a history (see
// activity_monitor_instance.go).
//
// No-op off Azure: the views don't exist and visibleTabs withholds the tab.
func (am *ActivityMonitor) startInstancePoller() {
	conn := am.feedConn
	if conn == nil || conn.Server == nil || !serverIsAzure(conn) {
		return
	}
	// Captured outside the probe, which runs on the poller's goroutine and
	// mustn't touch am.
	srv := conn.Server
	startFeed(am, &am.inst.amFeed, srv.Context(), "reading Azure instance resources",
		func(onSample func(amInstanceSample), onError func(error)) amRunner {
			return activity.NewPoller(srv,
				func(ctx context.Context) (*amInstanceSample, error) { return probeInstance(ctx, srv) },
				onSample, onError)
		}, am.applyInstanceSample)
}

// startFeed starts a new runner for f: build makes it, given callbacks that
// carry each sample to apply and each error to feedError on the UI goroutine.
// f's rate and Pause carry into it, and it runs on its own goroutine until ctx
// ends or it stops.
func startFeed[S any](am *ActivityMonitor, f *amFeed, ctx context.Context, what string,
	build func(onSample func(S), onError func(error)) amRunner, apply func(S)) {
	if f.cancel != nil {
		f.cancel()
	}
	if f.runner != nil {
		f.runner.Stop()
	}
	previous := f.done
	done := make(chan struct{})
	f.done = done
	ctx, cancel := context.WithCancel(ctx)
	f.cancel = cancel
	var r amRunner
	r = build(
		func(s S) {
			am.app.postAndWake(func() {
				if f.runner == r && am.app.panelHosted(am) {
					apply(s)
					am.layoutTools()
					am.syncLoading()
				}
			})
		},
		func(err error) {
			am.app.postAndWake(func() {
				if f.runner == r {
					am.feedError(f, err)
				}
			})
		})
	f.runner = r
	f.started, f.collecting, f.status = true, true, ""
	if f.paused {
		r.SetPaused(true)
	}

	am.buildTools() // the rate/Pause controls are gated on the feed's state

	rate := f.rate()
	// safegoRepair, not safego: f.collecting is cleared only by runFeed's
	// second half, which a panic skips; feedStopped is guarded on the runner.
	am.app.safegoRepair(what,
		func() { am.feedStopped(f, r) },
		func() {
			defer close(done)
			defer cancel()
			if previous != nil {
				// Even a superseded waiter must preserve predecessor ordering.
				<-previous
			}
			am.runFeed(f, r, ctx, rate)
		})
}

// runFeed runs r, then tells the panel it stopped. Run reports only
// ErrNoPermission via onError; a failed prologue or cancelled context returns
// silently, and without this the toolbar would claim to collect with a dead
// Pause.
func (am *ActivityMonitor) runFeed(f *amFeed, r amRunner, ctx context.Context, rate time.Duration) {
	if ctx.Err() == nil {
		r.Run(ctx, rate)
	}
	am.app.postAndWake(func() { am.feedStopped(f, r) })
}

// feedStopped records that r's Run returned. Checks r is still f's runner,
// since Retry starts a new one.
func (am *ActivityMonitor) feedStopped(f *amFeed, r amRunner) {
	if !am.app.panelHosted(am) || f.runner != r {
		return
	}
	f.collecting = false
	if f.status == "" {
		f.status = collectionStoppedStatus
	}
	am.buildTools()
}

// feedError shows a failure in the header, keeping collected data: a failed
// tick on a busy server is ordinary, and the history explains it. A missing
// permission stops the collector, so the panel says so.
func (am *ActivityMonitor) feedError(f *amFeed, err error) {
	if !am.app.panelHosted(am) {
		return
	}
	f.status = err.Error()
	if f == &am.fabric.amFeed {
		am.fabric.SourceErrors = &fabricdata.FabricSourceErrors{Pool: err, Request: err}
		if sourceErrors, ok := errors.AsType[*fabricdata.FabricSourceErrors](err); ok {
			am.fabric.SourceErrors = sourceErrors
		}
	}
	if f == &am.fabric.amFeed && am.fabric.Snapshot != nil {
		f.status = "Stale: " + f.status
	}
	if errors.Is(err, activity.ErrNoPermission) {
		f.collecting = false
		am.buildTools()
	}
	am.syncLoading()
}

// applyInstanceSample stores an instance reading and rebuilds the tab. UI
// goroutine, via postAndWake.
func (am *ActivityMonitor) applyInstanceSample(s amInstanceSample) {
	if !am.app.panelHosted(am) {
		return
	}
	am.inst.sample = s
	// The tab's own clock, not the newest row's: rows carry the server's window
	// boundaries, which don't vouch for freshness. The time axis labels what
	// each bucket covers.
	am.inst.setSampleTime(s.At)
	am.inst.status = ""
	am.instance = am.buildInstanceView()
	am.invalidateView()
}

// restartCollector restarts the active tab's collector. The connection is still
// open, so a failed prologue or dropped tick doesn't cost the panel.
func (am *ActivityMonitor) restartCollector() {
	f := am.feed()
	if f.collecting || f.restart == nil {
		return
	}
	f.status = ""
	f.restart()
}

// applyTempDBSample stores a tempdb tick and rebuilds the tab. UI goroutine,
// via postAndWake.
func (am *ActivityMonitor) applyTempDBSample(s activity.TempDBSample) {
	if !am.app.panelHosted(am) {
		return
	}
	am.tdStore.Append(s)
	am.td.setSampleTime(s.At)
	am.td.status = ""
	am.tempdb = am.buildTempDBView()
	am.invalidateView()
}

// applySample stores a tick and rebuilds both dashboards. UI goroutine, via
// postAndWake.
func (am *ActivityMonitor) applySample(s activity.Sample) {
	if !am.app.panelHosted(am) {
		return
	}
	am.store.Append(s)
	am.act.setSampleTime(s.At)
	am.act.status = ""
	am.rebuild()
}

// rebuild refreshes both dashboards' view models.
func (am *ActivityMonitor) rebuild() {
	am.history = am.buildHistoryView()
	am.sample = am.buildSampleView()
	am.invalidateView()
}

// invalidateView marks the canvas stale so the next draw re-renders.
//
// A pinned tooltip is left alone: refreshTooltip moves it on the next draw once
// the hit map is rebuilt. Clearing it here would dismiss a pin on every tick,
// including TempDB ticks dismissing a History pin.
func (am *ActivityMonitor) invalidateView() {
	am.viewGen++
}

// adopt records a connection this panel opened, for Close to release.
func (am *ActivityMonitor) adopt(sc *db.ServerConn) {
	am.owned = append(am.owned, sc)
}

// SetBounds lays out the shared heading, tab/tool rows and active content.
func (am *ActivityMonitor) SetBounds(x, y, w, h int) {
	oldWidth := am.viewRect.W
	am.rect = core.Rect{X: x, Y: y, W: w, H: h}
	am.tabRect = core.Rect{X: x, Y: y + 2, W: w, H: min(max(h-2, 0), 1)}
	am.toolRect = core.Rect{X: x, Y: y + 3, W: w, H: min(max(h-3, 0), 1)}
	am.contentRect = core.Rect{X: x, Y: y + 4, W: w, H: max(h-4, 0)}
	if am.tab.fabricTab() {
		am.fabric.HeaderRect = core.Rect{X: x, Y: y, W: w, H: min(h, 1)}
		am.contentRect = core.Rect{X: x, Y: y + 5, W: w, H: max(h-5, 0)}
	}

	// Scrollbars are always present: bars appearing on overflow change the
	// viewport, which changes overflow, oscillating at certain sizes.
	am.viewRect = core.Rect{
		X: am.contentRect.X,
		Y: am.contentRect.Y,
		W: max(am.contentRect.W-1, 0),
		H: max(am.contentRect.H-1, 0),
	}
	am.blk.layout()
	am.sess.layout()
	if am.tab.fabricTab() && oldWidth != am.viewRect.W {
		am.resizeFabric()
	}
	am.buildTools()
}

// canvasSize keeps Fabric's selected history independently of viewport width.
// Native dashboards widen their time series when the viewport grows.
func (am *ActivityMonitor) canvasSize() (int, int) {
	var cw, ch int
	switch am.tab {
	case amTabFabricPools, amTabFabricWarehouse:
		cw = am.viewRect.W
		return cw, fabricui.FabricCanvasHeight(1, am.tab == amTabFabricWarehouse)
	case amTabSample:
		cw, ch = dashboard.SampleCanvasW, dashboard.SampleCanvasH-1
	case amTabTempDB:
		cw, ch = dashboard.TempDBCanvasW, dashboard.TempDBCanvasH
	case amTabInstance:
		cw, ch = dashboard.InstanceCanvasW, dashboard.InstanceCanvasH
	default:
		cw, ch = dashboard.HistoryCanvasW, dashboard.HistoryCanvasH
	}
	return max(cw, am.viewRect.W), ch - 1
}

// viewport is the active tab's viewport, its geometry refreshed from viewRect
// and the tab's canvas (none on non-canvas tabs, making scroll keys return
// false). The offset is not clamped here: every scroll clamps and goes through
// panned, and Draw's clamp after a resize does too, so it drops the tooltip
// like any other pan.
func (am *ActivityMonitor) viewport() *core.Viewport {
	vp := &am.vp[am.tab]
	vp.View = am.viewRect
	// The outside bars take contentRect's last column and row, against the
	// panel frame's side and bottom (docs/ui-rules.md § Panels).
	vp.FrameRight, vp.FrameBottom = true, true
	vp.ContentW, vp.ContentH = 0, 0
	if am.tab.canvasTab() {
		vp.ContentW, vp.ContentH = am.canvasSize()
	}
	return vp
}

// panned drops the pinned tooltip after a pan (it would cover what the user
// scrolled to) and passes moved through.
func (am *ActivityMonitor) panned(moved bool) bool {
	if moved {
		am.tooltip = nil
	}
	return moved
}

// visibleTabs is this connection's tab bar, in order: every tab minus those the
// engine edition has no data for (Instance is Azure-only). Per-tab arrays stay
// indexed by amTab.
func (am *ActivityMonitor) visibleTabs() []amTab {
	if am.conn.IsFabricDW() {
		return []amTab{amTabFabricPools, amTabFabricWarehouse, amTabBlock}
	}
	azure := serverIsAzure(am.conn)
	out := make([]amTab, 0, len(amAllTabs))
	for _, t := range amAllTabs {
		if t.fabricTab() {
			continue
		}
		if t.azureOnly() && !azure {
			continue
		}
		out = append(out, t)
	}
	return out
}

// tabVisible reports whether t is offered on this connection.
func (am *ActivityMonitor) tabVisible(t amTab) bool {
	return slices.Contains(am.visibleTabs(), t)
}

// setTab switches tabs and rebuilds the toolbar. An unoffered tab is refused.
func (am *ActivityMonitor) setTab(t amTab) {
	if t == am.tab || !am.tabVisible(t) {
		return
	}
	am.killLookup.Abandon()
	wasFabric := am.tab.fabricTab()
	if pt := am.procTab(); pt != nil && pt.grid != nil {
		pt.grid.ClearCellTooltip()
	}
	am.tab = t
	am.tooltip = nil
	if t.fabricTab() {
		am.resizeFabric()
	}
	if t.fabricTab() || wasFabric {
		am.SetBounds(am.rect.X, am.rect.Y, am.rect.W, am.rect.H)
	} else {
		am.buildTools()
	}
	if pt := am.procTab(); pt != nil {
		pt.activate()
	}
}

// stepTab moves d places along visibleTabs, wrapping, so Tab never lands on an
// undrawn tab.
func (am *ActivityMonitor) stepTab(d int) {
	tabs := am.visibleTabs()
	if len(tabs) == 0 {
		return
	}
	i := slices.Index(tabs, am.tab)
	if i < 0 {
		// The active tab is no longer offered; land on the first visible one.
		am.setTab(tabs[0])
		return
	}
	am.setTab(tabs[((i+d)%len(tabs)+len(tabs))%len(tabs)])
}

// feed selects the active dashboard's collector. Procedure headers use their
// own result time instead.
func (am *ActivityMonitor) feed() *amFeed {
	switch am.tab {
	case amTabFabricPools, amTabFabricWarehouse:
		return &am.fabric.amFeed
	case amTabTempDB:
		return &am.td
	case amTabInstance:
		return &am.inst.amFeed
	}
	return &am.act
}

// setRate selects the active feed's interval by index and reports whether it
// changed.
func (am *ActivityMonitor) setRate(i int) bool {
	if !am.feed().setRate(i) {
		return false
	}
	am.buildTools()
	return true
}

// setPaused pauses or resumes the active tab's feed; the feeds are independent.
func (am *ActivityMonitor) setPaused(v bool) {
	am.feed().setPaused(v)
	if am.tab.fabricTab() && !v && !am.fabric.collecting && am.fabric.Columns > 0 {
		am.refreshFabric()
	}
	am.buildTools()
}
