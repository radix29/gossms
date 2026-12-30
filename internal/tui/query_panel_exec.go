package tui

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/radix29/gokit/textenc"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/gossms/internal/tui/planview"
	"github.com/radix29/tuikit/controls"
)

// Execute runs the query against the connected server: the selected text if the
// editor has a selection, otherwise the whole content. Query > Execute and F5
// both call it.
//
// Every run entry point closes the completion popup first: running is never a
// completion gesture, and a "Loading suggestions..." placeholder left open
// across the run outlives its reason.
func (p *QueryPanel) Execute() {
	p.editor.CloseCompletion()
	p.runQuery(p.scriptToRun())
}

// executeGenerated never runs an edit or selection made while connecting.
func (p *QueryPanel) executeGenerated(text string) {
	if p.editor.Text() != text {
		return
	}
	if p.resultsMode == ResultsModeFile {
		a := p.app
		a.modals.Sync()
		if !a.panels.Focused() || a.panels.ActivePanel() != p || a.overlaySnapshot() != (overlayStack{}) {
			return // A deferred file prompt must not take over a newer UI context.
		}
	}
	p.editor.CloseCompletion()
	p.runQuery(p.forServer(text), 0)
}

// scriptToRun returns what Execute and the estimated plan run: the selected text
// if there is a selection, otherwise the whole content, with the 0-based editor
// line it starts on (query.WithLineOffset), so error lines match the editor's.
func (p *QueryPanel) scriptToRun() (script string, firstLine int) {
	if sel := p.editor.SelectionText(); sel != "" {
		return p.forServer(sel), p.editor.SelectionTopRow()
	}
	return p.forServer(p.editor.Text()), 0
}

// forServer writes the editor's LF-separated text with the line ending of the
// file the panel was opened from, as Save writes it: tuikit's editor folds
// every line end to LF on load, and a CRLF file sent as LF would store LF in
// a literal spanning lines and in a module's definition, where SSMS (and
// `gossms query run`, which sends a script as read) stores the file's CRLF. A
// panel with no file sends LF, what it saves. Error lines are unaffected for
// LF and CRLF (sqltext counts a CRLF as one line, as the server does); in a
// CR-only file the server sees one line per batch, the trade
// sqltext.Batch.StartLine records.
func (p *QueryPanel) forServer(text string) string {
	return textenc.WithEOL(text, p.fileEOL)
}

// ExecuteSelection runs only the editor's selected text, setting a status message
// and nothing else when there is no selection (unlike Execute, which falls back
// to the whole script).
func (p *QueryPanel) ExecuteSelection() {
	p.editor.CloseCompletion()
	if sel := p.editor.SelectionText(); sel != "" {
		p.runQuery(p.forServer(sel), p.editor.SelectionTopRow())
		return
	}
	p.app.setStatus("No selection to execute")
}

// cancellable reports whether CancelExecution would cancel something: a run is
// in flight and it is not endTransactions' COMMIT or ROLLBACK. Cancel Executing
// Query and Stop Execution are enabled by it.
func (p *QueryPanel) cancellable() bool { return p.executing && p.ending == "" }

// CancelExecution cancels the in-flight query, if one is running. A COMMIT or
// ROLLBACK from endTransactions holds the latch with no cancel: an attention
// mid-COMMIT would leave its outcome unknown, so it is said to be unstoppable
// rather than absent.
func (p *QueryPanel) CancelExecution() {
	if p.executing && p.ending != "" {
		p.app.setStatus(p.ending + " open transactions — this cannot be stopped")
	} else if p.executing && p.cancel != nil {
		p.cancel()
		p.app.setStatus("Cancelling query...")
	} else {
		p.app.setStatus("No query is currently executing")
	}
}

