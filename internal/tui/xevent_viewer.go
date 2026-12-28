package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/xevent"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/theme"
)

// xevent_viewer.go is SSMS's Extended Events viewer: Watch Live Data on a
// session, or View Target Data on one of its targets, as a grid of events over
// a details pane. This file is the panel's state, construction and layout; the
// toolbar is in xevent_viewer_toolbar.go, the reads in xevent_viewer_feed.go,
// the grid's rows and filter in xevent_viewer_rows.go, Grouping and Aggregation
// in xevent_viewer_group.go, Find and bookmarks in xevent_viewer_find.go,
// Export and saved display settings in xevent_viewer_export.go, drawing in
// xevent_viewer_draw.go and input in xevent_viewer_input.go. The event store is
// internal/xevent.
//
// Live data is polled from the session's event_file (or ring_buffer) target
// rather than streamed (docs/decisions.md § Extended Events).

// XEventViewer is one Extended Events viewer panel.
//
// It reads on a connection of its own (db.RoleXEventProfiler), opened and
// closed with the panel: a live feed polls every second and a first read of a
// big event_file set runs for seconds, neither of which may queue ahead of
// Object Explorer on the host connection.
type XEventViewer struct {
	*containers.GridDetailView
	// frame places the optional application-owned Profiler header above the
	// shared viewer shell.
	frame *layout.TitleFrame

	app *App
	// host is the Object Explorer connection the panel was opened from: the
	// server it reads, the connection a query window it opens attaches to,
	// and what reuse-if-open compares.
	host *db.ServerConn
	// conn is the panel's own connection, nil until it has connected and
	// after Close.
	conn *db.ServerConn

	session string
	// scope is where the session lives: the server, or an Azure SQL
	// Database's database (xeScope).
	scope xeScope
	// target is the target View Target Data reads (event_file, ring_buffer);
	// empty for Watch Live Data, which picks one itself.
	target string
	live   bool
	// files is the pattern of a Merge Extended Event Files viewer, which reads
	// those files and no session (session is empty); see xevent_merge.go.
	files string
	// deadlocks marks the viewer on system_health's deadlocks alone, and
	// databaseNames names the databases their reports give only by id; see
	// xevent_deadlocks.go.
	deadlocks     bool
	databaseNames map[int]string
	// profiler marks a viewer the XEvent Profiler opened: closing it offers
	// to stop the session, which the Profiler started (D2).
	profiler bool

	store *xevent.Store
	// filter is the client-side filter in force, nil for none.
	filter *xevent.Filter
	// hiddenCols is the Choose Columns state: column keys (xeColumnKey) not shown.
	hiddenCols map[string]bool
	// columns are the grid's columns right now (the store's minus hiddenCols) and
	// shown the events the grid is built from, oldest first: the store's events
	// that pass the filter. The grid reads both through xeRowSource, so appending to
	// shown grows the grid without rebuilding it.
	columns []xevent.Column
	shown   []*xevent.Event

	// groupBy are the Grouping columns, outermost first, and aggs the Aggregation
	// shown on each group row. hierarchy owns visible rows and expansion over
	// those domain groups. See xevent_viewer_group.go.
	groupBy   []xevent.Column
	aggs      []xevent.Aggregate
	groups    []*xevent.Group
	hierarchy controls.HierarchyProjection[xeAnchor, xeDisplayRow]
	groupRows controls.GridGroupBinding

	// bookmarks are the bookmarked events' IDs; find the text Find last
	// looked for. See xevent_viewer_find.go.
	bookmarks map[uint64]bool
	find      string

	toolIDs []xeTool // what each of tools.Cells is; the cells differ by mode

	feed xeFeedState
}

