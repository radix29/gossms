package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/db"
	fabricdata "github.com/radix29/gossms/internal/fabricdw"
	"github.com/radix29/gossms/internal/query"
	fabricui "github.com/radix29/gossms/internal/tui/fabricdw"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/layout"
)

var amFabricRates = fabricui.Rates
var amFabricRateLabels = fabricui.RateLabels
var amFabricHistories = fabricui.Histories
var amFabricHistoryLabels = fabricui.HistoryLabels

const amFabricInterval = fabricui.Interval

func (pt *amProcTab) fabricBlock() bool {
	return pt.am.conn.IsFabricDW() && pt == pt.am.blk
}

func (pt *amProcTab) runName() string {
	if pt.fabricBlock() {
		return "Fabric DW blocking (" + pt.am.warehouse + ")"
	}
	return pt.proc.Qualified(pt.loc)
}

func (pt *amProcTab) refreshFabricBlock() {
	conn, warehouse := pt.conn, pt.am.warehouse
	pt.busy = true
	pt.setStatus("Reading " + pt.runName() + "...")
	pt.am.buildTools()
	pt.am.app.safegoRepair("reading Fabric blocking", pt.panicRepair, func() {
		snapshot, err := fabricdata.ReadBlocking(conn.Server.Context(), conn.Server, warehouse)
		var result *query.Result
		if err != nil {
			result = &query.Result{Messages: []query.Message{{Text: err.Error(), IsError: true}}}
		} else {
			result = fabricui.BlockingResult(snapshot)
		}
		pt.am.app.postAndWake(func() {
			if !pt.am.app.panelHosted(pt.am) || pt.conn != conn {
				return
			}
			if err != nil {
				pt.applyResult(result)
				return
			}
			pt.credit = fabricui.BlockingCredit
			if snapshot.IdleTextUnavailable {
				pt.credit += " Idle SQL text unavailable."
			}
			pt.applyResult(result)
		})
	})
}

type amFabricFeed struct {
	amFeed
	fabricui.State
	refreshPending bool
	stopDial       context.CancelFunc
}

func (am *ActivityMonitor) initFabric() {
	am.fabric.State = fabricui.NewState(fabricui.Host{
		Post:    am.app.postAndWake,
		Hosted:  func() bool { return am.app.panelHosted(am) },
		Animate: am.app.animateUntil,
		Changed: func() { am.tooltip = nil; am.invalidateView(); am.buildTools() },
		Menu:    am.app.contextMenu,
		Source: func() any {
			return struct {
				warehouse string
				tab       amTab
			}{am.warehouse, am.tab}
		},
		SetHistory: am.setFabricHistory,
	})
	am.fabric.amFeed = amFeed{
		rates: amFabricRates, rateLabels: amFabricRateLabels, rateIdx: 1,
		status: noSamplesStatus, restart: am.startFabricPoller,
	}
	am.tab = amTabFabricPools
	am.fabric.HistoryIndex = slices.Index(amFabricHistories, 24*time.Hour)
	am.warehouse = am.app.activityMonitorWarehouse(am.conn)
	am.fabric.BindControls()
}

func (a *App) activityMonitorEnabled() bool {
	sc := a.activeServerConn()
	return sc != nil && (sc.IsFabricDW() || gate.Allows(sc, "", gate.ViewServerState))
}

func (a *App) activityMonitorMenuItem(sc *db.ServerConn) controls.MenuItem {
	item := controls.MenuItem{Label: "Activity Monitor", Action: func() { a.showActivityMonitorFor(sc) }}
	if !sc.IsFabricDW() {
		item = gate.Item(item, sc, "", gate.ViewServerState)
	}
	return item
}

func (a *App) activityMonitorWarehouse(sc *db.ServerConn) string {
	if !sc.IsFabricDW() {
		return ""
	}
	name := sc.CloneOpts().Database
	if n := a.explorer.Selected(); n != nil && resolveConn(n) == sc && n.data.DBName != "" {
		name = n.data.DBName
	}
	if strings.EqualFold(name, "master") {
		return ""
	}
	return name
}

