package tui

import (
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/controls"
)

// log_viewer_rotation_test.go covers a log cycled outside gossms (a restart, an
// Agent job, another client): every archive is renumbered, so a number picked
// from the old list names another file.

// rotationListing is an enumeration of a current log and the given archives,
// newest first.
func rotationListing(archives ...string) fakeResponse {
	rows := [][]driver.Value{{int64(0), "08/21/2026  09:00", int64(4096)}}
	for i, date := range archives {
		rows = append(rows, []driver.Value{int64(i + 1), date, int64(8192)})
	}
	return fakeResponse{match: "sp_enumerrorlogs", cols: 3, rows: rows}
}

func rotationRead() fakeResponse {
	return fakeResponse{match: "xp_readerrorlog", cols: 3, rows: [][]driver.Value{
		mergeTestEntry(10, 0, "an entry"),
	}}
}

// newRotationViewer is a viewer on the current log with two archives listed.
func newRotationViewer(t *testing.T) (*App, *LogViewer, *gFake) {
	t.Helper()
	a := newTestApp()
	sc, inst := newGLogConn(t, rotationListing("08/20/2026  09:00", "08/19/2026  09:00"), rotationRead())
	a.connections = append(a.connections, sc)
	lv := NewLogViewer(a, sc, gosmo.ErrorLogSQLServer, 0)
	a.panels.AddPanel(lv)
	lv.Load()
	drainUntil(t, a, func() bool { return !lv.busy }, "the first read")
	return a, lv, inst
}

// rotate scripts the listing after one external cycle.
func rotate(inst *gFake) {
	inst.Rescript(append([]fakeResponse{
		rotationListing("08/21/2026  08:59", "08/20/2026  09:00", "08/19/2026  09:00"), rotationRead(),
	}, logViewerQuiet()...))
}

// wantRotationRefused asserts no archive was read, the list is the new one and
// the panel says to pick again.
func wantRotationRefused(t *testing.T, lv *LogViewer, inst *gFake) {
	t.Helper()
	if got := inst.Reads("xp_readerrorlog 1, 1"); len(got) != 0 {
		t.Errorf("read the renumbered archive: %q", got)
	}
	if len(lv.entries) != 0 {
		t.Errorf("the grid holds %d entries of a file nobody picked", len(lv.entries))
	}
	if got := lv.Grid.Status(); !strings.Contains(got, "pick") {
		t.Errorf("status = %q, want it to ask for another pick", got)
	}
	if got := len(lv.files[gosmo.ErrorLogSQLServer]); got != 4 {
		t.Errorf("the file list has %d files, want the 4 of the fresh enumeration", got)
	}
	if len(lv.sel) != 1 || lv.sel[0].Num != 0 {
		t.Errorf("sel = %v, want the current log alone", lv.sel)
	}
}

func TestLogViewerRefusesAnArchiveRenumberedSinceItWasListed(t *testing.T) {
	a, lv, inst := newRotationViewer(t)
	lv.showLogFileMenu()
	rotate(inst)
	chooseMenuItem(t, a, "Archive #1")
	drainUntil(t, a, func() bool { return !lv.busy }, "the refused read")
	wantRotationRefused(t, lv, inst)

	// The same number picked from the refreshed list is a different file, and reads.
	lv.showLogFileMenu()
	chooseMenuItem(t, a, "Archive #1")
	drainUntil(t, a, func() bool { return !lv.busy }, "the second pick")
	if len(lv.entries) != 1 || lv.sel[0].Num != 1 {
		t.Errorf("the second pick read %d entries of %v, want Archive #1's one", len(lv.entries), lv.sel)
	}
	// And stays readable, still marked in the menu, while nothing rotates.
	lv.Refresh()
	drainUntil(t, a, func() bool { return !lv.busy }, "the refresh")
	if len(lv.entries) != 1 {
		t.Errorf("a refresh with no rotation was refused: %q", lv.Grid.Status())
	}
	lv.showLogFileMenu()
	if !slices.ContainsFunc(a.contextMenu.Items(), func(it controls.MenuItem) bool {
		return strings.HasPrefix(it.Label, controls.ChoiceMark+"Archive #1")
	}) {
		t.Error("the archive on screen is not marked in the file menu")
	}
}

func TestLogViewerRefusesAStagedSetRenumberedSinceItWasListed(t *testing.T) {
	a, lv, inst := newRotationViewer(t)
	lv.showLogFileChecklist()
	chooseMenuItem(t, a, "SQL Server — Archive #1")
	rotate(inst)
	chooseMenuItem(t, a, "Read 2 files")
	drainUntil(t, a, func() bool { return !lv.busy }, "the refused read")
	wantRotationRefused(t, lv, inst)
}

// The archive already on screen: F5 must not swap another file in under it.
func TestLogViewerRefreshRefusesARenumberedArchive(t *testing.T) {
	a, lv, inst := newRotationViewer(t)
	lv.showLogFileMenu()
	chooseMenuItem(t, a, "Archive #1")
	drainUntil(t, a, func() bool { return !lv.busy }, "the archive")
	before := len(inst.Reads("xp_readerrorlog 1, 1"))
	if before != 1 {
		t.Fatalf("Archive #1 was read %d times, want 1", before)
	}
	rotate(inst)
	lv.Refresh()
	drainUntil(t, a, func() bool { return !lv.busy }, "the refused refresh")
	if got := len(inst.Reads("xp_readerrorlog 1, 1")); got != before {
		t.Error("the refresh read the renumbered archive")
	}
	if len(lv.entries) != 0 || !strings.Contains(lv.Grid.Status(), "pick") {
		t.Errorf("%d entries, status %q; want an empty grid asking for a pick", len(lv.entries), lv.Grid.Status())
	}
}

