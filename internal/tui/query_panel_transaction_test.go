package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/dialogs"
)

// transactionItem is Query > Commit Transaction or Rollback Transaction.
func transactionItem(t *testing.T, a *App, label string) controls.MenuItem {
	t.Helper()
	return findMenuBarItem(t, a.buildMenus(), "Query", label)
}

func TestTransactionMarkInTabList(t *testing.T) {
	a := newTestApp()
	qp, _ := hostedSessionPanel(t, a, 0)
	for _, c := range []struct {
		count   int
		unknown bool
		want    string
	}{
		{0, false, "Query 1 (61) fake"},
		{2, false, "Query 1 (61) TRAN 2 fake"},
		{0, true, "Query 1 (61) TRAN ? fake"},
	} {
		qp.tranCount, qp.tranUnknown = c.count, c.unknown
		if got := qp.ListTitle(); got != c.want {
			t.Errorf("count %d, unknown %v: ListTitle = %q, want %q", c.count, c.unknown, got, c.want)
		}
	}
}

func TestTransactionMenuItemsFollowTheSession(t *testing.T) {
	a := newTestApp()
	enabled := func() bool {
		commit, rollback := transactionItem(t, a, "Commit Transaction").Enabled(), transactionItem(t, a, "Rollback Transaction").Enabled()
		if commit != rollback {
			t.Fatalf("Commit enabled = %v, Rollback enabled = %v, want them alike", commit, rollback)
		}
		return commit
	}
	if enabled() {
		t.Error("enabled with no query window")
	}
	qp, _ := hostedSessionPanel(t, a, 0)
	for _, c := range []struct {
		name string
		set  func()
		want bool
	}{
		{"none open", func() {}, false},
		{"open", func() { qp.tranCount = 1 }, true},
		{"running", func() { qp.executing = true }, false},
		{"unknown", func() { qp.executing, qp.tranCount, qp.tranUnknown = false, 0, true }, true},
		{"connecting", func() { qp.connectingTo = "other" }, false},
		{"disconnected", func() { qp.connectingTo = ""; qp.closeConnection() }, false},
	} {
		c.set()
		if got := enabled(); got != c.want {
			t.Errorf("%s: enabled = %v, want %v", c.name, got, c.want)
		}
	}
}

// Commit acts at once and Rollback asks, No first; both end every nested
// transaction, and the session goes on.
func TestTransactionMenuEndsTheTransactionAndKeepsTheSession(t *testing.T) {
	for _, c := range []struct {
		label, sent, status string
	}{
		{"Commit Transaction", "COMMIT TRANSACTION", "Committed"},
		{"Rollback Transaction", "ROLLBACK TRANSACTION", "Rolled back"},
	} {
		t.Run(c.label, func(t *testing.T) {
			a := newTestApp()
			qp, inst := hostedSessionPanel(t, a, 2)
			sess := qp.session
			item := transactionItem(t, a, c.label)
			item.Action()
			if c.label == "Rollback Transaction" {
				if !a.confirmDialog().Visible() || !strings.Contains(a.confirmDialog().Message(), "all 2 nested") {
					t.Fatalf("prompt = %q, want the rollback asked about", a.confirmDialog().Message())
				}
				answer(a, 0) // Enter straight through: No
				if qp.executing || sentStatement(inst, "TRANSACTION") {
					t.Fatal("Enter on the opening question rolled back")
				}
				item.Action()
				answer(a, 1)
			}
			drainUntil(t, a, func() bool { return !qp.executing }, "the transaction to end")
			if !sentStatement(inst, c.sent) {
				t.Errorf("statements = %q, want %s", inst.Statements(), c.sent)
			}
			if qp.session != sess || !qp.connected() || qp.tranMark() != "" {
				t.Errorf("connected = %v, mark = %q; want the same session with nothing open", qp.connected(), qp.tranMark())
			}
			if !strings.HasPrefix(a.statusText, c.status) {
				t.Errorf("status = %q, want %q", a.statusText, c.status)
			}
		})
	}
}

