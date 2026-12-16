package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// Dialog geometry. The right pane is label+value rows; every label is padded
// to connectLabelWidth at construction (InputField and DropDown fix their
// label at New time). The widest, "Host Name In Certificate", fills it exactly.
//
// connectTwoPaneWidth is also the threshold: a terminal at least that wide
// gets the History pane, a narrower one gets the right pane alone at
// connectOnePaneWidth (decision 3 — it drops the pane, it does not clip).
const (
	connectLabelWidth = 24
	connectValueWidth = 35
	// A field row is label + gap + "[" + value + "]".
	connectRightWidth  = connectLabelWidth + 1 + connectValueWidth + 2
	connectHistoryPane = 30
	// +2 for the dialog border, +1 for the left margin, +1 for the right.
	connectOnePaneWidth = connectRightWidth + 4
	// border + history pane + rule + gap + right pane + border.
	connectTwoPaneWidth = connectHistoryPane + connectRightWidth + 5
	connectDialogHeight = 24
	connectDialogTitle  = "Connect to Server"
)

const (
	connectTabProperties = iota
	connectTabString
)

var connectTabLabels = [...]string{"Connection Properties", "Connection String"}

// Button row. Indices are what btnFocus holds, left to right as drawn;
// drawing, gating and hit-testing all use the two label lists so a click
// never lands one button off.
//
// Delete and Profile... act on the History row selected, so they sit at the
// left end under it, away from Connect: Delete destroys a saved connection and
// its password, and a misclick beside Connect cannot be undone.
const (
	connectBtnDelete = iota
	connectBtnProfile
	connectBtnNew
	connectBtnConnect
	connectBtnCancel
	connectButtonCount
)

var (
	connectLeftButtons  = []string{"Delete", "Profile..."}
	connectRightButtons = []string{"New", "Connect", "Cancel"}
)

// ConnectDialog is the "Connect to Server" modal dialog, embedding
// dialogs.ModalDialog and composing tuikit/widgets controls for its fields.
//
// The layout follows SSMS 21: a History list on the left, and on the right
// a tabbed pane (properties or the built connection string) over a Custom
// Properties section both tabs share.
type ConnectDialog struct {
	dialogs.ModalDialog
	app *App

	// fServer carries the port folded in, SSMS-style: "host", "host,port",
	// "host\instance,port". config.Connection.Port stays a stored field because
	// the sealed-password AAD (config.connectionAAD), the dedup key
	// (Connection.GeneratedName) and config.DialPort's SQL Browser rule key off
	// it. The fold is presentation only: currentOptions splits it with
	// gosmo.ParseServerAddress and PreFill re-joins it with config.ResolveServer,
	// so the round trip changes neither GeneratedName nor the password's AAD.
	fServer    *widgets.InputField
	fDatabase  *widgets.InputField
	fUser      *widgets.InputField
	fPassword  *widgets.InputField
	cbRemember *widgets.CheckBox
	fTenantID  *widgets.InputField
	fClientID  *widgets.InputField
	ddAuth     *widgets.DropDown
	cbTrust    *widgets.CheckBox
	ddEncrypt  *widgets.DropDown
	fHostCert  *widgets.InputField

	// encryptModes are the modes behind ddEncrypt's rows: AllEncryptModes,
	// plus a saved mode gossms does not know as a last row (setEncryptMode).
	encryptModes []config.EncryptMode

	// fExtraProps holds extra "key=value" driver parameters separated by ';',
	// '&' or line breaks (db.ParseExtraProperties). A key a dialog field
	// controls is refused and the preview says so.
	fExtraProps *editor.Editor

	// fConnStrPreview previews the connection string (password masked).
	// Focusable so text can be copied, but rebuilt on every blur (setFocus), so
	// manual edits do not survive.
	fConnStrPreview *editor.Editor
	properties      *propsheet.Form
	tabs            *controls.TabGroup

	// history is the saved-connection picker; historyConns the connections
	// behind its rows, most recent first (config.Config.MatchByServer("")).
	history      *controls.ListBox
	historyConns []config.Connection

	// Layout, computed by layoutFields and read back by Draw. rightX is the
	// left edge of the tabbed pane; paneRuleX is the vertical rule's column,
	// or -1 in one-pane mode.
	twoPane          bool
	rightX           int
	paneRuleX        int
	historyHeaderY   int
	extraPropsLabelY int
	layoutRect       core.Rect

	// focusIdx == len(focusable) is the button row, the stop after the last
	// outer scope. Form owns focus among the properties fields.
	focusIdx  int
	focusable []focusable
	btnFocus  int // an index into the button row; see connectBtnDelete

	// connecting is set from Connect until the attempt resolves: the dialog
	// stays open, every control but Cancel is inert, a spinner runs.
	// connectStarted drives the spinner frame; closing connectAttempt stops the
	// ticker and marks the attempt abandoned (a callback whose channel is no
	// longer d.connectAttempt is stale and must not touch the dialog).
	// connectCancel aborts the dial itself.
	connecting     bool
	connectStarted time.Time
	connectAttempt chan struct{}
	connectCancel  context.CancelFunc
	// connectLabel is what the spinner says the attempt is doing:
	// "Signing in..." while a person signs in (App.signInPhase), else
	// "Connecting...".
	connectLabel string

	// target is the query window this showing connects (set by
	// ShowForQueryPanel, cleared by Hide): Connect dials that window's own
	// connection instead of adding a server; targetThen runs once it is up.
	target     *QueryPanel
	targetThen func()

	// forPeer is set by ShowForPeer (cleared by Hide): Connect registers the
	// instance for peer reads rather than adding it to Object Explorer, and
	// peerThen runs once it is registered.
	forPeer  bool
	peerThen func()

	gesture core.Gesture[focusable]
}

