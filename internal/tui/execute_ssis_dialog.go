package tui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// execute_ssis_dialog.go is Execute Package, which also makes an Agent job of the
// same choices (ssis_job_step.go), and Validate, for a project or a package.

// ssisRunPrefetch is what both dialogs are built from.
type ssisRunPrefetch struct {
	params  []*gosmo.SSISParameter // the project's own and the package's
	refs    []*gosmo.SSISEnvironmentReference
	catalog *gosmo.SSISCatalog
	// server is @@SERVERNAME, which a job step connects to.
	server string
}

func fetchSSISRun(ctx context.Context, sc *db.ServerConn, n nodeData) (*ssisRunPrefetch, error) {
	p := ssisProjectOf(sc, n)
	params, err := p.Parameters(ctx)
	if err != nil {
		return nil, err
	}
	pf := &ssisRunPrefetch{}
	for _, q := range params {
		if q.Package == "" || q.Package == n.Name {
			pf.params = append(pf.params, q)
		}
	}
	if pf.refs, err = p.References(ctx); err != nil {
		return nil, err
	}
	if pf.catalog, err = sc.Server.IntegrationServices().Catalog(ctx); err != nil {
		return nil, err
	}
	pf.server, err = sc.Server.CurrentName(ctx)
	return pf, err
}

// ssisRunEdit is one parameter of a run: the value the catalog has for it, or
// one for this run alone.
type ssisRunEdit struct {
	p        gosmo.SSISParameter
	override bool
	value    string
}

func newSSISRunEdit(p *gosmo.SSISParameter) *ssisRunEdit {
	e := &ssisRunEdit{p: *p}
	if v := cmp.Or(p.Value, p.DesignDefault); v != nil && !p.Sensitive {
		e.value = *v // to start an override from
	}
	return e
}

func (e *ssisRunEdit) label() string { return ssisParameterScope(&e.p) + " " + e.p.Name }

func (e *ssisRunEdit) cells() []string {
	owner, name := ssisParameterName(e.p.Name)
	value, from := "", "Catalog"
	switch {
	case e.override:
		value, from = ssisValueText(&e.value, e.p.Sensitive), "This run"
	case e.p.Variable != "":
		value, from = "@"+e.p.Variable, "Environment"
	case e.p.Required && !e.p.ValueSet:
		value = "(required: none set)"
	default:
		value = ssisValueText(cmp.Or(e.p.Value, e.p.DesignDefault), e.p.Sensitive)
	}
	row := []string{ssisParameterScope(&e.p)}
	if isSSISConnection(&e.p) {
		row = append(row, owner)
	}
	return append(row, name, e.p.DataType, value, from)
}

// refusal is why a run cannot start with the parameter as it is, or nil.
func (e *ssisRunEdit) refusal(environment bool) error {
	switch {
	case e.override:
		if err := gosmo.CheckSSISValue(e.p.DataType, e.value); err != nil {
			return fmt.Errorf("%s: %w", e.label(), err)
		}
	case e.p.Variable != "" && !environment:
		return fmt.Errorf("%s takes its value from the environment variable %s: choose an environment on General, or set a value for this run", e.label(), e.p.Variable)
	case e.p.Required && !e.p.ValueSet:
		return fmt.Errorf("%s needs a value", e.label())
	}
	return nil
}

func ssisRunParameters(edits []*ssisRunEdit) []gosmo.SSISRunParameter {
	var out []gosmo.SSISRunParameter
	for _, e := range edits {
		if e.override {
			out = append(out, gosmo.SSISRunParameter{Project: e.p.Package == "", Name: e.p.Name,
				DataType: e.p.DataType, Sensitive: e.p.Sensitive, Value: e.value})
		}
	}
	return out
}

// Execute Package's pages.
const (
	ssisRunGeneral = iota
	ssisRunParams
	ssisRunConnections
)

// ExecuteSSISDialog is Execute Package, Create Job of a package, and the options
// of one a job step is to run.
type ExecuteSSISDialog struct {
	newObjectDialog[ssisRunPrefetch]

	pkg    nodeData
	forJob bool
	// useCommand, when set, takes the step's command on OK, for a step that exists
	// (showSSISStepDialog); forJob is set too.
	useCommand func(string)

	// job builds the step of the choices made; set by buildPages.
	job func() (*jobStepEdit, error)
}

