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

type amFabricFeed struct {
	amFeed
	fabricui.State
	refreshPending bool
	stopDial       context.CancelFunc
}

func (am *ActivityMonitor) initFabric() {
	am.fabric.State = fabricui.NewState(fabricui.Host{
		Post:     am.app.postAndWake,
		Hosted:   func() bool { return am.app.panelHosted(am) },
		Animate:  am.app.animateUntil,
		Changed:  func() { am.tooltip = nil; am.invalidateView(); am.buildTools() },
		ShowMenu: am.app.contextMenu.Show,
		Feed: func() fabricui.FeedState {
			f := &am.fabric.amFeed
			return fabricui.FeedState{RateIndex: f.rateIdx, Paused: f.paused,
				Stopped: f.stopped(), Collecting: f.collecting, Connecting: am.connecting,
				Connected: am.feedConn != nil, Warehouse: am.warehouse}
		},
		Refresh: am.refreshFabric, SetRate: am.setRate, SetPaused: am.setPaused,
	})
	am.fabric.amFeed = amFeed{
		rates: amFabricRates, rateLabels: amFabricRateLabels, rateIdx: 1,
		status: noSamplesStatus, restart: am.startFabricPoller,
	}
	am.tab = amTabFabricPools
	am.fabric.HistoryIndex = 2
	am.warehouse = am.app.activityMonitorWarehouse(am.conn)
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

func (am *ActivityMonitor) fabricBucketLabel() string {
	return "5 min"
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
	if conn := am.feedConn; conn != nil {
		target := conn.CloneOpts().Database
		if target != "" && !gosmo.SameName(serverCollation(conn), target, am.warehouse) {
			am.stopFabricPoller()
			am.feedConn = nil
			am.owned = slices.DeleteFunc(am.owned, func(sc *db.ServerConn) bool { return sc == conn })
			conn.Close()
		}
	}
	if r, ok := am.fabric.runner.(interface{ Trigger() }); ok && am.fabric.collecting {
		r.Trigger()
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
	am.fabric.sampleTime = ""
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
	v := am.buildFabricView()
	columns := fabricui.FabricColumns(am.viewRect.W, v)
	// Shared buckets must fit both chart sets before switching tabs.
	v.WarehouseActivity = !v.WarehouseActivity
	columns = min(columns, fabricui.FabricColumns(am.viewRect.W, v))
	if columns > 0 {
		// Keep the largest observed gutter until the window changes, so numeric
		// auto-scaling cannot make plots and scroll positions oscillate.
		am.fabric.Gutter = max(am.fabric.Gutter, am.viewRect.W-2-columns)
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
	am.fabric.sampleTime = s.At.Local().Format("15:04:05 -07:00")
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
	if am.canvasKey.gen != am.viewGen {
		return true
	}
	rows := []PropertyRow{{Key: "Time", Value: p.Caption}}
	for _, row := range p.Rows {
		rows = append(rows, PropertyRow{Key: row.Label, Value: row.Value})
	}
	for _, hit := range am.hits {
		if hit.Title != p.Chart {
			continue
		}
		for i, series := range hit.Series {
			value := hit.Value(series, hit.Bucket(p.Col))
			rows[i+1].Value = fabricdata.FormatFabricNumber(value)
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

func (am *ActivityMonitor) buildFabricControls() {
	am.toolRect = am.fabric.BuildControls(fabricui.ToolbarLayout{
		Bounds: am.rect, Tab: am.tabRect, Rect: am.toolRect,
		PoolTab: am.tab == amTabFabricPools, Tools: &am.tools,
	})
}

func (am *ActivityMonitor) fabricTimes() []string {
	chart := ""
	if am.tooltip != nil {
		chart = am.tooltip.Chart
	} else if len(am.hits) > 0 {
		chart = am.hits[0].Title
	}
	return am.fabric.Times(chart)
}

func (am *ActivityMonitor) fabricPinDetails(p *charts.Pin) {
	if am.tab.fabricTab() {
		am.fabric.PinDetails(p)
	}
}
