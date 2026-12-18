package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/widgets"
)

// ag_dashboard_draw.go holds the Always On dashboard's layout: header block,
// two labelled grids, key hint row.

// agDashHeaderRows is two fact lines plus a provenance/error line.
const agDashHeaderRows = 3

// agGridChrome is a DataGrid's non-data lines (header, separator, status bar).
const agGridChrome = 3

// SetBounds splits header, replica section, database section, hint. The replica
// grid is sized to its contents when possible (few, fixed rows); the databases
// get the rest.
func (d *AGDashboard) SetBounds(x, y, w, h int) {
	r := core.Rect{X: x, Y: y, W: w, H: h}
	if r != d.rect {
		d.CancelMouseDrag()
	}
	d.rect = r

	body := h - agDashHeaderRows - 1 // less the hint row
	if body < 4 {
		// Too short to split; the replica grid is the more useful half (it
		// names the primary).
		d.topRect = core.Rect{X: x, Y: y + agDashHeaderRows, W: w, H: max(0, body)}
		d.bottomRect = core.Rect{X: x, Y: y + h, W: w, H: 0}
		d.topGrid.SetBounds(d.topRect.X, d.topRect.Y, d.topRect.W, d.topRect.H)
		d.bottomGrid.SetBounds(d.bottomRect.X, d.bottomRect.Y, d.bottomRect.W, 0)
		d.focusTabEntry(false)
		return
	}

	// Each section spends a line on its bar.
	want := max(len(d.topRows)+agGridChrome, agGridChrome+1)
	replicaH := min(want, (body-2)/2)
	replicaH = max(replicaH, 4)

	replicaY := y + agDashHeaderRows + 1 // below the "Availability replicas" bar
	d.topRect = core.Rect{X: x, Y: replicaY, W: w, H: replicaH}
	dbY := replicaY + replicaH + 1 // below the "Availability databases" bar
	d.bottomRect = core.Rect{X: x, Y: dbY, W: w, H: max(0, y+h-1-dbY)}

	d.topGrid.SetBounds(d.topRect.X, d.topRect.Y, d.topRect.W, d.topRect.H)
	d.bottomGrid.SetBounds(d.bottomRect.X, d.bottomRect.Y, d.bottomRect.W, d.bottomRect.H)
	d.applyFocus()
}

func (d *AGDashboard) Draw(s tcell.Screen) {
	d.DrawContent(s)
	d.DrawOverlay(s)
}

func (d *AGDashboard) DrawContent(s tcell.Screen) {
	core.FillRect(s, d.rect, ' ', theme.StylePanel())
	d.drawHeader(s)

	topTitle, bottomTitle := "Availability replicas", "Availability databases"
	if d.allGroups() {
		topTitle, bottomTitle = "Availability groups", "Availability replicas"
	}
	if d.topRect.H > 0 {
		d.drawSectionBar(s, d.topRect.Y-1, topTitle)
		d.topGrid.Draw(s)
	}
	if d.bottomRect.H > 0 {
		d.drawSectionBar(s, d.bottomRect.Y-1, bottomTitle)
		d.bottomGrid.Draw(s)
	}
	d.drawHint(s)
}

func (d *AGDashboard) DrawOverlay(s tcell.Screen) {
	// Overlays after every grid so a "Show Value" popup isn't painted over by
	// the next section bar.
	d.focusGroup.DrawOverlay(s)
}

// drawSectionBar draws a section title strip, the one the Activity Monitor
// draws.
func (d *AGDashboard) drawSectionBar(s tcell.Screen, y int, title string) {
	if y < d.rect.Y || y >= d.rect.Bottom() {
		return
	}
	charts.DrawSectionBar(s, core.Rect{X: d.rect.X, Y: y, W: d.rect.W, H: charts.SectionBarHeight}, title, nil)
}

func (d *AGDashboard) drawHeader(s tcell.Screen) {
	w := d.rect.W - 2
	if w <= 0 || d.rect.H <= 0 {
		return
	}
	if d.rect.H < agDashHeaderRows {
		clip := core.NewClipScreen(s)
		clip.SetClip(d.rect)
		s = clip
	}
	title, summary := d.headerText()
	frame := widgets.StateFrame{
		Text: d.refreshState(), Severity: widgets.StateDim,
		LastSuccess: d.snap.at, Paused: d.paused.Load(), Deferred: d.deferred != nil,
	}
	refresh := widgets.StateRegion{StateOptions: widgets.StateOptions{
		Frame: func() widgets.StateFrame { return frame },
		Style: widgets.PanelStateStyle,
	}}
	header := controls.HeaderBar{
		Left: title, SecondLine: summary, RightContent: &refresh,
		Style: theme.StylePanel(), LeftStyle: theme.StylePanel().Bold(true),
	}
	header.SetBounds(d.rect.X, d.rect.Y, d.rect.W, min(2, d.rect.H))
	header.Draw(s)

	noteFrame := widgets.StateFrame{Text: d.note(), Severity: widgets.StateDim, LastSuccess: d.snap.at}
	if d.err != nil {
		noteFrame.Severity = widgets.StateError
	}
	note := widgets.StateRegion{
		Rect: core.Rect{X: d.rect.X + 1, Y: d.rect.Y + 2, W: w, H: 1},
		StateOptions: widgets.StateOptions{
			Frame: func() widgets.StateFrame { return noteFrame },
			Style: widgets.PanelStateStyle,
		},
	}
	note.Draw(s)
}

