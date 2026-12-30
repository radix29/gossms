package tui

import (
	"context"
	"fmt"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
)

// agent_menu.go builds Object Explorer context menus for SQL Server Agent nodes
// and their actions (Start/Stop/Enable/Disable/Delete/View History), plus New
// Job/Schedule/Alert/Operator entry points (dialogs in
// new_{job,schedule,alert,operator}_dialog.go).

// showNewJobDialog opens New Job, from Agent > Jobs > User Jobs (mirrors
// showNewLoginDialog).
func (a *App) showNewJobDialog(sc *db.ServerConn) { a.showNewJobWith(sc, "", nil) }

// showNewJobWith is showNewJobDialog with a name and a first step given.
func (a *App) showNewJobWith(sc *db.ServerConn, name string, step *jobStepEdit) {
	if !a.requireConn(sc) {
		return
	}
	d := a.newJobDialog()
	d.startName, d.startStep = name, step
	d.show(sc)
}

// showNewScheduleDialog opens New Schedule, from Agent > Schedules.
func (a *App) showNewScheduleDialog(sc *db.ServerConn) {
	if !a.requireConn(sc) {
		return
	}
	a.newScheduleDialog().show(sc)
}

// showNewAlertDialog opens New Alert, from Agent > Alerts > SQL Server Event
// Alerts.
func (a *App) showNewAlertDialog(sc *db.ServerConn) {
	if !a.requireConn(sc) {
		return
	}
	a.newAlertDialog().show(sc)
}

// showNewOperatorDialog opens New Operator, from Agent > Operators.
func (a *App) showNewOperatorDialog(sc *db.ServerConn) {
	if !a.requireConn(sc) {
		return
	}
	a.newOperatorDialog().show(sc)
}

// agentGate gates a job or schedule write (folders' New items; leaves'
// Start/Stop, Enable/Disable, Delete) on the msdb rights Rename gets via
// serverScopedOpRights. Each is an msdb sp_* call refused to logins in no
// SQLAgent* role.
func agentGate(item controls.MenuItem, sc *db.ServerConn) controls.MenuItem {
	return gate.Item(item, sc, "msdb", gate.AgentWriteRights()...)
}

// agentAdminGate is agentGate for an alert or operator write.
func agentAdminGate(item controls.MenuItem, sc *db.ServerConn) controls.MenuItem {
	return gate.Item(item, sc, "msdb", gate.AgentAdminRights()...)
}

// agentJobMenuItems builds the context menu for a NodeAgentJob leaf.
func agentJobMenuItems(a *App, sc *db.ServerConn, node *explorerNode, _, refresh controls.MenuItem) []controls.MenuItem {
	enableLabel := "Disable Job"
	if !node.data.IsEnabled {
		enableLabel = "Enable Job"
	}
	return []controls.MenuItem{
		agentGate(controls.MenuItem{Label: "Start Job", Action: func() { a.startAgentJob(sc, node) }}, sc),
		agentGate(controls.MenuItem{Label: "Stop Job", Action: func() { a.stopAgentJob(sc, node) }}, sc),
		{Divider: true},
		agentGate(controls.MenuItem{Label: enableLabel, Action: func() { a.setAgentJobEnabled(sc, node, !node.data.IsEnabled) }}, sc),
		{Divider: true},
		{Label: "View History", Action: func() { a.showAgentJobHistory(sc, node.data.Name) }},
		{Divider: true},
		refresh,
		agentGate(controls.MenuItem{Label: "Delete Job...", Action: func() { a.deleteAgentJob(sc, node) }}, sc),
		{Divider: true},
		{Label: "Properties...", Action: func() { a.showJobPropertiesFor(sc, node.data.Name) }},
	}
}

// agentScheduleMenuItems builds the context menu for a NodeAgentSchedule leaf.
func agentScheduleMenuItems(a *App, sc *db.ServerConn, node *explorerNode, _, refresh controls.MenuItem) []controls.MenuItem {
	return agentToggleLeafMenu(sc, node, refresh, "Schedule", agentGate,
		func(on bool) { a.setAgentScheduleEnabled(sc, node, on) },
		func() { a.deleteAgentSchedule(sc, node) },
		func() { a.showScheduleProperties(sc, node.data.AgentScheduleID, node.data.Name) })
}

// agentAlertMenuItems builds the context menu for a NodeAgentAlert leaf.
func agentAlertMenuItems(a *App, sc *db.ServerConn, node *explorerNode, _, refresh controls.MenuItem) []controls.MenuItem {
	return agentToggleLeafMenu(sc, node, refresh, "Alert", agentAdminGate,
		func(on bool) { a.setAgentAlertEnabled(sc, node, on) },
		func() { a.deleteAgentAlert(sc, node) },
		func() { a.showAlertProperties(sc, node.data.Name) })
}

