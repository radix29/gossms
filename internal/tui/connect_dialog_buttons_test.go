package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/tuikittest"
	"github.com/radix29/tuikit/widgets"
)

// drawnFieldText reads back the text a field actually painted into its box —
// what the user sees, as opposed to what Value() reports.
func drawnFieldText(f *widgets.InputField) string {
	s := tuikittest.NewScreen(200, 50)
	f.Draw(s)
	var b strings.Builder
	for x := f.InputX() + 1; x < f.InputX()+1+f.Width(); x++ {
		if r := s.RuneAt(x, f.Bounds().Y); r != 0 {
			b.WriteRune(r)
		}
	}
	return strings.TrimRight(b.String(), " ")
}

// scratchConfigHome points config.Save at a fresh temporary directory and
// returns gossms's config directory inside it (not created). Every test here
// saves; TestMain already keeps that away from the user's own config, and this
// keeps each test's saves away from every other test's.
//
// It sets every variable os.UserConfigDir reads (configHomeEnv, TestMain's
// list): XDG_CONFIG_HOME alone redirected Linux only, so on Windows and macOS
// those tests shared — and, without TestMain, wrote — one config (issue #23).
func scratchConfigHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, env := range configHomeEnv {
		t.Setenv(env, home)
	}
	waitForSavesAtCleanup(t)
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "gossms")
}

// waitForSavesAtCleanup holds the test's end until every background save
// has finished. Registered after the scratch directory, so it runs first: a
// save still writing there makes TempDir's RemoveAll fail the test.
func waitForSavesAtCleanup(t *testing.T) {
	t.Cleanup(savesInFlight.Wait)
}

// New clears the right pane back to the dialog's opening defaults, and
// leaves History alone: the saved connections are not what it clears.
func TestConnectNewClearsTheFormAndKeepsHistory(t *testing.T) {
	d := twoPaneConnectDialog(t,
		config.Connection{Server: "srv", Database: "master", User: "sa", Password: "p",
			RememberPassword: true, AuthMethod: config.AuthEntraPassword},
	)
	d.fExtraProps.SetText("Application Name=x")
	d.cbTrust.SetChecked(true)
	d.setEncryptMode(config.EncryptOptional)

	d.ButtonGroup().SetFocusedID(connectBtnNew)
	d.ButtonGroup().RunFocused()

	if v := d.fServer.Value(); v != "" {
		t.Errorf("Server Name = %q after New, want empty", v)
	}
	for name, got := range map[string]string{
		"Database Name":            d.fDatabase.Value(),
		"User Name":                d.fUser.Value(),
		"Password":                 d.fPassword.Value(),
		"Tenant ID":                d.fTenantID.Value(),
		"Client ID":                d.fClientID.Value(),
		"Host Name In Certificate": d.fHostCert.Value(),
		"Custom Properties":        d.fExtraProps.Text(),
	} {
		if got != "" {
			t.Errorf("%s = %q after New, want empty", name, got)
		}
	}
	if d.cbRemember.Checked() {
		t.Error("Remember Password stayed ticked after New")
	}
	if d.cbTrust.Checked() {
		t.Error("Trust Server Certificate stayed on after New")
	}
	if got := d.authMethod(); got != config.AuthSQLServer {
		t.Errorf("Authentication = %v after New, want SQL Server", got)
	}
	if got := config.AllEncryptModes()[d.ddEncrypt.Selected()]; got != config.EncryptMandatory {
		t.Errorf("Encrypt = %v after New, want Mandatory", got)
	}
	if !d.newRow(0) || d.savedCount() != 1 || d.history.Selected() != 0 || d.historyItems[0] != "[NEW]" {
		t.Errorf("after New: row 0 %q (new %v), %d saved, selected %d; want [NEW] selected over the 1 saved",
			d.historyItems[0], d.newRow(0), d.savedCount(), d.history.Selected())
	}
	if d.ButtonGroup().Enabled(connectBtnProfile) {
		t.Error("Profile... is enabled on an empty [NEW] form")
	}
	d.fServer.SetValue("typed")
	d.fUser.SetValue("sa")
	d.refreshConnStrPreview() // as leaving the field does
	if !d.ButtonGroup().Enabled(connectBtnProfile) {
		t.Error("Profile... stayed disabled once [NEW] had a server")
	}
	if d.historyItems[0] != "[NEW]" {
		t.Errorf("[NEW] row reads %q while typing, want it unchanged until a Connect", d.historyItems[0])
	}
	d.newAttemptFailed(d.connectOptions()) // what a failed Connect reports
	if d.historyItems[0] != "[NEW] typed,1433,,sa" {
		t.Errorf("[NEW] row reads %q after a failed Connect", d.historyItems[0])
	}
	d.fServer.SetValue("")
	d.fUser.SetValue("")
	// A second New reuses the one [NEW] row, back to a clean slate.
	d.newProfile = "half"
	d.ButtonGroup().Run(connectBtnNew)
	if !d.newRow(0) || d.savedCount() != 1 || len(d.historyConns) != 2 || d.historyItems[0] != "[NEW]" {
		t.Errorf("second New: rows %q, %d saved", d.historyItems, d.savedCount())
	}
	if d.ButtonGroup().Enabled(connectBtnDelete) {
		t.Error("Delete is enabled on the [NEW] row")
	}
	// An emptied Server field is what Show reads to pre-fill, so a reset
	// dialog reopens on the most recent connection rather than staying blank.
	d.Hide()
	d.Show()
	if d.fServer.Value() != "srv" || d.isNew || d.savedCount() != len(d.historyConns) {
		t.Errorf("reopening after New: Server Name %q, isNew %v; want the most recent connection and no [NEW] row",
			d.fServer.Value(), d.isNew)
	}
}

