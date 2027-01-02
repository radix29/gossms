package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls/editor"
)

func TestSQLKeywordCompletionNewStatementWithoutSemicolon(t *testing.T) {
	for _, tt := range []struct{ sql, keyword string }{
		{"SELECT TOP 10 * FROM dbo.Date\n\nSE|", "SELECT"},
		{"SELECT * FROM dbo.Customers\n  se|", "SELECT"},
		{"SELECT 1\n\nSE|", "SELECT"},
		{"SELECT Name FROM dbo.Customers WHERE Id = 1\n\nSE|", "SELECT"},
		{"SELECT Name FROM dbo.Customers ORDER BY Name DESC\n\nSE|", "SELECT"},
		{"SELECT * FROM dbo.Customers\n-- next statement\nSE|", "SELECT"},
		{"SELECT * FROM dbo.Customers\n\nGR|", "GRANT"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if !containsLabel(items, tt.keyword) {
				t.Fatalf("items %v missing new statement keyword %q", labels(items), tt.keyword)
			}
		})
	}
}

func TestSQLKeywordCompletionNewStatementPreservesContinuations(t *testing.T) {
	for _, sql := range []string{
		"SELECT * FROM dbo.Customers se|",
		"SELECT * FROM\n\nSE|",
		"SELECT Name,\n\nSE|",
		"SELECT * FROM dbo.Customers WHERE Id =\n\nSE|",
		"SELECT (SELECT Name FROM dbo.Customers\n\nSE|)",
		"SELECT CASE WHEN Id = 1 THEN Name\n\nSE| FROM dbo.Customers",
		"SELECT * FROM dbo.Customers\n\n-- SE|",
	} {
		t.Run(sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if containsLabel(items, "SELECT") {
				t.Fatalf("items %v treat an alias or unfinished expression as a new statement", labels(items))
			}
		})
	}
}

func TestSQLPivotCompletesWholeInTheEditor(t *testing.T) {
	for _, tt := range []struct{ typed, label, body string }{
		{"PIV", "PIVOT", "X\n  %sFOR  IN ()\n  ) AS p"},
		{"UNPIV", "UNPIVOT", "_value_col FOR _attribute_col IN (X)\n  ) AS u"},
	} {
		t.Run(tt.label, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			const previous = "SELECT *\n  FROM dbo.Orders o\n  "
			qp.editor.SetText(previous)
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
			for _, r := range tt.typed {
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
			}
			if !qp.editor.OverlayActive() {
				t.Fatal("PIVOT prefix did not open the completion popup")
			}
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, "X", tcell.ModNone))
			unit := strings.Repeat(" ", qp.editor.IndentWidth())
			want := previous + tt.label + " (\n  " + unit + strings.ReplaceAll(tt.body, "%s", unit)
			if got := qp.editor.Text(); got != want {
				t.Fatalf("completion produced %q, want %q", got, want)
			}
		})
	}
}

func TestSQLPivotClauseOffersAggregatesAndSourceColumns(t *testing.T) {
	const orders = "SELECT * FROM dbo.Orders o "
	for _, tt := range []struct {
		sql  string
		want []string
	}{
		{orders + "PIVOT (\n  |\n  FOR  IN ()\n) AS p", []string{"SUM", "COUNT", "AVG", "MIN", "MAX", "COUNT_BIG", "STDEV", "STDEVP", "VAR", "VARP"}},
		{orders + "PIVOT (\n  SU|\n  FOR  IN ()\n) AS p", []string{"SUM"}},
		{orders + "PIVOT (\n  SUM(|)\n  FOR  IN ()\n) AS p", []string{"CustomerId", "Id", "Total"}},
		{orders + "PIVOT (\n  SUM(Id)\n  |\n) AS p", []string{"FOR"}},
		{orders + "PIVOT (\n  SUM(Id)\n  FOR | IN ()\n) AS p", []string{"CustomerId", "Id", "Total"}},
		{orders + "PIVOT (\n  SUM(Id)\n  FOR CustomerId |\n) AS p", []string{"IN"}},
		{orders + "PIVOT (\n  SUM(Id)\n  FOR CustomerId IN (|)\n) AS p", nil},
		{orders + "UNPIVOT (\n  | FOR  IN ()\n) AS u", nil},
		{orders + "UNPIVOT (\n  v FOR | IN ()\n) AS u", nil},
		{orders + "UNPIVOT (\n  _value_col FOR _attribute_col IN (Id, |)\n) AS u", []string{"CustomerId", "Total"}},
		{orders + "JOIN dbo.Customers c ON c.Id = o.CustomerId PIVOT (\n  MAX(|)\n  FOR  IN ()\n) AS p", []string{"CustomerId", "Id", "Total", "Email", "Name"}},
		{"SELECT * FROM (SELECT Id, CustomerId FROM dbo.Orders) s PIVOT (\n  SUM(Id)\n  FOR | IN ()\n) AS p", []string{"CustomerId", "Id"}},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if got := labels(items); fmt.Sprint(got) != fmt.Sprint(tt.want) {
				t.Fatalf("labels = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSQLBlockCompletesWholeInTheEditor(t *testing.T) {
	for _, tt := range []struct{ previous, typed, want string }{
		// ~ is one indent level.
		{"", "beg", "BEGIN\n~X\nEND"},
		{"", "BEGIN TR", "BEGIN TRY\n~X\nEND TRY\nBEGIN CATCH\n~\nEND CATCH"},
		{"IF 1 = 1\n  ", "beg", "IF 1 = 1\n  BEGIN\n  ~X\n  END"},
		{"WHILE 1 = 1\n    ", "BEGIN TR", "WHILE 1 = 1\n    BEGIN TRY\n    ~X\n    END TRY\n    BEGIN CATCH\n    ~\n    END CATCH"},
	} {
		t.Run(tt.previous+tt.typed, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			qp.editor.SetText(tt.previous)
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
			for _, r := range tt.typed {
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
			}
			if !qp.editor.OverlayActive() {
				t.Fatal("BEGIN prefix did not open the completion popup")
			}
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, "X", tcell.ModNone))
			unit := strings.Repeat(" ", qp.editor.IndentWidth())
			want := strings.ReplaceAll(tt.want, "~", unit)
			if got := qp.editor.Text(); got != want {
				t.Fatalf("completion produced %q, want %q", got, want)
			}
		})
	}
}

func TestSQLBeginChoicesFollowTheContext(t *testing.T) {
	for _, tt := range []struct {
		sql          string
		want, absent []string
	}{
		{"be|", []string{"BEGIN", "BEGIN TRY", "BEGIN TRAN"}, nil},
		{"SELECT 1;\nbegin t|", []string{"TRY", "TRAN", "TRUNCATE"}, []string{"BEGIN", "dbo.Customers"}},
		{"BEGIN\n  se|", []string{"SELECT", "SET"}, nil},
		{"BEGIN TRY\n  se|", []string{"SELECT", "SET"}, nil},
		{"BEGIN TRY SELECT 1 END TRY BEGIN CATCH th|", []string{"THROW"}, nil},
		{"IF 1 = 1\n  be|", []string{"BEGIN", "BEGIN TRY"}, nil},
		{"IF EXISTS (SELECT 1 FROM dbo.Customers) be|", []string{"BEGIN"}, nil},
		{"WHILE @i < 10 |", []string{"AND", "OR", "BEGIN", "SET"}, nil},
		{"IF NOT EXISTS |", nil, []string{"AND", "SELECT", "BEGIN"}},
		{"IF @a BETWEEN 1 |", []string{"AND"}, []string{"OR", "SELECT", "BEGIN"}},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN IF 1 = 1 SET @x = 1 ELSE |", []string{"RETURN", "SET"}, []string{"EXEC", "PRINT"}},
		{"IF 1 = 1 SELECT 1 ELSE be|", []string{"BEGIN"}, nil},
		{"IF @x = |", nil, []string{"BEGIN", "SELECT"}},
		{"IF @x = 1 PRINT 'x' |", nil, []string{"AND", "OR"}},
		{"DROP TABLE IF |", []string{"EXISTS"}, []string{"BEGIN"}},
		{"CREATE PROCEDURE dbo.p AS BEGIN t|", []string{"TRY", "TRAN"}, nil},
		{"CREATE PROCEDURE dbo.p AS BEGIN SELECT 1;\nbe|", []string{"BEGIN TRY", "BEGIN TRAN"}, nil},
		{"CREATE PROCEDURE dbo.p AS be|", []string{"BEGIN", "BEGIN TRY"}, nil},
		{"CREATE PROCEDURE dbo.p AS\nBEGIN\n  SET NOCOUNT ON;\n  SELECT * FROM |", []string{"dbo.Customers"}, nil},
		{"CREATE PROCEDURE dbo.p AS\nBEGIN\n  SET NOCOUNT ON;\n  se|", []string{"SELECT", "SET"}, nil},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN IF 1 = 1 |", []string{"RETURN", "SET"}, []string{"PRINT", "BEGIN TRY", "EXEC"}},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN IF 1 = 1 BEGIN |", []string{"RETURN"}, []string{"TRY", "TRAN"}},
		{"IF @x = 1 USE |", []string{"testdb"}, []string{"AND"}},
		{"IF @x = 1 OPEN |", nil, []string{"AND", "SELECT"}},
		{"DROP SECURITY POLICY IF EXISTS p |", nil, []string{"SELECT"}},
		{"ALTER TABLE dbo.Customers DROP IF EXISTS ck |", nil, []string{"SELECT"}},
		{"IF 1 = 1\nBEGIN\n  g|", []string{"GOTO", "GRANT"}, []string{"GO"}},
		{"CREATE TABLE dbo.t (a INT REFERENCES dbo.Customers(Id) ON DELETE SET |", nil, []string{"NOCOUNT"}},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN DECLARE @x INT;\nbe|", nil, []string{"BEGIN TRY", "BEGIN TRAN"}},
		// A view's body is a query.
		{"CREATE VIEW test\nAS se|", []string{"SELECT"}, []string{"SET"}},
		{"CREATE VIEW test\nAS |", []string{"SELECT", "WITH"}, []string{"FROM"}}, // FROM-first is Fabric DW's
		{"CREATE OR ALTER VIEW dbo.v WITH SCHEMABINDING AS |", []string{"SELECT", "WITH"}, []string{"BEGIN", "INSERT"}},
		{"ALTER VIEW dbo.v (a, b) AS w|", []string{"WITH"}, nil},
		{"CREATE VIEW dbo.v AS SELECT * FROM |", []string{"dbo.Customers"}, nil},
		{"CREATE VIEW dbo.v AS SELECT 1 AS |", nil, []string{"SELECT", "WITH"}},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			for _, w := range tt.want {
				if !containsLabel(items, w) {
					t.Fatalf("missing %q in %v", w, labels(items))
				}
			}
			for _, a := range tt.absent {
				if containsLabel(items, a) {
					t.Fatalf("unexpected %q in %v", a, labels(items))
				}
			}
			for _, item := range items {
				if item.Label == "BEGIN TRAN" && (item.Text != "BEGIN TRAN" || !item.AppendSpace) {
					t.Fatalf("BEGIN TRAN = %+v, want the plain phrase", item)
				}
				if item.Label == "BEGIN" && (!strings.Contains(item.Text, "\n") || !strings.HasSuffix(item.Text, "END")) {
					t.Fatalf("BEGIN = %q, want a BEGIN … END block", item.Text)
				}
			}
		})
	}
}

func TestSQLKeywordCompletionNewStatementEditor(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	const previous = "SELECT TOP 10 * FROM dbo.Date\n\n"
	qp.editor.SetText(previous)
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
	for _, r := range "SE" {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	if !qp.editor.OverlayActive() {
		t.Fatal("new statement prefix did not open the completion popup")
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	if got, want := qp.editor.Text(), previous+"SELECT "; got != want {
		t.Fatalf("completion produced %q, want %q", got, want)
	}
}

func TestSQLKeywordCompletionContexts(t *testing.T) {
	for _, tt := range []struct {
		sql, label, text string
	}{
		{"sel|", "SELECT", "SELECT"},
		{"CREATE ta|", "TABLE", "TABLE"},
		{"CREATE or|", "OR ALTER", "OR ALTER"},
		{"CREATE OR al|", "ALTER", "ALTER"},
		{"create v| dbo.NewView AS SELECT 1 AS Id", "VIEW", "VIEW"},
		{"ALTER proc|", "PROCEDURE", "PROCEDURE"},
		{"CREATE OR ALTER fun|", "FUNCTION", "FUNCTION  ()\nRETURNS\nAS"},
		{"CREATE OR ALTER PROCEDURE dbo.p @id INT as|", "AS", "AS"},
		{"CREATE PROCEDURE dbo.p as|", "AS", "AS"},
		{"ALTER PROCEDURE dbo.p (@id INT) as|", "AS", "AS"},
		{"CREATE PROCEDURE dbo.p @id in|", "INT", "INT"},
		{"CREATE PROCEDURE dbo.p @id INT, @name va|", "VARCHAR", "VARCHAR()"},
		{"CREATE FUNCTION dbo.f(@id in|)", "INT", "INT"},
		{"CREATE PROCEDURE dbo.p @id INT = @value as|", "AS", "AS"},
		{"CREATE FUNCTION dbo.f(@id INT) ret|", "RETURNS", "RETURNS"},
		{"CREATE OR ALTER FUNCTION dbo.f(@id INT) RETURNS in|", "INT", "INT"},
		{"CREATE FUNCTION dbo.f() RETURNS ta|", "TABLE", "TABLE"},
		{"CREATE FUNCTION dbo.f() RETURNS @result ta|", "TABLE", "TABLE()"},
		{"CREATE FUNCTION dbo.f() RETURNS @result TABLE (Id in|)", "INT", "INT"},
		{"CREATE FUNCTION dbo.f() RETURNS INT as|", "AS", "AS"},
		{"ALTER FUNCTION dbo.f() RETURNS VARCHAR(50) as|", "AS", "AS"},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE as|", "AS", "AS"},
		{"CREATE FUNCTION dbo.f() RETURNS @result TABLE (Id INT) as|", "AS", "AS"},
		{"CREATE PROCEDURE dbo.p AS be|", "BEGIN", "BEGIN\n    \nEND"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS be|", "BEGIN", "BEGIN\n    \nEND"},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE AS ret|", "RETURN", "RETURN"},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE AS RETURN sel|", "SELECT", "SELECT"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN ret|", "RETURN", "RETURN"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN RETURN 1 en|", "END", "END"},
		{"CREATE FUNCTION dbo.f() RETURNS @r TABLE (Id INT) AS BEGIN RETURN en|", "END", "END"},
		{"UPDATE dbo.Customers se|", "SET", "SET"},
		{"UPDATE TOP (10) dbo.Customers se|", "SET", "SET"},
		{"UPDATE c se| FROM dbo.Customers c", "SET", "SET"},
		{"DROP TABLE if|", "IF EXISTS", "IF EXISTS"},
		{"DROP TABLE IF ex|", "EXISTS", "EXISTS"},
		{"DROP VIEW if|", "IF EXISTS", "IF EXISTS"},
		{"DROP SCHEMA if|", "IF EXISTS", "IF EXISTS"},
		{"DROP INDEX IF ex|", "EXISTS", "EXISTS"},
		{"CREATE TABLE dbo.NewTable (Id in|)", "INT", "INT"},
		{"CREATE TABLE dbo.NewTable (Name char|)", "CHAR", "CHAR()"},
		{"CREATE TABLE dbo.NewTable (Id INT, [Order] va|)", "VARCHAR", "VARCHAR()"},
		{"CREATE TABLE dbo.NewTable (Amount DECIMAL(10, 2), Name nv|)", "NVARCHAR", "NVARCHAR()"},
		{"CREATE TABLE dbo.NewTable (Id INT nu|)", "NULL", "NULL"},
		{"CREATE TABLE dbo.NewTable (Name VARCHAR(50) not|)", "NOT NULL", "NOT NULL"},
		{"CREATE TABLE dbo.NewTable (Amount DECIMAL(10, 2) NOT nu|)", "NULL", "NULL"},
		{"CREATE TABLE Billing.dbo.NewTable (Id in|)", "INT", "INT"},
		{"SELECT * fr|", "FROM", "FROM"},
		{"SELECT 'value' fr|", "FROM", "FROM"},
		{"SELECT Name FROM dbo.Customers wh|", "WHERE", "WHERE"},
		{"SELECT Name FROM dbo.Customers ord|", "ORDER BY", "ORDER BY"},
		{"SELECT Name FROM dbo.Customers gro|", "GROUP BY", "GROUP BY"},
		{"SELECT Name FROM dbo.Customers WHERE Id = 1 gr|", "GROUP BY", "GROUP BY"},
		{"SELECT ROW_NUMBER() OVER win FROM dbo.Customers WHERE Id <> 0 win|", "WINDOW", "WINDOW"},
		{"SELECT Name FROM dbo.Customers win|", "WINDOW", "WINDOW"},
		{"SELECT Name FROM dbo.Customers GROUP BY Name win|", "WINDOW", "WINDOW"},
		{"SELECT Name FROM dbo.Customers GROUP BY Name HAVING COUNT(*) > 0 win|", "WINDOW", "WINDOW"},
		{"SELECT Name FROM dbo.Customers WHERE Name = 'x' a|", "AND", "AND"},
		{"SELECT * FROM dbo.Customers WHERE Id IS DISTINCT FROM 1 a|", "AND", "AND"},
		{"SELECT * FROM dbo.Customers WHERE Id IS NOT DISTINCT FROM 1 o|", "OR", "OR"},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON c.Id IS NOT DISTINCT FROM o.CustomerId wh|", "WHERE", "WHERE"},
		{"SELECT Name FROM dbo.Customers ORDER b|", "BY", "BY"},
		{"SELECT Name FROM dbo.Customers GROUP BY Name ha|", "HAVING", "HAVING"},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId wh|", "WHERE", "WHERE"},
		{"SELECT * FROM dbo.Customers le| JOIN dbo.Orders", "LEFT JOIN", "LEFT"},
		{"SELECT ROW_NUMBER() OVER (part|", "PARTITION BY", "PARTITION BY"},
		{"SELECT ROW_NUMBER() OVER win FROM dbo.Customers WINDOW win AS (part|)", "PARTITION BY", "PARTITION BY"},
		{"SELECT ROW_NUMBER() OVER win FROM dbo.Customers WINDOW win AS (PARTITION BY Id ord|)", "ORDER BY", "ORDER BY"},
		{"SELECT ROW_NUMBER() OVER (PARTITION BY Id ord|", "ORDER BY", "ORDER BY"},
		{"SELECT ROW_NUMBER() OVER (PARTITION b|", "BY", "BY"},
		{"SELECT Name FROM dbo.Customers\nord| BY Name", "ORDER BY", "ORDER"},
		{"SELECT Name FROM dbo.Customers ord| BY Name", "ORDER BY", "ORDER"},
		{"SELECT Name FROM dbo.Customers gro| /* keep */ BY Name", "GROUP BY", "GROUP"},
		{"SELECT ROW_NUMBER() OVER (part|\nBY Id)", "PARTITION BY", "PARTITION"},
		{"WITH c AS (SELECT * FROM dbo.Customers wh|) SELECT * FROM c", "WHERE", "WHERE"},
		{"SELECT 1;\nsel|", "SELECT", "SELECT"},
		{"SELECT 1\nGO\nsel|", "SELECT", "SELECT"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, tt.sql)
			items, from := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			for _, item := range items {
				if item.Detail != "keyword" || item.Label != tt.label {
					continue
				}
				if item.Text != tt.text {
					t.Errorf("insert = %q, want %q", item.Text, tt.text)
				}
				if got := string(lines[row][from:col]); !strings.HasPrefix(strings.ToLower(tt.label), strings.ToLower(got)) {
					t.Errorf("replacement span %q is not the keyword prefix", got)
				}
				return
			}
			t.Fatalf("items %v missing keyword %q", labels(items), tt.label)
		})
	}
}

func TestSQLCompletionPartitionOnlyWindow(t *testing.T) {
	for _, sql := range []string{
		"SELECT PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY Id) OVER (|",
		"SELECT CORR(Id, Id) OVER (|",
		"SELECT MIN_BY(Id, Id, 2) OVER (PARTITION BY Id |",
	} {
		t.Run(sql, func(t *testing.T) {
			got := settingLabels(t, newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders()), sql)
			if slices.Contains(got, "ORDER BY") || !strings.HasSuffix(sql, "(|") == slices.Contains(got, "PARTITION BY") {
				t.Errorf("got %v", got)
			}
		})
	}
}

func TestSQLCompletionTemplates(t *testing.T) {
	const over = "SELECT SUM(Id) OVER (ORDER BY Id "
	for _, tt := range []struct {
		before, typed, after, want string
		reopen, fabric             bool
	}{
		{"", "wit", "", "WITH | AS (\n    SELECT \n)", false, false},
		{"", "wit", "", "WITH | AS (\n    FROM \n)\nFROM \nSELECT ", false, true},
		{"SELECT * FROM dbo.Customers WHERE ", "exi", "", "SELECT * FROM dbo.Customers WHERE EXISTS (FROM |)", false, true},
		{"SELECT * FROM dbo.Customers ", "unio", "", "SELECT * FROM dbo.Customers UNION SELECT * FROM |", true, false},
		{"SELECT * FROM dbo.Customers ", "unio", "", "SELECT * FROM dbo.Customers UNION (FROM |)", false, true},
		{"SELECT * FROM dbo.Customers UNION ", "al", "", "SELECT * FROM dbo.Customers UNION ALL SELECT * FROM |", true, false},
		{"SELECT * FROM dbo.Customers UNION ", "al", "", "SELECT * FROM dbo.Customers UNION ALL (FROM |)", false, true},
		{"SELECT * FROM dbo.Customers WHERE Id = 1 ", "exce", "", "SELECT * FROM dbo.Customers WHERE Id = 1 EXCEPT (FROM |)", false, true},
		{"SELECT 1 ", "inters", "", "SELECT 1 INTERSECT SELECT * FROM |", true, false},
		{"CREATE ", "sec", "", "CREATE FUNCTION | ()\n    RETURNS TABLE\nWITH SCHEMABINDING\nAS\n    RETURN SELECT 1 AS fn_securitypredicate_result\n    WHERE -- predicate using CAST(SESSION_CONTEXT(N'') AS int) or USER_NAME()", false, false},
		{"CREATE ", "sec", "", "CREATE FUNCTION | ()\n    RETURNS TABLE\nWITH SCHEMABINDING\nAS\n    RETURN SELECT 1 AS fn_securitypredicate_result\n    WHERE -- predicate using CAST(SESSION_CONTEXT(N'') AS int) or USER_NAME()", false, true},
		{"", "merg", "", "MERGE | AS t\nUSING () AS s ON \nWHEN MATCHED THEN UPDATE SET \nWHEN NOT MATCHED THEN INSERT () VALUES ();", false, false},
		{"SELECT * FROM dbo.Customers WHERE Id ", "betw", "", "SELECT * FROM dbo.Customers WHERE Id BETWEEN | AND ", false, false},
		{"SELECT * FROM dbo.Customers WHERE Rows ", "betw", "", "SELECT * FROM dbo.Customers WHERE Rows BETWEEN | AND ", false, false},
		{"SELECT * FROM dbo.Customers WHERE Id NOT ", "i", "", "SELECT * FROM dbo.Customers WHERE Id NOT IN (|)", false, false},
		{"SELECT * FROM dbo.Customers WHERE (Id ", "in", ")", "SELECT * FROM dbo.Customers WHERE (Id IN (|))", false, false},
		{"SELECT ", "to", "", "SELECT TOP (|)", false, false},
		{over, "rows", ")", over + "ROWS BETWEEN |)", true, false},
		{over + "ROWS BETWEEN ", "unb", ")", over + "ROWS BETWEEN UNBOUNDED PRECEDING AND |)", true, false},
		{over + "ROWS BETWEEN 3 ", "pre", ")", over + "ROWS BETWEEN 3 PRECEDING AND |)", true, false},
		{over + "ROWS BETWEEN UNBOUNDED PRECEDING AND ", "cur", ")", over + "ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW |)", false, false},
		// Text already written after the cursor is not written again.
		{"", "wit", "\nSELECT 1", "WITH | AS (\n    FROM \n)\nSELECT 1", false, true},
		{"SELECT * FROM dbo.Customers\n", "unio", "\nSELECT * FROM dbo.Orders", "SELECT * FROM dbo.Customers\nUNION |\nSELECT * FROM dbo.Orders", false, false},
		{"SELECT * FROM dbo.Customers\n", "unio", "\nSELECT * FROM dbo.Orders", "SELECT * FROM dbo.Customers\nUNION |\nSELECT * FROM dbo.Orders", false, true},
		{"SELECT * FROM (SELECT 1 ", "unio", ")", "SELECT * FROM (SELECT 1 UNION SELECT * FROM |)", true, false},
		{"SELECT * FROM dbo.Customers\nWHERE Id ", "betw", "\n  AND Name = 'x'", "SELECT * FROM dbo.Customers\nWHERE Id BETWEEN | AND \n  AND Name = 'x'", false, false},
		{over + "ROWS BETWEEN ", "unb", "\n    AND CURRENT ROW)", over + "ROWS BETWEEN UNBOUNDED PRECEDING |\n    AND CURRENT ROW)", false, false},
	} {
		t.Run(tt.before+tt.typed, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if tt.fabric {
				sc := fabricConn(t)
				sc.Opts = qp.conn.Opts
				qp.app.connections = append(qp.app.connections, sc)
				qp.conn = sc
			}
			qp.editor.SetText(tt.before + tt.after)
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
			for range []rune(tt.after) {
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
			}
			for _, r := range tt.typed {
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
			}
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
			if got := qp.editor.OverlayActive(); got != tt.reopen {
				t.Errorf("popup open = %v, want %v", got, tt.reopen)
			}
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone))
			if got, want := qp.editor.Text(), strings.Replace(tt.want, "|", "x", 1); got != want {
				t.Errorf("Text() = %q, want %q", got, want)
			}
		})
	}
}

