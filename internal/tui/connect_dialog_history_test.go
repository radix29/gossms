package tui

import (
	"github.com/radix29/tuikit/dialogs"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/vt"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/tuikittest"
)

// twoPaneConnectDialog opens the dialog on a terminal wide enough for the
// History pane, with saved connections for it to list.
func twoPaneConnectDialog(t *testing.T, saved ...config.Connection) *ConnectDialog {
	t.Helper()
	a := newTestApp()
	a.setScreen(tuikittest.NewScreen(120, 40))
	// Through AddOrUpdate, as a real connect saves them: Config.Save replays
	// only recorded operations onto the file, so a list assigned directly
	// would vanish at the first save (a Delete, say).
	for _, c := range saved {
		a.cfg.AddOrUpdate(c)
	}
	d := withScreen(NewConnectDialog(a), a.screen)
	d.Show()
	d.Draw(a.screen)
	if !d.twoPane {
		t.Fatalf("a %d-column terminal did not get the History pane", 120)
	}
	return d
}

// A long server or database name used to fill the row's width, so the user —
// what tells two entries for one server apart — was clipped off. The budgets
// once filled the 30-column pane without the ListBox's two-column marker, so
// win10cli.fritz.box / HealthClinic still cut ",sa". The login never clips;
// the database gives up room first, then the server.
func TestMatchLabelClipsServerAndDatabase(t *testing.T) {
	cases := []struct {
		c    config.Connection
		want string
	}{
		{config.Connection{Server: "srv", Database: "db", User: "sa"}, "srv,1433,db,sa"},
		{config.Connection{Server: "win10cli.fritz.box", Database: "HealthClinic", User: "sa"},
			"win10cli.fr…,1433,Healt…,sa"},
		{config.Connection{Server: "sql01.corp.example.com", Port: 1444, Database: "AdventureWorks2022", User: "sa"},
			"sql01.corp.…,1444,Adven…,sa"},
		// Exactly the budget: nothing is clipped.
		{config.Connection{Server: "1234567890", Database: "12345678", User: "sa"},
			"1234567890,1433,12345678,sa"},
		// A short server leaves its room to the database.
		{config.Connection{Server: "srv", Database: "AdventureWorks2022", User: "sa"},
			"srv,1433,AdventureWorks…,sa"},
		// A profile name leads, and the server and database share what is left.
		{config.Connection{Profile: "dev", Server: "win10cli.fritz.box", Database: "HealthClinic", User: "sa"},
			"[dev] win10…,1433,Healt…,sa"},
		{config.Connection{Profile: "a-very-long-profile", Server: "srv", User: "sa"},
			"[a-very-lo…] srv,1433,,sa"},
		// A named instance keeps its name: two on one host stay two rows.
		{config.Connection{Server: `win10cli\SQL2016`, Database: "HealthClinic", User: "sa"},
			`win…\SQL2016,1433,Healt…,sa`},
		{config.Connection{Server: `win10cli\SQL2017`, Database: "HealthClinic", User: "sa"},
			`win…\SQL2017,1433,Healt…,sa`},
		{config.Connection{Profile: "dev", Server: `win10cli\SQL2017`, Database: "HealthClinic", User: "sa"},
			"[dev] …L2017,1433,Healt…,sa"},
	}
	for _, c := range cases {
		got := matchLabel(c.c)
		if got != c.want {
			t.Errorf("matchLabel(%q, %q) = %q, want %q", c.c.Server, c.c.Database, got, c.want)
		}
		if w := core.DisplayWidth(got); w > historyLabelWidth {
			t.Errorf("matchLabel(%q, %q) is %d columns, over the %d a History row shows",
				c.c.Server, c.c.Database, w, historyLabelWidth)
		}
	}
}