// NewConnectDialog creates the connection dialog.
func NewConnectDialog(app *App) *ConnectDialog {
	d := &ConnectDialog{app: app}
	d.InitModal(connectDialogTitle, connectOnePaneWidth, connectDialogHeight)

	methods := config.AllAuthMethods()
	authItems := make([]string, len(methods))
	for i, m := range methods {
		authItems[i] = config.AuthMethodName(m)
	}

	label := func(s string) string { return core.PadRight(s, connectLabelWidth) }
	d.fServer = widgets.NewInputField(label("Server Name"), connectValueWidth, false)
	d.ddAuth = widgets.NewDropDown(label("Authentication"), authItems, connectValueWidth)
	d.fUser = widgets.NewInputField(label("User Name"), connectValueWidth, false)
	d.fPassword = widgets.NewInputField(label("Password"), connectValueWidth, true)
	d.cbRemember = widgets.NewCheckBox("Remember Password")
	d.fTenantID = widgets.NewInputField(label("Tenant ID"), connectValueWidth, false)
	d.fClientID = widgets.NewInputField(label("Client ID"), connectValueWidth, false)
	d.fDatabase = widgets.NewInputField(label("Database Name"), connectValueWidth, false)

	d.ddEncrypt = widgets.NewDropDown(label("Encrypt"), nil, connectValueWidth)
	d.setEncryptMode(config.EncryptMandatory)
	d.cbTrust = widgets.NewCheckBox("Trust Server Certificate (skip validation)")
	d.fHostCert = widgets.NewInputField(label("Host Name In Certificate"), connectValueWidth, false)

	d.fExtraProps = editor.NewEditor(nil)
	d.fExtraProps.SetGutterVisible(false)
	d.fExtraProps.SetWrapMode(true)

	d.fConnStrPreview = editor.NewEditor(nil)
	d.fConnStrPreview.SetGutterVisible(false)
	d.fConnStrPreview.SetWrapMode(true)
	d.fConnStrPreview.OnRightClick = d.showConnStrMenu

	fields := []propsheet.Field{
		d.fServer, d.ddAuth, d.fUser, d.fPassword, d.cbRemember,
		d.fTenantID, d.fClientID, d.fDatabase, d.ddEncrypt, d.cbTrust, d.fHostCert,
	}
	d.properties = propsheet.NewForm()
	for _, field := range fields {
		d.properties.Add(propsheet.NewFieldRow(field))
	}
	d.tabs = controls.NewTabGroupWithPages([]controls.TabPage{
		{Label: connectTabLabels[0], Content: d.properties},
		{Label: connectTabLabels[1], Text: "Connection String:", Content: d.fConnStrPreview},
	}, func(int) { d.refreshConnStrPreview() })
	d.tabs.Layout = controls.TabGroupLayout{CaptionRows: 1}
	d.tabs.Separator = true
	d.tabs.ContentFocusOnly = true
	d.tabs.Navigation = controls.TabNavigation{Paging: true, ConsumeBoundary: true}

	d.ddAuth.OnChange = func(int) {
		d.applyAuthFields()
		d.refreshConnStrPreview()
	}
	d.ddEncrypt.OnChange = func(int) { d.refreshConnStrPreview() }
	d.cbRemember.OnChange = func(bool) { d.refreshConnStrPreview() }
	d.cbTrust.OnChange = func(bool) { d.refreshConnStrPreview() }

	d.history = controls.NewListBox()
	d.history.OnSelect = func(i int) { d.applyHistory(i) }
	d.history.OnActivate = func(i int) {
		d.applyHistory(i)
		d.btnFocus = connectBtnConnect
		d.doButton()
	}

	d.applySize()
	d.applyAuthFields()
	return d
}

