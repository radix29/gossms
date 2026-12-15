package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
)

// hScrollStep is one horizontal scroll step; one column is too slow across a
// 150-column canvas.
const hScrollStep = 4

// HandleKey routes keys for the active tab. Unhandled keys return false,
// including a scroll key at its boundary, so the keyboard can always leave.
func (am *ActivityMonitor) HandleKey(ev *tcell.EventKey) bool {
	if am.tabBar().HandleKey(ev) {
		return true
	}
	switch ev.Key() {
	case tcell.KeyRune:
		if ev.Modifiers()&tcell.ModCtrl != 0 || ev.Modifiers()&tcell.ModAlt != 0 {
			return false
		}
		return am.handleRune(core.EvRune(ev))
	}
	return false
}

// handleRune routes the common Refresh and the active tab's shortcuts.
func (am *ActivityMonitor) handleRune(r rune) bool {
	if pt := am.procTab(); pt != nil {
		if i := pt.optionByKey(r); i >= 0 {
			pt.toggleOption(i)
			return true
		}
	}
	switch r {
	case 'v', 'V':
		if am.tab != amTabFabricPools {
			return false
		}
		x, y := am.fabric.PoolTools.MenuAnchor(0, am.fabric.PoolRect)
		am.fabric.ShowPoolMenu(x, y)
		return true
	case 'd', 'D':
		return am.showFabricPinDetails()
	case 'p', 'P':
		if !am.tab.canvasTab() {
			return false
		}
		am.setPaused(!am.feed().paused)
		return true
	case 'r', 'R':
		am.refreshTools.RunCell(0)
		return true
	case '+', '=':
		// Faster: a shorter interval, earlier in the list.
		return am.tab.canvasTab() && am.setRate(am.feed().rateIdx-1)
	case '-', '_':
		return am.tab.canvasTab() && am.setRate(am.feed().rateIdx+1)
	}
	return false
}

// HandleMouse delegates chrome, child routing and captured input to the group.
func (am *ActivityMonitor) HandleMouse(ev *tcell.EventMouse) bool {
	return am.tabBar().HandleMouse(ev)
}
