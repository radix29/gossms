package sqlparse

import (
	"fmt"
	"strings"
	"testing"
)

// scopeAtCursor tokenizes sql, whose single '|' marks the cursor, and returns
// ScopeAt's answer there. The marker is removed before tokenizing, so offsets
// are the ones a real buffer would have.
func scopeAtCursor(t *testing.T, sql string) Scope {
	t.Helper()
	cursor := strings.Index(sql, "|")
	if cursor < 0 || strings.Count(sql, "|") != 1 {
		t.Fatalf("sql must hold exactly one '|' cursor marker: %q", sql)
	}
	buf := []rune(strings.Replace(sql, "|", "", 1))
	tokens, _, _, _ := TokenizeRange(buf, 0, len(buf), false)
	return ScopeAt(tokens, len([]rune(sql[:cursor])))
}

// refNames renders a query's FROM refs as "[schema.]name[ alias]", a derived
// table as "(derived)[ alias]", so one string pins a whole clause.
func refNames(q *Query) string {
	if q == nil {
		return "<nil>"
	}
	parts := make([]string, 0, len(q.From))
	for _, r := range q.From {
		s := r.Name
		if r.Schema != "" {
			s = r.Schema + "." + r.Name
		}
		if r.Derived != nil {
			s = "(derived)"
		}
		if r.Alias != "" {
			s += " " + r.Alias
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ", ")
}

// selectItems renders a select list the same way: "*", "q.*", "a.col",
// "col", each with "=alias" appended when one is present.
func selectItems(q *Query) string {
	if q == nil {
		return "<nil>"
	}
	parts := make([]string, 0, len(q.Select))
	for _, it := range q.Select {
		var s string
		switch {
		case it.Star && it.StarQual != "":
			s = it.StarQual + ".*"
		case it.Star:
			s = "*"
		case it.Qualifier != "":
			s = it.Qualifier + "." + it.Name
		default:
			s = it.Name
		}
		if it.Alias != "" {
			s += "=" + it.Alias
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ", ")
}

func cteNames(s Scope) string {
	parts := make([]string, 0, len(s.CTEs))
	for _, c := range s.CTEs {
		n := c.Name
		if c.Columns != nil {
			n += "(" + strings.Join(c.Columns, ",") + ")"
		}
		parts = append(parts, n)
	}
	return strings.Join(parts, ", ")
}

var clauseNames = [...]string{"unknown", "table", "column"}

func TestScopeStarExclude(t *testing.T) {
	for _, sql := range []string{
		"SELECT * EXCLUDE(|) FROM dbo.Customers",
		"SELECT * EXCLUDE(Id, |) FROM dbo.Customers",
		"FROM dbo.Customers SELECT * EXCLUDE(Id, |)",
		"WITH c AS (SELECT * EXCLUDE(|) FROM dbo.Customers) SELECT * FROM c",
		"SELECT * REPLACE(Id * 2 AS |) FROM dbo.Customers",
		"FROM dbo.Customers SELECT * EXCLUDE(Id) RENAME(|)",
	} {
		t.Run(sql, func(t *testing.T) {
			scope := scopeAtCursor(t, sql)
			if got := refNames(scope.Query); got != "dbo.Customers" || scope.Clause != ClauseColumn {
				t.Fatalf("scope = %s, %s; want dbo.Customers, column", got, clauseName(scope.Clause))
			}
		})
	}
	scope := scopeAtCursor(t, "SELECT * FROM dbo.Customers EXCEPT SELECT | FROM dbo.Orders")
	if got := refNames(scope.Query); got != "dbo.Orders" {
		t.Fatalf("set operator scope = %s, want dbo.Orders", got)
	}
}

func clauseName(c Clause) string {
	if int(c) < len(clauseNames) {
		return clauseNames[c]
	}
	return fmt.Sprintf("clause%d", int(c))
}

// TestScopeAt pins the whole grammar the tree parser recognises: which query
// the cursor is in, what that query selects and reads from, and which CTEs are
// visible there.
func TestScopeAt(t *testing.T) {
	cases := []struct {
		name   string
		sql    string
		clause Clause
		from   string // refNames of the innermost query
		sel    string // selectItems of the innermost query
		ctes   string // cteNames of the scope
	}{{
		name:   "cursor in the main query of a WITH",
		sql:    "WITH t1 AS (SELECT * FROM sys.databases)\nSELECT | FROM t1",
		clause: ClauseColumn,
		from:   "t1",
		sel:    "",
		ctes:   "t1",
	}, {
		name:   "cursor in a CTE body sees that body's clause, not the outer one",
		sql:    "WITH t1 AS (SELECT * FROM |)\nSELECT * FROM t1",
		clause: ClauseTable,
		from:   "",
		sel:    "*",
		ctes:   "t1",
	}, {
		name:   "derived table keeps its own select list",
		sql:    "SELECT * FROM (SELECT name, state FROM sys.databases) d WHERE d.|",
		clause: ClauseColumn,
		from:   "(derived) d",
		sel:    "*",
		ctes:   "",
	}, {
		name:   "cursor inside the derived table",
		sql:    "SELECT * FROM (SELECT name, | FROM sys.databases) d",
		clause: ClauseColumn,
		from:   "sys.databases",
		sel:    "name",
		ctes:   "",
	}, {
		name:   "nested derived tables",
		sql:    "SELECT * FROM (SELECT x.a FROM (SELECT a, b FROM t) x) y WHERE y.|",
		clause: ClauseColumn,
		from:   "(derived) y",
		sel:    "*",
		ctes:   "",
	}, {
		name:   "explicit CTE column list",
		sql:    "WITH t1 (a, b) AS (SELECT name, state FROM sys.databases) SELECT | FROM t1",
		clause: ClauseColumn,
		from:   "t1",
		ctes:   "t1(a,b)",
	}, {
		name:   "a CTE referencing an earlier CTE",
		sql:    "WITH a AS (SELECT database_id id FROM sys.databases),\n     b AS (SELECT id FROM a)\nSELECT | FROM b",
		clause: ClauseColumn,
		from:   "b",
		ctes:   "a, b",
	}, {
		name:   "second CTE body sees the first",
		sql:    "WITH a AS (SELECT database_id id FROM sys.databases),\n     b AS (SELECT | FROM a)\nSELECT * FROM b",
		clause: ClauseColumn,
		from:   "a",
		ctes:   "a, b",
	}, {
		name:   "a recursive CTE parses without looping",
		sql:    "WITH r AS (SELECT id FROM r) SELECT | FROM r",
		clause: ClauseColumn,
		from:   "r",
		ctes:   "r",
	}, {
		// The four rows of one keystroke sequence: typing the comma, then the
		// next binding's name, then its body. Only the second ever lost the
		// bindings that had already parsed.
		name:   "a complete binding survives the comma before the next one",
		sql:    "WITH a AS (SELECT 1 AS x FROM t), SELECT | FROM a",
		clause: ClauseColumn,
		from:   "a",
		ctes:   "a",
	}, {
		name:   "a complete binding survives a half-typed second binding",
		sql:    "WITH a AS (SELECT 1 AS x FROM t), b AS (SELECT | FROM a",
		clause: ClauseColumn,
		from:   "a",
		ctes:   "a, b",
	}, {
		name:   "both bindings once the second one closes",
		sql:    "WITH a AS (SELECT 1 AS x FROM t), b AS (SELECT y FROM a) SELECT | FROM b",
		clause: ClauseColumn,
		from:   "b",
		ctes:   "a, b",
	}, {
		name:   "WITH (NOLOCK) is a hint, not a CTE",
		sql:    "SELECT * FROM t1 WITH (NOLOCK) WHERE |",
		clause: ClauseColumn,
		from:   "t1",
		sel:    "*",
		ctes:   "",
	}, {
		name:   "a WITH that is not a CTE binding is abandoned whole",
		sql:    "WITH t1 AS SELECT name FROM sys.databases WHERE |",
		clause: ClauseColumn,
		from:   "sys.databases",
		sel:    "name",
		ctes:   "",
	}, {
		name:   "aliases, AS and bare, plus qualified stars",
		sql:    "SELECT a.*, b.name AS n, b.state s, | FROM x a JOIN dbo.y AS b ON a.id = b.id",
		clause: ClauseColumn,
		from:   "x a, dbo.y b",
		sel:    "a.*, b.name=n, b.state=s",
		ctes:   "",
	}, {
		name:   "select modifiers are not select items",
		sql:    "SELECT DISTINCT TOP 10 PERCENT name, | FROM sys.databases",
		clause: ClauseColumn,
		from:   "sys.databases",
		sel:    "name",
		ctes:   "",
	}, {
		name:   "an expression keeps only its alias",
		sql:    "SELECT COUNT(*) c, | FROM t",
		clause: ClauseColumn,
		from:   "t",
		sel:    "=c",
		ctes:   "",
	}, {
		name:   "CROSS APPLY introduces a ref",
		sql:    "SELECT * FROM t a CROSS APPLY dbo.f(a.id) x WHERE |",
		clause: ClauseColumn,
		from:   "t a, dbo.f x",
		sel:    "*",
		ctes:   "",
	}, {
		name:   "cursor inside an EXISTS predicate gets that subquery",
		sql:    "SELECT * FROM t WHERE EXISTS (SELECT * FROM u WHERE u.|)",
		clause: ClauseColumn,
		from:   "u",
		sel:    "*",
		ctes:   "",
	}, {
		name:   "cursor in a UNION's second branch",
		sql:    "SELECT a FROM x UNION ALL SELECT | FROM y",
		clause: ClauseColumn,
		from:   "y",
		sel:    "",
		ctes:   "",
	}, {
		name:   "cursor in a UNION's first branch",
		sql:    "SELECT | FROM x UNION ALL SELECT b FROM y",
		clause: ClauseColumn,
		from:   "x",
		sel:    "",
		ctes:   "",
	}, {
		name:   "QUALIFY expects a column expression",
		sql:    "SELECT name FROM dbo.Orders QUALIFY |",
		clause: ClauseColumn,
		from:   "dbo.Orders",
		sel:    "name",
		ctes:   "",
	}, {
		name:   "lowercase QUALIFY accepts an unchecked predicate",
		sql:    "select o.name from dbo.Orders o qualify made_up(@x) > | order by o.name",
		clause: ClauseColumn,
		from:   "dbo.Orders o",
		sel:    "o.name",
		ctes:   "",
	}, {
		name:   "QUALIFY window expression in a CTE",
		sql:    "WITH ranked AS (SELECT name FROM dbo.Orders QUALIFY ROW_NUMBER() OVER (PARTITION BY | ORDER BY id) = 1) SELECT * FROM ranked",
		clause: ClauseColumn,
		from:   "dbo.Orders",
		sel:    "name",
		ctes:   "ranked",
	}, {
		name:   "no tokens at all",
		sql:    "|",
		clause: ClauseUnknown,
		from:   "<nil>",
		sel:    "<nil>",
		ctes:   "",
	}}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scopeAtCursor(t, c.sql)
			if got := clauseName(s.Clause); got != clauseName(c.clause) {
				t.Errorf("clause = %s, want %s", got, clauseName(c.clause))
			}
			if got := refNames(s.Query); got != c.from {
				t.Errorf("from = %q, want %q", got, c.from)
			}
			if got := selectItems(s.Query); got != c.sel {
				t.Errorf("select = %q, want %q", got, c.sel)
			}
			if got := cteNames(s); got != c.ctes {
				t.Errorf("ctes = %q, want %q", got, c.ctes)
			}
		})
	}
}

