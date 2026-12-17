package tui

import (
	"slices"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
)

type statusAction struct {
	controls.MenuItem
	key string
	// shorts are progressively shorter labels, the last at most four
	// columns, a footer too narrow for Label falls back to before More.
	shorts []string
}

type statusContext struct {
	focus        appFocus
	panel        layout.Panel
	node         *explorerNode
	propertyKey  nodeKey
	propertyConn *db.ServerConn
	detailSource *DetailBrowser
	detailRow    int
}

func (a *App) currentStatusContext() statusContext {
	c := statusContext{focus: a.focus}
	if a.focus == focusOnExplorer {
		c.node = a.explorer.Selected()
	} else {
		c.panel = a.panels.ActivePanel()
		if d, ok := c.panel.(*DetailBrowser); ok {
			c.node = d.currentNode
			c.detailSource, c.detailRow = statusDetailsSource(d)
			if target := a.statusDetailsPropertyTarget(d); target != nil {
				c.propertyKey, c.propertyConn = target.data.key(), resolveConn(target)
			}
		}
	}
	return c
}

// statusSlotCount is the footer's fixed button count, Midnight Commander's
// function-key bar: Help is always 1, Quit always 10, and the focused pane's
// actions fill the slots between, the rest drawn as blank buttons.
const statusSlotCount = 10

// statusSlots maps each footer slot to its index in actions, -1 for a blank
// slot: blanks pad the row ahead of the last action (Quit).
func statusSlots(actions []statusAction) []int {
	slots := make([]int, 0, max(statusSlotCount, len(actions)))
	for i := range len(actions) - 1 {
		slots = append(slots, i)
	}
	for len(slots) < statusSlotCount-1 {
		slots = append(slots, -1)
	}
	return append(slots, len(actions)-1)
}

func (a *App) drawStatusMenu(s tcell.Screen) {
	context := a.currentStatusContext()
	actions := a.statusActions()
	slots := statusSlots(actions)
	// Open overflow menus retain this row, not the next frame's reordered cells.
	row := &controls.ToolRow{Numbered: true, KeepFirst: true, OverflowAbove: true, Uniform: true, Status: a.setStatus}
	for _, slot := range slots {
		if slot < 0 {
			row.Cells = append(row.Cells, controls.ToolCell{})
			continue
		}
		action := actions[slot]
		key := action.key
		reason := action.Note
		if action.NoteWhen != nil && !action.NoteWhen() {
			reason = ""
		}
		row.Cells = append(row.Cells, controls.ToolCell{
			Label: action.Label, KeepVisible: key == "help",
			Disabled: action.Enabled != nil && !action.Enabled(),
			Selected: action.Checked != nil && action.Checked(),
			Reason:   reason,
			Action:   func() { a.runStatusAction(context, key) },
		})
	}
	layoutStatusRow(row, a.statusMenuRect, actions, slots)
	row.DrawStatus(s, a.statusMenuRect, nil)
	row.Disabled = func(i int) bool {
		if slots[i] < 0 {
			return false
		}
		action, ok := a.currentStatusAction(context, actions[slots[i]].key)
		return !ok || (action.Enabled != nil && !action.Enabled())
	}
	a.statusMenu = row
}

func (a *App) currentStatusAction(context statusContext, key string) (statusAction, bool) {
	if context != a.currentStatusContext() {
		return statusAction{}, false
	}
	for _, action := range a.statusActions() {
		if action.key == key {
			return action, true
		}
	}
	return statusAction{}, false
}

func (a *App) runStatusAction(context statusContext, key string) {
	action, ok := a.currentStatusAction(context, key)
	if !ok {
		return
	}
	if action.Enabled != nil && !action.Enabled() {
		if action.Note != "" && (action.NoteWhen == nil || action.NoteWhen()) {
			a.setStatus(action.Label + ": " + action.Note)
		}
		return
	}
	if action.Action != nil {
		action.Action()
	}
}

