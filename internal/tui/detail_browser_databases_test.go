package tui

import (
	"context"
	"database/sql/driver"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	mssql "github.com/microsoft/go-mssqldb"
	"github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
)

// databaseSizesResp answers Server.DatabaseSizes, the one sys.master_files
// read behind the Databases list's size columns.
func databaseSizesResp(rows ...[]driver.Value) fakeResponse {
	return fakeResponse{match: "SUM(CASE WHEN mf.type = 1 THEN 0", cols: 3, rows: rows}
}

func databaseSizeRow(id int, dataMB, logMB int64) []driver.Value {
	return []driver.Value{int64(id), dataMB * 1024, logMB * 1024}
}

func TestDatabasesDetailsKeepsFoldersAndFillsSizesFromOneRead(t *testing.T) {
	for _, c := range []struct {
		name   string
		azure  bool
		filter bool
		dbs    [][]driver.Value
		want   []string
		// edition is the Azure engine; zero is Azure SQL Database.
		edition gosmo.EngineEdition
	}{
		{"filtered", false, true, [][]driver.Value{
			databaseRow(1, "master", 0), databaseRow(7, "app_a", 0),
			databaseRow(8, "app_b", 0), databaseRow(9, "app_snapshot", 7),
		}, []string{"System Databases", "Database Snapshots", "app_a", "app_b"}, 0},
		{"no_system", false, false, [][]driver.Value{databaseRow(7, "app_a", 0)},
			[]string{"Database Snapshots", "app_a"}, 0},
		{"azure", true, false, [][]driver.Value{databaseRow(1, "master", 0), databaseRow(7, "app_a", 0)},
			[]string{"System Databases", "app_a"}, 0},
		{"empty", false, false, nil, []string{"Database Snapshots"}, 0},
		{"azure_no_system", true, false, [][]driver.Value{databaseRow(7, "app_a", 0)}, []string{"app_a"}, 0},
		{"synapse_dedicated", true, false, [][]driver.Value{databaseRow(1, "master", 0), databaseRow(7, "app_a", 0)},
			[]string{"System Databases", "app_a"}, gosmo.EngineAzureSynapse},
		{"fabric_sql_database", true, false, [][]driver.Value{databaseRow(7, "app_a", 0)},
			[]string{"app_a"}, gosmo.EngineFabricSQLDatabase},
		{"managed_instance", true, false, [][]driver.Value{databaseRow(1, "master", 0), databaseRow(7, "app_a", 0)},
			[]string{"System Databases", "app_a"}, gosmo.EngineAzureManagedInst},
	} {
		t.Run(c.name, func(t *testing.T) {
			// Only SQL Server and Managed Instance have sys.master_files.
			sized := !c.azure || c.edition == gosmo.EngineAzureManagedInst
			// app_b has no sys.master_files row (not visible to the login).
			responses := []fakeResponse{
				databasesListResp(c.dbs...),
				databaseSizesResp(databaseSizeRow(7, 80, 20), databaseSizeRow(1, 8, 2)),
			}
			var sc *dbconn.ServerConn
			var inst *gFake
			if c.azure {
				edition := c.edition
				if edition == 0 {
					edition = gosmo.EngineAzureSQLDatabase
				}
				sc, inst = newGConnOnAzure(t, int(edition), responses...)
			} else {
				sc, inst = newGConn(t, responses...)
			}
			a := newTestApp()
			addTestConnOf(a, sc)
			pane := NewDetailBrowser("Details")
			a.detailBrowser = pane
			node := &explorerNode{label: "Databases", data: nodeData{Type: NodeDatabases, conn: sc}}
			if c.filter {
				node.data.Filter = nameFilter("app_")
			}
			pane.ShowNodeDetails(a, node)
			drainUntil(t, a, func() bool { return pane.cache[node] != nil }, "database Details to finish")
			result := pane.cache[node]
			if result.err != nil {
				t.Fatal(result.err)
			}
			var names []string
			for i, row := range result.rows {
				names = append(names, row[0])
				switch row[0] {
				case "System Databases", "Database Snapshots":
					for _, value := range row[1:] {
						if value != "" {
							t.Errorf("folder %q has nonempty detail cells: %v", row[0], row)
						}
					}
					want := NodeSystemDatabases
					if row[0] == "Database Snapshots" {
						want = NodeDatabaseSnapshots
					}
					if result.objs[i].Type != want {
						t.Errorf("folder %q has type %v, want %v", row[0], result.objs[i].Type, want)
					}
				case "app_a":
					want := []string{"100 MB", "80 MB", "20 MB"}
					if !sized {
						want = []string{"N/A", "N/A", "N/A"}
					}
					if !slices.Equal(row[3:], want) {
						t.Errorf("app_a sizes = %v, want %v", row[3:], want)
					}
				case "app_b":
					if !slices.Equal(row[3:], []string{"N/A", "N/A", "N/A"}) {
						t.Errorf("app_b without a master_files row = %v, want N/A", row[3:])
					}
				}
			}
			if !slices.Equal(names, c.want) {
				t.Fatalf("Details rows = %v, want %v", names, c.want)
			}
			wantReads := 1
			// No database row: nothing to size, so no server-wide read.
			if !sized || len(c.dbs) == 0 {
				wantReads = 0
			}
			if got := len(inst.Reads("SUM(CASE WHEN mf.type = 1 THEN 0")); got != wantReads {
				t.Errorf("size reads = %d, want %d", got, wantReads)
			}
			if got := len(inst.Reads("FROM sys.database_files")); got != 0 {
				t.Errorf("per-database size reads = %d, want none", got)
			}
		})
	}
}