// TestScopeAtDerivedShape reaches into the tree a derived ref carries, which
// the flat renderings above only show as "(derived)".
func TestScopeAtDerivedShape(t *testing.T) {
	s := scopeAtCursor(t, "SELECT * FROM (SELECT name, state FROM sys.databases) d WHERE d.|")
	if s.Query == nil || len(s.Query.From) != 1 || s.Query.From[0].Derived == nil {
		t.Fatalf("want one derived ref, got %q", refNames(s.Query))
	}
	d := s.Query.From[0].Derived
	if got := selectItems(d); got != "name, state" {
		t.Errorf("derived select = %q, want %q", got, "name, state")
	}
	if got := refNames(d); got != "sys.databases" {
		t.Errorf("derived from = %q, want %q", got, "sys.databases")
	}
}

// TestScopeAtCTEBody pins that a CTE's body is reachable from the scope's CTE
// list, which is how the resolver computes its columns.
func TestScopeAtCTEBody(t *testing.T) {
	s := scopeAtCursor(t, "WITH t1 AS (SELECT name, state FROM sys.databases) SELECT | FROM t1")
	if len(s.CTEs) != 1 || s.CTEs[0].Body == nil {
		t.Fatalf("want one CTE with a body, got %q", cteNames(s))
	}
	if got := selectItems(s.CTEs[0].Body); got != "name, state" {
		t.Errorf("CTE body select = %q, want %q", got, "name, state")
	}
	if got := refNames(s.CTEs[0].Body); got != "sys.databases" {
		t.Errorf("CTE body from = %q, want %q", got, "sys.databases")
	}
}

