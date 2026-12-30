package tui

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// linesAndCursor splits s (which must contain exactly one '|' cursor marker)
// into Editor-shaped [][]rune lines plus the (row, col) the marker occupied,
// so a completion test can be written as one readable string.
func linesAndCursor(t *testing.T, s string) (lines [][]rune, row, col int) {
	t.Helper()
	marker := strings.IndexByte(s, '|')
	if marker < 0 {
		t.Fatalf("test SQL %q has no | cursor marker", s)
	}
	s = s[:marker] + s[marker+1:]
	parts := strings.Split(s, "\n")
	lines = make([][]rune, len(parts))
	for i, p := range parts {
		lines[i] = []rune(p)
	}
	offset := marker
	for r, p := range parts {
		if offset <= len(p) {
			return lines, r, offset
		}
		offset -= len(p) + 1
	}
	return lines, len(parts) - 1, len(parts[len(parts)-1])
}

// newTestQueryPanelWithInventory builds a QueryPanel wired to a fake open
// connection and a hand-filled, already-loaded completionInventory — no
// database, no goroutine, matching every other pure-function test here.
func newTestQueryPanelWithInventory(t testing.TB, database string, objects []gosmo.CatalogObject) *QueryPanel {
	t.Helper()
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	sc := addTestConn(a, "testserver")
	qp.conn = sc
	qp.database = database

	cat := &gosmo.Catalog{Objects: objects}
	seen := map[string]bool{}
	for _, o := range objects {
		if !seen[o.Schema] {
			seen[o.Schema] = true
			cat.Schemas = append(cat.Schemas, o.Schema)
		}
	}
	sort.Strings(cat.Schemas)

	key := completionInventoryKey(sc.Opts, database)
	a.completion.inventories = map[string]*completionInventory{key: newCompletionInventory(cat)}

	// Seed an already-loaded (empty) sys-schema inventory too: like the
	// per-database one above, this keeps ensureSysCompletionInventory from
	// finding its key absent and starting a real background load against the
	// fake connection's nil gosmo.Server, which would panic.
	sysKey := sysCompletionInventoryKey(sc.Opts)
	a.completion.sysInventories = map[string]*completionInventory{sysKey: newCompletionInventory(&gosmo.Catalog{})}
	// And an already-loaded database directory listing only this database,
	// for the same reason: an unresolved qualifier asks it whether the name
	// is a database.
	dir := &completionDirectory{byName: newNameMap[directoryEntry]("")}
	dir.byName.Set(database, directoryEntry{name: database, state: "ONLINE"})
	a.completion.directories = map[string]*completionDirectory{sysKey: dir}
	// And an empty linked-server list: an unresolved qualifier asks it last.
	a.completion.linked = map[string]*linkedDirectory{sysKey: {byName: map[string]*linkedServer{}}}
	// And the schemas DROP SCHEMA asks for.
	a.completion.security = map[string]*securityInventory{securityInventoryKey(sc, database, "schemas"): {}}
	return qp
}

func TestSQLBuiltinTVFAliases(t *testing.T) {
	for _, marked := range []string{
		"SELECT * FROM dbo.Customers CROSS APPLY GENERATE_SERIES(1,10) AS g WHERE |",
		"SELECT * FROM dbo.Customers CROSS APPLY GENERATE_SERIES(1,10) AS g WHERE g.|",
		"SELECT g.| FROM GENERATE_SERIES(1,10) AS g",
		"SELECT * FROM dbo.Customers CROSS APPLY STRING_SPLIT(Name, ',') AS g WHERE |",
		"SELECT * FROM dbo.Customers CROSS APPLY STRING_SPLIT(Name, ',') AS g WHERE g.|",
		"SELECT g.| FROM dbo.Customers CROSS APPLY STRING_SPLIT(Name, ',') AS g",
	} {
		t.Run(marked, func(t *testing.T) {
			qp := newTestQueryPanelWithFunctions(t)
			lines, row, col := linesAndCursor(t, marked)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			want := "value"
			if strings.Contains(marked, "WHERE |") {
				want = "g"
			}
			if !containsLabel(items, want) {
				t.Fatalf("missing %s in %v", want, labels(items))
			}
		})
	}
}

func TestSQLStringSplitOrdinalColumns(t *testing.T) {
	for _, tt := range []struct {
		sql     string
		ordinal bool
	}{
		{"SELECT s.| FROM STRING_SPLIT('a,b', ',', 1) s", true},
		{"SELECT * FROM STRING_SPLIT(CONCAT('a', ',b'), ',', 1) s WHERE s.|", true},
		{"SELECT s.| FROM STRING_SPLIT('a,b', ',', 0) s", false},
		{"SELECT s.| FROM STRING_SPLIT('a,b', ',') s", false},
		{"SELECT s.| FROM STRING_SPLIT('a,b', ',', @flag) s", false},
		{"SELECT a.| FROM STRING_SPLIT('a,b', ',', 1) a CROSS JOIN STRING_SPLIT('x,y', ',', 0) b", true},
		{"SELECT b.| FROM STRING_SPLIT('a,b', ',', 1) a CROSS JOIN STRING_SPLIT('x,y', ',', 0) b", false},
		{"WITH x AS (SELECT * FROM STRING_SPLIT('a,b', ',', 1)) SELECT x.| FROM x", true},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithFunctions(t)
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if !containsLabel(items, "value") || containsLabel(items, "ordinal") != tt.ordinal {
				t.Fatalf("columns %v, want value and ordinal=%v", labels(items), tt.ordinal)
			}
			if tt.ordinal && itemDetail(items, "ordinal") != "bigint, not null" {
				t.Fatalf("ordinal type=%q, want bigint, not null", itemDetail(items, "ordinal"))
			}
		})
	}
}

func TestSQLDistinctFromDoesNotIntroduceTable(t *testing.T) {
	for _, predicate := range []string{"IS DISTINCT FROM", "IS NOT DISTINCT FROM"} {
		for _, query := range []string{
			"SELECT | FROM dbo.Orders WHERE CustomerId " + predicate + " Customers",
			"SELECT | FROM dbo.Orders o JOIN dbo.Orders x ON o.CustomerId " + predicate + " Customers",
			"WITH x AS (SELECT * FROM dbo.Orders WHERE CustomerId " + predicate + " Customers) SELECT x.| FROM x",
			"SELECT CASE WHEN CustomerId " + predicate + " Customers THEN Id END AS Id, | FROM dbo.Orders",
		} {
			t.Run(query, func(t *testing.T) {
				objects := testCustomersOrders()
				objects[1].Columns = append(objects[1].Columns, gosmo.CatalogColumn{Name: "Customers", DataType: "int"})
				qp := newTestQueryPanelWithInventory(t, "testdb", objects)
				lines, row, col := linesAndCursor(t, query)
				items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				if containsLabel(items, "Name") || containsLabel(items, "Email") || !containsLabel(items, "Total") {
					t.Fatalf("columns %v, want only Orders columns", labels(items))
				}
			})
		}
	}
}

func TestSQLTruncateTargets(t *testing.T) {
	for _, tt := range []struct{ sql, want, absent string }{
		{"TRUNCATE TABLE |", "dbo.Customers", "dbo.vActiveCustomers"},
		{"TRUNCATE TABLE dbo.|", "dbo.Customers", "dbo.vActiveCustomers"},
		{"TRUNCATE TABLE dbo.v|", "", "dbo.vActiveCustomers"},
		{"CREATE TABLE #stage (Id INT); TRUNCATE TABLE #st|", "#stage", ""},
		{"DECLARE @stage TABLE (Id INT); TRUNCATE TABLE @st|", "", "@stage"},
		{"SELECT * FROM dbo.v|", "dbo.vActiveCustomers", ""},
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

func testCustomersOrders() []gosmo.CatalogObject {
	return []gosmo.CatalogObject{
		{
			ObjectID: 1, Schema: "dbo", Name: "Customers", Type: gosmo.CatalogTable,
			Columns: []gosmo.CatalogColumn{
				{Name: "Id", DataType: "int", IsNullable: false},
				{Name: "Name", DataType: "nvarchar", MaxLength: 100, IsNullable: false},
				{Name: "Email", DataType: "varchar", MaxLength: 200, IsNullable: true},
			},
		},
		{
			ObjectID: 2, Schema: "dbo", Name: "Orders", Type: gosmo.CatalogTable,
			Columns: []gosmo.CatalogColumn{
				{Name: "Id", DataType: "int", IsNullable: false},
				{Name: "CustomerId", DataType: "int", IsNullable: false},
				{Name: "Total", DataType: "decimal", Precision: 18, Scale: 2, IsNullable: false},
			},
		},
		{
			ObjectID: 3, Schema: "dbo", Name: "vActiveCustomers", Type: gosmo.CatalogView,
			Columns: []gosmo.CatalogColumn{{Name: "Id", DataType: "int"}},
		},
		{
			ObjectID: 4, Schema: "sales", Name: "Region", Type: gosmo.CatalogTable,
			Columns: []gosmo.CatalogColumn{{Name: "Code", DataType: "char", MaxLength: 2}},
		},
	}
}

func labels(items []editor.CompletionItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Label
	}
	return out
}

// completionReq packages a test's (lines, row, col) the way Editor packages a
// real one. Text is left zero: these tests drive the provider directly, so
// there is no document to identify, and a zero TextRevision is the "cannot
// justify a resume" case — the provider answers from a full scan, which is
// what every expectation here is written against.
func completionReq(lines [][]rune, row, col int) editor.CompletionRequest {
	return editor.CompletionRequest{Lines: lines, Row: row, Col: col}
}

func containsLabel(items []editor.CompletionItem, label string) bool {
	for _, it := range items {
		if it.Label == label {
			return true
		}
	}
	return false
}

func TestSQLCompletionAfterFromOffersSchemasTablesViews(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT * FROM |")

	items, from := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if from != col {
		t.Errorf("replaceFrom = %d, want %d (nothing typed yet)", from, col)
	}
	for _, want := range []string{"dbo", "sales", "dbo.Customers", "dbo.Orders", "dbo.vActiveCustomers"} {
		if !containsLabel(items, want) {
			t.Errorf("items %v missing %q", labels(items), want)
		}
	}
}

func TestSQLCompletionAfterSchemaDotOffersSchemaMembers(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT * FROM dbo.|")

	items, from := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	wantFrom := len([]rune("SELECT * FROM dbo."))
	if from != wantFrom {
		t.Errorf("replaceFrom = %d, want %d", from, wantFrom)
	}
	for _, want := range []string{"dbo.Customers", "dbo.Orders", "dbo.vActiveCustomers"} {
		if !containsLabel(items, want) {
			t.Errorf("items %v missing %q", labels(items), want)
		}
	}
	if containsLabel(items, "sales.Region") {
		t.Errorf("items %v should not include a different schema's table", labels(items))
	}
}

func TestSQLCompletionAliasDotWithASOffersColumns(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT * FROM dbo.Customers AS c WHERE c.|")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	for _, want := range []string{"Id", "Name", "Email"} {
		if !containsLabel(items, want) {
			t.Errorf("items %v missing column %q", labels(items), want)
		}
	}
	if containsLabel(items, "CustomerId") {
		t.Errorf("items %v should not include Orders' column", labels(items))
	}
}

