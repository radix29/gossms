package tui

import (
	"context"
	"database/sql/driver"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/gossms/internal/xevent"
	"github.com/radix29/tuikit/controls"

	"github.com/gdamore/tcell/v3"
)

// The Extended Events viewer: what a read's batch does to the grid (append,
// age out, follow the tail, pause, filter), the Choose Columns state saved per
// session, and the reader's two targets against a scripted server — where a
// live event_file read starts, and what a re-read ring_buffer counts as new
// and as missed.

func xeTestEvent(name string, seq uint64, fields ...string) xevent.Event {
	e := xevent.Event{Name: name, Package: "sqlserver", Seq: seq,
		Timestamp: time.Date(2026, 9, 29, 10, 0, int(seq), 0, time.UTC)}
	for i := 0; i+1 < len(fields); i += 2 {
		e.Fields = append(e.Fields, xevent.Value{Name: fields[i], Value: fields[i+1]})
	}
	return e
}

func newTestXEventViewer(t *testing.T, capacity int) *XEventViewer {
	t.Helper()
	v := NewXEventViewer(newTestApp(), nil, "s", "", true)
	v.store = xevent.NewStore(capacity)
	v.SetBounds(0, 0, 120, 40)
	return v
}

func shownNames(v *XEventViewer) []string {
	out := make([]string, len(v.shown))
	for i, e := range v.shown {
		out[i] = e.Name
	}
	return out
}

func selectedName(v *XEventViewer) string {
	if e, ok := v.selectedEvent(); ok {
		return e.Name
	}
	return ""
}

func TestXEventViewerAppendsAgesOutAndFollowsTheTail(t *testing.T) {
	v := newTestXEventViewer(t, 3)
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("a", 1), xeTestEvent("b", 2)}})
	if got := shownNames(v); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("shown %v", got)
	}
	if selectedName(v) != "b" {
		t.Errorf("auto scroll: selected %q, want the newest, b", selectedName(v))
	}

	// Reading b: the cursor is off the last row, so new events must not
	// move it, and a pushed-out a must not shift it onto another event.
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("c", 3)}})
	v.Grid.SetSelectedRow(1) // b, the row above the new tail
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("d", 4), xeTestEvent("e", 5)}})
	if got := shownNames(v); !slices.Equal(got, []string{"c", "d", "e"}) {
		t.Fatalf("after capacity: shown %v, want [c d e]", got)
	}
	if v.store.Dropped() != 2 {
		t.Errorf("Dropped %d, want 2", v.store.Dropped())
	}
	// b itself aged out, so the cursor lands on the oldest held event rather
	// than chasing the tail.
	if selectedName(v) != "c" {
		t.Errorf("selected %q after b aged out, want c", selectedName(v))
	}

	v.Grid.SetSelectedRow(len(v.shown) - 1)
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("f", 6)}})
	if selectedName(v) != "f" {
		t.Errorf("back on the last row: selected %q, want f", selectedName(v))
	}
	if !strings.Contains(v.Grid.Status(), "3 oldest dropped") {
		t.Errorf("status %q does not say events were dropped", v.Grid.Status())
	}
}

// A trimmed front keeps the cursor on the event it was on, not on its row
// number.
func TestXEventViewerTrimKeepsTheCursorOnItsEvent(t *testing.T) {
	v := newTestXEventViewer(t, 4)
	v.feed.autoScroll = false
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("a", 1), xeTestEvent("b", 2), xeTestEvent("c", 3), xeTestEvent("d", 4)}})
	v.Grid.SetSelectedRow(2) // c
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("e", 5), xeTestEvent("f", 6)}})
	if selectedName(v) != "c" {
		t.Errorf("selected %q, want c still", selectedName(v))
	}
}

func selectedNames(v *XEventViewer) []string {
	var out []string
	for _, e := range v.selectedEvents() {
		out = append(out, e.Name)
	}
	return out
}

func shiftKey(t *testing.T, v *XEventViewer, k tcell.Key) {
	t.Helper()
	if !v.Grid.HandleKey(tcell.NewEventKey(k, "", tcell.ModShift)) {
		t.Fatalf("DataGrid refused Shift+%v", k)
	}
}