// The plan's reproduction, drawn: the History row for a long server and
// database shows the whole login, even with a scrollbar in the last column.
func TestHistoryRowShowsTheLogin(t *testing.T) {
	// Enough rows to overflow the pane, so the scrollbar is painted too; the
	// one under test saved last, so the saved-connection cap keeps it.
	var saved []config.Connection
	for i := range 30 {
		saved = append(saved, config.Connection{Server: "filler", Port: 2000 + i, User: "u"})
	}
	saved = append(saved, config.Connection{Server: "win10cli.fritz.box", Database: "HealthClinic", User: "sa"})
	scr, err := tcell.NewTerminfoScreenFromTty(vt.NewMockTerm(vt.MockOptSize{X: 120, Y: 40}))
	if err != nil {
		t.Fatal(err)
	}
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(scr.Fini)
	d := twoPaneConnectDialog(t, saved...)
	d.app.setScreen(scr)
	idx := slices.IndexFunc(d.historyConns, func(c config.Connection) bool { return c.Server == "win10cli.fritz.box" })
	if idx < 0 {
		t.Fatal("the saved connection is not in History")
	}
	d.history.SetSelected(idx)
	d.Draw(scr)
	x := d.InnerRect().X
	row := ""
	for y := range 40 {
		if line := screenRow(scr, y, x, x+connectHistoryPane); strings.Contains(line, "win10cli") {
			row = line
		}
	}
	if !strings.Contains(row, ",sa") {
		t.Errorf("History row = %q, want it to end with the login \",sa\"", row)
	}
}

// The History pane lists every saved connection, most recent last-saved
// first — config.Config.MatchByServer("") is still the ordering source now
// that it is no longer a prefix filter.
func TestConnectHistoryListsSavedConnectionsMostRecentFirst(t *testing.T) {
	d := twoPaneConnectDialog(t,
		config.Connection{Server: "oldest", User: "sa"},
		config.Connection{Server: "middle", User: "sa"},
		config.Connection{Server: "newest", User: "sa"},
	)
	want := []string{"newest", "middle", "oldest"}
	if len(d.historyConns) != len(want) {
		t.Fatalf("History holds %d rows, want %d", len(d.historyConns), len(want))
	}
	for i, w := range want {
		if d.historyConns[i].Server != w {
			t.Errorf("History row %d = %q, want %q", i, d.historyConns[i].Server, w)
		}
	}
	// A connection made since the last showing is a new row.
	d.Hide()
	d.app.cfg.AddOrUpdate(config.Connection{Server: "brand-new", User: "sa"})
	d.Show()
	if len(d.historyConns) == 0 || d.historyConns[0].Server != "brand-new" {
		t.Errorf("reopening did not refill History: %+v", d.historyConns)
	}
}

// Selecting a row pre-fills the right pane. The list is the picker that
// replaced the server field's autocomplete overlay, so nothing else has to be
// typed to reach a saved connection.
func TestConnectHistorySelectionPreFillsTheRightPane(t *testing.T) {
	d := twoPaneConnectDialog(t,
		config.Connection{Server: "ubusql1", User: "sa", Database: "master"},
		config.Connection{Server: "win10cli", Port: 55253, User: "sa", Database: "tempdb"},
	)
	if got := d.focusable[0]; got != focusable(d.history) {
		t.Fatalf("focus ring starts at %T, want the History pane", got)
	}
	d.setFocus(0)
	// Down moves off row 0 (win10cli, the most recent) onto ubusql1.
	d.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	if got := d.fServer.Value(); got != "ubusql1" {
		t.Errorf("Server Name = %q after moving to the second row, want ubusql1", got)
	}
	if got := d.fDatabase.Value(); got != "master" {
		t.Errorf("Database Name = %q, want master", got)
	}
	d.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModNone))
	if got := d.fServer.Value(); got != "win10cli:55253" {
		t.Errorf("Server Name = %q back on the first row, want the port folded in", got)
	}
}

