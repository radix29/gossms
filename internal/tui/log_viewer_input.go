package tui

import "github.com/gdamore/tcell/v3"

// HandleKey keeps log commands outside the composition's child navigation.
func (lv *LogViewer) HandleKey(ev *tcell.EventKey) bool {
	if lv.OverlayActive() {
		return lv.GridDetailView.HandleKey(ev)
	}
	if ev.Key() == tcell.KeyF5 {
		lv.Tools.RunCell(logToolRefresh)
		return true
	}
	if lv.FieldFocused() && ev.Key() == tcell.KeyEscape {
		if lv.filter.Value() == "" {
			return false
		}
		lv.filter.SetValue("")
		lv.applyFilter()
		return true
	}
	return lv.GridDetailView.HandleKey(ev)
}
