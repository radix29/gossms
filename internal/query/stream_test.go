package query

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strconv"
	"testing"
	"time"
)

// Streaming (streamResultSet, behind Session.ExecuteToSink) and buffering
// (scanResultSet, behind Execute) must render rows identically; these drive
// both over the same fake set.

// fakeRowsConn returns one fixed result set for any query.
type fakeRowsConn struct {
	cols  []string
	types []string // DatabaseTypeName per column; nil reports ""
	rows  [][]driver.Value
}

func (c *fakeRowsConn) Prepare(string) (driver.Stmt, error) { return nil, errFakeRowsUnsupported }
func (c *fakeRowsConn) Close() error                        { return nil }
func (c *fakeRowsConn) Begin() (driver.Tx, error)           { return nil, errFakeRowsUnsupported }

func (c *fakeRowsConn) QueryContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
	return &fakeRows{cols: c.cols, types: c.types, rows: c.rows}, nil
}

func (c *fakeRowsConn) ExecContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	return driver.RowsAffected(0), nil
}

var errFakeRowsUnsupported = errors.New("fakeRowsConn: unsupported")

type fakeRows struct {
	cols  []string
	types []string
	rows  [][]driver.Value
	i     int
}

func (r *fakeRows) Columns() []string { return r.cols }
func (r *fakeRows) ColumnTypeDatabaseTypeName(i int) string {
	if r.types == nil {
		return ""
	}
	return r.types[i]
}
func (r *fakeRows) Close() error { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.i >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.i])
	r.i++
	return nil
}

type fakeRowsConnector struct{ conn *fakeRowsConn }

func (f *fakeRowsConnector) Connect(context.Context) (driver.Conn, error) { return f.conn, nil }
func (f *fakeRowsConnector) Driver() driver.Driver                        { return nil }

var (
	_ driver.Conn           = (*fakeRowsConn)(nil)
	_ driver.QueryerContext = (*fakeRowsConn)(nil)
	_ driver.ExecerContext  = (*fakeRowsConn)(nil)
)

// recordingSink captures what a RowSink is handed.
type recordingSink struct {
	begins  [][]string
	rows    [][]string
	nulls   [][]bool
	endRows []int
	failOn  int // 1-based row index to fail on; 0 never fails
}

func (s *recordingSink) BeginSet(cols []string) error {
	s.begins = append(s.begins, append([]string(nil), cols...))
	return nil
}

func (s *recordingSink) Row(cells []string, isNull []bool) error {
	if s.failOn > 0 && len(s.rows)+1 == s.failOn {
		return errors.New("sink write failed")
	}
	s.rows = append(s.rows, append([]string(nil), cells...))
	s.nulls = append(s.nulls, append([]bool(nil), isNull...))
	return nil
}

func (s *recordingSink) EndSet(n int) error {
	s.endRows = append(s.endRows, n)
	return nil
}

// openFakeRowsDB returns a *sql.DB serving one fixed result set.
func openFakeRowsDB(cols []string, rows [][]driver.Value) *sql.DB {
	return sql.OpenDB(&fakeRowsConnector{conn: &fakeRowsConn{cols: cols, rows: rows}})
}

func queryFakeRows(t *testing.T, db *sql.DB) *sql.Rows {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), "SELECT 1")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	return rows
}

var streamTestCols = []string{"n", "s", "t", "b", "nul"}

func streamTestRows() [][]driver.Value {
	ts := time.Date(2026, 7, 30, 14, 5, 6, 0, time.UTC)
	return [][]driver.Value{
		{int64(1), "alpha", ts, []byte{0xDE, 0xAD}, nil},
		{int64(2), "beta", ts, []byte{0x00}, nil},
		{int64(3), "gamma", ts, []byte{}, nil},
	}
}

// Same rows in, same cells out.
func TestStreamAndScanRenderIdenticalCells(t *testing.T) {
	bufDB := openFakeRowsDB(streamTestCols, streamTestRows())
	defer bufDB.Close()
	bufRows := queryFakeRows(t, bufDB)
	rs, err := scanResultSet(bufRows, nil, 0)
	bufRows.Close()
	if err != nil {
		t.Fatalf("scanResultSet: %v", err)
	}

	streamDB := openFakeRowsDB(streamTestCols, streamTestRows())
	defer streamDB.Close()
	streamRows := queryFakeRows(t, streamDB)
	sink := &recordingSink{}
	n, _, _, err := streamResultSet(streamRows, sink, nil, 0)
	streamRows.Close()
	if err != nil {
		t.Fatalf("streamResultSet: %v", err)
	}

	if n != len(rs.Rows) {
		t.Fatalf("streamed %d rows, buffered %d", n, len(rs.Rows))
	}
	if len(sink.begins) != 1 {
		t.Fatalf("BeginSet called %d times, want 1", len(sink.begins))
	}
	for i := range rs.Columns {
		if sink.begins[0][i] != rs.Columns[i] {
			t.Errorf("column %d: streamed %q, buffered %q", i, sink.begins[0][i], rs.Columns[i])
		}
	}
	for i := range rs.Rows {
		for j := range rs.Rows[i] {
			if sink.rows[i][j] != rs.Rows[i][j] {
				t.Errorf("row %d col %d: streamed %q, buffered %q",
					i, j, sink.rows[i][j], rs.Rows[i][j])
			}
		}
	}
	if len(sink.endRows) != 1 || sink.endRows[0] != n {
		t.Errorf("EndSet got %v, want [%d]", sink.endRows, n)
	}
}

