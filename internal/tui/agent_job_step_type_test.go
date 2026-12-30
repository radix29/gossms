package tui

import (
	"database/sql/driver"
	"slices"
	"strings"
	"testing"

	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
)

// loadTypedSteps loads the Steps page over three steps, T-SQL, CmdExec and
// PowerShell, the last two under a proxy: ops, which is listed for both types, and
// gone, which is not listed. ps is a proxy of PowerShell's only.
func loadTypedSteps(t *testing.T, more ...fakeResponse) (*gFake, propApply, *propsheet.Form, *controls.DataGrid) {
	t.Helper()
	tsql := jobStepRow(1, "Load", "tsql", "SELECT 1", "appdb")
	tsql[16] = int64(4 + 2) // step output in the history, output file appended to
	cmd := jobStepRow(2, "Copy", "CmdExec", "copy a b", "")
	cmd[16], cmd[17], cmd[19], cmd[22] = int64(64), "ops", int64(3), int64(-1)
	ps := jobStepRow(3, "Report", "PowerShell", "Get-Date", "")
	ps[5], ps[17] = int64(1), "gone"
	proxy := func(subsystem string, names ...string) fakeResponse {
		r := fakeResponse{match: "sysproxysubsystem", arg: subsystem, cols: 4}
		for i, n := range names {
			r.rows = append(r.rows, []driver.Value{int64(i + 1), n, true, ""})
		}
		return r
	}
	return loadJobSteps(t, 1, 3, append(more,
		fakeResponse{match: "FROM   msdb.dbo.sysjobsteps", cols: 24, rows: [][]driver.Value{tsql, cmd, ps}},
		proxy(cmdExecSubsystem, "ops"), proxy(powerShellSubsystem, "ops", "ps"), proxy(ssisSubsystem, "etl"))...)
}

func applyOneStatement(t *testing.T, inst *gFake, apply propApply, want ...string) {
	t.Helper()
	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	stmts := inst.Statements()
	if len(stmts) != 1 {
		t.Fatalf("%d statements, want one:\n%s", len(stmts), strings.Join(stmts, "\n"))
	}
	for _, w := range want {
		if !strings.Contains(stmts[0], w) {
			t.Errorf("no %s in\n%s", w, stmts[0])
		}
	}
}

// Each type lists its own proxies, plus the one the step already runs under, and
// has only the rows it uses.
func TestJobStepDialogFollowsTheType(t *testing.T) {
	_, _, form, grid := loadTypedSteps(t)
	for _, tc := range []struct {
		step, typeName string
		runAs          []string
		selected       string
		database, code bool
		comment        string
	}{
		{"Load", "Transact-SQL script (T-SQL)", []string{noRunAsItem}, noRunAsItem, true, false, "--"},
		{"Copy", "Operating system (CmdExec)", []string{agentServiceAccountItem, "ops"}, "ops", false, true, ""},
		{"Report", "PowerShell", []string{agentServiceAccountItem, "ops", "ps", "gone"}, "gone", false, false, "#"},
	} {
		selectGridRow(t, grid, stepNameCol, tc.step)
		d := openStep(t, form, "Edit...")
		f := d.general()
		if f.ReadOnly() {
			t.Errorf("%s is read-only", tc.step)
		}
		if got := selectRow(t, f, "Type").Value(); got != tc.typeName {
			t.Errorf("%s: type %q, want %q", tc.step, got, tc.typeName)
		}
		runAs := selectRow(t, f, "Run as")
		if !slices.Equal(runAs.Items(), tc.runAs) || runAs.Value() != tc.selected || runAs.Enabled() != (len(tc.runAs) > 1) {
			t.Errorf("%s: Run as %q of %q, enabled %v", tc.step, runAs.Value(), runAs.Items(), runAs.Enabled())
		}
		if got := selectRow(t, f, "Database").Enabled(); got != tc.database {
			t.Errorf("%s: Database enabled %v", tc.step, got)
		}
		if got := textRow(t, f, "Success exit code").Enabled(); got != tc.code {
			t.Errorf("%s: Success exit code enabled %v", tc.step, got)
		}
		if got := editorRow(t, f, "Command").Editor().LineComment(); got != tc.comment {
			t.Errorf("%s: comments with %q, want %q", tc.step, got, tc.comment)
		}
		d.pressOK(t)
	}
	if form.Dirty() {
		t.Error("opening the steps and pressing OK changed the page")
	}
}

func TestNewPowerShellStep(t *testing.T) {
	inst, apply, form, grid := loadTypedSteps(t)
	d := openStep(t, form, "New...")
	editText(t, d.general(), "Step name", "Mail")
	editSelect(t, d.general(), "Database", "salesdb")
	editSelect(t, d.general(), "Type", "PowerShell")
	editSelect(t, d.general(), "Run as", "ps")
	editEditor(t, d.general(), "Command", "Send-MailMessage")
	d.pressOK(t)
	if got := grid.Row(3)[2]; got != powerShellSubsystem {
		t.Errorf("listed as %q", got)
	}
	applyOneStatement(t, inst, apply, "sp_add_jobstep", "@subsystem = N'PowerShell'", "@proxy_name = N'ps'", "@command = N'Send-MailMessage'")
	if strings.Contains(inst.Statements()[0], "@database_name") {
		t.Error("the database picked before the type was changed is sent")
	}
}