// A terminal below the two-pane threshold drops the History pane rather than
// clipping it, and nothing it owned becomes unreachable: the pane is a picker
// for what the right pane can also be typed into (decision 3).
func TestConnectDialogNarrowTerminalDropsTheHistoryPane(t *testing.T) {
	a := newTestApp()
	a.setScreen(tuikittest.NewScreen(80, 30))
	a.cfg.Connections = []config.Connection{{Server: "ubusql1", User: "sa"}}
	d := withScreen(NewConnectDialog(a), a.screen)
	d.Show()
	d.layoutFields()

	if d.twoPane {
		t.Fatalf("an 80-column terminal still drew the History pane")
	}
	if i := dialogs.IndexOfFocusable(d.focusable, d.history); i >= 0 {
		t.Errorf("the History pane is in the focus ring at %d in one-pane mode", i)
	}
	if got := d.Rect().W; got > 80 {
		t.Errorf("dialog width = %d on an 80-column terminal", got)
	}
	if d.focusable[0] != focusable(d.tabs) || d.focusedWidget() != d.fServer {
		t.Errorf("focus = %T, want the hosted Server Name field", d.focusedWidget())
	}

	// Widening brings it back, on the resize the host reports.
	a.screen.(*tuikittest.Screen).SetSize(120, 30)
	d.Relayout()
	d.layoutFields()
	if !d.twoPane {
		t.Fatalf("widening the terminal did not bring the History pane back")
	}
	if dialogs.IndexOfFocusable(d.focusable, d.history) < 0 {
		t.Errorf("the History pane is drawn but not in the focus ring")
	}
}

// A terminal wide enough for two panes but too short for a History row must
// not leave the empty list as the first stop: Down and Enter there would pick
// and connect to a saved entry nobody can see.
func TestConnectDialogShortTerminalKeepsAnEmptyHistoryOutOfTheRing(t *testing.T) {
	a := newTestApp()
	a.setScreen(tuikittest.NewScreen(120, 7))
	a.cfg.Connections = []config.Connection{{Server: "unseen", User: "sa"}, {Server: "other", User: "sa"}}
	d := withScreen(NewConnectDialog(a), a.screen)
	d.Show()
	d.layoutFields()

	if !d.twoPane || d.history.Bounds().H != 0 {
		t.Fatalf("setup: twoPane=%v History rows=%d, want two panes with no History row",
			d.twoPane, d.history.Bounds().H)
	}
	if i := dialogs.IndexOfFocusable(d.focusable, d.history); i >= 0 {
		t.Errorf("an empty History pane is in the focus ring at %d", i)
	}
	before := d.history.Selected()
	d.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	if got := d.history.Selected(); got != before {
		t.Errorf("Down moved the unseen History selection %d -> %d", before, got)
	}

	// Growing the terminal gives History rows, and the ring takes it back.
	a.screen.(*tuikittest.Screen).SetSize(120, 30)
	d.Relayout()
	d.layoutFields()
	if d.history.Bounds().H == 0 || dialogs.IndexOfFocusable(d.focusable, d.history) < 0 {
		t.Errorf("History has %d rows but is not in the focus ring", d.history.Bounds().H)
	}
}