func (am *ActivityMonitor) bindFabricWarehouse(node *explorerNode) bool {
	if !am.conn.IsFabricDW() || am.warehouse != "" || node == nil ||
		resolveConn(node) != am.conn || node.data.DBName == "" || strings.EqualFold(node.data.DBName, "master") {
		return false
	}
	name := node.data.DBName
	if idx := am.app.panels.FindIndex(func(p layout.Panel) bool {
		other, ok := p.(*ActivityMonitor)
		return ok && other.conn == am.conn && gosmo.SameName(serverCollation(am.conn), other.warehouse, name)
	}); idx >= 0 {
		am.app.panels.SetActiveIndex(idx)
		return false
	}
	am.warehouse = name
	am.fabric.status = noSamplesStatus
	am.invalidateView()
	return true
}

func (am *ActivityMonitor) fabricInterval() time.Duration {
	return amFabricInterval
}

func (am *ActivityMonitor) fabricBuckets() int {
	return int(amFabricHistories[am.fabric.HistoryIndex] / am.fabricInterval())
}

func (am *ActivityMonitor) startFabricPoller() {
	conn := am.feedConn
	if conn == nil || conn.Server == nil || am.warehouse == "" || am.fabric.Columns <= 0 {
		return
	}
	am.fabric.refreshPending = false
	interval, columns, warehouse := am.fabricInterval(), am.fabricBuckets(), am.warehouse
	startFeed(am, &am.fabric.amFeed, conn.Server.Context(), "reading Fabric Query Insights",
		func(onSample func(fabricdata.FabricSnapshot), onError func(error)) amRunner {
			return activity.NewPoller(nil,
				func(ctx context.Context) (*fabricdata.FabricSnapshot, error) {
					defer am.fabric.BeginLoad(ctx)()
					return fabricdata.Read(ctx, conn.Server, warehouse, interval, columns)
				}, onSample, onError)
		}, am.applyFabricSnapshot)
}

func (am *ActivityMonitor) refreshFabric() {
	if am.warehouse == "" {
		if am.bindFabricWarehouse(am.app.explorer.Selected()) {
			am.fabric.refreshPending = true
			am.app.connectForActivityMonitor(am, am.conn)
		}
		return
	}
	if am.fabric.runner != nil && am.fabric.collecting {
		am.fabric.runner.Trigger()
		return
	}
	if am.feedConn == nil {
		am.fabric.refreshPending = true
		am.app.connectForActivityMonitor(am, am.conn)
		return
	}
	am.startFabricPoller()
}

func (am *ActivityMonitor) setFabricHistory(i int) {
	if i < 0 || i >= len(amFabricHistories) || i == am.fabric.HistoryIndex {
		return
	}
	am.fabric.HistoryIndex = i
	am.resetFabricWindow()
}

func (am *ActivityMonitor) resetFabricWindow() {
	am.stopFabricPoller()
	am.fabric.Gutter = 0
	am.fabric.Snapshot = nil
	am.fabric.Buckets = nil
	am.fabric.SourceErrors = nil
	am.fabric.setSampleTime(time.Time{})
	am.fabric.status = noSamplesStatus
	am.tooltip = nil
	am.invalidateView()
	am.fabric.Columns = 0
	am.resizeFabric()
	am.buildTools()
}

func (am *ActivityMonitor) stopFabricPoller() {
	if am.fabric.cancel != nil {
		am.fabric.cancel()
		am.fabric.cancel = nil
	}
	if am.fabric.runner != nil {
		am.fabric.runner.Stop()
		am.fabric.runner = nil
	}
	am.fabric.collecting = false
}

