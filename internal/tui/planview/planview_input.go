package planview

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

func (v *PlanView) HandleKey(ev *tcell.EventKey) bool {
	v.releaseHeldMouse()
	if v.menu.OverlayActive() {
		return v.menu.HandleKey(ev)
	}
	if v.summaryOverlayActive() {
		return v.handleSummaryOverlayKey(ev)
	}
	if ev.Key() == tcell.KeyTab || ev.Key() == tcell.KeyBacktab {
		if v.focus == focusDetails && v.details.HandleKey(ev) {
			return true
		}
		return v.stepFocus(ev.Key() == tcell.KeyBacktab)
	}
	if ev.Key() == tcell.KeyEscape && v.findRect.H > 0 {
		v.closeFind()
		return true
	}
	switch v.focus {
	case focusCommands:
		return v.handleToolKey(v.commandTools(), v.commandRect, ev)
	case focusFindTools:
		return v.handleToolKey(v.findTools(), v.findToolsRect, ev)
	case focusTabs:
		if ev.Key() == tcell.KeyEnter && ev.Modifiers() == tcell.ModNone {
			v.setFocus(focusSurface)
			return true
		}
		navigation := controls.TabNavigation{Arrows: true, ConsumeBoundary: true}
		return navigation.HandleKey(ev, int(v.activeTab), len(tabLabels), true, func(i int) {
			v.setActiveTab(Tab(i))
			v.setFocus(focusTabs)
		})
	case focusStatement:
		if ev.Modifiers() == tcell.ModNone && (ev.Key() == tcell.KeyLeft || ev.Key() == tcell.KeyRight) {
			delta := 1
			if ev.Key() == tcell.KeyLeft {
				delta = -1
			}
			v.stepStatement(delta)
			v.setFocus(focusStatement)
			return true
		}
		return false
	case focusBanner:
		if ev.Modifiers() == tcell.ModNone && (ev.Key() == tcell.KeyEnter || core.EvRune(ev) == ' ') {
			return v.openMissingIndexDetails()
		}
		return false
	}
	if v.focus == focusFind && v.findRect.H > 0 {
		switch ev.Key() {
		case tcell.KeyEscape:
			v.closeFind()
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
	if v.plan == nil {
		return false
	}
	if ev.Key() == tcell.KeyF10 && ev.Modifiers() == tcell.ModShift {
		if (v.focus == focusSurface || v.focus == focusDetails) && v.searchEligibleTab() {
			v.openOperatorMenu(v.treePaneRect.X, v.treePaneRect.Y)
			return true
		}
	}
	if v.searchEligibleTab() && ev.Modifiers() == tcell.ModCtrl && v.treeSplit.HandleKey(ev) {
		v.layoutOperators()
		return true
	}
	if v.focus == focusDetails {
		return v.details.HandleKey(ev)
	}
	switch v.activeTab {
	case TabXML:
		return v.xml.HandleKey(ev)
	case TabSummary:
		return v.handleSummaryKey(ev)
	}
	if ev.Modifiers() == tcell.ModShift && (ev.Key() == tcell.KeyLeft || ev.Key() == tcell.KeyRight) {
		vp := v.graphView()
		if v.activeTab == TabTree {
			vp = v.treeView()
		}
		vp.ScrollKey(ev, core.WheelCells)
		return true
	}
	if ev.Modifiers() != tcell.ModNone {
		return false
	}
	if ev.Key() == tcell.KeyEnter {
		v.propertiesShown = true
		v.setFocus(focusDetails)
		return true
	}
	if v.activeTab == TabTree {
		return v.handleTreeTabKey(ev)
	}
	return v.handleGraphTabKey(ev)
}

func (v *PlanView) setFocus(f planFocus) {
	if v.focus != f && (f == focusCommands || f == focusFindTools) {
		v.toolIndex = 0
	}
	v.focus = f
	if f == focusDetails {
		v.propertiesShown = true
	}
	v.layoutOperators()
}

func (v *PlanView) stepFocus(back bool) bool {
	stops := []planFocus{}
	if v.tabRect.H > 0 {
		stops = append(stops, focusTabs)
	}
	tools := v.commandTools()
	if len(toolPositions(tools)) > 0 {
		stops = append(stops, focusCommands)
	}
	if v.stmtRect.H > 0 {
		stops = append(stops, focusStatement)
	}
	if v.bannerRect.H > 0 && v.OnMissingIndex != nil {
		stops = append(stops, focusBanner)
	}
	if v.findRect.H > 0 && v.findRect.W >= 10 {
		stops = append(stops, focusFind)
	}
	if len(toolPositions(v.findTools())) > 0 {
		stops = append(stops, focusFindTools)
	}
	if v.contentRect.W > 0 && v.contentRect.H > 0 {
		stops = append(stops, focusSurface)
		if v.searchEligibleTab() && v.propertiesShown && v.contentRect.H > 1 && len(v.details.Rows()) > 0 {
			stops = append(stops, focusDetails)
		}
	}
	for i, f := range stops {
		if f != v.focus {
			continue
		}
		next := i + 1
		if back {
			next = i - 1
		}
		if next < 0 || next >= len(stops) {
			return false
		}
		v.setFocus(stops[next])
		if back && (v.focus == focusCommands || v.focus == focusFindTools) {
			row := v.commandTools()
			if v.focus == focusFindTools {
				row = v.findTools()
			}
			positions := toolPositions(row)
			v.toolIndex = positions[len(positions)-1]
		}
		if v.focus == focusDetails {
			if back {
				v.details.FocusLast()
			} else {
				v.details.FocusFirst()
			}
		}
		return true
	}
	return false
}

type planZone int

const (
	pzNone planZone = iota
	pzChrome
	pzXML
	pzSplit
	pzGraphBar
	pzGraphTile
	pzTreeBar
	pzTreeRow
	pzSummary
	pzDetails
	pzFind
	pzCommands
)

func (v *PlanView) routeDrag(ev *tcell.EventMouse, z planZone) {
	switch z {
	case pzXML:
		v.xml.HandleMouse(ev)
	case pzSplit:
		if v.treeSplit.HandleMouse(ev) {
			v.layoutOperators()
		}
	case pzGraphBar:
		v.graphView().HandleScrollbars(ev, false)
	case pzTreeBar:
		v.treeView().HandleScrollbars(ev, false)
	case pzSummary:
		v.handleSummaryMouse(ev)
	case pzDetails:
		v.details.HandleMouse(ev)
	case pzFind:
		v.find.HandleMouse(ev)
	case pzCommands:
		v.menu.HandleMouse(ev)
	}
}

func (v *PlanView) releaseHeldMouse() {
	if z, held := v.drag.Cancel(); held {
		if z == pzDetails {
			v.details.CancelMouseDrag()
		} else {
			v.routeDrag(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0), z)
		}
	}
}

func (v *PlanView) releaseSummaryMouse() {
	v.summarySt.grid.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
	if z, held := v.drag.Owner(); held && z == pzSummary {
		v.drag.Cancel()
	}
}

func (v *PlanView) retireInput() {
	v.mouseDragging = false
	v.releaseHeldMouse()
	release := tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0)
	v.xml.HandleMouse(release)
	v.find.HandleMouse(release)
	v.details.CancelMouseDrag()
	v.treeSplit.HandleMouse(release)
	v.treeSt.vp.Release()
	v.graphSt.vp.Release()
	v.releaseSummaryMouse()
	v.summarySt.grid.DismissOverlay()
	v.menu.Hide()
	v.menu = controls.ContextMenu{}
}

