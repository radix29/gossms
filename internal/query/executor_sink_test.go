package query

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/golang-sql/sqlexp"
	gosmo "github.com/radix29/gosmo"
)

// Session.ExecuteToSink's wiring — empty Result.Sets, RowsWritten totals, per-set "(N
// row(s) written)", suppressed success notice — runs through sqlexp's
// ReturnMessage protocol. A fake that ignores the retmsg out-param ends
// runBatch's loop immediately and tests nothing, so this fake implements the
// protocol as sqlexp specifies (driver.NamedValueChecker intercepts
// *ReturnMessage, ReturnMessageInit sets it up, ReturnMessageEnqueue feeds it).

// fakeMsgKind is one scripted message in a batch's stream.
type fakeMsgKind int

const (
	msgSet fakeMsgKind = iota // a result set: MsgNext, then its rows
	msgNotice
	msgError
	msgAffected
	msgLastInsertID // sqlexp's sixth type; go-mssqldb never sends one
	msgBreak        // breaks the connection, as a killed session or a failover does
	msgLost         // the link is lost here: nothing more is queued, and only the rows return errLinkLost
	msgDone         // a statement's DONE with count and no set: MsgRowsAffected, then MsgNextResultSet
)

type fakeMsg struct {
	kind  fakeMsgKind
	text  string
	err   error
	count int64
	cols  []string
	rows  [][]driver.Value

	// For a msgSet: counted sends count as the set's DONE count, between its
	// MsgNext and MsgNextResultSet as go-mssqldb does; types and nullable answer
	// the column-type probes (nil: unreported).
	counted  bool
	types    []string
	nullable []bool
	// lengthPanic, if set, is what ColumnTypeLength panics with, as go-mssqldb
	// does for a CLR user-defined type column it cannot describe.
	lengthPanic string

	// holdRest, on a msgSet, sends the messages after it only from inside
	// NextResultSet, as go-mssqldb does for a statement still running when the
	// client asks for its result: the call returns once they are all queued.
	holdRest bool
	// cut, on a msgSet followed by msgLost, loses the link after its rows, before
	// the set's end: its MsgNextResultSet is never queued.
	cut bool
}

// fakeMsgConn replays one scripted batch per QueryContext call carrying a
// *sqlexp.ReturnMessage; other queries (acquireConn's prologue, SELECT
// DB_NAME()) are answered directly.
type fakeMsgConn struct {
	batches [][]fakeMsg
	next    int
	retmsg  *sqlexp.ReturnMessage
	dbName  string

	// Session bookkeeping (see session_test.go): spid and tranCount answer the
	// state read; resets counts ResetSession calls (how a pool marks a reused
	// connection); invalid is IsValid's answer after a batch broke the
	// connection; failExec fails any ExecContext containing it.
	spid      int64
	tranCount int64
	resets    int
	closed    bool
	// dbAfterBatch, if set, is the database a scripted batch leaves the
	// session in, as a USE in the script would.
	dbAfterBatch string
	invalid      bool
	failExec     string
	// cutOn is text whose statement's answer never comes: the connection breaks
	// with cutErr, on an ExecContext or, being stateQuery, on the state read.
	cutOn  string
	cutErr error
	// onExec, when set, answers every ExecContext that nothing above fails.
	onExec func(q string) error
	// stateErr fails the post-run state read (not Open's) with it, as a
	// deadline does; stateNoRows answers it with no row, as SET NOEXEC ON does.
	stateErr    error
	stateNoRows bool
	// A COMMIT or ROLLBACK that succeeds ends the transactions (tranCount 0),
	// unless stateNoRows says the session is under SET NOEXEC ON, where it is
	// compiled and not run; keepTranCount keeps the count regardless, as a
	// COMMIT that ended only some of them would.
	keepTranCount bool
	execs         []string
	// batchTexts is the text of every scripted batch QueryContext served, in order.
	batchTexts []string
}

func (c *fakeMsgConn) Prepare(string) (driver.Stmt, error) { return nil, errFakeMsgUnsupported }
func (c *fakeMsgConn) Close() error                        { c.closed = true; return nil }
func (c *fakeMsgConn) Begin() (driver.Tx, error)           { return nil, errFakeMsgUnsupported }
func (c *fakeMsgConn) IsValid() bool                       { return !c.invalid }

func (c *fakeMsgConn) ResetSession(context.Context) error {
	c.resets++
	return nil
}

