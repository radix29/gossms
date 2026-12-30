package tui

import (
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

// The Steps page end to end. agent_job_props_steps_test.go pins
// planJobStepWrites; this checks the grid, panel and commit-on-selection wiring
// feed it the right steps, and the passes reach the server in order.

const stepNameCol = 1

// jobStepRow is one row of the 24-column sysjobsteps SELECT. The last seven
// (proxy, additional parameters, CmdExec success code, server, run-as user, OS
// priority, proxy id) are read because a reorder carries them back through
// sp_add_jobstep.
func jobStepRow(id int64, name, subsystem, command, database string) []driver.Value {
	return []driver.Value{
		id, name, subsystem, command, database,
		int64(3), int64(0), int64(2), int64(0),
		int64(1), int64(0), int64(0), int64(0),
		int64(0), int64(0), "", int64(0),
		"", "", int64(0), "", "", int64(0), int64(0),
	}
}

// jobStepsResponse scripts four steps: two T-SQL, a replication step (listed,
// never written), and a T-SQL step whose database isn't listed (the
// "(unchanged)" case).
func jobStepsResponse() fakeResponse {
	last := jobStepRow(4, "Update stats", tsqlSubsystem, "EXEC dbo.usp_stats", "archivedb")
	last[5] = int64(1) // quit with success
	return fakeResponse{match: "FROM   msdb.dbo.sysjobsteps", cols: 24, rows: [][]driver.Value{
		jobStepRow(1, "Check integrity", tsqlSubsystem, "DBCC CHECKDB", "appdb"),
		jobStepRow(2, "Rebuild indexes", tsqlSubsystem, "EXEC dbo.usp_reindex", "appdb"),
		jobStepRow(3, "Notify ops", "Distribution", "-Publisher [SRV]", ""),
		last,
	}}
}

// loadJobStepsPage loads the Steps page over jobStepsResponse; first answers
// ahead of every other, such as a statement's failure.
func loadJobStepsPage(t *testing.T, first ...fakeResponse) (*gFake, propApply, *propsheet.Form, *controls.DataGrid) {
	t.Helper()
	return loadJobStepsPageStartingAt(t, 1, first...)
}

// loadJobStepsPageStartingAt is loadJobStepsPage for a job starting at step start.
func loadJobStepsPageStartingAt(t *testing.T, start int64, first ...fakeResponse) (*gFake, propApply, *propsheet.Form, *controls.DataGrid) {
	t.Helper()
	return loadJobSteps(t, start, 4, first...)
}

// loadJobSteps is that for a job of n steps, first scripting them if not four.
func loadJobSteps(t *testing.T, start int64, n int, first ...fakeResponse) (*gFake, propApply, *propsheet.Form, *controls.DataGrid) {
	t.Helper()
	job := jobRow(agentJobName, "Database Maintenance", "appuser", true, 0, 0, "")
	job[8] = start
	responses := append(first, agentJobResponses(job)...)
	responses = append(responses, jobStepsResponse(), agentDatabaseListResponse(),
		// A reorder reads the start step to carry it with its step.
		fakeResponse{match: "SELECT start_step_id FROM msdb.dbo.sysjobs", cols: 1, rows: [][]driver.Value{{start}}})
	sc, inst := newGConn(t, responses...)
	dialog, app := newFakeDialog(t)
	name := agentJobName
	form, apply := loadPageG(t, pageJobSteps(dialog, sc, &name), inst)
	grid := plainGrid(t, form)
	stepDialogs[form] = app.jobStepDialog()
	t.Cleanup(func() { delete(stepDialogs, form) })
	if grid.Row(n-1) == nil {
		t.Fatal("the step grid has too few rows — the fake is under-scripted, not the page wrong")
	}
	return inst, apply, form, grid
}

// stepDialogs is the step dialog behind each Steps page a test loaded.
var stepDialogs = map[*propsheet.Form]*JobStepDialog{}

// openStep presses button ("New..." or "Edit...") on a Steps page and returns the
// dialog it opens.
func openStep(t *testing.T, form *propsheet.Form, button string) *JobStepDialog {
	t.Helper()
	d := stepDialogs[form]
	if d.Visible() {
		t.Fatal("the step dialog is already open")
	}
	clickButton(t, form, button)
	if !d.Visible() {
		t.Fatalf("%s opened no dialog", button)
	}
	return d
}

func (d *JobStepDialog) general() *propsheet.Form  { return d.forms[0] }
func (d *JobStepDialog) advanced() *propsheet.Form { return d.forms[1] }

// pressOK accepts the dialog, which must close.
func (d *JobStepDialog) pressOK(t *testing.T) {
	t.Helper()
	d.OnOK()
	if d.Visible() {
		t.Fatalf("OK left the step dialog open: %s", d.Message())
	}
}

// editStep edits the selected step through the dialog.
func editStep(t *testing.T, form *propsheet.Form, edit func(d *JobStepDialog)) {
	t.Helper()
	d := openStep(t, form, "Edit...")
	edit(d)
	d.pressOK(t)
}

// addStep adds a step through the dialog; database "" leaves the default.
func addStep(t *testing.T, form *propsheet.Form, name, command, database string) {
	t.Helper()
	d := openStep(t, form, "New...")
	editText(t, d.general(), "Step name", name)
	if command != "" {
		editEditor(t, d.general(), "Command", command)
	}
	if database != "" {
		editSelect(t, d.general(), "Database", database)
	}
	d.pressOK(t)
}

func setCommand(t *testing.T, form *propsheet.Form, command string) {
	t.Helper()
	editStep(t, form, func(d *JobStepDialog) { editEditor(t, d.general(), "Command", command) })
}

// sp_delete_jobstep renumbers later steps, so updates precede deletes, which
// run descending. Only the statements show the order.
func TestJobStepsRunsUpdatesThenDescendingDeletesThenAdds(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t)

	// Edit step 1, delete 2 and 4, add one.
	setCommand(t, form, "DBCC CHECKDB WITH NO_INFOMSGS")
	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	clickButton(t, form, "Delete")
	selectGridRow(t, grid, stepNameCol, "Update stats")
	clickButton(t, form, "Delete")
	addStep(t, form, "Reorganize", "EXEC dbo.usp_reorg", "")

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	stmts := inst.Statements()
	if len(stmts) != 4 {
		t.Fatalf("want four statements, got %d:\n%s", len(stmts), strings.Join(stmts, "\n"))
	}
	want := []string{
		"sp_update_jobstep @job_name = N'Nightly reindex', @step_id = 1",
		"sp_delete_jobstep @job_name = N'Nightly reindex', @step_id = 4",
		"sp_delete_jobstep @job_name = N'Nightly reindex', @step_id = 2",
		"sp_add_jobstep @job_name = N'Nightly reindex', @step_name = N'Reorganize'",
	}
	for i, w := range want {
		if !strings.Contains(stmts[i], w) {
			t.Errorf("statement %d:\n%s\nwant it to contain: %s", i+1, stmts[i], w)
		}
	}
	if !strings.Contains(stmts[0], "@command = N'DBCC CHECKDB WITH NO_INFOMSGS'") {
		t.Errorf("the update carried the wrong command:\n%s", stmts[0])
	}
}

