package cmd

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/cli/output"
	"github.com/radix29/gossms/internal/cli/spec"
)

// job set / job delete: admin, as query run classes sp_update_job and
// sp_delete_job. Only delete takes --confirm: what set changes, set changes
// back. Both work with Agent stopped — they write msdb's tables.

// optNewName is job set's rename; --enabled is job list's name for the flag.
const optNewName = "new-name"

// maxSysname is a sysname's length in UTF-16 units. A longer @new_name is cut
// to it without an error.
const maxSysname = 128

// msdb's refusals of sp_update_job and sp_delete_job that the commands explain.
const (
	msgJobNameTaken = 14261 // The specified @name ('x') already exists.
	msgJobFromMSX   = 14274 // Cannot add, update, or delete a job … that originated from an MSX server.
)

func jobChangeCommands(d Deps) []*spec.Command {
	return []*spec.Command{
		{
			Path:    []string{"job", "set"},
			Summary: "Enable, disable or rename an Agent job",
			Description: "EXEC msdb.dbo.sp_update_job, through gosmo: one call for everything asked. --enabled and " +
				"--no-enabled switch the job's schedules on and off (a disabled job can still be started with job " +
				"start, and a run under way goes on); --new-name renames it. At least one is needed. The job is read " +
				"first: missing is exit 8; a new name another job has is exit 2; renaming one of SQL Server's own jobs " +
				"(syspolicy_*) is exit 7. Schedules, history and alerts follow a renamed job; scripts that start it by " +
				"name do not. The job is read back: the set change (option, before, requested, after). --dry-run prints " +
				"the statement and a planned_change set (option, current, new) instead. Works with Agent stopped. Needs " +
				"--allow admin, and sysadmin or an Agent role on a job the login owns; SQLAgentOperatorRole may also " +
				"enable or disable (but not rename) any job. " + jobReadNeeds,
			Args: []spec.Arg{{Name: "name", Help: "Job name", Required: true}},
			Options: slices.Concat(ConnectOptions(), writeOptions(), []spec.Option{
				{Name: optEnabled, Type: spec.TypeBool, Help: "Enable the job; --no-enabled disables it"},
				{Name: optNewName, Type: spec.TypeString, Help: "Rename the job to this"},
			}),
			Class: spec.ClassAdmin,
			Run:   d.jobSet,
			Examples: []string{
				"gossms job set \"Nightly ETL\" --no-enabled -p dev --allow admin --dry-run",
				"gossms job set \"Nightly ETL\" --no-enabled -p dev --allow admin",
				"gossms job set \"Nightly ETL\" --new-name \"Nightly load\" --enabled -p dev --allow admin",
			},
		},
		{
			Path:    []string{"job", "delete"},
			Summary: "Delete an Agent job, with its steps, its run history and the schedules only it uses",
			Description: "EXEC msdb.dbo.sp_delete_job, through gosmo. There is no undo: the steps, the run history and " +
				"every schedule no other job uses go with the job, and a run under way is ended. --confirm must repeat " +
				"the name exactly as given (exit 7 without), before connecting. The job is read first: missing is exit " +
				"8. The record is the job as it stood, the set schedules those attached to it (deleted_with_job: no " +
				"other job uses it), and deleted whether it is gone when read back; --dry-run prints the statement " +
				"instead. Works with Agent stopped. Needs --allow admin, and sysadmin or an Agent role on a job the " +
				"login owns. " + jobReadNeeds,
			Args: []spec.Arg{{Name: "name", Help: "Job name", Required: true}},
			Options: slices.Concat(ConnectOptions(), writeOptions(), []spec.Option{
				{Name: optConfirm, Type: spec.TypeString, Help: "The job's name again, exactly as given: accepts the delete"},
			}),
			Class: spec.ClassAdmin,
			Run:   d.jobDelete,
			Examples: []string{
				"gossms job delete \"Old ETL\" --confirm \"Old ETL\" -p dev --allow admin --dry-run",
				"gossms job delete \"Old ETL\" --confirm \"Old ETL\" -p dev --allow admin",
			},
		},
	}
}

