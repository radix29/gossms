package tui

import (
	"fmt"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

func (p *objectDetailPane) userTabBar() *controls.TabBar {
	bar := &controls.TabBar{
		Labels: p.config.tabs, Active: max(p.owner.grid.SelectedRow(), 0),
		OnSelect: p.selectUserTab,
	}
	body := p.owner.bodyRect()
	bar.SetBounds(body.X, body.Y, body.W)
	if len(bar.Segments()) < len(bar.Labels) {
		index := bar.Active
		label := fmt.Sprintf("%d/%d %s", index+1, len(p.config.tabs), p.config.tabs[index])
		bar.Labels = []string{core.Truncate(label, max(body.W-2, 0))}
		bar.Active = 0
		bar.OnSelect = nil
	}
	return bar
}

func (p *objectDetailPane) selectUserTab(index int) {
	if index < 0 || index >= len(p.owner.rowObjs) {
		return
	}
	p.owner.grid.SetSelectedRow(index)
	p.selectFolder()
	p.layout(p.owner.bodyRect())
}

func (p *objectDetailPane) userInfo() string {
	if len(p.properties) > 0 && len(p.properties[0]) > 1 && p.properties[0][0] == "Status" {
		return p.properties[0][1]
	}
	switch max(p.owner.grid.SelectedRow(), 0) {
	case 1:
		return "Direct SQL database role memberships. public is implicit; nested roles and group memberships are not expanded. Ctrl+PgUp/PgDn: tabs."
	case 2:
		return "Explicit SQL permissions assigned directly to this user: database, schema, supported objects, types, certificates and columns only. Other securable classes are omitted. No role expansion or effective-access calculation. Catalog visibility applies. Ctrl+PgUp/PgDn: tabs."
	case 3:
		return "Schemas and database roles owned by this user. Ownership is not membership; this is not an object ownership inventory. Catalog visibility applies. Ctrl+PgUp/PgDn: tabs."
	default:
		return "SQL database user identity. The default schema resolves unqualified names; it does not grant access. Ctrl+PgUp/PgDn switches tabs."
	}
}

func (p *objectDetailPane) userInfoLines() []string {
	body := p.owner.bodyRect()
	return core.WrapText(p.userInfo(), max(body.W, 1))
}

func (p *objectDetailPane) layoutUserDetails(body core.Rect) {
	p.owner.grid.SetBounds(body.X, body.Y, 0, 0)
	p.propsRect = core.Rect{}
	infoH := min(len(p.userInfoLines()), max(body.H-5, 0))
	top := min(1+infoH, body.H)
	p.child.SetBounds(body.X, body.Y+top, body.W, max(body.H-top, 0))
	p.focus()
}

func (p *objectDetailPane) drawUserDetails(s tcell.Screen) {
	body := p.owner.bodyRect()
	core.FillRect(s, body, ' ', theme.StyleGridRow())
	p.userTabBar().Draw(s)
	lines := p.userInfoLines()
	infoH := min(len(lines), max(body.H-5, 0))
	for i := 0; i < infoH; i++ {
		core.DrawTextClipped(s, body.X, body.Y+1+i, body.W, theme.StyleMenuDim(), lines[i])
	}
	p.child.DrawContent(s)
}

func (p *objectDetailPane) handleUserDetailsKey(ev *tcell.EventKey) bool {
	if ev.Modifiers()&tcell.ModCtrl != 0 && (ev.Key() == tcell.KeyPgUp || ev.Key() == tcell.KeyPgDn) {
		delta := 1
		if ev.Key() == tcell.KeyPgUp {
			delta = -1
		}
		index := (max(p.owner.grid.SelectedRow(), 0) + delta + len(p.config.tabs)) % len(p.config.tabs)
		p.selectUserTab(index)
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
		p.selectUserTab(index)
		return true
	case tcell.KeyEnter, tcell.KeyDown:
		p.childFocused = p.childVisible()
		p.focus()
		return true
	}
	return false
}

func (p *objectDetailPane) handleUserDetailsMouse(ev *tcell.EventMouse) bool {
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
	if ev.Buttons() == tcell.Button1 && p.userTabBar().Bounds().Contains(x, y) {
		p.gesture.Arm(ev, objectActed)
		p.childFocused = false
		p.focus()
		p.userTabBar().HandleMouse(ev)
		return true
	}
	if ev.Buttons() == tcell.Button1 && p.owner.rect.Contains(x, y) {
		p.gesture.Arm(ev, objectActed)
		return true
	}
	return p.owner.bodyRect().Contains(x, y)
}
