//go:build livedb

package tui

import (
	"context"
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
	for _, sql := range [][2]string{
		{"SELECT * FROM OPENROWSET(BULK 'x.csv', DATA_SOURCE = '", "', SINGLE_CLOB) AS r"},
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
