package cmd

import (
	"slices"
	"strings"
	"testing"

	mssql "github.com/microsoft/go-mssqldb"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/cli/output"
)

func TestJobCreate(t *testing.T) {
	s := newJobServer(t)
	res, _, err := runJob(t, s, "create", " O'Load ", "--sql", "EXEC dbo.Run;", "--description", "d", "--category", "Data Collector",
		"--schedule", "weekly", "--days", "mon,fri", "--every", "2", "--at", "01:30", "--allow", "admin")
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"job": "O'Load", "jobId": "6F1C0000-0000-0000-0000-000000000009", "enabled": "true",
		"description": "d", "category": "Data Collector", "owner": "sa", "step": "Step 1", "dryRun": "false",
		"schedule": "Occurs every 2 weeks on Monday, Friday at 01:30:00. Schedule is active from 2026-11-03."} {
		if got := fieldValue(res, key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	step := setRows(res.Sets[0])[0]
	if step[1] != "Step 1" || step[2] != "TSQL" || step[3] != "master" || step[4] != "quit with success" ||
		step[5] != "quit with failure" || step[14] != "EXEC dbo.Run;" {
		t.Errorf("step %q", step)
	}
	if sch := setRows(res.Sets[1]); len(sch) != 1 || sch[0][1] != "O'Load" {
		t.Errorf("schedules %q: one, named after the job", sch)
	}
	if len(s.added) != 3 || len(res.Warnings) != 0 || res.Database != "master" {
		t.Errorf("%d writes, warnings %q, database %q", len(s.added), res.Warnings, res.Database)
	}

	// No schedule: no clock read, no schedule write.
	s = newJobServer(t)
	res, _, err = runJob(t, s, "create", "Plain", "--sql", "SELECT 1", "--no-enabled", "--allow", "admin")
	if err != nil || len(s.added) != 2 || s.clockRead != 0 || fieldValue(res, "enabled") != "false" || len(res.Sets[1].Rows) != 0 {
		t.Errorf("plain: %v, writes %q, fields %+v", err, s.added, res.Fields)
	}
}

// Each timing as sp_add_jobschedule is sent it.
func TestJobCreateSchedules(t *testing.T) {
	for _, tc := range []struct{ argv, want string }{
		{"once --start-date 2026-11-04 --at 23:05:06", "@freq_type = 1, @freq_interval = 0, @freq_subday_type = 0, @freq_subday_interval = 0, " +
			"@freq_relative_interval = 0, @freq_recurrence_factor = 0, @active_start_date = 20261104, @active_end_date = 99991231, @active_start_time = 230506"},
		{"daily", "@freq_type = 4, @freq_interval = 1, @freq_subday_type = 1, @freq_subday_interval = 0, " +
			"@freq_relative_interval = 0, @freq_recurrence_factor = 0, @active_end_date = 99991231, @active_start_time = 0"},
		{"daily --every 3 --repeat-minutes 15", "@freq_type = 4, @freq_interval = 3, @freq_subday_type = 4, @freq_subday_interval = 15,"},
		{"weekly --days sun,wed", "@freq_type = 8, @freq_interval = 9, @freq_subday_type = 1, @freq_subday_interval = 0, " +
			"@freq_relative_interval = 0, @freq_recurrence_factor = 1,"},
		{"weekly --days mon,tue,thu,fri,sat", "@freq_type = 8, @freq_interval = 118,"},
		{"monthly --day-of-month 31 --every 6", "@freq_type = 16, @freq_interval = 31, @freq_subday_type = 1, @freq_subday_interval = 0, " +
			"@freq_relative_interval = 0, @freq_recurrence_factor = 6,"},
		{"agent-start", "@freq_type = 64, @freq_interval = 0,"},
	} {
		s := newJobServer(t)
		argv := append([]string{"create", "J", "--sql", "SELECT 1", "--allow", "admin", "--schedule"}, strings.Fields(tc.argv)...)
		real, _, err := runJob(t, s, argv...)
		if err != nil || !strings.Contains(s.added[len(s.added)-1], tc.want) {
			t.Errorf("%s: %v\n%s\nwant %s", tc.argv, err, s.added, tc.want)
			continue
		}
		// The dry run words the schedule as it then reads back.
		dry, _, err := runJob(t, newJobServer(t), append(argv, "--dry-run")...)
		if got, want := fieldValue(dry, "schedule"), fieldValue(real, "schedule"); err != nil || got != want || got == "" {
			t.Errorf("%s: %v, dry run says %q, the job read back %q", tc.argv, err, got, want)
		}
	}
}

func TestJobCreateDryRun(t *testing.T) {
	s := newJobServer(t)
	res, _, err := runJob(t, s, "create", "J", "--sql", "SELECT 1;\nGO\nSELECT 2;", "--allow", "admin", "--dry-run")
	if err != nil || len(s.added) != 0 || !strings.Contains(fieldValue(res, "tsql"), "sp_add_jobstep") || len(res.Sets) != 0 {
		t.Errorf("%v, writes %q, fields %+v", err, s.added, res.Fields)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "GO") {
		t.Errorf("warnings %q: the GO lines", res.Warnings)
	}
}

func TestJobCreateRefusals(t *testing.T) {
	for _, tc := range []struct {
		argv  []string
		code  output.Code
		dials int
	}{
		{[]string{"J", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"J", "--sql", " \n", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{" ", "--sql", "x", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{strings.Repeat("x", 129), "--sql", "x", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"J", "--sql", "x", "--description", strings.Repeat("x", 513), "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"J", "--sql", "x", "--owner", "", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"J", "--sql", "x", "--at", "01:00", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"J", "--sql", "x", "--schedule", "once", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"J", "--sql", "x", "--schedule", "weekly", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"J", "--sql", "x", "--schedule", "monthly", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"J", "--sql", "x", "--schedule", "monthly", "--day-of-month", "32", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"J", "--sql", "x", "--schedule", "daily", "--days", "mon", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"J", "--sql", "x", "--schedule", "agent-start", "--at", "01:00", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"J", "--sql", "x", "--schedule", "daily", "--at", "25:00", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"J", "--sql", "x", "--schedule", "daily", "--every", "0", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"J", "--sql", "x", "--schedule", "daily", "--repeat-minutes", "1440", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"J", "--sql", "x", "--schedule", "daily", "--at", "23:59:59", "--repeat-minutes", "5", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"J", "--sql", "x", "--schedule", "daily", "--start-date", "1989-12-31", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"J", "--sql", "x"}, output.CodeBlocked, 0},
		{[]string{"J", "--sql", "x", "--dry-run"}, output.CodeBlocked, 0},
		{[]string{"BACKUP", "--sql", "x", "--allow", "admin"}, output.CodeUsageError, 1},
		// The server's clock reads 10:00 on the 3rd.
		{[]string{"J", "--sql", "x", "--schedule", "once", "--start-date", "2026-11-03", "--at", "10:00", "--allow", "admin"}, output.CodeUsageError, 1},
	} {
		s := newJobServer(t)
		_, dials, err := runJob(t, s, append([]string{"create"}, tc.argv...)...)
		if errCode(err) != tc.code || dials != tc.dials || len(s.added) != 0 {
			t.Errorf("%q: %v, %d dials, writes %q; want %s", tc.argv, err, dials, s.added, tc.code)
		}
	}
}

// A failure says what it left on the server.
func TestJobCreateFailures(t *testing.T) {
	for _, tc := range []struct {
		failOn        string
		warning       string // "" for nothing created
		steps, scheds int
	}{
		{"sp_add_job ", "", 0, 0},
		{"sp_add_jobstep", "was created and stays, with no step and no schedule", 0, 0},
		{"sp_add_jobschedule", "was created and stays, with its step but no schedule", 1, 0},
	} {
		s := newJobServer(t)
		s.failOn, s.err = tc.failOn, mssql.Error{Number: 14200, Class: 16, Message: "refused"}
		res, _, err := runJob(t, s, "create", "J", "--sql", "SELECT 1", "--schedule", "daily", "--allow", "admin")
		if errCode(err) != output.CodeSQLError {
			t.Errorf("%s: %v", tc.failOn, err)
		}
		if tc.warning == "" {
			if len(res.Warnings) != 0 || hasField(res, "job") {
				t.Errorf("%s: warnings %q, fields %+v: nothing was created", tc.failOn, res.Warnings, res.Fields)
			}
			continue
		}
		if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], tc.warning) || fieldValue(res, "job") != "J" ||
			len(res.Sets[0].Rows) != tc.steps || len(res.Sets[1].Rows) != tc.scheds {
			t.Errorf("%s: warnings %q, fields %+v, sets %+v", tc.failOn, res.Warnings, res.Fields, res.Sets)
		}
	}

	// Created, then unreadable: the warning still says so.
	s := newJobServer(t)
	s.failOn, s.err = "sp_add_jobschedule", mssql.Error{Number: 14200, Class: 16, Message: "refused"}
	s.failReads = true
	res, _, err := runJob(t, s, "create", "J", "--sql", "SELECT 1", "--schedule", "daily", "--allow", "admin")
	if errCode(err) != output.CodeSQLError || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "was created and stays, but what it holds was not read back") {
		t.Errorf("unreadable: %v, warnings %q", err, res.Warnings)
	}
}

// msdb's refusals of sp_add_job, as captured on 17.
func TestJobCreateServerRefusals(t *testing.T) {
	for number, code := range map[int32]output.Code{msgJobNameTaken: output.CodeUsageError, msgJobIdentifier: output.CodeNotFound,
		msgJobValueInvalid: output.CodeNotFound, msgJobOtherOwner: output.CodePermissionDenied} {
		s := newJobServer(t)
		s.err = mssql.Error{Number: number, Class: 16, Message: "refused"}
		if res, _, err := runJob(t, s, "create", "J", "--sql", "SELECT 1", "--allow", "admin"); errCode(err) != code || len(res.Warnings) != 0 {
			t.Errorf("Msg %d: %v, warnings %q, want %s", number, err, res.Warnings, code)
		}
	}
}

func TestJobCreateAgentStopped(t *testing.T) {
	s := newJobServer(t)
	s.agent = "Stopped"
	res, _, err := runJob(t, s, "create", "J", "--sql", "SELECT 1", "--schedule", "daily", "--allow", "admin")
	if err != nil || len(s.added) != 3 || !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, "only while Agent runs") }) {
		t.Errorf("%v, writes %q, warnings %q", err, s.added, res.Warnings)
	}
}

