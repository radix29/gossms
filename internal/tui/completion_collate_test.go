package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
)

// TestSQLCollateOffered offers COLLATE after an expression that may be a
// character string, and not after one known not to be, a keyword, an alias
// or a collation already there.
func TestSQLCollateOffered(t *testing.T) {
	for _, tt := range []struct {
		fabric bool
		sql    string
		want   bool
	}{
		{false, "SELECT Name | FROM dbo.Customers", true},
		{false, "SELECT c.Name | FROM dbo.Customers c", true},
		{false, "SELECT 'a' |", true},
		{false, "SELECT CONCAT(Name, 'x') | FROM dbo.Customers", true},
		{false, "SELECT Id | FROM dbo.Customers", false},
		{false, "SELECT c.Id | FROM dbo.Customers c", false},
		{false, "SELECT Id | FROM [dbo].[Customers]", false},
		{false, "SELECT 1 | FROM dbo.Customers", false},
		{false, "SELECT Name AS n | FROM dbo.Customers", false},
		{false, "SELECT Name COLLATE Latin1_General_BIN | FROM dbo.Customers", false},
		{false, "SELECT * FROM dbo.Customers WHERE Name co|", true},
		{false, "SELECT * FROM dbo.Customers WHERE Name = Email |", true},
		{false, "SELECT * FROM dbo.Customers WHERE Id co|", false},
		{false, "SELECT * FROM dbo.Customers WHERE Name IS NULL |", false},
		{false, "SELECT * FROM dbo.Customers WHERE Name IN ('a') |", false},
		{false, "SELECT * FROM dbo.Customers WHERE EXISTS (SELECT 1) |", false},
		{false, "SELECT * FROM dbo.Customers ORDER BY Name |", true},
		{false, "SELECT * FROM dbo.Customers ORDER BY Name ASC |", false},
		{false, "SELECT Name FROM dbo.Customers GROUP BY Name |", true},
		{false, "SELECT UPPER(Name |) FROM dbo.Customers", true},
		{false, "SELECT UPPER(Name COLLATE Latin1_General_BIN |) FROM dbo.Customers", false},
		{false, "SELECT CASE WHEN 1 = 1 THEN Name | END FROM dbo.Customers", true},
		{false, "SELECT CASE WHEN 1 = 1 THEN Name END | FROM dbo.Customers", true},
		{false, "SELECT CAST(Name AS nvarchar |) FROM dbo.Customers", false},
		{false, "SELECT COUNT(*) OVER (PARTITION BY Name |) FROM dbo.Customers", true},
		{false, "SELECT STRING_AGG(Name, ',') WITHIN GROUP (ORDER BY Name) | FROM dbo.Customers", false},
		{false, "CREATE TABLE dbo.x (a varchar(10) |", true},
		{false, "CREATE TABLE dbo.x (a int |", false},
		{false, "CREATE TABLE dbo.x (a varchar(10) COLLATE Latin1_General_BIN |", false},
		{true, "SELECT * REPLACE(Name | AS Name) FROM dbo.Customers", true},
		{true, "SELECT * RENAME(Name | AS n) FROM dbo.Customers", false},
		{true, "SELECT Name | FROM dbo.Customers", true},
		{false, "SELECT LEN(Name) | FROM dbo.Customers", false},
		{false, "SELECT UPPER(Name) | FROM dbo.Customers", true},
		{false, "SELECT CAST(Name AS int) | FROM dbo.Customers", false},
		{false, "SELECT CAST(Id AS varchar(10)) | FROM dbo.Customers", true},
		{false, "SELECT CONVERT(int, Name) | FROM dbo.Customers", false},
		{false, "SELECT SYSTEM_USER |", true},
		{false, "SELECT * FROM dbo.Customers WHERE Id = 'x' |", true},
		{false, "SELECT * FROM dbo.Customers ORDER BY Id |", false},
		{false, "WITH c AS (SELECT Id, Name FROM dbo.Customers) SELECT Id | FROM c", false},
		{false, "WITH c AS (SELECT Id, Name FROM dbo.Customers) SELECT Name | FROM c", true},
		{false, "DECLARE @n int; SELECT @n |", false},
		{false, "DECLARE @s varchar(10); SELECT @s |", true},
		{false, "CREATE TABLE #t (n int, s varchar(5)); SELECT n | FROM #t", false},
		{false, "WITH x AS (SELECT Name AS Id FROM dbo.Customers) SELECT x.Id | FROM dbo.Customers c, x", true},
		{false, "CREATE TABLE #t (n int, s varchar(5)); SELECT s | FROM #t", true},
		{true, "SELECT Name FROM dbo.Customers QUALIFY |", false},
		{false, "SELECT Name FROM dbo.Customers ORDER BY Name OFFSET 1 ROWS |", false},
		{false, "SELECT Name FROM dbo.Customers ORDER BY Name OFFSET 1 ROWS FETCH NEXT 1 ROWS ONLY |", false},
		{false, "SELECT Name FROM dbo.Customers GROUP BY ROLLUP (Name) |", false},
		{false, "SELECT * FROM dbo.Customers WHERE (Id = 1) |", false},
		{false, "SELECT * FROM dbo.Customers WHERE (Name) |", true},
		{false, "SELECT * FROM dbo.Customers WHERE (SELECT TOP 1 Name FROM dbo.Customers) |", true},
		{false, "SELECT (Id) | FROM dbo.Customers", false},
		{false, "SELECT (Name) | FROM dbo.Customers", true},
		{false, "SELECT * FROM dbo.Customers c WHERE EXISTS (SELECT 1 FROM dbo.Orders o WHERE c.Id |", false},
		{false, "SELECT * FROM dbo.Customers c WHERE EXISTS (SELECT 1 FROM dbo.Orders o WHERE c.Name |", true},
		{false, "SELECT @@ROWCOUNT |", false},
		{false, "SELECT @@VERSION |", true},
		{false, "UPDATE dbo.Customers SET Name = Email |", true},
		{false, "UPDATE dbo.Customers SET Name |", false},
	} {
		t.Run(fmt.Sprintf("fabric=%v/%s", tt.fabric, tt.sql), func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if tt.fabric {
				qp.conn.Server = fabricConn(t).Server
			}
			items, _ := qp.sqlCompletionCandidates(completionReq(linesAndCursor(t, tt.sql)))
			if got := containsLabel(items, "COLLATE"); got != tt.want {
				t.Fatalf("COLLATE offered = %v, want %v: %v", got, tt.want, labels(items))
			}
		})
	}
}