// CREATE's list leads with OR ALTER and the routine kinds; the security
// predicate snippet among them writes the whole function, caret on its name.
func TestSQLCreateOffersSecurityPredicate(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "CREATE |")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	got := labels(items)
	want := []string{"OR ALTER", "TABLE", "VIEW", "PROCEDURE", "FUNCTION", "(security predicate)", "TRIGGER"}
	if len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
		t.Fatalf("labels = %v, want %v first", got, want)
	}
	item := items[5]
	if !strings.HasPrefix(item.Text, "FUNCTION  ()\n    RETURNS TABLE\nWITH SCHEMABINDING\nAS\n") ||
		len(item.Text)+item.CursorOffset != len("FUNCTION ") {
		t.Errorf("Text = %q, CursorOffset = %d", item.Text, item.CursorOffset)
	}
}

func TestSQLCompletionColumnMasking(t *testing.T) {
	const masks = "'default()', 'email()', 'partial(1, \"xxxxx\", 1)'"
	for _, tt := range []struct{ sql, want string }{
		{"CREATE TABLE t (Phone VARCHAR(12) |", "NULL, NOT NULL, COLLATE, MASKED"},
		{"CREATE TABLE t (Phone VARCHAR(12) MASKED WITH (FUNCTION = |", masks},
		{"CREATE TABLE t (Phone VARCHAR(12) MASKED WITH (FUNCTION = |)", masks},
		{"CREATE TABLE t (n INT MASKED WITH (FUNCTION = |", "'default()', 'random(1, 100)'"},
		{"CREATE TABLE t (d DATE MASKED WITH (FUNCTION = |", `'default()', 'datetime("Y")'`},
		{"CREATE TABLE t (d TIME(0) MASKED WITH (FUNCTION = |", `'default()', 'datetime("h")'`},
		{"CREATE TABLE t (d DATE MASKED WITH (FUNCTION |", ""},
		{"CREATE TABLE t (Phone VARCHAR(12) MASKED WITH (FUNCTION = 'default()') |", "NULL, NOT NULL"},
		{"CREATE TABLE t (Phone VARCHAR(12) NOT NULL |", ""}, // NOT NULL MASKED is Msg 102
		{"ALTER TABLE t ADD Phone VARCHAR(12) |", "NULL, NOT NULL, COLLATE, MASKED"},
		{"ALTER TABLE t ALTER COLUMN Phone VARCHAR(12) MASKED WITH (FUNCTION = |", masks},
		{"ALTER TABLE t ALTER COLUMN Phone ADD |", "MASKED"},
		{"ALTER TABLE t ALTER COLUMN Phone DROP |", "MASKED"},
		{"ALTER TABLE t ALTER COLUMN Phone ADD MASKED WITH (FUNCTION = |", masks + `, 'random(1, 100)', 'datetime("Y")'`},
		{"ALTER TABLE t ALTER COLUMN Phone ADD MASKED WITH (FUNCTION = 'email()') |", ""},
		{"CREATE TABLE t (a VARCHAR(10) | MASKED WITH (FUNCTION = 'email()'))", ""},
		{"CREATE TABLE t (a VARCHAR(10) MASKED WITH (FUNCTION = | 'email()'))", ""},
		{"DECLARE @t TABLE (Phone VARCHAR(12) |", "NULL, NOT NULL, COLLATE"},
		{"CREATE FUNCTION f() RETURNS @t TABLE (Phone VARCHAR(12) |", "NULL, NOT NULL, COLLATE"},
		{"CREATE PROCEDURE p @Phone VARCHAR(12) |", ""},
		{"SELECT * FROM OPENJSON(@j) WITH (Phone VARCHAR(12) |", ""},
	} {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		lines, row, col := linesAndCursor(t, tt.sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		if got := strings.Join(labels(items), ", "); tt.want == "" && (strings.Contains(got, "MASKED") || strings.Contains(got, "'")) ||
			tt.want != "" && got != tt.want {
			t.Errorf("%q: labels = %v, want %v", tt.sql, got, tt.want)
		}
	}
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "CREATE TABLE t (Phone VARCHAR(12) ma|")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if len(items) != 1 || items[0].Text != "MASKED WITH (FUNCTION = )" || items[0].CursorOffset != -1 || !items[0].Reopen {
		t.Errorf("MASKED = %+v", items)
	}
	lines, row, col = linesAndCursor(t, "ALTER TABLE t ALTER COLUMN Phone DROP |")
	if items, _ = qp.sqlCompletionCandidates(completionReq(lines, row, col)); len(items) != 1 || items[0].Text != "MASKED" || items[0].Reopen {
		t.Errorf("DROP MASKED = %+v", items)
	}
	lines, row, col = linesAndCursor(t, "CREATE TABLE t (a VARCHAR(10) -- DROP\n|")
	if items, _ = qp.sqlCompletionCandidates(completionReq(lines, row, col)); len(items) != 4 || !items[3].Reopen {
		t.Errorf("MASKED after a -- DROP comment = %+v", items)
	}
	// datetime() is SQL Server 2022's, and Warehouse masks have none.
	lines, row, col = linesAndCursor(t, "CREATE TABLE t (d DATE MASKED WITH (FUNCTION = |")
	sc2019, _ := newGConnAtVersion(t, "15.0.4153.1")
	qp.conn.Server = sc2019.Server
	if items, _ = qp.sqlCompletionCandidates(completionReq(lines, row, col)); strings.Join(labels(items), ", ") != "'default()'" {
		t.Errorf("SQL Server 2019 offers datetime(): %v", labels(items))
	}
	sc := fabricConn(t)
	sc.Opts = qp.conn.Opts
	qp.app.connections = append(qp.app.connections, sc)
	qp.conn = sc
	if items, _ = qp.sqlCompletionCandidates(completionReq(lines, row, col)); strings.Join(labels(items), ", ") != "'default()'" {
		t.Errorf("Fabric masks = %v", labels(items))
	}
}

func TestSQLCompletionWindowFrames(t *testing.T) {
	const over = "SELECT SUM(Id) OVER (ORDER BY Id "
	for _, tt := range []struct{ sql, want string }{
		{"SELECT ROW_NUMBER() OVER (ORDER BY Id |", "ASC, DESC, COLLATE"}, // Id: no FROM types it
		{over + "DESC |", "ROWS BETWEEN, RANGE BETWEEN"},
		{over + "ROWS |", "BETWEEN, UNBOUNDED PRECEDING, CURRENT ROW"},
		{over + "ROWS BETWEEN |", "UNBOUNDED PRECEDING, CURRENT ROW"},
		{over + "ROWS BETWEEN UNBOUNDED |", "PRECEDING"},
		{over + "ROWS BETWEEN 3 |", "PRECEDING, FOLLOWING"},
		{over + "ROWS BETWEEN 2 PRECEDING AND |", "CURRENT ROW, UNBOUNDED FOLLOWING"},
		{over + "ROWS BETWEEN 2 PRECEDING AND 1 |", "PRECEDING, FOLLOWING"},
		{over + "ROWS BETWEEN CURRENT ROW AND 1 |", "FOLLOWING"},
		{over + "ROWS BETWEEN 2 FOLLOWING AND |", "UNBOUNDED FOLLOWING"},
		{over + "RANGE BETWEEN 3 |", ""},
		{over + "ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW |", ""},
		{over + "+ Rows |", "ASC, DESC, ROWS BETWEEN, RANGE BETWEEN, COLLATE"}, // a column named Rows
		{over + "/* c */ ROWS BETWEEN |", "UNBOUNDED PRECEDING, CURRENT ROW"},
		{over + "-- x-\n ROWS BETWEEN |", "UNBOUNDED PRECEDING, CURRENT ROW"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders()).sqlCompletionCandidates(completionReq(lines, row, col))
			var got []string
			for _, it := range items {
				if it.Detail == "keyword" {
					got = append(got, it.Label)
				}
			}
			if strings.Join(got, ", ") != tt.want {
				t.Errorf("got  %v\nwant %s", got, tt.want)
			}
		})
	}
}

func TestSQLRoutineSignatureCompletion(t *testing.T) {
	for _, tt := range []struct{ sql, want, absent string }{
		{"CREATE FUNCTION dbo.f(@id INT, @name nv|)", "NVARCHAR", "AS"},
		{"CREATE FUNCTION dbo.f(@amount DECIMAL(10,2), @id in|)", "INT", "RETURNS"},
		{"CREATE FUNCTION dbo.f(@id AS in|)", "INT", "AS"},
		{"CREATE PROCEDURE dbo.p @id AS in|", "INT", "BEGIN"},
		{"CREATE PROCEDURE dbo.p (@id INT, @name nv|)", "NVARCHAR", "AS"},
		{"CREATE PROCEDURE dbo.p @name NVARCHAR(ma|)", "MAX", "AS"},
		{"CREATE FUNCTION dbo.f(@name VARCHAR(ma|))", "MAX", "RETURNS"},
		{"CREATE FUNCTION dbo.f() RETURNS VARBINARY(ma|)", "MAX", "AS"},
		{"CREATE FUNCTION dbo.f() RETURNS @r TABLE (Name NVARCHAR(ma|))", "MAX", "AS"},
		{"CREATE PROCEDURE dbo.p @id INT ou|", "OUTPUT", "RETURNS"},
		{"CREATE PROCEDURE dbo.p (@id INT ou|)", "OUTPUT", "AS"},
		{"CREATE PROCEDURE dbo.p @id INT = 1 ou|", "OUTPUT", "RETURNS"},
		{"CREATE PROCEDURE dbo.p @id INT OUTPUT, @name nv|", "NVARCHAR", "RETURNS"},
		{"CREATE FUNCTION dbo.f(@id INT ou|)", "", "OUTPUT"},
		{"CREATE PROCEDURE dbo.p @id INT = as|", "", "AS"},
		{"CREATE PROCEDURE dbo.p @id INT = 1 as|", "AS", "INT"},
		{"CREATE PROCEDURE dbo.p @id INT = @value AS be|", "BEGIN", "INT"},
		{"CREATE FUNCTION dbo.f(@id INT = 1) ret|", "RETURNS", "AS"},
		{"CREATE FUNCTION dbo.f() RETURNS @r TABLE (Id INT, Name nv|)", "NVARCHAR", "AS"},
		{"CREATE PROCEDURE dbo.p AS BEGIN SELECT 1;\nen|", "END", "RETURNS"},
		{"CREATE PROCEDURE dbo.p AS BEGIN SELECT 1 en|", "END", "RETURNS"},
		{"CREATE PROCEDURE dbo.p AS BEGIN SELECT en|", "", "END"},
		{"CREATE PROCEDURE dbo.p AS BEGIN SELECT 1;\nSELECT Name FROM dbo.Customers wh|", "WHERE", "RETURNS"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN RETURN 1;\nen|", "END", "RETURNS"},
		{"CREATE FUNCTION dbo.f() RETURNS @r TABLE (Id INT) AS BEGIN INSERT INTO @r VALUES (1);\nret|", "RETURN", "RETURNS"},
		{"CREATE FUNCTION dbo.f() RETURNS @r TABLE (Id INT) AS BEGIN in|", "INSERT", "EXEC"},
		{"CREATE PROCEDURE dbo.p AS BEGIN SELECT CASE WHEN 1=1 THEN 1 END;\nen|", "END", "RETURNS"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN RETURN 1;\nEND\nen|", "", "END"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN RETURN CASE WHEN 1=1 THEN 1 ELSE 0 END en|", "END", "RETURNS"},
		{"CREATE PROCEDURE dbo.p AS BEGIN SELECT 1;\nEND\nGO\nen|", "", "END"},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE AS be|", "", "BEGIN"},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE AS RETURN (sel|)", "SELECT", "BEGIN"},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE AS RETURN (SELECT * FROM dbo.Customers wh|)", "WHERE", "BEGIN"},
		{"CREATE FUNCTION dbo.f() RETURNS INT WITH SCHEMABINDING as|", "AS", "BEGIN"},
		{"CREATE FUNCTION dbo.f() RETURNS INT WITH SCHEMABINDING AS be|", "BEGIN", "AS"},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE WITH SCHEMABINDING AS ret|", "RETURN", "BEGIN"},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE WITH SCHEMABINDING AS RETURN (sel|)", "SELECT", "BEGIN"},
		{"CREATE PROCEDURE dbo.p WITH ENCRYPTION as|", "AS", "OUTPUT"},
		{"CREATE PROCEDURE dbo.p WITH RECOMPILE as|", "AS", "OUTPUT"},
		{"CREATE PROCEDURE dbo.p WITH ENCRYPTION, RECOMPILE as|", "AS", "OUTPUT"},
		{"CREATE PROCEDURE dbo.p @id INT WITH RECOMPILE as|", "AS", "OUTPUT"},
		{"CREATE PROCEDURE dbo.p @id INT WITH RECOMPILE ou|", "", "OUTPUT"},
		{"CREATE PROCEDURE dbo.p WITH ENCRYPTION, as|", "", "AS"},
		{"CREATE PROCEDURE dbo.p WITH EXECUTE AS OWNER AS sel|", "SELECT", "OUTPUT"},
		{"CREATE PROCEDURE dbo.p WITH EXECUTE AS 'dbo' AS sel|", "SELECT", "OUTPUT"},
		{"CREATE PROCEDURE dbo.p WITH EXECUTE AS 'dbo', RECOMPILE AS sel|", "SELECT", "OUTPUT"},
		{"CREATE FUNCTION dbo.f() RETURNS INT WITH INLINE = OFF AS be|", "BEGIN", "AS"},
		{"CREATE FUNCTION dbo.f() RETURNS INT WITH RETURNS NULL ON NULL INPUT AS be|", "BEGIN", "IS NULL"},
		{"CREATE FUNCTION dbo.f(@x INT) RETURNS INT WITH CALLED ON NULL INPUT, EXECUTE AS CALLER BEGIN RETURN ab| END", "ABS", "COUNT"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN RETURN ab| END", "ABS", "COUNT"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN RETURN 1 + ab| END", "ABS", "ROW_NUMBER"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN DECLARE @x INT; RETURN ab| END", "ABS", "COUNT"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN RETURN (SELECT Id FROM dbo.Customers wh|); END", "WHERE", "END"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN RETURN (SELECT Id FROM dbo.Customers wh| Id = 1); END", "WHERE", "END"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN RETURN (ab|); END", "ABS", "END"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN RETURN (SELECT Id FROM dbo.Customers) en|", "END", "RETURNS"},
		{"CREATE FUNCTION dbo.f() RETURNS @r TABLE (Id INT) AS BEGIN RETURN ab| END", "", "ABS"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN IF 1 = 0 RETURN 0; DECLARE @x INT; SELECT @x = Id FROM dbo.Customers wh|; RETURN @x; END", "WHERE", "END"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN IF 1 = 0 RETURN 0; DECLARE @x INT; SELECT @x = na| FROM dbo.Customers; RETURN @x; END", "Name", "END"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN IF 1 = 0 RETURN 0; DECLARE @x INT; SELECT @x = co| FROM dbo.Customers; RETURN @x; END", "COUNT", "END"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN DECLARE @x INT; IF 1 = 0 RETURN 0 SELECT @x = Id FROM dbo.Customers wh|; RETURN @x; END", "WHERE", "END"},
		{"CREATE FUNCTION dbo.f() RETURNS INT WITH SCHEMABINDING, as|", "", "AS"},
		{"CREATE PROCEDURE dbo.p AS BEGIN TRANSACTION; SELECT 1; COMMIT TRANSACTION; en|", "", "END"},
		{"CREATE PROCEDURE dbo.p AS BEGIN BEGIN TRAN; SELECT 1; COMMIT TRAN; END en|", "", "END"},
		{"CREATE PROCEDURE dbo.p AS BEGIN BEGIN TRANSACTION; SELECT 1; COMMIT TRANSACTION; en|", "END", "RETURNS"},
		{"CREATE PROCEDURE dbo.p AS BEGIN BEGIN DISTRIBUTED TRANSACTION; COMMIT TRANSACTION; END en|", "", "END"},
		{"CREATE PROCEDURE dbo.p AS BEGIN SELECT 1;\npri|", "PRINT", "RETURNS"},
		{"CREATE PROCEDURE dbo.p AS wh|", "WHILE", "RETURNS"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN i|", "IF", "INSERT"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN DECLARE @x INT;\npri|", "", "PRINT"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if tt.want != "" && !containsLabel(items, tt.want) {
				t.Fatalf("missing %q in %v", tt.want, labels(items))
			}
			if tt.absent != "" && containsLabel(items, tt.absent) {
				t.Fatalf("unexpected %q in %v", tt.absent, labels(items))
			}
		})
	}
}

func TestSQLDMLCompletionTransitions(t *testing.T) {
	for _, tt := range []struct{ sql, want, absent string }{
		{"UPDATE dbo.Customers SET Name = 'x' wh|", "WHERE", "GROUP BY"},
		{"UPDATE dbo.Customers SET Name = 'x', Email = 'y' wh|", "WHERE", "GROUP BY"},
		{"UPDATE dbo.Customers SET Name = CASE WHEN Id = 1 THEN 'x' ELSE 'y' END wh|", "WHERE", "GROUP BY"},
		{"UPDATE dbo.Customers SET Name.WRITE(N'x', 0, 1) wh|", "WHERE", "GROUP BY"},
		{"UPDATE dbo.Customers SET Name.WRITE(NULL, 0, 1) wh|", "WHERE", "GROUP BY"},
		{"UPDATE dbo.Customers SET [Name]. /* keep */ write(N'x', 0, 1) wh|", "WHERE", "GROUP BY"},
		{"UPDATE dbo.Customers SET Name.WRITE(N'x', 0, 1), Id = 1 wh|", "WHERE", "GROUP BY"},
		{"UPDATE dbo.Customers SET Name.WRITE(N'x', 0, wh|)", "", "WHERE"},
		{"UPDATE dbo.Customers SET Name.WRITE(N'x', 0, 1), wh|", "", "WHERE"},
		{"WITH x AS (SELECT * FROM dbo.Customers) UPDATE x SET Name = 'x' wh|", "WHERE", "GROUP BY"},
		{"DELETE dbo.Customers wh|", "WHERE", "JOIN"},
		{"DELETE TOP (10) PERCENT dbo.Customers wh|", "WHERE", "JOIN"},
		{"DELETE TOP (10) PERCENT dbo.Customers fr|", "FROM", "JOIN"},
		{"WITH x AS (SELECT Name FROM dbo.Customers) DELETE x wh|", "WHERE", "JOIN"},
		{"DELETE wh|", "", "WHERE"},
		{"DELETE TOP (wh|)", "", "WHERE"},
		{"UPDATE dbo.Customers SET Name = wh|", "", "WHERE"},
		{"UPDATE dbo.Customers SET Name = 'x', wh|", "", "WHERE"},
		{"UPDATE dbo.Customers SET Name = 'x' WHERE Id = 1 gro|", "", "GROUP BY"},
		{"UPDATE dbo.Customers SET Name = 'x' WHERE Id = 1 for|", "", "FOR JSON"},
		{"DELETE FROM dbo.Customers WHERE Id = 1 gro|", "", "GROUP BY"},
		{"DELETE FROM dbo.Customers WHERE Id = 1 for|", "", "FOR XML"},
		{"WITH x AS (SELECT * FROM dbo.Customers) DELETE FROM x WHERE Id = 1 gro|", "", "GROUP BY"},
		{"DELETE FROM dbo.Customers jo|", "", "JOIN"},
		{"DELETE FROM dbo.Customers as|", "", "AS"},
		{"DELETE FROM dbo.Customers fr|", "FROM", "JOIN"},
		{"DELETE TOP (10) FROM dbo.Customers jo|", "", "JOIN"},
		{"DELETE TOP (10) PERCENT FROM dbo.Customers jo|", "", "JOIN"},
		{"DELETE TOP (10) PERCENT FROM dbo.Customers fr|", "FROM", "JOIN"},
		{"DELETE TOP (10) PERCENT FROM c FROM dbo.Customers c jo|", "JOIN", "GROUP BY"},
		{"DELETE c FROM dbo.Customers c jo|", "JOIN", "GROUP BY"},
		{"DELETE FROM c FROM dbo.Customers c jo|", "JOIN", "GROUP BY"},
		{"UPDATE c SET Name = 'x' FROM dbo.Customers c jo|", "JOIN", "GROUP BY"},
		{"UPDATE dbo.Customers SET Name = (SELECT MAX(Name) FROM dbo.Customers gro|)", "GROUP BY", ""},
		{"DELETE FROM dbo.Customers WHERE Id IN (SELECT Id FROM dbo.Orders gro|)", "GROUP BY", ""},
		{"INSERT INTO dbo.Customers (Name) SELECT Name FROM dbo.Customers gro|", "GROUP BY", ""},
		{"SELECT * FROM dbo.Customers wh| Id IS DISTINCT FROM 1", "WHERE", ""},
		{"SELECT * FROM dbo.Customers wh| Id IS NOT DISTINCT FROM 1", "WHERE", ""},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId wh| c.Id IS DISTINCT FROM 1", "WHERE", ""},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			objects := testCustomersOrders()
			if strings.Contains(strings.ToUpper(tt.sql), "WRITE(") {
				objects[0].Columns[1].MaxLength = -1
			}
			qp := newTestQueryPanelWithInventory(t, "testdb", objects)
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if tt.want != "" && !containsLabel(items, tt.want) {
				t.Fatalf("missing %q in %v", tt.want, labels(items))
			}
			if tt.absent != "" && containsLabel(items, tt.absent) {
				t.Fatalf("unexpected %q in %v", tt.absent, labels(items))
			}
		})
	}
}

func TestSQLStackedDDLCompletion(t *testing.T) {
	for _, tt := range []struct{ sql, want string }{
		{"CREATE TABLE dbo.First (Id INT)\ncre|", "CREATE"},
		{"CREATE TABLE dbo.First (Id INT)\nCREATE ta|", "TABLE"},
		{"CREATE TABLE dbo.First (Id INT);\ncre|", "CREATE"},
		{"CREATE TABLE dbo.First (Id INT)\nCREATE TABLE dbo.Second (Name nv|)", "NVARCHAR"},
		{"CREATE TABLE dbo.First (Id INT, Name NVARCHAR(MAX))\n\ncr|", "CREATE"},
		{"CREATE TABLE dbo.First (Id INT)\n-- next table\ncre|", "CREATE"},
		{"CREATE TABLE dbo.First (Id INT) CREATE ta|", "TABLE"},
		{"CREATE TABLE dbo.First (Id INT) ON [PRIMARY]\ncre|", "CREATE"},
		{"CREATE TABLE dbo.First (Id INT)\nCREATE TABLE dbo.Second (Id INT)\ncre|", "CREATE"},
		{"CREATE TABLE dbo.First (Id INT)\n|", "CREATE"},
		{"CREATE TABLE dbo.First (Id INT)\nal|", "ALTER"},
		{"CREATE TABLE dbo.First (Id INT)\nALTER TABLE dbo.cu|", "dbo.Customers"},
		{"CREATE TABLE dbo.First (Id INT)\nDROP TABLE dbo.cu|", "dbo.Customers"},
		{"CREATE TABLE dbo.First (Id INT)\nCREATE OR ALTER fu|", "FUNCTION"},
		{"CREATE TABLE dbo.First (Id INT DEFAULT (1), Name nv|)", "NVARCHAR"},
		{"CREATE TABLE dbo.First ([CREATE] INT, Name nv|)", "NVARCHAR"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if !containsLabel(items, tt.want) {
				t.Fatalf("missing %q in %v", tt.want, labels(items))
			}
		})
	}
}

