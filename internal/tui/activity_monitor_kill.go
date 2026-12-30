package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	fabricdata "github.com/radix29/gossms/internal/fabricdw"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
)

var errKillIdentityChanged = errors.New("session identity changed since confirmation")

// sessionKiller is Kill Process for the Activity Monitor tabs that list
// sessions: look the session up afresh, confirm by identity, recheck, KILL.
type sessionKiller struct {
	am *ActivityMonitor
	// killConn is the connection it reads and kills on, nil while there is none.
	killConn func() *db.ServerConn
	// killFabric reports a Fabric warehouse's sessions.
	killFabric func() bool
	// killed refreshes the tab once its sessions may have changed.
	killed func()
}

// newDashboardKiller is the killer of a tab the activity collector feeds: on the
// feeds' connection, reading again at once after a kill.
func (am *ActivityMonitor) newDashboardKiller() *sessionKiller {
	return &sessionKiller{am: am, killConn: func() *db.ServerConn { return am.feedConn },
		killFabric: func() bool { return false }, killed: func() {
			if am.act.runner != nil {
				am.act.runner.Trigger()
			}
		}}
}

// lookUpSessionToKill reads the session afresh before asking: the grid may be
// minutes old and a session id is reused once its session ends, so the
// confirmation names its current login, host and database. Those are checked
// again after Yes because the confirmation can also be left open.
// Block's grid has no login or database column anyway. It runs on
// killConn, which is also the one the KILL is sent on.
func (k *sessionKiller) lookUpSessionToKill(spid int) {
	conn, app := k.killConn(), k.am.app
	if conn == nil || conn.Server == nil || app.confirmDialog().Visible() {
		return
	}
	app.setStatus(fmt.Sprintf("Reading session %d...", spid))
	fabric, warehouse := k.killFabric(), k.am.warehouse
	ctx, token := k.am.killLookup.BeginTimeout(conn.Server.Context(), procRunTimeout)
	app.safegoRepair("reading session "+strconv.Itoa(spid), func() {
		k.am.killLookup.Done(token)
	}, func() {
		as, err := readKillSession(ctx, conn, fabric, warehouse, spid)
		app.postAndWake(func() {
			if k.am.killLookup.Done(token) && k.killConn() == conn && k.am.warehouse == warehouse &&
				!app.confirmDialog().Visible() {
				k.confirmKill(spid, as, err)
			}
		})
	})
}

func readKillSession(ctx context.Context, conn *db.ServerConn, fabric bool, warehouse string, spid int) (*gosmo.ActiveSession, error) {
	var session *gosmo.ActiveSession
	var err error
	if fabric {
		session, err = fabricdata.ReadSessionForKill(ctx, conn.Server, warehouse, spid)
	} else {
		session, err = conn.Server.SessionByID(ctx, spid)
	}
	if err == nil && (session == nil || session.SessionID != spid) {
		return nil, fmt.Errorf("session identity mismatch for requested session %d", spid)
	}
	return session, err
}

// confirmKill asks before the KILL, or says why there is none to ask about.
func (k *sessionKiller) confirmKill(spid int, as *gosmo.ActiveSession, err error) {
	if !k.am.app.panelHosted(k.am) || k.killConn() == nil {
		return
	}
	app := k.am.app
	app.setStatus("")
	switch {
	case errors.Is(err, gosmo.ErrNotFound):
		app.alertDialog().ShowAlert("Kill Process", fmt.Sprintf("Session %d was not found or is no longer visible in this scope.", spid))
		k.killed()
		return
	case err != nil:
		app.alertDialog().ShowAlert("Kill Process", fmt.Sprintf("Session %d could not be read: %v", spid, err))
		return
	case isOwnActivityMonitorSession(as):
		// Every Activity Monitor connection of this process, not only the one
		// the KILL would go out on: the server refuses that one (Msg 6104), and
		// killing another leaves a tab or the dashboard failing on its next run.
		app.alertDialog().ShowAlert("Kill Process", fmt.Sprintf(
			"Session %d is this Activity Monitor's own connection and cannot be killed from here.", spid))
		return
	}
	conn, warehouse := k.killConn(), k.am.warehouse
	app.confirmDialog().ShowConfirmDefaultNo("Kill Process", killPrompt(as), func(confirmed bool) {
		if confirmed && k.killConn() == conn && k.am.warehouse == warehouse && app.panelHosted(k.am) {
			k.kill(spid, as)
		}
	})
}

