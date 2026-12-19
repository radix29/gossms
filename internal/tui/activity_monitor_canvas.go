package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/theme"
)

// amCanvasPage is a dashboard leaf; TabGroup owns page selection and routing.
// A Fabric page's frame shows its controls row (pool picker, history note)
// above the canvas; the frame owns that split and the row's presses.
type amCanvasPage struct {
	am    *ActivityMonitor
	tab   amTab
	rect  core.Rect
	extra core.Rect // the controls row as last placed; zero off Fabric
	frame *layout.TitleFrame
	press core.PressLatch
}

func newAMCanvasPage(am *ActivityMonitor, tab amTab) *amCanvasPage {
	p := &amCanvasPage{am: am, tab: tab}
	p.frame = layout.NewTitleFrame(amCanvasBody{p})
	p.frame.SetHeader(amFabricControls{p})
	return p
}

func (p *amCanvasPage) Bounds() core.Rect { return p.rect }

func (p *amCanvasPage) SetBounds(x, y, w, h int) {
	p.rect = core.Rect{X: x, Y: y, W: w, H: h}
	p.frame.SetTitleRow(p.tab.fabricTab())
	p.frame.SetBounds(x, y, w, h)
	if p.tab == p.am.tab {
		p.am.contentRect = p.frame.Body()
	}
}

func (p *amCanvasPage) Draw(s tcell.Screen) {
	core.FillRect(s, p.rect, ' ', theme.StylePanel())
	p.frame.DrawContent(s, "")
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
	return p.frame.HandleHeaderMouse(ev, fresh)
}

// amCanvasBody is the frame's body: the page's chart canvas.
type amCanvasBody struct{ p *amCanvasPage }

func (b amCanvasBody) SetBounds(x, y, w, h int) { b.p.am.canvasFor(b.p.tab).SetBounds(x, y, w, h) }
func (b amCanvasBody) Draw(s tcell.Screen)      { b.p.am.canvasFor(b.p.tab).Draw(s) }
func (b amCanvasBody) DrawOverlay(tcell.Screen) {}

// amFabricControls is a Fabric page's controls row: the pool picker beside
// the history note, laid out under the toolbar's History cell.
type amFabricControls struct{ p *amCanvasPage }

func (c amFabricControls) SetBounds(x, y, w, h int) {
	c.p.extra = core.Rect{}
	if h > 0 {
		c.p.extra = core.Rect{X: x, Y: y, W: w, H: h}
	}
}

func (c amFabricControls) Draw(s tcell.Screen) {
	am := c.p.am
	am.buildFabricControls(len(am.tools.Cells) - 1)
	am.fabric.DrawControls(s)
}

// HandleMouseWithFresh gives a fresh press on the row to the pool picker.
func (c amFabricControls) HandleMouseWithFresh(ev *tcell.EventMouse, fresh bool) bool {
	mx, my := ev.Position()
	if !fresh || !c.p.extra.Contains(mx, my) {
		return false
	}
	c.p.am.fabric.PoolPicker.Press(mx, my)
	return true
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