// What follows a select item, a call's argument or a finished predicate is
// what may come next there, nothing more: an alias only where the item has
// none and needs no continuation, never a name after a finished operand.
func TestSQLSelectListContinuations(t *testing.T) {
	for _, tt := range []struct {
		sql          string
		want, absent []string
		fabric       bool
	}{
		{sql: "SELECT Name + Email | FROM dbo.Customers c", want: []string{"AS"}, absent: []string{"Email"}},
		{sql: "SELECT Name + ' ' + Email | FROM dbo.Customers c", want: []string{"AS"}},
		{sql: "SELECT Id * 2 | FROM dbo.Customers c", want: []string{"AS"}},
		{sql: "SELECT 'a' | FROM dbo.Customers c", want: []string{"AS"}},
		{sql: "SELECT Name + N'x' | FROM dbo.Customers c", want: []string{"AS"}},
		{sql: "SELECT TRIM(LEADING |) FROM dbo.Customers c", want: []string{"Name"}},
		{sql: "SELECT TRIM('x' FROM |) FROM dbo.Customers c", want: []string{"Name", "MAX"}, absent: []string{"Customers"}},
		{sql: "SELECT TRIM(N'x' FROM |) FROM dbo.Customers c", want: []string{"Name"}, absent: []string{"Customers"}},
		{sql: "SELECT COUNT(ALL |) FROM dbo.Customers c", want: []string{"Name"}},
		{sql: "SELECT GETDATE() AT TIME ZONE 'UTC' | FROM dbo.Customers c", want: []string{"AS"}},
		{sql: "SELECT TOP (5) PERCENT WITH TIES Name | FROM dbo.Customers c ORDER BY Name", want: []string{"AS"}},
		{sql: "SELECT DISTINCT TOP 5 Name | FROM dbo.Customers c", want: []string{"AS"}},
		{sql: "SELECT SUM(Total) OVER (ORDER BY Id) | FROM dbo.Orders o", want: []string{"AS"}, absent: []string{"OVER"}},
		{sql: "SELECT CASE WHEN Name = 'a' THEN 1 END | FROM dbo.Customers c", want: []string{"AS"}},
		{sql: "SELECT CAST(Name AS int) | FROM dbo.Customers c", want: []string{"AS"}},
		{sql: "SELECT STRING_AGG(Name, ',') WITHIN GROUP (ORDER BY Name) | FROM dbo.Customers c", want: []string{"AS"}},
		{sql: "SELECT Name 'N' | FROM dbo.Customers c", absent: []string{"AS"}},
		{sql: "SELECT c.Name N | FROM dbo.Customers c", absent: []string{"AS"}},
		{sql: "SELECT N = Name | FROM dbo.Customers c", absent: []string{"AS"}},
		{sql: "SELECT * EXCLUDE(Id) | FROM dbo.Customers c", want: []string{"EXCLUDE"}, absent: []string{"AS"}, fabric: true},
		{sql: "SELECT ROW_NUMBER() | FROM dbo.Orders o", want: []string{"OVER"}, absent: []string{"AS", "FROM"}},
		{sql: "SELECT LAG(Total) | FROM dbo.Orders o", want: []string{"OVER"}, absent: []string{"AS"}},
		{sql: "SELECT PERCENTILE_CONT(0.5) |", want: []string{"WITHIN GROUP"}, absent: []string{"AS", "FROM"}},
		{sql: "SELECT STRING_AGG(Name, ',') | WITHIN GROUP (ORDER BY Name) FROM dbo.Customers c", absent: []string{"WITHIN GROUP"}},
		{sql: "SELECT ROW_NUMBER() a|", absent: []string{"AS"}},
		{sql: "SELECT COUNT(*) | FROM dbo.Orders o", want: []string{"OVER", "AS"}},
		{sql: "SELECT PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY Total) | FROM dbo.Orders o", want: []string{"OVER"}, absent: []string{"AS"}},
		{sql: "SELECT PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY Total) | FROM dbo.Orders o", want: []string{"OVER", "AS"}, fabric: true},
		{sql: "SELECT CASE | FROM dbo.Customers c", want: []string{"WHEN", "Name"}},
		{sql: "SELECT CASE WHEN Name = 'a' | FROM dbo.Customers c", want: []string{"THEN"}, absent: []string{"Name"}},
		{sql: "SELECT * FROM dbo.Customers c WHERE Id BETWEEN 1 AND 5 |", want: []string{"AND"}, absent: []string{"Name"}},
		{sql: "SELECT UPPER(Name |) FROM dbo.Customers c", absent: []string{"Name"}},
		{sql: "SELECT AI_SUMMARIZE(Name DEFAULT |) FROM dbo.Customers c", want: []string{"Name"}, fabric: true},
		{sql: "SELECT SUM(Total) OVER (PARTITION BY CustomerId |) FROM dbo.Orders o", want: []string{"ORDER BY"}, absent: []string{"Total"}},
		{sql: "SELECT * FROM dbo.Customers c ORDER BY Name |", want: []string{"DESC"}, absent: []string{"Email"}},
		{sql: "SELECT Name FROM dbo.Customers c GROUP BY Name |", want: []string{"HAVING"}, absent: []string{"Email"}},
		{sql: "SELECT COUNT(|) FROM dbo.Customers c", want: []string{"*", "DISTINCT", "Name"}},
		{sql: "SELECT SUM(|) FROM dbo.Orders o", want: []string{"DISTINCT"}, absent: []string{"*"}},
		{sql: "SELECT STRING_AGG(|) FROM dbo.Orders o", absent: []string{"DISTINCT"}},
		{sql: "SELECT TOP | FROM dbo.Customers c", absent: []string{"dbo.Customers", "Name", "*"}},
		{sql: "SELECT -| FROM dbo.Customers c", want: []string{"Name"}, absent: []string{"*", "DISTINCT", "TOP"}},
		{sql: "SELECT DISTINCT | FROM dbo.Customers c", want: []string{"TOP", "Name"}, absent: []string{"DISTINCT"}},
		{sql: "DECLARE @n int; SELECT DATEADD(day, |) FROM dbo.Customers c", want: []string{"Name", "ABS"}, absent: []string{"''", "N''"}},
		{sql: "SELECT ROUND(|, 2) FROM dbo.Customers c", want: []string{"Name", "''"}},
		{sql: "DECLARE @s varchar(5); SELECT STRING_AGG(Name, |) FROM dbo.Customers c", want: []string{"''", "N''", "@s"}, absent: []string{"Name", "ABS"}},
		{sql: "SELECT STRING_AGG(Name, ',' |) FROM dbo.Customers c", want: []string{"COLLATE"}, absent: []string{"''"}},
		{sql: "SELECT STRING_AGG(Name, CH|) FROM dbo.Customers c", want: []string{"CHAR"}},
		{sql: "SELECT STRING_AGG(Name, N|) FROM dbo.Customers c", want: []string{"N''", "NCHAR"}, absent: []string{"Name"}},
		{sql: "DECLARE @n int; SELECT NTILE(|) OVER (ORDER BY Name) FROM dbo.Customers c", want: []string{"@n"}, absent: []string{"Name", "''", "ABS"}},
		{sql: "SELECT TOP (|) Name FROM dbo.Customers c", absent: []string{"Name", "''"}},
		{sql: "SELECT ROUND(ABS(|), 2) FROM dbo.Customers c", want: []string{"Name", "''"}},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if tt.fabric {
				qp.conn.Server = fabricConn(t).Server
			}
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			for _, w := range tt.want {
				if !containsLabel(items, w) {
					t.Errorf("missing %q in %v", w, labels(items))
				}
			}
			for _, a := range tt.absent {
				if containsLabel(items, a) {
					t.Errorf("unexpected %q in %v", a, labels(items))
				}
			}
		})
	}
}

// A star's LIKE brings its pattern's quotes, unless a pattern already follows.
func TestSQLFabricStarLikeBeforePattern(t *testing.T) {
	for sql, want := range map[string]string{"SELECT * l| FROM dbo.Customers c": "LIKE ''", "SELECT * l| 'N%' FROM dbo.Customers c": "LIKE"} {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		qp.conn.Server = fabricConn(t).Server
		lines, row, col := linesAndCursor(t, sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		i := slices.IndexFunc(items, func(item editor.CompletionItem) bool { return item.Label == "LIKE" })
		if i < 0 || items[i].Text != want {
			t.Errorf("%s: LIKE item %v, want text %q", sql, items, want)
		}
	}
}
func TestSQLCommonSyntaxReviewRound1(t *testing.T) {
	for _, tt := range []struct{ sql, want, absent string }{
		{"SELECT DISTINCT TOP (5) * fr|", "FROM", ""},
		{"SELECT ALL TOP (5) * fr|", "FROM", ""},
		{"SELECT DISTINCT TOP (5) * ab| FROM dbo.Customers", "", "ABS"},
		{"SELECT TOP (5) WITH TIES Name fr|", "FROM", ""},
		{"SELECT TOP 5 PERCENT WITH TIES Name | FROM dbo.Customers ORDER BY Name", "AS", ""},
		{"SELECT TOP (5) WITH |", "TIES", "Name"},
		{"SELECT DISTINCT TOP 5 PERCENT WITH ti| FROM dbo.Customers ORDER BY Name", "TIES", ""},
		{"FROM dbo.Customers c\nSELECT TOP (10) wi|", "WITH TIES", ""},
		{"SELECT TOP (10) pe| FROM dbo.Customers", "PERCENT", ""},
		{"SELECT TOP 10 | FROM dbo.Customers", "WITH TIES", ""},
		{"SELECT DISTINCT TOP 5 PERCENT | FROM dbo.Customers", "Name", "PERCENT"},
		{"SELECT TOP 5 WITH TIES | FROM dbo.Customers ORDER BY Name", "Name", "WITH TIES"},
		{"SELECT Name | FROM dbo.Customers", "AS", "Email"},
		{"SELECT SUM(Total) | FROM dbo.Orders", "OVER", "Orders"},
		{"UPDATE TOP (1) dbo.Customers WITH (ROWLOCK) SET | = 1", "Email", ""},
		{"DELETE TOP (10) PERCENT dbo.Customers WHERE |", "Email", ""},
		{"MERGE TOP (1) INTO dbo.Customers AS t USING dbo.Orders AS s ON t.|", "Email", ""},
		{"SELECT * FROM dbo.Customers c CROSS APPLY STRING_SPLIT(c.Name, ',') s, ord|", "dbo.Orders", ""},
		{"CREATE TABLE #stage (Id INT); DROP TABLE #st|", "#stage", ""},
		{"CREATE TABLE #stage (Id INT); ALTER TABLE #st|", "#stage", ""},
		{"CREATE TABLE #stage (Id INT);\nGO\nDROP TABLE IF EXISTS #st|", "#stage", ""},
		{"DECLARE @stage TABLE (Id INT); DROP TABLE @st|", "", "@stage"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithFunctions(t)
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if tt.want != "" && !containsLabel(items, tt.want) {
				t.Fatalf("missing %q in %v", tt.want, labels(items))
			}
			if tt.absent != "" && containsLabel(items, tt.absent) {
				t.Fatalf("unexpected %q in %v", tt.absent, labels(items))
			}
		})
	}
}

// A DML verb's TOP (n) takes the count SELECT TOP (n) does, not the target:
// UPDATE TOP (| listed tables first, INSERT TOP (| tables alone.
func TestSQLDMLTopCount(t *testing.T) {
	complete := func(sql string) []string {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		lines, row, col := linesAndCursor(t, sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		return labels(items)
	}
	want := complete("SELECT TOP (|")
	for _, sql := range []string{"UPDATE TOP (|", "DELETE TOP (|", "MERGE TOP (|", "INSERT TOP (|"} {
		if got := complete(sql); !slices.Equal(got, want) {
			t.Errorf("%q offers %v, want SELECT TOP's %v", sql, got[:min(8, len(got))], want[:min(8, len(want))])
		}
	}
}

func TestSQLCommonSyntaxReviewRound2(t *testing.T) {
	for _, tt := range []struct{ sql, want, absent string }{
		{"DECLARE @n INT\nEXEC dbo.get|", "dbo.GetCustomers", ""},
		{"DROP VIEW dbo.OldView\nDROP TABLE dbo.cu|", "dbo.Customers", "dbo.vActiveCustomers"},
		{"CREATE PROCEDURE dbo.p AS sel|", "SELECT", ""},
		{"CREATE PROCEDURE dbo.p AS se|", "SET", ""},
		{"CREATE PROCEDURE dbo.p AS BEGIN se|", "SET", ""},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS sel|", "", "SELECT"},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE AS sel|", "", "SELECT"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithFunctions(t)
			inv := qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, qp.database)]
			inv.procedures = []*gosmo.StoredProcedure{{Schema: "dbo", Name: "GetCustomers"}}
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if tt.want != "" && !containsLabel(items, tt.want) {
				t.Fatalf("missing %q in %v", tt.want, labels(items))
			}
			if tt.absent != "" && containsLabel(items, tt.absent) {
				t.Fatalf("unexpected %q in %v", tt.absent, labels(items))
			}
		})
	}
}

func TestSQLCommonSyntaxReviewRound3(t *testing.T) {
	for _, tt := range []struct{ sql, want, absent string }{
		{"SELECT * FROM dbo.Customers WHERE (Id = 1 gr|)", "", "GROUP BY"},
		{"SELECT * FROM dbo.Customers WHERE (Id = 1 ord|)", "", "ORDER BY"},
		{"SELECT * FROM dbo.Customers WHERE (Id = 1 for|)", "", "FOR JSON"},
		{"SELECT * FROM dbo.Customers WHERE (Id = 1 a|)", "AND", ""},
		{"SELECT * FROM dbo.Customers WHERE (Id IS DISTINCT fr| 1)", "FROM", ""},
		{"SELECT * FROM dbo.Customers WHERE (SELECT MAX(Id) FROM dbo.Orders WHERE Id = 1 gr|) = 1", "GROUP BY", ""},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithFunctions(t)
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if tt.want != "" && !containsLabel(items, tt.want) {
				t.Fatalf("missing %q in %v", tt.want, labels(items))
			}
			if tt.absent != "" && containsLabel(items, tt.absent) {
				t.Fatalf("unexpected %q in %v", tt.absent, labels(items))
			}
		})
	}
}

func TestSQLCommonSyntaxReviewRound4(t *testing.T) {
	for _, tt := range []struct{ sql, want string }{
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN dec| @x INT; RETURN @x; END", "DECLARE"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN se| @x = 1; RETURN @x; END", "SET"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN sel| @x = 1; RETURN @x; END", "SELECT"},
		{"CREATE PROCEDURE dbo.p AS BEGIN SELECT 1;\nset| NOCOUNT ON; END", "SET"},
		{"CREATE FUNCTION dbo.f() RETURNS @r TABLE (Id INT) AS BEGIN INSERT @r VALUES (1);\nset| @x = 1; RETURN; END", "SET"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithFunctions(t)
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if !containsLabel(items, tt.want) {
				t.Fatalf("missing %q in %v", tt.want, labels(items))
			}
		})
	}
}

func TestSQLCommonSyntaxReviewRound7(t *testing.T) {
	for _, tt := range []struct{ sql, want string }{
		{"CREATE OR ALTER FUNCTION dbo.f(@x INT) RETURNS INT BEGIN RETURN ab|(@x); END;", "ABS"},
		{"CREATE FUNCTION dbo.f(@x INT) RETURNS INT WITH SCHEMABINDING BEGIN RETURN ab|(@x); END;", "ABS"},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE RETURN (sel| * FROM dbo.Customers);", "SELECT"},
		{"CREATE FUNCTION dbo.f() RETURNS @r TABLE (Id INT) BEGIN in| INTO @r VALUES (1); RETURN; END;", "INSERT"},
		{"CREATE OR ALTER PROCEDURE dbo.p AS BEGIN SELECT 1;\nwi| c AS (SELECT 2 AS n) SELECT n FROM c; END;", "WITH"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithFunctions(t)
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if !containsLabel(items, tt.want) {
				t.Fatalf("missing %q in %v", tt.want, labels(items))
			}
		})
	}
}

func TestSQLKeywordCompletionAllowsRepeatedTokens(t *testing.T) {
	for _, tt := range []struct{ sql, want string }{
		{"SELECT co|, COUNT(*) FROM dbo.Customers", "COUNT"},
		{"SELECT av|, AVG(Id) FROM dbo.Customers", "AVG"},
		{"SELECT ab| + ABS(Id) FROM dbo.Customers", "ABS"},
		{"SELECT Name FROM dbo.Customers GROUP BY Name HAVING co| > COUNT(*)", "COUNT"},
		{"SELECT * FROM dbo.Customers WHERE Id = 1 a| Name = 'x' AND Email IS NOT NULL", "AND"},
		{"SELECT * FROM dbo.Customers WHERE Id = 1 o| Name = 'x' OR Email IS NOT NULL", "OR"},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o o| c.Id = o.CustomerId JOIN dbo.Customers c2 ON c2.Id = o.CustomerId", "ON"},
		{"SELECT * FROM dbo.Customers c le| JOIN dbo.Orders o ON c.Id = o.CustomerId LEFT JOIN dbo.Customers c2 ON c2.Id = o.CustomerId", "LEFT JOIN"},
		{"SELECT Name FROM dbo.Customers GROUP b| Name ORDER BY Name", "BY"},
		{"SELECT Name FROM dbo.Customers ORDER BY Name a|, Id ASC", "ASC"},
		{"SELECT Name FROM dbo.Customers ORDER BY Name d|, Id DESC", "DESC"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if !containsLabel(items, tt.want) {
				t.Fatalf("items %v missing repeatable token %q", labels(items), tt.want)
			}
		})
	}
}

func TestSQLKeywordCompletionSuppressesInvalidContexts(t *testing.T) {
	for _, sql := range []string{
		"SELECT * FROM dbo.ord|",
		"SELECT c.ord| FROM dbo.Customers c",
		"SELECT * FROM [ord|",
		"SELECT 'ord|'",
		"SELECT 1 -- ord|",
		"SELECT 1 /* ord| */",
		"SELECT fr|",
		"SELECT * FROM wh|",
		"SELECT * FROM dbo.Customers WHERE Name = ord|",
		"SELECT * FROM dbo.Customers WHERE Id = 1 wh|",
		"SELECT * FROM dbo.Customers ORDER BY Name gro|",
		"SELECT COUNT(ord|) FROM dbo.Customers",
		"SELECT ROW_NUMBER() OVER (ORDER BY Id part|)",
		"SELECT * FROM dbo.Customers ord|er",
		"SELECT Name fr| FROM dbo.Customers",
		"SELECT * FROM dbo.Customers WHERE Id = 1 or|.Id",
		"SELECT CASE WHEN Id = 1 THEN Name ord| FROM dbo.Customers",
		"SELECT ROW_NUMBER() OVER (part| PARTITION BY Id)",
		"SELECT * FROM dbo.Customers ORDER BY Name ord|",
		"SELECT * FROM dbo.Customers ord| WHERE Id = 1",
		"SELECT * FROM dbo.Customers gro| WHERE Id = 1",
		"SELECT * FROM dbo.Customers ORDER BY Name DESC a|",
		"SELECT * FROM dbo.Customers ORDER BY Name a| DESC",
		"SELECT * FROM dbo.Customers ORDER BY Name d| ASC",
		"SELECT ROW_NUMBER() OVER (ord| PARTITION BY Id) FROM dbo.Customers",
		"SELECT Name FROM dbo.Customers WHERE win|",
		"SELECT Name FROM dbo.Customers ORDER BY Name win|",
		"SELECT Name FROM dbo.Customers win| WINDOW w AS (ORDER BY Id)",
		"SELECT Name FROM dbo.Customers WINDOW w AS (ORDER BY Id) win|",
		"SELECT * FROM dbo.Customers WHERE Id IS DISTINCT FROM a|",
		"UPDATE se|",
		"UPDATE TOP (10) se|",
		"UPDATE dbo.Customers SET Name = 'x' se|",
		"CREATE TABLE dbo.NewTable (in|)",
		"CREATE TABLE dbo.NewTable (Id INT, nv|)",
		"CREATE TABLE dbo.NewTable (Amount DECIMAL(in|, 2))",
		"CREATE TABLE dbo.NewTable (PRIMARY in|)",
		"CREATE TABLE dbo.NewTable (Name VARCHAR(nu|))",
		"CREATE TABLE dbo.NewTable (Id INT NULL not|)",
		"CREATE TABLE dbo.NewTable (Id INT NOT NULL nu|)",
		"CREATE TABLE dbo.NewTable (Id INT nu| NOT NULL)",
		"CREATE TABLE dbo.NewTable (Id INT not| NULL)",
		"CREATE OR ALTER ext|",
		"CREATE FUNCTION dbo.f(@id INT ret|)",
		"CREATE FUNCTION dbo.f() RETURNS VARCHAR(as|)",
		"CREATE FUNCTION dbo.f() RETURNS @r TABLE (Id as|)",
		"CREATE FUNCTION dbo.f() RETURNS @r TABLE as|",
		"CREATE FUNCTION dbo.f() RETURNS TABLE AS be|",
		"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN RETURN en|",
		"CREATE PROCEDURE dbo.p @id INT = CAST(1 as| INT)",
		"CREATE PROCEDURE dbo.p @id INT = as|",
		"CREATE PROCEDURE dbo.p WITH EXECUTE AS be|",
	} {
		t.Run(sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			for _, item := range items {
				if item.Detail == "keyword" {
					t.Errorf("unexpected keyword %q", item.Label)
				}
			}
		})
	}
}

func TestSQLKeywordCompletionDuringCatalogLoad(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, qp.database)] = &completionInventory{loading: true}
	lines, row, col := linesAndCursor(t, "sel|")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "SELECT") {
		t.Fatalf("items %v missing SELECT while catalog loads", labels(items))
	}
}

func TestSQLKeywordCompletionAcceptsPhrase(t *testing.T) {
	for _, tt := range []struct{ before, typed, after, want string }{
		{"", "sel", "", "SELECT "},
		{"", "create", "", "CREATE "},
		{"CREATE ", "ta", "", "CREATE TABLE "},
		{"CREATE ", "vi", " dbo.NewView AS SELECT 1 AS Id", "CREATE VIEW dbo.NewView AS SELECT 1 AS Id"},
		{"CREATE ", "ext", "", "CREATE EXTERNAL "},
		{"CREATE EXTERNAL ", "da", "", "CREATE EXTERNAL DATA SOURCE \nWITH (LOCATION='')"},
		{"CREATE EXTERNAL DATA ", "so", "", "CREATE EXTERNAL DATA SOURCE \nWITH (LOCATION='')"},
		{"CREATE ", "ext", " DATA SOURCE RemoteData", "CREATE EXTERNAL DATA SOURCE RemoteData"},
		{"CREATE ", "ext", " FILE FORMAT MyFmt", "CREATE EXTERNAL FILE FORMAT MyFmt"},
		{"CREATE ", "ext", " FORMAT MyFmt", "CREATE EXTERNAL FILE FORMAT MyFmt"},
		{"CREATE ", "ext", " /* keep */ DATA", "CREATE EXTERNAL /* keep */ DATA SOURCE "},
		{"CREATE EXTERNAL ", "da", " DATA SOURCE RemoteData", "CREATE EXTERNAL DATA SOURCE RemoteData"},
		{"CREATE EXTERNAL DATA ", "so", " SOURCE RemoteData", "CREATE EXTERNAL DATA SOURCE RemoteData"},
		{"CREATE EXTERNAL ", "da", " Source WITH (LOCATION = 'x')", "CREATE EXTERNAL DATA SOURCE Source WITH (LOCATION = 'x')"},
		{"CREATE EXTERNAL ", "da", " Data WITH (LOCATION = 'x')", "CREATE EXTERNAL DATA SOURCE Data WITH (LOCATION = 'x')"},
		{"DROP EXTERNAL ", "fi", " FILE", "DROP EXTERNAL FILE FORMAT "},
		{"CREATE EXTERNAL ", "fi", "", "CREATE EXTERNAL FILE FORMAT \nWITH (\n    FORMAT_TYPE = )"},
		{"ALTER EXTERNAL ", "da", "", "ALTER EXTERNAL DATA SOURCE "},
		{"DROP ", "ext", "", "DROP EXTERNAL DATA SOURCE "},
		{"DROP ", "ext", " Data;", "DROP EXTERNAL DATA SOURCE Data;"},
		{"DROP EXTERNAL ", "da", " Data", "DROP EXTERNAL DATA SOURCE Data"},
		{"DROP EXTERNAL ", "da", " DATA SOURCE RemoteData", "DROP EXTERNAL DATA SOURCE RemoteData"},
		{"DROP EXTERNAL FILE ", "fo", "", "DROP EXTERNAL FILE FORMAT "},
		{"ALTER ", "proc", "", "ALTER PROCEDURE "},
		{"CREATE OR ALTER ", "fun", "", "CREATE OR ALTER FUNCTION  ()\nRETURNS\nAS"},
		{"CREATE ", "or", "", "CREATE OR ALTER "},
		{"CREATE FUNCTION dbo.f() ", "ret", "", "CREATE FUNCTION dbo.f() RETURNS "},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE ", "as", "", "CREATE FUNCTION dbo.f() RETURNS TABLE AS "},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE AS ", "ret", "", "CREATE FUNCTION dbo.f() RETURNS TABLE AS RETURN "},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE AS RETURN (", "sel", ")", "CREATE FUNCTION dbo.f() RETURNS TABLE AS RETURN (SELECT )"},
		{"CREATE FUNCTION dbo.f() RETURNS INT WITH SCHEMABINDING ", "as", "", "CREATE FUNCTION dbo.f() RETURNS INT WITH SCHEMABINDING AS "},
		{"CREATE FUNCTION dbo.f() RETURNS INT WITH SCHEMABINDING AS ", "be", "", "CREATE FUNCTION dbo.f() RETURNS INT WITH SCHEMABINDING AS BEGIN\n    \nEND"},
		{"CREATE PROCEDURE dbo.p WITH RECOMPILE ", "as", "", "CREATE PROCEDURE dbo.p WITH RECOMPILE AS "},
		{"CREATE TABLE dbo.First (Id INT)\n", "cre", "", "CREATE TABLE dbo.First (Id INT)\nCREATE "},
		{"CREATE TABLE dbo.First (Id INT)\nCREATE ", "ta", "", "CREATE TABLE dbo.First (Id INT)\nCREATE TABLE "},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN RETURN ", "ab", " END", "CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN RETURN ABS() END"},
		{"CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN RETURN (SELECT Id FROM dbo.Customers ", "wh", "); END", "CREATE FUNCTION dbo.f() RETURNS INT AS BEGIN RETURN (SELECT Id FROM dbo.Customers WHERE ); END"},
		{"CREATE PROCEDURE dbo.p @id INT ", "as", " BEGIN SELECT 1 END", "CREATE PROCEDURE dbo.p @id INT AS BEGIN SELECT 1 END"},
		{"CREATE PROCEDURE dbo.p AS ", "be", "", "CREATE PROCEDURE dbo.p AS BEGIN\n    \nEND"},
		{"CREATE FUNCTION dbo.f(@id INT, @name ", "nv", ")", "CREATE FUNCTION dbo.f(@id INT, @name NVARCHAR())"},
		{"CREATE PROCEDURE dbo.p @name NVARCHAR(", "ma", ")", "CREATE PROCEDURE dbo.p @name NVARCHAR(MAX)"},
		{"CREATE PROCEDURE dbo.p @id INT ", "outp", "", "CREATE PROCEDURE dbo.p @id INT OUTPUT "},
		{"CREATE FUNCTION dbo.f() RETURNS @r TABLE (Id INT, Name ", "nv", ")", "CREATE FUNCTION dbo.f() RETURNS @r TABLE (Id INT, Name NVARCHAR())"},
		{"CREATE PROCEDURE dbo.p AS BEGIN SELECT 1;\n", "en", "", "CREATE PROCEDURE dbo.p AS BEGIN SELECT 1;\nEND "},
		{"CREATE FUNCTION dbo.f() RETURNS @r TABLE (Id INT) AS BEGIN INSERT INTO @r VALUES (1);\n", "ret", "", "CREATE FUNCTION dbo.f() RETURNS @r TABLE (Id INT) AS BEGIN INSERT INTO @r VALUES (1);\nRETURN "},
		{"DROP TABLE ", "if", "", "DROP TABLE IF EXISTS "},
		{"DROP TABLE IF ", "ex", "", "DROP TABLE IF EXISTS "},
		{"ALTER TABLE dbo.", "cu", "", "ALTER TABLE dbo.Customers "},
		{"DROP TABLE IF EXISTS dbo.", "cu", "", "DROP TABLE IF EXISTS dbo.Customers "},
		{"CREATE TABLE dbo.NewTable (Id ", "in", ")", "CREATE TABLE dbo.NewTable (Id INT)"},
		{"CREATE TABLE dbo.NewTable (Name ", "char", ")", "CREATE TABLE dbo.NewTable (Name CHAR())"},
		{"CREATE TABLE dbo.NewTable (Id INT ", "not", ")", "CREATE TABLE dbo.NewTable (Id INT NOT NULL)"},
		{"CREATE TABLE dbo.NewTable (Name VARCHAR(50) NOT ", "nu", ")", "CREATE TABLE dbo.NewTable (Name VARCHAR(50) NOT NULL)"},
		{"UPDATE dbo.Customers ", "se", "", "UPDATE dbo.Customers SET "},
		{"UPDATE dbo.Customers ", "se", " Name = 'x'", "UPDATE dbo.Customers SET Name = 'x'"},
		{"UPDATE dbo.Customers SET Name = 'x' ", "wh", "", "UPDATE dbo.Customers SET Name = 'x' WHERE "},
		{"UPDATE dbo.Customers SET Name.WRITE(N'x', 0, 1) ", "wh", "", "UPDATE dbo.Customers SET Name.WRITE(N'x', 0, 1) WHERE "},
		{"SELECT * FROM dbo.Customers ", "wh", " Id IS DISTINCT FROM 1", "SELECT * FROM dbo.Customers WHERE Id IS DISTINCT FROM 1"},
		{"", "exec", "", "EXEC "},
		{"SELECT * ", "from", "", "SELECT * FROM "},
		{"SELECT * FROM dbo.Customers ", "where", "", "SELECT * FROM dbo.Customers WHERE "},
		{"SELECT * FROM dbo.Customers ", "as", "", "SELECT * FROM dbo.Customers AS "},
		{"SELECT Id ", "as", "", "SELECT Id AS "},
		{"SELECT Name FROM dbo.Customers FOR JSON PATH ", "without", "", "SELECT Name FROM dbo.Customers FOR JSON PATH, WITHOUT_ARRAY_WRAPPER "},
		{"SELECT Name FROM dbo.Customers FOR JSON PATH, ", "without", "", "SELECT Name FROM dbo.Customers FOR JSON PATH, WITHOUT_ARRAY_WRAPPER "},
		{"SELECT Name FROM dbo.Customers FOR JSON PATH, WITHOUT_ARRAY_WRAPPER ", "incl", "", "SELECT Name FROM dbo.Customers FOR JSON PATH, WITHOUT_ARRAY_WRAPPER, INCLUDE_NULL_VALUES "},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ", "on", "", "SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON "},
		{"SELECT * FROM dbo.Customers c CROSS JOIN dbo.Orders o ", "whe", "", "SELECT * FROM dbo.Customers c CROSS JOIN dbo.Orders o WHERE "},
		{"SELECT * FROM dbo.Customers WHERE Id = 1 ", "and", " Name = 'x' AND Email IS NOT NULL", "SELECT * FROM dbo.Customers WHERE Id = 1 AND Name = 'x' AND Email IS NOT NULL"},
		{"SELECT ", "to", "", "SELECT TOP ()"},
		{"SELECT ", "cou", "", "SELECT COUNT()"},
		{"SELECT ", "av", "", "SELECT AVG()"},
		{"SELECT ", "cou", "(Id)", "SELECT COUNT(Id)"},
		{"SELECT * FROM dbo.Customers GROUP BY Name HAVING ", "cou", "", "SELECT * FROM dbo.Customers GROUP BY Name HAVING COUNT()"},
		{"SELECT * FROM dbo.Customers ", "ou", "", "SELECT * FROM dbo.Customers OUTER APPLY "},
		{"SELECT Name FROM dbo.Customers ", "ord", "", "SELECT Name FROM dbo.Customers ORDER BY "},
		{"SELECT Name FROM dbo.Customers WHERE Id <> 0 ", "win", "", "SELECT Name FROM dbo.Customers WHERE Id <> 0 WINDOW "},
		{"SELECT Name FROM dbo.Customers ", "ord", " BY Name", "SELECT Name FROM dbo.Customers ORDER BY Name"},
		{"SELECT Name FROM dbo.Customers ", "gro", " /* keep */ BY Name", "SELECT Name FROM dbo.Customers GROUP /* keep */ BY Name"},
		{"SELECT ROW_NUMBER() OVER (", "part", " BY Id)", "SELECT ROW_NUMBER() OVER (PARTITION BY Id)"},
		{"SELECT Name FROM dbo.Customers GROUP BY ", "rollup", "", "SELECT Name FROM dbo.Customers GROUP BY ROLLUP()"},
	} {
		for _, accept := range []struct {
			name string
			key  tcell.Key
		}{{"Tab", tcell.KeyTab}, {"Enter", tcell.KeyEnter}} {
			t.Run(tt.want+"/"+accept.name, func(t *testing.T) {
				qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
				qp.editor.SetText(tt.before + tt.after)
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
				for range []rune(tt.after) {
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
				}
				for _, r := range tt.typed {
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
				}
				if !qp.editor.OverlayActive() {
					t.Fatal("keyword popup did not open")
				}
				qp.editor.HandleKey(tcell.NewEventKey(accept.key, "", tcell.ModNone))
				if got := qp.editor.Text(); got != tt.want {
					t.Fatalf("Text() = %q, want %q", got, tt.want)
				}
			})
		}
	}
}

