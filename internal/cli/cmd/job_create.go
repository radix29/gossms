package cmd

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/cli/output"
	"github.com/radix29/gossms/internal/cli/spec"
	"github.com/radix29/gossms/internal/sqltext"
)

// job create: a job with one step (T-SQL, CmdExec, PowerShell or SSIS) and at most one schedule of its own.
// Three writes, not one transaction, so a failure after the first leaves a
// job behind: jobCreate reads back what is there and says so.

// job create's own options; --category and --enabled are job list's names.
const (
	optDescription   = "description"
	optOwner         = "owner"
	optStepName      = "step-name"
	optStepType      = "step-type"
	optProxy         = "proxy"
	optSuccessCode   = "success-exit-code"
	optSchedule      = "schedule"
	optScheduleName  = "schedule-name"
	optAt            = "at"
	optEvery         = "every"
	optDays          = "days"
	optDayOfMonth    = "day-of-month"
	optStartDate     = "start-date"
	optRepeatMinutes = "repeat-minutes"
)

// --step-type's values, and msdb's subsystem for each.
const (
	stepTSQL       = "tsql"
	stepCmdExec    = "cmdexec"
	stepPowerShell = "powershell"
	stepSSIS       = "ssis"
)

var stepSubsystems = map[string]string{stepTSQL: "TSQL", stepCmdExec: "CmdExec", stepPowerShell: "PowerShell", stepSSIS: "SSIS"}

// --schedule's values.
const (
	scheduleOnce       = "once"
	scheduleDaily      = "daily"
	scheduleWeekly     = "weekly"
	scheduleMonthly    = "monthly"
	scheduleAgentStart = "agent-start"
)

// scheduleOptions is the timing options each --schedule takes.
var scheduleOptions = map[string][]string{
	scheduleOnce:       {optStartDate, optAt},
	scheduleDaily:      {optStartDate, optAt, optEvery, optRepeatMinutes},
	scheduleWeekly:     {optStartDate, optAt, optEvery, optRepeatMinutes, optDays},
	scheduleMonthly:    {optStartDate, optAt, optEvery, optRepeatMinutes, optDayOfMonth},
	scheduleAgentStart: nil,
}

// weekdays is --days' enum, each with its bit in a weekly schedule.
var weekdays = []struct {
	name string
	bit  int
}{
	{"mon", gosmo.WeekdayMonday}, {"tue", gosmo.WeekdayTuesday}, {"wed", gosmo.WeekdayWednesday},
	{"thu", gosmo.WeekdayThursday}, {"fri", gosmo.WeekdayFriday}, {"sat", gosmo.WeekdaySaturday},
	{"sun", gosmo.WeekdaySunday},
}

const (
	defaultStepName = "Step 1"
	// maxJobDescription is sysjobs.description's length; sp_add_job cuts a
	// longer one without an error.
	maxJobDescription = 512
	// endOfDay is the active_end_time msdb stores for none given.
	endOfDay = 235959
	// jobReadBackTimeout bounds the read that says what a failed create left.
	jobReadBackTimeout = 15 * time.Second
)

// msdb's refusals of the sp_add_job* procedures that job create explains.
const (
	msgJobValueInvalid = 14234 // The specified '@owner_login_name' is invalid (valid values are returned by …).
	msgJobOtherOwner   = 14515 // Only a member of sysadmin can add a job for a different owner.
)

