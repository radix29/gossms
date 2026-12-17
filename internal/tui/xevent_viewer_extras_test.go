package tui

import (
	"context"
	"database/sql/driver"
	"encoding/csv"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/xevent"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/tuikittest"
)

// Phase F of the Extended Events viewer: grouping and aggregation as
// collapsible grid rows, Find and bookmarks, the export formats, saved
// display settings, and Merge Extended Event Files' reader.

var xeDuration = xevent.Column{Kind: xevent.ColField, Name: "duration"}

// groupedViewer holds five events over two names, grouped by name.
func groupedViewer(t *testing.T) *XEventViewer {
	t.Helper()
	v := newTestXEventViewer(t, 100)
	v.applyBatch(xeBatch{events: []xevent.Event{
		xeTestEvent("rpc", 1, "duration", "10"),
		xeTestEvent("batch", 2, "duration", "20"),
		xeTestEvent("rpc", 3, "duration", "30"),
		xeTestEvent("batch", 4, "duration", "40"),
		xeTestEvent("rpc", 5, "duration", "50"),
	}})
	v.setGrouping([]xevent.Column{xevent.NameColumn})
	return v
}

func TestXEventGroupingChecklistRefreshKeepsControlledOrder(t *testing.T) {
	v := groupedViewer(t)
	v.showGroupingMenu()
	chooseMenuItem(t, v.app, "duration")
	if !slices.Equal(v.groupBy, []xevent.Column{xevent.NameColumn, xeDuration}) {
		t.Fatalf("live checklist changed grouping order: %v", v.groupBy)
	}
	hasLevel := func(want string) bool {
		return slices.ContainsFunc(v.app.contextMenu.Items(), func(item controls.MenuItem) bool {
			return item.Label == controls.CheckOn+want
		})
	}
	if !hasLevel("1 name") || !hasLevel("2 duration") {
		t.Fatal("keep-open labels did not reflect the accepted nesting order")
	}
	chooseMenuItem(t, v.app, "1 name")
	if !slices.Equal(v.groupBy, []xevent.Column{xeDuration}) || !hasLevel("1 duration") {
		t.Fatal("unticking a parent did not renumber the surviving level")
	}
	chooseMenuItem(t, v.app, "Remove Grouping")
	if v.grouped() || v.app.contextMenu.OverlayActive() {
		t.Fatal("ordinary Remove Grouping action did not close and apply")
	}
}

// gridLabels are the grid's rows as text: a group's label, an event's name.
func gridLabels(v *XEventViewer) []string {
	src := xeRowSource{v}
	out := make([]string, src.Len())
	for i := range out {
		out[i] = src.Row(i)[0]
	}
	return out
}

func rowOf(v *XEventViewer, name string, seq uint64) int {
	for i := range (xeRowSource{v}).Len() {
		if e, ok := v.eventAt(i); ok && e.Name == name && e.Seq == seq {
			return i
		}
	}
	return -1
}

func groupRow(v *XEventViewer, value string) int {
	for i := range (xeRowSource{v}).Len() {
		if g, ok := v.groupAt(i); ok && g.Value == value {
			return i
		}
	}
	return -1
}

func TestXEventGroupedNavigationKeepsDomainStatus(t *testing.T) {
	for _, action := range []string{"expand", "collapse all", "find", "bookmark"} {
		t.Run(action, func(t *testing.T) {
			v := groupedViewer(t)
			v.SetBounds(0, 0, 300, 40)
			v.Grid.SetSelectedRow(groupRow(v, "rpc"))
			bookmarked := v.store.At(1)
			v.bookmarks[bookmarked.ID] = true
			v.feed.missing = 7
			v.feed.truncated = true
			v.updateStatus()
			want := v.summary()
			assertStatus := func() {
				t.Helper()
				s := tuikittest.NewScreen(300, 40)
				v.Draw(s)
				if _, _, found := s.Find(want); !found {
					t.Fatalf("group navigation lost rendered XE status %q", want)
				}
			}
			assertStatus()
			switch action {
			case "expand":
				if !v.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", 0)) ||
					(xeRowSource{v}).Len() != 5 {
					t.Fatal("Right did not expand the selected populated group")
				}
			case "collapse all":
				v.expandAll(true)
				if (xeRowSource{v}).Len() != 7 {
					t.Fatal("Expand All did not expose the five events")
				}
				v.expandAll(false)
				if (xeRowSource{v}).Len() != 2 {
					t.Fatal("Collapse All did not hide the five events")
				}
			case "find":
				v.find = "batch"
				v.findNext(1)
				if selectedName(v) != "batch" {
					t.Fatal("Find did not open the matching event's ancestry")
				}
			case "bookmark":
				v.nextBookmark(1)
				if event, ok := v.selectedEvent(); !ok || event != bookmarked {
					t.Fatal("bookmark navigation did not restore the retained event")
				}
			}
			assertStatus()
		})
	}
}

