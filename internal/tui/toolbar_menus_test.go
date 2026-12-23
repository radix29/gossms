package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

// Toolbar popups (P05): what an open More menu does when the row changes
// under it, which toolbar gates the keys follow, and where a menu for a tool
// off the row opens. The W7 tests cover a click on a cell whose command or
// target changed after the frame that drew it.

// p05MenuOrigin draws the app's open context menu and returns its top-left
// border cell.
func p05MenuOrigin(t *testing.T, a *App) (x, y int) {
	t.Helper()
	if !a.contextMenu.OverlayActive() {
		t.Fatal("no menu is open")
	}
	s := tuikittest.NewScreen(300, 100)
	a.contextMenu.DrawOverlay(s)
	x, y, ok := s.Find("┌")
	if !ok {
		t.Fatal("the open menu drew no border")
	}
	return x, y
}

func p05ItemLabels(a *App) []string {
	var labels []string
	for _, it := range a.contextMenu.Items() {
		labels = append(labels, it.Label)
	}
	return labels
}

// p05MenuItem is the open context menu's item whose label contains label.
func p05MenuItem(t *testing.T, a *App, label string) controls.MenuItem {
	t.Helper()
	for _, it := range a.contextMenu.Items() {
		if strings.Contains(it.Label, label) {
			return it
		}
	}
	t.Fatalf("the open menu has no %q item; it holds %q", label, p05ItemLabels(a))
	return controls.MenuItem{}
}

// TestP05StoppedFeedDisablesOpenMorePause (D1). More is open with Pause folded
// into it; the collector stops and Retry takes Pause's slot. The open menu's
// Pause must be refused rather than pause a feed that no longer collects.
func TestP05StoppedFeedDisablesOpenMorePause(t *testing.T) {
	am := hostedActivityMonitor(t)
	a := am.app
	am.setTab(amTabHistory)
	if !am.tab.canvasTab() || am.tab.fabricTab() {
		t.Fatalf("tab %d is not a non-Fabric dashboard", am.tab)
	}
	f := &am.act
	c := activity.NewCollector(nil, nil, nil)
	f.runner, f.started, f.collecting, f.paused = c, true, true, false

	folded := false
	for w := 20; w <= 100 && !folded; w++ {
		am.SetBounds(0, 0, w, 30)
		am.buildTools()
		pause := amToolLabelled(am, "Pause")
		folded = pause != nil && pause.Rect.IsZero() && !am.tools.More.Rect.IsZero()
	}
	if !folded {
		t.Fatal("no width folds Pause into a visible More")
	}
	more := am.tools.More.Rect
	am.HandleMouse(tcell.NewEventMouse(more.X+1, more.Y, tcell.Button1, 0))
	am.HandleMouse(tcell.NewEventMouse(more.X+1, more.Y, tcell.ButtonNone, 0))
	if !a.contextMenu.OverlayActive() {
		t.Fatal("a click on More opened no menu")
	}
	if it := p05MenuItem(t, a, "Pause"); it.Enabled != nil && !it.Enabled() {
		t.Fatal("Pause is withheld while the collector runs")
	}

	am.feedStopped(f, c)
	if !a.contextMenu.OverlayActive() {
		t.Fatal("the collector stopping closed the open menu, so this proves nothing")
	}
	if amToolLabelled(am, "Retry") == nil || amToolLabelled(am, "Pause") != nil {
		t.Fatal("the stopped collector's toolbar does not offer Retry in Pause's place")
	}
	it := p05MenuItem(t, a, "Pause")
	if it.Enabled == nil || it.Enabled() {
		t.Error("the open menu still offers Pause for a stopped collector")
	}
	it.Action()
	if f.paused {
		t.Error("the open menu's Pause paused a stopped collector")
	}

	// The reverse (C10 G05): Retry is folded at the same width, and the
	// collector runs again before the open menu's Retry is used.
	am.tools.OverflowMenu(a.contextMenu, am.toolRect)
	retry := p05MenuItem(t, a, "Retry")
	f.collecting, f.status = true, ""
	am.buildTools()
	if amToolLabelled(am, "Pause") == nil {
		t.Fatal("the running collector's toolbar does not offer Pause in Retry's place")
	}
	retry.Action()
	if retry.Enabled == nil || retry.Enabled() || f.paused {
		t.Errorf("the open menu's Retry is offered or paused the feed (paused %v)", f.paused)
	}
}