var errFakeMsgUnsupported = errors.New("fakeMsgConn: unsupported")

// CheckNamedValue is the driver half of the sqlexp contract: take the
// *ReturnMessage out of the arguments, initialise it, and hide it from the
// query.
func (c *fakeMsgConn) CheckNamedValue(nv *driver.NamedValue) error {
	if rm, ok := nv.Value.(*sqlexp.ReturnMessage); ok {
		sqlexp.ReturnMessageInit(rm)
		c.retmsg = rm
		return driver.ErrRemoveArgument
	}
	return driver.ErrSkip
}

func (c *fakeMsgConn) ExecContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Result, error) {
	c.execs = append(c.execs, q)
	if c.failExec != "" && strings.Contains(q, c.failExec) {
		return nil, errors.New("fakeMsgConn: scripted exec failure")
	}
	if c.cutOn != "" && strings.Contains(q, c.cutOn) {
		c.invalid = true
		return nil, c.cutErr
	}
	if c.onExec != nil {
		if err := c.onExec(q); err != nil {
			return nil, err
		}
	}
	if strings.Contains(q, " TRANSACTION") && !c.stateNoRows && !c.keepTranCount {
		c.tranCount = 0
	}
	return driver.RowsAffected(0), nil
}

func (c *fakeMsgConn) QueryContext(ctx context.Context, q string, _ []driver.NamedValue) (driver.Rows, error) {
	if c.retmsg == nil {
		// As the real driver: a cancelled ctx gets no answer, so a state read
		// that forgot to detach fails here.
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if q == stateQuery && q == c.cutOn {
			c.invalid = true
			return nil, c.cutErr
		}
		if q == stateQuery && c.stateErr != nil {
			return nil, c.stateErr
		}
		if q == stateQuery && c.stateNoRows {
			return &fakeMsgRows{sets: []fakeMsg{{cols: []string{"", "", ""}}}}, nil
		}
		if q == stateQuery || q == openQuery {
			return &fakeMsgRows{sets: []fakeMsg{{cols: []string{"", "", ""}, rows: [][]driver.Value{{c.spid, c.dbName, c.tranCount}}}}}, nil
		}
		if strings.Contains(q, "DB_NAME()") {
			return &fakeMsgRows{sets: []fakeMsg{{cols: []string{"", ""}[:1], rows: [][]driver.Value{{c.dbName}}}}}, nil
		}
		return &fakeMsgRows{sets: []fakeMsg{{}}}, nil
	}
	rm := c.retmsg
	c.retmsg = nil

	if c.next >= len(c.batches) {
		return nil, errors.New("fakeMsgConn: no scripted batch left")
	}
	script := c.batches[c.next]
	c.next++
	if c.dbAfterBatch != "" {
		c.dbName = c.dbAfterBatch
	}
	c.batchTexts = append(c.batchTexts, q)

	rows := &fakeMsgRows{}
	for _, m := range script {
		switch m.kind {
		case msgSet, msgDone:
			rows.sets = append(rows.sets, m)
		}
	}
	// A batch with no result set still yields one empty zero-column set, as TDS
	// does for an INSERT.
	if len(rows.sets) == 0 && !slices.ContainsFunc(script, func(m fakeMsg) bool { return m.kind == msgLost }) {
		rows.sets = append(rows.sets, fakeMsg{})
	}

	// The buffer is 15 and nothing reads it before Query returns, so keep
	// scripts short, or put the long part behind a holdRest set.
	enqueue := func(raw sqlexp.RawMessage) error { return sqlexp.ReturnMessageEnqueue(ctx, rm, raw) }
	var send func(script []fakeMsg) error
	send = func(script []fakeMsg) error {
		for i, m := range script {
			var err error
			switch m.kind {
			case msgSet:
				// MsgNext announces a set; the closing MsgNextResultSet makes the
				// client call rows.NextResultSet.
				err = enqueue(sqlexp.MsgNext{})
				if err == nil && m.counted {
					err = enqueue(sqlexp.MsgRowsAffected{Count: m.count})
				}
				if err == nil && !m.cut {
					err = enqueue(sqlexp.MsgNextResultSet{})
				}
			case msgNotice:
				err = enqueue(sqlexp.MsgNotice{Message: fakeNotice(m.text)})
			case msgError:
				err = enqueue(sqlexp.MsgError{Error: m.err})
			case msgAffected:
				err = enqueue(sqlexp.MsgRowsAffected{Count: m.count})
			case msgLastInsertID:
				err = enqueue(sqlexp.MsgLastInsertID{Value: m.count})
			case msgDone:
				err = enqueue(sqlexp.MsgRowsAffected{Count: m.count})
				if err == nil {
					err = enqueue(sqlexp.MsgNextResultSet{})
				}
			case msgBreak:
				c.invalid = true
			case msgLost:
				c.invalid = true
				rows.lost = errLinkLost
				return nil
			}
			if err != nil {
				return err
			}
			if m.holdRest {
				rows.held = func() error { return send(script[i+1:]) }
				return nil
			}
		}
		// The final one ends the loop.
		return enqueue(sqlexp.MsgNextResultSet{})
	}
	if err := send(script); err != nil {
		return nil, err
	}
	return rows, nil
}

