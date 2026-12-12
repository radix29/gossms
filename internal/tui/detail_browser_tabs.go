package tui

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

func (p *objectDetailPane) detailTabBar() *controls.TabBar {
	bar := panelTabBar(p.config.tabs, max(p.owner.grid.SelectedRow(), 0), p.selectDetailTab)
	body := p.owner.bodyRect()
	y := body.Y
	if body.H > 1 {
		y++
	}
	bar.SetBounds(body.X, y, body.W)
	if len(bar.Segments()) < len(bar.Labels) {
		index := bar.Active
		label := fmt.Sprintf("%d/%d %s", index+1, len(p.config.tabs), p.config.tabs[index])
		bar.Labels = []string{core.Truncate(label, max(body.W-bar.Inset-2, 0))}
		bar.Active = 0
		bar.OnSelect = nil
	}
	return bar
}

func (p *objectDetailPane) selectDetailTab(index int) {
	if index < 0 || index >= len(p.owner.rowObjs) {
		return
	}
	p.owner.grid.SetSelectedRow(index)
	p.selectFolder()
	p.layout(p.owner.bodyRect())
}

func (p *objectDetailPane) detailTabInfo() string {
	if len(p.properties) > 0 && len(p.properties[0]) > 1 && p.properties[0][0] == "Status" {
		return p.properties[0][1]
	}
	return p.config.tabInfo(p.node, max(p.owner.grid.SelectedRow(), 0))
}

func (p *objectDetailPane) layoutDetailTabs(body core.Rect) {
	p.owner.grid.SetBounds(body.X, body.Y, 0, 0)
	p.propsRect = core.Rect{}
	infoH := min(2, max(body.H-6, 0))
	top := min(2+infoH, body.H)
	p.child.SetBounds(body.X, body.Y+top, body.W, max(body.H-top, 0))
	p.focus()
}

func (p *objectDetailPane) detailTabInfoLines(width int) []string {
	lines := strings.Split(p.detailTabInfo(), "\n")
	if len(lines) == 1 {
		lines = core.WrapText(lines[0], max(width, 1))
	}
	if len(lines) > 2 {
		lines[1] = strings.Join(lines[1:], " ")
		lines = lines[:2]
	}
	for i := range lines {
		lines[i] = core.Truncate(lines[i], width)
	}
	return lines
}

func (p *objectDetailPane) drawDetailTabs(s tcell.Screen) {
	body := p.owner.bodyRect()
	core.FillRect(s, body, ' ', theme.StyleGridRow())
	bar := p.detailTabBar()
	if body.H > 1 {
		core.FillRect(s, core.Rect{X: body.X, Y: body.Y, W: body.W, H: 1}, ' ', bar.BarStyle)
	}
	bar.Draw(s)
	lines := p.detailTabInfoLines(body.W)
	for i := 0; i < min(len(lines), max(body.H-6, 0)); i++ {
		core.DrawTextClipped(s, body.X, body.Y+2+i, body.W, theme.StyleMenuDim(), lines[i])
	}
	p.child.DrawContent(s)
}

func (p *objectDetailPane) handleDetailTabKey(ev *tcell.EventKey) bool {
	if ev.Modifiers()&tcell.ModCtrl != 0 && (ev.Key() == tcell.KeyPgUp || ev.Key() == tcell.KeyPgDn) {
		delta := 1
		if ev.Key() == tcell.KeyPgUp {
			delta = -1
		}
		index := (max(p.owner.grid.SelectedRow(), 0) + delta + len(p.config.tabs)) % len(p.config.tabs)
		p.selectDetailTab(index)
		return true
	}
	if p.childFocused {
		return false
	}
	switch ev.Key() {
	case tcell.KeyLeft, tcell.KeyRight, tcell.KeyHome, tcell.KeyEnd:
		index := max(p.owner.grid.SelectedRow(), 0)
		switch ev.Key() {
		case tcell.KeyLeft:
			index = max(index-1, 0)
		case tcell.KeyRight:
			index = min(index+1, len(p.config.tabs)-1)
		case tcell.KeyHome:
			index = 0
		case tcell.KeyEnd:
			index = len(p.config.tabs) - 1
		}
		p.selectDetailTab(index)
		return true
	case tcell.KeyEnter, tcell.KeyDown:
		p.childFocused = p.childVisible()
		p.focus()
		return true
	}
	return false
}

func (p *objectDetailPane) handleDetailTabMouse(ev *tcell.EventMouse) bool {
	x, y := ev.Position()
	if p.child.rect.Contains(x, y) {
		if ev.Buttons() == tcell.Button1 || ev.Buttons() == tcell.Button2 {
			p.childFocused = true
			p.focus()
		}
		if ev.Buttons() == tcell.Button1 {
			p.gesture.Arm(ev, objectChild)
		}
		return p.child.HandleMouse(ev)
	}
	if ev.Buttons() == tcell.Button1 && p.detailTabBar().Bounds().Contains(x, y) {
		p.gesture.Arm(ev, objectActed)
		p.childFocused = false
		p.focus()
		p.detailTabBar().HandleMouse(ev)
		return true
	}
	if ev.Buttons() == tcell.Button1 && p.owner.rect.Contains(x, y) {
		p.gesture.Arm(ev, objectActed)
		return true
	}
	return p.owner.bodyRect().Contains(x, y)
}
