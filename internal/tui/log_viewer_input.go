package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
)

// HandleKey keeps log commands outside the composition's child navigation.
func (lv *LogViewer) HandleKey(ev *tcell.EventKey) bool {
	defer lv.flushFollow() // the key may have closed the popup
	overlay := lv.OverlayActive()
	if viewerHandleKey(lv.GridDetailView, ev, logIDRefresh, lv.applyFilter) {
		return true
	}
	// F runs the Follow cell, through its gate; the grid had first refusal.
	if !overlay && !lv.FieldFocused() && ev.Key() == tcell.KeyRune && ev.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) == 0 {
		if r := core.EvRune(ev); r == 'f' || r == 'F' {
			lv.Tools.RunID(lv.followID())
			return true
		}
	}
	return false
}

// HandleMouse routes a mouse event through the composition, then installs a
// follow read that waited for the gesture or popup it ended.
func (lv *LogViewer) HandleMouse(ev *tcell.EventMouse) bool {
	lv.held = ev.Buttons()&(tcell.Button1|tcell.Button2|tcell.Button3) != 0
	defer lv.flushFollow()
	return lv.GridDetailView.HandleMouse(ev)
}
