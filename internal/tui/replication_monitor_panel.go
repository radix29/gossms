package tui

import (
	"strings"
	"time"

	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
)

// replication_monitor_panel.go is SSMS's Replication Monitor as one panel per
// server: the publications the instance distributes, the selected one's
// subscriptions and agents, the selected agent's sessions, and the selected
// session's actions with the error detail behind any that failed: four grids
// stacked, refreshed on a timer. Read-only, like the rest of replication
// (docs/decisions.md § Replication): nothing here starts, stops or reinitializes
// an agent.
//
// This file is state, construction and layout; reads and the refresh timer are in
// replication_monitor_panel_load.go, the toolbar and drawing in _draw.go, input in
// _input.go.
//
// It monitors the distribution databases on the instance it is opened on. A
// publisher whose distributor is elsewhere is monitored there, which the panel
// says instead of showing an empty grid.

// rmReadTimeout bounds one read. The monitor procedures refresh
// MSreplication_monitordata when it is stale, which on a busy distributor is not
// instant.
const rmReadTimeout = 60 * time.Second

// rmRate is one entry of the Auto refresh selector; 0 is off.
type rmRate struct {
	label string
	every time.Duration
}

// rmRates are the refresh intervals offered, Off first.
var rmRates = []rmRate{
	{"Off", 0},
	{"5 s", 5 * time.Second},
	{"10 s", 10 * time.Second},
	{"30 s", 30 * time.Second},
	{"1 min", time.Minute},
}

// rmDefaultRateIdx is 10 s: often enough to watch an agent fail, and each tick
// is a handful of procedure calls on the distributor.
const rmDefaultRateIdx = 2

// rmWindow is one entry of the History selector: how far back the session
// list reads, 0 meaning every session history retention keeps.
type rmWindow struct {
	label string
	hours int
}

var rmWindows = []rmWindow{
	{"24 h", 24},
	{"2 d", 48},
	{"7 d", 7 * 24},
	{"All", 0},
}

// rmFocus names the grid with the keyboard, in Tab order.
type rmFocus int

const (
	rmFocusPubs rmFocus = iota
	rmFocusAgents
	rmFocusSessions
	rmFocusActions
	rmFocusCount
)

// rmDragZone names the sub-region owning a mouse gesture; see
// QueryPanel.dragZone.
type rmDragZone int

const (
	rmZoneSplit rmDragZone = iota
	rmZoneGrid
	rmZoneToolbar
	// rmZoneUnclaimed is a press nothing wanted; it still owns the gesture so the
	// repeats while the button is held land nowhere.
	rmZoneUnclaimed
)

// ReplicationMonitorPanel is one server's Replication Monitor.
//
// Reads run on the server's shared pool: each is a short procedure call, bounded
// by rmReadTimeout, and the timer never starts a refresh while one is out (busy).
type ReplicationMonitorPanel struct {
	app  *App
	conn *db.ServerConn

	rect   core.Rect
	active bool

	rateIdx    int
	windowIdx  int
	errorsOnly bool

	// snap is the last publication/subscription/agent read; rows are the publication
	// grid's rows in its order, agentRows the agent grid's for the selected
	// publication, sessions and actions the two lower grids'.
	snap      rmSnapshot
	agentRows []rmAgentRow
	sessions  []rmSessionRow
	actions   []rmActionRow

	// updated is when snap was read, shown in the connection header.
	updated time.Time

	// want* are the selection the panel was asked to open on (a publication node's
	// Launch Replication Monitor), applied to the first read and then cleared.
	wantPubDB, wantPub string

	pubsGrid     *controls.DataGrid
	agentsGrid   *controls.DataGrid
	sessionsGrid *controls.DataGrid
	actionsGrid  *controls.DataGrid
	// Three stacked splitters: publications | the rest, agents | the rest,
	// sessions | actions.
	splits [3]*layout.Splitter

	tools        controls.ToolRow
	rateChoice   containers.ChoiceSelector[rmRate]
	windowChoice containers.ChoiceSelector[rmWindow]
	toolRect     core.Rect
	toolEnd      int
	refreshTools controls.ToolRow
	refreshRect  core.Rect

	focusGroup core.FocusGroup[rmFocus]

	// busy latches Refresh while a snapshot read is out; released by the callback the
	// read posts, so every launch goes through safegoRepair. The session and action
	// reads go through it too: their repair replaces the "Reading..." status a panic
	// would otherwise leave on the pane.
	busy bool
	// One latest per pane: a refresh supersedes the snapshot read it replaces, a
	// cursor move the session or action read it moved past, and none cancels another
	// pane's.
	snapRead    latest
	sessionRead latest
	actionRead  latest
	// ticker is the refresh timer's run; Abandon stops it.
	ticker latest

	dragZone  core.Gesture[rmDragZone]
	dragSplit int
	dragGrid  *controls.DataGrid
}