// Taking a step off its proxy has to send an empty name: omitted is "keep". What
// the dialog does not show goes back as stored.
func TestJobStepOffItsProxy(t *testing.T) {
	inst, apply, form, grid := loadTypedSteps(t)
	selectGridRow(t, grid, stepNameCol, "Copy")
	editStep(t, form, func(d *JobStepDialog) {
		editSelect(t, d.general(), "Run as", agentServiceAccountItem)
		editText(t, d.general(), "Success exit code", "-5")
	})
	applyOneStatement(t, inst, apply, "sp_update_jobstep", "@step_id = 2", "@proxy_name = N''", "@cmdexec_success_code = -5", "@flags = 64", "@os_run_priority = -1")
}

// A change of type takes the old type's flags with it, which msdb would refuse.
func TestJobStepChangesType(t *testing.T) {
	inst, apply, form, _ := loadTypedSteps(t)
	editStep(t, form, func(d *JobStepDialog) {
		editSelect(t, d.general(), "Type", "Operating system (CmdExec)")
		editSelect(t, d.general(), "Run as", "ops")
		editText(t, d.general(), "Success exit code", "2")
	})
	applyOneStatement(t, inst, apply, "@subsystem = N'CmdExec'", "@proxy_name = N'ops'", "@cmdexec_success_code = 2", "@flags = 34")
}

// An edit of another field leaves the proxy and flags to msdb, unsent.
func TestJobStepEditLeavesTheProxyAlone(t *testing.T) {
	inst, apply, form, grid := loadTypedSteps(t)
	selectGridRow(t, grid, stepNameCol, "Report")
	setCommand(t, form, "Get-Process")
	applyOneStatement(t, inst, apply, "@subsystem = N'PowerShell'", "@command = N'Get-Process'")
	if s := inst.Statements()[0]; strings.Contains(s, "@proxy_name") || strings.Contains(s, "@flags") {
		t.Errorf("sent:\n%s", s)
	}
}

// pickType is editSelect on Type for the type the step was loaded with, which
// leaves the row clean.
func pickType(t *testing.T, d *JobStepDialog, name string) {
	t.Helper()
	row := selectRow(t, d.general(), "Type")
	row.Edit(slices.Index(row.Items(), name))
	if row.Value() != name {
		t.Fatalf("no type %q", name)
	}
}

// Changing the type and changing it back is no change, unless a proxy was picked
// on the way, and an exit code left invalid does not block the other types.
func TestJobStepTypeThereAndBack(t *testing.T) {
	_, _, form, grid := loadTypedSteps(t)
	selectGridRow(t, grid, stepNameCol, "Report")
	editStep(t, form, func(d *JobStepDialog) {
		editSelect(t, d.general(), "Type", "Operating system (CmdExec)")
		editText(t, d.general(), "Success exit code", "99999999999")
		pickType(t, d, "PowerShell")
		if got := selectRow(t, d.general(), "Run as").Value(); got != "gone" {
			t.Errorf("Run as %q, want the step's own", got)
		}
	})
	if form.Dirty() {
		t.Error("there and back changed the step")
	}
	editStep(t, form, func(d *JobStepDialog) {
		editSelect(t, d.general(), "Type", "Operating system (CmdExec)")
		editSelect(t, d.general(), "Run as", "ops")
		pickType(t, d, "PowerShell")
	})
	d := openStep(t, form, "Edit...")
	if got := selectRow(t, d.general(), "Run as").Value(); got != "ops" || !form.Dirty() {
		t.Errorf("Run as %q, page dirty %v; want the proxy picked", got, form.Dirty())
	}
}

func TestJobStepFlagsFor(t *testing.T) {
	for _, tc := range []struct {
		flags    int
		from, to string
		want     int
	}{
		{4 | 2, tsqlSubsystem, tsqlSubsystem, 4 | 2},
		{4 | 2, tsqlSubsystem, cmdExecSubsystem, 32 | 2},
		{64 | 32, cmdExecSubsystem, powerShellSubsystem, 32},
		{64 | 32 | 8, cmdExecSubsystem, tsqlSubsystem, 4 | 8},
		{0, tsqlSubsystem, powerShellSubsystem, 0},
	} {
		if got := jobStepFlagsFor(tc.flags, tc.from, tc.to); got != tc.want {
			t.Errorf("%d from %s to %s = %d, want %d", tc.flags, tc.from, tc.to, got, tc.want)
		}
	}
}

