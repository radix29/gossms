package tui

import (
	"context"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// pageJobHistory is the read-only History page: run-level history (step_id = 0
// rows, one per execution) and the selected run's detail. "Invoked by" is
// inside the Message text Agent writes. Ctrl+C on Message copies it. apply is
// nil.
func pageJobHistory(d *PropDialog, sc *db.ServerConn, jobName *string) propPage {
	return propPage{
		title: "History",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			j, err := findAgentJob(ctx, sc, *jobName)
			if err != nil {
				return nil, nil, err
			}
			// Not Job.History, whose newest 100 rows are mostly steps: a job of many
			// steps showed a run or two, and one past 99 steps none.
			history, err := sc.Server.SearchJobHistory(ctx, gosmo.JobHistoryFilter{JobName: j.Name})
			if err != nil {
				return nil, nil, err
			}
			runs := slicex.Map(history, func(h *gosmo.JobHistoryEntry) *jobHistoryRun {
				return &jobHistoryRun{
					date: formatSQLDate(h.RunDate), outcome: formatJobOutcome(h.Outcome),
					duration: core.FormatClock(h.Duration), message: h.Message,
				}
			})

			cols := []string{"Date/Time", "Outcome", "Duration"}
			rows := slicex.Map(runs, func(r *jobHistoryRun) []string { return []string{r.date, r.outcome, r.duration} })
			grid := controls.NewDataGrid()
			grid.SetData(cols, rows)

			dateStatic := propsheet.Static("Run date", "")
			outcomeStatic := propsheet.Static("Outcome", "")
			durationStatic := propsheet.Static("Duration", "")
			messageStatic := propsheet.Static("Message", "")
			detail := propsheet.NewStaticBlock(dateStatic, outcomeStatic, durationStatic, messageStatic)
			detail.BindGrid(grid, func(row int) []string {
				r := runs[row]
				return []string{r.date, r.outcome, r.duration, r.message}
			})

			viewFullBtn := widgets.NewButton("View Full History", func() {
				d.app.showAgentJobHistory(sc, *jobName)
			})

			f := propsheet.NewForm(
				propsheet.Section("Recent job history"),
				propsheet.NewGridRow(grid, 10),
				propsheet.Section("Selected run details"),
				dateStatic, outcomeStatic, durationStatic, messageStatic,
				propsheet.Buttons(viewFullBtn),
			)
			return f, nil, nil
		},
	}
}

// jobHistoryRun is one formatted row for the History grid and detail panel.
type jobHistoryRun struct {
	date, outcome, duration, message string
}