// Tab must never land on a control the hidden tab owns. The Custom Properties
// editor is on both tabs and stays reachable from either.
func TestConnectDialogTabRingHoldsOnlyTheVisibleTab(t *testing.T) {
	d := twoPaneConnectDialog(t)

	visit := func() map[focusable]bool {
		seen := make(map[focusable]bool)
		for range len(d.properties.Rows()) + len(d.focusable) + 1 {
			seen[d.focusedWidget()] = true
			d.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
		}
		return seen
	}
	d.focusWidget(d.fServer)
	seen := visit()
	for _, w := range []focusable{d.fServer, d.ddAuth, d.fPassword, d.fExtraProps} {
		if !seen[w] {
			t.Errorf("%T is not reachable on the Connection Properties tab", w)
		}
	}
	if seen[d.fConnStrPreview] {
		t.Error("the connection-string editor is reachable from the properties tab")
	}

	d.focusWidget(d.fConnStrPreview)
	seen = visit()
	if !seen[d.fConnStrPreview] {
		t.Error("the connection-string editor is not reachable on its own tab")
	}
	if !seen[d.fExtraProps] {
		t.Error("the Custom Properties editor is on both tabs but not in the ring")
	}
	for _, w := range []focusable{d.fServer, d.ddAuth, d.fPassword, d.cbRemember, d.ddEncrypt} {
		if seen[w] {
			t.Errorf("%T (properties tab) is reachable from the connection-string tab", w)
		}
	}

	// Every step of a full cycle stays inside the ring, whose last stop is the
	// button row at len(focusable).
	for range len(d.focusable) + 2 {
		d.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
		if d.focusIdx < 0 || d.focusIdx > len(d.focusable) {
			t.Fatalf("Tab left focusIdx = %d, ring of %d", d.focusIdx, len(d.focusable))
		}
	}
}

// Clicking a tab switches the pane, and the columns hit-tested are the ones
// drawn — TabGroup supplies both.
func TestConnectDialogTabBarClickSwitchesPanes(t *testing.T) {
	d := twoPaneConnectDialog(t)
	segs := d.tabs.Segments()
	if len(segs) != len(connectTabLabels) {
		t.Fatalf("laid out %d tabs, want %d — the pane is too narrow for both", len(segs), len(connectTabLabels))
	}
	click := func(i int) {
		d.HandleMouse(tcell.NewEventMouse(segs[i][0].X+1, d.tabs.Rects().Tabs.Y, tcell.Button1, tcell.ModNone))
		d.HandleMouse(tcell.NewEventMouse(segs[i][0].X+1, d.tabs.Rects().Tabs.Y, tcell.ButtonNone, tcell.ModNone))
	}
	click(1)
	if d.tabs.ActiveIndex() != connectTabString {
		t.Errorf("clicking %q left the tab at %d", connectTabLabels[1], d.tabs.ActiveIndex())
	}
	click(0)
	if d.tabs.ActiveIndex() != connectTabProperties {
		t.Errorf("clicking %q left the tab at %d", connectTabLabels[0], d.tabs.ActiveIndex())
	}
}

// The dialog's own geometry must fit what it lays out: every field row, the
// tab bar, the Custom Properties section and the Appearance section with Theme
// sit above the separator, and the widest label is exactly connectLabelWidth.
func TestConnectDialogRowsFitAboveTheButtonRow(t *testing.T) {
	d := twoPaneConnectDialog(t)
	bottom := d.ButtonRowY() - 2
	rows := map[string]int{
		"tab bar":           d.tabs.Rects().Tabs.Y,
		"Server Name":       d.fServer.Bounds().Y,
		"Host Name In Cert": d.fHostCert.Bounds().Y,
		"Custom Properties": d.extraPropsLabelY,
		"Appearance":        d.themeLabelY,
		"Theme":             d.ddTheme.Bounds().Y,
	}
	for name, y := range rows {
		if y < d.InnerRect().Y || y > bottom {
			t.Errorf("%s is drawn at row %d, outside the content band %d..%d",
				name, y, d.InnerRect().Y, bottom)
		}
	}
	if d.fHostCert.Bounds().Y >= d.extraPropsLabelY {
		t.Errorf("the last field row (%d) collides with the Custom Properties section (%d)",
			d.fHostCert.Bounds().Y, d.extraPropsLabelY)
	}
	if got := core.DisplayWidth(d.fHostCert.Label()); got != connectLabelWidth {
		t.Errorf("the widest label is %d columns, want exactly %d", got, connectLabelWidth)
	}
}