func TestSQLCompletionAliasDotWithoutASOffersColumns(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT * FROM dbo.Customers c WHERE c.|")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "Name") {
		t.Errorf("items %v missing Name (bare alias without AS)", labels(items))
	}
}

func TestSQLCompletionUnqualifiedTableNameAsAlias(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT * FROM dbo.Customers WHERE Customers.|")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "Email") {
		t.Errorf("items %v missing Email (table's own name used as qualifier)", labels(items))
	}
}

func TestSQLCompletionSuppressedInsideStringLiteral(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT * FROM dbo.Customers WHERE Name = 'foo|bar'")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if len(items) != 0 {
		t.Errorf("items = %v, want none inside a string literal", labels(items))
	}
}

func TestSQLCompletionSuppressedInsideLineComment(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT * FROM dbo.Customers -- note foo|")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if len(items) != 0 {
		t.Errorf("items = %v, want none inside a line comment", labels(items))
	}
}

func TestSQLCompletionSuppressedInsideBlockComment(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT * FROM dbo.Customers /* foo|bar */")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if len(items) != 0 {
		t.Errorf("items = %v, want none inside a block comment", labels(items))
	}
}

func TestSQLCompletionColumnContextFallsBackToObjectListWhenNothingInScope(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT |")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "dbo.Customers") {
		t.Errorf("items %v want the object list when no FROM has been typed yet", labels(items))
	}
}

func TestSQLCompletionJoinUnionsColumnsAndOffersQualifiers(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t,
		"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId WHERE |")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	for _, want := range []string{"c", "o", "Name", "CustomerId", "Total"} {
		if !containsLabel(items, want) {
			t.Errorf("items %v missing %q", labels(items), want)
		}
	}
	idCount := 0
	for _, it := range items {
		if it.Label == "Id" {
			idCount++
		}
	}
	if idCount != 1 {
		t.Errorf("Id appeared %d times, want 1 (deduplicated across joined tables)", idCount)
	}
}

func TestSQLCompletionUnresolvedQualifierReturnsNothing(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT zz.| FROM dbo.Customers c")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if len(items) != 0 {
		t.Errorf("items = %v, want none for an unresolvable qualifier", labels(items))
	}
}

func TestSQLCompletionStatementScopedBySemicolon(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t,
		"SELECT * FROM dbo.Orders AS o WHERE o.Id = 1;\nSELECT o.|")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if len(items) != 0 {
		t.Errorf("items = %v, want none — alias %q from an earlier ';'-separated statement must not leak forward", labels(items), "o")
	}
}

func TestSQLCompletionStatementScopedByGoBatchSeparator(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t,
		"SELECT * FROM dbo.Orders AS o\nGO\nSELECT o.|")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if len(items) != 0 {
		t.Errorf("items = %v, want none — alias %q from an earlier GO-separated batch must not leak forward", labels(items), "o")
	}
}

// ---------------------------------------------------------------------------
// DML-keyword statement boundaries: statements stacked with no ';' between
// them (SSMS never requires one) must not bleed FROM-scope into each other,
// while multi-clause constructs sharing one real statement (UNION, CTEs,
// INSERT...SELECT) must not be split apart.
// ---------------------------------------------------------------------------

func TestSQLCompletionNoSemicolonBetweenStatementsDoesNotLeak(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t,
		"SELECT * FROM dbo.Customers\nSELECT * FROM dbo.Orders\nSELECT |")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if containsLabel(items, "Name") || containsLabel(items, "Total") {
		t.Errorf("items %v should not pick up columns from unrelated statements stacked above with no ';'", labels(items))
	}
	// No FROM of its own -> falls back to the object list, same as
	// TestSQLCompletionColumnContextFallsBackToObjectListWhenNothingInScope.
	if !containsLabel(items, "dbo.Customers") {
		t.Errorf("items %v should fall back to the object list", labels(items))
	}
}

func TestSQLCompletionNoSemicolonBetweenStatementsBackward(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t,
		"SELECT * FROM dbo.Customers c\nSELECT o.|\nFROM dbo.Orders o")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "Total") {
		t.Errorf("items %v missing Orders.Total — this statement's own alias must resolve", labels(items))
	}
	if containsLabel(items, "Name") {
		t.Errorf("items %v should not pick up Customers' Name from the unrelated statement above with no ';'", labels(items))
	}
}

func TestSQLCompletionUnionedSelectsShareOneStatement(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t,
		"SELECT Id FROM dbo.Customers\nUNION\nSELECT |\nFROM dbo.Orders")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "Id") {
		t.Errorf("items %v missing Id — a UNION'd SELECT is the same statement, not a new one", labels(items))
	}
}

// CTE alias resolution itself ("FROM cte c" -> cte's columns) is out of scope
// (see the package doc comment) since "cte" isn't a real catalog object, so
// this checks sqlparse.DMLStatementStarts directly rather than round-tripping
// through sqlCompletionCandidates: WITH's main SELECT, after its parenthesized
// CTE body closes, must not be flagged as a second statement.
func TestDMLStatementStartsWithClauseMainSelectNotSplit(t *testing.T) {
	buf := []rune("WITH cte AS (SELECT Id FROM dbo.Customers) SELECT * FROM cte")
	tokens, _, _, _ := sqlparse.TokenizeRange(buf, 0, len(buf), false)
	starts := sqlparse.DMLStatementStarts(tokens)
	if len(starts) != 1 {
		t.Fatalf("sqlparse.DMLStatementStarts = %v, want exactly 1 (WITH itself; its own main SELECT is not a new statement)", starts)
	}
}

func TestDMLStatementStartsUnionChainIsOneStatement(t *testing.T) {
	buf := []rune("SELECT Id FROM A UNION ALL SELECT Id FROM B EXCEPT SELECT Id FROM C")
	tokens, _, _, _ := sqlparse.TokenizeRange(buf, 0, len(buf), false)
	starts := sqlparse.DMLStatementStarts(tokens)
	if len(starts) != 1 {
		t.Fatalf("sqlparse.DMLStatementStarts = %v, want exactly 1 — UNION ALL/EXCEPT chain a SELECT onto the same statement", starts)
	}
}

func TestDMLStatementStartsSubqueryNotCountedAsStatement(t *testing.T) {
	buf := []rune("SELECT * FROM A WHERE Id IN (SELECT Id FROM B)")
	tokens, _, _, _ := sqlparse.TokenizeRange(buf, 0, len(buf), false)
	starts := sqlparse.DMLStatementStarts(tokens)
	if len(starts) != 1 {
		t.Fatalf("sqlparse.DMLStatementStarts = %v, want exactly 1 — a parenthesized subquery's SELECT is not a new statement", starts)
	}
}

func TestDMLStatementStartsBackToBackWithoutSemicolon(t *testing.T) {
	buf := []rune("SELECT * FROM A SELECT * FROM B")
	tokens, _, _, _ := sqlparse.TokenizeRange(buf, 0, len(buf), false)
	starts := sqlparse.DMLStatementStarts(tokens)
	if len(starts) != 2 {
		t.Fatalf("sqlparse.DMLStatementStarts = %v, want exactly 2 — two SELECTs with no ';' and no UNION between them are two statements", starts)
	}
}

func TestSQLCompletionInsertSelectSharesOneStatement(t *testing.T) {
	objects := []gosmo.CatalogObject{
		{ObjectID: 1, Schema: "dbo", Name: "Archive", Type: gosmo.CatalogTable,
			Columns: []gosmo.CatalogColumn{{Name: "Id", DataType: "int"}}},
		{ObjectID: 2, Schema: "dbo", Name: "Source", Type: gosmo.CatalogTable,
			Columns: []gosmo.CatalogColumn{{Name: "SrcId", DataType: "int"}}},
	}
	qp := newTestQueryPanelWithInventory(t, "testdb", objects)
	lines, row, col := linesAndCursor(t, "INSERT INTO dbo.Archive\nSELECT |\nFROM dbo.Source")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "SrcId") {
		t.Errorf("items %v missing SrcId — INSERT...SELECT is one statement, not two", labels(items))
	}
}

func TestSQLCompletionInsertValuesThenNewStatement(t *testing.T) {
	objects := []gosmo.CatalogObject{
		{ObjectID: 1, Schema: "dbo", Name: "Archive", Type: gosmo.CatalogTable,
			Columns: []gosmo.CatalogColumn{{Name: "Id", DataType: "int"}}},
		{ObjectID: 2, Schema: "dbo", Name: "Source", Type: gosmo.CatalogTable,
			Columns: []gosmo.CatalogColumn{{Name: "SrcId", DataType: "int"}}},
	}
	qp := newTestQueryPanelWithInventory(t, "testdb", objects)
	lines, row, col := linesAndCursor(t,
		"INSERT INTO dbo.Archive VALUES (1)\nSELECT s.|\nFROM dbo.Source s")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "SrcId") {
		t.Errorf("items %v missing SrcId — this SELECT's own alias must resolve", labels(items))
	}
}

// ---------------------------------------------------------------------------
// Whole-statement FROM-scope: a table/alias typed after the cursor ("SELECT |
// FROM Customers c", the usual order of writing a query) must resolve as well
// as one typed above the cursor.
// ---------------------------------------------------------------------------

func TestSQLCompletionColumnContextWhenFromTypedAfterCursor(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT |\nFROM dbo.Customers c")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	for _, want := range []string{"Id", "Name", "Email", "c"} {
		if !containsLabel(items, want) {
			t.Errorf("items %v missing %q", labels(items), want)
		}
	}
	if containsLabel(items, "dbo.Customers") {
		t.Errorf("items %v should show column context, not the object list, once FROM is typed later in the statement", labels(items))
	}
}