// showReplicationMonitorFor opens Replication Monitor on sc (the Tools menu and
// the Replication folder's Launch Replication Monitor). One panel per server:
// asking again raises it. pubDB and pub, when set, select that publication (a
// publication node's menu); on a panel already open they select it now.
func (a *App) showReplicationMonitorFor(sc *db.ServerConn, pubDB, pub string) {
	if !a.requireConn(sc) {
		return
	}
	idx := a.panels.FindIndex(func(p layout.Panel) bool {
		rm, ok := p.(*ReplicationMonitorPanel)
		return ok && rm.conn == sc
	})
	if idx < 0 {
		rm := NewReplicationMonitorPanel(a, sc)
		rm.wantPubDB, rm.wantPub = pubDB, pub
		idx = a.panels.AddPanel(rm)
		rm.Refresh()
		rm.startTicker()
	} else if pub != "" {
		a.panels.PanelAt(idx).(*ReplicationMonitorPanel).selectPublication(pubDB, pub)
	}
	a.panels.SetActiveIndex(idx)
	a.focusPanels()
}

// showReplicationMonitor is the Tools menu's entry: the active connection.
func (a *App) showReplicationMonitor() {
	if sc := a.connOrFirst(); sc != nil {
		a.showReplicationMonitorFor(sc, "", "")
	}
}

// NewReplicationMonitorPanel creates the panel for one server. Nothing is
// read until Refresh.
func NewReplicationMonitorPanel(app *App, sc *db.ServerConn) *ReplicationMonitorPanel {
	p := new(ReplicationMonitorPanel{
		app:          app,
		conn:         sc,
		rateIdx:      rmDefaultRateIdx,
		pubsGrid:     newQSGrid(app),
		agentsGrid:   newQSGrid(app),
		sessionsGrid: newQSGrid(app),
		actionsGrid:  newQSGrid(app),
	})
	p.splits[0] = layout.NewStackSplitter("─── Subscriptions and agents of the selected publication ───")
	p.splits[1] = layout.NewStackSplitter("─── Sessions of the selected agent ───")
	p.splits[2] = layout.NewStackSplitter("─── Actions of the selected session ───")
	p.splits[0].SetRatio(0.25)
	p.splits[1].SetRatio(0.35)
	p.splits[2].SetRatio(0.45)
	// Each grid's move rebuilds or re-reads only the grids below it, never itself:
	// SetData from inside a grid's own OnSelectRow undoes the move (the redrawGrid
	// rule).
	p.pubsGrid.OnSelectRow = func(int) { p.showAgents(false) }
	p.agentsGrid.OnSelectRow = func(int) { p.loadSessions(false) }
	p.sessionsGrid.OnSelectRow = func(int) { p.loadActions(false) }
	p.buildTools()
	p.setFocus(rmFocusPubs)
	return p
}

// Title returns the panel's tab title (Panel interface).
func (p *ReplicationMonitorPanel) Title() string {
	return "Replication Monitor"
}

