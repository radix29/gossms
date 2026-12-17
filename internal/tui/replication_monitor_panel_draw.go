package tui

import (
	"slices"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

// replication_monitor_panel_draw.go is Replication Monitor's toolbar and
// drawing: one row of selectors over the four grids.

// The toolbar cells, in order.
const (
	rmToolAuto = iota
	rmToolHistory
	rmToolErrors
)

// buildTools makes the toolbar cells. Labels carry the selection, so they are
// refreshed every draw (refreshToolLabels).
func (p *ReplicationMonitorPanel) buildTools() {
	p.rateChoice.SetConfig(containers.ChoiceConfig[rmRate]{
		Values:  func() []rmRate { return rmRates },
		Current: func() (rmRate, bool) { return rmRates[p.rateIdx], true },
		Label:   func(rate rmRate) string { return rate.label },
		Choose: func(rate rmRate) {
			p.rateIdx = slices.Index(rmRates, rate)
			p.startTicker()
			if !p.busy && p.snap.note == "" && len(p.snap.pubs) > 0 {
				p.pubsGrid.SetStatus(p.summary())
			}
		},
		Prefix:  "Auto refresh:",
		Context: func() any { return p.conn },
	})
	p.windowChoice.SetConfig(containers.ChoiceConfig[rmWindow]{
		Values:  func() []rmWindow { return rmWindows },
		Current: func() (rmWindow, bool) { return rmWindows[p.windowIdx], true },
		Label:   func(window rmWindow) string { return window.label },
		Choose: func(window rmWindow) {
			p.windowIdx = slices.Index(rmWindows, window)
			p.loadSessions(false)
		},
		Prefix:  "History:",
		Context: func() any { return p.conn },
	})
	// A Refresh already running is simply grey; the selectors stay live.
	p.refreshTools.Cells = []controls.ToolCell{{Label: "Refresh", Action: p.Refresh}}
	p.refreshTools.Disabled = func(int) bool { return p.busy }
	p.tools.Cells = []controls.ToolCell{
		rmToolAuto:    {},
		rmToolHistory: {},
		rmToolErrors:  {Action: p.toggleErrorsOnly},
	}
	p.refreshToolLabels()
}

func (p *ReplicationMonitorPanel) refreshToolLabels() {
	p.tools.Cells[rmToolAuto] = p.rateChoice.Button(&p.tools, rmToolAuto, p.app.contextMenu, func() core.Rect { return p.rect })
	p.tools.Cells[rmToolHistory] = p.windowChoice.Button(&p.tools, rmToolHistory, p.app.contextMenu, func() core.Rect { return p.rect })
	if p.errorsOnly {
		p.tools.Cells[rmToolErrors].Label = "Failed sessions only: on"
	} else {
		p.tools.Cells[rmToolErrors].Label = "Failed sessions only: off"
	}
	p.tools.Cells[rmToolErrors].Selected = p.errorsOnly
}

func (p *ReplicationMonitorPanel) layoutTools() {
	p.toolEnd = p.tools.Layout(p.toolRect, "")
	p.refreshRect = panelRefreshRect(p.rect, true)
	p.refreshTools.Cells[0].Rect = p.refreshRect
}

func (p *ReplicationMonitorPanel) toggleErrorsOnly() {
	p.errorsOnly = !p.errorsOnly
	p.loadSessions(false)
}

// Draw renders the panel (Panel interface).
func (p *ReplicationMonitorPanel) Draw(s tcell.Screen) {
	p.DrawContent(s)
	p.DrawOverlay(s)
}

func (p *ReplicationMonitorPanel) DrawContent(s tcell.Screen) {
	p.refreshToolLabels()
	p.layoutTools()
	h := connectionHeader(p.app, p.conn)
	h.SampleAt = p.updated
	drawPanelTitle(s, p.rect, h, p.active, !p.refreshRect.IsZero(), p.busy)
	p.drawToolRow(s)
	for _, sp := range p.splits {
		sp.Draw(s)
	}
	grids := p.grids()
	for _, g := range grids {
		g.Draw(s)
	}
}

func (p *ReplicationMonitorPanel) DrawOverlay(s tcell.Screen) {
	// Last, over every grid: a cell's menu or value popup draws outside its grid, and
	// undrawn it still eats every key until Escape.
	for _, g := range p.grids() {
		g.DrawOverlay(s)
	}
}

// drawToolRow paints the selectors below the connection header.
func (p *ReplicationMonitorPanel) drawToolRow(s tcell.Screen) {
	p.tools.Draw(s, p.toolRect, nil, false)
}
