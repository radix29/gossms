package tui

import (
	"strings"
	"testing"

	"github.com/radix29/gosmo"
)

// Each case is what the popup holds, exactly.
func TestSQLHistoryStoplistFileGroupHintKeyAndMaskNames(t *testing.T) {
	const bare = "HOLDLOCK, NOEXPAND, NOLOCK, NOWAIT, PAGLOCK, READCOMMITTED, READCOMMITTEDLOCK, READPAST, " +
		"READUNCOMMITTED, REPEATABLEREAD, ROWLOCK, SERIALIZABLE, SNAPSHOT, TABLOCK, TABLOCKX, UPDLOCK, XLOCK"
	const temporal = "ALTER TABLE dbo.Orders SET (SYSTEM_VERSIONING = ON (HISTORY_TABLE = "
	const mask = " ADD MASKED WITH (FUNCTION = |"
	for _, tt := range []struct{ sql, want string }{
		{temporal + "|", "dbo.Customers, dbo.Orders, sales.Region"},
		{temporal + "dbo.|", "Customers, Orders"},
		{temporal + "dbo.Orders |", ""},
		{"ALTER FULLTEXT INDEX ON dbo.Orders SET (x|", ""},
		{"CREATE FULLTEXT INDEX ON dbo.Orders (Id) KEY INDEX i WITH (STOPLIST = |", "OFF, SYSTEM, myStop"},
		{"DROP INDEX i ON dbo.Orders WITH (MOVE TO |", "FG1, PRIMARY, ps"},
		{"SELECT * FROM dbo.Orders (|", bare},
		{"SELECT * FROM dbo.Orders o (no|", "NOEXPAND, NOLOCK, NOWAIT"},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders (nol|", "NOLOCK"},
		{"SELECT * FROM dbo.Orders (NOLOCK, |", ""},
		{"SELECT * FROM dbo.Orders o (NOLOCK n|", ""},
		{"SELECT * FROM #t (|", bare},
		{"SELECT * FROM dbo.Customers c JOIN #t x (nol|", "NOLOCK"},
		{"SELECT * FROM #t (NOLOCK, |", ""},
		{"SELECT * FROM dbo.Orders WITH (FORCESEEK (ix_key (|", "b"},
		{"SELECT * FROM dbo.Orders WITH (FORCESEEK (ix_key (b, |", "c"},
		{"SELECT * FROM dbo.Orders WITH (FORCESEEK (ix_key (c, |", ""},
		{"SELECT * FROM dbo.Orders WITH (FORCESEEK (ix_key (b, c, |", ""},
		{"ALTER TABLE dbo.Customers ALTER COLUMN Email" + mask, `'default()', 'email()', 'partial(1, "xxxxx", 1)'`},
		{"ALTER TABLE dbo.Customers ALTER COLUMN Id" + mask, "'default()', 'random(1, 100)'"},
		{"ALTER TABLE dbo.Gone ALTER COLUMN Id" + mask, `'default()', 'email()', 'partial(1, "xxxxx", 1)', 'random(1, 100)', 'datetime("Y")'`},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newDDLTestPanel(t)
			seed := func(kind string, names ...securityName) {
				qp.app.completion.security[securityInventoryKey(qp.conn, "testdb", kind)] = &securityInventory{
					serverKey: sysCompletionInventoryKey(qp.conn.Opts), database: "testdb", kind: kind, names: names,
				}
			}
			seed("FULLTEXT STOPLIST", securityName{class: "FULLTEXT STOPLIST", name: "myStop"})
			key := func(column string) securityName {
				return securityName{class: "KEY COLUMN", schema: "dbo", parent: "Orders", index: "ix_key", name: column}
			}
			seed("index-keys", key("b"), key("c"))
			if got := strings.Join(settingLabels(t, qp, tt.sql), ", "); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

// A function's parentheses hold arguments, not hints.
func TestSQLBareHintNotOfferedToAFunction(t *testing.T) {
	qp := newDDLTestPanel(t)
	for _, got := range settingLabels(t, qp, "SELECT * FROM dbo.TableValue (|") {
		if got == "NOLOCK" {
			t.Fatal("offered a table hint as a function argument")
		}
	}
	if fn := qp.currentInventory().catalog.Functions[0]; fn.Type != gosmo.CatalogFunction {
		t.Fatalf("fixture: %v is not a function", fn)
	}
}
