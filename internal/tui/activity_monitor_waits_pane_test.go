package tui

import (
	"database/sql/driver"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/core"
)

var waitsTestTime = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

// waitsSample is a two-second sample n seconds after the first.
func waitsSample(n int, rates ...activity.WaitTypeRate) activity.Sample {
	s := activity.Sample{At: waitsTestTime.Add(time.Duration(n) * time.Second), Interval: 2 * time.Second, WaitTypes: rates}
	s.Sched.Schedulers = 4
	return s
}

func waitsReading(rows ...gosmo.WaitingTaskGroup) activity.WaitingTasks {
	return activity.WaitingTasks{At: waitsTestTime, Rows: rows}
}

const waitsTestSQL = "UPDATE dbo.Orders\nSET    Status = 1;"

func newWaitsMonitor(t *testing.T) (*App, *ActivityMonitor) {
	t.Helper()
	a, _ := newStatusTestApp(t, 150, 50)
	am := NewActivityMonitor(a, &db.ServerConn{Opts: config.Connection{Server: "SQLDEMO01"}})
	t.Cleanup(am.Close)
	a.jumpToPanel(a.panels.AddPanel(am))
	am.applySample(waitsSample(0,
		activity.WaitTypeRate{Type: "LCK_M_X", MsSec: 400, SignalMsSec: 4, WaitsSec: 2},
		activity.WaitTypeRate{Type: "WRITELOG", MsSec: 100, SignalMsSec: 50, WaitsSec: 50}))
	am.setTab(amTabWaits)
	am.waitsPane.setTasks(waitsReading(
		gosmo.WaitingTaskGroup{SessionID: 71, WaitType: "LCK_M_X", Tasks: 1, WaitDurationMs: 900, BlockingSessionID: 64, Statement: waitsTestSQL},
		gosmo.WaitingTaskGroup{SessionID: 57, WaitType: "WRITELOG", Tasks: 1, WaitDurationMs: 4, BlockingSessionID: -5},
		gosmo.WaitingTaskGroup{WaitType: "THREADPOOL", Tasks: 3, WaitDurationMs: 2}))
	am.SetBounds(0, 0, 150, 50)
	amRender(am, 150, 50)
	return a, am
}

func waitsTypeRow(t *testing.T, p *amWaitsPane, name string) int {
	t.Helper()
	for i := range p.types.Data().Rows.Len() {
		if p.types.Row(i)[0] == name {
			return i
		}
	}
	t.Fatalf("no row for %s", name)
	return -1
}

// clickWaitsType clicks a wait type's row, on its category column.
func clickWaitsType(t *testing.T, am *ActivityMonitor, name string) {
	t.Helper()
	g := am.waitsPane.types
	b := g.Bounds()
	x, y := b.X+3, b.Y+2+waitsTypeRow(t, am.waitsPane, name)-g.ScrollRow()
	am.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	am.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
}

func waitsSessions(p *amWaitsPane) []string {
	var out []string
	for i := range p.tasks.Data().Rows.Len() {
		out = append(out, p.tasks.Row(i)[0])
	}
	return out
}

func TestWaitsClickFiltersAndClickingAgainClears(t *testing.T) {
	_, am := newWaitsMonitor(t)
	p := am.waitsPane
	if got := waitsSessions(p); !slices.Equal(got, []string{"71", "57", ""}) {
		t.Fatalf("unfiltered sessions = %q", got)
	}
	for range 2 {
		clickWaitsType(t, am, "LCK_M_X")
		if got := waitsSessions(p); p.selected != "LCK_M_X" || !slices.Equal(got, []string{"71"}) {
			t.Fatalf("a click filters to %s: %q", p.selected, got)
		}
		clickWaitsType(t, am, "LCK_M_X")
		if got := waitsSessions(p); len(got) != 3 || p.types.SelectedRow() != waitsTypeRow(t, p, waitsAllTypes) {
			t.Fatalf("a second click left %s on row %d: %q", p.selected, p.types.SelectedRow(), got)
		}
	}
	// Enter is the keyboard's second click.
	clickWaitsType(t, am, "WRITELOG")
	if !amKey(am, tcell.KeyEnter) || p.selected != waitsAllTypes {
		t.Fatalf("Enter left the filter on %s", p.selected)
	}
}

