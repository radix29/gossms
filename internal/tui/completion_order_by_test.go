package tui

import (
	"slices"
	"testing"

	"github.com/radix29/tuikit/controls/editor"
)

func orderByItems(t *testing.T, sql string) []editor.CompletionItem {
	t.Helper()
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, sql)
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	return items
}

// A select list's aliases in ORDER BY. Which are legal where was run on SQL
// Server 2016 and 2025.
func TestCompletionOrderByAliases(t *testing.T) {
	for _, c := range []struct {
		sql  string
		want []string // the rows of detail "alias", in order
	}{
		{"SELECT Id * 2 AS dbl, Name one FROM dbo.Customers ORDER BY |", []string{"dbl", "one"}},
		{"SELECT Id * 2 AS dbl, Name one FROM dbo.Customers ORDER BY d|", []string{"dbl"}},
		{"SELECT Id * 2 AS dbl FROM dbo.Customers ORDER BY [d|", []string{"dbl"}},
		{"SELECT Id * 2 AS dbl FROM dbo.Customers ORDER BY [d|]", []string{"dbl"}},
		{"SELECT dbl = Id * 2 FROM dbo.Customers ORDER BY |", []string{"dbl"}},
		{"SELECT [my col] = Id FROM dbo.Customers ORDER BY |", []string{"my col"}},
		{"SELECT Id AS one FROM dbo.Customers ORDER BY Name + 'x' DESC, |", []string{"one"}},
		{"SELECT Id AS one FROM dbo.Customers ORDER BY LEFT(Name, 2), ((|", []string{"one"}},
		{"SELECT Id AS one FROM dbo.Customers ORDER BY o| DESC OFFSET 1 ROWS", []string{"one"}},
		{"SELECT Id AS one FROM dbo.Customers ORDER BY o|, Name", []string{"one"}},
		{"SELECT Id AS one FROM dbo.Customers ORDER BY o| FOR XML PATH", []string{"one"}},
		{"SELECT COUNT(*) AS n FROM dbo.Customers GROUP BY Name ORDER BY |", []string{"n"}},
		{"SELECT * FROM (SELECT TOP 1 Id AS one FROM dbo.Customers ORDER BY |) q", []string{"one"}},
		{"(SELECT Id AS one FROM dbo.Customers) ORDER BY |", []string{"one"}},
		{"INSERT INTO dbo.Orders SELECT Id AS one FROM dbo.Customers ORDER BY |", []string{"one"}},
		{"SELECT 1 AS one ORDER BY |", []string{"one"}},

		// A name a column has is offered once, as the column.
		{"SELECT LEFT(Name, 2) AS Name FROM dbo.Customers ORDER BY |", nil},
		// No alias: an expression the tokens read as one.
		{"SELECT Id * 2, Id + Name FROM dbo.Customers ORDER BY |", nil},
		{"SELECT CASE WHEN Id = 1 THEN 1 ELSE 0 END FROM dbo.Customers ORDER BY |", nil},

		// Everywhere else reads columns alone.
		{"SELECT Id AS one FROM dbo.Customers ORDER BY Id + |", nil},
		{"SELECT Id AS one FROM dbo.Customers ORDER BY 'x' + |", nil},
		{"SELECT Id AS one FROM dbo.Customers ORDER BY -|", nil},
		{"SELECT Id AS one FROM dbo.Customers ORDER BY o| + 1", nil},
		{"SELECT Id AS one FROM dbo.Customers ORDER BY o| COLLATE Latin1_General_BIN", nil},
		{"SELECT Id AS one FROM dbo.Customers ORDER BY ABS(|", nil},
		{"SELECT Id AS one FROM dbo.Customers ORDER BY (Name, |", nil},
		{"SELECT Id AS one FROM dbo.Customers ORDER BY CASE WHEN |", nil},
		{"SELECT Id AS one FROM dbo.Customers ORDER BY c.|", nil},
		{"SELECT Id AS one FROM dbo.Customers ORDER BY Id OFFSET |", nil},
		{"SELECT Id AS one FROM dbo.Customers ORDER BY Id OPTION (MAXDOP 1), |", nil},
		{"SELECT Id AS one, ROW_NUMBER() OVER (ORDER BY |) FROM dbo.Customers", nil},
		{"SELECT Id AS one FROM dbo.Customers ORDER BY ROW_NUMBER() OVER (ORDER BY |)", nil},
		{"SELECT Id AS one, STRING_AGG(Name, ',') WITHIN GROUP (ORDER BY |) FROM dbo.Customers", nil},
		{"SELECT Id AS one FROM dbo.Customers GROUP BY |", nil},
		{"SELECT Id AS one FROM dbo.Customers WHERE |", nil},
		{"SELECT Id AS one FROM dbo.Customers WHERE EXISTS (SELECT TOP 1 1 FROM dbo.Orders ORDER BY |)", nil},
	} {
		var got []string
		for _, it := range orderByItems(t, c.sql) {
			if it.Detail == selectAliasDetail {
				got = append(got, it.Label)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: aliases %q, want %q", c.sql, got, c.want)
		}
	}
	items := orderByItems(t, "SELECT Id AS [My Id] FROM dbo.Customers ORDER BY |")
	if !containsLabel(items, "Name") {
		t.Errorf("the columns are gone: %q", labels(items))
	}
	i := slices.IndexFunc(items, func(it editor.CompletionItem) bool { return it.Label == "My Id" })
	if i < 0 || items[i].Text != "[My Id]" {
		t.Errorf("My Id is not offered quoted: %q", labels(items))
	}
}

// A set operation's ORDER BY takes its first branch's names and nothing else.
func TestCompletionSetOperationOrderBy(t *testing.T) {
	for _, c := range []struct {
		sql  string
		want []string
	}{
		{"SELECT Id AS one, Name FROM dbo.Customers UNION SELECT Id, Total AS s FROM dbo.Orders ORDER BY |", []string{"Name", "one"}},
		{"SELECT Id FROM dbo.Customers UNION ALL SELECT 1 EXCEPT SELECT Total FROM dbo.Orders ORDER BY |", []string{"Id"}},
		{"SELECT * FROM dbo.Customers UNION ALL SELECT 1, 'a', 'b' ORDER BY Id, n|", []string{"Name"}},
		{"SELECT one = Id, Id * 2 FROM dbo.Customers INTERSECT SELECT 1, 2 ORDER BY |", []string{"one"}},
		{"(SELECT Id AS one FROM dbo.Customers) UNION (SELECT Total FROM dbo.Orders) ORDER BY |", []string{"one"}},
		{"(SELECT Id AS one FROM dbo.Customers UNION SELECT 1) ORDER BY |", []string{"one"}},
		{"WITH c AS (SELECT Email FROM dbo.Customers) SELECT * FROM c UNION SELECT Name FROM dbo.Customers ORDER BY |", []string{"Email"}},
		{"INSERT INTO dbo.Orders SELECT * FROM (SELECT Email FROM dbo.Customers) d UNION SELECT 'a' ORDER BY |", []string{"Email"}},
		{"CREATE TABLE #t (a int);\nSELECT * FROM #t UNION SELECT Id FROM dbo.Customers ORDER BY |", []string{"a"}},
		{"SELECT Id * 2 FROM dbo.Customers UNION SELECT Total FROM dbo.Orders ORDER BY |", nil},
	} {
		if got := labels(orderByItems(t, c.sql)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.sql, got, c.want)
		}
	}
	// A branch's GROUP BY is its own.
	items := orderByItems(t, "SELECT Id AS one FROM dbo.Customers UNION SELECT Total FROM dbo.Orders GROUP BY |")
	if containsLabel(items, "one") || !containsLabel(items, "Total") {
		t.Errorf("the second branch's GROUP BY: %q", labels(items))
	}
}