// abbreviated sets the shorter labels a narrow footer falls back to, longest
// first; the last must be at most four columns.
func (s statusAction) abbreviated(shorts ...string) statusAction {
	s.shorts = shorts
	return s
}

// labelWithin is the longest of the action's labels at most limit columns
// wide, else its shortest.
func (s statusAction) labelWithin(limit int) string {
	label := s.Label
	for _, short := range s.shorts {
		if core.DisplayWidth(label) <= limit {
			break
		}
		label = short
	}
	return label
}

// layoutStatusRow shortens labels before anything goes behind More. The ten
// uniform slots get every cell's shorter forms, each slot drawing the longest
// that fits it: one column limit for the whole row drew Dtls in a slot that
// holds Details because another slot was narrower. Failing the slots, it
// lowers a column limit through every label width, each cell's Short being
// its longest label within the limit, and keeps the first limit at which the
// packed row hides nothing, so its labels shrink together. Label stays the
// full name throughout, which is what a refusal and More name.
func layoutStatusRow(row *controls.ToolRow, r core.Rect, actions []statusAction, slots []int) {
	for i, slot := range slots {
		if slot >= 0 {
			row.Cells[i].Shorts = actions[slot].shorts
		}
	}
	if row.Layout(r, ""); row.Uniformed() {
		return
	}
	var limits []int
	for _, action := range actions {
		for _, label := range append([]string{action.Label}, action.shorts...) {
			limits = append(limits, core.DisplayWidth(label))
		}
	}
	slices.Sort(limits)
	limits = slices.Compact(limits)
	slices.Reverse(limits)
	for _, limit := range limits {
		for i, slot := range slots {
			if slot >= 0 {
				row.Cells[i].Shorts = []string{actions[slot].labelWithin(limit)}
			}
		}
		if row.Layout(r, ""); len(row.Hidden) == 0 {
			return
		}
	}
}

func statusCommand(key, label string, action func(), enabled func() bool) statusAction {
	return statusAction{
		key:      key,
		MenuItem: controls.MenuItem{Label: label, Action: action, Enabled: enabled},
	}
}

func (a *App) statusActions() []statusAction {
	var actions []statusAction
	report := false
	if a.focus == focusOnExplorer {
		actions = a.explorerStatusActions()
	} else {
		switch p := a.panels.ActivePanel().(type) {
		case *QueryPanel:
			actions = a.queryStatusActions(p)
		case *DetailBrowser:
			actions = a.detailsStatusActions(p)
		case nil:
		default:
			actions = a.reportStatusActions(p)
			report = true
		}
	}
	if !report && a.explorerHidden() {
		actions = append(actions, statusCommand("explorer", "ObjectExplorer", a.focusExplorer, nil).abbreviated("Explorer", "Expl"))
	} else if _, showingDetails := a.panels.ActivePanel().(*DetailBrowser); !report && !showingDetails {
		n := a.explorer.Selected()
		details := statusCommand("details", "ObjectExplorerDetails", a.showObjectExplorerDetails,
			func() bool { return a.statusNodeLive(n) })
		actions = append(actions, details.abbreviated("OEDetails", "Details", "Dtls"))
	}
	actions = append(actions, statusCommand("quit", "Quit", func() { a.requestQuit() }, nil))
	return append([]statusAction{statusCommand("help", "Help", func() { a.helpDialog().Show() }, nil)}, actions...)
}

func (a *App) statusNodeLive(n *explorerNode) bool {
	if n == nil || n.Retired() {
		return false
	}
	current, ok := a.explorer.tree.ByID(n.ID())
	return ok && current == n && a.isConnected(resolveConn(n))
}

func (a *App) statusProperties(n *explorerNode) (statusAction, bool) {
	if n == nil || n.Retired() || resolveConn(n) == nil || resolveConn(n).Server == nil {
		return statusAction{}, false
	}
	for _, item := range a.nodeMenuItems(n) {
		if strings.TrimSuffix(item.Label, "...") == "Properties" {
			item.Label = "Properties"
			return statusAction{key: "properties", MenuItem: item, shorts: []string{"Props", "Prop"}}, true
		}
	}
	return statusAction{}, false
}