// applySize picks two-pane or one-pane width from the terminal size and
// recentres. Called from the constructor, Show and Relayout so a resize
// across an open dialog switches modes.
func (d *ConnectDialog) applySize() {
	w := connectOnePaneWidth
	if d.app != nil && d.app.screen != nil {
		if sw, _ := d.app.screen.Size(); sw >= connectTwoPaneWidth {
			w = connectTwoPaneWidth
		}
	}
	d.SetSize(w, connectDialogHeight)
	d.layoutFields()
}

// Relayout re-fits the dialog to a resized terminal, re-deciding the pane mode
// first: ModalDialog.Relayout only recentres at the size last requested.
func (d *ConnectDialog) Relayout() { d.applySize() }

// rebuildFocusable maintains only the outer stops; TabGroup and Form own the
// active page and its fields. A disappearing History stop cannot retain focus.
func (d *ConnectDialog) rebuildFocusable() {
	onButtons := d.focusable != nil && d.onButtons()
	prev := d.focusedScope()
	var list []focusable
	if d.twoPane {
		list = append(list, d.history)
	}
	list = append(list, d.tabs, d.fExtraProps)
	d.focusable = list
	if onButtons {
		// A resize switching the pane mode is no reason to leave the buttons.
		d.setFocus(len(list))
		return
	}
	d.setFocus(max(dialogs.IndexOfFocusable(list, prev), 0))
}

// onButtons reports whether the button row has focus.
func (d *ConnectDialog) onButtons() bool { return d.focusIdx == len(d.focusable) }

func (d *ConnectDialog) focusedScope() focusable {
	if d.focusIdx < 0 || d.focusIdx >= len(d.focusable) {
		return nil
	}
	return d.focusable[d.focusIdx]
}

// focusedWidget resolves inner form focus without keeping a second field index.
func (d *ConnectDialog) focusedWidget() focusable {
	w := d.focusedScope()
	if w == d.tabs {
		if d.tabs.ActiveContent() == d.properties {
			if row, ok := d.properties.FocusedRow().(*propsheet.FieldRow); ok {
				return row.Field
			}
			return nil
		}
		return d.fConnStrPreview
	}
	return w
}

// focusWidget also serves domain actions which need a specific credential field.
func (d *ConnectDialog) focusWidget(w focusable) {
	for i, row := range d.properties.Rows() {
		if field, ok := row.(*propsheet.FieldRow); ok && field.Field == w {
			d.tabs.SetActiveIndex(connectTabProperties)
			d.properties.FocusRow(i)
			d.setFocus(dialogs.IndexOfFocusable(d.focusable, d.tabs))
			return
		}
	}
	if w == d.fConnStrPreview {
		d.tabs.SetActiveIndex(connectTabString)
		w = d.tabs
	}
	d.setFocus(dialogs.IndexOfFocusable(d.focusable, w))
}

// authMethod is the method selected in ddAuth.
func (d *ConnectDialog) authMethod() config.AuthMethod {
	return config.AllAuthMethods()[d.ddAuth.Selected()]
}

// applyAuthFields enables the credential fields the selected method reads
// (config.FieldsFor) and disables the rest. A disabled field keeps its place
// in the ring (docs/ui-rules.md); Tab steps over it, and if it held focus,
// focus moves back to the method dropdown.
//
// Remember Password is greyed with Password: no password, nothing to
// remember.
func (d *ConnectDialog) applyAuthFields() {
	f := config.FieldsFor(d.authMethod())
	d.fUser.SetEnabled(f.User)
	d.fPassword.SetEnabled(f.Password)
	d.cbRemember.SetEnabled(f.Password)
	d.fTenantID.SetEnabled(f.Tenant)
	d.fClientID.SetEnabled(f.Client)
	// Only the properties page can have a newly disabled focused field.
	if d.properties.Focused() && !dialogs.FocusableEnabled(d.focusedWidget()) {
		d.focusWidget(d.ddAuth)
	}
}

