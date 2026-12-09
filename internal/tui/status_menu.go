package tui

import (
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

func (a *App) statusPrompt(width int) string {
	var sc *db.ServerConn
	if a.focus == focusOnExplorer {
		sc = a.selectedServerConn()
	} else {
		switch p := a.panels.ActivePanel().(type) {
		case *QueryPanel:
			sc = p.conn
		case *DetailBrowser:
			sc = resolveConn(p.currentNode)
		case *QueryStorePanel:
			sc = p.conn
		case *LogViewer:
			sc = p.conn
		case *ActivityMonitor:
			sc = p.feedConn
			if tab := p.procTab(); tab != nil {
				sc = tab.conn
			}
			if sc == nil {
				sc = p.conn
			}
		case *ReplicationMonitorPanel:
			sc = p.conn
		case *AGDashboard:
			sc = p.conn
		case *XEventViewer:
			sc = p.conn
			if sc == nil {
				sc = p.host
			}
		case *LivePlanPanel:
			sc = p.sc
		}
	}
	if !sc.IsOpen() || sc.Server == nil {
		return "$"
	}
	// Info caches the authenticated SQL/Entra identity, unlike the requested Opts.User.
	if info := sc.Server.Info(); info != nil && info.Login != "" {
		return core.TruncateLine(info.Login, width-2) + " $"
	}
	return "$"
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

func (a *App) drawStatusMenu(s tcell.Screen) {
	context := a.currentStatusContext()
	actions := a.statusActions()
	// Open overflow menus retain this row, not the next frame's reordered cells.
	row := &controls.ToolRow{Numbered: true, KeepFirst: true, OverflowAbove: true, Status: a.setStatus}
	details := -1
	for _, action := range actions {
		key := action.key
		label := action.Label
		if key == "details" {
			details = len(row.Cells)
			label = "Object Explorer Details"
		}
		reason := action.Note
		if action.NoteWhen != nil && !action.NoteWhen() {
			reason = ""
		}
		row.Cells = append(row.Cells, controls.ToolCell{
			Label: label, KeepVisible: key == "help",
			Disabled: action.Enabled != nil && !action.Enabled(),
			Selected: action.Checked != nil && action.Checked(),
			Reason:   reason,
			Action:   func() { a.runStatusAction(context, key) },
		})
	}
	row.Layout(a.statusMenuRect, "")
	if details >= 0 && len(row.Hidden) > 0 {
		row.Cells[details].Label = "OE Details"
		row.Layout(a.statusMenuRect, "")
	}
	row.DrawStatus(s, a.statusMenuRect, nil)
	row.Disabled = func(i int) bool {
		action, ok := a.currentStatusAction(context, actions[i].key)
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

func statusCommand(key, label string, action func(), enabled func() bool) statusAction {
	return statusAction{
		key:      key,
		MenuItem: controls.MenuItem{Label: label, Action: action, Enabled: enabled},
	}
}

func (a *App) statusActions() []statusAction {
	var actions []statusAction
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
		}
	}
	if a.explorerHidden() {
		actions = append(actions, statusCommand("explorer", "Object Explorer", a.focusExplorer, nil))
	} else if _, showingDetails := a.panels.ActivePanel().(*DetailBrowser); !showingDetails {
		n := a.explorer.Selected()
		details := statusCommand("details", "OE Details", a.showObjectExplorerDetails,
			func() bool { return a.statusNodeLive(n) })
		actions = append(actions, details)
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
			return statusAction{key: "properties", MenuItem: item}, true
		}
	}
	return statusAction{}, false
}

func (a *App) statusConnect() statusAction {
	return statusCommand("connect", "Connect", func() { a.connectDialog().Show() }, nil)
}

func (a *App) statusDisconnect(sc *db.ServerConn) statusAction {
	return statusCommand("disconnect", "Disconnect", func() { a.disconnect(sc) }, func() bool {
		for _, current := range a.connections {
			if current == sc {
				return a.isConnected(sc)
			}
		}
		return false
	})
}

func (a *App) explorerStatusActions() []statusAction {
	n := a.explorer.Selected()
	live := func() bool { return a.statusNodeLive(n) }
	actions := []statusAction{
		a.statusConnect(),
		statusCommand("new", "New Query", a.newQueryPanel, nil),
		a.statusDisconnect(resolveConn(n)),
		statusCommand("refresh", "Refresh", func() { a.explorer.Reload(n) }, live),
	}
	if sc := resolveConn(n); sc != nil && live() {
		item := a.activityMonitorMenuItem(sc)
		item.Label = "Monitor"
		actions = append(actions, statusAction{key: "activity", MenuItem: item})
	}
	if live() {
		if props, ok := a.statusProperties(n); ok {
			actions = append(actions, props)
		}
	}
	return actions
}

func (a *App) queryStatusActions(qp *QueryPanel) []statusAction {
	run := statusCommand("execute", "Execute", qp.Execute, nil)
	switch {
	case qp.executing:
		run.key = "stop"
		run.Label, run.Action, run.Enabled = "Stop", qp.CancelExecution, qp.cancellable
	case qp.editor.HasSelection():
		run.key = "execute-selection"
		run.Label, run.Action = "Execute Selection", qp.ExecuteSelection
	}
	plan := statusCommand("actual", "Act. Plan", a.toggleActualExecutionPlan, a.actualPlanAvailable)
	plan.Checked = func() bool { return a.actualPlanEnabled }
	return []statusAction{
		statusCommand("new", "New", a.newQueryPanel, nil),
		run,
		statusCommand("estimated", "Est. Plan", qp.ShowEstimatedPlan, func() bool { return !qp.executing }),
		plan,
		statusCommand("save", "Save", func() { a.saveQuery(false) }, nil),
		statusCommand("close", "Close", a.closeActivePanel, nil),
		statusCommand("reconnect", "Reconnect", qp.Reconnect, func() bool {
			return qp.conn != nil && !qp.executing && qp.connectingTo == ""
		}),
	}
}

func (a *App) detailsStatusActions(d *DetailBrowser) []statusAction {
	n := d.currentNode
	live := func() bool { return a.statusNodeLive(n) }
	actions := []statusAction{
		statusCommand("enter", "Enter", func() {
			d.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
		}, func() bool {
			return live() && (d.objectPane == nil || !d.objectPane.definitionFocused)
		}),
		statusCommand("new", "New Query", func() {
			if live() {
				a.newQueryPanelForConn(resolveConn(n), n.data.DBName)
			} else {
				a.newQueryPanelForConn(nil, "")
			}
		}, nil),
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
	actions = append(actions, statusCommand("refresh", "Refresh", func() { d.RefreshCurrent(a) }, live))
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
	if p := d.objectPane; p != nil && p.childFocused {
		source = p.child
	}
	row, _ := source.grid.SelectedCell()
	if p := d.objectPane; p != nil && p.definitionFocused {
		row = -1
	}
	return source, row
}

func (a *App) statusDetailsPropertyTarget(d *DetailBrowser) *explorerNode {
	source, row := statusDetailsSource(d)
	return a.detailsPropertyTarget(d, source, row)
}

func (a *App) detailsPropertyTarget(d, source *DetailBrowser, row int) *explorerNode {
	if source.grid.SelectedRowCount() > 1 {
		return nil
	}
	if row < 0 || row >= len(source.base.rows) {
		return d.currentNode
	}
	if len(source.rowObjs) > 0 {
		if source.rowObjsNode != source.currentNode || row >= len(source.rowObjs) {
			return nil
		}
		data := source.rowObjs[row]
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
	var actions []statusAction
	if layout.PanelClosable(panel) {
		actions = append(actions, statusCommand("close", "Close", a.closeActivePanel, nil))
	}
	addRefresh := func(run func(), enabled func() bool) {
		actions = append(actions, statusCommand("refresh", "Refresh", run, enabled))
	}
	switch p := panel.(type) {
	case *QueryStorePanel:
		addRefresh(func() { p.sel.RunCell(qsToolRefresh) }, func() bool { return !p.selDisabled(qsToolRefresh) })
	case *LogViewer:
		addRefresh(func() { p.tools.RunCell(logToolRefresh) }, func() bool { return !p.toolDisabled(logToolRefresh) })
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