// TestJobStepsFailureRollsBackEveryPass: the passes are one transaction,
// so the delete failing after the update ran rolls the update back
// too, and nothing runs after the failure.
func TestJobStepsFailureRollsBackEveryPass(t *testing.T) {
	refused := errors.New("Msg 14262")
	inst, apply, form, grid := loadJobStepsPage(t, fakeResponse{match: "sp_delete_jobstep", err: refused})

	setCommand(t, form, "DBCC CHECKDB WITH NO_INFOMSGS")
	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	clickButton(t, form, "Delete")
	addStep(t, form, "Reorganize", "EXEC dbo.usp_reorg", "")

	if err := apply(t.Context()); !errors.Is(err, refused) {
		t.Fatalf("apply = %v, want the delete's", err)
	}
	stmts := inst.StatementsInTx()
	if len(stmts) != 2 || !strings.Contains(stmts[0], "sp_update_jobstep") || !strings.Contains(stmts[1], "sp_delete_jobstep") {
		t.Errorf("in the transaction:\n%s", strings.Join(stmts, "\n"))
	}
	if got := inst.Statements(); len(got) != len(stmts) {
		t.Errorf("statements outside the transaction:\n%s", strings.Join(got, "\n"))
	}
	if got := inst.TxLog(); !slices.Equal(got, []string{"BEGIN", "ROLLBACK"}) {
		t.Errorf("transactions %q, want one rolled back", got)
	}
}

// The dialog's OK files the edit under the step it was opened on.
func TestJobStepsEditReachesTheStepItWasOpenedOn(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t)

	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	setCommand(t, form, "EXEC dbo.usp_reindex_online")
	selectGridRow(t, grid, stepNameCol, "Check integrity")

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "@step_id = 2")
	if stmts := inst.Statements(); !strings.Contains(stmts[0], "@command = N'EXEC dbo.usp_reindex_online'") {
		t.Errorf("the edit landed with the wrong command:\n%s", stmts[0])
	}
}

// The dialog has no fields for a replication step: it opens read-only with only Close, says why, and an OK
// that reached it anyway changes nothing.
func TestJobStepsNeverWritesAReplicationStep(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t)

	selectGridRow(t, grid, stepNameCol, "Notify ops")
	d := openStep(t, form, "Edit...")
	for i := range d.forms {
		d.SelectPage(i)
		f := d.PageForm(i)
		if !f.ReadOnly() {
			t.Errorf("page %d of a replication step takes edits", i)
		}
		if note, ok := f.Rows()[0].(*propsheet.NoteRow); !ok || !strings.Contains(note.Text(), "Distribution steps are") {
			t.Errorf("page %d does not say why it is read-only", i)
		}
	}
	// Going back to a page must not add its note again.
	rows := len(d.general().Rows())
	d.Refresh(0)
	d.SelectPage(0)
	d.Refresh(0)
	if got := len(d.general().Rows()); got != rows {
		t.Errorf("a refresh took the page from %d rows to %d", rows, got)
	}
	if got := editorRow(t, d.general(), "Command").Value(); got != "-Publisher [SRV]" {
		t.Errorf("command shown = %q", got)
	}
	d.pressOK(t)

	if form.Dirty() {
		t.Error("looking at a read-only step made the page dirty")
	}
	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Errorf("a read-only step was written back:\n%s", strings.Join(stmts, "\n"))
	}
}

