package tui

import (
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/xevent"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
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
	viewerPanel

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
	// shown on each group row; groups are shown grouped, and display the grid's
	// rows while grouped (group rows and the events of expanded groups), nil
	// otherwise. expanded holds the Keys of the expanded groups. See
	// xevent_viewer_group.go.
	groupBy  []xevent.Column
	aggs     []xevent.Aggregate
	groups   []*xevent.Group
	display  []xeDisplayRow
	expanded map[string]bool

	// bookmarks are the bookmarked events' IDs; find the text Find last
	// looked for. See xevent_viewer_find.go.
	bookmarks map[uint64]bool
	find      string

	toolIDs []xeTool // what each of tools.Cells is; the cells differ by mode

	detailCache      []string
	detailCacheEvent *xevent.Event
	detailCacheWidth int

	feed xeFeedState

	dragZone core.Gesture[xeDragZone]
}

// xeDragZone names the sub-region owning the mouse gesture in progress — see
// QueryPanel.dragZone.
type xeDragZone int

const (
	xZoneSplitter xeDragZone = iota
	xZoneGrid
	xZoneToolbar
	xZoneUnclaimed
)

// NewXEventViewer makes the panel. live picks Watch Live Data; otherwise it
// is View Target Data on target. Nothing is read until connectXEventViewer
// has opened the panel's connection.
func NewXEventViewer(app *App, host *db.ServerConn, session, target string, live bool) *XEventViewer {
	v := new(XEventViewer{
		viewerPanel: newViewerPanel(app, "─── Event details ─── "+layout.ResizeHint, 0.65),
		app:         app,
		host:        host,
		session:     session,
		target:      target,
		live:        live,
		store:       xevent.NewStore(config.ClampXEventStoreCapacity(app.cfg.XEventStoreCapacity)),
		hiddenCols:  loadXEHiddenColumns(app, session),
		expanded:    map[string]bool{},
		bookmarks:   map[uint64]bool{},
	})
	v.feed.autoScroll = live
	v.grid.OnSelectRow = func(int) { v.detail.Scroll = 0 }
	v.grid.OnShowValue = v.showValue
	v.grid.OnMenuItems = v.cellMenuItems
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
	v.active = on
	v.grid.Focus(on)
	v.splitter.Focus(on)
}

// Close stops the feed and closes the panel's connection. Called from
// App.closePanelAt.
func (v *XEventViewer) Close() {
	v.stopFeed()
	if v.conn != nil {
		v.conn.Close()
		v.conn = nil
	}
}

// SetBounds places the optional Profiler header above the shared viewer shell.
func (v *XEventViewer) SetBounds(x, y, w, h int) {
	if v.profiler {
		v.setShellBounds(x, y+1, w, max(0, h-1))
		v.rect = core.Rect{X: x, Y: y, W: w, H: h}
	} else {
		v.setShellBounds(x, y, w, h)
	}
	v.layoutTools()
}

// layoutTools places the toolbar cells, folding whatever doesn't fit into
// "More ▾".
func (v *XEventViewer) layoutTools() {
	v.tools.Layout(v.toolRect, "")
}
