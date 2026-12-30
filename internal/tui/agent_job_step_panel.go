package tui

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/radix29/gokit/slicex"
	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqledit"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/widgets"
)

// agent_job_step_panel.go is JobStepDialog's fields and their mapping to and
// from a jobStepEdit.
//
// One mapping for both pages of the dialog, because a wrong one writes wrong
// settings: an action dropdown's index means what its flows list says, the
// Database dropdown's index 0 is a sentinel, and the numeric rows keep their old
// value on parse failure.

// agentServiceAccountItem is Run as' first item, the step under no proxy, and
// noRunAsItem its only one on a T-SQL step, which takes none.
const (
	agentServiceAccountItem = "SQL Server Agent Service Account"
	noRunAsItem             = "(not used)"
)

// jobStepPanel is a job step's rows and the command editor.
type jobStepPanel struct {
	types jobStepTypes
	step  *jobStepEdit // the one written into the panel

	typeSelect     *propsheet.SelectRow
	typeSubsystems []string // what each item of typeSelect means
	runAsSelect    *propsheet.SelectRow
	runAsProxies   []jobStepProxy // likewise
	// proxy is the last one loaded or picked, which a type without it leaves
	// unselected: going back to the first type selects it again.
	proxy       jobStepProxy
	successCode *propsheet.TextRow
	tokenHint   *propsheet.HintRow // see checkTokens
	// choosePackage fills in an SSIS step's command; the dialog sets what it does.
	choosePackage *widgets.Button

	// sentinel leads the Database dropdown (unchangedDatabaseItem or
	// defaultDatabaseItem, for a new step); both mean "send no @database_name" (empty in
	// JobStepDefinition).
	sentinel string
	dbNames  []string

	// sqlHighlight is kept so setTSQL can restore it after a non-T-SQL step.
	sqlHighlight editor.Highlighter

	nameField       *propsheet.TextRow
	databaseSelect  *propsheet.SelectRow
	commandEditor   *editor.Editor
	commandField    *propsheet.EditorRow
	command         string // as written into the panel; see read
	onSuccessSelect *propsheet.SelectRow
	onSuccessFlows  []jobStepFlow // what each item of onSuccessSelect means
	onFailSelect    *propsheet.SelectRow
	onFailFlows     []jobStepFlow
	retryAttempts   *propsheet.TextRow
	retryInterval   *propsheet.TextRow
	outputFile      *propsheet.TextRow
}

// newJobStepPanel builds the panel. The sentinel leads the Database dropdown,
// so a database's dropdown index is its dbNames index plus one. indentWidth is
// the configured indent size (cfg.IndentWidth).
func newJobStepPanel(sentinel string, dbNames []string, types jobStepTypes, indentWidth int) *jobStepPanel {
	// The command gets the query editor (highlighting, line numbers) so "line
	// 12" errors can be found.
	sqlHighlight := sqledit.Highlighter(theme.Active())
	editor := editor.NewEditor(sqlHighlight)
	// The step command is T-SQL, so it gets the query editor's smart indent and
	// its indent width, both from the config the caller passes in — the width
	// would otherwise come from controls' package default and the two settings
	// would be read from two places for one editor. Options pushes a later
	// change in through the sheet (SetEditorIndentWidth). Ctrl+/ comments
	// with T-SQL's prefix, as in the query editor.
	// setTSQL turns both off for another type of step.
	editor.SetIndentWidth(indentWidth)
	p := &jobStepPanel{
		types:           types,
		typeSelect:      propsheet.Select("Type", nil, 0),
		runAsSelect:     propsheet.Select("Run as", nil, 0),
		tokenHint:       propsheet.Hint(),
		choosePackage:   widgets.NewButton("Choose Package...", nil),
		successCode:     propsheet.Int("Success exit code", 0, math.MinInt32, math.MaxInt32, ""),
		sentinel:        sentinel,
		dbNames:         dbNames,
		sqlHighlight:    sqlHighlight,
		nameField:       propsheet.Text("Step name", "", 30),
		databaseSelect:  propsheet.Select("Database", append([]string{sentinel}, dbNames...), 0),
		commandEditor:   editor,
		commandField:    propsheet.NewEditorRow("Command", editor, 16),
		onSuccessSelect: propsheet.Select("On success action", nil, 0),
		onFailSelect:    propsheet.Select("On failure action", nil, 0),
		retryAttempts:   propsheet.Int("Retry attempts", 0, 0, 999, ""),
		retryInterval:   propsheet.Int("Retry interval", 0, 0, 999, "minutes"),
		outputFile:      propsheet.Text("Output file name", "", 40),
	}
	// "Quit the job reporting ..." is cut before its last word at the default width,
	// and a "Go to step" before the step's name.
	for _, r := range []*propsheet.SelectRow{p.typeSelect, p.runAsSelect, p.databaseSelect, p.onSuccessSelect, p.onFailSelect} {
		r.SetFitItems(true)
	}
	p.typeSelect.SetOnChange(func(string) { p.setType(p.subsystem()) })
	p.runAsSelect.SetOnChange(func(string) { p.proxy = p.selectedProxy() })
	p.commandField.SetOnChange(func(string) { p.checkTokens() })
	p.nameField.SetValidate(agentNameValidate("step"))
	p.outputFile.SetValidate(agentTextValidate("the output file name", maxAgentOutputFile))
	p.setTSQL(true)
	return p
}

