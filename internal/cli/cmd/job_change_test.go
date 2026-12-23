package cmd

import (
	"slices"
	"strings"
	"testing"

	mssql "github.com/microsoft/go-mssqldb"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/cli/output"
)

func TestJobSet(t *testing.T) {
	s := newJobServer(t)
	res, _, err := runJob(t, s, "set", "Nightly ETL", "--no-enabled", "--new-name", "  Nightly load ", "--allow", "admin")
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"enabled", "true", "false", "false"}, {"name", "Nightly ETL", "Nightly load", "Nightly load"}}
	if got := setRows(res.Sets[0]); res.Sets[0].Name != "change" || !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("%s: %q, want %q", res.Sets[0].Name, got, want)
	}
	if len(s.updated) != 1 || fieldValue(res, "job") != "Nightly ETL" || len(res.Warnings) != 0 {
		t.Errorf("updates %q, fields %+v, warnings %q: one call, the job as it was named", s.updated, res.Fields, res.Warnings)
	}

	// One option sends one parameter: Agent's operator role may enable a
	// job it does not own only when nothing else is in the call.
	s = newJobServer(t)
	if _, _, err := runJob(t, s, "set", "Backup", "--enabled", "--allow", "admin"); err != nil ||
		len(s.updated) != 1 || strings.Contains(s.updated[0], "@new_name") {
		t.Errorf("%v, updates %q", err, s.updated)
	}

	// Its own name in another case is not taken.
	s = newJobServer(t)
	res, _, err = runJob(t, s, "set", "Backup", "--new-name", "BACKUP", "--allow", "admin")
	if err != nil || setRows(res.Sets[0])[0][3] != "BACKUP" {
		t.Errorf("change of case: %v, %+v", err, res.Sets)
	}

	// Disabling leaves a run going.
	res, _, err = runJob(t, newJobServer(t), "set", "busy", "--no-enabled", "--allow", "admin")
	if err != nil || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "does not end the run") {
		t.Errorf("running: %v, warnings %q", err, res.Warnings)
	}
}

func TestJobSetDryRun(t *testing.T) {
	s := newJobServer(t)
	res, _, err := runJob(t, s, "set", "Backup", "--enabled", "--new-name", "B2", "--allow", "admin", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"enabled", "false", "true"}, {"name", "Backup", "B2"}}
	if got := setRows(res.Sets[0]); res.Sets[0].Name != "planned_change" || !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("%s: %q, want %q", res.Sets[0].Name, got, want)
	}
	if tsql := fieldValue(res, "tsql"); len(s.updated) != 0 || !strings.Contains(tsql, "sp_update_job") || !strings.Contains(tsql, "N'B2'") {
		t.Errorf("updates %q, tsql %q", s.updated, tsql)
	}
}