func TestJobCreateStepTypes(t *testing.T) {
	for _, tc := range []struct {
		argv       string
		want       string
		wantProxy  string
		wantStored string // the step's subsystem and database
	}{
		{"--step-type cmdexec --success-exit-code 3", "@cmdexec_success_code = 3", "", "CmdExec "},
		{"--step-type cmdexec --success-exit-code=-5 --proxy FILES", "@cmdexec_success_code = -5", "FILES", "CmdExec "},
		{"--step-type cmdexec --proxy Ops", "@subsystem = N'CmdExec'", "Ops", "CmdExec "},
		{"--step-type powershell", "@subsystem = N'PowerShell'", "", "PowerShell "},
		{"--step-type ssis", "@subsystem = N'SSIS'", "", "SSIS "},
		{"--step-type tsql", "@database_name = N'master'", "", "TSQL master"},
	} {
		s := newJobServer(t)
		_, _, err := runJob(t, s, append([]string{"create", "J", "--sql", "x", "--allow", "admin"}, strings.Fields(tc.argv)...)...)
		if err != nil || len(s.steps["J"]) != 1 {
			t.Errorf("%s: %v, steps %v", tc.argv, err, s.steps["J"])
			continue
		}
		st := s.steps["J"][0]
		if got := st.Subsystem + " " + st.Database; got != tc.wantStored || st.ProxyName != tc.wantProxy || !strings.Contains(s.added[len(s.added)-1], tc.want) {
			t.Errorf("%s: %q under %q, sent\n%s", tc.argv, got, st.ProxyName, s.added[len(s.added)-1])
		}
	}
}