// A SQL NULL and the string 'NULL' render the same text; the null marks are
// what tell them apart, on the buffered and the streamed path alike.
func TestScanAndStreamMarkOnlyRealNulls(t *testing.T) {
	cols := []string{"s", "n"}
	rows := func() [][]driver.Value {
		return [][]driver.Value{
			{"NULL", nil},
			{nil, int64(7)},
			{"", nil},
		}
	}
	want := [][]bool{{false, true}, {true, false}, {false, true}}

	bufDB := openFakeRowsDB(cols, rows())
	defer bufDB.Close()
	bufRows := queryFakeRows(t, bufDB)
	rs, err := scanResultSet(bufRows, nil, 0)
	bufRows.Close()
	if err != nil {
		t.Fatalf("scanResultSet: %v", err)
	}
	streamDB := openFakeRowsDB(cols, rows())
	defer streamDB.Close()
	streamRows := queryFakeRows(t, streamDB)
	sink := &recordingSink{}
	if _, _, _, err := streamResultSet(streamRows, sink, nil, 0); err != nil {
		t.Fatalf("streamResultSet: %v", err)
	}
	streamRows.Close()

	for r := range want {
		for c := range want[r] {
			if got := rs.IsNull(r, c); got != want[r][c] {
				t.Errorf("buffered (%d,%d) %q: IsNull = %v, want %v", r, c, rs.Rows[r][c], got, want[r][c])
			}
			if got := sink.nulls[r][c]; got != want[r][c] {
				t.Errorf("streamed (%d,%d) %q: isNull = %v, want %v", r, c, sink.rows[r][c], got, want[r][c])
			}
		}
	}
	if rs.Rows[0][0] != "NULL" || rs.Rows[1][0] != "NULL" {
		t.Errorf("cells (0,0), (1,0) = %q, %q; both should read NULL", rs.Rows[0][0], rs.Rows[1][0])
	}
}

// MarkNull grows the bitmap only as far as the cell it marks, and IsNull reads
// false past it and outside the set — across a word boundary too.
func TestResultSetNullBitmap(t *testing.T) {
	rs := ResultSet{Columns: []string{"a", "b", "c"}, Rows: make([][]string, 40)}
	if rs.IsNull(0, 0) || rs.nulls != nil {
		t.Fatal("a set with no NULL marks one or allocated a bitmap")
	}
	rs.MarkNull(21, 1) // bit 64: the second word
	rs.MarkNull(2, 2)  // bit 8
	if len(rs.nulls) != 2 {
		t.Errorf("bitmap is %d words, want 2", len(rs.nulls))
	}
	for r := range rs.Rows {
		for c := range rs.Columns {
			want := (r == 21 && c == 1) || (r == 2 && c == 2)
			if got := rs.IsNull(r, c); got != want {
				t.Errorf("IsNull(%d,%d) = %v, want %v", r, c, got, want)
			}
		}
	}
	for _, rc := range [][2]int{{-1, 0}, {0, -1}, {0, 3}, {500, 0}} {
		if rs.IsNull(rc[0], rc[1]) {
			t.Errorf("IsNull(%d,%d) outside the set = true", rc[0], rc[1])
		}
	}
}

// An export writes every row, and the reused row buffer means a sink must see
// 500 distinct rows, not 500 views of the last.
func TestStreamResultSetWritesEveryRow(t *testing.T) {
	rows := make([][]driver.Value, 500)
	for i := range rows {
		rows[i] = []driver.Value{int64(i), "x", time.Time{}, []byte(nil), nil}
	}
	db := openFakeRowsDB(streamTestCols, rows)
	defer db.Close()

	r := queryFakeRows(t, db)
	sink := &recordingSink{}
	n, _, _, err := streamResultSet(r, sink, nil, 0)
	r.Close()
	if err != nil {
		t.Fatalf("streamResultSet: %v", err)
	}
	if n != 500 || len(sink.rows) != 500 {
		t.Fatalf("streamed n=%d, sink got %d rows; want 500 of each", n, len(sink.rows))
	}
	for i, row := range sink.rows {
		if want := strconv.Itoa(i); row[0] != want {
			t.Fatalf("row %d first cell = %q, want %q", i, row[0], want)
		}
	}
}

