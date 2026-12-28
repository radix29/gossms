package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gokit/slicex"
	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/core"
)

func amPress(am *ActivityMonitor, k tcell.Key, s string) bool {
	return am.HandleKey(tcell.NewEventKey(k, s, tcell.ModNone))
}

func filterSessions() query.ResultSet {
	set := query.ResultSet{
		Columns:     []string{"session_id", "sql_text", "login_name", "wait_info"},
		ColumnTypes: []string{"smallint", "xml", "nvarchar(128)", "nvarchar(4000)"},
		Rows: [][]string{
			{"51", "<?query --\r\nSELECT 1 FROM Orders\r\n--?>", "alice", "NULL"},
			{"52", "<?query --\r\nUPDATE t\r\n--?>", "Bob", "(12ms)LCK_M_X"},
			{"151", "NULL", "bob", "KEY: 5:72"},
		},
	}
	set.MarkNull(0, 3)
	set.MarkNull(2, 1)
	return set
}

// filterBlock is 60 blocking 61, which blocks 62, and 63, beside 70 and 71.
func filterBlock() query.ResultSet {
	return query.ResultSet{
		Columns:     []string{"blktree", "type", "hostname", "sql text", "waittime"},
		ColumnTypes: []string{"nvarchar(10)", "nvarchar(32)", "nvarchar(128)", "xml", "bigint"},
		Rows: [][]string{
			{"60", "", "h1", "", "0"},
			{"|------  61", "LCK_M_S", "h2", "", "83000"},
			{"|         |------  62", "LCK_M_X", "h3", "", "1000"},
			{"|------  63", "LCK_M_S", "h4", "", "1000"},
			{"70", "", "h5", "", "0"},
			{"|------  71", "LCK_M_U", "h3", "", "1000"},
		},
	}
}

func filteredTab(t *testing.T, tab amTab, set query.ResultSet) (*ActivityMonitor, *amProcTab) {
	t.Helper()
	am := hostedProcMonitor(t, tab)
	am.SetActive(true)
	pt := am.procTab()
	pt.loc = activity.ProcTempDB
	pt.applyResult(&query.Result{Sets: []query.ResultSet{set}})
	return am, pt
}

func procColumn(pt *amProcTab, col int) []string {
	return slicex.Map(pt.result.Sets[0].Rows, func(row []string) string { return row[col] })
}

// Every term has to match; column:value looks in one column, a colon after
// anything else is part of the term, a NULL matches nothing and a statement's
// XML wrapper is not part of it.
func TestSessionsFilter(t *testing.T) {
	_, pt := filteredTab(t, amTabSessions, filterSessions())
	for filter, want := range map[string][]string{
		"BOB":                {"52", "151"},
		"bob lck":            {"52"},
		"login_name:bob":     {"52", "151"},
		"loginname:bob 5:72": {"151"},
		"spid:151":           {"151"},
		"sql_text:update":    {"52"},
		"login_name:update":  nil,
		"query":              nil,
		"null":               nil,
		"login_name:":        {"51", "52", "151"},
		"  ":                 {"51", "52", "151"},
	} {
		pt.setFilter(filter)
		if got := procColumn(pt, 0); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", filter, got, want)
		}
		if strings.TrimSpace(filter) != "" && !strings.Contains(pt.status, "of 3 row(s) match") {
			t.Errorf("%q: status %q", filter, pt.status)
		}
	}
}

