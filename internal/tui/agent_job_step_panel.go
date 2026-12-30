package tui

import (
	"strconv"

	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqledit"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/theme"
)

// agent_job_step_panel.go is JobStepDialog's fields and their mapping to and
// from a jobStepEdit.
//
// One mapping for both pages of the dialog, because a wrong one writes wrong
// settings: action dropdowns are off by one against sp_add_jobstep (index i is
// action i+1), the Database dropdown's index 0 is a sentinel, and the numeric
// rows keep their old value on parse failure.

// jobStepPanel is a job step's ten rows plus the command editor.
type jobStepPanel struct {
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
	onSuccessSelect *propsheet.SelectRow
	onSuccessStep   *propsheet.TextRow
	onFailSelect    *propsheet.SelectRow
	onFailStep      *propsheet.TextRow
	retryAttempts   *propsheet.TextRow
	retryInterval   *propsheet.TextRow
	outputFile      *propsheet.TextRow
}

// newJobStepPanel builds the panel. The sentinel leads the Database dropdown,
// so a database's dropdown index is its dbNames index plus one. indentWidth is
// the configured indent size (cfg.IndentWidth).
func newJobStepPanel(sentinel string, dbNames []string, indentWidth int) *jobStepPanel {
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
	editor.SetIndentRule(sqledit.IndentRule(editor))
	editor.SetLineComment(sqledit.LineComment)
	editor.SetIndentWidth(indentWidth)
	p := &jobStepPanel{
		sentinel:        sentinel,
		dbNames:         dbNames,
		sqlHighlight:    sqlHighlight,
		nameField:       propsheet.Text("Step name", "", 30),
		databaseSelect:  propsheet.Select("Database", append([]string{sentinel}, dbNames...), 0),
		commandEditor:   editor,
		commandField:    propsheet.NewEditorRow("Command", editor, 18),
		onSuccessSelect: propsheet.Select("On success action", jobStepOnActionItems, 2),
		onSuccessStep:   propsheet.Int("On success go to step", 0, 0, 999, ""),
		onFailSelect:    propsheet.Select("On failure action", jobStepOnActionItems, 1),
		onFailStep:      propsheet.Int("On failure go to step", 0, 0, 999, ""),
		retryAttempts:   propsheet.Int("Retry attempts", 0, 0, 999, ""),
		retryInterval:   propsheet.Int("Retry interval", 0, 0, 999, "minutes"),
		outputFile:      propsheet.Text("Output file name", "", 40),
	}
	// "Quit the job reporting ..." is cut before its last word at the default width.
	for _, r := range []*propsheet.SelectRow{p.databaseSelect, p.onSuccessSelect, p.onFailSelect} {
		r.SetFitItems(true)
	}
	p.setTSQL(true)
	return p
}

// setTSQL gives the command editor T-SQL's highlighting, paired-token marks,
// tab expansion, word rule and invisible-character marks, or none: colouring a
// PowerShell step as T-SQL would claim it is. Call it before write, whose text
// the expansion applies to.
func (p *jobStepPanel) setTSQL(on bool) {
	if on {
		p.commandEditor.SetHighlighter(p.sqlHighlight)
		p.commandEditor.SetPairFinder(sqledit.PairAt)
		p.commandEditor.SetTabExpansion(sqledit.TabData)
		p.commandEditor.SetWordRune(sqltext.IsWordContinue)
	} else {
		p.commandEditor.SetHighlighter(nil)
		p.commandEditor.SetPairFinder(nil)
		p.commandEditor.SetTabExpansion(nil)
		p.commandEditor.SetWordRune(nil)
	}
	p.commandEditor.SetMarkInvisibles(on)
}

// generalRows and advancedRows are the dialog's two pages, in SSMS's order.
// typeName is the subsystem's display name.
func (p *jobStepPanel) generalRows(typeName string) []propsheet.Row {
	return []propsheet.Row{p.nameField, propsheet.Static("Type", typeName), p.databaseSelect, p.commandField}
}

func (p *jobStepPanel) advancedRows() []propsheet.Row {
	return []propsheet.Row{
		p.onSuccessSelect, p.onSuccessStep,
		p.retryAttempts, p.retryInterval,
		p.onFailSelect, p.onFailStep,
		propsheet.Note("The \"go to step\" numbers take effect only with the action \"Go to step...\"."),
		propsheet.Section("Transact-SQL script (T-SQL)"),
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
// assignment, keeping them out of changed() and apply (sp_update_jobstep would
// turn a PowerShell step into T-SQL).
func (p *jobStepPanel) read(e *jobStepEdit) {
	if !e.editable() {
		return
	}
	e.name = p.nameField.Value()
	e.database = p.database()
	e.command = p.commandField.Value()
	e.onSuccessAction = p.onSuccessSelect.Selected() + 1
	e.onFailAction = p.onFailSelect.Selected() + 1
	if n, err := p.onSuccessStep.IntValue(); err == nil {
		e.onSuccessStepID = int(n)
	}
	if n, err := p.onFailStep.IntValue(); err == nil {
		e.onFailStepID = int(n)
	}
	if n, err := p.retryAttempts.IntValue(); err == nil {
		e.retryAttempts = int(n)
	}
	if n, err := p.retryInterval.IntValue(); err == nil {
		e.retryInterval = int(n)
	}
	e.outputFileName = p.outputFile.Value()
}

// write loads e into the panel.
func (p *jobStepPanel) write(e *jobStepEdit) {
	p.nameField.SetValue(e.name)
	// indexOfOK, not indexOf: an unlisted database selects the sentinel, not
	// the first database.
	if i, ok := indexOfOK(p.dbNames, e.database); ok {
		p.databaseSelect.SetSelected(i + 1)
	} else {
		p.databaseSelect.SetSelected(0)
	}
	p.commandField.SetValue(e.command)
	p.onSuccessSelect.SetSelected(e.onSuccessAction - 1)
	p.onSuccessStep.SetValue(strconv.Itoa(e.onSuccessStepID))
	p.onFailSelect.SetSelected(e.onFailAction - 1)
	p.onFailStep.SetValue(strconv.Itoa(e.onFailStepID))
	p.retryAttempts.SetValue(strconv.Itoa(e.retryAttempts))
	p.retryInterval.SetValue(strconv.Itoa(e.retryInterval))
	p.outputFile.SetValue(e.outputFileName)
}