// moveFocus steps the ring by dir, past any disabled field
// (dialogs.RingStep). Leaving the button row resets it to Connect, the button
// Enter presses from a field.
func (d *ConnectDialog) moveFocus(dir int) {
	d.setFocus(dialogs.RingStep(d.focusable, d.focusIdx, dir))
	if d.focusedScope() == d.tabs && d.tabs.ActiveContent() == d.properties {
		if dir < 0 {
			d.properties.FocusLast()
		} else {
			d.properties.FocusFirst()
		}
	}
	if !d.onButtons() {
		d.btnFocus = connectBtnConnect
	}
}

// setEncryptMode selects m in ddEncrypt. "" (an entry built in memory, never
// one read from config.json) selects Mandatory.
//
// A mode gossms does not write (a hand-edited config.json) is shown as it is,
// on a row of its own after the known modes, and selected: db refuses it, so
// the preview names it and Connect fails, and picking any other row is the
// repair. Showing it as Mandatory instead would let Connect quietly dial a mode
// the file does not say. config.json is never rewritten for it.
//
// The "" fallback resolves an index rather than recursing with Mandatory:
// recursion relies on AllEncryptModes containing Mandatory, and dropping a mode
// would turn into a stack overflow. The final 0 keeps that local.
func (d *ConnectDialog) setEncryptMode(m config.EncryptMode) {
	modes := config.AllEncryptModes()
	i := slices.Index(modes, m)
	switch {
	case m == "":
		i = max(slices.Index(modes, config.EncryptMandatory), 0)
	case i < 0:
		i = len(modes)
		modes = append(modes, m)
	}
	items := make([]string, len(modes))
	for j, mode := range modes {
		items[j] = config.EncryptModeName(mode)
	}
	d.encryptModes = modes
	d.ddEncrypt.SetItems(items)
	d.ddEncrypt.SetSelected(i)
}

// PreFill pre-fills the dialog from an existing connection (the History
// pane's path).
//
// Server and Port come back as the single folded address, joined by
// config.ResolveServer as gosmo's Port does, so the display is what would be
// dialled. Remember Password is ticked for an entry carrying a password (or
// an unreadable one) so older entries keep it until deliberately unticked.
func (d *ConnectDialog) PreFill(c *config.Connection) {
	d.fServer.SetValue(config.ResolveServer(c.Server, c.Port))
	d.fDatabase.SetValue(c.Database)
	d.fUser.SetValue(c.User)
	d.fPassword.SetValue(c.Password)
	d.cbRemember.SetChecked(c.RememberPassword || c.Password != "" || c.PasswordUnreadable())
	d.fTenantID.SetValue(c.TenantID)
	d.fClientID.SetValue(c.ClientID)
	d.cbTrust.SetChecked(c.TrustServerCertificate)
	d.setEncryptMode(c.Encrypt)
	d.fHostCert.SetValue(c.HostNameInCertificate)
	d.fExtraProps.SetText(c.ExtraProperties)
	for i, m := range config.AllAuthMethods() {
		if m == c.AuthMethod {
			d.ddAuth.SetSelected(i)
			break
		}
	}
	// A service principal saved before the dialog greyed User for it carries
	// its application id there; db.toGosmoOptions falls back to it, and the
	// field it now belongs in shows it.
	if c.AuthMethod == config.AuthEntraServicePrincipal && c.ClientID == "" {
		d.fClientID.SetValue(c.User)
	}
	d.applyAuthFields()
	// Every field reads from its start: these values were picked, not typed,
	// so the head of a long server name or database name is what identifies
	// the connection, and SetValue alone leaves the view on the tail.
	for _, f := range []*widgets.InputField{
		d.fServer, d.fDatabase, d.fUser, d.fPassword, d.fTenantID, d.fClientID,
		d.fHostCert,
	} {
		f.ShowFromStart()
	}
	d.refreshConnStrPreview()
}