// agentOperatorMenuItems builds the context menu for a NodeAgentOperator leaf.
func agentOperatorMenuItems(a *App, sc *db.ServerConn, node *explorerNode, _, refresh controls.MenuItem) []controls.MenuItem {
	return agentToggleLeafMenu(sc, node, refresh, "Operator", agentAdminGate,
		func(on bool) { a.setAgentOperatorEnabled(sc, node, on) },
		func() { a.deleteAgentOperator(sc, node) },
		func() { a.showOperatorProperties(sc, node.data.Name) })
}

// agentToggleLeafMenu is the menu of an Agent leaf that is only switched on
// and off, deleted and opened: schedules, alerts and operators. The writes
// go through gated; noun names the object in the item labels.
func agentToggleLeafMenu(sc *db.ServerConn, node *explorerNode, refresh controls.MenuItem, noun string,
	gated func(controls.MenuItem, *db.ServerConn) controls.MenuItem, setEnabled func(bool), del, props func()) []controls.MenuItem {
	enableLabel := "Disable " + noun
	if !node.data.IsEnabled {
		enableLabel = "Enable " + noun
	}
	return []controls.MenuItem{
		gated(controls.MenuItem{Label: enableLabel, Action: func() { setEnabled(!node.data.IsEnabled) }}, sc),
		{Divider: true},
		refresh,
		gated(controls.MenuItem{Label: "Delete " + noun + "...", Action: del}, sc),
		{Divider: true},
		{Label: "Properties...", Action: props},
	}
}

// agentUserJobsMenuItems builds the User Jobs folder menu; Schedules, Event
// Alerts and Operators follow.
func agentUserJobsMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return folderMenu(newQuery, refresh,
		agentGate(controls.MenuItem{Label: "New Job...", Action: func() { a.showNewJobDialog(sc) }}, sc),
	)
}

func agentSchedulesMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return folderMenu(newQuery, refresh,
		agentGate(controls.MenuItem{Label: "New Schedule...", Action: func() { a.showNewScheduleDialog(sc) }}, sc),
	)
}

func agentEventAlertsMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return folderMenu(newQuery, refresh,
		agentAdminGate(controls.MenuItem{Label: "New Alert...", Action: func() { a.showNewAlertDialog(sc) }}, sc),
	)
}

func agentOperatorsMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return folderMenu(newQuery, refresh,
		agentAdminGate(controls.MenuItem{Label: "New Operator...", Action: func() { a.showNewOperatorDialog(sc) }}, sc),
	)
}

// ---- Jobs: Start / Stop / View History ----

// jobStateRefusal is the message for a Start/Stop on a job already in the
// target state, or "".
//
// Checked at action time rather than gating the menu: the node's cached state
// is as old as the folder load, and greying would hide a valid Stop. The node
// is refreshed either way.
func jobStateRefusal(name string, state gosmo.JobState, wantRunning bool) string {
	running, known := state.Running()
	switch {
	case !known:
		return ""
	case running && wantRunning:
		return fmt.Sprintf("Job %q is already running", name)
	case !running && !wantRunning:
		return fmt.Sprintf("Job %q is not running", name)
	}
	return ""
}

// runAgentJobStateAction is Start and Stop Job. Both run behind the progress
// dialog, unconfirmed as in SSMS; the state read and sp_start_job/sp_stop_job
// are one job, so Cancel stops whichever is running.
func (a *App) runAgentJobStateAction(sc *db.ServerConn, node *explorerNode, start bool) {
	if !a.requireConn(sc) {
		return
	}
	name := node.data.Name
	verb, doneVerb, doing, title, what := "stop", "stopped", "Stopping", "Stop Job", "stopping an Agent job"
	if start {
		verb, doneVerb, doing, title, what = "start", "started", "Starting", "Start Job", "starting an Agent job"
	}
	// Written by the work goroutine before returning; read only in done, posted
	// after.
	var refusal string
	a.runWithProgress(progressJob{
		title:   title,
		message: fmt.Sprintf("%s job %q...", doing, name),
		what:    what,
		sc:      sc,
	}, func(ctx context.Context, _ progressReport) error {
		j, err := sc.Server.JobByName(ctx, name)
		if err != nil {
			return err
		}
		if refusal = jobStateRefusal(name, j.CurrentState, start); refusal != "" {
			return nil
		}
		if start {
			return j.Start(ctx, "")
		}
		return j.Stop(ctx)
	}, func(err error, cancelled bool) {
		switch {
		case cancelled:
			// Invalidated anyway: Agent may have accepted before the cancel
			// arrived.
			a.setStatus(fmt.Sprintf("%s job %q cancelled", doing, name))
		case err != nil:
			a.setStatus(fmt.Sprintf("Failed to %s job %q: %v", verb, name, err))
			return
		case refusal != "":
			a.setStatus(refusal)
		default:
			a.setStatus(fmt.Sprintf("Job %q %s", name, doneVerb))
		}
		a.staleAgentDetails(sc)
	})
}

