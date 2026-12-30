package tui

import (
	"slices"
	"strings"
	"testing"
)

// Each case is what the popup holds, exactly.
func TestSQLCallPlacesExact(t *testing.T) {
	const both, value = "RECOMPILE, RESULT SETS", "'', N'', DEFAULT, NULL"
	for _, tt := range []struct{ sql, want string }{
		{"EXEC dbo.AddOrder WITH |", both},
		{"EXEC dbo.AddOrder WITH R|", both},
		{"EXEC dbo.AddOrder\nWITH re|", both},
		{"dbo.AddOrder WITH |", both},
		{"DECLARE @r int; EXEC @r = dbo.AddOrder 1, @Note = N'x', @OrderId = @r OUTPUT WITH |", both},
		{"EXECUTE dbo.AddOrder DEFAULT WITH REC|", "RECOMPILE"},
		{"DECLARE @p sysname; EXEC @p WITH |", both},
		{"EXEC dbo.AddOrder WITH RECOMPILE, |", "RESULT SETS"},
		{"EXEC dbo.AddOrder WITH RESULT |", "SETS"},
		{"EXEC dbo.AddOrder WITH RESULT SETS |", "NONE, UNDEFINED"},
		{"EXEC dbo.AddOrder WITH RESULT SETS ((x int)), |", "RECOMPILE"},
		{"EXEC dbo.AddOrder WITH RECOMPILE |", ""},
		{"EXEC ('SELECT 1') WITH |", "RESULT SETS"},
		{"INSERT dbo.Orders EXEC dbo.AddOrder WITH |", "RECOMPILE"},
		{"INSERT INTO dbo.Orders WITH (TABLOCK) (Id) EXEC dbo.AddOrder WITH |", "RECOMPILE"},
		{"INSERT dbo.Orders VALUES (1)\nEXEC dbo.AddOrder WITH |", both},
		{"CREATE PROCEDURE dbo.p AS EXEC dbo.AddOrder WITH |", both},

		{"EXEC dbo.AddOrder @CustomerId = |", value},
		{"EXEC dbo.AddOrder 1, @Note = |, @OrderId = 2", value},
		{"dbo.AddOrder @CustomerId = |", value},
		{"DECLARE @b int, @a int, @t TABLE (x int); EXEC dbo.AddOrder @CustomerId = |", "@a, @b, " + value},
		{"EXEC dbo.AddOrder @CustomerId = N|", "N'', NULL"},
		{"EXEC dbo.AddOrder @CustomerId = d|", "DEFAULT"},
		{"EXEC dbo.AddOrder @CustomerId = Cust|", ""},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			if got := strings.Join(settingLabels(t, newParameterTestPanel(t), tt.sql), ", "); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
	t.Run("Warehouse", func(t *testing.T) {
		qp := newDDLTestPanel(t)
		sc := fabricConn(t)
		sc.Opts = qp.conn.Opts
		qp.app.connections = append(qp.app.connections, sc)
		qp.conn = sc
		if got := strings.Join(settingLabels(t, qp, "EXEC dbo.p WITH |"), ", "); got != both {
			t.Errorf("got %s, want %s", got, both)
		}
	})
}

// Positions that only look like a call's complete as before.
func TestSQLCallPlacesLeaveOthers(t *testing.T) {
	for _, tt := range []struct{ sql, want string }{
		{"EXEC dbo.AddOrder WITH RECOMPILE\nSEL|", "SELECT"},
		{"EXEC dbo.AddOrder WITH RESULT SETS UNDEFINED\nPR|", "PRINT"},
		{"EXEC dbo.AddOrder WITH RECOMPILE\nSELECT * FROM dbo.|", "dbo.Orders"},
		{"EXEC dbo.AddOrder @CustomerId = 1\nSELECT * FROM dbo.Orders WHERE |", "Total"},
		{"DECLARE @x int; EXEC dbo.AddOrder 1\nSELECT * FROM dbo.Orders WHERE @x = |", "Total"},
		{"DECLARE @rc int; EXEC @rc = dbo.|", "dbo.AddOrder"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			if got := settingLabels(t, newParameterTestPanel(t), tt.sql); !slices.Contains(got, tt.want) {
				t.Errorf("want %q in %v", tt.want, got)
			}
		})
	}
	for _, sql := range []string{
		"EXECUTE AS CALLER WITH |",
		"GRANT EXECUTE TO u WITH |",
		"GRANT EXECUTE ON dbo.AddOrder TO u WITH |",
		"INSERT dbo.Orders EXEC ('SELECT 1') WITH |",
		"EXEC dbo.AddOrder WITH RESULT SETS ((|",
		"DECLARE @x int; SET @x = |",
	} {
		t.Run(sql, func(t *testing.T) {
			got := settingLabels(t, newParameterTestPanel(t), sql)
			if slices.Contains(got, "RECOMPILE") || slices.Contains(got, "RESULT SETS") || slices.Contains(got, "DEFAULT") {
				t.Errorf("offers a call's words: %v", got)
			}
		})
	}
}