// TestScopeAtTerminatesOnPathologicalInput guards the parser's advance
// invariant: every loop consumes a token, so unbalanced or nonsense input ends
// rather than spinning. A hang here fails the package's test timeout.
func TestScopeAtTerminatesOnPathologicalInput(t *testing.T) {
	for _, sql := range []string{
		"(((((|", ")))))|", "WITH |", "WITH t1 AS (|", "SELECT ((((|",
		"SELECT * FROM ( ) x WHERE |", "WITH a AS (WITH b AS (SELECT | FROM x) SELECT * FROM b) SELECT * FROM a",
		"SELECT , , , FROM , WHERE |", "UNION UNION SELECT |",
	} {
		t.Run(sql, func(t *testing.T) { scopeAtCursor(t, sql) })
	}
}

// TestScopeAtMarksCalls pins FromRef.Call: set for a name followed by a
// parenthesised group — a table-valued function or a legacy "t (NOLOCK)" hint,
// which the catalog tells apart — and never for a bare name or a "WITH (...)"
// hint, so a function is only ever resolved where it was called.
func TestScopeAtMarksCalls(t *testing.T) {
	cases := []struct {
		name, sql, want string
	}{
		{"bare table", "SELECT * FROM dbo.t x WHERE |", "dbo.t x"},
		{"qualified TVF", "SELECT * FROM dbo.fn(1, 'a') AS f WHERE |", "dbo.fn() f"},
		{"unqualified TVF", "SELECT * FROM fn(@id) f WHERE |", "fn() f"},
		{"APPLY", "SELECT * FROM t CROSS APPLY sys.dm_exec_sql_text(t.h) s WHERE |", "t, sys.dm_exec_sql_text() s"},
		{"legacy hint", "SELECT * FROM t (NOLOCK) x WHERE |", "t() x"},
		{"WITH hint", "SELECT * FROM t x WITH (NOLOCK) WHERE |", "t x"},
		{"nested args", "SELECT * FROM fn((SELECT 1), g(2)) f WHERE |", "fn() f"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q := scopeAtCursor(t, c.sql).Query
			if q == nil {
				t.Fatal("no query parsed")
			}
			parts := make([]string, 0, len(q.From))
			for _, r := range q.From {
				s := r.Name
				if r.Schema != "" {
					s = r.Schema + "." + s
				}
				if r.Call {
					s += "()"
				}
				if r.Alias != "" {
					s += " " + r.Alias
				}
				parts = append(parts, s)
			}
			if got := strings.Join(parts, ", "); got != c.want {
				t.Errorf("refs = %q, want %q", got, c.want)
			}
		})
	}
}

