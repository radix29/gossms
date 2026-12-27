package safety

import (
	"fmt"
	"slices"
	"testing"
)

func TestDestructive(t *testing.T) {
	for _, c := range []struct {
		script string
		want   []string // "line verb object"
	}{
		// WHERE of its own, and one that is not.
		{"DELETE FROM dbo.t", []string{"1 DELETE dbo.t"}},
		{"UPDATE [dbo].[my t] SET a = 1", []string{"1 UPDATE [dbo].[my t]"}},
		{"DELETE dbo.t WHERE id = 1", nil},
		{"UPDATE t SET a = 1 WHERE id = 1", nil},
		{"DELETE t WHERE CURRENT OF c", nil},
		{"UPDATE t SET a = (SELECT MAX(b) FROM s WHERE s.id = 1)", []string{"1 UPDATE t"}},
		{"DELETE TOP (10) FROM t", []string{"1 DELETE t"}},
		{"DELETE t OUTPUT deleted.id INTO dbo.log", []string{"1 DELETE t"}},
		{"DELETE t -- WHERE id = 1", []string{"1 DELETE t"}},
		{"UPDATE t SET a = 'WHERE', [where] = 1 /* WHERE */", []string{"1 UPDATE t"}},
		{"SELECT 'DELETE t' -- DROP TABLE t\n/* TRUNCATE TABLE t */", nil},
		{"SELECT [delete], \"update\" FROM t", nil},

		// The next statement's WHERE is not this one's.
		{"DELETE t\nSELECT * FROM t WHERE a = 1", []string{"1 DELETE t"}},
		{"DELETE t; DELETE u WHERE a = 1;\nUPDATE v SET a = 1", []string{"1 DELETE t", "2 UPDATE v"}},
		{"SELECT 1\nGO\n\nDELETE t\nGO 5\nDROP TABLE u", []string{"4 DELETE t", "6 DROP TABLE u"}},
		{"SELECT 1\r\nGO\r\nDELETE t\r\n", []string{"3 DELETE t"}},

		// Behind control flow.
		{"IF EXISTS (SELECT 1 FROM t WHERE a = 1) DELETE t", []string{"1 DELETE t"}},
		{"IF @a = 1 DELETE t WHERE a = 1 ELSE DELETE u", []string{"1 DELETE u"}},
		{"IF @a = 1 DELETE t ELSE DELETE u WHERE a = 1", []string{"1 DELETE t"}},
		{"BEGIN TRY\nDELETE t\nEND TRY BEGIN CATCH THROW END CATCH", []string{"2 DELETE t"}},
		{"IF 1 = 1 DROP TABLE t ELSE TRUNCATE TABLE u", []string{"1 DROP TABLE t", "1 TRUNCATE TABLE u"}},

		// Joins: the target's side decides.
		{"UPDATE t SET a = s.a FROM dbo.t JOIN s ON s.id = t.id", nil},
		{"UPDATE x SET a = 1 FROM dbo.t AS x INNER HASH JOIN s ON s.id = x.id", nil},
		{"UPDATE dbo.t SET a = 1 FROM dbo.t x JOIN s ON s.id = x.id", nil},
		{"DELETE x FROM dbo.t x LEFT JOIN s ON s.id = x.id", []string{"1 DELETE dbo.t"}},
		{"DELETE x FROM s LEFT OUTER JOIN dbo.t x ON s.id = x.id", nil},
		{"DELETE x FROM dbo.t x RIGHT JOIN s ON s.id = x.id", nil},
		{"DELETE x FROM dbo.t x FULL JOIN s ON s.id = x.id", []string{"1 DELETE dbo.t"}},
		{"DELETE x FROM dbo.t x LEFT JOIN s ON s.id = x.id JOIN r ON r.id = x.id", nil},
		{"DELETE x FROM dbo.t x CROSS JOIN s", []string{"1 DELETE dbo.t"}},
		{"DELETE x FROM s CROSS JOIN dbo.t x", []string{"1 DELETE dbo.t"}},
		{"DELETE x FROM s RIGHT JOIN dbo.t x ON s.id = x.id", []string{"1 DELETE dbo.t"}},
		{"DELETE x FROM s FULL OUTER JOIN dbo.t x ON s.id = x.id", []string{"1 DELETE dbo.t"}},
		{"DELETE x FROM dbo.t x, s", []string{"1 DELETE dbo.t"}},
		{"DELETE x FROM dbo.t x, r JOIN s ON s.id = r.id", []string{"1 DELETE dbo.t"}},
		{"UPDATE t SET a = 1 FROM r JOIN s ON s.id = r.id", []string{"1 UPDATE t"}},
		{"UPDATE t SET a = v.a FROM t CROSS APPLY dbo.f(t.id) v", []string{"1 UPDATE t"}},
		{"UPDATE t SET a = IIF(a IS DISTINCT FROM 1, 1, 2)", []string{"1 UPDATE t"}},
		{"UPDATE t SET a = CASE WHEN a IS DISTINCT FROM b THEN 1 END FROM t JOIN s ON s.id = t.id", nil},

		// CTEs and derived tables.
		{"WITH c AS (SELECT * FROM t WHERE a = 1) DELETE c", nil},
		{"WITH c AS (SELECT * FROM t) DELETE FROM c", []string{"1 DELETE c"}},
		{"WITH c (a) AS (SELECT a FROM t) DELETE FROM c WHERE a > 1", nil},
		{"WITH c AS (SELECT 1 a WHERE 1 = 1), d AS (SELECT * FROM t) DELETE d", []string{"1 DELETE d"}},
		{"WITH c AS (SELECT id FROM s WHERE a = 1) DELETE t", []string{"1 DELETE t"}},
		{"WITH c AS (SELECT id FROM s) DELETE t FROM t JOIN c ON c.id = t.id", nil},
		{"WITH c AS (SELECT t.* FROM t JOIN s ON s.id = t.id) UPDATE c SET a = 1", nil},
		{"DELETE x FROM (SELECT * FROM t WHERE a = 1) x", nil},
		{"DELETE x FROM (SELECT * FROM t) AS x", []string{"1 DELETE x"}},

		// Temporary tables and table variables.
		{"DELETE #t; DELETE @t; TRUNCATE TABLE #t; DROP TABLE #t; UPDATE tempdb..#t SET a = 1", nil},
		{"DELETE x FROM #t x; DELETE X FROM @t x", nil},
		{"DROP TABLE #a, dbo.b, #c, d", []string{"1 DROP TABLE dbo.b, d"}},

		// TRUNCATE and DROP.
		{"TRUNCATE TABLE dbo.t WITH (PARTITIONS (1))", []string{"1 TRUNCATE TABLE dbo.t"}},
		{"DROP TABLE IF EXISTS dbo.t", []string{"1 DROP TABLE dbo.t"}},
		{"DROP DATABASE IF EXISTS a, [b c]", []string{"1 DROP DATABASE a, [b c]"}},
		{"DROP DATABASE SCOPED CREDENTIAL c; DROP DATABASE AUDIT SPECIFICATION s; DROP DATABASE ENCRYPTION KEY", nil},
		{"DROP VIEW v; DROP INDEX i ON t; ALTER TABLE t DROP COLUMN c", nil},

		// Verbs that are not a statement's.
		{"CREATE PROC p AS DELETE t DROP TABLE u\nGO\nDROP TABLE v", []string{"3 DROP TABLE v"}},
		{"CREATE TRIGGER g ON t AFTER DELETE, UPDATE AS IF UPDATE(a) DELETE u", nil},
		{"UPDATE STATISTICS t", nil},
		{"GRANT SELECT, UPDATE, DELETE ON t TO u", nil},
		{"CREATE TABLE t (a int REFERENCES s ON DELETE CASCADE ON UPDATE SET NULL)", nil},
		{"DECLARE c CURSOR FOR SELECT a FROM t FOR UPDATE OF a", nil},
		{"MERGE t USING s ON s.id = t.id WHEN MATCHED THEN DELETE;", nil},
		{"INSERT t SELECT 1", nil},
		{"EXEC ('DROP TABLE t')", nil},
	} {
		var got []string
		for _, d := range Destructive(c.script) {
			got = append(got, fmt.Sprintf("%d %s %s", d.Line, d.Verb, d.Object))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q:\n got %q\nwant %q", c.script, got, c.want)
		}
	}
}