// The filter is kept by name: the ranking moves under it, and its type may leave
// the ranking altogether.
func TestWaitsFilterSurvivesNewRankings(t *testing.T) {
	_, am := newWaitsMonitor(t)
	p := am.waitsPane
	clickWaitsType(t, am, "LCK_M_X")
	am.applySample(waitsSample(2, activity.WaitTypeRate{Type: "WRITELOG", MsSec: 5000, WaitsSec: 1}))
	if got := p.types.Row(p.types.SelectedRow())[0]; got != "LCK_M_X" || waitsTypeRow(t, p, "WRITELOG") > p.types.SelectedRow() {
		t.Fatalf("the highlight is on %s, want LCK_M_X below WRITELOG", got)
	}
	am.store.Reset()
	am.applySample(waitsSample(4, activity.WaitTypeRate{Type: "WRITELOG", MsSec: 10, WaitsSec: 1}))
	if got := p.types.Row(p.types.SelectedRow()); got[0] != "LCK_M_X" || got[3] != "0" || p.selected != "LCK_M_X" {
		t.Fatalf("a type without waits shows %q, filter %s", got, p.selected)
	}
}

// avg weights each sample by the time it covers; the total row adds the types.
func TestWaitsRanking(t *testing.T) {
	_, am := newWaitsMonitor(t)
	long := waitsSample(8, activity.WaitTypeRate{Type: "LCK_M_X", MsSec: 800, SignalMsSec: 8, WaitsSec: 4})
	long.Interval = 6 * time.Second
	am.applySample(long)
	p := am.waitsPane
	for name, want := range map[string][]string{
		waitsAllTypes: {waitsAllTypes, "", "0", "725", "100.0", "800", "1.1x", "16.0", "45.3", "3"},
		"LCK_M_X":     {"LCK_M_X", "Locking", "0", "700", "96.6", "800", "1.1x", "3.5", "200.0", "1"},
		"WRITELOG":    {"WRITELOG", "Log", "0", "25", "3.4", "0", "0.0x", "12.5", "2.0", "50"},
	} {
		if got := p.types.Row(waitsTypeRow(t, p, name)); !slices.Equal(got[:10], want) {
			t.Errorf("%s = %q, want %q", name, got[:10], want)
		}
	}
	if got := p.typesTitle(); got != "TOP WAIT TYPES - LAST 8 SECONDS" {
		t.Errorf("title = %q", got)
	}
}

// A type waited on has a row to select before any of its time is counted.
func TestWaitsOngoingWaitIsRanked(t *testing.T) {
	_, am := newWaitsMonitor(t)
	am.waitsPane.setTasks(waitsReading(
		gosmo.WaitingTaskGroup{SessionID: 80, WaitType: "LCK_M_SCH_S", Tasks: 1, WaitDurationMs: 98000},
		gosmo.WaitingTaskGroup{SessionID: 81, WaitType: "LCK_M_SCH_S", Tasks: 2, WaitDurationMs: 1000},
		gosmo.WaitingTaskGroup{SessionID: 82, WaitType: "PAGELATCH_EX", Tasks: 1, WaitDurationMs: 1}))
	p := am.waitsPane
	i := waitsTypeRow(t, p, "LCK_M_SCH_S")
	got := p.types.Row(i)
	if got[2] != "3" || got[3] != "0" || waitsTypeRow(t, p, "PAGELATCH_EX") != i+1 {
		t.Fatalf("row %d = %q, want 3 waiting and PAGELATCH_EX next", i, got)
	}
	clickWaitsType(t, am, "LCK_M_SCH_S")
	if got := waitsSessions(p); !slices.Equal(got, []string{"80", "81"}) {
		t.Fatalf("filtered sessions = %q", got)
	}
}

