//go:build livedb

package tui

import (
	"context"
	"flag"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/db"
)

var liveConnectingRunProfile = flag.String("live-connecting-run-profile", "", "saved profile for the live connecting-run test")

// Execute is greyed and F5 a no-op until a generated-text panel's real dial
// lands; then it runs in the requested database.
//
//	go test -tags livedb ./internal/tui -run TestLiveRunGreyedWhileConnecting -v -live-connecting-run-profile SqlServer
func TestLiveRunGreyedWhileConnecting(t *testing.T) {
	if *liveConnectingRunProfile == "" {
		t.Skip("no -live-connecting-run-profile")
	}
	cfg, err := readLiveIndexKeysConfig()
	if err != nil {
		t.Fatal(err)
	}
	opts, err := cfg.ProfileByName(*liveConnectingRunProfile)
	if err != nil {
		t.Fatal(err)
	}
	opts.Database = "master" // only the panel asks for HealthClinic
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	sc, err := db.Connect(ctx, opts, db.RoleExplorer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sc.Close)

	a, s := newStatusTestApp(t, 120, 40)
	a.setScreen(liveScreen{presentingScreen{s}, make(chan tcell.Event, 1)})
	a.connections = append(a.connections, sc)
	t.Cleanup(func() {
		for a.panels.Count() > 0 {
			a.closePanelAt(a.panels.Count() - 1)
		}
	})
	qp := a.openQueryWithTextThen(sc, "HealthClinic", "SELECT DB_NAME() AS db", nil)
	if !qp.connecting() || a.activeQueryCanRun() {
		t.Fatalf("connecting=%v canRun=%v, want a greyed dial", qp.connecting(), a.activeQueryCanRun())
	}
	// handleKey, not handleEvent: Dispatch would first drain the dial's
	// completion, and F5 would then run on the connected panel.
	a.handleKey(tcell.NewEventKey(tcell.KeyF5, "", tcell.ModNone))
	if qp.executing || qp.resultsNotice != "" {
		t.Fatalf("F5 while connecting: executing=%v notice=%q, want nothing", qp.executing, qp.resultsNotice)
	}
	deadline := time.Now().Add(30 * time.Second)
	wait := func(what string, done func() bool) {
		for !done() {
			if time.Now().After(deadline) {
				t.Fatalf("%s: %s", what, a.statusText)
			}
			a.drainPending()
			time.Sleep(5 * time.Millisecond)
		}
	}
	wait("connect", func() bool { return qp.session != nil && a.activeQueryCanRun() })
	a.executeActiveQuery()
	wait("execute", func() bool { return !qp.executing })
	if qp.result == nil || qp.result.HasErrors() || len(qp.result.Sets) != 1 {
		t.Fatalf("Execute result: %+v (notice %q)", qp.result, qp.resultsNotice)
	}
	if got := qp.result.Sets[0].Rows[0][0]; got != "HealthClinic" {
		t.Fatalf("DB_NAME() = %v, want HealthClinic", got)
	}
}