// TestScopeAtMultipartNames pins how three- and four-part names split: the
// database and linked server land in their own fields, "db..t" leaves Schema
// empty for the default schema, and the alias after the name is still found —
// before multipart names were read, "db.dbo.t" parsed as schema db, table dbo
// and lost its alias to the stray ".t".
func TestScopeAtMultipartNames(t *testing.T) {
	cases := []struct {
		name, sql, want string
	}{
		{"three-part", "SELECT * FROM Sales.dbo.Orders o WHERE |", "[Sales] dbo.Orders o"},
		{"default schema", "SELECT * FROM Sales..Orders AS o WHERE |", "[Sales] .Orders o"},
		{"bracketed", "SELECT * FROM [My Db].[dbo].[T 1] t WHERE |", "[My Db] dbo.T 1 t"},
		{"four-part", "SELECT * FROM srv.Sales.dbo.Orders o WHERE |", "srv:[Sales] dbo.Orders o"},
		{"join after", "SELECT * FROM a.dbo.t x JOIN dbo.u y ON |", "[a] dbo.t x, dbo.u y"},
		{"three-part TVF", "SELECT * FROM a.dbo.fn(1) f WHERE |", "[a] dbo.fn() f"},
		{"temp in tempdb", "SELECT * FROM tempdb..#t x WHERE |", "[tempdb] .#t x"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q := scopeAtCursor(t, c.sql).Query
			if q == nil {
				t.Fatal("no query parsed")
			}
			parts := make([]string, 0, len(q.From))
			for _, r := range q.From {
				s := r.Schema + "." + r.Name
				if r.Schema == "" && r.Database == "" {
					s = r.Name
				}
				if r.Database != "" {
					s = "[" + r.Database + "] " + s
				}
				if r.Server != "" {
					s = r.Server + ":" + s
				}
				if r.Call {
					s += "()"
				}
				if r.Alias != "" {
					s += " " + r.Alias
				}
				parts = append(parts, s)
			}
			if got := strings.Join(parts, ", "); got != c.want {
				t.Errorf("refs = %q, want %q", got, c.want)
			}
		})
	}
}