// Reconnect re-dials this panel's connection with the same server and login, in
// the database it is currently in (connectForQueryPanel): the escape hatch for a
// connection dropped by an idle timeout, a killed session or a failover. A no-op
// if the panel was never connected (no Opts to redial with).
//
// The new connection brings a new session, so everything the old one held (temp
// tables, SET options, an open transaction) is gone, and the status bar says so.
// An open transaction is offered for commit first, as closing the panel does;
// nothing is re-run on the new session.
//
// p.conn is left as the now-closed old connection rather than nilled:
// connectForQueryPanel reads only its Opts, and keeping it non-nil after a failed
// redial leaves the panel like any with a dropped connection: isConnected false,
// Reconnect enabled, Opts there to retry.
func (p *QueryPanel) Reconnect() {
	if p.conn == nil {
		p.app.setStatus("Nothing to reconnect — this query window was never connected")
		return
	}
	if p.executing {
		p.app.setStatus("Cannot reconnect while a query is executing")
		return
	}
	if p.connectingTo != "" {
		p.app.setStatus(p.notConnectedMessage())
		return
	}
	p.app.confirmOpenTransactions(p, "reconnecting", func() {
		old := p.conn
		p.closeConnection()
		p.app.connectForQueryPanel(p, old, p.database, func() {
			p.app.setStatus(fmt.Sprintf("Reconnected to %s — new session (SPID %d); the previous session's temp tables, SET options and transactions are gone",
				old.Opts.Server, p.session.SPID()))
		})
	})
}

// reconnectLost is Options' AutoReconnect for a lost session: it dials a new
// session at once, as Reconnect does, with nothing re-run on it. res is the lost
// run's result, nil outside a run, and its Messages say how the dial went while it
// is still the one the panel shows; the status bar says so either way. A failed
// dial leaves the panel disconnected; a run's Messages point at Query > Reconnect.
func (p *QueryPanel) reconnectLost(res *query.Result,
	dial func(context.Context, config.Connection, db.Role) (*db.ServerConn, error)) {
	old := p.conn
	shown := func() bool { return res != nil && p.result == res }
	note := func(m query.Message) {
		if !shown() {
			return
		}
		res.Messages = append(res.Messages, m)
		if p.onMessagesTab() {
			p.setMessages(res.Messages)
		}
	}
	p.app.connectForQueryPanelUsing(p, old, p.database,
		func(err error) bool {
			if err != nil {
				note(query.Message{Text: "Reconnecting failed: " + firstErrorLine(err.Error()) +
					"; use Query > Reconnect to try again.", IsError: true})
			}
			// Without the run's Messages on show (outside a run, or a USE, which
			// keeps the last results) the dial's own Connection Error alert says so,
			// unless it would replace one still being read (a COMMIT's "check the
			// data"), which leaves the status bar to.
			return err == nil || !shown() && !p.app.alertDialog().Visible()
		},
		func() {
			note(query.Message{Text: fmt.Sprintf("Reconnected to %s with a new session (SPID %d) in %s. "+
				"The previous session's temp tables, SET options and any open transaction are gone.",
				old.Opts.Server, p.session.SPID(), p.database)})
			p.app.setStatus(fmt.Sprintf("Reconnected (SPID %d) — temp tables, SET options, transaction lost",
				p.session.SPID()))
		}, dial)
}

// connected reports whether the panel can run anything: an open connection and
// the session taken from it. connectForQueryPanel sets both and closeConnection
// clears both, but only the pair is what a run needs.
func (p *QueryPanel) connected() bool {
	return p.app.isConnected(p.conn) && p.session != nil
}

// connecting reports whether a dial for this panel is still in flight; run
// commands are greyed while it is.
func (p *QueryPanel) connecting() bool { return p.connectingTo != "" }

// Close cancels an in-flight query or plan fetch and ends the panel's session and
// connection (layout.Disposable). Called from App.closePanelAt.
func (p *QueryPanel) Close() {
	p.connectRun.Abandon()
	p.connectingTo, p.connectingDB = "", ""
	if p.executing && p.cancel != nil {
		p.cancel()
	}
	p.stopLiveStats()
	p.textRun.Cancel()
	p.sortRun.Abandon()
	p.formatRun.Abandon()
	p.formatJob = nil
	p.nameMarks.run.Abandon()
	p.closeConnection()
}

// closeConnection ends the panel's session and closes its connection, for a panel
// closing, reconnecting or finding its session lost. The session is closed off
// the UI goroutine: query.Session.Close waits for a run still unwinding from a
// cancel, and closing p.conn cancels that run's context.
func (p *QueryPanel) closeConnection() {
	if s := p.session; s != nil {
		p.session = nil
		p.app.safego("closing a query session", s.Close)
	}
	if p.conn != nil {
		p.conn.Close()
	}
	p.tranCount, p.tranUnknown = 0, false
}

