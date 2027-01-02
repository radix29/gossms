package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/controls/editor"
)

func newColumnListTestPanel(t *testing.T) *QueryPanel {
	t.Helper()
	col := func(name string, set func(*gosmo.CatalogColumn)) gosmo.CatalogColumn {
		c := gosmo.CatalogColumn{Name: name, DataType: "int"}
		if set != nil {
			set(&c)
		}
		return c
	}
	full := gosmo.CatalogObject{Schema: "dbo", Name: "Full", Columns: []gosmo.CatalogColumn{
		col("Id", func(c *gosmo.CatalogColumn) { c.IsIdentity = true }),
		col("A", nil),
		col("Twice", func(c *gosmo.CatalogColumn) { c.IsComputed = true }),
		col("Rv", func(c *gosmo.CatalogColumn) { c.DataType = "timestamp" }),
		col("ValidFrom", func(c *gosmo.CatalogColumn) { c.GeneratedAlwaysType, c.IsHidden = 1, true }),
		col("ValidTo", func(c *gosmo.CatalogColumn) { c.GeneratedAlwaysType = 2 }),
		col("Sp", func(c *gosmo.CatalogColumn) { c.IsSparse = true }),
		col("Cs", func(c *gosmo.CatalogColumn) { c.IsColumnSet = true }),
	}}
	edge := gosmo.CatalogObject{Schema: "dbo", Name: "Edge", Columns: []gosmo.CatalogColumn{
		col("graph_id_0A", func(c *gosmo.CatalogColumn) { c.GraphType, c.IsHidden = gosmo.GraphColumnID, true }),
		col("$edge_id_0A", func(c *gosmo.CatalogColumn) { c.GraphType = gosmo.GraphColumnIDComputed }),
		col("$from_id_0A", func(c *gosmo.CatalogColumn) { c.GraphType = gosmo.GraphColumnFromIDComputed }),
		col("$to_id_0A", func(c *gosmo.CatalogColumn) { c.GraphType = gosmo.GraphColumnToIDComputed }),
		col("W", nil),
	}}
	view := joinTestTable("dbo", "V", "Id", "X")
	view.Type = gosmo.CatalogView
	only := gosmo.CatalogObject{Schema: "dbo", Name: "OnlyId", Columns: []gosmo.CatalogColumn{
		col("Id", func(c *gosmo.CatalogColumn) { c.IsIdentity = true })}}
	return newTestQueryPanelWithInventory(t, "testdb",
		append(joinTestObjects(), full, edge, view, only, joinTestTable("dbo", "Ctl", "a\rb", "c")))
}

func allColumnsAt(t *testing.T, qp *QueryPanel, sql string) (all *editor.CompletionItem, items []editor.CompletionItem) {
	t.Helper()
	lines, row, col := linesAndCursor(t, sql)
	items, _ = qp.sqlCompletionCandidates(completionReq(lines, row, col))
	for i := range items {
		if items[i].Label == allColumnsLabel {
			all = &items[i]
		}
	}
	return all, items
}