func (am *ActivityMonitor) resizeFabric() {
	if !am.tab.fabricTab() {
		return
	}
	v := am.buildFabricView()
	columns := fabricui.FabricColumns(am.viewport().View.W, v)
	// Shared buckets must fit both chart sets before switching tabs.
	v.WarehouseActivity = !v.WarehouseActivity
	columns = min(columns, fabricui.FabricColumns(am.viewport().View.W, v))
	if columns > 0 {
		// Keep the largest observed gutter until the window changes, so numeric
		// auto-scaling cannot make plots and scroll positions oscillate.
		am.fabric.Gutter = max(am.fabric.Gutter, am.viewport().View.W-2-columns)
	}
	if columns == am.fabric.Columns {
		return
	}
	previous := am.fabric.Columns
	am.fabric.Columns = columns
	am.invalidateView()
	if columns == 0 {
		am.tooltip = nil
		am.fabric.status = "Widen the panel to display history."
		am.stopFabricPoller()
		return
	}
	if strings.HasPrefix(am.fabric.status, "Widen the panel") {
		am.fabric.status = ""
	}
	if previous == 0 && !am.fabric.paused {
		am.startFabricPoller()
	}
}

func (am *ActivityMonitor) applyFabricSnapshot(s fabricdata.FabricSnapshot) {
	am.fabric.Snapshot = &s
	am.fabric.SourceErrors = nil
	am.fabric.setSampleTime(s.At)
	var statuses []string
	if s.PoolError != nil {
		statuses = append(statuses, "Pool: "+s.PoolError.Error())
	}
	if s.RequestError != nil {
		statuses = append(statuses, "Requests: "+s.RequestError.Error())
	}
	am.fabric.status = strings.Join(statuses, "; ")
	am.invalidateView()
	am.resizeFabric()
	am.buildTools()
}

func (am *ActivityMonitor) showFabricPinDetails() bool {
	if !am.tab.fabricTab() || am.tooltip == nil {
		return false
	}
	p := am.tooltip
	if key, ok := am.canvas().RenderedKey(); !ok || key.gen != am.viewGen {
		return true
	}
	rows := []PropertyRow{
		{Key: "Time", Value: p.Caption},
		{Key: "UTC time", Value: am.fabric.UTCSourceTime(p.Time)},
	}
	firstSeries := len(rows)
	for _, row := range p.Rows {
		rows = append(rows, PropertyRow{Key: row.Label, Value: row.Value})
	}
	for _, hit := range am.canvas().PlotHits() {
		if hit.Title != p.Chart {
			continue
		}
		for i, series := range hit.Series {
			value := hit.Value(series, hit.Bucket(p.Col))
			if am.tab == amTabFabricPools {
				rows[firstSeries+i].Value = fabricdata.FormatPoolNumber(value)
			} else {
				rows[firstSeries+i].Value = fabricdata.FormatFabricNumber(value)
			}
		}
		break
	}
	am.app.propsDialog().ShowGenericPropertiesSized(p.Chart, rows, max(80, am.rect.W), max(20, am.rect.H))
	return true
}

func (am *ActivityMonitor) buildFabricView() fabricui.FabricView {
	return am.fabric.BuildView(am.header(), am.warehouse, am.tab == amTabFabricWarehouse)
}

func (am *ActivityMonitor) fabricHeader() fabricui.FabricView {
	return am.fabric.Header(am.header(), am.warehouse)
}

func (am *ActivityMonitor) buildFabricControls(history int) {
	page, ok := am.group.ActiveContent().(*amCanvasPage)
	if !ok || history < 0 {
		return
	}
	am.fabric.BuildControls(fabricui.ToolbarLayout{
		Extra: page.extra, History: am.tools.Cells[history].Rect,
		PoolTab: am.tab == amTabFabricPools,
	})
}

func (am *ActivityMonitor) fabricTimes() []string {
	chart := ""
	if am.tooltip != nil {
		chart = am.tooltip.Chart
	} else if len(am.canvas().PlotHits()) > 0 {
		chart = am.canvas().PlotHits()[0].Title
	}
	return am.fabric.Times(chart)
}

func (am *ActivityMonitor) fabricPinDetails(p *charts.Pin) {
	if am.tab.fabricTab() {
		am.fabric.PinDetails(p)
	}
}