// endTransactionsTimeout bounds the COMMIT or ROLLBACK a close/reconnect/quit
// prompt or the Query menu issues.
const endTransactionsTimeout = 30 * time.Second

// endTransactions commits or rolls back the session's open transactions in the
// background, then runs then on the UI goroutine, unless a commit failed: that
// leaves the panel open with the transaction and an alert, since then would close
// the session and roll back the work the user asked to keep. A commit that failed
// because the session was lost leaves the panel open too, but disconnected, saying
// the server rolled the work back, or to check the data when the COMMIT went
// unanswered (query.ErrCommitUnknown). A failed rollback goes on to then regardless
// (ending the session rolls back anyway).
//
// A nil then is the Query menu's Commit or Rollback: the session goes on, so a
// rollback is confirmed by re-reading the state and its failure is alerted too.
//
// The run latch is held throughout, so nothing else reaches the session.
func (p *QueryPanel) endTransactions(commit bool, then func()) {
	sess := p.session
	serverCtx := p.conn.Server.Context()
	ctx, cancel := context.WithTimeout(serverCtx, endTransactionsTimeout)
	verb := "Rolling back"
	if commit {
		verb = "Committing"
	}
	p.executing, p.ending = true, verb
	p.execStart = time.Now()
	p.app.setStatus(fmt.Sprintf("%s open transactions in %s...", verb, p.Title()))
	p.app.safegoRepair("ending a query window's transactions", p.execPanicked, func() {
		defer cancel()
		err := sess.EndTransactions(ctx, commit)
		var st query.SessionState
		var stErr error
		if (err != nil && commit || then == nil) && !sess.Lost() {
			// What the panel shows from here: a failed COMMIT can still have ended the
			// transaction, and a ROLLBACK can have been compiled, not run (NOEXEC). Not on
			// ctx, whose deadline may be what failed it.
			sctx, scancel := context.WithTimeout(serverCtx, transactionCheckTimeout)
			defer scancel()
			st, stErr = sess.ReadState(sctx)
			if err == nil && errors.Is(stErr, sql.ErrNoRows) {
				err = errors.New("it did not run: the session returned no transaction count, " +
					"as it does under SET NOEXEC ON or SET PARSEONLY ON; switch that off and try again")
			} else if err == nil && stErr != nil {
				err = fmt.Errorf("could not confirm it: reading @@TRANCOUNT failed: %w", stErr)
			} else if err == nil && st.TranCount > 0 {
				err = fmt.Errorf("@@TRANCOUNT is still %d", st.TranCount)
			}
		}
		p.app.postAndWake(func() {
			p.executing, p.ending = false, ""
			if err != nil && (commit || then == nil) {
				p.endTransactionsFailed(sess, commit, then == nil, st, stErr, err)
				return
			}
			p.tranCount, p.tranUnknown = 0, false
			done := "Rolled back"
			if commit {
				done = "Committed"
			}
			p.app.setStatus(fmt.Sprintf("%s the open transactions in %s", done, p.Title()))
			if then != nil {
				then()
			}
		})
	})
}