func TestSQLStarExpansion(t *testing.T) {
	const orders = "Id, CustomerId, [Bill To]"
	for _, c := range []struct{ sql, want string }{
		{"SELECT *| FROM dbo.Orders", orders},
		{"SELECT *| FROM Orders o", orders},
		{"SELECT *|\nFROM testdb.dbo.Orders o WHERE o.Id = 1", orders},
		{"SELECT DISTINCT TOP (5) PERCENT *| FROM dbo.Orders", orders},
		{"SELECT TOP 5 *| FROM dbo.Orders", orders},
		{"SELECT 1 AS n, *| FROM dbo.Orders", orders},
		{"SELECT /* c */ *|, 1 FROM dbo.Orders (NOLOCK)", orders},
		{"SELECT *| INTO #n FROM dbo.Orders", orders},
		{"INSERT INTO dbo.Ship SELECT *| FROM dbo.Lines", "OrderNo, [LineNo]"},
		{"CREATE VIEW dbo.x AS SELECT *| FROM dbo.Orders", orders},
		{"SELECT 1 WHERE EXISTS (SELECT *| FROM dbo.Orders)", orders},
		{"SELECT Id FROM dbo.Staff UNION ALL SELECT *| FROM dbo.Lines", "OrderNo, [LineNo]"},
		{"SELECT o.*| FROM dbo.Orders o JOIN dbo.Nope n ON 1 = 1", "o.Id, o.CustomerId, o.[Bill To]"},
		{"SELECT 1, [o].*| FROM dbo.Lines o", "o.OrderNo, o.[LineNo]"},
		{"SELECT *| FROM dbo.Customers c JOIN dbo.Lines ON 1 = 1", "c.Id, c.Name, Lines.OrderNo, Lines.[LineNo]"},

		{"SELECT *| FROM dbo.[Full]", "Id, A, Twice, Rv, ValidTo, Cs"},
		{"SELECT *| FROM dbo.Edge", "$edge_id, $from_id, $to_id, W"},
		{"SELECT *| FROM (SELECT * FROM dbo.[Full]) d", "Id, A, Twice, Rv, ValidTo, Cs"},
		{"SELECT *| FROM (SELECT ValidFrom, Sp, Cs FROM dbo.[Full]) d", "ValidFrom, Sp, Cs"},

		{"WITH c AS (SELECT Id, COUNT(*) n, 'x' + Name AS y FROM dbo.Customers GROUP BY Id) SELECT *| FROM c", "Id, n, y"},
		{"SELECT *| FROM (SELECT Id, STRING_AGG(Name, ',') WITHIN GROUP (ORDER BY Name) AS agg FROM dbo.Customers GROUP BY Id) d", "Id, agg"},
		{"SELECT *| FROM (SELECT Id, STRING_AGG(Name, ',') WITHIN GROUP (ORDER BY Name) FROM dbo.Customers GROUP BY Id) d", ""},
		{"WITH c (a, b) AS (SELECT x = Id, 1 FROM dbo.Nope) SELECT *| FROM c", "a, b"},
		{"WITH c AS (SELECT Id AS a FROM dbo.Nope) SELECT *| FROM c", "a"},
		{"WITH Orders AS (SELECT Id AS a FROM dbo.Nope) INSERT INTO dbo.Ship SELECT *| FROM Orders", "a"},
		{"CREATE TABLE #t (a int IDENTITY, b int); SELECT *| FROM #t", "a, b"},
		{"SELECT o.Id, o.CustomerId INTO #t FROM dbo.Orders o; SELECT *| FROM #t", "Id, CustomerId"},
		// The batch scan sees no ';': a CTE named like a statistics option.
		{"UPDATE STATISTICS dbo.Orders; WITH name AS (SELECT Id, CustomerId FROM dbo.Orders) SELECT * INTO #t FROM name;\nSELECT *| FROM #t", "Id, CustomerId"},

		// Anything unsure.
		{"SELECT *| FROM dbo.Nope", ""},
		{"SELECT *| FROM dbo.Orders o JOIN dbo.Nope n ON 1 = 1", ""},
		{"SELECT *| FROM Region", ""}, // another schema's
		{"SELECT *| FROM dbo.Staff JOIN dbo.Staff ON 1 = 1", ""},
		{"SELECT x.*| FROM dbo.Orders o", ""},
		{"SELECT *| FROM (SELECT * FROM dbo.Nope) d", ""},
		{"SELECT *| FROM (SELECT x = Id FROM dbo.Orders) d", ""},
		{"SELECT *| FROM (SELECT 'x', Id FROM dbo.Orders) d", ""},
		{"SELECT *| FROM (SELECT Id FROM dbo.Orders) d (z)", "z"},
		{"SELECT *| FROM (VALUES (1, 2)) d (a, b)", "a, b"},
		{"SELECT *| FROM dbo.Orders PIVOT (MAX(Id) FOR CustomerId IN ([1])) p", ""},
		{"SELECT *| FROM dbo.Ctl", ""},
		// Not a star, or not right after it.
		{"SELECT Id *| FROM dbo.Orders", ""},
		{"SELECT 'x' *| FROM dbo.Orders", ""},
		{"SELECT (1) *| FROM dbo.Orders", ""},
		{"SELECT COUNT(*|) FROM dbo.Orders", ""},
		{"SELECT * | FROM dbo.Orders", ""},
		{"SELECT 1 FROM dbo.Orders WHERE 2 *| 3 = 6", ""},
		{"SELECT '*| FROM dbo.Orders", ""},
		// A Fabric star's modifiers: its own text would be left behind, and a
		// derived one is kept unsure.
		{"SELECT *| EXCLUDE (Id) FROM dbo.Orders", ""},
		{"SELECT *| FROM (SELECT * EXCLUDE (Id) FROM dbo.Orders) d", ""},
	} {
		all, items := allColumnsAt(t, newColumnListTestPanel(t), c.sql)
		got := ""
		if all != nil {
			got = all.Text
			if len(items) != 1 {
				t.Errorf("%q: offered beside %v", c.sql, labels(items))
			}
		}
		if got != c.want {
			t.Errorf("%q: %q, want %q", c.sql, got, c.want)
		}
	}
}