// Two types trading places keep their colours.
func TestWaitsTopTypesKeepTheirColour(t *testing.T) {
	_, am := newWaitsMonitor(t)
	before := am.waits.TopTypes
	am.applySample(waitsSample(2, activity.WaitTypeRate{Type: "WRITELOG", MsSec: 9000}, activity.WaitTypeRate{Type: "BACKUPIO", MsSec: 1}))
	after := am.waits.TopTypes
	if len(after) != len(before)+1 {
		t.Fatalf("%d series, want one more than %d", len(after), len(before))
	}
	for i, s := range before[:len(before)-1] {
		if after[i].Label != s.Label || after[i].Color != s.Color {
			t.Errorf("series %d went from %s to %s", i, s.Label, after[i].Label)
		}
	}
	// Past the named ones, the rest is summed.
	var many []activity.WaitTypeRate
	for _, n := range "ABCDEFGHI" {
		many = append(many, activity.WaitTypeRate{Type: "TYPE_" + string(n), MsSec: 10000})
	}
	am.store.Reset()
	am.applySample(waitsSample(4, many...))
	if n := len(am.waits.TopTypes); n != waitTopTypes+1 || am.waits.TopTypes[n-1].Values[0] != 20000 {
		t.Errorf("series = %+v, want %d and two types in the last", am.waits.TopTypes, waitTopTypes)
	}
}

func TestWaitsTaskCells(t *testing.T) {
	_, am := newWaitsMonitor(t)
	p := am.waitsPane
	if got := p.tasks.Row(0); got[4] != "64" {
		t.Errorf("blocked by = %q, want 64", got[4])
	}
	if got := p.tasks.Row(1)[4]; got != "" {
		t.Errorf("an unknown latch owner shows as blocker %q", got)
	}
	for row, want := range []int{71, 57, 0} {
		p.tasks.SetSelectedRow(row)
		if got, ok := p.selectedSession(); got != want || ok != (want != 0) {
			t.Errorf("row %d is session %d, %v; want %d", row, got, ok, want)
		}
	}
	// Sorted, the menu still acts on the session shown.
	p.tasks.SortByColumn(0)
	for i := range 3 {
		p.tasks.SetSelectedRow(i)
		if got, ok := p.selectedSession(); ok && waitTaskRow(gosmo.WaitingTaskGroup{SessionID: got})[0] != p.tasks.Row(i)[0] {
			t.Errorf("sorted row %d shows %s but is session %d", i, p.tasks.Row(i)[0], got)
		}
	}
}

// A refresh would close the hover or menu and drop a block being copied, so the
// rows wait until the grid is let go.
func TestWaitsGridInUseKeepsItsRows(t *testing.T) {
	_, am := newWaitsMonitor(t)
	p := am.waitsPane
	b := p.tasks.Bounds()
	key := func(k tcell.Key, mod tcell.ModMask) { p.HandleKey(tcell.NewEventKey(k, "", mod)) }
	hover := func(x, y int) { am.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0)) }
	for _, tc := range []struct {
		name       string
		hold, free func()
	}{
		{"hover", func() { hover(b.Right()-10, b.Y+2) }, func() { hover(b.X+1, b.Y) }},
		{"menu", func() {
			am.HandleMouse(tcell.NewEventMouse(b.X+3, b.Y+2, tcell.Button2, 0))
			hover(b.X+3, b.Y+2)
		}, func() { key(tcell.KeyEscape, 0) }},
		{"block", func() { p.Select(waitsFocusTasks); key(tcell.KeyRight, tcell.ModShift) }, func() { key(tcell.KeyLeft, 0) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			am.waitsPane.setTasks(waitsReading(gosmo.WaitingTaskGroup{SessionID: 71, WaitType: "LCK_M_X", Statement: waitsTestSQL}))
			amRender(am, 150, 50)
			tc.hold()
			later := waitsReading(gosmo.WaitingTaskGroup{SessionID: 99, WaitType: "LCK_M_X"})
			later.At = later.At.Add(2 * time.Second)
			am.waitsPane.setTasks(later)
			amRender(am, 150, 50)
			// The status is the shown rows' time, not the newer reading's.
			if got := waitsSessions(p); !slices.Equal(got, []string{"71"}) || p.tasks.Status() != "1 waiting at 12:00:00 (held while in use)" {
				t.Fatalf("while in use the grid shows %q, status %q", got, p.tasks.Status())
			}
			tc.free()
			amRender(am, 150, 50)
			if got := waitsSessions(p); !slices.Equal(got, []string{"99"}) || p.tasks.Status() != "1 waiting at 12:00:02" {
				t.Fatalf("once let go the grid shows %q, status %q", got, p.tasks.Status())
			}
		})
	}
}