// The dialog opens on the most recent saved connection, as SSMS does — the
// History pane's own first row. Reopening over a form that already has a
// server name in it must not replace it: the fields persist across Show/Hide,
// and a half-typed name is not something to overwrite.
func TestConnectDialogOpensOnTheMostRecentConnection(t *testing.T) {
	d := twoPaneConnectDialog(t,
		config.Connection{Server: "older", User: "sa"},
		config.Connection{Server: "newest", User: "sa", Database: "tempdb"},
	)
	if got := d.fServer.Value(); got != "newest" {
		t.Errorf("Server Name = %q on opening, want the most recent connection", got)
	}
	if got := d.fDatabase.Value(); got != "tempdb" {
		t.Errorf("Database Name = %q, want the row's own value", got)
	}

	d.Hide()
	d.fServer.SetValue("half-typed")
	d.Show()
	if got := d.fServer.Value(); got != "half-typed" {
		t.Errorf("reopening replaced a typed server name with %q", got)
	}
}

// Every click or drag motion in the preview runs setFocus, which refreshed the
// preview with SetText and so wiped the selection on each event: a mouse drag
// never selected anything and the connection string could not be copied.
func TestConnectDialogPreviewKeepsAMouseSelection(t *testing.T) {
	d := twoPaneConnectDialog(t)
	d.fServer.SetValue("myhost")
	d.tabs.SetActiveIndex(connectTabString)
	d.layoutFields()
	r := d.fConnStrPreview.Bounds()
	mouse := func(x, y int, b tcell.ButtonMask) {
		d.HandleMouse(tcell.NewEventMouse(x, y, b, tcell.ModNone))
	}
	mouse(r.X, r.Y, tcell.Button1)
	mouse(r.X+5, r.Y, tcell.Button1)
	mouse(r.X+12, r.Y, tcell.Button1)
	mouse(r.X+12, r.Y, tcell.ButtonNone)
	if got, want := d.fConnStrPreview.SelectedText(), "sqlserver://"; got != want {
		t.Errorf("dragged selection = %q, want %q", got, want)
	}
	if d.focusedWidget() != d.fConnStrPreview {
		t.Errorf("focus = %T, want the preview", d.focusedWidget())
	}
}

// A right-click in the preview focuses it and opens a menu whose Copy needs a
// selection and whose Copy Connection String takes the whole text.
func TestConnectDialogPreviewRightClickMenu(t *testing.T) {
	d := twoPaneConnectDialog(t)
	d.fServer.SetValue("myhost")
	d.tabs.SetActiveIndex(connectTabString)
	d.layoutFields()
	r := d.fConnStrPreview.Bounds()
	d.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y, tcell.Button2, tcell.ModNone))
	d.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y, tcell.ButtonNone, tcell.ModNone))

	if !d.app.contextMenu.OverlayActive() {
		t.Fatal("right-click in the preview opened no menu")
	}
	if d.focusedWidget() != d.fConnStrPreview {
		t.Errorf("focus = %T, want the preview", d.focusedWidget())
	}
	enabled := map[string]bool{}
	for _, it := range d.app.contextMenu.Items() {
		enabled[it.Label] = it.Enabled == nil || it.Enabled()
	}
	if enabled["Copy"] {
		t.Error("Copy is enabled with nothing selected")
	}
	if !enabled["Copy Connection String"] || !enabled["Select All"] {
		t.Errorf("menu enablement = %v, want Copy Connection String and Select All on", enabled)
	}

	d.fConnStrPreview.SelectAll()
	for _, it := range d.app.contextMenu.Items() {
		if it.Label == "Copy" && !it.Enabled() {
			t.Error("Copy is disabled with the preview selected")
		}
	}
}

