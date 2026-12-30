package tui

import (
	"database/sql/driver"
	"fmt"
	"strconv"
	"time"
)

// Shared fixtures for the Agent Properties pages (Job, Alert, Operator,
// Schedule).
//
// msdb is always addressed three-part (EXEC msdb.dbo.sp_update_job), never via
// USE, so writes are read back with Statements(), not StatementsIn("msdb")
// (which would be empty).
//
// Every list has several entries and tests act on a middle one, because these
// pages' real failure is writing to the neighbouring object.

const (
	agentJobName      = "Nightly reindex"
	agentAlertName    = "Sev 20 errors"
	agentOperatorName = "reporting"
	agentScheduleName = "Hourly"
	// agentScheduleID is not 1: sp_update_schedule addresses by id, so a page
	// falling back to a zero value would still look right.
	agentScheduleID = 7
)

var agentEpoch = time.Date(2026, 8, 1, 3, 0, 0, 0, time.UTC)

// jobCols is the width of the job SELECT used by Jobs and JobByName.
const jobCols = 18

// jobRow is one row of the jobCols-column job SELECT. The last run is
// sysjobservers' YYYYMMDD / HHMMSS pair for agentEpoch.
func jobRow(name, category, owner string, enabled bool, deleteLevel, notifyLevel int64, operator string) []driver.Value {
	return []driver.Value{
		"job-" + name, name, "Rebuilds every index",
		enabled, category, owner,
		agentEpoch, agentEpoch, int64(1),
		deleteLevel, notifyLevel, operator,
		int64(20260801), int64(30000), int64(1), int64(1500), agentEpoch, int64(1),
	}
}

// jobStepReadBack answers the read Job.AddStep makes of the step it just
// added with no row, so AddStep hands back its name-only handle — the pages
// discard it. It has to come before any job by-name response: both queries
// say "WHERE  j.name = @p1", and the job's jobCols columns do not scan into
// a step's 24.
var jobStepReadBack = fakeResponse{match: "AND s.step_name = @p2", cols: 24}

// agentJobResponses answers job reads. The by-name read is scripted before the
// list read: they differ only by WHERE, so otherwise every by-name lookup would
// resolve to the first job (see fakeResponse.arg).
func agentJobResponses(job []driver.Value) []fakeResponse {
	return []fakeResponse{
		jobStepReadBack,
		{match: "WHERE  j.name = @p1", cols: jobCols, rows: [][]driver.Value{job}},
		{match: "FROM   msdb.dbo.sysjobs j", cols: jobCols, rows: [][]driver.Value{
			jobRow("Backup log", "Database Maintenance", "sa", true, 0, 0, ""),
			job,
		}},
		// The Agent state read (gosmo's xp_sqlagent_enum_jobs): no job running.
		// fakedb answered it empty unscripted; gosmotest fails on it.
		{match: "xp_sqlagent_enum_jobs", cols: 2},
		{match: "sysproxysubsystem", cols: 4}, // no proxies
	}
}

// agentCategoryResponse answers Categories for every class (an int
// parameter, which fakeResponse.arg can't discriminate). No page loads two
// classes.
func agentCategoryResponse() fakeResponse {
	return fakeResponse{match: "FROM   msdb.dbo.syscategories", cols: 2, rows: [][]driver.Value{
		{int64(1), "Database Maintenance"},
		{int64(2), "Replication"},
		{int64(3), "[Uncategorized (Local)]"},
	}}
}

func agentOperatorResponses() []fakeResponse {
	rows := [][]driver.Value{
		operatorRow(1, "dba-oncall", "dba@example.com", "Database Maintenance", true),
		operatorRow(2, agentOperatorName, "reports@example.com", "Replication", true),
		operatorRow(3, "weekend-cover", "cover@example.com", "", false),
	}
	return []fakeResponse{
		{match: "WHERE  o.name = @p1", cols: 13, rows: [][]driver.Value{rows[1]}},
		{match: "FROM   msdb.dbo.sysoperators o", cols: 13, rows: rows},
	}
}

func operatorRow(id int64, name, email, category string, enabled bool) []driver.Value {
	return []driver.Value{
		id, name, enabled, email, "", "", category,
		int64(0), int64(0), int64(0), int64(0), int64(0), int64(0),
	}
}

