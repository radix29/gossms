package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
)

func (p *ReplicationMonitorPanel) HandleKey(ev *tcell.EventKey) bool {
	return p.regions.HandleKey(ev)
}

func (p *ReplicationMonitorPanel) overlayGrid() *controls.DataGrid {
	g, _ := p.regions.OverlayChild().(*controls.DataGrid)
	return g
}

func (p *ReplicationMonitorPanel) OverlayActive() bool { return p.regions.OverlayActive() }
func (p *ReplicationMonitorPanel) HandleMouse(ev *tcell.EventMouse) bool {
	return p.regions.HandleMouse(ev)
}
func (p *ReplicationMonitorPanel) FocusedClipboardTarget() clipboardTarget {
	return p.regions.FocusedClipboardTarget()
}