// NewExecuteSSISDialog creates the dialog and wires its callbacks.
func NewExecuteSSISDialog(app *App) *ExecuteSSISDialog {
	d := &ExecuteSSISDialog{}
	d.init(app, newObjectConfig[ssisRunPrefetch]{
		title: "Execute Package",
		noun:  "Package",
		verb:  "started",
		pages: []string{"General", "Parameters", "Connection Managers"},
		fetch: func(ctx context.Context, sc *db.ServerConn) (*ssisRunPrefetch, error) {
			return fetchSSISRun(ctx, sc, d.pkg)
		},
		build: d.buildPages,
		refresh: func(sc *db.ServerConn) {
			d.app.staleSSISRuns(sc)
		},
	})
	d.SetApplyButton(false) // it starts, or it does not
	d.OnOK = func() {
		if d.forJob {
			d.createJob()
			return
		}
		d.runApply(true)
	}
	return d
}

// showExecuteSSISDialog opens Execute Package for the package n, or, forJob,
// Create Job. The second needs no Windows login: only the run would.
func (a *App) showExecuteSSISDialog(sc *db.ServerConn, n nodeData, forJob bool) {
	title := "Execute Package"
	if forJob {
		title = "Create Job"
	}
	a.openExecuteSSISDialog(sc, n, title, forJob, nil)
}

// showSSISStepDialog asks how a job step is to run the package n, and hands use
// the command.
func (a *App) showSSISStepDialog(sc *db.ServerConn, n nodeData, use func(command string)) {
	a.openExecuteSSISDialog(sc, n, "Package Options", true, use)
}

func (a *App) openExecuteSSISDialog(sc *db.ServerConn, n nodeData, title string, forJob bool, use func(string)) {
	if !a.requireConn(sc) {
		return
	}
	d := a.executeSSISDialog()
	d.pkg, d.forJob, d.useCommand = n, forJob, use
	d.SetTitle(title)
	d.SetScriptChanges(!forJob)
	d.show(sc)
	d.SetHeader("Package: "+n.SSISFolder+"\\"+n.SSISProject+"\\"+n.Name, "Instance: "+sc.Opts.Server)
}

// staleSSISRuns drops the cached Details that count or list executions, or say
// how the last validation ended.
func (a *App) staleSSISRuns(sc *db.ServerConn) {
	a.detailBrowser.InvalidateWhere(a, func(n *explorerNode) bool {
		return resolveConn(n) == sc && slices.Contains([]NodeType{NodeSSISCatalog, NodeSSISProjects, NodeSSISProject, NodeSSISPackage}, n.data.Type)
	})
}

