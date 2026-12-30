//go:build livedb

// Live check of Job Properties > Steps: inserts, a move, a delete and a rename in
// one Apply, read back for the order, the "go to step" references and the start
// step, which msdb renumbers in part. The new steps have no command, which msdb
// stores as NULL.
//
//	go test -tags livedb ./internal/tui/ -run TestLiveJobSteps -v \
//	  -livedb 'sqlserver://sa:PASS@host?TrustServerCertificate=true'
//
// The job is created and written in a transaction that is rolled back.
package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	gosmo "github.com/radix29/gosmo"
)

// TestLiveJobStepTypes: steps of each type the dialog edits, added, changed to
// another type and put on and off a proxy, as msdb then stores them. The
// job is rolled back, the proxy and its credential dropped. It needs a Windows host: sp_add_proxy wants
// the credential's identity to be a Windows account.
func TestLiveJobStepTypes(t *testing.T) {
	sc, ctx := livePropConn(t)
	name, proxy := "gossms_live_job_step_types", "gossms_live_job_step_px"
	exec := func(q string) error {
		_, err := sc.Server.DB().ExecContext(context.Background(), q)
		return err
	}
	t.Cleanup(func() {
		for _, q := range []string{"EXEC msdb.dbo.sp_delete_proxy @proxy_name = N'" + proxy + "'", "DROP CREDENTIAL " + proxy} {
			if err := exec(q); err != nil {
				t.Errorf("cleanup: %s: %v", q, err)
			}
		}
	})
	for _, q := range []string{
		"CREATE CREDENTIAL " + proxy + " WITH IDENTITY = N'NT AUTHORITY\\SYSTEM', SECRET = N'x'",
		"EXEC msdb.dbo.sp_add_proxy @proxy_name = N'" + proxy + "', @credential_name = N'" + proxy + "'",
		"EXEC msdb.dbo.sp_grant_proxy_to_subsystem @proxy_name = N'" + proxy + "', @subsystem_name = N'CmdExec'",
	} {
		if err := exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	rollback := errors.New("rolled back on purpose")
	err := sc.Server.InTransaction(ctx, func(ctx context.Context) error {
		j, err := sc.Server.CreateJob(ctx, gosmo.CreateJobRequest{Name: name})
		if err != nil {
			return err
		}
		for _, s := range []gosmo.JobStepDefinition{
			{Name: "to cmd", Subsystem: "TSQL", Command: "SELECT 1", OnSuccessAction: 3, OnFailAction: 2, Flags: 4},
			{Name: "off proxy", Subsystem: "CmdExec", Command: "dir", OnSuccessAction: 3, OnFailAction: 2, ProxyName: proxy, Flags: 64},
			{Name: "to tsql", Subsystem: "CmdExec", Command: "dir", OnSuccessAction: 1, OnFailAction: 2, ProxyName: proxy, CmdExecSuccessCode: 4},
		} {
			if _, err := j.AddStep(ctx, s); err != nil {
				return err
			}
		}

		dialog, app := newFakeDialog(t)
		form, apply, err := pageJobSteps(dialog, sc, &name).load(ctx)
		if err != nil {
			return err
		}
		stepDialogs[form] = app.jobStepDialog()
		grid := plainGrid(t, form)
		selectGridRow(t, grid, stepNameCol, "to cmd")
		editStep(t, form, func(d *JobStepDialog) {
			editSelect(t, d.general(), "Type", "Operating system (CmdExec)")
			editSelect(t, d.general(), "Run as", proxy)
			editText(t, d.general(), "Success exit code", "-7")
		})
		selectGridRow(t, grid, stepNameCol, "off proxy")
		editStep(t, form, func(d *JobStepDialog) { editSelect(t, d.general(), "Run as", agentServiceAccountItem) })
		selectGridRow(t, grid, stepNameCol, "to tsql")
		editStep(t, form, func(d *JobStepDialog) { editSelect(t, d.general(), "Type", "Transact-SQL script (T-SQL)") })
		d := openStep(t, form, "New...")
		editText(t, d.general(), "Step name", "new")
		editSelect(t, d.general(), "Type", "PowerShell")
		editEditor(t, d.general(), "Command", "Get-Date")
		d.pressOK(t)
		d = openStep(t, form, "New...")
		editText(t, d.general(), "Step name", "package")
		editSelect(t, d.general(), "Type", "SQL Server Integration Services Package")
		editEditor(t, d.general(), "Command", `/FILE "C:\a.dtsx" /REPORTING E`)
		d.pressOK(t)
		if err := apply(ctx); err != nil {
			return err
		}

		steps, err := j.Steps(ctx)
		if err != nil {
			return err
		}
		var got []string
		for _, s := range steps {
			got = append(got, fmt.Sprintf("%s %s %q %d/%d", s.Name, s.Subsystem, s.ProxyName, s.CmdExecSuccessCode, s.Flags))
		}
		want := []string{`to cmd CmdExec "` + proxy + `" -7/32`, `off proxy CmdExec "" 0/64`, `to tsql TSQL "" 0/0`, `new PowerShell "" 0/0`, `package SSIS "" 0/0`}
		if !slices.Equal(got, want) {
			t.Errorf("steps (type, proxy, exit code/flags)\n got %q\nwant %q", got, want)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}

func TestLiveJobSteps(t *testing.T) {
	sc, ctx := livePropConn(t)
	name := "gossms_live_job_steps"
	rollback := errors.New("rolled back on purpose")
	err := sc.Server.InTransaction(ctx, func(ctx context.Context) error {
		j, err := sc.Server.CreateJob(ctx, gosmo.CreateJobRequest{Name: name})
		if err != nil {
			return err
		}
		for _, s := range []gosmo.JobStepDefinition{
			{Name: "one", Subsystem: "TSQL", OnSuccessAction: 4, OnSuccessStepID: 3, OnFailAction: 2},
			{Name: "two", Subsystem: "TSQL", OnSuccessAction: 3, OnFailAction: 2},
			{Name: "three", Subsystem: "PowerShell", OnSuccessAction: 4, OnSuccessStepID: 4, OnFailAction: 4, OnFailStepID: 2},
			{Name: "four", Subsystem: "TSQL", OnSuccessAction: 1, OnFailAction: 4, OnFailStepID: 1},
			{Name: "five", Subsystem: "TSQL", OnSuccessAction: 1, OnFailAction: 2},
		} {
			s.Command = "SELECT 1"
			if _, err := j.AddStep(ctx, s); err != nil {
				return err
			}
		}
		if err := j.Alter(ctx, gosmo.JobChanges{StartStepID: new(3)}); err != nil {
			return err
		}

		dialog, app := newFakeDialog(t)
		form, apply, err := pageJobSteps(dialog, sc, &name).load(ctx)
		if err != nil {
			return err
		}
		stepDialogs[form] = app.jobStepDialog()
		grid := plainGrid(t, form)
		insertStep(t, form, grid, "five", "late", "")
		insertStep(t, form, grid, "one", "first", "Go to step: [6] late")
		selectGridRow(t, grid, stepNameCol, "five")
		clickButton(t, form, "Move Up")
		clickButton(t, form, "Move Up")
		clickButton(t, form, "Move Up") // ahead of three
		selectGridRow(t, grid, stepNameCol, "two")
		clickButton(t, form, "Delete")
		selectGridRow(t, grid, stepNameCol, "five")
		editStep(t, form, func(d *JobStepDialog) {
			editText(t, d.general(), "Step name", "5th")
			editSelect(t, d.advanced(), "On success action", "Go to step: [6] late")
		})
		if err := form.Validate(); err != nil {
			return err
		}
		if err := apply(ctx); err != nil {
			return err
		}

		j, err = findAgentJob(ctx, sc, name)
		if err != nil {
			return err
		}
		steps, err := j.Steps(ctx)
		if err != nil {
			return err
		}
		var got []string
		for _, s := range steps {
			got = append(got, fmt.Sprintf("%d %s %d/%d %d/%d", s.StepID, s.Name, s.OnSuccessAction, s.OnSuccessStepID, s.OnFailAction, s.OnFailStepID))
		}
		want := []string{"1 first 3/0 4/6", "2 one 4/4 2/0", "3 5th 4/6 2/0", "4 three 4/5 2/0", "5 four 1/0 4/2", "6 late 1/0 2/0"}
		if !slices.Equal(got, want) {
			t.Errorf("steps (success, failure)\n got %q\nwant %q", got, want)
		}
		if j.StartStepID != 4 {
			t.Errorf("start step %d, want 4 (three)", j.StartStepID)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}

// TestLiveJobStepsScript: Script Changes of an edit, a change of type, a delete, a
// move and an insert, run, leaves a job as Apply leaves its twin. A script opens
// its own transaction, so both jobs are committed, and dropped at the end.
func TestLiveJobStepsScript(t *testing.T) {
	sc, ctx := livePropConn(t)
	result := func(name string, apply func(apply propApply) error) (string, error) {
		j, err := sc.Server.CreateJob(ctx, gosmo.CreateJobRequest{Name: name})
		if err != nil {
			return "", err
		}
		t.Cleanup(func() {
			if err := j.Drop(context.Background()); err != nil {
				t.Errorf("cleanup: %v", err)
			}
		})
		for _, s := range []gosmo.JobStepDefinition{
			{Name: "one", Subsystem: "TSQL", OnSuccessAction: 4, OnSuccessStepID: 3, OnFailAction: 4, OnFailStepID: 9, Database: "model", DatabaseUserName: "dbo"},
			{Name: "two", Subsystem: "TSQL", OnSuccessAction: 3, OnFailAction: 2},
			{Name: "three", Subsystem: "TSQL", OnSuccessAction: 3, OnFailAction: 2, Database: "model", Flags: 4},
			{Name: "four", Subsystem: "TSQL", OnSuccessAction: 1, OnFailAction: 4, OnFailStepID: 1, Database: "model", DatabaseUserName: "dbo"},
			{Name: "five", Subsystem: "TSQL", OnSuccessAction: 1, OnFailAction: 2, Database: "model", DatabaseUserName: "dbo"},
		} {
			s.Command = "SELECT 1"
			if _, err := j.AddStep(ctx, s); err != nil {
				return "", err
			}
		}
		if err := j.Alter(ctx, gosmo.JobChanges{StartStepID: new(4)}); err != nil {
			return "", err
		}
		dialog, app := newFakeDialog(t)
		form, applyPage, err := pageJobSteps(dialog, sc, &name).load(ctx)
		if err != nil {
			return "", err
		}
		stepDialogs[form] = app.jobStepDialog()
		grid := plainGrid(t, form)
		selectGridRow(t, grid, stepNameCol, "one")
		editStep(t, form, func(d *JobStepDialog) { editSelect(t, d.general(), "Type", "PowerShell") })
		selectGridRow(t, grid, stepNameCol, "three")
		editStep(t, form, func(d *JobStepDialog) { editEditor(t, d.general(), "Command", "SELECT 3") })
		clickButton(t, form, "Move Up")
		clickButton(t, form, "Move Up")
		for name, kind := range map[string]string{"four": "Operating system (CmdExec)", "five": "PowerShell"} {
			selectGridRow(t, grid, stepNameCol, name)
			editStep(t, form, func(d *JobStepDialog) { editSelect(t, d.general(), "Type", kind) })
		}
		selectGridRow(t, grid, stepNameCol, "four")
		clickButton(t, form, "Move Up")
		clickButton(t, form, "Move Up")
		selectGridRow(t, grid, stepNameCol, "five")
		clickButton(t, form, "Move Up")
		clickButton(t, form, "Move Up")
		selectGridRow(t, grid, stepNameCol, "two")
		clickButton(t, form, "Delete")
		insertStep(t, form, grid, "one", "new", "Go to step: [5] one")
		if err := apply(applyPage); err != nil {
			return "", err
		}
		if j, err = findAgentJob(ctx, sc, name); err != nil {
			return "", err
		}
		steps, err := j.Steps(ctx)
		if err != nil {
			return "", err
		}
		got := fmt.Sprintf("start %d", j.StartStepID)
		for _, s := range steps {
			got += fmt.Sprintf("\n%d %s %s %q in %q as %q flags %d, %d/%d %d/%d", s.StepID, s.Name, s.Subsystem, s.Command,
				s.Database, s.DatabaseUserName, s.Flags, s.OnSuccessAction, s.OnSuccessStepID, s.OnFailAction, s.OnFailStepID)
		}
		return got, nil
	}
	applied, err := result("gossms_live_job_steps_applied", func(apply propApply) error { return apply(ctx) })
	if err != nil {
		t.Fatal(err)
	}
	scripted, err := result("gossms_live_job_steps_scripted", func(apply propApply) error {
		sctx, script := gosmo.WithScript(ctx)
		if err := apply(sctx); err != nil {
			return err
		}
		for _, s := range script.Statements() {
			if _, err := sc.Server.DB().ExecContext(ctx, s); err != nil {
				return fmt.Errorf("%s: %w", s, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if applied != scripted {
		t.Errorf("Apply left\n%s\nthe script left\n%s", applied, scripted)
	}
	t.Log(applied)
}
