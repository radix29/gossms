package tui

import (
	"context"
	"time"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/propsheet"
)

// agent_alert_props.go builds Alert Properties: General (identity, trigger,
// scope, notification) and Response (operators, response job). Pages share a
// *string name cell so a General rename is seen by later pages in the same
// Apply.

// findAgentAlert wraps gosmo.Server.AlertByName, like
// findAgentJob/findAgentSchedule.
func findAgentAlert(ctx context.Context, sc *db.ServerConn, name string) (*gosmo.Alert, error) {
	return sc.Server.AlertByName(ctx, name)
}

// alertPropPages builds the page set for Alert Properties.
func alertPropPages(sc *db.ServerConn, alertName string) []propPage {
	name := &alertName
	w := gate.AgentAdminRights()
	return []propPage{
		withRequires(pageAlertGeneral(sc, name), "", w...),
		withRequires(pageAlertResponse(sc, name), "", w...),
	}
}

// showAlertProperties opens Alert Properties from Object Explorer's context
// menu.
func (a *App) showAlertProperties(sc *db.ServerConn, alertName string) {
	a.propDialog().showReloading(sc, "msdb", "Alert Properties", "Alert: "+alertName, "Server: "+sc.Opts.Server,
		func() []propPage { return alertPropPages(sc, alertName) }, folderOf("", NodeAgentEventAlerts), isAgentDetail)
}

func pageAlertGeneral(sc *db.ServerConn, alertName *string) propPage {
	return propPage{
		title:   "General",
		renames: alertName,
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			al, err := findAgentAlert(ctx, sc, *alertName)
			if err != nil {
				return nil, nil, err
			}
			dbNames, err := databaseNames(ctx, sc)
			if err != nil {
				return nil, nil, err
			}
			cats, err := sc.Server.Categories(ctx, gosmo.CategoryClassAlert)
			if err != nil {
				return nil, nil, err
			}
			catNames := slicex.Map(cats, func(c *gosmo.Category) string { return c.Name })

			nameField := propsheet.Text("Name", al.Name, 30)
			nameField.SetValidate(agentNameValidate("alert"))
			enabledCheck := propsheet.Check("Enabled", al.Enabled)
			triggerIdx := 0
			if al.Severity != 0 {
				triggerIdx = 1
			}
			triggerRow := propsheet.Radio("Trigger", []string{"SQL Server error number", "Severity level"}, triggerIdx)
			errorField := propsheet.Int("Error number", int64(al.ErrorNumber), 0, 2147483647, "")
			severityField := propsheet.Int("Severity", int64(al.Severity), 0, 25, "")
			dbItems := append([]string{allDatabasesItem}, dbNames...)
			dbRow := propsheet.SelectPreserving("Database", dbItems, al.DatabaseName, allDatabasesItem)
			delayField := propsheet.Int("Delay between responses", int64(al.DelayBetweenResponses/time.Second), 0, 86400, "sec")
			messageField := propsheet.Text("Notification message", al.NotificationMessage, 50)
			messageField.SetValidate(agentTextValidate("the notification message", maxAgentDescription))
			catItems := append([]string{noneItem}, catNames...)
			categoryRow := propsheet.SelectPreserving("Category", catItems, al.Category, noneItem)

			f := propsheet.NewForm(
				propsheet.Section("Alert identity"),
				nameField, enabledCheck,
				propsheet.Section("Trigger"),
				triggerRow, errorField, severityField,
				propsheet.Note("Only the field matching Trigger above is used — the other is ignored."),
				propsheet.Section("Response scope"),
				dbRow, delayField,
				propsheet.Section("Notification"),
				messageField, categoryRow,
			)

			apply := func(ctx context.Context) error {
				al, err := findAgentAlert(ctx, sc, *alertName)
				if err != nil {
					return err
				}
				// One sp_update_alert for the whole page — see the same
				// batching in pageJobGeneral. The rename is addressed by
				// @name, the name the server still has, so it rides along
				// instead of having to go last (see propPage.renames).
				var ch gosmo.AlertChanges
				if enabledCheck.Dirty() {
					ch.Enabled = new(enabledCheck.Checked())
				}
				if triggerRow.Dirty() || errorField.Dirty() || severityField.Dirty() {
					// Both parameters go every time, the unused one zeroed:
					// msdb treats an error number and a severity as mutually
					// exclusive triggers but leaves whichever it is not sent
					// in place, so switching from one to the other without
					// clearing the old value arms both.
					var errNum, sev int
					if triggerRow.Selected() == 0 {
						errNum = intRowValue0(errorField.IntValue())
					} else {
						sev = intRowValue0(severityField.IntValue())
					}
					ch.ErrorNumber, ch.Severity = new(errNum), new(sev)
				}
				if dbRow.Dirty() {
					ch.DatabaseName = new(dbRow.PreservedValue())
				}
				if delayField.Dirty() {
					n := intRowValue0(delayField.IntValue())
					ch.DelayBetweenResponses = new(time.Duration(n) * time.Second)
				}
				if messageField.Dirty() {
					ch.NotificationMessage = new(messageField.Value())
				}
				if categoryRow.Dirty() {
					ch.Category = new(categoryRow.PreservedValue())
				}
				ch.Name = agentRenameTo(nameField, *alertName)
				if err := al.Alter(ctx, ch); err != nil {
					return err
				}
				if ch.Name != nil {
					commitRename(ctx, alertName, *ch.Name)
				}
				return nil
			}
			return f, apply, nil
		},
	}
}