func jobCreateCommand(d Deps) *spec.Command {
	days := make([]string, len(weekdays))
	for i, w := range weekdays {
		days[i] = w.name
	}
	return &spec.Command{
		Path:    []string{"job", "create"},
		Summary: "Create an Agent job with one step and, optionally, one schedule",
		Description: "sp_add_job (with sp_add_jobserver for this server), sp_add_jobstep and, with --schedule, " +
			"sp_add_jobschedule, all in msdb, through gosmo. The text given (--sql, --file or --sql-base64) is the " +
			"step's command, stored as given and neither run nor checked now: query parse checks T-SQL's syntax. T-SQL runs " +
			"in the connection's database (-d). --step-type cmdexec makes it an operating system command, powershell a " +
			"PowerShell script and ssis the arguments of dtexec, which runs an Integration Services package, all run on the server's host (Windows only: exit 11 on Linux) as the Agent service account " +
			"or --proxy; Agent refuses to run one without a proxy when the job's owner is not sysadmin. Agent reads $( in any step's command " +
			"as one of its tokens, so a step holding one, such as a PowerShell $(...), fails when it runs unless it is an " +
			"escape macro, $(ESCAPE_NONE(DATE)) (a warning says so). A --proxy not active " +
			"for the step's type, or not granted to the login, is exit 8, nothing created. The job is enabled unless --no-enabled, and owned by the login unless " +
			"--owner. A name another job has is exit 2 before anything is sent. --schedule once needs --start-date, " +
			"weekly --days, monthly --day-of-month (a month without that day is skipped); --at is the time of day " +
			"(default 00:00), --every <n> makes it every n days, weeks or months, --repeat-minutes repeats it from " +
			"--at to the end of the day; agent-start runs it whenever Agent starts. Dates and times are the server's " +
			"local time. The record is the job read back, with the sets steps and schedules; --dry-run prints the " +
			"statements and the job as it would be. The statements are not one transaction: when the step or the " +
			"schedule is refused the job stays, a warning says what was created and what is missing, and the sets " +
			"show it. Works with Agent stopped (a warning, when there is a schedule). Needs --allow admin, and " +
			"sysadmin or an msdb Agent role; --owner another login needs sysadmin. " + jobReadNeeds,
		Args: []spec.Arg{{Name: "name", Help: "Job name", Required: true}},
		Options: slices.Concat(sqlInputOptions(), ConnectOptions(), writeOptions(), []spec.Option{
			{Name: optEnabled, Type: spec.TypeBool, Default: "true", Help: "Create the job enabled; --no-enabled creates it disabled"},
			{Name: optDescription, Type: spec.TypeString, Help: "Job description"},
			{Name: optCategory, Type: spec.TypeString, Help: "An existing job category; default [Uncategorized (Local)]"},
			{Name: optOwner, Type: spec.TypeString, Help: "Login that owns the job; default the connection's"},
			{Name: optStepName, Type: spec.TypeString, Default: defaultStepName, Help: "The step's name"},
			{Name: optStepType, Type: spec.TypeEnum, Default: stepTSQL, Enum: []string{stepTSQL, stepCmdExec, stepPowerShell, stepSSIS},
				Help: "What the step's command is; ssis takes dtexec's arguments"},
			{Name: optProxy, Type: spec.TypeString, Help: "Agent proxy a cmdexec, powershell or ssis step runs as; default the Agent service account"},
			{Name: optSuccessCode, Type: spec.TypeInt, Default: "0", Help: "Exit code a cmdexec step succeeds with"},
			{Name: optSchedule, Type: spec.TypeEnum,
				Enum: []string{scheduleOnce, scheduleDaily, scheduleWeekly, scheduleMonthly, scheduleAgentStart},
				Help: "When the job runs; default no schedule"},
			{Name: optScheduleName, Type: spec.TypeString, Help: "The schedule's name; default the job's"},
			{Name: optAt, Type: spec.TypeString, Help: "Time of day, HH:MM[:SS], server local; default 00:00"},
			{Name: optEvery, Type: spec.TypeInt, Default: "1", Help: "Every this many days, weeks or months"},
			{Name: optDays, Type: spec.TypeList, Enum: days, Help: "Days of the week of a weekly schedule"},
			{Name: optDayOfMonth, Type: spec.TypeInt, Help: "Day of a monthly schedule, 1 to 31"},
			{Name: optStartDate, Type: spec.TypeString,
				Help: "YYYY-MM-DD, server local: the day of a once schedule, else the first day it is active (default today)"},
			{Name: optRepeatMinutes, Type: spec.TypeInt, Help: "Repeat every this many minutes, from --at to the end of the day (1 to 1439)"},
		}),
		Class: spec.ClassAdmin,
		Run:   d.jobCreate,
		Examples: []string{
			"gossms job create \"Nightly ETL\" --sql \"EXEC dbo.LoadWarehouse;\" -d Sales --schedule daily --at 01:00 -p dev --allow admin --dry-run",
			"gossms job create \"Nightly ETL\" --sql \"EXEC dbo.LoadWarehouse;\" -d Sales --schedule daily --at 01:00 -p dev --allow admin",
			"gossms job create \"Weekly purge\" --file purge.sql -d Sales --schedule weekly --days sat,sun --at 03:30 -p dev --allow admin",
			"gossms job create \"Poll queue\" --file poll.sql -d Sales --schedule daily --repeat-minutes 15 --no-enabled -p dev --allow admin",
			"gossms job create \"Copy files\" --step-type cmdexec --sql \"robocopy C:\\in C:\\out\" --success-exit-code 1 --proxy files -p dev --allow admin",
			"gossms job create \"Report\" --step-type powershell --file report.ps1 --schedule daily --at 06:00 -p dev --allow admin",
			"gossms job create \"Load\" --step-type ssis --sql '/FILE \"C:\\etl\\load.dtsx\" /REPORTING E' -p dev --allow admin",
		},
	}
}