func (a *App) statusConnect() statusAction {
	return statusCommand("connect", "Connect", func() { a.connectDialog().Show() }, nil).abbreviated("Conn")
}

func (a *App) statusDisconnect(sc *db.ServerConn) statusAction {
	return statusCommand("disconnect", "Disconnect", func() { a.disconnect(sc) }, func() bool {
		for _, current := range a.connections {
			if current == sc {
				return a.isConnected(sc)
			}
		}
		return false
	}).abbreviated("Discon", "Disc")
}

func (a *App) explorerStatusActions() []statusAction {
	n := a.explorer.Selected()
	live := func() bool { return a.statusNodeLive(n) }
	actions := []statusAction{
		a.statusConnect(),
		statusCommand("new", "NewQuery", a.newQueryPanel, nil).abbreviated("New"),
		a.statusDisconnect(resolveConn(n)),
		statusCommand("refresh", "Refresh", func() { a.explorer.Reload(n) }, live).abbreviated("Refr"),
	}
	if sc := resolveConn(n); sc != nil && live() {
		item := a.activityMonitorMenuItem(sc)
		item.Label = "Monitor"
		actions = append(actions, statusAction{key: "activity", MenuItem: item, shorts: []string{"Mon"}})
	}
	if live() {
		if props, ok := a.statusProperties(n); ok {
			actions = append(actions, props)
		}
	}
	return actions
}

func (a *App) queryStatusActions(qp *QueryPanel) []statusAction {
	run := statusCommand("execute", "Execute", qp.Execute, nil).abbreviated("Exec")
	switch {
	case qp.executing:
		run.key = "stop"
		run.Label, run.Action, run.Enabled, run.shorts = "Stop", qp.CancelExecution, qp.cancellable, nil
	case qp.editor.HasSelection():
		run.key = "execute-selection"
		run.Label, run.Action, run.shorts = "ExecuteSelection", qp.ExecuteSelection, []string{"ExecSel", "ExSl"}
	}
	plan := statusCommand("actual", "ActPlan", a.toggleActualExecutionPlan, a.actualPlanAvailable).abbreviated("ActP")
	plan.Checked = func() bool { return a.actualPlanEnabled }
	return []statusAction{
		run,
		statusCommand("new", "New", a.newQueryPanel, nil),
		statusCommand("estimated", "EstPlan", qp.ShowEstimatedPlan, func() bool { return !qp.executing }).abbreviated("EstP"),
		plan,
		statusCommand("save", "Save", func() { a.saveQuery(false) }, nil),
		statusCommand("close", "Close", a.closeActivePanel, nil),
		statusCommand("reconnect", "Reconnect", qp.Reconnect, func() bool {
			return qp.conn != nil && !qp.executing && qp.connectingTo == ""
		}).abbreviated("Reconn", "Rcon"),
	}
}

func (a *App) detailsStatusActions(d *DetailBrowser) []statusAction {
	n := d.currentNode
	live := func() bool { return a.statusNodeLive(n) }
	actions := []statusAction{
		statusCommand("enter", "Enter", func() {
			d.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
		}, func() bool {
			return live() && (d.objectPane == nil || d.objectPane.focusGroup.Selected() == objectChild)
		}).abbreviated("Entr"),
		statusCommand("new", "NewQuery", func() {
			if live() {
				a.newQueryPanelForConn(resolveConn(n), n.data.DBName)
			} else {
				a.newQueryPanelForConn(nil, "")
			}
		}, nil).abbreviated("New"),
	}
	if a.detailParent(d) != nil {
		actions = append(actions,
			statusCommand("up", "Up", func() {
				if parent := a.detailParent(d); parent != nil {
					a.explorer.tree.Select(parent)
				}
			}, func() bool { return a.detailParent(d) != nil }),
		)
	}
	actions = append(actions, statusCommand("refresh", "Refresh", func() { d.RefreshCurrent(a) }, live).abbreviated("Refr"))
	if live() {
		if target := a.statusDetailsPropertyTarget(d); target != nil {
			if props, ok := a.statusProperties(target); ok {
				actions = append(actions, props)
			}
		}
	}
	return actions
}

