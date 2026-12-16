package planview

import (
	"fmt"
	"slices"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

const (
	propertiesCommand = "Properties"
	findCommand       = "Find Operators [+]"
	findOpenCommand   = "Find Operators [-]"
	refreshCommand    = "Refresh Snapshot"
	openSourceCommand = "Open Source Plan in New Panel"
)

func (v *PlanView) notify(text string) {
	v.notice = text
	if v.OnStatus != nil {
		v.OnStatus(text)
	}
}

func (v *PlanView) commandTools() controls.ToolRow {
	row := controls.ToolRow{KeepFirst: true, Status: v.notify}
	if v.searchEligibleTab() {
		findLabel, findShort := findCommand, "Find [+]"
		if v.searchSt.active {
			findLabel, findShort = findOpenCommand, "Find [-]"
		}
		row.Cells = append(row.Cells,
			controls.ToolCell{Label: propertiesCommand, Shorts: []string{"Props"}, Selected: v.propertiesShown, Action: func() {
				v.releaseHeldMouse()
				v.propertiesShown = !v.propertiesShown
				if !v.propertiesShown && v.focus == focusDetails {
					v.focus = focusSurface
				}
				v.layoutOperators()
			}},
			controls.ToolCell{Label: findLabel, Shorts: []string{findShort},
				Disabled: v.plan == nil, Action: func() {
					if v.searchSt.active {
						v.closeFind()
					} else {
						v.openFind()
					}
				}},
		)
		warnings := 0
		if statement := v.currentStatement(); statement != nil {
			for _, node := range statement.Nodes() {
				if len(node.Warnings) > 0 {
					warnings++
				}
			}
		}
		if warnings > 0 {
			row.Cells = append(row.Cells, controls.ToolCell{
				Label: fmt.Sprintf("Next Warning (%d)", warnings), Shorts: []string{fmt.Sprintf("Warning (%d)", warnings)},
				Action: func() { v.jumpToWarning(1) },
			})
		}
	}
	if v.activeTab == TabSummary && v.liveOn {
		row.Cells = append(row.Cells, controls.ToolCell{Label: refreshCommand, Shorts: []string{"Refresh"},
			Action: func() { v.refreshSummary(true) }})
	}
	if v.OnExpand != nil {
		row.Cells = append(row.Cells, controls.ToolCell{Label: openSourceCommand, Shorts: []string{"Open Source"},
			Disabled: v.plan == nil, Action: v.OnExpand})
	}
	v.layoutTools(&row, v.commandRect, focusCommands)
	return row
}

func (v *PlanView) findTools() controls.ToolRow {
	row := controls.ToolRow{Status: v.notify, Cells: []controls.ToolCell{
		{Label: "[<]", Disabled: len(v.searchSt.matches) == 0, Action: func() { v.jumpToMatch(-1) }},
		{Label: "[>]", Disabled: len(v.searchSt.matches) == 0, Action: func() { v.jumpToMatch(1) }},
	}}
	v.layoutTools(&row, v.findToolsRect, focusFindTools)
	return row
}

func (v *PlanView) guardAction(action func()) func() {
	generation, statement, tab := v.generation, v.stmtIdx, v.activeTab
	return func() {
		if v.generation == generation && v.stmtIdx == statement && v.activeTab == tab {
			action()
		}
	}
}

func (v *PlanView) layoutTools(row *controls.ToolRow, r core.Rect, focus planFocus) {
	for i := range row.Cells {
		row.Cells[i].Action = v.guardAction(row.Cells[i].Action)
	}
	row.Layout(r, "")
	positions := toolPositions(*row)
	if !v.active || v.focus != focus || len(positions) == 0 {
		return
	}
	index := v.toolIndex
	if !slices.Contains(positions, index) {
		index = positions[0]
	}
	if index != -1 {
		row.Cells[index].Selected = true
	}
}

// Focus follows the cells the native row actually placed, including overflow.
func toolPositions(row controls.ToolRow) []int {
	var positions []int
	for i, cell := range row.Cells {
		if cell.Rect.W > 0 {
			positions = append(positions, i)
		}
	}
	if row.More.Rect.W > 0 {
		positions = append(positions, -1)
	}
	x := func(i int) int {
		if i == -1 {
			return row.More.Rect.X
		}
		return row.Cells[i].Rect.X
	}
	slices.SortFunc(positions, func(a, b int) int { return x(a) - x(b) })
	return positions
}

func (v *PlanView) handleToolKey(row controls.ToolRow, r core.Rect, ev *tcell.EventKey) bool {
	if ev.Modifiers() != tcell.ModNone {
		return false
	}
	positions := toolPositions(row)
	if len(positions) == 0 {
		return false
	}
	index := max(0, slices.Index(positions, v.toolIndex))
	switch ev.Key() {
	case tcell.KeyLeft:
		index = max(0, index-1)
	case tcell.KeyRight:
		index = min(len(positions)-1, index+1)
	case tcell.KeyHome:
		index = 0
	case tcell.KeyEnd:
		index = len(positions) - 1
	case tcell.KeyEnter:
		v.activateTool(row, r, positions[index])
	default:
		if core.EvRune(ev) != ' ' {
			return false
		}
		v.activateTool(row, r, positions[index])
	}
	v.toolIndex = positions[index]
	return true
}

func (v *PlanView) activateTool(row controls.ToolRow, r core.Rect, index int) {
	if index == -1 {
		row.OverflowMenu(&v.menu, r)
	} else {
		row.RunCell(index)
	}
}

func (v *PlanView) openOperatorMenu(x, y int) {
	var items []controls.MenuItem
	if node := v.selectedNode(); node != nil && v.OnCopyRequest != nil {
		text := formatDetailsText(node, v.currentStatement(), v.liveCountersPtr(node), v.liveOn)
		items = append(items, controls.MenuItem{Label: "Copy Operator Details", Action: v.guardAction(func() {
			if v.OnCopyRequest != nil {
				v.OnCopyRequest(text)
			}
		})})
		value, copyable := v.details.CopyText()
		r := v.details.Bounds()
		canCopy := copyable && v.focus == focusDetails && r.W > 0 && r.H > 0
		items = append(items, controls.MenuItem{Label: "Copy Property Value", Enabled: func() bool { return canCopy }, Action: v.guardAction(func() {
			r := v.details.Bounds()
			if canCopy && v.OnCopyRequest != nil && r.W > 0 && r.H > 0 {
				v.OnCopyRequest(value)
			}
		})})
	}
	if v.OnContextMenu != nil {
		v.OnContextMenu(x, y, items)
	} else if len(items) > 0 {
		v.menu.Show(x, y, items)
	}
}
