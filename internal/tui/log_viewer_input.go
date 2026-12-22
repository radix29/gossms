package tui

import "github.com/gdamore/tcell/v3"

// HandleKey keeps log commands outside the composition's child navigation.
func (lv *LogViewer) HandleKey(ev *tcell.EventKey) bool {
	return viewerHandleKey(lv.GridDetailView, ev, logToolRefresh, lv.applyFilter)
}
