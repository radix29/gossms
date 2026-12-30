package tui

import (
	"database/sql/driver"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

// Page tests for Job Properties General, Notifications, Schedules and Alerts.
// Steps: agent_job_props_steps_test.go (write plan) and
// agent_job_steps_page_test.go (page end to end).

func loadJobPage(t *testing.T, extra []fakeResponse, build func(sc *db.ServerConn, name *string) propPage) (*gFake, propApply, *propsheet.Form, *string) {
	t.Helper()
	job := jobRow(agentJobName, "Database Maintenance", "appuser", true, 0, 0, "")
	responses := append(agentJobResponses(job), extra...)
	sc, inst := newGConn(t, responses...)
	name := agentJobName
	form, apply := loadPageG(t, build(sc, &name), inst)
	return inst, apply, form, &name
}

// -- General -----------------------------------------------------------------

func jobGeneralResponses() []fakeResponse {
	return []fakeResponse{loginListResponse(), agentCategoryResponse()}
}

func pageJobGeneralFor(sc *db.ServerConn, n *string) propPage { return pageJobGeneral(sc, n) }

// The whole page applies as one sp_update_job, and the rename rides in it
// under the name the server still has. The shared name cell must still end on
// the new name for the post-Apply reload.
func TestJobGeneralAppliesEveryEditInOneStatementUnderTheOldName(t *testing.T) {
	inst, apply, form, name := loadJobPage(t, jobGeneralResponses(), pageJobGeneralFor)

	editText(t, form, "Description", "Rebuilds every index nightly")
	editText(t, form, "Name", "Nightly maintenance")

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst,
		"@job_name = N'Nightly reindex', @new_name = N'Nightly maintenance', @description = N'Rebuilds every index nightly'")
	if *name != "Nightly maintenance" {
		t.Errorf("the shared name cell is still %q after the rename", *name)
	}
}

// Owner and category are dropdowns read back by index into lists the page
// built.
func TestJobGeneralWritesTheOwnerAndCategoryThatWerePicked(t *testing.T) {
	inst, apply, form, _ := loadJobPage(t, jobGeneralResponses(), pageJobGeneralFor)

	editSelect(t, form, "Owner", "otheruser")
	editSelect(t, form, "Category", "Replication")

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "@category_name = N'Replication', @owner_login_name = N'otheruser'")
}

// The checkbox picks between two gosmo calls; inverted, a switched-off job
// keeps running.
func TestJobGeneralDisablingSendsEnabledZero(t *testing.T) {
	inst, apply, form, _ := loadJobPage(t, jobGeneralResponses(), pageJobGeneralFor)

	editCheck(t, form, "Enabled", false)

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "@job_name = N'Nightly reindex', @enabled = 0")
}

// A row dirty on load would rewrite the job (including its owner) on every OK.
func TestJobGeneralUntouchedPageWritesNothing(t *testing.T) {
	inst, apply, _, _ := loadJobPage(t, jobGeneralResponses(), pageJobGeneralFor)

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Errorf("an untouched page wrote:\n%s", strings.Join(stmts, "\n"))
	}
}

// -- Notifications -----------------------------------------------------------

func pageJobNotificationsFor(sc *db.ServerConn, n *string) propPage {
	return pageJobNotifications(sc, n)
}

// The two sections are gated on their own rows, since DirtyPages is page-level
// only.
func TestJobNotificationsDeleteConditionDoesNotRewriteTheEmailOperator(t *testing.T) {
	inst, apply, form, _ := loadJobPage(t, agentOperatorResponses(), pageJobNotificationsFor)

	editCheck(t, form, "Delete job", true)
	editSelect(t, form, "When to delete", "When the job succeeds")

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "@delete_level = 1")
}