func TestXEventEnablingGroupingRetainsTheSelectedEventAnchor(t *testing.T) {
	for _, expanded := range []bool{false, true} {
		name := "collapsed ancestor"
		if expanded {
			name = "retained expansion"
		}
		t.Run(name, func(t *testing.T) {
			v := newTestXEventViewer(t, 100)
			v.feed.autoScroll = false
			v.applyBatch(xeBatch{events: []xevent.Event{
				xeTestEvent("rpc", 1), xeTestEvent("batch", 2),
			}})
			if expanded {
				v.setGrouping([]xevent.Column{xevent.NameColumn})
				v.expandAll(true)
				v.setGrouping(nil)
			}
			for range 2 {
				v.Grid.SetSelectedCell(0, 0)
				if selectedName(v) != "rpc" {
					t.Fatal("setup did not select the retained rpc event")
				}
				v.setGrouping([]xevent.Column{xevent.NameColumn})
				if expanded {
					if selectedName(v) != "rpc" {
						t.Fatal("enabling grouping lost the visible selected event")
					}
				} else if g, ok := v.groupAt(v.Grid.SelectedRow()); !ok || g.Value != "rpc" {
					t.Fatal("enabling grouping selected another event's ancestor")
				}
				v.setGrouping(nil)
			}
		})
	}
}

func TestXEventGroupingShowsCollapsedGroupsWithCountsAndAggregates(t *testing.T) {
	v := groupedViewer(t)
	v.toggleAggregate(xevent.Aggregate{Func: xevent.AggSum, Column: xeDuration})
	got := gridLabels(v)
	want := []string{"▸ name: batch  (2 events)", "▸ name: rpc  (3 events)"}
	if !slices.Equal(got, want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	for i := range got {
		if (xeRowSource{v}).RowKind(i) != controls.RowGroup {
			t.Errorf("row %d is not a group row", i)
		}
	}
	dur := slices.Index(v.columns, xeDuration)
	if cell := groupCell(v, "rpc", xeDuration); cell != "SUM 90" {
		t.Errorf("rpc's duration cell %q, want SUM 90 under the column", cell)
	}
	// A group without the column has no aggregate to show, and says so.
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("attention", 6)}})
	if cell := (xeRowSource{v}).Row(0)[dur]; cell != "SUM —" {
		t.Errorf("empty aggregate: %q", cell)
	}
	if !strings.Contains(v.summary(), "3 groups") {
		t.Errorf("summary %q does not count the groups", v.summary())
	}
	// Aggregation's cell is inert until grouped, and says why.
	v.setGrouping(nil)
	if r := v.toolReason(v.toolIndex(xeToolAggregation)); r == "" {
		t.Error("Aggregation offered with no grouping")
	}
}

// groupCell is the cell of the group row valued value under column c.
func groupCell(v *XEventViewer, value string, c xevent.Column) string {
	return (xeRowSource{v}).Row(groupRow(v, value))[slices.Index(v.columns, c)]
}

// Two aggregates on one column share its cell, in the order asked for; the
// group row has a cell per column, the others empty for the label to spill
// across.
func TestXEventAggregatesOnOneColumnShareItsCell(t *testing.T) {
	v := groupedViewer(t)
	v.toggleAggregate(xevent.Aggregate{Func: xevent.AggSum, Column: xeDuration})
	v.toggleAggregate(xevent.Aggregate{Func: xevent.AggMax, Column: xeDuration})
	if cell := groupCell(v, "rpc", xeDuration); cell != "SUM 90 · MAX 50" {
		t.Errorf("rpc's duration cell %q, want both aggregates", cell)
	}
	row := (xeRowSource{v}).Row(groupRow(v, "rpc"))
	if len(row) != len(v.columns) {
		t.Fatalf("group row has %d cells for %d columns", len(row), len(v.columns))
	}
	for i, cell := range row[1:] {
		if i+1 != slices.Index(v.columns, xeDuration) && cell != "" {
			t.Errorf("cell %d is %q, want it empty", i+1, cell)
		}
	}
}

// An aggregate with no cell of its own stays in the label: its column hidden,
// or the first column, whose cell the label is.
func TestXEventAggregateWithoutACellStaysInTheLabel(t *testing.T) {
	v := groupedViewer(t)
	v.toggleAggregate(xevent.Aggregate{Func: xevent.AggCount, Column: xevent.NameColumn})
	v.toggleAggregate(xevent.Aggregate{Func: xevent.AggSum, Column: xeDuration})
	if got := gridLabels(v)[1]; got != "▸ name: rpc  (3 events)  COUNT(name) = 3" {
		t.Errorf("first-column aggregate: label %q", got)
	}
	v.hiddenCols[xeColumnKey(xeDuration)] = true
	v.rebuildRows()
	if got := gridLabels(v)[1]; got != "▸ name: rpc  (3 events)  COUNT(name) = 3  SUM(duration) = 90" {
		t.Errorf("hidden-column aggregate: label %q", got)
	}
	if row := (xeRowSource{v}).Row(groupRow(v, "rpc")); slices.ContainsFunc(row[1:], func(c string) bool { return c != "" }) {
		t.Errorf("hidden-column aggregate still has a cell: %q", row)
	}
}

