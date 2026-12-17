package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

// query_store_panel_input.go holds the Query Store panel's keyboard and mouse
// handling, including the gesture routing described in ARCHITECTURE.md § The
// mouseDragging idiom.

// HandleKey routes a key to whichever grid holds focus, after the panel's own
// bindings. It returns false for anything it didn't act on: App reaches its own
// bindings (Tab out, Escape, the menu keys) only on a false, so the panel is
// otherwise a keyboard trap.
func (p *QueryStorePanel) HandleKey(ev *tcell.EventKey) bool {
	p.applyFocus()
	// A grid's value popup is drawn over everything the panel has, so it gets first
	// refusal (as QueryPanel.HandleKey).
	if g := p.overlayGrid(); g != nil {
		return g.HandleKey(ev)
	}
	// F5 is the Refresh cell's action through the same gate as the click path: a key
	// must not do what a dimmed button refuses.
	if ev.Key() == tcell.KeyF5 {
		p.sel.RunCell(qsToolRefresh)
		return true
	}
	// Query Wait Statistics' two levels: Enter on a category row opens its queries,
	// Escape or Backspace goes back. Only what the drill acts on is consumed, so
	// Escape on the category list still reaches App.
	if p.focusGroup.Selected() == qsFocusReport {
		switch ev.Key() {
		case tcell.KeyEnter:
			if p.drillIn() {
				return true
			}
		case tcell.KeyEscape, tcell.KeyBackspace, tcell.KeyBackspace2:
			if p.drillOut() {
				return true
			}
		}
	}
	// Ctrl+Up/Down resizes the panes. Offered before the focused grid so its own
	// Ctrl+Arrow handling doesn't swallow it. The chart splitter goes first: it is
	// the one a user reaches for, and both answer the same key.
	if p.chartSplit.HandleKey(ev) || p.planSplit.HandleKey(ev) {
		p.CancelMouseDrag()
		p.layoutChildren()
		return true
	}
	return p.focusGroup.HandleKey(ev)
}

// overlayGrid is whichever grid has a value popup open, nil when neither. Only
// one can: a popup opens on the focused grid and closes when focus leaves.
func (p *QueryStorePanel) overlayGrid() *controls.DataGrid {
	g, _ := core.OpenOverlay(p.grid, p.plansGrid)
	return g
}

// OverlayActive implements layout.OverlayPanel.
func (p *QueryStorePanel) OverlayActive() bool { return p.overlayGrid() != nil }

// focusedGrid is the grid the keyboard is on.
func (p *QueryStorePanel) focusedGrid() *controls.DataGrid {
	g, _ := p.focusGroup.Child().(*controls.DataGrid)
	return g
}

// setFocus moves the keyboard between the two grids.
func (p *QueryStorePanel) setFocus(f qsFocus) {
	p.applyFocus()
	p.focusGroup.Select(f)
}

