//go:build livedb

package tui

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
)

var liveIndexKeysProfile = flag.String("live-index-keys-profile", "", "saved profile for live Indexes and Keys Details")

var savedIndexKeysConfigHome = func() map[string]string {
	home := make(map[string]string, len(configHomeEnv))
	for _, key := range configHomeEnv {
		home[key] = os.Getenv(key)
	}
	return home
}()

func readLiveIndexKeysConfig() (*config.Config, error) {
	// TestMain gives tests an empty config home. Restore the original for this read only.
	for key, value := range savedIndexKeysConfigHome {
		prev := os.Getenv(key)
		defer os.Setenv(key, prev)
		if err := os.Setenv(key, value); err != nil {
			return nil, err
		}
	}
	return config.LoadReadOnly()
}

func TestLiveIndexAndKeyDetails(t *testing.T) {
	if *liveIndexKeysProfile == "" {
		t.Skip("no -live-index-keys-profile")
	}
	cfg, err := readLiveIndexKeysConfig()
	if err != nil {
		t.Fatal(err)
	}
	opts, err := cfg.ProfileByName(*liveIndexKeysProfile)
	if err != nil {
		t.Fatal(err)
	}
	opts.Database = "HealthClinic"
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	sc, err := db.Connect(ctx, opts, db.RoleExplorer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sc.Close)
	conn := sc.Server.DB()
	var database string
	if err := conn.QueryRowContext(ctx, "SELECT DB_NAME()").Scan(&database); err != nil || database != opts.Database {
		t.Fatalf("DB_NAME() = %q, %v; want %q", database, err, opts.Database)
	}

	name := "gs_index_keys_" + rand.Text()
	_, err = conn.ExecContext(ctx, `CREATE TABLE dbo.`+name+` (
		id int NOT NULL, code int NOT NULL, parent int NULL, [extra, value] int NULL,
		PRIMARY KEY (id), UNIQUE (code), FOREIGN KEY (parent) REFERENCES dbo.`+name+` (id))`)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := conn.ExecContext(ctx, "IF DB_NAME() <> 'HealthClinic' THROW 50000, 'Unexpected database', 1; DROP TABLE dbo."+name); err != nil {
			t.Error(err)
		}
		var removed bool
		err := conn.QueryRowContext(ctx, `SELECT CAST(CASE WHEN OBJECT_ID(@p1) IS NULL THEN 1 ELSE 0 END AS bit)`, "dbo."+name).Scan(&removed)
		if err != nil || !removed {
			t.Errorf("cleanup: removed = %t, err = %v", removed, err)
		}
	})
	_, err = conn.ExecContext(ctx, `CREATE UNIQUE INDEX IX_extra ON dbo.`+name+` (parent) INCLUDE ([extra, value]) WHERE parent IS NOT NULL`)
	if err != nil {
		t.Fatal(err)
	}

	fetch := func(database, table string, typ NodeType) ([][]string, []nodeData) {
		t.Helper()
		node := &explorerNode{data: nodeData{Type: typ, DBName: database, Schema: "dbo", Name: table, conn: sc}}
		var objects []nodeData
		start := time.Now()
		_, rows, err := fetchNodeDetails(ctx, sc, node, &objects)
		if err != nil || len(rows) != len(objects) {
			t.Fatalf("details %v: %d rows, %d row objects, err = %v", typ, len(rows), len(objects), err)
		}
		t.Logf("%s.%s %v: %d rows in %v", database, table, typ, len(rows), time.Since(start))
		return rows, objects
	}
	rows, _ := fetch(database, name, NodeIndexes)
	if len(rows) != 3 || !slices.ContainsFunc(rows, func(row []string) bool {
		return row[0] == "IX_extra" && row[2] == "True" && row[4] == "parent" && row[5] == "extra, value" && row[6] != ""
	}) {
		t.Fatalf("indexes = %v", rows)
	}
	rows, objects := fetch(database, name, NodeKeys)
	if len(rows) != 3 || rows[0][1] != "Primary Key" || rows[0][3] != "id" || !objects[0].IsPrimaryKey ||
		rows[1][1] != "Unique" || rows[1][3] != "code" ||
		rows[2][1] != "Foreign Key" || rows[2][3] != "parent" || rows[2][4] != "dbo."+name || objects[2].Type != NodeForeignKey {
		t.Fatalf("keys = %v", rows)
	}
	heap := name + "_heap"
	if _, err := conn.ExecContext(ctx, "CREATE TABLE dbo."+heap+" (id int NULL)"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := conn.ExecContext(ctx, "IF DB_NAME() <> 'HealthClinic' THROW 50000, 'Unexpected database', 1; DROP TABLE dbo."+heap); err != nil {
			t.Error(err)
		}
	})
	if rows, _ := fetch(database, heap, NodeIndexes); len(rows) != 0 {
		t.Fatalf("heap indexes = %v", rows)
	}
	if rows, _ := fetch(database, heap, NodeKeys); len(rows) != 0 {
		t.Fatalf("heap keys = %v", rows)
	}
	for _, typ := range []NodeType{NodeIndexes, NodeKeys} {
		node := &explorerNode{data: nodeData{Type: typ, DBName: database, Schema: "dbo", Name: name + "_missing", conn: sc}}
		var objects []nodeData
		if _, _, err := fetchNodeDetails(ctx, sc, node, &objects); !errors.Is(err, gosmo.ErrNotFound) {
			t.Errorf("missing table %v: err = %v, want ErrNotFound", typ, err)
		}
	}
}