// Omitting @database_name is the only way to leave it unchanged; an unlisted
// database must not be rewritten to the first one.
func TestJobStepsUnchangedDatabaseIsNotSent(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t)

	selectGridRow(t, grid, stepNameCol, "Update stats")
	// An OK with nothing edited is not a change, though the list cannot show the
	// step's database.
	editStep(t, form, func(d *JobStepDialog) {
		if got := selectRow(t, d.general(), "Database").Value(); got != unchangedDatabaseItem {
			t.Fatalf("a step on a database the list cannot show selects %q, want the sentinel", got)
		}
	})
	if form.Dirty() {
		t.Fatal("OK on an untouched step made the page dirty")
	}
	setCommand(t, form, "EXEC dbo.usp_stats @full = 1")

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "@step_id = 4")
	if stmts := inst.Statements(); strings.Contains(stmts[0], "@database_name") {
		t.Errorf("the step's own database was rewritten:\n%s", stmts[0])
	}
}

// A new step on the wrong database runs its T-SQL somewhere unchosen.
func TestJobStepsAddCarriesTheDatabaseThatWasPicked(t *testing.T) {
	inst, apply, form, _ := loadJobStepsPage(t)

	addStep(t, form, "Purge archive", "EXEC dbo.usp_purge", "salesdb")

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "sp_add_jobstep @job_name = N'Nightly reindex', @step_name = N'Purge archive'")
	if stmts := inst.Statements(); !strings.Contains(stmts[0], "@database_name = N'salesdb'") {
		t.Errorf("the new step went to the wrong database:\n%s", stmts[0])
	}
}

// A panel field that differs subtly from its load would rewrite every step on
// every OK.
func TestJobStepsUntouchedPageWritesNothing(t *testing.T) {
	inst, apply, _, _ := loadJobStepsPage(t)

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Errorf("an untouched page wrote:\n%s", strings.Join(stmts, "\n"))
	}
}

// Move Up/Down reorder the page; the write is a fourth pass addressing msdb's
// future numbers, as a delete plus insert (msdb can't renumber in place).
//
// gosmo sends a reorder as one all-or-nothing batch (the definition exists
// only in memory in between; see gosmo's atomicBatch). The page applies inside
// InTransaction, so the batch is gosmo's in-transaction form: the page's
// transaction makes it atomic, and a ROLLBACK of its own would end that
// transaction (see gosmo's execAtomic). This asserts delete-before-insert
// order within it.
func TestJobStepsMoveUpReordersOnTheServer(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t)

	// Rebuild indexes is step 2; up makes it 1.
	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	clickButton(t, form, "Move Up")

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	stmts := inst.Statements()
	if len(stmts) != 1 {
		t.Fatalf("want one batch carrying the delete and the insert, got %d:\n%s", len(stmts), strings.Join(stmts, "\n"))
	}
	batch := stmts[0]
	if !strings.Contains(batch, "BEGIN TRY") || !strings.Contains(batch, "THROW") {
		t.Errorf("the reorder was not sent as one batch stopping at its first failure:\n%s", batch)
	}
	if strings.Contains(batch, "TRANSACTION") || strings.Contains(batch, "XACT_ABORT") {
		t.Errorf("the reorder inside the page's transaction carries transaction statements "+
			"of its own, which end the page's transaction on failure:\n%s", batch)
	}
	del := strings.Index(batch, "sp_delete_jobstep @job_name = N'Nightly reindex', @step_id = 2")
	if del < 0 {
		t.Errorf("the step is not removed from its old position:\n%s", batch)
	}
	add := strings.Index(batch, "sp_add_jobstep")
	if add < 0 || add < del {
		t.Errorf("the re-insert is missing or comes before the delete:\n%s", batch)
	}
	// The re-add must carry the full definition; omissions get defaulted.
	for _, want := range []string{"@step_id = 1", "@step_name = N'Rebuild indexes'", "@command = N'EXEC dbo.usp_reindex'", "@database_name = N'appdb'"} {
		if !strings.Contains(batch[add:], want) {
			t.Errorf("the re-inserted step lost %s:\n%s", want, batch)
		}
	}
	// The job started at Check integrity, now step 2; msdb would leave the
	// start at 1, which is Rebuild indexes after the move.
	if !strings.Contains(batch, "sp_update_job @job_name = N'Nightly reindex', @start_step_id = 2") {
		t.Errorf("the job's start step does not follow Check integrity to step 2:\n%s", batch)
	}
}

func TestJobStepsMoveSkipsPendingRemovalsAndRevertRestoresOrder(t *testing.T) {
	inst, _, form, grid := loadJobStepsPage(t)
	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	clickButton(t, form, "Delete")
	selectGridRow(t, grid, stepNameCol, "Update stats")
	editStep(t, form, func(d *JobStepDialog) { editText(t, d.general(), "Step name", "Updated stats") })
	clickButton(t, form, "Move Up")
	if grid.Row(1)[stepNameCol] != "Updated stats" || grid.Row(2)[stepNameCol] != "Notify ops" ||
		grid.SelectedRow() != 1 {
		t.Fatalf("wrong visible reorder: %v / %v, selected %d",
			grid.Row(1), grid.Row(2), grid.SelectedRow())
	}
	form.Revert()
	for i, want := range []string{"Check integrity", "Rebuild indexes", "Notify ops", "Update stats"} {
		if row := grid.Row(i); row == nil || row[stepNameCol] != want {
			t.Fatalf("reverted row %d = %v, want %q", i, row, want)
		}
	}
	if len(inst.Statements()) != 0 {
		t.Fatal("editing/reverting wrote to the server")
	}
}

// Moving a step and back writes nothing; orders are compared, not clicks.
func TestJobStepsMoveThereAndBackWritesNothing(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t)

	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	clickButton(t, form, "Move Up")
	clickButton(t, form, "Move Down")

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Errorf("statements = %v, want none", stmts)
	}
}