func TestFormatMB(t *testing.T) {
	cases := []struct {
		mb   float64
		want string
	}{
		{0, "0 MB"},
		{8, "8 MB"},
		{123456.7, "123,457 MB"},
		{100423.90234375, "100,424 MB"},
		{7.523437, "8 MB"},
		{0.4, "0 MB"},
	}
	for _, c := range cases {
		if got := formatMB(c.mb); got != c.want {
			t.Errorf("formatMB(%v) = %q, want %q", c.mb, got, c.want)
		}
	}
}

// The Disk Usage bar totals carried no unit (charts.FormatValue's bare
// "786", or "0.786"-style fractions); they are whole numbers with one now.
func TestFormatSizeShort(t *testing.T) {
	cases := []struct {
		mb   float64
		want string
	}{
		{0, "0 MB"},
		{786.4, "786 MB"},
		{9800, "9,800 MB"},
		{10*1024 - 1, "10,239 MB"},
		{10 * 1024, "10 GB"},
		{45.4 * 1024, "45 GB"},
		{10*1024*1024 - 1024, "10,239 GB"},
		{12 * 1024 * 1024, "12 TB"},
	}
	for _, c := range cases {
		if got := formatSizeShort(c.mb); got != c.want {
			t.Errorf("formatSizeShort(%v) = %q, want %q", c.mb, got, c.want)
		}
	}
}

// The Audits folder's Maximum file size spelled its MB with a bare FormatInt
// ("10240 MB") while every other size column used formatMB ("10,240 MB"). 0 is
// the catalog's UNLIMITED.
func TestAuditFileSizeTextUsesFormatMB(t *testing.T) {
	for _, c := range []struct {
		mb   int64
		want string
	}{
		{0, "Unlimited"},
		{10240, "10,240 MB"},
		{2, "2 MB"},
	} {
		if got := auditFileSizeText(c.mb); got != c.want {
			t.Errorf("auditFileSizeText(%d) = %q, want %q", c.mb, got, c.want)
		}
	}
}

// A retryable size failure (an exhausted deadlock retry, a deadline) keeps its
// rows on screen as N/A but must not be cached, or every revisit shows N/A
// until an explicit Refresh. A permanent failure and a healthy load stay warm.
func TestDatabasesDetailsRetryableSizeFailureIsNotCached(t *testing.T) {
	healthy := func() []fakeResponse {
		return []fakeResponse{
			databasesListResp(databaseRow(7, "app_a", 0), databaseRow(8, "app_b", 0)),
			databaseSizesResp(databaseSizeRow(7, 80, 20), databaseSizeRow(8, 80, 20)),
		}
	}
	for _, c := range []struct {
		name    string
		err     error
		refetch bool
	}{
		{"deadlock", mssql.Error{Number: 1205}, true},
		{"deadline", context.DeadlineExceeded, true},
		{"permanent", mssql.Error{Number: 229}, false},
		{"healthy", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			responses := healthy()
			if c.err != nil {
				failed := databaseSizesResp()
				failed.err = c.err
				responses = append([]fakeResponse{failed}, responses...)
			}
			sc, inst := newGConn(t, responses...)
			a := newTestApp()
			addTestConnOf(a, sc)
			pane := NewDetailBrowser("Details")
			a.detailBrowser = pane
			node := &explorerNode{label: "Databases", data: nodeData{Type: NodeDatabases, conn: sc}}
			other := &explorerNode{label: "Other", data: nodeData{Type: NodeColumn, Name: "Other", conn: sc}}
			show := func(n *explorerNode) {
				pane.ShowNodeDetails(a, n)
				drainUntil(t, a, func() bool { return pane.run.Idle() }, "Details to finish")
			}
			sizeOf := func(name string) []string {
				for _, row := range pane.base.rows {
					if row[0] == name {
						return row[3:]
					}
				}
				t.Fatalf("no %s row in %v", name, pane.base.rows)
				return nil
			}

			show(node)
			wantB := []string{"100 MB", "80 MB", "20 MB"}
			if c.err != nil {
				wantB = []string{"N/A", "N/A", "N/A"}
			}
			if got := sizeOf("app_b"); !slices.Equal(got, wantB) {
				t.Fatalf("first load app_b = %v, want %v", got, wantB)
			}
			if _, cached := pane.cache[node]; cached == c.refetch {
				t.Fatalf("cached = %v, want %v", cached, !c.refetch)
			}

			before := len(inst.Reads("SUM(CASE WHEN mf.type = 1 THEN 0"))
			inst.Rescript(healthy())
			show(other)
			show(node)
			reads := len(inst.Reads("SUM(CASE WHEN mf.type = 1 THEN 0")) - before
			if c.refetch {
				if reads == 0 {
					t.Fatal("revisit served the cached N/A instead of reading sizes again")
				}
				if got := sizeOf("app_b"); got[0] != "100 MB" {
					t.Fatalf("revisit app_b = %v, want recovered sizes", got)
				}
			} else if reads != 0 {
				t.Fatalf("revisit re-read sizes %d times, want a warm cache", reads)
			}
		})
	}
}

