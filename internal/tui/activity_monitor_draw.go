package tui

import (
	"slices"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/tui/dashboard"
	fabricui "github.com/radix29/gossms/internal/tui/fabricdw"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/widgets"
)

// Draw renders the shared heading when present, controls and active tab.
func (am *ActivityMonitor) Draw(s tcell.Screen) {
	core.FillRect(s, am.rect, ' ', theme.StylePanel())
	if am.tab.fabricTab() {
		chrome := am.rect
		chrome.H = min(chrome.H, am.tabRect.Bottom()-chrome.Y)
		core.FillRect(s, chrome, ' ', theme.StyleChartSectionText())
		v := am.fabricHeader()
		if snap := am.fabric.Snapshot; snap != nil && len(snap.Times) > 0 {
			v.Times = []time.Time{snap.Times[0].Local(), snap.Times[len(snap.Times)-1].Local()}
			v.Interval = snap.Window.Interval
		}
		if am.fabric.Loading != nil && am.fabric.HeaderRect.H == fabricui.FabricHeaderHeight {
			v.Header.Status = "Loading" + widgets.SpinnerDots3.Frame(time.Since(am.fabric.LoadingAt))
		}
		fabricui.DrawFabricHeader(s, am.fabric.HeaderRect, v)
		am.fabric.PoolTools.DrawWithStyle(s, am.fabric.PoolRect, theme.StylePanel(), nil, false)
		if am.tab == amTabFabricPools && am.fabric.PoolRect.H == 1 && am.fabric.PoolTools.PrefixShown(am.fabric.PoolRect) {
			core.DrawTextClipped(s, am.fabric.PoolRect.X+1, am.fabric.PoolRect.Y, max(am.fabric.PoolRect.W-2, 0),
				theme.On(theme.Active().PanelBg, theme.Active().TextDim), "Pool:")
		}
		am.fabric.RefreshTools.DrawWithStyle(s, am.fabric.RefreshRect, theme.StyleChartSectionText(), nil, false)
	} else {
		r := am.rect
		r.H = min(r.H, 2)
		core.FillRect(s, r, ' ', theme.StyleChartSectionText())
		h := am.header()
		h.Resolution = ""
		dashboard.DrawMonitorHeader(s, r, h)
	}
	am.drawTabBar(s)
	am.drawToolbar(s)
	if am.tab.canvasTab() {
		am.drawDashboard(s)
		return
	}
	am.procTab().draw(s)
}

// tabBar returns the offered tabs' bar, built fresh each call; drawing and
// hit-testing share it so clicks land where they look. Its indices are
// positions in visibleTabs, not amTab values.
func (am *ActivityMonitor) tabBar() *controls.TabBar {
	tabs := am.visibleTabs()
	labels := make([]string, len(tabs))
	for i, t := range tabs {
		labels[i] = amTabLabels[t]
	}
	pal := theme.Active()
	b := &controls.TabBar{
		Labels: labels,
		Active: slices.Index(tabs, am.tab),
		Inset:  1,
		// Same background as the dashboard section bars, so the dividing
		// strips read as one system.
		BarStyle: tcell.StyleDefault.Background(pal.ChartSectionBg).Foreground(pal.Text),
		OnSelect: func(i int) { am.setTab(tabs[i]) },
	}
	if am.tab.fabricTab() {
		b.BarStyle = theme.StyleChartSectionText()
	}
	b.SetBounds(am.tabRect.X, am.tabRect.Y, am.tabRect.W)
	return b
}

// drawTabBar renders the offered tabs, styled like QueryPanel's result tabs.
func (am *ActivityMonitor) drawTabBar(s tcell.Screen) {
	if am.tabRect.H != 1 {
		return
	}
	am.tabBar().Draw(s)
}

// drawToolbar renders the active tab's refresh controls.
func (am *ActivityMonitor) drawToolbar(s tcell.Screen) {
	if am.toolRect.H != 1 {
		return
	}
	// Buttons wear the tooltip scheme: both are the panel's raised surfaces. Each
	// is dimmed from its Disabled field; More never is, its contents being gated
	// per control once opened. The prefix and collection state below go into
	// columns the cells leave free.
	prefixStyle := theme.StyleMenuDim()
	if am.tab.fabricTab() {
		prefixStyle = theme.StyleChartSectionText()
		am.tools.DrawWithStyle(s, am.toolRect, prefixStyle, nil, false)
	} else {
		am.tools.Draw(s, am.toolRect, nil, false)
	}
	if am.toolPrefix != "" && am.prefixVisible() {
		core.DrawTextClipped(s, am.toolRect.X+1, am.toolRect.Y, am.toolRect.W-2,
			prefixStyle, am.toolPrefix)
	}
	// Keep collector state, failures and sample spacing beside the controls;
	// the fixed heading above the tabs carries the refresh time.
	if am.tab.canvasTab() && !am.tab.fabricTab() {
		// Fit into the space the controls leave, rather than right-aligned over
		// the row and partly overpainted by buttons.
		avail := am.toolRect.Right() - am.toolsEnd - 1
		for _, text := range am.collectionState() {
			if core.DisplayWidth(text) <= avail {
				core.DrawTextRight(s, am.toolsEnd, am.toolRect.Y, avail,
					theme.StyleMenuDim(), text)
				break
			}
		}
	}

}