// endTransactionsFailed reports a COMMIT or ROLLBACK that failed with err and
// left the window open, and takes in the state st read after it (stErr when that
// read failed too). menu is the Query menu's Commit or Rollback, not a close's.
func (p *QueryPanel) endTransactionsFailed(sess *query.Session, commit, menu bool, st query.SessionState, stErr, err error) {
	title, noun, past := "Rollback Failed", "Rollback", "rolled back"
	if commit {
		title, noun, past = "Commit Failed", "Commit", "committed"
	}
	failed := "could not be " + past
	unknown := errors.Is(err, query.ErrCommitUnknown)
	if unknown {
		failed = "may not have been committed"
	}
	if p.session != sess {
		// Closed meanwhile, which ended the session: there is no window to deal with it in.
		p.app.setStatus(fmt.Sprintf("%s was closed — its open transactions %s", p.Title(), failed))
		return
	}
	alert := func(rest string) {
		p.app.alertDialog().ShowAlert(title,
			fmt.Sprintf("The open transactions in %s %s: %v\n\n%s", p.Title(), failed, err, rest))
	}
	const checkData = "the transactions may have been committed or rolled back: check the data."
	if sess.Lost() {
		// The connection went with the statement: there is nothing left to retry, and the
		// panel shows as disconnected like any run that lost its session. The server rolled
		// the transaction back, unless what was lost is the answer to a COMMIT. Only
		// the Query menu's dials a new session; a close or quit ends the window's anyway.
		p.closeConnection()
		next := " The window was left open; use Query > Reconnect to start a new session."
		if menu && p.app.cfg.AutoReconnect {
			p.reconnectLost(nil, db.Connect)
			next = " A new session is being opened in the window (if that fails, use Query > Reconnect); the old one's temp tables and SET options are gone."
		} else {
			p.app.setStatus("Connection lost — the session's state is gone; use Query > Reconnect")
		}
		fate := "and the server rolled the transactions back."
		if unknown {
			title, fate = "Commit Not Confirmed", "so "+checkData
		}
		alert("The connection to the server was lost, " + fate + next)
		return
	}
	p.app.setStatus(noun + " failed — " + p.Title() + " was left open")
	if stErr != nil {
		p.tranUnknown = true
		alert("The window was left open; the transaction may still be there to deal with.")
		return
	}
	p.tranCount, p.tranUnknown = st.TranCount, false
	if st.TranCount == 0 && unknown {
		title = "Commit Not Confirmed"
		alert("The window was left open; the session has no open transaction any more, so " + checkData)
		return
	}
	if st.TranCount == 0 {
		alert("The window was left open; the session has no open transaction any more.")
		return
	}
	alert("The window was left open; the transaction is still there to deal with.")
}

// settleTransactions is the Query menu's Commit or Rollback Transaction: it ends
// every open transaction and keeps the session. An unknown count is read again
// first (recheckTransactions); one that still won't answer is acted on anyway,
// since both statements do nothing without a transaction and are confirmed.
func (p *QueryPanel) settleTransactions(commit bool) {
	if !p.hasOpenTransaction() {
		return // the session was lost, or a run started, behind the question
	}
	if !p.tranUnknown {
		p.endTransactions(commit, nil)
		return
	}
	p.recheckTransactions(func() {
		switch {
		case p.hasOpenTransaction():
			p.endTransactions(commit, nil)
		case p.connected():
			p.app.setStatus("No open transaction in " + p.Title())
		case p.app.cfg.AutoReconnect && p.app.panelHosted(p) && !p.connecting():
			// The re-check found the session lost. Only here, not when closing or
			// quitting: those end the window's session anyway.
			p.reconnectLost(nil, db.Connect)
		}
	})
}

// transactionCheckTimeout bounds recheckTransactions' state read.
const transactionCheckTimeout = 10 * time.Second

// recheckTransactions re-reads the session's @@TRANCOUNT in the background, for a
// panel whose last run's state read failed (tranUnknown), then runs then on the
// UI goroutine. Only the state query is sent: the user's script is never re-run,
// and a session that answers is never ended for having been unsure. A read that
// fails again leaves tranUnknown set, so the prompt then asks conservatively; one
// that finds the session lost closes the panel's connection like any lost run
// (the server rolled the transaction back), so there is nothing to ask.
//
// The run latch is held throughout, as endTransactions does.
func (p *QueryPanel) recheckTransactions(then func()) {
	sess := p.session
	ctx, cancel := context.WithTimeout(p.conn.Server.Context(), transactionCheckTimeout)
	p.executing, p.ending = true, "Checking"
	p.execStart = time.Now()
	p.app.setStatus(fmt.Sprintf("Checking open transactions in %s...", p.Title()))
	p.app.safegoRepair("checking a query window's transactions", p.execPanicked, func() {
		defer cancel()
		st, err := sess.ReadState(ctx)
		p.app.postAndWake(func() {
			p.executing, p.ending = false, ""
			switch {
			case p.session != sess:
				// Closed or reconnected meanwhile; nothing of sess's is the panel's now.
			case err == nil:
				p.tranCount, p.tranUnknown = st.TranCount, false
				p.database = st.Database
			case sess.Lost():
				p.closeConnection()
				p.app.setStatus("Connection lost — the session's state is gone; use Query > Reconnect")
			}
			then()
		})
	})
}

