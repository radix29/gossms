package query

import (
	"cmp"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/synctest"

	mssql "github.com/microsoft/go-mssqldb"
)

type stateCompletionConnector struct{ conn *stateCompletionConn }

func (c *stateCompletionConnector) Driver() driver.Driver { return nil }
func (c *stateCompletionConnector) Connect(context.Context) (driver.Conn, error) {
	return c.conn, nil
}

type stateCompletionConn struct {
	*fakeMsgConn
	cancel   context.CancelFunc
	closeErr error
	scanned  bool
}

func (c *stateCompletionConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	rows, err := c.fakeMsgConn.QueryContext(ctx, q, args)
	if err != nil || q != stateQuery && q != openQuery {
		return rows, err
	}
	return &stateCompletionRows{Rows: rows, owner: c, values: make([]driver.Value, len(rows.Columns()))}, nil
}

type stateCompletionRows struct {
	driver.Rows
	owner  *stateCompletionConn
	values []driver.Value
}

func (r *stateCompletionRows) Close() error {
	if err := r.Rows.Close(); err != nil {
		return err
	}
	return r.owner.closeErr
}

func (r *stateCompletionRows) NextRow() error { return r.Rows.Next(r.values) }

func (r *stateCompletionRows) ScanColumn(ctx driver.ScanContext, index int, dest any) error {
	if err := sql.ConvertAssign(ctx, dest, r.values[index]); err != nil {
		return err
	}
	if index == len(r.values)-1 {
		r.owner.scanned = true
		if r.owner.cancel != nil {
			r.owner.cancel()
		}
	}
	return nil
}

func TestSessionStateCancellationAfterScanIsNotSuccessful(t *testing.T) {
	completionErr := errors.New("driver completion failed")
	for _, method := range []string{"open", "read"} {
		for _, tc := range []struct {
			name      string
			cancelled bool
			closeErr  error
			wantErr   error
		}{
			{name: "healthy"},
			{name: "cancelled", cancelled: true, wantErr: context.Canceled},
			{name: "driver error", closeErr: completionErr, wantErr: completionErr},
		} {
			t.Run(method+"/"+tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()
					conn := &stateCompletionConn{fakeMsgConn: &fakeMsgConn{dbName: "testdb", spid: 57, tranCount: 3}}
					db := sql.OpenDB(&stateCompletionConnector{conn: conn})
					defer db.Close()
					var sess *Session
					if method == "read" {
						var err error
						sess, _, err = Open(t.Context(), db, "testdb")
						if err != nil {
							t.Fatal(err)
						}
						defer sess.Close()
						conn.scanned = false
					}
					if tc.cancelled {
						conn.cancel = cancel
					}
					conn.closeErr = tc.closeErr
					var st SessionState
					var err error
					if method == "open" {
						sess, st, err = Open(ctx, db, "testdb")
						if sess != nil {
							defer sess.Close()
						}
					} else {
						st, err = sess.ReadState(ctx)
					}
					if !conn.scanned {
						t.Fatal("fixture did not scan the final state field")
					}
					if tc.wantErr != nil {
						if !errors.Is(err, tc.wantErr) {
							t.Fatalf("failed state read presented as success: state=%+v err=%v", st, err)
						}
						if method == "open" && (sess != nil || st != (SessionState{}) || db.Stats().OpenConnections != 0) {
							t.Fatal("failed Open retained its session or state")
						}
						if method == "read" && tc.cancelled {
							conn.cancel, conn.closeErr = nil, nil
							next, err := sess.ReadState(t.Context())
							if err != nil || next.Database != "testdb" || next.TranCount != 3 || sess.Lost() {
								t.Fatalf("cancelled read prevented a healthy retry: state=%+v err=%v", next, err)
							}
						}
					} else if err != nil || sess.SPID() != 57 || st.Database != "testdb" || st.TranCount != 3 {
						t.Fatalf("healthy state lost: state=%+v err=%v", st, err)
					}
				})
			})
		}
	}
}

// openFakeSession opens a Session over a one-connection fake pool, returning
// the connector so a test can see what the pool did.
func openFakeSession(t testing.TB, batches ...[]fakeMsg) (*Session, *fakeMsgConnector, *sql.DB) {
	t.Helper()
	fc := &fakeMsgConnector{conn: &fakeMsgConn{batches: batches, dbName: "testdb", spid: 57}}
	db := sql.OpenDB(fc)
	t.Cleanup(func() { db.Close() })
	s, st, err := Open(context.Background(), db, "testdb")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if st.Database != "testdb" || s.SPID() != 57 {
		t.Fatalf("Open state = %+v, SPID %d; want testdb, 57", st, s.SPID())
	}
	return s, fc, db
}