// A Shift-extended selection stays on its events when the full store pushes
// old ones out. The trim moved the cursor with SetSelectedCell and left the
// block anchor on its old index — a newer event — so Copy Rows copied events
// the user never selected.
func TestXEventViewerTrimKeepsABlockSelectionOnItsEvents(t *testing.T) {
	v := newTestXEventViewer(t, 5)
	v.feed.autoScroll = false
	v.applyBatch(xeBatch{events: []xevent.Event{
		xeTestEvent("a", 1), xeTestEvent("b", 2), xeTestEvent("c", 3), xeTestEvent("d", 4), xeTestEvent("e", 5)}})
	v.Grid.SetSelectedRow(2) // c
	shiftKey(t, v, tcell.KeyDown)
	if got := selectedNames(v); !slices.Equal(got, []string{"c", "d"}) {
		t.Fatalf("before the trim: selected %v, want [c d]", got)
	}
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("f", 6), xeTestEvent("g", 7)}})
	if got := shownNames(v); !slices.Equal(got, []string{"c", "d", "e", "f", "g"}) {
		t.Fatalf("shown %v", got)
	}
	if got := selectedNames(v); !slices.Equal(got, []string{"c", "d"}) {
		t.Errorf("after the trim: selected %v, want [c d]", got)
	}
}

// A selection Shift-extended up from the last row stops Auto Scroll's
// following, as moving the cursor up does: following moved the cursor to the
// new tail and stretched (now: collapsed) the selection the user was about to
// copy.
func TestXEventViewerBlockSelectionStopsFollowingTheTail(t *testing.T) {
	v := newTestXEventViewer(t, 100)
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("a", 1), xeTestEvent("b", 2), xeTestEvent("c", 3)}})
	if selectedName(v) != "c" {
		t.Fatalf("auto scroll: selected %q, want c", selectedName(v))
	}
	// Anchor b, cursor c: the cursor is still on the last row, so only the
	// block can stop the following.
	v.Grid.SetSelectedRow(1)
	shiftKey(t, v, tcell.KeyDown)
	if got := selectedNames(v); !slices.Equal(got, []string{"b", "c"}) {
		t.Fatalf("before the batch: selected %v, want [b c]", got)
	}
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("d", 4)}})
	if got := selectedNames(v); !slices.Equal(got, []string{"b", "c"}) {
		t.Errorf("after the batch: selected %v, want [b c]", got)
	}
	if selectedName(v) != "c" {
		t.Errorf("cursor on %q, want c (not following the tail)", selectedName(v))
	}

	// Collapsed back to one row on the last one, following resumes.
	v.Grid.SetSelectedRow(len(v.shown) - 1)
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("e", 5)}})
	if selectedName(v) != "e" {
		t.Errorf("single row on the tail: selected %q, want e", selectedName(v))
	}
}

// A rebuild that changes the rows (a filter, a Resume) collapses a
// Shift-extended block onto the cursor's event. Kept by index, the block
// covered rows 1..2 of the filtered list and Copy Rows copied events the user
// never selected.
func TestXEventViewerFilterCollapsesABlockOntoTheCursorsEvent(t *testing.T) {
	v := newTestXEventViewer(t, 100)
	v.feed.autoScroll = false
	v.applyBatch(xeBatch{events: []xevent.Event{
		xeTestEvent("a", 1, "duration", "10"), xeTestEvent("b", 2, "duration", "5000"),
		xeTestEvent("c", 3, "duration", "20"), xeTestEvent("d", 4, "duration", "6000"),
		xeTestEvent("e", 5, "duration", "7000")}})
	v.Grid.SetSelectedRow(2) // c
	shiftKey(t, v, tcell.KeyDown)
	if got := selectedNames(v); !slices.Equal(got, []string{"c", "d"}) {
		t.Fatalf("before the filter: selected %v, want [c d]", got)
	}
	f, err := xevent.ParseFilter("duration > 1000")
	if err != nil {
		t.Fatal(err)
	}
	v.setFilter(f)
	if got := selectedNames(v); !slices.Equal(got, []string{"d"}) {
		t.Errorf("after the filter: selected %v, want [d] (the cursor's event)", got)
	}
}