func TestConnectDeclinedOverlayDoesNotCaptureNextFieldClick(t *testing.T) {
	d := twoPaneConnectDialog(t, config.Connection{Server: "saved", User: "fixture"})
	d.focusWidget(d.ddAuth)
	d.HandleKey(tcell.NewEventKey(tcell.KeyF4, "", 0))
	if !d.tabs.OverlayActive() {
		t.Fatal("fixture did not open the Authentication list")
	}
	click := func(x, y int) {
		d.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
		d.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	}
	history := d.history.Bounds()
	click(history.X+1, history.Y)
	if d.tabs.OverlayActive() || d.focusedWidget() != d.history {
		t.Fatal("clicking History did not close the list and focus History")
	}
	click(d.fServer.InputX()+1, d.fServer.Bounds().Y)
	if d.focusedWidget() != d.fServer {
		t.Fatal("a declined overlay click captured the next fresh field click")
	}
}

func TestConnectFormOverlayOwnsRightClick(t *testing.T) {
	d := twoPaneConnectDialog(t)
	d.focusWidget(d.ddAuth)
	d.HandleKey(tcell.NewEventKey(tcell.KeyF4, "", 0))
	d.Draw(d.app.screen)
	if !d.tabs.OverlayActive() {
		t.Fatal("fixture did not open the Authentication list")
	}
	x, y := d.fHostCert.InputX()+1, d.fHostCert.Bounds().Y
	d.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button2, 0))
	d.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	if !d.tabs.OverlayActive() || d.focusedWidget() != d.ddAuth {
		t.Fatal("right-click passed through the open list to another field")
	}
	d.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
	if d.tabs.OverlayActive() || !d.Visible() {
		t.Fatal("Escape did not dismiss only the Authentication list")
	}
	d.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	d.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	if d.focusedWidget() != d.fHostCert {
		t.Fatal("the dismissed overlay captured the next fresh field click")
	}
}

func TestConnectHostedPagesKeepSharedAndButtonFocus(t *testing.T) {
	a, d := connectDialogOnStack(t)
	d.fServer.SetValue("hosted-server")
	d.fExtraProps.SetText("ApplicationIntent=ReadOnly")
	d.focusWidget(d.fExtraProps)
	d.fExtraProps.SelectAll()
	key := func(k tcell.Key) { a.handleKey(tcell.NewEventKey(k, "", tcell.ModCtrl)) }
	key(tcell.KeyPgDn)
	d.Draw(a.screen)
	if d.tabs.ActiveContent() != d.fConnStrPreview || !strings.Contains(d.fConnStrPreview.Text(), "hosted-server") {
		t.Fatal("Ctrl+PgDn did not host the populated preview")
	}
	if d.FocusedClipboardTarget() != d.fExtraProps || d.fExtraProps.SelectedText() != "ApplicationIntent=ReadOnly" {
		t.Fatal("switching pages lost the shared editor's focus or selection")
	}
	key(tcell.KeyPgDn)
	if d.tabs.ActiveIndex() != connectTabString {
		t.Fatal("Ctrl+PgDn wrapped rather than staying on Connection String")
	}
	key(tcell.KeyPgUp)
	if !d.fExtraProps.Focused() || d.properties.Focused() || d.fConnStrPreview.Focused() {
		t.Fatal("the page stole focus from the shared editor")
	}
	d.setFocus(len(d.focusable))
	key(tcell.KeyPgDn)
	if !d.onButtons() || d.fConnStrPreview.Focused() {
		t.Fatal("global page navigation stole button-row focus")
	}
	d.focusWidget(d.fConnStrPreview)
	a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if d.focusedWidget() != d.fExtraProps || strings.Contains(d.fConnStrPreview.Text(), "\t") {
		t.Fatal("Tab indented the preview rather than leaving its page")
	}
}

