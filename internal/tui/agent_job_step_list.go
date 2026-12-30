package tui

import (
	"strconv"

	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// agent_job_step_list.go is the "Job step list" shared by Job Properties' Steps
// page and New Job's: the grid, its buttons, and the way into JobStepDialog,
// where a step is added and edited.

var jobStepListCols = []string{"Step", "Name", "Type", "On Success", "On Failure"}

// jobStepListSpec is what differs between the two pages.
type jobStepListSpec struct {
	jobName   func() string
	server    string
	dbNames   []string
	collation string // msdb's, which holds the steps
	loaded    []*jobStepEdit

	// number is the Step cell of the step at row i.
	number func(i int, e *jobStepEdit) string
}

type jobStepList struct {
	app  *App
	spec jobStepListSpec

	edits   *propsheet.PendingEdits[*jobStepEdit]
	grid    *controls.DataGrid
	gridRow *propsheet.GridRow
	hint    *propsheet.HintRow
	move    func(delta int) bool
}

func newJobStepList(app *App, spec jobStepListSpec) *jobStepList {
	l := &jobStepList{
		app: app, spec: spec,
		edits: newJobStepEdits(spec.collation, spec.loaded),
		grid:  controls.NewDataGrid(),
		hint:  propsheet.Hint(),
	}
	l.grid.SetData(jobStepListCols, l.rows())
	l.grid.OnSelectRow = func(int) { l.hint.Clear() }

	l.gridRow = propsheet.NewGridRow(l.grid, 16)
	// Enter and double-click work on a page the login cannot write too: the
	// dialog is where a step's command is read.
	l.gridRow.SetOnActivate(func(int) { l.edit() })
	l.gridRow.DirtyFn = func() bool { return reorderedStepIDs(l.edits.All()) != nil || l.edits.Dirty() }
	l.gridRow.ValidateFn = func() error { return jobStepNamesRefusal(spec.collation, l.edits) }
	l.gridRow.RevertFn = func() {
		l.edits.Revert()
		l.hint.Clear()
		resetGrid(l.grid, jobStepListCols, l.rows(), 0)
	}

	nothing := func() {} // no detail rows to commit or show
	l.move = propsheet.BindGridMove(l.grid, jobStepListCols, l.rows, nothing, nothing,
		func(from, to int) bool {
			vis := l.edits.Visible()
			// Swap in the model, not its projection without pending removals.
			l.edits.Swap(vis[from], vis[to])
			return true
		})
	return l
}

func (l *jobStepList) rows() [][]string {
	vis := l.edits.Visible()
	out := make([][]string, len(vis))
	for i, e := range vis {
		out[i] = []string{l.spec.number(i, e), e.name, e.subsystem,
			jobStepActionText(e.onSuccessAction, e.onSuccessStepID),
			jobStepActionText(e.onFailAction, e.onFailStepID)}
	}
	return out
}

// jobStepActionText is an On Success/On Failure cell for a sysjobsteps action
// code and its "go to" step. Shorter than jobStepOnActionItems, whose "Quit the
// job reporting ..." loses its last word, the one that matters, at the grid's
// right edge.
func jobStepActionText(action, stepID int) string {
	switch action {
	case 1:
		return "Quit with success"
	case 2:
		return "Quit with failure"
	case 3:
		return "Go to the next step"
	case 4:
		return "Go to step " + strconv.Itoa(stepID)
	}
	return strconv.Itoa(action)
}

// selected is the step under the cursor, nil in an empty grid.
func (l *jobStepList) selected() *jobStepEdit {
	vis := l.edits.Visible()
	i := l.grid.SelectedRow()
	if i < 0 || i >= len(vis) {
		return nil
	}
	return vis[i]
}

// buttons are New, Edit, Delete and the two moves. A page's own go after them.
func (l *jobStepList) buttons() []*widgets.Button {
	return []*widgets.Button{
		widgets.NewButton("New...", l.add),
		widgets.NewButton("Edit...", l.edit),
		widgets.NewButton("Delete", l.remove),
		widgets.NewButton("Move Up", func() { l.moveSelected(-1) }),
		widgets.NewButton("Move Down", func() { l.moveSelected(1) }),
	}
}

// add opens the dialog on a new step, listed last once OK takes it.
func (l *jobStepList) add() {
	l.hint.Clear()
	e := newJobStepEdit()
	l.open(e, "New Job Step", func(read func(*jobStepEdit)) error {
		read(e)
		l.edits.Add(e)
		if err := jobStepNamesRefusal(l.spec.collation, l.edits); err != nil {
			l.edits.Remove(e)
			return err
		}
		resetGrid(l.grid, jobStepListCols, l.rows(), len(l.edits.Visible())-1)
		return nil
	})
}

// edit opens the dialog on the selected step.
func (l *jobStepList) edit() {
	e := l.selected()
	if e == nil {
		l.hint.Set("Select a step in the grid above to edit it.")
		return
	}
	l.hint.Clear()
	l.open(e, "Job Step Properties - "+e.name, func(read func(*jobStepEdit)) error {
		saved := *e
		read(e)
		if err := jobStepNamesRefusal(l.spec.collation, l.edits); err != nil {
			*e = saved
			return err
		}
		redrawGrid(l.grid, jobStepListCols, l.rows())
		return nil
	})
}

func (l *jobStepList) open(e *jobStepEdit, title string, save func(read func(*jobStepEdit)) error) {
	readOnly := ""
	switch {
	case l.grid.BrowseOnly(): // the page is read-only; its own note says why
		readOnly = "This job's steps are read-only for this login."
	case !e.editable():
		readOnly = e.subsystem + " steps are shown read-only: only T-SQL steps can be edited here."
	}
	l.app.jobStepDialog().show(jobStepDialogSpec{
		title: title, job: l.spec.jobName(), server: l.spec.server,
		step: e, dbNames: l.spec.dbNames, readOnly: readOnly, save: save,
	})
}

func (l *jobStepList) remove() {
	e := l.selected()
	if e == nil {
		l.hint.Set("Select a step in the grid above to delete it.")
		return
	}
	l.hint.Clear()
	l.edits.Remove(e)
	resetGrid(l.grid, jobStepListCols, l.rows(), 0)
}

func (l *jobStepList) moveSelected(delta int) {
	if l.move(delta) {
		l.hint.Clear()
		return
	}
	if e := l.selected(); e == nil {
		l.hint.Set("Select a step in the grid above to move it.")
	} else {
		l.hint.Set("Step " + e.name + " is already " + map[int]string{-1: "first", 1: "last"}[delta] + ".")
	}
}

// newJobStepEdits is the list's pending edits. collation decides whether two
// names are one: msdb's, which holds the steps.
func newJobStepEdits(collation string, loaded []*jobStepEdit) *propsheet.PendingEdits[*jobStepEdit] {
	return newPendingEdits(collation, loaded,
		func(e *jobStepEdit) string { return e.name }, (*jobStepEdit).changed, (*jobStepEdit).reset)
}

// jobStepNamesRefusal is the check of the steps' names, made when the dialog's OK
// adds or renames one and again by the page's Validate: sp_add_jobstep and
// sp_update_jobstep refuse a name the job already has — in New Job after the job
// and the steps before it were created.
func jobStepNamesRefusal(collation string, edits *propsheet.PendingEdits[*jobStepEdit]) error {
	return pendingRefusal(collation, edits, "step", func(e *jobStepEdit) string { return e.origName })
}
