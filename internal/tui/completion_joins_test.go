package tui

import (
	"slices"
	"testing"

	"github.com/gdamore/tcell/v3"

	gosmo "github.com/radix29/gosmo"
)

func joinTestTable(schema, name string, cols ...string) gosmo.CatalogObject {
	o := gosmo.CatalogObject{Schema: schema, Name: name, Type: gosmo.CatalogTable}
	for _, c := range cols {
		o.Columns = append(o.Columns, gosmo.CatalogColumn{Name: c, DataType: "int"})
	}
	return o
}

func joinTestKey(schema, table string, cols []string, refSchema, refTable string, refCols []string) *gosmo.ForeignKey {
	return &gosmo.ForeignKey{Schema: schema, TableName: table, Columns: cols,
		ReferencedSchema: refSchema, ReferencedTable: refTable, ReferencedColumns: refCols}
}

func joinTestObjects() []gosmo.CatalogObject {
	return []gosmo.CatalogObject{
		joinTestTable("dbo", "Customers", "Id", "Name"),
		joinTestTable("dbo", "Orders", "Id", "CustomerId", "Bill To"),
		joinTestTable("dbo", "Lines", "OrderNo", "LineNo"),
		joinTestTable("dbo", "Ship", "OrderNo", "LineNo"),
		joinTestTable("dbo", "Staff", "Id", "ManagerId"),
		joinTestTable("dbo", "Hidden", "Id", "X"),
		joinTestTable("sales", "Region", "Id", "CustomerId"),
	}
}

func newJoinTestPanel(t *testing.T) *QueryPanel {
	t.Helper()
	qp := newTestQueryPanelWithInventory(t, "testdb", joinTestObjects())
	qp.currentInventory().setForeignKeys([]*gosmo.ForeignKey{
		joinTestKey("dbo", "Orders", []string{"CustomerId"}, "dbo", "Customers", []string{"Id"}),
		joinTestKey("dbo", "Orders", []string{"CustomerId"}, "dbo", "Customers", []string{"Id"}),
		joinTestKey("dbo", "Orders", []string{"Bill To"}, "dbo", "Customers", []string{"Id"}),
		joinTestKey("dbo", "Ship", []string{"OrderNo", "LineNo"}, "dbo", "Lines", []string{"OrderNo", "LineNo"}),
		joinTestKey("dbo", "Staff", []string{"ManagerId"}, "dbo", "Staff", []string{"Id"}),
		joinTestKey("sales", "Region", []string{"CustomerId"}, "dbo", "Customers", []string{"Id"}),
		joinTestKey("dbo", "Hidden", []string{"X"}, "", "", nil),
	})
	return qp
}

// joinConditionsAt returns the conditions offered at sql's cursor, and fails
// unless those matching at their start lead the list.
func joinConditionsAt(t *testing.T, qp *QueryPanel, sql string) []string {
	t.Helper()
	lines, row, col := linesAndCursor(t, sql)
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	var out []string
	other := false
	for _, item := range items {
		if item.Detail != joinConditionDetail {
			other = true
			continue
		}
		if other && !item.Partial {
			t.Errorf("%q: %q is not at the head of %v", sql, item.Text, labels(items))
		}
		out = append(out, item.Text)
	}
	return out
}

func TestSQLJoinConditions(t *testing.T) {
	orders := []string{"o.[Bill To] = c.Id", "o.CustomerId = c.Id"}
	for _, c := range []struct {
		sql  string
		want []string
	}{
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON |", orders},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON\n  |\nWHERE c.Id = 1", orders},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON /* fk */ |", orders},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON o|", orders},
		{"SELECT * FROM Customers c LEFT JOIN Orders o ON |", orders},
		{"SELECT * FROM testdb.dbo.Customers c JOIN dbo.Orders o ON |", orders},
		{"UPDATE o SET Id = 1 FROM dbo.Customers c JOIN dbo.Orders o ON |", orders},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON | LEFT JOIN dbo.Staff s ON s.Id = 1", orders},
		{"SELECT 1 WHERE EXISTS (SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON |)", orders},
		// The other direction, and the end the typed text starts from.
		{"SELECT * FROM dbo.Orders o JOIN dbo.Customers c ON |", []string{"c.Id = o.[Bill To]", "c.Id = o.CustomerId"}},
		{"SELECT * FROM dbo.Orders o JOIN dbo.Customers c ON o|", orders},
		{"SELECT * FROM dbo.Customers JOIN dbo.Orders ON |", []string{"Orders.[Bill To] = Customers.Id", "Orders.CustomerId = Customers.Id"}},
		{"SELECT * FROM dbo.Lines l JOIN dbo.Ship [s p] ON |", []string{"[s p].OrderNo = l.OrderNo AND [s p].[LineNo] = l.[LineNo]"}},
		{"SELECT * FROM dbo.Staff e JOIN dbo.Staff m ON |", []string{"m.Id = e.ManagerId", "m.ManagerId = e.Id"}},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Staff s ON 1 = 1 JOIN sales.Region r ON |", []string{"r.CustomerId = c.Id"}},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Staff s JOIN sales.Region r ON |", nil},

		// A condition is there, or started.
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON | o.CustomerId = c.Id", nil},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON | LEFT(o.Id, 1) = '1'", nil},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON | = c.Id", nil},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON o.Id = c.Id AND |", nil},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON 'a' = |", nil},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON - |", nil},
		// Names that do not say which table.
		{"SELECT * FROM dbo.Staff JOIN dbo.Staff ON |", nil},
		{"SELECT * FROM dbo.Customers x JOIN dbo.Orders x ON |", nil},
		{"SELECT * FROM dbo.Customers c JOIN Region r ON |", nil},
		// Not the keyed tables.
		{"WITH Orders AS (SELECT 1 AS Id) SELECT * FROM dbo.Customers c JOIN Orders o ON |", nil},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Hidden h ON |", nil},
		{"MERGE dbo.Orders o USING dbo.Customers c ON |", nil},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON o.Id = 1 WHERE |", nil},
	} {
		if got := joinConditionsAt(t, newJoinTestPanel(t), c.sql); !slices.Equal(got, c.want) {
			t.Errorf("%q:\n got %q\nwant %q", c.sql, got, c.want)
		}
	}
}