// TestP05OpenMoreUpdatesRecycleRefusal (D2). More opens while a read is out,
// so Recycle is grey for that alone and names no right. The read ends with
// More still open: Recycle stays grey, now because the login is outside
// sysadmin, and the same open menu says so when drawn again.
func TestP05OpenMoreUpdatesRecycleRefusal(t *testing.T) {
	a := newTestApp()
	sc := serverRoleConn(t, []string{"CONTROL SERVER"}, nil, nil, []string{"sysadmin"})
	a.connections = append(a.connections, sc)
	lv := newTestLogViewer()
	lv.app, lv.conn = a, sc
	lv.SetBounds(0, 0, 60, 40)
	lv.refreshToolLabels()
	lv.LayoutTools()
	if !lv.Tools.Cells[logToolRecycle].Rect.IsZero() || lv.Tools.More.Rect.IsZero() {
		t.Fatal("Recycle is not folded into a visible More at 60 columns, so this proves nothing")
	}
	recycleRow := func() string {
		s := tuikittest.NewScreen(120, 40)
		a.contextMenu.DrawOverlay(s)
		if y := s.RowOf("Recycle"); y >= 0 {
			return s.Row(y)
		}
		t.Fatalf("the open More menu draws no Recycle row; open %v holds %q", a.contextMenu.OverlayActive(), p05ItemLabels(a))
		return ""
	}

	lv.busy = true
	lv.Tools.OverflowMenu(a.contextMenu, lv.Bounds())
	if row := recycleRow(); strings.Contains(row, "sysadmin") {
		t.Fatalf("while busy Recycle reads %q, want no right named", row)
	}

	lv.busy = false
	if it := p05MenuItem(t, a, "Recycle"); it.Enabled == nil || it.Enabled() {
		t.Fatal("Recycle is offered to a login outside sysadmin")
	}
	if row := recycleRow(); !strings.Contains(row, "sysadmin") {
		t.Errorf("after the read the same More menu draws Recycle as %q, want the sysadmin refusal", row)
	}
}

// TestP05XEventMenuForMissingToolOpensAtFallback (basic C1 fix 2): a menu or checklist
// whose cell is not on the row opens at the panel's fallback, not under More.
func TestP05XEventMenuForMissingToolOpensAtFallback(t *testing.T) {
	for _, c := range []struct {
		id   xeTool
		show func(*XEventViewer)
	}{
		{xeToolExport, (*XEventViewer).showExportMenu},
		{xeToolColumns, (*XEventViewer).showColumnsMenu},
	} {
		v := NewXEventViewer(newTestApp(), nil, "s", "", true)
		i := v.toolIndex(c.id)
		v.toolIDs = slices.Delete(v.toolIDs, i, i+1)
		v.Tools.Cells = slices.Delete(v.Tools.Cells, i, i+1)
		v.SetBounds(3, 2, 40, 30)
		if v.Tools.More.Rect.IsZero() {
			t.Fatal("no More at 40 columns, so this proves nothing")
		}
		c.show(v)
		x, y := p05MenuOrigin(t, v.app)
		if b := v.Bounds(); x != b.X || y != b.Y+1 {
			t.Errorf("tool %d off the row: menu at (%d,%d), want the fallback (%d,%d)", c.id, x, y, b.X, b.Y+1)
		}
		v.app.contextMenu.Hide()
	}
}

// TestP05ActivityKeysFollowTheToolbar (C4-1, C10 G02/G04): a stopped
// collector's toolbar offers only Retry, so p, + and - do nothing; a running
// one's pause and slow it. A paused Fabric feed that stopped keeps its rate
// choice, so + still changes the rate.
func TestP05ActivityKeysFollowTheToolbar(t *testing.T) {
	am := hostedActivityMonitor(t)
	am.setTab(amTabHistory)
	f := &am.act
	c := activity.NewCollector(nil, nil, nil)
	f.runner, f.started, f.collecting, f.paused, f.rateIdx = c, true, true, false, 1
	if len(f.rates) < 3 {
		t.Fatal("the feed has no faster and slower rate, so this proves nothing")
	}
	am.SetBounds(0, 0, 120, 30)
	am.buildTools()

	am.feedStopped(f, c)
	if amToolLabelled(am, "Retry") == nil {
		t.Fatal("the stopped collector's toolbar does not offer Retry")
	}
	am.handleRune('p')
	am.handleRune('+')
	am.handleRune('-')
	if f.paused || f.rateIdx != 1 {
		t.Errorf("stopped: p, + and - left paused %v, rate %d; want neither changed", f.paused, f.rateIdx)
	}

	f.collecting, f.status = true, ""
	am.buildTools()
	am.handleRune('p')
	am.handleRune('-')
	if !f.paused || f.rateIdx != 2 {
		t.Errorf("running: p and - left paused %v, rate %d; want paused at rate 2", f.paused, f.rateIdx)
	}

	fm := newFabricActivityMonitor(t)
	ff := fm.feed()
	ff.started, ff.collecting, ff.paused, ff.rateIdx = true, false, true, 1
	fm.buildTools()
	fm.handleRune('+')
	if ff.rateIdx != 0 {
		t.Errorf("stopped, paused Fabric feed: + left rate %d, want 0", ff.rateIdx)
	}
}