// agentName is an Agent object's name as msdb keeps it: trimmed, at most a
// sysname. what says which name ("the job name", "--new-name").
func agentName(what, s string) (string, error) {
	name := strings.Trim(s, " ")
	if name == "" {
		return "", usageError(what+" is empty", "")
	}
	if n := len(utf16.Encode([]rune(name))); n > maxSysname {
		return "", usageError(fmt.Sprintf("%s is %d characters long: a name has at most %d", what, n, maxSysname), "")
	}
	return name, nil
}

// jobPlan is what job create's command line asks for.
type jobPlan struct {
	job  gosmo.CreateJobRequest
	step gosmo.JobStepDefinition
	// schedule is nil without --schedule.
	schedule *gosmo.CreateScheduleRequest
}

// readJobPlan reads and checks job create's options, before connecting. The
// step's database is the connection's, known only afterwards.
func readJobPlan(inv *spec.Invocation) (*jobPlan, error) {
	name, err := agentName("the job name", inv.Args[0])
	if err != nil {
		return nil, err
	}
	p := &jobPlan{job: gosmo.CreateJobRequest{Name: name, Enabled: inv.Values[optEnabled].(bool)}}
	p.job.Description, _ = inv.Values[optDescription].(string)
	if n := len(utf16.Encode([]rune(p.job.Description))); n > maxJobDescription {
		return nil, usageError(fmt.Sprintf("--description is %d characters long: a job's has at most %d", n, maxJobDescription), "")
	}
	for opt, to := range map[string]*string{optCategory: &p.job.Category, optOwner: &p.job.OwnerLogin} {
		if *to, _ = inv.Values[opt].(string); inv.Given[opt] && strings.TrimSpace(*to) == "" {
			return nil, usageError("--"+opt+" is empty", "Leave --"+opt+" out for the default.")
		}
	}

	if p.step, err = readJobStepType(inv); err != nil {
		return nil, err
	}
	if p.step.Name, err = agentName("--"+optStepName, inv.Values[optStepName].(string)); err != nil {
		return nil, err
	}
	if p.step.Command, err = readSQL(inv); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.step.Command) == "" {
		return nil, usageError("the step's command is empty", "Give it with --sql, --file or --sql-base64.")
	}
	p.schedule, err = readJobSchedule(inv, name)
	return p, err
}

