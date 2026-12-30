package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
)

func newDDLTestPanel(t *testing.T) *QueryPanel {
	t.Helper()
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	inv := qp.currentInventory()
	inv.catalog.Types = []gosmo.CatalogType{
		{Schema: "dbo", Name: "Phone", Kind: gosmo.CatalogAliasType},
		{Schema: "sales", Name: "Ids", Kind: gosmo.CatalogTableType},
	}
	inv.setScalarFunctions([]*gosmo.UserDefinedFunction{{Schema: "dbo", Name: "ScalarValue", FuncType: "FN"}})
	inv.procedures = []*gosmo.StoredProcedure{{Schema: "dbo", Name: "GetCustomers"}}
	inv.setConstraints([]gosmo.CatalogConstraint{
		{Schema: "dbo", Table: "Customers", Name: "PK_Customers", Kind: gosmo.CatalogPrimaryKey},
		{Schema: "dbo", Table: "Customers", Name: "CK_Email", Kind: gosmo.CatalogCheckConstraint},
		{Schema: "dbo", Table: "Orders", Name: "FK_Orders", Kind: gosmo.CatalogForeignKey},
		{Schema: "dbo", Table: "Orders", Name: "PK_Orders", Kind: gosmo.CatalogPrimaryKey},
		{Schema: "dbo", Table: "Gone", Name: "PK_Gone", Kind: gosmo.CatalogPrimaryKey},
	})
	inv.catalog.Functions = []gosmo.CatalogObject{{Schema: "dbo", Name: "TableValue", Type: gosmo.CatalogFunction}}
	inv.named = []gosmo.CatalogNamedObject{
		{Kind: gosmo.CatalogDatabaseTrigger, Name: "ddl_audit"},
		{Kind: gosmo.CatalogIndex, Schema: "dbo", Parent: "Customers", Name: "IX_Email"},
		{Kind: gosmo.CatalogIndex, Schema: "dbo", Parent: "Customers", Name: "PK_Customers", Constraint: true},
		{Kind: gosmo.CatalogIndex, Schema: "dbo", Parent: "Orders", Name: "IX my"},
		{Kind: gosmo.CatalogTrigger, Schema: "dbo", Parent: "Customers", Name: "tr_c1"},
		{Kind: gosmo.CatalogTrigger, Schema: "dbo", Parent: "Customers", Name: "tr_c2"},
		{Kind: gosmo.CatalogTrigger, Schema: "sales", Parent: "Region", Name: "tr_r"},
		{Kind: gosmo.CatalogSequence, Schema: "seqs", Name: "Seq"},
		{Kind: gosmo.CatalogSynonym, Schema: "dbo", Name: "Syn"},
	}
	qp.app.completion.security = make(map[string]*securityInventory)
	seed := func(database, kind string, names ...securityName) {
		qp.app.completion.security[securityInventoryKey(qp.conn, database, kind)] = &securityInventory{
			serverKey: sysCompletionInventoryKey(qp.conn.Opts), database: database, kind: kind, names: names,
		}
	}
	login, sa := securityName{class: "LOGIN", name: `DOM\ann`}, securityName{class: "LOGIN", name: "sa", fixed: true}
	seed("", "server-logins", login, sa)
	seed("", "server-principals", login, sa, securityName{class: "SERVER ROLE", name: "ops"},
		securityName{class: "SERVER ROLE", name: "public"}, securityName{class: "SERVER ROLE", name: "sysadmin", fixed: true})
	// Read and empty, so a position naming one is not left loading.
	seed("testdb", "FULLTEXT STOPLIST")
	seed("testdb", "index-keys")
	seed("", "server-triggers", securityName{class: "SERVER TRIGGER", name: "srv_audit"})
	seed("testdb", "database-principals", securityName{class: "USER", name: "dbo"}, securityName{class: "USER", name: "guest"},
		securityName{class: "USER", name: "sys"}, securityName{class: "USER", name: "bob"},
		securityName{class: "ROLE", name: "public"}, securityName{class: "ROLE", name: "db_owner", fixed: true},
		securityName{class: "ROLE", name: "team"}, securityName{class: "APPLICATION ROLE", name: "app"})
	seed("testdb", "schemas", securityName{class: "SCHEMA", name: "dbo"}, securityName{class: "SCHEMA", name: "empty"},
		securityName{class: "SCHEMA", name: "sales"}, securityName{class: "SCHEMA", name: "sys"})
	seed("testdb", "filegroups", securityName{class: "FILEGROUP", name: "PRIMARY", fixed: true}, securityName{class: "FILEGROUP", name: "FG1"},
		securityName{class: "FILESTREAM FILEGROUP", name: "FS"}, securityName{class: "PARTITION SCHEME", name: "ps"})
	seed("testdb", "statistics", securityName{class: "INDEX STATISTIC", schema: "dbo", parent: "Customers", name: "IX_Email"},
		securityName{class: "STATISTIC", schema: "dbo", parent: "Customers", name: "st_a"},
		securityName{class: "AUTO-CREATED STATISTIC", schema: "dbo", parent: "Orders", name: "_WA_Sys_1"},
		securityName{class: "STATISTIC", schema: "sales", parent: "Region", name: "st r"})
	return qp
}