// NewXEventViewer makes the panel. live picks Watch Live Data; otherwise it
// is View Target Data on target. Nothing is read until connectXEventViewer
// has opened the panel's connection.
func NewXEventViewer(app *App, host *db.ServerConn, session, target string, live bool) *XEventViewer {
	v := new(XEventViewer{
		GridDetailView: newViewerPanel(app, "─── Event details ─── "+layout.ResizeHint, 0.65),
		app:            app,
		host:           host,
		session:        session,
		target:         target,
		live:           live,
		store:          xevent.NewStore(config.ClampXEventStoreCapacity(app.cfg.XEventStoreCapacity)),
		hiddenCols:     loadXEHiddenColumns(app, session),
		bookmarks:      map[uint64]bool{},
	})
	v.hierarchy.Key = xeDisplayKey
	v.hierarchy.Children = xeDisplayChildren
	v.groupRows = controls.GridGroupBinding{
		Grid: v.Grid,
		State: func(row int) (int, bool, bool) {
			group, ok := v.groupAt(row)
			if !ok {
				return 0, false, false
			}
			return group.Level, v.hierarchy.Expanded(xeAnchor{group: group.Key}), true
		},
		Expand: func(row int, expanded bool) {
			if group, ok := v.groupAt(row); ok {
				v.setExpanded(group, expanded)
			}
		},
	}
	v.OnGridPress = v.groupRows.Press
	v.Details.Empty = "No event selected"
	v.Details.Key = func() any {
		if event, ok := v.selectedEvent(); ok {
			return event
		}
		return nil
	}
	v.Details.Lines = func(width int) []string {
		event, _ := v.selectedEvent()
		return v.detailLines(event, width)
	}
	v.Details.Style = func(line string) tcell.Style {
		style := theme.StyleContent()
		if line == xeFieldsHeading || line == xeActionsHeading || line == xeDeadlockHeading {
			return style.Foreground(theme.Active().TextDim)
		}
		return style
	}
	v.feed.autoScroll = live
	v.Grid.OnShowValue = v.showValue
	v.Grid.OnMenuItems = v.cellMenuItems
	v.frame = layout.NewTitleFrame(xeBody{v})
	v.frame.SetTitleRow(false)
	v.buildTools()
	v.rebuildRows()
	return v
}

// Title returns the Profiler template, or the session and its viewer mode.
func (v *XEventViewer) Title() string {
	if v.profiler {
		for _, kind := range xeProfilerKinds {
			if v.session == kind.session {
				return "XEvent(" + kind.label + ")"
			}
		}
	}
	if v.files != "" {
		return "Merged: " + v.files
	}
	if v.deadlocks {
		return "Deadlocks"
	}
	session := v.session
	if v.scope.db != "" {
		session = v.scope.db + "." + session
	}
	if v.live {
		return session + ": Live Data"
	}
	return session + ": " + v.target
}

// SetActive marks this panel focused (Activatable interface).
func (v *XEventViewer) SetActive(on bool) {
	v.Focus(on)
}

// Close retires the feed and closes the panel's connection. Called from
// App.closePanelAt.
func (v *XEventViewer) Close() {
	v.CancelMouseDrag()
	v.stopFeed()
	v.feed.run.Abandon()
	if v.conn != nil {
		v.conn.Close()
		v.conn = nil
	}
}

// setProfiler marks a viewer the XEvent Profiler opened and shows or hides its
// connection header at once.
func (v *XEventViewer) setProfiler(on bool) {
	v.profiler = on
	v.frame.SetTitleRow(on)
}

// SetBounds places the optional Profiler header above the shared viewer shell.
func (v *XEventViewer) SetBounds(x, y, w, h int) { v.frame.SetBounds(x, y, w, h) }

// xeBody is the shared viewer shell below the optional Profiler header.
type xeBody struct{ v *XEventViewer }

func (b xeBody) SetBounds(x, y, w, h int)   { b.v.GridDetailView.SetBounds(x, y, w, h) }
func (b xeBody) Draw(s tcell.Screen)        { b.v.GridDetailView.DrawContent(s) }
func (b xeBody) DrawOverlay(s tcell.Screen) { b.v.GridDetailView.DrawOverlay(s) }
