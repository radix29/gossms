package tui

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/theme"
)

// newTestActivityMonitor builds a bound panel over a never-opened connection; a
// bare ServerConn is enough for every control.
func newTestActivityMonitor(w, h int) *ActivityMonitor {
	sc := &db.ServerConn{Opts: config.Connection{Server: "SQLDEMO01"}}
	am := NewActivityMonitor(newTestApp(), sc)
	am.SetBounds(0, 0, w, h)
	return am
}

func amRender(am *ActivityMonitor, w, h int) []string {
	c := core.NewBuffer(w, h)
	am.Draw(c)
	return c.Rows()
}

func amRowsContain(rows []string, want string) bool {
	for _, r := range rows {
		if strings.Contains(r, want) {
			return true
		}
	}
	return false
}

func amKey(am *ActivityMonitor, k tcell.Key) bool {
	return am.HandleKey(tcell.NewEventKey(k, "", tcell.ModNone))
}

func amRune(am *ActivityMonitor, r rune) bool {
	return am.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
}

func TestActivityMonitorHeadingUsesPanelTitleStyle(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	native := newTestActivityMonitor(130, 30)
	fabric := newFabricActivityMonitor(t)
	defer native.Close()
	defer fabric.Close()
	at := time.Date(2026, 12, 5, 12, 34, 56, 0, time.UTC)
	native.act.sampleAt = at
	fabric.fabric.sampleAt = at
	for _, palette := range []theme.Palette{theme.Default, theme.Light, theme.MC, theme.MCRetro, theme.Classic, theme.Norton} {
		theme.SetPalette(palette)
		for _, am := range []*ActivityMonitor{native, fabric} {
			for _, tab := range am.visibleTabs() {
				am.setTab(tab)
				for _, width := range []int{12, 130} {
					panels := layout.NewPanelManager()
					panels.SetFramed(true)
					panels.AddPanel(am)
					panels.SetBounds(2, 1, width+2, 32)
					var heading, secondRow string
					for _, active := range []bool{false, true, false} {
						panels.Focus(active)
						am.SetActive(active)
						c := core.NewBuffer(width+6, 34)
						panels.Draw(c)
						want := core.NewBuffer(width+6, 34)
						layout.DrawTitleBar(want, am.rect, "", active, "")
						for x := am.rect.X; x < am.rect.Right(); x++ {
							if am.refreshRect.Contains(x, am.rect.Y) {
								continue
							}
							_, gotStyle, _ := c.Get(x, am.rect.Y)
							_, wantStyle, _ := want.Get(x, am.rect.Y)
							if gotStyle != wantStyle {
								t.Fatalf("%s width %d active %v: title style at %d = %v, want %v",
									amTabLabels[tab], width, active, x, gotStyle, wantStyle)
							}
						}
						// Tabs follow focus in the title styles even where the title row
						// is a static info bar (Classic).
						tabStyle := theme.StyleTitleInactive()
						if active {
							tabStyle = theme.StyleTitleActive()
						}
						if palette.TabGroupAsTabBar {
							tabStyle = theme.StyleTabBarActive()
						}
						bar := am.group.BarView()
						for i, segments := range bar.Segments() {
							if i == bar.Active {
								_, got, _ := c.Get(segments[0].X, bar.Bounds().Y)
								if got != tabStyle {
									t.Fatalf("%s width %d active %v: selected monitor tab differs from its title",
										amTabLabels[tab], width, active)
								}
							}
							if width == 130 {
								// The outer tab without focus is the last-active tab.
								outerStyle := theme.StyleTabLastActive()
								if active {
									outerStyle = theme.StyleTitleActive()
								}
								if _, outer, _ := c.Get(4, 1); outer != outerStyle {
									t.Fatal("outer monitor tab differs from its panel header")
								}
							}
						}
						if heading == "" {
							heading, secondRow = c.Row(am.rect.Y), c.Row(am.rect.Y+1)
						} else if c.Row(am.rect.Y) != heading || c.Row(am.rect.Y+1) != secondRow {
							t.Fatal("focus changed the heading text or the next row")
						}
					}
				}
			}
		}
	}
}

func TestActivityMonitorRefreshIconAndSpacerAreSharedAcrossEngines(t *testing.T) {
	native, fabric := newTestActivityMonitor(130, 30), newFabricActivityMonitor(t)
	defer native.Close()
	at := time.Date(2026, 12, 5, 12, 34, 56, 0, time.UTC)
	for _, am := range []*ActivityMonitor{native, fabric} {
		for _, f := range []*amFeed{&am.act, &am.td, &am.inst.amFeed, &am.fabric.amFeed} {
			f.setSampleTime(at)
			f.collecting = true
		}
		am.blk.sampleAt, am.sess.sampleAt = at, at
		for _, tab := range am.visibleTabs() {
			am.tab = tab
			am.SetBounds(3, 2, 130, 30)
			c := core.NewBuffer(136, 34)
			am.Draw(c)
			want := "Refresh time: " + at.Local().Format("15:04:05 -07:00") + " " + refreshButtonLabel + " "
			if !strings.HasSuffix(c.Row(am.rect.Y), want+"   ") {
				t.Fatalf("%s: want timestamp then title refresh icon, got %q", amTabLabels[tab], c.Row(am.rect.Y))
			}
			if am.refreshRect != layout.TitleBarRightRect(am.rect, refreshButtonLabel) ||
				am.tabRect.Y != am.rect.Y+2 || am.toolRect.Y != am.tabRect.Y+1 {
				t.Fatal("native and Fabric must share title, one spacer, tabs and toolbar geometry")
			}
			if strings.TrimSpace(c.Row(am.rect.Y+1)) != "" ||
				amRowsContain(c.Rows(), "Period:") {
				t.Fatal("the shared spacer must be empty, with no Period row")
			}
			calls := 0
			am.refreshTools.Cells[0].Action = func() { calls++ }
			for range 3 {
				am.HandleMouse(tcell.NewEventMouse(am.refreshRect.X+1, am.refreshRect.Y, tcell.Button1, 0))
			}
			am.HandleMouse(tcell.NewEventMouse(am.refreshRect.X+1, am.refreshRect.Y, tcell.ButtonNone, 0))
			amRune(am, 'r')
			if calls != 2 {
				t.Fatal("the icon must refresh once per click and retain the R shortcut")
			}
		}
	}
}

func TestActivityMonitorNativeHeadingPrecedesTabsWithoutFabricControls(t *testing.T) {
	for _, tab := range []amTab{amTabHistory, amTabSample, amTabTempDB, amTabWaits, amTabSessions, amTabBlock, amTabInstance} {
		t.Run(amTabLabels[tab], func(t *testing.T) {
			am := newTestActivityMonitor(130, 40)
			am.tab = tab
			am.act.sampleTime, am.td.sampleTime, am.inst.sampleTime = "15:32:45", "15:33:01", "15:34:12"
			wantTime := am.feed().sampleTime
			if pt := am.procTab(); pt != nil {
				pt.sampleAt = time.Date(2026, 12, 4, 15, 35, 0, 0, time.UTC)
				wantTime = pt.sampleAt.Local().Format("15:04:05 -07:00")
			}
			am.SetBounds(3, 2, 130, 40)
			c := core.NewBuffer(136, 44)
			am.Draw(c)
			rows := c.Rows()
			heading := rows[am.rect.Y]
			for _, want := range []string{"SQLDEMO01", "Refresh time: " + wantTime} {
				if !strings.Contains(heading, want) {
					t.Fatalf("shared heading missing %q: %q", want, heading)
				}
			}
			if am.tabRect.Y != am.rect.Y+2 || am.toolRect.Y != am.tabRect.Y+1 {
				t.Fatal("want heading, one empty spacer, tabs, then per-tab controls")
			}
			for x := am.rect.X; x < am.rect.Right(); x++ {
				text, style, _ := c.Get(x, am.rect.Y+1)
				if text != " " || style.GetBackground() != theme.Active().ChartSectionBg {
					t.Fatal("the spacer must stay empty with the section background")
				}
			}
			top := strings.Join(rows[am.rect.Y:am.tabRect.Y], "\n")
			for _, unwanted := range []string{"Warehouse:", "local;", "Period:", "Refresh rate:", "History:"} {
				if strings.Contains(top, unwanted) {
					t.Fatalf("native heading gained unwanted Fabric metadata/control %q", unwanted)
				}
			}
			if strings.Count(strings.Join(rows, "\n"), "SQLDEMO01") != 1 {
				t.Fatal("server identity is duplicated inside the active tab")
			}
			if strings.Contains(rows[am.toolRect.Y], am.feed().sampleTime) {
				t.Fatal("refresh time is still duplicated in the per-tab toolbar")
			}
			if tab == amTabHistory || tab == amTabSample {
				if row := rows[am.toolRect.Bottom()]; !strings.Contains(row, "SQL SERVER ACTIVITY") {
					t.Fatalf("the first section must immediately follow the refresh controls: %q", row)
				}
			}
			if tab.canvasTab() {
				if !strings.Contains(rows[am.toolRect.Y], am.feed().rateLabels[am.feed().rateIdx]) {
					t.Fatal("the existing per-tab rate selector disappeared")
				}
				if !am.panned(am.viewport().ScrollBy(0, 5)) {
					t.Fatal("fixture did not scroll the native dashboard")
				}
				am.Draw(c)
				if c.Row(am.rect.Y) != heading {
					t.Fatal("scrolling moved the shared server/refresh heading")
				}
			}
		})
	}
}

