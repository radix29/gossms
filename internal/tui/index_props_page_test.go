package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/radix29/tuikit/propsheet"
)

// Index Properties' two write pages are the ones whose apply reissues the
// index rather than altering it. The Options page's three-way branch decides
// between an ALTER INDEX SET, the same SET without IGNORE_DUP_KEY (which SQL
// Server rejects outright on a constraint-backing index), and a full REBUILD —
// and a rebuild of a large index is an outage, not a setting. The Included
// Columns page has no ALTER at all: every apply is a CREATE INDEX ... WITH
// (DROP_EXISTING = ON) rebuilt from the index's own key columns, so a page
// that hands gosmo the wrong INCLUDE list replaces the index with a different
// one under the same name.
//
// Every fixture here is deliberately not the first row of its list, and the
// index is not the table's only index: a page that ignored what it was pointed
// at would pass on a one-row fake.

const (
	idxTableObjectID = int64(42)
	idxDatabase      = "appdb"
	idxSchema        = "sales"
	idxTable         = "Orders"
)

// idxTableResp answers Database.TableByName for sales.Orders.
func idxTableResp() fakeResponse {
	return fakeResponse{match: "FROM   sys.tables t", db: idxDatabase, cols: 12, rows: [][]driver.Value{
		{idxTableObjectID, idxSchema, idxTable, time.Time{}, time.Time{}, false, false,
			false, false, false, false, false},
	}}
}

// idxListResp answers Table.indexList with one index. The scan order is
// sys.indexes' own; see gosmo's table.go.
func idxListResp(name string, indexID int64, opts indexFixture) fakeResponse {
	return fakeResponse{match: "FROM   sys.indexes i", db: idxDatabase, cols: 39, rows: [][]driver.Value{{
		name, indexID, opts.typeDesc,
		opts.unique, opts.primaryKey, opts.uniqueConstraint, false, opts.hypothetical,
		opts.fillFactor, opts.filter,
		opts.padded, opts.ignoreDupKey, opts.rowLocks, opts.pageLocks,
		// Per-partition compression, a FOR JSON list; one partition here.
		`[{"n":1,"c":"` + opts.compression + `"}]`,
		"PRIMARY", int64(0), true, "",
		opts.noRecompute, opts.statsIncremental, false,
		int64(0), int64(0),
		// The XML and selective XML forms and spatial tessellation
		// columns, all zero.
		false, "", "", false, "", "", nil, nil, nil, nil, "", "", "", "", int64(0),
	}}}
}

// indexFixture is the index state a test starts from, so each one says which
// property it is about rather than restating twenty columns.
type indexFixture struct {
	typeDesc         string
	unique           bool
	primaryKey       bool
	uniqueConstraint bool
	fillFactor       int64
	filter           string
	padded           bool
	ignoreDupKey     bool
	rowLocks         bool
	pageLocks        bool
	compression      string
	noRecompute      bool
	statsIncremental bool
	hypothetical     bool
}

func plainIndex() indexFixture {
	return indexFixture{typeDesc: "NONCLUSTERED", fillFactor: 80, rowLocks: true, pageLocks: true, compression: "NONE"}
}

// idxColumnsResp answers Table.indexColumns: index_id, column name,
// descending, included, columnstore order ordinal. Each row is given as the
// first four; the ordinal is appended as 0.
//
// Matched on its ORDER BY rather than on its FROM: the table's own column
// query joins sys.index_columns too (aliased ic2, to find the primary key),
// so "sys.index_columns ic" is a substring of both and this four-column answer
// was served to a scan wanting seventeen.
func idxColumnsResp(rows ...[]driver.Value) fakeResponse {
	for i, r := range rows {
		rows[i] = append(r, int64(0))
	}
	return fakeResponse{match: "ic.key_ordinal", db: idxDatabase, cols: 5, rows: rows}
}

