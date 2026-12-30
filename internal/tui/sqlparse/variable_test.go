package sqlparse

import (
	"strings"
	"testing"
)

// variablesAt renders the variables usable at the | in sql, asked of a cold
// BatchCache, and the position's use.
func variablesAt(t *testing.T, sql string) (string, VariableUse) {
	t.Helper()
	head, tail, ok := strings.Cut(sql, "|")
	if !ok {
		t.Fatalf("%q has no | cursor", sql)
	}
	var lines [][]rune
	for l := range strings.SplitSeq(head+tail, "\n") {
		lines = append(lines, []rune(l))
	}
	buf := FlattenLinesInto(nil, lines)
	upTo := len([]rune(head))
	row := strings.Count(head, "\n")
	at := upTo
	for at > 0 && buf[at-1] == '@' {
		at--
	}
	var pc PrefixCache
	pre := pc.Scan(lines, buf, row, upTo, TextRevision{})
	var c BatchCache
	vars, use := c.Variables(lines, buf, row, pre.BatchStart, at)
	var out []string
	for _, v := range vars {
		s := v.Name + " " + v.Type
		if v.ReadOnly {
			s += " readonly"
		}
		out = append(out, s)
	}
	return strings.Join(out, "; "), use
}

func TestScanVariables(t *testing.T) {
	for _, c := range []struct{ sql, want string }{
		{"DECLARE @a int, @b AS NVarChar( 50 ) = N'x, y', @c decimal(18,2) = 1.5; SELECT @|", "@a int; @b nvarchar( 50 ); @c decimal(18,2)"},
		{"DECLARE @a dbo.Money, @b [My Type], @c xml(dbo.S) SELECT @|", "@a dbo.Money; @b [My Type]; @c xml(dbo.S)"},
		{"DECLARE @a int = (SELECT MAX(x) FROM t), @b int = CASE WHEN 1 = 1 THEN 1 ELSE 2 END\nPRINT @|", "@a int; @b int"},
		{"DECLARE @t TABLE (id int, n int), @a int SELECT @|", "@t table; @a int"},
		{"DECLARE c CURSOR FOR SELECT 1; DECLARE @k CURSOR; OPEN @|", "@k cursor"},
		// After the cursor, across GO, in a comment or a literal: not declared.
		{"SELECT @|; DECLARE @a int", ""},
		{"DECLARE @a int\nGO\nSELECT @|", ""},
		{"/* DECLARE @a int */ PRINT 'DECLARE @b int' SELECT @|", ""},
		// One DECLARE's items cannot read each other.
		{"DECLARE @z int; DECLARE @a int = 1, @b int = @|", "@z int"},
		{"DECLARE @a int = 1;\nEXEC p @|", "@a int"},
		// Routines.
		{"CREATE PROCEDURE dbo.p @a int, @b varchar(10) = 'x' OUTPUT AS SELECT @|", "@a int; @b varchar(10)"},
		{"CREATE OR ALTER PROC p (@a AS int = NULL, @t dbo.Ids READONLY) WITH EXECUTE AS OWNER, RECOMPILE AS BEGIN DECLARE @c int; SET @|", "@a int; @t dbo.Ids readonly; @c int"},
		{"ALTER FUNCTION f(@a int) RETURNS int BEGIN RETURN @|", "@a int"},
		{"CREATE FUNCTION f(@a int) RETURNS TABLE RETURN SELECT @|", "@a int"},
		{"CREATE FUNCTION f(@a int) RETURNS @r TABLE (x int, y AS x + 1) AS BEGIN INSERT @|", "@a int; @r table"},
		{"CREATE TRIGGER tr ON dbo.x AFTER INSERT AS DECLARE @n int; SET @|", "@n int"},
		{"DECLARE @old int\nCREATE PROCEDURE p @a int AS SELECT @|", "@a int"},
		{"DECLARE @a int; GRANT CREATE PROCEDURE TO u; SELECT @|", "@a int"},
	} {
		if got, use := variablesAt(t, c.sql); got != c.want || use == VariableNone {
			t.Errorf("%q: variables = %q (use %d), want %q", c.sql, got, use, c.want)
		}
	}
}