// buttonsDisabled is the gating DrawButtonsGated paints and doButton enforces.
// Cancel is never gated — it is the only way out of an attempt in flight.
func (d *ConnectDialog) buttonsDisabled() []bool {
	gated := make([]bool, connectButtonCount)
	gated[connectBtnDelete] = d.connecting || d.history.Selected() < 0
	gated[connectBtnProfile] = gated[connectBtnDelete]
	gated[connectBtnNew] = d.connecting
	gated[connectBtnConnect] = !d.canConnect() || d.connecting
	gated[connectBtnCancel] = false
	return gated
}

// resetForm clears the right pane to its built state: empty fields, SQL
// Server Authentication, Trust Server Certificate off, Encrypt Mandatory,
// Remember Password off. History is left alone.
//
// The emptied Server field is what Show reads to decide on a History
// pre-fill, so a reset-and-dismissed dialog reopens on the latest
// connection.
func (d *ConnectDialog) resetForm() {
	d.fServer.SetValue("")
	d.fDatabase.SetValue("")
	d.fUser.SetValue("")
	d.fPassword.SetValue("")
	d.fTenantID.SetValue("")
	d.fClientID.SetValue("")
	d.fHostCert.SetValue("")
	d.fExtraProps.SetText("")
	d.cbRemember.SetChecked(false)
	d.cbTrust.SetChecked(false)
	d.ddAuth.SetSelected(0)
	d.setEncryptMode(config.EncryptMandatory)
	d.tabs.SetActiveIndex(connectTabProperties)
	d.applyAuthFields()
	d.btnFocus = connectBtnConnect
	d.focusWidget(d.fServer)
	d.refreshConnStrPreview()
}

// Show opens the dialog: re-decides the pane mode against the terminal size
// and refills History (a connection made since is a new row).
func (d *ConnectDialog) Show() {
	d.applySize()
	d.ModalDialog.Show()
	// A latch must not survive into the next showing (it would route every
	// click to that field).
	d.cancelInput()
	d.gesture.Release()
	d.tabs.CancelMouseDrag()
	// Back onto Connect: an attempt moves focus to Cancel, and one that
	// succeeded or was cancelled closed the dialog with it still there, so Enter
	// would close instead of connecting.
	d.btnFocus = connectBtnConnect
	d.reloadHistory()
	// Open on the most recent connection (as SSMS does), but only into an empty
	// form: fields persist across Show/Hide and a half-typed server name must
	// not be replaced.
	if len(d.historyConns) > 0 && strings.TrimSpace(d.fServer.Value()) == "" {
		d.history.SetSelected(0)
		d.applyHistory(0)
	} else {
		d.syncHistorySelection()
	}
	d.rebuildFocusable()
	d.setFocus(0)
}

// ShowForQueryPanel opens the dialog to connect qp (an Execute in a window
// with no connection), then runs then (nil for nothing) on success. A window
// that had a connection pre-fills it, in its last database.
func (d *ConnectDialog) ShowForQueryPanel(qp *QueryPanel, then func()) {
	if qp.conn != nil {
		opts := qp.conn.Opts
		if qp.database != "" {
			opts.Database = qp.database
		}
		d.PreFill(&opts)
		// PreFill ticks Remember Password for any password, as a History
		// entry wants; this one's was in memory only unless asked for.
		d.cbRemember.SetChecked(opts.RememberPassword)
	}
	d.Show()
	// Onto the form, not History: Enter there re-fills from the highlighted row,
	// which carries no database and, unremembered, no password.
	d.focusWidget(d.fServer)
	d.target, d.targetThen = qp, then
}

// ShowForPeer opens the dialog to connect an instance a peer read refused for
// want of a registered connection (App.offerPeerConnect), pre-filled with opts.
// A success is saved and registered like any connection the dialog makes, but
// not added to Object Explorer: the user asked for the operation, not another
// tree. then (nil for nothing) runs after.
func (d *ConnectDialog) ShowForPeer(opts config.Connection, then func()) {
	d.PreFill(&opts)
	// As ShowForQueryPanel: this password is the parent's, remembered only if
	// the parent's was.
	d.cbRemember.SetChecked(opts.RememberPassword)
	d.Show()
	d.SetTitle("Connect to " + opts.Server)
	// Onto the form, as ShowForQueryPanel: Enter on History would replace the
	// pre-fill with an unrelated row.
	d.focusWidget(d.fServer)
	d.forPeer, d.peerThen = true, then
}

// setFocus focuses focusable[i], or the button row at len(focusable).
func (d *ConnectDialog) setFocus(i int) {
	d.focusIdx = dialogs.SetFocusIn(d.focusable, i, i)
	// Every focus change blurs the old field: the preview refreshes once a
	// field is left, not per keystroke.
	d.refreshConnStrPreview()
}

