package tui

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

// unchangedDatabaseItem is the Database dropdown's leading sentinel, selected
// when database_name isn't listable: NULL (every non-T-SQL step) or a
// dropped/renamed database. Without it, indexOf's 0 would select the first
// database and write it back. Maps to "", which gosmo reads as "leave it".
const unchangedDatabaseItem = "(unchanged)"

// defaultDatabaseItem is a new step's counterpart: it has nothing to leave
// alone, so it means "omit @database_name" and let sp_add_jobstep default.
const defaultDatabaseItem = "(default)"

// jobStepEdit tracks one Steps row's pending state: a changed existing step, a
// new step (IsNew), or an existing step pending Delete. orig is nil for new
// steps; Update and Delete need a real *gosmo.JobStep.
type jobStepEdit struct {
	orig *gosmo.JobStep
	propsheet.PendingState

	last bool // see markLastJobStep

	subsystem      string
	proxy          jobStepProxy
	successCode    int // the exit code a CmdExec step succeeds with
	name           string
	database       string
	command        string
	onSuccess      jobStepFlow
	onFail         jobStepFlow
	retryAttempts  int
	retryInterval  int
	outputFileName string

	origSubsystem      string
	origProxy          jobStepProxy
	origSuccessCode    int
	origName           string
	origDatabase       string
	origCommand        string
	origOnSuccess      jobStepFlow
	origOnFail         jobStepFlow
	origRetryAttempts  int
	origRetryInterval  int
	origOutputFileName string
}

// newJobStepEdit is a step not yet added, with the defaults SSMS gives one: on to
// the next step on success, quit the job reporting failure otherwise.
func newJobStepEdit() *jobStepEdit {
	return &jobStepEdit{IsNew: true, subsystem: tsqlSubsystem, origSubsystem: tsqlSubsystem,
		onSuccess: jobStepFlow{action: goToNextAction}, onFail: jobStepFlow{action: 2}}
}

// jobStepEditFromStep is s as loaded; linkJobStepFlows then finds the steps it
// goes to.
func jobStepEditFromStep(s *gosmo.JobStep) *jobStepEdit {
	onSuccess := jobStepFlow{action: s.OnSuccessAction, stepID: s.OnSuccessStepID}
	onFail := jobStepFlow{action: s.OnFailAction, stepID: s.OnFailStepID}
	subsystem := canonicalSubsystem(s.Subsystem)
	proxy := jobStepProxy{name: s.ProxyName}
	if s.HasHiddenProxy() {
		proxy.hiddenID = s.ProxyID
	}
	return &jobStepEdit{
		orig: s, subsystem: subsystem, proxy: proxy, successCode: s.CmdExecSuccessCode,
		origSubsystem: subsystem, origProxy: proxy, origSuccessCode: s.CmdExecSuccessCode,
		name: s.Name, database: s.Database, command: s.Command,
		onSuccess: onSuccess, onFail: onFail,
		retryAttempts: s.RetryAttempts, retryInterval: s.RetryInterval, outputFileName: s.OutputFileName,
		origName: s.Name, origDatabase: s.Database, origCommand: s.Command,
		origOnSuccess: onSuccess, origOnFail: onFail,
		origRetryAttempts: s.RetryAttempts, origRetryInterval: s.RetryInterval, origOutputFileName: s.OutputFileName,
	}
}

// editable reports whether the dialog may write the step back: the types it has
// the fields for (editableSubsystems). An SSIS or replication step's command is
// arguments its own tool composes.
func (e *jobStepEdit) editable() bool {
	return e.IsNew || slices.Contains(editableSubsystems, e.subsystem)
}

// executionChanged reports a change to what JobStep.Alter leaves alone or msdb
// checks along with it: these go through Redefine.
func (e *jobStepEdit) executionChanged() bool {
	return e.subsystem != e.origSubsystem || e.proxy != e.origProxy || e.successCode != e.origSuccessCode
}

// successFlow and failFlow are what the step does once the page is applied.
func (e *jobStepEdit) successFlow() jobStepFlow { return e.onSuccess.resolve(1) }
func (e *jobStepEdit) failFlow() jobStepFlow    { return e.onFail.resolve(2) }