// SetActive marks this panel focused (Activatable interface).
func (p *ReplicationMonitorPanel) SetActive(v bool) {
	if p.active && !v {
		p.rateChoice.Invalidate()
		p.windowChoice.Invalidate()
	}
	if !v {
		p.CancelMouseDrag()
	}
	p.active = v
	p.applyFocus()
	for _, s := range p.splits {
		s.Focus(v)
	}
}

// grids lists the four grids in Tab order — rmFocus indexes it.
func (p *ReplicationMonitorPanel) grids() [rmFocusCount]*controls.DataGrid {
	return [rmFocusCount]*controls.DataGrid{p.pubsGrid, p.agentsGrid, p.sessionsGrid, p.actionsGrid}
}

// applyFocus keeps the grids' focus flags in step so only one draws a cursor.
func (p *ReplicationMonitorPanel) applyFocus() {
	stops := make([]core.FocusStop[rmFocus], 0, rmFocusCount)
	for i, g := range p.grids() {
		stops = append(stops, core.FocusStop[rmFocus]{ID: rmFocus(i), Control: g})
	}
	p.focusGroup.SetStops(stops...)
	p.focusGroup.Focus(p.active)
}

func (p *ReplicationMonitorPanel) CancelMouseDrag() {
	p.dragZone.Cancel()
	for _, g := range p.grids() {
		g.CancelMouseDrag()
	}
	for _, s := range p.splits {
		s.CancelMouseDrag()
	}
}

func (p *ReplicationMonitorPanel) setFocus(f rmFocus) {
	p.applyFocus()
	p.focusGroup.Select(f)
}

func (p *ReplicationMonitorPanel) focusedGrid() *controls.DataGrid {
	return p.grids()[p.focusGroup.Selected()]
}

// Close stops the timer and every read (layout.Disposable).
func (p *ReplicationMonitorPanel) Close() {
	p.rateChoice.SetConfig(containers.ChoiceConfig[rmRate]{})
	p.windowChoice.SetConfig(containers.ChoiceConfig[rmWindow]{})
	p.ticker.Abandon()
	p.snapRead.Abandon()
	p.sessionRead.Abandon()
	p.actionRead.Abandon()
}

// SetBounds positions the panel: the connection header, toolbar, then the four grids either side
// of the three splitters.
func (p *ReplicationMonitorPanel) SetBounds(x, y, w, h int) {
	r := core.Rect{X: x, Y: y, W: w, H: h}
	if r != p.rect {
		p.CancelMouseDrag()
	}
	p.rect = r
	p.toolRect = core.Rect{}
	if h >= 2 {
		p.toolRect = core.Rect{X: x, Y: y + 1, W: w, H: 1}
	}
	p.layoutTools()
	p.splits[0].SetBounds(x, y+2, w, max(0, h-2))
	p.layoutChildren()
}

// layoutChildren gives each grid its share below the toolbar, on every resize and
// splitter drag.
func (p *ReplicationMonitorPanel) layoutChildren() {
	place := func(g *controls.DataGrid, r core.Rect) { g.SetBounds(r.X, r.Y, r.W, r.H) }
	place(p.pubsGrid, p.splits[0].FirstRect())
	for i := 1; i < len(p.splits); i++ {
		r := p.splits[i-1].SecondRect()
		p.splits[i].SetBounds(r.X, r.Y, r.W, r.H)
	}
	place(p.agentsGrid, p.splits[1].FirstRect())
	place(p.sessionsGrid, p.splits[2].FirstRect())
	place(p.actionsGrid, p.splits[2].SecondRect())
	p.applyFocus()
}

// rmKey folds a replication name for matching: replication stores one
// server's name in whatever case @@SERVERNAME had when each row was written.
func rmKey(parts ...string) string { return strings.ToUpper(strings.Join(parts, "\x00")) }
