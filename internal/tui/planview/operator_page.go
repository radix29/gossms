package planview

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/propsheet"
)

// operatorSide is the operator page's keyboard side: the domain canvas or its
// Properties form.
type operatorSide int

const (
	sideSurface operatorSide = iota
	sideDetails
)

// operatorPage is the shared Plan/Tree child: a domain canvas and its Properties.
type operatorPage struct {
	view                                               *PlanView
	rect                                               core.Rect
	active                                             bool
	side                                               operatorSide
	split                                              *layout.Splitter
	details                                            *propsheet.Form
	surfaceRect, graphRect                             core.Rect
	detailsRect, detailsHeaderRect, detailsContentRect core.Rect
	drag                                               core.Gesture[planZone]
}

func (p *operatorPage) Bounds() core.Rect { return p.rect }
func (p *operatorPage) Focused() bool     { return p.active }

func (p *operatorPage) SetBounds(x, y, w, h int) {
	r := core.Rect{X: x, Y: y, W: w, H: h}
	if p.rect == r {
		return
	}
	p.releaseHeldMouse()
	p.rect = r
	p.layout()
}

func (p *operatorPage) layout() {
	v, r := p.view, p.rect
	p.surfaceRect, p.graphRect = core.Rect{}, core.Rect{}
	p.detailsRect, p.detailsHeaderRect, p.detailsContentRect = core.Rect{}, core.Rect{}, core.Rect{}
	p.split.SetBounds(r.X, r.Y, r.W, r.H)
	// A one-row slot cannot fit the Properties header and a form row: settle
	// the side first so the split is chosen once, for the side that paints.
	if r.W > 0 && r.H == 1 {
		p.side = sideSurface
	}
	collapse := layout.CollapseNone
	switch {
	case !v.propertiesShown:
		collapse = layout.CollapseSecond
	case r.W < 51 && p.side == sideDetails:
		collapse = layout.CollapseFirst
	case r.W < 51:
		collapse = layout.CollapseSecond
	}
	p.split.SetCollapsed(collapse)
	p.surfaceRect, p.graphRect = p.split.FirstRect(), p.split.FirstRect()
	p.detailsRect = p.split.SecondRect()
	if dr := p.detailsRect; dr.W > 0 && dr.H > 1 {
		p.detailsHeaderRect = core.Rect{X: dr.X, Y: dr.Y, W: dr.W, H: 1}
		p.detailsContentRect = core.Rect{X: dr.X, Y: dr.Y + 1, W: dr.W, H: dr.H - 1}
	}
	v.treeView()
	v.graphView()
	if r.W > 0 && r.H > 0 && p.side == sideDetails && p.detailsContentRect.H <= 0 {
		p.side = sideSurface
	}
	p.layoutDetails()
}

// setSide is the page-local Surface/Details transition; Details also shows
// Properties.
func (p *operatorPage) setSide(side operatorSide) {
	p.side = side
	if side == sideDetails {
		p.view.propertiesShown = true
	}
	p.layout()
}

func (p *operatorPage) layoutDetails() {
	r := p.detailsContentRect
	p.details.SetBounds(r.X, r.Y, r.W, r.H)
	p.syncFocus()
}

func (p *operatorPage) Focus(active bool) {
	if p.active && !active {
		p.releaseHeldMouse()
		p.details.DismissPreview()
	}
	p.active = active
	p.syncFocus()
}

func (p *operatorPage) syncFocus() {
	r := p.details.Bounds()
	p.details.Focus(p.active && p.side == sideDetails && r.W > 0 && r.H > 0)
	p.split.Focus(p.active)
}

func (p *operatorPage) Draw(s tcell.Screen) {
	v := p.view
	if v.plan == nil {
		return
	}
	if v.activeTab() == TabTree {
		v.drawTreeTab(s)
	} else {
		v.drawGraphTab(s)
	}
}

func (p *operatorPage) DrawOverlay(s tcell.Screen) { p.details.DrawOverlay(s) }
func (p *operatorPage) OverlayActive() bool        { return false }