// refreshConnStrPreview rebuilds the preview from the current fields. The
// real password is never written: db.BuildConnectionString masks secrets.
//
// A setting Connect would refuse (an Extra Properties entry that is not
// key=value, or names a setting a field controls) shows as that error.
//
// Unchanged text is not re-set: SetText resets cursor and selection, and every
// click or drag motion in the preview runs this via setFocus, so a mouse
// selection there was wiped on each event and could never be copied.
func (d *ConnectDialog) refreshConnStrPreview() {
	s := ""
	// Nothing to preview yet (avoids gosmo's "Server is required" at startup).
	if d.canConnect() {
		var err error
		s, err = db.BuildConnectionString(d.currentOptions())
		if err != nil {
			s = "Cannot build a connection string: " + err.Error()
		}
	}
	if d.fConnStrPreview.Text() != s {
		d.fConnStrPreview.SetText(s)
	}
}

// showConnStrMenu is the connection string preview's right-click menu. The
// preview is focused by then (HandleMouse), so Copy and Select All reach it
// through the app's clipboard target like Ctrl+C and Ctrl+A.
func (d *ConnectDialog) showConnStrMenu(x, y int) {
	a := d.app
	ed := d.fConnStrPreview
	a.contextMenu.Show(x, y, []controls.MenuItem{
		{Label: "Copy", Shortcut: "Ctrl+C", Action: a.copySelection, Enabled: ed.HasSelection},
		{Label: "Copy Connection String", Action: func() { a.copyWithStatus(ed.Text()) },
			Enabled: func() bool { return ed.Text() != "" }},
		{Divider: true},
		{Label: "Select All", Shortcut: "Ctrl+A", Action: a.selectAllInTarget,
			Enabled: func() bool { return ed.Text() != "" }},
	})
}