// TestParseFromScopeMultipartNames is the flat fallback's half of the same.
func TestParseFromScopeMultipartNames(t *testing.T) {
	buf := []rune("UPDATE Sales.dbo.Orders SET x = 1 FROM Sales..Lines l")
	tokens, _, _, _ := TokenizeRange(buf, 0, len(buf), false)
	refs := ParseFromScope(tokens)
	want := []FromRef{
		{Database: "Sales", Schema: "dbo", Name: "Orders"},
		{Database: "Sales", Name: "Lines", Alias: "l"},
	}
	if fmt.Sprint(refs) != fmt.Sprint(want) {
		t.Errorf("refs = %+v, want %+v", refs, want)
	}
}

// TestQualifierChain pins the parts ahead of the word being typed.
func TestQualifierChain(t *testing.T) {
	cases := []struct {
		sql  string
		want []string
	}{
		{"SELECT * FROM Or|", nil},
		{"SELECT * FROM dbo.|", []string{"dbo"}},
		{"SELECT * FROM dbo.Or|", []string{"dbo"}},
		{"SELECT * FROM Sales.dbo.|", []string{"Sales", "dbo"}},
		{"SELECT * FROM Sales.dbo.Or|", []string{"Sales", "dbo"}},
		{"SELECT * FROM Sales..|", []string{"Sales", ""}},
		{"SELECT * FROM Sales..Or|", []string{"Sales", ""}},
		{"SELECT * FROM [My Db].[dbo].|", []string{"My Db", "dbo"}},
		{"SELECT * FROM srv.Sales.dbo.|", []string{"srv", "Sales", "dbo"}},
		{"SELECT ..|", nil},
		{"SELECT .|", nil},
	}
	for _, c := range cases {
		cursor := strings.Index(c.sql, "|")
		buf := []rune(strings.Replace(c.sql, "|", "", 1))
		tokens, _, _, _ := TokenizeRange(buf, 0, cursor, false)
		got := QualifierChain(tokens, cursor)
		if fmt.Sprint(got) != fmt.Sprint(c.want) || (got == nil) != (c.want == nil) {
			t.Errorf("%q: chain = %q, want %q", c.sql, got, c.want)
		}
	}
}

