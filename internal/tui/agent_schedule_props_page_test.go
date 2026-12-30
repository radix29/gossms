package tui

import (
	"database/sql/driver"
	"strings"
	"testing"
	"time"

	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

// Schedule Properties > General end to end. agent_schedule_form_test.go pins
// the form's round trip, which can't see a swapped table entry (Monday's box
// setting Tuesday's bit); only the statement sent shows the ticked day's bit.

func loadSchedulePage(t *testing.T) (*gFake, propApply, *propsheet.Form, *string) {
	t.Helper()
	responses := append(agentScheduleResponses(), loginListResponse())
	sc, inst := newGConn(t, responses...)
	name := agentScheduleName
	form, apply := loadPageG(t, pageScheduleGeneral(sc, agentScheduleID, &name), inst)
	return inst, apply, form, &name
}

// The schedule is Daily, so weekdays start Mon-Fri; unticking three leaves
// Monday and Wednesday, 2|8. Any rotation of the table changes this.
func TestScheduleGeneralWeeklyWritesTheBitsOfTheDaysThatWereTicked(t *testing.T) {
	inst, apply, form, _ := loadSchedulePage(t)

	editSelect(t, form, "Occurs", "Weekly")
	tg := toggleGrid(t, form)
	for _, day := range []string{"Tuesday", "Thursday", "Friday"} {
		toggleByName(t, tg, day, 0)
	}

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst,
		"sp_update_schedule @schedule_id = 7, @freq_type = 8, @freq_interval = 10, "+
			"@freq_subday_type = 1, @freq_subday_interval = 1, "+
			"@freq_relative_interval = 0, @freq_recurrence_factor = 1")
}

// sp_update_schedule takes an id, so a page that lost its schedule would still
// emit a well-formed statement for schedule 0 or the first one.
func TestScheduleGeneralAddressesTheScheduleItLoaded(t *testing.T) {
	inst, apply, form, _ := loadSchedulePage(t)

	editText(t, form, "Start time (HH:MM:SS)", "02:30:00")

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "sp_update_schedule @schedule_id = 7, @active_start_date = 20260101, "+
		"@active_end_date = 99991231, @active_start_time = 23000, @active_end_time = 235959")
}

// 99991231 is msdb's "runs forever"; keeping it after the user set an end date
// never stops the schedule.
func TestScheduleGeneralGivingAnEndDateReplacesTheNoEndDateSentinel(t *testing.T) {
	inst, apply, form, _ := loadSchedulePage(t)

	editCheck(t, form, "No end date", false)
	editText(t, form, "End date (YYYY-MM-DD)", "2026-12-31")

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "@active_start_date = 20260101, @active_end_date = 20261231")
}

// The page applies as one sp_update_schedule, addressed by the schedule_id it
// loaded, and the shared name cell follows the rename — or the reload looks
// for a vanished name.
func TestScheduleGeneralAppliesEveryEditInOneStatementUnderTheLoadedID(t *testing.T) {
	inst, apply, form, name := loadSchedulePage(t)

	editSelect(t, form, "Owner", "otheruser")
	editText(t, form, "Name", "Hourly (business hours)")

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst,
		"@schedule_id = 7, @new_name = N'Hourly (business hours)', @owner_login_name = N'otheruser'")
	if *name != "Hourly (business hours)" {
		t.Errorf("the shared name cell is still %q after the rename", *name)
	}
}

// A shared schedule serves every attached job, so one phantom write moves them
// all.
func TestScheduleGeneralUntouchedPageWritesNothing(t *testing.T) {
	inst, apply, _, _ := loadSchedulePage(t)

	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Errorf("an untouched page wrote:\n%s", strings.Join(stmts, "\n"))
	}
}

// twinScheduleResponses scripts two schedules both named Daily — msdb allows
// it, and SSMS's New Job ▸ Schedules makes one per job — with ids 7 and 8.
// The by-name answer is deliberately the first, so an action that resolved
// the node by name would hit schedule 7.
func twinScheduleResponses() []fakeResponse {
	twins := [][]driver.Value{
		scheduleRow(7, "Daily", 4, 1, 0, "appuser"),
		scheduleRow(8, "Daily", 4, 1, 0, "appuser"),
	}
	return append(scheduleByIDResponses(twins),
		fakeResponse{match: "WHERE sch.name = @p1", cols: 17, rows: twins},
		fakeResponse{match: "FROM   msdb.dbo.sysschedules sch", cols: 17, rows: twins},
		fakeResponse{match: "WHERE  js.schedule_id = @p1", cols: 3},
	)
}

// twinScheduleNode is Object Explorer's node for the second Daily, id 8.
func twinScheduleNode(sc *db.ServerConn) *explorerNode {
	n := opNode(NodeAgentSchedule, "", "Daily", "")
	n.data.conn = sc
	n.data.AgentScheduleID = 8
	parent := &explorerNode{label: "Schedules"}
	n.Parent = parent
	parent.Children = []*explorerNode{n}
	return n
}