func TestSQLExternalCompletionContinuesAfterExistingKeywords(t *testing.T) {
	for _, tt := range []struct{ before, typed, after, want string }{
		{"CREATE ", "ext", " DATA /* keep */ SOURCE", "CREATE EXTERNAL DATA /* keep */ SOURCE Src"},
		{"DROP ", "ext", " FILE FORMAT", "DROP EXTERNAL FILE FORMAT Src"},
		{"CREATE EXTERNAL ", "fi", " FORMAT", "CREATE EXTERNAL FILE FORMAT Src"},
		{"CREATE EXTERNAL ", "da", " SOURCE", "CREATE EXTERNAL DATA SOURCE Src"},
		{"CREATE ", "ext", " SOURCE", "CREATE EXTERNAL DATA SOURCE Src"},
		// The CREATE header expands, caret on the name.
		{"CREATE EXTERNAL ", "da", "", "CREATE EXTERNAL DATA SOURCE Src\nWITH (LOCATION='')"},
		{"  CREATE EXTERNAL DATA ", "so", "", "  CREATE EXTERNAL DATA SOURCE Src\n  WITH (LOCATION='')"},
		{"CREATE EXTERNAL ", "fi", "", "CREATE EXTERNAL FILE FORMAT Src\nWITH (\n    FORMAT_TYPE = )"},
		{"ALTER EXTERNAL ", "da", "", "ALTER EXTERNAL DATA SOURCE Src"},
		{"DROP EXTERNAL ", "da", "", "DROP EXTERNAL DATA SOURCE Src"},
		{"DROP EXTERNAL FILE ", "fo", "", "DROP EXTERNAL FILE FORMAT Src"},
	} {
		for _, accept := range []struct {
			name string
			key  tcell.Key
		}{{"Tab", tcell.KeyTab}, {"Enter", tcell.KeyEnter}} {
			t.Run(tt.want+"/"+accept.name, func(t *testing.T) {
				qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
				qp.editor.SetText(tt.before + tt.after)
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
				for range []rune(tt.after) {
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
				}
				for _, r := range tt.typed {
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
				}
				if !qp.editor.OverlayActive() {
					t.Fatal("keyword popup did not open")
				}
				qp.editor.HandleKey(tcell.NewEventKey(accept.key, "", tcell.ModNone))
				for _, r := range "Src" {
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
				}
				if got := qp.editor.Text(); got != tt.want {
					t.Errorf("Text() = %q, want %q", got, tt.want)
				}
			})
		}
	}
}

// Enter after a space or "*" is a newline, not the first keyword offered
// ("=", FROM).
func TestSQLKeywordCompletionEnterWithNothingTypedIsNewline(t *testing.T) {
	for _, before := range []string{
		"SELECT * FROM dbo.Customers WHERE Name ",
		"SELECT *",
	} {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		for _, r := range before {
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
		}
		if !qp.editor.OverlayActive() {
			t.Fatalf("%q: keyword popup did not open", before)
		}
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
		if got := qp.editor.Text(); got != before+"\n" {
			t.Errorf("Text() = %q, want %q", got, before+"\n")
		}
	}
}

// A started keyword commits on Enter even where the word could be a new
// alias (docs/decisions.md, Enter commits a keyword at an alias position):
// "FROM t WH" Enter is WHERE, as "FROM t WHERE Id = 1 GR" Enter is GROUP BY.
func TestSQLKeywordCompletionEnterCommitsAtAliasPosition(t *testing.T) {
	for _, tt := range []struct{ typed, want string }{
		{"SELECT * FROM dbo.Customers WH", "SELECT * FROM dbo.Customers WHERE "},
		{"SELECT * FROM dbo.Customers GR", "SELECT * FROM dbo.Customers GROUP BY "},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o", "SELECT * FROM dbo.Customers c JOIN dbo.Orders ON "},
	} {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		for _, r := range tt.typed {
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
		}
		if !qp.editor.OverlayActive() {
			t.Fatalf("%q: keyword popup did not open", tt.typed)
		}
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
		if got := qp.editor.Text(); got != tt.want {
			t.Errorf("%q: Text() = %q, want %q", tt.typed, got, tt.want)
		}
	}
}

func TestSQLCompletionDDLTargets(t *testing.T) {
	for _, tt := range []struct{ sql, want, absent string }{
		{"CREATE TABLE d|", "dbo", "dbo.Customers"},
		{"CREATE TABLE dbo.cu|", "", "dbo.Customers"},
		{"CREATE VIEW d|", "dbo", "dbo.vActiveCustomers"},
		{"ALTER TABLE cu|", "dbo.Customers", "dbo.vActiveCustomers"},
		{"ALTER TABLE dbo.cu|", "dbo.Customers", "Name"},
		{"ALTER VIEW dbo.cu|", "dbo.vActiveCustomers", "dbo.Customers"},
		{"DROP TABLE IF EXISTS dbo.cu|", "dbo.Customers", "dbo.vActiveCustomers"},
		{"DROP VIEW dbo.cu|", "dbo.vActiveCustomers", "dbo.Customers"},
		{"ALTER TABLE Billing.a|", "audit", "dbo.Customers"},
		{"ALTER TABLE Billing.audit.Tr|", "audit.Trail", "At"},
		{"ALTER TABLE Billing..In|", "dbo.Invoices", "InvoiceNo"},
		{"TRUNCATE TABLE Billing.audit.Tr|", "audit.Trail", "At"},
		{"TRUNCATE TABLE Billing.dbo.In|", "dbo.Invoices", "InvoiceNo"},
		{"TRUNCATE TABLE Pending.dbo.In|", loadingCompletionItem.Label, "dbo.Invoices"},
		{"DROP TABLE IF EXISTS Billing.dbo.In|", "dbo.Invoices", "InvoiceNo"},
		{"DROP TABLE dbo.Customers, dbo.Orders, Billing.dbo.In|", "dbo.Invoices", "InvoiceNo"},
		{"CREATE TABLE Billing.a|", "audit", "audit.Trail"},
		{"CREATE TABLE Billing.audit.Tr|", "", "audit.Trail"},
		{"ALTER TABLE Pending.dbo.In|", loadingCompletionItem.Label, "dbo.Invoices"},
		{"ALTER TABLE Locked.dbo.In|", "", "dbo.Invoices"},
		{"ALTER VIEW Billing.dbo.In|", "", "dbo.Invoices"},
		{"CREATE TABLE dbo.NewTable (|)", "", "dbo.Customers"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newCrossDBPanel(t)
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if tt.want != "" && !containsLabel(items, tt.want) {
				t.Fatalf("items %v missing %q", labels(items), tt.want)
			}
			if containsLabel(items, tt.absent) {
				t.Fatalf("items %v unexpectedly contain %q", labels(items), tt.absent)
			}
		})
	}
}

func TestSQLCompletionDDLDialects(t *testing.T) {
	for _, tt := range []struct{ sql, absent string }{
		{"CREATE |", "INDEX"},
		{"CREATE OR ALTER |", "TRIGGER"},
		{"CREATE TABLE |", "testdb"},
		{"CREATE TABLE dbo.NewTable (Name |)", "NVARCHAR"},
		{"CREATE TABLE dbo.NewTable (Name |)", "DATETIME"},
		{"CREATE TABLE dbo.NewTable (Name |)", "BINARY"},
	} {
		t.Run(tt.sql+"/"+tt.absent, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			qp.conn.Server = fabricConn(t).Server
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if containsLabel(items, tt.absent) {
				t.Fatalf("items %v unexpectedly contain %q in Fabric", labels(items), tt.absent)
			}
		})
	}
}

func TestSQLFabricStarModifiers(t *testing.T) {
	for _, tt := range []struct{ sql, want, absent string }{
		{"SELECT * |", "EXCLUDE", "EXCEPT"},
		{"SELECT * ex| FROM dbo.Customers", "EXCLUDE", "EXCEPT"},
		{"SELECT TOP (5) WITH TIES * | FROM dbo.Customers ORDER BY Name", "EXCLUDE", ""},
		{"SELECT * li| FROM dbo.Customers", "LIKE", ""},
		{"SELECT * not| FROM dbo.Customers", "NOT LIKE", ""},
		{"FROM dbo.Customers SELECT * |", "EXCLUDE", "FROM"},
		{"FROM dbo.Customers SELECT * li|", "LIKE", ""},
		{"FROM dbo.Customers SELECT * not|", "NOT LIKE", ""},
		{"SELECT * NOT li| FROM dbo.Customers", "LIKE", "FROM"},
		{"SELECT * EXCLUDE(Id) fr|", "FROM", "EXCLUDE"},
		{"SELECT * EXCLUDE(Id, Name) fr|", "FROM", "EXCLUDE"},
		{"SELECT * EXCLUDE(Id) |", "EXCLUDE", ""},
		{"SELECT * EXCLUDE(Id, Name) not|", "NOT LIKE", "EXCLUDE"},
		{"SELECT * EXCLUDE(Id) NOT li|", "LIKE", "FROM"},
		{"FROM dbo.Customers\nSELECT * EXCLUDE(Id) |", "LIKE", "EXCEPT"},
		{"FROM dbo.Customers\nSELECT * EXCLUDE(Id) |", "NOT LIKE", ""},
		{"FROM dbo.Customers SELECT * EXCLUDE(Id, Name) li|", "LIKE", "FROM"},
		{"FROM dbo.Customers SELECT * EXCLUDE(Id, Name) not|", "NOT LIKE", "FROM"},
		{"FROM dbo.Customers SELECT * EXCLUDE(Id) NOT li|", "LIKE", "FROM"},
		{"SELECT * EXCLUDE(Id) LIKE 'N%' fr|", "FROM", "LIKE"},
		{"FROM dbo.Customers SELECT * EXCLUDE(Id) NOT LIKE 'N%' wh|", "WHERE", "LIKE"},
		{"SELECT * LIKE 'N%' fr|", "FROM", "NOT LIKE"},
		{"SELECT * NOT LIKE 'N%' fr|", "FROM", "LIKE"},
		{"FROM dbo.Customers SELECT * EXCLUDE(Id, Name) wh|", "WHERE", "FROM"},
		{"FROM dbo.Customers SELECT * LIKE 'N%' wh|", "WHERE", "EXCEPT"},
		{"FROM dbo.Customers SELECT * NOT LIKE 'N%' wh|", "WHERE", "LIKE"},
		{"SELECT * EXCLUDE(|) FROM dbo.Customers", "Name", "COUNT"},
		{"SELECT * EXCLUDE(Id, Na|) FROM dbo.Customers", "Name", "ABS"},
		{"SELECT * EXCLUDE(|) FROM (VALUES (1, 2)) AS v(x, y)", "y", "dbo.Customers"},
		{"SELECT * REPLACE(1 AS |) FROM (VALUES (1, 2)) AS v(x, y)", "y", "dbo.Customers"},
		{"FROM dbo.Customers SELECT * EXCLUDE(Id, |)", "Name", "COUNT"},
		{"SELECT * EXCLUDE([Na|]) FROM dbo.Customers", "Name", ""},
		{"SELECT * EXCLUDE(Id) FROM dbo.Cus|", "dbo.Customers", "Name"},
		{"FROM dbo.Customers SELECT * EXCLUDE(Id)\nSELECT | FROM dbo.Orders", "Total", "Name"},
		{"FROM dbo.Customers SELECT * EXCLUDE(|)\nSELECT Total FROM dbo.Orders", "Name", "Total"},
		{"WITH c AS (SELECT * EXCLUDE(|) FROM dbo.Customers) SELECT * FROM c", "Name", "COUNT"},
		{"FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId\nSELECT o.* EXCLUDE(|)", "CustomerId", "Email"},
		{"FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId\nSELECT o.* EXCLUDE(o.|)", "Total", "Email"},
		{"FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId\nSELECT o.* EXCLUDE(Total, |)", "CustomerId", "Total"},
		{"FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId\nSELECT o.* EXCLUDE(Total) RENAME(|)", "Id", "Total"},
		{"FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId\nSELECT o.* EXCLUDE(Total) REPLACE(|)", "Email", ""},
		{"FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId\nSELECT o.* EXCLUDE(Total) REPLACE(Id * 2 AS |)", "CustomerId", "o"},
		{"FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId\nSELECT * EXCLUDE(c.Name, o.Total) REPLACE(1 AS |)", "Email", "c"},
		{"FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId\nSELECT * EXCLUDE(c.Name, o.Total) RENAME(|)", "c", "Total"},
		{"FROM dbo.Customers c\nSELECT * EXCLUDE(Id)\n\tRENAME(Name AS N)\n\t|", "UNION", "Email"},
		{"FROM dbo.Customers c\nSELECT * EXCLUDE(Id)\n\tRENAME(Name AS N)\n\t|", "WHERE", "c"},
		{"FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId\nSELECT * EXCLUDE(Name, o.|)", "Total", "Name"},
		{"SELECT * EXCLUDE(o.To|) FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId", "Total", ""},
		{"SELECT Name ex| FROM dbo.Customers", "", "EXCLUDE"},
		{"SELECT COUNT(*) ex| FROM dbo.Customers", "", "EXCLUDE"},
		{"SELECT 2 * ex| FROM dbo.Customers", "", "EXCLUDE"},
		{"SELECT * FROM dbo.Customers WHERE Id * ex|", "", "EXCLUDE"},
		{"SELECT * EXCEPT SELECT Name FROM dbo.Customers wh|", "WHERE", ""},
		// REPLACE and RENAME, chained with the others in any order, repeated.
		{"SELECT * |", "REPLACE", ""},
		{"SELECT * |", "RENAME", ""},
		{"SELECT * ren| FROM dbo.Customers", "RENAME", "REPLACE"},
		{"SELECT * RENAME(Id AS I) REPLACE(Name AS Name) |", "EXCLUDE", ""},
		{"SELECT * LIKE 'N%' REPLACE(Name AS Name) RENAME(Id AS I) EXCLUDE(Email) |", "NOT LIKE", ""},
		{"SELECT Name, * | FROM dbo.Customers", "REPLACE", ""},
		{"SELECT c.* | FROM dbo.Customers c", "RENAME", ""},
		{"SELECT Name | FROM dbo.Customers", "AS", "RENAME"},
		{"SELECT * REPLACE(|) FROM dbo.Customers", "Name", "COUNT"},
		{"SELECT * REPLACE(|) FROM dbo.Customers", "ABS", ""},
		{"SELECT * REPLACE(Id * 2 |) FROM dbo.Customers", "AS", "Name"},
		{"SELECT * REPLACE('a:' |) FROM dbo.Customers", "AS", "ABS"},
		{"SELECT * REPLACE(Id * 2 AS |) FROM dbo.Customers", "Name", "ABS"},
		{"SELECT * REPLACE(Id * 2 AS Id, |) FROM dbo.Customers", "ABS", ""},
		{"SELECT * EXCLUDE(Id) RENAME(Name AS N) REPLACE(|) FROM dbo.Customers", "Email", ""},
		{"FROM dbo.Customers SELECT * LIKE 'N%' REPLACE(|)", "Name", ""},
		{"SELECT * RENAME(|) FROM dbo.Customers", "Name", "ABS"},
		{"SELECT * RENAME(Id |) FROM dbo.Customers", "AS", "Name"},
		{"SELECT * RENAME(Id AS I, |) FROM dbo.Customers", "Name", "ABS"},
		{"SELECT * RENAME(| AS x) FROM dbo.Customers", "Name", "Customers"},
		{"SELECT * EXCLUDE(|) FROM dbo.Customers", "Name", "Customers"},
		{"SELECT c.* RENAME(| AS x) FROM dbo.Customers c JOIN dbo.Orders o ON o.CustomerId = c.Id", "Name", "c"},
		{"SELECT * RENAME(Id AS I, | AS x) FROM dbo.Customers", "Name", "Id"},
		{"SELECT * RENAME(Id AS I) RENAME(|) FROM dbo.Customers", "Name", "Id"},
		{"SELECT * EXCLUDE(Name, Id) REPLACE(|) FROM dbo.Customers", "Name", ""},
		{"SELECT * LIKE 'N%' REPLACE(|) FROM dbo.Customers", "Email", ""},
		{"SELECT * EXCLUDE(Name) REPLACE(1 AS |) FROM dbo.Customers", "Email", "Name"},
		{"SELECT * EXCLUDE(Name) RENAME(N|) FROM dbo.Customers", "", "Name"},
		{"SELECT * RENAME(Name AS N) EXCLUDE(|) FROM dbo.Customers", "N", "Name"},
		{"SELECT * RENAME(Name AS N) EXCLUDE(N) REPLACE(1 AS |) FROM dbo.Customers", "Email", "N"},
		{"SELECT * LIKE 'N%' EXCLUDE(|) FROM dbo.Customers", "Name", "Email"},
		{"FROM dbo.Customers SELECT * NOT LIKE 'N%' REPLACE(1 AS |)", "Email", "Name"},
		{"SELECT * LIKE '[EI]%' RENAME(|) FROM dbo.Customers", "Id", "Name"},
		{"SELECT * LIKE '_d' EXCLUDE(|) FROM dbo.Customers", "Id", "Email"},
		{"SELECT * LIKE N'%a%' EXCLUDE(|) FROM dbo.Customers", "Email", "Id"},
		{"SELECT REPLACE(|) FROM dbo.Customers", "ABS", ""},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			qp.conn.Server = fabricConn(t).Server
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if tt.want != "" && !containsLabel(items, tt.want) {
				t.Fatalf("missing %q in %v", tt.want, labels(items))
			}
			if tt.absent != "" && slices.ContainsFunc(items, starModifierMatch(tt.absent)) {
				t.Fatalf("unexpected %q in %v", tt.absent, labels(items))
			}
		})
	}
	// A pattern, a new name, or the end of an item: nothing completes.
	for _, sql := range []string{
		"SELECT * LIKE | FROM dbo.Customers", "SELECT * EXCLUDE(Id) NOT LIKE | FROM dbo.Customers",
		"SELECT * RENAME(Id AS |) FROM dbo.Customers", "SELECT * RENAME(Id AS I |) FROM dbo.Customers",
		"SELECT * REPLACE(Id * 2 AS Id |) FROM dbo.Customers", "SELECT * EXCLUDE(Id |) FROM dbo.Customers",
		"SELECT * EXCLUDE(o.Total |) FROM dbo.Orders o", "SELECT * REPLACE(1 AS o.|) FROM dbo.Orders o",
		"SELECT * EXCLUDE(dbo.Orders.|) FROM dbo.Orders",
		"FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId\nSELECT o.* EXCLUDE(c.|)",
	} {
		t.Run(sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			qp.conn.Server = fabricConn(t).Server
			lines, row, col := linesAndCursor(t, sql)
			if items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col)); len(items) != 0 {
				t.Fatalf("offered %v", labels(items))
			}
		})
	}
	for _, sql := range []string{"SELECT * |", "SELECT * ex|", "SELECT * li|", "SELECT * not|", "SELECT * re|"} {
		t.Run("SQLServer/"+sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			for _, label := range []string{"EXCLUDE", "EXCEPT", "REPLACE", "RENAME", "LIKE", "NOT LIKE"} {
				if slices.ContainsFunc(items, starModifierMatch(label)) {
					t.Fatalf("unexpected Fabric modifier %q in %v", label, labels(items))
				}
			}
		})
	}
}

// starModifierMatch matches label's item; for EXCEPT only a star modifier
// call, EXCEPT(...) as BigQuery's (Fabric's is EXCLUDE): after a select list
// EXCEPT is also the set operator, EXCEPT (FROM ), which is right.
func starModifierMatch(label string) func(editor.CompletionItem) bool {
	return func(it editor.CompletionItem) bool {
		return it.Label == label && (label != "EXCEPT" || strings.HasPrefix(it.Text, "EXCEPT("))
	}
}