// TestScopeAtJoins pins which refs each ON joins.
func TestScopeAtJoins(t *testing.T) {
	for _, c := range []struct{ sql, want string }{
		{"SELECT * FROM a JOIN b ON", "[a]+[b]"},
		{"SELECT * FROM a JOIN b ON 1=1 LEFT JOIN c ON", "[a]+[b] [a b]+[c]"},
		{"SELECT * FROM a JOIN b JOIN c ON 1=1 ON", "[b]+[c] [a]+[b c]"},
		{"SELECT * FROM a, b JOIN c ON", "[b]+[c]"},
		{"SELECT * FROM a CROSS JOIN b JOIN c ON", "[a b]+[c]"},
		{"SELECT * FROM a CROSS APPLY f(a.x) b JOIN c ON", "[a b]+[c]"},
		{"SELECT * FROM a INNER MERGE JOIN b ON", "[a]+[b]"},
		{"SELECT * FROM a JOIN b WITH (NOLOCK) ON", "[a]+[b]"},
		{"UPDATE a SET x = 1 FROM b JOIN c ON", "[b]+[c]"},
		{"DELETE a FROM b JOIN c ON", "[b]+[c]"},
		{"MERGE a USING b ON", ""},
		{"SELECT * FROM a JOIN (SELECT 1 x) b ON", "[a]+[b]"},
		{"SELECT * FROM a JOIN () JOIN c ON 1=1 ON", "[]+[c] [a]+[c]"},
		{"SELECT * FROM a JOIN b ON a.x IN (SELECT 1 FROM z) JOIN c ON", "[a]+[b] [a b]+[c]"},
	} {
		toks, _, _, _ := TokenizeRange([]rune(c.sql), 0, len([]rune(c.sql)), false)
		q := ScopeAt(toks, 0).Query
		if q == nil {
			t.Errorf("%q: no query", c.sql)
			continue
		}
		names := func(side []int) []string {
			var out []string
			for _, i := range side {
				name := q.From[i].Alias
				if name == "" {
					name = q.From[i].Name
				}
				out = append(out, name)
			}
			return out
		}
		var got []string
		for _, j := range q.Joins {
			got = append(got, fmt.Sprintf("%v+%v", names(j.Left), names(j.Right)))
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%q: joins %s, want %s", c.sql, s, c.want)
		}
	}
}

// TestFromItemAfterJoin: a FROM item after a comma past a join's condition is
// read by both parsers; a comma that is not the FROM clause's starts none.
func TestFromItemAfterJoin(t *testing.T) {
	for _, c := range []struct{ sql, want string }{
		{"SELECT | FROM a JOIN b ON a.x = b.x, c d", "a, b, c d"},
		{"SELECT | FROM a JOIN b ON a.x = b.x, dbo.c AS d, e", "a, b, dbo.c d, e"},
		{"SELECT | FROM a JOIN b ON f(a.x, 1) = 1, c JOIN d ON c.x = d.x, e", "a, b, c, d, e"},
		{"SELECT | FROM a JOIN b ON 1 = 1, c WHERE a.x = 1 ORDER BY x, y", "a, b, c"},
		{"UPDATE a SET x = | FROM a JOIN b ON 1 = 1, c", "a, a, b, c"},
		{"SELECT | FROM a JOIN b ON f(a.x, y) = 1", "a, b"},
		{"SELECT | FROM a JOIN b ON 1 = 1 ORDER BY x, y", "a, b"},
		{"SELECT | FROM a JOIN b ON 1 = 1 GROUP BY x, y", "a, b"},
		{"MERGE INTO t USING s ON t.a = s.a WHEN MATCHED THEN UPDATE SET x = 1, y = |", "t, s"},
	} {
		if got := refNames(scopeAtCursor(t, c.sql).Query); got != c.want {
			t.Errorf("%q: ScopeAt refs = %s, want %s", c.sql, got, c.want)
		}
		buf := []rune(strings.Replace(c.sql, "|", "", 1))
		tokens, _, _, _ := TokenizeRange(buf, 0, len(buf), false)
		if got := refNames(&Query{From: ParseFromScope(tokens)}); got != c.want {
			t.Errorf("%q: ParseFromScope refs = %s, want %s", c.sql, got, c.want)
		}
	}
	if q := scopeAtCursor(t, "SELECT | FROM a JOIN b ON 1 = 1, (SELECT 1 x) d, c").Query; refNames(q) != "a, b, (derived) d, c" {
		t.Errorf("derived table after the comma: %s", refNames(q))
	}
	// The comma's item starts a side of its own: joins do not reach back past it.
	q := scopeAtCursor(t, "SELECT | FROM a JOIN b ON 1 = 1, c JOIN d ON 1 = 1").Query
	if len(q.Joins) != 2 || fmt.Sprint(q.Joins[1].Left, q.Joins[1].Right) != "[2] [3]" {
		t.Errorf("joins = %+v, want the second to join c to d alone", q.Joins)
	}
}