// reorderedStepIDs numbers the steps as the deletes leave them: removed ones close
// gaps, and new ones are not there yet.
func TestReorderedStepIDsUsesThePostApplyNumbering(t *testing.T) {
	step := func(id int) *jobStepEdit {
		return &jobStepEdit{orig: &gosmo.JobStep{StepID: id}}
	}
	a, b, c := step(1), step(2), step(3)
	b.Removing = true
	d := &jobStepEdit{IsNew: true, name: "added"}

	// Page order c, d, a with b removed: a and c become 1 and 2. The new step is
	// inserted afterwards.
	got := reorderedStepIDs([]*jobStepEdit{c, d, a, b})
	want := []int{2, 1}
	if !slices.Equal(got, want) {
		t.Errorf("reorderedStepIDs = %v, want %v", got, want)
	}

	// The same set in its own order isn't a reorder.
	if got := reorderedStepIDs([]*jobStepEdit{a, d, c, b}); got != nil {
		t.Errorf("reorderedStepIDs = %v for an unchanged order, want nil", got)
	}
}

// The command's parentheses pair at the caret on a T-SQL step only, a new one
// included, whatever step the dialog showed before.
func TestJobStepCommandMarksPairsOnlyInTSQL(t *testing.T) {
	_, _, form, grid := loadJobStepsPage(t)
	check := func(when, button string, want bool) {
		t.Helper()
		d := openStep(t, form, button)
		ed := editorRow(t, d.general(), "Command").Editor()
		ed.SetText("(1)")
		ed.SetGutterVisible(false)
		ed.SetBounds(0, 0, 10, 3)
		ed.Focus(true)
		s := tuikittest.NewScreen(10, 3)
		ed.Draw(s)
		if got := s.StyleAt(0, 0) == theme.StyleEditorPair() && s.StyleAt(2, 0) == theme.StyleEditorPair(); got != want {
			t.Errorf("%s: pair marked = %v, want %v", when, got, want)
		}
		d.Dismiss()
	}
	check("the first step", "Edit...", true)
	selectGridRow(t, grid, stepNameCol, "Notify ops")
	check("a replication step", "Edit...", false)
	check("New from a replication step", "New...", true)
	check("a replication step again", "Edit...", false)
	selectGridRow(t, grid, stepNameCol, "Update stats")
	check("back on a T-SQL step", "Edit...", true)
}

// A PowerShell command is shown with its own tabs, on the first selection too:
// what is a literal in T-SQL means nothing in it.
func TestANonTSQLStepsCommandKeepsItsTabs(t *testing.T) {
	const command = "if (1) {\n\tGet-Date\n}"
	panel := newJobStepPanel(defaultDatabaseItem, nil, jobStepTypes{}, 4)
	for _, tc := range []struct {
		subsystem, want string
	}{{powerShellSubsystem, command}, {tsqlSubsystem, "if (1) {\n    Get-Date\n}"}} {
		panel.write(&jobStepEdit{subsystem: tc.subsystem, command: command}, nil)
		if got := panel.commandField.Value(); got != tc.want {
			t.Errorf("%s: command = %q, want %q", tc.subsystem, got, tc.want)
		}
	}
}

// Every field of the dialog reaches the step, and comes back when it is opened
// again.
func TestJobStepDialogCarriesEveryField(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t)
	general := [][2]string{{"Step name", "Renamed by the test"}}
	texts := [][2]string{
		{"Retry attempts", "5"},
		{"Retry interval", "6"},
		{"Output file name", "/tmp/step.out"},
	}
	selects := [][2]string{
		{"On success action", "Go to step: [3] Notify ops"},
		{"On failure action", "Go to step: [4] Update stats"},
	}
	editStep(t, form, func(d *JobStepDialog) {
		for _, tc := range general {
			editText(t, d.general(), tc[0], tc[1])
		}
		editSelect(t, d.general(), "Database", "salesdb")
		editEditor(t, d.general(), "Command", "SELECT 1")
		for _, tc := range texts {
			editText(t, d.advanced(), tc[0], tc[1])
		}
		for _, tc := range selects {
			editSelect(t, d.advanced(), tc[0], tc[1])
		}
	})
	if got, want := grid.Row(0), []string{"1", "Renamed by the test", "TSQL", "Go to step 3", "Go to step 4"}; !slices.Equal(got, want) {
		t.Errorf("listed as %q, want %q", got, want)
	}

	d := openStep(t, form, "Edit...")
	for _, tc := range texts {
		if got := textRow(t, d.advanced(), tc[0]).Value(); got != tc[1] {
			t.Errorf("reopened: %s = %q, want %q", tc[0], got, tc[1])
		}
	}
	for _, tc := range selects {
		if got := selectRow(t, d.advanced(), tc[0]).Value(); got != tc[1] {
			t.Errorf("reopened: %s = %q, want %q", tc[0], got, tc[1])
		}
	}
	if got := selectRow(t, d.general(), "Database").Value(); got != "salesdb" {
		t.Errorf("reopened: Database = %q", got)
	}
	d.Dismiss()

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "sp_update_jobstep")
	for _, want := range []string{"@step_name = N'Renamed by the test'", "@database_name = N'salesdb'", "@command = N'SELECT 1'",
		"@on_success_action = 4", "@on_success_step_id = 3", "@on_fail_action = 4", "@on_fail_step_id = 4",
		"@retry_attempts = 5", "@retry_interval = 6", "@output_file_name = N'/tmp/step.out'"} {
		if !strings.Contains(inst.Statements()[0], want) {
			t.Errorf("the update lost %s:\n%s", want, inst.Statements()[0])
		}
	}
}