// checkTokens warns above the command of a $( that Agent will not start the step
// with. It is a warning only: msdb takes the step. Set is called
// on a new text alone, since each one scrolls the row into view.
func (p *jobStepPanel) checkTokens() {
	warning := ""
	if slices.Contains(editableSubsystems, p.subsystem()) {
		warning = sqltext.AgentTokenWarning(p.commandField.Value())
	}
	switch {
	case warning == "":
		p.tokenHint.Clear()
	case warning != p.tokenHint.Text():
		p.tokenHint.Set(warning)
	}
}

func (p *jobStepPanel) subsystem() string           { return p.typeSubsystems[p.typeSelect.Selected()] }
func (p *jobStepPanel) selectedProxy() jobStepProxy { return p.runAsProxies[p.runAsSelect.Selected()] }

// proxyChanged reports a Run as other than the step's. The row's own Dirty misses
// one picked before the type was changed and changed back: setType refills the
// row, which moves its baseline.
func (p *jobStepPanel) proxyChanged() bool { return p.selectedProxy() != p.step.proxy }

// setType fits the panel to a step of type subsystem: the rows it uses, its
// proxies and its command's language.
func (p *jobStepPanel) setType(subsystem string) {
	p.runAsProxies = []jobStepProxy{{}}
	items := []string{noRunAsItem}
	if subsystem != tsqlSubsystem {
		for _, name := range p.types.proxies[subsystem] {
			p.runAsProxies = append(p.runAsProxies, jobStepProxy{name: name})
		}
		// One the login is not shown, or since revoked, is still the step's.
		if subsystem == p.step.origSubsystem && !slices.Contains(p.runAsProxies, p.step.origProxy) {
			p.runAsProxies = append(p.runAsProxies, p.step.origProxy)
		}
		items = slicex.Map(p.runAsProxies, jobStepProxy.String)
	}
	p.runAsSelect.SetItems(items)
	p.runAsSelect.SetSelected(max(0, slices.Index(p.runAsProxies, p.proxy)))
	p.runAsSelect.SetEnabled(subsystem != tsqlSubsystem)

	p.databaseSelect.SetEnabled(subsystem == tsqlSubsystem)

	if subsystem != cmdExecSubsystem && p.successCode.Validate() != nil {
		// Nobody could correct it in a disabled row.
		p.successCode.Edit(strconv.Itoa(p.step.successCode))
	}
	p.successCode.SetEnabled(subsystem == cmdExecSubsystem)

	p.choosePackage.SetEnabled(subsystem == ssisSubsystem)
	p.commandEditor.SetWrapMode(subsystem == ssisSubsystem) // one long line of arguments

	p.setTSQL(subsystem == tsqlSubsystem)
	if subsystem == powerShellSubsystem {
		p.commandEditor.SetLineComment("#")
	}
	p.checkTokens()
}

// setTSQL gives the command editor T-SQL's highlighting, paired-token marks,
// tab expansion, word rule, smart indent, line comment and invisible-character
// marks, or none: colouring a
// PowerShell step as T-SQL would claim it is. Call it before write, whose text
// the expansion applies to.
func (p *jobStepPanel) setTSQL(on bool) {
	if on {
		p.commandEditor.SetHighlighter(p.sqlHighlight)
		p.commandEditor.SetPairFinder(sqledit.PairAt)
		p.commandEditor.SetTabExpansion(sqledit.TabData)
		p.commandEditor.SetWordRune(sqltext.IsWordContinue)
		p.commandEditor.SetIndentRule(sqledit.IndentRule(p.commandEditor))
		p.commandEditor.SetLineComment(sqledit.LineComment)
	} else {
		p.commandEditor.SetHighlighter(nil)
		p.commandEditor.SetPairFinder(nil)
		p.commandEditor.SetTabExpansion(nil)
		p.commandEditor.SetWordRune(nil)
		p.commandEditor.SetIndentRule(nil)
		p.commandEditor.SetLineComment("")
	}
	p.commandEditor.SetMarkInvisibles(on)
}