// readJobStepType is the step's type and what goes with it. An option the type
// does not use is refused, not ignored.
func readJobStepType(inv *spec.Invocation) (gosmo.JobStepDefinition, error) {
	kind := inv.Values[optStepType].(string)
	step := gosmo.JobStepDefinition{Subsystem: stepSubsystems[kind], OnSuccessAction: 1, OnFailAction: 2,
		CmdExecSuccessCode: inv.Values[optSuccessCode].(int)}
	if inv.Given[optProxy] {
		if kind == stepTSQL {
			return step, usageError("--"+optProxy+" does not apply to a T-SQL step", "Give --step-type cmdexec, powershell or ssis.")
		}
		var err error
		if step.ProxyName, err = agentName("--"+optProxy, inv.Values[optProxy].(string)); err != nil {
			return step, err
		}
	}
	if inv.Given[optSuccessCode] && kind != stepCmdExec {
		return step, usageError("--"+optSuccessCode+" applies to --step-type cmdexec only", "")
	}
	if n := step.CmdExecSuccessCode; n < math.MinInt32 || n > math.MaxInt32 {
		return step, usageError(fmt.Sprintf("--%s %d is not an exit code", optSuccessCode, n), "")
	}
	return step, nil
}

// checkJobStepType refuses, before anything is written, a step the server would
// not run or, for its proxy, refuse once the job exists.
func checkJobStepType(ctx context.Context, srv *gosmo.Server, step gosmo.JobStepDefinition) error {
	if step.Subsystem == stepSubsystems[stepTSQL] {
		return nil
	}
	// msdb on Linux takes the step, but Agent there has no such subsystem.
	if info := srv.Info(); info != nil && info.Platform == "Linux" {
		return output.NewError(output.CodeUnsupported,
			fmt.Sprintf("SQL Server Agent on Linux runs no %s steps", step.Subsystem), "Use a T-SQL step.")
	}
	if step.ProxyName == "" {
		return nil
	}
	proxies, err := srv.AgentProxies(ctx, step.Subsystem)
	if err != nil {
		return jobReadError(err)
	}
	// msdb looks the name up under its own collation, normally the server's.
	collation := serverCollation(srv)
	if msdb, err := srv.DatabaseByName(ctx, "msdb"); err == nil && msdb.Collation != "" {
		collation = msdb.Collation
	}
	var names []string
	for _, p := range proxies {
		if gosmo.SameName(collation, p.Name, step.ProxyName) {
			return nil
		}
		names = append(names, gosmo.QuoteName(p.Name))
	}
	hint := "The login sees no proxy for that step type."
	if len(names) > 0 {
		hint = "Proxies for that step type: " + strings.Join(names, ", ") + "."
	}
	return output.NewError(output.CodeNotFound,
		fmt.Sprintf("no proxy %s for %s steps", gosmo.QuoteName(step.ProxyName), step.Subsystem), hint)
}