func TestSQLCompletionFromFirst(t *testing.T) {
	for _, tc := range []struct {
		sql, want, absent string
	}{
		{"FROM dbo.Customers c SELECT |", "Name", "dbo.Customers"},
		{"FROM dbo.Customers c JOIN dbo.Orders o ON c.Id = o.CustomerId SELECT o.|", "Total", "Name"},
		{"FROM dbo.Customers c CROSS APPLY (SELECT Total FROM dbo.Orders) x SELECT x.|", "Total", "Name"},
		{"FROM dbo.Customers c OUTER APPLY (SELECT Total FROM dbo.Orders) x SELECT x.|", "Total", "Name"},
		{"WITH c AS (FROM dbo.Customers SELECT Name) FROM c SELECT |", "Name", "Email"},
		{"FROM (FROM dbo.Customers SELECT Name) d SELECT d.|", "Name", "Email"},
		{"FROM dbo.Customers SELECT Id UNION ALL FROM dbo.Orders o SELECT o.|", "Total", "Name"},
		{"SELECT * FROM dbo.Customers WHERE EXISTS (FROM dbo.Orders SELECT |)", "Total", "Name"},
		{"WITH c AS (FROM dbo.Customers) FROM c SELECT |", "Email", "dbo.Customers"},
		{"FROM dbo.Customers SELECT Name ORDER BY ALL DESC\nSELECT |", "dbo.Customers", "Name"},
		{"FROM dbo.Customers WHERE Id > 0\nSELECT |", "dbo.Customers", "Name"},
		{"FROM dbo.Customers SELECT Name\nFROM dbo.Orders SELECT |", "Total", "Name"},
		{"SELECT Name FROM dbo.Customers\nFROM dbo.Orders SELECT |", "Total", "Name"},
		{"FROM dbo.Customers SELECT Name UNION SELECT Id FROM dbo.Customers\nFROM dbo.Orders SELECT |", "Total", "Name"},
		{"WITH c AS (FROM dbo.Customers SELECT Name WINDOW w AS (ORDER BY Id)) SELECT c.| FROM c", "Name", "Email"},
		{"FROM dbo.Customers WINDOW w AS (ORDER BY Id) QUALIFY Customers.|", "Name", "dbo.Customers"},
		{"FROM dbo.Customers WINDOW w AS (ORDER BY |)", "Name", "dbo.Customers"},
		{"FROM dbo.Customers window SELECT window.|", "Name", "dbo.Customers"},
		{"INSERT INTO dbo.Customers (Id) VALUES (1)\nFROM dbo.Orders SELECT |", "Total", "Name"},
		{"INSERT INTO dbo.Customers EXEC p\nFROM dbo.Orders SELECT |", "Total", "Name"},
		{"FROM dbo.Customers c JOIN dbo.Orders o ON c.Id IS DISTINCT FROM o.CustomerId SELECT o.|", "Total", "Name"},
		{"FROM dbo.Customers c JOIN dbo.Orders o ON c.Id IS NOT DISTINCT FROM o.CustomerId SELECT o.|", "Total", "Name"},
	} {
		t.Run(tc.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, tc.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if !containsLabel(items, tc.want) || containsLabel(items, tc.absent) {
				t.Errorf("items %v: want %q and no %q", labels(items), tc.want, tc.absent)
			}
		})
	}
}

// What a nested query reads of the queries around it, and what each side of a
// parenthesised join or a MERGE's WHEN clauses can name.
func TestSQLCompletionNestedScopes(t *testing.T) {
	const merge = "MERGE dbo.Customers t USING dbo.Orders s ON t.Id = s.CustomerId "
	for _, tc := range []struct {
		sql          string
		want, absent []string
	}{
		// APPLY reads its left operand, a derived table the queries around
		// its own; the alias is offered as well as its columns.
		{"SELECT * FROM dbo.Customers outr CROSS APPLY (SELECT outr.| FROM dbo.Orders o) s", []string{"Name", "Email"}, []string{"Total"}},
		{"SELECT * FROM dbo.Customers outr OUTER APPLY (SELECT ou| FROM dbo.Orders o) s", []string{"outr"}, nil},
		{"SELECT * FROM dbo.Customers outr CROSS APPLY (SELECT ou|) s", []string{"outr"}, nil},
		{"SELECT * FROM dbo.Customers outr CROSS APPLY (SELECT 1 a UNION ALL SELECT outr.| FROM dbo.Orders) s", []string{"Name"}, nil},
		{"SELECT * FROM dbo.Customers outr CROSS APPLY (SELECT * FROM (SELECT outr.| FROM dbo.Orders o) i) s", []string{"Name"}, nil},
		{"SELECT (SELECT z FROM (SELECT outr.| AS z FROM dbo.Orders) s) FROM dbo.Customers outr", []string{"Name"}, nil},
		{"SELECT * FROM dbo.Customers outr WHERE EXISTS (SELECT 1 FROM dbo.Orders i WHERE ou|)", []string{"outr"}, nil},
		{"SELECT * FROM dbo.Customers outr JOIN (SELECT ou| FROM dbo.Orders o) s ON 1 = 1", nil, []string{"outr"}},
		{"SELECT * FROM dbo.Orders o CROSS APPLY (SELECT late.| FROM dbo.Orders) s JOIN dbo.Customers late ON 1 = 1", nil, []string{"Name"}},
		{"SELECT * FROM dbo.Customers outr, dbo.Orders b CROSS APPLY (SELECT ou|) s", nil, []string{"outr"}},
		{"SELECT * FROM dbo.Customers outr JOIN dbo.Orders b CROSS APPLY (SELECT ou|) s ON 1 = 1", nil, []string{"outr"}},
		{"SELECT * FROM dbo.Customers outr JOIN (dbo.Orders b CROSS APPLY (SELECT ou|) s) ON 1 = 1", nil, []string{"outr"}},
		{"SELECT * FROM dbo.Customers outr JOIN dbo.Orders b ON 1 = 1 CROSS APPLY (SELECT ou|) s", []string{"outr"}, nil},
		{"SELECT * FROM dbo.Customers outr CROSS JOIN dbo.Orders b CROSS APPLY (SELECT ou|) s", []string{"outr"}, nil},
		{"SELECT * FROM dbo.Orders a CROSS APPLY (SELECT 1 q) outr CROSS APPLY (SELECT outr.|) s", []string{"q"}, nil},
		{"SELECT * FROM (dbo.Customers outr JOIN dbo.Orders b ON 1 = 1) CROSS APPLY (SELECT ou|) s", []string{"outr"}, nil},
		{"WITH c AS (SELECT ou| FROM dbo.Orders o) SELECT * FROM dbo.Customers outr", nil, []string{"outr"}},

		{"SELECT * FROM (dbo.Customers c JOIN dbo.Orders o ON c.|)", []string{"Name"}, []string{"Total"}},
		{"SELECT * FROM (dbo.Customers c JOIN dbo.Orders o ON c.|", []string{"Name"}, []string{"Total"}},
		{"SELECT * FROM (dbo.Customers c JOIN dbo.Orders o ON c.| WHERE c.Id = 1", []string{"Name"}, []string{"Total"}},
		{"SELECT * FROM (dbo.Customers c JOIN dbo.Orders o ON |)", []string{"Name", "Total", "c", "o"}, nil},
		{"SELECT * FROM (dbo.Customers c JOIN |)", []string{"dbo.Orders"}, []string{"Name"}},
		{"SELECT * FROM (dbo.Cu|)", []string{"dbo.Customers"}, nil},
		{"SELECT * FROM (S|)", []string{"SELECT", "sales"}, nil},
		{"SELECT * FROM dbo.Orders o JOIN (se|", []string{"SELECT"}, nil},
		{"SELECT * FROM (dbo.Customers c JOIN dbo.Orders o |", []string{"ON"}, []string{"dbo.Orders"}},
		{"SELECT * FROM ((dbo.Customers c JOIN dbo.Orders o ON 1 = 1) JOIN dbo.Orders x |", []string{"ON"}, []string{"dbo.Orders"}},
		{"SELECT * FROM ((SELECT Id AS a FROM dbo.Orders) a JOIN dbo.Customers c ON a.|)", []string{"a"}, []string{"Name"}},
		{"SELECT * FROM ((SELECT Id AS a FROM dbo.Orders) a JOIN dbo.Customers c ON c.|)", []string{"Name"}, nil},
		{"SELECT c.| FROM (dbo.Customers c JOIN dbo.Orders o ON 1 = 1) JOIN dbo.Orders x ON 1 = 1", []string{"Name"}, []string{"Total"}},
		{"SELECT * FROM (dbo.Customers c JOIN dbo.Orders o ON 1 = 1) WHERE o.|", []string{"Total"}, []string{"Name"}},
		{"SELECT * FROM (dbo.Customers c JOIN dbo.Orders o ON EXISTS (SELECT c.|))", []string{"Name"}, nil},

		{merge + "WHEN NOT MATCHED THEN INSERT (|", []string{"Name", "Email"}, []string{"Total", "CustomerId", "s"}},
		{merge + "WHEN NOT MATCHED THEN INSERT (|) VALUES (s.Id)", []string{"Name"}, []string{"Total"}},
		{merge + "WHEN NOT MATCHED THEN INSERT (Id) VALUES (|", []string{"Total", "s"}, []string{"Name", "t"}},
		{merge + "WHEN NOT MATCHED THEN INSERT (Id) VALUES ((SELECT t|))", nil, []string{"t"}},
		{merge + "WHEN NOT MATCHED BY TARGET AND |", []string{"Total", "s"}, []string{"Name", "t"}},
		{merge + "WHEN NOT MATCHED BY SOURCE AND |", []string{"Name", "t"}, []string{"Total", "s"}},
		{merge + "WHEN NOT MATCHED BY SOURCE THEN DELETE WHEN MATCHED AND |", []string{"Name", "Total", "t", "s"}, nil},
		{merge + "WHEN NOT MATCHED THEN INSERT (Id) VALUES (1) OUTPUT s.|", []string{"Total"}, []string{"Name"}},
		{merge + "WHEN NOT MATCHED BY SOURCE THEN UPDATE SET Name = 'x' OUTPUT s.|", []string{"Total"}, []string{"Name"}},
	} {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		lines, row, col := linesAndCursor(t, tc.sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		for _, w := range tc.want {
			if !containsLabel(items, w) {
				t.Errorf("%s:\n missing %q in %d items %.300q", tc.sql, w, len(items), labels(items))
			}
		}
		for _, w := range tc.absent {
			if containsLabel(items, w) {
				t.Errorf("%s:\n offers %q", tc.sql, w)
			}
		}
	}
}

// WITHIN GROUP's GROUP is part of its item: read as the clause it ended the
// select list, losing the item's alias and every column after it.
func TestSQLCompletionWithinGroupInSelectList(t *testing.T) {
	const agg = "STRING_AGG(Name, ',') WITHIN GROUP (ORDER BY Name)"
	for _, tc := range []struct {
		sql  string
		want []string
	}{
		{"SELECT d.| FROM (SELECT " + agg + " AS agg, Id FROM dbo.Customers) d", []string{"Id", "agg"}},
		{"SELECT d.| FROM (SELECT Id, " + agg + " agg, Email FROM dbo.Customers) d", []string{"Email", "Id", "agg"}},
		{"SELECT d.| FROM (SELECT " + agg + ", Id FROM dbo.Customers) d", []string{"Id"}},
		{"SELECT d.| FROM (SELECT Id, PERCENTILE_CONT(0.5) within group (ORDER BY Id) OVER (PARTITION BY Name) AS med, Name FROM dbo.Customers) d", []string{"Id", "Name", "med"}},
		{"WITH c AS (SELECT " + agg + " AS agg, Id FROM dbo.Customers GROUP BY Id) SELECT c.| FROM c", []string{"Id", "agg"}},
		// Still the clause.
		{"SELECT d.| FROM (SELECT COUNT(*) within GROUP BY Id) d", []string{"within"}},
	} {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		lines, row, col := linesAndCursor(t, tc.sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		got := labels(items)
		slices.Sort(got)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s:\n got %q, want %q", tc.sql, got, tc.want)
		}
	}
}

func TestSQLCompletionAliasDotResolvesWhenFromTypedAfterCursor(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT c.|\nFROM dbo.Customers c")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "Name") {
		t.Errorf("items %v missing Name — alias %q defined later in the statement should still resolve", labels(items), "c")
	}
}

func TestSQLCompletionForwardScanStopsAtSemicolon(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t,
		"SELECT o.| FROM dbo.Customers o;\nSELECT * FROM dbo.Orders o")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "Email") {
		t.Errorf("items %v missing Customers' Email — alias %q should resolve within this statement", labels(items), "o")
	}
	if containsLabel(items, "CustomerId") {
		t.Errorf("items %v should not pick up alias %q from the next ';'-separated statement's Orders FROM", labels(items), "o")
	}
}