type fakeNotice string

func (n fakeNotice) String() string { return string(n) }

// fakeMsgRows serves the batch's result sets in order.
type fakeMsgRows struct {
	sets []fakeMsg
	set  int
	i    int
	held func() error // sends the messages after a holdRest set
	// started: sets[set] has been reached. As in the driver, the rows begin ahead
	// of the first set or DONE, and Next or NextResultSet moves onto it.
	started bool
	lost    error // what advancing past the last set returns, for io.EOF
}

var errLinkLost = errors.New("fakeMsgConn: read: EOF")

func (r *fakeMsgRows) Columns() []string { return r.sets[r.set].cols }
func (r *fakeMsgRows) Close() error      { return nil }

func (r *fakeMsgRows) ColumnTypeDatabaseTypeName(i int) string {
	if t := r.sets[r.set].types; t != nil {
		return t[i]
	}
	return ""
}

func (r *fakeMsgRows) ColumnTypeNullable(i int) (nullable, ok bool) {
	if n := r.sets[r.set].nullable; n != nil {
		return n[i], true
	}
	return false, false
}

func (r *fakeMsgRows) ColumnTypeLength(int) (int64, bool) {
	if p := r.sets[r.set].lengthPanic; p != "" {
		panic(p)
	}
	return 0, false
}

func (r *fakeMsgRows) Next(dest []driver.Value) error {
	r.started = true
	s := r.sets[r.set]
	if r.i >= len(s.rows) {
		if s.cut {
			return errLinkLost
		}
		return io.EOF
	}
	copy(dest, s.rows[r.i])
	r.i++
	return nil
}

// HasNextResultSet is always true, as in the driver: the rows stay open for the
// message loop to end.
func (r *fakeMsgRows) HasNextResultSet() bool { return true }

func (r *fakeMsgRows) NextResultSet() error {
	if held := r.held; held != nil {
		r.held = nil
		if err := held(); err != nil {
			return err
		}
	}
	if !r.started && len(r.sets) > 0 {
		r.started = true
		return nil
	}
	if r.set+1 >= len(r.sets) {
		if r.lost != nil {
			return r.lost
		}
		return io.EOF
	}
	r.set++
	r.i = 0
	return nil
}

type fakeMsgConnector struct {
	conn     *fakeMsgConn
	connects int
}

func (f *fakeMsgConnector) Connect(context.Context) (driver.Conn, error) {
	f.connects++
	return f.conn, nil
}
func (f *fakeMsgConnector) Driver() driver.Driver { return nil }

var (
	_ driver.Conn              = (*fakeMsgConn)(nil)
	_ driver.QueryerContext    = (*fakeMsgConn)(nil)
	_ driver.ExecerContext     = (*fakeMsgConn)(nil)
	_ driver.NamedValueChecker = (*fakeMsgConn)(nil)
	_ driver.SessionResetter   = (*fakeMsgConn)(nil)
	_ driver.Validator         = (*fakeMsgConn)(nil)
	_ driver.RowsNextResultSet = (*fakeMsgRows)(nil)
)

// openFakeMsgDB serves one scripted batch per GO batch.
func openFakeMsgDB(batches ...[]fakeMsg) *sql.DB {
	db := sql.OpenDB(&fakeMsgConnector{conn: &fakeMsgConn{batches: batches, dbName: "testdb"}})
	// One physical connection, so batches are consumed in order.
	db.SetMaxOpenConns(1)
	return db
}

func set(cols []string, rows ...[]driver.Value) fakeMsg {
	return fakeMsg{kind: msgSet, cols: cols, rows: rows}
}

