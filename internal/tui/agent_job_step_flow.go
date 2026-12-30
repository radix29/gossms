package tui

import (
	"fmt"
	"slices"
	"strconv"
)

// agent_job_step_flow.go is what a job step does when it succeeds or fails, kept
// as a reference to the step it goes to. msdb stores a number, and every insert,
// delete and move on the page renumbers.

// goToStepAction is sp_add_jobstep's action code for "go to step N", and
// goToNextAction its "go to the next step".
const (
	goToNextAction = 3
	goToStepAction = 4
)

// jobStepOnActionItems are the on-success/on-failure choices that name no step, in
// sp_add_jobstep's encoding: index i is action i+1.
var jobStepOnActionItems = []string{
	"Quit the job reporting success",
	"Quit the job reporting failure",
	"Go to the next step",
}

// jobStepFlow is one side of a step's flow: an action code, and the step a
// goToStepAction goes to.
type jobStepFlow struct {
	action int
	target *jobStepEdit

	// stepID is on_success_step_id or on_fail_step_id as loaded, for a flow
	// without a target: unused by the other actions, or naming no step of the job.
	stepID int
}

// resolve is f as msdb leaves it once the page's deletions are applied:
// sp_delete_jobstep turns a "go to" the deleted step into quit, the action code
// for the side f is on.
func (f jobStepFlow) resolve(quit int) jobStepFlow {
	if f.action == goToStepAction && f.target != nil && f.target.Removing {
		return jobStepFlow{action: quit}
	}
	return f
}

// atEnd is f as the last step is written: there is no next step to go to, and
// Agent fails a job sent to one ("tried to run a non-existent step") after every
// step succeeded. quit is as in resolve.
func (f jobStepFlow) atEnd(quit int) jobStepFlow {
	if f.action == goToNextAction {
		return jobStepFlow{action: quit}
	}
	return f
}

// markLastJobStep sets last on the steps about to be written. Set then and not as
// the list is edited, so that a step added after it still follows it.
func markLastJobStep(edits []*jobStepEdit) {
	last := true
	for _, e := range slices.Backward(edits) {
		e.last = last && !e.Removing
		last = last && e.Removing
	}
}

// lastJobStepNote is under both step lists.
const lastJobStepNote = `The last step has no next step: "Go to the next step" is saved there as quitting, with success on success and with failure on failure.`

// send is the action and step id to write, number giving each step's number at
// that point. A target it has none for (0) is not on the server yet: that side
// goes to the next step until applyJobSteps can name it.
func (f jobStepFlow) send(number func(*jobStepEdit) int) (action, stepID int) {
	if f.action != goToStepAction || f.target == nil {
		return f.action, f.stepID
	}
	if n := number(f.target); n > 0 {
		return goToStepAction, n
	}
	return goToNextAction, 0
}

// linkJobStepFlows points the loaded steps' flows at the steps they number.
func linkJobStepFlows(loaded []*jobStepEdit) {
	byID := make(map[int]*jobStepEdit, len(loaded))
	for _, e := range loaded {
		byID[e.orig.StepID] = e
	}
	for _, e := range loaded {
		for _, f := range []*jobStepFlow{&e.onSuccess, &e.origOnSuccess, &e.onFail, &e.origOnFail} {
			if t := byID[f.stepID]; f.action == goToStepAction && t != nil {
				*f = jobStepFlow{action: goToStepAction, target: t}
			}
		}
	}
}

// jobStepNumber is e's number among steps, the page's list in order; 0 when it is
// not there.
func jobStepNumber(steps []*jobStepEdit, e *jobStepEdit) int { return slices.Index(steps, e) + 1 }

// jobStepFlowText is an On Success/On Failure cell. Shorter than the dialog's
// wording, whose "Quit the job reporting ..." loses its last word, the one that
// matters, at the grid's right edge.
func jobStepFlowText(steps []*jobStepEdit, f jobStepFlow) string {
	switch f.action {
	case 1:
		return "Quit with success"
	case 2:
		return "Quit with failure"
	case goToNextAction:
		return "Go to the next step"
	case goToStepAction:
		if f.target != nil {
			return "Go to step " + strconv.Itoa(jobStepNumber(steps, f.target))
		}
		return "Go to step " + strconv.Itoa(f.stepID)
	}
	return strconv.Itoa(f.action)
}

// jobStepFlowChoices is the dialog's action dropdown for step self, as in SSMS: the
// three plain actions, then every other step. cur is what it opens on, at index
// selected, and is a choice of its own when nothing else stands for it.
func jobStepFlowChoices(steps []*jobStepEdit, self *jobStepEdit, cur jobStepFlow) (items []string, flows []jobStepFlow, selected int) {
	for i, label := range jobStepOnActionItems {
		items = append(items, label)
		flows = append(flows, jobStepFlow{action: i + 1})
	}
	for i, e := range steps {
		if e == self { // msdb refuses a step that goes to itself (Msg 14235)
			continue
		}
		items = append(items, fmt.Sprintf("Go to step: [%d] %s", i+1, e.name))
		flows = append(flows, jobStepFlow{action: goToStepAction, target: e})
	}
	selected = slices.IndexFunc(flows, func(f jobStepFlow) bool {
		return f.action == cur.action && f.target == cur.target
	})
	if selected < 0 {
		selected = len(flows)
		items = append(items, jobStepFlowText(steps, cur))
		flows = append(flows, cur)
	}
	// Kept whole, so that an OK which leaves the choice alone is not a change.
	flows[selected] = cur
	return items, flows, selected
}