// The list's shorter texts stand for the same action codes as the dialog's.
func TestJobStepFlowText(t *testing.T) {
	for code, want := range map[int]string{
		1: "Quit with success", 2: "Quit with failure", 3: "Go to the next step", 4: "Go to step 7", 9: "9",
	} {
		if got := jobStepFlowText(nil, jobStepFlow{action: code, stepID: 7}); got != want {
			t.Errorf("action %d = %q, want %q", code, got, want)
		}
	}
}

// Cancel leaves the page as it was, for an edit and for a new step.
func TestJobStepDialogCancelChangesNothing(t *testing.T) {
	_, _, form, grid := loadJobStepsPage(t)
	for _, button := range []string{"Edit...", "New..."} {
		d := openStep(t, form, button)
		editText(t, d.general(), "Step name", "abandoned")
		d.Dismiss()
		if form.Dirty() || grid.Row(4) != nil || grid.Row(0)[stepNameCol] != "Check integrity" {
			t.Errorf("%s then Cancel changed the page", button)
		}
	}
}

// OK with a bad value stays open on the page at fault, one never opened too, and
// leaves the step alone.
func TestJobStepDialogRefusesABadValue(t *testing.T) {
	_, _, form, grid := loadJobStepsPage(t)
	d := openStep(t, form, "Edit...")
	editText(t, d.advanced(), "Retry attempts", "many")
	d.OnOK()
	if !d.Visible() || d.CurrentPage() != 1 || d.Message() == "" {
		t.Errorf("visible %v on page %d with message %q, want the Advanced page and a reason", d.Visible(), d.CurrentPage(), d.Message())
	}
	d.Dismiss()

	d = openStep(t, form, "New...")
	d.OnOK()
	if !d.Visible() || !strings.Contains(d.Message(), "needs a name") {
		t.Errorf("a nameless step: visible %v, message %q", d.Visible(), d.Message())
	}
	editText(t, d.general(), "Step name", "UPDATE stats")
	d.OnOK()
	if !d.Visible() || !strings.Contains(d.Message(), "two steps are named") {
		t.Errorf("a duplicate name: visible %v, message %q", d.Visible(), d.Message())
	}
	if form.Dirty() || grid.Row(4) != nil {
		t.Error("a refused step reached the page")
	}
}

// A login that cannot write the job still reads its steps: Enter opens one from
// the read-only page, and the dialog is read-only too.
func TestJobStepsOpenFromAReadOnlyPage(t *testing.T) {
	_, _, form, grid := loadJobStepsPage(t)
	form.SetReadOnly(true)
	for _, r := range form.Rows() {
		if gr, ok := r.(*propsheet.GridRow); ok {
			gr.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
			gr.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
		}
	}
	d := stepDialogs[form]
	if grid.SelectedRow() != 1 || !d.Visible() {
		t.Fatal("Enter opened no step")
	}
	if got := editorRow(t, d.general(), "Command").Value(); got != "EXEC dbo.usp_reindex" {
		t.Errorf("command shown = %q", got)
	}
	if !d.general().ReadOnly() {
		t.Error("the step can be edited from a read-only page")
	}
}

// TestJobStepsRefuseARenameOntoADeletedStepsName: Apply's updates run
// before deletes, so the deleted step still holds the name and
// sp_update_jobstep would fail the whole transaction.
func TestJobStepsRefuseARenameOntoADeletedStepsName(t *testing.T) {
	inst, _, form, grid := loadJobStepsPage(t)
	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	clickButton(t, form, "Delete")
	selectGridRow(t, grid, stepNameCol, "Check integrity")
	d := openStep(t, form, "Edit...")
	editText(t, d.general(), "Step name", "rebuild INDEXES")
	d.OnOK()

	const want = "step Rebuild indexes is still in use until its removal is applied"
	if !d.Visible() || !strings.Contains(d.Message(), want) {
		t.Fatalf("visible %v, message %q, want %q", d.Visible(), d.Message(), want)
	}
	if got := grid.Row(0)[stepNameCol]; got != "Check integrity" {
		t.Errorf("the refused rename is listed: %q", got)
	}
	if got := inst.Statements(); len(got) != 0 {
		t.Errorf("statements:\n%s", strings.Join(got, "\n"))
	}
}

// TestJobStepNamesFollowTheMsdbCollation: steps live in msdb, so a rename onto
// another step's name differing only in case is a duplicate under a _CI_ msdb
// and a new name under a _CS_ one, whatever the server's collation. Both
// Steps pages: Job Properties' reads msdb's collation itself, New Job's takes
// the one its prefetch read.
func TestJobStepNamesFollowTheMsdbCollation(t *testing.T) {
	for _, tt := range pendingAddCollations {
		job := jobRow(agentJobName, "Database Maintenance", "appuser", true, 0, 0, "")
		responses := append(agentJobResponses(job), jobStepsResponse(), agentDatabaseListResponse())
		sc, inst := newGConnWithMsdb(t, tt.collation, responses...)
		dialog, app := newFakeDialog(t)
		name := agentJobName
		form, _ := loadPageG(t, pageJobSteps(dialog, sc, &name), inst)
		selectGridRow(t, plainGrid(t, form), stepNameCol, "Check integrity")
		stepDialogs[form] = app.jobStepDialog()
		d := openStep(t, form, "Edit...")
		editText(t, d.general(), "Step name", "REBUILD INDEXES")
		d.OnOK()
		if d.Visible() != tt.refused {
			t.Errorf("Job Properties, msdb %s: rename onto a case variant: message %q, want refused %v", tt.collation, d.Message(), tt.refused)
		}

		sc, _ = newGConnWith(t, func(i *gosmotest.Info) { i.Collation = msdbOpposite(tt.collation) })
		app = newTestApp()
		form, _, _ = buildNewJobStepsPage(app, sc, &njobPrefetch{msdbCollation: tt.collation}, func() string { return "j" }, nil)
		stepDialogs[form] = app.jobStepDialog()
		addStep(t, form, "Purge", "", "")
		d = openStep(t, form, "New...")
		editText(t, d.general(), "Step name", "PURGE")
		d.OnOK()
		if d.Visible() != tt.refused {
			t.Errorf("New Job, msdb %s: PURGE beside Purge: message %q, want refused %v", tt.collation, d.Message(), tt.refused)
		}
	}
}