// Enter on a group opens it under its row; the cursor stays on the group.
// A second level nests under the first.
func TestXEventGroupExpandsAndNests(t *testing.T) {
	v := groupedViewer(t)
	v.Grid.SetSelectedRow(groupRow(v, "rpc"))
	v.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if got := gridLabels(v); len(got) != 5 || got[1] != "▾ name: rpc  (3 events)" || got[2] != "rpc" {
		t.Fatalf("after Enter on rpc: %q", got)
	}
	if g, ok := v.groupAt(v.Grid.SelectedRow()); !ok || g.Value != "rpc" {
		t.Error("the cursor left the group it opened")
	}
	// Left closes it again, Right reopens it.
	v.HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
	if len(gridLabels(v)) != 2 {
		t.Errorf("Left did not close the group: %q", gridLabels(v))
	}
	v.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModNone))
	if len(gridLabels(v)) != 5 {
		t.Errorf("Right did not open the group: %q", gridLabels(v))
	}

	v.toggleGroupBy(xeDuration)
	v.expandAll(true)
	got := gridLabels(v)
	if got[0] != "▾ name: batch  (2 events)" || got[1] != "  ▾ duration: 20  (1 event)" || got[2] != "batch" {
		t.Errorf("nested rows %q", got[:3])
	}
}

func TestXEventGroupMouseKeepsSelectionAndActivationDistinct(t *testing.T) {
	for _, glyph := range []bool{false, true} {
		name := "second click"
		if glyph {
			name = "glyph"
		}
		t.Run(name, func(t *testing.T) {
			v := groupedViewer(t)
			v.Grid.SetColumnWidth(0, 40)
			v.Grid.SetSelectedRow(groupRow(v, "batch"))
			row := groupRow(v, "rpc")
			g, ok := v.groupAt(row)
			if !ok {
				t.Fatal("setup: rpc group not found")
			}
			x := v.Grid.Bounds().X + 8
			if glyph {
				x = v.Grid.Bounds().X + 1
			}
			y := v.Grid.Bounds().Y + 2 + row
			v.Details.Scroll = 5
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
			if v.Grid.SelectedRow() != row || v.hierarchy.Expanded(xeAnchor{group: g.Key}) != glyph || v.Details.Scroll != 0 {
				t.Fatalf("first click: row %d, expanded %v, scroll %d",
					v.Grid.SelectedRow(), v.hierarchy.Expanded(xeAnchor{group: g.Key}), v.Details.Scroll)
			}
			if !glyph {
				v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
				v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
				if !v.hierarchy.Expanded(xeAnchor{group: g.Key}) || v.Grid.SelectedRow() != row {
					t.Fatal("second click did not expand the selected group")
				}
			}
		})
	}
}

func TestXEventGroupFirstPressMustHitTheVisibleGlyphToExpand(t *testing.T) {
	for _, scrolled := range []bool{false, true} {
		t.Run(map[bool]string{false: "row number gutter", true: "scrolled aggregate"}[scrolled], func(t *testing.T) {
			v := groupedViewer(t)
			v.SetBounds(0, 0, 35, 40)
			v.toggleAggregate(xevent.Aggregate{Func: xevent.AggSum, Column: xeDuration})
			if scrolled {
				col := slices.Index(v.columns, xeDuration)
				v.Grid.SetColumnWidth(0, 30)
				v.Grid.SetColumnWidth(1, 40)
				v.Grid.SetColumnWidth(col, 15)
				v.Grid.SetSelectedCell(groupRow(v, "batch"), col)
			} else {
				v.Grid.SetRowNumbers(true)
				v.Grid.SetSelectedRow(groupRow(v, "batch"))
			}
			screen := tuikittest.NewScreen(45, 45)
			v.DrawContent(screen)
			row := groupRow(v, "rpc")
			group, ok := v.groupAt(row)
			if !ok {
				t.Fatal("setup did not retain the target group")
			}
			x, y := v.Grid.Bounds().X+1, v.Grid.Bounds().Y+2+row
			line := screen.Row(y)
			if scrolled {
				if v.Grid.ScrollCol() != slices.Index(v.columns, xeDuration) ||
					!strings.Contains(line, "SUM") || strings.Contains(line, "▸") {
					t.Fatalf("setup did not expose only the actual aggregate cell: %q", line)
				}
			} else {
				glyph := -1
				for col := range 45 {
					if screen.RuneAt(col, y) == '▸' {
						glyph = col
						break
					}
				}
				if glyph <= x+1 {
					t.Fatal("setup did not place the real glyph beyond the row-number gutter")
				}
			}
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
			if v.Grid.SelectedRow() != row || v.hierarchy.Expanded(xeAnchor{group: group.Key}) {
				t.Fatal("first press outside the rendered glyph expanded the group instead of only selecting it")
			}
		})
	}
}

