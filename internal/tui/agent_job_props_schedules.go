package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

var scheduleOccursItems = []string{
	"Once", "Daily", "Weekly", "Monthly", "Monthly (relative)",
	"When SQL Server Agent starts", "When CPU becomes idle",
}

// scheduleOccursFreqTypes maps scheduleOccursItems indexes to FreqType.
var scheduleOccursFreqTypes = []gosmo.ScheduleFreqType{
	gosmo.FreqOnce, gosmo.FreqDaily, gosmo.FreqWeekly, gosmo.FreqMonthly,
	gosmo.FreqMonthlyRelative, gosmo.FreqAutoStart, gosmo.FreqOnIdle,
}

func scheduleOccursIndex(ft gosmo.ScheduleFreqType) int {
	return slicex.IndexOr(scheduleOccursFreqTypes, ft, 1) // Daily
}

var scheduleSubdayItems = []string{"Once", "Every N seconds", "Every N minutes", "Every N hours"}
var scheduleSubdayTypes = []gosmo.ScheduleSubdayType{gosmo.SubdayOnce, gosmo.SubdaySeconds, gosmo.SubdayMinutes, gosmo.SubdayHours}

func scheduleSubdayIndex(st gosmo.ScheduleSubdayType) int {
	return slicex.IndexOr(scheduleSubdayTypes, st, 0)
}

var weekdayNames = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
var weekdayBits = []int{gosmo.WeekdaySunday, gosmo.WeekdayMonday, gosmo.WeekdayTuesday, gosmo.WeekdayWednesday, gosmo.WeekdayThursday, gosmo.WeekdayFriday, gosmo.WeekdaySaturday}

// defaultWeekdayMask (Mon-Fri) is used when a Weekly schedule's weekdays aren't
// known: a new row, or a FreqType where weekdays don't apply.
var defaultWeekdayMask = gosmo.WeekdayMonday | gosmo.WeekdayTuesday | gosmo.WeekdayWednesday | gosmo.WeekdayThursday | gosmo.WeekdayFriday

var scheduleRelativeItems = []string{"First", "Second", "Third", "Fourth", "Last"}
var scheduleRelativeValues = []int{gosmo.RelativeFirst, gosmo.RelativeSecond, gosmo.RelativeThird, gosmo.RelativeFourth, gosmo.RelativeLast}

func scheduleRelativeIndex(v int) int {
	return slicex.IndexOr(scheduleRelativeValues, v, 0)
}

var scheduleRelativeDayItems = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Day", "Weekday", "Weekend day"}
var scheduleRelativeDayValues = []int{
	gosmo.RelativeDaySunday, gosmo.RelativeDayMonday, gosmo.RelativeDayTuesday, gosmo.RelativeDayWednesday,
	gosmo.RelativeDayThursday, gosmo.RelativeDayFriday, gosmo.RelativeDaySaturday,
	gosmo.RelativeDayDay, gosmo.RelativeDayWeekday, gosmo.RelativeDayWeekendDay,
}

func scheduleRelativeDayIndex(v int) int {
	return slicex.IndexOr(scheduleRelativeDayValues, v, 0)
}

// parseAgentClock parses "HH:MM:SS" (or "H:MM:SS"), surrounding white space
// aside, into msdb's HHMMSS integer encoding. It is strict where Sscanf was
// not: "12:30:00pm", "1:2:3" and "+1:00:00" were read as times, so a typo
// saved a schedule at a time nobody typed.
func parseAgentClock(s string) (int, error) {
	h, rest, ok1 := strings.Cut(strings.TrimSpace(s), ":")
	m, sec, ok2 := strings.Cut(rest, ":")
	if !ok1 || !ok2 || len(h) < 1 || len(h) > 2 || len(m) != 2 || len(sec) != 2 {
		return 0, fmt.Errorf("time must be HH:MM:SS, as 08:30:00")
	}
	var parts [3]int
	for i, p := range []string{h, m, sec} {
		for _, c := range p {
			if c < '0' || c > '9' {
				return 0, fmt.Errorf("time must be HH:MM:SS, as 08:30:00")
			}
			parts[i] = parts[i]*10 + int(c-'0')
		}
	}
	if parts[0] > 23 || parts[1] > 59 || parts[2] > 59 {
		return 0, fmt.Errorf("time %q is not a time of day: hours run 00-23, minutes and seconds 00-59", strings.TrimSpace(s))
	}
	return parts[0]*10000 + parts[1]*100 + parts[2], nil
}

// formatAgentClock is parseAgentClock's inverse.
func formatAgentClock(n int) string {
	return fmt.Sprintf("%02d:%02d:%02d", n/10000, (n%10000)/100, n%100)
}

// parseAgentDate parses "YYYY-MM-DD", surrounding white space aside,
// returning the zero Time for "". A date msdb refuses — before 1990-01-01
// (sp_verify_job_date's floor, Msg 14266) — is refused here, with a message
// naming the form, rather than time.Parse's layout-speak at Apply.
func parseAgentDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, fmt.Errorf("date %q must be a real date written YYYY-MM-DD, as 2026-01-31", s)
	}
	if t.Year() < 1990 {
		return time.Time{}, fmt.Errorf("date %q is before 1990-01-01, the earliest SQL Server Agent accepts", s)
	}
	return t, nil
}

func formatAgentDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

// jobScheduleAttach tracks whether one shared schedule is attached to this job;
// the schedule's definition is edited in Schedule Properties
// (agent_schedule_props.go).
type jobScheduleAttach struct {
	sch          *gosmo.Schedule
	origAttached bool
	attached     bool
}

// pageJobSchedules is the Schedules page: every shared schedule toggled
// attached or not, plus a read-only detail panel. Definitions are edited only
// in Schedule Properties, whose Jobs page points back here.
func pageJobSchedules(sc *db.ServerConn, jobName *string) propPage {
	return propPage{
		title: "Schedules",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			j, err := findAgentJob(ctx, sc, *jobName)
			if err != nil {
				return nil, nil, err
			}
			all, err := sc.Server.Schedules(ctx)
			if err != nil {
				return nil, nil, err
			}
			attachedScheds, err := j.Schedules(ctx)
			if err != nil {
				return nil, nil, err
			}
			// By id: schedule names are not unique, and by name every
			// namesake of an attached schedule showed as attached too.
			attachedIDs := make(map[int]bool, len(attachedScheds))
			for _, sch := range attachedScheds {
				attachedIDs[sch.ID] = true
			}

			// msdb lists a SQLAgentUserRole member only its own schedules, not one
			// another login attached to its job.
			for _, sch := range attachedScheds {
				if !slices.ContainsFunc(all, func(s *gosmo.Schedule) bool { return s.ID == sch.ID }) {
					all = append(all, sch)
				}
			}

			edits := make([]*jobScheduleAttach, len(all))
			for i, sch := range all {
				a := attachedIDs[sch.ID]
				edits[i] = &jobScheduleAttach{sch: sch, origAttached: a, attached: a}
			}

			cols := []string{"Attached", "Name", "Enabled", "Frequency"}
			rowsFor := func() [][]string {
				return slicex.Map(edits, func(e *jobScheduleAttach) []string {
					return []string{mapCell(e.attached), e.sch.Name, boolStr(e.sch.Enabled), e.sch.Description()}
				})
			}

			grid := propsheet.NewCellToggleGrid(cols, 0, func() int { return len(edits) },
				func(row int) { edits[row].attached = !edits[row].attached }, rowsFor)

			nameStatic := propsheet.Static("Name", "")
			enabledStatic := propsheet.Static("Enabled", "")
			ownerStatic := propsheet.Static("Owner", "")
			startStatic := propsheet.Static("Start date", "")
			endStatic := propsheet.Static("End date", "")
			descStatic := propsheet.Static("Description", "")
			detail := propsheet.NewStaticBlock(nameStatic, enabledStatic, ownerStatic,
				startStatic, endStatic, descStatic)
			detail.BindGrid(grid, func(row int) []string {
				sch := edits[row].sch
				endDate := "No end date"
				if !sch.ActiveEndDate.IsZero() {
					endDate = formatAgentDate(sch.ActiveEndDate)
				}
				return []string{sch.Name, boolStr(sch.Enabled), sch.OwnerLoginName,
					formatAgentDate(sch.ActiveStartDate), endDate, sch.Description()}
			})

			gridRow := propsheet.NewGridRow(grid, 10)
			gridRow.DirtyFn = func() bool {
				return slices.ContainsFunc(edits, func(e *jobScheduleAttach) bool { return e.attached != e.origAttached })
			}
			gridRow.RevertFn = func() {
				for _, e := range edits {
					e.attached = e.origAttached
				}
				redrawGrid(grid, cols, rowsFor())
			}

			f := propsheet.NewForm(
				propsheet.Section("Attach schedules to this job"),
				gridRow,
				propsheet.Note("Space/Enter (or click) on Attached toggles whether this job runs on that schedule. A schedule may be shared by more than one job. Edit a schedule's own definition, or create a new one, from SQL Server Agent > Schedules > (schedule) > Properties / New Schedule..."),
				propsheet.Section("Selected schedule"),
				nameStatic, enabledStatic, ownerStatic, startStatic, endStatic, descStatic,
			)

			apply := func(ctx context.Context) error {
				j, err := findAgentJob(ctx, sc, *jobName)
				if err != nil {
					return err
				}
				for _, e := range edits {
					if e.attached == e.origAttached {
						continue
					}
					if e.attached {
						if err := j.AttachSchedule(ctx, e.sch); err != nil {
							return err
						}
					} else if err := j.DetachSchedule(ctx, e.sch); err != nil {
						return err
					}
				}
				return nil
			}
			return f, apply, nil
		},
	}
}

// atLeast1 clamps n to 1, the "recurs every" spinners' minimum
// (agent_schedule_form.go); a stored 0 unused by its FreqType would fall below
// it.
func atLeast1(n int) int {
	if n < 1 {
		return 1
	}
	return n
}
