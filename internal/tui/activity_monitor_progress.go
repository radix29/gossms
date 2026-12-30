package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

var progressSet = query.ResultSet{
	Columns: []string{"session", "command", "% done", "remaining", "estimated end", "elapsed", "database",
		"status", "wait type", "blocked by", "login", "application", waitsStatementCol},
	ColumnTypes: []string{"int", "nvarchar", "decimal", "decimal", "datetime", "decimal", "nvarchar",
		"nvarchar", "nvarchar", "int", "nvarchar", "nvarchar", "nvarchar"},
}

// amProgressPane is the Progress tab: a grid of the running commands the server
// estimates the end of. It is fed by the activity collector, so it shares its
// rate and Pause, and like the Waits tab's grids it keeps its rows while in use
// (liveGridHeld).
type amProgressPane struct {
	*containers.ReportRegions[int] // one stop, the grid
	killer                         *sessionKiller
	grid                           *controls.DataGrid

	// read is the newest reading and view the one on screen, older while the
	// grid is held (dirty).
	read, view activity.Progress
	dirty      bool
}

func newAMProgressPane(am *ActivityMonitor) *amProgressPane {
	p := &amProgressPane{killer: am.newDashboardKiller(), grid: am.newLiveGrid()}
	p.grid.OnMenuItems = func() []controls.MenuItem { return p.killer.menuItems(p.selectedSession()) }
	node := &containers.ReportNode{Child: p.grid}
	p.ReportRegions = containers.NewReportRegions(node, containers.ReportStop[int]{Node: node})
	return p
}

// HandleKey keeps Tab for the Activity Monitor's tabs, as on its other pages.
func (p *amProgressPane) HandleKey(ev *tcell.EventKey) bool {
	if !p.OverlayActive() && core.TabDirection(ev) != 0 {
		return false
	}
	return p.ReportRegions.HandleKey(ev)
}

// Focus passes on losing the focus once, for amWaitsPane.Focus's reason.
func (p *amProgressPane) Focus(on bool) {
	if on || p.Focused() {
		p.ReportRegions.Focus(on)
	}
}

// DrawContent installs what arrived while the grid was held, then draws.
func (p *amProgressPane) DrawContent(s tcell.Screen) {
	p.sync()
	p.ReportRegions.DrawContent(s)
}

// release drops the readings, which hold statement texts.
func (p *amProgressPane) release() {
	p.read, p.view, p.dirty = activity.Progress{}, activity.Progress{}, false
	p.grid.SetView(controls.GridData{})
}

// set takes a new reading.
func (p *amProgressPane) set(r activity.Progress) {
	p.read, p.dirty = r, true
	p.sync()
}

// sync shows the newest reading if the grid is not held.
func (p *amProgressPane) sync() {
	if _, c0, _, c1 := p.grid.SelectionBounds(); p.dirty && c0 == c1 && !liveGridHeld(p.InteractionBusy(), p.grid) {
		p.show()
	}
	p.grid.SetStatus(p.status())
}

func (p *amProgressPane) show() {
	p.view, p.dirty = p.read, false
	rows := p.view.Rows
	set := progressSet
	for _, r := range rows {
		set.Rows = append(set.Rows, progressRow(r))
	}
	p.grid.SetMaxCellWidth(p.killer.am.app.cfg.MaxCellLength + 2)
	p.grid.SetView(controls.GridData{
		Columns: set.Columns, Rows: waitTaskRows{set}, Sortable: true, FillLastColumn: true,
		RowKey: func(i int) any { return [2]int{rows[i].SessionID, rows[i].RequestID} },
	})
	p.grid.SetColumnAlignments(resultColumnAligns(set))
}

// progressRow is r in progressSet's columns. What the server has not said is
// blank: no percentage yet, and so no estimate.
func progressRow(r gosmo.RequestProgress) []string {
	done, remaining, end, blocker := "", "", "", ""
	if r.PercentComplete > 0 {
		done = strconv.FormatFloat(r.PercentComplete, 'f', 1, 64)
	}
	if r.Remaining > 0 {
		remaining = core.FormatClock(r.Remaining)
		end = r.EstimatedEnd().Format(time.DateTime)
	}
	if r.BlockingSessionID != 0 {
		blocker = strconv.Itoa(r.BlockingSessionID)
	}
	return []string{strconv.Itoa(r.SessionID), r.Command, done, remaining, end, core.FormatClock(r.Elapsed), r.DatabaseName,
		r.Status, r.WaitType, blocker, r.LoginName, r.ProgramName, strings.TrimSpace(r.Statement)}
}

// selectedSession is the session of the grid's sole selected row.
func (p *amProgressPane) selectedSession() (int, bool) {
	rows := p.grid.SelectedRows()
	if len(rows) != 1 {
		return 0, false
	}
	i := p.grid.SourceRow(rows[0])
	if i < 0 || i >= len(p.view.Rows) {
		return 0, false
	}
	return p.view.Rows[i].SessionID, true
}

// status is the grid's status. The estimated end is on the server's clock, so
// it says so.
func (p *amProgressPane) status() string {
	if p.view.At.IsZero() {
		return "Not read yet"
	}
	at := p.view.At.Format("15:04:05")
	status := "No backup, restore, DBCC, index reorganize or rollback is running at " + at
	if n := len(p.view.Rows); n > 0 {
		status = fmt.Sprintf("%d running at %s; estimated end is server time", n, at)
	}
	if p.dirty {
		status += waitsHeld
	}
	return status
}
