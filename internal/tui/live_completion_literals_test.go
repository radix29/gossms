//go:build livedb

package tui

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/radix29/gossms/internal/db"
)

var (
	liveDataSourceProfile = flag.String("live-data-source-profile", "", "saved profile for the live DATA_SOURCE completion test")
	liveDataSourceDB      = flag.String("live-data-source-db", "HealthClinic", "database it creates its data source in")
)

// DATA_SOURCE = '|' of OPENROWSET(BULK …) and BULK INSERT lists a data
// source created for the run, and the statement it commits parses. Creates
// and drops gossms_live_ds_<ts> in -live-data-source-db.
//
//	go test -tags livedb ./internal/tui -run TestLiveDataSourceLiteral -v -live-data-source-profile SqlServer
func TestLiveDataSourceLiteral(t *testing.T) {
	if *liveDataSourceProfile == "" {
		t.Skip("no -live-data-source-profile")
	}
	cfg, err := readLiveIndexKeysConfig()
	if err != nil {
		t.Fatal(err)
	}
	opts, err := cfg.ProfileByName(*liveDataSourceProfile)
	if err != nil {
		t.Fatal(err)
	}
	opts.Database = *liveDataSourceDB
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	sc, err := db.Connect(ctx, opts, db.RoleExplorer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sc.Close)
	pool := sc.Server.DB()
	var current string
	if err := pool.QueryRowContext(ctx, "SELECT DB_NAME()").Scan(&current); err != nil || current != opts.Database {
		t.Fatalf("connected to %q (%v), want %q", current, err, opts.Database)
	}
	name := fmt.Sprintf("gossms_live_ds_%d", time.Now().UnixNano())
	with := "TYPE = BLOB_STORAGE, LOCATION = 'https://gossmslive.blob.core.windows.net/c'"
	if sc.IsFabricDW() {
		with = "LOCATION = 'https://gossmslive.blob.core.windows.net/c'"
	}
	if _, err := pool.ExecContext(ctx, "CREATE EXTERNAL DATA SOURCE "+name+" WITH ("+with+")"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		var n int
		if _, err := pool.ExecContext(ctx, "DROP EXTERNAL DATA SOURCE "+name); err != nil {
			t.Error(err)
		} else if err := pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM sys.external_data_sources WHERE name = @p1", name).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s left behind (%d, %v)", name, n, err)
		}
	})
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.conn, qp.database = addTestConnOf(a, sc), opts.Database
	key := completionInventoryKey(sc.Opts, opts.Database)
	// Fabric infers FORMAT from .csv, and refuses SINGLE_CLOB beside it (5338).
	openrowsetTail := "', SINGLE_CLOB) AS r"
	if sc.IsFabricDW() {
		openrowsetTail = "') AS r"
	}
	for _, sql := range [][2]string{
		{"SELECT * FROM OPENROWSET(BULK 'x.csv', DATA_SOURCE = '", openrowsetTail},
		{"BULK INSERT dbo.gossms_none FROM 'x.csv' WITH (DATA_SOURCE = '", "')"},
	} {
		head, tail := sql[0], sql[1]
		lines, row, col := linesAndCursor(t, head+"gossms_live_ds|"+tail)
		qp.sqlCompletionCandidates(completionReq(lines, row, col))
		drainUntil(t, a, func() bool { inv := a.completion.inventories[key]; return inv != nil && !inv.loading }, "the catalog")
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		i := slices.IndexFunc(labels(items), func(l string) bool { return l == name })
		if i < 0 {
			t.Fatalf("%s not among %v", name, labels(items))
		}
		text := head + items[i].Text + tail
		if err := parseOnly(ctx, pool, text); err != nil {
			t.Errorf("%s: %v", text, err)
		}
		t.Logf("%d data sources; parsed %s", len(items), text)
	}
}

// Add External Data Source creates gossms_live_eds_<ts> at a typed URL in
// -live-data-source-db, bound to a credential it lists when the database has
// a master key to create one under, and drops what it made.
//
//	go test -tags livedb ./internal/tui -run TestLiveAddExternalDataSource -v -live-data-source-profile SqlServer
func TestLiveAddExternalDataSource(t *testing.T) {
	ctx, sc, pool := liveDataSourceConn(t)
	var masterKey int
	if !sc.IsFabricDW() {
		if err := pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM sys.symmetric_keys WHERE name = '##MS_DatabaseMasterKey##'").Scan(&masterKey); err != nil {
			t.Fatal(err)
		}
	}
	stamp := time.Now().UnixNano()
	name, cred := fmt.Sprintf("gossms_live_eds_%d", stamp), ""
	if masterKey > 0 {
		cred = fmt.Sprintf("gossms_live_cred_%d", stamp)
		if _, err := pool.ExecContext(ctx, "CREATE DATABASE SCOPED CREDENTIAL "+cred+" WITH IDENTITY = 'SHARED ACCESS SIGNATURE', SECRET = 'x'"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { liveDrop(t, pool, "DATABASE SCOPED CREDENTIAL", "database_scoped_credentials", cred) })
	} else {
		t.Log("no master key (or Fabric DW): creating without a credential")
	}
	a := newTestApp()
	addTestConnOf(a, sc)
	a.showAddExternalDataSourceDialog(sc, &explorerNode{label: "External Data Sources",
		data: nodeData{Type: NodeExternalDataSources, DBName: *liveDataSourceDB, conn: sc}})
	d := a.addExternalDataSourceDialog()
	d.fName.SetValue(name)
	d.fLocation.SetValue("https://gossmslive.blob.core.windows.net/c")
	if !sc.IsFabricDW() {
		drainUntil(t, a, d.ddCredential.Enabled, "the credentials")
		if cred != "" {
			i := slices.Index(d.ddCredential.Items(), cred)
			if i < 0 {
				t.Fatalf("%s not among %v (%s)", cred, d.ddCredential.Items(), d.status.Text())
			}
			d.ddCredential.SetSelected(i)
		}
	}
	t.Cleanup(func() { liveDrop(t, pool, "EXTERNAL DATA SOURCE", "external_data_sources", name) })
	d.accept()
	drainUntil(t, a, func() bool { return !d.creating }, "the CREATE")
	if d.Visible() {
		t.Fatalf("not created: %s", d.status.Text())
	}
	var location, bound string
	q := `SELECT s.location, '' FROM sys.external_data_sources s WHERE s.name = @p1`
	if !sc.IsFabricDW() {
		q = `SELECT s.location, ISNULL(c.name, '') FROM sys.external_data_sources s
		LEFT JOIN sys.database_scoped_credentials c ON c.credential_id = s.credential_id WHERE s.name = @p1`
	}
	if err := pool.QueryRowContext(ctx, q, name).Scan(&location, &bound); err != nil {
		t.Fatal(err)
	}
	if bound != cred || location != "https://gossmslive.blob.core.windows.net/c" {
		t.Errorf("at %q with credential %q, want credential %q", location, bound, cred)
	}
	t.Logf("created %s at %s, credential %q", name, location, bound)
}