// A derived table's or CTE's columns follow its star's modifiers in written
// order, as Fabric returns them (daily, 2027-01-02).
func TestSQLFabricStarModifiedColumns(t *testing.T) {
	for sql, want := range map[string]string{
		"SELECT d.| FROM (SELECT * EXCLUDE (Email) RENAME (Name AS Nm) FROM dbo.Customers) d":                             "Id:int, not null Nm:nvarchar(50), not null",
		"SELECT d.| FROM (SELECT * REPLACE (Id + 1 AS Id) FROM dbo.Customers) d":                                          "Email:varchar(200) Id:column Name:nvarchar(50), not null",
		"SELECT d.| FROM (SELECT * RENAME (Name AS Nm) LIKE 'N%' FROM dbo.Customers) d":                                   "Nm:nvarchar(50), not null",
		"SELECT d.| FROM (SELECT * NOT LIKE 'N%' FROM dbo.Customers) d":                                                   "Email:varchar(200) Id:int, not null",
		"SELECT d.| FROM (SELECT c.* EXCLUDE (c.Email), 1 AS one FROM dbo.Customers c) d":                                 "Id:int, not null Name:nvarchar(50), not null one:column",
		"WITH d AS (SELECT * REPLACE (CAST(Id AS varchar(9)) AS Id) EXCLUDE (Name) FROM dbo.Customers) SELECT d.| FROM d": "Email:varchar(200) Id:column",
	} {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		qp.conn.Server = fabricConn(t).Server
		lines, row, col := linesAndCursor(t, sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		var got []string
		for _, it := range items {
			got = append(got, it.Label+":"+it.Detail)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s:\n got %s\nwant %s", sql, strings.Join(got, " "), want)
		}
	}
}

func TestSQLFabricStarModifierCompletionInEditor(t *testing.T) {
	for _, tt := range []struct{ before, typed, after, want string }{
		{"SELECT * ", "ex", "", "SELECT * EXCLUDE(|)"},
		{"SELECT * ", "ex", "(Id, Name) FROM dbo.Customers", "SELECT * EXCLUDE(|Id, Name) FROM dbo.Customers"},
		{"FROM dbo.Customers SELECT * ", "ex", "", "FROM dbo.Customers SELECT * EXCLUDE(|)"},
		{"SELECT * ", "li", "", "SELECT * LIKE '|' "},
		{"SELECT * ", "not", "", "SELECT * NOT LIKE '|' "},
		{"FROM dbo.Customers SELECT * ", "not", "", "FROM dbo.Customers SELECT * NOT LIKE '|' "},
		{"SELECT * EXCLUDE(Id, ", "na", ") FROM dbo.Customers", "SELECT * EXCLUDE(Id, Name|) FROM dbo.Customers"},
		{"FROM dbo.Customers\nSELECT * EXCLUDE(Id) ", "li", "", "FROM dbo.Customers\nSELECT * EXCLUDE(Id) LIKE '|' "},
		{"FROM dbo.Customers\nSELECT * EXCLUDE(Id, Name) ", "not", "", "FROM dbo.Customers\nSELECT * EXCLUDE(Id, Name) NOT LIKE '|' "},
		{"SELECT * EXCLUDE(Id) ", "li", " FROM dbo.Customers", "SELECT * EXCLUDE(Id) LIKE '|' FROM dbo.Customers"},
		{"SELECT * ", "rep", "", "SELECT * REPLACE(| AS )"},
		{"SELECT * EXCLUDE(Id) ", "ren", " FROM dbo.Customers", "SELECT * EXCLUDE(Id) RENAME(| AS ) FROM dbo.Customers"},
		{"SELECT * ", "ren", "(Id AS I)", "SELECT * RENAME(|Id AS I)"},
		{"SELECT * REPLACE(Id * 2 ", "a", ") FROM dbo.Customers", "SELECT * REPLACE(Id * 2 AS |) FROM dbo.Customers"},
		{"SELECT * REPLACE(Id * 2 AS ", "na", ") FROM dbo.Customers", "SELECT * REPLACE(Id * 2 AS Name|) FROM dbo.Customers"},
		{"SELECT * RENAME(", "na", ") FROM dbo.Customers", "SELECT * RENAME(Name|) FROM dbo.Customers"},
		{"SELECT * RENAME(Name ", "a", ") FROM dbo.Customers", "SELECT * RENAME(Name AS |) FROM dbo.Customers"},
	} {
		for _, key := range []tcell.Key{tcell.KeyTab, tcell.KeyEnter} {
			t.Run(fmt.Sprintf("%s/%v", tt.want, key), func(t *testing.T) {
				qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
				qp.conn.Server = fabricConn(t).Server
				qp.editor.SetText(tt.before + tt.after)
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
				for range []rune(tt.after) {
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
				}
				for _, r := range tt.typed {
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
				}
				if !qp.editor.OverlayActive() {
					t.Fatal("modifier popup did not open")
				}
				qp.editor.HandleKey(tcell.NewEventKey(key, "", tcell.ModNone))
				if got, want := qp.editor.Text(), strings.Replace(tt.want, "|", "", 1); got != want {
					t.Fatalf("Text() = %q, want %q", got, want)
				}
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone))
				if got, want := qp.editor.Text(), strings.Replace(tt.want, "|", "x", 1); got != want {
					t.Fatalf("typing at cursor produced %q, want %q", got, want)
				}
			})
		}
	}
}

// CREATE OR ALTER (2016 SP1) and DROP … IF EXISTS (2016) are at the supported
// floor, so they are offered whatever version the server reports — below the
// floor too, where gossms warns at connect rather than trimming completions.
// EXTERNAL headers are syntax suggestions, not a server capability check.
func TestSQLCompletionDDLSyntaxVersions(t *testing.T) {
	for _, version := range []string{"12.0.2000.0", "13.0.1601.5", "13.0.4001.0", "14.0.1000.169"} {
		t.Run(version, func(t *testing.T) {
			sc, _ := newGConnAtVersion(t, version)
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			qp.conn.Server = sc.Server
			for _, syntax := range []struct{ sql, label string }{
				{"CREATE or|", "OR ALTER"},
				{"DROP TABLE if|", "IF EXISTS"},
				{"CREATE ext|", "EXTERNAL"},
				{"CREATE EXTERNAL fi|", "FILE FORMAT"},
				{"DROP EXTERNAL fi|", "FILE FORMAT"},
			} {
				lines, row, col := linesAndCursor(t, syntax.sql)
				items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				if !containsLabel(items, syntax.label) {
					t.Fatalf("%s missing from %v", syntax.label, labels(items))
				}
			}
		})
	}
}

func TestSQLCompletionUpdateSetThenColumns(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.editor.SetText("UPDATE dbo.Customers ")
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
	for _, prefix := range []string{"se", "na"} {
		for _, r := range prefix {
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
		}
		if !qp.editor.OverlayActive() {
			t.Fatalf("completion popup did not open for %q", prefix)
		}
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	}
	if got, want := qp.editor.Text(), "UPDATE dbo.Customers SET Name"; got != want {
		t.Fatalf("Text() = %q, want %q", got, want)
	}
}

func TestSQLKeywordCompletionStarAfterAcceptedSelect(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	for _, r := range "sel" {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl))
	if !qp.editor.OverlayActive() {
		t.Fatal("Ctrl+Space did not offer SELECT expressions")
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	if got, want := qp.editor.Text(), "SELECT * "; got != want {
		t.Fatalf("Text() = %q, want %q", got, want)
	}
}

func TestSQLApplySourceOrdersFunctionsSchemasDatabases(t *testing.T) {
	qp := newTestQueryPanelWithFunctions(t)
	lines, row, col := linesAndCursor(t, "SELECT * FROM dbo.Customers c CROSS APPLY |")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	last, user := -1, false
	for _, item := range items {
		if item.Partial {
			continue // substring matches follow the prefix matches, in their own order
		}
		rank := applySourceRank(item)
		if rank < last {
			t.Fatalf("%s (%s) after a later group in %v", item.Label, item.Detail, labels(items))
		}
		last, user = rank, user || item.Label == "dbo.fnOrdersFor"
	}
	if !user || last != 2 || !containsLabel(items, "VALUES") || !containsLabel(items, "dbo") {
		t.Fatalf("missing a group in %v", labels(items))
	}
	// A prefix match leads a substring one: Tab must not take dbo.fnOrdersFor for "d".
	lines, row, col = linesAndCursor(t, "SELECT * FROM dbo.Customers c CROSS APPLY d|")
	if items, _ = qp.sqlCompletionCandidates(completionReq(lines, row, col)); len(items) == 0 || items[0].Label != "dbo" {
		t.Fatalf("first of %v, want dbo", labels(items))
	}
}

func TestSQLSmallAliasAndJSONOptions(t *testing.T) {
	for _, tt := range []struct {
		sql, label   string
		fabric, want bool
	}{
		{"SELECT * FROM dbo.Customers as|", "AS", false, true},
		{"SELECT * FROM dbo.Customers JOIN dbo.Orders as|", "AS", false, true},
		{"SELECT * FROM dbo.Customers CROSS APPLY dbo.fnOrdersFor(1) as|", "AS", false, true},
		{"SELECT Id as| FROM dbo.Customers", "AS", false, true},
		{"SELECT c.Name, c.Id as| FROM dbo.Customers c", "AS", false, true},
		{"SELECT * FROM dbo.Customers c as|", "AS", false, false},
		{"SELECT Id label as| FROM dbo.Customers", "AS", false, false},
		{"SELECT Id AS label as| FROM dbo.Customers", "AS", false, false},
		{"SELECT * as| FROM dbo.Customers", "AS", false, false},
		{"SELECT c.* as| FROM dbo.Customers c", "AS", false, false},
		{"SELECT * FROM dbo.Customers WHERE Id as|", "AS", false, false},
		{"SELECT * FROM dbo.Customers CROSS APPLY |", "Id", false, false},
		{"SELECT * FROM dbo.Customers CROSS APPLY |", "dbo.Customers", false, false},
		{"SELECT * FROM dbo.Customers CROSS APPLY |", "dbo.fnOrdersFor", false, true},
		{"SELECT * FROM dbo.Customers CROSS APPLY |", "STRING_SPLIT", false, true},
		{"SELECT * FROM dbo.Customers CROSS APPLY |", "VALUES", false, true},
		{"SELECT * FROM |", "VALUES", false, true},
		{"SELECT * FROM dbo.Customers c LEFT JOIN |", "VALUES", false, true},
		{"SELECT * FROM dbo.Customers c, |", "VALUES", false, true},
		{"DELETE FROM |", "VALUES", false, false},
		{"DELETE c FROM dbo.Customers c JOIN |", "VALUES", false, true},
		{"UPDATE dbo.Customers SET Name = 'x' FROM |", "VALUES", false, true},
		{"MERGE dbo.Customers AS t USING |", "VALUES", false, true},
		{"SELECT * FROM dbo.Customers OUTER APPLY dbo.|", "dbo.Customers", false, false},
		{"SELECT * FROM dbo.Customers OUTER APPLY dbo.|", "dbo.fnOrdersFor", false, true},
		{"SELECT * FROM dbo.Customers c CROSS APPLY dbo.fnOrdersFor(c.|)", "Id", false, true},
		{"SELECT * FROM dbo.Customers WHERE EXISTS(fr|)", "FROM", true, true},
		{"SELECT * FROM dbo.Customers WHERE NOT EXISTS(fr|)", "FROM", true, true},
		{"SELECT * FROM dbo.Customers WHERE EXISTS(fr|)", "FROM", false, false},
		{"SELECT Name FROM dbo.Customers FOR JSON PATH wi|", "WITHOUT_ARRAY_WRAPPER", false, true},
		{"SELECT Name FROM dbo.Customers FOR JSON AUTO, wi|", "WITHOUT_ARRAY_WRAPPER", true, true},
		{"SELECT Name FROM dbo.Customers FOR JSON PATH, WITHOUT_ARRAY_WRAPPER wi|", "WITHOUT_ARRAY_WRAPPER", false, false},
		{"SELECT Name FROM dbo.Customers FOR XML PATH wi|", "WITHOUT_ARRAY_WRAPPER", false, false},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithFunctions(t)
			if tt.fabric {
				qp.conn.Server = fabricConn(t).Server
			}
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if got := containsLabel(items, tt.label); got != tt.want {
				t.Fatalf("%s present=%v, want %v in %v", tt.label, got, tt.want, labels(items))
			}
		})
	}
}

func TestSQLKeywordCompletionExpandedContexts(t *testing.T) {
	for _, tt := range []struct {
		sql, label string
		fabric     bool
	}{
		{"SELECT |", "*", false},
		{"SELECT |", "COUNT", false},
		{"SELECT |", "AVG", false},
		{"SELECT DISTINCT co|", "COUNT", false},
		{"SELECT Name, av| FROM dbo.Customers", "AVG", false},
		{"SELECT TOP (10) co|", "COUNT", false},
		{"SELECT * FROM dbo.Customers GROUP BY Name HAVING co|", "COUNT", false},
		{"SELECT * FROM dbo.Customers GROUP BY Name HAVING |", "AVG", false},
		{"SELECT * FROM dbo.Customers GROUP BY Name HAVING COUNT(*) > 1 AND av|", "AVG", false},
		{"fr|", "FROM", true},
		{"FROM dbo.Customers sel|", "SELECT", true},
		{"FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId sel|", "SELECT", true},
		{"FROM dbo.Customers SELECT co|", "COUNT", true},
		{"SELECT Name FROM dbo.Customers GROUP BY a|", "ALL", true},
		{"SELECT Name FROM dbo.Customers qua|", "QUALIFY", true},
		{"SELECT Name FROM dbo.Customers HAVING COUNT(*) > 1 qua|", "QUALIFY", true},
		{"SELECT Name FROM dbo.Customers QUALIFY ROW_NUMBER() OVER (ORDER BY Id) = 1 ord|", "ORDER BY", true},
		{"SELECT Name FROM dbo.Customers fo|", "FOR JSON", false},
		{"SELECT Name FROM dbo.Customers fo|", "FOR XML", false},
		{"SELECT Name FROM dbo.Customers fo|", "FOR BROWSE", false},
		{"SELECT Name FROM dbo.Customers ORDER BY Name DESC fo|", "FOR JSON", false},
		{"SELECT Name FROM dbo.Customers ord| FOR XML PATH", "ORDER BY", false},
		{"SELECT Name FROM dbo.Customers FOR j|", "JSON", false},
		{"SELECT Name FROM dbo.Customers FOR x|", "XML", false},
		{"SELECT Name FROM dbo.Customers FOR b|", "BROWSE", false},
		{"SELECT Name FROM dbo.Customers FOR JSON p|", "PATH", false},
		{"SELECT Name FROM dbo.Customers FOR XML au|", "AUTO", false},
		{"SELECT Name FROM dbo.Customers fo|", "FOR JSON", true},
		{"SELECT * FROM dbo.Customers cr|", "CROSS APPLY", false},
		{"SELECT * FROM dbo.Customers ou|", "OUTER APPLY", false},
		{"SELECT * FROM dbo.Customers CROSS a|", "APPLY", false},
		{"SELECT * FROM dbo.Customers OUTER a|", "APPLY", false},
		{"SELECT * FROM dbo.Customers cr| APPLY dbo.fn(1)", "CROSS APPLY", false},
	} {
		t.Run(tt.sql+"/"+tt.label, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if tt.fabric {
				qp.conn.Server = fabricConn(t).Server
			}
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if !containsLabel(items, tt.label) {
				t.Fatalf("items %v missing %q", labels(items), tt.label)
			}
		})
	}
}

func TestSQLKeywordCompletionDialectAndClauseBoundaries(t *testing.T) {
	for _, tt := range []struct {
		sql, absent string
		fabric      bool
	}{
		{"fr|", "FROM", false},
		{"SELECT Name FROM dbo.Customers qua|", "QUALIFY", false},
		{"SELECT Name FROM dbo.Customers fo|", "FOR XML", true},
		{"SELECT Name FROM dbo.Customers fo|", "FOR BROWSE", true},
		{"SELECT Name FROM dbo.Customers FOR b|", "BROWSE", true},
		{"SELECT Name FROM dbo.Customers FOR x|", "XML", true},
		{"SELECT (SELECT Id FROM dbo.Orders fo|) FROM dbo.Customers", "FOR JSON", true},
		{"SELECT Name FROM dbo.Customers QUALIFY Id = 1 wh|", "WHERE", true},
		{"SELECT Name FROM dbo.Customers GROUP BY Name a|", "ALL", true},
		{"SELECT Name FROM dbo.Customers ord| QUALIFY Id = 1", "ORDER BY", true},
		{"SELECT Name FROM dbo.Customers fo| WHERE Id = 1", "FOR JSON", false},
		{"SELECT Name FROM dbo.Customers FOR JSON PATH ord|", "ORDER BY", false},
		{"SELECT Name FROM dbo.Customers fo| FOR JSON PATH", "FOR JSON", false},
		{"SELECT Name FROM dbo.Customers ORDER BY Name a| ASC", "ASC", false},
		{"SELECT Name FROM dbo.Customers WHERE Id = co|", "COUNT", false},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if tt.fabric {
				qp.conn.Server = fabricConn(t).Server
			}
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if containsLabel(items, tt.absent) {
				t.Fatalf("items %v unexpectedly contain %q", labels(items), tt.absent)
			}
		})
	}
}

func TestSQLFunctionCompletionInsertsCallAtCursor(t *testing.T) {
	for _, tt := range []struct{ before, typed, after, want string }{
		{"SELECT ", "cou", "", "SELECT COUNT(|)"},
		{"SELECT ", "av", "", "SELECT AVG(|)"},
		{"SELECT ", "av", ", AVG(Id) FROM dbo.Customers", "SELECT AVG(|), AVG(Id) FROM dbo.Customers"},
		{"SELECT ", "subs", "", "SELECT SUBSTRING(|, , )"},
		{"SELECT ", "ii", "", "SELECT IIF(|, , )"},
		{"SELECT ", "tri", "", "SELECT TRIM(| FROM )"},
		{"SELECT ", "trim", "(Name)", "SELECT TRIM(|Name)"},
		{"SELECT ", "ab", "", "SELECT ABS(|)"},
		{"SELECT ", "cou", "(Id)", "SELECT COUNT(|Id)"},
		{"SELECT ", "cou", " /* keep */ (Id)", "SELECT COUNT /* keep */ (|Id)"},
		{"SELECT ", "cou", "\n(Id)", "SELECT COUNT\n(|Id)"},
		{"SELECT * FROM ", "openj", "", "SELECT * FROM OPENJSON(|)"},
		{"SELECT * FROM dbo.Customers c CROSS APPLY ", "string_s", "", "SELECT * FROM dbo.Customers c CROSS APPLY STRING_SPLIT(|, )"},
		{"SELECT Name FROM dbo.Customers GROUP BY ", "gro", " SETS(Name)", "SELECT Name FROM dbo.Customers GROUP BY GROUPING SETS(|Name)"},
	} {
		for _, accept := range []struct {
			name string
			key  tcell.Key
		}{{"Tab", tcell.KeyTab}, {"Enter", tcell.KeyEnter}} {
			t.Run(tt.want+"/"+accept.name, func(t *testing.T) {
				qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
				qp.editor.SetText(tt.before + tt.after)
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
				for range []rune(tt.after) {
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
				}
				for _, r := range tt.typed {
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
				}
				if !qp.editor.OverlayActive() {
					t.Fatal("function popup did not open")
				}
				qp.editor.HandleKey(tcell.NewEventKey(accept.key, "", tcell.ModNone))
				if got, want := qp.editor.Text(), strings.Replace(tt.want, "|", "", 1); got != want {
					t.Fatalf("Text() = %q, want %q", got, want)
				}
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone))
				if got, want := qp.editor.Text(), strings.Replace(tt.want, "|", "x", 1); got != want {
					t.Fatalf("typing at cursor produced %q, want %q", got, want)
				}
			})
		}
	}
}

func TestSQLFunctionCompletionLabelsAndContexts(t *testing.T) {
	for _, tt := range []struct{ sql, want, absent string }{
		{"SELECT co|", "COUNT", "COUNT("},
		{"SELECT ab|", "ABS", "ABS()"},
		{"SELECT sub|", "SUBSTRING", "SUBSTRING("},
		{"SELECT * FROM openr|", "OPENROWSET", "OPENROWSET("},
		{"SELECT * FROM dbo.Customers JOIN openj|", "OPENJSON", "OPENJSON()"},
		{"SELECT openj|", "", "OPENJSON"},
		{"UPDATE openj|", "", "OPENJSON"},
		{"SELECT c.ab| FROM dbo.Customers c", "", "ABS"},
		{"SELECT * FROM dbo.openj|", "", "OPENJSON"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if tt.want != "" && !containsLabel(items, tt.want) {
				t.Errorf("items %v missing %q", labels(items), tt.want)
			}
			if containsLabel(items, tt.absent) {
				t.Errorf("items %v unexpectedly contain %q", labels(items), tt.absent)
			}
		})
	}
}

func TestSQLCompletionPrefixColumnPrecedesPartialReference(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT id| FROM dbo.Customers xId")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if got := labels(items); len(got) < 2 || got[0] != "Id" || got[len(got)-1] != "xId" {
		t.Fatalf("matching order = %v, want Id first and partial reference xId last", got)
	}
}

func TestSQLCompletionOnlyKeywordsAfterSource(t *testing.T) {
	for _, tt := range []struct {
		sql    string
		fabric bool
		want   []string
	}{
		{"CREATE |", false, []string{"TABLE", "VIEW", "PROCEDURE", "FUNCTION", "INDEX"}},
		{"ALTER |", false, []string{"TABLE", "VIEW", "PROCEDURE", "FUNCTION", "INDEX"}},
		{"CREATE OR ALTER |", false, []string{"VIEW", "PROCEDURE", "FUNCTION", "(security predicate)", "TRIGGER"}},
		{"CREATE /* keep */ |", false, []string{"TABLE", "VIEW"}},
		{"SELECT 1;\nALTER |", false, []string{"TABLE", "VIEW"}},
		{"CREATE |", true, []string{"TABLE", "VIEW", "PROCEDURE", "FUNCTION", "SCHEMA"}},
		{"ALTER |", true, []string{"TABLE", "VIEW", "PROCEDURE", "FUNCTION", "SCHEMA"}},
		{"UPDATE dbo.Customers |", false, []string{"SET"}},
		{"UPDATE TOP (10) dbo.Customers |", false, []string{"SET"}},
		{"UPDATE c | FROM dbo.Customers c", false, []string{"SET"}},
		{"UPDATE dbo.Customers se| SET Name = 'x'", false, nil},
		{"SELECT * FROM dbo.Customers t |", false, []string{"JOIN", "WHERE", "GROUP BY"}},
		{"FROM dbo.Customers t |", true, []string{"JOIN", "WHERE", "GROUP BY", "SELECT"}},
		{"CREATE VIEW test\nAS |", true, []string{"SELECT", "WITH", "FROM"}},
		{"CREATE VIEW test\nAS FR|", true, []string{"FROM"}},
		{"CREATE VIEW test AS FROM dbo.Customers c |", true, []string{"WHERE", "SELECT"}},
		{"SELECT * FROM dbo.Customers |", false, []string{"JOIN", "WHERE", "GROUP BY"}},
		{"SELECT * FROM dbo.Customers AS t |", false, []string{"JOIN", "WHERE", "GROUP BY"}},
		{"SELECT * FROM dbo.Customers [t] |", false, []string{"JOIN", "WHERE", "GROUP BY"}},
		{"SELECT * FROM (SELECT Id FROM dbo.Customers) t |", false, []string{"JOIN", "WHERE", "GROUP BY"}},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o |", false, []string{"ON"}},
		{"SELECT * FROM dbo.Customers t cus|", false, nil},
		{"SELECT * FROM dbo.Customers t wh|", false, []string{"WHERE"}},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if tt.fabric {
				qp.conn.Server = fabricConn(t).Server
			}
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			for _, item := range items {
				if item.Detail != "keyword" {
					t.Fatalf("unexpected identifier %q after completed source", item.Label)
				}
			}
			for _, want := range tt.want {
				if !containsLabel(items, want) {
					t.Errorf("items %v missing %q", labels(items), want)
				}
			}
		})
	}
}

func TestSQLCompletionGroupByAllFirst(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.conn.Server = fabricConn(t).Server
	lines, row, col := linesAndCursor(t, "SELECT Name FROM dbo.Customers GROUP BY |")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if len(items) == 0 || items[0].Label != "ALL" {
		t.Fatalf("items %v do not start with ALL", labels(items))
	}
}

func TestSQLStatementStartChoicesFollowTheEngine(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		for _, tt := range []struct{ sql, both, sqlOnly, fabricOnly string }{
			{"bu|", "BULK INSERT", "", ""},
			{"co|", "COMMIT", "", "COPY INTO"},
			{"op|", "", "OPEN", ""},
			{"sa|", "", "SAVE", ""},
			{"en|", "", "ENABLE", ""},
		} {
			t.Run(fmt.Sprintf("%s/fabric=%v", tt.sql, fabric), func(t *testing.T) {
				qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
				if fabric {
					qp.conn.Server = fabricConn(t).Server
				}
				lines, row, col := linesAndCursor(t, tt.sql)
				items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				present, absent := tt.sqlOnly, tt.fabricOnly
				if fabric {
					present, absent = absent, present
				}
				for _, want := range []string{tt.both, present} {
					if want != "" && !containsLabel(items, want) {
						t.Fatalf("missing %q in %v", want, labels(items))
					}
				}
				if absent != "" && containsLabel(items, absent) {
					t.Fatalf("unexpected %q in %v", absent, labels(items))
				}
			})
		}
	}
}

func TestSQLBulkLoadStatementsCompleteWhole(t *testing.T) {
	for _, tt := range []struct {
		sql, label, text, caretBefore string
		fabric                        bool
	}{
		{"co|", "COPY INTO", "COPY INTO  FROM '' WITH ( )", " FROM '' WITH ( )", true},
		{"bu|", "BULK INSERT", "BULK INSERT  FROM ''", " FROM ''", false},
		{"bu|", "BULK INSERT", "BULK INSERT  FROM ''", " FROM ''", true},
	} {
		t.Run(fmt.Sprintf("%s/fabric=%v", tt.label, tt.fabric), func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if tt.fabric {
				qp.conn.Server = fabricConn(t).Server
			}
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			for _, item := range items {
				if item.Label == tt.label {
					if item.Text != tt.text || item.CursorOffset != -len(tt.caretBefore) {
						t.Fatalf("%s = %q caret %d, want %q caret %d", tt.label, item.Text, item.CursorOffset, tt.text, -len(tt.caretBefore))
					}
					return
				}
			}
			t.Fatalf("missing %q in %v", tt.label, labels(items))
		})
	}
}

// HAVING keeps the generic expression order: the names in scope and the
// scalar functions lead its aggregates.
func TestSQLCompletionHavingScalarsBeforeAggregates(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		for _, sql := range []string{
			"SELECT Name FROM dbo.Customers c GROUP BY Name HAVING |",
			"SELECT Name FROM dbo.Customers c GROUP BY Name HAVING COUNT(*) > 1 AND |",
			"SELECT Name FROM dbo.Customers c GROUP BY Name HAVING (|)",
		} {
			name := sql
			if fabric {
				name += "/Fabric"
			}
			t.Run(name, func(t *testing.T) {
				qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
				if fabric {
					qp.conn.Server = fabricConn(t).Server
				}
				lines, row, col := linesAndCursor(t, sql)
				items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				avg, name, scalar, ref, anyValue := -1, -1, -1, -1, -1
				for i, item := range items {
					switch item.Label {
					case "AVG":
						avg = i
					case "Name":
						name = i
					case "ABS":
						scalar = i
					case "c":
						ref = i
					case "ANY_VALUE":
						anyValue = i
					}
				}
				if avg < 0 || name < 0 || scalar < 0 || ref < 0 || ref >= name || name >= scalar || scalar >= avg {
					t.Fatalf("want references, columns, scalar functions, then AVG: %v", labels(items))
				}
				if fabric && (anyValue <= scalar) || !fabric && anyValue >= 0 {
					t.Fatalf("unexpected ANY_VALUE ordering/availability: %v", labels(items))
				}
			})
		}
	}
}