// In New, choosing a saved row must not move the rows under it: dropping the
// [NEW] row from OnSelect put the next connection under a double-click's
// second press (which then only selected it), and made Down from [NEW] read
// as unused, sending focus out of History.
func TestConnectLeavingNewKeepsTheRowsInPlace(t *testing.T) {
	d := twoPaneConnectDialog(t,
		config.Connection{Server: "first", User: "sa"},
		config.Connection{Server: "second", User: "sa"},
	)
	d.ButtonGroup().Run(connectBtnNew)
	want := d.historyConns[1].Server
	activated := ""
	d.history.OnActivate = func(i int) { activated = d.historyConns[i].Server }
	r := d.history.Bounds()
	for range 2 {
		d.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+1, tcell.Button1, 0))
		d.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+1, tcell.ButtonNone, 0))
	}
	if activated != want || d.fServer.Value() != want || d.isNew {
		t.Errorf("double-click on %s in New activated %q, form %q, isNew %v", want, activated, d.fServer.Value(), d.isNew)
	}
	if !d.newRow(0) || d.historyItems[0] != "[NEW]" || d.history.Selected() != 1 {
		t.Errorf("after leaving New: rows %q, selected %d; want [NEW] kept and the chosen row highlighted",
			d.historyItems, d.history.Selected())
	}

	d.ButtonGroup().Run(connectBtnNew)
	d.setFocus(0)
	d.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	if d.focusedWidget() != d.history || d.fServer.Value() != want || d.history.Selected() != 1 {
		t.Errorf("Down from [NEW]: focus %T, form %q, selected %d", d.focusedWidget(), d.fServer.Value(), d.history.Selected())
	}
	// Back up onto [NEW] is New again: an empty form, History keeping focus.
	d.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModNone))
	if !d.isNew || d.fServer.Value() != "" || d.focusedWidget() != d.history {
		t.Errorf("Up onto [NEW]: isNew %v, form %q, focus %T", d.isNew, d.fServer.Value(), d.focusedWidget())
	}
}

