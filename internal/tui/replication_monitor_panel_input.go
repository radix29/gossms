package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

// replication_monitor_panel_input.go is Replication Monitor's keyboard and
// mouse handling, with the gesture routing of ARCHITECTURE.md § The
// mouseDragging idiom.

// HandleKey routes a key: F5 refreshes, Tab walks the four grids and then leaves (false,
// so App moves focus on), Ctrl+Up/Down resize the panes, and the rest goes to
// the focused grid.
func (p *ReplicationMonitorPanel) HandleKey(ev *tcell.EventKey) bool {
	p.applyFocus()
	if g := p.overlayGrid(); g != nil {
		return g.HandleKey(ev)
	}
	switch ev.Key() {
	case tcell.KeyF5:
		p.refreshTools.RunCell(0)
		return true
	}
	for _, sp := range p.splits {
		if sp.HandleKey(ev) {
			p.CancelMouseDrag()
			p.layoutChildren()
			return true
		}
	}
	return p.focusGroup.HandleKey(ev)
}

// overlayGrid is the grid with a value popup or cell menu open, if any.
func (p *ReplicationMonitorPanel) overlayGrid() *controls.DataGrid {
	grids := p.grids()
	g, _ := core.OpenOverlay(grids[:]...)
	return g
}

// OverlayActive implements layout.OverlayPanel.
func (p *ReplicationMonitorPanel) OverlayActive() bool { return p.overlayGrid() != nil }

// HandleMouse routes a mouse event to the sub-region that owns it: a press
// claims the gesture until its release, and a release goes to every
// latch-bearing child wherever the pointer ended.
func (p *ReplicationMonitorPanel) HandleMouse(ev *tcell.EventMouse) bool {
	overlay := p.overlayGrid()
	mx, my := ev.Position()
	if ev.Buttons() == tcell.ButtonNone {
		p.dragZone.Release()
		base := ev
		if overlay != nil {
			base = core.ReleaseNowhere(ev)
		}
		handled := false
		for _, sp := range p.splits {
			if sp.HandleMouse(base) {
				p.layoutChildren()
				handled = true
			}
		}
		for _, g := range p.grids() {
			childEv := base
			if g == overlay {
				childEv = ev
			}
			if g.HandleMouse(childEv) {
				handled = true
			}
		}
		p.dragGrid = nil
		return handled
	}
	if p.dragZone.Cancelled() {
		return true
	}
	if overlay != nil {
		return overlay.HandleMouse(ev)
	}
	if p.dragZone.Route(ev, p.routeDrag) {
		return true
	}
	if !p.rect.Contains(mx, my) {
		return false
	}
	if ev.Buttons() == tcell.Button1 && p.refreshRect.Contains(mx, my) {
		p.dragZone.Arm(ev, rmZoneToolbar)
		p.refreshTools.RunCell(0)
		return true
	}
	if ev.Buttons() == tcell.Button1 && my == p.rect.Y {
		p.dragZone.Arm(ev, rmZoneToolbar)
		return true
	}
	for i, sp := range p.splits {
		p.dragZone.Arm(ev, rmZoneSplit)
		if sp.HandleMouse(ev) {
			p.dragSplit = i
			p.layoutChildren()
			return true
		}
	}
	p.dragZone.Arm(ev, rmZoneToolbar)
	if ev.Buttons() == tcell.Button1 && p.tools.Press(p.toolRect, mx, my, p.app.contextMenu, p.rect) {
		return true
	}
	if ev.Buttons() == tcell.Button1 || ev.Buttons() == tcell.Button2 {
		for i, g := range p.grids() {
			if g.Bounds().Contains(mx, my) {
				p.dragZone.ArmButton(ev, rmZoneGrid, ev.Buttons())
				p.dragGrid = g
				p.setFocus(rmFocus(i))
				return g.HandleMouse(ev)
			}
		}
		p.dragZone.Arm(ev, rmZoneUnclaimed)
		return false
	}
	// The wheel: the grid under the pointer.
	for _, g := range p.grids() {
		if g.Bounds().Contains(mx, my) {
			return g.HandleMouse(ev)
		}
	}
	return false
}

// routeDrag delivers a held-Button1 event to whatever claimed the gesture;
// the toolbar and an unclaimed press swallow it.
func (p *ReplicationMonitorPanel) routeDrag(ev *tcell.EventMouse, zone rmDragZone) {
	switch zone {
	case rmZoneSplit:
		if p.splits[p.dragSplit].HandleMouse(ev) {
			p.layoutChildren()
		}
	case rmZoneGrid:
		if p.dragGrid != nil {
			p.dragGrid.HandleMouse(ev)
		}
	}
}

// FocusedClipboardTarget implements core.ClipboardHost: the grid with the
// keyboard.
func (p *ReplicationMonitorPanel) FocusedClipboardTarget() clipboardTarget {
	return gridClipboardTarget(p.focusedGrid())
}