func TestIndexReadOnlyPagesDescribeSelectedTableOrView(t *testing.T) {
	for _, onView := range []bool{false, true} {
		t.Run(map[bool]string{false: "table", true: "view"}[onView], func(t *testing.T) {
			object, kind := idxTable, "Table"
			opts := plainIndex()
			opts.unique, opts.hypothetical = true, true
			opts.filter = "[CustomerID] IS NOT NULL"
			indexes := idxListResp("IX_Selected", 3, opts)
			indexes.arg = "IX_Selected"
			columnRows := [][]driver.Value{
				{int64(3), "CustomerID", false, false},
				{int64(3), "OrderDate", true, false},
			}
			responses := []fakeResponse{dbByNameResp(idxDatabase, 5), idxTableResp()}
			included := "Notes"
			if onView {
				object, kind, included = idxView, "View", "(none)"
				opts.filter = ""
				indexes = idxListResp("IX_Selected", 3, opts)
				indexes.arg = "IX_Selected"
				responses = []fakeResponse{dbByNameResp(idxDatabase, 5),
					{match: "FROM   sys.tables t", db: idxDatabase, arg: idxView, cols: 12}, idxViewResp()}
			} else {
				columnRows = append(columnRows, []driver.Value{int64(3), "Notes", false, true})
			}
			sc, inst := newGConn(t, append(responses, indexes, idxColumnsResp(columnRows...))...)
			form, apply, err := pageIndexGeneral(sc, idxDatabase, idxSchema, object, "IX_Selected").load(t.Context())
			if err != nil || apply != nil {
				t.Fatalf("General page must load read-only: %v", err)
			}
			for label, want := range map[string]string{
				"Index name": "IX_Selected", "Index type": "Nonclustered", "Unique": "True",
				"Hypothetical": "True", "Schema": idxSchema, "Object": object, "Object type": kind, "Columns": included,
			} {
				if got := staticValue(t, form, label); got != want {
					t.Fatalf("%s = %q, want %q", label, got, want)
				}
			}
			if !slices.EqualFunc(gridRowsOf(t, form), [][]string{
				{"1", "CustomerID", "Ascending"}, {"2", "OrderDate", "Descending"},
			}, slices.Equal) {
				t.Fatal("General page mixed other index columns, key order or included columns")
			}
			dialog, _ := newFakeDialog(t)
			filter, apply, err := pageIndexFilter(dialog, sc, idxDatabase, idxSchema, object, "IX_Selected").load(t.Context())
			if err != nil || apply != nil {
				t.Fatalf("Filter page must load read-only: %v", err)
			}
			expression, filtered := opts.filter, "True"
			if onView {
				expression, filtered = "(none)", "False"
			}
			if staticValue(t, filter, "Expression") != expression || staticValue(t, filter, "Filtered") != filtered ||
				len(inst.StatementsIn(idxDatabase)) != 0 {
				t.Fatal("Filter page hid its predicate, invented a View filter or issued writes")
			}
		})
	}
}

func TestIndexStoragePageShowsReportedAllocation(t *testing.T) {
	for _, scenario := range []string{"filegroup", "partitioned", "denied"} {
		t.Run(scenario, func(t *testing.T) {
			space, typ, function, column := "FG_Archive", "FG", "", ""
			allocations := [][]driver.Value{{"IN_ROW_DATA", int64(512), int64(4096)}, {"LOB_DATA", int64(128), int64(1024)}}
			if scenario == "partitioned" {
				space, typ, function, column = "psPlaced", "PS", "pfPlaced", "PlacedAt"
				allocations = nil
			}
			storage := fakeResponse{match: "GROUP  BY ds.name", db: idxDatabase, arg: "IX_Selected", cols: 7,
				rows: [][]driver.Value{{space, typ, function, column, int64(365), int64(4096), int64(8192)}}}
			if scenario == "denied" {
				storage.err = errors.New("storage metadata denied")
			}
			sc, inst := newGConn(t, dbByNameResp(idxDatabase, 5), idxTableResp(), storage,
				fakeResponse{match: "avg_record_size_in_bytes", db: idxDatabase, cols: 1, rows: [][]driver.Value{{float64(128.5)}}},
				fakeResponse{match: "a.type_desc", db: idxDatabase, cols: 3, rows: allocations},
				idxListResp("IX_Selected", 3, plainIndex()),
				idxColumnsResp([]driver.Value{int64(3), "CustomerID", false, false}))
			name := "IX_Selected"
			form, apply, err := pageIndexStorage(sc, idxDatabase, idxSchema, idxTable, &name).load(t.Context())
			if scenario == "denied" {
				if err == nil || !strings.Contains(err.Error(), "storage metadata denied") || form != nil || apply != nil {
					t.Fatal("Storage page hid a metadata error or returned actionable content")
				}
				return
			}
			if err != nil || apply != nil {
				t.Fatalf("Storage page must load read-only: %v; queries=%v", err, inst.Reads("sys.allocation_units"))
			}
			group, scheme, partitionColumn := "FG_Archive", "<none>", "<not set>"
			if scenario == "partitioned" {
				group, scheme, partitionColumn = "<none>", "psPlaced", "PlacedAt"
			}
			for label, want := range map[string]string{
				"Filegroup": group, "Partition scheme": scheme, "Partition column": partitionColumn,
				"Used space (MB)": "4", "Reserved space (MB)": "8", "Row count": "365", "Average record size": "128.5 bytes",
			} {
				if got := staticValue(t, form, label); got != want {
					t.Fatalf("%s = %q, want %q", label, got, want)
				}
			}
			want := [][]string{{"IN_ROW_DATA", "512", "4"}, {"LOB_DATA", "128", "1"}}
			if scenario == "partitioned" {
				want = nil
			}
			if !slices.EqualFunc(gridRowsOf(t, form), want, slices.Equal) {
				t.Fatal("allocation rows or KB-to-MB conversion do not match server metadata")
			}
		})
	}
}