func TestWaitsStatementOpensInEditor(t *testing.T) {
	a, am := newWaitsMonitor(t)
	p := am.waitsPane
	col := len(waitTaskSet.Columns) - 1
	if !p.tasks.OnShowValue(col, waitsStatementCol, p.tasks.Row(0)[col]) {
		t.Fatal("the statement did not open")
	}
	qp, ok := a.panels.PanelAt(a.panels.ActiveIndex()).(*QueryPanel)
	if !ok || strings.TrimSpace(qp.editor.Text()) != waitsTestSQL {
		t.Fatal("the active panel is not an editor holding the statement")
	}
}

// Tab stays with the Activity Monitor's tabs, so F6 is the pane key.
func TestWaitsKeys(t *testing.T) {
	_, am := newWaitsMonitor(t)
	for _, want := range []waitsFocus{waitsFocusTypes, waitsFocusTasks, waitsFocusCharts} {
		if !amKey(am, tcell.KeyF6) || am.waitsPane.Selected() != want {
			t.Fatalf("F6 selected pane %d, want %d", am.waitsPane.Selected(), want)
		}
	}
	if !amKey(am, tcell.KeyTab) || am.tab != amTabSessions {
		t.Fatalf("Tab left the panel on tab %d, want Sessions", am.tab)
	}
}

// The tab's Kill Process asks about the selected task's session and sends the
// KILL on the collectors' connection.
func TestWaitsKillProcess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, am := newWaitsMonitor(t)
		row := sessionRow("SSMS", 4242)
		row[0] = int64(71)
		conn, fake := newGConn(t, fakeResponse{match: "WHERE  s.session_id = @p1", arg: "71", cols: 29, rows: [][]driver.Value{row}})
		am.conn, am.feedConn = conn, conn
		runner := &fabricRunnerTest{}
		am.act.runner, am.act.started, am.act.collecting = runner, true, true
		am.waitsPane.tasks.SetSelectedRow(0)
		items := am.waitsPane.tasks.OnMenuItems()
		if len(items) != 2 || items[0].Action == nil || items[1].Label != "Kill Process..." {
			t.Fatalf("menu = %+v", items)
		}
		settle := func() {
			for range 4 {
				synctest.Wait()
				a.drainPending()
			}
		}
		items[1].Action()
		settle()
		if msg := a.confirmDialog().Message(); !a.confirmDialog().Visible() || !strings.Contains(msg, "Kill session 71?") {
			t.Fatalf("confirmation = %q", msg)
		}
		a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
		a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
		settle()
		if got := killStatements(fake); len(got) != 1 || got[0] != "KILL 71" {
			t.Fatalf("statements = %v, want KILL 71", got)
		}
		if runner.triggers != 1 {
			t.Errorf("%d reads asked for after the KILL, want 1", runner.triggers)
		}
	})
}

// A sample's waiting tasks reach the grid and are not kept with the history.
func TestWaitsSampleFeedsTheTasks(t *testing.T) {
	_, am := newWaitsMonitor(t)
	s := waitsSample(2)
	s.Waiting = waitsReading(gosmo.WaitingTaskGroup{SessionID: 77, WaitType: "LCK_M_X", Tasks: 1})
	am.applySample(s)
	if got := waitsSessions(am.waitsPane); !slices.Equal(got, []string{"77"}) {
		t.Fatalf("sessions = %q, want the sample's", got)
	}
	if latest, _ := am.store.Latest(); latest.Waiting.Rows != nil {
		t.Error("the store keeps the statement texts")
	}
}

// Both dividers follow the mouse through the redraw each motion brings.
func TestWaitsDividersDrag(t *testing.T) {
	_, am := newWaitsMonitor(t)
	p := am.waitsPane
	for name, g := range map[string]interface{ Bounds() core.Rect }{"types": p.types, "tasks": p.tasks} {
		top := g.Bounds().Y
		bar := top - 2 // the section title is between
		if name == "tasks" {
			bar = top - 3 // and the advice line
		}
		am.HandleMouse(tcell.NewEventMouse(20, bar, tcell.Button1, 0))
		for step := 1; step <= 3; step++ {
			amRender(am, 150, 50)
			am.HandleMouse(tcell.NewEventMouse(20, bar-step, tcell.Button1, 0))
		}
		am.HandleMouse(tcell.NewEventMouse(20, bar-3, tcell.ButtonNone, 0))
		amRender(am, 150, 50)
		if got := g.Bounds().Y; got != top-3 {
			t.Errorf("dragging the bar over %s up 3 rows moved it from %d to %d", name, top, got)
		}
	}
}

