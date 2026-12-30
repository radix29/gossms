package sqlparse

import (
	"slices"
	"strings"
	"testing"
)

// rowsetSpec renders a ref's rowset as "OPENJSON a:int b:nvarchar(50)", "-"
// for a ref that is no rowset function and "OPENJSON <unknown>" for one whose
// shape is unknown.
func rowsetSpec(rs *Rowset) string {
	if rs == nil {
		return "-"
	}
	if rs.Columns == nil {
		return rs.Function + " <unknown>"
	}
	parts := []string{rs.Function}
	for _, c := range rs.Columns {
		s := c.Name + ":" + c.Type
		if len(c.TypeArgs) > 0 {
			s += "(" + strings.Join(c.TypeArgs, ",") + ")"
		}
		if !c.Nullable {
			s += "!"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, " ")
}

func TestParseRowsetShapes(t *testing.T) {
	cases := []struct {
		name, sql, alias, rowset string
	}{{
		// Paths and AS JSON are not part of the shape.
		name:   "openjson with list",
		sql:    "SELECT | FROM OPENJSON(@j) WITH (Id int '$.id', Name nvarchar(50) '$.name', Tags nvarchar(max) '$.tags' AS JSON) AS j",
		alias:  "j",
		rowset: "OPENJSON Id:int Name:nvarchar(50) Tags:nvarchar(max)",
	}, {
		name:   "openjson without list has the fixed shape",
		sql:    "SELECT | FROM OPENJSON(@j, '$.items') j",
		alias:  "j",
		rowset: "OPENJSON key:nvarchar(4000)! value:nvarchar(MAX) type:tinyint!",
	}, {
		name:   "openjson in cross apply, no alias keyword",
		sql:    "SELECT | FROM dbo.Orders o CROSS APPLY OPENJSON(o.Lines) WITH (Sku varchar(20), Qty decimal(10, 2)) l",
		alias:  "l",
		rowset: "OPENJSON Sku:varchar(20) Qty:decimal(10,2)",
	}, {
		name:   "openrowset bulk with list",
		sql:    "SELECT | FROM OPENROWSET(BULK 'C:\\data\\x.csv', FORMAT = 'CSV') WITH (Code char(3) COLLATE Latin1_General_BIN2 1, Amount money 2) AS r",
		alias:  "r",
		rowset: "OPENROWSET Code:char(3) Amount:money",
	}, {
		name:   "openrowset without list is unknown",
		sql:    "SELECT | FROM OPENROWSET(BULK 'C:\\x.bin', SINGLE_BLOB) AS b",
		alias:  "b",
		rowset: "OPENROWSET <unknown>",
	}, {
		name:   "openxml with list",
		sql:    "SELECT | FROM OPENXML(@h, '/root/row', 1) WITH (Id int '@id', Name sysname) x",
		alias:  "x",
		rowset: "OPENXML Id:int Name:sysname",
	}, {
		// The list never closes: no shape, rather than half of one. The alias
		// is lost with it, which resolves to the same nothing.
		name:   "half-typed list",
		sql:    "SELECT | FROM OPENJSON(@j) WITH (Id int, Name",
		alias:  "",
		rowset: "OPENJSON <unknown>",
	}, {
		// A schema-qualified name is a user function, whatever it is called.
		name:   "qualified name is not the built-in",
		sql:    "SELECT | FROM dbo.OPENJSON(@j) j",
		alias:  "j",
		rowset: "-",
	}, {
		name:   "a table hint is not a rowset",
		sql:    "SELECT | FROM dbo.Orders WITH (NOLOCK) o",
		alias:  "",
		rowset: "-",
	}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// The last ref: the function, after any table it is applied to.
			scope := scopeAtCursor(t, c.sql)
			if scope.Query == nil || len(scope.Query.From) == 0 {
				t.Fatalf("no FROM refs in scope for %q", c.sql)
			}
			ref := scope.Query.From[len(scope.Query.From)-1]
			if ref.Alias != c.alias {
				t.Errorf("alias = %q, want %q", ref.Alias, c.alias)
			}
			if got := rowsetSpec(ref.Rowset); got != c.rowset {
				t.Errorf("rowset = %q, want %q", got, c.rowset)
			}
		})
	}
}