// sentFlow is both as sent to the server; see jobStepFlow.send and atEnd.
func (e *jobStepEdit) sentFlow(number func(*jobStepEdit) int) (onSuccess, onSuccessStepID, onFail, onFailStepID int) {
	success, fail := e.successFlow(), e.failFlow()
	if e.last {
		success, fail = success.atEnd(1), fail.atEnd(2)
	}
	onSuccess, onSuccessStepID = success.send(number)
	onFail, onFailStepID = fail.send(number)
	return
}

// goesPastTheEnd reports a last step that goes to the next one.
func (e *jobStepEdit) goesPastTheEnd() bool {
	return e.last && (e.successFlow().action == goToNextAction || e.failFlow().action == goToNextAction)
}

func (e *jobStepEdit) changed() bool {
	return e.executionChanged() || e.name != e.origName || e.database != e.origDatabase || e.command != e.origCommand ||
		e.onSuccess != e.origOnSuccess || e.onFail != e.origOnFail ||
		e.retryAttempts != e.origRetryAttempts || e.retryInterval != e.origRetryInterval ||
		e.outputFileName != e.origOutputFileName
}

// reset undoes every change changed reports.
func (e *jobStepEdit) reset() {
	e.subsystem, e.proxy, e.successCode = e.origSubsystem, e.origProxy, e.origSuccessCode
	e.name, e.database, e.command = e.origName, e.origDatabase, e.origCommand
	e.onSuccess, e.onFail = e.origOnSuccess, e.origOnFail
	e.retryAttempts, e.retryInterval, e.outputFileName = e.origRetryAttempts, e.origRetryInterval, e.origOutputFileName
}

// request is the step to write, number giving each step's number on the server at
// that point; see jobStepFlow.send.
func (e *jobStepEdit) request(number func(*jobStepEdit) int) gosmo.JobStepDefinition {
	onSuccess, onSuccessStepID, onFail, onFailStepID := e.sentFlow(number)
	return gosmo.JobStepDefinition{
		Name: e.name, Subsystem: cmp.Or(e.subsystem, tsqlSubsystem), Command: e.command, Database: e.database,
		OnSuccessAction: onSuccess, OnSuccessStepID: onSuccessStepID,
		OnFailAction: onFail, OnFailStepID: onFailStepID,
		RetryAttempts: e.retryAttempts, RetryInterval: e.retryInterval, OutputFileName: e.outputFileName,
		ProxyName: e.proxy.name, ProxyID: e.proxy.hiddenID, CmdExecSuccessCode: e.successCode,
	}
}

// redefinition is request for JobStep.Redefine, which writes every column: those
// the dialog does not show come from stored, the step as the server has it.
func (e *jobStepEdit) redefinition(number func(*jobStepEdit) int, stored *gosmo.JobStep) gosmo.JobStepDefinition {
	def := e.request(number)
	def.Flags = jobStepFlagsFor(stored.Flags, e.origSubsystem, e.subsystem)
	def.AdditionalParameters, def.Server = stored.AdditionalParameters, stored.Server
	def.DatabaseUserName, def.OSRunPriority = stored.DatabaseUserName, stored.OSRunPriority
	return def
}

// goesToUnplaced reports whether the step goes to one number has none for: a new
// step not added yet, which no request can name.
func (e *jobStepEdit) goesToUnplaced(number func(*jobStepEdit) int) bool {
	return slices.ContainsFunc([]jobStepFlow{e.successFlow(), e.failFlow()}, func(f jobStepFlow) bool {
		return f.target != nil && number(f.target) == 0
	})
}

// loosenedByDelete reports whether deletes made msdb lose where the step goes.
// sp_delete_jobstep renumbers the references past the deleted step, and then
// turns every one equal to its number into quit: the step after it has that number
// by then, so a reference to that step goes too.
func (e *jobStepEdit) loosenedByDelete(deletes []*jobStepEdit) bool {
	return slices.ContainsFunc([]jobStepFlow{e.successFlow(), e.failFlow()}, func(f jobStepFlow) bool {
		return f.target != nil && !f.target.IsNew && slices.ContainsFunc(deletes, func(d *jobStepEdit) bool {
			return d.orig.StepID == f.target.orig.StepID-1
		})
	})
}