// jobChangeError is applyWrite's error for sp_update_job and sp_delete_job,
// with msdb's refusals in the job commands' codes.
func jobChangeError(err error) error {
	oe, ok := errors.AsType[*output.Error](err)
	if !ok || oe.SQL == nil {
		return err
	}
	switch oe.SQL.Number {
	case msgJobIdentifier:
		oe.Code, oe.Hint = output.CodeNotFound, "It went after it was read: gossms job list lists the jobs."
	case msgJobNameTaken:
		oe.Code, oe.Hint = output.CodeUsageError, "Choose another name: a job the login cannot see may have this one."
	case msgJobFromMSX:
		oe.Code, oe.Hint = output.CodeBlocked, "A master server (MSX) sent this job: change or delete it there."
	}
	if oe.Code == output.CodePermissionDenied {
		oe.Hint = "Changing or deleting a job needs sysadmin, or SQLAgentUserRole for a job the login owns; " +
			"SQLAgentOperatorRole may only enable or disable another's, with no rename in the same call."
	}
	return oe
}

// --- job set ----------------------------------------------------------------

// jobChanges is what job set's options ask for.
func jobChanges(inv *spec.Invocation) (gosmo.JobChanges, error) {
	var ch gosmo.JobChanges
	if inv.Given[optEnabled] {
		ch.Enabled = new(inv.Values[optEnabled].(bool))
	}
	if inv.Given[optNewName] {
		// msdb trims the name, and takes an empty one as "no change".
		name := strings.Trim(inv.Values[optNewName].(string), " ")
		if name == "" {
			return ch, usageError("--new-name is empty", "Give the job's new name, or leave --new-name out.")
		}
		if n := len(utf16.Encode([]rune(name))); n > maxSysname {
			return ch, usageError(fmt.Sprintf("--new-name is %d characters long: a job's name has at most %d", n, maxSysname), "")
		}
		ch.Name = &name
	}
	if ch == (gosmo.JobChanges{}) {
		return ch, usageError("job set: nothing to change", "Give at least one of --enabled, --no-enabled and --new-name.")
	}
	return ch, nil
}

func (d Deps) jobSet(ctx context.Context, inv *spec.Invocation) (*output.Result, error) {
	ch, err := jobChanges(inv)
	if err != nil {
		return nil, err
	}
	res := &output.Result{}
	sc, err := d.connectGated(ctx, inv, res)
	if err != nil {
		return res, err
	}
	defer sc.Close()

	j, err := findJob(ctx, sc.Server, inv.Args[0])
	if err != nil {
		return res, err
	}
	was := *j // Alter updates j's own fields as it succeeds.
	res.Fields = []output.Field{{Key: "job", Value: was.Name}, {Key: "jobId", Value: was.JobID},
		{Key: "state", Value: jobStateName(was.CurrentState)}}
	if ch.Name != nil {
		if was.IsSystem() {
			return res, output.NewError(output.CodeBlocked,
				gosmo.QuoteName(was.Name)+" is one of SQL Server's own jobs: job set does not rename one", "")
		}
		// Found under the new name, the job itself is a change of case.
		switch taken, err := sc.Server.JobByName(ctx, *ch.Name); {
		case err == nil && taken.JobID != was.JobID:
			return res, usageError(fmt.Sprintf("a job named %s already exists", gosmo.QuoteName(taken.Name)), "Choose another name.")
		case err != nil && !errors.Is(err, gosmo.ErrNotFound):
			return res, jobReadError(err)
		}
	}
	if running, known := was.CurrentState.Running(); running && known && ch.Enabled != nil && !*ch.Enabled {
		res.Warnings = append(res.Warnings, fmt.Sprintf("the job is running: disabling it does not end the run (gossms job stop %q does)", was.Name))
	}

	if err := applyWrite(ctx, inv, res, func(ctx context.Context) error { return j.Alter(ctx, ch) }); err != nil {
		return res, jobChangeError(err)
	}
	names := []string{"option", "current", "new"}
	set := output.Set{Name: "planned_change"}
	now := &was
	if !dryRun(inv) {
		names, set.Name = []string{"option", "before", "requested", "after"}, "change"
		name := was.Name
		if ch.Name != nil {
			name = *ch.Name
		}
		if now, err = sc.Server.JobByName(ctx, name); err != nil {
			e := jobReadError(err)
			e.Message = "the job was changed, but could not be read back: " + e.Message
			return res, e
		}
	}
	for _, n := range names {
		set.Columns = append(set.Columns, output.Column{Name: n, Type: "nvarchar(128)"})
	}
	add := func(option, before, requested, after string) {
		row := []*string{ptr(option), ptr(before), ptr(requested)}
		if !dryRun(inv) {
			row = append(row, ptr(after))
			if after != requested {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s is %s, not the %s requested.", option, after, requested))
			}
		}
		set.Rows = append(set.Rows, row)
	}
	if ch.Enabled != nil {
		add(optEnabled, boolText(was.IsEnabled), boolText(*ch.Enabled), boolText(now.IsEnabled))
	}
	if ch.Name != nil {
		add("name", was.Name, *ch.Name, now.Name)
	}
	set.TotalRowCount = len(set.Rows)
	res.Sets = []output.Set{set}
	return res, nil
}