// firstSetFailSink fails one row of the first set only; recordingSink.failOn
// counts across the run and would fail the recovery set too.
type firstSetFailSink struct {
	recordingSink
	failOn int // 1-based row index within the first set
	set    int
}

func (s *firstSetFailSink) BeginSet(cols []string) error {
	s.set++
	return s.recordingSink.BeginSet(cols)
}

func (s *firstSetFailSink) Row(cells []string, isNull []bool) error {
	if s.set == 1 && s.failOn > 0 && len(s.rows)+1 == s.failOn {
		return errors.New("sink write failed")
	}
	return s.recordingSink.Row(cells, isNull)
}

func hasMessage(res *Result, text string) bool {
	for _, m := range res.Messages {
		if m.Text == text {
			return true
		}
	}
	return false
}

func messageTexts(res *Result) []string {
	out := make([]string, len(res.Messages))
	for i, m := range res.Messages {
		out[i] = m.Text
	}
	return out
}

// Rows reach the sink, Result.Sets stays empty, RowsWritten totals every set.
func TestExecuteToSinkStreamsSetsAndRetainsNothing(t *testing.T) {
	s, _, _ := openFakeSession(t, []fakeMsg{
		set([]string{"n"}, []driver.Value{int64(1)}, []driver.Value{int64(2)}),
		set([]string{"s"}, []driver.Value{"alpha"}),
	})
	defer s.Close()

	sink := &recordingSink{}
	res := s.ExecuteToSink(context.Background(), "SELECT 1", sink)

	if len(res.Sets) != 0 {
		t.Errorf("Result.Sets has %d sets, want 0 — the sink path must retain nothing", len(res.Sets))
	}
	if res.RowsWritten != 3 {
		t.Errorf("RowsWritten = %d, want 3", res.RowsWritten)
	}
	if len(sink.begins) != 2 {
		t.Fatalf("BeginSet called %d times, want 2: %v", len(sink.begins), sink.begins)
	}
	if got := sink.begins[0][0]; got != "n" {
		t.Errorf("first set's column = %q, want %q", got, "n")
	}
	if len(sink.rows) != 3 || sink.rows[0][0] != "1" || sink.rows[2][0] != "alpha" {
		t.Errorf("sink rows = %v, want [[1] [2] [alpha]]", sink.rows)
	}
	if len(sink.endRows) != 2 || sink.endRows[0] != 2 || sink.endRows[1] != 1 {
		t.Errorf("EndSet counts = %v, want [2 1]", sink.endRows)
	}
	if !hasMessage(res, "(2 row(s) written)") || !hasMessage(res, "(1 row(s) written)") {
		t.Errorf("messages = %v, want a per-set row count for each set", messageTexts(res))
	}
	if hasMessage(res, "Commands completed successfully.") {
		t.Errorf("messages = %v, want no success notice when result sets were streamed", messageTexts(res))
	}
}

// An empty set is still a set: "(0 row(s) written)" and no "Commands completed
// successfully.".
func TestExecuteToSinkEmptySetIsStillASet(t *testing.T) {
	s, _, _ := openFakeSession(t, []fakeMsg{set([]string{"n"})})
	defer s.Close()

	sink := &recordingSink{}
	res := s.ExecuteToSink(context.Background(), "SELECT 1 WHERE 1=0", sink)

	if res.RowsWritten != 0 {
		t.Errorf("RowsWritten = %d, want 0", res.RowsWritten)
	}
	if len(sink.begins) != 1 || len(sink.endRows) != 1 || sink.endRows[0] != 0 {
		t.Errorf("sink saw begins=%v endRows=%v, want one set of zero rows", sink.begins, sink.endRows)
	}
	if !hasMessage(res, "(0 row(s) written)") {
		t.Errorf("messages = %v, want (0 row(s) written)", messageTexts(res))
	}
	if hasMessage(res, "Commands completed successfully.") {
		t.Errorf("messages = %v, want no success notice — an empty set is still a set", messageTexts(res))
	}
}

// No result set at all is what the success notice is for.
func TestExecuteToSinkNoResultSetReportsSuccess(t *testing.T) {
	s, _, _ := openFakeSession(t, []fakeMsg{{kind: msgAffected, count: 4}})
	defer s.Close()

	sink := &recordingSink{}
	res := s.ExecuteToSink(context.Background(), "UPDATE t SET c = 1", sink)

	if len(sink.begins) != 0 {
		t.Errorf("BeginSet called %d times, want 0", len(sink.begins))
	}
	if !hasMessage(res, "(4 rows affected)") {
		t.Errorf("messages = %v, want (4 rows affected)", messageTexts(res))
	}
	if !hasMessage(res, "Commands completed successfully.") {
		t.Errorf("messages = %v, want the success notice when no result set happened", messageTexts(res))
	}
}

