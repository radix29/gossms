package tui

import (
	"github.com/gdamore/tcell/v3"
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
		// Always reserve both bars; overflow must not change the viewport size.
		p.am.viewRect = core.Rect{X: body.X, Y: body.Y, W: max(body.W-1, 0), H: max(body.H-1, 0)}
	}
}

func (p *amCanvasPage) Draw(s tcell.Screen) {
	am := p.am
	core.FillRect(s, p.rect, ' ', theme.StylePanel())
	if p.tab.fabricTab() {
		am.buildFabricControls(len(am.tools.Cells) - 1)
		am.fabric.DrawControls(s)
	}
	if am.viewRect.W <= 0 || am.viewRect.H <= 0 {
		return
	}
	cw, ch := am.canvasSize()
	previous := am.canvas
	c := am.dashboardCanvas(cw, ch)
	vp := am.viewport()
	am.panned(vp.Clamp())
	c.Blit(s, core.Rect{X: vp.X, Y: vp.Y, W: am.viewRect.W, H: am.viewRect.H}, am.viewRect)
	pal := theme.Active()
	track := tcell.StyleDefault.Background(pal.GridHeader).Foreground(pal.Border)
	vp.DrawScrollbars(s, track, theme.StyleScrollThumb())
	if !p.tab.fabricTab() || am.fabric.PinNeedsRefresh(c != previous, *vp) {
		am.refreshTooltip()
	}
	am.drawTooltip(s, c)
}

func (p *amCanvasPage) HandleKey(ev *tcell.EventKey) bool {
	_, moved := p.am.viewport().ScrollKey(ev, hScrollStep)
	return p.am.panned(moved)
}

func (p *amCanvasPage) HandleMouse(ev *tcell.EventMouse) bool {
	am := p.am
	if p.press.Release(ev) {
		am.vp[p.tab].Release()
		return false
	}
	vp := am.viewport()
	mx, my := ev.Position()
	if _, _, wheel := core.WheelDelta(ev, hScrollStep, 1); wheel {
		if p.press.Held() || !am.viewRect.Contains(mx, my) {
			return false
		}
		_, moved := vp.Wheel(ev, hScrollStep, 1)
		return am.panned(moved)
	}
	fresh := p.press.Fresh(ev)
	x, y := vp.X, vp.Y
	if vp.HandleScrollbars(ev, fresh) {
		am.panned(vp.X != x || vp.Y != y)
		return true
	}
	if !fresh {
		return false
	}
	if p.tab.fabricTab() && p.extra.Contains(mx, my) {
		am.fabric.PoolTools.Press(am.fabric.PoolRect, mx, my, am.app.contextMenu, am.rect)
		return true
	}
	if am.viewRect.Contains(mx, my) {
		// Dismiss a pin without repinning another sample in the same click.
		if am.tooltip != nil {
			am.tooltip = nil
		} else {
			am.tooltip = am.pinTooltip(mx, my)
		}
		return true
	}
	return false
}