func oneRow(v string) []fakeMsg {
	return []fakeMsg{set([]string{"v"}, []driver.Value{v})}
}

// BUG-1: every Execute on a Session reaches the same connection with no reset
// in between (the reset drops temp tables, SET options and transactions).
func TestSessionRunsEveryExecuteOnOneUnresetConnection(t *testing.T) {
	s, fc, _ := openFakeSession(t, oneRow("first"), oneRow("second"))
	defer s.Close()

	for _, want := range []string{"first", "second"} {
		res := s.Execute(context.Background(), "SELECT 1")
		if res.HasErrors() || len(res.Sets) != 1 || res.Sets[0].Rows[0][0] != want {
			t.Fatalf("Execute = %+v / %v, want one set holding %q", res.Sets, messageTexts(res), want)
		}
	}
	if fc.connects != 1 {
		t.Errorf("dialled %d connections, want 1", fc.connects)
	}
	if fc.conn.resets != 0 {
		t.Errorf("connection was reset %d time(s) between Executes, want 0", fc.conn.resets)
	}
}

// Control: pooled Execute on the same fake does reset, so a zero count above
// means something.
func TestPooledExecuteResetsTheConnectionBetweenCalls(t *testing.T) {
	db := openFakeMsgDB(oneRow("first"), oneRow("second"))
	defer db.Close()
	Execute(context.Background(), db, "SELECT 1")
	Execute(context.Background(), db, "SELECT 1")
	// openFakeMsgDB keeps its connector private; reach the connection through
	// the pool.
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var resets int
	conn.Raw(func(dc any) error { resets = dc.(*fakeMsgConn).resets; return nil })
	if resets == 0 {
		t.Error("pooled Executes never reset the connection — the fake cannot tell the Session test's 0 apart")
	}
}

// A pooled Execute's connection goes back to the pool only when the run ends in
// the database the checkout started in: pooled inside another, an idle
// session holds a shared database lock that fails someone else's RESTORE, SET
// OFFLINE or SET SINGLE_USER (review 2026-10-24).
func TestPooledExecuteDiscardsAConnectionLeftInAnotherDatabase(t *testing.T) {
	for _, c := range []struct {
		name, endDB string
		wantPooled  bool
	}{
		{"ends where it started", "testdb", true},
		{"switched by the script's USE", "otherdb", false},
	} {
		fc := &fakeMsgConnector{conn: &fakeMsgConn{batches: [][]fakeMsg{oneRow("x")}, dbName: "testdb"}}
		db := sql.OpenDB(fc)
		db.SetMaxOpenConns(1)
		fc.conn.dbAfterBatch = c.endDB
		if res := Execute(context.Background(), db, "SELECT 1"); res.HasErrors() {
			t.Fatalf("%s: Execute: %v", c.name, messageTexts(res))
		}
		if pooled := !fc.conn.closed; pooled != c.wantPooled {
			t.Errorf("%s: pooled = %v, want %v", c.name, pooled, c.wantPooled)
		}
		db.Close()
	}
}

// The database is wherever the last run left it (no USE), and the transaction
// count comes back after each run.
func TestSessionReportsStateAfterEachRun(t *testing.T) {
	s, fc, _ := openFakeSession(t, oneRow("x"))
	defer s.Close()
	fc.conn.dbName, fc.conn.tranCount = "otherdb", 2

	res := s.Execute(context.Background(), "USE otherdb")
	if res.State == nil || res.State.TranCount != 2 || res.State.Database != "otherdb" || res.Database != "otherdb" {
		t.Fatalf("State = %+v, Database = %q; want otherdb with 2 open transactions", res.State, res.Database)
	}
	for _, q := range fc.conn.execs {
		if strings.HasPrefix(q, "USE ") && q != "USE [testdb]" {
			t.Errorf("Session issued %q of its own; only Open may switch database", q)
		}
	}
}

// A cancelled run still reports state: a BEGIN TRAN before the cancel leaves a
// transaction the close prompt needs to know about.
func TestSessionReadsStateAfterACancelledRun(t *testing.T) {
	s, fc, _ := openFakeSession(t, oneRow("x"))
	defer s.Close()
	fc.conn.tranCount = 1
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	res := s.Execute(ctx, "BEGIN TRAN")
	if res.State == nil || res.State.TranCount != 1 {
		t.Fatalf("State = %+v after a cancelled run, want TranCount 1", res.State)
	}
	if !hasMessage(res, cancelledMessage.Text) {
		t.Errorf("messages = %v, want the cancellation reported", messageTexts(res))
	}
}