// Agent fails a job whose last step goes to the next one, after every step
// succeeded. A save quits there instead, whichever step is last by then.
func TestTheLastJobStepQuits(t *testing.T) {
	const quits, goesOn = "@on_success_action = 1,", "@on_success_action = 3,"
	broken := jobStepsResponse()
	broken.rows[3][5], broken.rows[3][7] = int64(3), int64(3)

	inst, apply, form, _ := loadJobStepsPage(t, broken)
	setCommand(t, form, "SELECT 2")
	wantStatements(t, inst, apply, []string{"sp_update_jobstep", "@step_id = 1", goesOn},
		[]string{"@step_id = 4", quits, "@on_fail_action = 2"})

	inst, apply, form, _ = loadJobStepsPage(t)
	addStep(t, form, "one more", "SELECT 1", "")
	addStep(t, form, "and another", "SELECT 1", "")
	wantStatements(t, inst, apply, []string{"N'one more'", goesOn}, []string{"N'and another'", quits})

	// Step 3 is last once 4 is deleted.
	inst, apply, form, grid := loadJobStepsPage(t)
	selectGridRow(t, grid, stepNameCol, "Update stats")
	clickButton(t, form, "Delete")
	wantStatements(t, inst, apply, []string{"sp_delete_jobstep", "@step_id = 4"}, []string{"sp_update_jobstep", "@step_id = 3", quits})

	// A page with nothing to save saves nothing.
	inst, apply, _, _ = loadJobStepsPage(t, broken)
	wantStatements(t, inst, apply)
}

func TestTheLastStepOfANewJobQuits(t *testing.T) {
	sc, inst := newGConn(t, agentJobResponses(jobRow(agentJobName, "Database Maintenance", "appuser", true, 0, 0, ""))...)
	_, app := newFakeDialog(t)
	form, apply, _ := buildNewJobStepsPage(app, sc, &njobPrefetch{}, func() string { return agentJobName }, nil)
	stepDialogs[form] = app.jobStepDialog()
	t.Cleanup(func() { delete(stepDialogs, form) })
	addStep(t, form, "first", "SELECT 1", "")
	addStep(t, form, "last", "SELECT 1", "")
	wantStatements(t, inst, apply, []string{"N'first'", "@on_success_action = 3,"}, []string{"N'last'", "@on_success_action = 1,"})
}

// The warning follows the command as it is typed, on every type, and the step
// opened.
func TestJobStepWarnsOfAnAgentToken(t *testing.T) {
	_, _, form, grid := loadTypedSteps(t)
	selectGridRow(t, grid, stepNameCol, "Report")
	d := openStep(t, form, "Edit...")
	check := func(when string, want bool) {
		t.Helper()
		if got := d.panel.tokenHint.Text(); (got != "") != want {
			t.Errorf("%s: warning %q, want one %v", when, got, want)
		}
	}
	check("a plain command", false)
	editEditor(t, d.general(), "Command", `"$(1+1)"`)
	check("typed", true)
	pickType(t, d, "Operating system (CmdExec)")
	check("as CmdExec", true)
	pickType(t, d, "Transact-SQL script (T-SQL)")
	check("as T-SQL", true)
	pickType(t, d, "PowerShell")
	check("back to PowerShell", true)
	d.pressOK(t)
	d = openStep(t, form, "Edit...")
	check("reopened", true)
	editEditor(t, d.general(), "Command", "Get-Date")
	check("corrected", false)
}

// A proxy whose name the login may not see is not "no proxy": the step says so,
// is saved without touching it, and can be taken off it.
func TestJobStepUnderAHiddenProxy(t *testing.T) {
	load := func() (*gFake, propApply, *propsheet.Form, *JobStepDialog) {
		step := jobStepRow(1, "Copy", "CmdExec", "dir", "")
		step[5], step[23] = int64(1), int64(9)
		inst, apply, form, _ := loadJobSteps(t, 1, 1,
			fakeResponse{match: "FROM   msdb.dbo.sysjobsteps", cols: 24, rows: [][]driver.Value{step}})
		return inst, apply, form, openStep(t, form, "Edit...")
	}
	const hidden = "Proxy 9 (not granted to this login)"

	inst, apply, form, d := load()
	runAs := selectRow(t, d.general(), "Run as")
	if want := []string{agentServiceAccountItem, hidden}; !slices.Equal(runAs.Items(), want) || runAs.Value() != hidden {
		t.Errorf("Run as %q of %q, want %q of %q", runAs.Value(), runAs.Items(), hidden, want)
	}
	d.pressOK(t)
	if form.Dirty() {
		t.Error("looking at the step changed it")
	}
	setCommand(t, form, "dir /b")
	applyOneStatement(t, inst, apply, "@command = N'dir /b'")
	if s := inst.Statements()[0]; strings.Contains(s, "@proxy") {
		t.Errorf("sent:\n%s", s)
	}

	inst, apply, _, d = load()
	editText(t, d.general(), "Success exit code", "2")
	d.pressOK(t)
	applyOneStatement(t, inst, apply, "@cmdexec_success_code = 2", "@proxy_id = 9")

	inst, apply, _, d = load()
	editSelect(t, d.general(), "Run as", agentServiceAccountItem)
	d.pressOK(t)
	applyOneStatement(t, inst, apply, "@proxy_name = N''")
}
