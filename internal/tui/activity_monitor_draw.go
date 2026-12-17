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
	am.DrawContent(s)
	am.DrawOverlay(s)
}

func (am *ActivityMonitor) DrawContent(s tcell.Screen) {
	if am.tab.canvasTab() {
		if err := am.rateChoice.RefreshInline(); err != nil {
			am.app.setStatus(err.Error())
		}
		if am.tab.fabricTab() {
			history := len(am.tools.Cells) - 1
			cell := am.fabric.HistoryChoice.Button(&am.tools, history, am.app.contextMenu, func() core.Rect { return am.toolRect })
			cell.KeepVisible, cell.MinWidth = true, am.tools.Cells[history].MinWidth
			am.tools.Cells[history] = cell
		}
	}
	am.tabBar().DrawContent(s)
}

func (am *ActivityMonitor) DrawOverlay(s tcell.Screen) {
	am.group.DrawOverlay(s)
}

// tabBar binds the offered pages, current header data and collector actions.
// Its indices are positions in visibleTabs, not amTab values.
func (am *ActivityMonitor) tabBar() *controls.TabGroup {
	tabs := am.visibleTabs()
	if am.group == nil {
		am.group = controls.NewTabGroupWithPages(nil, func(i int) { am.setTab(am.tabs[i]) })
		am.group.OnFocus = func() { am.group.FocusContent(true) }
	}
	if !slices.Equal(am.tabs, tabs) {
		pages := make([]controls.TabPage, len(tabs))
		for i, tab := range tabs {
			var content controls.TabContent
			switch tab {
			case amTabSessions:
				content = am.sess
			case amTabBlock:
				content = am.blk
			default:
				content = &amCanvasPage{am: am, tab: tab}
			}
			pages[i] = controls.TabPage{Label: amTabLabels[tab], Content: content}
		}
		am.tabs = tabs
		am.group.SetPages(pages)
	}
	b := am.group
	b.SetActiveIndex(slices.Index(tabs, am.tab))
	b.Navigation = controls.TabNavigation{Cycling: true, ConsumeBoundary: true}
	b.Layout = controls.TabGroupLayout{HeaderRows: 2, KeepHeader: true}
	b.ActiveSummary = false
	b.Tools, b.ToolsPrefix, b.Menu = &am.tools, am.toolPrefix, am.app.contextMenu
	b.ToolsText, b.ReserveToolsText = "", false
	if am.tab.canvasTab() {
		b.ToolsText = am.collectionStatus()
	}
	if am.tab.fabricTab() {
		b.ReserveToolsText = b.ToolsText != "" && b.ToolsText != noSamplesStatus
	}
	h := am.header()
	refresh := h.SampleTime != "" || !h.SampleAt.IsZero()
	if am.initialLoading() {
		h.SampleTime = "Refreshing" + widgets.SpinnerDots3.Frame(time.Since(am.loadingAt))
	}
	b.Header = dashboard.MonitorHeader(h)
	b.Header.Title = true
	if refresh {
		b.Header.ActionLabel = refreshButtonLabel
		b.Header.ActionDisabled = am.refreshTools.Cells[0].Disabled
		b.Header.OnAction = func() { am.refreshTools.RunCell(0) }
	}
	b.SetBounds(am.rect.X, am.rect.Y, am.rect.W, am.rect.H)
	b.Focus(am.active)
	// AM cycles whole pages with Tab; it has no separate strip focus stop.
	b.FocusContent(true)
	return b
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