// Each case is what the popup holds, exactly: a kind too many is the bug.
func TestSQLDDLPositionsExact(t *testing.T) {
	const (
		customers = "Email, Id, Name"
		orders    = "CustomerId, Id, Total"
		tables    = "dbo, sales, dbo.Customers, dbo.Orders, sales.Region"
		relations = "dbo, sales, dbo.Customers, dbo.Orders, dbo.vActiveCustomers, sales.Region"
		inDBO     = "dbo.Customers, dbo.Orders, dbo.vActiveCustomers"
		indexes   = "IX my ON dbo.Orders, IX_Email ON dbo.Customers"
		triggers  = "dbo.tr_c1, dbo.tr_c2, ddl_audit ON DATABASE, sales.tr_r, srv_audit ON ALL SERVER"
		toggled   = "dbo.tr_c1 ON dbo.Customers, dbo.tr_c2 ON dbo.Customers, ddl_audit ON DATABASE, sales.tr_r ON sales.Region, srv_audit ON ALL SERVER"
		owners    = "app, bob, db_owner, dbo, guest, team"
	)
	for _, tt := range []struct{ sql, want string }{
		{"CREATE ext|", "EXTERNAL"},
		{"CREATE EXTERNAL |", "DATA SOURCE, FILE FORMAT"},
		{"DROP ext|", "EXTERNAL DATA SOURCE, EXTERNAL FILE FORMAT"},
		{"ALTER ext|", "EXTERNAL DATA SOURCE"},
		{"ALTER EXTERNAL |", "DATA SOURCE"},
		{"ALTER EXTERNAL FILE fo|", ""},
		// ALTER TABLE: columns and constraints.
		{"ALTER TABLE dbo.Customers DROP COLUMN |", "IF EXISTS, " + customers},
		{"ALTER TABLE dbo.Customers DROP COLUMN IF |", "EXISTS"},
		{"ALTER TABLE dbo.Customers DROP COLUMN IF EXISTS |", customers},
		{"ALTER TABLE dbo.Customers DROP COLUMN na|", "Name"},
		{"ALTER TABLE dbo.Customers DROP COLUMN [na|", "Name"},
		{"ALTER TABLE dbo.Customers DROP COLUMN Id, |", "COLUMN, CONSTRAINT, Email, Name"},
		{"ALTER TABLE dbo.Customers DROP COLUMN Id, CONSTRAINT |", "IF EXISTS, CK_Email, PK_Customers"},
		{"ALTER TABLE dbo.Customers DROP COLUMN Id |", ""},
		{"ALTER TABLE dbo.Customers DROP COLUMN dbo.|", ""},
		{"ALTER TABLE dbo.Customers DROP |", "COLUMN, CONSTRAINT, CK_Email, PK_Customers"},
		{"ALTER TABLE dbo.Orders DROP CONSTRAINT FK_Orders, |", "COLUMN, CONSTRAINT, PK_Orders"},
		{"ALTER TABLE Customers ALTER COLUMN |", customers},
		{"ALTER TABLE Region ALTER COLUMN |", ""}, // not in dbo: the server finds none
		{"ALTER TABLE dbo.Nope DROP COLUMN |", "IF EXISTS"},
		{"ALTER TABLE dbo.Orders NOCHECK CONSTRAINT |", "ALL, FK_Orders"},
		{"ALTER TABLE dbo.Customers WITH CHECK CHECK CONSTRAINT |", "ALL, CK_Email"},
		{"ALTER TABLE dbo.Customers DISABLE TRIGGER |", "ALL, tr_c1, tr_c2"},
		{"ALTER TABLE dbo.Customers ENABLE TRIGGER tr_c1, |", "tr_c2"},
		{"ALTER TABLE dbo.Customers ENABLE TRIGGER dbo.|", ""},
		{"ALTER TABLE dbo.Nope ENABLE TRIGGER |", "ALL"},
		{"ALTER TABLE dbo.Customers ADD CONSTRAINT |", ""},
		{"ALTER TABLE dbo.Customers ADD CONSTRAINT x |", "PRIMARY KEY, UNIQUE, FOREIGN KEY, CHECK, DEFAULT"},
		{"ALTER TABLE dbo.Customers ADD CONSTRAINT x PRIMARY KEY CLUSTERED (|", customers},
		{"ALTER TABLE dbo.Customers ADD CONSTRAINT x PRIMARY KEY (Id, |)", "Email, Name"},
		{"ALTER TABLE dbo.Customers ADD CONSTRAINT x PRIMARY KEY (Id |)", "ASC, DESC"},
		{"ALTER TABLE dbo.Customers ADD CONSTRAINT x DEFAULT (0) |", "FOR"},
		{"ALTER TABLE dbo.Customers ADD CONSTRAINT x DEFAULT (getdate()) FOR |", customers},
		{"ALTER TABLE dbo.Customers SWITCH TO |", tables + ", testdb"},
		// Foreign keys, WITH CHECK and an action's DELETE included.
		{"ALTER TABLE dbo.Customers ADD FOREIGN KEY (|", customers},
		{"ALTER TABLE dbo.Customers WITH CHECK ADD CONSTRAINT x FOREIGN KEY (|)", customers},
		{"ALTER TABLE dbo.Customers ADD FOREIGN KEY (Id) |", "REFERENCES"},
		{"ALTER TABLE dbo.Customers ADD FOREIGN KEY (Id) REFERENCES |", tables},
		{"ALTER TABLE dbo.Customers ADD FOREIGN KEY (Id) REFERENCES dbo.|", "dbo.Customers, dbo.Orders"},
		{"ALTER TABLE dbo.Customers ADD FOREIGN KEY (Id) REFERENCES testdb.|", ""},
		{"ALTER TABLE dbo.Customers ADD FOREIGN KEY (Id) REFERENCES dbo.Orders (|", orders},
		{"ALTER TABLE dbo.Customers ADD FOREIGN KEY (Id) REFERENCES dbo.Orders (Id) ON DELETE |", "NO ACTION, CASCADE, SET NULL, SET DEFAULT"},
		{"ALTER TABLE dbo.Customers ADD FOREIGN KEY (Id) REFERENCES dbo.Orders (Id) ON DELETE CASCADE, FOREIGN KEY (|", customers},
		{"ALTER TABLE dbo.Customers ADD c int REFERENCES dbo.Orders (|", orders},
		// Indexes and statistics.
		{"CREATE INDEX |", ""},
		{"CREATE INDEX i |", "ON"},
		{"CREATE INDEX i ON |", relations + ", testdb"},
		{"CREATE UNIQUE NONCLUSTERED INDEX i ON dbo.|", inDBO},
		{"CREATE INDEX i ON dbo.Orders (|)", orders},
		{"CREATE INDEX i ON dbo.Orders (Id DESC, |)", "CustomerId, Total"},
		{"CREATE INDEX i ON dbo.Orders (Id |)", "ASC, DESC"},
		{"CREATE INDEX i ON dbo.Orders (Id) |", "INCLUDE, WHERE, WITH, ON"},
		{"CREATE INDEX i ON dbo.Orders (Id) INCLUDE (|)", orders},
		{"CREATE INDEX i ON dbo.Orders (Id) INCLUDE (Total |)", ""},
		{"CREATE INDEX i ON dbo.Orders (Id) WHERE |", orders},
		{"CREATE INDEX i ON dbo.Orders (Id) WHERE Total > 1 |", "AND, WITH, ON"},
		{"CREATE INDEX i ON dbo.Orders (Id) WHERE Total > 1 AND |", orders},
		{"CREATE INDEX i ON dbo.Orders (Id)\nsel|", "SELECT"},
		{"CREATE CLUSTERED COLUMNSTORE INDEX i ON dbo.Orders ORDER (|)", orders},
		{"CREATE STATISTICS s ON dbo.Orders (|)", orders},
		{"CREATE TABLE #t (a int, b int); CREATE INDEX i ON #t (|)", "a, b"},
		{"ALTER INDEX |", "ALL, " + indexes + ", PK_Customers ON dbo.Customers"},
		{"ALTER INDEX pk|", "PK_Customers ON dbo.Customers"},
		{"ALTER INDEX | ON dbo.Customers REBUILD", "ALL, IX_Email ON dbo.Customers, PK_Customers ON dbo.Customers"},
		{"ALTER INDEX | ON Customers REBUILD", "ALL, IX_Email ON dbo.Customers, PK_Customers ON dbo.Customers"},
		{"ALTER INDEX ALL ON dbo.|", inDBO},
		{"DROP INDEX |", "IF EXISTS, " + indexes},
		{"DROP INDEX IF EXISTS |", indexes},
		{"DROP INDEX ix_e| ON dbo.Customers", "IX_Email ON dbo.Customers"},
		{"DROP INDEX | ON dbo.Nope", "IF EXISTS"},
		{"DROP INDEX dbo.|", ""},
		{"DROP INDEX i ON dbo.|", inDBO},
		{"DROP INDEX i ON dbo.Orders, |", indexes},
		// CREATE TABLE's own columns, those below the cursor too.
		{"CREATE TABLE dbo.x (a int, b int, PRIMARY KEY (|))", "a, b"},
		{"CREATE TABLE dbo.x (a int, PRIMARY KEY (|), b int)", "a, b"},
		{"CREATE TABLE dbo.x (a int, b int, FOREIGN KEY (a) REFERENCES |)", tables},
		{"CREATE TABLE dbo.x (a int, b int REFERENCES dbo.x (|))", "a, b"},
		{"CREATE TABLE dbo.x (a int, b int REFERENCES dbo.Orders (|))", orders},
		{"CREATE TABLE dbo.x (a int, INDEX i (|))", "a"},
		{"CREATE TYPE dbo.x AS TABLE (a int, PRIMARY KEY (|))", "a"},
		// Other kinds.
		{"DROP TYPE |", "IF EXISTS, dbo.Phone, sales.Ids"},
		{"DROP TYPE sales.|", "sales.Ids"},
		{"DROP DATABASE IF EXISTS |", "testdb"},
		{"USE |", "testdb"},
		{"ALTER SCHEMA |", "dbo, empty, sales"},
		{"ALTER SCHEMA sales TRANSFER dbo.|", inDBO + ", dbo.GetCustomers, dbo.ScalarValue, dbo.TableValue"},
		{"DROP FUNCTION |", "IF EXISTS, dbo.ScalarValue, dbo.TableValue, dbo, sales"},
		{"DROP FUNCTION IF EXISTS dbo.sc|", "dbo.ScalarValue"},
		{"ALTER FUNCTION dbo.|", "dbo.ScalarValue, dbo.TableValue"},
		{"DROP SEQUENCE |", "IF EXISTS, seqs.Seq"},
		{"DROP SEQUENCE IF EXISTS seqs.|", "seqs.Seq"},
		{"ALTER SEQUENCE |", "seqs.Seq"},
		{"ALTER SEQUENCE seqs.Seq |", ""},
		{"DROP SYNONYM |", "IF EXISTS, dbo.Syn"},
		{"DROP SYNONYM dbo.Syn, |", ""}, // it takes one
		{"DROP TRIGGER |", "IF EXISTS, " + triggers},
		{"DROP TRIGGER dbo.tr_c1, sales.|", "sales.tr_r"},
		{"DROP TRIGGER | ON DATABASE", "IF EXISTS, ddl_audit ON DATABASE"},
		{"DROP TRIGGER | ON ALL SERVER", "IF EXISTS, srv_audit ON ALL SERVER"},
		{"ALTER TRIGGER |", triggers},
		{"ALTER TRIGGER | ON sales.Region AFTER INSERT AS RETURN", "sales.tr_r"},
		{"CREATE TRIGGER t ON |", "DATABASE, ALL SERVER, " + relations},
		// ENABLE and DISABLE TRIGGER.
		{"DISABLE |", "TRIGGER"},
		{"DISABLE TRIGGER |", "ALL, " + toggled},
		{"ENABLE TRIGGER dbo.|", "dbo.tr_c1 ON dbo.Customers, dbo.tr_c2 ON dbo.Customers"},
		{"ENABLE TRIGGER dbo.tr_c1, | ON dbo.Customers", "dbo.tr_c2 ON dbo.Customers"},
		{"ENABLE TRIGGER |, tr_c1 ON dbo.Customers", "ALL, dbo.tr_c1 ON dbo.Customers, dbo.tr_c2 ON dbo.Customers"},
		{"ENABLE TRIGGER | ON DATABASE", "ALL, ddl_audit ON DATABASE"},
		{"ENABLE TRIGGER | ON ALL SERVER", "ALL, srv_audit ON ALL SERVER"},
		{"ENABLE TRIGGER ALL |", "ON"},
		{"ENABLE TRIGGER ALL, |", ""},
		{"ENABLE TRIGGER a, b ON |", "DATABASE, ALL SERVER, " + relations},
		{"ENABLE TRIGGER a ON ALL |", "SERVER"},
		{"SELECT 1;\nENABLE TRIGGER srv_audit, |", "dbo.tr_c1 ON dbo.Customers, dbo.tr_c2 ON dbo.Customers, ddl_audit ON DATABASE, sales.tr_r ON sales.Region"},
		// Statistics.
		{"DROP STATISTICS |", "dbo.Customers.st_a, dbo.Orders._WA_Sys_1, sales.Region.st r"},
		{"DROP STATISTICS cust|", "dbo.Customers.st_a"},
		{"DROP STATISTICS dbo.|", "dbo.Customers.st_a, dbo.Orders._WA_Sys_1"},
		{"DROP STATISTICS Orders.|", "_WA_Sys_1"},
		{"DROP STATISTICS dbo.Customers.st_a, sales.Region.|", "st r"},
		{"DROP STATISTICS dbo.Nope.|", ""},
		{"UPDATE STATISTICS dbo.|", inDBO},
		{"UPDATE STATISTICS dbo.Customers |", "WITH, IX_Email, st_a"},
		{"UPDATE STATISTICS Customers (st_a, |)", "IX_Email"},
		{"UPDATE STATISTICS dbo.Customers st_a |", "WITH"},
		{"UPDATE STATISTICS dbo.Customers\nSEL|", "SELECT"},
		{"CREATE STATISTICS s ON dbo.Orders (Id) |", "WHERE, WITH"},
		// Schemas, the empty ones too.
		{"DROP SCHEMA |", "IF EXISTS, empty, sales"},
		{"DROP SCHEMA IF EXISTS e|", "empty, sales"},
		{"CREATE USER u WITH DEFAULT_SCHEMA = |", "dbo, empty, sales, sys"},
		{"ALTER USER u WITH DEFAULT_SCHEMA |", ""},
		// Principals: not those the server refuses there.
		{"DROP USER |", "IF EXISTS, bob"},
		{"ALTER USER |", "bob, guest"},
		{"ALTER USER bob WITH LOGIN = |", `DOM\ann`},
		{"CREATE USER u FOR LOGIN |", `DOM\ann`},
		{"CREATE USER u WITHOUT LOGIN |", ""},
		{"DROP ROLE |", "IF EXISTS, team"},
		{"ALTER ROLE |", "db_owner, team"},
		{"ALTER ROLE team |", "ADD MEMBER, DROP MEMBER, WITH NAME ="},
		{"ALTER ROLE team ADD MEMBER |", "app, bob, guest"},
		{"DROP APPLICATION ROLE |", "app"},
		{"DROP LOGIN |", `DOM\ann`},
		{"ALTER LOGIN |", `DOM\ann, sa`},
		{"DROP SERVER ROLE |", "ops"},
		{"ALTER SERVER ROLE |", "ops, sysadmin"},
		{"ALTER SERVER ROLE ops DROP MEMBER |", `DOM\ann`},
		{"CREATE SCHEMA s AUTHORIZATION |", owners},
		{"CREATE SERVER ROLE r AUTHORIZATION |", `DOM\ann, ops, sa, sysadmin`},
		{"ALTER AUTHORIZATION ON SCHEMA::sales TO |", owners},
		{"ALTER AUTHORIZATION ON dbo.Orders TO |", "SCHEMA OWNER, " + owners},
		{"ALTER AUTHORIZATION ON DATABASE::testdb TO |", `DOM\ann, sa`},
		// Filegroups, and the partition schemes that take their place.
		{"CREATE TABLE dbo.x (a int) ON |", "FG1, PRIMARY, ps"},
		{"CREATE TABLE dbo.x (a int) ON p|", "PRIMARY, ps"},
		{"CREATE TABLE dbo.x (a int) ON FG1 TEXTIMAGE_ON |", "FG1, PRIMARY"},
		{"CREATE TABLE dbo.x (a int) FILESTREAM_ON |", "FS, ps"},
		{"CREATE TABLE dbo.x (a int PRIMARY KEY ON |)", "FG1, PRIMARY, ps"},
		{"ALTER TABLE dbo.Orders ADD CONSTRAINT x PRIMARY KEY (Id) WITH (FILLFACTOR = 90) ON |", "FG1, PRIMARY, ps"},
		{"CREATE INDEX i ON dbo.Orders (Id) WHERE Id > 1 ON |", "FG1, PRIMARY, ps"},
		{"CREATE FULLTEXT INDEX ON dbo.Orders (Id) KEY INDEX i ON |", ""},
		{"CREATE PARTITION SCHEME s AS PARTITION f TO (FG1, |)", "FG1, FS, PRIMARY"},
		{"ALTER PARTITION SCHEME ps NEXT USED |", "FG1, FS, PRIMARY"},
		{"DROP PARTITION SCHEME |", "ps"},
		{"ALTER DATABASE testdb MODIFY FILEGROUP |", "FG1, FS, PRIMARY"},
		{"ALTER DATABASE CURRENT REMOVE FILEGROUP |", "FG1, FS"},
		{"ALTER DATABASE testdb ADD FILE (NAME = a) TO FILEGROUP |", "FG1, FS, PRIMARY"},
		{"ALTER DATABASE other MODIFY FILEGROUP |", ""},
		// No names of the kind: nothing.
		{"DROP SCHEMA dbo.|", ""},
		{"CREATE USER |", ""},
		{"CREATE SEQUENCE |", ""},
		{"DROP CERTIFICATE |", ""},
		{"DROP TRIGGER t ON |", ""},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := newDDLTestPanel(t).sqlCompletionCandidates(completionReq(lines, row, col))
			if got := strings.Join(labels(items), ", "); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

// An index, or a database's trigger, is inserted with the ON it needs, unless
// one follows already or an open '[' is closed around the name.
func TestSQLDDLNamesInsertTheirTarget(t *testing.T) {
	for sql, want := range map[string]string{
		"DROP INDEX ix_e|":                         "IX_Email ON dbo.Customers",
		"DROP INDEX my|":                           "[IX my] ON dbo.Orders",
		"DROP INDEX ix_e| ON dbo.Customers":        "IX_Email",
		"DROP INDEX [ix_e|":                        "[IX_Email]",
		"DROP INDEX [ix_e|]":                       "[IX_Email]",
		"DROP TRIGGER ddl|":                        "ddl_audit ON DATABASE",
		"DROP TRIGGER ddl| ON DATABASE":            "ddl_audit",
		"DROP TRIGGER tr_r|":                       "sales.tr_r",
		"DROP TRIGGER sales.tr_r|":                 "tr_r",
		"DROP TRIGGER srv|":                        "srv_audit ON ALL SERVER",
		"DISABLE TRIGGER tr_r|":                    "sales.tr_r ON sales.Region",
		"DISABLE TRIGGER sales.tr_r|":              "tr_r ON sales.Region",
		"DISABLE TRIGGER tr_r|, b ON sales.Region": "sales.tr_r",
		"DROP STATISTICS regi|":                    "sales.Region.[st r]",
		"DROP STATISTICS [regi|]":                  "[sales].[Region].[st r]",
		"DROP STATISTICS sales.regi|":              "Region.[st r]",
		"DROP LOGIN ann|":                          `[DOM\ann]`,
		"CREATE TABLE dbo.x (a int) ON pri|":       "[PRIMARY]",
	} {
		lines, row, col := linesAndCursor(t, sql)
		items, _ := newDDLTestPanel(t).sqlCompletionCandidates(completionReq(lines, row, col))
		if len(items) != 1 || items[0].Text != want {
			t.Errorf("%s: got %+v, want %q", sql, items, want)
		}
	}
}

// Expressions, among the built-ins, and the places left to other phases.
func TestSQLDDLPositionsHold(t *testing.T) {
	for _, tt := range []struct{ sql, want, absent string }{
		{"ALTER TABLE dbo.Customers ADD CONSTRAINT x CHECK (|)", "Name", "Customers"},
		{"ALTER TABLE dbo.Customers ADD CONSTRAINT x CHECK (|)", "LEN", "dbo.Orders"},
		{"ALTER TABLE dbo.Customers ADD CONSTRAINT x CHECK (LEN(|) > 1)", "Name", "dbo.Orders"},
		{"ALTER TABLE dbo.Customers ADD CONSTRAINT x CHECK (Id |)", "IS NOT NULL", "Name"},
		{"ALTER TABLE dbo.Customers ADD CONSTRAINT x CHECK (Id > 1 |)", "AND", "Name"},
		{"ALTER TABLE dbo.Customers ADD CONSTRAINT x CHECK (dbo.|)", "dbo.ScalarValue", "dbo.Customers"},
		{"ALTER TABLE dbo.Customers ADD CONSTRAINT x CHECK (CAST(Id AS |) > 1)", "BIGINT", "Name"},
		{"ALTER TABLE dbo.Customers ADD CONSTRAINT x CHECK (DATEADD(|)", "DAY", "Name"},
		{"ALTER TABLE dbo.Customers ADD c int DEFAULT |", "GETDATE", "Name"},
		{"ALTER TABLE dbo.Customers ADD c int DEFAULT 0 |", "NOT NULL", "GETDATE"},
		{"ALTER TABLE dbo.Customers ADD c AS |", "Name", "BIGINT"},
		{"ALTER TABLE dbo.Customers ADD c AS (Id) |", "PERSISTED", "Name"},
		{"ALTER TABLE dbo.Customers ADD c |", "BIGINT", "Name"},
		{"ALTER TABLE dbo.Customers ALTER COLUMN Name |", "BIGINT", "Email"},
		{"CREATE TABLE dbo.x (a int, b int CHECK (|))", "a", "dbo.Orders"},
		{"CREATE TABLE dbo.x (a int, b int DEFAULT (|))", "GETDATE", "a"},
		{"CREATE TABLE dbo.x (a int, CHECK (CAST(a AS |) > 1))", "BIGINT", "a"},
		{"CREATE TABLE dbo.x (a int, b |)", "BIGINT", "a"},
		{"CREATE TABLE dbo.x (a varchar(|))", "MAX", "a"},
		{"CREATE TYPE dbo.x AS TABLE (a |)", "BIGINT", "dbo.Orders"},
		{"CREATE TYPE dbo.x FROM |", "BIGINT", "dbo.Orders"},
		{"CREATE INDEX i ON dbo.Orders (Id) WHERE Total |", "IS NOT NULL", "LIKE"},
		{"CREATE INDEX i ON dbo.Orders (Id) WHERE Total >|", "Total", "LEN"},
		// The statement around, before and after.
		{"CREATE PROCEDURE dbo.p AS BEGIN ALTER TABLE dbo.Orders DROP COLUMN |", "Total", "dbo.Orders"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders AFTER INSERT AS SELECT * FROM |", "dbo.Orders", "Total"},
		{"ALTER TABLE dbo.Customers DROP COLUMN Id\nSELECT | FROM dbo.Orders", "Total", "Email"},
		{"ALTER TABLE dbo.Customers DROP COLUMN Id\nALTER TABLE dbo.Orders DROP COLUMN |", "Total", "Email"},
		{"ALTER TABLE dbo.Customers DROP COLUMN |\nSELECT * FROM dbo.Orders", "Email", "Total"},
		{"CREATE INDEX i ON dbo.Orders (Id)\nIF |", "EXISTS", "Total"},
		{"DROP INDEX i ON dbo.Orders\nEXEC |", "dbo.GetCustomers", "dbo.Orders"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := newDDLTestPanel(t).sqlCompletionCandidates(completionReq(lines, row, col))
			if !containsLabel(items, tt.want) {
				t.Errorf("missing %q in %v", tt.want, labels(items))
			}
			if containsLabel(items, tt.absent) {
				t.Errorf("unexpected %q in %v", tt.absent, labels(items))
			}
		})
	}
}

// A place that takes a catalog name waits for the catalog; a keyword does not.
func TestSQLDDLPositionsWhileLoading(t *testing.T) {
	for sql, want := range map[string]string{
		"ALTER TABLE dbo.Customers DROP COLUMN |": "IF EXISTS, " + loadingCompletionItem.Label,
		"CREATE INDEX i ON |":                     loadingCompletionItem.Label,
		"CREATE INDEX i |":                        "ON",
	} {
		qp := newDDLTestPanel(t)
		qp.currentInventory().loading = true
		lines, row, col := linesAndCursor(t, sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		if got := strings.Join(labels(items), ", "); got != want {
			t.Errorf("%s: got %s, want %s", sql, got, want)
		}
	}
}

// Server objects are not named where the engine has none, nor filegroups on
// Fabric Warehouse; users and roles are.
func TestSQLDDLNamesByPlatform(t *testing.T) {
	for _, tt := range []struct {
		engine gosmo.EngineEdition
		sql    string
		want   string
	}{
		{gosmo.EngineAzureSQLDatabase, "DROP LOGIN |", ""},
		{gosmo.EngineAzureSQLDatabase, "DROP TRIGGER srv|", ""},
		{gosmo.EngineAzureSQLDatabase, "DROP USER IF EXISTS |", "bob"},
		{gosmo.EngineAzureSynapseSrvls, "DROP USER IF EXISTS |", "bob"},
		{gosmo.EngineAzureSynapseSrvls, "ALTER DATABASE testdb MODIFY FILEGROUP |", ""},
	} {
		f := gosmotest.New(t)
		f.Info.EngineEdition = tt.engine
		qp := newDDLTestPanel(t)
		qp.conn.Server = f.Server()
		lines, row, col := linesAndCursor(t, tt.sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		if got := strings.Join(labels(items), ", "); got != tt.want {
			t.Errorf("%v %s: got %q, want %q", tt.engine, tt.sql, got, tt.want)
		}
	}
}

// The names only DDL takes are read when first asked for, and say so meanwhile.
func TestSQLDDLNamesLoadWhenAsked(t *testing.T) {
	for _, tt := range []struct {
		sql, read string
		rows      gosmotest.Responder
		want      string
	}{
		{"DROP STATISTICS |", "sys.stats", gosmotest.Rows([]any{"dbo", "Orders", "st", false, false}), "dbo.Orders.st"},
		{"DROP SCHEMA IF EXISTS |", "sys.schemas", gosmotest.Rows([]any{"dbo", 1, "dbo"}, []any{"empty", 7, "dbo"}), "empty"},
	} {
		f := gosmotest.New(t)
		f.On(tt.read, tt.rows)
		qp := newDDLTestPanel(t)
		qp.conn.Server = f.Server()
		clear(qp.app.completion.security)
		ask := func() string {
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			return strings.Join(labels(items), ", ")
		}
		if got := ask(); got != loadingCompletionItem.Label {
			t.Errorf("%s while loading: got %q", tt.sql, got)
		}
		drainUntil(t, qp.app, func() bool {
			for _, inv := range qp.app.completion.security {
				if inv.loading {
					return false
				}
			}
			return true
		}, "names")
		if got := ask(); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.sql, got, tt.want)
		}
	}
}

// The names come with the catalog. Fabric Warehouse has none of these kinds and
// is not asked.
func TestInventoryLoadsNamedObjects(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		t.Run(fmt.Sprintf("fabric=%v", fabric), func(t *testing.T) {
			f := gosmotest.New(t)
			if fabric {
				f.Info.EngineEdition = gosmo.EngineAzureSynapseSrvls
			}
			srv := f.Server()
			asked := false
			f.OnFunc(func(q gosmotest.Query) bool {
				match := strings.Contains(q.Text, "o.type IN ('TR','TA','SO','SN')")
				asked = asked || match
				return match
			}, gosmotest.Rows([]any{"SO", "dbo", "", "Loaded", false, "", false}))
			empty := gosmotest.Set{Columns: []string{"unused"}}
			f.OnFunc(func(q gosmotest.Query) bool { return strings.Contains(q.Text, "o.type IN ('U','V')") },
				gosmotest.Sets(empty, empty, empty, empty, empty, empty))
			f.OnFunc(func(gosmotest.Query) bool { return true }, gosmotest.Rows())
			qp := newTestQueryPanelWithInventory(t, "testdb", nil)
			qp.conn.Server = srv
			inv := qp.currentInventory()
			qp.app.refreshCompletionInventory(qp.conn, qp.database)
			drainUntil(t, qp.app, func() bool { return !inv.loading }, "inventory")
			if inv.err != nil {
				t.Fatal(inv.err)
			}
			lines, row, col := linesAndCursor(t, "ALTER SEQUENCE |")
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if got := containsLabel(items, "dbo.Loaded"); got == fabric || asked == fabric {
				t.Errorf("offered = %v, asked = %v", got, asked)
			}
		})
	}
}