// loadIndexOptions loads the Options page for index IX_Orders_CustomerID over
// the given index state.
func loadIndexOptions(t *testing.T, opts indexFixture) (*gFake, propApply, *propsheet.Form) {
	t.Helper()
	sc, inst := newGConn(t,
		dbByNameResp(idxDatabase, 5),
		idxTableResp(),
		idxListResp("IX_Orders_CustomerID", 3, opts),
		idxColumnsResp(
			[]driver.Value{int64(3), "CustomerID", false, false},
			[]driver.Value{int64(3), "OrderDate", true, false},
		),
	)
	form, apply := loadPageG(t, pageIndexOptions(sc, idxDatabase, idxSchema, idxTable, "IX_Orders_CustomerID"), inst)
	return inst, apply, form
}

// TestIndexOptionsLockChangeDoesNotRebuild. ALLOW_ROW_LOCKS and
// ALLOW_PAGE_LOCKS are plain SET options; issuing a REBUILD for one of them
// would take the index offline to change a flag that needed no rebuild at all.
func TestIndexOptionsLockChangeDoesNotRebuild(t *testing.T) {
	inst, apply, form := loadIndexOptions(t, plainIndex())

	editCheck(t, form, "Allow page locks", false)

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatementIn(t, inst, idxDatabase, "ALTER INDEX [IX_Orders_CustomerID] ON [sales].[Orders] SET")
	stmt := inst.StatementsIn(idxDatabase)[0]
	if strings.Contains(stmt, "REBUILD") {
		t.Errorf("a lock-option change rebuilt the index:\n%s", stmt)
	}
	if !strings.Contains(stmt, "ALLOW_PAGE_LOCKS = OFF") {
		t.Errorf("wrote:\n%s\nwant ALLOW_PAGE_LOCKS = OFF", stmt)
	}
	if !strings.Contains(stmt, "ALLOW_ROW_LOCKS = ON") {
		t.Errorf("wrote:\n%s\nwant the untouched ALLOW_ROW_LOCKS = ON carried through", stmt)
	}
}

// TestIndexOptionsFillFactorRebuilds. Fill factor only takes effect on a
// rebuild, so a page that wrote it as a SET option would report success and
// change nothing.
func TestIndexOptionsFillFactorRebuilds(t *testing.T) {
	inst, apply, form := loadIndexOptions(t, plainIndex())

	editText(t, form, "Fill factor", "70")

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatementIn(t, inst, idxDatabase, "REBUILD WITH")
	stmt := inst.StatementsIn(idxDatabase)[0]
	if !strings.Contains(stmt, "FILLFACTOR = 70") {
		t.Errorf("wrote:\n%s\nwant FILLFACTOR = 70", stmt)
	}
	// Compression was not touched, so the rebuild must not name one: an
	// unasked-for DATA_COMPRESSION rewrites every page of the index.
	if strings.Contains(stmt, "DATA_COMPRESSION") {
		t.Errorf("rebuild names a compression nobody chose:\n%s", stmt)
	}
}

// TestIndexOptionsCompressionRebuildsWithTheValueChosen pins the dropdown to
// the keyword: ROW and PAGE are both valid, and a page that sent the wrong one
// rewrites the whole index into a storage format the user did not pick.
func TestIndexOptionsCompressionRebuildsWithTheValueChosen(t *testing.T) {
	inst, apply, form := loadIndexOptions(t, plainIndex())

	editSelect(t, form, "Data compression", "PAGE")

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatementIn(t, inst, idxDatabase, "DATA_COMPRESSION = PAGE")
}