func (d *ExecuteSSISDialog) buildPages(pf *ssisRunPrefetch) {
	sc, n := d.sc, d.pkg
	noEnvironment := "(none)"
	environment := propsheet.Select("Environment", append([]string{noEnvironment}, ssisReferenceNames(pf.refs)...), 0)
	environment.SetFitItems(true)
	catalogLevel := "Catalog default (" + ssisLoggingText(pf.catalog.LoggingLevel, pf.catalog.CustomizedLoggingLevel) + ")"
	logging := propsheet.Select("Logging level", append([]string{catalogLevel}, slicex.Map(ssisLoggingLevels, gosmo.SSISLoggingLevel.String)...), 0)
	logging.SetFitItems(true)
	use32 := propsheet.Check("32-bit runtime", false)
	dump := propsheet.Check("Dump on errors", false)

	var params, connections []*ssisRunEdit
	for _, p := range pf.params {
		if isSSISConnection(p) {
			connections = append(connections, newSSISRunEdit(p))
		} else {
			params = append(params, newSSISRunEdit(p))
		}
	}

	referenceID := func() int64 {
		if i := environment.Selected(); i > 0 {
			return pf.refs[i-1].ReferenceID
		}
		return 0
	}
	level := func() *gosmo.SSISLoggingLevel {
		if i := logging.Selected(); i > 0 {
			return new(ssisLoggingLevels[i-1])
		}
		return nil
	}

	rows := []propsheet.Row{
		propsheet.Section("Run"),
		environment,
		propsheet.Note("The parameters bound to environment variables take their values from it. The choice is of the project's references."),
		logging, use32, dump,
	}
	if !d.forJob {
		rows = append(rows, propsheet.Buttons(widgets.NewButton("Create Job...", d.createJob)),
			propsheet.Note("Opens New Job with a step that runs the package with these choices, instead of running it now."))
	}
	missing := func() []string {
		var out []string
		for _, e := range slices.Concat(params, connections) {
			if e.refusal(referenceID() != 0) != nil {
				out = append(out, e.p.Name)
			}
		}
		return out
	}
	need := propsheet.DynamicNote("")
	sayMissing := func(string) {
		need.SetText("")
		if m := missing(); len(m) > 0 {
			need.SetText("Still without a value: " + strings.Join(m, ", ") + ".")
		}
	}
	environment.SetOnChange(sayMissing)
	sayMissing("")
	d.forms[ssisRunGeneral] = propsheet.NewForm(append(rows, need)...)
	d.forms[ssisRunParams] = ssisRunForm("Parameters", params, false, func() { sayMissing("") })
	d.forms[ssisRunConnections] = ssisRunForm("Connection Managers", connections, true, func() { sayMissing("") })

	d.objectName = func() string { return n.Name }
	var req gosmo.SSISExecuteRequest
	d.preflight = func() error {
		for _, page := range []struct {
			at    int
			edits []*ssisRunEdit
		}{{ssisRunParams, params}, {ssisRunConnections, connections}} {
			for _, e := range page.edits {
				if err := e.refusal(referenceID() != 0); err != nil {
					return &pageError{page.at, err}
				}
			}
		}
		req = gosmo.SSISExecuteRequest{Package: n.Name, ReferenceID: referenceID(), Use32Bit: use32.Checked(),
			LoggingLevel: level(), DumpOnError: dump.Checked(), Parameters: ssisRunParameters(slices.Concat(params, connections))}
		return nil
	}
	d.job = func() (*jobStepEdit, error) {
		command, err := ssisJobCommand(pf.server, n, req)
		if err != nil {
			return nil, err
		}
		step := newJobStepEdit()
		step.name, step.command = "Run "+n.Name, command
		step.subsystem, step.origSubsystem = ssisSubsystem, ssisSubsystem
		return step, nil
	}
	d.applyFns[ssisRunGeneral] = func(ctx context.Context) error {
		started, err := ssisProjectOf(sc, n).Execute(ctx, req)
		handOffCreated(ctx, started)
		return err
	}
	d.afterCreate = func() {
		id, _ := d.handedOff.(int64)
		d.app.showSSISOperations(sc, ssisOpsView{kind: ssisOpsExecutions, folder: n.SSISFolder, project: n.SSISProject, pkg: n.Name}, id)
	}
}

// createJob closes the dialog and opens New Job on the choices made, or hands
// them to the step they are for.
func (d *ExecuteSSISDialog) createJob() {
	if !d.ready() {
		return
	}
	step, err := d.job()
	if err != nil {
		d.SetMessage(err.Error(), true)
		return
	}
	a, sc, name := d.app, d.sc, "Run "+strings.TrimSuffix(d.pkg.Name, ".dtsx")
	use := d.useCommand
	d.Dismiss()
	if use != nil {
		use(step.command)
		return
	}
	a.showNewJobWith(sc, name, step)
}