// TestSQLCollationOrder lists the database's collation first, then
// DATABASE_DEFAULT and CATALOG_DEFAULT, then its kin: on Fabric its two, the
// Latin1_General UTF-8 ones and the other UTF-8 ones; elsewhere its family
// and Latin1_General. A Fabric column takes only its two.
func TestSQLCollationOrder(t *testing.T) {
	rank := func(name string, fabric bool) int {
		switch {
		case name == "CATALOG_DEFAULT" || name == "DATABASE_DEFAULT":
			return 1
		case fabric && strings.HasPrefix(name, "Latin1_General_") && strings.HasSuffix(name, "_UTF8"):
			return 2
		case fabric && strings.HasSuffix(name, "_UTF8"):
			return 3
		case !fabric && strings.HasPrefix(name, "SQL_Latin1_General_CP1_"):
			return 2
		case !fabric && strings.HasPrefix(name, "Latin1_General_"):
			return 3
		}
		return 4
	}
	for _, fabric := range []bool{false, true} {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		lead := []string{"SQL_Latin1_General_CP1_CI_AS"}
		if fabric {
			qp.conn.Server = fabricConn(t).Server
			lead = fabricCollations
		}
		qp.currentInventory().collation = "SQL_Latin1_General_CP1_CI_AS"
		items, _ := qp.sqlCompletionCandidates(completionReq(linesAndCursor(t, "SELECT Name COLLATE | FROM dbo.Customers")))
		got := labels(items)
		if len(got) < len(lead) || !slices.Equal(got[:len(lead)], lead) {
			t.Fatalf("fabric=%v: leads with %v, want %v", fabric, got[:min(4, len(got))], lead)
		}
		last := 0
		for _, name := range got[len(lead):] {
			r := rank(name, fabric)
			if r < last {
				t.Fatalf("fabric=%v: %s (rank %d) after rank %d", fabric, name, r, last)
			}
			last = r
		}
		if last != 4 {
			t.Fatalf("fabric=%v: the other collations are missing", fabric)
		}
	}

	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.conn.Server = fabricConn(t).Server
	items, _ := qp.sqlCompletionCandidates(completionReq(linesAndCursor(t, "CREATE TABLE dbo.x (a varchar(10) COLLATE |")))
	if got := labels(items); !slices.Equal(got, fabricCollations) {
		t.Fatalf("Fabric column collations = %v, want %v", got, fabricCollations)
	}

	// SQL Server lists its own: an older one has fewer.
	qp = newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.app.ensureSysCompletionInventory(qp.conn).collations = []string{"Latin1_General_CI_AS", "Albanian_CI_AS"}
	items, _ = qp.sqlCompletionCandidates(completionReq(linesAndCursor(t, "SELECT Name COLLATE | FROM dbo.Customers")))
	if got, want := strings.Join(labels(items), " "), "CATALOG_DEFAULT DATABASE_DEFAULT Latin1_General_CI_AS Albanian_CI_AS"; got != want {
		t.Fatalf("server collations = %q, want %q", got, want)
	}

	// A name the prefix only appears inside follows, the default too.
	qp.app.ensureSysCompletionInventory(qp.conn).collations = []string{"SQL_Latin1_General_CP1_CI_AS", "Latin1_General_CI_AS"}
	qp.currentInventory().collation = "SQL_Latin1_General_CP1_CI_AS"
	items, _ = qp.sqlCompletionCandidates(completionReq(linesAndCursor(t, "SELECT Name COLLATE lat| FROM dbo.Customers")))
	if got, want := strings.Join(labels(items), " "), "Latin1_General_CI_AS SQL_Latin1_General_CP1_CI_AS"; got != want {
		t.Fatalf("partial matches = %q, want %q", got, want)
	}
}