func TestActivityMonitorNativeHeadingClipsToShortPanel(t *testing.T) {
	am := newTestActivityMonitor(40, 30)
	for _, height := range []int{0, 1, 2, 3, 4, 5} {
		am.SetBounds(3, 2, 40, height)
		c := core.NewBuffer(46, height+4)
		c.Fill('!', theme.StylePanel())
		am.Draw(c)
		for y := range height + 4 {
			for x := range 46 {
				if !am.rect.Contains(x, y) {
					if text, _, _ := c.Get(x, y); text != "!" {
						t.Fatalf("height %d painted outside the panel at %d,%d", height, x, y)
					}
				}
			}
		}
	}
}

func TestActivityMonitorDrawsTabsAndDashboard(t *testing.T) {
	am := newTestActivityMonitor(100, 30)
	rows := amRender(am, 100, 30)

	for _, want := range []string{"History", "Sample", "TempDB", "Waits", "Sessions", "Block"} {
		if !strings.Contains(rows[am.tabRect.Y], want) {
			t.Errorf("tab row = %q, missing the %s tab", rows[am.tabRect.Y], want)
		}
	}
	if !amRowsContain(rows, "SQL SERVER ACTIVITY") {
		t.Error("the History tab drew no dashboard")
	}
	if !amRowsContain(rows, "SQLDEMO01") {
		t.Error("the dashboard header doesn't name the instance")
	}
}

// The toolbar carries only the active tab's controls.
func TestActivityMonitorToolbarFollowsTheActiveTab(t *testing.T) {
	am := newTestActivityMonitor(100, 30)
	rows := amRender(am, 100, 30)
	for _, want := range []string{"Refresh rate:", "2 s", "10 s", "Pause"} {
		if !strings.Contains(rows[am.toolRect.Y], want) {
			t.Errorf("History toolbar = %q, missing %q", rows[am.toolRect.Y], want)
		}
	}

	am.setTab(amTabSessions)
	am.sess.sampleAt = time.Now()
	am.buildTools()
	rows = amRender(am, 100, 30)
	if strings.Contains(rows[am.toolRect.Y], "Refresh") || !strings.Contains(rows[am.rect.Y], refreshButtonLabel) {
		t.Fatal("Sessions must use the shared heading Refresh, not a local button")
	}
	if strings.Contains(rows[am.toolRect.Y], "Pause") || strings.Contains(rows[am.toolRect.Y], "Refresh rate:") {
		t.Errorf("Sessions toolbar = %q, want no auto-refresh controls", rows[am.toolRect.Y])
	}
}

func TestActivityMonitorCollectorErrorHasFixedNote(t *testing.T) {
	for _, width := range []int{32, 80} {
		for _, tab := range []amTab{amTabHistory, amTabSample, amTabTempDB, amTabWaits} {
			t.Run(fmt.Sprintf("%s/width=%d", amTabLabels[tab], width), func(t *testing.T) {
				a, _ := newStatusTestApp(t, width, 24)
				am := NewActivityMonitor(a, &db.ServerConn{Opts: config.Connection{Server: "SQLDEMO01"}})
				t.Cleanup(am.Close)
				a.jumpToPanel(a.panels.AddPanel(am))
				am.tab = tab
				am.SetBounds(0, 0, width, 24)
				message := "Permission denied: " + strings.Repeat("collector details ", 30) + "ERROR_DETAIL_END"
				am.feedError(am.feed(), errors.New(message))
				rows := amRender(am, width, 24)
				if !strings.Contains(rows[am.rect.Y+1], "Permission denied:") {
					t.Fatal("a long collector failure disappeared beside the controls")
				}
				am.panned(am.viewport().ScrollBy(0, 5))
				if amRender(am, width, 24)[am.rect.Y+1] != rows[am.rect.Y+1] {
					t.Fatal("scrolling the charts moved the collector error")
				}
				if amRune(am, 'e') || amRune(am, 'E') {
					t.Fatal("collector status must not introduce a keyboard shortcut")
				}
				am.feed().status = ""
				am.buildTools()
				if strings.TrimSpace(amRender(am, width, 24)[am.rect.Y+1]) != "" {
					t.Fatal("recovery retained an old collector error")
				}
			})
		}
	}
}

func TestActivityMonitorPauseAndRate(t *testing.T) {
	am := newTestActivityMonitor(100, 30)

	if !amRune(am, 'p') {
		t.Fatal("Pause was not handled on the History tab")
	}
	rows := amRender(am, 100, 30)
	if !strings.Contains(rows[am.toolRect.Y], "Continue") {
		t.Errorf("toolbar = %q, want the button to read Continue while paused", rows[am.toolRect.Y])
	}
	if !amRowsContain(rows, "PAUSED") {
		t.Error("a paused collector isn't marked in the dashboard header")
	}

	// Pause is shared by History and Sample.
	am.setTab(amTabSample)
	if !amRowsContain(amRender(am, 100, 30), "PAUSED") {
		t.Error("the Sample tab doesn't show the collector as paused")
	}

	if !amRune(am, '-') {
		t.Fatal("the rate selector didn't accept a slower interval")
	}
	if got := am.act.rate().Seconds(); got != 3 {
		t.Errorf("rate = %vs, want 3s after one step slower", got)
	}
	if !strings.Contains(amRender(am, 100, 30)[am.toolRect.Y], "3 s") || !am.tools.Cells[1].Selected {
		t.Error("the refresh control doesn't report the selected rate")
	}
}

func TestActivityMonitorSharedRefreshTargetsOnlyTheActiveFeed(t *testing.T) {
	am := newTestActivityMonitor(100, 30)
	defer am.Close()
	runners := []*fabricRunnerTest{{}, {}, {}}
	for i, f := range []*amFeed{&am.act, &am.td, &am.inst.amFeed} {
		f.runner, f.started, f.collecting, f.paused = runners[i], true, true, true
		f.setSampleTime(time.Now())
	}
	for _, tab := range []amTab{amTabHistory, amTabSample, amTabTempDB, amTabWaits, amTabInstance} {
		am.tab = tab
		am.SetBounds(3, 2, 100, 30)
		before := []int{runners[0].triggers, runners[1].triggers, runners[2].triggers}
		if !amRune(am, 'r') {
			t.Fatalf("%s: Refresh key was not handled", amTabLabels[tab])
		}
		rows := amRender(am, 106, 34)
		row := rows[am.rect.Y]
		x := am.refreshRect.X
		if !strings.HasSuffix(string([]rune(row)[:am.rect.Right()]), refreshButtonLabel+" ") {
			t.Fatalf("%s: Refresh icon is not right-aligned on the title row: %q", amTabLabels[tab], row)
		}
		for range 3 {
			am.HandleMouse(tcell.NewEventMouse(x+1, am.rect.Y, tcell.Button1, 0))
		}
		am.HandleMouse(tcell.NewEventMouse(x+1, am.rect.Y, tcell.ButtonNone, 0))
		for i, f := range []*amFeed{&am.act, &am.td, &am.inst.amFeed} {
			want := before[i]
			if f == am.feed() {
				want += 2
			}
			if runners[i].triggers != want || !f.paused {
				t.Fatalf("%s: runner %d got %d triggers, want %d, paused=%v",
					amTabLabels[tab], i, runners[i].triggers, want, f.paused)
			}
		}
		if am.tooltip != nil {
			t.Fatal("Refresh pinned a chart")
		}
		for _, cell := range am.tools.Cells {
			if cell.Label == "Refresh" {
				t.Fatal("Refresh remained in the lower toolbar")
			}
		}
		for _, size := range [][2]int{{6, 30}, {100, 0}} {
			am.SetBounds(0, 0, size[0], size[1])
			if !am.refreshTools.Cells[0].Rect.IsZero() ||
				am.HandleMouse(tcell.NewEventMouse(95, 1, tcell.Button1, 0)) {
				t.Fatal("a clipped Refresh button retained an invisible hit target")
			}
			am.HandleMouse(tcell.NewEventMouse(95, 1, tcell.ButtonNone, 0))
		}
	}
}

func TestActivityMonitorInitialRefreshIndicator(t *testing.T) {
	am := newTestActivityMonitor(130, 30)
	defer am.Close()
	for _, tc := range []struct {
		collecting bool
		status     string
		at         time.Time
		want       bool
	}{
		{true, "", time.Time{}, true},
		{true, "read failed", time.Time{}, false},
		{false, "", time.Time{}, false},
		{true, "", time.Now(), false},
	} {
		am.act.collecting, am.act.status = tc.collecting, tc.status
		am.act.setSampleTime(tc.at)
		am.buildTools()
		if row := amRender(am, 130, 30)[0]; strings.Contains(row, "Refreshing") != tc.want {
			t.Fatalf("collecting=%v status=%q at=%v: header %q", tc.collecting, tc.status, tc.at, row)
		}
		if amRowsContain(am.canvas().Buffer().Rows(), "Refreshing") {
			t.Fatal("the header's loading animation leaked into chart time axes")
		}
	}
}

func TestActivityMonitorRefreshDuringInitialDial(t *testing.T) {
	am := newTestActivityMonitor(130, 30)
	defer am.Close()
	am.act.collecting = false
	am.connecting = true
	am.app.statusText = "Connecting"
	am.buildTools()
	amRune(am, 'r')
	if am.app.statusText != "Connecting" {
		t.Fatal("Refresh reported a disconnected source while its initial dial was in progress")
	}
	am.connecting = false
	am.buildTools()
	amRune(am, 'r')
	if !strings.Contains(am.app.statusText, "Not connected") {
		t.Fatal("a disconnected source lost its Refresh refusal reason")
	}
}

