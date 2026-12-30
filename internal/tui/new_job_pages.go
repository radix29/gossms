package tui

import (
	"context"
	"errors"
	"slices"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

// buildNewJobGeneralPage builds New Job's General page: identity, owner,
// category, enabled, description. Mirrors pageJobGeneral's field shape
// (agent_job_props.go) minus the read-only execution summary, which doesn't
// exist for an uncreated job.
func buildNewJobGeneralPage(sc *db.ServerConn, pf *njobPrefetch, name string) (*propsheet.Form, propApply, func() string, func() bool) {
	nameField := propsheet.Text("Name", name, 30)
	ownerRow := propsheet.Select("Owner", pf.loginNames, connectedLoginIndex(sc, pf.loginNames))
	const uncategorized = "[Uncategorized (Local)]" // msdb lists it too
	catItems := append([]string{uncategorized}, slices.DeleteFunc(slices.Clone(pf.categories), func(c string) bool { return c == uncategorized })...)
	categoryRow := propsheet.Select("Category", catItems, 0)
	enabledRow := propsheet.Check("Enabled", true)
	descRow := propsheet.Text("Description", "", 50)
	descRow.SetValidate(agentTextValidate("the description", maxAgentDescription))

	f := propsheet.NewForm(
		propsheet.Section("Job identity"),
		nameField, ownerRow, categoryRow, enabledRow, descRow,
		propsheet.Section("SQL-only backing objects"),
		propsheet.Note("msdb.dbo.sysjobs, syscategories, sysjobactivity, sysjobhistory"),
	)

	jobName := func() string { return strings.TrimSpace(nameField.Value()) }
	enabled := func() bool { return enabledRow.Checked() }
	apply := func(ctx context.Context) error {
		req := gosmo.CreateJobRequest{
			Name: jobName(), Description: descRow.Value(), Enabled: enabled(),
		}
		if ownerRow.Selected() >= 0 && ownerRow.Selected() < len(pf.loginNames) {
			req.OwnerLogin = pf.loginNames[ownerRow.Selected()]
		}
		if categoryRow.Selected() != 0 {
			req.Category = categoryRow.Value()
		}
		_, err := sc.Server.CreateJob(ctx, req)
		return err
	}
	return f, apply, jobName, enabled
}

// connectedLoginIndex is the index of the connected login (SUSER_NAME() as the
// connect read it) in names, or 0 when not listed. SSMS defaults a new job's
// owner to the caller; index 0 alone was whatever sorts first, on a 2017
// instance ##MS_AgentSigningCertificate##, so an untouched OK created a job
// owned by a certificate login. A Windows login can come back from
// SUSER_NAME() in a different case than sys.server_principals holds it, so the
// match is the server collation's, not exact.
func connectedLoginIndex(sc *db.ServerConn, names []string) int {
	return max(0, findConnectedLogin(sc, names))
}

// findConnectedLogin is connectedLoginIndex with -1 for not listed.
func findConnectedLogin(sc *db.ServerConn, names []string) int {
	if sc == nil || sc.Server == nil || sc.Server.Info() == nil || sc.Server.Info().Login == "" {
		return -1
	}
	collation, login := serverCollation(sc), sc.Server.Info().Login
	return slices.IndexFunc(names, func(n string) bool { return gosmo.SameName(collation, n, login) })
}

// withConnectedLogin is names led by the connected login where they lack it: a
// Windows user who connects through a group is no server principal, yet owns the
// jobs it makes, and without it here index 0 made them another login's.
func withConnectedLogin(sc *db.ServerConn, names []string) []string {
	if sc.Server.Info() == nil || sc.Server.Info().Login == "" || findConnectedLogin(sc, names) >= 0 {
		return names
	}
	return append([]string{sc.Server.Info().Login}, names...)
}

// buildNewJobStepsPage builds New Job's Steps page: pageJobSteps' list
// (jobStepList), every row new, with first in it unless nil. "Start at Step" is dropped (nothing to start yet).
func buildNewJobStepsPage(app *App, sc *db.ServerConn, pf *njobPrefetch, jobName func() string, first *jobStepEdit) (*propsheet.Form, propApply, func() int) {
	list := newJobStepList(app, jobStepListSpec{
		jobName: jobName, sc: sc,
		dbNames: pf.dbNames, types: pf.stepTypes, collation: pf.msdbCollation,
	})
	if first != nil {
		list.edits.Add(first)
		resetGrid(list.grid, jobStepListCols, list.rows(), 0)
	}
	f := propsheet.NewForm(
		propsheet.Section("Job step list"),
		list.gridRow,
		propsheet.Buttons(list.buttons()...),
		list.hint,
		propsheet.Note("Enter or a double-click opens a step."),
		propsheet.Note(lastJobStepNote),
	)

	apply := func(ctx context.Context) error {
		j, err := scriptSafeJob(ctx, sc, jobName())
		if err != nil {
			return err
		}
		// msdb numbers the steps as they are added, and only warns about a "Go to
		// step" whose step comes later (Msg 14236, severity 0).
		steps := list.edits.Visible()
		markLastJobStep(steps)
		number := func(e *jobStepEdit) int { return jobStepNumber(steps, e) }
		for _, e := range steps {
			if _, err := j.AddStep(ctx, e.request(number)); err != nil {
				return err
			}
		}
		return nil
	}
	stepCount := func() int { return len(list.edits.Visible()) }
	return f, apply, stepCount
}

// buildNewJobSchedulesPage builds New Job's Schedules page: attach existing
// shared schedules at creation (a toggle grid, the idiom new_schedule_dialog.go's
// Jobs page uses in reverse). A new schedule can't be created inline; create it
// in New Schedule first, then attach it here or from the job's Schedules page.
func buildNewJobSchedulesPage(sc *db.ServerConn, pf *njobPrefetch, jobName func() string) (*propsheet.Form, propApply) {
	// Frequency as Job Properties > Schedules shows it: schedule names are not
	// unique, and two namesakes would list as identical rows.
	grid := propsheet.NewToggleGrid([]string{"Attach", "Schedule", "Frequency"}, []int{0}, 12)
	text := make([][]string, len(pf.schedules))
	vals := make([][]bool, len(pf.schedules))
	for i, sch := range pf.schedules {
		text[i] = []string{sch.Name, sch.Description()}
		vals[i] = []bool{false}
	}
	grid.SetRows(text, vals)

	f := propsheet.NewForm(
		propsheet.Section("Attach existing schedules"),
		grid,
		propsheet.Note("Optional — attach more, or create a new schedule, from the job's own Schedules page after it's created."),
	)
	apply := func(ctx context.Context) error {
		j, err := scriptSafeJob(ctx, sc, jobName())
		if err != nil {
			return err
		}
		for i, v := range grid.Values() {
			if !v[0] {
				continue
			}
			// By the listed schedule, which carries its id: names are not unique.
			if err := j.AttachSchedule(ctx, pf.schedules[i]); err != nil {
				return err
			}
		}
		return nil
	}
	return f, apply
}

// buildNewJobNotificationsPage builds New Job's Notifications page: same fields
// and excluded-feature notes as pageJobNotifications (agent_job_props_alerts.go),
// on a job that doesn't exist yet.
func buildNewJobNotificationsPage(sc *db.ServerConn, pf *njobPrefetch, jobName func() string) (*propsheet.Form, propApply) {
	emailCheck := propsheet.Check("E-mail", false)
	operatorSelect := propsheet.Select("Operator", pf.operatorNames, 0)
	conditionSelect := propsheet.Select("When to e-mail", notifyConditionItems, 1)
	emailCheck.SetValidate(func(on bool) error {
		if on && len(pf.operatorNames) == 0 {
			return errors.New("no operators exist to notify — create one first, or clear E-mail")
		}
		return nil
	})
	deleteCheck := propsheet.Check("Delete job", false)
	deleteConditionSelect := propsheet.Select("When to delete", notifyConditionItems, 1)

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
		if !emailCheck.Checked() && !deleteCheck.Checked() {
			return nil
		}
		j, err := scriptSafeJob(ctx, sc, jobName())
		if err != nil {
			return err
		}
		var ch gosmo.JobChanges
		if emailCheck.Checked() {
			ch.NotifyEmailOperatorName = new(pf.operatorNames[operatorSelect.Selected()])
			ch.NotifyLevelEmail = new(notifyConditionLevels[conditionSelect.Selected()])
		}
		if deleteCheck.Checked() {
			ch.DeleteLevel = new(notifyConditionLevels[deleteConditionSelect.Selected()])
		}
		return j.Alter(ctx, ch)
	}
	return f, apply
}
