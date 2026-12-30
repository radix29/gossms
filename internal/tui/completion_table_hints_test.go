package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/radix29/gossms/internal/tui/sqlparse"
)

// Each case is what the popup holds, exactly.
func TestSQLTableHintsExact(t *testing.T) {
	const (
		source = "FORCESCAN, FORCESEEK, HOLDLOCK, INDEX, NOEXPAND, NOLOCK, NOWAIT, PAGLOCK, READCOMMITTED, READCOMMITTEDLOCK, " +
			"READPAST, READUNCOMMITTED, REPEATABLEREAD, ROWLOCK, SERIALIZABLE, SNAPSHOT, SPATIAL_WINDOW_MAX_CELLS =, " +
			"TABLOCK, TABLOCKX, UPDLOCK, XLOCK"
		update = "HOLDLOCK, NOWAIT, PAGLOCK, READCOMMITTED, READCOMMITTEDLOCK, READPAST, REPEATABLEREAD, ROWLOCK, " +
			"SERIALIZABLE, SNAPSHOT, TABLOCK, TABLOCKX, UPDLOCK, XLOCK"
		merge = "FORCESCAN, FORCESEEK, HOLDLOCK, INDEX, NOWAIT, PAGLOCK, READCOMMITTED, READCOMMITTEDLOCK, READPAST, " +
			"REPEATABLEREAD, ROWLOCK, SERIALIZABLE, SNAPSHOT, TABLOCK, TABLOCKX, UPDLOCK, XLOCK"
		insert = "HOLDLOCK, NOWAIT, PAGLOCK, READCOMMITTED, REPEATABLEREAD, ROWLOCK, SERIALIZABLE, SNAPSHOT, TABLOCK, " +
			"TABLOCKX, UPDLOCK, XLOCK"
	)
	for _, tt := range []struct{ sql, want string }{
		// Sources.
		{"SELECT * FROM dbo.Orders WITH (|", source},
		{"SELECT * FROM dbo.Orders AS o WITH (|) WHERE o.Id = 1", source},
		{"SELECT * FROM dbo.Orders WITH (no|", "NOEXPAND, NOLOCK, NOWAIT"},
		{"SELECT * FROM dbo.Customers c JOIN [dbo].[Orders] o WITH (|) ON 1 = 1", source},
		{"SELECT * FROM dbo.Customers c JOIN dbo.Orders o ON 1 = 1, dbo.Orders WITH (|", source},
		{"SELECT * FROM dbo.Customers WITH (NOLOCK), dbo.Orders WITH (|", source},
		{"SELECT * FROM dbo.Customers CROSS APPLY dbo.Orders WITH (|", source},
		{"SELECT * FROM (dbo.Orders o WITH (|) CROSS JOIN dbo.Customers)", source},
		{"SELECT * FROM dbo.Orders FOR SYSTEM_TIME AS OF '2020-01-01' o WITH (|", source},
		{"SELECT * FROM dbo.Orders FOR SYSTEM_TIME FROM @a TO @b WITH (|", source},
		{"SELECT (SELECT 1 FROM dbo.Orders WITH (|))", source},
		{"SELECT * FROM #t WITH (|", source},
		{"UPDATE o SET Total = 1 FROM dbo.Orders o WITH (|", source},
		{"DELETE FROM o FROM dbo.Orders o WITH (|", source},
		{"MERGE dbo.Customers c USING dbo.Orders o WITH (|", source},
		// Targets.
		{"UPDATE dbo.Orders WITH (|) SET Total = 1", update},
		{"UPDATE TOP (5) dbo.Orders WITH (|", update},
		{"DELETE dbo.Orders WITH (|", update},
		{"DELETE FROM dbo.Orders WITH (|", update},
		{"DELETE TOP (5) PERCENT FROM dbo.Orders WITH (|", update},
		{"INSERT dbo.Orders WITH (|", insert},
		{"INSERT INTO dbo.Orders WITH (|) (Id) VALUES (1)", insert},
		{"INSERT dbo.Orders WITH (KEEP|) SELECT * FROM OPENROWSET(BULK 'f', SINGLE_BLOB) b", "KEEPDEFAULTS, KEEPIDENTITY"},
		{"MERGE INTO dbo.Orders WITH (|", merge},
		// After another hint: neither it nor what conflicts with it.
		{"SELECT * FROM dbo.Orders WITH (NOLOCK, |", "FORCESCAN, FORCESEEK, INDEX, NOEXPAND, NOWAIT, SNAPSHOT, SPATIAL_WINDOW_MAX_CELLS ="},
		{"SELECT * FROM dbo.Orders WITH (INDEX (1), FORCESEEK (1 (Id)), F|", ""},
		{"UPDATE dbo.Orders WITH (UPDLOCK, |", "HOLDLOCK, NOWAIT, PAGLOCK, READCOMMITTED, READCOMMITTEDLOCK, READPAST, REPEATABLEREAD, " +
			"ROWLOCK, SERIALIZABLE, SNAPSHOT, TABLOCK, TABLOCKX"},
		{"DELETE dbo.Orders WITH (READPAST, R|", "READCOMMITTED, READCOMMITTEDLOCK, REPEATABLEREAD, ROWLOCK"},
		{"SELECT * FROM dbo.Orders WITH (NOLOCK |", ""},
		// A hint's own group.
		{"SELECT * FROM dbo.Orders WITH (INDEX (|", ""},
		{"SELECT * FROM dbo.Orders WITH (INDEX = |", ""},
		{"SELECT * FROM dbo.Orders WITH (FORCESEEK (1 (|", ""},
		{"SELECT * FROM dbo.Orders WITH (SPATIAL_WINDOW_MAX_CELLS |", "="},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			if got := strings.Join(settingLabels(t, newDDLTestPanel(t), tt.sql), ", "); got != tt.want {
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
		if got := settingLabels(t, qp, "SELECT * FROM dbo.Orders WITH (|"); len(got) > 0 {
			t.Errorf("got %v, want none", got)
		}
	})
}