// msdb takes a level with no operator and stores "never": the page refuses it.
func TestJobNotificationsEmailWithNoOperatorIsRefused(t *testing.T) {
	_, _, form, _ := loadJobPage(t, agentOperatorResponses(), pageJobNotificationsFor)
	if err := form.Validate(); err != nil {
		t.Fatalf("untouched: %v", err)
	}
	editCheck(t, form, "E-mail", true)
	if err := form.Validate(); err == nil || !strings.Contains(err.Error(), "operator") {
		t.Errorf("Validate = %v", err)
	}
	editSelect(t, form, "Operator", agentOperatorName)
	if err := form.Validate(); err != nil {
		t.Errorf("with an operator: %v", err)
	}
}

// Choosing (None) clears the operator; it was "leave it", and nothing happened.
func TestJobNotificationsNoneClearsTheOperator(t *testing.T) {
	job := jobRow(agentJobName, "Database Maintenance", "appuser", true, 0, 2, agentOperatorName)
	sc, inst := newGConn(t, append(agentJobResponses(job), agentOperatorResponses()...)...)
	name := agentJobName
	form, apply := loadPageG(t, pageJobNotifications(sc, &name), inst)
	editCheck(t, form, "E-mail", false)
	editSelect(t, form, "Operator", noneItem)
	if err := form.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertOneStatement(t, inst, "@notify_level_email = 0, @notify_email_operator_name = N''")
}

// Picks the second of three operators; ignoring the selection would still name
// one.
func TestJobNotificationsEmailsTheOperatorThatWasPicked(t *testing.T) {
	inst, apply, form, _ := loadJobPage(t, agentOperatorResponses(), pageJobNotificationsFor)

	editCheck(t, form, "E-mail", true)
	editSelect(t, form, "Operator", agentOperatorName)

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "@notify_email_operator_name = N'reporting'")
}

// -- Schedules ---------------------------------------------------------------

const (
	schedAttachCol = 0
	schedNameCol   = 1
)

func loadJobSchedulesPage(t *testing.T) (*gFake, propApply, *propsheet.Form) {
	t.Helper()
	inst, apply, form, _ := loadJobPage(t, agentScheduleResponses(),
		func(sc *db.ServerConn, n *string) propPage { return pageJobSchedules(sc, n) })
	if plainGrid(t, form).Row(2) == nil {
		t.Fatal("the schedule grid has fewer than three rows — the fake is under-scripted, not the page wrong")
	}
	return inst, apply, form
}

// Toggles the second schedule; reading the grid against the wrong slice
// attaches one the user never picked.
func TestJobSchedulesAttachesTheScheduleTheRowIsOn(t *testing.T) {
	inst, apply, form := loadJobSchedulesPage(t)

	activateGridCell(t, plainGrid(t, form), schedNameCol, agentScheduleName, schedAttachCol)

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "sp_attach_schedule @job_name = N'Nightly reindex', @schedule_id = 7")
}

// Detaching silently stops the job running.
func TestJobSchedulesDetachesTheOneItWasAttachedTo(t *testing.T) {
	inst, apply, form := loadJobSchedulesPage(t)

	activateGridCell(t, plainGrid(t, form), schedNameCol, "Daily 01:00", schedAttachCol)

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "sp_detach_schedule @job_name = N'Nightly reindex', @schedule_id = 3")
}

// The Attached column comes from a different query and shows which way a toggle
// goes.
func TestJobSchedulesShowsWhichAreAlreadyAttached(t *testing.T) {
	_, _, form := loadJobSchedulesPage(t)
	grid := plainGrid(t, form)

	want := map[string]bool{"Daily 01:00": true, agentScheduleName: false, "Weekly Sunday": false}
	for name, attached := range want {
		row := grid.Row(gridRowIndex(t, grid, schedNameCol, name))
		if got := row[schedAttachCol] == mapCell(true); got != attached {
			t.Errorf("schedule %q shows attached=%v, want %v", name, got, attached)
		}
	}
}