func TestActivityMonitorToolbarShowsOnlyCollectorMessages(t *testing.T) {
	native := newTestActivityMonitor(240, 40)
	defer native.Close()
	fabric := newFabricActivityMonitor(t)
	for _, am := range []*ActivityMonitor{native, fabric} {
		tabs := []amTab{amTabHistory, amTabSample, amTabTempDB, amTabWaits, amTabInstance}
		if am == fabric {
			tabs = []amTab{amTabFabricPools, amTabFabricWarehouse}
		}
		for _, tab := range tabs {
			am.tab = tab
			am.SetBounds(0, 0, 240, 40)
			f := am.feed()
			for _, paused := range []bool{false, true} {
				f.paused = paused
				for _, message := range []string{"", "Permission denied", collectionStoppedStatus} {
					f.status = message
					f.collecting = message != collectionStoppedStatus
					am.buildTools()
					rows := amRender(am, 240, 40)
					row := rows[am.toolRect.Y]
					for _, redundant := range []string{"collecting", " sec)", "/bucket)", "PAUSED"} {
						if strings.Contains(row, redundant) {
							t.Fatalf("%s: redundant collector text %q remains in %q", amTabLabels[tab], redundant, row)
						}
					}
					if message != "" && !strings.Contains(row, message) {
						t.Fatalf("%s: removing collecting lost message %q", amTabLabels[tab], message)
					}
					if strings.Contains(rows[am.rect.Y], "PAUSED") != paused {
						t.Fatalf("%s: removing collecting changed the paused heading", amTabLabels[tab])
					}
				}
			}
		}
	}
}

// State text is drawn into the space controls leave, never over their labels.
func TestActivityMonitorToolbarStateDoesNotOverlapControls(t *testing.T) {
	for _, w := range []int{60, 80, 100, 150} {
		am := newTestActivityMonitor(w, 30)
		am.act.status = "Source unavailable"
		row := amRender(am, w, 30)[am.toolRect.Y]
		for _, label := range []string{"2 s", "10 s", "Pause"} {
			if !strings.Contains(row, " "+label+" ") {
				t.Errorf("at width %d the toolbar row %q lost %q", w, row, label)
			}
		}
		if controls := string([]rune(row)[:am.tools.TextEnd()]); strings.Contains(controls, am.act.status) {
			t.Errorf("at width %d the state text was drawn among the controls: %q", w, controls)
		}
	}
}

// Every control is gated on its tab.
func TestActivityMonitorControlsAreTabGated(t *testing.T) {
	am := newTestActivityMonitor(100, 30)
	am.setTab(amTabSessions)

	if amRune(am, 'p') {
		t.Error("Pause was accepted on a tab with no timer")
	}
	if amRune(am, '-') {
		t.Error("the rate selector was accepted on a tab with no timer")
	}

	am.setTab(amTabHistory)
	if !amRune(am, 'r') {
		t.Error("the common Refresh key was not accepted on the History tab")
	}
}

// A scroll key that can't move returns false, so the keyboard can leave.
func TestActivityMonitorScrollingReportsWhatItDid(t *testing.T) {
	am := newTestActivityMonitor(100, 30)

	if amKey(am, tcell.KeyUp) {
		t.Error("scrolling up at the top claimed the key")
	}
	if !amKey(am, tcell.KeyDown) {
		t.Error("scrolling down inside a canvas taller than the viewport did nothing")
	}
	if !amKey(am, tcell.KeyRight) {
		t.Error("scrolling right inside a canvas wider than the viewport did nothing")
	}
	x := am.canvases[amTabHistory].Viewport().X
	if !amKey(am, tcell.KeyEnd) {
		t.Error("End didn't move the viewport to the bottom")
	}
	if vp := am.canvases[amTabHistory].Viewport(); vp.X != x || vp.Y != am.viewport().MaxY() {
		t.Errorf("End went to %d,%d, want the bottom row with the column kept (%d,%d)",
			vp.X, vp.Y, x, am.viewport().MaxY())
	}
	if amKey(am, tcell.KeyDown) || amKey(am, tcell.KeyPgDn) {
		t.Error("scrolling past the bottom claimed the key")
	}
	if !amKey(am, tcell.KeyHome) {
		t.Error("Home didn't return the viewport to the top-left")
	}

	// Procedure tabs have no canvas; scrolling keys go to the grid.
	am.setTab(amTabSessions)
	if vp := am.viewport(); vp.MaxX() != 0 || vp.MaxY() != 0 {
		t.Errorf("the Sessions tab reported scroll limits %d,%d, want 0,0", vp.MaxX(), vp.MaxY())
	}
	if am.viewport().ScrollBy(0, 1) {
		t.Error("the panel scrolled a tab that has no canvas")
	}
}

func TestActivityMonitorScrollIsPerTab(t *testing.T) {
	am := newTestActivityMonitor(100, 30)
	amKey(am, tcell.KeyPgDn)
	historyY := am.canvases[amTabHistory].Viewport().Y
	if historyY == 0 {
		t.Fatal("PgDn on the History tab didn't scroll")
	}

	am.setTab(amTabSample)
	if am.canvases[amTabSample].Viewport().Y != 0 {
		t.Error("switching tabs carried the History scroll position over")
	}
	am.setTab(amTabHistory)
	if am.canvases[amTabHistory].Viewport().Y != historyY {
		t.Error("returning to History lost its scroll position")
	}
}

// Scrolling moves the viewport, not the layout.
func TestActivityMonitorScrollMovesTheViewport(t *testing.T) {
	am := newTestActivityMonitor(100, 30)
	before := amRender(am, 100, 30)
	am.viewport().ScrollTo(0, 20)
	after := amRender(am, 100, 30)

	if before[5] == after[5] {
		t.Error("scrolling down left the same content on screen")
	}
	if before[0] != after[0] {
		t.Error("the tab row scrolled with the dashboard")
	}
}

func TestActivityMonitorTabClickAndKeyboardSwitching(t *testing.T) {
	am := newTestActivityMonitor(100, 30)

	if !amKey(am, tcell.KeyTab) || am.tab != amTabSample {
		t.Fatalf("Tab left the panel on tab %d, want Sample", am.tab)
	}
	if !am.HandleKey(tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModNone)) || am.tab != amTabHistory {
		t.Fatalf("Shift+Tab left the panel on tab %d, want History", am.tab)
	}

	segs := am.tabBar().Segments()
	x := segs[2][0].X + 1
	am.HandleMouse(tcell.NewEventMouse(x, am.tabRect.Y, tcell.Button1, tcell.ModNone))
	if am.tab != amTabTempDB {
		t.Errorf("clicking the third tab selected tab %d, want TempDB", am.tab)
	}
}

func TestActivityMonitorHostsPersistentPageControls(t *testing.T) {
	for _, engine := range []string{"native", "azure", "fabric"} {
		t.Run(engine, func(t *testing.T) {
			sc := &db.ServerConn{Opts: config.Connection{Server: "OFFLINE-MONITOR"}}
			switch engine {
			case "azure":
				sc, _ = newGConnOnAzure(t, 5)
			case "fabric":
				sc = fabricConn(t)
			}
			am := NewActivityMonitor(newTestApp(), sc)
			defer am.Close()
			am.blk.conn, am.sess.conn = sc, sc
			am.SetBounds(0, 0, 110, 30)
			am.SetActive(true)
			group := am.tabBar()
			if group.ActiveContent() == nil {
				t.Fatal("Activity Monitor still uses chrome without a hosted content control")
			}
			first, initialTab := group.ActiveContent(), am.tab
			for _, tab := range am.visibleTabs() {
				am.setTab(tab)
				if got := am.tabBar(); got != group || got.ActiveContent() == nil ||
					got.ActiveIndex() != slices.Index(am.visibleTabs(), tab) {
					t.Fatal("tab switch replaced the group or left selection outside the page container")
				}
				if group.ActiveContent().Bounds() != group.Rects().Content {
					t.Fatal("the active page was not laid out by TabGroup")
				}
				if pt := am.procTab(); pt != nil {
					if any(group.ActiveContent()) != any(pt) || !pt.grid.Focused() {
						t.Fatal("the actual procedure page or its content focus was not hosted")
					}
					pt.grid.SetData([]string{"Session"}, [][]string{{"retained session"}})
					pt.grid.SetColumnWidth(0, 27)
				}
			}
			am.setTab(initialTab)
			if group.ActiveContent() != first {
				t.Fatal("returning replaced the original canvas")
			}
			for _, pt := range []*amProcTab{am.blk, am.sess} {
				if pt.grid != nil && (pt.grid.Focused() || pt.grid.ColumnWidthOverrides()[0] != 27) {
					t.Fatal("tab switching lost grid widths or kept a hidden grid focused")
				}
			}
		})
	}
}

func TestActivityMonitorStripPressKeepsWholePageNavigation(t *testing.T) {
	am := newTestActivityMonitor(110, 30)
	defer am.Close()
	am.SetActive(true)
	am.blk.conn, am.sess.conn = am.conn, am.conn
	am.setTab(amTabSessions)
	group := am.tabBar()
	for _, tab := range []amTab{amTabSessions, amTabBlock} {
		bar := group.BarView()
		index := slices.Index(am.tabs, tab)
		x, y := bar.Segments()[index][0].X+1, bar.Bounds().Y
		am.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
		if am.tab != tab || !group.ContentFocused() || !am.procTab().grid.Focused() {
			t.Fatal("a strip press introduced an extra focus stop in Activity Monitor")
		}
		am.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
	}
	am.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if am.tab != amTabProgress || !group.ContentFocused() {
		t.Fatal("Tab after a strip press did not cycle whole pages")
	}
}