func TestXEventGroupChromePressDoesNotActivateSelection(t *testing.T) {
	for _, target := range []string{"header", "blank row", "status"} {
		t.Run(target, func(t *testing.T) {
			v := groupedViewer(t)
			v.SetBounds(0, 0, 120, 40)
			v.Grid.SetColumnWidth(0, 40)
			v.Grid.SetSelectedRow(groupRow(v, "batch"))
			screen := tuikittest.NewScreen(120, 40)
			v.DrawContent(screen)
			rect := v.Grid.Bounds()
			x, y := rect.X+5, rect.Y
			switch target {
			case "blank row":
				y += 2 + len(v.hierarchy.Rows())
			case "status":
				y = rect.Bottom() - 1
			}
			if target == "header" && !strings.Contains(strings.ToLower(screen.Row(y)), "name") {
				t.Fatalf("setup did not render the actual grid header: %q", screen.Row(y))
			}
			group, ok := v.groupAt(v.Grid.SelectedRow())
			if !ok {
				t.Fatal("setup did not select a group")
			}
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
			if v.hierarchy.Expanded(xeAnchor{group: group.Key}) {
				t.Fatal("grid chrome activated the retained selected group")
			}
		})
	}
}

func TestXEventGroupReplacementDoesNotTransferAHeldDisclosurePress(t *testing.T) {
	for _, replacement := range []string{"expansion", "incoming batch", "popup-owned release"} {
		t.Run(replacement, func(t *testing.T) {
			v := groupedViewer(t)
			v.SetBounds(0, 0, 120, 40)
			v.Grid.SetColumnWidth(0, 40)
			v.setGrouping([]xevent.Column{xevent.NameColumn, xeDuration})
			v.Grid.SetSelectedRow(groupRow(v, "rpc"))
			disclosure := func(row int) (int, int) {
				t.Helper()
				s := tuikittest.NewScreen(120, 40)
				v.DrawContent(s)
				y := v.Grid.Bounds().Y + 2 + row
				for x := range 120 {
					if s.RuneAt(x, y) == '▸' || s.RuneAt(x, y) == '▾' {
						return x, y
					}
				}
				t.Fatalf("no rendered disclosure on row %d", row)
				return 0, 0
			}
			x, y := disclosure(groupRow(v, "batch"))
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			root, ok := v.groupAt(v.Grid.SelectedRow())
			if !ok || root.Value != "batch" || !v.hierarchy.Expanded(xeAnchor{group: root.Key}) {
				t.Fatal("setup did not expand the actual root on the original press")
			}
			if replacement == "incoming batch" {
				v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("attention", 7, "duration", "70")}})
			}
			row := groupRow(v, "20")
			child, ok := v.groupAt(row)
			if !ok || child.Parent == nil || child.Parent.Value != "batch" {
				t.Fatal("setup did not expose the current nested group")
			}
			x, y = disclosure(row)
			if replacement == "popup-owned release" {
				v.Grid.ShowText("Owned value", "actual replacement popup")
				if !v.OverlayActive() {
					t.Fatal("setup did not open the actual popup")
				}
			}
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			selected, ok := v.groupAt(v.Grid.SelectedRow())
			if !ok || selected.Key != root.Key || v.hierarchy.Expanded(xeAnchor{group: child.Key}) {
				t.Fatal("held disclosure input transferred to a replacement row")
			}
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
			if replacement == "popup-owned release" {
				v.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
			}
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
			event, eventOK := v.eventAt(row + 1)
			if v.OverlayActive() || v.Grid.SelectedRow() != row ||
				!v.hierarchy.Expanded(xeAnchor{group: child.Key}) || !eventOK || event.Seq != 2 {
				t.Fatal("the first fresh nested disclosure press did not expose its actual event")
			}
		})
	}
}

// A live read landing in a group above the cursor must not move it off the
// event it is on: grouped, rows are found again by identity, not index.
func TestXEventGroupedLiveUpdateKeepsTheSelectedEvent(t *testing.T) {
	v := groupedViewer(t)
	v.expandAll(true)
	v.Grid.SetSelectedRow(rowOf(v, "rpc", 3))
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("batch", 6), xeTestEvent("attention", 7)}})
	if e, ok := v.selectedEvent(); !ok || e.Seq != 3 {
		t.Errorf("selected %+v after a read above it, want rpc 3", e)
	}
	if got := gridLabels(v)[0]; got != "▸ name: attention  (1 event)" {
		t.Errorf("new group %q, want it collapsed at the top", got)
	}
	if !strings.Contains(gridLabels(v)[1], "(3 events)") {
		t.Errorf("batch group %q, want 3 events", gridLabels(v)[1])
	}
}

func TestXEventCollapseAllSelectsTheVisibleAncestorOfANestedGroup(t *testing.T) {
	v := groupedViewer(t)
	v.toggleGroupBy(xeDuration)
	v.expandAll(true)
	selected := -1
	for row := range (xeRowSource{v}).Len() {
		if group, ok := v.groupAt(row); ok && group.Level == 1 && group.Value == "20" {
			selected = row
			break
		}
	}
	if selected < 0 {
		t.Fatal("populated nested duration group is missing")
	}
	v.Grid.SetSelectedCell(selected, 0)
	v.expandAll(false)
	group, ok := v.groupAt(v.Grid.SelectedRow())
	if !ok || group.Level != 0 || group.Value != "batch" {
		t.Fatalf("collapse selected %+v instead of the hidden group's visible parent", group)
	}
}