// A column list after an alias. Which sources take one was run on SQL Server
// 2016 and 2025: a table and a table-valued function do not.
func TestCompletionColumnAliasLists(t *testing.T) {
	for _, c := range []struct {
		sql  string
		want []string // "label detail"
	}{
		{"SELECT v.| FROM (VALUES (1, 2)) AS v(x, y)", []string{"x column", "y column"}},
		{"SELECT v.| FROM (VALUES (1, 2)) v (x, [a b])", []string{"a b column", "x column"}},
		{"SELECT v.| FROM (SELECT Id, Name FROM dbo.Customers) AS v(x, y)", []string{"x int, not null", "y nvarchar(50), not null"}},
		{"SELECT v.| FROM (SELECT 1, Id FROM dbo.Customers) AS v(x, y)", []string{"x column", "y int, not null"}},
		{"SELECT w.| FROM (VALUES (1)) v(x), (VALUES (2)) w(z)", []string{"z column"}},
		{"SELECT o.| FROM (VALUES (1)) v(x) JOIN (VALUES (2)) o(z) ON v.x = o.z", []string{"z column"}},
		{"SELECT v.| FROM dbo.Customers c CROSS APPLY (SELECT c.Id) v(x)", []string{"x column"}},
		{"SELECT n.| FROM (SELECT 1) q(d) CROSS APPLY q.d.nodes('/a') AS n(c)", []string{"c column"}},
		{"SELECT r.| FROM OPENROWSET(BULK 'f', FORMAT = 'CSV') WITH (a int) AS r(b)", []string{"b int"}},
		{"SELECT p.| FROM (SELECT Id, Name FROM dbo.Customers) s(m, n) PIVOT (MAX(n) FOR m IN ([1], [2])) AS p", []string{"1 nvarchar(50)", "2 nvarchar(50)"}},
		{"SELECT * INTO #t FROM (VALUES (1)) v(x);\nSELECT t.| FROM #t t", []string{"x column"}},
		// A legacy hint names no column, and does not end the FROM list.
		{"SELECT c.Na| FROM dbo.Customers c (NOLOCK), dbo.Orders o", []string{"Name nvarchar(50), not null"}},
		{"SELECT o.To| FROM dbo.Customers c (NOLOCK), dbo.Orders o", []string{"Total decimal(18,2), not null", "CustomerId int, not null"}},
	} {
		var got []string
		for _, it := range orderByItems(t, c.sql) {
			got = append(got, it.Label+" "+it.Detail)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.sql, got, c.want)
		}
	}
	if items := orderByItems(t, "SELECT | FROM (VALUES (1, 2)) AS v(x, y)"); !containsLabel(items, "x") || containsLabel(items, "dbo.Customers") {
		t.Errorf("an unqualified select list: %q", labels(items))
	}
	if items := orderByItems(t, "SELECT *| FROM (VALUES (1, 2)) AS v(x, y)"); len(items) == 0 || items[0].Text != "x, y" {
		t.Errorf("the star expands to %+v", items)
	}
}