// Resume after the store evicted the events under the selection: the
// cursor's event is gone, so the selection collapses onto one row rather than
// staying on the same indexes over other events.
func TestXEventViewerResumeAfterEvictionCollapsesABlock(t *testing.T) {
	v := newTestXEventViewer(t, 4)
	v.feed.autoScroll = false
	v.feed.running = true
	v.applyBatch(xeBatch{events: []xevent.Event{
		xeTestEvent("a", 1), xeTestEvent("b", 2), xeTestEvent("c", 3), xeTestEvent("d", 4)}})
	v.Grid.SetSelectedRow(0) // a
	shiftKey(t, v, tcell.KeyDown)
	v.togglePause()
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("e", 5), xeTestEvent("f", 6), xeTestEvent("g", 7)}})
	v.togglePause()
	if got := shownNames(v); !slices.Equal(got, []string{"d", "e", "f", "g"}) {
		t.Fatalf("resumed: shown %v", got)
	}
	if got := selectedNames(v); len(got) != 1 {
		t.Errorf("resumed: selected %v, want one event", got)
	}

	// The cursor's event still held: the selection collapses onto it.
	v.Grid.SetSelectedRow(1) // e
	shiftKey(t, v, tcell.KeyDown)
	v.togglePause()
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("h", 8)}})
	v.togglePause()
	if got := selectedNames(v); !slices.Equal(got, []string{"f"}) {
		t.Errorf("resumed: selected %v, want [f]", got)
	}
}

// Hiding or showing a column leaves the rows where they are, so a block
// stays on them.
func TestXEventViewerColumnChangeKeepsABlock(t *testing.T) {
	v := newTestXEventViewer(t, 100)
	v.feed.autoScroll = false
	v.applyBatch(xeBatch{events: []xevent.Event{
		xeTestEvent("a", 1, "duration", "1"), xeTestEvent("b", 2, "duration", "2"),
		xeTestEvent("c", 3, "duration", "3")}})
	v.Grid.SetSelectedRow(0)
	shiftKey(t, v, tcell.KeyDown)
	v.toggleColumn("field:duration")
	if got := selectedNames(v); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("after hiding a column: selected %v, want [a b]", got)
	}
	v.toggleColumn("field:duration")
	if got := selectedNames(v); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("after showing it again: selected %v, want [a b]", got)
	}
}

func TestXEventViewerPauseHoldsTheGridAndResumeCatchesUp(t *testing.T) {
	v := newTestXEventViewer(t, 100)
	v.feed.running = true
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("a", 1)}})
	v.togglePause()
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("b", 2), xeTestEvent("c", 3)}})
	if got := shownNames(v); !slices.Equal(got, []string{"a"}) {
		t.Errorf("paused: shown %v, want [a]", got)
	}
	if !strings.Contains(v.Grid.Status(), "Paused — 2 new since the pause") {
		t.Errorf("paused status %q", v.Grid.Status())
	}
	v.togglePause()
	if got := shownNames(v); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("resumed: shown %v, want [a b c]", got)
	}
}

func TestXEventViewerFilterNarrowsHeldAndArrivingEvents(t *testing.T) {
	v := newTestXEventViewer(t, 100)
	v.applyBatch(xeBatch{events: []xevent.Event{
		xeTestEvent("fast", 1, "duration", "10"), xeTestEvent("slow", 2, "duration", "5000")}})
	f, err := xevent.ParseFilter("duration > 1000")
	if err != nil {
		t.Fatal(err)
	}
	v.setFilter(f)
	if got := shownNames(v); !slices.Equal(got, []string{"slow"}) {
		t.Fatalf("filtered: %v", got)
	}
	v.applyBatch(xeBatch{events: []xevent.Event{
		xeTestEvent("fast2", 3, "duration", "20"), xeTestEvent("slow2", 4, "duration", "9000")}})
	if got := shownNames(v); !slices.Equal(got, []string{"slow", "slow2"}) {
		t.Errorf("arriving: %v", got)
	}
	if !strings.Contains(v.Grid.Status(), "2 of 4 events match the filter") {
		t.Errorf("status %q", v.Grid.Status())
	}
	v.setFilter(nil)
	if len(v.shown) != 4 {
		t.Errorf("cleared filter shows %d, want 4", len(v.shown))
	}
}

// Filter by This Value ANDs onto every branch of the filter in force.
func TestXEventViewerFilterByValue(t *testing.T) {
	v := newTestXEventViewer(t, 100)
	v.applyBatch(xeBatch{events: []xevent.Event{
		xeTestEvent("a", 1, "db", "x"), xeTestEvent("b", 2, "db", "y"), xeTestEvent("a", 3, "db", "y")}})
	f, _ := xevent.ParseFilter("name = a or name = b")
	v.setFilter(f)
	v.filterByValue(xevent.Column{Kind: xevent.ColField, Name: "db"}, "y")
	if len(v.shown) != 2 || v.shown[0].Seq != 2 || v.shown[1].Seq != 3 {
		t.Errorf("shown %v, want the two db=y events", shownNames(v))
	}
}

