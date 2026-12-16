package planview

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

func (v *PlanView) HandleKey(ev *tcell.EventKey) bool {
	v.releaseHeldMouse()
	v.operators.details.DismissPreview()
	v.syncSummaryCopyHook()
	if v.menu.OverlayActive() {
		return v.menu.HandleKey(ev)
	}
	if v.tabs.OverlayActive() {
		return v.tabs.HandleKey(ev)
	}
	if ev.Key() == tcell.KeyEscape && v.findRect.H > 0 {
		v.closeFind()
		return true
	}
	if v.focus == focusFind && v.findRect.H > 0 {
		switch ev.Key() {
		case tcell.KeyTab, tcell.KeyBacktab:
			v.setFocus(focusSurface)
			return true
		case tcell.KeyEnter:
			if ev.Modifiers() == tcell.ModNone {
				v.jumpToMatch(1)
				v.setFocus(focusSurface)
				return true
			}
		}
		return v.find.HandleKey(ev)
	}
	// Showing an operator is a domain action, not DataGrid cell activation.
	if v.tabs.ContentFocused() && v.activeTab() == TabSummary &&
		ev.Key() == tcell.KeyEnter && ev.Modifiers() == tcell.ModNone {
		v.showSummaryNode(TabPlan)
		return true
	}
	return v.tabs.HandleKey(ev)
}

func (v *PlanView) setFocus(f planFocus) {
	v.focus = f
	if f == focusDetails {
		v.propertiesShown = true
	}
	v.tabs.FocusContent(true)
	v.operators.layout()
	v.syncFocus()
}

type chromeZone int

const (
	chromeAction chromeZone = iota
	chromeFind
	chromeMenu
)

func (v *PlanView) routeChrome(ev *tcell.EventMouse, z chromeZone) {
	switch z {
	case chromeFind:
		v.find.HandleMouse(ev)
	case chromeMenu:
		v.menu.HandleMouse(ev)
	}
}

func (v *PlanView) releaseHeldMouse() {
	if z, held := v.chromeDrag.Cancel(); held {
		v.routeChrome(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0), z)
	}
	v.tabs.CancelPageInput(v.tabs.ActiveIndex())
	v.operators.releaseHeldMouse()
}

func (v *PlanView) releaseSummaryMouse() {
	v.tabs.CancelPageInput(int(TabSummary))
	v.summarySt.grid.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
}

func (v *PlanView) retireInput() {
	v.releaseHeldMouse()
	v.find.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
	v.operators.details.CancelMouseDrag()
	v.summarySt.grid.DismissOverlay()
	v.menu.Hide()
	v.menu = controls.ContextMenu{}
}

func (v *PlanView) HandleMouse(ev *tcell.EventMouse) bool {
	v.commandTools()
	v.syncSummaryCopyHook()
	x, y := ev.Position()
	if ev.Buttons() == tcell.ButtonNone {
		_, held := v.chromeDrag.Owner()
		if held {
			v.routeChrome(ev, chromeFind)
		}
		v.chromeDrag.Release()
		groupEvent := ev
		if v.menu.OverlayActive() {
			groupEvent = core.ReleaseNowhere(ev)
		}
		handled := v.tabs.HandleMouse(groupEvent)
		return v.menu.HandleMouse(ev) || handled || held
	}
	if v.chromeDrag.Route(ev, v.routeChrome) {
		return true
	}
	if v.tabs.MouseCaptured() {
		return v.tabs.HandleMouse(ev)
	}
	if v.menu.OverlayActive() {
		v.chromeDrag.Arm(ev, chromeMenu)
		return v.menu.HandleMouse(ev)
	}
	if v.tabs.OverlayActive() {
		return v.tabs.HandleMouse(ev)
	}
	if ev.Buttons() == tcell.Button1 {
		switch {
		case v.findToolsRect.Contains(x, y):
			v.chromeDrag.Arm(ev, chromeAction)
			v.findTools().Press(v.findToolsRect, x, y, &v.menu, v.findToolsRect)
			return true
		case v.findRect.Contains(x, y) && v.findRect.W >= 10:
			v.chromeDrag.Arm(ev, chromeFind)
			v.setFocus(focusFind)
			v.find.HandleMouse(ev)
			return true
		case v.bannerRect.Contains(x, y):
			v.chromeDrag.Arm(ev, chromeAction)
			v.openMissingIndexDetails()
			return true
		case v.stmtRect.Contains(x, y):
			v.chromeDrag.Arm(ev, chromeAction)
			prev, next := v.arrowRects()
			if prev.Contains(x, y) {
				v.stepStatement(-1)
			} else if next.Contains(x, y) {
				v.stepStatement(1)
			}
			return true
		}
	}
	if (ev.Buttons() == tcell.Button1 || ev.Buttons() == tcell.Button2) && v.focus == focusFind {
		r := v.tabs.Rects()
		if r.Tabs.Contains(x, y) || r.Tools.Contains(x, y) || r.Content.Contains(x, y) {
			v.focus = focusSurface
			v.syncFocus()
		}
	}
	handled := v.tabs.HandleMouse(ev)
	return handled || v.plan == nil && v.tabs.Rects().Content.Contains(x, y)
}

func (v *PlanView) contextMenuAt(x, y int) bool {
	return v.plan != nil && v.searchEligibleTab() &&
		(v.operators.surfaceRect.Contains(x, y) || v.operators.details.Bounds().Contains(x, y))
}