func (a *App) startAgentJob(sc *db.ServerConn, node *explorerNode) {
	a.runAgentJobStateAction(sc, node, true)
}

func (a *App) stopAgentJob(sc *db.ServerConn, node *explorerNode) {
	a.runAgentJobStateAction(sc, node, false)
}

// showAgentJobHistory opens a query window on msdb with
// agentJobHistoryQuery(jobName) and runs it (like showBackupHistoryFor): the
// direct read for a login the probe says is sysadmin, the procedure for any
// other, which a sysadmin could run too.
func (a *App) showAgentJobHistory(sc *db.ServerConn, jobName string) {
	if !a.requireConn(sc) {
		return
	}
	caps := sc.Capabilities()
	a.openQueryWithTextAndExecute(sc, "msdb", agentJobHistoryQuery(jobName, caps.Probed() && caps.IsSysadmin()))
}

// ---- Enable / Disable ----

// Jobs, alerts and operators are written through a Ref: every write addresses
// the object by name (sp_update_job @job_name, sp_delete_alert @name, ...) and
// names are unique in msdb, so a ByName read first would cost a round trip and
// buy nothing. One deleted underneath the menu fails with msdb's own "does not
// exist" (14262). Schedules are the exception: names aren't unique, so they are
// read by the node's id.

func (a *App) setAgentJobEnabled(sc *db.ServerConn, node *explorerNode, enable bool) {
	j := sc.Server.JobRef(node.data.Name)
	a.setAgentEnabled(sc, node, "job", enable, func(ctx context.Context) error {
		return j.SetEnabled(ctx, enable)
	})
}

func (a *App) setAgentScheduleEnabled(sc *db.ServerConn, node *explorerNode, enable bool) {
	id := node.data.AgentScheduleID
	a.setAgentEnabled(sc, node, "schedule", enable, func(ctx context.Context) error {
		sch, err := findAgentSchedule(ctx, sc, id)
		if err != nil {
			return err
		}
		return sch.SetEnabled(ctx, enable)
	})
}

func (a *App) setAgentAlertEnabled(sc *db.ServerConn, node *explorerNode, enable bool) {
	al := sc.Server.AlertRef(node.data.Name)
	a.setAgentEnabled(sc, node, "alert", enable, func(ctx context.Context) error {
		return al.SetEnabled(ctx, enable)
	})
}

func (a *App) setAgentOperatorEnabled(sc *db.ServerConn, node *explorerNode, enable bool) {
	o := sc.Server.OperatorRef(node.data.Name)
	a.setAgentEnabled(sc, node, "operator", enable, func(ctx context.Context) error {
		return o.SetEnabled(ctx, enable)
	})
}

// ---- Delete ----

func (a *App) deleteAgentJob(sc *db.ServerConn, node *explorerNode) {
	name := node.data.Name
	msg := fmt.Sprintf("Delete SQL Server Agent job %q? This cannot be undone. Its history and any schedule no other job uses go with it.", name)
	// A system job is offered Delete, as in SSMS, but asks for its name to be
	// typed (docs/decisions.md § Delete/Rename): SQL Server or a feature
	// created it, and nothing in goSSMS recreates it.
	typed := ""
	if node.data.IsSystem {
		typed = name
		msg += " SQL Server created this job for Policy-Based Management; nothing in goSSMS recreates it."
	}
	a.deleteAgentEntity(sc, node, "Delete Job", msg, typed, sc.Server.JobRef(name).Drop)
}

func (a *App) deleteAgentSchedule(sc *db.ServerConn, node *explorerNode) {
	name, id := node.data.Name, node.data.AgentScheduleID
	// The frequency too: schedule names are not unique, and two namesakes'
	// confirmations otherwise read the same.
	what := fmt.Sprintf("%q", name)
	if d := node.data.AgentScheduleDesc; d != "" {
		what += " (" + d + ")"
	}
	a.deleteAgentEntity(sc, node, "Delete Schedule",
		fmt.Sprintf("Delete schedule %s? A schedule still attached to a job can't be deleted until it's detached.", what), "",
		func(ctx context.Context) error {
			sch, err := findAgentSchedule(ctx, sc, id)
			if err != nil {
				return err
			}
			return sch.Drop(ctx)
		})
}

func (a *App) deleteAgentAlert(sc *db.ServerConn, node *explorerNode) {
	name := node.data.Name
	a.deleteAgentEntity(sc, node, "Delete Alert",
		fmt.Sprintf("Delete alert %q? This cannot be undone.", name), "",
		sc.Server.AlertRef(name).Drop)
}

func (a *App) deleteAgentOperator(sc *db.ServerConn, node *explorerNode) {
	name := node.data.Name
	a.deleteAgentEntity(sc, node, "Delete Operator",
		fmt.Sprintf("Delete operator %q? This cannot be undone.", name), "",
		sc.Server.OperatorRef(name).Drop)
}