// The WITH list ends where its own ')' does: what follows is the query's.
func TestRowsetListEndsAtItsOwnParen(t *testing.T) {
	scope := scopeAtCursor(t, "SELECT * FROM OPENJSON(@j) WITH (a int) AS j WHERE j.| = 1")
	if scope.Clause != ClauseColumn {
		t.Errorf("clause = %v, want ClauseColumn", scope.Clause)
	}
	if got := refNames(scope.Query); got != "OPENJSON j" {
		t.Errorf("refs = %q, want %q", got, "OPENJSON j")
	}
}

// A WITH followed by '(' is a hint or a rowset's list and starts nothing; a
// WITH naming a CTE still does, and a trailing one is not decided yet.
func TestDMLStatementStartsWithParenIsNotACTE(t *testing.T) {
	cases := []struct {
		sql  string
		want int
	}{
		{"SELECT * FROM t WITH (NOLOCK) WHERE a = 1", 1},
		{"SELECT TOP (5) WITH TIES a FROM t ORDER BY a", 1},
		{"SELECT TOP 5 PERCENT WITH TIES * FROM t ORDER BY a\nWITH c AS (SELECT 1 x) SELECT x FROM c", 2},
		{"DELETE TOP (10) t\nWITH c AS (SELECT 1 x) SELECT x FROM c", 2},
		{"SELECT TOP 1 @v\nWITH c AS (SELECT 1 x) SELECT x FROM c", 2},
		{"SELECT a FROM t\nWITH ties AS (SELECT 1 x) SELECT x FROM ties", 2},
		{"SELECT TOP (1) COUNT(*)\nWITH c AS (SELECT 1 x) SELECT x FROM c", 2},
		{"SELECT TOP 5\nWITH c AS (SELECT 1 x) SELECT x FROM c", 2},
		{"SELECT TOP (5) PERCENT\nWITH [c] AS (SELECT 1 x) SELECT x FROM c", 2},
		{"SELECT TOP 5\nWITH t (a) AS (SELECT 1) SELECT a FROM t", 2},
		{"SELECT TOP 5 WITH TIES a FROM t ORDER BY a\nSELECT 1", 2},
		{"SELECT TOP (5) WITH TIES (a + 1) AS b FROM t ORDER BY a", 1},
		{"SELECT TOP 5\nWITH XMLNAMESPACES ('u' AS p) SELECT 1", 2},
		{"SELECT TOP 5\nWITH ties AS (SELECT 1 x) SELECT x FROM ties", 2},
		{"SELECT * FROM OPENJSON(@j) WITH (a int) AS j", 1},
		{"INSERT INTO t WITH (TABLOCK) SELECT a FROM u", 1},
		{"UPDATE t WITH (ROWLOCK) SET a = 1", 1},
		{"SELECT a FROM t\nWITH c AS (SELECT 1 x) SELECT x FROM c", 2},
		{"SELECT a FROM t\nWITH XMLNAMESPACES ('urn:x' AS x) SELECT 1", 2},
		{"SELECT a FROM t\nWITH", 1},
		// The DML verb after a CTE list is the WITH's main statement; the next
		// one is not, nor is one after a WITH that only looks like a CTE's.
		{"WITH c AS (SELECT 1 x) INSERT INTO t SELECT x FROM c", 1},
		{"WITH c (x) AS (SELECT 1), d AS (SELECT x FROM c) INSERT t SELECT x FROM d", 1},
		{"WITH c AS (SELECT 1 x) INSERT INTO t SELECT x FROM c INSERT INTO t SELECT 1", 2},
		{"WITH c AS (SELECT 1 x) INSERT INTO t VALUES (1) SELECT 1", 2},
		{"WITH c AS (SELECT 1 x) UPDATE c SET x = 1 FROM c SELECT 1", 2},
		{"WITH c AS (SELECT 1 x) DELETE FROM c DELETE FROM t", 2},
		{"WITH c AS (SELECT 1 x) MERGE t USING c ON 1 = 1 WHEN NOT MATCHED THEN INSERT (x) VALUES (1)", 1},
		{"WITH c AS (SELECT 1 x) SELECT x FROM c INSERT INTO t VALUES (1)", 2},
		{"EXEC p WITH RESULT SETS ((a int)) INSERT INTO t VALUES (1)", 2},
		{"ALTER TABLE t WITH CHECK ADD CONSTRAINT k CHECK (a > 0) UPDATE t SET a = 1", 1},
		// ALTER TABLE's WITH CHECK starts nothing, nor does a foreign key's action.
		{"ALTER TABLE t WITH NOCHECK ADD CONSTRAINT k FOREIGN KEY (a) REFERENCES u (a) ON DELETE CASCADE ON UPDATE SET NULL", 0},
		{"ALTER TABLE t ADD CONSTRAINT k FOREIGN KEY (a) REFERENCES u (a) ON DELETE SET NULL ON UPDATE NO ACTION DELETE FROM t", 1},
		{"ALTER TABLE t ADD FOREIGN KEY (a) REFERENCES u (a) SET NOCOUNT ON DELETE FROM t", 1},
		// A statistics' WITH takes options, not a CTE.
		{"CREATE STATISTICS s ON t (a) WITH FULLSCAN, NORECOMPUTE", 0},
		{"CREATE STATISTICS s ON t (a) WITH SAMPLE 50 PERCENT SELECT 1", 1},
		{"UPDATE STATISTICS t WITH FULLSCAN", 1},
		{"ALTER LOGIN l WITH DEFAULT_DATABASE = d, DEFAULT_LANGUAGE = us_english, CHECK_POLICY = OFF", 0},
		{"CREATE STATISTICS s ON t (a) CREATE VIEW v AS WITH c AS (SELECT 1 x) SELECT x FROM c", 1},
		// A module's WITH takes options; one in its body may be a CTE.
		{"CREATE VIEW v WITH SCHEMABINDING AS", 0},
		{"CREATE VIEW v WITH SCHEMABINDING AS (SELECT 1 x)", 0},
		{"CREATE PROCEDURE p WITH RECOMPILE, ENCRYPTION AS", 0},
		{"CREATE PROCEDURE p WITH EXECUTE AS OWNER AS SELECT 1", 1},
		{"CREATE OR ALTER PROCEDURE p @a AS int WITH RECOMPILE AS SELECT 1", 1},
		{"CREATE FUNCTION f() RETURNS int WITH INLINE = OFF, RETURNS NULL ON NULL INPUT AS BEGIN RETURN 1 END", 0},
		{"CREATE TRIGGER tr ON t WITH EXECUTE AS CALLER AFTER INSERT AS SELECT 1", 1},
		{"CREATE VIEW v WITH SCHEMABINDING AS WITH c AS (SELECT 1 x) SELECT x FROM c", 1},
		{"WITH SCHEMABINDING AS (SELECT 1 AS x) SELECT x FROM SCHEMABINDING", 1},
		{"WITH RECOMPILE AS (SELECT 1 AS x) SELECT x FROM RECOMPILE", 1},
		{"GRANT CREATE VIEW TO u\nWITH c AS (SELECT 1 x) SELECT x FROM c", 2},
		// A RESTORE's FROM names its backup, no query's sources; a login's
		// FROM WINDOWS is followed by its options.
		{"RESTORE DATABASE x FROM DISK = 'a.bak' WITH REPLACE", 0},
		{"RESTORE DATABASE x FROM DATABASE_SNAPSHOT = 's'", 0},
		{"RESTORE DATABASE x FROM DISK = 'a.bak' SELECT 1 FROM t", 1},
		{"CREATE LOGIN l FROM WINDOWS WITH DEFAULT_DATABASE = d, DEFAULT_LANGUAGE = us_english", 0},
		{"RESTORE HEADERONLY FROM DISK = 'a.bak'\nSELECT 1 FROM t", 1},
		{"RESTORE VERIFYONLY FROM DISK = 'a.bak' WITH FILE = 1", 0},
		{"CREATE FULLTEXT INDEX ON t (a) KEY INDEX k ON c WITH CHANGE_TRACKING = OFF, NO POPULATION", 0},
		{"CREATE FULLTEXT INDEX ON t (a) KEY INDEX k WITH STOPLIST = SYSTEM SELECT 1", 1},
		{"ALTER FULLTEXT INDEX ON t ADD (a) WITH NO POPULATION", 0},
		{"CREATE FULLTEXT CATALOG c WITH ACCENT_SENSITIVITY = ON", 0},
		{"BACKUP DATABASE x TO DISK = 'a' WITH ENCRYPTION (ALGORITHM = AES_256, SERVER CERTIFICATE = c), STATS SELECT 1", 1},
		// Only a RESTORE's own FROM: a FROM-first query after statistics
		// or a BACKUP is one.
		{"CREATE STATISTICS s ON t (a)\nFROM t SELECT *", 1},
		{"BACKUP DATABASE x TO DISK = 'a'\nFROM t SELECT *", 1},
		{"RESTORE DATABASE x FROM DISK = 'a'\nFROM t SELECT *", 1},
		// A WITH right after a pending one continues its statement: one
		// start, at the first WITH (FuzzScope found it reported twice, at
		// the second).
		{"SELECT a FROM t\nWITH WITH c AS (SELECT 1 x) SELECT x FROM c", 2},
	}
	for _, c := range cases {
		buf := []rune(c.sql)
		tokens, _, _, _ := TokenizeRange(buf, 0, len(buf), false)
		if got := DMLStatementStarts(tokens); len(got) != c.want {
			t.Errorf("%q: starts = %v, want %d", c.sql, got, c.want)
		}
	}
	// A batch's tokens hold no ';': a CTE after statistics or a module's
	// header still starts at its WITH.
	for _, sql := range []string{
		"UPDATE STATISTICS t WITH FULLSCAN; WITH c AS (SELECT 1 x) SELECT x FROM c",
		"CREATE STATISTICS s ON t (a); WITH c AS (SELECT 1 x) SELECT x FROM c",
		"UPDATE STATISTICS t; DECLARE @a int; WITH c AS (SELECT 1 x) SELECT x FROM c",
		"CREATE VIEW v WITH SCHEMABINDING AS SELECT 1 x; WITH c AS (SELECT 1 x) SELECT x FROM c",
		// One named like an option too, with or without a column list.
		"CREATE FULLTEXT INDEX ON t (a) KEY INDEX k; WITH search AS (SELECT 1 x) SELECT x FROM search",
		"UPDATE STATISTICS t; WITH name AS (SELECT 1 x) SELECT x FROM name",
		"CREATE STATISTICS s ON t (a); WITH sample (x) AS (SELECT 1) SELECT x FROM sample",
		"BACKUP DATABASE d TO DISK = 'a'; WITH file AS (SELECT 1 x) SELECT x FROM file",
		"RESTORE DATABASE d FROM DISK = 'a'; WITH stats (x, y) AS (SELECT 1, (2)) SELECT x FROM stats",
	} {
		buf := []rune(sql)
		tokens, _, _, _ := TokenizeRange(buf, 0, len(buf), false)
		if got := DMLStatementStarts(tokens); !slices.Contains(got, strings.LastIndex(sql, "WITH ")) || !slices.IsSorted(got) {
			t.Errorf("%q: starts = %v, want one at the CTE's WITH", sql, got)
		} else if last := got[len(got)-1]; last != strings.LastIndex(sql, "WITH ") {
			t.Errorf("%q: starts = %v, want none after the CTE's WITH", sql, got)
		}
	}
	// Nor does a FROM-first query after them lose its start.
	for _, sql := range []string{
		"CREATE STATISTICS s ON t (a)\nFROM t SELECT *",
		"BACKUP DATABASE x TO DISK = 'a'\nFROM t SELECT *",
		"RESTORE DATABASE x FROM DISK = 'a'\nFROM t SELECT *",
		"RESTORE LOG x WITH RECOVERY\nFROM t SELECT *",
		"SELECT Restore, a FROM t\nFROM u SELECT *",
	} {
		buf := []rune(sql)
		tokens, _, _, _ := TokenizeRange(buf, 0, len(buf), false)
		if got := DMLStatementStarts(tokens); !slices.Contains(got, strings.LastIndex(sql, "FROM ")) {
			t.Errorf("%q: starts = %v, want one at the query's FROM", sql, got)
		}
	}
}