// Two nodes labelled Daily stand for two schedules. Each action on the
// second must reach schedule 8 and nothing else: by name, Disable and Delete
// would read whichever row came back first and write to schedule 7.
func TestScheduleActionsOnATwinNameHitTheNodesOwnID(t *testing.T) {
	for _, c := range []struct {
		name, want string
		act        func(a *App, sc *db.ServerConn, n *explorerNode)
	}{
		{"disable", "sp_update_schedule @schedule_id = 8, @enabled = 0",
			func(a *App, sc *db.ServerConn, n *explorerNode) { a.setAgentScheduleEnabled(sc, n, false) }},
		{"delete", "sp_delete_schedule @schedule_id = 8",
			func(a *App, sc *db.ServerConn, n *explorerNode) {
				a.deleteAgentSchedule(sc, n)
				answerDelete(t, a, false)
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := newTestApp()
			sc, inst := newGConn(t, twinScheduleResponses()...)
			c.act(a, sc, twinScheduleNode(sc))
			waitAndDrain(t, a)
			assertOneStatement(t, inst, c.want)
			if a.statusText != "" && strings.Contains(a.statusText, "failed") {
				t.Errorf("status = %q", a.statusText)
			}
		})
	}
}

// The detail pane and Schedule Properties read the node's own schedule; the
// Properties apply writes it by id.
func TestScheduleReadsOnATwinNameUseTheNodesOwnID(t *testing.T) {
	sc, inst := newGConn(t, append(twinScheduleResponses(), loginListResponse())...)
	if _, _, err := agentScheduleDetail(t.Context(), sc, twinScheduleNode(sc)); err != nil {
		t.Fatalf("detail pane: %v", err)
	}
	if args, ok := inst.ReadArgs("WHERE sch.schedule_id = @p1"); !ok || len(args) != 1 || args[0] != int64(8) {
		t.Errorf("detail pane read schedule %v, want id 8", args)
	}
	if reads := inst.Reads("WHERE sch.name = @p1"); len(reads) != 0 {
		t.Errorf("a schedule was read by name: %v", reads)
	}

	name := "Daily"
	form, apply := loadPageG(t, pageScheduleGeneral(sc, 8, &name), inst)
	editCheck(t, form, "Enabled", false)
	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "sp_update_schedule @schedule_id = 8, @enabled = 0")
}

// serverClock answers CurrentTime: 10:00 on 2026-11-03, two hours ahead of UTC.
func serverClock() fakeResponse {
	return fakeResponse{match: "SYSDATETIMEOFFSET()", cols: 1,
		rows: [][]driver.Value{{time.Date(2026, 11, 3, 10, 0, 0, 0, time.FixedZone("", 2*3600))}}}
}

// msdb takes a one-time schedule already past and never runs it.
func TestAPastOneTimeScheduleIsRefusedByTheServersClock(t *testing.T) {
	for _, tc := range []struct {
		date, clock string
		enabled, ok bool
	}{
		{"2026-11-03", "10:00:00", true, false},
		{"2026-11-03", "10:00:01", true, true},
		{"2026-11-02", "23:00:00", true, false},
		{"2026-11-02", "23:00:00", false, true},
		{"", "09:00:00", true, false}, // no date is the server's today
	} {
		sc, _ := newGConn(t, serverClock())
		f := newScheduleFreqForm()
		f.occursSelect.SetSelected(0)
		f.enabledCheck.SetChecked(tc.enabled)
		f.startDateField.SetValue(tc.date)
		f.startTimeField.SetValue(tc.clock)
		if err := f.refusePastOnce(t.Context(), sc); (err == nil) != tc.ok {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

// One that has run can still be renamed; giving it another past time is refused.
func TestScheduleGeneralChecksAOneTimeScheduleOnlyWhenItsTimingChanges(t *testing.T) {
	once := scheduleRow(agentScheduleID, agentScheduleName, 1, 0, 0, "appuser") // 2026-01-01 01:00
	responses := append(scheduleByIDResponses([][]driver.Value{once}), loginListResponse(), serverClock())
	sc, inst := newGConn(t, responses...)
	name := agentScheduleName
	form, apply := loadPageG(t, pageScheduleGeneral(sc, agentScheduleID, &name), inst)
	editText(t, form, "Start time (HH:MM:SS)", "02:00:00")
	if apply(t.Context()) == nil || len(inst.Statements()) != 0 {
		t.Errorf("a past time was accepted; wrote %q", inst.Statements())
	}
	form.Revert()
	editText(t, form, "Name", "Ran already")
	if err := apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertOneStatement(t, inst, "@new_name = N'Ran already'")
}

func TestNewScheduleRefusesAPastOneTimeScheduleBeforeCreatingIt(t *testing.T) {
	d, inst := newScheduleDialog(t, serverClock())
	editText(t, d.forms[0], "Name", newScheduleName)
	editSelect(t, d.forms[0], "Occurs", "Once")
	editText(t, d.forms[0], "Start date (YYYY-MM-DD)", "2026-11-01")
	if d.applyFns[0](t.Context()) == nil || len(inst.Reads("sp_add_schedule")) != 0 {
		t.Error("the schedule was created")
	}
}
