package tui

import (
	"slices"
	"strings"
	"testing"
)

// An expression's AT offered the object list, reading AT as its alias.
func TestSQLCompletionAtTimeZone(t *testing.T) {
	offered := func(t *testing.T, sql string) []string {
		t.Helper()
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		lines, row, col := linesAndCursor(t, sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		return labels(items)
	}
	for _, tt := range []struct{ sql, want string }{
		{"SELECT Id AT |", "TIME ZONE"},
		{"SELECT Id at ti|", "TIME ZONE"},
		{"SELECT Id AT TIME |", "ZONE"},
		{"SELECT Id AT TIME z|", "ZONE"},
		{"SELECT 'x' AT |", "TIME ZONE"},
		{"SELECT TOP (5) Id AT | FROM dbo.Customers", "TIME ZONE"},
		{"SELECT GETDATE() AT | FROM dbo.Customers", "TIME ZONE"},
		{"SELECT CAST(Id AT | AS date) FROM dbo.Customers", "TIME ZONE"},
		{"SELECT CASE WHEN 1 = 1 THEN Id AT | END FROM dbo.Customers", "TIME ZONE"},
		{"SELECT Id FROM dbo.Customers WHERE Id AT |", "TIME ZONE"},
		{"SELECT Id FROM dbo.Customers WHERE Id = Id AT |", "TIME ZONE"},
		{"SELECT Id FROM dbo.Customers WHERE Id AT TIME ZONE 'UTC' AT |", "TIME ZONE"},
		{"SELECT Id FROM dbo.Customers GROUP BY Id AT |", "TIME ZONE"},
		{"SELECT Id FROM dbo.Customers ORDER BY Id AT |", "TIME ZONE"},
		{"SELECT SUM(Id) OVER (PARTITION BY Id AT |) FROM dbo.Customers", "TIME ZONE"},
		{"UPDATE dbo.Customers SET Name = Name AT |", "TIME ZONE"},
		{"INSERT INTO dbo.Customers VALUES (GETDATE() AT |)", "TIME ZONE"},
		{"DECLARE @d datetimeoffset = GETDATE() AT |", "TIME ZONE"},
		{"IF GETDATE() AT |", "TIME ZONE"},
		{"CREATE TABLE dbo.t (a date, b AS a AT |)", "TIME ZONE"},
		{"CREATE FUNCTION dbo.f() RETURNS datetimeoffset AS BEGIN RETURN GETDATE() AT |", "TIME ZONE"},
	} {
		if got := offered(t, tt.sql); !slices.Equal(got, []string{tt.want}) {
			t.Errorf("%s: labels = %q, want %q alone", tt.sql, got, tt.want)
		}
	}
	for _, sql := range []string{
		"SELECT AT |", "SELECT Id, AT |", "SELECT a.AT |", "SELECT Id AS AT |", "SELECT Id [AT] |",
		"SELECT DISTINCT AT |", "SELECT TOP 5 AT |", "SELECT TOP (5) AT |", "SELECT TOP (5) PERCENT AT |",
		"SELECT Id FROM dbo.Customers WHERE AT |", "SELECT * FROM dbo.Customers AT |",
		"SELECT * FROM dbo.Customers c JOIN dbo.Orders AT |", "SELECT * FROM (SELECT 1 x) AT |",
		"CREATE TABLE dbo.t (a AT |)", "DECLARE @t TABLE (a int, b AT |)", "EXEC ('SELECT 1') AT |",
	} {
		if got := offered(t, sql); slices.ContainsFunc(got, func(l string) bool { return strings.HasSuffix(l, "ZONE") }) {
			t.Errorf("%s: labels = %q, want no TIME ZONE", sql, got)
		}
	}
	// AT may still be the alias.
	if got := offered(t, "SELECT Id AT fr|"); !slices.Equal(got, []string{"FROM"}) {
		t.Errorf("after an alias AT: labels = %q, want FROM", got)
	}
}

// AT TIME ZONE read as a finished expression, so the clause's next words were
// offered where its zone goes.
func TestSQLCompletionZoneOperand(t *testing.T) {
	offered := func(t *testing.T, sql string) []string {
		t.Helper()
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		lines, row, col := linesAndCursor(t, sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		return labels(items)
	}
	for _, tt := range []struct {
		before, after string
		next          string // what follows once the zone is written
	}{
		{"SELECT Id AT TIME ZONE ", "", "FROM"},
		{"SELECT Id FROM dbo.Customers WHERE Id AT TIME ZONE ", "", "="},
		{"SELECT Id FROM dbo.Customers WHERE Id = Id at time\n zone ", "", "AND"},
		{"SELECT Id FROM dbo.Customers ORDER BY Id AT TIME ZONE ", "", "DESC"},
		{"SELECT Id FROM dbo.Customers GROUP BY Id AT TIME ZONE ", "", "HAVING"},
		{"SELECT SUM(Id) OVER (PARTITION BY Id AT TIME ZONE ", ") FROM dbo.Customers", "ORDER BY"},
		{"UPDATE dbo.Customers SET Name = Name AT TIME ZONE ", "", "WHERE"},
		{"IF GETDATE() AT TIME ZONE ", "", "="},
		{"CREATE TABLE dbo.t (a date, b AS a AT TIME ZONE ", ")", "PERSISTED"},
		{"CREATE FUNCTION dbo.f() RETURNS datetimeoffset AS BEGIN RETURN GETDATE() AT TIME ZONE ", "", "END"},
	} {
		if got := offered(t, tt.before+"|"+tt.after); !slices.Contains(got, "CONCAT") || slices.Contains(got, tt.next) {
			t.Errorf("%s|: labels = %q, want functions and no %s", tt.before, got, tt.next)
		}
		for _, zone := range []string{"'UTC' ", "@z "} {
			if got := offered(t, tt.before+zone+"|"+tt.after); !slices.Contains(got, tt.next) || slices.Contains(got, "CONCAT") {
				t.Errorf("%s%s|: labels = %q, want %s and no function", tt.before, zone, got, tt.next)
			}
		}
	}
	if got := offered(t, "DECLARE @z varchar(9) = 'UTC'; SELECT Id AT TIME ZONE @|"); len(got) == 0 || got[0] != "@z" {
		t.Errorf("labels = %q, want @z first", got)
	}
	// A column named Zone is an operand like any other.
	if got := offered(t, "SELECT Id FROM dbo.Customers WHERE Zone |"); !slices.Contains(got, "=") {
		t.Errorf("after a column Zone: labels = %q, want operators", got)
	}
}