func TestActivityMonitorRetiresCapturedGridOnSwitchAndRefresh(t *testing.T) {
	for _, change := range []string{"switch", "refresh", "resize"} {
		t.Run(change, func(t *testing.T) {
			am := hostedProcMonitor(t, amTabSessions)
			defer am.Close()
			pt := am.sess
			rows := make([][]string, 40)
			for i := range rows {
				rows[i] = []string{fmt.Sprint(i)}
			}
			pt.grid.SetData([]string{"Session"}, rows)
			r := pt.grid.Bounds()
			am.HandleMouse(tcell.NewEventMouse(r.X+5, r.Y+2, tcell.Button1, 0))
			switch change {
			case "switch":
				am.setTab(amTabBlock)
				pt = am.blk
				pt.grid.SetData([]string{"Session"}, rows)
			case "refresh":
				pt.grid.SetData([]string{"Session"}, rows)
			case "resize":
				am.SetBounds(1, 1, 95, 25)
			}
			before := pt.grid.SelectedRow()
			r = pt.grid.Bounds()
			am.HandleMouse(tcell.NewEventMouse(r.X+5, r.Y+7, tcell.Button1, 0))
			am.HandleMouse(tcell.NewEventMouse(r.X+5, r.Y+7, tcell.WheelDown, 0))
			if pt.grid.SelectedRow() != before {
				t.Fatal("a cancelled gesture selected rows in replacement content")
			}
			am.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
			amClick(am, r.X+5, r.Y+4)
			if pt.grid.SelectedRow() == before {
				t.Fatal("the next fresh click was lost after gesture cancellation")
			}
		})
	}
}

func TestActivityMonitorRetiresCapturedCanvasOnSwitch(t *testing.T) {
	am := newTestActivityMonitor(100, 25)
	defer am.Close()
	old := am.tabBar().ActiveContent()
	am.HandleMouse(tcell.NewEventMouse(am.viewport().View.Right(), am.viewport().View.Bottom()-2, tcell.Button1, 0))
	before := am.canvases[amTabHistory].Viewport().Y
	if before == 0 {
		t.Fatal("fixture did not start a canvas scrollbar drag")
	}
	am.setTab(amTabSample)
	am.HandleMouse(tcell.NewEventMouse(am.viewport().View.Right(), am.viewport().View.Bottom()-2, tcell.Button1, 0))
	if am.canvases[amTabHistory].Viewport().Y != before || am.canvases[amTabSample].Viewport().Y != 0 {
		t.Fatal("the held scrollbar gesture transferred to another canvas")
	}
	am.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
	am.setTab(amTabHistory)
	if am.tabBar().ActiveContent() != old || am.canvases[amTabHistory].Viewport().Y != before {
		t.Fatal("returning did not preserve the original canvas and its viewport")
	}
	amClick(am, am.viewport().View.Right(), am.viewport().View.Y)
	if am.canvases[amTabHistory].Viewport().Y >= before {
		t.Fatal("cancellation left the original canvas's scrollbar latched")
	}
}

func TestActivityMonitorAppHostsMixedPagesAndOverlays(t *testing.T) {
	a, screen := newStatusTestApp(t, 150, 36)
	a.setScreen(&reviewResizeScreen{screen})
	a.cfg.MaxCellLength = config.DefaultMaxCellLength
	sc := &db.ServerConn{Opts: config.Connection{Server: "OFFLINE-MONITOR"}}
	am := NewActivityMonitor(a, sc)
	t.Cleanup(am.Close)
	// Keep activation offline; the populated grids below need no procedure read.
	am.blk.conn, am.sess.conn = sc, sc
	amWithSamples(am, 20)
	a.panels.SetActiveIndex(a.panels.AddPanel(am))
	a.focusPanels()
	a.modals.Sync()
	a.layoutAll()
	group := am.group
	for index, tab := range am.visibleTabs() {
		if index > 0 {
			a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
		}
		want := "SQL SERVER ACTIVITY"
		if tab == amTabTempDB {
			want = "TEMPDB SPACE"
		}
		if tab == amTabWaits {
			want = "WAIT TIME"
		}
		if tab == amTabProgress {
			want = "Not read yet"
		}
		if pt := am.procTab(); pt != nil {
			want = "hosted " + amTabLabels[tab] + " row"
			pt.grid.SetData([]string{"Session"}, [][]string{{want}})
		}
		a.draw()
		if am.tab != tab || group != am.group || !strings.Contains(screen.Snapshot(), want) ||
			!strings.Contains(screen.Row(group.Rects().Tabs.Y), amTabLabels[tab]) {
			t.Fatalf("App did not render hosted %s:\n%s", amTabLabels[tab], screen.Snapshot())
		}
		t.Logf("%s offline App capture:\n%s", amTabLabels[tab], screen.Snapshot())
	}
	am.setTab(amTabBlock)
	grid := am.blk.grid
	grid.ShowText("Hosted monitor value", "Activity Monitor App popup")
	a.draw()
	if !a.panels.OverlayActive() || !strings.Contains(screen.Snapshot(), "Activity Monitor App popup") {
		t.Fatal("the hosted grid's overlay did not paint after workspace frames")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if am.tab != amTabBlock {
		t.Fatal("App tab navigation escaped the hosted grid's overlay")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
	a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if am.OverlayActive() || am.tab != amTabProgress || grid.Focused() {
		t.Fatal("dismissing the overlay did not restore page navigation and focus")
	}
}

func TestActivityMonitorAppClipboardFollowsHostedPage(t *testing.T) {
	for _, tc := range procTabs {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newStatusTestApp(t, 150, 36)
			sc := &db.ServerConn{Opts: config.Connection{Server: "OFFLINE-MONITOR"}}
			am := NewActivityMonitor(a, sc)
			t.Cleanup(am.Close)
			am.blk.conn, am.sess.conn = sc, sc
			a.panels.SetActiveIndex(a.panels.AddPanel(am))
			a.focusPanels()
			a.modals.Sync()
			a.layoutAll()
			if a.activeClipboardTarget() != nil {
				t.Fatal("a canvas page exposed a clipboard target")
			}
			am.setTab(tc.tab)
			grid := am.procTab().grid
			grid.SetData([]string{"Session"}, [][]string{{"hosted cell"}})
			if !grid.Focused() || a.activeClipboardTarget() != grid {
				t.Fatal("the focused hosted grid did not become the App clipboard target")
			}
			copied := make(chan string, 1)
			a.clip().NativeWrite = func(text string) bool {
				copied <- text
				return true
			}
			copyText := func(want string) {
				t.Helper()
				a.handleKey(tcell.NewEventKey(tcell.KeyCtrlC, "", 0))
				select {
				case got := <-copied:
					if got != want {
						t.Fatalf("Ctrl+C copied %q, want %q", got, want)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("Ctrl+C did not reach the clipboard")
				}
			}
			copyText("hosted cell")
			grid.ShowText("Hosted value", "hosted viewer text")
			grid.SelectAll()
			copyText("hosted viewer text")
			am.setTab(amTabHistory)
			if !grid.OverlayActive() || am.OverlayActive() || a.activeClipboardTarget() != nil {
				t.Fatal("an inactive page's retained viewer claimed the clipboard")
			}
			am.setTab(tc.tab)
			grid.DismissOverlay()
			am.SetActive(false)
			if a.activeClipboardTarget() != nil {
				t.Fatal("an unfocused monitor exposed a clipboard target")
			}
		})
	}
}

// tcell resends Button1 on motion while held: a twitching click must not re-run
// its control, and a toolbar gesture must not switch tabs.
func TestActivityMonitorHeldClickFiresOnce(t *testing.T) {
	am := newTestActivityMonitor(100, 30)
	pause := am.tools.Cells[len(am.tools.Cells)-1].Rect

	am.HandleMouse(tcell.NewEventMouse(pause.X+1, pause.Y, tcell.Button1, tcell.ModNone))
	if !am.act.paused {
		t.Fatal("clicking Pause didn't pause the collector")
	}
	am.HandleMouse(tcell.NewEventMouse(pause.X+2, pause.Y, tcell.Button1, tcell.ModNone))
	if !am.act.paused {
		t.Error("a held click re-fired Pause, toggling it back")
	}
	am.HandleMouse(tcell.NewEventMouse(4, am.tabRect.Y, tcell.Button1, tcell.ModNone))
	if am.tab != amTabHistory {
		t.Error("a gesture that started on the toolbar switched tabs when it crossed the tab row")
	}

	am.HandleMouse(tcell.NewEventMouse(4, am.tabRect.Y, tcell.ButtonNone, tcell.ModNone))
	if am.group.MouseCaptured() {
		t.Error("the release didn't end the gesture")
	}
}

func TestActivityMonitorChromeDragDoesNotActivateControls(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		for _, spacer := range []bool{false, true} {
			for _, target := range []string{"refresh", "tab"} {
				t.Run(fmt.Sprintf("fabric=%v/spacer=%v/%s", fabric, spacer, target), func(t *testing.T) {
					am := newTestActivityMonitor(140, 30)
					if fabric {
						am.Close()
						am = newFabricActivityMonitor(t)
						am.SetBounds(0, 0, 140, 30)
					}
					t.Cleanup(am.Close)
					am.feed().sampleAt = time.Now()
					am.layoutTools()
					refreshes := 0
					am.refreshTools.Cells[0].Disabled = false
					am.refreshTools.Cells[0].Action = func() { refreshes++ }
					x, y := am.rect.X+2, am.rect.Y
					if spacer {
						y++
					}
					am.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
					before := am.tab
					toX, toY := am.refreshRect.X+1, am.refreshRect.Y
					if target == "tab" {
						toX, toY = am.tabBar().Segments()[1][0].X+1, am.tabRect.Y
					}
					am.HandleMouse(tcell.NewEventMouse(toX, toY, tcell.Button1, tcell.ModNone))
					if refreshes != 0 || am.tab != before {
						t.Fatal("a drag starting on title/spacer activated a control")
					}
					am.HandleMouse(tcell.NewEventMouse(toX, toY, tcell.ButtonNone, tcell.ModNone))
					amClick(am, toX, toY)
					if target == "refresh" && refreshes != 1 || target == "tab" && am.tab == before {
						t.Fatal("releasing a chrome drag must allow the next fresh control click")
					}
				})
			}
		}
	}
}