// A pointer slipping along the row during the clearing click selected every row
// from the total down, and filtered again.
func TestWaitsClearingClickSurvivesASlip(t *testing.T) {
	_, am := newWaitsMonitor(t)
	p := am.waitsPane
	clickWaitsType(t, am, "WRITELOG")
	b := p.types.Bounds()
	y := b.Y + 2 + waitsTypeRow(t, p, "WRITELOG")
	am.HandleMouse(tcell.NewEventMouse(b.X+3, y, tcell.Button1, 0))
	am.HandleMouse(tcell.NewEventMouse(b.X+4, y, tcell.Button1, 0))
	am.HandleMouse(tcell.NewEventMouse(b.X+4, y, tcell.ButtonNone, 0))
	if p.selected != waitsAllTypes || p.types.SelectedRowCount() != 1 {
		t.Fatalf("filter %s with %d rows selected, want none and the total row", p.selected, p.types.SelectedRowCount())
	}
}

func TestWaitsMenuKeyKeepsTheFilter(t *testing.T) {
	_, am := newWaitsMonitor(t)
	clickWaitsType(t, am, "WRITELOG")
	if !am.HandleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl)) || !am.waitsPane.types.OverlayActive() || am.waitsPane.selected != "WRITELOG" {
		t.Fatalf("Ctrl+Space: menu %v, filter %s", am.waitsPane.types.OverlayActive(), am.waitsPane.selected)
	}
}

// The ranking that arrives while the grid is held may lack the type then clicked.
func TestWaitsFilterOnATypeGoneFromTheHeldRanking(t *testing.T) {
	_, am := newWaitsMonitor(t)
	p := am.waitsPane
	b := p.types.Bounds()
	y := b.Y + 2 + waitsTypeRow(t, p, "THREADPOOL")
	menu := func(btn tcell.ButtonMask) { am.HandleMouse(tcell.NewEventMouse(b.X+3, y, btn, 0)) }
	menu(tcell.Button2) // opens the menu, and selects the type
	menu(tcell.ButtonNone)
	p.selected = waitsAllTypes // as if chosen only after the reading below
	p.setTasks(waitsReading())
	if got := p.types.Status(); got != "3 wait types (held while in use)" {
		t.Fatalf("status = %q", got)
	}
	p.selectType(p.types.SelectedRow())
	p.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
	amRender(am, 150, 50)
	if got := p.types.Row(p.types.SelectedRow())[0]; got != "THREADPOOL" || p.selected != "THREADPOOL" || p.typesDirty {
		t.Fatalf("the highlight is on %s, the filter on %s", got, p.selected)
	}
}

func TestWaitsSortsRatiosAsNumbers(t *testing.T) {
	_, am := newWaitsMonitor(t)
	for n := range 10 {
		am.applySample(waitsSample(2+2*n, activity.WaitTypeRate{Type: "WRITELOG", MsSec: 100}))
	}
	am.applySample(waitsSample(22, activity.WaitTypeRate{Type: "WRITELOG", MsSec: 300}, activity.WaitTypeRate{Type: "BACKUPIO", MsSec: 9000}))
	p := am.waitsPane
	p.types.SortByColumn(slices.Index(waitTypeSet.Columns, waitsRatioCol))
	if w, b := waitsTypeRow(t, p, "WRITELOG"), waitsTypeRow(t, p, "BACKUPIO"); w > b {
		t.Fatalf("%s sorts after %s", p.types.Row(w)[6], p.types.Row(b)[6])
	}
}