func TestSQLCompletionForwardScanStopsAtGoBatchSeparator(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t,
		"SELECT o.|\nGO\nSELECT * FROM dbo.Orders o")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if len(items) != 0 {
		t.Errorf("items = %v, want none — alias %q from a later GO-separated batch must not resolve either", labels(items), "o")
	}
}

// ---------------------------------------------------------------------------
// replaceFrom is a column on the cursor's row. The provider tokenizes a
// flattened whole-buffer copy, but the Editor contract replaces
// [replaceFrom, col) on the cursor's own row and anchors the popup there —
// returning buffer offsets makes a commit append, and the popup draw far right
// of the cursor, on any row after the first.
// ---------------------------------------------------------------------------

func TestSQLCompletionReplaceFromIsCursorRowColumnOnLaterRows(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "-- patients query\nSELECT * FROM Cus|")

	items, from := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "dbo.Customers") {
		t.Fatalf("items %v missing dbo.Customers", labels(items))
	}
	if want := col - len("Cus"); from != want {
		t.Errorf("replaceFrom = %d, want %d (a column on the cursor's row, not a buffer offset)", from, want)
	}
}

func TestSQLCompletionAliasDotColumnOnLaterRow(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT *\nFROM dbo.Customers c\nWHERE c.Na|")

	items, from := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "Name") {
		t.Fatalf("items %v missing Name", labels(items))
	}
	if want := col - len("Na"); from != want {
		t.Errorf("replaceFrom = %d, want %d", from, want)
	}
}

func TestSQLCompletionKeywordCollidingPrefixStillReplaces(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT * FROM OR|")

	items, from := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "dbo.Orders") {
		t.Fatalf("items %v missing dbo.Orders for prefix \"OR\"", labels(items))
	}
	if want := col - len("OR"); from != want {
		t.Errorf("replaceFrom = %d, want %d — \"OR\" lexes as a keyword but is still the word being typed", from, want)
	}
}

// ---------------------------------------------------------------------------
// Open bracket identifiers: "[Cus|" completes with the whole "[..." span as
// the replaced prefix instead of suppressing like a string literal.
// ---------------------------------------------------------------------------

func TestSQLCompletionInsideOpenBracketIdentifier(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT * FROM [Cus|")

	items, from := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "dbo.Customers") {
		t.Fatalf("items %v missing dbo.Customers for open-bracket prefix", labels(items))
	}
	if want := col - len("[Cus"); from != want {
		t.Errorf("replaceFrom = %d, want %d — the whole \"[Cus\" span gets replaced", from, want)
	}
}

func TestSQLCompletionQualifiedOpenBracket(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT * FROM dbo.[Ord|")

	items, from := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "dbo.Orders") {
		t.Fatalf("items %v missing dbo.Orders after \"dbo.[Ord\"", labels(items))
	}
	if want := col - len("[Ord"); from != want {
		t.Errorf("replaceFrom = %d, want %d", from, want)
	}
}

func TestSQLCompletionOpenBracketNameWithSpace(t *testing.T) {
	objects := []gosmo.CatalogObject{{
		ObjectID: 1, Schema: "dbo", Name: "Order Details", Type: gosmo.CatalogTable,
		Columns: []gosmo.CatalogColumn{{Name: "OrderId", DataType: "int"}},
	}}
	qp := newTestQueryPanelWithInventory(t, "testdb", objects)
	lines, row, col := linesAndCursor(t, "SELECT * FROM [Order De|")

	items, from := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "dbo.Order Details") {
		t.Fatalf("items %v missing dbo.Order Details", labels(items))
	}
	for _, it := range items {
		if it.Label == "dbo.Order Details" && it.Text != "[dbo].[Order Details]" {
			t.Errorf("Text = %q, want %q (needs re-quoting)", it.Text, "[dbo].[Order Details]")
		}
	}
	if want := col - len("[Order De"); from != want {
		t.Errorf("replaceFrom = %d, want %d", from, want)
	}
}

// A typed '[' is kept: the committed name is bracketed even when it needs no
// quoting. Without one, only a name that needs brackets gets them.
func TestSQLCompletionKeepsTypedBracket(t *testing.T) {
	objects := append(testCustomersOrders(), gosmo.CatalogObject{
		ObjectID: 900, Schema: "dbo", Name: "Order Details", Type: gosmo.CatalogTable,
	})
	for _, tt := range []struct{ sql, want string }{
		{"SELECT * FROM [Cust|", "SELECT * FROM [dbo].[Customers]|"},
		{"SELECT * FROM [Cust|]", "SELECT * FROM [dbo].[Customers]|"},
		{"SELECT * FROM [Customers|]", "SELECT * FROM [dbo].[Customers]|"},
		{"SELECT * FROM dbo.[Cust|", "SELECT * FROM dbo.[Customers]|"},
		{"SELECT * FROM dbo.[Customers|] c", "SELECT * FROM dbo.[Customers]| c"},
		{"SELECT * FROM [dbo].Cust|", "SELECT * FROM [dbo].Customers|"},
		{"SELECT * FROM [sal|", "SELECT * FROM [sales].Region|"}, // the schema's popup reopens, and Enter takes its object
		{"SELECT [Na|] FROM dbo.Customers", "SELECT [Name]| FROM dbo.Customers"},
		{"SELECT c.[Na|] FROM dbo.Customers c", "SELECT c.[Name]| FROM dbo.Customers c"},
		{"SELECT [Scalar|", "SELECT [dbo].[ScalarValue](|)"},
		{"CREATE TABLE #tmp (a int); SELECT * FROM [#t|", "CREATE TABLE #tmp (a int); SELECT * FROM [#tmp]|"},
		{"DECLARE @tv TABLE (a int); SELECT * FROM [@t|", "DECLARE @tv TABLE (a int); SELECT * FROM @tv|"},
		{"SELECT * FROM Cust|", "SELECT * FROM dbo.Customers|"},
		{"SELECT * FROM dbo.Order|", "SELECT * FROM dbo.[Order Details]|"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", objects)
			qp.currentInventory().setScalarFunctions([]*gosmo.UserDefinedFunction{{Schema: "dbo", Name: "ScalarValue", FuncType: "FN"}})
			_, row, col := linesAndCursor(t, tt.sql)
			qp.editor.SetText(strings.Replace(tt.sql, "|", "", 1))
			qp.editor.SelectRange(row, col, row, col)
			qp.editor.ClearSelection()
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl))
			if qp.editor.OverlayActive() {
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
			}
			_, wantRow, wantCol := linesAndCursor(t, tt.want)
			gotRow, gotCol := qp.editor.CursorPos()
			if got := qp.editor.Text(); got != strings.Replace(tt.want, "|", "", 1) || gotRow != wantRow || gotCol != wantCol {
				t.Fatalf("completion = %q at %d:%d, want %q", got, gotRow, gotCol, tt.want)
			}
		})
	}
}