// A New connection typed to match a saved profile's server, port, database
// and login is that profile's key: connecting it under another Profile... name
// would rename the saved profile, so Connect refuses it and dials nothing.
func TestConnectNewNamedLikeASavedConnectionIsRefused(t *testing.T) {
	d := twoPaneConnectDialog(t, config.Connection{Server: "srv", User: "sa", Profile: "Saved"})
	d.ButtonGroup().Run(connectBtnNew)
	d.fServer.SetValue("srv")
	d.fUser.SetValue("sa")
	d.newProfile = "Other"
	d.connectFromForm()
	if d.connecting || !d.app.alertDialog().Visible() {
		t.Fatalf("connecting %v, alert shown %v; want refused with an alert", d.connecting, d.app.alertDialog().Visible())
	}
	if p := d.app.cfg.Connections[0].Profile; p != "Saved" {
		t.Errorf("saved profile renamed to %q", p)
	}
	// Another database on the same server is another connection: allowed.
	d.app.alertDialog().Hide()
	d.fDatabase.SetValue("other")
	if err := d.newProfileClash("Other", d.connectOptions().GeneratedName()); err != nil {
		t.Errorf("a new profile for another database was refused: %v", err)
	}
}

// A New left for a saved row leaves nothing behind: reopening drops the [NEW]
// row (no orphan, nothing saved for it) and the highlight stays on the row the
// form came from even once edited, not the next one up the shortened list.
func TestConnectLeavingNewLeavesNoOrphan(t *testing.T) {
	d := twoPaneConnectDialog(t,
		config.Connection{Server: "first", User: "sa"},
		config.Connection{Server: "second", User: "sa"},
	)
	saved := len(d.app.cfg.Connections)
	d.ButtonGroup().Run(connectBtnNew)
	d.fServer.SetValue("half-typed")
	d.history.SetSelected(1)
	d.applyHistory(1)
	want := d.historyConns[1].Server
	d.fDatabase.SetValue("edited")
	d.Hide()
	d.Show()
	if d.newRowShown || len(d.historyConns) != saved || len(d.app.cfg.Connections) != saved {
		t.Fatalf("reopened: [NEW] shown %v, %d rows, %d saved; want the %d saved alone", d.newRowShown, len(d.historyConns), len(d.app.cfg.Connections), saved)
	}
	if got := d.historyConns[d.history.Selected()].Server; got != want || d.fServer.Value() != want {
		t.Errorf("reopened on %q highlighted, form %q; want %q", got, d.fServer.Value(), want)
	}
}

// A profiled entry saved without a Name (legacy or hand-edited) is no key a
// new connection's name can clash with before the form has one.
func TestConnectNewProfileIgnoresUnnamedEntries(t *testing.T) {
	d := twoPaneConnectDialog(t)
	d.app.cfg.Connections = append(d.app.cfg.Connections, config.Connection{Server: "x", Profile: "Prod"})
	if err := d.newProfileClash("MyProfile", ""); err != nil {
		t.Errorf("naming a new connection beside an unnamed profiled entry: %v", err)
	}
	if err := d.newProfileClash("prod", ""); err == nil {
		t.Error("the name the unnamed entry has was taken")
	}
}

// Delete asks before removing, and No leaves the saved connections alone.
func TestConnectDeleteAsksFirst(t *testing.T) {
	scratchConfigHome(t)
	d := twoPaneConnectDialog(t,
		config.Connection{Server: "keep", User: "sa"},
		config.Connection{Server: "drop", User: "sa"},
	)
	d.ButtonGroup().SetFocusedID(connectBtnDelete)
	d.ButtonGroup().RunFocused()
	if !d.app.confirmDialog().Visible() {
		t.Fatal("Delete removed the connection without asking")
	}
	// Escape answers No.
	d.app.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
	if len(d.app.cfg.Connections) != 2 {
		t.Fatalf("answering No deleted anyway: %d connections left, want 2", len(d.app.cfg.Connections))
	}

	d.ButtonGroup().SetFocusedID(connectBtnDelete)
	d.ButtonGroup().RunFocused()
	answerDelete(t, d.app, false)

	if len(d.app.cfg.Connections) != 1 || d.app.cfg.Connections[0].Server != "keep" {
		t.Fatalf("after Yes the saved connections are %+v, want only \"keep\"", d.app.cfg.Connections)
	}
	// The pane and the form both follow: the deleted row was the selected one.
	if len(d.historyConns) != 1 || d.historyConns[0].Server != "keep" {
		t.Errorf("History still lists %+v", d.historyConns)
	}
	if d.fServer.Value() != "keep" {
		t.Errorf("right pane shows %q after the delete, want the row that took its place", d.fServer.Value())
	}
}

