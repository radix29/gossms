package tui

import (
	"slices"
	"testing"
)

// An OUTPUT clause offered its statement's target, or every table, and no
// inserted or deleted. What each name and a bare column get from the server
// was run on 17: Msg 4104 for the target, Msg 207 for any bare column.
func TestSQLCompletionOutputClause(t *testing.T) {
	const update, merge = "UPDATE dbo.Customers SET Name = 'x' ", "MERGE dbo.Customers AS t USING dbo.Orders AS s ON t.Id = s.Id "
	const joined = " FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId"
	names := []string{"inserted", "deleted", "Customers", "c", "o", "t", "s", "OUTPUT", "Id", "Name", "Total", "dbo.Customers", "dbo.Orders"}
	columns := []string{"Id", "Name", "Email", "Total", "CustomerId"}
	customers, orders := []string{"Id", "Name", "Email"}, []string{"Id", "Total", "CustomerId"}
	for _, tc := range []struct {
		sql  string
		of   []string // the labels looked for
		want []string // the ones offered
	}{
		{update + "OUTPUT |", names, []string{"inserted", "deleted"}},
		{update + "OUTPUT Cust|", names, nil},
		{update + "OUTPUT inserted.Id, |", names, []string{"inserted", "deleted"}},
		{update + "OUTPUT CONCAT(|)", names, []string{"inserted", "deleted"}},
		{update + "OUTPUT CASE WHEN | THEN 1 END", names, []string{"inserted", "deleted"}},
		{update + "OUTPUT inserted.Id + |", names, []string{"inserted", "deleted"}},
		{update + "OUTPUT | WHERE Id = 1", names, []string{"inserted", "deleted"}},
		{update + "OUTPUT inserted.|", columns, customers},
		{update + "OUTPUT deleted.|, inserted.Id", columns, customers},
		{update + "OUTPUT Customers.|", columns, nil},
		{update + "OUTPUT inserted.Id INTO @t OUTPUT |", names, []string{"inserted", "deleted"}},
		{"UPDATE c SET Name = 'x' OUTPUT |" + joined, names, []string{"inserted", "deleted", "o"}},
		{"UPDATE c SET Name = 'x' OUTPUT inserted.|" + joined, columns, customers},
		{"UPDATE c SET Name = 'x' OUTPUT o.|" + joined, columns, orders},
		{"UPDATE c SET Name = 'x' OUTPUT c.|" + joined, columns, nil},
		{"UPDATE dbo.Customers SET Name = 'x' OUTPUT |" + joined, names, []string{"inserted", "deleted", "o"}},
		{"UPDATE TOP (5) dbo.Customers SET Name = 'x' OUTPUT inserted.|", columns, customers},
		{"WITH q AS (SELECT Id, Name FROM dbo.Customers) UPDATE q SET Name = 'x' OUTPUT inserted.|", columns, []string{"Id", "Name"}},
		{"DELETE FROM dbo.Customers OUTPUT |", names, []string{"deleted"}},
		{"DELETE dbo.Customers OUTPUT Cust|", names, nil},
		{"DELETE dbo.Customers OUTPUT deleted.|", columns, customers},
		{"DELETE dbo.Customers OUTPUT inserted.|", columns, nil},
		{"DELETE c OUTPUT |" + joined, names, []string{"deleted", "o"}},
		{"DELETE c OUTPUT deleted.|" + joined, columns, customers},
		{"INSERT INTO dbo.Customers (Id) OUTPUT |", names, []string{"inserted"}},
		{"INSERT dbo.Customers OUTPUT inserted.| SELECT * FROM dbo.Orders o", columns, customers},
		{"INSERT dbo.Customers OUTPUT | SELECT * FROM dbo.Orders o", names, []string{"inserted"}},
		{"CREATE TABLE #t (Total int);\nINSERT #t OUTPUT inserted.|", columns, []string{"Total"}},
		{"CREATE TABLE #t (Total int);\nUPDATE #t SET Total = 1 OUTPUT deleted.|", columns, []string{"Total"}},
		{"UPDATE #none SET a = 1 OUTPUT |", names, []string{"inserted", "deleted"}},
		{merge + "WHEN MATCHED THEN DELETE OUTPUT |", names, []string{"inserted", "deleted", "s"}},
		{merge + "WHEN MATCHED THEN DELETE OUTPUT deleted.|", columns, customers},
		{merge + "WHEN MATCHED THEN DELETE OUTPUT s.|", columns, orders},
		{merge + "WHEN NOT MATCHED THEN INSERT (Id) VALUES (s.Id) OUTPUT t.|", columns, nil},
		{merge + "WHEN NOT MATCHED THEN INSERT (Id) VALUES (s.Id) OUTPUT inserted.|", columns, customers},

		// After a value.
		{update + "OUTPUT inserted.Id |", []string{"INTO", "FROM", "WHERE", "VALUES", "Id", "inserted"}, []string{"INTO", "FROM", "WHERE"}},
		{update + "OUTPUT 'x' |", []string{"INTO", "inserted"}, []string{"INTO"}},
		{"INSERT dbo.Customers OUTPUT inserted.Id |", []string{"INTO", "FROM", "VALUES", "dbo.Orders"}, []string{"INTO", "VALUES"}},
		{update + "OUTPUT inserted.Name AT |", []string{"TIME ZONE", "INTO"}, []string{"TIME ZONE"}},

		// Not the clause, or past it.
		{"UPDATE dbo.Customers SET Name = output + |", names, []string{"Customers", "Id", "Name"}},
		{"UPDATE dbo.Customers SET output = |", names, []string{"Customers", "Id", "Name"}},
		{update + "OUTPUT inserted.Id WHERE |", names, []string{"Customers", "Id", "Name"}},
		{update + "OUTPUT inserted.Id INTO |", names, []string{"dbo.Customers", "dbo.Orders"}},
		{"INSERT dbo.Customers OUTPUT inserted.Id SELECT | FROM dbo.Orders o", []string{"inserted", "o", "Total"}, []string{"o", "Total"}},
		{"SELECT | FROM dbo.Customers output", []string{"inserted", "output", "Id"}, []string{"output", "Id"}},
	} {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		lines, row, col := linesAndCursor(t, tc.sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		var got []string
		for _, label := range tc.of {
			if containsLabel(items, label) {
				got = append(got, label)
			}
		}
		if !slices.Equal(got, sortedLike(tc.of, tc.want)) {
			t.Errorf("%s:\n got %q, want %q (all: %.200q)", tc.sql, got, tc.want, labels(items))
		}
	}
}

// sortedLike is the labels of want in the order of has.
func sortedLike(has, want []string) []string {
	var out []string
	for _, label := range has {
		if slices.Contains(want, label) {
			out = append(out, label)
		}
	}
	return out
}