// Typed key by key (no Ctrl+Space), Enter before an existing ']' commits rather
// than splitting the name with a newline.
func TestSQLCompletionEnterInsideClosedBracketCommits(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.editor.SetText("SELECT * FROM dbo.[]")
	col := len("SELECT * FROM dbo.[")
	qp.editor.SelectRange(0, col, 0, col)
	qp.editor.ClearSelection()
	for _, r := range "Customers" {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if got, want := qp.editor.Text(), "SELECT * FROM dbo.[Customers]"; got != want {
		t.Fatalf("Text() = %q, want %q", got, want)
	}
}

// Issue #65: an unqualified object candidate shows "dbo.Customers" and must
// insert it, not the bare "Customers".
func TestSQLCompletionUnqualifiedObjectInsertsSchema(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.editor.SetText("SELECT * FROM ")
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
	for _, r := range "Cust" {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if got, want := qp.editor.Text(), "SELECT * FROM dbo.Customers"; got != want {
		t.Fatalf("Text() = %q, want %q", got, want)
	}
}

// A bare name typed in full stays Soft although the commit would add its
// schema: Enter breaks the line, Tab qualifies it.
func TestSQLCompletionExactBareNameEnterIsNewline(t *testing.T) {
	for _, tt := range []struct{ key, want string }{
		{"enter", "SELECT * FROM Customers\n"},
		{"tab", "SELECT * FROM dbo.Customers"},
	} {
		t.Run(tt.key, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			qp.editor.SetText("SELECT * FROM ")
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
			for _, r := range "Customers" {
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
			}
			if !qp.editor.OverlayActive() {
				t.Fatal("popup closed after typing the name")
			}
			key := tcell.KeyEnter
			if tt.key == "tab" {
				key = tcell.KeyTab
			}
			qp.editor.HandleKey(tcell.NewEventKey(key, "", tcell.ModNone))
			if got := qp.editor.Text(); got != tt.want {
				t.Fatalf("Text() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSQLCompletionOpenBracketColumnContextScansForwardPastBracket(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT [N|] FROM dbo.Customers c")

	items, from := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "Name") {
		t.Fatalf("items %v missing Name — FROM after the open bracket must still resolve", labels(items))
	}
	if want := col - len("[N"); from != want {
		t.Errorf("replaceFrom = %d, want %d", from, want)
	}
}

// ---------------------------------------------------------------------------
// sys-schema inventory: server-level, shared across every database.
// ---------------------------------------------------------------------------

func sysCatalogFixture() *gosmo.Catalog {
	return &gosmo.Catalog{
		Schemas: []string{"sys"},
		Objects: []gosmo.CatalogObject{
			{
				ObjectID: 100, Schema: "sys", Name: "objects", Type: gosmo.CatalogView,
				Columns: []gosmo.CatalogColumn{
					{Name: "object_id", DataType: "int"},
					{Name: "name", DataType: "sysname"},
				},
			},
			{
				ObjectID: 101, Schema: "sys", Name: "columns", Type: gosmo.CatalogView,
				Columns: []gosmo.CatalogColumn{{Name: "column_id", DataType: "int"}},
			},
		},
	}
}

func TestSQLCompletionSysSchemaDotOffersSystemCatalogViews(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	sysKey := sysCompletionInventoryKey(qp.conn.Opts)
	cat := sysCatalogFixture()
	cat.Objects = append(cat.Objects, gosmo.CatalogObject{
		ObjectID: 102, Schema: "sys", Name: "query_store_query", Type: gosmo.CatalogView,
		Columns: []gosmo.CatalogColumn{{Name: "query_id", DataType: "bigint"}},
	})
	qp.app.completion.sysInventories[sysKey] = newCompletionInventory(cat)

	for _, tt := range []struct {
		sql  string
		want []string
	}{
		{"SELECT * FROM sys.|", []string{"sys.objects", "sys.columns", "sys.query_store_query"}},
		{"SELECT * FROM sys.query_store_|", []string{"sys.query_store_query"}},
		{"SELECT q.| FROM sys.query_store_query q", []string{"query_id"}},
	} {
		lines, row, col := linesAndCursor(t, tt.sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		for _, want := range tt.want {
			if !containsLabel(items, want) {
				t.Errorf("%s: items %v missing %q", tt.sql, labels(items), want)
			}
		}
	}
}

func TestSQLCompletionSysAllKeywordPrefixResolvesMembers(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	sysKey := sysCompletionInventoryKey(qp.conn.Opts)
	qp.app.completion.sysInventories[sysKey] = newCompletionInventory(&gosmo.Catalog{
		Schemas: []string{"sys"},
		Objects: []gosmo.CatalogObject{
			{ObjectID: 102, Schema: "sys", Name: "all_objects", Type: gosmo.CatalogView},
			{ObjectID: 103, Schema: "sys", Name: "all_columns", Type: gosmo.CatalogView},
		},
	})

	// "all" lexes as the T-SQL keyword ALL — it must still behave as the
	// member prefix being typed after "sys.".
	lines, row, col := linesAndCursor(t, "SELECT * FROM sys.all|")
	items, from := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	for _, want := range []string{"sys.all_objects", "sys.all_columns"} {
		if !containsLabel(items, want) {
			t.Errorf("items %v missing %q", labels(items), want)
		}
	}
	if want := col - len("all"); from != want {
		t.Errorf("replaceFrom = %d, want %d — committing must replace \"all\", not append after it", from, want)
	}
}

func TestRetrySysCompletionInventoryKeepsLoadedSnapshot(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	sysKey := sysCompletionInventoryKey(qp.conn.Opts)
	loaded := qp.app.completion.sysInventories[sysKey]

	qp.app.retrySysCompletionInventory(qp.conn)
	if qp.app.completion.sysInventories[sysKey] != loaded {
		t.Fatal("retrySysCompletionInventory must keep a successfully loaded sys snapshot (only a failed load reloads)")
	}
}

func TestSQLCompletionSysSchemaAliasColumnsResolve(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	sysKey := sysCompletionInventoryKey(qp.conn.Opts)
	qp.app.completion.sysInventories[sysKey] = newCompletionInventory(sysCatalogFixture())

	lines, row, col := linesAndCursor(t, "SELECT o.| FROM sys.objects o")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	for _, want := range []string{"object_id", "name"} {
		if !containsLabel(items, want) {
			t.Errorf("items %v missing sys.objects column %q", labels(items), want)
		}
	}
}

// TestSQLCompletionInformationSchemaViews: SystemCatalog carries
// INFORMATION_SCHEMA's views beside sys's, so the schema completes, its views
// complete after it (whatever its case), and a view's columns resolve.
func TestSQLCompletionInformationSchemaViews(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	sysKey := sysCompletionInventoryKey(qp.conn.Opts)
	cat := sysCatalogFixture()
	cat.Schemas = []string{"INFORMATION_SCHEMA", "sys"}
	cat.Objects = append([]gosmo.CatalogObject{{
		ObjectID: 200, Schema: "INFORMATION_SCHEMA", Name: "TABLES", Type: gosmo.CatalogView,
		Columns: []gosmo.CatalogColumn{
			{Name: "TABLE_SCHEMA", DataType: "nvarchar"},
			{Name: "TABLE_NAME", DataType: "sysname"},
		},
	}}, cat.Objects...)
	qp.app.completion.sysInventories[sysKey] = newCompletionInventory(cat)

	for _, tc := range []struct{ text, want string }{
		{"SELECT * FROM INFO|", "INFORMATION_SCHEMA"},
		{"SELECT * FROM INFORMATION_SCHEMA.|", "INFORMATION_SCHEMA.TABLES"},
		{"SELECT * FROM information_schema.TAB|", "INFORMATION_SCHEMA.TABLES"},
		{"SELECT t.| FROM INFORMATION_SCHEMA.TABLES t", "TABLE_NAME"},
		{"SELECT INFORMATION_SCHEMA.TABLES.| FROM INFORMATION_SCHEMA.TABLES", "TABLE_NAME"},
	} {
		lines, row, col := linesAndCursor(t, tc.text)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		if !containsLabel(items, tc.want) {
			t.Errorf("%q: items %v missing %q", tc.text, labels(items), tc.want)
		}
	}
}

func TestSQLCompletionSysSchemaListedButObjectsNotUnqualified(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	sysKey := sysCompletionInventoryKey(qp.conn.Opts)
	qp.app.completion.sysInventories[sysKey] = newCompletionInventory(sysCatalogFixture())

	lines, row, col := linesAndCursor(t, "SELECT * FROM |")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "sys") {
		t.Errorf("items %v missing %q schema", labels(items), "sys")
	}
	if containsLabel(items, "sys.objects") {
		t.Errorf("items %v should not list sys.* objects unqualified (hundreds of them — too noisy)", labels(items))
	}
}

// ---------------------------------------------------------------------------
// Table-valued functions: a called name resolves to its result columns.
// ---------------------------------------------------------------------------

// newTestQueryPanelWithFunctions is newTestQueryPanelWithInventory plus
// table-valued functions in the database's catalog and the sys one's.
func newTestQueryPanelWithFunctions(t *testing.T) *QueryPanel {
	t.Helper()
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	key := completionInventoryKey(qp.conn.Opts, "testdb")
	cat := qp.app.completion.inventories[key].catalog
	cat.Functions = []gosmo.CatalogObject{{
		ObjectID: 10, Schema: "dbo", Name: "fnOrdersFor", Type: gosmo.CatalogFunction,
		Columns: []gosmo.CatalogColumn{
			{Name: "OrderId", DataType: "int"},
			{Name: "Amount", DataType: "decimal", Precision: 18, Scale: 2},
		},
	}}
	qp.app.completion.inventories[key] = newCompletionInventory(cat)

	sys := sysCatalogFixture()
	sys.Functions = []gosmo.CatalogObject{{
		ObjectID: 110, Schema: "sys", Name: "dm_exec_sql_text", Type: gosmo.CatalogFunction,
		Columns: []gosmo.CatalogColumn{{Name: "dbid", DataType: "smallint"}, {Name: "text", DataType: "nvarchar", MaxLength: -1}},
	}}
	qp.app.completion.sysInventories[sysCompletionInventoryKey(qp.conn.Opts)] = newCompletionInventory(sys)
	return qp
}

func TestSQLCompletionTableValuedFunctionColumns(t *testing.T) {
	qp := newTestQueryPanelWithFunctions(t)
	for _, sql := range []string{
		"SELECT f.| FROM dbo.fnOrdersFor(1) AS f",
		"SELECT f.| FROM fnOrdersFor(@id) f",
		"SELECT * FROM dbo.Customers c CROSS APPLY dbo.fnOrdersFor(c.Id) f WHERE f.|",
	} {
		lines, row, col := linesAndCursor(t, sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		if got, want := labels(items), []string{"Amount", "OrderId"}; !slices.Equal(got, want) {
			t.Errorf("%q: labels = %v, want %v", sql, got, want)
		}
	}
}

func TestSQLCompletionSystemTableValuedFunctionColumns(t *testing.T) {
	qp := newTestQueryPanelWithFunctions(t)
	lines, row, col := linesAndCursor(t, "SELECT s.| FROM dbo.Orders o CROSS APPLY sys.dm_exec_sql_text(o.Id) s")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if got, want := labels(items), []string{"dbid", "text"}; !slices.Equal(got, want) {
		t.Errorf("labels = %v, want %v", got, want)
	}
}

func TestSQLCompletionCatalogTVFSuggestions(t *testing.T) {
	for _, tt := range []struct {
		sql, label string
		want       bool
	}{
		{"SELECT * FROM sys.dm_ex|", "sys.dm_exec_sql_text", true},
		{"SELECT * FROM dbo.Orders o CROSS APPLY sys.dm_ex|", "sys.dm_exec_sql_text", true},
		{"SELECT * FROM dm_ex|", "sys.dm_exec_sql_text", false},
		{"SELECT * FROM dbo.fnOrders|", "dbo.fnOrdersFor", true},
		{"SELECT * FROM fnOrders|", "dbo.fnOrdersFor", true},
		{"SELECT dbo.fnOrders|", "dbo.fnOrdersFor", false},
		{"UPDATE dbo.fnOrders|", "dbo.fnOrdersFor", false},
		{"INSERT INTO dbo.fnOrders|", "dbo.fnOrdersFor", false},
		{"SELECT * FROM dbo.Customers c WHERE dbo.fnOrders|", "dbo.fnOrdersFor", false},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newTestQueryPanelWithFunctions(t)
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if got := containsLabel(items, tt.label); got != tt.want {
				t.Fatalf("%s present=%v, want %v in %v", tt.label, got, tt.want, labels(items))
			}
		})
	}
}

// A function named without its argument list is not a call, and T-SQL has no
// other way to use one in FROM — answering nothing beats offering its columns
// on what is really a typo for a table.
func TestSQLCompletionUncalledFunctionResolvesToNothing(t *testing.T) {
	qp := newTestQueryPanelWithFunctions(t)
	lines, row, col := linesAndCursor(t, "SELECT f.| FROM dbo.fnOrdersFor f")
	if items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col)); len(items) != 0 {
		t.Errorf("items = %v, want none", labels(items))
	}
}

// "t (NOLOCK)" parses exactly like a call; the table must still win.
func TestSQLCompletionLegacyHintStillResolvesTable(t *testing.T) {
	qp := newTestQueryPanelWithFunctions(t)
	lines, row, col := linesAndCursor(t, "SELECT o.| FROM dbo.Orders (NOLOCK) o")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if got, want := labels(items), []string{"CustomerId", "Id", "Total"}; !slices.Equal(got, want) {
		t.Errorf("labels = %v, want %v", got, want)
	}
}

func TestSQLCompletionSysSchemaLoadingShowsPlaceholder(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	sysKey := sysCompletionInventoryKey(qp.conn.Opts)
	qp.app.completion.sysInventories[sysKey] = &completionInventory{loading: true}

	lines, row, col := linesAndCursor(t, "SELECT * FROM sys.|")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if len(items) != 1 || !items[0].Placeholder {
		t.Fatalf("items = %+v, want a single Placeholder row while the sys inventory is still loading", items)
	}
}

func TestSQLCompletionNoConnectionReturnsNothing(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.conn = nil
	lines, row, col := linesAndCursor(t, "SELECT * FROM |")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if len(items) != 0 {
		t.Errorf("items = %v, want none without a connection", labels(items))
	}
}

func TestSQLCompletionDisabledReturnsNothing(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.app.cfg.IntelliSenseDisabled = true
	lines, row, col := linesAndCursor(t, "SELECT * FROM |")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if len(items) != 0 {
		t.Errorf("items = %v, want none while IntelliSense is disabled", labels(items))
	}
}

func TestSQLCompletionLoadingShowsPlaceholder(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	sc := addTestConn(a, "testserver")
	qp.conn = sc
	qp.database = "testdb"
	// Seed a still-loading entry directly: ensureCompletionInventory only
	// starts a background load when the key is absent, and the fake
	// connection's nil gosmo.Server would panic a real load goroutine.
	key := completionInventoryKey(sc.Opts, qp.database)
	a.completion.inventories = map[string]*completionInventory{key: {loading: true}}
	lines, row, col := linesAndCursor(t, "SELECT * FROM |")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if got, want := labels(items), []string{"AI_GENERATE_CHUNKS", "GENERATE_SERIES", "OPENJSON", "OPENROWSET", "REGEXP_MATCHES", "REGEXP_SPLIT_TO_TABLE", "STRING_SPLIT", "VALUES", "VECTOR_SEARCH", loadingCompletionItem.Label}; !slices.Equal(got, want) ||
		!items[len(items)-1].Placeholder {
		t.Fatalf("items = %+v, want built-in TVFs with VALUES among them, then the loading placeholder", items)
	}
}

// ---------------------------------------------------------------------------
// Tokenizer / context-resolution unit tests
// ---------------------------------------------------------------------------

// A column whose name is a reserved keyword commits bracketed. A bare
// User is the USER function: the query runs and every row reads 'dbo'.
// Desc and Plan were missing from the old partial keyword list too.
func TestSQLCompletionBracketsReservedColumnNames(t *testing.T) {
	inv := append(testCustomersOrders(), gosmo.CatalogObject{
		ObjectID: 5, Schema: "dbo", Name: "Audit", Type: gosmo.CatalogTable,
		Columns: []gosmo.CatalogColumn{
			{Name: "User", DataType: "sysname"},
			{Name: "Desc", DataType: "int"},
			{Name: "Plan", DataType: "int"},
			{Name: "Cast", DataType: "int"}, // not reserved: stays bare
		},
	})
	qp := newTestQueryPanelWithInventory(t, "testdb", inv)
	lines, row, col := linesAndCursor(t, "SELECT a.| FROM dbo.Audit a")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	want := map[string]string{"User": "[User]", "Desc": "[Desc]", "Plan": "[Plan]", "Cast": "Cast"}
	for _, it := range items {
		if w, ok := want[it.Label]; ok {
			if it.Text != w {
				t.Errorf("%s commits as %q, want %q", it.Label, it.Text, w)
			}
			delete(want, it.Label)
		}
	}
	if len(want) > 0 {
		t.Errorf("no candidate for %v (items %v)", want, labels(items))
	}
}

func TestFormatColumnType(t *testing.T) {
	cases := []struct {
		name string
		col  gosmo.CatalogColumn
		want string
	}{
		{"varchar with length", gosmo.CatalogColumn{DataType: "varchar", MaxLength: 50, IsNullable: true}, "varchar(50)"},
		{"varchar MAX", gosmo.CatalogColumn{DataType: "varchar", MaxLength: -1, IsNullable: true}, "varchar(MAX)"},
		{"nvarchar halves byte length", gosmo.CatalogColumn{DataType: "nvarchar", MaxLength: 100, IsNullable: true}, "nvarchar(50)"},
		{"decimal precision/scale", gosmo.CatalogColumn{DataType: "decimal", Precision: 18, Scale: 2, IsNullable: true}, "decimal(18,2)"},
		{"not null suffix", gosmo.CatalogColumn{DataType: "int", IsNullable: false}, "int, not null"},
		{"plain int nullable", gosmo.CatalogColumn{DataType: "int", IsNullable: true}, "int"},
		{"untyped synthetic column", gosmo.CatalogColumn{Name: "id"}, "column"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := formatColumnType(c.col); got != c.want {
				t.Errorf("formatColumnType(%+v) = %q, want %q", c.col, got, c.want)
			}
		})
	}
}

