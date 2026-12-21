//go:build livedb

package db

import (
	"context"
	"fmt"
	"testing"
	"time"

	gosmo "github.com/radix29/gosmo"
)

func TestLiveTableSpaceAllocationContainers(t *testing.T) {
	opts := liveConnectOpts(t)
	if opts.Database == "" {
		t.Fatal("select an explicit -live-database for the throwaway tables")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	sc, err := Connect(ctx, opts, RoleQuery)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sc.Close() })
	conn, err := sc.Server.DB().Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	var database string
	if err := conn.QueryRowContext(ctx, "SELECT DB_NAME()").Scan(&database); err != nil {
		t.Fatal(err)
	}
	if database != opts.Database {
		t.Fatalf("connected to %q, requested %q", database, opts.Database)
	}
	db, err := sc.Server.DatabaseByName(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"rowstore", "delta", "compressed_and_delta"} {
		t.Run(kind, func(t *testing.T) {
			name := fmt.Sprintf("gossms_alloc_%s_%d", kind, time.Now().UnixNano())
			qualified := gosmo.QualifiedName("dbo", name)
			exec := func(sql string) {
				t.Helper()
				if _, err := conn.ExecContext(ctx, sql); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "rowstore" {
				exec("CREATE TABLE " + qualified + " (id int NOT NULL, k int NOT NULL, v1 varchar(6000), v2 varchar(6000), doc varchar(max), PRIMARY KEY CLUSTERED (id))")
			} else {
				exec("CREATE TABLE " + qualified + " (id int NOT NULL, k int NOT NULL)")
			}
			t.Cleanup(func() {
				cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
				defer stop()
				if _, err := conn.ExecContext(cleanup, "DROP TABLE "+qualified); err != nil {
					t.Errorf("drop owned fixture %s: %v", name, err)
				}
				var exists int
				if err := conn.QueryRowContext(cleanup, "SELECT COUNT(*) FROM sys.tables WHERE object_id = OBJECT_ID(@p1)", qualified).
					Scan(&exists); err != nil || exists != 0 {
					t.Errorf("fixture cleanup: exists=%d error=%v", exists, err)
				}
			})
			var deltaReserved, deltaUsed int64
			if kind == "rowstore" {
				exec("INSERT " + qualified + " SELECT TOP (256) ROW_NUMBER() OVER (ORDER BY object_id), object_id, REPLICATE('a', 5000), REPLICATE('b', 5000), REPLICATE(CAST('c' AS varchar(max)), 12000) FROM sys.all_objects")
				exec("CREATE INDEX ix_k ON " + qualified + " (k)")
				exec("ALTER INDEX ALL ON " + qualified + " REBUILD")
			} else {
				exec("CREATE CLUSTERED COLUMNSTORE INDEX cci ON " + qualified)
				exec("INSERT " + qualified + " SELECT TOP (512) object_id, object_id FROM sys.all_objects")
				if kind == "compressed_and_delta" {
					exec("ALTER INDEX cci ON " + qualified + " REBUILD")
					exec("INSERT " + qualified + " SELECT TOP (256) object_id, object_id FROM sys.all_objects")
				}
				var deltaUnits int
				if err := conn.QueryRowContext(ctx, `
SELECT COUNT(*) FROM sys.column_store_row_groups rg
JOIN sys.allocation_units a ON a.container_id = rg.delta_store_hobt_id AND a.type IN (1,3)
JOIN sys.partitions p ON p.object_id = rg.object_id AND p.index_id = rg.index_id
    AND p.partition_number = rg.partition_number
WHERE rg.object_id = OBJECT_ID(@p1) AND a.used_pages > 0
    AND rg.delta_store_hobt_id <> p.partition_id`, qualified).Scan(&deltaUnits); err != nil {
					t.Fatal(err)
				}
				if deltaUnits == 0 {
					t.Fatal("fixture has no populated distinct-ID delta-store allocation")
				}
				// gosmo does not count delta-store pages (gosmo OPEN-THREADS.md
				// § Columnstore delta stores): the expected figures are the DMV's
				// without them.
				if err := conn.QueryRowContext(ctx, `
SELECT ISNULL(SUM(a.total_pages), 0)*8, ISNULL(SUM(a.used_pages), 0)*8
FROM (SELECT DISTINCT delta_store_hobt_id FROM sys.column_store_row_groups
      WHERE object_id = OBJECT_ID(@p1) AND delta_store_hobt_id IS NOT NULL) rg
JOIN sys.allocation_units a ON a.container_id = rg.delta_store_hobt_id AND a.type IN (1,3)`, qualified).
					Scan(&deltaReserved, &deltaUsed); err != nil {
					t.Fatal(err)
				}
			}
			table, err := db.TableByName(ctx, "dbo", name)
			if err != nil {
				t.Fatal(err)
			}
			// The partition DMV independently resolves the allocation containers.
			var reserved, used, lob, overflow int64
			if err := conn.QueryRowContext(ctx, `
SELECT SUM(reserved_page_count)*8, SUM(used_page_count)*8,
    SUM(lob_used_page_count)*8, SUM(row_overflow_used_page_count)*8
FROM sys.dm_db_partition_stats WHERE object_id = @p1`, table.ObjectID).
				Scan(&reserved, &used, &lob, &overflow); err != nil {
				t.Fatal(err)
			}
			if reserved <= 0 || used <= 0 || (kind == "rowstore" && (lob == 0 || overflow == 0)) ||
				(kind == "compressed_and_delta" && lob == 0) {
				t.Fatalf("fixture lacks allocated storage: reserved=%d used=%d lob=%d overflow=%d", reserved, used, lob, overflow)
			}
			dmvReserved, dmvUsed := reserved, used
			reserved, used = reserved-deltaReserved, used-deltaUsed
			one, err := table.SpaceUsed(ctx)
			if err != nil {
				t.Fatal(err)
			}
			all, err := db.TableSpaceUsedAll(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for label, info := range map[string]*gosmo.TableSpaceInfo{"one": one, "all": all[table.ObjectID]} {
				if info == nil || info.ReservedKB != reserved || info.UnusedKB != reserved-used ||
					info.LOBKB != lob || info.DataKB+info.IndexKB+info.LOBKB != used {
					t.Errorf("%s: %+v, DMV reserved=%d used=%d lob=%d", label, info, reserved, used, lob)
				}
			}
			sizes, err := db.TableSizes(ctx)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, size := range sizes {
				if size.ObjectID == table.ObjectID {
					found = true
					if size.ReservedKB != reserved || size.UnusedKB != reserved-used {
						t.Errorf("TableSizes: %+v, DMV reserved=%d used=%d", size, reserved, used)
					}
				}
			}
			if !found {
				t.Fatal("TableSizes omitted the fixture")
			}
			index := "cci"
			if kind == "rowstore" {
				index = "ix_k"
			}
			storage, err := table.IndexRef(index).StorageInfo(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var indexReserved, indexUsed int64
			if err := conn.QueryRowContext(ctx, `
SELECT SUM(p.reserved_page_count)*8, SUM(p.used_page_count)*8
FROM sys.dm_db_partition_stats p
JOIN sys.indexes i ON i.object_id = p.object_id AND i.index_id = p.index_id
WHERE p.object_id = @p1 AND i.name = @p2`, table.ObjectID, index).
				Scan(&indexReserved, &indexUsed); err != nil {
				t.Fatal(err)
			}
			indexReserved, indexUsed = indexReserved-deltaReserved, indexUsed-deltaUsed
			var allocationUsed int64
			for _, unit := range storage.Allocations {
				allocationUsed += unit.UsedKB
			}
			if storage.ReservedKB != indexReserved || storage.UsedKB != indexUsed || allocationUsed != indexUsed {
				t.Errorf("Index.StorageInfo: %+v allocationUsed=%d, DMV reserved=%d used=%d",
					storage, allocationUsed, indexReserved, indexUsed)
			}
			t.Logf("%s: DMV reserved=%d used=%d, delta store reserved=%d used=%d, lob=%d overflow=%d KB",
				kind, dmvReserved, dmvUsed, deltaReserved, deltaUsed, lob, overflow)
		})
	}
}