// A sink failing mid-set reports the error and how many rows made it.
func TestStreamResultSetReportsSinkFailure(t *testing.T) {
	db := openFakeRowsDB(streamTestCols, streamTestRows())
	defer db.Close()

	r := queryFakeRows(t, db)
	sink := &recordingSink{failOn: 2}
	n, _, _, err := streamResultSet(r, sink, nil, 0)
	r.Close()
	if err == nil {
		t.Fatal("streamResultSet returned nil error after the sink failed")
	}
	if n != 1 {
		t.Errorf("n = %d, want 1 — the count of rows written before the failure", n)
	}
}

// beginFailSink refuses to open a set (e.g. csvSink's header write hitting a
// full disk).
type beginFailSink struct {
	recordingSink
}

func (s *beginFailSink) BeginSet([]string) error { return errors.New("begin failed") }

// A failed BeginSet still gets its EndSet, the only place a sink can undo
// per-set state.
func TestStreamResultSetEndsASetWhoseBeginFailed(t *testing.T) {
	db := openFakeRowsDB(streamTestCols, streamTestRows())
	defer db.Close()

	r := queryFakeRows(t, db)
	sink := &beginFailSink{}
	n, _, _, err := streamResultSet(r, sink, nil, 0)
	r.Close()

	if err == nil {
		t.Fatal("streamResultSet returned nil error after BeginSet failed")
	}
	if err.Error() != "begin failed" {
		t.Errorf("err = %v, want the BeginSet error — EndSet's must not displace it", err)
	}
	if n != 0 {
		t.Errorf("n = %d, want 0 — no row was written", n)
	}
	if len(sink.endRows) != 1 || sink.endRows[0] != 0 {
		t.Errorf("endRows = %v, want [0] — EndSet once, for the set that never opened", sink.endRows)
	}
	if len(sink.rows) != 0 {
		t.Errorf("sink received %d rows after refusing the set", len(sink.rows))
	}
}

// An empty result set counts as a set on both paths; counting rows instead made
// a zero-row export print both "(0 row(s) written)" and "Commands completed
// successfully.".
func TestShouldReportSuccessCountsSetsNotRows(t *testing.T) {
	cases := []struct {
		name     string
		res      Result
		sinkSets int
		capture  planCapture
		want     bool
	}{
		{"no sets at all", Result{}, 0, planCaptureNone, true},
		{"a buffered set", Result{Sets: []ResultSet{{}}}, 0, planCaptureNone, false},
		{"an empty buffered set", Result{Sets: []ResultSet{{Columns: []string{"a"}}}}, 0, planCaptureNone, false},
		{"a streamed set with rows", Result{RowsWritten: 5}, 1, planCaptureNone, false},
		{"a streamed set with no rows", Result{}, 1, planCaptureNone, false},
		{"an error", Result{Messages: []Message{{Text: "boom", IsError: true}}}, 0, planCaptureNone, false},
		{"estimated plan", Result{}, 0, planCaptureEstimated, false},
	}
	for _, tc := range cases {
		r := &run{res: &tc.res, sinkSets: tc.sinkSets}
		if got := r.shouldReportSuccess(tc.capture); got != tc.want {
			t.Errorf("%s: shouldReportSuccess = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A Progress counts every scanned row on both paths (the "Executing..."
// counter).
func TestProgressCountsScannedRows(t *testing.T) {
	var prog Progress

	bufDB := openFakeRowsDB(streamTestCols, streamTestRows())
	defer bufDB.Close()
	bufRows := queryFakeRows(t, bufDB)
	_, err := scanResultSet(bufRows, &prog, 0)
	bufRows.Close()
	if err != nil {
		t.Fatalf("scanResultSet: %v", err)
	}
	if got, want := prog.Rows(), len(streamTestRows()); got != want {
		t.Errorf("Rows() after scanResultSet = %d, want %d", got, want)
	}

	// The counter continues across result sets.
	streamDB := openFakeRowsDB(streamTestCols, streamTestRows())
	defer streamDB.Close()
	streamRows := queryFakeRows(t, streamDB)
	_, _, _, err = streamResultSet(streamRows, &recordingSink{}, &prog, 0)
	streamRows.Close()
	if err != nil {
		t.Fatalf("streamResultSet: %v", err)
	}
	if got, want := prog.Rows(), 2*len(streamTestRows()); got != want {
		t.Errorf("Rows() after both paths = %d, want %d", got, want)
	}

	// A nil *Progress must not panic.
	if got := (*Progress)(nil).Rows(); got != 0 {
		t.Errorf("nil Progress Rows() = %d, want 0", got)
	}
	(*Progress)(nil).AddRow()
}