// TestIndexOptionsOnAConstraintBackedIndexNeverSendsIgnoreDupKey. SQL Server
// rejects IGNORE_DUP_KEY on an index backing a PRIMARY KEY or UNIQUE
// constraint even when the value is unchanged, so the whole apply fails and
// the user's lock-option edit is lost with it. The page's answer is to drop
// the row and send IGNORE_DUP_KEY not at all; this is what proves it did.
func TestIndexOptionsOnAConstraintBackedIndexNeverSendsIgnoreDupKey(t *testing.T) {
	idx := plainIndex()
	idx.typeDesc = "CLUSTERED"
	idx.primaryKey = true
	idx.unique = true
	inst, apply, form := loadIndexOptions(t, idx)

	editCheck(t, form, "Allow row locks", false)

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatementIn(t, inst, idxDatabase, "ALLOW_ROW_LOCKS = OFF")
	if stmt := inst.StatementsIn(idxDatabase)[0]; strings.Contains(stmt, "IGNORE_DUP_KEY") {
		t.Errorf("wrote IGNORE_DUP_KEY on a constraint-backing index:\n%s", stmt)
	}
}

// TestIndexOptionsWritesNothingWhenUntouched. Every row on this page is
// populated from the server, and a page that mistook "loaded" for "edited"
// would rebuild an index on an Apply the user made for a different page.
// TestIndexOptionsShowsIncrementalStatistics: STATISTICS_INCREMENTAL comes
// from sys.stats, not sys.indexes, and is shown read-only.
func TestIndexOptionsShowsIncrementalStatistics(t *testing.T) {
	for _, on := range []bool{false, true} {
		fx := plainIndex()
		fx.statsIncremental = on
		_, _, form := loadIndexOptions(t, fx)
		var got *propsheet.StaticRow
		for _, r := range form.Rows() {
			if sr, ok := r.(*propsheet.StaticRow); ok && sr.Label() == "Incremental statistics" {
				got = sr
			}
		}
		if got == nil {
			t.Fatal("no Incremental statistics row")
		}
		if want := boolStr(on); got.Value() != want {
			t.Errorf("Incremental statistics = %q, want %q", got.Value(), want)
		}
	}
}

func TestIndexOptionsWritesNothingWhenUntouched(t *testing.T) {
	inst, apply, _ := loadIndexOptions(t, plainIndex())

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertNoStatementsIn(t, inst, idxDatabase)
}

// TestIndexOptionsPadIndexOnlyWhenEdited. A fill-factor edit rebuilds the
// index, and the rebuild must not restate PAD_INDEX: it is one more option the
// server can refuse for a reason the user did not touch.
func TestIndexOptionsPadIndexOnlyWhenEdited(t *testing.T) {
	inst, apply, form := loadIndexOptions(t, plainIndex())

	editText(t, form, "Fill factor", "70")

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatementIn(t, inst, idxDatabase, "FILLFACTOR = 70")
	if stmt := inst.StatementsIn(idxDatabase)[0]; strings.Contains(stmt, "PAD_INDEX") {
		t.Errorf("a fill-factor-only edit names PAD_INDEX:\n%s", stmt)
	}
}

// TestIndexOptionsColumnstoreOffersNothing. A columnstore index refuses every
// row the page offers (Msgs 35327, 35328), so each shows n/a and there is
// nothing to apply.
func TestIndexOptionsColumnstoreOffersNothing(t *testing.T) {
	for _, typeDesc := range []string{"CLUSTERED COLUMNSTORE", "NONCLUSTERED COLUMNSTORE"} {
		t.Run(typeDesc, func(t *testing.T) {
			idx := plainIndex()
			idx.typeDesc = typeDesc
			idx.compression = "COLUMNSTORE"
			_, apply, form := loadIndexOptions(t, idx)

			if apply != nil {
				t.Error("a columnstore index's Options page has an apply")
			}
			for _, label := range []string{"Fill factor", "Pad index", "Ignore duplicate keys", "Allow row locks", "Allow page locks"} {
				if v := staticValue(t, form, label); v != "n/a (columnstore)" {
					t.Errorf("%s = %q, want n/a (columnstore)", label, v)
				}
			}
			if v := staticValue(t, form, "Data compression"); v != "COLUMNSTORE" {
				t.Errorf("Data compression = %q, want the server's COLUMNSTORE", v)
			}
		})
	}
}