// Refused before the job is made: msdb would refuse the step only after.
func TestJobCreateStepTypeRefusals(t *testing.T) {
	for _, tc := range []struct {
		argv  string
		linux bool
		code  output.Code
	}{
		{"--proxy files", false, output.CodeUsageError},
		{"--success-exit-code 1", false, output.CodeUsageError},
		{"--step-type powershell --success-exit-code 1", false, output.CodeUsageError},
		{"--step-type cmdexec --success-exit-code 4294967296", false, output.CodeUsageError},
		{"--step-type cmdexec --proxy none", false, output.CodeNotFound},
		{"--step-type powershell --proxy files", false, output.CodeNotFound},
		{"--step-type cmdexec", true, output.CodeUnsupported},
		{"--step-type ssis", true, output.CodeUnsupported},
		{"--step-type ssis --proxy files", false, output.CodeNotFound},
	} {
		s := newJobServer(t)
		if tc.linux {
			s.Info.Version = gosmotest.DefaultInfo.Version
		}
		_, _, err := runJob(t, s, append([]string{"create", "J", "--sql", "x", "--allow", "admin"}, strings.Fields(tc.argv)...)...)
		if errCode(err) != tc.code || len(s.added) != 0 {
			t.Errorf("%s: %v, writes %q; want %s", tc.argv, err, s.added, tc.code)
		}
	}
}

func TestJobCreateWarnsOfAnAgentToken(t *testing.T) {
	for _, tc := range []struct {
		kind, command string
		want          int
	}{{stepPowerShell, "$(1+1)", 1}, {stepPowerShell, "1+1", 0}, {stepTSQL, "SELECT '$(1+1)'", 1},
		{stepTSQL, "SELECT 1 -- $(1+1)", 0}, {stepCmdExec, "echo $(1+1)", 1}} {
		for _, extra := range [][]string{nil, {"--dry-run"}} {
			res, _, err := runJob(t, newJobServer(t), append([]string{"create", "J", "--sql", tc.command, "--step-type", tc.kind, "--allow", "admin"}, extra...)...)
			if err != nil || len(res.Warnings) != tc.want {
				t.Errorf("%s %q %v: %v, warnings %q", tc.kind, tc.command, extra, err, res.Warnings)
			}
		}
	}
}