// A connection breaking mid-run loses the session: the run says so, the
// connection is discarded, and the next run fails at once rather than landing
// on another session.
func TestSessionLostWhenItsConnectionBreaks(t *testing.T) {
	s, fc, _ := openFakeSession(t, []fakeMsg{{kind: msgBreak}}, oneRow("never"))
	defer s.Close()

	res := s.Execute(context.Background(), "SELECT 1")
	if !res.SessionLost || res.State != nil {
		t.Fatalf("SessionLost = %v, State = %+v; want lost with no state", res.SessionLost, res.State)
	}
	if !fc.conn.closed {
		t.Error("the broken connection was not discarded")
	}
	next := s.Execute(context.Background(), "SELECT 1")
	if !next.SessionLost || !errorsContain(next, ErrSessionLost.Error()) {
		t.Errorf("next Execute = %v, want ErrSessionLost without running", messageTexts(next))
	}
	if fc.conn.next != 1 {
		t.Errorf("%d batches reached the driver, want only the first", fc.conn.next)
	}
}

// A SHOWPLAN_XML that can't be switched off would make every later run a plan
// fetch, and nothing resets a Session's connection, so the session is given up.
func TestSessionLostWhenPlanCaptureCannotBeSwitchedOff(t *testing.T) {
	s, fc, _ := openFakeSession(t, []fakeMsg{})
	defer s.Close()
	fc.conn.failExec = "SHOWPLAN_XML OFF"

	res := s.ExecuteEstimatedPlan(context.Background(), "SELECT 1")
	if !res.SessionLost {
		t.Fatal("SessionLost = false after SET SHOWPLAN_XML OFF failed")
	}
	if !errorsContain(res, "disable estimated execution plan capture") {
		t.Errorf("messages = %v, want the failed capture-off reported", messageTexts(res))
	}
}

// Close hands the connection back as broken so database/sql closes it and the
// server rolls back the open transaction, instead of pooling it with its locks.
func TestSessionCloseDiscardsTheConnection(t *testing.T) {
	s, fc, db := openFakeSession(t)
	s.Close()
	s.Close() // idempotent

	if !fc.conn.closed {
		t.Error("Close returned the connection to the pool instead of closing it")
	}
	if idle := db.Stats().Idle; idle != 0 {
		t.Errorf("pool holds %d idle connection(s) after Close, want 0", idle)
	}
}

func TestSessionEndTransactions(t *testing.T) {
	for _, c := range []struct {
		commit bool
		want   string
	}{
		{true, "COMMIT TRANSACTION"},
		{false, "ROLLBACK TRANSACTION"},
	} {
		s, fc, _ := openFakeSession(t)
		if err := s.EndTransactions(context.Background(), c.commit); err != nil {
			t.Fatalf("EndTransactions(%v): %v", c.commit, err)
		}
		last := fc.conn.execs[len(fc.conn.execs)-1]
		if !strings.Contains(last, c.want) {
			t.Errorf("EndTransactions(%v) sent %q, want it to %s", c.commit, last, c.want)
		}
		s.Close()
		if err := s.EndTransactions(context.Background(), c.commit); !errors.Is(err, ErrSessionLost) {
			t.Errorf("EndTransactions on a closed session = %v, want ErrSessionLost", err)
		}
	}
}

// A COMMIT that SET NOEXEC ON (or PARSEONLY) compiled without running returns
// no error; EndTransactions re-reads @@TRANCOUNT and fails it, so the caller
// keeps the window open instead of reporting "Committed" over work the
// session's end would roll back.
func TestSessionEndTransactionsConfirmsTheCommit(t *testing.T) {
	for name, c := range map[string]struct {
		setup func(*fakeMsgConn)
		want  string // "" for success
	}{
		"committed":  {func(*fakeMsgConn) {}, ""},
		"noexec":     {func(c *fakeMsgConn) { c.stateNoRows = true }, "NOEXEC"},
		"read fails": {func(c *fakeMsgConn) { c.stateErr = context.DeadlineExceeded }, "could not confirm"},
		"still open": {func(c *fakeMsgConn) { c.keepTranCount = true }, "still 2"},
	} {
		t.Run(name, func(t *testing.T) {
			s, fc, _ := openFakeSession(t)
			defer s.Close()
			fc.conn.tranCount = 2
			c.setup(fc.conn)
			err := s.EndTransactions(context.Background(), true)
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("EndTransactions(commit) = %v, want success", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("EndTransactions(commit) = %v, want an error mentioning %q", err, c.want)
			}
			if s.Lost() {
				t.Error("an unconfirmed commit marked the session lost")
			}
			// A rollback is never checked: ending the session rolls back anyway.
			if err := s.EndTransactions(context.Background(), false); err != nil {
				t.Errorf("EndTransactions(rollback) = %v, want no check", err)
			}
		})
	}
}

func errorsContain(res *Result, text string) bool {
	for _, m := range res.Messages {
		if m.IsError && strings.Contains(m.Text, text) {
			return true
		}
	}
	return false
}