// TestP05XEventOpenMoreStaleFeedItemIsInert (C2-3): More is open with Stop
// Data Feed folded into it; the feed ends on its own, so the cell now offers
// Start. The open menu's Stop must not start the feed again.
func TestP05XEventOpenMoreStaleFeedItemIsInert(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t)
	v := NewXEventViewer(a, sc, "s", "", true)
	v.conn = sc
	task, _ := a.tasks.Start(context.Background(), "watch")
	_, seq := v.feed.run.Begin(context.Background())
	v.feed.task, v.feed.running = task, true
	v.refreshToolLabels()
	feed := v.toolIndex(xeToolFeed)
	folded := false
	for w := 4; w <= 200 && !folded; w++ {
		v.SetBounds(0, 0, w, 30)
		folded = v.Tools.Cells[feed].Rect.IsZero() && !v.Tools.More.Rect.IsZero()
	}
	if !folded {
		t.Fatal("no width folds the feed cell into a visible More")
	}
	v.Tools.OverflowMenu(a.contextMenu, v.Bounds())
	stop := p05MenuItem(t, a, "Stop Data Feed")
	if stop.Enabled != nil && !stop.Enabled() {
		t.Fatal("Stop Data Feed is withheld while the feed runs, so this proves nothing")
	}

	// C10 G10/G11: the feed pauses, so the cell now offers Resume.
	pause := p05MenuItem(t, a, "Pause")
	v.togglePause()
	pause.Action()
	if pause.Enabled == nil || pause.Enabled() || !v.feed.paused {
		t.Errorf("the open menu's stale Pause is offered or resumed the feed (paused %v)", v.feed.paused)
	}
	v.togglePause()

	v.feedEnded(seq, task, nil)
	if v.feed.running {
		t.Fatal("the feed did not end")
	}
	if stop.Enabled == nil || stop.Enabled() {
		t.Error("the open menu still offers Stop Data Feed for an ended feed")
	}
	stop.Action()
	if v.feed.running {
		v.stopFeed()
		t.Error("the open menu's stale Stop Data Feed started the feed")
	}
}

// Object Explorer's right-click menu is a context menu (SSMS 2012 draws it as
// a flat WinForms menu), not a menu-bar pull-down: it must draw in the
// ContextMenu roles, which Classic gives their own colours.
func TestExplorerRightClickMenuDrawsAsAContextMenu(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	theme.SetPalette(theme.Classic)
	a := newTestApp()
	a.showContextMenu(opNode(NodeServer, "", "srv", ""), 2, 2)
	s := tuikittest.NewScreen(120, 60)
	a.contextMenu.DrawOverlay(s)
	if got := s.StyleAt(2, 2); got != theme.StyleContextMenuBorder() {
		t.Errorf("menu frame = %v, want the context-menu frame %v", got, theme.StyleContextMenuBorder())
	}
}

// drawTools paints panel's current state, as the frame before a click would.
func drawTools(panel interface{ Draw(tcell.Screen) }) {
	panel.Draw(tuikittest.NewScreen(200, 60))
}

// W7: the feed ends after the frame that drew Stop Data Feed and before the
// click on it. The click must not start the feed again.
func TestXEventStalePaintedStopDoesNotStartTheFeed(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t)
	v := NewXEventViewer(a, sc, "s", "", true)
	v.conn = sc
	task, _ := a.tasks.Start(context.Background(), "watch")
	_, seq := v.feed.run.Begin(context.Background())
	v.feed.task, v.feed.running = task, true
	v.SetBounds(0, 0, 200, 40)
	drawTools(v)
	r := v.Tools.Cells[v.toolIndex(xeToolFeed)].Rect
	if r.IsZero() {
		t.Fatal("Stop Data Feed is not on the row, so this proves nothing")
	}

	v.feedEnded(seq, task, nil)
	v.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.Button1, 0))
	if v.feed.running {
		v.stopFeed()
		t.Error("the click on the painted Stop Data Feed started the feed")
	}
}

