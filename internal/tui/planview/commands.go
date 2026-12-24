package planview

import (
	"fmt"

	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

const (
	propertiesCommand     = "Properties [+]"
	propertiesOpenCommand = "Properties [-]"
	findCommand           = "Find Operators [+]"
	findOpenCommand       = "Find Operators [-]"
	refreshCommand        = "Refresh Snapshot"
	openSourceCommand     = "Open Source Plan in New Panel ↗"
)

func (v *PlanView) notify(text string) {
	v.notice = text
	if v.OnStatus != nil {
		v.OnStatus(text)
	}
}

// setPropertiesShown shows or hides the Plan/Tree Operator Properties pane:
// the Properties tool toggles it and the pane header's [x] hides it.
func (v *PlanView) setPropertiesShown(shown bool) {
	v.releaseHeldMouse()
	v.propertiesShown = shown
	if !shown && v.operators.side == sideDetails {
		v.operators.side = sideSurface
	}
	v.operators.layout()
}

func (v *PlanView) commandTools() *controls.ToolRow {
	row := &v.commandRow
	row.Cells = nil
	if v.searchEligibleTab() {
		findLabel, findShort := findCommand, "Find [+]"
		if v.searchSt.active {
			findLabel, findShort = findOpenCommand, "Find [-]"
		}
		// A statement without a plan tree (WHILE, IF, …) has no operator to
		// show or find: an enabled toggle there only flips its own color.
		st := v.currentStatement()
		noTree := st == nil || st.Root == nil
		propsShown := v.propertiesShown && !noTree
		propsLabel, propsShort := propertiesCommand, "Props [+]"
		if propsShown {
			propsLabel, propsShort = propertiesOpenCommand, "Props [-]"
		}
		row.Cells = append(row.Cells,
			controls.ToolCell{ID: propsLabel, Label: propsLabel, Shorts: []string{propsShort},
				Selected: propsShown, Disabled: noTree, Action: func() {
					v.setPropertiesShown(!v.propertiesShown)
				}},
			controls.ToolCell{ID: findLabel, Label: findLabel, Shorts: []string{findShort}, Selected: v.searchSt.active,
				Disabled: v.plan == nil || noTree && !v.searchSt.active, Action: func() {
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
				ID: "warning", Label: fmt.Sprintf("Next Warning (%d)", warnings), Shorts: []string{fmt.Sprintf("Warning (%d)", warnings)},
				Action: func() { v.jumpToWarning(1) },
			})
		}
	}
	if v.activeTab() == TabSummary && v.liveOn {
		row.Cells = append(row.Cells, controls.ToolCell{ID: refreshCommand, Label: refreshCommand, Shorts: []string{"Refresh"},
			Action: func() { v.refreshSummary(true) }})
	}
	if v.OnExpand != nil {
		row.Cells = append(row.Cells, controls.ToolCell{ID: openSourceCommand, Label: openSourceCommand, Shorts: []string{"Open Source ↗"},
			AlignRight: true, Link: true,
			Disabled: v.plan == nil, Action: v.OnExpand})
	}
	v.layoutTools(row, v.tabs.Rects().Tools)
	return row
}

func (v *PlanView) findTools() *controls.ToolRow {
	row := &v.findToolRow
	row.Cells = []controls.ToolCell{
		{ID: "previous", Label: "[<]", Disabled: len(v.searchSt.matches) == 0, Action: func() { v.jumpToMatch(-1) }},
		{ID: "next", Label: "[>]", Disabled: len(v.searchSt.matches) == 0, Action: func() { v.jumpToMatch(1) }},
	}
	v.layoutTools(row, v.findToolsRect)
	return row
}

// statementTools is the multi-statement selector's previous/next pair, laid out
// on stmtRect; the statement text follows at the column it returns.
func (v *PlanView) statementTools() (*controls.ToolRow, int) {
	row := &v.stmtToolRow
	row.Cells = []controls.ToolCell{
		{Label: "◀", Action: func() { v.stepStatement(-1) }},
		{Label: "▶", Action: func() { v.stepStatement(1) }},
	}
	end := v.layoutTools(row, v.stmtRect)
	// Relative to whatever statement is shown, so that two clicks between frames
	// both count: only the plan has to be the painted one.
	for i, name := range []string{"previous", "next"} {
		row.Cells[i].ID = fmt.Sprintf("%s/%d", name, v.generation)
	}
	return row, end
}

func (v *PlanView) guardAction(action func()) func() {
	generation, statement, tab := v.generation, v.stmtIdx, v.activeTab()
	return func() {
		if v.generation == generation && v.stmtIdx == statement && v.activeTab() == tab {
			action()
		}
	}
}

// layoutTools places row in r. Every cell is named for the plan, statement and
// tab it is built for, so a press or an open More item for an earlier one is
// inert (controls.ToolCell.ID) rather than acting on what replaced it.
func (v *PlanView) layoutTools(row *controls.ToolRow, r core.Rect) int {
	for i := range row.Cells {
		c := &row.Cells[i]
		c.ID = fmt.Sprintf("%s/%d/%d/%d", c.ID, v.generation, v.stmtIdx, v.activeTab())
		c.Action = v.guardAction(c.Action)
	}
	return row.Layout(r, "")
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
		value, copyable := v.operators.details.CopyText()
		r := v.operators.details.Bounds()
		canCopy := copyable && v.operators.side == sideDetails && r.W > 0 && r.H > 0
		items = append(items, controls.MenuItem{Label: "Copy Property Value", Enabled: func() bool { return canCopy }, Action: v.guardAction(func() {
			r := v.operators.details.Bounds()
			if canCopy && v.OnCopyRequest != nil && r.W > 0 && r.H > 0 {
				v.OnCopyRequest(value)
			}
		})})
	}
	if v.OnContextMenu != nil {
		v.OnContextMenu(x, y, items)
	} else if len(items) > 0 {
		v.menu.Show(x, y, items)
		v.menu.MarkContext()
	}
}