// insertStep inserts a step ahead of the named one, going to the listed choice
// (one of the On failure action items) on failure.
func insertStep(t *testing.T, form *propsheet.Form, grid *controls.DataGrid, before, name, onFail string) {
	t.Helper()
	selectGridRow(t, grid, stepNameCol, before)
	d := openStep(t, form, "Insert...")
	editText(t, d.general(), "Step name", name)
	if onFail != "" {
		editSelect(t, d.advanced(), "On failure action", onFail)
	}
	d.pressOK(t)
}

// wantStatements checks apply's statements, in order, each by its fragments.
func wantStatements(t *testing.T, inst *gFake, apply propApply, want ...[]string) {
	t.Helper()
	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	stmts := inst.Statements()
	if len(stmts) != len(want) {
		t.Fatalf("want %d statements, got %d:\n%s", len(want), len(stmts), strings.Join(stmts, "\n"))
	}
	for i, fragments := range want {
		for _, f := range fragments {
			if !strings.Contains(stmts[i], f) {
				t.Errorf("statement %d:\n%s\nwant it to contain: %s", i+1, stmts[i], f)
			}
		}
	}
}

// Insert puts the step ahead of the selected one, numbered as it will be, and the
// start step follows the step it names: sp_add_jobstep leaves it alone.
func TestJobStepsInsert(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPageStartingAt(t, 3)
	insertStep(t, form, grid, "Rebuild indexes", "Warm up", "Go to step: [5] Update stats")

	if got, want := grid.Row(1), []string{"2", "Warm up", tsqlSubsystem, "Go to the next step", "Go to step 5"}; !slices.Equal(got, want) {
		t.Errorf("listed as %q, want %q", got, want)
	}
	if grid.SelectedRow() != 1 || grid.Row(2)[0] != "3" {
		t.Errorf("selected row %d, then step %q; want the new step selected and the rest renumbered", grid.SelectedRow(), grid.Row(2)[0])
	}
	wantStatements(t, inst, apply,
		[]string{"sp_add_jobstep", "@step_name = N'Warm up'", "@on_fail_action = 4, @on_fail_step_id = 5", "@step_id = 2"},
		[]string{"sp_update_job ", "@start_step_id = 4"})
}

// A job that starts at step 1 starts at a step inserted first.
func TestJobStepsInsertFirstIsWhereTheJobStarts(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t)
	insertStep(t, form, grid, "Check integrity", "Warm up", "")
	wantStatements(t, inst, apply, []string{"sp_add_jobstep", "@step_name = N'Warm up'", "@step_id = 1"})
}

// sp_delete_jobstep leaves the start step alone too.
func TestJobStepsStartStepFollowsADelete(t *testing.T) {
	inst, apply, form, _ := loadJobStepsPageStartingAt(t, 3)
	clickButton(t, form, "Delete")
	wantStatements(t, inst, apply, []string{"sp_delete_jobstep", "@step_id = 1"}, []string{"@start_step_id = 2"})
}

// A move and an insert together: the reorder names only the steps the server has,
// and the new step goes in at its place.
func TestJobStepsInsertAndMove(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t)
	insertStep(t, form, grid, "Rebuild indexes", "Warm up", "")
	selectGridRow(t, grid, stepNameCol, "Update stats")
	clickButton(t, form, "Move Up")
	wantStatements(t, inst, apply,
		[]string{"@step_id = 4", "@step_name = N'Update stats'", "@step_id = 3"},
		[]string{"@step_name = N'Warm up'", "@step_id = 2"},
		[]string{"sp_update_jobstep", "@step_id = 5", "@on_success_action = 1,"}) // now last
}

// A step going to one that is not on the server yet cannot name it: it is written
// going to the next step, and again once the new step has a number.
func TestJobStepsGoToANewStep(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t)
	insertStep(t, form, grid, "Update stats", "Clean up", "")
	insertStep(t, form, grid, "Rebuild indexes", "Warm up", "Go to step: [5] Clean up")
	selectGridRow(t, grid, stepNameCol, "Check integrity")
	editStep(t, form, func(d *JobStepDialog) {
		editSelect(t, d.advanced(), "On success action", "Go to step: [5] Clean up")
	})
	wantStatements(t, inst, apply,
		[]string{"sp_update_jobstep", "@step_id = 1", "@on_success_action = 3, @on_success_step_id = 0"},
		[]string{"@step_name = N'Warm up'", "@on_fail_action = 3, @on_fail_step_id = 0", "@step_id = 2"},
		[]string{"@step_name = N'Clean up'", "@step_id = 5"},
		[]string{"sp_update_jobstep", "@step_id = 1", "@on_success_action = 4, @on_success_step_id = 5, @on_fail_action = 2"},
		[]string{"sp_update_jobstep", "@step_id = 2", "@on_success_action = 3, @on_success_step_id = 0, @on_fail_action = 4, @on_fail_step_id = 5"})
}