// readJobSchedule is the schedule the options describe, nil without
// --schedule. An option the kind does not use is refused, not ignored.
func readJobSchedule(inv *spec.Invocation, jobName string) (*gosmo.CreateScheduleRequest, error) {
	kind, _ := inv.Values[optSchedule].(string)
	for _, opt := range []string{optScheduleName, optStartDate, optAt, optEvery, optRepeatMinutes, optDays, optDayOfMonth} {
		switch {
		case !inv.Given[opt]:
		case kind == "":
			return nil, usageError("--"+opt+" without --"+optSchedule, "Add --schedule once, daily, weekly, monthly or agent-start.")
		case opt != optScheduleName && !slices.Contains(scheduleOptions[kind], opt):
			return nil, usageError(fmt.Sprintf("--%s does not apply to --%s %s", opt, optSchedule, kind), "")
		}
	}
	if kind == "" {
		return nil, nil
	}
	req := &gosmo.CreateScheduleRequest{Name: jobName, Enabled: true}
	var err error
	if inv.Given[optScheduleName] {
		if req.Name, err = agentName("--"+optScheduleName, inv.Values[optScheduleName].(string)); err != nil {
			return nil, err
		}
	}
	if inv.Given[optAt] {
		if req.ActiveStartTime, err = parseTimeOfDay(inv.Values[optAt].(string)); err != nil {
			return nil, err
		}
	}
	if inv.Given[optStartDate] {
		s := inv.Values[optStartDate].(string)
		if req.ActiveStartDate, err = time.ParseInLocation(time.DateOnly, s, time.UTC); err != nil {
			return nil, usageError(fmt.Sprintf("--%s %q is not a date", optStartDate, s), "Give YYYY-MM-DD, in the server's local time.")
		}
		// msdb's floor (Msg 14266), met only once the job exists.
		if req.ActiveStartDate.Year() < 1990 {
			return nil, usageError(fmt.Sprintf("--%s %s is before 1990-01-01, the earliest Agent accepts", optStartDate, s), "")
		}
	}
	every := inv.Values[optEvery].(int)
	if every < 1 {
		return nil, usageError(fmt.Sprintf("--%s %d: give 1 or more", optEvery, every), "")
	}

	switch kind {
	case scheduleOnce:
		if req.ActiveStartDate.IsZero() {
			return nil, usageError("--schedule once needs --start-date", "Give the day it runs, YYYY-MM-DD, and --at for the time.")
		}
		req.FreqType = gosmo.FreqOnce
		return req, nil
	case scheduleAgentStart:
		req.FreqType = gosmo.FreqAutoStart
		return req, nil
	case scheduleDaily:
		req.FreqType, req.FreqInterval = gosmo.FreqDaily, every
	case scheduleWeekly:
		req.FreqType, req.FreqRecurrenceFactor = gosmo.FreqWeekly, every
		given, _ := inv.Values[optDays].([]string)
		for _, w := range weekdays {
			if slices.Contains(given, w.name) {
				req.FreqInterval |= w.bit
			}
		}
		if req.FreqInterval == 0 {
			return nil, usageError("--schedule weekly needs --days", "Name the days it runs, such as --days mon,wed,fri.")
		}
	case scheduleMonthly:
		req.FreqType, req.FreqRecurrenceFactor = gosmo.FreqMonthly, every
		if !inv.Given[optDayOfMonth] {
			return nil, usageError("--schedule monthly needs --day-of-month", "Give the day it runs, 1 to 31.")
		}
		if req.FreqInterval = inv.Values[optDayOfMonth].(int); req.FreqInterval < 1 || req.FreqInterval > 31 {
			return nil, usageError(fmt.Sprintf("--%s %d is not a day of a month", optDayOfMonth, req.FreqInterval), "Give 1 to 31.")
		}
	}
	req.FreqSubdayType = gosmo.SubdayOnce
	if inv.Given[optRepeatMinutes] {
		n := inv.Values[optRepeatMinutes].(int)
		if n < 1 || n >= 24*60 {
			return nil, usageError(fmt.Sprintf("--%s %d: give 1 to %d", optRepeatMinutes, n, 24*60-1), "")
		}
		if req.ActiveStartTime == endOfDay { // msdb refuses an empty window (Msg 14266), once the job exists
			return nil, usageError(fmt.Sprintf("--%s with --%s 23:59:59 leaves no time to repeat in", optRepeatMinutes, optAt), "Give an earlier --"+optAt+".")
		}
		req.FreqSubdayType, req.FreqSubdayInterval = gosmo.SubdayMinutes, n
	}
	return req, nil
}

// parseTimeOfDay is --at as msdb's HHMMSS integer.
func parseTimeOfDay(s string) (int, error) {
	for _, layout := range []string{"15:04", "15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return hhmmss(t), nil
		}
	}
	return 0, usageError(fmt.Sprintf("--%s %q is not a time of day", optAt, s), "Give HH:MM or HH:MM:SS, 24-hour, in the server's local time.")
}

func hhmmss(t time.Time) int { return t.Hour()*10000 + t.Minute()*100 + t.Second() }

// scheduleText words a schedule not created yet as Schedule.Description
// words it read back, today standing for the start date msdb would fill in.
func scheduleText(req *gosmo.CreateScheduleRequest, today time.Time) string {
	start := req.ActiveStartDate
	if start.IsZero() {
		start = today
	}
	return (&gosmo.Schedule{FreqType: req.FreqType, FreqInterval: req.FreqInterval, FreqSubdayType: req.FreqSubdayType,
		FreqSubdayInterval: req.FreqSubdayInterval, FreqRecurrenceFactor: req.FreqRecurrenceFactor,
		ActiveStartDate: start, ActiveStartTime: req.ActiveStartTime, ActiveEndTime: endOfDay}).Description()
}