// ssisRunForm is a page of a run's parameters. changed runs after an edit that
// may give, or take away, a value.
func ssisRunForm(title string, edits []*ssisRunEdit, connections bool, changed func()) *propsheet.Form {
	override := propsheet.Check("Set for this run", false)
	values := newSSISValueRows()
	about := propsheet.DynamicNote("")
	list := propsheet.NewListEditor(propsheet.ListEditorSpec[*ssisRunEdit]{
		Noun:    "parameter",
		Headers: ssisParameterHeaders(connections, "Value", "From"), GridHeight: 14,
		Items: func() []*ssisRunEdit { return edits },
		Cells: (*ssisRunEdit).cells,
		Show: func(e *ssisRunEdit) {
			override.SetEnabled(e != nil)
			if e == nil {
				e = &ssisRunEdit{}
			}
			override.SetChecked(e.override)
			values.show(e.value, e.p.Sensitive, e.override)
			about.SetText(ssisParameterAbout(&e.p))
		},
		Commit: func(e *ssisRunEdit) {
			e.override = override.Checked()
			if e.override {
				e.value = values.value(e.p.Sensitive)
			}
		},
		Dirty:  func() bool { return slices.ContainsFunc(edits, func(e *ssisRunEdit) bool { return e.override }) },
		Revert: func() {},
	})
	refresh := func() {
		if e := list.Current(); e != nil {
			list.Commit()
			list.Redraw()
			changed()
		}
	}
	override.SetOnChange(func(on bool) {
		e := list.Current()
		if e == nil {
			return
		}
		e.override = on
		values.show(e.value, e.p.Sensitive, on)
		refresh()
	})
	onDetailEdit([]propsheet.Row{values.plain, values.secret}, refresh)
	return list.NewForm(
		propsheet.Section(title), list.GridRow(),
		propsheet.Section("Selected parameter"), about, override, values.plain, values.secret,
		propsheet.Note("A value set here is for this run alone; Configure on the project sets the catalog's."),
	)
}

// ValidateSSISDialog is Validate, for the project or the package it was opened
// on.
type ValidateSSISDialog struct {
	newObjectDialog[ssisRunPrefetch]
	at nodeData
}

// NewValidateSSISDialog creates the dialog and wires its callbacks.
func NewValidateSSISDialog(app *App) *ValidateSSISDialog {
	d := &ValidateSSISDialog{}
	d.init(app, newObjectConfig[ssisRunPrefetch]{
		title: "Validate",
		noun:  "Validation of",
		verb:  "started",
		pages: []string{"General"},
		fetch: func(ctx context.Context, sc *db.ServerConn) (*ssisRunPrefetch, error) {
			return fetchSSISRun(ctx, sc, d.at)
		},
		build:   d.buildPages,
		refresh: func(sc *db.ServerConn) { d.app.staleSSISRuns(sc) },
	})
	d.SetApplyButton(false)
	return d
}

func (a *App) showValidateSSISDialog(sc *db.ServerConn, n nodeData) {
	if !a.requireConn(sc) {
		return
	}
	d := a.validateSSISDialog()
	d.at = n
	what := "Validate Project"
	if n.Type == NodeSSISPackage {
		what = "Validate Package"
	}
	d.SetTitle(what)
	d.show(sc)
}

func (d *ValidateSSISDialog) buildPages(pf *ssisRunPrefetch) {
	sc, n := d.sc, d.at
	environment := propsheet.Select("Environment",
		append([]string{"(none)", "(every one the project references)"}, ssisReferenceNames(pf.refs)...), 0)
	environment.SetFitItems(true)
	use32 := propsheet.Check("32-bit runtime", false)
	d.forms[0] = propsheet.NewForm(
		propsheet.Section(d.noun+" "+n.Name),
		environment, use32,
		propsheet.Note("It checks that the packages could run, connections included, and runs nothing. Without an environment, a parameter bound to a variable has only its deployed value."),
	)
	d.objectName = func() string { return n.Name }
	var req gosmo.SSISValidateRequest
	d.preflight = func() error {
		req = gosmo.SSISValidateRequest{Scope: gosmo.SSISValidateDefaults, Use32Bit: use32.Checked()}
		if n.Type == NodeSSISPackage {
			req.Package = n.Name
		}
		switch i := environment.Selected(); {
		case i == 1:
			req.Scope = gosmo.SSISValidateAll
		case i > 1:
			req.Scope, req.ReferenceID = gosmo.SSISValidateReference, pf.refs[i-2].ReferenceID
		}
		return nil
	}
	d.applyFns[0] = func(ctx context.Context) error {
		started, err := ssisProjectOf(sc, n).Validate(ctx, req)
		handOffCreated(ctx, started)
		return err
	}
	d.afterCreate = func() {
		id, _ := d.handedOff.(int64)
		d.app.showSSISOperations(sc, ssisOpsView{kind: ssisOpsValidations, folder: n.SSISFolder, project: n.SSISProject}, id)
	}
}