func TestSQLCompletionQualifyWindowsAfterScalars(t *testing.T) {
	for _, sql := range []string{
		"SELECT Name FROM dbo.Customers c QUALIFY |",
		"SELECT Name FROM dbo.Customers c QUALIFY Id = 1 AND |",
		"SELECT Name FROM dbo.Customers c QUALIFY (|)",
		"SELECT Name FROM dbo.Customers c QUALIFY COALESCE(|, 0) = 1",
		"FROM dbo.Customers c SELECT Name QUALIFY |",
	} {
		t.Run(sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			qp.conn.Server = fabricConn(t).Server
			sysKey := sysCompletionInventoryKey(qp.conn.Opts)
			qp.app.completion.sysInventories[sysKey] = newCompletionInventory(sysCatalogFixture())
			lines, row, col := linesAndCursor(t, sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			positions := map[string]int{}
			for i, item := range items {
				positions[item.Label] = i
			}
			for _, pair := range [][2]string{
				{"Name", "AVG"},
				{"Name", "ROW_NUMBER"},
				{"ABS", "ROW_NUMBER"},
				{"ABS", "AVG"},
				{"ROW_NUMBER", "dbo"},
				{"dbo", "sys"},
			} {
				before, beforeOK := positions[pair[0]]
				after, afterOK := positions[pair[1]]
				if !beforeOK || !afterOK || before >= after {
					t.Fatalf("%s must precede %s: %v", pair[0], pair[1], labels(items))
				}
			}
		})
	}
}

func TestSQLCompletionQualifyContextIsolation(t *testing.T) {
	for _, tt := range []struct {
		sql                     string
		fabric, window, schemas bool
	}{
		{"SELECT | FROM dbo.Customers", true, true, true},
		{"SELECT * FROM dbo.Customers ORDER BY |", true, true, true},
		{"SELECT Name FROM dbo.Customers GROUP BY Name HAVING |", true, false, true},
		{"SELECT * FROM dbo.Customers WHERE |", true, false, true},
		{"SELECT * FROM dbo.Customers WHERE |", false, false, true},
		{"SELECT Name FROM dbo.Customers QUALIFY |", false, false, false},
		{"SELECT Name FROM dbo.Customers QUALIFY AVG(|) OVER () = 1", true, false, true},
		{"SELECT Name FROM dbo.Customers QUALIFY (SELECT | FROM dbo.Orders) = 1", true, true, true},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if tt.fabric {
				qp.conn.Server = fabricConn(t).Server
			}
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			scalar, window := -1, -1
			schemas := false
			for i, item := range items {
				if item.Detail == "schema" {
					schemas = true
				}
				switch item.Label {
				case "ABS":
					scalar = i
				case "ROW_NUMBER":
					window = i
				}
			}
			if schemas != tt.schemas {
				t.Fatalf("schema availability = %v, want %v", schemas, tt.schemas)
			}
			if tt.fabric && scalar < 0 || (window >= 0) != tt.window || tt.window && window < scalar {
				t.Fatalf("unexpected function availability/order: %v", labels(items))
			}
		})
	}
}

func TestSQLCompletionQualifyPrefixBeforePartialColumns(t *testing.T) {
	objects := testCustomersOrders()
	objects[0].Columns = append(objects[0].Columns, gosmo.CatalogColumn{Name: "xRANK", DataType: "int"})
	qp := newTestQueryPanelWithInventory(t, "testdb", objects)
	qp.conn.Server = fabricConn(t).Server
	lines, row, col := linesAndCursor(t, "SELECT Name FROM dbo.Customers QUALIFY r|")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	window, column := -1, -1
	for i, item := range items {
		switch item.Label {
		case "RANK":
			window = i
		case "xRANK":
			column = i
			if !item.Partial {
				t.Fatal("xRANK must remain a partial match")
			}
		}
	}
	if window < 0 || column <= window {
		t.Fatalf("prefix window match must precede partial column: %v", labels(items))
	}
}

func TestSQLCompletionQualifyWindowPopupAcceptance(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.conn.Server = fabricConn(t).Server
	qp.editor.SetText("SELECT Name FROM dbo.Customers QUALIFY ")
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
	for _, r := range "any_" {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	if !qp.editor.OverlayActive() {
		t.Fatal("QUALIFY completion popup did not open")
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	if got, want := qp.editor.Text(), "SELECT Name FROM dbo.Customers QUALIFY ANY_VALUE() OVER ()"; got != want {
		t.Fatalf("accepted text = %q, want %q", got, want)
	}
}

// A schema is only a name's start: committed, it brings its '.' and the
// popup reopens on the schema's objects; a '.' already after the caret is
// replaced, not doubled.
func TestSQLCompletionSchemaCommitsQualifier(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.editor.SetText("SELECT * FROM ")
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
	for _, r := range "sales" {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	if got, want := qp.editor.Text(), "SELECT * FROM sales."; got != want {
		t.Fatalf("accepted text = %q, want %q", got, want)
	}
	if !qp.editor.OverlayActive() {
		t.Fatal("popup did not reopen after the schema")
	}
	lines, row, col := linesAndCursor(t, "SELECT * FROM |.Region")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	i := slices.IndexFunc(items, func(it editor.CompletionItem) bool { return it.Label == "sales" })
	if i < 0 || items[i].Text != "sales." || items[i].ReplaceAfter != 1 || !items[i].Reopen {
		t.Fatalf("sales item = %+v, want Text \"sales.\", ReplaceAfter 1, Reopen", items)
	}
	// Before "..", the default schema's empty part: reopened there, the popup
	// would offer schemas for the part already left empty.
	lines, row, col = linesAndCursor(t, "SELECT * FROM |..Customers")
	items, _ = qp.sqlCompletionCandidates(completionReq(lines, row, col))
	i = slices.IndexFunc(items, func(it editor.CompletionItem) bool { return it.Label == "testdb" })
	if i < 0 || items[i].Text != "testdb." || items[i].ReplaceAfter != 1 || items[i].Reopen {
		t.Fatalf("testdb item = %+v, want Text \"testdb.\", ReplaceAfter 1, no Reopen", items)
	}
}

// In an expression a table reference only starts a column's name: committed,
// it brings its '.' and the popup reopens on its columns. A DELETE's or
// UPDATE's target alias names the table itself and stays bare.
func TestSQLCompletionTableReferenceCommitsQualifier(t *testing.T) {
	for _, tt := range []struct{ sql, typed, want string }{
		{"SELECT * FROM dbo.Orders WHERE ", "Order", "SELECT * FROM dbo.Orders WHERE Orders."},
		{"SELECT * FROM dbo.Customers cust ORDER BY ", "cus", "SELECT * FROM dbo.Customers cust ORDER BY cust."},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			qp.editor.SetText(tt.sql)
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
			for _, r := range tt.typed {
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
			}
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
			if got := qp.editor.Text(); got != tt.want {
				t.Fatalf("accepted text = %q, want %q", got, tt.want)
			}
			if !qp.editor.OverlayActive() {
				t.Fatal("popup did not reopen on the columns")
			}
		})
	}
	for _, sql := range []string{"DELETE | FROM dbo.Customers cust", "UPDATE | SET Name = 'x' FROM dbo.Customers cust"} {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		lines, row, col := linesAndCursor(t, strings.Replace(sql, "|", "cus|", 1))
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		for _, it := range items {
			if it.Label == "cust" && (it.Text != "cust" || it.Reopen) {
				t.Errorf("%q: cust item = %+v, want bare", sql, it)
			}
		}
	}
	// A name typed in full is soft for its qualifier too: Enter breaks the
	// line, as for the same-named column, rather than adding the '.'.
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	for _, sql := range []string{"SELECT * FROM dbo.Orders WHERE Orders|", "SELECT * FROM dbo.Customers cust ORDER BY cust|"} {
		lines, row, col := linesAndCursor(t, sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		for _, it := range items {
			if it.Detail == "table reference" && !it.Soft {
				t.Errorf("%q: %+v is not Soft", sql, it)
			}
		}
	}
}

// A database a statement names whole takes no '.': committed, it stays bare.
func TestSQLCompletionWholeDatabaseNameHasNoDot(t *testing.T) {
	for _, sql := range []string{"USE ", "ALTER DATABASE ", "ALTER AUTHORIZATION ON DATABASE::",
		"BACKUP DATABASE ", "BACKUP LOG ", "RESTORE DATABASE ", "DBCC CHECKDB (",
		"ALTER LOGIN l WITH DEFAULT_DATABASE = ", "CREATE LOGIN l WITH PASSWORD = 'x', DEFAULT_DATABASE = ",
		"CREATE LOGIN l FROM WINDOWS WITH DEFAULT_DATABASE = ", "CREATE LOGIN l FROM EXTERNAL PROVIDER WITH DEFAULT_DATABASE = ",
		"DBCC CLONEDATABASE (", "RESTORE DATABASE x FROM DATABASE_SNAPSHOT = ",
		// After an earlier statement of the batch, without a ';'.
		"USE master\nRESTORE DATABASE ", "PRINT 1\nUSE ", "USE testdb\nDBCC CHECKDB (",
		"DBCC CHECKDB (testdb)\nBACKUP DATABASE "} {
		t.Run(sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			qp.editor.SetText(sql)
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
			for _, r := range "testd" {
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
			}
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
			if got, want := strings.TrimRight(qp.editor.Text(), " "), sql+"testdb"; got != want {
				t.Fatalf("accepted text = %q, want %q", got, want)
			}
		})
	}
	// CHECKDB's second argument is no database, let alone a qualifier.
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "DBCC CHECKDB (testdb, |")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if slices.ContainsFunc(items, func(it editor.CompletionItem) bool { return it.Reopen }) {
		t.Errorf("DBCC CHECKDB (testdb, |: items = %q, want no qualifier", labels(items))
	}
	// A USE or a DEFAULT_DATABASE elsewhere is no database position.
	for sql, want := range map[string]string{
		"SELECT AI_GENERATE_EMBEDDINGS(Name USE |":      "MODEL",
		"UPDATE dbo.Customers SET DEFAULT_DATABASE = |": "Email",
	} {
		lines, row, col := linesAndCursor(t, sql)
		if items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col)); !containsLabel(items, want) {
			t.Errorf("%s: items = %q, want %s", sql, labels(items), want)
		}
	}
}

func TestSQLCompletionWindowVersion(t *testing.T) {
	for _, version := range []string{"15.0.2000.5", "16.0.1000.6"} {
		t.Run(version, func(t *testing.T) {
			sc, _ := newGConnAtVersion(t, version)
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			qp.conn.Server = sc.Server
			lines, row, col := linesAndCursor(t, "SELECT Name FROM dbo.Customers WHERE Id > 0 win|")
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if got, want := containsLabel(items, "WINDOW"), strings.HasPrefix(version, "16."); got != want {
				t.Fatalf("WINDOW present=%v, want %v in %v", got, want, labels(items))
			}
		})
	}
}

func TestSQLCompletionCrossJoinContinuations(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		for _, sql := range []string{
			"SELECT * FROM dbo.Customers c CROSS JOIN dbo.Orders o |",
			"SELECT * FROM dbo.Customers c CROSS /* join kind */ JOIN dbo.Orders AS o |",
			"SELECT * FROM dbo.Customers c CROSS JOIN (SELECT Id FROM dbo.Orders) o |",
			"SELECT * FROM dbo.Customers c CROSS JOIN OPENJSON('[]') j |",
		} {
			t.Run(sql, func(t *testing.T) {
				qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
				if fabric {
					qp.conn.Server = fabricConn(t).Server
				}
				lines, row, col := linesAndCursor(t, sql)
				items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				for _, want := range []string{"WHERE", "JOIN", "GROUP BY", "ORDER BY"} {
					if !containsLabel(items, want) {
						t.Errorf("items %v missing %q", labels(items), want)
					}
				}
				for _, item := range items {
					if item.Detail != "keyword" || item.Label == "ON" {
						t.Errorf("invalid CROSS JOIN continuation: %+v", item)
					}
				}
			})
		}
	}
}

func TestSQLCompletionAcceptsKeywordAfterSourceAlias(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.editor.SetText("SELECT * FROM dbo.Customers t ")
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl))
	if !qp.editor.OverlayActive() {
		t.Fatal("Ctrl+Space did not open source clause suggestions")
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	if got, want := qp.editor.Text(), "SELECT * FROM dbo.Customers t WHERE "; got != want {
		t.Fatalf("Text() = %q, want %q", got, want)
	}
}

// A query's own keywords lead, then everything else it takes; chaining it to
// another (set operators), then ending it (a new statement's leaders), last.
func TestSQLCompletionKeywordOrder(t *testing.T) {
	setOperator := func(label string) bool {
		return label == "UNION" || label == "UNION ALL" || label == "EXCEPT" || label == "INTERSECT"
	}
	for _, tt := range []struct {
		sql, want string
		fabric    bool
		order     []string // in this order, among the rest
	}{
		{sql: "SELECT | FROM dbo.Customers c", want: "TOP"},
		{sql: "SELECT * FROM dbo.Customers c WHERE Id = 1 |", want: "AND"},
		{sql: "SELECT * FROM dbo.Customers c ORDER BY Name |", want: "ASC"},
		{sql: "SELECT * FROM dbo.Customers c ORDER BY Name des|", want: "DESC"},
		{sql: "FROM dbo.Customers c\nSELECT TOP 10 * EXCLUDE(Id)\n\tRENAME(Name AS N)\n\tre|", want: "REPLACE", fabric: true,
			order: []string{"REPLACE", "RENAME", "RETURN", "REVERT"}},
		{sql: "FROM dbo.Customers c\nSELECT TOP 10 * EXCLUDE(Id)\n\tRENAME(Name AS N)\n\te|", want: "EXCLUDE", fabric: true,
			order: []string{"EXCLUDE", "EXCEPT", "EXEC"}},
		{sql: "SELECT Id, SUM(Total)\no| FROM dbo.Orders", want: "OVER", order: []string{"OVER", "OPEN"}},
		{sql: "SELECT TOP 10 SUM(Total) | FROM dbo.Orders", want: "OVER", order: []string{"OVER", "AS"}},
		{sql: "SELECT STRING_AGG(Name, ',') | FROM dbo.Customers", want: "WITHIN GROUP", order: []string{"WITHIN GROUP", "AS"}},
		{sql: "SELECT PERCENTILE_CONT(0.5) |", want: "WITHIN GROUP", order: []string{"WITHIN GROUP"}},
		{sql: "SELECT * FROM dbo.Orders o WHERE Total > 1\nus|", want: "USE", order: []string{"USE"}},
		{sql: "SELECT (SELECT | FROM dbo.Orders o) FROM dbo.Customers c", want: "TOP", order: []string{"o", "Total", "c", "ABS"}},
		{sql: "|", want: "SELECT", fabric: true, order: []string{"SELECT", "FROM", "WITH", "INSERT", "EXEC", "CREATE", "COPY INTO"}},
		{sql: "|", want: "SELECT", order: []string{"SELECT", "WITH", "INSERT", "EXEC", "CREATE", "BULK INSERT", "BACKUP"}},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if tt.fabric {
				qp.conn.Server = fabricConn(t).Server
			}
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if !containsLabel(items, tt.want) {
				t.Fatalf("items %v missing keyword %q", labels(items), tt.want)
			}
			tier := func(item editor.CompletionItem) int {
				switch {
				case item.Detail != "keyword":
					return 1
				case setOperator(item.Label):
					return 2
				case slices.Contains(statementKeywordChoices(tt.fabric), item.Label):
					return 3
				}
				return 0
			}
			last := 0
			for _, item := range items {
				if item.Partial {
					break
				}
				if tier(item) < last {
					t.Fatalf("%q out of order in %v", item.Label, labels(items))
				}
				last = tier(item)
			}
			at := -1
			for _, label := range tt.order {
				i := slices.IndexFunc(items, func(item editor.CompletionItem) bool { return item.Label == label })
				if i <= at {
					t.Fatalf("%q not after %v in %v", label, tt.order, labels(items))
				}
				at = i
			}
		})
	}
}

func TestSQLCompletionContextOrdering(t *testing.T) {
	for _, sql := range []string{"SELECT * FROM |", "SELECT * FROM dbo.Customers JOIN |", "SELECT * FROM dbo.Customers t, |"} {
		t.Run(sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "aaa_db", testCustomersOrders())
			lines, row, col := linesAndCursor(t, sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			want := "dbo,sales,dbo.Customers,dbo.Orders,dbo.vActiveCustomers,sales.Region,AI_GENERATE_CHUNKS,GENERATE_SERIES,OPENJSON,OPENROWSET,REGEXP_MATCHES,REGEXP_SPLIT_TO_TABLE,STRING_SPLIT,VALUES,VECTOR_SEARCH,aaa_db"
			if got := strings.Join(labels(items), ","); got != want {
				t.Fatalf("source ordering = %q, want %q", got, want)
			}
		})
	}
	t.Run("APPLY", func(t *testing.T) {
		qp := newTestQueryPanelWithInventory(t, "aaa_db", testCustomersOrders())
		lines, row, col := linesAndCursor(t, "SELECT * FROM dbo.Customers c CROSS APPLY |")
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		want := "AI_GENERATE_CHUNKS,GENERATE_SERIES,OPENJSON,OPENROWSET,REGEXP_MATCHES,REGEXP_SPLIT_TO_TABLE,STRING_SPLIT,VALUES,VECTOR_SEARCH,dbo,sales,aaa_db"
		if got := strings.Join(labels(items), ","); got != want {
			t.Fatalf("APPLY ordering = %q, want %q", got, want)
		}
	})
	for _, sql := range []string{
		"SELECT | FROM dbo.Customers z JOIN dbo.Orders a ON z.Id = a.CustomerId",
		"SELECT * FROM dbo.Customers z JOIN dbo.Orders a ON z.Id = a.CustomerId WHERE |",
		"SELECT * FROM dbo.Customers z JOIN dbo.Orders a ON z.Id = a.CustomerId ORDER BY |",
	} {
		t.Run(sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			for len(items) > 0 && items[0].Detail == "keyword" {
				items = items[1:]
			}
			want := "a,z,CustomerId,Email,Id,Name,Total"
			if got := strings.Join(labels(items), ","); got != want && !strings.HasPrefix(got, want+",") {
				t.Fatalf("expression ordering = %q, want references then columns %q", got, want)
			}
		})
	}
}

func TestSQLKeywordCompletionKeepsFullyTypedKeywords(t *testing.T) {
	for _, sql := range []string{
		"SELECT",
		"SELECT * FROM",
		"SELECT * FROM dbo.Customers WHERE",
		"SELECT * FROM dbo.Customers WHERE Id = 1 OR",
		"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON",
	} {
		t.Run(sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			split := strings.LastIndex(sql, " ") + 1
			qp.editor.SetText(sql[:split])
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
			for _, r := range sql[split:] {
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
			}
			if !qp.editor.OverlayActive() {
				t.Fatal("popup closed after typing the full keyword")
			}
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
			if got, want := qp.editor.Text(), sql+" "; got != want {
				t.Fatalf("Enter produced %q, want %q", got, want)
			}
		})
	}
}

func TestSQLKeywordCompletionAllowsTypingPastFullKeyword(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.editor.SetText("SELECT * FROM dbo.Customers c JOIN dbo.Orders o ")
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
	for _, r := range "on" {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	if !qp.editor.OverlayActive() {
		t.Fatal("ON suggestion disappeared")
	}
	for _, r := range "ward" {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	if got, want := qp.editor.Text(), "SELECT * FROM dbo.Customers c JOIN dbo.Orders o onward"; got != want {
		t.Fatalf("continued typing produced %q, want %q", got, want)
	}
	if qp.editor.OverlayActive() {
		t.Fatal("ON suggestion remained for a nonmatching word")
	}
}

func TestSQLKeywordCompletionGroupByOptions(t *testing.T) {
	for _, tt := range []struct {
		sql, label string
		fabric     bool
		absent     bool
	}{
		{"SELECT Name FROM dbo.Customers GROUP BY Name |", "WITH ROLLUP", false, true},
		{"SELECT Name FROM dbo.Customers GROUP BY Name |", "WITH CUBE", false, true},
		{"SELECT Name FROM dbo.Customers GROUP BY |", "ROLLUP", false, false},
		{"SELECT Name FROM dbo.Customers GROUP BY |", "ROLLUP", true, false},
		{"SELECT Name FROM dbo.Customers GROUP BY |", "CUBE", false, false},
		{"SELECT Name FROM dbo.Customers GROUP BY |", "CUBE", true, false},
		{"SELECT Name FROM dbo.Customers GROUP BY Name, |", "GROUPING SETS", false, false},
		{"SELECT Name FROM dbo.Customers GROUP BY Name, |", "GROUPING SETS", true, false},
		{"SELECT Name FROM dbo.Customers GROUP BY |", "ALL", true, false},
		{"SELECT Name FROM dbo.Customers GROUP BY |", "ALL", false, true},
		{"SELECT Name FROM dbo.Customers GROUP BY Name |", "WITH ROLLUP", true, true},
	} {
		t.Run(tt.sql+"/"+tt.label, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if tt.fabric {
				qp.conn.Server = fabricConn(t).Server
			}
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if containsLabel(items, tt.label) == tt.absent {
				t.Fatalf("items %v: want %q present = %v", labels(items), tt.label, !tt.absent)
			}
		})
	}
}

func TestSQLKeywordCompletionDDLAndExecuteStarters(t *testing.T) {
	for _, sql := range []string{"|", "SELECT 1;\n|", "SELECT 1\nGO\n|"} {
		t.Run(sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			for _, label := range []string{"CREATE", "ALTER", "DROP", "TRUNCATE", "EXEC", "EXECUTE"} {
				if !containsLabel(items, label) {
					t.Errorf("items %v missing starter %q", labels(items), label)
				}
			}
			for _, item := range items {
				if item.Detail != "keyword" && item.Detail != "stored procedure" {
					t.Errorf("unexpected statement-start suggestion %q (%s)", item.Label, item.Detail)
				}
			}
		})
	}
}

func TestSQLCompletionStoredProceduresAtStatementStart(t *testing.T) {
	for _, tt := range []struct{ sql, label, text string }{
		{"|", "dbo.GetCustomers", "dbo.GetCustomers"},
		{"get|", "dbo.GetCustomers", "dbo.GetCustomers"},
		{"-- batch comment\nget|", "dbo.GetCustomers", "dbo.GetCustomers"},
		{"SELECT 1;\nGO\nget|", "dbo.GetCustomers", "dbo.GetCustomers"},
		{"dbo.|", "dbo.GetCustomers", "GetCustomers"},
		{"EXEC |", "dbo.GetCustomers", "dbo.GetCustomers"},
		{"EXECUTE dbo.get|", "dbo.GetCustomers", "GetCustomers"},
		{"EXEC @rc = dbo.get|", "dbo.GetCustomers", "GetCustomers"},
		{"EXECUTE @rc = get|", "dbo.GetCustomers", "dbo.GetCustomers"},
		{"DECLARE @rc INT; EXEC @rc = dbo.get|", "dbo.GetCustomers", "GetCustomers"},
		{"DECLARE @rc INT; EXEC @rc /* status */ = dbo.get|", "dbo.GetCustomers", "GetCustomers"},
		{"SELECT 1;\nEXEC get|", "dbo.GetCustomers", "dbo.GetCustomers"},
		{"SELECT 1;\nEXECUTE dbo.get|", "dbo.GetCustomers", "GetCustomers"},
		{"|", "odd schema.Get Customers", "[odd schema].[Get Customers]"},
	} {
		t.Run(tt.sql+"/"+tt.label, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			inv := qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, qp.database)]
			inv.procedures = []*gosmo.StoredProcedure{
				{Schema: "dbo", Name: "GetCustomers"},
				{Schema: "odd schema", Name: "Get Customers"},
			}
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			found := false
			for _, item := range items {
				if item.Detail != "keyword" && item.Detail != "stored procedure" {
					if item.Detail != "schema" {
						t.Errorf("unexpected suggestion %q (%s)", item.Label, item.Detail)
					}
				}
				if item.Label == tt.label {
					found = true
					if item.Text != tt.text {
						t.Errorf("insert = %q, want %q", item.Text, tt.text)
					}
				}
			}
			if !found {
				t.Fatalf("items %v missing procedure %q", labels(items), tt.label)
			}
		})
	}
}

func TestSQLCompletionSystemAndUserProcedureOrder(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	inv := qp.currentInventory()
	inv.procedures = []*gosmo.StoredProcedure{{Schema: "dbo", Name: "sp_AppReport"}}
	inv.systemProcedures = []*gosmo.StoredProcedure{
		{Schema: "sys", Name: "sp_help"},
		{Schema: "sys", Name: "not_a_public_sp"},
	}
	for _, sql := range []string{"|", "sp_|", "EXEC |", "EXECUTE |", "EXEC @rc = sp_|"} {
		lines, row, col := linesAndCursor(t, sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		names := labels(items)
		system, user := slices.Index(names, "sys.sp_help"), slices.Index(names, "dbo.sp_AppReport")
		if system < 0 || user <= system || slices.Contains(names, "sys.not_a_public_sp") {
			t.Errorf("%s: expected system sp_ before user procedure, got %v", sql, names)
		}
		if (sql == "EXEC |" || sql == "EXECUTE |") && !slices.Contains(names, "dbo") {
			t.Errorf("%s: schema missing from %v", sql, names)
		}
	}
	lines, row, col := linesAndCursor(t, "EXEC sys.sp_he|")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if len(items) != 1 || items[0].Text != "sp_help" {
		t.Errorf("qualified procedure completion: got %v", items)
	}
}

func TestSQLCompletionKnownSystemProceduresWhileLoading(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.conn, qp.database = addTestConn(a, "testserver"), "testdb"
	a.completion.inventories = map[string]*completionInventory{completionInventoryKey(qp.conn.Opts, qp.database): {loading: true}}
	for sql, want := range map[string][]string{
		"EXEC sp_helpt|":     {"sys.sp_helptext", "sys.sp_helptrigger", loadingCompletionItem.Label},
		"EXEC sys.sp_helpt|": {"sys.sp_helptext", "sys.sp_helptrigger", loadingCompletionItem.Label},
		"SELECT * FROM |":    nil,
	} {
		lines, row, col := linesAndCursor(t, sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		if want != nil && !slices.Equal(labels(items), want) {
			t.Errorf("%s: got %v, want %v", sql, labels(items), want)
		}
		if want == nil && slices.ContainsFunc(labels(items), func(s string) bool { return strings.HasPrefix(s, "sys.sp_") }) {
			t.Errorf("%s: system procedures offered outside a call: %v", sql, labels(items))
		}
	}
}

func TestSQLCompletionStoredProceduresRequireExecuteAfterStatement(t *testing.T) {
	for _, sql := range []string{
		"SELECT 1;\n|",
		"SELECT 1;\nget|",
		"SELECT 1;\ndbo.get|",
		"SELECT 1;\ndbo.[Get|",
		"SELECT 1;\n-- GO\nget|",
		"SELECT 'GO';\nget|",
		"SELECT 1;\n/* GO */\nget|",
		"EXEC @sql dbo.get|",
		"EXEC @rc + dbo.get|",
	} {
		t.Run(sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			inv := qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, qp.database)]
			inv.procedures = []*gosmo.StoredProcedure{{Schema: "dbo", Name: "GetCustomers"}}
			lines, row, col := linesAndCursor(t, sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			for _, item := range items {
				if item.Detail != "keyword" {
					t.Errorf("only keywords are valid before EXEC in a later statement, got %+v", item)
				}
			}
		})
	}
}