// A rollback that did not happen must not be reported as done: with the
// session going on, nothing else rolls the work back.
func TestMenuRollbackThatDidNotRunIsReported(t *testing.T) {
	for name, c := range map[string]struct {
		script []fakeResponse
		mark   string
	}{
		"refused":    {[]fakeResponse{{match: "ROLLBACK TRANSACTION", err: errors.New("rollback refused")}}, "TRAN 1"},
		"noexec":     {[]fakeResponse{stateEmpty}, "TRAN ?"},
		"still open": {[]fakeResponse{{match: "ROLLBACK TRANSACTION"}}, "TRAN 1"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newTestApp()
			installDialog(a, dialogs.NewAlertDialog())
			qp, inst := hostedSessionPanel(t, a, 1)
			inst.Rescript(c.script)
			qp.settleTransactions(false)
			drainUntil(t, a, func() bool { return !qp.executing }, "the rollback to come back")
			if !a.alertDialog().Visible() || !strings.Contains(a.alertDialog().Message(), "could not be rolled back") {
				t.Errorf("alert = %q, want the failed rollback reported", a.alertDialog().Message())
			}
			if name == "noexec" && !strings.Contains(a.alertDialog().Message(), "SET NOEXEC ON") {
				t.Errorf("alert = %q, want the cause named", a.alertDialog().Message())
			}
			if qp.tranMark() != c.mark || strings.HasPrefix(a.statusText, "Rolled back") {
				t.Errorf("mark = %q, status = %q; want %q and no claim of a rollback", qp.tranMark(), a.statusText, c.mark)
			}
		})
	}
}

// A COMMIT can fail and still end the transaction (a validation error at commit
// rolls it back): the mark follows the server, not the count before it.
func TestFailedCommitThatEndedTheTransactionClearsTheMark(t *testing.T) {
	a := newTestApp()
	installDialog(a, dialogs.NewAlertDialog())
	qp, inst := hostedSessionPanel(t, a, 1)
	inst.Rescript([]fakeResponse{{match: "COMMIT TRANSACTION", err: errors.New("validation failed")}, stateAnswer(0)})
	qp.settleTransactions(true)
	drainUntil(t, a, func() bool { return !qp.executing }, "the commit to come back")
	if qp.tranMark() != "" || !strings.Contains(a.alertDialog().Message(), "no open transaction any more") {
		t.Errorf("mark = %q, alert = %q; want the ended transaction said", qp.tranMark(), a.alertDialog().Message())
	}
}

// An unknown count is read again before anything is sent.
func TestMenuCommitRechecksAnUnknownState(t *testing.T) {
	for _, open := range []int64{0, 1} {
		a := newTestApp()
		qp, inst := hostedSessionPanel(t, a, 0)
		runWithUnreadableState(t, a, inst, qp, stateEmpty)
		inst.Rescript(nil)
		inst.tranCount.Store(open)

		transactionItem(t, a, "Commit Transaction").Action()
		drainUntil(t, a, func() bool { return !qp.executing }, "the commit")
		if got := sentStatement(inst, "COMMIT TRANSACTION"); got != (open > 0) {
			t.Errorf("open %d: COMMIT sent = %v", open, got)
		}
		if qp.tranMark() != "" {
			t.Errorf("open %d: mark = %q afterwards, want none", open, qp.tranMark())
		}
		if open == 0 && a.statusText != "No open transaction in Query 1" {
			t.Errorf("status = %q, want it said there was none", a.statusText)
		}
	}
}

// The status bar says a run left a transaction open once: on the run that
// opened it, not on each run inside it.
func TestRunThatOpensATransactionSaysSoOnce(t *testing.T) {
	a := newTestApp()
	qp, inst := hostedSessionPanel(t, a, 0, fakeResponse{match: "SELECT 1"})
	run := func(count int64) string {
		inst.tranCount.Store(count)
		qp.editor.SetText("SELECT 1")
		qp.Execute()
		drainUntil(t, a, func() bool { return !qp.executing }, "the run")
		return a.statusText
	}
	const note = "Transaction left open — Query completed"
	for i, c := range []struct {
		count int64
		want  bool
	}{{0, false}, {1, true}, {2, false}, {0, false}, {1, true}} {
		if got := run(c.count); strings.HasPrefix(got, note) != c.want {
			t.Errorf("run %d (count %d): status = %q, noted want %v", i, c.count, got, c.want)
		}
	}
}

// A session already known to be gone was never sent the COMMIT: that one the
// server did roll back.
func TestCommitOnASessionAlreadyLostSaysRolledBack(t *testing.T) {
	a := newTestApp()
	installDialog(a, dialogs.NewAlertDialog())
	qp, _ := hostedSessionPanel(t, a, 1)
	qp.session.Close()
	qp.settleTransactions(true)
	drainUntil(t, a, func() bool { return !qp.executing }, "the commit to come back")
	if msg := a.alertDialog().Message(); !strings.Contains(msg, "the server rolled the transactions back") || qp.connected() {
		t.Errorf("alert = %q, connected = %v; want it called rolled back and disconnected", msg, qp.connected())
	}
}