// Add Lakehouse lists the workspace's Lakehouses and creates
// gossms_live_lh_<ts> at the first one's OneLake root in -live-data-source-db
// on Fabric DW, then drops it.
//
//	go test -tags livedb ./internal/tui -run TestLiveAddLakehouse -v -live-data-source-profile Daily -live-data-source-db OpenRowsetLakehouse
func TestLiveAddLakehouse(t *testing.T) {
	ctx, sc, pool := liveDataSourceConn(t)
	if !sc.IsFabricDW() {
		t.Skip("Add Lakehouse is Fabric DW only")
	}
	a := newTestApp()
	addTestConnOf(a, sc)
	node := &explorerNode{label: "External Data Sources", data: nodeData{Type: NodeExternalDataSources, DBName: *liveDataSourceDB, conn: sc}}
	a.showAddLakehouseDialog(sc, node)
	d := a.addLakehouseDialog()
	drainUntil(t, a, func() bool { return d.ddLakehouse.Enabled() || d.status.Text() != "" }, "the Lakehouse list")
	if len(d.lakehouses) == 0 {
		t.Fatalf("no Lakehouse listed: %s", d.status.Text())
	}
	lh := d.lakehouses[0]
	if d.fName.Value() != lh.Name {
		t.Errorf("Name %q, want the picked Lakehouse %q", d.fName.Value(), lh.Name)
	}
	name := fmt.Sprintf("gossms_live_lh_%d", time.Now().UnixNano())
	d.fName.SetValue(name)
	t.Cleanup(func() { liveDrop(t, pool, "EXTERNAL DATA SOURCE", "external_data_sources", name) })
	d.accept()
	drainUntil(t, a, func() bool { return !d.creating }, "the CREATE")
	if d.Visible() {
		t.Fatalf("not created: %s", d.status.Text())
	}
	var location string
	if err := pool.QueryRowContext(ctx, "SELECT location FROM sys.external_data_sources WHERE name = @p1", name).Scan(&location); err != nil {
		t.Fatal(err)
	}
	if location != lh.Root {
		t.Errorf("at %q, want %s's root %q", location, lh.Name, lh.Root)
	}
	t.Logf("%d Lakehouses; created %s at %s (%s)", len(d.lakehouses), name, location, lh.Name)
}

// liveDataSourceConn connects -live-data-source-profile to
// -live-data-source-db, verifying DB_NAME() before anything is written.
func liveDataSourceConn(t *testing.T) (context.Context, *db.ServerConn, *sql.DB) {
	t.Helper()
	if *liveDataSourceProfile == "" {
		t.Skip("no -live-data-source-profile")
	}
	cfg, err := readLiveIndexKeysConfig()
	if err != nil {
		t.Fatal(err)
	}
	opts, err := cfg.ProfileByName(*liveDataSourceProfile)
	if err != nil {
		t.Fatal(err)
	}
	opts.Database = *liveDataSourceDB
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	t.Cleanup(cancel)
	sc, err := db.Connect(ctx, opts, db.RoleExplorer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sc.Close)
	pool := sc.Server.DB()
	var current string
	if err := pool.QueryRowContext(ctx, "SELECT DB_NAME()").Scan(&current); err != nil || current != opts.Database {
		t.Fatalf("connected to %q (%v), want %q", current, err, opts.Database)
	}
	return ctx, sc, pool
}

// liveDrop drops the run's object n, if it is there, and checks sys.<view> has
// it no more — registered before the CREATE, so one that committed while
// the test failed is still dropped.
func liveDrop(t *testing.T, pool *sql.DB, kind, view, n string) {
	ctx, count := context.Background(), "SELECT COUNT(*) FROM sys."+view+" WHERE name = @p1"
	var left int
	if err := pool.QueryRowContext(ctx, count, n).Scan(&left); err != nil {
		t.Error(err)
		return
	}
	if left == 0 {
		return
	}
	if _, err := pool.ExecContext(ctx, "DROP "+kind+" "+n); err != nil {
		t.Error(err)
	} else if err := pool.QueryRowContext(ctx, count, n).Scan(&left); err != nil || left != 0 {
		t.Errorf("%s left behind (%d, %v)", n, left, err)
	}
}
