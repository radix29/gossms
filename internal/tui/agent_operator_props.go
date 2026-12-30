package tui

import (
	"context"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
)

// agent_operator_props.go builds Operator Properties: General (identity,
// e-mail, category) and a read-only Notifications page of alerts/jobs notifying
// the operator. Pager/Net Send excluded (SQL-only scope). Pages share a *string
// name cell so a General rename is seen later in the same Apply.

// findAgentOperator wraps gosmo.Server.OperatorByName, like
// findAgentJob.
func findAgentOperator(ctx context.Context, sc *db.ServerConn, name string) (*gosmo.Operator, error) {
	return sc.Server.OperatorByName(ctx, name)
}

// operatorPropPages builds the page set for Operator Properties.
func operatorPropPages(sc *db.ServerConn, operatorName string) []propPage {
	name := &operatorName
	return []propPage{
		withRequires(pageOperatorGeneral(sc, name), "", gate.AgentAdminRights()...),
		pageOperatorNotifications(sc, name),
	}
}

// showOperatorProperties opens Operator Properties from Object Explorer's
// context menu.
func (a *App) showOperatorProperties(sc *db.ServerConn, operatorName string) {
	a.propDialog().showReloading(sc, "msdb", "Operator Properties", "Operator: "+operatorName, "Server: "+sc.Opts.Server,
		func() []propPage { return operatorPropPages(sc, operatorName) }, folderOf("", NodeAgentOperators), isAgentDetail)
}

func pageOperatorGeneral(sc *db.ServerConn, operatorName *string) propPage {
	return propPage{
		title:   "General",
		renames: operatorName,
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			o, err := findAgentOperator(ctx, sc, *operatorName)
			if err != nil {
				return nil, nil, err
			}
			cats, err := sc.Server.Categories(ctx, gosmo.CategoryClassOperator)
			if err != nil {
				return nil, nil, err
			}
			catNames := slicex.Map(cats, func(c *gosmo.Category) string { return c.Name })

			nameField := propsheet.Text("Name", o.Name, 30)
			nameField.SetValidate(agentNameValidate("operator"))
			enabledCheck := propsheet.Check("Enabled", o.Enabled)
			emailField := propsheet.Text("E-mail address", o.EmailAddress, 40)
			emailField.SetValidate(agentTextValidate("the e-mail address", maxAgentEmailAddress))
			catItems := append([]string{noneItem}, catNames...)
			categoryRow := propsheet.SelectPreserving("Category", catItems, o.Category, noneItem)

			f := propsheet.NewForm(
				propsheet.Section("Operator identity"),
				nameField, enabledCheck,
				propsheet.Section("Notifications"),
				emailField, categoryRow,
				propsheet.Section("Pager operator"),
				propsheet.Note("<excluded — SQL-only scope>"),
				propsheet.Section("Net send operator"),
				propsheet.Note("<excluded — SQL-only scope>"),
			)

			apply := func(ctx context.Context) error {
				o, err := findAgentOperator(ctx, sc, *operatorName)
				if err != nil {
					return err
				}
				// One sp_update_operator for the whole page — see the same
				// batching in pageJobGeneral. The rename is addressed by
				// @name, the name the server still has, so it rides along
				// instead of having to go last (see propPage.renames).
				var ch gosmo.OperatorChanges
				if enabledCheck.Dirty() {
					ch.Enabled = new(enabledCheck.Checked())
				}
				if emailField.Dirty() {
					ch.EmailAddress = new(emailField.Value())
				}
				if categoryRow.Dirty() {
					ch.Category = new(categoryRow.PreservedValue())
				}
				ch.Name = agentRenameTo(nameField, *operatorName)
				if err := o.Alter(ctx, ch); err != nil {
					return err
				}
				if ch.Name != nil {
					commitRename(ctx, operatorName, *ch.Name)
				}
				return nil
			}
			return f, apply, nil
		},
	}
}

// operatorAlertsWithheldNote stands in for the alert grid when msdb refuses the
// login sysnotifications.
const operatorAlertsWithheldNote = "<not shown — msdb shows alert notifications only to sysadmin and members of SQLAgentOperatorRole>"

// pageOperatorNotifications lists alerts and jobs that notify this operator,
// read-only; links are edited in the alert's or job's Properties.
func pageOperatorNotifications(sc *db.ServerConn, operatorName *string) propPage {
	return propPage{
		title: "Notifications",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			o, err := findAgentOperator(ctx, sc, *operatorName)
			if err != nil {
				return nil, nil, err
			}
			// NotifyingAlerts needs SQLAgentOperatorRole (gosmo); below it
			// the alert half becomes a note and the job half still lists.
			alertRow := propsheet.Note(operatorAlertsWithheldNote)
			if agentAlertsReadable(ctx, sc) {
				alerts, err := o.NotifyingAlerts(ctx)
				switch {
				case gosmo.IsPermissionDenied(err):
					// The gate failed open; keep the note.
				case err != nil:
					return nil, nil, err
				default:
					alertRows := slicex.Map(alerts, func(n *gosmo.OperatorAlert) []string { return []string{n.AlertName, n.Method.String()} })
					alertGrid := controls.NewDataGrid()
					alertGrid.SetData([]string{"Alert", "Method"}, alertRows)
					alertRow = propsheet.NewGridRow(alertGrid, 8)
				}
			}
			jobs, err := o.NotifyingJobs(ctx)
			if err != nil {
				return nil, nil, err
			}

			jobCols := []string{"Job", "Notify condition"}
			jobRows := slicex.Map(jobs, func(n *gosmo.OperatorJob) []string { return []string{n.JobName, formatNotifyLevel(n.Level)} })
			jobGrid := controls.NewDataGrid()
			jobGrid.SetData(jobCols, jobRows)

			f := propsheet.NewForm(
				propsheet.Section("Alerts that notify this operator"),
				alertRow,
				propsheet.Section("Jobs that notify this operator"),
				propsheet.NewGridRow(jobGrid, 8),
				propsheet.Note("Edit a link from the alert's or job's own Properties dialog (Alert Properties > Response, Job Properties > Notifications)."),
			)
			return f, nil, nil
		},
	}
}
