package tui

import "github.com/gdamore/tcell/v3"

func (p *QueryStorePanel) HandleKey(ev *tcell.EventKey) bool {
	return p.regions.HandleKey(ev)
}

func (p *QueryStorePanel) handleReportKey(ev *tcell.EventKey) bool {
	if ev.Key() == tcell.KeyF5 {
		p.sel.RunCell(qsToolRefresh)
		return true
	}
	if p.regions.Selected() == qsFocusReport {
		switch ev.Key() {
		case tcell.KeyEnter:
			return p.drillIn()
		case tcell.KeyEscape, tcell.KeyBackspace, tcell.KeyBackspace2:
			return p.drillOut()
		}
	}
	return false
}

func (p *QueryStorePanel) OverlayActive() bool { return p.regions.OverlayActive() }
func (p *QueryStorePanel) HandleMouse(ev *tcell.EventMouse) bool {
	return p.regions.HandleMouse(ev)
}

func (p *QueryStorePanel) FocusedClipboardTarget() clipboardTarget {
	return p.regions.FocusedClipboardTarget()
}
