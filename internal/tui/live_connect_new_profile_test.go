//go:build livedb

package tui

import (
	"context"
	"flag"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
)

var liveConnectNewProfile = flag.String("live-connect-new-profile", "", "saved profile for the live Connect New + Profile... test")

// New, then Profile..., names the connection being typed, and Connect saves it
// under that name; the saved profile that was highlighted is left alone. The
// new connection reaches the profile's instance by another address
// (localhost <-> 127.0.0.1), so it is a separate saved entry.
//
//	go test -tags livedb ./internal/tui -run TestLiveConnectNewNamesTheNewConnection -v -live-connect-new-profile SqlServer
func TestLiveConnectNewNamesTheNewConnection(t *testing.T) {
	if *liveConnectNewProfile == "" {
		t.Skip("no -live-connect-new-profile")
	}
	live, err := readLiveIndexKeysConfig()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := live.ProfileByName(*liveConnectNewProfile)
	if err != nil {
		t.Fatal(err)
	}
	other := "127.0.0.1"
	host, instance, _ := strings.Cut(saved.Server, `\`)
	if strings.EqualFold(host, other) {
		other = "localhost"
	}
	if instance != "" {
		other += `\` + instance
	}

	a, s := newStatusTestApp(t, 160, 50)
	a.setScreen(liveScreen{presentingScreen{s}, make(chan tcell.Event, 1)})
	t.Cleanup(func() {
		for _, sc := range a.connections {
			sc.Close()
		}
	})
	a.cfg.AddOrUpdate(saved)
	if err := a.cfg.SetProfile(saved.GeneratedName(), saved.Profile, saved.Ceiling()); err != nil {
		t.Fatal(err)
	}

	d := a.connectDialog()
	d.Show()
	if d.historyConns[d.history.Selected()].Profile != saved.Profile {
		t.Fatalf("Connect opened on %q, want the %s profile", d.historyConns[d.history.Selected()].Name, saved.Profile)
	}
	d.ButtonGroup().Run(connectBtnNew)
	d.fServer.SetValue(config.ResolveServer(other, saved.Port))
	d.authChoice.Select(saved.AuthMethod)
	d.applyAuthFields()
	d.fUser.SetValue(saved.User)
	d.fPassword.SetValue(saved.Password)
	d.fDatabase.SetValue("HealthClinic")
	d.cbTrust.SetChecked(saved.TrustServerCertificate)
	d.setEncryptMode(saved.Encrypt)

	name := "LN" + time.Now().Format("150405") // within matchProfileWidth
	d.ButtonGroup().Run(connectBtnProfile)
	pd := a.profileDialog()
	if !strings.HasPrefix(pd.connection.Text(), other) {
		t.Fatalf("Profile... opened on %q, want the %s connection being typed", pd.connection.Text(), other)
	}
	pd.fName.SetValue(name)
	pd.accept()
	if pd.Visible() {
		t.Fatalf("Profile OK refused: %s", pd.status.Text())
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	// A failed attempt first (nothing listens on port 1): the row names it.
	good := d.fServer.Value()
	d.fServer.SetValue(config.ResolveServer(other, 1))
	if d.historyItems[0] != "["+name+"]" {
		t.Fatalf("[NEW] row reads %q before any attempt", d.historyItems[0])
	}
	d.ButtonGroup().Run(connectBtnConnect)
	for d.connecting {
		if ctx.Err() != nil {
			t.Fatal("the attempt on port 1 did not fail")
		}
		a.drainPending()
		time.Sleep(10 * time.Millisecond)
	}
	if l := d.historyItems[0]; !strings.HasPrefix(l, "["+name+"] ") || !strings.Contains(l, ",1,") || !d.isNew {
		t.Fatalf("after the failed attempt the [NEW] row reads %q (isNew %v)", l, d.isNew)
	}
	a.alertDialog().Hide()
	d.fServer.SetValue(good)
	d.ButtonGroup().Run(connectBtnConnect)
	for d.Visible() || len(a.connections) == 0 {
		if ctx.Err() != nil {
			t.Fatalf("did not connect to %s: %s", other, a.statusText)
		}
		a.drainPending()
		time.Sleep(10 * time.Millisecond)
	}
	var database string
	if err := a.connections[0].Server.DB().QueryRowContext(ctx, "SELECT DB_NAME()").Scan(&database); err != nil || database != "HealthClinic" {
		t.Fatalf("DB_NAME() = %q, %v", database, err)
	}
	got, err := a.cfg.ProfileByName(name)
	if err != nil || !strings.EqualFold(got.Server, other) {
		t.Fatalf("ProfileByName(%s) = %q, %v; want the %s connection", name, got.Name, err, other)
	}
	kept, err := a.cfg.ProfileByName(saved.Profile)
	if err != nil || kept.Server != saved.Server {
		t.Fatalf("ProfileByName(%s) = %q, %v; the saved profile was overwritten", saved.Profile, kept.Name, err)
	}
	t.Logf("%s -> %s on %s; %s still -> %s", name, got.Name, database, saved.Profile, kept.Name)

	// Reopened, the dialog lists both, the new one named, and no [NEW] row.
	d.Show()
	if d.isNew || d.savedCount() != 2 || d.historyConns[0].Profile != name {
		t.Fatalf("reopened: isNew %v, %d saved, first %q", d.isNew, d.savedCount(), d.historyConns[0].Name)
	}

	// New, New again: one [NEW] row over the two saved, reset each time.
	d.ButtonGroup().Run(connectBtnNew)
	d.fServer.SetValue("typed-then-abandoned")
	d.ButtonGroup().Run(connectBtnNew)
	if !d.newRow(0) || len(d.historyConns) != 3 || d.historyItems[0] != "[NEW]" || d.fServer.Value() != "" {
		t.Fatalf("second New: rows %q, server %q", d.historyItems, d.fServer.Value())
	}
	// Choosing a saved row leaves New, the highlight on that row; the [NEW]
	// row stays (reset) until the next Show or New, so no row moves under the
	// pointer.
	d.history.SetSelected(2)
	d.applyHistory(2)
	if d.isNew || len(d.historyConns) != 3 || d.historyItems[0] != "[NEW]" ||
		d.history.Selected() != 2 || d.historyConns[2].Profile != saved.Profile {
		t.Fatalf("choosing a saved row: isNew %v, rows %q", d.isNew, d.historyItems)
	}
	// An empty New left by Cancel is not there on reopening.
	d.ButtonGroup().Run(connectBtnNew)
	d.Hide()
	d.Show()
	if d.isNew || d.savedCount() != len(d.historyConns) || d.fServer.Value() == "" {
		t.Fatalf("reopened after an empty New: isNew %v, rows %q", d.isNew, d.historyItems)
	}
	// A half-typed New left by Cancel comes back as it was, [NEW] row and all.
	d.ButtonGroup().Run(connectBtnNew)
	d.fServer.SetValue("half-typed")
	d.Hide()
	d.Show()
	if !d.isNew || d.history.Selected() != 0 || d.fServer.Value() != "half-typed" || len(d.historyConns) != 3 {
		t.Fatalf("reopened after a half-typed New: isNew %v, selected %d, rows %q", d.isNew, d.history.Selected(), d.historyItems)
	}

	// New typed as the saved profile's own connection, then named otherwise:
	// Connect would rename that profile, so it is refused before dialling.
	d.ButtonGroup().Run(connectBtnNew)
	if d.ButtonGroup().Enabled(connectBtnProfile) {
		t.Fatal("Profile... is enabled on an empty [NEW] form")
	}
	d.fServer.SetValue(config.ResolveServer(saved.Server, saved.Port))
	d.fUser.SetValue(saved.User)
	d.ButtonGroup().Run(connectBtnProfile)
	pd.fName.SetValue(name + "B")
	pd.accept()
	d.ButtonGroup().Run(connectBtnConnect)
	if d.connecting || !a.alertDialog().Visible() {
		t.Fatalf("New named over %s: connecting %v, alert %v; want refused", saved.Profile, d.connecting, a.alertDialog().Visible())
	}
	if kept, err := a.cfg.ProfileByName(saved.Profile); err != nil || kept.Server != saved.Server {
		t.Fatalf("after the refused Connect, ProfileByName(%s) = %q, %v", saved.Profile, kept.Name, err)
	}
	a.alertDialog().Hide()

	// An incomplete New left for the saved profile, connected for real: the
	// [NEW] row is gone on reopening, and nothing was saved for it (the
	// profile's entry in HealthClinic is an ordinary recent connection).
	d.ButtonGroup().Run(connectBtnNew)
	d.fServer.SetValue("incomplete")
	row := slices.IndexFunc(d.historyConns, func(c config.Connection) bool { return c.Profile == saved.Profile })
	d.history.SetSelected(row)
	d.applyHistory(row)
	d.fDatabase.SetValue("HealthClinic")
	d.ButtonGroup().Run(connectBtnConnect)
	for d.Visible() || len(a.connections) < 2 {
		if ctx.Err() != nil {
			t.Fatalf("did not connect the saved %s profile: %s", saved.Profile, a.statusText)
		}
		a.drainPending()
		time.Sleep(10 * time.Millisecond)
	}
	if err := a.connections[1].Server.DB().QueryRowContext(ctx, "SELECT DB_NAME()").Scan(&database); err != nil || database != "HealthClinic" {
		t.Fatalf("DB_NAME() = %q, %v", database, err)
	}
	d.Show()
	if d.newRowShown || d.savedCount() != len(d.historyConns) || slices.ContainsFunc(a.cfg.Connections, func(c config.Connection) bool {
		return strings.Contains(c.Server, "incomplete") || c.Server == ""
	}) {
		t.Fatalf("after connecting the saved row: [NEW] shown %v, rows %q", d.newRowShown, d.historyItems)
	}
	if kept, err := a.cfg.ProfileByName(saved.Profile); err != nil || kept.Server != saved.Server {
		t.Fatalf("after connecting it, ProfileByName(%s) = %q, %v", saved.Profile, kept.Name, err)
	}
	d.Hide()

	// From a query window with no connection: New, Profile..., Connect names the
	// window's connection and saves it under that name. The machine name is a
	// third address of the instance, a key neither earlier connection has.
	machine, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	if instance != "" {
		machine += `\` + instance
	}
	qp := NewQueryPanel(a, "LiveNew")
	a.panels.AddPanel(qp)
	d.ShowForQueryPanel(qp, nil)
	d.ButtonGroup().Run(connectBtnNew)
	d.fServer.SetValue(config.ResolveServer(machine, saved.Port))
	d.authChoice.Select(saved.AuthMethod)
	d.applyAuthFields()
	d.fUser.SetValue(saved.User)
	d.fPassword.SetValue(saved.Password)
	d.fDatabase.SetValue("HealthClinic")
	d.cbTrust.SetChecked(saved.TrustServerCertificate)
	d.setEncryptMode(saved.Encrypt)
	d.ButtonGroup().Run(connectBtnProfile)
	pd.fName.SetValue(name + "Q")
	pd.accept()
	d.ButtonGroup().Run(connectBtnConnect)
	for d.Visible() || qp.conn == nil {
		if ctx.Err() != nil || a.alertDialog().Visible() {
			t.Fatalf("the query window did not connect to %s: %s", machine, a.statusText)
		}
		a.drainPending()
		time.Sleep(10 * time.Millisecond)
	}
	if err := qp.conn.Server.DB().QueryRowContext(ctx, "SELECT DB_NAME()").Scan(&database); err != nil || database != "HealthClinic" {
		t.Fatalf("query window DB_NAME() = %q, %v", database, err)
	}
	if got, err := a.cfg.ProfileByName(name + "Q"); err != nil || qp.profile != name+"Q" || !strings.EqualFold(got.Server, machine) {
		t.Fatalf("query window profile %q, ProfileByName = %q, %v", qp.profile, got.Name, err)
	}
	if kept, err := a.cfg.ProfileByName(saved.Profile); err != nil || kept.Server != saved.Server {
		t.Fatalf("after the query window connected, ProfileByName(%s) = %q, %v", saved.Profile, kept.Name, err)
	}
}