// Find walks events in grid order, opens the collapsed group holding the
// hit, wraps, and steps back with a negative direction.
func TestXEventFindOpensTheGroupAndWraps(t *testing.T) {
	v := groupedViewer(t)
	v.Grid.SetSelectedRow(0)
	v.find = "30"
	v.findNext(1)
	if e, ok := v.selectedEvent(); !ok || e.Seq != 3 {
		t.Fatalf("found %+v, want rpc 3 (duration 30)", e)
	}
	if !v.hierarchy.Expanded(xeAnchor{group: v.groupPath(3)[0].Key}) {
		t.Error("the group holding the hit was not opened")
	}
	v.find = "rpc"
	v.findNext(1)
	v.findNext(1)
	if e, _ := v.selectedEvent(); e.Seq != 1 {
		t.Errorf("after two more: rpc %d, want the search wrapped to rpc 1", e.Seq)
	}
	v.findNext(-1)
	if e, _ := v.selectedEvent(); e.Seq != 5 {
		t.Errorf("backwards from rpc 1: rpc %d, want 5", e.Seq)
	}

	// From a group's own row, its first event is the next hit, not skipped.
	v.expandAll(false)
	v.Grid.SetSelectedRow(groupRow(v, "rpc"))
	v.findNext(1)
	if e, ok := v.selectedEvent(); !ok || e.Seq != 1 {
		t.Errorf("Find from the rpc group row: %+v, want rpc 1", e)
	}
}

func TestXEventFindUngroupedFromTheCursor(t *testing.T) {
	v := newTestXEventViewer(t, 100)
	v.applyBatch(xeBatch{events: []xevent.Event{
		xeTestEvent("a", 1, "t", "x"), xeTestEvent("b", 2, "t", "needle"), xeTestEvent("c", 3, "t", "NEEDLE"),
	}})
	v.Grid.SetSelectedRow(1)
	v.find = "needle"
	v.findNext(1)
	if selectedName(v) != "c" {
		t.Errorf("found %q, want c — the next match after the cursor, ignoring case", selectedName(v))
	}
}

func TestXEventBookmarks(t *testing.T) {
	v := newTestXEventViewer(t, 4)
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("a", 1), xeTestEvent("b", 2), xeTestEvent("c", 3)}})
	v.Grid.SetSelectedRow(0)
	v.HandleKey(tcell.NewEventKey(tcell.KeyF2, "", tcell.ModCtrl))
	v.Grid.SetSelectedRow(2)
	v.toggleBookmark()
	if (xeRowSource{v}).RowKind(0) != controls.RowMarked || (xeRowSource{v}).RowKind(1) != controls.RowNormal {
		t.Error("bookmarked rows not marked")
	}
	v.Grid.SetSelectedRow(1)
	v.HandleKey(tcell.NewEventKey(tcell.KeyF2, "", tcell.ModNone))
	if selectedName(v) != "c" {
		t.Errorf("F2 from b: %q, want c", selectedName(v))
	}
	v.HandleKey(tcell.NewEventKey(tcell.KeyF2, "", tcell.ModNone))
	if selectedName(v) != "a" {
		t.Errorf("F2 from c: %q, want a (wrapped)", selectedName(v))
	}
	v.HandleKey(tcell.NewEventKey(tcell.KeyF2, "", tcell.ModShift))
	if selectedName(v) != "c" {
		t.Errorf("Shift+F2 from a: %q, want c", selectedName(v))
	}
	// a ages out: its bookmark goes with it.
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("d", 4), xeTestEvent("e", 5)}})
	if len(v.bookmarks) != 1 {
		t.Errorf("%d bookmarks after a aged out, want 1", len(v.bookmarks))
	}
	v.clearData()
	if len(v.bookmarks) != 0 {
		t.Error("Clear Data kept bookmarks")
	}
}

