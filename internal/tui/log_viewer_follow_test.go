package tui

import (
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/core"
)

func followRead(rows ...[]driver.Value) fakeResponse {
	return fakeResponse{match: "xp_readerrorlog", cols: 3, rows: rows}
}

// newFollowViewer is a viewer following the current log, whose two entries it has
// read. The timer is far off; tests take the steps.
func newFollowViewer(t *testing.T) (*App, *LogViewer, *gFake) {
	t.Helper()
	a := newTestApp()
	sc, inst := newGLogConn(t, rotationListing("08/20/2026  09:00"),
		followRead(mergeTestEntry(10, 0, "one"), mergeTestEntry(10, 1, "two")))
	a.connections = append(a.connections, sc)
	lv := NewLogViewer(a, sc, gosmo.ErrorLogSQLServer, 0)
	a.panels.AddPanel(lv)
	t.Cleanup(lv.Close)
	lv.SetBounds(0, 0, 200, 30)
	lv.Load()
	drainUntil(t, a, func() bool { return !lv.busy }, "the first read")
	lv.follow = true
	return a, lv, inst
}

func nextFollowRead(inst *gFake, rows ...[]driver.Value) {
	inst.Rescript(append([]fakeResponse{rotationListing("08/20/2026  09:00"), followRead(rows...)}, logViewerQuiet()...))
}

func followStepNow(t *testing.T, a *App, lv *LogViewer) {
	t.Helper()
	gen := lv.followGen
	lv.followStep()
	drainUntil(t, a, func() bool { return lv.followGen != gen || lv.deferred != nil }, "the follow read")
}

func logTexts(lv *LogViewer) []string {
	var out []string
	for _, r := range lv.shown {
		out = append(out, r.entry.Text)
	}
	return out
}

// An entry's time is not unique, and neither is the whole entry: the held one of
// 10:01 comes back with a twin and a neighbour of the same moment.
func TestLogViewerFollowAddsOnlyWhatIsNew(t *testing.T) {
	a, lv, inst := newFollowViewer(t)
	nextFollowRead(inst, mergeTestEntry(10, 1, "two"), mergeTestEntry(10, 1, "two"), mergeTestEntry(10, 1, "three"), mergeTestEntry(10, 2, "four"))
	followStepNow(t, a, lv)
	if got := logTexts(lv); !slices.Equal(got, []string{"four", "two", "two", "three", "one"}) {
		t.Fatalf("shown %q", got)
	}
	if lv.Grid.SelectedRow() != 0 || !strings.Contains(lv.Grid.Status(), "5 entries — following") {
		t.Errorf("cursor %d, status %q", lv.Grid.SelectedRow(), lv.Grid.Status())
	}
	reads := inst.Reads("xp_readerrorlog 0, 1, @p1")
	if len(reads) != 1 {
		t.Errorf("the follow read was not bounded by time: %q", inst.Reads("xp_readerrorlog"))
	}

	// Off the newest, the cursor stays on its entry.
	lv.Grid.SetSelectedRow(3)
	nextFollowRead(inst, mergeTestEntry(10, 2, "four"), mergeTestEntry(10, 3, "five"))
	followStepNow(t, a, lv)
	if r, _ := lv.selectedLogRow(); r.entry.Text != "three" || len(lv.shown) != 6 {
		t.Errorf("cursor on %q of %q", r.entry.Text, logTexts(lv))
	}
}

// The server ends the file's last entry with a line break, and no longer once
// another follows it. Compared as read, every step took the log for recycled.
func TestLogViewerFollowKnowsTheLastEntryAgain(t *testing.T) {
	a, lv, inst := newFollowViewer(t)
	nextFollowRead(inst, mergeTestEntry(10, 1, "two"), mergeTestEntry(10, 2, "three\r\n"))
	followStepNow(t, a, lv)
	nextFollowRead(inst, mergeTestEntry(10, 2, "three"), mergeTestEntry(10, 3, "four\r\n"))
	followStepNow(t, a, lv)
	if len(lv.shown) != 4 || lv.busy || strings.Contains(a.statusText, "recycled") {
		t.Errorf("shown %q, busy %v, status %q", logTexts(lv), lv.busy, a.statusText)
	}
}

// The log only grows, so a held entry missing from the read means a new file.
func TestLogViewerFollowReadsARecycledLogWhole(t *testing.T) {
	a, lv, inst := newFollowViewer(t)
	nextFollowRead(inst, mergeTestEntry(11, 0, "new log"))
	lv.followStep()
	drainUntil(t, a, func() bool { return slices.Equal(logTexts(lv), []string{"new log"}) && !lv.busy }, "the new log")
	if !lv.follow || !strings.Contains(a.statusText, "recycled") {
		t.Errorf("follow %v, status %q", lv.follow, a.statusText)
	}
}

// The panel's own recycle latches busy until it is done, and a follow read out
// meanwhile must not start a Refresh, whose end would release the latch.
func TestLogViewerFollowLeavesARecycleAlone(t *testing.T) {
	a, lv, inst := newFollowViewer(t)
	nextFollowRead(inst, mergeTestEntry(11, 0, "new log"))
	lv.busy = true
	followStepNow(t, a, lv)
	if !lv.busy || !lv.follow || len(lv.entries) != 2 {
		t.Errorf("busy %v, follow %v, %d entries", lv.busy, lv.follow, len(lv.entries))
	}
}