func TestConnectHostedFormScrollResizeAndHeldInput(t *testing.T) {
	d := twoPaneConnectDialog(t)
	screen := d.app.screen.(*tuikittest.Screen)
	d.fServer.SetValue("abcdefgh")
	screen.SetSize(120, 22)
	d.Relayout()
	d.focusWidget(d.fHostCert)
	d.Draw(screen)
	r := d.fHostCert.Bounds()
	if !d.tabs.Rects().Content.Contains(r.X, r.Y) || !strings.Contains(screenRow(screen, r.Y, r.X, r.Right()), "Host Name In Certificate") {
		t.Fatal("the short form did not scroll its last credential field into view")
	}
	d.focusWidget(d.fServer)
	d.Draw(screen)
	r = d.fServer.Bounds()
	d.HandleMouse(tcell.NewEventMouse(d.fServer.InputX()+1, r.Y, tcell.Button1, 0))
	if !d.tabs.MouseCaptured() {
		t.Fatal("the native field did not capture its press")
	}
	screen.SetSize(72, 20)
	d.Relayout()
	d.Draw(screen)
	segs := d.tabs.Segments()
	if len(segs) != 2 || len(segs[1]) == 0 {
		t.Fatal("fixture requires both actual tabs after the narrow resize")
	}
	x, y := segs[1][0].X+1, d.tabs.Rects().Tabs.Y
	d.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	if d.tabs.ActiveIndex() != connectTabProperties || d.fServer.Value() != "abcdefgh" {
		t.Fatal("a resize transferred held field input onto a different tab")
	}
	d.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
	d.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	d.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	if d.tabs.ActiveContent() != d.fConnStrPreview {
		t.Fatal("a fresh tab click did not work after the discarded drag")
	}
	for _, size := range [][2]int{{24, 8}, {120, 40}} {
		screen.SetSize(size[0], size[1])
		d.Relayout()
		d.Draw(screen)
	}
	d.tabs.SetActiveIndex(connectTabProperties)
	d.focusWidget(d.fServer)
	d.Draw(screen)
	if !d.twoPane || d.fServer.Width() != connectValueWidth || d.fServer.Value() != "abcdefgh" {
		t.Fatal("restoring the terminal lost the form's layout or field state")
	}
}

func TestConnectResizeRetiresSharedEditorDrag(t *testing.T) {
	d := twoPaneConnectDialog(t)
	screen := d.app.screen.(*tuikittest.Screen)
	d.fExtraProps.SetText("abcdefgh")
	d.Draw(screen)
	r := d.fExtraProps.Bounds()
	d.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.Button1, 0))
	d.HandleMouse(tcell.NewEventMouse(r.X+4, r.Y, tcell.Button1, 0))
	selected := d.fExtraProps.SelectedText()
	if selected == "" {
		t.Fatal("fixture did not select shared editor text")
	}
	screen.SetSize(72, 20)
	d.Relayout()
	d.Draw(screen)
	r = d.fExtraProps.Bounds()
	d.HandleMouse(tcell.NewEventMouse(r.X+7, r.Y, tcell.Button1, 0))
	if d.fExtraProps.SelectedText() != selected {
		t.Fatal("resize continued a shared editor drag at its new geometry")
	}
	d.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
	d.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.Button1, 0))
	d.HandleMouse(tcell.NewEventMouse(r.X+3, r.Y, tcell.Button1, 0))
	d.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
	if d.fExtraProps.SelectedText() == selected || d.fExtraProps.SelectedText() == "" {
		t.Fatal("fresh shared editor drag did not work after resize")
	}
}

func TestConnectDrawDoesNotRebuildThePreview(t *testing.T) {
	d := twoPaneConnectDialog(t)
	d.focusWidget(d.fServer)
	d.fServer.SetValue("before-blur")
	d.fConnStrPreview.SetText("manual preview edit")
	d.Draw(d.app.screen)
	d.Draw(d.app.screen)
	if d.fConnStrPreview.Text() != "manual preview edit" {
		t.Fatal("drawing invoked the application's preview binding")
	}
	d.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if !strings.Contains(d.fConnStrPreview.Text(), "before-blur") {
		t.Fatal("leaving a borrowed field did not refresh the masked preview")
	}
}