// Notices and errors reach Messages on the sink path as on the buffering one;
// an error suppresses the success notice.
func TestExecuteToSinkForwardsNoticesAndErrors(t *testing.T) {
	s, _, _ := openFakeSession(t, []fakeMsg{
		{kind: msgNotice, text: "Warning: null value eliminated."},
		{kind: msgError, err: errors.New("Invalid column name 'nope'.")},
	})
	defer s.Close()

	res := s.ExecuteToSink(context.Background(), "SELECT nope", &recordingSink{})

	if !hasMessage(res, "Warning: null value eliminated.") {
		t.Errorf("messages = %v, want the notice forwarded", messageTexts(res))
	}
	if !res.HasErrors() {
		t.Errorf("messages = %v, want the server error recorded as an error", messageTexts(res))
	}
	if hasMessage(res, "Commands completed successfully.") {
		t.Errorf("messages = %v, want no success notice after an error", messageTexts(res))
	}
}

// A set with a CLR user-defined type column, whose type go-mssqldb panics
// describing, is an error line, not a crashed run: the sets before and after
// it and the messages after it survive, on both the retained and the
// streaming path.
func TestCLRTypeColumnIsAnErrorNotAPanic(t *testing.T) {
	udt := set([]string{"shape"}, []driver.Value{[]byte{1, 2}})
	udt.lengthPanic = "not implemented makeGoLangTypeLength for user defined type Point"
	script := []fakeMsg{
		set([]string{"n"}, []driver.Value{int64(1)}),
		udt,
		{kind: msgNotice, text: "after"},
		set([]string{"m"}, []driver.Value{int64(2)}),
	}
	check := func(t *testing.T, res *Result) {
		t.Helper()
		if !res.HasErrors() || !slices.ContainsFunc(res.Messages, func(m Message) bool {
			return strings.Contains(m.Text, "CLR user-defined type (Point)")
		}) {
			t.Errorf("messages = %v, want the CLR type error", messageTexts(res))
		}
		if !hasMessage(res, "after") {
			t.Errorf("messages = %v, want the later notice kept", messageTexts(res))
		}
	}

	t.Run("retained", func(t *testing.T) {
		db := openFakeMsgDB(script)
		defer db.Close()
		res := Execute(context.Background(), db, "SELECT 1")
		if len(res.Sets) != 2 || res.Sets[0].Columns[0] != "n" || res.Sets[1].Columns[0] != "m" {
			t.Errorf("sets = %+v, want n and m", res.Sets)
		}
		check(t, res)
	})
	t.Run("streamed", func(t *testing.T) {
		s, _, _ := openFakeSession(t, script)
		defer s.Close()
		sink := &recordingSink{}
		res := s.ExecuteToSink(context.Background(), "SELECT 1", sink)
		if res.RowsWritten != 2 {
			t.Errorf("RowsWritten = %d, want 2 (the sets around the CLR one)", res.RowsWritten)
		}
		check(t, res)
	})
}

// A sink failing mid-set abandons that set, closed out at the rows written, and
// the batch's next set still arrives.
//
// This does not pin runBatch's drain loop: whether an abandoned set must be
// drained, and whether an extra Next() swallows a message, are go-mssqldb TDS
// behaviour a fake can't reproduce. Removing the drain still passes here;
// that's a live-server check.
func TestExecuteToSinkRecoversAfterASinkFailure(t *testing.T) {
	s, _, _ := openFakeSession(t, []fakeMsg{
		set([]string{"n"}, []driver.Value{int64(1)}, []driver.Value{int64(2)}, []driver.Value{int64(3)}),
		set([]string{"s"}, []driver.Value{"after"}),
	})
	defer s.Close()

	sink := &firstSetFailSink{failOn: 2}
	res := s.ExecuteToSink(context.Background(), "SELECT 1", sink)

	if !res.HasErrors() {
		t.Errorf("messages = %v, want the sink failure reported", messageTexts(res))
	}
	if len(sink.begins) != 2 {
		t.Fatalf("BeginSet called %d times, want 2 — the second set must still be streamed: %v",
			len(sink.begins), messageTexts(res))
	}
	if len(sink.endRows) != 2 || sink.endRows[0] != 1 {
		t.Errorf("EndSet counts = %v, want the abandoned set closed at 1 row then the next set", sink.endRows)
	}
	if got := sink.rows[len(sink.rows)-1][0]; got != "after" {
		t.Errorf("last streamed cell = %q, want %q", got, "after")
	}
}