// jobCreateFields is job create's record of j, made or (JobID "") planned.
func jobCreateFields(j *gosmo.Job, step, schedule string) []output.Field {
	text := func(key, v string) output.Field { return output.Field{Key: key, Value: v, Null: v == ""} }
	return []output.Field{
		{Key: "job", Value: j.Name}, text("jobId", j.JobID), {Key: "enabled", Value: boolText(j.IsEnabled)},
		text("description", j.Description), {Key: "category", Value: j.Category}, text("owner", j.OwnerLoginName),
		text("step", step), text("schedule", schedule),
	}
}

// jobCreateError is applyWrite's error for the sp_add_job* procedures, with
// msdb's refusals explained.
func jobCreateError(err error) error {
	oe, ok := errors.AsType[*output.Error](err)
	if !ok || oe.SQL == nil {
		return err
	}
	switch oe.SQL.Number {
	case msgJobNameTaken:
		oe.Code, oe.Hint = output.CodeUsageError, "Choose another name: a job the login cannot see may have this one."
	case msgJobValueInvalid, msgJobIdentifier: // 14262 is @category_name's, live on 17.
		oe.Code, oe.Hint = output.CodeNotFound, "The message names the option: --category takes an existing job category, "+
			"--owner a login that is not a Windows group."
	case msgJobOtherOwner:
		oe.Code = output.CodePermissionDenied
	}
	if oe.Code == output.CodePermissionDenied {
		oe.Hint = "Creating a job needs sysadmin or an msdb Agent role (SQLAgentUserRole); --owner another login needs sysadmin."
	}
	return oe
}

func (d Deps) jobCreate(ctx context.Context, inv *spec.Invocation) (*output.Result, error) {
	p, err := readJobPlan(inv)
	if err != nil {
		return nil, err
	}
	res := &output.Result{}
	sc, err := d.connectGated(ctx, inv, res)
	if err != nil {
		return res, err
	}
	defer sc.Close()
	srv := sc.Server

	dbase, err := currentDatabase(ctx, srv, res)
	if err != nil {
		return res, err
	}
	if p.step.Subsystem == stepSubsystems[stepTSQL] {
		p.step.Database = dbase.Name
	}
	if err := checkJobStepType(ctx, srv, p.step); err != nil {
		return res, err
	}
	if w := sqltext.AgentTokenWarning(p.step.Command); w != "" {
		res.Warnings = append(res.Warnings, w)
	}
	switch taken, err := srv.JobByName(ctx, p.job.Name); {
	case err == nil:
		return res, usageError(fmt.Sprintf("a job named %s already exists", gosmo.QuoteName(taken.Name)),
			"Choose another name, or delete it first with job delete.")
	case !errors.Is(err, gosmo.ErrNotFound):
		return res, jobReadError(err)
	}
	planned := ""
	if p.schedule != nil {
		now, err := srv.CurrentTime(ctx)
		if err != nil {
			return res, readError(err)
		}
		// msdb takes a one-time schedule in the past and leaves a job that
		// never runs.
		wall := serverWall(now)
		at := p.schedule.ActiveStartTime
		runs := p.schedule.ActiveStartDate.Add(time.Duration(at/10000)*time.Hour +
			time.Duration(at/100%100)*time.Minute + time.Duration(at%100)*time.Second)
		if p.schedule.FreqType == gosmo.FreqOnce && !runs.After(wall) {
			return res, usageError(fmt.Sprintf("--schedule once at %s is past: the server's clock reads %s", gridTime(runs), gridTime(wall)),
				"Give a later --start-date or --at (server local time), or leave --schedule out and use job start.")
		}
		planned = scheduleText(p.schedule, wall)
		if stopped, ok := errors.AsType[*output.Error](checkAgentRunning(ctx, srv, res)); ok {
			res.Warnings = append(res.Warnings, stopped.Message+": the schedule starts the job only while Agent runs.")
		}
	}

	created := false
	write := func(ctx context.Context) error {
		if _, err := srv.CreateJob(ctx, p.job); err != nil {
			return err
		}
		created = true
		// By name, so that a dry run, whose job does not exist, scripts what
		// a real run sends.
		j := srv.JobRef(p.job.Name)
		if _, err := j.AddStep(ctx, p.step); err != nil {
			return err
		}
		if p.schedule == nil {
			return nil
		}
		_, err := j.AddSchedule(ctx, *p.schedule)
		return err
	}
	if dryRun(inv) {
		plan := &gosmo.Job{Name: p.job.Name, Description: p.job.Description, IsEnabled: p.job.Enabled,
			Category: p.job.Category, OwnerLoginName: p.job.OwnerLogin}
		if plan.Category == "" {
			plan.Category = "[Uncategorized (Local)]"
		}
		if info := srv.Info(); plan.OwnerLoginName == "" && info != nil {
			plan.OwnerLoginName = info.Login
		}
		res.Fields = jobCreateFields(plan, p.step.Name, planned)
		if b := sqltext.SplitBatches(p.step.Command); len(b) != 1 || strings.TrimSpace(b[0].Text) != strings.TrimSpace(p.step.Command) {
			res.Warnings = append(res.Warnings, "The step's command has GO lines, inside a string in tsql: a client that splits on GO cannot run tsql as printed.")
		}
		return res, applyWrite(ctx, inv, res, write)
	}

	werr := applyWrite(ctx, inv, res, write)
	if werr != nil {
		werr = jobCreateError(werr)
		if oe, ok := errors.AsType[*output.Error](werr); ok && oe.SQL != nil && oe.SQL.Number == msgJobNameTaken && !created {
			return res, werr // The job of that name is another's.
		}
		// Ctrl+C or a timeout must not hide what is left behind.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), jobReadBackTimeout)
		defer cancel()
	}
	return res, jobCreated(ctx, srv, p.job.Name, created, res, werr)
}

