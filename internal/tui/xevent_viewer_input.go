package tui

import (
	"github.com/gdamore/tcell/v3"
)

func (v *XEventViewer) HandleKey(ev *tcell.EventKey) bool {
	if v.OverlayActive() {
		defer v.catchUpAfterOverlay()
		return v.GridDetailView.HandleKey(ev)
	}
	switch ev.Key() {
	case tcell.KeyF5:
		if v.live {
			if !v.feed.running {
				v.runToolByID(xeToolFeed)
			}
		} else {
			v.runToolByID(xeToolRefresh)
		}
		return true
	case tcell.KeyF6:
		return v.runToolByID(xeToolPause)
	case tcell.KeyF7:
		v.editFilter()
		return true
	case tcell.KeyF8:
		v.runToolByID(xeToolColumns)
		return true
	case tcell.KeyF2:
		switch {
		case ev.Modifiers()&tcell.ModCtrl != 0:
			v.toggleBookmark()
		case ev.Modifiers()&tcell.ModShift != 0:
			v.nextBookmark(-1)
		default:
			v.nextBookmark(1)
		}
		return true
	}
	if v.groupRows.HandleKey(ev) {
		return true
	}
	return v.GridDetailView.HandleKey(ev)
}

func (v *XEventViewer) HandleMouse(ev *tcell.EventMouse) bool {
	if v.OverlayActive() {
		defer v.catchUpAfterOverlay()
	}
	handled := v.GridDetailView.HandleMouse(ev)
	_, y := ev.Position()
	r := v.frame.Bounds()
	return handled || (v.profiler && ev.Buttons() == tcell.Button1 && y == r.Y && r.Contains(ev.Position()))
}