// CSV keeps values whole — line breaks and commas inside quotes — where the
// tab-separated export folds them.
func TestXEventExportCSV(t *testing.T) {
	v := newTestXEventViewer(t, 100)
	v.applyBatch(xeBatch{events: []xevent.Event{
		xeTestEvent("a", 1, "batch_text", "select 1,\n2"), xeTestEvent("b", 2),
	}})
	data, err := v.exportCSV()
	if err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(strings.NewReader(string(data))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 || !slices.Equal(recs[0], []string{"name", "timestamp", "batch_text"}) ||
		recs[1][2] != "select 1,\n2" || recs[2][2] != "" {
		t.Errorf("records %q", recs)
	}
}

// CSV is written as the results grid's Export writes it: a field the event
// lacks is an empty field and an empty value "", and a text value a
// spreadsheet would run as a formula is neutralized unless Options keeps
// formulas — a negative number in a numeric column never is.
func TestXEventExportCSVMatchesGridExport(t *testing.T) {
	v := newTestXEventViewer(t, 100)
	v.applyBatch(xeBatch{events: []xevent.Event{
		xeTestEvent("a", 1, "delta", "-5", "text", "=1+1"),
		xeTestEvent("b", 2, "delta", "3", "text", ""),
		xeTestEvent("c", 3, "delta", "4"),
	}})
	lines := func() []string {
		t.Helper()
		data, err := v.exportCSV()
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	}
	got := lines()
	want := []string{"name,timestamp,delta,text", "a,*,-5,'=1+1", `b,*,3,""`, "c,*,4,"}
	if len(got) != len(want) {
		t.Fatalf("lines %q, want %d", got, len(want))
	}
	for i, w := range want {
		g := got[i]
		if i > 0 { // the timestamp is local time; don't pin it
			f := strings.Split(g, ",")
			f[1] = "*"
			g = strings.Join(f, ",")
		}
		if g != w {
			t.Errorf("line %d = %q, want %q", i, g, w)
		}
	}

	v.app.cfg.ExportKeepFormulas = true
	if got := lines(); !strings.HasSuffix(got[1], ",-5,=1+1") {
		t.Errorf("with formulas kept, line 1 = %q, want the formula as is", got[1])
	}
}

func TestXEventInsertScript(t *testing.T) {
	v := newTestXEventViewer(t, 5000)
	var evs []xevent.Event
	for i := range 1001 {
		e := xeTestEvent("rpc", uint64(i%50+1), "duration", "7", "cpu", "1.5", "text", "it's")
		if i == 1 {
			e.Fields = e.Fields[:1] // no cpu, no text: NULLs
		}
		evs = append(evs, e)
	}
	v.applyBatch(xeBatch{events: evs})
	v.session = "my trace"
	s := v.insertScript()
	for _, want := range []string{
		"CREATE TABLE [dbo].[xevents_my_trace] (",
		"[name] nvarchar(3) NULL,",
		"[timestamp] datetime2(6) NULL,",
		"[duration] bigint NULL,",
		"[cpu] float NULL,",
		"[text] nvarchar(4) NULL\n",
		", 7, 1.5, N'it''s')",
		", 7, NULL, NULL)",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("script lacks %q", want)
		}
	}
	// 1001 rows: T-SQL's 1000-row VALUES limit splits them in two.
	if n := strings.Count(s, "INSERT INTO [dbo].[xevents_my_trace]"); n != 2 {
		t.Errorf("%d INSERTs, want 2", n)
	}
	for _, bad := range []string{"NaN", "Inf", "0x10", "1e", "-", ".", "1.2.3"} {
		if isSQLNumber(bad) {
			t.Errorf("isSQLNumber(%q)", bad)
		}
	}
	for _, good := range []string{"0", "-12", "3.5", "1e5", "2.5E-3", ".5"} {
		if !isSQLNumber(good) {
			t.Errorf("!isSQLNumber(%q)", good)
		}
	}
}

// Saved settings bring back columns, filter, grouping and aggregates in
// another viewer, by name; an unreadable entry is left out and said.
func TestXEventViewSettingsRoundTrip(t *testing.T) {
	v := groupedViewer(t)
	v.toggleGroupBy(xeDuration)
	v.toggleAggregate(xevent.Aggregate{Func: xevent.AggMax, Column: xeDuration})
	v.toggleColumn("timestamp")
	f, _ := xevent.ParseFilter("duration > 15")
	v.setFilter(f)
	s := v.currentViewSetting()
	v.storeViewSetting("slow", &s)
	waitForSaves(t, v.app)

	saved := config.Load().XEventViewSettings["slow"]
	if !slices.Equal(saved.GroupBy, []string{"name", "field:duration"}) || saved.Filter != "duration > 15" ||
		!slices.Equal(saved.Aggregates, []string{"MAX:field:duration"}) || !slices.Equal(saved.Hidden, []string{"timestamp"}) {
		t.Fatalf("saved %+v", saved)
	}

	w := newTestXEventViewer(t, 100)
	w.app = v.app
	w.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("rpc", 1, "duration", "10"), xeTestEvent("rpc", 2, "duration", "20")}})
	saved.GroupBy = append(saved.GroupBy, "bogus")
	w.applyViewSetting("slow", saved)
	if !slices.Equal(w.groupBy, []xevent.Column{xevent.NameColumn, xeDuration}) || len(w.aggs) != 1 ||
		w.filter.String() != "duration > 15" || !w.hiddenCols["timestamp"] {
		t.Errorf("applied: groupBy %v aggs %v filter %q hidden %v", w.groupBy, w.aggs, w.filter.String(), w.hiddenCols)
	}
	if len(w.shown) != 1 || len(w.groups) != 1 {
		t.Errorf("filter not in force: %d shown, %d groups", len(w.shown), len(w.groups))
	}
	v.storeViewSetting("slow", nil)
	waitForSaves(t, v.app)
	if _, ok := config.Load().XEventViewSettings["slow"]; ok {
		t.Error("Delete left the setting")
	}
}

