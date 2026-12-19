package tui

import (
	"database/sql/driver"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/tuikittest"
)

func TestLivePlanPanelBodyBounds(t *testing.T) {
	a := newTestApp()
	p := newLivePlanPanel(a, nil, 57)
	p.planView.SetPlan(loadTestPlan(t))
	checkTitledBodyBounds(t, p, p.planView.Bounds)
}

func TestLivePlanPanelWakesOnVisibleContentOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestApp()
		p := newLivePlanPanel(a, nil, 57)
		s := tuikittest.NewScreen(100, 30)
		const age = liveBackgroundAfter + time.Second
		check := func(name string, draw func(), age time.Duration, fill bool, wantDraw bool, wantWake int) {
			t.Helper()
			start := time.Now().Add(-age).UnixNano()
			p.drawnAt.Store(start)
			if fill {
				p.wake <- struct{}{}
			}
			draw()
			wantTime := start
			if wantDraw {
				wantTime = time.Now().UnixNano()
			}
			if got, n := p.drawnAt.Load(), len(p.wake); got != wantTime || n != wantWake {
				t.Fatalf("%s: last draw=%d and %d wakes, want %d and %d", name, got, n, wantTime, wantWake)
			}
			if wantWake != 0 {
				<-p.wake
			}
		}
		p.SetBounds(2, 4, 80, 1)
		draw := func() { p.Draw(s) }
		check("recent", draw, time.Second, false, true, 0)
		check("at threshold", draw, liveBackgroundAfter, false, true, 0)
		check("title-only standalone", draw, age, false, true, 1)
		check("already pending", draw, age, true, true, 1)
		check("standalone overlay", func() { p.DrawOverlay(s) }, age, false, false, 0)

		a.panels.SetActiveIndex(a.panels.AddPanel(p))
		a.panels.SetBounds(2, 4, 80, 3)
		if r := p.planView.Bounds(); r.Y != 6 || r.H != 0 {
			t.Fatalf("manager fixture did not leave one title row and an empty body: %+v", r)
		}
		check("manager title-only content", func() { a.panels.DrawContent(s) }, age, false, true, 1)
		check("manager overlay", func() { a.panels.DrawOverlay(s) }, age, false, false, 0)
		a.panels.SetBounds(2, 4, 80, 2)
		check("manager has no content", func() { a.panels.Draw(s) }, age, false, false, 0)
	})
}

func TestAppReusesAndClosesTheLivePlanPoller(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const loginRead = "SELECT login_time FROM sys.dm_exec_sessions"
		const profileRead = "sys.dm_exec_query_profiles AS p"
		block := make(chan struct{})
		sc, fake := newGConn(t,
			fakeResponse{match: loginRead, rows: [][]driver.Value{{time.Now()}}, cols: 1},
			fakeResponse{match: profileRead, block: block})
		a, s := newStatusTestApp(t, 140, 30)
		a.openLivePlanPanel(sc, 57)
		lp, ok := a.panels.ActivePanel().(*LivePlanPanel)
		if !ok {
			t.Fatal("App did not host a LivePlanPanel")
		}
		t.Cleanup(lp.Close)
		synctest.Wait()
		time.Sleep(livePollTiming.first)
		synctest.Wait()
		readCtx, read := fake.ReadContext(profileRead)
		if !read || readCtx.Err() != nil {
			t.Fatal("fixture did not start a live poller with a pending read")
		}

		before := a.panels.Count()
		a.prevPanel()
		if a.panels.ActivePanel() == lp {
			t.Fatal("fixture did not leave the live plan tab")
		}
		a.openLivePlanPanel(sc, 57)
		synctest.Wait()
		if a.panels.ActivePanel() != lp || a.panels.Count() != before || len(fake.Reads(loginRead)) != 1 {
			t.Fatal("reopening the same session did not reactivate the existing panel and poller")
		}
		checkTitle := func(state string) {
			t.Helper()
			a.draw()
			if !strings.Contains(s.Row(2), lp.Title()+" · "+state) || strings.Contains(s.Row(1), state) {
				t.Fatalf("title state %q is missing from the frame or leaked into the tab:\n%s", state, s.Snapshot())
			}
		}
		checkTitle("waiting")
		firstToken := -1
		for token := range 100 {
			if lp.run.Current(token) {
				firstToken = token
			}
		}
		if firstToken < 0 {
			t.Fatal("the started poller holds no current token")
		}
		plan := loadTestPlan(t)
		lp.apply(firstToken, liveUpdate{plan: plan})
		checkTitle("running")
		lp.apply(firstToken, liveUpdate{idle: true})
		checkTitle("no query running")
		if lp.planView.Plan() != plan {
			t.Fatal("idle live panel lost its last plan")
		}

		a.closePanelByPointer(lp)
		synctest.Wait()
		if a.panelHosted(lp) || readCtx.Err() == nil || lp.run.Current(firstToken) {
			t.Fatal("App close did not unhost the panel, cancel its read and invalidate its token")
		}
		status := a.statusText
		lp.apply(firstToken, liveUpdate{plan: nil})
		lp.apply(firstToken, liveUpdate{note: "Late update"})
		if lp.planView.Plan() != plan || a.statusText != status {
			t.Fatal("a retired poller changed the plan or App status")
		}
	})
}

