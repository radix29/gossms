package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
)

// hScrollStep is one horizontal scroll step; one column is too slow across a
// 150-column canvas.
const hScrollStep = 4

// amRefreshID names the shared Refresh cell, for R and F5.
const amRefreshID = "refresh"

// HandleKey routes keys for the active tab. Unhandled keys return false,
// including a scroll key at its boundary, so the keyboard can always leave.
func (am *ActivityMonitor) HandleKey(ev *tcell.EventKey) bool {
	// An open filter comes before the tabs' keys and shortcuts, but not before
	// a menu or popup opened over it.
	pt := am.procTab()
	if pt != nil && pt.filterEditing && !am.OverlayActive() {
		if handled, done := pt.handleFilterKey(ev); done {
			return handled
		}
	}
	if am.tabBar().HandleKey(ev) {
		return true
	}
	switch ev.Key() {
	case tcell.KeyF5:
		// Claimed even while Refresh is greyed: the app runs a query with an
		// F5 the panel leaves. An open cell menu or popup keeps the grid still.
		if !am.OverlayActive() {
			am.refreshTools.RunID(amRefreshID)
		}
		return true
	case tcell.KeyEscape:
		if pt == nil || pt.filterText == "" {
			return false
		}
		pt.setFilter("")
		return true
	case tcell.KeyRune:
		if ev.Modifiers()&tcell.ModCtrl != 0 || ev.Modifiers()&tcell.ModAlt != 0 {
			return false
		}
		return am.handleRune(core.EvRune(ev))
	}
	return false
}

// handleRune routes the common Refresh and the active tab's shortcuts, each
// through its toolbar cell, so a key can't do what a greyed cell refuses.
func (am *ActivityMonitor) handleRune(r rune) bool {
	if pt := am.procTab(); pt != nil {
		if i := pt.optionByKey(r); i >= 0 {
			am.tools.RunID(pt.optionID(i))
			return true
		}
	}
	switch r {
	case '/':
		if am.procTab() == nil {
			return false
		}
		am.tools.RunID(amFilterID)
		return true
	case 'v', 'V':
		if am.tab != amTabFabricPools {
			return false
		}
		// The picker's row is its one cell, there even when too narrow to show.
		am.fabric.PoolPicker.Row.RunCell(0)
		return true
	case 'd', 'D':
		return am.showFabricPinDetails()
	case 'p', 'P':
		if !am.tab.canvasTab() {
			return false
		}
		// Through the toolbar's Pause, so a stopped collector's Retry-only
		// toolbar leaves the key nothing to pause.
		am.tools.RunID("pause")
		return true
	case 'r', 'R':
		am.refreshTools.RunID(amRefreshID)
		return true
	case '+', '=':
		// Faster: a shorter interval, earlier in the list.
		return am.tab.canvasTab() && am.rateEnabled() && am.setRate(am.feed().rateIdx-1)
	case '-', '_':
		return am.tab.canvasTab() && am.rateEnabled() && am.setRate(am.feed().rateIdx+1)
	}
	return false
}

// HandleMouse delegates chrome, child routing and captured input to the group.
func (am *ActivityMonitor) HandleMouse(ev *tcell.EventMouse) bool {
	bar := am.tabBar()
	// A press outside an open filter applies it, as Enter does, and then does
	// what it does.
	if pt := am.procTab(); pt != nil && pt.filterEditing && !bar.MouseCaptured() && !am.OverlayActive() &&
		ev.Buttons()&(tcell.Button1|tcell.Button2) != 0 && !pt.filter.Bounds().Contains(ev.Position()) {
		pt.closeFilter()
	}
	return bar.HandleMouse(ev)
}