// Merge reads every listed file, then posts the events once, in timestamp
// order across the files.
func TestXEventMergeReadsEveryFileAndSortsByTime(t *testing.T) {
	const fa, fb = `C:\log\a_0_1.xel`, `C:\log\b_0_1.xel`
	dmf := func(path string) []driver.Value {
		return []driver.Value{path, path[len(`C:\log\`):], int64(0), int64(1), time.Time{}}
	}
	sc, inst := newGConn(t, slices.Concat([]fakeResponse{
		{match: "ErrorLogFileName", cols: 1, rows: [][]driver.Value{{`C:\log\ERRORLOG`}}},
		{match: "sys.dm_os_enumerate_filesystem", cols: 5, rows: [][]driver.Value{dmf(fb), dmf(fa)}},
		fileRead(fa, 1, 4), fileRead(fb, 2, 3),
	}, xeSessionResponses())...)
	r := &xeReader{sc: sc, files: "*.xel", capacity: 100}
	var got []uint64
	posts := 0
	if err := r.run(context.Background(), func(b xeBatch) {
		if len(b.events) > 0 {
			posts++
		}
		for _, e := range b.events {
			got = append(got, e.Seq)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []uint64{1, 2, 3, 4}) || posts != 1 {
		t.Errorf("events %v in %d posts, want [1 2 3 4] in one", got, posts)
	}
	if fileArgs(inst, fa) == nil || fileArgs(inst, fb) == nil {
		t.Error("a listed file was not read by its path")
	}
	if n := len(inst.StatementsIn("")); n != 0 {
		t.Errorf("a merge wrote %d statements", n)
	}
}

// Past twice the capacity a merge keeps only the newest capacity and counts
// the rest.
func TestXEventMergeKeepsTheNewest(t *testing.T) {
	evs := []xevent.Event{xeTestEvent("c", 3), xeTestEvent("a", 1), xeTestEvent("b", 2)}
	got := newestByTime(evs, 2)
	if len(got) != 2 || got[0].Name != "b" || got[1].Name != "c" {
		t.Errorf("kept %v", got)
	}
}

func TestExtendedEventsFolderOffersMerge(t *testing.T) {
	items := extendedEventsMenuItems(newTestApp(), nil, &explorerNode{}, controls.MenuItem{Label: "New Query"}, controls.MenuItem{Label: "Refresh"})
	if !slices.ContainsFunc(items, func(it controls.MenuItem) bool { return it.Label == "Merge Extended Event Files..." }) {
		t.Error("no Merge Extended Event Files on the Extended Events folder")
	}
}

// The cursor on a group row stays on that group when a new group appears
// above it, not on the row index — which is now its neighbour.
func TestXEventGroupedLiveUpdateKeepsTheSelectedGroup(t *testing.T) {
	v := groupedViewer(t)
	v.Grid.SetSelectedRow(groupRow(v, "rpc"))
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("attention", 7)}})
	if g, ok := v.groupAt(v.Grid.SelectedRow()); !ok || g.Value != "rpc" {
		t.Errorf("selected %+v after a group appeared above, want the rpc group", g)
	}
}

// Filter by This Group on an inner group filters by the whole path, so it
// shows exactly the group's events — and works on a "(no value)" group.
func TestXEventFilterByThisGroupMatchesTheWholePath(t *testing.T) {
	v := newTestXEventViewer(t, 100)
	v.applyBatch(xeBatch{events: []xevent.Event{
		xeTestEvent("rpc", 1, "db", "master"),
		xeTestEvent("batch", 2, "db", "master"),
		xeTestEvent("rpc", 3, "db", "app"),
		xeTestEvent("rpc", 4, "db", "master"),
		xeTestEvent("batch", 5),
		xeTestEvent("rpc", 6),
	}})
	db := xevent.Column{Kind: xevent.ColField, Name: "db"}
	v.setGrouping([]xevent.Column{xevent.NameColumn, db})
	v.expandAll(true)
	find := func(outer, inner string, null bool) *xevent.Group {
		for i := range (xeRowSource{v}).Len() {
			if g, ok := v.groupAt(i); ok && g.Parent != nil && g.Parent.Value == outer && g.Value == inner && g.Null == null {
				return g
			}
		}
		t.Fatalf("no group %s/%s", outer, inner)
		return nil
	}

	g := find("rpc", "master", false)
	for _, it := range v.groupMenuItems(g) {
		if it.Label == "Filter by This Group" {
			it.Action()
		}
	}
	if len(v.shown) != g.Count || len(v.shown) != 2 || v.shown[0].Seq != 1 || v.shown[1].Seq != 4 {
		t.Errorf("shown %v, want rpc 1 and 4", shownNames(v))
	}
	if v.filter.String() != "name = rpc and db = master" {
		t.Errorf("filter text %q", v.filter.String())
	}

	v.setFilter(nil)
	g = find("batch", "", true)
	var item controls.MenuItem
	for _, it := range v.groupMenuItems(g) {
		if it.Label == "Filter by This Group" {
			item = it
		}
	}
	if item.Enabled != nil && !item.Enabled() {
		t.Fatal("Filter by This Group disabled on a (no value) group")
	}
	item.Action()
	if len(v.shown) != 1 || v.shown[0].Seq != 5 {
		t.Errorf("shown %v, want batch 5 alone", shownNames(v))
	}
	if v.filter.String() != "name = batch and db is null" {
		t.Errorf("filter text %q", v.filter.String())
	}
}

// The status line counts one event and one group in the singular — found
// live as "1 groups" when a filter left a single group.
func TestXEventSummaryCountsOneInTheSingular(t *testing.T) {
	v := groupedViewer(t)
	v.filterByValue(xevent.NameColumn, "rpc")
	if s := v.summary(); !strings.HasSuffix(s, "— 1 group") {
		t.Errorf("summary %q, want it to end in \"— 1 group\"", s)
	}
	one := newTestXEventViewer(t, 100)
	one.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("rpc", 1)}})
	if s := one.summary(); !strings.HasSuffix(s, "— 1 event") {
		t.Errorf("summary %q, want it to end in \"— 1 event\"", s)
	}
}

// U5: grouped, each live batch rebuilt the grid with SetSource, which closes
// its overlay — the Show Value popup a user opened closed within a second.
// The rebuild waits while the overlay is open and lands when it closes.
func TestXEventViewerGroupedBatchWaitsForAnOpenOverlay(t *testing.T) {
	v := groupedViewer(t)
	// Show Value on a group row: the grid's own popup (no event to hand off).
	v.HandleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl))
	v.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone)) // Show Value
	v.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	viewerOpen := func() bool { v.Grid.SelectAll(); return v.Grid.SelectedText() != "" }
	if !viewerOpen() {
		t.Fatal("setup: the Show Value popup did not open")
	}
	before := gridLabels(v)
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("sp", 6, "duration", "60")}})
	if !viewerOpen() {
		t.Fatal("a live batch closed the open Show Value popup")
	}
	if got := gridLabels(v); !slices.Equal(got, before) {
		t.Fatalf("grid rows changed under the open menu: %v, was %v", got, before)
	}
	v.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
	if v.Grid.OverlayActive() {
		t.Fatal("setup: Escape left the popup open")
	}
	if groupRow(v, "sp") < 0 {
		t.Fatalf("the held batch's group never appeared after the menu closed: %v", gridLabels(v))
	}
}

// TestXEventInsertScriptHeaderIsCommentSafe pins that a line break in the
// session name or file path cannot end the header's -- comment: the name
// below would otherwise run its EXEC when the exported script is executed.
func TestXEventInsertScriptHeaderIsCommentSafe(t *testing.T) {
	v := newTestXEventViewer(t, 100)
	v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("rpc", 1, "duration", "7")}})
	for _, set := range []func(){
		func() { v.session = "x\nEXEC sp_addsrvrolemember 'evil','sysadmin';--"; v.files = "" },
		func() { v.session = "x"; v.files = "/tmp/a\r\nDROP TABLE t;--\r.xel" },
	} {
		set()
		lines := strings.Split(v.insertScript(), "\n")
		if len(lines) < 3 || !strings.HasPrefix(lines[0], "-- ") ||
			!strings.HasPrefix(lines[1], "-- timestamp") || !strings.HasPrefix(lines[2], "CREATE TABLE ") {
			t.Errorf("header broke out of its comment:\n%s", strings.Join(lines[:min(4, len(lines))], "\n"))
		}
		if strings.ContainsRune(lines[0], '\r') {
			t.Errorf("header keeps a CR: %q", lines[0])
		}
	}
}

// TestXEventInsertScriptTypesHashesAndWideText pins U4: a uint64 past
// bigint's range is decimal(20,0), not a float that rounds two hashes equal,
// and nvarchar is sized in UTF-16 code units, so an emoji counts twice.
func TestXEventInsertScriptTypesHashesAndWideText(t *testing.T) {
	v := newTestXEventViewer(t, 100)
	v.applyBatch(xeBatch{events: []xevent.Event{
		xeTestEvent("rpc", 1, "query_hash", "18446744073709551615", "plan_id", "-3", "note", "ok 😀"),
		xeTestEvent("rpc", 2, "query_hash", "18446744073709551614", "plan_id", "9223372036854775808", "note", "é"),
	}})
	v.session = "s"
	s := v.insertScript()
	for _, want := range []string{
		"[query_hash] decimal(20,0) NULL,",
		"[plan_id] decimal(20,0) NULL,",
		"[note] nvarchar(5) NULL\n",
		", 18446744073709551615, -3, N'ok 😀')",
		", 18446744073709551614, 9223372036854775808, N'é')",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("script lacks %q:\n%s", want, s)
		}
	}
	if n := utf16Len("a😀\U0010FFFF"); n != 5 {
		t.Errorf("utf16Len = %d, want 5", n)
	}
}