func TestActivityMonitorWheelScrolls(t *testing.T) {
	am := newTestActivityMonitor(100, 30)
	mx, my := am.viewport().View.X+2, am.viewport().View.Y+2

	if !am.HandleMouse(tcell.NewEventMouse(mx, my, tcell.WheelDown, tcell.ModNone)) {
		t.Fatal("the wheel didn't scroll the dashboard")
	}
	if am.canvases[amTabHistory].Viewport().Y == 0 {
		t.Error("the wheel claimed the event without scrolling")
	}
	before := am.canvases[amTabHistory].Viewport().Y
	if !am.HandleMouse(tcell.NewEventMouse(mx, am.tabRect.Y, tcell.WheelDown, tcell.ModNone)) ||
		am.canvases[amTabHistory].Viewport().Y != before {
		t.Error("the tab container must consume a strip wheel without scrolling its canvas")
	}
}

// Closing releases every connection the panel opened; a leak is a live session.
func TestActivityMonitorCloseReleasesOwnedConnections(t *testing.T) {
	am := newTestActivityMonitor(100, 30)
	owned := &db.ServerConn{Opts: config.Connection{Server: "SQLDEMO01"}}
	am.adopt(owned)

	am.Close()
	if owned.IsOpen() {
		t.Error("closing the panel left an owned connection open")
	}
	if len(am.owned) != 0 {
		t.Error("Close didn't drop its references to the closed connections")
	}
}

// Opening Activity Monitor twice for one server raises the existing panel.
func TestShowActivityMonitorReusesThePanel(t *testing.T) {
	a := newTestApp()
	sc := &db.ServerConn{Opts: config.Connection{Server: "SQLDEMO01"}}

	a.showActivityMonitorFor(sc)
	first := a.panels.Count()
	a.showActivityMonitorFor(sc)

	if a.panels.Count() != first {
		t.Errorf("panel count went from %d to %d, want the existing panel reused", first, a.panels.Count())
	}
}

// A panel too small for its chrome still draws what fits.
func TestActivityMonitorTinyBounds(t *testing.T) {
	am := newTestActivityMonitor(20, 3)
	rows := amRender(am, 20, 3)
	if !strings.Contains(rows[am.tabRect.Y], "History") {
		t.Errorf("tab row = %q, want it to survive a 20×3 panel", rows[am.tabRect.Y])
	}
}

// amClick sends a press and release at one spot; a press without release leaves
// the tab container's gesture armed.
func amClick(am *ActivityMonitor, x, y int) bool {
	claimed := am.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
	am.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	return claimed
}

// amWithSamples fills the store so charts and tooltips have samples.
func amWithSamples(am *ActivityMonitor, n int) {
	base := time.Date(2026, 8, 6, 15, 32, 0, 0, time.UTC)
	for i := range n {
		am.store.Append(activity.Sample{
			At:              base.Add(time.Duration(i) * 2 * time.Second),
			BatchesSec:      float64(100 + i),
			TransactionsSec: float64(50 + i),
		})
	}
	am.act.sampleTime = "15:32:45"
	am.rebuild()
}

// A chart click pins that chart's readout at the clicked column; the next click
// dismisses it.
func TestActivityMonitorChartClickPinsATooltip(t *testing.T) {
	am := newTestActivityMonitor(150, 40)
	amWithSamples(am, 30)
	amRender(am, 150, 40) // the hit map comes from a draw

	hit := am.canvas().PlotHits()[0]
	x := am.viewport().View.X + hit.Plot.Right() - 1 - am.canvases[am.tab].Viewport().X
	y := am.viewport().View.Y + hit.Plot.Y - am.canvases[am.tab].Viewport().Y
	if !amClick(am, x, y) {
		t.Fatal("a click on the plot area wasn't claimed")
	}
	if am.tooltip == nil {
		t.Fatal("clicking a chart pinned no tooltip")
	}
	if am.tooltip.Time == "" {
		t.Error("the tooltip names no sample time")
	}
	if len(am.tooltip.Rows) != len(hit.Series) {
		t.Errorf("tooltip has %d rows, want one per series (%d)", len(am.tooltip.Rows), len(hit.Series))
	}
	rows := amRender(am, 150, 40)
	if !amRowsContain(rows, am.tooltip.Rows[0].Label) {
		t.Errorf("the pinned tooltip wasn't drawn: %q", am.tooltip.Rows[0].Label)
	}

	amClick(am, x, y)
	if am.tooltip != nil {
		t.Error("the next click didn't dismiss the tooltip")
	}
}

// A scroll dismisses the tooltip.
func TestActivityMonitorScrollDismissesTheTooltip(t *testing.T) {
	am := newTestActivityMonitor(150, 40)
	amWithSamples(am, 30)
	amRender(am, 150, 40)

	hit := am.canvas().PlotHits()[0]
	amClick(am, am.viewport().View.X+hit.Plot.Right()-1-am.canvases[am.tab].Viewport().X, am.viewport().View.Y+hit.Plot.Y)
	if am.tooltip == nil {
		t.Fatal("no tooltip to test with")
	}
	if !amKey(am, tcell.KeyDown) {
		t.Fatal("the dashboard didn't scroll")
	}
	if am.tooltip != nil {
		t.Error("the tooltip survived a scroll; it now points at another column")
	}
}

// Scrollbar drags dismiss the tooltip too; they reach panned by their own
// path, not through ScrollKey or Wheel.
func TestActivityMonitorScrollbarDragDismissesTheTooltip(t *testing.T) {
	am := newTestActivityMonitor(150, 40)
	amWithSamples(am, 30)
	amRender(am, 150, 40)

	hit := am.canvas().PlotHits()[0]
	amClick(am, am.viewport().View.X+hit.Plot.Right()-1-am.canvases[am.tab].Viewport().X, am.viewport().View.Y+hit.Plot.Y)
	if am.tooltip == nil {
		t.Fatal("no tooltip to test with")
	}

	// Press at the bottom of the vertical bar so the offset changes noticeably.
	bar := am.viewport().View.Right()
	am.HandleMouse(tcell.NewEventMouse(bar, am.viewport().View.Bottom()-1, tcell.Button1, tcell.ModNone))
	am.HandleMouse(tcell.NewEventMouse(bar, am.viewport().View.Bottom()-1, tcell.ButtonNone, tcell.ModNone))

	if am.canvases[am.tab].Viewport().Y == 0 {
		t.Fatal("the scrollbar drag didn't scroll")
	}
	if am.tooltip != nil {
		t.Error("the tooltip survived a scrollbar drag; it now points at another column")
	}
}

// A click in a monitor narrower or shorter than the readout still shows it,
// fitted: Pin.Draw alone drew nothing, and the next click only dismissed the
// box nobody saw. One that fits is placed as Pin.Draw places it.
func TestActivityMonitorReadoutFitsASmallPanel(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h int
	}{{"roomy", 150, 40}, {"narrow", 24, 40}, {"short", 60, 10}} {
		t.Run(c.name, func(t *testing.T) {
			am := newTestActivityMonitor(c.w, c.h)
			amWithSamples(am, 30)
			amRender(am, c.w, c.h)
			hit, vp := am.canvas().PlotHits()[0], am.viewport()
			vp.X = max(0, hit.Plot.Right()-vp.View.W)
			vp.Y = max(0, hit.TimeRow.Y-vp.View.H+1)
			x, y := vp.ToScreen(hit.Plot.Right()-1, hit.Plot.Bottom()-1)
			if am.tooltip = am.pinTooltip(x, y); am.tooltip == nil {
				t.Fatal("setup: the click pinned nothing")
			}
			w, h := charts.ReadoutSize(am.tooltip.Time, am.tooltip.Rows)
			fits := w <= vp.View.W && h <= vp.View.H
			if fits != (c.name == "roomy") {
				t.Fatalf("setup: a %dx%d box in a %dx%d view", w, h, vp.View.W, vp.View.H)
			}
			canvas := am.canvas().Render()
			got, plain := core.NewBuffer(c.w, c.h), core.NewBuffer(c.w, c.h)
			am.drawTooltip(got, canvas)
			am.tooltip.Draw(plain, canvas, vp)
			if fits {
				if !slices.Equal(got.Rows(), plain.Rows()) {
					t.Error("a readout that fits was not placed as Pin.Draw places it")
				}
				return
			}
			if value := am.tooltip.Rows[0].Value; !strings.Contains(strings.Join(got.Rows(), "\n"), value+" │") {
				t.Errorf("the fitted readout does not show %q:\n%s", value, strings.Join(got.Rows(), "\n"))
			}
		})
	}
}

