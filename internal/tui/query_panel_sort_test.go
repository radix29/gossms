package tui

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/vt"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/query"
)

// sortTestQueryPanel shows two result sets: the first typed, with a NULL in each
// column, the second a one-column set. click presses and releases on a column's
// header cell through the panel's own mouse routing, drawing first as the app
// does between two clicks: the grid sizes the columns that locate the header
// cells in Draw.
func sortTestQueryPanel(t *testing.T) (qp *QueryPanel, click func(col int)) {
	t.Helper()
	a := newTestApp()
	a.cfg.MaxCellLength = config.DefaultMaxCellLength
	qp = NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 100, 30)
	scr, err := tcell.NewTerminfoScreenFromTty(vt.NewMockTerm(vt.MockOptSize{X: 100, Y: 30}))
	if err != nil {
		t.Fatal(err)
	}
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(scr.Fini)
	set := query.ResultSet{
		Columns:     []string{"name", "n", "amount"},
		ColumnTypes: []string{"nvarchar(50)", "bigint", "decimal(18,2)"},
		Rows: [][]string{
			{"beta", "9", "10.50"},
			{"NULL", "100", "2.00"},
			{"Alpha", "NULL", "-3.25"},
			{"gamma", "9007199254740993", "NULL"},
			{"delta", "9007199254740992", "0.10"},
		},
	}
	set.MarkNull(1, 0)
	set.MarkNull(2, 1)
	set.MarkNull(3, 2)
	other := query.ResultSet{Columns: []string{"x"}, ColumnTypes: []string{"int"},
		Rows: [][]string{{"2"}, {"1"}}}
	qp.setResult(&query.Result{Sets: []query.ResultSet{set, other}}, false)
	return qp, func(col int) {
		qp.Draw(scr)
		b := qp.results.Bounds()
		// Past the row-number gutter: the widest row number plus a pad each side.
		x := b.X + 1 + len(strconv.Itoa(len(qp.result.Sets[qp.tabs.ActiveIndex()].Rows))) + 2
		for i := range col {
			x += qp.results.ColumnWidth(i)
		}
		qp.HandleMouse(tcell.NewEventMouse(x, b.Y, tcell.Button1, tcell.ModNone))
		qp.HandleMouse(tcell.NewEventMouse(x, b.Y, tcell.ButtonNone, tcell.ModNone))
	}
}

func resultsColumn(qp *QueryPanel, col int) []string {
	var out []string
	for i := range len(qp.result.Sets[qp.tabs.ActiveIndex()].Rows) {
		out = append(out, qp.results.Row(i)[col])
	}
	return out
}

// A header click sorts by the column's declared type: integers exactly (two
// bigints a float64 cannot tell apart), decimals by value, text
// case-insensitively, NULL last both ways as in the Details pane. A second click
// reverses it, and the NULL marks move with their rows.
func TestResultsHeaderClickSortsByDeclaredType(t *testing.T) {
	qp, click := sortTestQueryPanel(t)

	click(1)
	if got, want := resultsColumn(qp, 1), []string{"9", "100", "9007199254740992", "9007199254740993", "NULL"}; !slices.Equal(got, want) {
		t.Fatalf("bigint ascending = %v, want %v", got, want)
	}
	if !qp.results.IsNull(4, 1) || qp.results.IsNull(0, 1) {
		t.Error("the NULL mark did not move with its row")
	}
	if col, desc := qp.results.SortIndicator(); col != 1 || desc {
		t.Errorf("indicator = (%d, %v), want (1, false)", col, desc)
	}
	click(1)
	if got, want := resultsColumn(qp, 1), []string{"9007199254740993", "9007199254740992", "100", "9", "NULL"}; !slices.Equal(got, want) {
		t.Fatalf("bigint descending = %v, want %v", got, want)
	}

	click(2)
	if got, want := resultsColumn(qp, 2), []string{"-3.25", "0.10", "2.00", "10.50", "NULL"}; !slices.Equal(got, want) {
		t.Errorf("decimal ascending = %v, want %v", got, want)
	}
	click(0)
	if got, want := resultsColumn(qp, 0), []string{"Alpha", "beta", "delta", "gamma", "NULL"}; !slices.Equal(got, want) {
		t.Errorf("nvarchar ascending = %v, want %v", got, want)
	}
	if got := qp.result.Sets[0].Rows[0][0]; got != "beta" {
		t.Errorf("the result set itself was reordered: row 0 is %q", got)
	}
}

