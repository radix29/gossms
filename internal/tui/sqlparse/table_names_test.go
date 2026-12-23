package sqlparse

import (
	"slices"
	"testing"
)

func TestTableNames(t *testing.T) {
	for _, c := range []struct {
		sql  string
		want []string
	}{
		{"SELECT * FROM a, dbo.b x JOIN [c d] ON 1=1 LEFT HASH JOIN db.dbo.e ON 1=1", []string{"a", "dbo.b", "[c d]", "db.dbo.e"}},
		{"SELECT (SELECT 1 FROM a) FROM (SELECT * FROM b) d WHERE EXISTS (SELECT 1 FROM db..c)", []string{"b", "a", "db..c"}},
		{"SELECT 1 FROM a UNION ALL SELECT 2 FROM b ORDER BY 1", []string{"a", "b"}},
		{"SELECT 1 FROM a\nSELECT 1 FROM b\nGO\nSELECT 1 FROM c", []string{"a", "b", "c"}},
		{"SELECT 1 FROM\nGO\nSELECT 1", nil},
		// Targets.
		{"INSERT INTO a (x) SELECT x FROM b", []string{"a", "b"}},
		{"INSERT dbo.a (x) VALUES (1)", []string{"dbo.a"}},
		{"INSERT a EXEC p", []string{"a"}},
		{"UPDATE a SET x = 1; DELETE b; DELETE FROM c WHERE x = 1", []string{"a", "b", "c"}},
		{"MERGE INTO a USING b ON a.x = b.x WHEN MATCHED THEN DELETE OUTPUT deleted.x;", []string{"a", "b"}},
		{"MERGE a t USING b s ON t.x = s.x WHEN MATCHED THEN UPDATE SET x = 1 WHEN NOT MATCHED THEN INSERT (x) VALUES (1);", []string{"a", "b"}},
		// A bare name that is an alias or a CTE.
		{"UPDATE x SET y = 1 FROM a x; DELETE z FROM b z", []string{"a", "b"}},
		{"WITH c AS (SELECT * FROM a) INSERT INTO b SELECT * FROM c", []string{"a", "b"}},
		{"WITH c AS (SELECT * FROM a UNION ALL SELECT * FROM c) SELECT * FROM c JOIN dbo.c ON 1=1", []string{"a", "dbo.c"}},
		// Made by the script.
		{"CREATE TABLE dbo.a (x int)\nSELECT * FROM a", nil},
		{"SELECT * FROM v\nGO\nCREATE OR ALTER VIEW v AS SELECT * FROM b", []string{"b"}},
		{"SELECT * INTO dbo.a FROM b; SELECT * FROM dbo.A", []string{"b"}},
		{"CREATE SYNONYM s FOR a; SELECT * FROM s", nil},
		{"SELECT * FROM a; EXEC sp_rename 'b', 'a'", nil},
		// Not a catalog table.
		{"SELECT * FROM #t, @t, f(1), dbo.g(), srv.db.dbo.t, OPENJSON(@j) WITH (a int)", nil},
		{"SELECT * FROM a CROSS APPLY a.x.nodes('/r') n(c)", []string{"a"}},
		{"DECLARE c CURSOR FOR SELECT x FROM a FOR UPDATE OF x; FETCH NEXT FROM c INTO @x", []string{"a"}},
		{"CREATE TRIGGER t ON dbo.a AFTER INSERT, UPDATE AS BEGIN IF UPDATE(x) INSERT INTO b SELECT * FROM inserted END", []string{"b"}},
		{"RESTORE DATABASE d FROM DISK = 'x'; UPDATE STATISTICS dbo.a", nil},
		{"CREATE USER u FROM LOGIN l; REVOKE SELECT ON a FROM u; BULK INSERT a FROM 'f'", nil},
		{"SELECT TRIM('x' FROM y), 1 WHERE a IS DISTINCT FROM b", nil},
		{"SELECT 1 FROM a FOR XML PATH; SELECT 1 FROM b OPTION (RECOMPILE)", []string{"a", "b"}},
		{"-- FROM a\nSELECT 'FROM b' /* FROM c */", nil},
		{"SELECT * FROM <t, sysname, x>; SELECT * FROM {t}; SELECT * FROM $(t); SELECT * FROM [$(d)].dbo.t", nil},
		{"SELECT * FROM dbo.", nil},
		// Module bodies and conditions.
		{"CREATE PROC p AS SELECT * FROM a", []string{"a"}},
		{"CREATE PROC p AS BEGIN IF EXISTS (SELECT 1 FROM a) SELECT * FROM b END", []string{"a", "b"}},
		{"DECLARE @x int = (SELECT MAX(x) FROM a)", []string{"a"}},
		// USE.
		{"USE d; SELECT * FROM a", []string{"a@d"}},
		{"SELECT * FROM a, m.dbo.b\nUSE d\nSELECT * FROM c", []string{"m.dbo.b", "c@d"}},
	} {
		buf := []rune(c.sql)
		var got []string
		for _, n := range TableNames(buf) {
			text := string(buf[n.Start:n.End])
			if n.Use != "" {
				text += "@" + n.Use
			}
			got = append(got, text)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q:\n got %q\nwant %q", c.sql, got, c.want)
		}
	}
}