func (d *AGDashboard) headerText() (title, summary string) {
	if d.allGroups() {
		return "Always On — " + d.conn.Opts.Server, d.allGroupsSummary()
	}
	group, state := d.agName, "Loading..."
	primary, cluster, backups := "—", "—", "—"
	if d.snap.ok() {
		g := d.snap.group
		state = orDefault(string(g.SynchronizationHealth), "(unknown)")
		primary = orDefault(g.PrimaryReplicaServerName, "(none visible)")
		cluster = orDefault(string(g.ClusterType), "WSFC (implied)")
		backups = orDefault(string(g.AutomatedBackupPreference), "—")
	}

	return fmt.Sprintf("Availability group %s — %s", group, state),
		fmt.Sprintf("Primary: %s     Cluster type: %s     Automated backups: %s     Replicas: %d     Databases: %d",
			primary, cluster, backups, len(d.snap.replicas), agDistinctDatabases(d.snap.dbs))
}

func (d *AGDashboard) allGroupsSummary() string {
	if !d.snap.ok() {
		return "Reading..."
	}
	unhealthy := 0
	replicas, databases := 0, 0
	for _, g := range d.snap.groups {
		if g.issues() != "" {
			unhealthy++
		}
		replicas += len(g.replicas)
		databases += agDistinctDatabases(g.dbs)
	}
	health := "all healthy"
	if unhealthy > 0 {
		health = fmt.Sprintf("%d needing attention", unhealthy)
	}
	return fmt.Sprintf("Availability groups: %d (%s)     Replicas: %d     Databases: %d",
		len(d.snap.groups), health, replicas, databases)
}

// refreshState is the header's right end: when the numbers were read and
// whether polling runs. A silently paused dashboard would mislead.
func (d *AGDashboard) refreshState() string {
	if !d.snap.ok() {
		if d.paused.Load() {
			return "PAUSED"
		}
		return "Reading..."
	}
	age := time.Since(d.snap.at)
	text := "Refreshed " + d.snap.at.Format("15:04:05")
	if d.paused.Load() {
		return text + "   PAUSED"
	}
	text += "   every " + agDashboardRateLabels[d.rateIdx.Load()]
	// Only once stale enough to matter; within the poll cadence it's noise.
	if age > 2*d.rate() {
		text += fmt.Sprintf("   (%ds old)", int(age.Seconds()))
	}
	return text
}

// note is the header's third line: the last refresh error, else the reading's
// source.
func (d *AGDashboard) note() string {
	if d.err != nil {
		if d.snap.ok() {
			return "Last refresh failed, showing the previous reading: " + d.err.Error()
		}
		return d.err.Error()
	}
	if d.allGroups() {
		if d.snap.ok() && len(d.snap.groups) == 0 {
			return "This instance has no availability groups."
		}
		return "Enter opens the selected group's own dashboard."
	}
	if d.snap.followed {
		return "Read from the primary replica " + d.snap.group.PrimaryReplicaServerName +
			" — send and redo queues for a secondary's databases are only reported there."
	}
	return ""
}

func (d *AGDashboard) drawHint(s tcell.Screen) {
	y := d.rect.Bottom() - 1
	if y <= d.rect.Y || d.rect.W <= 2 {
		return
	}
	pal := theme.Active()
	style := theme.StyleMenuBar()
	core.FillRect(s, core.Rect{X: d.rect.X, Y: y, W: d.rect.W, H: 1}, ' ', style)
	resume := "P Pause"
	if d.paused.Load() {
		resume = "P Resume"
	}
	items := []string{"F5 Refresh", resume, "+/- Rate", "Tab Switch grid", "Ctrl+C Copy"}
	if d.allGroups() {
		items = append([]string{"Enter Open group"}, items...)
	}
	hint := strings.Join(items, "   ")
	core.DrawTextClipped(s, d.rect.X+1, y, d.rect.W-2, style.Foreground(pal.TextDim), hint)
}

// agDistinctDatabases counts databases, not (database, replica) rows.
func agDistinctDatabases(dbs []agDatabaseMetrics) int {
	seen := map[string]bool{}
	for _, m := range dbs {
		seen[m.DB.DatabaseName] = true
	}
	return len(seen)
}