// The cursor stays on the row it was on, not on its old index.
func TestResultsSortKeepsTheCursorOnItsRow(t *testing.T) {
	qp, click := sortTestQueryPanel(t)
	qp.results.SetSelectedCell(4, 2) // delta
	click(0)
	r, c := qp.results.SelectedCell()
	if got := qp.results.Row(r)[0]; got != "delta" || c != 2 {
		t.Errorf("cursor on %q col %d after sorting, want delta col 2", got, c)
	}
}

// Each tab keeps its own sort across a tab switch, and a new run drops them all.
func TestResultsSortIsPerTabAndPerRun(t *testing.T) {
	qp, click := sortTestQueryPanel(t)
	click(0)

	qp.tabs.SetActiveIndex(1)
	if got := resultsColumn(qp, 0); !slices.Equal(got, []string{"2", "1"}) {
		t.Errorf("second set = %v, want the server's order", got)
	}
	if col, _ := qp.results.SortIndicator(); col != -1 {
		t.Errorf("second set shows a sort indicator on column %d", col)
	}
	qp.tabs.SetActiveIndex(0)
	if got := resultsColumn(qp, 0); got[0] != "Alpha" {
		t.Errorf("first set back = %v, want it still sorted", got)
	}
	if col, _ := qp.results.SortIndicator(); col != 0 {
		t.Errorf("first set back: indicator on column %d, want 0", col)
	}

	qp.setResult(&query.Result{Sets: []query.ResultSet{{Columns: []string{"name"},
		Rows: [][]string{{"b"}, {"a"}}}}}, false)
	if got := resultsColumn(qp, 0); !slices.Equal(got, []string{"b", "a"}) {
		t.Errorf("a new run = %v, want the server's order", got)
	}
}

func TestResultsNativeSortHandlesRepeatedHeadersAndSourceIdentity(t *testing.T) {
	for _, header := range []string{"n", ""} {
		t.Run("header="+header, func(t *testing.T) {
			qp, _ := sortTestQueryPanel(t)
			set := query.ResultSet{
				Columns: []string{header, header}, ColumnTypes: []string{"int", "int"},
				Rows: [][]string{{"2", "30"}, {"10", "1"}, {"3", "2"}},
			}
			set.MarkNull(0, 0)
			other := qp.result.Sets[1]
			qp.setResult(&query.Result{Sets: []query.ResultSet{set, other}}, false)
			qp.results.SortByColumn(1)
			if got := resultsColumn(qp, 1); !slices.Equal(got, []string{"1", "2", "30"}) {
				t.Fatalf("native custom ascending sort = %v", got)
			}
			if qp.results.SourceRow(2) != 0 || !qp.results.IsNull(2, 0) {
				t.Fatal("custom sorting lost raw row identity or NULL decoration")
			}
			qp.results.SortByColumn(1)
			if got := resultsColumn(qp, 1); !slices.Equal(got, []string{"30", "2", "1"}) {
				t.Fatalf("second repeated header descending = %v", got)
			}
			qp.tabs.SetActiveIndex(1)
			qp.tabs.SetActiveIndex(0)
			if col, desc := qp.results.SortIndicator(); col != 1 || !desc ||
				qp.results.Row(0)[1] != "30" {
				t.Fatal("restoring a result tab lost its prepared order or repeated-header identity")
			}
			qp.results.SortByColumn(0)
			if got := resultsColumn(qp, 0); !slices.Equal(got, []string{"3", "10", "2"}) {
				t.Fatalf("switching repeated headers did not sort numerically with NULL last: %v", got)
			}
			if col, desc := qp.results.SortIndicator(); col != 0 || desc {
				t.Fatal("switching repeated headers reversed the wrong column")
			}
		})
	}
}

func TestResultsNativeSortCompletionKeepsOtherTabsAndTextUnchanged(t *testing.T) {
	qp, _ := sortTestQueryPanel(t)
	key := sortRunKey{result: qp.result, tab: 0, col: 1}
	qp.tabs.SetActiveIndex(1)
	qp.applyResultSort(key, []int{0, 1, 4, 3, 2})
	if got := resultsColumn(qp, 0); !slices.Equal(got, []string{"2", "1"}) {
		t.Fatal("an inactive result's sort changed the active tab")
	}
	qp.tabs.SetActiveIndex(0)
	if got := resultsColumn(qp, 1); !slices.Equal(got, []string{"9", "100", "9007199254740992", "9007199254740993", "NULL"}) {
		t.Fatal("an inactive result's completed sort was not restored")
	}
	qp.SetResultsMode(ResultsModeText)
	text := qp.resultsText.Text()
	if gamma, delta := strings.Index(text, "gamma"), strings.Index(text, "delta"); gamma < 0 || delta <= gamma {
		t.Fatalf("Results to Text lost rows or adopted the grid's display permutation:\n%s", text)
	}
	before := qp.results.Sort()
	qp.results.SortByColumn(0)
	if qp.results.Sort() != before || qp.resultsText.Text() != text {
		t.Fatal("the hidden grid accepted a sort while Results to Text was active")
	}
	qp.SetResultsMode(ResultsModeGrid)
	if qp.results.Row(2)[0] != "delta" {
		t.Fatal("switching from text lost the cached grid order")
	}
}