// New fields grow the grid's columns; hidden ones stay hidden, are saved under
// the session's name, and a new viewer on the session starts with them hidden.
func TestXEventViewerColumnsGrowAndHiddenOnesPersist(t *testing.T) {
	scratchConfigHome(t)
	v := newTestXEventViewer(t, 100)
	v.app.cfg = &config.Config{}
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("a", 1, "duration", "1")}})
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("b", 2, "duration", "2", "cpu_time", "3")}})
	if got := v.headers(); !slices.Equal(got, []string{"name", "timestamp", "duration", "cpu_time"}) {
		t.Fatalf("headers %v", got)
	}
	if row := v.Grid.Row(1); !slices.Equal(row[2:], []string{"2", "3"}) {
		t.Errorf("row 1 cells %v", row)
	}
	v.toggleColumn("field:duration")
	if got := v.headers(); !slices.Equal(got, []string{"name", "timestamp", "cpu_time"}) {
		t.Errorf("after hiding duration: %v", got)
	}
	waitForSaves(t, v.app)
	saved := config.Load().XEventHiddenColumns["s"]
	if !slices.Equal(saved, []string{"field:duration"}) {
		t.Errorf("saved %v, want [field:duration]", saved)
	}
	w := NewXEventViewer(v.app, nil, "s", "", true)
	if !w.hiddenCols["field:duration"] {
		t.Error("a new viewer on the session did not start with duration hidden")
	}
	other := NewXEventViewer(v.app, nil, "other", "", true)
	if len(other.hiddenCols) != 0 {
		t.Error("another session inherited the hidden columns")
	}
}

// A database_id field arriving after the sqlserver.database_id action renames
// the action's header "database_id (action)" and gives the field the old one;
// the action's dragged width stays with the action, not with its old header.
func TestXEventViewerRenamedActionKeepsItsWidth(t *testing.T) {
	v := newTestXEventViewer(t, 100)
	a := xeTestEvent("a", 1)
	a.Actions = []xevent.Value{{Name: "database_id", Value: "5"}}
	v.applyBatch(xeBatch{events: []xevent.Event{a}})
	if got := v.headers(); !slices.Equal(got, []string{"name", "timestamp", "database_id"}) {
		t.Fatalf("headers %v", got)
	}
	v.Grid.SetColumnWidth(2, 33)
	b := xeTestEvent("b", 2, "database_id", "6")
	b.Actions = []xevent.Value{{Name: "database_id", Value: "6"}}
	v.applyBatch(xeBatch{events: []xevent.Event{b}})
	headers := v.headers()
	act := slices.Index(headers, "database_id (action)")
	field := slices.Index(headers, "database_id")
	if act < 0 || field < 0 {
		t.Fatalf("headers %v, want both database_id columns", headers)
	}
	w := v.Grid.ColumnWidthOverrides()
	if w[act] != 33 {
		t.Errorf("action override = %d, want 33 (headers %v, overrides %v)", w[act], headers, w)
	}
	if w[field] != 0 {
		t.Errorf("field override = %d, want 0: it took the action's width", w[field])
	}
}

func TestXEventViewerKeepsTheLastColumn(t *testing.T) {
	v := newTestXEventViewer(t, 100)
	v.app.cfg = &config.Config{}
	v.showColumnsMenu()
	chooseMenuItem(t, v.app, "timestamp")
	saved := slices.Clone(v.app.cfg.XEventHiddenColumns[v.columnsKey()])
	chooseMenuItem(t, v.app, "name")
	if len(v.columns) != 1 || v.columns[0] != xevent.NameColumn {
		t.Errorf("columns %v, want name alone", v.columns)
	}
	if v.app.statusText != "At least one column stays visible" || !v.app.contextMenu.OverlayActive() {
		t.Fatal("live refusal lost its status or closed the real checklist")
	}
	if !slices.Equal(saved, v.app.cfg.XEventHiddenColumns[v.columnsKey()]) {
		t.Fatal("refused toggle changed persisted hidden columns")
	}
	chooseMenuItem(t, v.app, "timestamp")
	if len(v.columns) != 2 {
		t.Fatal("a refused toggle blocked the next accepted toggle")
	}
}