// A new sample pushes buckets left; the pin must keep its numbers and move with
// its column.
func TestActivityMonitorTooltipTracksItsSampleAcrossASample(t *testing.T) {
	am := newTestActivityMonitor(150, 40)
	am.app.panels.AddPanel(am) // applySample ignores an unhosted panel
	am.SetBounds(0, 0, 150, 40)
	amWithSamples(am, 30)
	amRender(am, 150, 40)

	// The rightmost column is newest; the next sample takes it and the box must
	// move.
	hit := am.canvas().PlotHits()[0]
	x := am.viewport().View.X + hit.Plot.Right() - 1 - am.canvases[am.tab].Viewport().X
	amClick(am, x, am.viewport().View.Y+hit.Plot.Y)
	if am.tooltip == nil {
		t.Fatal("no tooltip to test with")
	}
	pinned, pinnedTime, col := am.tooltip.Rows[0].Value, am.tooltip.Time, am.tooltip.Col

	am.applySample(activity.Sample{
		At:              time.Date(2026, 8, 6, 15, 33, 0, 0, time.UTC),
		BatchesSec:      9999,
		TransactionsSec: 9999,
	})
	rows := amRender(am, 150, 40) // re-resolved here, not on the sample

	if am.tooltip == nil {
		t.Fatal("the tooltip was dropped by a new sample; its own sample is still on the chart")
	}
	if got := am.tooltip.Time; got != pinnedTime {
		t.Errorf("the tooltip now names %q, want the sample it was pinned to (%q)", got, pinnedTime)
	}
	if got := am.tooltip.Rows[0].Value; got != pinned {
		t.Errorf("the tooltip reads %q, want its own sample's %q", got, pinned)
	}
	if got := am.tooltip.Col; got != col-1 {
		t.Errorf("the pinned column is %d, want %d — one left, with the sample it names", got, col-1)
	}
	if !amRowsContain(rows, am.tooltip.Rows[0].Value) {
		t.Errorf("the moved tooltip wasn't drawn: %q", am.tooltip.Rows[0].Value)
	}
}

// Once the pinned sample leaves the plot's left edge, the box closes.
func TestActivityMonitorTooltipClosesWhenItsSampleLeavesThePlot(t *testing.T) {
	am := newTestActivityMonitor(150, 40)
	am.app.panels.AddPanel(am)
	am.SetBounds(0, 0, 150, 40)
	amWithSamples(am, 30)
	amRender(am, 150, 40)

	// Pinned on the oldest drawn bucket, which only leaves once the plot is
	// full.
	base := time.Date(2026, 8, 6, 16, 0, 0, 0, time.UTC)
	n := am.canvas().PlotHits()[0].Plot.W
	for i := range n {
		am.store.Append(activity.Sample{
			At:         base.Add(time.Duration(i) * 2 * time.Second),
			BatchesSec: float64(i),
		})
	}
	am.rebuild()
	amRender(am, 150, 40)

	hit := am.canvas().PlotHits()[0]
	amClick(am, am.viewport().View.X+hit.Plot.X-am.canvases[am.tab].Viewport().X, am.viewport().View.Y+hit.Plot.Y)
	if am.tooltip == nil {
		t.Fatal("no tooltip to test with")
	}

	// One more sample: the pinned one is still stored but no longer drawn.
	am.applySample(activity.Sample{
		At:         base.Add(time.Duration(n) * 2 * time.Second),
		BatchesSec: 1,
	})
	amRender(am, 150, 40)

	if am.tooltip != nil {
		t.Errorf("the tooltip survived its sample leaving the plot; it now names %q", am.tooltip.Time)
	}
}

// A tempdb tick must not dismiss a box pinned on History.
func TestActivityMonitorATempDBTickLeavesAHistoryTooltipAlone(t *testing.T) {
	am := newTestActivityMonitor(150, 40)
	am.app.panels.AddPanel(am)
	am.SetBounds(0, 0, 150, 40)
	amWithSamples(am, 30)
	amRender(am, 150, 40)

	hit := am.canvas().PlotHits()[0]
	amClick(am, am.viewport().View.X+hit.Plot.Right()-1-am.canvases[am.tab].Viewport().X, am.viewport().View.Y+hit.Plot.Y)
	if am.tooltip == nil {
		t.Fatal("no tooltip to test with")
	}
	pinned := am.tooltip.Rows[0].Value

	am.applyTempDBSample(activity.TempDBSample{At: time.Date(2026, 8, 6, 15, 33, 0, 0, time.UTC)})
	amRender(am, 150, 40)

	if am.tooltip == nil {
		t.Fatal("a tempdb tick dismissed a tooltip pinned on History")
	}
	if got := am.tooltip.Rows[0].Value; got != pinned {
		t.Errorf("a tempdb tick moved a History tooltip from %q to %q", pinned, got)
	}
}

// Nor an activity tick one pinned on TempDB.
func TestActivityMonitorAnActivityTickLeavesATempDBTooltipAlone(t *testing.T) {
	am := newTestActivityMonitor(150, 40)
	am.app.panels.AddPanel(am)
	am.SetBounds(0, 0, 150, 40)
	amWithTempDBSamples(am, 6)
	am.setTab(amTabTempDB)
	amRender(am, 150, 40)

	if len(am.canvas().PlotHits()) == 0 {
		t.Fatal("the TempDB tab recorded no chart hits to click")
	}
	hit := am.canvas().PlotHits()[0]
	amClick(am, am.viewport().View.X+hit.Plot.Right()-1-am.canvases[am.tab].Viewport().X, am.viewport().View.Y+hit.Plot.Y-am.canvases[am.tab].Viewport().Y)
	if am.tooltip == nil {
		t.Fatal("no tooltip to test with")
	}
	pinned := am.tooltip.Rows[0].Value

	am.applySample(activity.Sample{
		At:              time.Date(2026, 8, 6, 20, 5, 30, 0, time.UTC),
		BatchesSec:      9999,
		TransactionsSec: 9999,
	})
	amRender(am, 150, 40)

	if am.tooltip == nil {
		t.Fatal("an activity tick dismissed a tooltip pinned on TempDB")
	}
	if got := am.tooltip.Rows[0].Value; got != pinned {
		t.Errorf("an activity tick moved a TempDB tooltip from %q to %q", pinned, got)
	}
}

// A tooltip reports the sample under the pointer, not the newest.
func TestActivityMonitorTooltipNamesTheClickedSample(t *testing.T) {
	am := newTestActivityMonitor(150, 40)
	amWithSamples(am, 30)
	amRender(am, 150, 40)

	hit := am.canvas().PlotHits()[0]
	newest := am.pinTooltip(am.viewport().View.X+hit.Plot.Right()-1-am.canvases[am.tab].Viewport().X, am.viewport().View.Y+hit.Plot.Y)
	older := am.pinTooltip(am.viewport().View.X+hit.Plot.Right()-6-am.canvases[am.tab].Viewport().X, am.viewport().View.Y+hit.Plot.Y)
	if newest == nil || older == nil {
		t.Fatal("a column inside the plot produced no tooltip")
	}
	if newest.Time == older.Time {
		t.Errorf("both columns reported %q; the tooltip isn't reading the clicked bucket", newest.Time)
	}
}

// The pin names its moment on the chart's time axis, whose other labels are
// ages.
func TestActivityMonitorTooltipCallsOutItsTimeOnTheAxis(t *testing.T) {
	am := newTestActivityMonitor(150, 40)
	amWithSamples(am, 200) // enough to fill the plot out to its left edge
	amRender(am, 150, 40)

	hit := am.canvas().PlotHits()[0]
	if hit.TimeRow.H == 0 {
		t.Fatal("the chart recorded no time-axis row to call out on")
	}
	// Near the plot's left, where the box sits clear of the callout.
	amClick(am, am.viewport().View.X+hit.Plot.X+5-am.canvases[am.tab].Viewport().X, am.viewport().View.Y+hit.Plot.Y)
	if am.tooltip == nil {
		t.Fatal("no tooltip to test with")
	}
	rows := amRender(am, 150, 40)

	_, y := am.viewport().ToScreen(0, hit.TimeRow.Y)
	if y < 0 || y >= len(rows) {
		t.Fatalf("the time-axis row is off screen at y=%d", y)
	}
	if !strings.Contains(rows[y], am.tooltip.Time) {
		t.Errorf("the time axis reads %q, want the pinned %q called out on it", rows[y], am.tooltip.Time)
	}
}

// The memory composition bar answers clicks too (its legend lacks megabytes).
// It plots one instant, so every column reports the same components.
func TestActivityMonitorMemoryCompositionClickPinsATooltip(t *testing.T) {
	am := newTestActivityMonitor(150, 40)
	am.store.Append(activity.Sample{
		At:                  time.Date(2026, 8, 6, 15, 32, 45, 0, time.UTC),
		TotalServerMemoryMB: 4096,
		Detail: &activity.SampleDetail{Memory: []activity.MemoryComponent{
			{Name: "Buffer", MB: 3000},
			{Name: "Stolen Buffer", MB: 800},
			{Name: "Plan (SQL)", MB: 296},
		}},
	})
	am.act.sampleTime = "15:32:45"
	am.rebuild()
	am.setTab(amTabSample)
	amRender(am, 150, 40)

	if len(am.canvas().PlotHits()) != 1 {
		t.Fatalf("the Sample tab reported %d chart hits, want the composition bar", len(am.canvas().PlotHits()))
	}
	hit := am.canvas().PlotHits()[0]
	y := am.viewport().View.Y + hit.Plot.Y - am.canvases[amTabSample].Viewport().Y
	for _, dx := range []int{0, hit.Plot.W / 2, hit.Plot.W - 1} {
		tip := am.pinTooltip(am.viewport().View.X+hit.Plot.X+dx-am.canvases[amTabSample].Viewport().X, y)
		if tip == nil {
			t.Fatalf("column %d of the composition bar produced no tooltip", dx)
		}
		if tip.Time != "15:32:45" {
			t.Errorf("tooltip names sample %q, want the newest sample", tip.Time)
		}
		if len(tip.Rows) != 3 || tip.Rows[0].Label != "Buffer" {
			t.Errorf("tooltip rows = %+v, want one per memory component", tip.Rows)
		}
	}
}