func TestResultsNativeSortThroughAppHeaderAndMenu(t *testing.T) {
	a, screen := newStatusTestApp(t, 120, 32)
	qp := NewQueryPanel(a, "Query")
	t.Cleanup(qp.Close)
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	qp.setResult(&query.Result{Sets: []query.ResultSet{{
		Columns: []string{"n"}, ColumnTypes: []string{"int"},
		Rows: [][]string{{"10"}, {"2"}},
	}}}, false)
	a.layoutAll()
	a.draw()
	b := qp.results.Bounds()
	for _, buttons := range []tcell.ButtonMask{tcell.Button1, tcell.ButtonNone} {
		a.handleMouse(tcell.NewEventMouse(b.X+4, b.Y, buttons, 0))
	}
	a.draw()
	if qp.results.Row(0)[0] != "2" || !qp.resultsFocused {
		t.Fatal("the real App header route did not sort and focus Query Results")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl))
	a.draw()
	capture := screen.Snapshot()
	ascending, descending, export := strings.Index(capture, "Sort Ascending"),
		strings.Index(capture, "Sort Descending"), strings.Index(capture, "Export Results")
	if !qp.results.OverlayActive() || ascending < 0 || descending <= ascending || export <= descending {
		t.Fatalf("the App did not render native sort actions before Export:\n%s", capture)
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
	if qp.tabs.ActiveIndex() != 0 {
		t.Fatal("result tab navigation escaped the native sort menu")
	}
	for range 3 { // past Export Results and Copy As
		a.handleKey(tcell.NewEventKey(tcell.KeyUp, "", 0))
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	a.draw()
	if qp.results.OverlayActive() || qp.results.Row(0)[0] != "10" {
		t.Fatalf("the App's native context-menu route did not apply descending SQL sorting:\n%s", screen.Snapshot())
	}
	t.Logf("Offline App Query Results capture:\n%s", screen.Snapshot())
}

// The cell menu's Sort items sort the cursor's column, the current order's
// withheld.
func TestResultsSortMenuItems(t *testing.T) {
	qp, _ := sortTestQueryPanel(t)
	qp.results.SetSelectedCell(0, 2)
	items := qp.results.SortMenuItems()
	if len(items) != 2 {
		t.Fatalf("menu items = %d, want 2", len(items))
	}
	items[1].Action() // Sort Descending
	if got := resultsColumn(qp, 2); got[0] != "10.50" || got[4] != "NULL" {
		t.Errorf("amount descending = %v", got)
	}
	if items[1].Enabled() || !items[0].Enabled() {
		t.Error("Sort Descending still enabled on the column sorted descending")
	}
}

// A set too large to sort on the UI goroutine says so on the status line and is
// shown sorted once the run lands. A second click while it runs reverses the
// order being produced, superseding the first run.
func TestResultsSortsALargeSetOffTheUIGoroutine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestApp()
		qp := NewQueryPanel(a, "Query 1")
		defer qp.Close()
		qp.SetBounds(0, 0, 80, 24)
		set := query.ResultSet{Columns: []string{"n"}, ColumnTypes: []string{"int"}}
		for r := range sortSyncRows + 1 {
			set.Rows = append(set.Rows, []string{strconv.Itoa((r * 7919) % (sortSyncRows + 1))})
		}
		qp.setResult(&query.Result{Sets: []query.ResultSet{set}}, false)

		qp.results.SortByColumn(0)
		if !qp.sorting() || !strings.Contains(qp.resultsStatusText(), "Sorting...") {
			t.Fatalf("status while sorting = %q, want it to say so", qp.resultsStatusText())
		}
		qp.tabs.SetActiveIndex(qp.messagesTabIndex())
		qp.tabs.SetActiveIndex(0)
		qp.results.SortByColumn(0) // reverses the restored order in flight
		synctest.Wait()
		a.drainPending()
		if !qp.sortRun.Idle() {
			t.Fatal("the latest completed sort retained its busy latch")
		}

		if got := qp.results.Row(0)[0]; got != strconv.Itoa(sortSyncRows) {
			t.Errorf("first row = %s, want the largest value (descending)", got)
		}
		if col, desc := qp.results.SortIndicator(); col != 0 || !desc {
			t.Errorf("indicator = (%d, %v), want (0, true)", col, desc)
		}
		if strings.Contains(qp.resultsStatusText(), "Sorting") {
			t.Errorf("status after the sort landed = %q, still sorting", qp.resultsStatusText())
		}

		// A new run drops a successful completion already queued for the old result.
		qp.results.SortByColumn(0)
		synctest.Wait()
		qp.clearResults()
		if qp.sorts.result != nil || len(qp.sorts.byTab) != 0 || qp.sortRunKey.result != nil {
			t.Fatal("clearing results retained the previous sorted result")
		}
		small := &query.Result{Sets: []query.ResultSet{{Columns: []string{"n"}, Rows: [][]string{{"2"}, {"1"}}}}}
		qp.setResult(small, false)
		a.drainPending()
		if got := qp.results.Row(0)[0]; got != "2" {
			t.Errorf("the new run shows %q first, want the server's order", got)
		}
		if qp.sorts.result != nil {
			t.Fatal("an obsolete completion restored the retired result's sort cache")
		}
	})
}