func TestTokenizeSQLPrefixReportsBracketStateAndStart(t *testing.T) {
	buf := []rune("SELECT * FROM [Order ")
	_, state, _, quoteStart := sqlparse.TokenizeRange(buf, 0, len(buf), false)
	if state != sqlparse.LexBracket {
		t.Errorf("state = %v, want sqlparse.LexBracket for an unterminated [ ident", state)
	}
	if want := len([]rune("SELECT * FROM ")); quoteStart != want {
		t.Errorf("quoteStart = %d, want %d (the '[' offset)", quoteStart, want)
	}
}

// EXCEPT/INTERSECT are in sqlKeywords and UNION resets
// sqlparse.ParseFromScope's expectRef, so "UNION SELECT Id FROM B" doesn't
// mis-parse the second SELECT's column ("Id") as a table reference.
func TestParseFromScopeResetsAfterUnion(t *testing.T) {
	buf := []rune("FROM A UNION SELECT Id FROM B")
	tokens, _, _, _ := sqlparse.TokenizeRange(buf, 0, len(buf), false)
	refs := sqlparse.ParseFromScope(tokens)
	for _, r := range refs {
		if r.Name == "Id" {
			t.Fatalf("sqlparse.ParseFromScope refs = %+v — \"Id\" is the second SELECT's column, not a table reference", refs)
		}
	}
}

func TestParseFromScopeHandlesMultipleJoinsAndCommas(t *testing.T) {
	buf := []rune("FROM dbo.Customers c, dbo.Orders AS o JOIN sales.Region r ON 1=1")
	tokens, _, _, _ := sqlparse.TokenizeRange(buf, 0, len(buf), false)
	refs := sqlparse.ParseFromScope(tokens)
	if len(refs) != 3 {
		t.Fatalf("sqlparse.ParseFromScope returned %d refs, want 3: %+v", len(refs), refs)
	}
	want := []sqlparse.FromRef{
		{Schema: "dbo", Name: "Customers", Alias: "c"},
		{Schema: "dbo", Name: "Orders", Alias: "o"},
		{Schema: "sales", Name: "Region", Alias: "r"},
	}
	for i, w := range want {
		if !reflect.DeepEqual(refs[i], w) {
			t.Errorf("refs[%d] = %+v, want %+v", i, refs[i], w)
		}
	}
}

// ---------------------------------------------------------------------------
// CTEs, derived tables and subqueries (sqlparse.ScopeAt + completion_relations)
// ---------------------------------------------------------------------------

// itemDetail returns the detail text of the item labelled label, or "" when
// no item carries that label.
func itemDetail(items []editor.CompletionItem, label string) string {
	for _, it := range items {
		if it.Label == label {
			return it.Detail
		}
	}
	return ""
}

func TestSQLCompletionCorrelatedQualifiers(t *testing.T) {
	for _, tt := range []struct {
		sql, want, absent string
		fabric            bool
	}{
		{"SELECT * FROM dbo.Customers d WHERE EXISTS (SELECT * FROM dbo.Orders o WHERE o.CustomerId = d.|)", "Name", "", false},
		{"SELECT * FROM dbo.Customers dbo WHERE EXISTS (SELECT * FROM dbo.Cu|)", "dbo.Customers", "Name", false},
		{"SELECT * FROM dbo.Customers [dbo] WHERE EXISTS (SELECT * FROM [dbo].Cu|)", "dbo.Customers", "Name", false},
		{"SELECT * FROM dbo.Customers dbo JOIN dbo.Cu|", "dbo.Customers", "Name", false},
		{"SELECT * FROM dbo.Customers dbo WHERE EXISTS (SELECT * FROM dbo.Orders o WHERE dbo.Na| = 'x')", "Name", "dbo.Customers", false},
		{"SELECT (SELECT d.| FROM dbo.Orders o) FROM dbo.Customers d", "Name", "", false},
		{"SELECT * FROM dbo.Customers d WHERE EXISTS (SELECT * FROM dbo.Orders o WHERE EXISTS (SELECT * FROM dbo.Orders x WHERE x.Id = d.|))", "Name", "", false},
		{"SELECT * FROM dbo.Customers d WHERE EXISTS (SELECT * FROM dbo.Orders d WHERE d.|)", "CustomerId", "Name", false},
		{"SELECT * FROM dbo.Customers d WHERE EXISTS (SELECT * FROM dbo.UnknownTable d WHERE d.|)", "", "Name", false},
		{"FROM dbo.Customers d SELECT d.Name WHERE EXISTS (FROM dbo.Orders o WHERE o.CustomerId = d.|)", "Name", "", true},
		{"FROM dbo.Customers d CROSS APPLY OPENJSON('[1,2,3]') AS oj SELECT d.Name WHERE EXISTS (FROM dbo.Orders o WHERE oj.|)", "value", "", true},
		{"WITH c AS (SELECT Name FROM dbo.Customers) SELECT * FROM c d WHERE EXISTS (SELECT * FROM dbo.Orders o WHERE d.|)", "Name", "", false},
		{"WITH c AS (SELECT d.| FROM dbo.Orders o) SELECT * FROM dbo.Customers d", "", "Name", false},
		{"SELECT * FROM dbo.Customers d JOIN (SELECT d.| FROM dbo.Orders o) x ON 1 = 1", "", "Name", false},
		{"SELECT * FROM dbo.Customers d UNION ALL SELECT d.| FROM dbo.Orders o", "", "Name", false},
		{"SELECT * FROM dbo.Customers d WHERE EXISTS (SELECT * FROM dbo.Orders o UNION ALL SELECT d.| FROM dbo.Orders x)", "Name", "", false},
		{"DECLARE @rows TABLE (Note int); SELECT * FROM @rows d WHERE EXISTS (SELECT * FROM dbo.Orders o WHERE d.|)", "Note", "", false},
		{"SELECT * FROM Billing.dbo.Invoices d WHERE EXISTS (SELECT * FROM dbo.Orders o WHERE d.|)", "InvoiceNo", "Name", false},
		{"SELECT * FROM Pending.dbo.Invoices d WHERE EXISTS (SELECT * FROM dbo.Orders o WHERE d.|)", loadingCompletionItem.Label, "Name", false},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newCrossDBPanel(t)
			if tt.fabric {
				qp.conn.Server = fabricConn(t).Server
			}
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if tt.want != "" && !containsLabel(items, tt.want) {
				t.Fatalf("items %v missing correlated column %q", labels(items), tt.want)
			}
			if tt.absent != "" && containsLabel(items, tt.absent) {
				t.Fatalf("items %v leaked out-of-scope column %q", labels(items), tt.absent)
			}
		})
	}
}

func TestSQLCompletionCorrelatedFromFirstDeviceQuery(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", []gosmo.CatalogObject{{
		Schema: "dbo", Name: "device_data", Type: gosmo.CatalogTable,
		Columns: []gosmo.CatalogColumn{{Name: "snr"}, {Name: "gyroscope"}, {Name: "accelerometer"}, {Name: "gas_resistance"}, {Name: "light"}},
	}})
	qp.conn.Server = fabricConn(t).Server
	lines, row, col := linesAndCursor(t, "FROM dbo.device_data AS d JOIN device_data d2 ON d.snr = d2.snr CROSS APPLY OPENJSON('[1,2,3,4,5]') AS oj SELECT d.gyroscope, d2.accelerometer, COUNT(*), AVG(gas_resistance) WHERE oj.value = '2' AND d.light > 0 AND EXISTS (FROM sys.all_views AS av WHERE av.parent_object_id = d.|")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "snr") || !containsLabel(items, "gyroscope") {
		t.Fatalf("items %v missing outer device columns", labels(items))
	}
}

func TestSQLCompletionCTEColumnsInMainQuery(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "WITH t1 AS (SELECT * FROM dbo.Customers)\nSELECT | FROM t1")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	for _, want := range []string{"Id", "Name", "Email"} {
		if !containsLabel(items, want) {
			t.Errorf("items %v missing %q", labels(items), want)
		}
	}
	if got, want := itemDetail(items, "Name"), "nvarchar(50), not null — t1"; got != want {
		t.Errorf("detail for Name = %q, want %q", got, want)
	}
}

func TestSQLCompletionCTENameOfferedInFromPosition(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "WITH t1 AS (SELECT * FROM dbo.Customers) SELECT * FROM t|")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "t1") {
		t.Fatalf("items %v missing the CTE name t1", labels(items))
	}
	if got := itemDetail(items, "t1"); got != "CTE" {
		t.Errorf("detail for t1 = %q, want %q", got, "CTE")
	}
}