// TestClauseAfterJoinComma: a comma past a join's condition expects the next
// FROM item; one inside the condition, or in another clause, does not.
func TestClauseAfterJoinComma(t *testing.T) {
	for _, c := range []struct {
		sql  string
		want Clause
	}{
		{"SELECT * FROM a JOIN b ON a.x = b.x, |", ClauseTable},
		{"SELECT * FROM a JOIN b ON a.x = b.x, c|", ClauseTable},
		{"SELECT * FROM a JOIN b ON a.x = b.x, dbo.|", ClauseTable},
		{"SELECT * FROM a JOIN b ON a.x = b.x, | WHERE a.x = 1", ClauseTable},
		{"SELECT * FROM a LEFT JOIN b ON a.x = b.x AND b.y IS NOT NULL, |", ClauseTable},
		{"SELECT * FROM a JOIN b ON a.x IS DISTINCT FROM b.x, |", ClauseTable},
		{"SELECT * FROM a JOIN b ON a.x = f(1, 2), |", ClauseTable},
		{"SELECT * FROM a JOIN b ON a.x = CASE WHEN b.x = 1 THEN 1 ELSE 2 END, |", ClauseTable},
		{"SELECT * FROM a JOIN b ON a.x = b.[SELECT], |", ClauseTable},
		{"SELECT * FROM a JOIN b WITH (NOLOCK) ON 1 = 1, |", ClauseTable},
		{"SELECT * FROM a INNER MERGE JOIN b ON 1 = 1, |", ClauseTable},
		{"SELECT * FROM a JOIN b FOR SYSTEM_TIME AS OF @d ON 1 = 1, |", ClauseTable},
		{"SELECT * FROM a JOIN b ON 1 = 1 CROSS APPLY f(a.x) g, |", ClauseTable},
		{"SELECT * FROM a JOIN b ON 1 = 1, (SELECT 1 x) d, |", ClauseTable},
		{"SELECT * FROM a JOIN b ON 1 = 1, c JOIN d ON 1 = 1, |", ClauseTable},
		{"SELECT * FROM a JOIN b JOIN c ON 1 = 1 ON 1 = 1, |", ClauseTable},
		{"UPDATE t SET a = 1 FROM a JOIN b ON 1 = 1, |", ClauseTable},
		{"DELETE t FROM t JOIN b ON 1 = 1, |", ClauseTable},
		{"SELECT * FROM t WHERE x IN (SELECT 1 FROM a JOIN b ON 1 = 1, |", ClauseTable},

		{"SELECT * FROM a JOIN b ON |", ClauseColumn},
		{"SELECT * FROM a JOIN b ON a.x = |", ClauseColumn},
		{"SELECT * FROM a JOIN b ON f(a.x, |", ClauseColumn},
		{"SELECT * FROM a JOIN b ON 1 = 1, c JOIN d ON |", ClauseColumn},
		{"SELECT * FROM a JOIN b ON 1 = 1, c WHERE |", ClauseColumn},
		{"SELECT | FROM a JOIN b ON 1 = 1, c", ClauseColumn},
		{"SELECT * FROM a JOIN b ON 1 = 1 GROUP BY x, |", ClauseColumn},
		{"SELECT * FROM a JOIN b ON 1 = 1 ORDER BY x, |", ClauseColumn},
		{"SELECT * FROM a JOIN b ON 1 = 1 UNION SELECT x, |", ClauseColumn},
		{"SELECT * FROM a JOIN b ON 1 = 1 WINDOW w AS (ORDER BY x), |", ClauseColumn},
		{"SELECT * FROM a JOIN b ON 1 = 1 FOR XML PATH, |", ClauseColumn},
		{"SELECT * FROM a JOIN b ON 1 = 1 EXEC p @a, |", ClauseColumn},
		{"MERGE INTO t USING s ON t.a = s.a, |", ClauseColumn},
		{"MERGE INTO t USING a JOIN b ON 1 = 1 ON t.x = a.x WHEN MATCHED THEN UPDATE SET x = 1, |", ClauseColumn},
		{"CREATE INDEX i ON t (a, |", ClauseColumn},
	} {
		if got := scopeAtCursor(t, c.sql).Clause; got != c.want {
			t.Errorf("%q: clause = %s, want %s", c.sql, clauseName(got), clauseName(c.want))
		}
	}
}

