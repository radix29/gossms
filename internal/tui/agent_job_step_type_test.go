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
func loadTypedSteps(t *testing.T) (*gFake, propApply, *propsheet.Form, *controls.DataGrid) {
	t.Helper()
	tsql := jobStepRow(1, "Load", "tsql", "SELECT 1", "appdb")
	tsql[16] = int64(4 + 2) // step output in the history, output file appended to
	cmd := jobStepRow(2, "Copy", "CmdExec", "copy a b", "")
	cmd[16], cmd[17], cmd[19], cmd[22] = int64(64), "ops", int64(3), int64(-1)
	ps := jobStepRow(3, "Report", "PowerShell", "Get-Date", "")
	ps[17] = "gone"
	proxy := func(subsystem string, names ...string) fakeResponse {
		r := fakeResponse{match: "sysproxysubsystem", arg: subsystem, cols: 4}
		for i, n := range names {
			r.rows = append(r.rows, []driver.Value{int64(i + 1), n, true, ""})
		}
		return r
	}
	return loadJobSteps(t, 1, 3,
		fakeResponse{match: "FROM   msdb.dbo.sysjobsteps", cols: 23, rows: [][]driver.Value{tsql, cmd, ps}},
		proxy(cmdExecSubsystem, "ops"), proxy(powerShellSubsystem, "ops", "ps"))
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