// The collector replaces the rows every few seconds, which threw a scrolled grid
// back to its selected row.
func TestWaitsRefreshKeepsTheScroll(t *testing.T) {
	_, am := newWaitsMonitor(t)
	var many []activity.WaitTypeRate
	for i := range 40 {
		many = append(many, activity.WaitTypeRate{Type: "TYPE_" + string(rune('A'+i)), MsSec: float64(1000 - i)})
	}
	am.applySample(waitsSample(2, many...))
	amRender(am, 150, 50)
	g := am.waitsPane.types
	am.HandleMouse(tcell.NewEventMouse(g.Bounds().X+3, g.Bounds().Y+3, tcell.WheelDown, 0))
	at := g.ScrollRow()
	am.applySample(waitsSample(4, many...))
	if at == 0 || g.ScrollRow() != at {
		t.Fatalf("a refresh scrolled the wait types from row %d to %d", at, g.ScrollRow())
	}
}

func TestWaitsFollowTheMaxCellLengthOption(t *testing.T) {
	a, am := newWaitsMonitor(t)
	g := am.waitsPane.tasks
	col := slices.Index(waitTaskSet.Columns, "application")
	read := waitsReading(gosmo.WaitingTaskGroup{SessionID: 71, WaitType: "LCK_M_X", ProgramName: strings.Repeat("p", 60)})
	a.cfg.MaxCellLength = 40
	am.waitsPane.setTasks(read)
	before := g.ColumnWidth(col)
	a.cfg.MaxCellLength = 10
	am.waitsPane.setTasks(read)
	if after := g.ColumnWidth(col); after >= before {
		t.Fatalf("application stays %d wide, was %d, after the option went to 10", after, before)
	}
}

// Beside Object Explorer the advice is wider than the pane, and its end was cut
// off with no way to read it.
func TestWaitsAdviceWrapsInANarrowPane(t *testing.T) {
	_, am := newWaitsMonitor(t)
	p := am.waitsPane
	clickWaitsType(t, am, "WRITELOG")
	am.SetBounds(0, 0, 60, 50)
	s := amRender(am, 60, 50)
	b := p.tasks.Bounds()
	var got []string
	for y := b.Y - 2; y < b.Y; y++ {
		got = append(got, strings.TrimSpace(s[y]))
	}
	if text := strings.Join(got, " "); text != waitCheck("WRITELOG") {
		t.Fatalf("the advice reads %q, want %q", text, waitCheck("WRITELOG"))
	}
}

// A short pane has no title, so the status alone says the tasks are filtered.
func TestWaitsStatusNamesTheFilter(t *testing.T) {
	_, am := newWaitsMonitor(t)
	clickWaitsType(t, am, "LCK_M_X")
	if got := am.waitsPane.tasks.Status(); got != "1 waiting on LCK_M_X at 12:00:00" {
		t.Fatalf("status = %q", got)
	}
}

func TestWaitsCloseDropsTheStatements(t *testing.T) {
	_, am := newWaitsMonitor(t)
	am.Close()
	p := am.waitsPane
	if p.read.Rows != nil || p.view.Rows != nil || p.shown != nil || p.tasks.Data().Rows.Len() != 0 || p.stats != nil {
		t.Fatal("a closed monitor keeps the waiting tasks' statements")
	}
}

// On an 80x24 terminal the panel is 20 rows high, and both grids showed headers
// and status without a single row.
func TestWaitsShortPaneShowsRows(t *testing.T) {
	a, am := newWaitsMonitor(t)
	p := am.waitsPane
	a.cfg.MaxCellLength = config.DefaultMaxCellLength
	p.setTasks(p.read)
	for h := 20; h <= 50; h++ {
		am.SetBounds(0, 0, 58, h)
		screen := strings.Join(amRender(am, 58, h), "\n")
		for _, want := range []string{waitsAllTypes, "LCK_M_X", "      71|", "      57|"} {
			if !strings.Contains(screen, want) {
				t.Fatalf("%d rows high, no %q:\n%s", h, want, screen)
			}
		}
		if p.charts.Bounds().H < waitsChartMinRows {
			t.Fatalf("%d rows high, the charts have %d", h, p.charts.Bounds().H)
		}
	}
	// A bar the user moved stays where it was put.
	p.Focus(true)
	p.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModCtrl))
	moved := p.split.Ratio()
	am.SetBounds(0, 0, 58, 24)
	amRender(am, 58, 24)
	if p.split.Ratio() != moved {
		t.Fatalf("a resize moved the bar from %v to %v", moved, p.split.Ratio())
	}
}