func TestSQLInsertAllColumns(t *testing.T) {
	const orders = "Id, CustomerId, [Bill To]"
	for _, c := range []struct{ sql, want string }{
		{"INSERT INTO dbo.Orders (|", orders},
		{"INSERT INTO dbo.Orders (|)", orders},
		{"INSERT INTO dbo.Orders (|) VALUES (1)", orders},
		{"INSERT INTO dbo.Orders (|\nVALUES (1)", orders},
		{"INSERT INTO dbo.Orders (|\nSELECT 1 FROM dbo.Staff", orders},
		{"INSERT Orders (|", orders},
		{"INSERT TOP (5) PERCENT INTO [testdb]..Orders WITH (TABLOCK, HOLDLOCK) (al|", orders},
		{"WITH c AS (SELECT 1 a) INSERT INTO dbo.Orders (|) SELECT a FROM c", orders},
		{"INSERT INTO dbo.[Full] (|", "A, Cs"},
		{"INSERT INTO dbo.Edge (|", "$from_id, $to_id, W"},
		{"DECLARE @t TABLE (a int IDENTITY(1,1), b AS a, c rowversion, d int NOT NULL); INSERT INTO @t (|", "d"},
		{"CREATE TABLE #t (a int, b int)\nGO\nINSERT #t (|", "a, b"},

		{"INSERT INTO dbo.OnlyId (|", ""},
		{"INSERT INTO dbo.V (|", ""},
		{"INSERT INTO dbo.Orders (Id, |", ""},
		{"INSERT INTO dbo.Orders (|, Id)", ""},
		{"INSERT INTO dbo.Orders ([|", ""},
		{"INSERT INTO dbo.Orders (Id) VALUES (|", ""},
		{"INSERT INTO dbo.Orders VALUES (|", ""},
		{"INSERT INTO dbo.Nope (|", ""},
		{"INSERT INTO Region (|", ""},
		{"SELECT Id, Name INTO #t FROM dbo.Customers; INSERT #t (|", ""},
		{"MERGE dbo.Orders o USING dbo.Staff s ON 1 = 1 WHEN NOT MATCHED THEN INSERT (|", ""},
	} {
		got := ""
		if all, _ := allColumnsAt(t, newColumnListTestPanel(t), c.sql); all != nil {
			got = all.Text
		}
		if got != c.want {
			t.Errorf("%q: %q, want %q", c.sql, got, c.want)
		}
	}
}

func TestSQLInsertColumnList(t *testing.T) {
	for _, c := range []struct {
		sql  string
		want []string
	}{
		{"INSERT INTO dbo.Orders (|", []string{allColumnsLabel, "Bill To", "CustomerId", "Id"}},
		{"INSERT INTO dbo.Orders (Id, | [Bill To])", []string{"CustomerId"}},
		{"INSERT INTO dbo.Orders (Id, |, [Bill To])", []string{"CustomerId"}},
		{"INSERT INTO dbo.Orders ([|", []string{"Bill To", "CustomerId", "Id"}},
		{"INSERT INTO dbo.[Full] (a|", []string{"A", allColumnsLabel}},
		{"INSERT INTO dbo.[Full] (|", []string{allColumnsLabel, "A", "Cs", "Id", "Sp"}},
		{"INSERT INTO dbo.V (|", []string{"Id", "X"}},
		{"INSERT INTO dbo.Orders (zz|", nil},
	} {
		if _, items := allColumnsAt(t, newColumnListTestPanel(t), c.sql); !slices.Equal(labels(items), c.want) {
			t.Errorf("%q: %q, want %q", c.sql, labels(items), c.want)
		}
	}
}

func TestSQLColumnListsWaitForTheInventory(t *testing.T) {
	for _, sql := range []string{"SELECT *| FROM dbo.Orders", "INSERT INTO dbo.Orders (|"} {
		qp := newColumnListTestPanel(t)
		qp.currentInventory().loading = true
		if _, items := allColumnsAt(t, qp, sql); len(items) != 1 || !items[0].Placeholder {
			t.Errorf("%q: %v while loading", sql, labels(items))
		}
	}
}

func TestSQLColumnListWraps(t *testing.T) {
	var cols []string
	for i := range 40 {
		cols = append(cols, "Column"+strings.Repeat("x", i%7))
		cols[i] += string(rune('A'+i%26)) + string(rune('a'+i/26))
	}
	qp := newTestQueryPanelWithInventory(t, "testdb", []gosmo.CatalogObject{joinTestTable("dbo", "Wide", cols...)})
	all, _ := allColumnsAt(t, qp, "SELECT 1;\n  SELECT w.*| FROM dbo.Wide w")
	if all == nil {
		t.Fatal("nothing offered")
	}
	rows := strings.Split(all.Text, "\n")
	if len(rows) < 3 {
		t.Fatalf("not wrapped: %q", all.Text)
	}
	for i, row := range rows {
		if i > 0 && !strings.HasPrefix(row, strings.Repeat(" ", 9)+"w.") {
			t.Errorf("row %d is not aligned under the list: %q", i, row)
		}
		if len(row) > columnListWidth {
			t.Errorf("row %d is %d wide", i, len(row))
		}
	}
	if got := len(strings.Split(all.Text, ",")); got != len(cols) || all.Detail != "40 columns" {
		t.Errorf("%d columns, detail %q", got, all.Detail)
	}
}

// Through the editor: the star and its qualifier are replaced, and one undo
// brings them back.
func TestSQLStarExpansionCommit(t *testing.T) {
	qp := newColumnListTestPanel(t)
	const before = "SELECT o.* FROM dbo.Orders o"
	qp.editor.SetText(before)
	for range len("SELECT o.*") {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModNone))
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl))
	if !qp.editor.OverlayActive() {
		t.Fatal("no popup")
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if got, want := qp.editor.Text(), "SELECT o.Id, o.CustomerId, o.[Bill To] FROM dbo.Orders o"; got != want {
		t.Errorf("committed %q, want %q", got, want)
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyCtrlZ, "", tcell.ModCtrl))
	if got := qp.editor.Text(); got != before {
		t.Errorf("undone to %q", got)
	}
}