// msdb lists a SQLAgentUserRole member only its own schedules: one another login
// attached to its job is listed from the job, or the job would seem to have none.
func TestJobSchedulesListsAnAttachedOneTheLoginDoesNotOwn(t *testing.T) {
	others := scheduleRow(12, "Set by the DBA", 4, 1, 0, "")
	inst, apply, form, _ := loadJobPage(t, []fakeResponse{
		{match: "sysjobschedules js ON js.schedule_id", cols: 17, rows: [][]driver.Value{others}},
		{match: "FROM   msdb.dbo.sysschedules sch", cols: 17, rows: [][]driver.Value{scheduleRow(3, "Daily 01:00", 4, 1, 0, "appuser")}},
	}, func(sc *db.ServerConn, n *string) propPage { return pageJobSchedules(sc, n) })

	activateGridCell(t, plainGrid(t, form), schedNameCol, "Set by the DBA", schedAttachCol)
	if err := apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertOneStatement(t, inst, "sp_detach_schedule @job_name = N'Nightly reindex', @schedule_id = 12")
}

// -- Alerts ------------------------------------------------------------------

const (
	alertLinkCol = 0
	alertNameCol = 1
)

func loadJobAlertsPage(t *testing.T) (*gFake, propApply, *propsheet.Form) {
	t.Helper()
	inst, apply, form, _ := loadJobPage(t, agentAlertResponses(),
		func(sc *db.ServerConn, n *string) propPage { return pageJobAlerts(sc, n) })
	if plainGrid(t, form).Row(1) == nil {
		t.Fatal("the alert grid has fewer than two rows — the fake is under-scripted, not the page wrong")
	}
	return inst, apply, form
}

// The edit slice parallels the filtered list; a mismatch writes every toggle
// past the WMI alert to its neighbour.
func TestJobAlertsExcludesWMIAlerts(t *testing.T) {
	_, _, form := loadJobAlertsPage(t)
	grid := plainGrid(t, form)

	for i := 0; ; i++ {
		row := grid.Row(i)
		if row == nil {
			if i != 2 {
				t.Errorf("the grid has %d rows, want the two non-WMI alerts", i)
			}
			break
		}
		if row[alertNameCol] == "WMI deadlock" {
			t.Fatal("the WMI alert is listed on a page that cannot manage it")
		}
	}
}

// Links an alert currently responding to another job — the reassignment the
// page warns about.
func TestJobAlertsLinkingReassignsTheAlertToThisJob(t *testing.T) {
	inst, apply, form := loadJobAlertsPage(t)

	activateGridCell(t, plainGrid(t, form), alertNameCol, "Sev 17 errors", alertLinkCol)

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "sp_update_alert @name = N'Sev 17 errors', @job_name = N'Nightly reindex'")
}

// An empty @job_name is sp_update_alert's "no job response"; anything else
// fails as a missing job.
func TestJobAlertsUnlinkingClearsTheJob(t *testing.T) {
	inst, apply, form := loadJobAlertsPage(t)

	activateGridCell(t, plainGrid(t, form), alertNameCol, agentAlertName, alertLinkCol)

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "sp_update_alert @name = N'Sev 20 errors', @job_name = N''")
}

func TestJobAlertsResponseFollowsPendingLinkAndRevert(t *testing.T) {
	for _, tc := range []struct {
		name, original, changed string
	}{
		{"Sev 17 errors", "Backup log", agentJobName + " (this job)"},
		{agentAlertName, agentJobName + " (this job)", "(none)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inst, _, form := loadJobAlertsPage(t)
			grid := plainGrid(t, form)
			selectGridRow(t, grid, alertNameCol, tc.name)
			if got := staticValue(t, form, "Response"); got != tc.original {
				t.Fatalf("initial response = %q, want %q", got, tc.original)
			}
			activateGridCell(t, grid, alertNameCol, tc.name, alertLinkCol)
			if got := staticValue(t, form, "Response"); got != tc.changed {
				t.Fatalf("pending response = %q, want %q", got, tc.changed)
			}
			form.Revert()
			if got := staticValue(t, form, "Response"); got != tc.original || form.Dirty() {
				t.Fatalf("reverted response = %q, dirty=%v", got, form.Dirty())
			}
			if len(inst.Statements()) != 0 {
				t.Fatal("local link/Revert wrote to the server")
			}
		})
	}
}