// A parenthesised join binds its names in the query around it, and is one side
// of the join it stands in.
func TestParenthesisedJoin(t *testing.T) {
	for _, c := range []struct {
		sql, refs, joins string
		clause           Clause
	}{
		{"SELECT * FROM (a JOIN b ON |)", "a, b", "0+1", ClauseColumn},
		{"SELECT * FROM (a JOIN b ON (a.x = |))", "a, b", "0+1", ClauseColumn},
		{"SELECT * FROM (a JOIN |)", "a", "", ClauseTable},
		{"SELECT * FROM (a JOIN b ON 1 = 1) JOIN |", "a, b", "0+1", ClauseTable},
		{"SELECT * FROM (a JOIN b ON 1 = 1), |", "a, b", "0+1", ClauseTable},
		{"SELECT * FROM c JOIN (a JOIN b ON 1 = 1) ON |", "c, a, b", "1+2 0+12", ClauseColumn},
		{"SELECT * FROM ((a x CROSS JOIN b) JOIN c ON 1 = 1) JOIN d ON |", "a x, b, c, d", "01+2 012+3", ClauseColumn},
		{"SELECT * FROM (a LEFT JOIN (SELECT 1 x) s ON 1 = 1 CROSS APPLY f(1) y) WHERE |", "a, (derived) s, f y", "0+1", ClauseColumn},
		{"SELECT * FROM ((SELECT 1 x) s JOIN b ON |)", "(derived) s, b", "0+1", ClauseColumn},
		{"SELECT | FROM (((SELECT 1 x)) s JOIN b ON 1 = 1) JOIN c ON 1 = 1", "(derived) s, b, c", "0+1 01+2", ClauseColumn},
		{"SELECT | FROM ((VALUES (1)) v CROSS JOIN b)", "(derived) v, b", "", ClauseColumn},
		{"SELECT * FROM (a JOIN b ON 1 IS DISTINCT FROM 2 JOIN c ON |)", "a, b, c", "0+1 01+2", ClauseColumn},
		{"SELECT * FROM (a JOIN b ON | WHERE a.x = 1", "a, b", "0+1", ClauseColumn},
		{"MERGE t USING (a JOIN b ON 1 = 1) ON |", "t, a, b", "1+2", ClauseColumn},
		// Queries, not joins.
		{"SELECT | FROM ((SELECT 1 x)) d", "(derived) d", "", ClauseColumn},
		{"SELECT | FROM ((SELECT 1 x) UNION (SELECT 2)) d", "(derived) d", "", ClauseColumn},
		{"SELECT | FROM (VALUES (1)) d (x)", "(derived) d", "", ClauseColumn},
	} {
		s := scopeAtCursor(t, c.sql)
		var joins []string
		side := func(refs []int) string { return strings.Trim(strings.ReplaceAll(fmt.Sprint(refs), " ", ""), "[]") }
		for _, j := range s.Query.Joins {
			joins = append(joins, side(j.Left)+"+"+side(j.Right))
		}
		if got := strings.Join(joins, " "); refNames(s.Query) != c.refs || got != c.joins || s.Clause != c.clause {
			t.Errorf("%s:\n got %q, joins %q, clause %d\nwant %q, joins %q, clause %d", c.sql, refNames(s.Query), got, s.Clause, c.refs, c.joins, c.clause)
		}
	}
}