func TestJobSetRefusals(t *testing.T) {
	for _, tc := range []struct {
		argv  []string
		code  output.Code
		dials int
	}{
		{[]string{"Backup", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"Backup", "--new-name", "  ", "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"Backup", "--new-name", strings.Repeat("x", 129), "--allow", "admin"}, output.CodeUsageError, 0},
		{[]string{"Backup", "--enabled"}, output.CodeBlocked, 0},
		{[]string{"Backup", "--enabled", "--dry-run"}, output.CodeBlocked, 0},
		{[]string{"nope", "--enabled", "--allow", "admin"}, output.CodeNotFound, 1},
		{[]string{"Backup", "--new-name", "BUSY", "--allow", "admin"}, output.CodeUsageError, 1},
		{[]string{"syspolicy_purge_history", "--new-name", "x", "--allow", "admin"}, output.CodeBlocked, 1},
	} {
		s := newJobServer(t)
		s.jobs = append(s.jobs, &gosmo.Job{JobID: "6F1C0000-0000-0000-0000-000000000005", Name: "syspolicy_purge_history"})
		_, dials, err := runJob(t, s, append([]string{"set"}, tc.argv...)...)
		if errCode(err) != tc.code || dials != tc.dials || len(s.updated) != 0 {
			t.Errorf("%q: %v, %d dials, updates %q; want %s", tc.argv, err, dials, s.updated, tc.code)
		}
	}
}

// msdb's refusals, as captured on 17.
func TestJobChangeServerRefusals(t *testing.T) {
	for _, tc := range []struct {
		number int32
		code   output.Code
	}{
		{msgJobIdentifier, output.CodeNotFound},
		{msgJobNameTaken, output.CodeUsageError},
		{msgJobFromMSX, output.CodeBlocked},
		{14525, output.CodePermissionDenied},
	} {
		for _, argv := range [][]string{
			{"set", "Backup", "--new-name", "B2", "--allow", "admin"},
			{"delete", "Backup", "--confirm", "Backup", "--allow", "admin"},
		} {
			s := newJobServer(t)
			s.err = mssql.Error{Number: tc.number, Class: 16, Message: "refused"}
			if res, _, err := runJob(t, s, argv...); errCode(err) != tc.code || hasField(res, "deleted") {
				t.Errorf("Msg %d on %s: %v, want %s", tc.number, argv[0], err, tc.code)
			}
		}
	}
}

func TestJobDelete(t *testing.T) {
	s := newJobServer(t)
	// nightly is Backup's too, weekly the job's alone.
	s.schedules["Backup"] = s.schedules["Nightly ETL"]
	s.schedules["Nightly ETL"] = append(slices.Clone(s.schedules["Nightly ETL"]), &gosmo.Schedule{ID: 8, Name: "weekly", FreqType: gosmo.FreqWeekly, FreqInterval: 1,
		FreqRecurrenceFactor: 1, ActiveStartDate: agentDate("2026-01-01 00:00:00")})
	argv := []string{"delete", "Nightly ETL", "--confirm", "Nightly ETL", "--allow", "admin"}
	want := [][]string{{"7", "nightly", "0"}, {"8", "weekly", "1"}}

	res, _, err := runJob(t, s, append(argv, "--dry-run")...)
	if err != nil {
		t.Fatal(err)
	}
	if got := setRows(res.Sets[0]); len(s.deleted) != 0 || hasField(res, "deleted") || !slices.EqualFunc(got, want, slices.Equal) ||
		strings.TrimSpace(fieldValue(res, "tsql")) != "EXEC msdb.dbo.sp_delete_job @job_name = N'Nightly ETL'\nGO" {
		t.Errorf("dry run: deleted %q, schedules %q, fields %+v", s.deleted, got, res.Fields)
	}

	res, _, err = runJob(t, s, argv...)
	if err != nil {
		t.Fatal(err)
	}
	if got := setRows(res.Sets[0]); !slices.Equal(s.deleted, []string{"Nightly ETL"}) || fieldValue(res, "deleted") != "true" ||
		fieldValue(res, "owner") != "sa" || !slices.EqualFunc(got, want, slices.Equal) || len(res.Warnings) != 0 {
		t.Errorf("deleted %q, schedules %q, fields %+v, warnings %q", s.deleted, got, res.Fields, res.Warnings)
	}

	res, _, err = runJob(t, newJobServer(t), "delete", "busy", "--confirm", "busy", "--allow", "admin")
	if err != nil || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "ends the run") {
		t.Errorf("running: %v, warnings %q", err, res.Warnings)
	}
}

func TestJobDeleteRefusals(t *testing.T) {
	for _, tc := range []struct {
		argv  []string
		code  output.Code
		dials int
	}{
		{[]string{"Backup", "--allow", "admin"}, output.CodeBlocked, 0},
		{[]string{"Backup", "--confirm", "backup", "--allow", "admin"}, output.CodeBlocked, 0},
		{[]string{"Backup", "--allow", "admin", "--dry-run"}, output.CodeBlocked, 0},
		{[]string{"Backup", "--confirm", "Backup"}, output.CodeBlocked, 0},
		{[]string{"nope", "--confirm", "nope", "--allow", "admin"}, output.CodeNotFound, 1},
	} {
		s := newJobServer(t)
		_, dials, err := runJob(t, s, append([]string{"delete"}, tc.argv...)...)
		if errCode(err) != tc.code || dials != tc.dials || len(s.deleted) != 0 {
			t.Errorf("%q: %v, %d dials, deleted %q; want %s", tc.argv, err, dials, s.deleted, tc.code)
		}
	}
}