// jobStepWritePlan is the pending writes, split into apply's passes.
type jobStepWritePlan struct {
	updates []*jobStepEdit
	deletes []*jobStepEdit
	adds    []*jobStepEdit
}

// planJobStepWrites splits edits into updates, deletes, adds, because
// sp_delete_jobstep renumbers every later step down by one.
//
// Updates first, while loaded step_ids are valid. Deletes in descending step_id
// order, so each renumbers only steps already handled (ascending makes the second
// delete hit a shifted id). Adds last, in page order: each then goes in at its
// place on the page, everything ahead of it being there already.
//
// editable() is implied by changed() (the panel won't copy onto another
// subsystem's step) but checked again, since this pass would rewrite that step's
// subsystem if that ever changed.
func planJobStepWrites(edits []*jobStepEdit) jobStepWritePlan {
	var plan jobStepWritePlan
	for _, e := range edits {
		switch {
		case e.Removing:
			// Added and removed in one sitting: never on the server.
			if !e.IsNew {
				plan.deletes = append(plan.deletes, e)
			}
		case e.IsNew:
			plan.adds = append(plan.adds, e)
		case e.editable() && e.changed():
			plan.updates = append(plan.updates, e)
		}
	}
	slices.SortFunc(plan.deletes, func(a, b *jobStepEdit) int {
		return b.orig.StepID - a.orig.StepID
	})
	return plan
}

// reorderedStepIDs is the order ReorderSteps needs once the updates and deletes
// ran: the step ids the surviving steps then have, in page order. They hold 1..k
// in their original order, deletes having closed the gaps. New steps are not in
// it: they are inserted afterwards, each at its place.
//
// Returns nil when already in order.
func reorderedStepIDs(edits []*jobStepEdit) []int {
	surviving := slices.DeleteFunc(slices.Clone(edits), func(e *jobStepEdit) bool { return e.Removing || e.IsNew })
	byStepID := slices.Clone(surviving)
	slices.SortFunc(byStepID, func(a, b *jobStepEdit) int { return a.orig.StepID - b.orig.StepID })
	if slices.Equal(surviving, byStepID) {
		return nil
	}
	return slicex.Map(surviving, func(e *jobStepEdit) int { return jobStepNumber(byStepID, e) })
}

// pageJobSteps is the Steps page: the job step list (jobStepList), whose steps
// are added and edited in JobStepDialog, plus Start at Step.
//
// Every step is listed, with a Type column; one of a type outside
// editableSubsystems opens read-only (jobStepPanel.read refuses to copy onto it,
// keeping it out of apply).
func pageJobSteps(d *PropDialog, sc *db.ServerConn, jobName *string) propPage {
	return propPage{
		title: "Steps",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			j, err := findAgentJob(ctx, sc, *jobName)
			if err != nil {
				return nil, nil, err
			}
			steps, err := j.Steps(ctx)
			if err != nil {
				return nil, nil, err
			}
			dbNames, err := databaseNames(ctx, sc)
			if err != nil {
				return nil, nil, err
			}

			types, err := loadJobStepTypes(ctx, sc)
			if err != nil {
				return nil, nil, err
			}

			list := newJobStepList(d.app, jobStepListSpec{
				jobName: func() string { return *jobName }, server: sc.Opts.Server,
				dbNames: dbNames, types: types, collation: msdbCollation(ctx, sc),
				loaded: slicex.Map(steps, jobStepEditFromStep),
			})

			statusRow := propsheet.Static("Last action", "")
			startBtn := d.asyncStatusButtonFor("Start at Step", statusRow, "Starting...", func() (statusActionFunc, error) {
				e := list.selected()
				if e == nil || e.IsNew {
					return nil, fmt.Errorf("select an existing step first")
				}
				// The name the server has: a rename may be pending.
				job, step := *jobName, e.origName
				return func(ctx context.Context) (string, error) {
					j, err := findAgentJob(ctx, sc, job)
					if err != nil {
						return "", err
					}
					if err := j.Start(ctx, step); err != nil {
						return "", err
					}
					return "Job started at step " + step, nil
				}, nil
			})

			f := propsheet.NewForm(
				propsheet.Section("Job step list"),
				list.gridRow,
				propsheet.Buttons(append(list.buttons(), startBtn)...),
				list.hint,
				statusRow,
				propsheet.Note("Enter or a double-click opens a step. T-SQL, CmdExec and PowerShell steps can be edited here; the others open read-only."),
				propsheet.Note(lastJobStepNote),
			)

			// One transaction: a pass failing part-way would otherwise
			// leave the earlier ones stored, and a delete renumbers the steps
			// the page still shows. sp_update/add/delete_jobstep run and roll
			// back cleanly inside one (probed on 13, 14 and 17); the reorder's
			// own BEGIN/COMMIT batch nests in it.
			apply := func(ctx context.Context) error {
				return sc.Server.InTransaction(ctx, func(ctx context.Context) error {
					return applyJobSteps(ctx, sc, *jobName, list.edits.All())
				})
			}
			return f, apply, nil
		},
	}
}

