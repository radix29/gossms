package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/sqlparse"
)

func settingLabels(t *testing.T, qp *QueryPanel, sql string) []string {
	t.Helper()
	lines, row, col := linesAndCursor(t, sql)
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	return labels(items)
}

// Each case is what the popup holds, exactly.
func TestSQLSettingsExact(t *testing.T) {
	const (
		tables = "dbo, sales, dbo.Customers, dbo.Orders, sales.Region, testdb"
		levels = "READ UNCOMMITTED, READ COMMITTED, REPEATABLE READ, SNAPSHOT, SERIALIZABLE"
		ends   = "WITH NO_WAIT, WITH ROLLBACK AFTER, WITH ROLLBACK IMMEDIATE"
	)
	for _, tt := range []struct{ sql, want string }{
		{"SET NO|", "NOCOUNT, NOEXEC"},
		{"set no|", "NOCOUNT, NOEXEC"},
		{"SET NOCOUNT |", "ON, OFF"},
		{"SET NOCOUNT O|", "ON, OFF"},
		{"SET NOCOUNT ON |", ""},
		{"SET NOCOUNT ON\nSE|", "SELECT, SET"},
		{"SET NOCOUNT ON SE|", "SELECT, SET"},
		{"SET NOCOUNT, XACT|", "XACT_ABORT"},
		{"SET NOCOUNT, NO|", "NOEXEC"},
		{"SET NOCOUNT, DATE|", ""},
		{"SET NOCOUNT, XACT_ABORT |", "ON, OFF"},
		{"SET DATEFIRST 7, |", ""},
		{"SET STATISTICS |", "IO, PROFILE, TIME, XML"},
		{"SET STATISTICS IO, |", "PROFILE, TIME, XML"},
		{"SET STATISTICS IO, TIME |", "ON, OFF"},
		{"SET DEADLOCK_PRIORITY |", "LOW, NORMAL, HIGH"},
		{"SET DATEFORMAT |", "MDY, DMY, YMD, YDM, MYD, DYM"},
		{"SET ROWCOUNT |", ""},
		{"SET ROWCOUNT 10 |", ""},
		{"SET ROWCOUNT 10\nSEL|", "SELECT"},
		{"SET LOCK_TIMEOUT -1\nSEL|", "SELECT"},
		{"SET NOCOUNT.|", ""},
		{"SET TRAN|", "TRANSACTION ISOLATION LEVEL"},
		{"SET TRANSACTION |", "ISOLATION LEVEL"},
		{"SET TRANSACTION ISOLATION LEVEL |", levels},
		{"SET TRANSACTION ISOLATION LEVEL READ |", "UNCOMMITTED, COMMITTED"},
		{"SET IDENTITY_INSERT |", tables},
		{"SET IDENTITY_INSERT dbo.|", "dbo.Customers, dbo.Orders"},
		{"SET IDENTITY_INSERT dbo.Orders |", "ON, OFF"},
		{"SET IDENTITY_INSERT [dbo].[Orders] O|", "ON, OFF"},
		{"SET IDENTITY_INSERT testdb..Orders |", "ON, OFF"},
		{"SET IDENTITY_INSERT dbo.Orders ON |", ""},
		// Where the statement starts.
		{"SELECT * FROM dbo.Orders\nSET NO|", "NOCOUNT, NOEXEC"},
		{"SELECT * FROM dbo.Orders\nSET NO|\nSELECT 1", "NOCOUNT, NOEXEC"},
		{"DECLARE @a int SET NO|", "NOCOUNT, NOEXEC"},
		{"SET NOCOUNT ON SET XACT_ABORT |", "ON, OFF"},
		{"SET @a = 1 SET NO|", "NOCOUNT, NOEXEC"},
		{"IF 1 = 1 SET NO|", "NOCOUNT, NOEXEC"},
		{"IF 1 = 1 BEGIN SET NO|", "NOCOUNT, NOEXEC"},
		{"GRANT SELECT ON dbo.Orders TO u\nSET NO|", "NOCOUNT, NOEXEC"},
		{"CREATE PROCEDURE dbo.p AS SET NO|", "NOCOUNT, NOEXEC"},
		{"CREATE PROCEDURE dbo.p @a int AS BEGIN SET NO|", "NOCOUNT, NOEXEC"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders AFTER UPDATE AS SET NO|", "NOCOUNT, NOEXEC"},
		{"SET /* NOEXEC */ NOC|", "NOCOUNT"},
		// ALTER DATABASE.
		{"ALTER DATABASE x SET AUTO_C|", "AUTO_CLOSE, AUTO_CREATE_STATISTICS"},
		{"ALTER DATABASE [x y] SET AUTO_CLOSE |", "ON, OFF"},
		{"ALTER DATABASE CURRENT SET REC|", "RECOVERY, RECURSIVE_TRIGGERS"},
		{"ALTER DATABASE x\nSET\n  RECOVERY |", "FULL, BULK_LOGGED, SIMPLE"},
		{"ALTER DATABASE x SET RECOVERY SIMPLE |", ends},
		{"ALTER DATABASE x SET RECOVERY SIMPLE, REC|", "RECURSIVE_TRIGGERS"},
		{"ALTER DATABASE x SET COMPAT|", "COMPATIBILITY_LEVEL ="},
		{"ALTER DATABASE x SET COMPATIBILITY_LEVEL |", "="},
		{"ALTER DATABASE x SET COMPATIBILITY_LEVEL = |", "170, 160, 150, 140, 130, 120, 110, 100"},
		{"ALTER DATABASE x SET COMPATIBILITY_LEVEL = 160 |", ends},
		{"ALTER DATABASE x SET QUERY_STORE |", "= ON, = OFF, CLEAR, CLEAR ALL"},
		{"ALTER DATABASE x SET QUERY_STORE = |", "ON, OFF"},
		{"ALTER DATABASE x SET QUERY_STORE = ON (OPERATION_MODE = READ_ONLY) |", ends},
		{"ALTER DATABASE x SET TARGET_RECOVERY_TIME = |", ""},
		{"ALTER DATABASE x SET TARGET_RECOVERY_TIME = 60 |", "SECONDS, MINUTES"},
		{"ALTER DATABASE x SET SINGLE_USER |", ends},
		{"ALTER DATABASE x SET ALLOW_SNAPSHOT_ISOLATION ON |", ""},
		{"ALTER DATABASE x SET SINGLE_USER WITH |", "NO_WAIT, ROLLBACK AFTER, ROLLBACK IMMEDIATE"},
		{"ALTER DATABASE x SET SINGLE_USER WITH ROLLBACK |", "AFTER, IMMEDIATE"},
		{"ALTER DATABASE x SET SINGLE_USER WITH ROLLBACK AFTER 5 |", "SECONDS"},
		{"ALTER DATABASE x SET SINGLE_USER WITH ROLLBACK IMMEDIATE |", ""},
		{"ALTER DATABASE x SET SINGLE_USER WITH ROLLBACK IMMEDIATE\nDRO|", "DROP"},
		{"ALTER DATABASE x SET ONLINE\nSET NO|", "NOCOUNT, NOEXEC"},
		// Its scoped configuration.
		{"ALTER DATABASE SC|", "SCOPED CONFIGURATION"},
		{"ALTER DATABASE SCOPED |", "CONFIGURATION"},
		{"ALTER DATABASE SCOPED CONFIGURATION |", "SET, FOR SECONDARY, CLEAR PROCEDURE_CACHE"},
		{"ALTER DATABASE SCOPED CONFIGURATION FOR |", "SECONDARY"},
		{"ALTER DATABASE SCOPED CONFIGURATION FOR SECONDARY |", "SET"},
		{"ALTER DATABASE SCOPED CONFIGURATION CLEAR |", "PROCEDURE_CACHE"},
		{"ALTER DATABASE SCOPED CONFIGURATION SET PARAMETER_S|", "PARAMETER_SENSITIVE_PLAN_OPTIMIZATION =, PARAMETER_SNIFFING ="},
		{"ALTER DATABASE SCOPED CONFIGURATION SET PARAMETER_SNIFFING |", "="},
		{"ALTER DATABASE SCOPED CONFIGURATION SET PARAMETER_SNIFFING = |", "ON, OFF"},
		{"ALTER DATABASE SCOPED CONFIGURATION FOR SECONDARY SET PARAMETER_SNIFFING = |", "ON, OFF, PRIMARY"},
		{"ALTER DATABASE SCOPED CONFIGURATION FOR SECONDARY SET MAXDOP = |", "PRIMARY"},
		{"ALTER DATABASE SCOPED CONFIGURATION FOR SECONDARY SET ELEV|", ""},
		{"ALTER DATABASE SCOPED CONFIGURATION SET ELEVATE_ONLINE = |", "OFF, WHEN_SUPPORTED, FAIL_UNSUPPORTED"},
		{"ALTER DATABASE SCOPED CONFIGURATION SET MAXDOP = |", ""},
		{"ALTER DATABASE SCOPED CONFIGURATION SET MAXDOP = 4 |", ""},
		{"ALTER DATABASE SCOPED CONFIGURATION SET MAXDOP = 4, |", ""},
		{"ALTER DATABASE SCOPED CONFIGURATION SET MAXDOP = 4\nSEL|", "SELECT"},
		{"ALTER DATABASE SCOPED CONFIGURATION SET MAXDOP = 4\nSET NO|", "NOCOUNT, NOEXEC"},
		{"ALTER DATABASE [SCOPED] SET REC|", "RECOVERY, RECURSIVE_TRIGGERS"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			if got := strings.Join(settingLabels(t, newDDLTestPanel(t), tt.sql), ", "); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

// The whole lists: names of either statement, never a table.
func TestSQLSettingsLists(t *testing.T) {
	for sql, setting := range map[string]sqlparse.Setting{
		"SET |":                  {},
		"ALTER DATABASE x SET |": {Database: true},
		"ALTER DATABASE SCOPED CONFIGURATION SET |":               {Scoped: true},
		"ALTER DATABASE SCOPED CONFIGURATION FOR SECONDARY SET |": {Scoped: true, Secondary: true},
	} {
		qp := newDDLTestPanel(t)
		got := settingLabels(t, qp, sql)
		var want []string
		for _, o := range qp.settingOptions(setting) {
			want = append(want, o.name)
		}
		if len(want) < 30 || !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", sql, got, want)
		}
	}
}

// A SET that is another statement's clause completes as before.
func TestSQLSettingsLeaveOtherSets(t *testing.T) {
	for _, tt := range []struct{ sql, want string }{
		{"UPDATE dbo.Orders SET |", "Total"},
		{"UPDATE o SET o.Total = | FROM dbo.Orders o", "Total"},
		{"MERGE dbo.Orders AS t USING dbo.Customers AS s ON t.Id = s.Id WHEN MATCHED THEN UPDATE SET |", "Total"},
		{"ALTER TABLE dbo.Customers ADD FOREIGN KEY (Id) REFERENCES dbo.Orders (Id) ON DELETE SET |", "NULL"},
		{"DECLARE @abc int SET @a|", "@abc"},
		{"DECLARE @abc int SET @abc = |", "GETDATE"},
		{"SET NOCOUNT ON\nSELECT | FROM dbo.Orders", "Total"},
		{"SET NOCOUNT ON;\nSELECT | FROM dbo.Orders", "Total"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			got := settingLabels(t, newDDLTestPanel(t), tt.sql)
			if !slices.Contains(got, tt.want) || slices.Contains(got, "NOCOUNT") {
				t.Errorf("want %q and no option in %v", tt.want, got)
			}
		})
	}
}

func TestSQLSettingsByServer(t *testing.T) {
	boxed := func(version string) func(*testing.T) *db.ServerConn {
		return func(t *testing.T) *db.ServerConn { sc, _ := newGConnAtVersion(t, version); return sc }
	}
	azure := func(edition int) func(*testing.T) *db.ServerConn {
		return func(t *testing.T) *db.ServerConn { sc, _ := newGConnOnAzure(t, edition); return sc }
	}
	const alter, scoped = "ALTER DATABASE x SET ", "ALTER DATABASE SCOPED CONFIGURATION SET "
	for _, tt := range []struct {
		name string
		conn func(*testing.T) *db.ServerConn
		sql  string
		want string
	}{
		{"2016", boxed("13.0.6500.1"), alter + "COMPATIBILITY_LEVEL = |", "130, 120, 110, 100"},
		{"2017", boxed("14.0.2160.6"), alter + "COMPATIBILITY_LEVEL = |", "140, 130, 120, 110, 100"},
		{"2016", boxed("13.0.6500.1"), alter + "AC|", ""},
		{"2017", boxed("14.0.2160.6"), alter + "AC|", ""},
		{"2025", boxed("17.0.1165.4"), alter + "AC|", "ACCELERATED_DATABASE_RECOVERY ="},
		{"2016", boxed("13.0.6500.1"), alter + "TEMP|", ""},
		{"2017", boxed("14.0.2160.6"), alter + "TEMP|", "TEMPORAL_HISTORY_RETENTION"},
		{"2017", boxed("14.0.2160.6"), alter + "ENCRYPTION |", "ON, OFF"},
		{"2025", boxed("17.0.1165.4"), alter + "ENCRYPTION |", "ON, OFF, SUSPEND, RESUME"},
		{"Azure SQL Database", azure(5), alter + "COMPATIBILITY_LEVEL = 1|", "170, 160, 150, 140, 130, 120, 110, 100"},
		{"Azure SQL Database", azure(5), alter + "O|", ""},
		{"Azure SQL Database", azure(5), alter + "READ|", "READ_COMMITTED_SNAPSHOT, READ_ONLY, READ_WRITE"},
		{"Managed Instance", azure(8), alter + "READ|", "READ_COMMITTED_SNAPSHOT"},
		{"Managed Instance", azure(8), alter + "RECOV|", ""},
		{"Warehouse", fabricConn, alter + "|",
			"DATA_LAKE_LOG_PUBLISHING =, PROACTIVE_STATISTICS_REFRESH =, RESULT_SET_CACHING, TIME_TRAVEL_RETENTION_PERIOD =, TIMESTAMP =, VORDER ="},
		{"2016", boxed("13.0.6500.1"), scoped + "|",
			"LEGACY_CARDINALITY_ESTIMATION =, MAXDOP =, PARAMETER_SNIFFING =, QUERY_OPTIMIZER_HOTFIXES ="},
		{"2017", boxed("14.0.2160.6"), scoped + "I|", "IDENTITY_CACHE ="},
		{"2025", boxed("17.0.1165.4"), scoped + "I|",
			"IDENTITY_CACHE =, INTERLEAVED_EXECUTION_TVF =, ISOLATE_SECURITY_POLICY_CARDINALITY ="},
		{"2025", boxed("17.0.1165.4"), scoped + "TI|", ""},
		{"Azure SQL Database", azure(5), scoped + "TI|", "TIME_ZONE ="},
		{"Managed Instance", azure(8), scoped + "OPTIMIZED|", ""},
		{"Warehouse", fabricConn, scoped + "|", ""},
		{"Warehouse", fabricConn, "ALTER DATABASE SCOPED CONFIGURATION |", ""},
		{"Warehouse", fabricConn, "ALTER DATABASE SC|", ""},
		{"Warehouse", fabricConn, alter + "RESULT_SET_CACHING ON |", ""},
		{"Warehouse", fabricConn, "SET S|", "SHOWPLAN_XML"},
	} {
		t.Run(tt.name+" "+tt.sql, func(t *testing.T) {
			qp := newDDLTestPanel(t)
			sc := tt.conn(t)
			sc.Opts = qp.conn.Opts
			qp.app.connections = append(qp.app.connections, sc)
			qp.conn = sc
			if got := strings.Join(settingLabels(t, qp, tt.sql), ", "); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

// An option waits for no catalog; IDENTITY_INSERT's table does. A phrase
// already typed past the cursor is not typed twice.
func TestSQLSettingsText(t *testing.T) {
	qp := newDDLTestPanel(t)
	qp.currentInventory().loading = true
	for sql, want := range map[string]string{
		"SET NOC|":              "NOCOUNT",
		"SET IDENTITY_INSERT |": loadingCompletionItem.Label,
	} {
		if got := strings.Join(settingLabels(t, qp, sql), ", "); got != want {
			t.Errorf("%s: got %s, want %s", sql, got, want)
		}
	}
	for sql, want := range map[string]string{
		"ALTER DATABASE x SET COMPAT|":       "COMPATIBILITY_LEVEL =",
		"ALTER DATABASE x SET COMPAT| = 160": "COMPATIBILITY_LEVEL",
		"SET TRAN| ISOLATION LEVEL SNAPSHOT": "TRANSACTION",
	} {
		lines, row, col := linesAndCursor(t, sql)
		items, _ := newDDLTestPanel(t).sqlCompletionCandidates(completionReq(lines, row, col))
		if len(items) != 1 || items[0].Text != want || !items[0].AppendSpace {
			t.Errorf("%s: got %+v, want text %q", sql, items, want)
		}
	}
}

// The tables hold what SettingAt can yield: upper-case words, a name once per
// platform and version, sorted as the popup shows them.
func TestSettingTables(t *testing.T) {
	for _, table := range [][]setOption{sessionOptions, databaseOptions, scopedOptions} {
		for i, o := range table {
			if i > 0 && strings.ReplaceAll(table[i-1].name, "_", " ") > strings.ReplaceAll(o.name, "_", " ") {
				t.Errorf("%s is out of order", o.name)
			}
			for _, phrase := range append([]string{o.name}, o.values...) {
				lexed, ok := sqlparse.SettingAt([]rune("SET "+phrase), 0, len("SET "+phrase))
				if !ok || !slices.Equal(lexed.Items[0], strings.Fields(phrase)) && !strings.HasPrefix(phrase, "#") {
					t.Errorf("%q reads as %v", phrase, lexed.Items)
				}
			}
		}
	}
}
