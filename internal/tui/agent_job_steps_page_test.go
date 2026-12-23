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

// jobStepRow is one row of the 23-column sysjobsteps SELECT. The last six
// (proxy, additional parameters, CmdExec success code, server, run-as user, OS
// priority) are read because a reorder carries them back through
// sp_add_jobstep.
func jobStepRow(id int64, name, subsystem, command, database string) []driver.Value {
	return []driver.Value{
		id, name, subsystem, command, database,
		int64(3), int64(0), int64(2), int64(0),
		int64(1), int64(0), int64(0), int64(0),
		int64(0), int64(0), "", int64(0),
		"", "", int64(0), "", "", int64(0),
	}
}

// jobStepsResponse scripts four steps: two T-SQL, a PowerShell step (listed,
// never written), and a T-SQL step whose database isn't listed (the
// "(unchanged)" case).
func jobStepsResponse() fakeResponse {
	return fakeResponse{match: "FROM   msdb.dbo.sysjobsteps", cols: 23, rows: [][]driver.Value{
		jobStepRow(1, "Check integrity", tsqlSubsystem, "DBCC CHECKDB", "appdb"),
		jobStepRow(2, "Rebuild indexes", tsqlSubsystem, "EXEC dbo.usp_reindex", "appdb"),
		jobStepRow(3, "Notify ops", "PowerShell", "Send-MailMessage", ""),
		jobStepRow(4, "Update stats", tsqlSubsystem, "EXEC dbo.usp_stats", "archivedb"),
	}}
}

// loadJobStepsPage loads the Steps page over jobStepsResponse; first answers
// ahead of every other, such as a statement's failure.
func loadJobStepsPage(t *testing.T, first ...fakeResponse) (*gFake, propApply, *propsheet.Form, *controls.DataGrid) {
	t.Helper()
	job := jobRow(agentJobName, "Database Maintenance", "appuser", true, 0, 0, "")
	responses := append(first, agentJobResponses(job)...)
	responses = append(responses, jobStepsResponse(), agentDatabaseListResponse(),
		// A reorder reads the start step (step 1) to carry it with its step.
		fakeResponse{match: "SELECT start_step_id FROM msdb.dbo.sysjobs", cols: 1, rows: [][]driver.Value{{int64(1)}}})
	sc, inst := newGConn(t, responses...)
	dialog, _ := newFakeDialog(t)
	name := agentJobName
	form, apply := loadPageG(t, pageJobSteps(dialog, sc, &name), inst)
	grid := plainGrid(t, form)
	if grid.Row(3) == nil {
		t.Fatal("the step grid has fewer than four rows — the fake is under-scripted, not the page wrong")
	}
	return inst, apply, form, grid
}

// sp_delete_jobstep renumbers later steps, so updates precede deletes, which
// run descending. Only the statements show the order.
func TestJobStepsRunsUpdatesThenDescendingDeletesThenAdds(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t)

	// Edit step 1, delete 2 and 4, add one.
	editEditor(t, form, "Command", "DBCC CHECKDB WITH NO_INFOMSGS")
	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	clickButton(t, form, "Delete")
	selectGridRow(t, grid, stepNameCol, "Update stats")
	clickButton(t, form, "Delete")
	editText(t, form, "Step name", "Reorganize")
	editEditor(t, form, "Command", "EXEC dbo.usp_reorg")
	clickButton(t, form, "New")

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

// TestJobStepsFailureRollsBackEveryPass: the passes are one transaction
// (N2), so the delete failing after the update ran rolls the update back
// too, and nothing runs after the failure.
func TestJobStepsFailureRollsBackEveryPass(t *testing.T) {
	refused := errors.New("Msg 14262")
	inst, apply, form, grid := loadJobStepsPage(t, fakeResponse{match: "sp_delete_jobstep", err: refused})

	editEditor(t, form, "Command", "DBCC CHECKDB WITH NO_INFOMSGS")
	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	clickButton(t, form, "Delete")
	editText(t, form, "Step name", "Reorganize")
	editEditor(t, form, "Command", "EXEC dbo.usp_reorg")
	clickButton(t, form, "New")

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

// Moving the cursor files the panel to the row being left; committing to the
// new row would copy one step's command onto another.
func TestJobStepsCommitsTheStepTheGridMovedOffOf(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t)

	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	editEditor(t, form, "Command", "EXEC dbo.usp_reindex_online")
	selectGridRow(t, grid, stepNameCol, "Check integrity")

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "@step_id = 2")
	if stmts := inst.Statements(); !strings.Contains(stmts[0], "@command = N'EXEC dbo.usp_reindex_online'") {
		t.Errorf("the edit landed with the wrong command:\n%s", stmts[0])
	}
}

