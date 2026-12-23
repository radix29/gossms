package tui

import "testing"

// The expression of a DECLARE's initializer, IF, WHILE and PRINT, none of
// them a clause of a query.
func TestSQLControlExpressionCompletion(t *testing.T) {
	const query = "SELECT * FROM Customers\n"
	for _, tt := range []struct{ sql, want, absent string }{
		{"DECLARE @x int = |", "ABS", "EXISTS"},
		{"DECLARE @x int = |", "dbo.ScalarValue", "SUM"},
		{"DECLARE @x int = dbo.|", "dbo.ScalarValue", "dbo.ScAlias"},
		{"DECLARE @x int = (|", "ABS", ""},
		{"DECLARE @x varchar(10) = (1 + |", "ABS", "MAX"},
		{"DECLARE @x int = (SELECT | FROM Customers)", "Name", ""},
		{"DECLARE @x int = 1, @y decimal(10, 2) = |", "ABS", ""},
		{"DECLARE @x int = 1 |", "", "ABS"},
		{"DECLARE @x int = 1, @y |", "INT", "ABS"},
		{"DECLARE @x int |", "=", "ABS"},
		{"DECLARE @x varchar(|", "MAX", "ABS"},
		{"DECLARE @x int = CAST(1 AS |", "INT", "ABS"},

		{"IF |", "ABS", "SUM"},
		{"IF |", "EXISTS", "AND"},
		{"IF |", "dbo.ScalarValue", ""},
		{"if (|", "EXISTS", ""},
		{"IF @a |", "=", "ABS"},
		{"IF @a = |", "ABS", "EXISTS"},
		{"IF @a = 1 |", "AND", "ABS"},
		{"IF @a = 1 AND |", "EXISTS", ""},
		{"IF EXISTS (SELECT 1 FROM Customers) AND |", "ABS", "Name"},
		{"IF @a = 1 BEGIN |", "", "ABS"},
		{"IF @a = 1 PRINT 'x' ELSE |", "", "ABS"},
		{"IF @a = 1 PRINT 'x' ELSE PRINT |", "ABS", ""},
		{"IF @a = 1 SELECT | FROM Customers", "Name", ""},
		{"IF @a = 1\nsel|", "SELECT", ""},
		{"WHILE |", "EXISTS", "SUM"},
		{"WHILE @i < |", "ABS", ""},
		{"WHILE @i < 3 BEGIN |", "", "ABS"},

		{"PRINT |", "ABS", "EXISTS"},
		{"PRINT 'a' + ab|", "ABS", ""},
		{"PRINT dbo.|", "dbo.ScalarValue", ""},
		{"PRINT 'a' |", "", "ABS"},
		{"PRINT 'a'\nsel|", "SELECT", ""},

		// The query above is another statement.
		{query + "IF |", "ABS", "Name"},
		{query + "IF |", "dbo.ScalarValue", "SUM"},
		{query + "PRINT |", "ABS", "Name"},
		{query + "PRINT ABS(|", "SCHEMA_ID", "Name"},
		{"SELECT * FROM Customers c PRINT c.|", "", "Name"},
		{"CREATE PROCEDURE dbo.p AS BEGIN IF |", "EXISTS", ""},
		{"CREATE FUNCTION dbo.f() RETURNS int AS BEGIN DECLARE @x int = |", "ABS", ""},

		// IF as an option, not a statement.
		{"DROP TABLE IF |", "EXISTS", "ABS"},
		{"ALTER TABLE Customers DROP COLUMN IF |", "", "ABS"},
		{"ALTER TABLE Customers DROP CONSTRAINT IF |", "", "ABS"},
		{"DROP TABLE Customers\nIF |", "ABS", ""},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newReturnTestPanel(t)
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if tt.want != "" && !containsLabel(items, tt.want) {
				t.Errorf("missing %q in %v", tt.want, labels(items))
			}
			if tt.absent != "" && containsLabel(items, tt.absent) {
				t.Errorf("unexpected %q in %v", tt.absent, labels(items))
			}
		})
	}
}
