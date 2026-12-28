package query

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	gosmo "github.com/radix29/gosmo"
)

// Session is one SQL Server session held as long as its owner wants, what an
// SSMS query window runs on. Temp tables, SET options, open transactions and USE
// persist between runs.
//
// Package-level Execute can't do that: database/sql marks a returned connection
// for reset, and go-mssqldb sets the TDS reset-connection bit on its next use
// (SET options to defaults, temp tables dropped, transactions rolled back). If
// the next Execute lands on another connection, the first sits idle holding the
// transaction's locks.
//
// One run at a time; the owner must not overlap runs. Close is safe from any
// goroutine.
type Session struct {
	conn *sql.Conn
	spid int

	// lost is set once the session is known unusable. Atomic because Close can
	// run on another goroutine.
	lost atomic.Bool
}

// SessionState is what a query window shows of its session between runs.
type SessionState struct {
	// Database is DB_NAME(): where the next run starts.
	Database string

	// TranCount is @@TRANCOUNT; non-zero means an open transaction, which
	// closing the session rolls back.
	TranCount int
}

// ErrSessionLost is what a run on a lost Session reports instead of running.
var ErrSessionLost = errors.New("the session's connection to the server was lost")

// ErrCommitUnknown is EndTransactions' answer when a COMMIT was sent and its
// outcome never learned: the server may have committed before the connection
// broke or ctx ended, or rolled back.
var ErrCommitUnknown = errors.New("could not confirm the COMMIT")

// stateReadTimeout bounds the post-run DB_NAME()/@@TRANCOUNT read, which also
// runs after a cancelled run, so can't use the run's ctx.
const stateReadTimeout = 5 * time.Second

// stateQuery reads a session's state; @@SPID is only needed by Open.
const stateQuery = "SELECT @@SPID, DB_NAME(), @@TRANCOUNT"

// openQuery is Open's first batch: SSMS's ARITHABORT ON, then the state read.
// go-mssqldb logs in with it OFF (@@OPTIONS 5432 against SSMS's 5496). Results
// match either way, but set_options keys the plan cache, so OFF compiles and
// caches a different plan from SSMS's for the same query (docs/decisions.md).
const openQuery = "SET ARITHABORT ON; " + stateQuery

// Open checks a connection out of db for the Session's exclusive use, in
// database if non-empty, and reads its SPID and state. The connection is never
// returned to db; Close discards it. A dead pooled connection is retried (see
// gosmo.AcquireConn).
func Open(ctx context.Context, db *sql.DB, database string) (*Session, SessionState, error) {
	pc, err := gosmo.AcquireConn(ctx, db, database)
	if err != nil {
		return nil, SessionState{}, err
	}
	// Never pc.Release: a session's connection is always discarded (Close).
	s := &Session{conn: pc.Conn}
	var st SessionState
	err = s.conn.QueryRowContext(ctx, openQuery).Scan(&s.spid, &st.Database, &st.TranCount)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		s.Close()
		return nil, SessionState{}, err
	}
	return s, st, nil
}

// SPID is @@SPID, which SSMS shows in brackets after the login.
func (s *Session) SPID() int { return s.spid }

// Lost reports whether the session is known unusable; only a run or Close finds
// out.
func (s *Session) Lost() bool { return s.lost.Load() }

// Execute is the package-level Execute on this session, without USE: the script
// runs wherever the session is.
func (s *Session) Execute(ctx context.Context, script string, opts ...Option) *Result {
	return s.execute(ctx, script, planCaptureNone, nil, opts...)
}

// ExecuteWithPlan is Execute under SET STATISTICS XML ON, returning each
// executed statement's actual plan in Result.PlanXML.
func (s *Session) ExecuteWithPlan(ctx context.Context, script string, opts ...Option) *Result {
	return s.execute(ctx, script, planCaptureActual, nil, opts...)
}

// ExecuteEstimatedPlan runs under SET SHOWPLAN_XML ON: SQL Server compiles
// each GO batch and returns its estimated plan in Result.PlanXML without
// executing it, as SSMS's "Display Estimated Execution Plan".
func (s *Session) ExecuteEstimatedPlan(ctx context.Context, script string, opts ...Option) *Result {
	return s.execute(ctx, script, planCaptureEstimated, nil, opts...)
}

// ExecuteToSink is Execute streaming every row to sink; Result.Sets comes back
// empty. Per-set row counts go to Messages and the total to RowsWritten.
func (s *Session) ExecuteToSink(ctx context.Context, script string, sink RowSink, opts ...Option) *Result {
	return s.execute(ctx, script, planCaptureNone, sink, opts...)
}

// ExecuteToSinkWithPlan is ExecuteToSink under mode's plan capture: rows stream
// to sink and the plans go to Result.PlanXML, never through sink. Under
// gosmo.PlanEstimated nothing runs, so sink sees no set at all. Unlike
// ExecuteWithPlan it retains no rows, so a large result costs no memory.
func (s *Session) ExecuteToSinkWithPlan(ctx context.Context, script string, mode gosmo.PlanMode, sink RowSink, opts ...Option) *Result {
	return s.execute(ctx, script, mode, sink, opts...)
}

