package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/sqlparse"
)

// Each case is what the popup holds, exactly, on a 2025 server.
func TestSQLOptionListsExact(t *testing.T) {
	const (
		xml = "ALLOW_PAGE_LOCKS =, ALLOW_ROW_LOCKS =, DROP_EXISTING =, FILLFACTOR =, IGNORE_DUP_KEY =, MAXDOP =, ONLINE =, " +
			"PAD_INDEX =, SORT_IN_TEMPDB =, STATISTICS_NORECOMPUTE =, XML_COMPRESSION ="
		fullText = "CREATE FULLTEXT INDEX ON dbo.Orders (Id) KEY INDEX PK_Orders ON cat\n"
		waits    = "ABORT_AFTER_WAIT =, MAX_DURATION ="
		inline   = "ALLOW_PAGE_LOCKS =, ALLOW_ROW_LOCKS =, DATA_COMPRESSION =, FILLFACTOR =, IGNORE_DUP_KEY =, " +
			"OPTIMIZE_FOR_SEQUENTIAL_KEY =, PAD_INDEX =, STATISTICS_INCREMENTAL =, STATISTICS_NORECOMPUTE =, XML_COMPRESSION ="
	)
	for _, tt := range []struct{ sql, want string }{
		// Indexes.
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (|)", "ALLOW_PAGE_LOCKS =, ALLOW_ROW_LOCKS =, DATA_COMPRESSION =, DROP_EXISTING =, " +
			"FILLFACTOR =, IGNORE_DUP_KEY =, MAX_DURATION =, MAXDOP =, ONLINE =, OPTIMIZE_FOR_SEQUENTIAL_KEY =, PAD_INDEX =, RESUMABLE =, " +
			"SORT_IN_TEMPDB =, STATISTICS_INCREMENTAL =, STATISTICS_NORECOMPUTE =, XML_COMPRESSION ="},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (onl|", "ONLINE ="},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (ONLINE |", "="},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (ONLINE = |", "ON, OFF"},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (ONLINE = ON |", ""},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (ONLINE = ON\nSE|", ""},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (ONLINE = ON, O|", "OPTIMIZE_FOR_SEQUENTIAL_KEY ="},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (ONLINE = ON (|", "WAIT_AT_LOW_PRIORITY"},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (ONLINE = OFF (|", ""},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (ONLINE = ON (WAIT_AT_LOW_PRIORITY (|", waits},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (ONLINE = ON (WAIT_AT_LOW_PRIORITY (MAX_DURATION = 1 |", "MINUTES"},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (ONLINE = ON (WAIT_AT_LOW_PRIORITY (MAX_DURATION = 1 MINUTES, ABORT_AFTER_WAIT = |", "NONE, SELF, BLOCKERS"},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (FILLFACTOR = |", ""},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (DATA_COMPRESSION = |", "NONE, ROW, PAGE"},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (DATA_COMPRESSION = PAGE |", "ON PARTITIONS"},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (DATA_COMPRESSION = PAGE ON |", "PARTITIONS"},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (DATA_COMPRESSION = PAGE ON PARTITIONS (|", ""},
		{"CREATE INDEX i ON dbo.Orders (Id) WITH (DATA_COMPRESSION = PAGE ON PARTITIONS (1), X|", "XML_COMPRESSION ="},
		{"CREATE UNIQUE CLUSTERED INDEX i\n  ON dbo.Orders (Id)\n  WITH (\n    PAD_INDEX = ON,\n    FI|", "FILLFACTOR ="},
		{"CREATE NONCLUSTERED COLUMNSTORE INDEX i ON dbo.Orders (Id) WITH (|", "COMPRESSION_DELAY =, DATA_COMPRESSION =, DROP_EXISTING =, MAXDOP =, ONLINE ="},
		{"CREATE CLUSTERED COLUMNSTORE INDEX i ON dbo.Orders WITH (DATA_COMPRESSION = |", "COLUMNSTORE, COLUMNSTORE_ARCHIVE"},
		{"CREATE PRIMARY XML INDEX i ON dbo.Orders (Id) WITH (|", xml},
		{"CREATE XML INDEX i ON dbo.Orders (Id) USING XML INDEX p FOR PATH WITH (|", xml},
		{"CREATE XML INDEX i ON dbo.Orders (Id) USING XML INDEX p FOR PATH WITH (ONLINE = |", "OFF"},
		{"CREATE PRIMARY XML INDEX i ON dbo.Orders (Id) WITH (XML_COMPRESSION = ON |", "ON PARTITIONS"},
		{"CREATE SPATIAL INDEX i ON dbo.Orders (Id) WITH (|", "ALLOW_PAGE_LOCKS =, ALLOW_ROW_LOCKS =, BOUNDING_BOX =, " +
			"CELLS_PER_OBJECT =, DATA_COMPRESSION =, DROP_EXISTING =, FILLFACTOR =, GRIDS =, IGNORE_DUP_KEY =, MAXDOP =, ONLINE =, " +
			"PAD_INDEX =, SORT_IN_TEMPDB =, STATISTICS_NORECOMPUTE ="},
		{"CREATE SPATIAL INDEX i ON dbo.Orders (Id) USING GEOMETRY_GRID WITH (BOUNDING_BOX = (|", "XMAX =, XMIN =, YMAX =, YMIN ="},
		{"CREATE SPATIAL INDEX i ON dbo.Orders (Id) USING GEOMETRY_GRID WITH (BOUNDING_BOX = (0, 0, 9, 9), G|", "GRIDS ="},
		{"CREATE SPATIAL INDEX i ON dbo.Orders (Id) USING GEOMETRY_GRID WITH (GRIDS = (LEVEL_1 = LOW, |", "LEVEL_2 =, LEVEL_3 =, LEVEL_4 ="},
		{"CREATE SPATIAL INDEX i ON dbo.Orders (Id) USING GEOMETRY_GRID WITH (GRIDS = (LEVEL_1 = |", "LOW, MEDIUM, HIGH"},
		{"CREATE SPATIAL INDEX i ON dbo.Orders (Id) USING GEOMETRY_AUTO_GRID WITH (G|", ""},
		{"CREATE SPATIAL INDEX i ON dbo.Orders (Id) USING GEOMETRY_AUTO_GRID WITH (B|", "BOUNDING_BOX ="},
		{"CREATE SPATIAL INDEX i ON dbo.Orders (Id) USING GEOGRAPHY_GRID WITH (B|", ""},
		{"CREATE SPATIAL INDEX i ON dbo.Orders (Id) USING GEOGRAPHY_GRID WITH (G|", "GRIDS ="},
		{"CREATE SPATIAL INDEX i ON dbo.Orders (Id) WITH (DATA_COMPRESSION = PAGE |", ""},
		{"CREATE JSON INDEX i ON dbo.Orders (Id) FOR ('$.a') WITH (|", "ALLOW_PAGE_LOCKS =, ALLOW_ROW_LOCKS =, DATA_COMPRESSION =, " +
			"DROP_EXISTING =, FILLFACTOR =, MAXDOP =, OPTIMIZE_FOR_ARRAY_SEARCH =, PAD_INDEX ="},
		{"CREATE VECTOR INDEX i ON dbo.Orders (Id) WITH (|", "MAXDOP =, METRIC =, TYPE ="},
		{"CREATE VECTOR INDEX i ON dbo.Orders (Id) WITH (METRIC = 'cosine', T|", "TYPE ="},
		{fullText + "WITH (|", "CHANGE_TRACKING =, SEARCH PROPERTY LIST =, STOPLIST ="},
		{fullText + "WITH |", "CHANGE_TRACKING =, SEARCH PROPERTY LIST =, STOPLIST ="},
		{fullText + "WITH CHANGE_TRACKING = |", "AUTO, MANUAL, OFF"},
		{fullText + "WITH CHANGE_TRACKING = OFF, |", "NO POPULATION, SEARCH PROPERTY LIST =, STOPLIST ="},
		{fullText + "WITH (CHANGE_TRACKING OFF, NO |", "POPULATION"},
		{fullText + "WITH (CHANGE_TRACKING = AUTO, N|", ""},
		{fullText + "WITH (SEARCH PROPERTY |", "LIST ="},
		{fullText + "WITH (STOPLIST = |", "OFF, SYSTEM"},
		{"CREATE PROCEDURE dbo.p AS\nCREATE SPATIAL INDEX i ON dbo.Orders (Id) WITH (C|", "CELLS_PER_OBJECT ="},
		{"ALTER INDEX i ON dbo.Orders SET (|", "ALLOW_PAGE_LOCKS =, ALLOW_ROW_LOCKS =, COMPRESSION_DELAY =, IGNORE_DUP_KEY =, OPTIMIZE_FOR_SEQUENTIAL_KEY =, STATISTICS_NORECOMPUTE ="},
		{"ALTER INDEX ALL ON testdb..Orders SET (IGN|", "IGNORE_DUP_KEY ="},
		{"ALTER INDEX i ON dbo.Orders REBUILD WITH (DATA_COMPRESSION = |", "NONE, ROW, PAGE, COLUMNSTORE, COLUMNSTORE_ARCHIVE"},
		{"ALTER INDEX i ON dbo.Orders REBUILD PARTITION = ALL WITH (F|", "FILLFACTOR ="},
		{"ALTER INDEX i ON dbo.Orders REBUILD PARTITION = 2 WITH (|", "DATA_COMPRESSION =, MAX_DURATION =, MAXDOP =, ONLINE =, RESUMABLE =, SORT_IN_TEMPDB =, XML_COMPRESSION ="},
		{"ALTER INDEX i ON dbo.Orders REORGANIZE WITH (|", "COMPRESS_ALL_ROW_GROUPS =, LOB_COMPACTION ="},
		{"ALTER INDEX i ON dbo.Orders RESUME WITH (|", "MAX_DURATION =, MAXDOP =, WAIT_AT_LOW_PRIORITY"},
		{"ALTER INDEX i ON dbo.Orders RESUME WITH (WAIT_AT_LOW_PRIORITY (|", waits},
		{"DROP INDEX i ON dbo.Orders WITH (|", "MAXDOP =, MOVE TO, ONLINE ="},
		// Tables.
		{"ALTER TABLE dbo.Orders SET (|", "FILESTREAM_ON =, LOCK_ESCALATION =, SYSTEM_VERSIONING ="},
		{"ALTER TABLE dbo.Orders SET (LOCK_ESCALATION = |)", "AUTO, TABLE, DISABLE"},
		{"ALTER TABLE dbo.Orders SET (SYSTEM_VERSIONING = ON (|", "DATA_CONSISTENCY_CHECK =, HISTORY_RETENTION_PERIOD =, HISTORY_TABLE ="},
		{"ALTER TABLE dbo.Orders SET (SYSTEM_VERSIONING = ON (HISTORY_TABLE = dbo.|", "Customers, Orders"},
		{"ALTER TABLE dbo.Orders SET (SYSTEM_VERSIONING = ON (HISTORY_TABLE = dbo.h, HISTORY_RETENTION_PERIOD = 6 |", "DAYS, WEEKS, MONTHS, YEARS"},
		{"ALTER TABLE dbo.Orders REBUILD WITH (R|", ""},
		{"ALTER TABLE dbo.Orders REBUILD PARTITION = 1 WITH (|", "DATA_COMPRESSION =, MAXDOP =, ONLINE =, SORT_IN_TEMPDB =, XML_COMPRESSION ="},
		{"ALTER TABLE dbo.Orders ADD CONSTRAINT k PRIMARY KEY (Id) WITH (R|", "RESUMABLE ="},
		{"ALTER TABLE dbo.Orders WITH CHECK ADD x int, CONSTRAINT k UNIQUE (Id) WITH (FI|", "FILLFACTOR ="},
		{"ALTER TABLE dbo.Orders ADD CONSTRAINT k PRIMARY KEY (Id) WITH (ONLINE = ON (|", ""},
		{"ALTER TABLE dbo.Orders ADD INDEX h HASH (Id) WITH (|", "BUCKET_COUNT ="},
		{"ALTER TABLE dbo.Orders DROP CONSTRAINT k WITH (|", "MAXDOP =, MOVE TO, ONLINE ="},
		{"ALTER TABLE dbo.Orders ALTER COLUMN Id int WITH (|", "ONLINE ="},
		{"ALTER TABLE dbo.Orders SWITCH TO dbo.Customers WITH (|", "WAIT_AT_LOW_PRIORITY"},
		{"ALTER TABLE dbo.Orders ENABLE CHANGE_TRACKING WITH (|", "TRACK_COLUMNS_UPDATED ="},
		// External file formats.
		{"CREATE EXTERNAL FILE FORMAT f WITH (|", "FORMAT_TYPE ="},
		{"CREATE EXTERNAL FILE FORMAT f\nWITH (\n    FORMAT_TYPE = |)", "DELIMITEDTEXT, PARQUET, DELTA"},
		{"CREATE EXTERNAL FILE FORMAT f WITH (FORMAT_TYPE = P|", "PARQUET"},
		// CREATE STATISTICS: its WITH takes no parentheses; FULLSCAN and SAMPLE
		// exclude each other.
		{"CREATE STATISTICS s ON dbo.Orders (Id) WITH |", "AUTO_DROP =, FULLSCAN, INCREMENTAL =, MAXDOP =, NORECOMPUTE, PERSIST_SAMPLE_PERCENT =, SAMPLE"},
		{"CREATE STATISTICS s ON dbo.Orders (Id) WHERE Id > 1\nWITH FULLSCAN, |", "AUTO_DROP =, INCREMENTAL =, MAXDOP =, NORECOMPUTE, PERSIST_SAMPLE_PERCENT ="},
		{"CREATE STATISTICS s ON dbo.Orders (Id) WITH SAMPLE 50 |", "PERCENT, ROWS"},
		{"CREATE STATISTICS s ON dbo.Orders (Id) WITH F|", "FULLSCAN"},
		{"CREATE STATISTICS s ON dbo.Orders (Id) WITH NORECOMPUTE, INCREMENTAL = |", "ON, OFF"},
		// Module headers: each kind's WITH options, unparenthesised, then what
		// follows them (checked on SQL Server 2022: an inline function takes
		// ENCRYPTION and SCHEMABINDING alone, a multi-statement one no NULL
		// INPUT option, a DDL trigger no EXECUTE AS OWNER).
		{"CREATE VIEW dbo.v WITH |", "ENCRYPTION, SCHEMABINDING, VIEW_METADATA"},
		{"CREATE VIEW dbo.v WITH S|", "SCHEMABINDING"},
		{"CREATE PROCEDURE dbo.p WITH R|", "RECOMPILE"},
		{"CREATE PROC dbo.p WITH EXECUTE AS 'dbo' |", "AS, FOR REPLICATION"},
		{"CREATE PROC dbo.p WITH EXECUTE AS N'dbo' |", "AS, FOR REPLICATION"},
		{"CREATE PROC dbo.p WITH EXEC AS |", "CALLER, SELF, OWNER"},
		{"CREATE PROC dbo.p WITH EXEC AS OWNER, |", "ENCRYPTION, NATIVE_COMPILATION, RECOMPILE, SCHEMABINDING"},
		{"CREATE PROC dbo.p WITH RECOMPILE FOR |", "REPLICATION"},
		{"CREATE PROC dbo.p WITH RECOMPILE FOR REPLICATION |", "AS"},
		{"CREATE OR ALTER VIEW dbo.v (a) WITH SCHEMABINDING, |", "ENCRYPTION, VIEW_METADATA"},
		{"ALTER VIEW dbo.v WITH SCHEMABINDING |", "AS"},
		{"CREATE PROCEDURE dbo.p @a int = 1, @b varchar(10) WITH |", "ENCRYPTION, EXECUTE AS, NATIVE_COMPILATION, RECOMPILE, SCHEMABINDING"},
		{"CREATE PROC dbo.p WITH EXECUTE AS |", "CALLER, SELF, OWNER"},
		{"CREATE PROC dbo.p WITH EXECUTE AS OWNER, RECOMPILE |", "AS, FOR REPLICATION"},
		{"CREATE FUNCTION dbo.f(@a int) RETURNS decimal(10, 2) WITH |", "CALLED ON NULL INPUT, ENCRYPTION, EXECUTE AS, INLINE =, " +
			"NATIVE_COMPILATION, RETURNS NULL ON NULL INPUT, SCHEMABINDING"},
		{"CREATE FUNCTION dbo.f() RETURNS int WITH INLINE = |", "ON, OFF"},
		{"CREATE FUNCTION dbo.f() RETURNS int WITH RETURNS NULL ON NULL INPUT, |", "ENCRYPTION, EXECUTE AS, INLINE =, NATIVE_COMPILATION, SCHEMABINDING"},
		{"CREATE FUNCTION dbo.f() RETURNS TABLE WITH |", "ENCRYPTION, SCHEMABINDING"},
		{"CREATE FUNCTION dbo.f() RETURNS @t TABLE (a int) WITH |", "ENCRYPTION, EXECUTE AS, SCHEMABINDING"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders WITH |", "ENCRYPTION, EXECUTE AS, NATIVE_COMPILATION, SCHEMABINDING"},
		{"CREATE TRIGGER dbo.t ON dbo.Orders WITH ENCRYPTION |", "FOR, AFTER, INSTEAD OF"},
		{"CREATE TRIGGER t ON DATABASE WITH EXECUTE AS |", "CALLER, SELF"},
		{"CREATE TRIGGER t ON ALL SERVER WITH ENCRYPTION |", "FOR, AFTER"},
		{"CREATE TABLE dbo.x (id int) WITH (|", "DATA_COMPRESSION =, DURABILITY =, LEDGER =, MEMORY_OPTIMIZED =, SYSTEM_VERSIONING =, XML_COMPRESSION ="},
		{"CREATE TABLE dbo.x (id int) WITH (LEDGER = ON (LEDGER_VIEW = dbo.v (T|", "TRANSACTION_ID_COLUMN_NAME ="},
		{"CREATE TABLE dbo.x (id int, CONSTRAINT k PRIMARY KEY (id) WITH (|", inline},
		{"CREATE TABLE dbo.x (id int PRIMARY KEY WITH (|", inline},
		{"CREATE TABLE dbo.x (id int, INDEX c CLUSTERED COLUMNSTORE WITH (|", "COMPRESSION_DELAY =, DATA_COMPRESSION ="},
		{"CREATE TABLE dbo.x (id int PRIMARY KEY NONCLUSTERED HASH WITH (|", "BUCKET_COUNT ="},
		{"DECLARE @t TABLE (id int PRIMARY KEY WITH (IGN|", "IGNORE_DUP_KEY ="},
		{"CREATE TYPE dbo.x AS TABLE (id int PRIMARY KEY WITH (|", "IGNORE_DUP_KEY ="},
		{"CREATE TYPE dbo.x AS TABLE (id int) WITH (|", "MEMORY_OPTIMIZED ="},
		// Databases.
		{"ALTER DATABASE x SET QUERY_STORE = ON (|)", "CLEANUP_POLICY =, DATA_FLUSH_INTERVAL_SECONDS =, INTERVAL_LENGTH_MINUTES =, " +
			"MAX_PLANS_PER_QUERY =, MAX_STORAGE_SIZE_MB =, OPERATION_MODE =, QUERY_CAPTURE_MODE =, QUERY_CAPTURE_POLICY =, " +
			"SIZE_BASED_CLEANUP_MODE =, WAIT_STATS_CAPTURE_MODE ="},
		{"ALTER DATABASE x SET QUERY_STORE (OPERATION_MODE = |", "READ_WRITE, READ_ONLY"},
		{"ALTER DATABASE x SET QUERY_STORE = ON (OPERATION_MODE = READ_ONLY, CLEANUP_POLICY = (|", "STALE_QUERY_THRESHOLD_DAYS ="},
		{"ALTER DATABASE x SET RECOVERY SIMPLE, QUERY_STORE = ON (QUERY_CAPTURE_POLICY = (STALE_CAPTURE_POLICY_THRESHOLD = 1 |", "DAYS, HOURS"},
		{"ALTER DATABASE x SET QUERY_STORE = OFF (|", ""},
		{"ALTER DATABASE CURRENT SET CHANGE_TRACKING (|", "AUTO_CLEANUP =, CHANGE_RETENTION ="},
		{"ALTER DATABASE x SET CHANGE_TRACKING = ON (CHANGE_RETENTION = 2 |", "DAYS, HOURS, MINUTES"},
		{"ALTER DATABASE x SET AUTO_CREATE_STATISTICS ON (|", "INCREMENTAL ="},
		{"ALTER DATABASE x SET AUTOMATIC_TUNING (FORCE_LAST_GOOD_PLAN = |", "DEFAULT, ON, OFF"},
		{"ALTER DATABASE x SET FILESTREAM (NON_TRANSACTED_ACCESS = |", "OFF, READ_ONLY, FULL"},
		// Where the statement starts.
		{"SELECT * FROM dbo.Orders\nALTER INDEX i ON dbo.Orders REORGANIZE WITH (L|", "LOB_COMPACTION ="},
		{"ALTER INDEX i ON dbo.Orders REBUILD WITH (ONLINE = ON)\nALTER INDEX i ON dbo.Orders SET (IG|", "IGNORE_DUP_KEY ="},
		{"CREATE PROCEDURE dbo.p AS\nALTER INDEX i ON dbo.Orders REORGANIZE WITH (L|", "LOB_COMPACTION ="},
		{"IF 1 = 1 ALTER TABLE dbo.Orders SET (LOCK|", "LOCK_ESCALATION ="},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			if got := strings.Join(settingLabels(t, newDDLTestPanel(t), tt.sql), ", "); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

// Parentheses that hold no options complete as before.
func TestSQLOptionListsLeaveOtherGroups(t *testing.T) {
	for _, tt := range []struct{ sql, want string }{
		{"CREATE INDEX i ON dbo.Orders (|", "Total"},
		{"CREATE INDEX i ON dbo.Orders (Id) INCLUDE (|", "Total"},
		{"ALTER TABLE dbo.Orders ADD CHECK (|", "Total"},
		{"SELECT * FROM dbo.Orders WHERE (|", "Total"},
		{"CREATE FULLTEXT INDEX ON dbo.Orders (Id) KEY INDEX PK_Orders WITH STOPLIST = SYSTEM\nSELECT * FROM dbo.Orders WHERE Id IN (|", "Total"},
		{"CREATE FULLTEXT INDEX ON dbo.Orders (Id) KEY INDEX PK_Orders WITH STOPLIST = SYSTEM\nSEL|", "SELECT"},
		{"CREATE STATISTICS s ON dbo.Orders (Id) WITH FULLSCAN\nSEL|", "SELECT"},
		{"UPDATE STATISTICS dbo.Orders WITH FULLSCAN\nSELECT * FROM dbo.Orders WHERE Id IN (|", "Total"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			if got := settingLabels(t, newDDLTestPanel(t), tt.sql); !slices.Contains(got, tt.want) {
				t.Errorf("want %q in %v", tt.want, got)
			}
		})
	}
}

func TestSQLOptionListsByServer(t *testing.T) {
	boxed := func(version string) func(*testing.T) *db.ServerConn {
		return func(t *testing.T) *db.ServerConn { sc, _ := newGConnAtVersion(t, version); return sc }
	}
	azure := func(t *testing.T) *db.ServerConn { sc, _ := newGConnOnAzure(t, 5); return sc }
	v2016, v2017 := boxed("13.0.6500.1"), boxed("14.0.2160.6")
	const create, tuning = "CREATE INDEX i ON dbo.Orders (Id) WITH (", "ALTER DATABASE x SET AUTOMATIC_TUNING ("
	for _, tt := range []struct {
		name string
		conn func(*testing.T) *db.ServerConn
		sql  string
		want string
	}{
		{"2016", v2016, create + "R|", ""},
		{"2016", v2016, create + "ONLINE = ON (|", ""},
		{"2016", v2016, "ALTER INDEX i ON dbo.Orders REBUILD WITH (ONLINE = ON (|", "WAIT_AT_LOW_PRIORITY"},
		{"2016", v2016, "ALTER INDEX i ON dbo.Orders REBUILD WITH (R|", ""},
		{"2017", v2017, "ALTER INDEX i ON dbo.Orders REBUILD WITH (R|", "RESUMABLE ="},
		{"2016", v2016, "CREATE COLUMNSTORE INDEX i ON dbo.Orders (Id) WITH (O|", ""},
		{"2017", v2017, "CREATE COLUMNSTORE INDEX i ON dbo.Orders (Id) WITH (O|", "ONLINE ="},
		{"2016", v2016, "ALTER TABLE dbo.Orders SET (SYSTEM_VERSIONING = ON (H|", "HISTORY_TABLE ="},
		{"2016", v2016, "ALTER DATABASE x SET QUERY_STORE = ON (W|", ""},
		{"2017", v2017, "ALTER DATABASE x SET QUERY_STORE = ON (QUERY_CAPTURE_MODE = |", "ALL, AUTO, NONE"},
		{"2017", v2017, tuning + "FORCE_LAST_GOOD_PLAN = |", "ON, OFF"},
		{"Azure SQL Database", azure, tuning + "|", "CREATE_INDEX =, DROP_INDEX =, FORCE_LAST_GOOD_PLAN ="},
		{"Azure SQL Database", azure, "ALTER TABLE dbo.Orders SET (|", "LOCK_ESCALATION =, SYSTEM_VERSIONING ="},
		{"2017", v2017, "CREATE PRIMARY XML INDEX i ON dbo.Orders (Id) WITH (X|", ""},
		{"2017", v2017, "CREATE JSON INDEX i ON dbo.Orders (Id) WITH (|", ""},
		{"2017", v2017, "CREATE VECTOR INDEX i ON dbo.Orders (Id) WITH (|", ""},
		{"2016", v2016, "CREATE SPATIAL INDEX i ON dbo.Orders (Id) WITH (G|", "GRIDS ="},
		{"Azure SQL Database", azure, "CREATE JSON INDEX i ON dbo.Orders (Id) WITH (O|", "OPTIMIZE_FOR_ARRAY_SEARCH ="},
		{"Warehouse", fabricConn, "CREATE SPATIAL INDEX i ON dbo.Orders (Id) WITH (|", ""},
		{"Warehouse", fabricConn, "CREATE TABLE dbo.x (id int) WITH (|", ""},
		{"2017", v2017, "CREATE STATISTICS s ON dbo.Orders (Id) WITH |", "FULLSCAN, INCREMENTAL =, MAXDOP =, NORECOMPUTE, PERSIST_SAMPLE_PERCENT =, SAMPLE"},
		{"Warehouse", fabricConn, "CREATE STATISTICS s ON dbo.Orders (Id) WITH |", "FULLSCAN, SAMPLE"},
		{"Warehouse", fabricConn, "CREATE STATISTICS s ON dbo.Orders (Id) WITH SAMPLE 10 |", "PERCENT"},
		{"Warehouse", fabricConn, "CREATE STATISTICS s ON dbo.Orders (Id) WITH FULLSCAN, |", ""},
		{"2017", v2017, "CREATE FUNCTION dbo.f() RETURNS int WITH I|", ""},
		{"Warehouse", fabricConn, "CREATE VIEW dbo.v WITH |", "SCHEMABINDING"},
		{"Warehouse", fabricConn, "CREATE PROCEDURE dbo.p WITH |", "ENCRYPTION, RECOMPILE"},
		{"Warehouse", fabricConn, "CREATE PROCEDURE dbo.p WITH RECOMPILE |", "AS"},
		{"Warehouse", fabricConn, "CREATE FUNCTION dbo.f() RETURNS int WITH |", "CALLED ON NULL INPUT, INLINE =, RETURNS NULL ON NULL INPUT, SCHEMABINDING"},
		{"Warehouse", fabricConn, "CREATE FUNCTION dbo.f() RETURNS int WITH INLINE = |", "AUTO"},
		{"Warehouse", fabricConn, "CREATE FUNCTION dbo.f() RETURNS TABLE WITH |", "SCHEMABINDING"},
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

// Every owner has a list, in the popup's order, whose words are as
// sqlparse.OptionListAt reads them.
func TestOptionListTables(t *testing.T) {
	var check func(path string, table []setOption)
	check = func(path string, table []setOption) {
		if len(table) == 0 {
			t.Errorf("%s has no options", path)
		}
		order := func(o setOption) string { return strings.ReplaceAll(o.name, "_", " ") }
		for i, o := range table {
			if i > 0 && order(table[i-1]) > order(o) {
				t.Errorf("%s: %s is out of order", path, o.name)
			}
			if o.on == 0 {
				t.Errorf("%s: %s is on no platform", path, o.name)
			}
			for _, phrase := range append([]string{o.name}, o.values...) {
				buf := []rune("ALTER TABLE t SET (" + phrase)
				l, ok := sqlparse.OptionListAt(buf, 0, len(buf))
				if !ok || !slices.Equal(l.Items[0], strings.Fields(phrase)) && !strings.HasPrefix(phrase, "#") {
					t.Errorf("%s: %q reads as %v", path, phrase, l.Items)
				}
			}
			if o.inside != nil {
				check(path+" "+o.name, o.inside)
			}
		}
	}
	for owner, table := range optionLists {
		if owner := sqlparse.OptionOwner(owner); owner != sqlparse.OptionsDatabase {
			check(string(rune('0'+owner)), table)
		}
	}
	for _, o := range databaseOptions {
		if o.inside != nil {
			check(o.name, o.inside)
		}
	}
}