// clearResultData releases query rows and derived views/runs without replacing
// the plan control, which an estimated-plan result reuses.
func (p *QueryPanel) clearResultData() {
	p.result = nil
	p.results.SetData(nil, nil)
	p.resultsText.SetText("")
	// The previous result's text rendering is dead weight from here (a million-row
	// one is hundreds of megabytes of runes), as is any run still formatting it.
	p.textRun.Abandon()
	p.textMemo.key, p.textMemo.lines = textKey{}, nil
	p.sortRun.Abandon()
	p.sortRunKey = sortRunKey{}
	p.sorts = resultSorts{}
}

// clearResults empties the results area before a new run so the previous run's
// grid, tabs, messages and plan don't look current. setResult repopulates it.
func (p *QueryPanel) clearResults() {
	p.clearResultData()
	p.planView = nil
	p.messages.SetText("")
	p.messageErrorLines = nil
	p.messageLines = nil
	p.bindResultTabs(0)
}

// runQuery is the shared execution path for Execute and Execute Selection; GO
// batch splitting, result sets and the message stream are in internal/query.
//
// In Results To File mode it asks for the destination first, then runs through
// query.Session.ExecuteToSink, streaming rows to the file as they are scanned.
// firstLine is the 0-based editor line queryText starts on (scriptToRun).
//
// With Options' "Confirm destructive statements" on, a script holding one is
// asked about before either (confirmDestructive).
func (p *QueryPanel) runQuery(queryText string, firstLine int) {
	if p.runRefused(queryText, func() { p.runQuery(queryText, firstLine) }) {
		return
	}
	p.confirmDestructive(queryText, firstLine, func() { p.runConfirmed(queryText, firstLine) })
}

// runConfirmed is runQuery past its checks and its question.
func (p *QueryPanel) runConfirmed(queryText string, firstLine int) {
	// Snapshotted here rather than read inside the closures below: the Query menu can
	// switch modes while the save dialog is open or the query is running. See
	// QueryPanel.runMode.
	p.runMode = p.resultsMode

	if p.runMode == ResultsModeFile {
		// The destination must exist before the first row is scanned, so the prompt comes
		// first and the run starts from its callback. Cancelling runs nothing, and the
		// panel keeps its previous results.
		sess, database := p.session, p.database
		p.promptResultsFile(func(path string) {
			if p.executing {
				p.app.setStatus("A query is already executing in this panel")
				return
			}
			// Re-checked rather than carried over: the
			// connection isn't frozen behind the save dialog, and a disconnect between opening and
			// confirming would start a run on a session that is gone.
			if !p.connected() {
				p.app.setStatus(p.notConnectedMessage())
				return
			}
			// A desktop picker leaves the panel usable: a DELETE confirmed for one
			// database ran in the one switched to under it, or on another server.
			if p.session != sess {
				p.app.setStatus("Not executed — this window's connection changed while the file was being chosen")
				return
			}
			if p.database != database {
				p.app.setStatus(fmt.Sprintf("Not executed — this window's database changed from %s to %s while the file was being chosen",
					database, p.database))
				return
			}
			// Set again: a run started under the picker in another results mode has
			// replaced it. Only now, as a refusal leaves that run's results on screen.
			p.runMode = ResultsModeFile
			p.startRun(queryText, firstLine, path)
		})
		return
	}
	p.startRun(queryText, firstLine, "")
}

// runRefused applies the checks every run entry point opens with (something to
// run, a connection, no run in flight), reporting the first that fails and whether
// one did.
//
// With no connection (and none on the way) it opens the Connect dialog for this
// window, pre-filled with its previous connection, and calls retry once that
// connects: the run the user asked for, not a re-read of the editor. The dialog
// stands between a lost session and the new one, so nothing runs on a fresh
// session the user didn't connect.
func (p *QueryPanel) runRefused(queryText string, retry func()) bool {
	switch {
	case queryText == "":
		p.resultsNotice = "No query to execute"
	case !p.connected():
		p.resultsNotice = p.notConnectedMessage()
		if p.connectingTo == "" && !p.executing {
			p.results.SetData([]string{"Message"}, [][]string{{"No active connection"}})
			p.app.connectDialog().ShowForQueryPanel(p, retry)
		}
	case p.executing:
		p.app.setStatus("A query is already executing in this panel")
	default:
		return false
	}
	if p.resultsNotice != "" {
		p.showResultsPane() // the notice is drawn on the results status line
	}
	return true
}