// applyJobSteps is the Steps page's Apply inside its transaction: updates,
// deletes, the reorder of the steps that remain, then the new ones, each inserted
// at its place. Appending them and reordering would list them back from the
// server, which Script Changes, running nothing, cannot. "Go to step" numbers
// follow by themselves (sp_add_jobstep, sp_delete_jobstep, ReorderSteps), except
// a step going to a new one or loosened by a delete, and a last step not written
// otherwise that goes to the next: those are written at the end.
func applyJobSteps(ctx context.Context, sc *db.ServerConn, jobName string, edits []*jobStepEdit) error {
	j, err := findAgentJob(ctx, sc, jobName)
	if err != nil {
		return err
	}
	// Existing steps need a fresh *gosmo.JobStep fetched under j's
	// current name: Update/Delete capture the job name at
	// load, which a same-Apply rename makes stale. Fetched lazily,
	// once.
	var freshSteps []*gosmo.JobStep
	freshStep := func(stepID int) (*gosmo.JobStep, error) {
		if freshSteps == nil {
			var err error
			freshSteps, err = j.Steps(ctx)
			if err != nil {
				return nil, err
			}
		}
		for _, s := range freshSteps {
			if s.StepID == stepID {
				return s, nil
			}
		}
		return nil, fmt.Errorf("gosmo: step %d not found on job %q", stepID, j.Name)
	}
	// Passes and order are planJobStepWrites'.
	plan := planJobStepWrites(edits)
	ids := reorderedStepIDs(edits)
	if len(plan.updates)+len(plan.deletes)+len(plan.adds) == 0 && ids == nil {
		return nil
	}
	markLastJobStep(edits)
	loadedNumber := func(e *jobStepEdit) int {
		if e.IsNew {
			return 0
		}
		return e.orig.StepID
	}
	var rewrite []*jobStepEdit // steps whose flow the server cannot have right until the end
	for _, e := range plan.updates {
		if e.goesToUnplaced(loadedNumber) {
			rewrite = append(rewrite, e)
		}
		step, err := freshStep(e.orig.StepID)
		if err != nil {
			return err
		}
		if e.executionChanged() {
			err = step.Redefine(ctx, e.redefinition(loadedNumber, step))
		} else {
			err = step.Alter(ctx, e.request(loadedNumber))
		}
		if err != nil {
			return err
		}
	}
	for _, e := range plan.deletes {
		step, err := freshStep(e.orig.StepID)
		if err != nil {
			return err
		}
		if err := step.Drop(ctx); err != nil {
			return err
		}
	}
	start := j.StartStepID // what the server has
	if ids != nil {
		// gosmo has the "go to step" references and the start step follow.
		order := func(int) []int { return ids }
		if gosmo.Scripting(ctx) {
			// The server ran none of the above, and a moved step is written back
			// from what is read: its edit would be undone by the script.
			scripted, err := scriptedJobSteps(edits, plan, freshStep)
			if err != nil {
				return err
			}
			err = j.ReorderStepsFrom(ctx, scripted, order)
			if err != nil {
				return err
			}
		} else if err := j.ReorderSteps(ctx, order); err != nil {
			return err
		}
		if i := slices.Index(ids, start); i >= 0 {
			start = i + 1
		}
	}

	// steps is the job's list on the server from here on.
	steps := slices.DeleteFunc(slices.Clone(edits), func(e *jobStepEdit) bool { return e.Removing || e.IsNew })
	number := func(e *jobStepEdit) int { return jobStepNumber(steps, e) }
	for _, e := range steps {
		if (e.loosenedByDelete(plan.deletes) || e.goesPastTheEnd() && !slices.Contains(plan.updates, e)) && !slices.Contains(rewrite, e) {
			rewrite = append(rewrite, e)
		}
	}
	at := 0
	for _, e := range edits {
		if e.Removing {
			continue
		}
		at++
		if !e.IsNew {
			continue
		}
		steps = slices.Insert(steps, at-1, e)
		if e.goesToUnplaced(number) {
			rewrite = append(rewrite, e)
		}
		var err error
		if at == len(steps) {
			_, err = j.AddStep(ctx, e.request(number))
		} else {
			_, err = j.InsertStep(ctx, e.request(number), at)
		}
		if err != nil {
			return err
		}
	}
	for _, e := range rewrite {
		onSuccess, onSuccessStepID, onFail, onFailStepID := e.sentFlow(number)
		if err := j.StepRef(number(e)).SetFlow(ctx, onSuccess, onSuccessStepID, onFail, onFailStepID); err != nil {
			return err
		}
	}
	if want := jobStartStep(edits, steps, j.StartStepID); want != 0 && want != start {
		return j.Alter(ctx, gosmo.JobChanges{StartStepID: &want})
	}
	return nil
}