// serverParts splits the Server Name field into the server (host plus named
// instance) and the folded-in port, reporting whether the port is usable.
//
// An empty port is 0 (unspecified; a named instance gets its port from SQL
// Browser). A non-numeric trailing port stays in the host per
// gosmo.ParseServerAddress and the driver's error surfaces. A numeric port
// outside 1-65535 is rejected, not defaulted to 1433, which would look like the
// typo worked.
func (d *ConnectDialog) serverParts() (server string, port int, ok bool) {
	host, instance, port := gosmo.ParseServerAddress(strings.TrimSpace(d.fServer.Value()))
	server = host
	if instance != "" {
		server = host + `\` + instance
	}
	if port != 0 && (port < 1 || port > 65535) {
		return server, 0, false
	}
	return server, port, true
}

// currentOptions assembles a config.Connection from the fields. Name is left
// zero; config.Config.AddOrUpdate fills it once a connection succeeds.
//
// A field the selected method does not read (config.FieldsFor) is left empty
// whatever it holds, so a password typed before switching to Managed
// Identity is not saved. The widget keeps its text.
func (d *ConnectDialog) currentOptions() config.Connection {
	server, port, ok := d.serverParts()
	if !ok {
		port = 0
	}
	authMethod := d.authMethod()
	f := config.FieldsFor(authMethod)
	only := func(on bool, v string) string {
		if on {
			return v
		}
		return ""
	}
	return config.Connection{
		Server:                 server,
		Port:                   port,
		Database:               d.fDatabase.Value(),
		AuthMethod:             authMethod,
		User:                   only(f.User, d.fUser.Value()),
		Password:               only(f.Password, d.fPassword.Value()),
		RememberPassword:       f.Password && d.cbRemember.Checked(),
		TenantID:               only(f.Tenant, d.fTenantID.Value()),
		ClientID:               only(f.Client, d.fClientID.Value()),
		TrustServerCertificate: d.cbTrust.Checked(),
		Encrypt:                d.encryptModes[d.ddEncrypt.Selected()],
		HostNameInCertificate:  d.fHostCert.Value(),
		ExtraProperties:        d.fExtraProps.Text(),
	}
}

// canConnect reports whether Connect has enough to dial: the driver rejects
// an empty Server, so Connect is gated rather than showing "Server is
// required".
func (d *ConnectDialog) canConnect() bool {
	server, _, _ := d.serverParts()
	return server != ""
}

// connectSpinner is the busy indicator (Braille: one cell wide, so the
// label after it never moves).
var connectSpinner = widgets.SpinnerBraille

// startConnect enters the connecting state and dials. The dialog closes on
// success; on failure it returns to normal with fields as typed.
func (d *ConnectDialog) startConnect(opts config.Connection) {
	d.stopConnecting()
	attempt := make(chan struct{})
	// Background is deliberate: this dial produces the first ServerConn, so
	// ARCHITECTURE.md § Threading model's "derive from sc.Server.Context()"
	// cannot apply. Cancel/Escape abort through this cancel func; quitting
	// mid-dial leaves it running but Run returns straight into exit.
	ctx, cancel := context.WithCancel(context.Background())
	d.connecting = true
	d.connectStarted = time.Now()
	d.connectAttempt = attempt
	d.connectCancel = cancel
	d.connectLabel = "Connecting..."
	// Cancel is the only live control from here, so focus is moved onto it.
	d.btnFocus = connectBtnCancel

	d.app.animateUntil("animating the connect dialog spinner", connectSpinner.Period, attempt)

	phase := func(label string) {
		if d.connectAttempt == attempt {
			d.connectLabel = label
		}
	}
	done := func(err error) bool {
		if d.connectAttempt != attempt {
			// Cancelled, or superseded by a later attempt — this one no
			// longer owns the dialog, and connectServer winds it back.
			return false
		}
		d.stopConnecting()
		if err == nil {
			d.Hide()
			return true
		}
		// Back onto Connect: startConnect moved focus to Cancel, and leaving it
		// would let the Enter dismissing the error alert close the dialog.
		d.btnFocus = connectBtnConnect
		return true
	}
	if d.forPeer {
		d.app.registerPeer(ctx, opts, phase, done, d.peerThen)
		return
	}
	if qp := d.target; qp != nil {
		then := d.targetThen
		d.app.dialQueryPanel(ctx, qp, opts, d.app.profileOf(opts), phase, done, func() {
			d.app.rememberConnection(opts)
			if then != nil {
				then()
			}
		})
		return
	}
	d.app.connectServer(ctx, opts, phase, done)
}

// stopConnecting leaves the connecting state, stopping the spinner and
// aborting any attempt in flight. Idempotent; after a finished attempt the
// cancel is a no-op.
func (d *ConnectDialog) stopConnecting() {
	if d.connectAttempt != nil {
		close(d.connectAttempt)
		d.connectAttempt = nil
	}
	if d.connectCancel != nil {
		d.connectCancel()
		d.connectCancel = nil
	}
	d.connecting = false
}

// Hide leaves the connecting state so a dismissed dialog does not reopen
// with a spinner running.
func (d *ConnectDialog) Hide() {
	d.cancelInput()
	d.tabs.Focus(false)
	d.fExtraProps.Focus(false)
	d.stopConnecting()
	d.target, d.targetThen = nil, nil
	d.forPeer, d.peerThen = false, nil
	d.SetTitle(connectDialogTitle)
	d.ModalDialog.Hide()
}

// FocusClipboardTargetAt implements core.ClipboardFocuser: a right-click on a
// field of the tab showing focuses it for the app's Cut/Copy/Paste menu. The
// connection string preview is left to its own right-click (showConnStrMenu),
// which adds Copy Connection String; nothing is taken mid-connect, when only
// Cancel answers.
func (d *ConnectDialog) FocusClipboardTargetAt(x, y int) bool {
	if d.connecting {
		return false
	}
	if d.tabs.OverlayActive() {
		return false
	}
	if d.tabs.ActiveContent() == d.properties && d.properties.FocusCopyableAt(x, y) {
		d.setFocus(dialogs.IndexOfFocusable(d.focusable, d.tabs))
		return true
	}
	i := dialogs.ClipboardFieldAt(d.focusable, x, y)
	if i < 0 {
		return false
	}
	d.setFocus(i)
	return true
}

// FocusedClipboardTarget implements core.ClipboardHost: whichever text field or
// editor has focus. A dropdown, checkbox, list or button answers nil.
func (d *ConnectDialog) FocusedClipboardTarget() core.ClipboardTarget {
	if d.connecting {
		return nil
	}
	if d.focusedScope() == d.tabs {
		return d.tabs.FocusedClipboardTarget()
	}
	return dialogs.FocusedClipboardTarget(d.focusable, d.focusIdx)
}
