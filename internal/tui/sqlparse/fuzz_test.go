package sqlparse

import (
	"strings"
	"testing"
)

// fuzzMaxRunes bounds a fuzz input: each cursor position re-tokenizes the
// prefix, so the per-input cost is quadratic.
const fuzzMaxRunes = 600

// FuzzScope runs every scope entry point at every cursor position of
// arbitrary text, as the editor does at every keystroke while completion is
// open. The seeds are the golden corpus (diffCorpus and its fragments) and run
// in plain go test; fuzzing is on demand:
//
//	go test ./internal/tui/sqlparse -run XXX -fuzz FuzzScope -fuzztime 60s
func FuzzScope(f *testing.F) {
	for _, name := range sortedCorpusNames() {
		f.Add(diffCorpus[name])
	}
	for _, s := range fragments {
		f.Add(s)
	}
	f.Add(strings.Join(fragments, "\n"))
	for _, s := range forwardCases {
		f.Add(s)
	}
	f.Add("DECLARE @a int = 1, @t TABLE (x int); FETCH c INTO @a, @")
	f.Add("CREATE FUNCTION f(@a AS int, @b dbo.T READONLY) RETURNS @r TABLE (x int) AS BEGIN INSERT @r SELECT @")
	f.Add("SELECT * FROM a, b JOIN c CROSS JOIN d JOIN e ON 1=1 ON a.x=b.y JOIN () ON")
	f.Add("EXEC @rc = [a b]..p 1, N'x', @b = -$2.5 OUTPUT, @c = DEFAULT, @d")
	f.Add("ALTER TABLE t WITH CHECK ADD CONSTRAINT k FOREIGN KEY (a) REFERENCES [u v] (b) ON DELETE SET NULL, c AS (a), d int DEFAULT (1) CHECK (")
	f.Add("CREATE TABLE a..x (a int, INDEX i (a) INCLUDE (b) WHERE b > 1 WITH (x = 1) ON [f], PRIMARY KEY (a DESC, ) ON ps(a) DROP INDEX IF EXISTS i ON t, ")
	f.Add("INSERT TOP (1) INTO [a b]..t WITH (TABLOCK) (x, [y], ) SELECT a.*, 'x' b, *, FROM a, (SELECT *) d (z)")
	f.Add("ALTER DATABASE [a b] SET QUERY_STORE = ON (x = (1), y), RECOVERY FULL WITH ROLLBACK AFTER 5 SET a..b, , c.")
	f.Add("DISABLE TRIGGER a..[b c], ALL ON ALL UPDATE STATISTICS t (s, ALTER USER u WITH LOGIN = l, DEFAULT_SCHEMA = s ALTER AUTHORIZATION ON TO TO")
	f.Add("DELETE TOP (1) PERCENT FROM a..t WITH (INDEX (i), FORCESEEK (i (a))) FROM (b x WITH (NOLOCK) JOIN c ON 1=1), d FOR SYSTEM_TIME FROM @a TO @b e WITH (")
	f.Add("INSERT INTO a..t WITH (TABLOCK) (x) EXEC @r = [p q] 1, @a = N'x', @b = @c OUT WITH RECOMPILE, RESULT SETS ((x int)), EXEC ('a') WITH EXEC @p WITH ")
	f.Add("CREATE OR ALTER TRIGGER a.[b c] ON d..e WITH EXECUTE AS 'x', ENCRYPTION INSTEAD OF INSERT, UPDATE NOT FOR REPLICATION, AS ALTER TRIGGER ON ALL SERVER FOR LOGON")
	f.Add("SELECT*")
	f.Add("SELECT v.* EXCLUDE (a, v.b) RENAME (c AS d) REPLACE (f(x, 1) AS e) NOT LIKE N'x%', * LIKE 'y' FROM (SELECT * EXCLUDE (")
	f.Add("CREATE FUNCTION Returns(@a int) RETURNS int BEGIN IF 1=1 RETURN 0 ELSE RETURN dbo.f(1) + CASE WHEN 1=1 THEN 2 END; END")
	f.Add("USE a; WITH c AS (SELECT 1 x) INSERT dbo.t OUTPUT 1 INTO u SELECT * FROM c, [d e]..f WHERE EXISTS (FROM g)\nGO\nSELECT 1 FROM")
	f.Fuzz(func(t *testing.T, text string) {
		buf := []rune(text)
		if len(buf) > fuzzMaxRunes {
			return
		}
		all, _, _, _ := TokenizeRange(buf, 0, len(buf), false)
		checkTokens(t, text, all, 0, len(buf))

		prev := -1
		for _, off := range DMLStatementStarts(all) {
			if off <= prev || off < 0 || off > len(buf) {
				t.Fatalf("DMLStatementStarts(%q): %d after %d, outside [0,%d] or out of order", text, off, prev, len(buf))
			}
			prev = off
		}
		ScanBindings(all)
		for _, n := range TableNames(buf) {
			if n.Start < 0 || n.Start >= n.End || n.End > len(buf) {
				t.Fatalf("TableNames(%q): %+v out of range", text, n)
			}
		}
		CarryTempBindings(CarryTempBindings(nil, all), all)

		for upTo := 0; upTo <= len(buf); upTo++ {
			pre, _, semi, _ := TokenizeRange(buf, 0, upTo, false)
			checkTokens(t, text, pre, 0, upTo)
			if semi < 0 || semi > upTo {
				t.Fatalf("TokenizeRange(%q, 0, %d): boundary %d out of range", text, upTo, semi)
			}
			if _, _, from, _ := TokenContext(pre, upTo); from < 0 || from > upTo {
				t.Fatalf("TokenContext(%q, %d): replaceFrom %d out of range", text, upTo, from)
			}
			QualifierChain(pre, upTo)
			CurrentClause(pre)
			ScanVariables(buf, pre, semi)
			VariableUseAt(buf, pre, upTo)
			ProcedureCallAt(buf, pre, upTo, upTo)
			CallPlaceAt(buf, pre, upTo)
			InsertColumnsAt(buf, pre, upTo, upTo)
			DDLAt(pre)
			SettingAt(buf, 0, upTo)
			OptionListAt(buf, 0, upTo)
			TriggerEventsAt(buf, pre, upTo)
			TableHintsAt(buf, pre, upTo)
			CreatedColumns(all)
			if start, ok := ReturnValueAt(buf, pre, upTo); ok && (start < 0 || start > upTo) {
				t.Fatalf("ReturnValueAt(%q, %d) = %d: out of range", text, upTo, start)
			}
			ParseFromScope(pre)
			if q := ScopeAt(all, upTo).Query; q != nil {
				q.NamesCertain(buf)
				if start, _, ok := q.StarAt(buf, upTo); ok && (start < 0 || start > upTo) {
					t.Fatalf("StarAt(%q, %d) = %d: out of range", text, upTo, start)
				}
				for _, j := range q.Joins {
					for _, i := range append(append([]int{}, j.Left...), j.Right...) {
						if i < 0 || i >= len(q.From) {
							t.Fatalf("ScopeAt(%q, %d): join side %d outside %d refs", text, upTo, i, len(q.From))
						}
					}
				}
			}
			if start, end := NarrowToDMLStatement(all, 0, len(buf), upTo); start < 0 || start > end || end > len(buf) {
				t.Fatalf("NarrowToDMLStatement(%q, %d) = %d, %d: out of range", text, upTo, start, end)
			}
		}
	})
}

// checkTokens fails unless tokens start in [from, upTo) in ascending order.
func checkTokens(t *testing.T, text string, tokens []Token, from, upTo int) {
	t.Helper()
	prev := from - 1
	for _, tok := range tokens {
		if tok.Start <= prev || tok.Start >= upTo {
			t.Fatalf("TokenizeRange(%q, %d, %d): token %+v after %d or past the limit", text, from, upTo, tok, prev)
		}
		prev = tok.Start
	}
}