// lossyRunMessage closes the Messages pane of a run that sent the server the
// U+FFFD standing for a byte the file's decoder could not read (fileLossy).
const lossyRunMessage = "The file is not valid UTF-8: the characters that could not be read were sent as \uFFFD. " +
	"File > Reopen as Windows-1252 may read them."

// actualPlanSupported reports whether this window's connection can capture an
// actual plan; Fabric DW refuses SET STATISTICS XML (see App.actualPlanAvailable).
func (p *QueryPanel) actualPlanSupported() bool {
	return p.conn == nil || !p.conn.IsFabricDW()
}

// startRun executes queryText, clearing the results area first. firstLine is as
// for runQuery. exportPath is non-empty only for a Results To File run, which
// streams every row there instead of retaining it, bounded by the file rather than
// memory.
func (p *QueryPanel) startRun(queryText string, firstLine int, exportPath string) {
	p.clearResults()
	p.runText = queryText
	// Snapshot now, not read from the goroutine below: the "Include Actual Execution
	// Plan" toggle can change while it runs. Live Query Statistics rides on the actual
	// plan's profiling and has nothing to watch in a Results To File run, which
	// captures no plan.
	lossy := p.fileLossy && strings.ContainsRune(queryText, utf8.RuneError)
	planRequested := p.app.actualPlanEnabled || p.app.liveStatsEnabled
	planUnavailable := planRequested && !p.actualPlanSupported()
	capturePlan := planRequested && !planUnavailable
	live := p.app.liveStatsEnabled && capturePlan && exportPath == ""
	prog := &query.Progress{}
	// The cap is read here, so an Options change takes effect on the next run.
	opts := []query.Option{query.WithProgress(prog), query.WithLineOffset(firstLine),
		query.WithMaxRows(p.app.cfg.MaxFetchRows)}

	// Written by run on the background goroutine, read by the completion on the UI
	// goroutine; launch's postAndWake orders the two.
	var exportErr error
	var exportKept bool
	// Read here, on the UI goroutine: Options may change cfg while the run goes.
	neutralize := !p.app.cfg.ExportKeepFormulas
	run := func(ctx context.Context, sess *query.Session) *query.Result {
		switch {
		case exportPath != "":
			sink, err := newCSVSink(exportPath, neutralize)
			if err != nil {
				exportErr = err
				return &query.Result{Messages: query.ErrorMessages(err)}
			}
			res := sess.ExecuteToSink(ctx, queryText, sink, opts...)
			// ctx is read while still live (launch cancels it only after run returns).
			exportKept, exportErr = sink.finish(ctx.Err() != nil, res)
			return res
		case capturePlan:
			return sess.ExecuteWithPlan(ctx, queryText, opts...)
		default:
			return sess.Execute(ctx, queryText, opts...)
		}
	}
	p.launch("query execution", "Executing query...", prog, run, func(res *query.Result, cancelled bool) {
		if planUnavailable && exportPath == "" {
			res.Messages = append(res.Messages, query.Message{Text: fabricActualPlanUnavailable})
		}
		if lossy {
			res.Messages = append(res.Messages, query.Message{Text: lossyRunMessage})
		}
		p.setRunResult(res, cancelled)
		if exportPath != "" {
			p.reportExport(res, exportPath, res.RowsWritten, exportKept, exportErr)
		}
	})
	if live {
		p.startLiveStats(p.execDone)
	}
}

// launch starts run on the panel's session in the background: the one run-start
// path Execute, Results To File and the estimated plan share. It holds the
// single-flight latch, the cancel func Stop Execution reaches and the
// elapsed-time ticker for the run's duration, repairs all three after a panic,
// and, once run returns, takes in what the run says about the session before
// finish installs the result on the UI goroutine.
//
// finish runs only for a panel still hosted; a closed one gets the status bar told
// instead (finish normally replaces the "Executing..." status). prog is the run's
// live row counter, nil for a run that scans no rows.
func (p *QueryPanel) launch(what, status string, prog *query.Progress,
	run func(context.Context, *query.Session) *query.Result,
	finish func(res *query.Result, cancelled bool)) {
	p.resultsNotice = ""
	p.showResultsPane()
	p.launchSession(what, status, prog, run, finish)
}