// A WITH ( that holds no hints offers none, and what follows hints completes as
// before.
func TestSQLTableHintsLeaveOtherGroups(t *testing.T) {
	for _, sql := range []string{
		"SELECT * FROM OPENJSON(@j) WITH (|",
		"SELECT * FROM dbo.TableValue(1) f WITH (|",
		"SELECT * FROM (SELECT 1 a) d WITH (|",
		"SELECT * FROM @t WITH (|",
		"INSERT @t WITH (|",
		"MERGE dbo.Orders o WITH (|",
		"UPDATE STATISTICS dbo.Orders WITH (|",
		"BULK INSERT dbo.Orders FROM 'f' WITH (|",
		"SELECT Id, Total WITH (|",
		"SELECT * FROM dbo.Orders WHERE (|",
		"CREATE INDEX i ON dbo.Orders (Id) WITH (|",
		"ALTER TABLE dbo.Orders DROP CONSTRAINT a, b WITH (|",
	} {
		t.Run(sql, func(t *testing.T) {
			if got := settingLabels(t, newDDLTestPanel(t), sql); slices.Contains(got, "ROWLOCK") {
				t.Errorf("offers hints: %v", got)
			}
		})
	}
	if got := settingLabels(t, newDDLTestPanel(t), "SELECT * FROM dbo.Orders WITH (NOLOCK) WHERE |"); !slices.Contains(got, "Total") {
		t.Errorf("no columns after the hints: %v", got)
	}
}

func TestHintConflictsNameHints(t *testing.T) {
	for _, group := range hintConflicts {
		for _, name := range group {
			if !slices.Contains(sourceHints, name) {
				t.Errorf("%s is no hint", name)
			}
		}
	}
	if got := optionLists[sqlparse.OptionsHintInsert]; len(got) != len(insertHints) {
		t.Errorf("INSERT has %d hints, want %d", len(got), len(insertHints))
	}
}