// Deleting the last saved connection empties the form rather than leaving it
// showing a connection that no longer exists.
func TestConnectDeleteOfTheLastRowClearsTheForm(t *testing.T) {
	scratchConfigHome(t)
	d := twoPaneConnectDialog(t, config.Connection{Server: "only", User: "sa"})
	d.ButtonGroup().SetFocusedID(connectBtnDelete)
	d.ButtonGroup().RunFocused()
	answerDelete(t, d.app, false)

	if len(d.historyConns) != 0 {
		t.Fatalf("History still holds %d rows", len(d.historyConns))
	}
	if d.fServer.Value() != "" {
		t.Errorf("Server Name = %q after deleting the last connection, want empty", d.fServer.Value())
	}
	if d.history.Selected() >= 0 {
		t.Errorf("History selection = %d on an empty list, want -1", d.history.Selected())
	}
	if d.ButtonGroup().Enabled(connectBtnDelete) {
		t.Error("Delete is still live with nothing left to delete")
	}
}

// Every button but Cancel refuses to act while it is drawn gated — otherwise a
// greyed button quietly works anyway, which is worse than a dead one.
func TestConnectGatedButtonsDoNothing(t *testing.T) {
	d := twoPaneConnectDialog(t)
	if d.ButtonGroup().Enabled(connectBtnConnect) {
		t.Fatal("Connect is not gated on an empty Server Name")
	}
	d.ButtonGroup().SetFocusedID(connectBtnConnect)
	d.ButtonGroup().RunFocused()
	if d.connecting {
		t.Error("Connect dialled with no server name")
	}
	d.ButtonGroup().SetFocusedID(connectBtnDelete)
	d.ButtonGroup().RunFocused()
	if d.app.confirmDialog().Visible() {
		t.Error("Delete asked about a connection that isn't there")
	}
}

// The button row is the Tab stop past either end of the ring, crossed with
// Left/Right. It replaced F1, which cycled the buttons from anywhere in the form
// and was the only keyboard way to reach them — F1 is Help everywhere else.
func TestConnectTabReachesTheButtonRow(t *testing.T) {
	d := twoPaneConnectDialog(t, config.Connection{Server: "srv1", User: "sa"})
	key := func(k tcell.Key) { d.HandleKey(tcell.NewEventKey(k, "", tcell.ModNone)) }

	// Backtab from History, the ring's first stop.
	if d.focusedWidget() != d.history {
		t.Fatal("setup: the dialog did not open on History")
	}
	key(tcell.KeyBacktab)
	if !d.onButtons() || d.ButtonGroup().FocusedID() != connectBtnConnect {
		t.Fatalf("Backtab from History: onButtons=%v button=%s, want the row on Connect", d.onButtons(), d.ButtonGroup().FocusedID())
	}
	if d.FocusedClipboardTarget() != nil {
		t.Error("a field still answers Copy/Paste while the buttons have focus")
	}
	server := d.fServer.Value()
	d.HandleKey(tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone))
	if d.fServer.Value() != server {
		t.Error("a letter typed on the button row edited a field")
	}

	seen := map[widgets.ButtonID]bool{d.ButtonGroup().FocusedID(): true}
	for range d.ButtonGroup().Len() {
		key(tcell.KeyLeft)
		seen[d.ButtonGroup().FocusedID()] = true
	}
	if d.ButtonGroup().FocusedID() != connectBtnDelete {
		t.Errorf("Left stopped on button %s, want Delete at the left end", d.ButtonGroup().FocusedID())
	}
	for range d.ButtonGroup().Len() {
		key(tcell.KeyRight)
		seen[d.ButtonGroup().FocusedID()] = true
	}
	if d.ButtonGroup().FocusedID() != connectBtnCancel || len(seen) != d.ButtonGroup().Len() {
		t.Errorf("Right ended on %s having reached %d of %d buttons", d.ButtonGroup().FocusedID(), len(seen), d.ButtonGroup().Len())
	}

	// Tab off the row lands on the ring's first stop, with Connect — what Enter
	// in a field fires — highlighted again.
	key(tcell.KeyTab)
	if d.onButtons() || d.focusedWidget() != d.history || d.ButtonGroup().FocusedID() != connectBtnConnect {
		t.Errorf("Tab off the row: onButtons=%v focused=%T button=%s", d.onButtons(), d.focusedWidget(), d.ButtonGroup().FocusedID())
	}

	// F1 no longer moves the highlight.
	key(tcell.KeyF1)
	if d.ButtonGroup().FocusedID() != connectBtnConnect || d.onButtons() {
		t.Errorf("F1 moved the button focus to %s", d.ButtonGroup().FocusedID())
	}
}