// sortedColumn sorts a one-column set of type typ ascending and returns the
// cells in the order shown.
func sortedColumn(t *testing.T, typ string, cells ...string) []string {
	t.Helper()
	set := query.ResultSet{Columns: []string{"c"}, ColumnTypes: []string{typ}}
	for _, c := range cells {
		set.Rows = append(set.Rows, []string{c})
	}
	perm, err := sortResultSet(t.Context(), set, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(perm))
	for i, r := range perm {
		out[i] = cells[r]
	}
	return out
}

// Decimal and money cells compare by their digits, exactly: values a float64
// rounds to one (decimal(38,0) differing in the last digit, money at its
// maximum) still order, and equal values written differently (-0, trailing
// fraction zeros) tie, keeping the server's order.
func TestResultsSortComparesDecimalsExactly(t *testing.T) {
	for _, tc := range []struct {
		typ   string
		cells []string
		want  []string
	}{
		{"decimal(38,0)",
			[]string{"99999999999999999999999999999999999999", "99999999999999999999999999999999999998", "-99999999999999999999999999999999999999", "-99999999999999999999999999999999999998"},
			[]string{"-99999999999999999999999999999999999999", "-99999999999999999999999999999999999998", "99999999999999999999999999999999999998", "99999999999999999999999999999999999999"}},
		{"decimal(10,3)",
			[]string{"10.000", "-0.500", "9.999", "0.050", "-12.000", "0.100", "0.000", "-0.000", "0.120"},
			[]string{"-12.000", "-0.500", "0.000", "-0.000", "0.050", "0.100", "0.120", "9.999", "10.000"}},
		{"money",
			[]string{"922337203685477.5807", "922337203685477.5806", "-922337203685477.5808", "12.50", "12.5"},
			[]string{"-922337203685477.5808", "12.50", "12.5", "922337203685477.5806", "922337203685477.5807"}},
		{"numeric(5,0)", []string{"7", "not a number", "-7"}, []string{"-7", "7", "not a number"}},
	} {
		if got := sortedColumn(t, tc.typ, tc.cells...); !slices.Equal(got, tc.want) {
			t.Errorf("%s ascending = %v, want %v", tc.typ, got, tc.want)
		}
	}
}

// datetimeoffset cells compare by instant, not by their wall time: 10:00 +02:00
// is before 09:00 +00:00. The same instant in two offsets ties, as ORDER BY has
// it, and every scale parses.
func TestResultsSortComparesDatetimeoffsetByInstant(t *testing.T) {
	got := sortedColumn(t, "datetimeoffset(7)",
		"2026-10-23 09:00:00.0000000 +00:00",
		"2026-10-23 10:00:00.0000000 +02:00",
		"2026-10-23 08:00:00.0000000 +00:00",
		"2026-10-23 08:30:00.5 -01:00",
		"2026-10-23 03:00:00 -05:00")
	want := []string{
		"2026-10-23 10:00:00.0000000 +02:00",
		"2026-10-23 08:00:00.0000000 +00:00",
		"2026-10-23 03:00:00 -05:00",
		"2026-10-23 09:00:00.0000000 +00:00",
		"2026-10-23 08:30:00.5 -01:00",
	}
	if !slices.Equal(got, want) {
		t.Errorf("datetimeoffset ascending =\n%v\nwant\n%v", got, want)
	}
}
