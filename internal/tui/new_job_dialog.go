package tui

import (
	"context"
	"fmt"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

// new_job_dialog.go is the New Job dialog (Object Explorer's SQL Server Agent >
// Jobs folder). Four pages (General, Steps, Schedules, Notifications); builders
// are in new_job_pages.go. Alerts, Targets and History are left out: alert-job
// linking lives on Job Properties' Alerts page, Targets has nothing to configure
// before the job exists, and History is empty for a job that hasn't run.

// njobPrefetch holds the one fetch every New Job page is built from.
type njobPrefetch struct {
	existingNames *nameSet
	msdbCollation string // Agent names (jobs, steps) compare under msdb's
	loginNames    []string
	categories    []string
	dbNames       []string
	stepTypes     jobStepTypes
	schedules     []*gosmo.Schedule
	operatorNames []string
}

func fetchNewJobPrefetch(ctx context.Context, sc *db.ServerConn) (*njobPrefetch, error) {
	jobs, err := sc.Server.Jobs(ctx)
	if err != nil {
		return nil, err
	}
	msdbColl := msdbCollation(ctx, sc)
	existing := newNameSet(msdbColl)
	for _, j := range jobs {
		existing.Add(j.Name)
	}
	logins, err := sc.Server.Logins(ctx)
	if err != nil {
		return nil, err
	}
	loginNames := withConnectedLogin(sc, slicex.Map(logins, func(l *gosmo.Login) string { return l.Name }))
	cats, err := sc.Server.Categories(ctx, gosmo.CategoryClassJob)
	if err != nil {
		return nil, err
	}
	catNames := slicex.Map(cats, func(c *gosmo.Category) string { return c.Name })
	dbNames, err := databaseNames(ctx, sc)
	if err != nil {
		return nil, err
	}
	stepTypes, err := loadJobStepTypes(ctx, sc)
	if err != nil {
		return nil, err
	}
	scheds, err := sc.Server.Schedules(ctx)
	if err != nil {
		return nil, err
	}
	ops, err := sc.Server.Operators(ctx)
	if err != nil {
		return nil, err
	}
	opNames := slicex.Map(ops, func(o *gosmo.Operator) string { return o.Name })
	return &njobPrefetch{
		existingNames: existing, msdbCollation: msdbColl, loginNames: loginNames, categories: catNames,
		dbNames: dbNames, stepTypes: stepTypes, schedules: scheds, operatorNames: opNames,
	}, nil
}

// NewJobDialog is the New Job creation dialog.
type NewJobDialog struct {
	newObjectDialog[njobPrefetch]

	// startName and startStep are what the job starts with, for one opened from
	// something it is to run (showNewJobWith).
	startName string
	startStep *jobStepEdit
}

// NewNewJobDialog creates the dialog and wires its callbacks.
func NewNewJobDialog(app *App) *NewJobDialog {
	d := &NewJobDialog{}
	d.init(app, newObjectConfig[njobPrefetch]{
		title:          "New Job",
		noun:           "Job",
		pages:          []string{"General", "Steps", "Schedules", "Notifications"},
		scriptDatabase: "msdb",
		fetch:          fetchNewJobPrefetch,
		build:          d.buildPages,
		refresh:        func(sc *db.ServerConn) { d.app.reloadAgentFolders(sc, folderOf("", NodeAgentUserJobs)) },
	})
	return d
}

func (d *NewJobDialog) buildPages(pf *njobPrefetch) {
	sc := d.sc

	generalForm, generalApply, jobName, enabled := buildNewJobGeneralPage(sc, pf, d.startName)
	stepsForm, stepsApply, stepCount := buildNewJobStepsPage(d.app, sc, pf, jobName, d.startStep)
	schedulesForm, schedulesApply := buildNewJobSchedulesPage(sc, pf, jobName)
	notificationsForm, notificationsApply := buildNewJobNotificationsPage(sc, pf, jobName)

	d.forms = []*propsheet.Form{generalForm, stepsForm, schedulesForm, notificationsForm}
	d.applyFns = []propApply{generalApply, stepsApply, schedulesApply, notificationsApply}
	d.objectName = jobName
	d.preflight = func() error {
		name := jobName()
		if err := agentNameValidate("job")(name); err != nil {
			return err
		}
		if pf.existingNames.Has(name) {
			return fmt.Errorf("a job named %q already exists", name)
		}
		if enabled() && stepCount() == 0 {
			return fmt.Errorf("at least one job step is required for an enabled job — add one on the Steps page, or clear Enabled on General")
		}
		return nil
	}
}