// jobCreated puts the job read back in res — its record, steps and
// schedules — and returns the call's error. After a failed write (werr) it
// warns what the failure left: created says the job was made for certain, so
// a job that cannot be read is reported too.
func jobCreated(ctx context.Context, srv *gosmo.Server, name string, created bool, res *output.Result, werr error) error {
	quoted := gosmo.QuoteName(name)
	j, err := srv.JobByName(ctx, name)
	if werr != nil && !created && errors.Is(err, gosmo.ErrNotFound) {
		return werr
	}
	var steps []*gosmo.JobStep
	var schedules []*gosmo.Schedule
	if err == nil {
		if steps, err = j.Steps(ctx); err == nil {
			schedules, err = j.Schedules(ctx)
		}
	}
	if err != nil {
		if werr == nil {
			e := jobReadError(err)
			e.Message = "the job was created, but could not be read back: " + e.Message
			return e
		}
		what := fmt.Sprintf("The job %s was created and stays, but what it holds", quoted)
		if !created {
			what = fmt.Sprintf("Whether the job %s was created", quoted)
		}
		res.Warnings = append(res.Warnings, fmt.Sprintf("%s was not read back (%s): check it with job show.", what, err))
		return werr
	}

	step, schedule := "", ""
	if len(steps) > 0 {
		step = steps[0].Name
	}
	if len(schedules) > 0 {
		schedule = schedules[0].Description()
	}
	res.Fields = slices.Concat(jobCreateFields(j, step, schedule), res.Fields)
	res.Sets = []output.Set{jobStepsSet(steps), jobSchedulesSet(schedules)}
	if werr != nil {
		has := "with no step and no schedule"
		switch {
		case len(schedules) > 0:
			has = "with its step and its schedule"
		case len(steps) > 0:
			has = "with its step but no schedule"
		}
		res.Warnings = append(res.Warnings, fmt.Sprintf("The job %s was created and stays, %s. Delete it before creating it again: "+
			"gossms job delete %q --confirm %q.", quoted, has, j.Name, j.Name))
	}
	return werr
}