func TestSQLCompletionCTEQualifierResolvesColumns(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "WITH t1 AS (SELECT Id, Name FROM dbo.Customers) SELECT t1.| FROM t1")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if got, want := labels(items), []string{"Id", "Name"}; !slices.Equal(got, want) {
		t.Errorf("items = %v, want %v", got, want)
	}
}

func TestSQLCompletionChainedCTEColumns(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t,
		"WITH a AS (SELECT Id x FROM dbo.Customers),\n     b AS (SELECT x FROM a)\nSELECT | FROM b")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "x") {
		t.Errorf("items %v missing the chained CTE column x", labels(items))
	}
	if got, want := itemDetail(items, "x"), "int, not null — b"; got != want {
		t.Errorf("detail for x = %q, want %q", got, want)
	}
}

// A CTE stays visible in the INSERT, UPDATE, DELETE or MERGE it leads, and
// hides a table of the same name there.
func TestSQLCompletionCTEBeforeDML(t *testing.T) {
	const cte = "WITH c AS (SELECT Id AS x, Name AS y FROM dbo.Customers)\n"
	for _, sql := range []string{
		cte + "INSERT INTO dbo.Orders SELECT c.| FROM c",
		cte + "INSERT dbo.Orders (Id)\nSELECT c.|\nFROM c\nSELECT 1",
		cte + "UPDATE o SET Id = c.| FROM dbo.Orders o JOIN c ON 1 = 1",
		cte + "DELETE o FROM dbo.Orders o JOIN c ON c.|",
		cte + "MERGE dbo.Orders o USING c ON c.|",
		"WITH Orders AS (SELECT Id AS x, Name AS y FROM dbo.Customers) INSERT INTO dbo.Customers SELECT Orders.| FROM Orders",
	} {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		lines, row, col := linesAndCursor(t, sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		if got, want := labels(items), []string{"x", "y"}; !slices.Equal(got, want) {
			t.Errorf("%q: items = %v, want %v", sql, got, want)
		}
	}

	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, cte+"INSERT INTO dbo.Orders SELECT x FROM |")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "c") {
		t.Errorf("FROM after an INSERT's CTE: items %v missing the CTE", labels(items))
	}
	// The statement after it does not see the CTE.
	lines, row, col = linesAndCursor(t, cte+"INSERT INTO dbo.Orders SELECT x FROM c\nSELECT c.| FROM c")
	if items, _ = qp.sqlCompletionCandidates(completionReq(lines, row, col)); containsLabel(items, "x") {
		t.Errorf("items %v: the CTE leaked into the next statement", labels(items))
	}
}

func TestSQLCompletionDerivedTableQualifierResolvesColumns(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t,
		"SELECT * FROM (SELECT Name, Email FROM dbo.Customers) d WHERE d.|")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if got, want := labels(items), []string{"Email", "Name"}; !slices.Equal(got, want) {
		t.Errorf("items = %v, want %v", got, want)
	}
}

// Inside a CTE body the clause state is the body's own, not the outer
// statement's — a FROM there offers tables, not the enclosing SELECT's column
// context.
func TestSQLCompletionInsideCTEBodyUsesItsOwnClause(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "WITH t1 AS (SELECT * FROM |) SELECT * FROM t1")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	for _, want := range []string{"dbo", "dbo.Customers", "dbo.Orders"} {
		if !containsLabel(items, want) {
			t.Errorf("items %v missing %q", labels(items), want)
		}
	}
}

// A column context inside a CTE body resolves against that body's own FROM,
// not the main query's.
func TestSQLCompletionInsideCTEBodyScopesToItsOwnFrom(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "WITH t1 AS (SELECT | FROM dbo.Orders) SELECT * FROM dbo.Customers")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "CustomerId") {
		t.Errorf("items %v missing Orders' CustomerId", labels(items))
	}
	if containsLabel(items, "Email") {
		t.Errorf("items %v leaked Customers' Email into the CTE body", labels(items))
	}
}

// An expression column a CTE body only aliases has no type to report; the
// detail reads "column" rather than asserting one (see formatColumnType).
func TestSQLCompletionCTEExpressionColumnIsUntyped(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "WITH t1 AS (SELECT COUNT(*) n FROM dbo.Orders) SELECT | FROM t1")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if got, want := itemDetail(items, "n"), "column — t1"; got != want {
		t.Errorf("detail for n = %q, want %q", got, want)
	}
}

// "WITH (NOLOCK)" is a table hint, not a CTE clause — nothing may be bound.
func TestSQLCompletionTableHintWithIsNotACTE(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT | FROM dbo.Customers WITH (NOLOCK)")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "Email") {
		t.Errorf("items %v missing Customers' Email", labels(items))
	}
}

// ---------------------------------------------------------------------------
// Temp tables, table variables and PIVOT, end to end through the provider
// ---------------------------------------------------------------------------

func TestSQLCompletionOffersDeclaredTempTablesAndVariables(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t,
		"CREATE TABLE #staging (Id int)\nDECLARE @rows TABLE (Id int)\nSELECT * FROM |")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if got := itemDetail(items, "#staging"); got != "temp table" {
		t.Errorf("#staging detail = %q, want %q (items %v)", got, "temp table", labels(items))
	}
	if got := itemDetail(items, "@rows"); got != "table variable" {
		t.Errorf("@rows detail = %q, want %q (items %v)", got, "table variable", labels(items))
	}
}

// A sigil name is never bracketed on commit: "[@t]" is a column or object
// name, not the variable, and "[#t]" is not what was typed.
func TestSQLCompletionCommitsSigilNamesUnbracketed(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "DECLARE @rows TABLE (Id int)\nSELECT * FROM @|")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	for _, it := range items {
		if it.Label == "@rows" {
			if it.Text != "@rows" {
				t.Errorf("commit text = %q, want %q", it.Text, "@rows")
			}
			return
		}
	}
	t.Errorf("items %v missing @rows", labels(items))
}

func TestSQLCompletionTempTableColumnsInScope(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t,
		"CREATE TABLE #staging (Ref int NOT NULL, Note nvarchar(50))\nSELECT | FROM #staging")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	for _, want := range []string{"Ref", "Note"} {
		if !containsLabel(items, want) {
			t.Errorf("items %v missing %q", labels(items), want)
		}
	}
	if got := itemDetail(items, "Note"); !strings.HasPrefix(got, "nvarchar(50)") {
		t.Errorf("Note detail = %q, want it to start with %q", got, "nvarchar(50)")
	}
}

func TestSQLCompletionTempTableMemberLookup(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t,
		"DECLARE @rows TABLE (Ref int)\nSELECT @rows.| FROM @rows")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if got := labels(items); len(got) != 1 || got[0] != "Ref" {
		t.Errorf("items = %v, want [Ref]", got)
	}
}

// A temp table outlives GO, so a declaration in an earlier batch still
// answers — and #Orders never resolves to the catalog table that shares
// its name without the sigil.
func TestSQLCompletionTempTableCarriedAcrossGo(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t,
		"CREATE TABLE #Orders (Ref int)\nGO\nSELECT | FROM #Orders")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "Ref") {
		t.Errorf("items %v miss the column of the previous batch's #Orders", labels(items))
	}
	if containsLabel(items, "CustomerId") {
		t.Errorf("items %v resolved #Orders to the catalog table Orders", labels(items))
	}
}

// The table clause lists a carried temp table before its sigil is typed —
// which needs the sigil gate to look above the cursor's batch.
func TestSQLCompletionCarriedTempTableInTableList(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t,
		"CREATE TABLE #Orders (Ref int)\nGO\nSELECT * FROM |")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "#Orders") {
		t.Errorf("items %v miss the carried #Orders", labels(items))
	}
}

// What does not carry answers nothing: a table variable dies at GO, a dropped
// temp table is gone, and a procedure's temp table is the procedure's.
func TestSQLCompletionNotCarriedAcrossGo(t *testing.T) {
	cases := map[string]string{
		"table variable":  "DECLARE @Orders TABLE (Ref int)\nGO\nSELECT | FROM @Orders",
		"dropped":         "CREATE TABLE #Orders (Ref int)\nGO\nDROP TABLE #Orders\nGO\nSELECT | FROM #Orders",
		"procedure local": "CREATE PROCEDURE dbo.p AS\nCREATE TABLE #Orders (Ref int)\nGO\nSELECT | FROM #Orders",
	}
	for name, script := range cases {
		t.Run(name, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			lines, row, col := linesAndCursor(t, script)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if containsLabel(items, "Ref") {
				t.Errorf("items %v offer a column that does not carry across GO", labels(items))
			}
			if containsLabel(items, "CustomerId") {
				t.Errorf("items %v resolved the name to the catalog table Orders", labels(items))
			}
		})
	}
}

func TestSQLCompletionPivotOutputColumns(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t,
		"SELECT | FROM dbo.Orders PIVOT (SUM(Total) FOR CustomerId IN ([1], [2])) AS p")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	for _, want := range []string{"1", "2", "Id"} {
		if !containsLabel(items, want) {
			t.Errorf("items %v missing %q", labels(items), want)
		}
	}
	for _, unwanted := range []string{"Total", "CustomerId"} {
		if containsLabel(items, unwanted) {
			t.Errorf("items %v still offer %q, which the pivot consumed", labels(items), unwanted)
		}
	}
}

// An OPENJSON WITH list is the alias's column list, typed as declared — with
// the cursor above the list, in the select list, as well as below it.
func TestSQLCompletionOpenJSONWithColumns(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	for _, sql := range []string{
		"SELECT j.| FROM OPENJSON(@j) WITH (Id int '$.id', Name nvarchar(50) '$.name') AS j",
		"SELECT * FROM OPENJSON(@j) WITH (Id int '$.id', Name nvarchar(50) '$.name') AS j WHERE j.|",
		"SELECT * FROM dbo.Orders o CROSS APPLY OPENJSON(@j) WITH (Id int, Name nvarchar(50)) j WHERE j.|",
	} {
		lines, row, col := linesAndCursor(t, sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		if got, want := itemDetail(items, "Id"), "int"; got != want {
			t.Errorf("%q: Id detail = %q, want %q (items %v)", sql, got, want, labels(items))
		}
		if got, want := itemDetail(items, "Name"), "nvarchar(50)"; got != want {
			t.Errorf("%q: Name detail = %q, want %q (items %v)", sql, got, want, labels(items))
		}
		if containsLabel(items, "CustomerId") {
			t.Errorf("%q: items %v leaked Orders' columns into j", sql, labels(items))
		}
	}
}

// With no WITH list OPENJSON has a fixed shape; KEY is reserved, so it commits
// bracketed.
func TestSQLCompletionOpenJSONDefaultColumns(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT j.| FROM OPENJSON(@j) j")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	want := map[string]string{"key": "nvarchar(4000), not null", "value": "nvarchar(MAX)", "type": "tinyint, not null"}
	for name, detail := range want {
		if got := itemDetail(items, name); got != detail {
			t.Errorf("%s detail = %q, want %q (items %v)", name, got, detail, labels(items))
		}
	}
	for _, it := range items {
		if it.Label == "key" && it.Text != "[key]" {
			t.Errorf("key commits as %q, want [key]", it.Text)
		}
	}
}

// A list that does not parse answers nothing, not OPENJSON's default shape.
func TestSQLCompletionOpenJSONHalfTypedListOffersNothing(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT j.| FROM OPENJSON(@j) WITH (Id int, Name")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if len(items) != 0 {
		t.Errorf("items = %v, want none", labels(items))
	}
}

// A table hint's WITH no longer starts a new statement, so the WHERE after it
// still sees the FROM before it.
func TestSQLCompletionAfterTableHint(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	lines, row, col := linesAndCursor(t, "SELECT * FROM dbo.Customers c WITH (NOLOCK) WHERE c.|")

	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "Email") {
		t.Errorf("items %v missing Customers' Email", labels(items))
	}
}