// isOwnActivityMonitorSession reports whether as is one of this process's
// Activity Monitor connections: the program name the role reports, from this
// process id on the reading connection's own host (gosmo.BlockedRequests
// identifies a client process the same way).
func isOwnActivityMonitorSession(as *gosmo.ActiveSession) bool {
	return as.ProgramName == db.RoleActivityMonitor.ApplicationName() &&
		as.HostProcessID == os.Getpid() && as.FromCallerHost
}

// killPrompt names what is about to be killed. A system session (no login)
// says so rather than showing blanks.
func killPrompt(as *gosmo.ActiveSession) string {
	orNone := func(s string) string {
		return cmp.Or(s, "(none)")
	}
	return fmt.Sprintf("Kill session %d?\n\nLogin: %s\nHost: %s\nProgram: %s\nDatabase: %s\n\n"+
		"Any open transaction it has is rolled back, which can take as long as the work it undoes.",
		as.SessionID, orNone(as.LoginName), orNone(as.HostName), orNone(as.ProgramName), orNone(as.DatabaseName))
}

// sameKillIdentity excludes volatile requests and counters, which can change
// normally while the user reads the confirmation.
func sameKillIdentity(a, b *gosmo.ActiveSession) bool {
	return a != nil && b != nil &&
		a.SessionID == b.SessionID && a.LoginName == b.LoginName &&
		a.HostName == b.HostName && a.ProgramName == b.ProgramName &&
		a.DatabaseName == b.DatabaseName && a.HostProcessID == b.HostProcessID &&
		a.FromCallerHost == b.FromCallerHost && a.IsUserProcess == b.IsUserProcess
}

// kill rechecks the confirmed identity, sends KILL, then calls killed.
func (k *sessionKiller) kill(spid int, confirmed *gosmo.ActiveSession) {
	conn := k.killConn()
	if conn == nil || conn.Server == nil || confirmed == nil {
		return
	}
	expected := *confirmed
	fabric, warehouse := k.killFabric(), k.am.warehouse
	k.am.app.runWithProgress(progressJob{
		title:   "Kill Process",
		message: fmt.Sprintf("Checking session %d...", spid),
		what:    "killing session " + strconv.Itoa(spid),
		sc:      conn,
	}, func(ctx context.Context, report progressReport) error {
		lookupCtx, stopLookup := context.WithTimeout(ctx, procRunTimeout)
		current, err := readKillSession(lookupCtx, conn, fabric, warehouse, spid)
		stopLookup()
		if err != nil {
			return fmt.Errorf("session identity recheck: %w", err)
		}
		if !sameKillIdentity(&expected, current) {
			return errKillIdentityChanged
		}
		report(fmt.Sprintf("Killing session %d...", spid))
		return conn.Server.KillSession(ctx, spid)
	}, func(err error, cancelled bool) {
		if !k.am.app.panelHosted(k.am) || k.killConn() != conn || k.am.warehouse != warehouse {
			return
		}
		switch {
		case cancelled:
			// The KILL may have reached the server before the cancel; the
			// refresh shows which.
			k.am.app.setStatus(fmt.Sprintf("Kill of session %d cancelled", spid))
		case errors.Is(err, errKillIdentityChanged):
			k.am.app.setStatus(fmt.Sprintf("Session %d changed since confirmation; not killed", spid))
		case errors.Is(err, gosmo.ErrNotFound):
			k.am.app.setStatus(fmt.Sprintf("Session %d not found or no longer visible; not killed", spid))
		case err != nil:
			k.am.app.setStatus(fmt.Sprintf("Failed to kill session %d: %v", spid, err))
		default:
			k.am.app.setStatus(fmt.Sprintf("Session %d killed", spid))
		}
		k.killed()
	})
}

// menuItems are Show Live Execution Plan and Kill Process for session spid, ok
// false when the grid's selection names none.
func (k *sessionKiller) menuItems(spid int, ok bool) []controls.MenuItem {
	plan := controls.MenuItem{Label: "Show Live Execution Plan"}
	kill := controls.MenuItem{Label: "Kill Process..."}
	sc := k.am.conn
	if !ok || sc == nil || sc.Server == nil {
		for _, it := range []*controls.MenuItem{&plan, &kill} {
			it.Enabled = func() bool { return false }
			it.Note = "no session"
		}
		return []controls.MenuItem{plan, kill}
	}
	kill.Action = func() { k.lookUpSessionToKill(spid) }
	if !k.killFabric() {
		plan.Action = func() { k.am.app.openLivePlanPanel(sc, spid) }
		// Native permission probes belong to the panel's original connection.
		// Fabric's Monitor/workspace permission is enforced by its KILL command.
		kill = gate.Item(kill, sc, "", gate.AlterAnyConnection)
	}
	return []controls.MenuItem{plan, kill}
}