// Script Changes writes nothing, so nothing on the way may expect the inserted
// step to be on the server.
func TestJobStepsInsertScripts(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t)
	insertStep(t, form, grid, "Update stats", "Clean up", "")
	insertStep(t, form, grid, "Rebuild indexes", "Warm up", "Go to step: [5] Clean up")
	ctx, script := gosmo.WithScript(t.Context())
	if err := apply(ctx); err != nil {
		t.Fatalf("scripting: %v", err)
	}
	if script.Len() != 3 || len(inst.Statements()) != 0 {
		t.Errorf("scripted %d statements and ran %d, want 3 and none", script.Len(), len(inst.Statements()))
	}
}

// goToRows is jobStepsResponse with step 1 going to step 4 on success and step 3 (an
// SSIS one) going to step 2 on failure.
func goToRows() fakeResponse {
	r := jobStepsResponse()
	r.rows[0][5], r.rows[0][6] = int64(4), int64(4)
	r.rows[2][7], r.rows[2][8] = int64(4), int64(2)
	return r
}

// A "go to" follows its step through inserts, moves and renames, with nothing to
// write for it: msdb and gosmo do the same. Deleting its step makes it a quit.
func TestJobStepsGoToFollowsItsStep(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t, goToRows())
	check := func(when string, row int, want ...string) {
		t.Helper()
		if got := grid.Row(row)[3:]; !slices.Equal(got, want) {
			t.Errorf("%s: row %d goes %q, want %q", when, row, got, want)
		}
	}
	check("loaded", 0, "Go to step 4", "Quit with failure")
	insertStep(t, form, grid, "Rebuild indexes", "Warm up", "")
	check("after an insert", 0, "Go to step 5", "Quit with failure")
	check("after an insert", 3, "Go to the next step", "Go to step 3")
	if err := apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertOneStatement(t, inst, "sp_add_jobstep")

	selectGridRow(t, grid, stepNameCol, "Update stats")
	clickButton(t, form, "Delete")
	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	clickButton(t, form, "Delete")
	check("its step deleted", 0, "Quit with success", "Quit with failure")
	check("its step deleted", 2, "Go to the next step", "Quit with failure")
	selectGridRow(t, grid, stepNameCol, "Check integrity")
	d := openStep(t, form, "Edit...")
	row := selectRow(t, d.advanced(), "On success action")
	if want := append(slices.Clone(jobStepOnActionItems), "Go to step: [2] Warm up", "Go to step: [3] Notify ops"); !slices.Equal(row.Items(), want) || row.Value() != want[0] {
		t.Errorf("offers %q on %q, want %q", row.Items(), row.Value(), want)
	}
	d.Dismiss()
	form.Revert()
	check("reverted", 0, "Go to step 4", "Quit with failure")
}

// A number naming no step of the job is shown, and kept by an edit elsewhere.
func TestJobStepsKeepAGoToThatNamesNoStep(t *testing.T) {
	r := jobStepsResponse()
	r.rows[0][5], r.rows[0][6] = int64(4), int64(9)
	inst, apply, form, _ := loadJobStepsPage(t, r)
	editStep(t, form, func(d *JobStepDialog) {
		if got := selectRow(t, d.advanced(), "On success action").Value(); got != "Go to step 9" {
			t.Errorf("shown as %q", got)
		}
		editEditor(t, d.general(), "Command", "SELECT 1")
	})
	wantStatements(t, inst, apply, []string{"@on_success_action = 4, @on_success_step_id = 9"})
}

// Next and Previous keep the edits of the step they leave, stay on the page they
// were pressed on, read-only steps included, and stop at the ends; a step OK would
// refuse is not left. Cancel then drops only the step it is pressed on.
func TestJobStepDialogNextAndPrevious(t *testing.T) {
	_, _, form, grid := loadJobStepsPage(t)
	d := openStep(t, form, "Edit...")
	if d.CanStep(-1) || !d.CanStep(1) {
		t.Error("the first step: want Next only")
	}
	editText(t, d.general(), "Step name", "")
	d.OnStep(1)
	if d.spec.step.origName != "Check integrity" || d.Message() == "" {
		t.Fatalf("a nameless step was left for %q, message %q", d.spec.step.name, d.Message())
	}
	editText(t, d.general(), "Step name", "Checked")
	d.SelectPage(1)
	d.OnStep(1)
	if grid.Row(0)[stepNameCol] != "Checked" {
		t.Errorf("Next dropped the edit: %q", grid.Row(0))
	}
	if d.spec.step.name != "Rebuild indexes" || d.CurrentPage() != 1 || grid.SelectedRow() != 1 {
		t.Errorf("on %q, page %d, row %d; want Rebuild indexes on Advanced, selected", d.spec.step.name, d.CurrentPage(), grid.SelectedRow())
	}
	if items := selectRow(t, d.advanced(), "On success action").Items(); !slices.Contains(items, "Go to step: [1] Checked") {
		t.Errorf("the rename is not in the list: %q", items)
	}
	d.OnStep(1)
	if f := d.PageForm(1); d.spec.step.name != "Notify ops" || !f.ReadOnly() {
		t.Errorf("on %q, read-only %v; want the replication step read-only", d.spec.step.name, f.ReadOnly())
	}
	d.OnStep(1)
	if f := d.PageForm(1); d.spec.step.name != "Update stats" || f.ReadOnly() || d.CanStep(1) {
		t.Errorf("on %q, read-only %v, Next %v; want Update stats, writable, last", d.spec.step.name, f.ReadOnly(), d.CanStep(1))
	}
	d.OnStep(1)
	d.OnStep(-1)
	d.OnStep(-1)
	editText(t, d.general(), "Step name", "abandoned")
	d.Dismiss()
	if grid.Row(0)[stepNameCol] != "Checked" || grid.Row(1)[stepNameCol] != "Rebuild indexes" {
		t.Errorf("after Cancel: %q, %q", grid.Row(0), grid.Row(1))
	}
}