// TestSQLCompletionPrefixCacheMatchesUncached pins the one call site that
// hands req.Text to the panel's sqlparse.PrefixCache. Every other test here
// passes a zero Text, the "cannot justify a resume" case, so without this one
// nothing in the package exercises a warm cache and a mis-plumbed field (a
// constant DirtyFrom, the wrong Version, a Doc shared across tabs) would go
// unnoticed until it served a completion scoped to the wrong batch.
//
// It types a script rune by rune through one panel carrying a real revision,
// and compares each answer against a fresh panel asked the same question with
// no identity — the uncached path the rest of the file treats as the oracle.
// The script is deliberately boundary-dense: the batches a stale boundary
// would leak between are the whole risk.
//
// Mutation-checked on the Version field, the one that can serve a stale
// answer. Dropping Doc or mis-setting DirtyFrom only *disables* the resume, so
// no correctness test can catch either; the benchmarks pin those.
func TestSQLCompletionPrefixCacheMatchesUncached(t *testing.T) {
	const script = "SELECT * FROM dbo.Customers;\n" +
		"GO\n" +
		"CREATE TABLE #t (Ref int);\n" +
		"SELECT c.Id FROM dbo.Customers AS c JOIN dbo.Orders AS o ON o.CustomerId = c.Id;\n" +
		"GO\n" +
		"SELECT t. FROM #t AS t"

	warm := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	doc := new(int) // stands in for the editor's *Document — compared, never read

	full := []rune(script)
	var version uint64
	for n := 1; n <= len(full); n++ {
		text := string(full[:n])
		parts := strings.Split(text, "\n")
		lines := make([][]rune, len(parts))
		for i, part := range parts {
			lines[i] = []rune(part)
		}
		row := len(lines) - 1
		col := len(lines[row])

		// Typing a rune is one mutation on the row it lands in, which is what
		// the editor reports; a newline dirties the row it opens.
		version++
		req := editor.CompletionRequest{Lines: lines, Row: row, Col: col}
		req.Text = editor.TextRevision{Doc: doc, Version: version, DirtyFrom: row}

		gotItems, gotFrom := warm.sqlCompletionCandidates(req)

		cold := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		wantItems, wantFrom := cold.sqlCompletionCandidates(completionReq(lines, row, col))

		if gotFrom != wantFrom || !slices.Equal(labels(gotItems), labels(wantItems)) {
			t.Fatalf("after typing %d runes (%q):\n cached: from=%d %v\nuncached: from=%d %v",
				n, text, gotFrom, labels(gotItems), wantFrom, labels(wantItems))
		}
	}

	// Typing alone only appends, so every boundary the cache holds stays true
	// and a cache ignoring the revision would pass. These edit the text *above*
	// the cursor, the case the version and DirtyFrom checks exist for: each
	// moves the batch the last line belongs to, so serving it from the previous
	// scan's boundaries offers columns from the wrong batch.
	edits := []struct {
		name string
		text string
	}{
		{"last go commented out", strings.Replace(script, "c.Id;\nGO", "c.Id;\n-- GO", 1)},
		{"first go commented out", strings.Replace(script, "GO\nCREATE", "-- GO\nCREATE", 1)},
		{"block comment opened", strings.Replace(script, "CREATE TABLE", "/* CREATE TABLE", 1)},
		{"back to the original", script},
	}
	for _, e := range edits {
		parts := strings.Split(e.text, "\n")
		lines := make([][]rune, len(parts))
		for i, part := range parts {
			lines[i] = []rune(part)
		}
		row := len(lines) - 1
		col := len(lines[row]) - len(" FROM #t AS t")

		version++
		req := editor.CompletionRequest{Lines: lines, Row: row, Col: col}
		req.Text = editor.TextRevision{Doc: doc, Version: version, DirtyFrom: 1}

		gotItems, gotFrom := warm.sqlCompletionCandidates(req)

		cold := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		wantItems, wantFrom := cold.sqlCompletionCandidates(completionReq(lines, row, col))

		if gotFrom != wantFrom || !slices.Equal(labels(gotItems), labels(wantItems)) {
			t.Errorf("%s:\n cached: from=%d %v\nuncached: from=%d %v",
				e.name, gotFrom, labels(gotItems), wantFrom, labels(wantItems))
		}
	}
}

// A fragment matches anywhere in a name, prefix matches listed first and the
// rest marked Partial — the table list and the column list alike.
func TestSQLCompletionMatchesSubstringPrefixFirst(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "Shop", testCustomersOrders())

	lines, row, col := linesAndCursor(t, "SELECT * FROM cust|")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if got, want := labels(items), []string{"dbo.Customers", "dbo.vActiveCustomers"}; !slices.Equal(got, want) {
		t.Fatalf("labels = %v, want %v", got, want)
	}
	if items[0].Partial || !items[1].Partial {
		t.Fatalf("Partial = %v, %v; want false, true", items[0].Partial, items[1].Partial)
	}

	lines, row, col = linesAndCursor(t, "SELECT o.id| FROM Orders o")
	items, _ = qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if got, want := labels(items), []string{"Id", "CustomerId"}; !slices.Equal(got, want) {
		t.Fatalf("column labels = %v, want %v", got, want)
	}
}

// newCompletionInventory builds a fresh entry with the lookup indexes for
// a freshly loaded catalog.
func newCompletionInventory(cat *gosmo.Catalog) *completionInventory {
	inv := &completionInventory{}
	inv.applyCatalog(cat, "")
	return inv
}

// BenchmarkCompletion20kNoSemicolon is one keystroke of the popup on a
// 20 k-line script that ends no statement with ';', cursor on line 2:
// 200–250 ms and 53 MB when the forward scan ran to the end of the script.
func BenchmarkCompletion20kNoSemicolon(b *testing.B) {
	qp := newTestQueryPanelWithInventory(b, "TestDB", testCustomersOrders())
	lines := make([][]rune, 20000)
	for i := range lines {
		lines[i] = []rune(fmt.Sprintf("SELECT c.Name, c.Email FROM dbo.Customers c WHERE c.Id = %d", i))
	}
	lines[1] = []rune("SELECT c. FROM dbo.Customers c")
	req := completionReq(lines, 1, len("SELECT c."))
	if items, _ := qp.sqlCompletionCandidates(req); !containsLabel(items, "Email") {
		b.Fatalf("no Email column offered: %v", labels(items))
	}
	b.ReportAllocs()
	for b.Loop() {
		qp.sqlCompletionCandidates(req)
	}
}

// BenchmarkCompletionLowercaseLongStatement is one keystroke at the end of a
// ~2000-token lower-case SELECT: the DML-ender scan over every token
// before the cursor used to upper-case each one, one allocation per token.
func BenchmarkCompletionLowercaseLongStatement(b *testing.B) {
	qp := newTestQueryPanelWithInventory(b, "TestDB", testCustomersOrders())
	var sb strings.Builder
	sb.WriteString("select c.name from dbo.customers c where c.id = 0")
	for i := range 250 {
		fmt.Fprintf(&sb, " and c.name <> 'x%d'", i)
	}
	sb.WriteString(" and c.")
	line := []rune(sb.String())
	req := completionReq([][]rune{line}, 0, len(line))
	if items, _ := qp.sqlCompletionCandidates(req); !containsLabel(items, "Email") {
		b.Fatalf("no Email column offered: %v", labels(items))
	}
	b.ReportAllocs()
	for b.Loop() {
		qp.sqlCompletionCandidates(req)
	}
}

// A name typed in full is Soft (F4): Enter breaks the line instead of
// committing what is already there, Tab still commits. Under a case-sensitive
// collation a case-different name is not the same one, so Enter commits the
// catalog's spelling.
func TestSQLCompletionExactNameEnterIsNewline(t *testing.T) {
	for _, tt := range []struct {
		name, collation, typed, key, want string
	}{
		{"enter after exact", "", "Customers", "enter", "SELECT * FROM dbo.Customers\n"},
		{"enter after folded", "", "customers", "enter", "SELECT * FROM dbo.customers\n"},
		{"tab after exact", "", "Customers", "tab", "SELECT * FROM dbo.Customers"},
		{"enter after prefix", "", "Cust", "enter", "SELECT * FROM dbo.Customers"},
		{"enter under CS, case differs", "Latin1_General_CS_AS", "customers", "enter", "SELECT * FROM dbo.Customers"},
		{"enter under CS, exact", "Latin1_General_CS_AS", "Customers", "enter", "SELECT * FROM dbo.Customers\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, "testdb")].collation = tt.collation
			qp.editor.SetText("SELECT * FROM dbo.")
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
			for _, r := range tt.typed {
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
			}
			if !qp.editor.OverlayActive() {
				t.Fatal("popup closed after typing the name")
			}
			key := tcell.KeyEnter
			if tt.key == "tab" {
				key = tcell.KeyTab
			}
			qp.editor.HandleKey(tcell.NewEventKey(key, "", tcell.ModNone))
			if got := qp.editor.Text(); got != tt.want {
				t.Fatalf("Text() = %q, want %q", got, tt.want)
			}
		})
	}
}

// A catalog name holding a control character cannot be offered faithfully
// (fix plan F7): the popup label draws without it and a CR is lost to CRLF
// normalisation. It is skipped; every other name still completes.
func TestSQLCompletionSkipsControlCharacterNames(t *testing.T) {
	objs := append(testCustomersOrders(),
		gosmo.CatalogObject{ObjectID: 90, Schema: "dbo", Name: "Cust\nweird", Type: gosmo.CatalogTable},
		gosmo.CatalogObject{ObjectID: 91, Schema: "dbo", Name: "Cust\rcr", Type: gosmo.CatalogTable},
		gosmo.CatalogObject{ObjectID: 92, Schema: "dbo", Name: "Cust\x7fdel", Type: gosmo.CatalogTable},
	)
	qp := newTestQueryPanelWithInventory(t, "testdb", objs)
	items, _ := qp.sqlCompletionCandidates(editor.CompletionRequest{
		Lines: [][]rune{[]rune("SELECT * FROM dbo.Cust")}, Row: 0, Col: len("SELECT * FROM dbo.Cust"),
	})
	var labels []string
	for _, it := range items {
		labels = append(labels, it.Label)
	}
	if !slices.Contains(labels, "dbo.Customers") {
		t.Fatalf("Customers missing from %q", labels)
	}
	for _, l := range labels {
		if hasControlChar(l) {
			t.Fatalf("control-character name offered: %q", l)
		}
	}
}