func TestSQLCompletionAcceptsProcedureInLaterBatchOrExplicitCall(t *testing.T) {
	for _, tt := range []struct{ before, want string }{
		{"SELECT 1;\nGO\n", "SELECT 1;\nGO\ndbo.GetCustomers "},
		{"SELECT 1;\nEXEC ", "SELECT 1;\nEXEC dbo.GetCustomers "},
		{"SELECT 1;\nEXECUTE dbo.", "SELECT 1;\nEXECUTE dbo.GetCustomers "},
		{"DECLARE @rc INT;\nEXEC @rc = dbo.", "DECLARE @rc INT;\nEXEC @rc = dbo.GetCustomers "},
	} {
		t.Run(tt.before, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			inv := qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, qp.database)]
			inv.procedures = []*gosmo.StoredProcedure{{Schema: "dbo", Name: "GetCustomers"}}
			qp.editor.SetText(tt.before)
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
			for _, r := range "get" {
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
			}
			if !qp.editor.OverlayActive() {
				t.Fatal("procedure popup did not open")
			}
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
			if got := qp.editor.Text(); got != tt.want {
				t.Fatalf("accepting procedure produced %q, want %q", got, tt.want)
			}
		})
	}
}

// IS [NOT] DISTINCT FROM is SQL Server 2022's, gated by its builtinDefinitions
// rows rather than by a label filter in the provider.
func TestSQLCompletionDistinctFromVersion(t *testing.T) {
	for _, version := range []string{"15.0.2000.5", "16.0.1000.6"} {
		for _, tt := range []struct{ sql, label string }{
			{"SELECT * FROM dbo.Customers WHERE Id |", "IS DISTINCT FROM"},
			{"SELECT * FROM dbo.Customers WHERE Id |", "IS NOT DISTINCT FROM"},
			{"SELECT * FROM dbo.Customers WHERE Id IS |", "DISTINCT FROM"},
			{"SELECT * FROM dbo.Customers WHERE Id IS |", "NOT DISTINCT FROM"},
			{"SELECT * FROM dbo.Customers WHERE Id IS NOT |", "DISTINCT FROM"},
		} {
			t.Run(version+"/"+tt.sql+"/"+tt.label, func(t *testing.T) {
				sc, _ := newGConnAtVersion(t, version)
				qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
				qp.conn.Server = sc.Server
				lines, row, col := linesAndCursor(t, tt.sql)
				items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				if got, want := containsLabel(items, tt.label), strings.HasPrefix(version, "16."); got != want {
					t.Fatalf("%s present=%v, want %v in %v", tt.label, got, want, labels(items))
				}
				if !containsLabel(items, "NULL") && !containsLabel(items, "IS NULL") {
					t.Fatalf("the ungated predicates are missing too: %v", labels(items))
				}
			})
		}
	}
}

// Data types offered in a column or parameter list: JSON and VECTOR from SQL
// Server 2025 (and Azure SQL), never in a Fabric Warehouse, which also lacks
// the spatial types, HIERARCHYID and SYSNAME.
func TestSQLCompletionDataTypesByVersionAndEdition(t *testing.T) {
	servers := []struct {
		name           string
		conn           func(t *testing.T) *db.ServerConn
		modern, fabric bool
	}{
		{"2022", func(t *testing.T) *db.ServerConn { sc, _ := newGConnAtVersion(t, "16.0.1000.6"); return sc }, false, false},
		{"2025", func(t *testing.T) *db.ServerConn { sc, _ := newGConnAtVersion(t, "17.0.1000.7"); return sc }, true, false},
		{"azure", func(t *testing.T) *db.ServerConn { sc, _ := newGConnOnAzure(t, 5); return sc }, true, false},
		{"fabric", fabricConn, false, true},
	}
	for _, server := range servers {
		for _, sql := range []string{
			"CREATE TABLE dbo.NewTable (Id |",
			"CREATE PROCEDURE dbo.p @a |",
			"CREATE FUNCTION dbo.f () RETURNS |",
		} {
			t.Run(server.name+"/"+sql, func(t *testing.T) {
				qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
				qp.conn.Server = server.conn(t).Server
				lines, row, col := linesAndCursor(t, sql)
				items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				if !containsLabel(items, "INT") {
					t.Fatalf("not a type list: %v", labels(items))
				}
				for _, label := range []string{"JSON", "VECTOR"} {
					if got := containsLabel(items, label); got != server.modern {
						t.Errorf("%s present=%v, want %v in %v", label, got, server.modern, labels(items))
					}
				}
				for _, label := range []string{"SYSNAME", "GEOGRAPHY", "GEOMETRY", "HIERARCHYID"} {
					if got := containsLabel(items, label); got == server.fabric {
						t.Errorf("%s present=%v, want %v in %v", label, got, !server.fabric, labels(items))
					}
				}
			})
		}
	}
}

// A type completion must not gate the same word as a keyword: FOR JSON is
// older than the JSON type and is offered in a Fabric Warehouse.
func TestSQLCompletionForJSONIsNotGatedAsTheJSONType(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		t.Run(fmt.Sprint(fabric), func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if fabric {
				qp.conn.Server = fabricConn(t).Server
			} else {
				sc, _ := newGConnAtVersion(t, "16.0.1000.6")
				qp.conn.Server = sc.Server
			}
			lines, row, col := linesAndCursor(t, "SELECT Name FROM dbo.Customers FOR |")
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if !containsLabel(items, "JSON") {
				t.Fatalf("JSON missing after FOR: %v", labels(items))
			}
		})
	}
}

// A column typed with a newly listed type gets the NULL follow-up.
func TestSQLCompletionNullAfterNewDataTypes(t *testing.T) {
	for _, typ := range []string{"sysname", "geography", "geometry", "hierarchyid", "json", "vector(3)"} {
		t.Run(typ, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, "CREATE TABLE dbo.NewTable (Name "+typ+" |")
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if !containsLabel(items, "NULL") || !containsLabel(items, "NOT NULL") {
				t.Fatalf("items %v, want NULL and NOT NULL", labels(items))
			}
		})
	}
}

// User-defined types follow the system ones in a column or parameter list,
// schema-qualified; a table type only where it is legal (a parameter, then
// READONLY), and a column typed with one gets the NULL follow-up.
func TestSQLCompletionUserDefinedTypes(t *testing.T) {
	newPanel := func(t *testing.T, fabric bool) *QueryPanel {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		if fabric {
			qp.conn.Server = fabricConn(t).Server
		}
		inv := qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, "testdb")]
		inv.catalog.Types = []gosmo.CatalogType{
			{Schema: "dbo", Name: "Phone", Kind: gosmo.CatalogAliasType},
			{Schema: "geo", Name: "Point 3", Kind: gosmo.CatalogClrType},
			{Schema: "dbo", Name: "Rows", Kind: gosmo.CatalogTableType},
		}
		return qp
	}
	for _, tt := range []struct {
		sql       string
		want, not []string
	}{
		{"CREATE TABLE dbo.T (Id INT, Home |", []string{"INT", "dbo.Phone", "geo.[Point 3]"}, []string{"dbo.Rows"}},
		{"CREATE TABLE dbo.T (Home ph|", []string{"dbo.Phone"}, []string{"INT", "geo.[Point 3]"}},
		{"CREATE TABLE dbo.T (Home dbo.p|", []string{"dbo.Phone"}, []string{"dbo.Rows", "INT"}},
		{"CREATE TABLE dbo.T (Home dbo.|", []string{"dbo.Phone"}, []string{"dbo.Customers", "geo.[Point 3]"}},
		{"CREATE TABLE dbo.T (Home geo.|", []string{"geo.[Point 3]"}, []string{"dbo.Phone"}},
		{"CREATE PROCEDURE dbo.p @rows dbo.|", []string{"dbo.Phone", "dbo.Rows"}, nil},
		{"CREATE FUNCTION dbo.f(@h INT) RETURNS dbo.|", []string{"dbo.Phone"}, []string{"dbo.Rows", "dbo.Customers"}},
		{"SELECT * FROM dbo.|", []string{"dbo.Customers"}, []string{"dbo.Phone"}},
		{"CREATE TABLE dbo.T (Home dbo.Phone |", []string{"NULL", "NOT NULL"}, nil},
		{"CREATE TABLE dbo.T (Home [dbo].[phone] |", []string{"NULL", "NOT NULL"}, nil},
		{"CREATE TABLE dbo.T (Home Phone NOT |", []string{"NULL"}, nil},
		{"CREATE TABLE dbo.T (Home geo.[Point 3] |", []string{"NULL", "NOT NULL"}, nil},
		{"CREATE TABLE dbo.T (Home dbo.Rows |", nil, []string{"NULL", "NOT NULL"}},
		{"CREATE PROCEDURE dbo.p @rows |", []string{"INT", "dbo.Phone", "dbo.Rows"}, nil},
		{"CREATE PROCEDURE dbo.p @rows dbo.Rows |", []string{"READONLY"}, []string{"OUTPUT", "AS"}},
		{"CREATE PROCEDURE dbo.p @rows dbo.Rows READONLY |", []string{"AS"}, []string{"OUTPUT", "READONLY"}},
		{"CREATE PROCEDURE dbo.p @home dbo.Phone |", []string{"AS", "OUTPUT"}, []string{"READONLY"}},
		{"CREATE FUNCTION dbo.f(@rows dbo.Rows |)", []string{"READONLY"}, nil},
		{"CREATE FUNCTION dbo.f(@home dbo.Phone) RETURNS |", []string{"INT", "TABLE", "dbo.Phone"}, []string{"dbo.Rows"}},
		{"CREATE FUNCTION dbo.f() RETURNS @r TABLE (Home |)", []string{"dbo.Phone"}, []string{"dbo.Rows"}},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newPanel(t, false)
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			for _, label := range tt.want {
				if !containsLabel(items, label) {
					t.Errorf("%q missing: %v", label, labels(items))
				}
			}
			for _, label := range tt.not {
				if containsLabel(items, label) {
					t.Errorf("%q offered: %v", label, labels(items))
				}
			}
		})
	}
	t.Run("inserted schema-qualified after a bare prefix", func(t *testing.T) {
		qp := newPanel(t, false)
		lines, row, col := linesAndCursor(t, "CREATE TABLE dbo.T (Home ph|")
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		for _, item := range items {
			if item.Label == "dbo.Phone" && (item.Text != "dbo.Phone" || item.Detail != "alias type") {
				t.Fatalf("item = %+v", item)
			}
		}
	})
	t.Run("after a typed schema, inserted by bare name", func(t *testing.T) {
		qp := newPanel(t, false)
		lines, row, col := linesAndCursor(t, "CREATE TABLE dbo.T (Home geo.p|")
		items, replace := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		if len(items) != 1 || items[0].Text != "[Point 3]" || replace != len("CREATE TABLE dbo.T (Home geo.") {
			t.Fatalf("items %+v at %d", items, replace)
		}
	})
	t.Run("Fabric offers none", func(t *testing.T) {
		qp := newPanel(t, true)
		lines, row, col := linesAndCursor(t, "CREATE TABLE dbo.T (Home |")
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		if !containsLabel(items, "INT") || containsLabel(items, "dbo.Phone") {
			t.Fatalf("items %v, want system types only", labels(items))
		}
	})
}

// An unqualified user-defined type resolves as the server resolves it: the
// default schema, then dbo, never another schema; and user-defined types
// match like catalog names, anywhere in the name and after an open '['.
func TestSQLCompletionUserTypeResolution(t *testing.T) {
	newPanel := func(t *testing.T, defaultSchema string) *QueryPanel {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		inv := qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, "testdb")]
		inv.defaultSchema = defaultSchema
		inv.catalog.Types = []gosmo.CatalogType{
			{Schema: "a", Name: "Dup", Kind: gosmo.CatalogTableType},
			{Schema: "dbo", Name: "Dup", Kind: gosmo.CatalogAliasType},
			{Schema: "dbo", Name: "PostalAddress", Kind: gosmo.CatalogAliasType},
			{Schema: "dbo", Name: "Phone", Kind: gosmo.CatalogAliasType},
			{Schema: "x", Name: "Elsewhere", Kind: gosmo.CatalogAliasType},
			{Schema: "x", Name: "Mine", Kind: gosmo.CatalogTableType},
			{Schema: "dbo", Name: "Mine", Kind: gosmo.CatalogAliasType},
		}
		return qp
	}
	for _, tt := range []struct {
		sql, defaultSchema string
		want, not          []string
	}{
		// A.Dup sorts first but is not where "Dup" resolves.
		{"CREATE TABLE dbo.T (Home Dup |", "", []string{"NULL", "NOT NULL"}, nil},
		{"CREATE PROCEDURE dbo.p @rows Dup |", "", []string{"AS", "OUTPUT"}, []string{"READONLY"}},
		{"DECLARE @x Dup |", "", []string{"="}, nil},
		// Only in a third schema: unresolved, no follow-up. (A parameter
		// takes any unknown one-word name as a type, so still gets AS/OUTPUT,
		// never READONLY.)
		{"CREATE TABLE dbo.T (Home Elsewhere |", "", nil, []string{"NULL", "NOT NULL"}},
		{"CREATE PROCEDURE dbo.p @m Mine |", "y", []string{"AS", "OUTPUT"}, []string{"READONLY"}},
		// The default schema comes before dbo.
		{"CREATE PROCEDURE dbo.p @m Mine |", "x", []string{"READONLY"}, []string{"OUTPUT"}},
		{"CREATE PROCEDURE dbo.p @m Mine |", "", []string{"AS", "OUTPUT"}, []string{"READONLY"}},
		// Contains, and after an open '['.
		{"CREATE TABLE dbo.T (Home addr|", "", []string{"dbo.PostalAddress"}, []string{"dbo.Phone"}},
		{"CREATE TABLE dbo.T (Home [ph|", "", []string{"dbo.Phone"}, []string{"dbo.PostalAddress", "INT", "NULL"}},
		{"CREATE TABLE dbo.T (Home [ph|]", "", []string{"dbo.Phone"}, nil},
		{"CREATE TABLE dbo.T (Home dbo.addr|", "", []string{"dbo.PostalAddress"}, []string{"dbo.Phone"}},
		{"CREATE TABLE dbo.T (Home dbo.[ph|", "", []string{"dbo.Phone"}, []string{"dbo.PostalAddress", "dbo.Customers"}},
		{"CREATE PROCEDURE dbo.p @h [ph|", "", []string{"dbo.Phone"}, []string{"INT"}},
		{"DECLARE @x [ph|", "", []string{"dbo.Phone"}, []string{"INT"}},
		// '[' outside a type position keeps the catalog answer.
		{"SELECT * FROM [Cus|", "", []string{"dbo.Customers"}, []string{"dbo.Phone"}},
	} {
		t.Run(tt.defaultSchema+" "+tt.sql, func(t *testing.T) {
			qp := newPanel(t, tt.defaultSchema)
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			for _, label := range tt.want {
				if !containsLabel(items, label) {
					t.Errorf("%q missing: %v", label, labels(items))
				}
			}
			for _, label := range tt.not {
				if containsLabel(items, label) {
					t.Errorf("%q offered: %v", label, labels(items))
				}
			}
		})
	}
	t.Run("a mid-name hit is Partial", func(t *testing.T) {
		qp := newPanel(t, "")
		lines, row, col := linesAndCursor(t, "CREATE TABLE dbo.T (Home addr|")
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		for _, item := range items {
			if item.Label == "dbo.PostalAddress" && !item.Partial {
				t.Fatalf("item = %+v, want Partial", item)
			}
		}
	})
	t.Run("an open bracket is replaced with the qualified name", func(t *testing.T) {
		qp := newPanel(t, "")
		lines, row, col := linesAndCursor(t, "CREATE TABLE dbo.T (Home [ph|")
		items, replace := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		if len(items) != 1 || items[0].Text != "[dbo].[Phone]" || replace != len("CREATE TABLE dbo.T (Home ") {
			t.Fatalf("items %+v at %d", items, replace)
		}
	})
	t.Run("an open bracket after a schema is replaced with the bracketed name", func(t *testing.T) {
		qp := newPanel(t, "")
		lines, row, col := linesAndCursor(t, "CREATE TABLE dbo.T (Home dbo.[ph|")
		items, replace := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		if len(items) != 1 || items[0].Text != "[Phone]" || replace != len("CREATE TABLE dbo.T (Home dbo.") {
			t.Fatalf("items %+v at %d", items, replace)
		}
	})
}

// TestSQLCompletionDataTypePositions covers the data-type positions outside
// CREATE TABLE and routine headers (dataTypePosition): each offers types, not
// the object list, and the follow-up after a written type.
func TestSQLCompletionDataTypePositions(t *testing.T) {
	newPanel := func(t *testing.T) *QueryPanel {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		inv := qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, "testdb")]
		inv.catalog.Types = []gosmo.CatalogType{
			{Schema: "dbo", Name: "Phone", Kind: gosmo.CatalogAliasType},
			{Schema: "geo", Name: "Point 3", Kind: gosmo.CatalogClrType},
			{Schema: "dbo", Name: "Rows", Kind: gosmo.CatalogTableType},
		}
		return qp
	}
	objects := []string{"dbo.Customers", "dbo.vActiveCustomers", "sales.Region", "dbo"}
	for _, tt := range []struct {
		sql       string
		want, not []string
	}{
		// DECLARE: scalar, alias, CLR and table types, TABLE and CURSOR; no
		// text/ntext/image (Msg 2739).
		{"DECLARE @x |", []string{"INT", "ROWVERSION", "dbo.Phone", "geo.[Point 3]", "dbo.Rows", "TABLE", "CURSOR"}, append([]string{"TEXT", "NTEXT", "IMAGE"}, objects...)},
		{"DECLARE @x i|", []string{"INT"}, objects},
		{"DECLARE @x AS i|", []string{"INT"}, objects},
		{"DECLARE @x ph|", []string{"dbo.Phone"}, objects},
		{"DECLARE @a INT = 1, @b |", []string{"INT", "dbo.Phone"}, objects},
		{"DECLARE @a INT = dbo.f(1, 2), @b |", []string{"INT"}, objects},
		{"DECLARE @x INT |", []string{"="}, append([]string{"INT"}, objects...)},
		{"DECLARE @x VARCHAR(10) |", []string{"="}, objects},
		{"DECLARE @x NVARCHAR(|", []string{"MAX"}, objects},
		{"DECLARE @t dbo.Rows |", nil, append([]string{"="}, objects...)},
		{"DECLARE @t TABLE |", nil, objects},
		{"DECLARE @t TABLE (a i|", []string{"INT"}, objects},
		{"DECLARE @t TABLE (a INT, b |", []string{"INT", "dbo.Phone"}, append([]string{"dbo.Rows"}, objects...)},
		{"DECLARE @t TABLE (a INT |", []string{"NULL", "NOT NULL"}, objects},
		{"CREATE PROCEDURE dbo.p AS BEGIN DECLARE @x |", []string{"INT", "dbo.Phone"}, objects},
		// CAST/CONVERT: system and CLR types, never alias or table types.
		{"SELECT CAST(1 AS |", []string{"INT", "geo.[Point 3]"}, append([]string{"dbo.Phone", "dbo.Rows", "TABLE"}, objects...)},
		{"SELECT TRY_CAST('1' AS d|", []string{"DATE", "DECIMAL"}, objects},
		{"SELECT CAST(Name AS NVARCHAR(| FROM dbo.Customers", []string{"MAX"}, []string{"Name"}},
		{"SELECT CONVERT(i|", []string{"INT"}, objects},
		{"SELECT TRY_CONVERT(|", []string{"INT", "geo.[Point 3]"}, append([]string{"dbo.Phone"}, objects...)},
		{"SELECT CAST((SELECT TOP (1) Id AS x FROM dbo.Orders) AS |", []string{"INT"}, objects},
		// ALTER TABLE: system, alias and CLR types; NULL/NOT NULL after.
		{"ALTER TABLE dbo.T ADD c i|", []string{"INT"}, objects},
		{"ALTER TABLE dbo.T ADD c |", []string{"INT", "dbo.Phone", "geo.[Point 3]"}, append([]string{"dbo.Rows"}, objects...)},
		{"ALTER TABLE dbo.T ADD a INT, b |", []string{"INT"}, objects},
		{"ALTER TABLE dbo.T ADD c INT |", []string{"NULL", "NOT NULL"}, objects},
		{"ALTER TABLE dbo.T ALTER COLUMN c n|", []string{"NVARCHAR", "NCHAR"}, objects},
		{"ALTER TABLE dbo.T ALTER COLUMN c NVARCHAR(20) NOT |", []string{"NULL"}, []string{"NOT NULL"}},
		// CREATE TYPE … FROM: system base types only (Msg 222 and kin).
		{"CREATE TYPE dbo.X FROM n|", []string{"NVARCHAR", "NUMERIC"}, objects},
		{"CREATE TYPE dbo.X FROM |", []string{"INT", "TEXT"}, append([]string{"XML", "SYSNAME", "GEOGRAPHY", "ROWVERSION", "dbo.Phone", "geo.[Point 3]"}, objects...)},
		{"CREATE TYPE dbo.X FROM INT |", []string{"NULL", "NOT NULL"}, objects},
		// Qualified: the schema's types the position takes.
		{"DECLARE @x dbo.|", []string{"dbo.Phone", "dbo.Rows"}, []string{"dbo.Customers"}},
		{"SELECT CAST(1 AS geo.|", []string{"geo.[Point 3]"}, nil},
		{"SELECT CAST(1 AS dbo.|", nil, []string{"dbo.Phone", "dbo.Customers"}},
		{"ALTER TABLE dbo.T ADD c dbo.|", []string{"dbo.Phone"}, []string{"dbo.Rows", "dbo.Customers"}},
		// Negative rows: positions that keep today's answer.
		{"SELECT CAST(N| AS INT) FROM dbo.Customers", []string{"Name"}, []string{"INT", "NVARCHAR"}},
		{"SELECT CONVERT(INT, N|) FROM dbo.Customers", []string{"Name"}, []string{"NVARCHAR"}},
		{"SELECT CONVERT(N|", nil, []string{"Name"}},
		{"SELECT CAST(Id AS INT) FROM |", []string{"dbo.Customers"}, []string{"INT"}},
		{"DECLARE c CURSOR FOR SELECT | FROM dbo.Customers", []string{"Name"}, []string{"INT"}},
		{"DECLARE @x INT = | FROM dbo.Customers", nil, []string{"INT", "="}},
		{"DECLARE @x INT\nSELECT | FROM dbo.Customers", []string{"Name"}, []string{"INT"}},
		{"ALTER TABLE |", []string{"dbo.Customers"}, []string{"INT"}},
		{"SELECT * FROM dbo.|", []string{"dbo.Customers"}, []string{"dbo.Phone"}},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newPanel(t)
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			for _, label := range tt.want {
				if !containsLabel(items, label) {
					t.Errorf("%q missing: %v", label, labels(items))
				}
			}
			for _, label := range tt.not {
				if containsLabel(items, label) {
					t.Errorf("%q offered: %v", label, labels(items))
				}
			}
		})
	}
}