// W7: the log family changes under an open More menu and under a painted
// Recycle cell. Neither may act on the new family's log.
func TestLogViewerStaleRecycleIsInertAfterAFamilySwitch(t *testing.T) {
	lv := newTestLogViewer()
	ran := 0
	lv.Tools.Cells[logToolRecycle].Action = func() { ran++ }
	lv.logType = gosmo.ErrorLogSQLServer
	lv.SetBounds(0, 0, 200, 40)
	drawTools(lv)
	r := lv.Tools.Cells[logToolRecycle].Rect
	if r.IsZero() {
		t.Fatal("Recycle is not on the row, so this proves nothing")
	}
	press := func() {
		lv.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.Button1, 0))
		lv.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.ButtonNone, 0))
	}
	lv.logType = gosmo.ErrorLogDatabaseMail
	if press(); ran != 0 {
		t.Error("the click on the painted Recycle acted on the Database Mail log")
	}
	lv.logType = gosmo.ErrorLogSQLServer
	if press(); ran != 1 {
		t.Fatalf("a click on the current Recycle ran %d times, want 1", ran)
	}

	lv.SetBounds(0, 0, 60, 40)
	lv.refreshToolLabels()
	lv.LayoutTools()
	lv.Tools.OverflowMenu(lv.app.contextMenu, lv.Bounds())
	item := p05MenuItem(t, lv.app, "Recycle")
	lv.logType = gosmo.ErrorLogDatabaseMail
	if item.Action(); ran != 1 || item.Enabled() {
		t.Errorf("the open Recycle item ran (%d) or is offered for the Database Mail log", ran)
	}
}

// W7: a report read finishes and moves the cursor to another query, under an
// open More menu and under a painted Track Query cell. Neither may pin the
// query the user did not see.
func TestQueryStoreStaleTrackDoesNotPinAnotherQuery(t *testing.T) {
	tq := useTempTracked(t)
	p, a, _ := newQSPanel(t, "Top Resource Consuming Queries",
		qsOptionsResponse("READ_WRITE", "READ_WRITE"),
		qsPlansResponse(),
		qsReportResponse(
			qsStatRow(11, "dbo.p", "SELECT 1", 2500, 1234, 0, 1),
			qsStatRow(12, "dbo.q", "SELECT 2", 900, 40, 0, 2)))
	p.Load()
	drainUntil(t, a, func() bool { return !p.busy }, "the report to load")
	pinned := func() bool {
		return tq.IsTracked(p.conn.Opts.Server, "appdb", 11) || tq.IsTracked(p.conn.Opts.Server, "appdb", 12)
	}
	// What a finished report does to the row under the cursor.
	swap := func() { p.res.rows[0], p.res.rows[1] = p.res.rows[1], p.res.rows[0] }

	p.SetBounds(0, 0, 200, 40)
	drawTools(p)
	r := p.acts.Cells[qsActTrack].Rect
	if r.IsZero() || p.selectedQueryID() != 11 {
		t.Fatalf("Track Query at %+v over query %d; want it on the row over 11", r, p.selectedQueryID())
	}
	swap()
	p.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.Button1, 0))
	p.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.ButtonNone, 0))
	if pinned() {
		t.Error("the click on Track Query painted for query 11 pinned another")
	}
	swap()

	p.SetBounds(0, 0, 92, 40)
	drawTools(p)
	if p.acts.More.Rect.IsZero() || !p.acts.Cells[qsActTrack].Rect.IsZero() {
		t.Fatal("Track Query is not behind More at 92 columns")
	}
	p.acts.OverflowMenu(a.contextMenu, p.rect)
	item := p05MenuItem(t, a, "Track Query")
	swap()
	if item.Action(); pinned() || item.Enabled() {
		t.Errorf("the open Track Query item pinned another query (%v) or is still offered", pinned())
	}
	swap()
	if item.Action(); !tq.IsTracked(p.conn.Opts.Server, "appdb", 11) {
		t.Error("the open Track Query item did not pin its own query")
	}
}