// --- job delete -------------------------------------------------------------

// jobDeleteConfirmed is job delete's --confirm check, before connecting: it
// must repeat the name exactly as given, else BLOCKED.
func jobDeleteConfirmed(inv *spec.Invocation) error {
	name := inv.Args[0]
	confirm, _ := inv.Values[optConfirm].(string)
	if confirm == name {
		return nil
	}
	msg := "job delete deletes " + gosmo.QuoteName(name) + " and its run history"
	if inv.Given[optConfirm] {
		msg += fmt.Sprintf("; --confirm %q is not the job's name as given", confirm)
	}
	return output.NewError(output.CodeBlocked, msg, fmt.Sprintf("Add --confirm %q to accept it.", name))
}

func (d Deps) jobDelete(ctx context.Context, inv *spec.Invocation) (*output.Result, error) {
	if err := jobDeleteConfirmed(inv); err != nil {
		return nil, d.confirmRefusal(inv, err)
	}
	res := &output.Result{}
	sc, err := d.connectGated(ctx, inv, res)
	if err != nil {
		return res, err
	}
	defer sc.Close()

	j, err := findJob(ctx, sc.Server, inv.Args[0])
	if err != nil {
		return res, err
	}
	last := output.Field{Key: "lastRun", Null: true}
	if !j.LastRunDate.IsZero() {
		last = output.Field{Key: "lastRun", Value: gridTime(j.LastRunDate)}
	}
	res.Fields = []output.Field{
		{Key: "job", Value: j.Name}, {Key: "jobId", Value: j.JobID}, {Key: "enabled", Value: boolText(j.IsEnabled)},
		{Key: "category", Value: j.Category}, {Key: "owner", Value: j.OwnerLoginName, Null: j.OwnerLoginName == ""},
		{Key: "state", Value: jobStateName(j.CurrentState)}, last,
	}
	if j.IsSystem() {
		res.Warnings = append(res.Warnings, gosmo.QuoteName(j.Name)+" is one of SQL Server's own jobs: nothing in gossms recreates it")
	}
	if running, known := j.CurrentState.Running(); running && known {
		res.Warnings = append(res.Warnings, "the job is running: deleting it ends the run")
	}
	if set, err := deletedSchedules(ctx, j); err != nil {
		res.Warnings = append(res.Warnings, "which schedules go with the job was not read: "+err.Error())
	} else {
		res.Sets = []output.Set{set}
	}

	if err := applyWrite(ctx, inv, res, func(ctx context.Context) error { return j.Drop(ctx) }); err != nil {
		return res, jobChangeError(err)
	}
	if dryRun(inv) {
		return res, nil
	}
	deleted := output.Field{Key: "deleted", Value: "true"}
	switch _, err := sc.Server.JobByName(ctx, j.Name); {
	case err == nil:
		deleted.Value = "false"
		res.Warnings = append(res.Warnings, gosmo.QuoteName(j.Name)+" is still in msdb after the delete.")
	case !errors.Is(err, gosmo.ErrNotFound):
		deleted = output.Field{Key: "deleted", Null: true}
		res.Warnings = append(res.Warnings, "Whether the job is gone was not read back: "+err.Error())
	}
	res.Fields = append(res.Fields, deleted)
	return res, nil
}

// deletedSchedules is the set schedules of job delete: j's schedules, and
// whether each goes with it — sp_delete_job deletes one no other job uses.
func deletedSchedules(ctx context.Context, j *gosmo.Job) (output.Set, error) {
	set := output.Set{Name: "schedules", Columns: []output.Column{
		{Name: "schedule_id", Type: "int"}, {Name: "name", Type: "nvarchar(128)"}, {Name: "deleted_with_job", Type: "bit"},
	}}
	schedules, err := j.Schedules(ctx)
	if err != nil {
		return set, err
	}
	for _, s := range schedules {
		users, err := s.Jobs(ctx)
		if err != nil {
			return set, err
		}
		shared := slices.ContainsFunc(users, func(u *gosmo.Job) bool { return u.JobID != j.JobID })
		set.Rows = append(set.Rows, []*string{ptr(fmt.Sprint(s.ID)), ptr(s.Name), bitCell(!shared)})
	}
	set.TotalRowCount = len(set.Rows)
	return set, nil
}