// Two schedules named Daily, the job attached to the first (id 7). Attached
// is decided by id: by name, the job's second namesake showed as attached
// too, so ticking it did nothing and unticking it detached a schedule the
// job never had. Ticking the second attaches it by its own id.
func TestJobSchedulesTellsTwinNamesApartByID(t *testing.T) {
	twins := [][]driver.Value{
		scheduleRow(7, "Daily", 4, 1, 0, "appuser"),
		scheduleRow(8, "Daily", 4, 1, 0, "appuser"),
	}
	inst, apply, form, _ := loadJobPage(t, []fakeResponse{
		{match: "sysjobschedules js ON js.schedule_id", cols: 17, rows: twins[:1]},
		{match: "FROM   msdb.dbo.sysschedules sch", cols: 17, rows: twins},
	}, func(sc *db.ServerConn, n *string) propPage { return pageJobSchedules(sc, n) })

	g := plainGrid(t, form)
	if got := []string{g.Row(0)[schedAttachCol], g.Row(1)[schedAttachCol]}; got[0] != "[x]" || got[1] != "[ ]" {
		t.Fatalf("Attached = %v, want [[x] [ ]]: only schedule 7 is attached", got)
	}

	selectGridRow(t, g, schedNameCol, "Daily")
	gridKey(t, g, tcell.KeyDown)
	for {
		if _, c := g.SelectedCell(); c == schedAttachCol {
			break
		}
		gridKey(t, g, tcell.KeyLeft)
	}
	if !g.HandleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModNone)) {
		t.Fatal("DataGrid refused Space")
	}
	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "sp_attach_schedule @job_name = N'Nightly reindex', @schedule_id = 8")
}

// msdb trims a new name and takes an empty one as "no change", so the page must
// too: the sheet reloads the job by the name it noted.
func TestAgentRenameIsWhatMsdbStores(t *testing.T) {
	inst, apply, form, name := loadJobPage(t, jobGeneralResponses(), pageJobGeneralFor)
	editText(t, form, "Name", "  Nightly maintenance ")
	if err := form.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertOneStatement(t, inst, "@new_name = N'Nightly maintenance'")
	if *name != "Nightly maintenance" {
		t.Errorf("the shared name is %q", *name)
	}

	for _, bad := range []string{"", "   ", strings.Repeat("x", 129)} {
		_, _, form, _ := loadJobPage(t, jobGeneralResponses(), pageJobGeneralFor)
		editText(t, form, "Name", bad)
		if form.Validate() == nil {
			t.Errorf("name %q is accepted", bad)
		}
	}

	inst, apply, form, name = loadJobPage(t, jobGeneralResponses(), pageJobGeneralFor)
	editText(t, form, "Name", agentJobName+" ")
	if err := apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 || *name != agentJobName {
		t.Errorf("a trailing space alone wrote %q, name %q", stmts, *name)
	}
}

// The History page asks for runs: the newest 100 rows of a job of many steps are
// nearly all steps.
func TestJobHistoryPageReadsRunsNotSteps(t *testing.T) {
	_, _, form, _ := loadJobPage(t, []fakeResponse{
		{match: "WHERE  h.step_id = 0", cols: 8, rows: [][]driver.Value{
			{agentJobName, int64(20260801), int64(30000), int64(15), int64(0), "The job failed.", int64(0), "(Job outcome)"},
		}},
	}, func(sc *db.ServerConn, n *string) propPage { return pageJobHistory(nil, sc, n) })
	if row := plainGrid(t, form).Row(0); row == nil || row[1] != "Failed" || plainGrid(t, form).Row(1) != nil {
		t.Errorf("row 0 = %q", row)
	}
}