// TestIndexOptionsMemoryOptimizedOffersNothing. Every ALTER INDEX is refused
// on a memory-optimized table's index, a hash one or not.
func TestIndexOptionsMemoryOptimizedOffersNothing(t *testing.T) {
	tableResp := idxTableResp()
	tableResp.rows[0][6] = true // IsMemoryOptimized
	sc, inst := newGConn(t,
		dbByNameResp(idxDatabase, 5),
		tableResp,
		idxListResp("IX_Orders_CustomerID", 3, plainIndex()),
		idxColumnsResp([]driver.Value{int64(3), "CustomerID", false, false}),
	)
	form, apply := loadPageG(t, pageIndexOptions(sc, idxDatabase, idxSchema, idxTable, "IX_Orders_CustomerID"), inst)

	if apply != nil {
		t.Error("a memory-optimized table's index Options page has an apply")
	}
	if v := staticValue(t, form, "Allow row locks"); v != "n/a (memory-optimized table)" {
		t.Errorf("Allow row locks = %q, want n/a (memory-optimized table)", v)
	}
}

// -- Included Columns --------------------------------------------------------

// idxColumnResp answers Table.Columns. Only the name and the type
// matter to this page; the rest of columnSelect's values are what
// the scan needs to get that far.
func idxColumnResp(names ...string) fakeResponse {
	rows := make([][]driver.Value, len(names))
	for i, n := range names {
		rows[i] = []driver.Value{
			n, int64(i + 1),
			"int", int64(4), int64(10), int64(0),
			false, false, false,
			"", "", "",
			false, "",
			int64(0), int64(0),
			false,
			"sys", false,
			false, false,
			false, false,
			"",
			int64(0), false, false,
			int64(0), false,
			"", "", "",
			"", "", false, int64(0), "",
			"", "", "", "", false,
			false, false,
		}
	}
	return fakeResponse{match: "FROM   sys.all_columns c", db: idxDatabase, cols: 44, rows: rows}
}

// loadIncludedColumns loads the Included Columns page for an index keyed on
// CustomerID with OrderTotal already included, over a five-column table.
func loadIncludedColumns(t *testing.T) (*gFake, propApply, *propsheet.Form) {
	t.Helper()
	sc, inst := newGConn(t,
		dbByNameResp(idxDatabase, 5),
		idxTableResp(),
		idxListResp("IX_Orders_CustomerID", 3, plainIndex()),
		idxColumnsResp(
			[]driver.Value{int64(3), "CustomerID", false, false},
			[]driver.Value{int64(3), "OrderTotal", false, true},
		),
		idxColumnResp("OrderID", "CustomerID", "OrderDate", "OrderTotal", "ShipCity"),
	)
	form, apply := loadPageG(t, pageIndexIncludedColumns(sc, idxDatabase, idxSchema, idxTable, "IX_Orders_CustomerID"), inst)
	// The grid is built from the eligible columns, and an under-scripted fake
	// yields an empty one — on which every assertion below passes for the
	// wrong reason.
	if got := len(toggleGrid(t, form).Text()); got != 4 {
		t.Fatalf("the grid has %d rows, want the 4 non-key columns — the fake is under-scripted, not the page wrong", got)
	}
	return inst, apply, form
}

// TestIncludedColumnsKeyColumnsAreNotOffered. A key column ticked into the
// INCLUDE list makes SQL Server reject the CREATE outright ("Cannot use
// duplicate column names"), and the index is already gone by then only if the
// page got as far as DROP_EXISTING — so the guard belongs before the write.
func TestIncludedColumnsKeyColumnsAreNotOffered(t *testing.T) {
	_, _, form := loadIncludedColumns(t)

	for _, row := range toggleGrid(t, form).Text() {
		if row[0] == "CustomerID" {
			t.Fatal("the index's key column is offered as an includable column")
		}
	}
}