func TestXEventViewerAllHiddenConfigKeepsEffectiveColumnChecked(t *testing.T) {
	v := newTestXEventViewer(t, 100)
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("actual-event", 1)}})
	saved := []string{"name", "timestamp"}
	v.app.cfg = &config.Config{XEventHiddenColumns: map[string][]string{v.columnsKey(): saved}}
	v.hiddenCols = loadXEHiddenColumns(v.app, v.columnsKey())
	v.rebuildColumns()
	if !slices.Equal(v.columns, []xevent.Column{xevent.NameColumn}) || len(v.shown) != 1 {
		t.Fatal("all-hidden config did not retain the populated name-column fallback")
	}

	v.showColumnsMenu()
	if got := v.app.contextMenu.Items()[0].Label; got != controls.CheckOn+"name" {
		t.Errorf("visible fallback column is not checked: %q", got)
	}
	chooseMenuItem(t, v.app, "name")
	if v.app.statusText != "At least one column stays visible" || !v.app.contextMenu.OverlayActive() {
		t.Error("effective last-column toggle was not refused in the open checklist")
	}
	if !slices.Equal(saved, v.app.cfg.XEventHiddenColumns[v.columnsKey()]) || len(v.hiddenCols) != 2 {
		t.Error("refused toggle rewrote the saved all-hidden preference")
	}
	if v.app.saves.job != nil {
		t.Error("refused toggle started a config save")
		drainUntil(t, v.app, func() bool { return v.app.saves.job == nil }, "unexpected column save")
	}

	chooseMenuItem(t, v.app, "Show All")
	if !slices.Equal(v.columns, []xevent.Column{xevent.NameColumn, xevent.TimestampColumn}) ||
		selectedName(v) != "actual-event" || v.app.contextMenu.OverlayActive() {
		t.Error("first fresh Show All did not restore the populated grid and close the checklist")
	}
	drainUntil(t, v.app, func() bool { return v.app.saves.job == nil }, "Show All column save")
}

func TestXEventViewerPausedChecklistKeepsNewColumnPreference(t *testing.T) {
	v := newTestXEventViewer(t, 100)
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("before", 1)}})
	v.toggleColumn("timestamp")
	v.togglePause()
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("pending", 2, "duration", "42")}})
	if !v.feed.paused || len(v.columns) != 1 || len(v.allColumns()) != 3 {
		t.Fatal("fixture did not keep the pending field behind a paused grid")
	}
	v.showColumnsMenu()
	if got := v.app.contextMenu.Items()[2].Label; got != controls.CheckOn+"duration" {
		t.Errorf("new field's default preference was lost behind the paused grid: %q", got)
	}
	chooseMenuItem(t, v.app, "name")
	if !v.hiddenCols["name"] || len(v.columns) != 1 || v.columns[0].Key() != "field:duration" {
		t.Fatal("pending selected field was not counted when hiding the former last shown column")
	}
	chooseMenuItem(t, v.app, "duration")
	if v.hiddenCols["field:duration"] || v.app.statusText != "At least one column stays visible" ||
		v.app.contextMenu.Items()[2].Label != controls.CheckOn+"duration" {
		t.Error("the newly adopted last column was not refused and kept checked")
	}
}

// A cell shows a bounded, one-line cut of a value; the whole value is what
// Show Value and Export use.
func TestXEventCellTextIsBoundedAndOneLine(t *testing.T) {
	long := strings.Repeat("é", xeMaxCellRunes+50)
	got := xeCellText(long)
	if n := len([]rune(got)); n != xeMaxCellRunes+1 || !strings.HasSuffix(got, "…") {
		t.Errorf("cut to %d runes (suffix %q), want %d plus an ellipsis", n, got[len(got)-3:], xeMaxCellRunes)
	}
	if xeCellText("a\nb\tc") != "a b c" {
		t.Errorf("not flattened: %q", xeCellText("a\nb\tc"))
	}
}

// -- The reader, against a scripted server --------------------------------------------

func xeEventXML(name string, seq int) string {
	return fmt.Sprintf(`<event name="%s" package="sqlserver" timestamp="2026-09-29T10:00:%02d.000Z">`+
		`<data name="duration"><value>%d</value></data>`+
		`<action name="event_sequence" package="package0"><value>%d</value></action></event>`, name, seq, seq*10, seq)
}

// runningZZTrace is zz_trace's by-name read with the session running.
func runningZZTrace() []fakeResponse {
	rs := xeSessionByName("zz_trace")
	rs[0].rows[0] = slices.Clone(rs[0].rows[0])
	rs[0].rows[0][3] = true
	return rs
}