// DiskUsage reads the allocation of every object, the slowest read of a
// database's Details on a database with many tables and indexes. The folders
// and properties are shown before it answers; the sizes and the strip follow.
func TestDatabaseDetailsShowsPropertiesBeforeDiskUsage(t *testing.T) {
	const usageQuery = "a.unused_mb"
	usageGate := make(chan struct{})
	release := sync.OnceFunc(func() { close(usageGate) })
	defer release()
	sc, _ := newGConn(t,
		databasesListResp(databaseRow(7, "app_a", 0)),
		fakeResponse{match: usageQuery, cols: 7, block: usageGate, rows: [][]driver.Value{{
			float64(100), float64(20), float64(30), float64(5), float64(40), float64(20), float64(10),
		}}},
	)
	a := newTestApp()
	addTestConnOf(a, sc)
	pane := NewDetailBrowser("Details")
	a.detailBrowser = pane
	node := &explorerNode{label: "app_a", data: nodeData{Type: NodeDatabase, DBName: "app_a", Name: "app_a", conn: sc}}
	property := func(name string) string {
		for _, row := range pane.base.rows {
			if row[0] == name {
				return row[1]
			}
		}
		return ""
	}

	pane.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool { return property("Recovery Model") != "" }, "the properties before DiskUsage")
	if got := property("Size (MB)"); got != "…" {
		t.Fatalf("Size before DiskUsage = %q, want the placeholder", got)
	}
	if pane.run.Idle() || len(pane.charts) != 0 {
		t.Fatalf("partial Details finished the load or drew the strip: idle=%v charts=%d", pane.run.Idle(), len(pane.charts))
	}
	if _, cached := pane.cache[node]; cached {
		t.Fatal("the partial rows were cached")
	}

	release()
	drainUntil(t, a, func() bool { return pane.run.Idle() }, "Details to finish")
	if got := property("Size (MB)"); got != "120 MB" {
		t.Fatalf("Size after DiskUsage = %q, want 120 MB", got)
	}
	if got := property("Recovery Model"); got != "FULL" || len(pane.charts) != 2 {
		t.Fatalf("final Details: Recovery Model = %q, charts = %d", got, len(pane.charts))
	}
	if _, cached := pane.cache[node]; !cached {
		t.Fatal("the complete Details were not cached")
	}
}