func TestLogViewerFollowStops(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		do           func(*testing.T, *App, *LogViewer, *gFake)
	}{
		{"on a failed read", "Follow stopped: ", func(t *testing.T, a *App, lv *LogViewer, inst *gFake) {
			inst.Rescript([]fakeResponse{{match: "xp_readerrorlog", err: errors.New("the connection broke")}})
			followStepNow(t, a, lv)
			if len(lv.entries) != 2 {
				t.Errorf("%d entries, want the ones read before kept", len(lv.entries))
			}
		}},
		{"on an archive", "", func(t *testing.T, a *App, lv *LogViewer, _ *gFake) { lv.ShowLog(gosmo.ErrorLogSQLServer, 1) }},
		{"on a merged selection", "", func(t *testing.T, a *App, lv *LogViewer, _ *gFake) { lv.ShowLogs(gosmo.ErrorLogSQLServer, bothFiles()) }},
		{"on the mail log", "", func(t *testing.T, a *App, lv *LogViewer, _ *gFake) { lv.ShowLog(gosmo.ErrorLogDatabaseMail, 0) }},
		{"on a search that ends", "", func(t *testing.T, a *App, lv *LogViewer, _ *gFake) {
			lv.search.To = time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
			lv.Load()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, lv, inst := newFollowViewer(t)
			tc.do(t, a, lv, inst)
			drainUntil(t, a, func() bool { return !lv.busy }, "the read")
			if lv.follow || !strings.Contains(lv.Grid.Status(), tc.status) || strings.Contains(lv.Grid.Status(), "following") {
				t.Errorf("follow %v, status %q", lv.follow, lv.Grid.Status())
			}
		})
	}
}

// Following an archive goes to the log being written.
func TestLogViewerFollowFromAnArchive(t *testing.T) {
	a, lv, _ := newFollowViewer(t)
	lv.ShowLog(gosmo.ErrorLogSQLServer, 1)
	drainUntil(t, a, func() bool { return !lv.busy }, "the archive")
	lv.HandleKey(tcell.NewEventKey(tcell.KeyRune, "f", 0))
	drainUntil(t, a, func() bool { return !lv.busy }, "the current log")
	if !lv.follow || lv.sel[0].Num != 0 {
		t.Errorf("follow %v on %v", lv.follow, lv.sel)
	}
}

func TestLogViewerFollowRefusesAMergedSelection(t *testing.T) {
	a, lv, _ := newFollowViewer(t)
	lv.ShowLogs(gosmo.ErrorLogSQLServer, bothFiles())
	drainUntil(t, a, func() bool { return !lv.busy }, "the read")
	lv.HandleKey(tcell.NewEventKey(tcell.KeyRune, "f", 0))
	if lv.follow || !strings.Contains(lv.Grid.Status(), "merged selection") {
		t.Errorf("follow %v, status %q", lv.follow, lv.Grid.Status())
	}
}

func TestLogViewerFollowDropsTheOldest(t *testing.T) {
	a, lv, inst := newFollowViewer(t)
	lv.keep = 3
	nextFollowRead(inst, mergeTestEntry(10, 1, "two"), mergeTestEntry(10, 2, "three"), mergeTestEntry(10, 3, "four"))
	followStepNow(t, a, lv)
	if got := logTexts(lv); !slices.Equal(got, []string{"four", "three", "two"}) || !strings.Contains(lv.Grid.Status(), "oldest 1 dropped") {
		t.Errorf("shown %q, status %q", got, lv.Grid.Status())
	}
}

// New rows end a drag and close the popup, so a read landing under one waits.
func TestLogViewerFollowWaitsForGestureAndPopup(t *testing.T) {
	for _, tc := range []struct {
		name        string
		start, stop func(*LogViewer)
	}{
		{"splitter drag",
			func(lv *LogViewer) {
				lv.HandleMouse(tcell.NewEventMouse(4, lv.Splitter.SplitPos(), tcell.Button1, 0))
			},
			func(lv *LogViewer) { lv.HandleMouse(tcell.NewEventMouse(4, 5, tcell.ButtonNone, 0)) }},
		{"blur",
			func(lv *LogViewer) {
				lv.HandleMouse(tcell.NewEventMouse(4, lv.Splitter.SplitPos(), tcell.Button1, 0))
			},
			func(lv *LogViewer) { lv.SetActive(false) }},
		{"popup",
			func(lv *LogViewer) { lv.Grid.ShowValue() },
			func(lv *LogViewer) { lv.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, lv, inst := newFollowViewer(t)
			lv.SetActive(true)
			tc.start(lv)
			nextFollowRead(inst, mergeTestEntry(10, 1, "two"), mergeTestEntry(10, 2, "three"))
			followStepNow(t, a, lv)
			if len(lv.entries) != 2 || lv.deferred == nil {
				t.Fatalf("%d entries during it, deferred %v", len(lv.entries), lv.deferred != nil)
			}
			tc.stop(lv)
			if len(lv.entries) != 3 || lv.deferred != nil || !lv.follow {
				t.Errorf("after it: %d entries, deferred %v, follow %v", len(lv.entries), lv.deferred != nil, lv.follow)
			}
		})
	}
}

// Follow stops itself: a press on the "Follow: On" still painted must not start
// it again.
func TestLogViewerStaleFollowPress(t *testing.T) {
	a, lv, _ := newFollowViewer(t)
	s := core.NewBuffer(200, 30)
	lv.Draw(s)
	lv.stopFollow()
	press := func() {
		r := lv.Tools.Cells[logToolFollow].Rect
		if r.IsZero() {
			t.Fatal("Follow is not on the toolbar at width 200")
		}
		lv.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.Button1, 0))
		lv.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.ButtonNone, 0))
	}
	press()
	if lv.follow {
		t.Error("a press on the stale Follow: On started it again")
	}
	lv.Draw(s)
	press()
	if !lv.follow {
		t.Error("a press on Follow: Off as drawn did not start it")
	}
	gen := lv.followGen
	drainUntil(t, a, func() bool { return lv.followGen != gen }, "the follow read")
}