// A blocked session keeps the chain above it, its lines redrawn, and the
// actions take the row shown.
func TestBlockFilterKeepsTheChain(t *testing.T) {
	am, pt := filteredTab(t, amTabBlock, filterBlock())
	full := procColumn(pt, 0)
	pt.setFilter("hostname:h3")
	if got, want := procColumn(pt, 0), []string{"60", "61", "62", "70", "71"}; !slices.Equal(got, want) {
		t.Fatalf("rows %v, want %v", got, want)
	}
	if !strings.HasPrefix(pt.status, `2 of 6 row(s) match "hostname:h3"`) {
		t.Errorf("status %q", pt.status)
	}
	screen := strings.Join(amRender(am, 100, 30), "\n")
	if !strings.Contains(screen, "└─ 61") || strings.Contains(screen, "├─ 61") {
		t.Errorf("61 lost its sibling, its branch did not:\n%s", screen)
	}
	pt.grid.SetSelectedRow(4)
	if spid, ok := pt.selectedSession(); !ok || spid != 71 {
		t.Errorf("the last row acts on %d", spid)
	}
	pt.setFilter("")
	if got := procColumn(pt, 0); !slices.Equal(got, full) {
		t.Errorf("cleared: %v", got)
	}
	if spid, _ := pt.selectedSession(); spid != 71 {
		t.Errorf("clearing moved the cursor to %d", spid)
	}
	pt.setFilter("wait_time:00:01:23")
	if got := procColumn(pt, 0); !slices.Equal(got, []string{"60", "61"}) {
		t.Errorf("a wait time found %v", got)
	}
}

// The filter outlives a refresh, one that finds nothing included.
func TestProcFilterOutlivesARefresh(t *testing.T) {
	_, pt := filteredTab(t, amTabSessions, filterSessions())
	pt.setFilter("alice")
	set := filterSessions()
	set.Rows = set.Rows[1:]
	pt.applyResult(&query.Result{Sets: []query.ResultSet{set}})
	if len(pt.result.Sets[0].Rows) != 0 || !strings.HasPrefix(pt.status, `0 of 2 row(s) match "alice"`) {
		t.Errorf("%v, status %q", pt.result.Sets[0].Rows, pt.status)
	}
	if _, ok := pt.selectedSession(); ok {
		t.Error("an empty grid has a session")
	}
	pt.applyResult(&query.Result{Sets: []query.ResultSet{filterSessions()}})
	if got := procColumn(pt, 0); !slices.Equal(got, []string{"51"}) {
		t.Errorf("after a refresh %v", got)
	}
}

// "/" opens the field on the last row and it takes the tab's letters; Enter
// keeps the filter, Esc in it brings the last one back, Esc in the grid clears
// it, and a press outside or another tab closes it.
func TestProcFilterField(t *testing.T) {
	am, pt := filteredTab(t, amTabSessions, filterSessions())
	amPress(am, tcell.KeyRune, "/")
	for _, r := range "bas" {
		amPress(am, tcell.KeyRune, string(r))
	}
	amPress(am, tcell.KeyBackspace2, "")
	amPress(am, tcell.KeyBackspace2, "")
	if pt.filterText != "b" || len(pt.optionsOn()) != 0 {
		t.Fatalf("filter %q, options %v", pt.filterText, pt.optionsOn())
	}
	if last := amRender(am, 100, 30)[pt.rect.Bottom()-1]; !strings.Contains(last, "Filter: [b") || !strings.Contains(last, amFilterHint) {
		t.Errorf("last row %q", last)
	}
	if pt.grid.Focused() || !pt.filter.Focused() || am.FocusedClipboardTarget() != core.ClipboardTarget(pt.filter) {
		t.Error("the open filter does not have the focus")
	}
	amPress(am, tcell.KeyDown, "")
	if spid, _ := pt.selectedSession(); spid != 151 || !pt.filterEditing {
		t.Errorf("Down in the field: session %d, editing %v", spid, pt.filterEditing)
	}
	amPress(am, tcell.KeyEnter, "")
	if pt.filterEditing || pt.filterText != "b" || !pt.grid.Focused() {
		t.Errorf("after Enter: editing %v, filter %q", pt.filterEditing, pt.filterText)
	}
	amPress(am, tcell.KeyRune, "/")
	amPress(am, tcell.KeyRune, "z")
	amPress(am, tcell.KeyEscape, "")
	if pt.filterEditing || pt.filterText != "b" || len(pt.shown) != 2 {
		t.Errorf("after Esc: editing %v, filter %q", pt.filterEditing, pt.filterText)
	}
	if !amPress(am, tcell.KeyEscape, "") || pt.filterText != "" || len(pt.shown) != 3 {
		t.Errorf("Esc in the grid left filter %q", pt.filterText)
	}
	if amPress(am, tcell.KeyEscape, "") {
		t.Error("Esc was taken with no filter to clear")
	}

	amPress(am, tcell.KeyRune, "/")
	press := func(x, y int) {
		am.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
		am.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	}
	press(pt.filter.InputX(), pt.filter.Bounds().Y)
	if !pt.filterEditing {
		t.Error("a press in the field closed it")
	}
	press(pt.rect.X+8, pt.gridRect.Y+3)
	if spid, _ := pt.selectedSession(); pt.filterEditing || spid != 52 {
		t.Errorf("a press in the grid: editing %v, session %d", pt.filterEditing, spid)
	}
	amPress(am, tcell.KeyRune, "/")
	am.setTab(amTabBlock)
	if pt.filterEditing {
		t.Error("leaving the tab left the filter open")
	}
	am.setTab(amTabHistory)
	if amPress(am, tcell.KeyRune, "/") {
		t.Error("/ was taken on a dashboard")
	}
}