// MsgLastInsertID is the one sqlexp type go-mssqldb never enqueues, and
// runBatch's default arm is a guard against a driver that starts to. Reaching
// default would end the batch with "unexpected message type" in the Messages
// pane and truncate the rest of it, so the type has an arm that ignores it.
func TestExecuteIgnoresLastInsertID(t *testing.T) {
	db := openFakeMsgDB([]fakeMsg{
		{kind: msgLastInsertID, count: 42},
		{kind: msgAffected, count: 1},
	})
	defer db.Close()

	res := Execute(context.Background(), db, "INSERT INTO t VALUES (1)")

	if res.HasErrors() {
		t.Errorf("messages = %v, want no error — MsgLastInsertID must not reach the default arm",
			messageTexts(res))
	}
	if !hasMessage(res, "(1 row affected)") {
		t.Errorf("messages = %v, want the message after MsgLastInsertID still drained",
			messageTexts(res))
	}
}

// Control: the buffering path over the same stream retains rows in Sets and
// writes nothing to a sink.
func TestExecuteRetainsWhatExecuteToSinkStreams(t *testing.T) {
	db := openFakeMsgDB([]fakeMsg{set([]string{"n"}, []driver.Value{int64(1)}, []driver.Value{int64(2)})})
	defer db.Close()

	res := Execute(context.Background(), db, "SELECT 1")

	if len(res.Sets) != 1 || len(res.Sets[0].Rows) != 2 {
		t.Fatalf("Execute produced %d sets, want 1 of 2 rows", len(res.Sets))
	}
	if res.RowsWritten != 0 {
		t.Errorf("RowsWritten = %d, want 0 on the buffering path", res.RowsWritten)
	}
	if res.Database != "testdb" {
		t.Errorf("Result.Database = %q, want %q", res.Database, "testdb")
	}
}

// ExecuteToSinkWithPlan: under either capture mode the showplan sets go to
// PlanXML and never reach the sink, while the statements' own sets stream
// through it, with the capture's SET switched on and off around the run.
func TestExecuteToSinkWithPlanKeepsPlansOutOfTheSink(t *testing.T) {
	plan := func(xml string) fakeMsg { return set([]string{gosmo.ShowplanColumn}, []driver.Value{xml}) }
	for _, tc := range []struct {
		mode gosmo.PlanMode
		set  string
	}{
		{gosmo.PlanActual, "SET STATISTICS XML"},
		{gosmo.PlanEstimated, "SET SHOWPLAN_XML"},
	} {
		t.Run(tc.mode.String(), func(t *testing.T) {
			s, fc, _ := openFakeSession(t, []fakeMsg{
				set([]string{"n"}, []driver.Value{int64(1)}, []driver.Value{int64(2)}),
				plan("<plan1/>"),
				set([]string{"s"}, []driver.Value{"alpha"}),
				plan("<plan2/>"),
			})
			defer s.Close()

			sink := &recordingSink{}
			res := s.ExecuteToSinkWithPlan(context.Background(), "SELECT 1", tc.mode, sink)

			if res.HasErrors() {
				t.Fatalf("run failed: %v", messageTexts(res))
			}
			if want := []string{"<plan1/>", "<plan2/>"}; !slices.Equal(res.PlanXML, want) {
				t.Errorf("PlanXML = %v, want %v", res.PlanXML, want)
			}
			if len(sink.begins) != 2 || sink.begins[0][0] != "n" || sink.begins[1][0] != "s" {
				t.Errorf("sink sets = %v, want only [n] and [s]", sink.begins)
			}
			if res.RowsWritten != 3 || len(res.Sets) != 0 {
				t.Errorf("RowsWritten = %d, Sets = %d; want 3, 0", res.RowsWritten, len(res.Sets))
			}
			if execs := fc.conn.execs; !slices.Contains(execs, tc.set+" ON") || !slices.Contains(execs, tc.set+" OFF") {
				t.Errorf("execs = %v, want %s ON and OFF", execs, tc.set)
			}
		})
	}
}
