package tui

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
)

// jobAlertLink tracks whether one SQL Server event alert responds to this job,
// toggled in a grid cell; sysalerts.job_id is a single relationship, not a
// list.
type jobAlertLink struct {
	alert      *gosmo.Alert
	origLinked bool
	linked     bool
}

// pageJobAlerts is the Alerts page: every SQL Server event alert (WMI excluded,
// as in the Alerts folder), toggled linked or not to this job. Alert authoring
// is Alert Properties' job (agent_alert_props.go). A login that cannot read the
// alert list gets jobAlertsSummaryForm instead.
func pageJobAlerts(sc *db.ServerConn, jobName *string) propPage {
	return propPage{
		title: "Alerts",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			if !agentAlertsReadable(ctx, sc) {
				return jobAlertsSummaryForm(ctx, sc, *jobName)
			}
			alerts, err := sc.Server.EventAlerts(ctx)
			// The gate fails open, so an unprobed login can still be refused
			// here; the refusal means the same thing.
			if gosmo.IsPermissionDenied(err) {
				return jobAlertsSummaryForm(ctx, sc, *jobName)
			}
			if err != nil {
				return nil, nil, err
			}
			edits := make([]*jobAlertLink, len(alerts))
			for i, al := range alerts {
				linked := al.JobName == *jobName
				edits[i] = &jobAlertLink{alert: al, origLinked: linked, linked: linked}
			}

			cols := []string{"Linked", "Name", "Event Source", "Database"}
			rowsFor := func() [][]string {
				rows := make([][]string, len(edits))
				for i, e := range edits {
					dbScope := cmp.Or(e.alert.DatabaseName, "<all databases>")
					rows[i] = []string{mapCell(e.linked), e.alert.Name, e.alert.EventSource, dbScope}
				}
				return rows
			}

			var refreshDetail func()
			grid := propsheet.NewCellToggleGrid(cols, 0, func() int { return len(edits) },
				func(row int) {
					edits[row].linked = !edits[row].linked
					refreshDetail()
				}, rowsFor)

			nameStatic := propsheet.Static("Name", "")
			enabledStatic := propsheet.Static("Enabled", "")
			sourceStatic := propsheet.Static("Event source", "")
			dbStatic := propsheet.Static("Database", "")
			errorStatic := propsheet.Static("Error number", "")
			severityStatic := propsheet.Static("Severity", "")
			responseStatic := propsheet.Static("Response", "")
			detail := propsheet.NewStaticBlock(nameStatic, enabledStatic, sourceStatic, dbStatic,
				errorStatic, severityStatic, responseStatic)
			refreshDetail = detail.BindGrid(grid, func(row int) []string {
				e := edits[row]
				al := e.alert
				dbScope := cmp.Or(al.DatabaseName, "<all databases>")
				errorNum := "<not used>"
				if al.ErrorNumber != 0 {
					errorNum = strconv.Itoa(al.ErrorNumber)
				}
				severity := "<not used>"
				if al.Severity != 0 {
					severity = strconv.Itoa(al.Severity)
				}
				response := "(none)"
				if e.linked {
					response = *jobName + " (this job)"
				} else if !e.origLinked && al.JobName != "" {
					response = al.JobName
				}
				return []string{al.Name, boolStr(al.Enabled), al.EventSource, dbScope,
					errorNum, severity, response}
			})

			linkRow := propsheet.NewGridRow(grid, 10)
			linkRow.DirtyFn = func() bool {
				return slices.ContainsFunc(edits, func(e *jobAlertLink) bool { return e.linked != e.origLinked })
			}
			linkRow.RevertFn = func() {
				for _, e := range edits {
					e.linked = e.origLinked
				}
				redrawGrid(grid, cols, rowsFor())
				refreshDetail()
			}

			f := propsheet.NewForm(
				propsheet.Section("Alerts that respond to this job"),
				linkRow,
				propsheet.Note("Space/Enter (or click) on Linked toggles whether the alert runs this job. Linking an alert that already responds to a different job reassigns it here — SQL Server only lets an alert respond to one job at a time."),
				propsheet.Section("Selected alert"),
				nameStatic, enabledStatic, sourceStatic, dbStatic, errorStatic, severityStatic, responseStatic,
				propsheet.Section("SQL-only scope"),
				propsheet.Note("SQL Server event alerts are included. WMI event alerts are excluded."),
			)

			apply := func(ctx context.Context) error {
				for _, e := range edits {
					if e.linked == e.origLinked {
						continue
					}
					target := ""
					if e.linked {
						target = *jobName
					}
					if err := e.alert.Alter(ctx, gosmo.AlertChanges{JobName: &target}); err != nil {
						return err
					}
				}
				return nil
			}
			return f, apply, nil
		},
	}
}