// A PowerShell step written back through the T-SQL form would run its script as
// T-SQL. Two guards (commitCurrent and planJobStepWrites' editable check) each
// suffice; this test fails only if both go.
func TestJobStepsNeverWritesANonTSQLStep(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t)

	selectGridRow(t, grid, stepNameCol, "Notify ops")
	editEditor(t, form, "Command", "SELECT 1")
	selectGridRow(t, grid, stepNameCol, "Check integrity")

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
	if got := selectRow(t, form, "Database").Value(); got != unchangedDatabaseItem {
		t.Fatalf("a step on a database the list cannot show selects %q, want the sentinel", got)
	}
	editEditor(t, form, "Command", "EXEC dbo.usp_stats @full = 1")

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "@step_id = 4")
	if stmts := inst.Statements(); strings.Contains(stmts[0], "@database_name") {
		t.Errorf("the step's own database was rewritten:\n%s", stmts[0])
	}
}

// New reads the same panel; a new step on the wrong database runs its T-SQL
// somewhere unchosen.
func TestJobStepsAddCarriesTheDatabaseThatWasPicked(t *testing.T) {
	inst, apply, form, _ := loadJobStepsPage(t)

	editText(t, form, "Step name", "Purge archive")
	editEditor(t, form, "Command", "EXEC dbo.usp_purge")
	editSelect(t, form, "Database", "salesdb")
	clickButton(t, form, "New")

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
	editText(t, form, "Step name", "Updated stats")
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

func TestJobStepsMoveKeepsTheReadOnlySubsystemExplanation(t *testing.T) {
	inst, _, form, grid := loadJobStepsPage(t)
	selectGridRow(t, grid, stepNameCol, "Notify ops")
	want := hintText(t, form)
	if !strings.Contains(want, "PowerShell") || !strings.Contains(want, "read-only") {
		t.Fatal("setup did not explain the selected PowerShell step's restriction")
	}
	for _, button := range []string{"Move Up", "Move Down"} {
		clickButton(t, form, button)
		if row := grid.Row(grid.SelectedRow()); row == nil || row[stepNameCol] != "Notify ops" {
			t.Fatalf("%s did not retain the moved step's selection", button)
		}
		if got := hintText(t, form); got != want {
			t.Fatalf("%s changed the read-only explanation to %q", button, got)
		}
	}
	selectGridRow(t, grid, stepNameCol, "Check integrity")
	if got := hintText(t, form); got != "" {
		t.Fatalf("the editable step retained the subsystem explanation: %q", got)
	}
	if len(inst.Statements()) != 0 {
		t.Fatal("moving unsubmitted steps wrote to the server")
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

// reorderedStepIDs uses post-pass numbering: removed steps close gaps and new
// steps go last.
func TestReorderedStepIDsUsesThePostApplyNumbering(t *testing.T) {
	step := func(id int) *jobStepEdit {
		return &jobStepEdit{orig: &gosmo.JobStep{StepID: id}, stepID: id}
	}
	a, b, c := step(1), step(2), step(3)
	b.Removing = true
	d := &jobStepEdit{IsNew: true, name: "added"}

	// Page order c, a, d with b removed: a and c become 1 and 2, the new step
	// 3.
	got := reorderedStepIDs([]*jobStepEdit{c, a, b, d})
	want := []int{2, 1, 3}
	if !slices.Equal(got, want) {
		t.Errorf("reorderedStepIDs = %v, want %v", got, want)
	}

	// The same set in its own order isn't a reorder.
	if got := reorderedStepIDs([]*jobStepEdit{a, c, b, d}); got != nil {
		t.Errorf("reorderedStepIDs = %v for an unchanged order, want nil", got)
	}
}

// The command's parentheses pair at the caret on a T-SQL step only, and again
// once no step is selected, the panel then seeding a new T-SQL one.
func TestJobStepCommandMarksPairsOnlyInTSQL(t *testing.T) {
	_, _, form, grid := loadJobStepsPage(t)
	ed := editorRow(t, form, "Command").Editor()
	check := func(when string, want bool) {
		t.Helper()
		ed.SetText("(1)")
		ed.SetGutterVisible(false)
		ed.SetBounds(0, 0, 10, 3)
		ed.Focus(true)
		s := tuikittest.NewScreen(10, 3)
		ed.Draw(s)
		if got := s.StyleAt(0, 0) == theme.StyleEditorPair() && s.StyleAt(2, 0) == theme.StyleEditorPair(); got != want {
			t.Errorf("%s: pair marked = %v, want %v", when, got, want)
		}
	}
	check("the first step", true)
	selectGridRow(t, grid, stepNameCol, "Notify ops")
	check("a PowerShell step", false)
	clickButton(t, form, "New")
	check("New from a PowerShell step", true)
	selectGridRow(t, grid, stepNameCol, "Notify ops")
	selectGridRow(t, grid, stepNameCol, "Update stats")
	check("back on a T-SQL step", true)
}

// A PowerShell command is shown with its own tabs, on the first selection too:
// what is a literal in T-SQL means nothing in it.
func TestANonTSQLStepsCommandKeepsItsTabs(t *testing.T) {
	const command = "if (1) {\n\tGet-Date\n}"
	panel := newJobStepPanel(defaultDatabaseItem, nil, 4)
	for _, tc := range []struct {
		tsql bool
		want string
	}{{false, command}, {true, "if (1) {\n    Get-Date\n}"}} {
		panel.setTSQL(tc.tsql)
		panel.write(&jobStepEdit{command: command, onSuccessAction: 1, onFailAction: 1})
		if got := panel.commandField.Value(); got != tc.want {
			t.Errorf("T-SQL %v: command = %q, want %q", tc.tsql, got, tc.want)
		}
	}
}

// A non-T-SQL step's command refuses typing that would be discarded (and whose
// text a write-back would run).
func TestANonTSQLStepsCommandRefusesTyping(t *testing.T) {
	_, _, form, grid := loadJobStepsPage(t)
	row := editorRow(t, form, "Command")
	typeX := func() { row.HandleKey(tcell.NewEventKey(tcell.KeyRune, "X", tcell.ModNone)) }

	selectGridRow(t, grid, stepNameCol, "Notify ops")
	before := row.Value()
	typeX()
	if row.Value() != before {
		t.Errorf("a PowerShell step's command took typing: %q", row.Value())
	}

	// The gate lifts on a T-SQL step.
	selectGridRow(t, grid, stepNameCol, "Check integrity")
	before = row.Value()
	typeX()
	if row.Value() == before {
		t.Error("a T-SQL step's command refused typing")
	}
}

// The whole panel refuses typing for a non-T-SQL step (commitCurrent reads
// every row), and the gate lifts again on a T-SQL step.
func TestANonTSQLStepsWholeEditPanelRefusesTyping(t *testing.T) {
	inst, apply, form, grid := loadJobStepsPage(t)

	texts := [][2]string{
		{"Step name", "Renamed by the test"},
		{"On success go to step", "7"},
		{"On failure go to step", "9"},
		{"Retry attempts", "5"},
		{"Retry interval", "6"},
		{"Output file name", "/tmp/step.out"},
	}
	selects := [][2]string{
		{"Database", "salesdb"},
		{"On success action", jobStepOnActionItems[0]},
		{"On failure action", jobStepOnActionItems[2]},
	}

	selectGridRow(t, grid, stepNameCol, "Notify ops")
	for _, tc := range texts {
		row := textRow(t, form, tc[0])
		before := row.Value()
		row.Edit(tc[1])
		if row.Value() != before {
			t.Errorf("a PowerShell step's %q took an edit: %q", tc[0], row.Value())
		}
		if row.Dirty() {
			t.Errorf("a PowerShell step's %q went dirty", tc[0])
		}
	}
	for _, tc := range selects {
		row := selectRow(t, form, tc[0])
		before := row.Value()
		row.Edit(slices.Index(row.Items(), tc[1]))
		if row.Value() != before {
			t.Errorf("a PowerShell step's %q took an edit: %q", tc[0], row.Value())
		}
		if row.Dirty() {
			t.Errorf("a PowerShell step's %q went dirty", tc[0])
		}
	}

	// Move off the row so commitCurrent runs, then apply: nothing may reach the
	// step or server.
	selectGridRow(t, grid, stepNameCol, "Check integrity")
	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Errorf("a read-only step's panel reached the server:\n%s", strings.Join(stmts, "\n"))
	}

	// The gate lifts on "Check integrity", selected above.
	for _, tc := range texts {
		editText(t, form, tc[0], tc[1])
	}
	for _, tc := range selects {
		editSelect(t, form, tc[0], tc[1])
	}
}

// TestJobStepsRefuseARenameOntoADeletedStepsName: Add refuses a duplicate, but
// a rename in the panel is checked only before Apply — where updates run
// before deletes, so the deleted step still holds the name and
// sp_update_jobstep would fail the whole transaction.
func TestJobStepsRefuseARenameOntoADeletedStepsName(t *testing.T) {
	inst, _, form, grid := loadJobStepsPage(t)
	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	clickButton(t, form, "Delete")
	selectGridRow(t, grid, stepNameCol, "Check integrity")
	editText(t, form, "Step name", "rebuild INDEXES")
	form.Commit()

	const want = "step Rebuild indexes is still in use until its removal is applied"
	if err := form.Validate(); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("validate = %v, want %q", err, want)
	}
	if got := inst.Statements(); len(got) != 0 {
		t.Errorf("statements:\n%s", strings.Join(got, "\n"))
	}
}

// TestJobStepsGridShowsTheEditOnceMovedOff. The grid redraws after the
// commit, so the step moved off shows the name Apply will send rather than the
// one loaded.
func TestJobStepsGridShowsTheEditOnceMovedOff(t *testing.T) {
	_, _, form, grid := loadJobStepsPage(t)

	selectGridRow(t, grid, stepNameCol, "Rebuild indexes")
	editText(t, form, "Step name", "Rebuild indexes online")
	selectGridRow(t, grid, stepNameCol, "Check integrity")

	if gridRowIndex(t, grid, stepNameCol, "Rebuild indexes online") != 1 {
		t.Error("the renamed step is not on its row")
	}
}

// TestJobStepNamesFollowTheMsdbCollation: steps live in msdb, so a rename onto
// another step's name differing only in case is a duplicate under a _CI_ msdb
// and a new name under a _CS_ one, whatever the server's collation (C1). Both
// Steps pages: Job Properties' reads msdb's collation itself, New Job's takes
// the one its prefetch read.
func TestJobStepNamesFollowTheMsdbCollation(t *testing.T) {
	for _, tt := range pendingAddCollations {
		job := jobRow(agentJobName, "Database Maintenance", "appuser", true, 0, 0, "")
		responses := append(agentJobResponses(job), jobStepsResponse(), agentDatabaseListResponse())
		sc, inst := newGConnWithMsdb(t, tt.collation, responses...)
		dialog, _ := newFakeDialog(t)
		name := agentJobName
		form, _ := loadPageG(t, pageJobSteps(dialog, sc, &name), inst)
		selectGridRow(t, plainGrid(t, form), stepNameCol, "Check integrity")
		editText(t, form, "Step name", "REBUILD INDEXES")
		form.Commit()
		if err := form.Validate(); (err != nil) != tt.refused {
			t.Errorf("Job Properties, msdb %s: rename onto a case variant: validate = %v, want refused %v", tt.collation, err, tt.refused)
		}

		sc, _ = newGConnWith(t, func(i *gosmotest.Info) { i.Collation = msdbOpposite(tt.collation) })
		form, _, _ = buildNewJobStepsPage(sc, &njobPrefetch{msdbCollation: tt.collation}, func() string { return "j" }, 4)
		editText(t, form, "Step name", "Purge")
		clickButton(t, form, "New")
		editText(t, form, "Step name", "PURGE")
		clickButton(t, form, "New")
		if got := strings.Contains(hintText(t, form), "already listed"); got != tt.refused {
			t.Errorf("New Job, msdb %s: PURGE beside Purge refused = %v (hint %q), want %v", tt.collation, got, hintText(t, form), tt.refused)
		}
	}
}
