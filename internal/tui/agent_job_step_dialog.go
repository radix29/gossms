package tui

import (
	"github.com/radix29/gokit/slicex"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

// agent_job_step_dialog.go is the Job Step Properties dialog, opened over Job
// Properties or New Job from their Steps page, as in SSMS. It writes nothing to
// the server: OK puts the step on the Steps page, whose Apply sends it.

// jobStepDialogSpec is one showing of JobStepDialog.
type jobStepDialogSpec struct {
	title, job string
	sc         *db.ServerConn

	step    *jobStepEdit
	steps   []*jobStepEdit // the page's list with step in its place
	dbNames []string
	types   jobStepTypes

	// readOnly says why the step cannot be edited; "" when it can.
	readOnly string

	// save takes the edited step: read copies the dialog's fields into the step it
	// is given. An error leaves the dialog open, showing it.
	save func(read func(*jobStepEdit)) error

	// neighbor is the step before (-1) or after (1) this one, ready to show; ok is
	// false at the end of the list. nil on a step being added, which has no
	// Previous and Next.
	neighbor func(delta int) (spec func() jobStepDialogSpec, ok bool)
}

// JobStepDialog is the Job Step Properties dialog: General (name, type, run as,
// database, exit code, command) and Advanced (actions, retries, output file).
type JobStepDialog struct {
	*propsheet.PropertySheet
	app *App

	spec  jobStepDialogSpec
	panel *jobStepPanel
	forms []*propsheet.Form

	pageRows [][]propsheet.Row // what each form is made of
}

// NewJobStepDialog creates the dialog and wires its callbacks.
func NewJobStepDialog(app *App) *JobStepDialog {
	d := &JobStepDialog{app: app, PropertySheet: propsheet.NewPropertySheet("Job Step Properties")}
	d.SetScriptChanges(false)
	d.SetApplyButton(false)
	d.SetHints(optionsHints) // no F5 Refresh: the step comes from the Steps page
	// F5 lands here too and gets the same form back, edits kept. A read-only one
	// is made again over the same rows: SetPageForm adds the reason to the form it
	// is given, so one handed back twice would show it twice.
	d.OnLoadPage = func(page, seq int) {
		if d.spec.readOnly != "" {
			d.SetPageReadOnly(page, seq, d.spec.readOnly)
			d.forms[page] = propsheet.NewForm(d.pageRows[page]...)
		}
		d.SetPageForm(page, seq, d.forms[page])
	}
	d.OnOK = d.ok
	d.CanStep = func(delta int) bool {
		_, ok := d.spec.neighbor(delta)
		return ok
	}
	d.OnStep = d.goTo
	return d
}

// show opens the dialog on spec.step, whose fields it copies: the step itself
// changes only in spec.save.
func (d *JobStepDialog) show(spec jobStepDialogSpec) {
	d.load(spec)
	d.Show()
}

// goTo is Previous and Next: the edits go to the Steps page, as OK sends them,
// and the neighbour shows on the same page of the dialog. A step that OK would
// refuse stays.
func (d *JobStepDialog) goTo(delta int) {
	next, ok := d.spec.neighbor(delta)
	if !ok || !d.commit() {
		return
	}
	page := d.CurrentPage()
	// Made after commit: it lists the steps by name.
	d.load(next())
	d.SelectPage(page)
}

// load sets the dialog's contents to spec, every page to be shown afresh.
func (d *JobStepDialog) load(spec jobStepDialogSpec) {
	d.spec = spec
	sentinel := unchangedDatabaseItem
	if spec.step.IsNew || spec.step.origSubsystem != tsqlSubsystem {
		sentinel = defaultDatabaseItem
	}
	d.panel = newJobStepPanel(sentinel, spec.dbNames, spec.types, d.app.cfg.IndentWidth)
	d.panel.choosePackage.OnClick = d.choosePackage
	d.panel.write(spec.step, spec.steps)

	d.pageRows = [][]propsheet.Row{d.panel.generalRows(), d.panel.advancedRows()}
	d.forms = slicex.Map(d.pageRows, func(rows []propsheet.Row) *propsheet.Form { return propsheet.NewForm(rows...) })
	d.SetTitle(spec.title)
	d.SetHeader("Job: "+orDefault(spec.job, "(unnamed)"), "Server: "+spec.sc.Opts.Server)
	d.SetPages([]string{"General", "Advanced"})
	d.SetStepButtons(spec.neighbor != nil)
}

// choosePackage makes the command from a package of the server's catalog.
func (d *JobStepDialog) choosePackage() {
	panel := d.panel
	d.app.chooseSSISPackage(d.spec.sc, func(text string) { d.SetMessage(text, true) }, func(command string) {
		if d.Visible() && d.panel == panel {
			d.SetMessage("", false)
			panel.commandField.Edit(command)
		}
	})
}

func (d *JobStepDialog) ok() {
	if d.commit() {
		d.Dismiss()
	}
}

// commit hands the fields to the Steps page, or says why not and reports false.
// Both forms are checked, not only the pages opened: the sheet holds a form only
// once its page has shown.
func (d *JobStepDialog) commit() bool {
	dirty := d.panel.proxyChanged()
	for i, f := range d.forms {
		dirty = dirty || f.Dirty()
		if err := f.Validate(); err != nil {
			d.SelectPage(i)
			d.SetMessage(err.Error(), true)
			return false
		}
	}
	// An untouched loaded step is left alone: reading the fields back would turn a
	// database the list cannot show into a change (unchangedDatabaseItem).
	if dirty || d.spec.step.IsNew {
		if err := d.spec.save(d.panel.read); err != nil {
			// Every refusal is about the name.
			d.SelectPage(0)
			d.SetMessage(err.Error(), true)
			return false
		}
	}
	return true
}