func TestVariableUseAt(t *testing.T) {
	for use, sqls := range map[VariableUse][]string{
		VariableNone: {
			"@|", "SELECT 1; @|", "DECLARE @|", "DECLARE @a int, @|", "DECLARE @a int = 1, @|",
			"CREATE PROCEDURE p @|", "CREATE PROCEDURE p @a int, @|", "CREATE FUNCTION f(@|)", "CREATE FUNCTION f() RETURNS @|",
			"CREATE PROCEDURE p @a AS @|", "DROP TABLE @|", "SELECT 1 AS @|", "SELECT * FROM t @|", "SELECT * FROM t AS @|",
			"SELECT * FROM t CROSS APPLY @|",
		},
		VariableTable: {
			"SELECT * FROM @|", "SELECT * FROM t JOIN @|", "SELECT * FROM t, @|", "SELECT * FROM t WITH (NOLOCK), @|",
			"SELECT * FROM a JOIN b ON a.x = b.x, @|", "INSERT @|", "INSERT INTO @|", "DELETE @|", "DELETE FROM @|", "UPDATE @|",
			"MERGE @|", "MERGE t USING @|", "DELETE t OUTPUT deleted.id INTO @|", "SELECT * FROM (SELECT * FROM @|",
			"WITH x AS (SELECT * FROM @|",
		},
		VariableLocal: {
			"SET @|", "UPDATE t SET @|", "EXEC @|", "FETCH NEXT FROM c INTO @|", "FETCH c INTO @a, @|", "FETCH NEXT FROM @|", "OPEN @|",
		},
		VariableValue: {
			"SELECT @|", "SELECT DISTINCT @|", "SELECT TOP (@|", "SELECT TOP (5) @|", "SELECT TOP 5 @|", "SELECT a, @|", "SELECT 2 * @|",
			"SELECT * FROM t WHERE x = @|", "SELECT * FROM t WHERE x IN (1, @|", "SELECT * FROM t WHERE x BETWEEN @|",
			"SELECT * FROM t WHERE x = 'a' + @|", "SELECT * FROM OPENJSON(@|", "SELECT * FROM dbo.f(1, @|", "SELECT TRIM('a' FROM @|",
			"SELECT 1 WHERE 1 IS DISTINCT FROM @|", "SELECT * FROM t\nIF @|", "SELECT * FROM t\nPRINT @|", "SELECT * FROM t\nWHILE @|",
			"SELECT * FROM t\nRETURN @|", "SELECT * FROM t\nRAISERROR('x', 16, @|", "SELECT * FROM t ORDER BY 1 OFFSET @|",
			"SELECT * FROM t FOR SYSTEM_TIME AS OF @|", "INSERT INTO t VALUES (@|", "UPDATE t SET x = @|", "SET @a = @|",
			"EXEC dbo.p @|", "EXEC @rc = dbo.p @|", "EXEC p @a, @|", "SELECT * FROM t\nEXEC p @a OUTPUT, @|", "EXEC p @x = @|",
			"sp_help @|", "SELECT CASE WHEN @|", "DECLARE @a int = @|", "THROW 50000, @|", "WAITFOR DELAY @|",
			"DELETE FROM t OUTPUT deleted.a, @|",
			"SELECT d AT TIME ZONE @|", "SELECT * FROM t WHERE d AT TIME ZONE 'UTC' AT TIME ZONE @|",
		},
	} {
		for _, sql := range sqls {
			if _, got := variablesAt(t, sql); got != use {
				t.Errorf("%q: use = %d, want %d", sql, got, use)
			}
		}
	}
}

// Variables shares the token cache with Bindings, which must still notice an
// edit Variables synced first.
func TestVariablesLeavesBindingsFresh(t *testing.T) {
	var c BatchCache
	ask := func(sql string) ([][]rune, []rune) {
		lines := [][]rune{[]rune(sql)}
		return lines, FlattenLinesInto(nil, lines)
	}
	lines, buf := ask("CREATE TABLE #a (x int) SELECT ")
	c.Bindings(lines, buf, 0)
	lines, buf = ask("CREATE TABLE #b (x int) SELECT ")
	c.Variables(lines, buf, 0, 0, len(buf))
	if got := c.Bindings(lines, buf, 0); len(got) != 1 || got[0].Name != "#b" {
		t.Errorf("Bindings after Variables = %v, want #b", got)
	}
}
