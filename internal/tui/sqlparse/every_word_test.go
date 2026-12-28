package sqlparse

import (
	"strings"
	"testing"
)

// Completion reads a statement at every word as it is typed, on the UI
// goroutine: none may panic, the name not typed yet included.
func TestStatementsReadAtEveryWord(t *testing.T) {
	for _, s := range []string{
		"ALTER DATABASE d SET QUERY_STORE = ON ( OPERATION_MODE = READ_WRITE , MAX_STORAGE_SIZE_MB = 1 ) , RECOVERY FULL WITH ROLLBACK AFTER 5 SECONDS",
		"SET TRANSACTION ISOLATION LEVEL READ COMMITTED",
		"SET STATISTICS IO , TIME ON",
		"SET IDENTITY_INSERT a . b . c ON",
		"ALTER TABLE a . b WITH CHECK ADD CONSTRAINT k FOREIGN KEY ( x ) REFERENCES c . d ( y ) ON DELETE SET NULL ON UPDATE CASCADE",
		"ALTER TABLE t ALTER COLUMN a int NOT NULL",
		"ALTER TABLE t DROP CONSTRAINT IF EXISTS k , COLUMN a",
		"ALTER TABLE t SWITCH PARTITION 1 TO a . b PARTITION 2",
		"ALTER TABLE t NOCHECK CONSTRAINT k , l",
		"ALTER INDEX i ON a . b REBUILD PARTITION = 1 WITH ( ONLINE = ON )",
		"ALTER INDEX ALL ON a . . b SET ( ALLOW_ROW_LOCKS = ON )",
		"ALTER TABLE a . b SET ( SYSTEM_VERSIONING = ON ( HISTORY_TABLE = c . d ) )",
		"ALTER TABLE t WITH CHECK ADD x int , CONSTRAINT k UNIQUE ( x ) WITH ( ONLINE = ON )",
		"ALTER DATABASE d SET RECOVERY FULL , QUERY_STORE = ON ( QUERY_CAPTURE_POLICY = ( EXECUTION_COUNT = 1 ) )",
		"ALTER DATABASE SCOPED CONFIGURATION FOR SECONDARY SET MAXDOP = PRIMARY",
		"ALTER DATABASE SCOPED CONFIGURATION CLEAR PROCEDURE_CACHE",
		"CREATE TABLE t ( x int PRIMARY KEY WITH ( FILLFACTOR = 1 ) ) WITH ( LEDGER = ON ( LEDGER_VIEW = a . b ( c = d ) ) )",
		"ALTER SCHEMA s TRANSFER OBJECT :: a . b",
		"ALTER AUTHORIZATION ON SCHEMA :: s TO r",
		"CREATE TABLE a . b ( x int NOT NULL DEFAULT ( 1 ) , y AS ( x + 1 ) , CONSTRAINT k CHECK ( x > 1 ) , INDEX i ( x DESC ) INCLUDE ( y ) WHERE x > 1 ) ON s ( x )",
		"CREATE TABLE t AS CLONE OF a . b",
		"CREATE UNIQUE NONCLUSTERED INDEX i ON a . b ( x DESC , y ) INCLUDE ( z ) WHERE x IS NOT NULL WITH ( ONLINE = ON ) ON s ( x )",
		"CREATE STATISTICS s ON t ( x , y ) WHERE x > 1 WITH FULLSCAN",
		"CREATE SYNONYM a . s FOR b . c . d",
		"CREATE TYPE a . t AS TABLE ( x int PRIMARY KEY )",
		"CREATE OR ALTER TRIGGER a . t ON b . c AFTER INSERT , UPDATE AS SELECT 1",
		"CREATE FUNCTION f ( @a int ) RETURNS @r TABLE ( x int ) AS BEGIN INSERT INTO @r ( x ) VALUES ( @a ) RETURN END",
		"DROP INDEX IF EXISTS i ON a . b , j ON c",
		"DROP TRIGGER IF EXISTS a . t ON DATABASE",
		"DISABLE TRIGGER a . t , u ON ALL SERVER",
		"ENABLE TRIGGER ALL ON a . b",
		"UPDATE STATISTICS a . b ( s , t ) WITH FULLSCAN",
		"DROP STATISTICS a . b . s , c . t",
		"DROP SERVER ROLE r",
		"ALTER AUTHORIZATION ON TO TO r",
		"ALTER AUTHORIZATION ON SERVER ROLE :: s TO r",
		"ALTER SERVER ROLE r ADD MEMBER m",
		"ALTER USER u WITH NAME = v , DEFAULT_SCHEMA = s , LOGIN = l",
		"CREATE USER u FOR LOGIN l WITH DEFAULT_SCHEMA = s",
		"CREATE PARTITION SCHEME p AS PARTITION f ALL TO ( [PRIMARY] , g )",
		"ALTER PARTITION SCHEME p NEXT USED g",
		"ALTER DATABASE CURRENT ADD FILE ( NAME = a ) TO FILEGROUP g",
		"CREATE FULLTEXT INDEX ON t ( a ) KEY INDEX i ON c",
		"SELECT p . x FROM a . b AS t PIVOT ( SUM ( v ) FOR y IN ( [2005] , [2006] ) ) AS p WHERE p . x = 1",
		"SELECT u . x FROM t UNPIVOT ( v FOR y IN ( a , b ) ) AS u ORDER BY u . x",
		"SELECT * FROM t AS a CROSS APPLY dbo . f ( a . x ) AS b OUTER APPLY ( SELECT TOP ( 1 ) * FROM c WHERE c . x = b . x ) AS d",
		"WITH c ( x ) AS ( SELECT 1 UNION ALL SELECT x + 1 FROM c ) SELECT x FROM c OPTION ( MAXRECURSION 0 )",
		"MERGE INTO a . b AS t USING ( SELECT 1 AS x ) AS s ON t . x = s . x WHEN MATCHED THEN UPDATE SET x = s . x WHEN NOT MATCHED THEN INSERT ( x ) VALUES ( s . x ) OUTPUT $action ;",
		"INSERT INTO a . b ( x , y ) OUTPUT inserted . x INTO @t ( x ) SELECT x , y FROM c",
		"DECLARE @a int = 1 , @t TABLE ( x int )",
		"EXEC @rc = a . b . p @x = 1 , @y = @z OUTPUT",
	} {
		words := strings.Fields(s)
		for n := range len(words) + 1 {
			text := strings.Join(words[:n], " ") + " "
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%q: %v", text, r)
					}
				}()
				buf := []rune(text)
				at := len(buf)
				tokens, _, semi, _ := TokenizeRange(buf, 0, at, false)
				DDLAt(tokens)
				SettingAt(buf, 0, at)
				OptionListAt(buf, 0, at)
				CreatedColumns(tokens)
				InsertColumnsAt(buf, tokens, at, at)
				ProcedureCallAt(buf, tokens, at, at)
				ReturnValueAt(buf, tokens, at)
				ScanBindings(tokens)
				ScanVariables(buf, tokens, semi)
				VariableUseAt(buf, tokens, at)
				ParseFromScope(tokens)
				CurrentClause(tokens)
				if q := ScopeAt(tokens, at).Query; q != nil {
					q.NamesCertain(buf)
					q.StarAt(buf, at)
				}
			}()
		}
	}
	// A database still to be named takes no option yet; a named one does.
	for text, want := range map[string]bool{"ALTER DATABASE ": false, "ALTER DATABASE d SET ": true} {
		buf := []rune(text)
		if s, ok := SettingAt(buf, 0, len(buf)); ok != want || s.Database != want {
			t.Errorf("%q: %+v, %v", text, s, ok)
		}
	}
}