// launchSession also serves database context changes, which keep the previous
// query's results and whether its results pane was shown.
func (p *QueryPanel) launchSession(what, status string, prog *query.Progress,
	run func(context.Context, *query.Session) *query.Result,
	finish func(res *query.Result, cancelled bool)) {
	// Snapshotted: closeConnection and connectForQueryPanel replace both on the UI
	// goroutine while the run is in flight.
	sess := p.session
	ctx, cancel := context.WithCancel(p.conn.Server.Context())
	p.cancel = cancel
	p.executing = true
	p.execStart = time.Now()
	p.progress = prog
	p.app.setStatus(status)

	done := make(chan struct{})
	p.execDone = done
	p.app.animateUntil("the query elapsed-time timer", time.Second, done)

	p.app.safegoRepair(what, p.execPanicked, func() {
		// Both on every exit, not just the normal one: a panic past them leaks ctx and
		// leaves the animateUntil ticker waking the event loop once a second for the life
		// of the process.
		defer cancel()
		defer close(done)

		res := run(ctx, sess)
		// cancelled must be read while ctx is still live: the deferred cancel() sets
		// ctx.Err() itself, so reading it later is always true.
		cancelled := ctx.Err() != nil
		p.app.postAndWake(func() {
			p.executing = false
			p.cancel = nil
			p.progress = nil
			if !p.app.panelHosted(p) {
				// A file export already under way has been written and closed regardless.
				p.app.setStatus(closedPanelResultStatus(p.Title(), cancelled))
				return
			}
			hadTran := p.tranCount > 0
			lost := p.noteSessionState(res)
			finish(res, cancelled)
			switch {
			case lost && p.app.cfg.AutoReconnect:
				p.reconnectLost(res, db.Connect)
			case lost:
				p.app.setStatus("Connection lost — the session's state is gone; use Query > Reconnect")
			case !hadTran && p.tranCount > 0:
				// First, so a narrow status bar cuts the run's summary and not this.
				p.app.setStatus("Transaction left open — " + p.app.statusText)
			}
		})
	})
}

// sessionLostMessage starts the Messages line of a run that lost its session;
// noteSessionState ends it with the way on. The statement in flight, a COMMIT
// too, may have ended unheard.
const sessionLostMessage = "The connection to the server was lost; the statement that was running may have finished. This session's temp tables, " +
	"SET options and any open transaction are gone; "

// noteSessionState takes in what a finished run says about the session, reporting
// whether it was lost. A lost session takes the panel's connection with it, so the
// panel shows as disconnected and Query > Reconnect is the way on, never a silent
// re-dial, which would carry on as if the temp tables and transaction were still
// there. Options' AutoReconnect dials at once instead (reconnectLost), saying so.
func (p *QueryPanel) noteSessionState(res *query.Result) (lost bool) {
	if res.SessionLost {
		p.closeConnection()
		text := sessionLostMessage + "use Query > Reconnect to start a new session."
		if p.app.cfg.AutoReconnect {
			text = sessionLostMessage + "reconnecting with a new session (the statement is not run again)..."
		}
		res.Messages = append(res.Messages, query.Message{Text: text, IsError: true})
		return true
	}
	if res.State != nil {
		p.tranCount, p.tranUnknown = res.State.TranCount, false
	} else {
		// Not "unchanged": the run may have opened a transaction.
		p.tranUnknown = true
	}
	return false
}

// closedPanelResultStatus is what the status bar says once a query whose panel
// was closed mid-flight returns. closePanelAt cancels the context on the way out,
// so this is normally the cancelled wording.
func closedPanelResultStatus(title string, cancelled bool) string {
	if cancelled {
		return fmt.Sprintf("%s was closed — its query was cancelled", title)
	}
	return fmt.Sprintf("%s was closed — its query finished, results discarded", title)
}