// scriptedJobSteps is the job's steps as Script Changes' updates and deletes leave
// them, for the reorder scripted next. stored gives a step as the server has it.
func scriptedJobSteps(edits []*jobStepEdit, plan jobStepWritePlan, stored func(stepID int) (*gosmo.JobStep, error)) ([]*gosmo.JobStep, error) {
	left := slices.DeleteFunc(slices.Clone(edits), func(e *jobStepEdit) bool { return e.Removing || e.IsNew })
	slices.SortFunc(left, func(a, b *jobStepEdit) int { return a.orig.StepID - b.orig.StepID })
	number := func(e *jobStepEdit) int { return jobStepNumber(left, e) }
	out := make([]*gosmo.JobStep, len(left))
	for i, e := range left {
		from, err := stored(e.orig.StepID)
		if err != nil {
			return nil, err
		}
		s := *from
		if slices.Contains(plan.updates, e) {
			def := e.redefinition(number, from)
			s.Name, s.Subsystem, s.Command = def.Name, def.Subsystem, def.Command
			s.Database = cmp.Or(def.Database, s.Database) // "" is sent as "keep"
			if e.subsystem != e.origSubsystem {           // as msdb clears them
				if e.subsystem == cmdExecSubsystem {
					s.Database = ""
				}
				if e.subsystem != tsqlSubsystem {
					s.DatabaseUserName = ""
				}
			}
			s.RetryAttempts, s.RetryInterval, s.OutputFileName = def.RetryAttempts, def.RetryInterval, def.OutputFileName
			s.Flags, s.ProxyName, s.ProxyID, s.CmdExecSuccessCode = def.Flags, def.ProxyName, def.ProxyID, def.CmdExecSuccessCode
		}
		s.StepID = i + 1
		s.OnSuccessAction, s.OnSuccessStepID, s.OnFailAction, s.OnFailStepID = e.sentFlow(number)
		out[i] = &s
	}
	return out, nil
}

// jobStartStep is the number, among the steps as applied, of the one the job
// starts at, which was loaded; 0, leaving the number as it is, when that is not
// one of them any more. msdb's add and delete leave start_step_id alone, so it
// names whichever step took the number, and where none did, past the last one,
// the job would fail on a non-existent step: it starts at step 1 then. A job starting at step 1 still does with a new step ahead of it:
// inserted first, it is there to run first.
func jobStartStep(edits, steps []*jobStepEdit, loaded int) int {
	i := slices.IndexFunc(edits, func(e *jobStepEdit) bool { return !e.IsNew && e.orig.StepID == loaded })
	if i < 0 || edits[i].Removing {
		if loaded > max(1, len(steps)) {
			return 1
		}
		return 0
	}
	n := jobStepNumber(steps, edits[i])
	if loaded == 1 && !slices.ContainsFunc(steps[:n-1], func(e *jobStepEdit) bool { return !e.IsNew }) {
		return 1
	}
	return n
}