func TestConnectInnerFormNavigationRestoresDefaultButton(t *testing.T) {
	d := twoPaneConnectDialog(t, config.Connection{Server: "saved", User: "fixture"})
	d.setFocus(len(d.focusable))
	for range d.ButtonGroup().Len() {
		d.HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", 0))
	}
	if d.ButtonGroup().FocusedID() != connectBtnDelete {
		t.Fatal("fixture did not select Delete on the button row")
	}
	x, y := d.fServer.InputX()+1, d.fServer.Bounds().Y
	d.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	d.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	d.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if d.focusedWidget() != d.ddAuth || d.ButtonGroup().FocusedID() != connectBtnConnect {
		t.Fatal("inner field navigation retained a destructive default button")
	}
}

// Left/Right step over a gated button, so the highlight never rests on one
// Enter would refuse.
func TestConnectButtonRowSkipsGatedButtons(t *testing.T) {
	d := twoPaneConnectDialog(t) // no history: Delete is gated
	if d.ButtonGroup().Enabled(connectBtnDelete) {
		t.Fatal("setup: Delete is live with nothing to delete")
	}
	d.setFocus(0)
	d.moveFocus(-1) // back past the first stop is the row
	if !d.onButtons() {
		t.Fatal("Backtab from the first stop did not reach the button row")
	}
	d.ButtonGroup().SetFocusedID(connectBtnNew)
	d.HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
	if d.ButtonGroup().FocusedID() != connectBtnNew {
		t.Errorf("Left from New moved to %s, onto gated Delete", d.ButtonGroup().FocusedID())
	}
}

// The highlighted History row and the right pane must agree on a reopened
// dialog: the list survives Hide, and a connection made in between renumbers
// every row.
func TestConnectHistoryHighlightFollowsTheForm(t *testing.T) {
	d := twoPaneConnectDialog(t,
		config.Connection{Server: "oldest", User: "sa"},
		config.Connection{Server: "middle", User: "sa"},
		config.Connection{Server: "newest", User: "sa"},
	)
	// Row 2 is "oldest"; pick it, then reopen with the form still on it.
	d.history.SetSelected(2)
	d.applyHistory(2)
	d.Hide()
	d.Show()
	if got := d.history.Selected(); got != 2 {
		t.Errorf("History highlight = row %d, want the row the form shows (2)", got)
	}
	if d.fServer.Value() != "oldest" {
		t.Errorf("right pane = %q, want oldest", d.fServer.Value())
	}
}

// A connection picked from History is identified by the head of its server
// name, so the pre-filled fields read from their first column — SetValue alone
// leaves a value longer than the box showing its tail.
func TestConnectPreFillReadsFromTheStart(t *testing.T) {
	long := "a-very-long-server-name.corp.example.com"
	d := twoPaneConnectDialog(t, config.Connection{
		Server: long, Port: 1433, User: "sa", Database: "AdventureWorks2022",
	})
	if got := drawnFieldText(d.fServer); got == "" || !strings.HasPrefix(long, got) {
		t.Errorf("Server Name shows %q, want the start of %q", got, long)
	}
	if d.fServer.Value() != long {
		t.Errorf("Server Name value = %q, want %q", d.fServer.Value(), long)
	}
}
