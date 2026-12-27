package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v3"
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

// SetBounds delegates the content-sized sections and child placement.
func (d *AGDashboard) SetBounds(x, y, w, h int) {
	d.initRegions()
	d.regions.SetBounds(x, y, w, h)
	d.rect = d.regions.Bounds()
}

func (d *AGDashboard) Draw(s tcell.Screen) {
	d.DrawContent(s)
	d.DrawOverlay(s)
}

func (d *AGDashboard) DrawContent(s tcell.Screen) {
	core.FillRect(s, d.rect, ' ', theme.StylePanel())
	d.regions.DrawContent(s)
}

func (d *AGDashboard) DrawOverlay(s tcell.Screen) {
	// Overlays after every grid so a "Show Value" popup isn't painted over by
	// the next section bar.
	d.regions.DrawOverlay(s)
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
	if d.snap.ok() && d.snap.group.IsDistributed {
		return "Distributed group: its primary and replicas are availability groups. Read from this instance."
	}
	if d.snap.followed {
		return "Read from the primary replica " + d.snap.group.PrimaryReplicaServerName +
			" — send and redo queues for a secondary's databases are only reported there."
	}
	return ""
}

func (d *AGDashboard) drawHint(s tcell.Screen, r core.Rect) {
	if r.H <= 0 || r.W <= 2 {
		return
	}
	resume := "P Pause"
	if d.paused.Load() {
		resume = "P Resume"
	}
	items := []string{"F5 Refresh", resume, "+/- Rate", "Tab Switch grid", "Ctrl+C Copy"}
	if d.allGroups() {
		items = append([]string{"Enter Open group"}, items...)
	}
	style := theme.StyleMenuBar()
	bar := controls.HeaderBar{Left: strings.Join(items, "   "), Style: style,
		LeftStyle: style.Foreground(theme.Active().TextDim)}
	bar.SetBounds(r.X, r.Y, r.W, r.H)
	bar.Draw(s)
}

// agDistinctDatabases counts databases, not (database, replica) rows.
func agDistinctDatabases(dbs []agDatabaseMetrics) int {
	seen := map[string]bool{}
	for _, m := range dbs {
		seen[m.DB.DatabaseName] = true
	}
	return len(seen)
}