func TestSQLStatementFollowChoices(t *testing.T) {
	for _, tt := range []struct {
		sql          string
		want, absent []string
	}{
		{"COMMIT |", []string{"TRAN", "TRANSACTION", "SELECT"}, nil},
		{"BEGIN TRAN; SAVE |", []string{"TRAN", "TRANSACTION"}, []string{"SELECT"}},
		{"TRUNCATE |", []string{"TABLE"}, []string{"dbo.Customers"}},
		{"MERGE |", []string{"INTO", "dbo.Customers"}, nil},
		{"MERGE dbo.Customers AS t USING dbo.Orders AS s ON t.Id = s.Id |", []string{"WHEN MATCHED THEN", "WHEN NOT MATCHED THEN"}, []string{"WHERE", "JOIN"}},
		{"SELECT * FROM dbo.Customers UNION |", []string{"ALL", "SELECT"}, []string{"WHERE", "JOIN", "FROM"}},
		{"SELECT * FROM dbo.Customers UNION ALL |", []string{"SELECT"}, []string{"ALL"}},
		{"SELECT * FROM dbo.Customers UNION al|", []string{"ALL"}, []string{"ALTER", "sales"}},
		{"SELECT 1 EXCEPT se|", []string{"SELECT"}, []string{"SET"}},
		{"SELECT * FROM dbo.Customers |", []string{"UNION", "UNION ALL", "EXCEPT", "INTERSECT"}, nil},
		{"SELECT 1 |", []string{"UNION", "EXCEPT"}, nil},
		// The select list's FROM follows: nothing can end the block before it.
		{"SELECT * |\nFROM sys.objects", nil, []string{"UNION", "UNION ALL", "EXCEPT", "INTERSECT", "FOR JSON", "WINDOW"}},
		// A star takes no alias: a comma or the next clause, never a name.
		{"SELECT * | FROM dbo.Customers", nil, []string{"Id", "Name", "Customers", "AS"}},
		{"SELECT c.* | FROM dbo.Customers c", nil, []string{"Id", "c"}},
		{"SELECT Id, * | FROM dbo.Customers", nil, []string{"Id", "Customers"}},
		{"SELECT * |", []string{"FROM", "UNION"}, []string{"dbo", "dbo.Customers"}},
		{"SELECT Id * | FROM dbo.Customers", []string{"Name"}, nil},
		{"SELECT * FROM dbo.Customers WHERE Id = 1 |", []string{"UNION ALL", "INTERSECT"}, nil},
		// After a parenthesized operand: an operator or the set's own end, no name.
		{"SELECT 1 UNION (SELECT 2) |", []string{"UNION", "UNION ALL", "EXCEPT", "INTERSECT", "ORDER BY", "FOR JSON", "FOR XML"}, []string{"dbo", "dbo.Customers", "WHERE", "FOR BROWSE"}},
		{"SELECT 1 UNION ALL (SELECT 2) o|", []string{"ORDER BY"}, []string{"dbo.Orders"}},
		{"(SELECT 1) |", []string{"UNION", "ORDER BY"}, []string{"dbo.Customers"}},
		{"(SELECT 1) EXCEPT (SELECT 2) |", []string{"UNION", "ORDER BY"}, []string{"dbo.Customers"}},
		{"SELECT 1 UNION ((SELECT 2) INTERSECT (SELECT 3)) |", []string{"UNION", "FOR JSON"}, []string{"dbo.Customers"}},
		{"SELECT 1 UNION ((SELECT 2) |)", []string{"UNION"}, []string{"dbo.Customers", "ORDER BY", "FOR JSON"}},
		{"SELECT * FROM (SELECT 1 a UNION (SELECT 2) |) x", []string{"UNION"}, []string{"dbo.Customers", "ORDER BY", "FOR JSON"}},
		{"CREATE VIEW dbo.v AS (SELECT 1 a) |", []string{"UNION", "EXCEPT"}, []string{"dbo.Customers", "ORDER BY", "FOR JSON"}},
		{"CREATE OR ALTER VIEW dbo.v (a) WITH SCHEMABINDING AS (SELECT 1 a) |", []string{"UNION"}, []string{"dbo.Customers"}},
		{"CREATE VIEW dbo.v AS (SELECT 1 a) UNION (SELECT 2) |", []string{"UNION"}, []string{"dbo.Customers", "ORDER BY"}},
		{"CREATE VIEW dbo.v AS WITH c AS (SELECT 1 a) |", []string{"SELECT"}, []string{"UNION"}},
		// The header is outside the statement's own tokens.
		{"CREATE VIEW dbo.v AS SELECT 1 a UNION (SELECT 2) |", []string{"UNION"}, []string{"ORDER BY", "FOR JSON"}},
		{"CREATE VIEW dbo.v AS SELECT 1 a UNION SELECT 2 |", []string{"UNION", "FROM"}, []string{"FOR JSON", "FOR XML", "FOR BROWSE"}},
		{"CREATE VIEW dbo.v AS SELECT 1 a |", []string{"FOR JSON", "FOR XML"}, []string{"FOR BROWSE"}},
		{"CREATE VIEW dbo.v AS SELECT Id FROM (SELECT 1 Id UNION SELECT 2) x |", []string{"ORDER BY", "FOR JSON"}, nil},
		{"CREATE VIEW dbo.v AS SELECT 1 a UNION SELECT 2\nGO\nSELECT 1 UNION SELECT 2 |", []string{"FOR JSON"}, nil},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE AS RETURN (SELECT 1 a) |", []string{"UNION"}, []string{"dbo.Customers", "ORDER BY", "FOR JSON"}},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE AS RETURN SELECT 1 a UNION SELECT 2 |", []string{"UNION"}, []string{"FOR JSON"}},
		{"CREATE FUNCTION dbo.f() RETURNS int AS BEGIN RETURN (SELECT 1) |", nil, []string{"UNION", "dbo.Customers"}},
		{"CREATE PROC dbo.p AS (SELECT 1 a) |", []string{"UNION", "ORDER BY", "FOR JSON"}, []string{"dbo.Customers"}},
		{"CREATE PROC dbo.p @a AS int WITH EXECUTE AS OWNER AS (SELECT 1 a) |", []string{"UNION"}, []string{"dbo.Customers"}},
		{"CREATE PROC dbo.p AS WITH c AS (SELECT 1 a) |", []string{"SELECT"}, []string{"UNION"}},
		{"CREATE PROC dbo.p AS SELECT * FROM (SELECT 1 a UNION (SELECT 2) |", []string{"UNION"}, []string{"ORDER BY", "FOR JSON"}},
		// A procedure's finished RETURN value: nothing, or the next line's statement.
		{"CREATE PROC dbo.p AS RETURN (SELECT 1) |", nil, []string{"dbo", "dbo.Customers", "UNION"}},
		{"CREATE PROC dbo.p AS SELECT Id FROM dbo.Customers RETURN 1 |", nil, []string{"WHERE", "dbo.Customers"}},
		{"CREATE PROC dbo.p AS RETURN 1\nse|", []string{"SELECT", "SET"}, []string{"dbo.Customers"}},
		{"CREATE PROC dbo.p AS RETURN 1\ngo|", []string{"GO"}, nil},
		{"CREATE PROC dbo.p AS BEGIN RETURN 1\nen|", []string{"END"}, []string{"ENABLE"}},
		{"CREATE PROC dbo.p AS RETURN 1 + |", []string{"ABS"}, nil},
		{"CREATE PROC dbo.p AS RETURN GETDATE() AT |", []string{"TIME ZONE"}, nil},
		// A CASE's next keyword after a finished value or condition.
		{"SET @x = CASE WHEN 1=1 THEN 2 |", []string{"WHEN", "ELSE", "END"}, []string{"dbo.Customers", "THEN"}},
		{"SELECT CASE WHEN Id=1 THEN Name ELSE Email | FROM dbo.Customers", []string{"END"}, []string{"WHEN", "ELSE", "Name"}},
		{"SELECT CASE Id | FROM dbo.Customers", []string{"WHEN"}, []string{"Name"}},
		{"SELECT CASE Id WHEN 1 | FROM dbo.Customers", []string{"THEN"}, []string{"Name", "AND"}},
		{"SELECT CASE WHEN Id=1 | FROM dbo.Customers", []string{"THEN", "AND", "OR"}, nil},
		{"SELECT CASE WHEN Id | FROM dbo.Customers", []string{"=", "IS NULL"}, []string{"THEN"}},
		{"SELECT CASE | FROM dbo.Customers", []string{"Id"}, nil},
		{"SELECT CASE WHEN Id=1 THEN | FROM dbo.Customers", []string{"Name", "ABS"}, []string{"ELSE"}},
		{"SELECT * FROM dbo.Customers WHERE Id = CASE WHEN Id=1 THEN 2 |", []string{"ELSE", "END"}, []string{"AND"}},
		{"SELECT CASE WHEN Id=1 THEN GETDATE() AT | FROM dbo.Customers", []string{"TIME ZONE"}, []string{"END"}},
		// An empty operand: a query, no name.
		{"SELECT 1 UNION (|)", []string{"SELECT"}, []string{"dbo", "dbo.Customers", "FROM"}},
		{"SELECT 1 UNION ALL (se|", []string{"SELECT"}, nil},
		{"SELECT 1 UNION ((SELECT 2) EXCEPT (|", []string{"SELECT"}, []string{"ABS"}},
		{"CREATE VIEW dbo.v AS (|", []string{"SELECT"}, []string{"ABS"}},
		{"SELECT (|", []string{"ABS"}, nil},
		{"SELECT * FROM (|", []string{"dbo.Customers"}, nil},
		// A variable's finished value: nothing, or the next line's statement.
		{"SET @x = (SELECT 1) |", nil, []string{"dbo", "dbo.Customers", "UNION"}},
		{"SET @x = 1 |", nil, []string{"dbo", "dbo.Customers"}},
		{"DECLARE @x int = (SELECT 1) |", nil, []string{"dbo", "dbo.Customers"}},
		{"SET @x = (SELECT 1)\nse|", []string{"SELECT", "SET"}, nil},
		{"SET @x = (SELECT 1) + |", []string{"ABS"}, nil},
		{"UPDATE dbo.Customers SET Name = (SELECT 1) |", []string{"FROM", "WHERE"}, nil},
		{"SELECT 1 UNION (SELECT 2) | ORDER BY 1", []string{"UNION"}, []string{"ORDER BY", "FOR JSON"}},
		{"SELECT 1 UNION (SELECT 2)\nse|", []string{"SELECT", "SET"}, nil},
		{"IF (SELECT 1) |", []string{"="}, []string{"UNION", "ORDER BY"}},
		{"SELECT * FROM dbo.Orders WHERE ((SELECT 1) |", []string{"="}, []string{"UNION", "ORDER BY"}},
		{"SELECT * FROM (SELECT 1 a) |", []string{"WHERE", "AS"}, nil},
		{"SELECT * FROM dbo.Customers ORDER BY Id |", nil, []string{"UNION", "EXCEPT"}},
		{"DELETE FROM dbo.Customers WHERE Id = 1 |", nil, []string{"UNION", "EXCEPT"}},
		{"UPDATE dbo.Customers SET Name = 'a' WHERE Id = 1 |", nil, []string{"UNION", "INTERSECT"}},
		{"WITH c AS (SELECT 1 AS x) |", []string{"SELECT", "INSERT", "MERGE"}, nil},
		{"WITH x AS (SELECT 1 AS a) SELECT * FROM dbo.Customers c WINDOW w AS (ORDER BY Id) |", []string{"ORDER BY"}, []string{"INSERT"}},
		{"SELECT * FROM dbo.Customers ORDER BY Id |", []string{"ASC", "OFFSET"}, nil},
		{"SELECT * FROM dbo.Customers ORDER BY Id DESC |", []string{"OFFSET"}, nil},
		{"SELECT * FROM dbo.Customers ORDER BY Id OFFSET 10 ROWS |", []string{"FETCH NEXT"}, []string{"ASC", "OFFSET"}},
		{"SELECT ROW_NUMBER() OVER (ORDER BY Id |) FROM dbo.Customers", []string{"ASC"}, []string{"OFFSET"}},
		{"DELETE FROM dbo.Customers |", []string{"WHERE"}, []string{"PIVOT"}},
		{"WITH c AS (|", []string{"SELECT"}, []string{"FROM", "ABS"}},
		{"WITH c AS (SELECT 1 n), d AS (|", []string{"SELECT"}, []string{"ABS"}},
		{"INSERT INTO dbo.Orders |", []string{"SELECT", "VALUES", "EXEC", "DEFAULT VALUES", "OUTPUT", "WITH"}, []string{"FROM", "dbo.Customers"}},
		{"INSERT TOP (5) dbo.Orders (Id, CustomerId) |", []string{"SELECT", "VALUES"}, []string{"dbo.Customers", "DEFAULT VALUES", "WITH"}},
		{"INSERT INTO dbo.Orders WITH (TABLOCK) |", []string{"SELECT", "DEFAULT VALUES"}, []string{"WITH", "dbo.Customers"}},
		{"INSERT INTO dbo.Orders WITH (TABLOCK) (Id) |", []string{"SELECT"}, []string{"DEFAULT VALUES", "dbo.Customers"}},
		{"INSERT INTO dbo.Orders va|", []string{"VALUES"}, nil},
		{"WITH XMLNAMESPACES ('urn:x' AS x), c (n) AS (|", []string{"SELECT"}, []string{"ABS"}},
		{"CREATE TABLE t (a int MASKED WITH (FUNCTION = 'default()'), b AS (|", []string{"ABS"}, []string{"SELECT"}},
		{"CREATE TABLE t (a int PRIMARY KEY WITH (FILLFACTOR = 80), b AS (|", []string{"ABS"}, []string{"SELECT"}},
		{"ALTER TABLE dbo.Orders WITH CHECK ADD b AS (|", []string{"ABS"}, []string{"SELECT"}},
		{"SELECT SUM(Id) OVER (PARTITION BY Range |) FROM dbo.Customers", []string{"ORDER BY"}, []string{"BETWEEN"}},
		{"SELECT SUM(Id) OVER (ORDER BY Rows |) FROM dbo.Customers", []string{"ASC", "ROWS BETWEEN"}, []string{"BETWEEN"}},
		{"SELECT SUM(Id) OVER (ORDER BY Id ROWS |) FROM dbo.Customers", []string{"BETWEEN", "UNBOUNDED PRECEDING", "CURRENT ROW"}, nil},
		{"SELECT SUM(Id) OVER (ORDER BY Id ROWS 3 |) FROM dbo.Customers", []string{"PRECEDING"}, []string{"FOLLOWING"}},
		{"SELECT SUM(Id) OVER (ORDER BY Id RANGE 3 |) FROM dbo.Customers", nil, []string{"PRECEDING"}},
		{"SELECT SUM(Id) OVER w FROM dbo.Customers WINDOW w AS (ORDER BY Id |)", []string{"ROWS BETWEEN", "RANGE BETWEEN"}, nil},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			for _, w := range tt.want {
				if !containsLabel(items, w) {
					t.Fatalf("missing %q in %v", w, labels(items))
				}
			}
			for _, a := range tt.absent {
				if containsLabel(items, a) {
					t.Fatalf("unexpected %q in %v", a, labels(items))
				}
			}
		})
	}
}

// A Fabric warehouse's query may be FROM-first wherever one starts: a CTE's
// body and the statement after its list, an inline function's RETURN, an
// INSERT's source (Microsoft Learn, FROM - SELECT).
func TestSQLFabricFromFirstChoices(t *testing.T) {
	for _, tt := range []struct {
		sql          string
		want, absent []string
	}{
		{"WITH c AS (|", []string{"SELECT", "FROM"}, []string{"ABS"}},
		{"WITH c AS (FROM dbo.Customers) |", []string{"SELECT", "FROM", "INSERT"}, nil},
		{"WITH c AS (SELECT 1 n) FROM c WINDOW w AS (ORDER BY n) |", []string{"ORDER BY"}, []string{"INSERT", "SELECT"}},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE AS RETURN |", []string{"SELECT", "FROM"}, nil},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE AS RETURN (|", []string{"SELECT", "FROM"}, nil},
		{"INSERT INTO dbo.Orders |", []string{"SELECT", "FROM", "VALUES"}, []string{"EXEC", "DEFAULT VALUES", "OUTPUT", "dbo.Customers"}},
		{"INSERT INTO dbo.Orders (Id) f|", []string{"FROM"}, nil},
		{"SELECT * FROM dbo.Customers WHERE EXISTS (|", []string{"SELECT", "FROM"}, nil},
		{"SELECT * FROM dbo.Customers UNION |", []string{"ALL", "SELECT", "FROM"}, nil},
		{"SELECT * FROM dbo.Customers EXCEPT |", []string{"SELECT", "FROM"}, nil},
		{"SELECT * FROM dbo.Customers UNION (FROM dbo.Orders) |", []string{"UNION", "ORDER BY", "FOR JSON"}, []string{"FOR XML", "dbo.Customers"}},
		{"SELECT * FROM dbo.Customers UNION (|", []string{"SELECT", "FROM"}, []string{"dbo.Customers"}},
		{"FROM dbo.Customers c SELECT c.Id |", []string{"UNION", "UNION ALL", "EXCEPT", "INTERSECT"}, nil},
		{"FROM dbo.Customers SELECT * |", []string{"UNION", "UNION ALL", "EXCEPT", "INTERSECT"}, nil},
		{"FROM dbo.Customers SELECT * |\nFROM dbo.Orders SELECT 1", []string{"UNION", "EXCEPT"}, nil},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			sc := fabricConn(t)
			sc.Opts = qp.conn.Opts
			qp.app.connections = append(qp.app.connections, sc)
			qp.conn = sc
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			for _, w := range tt.want {
				if !containsLabel(items, w) {
					t.Errorf("missing %q in %v", w, labels(items))
				}
			}
			for _, a := range tt.absent {
				if containsLabel(items, a) {
					t.Errorf("unexpected %q in %v", a, labels(items))
				}
			}
		})
	}
}

func TestSQLClauseTemplatesPlaceTheCaret(t *testing.T) {
	for _, tt := range []struct{ previous, typed, want string }{
		{"SELECT * FROM dbo.Customers ORDER BY Id ", "offs", "SELECT * FROM dbo.Customers ORDER BY Id OFFSET X ROWS"},
		{"SELECT * FROM dbo.Customers ORDER BY Id OFFSET 5 ROWS ", "fetch", "SELECT * FROM dbo.Customers ORDER BY Id OFFSET 5 ROWS FETCH NEXT X ROWS ONLY"},
		{"WAITFOR ", "del", "WAITFOR DELAY 'X'"},
		{"CREATE ", "func", "CREATE FUNCTION X ()\nRETURNS\nAS"},
		{"CREATE OR ALTER ", "func", "CREATE OR ALTER FUNCTION X ()\nRETURNS\nAS"},
		{"SELECT 1;\n  CREATE ", "func", "SELECT 1;\n  CREATE FUNCTION X ()\n  RETURNS\n  AS"},
		{"CREATE ", "vie", "CREATE VIEW X\nAS"},
		{"CREATE OR ALTER ", "vie", "CREATE OR ALTER VIEW X\nAS"},
		{"CREATE ", "procedu", "CREATE PROCEDURE X\nAS BEGIN\n\nEND"},
		{"CREATE OR ALTER ", "procedu", "CREATE OR ALTER PROCEDURE X\nAS BEGIN\n\nEND"},
		{"CREATE ", "statis", "CREATE STATISTICS X\nON "},
	} {
		t.Run(tt.want, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			qp.editor.SetText(tt.previous)
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
			for _, r := range tt.typed {
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
			}
			if !qp.editor.OverlayActive() {
				t.Fatal("prefix did not open the completion popup")
			}
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, "X", tcell.ModNone))
			if got := qp.editor.Text(); got != tt.want {
				t.Fatalf("completion produced %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSQLCompletionEnterAndTemplatesRespectTheLine(t *testing.T) {
	for _, tt := range []struct {
		before, after, typed string
		key                  tcell.Key
		want                 string
	}{
		{"", "", "GO", tcell.KeyEnter, "GO\n"},
		{"", "", "BEGIN", tcell.KeyEnter, "BEGIN\n"},
		{"SET NOCOUNT ", "", "ON", tcell.KeyEnter, "SET NOCOUNT ON\n"},
		{"COMMIT ", "", "TRANSACTION", tcell.KeyEnter, "COMMIT TRANSACTION\n"},
		{"", "\n  SELECT 1\nEND", "beg", tcell.KeyTab, "BEGIN \n  SELECT 1\nEND"},
		{"SELECT * FROM dbo.Orders o ", "(SUM(Id) FOR Name IN ([1])) AS p", "piv", tcell.KeyTab, "SELECT * FROM dbo.Orders o PIVOT (SUM(Id) FOR Name IN ([1])) AS p"},
		{"SELECT * FROM dbo.Orders ORDER BY Id ", " 5 ROWS", "offs", tcell.KeyTab, "SELECT * FROM dbo.Orders ORDER BY Id OFFSET 5 ROWS"},
		{"SELECT *\nFROM dbo.Customers\nCROSS APPLY ", "", "val", tcell.KeyTab, "SELECT *\nFROM dbo.Customers\nCROSS APPLY (VALUES (, , ), (, , ), (, , )) AS v(a, b, c)"},
	} {
		t.Run(tt.before+tt.typed+tt.after, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			qp.editor.SetText(tt.before + tt.after)
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
			for range []rune(tt.after) {
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
			}
			for _, r := range tt.typed {
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
			}
			qp.editor.HandleKey(tcell.NewEventKey(tt.key, "", tcell.ModNone))
			if got := qp.editor.Text(); got != tt.want {
				t.Fatalf("Text() = %q, want %q", got, tt.want)
			}
		})
	}
}

// completeTyped types typed at marked's "|" and commits the popup's first
// item with Tab, returning the text with the caret marked.
func completeTyped(t *testing.T, qp *QueryPanel, marked, typed string) string {
	t.Helper()
	before, after, _ := strings.Cut(marked, "|")
	qp.editor.SetText(before + after)
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
	for range []rune(after) {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
	}
	for _, r := range typed {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	if !qp.editor.OverlayActive() {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl))
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	row, col := qp.editor.CursorPos()
	lines := strings.Split(qp.editor.Text(), "\n")
	line := []rune(lines[row])
	lines[row] = string(line[:col]) + "|" + string(line[col:])
	return strings.Join(lines, "\n")
}

// TestSQLDerivedTableOpen offers a derived table's query or rows inside
// "FROM (", closing it with ")" and an alias it lacks.
func TestSQLDerivedTableOpen(t *testing.T) {
	for _, tt := range []struct {
		fabric              bool
		marked, typed, want string
	}{
		{false, "SELECT * FROM (|", "sel", "SELECT * FROM (SELECT |) AS t"},
		{false, "SELECT * FROM (|)\nINSERT dbo.Orders VALUES (1)", "sel", "SELECT * FROM (SELECT |) AS t\nINSERT dbo.Orders VALUES (1)"},
		{false, "IF 1 = 1 BEGIN SELECT * FROM (|) END", "sel", "IF 1 = 1 BEGIN SELECT * FROM (SELECT |) AS t END"},
		{false, "MERGE dbo.Customers AS t USING (|", "sel", "MERGE dbo.Customers AS t USING (SELECT |) AS t1"},
		{false, "SELECT * FROM dbo.Orders v JOIN (|", "v", "SELECT * FROM dbo.Orders v JOIN (VALUES (|, , ), (, , ), (, , )) AS v1(a, b, c)"},
		{false, "SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId, (|", "sel", "SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId, (SELECT |) AS t"},
		{false, "SELECT * FROM (|", "v", "SELECT * FROM (VALUES (|, , ), (, , ), (, , )) AS v(a, b, c)"},
		{false, "SELECT * FROM (|)", "sel", "SELECT * FROM (SELECT |) AS t"},
		{false, "SELECT * FROM (|) WHERE 1 = 1", "sel", "SELECT * FROM (SELECT |) AS t WHERE 1 = 1"},
		{false, "SELECT * FROM (|;", "sel", "SELECT * FROM (SELECT |) AS t;"},
		{false, "SELECT * FROM (|\nWHERE 1 = 1", "sel", "SELECT * FROM (SELECT |) AS t\nWHERE 1 = 1"},
		{false, "SELECT * FROM (|) AS d", "sel", "SELECT * FROM (SELECT |) AS d"},
		{false, "SELECT * FROM (|) [d]", "sel", "SELECT * FROM (SELECT |) [d]"},
		{false, "SELECT * FROM (|) d", "v", "SELECT * FROM (VALUES (|, , ), (, , ), (, , )) d"},
		{false, "SELECT * FROM dbo.Customers c JOIN (|", "sel", "SELECT * FROM dbo.Customers c JOIN (SELECT |) AS t"},
		{false, "SELECT * FROM dbo.Customers c, (|", "sel", "SELECT * FROM dbo.Customers c, (SELECT |) AS t"},
		{false, "SELECT * FROM dbo.Customers c CROSS APPLY (|", "v", "SELECT * FROM dbo.Customers c CROSS APPLY (VALUES (|, , ), (, , ), (, , )) AS v(a, b, c)"},
		{true, "SELECT * FROM (|", "fr", "SELECT * FROM (FROM |) AS t"},
		{true, "FROM (|", "fr", "FROM (FROM |) AS t"},
		{true, "FROM (|)\nSELECT TOP (10) *", "fr", "FROM (FROM |) AS t\nSELECT TOP (10) *"},
		{true, "FROM (|) AS a\nSELECT TOP (10) *", "fr", "FROM (FROM |) AS a\nSELECT TOP (10) *"},
	} {
		t.Run(fmt.Sprintf("fabric=%v/%s/%s", tt.fabric, tt.marked, tt.typed), func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if tt.fabric {
				qp.conn.Server = fabricConn(t).Server
			}
			if got := completeTyped(t, qp, tt.marked, tt.typed); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	items, _ := qp.sqlCompletionCandidates(completionReq(linesAndCursor(t, "SELECT * FROM (|")))
	if got := strings.Join(labels(items[:2]), " "); got != "SELECT VALUES" || containsLabel(items, "FROM") {
		t.Fatalf("FROM ( leads with %q, FROM offered %v; want SELECT VALUES and no FROM-first outside Fabric", got, containsLabel(items, "FROM"))
	}
	// A scalar operand after FROM is no derived table: no SELECT … ) AS t.
	for _, sql := range []string{
		"SELECT * FROM dbo.Customers WHERE Name IS DISTINCT FROM (|",
		"SELECT * FROM dbo.Customers WHERE Name IS NOT DISTINCT FROM (|",
		"SELECT TRIM('x' FROM (|",
	} {
		items, _ := qp.sqlCompletionCandidates(completionReq(linesAndCursor(t, sql)))
		if slices.ContainsFunc(items, func(it editor.CompletionItem) bool { return strings.Contains(it.Text, ") AS ") }) ||
			!strings.Contains(sql, "TRIM") && !containsLabel(items, "CASE") {
			t.Errorf("%s: derived-table items or no CASE: %v", sql, labels(items[:min(6, len(items))]))
		}
	}
	// A row's value is an expression: the names in scope first, no schema.
	items, _ = qp.sqlCompletionCandidates(completionReq(linesAndCursor(t, "INSERT INTO dbo.Customers VALUES (|")))
	if len(items) == 0 || items[0].Detail == "schema" {
		t.Fatalf("VALUES ( leads with %v", labels(items[:min(3, len(items))]))
	}
}

// TestSQLFabricStarModifierReopens opens the popup on the columns once a
// star modifier's template is committed.
func TestSQLFabricStarModifierReopens(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.conn.Server = fabricConn(t).Server
	if got, want := completeTyped(t, qp, "SELECT * | FROM dbo.Customers", "rep"), "SELECT * REPLACE(| AS ) FROM dbo.Customers"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if !qp.editor.OverlayActive() {
		t.Fatal("no popup on REPLACE's expression")
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	if got := qp.editor.Text(); got != "SELECT * REPLACE(Customers AS ) FROM dbo.Customers" && !strings.HasPrefix(got, "SELECT * REPLACE(Customers.") {
		t.Fatalf("Tab in the reopened popup = %q, want the nearest name", got)
	}
}
