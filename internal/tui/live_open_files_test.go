//go:build livedb

package tui

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/tuikittest"
)

var liveOpenFilesProfile = flag.String("live-open-files-profile", "", "saved profile for the live File > Open test")

// File > Open of several real scripts, starting in the configured SQL script
// folder, while a server is connected: each opens in its own panel with its
// own session on the connected database, and choosing the same files again
// opens no second panel and no second session. A new query's first Save
// offers that folder. Closing the panels ends their sessions, checked gone on
// the server.
//
//	go test -tags livedb ./internal/tui -run TestLiveOpenSeveralFiles -v -live-open-files-profile SqlServer
func TestLiveOpenSeveralFiles(t *testing.T) {
	if *liveOpenFilesProfile == "" {
		t.Skip("no -live-open-files-profile")
	}
	cfg, err := readLiveIndexKeysConfig()
	if err != nil {
		t.Fatal(err)
	}
	opts, err := cfg.ProfileByName(*liveOpenFilesProfile)
	if err != nil {
		t.Fatal(err)
	}
	opts.Database = "HealthClinic"
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	sc, err := db.Connect(ctx, opts, db.RoleExplorer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sc.Close)
	pool := sc.Server.DB()
	var database string
	if err := pool.QueryRowContext(ctx, "SELECT DB_NAME()").Scan(&database); err != nil || database != "HealthClinic" {
		t.Fatalf("DB_NAME() = %q, %v", database, err)
	}

	a, s := newStatusTestApp(t, 120, 40)
	// Each panel's connect goroutine wakes the loop when it posts its result.
	a.setScreen(liveScreen{presentingScreen{s}, make(chan tcell.Event, 1)})
	a.connections = append(a.connections, sc)
	// Before sc.Close (cleanups run last first), and on any early failure:
	// every panel still open ends its own session.
	t.Cleanup(func() {
		for a.panels.Count() > 0 {
			a.closePanelAt(a.panels.Count() - 1)
		}
	})
	names := []string{"a.sql", "b.sql", "c.sql"}
	dir := writeQueryFiles(t, map[string]string{
		names[0]: "SELECT 1", names[1]: "SELECT 2", names[2]: "SELECT 3",
	})
	a.cfg.SQLScriptFolder = dir
	a.openQueryFile()
	a.handleEvent(tuikittest.Key(tcell.KeyCtrlA))
	a.handleEvent(tuikittest.Key(tcell.KeyEnter))
	if a.fileDialog().Visible() {
		t.Fatal("Open did not select scripts from the configured folder")
	}
	if a.statusText != "Opened 3 files" {
		t.Fatalf("status %q", a.statusText)
	}
	var panels []*QueryPanel
	for _, n := range names {
		ps := panelsFor(a, dir, n)
		if len(ps) != 1 {
			t.Fatalf("%s open in %d panels", n, len(ps))
		}
		panels = append(panels, ps[0])
	}
	// A session is its SPID and login time: SQL Server hands a freed SPID to
	// the next connection, which must not count as the panel's still alive.
	sessionOf := func(spid int) (name string, login time.Time, ok bool) {
		err := pool.QueryRowContext(ctx, "SELECT DB_NAME(database_id), login_time FROM sys.dm_exec_sessions WHERE session_id = @p1", spid).Scan(&name, &login)
		return name, login, err == nil
	}
	spids := map[int]time.Time{}
	for _, qp := range panels {
		deadline := time.Now().Add(30 * time.Second)
		for qp.session == nil || qp.connectingTo != "" {
			if time.Now().After(deadline) {
				t.Fatalf("%s did not connect: %s", qp.Title(), a.statusText)
			}
			a.drainPending()
			time.Sleep(5 * time.Millisecond)
		}
		spid := qp.session.SPID()
		if _, dup := spids[spid]; dup {
			t.Fatalf("two panels share SPID %d", spid)
		}
		name, login, ok := sessionOf(spid)
		if !ok || name != "HealthClinic" {
			t.Fatalf("%s: SPID %d on %q (alive %v), want HealthClinic", qp.Title(), spid, name, ok)
		}
		spids[spid] = login
		t.Logf("%s -> SPID %d on HealthClinic (%s)", qp.Title(), spid, qp.ListTitle())
	}

	count := a.panels.Count()
	openThroughDialog(t, a, dir, names...)
	a.drainPending()
	if a.panels.Count() != count || a.statusText != "3 files already open" {
		t.Fatalf("reopening: panels %d -> %d, status %q", count, a.panels.Count(), a.statusText)
	}
	for i, qp := range panels {
		if _, same := spids[qp.session.SPID()]; len(panelsFor(a, dir, names[i])) != 1 || !same {
			t.Fatalf("%s gained a panel or a session", names[i])
		}
	}

	// A script opened alongside runs on its own panel's session.
	probeDir := writeQueryFiles(t, map[string]string{"probe.sql": "SELECT DB_NAME() AS db, @@SPID AS spid"})
	openThroughDialog(t, a, probeDir, "probe.sql", "missing.sql")
	probe := panelsFor(a, probeDir, "probe.sql")
	if len(probe) != 1 {
		t.Fatalf("probe.sql open in %d panels; status %q", len(probe), a.statusText)
	}
	qp := probe[0]
	deadline := time.Now().Add(30 * time.Second)
	for qp.session == nil || qp.connectingTo != "" {
		if time.Now().After(deadline) {
			t.Fatalf("probe.sql did not connect: %s", a.statusText)
		}
		a.drainPending()
		time.Sleep(5 * time.Millisecond)
	}
	qp.Execute()
	for qp.executing {
		if time.Now().After(deadline) {
			t.Fatal("probe.sql did not finish")
		}
		a.drainPending()
		time.Sleep(5 * time.Millisecond)
	}
	rows := qp.results.Data().Rows
	if rows == nil || rows.Len() != 1 || !strings.Contains(fmt.Sprint(rows.Row(0)), "HealthClinic") || !strings.Contains(fmt.Sprint(rows.Row(0)), fmt.Sprint(qp.session.SPID())) {
		t.Fatalf("probe.sql returned %v, want HealthClinic on SPID %d", rows, qp.session.SPID())
	}
	t.Logf("probe.sql ran on SPID %d: %v", qp.session.SPID(), rows.Row(0))
	fresh := a.openQueryWithTextThen(nil, "", "SELECT DB_NAME()", nil)
	a.saveQuery(false)
	a.handleEvent(tuikittest.Key(tcell.KeyEnter))
	saved := filepath.Join(dir, "query.sql")
	if data, err := os.ReadFile(saved); err != nil || string(data) != "SELECT DB_NAME()" || fresh.filePath != saved {
		t.Fatalf("save to configured folder: path=%q, data=%q, err=%v", fresh.filePath, data, err)
	}
	panels = append(panels, qp)
	_, login, ok := sessionOf(qp.session.SPID())
	if !ok {
		t.Fatalf("probe.sql's SPID %d is not on the server", qp.session.SPID())
	}
	spids[qp.session.SPID()] = login

	// Closed as the tab's [x] closes them, which ends each panel's session.
	for _, qp := range panels {
		a.closePanelAt(a.panels.FindIndex(func(p layout.Panel) bool { return p == qp }))
	}
	deadline = time.Now().Add(15 * time.Second)
	for spid, login := range spids {
		for {
			if _, now, ok := sessionOf(spid); !ok || !now.Equal(login) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("SPID %d still on the server after its panel's connection closed", spid)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
}

// liveScreen is a presentingScreen with a real EventQ for the wakes a
// background connect sends, which the embedded nil tcell.Screen cannot take.
type liveScreen struct {
	presentingScreen
	q chan tcell.Event
}

func (s liveScreen) EventQ() chan tcell.Event { return s.q }