// The plan actions' names follow the plan, its forced state and the mark.
func TestQueryStoreActionIDsNameTheirTarget(t *testing.T) {
	useTempTracked(t)
	p, a, _ := newQSPanel(t, "Top Resource Consuming Queries",
		qsOptionsResponse("READ_WRITE", "READ_WRITE"), qsPlansResponse(),
		qsReportResponse(qsStatRow(11, "dbo.p", "SELECT 1", 2500, 1234, 0, 1)))
	p.Load()
	drainUntil(t, a, func() bool { return !p.busy }, "the report to load")
	p.plans = []*gosmo.QSPlan{{QueryID: 11, PlanID: 41}}
	resetGrid(p.plansGrid, qsPlanColumns, qsPlanRows(p.plans, gosmo.QueryStoreReportOptions{}), 0)
	ids := func() (out [qsActPlot + 1]string) {
		for i := qsActForce; i <= qsActPlot; i++ {
			out[i] = p.actID(i)
		}
		return out
	}
	changed := func(what string, change func(), want ...int) {
		before := ids()
		change()
		for i, id := range ids() {
			if got := id != before[i]; got != slices.Contains(want, i) {
				t.Errorf("%s: cell %d ID %q -> %q", what, i, before[i], id)
			}
		}
	}
	changed("another plan", func() { p.plans[0] = &gosmo.QSPlan{QueryID: 11, PlanID: 42} },
		qsActForce, qsActUnforce, qsActShowPlan, qsActScript, qsActCompare)
	changed("forced", func() { p.plans[0].IsForced = true }, qsActScript)
	changed("marked", func() { p.cmpPlanID = 41 }, qsActCompare)
	changed("series mode", func() { p.seriesMode = true }, qsActPlot)
}

// W8: F5 runs Activity Monitor's Refresh on every kind of tab, through the
// cell's gate, and is claimed even when refused so it never reaches the app's
// Execute.
func TestActivityMonitorF5RunsTheRefreshCell(t *testing.T) {
	native := hostedActivityMonitor(t)
	native.SetBounds(0, 0, 120, 30)
	for name, tc := range map[string]struct {
		am  *ActivityMonitor
		tab amTab
	}{
		"History":  {native, amTabHistory},
		"Sessions": {native, amTabSessions},
		"Block":    {native, amTabBlock},
		"Fabric":   {newFabricActivityMonitor(t), amTabFabricPools},
	} {
		t.Run(name, func(t *testing.T) {
			am, ran := tc.am, 0
			am.setTab(tc.tab)
			cell := &am.refreshTools.Cells[0]
			run := cell.Action
			defer func() { cell.Action = run }()
			cell.Action = func() { ran++ }
			cell.Disabled = false
			if !amKey(am, tcell.KeyF5) || ran != 1 {
				t.Fatalf("F5 ran Refresh %d times, want 1", ran)
			}
			cell.Disabled = true
			if !amKey(am, tcell.KeyF5) || ran != 1 {
				t.Errorf("F5 on a greyed Refresh ran it (%d) or was not claimed", ran)
			}
		})
	}
}

// W8: an open cell menu owns F5; the refresh under it would close it.
func TestActivityMonitorF5LeavesAnOpenGridMenuAlone(t *testing.T) {
	am := hostedProcMonitor(t, amTabSessions)
	pt := am.procTab()
	pt.applyResult(procResult())
	amRender(am, 100, 30)
	am.group.FocusContent(true)
	pt.grid.HandleKey(tcell.NewEventKey(tcell.KeyF10, "", tcell.ModShift))
	if !am.OverlayActive() {
		t.Fatal("Shift+F10 opened no cell menu, so this proves nothing")
	}
	ran := 0
	am.refreshTools.Cells[0].Action, am.refreshTools.Cells[0].Disabled = func() { ran++ }, false
	amKey(am, tcell.KeyF5)
	if ran != 0 {
		t.Error("F5 refreshed under an open cell menu")
	}
}

// W8: the Sessions switches' letters and Pool Activity's V run their toolbar
// cell, so a cell the toolbar withholds withholds its key.
func TestActivityMonitorKeysAreWithheldWithTheirCells(t *testing.T) {
	am := hostedProcMonitor(t, amTabSessions)
	pt := am.procTab()
	am.buildTools()
	for i, o := range pt.proc.Options {
		cell := amToolLabelled(am, pt.optionLabel(i))
		if cell == nil {
			t.Fatalf("no cell for %q", o.Label)
		}
		cell.Disabled = true
		if !amRune(am, o.Key) || pt.on[i] {
			t.Errorf("%q switched on (%v) past its greyed cell, or was not claimed", o.Key, pt.on[i])
		}
	}

	fm := newFabricActivityMonitor(t)
	fm.setTab(amTabFabricPools)
	amRender(fm, 110, 30)
	picker := &fm.fabric.PoolPicker
	if len(picker.Row.Cells) != 1 {
		t.Fatalf("the pool picker has %d cells, want 1", len(picker.Row.Cells))
	}
	picker.Row.Cells[0].Gate = func() (bool, string) { return false, "withheld" }
	if !amRune(fm, 'v') || fm.app.contextMenu.OverlayActive() {
		t.Error("V opened the pool menu past its greyed cell, or was not claimed")
	}
	if got := fm.app.statusText; !strings.Contains(got, "withheld") {
		t.Errorf("status = %q, want the cell's reason", got)
	}
}
