package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func typeProfileName(d *ProfileDialog, s string) {
	for _, r := range s {
		d.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
}

func TestProfileAllowBindingAppliesOfferedIdentityAndCancelsDraft(t *testing.T) {
	d := withScreen(NewProfileDialog(), tuikittest.NewScreen(100, 30))
	var accepted []config.AllowClass
	show := func() {
		d.ShowProfile(config.Connection{Server: "s", Profile: "dev", MaxAllow: config.AllowRead},
			func(_ string, allow config.AllowClass) error {
				accepted = append(accepted, allow)
				return nil
			})
	}
	d.allowChoice.SetValues([]config.AllowClass{config.AllowAdmin, config.AllowRead})
	show()
	if d.allow() != config.AllowRead {
		t.Fatal("profile prefill selected an index from AllAllowClasses rather than the offered value")
	}
	d.HandleKey(key(tcell.KeyTab))
	d.HandleKey(key(tcell.KeyF4))
	d.HandleKey(key(tcell.KeyUp))
	if !d.ddAllow.OverlayActive() || d.allow() != config.AllowAdmin || len(accepted) != 0 {
		t.Fatal("allow browsing committed the draft or used the wrong option identity")
	}
	d.HandleKey(key(tcell.KeyEscape))
	d.HandleKey(key(tcell.KeyEscape))
	show()
	if d.allow() != config.AllowRead || len(accepted) != 0 {
		t.Fatal("cancelled allow draft leaked into the next showing")
	}
	d.allowChoice.Select(config.AllowAdmin)
	d.HandleKey(key(tcell.KeyEnter))
	if len(accepted) != 1 || accepted[0] != config.AllowAdmin || d.Visible() {
		t.Fatal("OK did not deliver the typed draft ceiling")
	}
}

// openProfile selects History row i and presses Profile....
func openProfile(t *testing.T, d *ConnectDialog, i int) *ProfileDialog {
	t.Helper()
	d.history.SetSelected(i)
	d.applyHistory(i)
	d.ButtonGroup().SetFocusedID(connectBtnProfile)
	d.ButtonGroup().RunFocused()
	pd := d.app.profileDialog()
	if !pd.Visible() {
		t.Fatal("Profile... did not open the Profile dialog")
	}
	return pd
}

func TestConnectProfileNamesTheSelectedConnection(t *testing.T) {
	scratchConfigHome(t)
	d := twoPaneConnectDialog(t,
		config.Connection{Server: "older", User: "sa"},
		config.Connection{Server: "newer", User: "sa"},
	)
	d.app.setScreen(&eventQScreen{Screen: tuikittest.NewScreen(120, 40), q: make(chan tcell.Event, 32)})
	root := &explorerNode{label: "older", data: nodeData{
		Type: NodeServer, conn: &dbconn.ServerConn{Opts: config.Connection{Server: "older", User: "sa"}},
	}}
	node := &explorerNode{label: "Tables", explorerItem: explorerItem{Parent: root}, data: nodeData{Type: NodeTables}}
	d.app.detailBrowser = NewDetailBrowser("Object Explorer Details")
	d.app.detailBrowser.cache[node] = &detailResult{cols: []string{"Name"}}
	d.app.detailBrowser.ShowNodeDetails(d.app, node)
	// Row 1 is "older" (History is most recent first): not the first row, so a
	// dialog ignoring the selection fails.
	pd := openProfile(t, d, 1)
	if pd.connection.Text() != "older,1433,,sa" || pd.fName.Value() != "" || pd.allow() != config.AllowAdmin {
		t.Fatalf("dialog opened on %q, name %q, allow %q", pd.connection.Text(), pd.fName.Value(), pd.allow())
	}
	typeProfileName(pd, "dev")
	// F4 opens the list, as in the Connect dialog; Enter there picks the item
	// rather than pressing OK. Enter on the closed dropdown opens it again (the
	// widget gets Enter first: dialogs.FieldRingKey), so OK is pressed from the
	// name field.
	pd.HandleKey(key(tcell.KeyTab))
	pd.HandleKey(key(tcell.KeyF4))
	for range 3 {
		pd.HandleKey(key(tcell.KeyUp))
	}
	pd.HandleKey(key(tcell.KeyEnter))
	if !pd.Visible() || pd.allow() != config.AllowRead {
		t.Fatalf("Enter on the open list: visible %v, allow %q", pd.Visible(), pd.allow())
	}
	pd.HandleKey(key(tcell.KeyEnter))
	if !pd.Visible() || !pd.ddAllow.OverlayActive() {
		t.Fatalf("Enter on the closed dropdown: visible %v, list open %v", pd.Visible(), pd.ddAllow.OverlayActive())
	}
	pd.HandleKey(key(tcell.KeyEscape))
	pd.HandleKey(key(tcell.KeyBacktab))
	pd.HandleKey(key(tcell.KeyEnter))
	if pd.Visible() {
		t.Fatalf("OK left the dialog open: %q", pd.status.Text())
	}

	got, err := d.app.cfg.ProfileByName("dev")
	if err != nil || got.Server != "older" {
		t.Fatalf("ProfileByName(dev) = %+v, %v", got, err)
	}
	if got.MaxAllow != config.AllowRead {
		t.Errorf("ceiling %q, want read", got.MaxAllow)
	}
	if d.app.detailBrowser.title != "dev — Tables" ||
		d.app.detailBrowser.Title() != "Object Explorer Details" {
		t.Fatal("renaming a profile must update the shown object's connection heading, not its tab")
	}
	// History shows the name first and keeps the highlight on the entry.
	if i := d.history.Selected(); d.historyConns[i].Server != "older" {
		t.Errorf("highlight moved to %q", d.historyConns[i].Server)
	}
	if label := matchLabel(d.historyConns[d.history.Selected()]); label != "[dev] older,1433,,sa" {
		t.Errorf("History label %q", label)
	}
	// Saved to disk: a fresh Load sees it.
	savesInFlight.Wait()
	if p, err := config.Load().ProfileByName("dev"); err != nil || p.Server != "older" {
		t.Errorf("not saved: %+v, %v", p, err)
	}
}

func TestConnectDeleteProfileRetitlesShownDetailsWithoutReload(t *testing.T) {
	scratchConfigHome(t)
	conn := config.Connection{Server: "sql.example.com", User: "sa"}
	d := twoPaneConnectDialog(t, conn)
	d.app.setScreen(&eventQScreen{Screen: tuikittest.NewScreen(120, 40), q: make(chan tcell.Event, 32)})
	if err := d.app.cfg.SetProfile(conn.GeneratedName(), "Daily", config.AllowRead); err != nil {
		t.Fatal(err)
	}
	d.reloadHistory()
	root := &explorerNode{label: conn.Server, data: nodeData{Type: NodeServer, conn: &dbconn.ServerConn{Opts: conn}}}
	node := &explorerNode{label: "Tables", explorerItem: explorerItem{Parent: root}, data: nodeData{Type: NodeTables}}
	db := NewDetailBrowser("Object Explorer Details")
	d.app.detailBrowser = db
	result := &detailResult{cols: []string{"Name"}}
	db.cache[node] = result
	db.ShowNodeDetails(d.app, node)
	grid := db.grid
	if db.title != "Daily — Tables" {
		t.Fatal("fixture did not use its saved profile")
	}
	d.history.SetSelected(0)
	d.deleteSelectedHistory()
	answerDelete(t, d.app, false)
	if db.title != "sql.example.com — Tables" || db.Title() != "Object Explorer Details" {
		t.Fatalf("deleted profile left a stale caption: %q", db.title)
	}
	if db.grid != grid || db.cache[node] != result || db.currentNode != node {
		t.Fatal("profile deletion must only retitle, not reload the current details")
	}
	savesInFlight.Wait()
}

func TestConnectProfileRefusesBadAndDuplicateNames(t *testing.T) {
	scratchConfigHome(t)
	a := config.Connection{Server: "a", User: "sa"}
	d := twoPaneConnectDialog(t, a, config.Connection{Server: "b", User: "sa"})
	if err := d.app.cfg.SetProfile(a.GeneratedName(), "dev", config.AllowRead); err != nil {
		t.Fatal(err)
	}
	d.reloadHistory()
	pd := openProfile(t, d, 0) // "b"
	for _, name := range []string{"DEV", "-x", "a b"} {
		pd.fName.SetValue(name)
		pd.HandleKey(key(tcell.KeyEnter))
		if !pd.Visible() || pd.status.Text() == "" {
			t.Errorf("%q: closed %v, status %q — want it refused in place", name, !pd.Visible(), pd.status.Text())
		}
	}
	if p, _ := d.app.cfg.ProfileByName("dev"); p.Server != "a" {
		t.Errorf("dev moved to %q", p.Server)
	}
	// Escape cancels with nothing applied.
	pd.HandleKey(key(tcell.KeyEscape))
	if pd.Visible() {
		t.Error("Escape left the dialog open")
	}
}

// Clearing the name turns the entry back into a plain recent connection.
func TestConnectProfileClears(t *testing.T) {
	scratchConfigHome(t)
	a := config.Connection{Server: "a", User: "sa"}
	d := twoPaneConnectDialog(t, a)
	if err := d.app.cfg.SetProfile(a.GeneratedName(), "dev", config.AllowWrite); err != nil {
		t.Fatal(err)
	}
	d.reloadHistory()
	pd := openProfile(t, d, 0)
	if pd.fName.Value() != "dev" || pd.allow() != config.AllowWrite {
		t.Fatalf("pre-fill %q/%q, want dev/write", pd.fName.Value(), pd.allow())
	}
	pd.fName.SetValue("")
	pd.HandleKey(key(tcell.KeyEnter))
	if c := d.app.cfg.Connections[0]; c.Profile != "" || c.MaxAllow != "" {
		t.Errorf("after clearing: %q/%q", c.Profile, c.MaxAllow)
	}
	if label := matchLabel(d.historyConns[0]); label != "a,1433,,sa" {
		t.Errorf("label %q", label)
	}
}

func TestConnectProfileIsGatedWithoutASelection(t *testing.T) {
	d := twoPaneConnectDialog(t)
	if d.ButtonGroup().Enabled(connectBtnProfile) {
		t.Fatal("Profile... is live with no History row")
	}
	d.ButtonGroup().SetFocusedID(connectBtnProfile)
	d.ButtonGroup().RunFocused()
	if d.app.profileDialog().Visible() {
		t.Error("a gated Profile... opened the dialog")
	}
}

// The button row is reachable by Tab, past either end of the ring.
func TestProfileDialogButtonRowByKeyboard(t *testing.T) {
	scratchConfigHome(t)
	d := twoPaneConnectDialog(t, config.Connection{Server: "a", User: "sa"})
	pd := openProfile(t, d, 0)
	typeProfileName(pd, "x")
	pd.HandleKey(key(tcell.KeyTab))
	pd.HandleKey(key(tcell.KeyTab))
	if !pd.ButtonsFocused() || pd.FocusedButton() != 0 {
		t.Fatalf("two Tabs: onButtons %v btn %d, want OK", pd.ButtonsFocused(), pd.FocusedButton())
	}
	pd.HandleKey(key(tcell.KeyRight))
	pd.HandleKey(key(tcell.KeyEnter)) // Cancel
	if pd.Visible() || d.app.cfg.Connections[0].Profile != "" {
		t.Errorf("Cancel: visible %v, profile %q", pd.Visible(), d.app.cfg.Connections[0].Profile)
	}
}

// The Profile dialog takes text, so it hosts the clipboard; on a button it
// answers an explicit nil.
func TestProfileDialogClipboardTarget(t *testing.T) {
	pd := NewProfileDialog()
	pd.ShowProfile(config.Connection{Server: "a"}, nil)
	if pd.FocusedClipboardTarget() == nil {
		t.Error("no clipboard target on the name field")
	}
	pd.HandleKey(key(tcell.KeyBacktab))
	if pd.FocusedClipboardTarget() != nil {
		t.Error("a clipboard target on the button row")
	}
}

// showProfileOnScreen opens a Profile dialog drawn once on a screen, so its
// widgets have their bounds, and counts the accepts.
func showProfileOnScreen(t *testing.T) (*ProfileDialog, *tuikittest.Screen, *int) {
	t.Helper()
	pd := NewProfileDialog()
	scr := tuikittest.NewScreen(100, 40)
	pd.SetScreen(scr)
	accepts := 0
	pd.ShowProfile(config.Connection{Server: "a"}, func(string, config.AllowClass) error {
		accepts++
		return nil
	})
	pd.Draw(scr)
	return pd, scr, &accepts
}

func mouseAt(d interface{ HandleMouse(*tcell.EventMouse) bool }, x, y int, b tcell.ButtonMask) bool {
	return d.HandleMouse(tcell.NewEventMouse(x, y, b, tcell.ModNone))
}

// A click on Allowed Operations opens its list and leaves it open. The click
// opened it and then focused the drop-down, and focusing blurred every entry
// first, the target too: DropDown.Focus(false) closed the list again.
func TestProfileDialogClickOpensTheAllowedOperationsList(t *testing.T) {
	pd, _, _ := showProfileOnScreen(t)
	b := pd.ddAllow.Bounds()
	mouseAt(pd, b.Right()-2, b.Y, tcell.Button1)
	mouseAt(pd, b.Right()-2, b.Y, tcell.ButtonNone)
	if !pd.ddAllow.OverlayActive() {
		t.Fatal("a click on the drop-down did not leave its list open")
	}
	if !pd.ddAllow.Focused() || pd.fName.Focused() {
		t.Error("the click did not focus the drop-down")
	}
}

// The list owns its press through release, even when dragged onto OK.
func TestProfileDialogDragFromAListPickDoesNotPressOK(t *testing.T) {
	pd, scr, accepts := showProfileOnScreen(t)
	b := pd.ddAllow.Bounds()
	mouseAt(pd, b.Right()-2, b.Y, tcell.Button1)
	mouseAt(pd, b.Right()-2, b.Y, tcell.ButtonNone)
	pd.Draw(scr)
	mouseAt(pd, b.Right()-3, b.Y+1, tcell.Button1) // the first item
	if pd.ddAllow.OverlayActive() {
		t.Fatal("the pick did not land — test premise is wrong")
	}
	okX, by := pd.ButtonRowStartX(profileButtons)+2, pd.ButtonRowY()
	mouseAt(pd, okX, by, tcell.Button1)
	if *accepts != 0 || !pd.Visible() {
		t.Fatal("a drag from a list pick pressed OK")
	}
	mouseAt(pd, okX, by, tcell.ButtonNone)
	typeProfileName(pd, "x")
	mouseAt(pd, okX, by, tcell.Button1)
	if *accepts != 1 {
		t.Error("a fresh click on OK did not accept — the test's button position is wrong")
	}
}

func TestProfileDialogDragOutOfTheNameFieldDoesNotPressOK(t *testing.T) {
	pd, _, accepts := showProfileOnScreen(t)
	typeProfileName(pd, "prod")
	r, by := pd.Rect(), pd.ButtonRowY()
	if got := dragOutOf(t, pd, pd.fName, r.Right()-2, by); got != "prod" {
		t.Errorf("selected %q, want %q — the selection froze when the drag left the field", got, "prod")
	}
	for mx := r.X; mx < r.Right(); mx++ {
		mouseAt(pd, mx, by, tcell.Button1)
	}
	if *accepts != 0 || !pd.Visible() {
		t.Error("a selection drag across the button row pressed a button")
	}
}

func TestProfileDialogKeepsTheWheelInsideTheModal(t *testing.T) {
	pd, _, _ := showProfileOnScreen(t)
	b := pd.fName.Bounds()
	if !mouseAt(pd, b.X+1, b.Y, tcell.WheelDown) {
		t.Error("a wheel tick inside the form leaked to the host")
	}
	if !mouseAt(pd, 0, 0, tcell.WheelDown) {
		t.Error("a wheel tick outside the modal box leaked")
	}
}

func TestProfileDialogClearsRefusalOnEveryNameEdit(t *testing.T) {
	for _, edit := range []string{"key", "cut", "paste"} {
		t.Run(edit, func(t *testing.T) {
			pd := withScreen(NewProfileDialog(), tuikittest.NewScreen(100, 40))
			pd.ShowProfile(config.Connection{Server: "a", Profile: "dev"}, func(string, config.AllowClass) error {
				return errRefused
			})
			pd.HandleKey(key(tcell.KeyEnter))
			if !pd.Visible() || pd.status.Text() == "" {
				t.Fatal("fixture did not refuse the name")
			}
			target := pd.FocusedClipboardTarget()
			if target != pd.fName {
				t.Fatal("name field lost focus on refusal")
			}
			target.SelectAll()
			switch edit {
			case "key":
				typeProfileName(pd, "new")
			case "cut":
				target.Cut()
			case "paste":
				target.Paste("new")
			}
			if pd.status.Text() != "" || pd.fName.Value() == "dev" {
				t.Fatal("editing the name left a stale refusal")
			}
		})
	}
}

func TestProfileDialogNativeRowsRetainLayoutAndLiveErrorStyle(t *testing.T) {
	pd, scr, _ := showProfileOnScreen(t)
	inner := pd.InnerRect()
	if name, allow := pd.fName.Bounds(), pd.ddAllow.Bounds(); name.X != inner.X+1 ||
		name.Y != inner.Y+3 || allow.X != name.X || allow.Y != name.Y+1 {
		t.Fatalf("field positions changed: name=%+v allow=%+v", name, allow)
	}
	if !strings.Contains(scr.Row(inner.Y+6), "gossms profile test <name>") ||
		!strings.Contains(scr.Row(inner.Y+7), "An empty name") {
		t.Fatal("native form lost the profile guidance")
	}
	pd.fName.SetValue("-invalid")
	pd.HandleKey(key(tcell.KeyEnter))
	palette := *theme.Active()
	defer theme.SetPalette(palette)
	for _, p := range []theme.Palette{theme.Default, theme.MCRetro, theme.Light, theme.Classic, theme.Norton} {
		theme.SetPalette(p)
		pd.Draw(scr)
		x, y, ok := scr.Find(pd.status.Text())
		if !ok || y != pd.ButtonRowY()-2 {
			t.Fatal("native form lost or moved the validation error")
		}
		if scr.StyleAt(x, y).GetForeground() != theme.Active().DialogError {
			t.Fatal("validation error did not follow the live palette")
		}
	}
}

func TestProfileDialogRetiresNameDragOnResizeAndHidesClipboard(t *testing.T) {
	pd, scr, accepts := showProfileOnScreen(t)
	typeProfileName(pd, "prod")
	b := pd.fName.Bounds()
	mouseAt(pd, pd.fName.InputX()+1, b.Y, tcell.Button1)
	scr.SetSize(60, 18)
	pd.Relayout()
	pd.Draw(scr)
	x, y := pd.ButtonRowStartX(profileButtons)+2, pd.ButtonRowY()
	mouseAt(pd, x, y, tcell.Button1)
	if *accepts != 0 || !pd.Visible() {
		t.Fatal("resized field drag activated OK")
	}
	mouseAt(pd, x, y, tcell.ButtonNone)
	mouseAt(pd, x, y, tcell.Button1)
	if *accepts != 1 || pd.Visible() {
		t.Fatal("fresh press after resize did not accept")
	}
	if pd.FocusedClipboardTarget() != nil ||
		pd.FocusClipboardTargetAt(pd.fName.InputX()+1, pd.fName.Bounds().Y) {
		t.Fatal("hidden profile retained a clipboard target")
	}
}

// New then Profile... names the connection being typed, never the saved one
// that was highlighted: it once renamed that one (localhost's "SqlServer"
// profile became the name meant for 127.0.0.1). The name is saved with the
// connection once it succeeds, and choosing a saved row leaves New.
func TestConnectProfileAfterNewNamesTheNewConnection(t *testing.T) {
	scratchConfigHome(t)
	d := twoPaneConnectDialog(t, config.Connection{Server: `localhost\SQLEXPRESS`, User: "rust"})
	if err := d.app.cfg.SetProfile(d.historyConns[0].GeneratedName(), "SqlServer", config.AllowAdmin); err != nil {
		t.Fatal(err)
	}
	d.ButtonGroup().Run(connectBtnNew)
	d.fServer.SetValue(`127.0.0.1\SQLEXPRESS`)
	d.fUser.SetValue("rust")
	d.ButtonGroup().Run(connectBtnProfile)
	pd := d.app.profileDialog()
	if pd.connection.Text() != `127.0.0.1\SQLEXPRESS,1433,,rust` || pd.fName.Value() != "" {
		t.Fatalf("Profile... opened on %q named %q, want the new connection, unnamed", pd.connection.Text(), pd.fName.Value())
	}
	typeProfileName(pd, "sqlserver")
	pd.HandleKey(key(tcell.KeyEnter))
	if !pd.Visible() || !strings.Contains(pd.status.Text(), "already used") {
		t.Fatalf("a name the saved connection has was taken: visible %v, %q", pd.Visible(), pd.status.Text())
	}
	pd.fName.SetValue("Loopback")
	pd.HandleKey(key(tcell.KeyEnter))
	if pd.Visible() || !d.newRow(d.history.Selected()) {
		t.Fatalf("OK: visible %v, selected row %d", pd.Visible(), d.history.Selected())
	}
	if l := d.historyItems[0]; l != "[Loopback]" {
		t.Errorf("[NEW] row reads %q, want the profile name alone", l)
	}
	d.newAttemptFailed(d.connectOptions()) // what a failed Connect reports
	if l := d.historyItems[0]; !strings.HasPrefix(l, "[Loopback] ") || !strings.HasSuffix(l, ",1433,,rust") || !d.isNew {
		t.Errorf("after a failed Connect the row reads %q (isNew %v), want the name then the connection", l, d.isNew)
	}
	if c := d.app.cfg.Connections[0]; c.Profile != "SqlServer" {
		t.Fatalf("the saved connection was renamed to %q", c.Profile)
	}
	d.app.rememberConnection(d.connectOptions()) // what a successful Connect saves
	if got, err := d.app.cfg.ProfileByName("Loopback"); err != nil || got.Server != `127.0.0.1\SQLEXPRESS` {
		t.Fatalf("ProfileByName(Loopback) = %+v, %v", got, err)
	}
	if got, err := d.app.cfg.ProfileByName("SqlServer"); err != nil || got.Server != `localhost\SQLEXPRESS` {
		t.Fatalf("ProfileByName(SqlServer) = %+v, %v", got, err)
	}

	d.reloadHistory()
	d.history.SetSelected(2)
	d.applyHistory(2)
	if d.isNew || d.fServer.Value() != `localhost\SQLEXPRESS` || d.historyConns[d.history.Selected()].Profile != "SqlServer" {
		t.Fatalf("choosing a saved row: isNew %v, form %q, highlight %+v", d.isNew, d.fServer.Value(), d.historyConns[d.history.Selected()])
	}
}