func (v *PlanView) HandleMouse(ev *tcell.EventMouse) bool {
	mx, my := ev.Position()
	if ev.Buttons() == tcell.ButtonNone {
		_, held := v.drag.Owner()
		if held {
			v.releaseHeldMouse()
		}
		v.drag.Release()
		v.mouseDragging = false
		v.treeSplit.HandleMouse(ev)
		v.treeSt.vp.Release()
		v.graphSt.vp.Release()
		v.find.HandleMouse(ev)
		if v.menu.OverlayActive() {
			v.details.HandleMouse(core.ReleaseNowhere(ev))
			v.menu.HandleMouse(ev)
			return true
		}
		if v.summaryOverlayActive() {
			v.details.HandleMouse(core.ReleaseNowhere(ev))
			v.handleSummaryMouse(ev)
			return true
		}
		if !held {
			v.details.HandleMouse(ev)
		}
		switch v.activeTab {
		case TabXML:
			v.xml.HandleMouse(ev)
		case TabSummary:
			v.handleSummaryMouse(ev)
		}
		return held
	}
	if v.drag.Route(ev, v.routeDrag) {
		return true
	}
	if v.menu.OverlayActive() {
		v.drag.Arm(ev, pzCommands)
		v.menu.HandleMouse(ev)
		return true
	}
	if v.summaryOverlayActive() {
		v.drag.Arm(ev, pzSummary)
		v.handleSummaryMouse(ev)
		return true
	}
	if !v.rect.Contains(mx, my) {
		v.details.HandleMouse(core.ReleaseNowhere(ev))
		return false
	}
	if ev.Buttons() == tcell.Button1 {
		switch {
		case v.tabRect.Contains(mx, my):
			v.drag.Arm(ev, pzChrome)
			v.setFocus(focusSurface)
			v.tabBar().HandleMouse(ev)
			return true
		case v.commandRect.Contains(mx, my):
			v.drag.Arm(ev, pzChrome)
			v.setFocus(focusCommands)
			tools := v.commandTools()
			v.toolIndex = tools.CellAt(mx, my)
			tools.Press(v.commandRect, mx, my, &v.menu, v.commandRect)
			return true
		case v.findToolsRect.Contains(mx, my):
			v.drag.Arm(ev, pzChrome)
			v.setFocus(focusFindTools)
			tools := v.findTools()
			v.toolIndex = tools.CellAt(mx, my)
			tools.Press(v.findToolsRect, mx, my, &v.menu, v.findToolsRect)
			return true
		case v.findRect.Contains(mx, my) && v.findRect.W >= 10:
			v.drag.Arm(ev, pzFind)
			v.setFocus(focusFind)
			v.find.HandleMouse(ev)
			return true
		case v.bannerRect.Contains(mx, my):
			v.drag.Arm(ev, pzChrome)
			v.openMissingIndexDetails()
			return true
		case v.stmtRect.Contains(mx, my):
			v.drag.Arm(ev, pzChrome)
			prev, next := v.arrowRects()
			if prev.Contains(mx, my) {
				v.stepStatement(-1)
			} else if next.Contains(mx, my) {
				v.stepStatement(1)
			}
			return true
		}
	}
	if ev.Buttons() == tcell.Button2 && v.contextMenuAt(mx, my) {
		if !v.mouseDragging {
			v.mouseDragging = true
			if v.details.Bounds().Contains(mx, my) {
				v.setFocus(focusDetails)
				v.details.FocusCopyableAt(mx, my)
			}
			v.openOperatorMenu(mx, my)
		}
		return true
	}
	if v.searchEligibleTab() && ev.Buttons() == tcell.Button1 {
		v.drag.Arm(ev, pzSplit)
		if v.treeSplit.HandleMouse(ev) {
			return true
		}
		// The splitter saw this fresh press too; it cannot claim a later drag.
	}
	if v.details.Bounds().Contains(mx, my) {
		v.drag.Arm(ev, pzDetails)
		if ev.Buttons() == tcell.Button1 || ev.Buttons() == tcell.Button2 {
			v.setFocus(focusDetails)
		}
		v.details.HandleMouse(ev)
		return true
	}
	v.details.HandleMouse(core.ReleaseNowhere(ev))
	if !v.contentRect.Contains(mx, my) {
		v.drag.Arm(ev, pzNone)
		return true
	}
	if ev.Buttons() == tcell.Button1 || ev.Buttons() == tcell.Button2 {
		v.setFocus(focusSurface)
	}
	if v.plan == nil {
		v.drag.Arm(ev, pzNone)
		return true
	}
	switch v.activeTab {
	case TabXML:
		v.drag.Arm(ev, pzXML)
		return v.xml.HandleMouse(ev)
	case TabSummary:
		v.drag.Arm(ev, pzSummary)
		return v.handleSummaryMouse(ev)
	case TabTree:
		return v.handleTreeTabMouse(ev)
	default:
		return v.handleGraphTabMouse(ev)
	}
}

func (v *PlanView) contextMenuAt(x, y int) bool {
	return v.plan != nil && v.searchEligibleTab() &&
		(v.treePaneRect.Contains(x, y) || v.details.Bounds().Contains(x, y))
}
