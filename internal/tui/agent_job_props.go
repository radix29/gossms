package tui

import (
	"context"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/propsheet"
)

// agent_job_props.go builds Job Properties: General and Targets here; Steps,
// Schedules, Alerts/Notifications and History each in their own
// agent_job_props_*.go with their own pending-edit state.
//
// No Extended Properties page: Agent jobs have none.

// jobPropPages builds Job Properties' pages. d is passed to pages with
// immediate actions (Steps' "Start at Step", History's "View Full History").
func jobPropPages(d *PropDialog, sc *db.ServerConn, jobName string) []propPage {
	// name is shared by every page. pageJobGeneral's rename is the Apply's last
	// write (see propPage.renames); commitRename then updates the cell so
	// PropDialog.InvalidateAll's reload uses the new name.
	name := &jobName
	w := gate.AgentWriteRights()
	return []propPage{
		withRequires(pageJobGeneral(sc, name), "", w...),
		withRequires(pageJobSteps(d, sc, name), "", w...),
		withRequires(pageJobSchedules(sc, name), "", w...),
		withRequires(pageJobAlerts(sc, name), "", gate.AgentAdminRights()...),
		withRequires(pageJobNotifications(sc, name), "", w...),
		pageJobTargets(sc),
		pageJobHistory(d, sc, name),
	}
}

// showJobPropertiesFor opens Job Properties from Object Explorer's context
// menu. database is "msdb" so Script Changes' window opens there.
func (a *App) showJobPropertiesFor(sc *db.ServerConn, jobName string) {
	a.propDialog().showReloading(sc, "msdb", "Job Properties", "Job: "+jobName, "Server: "+sc.Opts.Server,
		func() []propPage { return jobPropPages(a.propDialog(), sc, jobName) },
		folderOf("", NodeAgentUserJobs, NodeAgentSystemJobs), isAgentDetail)
}

// findAgentJob wraps gosmo.Server.JobByName for page closures.
func findAgentJob(ctx context.Context, sc *db.ServerConn, name string) (*gosmo.Job, error) {
	return sc.Server.JobByName(ctx, name)
}

func pageJobGeneral(sc *db.ServerConn, jobName *string) propPage {
	return propPage{
		title:   "General",
		renames: jobName,
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			j, err := findAgentJob(ctx, sc, *jobName)
			if err != nil {
				return nil, nil, err
			}
			logins, err := sc.Server.Logins(ctx)
			if err != nil {
				return nil, nil, err
			}
			loginNames := slicex.Map(logins, func(l *gosmo.Login) string { return l.Name })
			cats, err := sc.Server.Categories(ctx, gosmo.CategoryClassJob)
			if err != nil {
				return nil, nil, err
			}
			catNames := slicex.Map(cats, func(c *gosmo.Category) string { return c.Name })

			nameRow := propsheet.Text("Name", j.Name, 30)
			nameRow.SetValidate(agentNameValidate("job"))
			ownerRow := propsheet.SelectPreserving("Owner", loginNames, j.OwnerLoginName, unknownOwnerItem)
			categoryRow := propsheet.SelectPreserving("Category", catNames, j.Category, unsetItem)
			enabledRow := propsheet.Check("Enabled", j.IsEnabled)
			descRow := propsheet.Text("Description", j.Description, 50)
			descRow.SetValidate(agentTextValidate("the description", maxAgentDescription))

			f := propsheet.NewForm(
				propsheet.Section("Job identity"),
				nameRow, ownerRow, categoryRow, enabledRow, descRow,
				propsheet.Section("Current execution summary"),
				propsheet.Static("Status", formatJobState(j.CurrentState)),
				propsheet.Static("Last outcome", formatJobOutcome(j.LastRunOutcome)),
				propsheet.Static("Last run", dashIfZero(j.LastRunDate)),
				propsheet.Static("Last duration", core.FormatClock(j.LastRunDuration)),
				propsheet.Static("Next run", dashIfZero(j.NextRunDate)),
				propsheet.Section("SQL-only backing objects"),
				propsheet.Note("msdb.dbo.sysjobs, syscategories, sysjobactivity, sysjobhistory"),
			)

			apply := func(ctx context.Context) error {
				j, err := findAgentJob(ctx, sc, *jobName)
				if err != nil {
					return err
				}
				// One sp_update_job for the whole page: msdb takes every parameter in one call. The
				// rename rides along in the same statement — it is addressed by @job_name, the name
				// the server still has, so there is no ordering to get wrong (see
				// propPage.renames). commitRename still runs after, to update the shared cell the
				// other pages read.
				var ch gosmo.JobChanges
				if descRow.Dirty() {
					ch.Description = new(descRow.Value())
				}
				if cat, ok := categoryRow.ChangedTo(); ok {
					ch.Category = new(cat)
				}
				if owner, ok := ownerRow.ChangedTo(); ok {
					ch.OwnerLogin = new(owner)
				}
				if enabledRow.Dirty() {
					ch.Enabled = new(enabledRow.Checked())
				}
				ch.Name = agentRenameTo(nameRow, *jobName)
				if err := j.Alter(ctx, ch); err != nil {
					return err
				}
				if ch.Name != nil {
					commitRename(ctx, jobName, *ch.Name)
				}
				return nil
			}
			return f, apply, nil
		},
	}
}

// pageJobTargets is read-only: single-server only; MSX/TSX multi-server
// administration is out of scope.
func pageJobTargets(sc *db.ServerConn) propPage {
	return propPage{
		title: "Targets",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			f := propsheet.NewForm(
				propsheet.Section("Target servers"),
				propsheet.Static("Target type", "Local server"),
				propsheet.Static("Target server", sc.Opts.Server),
				propsheet.Static("Enlisted", "Yes"),
				propsheet.Section("Multi-server administration"),
				propsheet.Note("Master/target server (MSX/TSX) operations aren't shown here — they depend on cross-server administration beyond local msdb CRUD."),
			)
			return f, nil, nil
		},
	}
}