// alertRow is one row of the 19-column alert SELECT.
func alertRow(id int64, name string, severity int64, jobName, source string) []driver.Value {
	return []driver.Value{
		id, name, true, source,
		int64(0), severity,
		"appdb", int64(60),
		"", int64(0),
		"", "Replication",
		jobName, "",
		int64(4),
		int64(0), int64(0), int64(0), int64(0),
	}
}

// agentAlertResponses scripts three alerts, one WMI that EventAlerts filters
// out; the Job Alerts page indexes against the filtered list, so using the
// unfiltered one hits the wrong alert.
func agentAlertResponses() []fakeResponse {
	rows := [][]driver.Value{
		alertRow(11, "Sev 17 errors", 17, "Backup log", "MSSQLSERVER"),
		alertRow(12, agentAlertName, 20, agentJobName, "MSSQLSERVER"),
		alertRow(13, "WMI deadlock", 0, "", "WMI"),
	}
	return []fakeResponse{
		{match: "WHERE a.name = @p1", cols: 19, rows: [][]driver.Value{rows[1]}},
		{match: "FROM   msdb.dbo.sysalerts a", cols: 19, rows: rows},
		{match: "FROM   msdb.dbo.sysnotifications n", cols: 2, rows: [][]driver.Value{
			{"dba-oncall", int64(1)},
		}},
	}
}

// scheduleRow is one row of the 17-column schedule SELECT.
func scheduleRow(id int64, name string, freqType, freqInterval, recurrence int64, owner string) []driver.Value {
	return []driver.Value{
		id, name, true, freqType, freqInterval,
		int64(1), int64(1), int64(0), recurrence,
		int64(20260101), int64(99991231),
		int64(10000), int64(235959),
		agentEpoch, agentEpoch, owner, fmt.Sprintf("00000000-0000-0000-0000-%012d", id),
	}
}

// agentScheduleResponses scripts three shared schedules; the job uses only the
// first.
func agentScheduleResponses() []fakeResponse {
	all := [][]driver.Value{
		scheduleRow(3, "Daily 01:00", 4, 1, 0, "appuser"),
		scheduleRow(agentScheduleID, agentScheduleName, 4, 1, 0, "appuser"),
		scheduleRow(9, "Weekly Sunday", 8, 1, 1, "appuser"),
	}
	return append(scheduleByIDResponses(all),
		fakeResponse{match: "WHERE sch.name = @p1", cols: 17, rows: [][]driver.Value{all[1]}},
		fakeResponse{match: "sysjobschedules js ON js.schedule_id", cols: 17, rows: all[:1]},
		fakeResponse{match: "FROM   msdb.dbo.sysschedules sch", cols: 17, rows: all},
	)
}

// scheduleByIDResponses answers ScheduleByID for each row, by its id: every
// schedule action reads by id, since names are not unique.
func scheduleByIDResponses(rows [][]driver.Value) []fakeResponse {
	out := make([]fakeResponse, len(rows))
	for i, r := range rows {
		out[i] = fakeResponse{match: "WHERE sch.schedule_id = @p1", arg: strconv.FormatInt(r[0].(int64), 10),
			cols: 17, rows: [][]driver.Value{r}}
	}
	return out
}

// agentDatabaseListResponse is the database dropdown for job steps and alert
// scope.
func agentDatabaseListResponse() fakeResponse {
	return fakeResponse{match: "FROM sys.databases", cols: 11, rows: [][]driver.Value{
		{"master", int64(1), "ONLINE", "SIMPLE", int64(160), "SQL_Latin1_General_CP1_CI_AS", "SQL_Latin1_General_CP1_CI_AS", false, agentEpoch, int64(0), false},
		{"appdb", int64(5), "ONLINE", "FULL", int64(160), "SQL_Latin1_General_CP1_CI_AS", "SQL_Latin1_General_CP1_CI_AS", false, agentEpoch, int64(0), false},
		{"salesdb", int64(6), "ONLINE", "FULL", int64(160), "SQL_Latin1_General_CP1_CI_AS", "SQL_Latin1_General_CP1_CI_AS", false, agentEpoch, int64(0), false},
	}}
}