// S8: a post-run state read that fails or comes back empty leaves State nil on
// a session that is not lost, which owners must take as unknown; ReadState then
// asks again without re-running the script.
func TestSessionUnreadableStateIsUnknownAndReadStateRecovers(t *testing.T) {
	for name, fail := range map[string]func(*fakeMsgConn){
		"deadline": func(c *fakeMsgConn) { c.stateErr = context.DeadlineExceeded },
		"empty":    func(c *fakeMsgConn) { c.stateNoRows = true },
	} {
		t.Run(name, func(t *testing.T) {
			s, fc, _ := openFakeSession(t, oneRow("x"))
			defer s.Close()
			fc.conn.tranCount = 1
			fail(fc.conn)

			res := s.Execute(context.Background(), "BEGIN TRAN")
			if res.State != nil || res.SessionLost || s.Lost() {
				t.Fatalf("State = %+v, SessionLost = %v, Lost = %v; want no state on a live session", res.State, res.SessionLost, s.Lost())
			}
			if _, err := s.ReadState(context.Background()); err == nil {
				t.Fatal("ReadState succeeded while the state read still fails")
			}
			if s.Lost() {
				t.Fatal("a failed state read on a valid connection lost the session")
			}

			fc.conn.stateErr, fc.conn.stateNoRows = nil, false
			batches := len(fc.conn.batchTexts)
			st, err := s.ReadState(context.Background())
			if err != nil || st.TranCount != 1 || st.Database != "testdb" {
				t.Fatalf("ReadState = %+v, %v; want testdb with 1 open transaction", st, err)
			}
			if len(fc.conn.batchTexts) != batches {
				t.Errorf("ReadState re-ran a script batch: %q", fc.conn.batchTexts[batches:])
			}
		})
	}
}

func TestSessionReadStateOnALostSession(t *testing.T) {
	s, _, _ := openFakeSession(t)
	s.Close()
	if _, err := s.ReadState(context.Background()); !errors.Is(err, ErrSessionLost) {
		t.Errorf("ReadState on a closed session = %v, want ErrSessionLost", err)
	}
}

// A COMMIT whose answer never comes may have committed, whether the connection
// broke or ctx ended first: ErrCommitUnknown, never a plain failure the caller
// reads as rolled back. One known not to have been sent, one the server
// refused, and a ROLLBACK are not in doubt.
func TestSessionEndTransactionsLostAnswer(t *testing.T) {
	refused := mssql.Error{Number: 3930, Class: 16, Message: "cannot be committed"}
	for name, c := range map[string]struct {
		commit        bool
		cutOn         string
		cutErr        error
		cancelled     bool
		failWith      error
		unknown, lost bool
	}{
		"commit cut":                  {commit: true, cutOn: "COMMIT TRANSACTION", cutErr: io.ErrUnexpectedEOF, unknown: true, lost: true},
		"confirming read cut":         {commit: true, cutOn: stateQuery, cutErr: io.ErrUnexpectedEOF, unknown: true, lost: true},
		"commit never sent":           {commit: true, cutOn: "COMMIT TRANSACTION", cutErr: driver.ErrBadConn, lost: true},
		"rollback cut":                {cutOn: "ROLLBACK TRANSACTION", cutErr: io.ErrUnexpectedEOF, lost: true},
		"commit cancelled":            {commit: true, cancelled: true, failWith: context.Canceled, unknown: true},
		"commit refused":              {commit: true, failWith: refused},
		"commit refused as cancelled": {commit: true, cancelled: true, failWith: refused},
	} {
		t.Run(name, func(t *testing.T) {
			s, fc, _ := openFakeSession(t)
			defer s.Close()
			fc.conn.tranCount = 1
			fc.conn.cutOn, fc.conn.cutErr = c.cutOn, c.cutErr
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if c.failWith != nil {
				fc.conn.onExec = func(string) error {
					if c.cancelled {
						cancel()
					}
					return c.failWith
				}
			}
			err := s.EndTransactions(ctx, c.commit)
			if err == nil || errors.Is(err, ErrCommitUnknown) != c.unknown || s.Lost() != c.lost {
				t.Fatalf("EndTransactions = %v, lost %v; want unknown %v, lost %v", err, s.Lost(), c.unknown, c.lost)
			}
			if cause := cmp.Or(c.cutErr, c.failWith); !strings.Contains(err.Error(), cause.Error()) {
				t.Errorf("EndTransactions = %v, want it to name the cause %v", err, cause)
			}
			if c.lost {
				if err := s.EndTransactions(t.Context(), true); !errors.Is(err, ErrSessionLost) || errors.Is(err, ErrCommitUnknown) {
					t.Errorf("COMMIT on a lost session = %v, want only ErrSessionLost", err)
				}
			}
		})
	}
}