// jobAlertsSummaryForm is the Alerts page for a login below
// SQLAgentOperatorRole: msdb refuses it the alert list (gosmo.Server.Alerts)
// but not sp_get_job_alerts, so it sees, read-only, the alerts that run this
// job (gosmo.Job.Alerts) — no toggle, since linking one needs the list.
func jobAlertsSummaryForm(ctx context.Context, sc *db.ServerConn, jobName string) (*propsheet.Form, propApply, error) {
	// JobRef: Job.Alerts resolves the job's id itself.
	alerts, err := sc.Server.JobRef(jobName).Alerts(ctx)
	if err != nil {
		return nil, nil, err
	}
	cols := []string{"Name", "Enabled", "Kind"}
	rows := make([][]string, len(alerts))
	for i, al := range alerts {
		// sp_get_job_alerts tells a WMI alert from an event alert only by
		// a performance condition, which neither has (gosmo.JobAlert).
		kind := "SQL Server event or WMI"
		if al.IsPerformanceAlert {
			kind = "Performance condition"
		}
		rows[i] = []string{al.Name, boolStr(al.Enabled), kind}
	}
	grid := controls.NewDataGrid()
	grid.SetData(cols, rows)
	f := propsheet.NewForm(
		propsheet.Section("Alerts that respond to this job"),
		propsheet.NewGridRow(grid, 10),
		propsheet.Note("Read-only: msdb shows the full alert list, and lets an alert be linked to a job, only to sysadmin and members of SQLAgentOperatorRole. These are the alerts that already run this job."),
	)
	return f, nil, nil
}

var notifyConditionItems = []string{"When the job succeeds", "When the job fails", "When the job completes"}
var notifyConditionLevels = []gosmo.NotifyLevel{gosmo.NotifyOnSuccess, gosmo.NotifyOnFailure, gosmo.NotifyOnComplete}

func notifyConditionIndex(level gosmo.NotifyLevel) int {
	return slicex.IndexOr(notifyConditionLevels, level, 1) // "When the job fails"
}

// pageJobNotifications is the Notifications page: e-mail operator/condition and
// auto-delete are editable msdb state; net send, pager and event log keep their
// sections with an "excluded" note (outside SQL-only scope).
func pageJobNotifications(sc *db.ServerConn, jobName *string) propPage {
	return propPage{
		title: "Notifications",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			j, err := findAgentJob(ctx, sc, *jobName)
			if err != nil {
				return nil, nil, err
			}
			operators, err := sc.Server.Operators(ctx)
			if err != nil {
				return nil, nil, err
			}
			opNames := slicex.Map(operators, func(o *gosmo.Operator) string { return o.Name })

			emailCheck := propsheet.Check("E-mail", j.NotifyLevelEmail != gosmo.NotifyNever)
			// noneItem is always offered as a real choice. propsheet.SelectPreserving
			// keeps a since-dropped operator visible instead of collapsing to
			// opNames[0].
			opItems := append([]string{noneItem}, opNames...)
			operatorSelect := propsheet.SelectPreserving("Operator", opItems, j.NotifyEmailOperatorName, noneItem)
			conditionSelect := propsheet.Select("When to e-mail", notifyConditionItems, notifyConditionIndex(j.NotifyLevelEmail))
			// msdb stores a level with no operator as "never", and says nothing.
			// On both rows: a row's rule runs only while it is dirty.
			needOperator := func() error {
				if emailCheck.Checked() && operatorSelect.PreservedValue() == "" {
					return errors.New("choose the operator to e-mail, or clear E-mail")
				}
				return nil
			}
			emailCheck.SetValidate(func(bool) error { return needOperator() })
			operatorSelect.SetValidate(func(string) error { return needOperator() })
			deleteCheck := propsheet.Check("Delete job", j.DeleteLevel != gosmo.NotifyNever)
			deleteConditionSelect := propsheet.Select("When to delete", notifyConditionItems, notifyConditionIndex(j.DeleteLevel))

			f := propsheet.NewForm(
				propsheet.Section("E-mail operator"),
				emailCheck, operatorSelect, conditionSelect,
				propsheet.Note("E-mail notification is metadata configuration only — actual mail delivery depends on Database Mail being configured, outside this dialog."),
				propsheet.Section("Net send operator"),
				propsheet.Note("<excluded — SQL-only scope>"),
				propsheet.Section("Pager operator"),
				propsheet.Note("<excluded — SQL-only scope>"),
				propsheet.Section("Write to Windows application event log"),
				propsheet.Note("<excluded — SQL-only scope>"),
				propsheet.Section("Automatically delete job"),
				deleteCheck, deleteConditionSelect,
			)

			apply := func(ctx context.Context) error {
				j, err := findAgentJob(ctx, sc, *jobName)
				if err != nil {
					return err
				}
				// Each field is sent only when its own rows are dirty
				// (DirtyPages is page-level only), so editing Delete Job alone
				// doesn't rewrite the e-mail operator. Both go in one
				// sp_update_job; an empty JobChanges sends nothing.
				var ch gosmo.JobChanges
				if emailCheck.Dirty() || operatorSelect.Dirty() || conditionSelect.Dirty() {
					emailLevel := gosmo.NotifyNever
					if emailCheck.Checked() {
						emailLevel = notifyConditionLevels[conditionSelect.Selected()]
					}
					ch.NotifyLevelEmail = &emailLevel
					// PreservedValue maps noneItem to "", which clears the operator:
					// sent only when that was chosen.
					if op := operatorSelect.PreservedValue(); op != "" || operatorSelect.Dirty() {
						ch.NotifyEmailOperatorName = &op
					}
				}
				if deleteCheck.Dirty() || deleteConditionSelect.Dirty() {
					deleteLevel := gosmo.NotifyNever
					if deleteCheck.Checked() {
						deleteLevel = notifyConditionLevels[deleteConditionSelect.Selected()]
					}
					ch.DeleteLevel = &deleteLevel
				}
				return j.Alter(ctx, ch)
			}
			return f, apply, nil
		},
	}
}
