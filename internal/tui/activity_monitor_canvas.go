package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

// amCanvasPage is a dashboard leaf; TabGroup owns page selection and routing.
type amCanvasPage struct {
	am          *ActivityMonitor
	tab         amTab
	rect, extra core.Rect
	press       core.PressLatch
}

func (p *amCanvasPage) Bounds() core.Rect { return p.rect }

func (p *amCanvasPage) SetBounds(x, y, w, h int) {
	p.rect = core.Rect{X: x, Y: y, W: w, H: h}
	body := p.rect
	p.extra = core.Rect{}
	if p.tab.fabricTab() {
		p.extra = core.Rect{X: x, Y: y, W: w, H: min(h, 1)}
		body.Y += p.extra.H
		body.H -= p.extra.H
	}
	if p.tab == p.am.tab {
		p.am.contentRect = body
	}
	p.am.canvasFor(p.tab).SetBounds(body.X, body.Y, body.W, body.H)
}

func (p *amCanvasPage) Draw(s tcell.Screen) {
	am := p.am
	core.FillRect(s, p.rect, ' ', theme.StylePanel())
	if p.tab.fabricTab() {
		am.buildFabricControls(len(am.tools.Cells) - 1)
		am.fabric.DrawControls(s)
	}
	am.canvasFor(p.tab).Draw(s)
}

func (p *amCanvasPage) HandleKey(ev *tcell.EventKey) bool {
	return p.am.canvasFor(p.tab).HandleKey(ev)
}

func (p *amCanvasPage) HandleMouse(ev *tcell.EventMouse) bool {
	p.press.Release(ev)
	fresh := p.press.Fresh(ev)
	if p.am.canvasFor(p.tab).HandleMouseWithFresh(ev, fresh, p.press.Held()) {
		return true
	}
	mx, my := ev.Position()
	if fresh && p.tab.fabricTab() && p.extra.Contains(mx, my) {
		p.am.fabric.PoolPicker.Press(mx, my)
		return true
	}
	return false
}

func (am *ActivityMonitor) canvas() *charts.ChartCanvas[amCanvasKey] {
	return am.canvasFor(am.tab)
}

func (am *ActivityMonitor) canvasFor(tab amTab) *charts.ChartCanvas[amCanvasKey] {
	c := &am.canvases[tab]
	if c.Size == nil {
		c.Size = func(view core.Rect) (int, int) { return am.canvasSizeFor(tab, view) }
		c.RenderKey = func() amCanvasKey {
			return amCanvasKey{tab: tab, gen: am.viewGen, header: am.header(), interval: am.drawInterval()}
		}
		c.DrawChart = am.drawDashboard
		c.ScrollStep = hScrollStep
		c.Viewport().FrameRight, c.Viewport().FrameBottom = true, true
		c.OnPan = func() { am.panned(true) }
		c.OnClick = func(x, y int) {
			if am.tooltip != nil {
				am.tooltip = nil
			} else {
				am.tooltip = am.pinTooltip(x, y)
			}
		}
		c.Readout = func(s tcell.Screen, b *core.Buffer, rebuilt bool) {
			if !tab.fabricTab() || am.fabric.PinNeedsRefresh(rebuilt, *c.Viewport()) {
				am.refreshTooltip()
			}
			am.drawTooltip(s, b)
		}
	}
	return c
}
