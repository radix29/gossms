package tui

import (
	"strings"
	"testing"

	"github.com/radix29/gosmo"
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
	)
	for _, tt := range []struct{ sql, want string }{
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
		{"ALTER TABLE dbo.Customers DISABLE TRIGGER |", "ALL"},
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
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (|)", ""},
		{"CREATE INDEX i ON dbo.Orders (Id)\nsel|", "SELECT"},
		{"CREATE CLUSTERED COLUMNSTORE INDEX i ON dbo.Orders ORDER (|)", orders},
		{"CREATE STATISTICS s ON dbo.Orders (|)", orders},
		{"CREATE TABLE #t (a int, b int); CREATE INDEX i ON #t (|)", "a, b"},
		{"ALTER INDEX |", "ALL"},
		{"ALTER INDEX ALL ON dbo.|", inDBO},
		{"DROP INDEX |", "IF EXISTS"},
		{"DROP INDEX i ON dbo.|", inDBO},
		{"DROP INDEX i ON dbo.Orders, |", ""},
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
		{"ALTER SCHEMA |", "dbo, sales"},
		{"ALTER SCHEMA sales TRANSFER dbo.|", inDBO + ", dbo.GetCustomers, dbo.ScalarValue"},
		{"CREATE TRIGGER t ON |", "DATABASE, ALL SERVER, " + relations},
		// No names of the kind: nothing.
		{"DROP SEQUENCE IF EXISTS |", ""},
		{"DROP SCHEMA dbo.|", ""},
		{"DROP LOGIN |", ""},
		{"CREATE USER |", ""},
		{"CREATE SEQUENCE |", ""},
		{"ALTER ROLE |", ""},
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
