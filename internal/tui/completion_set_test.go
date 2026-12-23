package tui

import (
	"fmt"
	"testing"
)

func TestSQLCompletionStandaloneSet(t *testing.T) {
	for _, tt := range []struct {
		sql          string
		fabric       bool
		want, absent string
	}{
		{"SET |", false, "ANSI_WARNINGS", "dbo.Customers"},
		{"SET |", false, "XACT_ABORT", "dbo.Customers"},
		{"SET |", true, "ANSI_WARNINGS", "XACT_ABORT"},
		{"SET |", true, "NOCOUNT", "TRANSACTION ISOLATION LEVEL"},
		{"SET NOCOUNT |", false, "ON", "dbo.Customers"},
		{"SET ANSI_NULLS, |", false, "QUOTED_IDENTIFIER", "STATISTICS IO"},
		{"SET TRANSACTION ISOLATION LEVEL |", false, "SNAPSHOT", "dbo.Customers"},
		{"SET STATISTICS |", false, "IO", "dbo.Customers"},
		{"SET IDENTITY_INSERT |", false, "dbo.Customers", "ON"},
		{"SET IDENTITY_INSERT dbo.Customers |", false, "ON", "dbo.Orders"},
		{"SET LOCK_TIMEOUT |", false, "", "dbo.Customers"},
		{"DECLARE @x int;\nSET @|", false, "@x", "NOCOUNT"},
		{"DECLARE @x int\nIF 1 = 1 SET @x = 1 ELSE SET @|", false, "@x", "NOCOUNT"},
		{"DECLARE @x int\nSET NOCOUNT ON\nSET @|", false, "@x", "NOCOUNT"},
		{"CREATE PROCEDURE dbo.p @id int AS\nBEGIN\n  DECLARE @x int\n  SET NOCOUNT ON\n  SET @|", false, "@id", "NOCOUNT"},
		{"CREATE FUNCTION dbo.f(@a int) RETURNS INT AS BEGIN DECLARE @x int SET @|", false, "@x", "NOCOUNT"},
		{"IF 1=1 SET |", false, "NOCOUNT", "dbo.Customers"},
		{"IF 1=1\nBEGIN\n  SET |", false, "NOCOUNT", "dbo.Customers"},
		{"CREATE PROCEDURE dbo.p AS\nSET |", false, "NOCOUNT", "dbo.Customers"},
		{"UPDATE dbo.Customers SET |", false, "Name", "NOCOUNT"},
		{"MERGE dbo.Customers t USING dbo.Orders s ON t.Id = s.Id WHEN MATCHED THEN UPDATE SET |", false, "Name", "NOCOUNT"},
		{"ALTER DATABASE testdb SET |", false, "", "NOCOUNT"},
		{"SET NOCOUNT ON\nSEL|", false, "SELECT", "dbo.Customers"},
		{"SET LOCK_TIMEOUT 5000\n|", false, "SELECT", "dbo.Customers"},
		{"CREATE PROCEDURE dbo.p AS\nBEGIN\n  SET NOCOUNT ON\n  |", false, "END", "dbo.Customers"},
		{"IF @a = 1 SET NOCOUNT ON\n|", false, "ELSE", "="},
		{"IF @a = 1 SET NOCOUNT ON ELSE |", false, "SELECT", "="},
		{"ALTER TABLE dbo.Orders ADD CONSTRAINT fk FOREIGN KEY (CustomerId) REFERENCES dbo.Customers(Id) ON DELETE SET |", false, "", "NOCOUNT"},
		{"BEGIN TRAN\nSET NOCOUNT ON\n|", false, "SELECT", "END"},
		{"CREATE PROCEDURE dbo.p AS\nBEGIN\n  SET NOCOUNT ON\nEND\nSET XACT_ABORT ON\n|", false, "SELECT", "END"},
		{"IF @a = 1 SET NOCOUNT ON ELSE SET XACT_ABORT ON\n|", false, "SELECT", "ELSE"},
		{"CREATE PROCEDURE dbo.p AS\nBEGIN\n  IF @a = 1 PRINT 'x'\n  SET NOCOUNT ON\n  |", false, "END", "ELSE"},
	} {
		t.Run(fmt.Sprintf("%s/fabric=%v", tt.sql, tt.fabric), func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if tt.fabric {
				qp.conn.Server = fabricConn(t).Server
			}
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if tt.want != "" && !containsLabel(items, tt.want) {
				t.Fatalf("missing %q in %v", tt.want, labels(items))
			}
			if containsLabel(items, tt.absent) {
				t.Fatalf("unexpected %q in %v", tt.absent, labels(items))
			}
		})
	}
}