// A session id is read past Block's tree drawing and sp_WhoIsActive's padding.
func TestSessionIDIn(t *testing.T) {
	for _, tc := range []struct {
		cell string
		want int
		ok   bool
	}{
		{"57", 57, true},
		{"  57", 57, true},
		{"0053", 53, true},
		{"|------  0057", 57, true},
		{"|         |------  112", 112, true},
		{"", 0, false},
		{"NULL", 0, false},
		{"0", 0, false},
	} {
		if got, ok := sessionIDIn(tc.cell); got != tc.want || ok != tc.ok {
			t.Errorf("sessionIDIn(%q) = %d, %v; want %d, %v", tc.cell, got, ok, tc.want, tc.ok)
		}
	}
}

// Both procedure tabs offer the selected row's session; a row naming none
// gets the items disabled, not left off.
func TestProcTabOffersShowLiveExecutionPlan(t *testing.T) {
	am := hostedProcMonitor(t, amTabBlock)
	am.conn = &db.ServerConn{Server: new(gosmo.Server)}
	pt := am.procTab()
	pt.loc = activity.ProcTempDB
	pt.applyResult(procResult())
	pt.grid.SetSelectedRow(1)
	if spid, ok := pt.selectedSession(); !ok || spid != 57 {
		t.Fatalf("Block row 1: session %d, %v; want 57", spid, ok)
	}
	items := pt.menuItems()
	if len(items) != 2 || items[0].Label != "Kill Process..." ||
		items[1].Label != "Show Live Execution Plan" || items[1].Action == nil {
		t.Fatalf("menu = %+v, want an enabled Show Live Execution Plan", items)
	}

	am.setTab(amTabSessions)
	pt = am.procTab()
	pt.loc = activity.ProcTempDB
	pt.applyResult(&query.Result{Sets: []query.ResultSet{{
		Columns: []string{"dd hh:mm:ss.mss", "session_id", "sql_text"},
		Rows:    [][]string{{"00 00:00:05.120", "   61", "select 1"}},
	}}})
	if spid, ok := pt.selectedSession(); !ok || spid != 61 {
		t.Fatalf("Sessions row 0: session %d, %v; want 61", spid, ok)
	}

	pt.applyResult(&query.Result{Sets: []query.ResultSet{{
		Columns: []string{"x"}, Rows: [][]string{{"1"}},
	}}})
	items = pt.menuItems()
	if len(items) != 2 {
		t.Fatalf("menu without a session column = %+v, want both items", items)
	}
	for _, it := range items {
		if it.Enabled == nil || it.Enabled() || it.Note == "" {
			t.Errorf("menu without a session column: %+v, want it disabled with a note", it)
		}
	}
}

// Before SQL Server 2019 an unprofiled query is invisible, and the note says
// what profiles one; from 2019 and on Azure lightweight profiling does.
func TestLiveSessionIdleNoteByVersion(t *testing.T) {
	for _, tc := range []struct {
		name    string
		info    *gosmo.ServerInfo
		advises bool
	}{
		{"2016", &gosmo.ServerInfo{VersionMajor: 13}, true},
		{"2017", &gosmo.ServerInfo{VersionMajor: 14}, true},
		{"2019", &gosmo.ServerInfo{VersionMajor: 15}, false},
		{"Managed Instance reports 12", &gosmo.ServerInfo{VersionMajor: 12, EngineEdition: 8}, false},
		{"no info", nil, false},
	} {
		note := liveSessionIdleNote(tc.info, 57)
		if got := strings.Contains(note, "7412"); got != tc.advises {
			t.Errorf("%s: note mentions trace flag 7412 = %v, want %v: %q", tc.name, got, tc.advises, note)
		}
		if !strings.Contains(note, "Session 57") {
			t.Errorf("%s: note does not name the session: %q", tc.name, note)
		}
	}
}

// The view follows the session: waiting, running, and — the query over — its
// last reading kept with the title saying so. Nothing lands after Close.
func TestLivePlanPanelFollowsTheSession(t *testing.T) {
	a := newTestApp()
	lp := newLivePlanPanel(a, &db.ServerConn{}, 57)
	_, token := lp.run.Begin(t.Context())
	plan, err := showplan.Parse([]byte(testPlanXML))
	if err != nil {
		t.Fatal(err)
	}

	lp.apply(token, liveUpdate{idle: true})
	if lp.state != "waiting" || lp.planView.Plan() != nil || !lp.planView.Live() {
		t.Fatalf("idle before any plan: state %q, plan %v", lp.state, lp.planView.Plan())
	}
	lp.apply(token, liveUpdate{plan: plan, counters: map[int]showplan.LiveCounters{0: {Rows: 5}}})
	if lp.state != "running" || lp.planView.Plan() != plan || !lp.planView.Live() {
		t.Fatalf("after a reading: state %q", lp.state)
	}
	lp.apply(token, liveUpdate{idle: true})
	if !strings.Contains(lp.state, "last reading") || lp.planView.Plan() != plan {
		t.Fatalf("idle after a plan: state %q, plan kept = %v", lp.state, lp.planView.Plan() == plan)
	}

	lp.Close()
	lp.apply(token, liveUpdate{note: liveSessionRefusedNote})
	if lp.state == "not available" {
		t.Error("an update after Close was applied")
	}
}