// In a case-sensitive database Orders and orders are two tables.
func TestSQLJoinConditionsCaseSensitive(t *testing.T) {
	qp := newJoinTestPanel(t)
	inv := qp.currentInventory()
	cat := &gosmo.Catalog{Schemas: []string{"dbo"}, Objects: append(joinTestObjects(), joinTestTable("dbo", "orders", "Id"))}
	inv.applyCatalog(cat, "Latin1_General_CS_AS")
	inv.setForeignKeys([]*gosmo.ForeignKey{
		joinTestKey("dbo", "Orders", []string{"CustomerId"}, "dbo", "Customers", []string{"Id"}),
	})
	if got := joinConditionsAt(t, qp, "SELECT * FROM dbo.Customers c JOIN dbo.orders o ON |"); got != nil {
		t.Errorf("dbo.orders got dbo.Orders' key: %q", got)
	}
	want := []string{"C.CustomerId = c.Id"}
	if got := joinConditionsAt(t, qp, "SELECT * FROM dbo.Customers c JOIN dbo.Orders C ON |"); !slices.Equal(got, want) {
		t.Errorf("aliases c and C: %q, want %q", got, want)
	}
}

// Without the foreign keys (a refused read) the columns are still offered.
func TestSQLJoinConditionsWithoutKeys(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", joinTestObjects())
	lines, row, col := linesAndCursor(t, "SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON |")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "CustomerId") {
		t.Errorf("items = %v, want the columns", labels(items))
	}
}

func TestSQLJoinConditionCommit(t *testing.T) {
	qp := newJoinTestPanel(t)
	qp.editor.SetText("SELECT * FROM dbo.Staff e JOIN dbo.Staff m ON ")
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, "e", tcell.ModNone))
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	if got, want := qp.editor.Text(), "SELECT * FROM dbo.Staff e JOIN dbo.Staff m ON e.Id = m.ManagerId"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
}

// A comma past a join's condition starts the next FROM item: tables, not the
// joined tables' columns.
func TestSQLCompletionAfterJoinComma(t *testing.T) {
	for _, c := range []struct {
		sql            string
		tables, column bool
	}{
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON o.CustomerId = c.Id, |", true, false},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON o.CustomerId = c.Id, dbo.|", true, false},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON o.CustomerId = c.Id, sta|", true, false},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON o.CustomerId = c.Id, | WHERE c.Id = 1", true, false},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = CASE WHEN 1 = 1 THEN 1 END, |", true, false},
		{"SELECT 1 WHERE EXISTS (SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON 1 = 1, |)", true, false},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON 1 = |", false, true},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON 1 = 1, dbo.Staff s WHERE |", false, true},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON 1 = 1 ORDER BY c.Id, |", false, true},
		// The item after the comma is in scope itself.
		{"SELECT o.| FROM dbo.Customers c JOIN dbo.Staff s ON 1 = 1, dbo.Orders o", false, true},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Staff s ON 1 = 1, dbo.Orders o WHERE o.|", false, true},
	} {
		lines, row, col := linesAndCursor(t, c.sql)
		items, _ := newJoinTestPanel(t).sqlCompletionCandidates(completionReq(lines, row, col))
		if got := containsLabel(items, "dbo.Staff"); got != c.tables {
			t.Errorf("%q: table offered = %v, want %v: %v", c.sql, got, c.tables, labels(items))
		}
		if got := containsLabel(items, "CustomerId"); got != c.column {
			t.Errorf("%q: column offered = %v, want %v: %v", c.sql, got, c.column, labels(items))
		}
	}
}