// The single-database view is the same contract as the folder's: a retryable
// DiskUsage failure keeps the properties on screen with N/A sizes and no strip,
// but must not be cached, or every reselect shows N/A until an explicit
// Refresh. A permanent failure and a healthy load stay warm.
func TestDatabaseDetailsRetryableDiskUsageFailureIsNotCached(t *testing.T) {
	const usageQuery = "a.unused_mb"
	healthy := func() []fakeResponse {
		return []fakeResponse{
			databasesListResp(databaseRow(7, "app_a", 0)),
			{match: usageQuery, cols: 7, rows: [][]driver.Value{{
				float64(100), float64(20), float64(30), float64(5), float64(40), float64(20), float64(10),
			}}},
		}
	}
	for _, c := range []struct {
		name    string
		err     error
		refetch bool
	}{
		{"deadlock", mssql.Error{Number: 1205}, true},
		{"deadline", context.DeadlineExceeded, true},
		{"permanent", mssql.Error{Number: 229}, false},
		{"healthy", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			responses := healthy()
			if c.err != nil {
				responses = append([]fakeResponse{{match: usageQuery, err: c.err}}, responses...)
			}
			sc, inst := newGConn(t, responses...)
			a := newTestApp()
			addTestConnOf(a, sc)
			pane := NewDetailBrowser("Details")
			a.detailBrowser = pane
			node := &explorerNode{label: "app_a", data: nodeData{Type: NodeDatabase, DBName: "app_a", Name: "app_a", conn: sc}}
			other := &explorerNode{label: "Other", data: nodeData{Type: NodeColumn, Name: "Other", conn: sc}}
			show := func(n *explorerNode) {
				pane.ShowNodeDetails(a, n)
				drainUntil(t, a, func() bool { return pane.run.Idle() }, "Details to finish")
			}
			property := func(name string) string {
				for _, row := range pane.base.rows {
					if row[0] == name {
						return row[1]
					}
				}
				t.Fatalf("no %s row in %v", name, pane.base.rows)
				return ""
			}

			show(node)
			wantSize, wantCharts := "120 MB", 2
			if c.err != nil {
				wantSize, wantCharts = "N/A", 0
			}
			if got := property("Size (MB)"); got != wantSize {
				t.Fatalf("first load Size = %q, want %q", got, wantSize)
			}
			if got := property("Recovery Model"); got != "FULL" {
				t.Fatalf("first load lost the metadata: Recovery Model = %q", got)
			}
			if len(pane.charts) != wantCharts {
				t.Fatalf("first load charts = %d, want %d", len(pane.charts), wantCharts)
			}
			if _, cached := pane.cache[node]; cached == c.refetch {
				t.Fatalf("cached = %v, want %v", cached, !c.refetch)
			}

			before := len(inst.Reads(usageQuery))
			inst.Rescript(healthy())
			show(other)
			show(node)
			reads := len(inst.Reads(usageQuery)) - before
			if c.refetch {
				if reads == 0 {
					t.Fatal("revisit served the cached N/A instead of reading disk usage again")
				}
				if got := property("Size (MB)"); got != "120 MB" {
					t.Fatalf("revisit Size = %q, want recovered size", got)
				}
				if len(pane.charts) != 2 {
					t.Fatalf("revisit charts = %d, want the recovered strip", len(pane.charts))
				}
			} else if reads != 0 {
				t.Fatalf("revisit re-read disk usage %d times, want a warm cache", reads)
			}
		})
	}
}

// A database found RECOVERING (an AUTO_CLOSE one waking) is read again by
// itself, a bounded number of times.
func TestDatabaseDetailsReloadsARecoveringDatabase(t *testing.T) {
	delay := recoveringRetryDelay
	recoveringRetryDelay = time.Millisecond
	t.Cleanup(func() { recoveringRetryDelay = delay })
	recovering := databaseRow(7, "app_a", 0)
	recovering[2] = "RECOVERING" // state_desc
	for _, wakes := range []bool{true, false} {
		sc, inst := newGConn(t, databasesListResp(recovering))
		a := newTestApp()
		addTestConnOf(a, sc)
		pane := NewDetailBrowser("Details")
		a.detailBrowser = pane
		node := &explorerNode{label: "app_a", data: nodeData{Type: NodeDatabase, DBName: "app_a", Name: "app_a", conn: sc}}
		state := func() string {
			for _, row := range pane.base.rows {
				if row[0] == "State" || row[0] == "Status" {
					return row[1]
				}
			}
			return ""
		}
		pane.ShowNodeDetails(a, node)
		drainUntil(t, a, func() bool { return pane.run.Idle() }, "first load")
		if wakes {
			inst.Rescript([]fakeResponse{databasesListResp(databaseRow(7, "app_a", 0)),
				{match: "a.unused_mb", cols: 7, rows: [][]driver.Value{{
					float64(100), float64(20), float64(30), float64(5), float64(40), float64(20), float64(10),
				}}}})
			drainUntil(t, a, func() bool { return pane.run.Idle() && strings.EqualFold(state(), "ONLINE") }, "the reload")
			continue
		}
		// Reads, not tries: tries counts a retry when it is scheduled.
		reads := func() int { return len(inst.Reads("compatibility_level, collation_name")) }
		drainUntil(t, a, func() bool { return reads() == 1+recoveringRetries && pane.run.Idle() }, "the last retry")
		time.Sleep(20 * time.Millisecond)
		a.drainPending()
		if !pane.run.Idle() || reads() != 1+recoveringRetries {
			t.Fatalf("still retrying: reads = %d", reads())
		}
	}
}