// execPanicked releases the single-flight latch after a panic on an execute,
// estimated-plan or endTransactions goroutine (the App.safegoRepair step for
// all three). Otherwise p.executing stays set for the panel's lifetime and every
// later Execute is refused; a stale p.ending would make every later Cancel say
// the run cannot be stopped. No seq guard, unlike LogViewer.readPanicked: p.executing itself stops
// a second run starting.
func (p *QueryPanel) execPanicked() {
	p.stopLiveStats()
	p.executing = false
	p.ending = ""
	p.cancel = nil
	p.progress = nil
	p.resultsNotice = "Execution stopped unexpectedly — see the log for details."
}

// setResult installs a finished execution: picks the initial tab (the first grid,
// or Messages when there are no grids or the run had errors, as SSMS does), makes
// room for the tab bar, and renders.
func (p *QueryPanel) setResult(res *query.Result, cancelled bool) {
	// A mid-script "USE otherdb" changes the session's database out from under
	// p.database. res.Database, read off the same connection right after the script
	// ran, is the source of truth from here, keeping the connection-info bar and the
	// next Execute's own USE in sync.
	if res.Database != "" {
		p.database = res.Database
	}
	// Folded into res.Messages once here rather than at render time: the Messages tab
	// is re-rendered on every tab switch, so appending there would repeat the block
	// on each visit.
	if p.app.metaEnabled {
		if meta := columnMetaMessages(res.Sets); len(meta) > 0 {
			if len(res.Messages) > 0 {
				res.Messages = append(res.Messages, query.Message{Text: ""})
			}
			res.Messages = append(res.Messages, meta...)
		}
	}
	p.result = res
	p.showResultsPane()
	p.setResultPlan(res)
	selected := 0
	if len(res.Sets) == 0 || res.HasErrors() {
		selected = p.messagesTabIndex() // wherever it now sits
	}
	p.bindResultTabs(selected)

	elapsed := res.Elapsed.Round(time.Millisecond)
	switch {
	case cancelled:
		p.app.setStatus("Query cancelled")
	case res.HasErrors():
		p.app.setStatus(fmt.Sprintf("Query completed with errors in %v — see Messages", elapsed))
	default:
		p.app.setStatus(fmt.Sprintf("Query completed in %v — %d row(s), %d message(s)",
			elapsed, res.TotalRows(), len(res.Messages)))
	}
}

// newPlanView builds a PlanView wired into this panel's status bar and its
// Execution Plan tab's "[ Expand ]" button, shared by setResultPlan and
// setEstimatedPlan.
func (p *QueryPanel) newPlanView() *planview.PlanView {
	v := planview.New()
	v.SetFrameBottom(false) // above the results status row, not the frame
	v.OnStatus = func(msg string) { p.app.setStatus(msg) }
	v.OnCopyRequest = p.app.copyWithStatus
	v.OnMissingIndex = func(script string) { p.app.openQueryWithText(p.conn, p.database, script) }
	v.OnExpand = func() {
		if plan := v.Plan(); plan != nil {
			stmt, id := v.SelectedOperator()
			pp := p.app.openPlanPanel("Execution Plan — "+p.Title(), plan)
			pp.planView.SelectNode(stmt, id)
		}
	}
	v.OnContextMenu = func(x, y int, items []controls.MenuItem) { p.app.showPlanContextMenu(x, y, p, items...) }
	v.OnTextContextMenu = p.app.showClipboardMenu
	return v
}

// setResultPlan installs or clears the Execution Plan tab that rides alongside a
// normal Execute when "Include Actual Execution Plan" was on. Unlike
// setEstimatedPlan, which replaces Results/Messages entirely because it never
// runs the query, this tab sits alongside res's own Results tabs.
//
// res.PlanXML holds one complete document per statement (SET STATISTICS XML ON
// appends a showplan result set after each statement, unlike SHOWPLAN_XML ON's
// single combined document), merged with showplan.ParseAll into one Plan.
// PlanView's statement selector steps through them.
func (p *QueryPanel) setResultPlan(res *query.Result) {
	if len(res.PlanXML) == 0 {
		p.planView = nil
		return
	}
	plan, err := showplan.ParseAll(res.PlanXML)
	if err != nil {
		p.planView = nil
		res.Messages = append(res.Messages, query.ErrorMessages(err)...)
		return
	}
	if p.planView == nil {
		p.planView = p.newPlanView()
	}
	p.planView.SetPlan(plan)
}