// TestSQLCollationsForCodePageTypes leaves out the Unicode-only collations
// (Msg 459) after a char, varchar or text operand, never a UTF-8 one.
func TestSQLCollationsForCodePageTypes(t *testing.T) {
	for _, tt := range []struct {
		sql         string
		unicodeOnly bool
	}{
		{"SELECT Name COLLATE | FROM dbo.Customers", true},
		{"SELECT Email COLLATE | FROM dbo.Customers", false},
		{"SELECT CAST(Name AS varchar(5)) COLLATE | FROM dbo.Customers", false},
	} {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		qp.conn.Server = fabricConn(t).Server
		items, _ := qp.sqlCompletionCandidates(completionReq(linesAndCursor(t, tt.sql)))
		got := labels(items)
		if slices.Contains(got, "Assamese_100_CI_AI") != tt.unicodeOnly || !slices.Contains(got, "Assamese_100_CI_AI_SC_UTF8") {
			t.Errorf("%s: Unicode-only %v, want %v; UTF-8 kept: %v", tt.sql, !tt.unicodeOnly, tt.unicodeOnly, slices.Contains(got, "Assamese_100_CI_AI_SC_UTF8"))
		}
	}

	// A declared column or variable, on SQL Server's full list.
	for _, tt := range []struct {
		sql         string
		unicodeOnly bool
	}{
		{"CREATE TABLE dbo.x (a varchar(10) COLLATE |", false},
		{"CREATE TABLE dbo.x (a varchar COLLATE |", false},
		{"ALTER TABLE dbo.x ALTER COLUMN a char(5) COLLATE |", false},
		{"DECLARE @t TABLE (a char(5) COLLATE |", false},
		{"CREATE TABLE dbo.x (a nvarchar(10) COLLATE |", true},
		{"SELECT CHAR(65) COLLATE |", false},
	} {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		items, _ := qp.sqlCompletionCandidates(completionReq(linesAndCursor(t, tt.sql)))
		got := labels(items)
		if slices.Contains(got, "Assamese_100_CI_AI") != tt.unicodeOnly || !slices.Contains(got, "Assamese_100_CI_AI_SC_UTF8") {
			t.Errorf("%s: Unicode-only %v, want %v", tt.sql, slices.Contains(got, "Assamese_100_CI_AI"), tt.unicodeOnly)
		}
	}

	// A database's: no defaults, and its varchar columns rule out Unicode-only.
	for _, sql := range []string{"CREATE DATABASE x COLLATE |", "ALTER DATABASE x COLLATE |"} {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		items, _ := qp.sqlCompletionCandidates(completionReq(linesAndCursor(t, sql)))
		got := labels(items)
		if len(got) == 0 || slices.Contains(got, "DATABASE_DEFAULT") || slices.Contains(got, "Assamese_100_CI_AI") || !slices.Contains(got, "Assamese_100_CI_AI_SC_UTF8") {
			t.Errorf("%s: %d collations, defaults %v, Unicode-only %v", sql, len(got), slices.Contains(got, "DATABASE_DEFAULT"), slices.Contains(got, "Assamese_100_CI_AI"))
		}
	}

	// The server's list is cached: a varchar's filtering leaves it whole.
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.app.ensureSysCompletionInventory(qp.conn).collations = slices.Grow([]string{"Assamese_100_CI_AI", "Latin1_General_CI_AS"}, 8)
	for _, sql := range []string{"SELECT Email COLLATE | FROM dbo.Customers", "SELECT Name COLLATE | FROM dbo.Customers"} {
		qp.sqlCompletionCandidates(completionReq(linesAndCursor(t, sql)))
	}
	items, _ := qp.sqlCompletionCandidates(completionReq(linesAndCursor(t, "SELECT Name COLLATE | FROM dbo.Customers")))
	if got, want := strings.Join(labels(items), " "), "CATALOG_DEFAULT DATABASE_DEFAULT Latin1_General_CI_AS Assamese_100_CI_AI"; got != want {
		t.Fatalf("nvarchar after varchar = %q, want %q", got, want)
	}
}

// TestSQLCollateReopens opens the collations once COLLATE is committed; mid-line
// the space after the caret stays between the collation and what follows.
func TestSQLCollateReopens(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.conn.Server = fabricConn(t).Server
	if got, want := completeTyped(t, qp, "SELECT Name |", "coll"), "SELECT Name COLLATE |"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if !qp.editor.OverlayActive() {
		t.Fatal("no popup on the collations")
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	if got, want := qp.editor.Text(), "SELECT Name COLLATE "+fabricCollations[0]; got != want {
		t.Fatalf("Tab in the collations = %q, want %q", got, want)
	}

	qp = newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.conn.Server = fabricConn(t).Server
	if got, want := completeTyped(t, qp, "SELECT Name | FROM dbo.Customers", "coll"), "SELECT Name COLLATE | FROM dbo.Customers"; got != want {
		t.Fatalf("mid-line got %q, want %q", got, want)
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	if got, want := qp.editor.Text(), "SELECT Name COLLATE "+fabricCollations[0]+" FROM dbo.Customers"; got != want {
		t.Fatalf("mid-line Tab = %q, want %q", got, want)
	}
}