// Watch Live Data on an event_file starts at the file the session is writing
// now, not at the oldest file on disk; the next read goes on from that file's
// cursor across the whole rollover set.
func TestXEventReaderLiveEventFileStartsAtTheCurrentFile(t *testing.T) {
	const current = `C:\xe\zz_trace_0_133.xel`
	sc, inst := newGConn(t, slices.Concat(runningZZTrace(), []fakeResponse{
		{match: "RingBufferTarget/@truncated", arg: "zz_trace", cols: 12, rows: [][]driver.Value{
			{time.Now(), int64(0), int64(0), "package0", "event_file", int64(1), int64(0), current, nil, nil, nil, nil},
		}},
		// The wildcard read, placed first: its cursor also names the current
		// file, so the current-file answer would otherwise serve it.
		{match: "fn_xe_file_target_read_file", arg: "zz_trace*.xel", cols: 3, rows: [][]driver.Value{
			{current, int64(8192), xeEventXML("rpc_completed", 3)},
		}},
		{match: "fn_xe_file_target_read_file", arg: current, cols: 3, rows: [][]driver.Value{
			{current, int64(0), xeEventXML("rpc_completed", 1)},
			{current, int64(4096), xeEventXML("sql_batch_completed", 2)},
		}},
	}, xeSessionResponses())...)

	r := &xeReader{sc: sc, session: "zz_trace", live: true}
	b, _, err := r.read(context.Background())
	if err != nil {
		t.Fatalf("first read: %v", err)
	}
	if len(b.events) != 2 || b.source != gosmo.XETargetEventFile {
		t.Fatalf("first read: %d events from %q, want 2 from event_file", len(b.events), b.source)
	}
	args, _ := inst.ReadArgs("fn_xe_file_target_read_file")
	if args[0] != current || args[1] != nil {
		t.Errorf("first read's pattern %v, cursor %v — want the current file from its start", args[0], args[1])
	}

	b, _, err = r.read(context.Background())
	if err != nil {
		t.Fatalf("second read: %v", err)
	}
	if len(b.events) != 1 || b.events[0].Seq != 3 {
		t.Fatalf("second read: %+v", b.events)
	}
	last := inst.LastReadArgs("fn_xe_file_target_read_file")
	if last[0] != "zz_trace*.xel" || last[1] != current || last[2] != int64(4096) {
		t.Errorf("second read's args %v %v %v — want the wildcard from the first read's last buffer", last[0], last[1], last[2])
	}
}

// A stopped session has nothing arriving to watch.
func TestXEventReaderLiveRefusesAStoppedSession(t *testing.T) {
	sc, _ := newGConn(t, append(xeSessionByName("zz_trace"), xeSessionResponses()...)...)
	r := &xeReader{sc: sc, session: "zz_trace", live: true}
	if _, _, err := r.read(context.Background()); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Errorf("err %v, want not running", err)
	}
}

// A re-read ring_buffer yields only the events not held from the last read,
// and events the target processed but no read saw are counted as missing.
func TestXEventReaderRingBufferDedupesAndCountsTheGap(t *testing.T) {
	ring := func(processed int, seqs ...int) string {
		var b strings.Builder
		fmt.Fprintf(&b, `<RingBufferTarget truncated="0" processingTime="0" totalEventsProcessed="%d" eventCount="%d" droppedCount="0" memoryUsed="1">`, processed, len(seqs))
		for _, s := range seqs {
			b.WriteString(xeEventXML("wait_info", s))
		}
		b.WriteString("</RingBufferTarget>")
		return b.String()
	}
	sc, inst := newGConn(t, slices.Concat(runningZZTrace(), xeSessionResponses())...)
	// The ring buffer's contents change between the reads.
	var ringXML atomic.Value
	ringXML.Store(ring(2, 1, 2))
	inst.On("target_name = N'ring_buffer'", func(gosmotest.Query) gosmotest.Result {
		return gosmotest.Result{Sets: []gosmotest.Set{{Columns: []string{""}, Rows: [][]any{{ringXML.Load()}}}}}
	})

	r := &xeReader{sc: sc, session: "zz_trace", target: gosmo.XETargetRingBuffer}
	b, _, err := r.read(context.Background())
	if err != nil {
		t.Fatalf("first read: %v", err)
	}
	if len(b.events) != 2 || b.missing != 0 {
		t.Fatalf("first read: %d events, %d missing", len(b.events), b.missing)
	}

	// Seq 3 came and went between the reads; 2 is still held.
	ringXML.Store(ring(5, 2, 4, 5))
	b, _, err = r.read(context.Background())
	if err != nil {
		t.Fatalf("second read: %v", err)
	}
	var seqs []uint64
	for _, e := range b.events {
		seqs = append(seqs, e.Seq)
	}
	if !slices.Equal(seqs, []uint64{4, 5}) || b.missing != 1 {
		t.Errorf("second read: seqs %v, missing %d — want [4 5] and 1", seqs, b.missing)
	}
}

