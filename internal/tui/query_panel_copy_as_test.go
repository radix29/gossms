package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/controls"
)

// copyAs runs the results grid's Copy As item label and returns what it copied.
func copyAs(t *testing.T, qp *QueryPanel, label string) string {
	t.Helper()
	old := clipboardWriter
	got := make(chan string, 1)
	clipboardWriter = func(s string) bool { got <- s; return true }
	defer func() { clipboardWriter = old }()
	var item *controls.MenuItem
	for _, it := range qp.results.OnMenuItems()[0].Sub {
		if it.Label == label {
			item = &it
		}
	}
	if item == nil {
		t.Fatalf("no %s item", label)
	}
	item.Action()
	return <-got
}

// The rows go in the order shown, whole for one cell or one column's block,
// with NULL apart from the string.
func TestCopyAsInsert(t *testing.T) {
	qp, _ := sortTestQueryPanel(t)
	qp.runText = `SELECT * FROM app.[T] WHERE n > (SELECT 1 FROM App.t)`
	qp.setResultSort(1, true) // n descending, NULL last
	qp.results.SetSelectedCell(0, 1)
	qp.results.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModShift))
	want := `INSERT INTO [App].[t] ([name], [n], [amount]) VALUES
  (N'gamma', 9007199254740993, NULL),
  (N'delta', 9007199254740992, 0.10);
`
	if got := copyAs(t, qp, "INSERT Statements"); got != want {
		t.Errorf("copied\n%s\nwant\n%s", got, want)
	}
	// A block over several columns is those columns.
	qp.results.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModShift))
	if got := copyAs(t, qp, "INSERT Statements"); !strings.Contains(got, `([n], [amount]) VALUES`) {
		t.Errorf("copied\n%s", got)
	}
	if got := copyAs(t, qp, "IN (...) List"); got != "IN (0.10)" {
		t.Errorf("copied %s", got)
	}
}

func TestInsertTarget(t *testing.T) {
	for text, want := range map[string]string{
		"SELECT * FROM t":                    "[t]",
		"SELECT 1 FROM [S].[T x] a":          "[S].[T x]",
		"SELECT 1 FROM db..t":                "[db]..[t]",
		"SELECT 1 FROM db.s.t":               "[db].[s].[t]",
		"SELECT * FROM a JOIN b ON 1 = 1":    insertTargetUnknown,
		"SELECT 1":                           insertTargetUnknown,
		"SELECT * FROM t; SELECT * FROM s.t": insertTargetUnknown,
	} {
		if got, ok := insertTarget(text); got != want || ok != (want != insertTargetUnknown) {
			t.Errorf("%s: %s, %v; want %s", text, got, ok, want)
		}
	}
}

func TestInsertStatementsBatch(t *testing.T) {
	c := copiedCells{set: query.ResultSet{Columns: []string{""}, ColumnTypes: []string{"int"}}, cols: []int{0}}
	for i := range insertBatch + 1 {
		c.set.Rows, c.rows = append(c.set.Rows, []string{"1"}), append(c.rows, i)
	}
	got, err := insertStatements(c, "t")
	if n := strings.Count(got, "INSERT INTO t ([Column1])"); err != nil || n != 2 || strings.Count(got, ";\n") != 2 ||
		!strings.HasSuffix(got, "VALUES\n  (1);\n") {
		t.Errorf("%v, %d statements, ending %q", err, n, got[len(got)-40:])
	}
}

func TestCopyAsInListAndMarkdown(t *testing.T) {
	set := query.ResultSet{Columns: []string{"n", "a|b"}, ColumnTypes: []string{"int", "varchar(9)"},
		Rows: [][]string{{"3", "x|y\nz"}, {"1", "<b>"}, {"3", "NULL"}, {"NULL", ""}}}
	set.MarkNull(3, 0)
	c := copiedCells{set: set, rows: []int{0, 1, 2, 3}, cols: []int{0, 1}}
	if text, status, err := copyAsInList(c); err != nil || text != "IN (3, 1)" || !strings.Contains(status, "2 distinct value(s) of n; 1 NULL(s) left out") {
		t.Errorf("%s, %s, %v", text, status, err)
	}
	if _, _, err := copyAsInList(copiedCells{set: set, rows: []int{3}, cols: []int{0}}); err == nil {
		t.Error("an IN list of NULLs was copied")
	}
	want := "| n | a\\|b |\n| ---: | --- |\n| 3 | x\\|y<br>z |\n| 1 | &lt;b&gt; |\n| 3 | NULL |\n| NULL |  |\n"
	if got, _, _ := copyAsMarkdown(c); got != want {
		t.Errorf("%s\nwant\n%s", got, want)
	}
	one := func(typ, cell string) (string, string, error) {
		return copyAsInList(copiedCells{set: query.ResultSet{Columns: []string{"x"}, ColumnTypes: []string{typ},
			Rows: [][]string{{cell}}}, rows: []int{0}, cols: []int{0}})
	}
	if text, _, _ := one("real", "0.1"); text != "IN (CAST(1.0000000000000001E-01 AS real))" {
		t.Errorf("a real: %s", text)
	}
	if _, status, _ := one("sql_variant", "5"); !strings.Contains(status, "written as text") {
		t.Errorf("a sql_variant: %q", status)
	}
	if text, _, err := one("xml", "<a/>"); err == nil {
		t.Errorf("an xml IN list was copied: %s", text)
	}
}