func (s *Session) execute(ctx context.Context, script string, capture planCapture, sink RowSink, opts ...Option) *Result {
	start := time.Now()
	r := newRun(opts)
	res := r.res
	defer func() { res.Elapsed = time.Since(start) }()

	if s.lost.Load() {
		res.addError(ErrSessionLost)
		res.SessionLost = true
		return res
	}

	ran, cleanupErr := runScript(ctx, s.conn, script, capture, sink, r)
	if cleanupErr != nil {
		// Nothing resets this connection, so a SHOWPLAN_XML left on would make
		// every later run a plan fetch. The session has to go.
		res.addError(cleanupErr)
		s.markLost()
	}
	if ran && ctx.Err() != nil {
		res.Messages = append(res.Messages, cancelledMessage)
	}

	// After runScript's deferred SET ... OFF: under SHOWPLAN_XML the read would
	// return a showplan document.
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stateReadTimeout)
	defer cancel()
	if st, err := s.readState(sctx); err == nil {
		res.State = &st
		res.Database = st.Database
	}

	if ran && ctx.Err() == nil && r.shouldReportSuccess(capture) {
		res.addNotice("Commands completed successfully.")
	}
	if !s.alive() {
		s.markLost()
	}
	if s.lost.Load() {
		res.SessionLost = true
		res.State = nil
	}
	return res
}

// ReadState reads the session's database and transaction count now, running
// nothing else: how an owner whose last run came back without a State learns
// whether the session holds a transaction, rather than assuming the count from
// before that run still stands (it doesn't: the run may have opened one). Never
// re-runs anything of the owner's. Not concurrently with a run.
func (s *Session) ReadState(ctx context.Context) (SessionState, error) {
	if s.lost.Load() {
		return SessionState{}, ErrSessionLost
	}
	st, err := s.readState(ctx)
	if err != nil && !s.alive() {
		s.markLost()
	}
	return st, err
}

// readState reads the session's database and transaction count. No row (SET
// NOEXEC ON, SET PARSEONLY ON) is sql.ErrNoRows, an error like any other.
func (s *Session) readState(ctx context.Context) (SessionState, error) {
	var spid int
	var st SessionState
	err := s.conn.QueryRowContext(ctx, stateQuery).Scan(&spid, &st.Database, &st.TranCount)
	if err == nil {
		err = ctx.Err()
	}
	return st, err
}

// EndTransactions commits or rolls back every open transaction, as closing a
// query window does after the "commit these transactions?" prompt. Nested BEGIN
// TRANs need one COMMIT each; the loop is bounded by the starting count, so a
// failing COMMIT ends it with the error.
//
// A commit is confirmed by re-reading @@TRANCOUNT, and fails unless that read
// answers zero: under SET NOEXEC ON or SET PARSEONLY ON the loop is compiled,
// not run, and returns no error, so the work the caller asked to keep would be
// rolled back by the session's end. The session's NOEXEC is left as the user set
// it. A rollback needs no check: ending the session rolls back anyway.
//
// A COMMIT that was sent and got no answer is an ErrCommitUnknown.
func (s *Session) EndTransactions(ctx context.Context, commit bool) error {
	if s.lost.Load() {
		return ErrSessionLost
	}
	stmt := "IF @@TRANCOUNT > 0 ROLLBACK TRANSACTION"
	if commit {
		stmt = "DECLARE @n int = @@TRANCOUNT\n" +
			"WHILE @n > 0 AND @@TRANCOUNT > 0\n" +
			"BEGIN\n" +
			"    COMMIT TRANSACTION\n" +
			"    SET @n -= 1\n" +
			"END"
	}
	_, err := s.conn.ExecContext(ctx, stmt)
	ended := ctx.Err() != nil
	confirming := err == nil && commit
	if confirming {
		err = s.confirmCommitted(ctx)
	}
	if !s.alive() {
		s.markLost()
	}
	if commit && !confirming && commitUnanswered(err, s.lost.Load(), ended) {
		return fmt.Errorf("%w: %w", ErrCommitUnknown, err)
	}
	return err
}

// commitUnanswered reports whether err, from sending the COMMIT, leaves its
// outcome open: the session broke, or ctx ended before the answer. Not when the
// driver says it never sent it (ErrBadConn), nor when a session that is still
// there got the server's refusal.
func commitUnanswered(err error, lost, ended bool) bool {
	if err == nil || errors.Is(err, driver.ErrBadConn) {
		return false
	}
	if lost {
		return true
	}
	_, refused := gosmo.AsSQLError(err)
	return ended && !refused
}

// confirmCommitted reads @@TRANCOUNT after EndTransactions' COMMIT loop: an
// error unless the read answers zero, an ErrCommitUnknown when it fails. Detached from ctx, as execute's state read
// is, so a commit that landed just before ctx's deadline is still confirmed.
func (s *Session) confirmCommitted(ctx context.Context) error {
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stateReadTimeout)
	defer cancel()
	st, err := s.readState(sctx)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return errors.New("the COMMIT did not run: the session returned no transaction count, " +
			"as it does under SET NOEXEC ON or SET PARSEONLY ON; switch that off and commit again")
	case err != nil:
		return fmt.Errorf("%w: reading @@TRANCOUNT failed: %w", ErrCommitUnknown, err)
	case st.TranCount != 0:
		return fmt.Errorf("@@TRANCOUNT is still %d after the COMMIT", st.TranCount)
	}
	return nil
}

// alive reports whether the driver considers the connection usable (go-mssqldb
// clears connectionGood on I/O or protocol failure, killed session, failover).
// A connection database/sql already closed reports sql.ErrConnDone.
func (s *Session) alive() bool {
	return s.conn.Raw(func(dc any) error {
		if v, ok := dc.(driver.Validator); ok && !v.IsValid() {
			return driver.ErrBadConn
		}
		return nil
	}) == nil
}

func (s *Session) markLost() { s.lost.Store(true) }

// Close ends the session. The connection is discarded, not pooled: pooled, it
// would sit idle holding the open transaction's locks; discarded, the server
// rolls it back. Close waits for an in-flight run, so cancel it first and call it
// off the UI goroutine if needed. Idempotent.
func (s *Session) Close() {
	s.markLost()
	gosmo.DiscardConn(s.conn)
}