func (p *operatorPage) HandleKey(ev *tcell.EventKey) bool {
	v := p.view
	if v.plan == nil {
		return false
	}
	if core.IsContextMenuKey(ev) {
		v.openOperatorMenu(p.surfaceRect.X, p.surfaceRect.Y)
		return true
	}
	if ev.Modifiers() == tcell.ModCtrl && p.split.HandleKey(ev) {
		p.layout()
		return true
	}
	if p.side == sideDetails {
		if ev.Key() == tcell.KeyEscape {
			p.setSide(sideSurface)
			return true
		}
		return p.details.HandleKey(ev)
	}
	if ev.Modifiers() == tcell.ModShift && (ev.Key() == tcell.KeyLeft || ev.Key() == tcell.KeyRight) {
		vp := v.graphView()
		if v.activeTab() == TabTree {
			vp = v.treeView()
		}
		vp.ScrollKey(ev, core.WheelCells)
		return true
	}
	if ev.Modifiers() != tcell.ModNone {
		return false
	}
	if ev.Key() == tcell.KeyEnter {
		p.setSide(sideDetails)
		return true
	}
	if v.activeTab() == TabTree {
		return v.handleTreeTabKey(ev)
	}
	return v.handleGraphTabKey(ev)
}

type planZone int

const (
	pzNone planZone = iota
	pzChrome
	pzSplit
	pzGraphBar
	pzGraphTile
	pzTreeBar
	pzTreeRow
	pzDetails
)

func (p *operatorPage) routeDrag(ev *tcell.EventMouse, z planZone) {
	switch z {
	case pzSplit:
		if p.split.HandleMouse(ev) {
			p.layout()
		}
	case pzGraphBar:
		p.view.graphView().HandleScrollbars(ev, false)
	case pzTreeBar:
		p.view.treeView().HandleScrollbars(ev, false)
	case pzDetails:
		p.details.HandleMouse(ev)
	}
}

func (p *operatorPage) releaseHeldMouse() {
	if z, held := p.drag.Cancel(); held {
		if z == pzDetails {
			p.details.CancelMouseDrag()
		} else {
			p.routeDrag(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0), z)
		}
	}
}

func (p *operatorPage) HandleMouse(ev *tcell.EventMouse) bool {
	v := p.view
	x, y := ev.Position()
	if ev.Buttons() == tcell.ButtonNone {
		_, held := p.drag.Owner()
		p.releaseHeldMouse()
		p.drag.Release()
		p.split.HandleMouse(ev)
		v.treeSt.vp.Release()
		v.graphSt.vp.Release()
		if !held {
			p.details.HandleMouse(ev)
		}
		return held
	}
	if p.drag.Route(ev, p.routeDrag) {
		return true
	}
	if !p.rect.Contains(x, y) {
		p.details.HandleMouse(core.ReleaseNowhere(ev))
		return false
	}
	if v.plan == nil {
		p.drag.Arm(ev, pzNone)
		return true
	}
	if ev.Buttons() == tcell.Button2 && v.contextMenuAt(x, y) {
		p.drag.ArmButton(ev, pzChrome, tcell.Button2)
		if p.details.Bounds().Contains(x, y) {
			p.setSide(sideDetails)
			p.details.FocusCopyableAt(x, y)
		}
		v.openOperatorMenu(x, y)
		return true
	}
	if ev.Buttons() == tcell.Button1 && p.detailsCloseRect().Contains(x, y) {
		v.setPropertiesShown(false) // releases held mouse: arm after it
		p.drag.Arm(ev, pzChrome)
		return true
	}
	if ev.Buttons() == tcell.Button1 {
		p.drag.Arm(ev, pzSplit)
		if p.split.HandleMouse(ev) {
			return true
		}
	}
	if p.details.Bounds().Contains(x, y) {
		p.drag.Arm(ev, pzDetails)
		if ev.Buttons() == tcell.Button1 || ev.Buttons() == tcell.Button2 {
			p.setSide(sideDetails)
		}
		p.details.HandleMouse(ev)
		return true
	}
	p.details.HandleMouse(core.ReleaseNowhere(ev))
	if ev.Buttons() == tcell.Button1 || ev.Buttons() == tcell.Button2 {
		p.setSide(sideSurface)
	}
	if v.activeTab() == TabTree {
		return v.handleTreeTabMouse(ev)
	}
	return v.handleGraphTabMouse(ev)
}

func (p *operatorPage) SelectedText() string {
	if !p.active || p.rect.W <= 0 || p.rect.H <= 0 {
		return ""
	}
	if p.side == sideDetails {
		text, _ := p.details.CopyText()
		return text
	}
	return p.view.operatorText()
}

func (p *operatorPage) HasSelection() bool { return p.SelectedText() != "" }
func (p *operatorPage) CanCopy() bool      { return p.HasSelection() }
func (p *operatorPage) CanCut() bool       { return false }
func (p *operatorPage) CanPaste() bool     { return false }
func (p *operatorPage) CanSelectAll() bool { return false }
func (p *operatorPage) Cut() string        { return "" }
func (p *operatorPage) Paste(string)       {}
func (p *operatorPage) SelectAll()         {}