// With Options' auto-reconnect on, a Query menu COMMIT that finds the session lost
// says so and dials a new session rather than pointing at Reconnect; the COMMIT
// a close asks for does not, as the user asked to end the session.
func TestCommitOnALostSessionReconnectsWhenAsked(t *testing.T) {
	for _, c := range []struct {
		name         string
		close        bool
		alert, state string
	}{
		{"menu", false, "A new session is being opened", "Connection failed"},
		{"close", true, "use Query > Reconnect", "Connection lost"},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := newTestApp()
			a.cfg.AutoReconnect = true
			installDialog(a, dialogs.NewAlertDialog())
			qp, _ := hostedSessionPanel(t, a, 1)
			qp.conn.Opts.Server = "127.0.0.1,1" // refuses at once
			defer qp.Close()
			qp.session.Close()
			if c.close {
				a.requestClosePanel(0)
				answer(a, 0)
			} else {
				qp.settleTransactions(true)
			}
			drainUntil(t, a, func() bool { return !qp.executing && !qp.connecting() }, "the commit and any redial to come back")
			if msg := a.alertDialog().Message(); !strings.Contains(msg, c.alert) || !strings.HasPrefix(a.statusText, c.state) {
				t.Errorf("alert = %q, status = %q; want %q and %q", msg, a.statusText, c.alert, c.state)
			}
		})
	}
}

// A re-read that finds the session lost dials a new one from the Query menu's
// Commit only with auto-reconnect on; closing the window never does, as the close
// ends the session anyway.
func TestRecheckFindingTheSessionLostReconnectsOnlyFromTheMenu(t *testing.T) {
	for _, c := range []struct {
		name        string
		auto, close bool
		dial        bool
	}{{"menu", true, false, true}, {"menu off", false, false, false}, {"close", true, true, false}} {
		t.Run(c.name, func(t *testing.T) {
			a := newTestApp()
			a.cfg.AutoReconnect = c.auto
			installDialog(a, dialogs.NewAlertDialog())
			qp, inst := hostedSessionPanel(t, a, 0)
			runWithUnreadableState(t, a, inst, qp, stateEmpty)
			qp.conn.Opts.Server = "127.0.0.1,1" // refuses at once
			defer qp.Close()
			qp.session.Close()
			if c.close {
				a.requestClosePanel(0)
				drainUntil(t, a, func() bool { return !a.panelHosted(qp) }, "the close")
			} else {
				qp.settleTransactions(true)
				drainUntil(t, a, func() bool { return !qp.executing && !qp.connecting() }, "the re-read and any redial")
			}
			dialed := strings.Contains(a.alertDialog().Message(), "Could not connect") || strings.HasPrefix(a.statusText, "Connecting")
			if dialed != c.dial {
				t.Errorf("dialed = %v (alert %q, status %q), want %v", dialed, a.alertDialog().Message(), a.statusText, c.dial)
			}
		})
	}
}

// A COMMIT cut short with the session alive and nothing left open may have
// landed; the window does not call it failed.
func TestCommitCutShortWithNothingLeftOpenIsUnknown(t *testing.T) {
	a := newTestApp()
	installDialog(a, dialogs.NewAlertDialog())
	qp, _ := hostedSessionPanel(t, a, 1)
	qp.endTransactionsFailed(qp.session, true, false, query.SessionState{}, nil, fmt.Errorf("%w: timeout", query.ErrCommitUnknown))
	msg := a.alertDialog().Message()
	if !strings.Contains(msg, "may have been committed or rolled back: check the data") || strings.Contains(msg, "could not be committed") {
		t.Errorf("alert = %q, want the outcome called unknown", msg)
	}
	if !qp.connected() || qp.tranMark() != "" {
		t.Errorf("connected = %v, mark = %q; want the session kept with nothing open", qp.connected(), qp.tranMark())
	}
}

// A window closed while its COMMIT is out gets no alert about a window "left
// open".
func TestFailedCommitOfAClosedWindowDoesNotAlert(t *testing.T) {
	a := newTestApp()
	installDialog(a, dialogs.NewAlertDialog())
	qp, _ := hostedSessionPanel(t, a, 1)
	sess := qp.session
	qp.closeConnection()
	qp.endTransactionsFailed(sess, true, false, query.SessionState{}, nil, errors.New("context canceled"))
	if a.alertDialog().Visible() || !strings.Contains(a.statusText, "was closed") {
		t.Errorf("alert visible = %v, status = %q", a.alertDialog().Visible(), a.statusText)
	}
}