// HandleMouse routes a mouse event to whichever sub-region owns it. The gesture
// rules are the five in ARCHITECTURE.md § The mouseDragging idiom: a press claims
// the gesture until its release (dragZone), and a release is forwarded to every
// latch-bearing child wherever the pointer ended up.
func (p *QueryStorePanel) HandleMouse(ev *tcell.EventMouse) bool {
	overlay := p.overlayGrid()
	mx, my := ev.Position()

	// Release: forwarded to both splitters and both grids wherever the pointer is, so
	// a drag that ended outside the panel still clears their latches. Otherwise a
	// grid treats the next click as a continuation of the last drag's anchor.
	if ev.Buttons() == tcell.ButtonNone {
		p.dragZone.Release()
		base := ev
		if overlay != nil {
			base = core.ReleaseNowhere(ev)
		}
		handled := false
		chart := p.chartSplit.HandleMouse(base)
		plan := p.planSplit.HandleMouse(base)
		if chart || plan {
			p.layoutChildren()
			handled = true
		}
		for _, grid := range []*controls.DataGrid{p.grid, p.plansGrid} {
			childEv := base
			if grid == overlay {
				childEv = ev
			}
			if grid.HandleMouse(childEv) {
				handled = true
			}
		}
		return handled
	}
	if p.dragZone.Cancelled() {
		return true
	}
	if overlay != nil {
		return overlay.HandleMouse(ev)
	}
	// Everything from the press that armed dragZone to its release belongs to the
	// sub-region that claimed it, wherever the pointer drifted, hence this outranks
	// the bounds check. A wheel tick mid-gesture is swallowed, not routed.
	if p.dragZone.Route(ev, p.routeDrag) {
		return true
	}
	if mx < p.rect.X || mx >= p.rect.X+p.rect.W {
		return false
	}
	p.dragZone.Arm(ev, qsZoneChartSplit)
	if p.chartSplit.HandleMouse(ev) {
		p.layoutChildren()
		return true
	}
	p.dragZone.Arm(ev, qsZonePlanSplit)
	if p.planSplit.HandleMouse(ev) {
		p.layoutChildren()
		return true
	}
	p.dragZone.Arm(ev, qsZoneToolbar)
	if ev.Buttons() == tcell.Button1 && p.handleToolbarPress(mx, my) {
		return true
	}
	if ev.Buttons() == tcell.Button1 || ev.Buttons() == tcell.Button2 {
		if p.plansGrid.Bounds().Contains(mx, my) {
			p.dragZone.ArmButton(ev, qsZonePlans, ev.Buttons())
			p.setFocus(qsFocusPlans)
			return p.plansGrid.HandleMouse(ev)
		}
		if p.grid.Bounds().Contains(mx, my) {
			p.dragZone.ArmButton(ev, qsZoneGrid, ev.Buttons())
			p.setFocus(qsFocusReport)
			return p.grid.HandleMouse(ev)
		}
		p.dragZone.Arm(ev, qsZoneUnclaimed)
		return false
	}
	if p.plansGrid.HandleMouse(ev) {
		return true
	}
	return p.grid.HandleMouse(ev)
}

// handleToolbarPress runs the toolbar cell under the pointer, and reports whether
// the press belonged to a toolbar row at all. The action runs on the press, so
// tcell's repeats while the button stays down must not reach it again
// (qsZoneToolbar swallows them in routeDrag). Press runs a cell through the
// row's gate, which drawToolRow dims on, so a dimmed cell is inert, not merely
// grey.
func (p *QueryStorePanel) handleToolbarPress(mx, my int) bool {
	for _, t := range []struct {
		r   core.Rect
		row *controls.ToolRow
	}{{p.selRect, &p.sel}, {p.actRect, &p.acts}} {
		if t.row.Press(t.r, mx, my, p.app.contextMenu, p.rect) {
			return true
		}
	}
	return false
}

// routeDrag delivers a held-Button1 event to the sub-region that armed the
// gesture. qsZoneToolbar and qsZoneUnclaimed swallow it: the action already ran on
// the press, and owning the gesture only keeps other regions from seeing the
// repeats.
func (p *QueryStorePanel) routeDrag(ev *tcell.EventMouse, zone qsDragZone) {
	switch zone {
	case qsZoneChartSplit:
		if p.chartSplit.HandleMouse(ev) {
			p.layoutChildren()
		}
	case qsZonePlanSplit:
		if p.planSplit.HandleMouse(ev) {
			p.layoutChildren()
		}
	case qsZoneGrid:
		p.grid.HandleMouse(ev)
	case qsZonePlans:
		p.plansGrid.HandleMouse(ev)
	}
}

// FocusedClipboardTarget implements core.ClipboardHost: the grid with the
// keyboard (the queries or the plans).
func (p *QueryStorePanel) FocusedClipboardTarget() clipboardTarget {
	return gridClipboardTarget(p.focusedGrid())
}
