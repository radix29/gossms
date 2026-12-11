package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"

	mssql "github.com/microsoft/go-mssqldb"
	"github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
)

func TestDatabasesDetailsKeepsFoldersAndBackfillsOnlyUserDatabases(t *testing.T) {
	for _, c := range []struct {
		name   string
		azure  bool
		filter bool
		dbs    [][]driver.Value
		want   []string
	}{
		{"filtered", false, true, [][]driver.Value{
			databaseRow(1, "master", 0), databaseRow(7, "app_a", 0),
			databaseRow(8, "app_b", 0), databaseRow(9, "app_snapshot", 7),
		}, []string{"System Databases", "Database Snapshots", "app_a", "app_b"}},
		{"no_system", false, false, [][]driver.Value{databaseRow(7, "app_a", 0)},
			[]string{"Database Snapshots", "app_a"}},
		{"azure", true, false, [][]driver.Value{databaseRow(1, "master", 0), databaseRow(7, "app_a", 0)},
			[]string{"System Databases", "app_a"}},
		{"empty", false, false, nil, []string{"Database Snapshots"}},
		{"azure_no_system", true, false, [][]driver.Value{databaseRow(7, "app_a", 0)}, []string{"app_a"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			responses := []fakeResponse{
				databasesListResp(c.dbs...),
				{match: "FROM sys.database_files", db: "app_a", cols: 5,
					rows: [][]driver.Value{{float64(100), float64(80), float64(20), float64(5), float64(2)}}},
				{match: "FROM sys.database_files", db: "app_b", err: errors.New("size unavailable")},
			}
			var sc *dbconn.ServerConn
			var inst *gFake
			if c.azure {
				sc, inst = newGConnOnAzure(t, int(gosmo.EngineAzureSQLDatabase), responses...)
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
			userCount := 0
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
					userCount++
					if !slices.Equal(row[3:], []string{"100 MB", "80 MB", "20 MB", "5 MB", "2 MB"}) {
						t.Errorf("successful size backfill landed on wrong row: %v", row)
					}
				case "app_b":
					userCount++
					if !slices.Equal(row[3:], []string{"N/A", "N/A", "N/A", "N/A", "N/A"}) {
						t.Errorf("failed size backfill landed on wrong row: %v", row)
					}
				}
			}
			if !slices.Equal(names, c.want) {
				t.Fatalf("Details rows = %v, want %v", names, c.want)
			}
			sizeReads := 0
			for _, q := range inst.Queries() {
				if strings.Contains(q.Text, "FROM sys.database_files") {
					sizeReads++
				}
			}
			if sizeReads != userCount {
				t.Errorf("size reads = %d, want %d user databases only", sizeReads, userCount)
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
// ("10240 MB") while every other size column used formatMB ("10,240 MB") —
// review 2026-11-12 S2. 0 is the catalog's UNLIMITED.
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
			{match: "FROM sys.database_files", cols: 5,
				rows: [][]driver.Value{{float64(100), float64(80), float64(20), float64(5), float64(2)}}},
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
				responses = append([]fakeResponse{{match: "FROM sys.database_files", db: "app_b", err: c.err}}, responses...)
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
			wantB := []string{"100 MB", "80 MB", "20 MB", "5 MB", "2 MB"}
			if c.err != nil {
				wantB = []string{"N/A", "N/A", "N/A", "N/A", "N/A"}
			}
			if got := sizeOf("app_b"); !slices.Equal(got, wantB) {
				t.Fatalf("first load app_b = %v, want %v", got, wantB)
			}
			if got := sizeOf("app_a"); got[0] != "100 MB" {
				t.Fatalf("first load lost the healthy row: %v", got)
			}
			if _, cached := pane.cache[node]; cached == c.refetch {
				t.Fatalf("cached = %v, want %v", cached, !c.refetch)
			}

			before := len(inst.Reads("FROM sys.database_files"))
			inst.Rescript(healthy())
			show(other)
			show(node)
			reads := len(inst.Reads("FROM sys.database_files")) - before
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