// A tree leaf is a listed pick too, and may be much older than the viewer's list.
func TestExplorerLogLeafRefusesARenumberedArchive(t *testing.T) {
	a, lv, inst := newRotationViewer(t)
	leaves, err := loadSQLServerLogsChildren(loaderCtx{ctx: t.Context(), sc: lv.conn}, &explorerNode{})
	if err != nil || len(leaves) != 3 {
		t.Fatalf("loaded %d leaves, err %v", len(leaves), err)
	}
	rotate(inst)
	errorLogMenuItems(a, lv.conn, leaves[1], controls.MenuItem{}, controls.MenuItem{})[0].Action()
	drainUntil(t, a, func() bool { return !lv.busy }, "the refused read")
	wantRotationRefused(t, lv, inst)
}

// Without the fresh list the pick cannot be checked, so it is not read; the
// selection stays, so F5 retries it.
func TestLogViewerDoesNotReadAnArchiveItCannotVerify(t *testing.T) {
	a, lv, inst := newRotationViewer(t)
	lv.showLogFileMenu()
	inst.Rescript(append([]fakeResponse{
		{match: "sp_enumerrorlogs", err: errors.New("no list")}, rotationRead(),
	}, logViewerQuiet()...))
	chooseMenuItem(t, a, "Archive #1")
	drainUntil(t, a, func() bool { return !lv.busy }, "the failed check")
	if got := inst.Reads("xp_readerrorlog 1, 1"); len(got) != 0 {
		t.Errorf("read an unverified archive: %q", got)
	}
	if got := strings.Join(lv.Grid.Row(0), " "); !strings.Contains(got, "no list") {
		t.Errorf("grid = %q, want the enumeration's error", got)
	}
	if len(lv.sel) != 1 || lv.sel[0].Num != 1 {
		t.Errorf("sel = %v, want the pick kept for a retry", lv.sel)
	}
}

// gossms's own Recycle is not an external one: a single-file view keeps its
// number (docs/decisions.md), so it reads whatever is now Archive #1.
func TestLogViewerOwnRecycleKeepsTheSingleArchiveNumber(t *testing.T) {
	a, lv, inst := newRotationViewer(t)
	lv.showLogFileMenu()
	chooseMenuItem(t, a, "Archive #1")
	drainUntil(t, a, func() bool { return !lv.busy }, "the archive")
	rotate(inst)
	lv.Tools.RunCell(logToolRecycle)
	a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	drainUntil(t, a, func() bool { return !lv.busy && len(lv.files[gosmo.ErrorLogSQLServer]) == 4 }, "the recycle")
	if len(lv.entries) != 1 || lv.sel[0].Num != 1 {
		t.Errorf("after our own recycle: %d entries of %v (%q), want the new Archive #1",
			len(lv.entries), lv.sel, lv.Grid.Status())
	}
}

// The Details pane of an archive leaf read by number alone, so after an outside
// cycle it showed the next file's size and entries under the old label.
func TestLogFileDetailRefusesARenumberedArchive(t *testing.T) {
	sc, inst := newGLogConn(t, rotationListing("08/20/2026  09:00", "08/19/2026  09:00"), rotationRead())
	files, err := sc.Server.EnumErrorLogs(t.Context(), gosmo.ErrorLogSQLServer)
	if err != nil {
		t.Fatal(err)
	}
	ref := newLogFileRef(gosmo.ErrorLogSQLServer, files[1])
	node := &explorerNode{label: "Archive #1", data: nodeData{Type: NodeSQLServerLog,
		LogType: ref.Type, LogNumber: ref.Num, LogStamp: ref.Stamp}}

	_, rows, err := errorLogFileDetail(t.Context(), sc, node)
	if err != nil || !slices.ContainsFunc(rows, func(r []string) bool { return r[0] == "Entries" && r[1] == "1" }) {
		t.Fatalf("the listed archive: %v, %v; want its one entry", rows, err)
	}

	rotate(inst)
	reads := len(inst.Reads("xp_readerrorlog 1, 1"))
	if _, rows, err := errorLogFileDetail(t.Context(), sc, node); err == nil || rows != nil || !strings.Contains(err.Error(), "recycled") {
		t.Errorf("the renumbered archive: %v, %v; want a refusal", rows, err)
	}
	if got := len(inst.Reads("xp_readerrorlog 1, 1")); reads == 0 || got != reads {
		t.Errorf("reads of archive 1 = %d then %d, want one before the cycle and none after", reads, got)
	}

	// Unlistable, the number cannot be checked, so it is not read either.
	inst.Rescript(append([]fakeResponse{{match: "sp_enumerrorlogs", err: errors.New("denied")}, rotationRead()}, logViewerQuiet()...))
	if _, rows, err := errorLogFileDetail(t.Context(), sc, node); err == nil || rows != nil {
		t.Errorf("unlistable logs: %v, %v; want the listing's error", rows, err)
	}
}