// amWithTempDBSamples fills the tempdb store.
func amWithTempDBSamples(am *ActivityMonitor, n int) {
	start := time.Date(2026, 8, 6, 20, 0, 0, 0, time.UTC)
	for i := range n {
		s := activity.TempDBSample{
			At: start.Add(time.Duration(i) * 30 * time.Second),
			Space: activity.TempDBSpace{
				VersionStoreMB: float64(i), UserObjectMB: 2, InternalObjectMB: 1,
				MixedExtentMB: 1, FreeMB: 100, TotalMB: float64(104 + i),
			},
			Files: []activity.TempDBFile{
				{FileID: 1, Name: "tempdev", Type: "ROWS", SizeMB: 72, UsedMB: 4},
				{FileID: 3, Name: "tempdev2", Type: "ROWS", SizeMB: 72, UsedMB: 1},
				{FileID: 2, Name: "templog", Type: "LOG", SizeMB: 8, UsedMB: 6},
			},
			Sessions: []activity.TempDBSession{
				{SessionID: 57, Host: "APP01", Program: "loadtest", Login: "sa", UserMB: 3, InternalMB: 1, TotalMB: 4},
			},
			ActiveTempTables: float64(8 + i),
			Cores:            2,
		}
		s.Objects[activity.TempDBUserTemp] = activity.TempDBObjects{
			Kind: activity.TempDBUserTemp, Count: 8, ReservedMB: 0.5,
		}
		am.tdStore.Append(s)
	}
	am.td.sampleTime = "20:05:00"
	am.tempdb = am.buildTempDBView()
}

func TestActivityMonitorTempDBTabDrawsItsSections(t *testing.T) {
	am := newTestActivityMonitor(160, 45)
	amWithTempDBSamples(am, 6)
	am.setTab(amTabTempDB)
	rows := amRender(am, 160, 45)

	for _, want := range []string{"TEMPDB SPACE", "TEMPDB ACTIVITY", "Version store MB"} {
		if !amRowsContain(rows, want) {
			t.Errorf("the TempDB tab is missing %q", want)
		}
	}
}

// The log file's bar is labelled as the log and drawn with its used space.
func TestTempDBFileBarsMarkTheLog(t *testing.T) {
	am := newTestActivityMonitor(160, 45)
	amWithTempDBSamples(am, 1)
	latest, _ := am.tdStore.Latest()
	bars := tempdbFileBars(latest)
	if len(bars) != 3 {
		t.Fatalf("got %d file bars, want 3", len(bars))
	}
	if bars[0].Label != "tempdev" || bars[2].Label != "templog (log)" {
		t.Errorf("labels = %q, %q; want the data file plain and the log marked", bars[0].Label, bars[2].Label)
	}
	if bars[2].Short != "templog" || bars[2].Parts[0].Value != 6 || bars[2].Parts[1].Value != 2 {
		t.Errorf("log bar = %+v, want 6 MB used of 8", bars[2])
	}
}

func TestActivityMonitorTempDBManyFilesKeepTheLastSessionReachable(t *testing.T) {
	am := newTestActivityMonitor(160, 45)
	am.app.panels.AddPanel(am)
	am.SetBounds(0, 0, 160, 45)
	amWithTempDBSamples(am, 1)
	sample, _ := am.tdStore.Latest()
	sample.At = sample.At.Add(30 * time.Second)
	sample.Files = make([]activity.TempDBFile, maxFileBars+1)
	for i := range sample.Files {
		sample.Files[i] = activity.TempDBFile{Name: fmt.Sprintf("file-%02d", i), Type: "ROWS", SizeMB: 64}
	}
	sample.Sessions = make([]activity.TempDBSession, maxSessionRows)
	for i := range sample.Sessions {
		sample.Sessions[i] = activity.TempDBSession{SessionID: 70 + i, Program: fmt.Sprintf("p21-row-%02d", i), UserMB: 1, TotalMB: 1}
	}
	am.applyTempDBSample(sample)
	am.setTab(amTabTempDB)
	amRender(am, 160, 45)
	if !amRowsContain(am.canvas().Buffer().Rows(), "Showing 12 of 13 files.") {
		t.Fatal("the bounded file projection silently omitted files")
	}
	amKey(am, tcell.KeyEnd)
	if !amRowsContain(amRender(am, 160, 45), "p21-row-09") {
		t.Fatal("expanded file content pushed the last session outside the scrollable canvas")
	}
	sample.At = sample.At.Add(30 * time.Second)
	sample.Files = sample.Files[:2]
	sample.Sessions = nil
	am.applyTempDBSample(sample)
	rows := amRender(am, 160, 45)
	if amRowsContain(rows, "p21-row-") || !amRowsContain(rows, "No session is holding tempdb space.") {
		t.Fatal("shrinking file content retained stale rows or lost the empty-session readout")
	}
}

func TestTempDBFileAdviceReportsTheCapWithoutLosingConfigurationWarnings(t *testing.T) {
	sample := activity.TempDBSample{Cores: 8}
	for i := range maxFileBars + 1 {
		sample.Files = append(sample.Files, activity.TempDBFile{Name: fmt.Sprint(i), Type: "LOG", SizeMB: 64})
	}
	if got := tempdbFileAdvice(sample); got != "Showing 12 of 13 files." {
		t.Fatalf("omitted files without data-file advice = %q", got)
	}
	sample.Files[0].Type = "ROWS"
	if got := tempdbFileAdvice(sample); !strings.Contains(got, "Showing 12 of 13") ||
		!strings.Contains(got, "1 data files for 8 cores") {
		t.Fatalf("cap hid the existing file-count warning: %q", got)
	}
	sample.Cores = 1
	sample.Files[1].Type, sample.Files[1].SizeMB = "ROWS", 128
	if got := tempdbFileAdvice(sample); !strings.Contains(got, "Showing 12 of 13") ||
		!strings.Contains(got, "not all the same size") {
		t.Fatalf("cap hid the existing size warning: %q", got)
	}
}

// The TempDB tab's rate and Pause move only its own collector.
func TestActivityMonitorTempDBHasItsOwnRateAndPause(t *testing.T) {
	am := newTestActivityMonitor(160, 45)
	am.setTab(amTabTempDB)

	if am.td.rate() != 30*time.Second {
		t.Errorf("TempDB opens at %v, want the 30s default", am.td.rate())
	}
	if !amRune(am, '-') || am.td.rate() != 60*time.Second {
		t.Errorf("'-' left the TempDB rate at %v, want 60s", am.td.rate())
	}
	if am.act.rate() != amRates[defaultRateIdx] {
		t.Errorf("changing the TempDB rate moved the activity rate to %v", am.act.rate())
	}
	if !amRune(am, 'p') || !am.td.paused {
		t.Error("'p' did not pause the TempDB collector")
	}
	if am.act.paused {
		t.Error("pausing TempDB also paused the activity collector")
	}
	// Past the end of the list is a no-op, not a wrap.
	if amRune(am, '-') {
		t.Error("'-' at the slowest rate was accepted")
	}
}

// The TempDB tab scrolls and pins tooltips.
func TestActivityMonitorTempDBScrollsAndPinsATooltip(t *testing.T) {
	am := newTestActivityMonitor(160, 45)
	amWithTempDBSamples(am, 6)
	am.setTab(amTabTempDB)
	amRender(am, 160, 45)

	if !amKey(am, tcell.KeyDown) || am.canvases[amTabTempDB].Viewport().Y == 0 {
		t.Fatal("the TempDB tab did not scroll")
	}
	am.panned(am.viewport().ScrollTo(0, 0))
	amRender(am, 160, 45)

	if len(am.canvas().PlotHits()) == 0 {
		t.Fatal("the TempDB tab reported no chart hits")
	}
	hit := am.canvas().PlotHits()[0]
	mx := hit.Plot.Right() - 1 + am.viewport().View.X
	my := hit.Plot.Y + 1 + am.viewport().View.Y
	amClick(am, mx, my)
	if am.tooltip == nil {
		t.Fatal("clicking a TempDB chart pinned no tooltip")
	}
	if am.tooltip.Time != "20:02:30" {
		t.Errorf("tooltip names sample %q, want the newest tempdb sample", am.tooltip.Time)
	}
}

// hostedActivityMonitor is a hosted panel, as panelHosted requires for
// collector callbacks.
func hostedActivityMonitor(t *testing.T) *ActivityMonitor {
	t.Helper()
	a := newTestApp()
	am := NewActivityMonitor(a, &db.ServerConn{Opts: config.Connection{Server: "SQLDEMO01"}})
	a.panels.AddPanel(am)
	am.SetBounds(0, 0, 100, 30)
	return am
}

// Run returns three ways but reports only ErrNoPermission via onError; the
// panel must still stop claiming to collect.
func TestActivityMonitorCollectorStoppedClearsCollecting(t *testing.T) {
	am := hostedActivityMonitor(t)
	c := activity.NewCollector(nil, nil, nil)
	am.act.runner, am.act.started, am.act.collecting, am.act.status = c, true, true, ""

	am.feedStopped(&am.act, c)

	if am.act.collecting {
		t.Fatal("the panel still reports collecting after Run returned")
	}
	if am.act.status != collectionStoppedStatus {
		t.Errorf("status = %q, want %q for a Run that returned without reporting why", am.act.status, collectionStoppedStatus)
	}
	if got := am.tools.FittedText(am.toolRect, am.collectionStatus(), am.tab.fabricTab()); got != collectionStoppedStatus {
		t.Errorf("collector message = %q, want %q", got, collectionStoppedStatus)
	}
}

// A reported error is the better message; the silent exit mustn't overwrite it.
func TestActivityMonitorCollectorStoppedKeepsAReportedError(t *testing.T) {
	am := hostedActivityMonitor(t)
	c := activity.NewCollector(nil, nil, nil)
	am.act.runner, am.act.started, am.act.collecting = c, true, true
	am.feedError(&am.act, errors.New("read DMVs: connection reset"))

	am.feedStopped(&am.act, c)

	if am.act.status != "read DMVs: connection reset" {
		t.Errorf("status = %q, want the error the collector reported", am.act.status)
	}
}