// pageAlertResponse manages which operators the alert e-mails and its response
// job, like new_alert_dialog.go's Response page and pageJobAlerts' toggle-diff.
func pageAlertResponse(sc *db.ServerConn, alertName *string) propPage {
	return propPage{
		title: "Response",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			al, err := findAgentAlert(ctx, sc, *alertName)
			if err != nil {
				return nil, nil, err
			}
			operators, err := sc.Server.Operators(ctx)
			if err != nil {
				return nil, nil, err
			}
			notifs, err := al.Notifications(ctx)
			if err != nil {
				return nil, nil, err
			}
			// The methods, not only whether there is one: an operator paged is not
			// one e-mailed, and the page must keep the methods it does not show.
			methods := make(map[string]gosmo.NotificationMethod, len(notifs))
			for _, n := range notifs {
				methods[n.OperatorName] = n.Method
			}
			emailed := func(operator string) bool { return methods[operator]&gosmo.NotifyMethodEmail != 0 }

			opNames := make([]string, len(operators))
			opText := make([][]string, len(operators))
			opVals := make([][]bool, len(operators))
			for i, o := range operators {
				opNames[i] = o.Name
				opText[i] = []string{o.Name}
				opVals[i] = []bool{emailed(o.Name)}
			}
			notifyGrid := propsheet.NewToggleGrid([]string{"Notify", "Operator"}, []int{0}, 10)
			notifyGrid.SetRows(opText, opVals)

			jobs, err := sc.Server.Jobs(ctx)
			if err != nil {
				return nil, nil, err
			}
			jobNames := slicex.Map(jobs, func(j *gosmo.Job) string { return j.Name })
			jobItems := append([]string{noneItem}, jobNames...)
			responseJobSelect := propsheet.SelectPreserving("Response job", jobItems, al.JobName, noneItem)

			f := propsheet.NewForm(
				propsheet.Section("Operators to e-mail on this alert"),
				notifyGrid,
				propsheet.Section("Response job"),
				responseJobSelect,
				propsheet.Note("Pager and Net Send notification aren't offered — SQL-only scope. A response job can also be set from that job's own Properties > Alerts page."),
			)

			apply := func(ctx context.Context) error {
				al, err := findAgentAlert(ctx, sc, *alertName)
				if err != nil {
					return err
				}
				for i, v := range notifyGrid.Values() {
					op := opNames[i]
					if v[0] == emailed(op) {
						continue
					}
					var err error
					switch others := methods[op] &^ gosmo.NotifyMethodEmail; {
					case v[0] && others == 0:
						err = al.Notify(ctx, op, gosmo.NotifyMethodEmail)
					case v[0]:
						err = al.SetNotification(ctx, op, others|gosmo.NotifyMethodEmail)
					case others != 0:
						err = al.SetNotification(ctx, op, others)
					default:
						err = al.RemoveNotification(ctx, op)
					}
					if err != nil {
						return err
					}
				}
				if responseJobSelect.Dirty() {
					// "" is sp_update_alert's own "no job response".
					job := responseJobSelect.PreservedValue()
					if err := al.Alter(ctx, gosmo.AlertChanges{JobName: &job}); err != nil {
						return err
					}
				}
				return nil
			}
			return f, apply, nil
		},
	}
}