func statusDetailsSource(d *DetailBrowser) (*DetailBrowser, int) {
	source := d
	if p := d.objectPane; p != nil && p.focusGroup.Selected() == objectChild {
		source = p.child
	}
	row, _ := source.grid.SelectedCell()
	if p := d.objectPane; p != nil && p.focusGroup.Selected() != objectChild {
		row = -1
	}
	return source, row
}

func (a *App) statusDetailsPropertyTarget(d *DetailBrowser) *explorerNode {
	source, row := statusDetailsSource(d)
	return a.detailsPropertyTarget(d, source, row)
}

func (a *App) detailsPropertyTarget(d, source *DetailBrowser, row int) *explorerNode {
	if row < 0 || d.principalPane != nil || d.objectPane != nil && len(d.objectPane.config.tabs) > 0 {
		return d.currentNode
	}
	if source.grid.SelectedRowCount() > 1 {
		return nil
	}
	if row >= len(source.base.rows) {
		return d.currentNode
	}
	if len(source.rowObjs) > 0 {
		data, ok := source.rowObject(row)
		if !ok {
			return nil
		}
		if data.Type == NodeLoading || data.Type == NodeError {
			return nil
		}
		// Typed installed rows can name children before the tree has expanded them.
		return &explorerNode{data: data, label: data.Name, Parent: source.currentNode}
	}
	if match := source.drillMatch(row); match != nil {
		if child := drillChild(source.currentNode, match); child != nil {
			return child
		}
		return nil
	}
	return d.currentNode
}

func (a *App) reportStatusActions(panel layout.Panel) []statusAction {
	n := a.explorer.Selected()
	details := statusCommand("details", "ObjectExplorerDetails", a.showObjectExplorerDetails,
		func() bool { return a.statusNodeLive(n) })
	actions := []statusAction{
		statusCommand("close", "Close", a.closeActivePanel, func() bool { return layout.PanelClosable(panel) }),
		statusCommand("new", "NewQuery", a.newQueryPanel, nil).abbreviated("New"),
		details.abbreviated("OEDetails", "Details", "Dtls"),
		statusCommand("refresh", "Refresh", nil, func() bool { return false }).abbreviated("Refr"),
	}
	addRefresh := func(run func(), enabled func() bool) {
		actions[3] = statusCommand("refresh", "Refresh", run, enabled).abbreviated("Refr")
	}
	switch p := panel.(type) {
	case *QueryStorePanel:
		addRefresh(func() { p.sel.RunCell(qsToolRefresh) }, func() bool { return !p.selDisabled(qsToolRefresh) })
	case *LogViewer:
		addRefresh(func() { p.Tools.RunCell(logToolRefresh) }, func() bool { return !p.toolDisabled(logToolRefresh) })
	case *ActivityMonitor:
		addRefresh(func() { p.refreshTools.RunCell(0) }, func() bool {
			return len(p.refreshTools.Cells) > 0 && !p.refreshTools.Cells[0].Disabled
		})
	case *ReplicationMonitorPanel:
		addRefresh(func() { p.refreshTools.RunCell(0) }, func() bool {
			return !p.busy
		})
	case *AGDashboard:
		addRefresh(p.forceRefresh, nil)
	case *XEventViewer:
		if !p.live {
			addRefresh(func() { p.runToolByID(xeToolRefresh) }, func() bool {
				i := p.toolIndex(xeToolRefresh)
				return i >= 0 && !p.toolDisabled(i)
			})
		}
	}
	return actions
}