// After Retry, the old goroutine's stopped-callback must not mark the new
// collector stopped.
func TestActivityMonitorStaleStoppedCallbackIgnored(t *testing.T) {
	am := hostedActivityMonitor(t)
	old := activity.NewCollector(nil, nil, nil)
	am.act.runner, am.act.started, am.act.collecting = activity.NewCollector(nil, nil, nil), true, true

	am.feedStopped(&am.act, old)

	if !am.act.collecting {
		t.Error("the previous collector's stopped-callback stopped the current one")
	}
}

// A stopped collector's Pause does nothing, so the toolbar offers Retry.
func TestActivityMonitorOffersRetryWhenStopped(t *testing.T) {
	am := hostedActivityMonitor(t)
	c := activity.NewCollector(nil, nil, nil)
	am.act.runner, am.act.started, am.act.collecting = c, true, true
	am.buildTools()
	if amToolLabelled(am, "Retry") != nil {
		t.Fatal("a running collector offered Retry")
	}

	am.feedStopped(&am.act, c)

	retry := amToolLabelled(am, "Retry")
	if retry == nil {
		t.Fatal("a stopped collector offered no Retry")
	}
	if amToolLabelled(am, "Pause") != nil {
		t.Error("a stopped collector still offers Pause, whose sends it drops")
	}
	// feedConn is nil here, so restart is a no-op; this pins that the control
	// is live.
	retry.Action()
}

func amToolLabelled(am *ActivityMonitor, label string) *controls.ToolCell {
	for i := range am.tools.Cells {
		if am.tools.Cells[i].Label == label {
			return &am.tools.Cells[i]
		}
	}
	return nil
}

// deadSource fails the permission prologue, as a server that can't be reached
// does, so Run returns before its first tick. Any other reading would panic on
// the nil embedded Source, which is the point: none must be attempted.
type deadSource struct{ activity.Source }

func (deadSource) CanReadServerActivity(context.Context) (bool, error) {
	return false, errors.New("tui_test: no connection")
}

// A returning Run must reach the panel: drives the real collector against a
// dead source and drains postAndWake's queue.
func TestActivityMonitorLearnsARunReturned(t *testing.T) {
	am := hostedActivityMonitor(t)

	c := activity.NewCollector(deadSource{}, nil,
		func(err error) { am.app.postAndWake(func() { am.feedError(&am.act, err) }) })
	am.act.runner, am.act.started, am.act.collecting = c, true, true

	am.runFeed(&am.act, c, context.Background(), time.Second)
	am.app.drainPending()

	if am.act.collecting {
		t.Fatal("the panel still reports collecting after the collector's Run returned")
	}
	if am.act.status == "" {
		t.Error("nothing was reported about why collection stopped")
	}
}

// Every control is drawn or in the More menu at every width; none has a key
// binding, so a zero-rect control would be unreachable.
func TestNoActivityMonitorToolbarControlIsUnreachableAtAnyWidth(t *testing.T) {
	sawOverflow := false
	// Every tab an Azure connection offers (a superset of on-premises);
	// Instance has its own rate selector.
	for _, tab := range newAzureActivityMonitor(t, 100, 30).visibleTabs() {
		for w := 20; w <= 120; w++ {
			am := newAzureActivityMonitor(t, w, 30)
			am.setTab(tab)

			inMenu := map[int]bool{}
			for _, i := range am.tools.Hidden {
				inMenu[i] = true
			}
			for i, tb := range am.tools.Cells {
				if tb.Rect.IsZero() != inMenu[i] {
					t.Fatalf("tab %d width %d: control %d (%q) is neither drawn nor in the More menu",
						tab, w, i, tb.Label)
				}
			}
			if len(am.tools.Hidden) == 0 {
				continue
			}
			sawOverflow = true
			if am.tools.More.Rect.IsZero() && w > 12 {
				t.Fatalf("tab %d width %d: the row hides %d controls with no More cell to reach them",
					tab, w, len(am.tools.Hidden))
			}
			if !am.tools.More.Rect.IsZero() && am.tools.More.Rect.Right() > am.rect.Right() {
				t.Fatalf("tab %d width %d: the More cell runs past the pane", tab, w)
			}
			// The hidden set must be the row's tail.
			want := len(am.tools.Cells) - len(am.tools.Hidden)
			for n, i := range am.tools.Hidden {
				if i != want+n {
					t.Fatalf("tab %d width %d: hidden controls %v are not the row's tail starting at %d",
						tab, w, am.tools.Hidden, want)
				}
			}
		}
	}
	if !sawOverflow {
		t.Fatal("nothing overflowed at any width, so this proves nothing")
	}
}

// End to end: Pause off the row, More on it, and the menu entry pauses the
// feed.
func TestTheActivityMonitorOverflowMenuRunsTheHiddenControl(t *testing.T) {
	am := newTestActivityMonitor(40, 30)
	pause := len(am.tools.Cells) - 1
	if !am.tools.Cells[pause].Rect.IsZero() {
		t.Fatal("Pause still fits at 40 columns, so this proves nothing")
	}
	if am.tools.More.Rect.IsZero() {
		t.Fatal("no More cell to reach it through")
	}

	// Press the More cell.
	press := tcell.NewEventMouse(am.tools.More.Rect.X+1, am.tools.More.Rect.Y, tcell.Button1, 0)
	if !am.HandleMouse(press) {
		t.Fatal("the More cell did not take the press")
	}
	chooseMenuItem(t, am.app, "Pause")

	if !am.feed().paused {
		t.Error("choosing Pause from the More menu did not pause the feed")
	}
}

func TestActivityChoicesRefreshSilentlyAndRetireOnFeedRoundTrip(t *testing.T) {
	am := newTestActivityMonitor(240, 30)
	defer am.Close()
	am.SetActive(true)
	amRender(am, 240, 30)
	before := am.tools.Cells[0].Action
	am.act.rateIdx = 2
	amRender(am, 240, 30)
	if !am.tools.Cells[2].Selected || am.tools.Cells[0].Selected || am.act.rateIdx != 2 {
		t.Fatal("accepted rate did not refresh silently")
	}
	before()
	if am.act.rateIdx != 0 {
		t.Fatal("an ordinary draw retired a same-source action")
	}
	am.setRate(2)
	old := am.tools.Cells[0].Action
	am.setTab(amTabTempDB)
	am.setTab(amTabHistory)
	old()
	if am.act.rateIdx != 2 {
		t.Fatal("an action survived leaving and returning to its feed")
	}
	amRender(am, 240, 30)
	am.SetActive(false)
	am.SetActive(true)
	old = am.tools.Cells[0].Action
	old()
	if am.act.rateIdx != 2 {
		t.Fatal("an action survived losing ownership")
	}
	amRender(am, 240, 30)
	cell := am.tools.Cells[0].Rect
	am.HandleMouse(tcell.NewEventMouse(cell.X+1, cell.Y, tcell.Button1, 0))
	am.HandleMouse(tcell.NewEventMouse(cell.X+1, cell.Y, tcell.ButtonNone, 0))
	if am.act.rateIdx != 0 {
		t.Fatal("fresh rate click failed after source and owner replacement")
	}
}

// The selected rate must stay marked inside the menu; it's the only indication
// of which rate is in force.
func TestTheActivityMonitorOverflowMenuMarksTheRateInForce(t *testing.T) {
	am := newTestActivityMonitor(30, 30)
	am.setRate(2) // "5 s"
	if len(am.tools.Hidden) == 0 {
		t.Fatal("nothing overflowed at 30 columns, so this proves nothing")
	}
	am.tools.OverflowMenu(am.app.contextMenu, am.rect)

	var found bool
	for _, it := range am.app.contextMenu.Items() {
		if strings.Contains(it.Label, "5 s") {
			found = true
			if !strings.HasPrefix(it.Label, controls.ChoiceMark) {
				t.Errorf("the rate in force reads %q in the More menu, want it bulleted", it.Label)
			}
		}
	}
	if !found {
		t.Fatalf("the rate in force is not in the More menu; it holds %v", am.app.contextMenu.Items())
	}
}

// On an idle server every database file is 0 MB/sec; the I/O panel must name
// the same three on every refresh, whatever order the sample arrived in.
func TestTopDatabasesIsStableOnTiedThroughput(t *testing.T) {
	idle := []activity.FileIO{
		{Database: "tempdb"}, {Database: "master", IsLog: true}, {Database: "msdb"},
		{Database: "model", IsLog: true}, {Database: "master"}, {Database: "tempdb", IsLog: true},
		{Database: "model"}, {Database: "msdb", IsLog: true},
	}
	want := []string{"master", "master (log)", "model"}
	for i := range 20 {
		shuffled := slices.Clone(idle)
		rand.New(rand.NewPCG(uint64(i), 0)).Shuffle(len(shuffled), func(a, b int) {
			shuffled[a], shuffled[b] = shuffled[b], shuffled[a]
		})
		var got []string
		for _, io := range topDatabases(shuffled, maxIOBars) {
			got = append(got, io.Label())
		}
		if !slices.Equal(got, want) {
			t.Fatalf("shuffle %d: top databases = %v, want %v", i, got, want)
		}
	}

	// Throughput still ranks first.
	busy := slices.Clone(idle)
	busy[2].WriteMBSec = 5 // msdb
	if got := topDatabases(busy, maxIOBars)[0].Label(); got != "msdb" {
		t.Errorf("busiest = %q, want msdb", got)
	}
}