// sp_delete_jobstep loses a "go to" the step after the deleted one as well as one
// to the deleted step. Only that one is written back; the others msdb renumbers.
func TestJobStepsDeleteKeepsAGoToTheStepAfter(t *testing.T) {
	r := goToRows()
	r.rows[2][7], r.rows[2][8] = int64(4), int64(4)
	r.rows[3][7], r.rows[3][8] = int64(4), int64(1)
	inst, apply, form, grid := loadJobStepsPage(t, r)
	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	clickButton(t, form, "Delete")
	wantStatements(t, inst, apply, []string{"sp_delete_jobstep", "@step_id = 2"})

	r.rows[0][6] = int64(3) // the step after the deleted one
	inst, apply, form, grid = loadJobStepsPage(t, r)
	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	clickButton(t, form, "Delete")
	wantStatements(t, inst, apply, []string{"sp_delete_jobstep", "@step_id = 2"},
		[]string{"sp_update_jobstep", "@step_id = 1", "@on_success_action = 4, @on_success_step_id = 2"})
}

// Start at Step starts the step selected at the press, by the name the server
// has: a pending rename is not there yet. A step not added yet is refused before
// anything is sent.
func TestJobStepsStartAtStep(t *testing.T) {
	inst, _, form, grid := loadJobStepsPage(t)
	app := stepDialogs[form].app

	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	editStep(t, form, func(d *JobStepDialog) { editText(t, d.general(), "Step name", "Renamed") })
	clickButton(t, form, "Start at Step")
	selectGridRow(t, grid, stepNameCol, "Update stats") // the press decided already
	waitAndDrain(t, app)
	if got, want := staticValue(t, form, "Last action"), "Job started at step Rebuild indexes"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	args, ok := inst.ExecArgs("sp_start_job")
	if !ok || !slices.Equal(args, []any{agentJobName, "Rebuild indexes"}) {
		t.Errorf("sp_start_job arguments = %q", args)
	}

	addStep(t, form, "Brand new", "SELECT 1", "")
	selectGridRow(t, grid, stepNameCol, "Brand new")
	sent := inst.QueryCount()
	clickButton(t, form, "Start at Step")
	if got, want := staticValue(t, form, "Last action"), "Error: select an existing step first"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	if inst.QueryCount() != sent {
		t.Error("a step not on the server was sent to it")
	}
}

// Script Changes of a move together with an edit or a delete: the reorder puts a
// moved step back whole, so it must have it as the script's earlier statements
// leave it, which the server, having run none of them, does not.
func TestJobStepsReorderScriptsOnTopOfTheOtherChanges(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t)
	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	setCommand(t, form, "EXEC dbo.usp_new")
	clickButton(t, form, "Move Up")
	selectGridRow(t, grid, stepNameCol, "Notify ops")
	clickButton(t, form, "Delete")
	ctx, script := gosmo.WithScript(t.Context())
	if err := apply(ctx); err != nil {
		t.Fatalf("scripting: %v", err)
	}
	if len(inst.Statements()) != 0 {
		t.Errorf("scripting ran %q", inst.Statements())
	}
	text := script.String()
	add := strings.Index(text, "sp_add_jobstep")
	if add < 0 {
		t.Fatalf("no step re-added:\n%s", text)
	}
	for _, want := range []string{"@step_name = N'Rebuild indexes'", "@command = N'EXEC dbo.usp_new'", "@database_name = N'appdb'", "@step_id = 1"} {
		if !strings.Contains(text[add:], want) {
			t.Errorf("the moved step is re-added without %s:\n%s", want, text)
		}
	}
}

// A start step past the last one fails the job ("tried to run a non-existent
// step"), and msdb leaves it there when the step it named is deleted.
func TestJobStepsDeletingTheLastStepItStartsAt(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPageStartingAt(t, 4)
	selectGridRow(t, grid, stepNameCol, "Update stats")
	clickButton(t, form, "Delete")
	wantStatements(t, inst, apply, []string{"sp_delete_jobstep", "@step_id = 4"},
		[]string{"sp_update_jobstep", "@step_id = 3"}, // last now: quits
		[]string{"sp_update_job ", "@start_step_id = 1"})
}

// The editor folds CRLF and expands tabs on load; an edit of another field must
// not write that back.
func TestJobStepsEditElsewhereKeepsTheCommandAsStored(t *testing.T) {
	const command = "SELECT 1\r\n\t, 2"
	r := jobStepsResponse()
	r.rows[0][3] = command
	inst, apply, form, _ := loadJobStepsPage(t, r)
	editStep(t, form, func(d *JobStepDialog) { editText(t, d.advanced(), "Retry attempts", "2") })
	wantStatements(t, inst, apply, []string{"sp_update_jobstep", "@retry_attempts = 2", "@command = N'" + command + "'"})
}
