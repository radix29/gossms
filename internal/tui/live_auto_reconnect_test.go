//go:build livedb

package tui

import (
	"context"
	"flag"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/radix29/gossms/internal/db"
)

var liveAutoReconnectProfile = flag.String("live-auto-reconnect-profile", "", "saved profile for the live auto-reconnect test")

// With AutoReconnect on, a run whose session was killed reconnects the window in
// its database on a new session, says so in Messages, and the old session's temp
// table is gone.
//
//	go test -tags livedb ./internal/tui -run TestLiveAutoReconnect -v -live-auto-reconnect-profile SqlServer
func TestLiveAutoReconnect(t *testing.T) {
	if *liveAutoReconnectProfile == "" {
		t.Skip("no -live-auto-reconnect-profile")
	}
	cfg, err := readLiveIndexKeysConfig()
	if err != nil {
		t.Fatal(err)
	}
	opts, err := cfg.ProfileByName(*liveAutoReconnectProfile)
	if err != nil {
		t.Fatal(err)
	}
	// The KILL goes through sc, so it must be in the panel's database: on Azure SQL
	// Database each database's sessions are its own.
	opts.Database = "HealthClinic"
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	sc, err := db.Connect(ctx, opts, db.RoleExplorer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sc.Close)

	a := newTestApp()
	a.cfg.AutoReconnect = true
	a.connections = append(a.connections, sc)
	t.Cleanup(func() {
		for a.panels.Count() > 0 {
			a.closePanelAt(a.panels.Count() - 1)
		}
	})
	deadline := time.Now().Add(time.Minute)
	wait := func(what string, done func() bool) {
		t.Helper()
		for !done() {
			if time.Now().After(deadline) {
				t.Fatalf("%s: %s", what, a.statusText)
			}
			a.drainPending()
			time.Sleep(5 * time.Millisecond)
		}
	}
	run := func(sql string) {
		t.Helper()
		qp := a.activeQueryPanel()
		qp.editor.SetText(sql)
		qp.Execute()
		wait("run "+sql, func() bool { return !qp.executing })
	}

	qp := a.openQueryWithTextThen(sc, "HealthClinic", "", nil)
	wait("connect", func() bool { return qp.connected() })
	run("SELECT DB_NAME();")
	if got := qp.result.Sets[0].Rows[0][0]; got != "HealthClinic" {
		t.Fatalf("DB_NAME() = %v before setup, want HealthClinic", got)
	}
	run("CREATE TABLE #gossms_autoreconnect (x int);")
	killedSession := qp.session
	if _, err := sc.Server.DB().ExecContext(ctx, fmt.Sprintf("KILL %d", killedSession.SPID())); err != nil {
		t.Fatal(err)
	}

	run("SELECT 1;")
	if !qp.result.SessionLost {
		t.Fatalf("run on the killed session: messages %+v, want it lost", qp.result.Messages)
	}
	lost := qp.result
	wait("reconnect", func() bool { return qp.connected() })
	// Not the SPID: the server may hand the killed session's number straight back.
	if qp.session == killedSession {
		t.Fatal("still on the killed session after reconnecting")
	}
	if last := lost.Messages[len(lost.Messages)-1].Text; !strings.Contains(last, "Reconnected") || !strings.Contains(last, "temp tables") {
		t.Errorf("last message = %q, want the new session and lost temp tables named", last)
	}

	run("SELECT DB_NAME(), CASE WHEN OBJECT_ID(N'tempdb..#gossms_autoreconnect') IS NULL THEN 'gone' ELSE 'kept' END;")
	if qp.result.HasErrors() || len(qp.result.Sets) != 1 {
		t.Fatalf("run after reconnecting: %+v", qp.result.Messages)
	}
	if row := qp.result.Sets[0].Rows[0]; row[0] != "HealthClinic" || row[1] != "gone" {
		t.Errorf("DB_NAME, temp table = %v, want HealthClinic and no temp table", row)
	}
}