// drawDashboard blits the visible window of the active dashboard's fixed-size
// off-screen canvas, then the scrollbars. Panel proportions never depend on the
// viewport.
func (am *ActivityMonitor) drawDashboard(s tcell.Screen) {
	if am.viewRect.W <= 0 || am.viewRect.H <= 0 {
		return
	}
	cw, ch := am.canvasSize()
	previous := am.canvas
	c := am.dashboardCanvas(cw, ch)

	// Clamped here too: a resize can shrink the canvas under an older scroll
	// offset.
	vp := am.viewport()
	am.panned(vp.Clamp())
	c.Blit(s, core.Rect{X: vp.X, Y: vp.Y, W: am.viewRect.W, H: am.viewRect.H}, am.viewRect)

	pal := theme.Active()
	track := tcell.StyleDefault.Background(pal.GridHeader).Foreground(pal.Border)
	thumb := tcell.StyleDefault.Background(pal.BorderActive).Foreground(pal.BorderActive)
	vp.DrawScrollbars(s, track, thumb)

	// Last, so the tooltip sits on top. Re-resolved against the freshly rebuilt
	// hit map, moving it onto its sample's current column.
	if !am.tab.fabricTab() || am.fabric.PinNeedsRefresh(c != previous, *vp) {
		am.refreshTooltip()
	}
	am.drawTooltip(s, c)
}

// dashboardCanvas returns the active tab's canvas, re-rendering only when an
// input changed. Draw runs on every event and a full render (eleven charts on
// 150x61) costs milliseconds.
//
// Everything the render reads must be in the key, or the panel shows a stale
// dashboard.
func (am *ActivityMonitor) dashboardCanvas(cw, ch int) *core.Buffer {
	key := amCanvasKey{
		tab:      am.tab,
		w:        cw,
		h:        ch,
		gen:      am.viewGen,
		header:   am.header(),
		interval: am.drawInterval(),
		palette:  *theme.Active(),
	}
	if am.canvas != nil && am.canvasKey == key {
		return am.canvas
	}

	c := core.NewBuffer(cw, ch)
	// The panel ground first: the renders leave column gutters and the corner
	// under each Y axis unpainted, and Blit copies those cells as they are. Left
	// colourless they showed the screen's default ground (a strip of a different
	// shade), and DimArea skips them, so they stayed bright behind a dialog.
	c.Fill(' ', theme.StylePanel())
	r := c.Rect()
	if !am.tab.fabricTab() {
		// The native identity row now lives above the tabs. Keep the existing
		// renderers and chart clocks, placing that row just above the canvas.
		r.Y--
		r.H++
	}
	switch am.tab {
	case amTabFabricPools, amTabFabricWarehouse:
		am.hits, am.fabric.Buckets = fabricui.DrawFabric(c, c.Rect(), am.buildFabricView())
	case amTabSample:
		r.Y--
		r.H++
		v := am.sample
		v.Header = key.header
		am.hits = dashboard.DrawSample(c, r, v)
	case amTabTempDB:
		v := am.tempdb
		v.Header = key.header
		v.Interval = key.interval
		am.hits = dashboard.DrawTempDB(c, r, v)
	case amTabInstance:
		v := am.instance
		v.Header = key.header
		v.Interval = key.interval
		am.hits = dashboard.DrawInstance(c, r, v)
	default:
		v := am.history
		v.Header = key.header
		v.Interval = key.interval
		am.hits = dashboard.DrawHistory(c, r, v)
	}
	am.canvas, am.canvasKey = c, key
	return c
}

// drawInterval is the time one plotted column covers on the active tab, read at
// draw time since a rate change applies from the next tick.
//
// Native tabs use their collection rate except Instance, which plots fixed
// 15-second server windows. Fabric always reads five-minute buckets.
func (am *ActivityMonitor) drawInterval() time.Duration {
	if am.tab.fabricTab() {
		return am.fabricInterval()
	}
	if am.tab == amTabInstance {
		return instanceWindow
	}
	return am.feed().rate()
}