// TestIncludedColumnsAddsTheColumnTheRowIsNamedFor ticks the fourth row.
// The whole index is reissued from this list, so a page that read the grid
// back off by one recreates the index over a column the user never chose —
// under the same name, so nothing afterwards says it happened.
func TestIncludedColumnsAddsTheColumnTheRowIsNamedFor(t *testing.T) {
	inst, apply, form := loadIncludedColumns(t)

	toggleByName(t, toggleGrid(t, form), "ShipCity", 0)

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatementIn(t, inst, idxDatabase, "INCLUDE ([OrderTotal], [ShipCity])")
	stmt := inst.StatementsIn(idxDatabase)[0]
	for _, want := range []string{
		"CREATE NONCLUSTERED INDEX [IX_Orders_CustomerID]\n    ON [sales].[Orders]",
		"([CustomerID] ASC)",
		// DROP_EXISTING builds the index from the statement alone, so the
		// fixture's fill factor must be restated or the rebuild resets it.
		"WITH (FILLFACTOR = 80, DROP_EXISTING = ON) ON [PRIMARY]",
	} {
		if !strings.Contains(stmt, want) {
			t.Errorf("wrote:\n%s\nwant it to contain: %s", stmt, want)
		}
	}
}

// TestIncludedColumnsRemoveDropsOnlyThatColumn is the destructive direction:
// the reissued index carries exactly the columns still ticked, so a page that
// sent the wrong list silently narrows the index and every query that relied
// on it starts doing key lookups.
func TestIncludedColumnsRemoveDropsOnlyThatColumn(t *testing.T) {
	inst, apply, form := loadIncludedColumns(t)

	grid := toggleGrid(t, form)
	toggleByName(t, grid, "ShipCity", 0)   // in
	toggleByName(t, grid, "OrderTotal", 0) // out

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatementIn(t, inst, idxDatabase, "INCLUDE ([ShipCity])")
	if stmt := inst.StatementsIn(idxDatabase)[0]; strings.Contains(stmt, "OrderTotal") {
		t.Errorf("the unticked column is still in the reissued index:\n%s", stmt)
	}
}

// TestIncludedColumnsWritesNothingWhenUntouched. Every apply on this page is a
// DROP_EXISTING rebuild of the whole index, so an apply on an untouched page
// is an unasked-for outage rather than a no-op.
func TestIncludedColumnsWritesNothingWhenUntouched(t *testing.T) {
	inst, apply, _ := loadIncludedColumns(t)

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertNoStatementsIn(t, inst, idxDatabase)
}

// TestIncludedColumnsOffersNothingForAnIndexThatCannotHaveThem. Only a
// rowstore nonclustered index backing no constraint has an INCLUDE list
// CREATE ... DROP_EXISTING can change. For any other the page used to offer
// the grid and fail at the server on Apply; now it says so and has nothing
// to apply. Table.Columns is left unscripted: the page must not get that far.
func TestIncludedColumnsOffersNothingForAnIndexThatCannotHaveThem(t *testing.T) {
	for _, c := range []struct {
		name string
		opts indexFixture
	}{
		{"clustered", indexFixture{typeDesc: "CLUSTERED", rowLocks: true, pageLocks: true, compression: "NONE"}},
		{"primary key", indexFixture{typeDesc: "NONCLUSTERED", primaryKey: true, unique: true, rowLocks: true, pageLocks: true, compression: "NONE"}},
		{"unique constraint", indexFixture{typeDesc: "NONCLUSTERED", uniqueConstraint: true, unique: true, rowLocks: true, pageLocks: true, compression: "NONE"}},
		{"xml", indexFixture{typeDesc: "XML", rowLocks: true, pageLocks: true, compression: "NONE"}},
		{"columnstore", indexFixture{typeDesc: "NONCLUSTERED COLUMNSTORE", compression: "COLUMNSTORE"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			sc, inst := newGConn(t,
				dbByNameResp(idxDatabase, 5),
				idxTableResp(),
				idxListResp("IX_Orders_CustomerID", 3, c.opts),
				idxColumnsResp([]driver.Value{int64(3), "CustomerID", false, false}),
			)
			form, apply := loadPageG(t, pageIndexIncludedColumns(sc, idxDatabase, idxSchema, idxTable, "IX_Orders_CustomerID"), inst)
			if apply != nil {
				t.Error("the page has an apply for an index whose INCLUDE list cannot change")
			}
			for _, r := range form.Rows() {
				if _, ok := r.(*propsheet.ToggleGridRow); ok {
					t.Error("the page offers the column grid for an index whose INCLUDE list cannot change")
				}
			}
			assertNoStatementsIn(t, inst, idxDatabase)
		})
	}
}