// View Target Data on a target that keeps aggregates says so rather than
// showing an empty grid.
func TestXEventReaderRefusesAnAggregatingTarget(t *testing.T) {
	sc, _ := newGConn(t, append(runningZZTrace(), xeSessionResponses()...)...)
	r := &xeReader{sc: sc, session: "zz_trace", target: "histogram"}
	if _, _, err := r.read(context.Background()); err == nil || !strings.Contains(err.Error(), "aggregated") {
		t.Errorf("err %v", err)
	}
}

func TestEventTargetMenuOffersViewTargetDataOnlyWhereItCanRead(t *testing.T) {
	for name, want := range map[string]bool{"event_file": true, "ring_buffer": true, "histogram": false, "pair_matching": false} {
		node := &explorerNode{data: nodeData{Type: NodeEventTarget, Name: name, XESession: "s"}}
		items := eventTargetMenuItems(newTestApp(), nil, node, controls.MenuItem{Label: "New Query"}, controls.MenuItem{Label: "Refresh"})
		if items[0].Label != "View Target Data" || items[0].Enabled() != want {
			t.Errorf("%s: %q enabled=%v, want %v", name, items[0].Label, items[0].Enabled(), want)
		}
	}
}

// Show Value on an XML field opens it as a tree, like a results cell.
func TestXEventViewerShowsXMLAsATree(t *testing.T) {
	v := newTestXEventViewer(t, 4)
	e := xeTestEvent("x", 1)
	e.Fields = append(e.Fields, xevent.Value{Name: "report", Value: "<r><a>1</a></r>", IsXML: true})
	v.applyBatch(xeBatch{events: []xevent.Event{e}})
	col := slices.IndexFunc(v.columns, func(c xevent.Column) bool { return c.Name == "report" })
	if col < 0 || !v.showValue(col, "", "") || !v.app.valueTreeDialog().Visible() || v.app.activeQueryPanel() != nil {
		t.Fatalf("column %d: tree %v", col, v.app.valueTreeDialog().Visible())
	}
}

// A plan goes to the plan viewer, never the tree; XML the tree won't take opens
// as XML text; a value its cell cut short opens whole as text.
func TestXEventViewerShowValueRoutes(t *testing.T) {
	for _, tc := range []struct {
		field xevent.Value
		lang  format.Language
		title string
	}{
		{xevent.Value{Name: "showplan_xml", Value: "<x/>", IsXML: true}, 0, ""},
		{xevent.Value{Name: "report", Value: "<a>", IsXML: true}, format.LangXML, "report.xml"},
		{xevent.Value{Name: "note", Value: "a\nb"}, format.LangText, "note.txt"},
	} {
		v := newTestXEventViewer(t, 4)
		e := xeTestEvent("x", 1)
		e.Fields = append(e.Fields, tc.field)
		v.applyBatch(xeBatch{events: []xevent.Event{e}})
		col := slices.IndexFunc(v.columns, func(c xevent.Column) bool { return c.Name == tc.field.Name })
		if col < 0 || !v.showValue(col, "", "") || v.app.valueTreeDialog().Visible() {
			t.Fatalf("%s: column %d not taken, or opened the tree", tc.field.Name, col)
		}
		qp := v.app.activeQueryPanel()
		if tc.title == "" {
			if qp != nil || !strings.HasPrefix(v.app.statusText, "Could not parse the plan") {
				t.Errorf("%s: panel %v, status %q; want the plan viewer's", tc.field.Name, qp, v.app.statusText)
			}
			continue
		}
		if qp == nil || qp.lang != tc.lang || qp.Title() != tc.title || qp.editor.Text() != tc.field.Value {
			t.Errorf("%s: panel %v", tc.field.Name, qp)
		}
	}
}