// A header click sorts Sessions, numbers written as text by value and NULL
// last either way; the order outlives a filter, a refresh and an added column,
// and the row actions follow it. Block, a tree, does not sort.
func TestSessionsSort(t *testing.T) {
	sessions := func(extra bool) query.ResultSet {
		set := query.ResultSet{
			Columns:     []string{"session_id", "reads", "login_name"},
			ColumnTypes: []string{"smallint", "varchar(30)", "nvarchar(128)"},
			Rows:        [][]string{{"51", "   900", "sa"}, {"52", "NULL", "sa"}, {"53", "    -8", "bob"}, {"54", " 1,234", "sa"}},
		}
		if extra {
			set.Columns = slices.Insert(set.Columns, 1, "additional_info")
			set.ColumnTypes = slices.Insert(set.ColumnTypes, 1, "xml")
			set.Rows = slicex.Map(set.Rows, func(r []string) []string { return slices.Insert(slices.Clone(r), 1, "<a/>") })
		}
		set.MarkNull(1, slices.Index(set.Columns, "reads"))
		return set
	}
	am, pt := filteredTab(t, amTabSessions, sessions(false))
	check := func(what string, want ...string) {
		t.Helper()
		if got := procColumn(pt, 0); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
		for i, id := range want {
			if pt.grid.Row(i)[0] != id {
				t.Errorf("%s: grid row %d is %s, want %s", what, i, pt.grid.Row(i)[0], id)
			}
		}
	}
	pt.grid.SetSelectedCell(3, 1) // 54
	pt.grid.SetColumnWidth(1, 17)
	amRender(am, 100, 30)
	x := pt.gridRect.X + 1 + 3 + pt.grid.ColumnWidth(0) + 2
	for _, b := range []tcell.ButtonMask{tcell.Button1, tcell.ButtonNone} {
		am.HandleMouse(tcell.NewEventMouse(x, pt.gridRect.Y, b, 0))
	}
	check("ascending", "53", "51", "54", "52")
	if spid, _ := pt.selectedSession(); spid != 54 {
		t.Errorf("the cursor went to %d", spid)
	}
	pt.grid.SortByColumn(1)
	check("descending", "54", "51", "53", "52")
	pt.setFilter("sa")
	check("filtered", "54", "51", "52")
	pt.applyResult(&query.Result{Sets: []query.ResultSet{sessions(true)}})
	check("refreshed with a new column", "54", "51", "52")
	if col, desc := pt.grid.SortIndicator(); col != 2 || !desc || pt.grid.ColumnWidth(2) != 17 {
		t.Errorf("sort indicator %d, %v; width %d", col, desc, pt.grid.ColumnWidth(2))
	}

	_, blk := filteredTab(t, amTabBlock, filterBlock())
	blk.grid.SortByColumn(1)
	if got := procColumn(blk, 0); got[0] != "60" || len(blk.grid.SortMenuItems()) != 0 {
		t.Errorf("Block sorted: %v", got)
	}
}