// generalRows and advancedRows are the dialog's two pages, in SSMS's order.
func (p *jobStepPanel) generalRows() []propsheet.Row {
	return []propsheet.Row{p.nameField, p.typeSelect, p.runAsSelect, p.databaseSelect, p.successCode,
		propsheet.Buttons(p.choosePackage), p.tokenHint, p.commandField}
}

func (p *jobStepPanel) advancedRows() []propsheet.Row {
	return []propsheet.Row{
		p.onSuccessSelect,
		p.retryAttempts, p.retryInterval,
		p.onFailSelect,
		propsheet.Section("Output"),
		p.outputFile,
	}
}

// database maps the dropdown to what gosmo is sent; the sentinel becomes "".
func (p *jobStepPanel) database() string {
	if v := p.databaseSelect.Value(); v != p.sentinel {
		return v
	}
	return ""
}

// read writes the panel into e. Steps the dialog can't edit return before any
// assignment, keeping them out of changed() and apply. A row the type does not
// use is not read: the step keeps what it was loaded with, or after a change of
// type nothing.
func (p *jobStepPanel) read(e *jobStepEdit) {
	if !e.editable() {
		return
	}
	e.name = strings.TrimSpace(p.nameField.Value()) // as msdb stores it
	e.subsystem = p.subsystem()
	e.proxy = p.selectedProxy()
	e.database = e.origDatabase
	if e.subsystem == tsqlSubsystem {
		e.database = p.database()
	}
	e.successCode = 0
	if e.subsystem == cmdExecSubsystem {
		if n, err := p.successCode.IntValue(); err == nil {
			e.successCode = int(n)
		}
	} else if e.subsystem == e.origSubsystem {
		e.successCode = e.origSuccessCode
	}
	// The editor folds CRLF and expands tabs as it loads the text, which an edit
	// of another field must not write to the step.
	e.command = p.command
	if p.commandField.Dirty() {
		e.command = p.commandField.Value()
	}
	e.onSuccess = p.onSuccessFlows[p.onSuccessSelect.Selected()]
	e.onFail = p.onFailFlows[p.onFailSelect.Selected()]
	if n, err := p.retryAttempts.IntValue(); err == nil {
		e.retryAttempts = int(n)
	}
	if n, err := p.retryInterval.IntValue(); err == nil {
		e.retryInterval = int(n)
	}
	e.outputFileName = p.outputFile.Value()
}

// write loads e into the panel. steps is the page's list, e in its place, for the
// steps e can go to.
func (p *jobStepPanel) write(e *jobStepEdit, steps []*jobStepEdit) {
	p.step, p.proxy = e, e.proxy
	p.nameField.SetValue(e.name)
	subsystem := cmp.Or(e.subsystem, tsqlSubsystem)
	p.typeSubsystems = p.types.choices(subsystem)
	p.typeSelect.SetItems(slicex.Map(p.typeSubsystems, jobStepTypeName))
	p.typeSelect.SetSelected(slices.Index(p.typeSubsystems, subsystem))
	p.successCode.SetValue(strconv.Itoa(e.successCode))
	p.setType(subsystem) // before the command: see setTSQL
	// indexOfOK, not indexOf: an unlisted database selects the sentinel, not
	// the first database.
	if i, ok := indexOfOK(p.dbNames, e.database); ok {
		p.databaseSelect.SetSelected(i + 1)
	} else {
		p.databaseSelect.SetSelected(0)
	}
	p.command = e.command
	p.commandField.SetValue(e.command)
	p.checkTokens()
	var items []string
	var selected int
	items, p.onSuccessFlows, selected = jobStepFlowChoices(steps, e, e.successFlow())
	p.onSuccessSelect.SetItems(items)
	p.onSuccessSelect.SetSelected(selected)
	items, p.onFailFlows, selected = jobStepFlowChoices(steps, e, e.failFlow())
	p.onFailSelect.SetItems(items)
	p.onFailSelect.SetSelected(selected)
	p.retryAttempts.SetValue(strconv.Itoa(e.retryAttempts))
	p.retryInterval.SetValue(strconv.Itoa(e.retryInterval))
	p.outputFile.SetValue(e.outputFileName)
}
