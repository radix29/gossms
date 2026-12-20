package tui

import (
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/tuikittest"
	"github.com/radix29/tuikit/widgets"
)

// selectAuth picks m in the dialog's auth dropdown the way a user does from
// the keyboard — F4 opens it, arrows move, Enter closes it — so the dialog's
// own reaction to the change runs as it would.
func selectAuth(t *testing.T, d *ConnectDialog, m config.AuthMethod) {
	t.Helper()
	if d.Screen() == nil {
		d.SetScreen(tuikittest.NewScreen(80, 30))
		d.Relayout()
	}
	key := func(k tcell.Key) { d.HandleKey(tcell.NewEventKey(k, "", tcell.ModNone)) }
	d.focusWidget(d.ddAuth)
	key(tcell.KeyF4)
	methods := config.AllAuthMethods()
	for range methods {
		key(tcell.KeyUp)
	}
	for _, x := range methods {
		if x == m {
			break
		}
		key(tcell.KeyDown)
	}
	key(tcell.KeyEnter)
	if d.authMethod() != m || d.ddAuth.OverlayActive() || !d.Visible() {
		t.Fatalf("could not select %s from the keyboard (got %s, open %v)",
			config.AuthMethodName(m), config.AuthMethodName(d.authMethod()), d.ddAuth.OverlayActive())
	}
}

// A new connection encrypts the whole session and authenticates the server.
func TestConnectAuthBindingUsesOfferedIdentityBeforeEnter(t *testing.T) {
	d := withScreen(NewConnectDialog(newTestApp()), tuikittest.NewScreen(120, 40))
	d.Show()
	d.authChoice.SetValues([]config.AuthMethod{config.AuthSQLServer, config.AuthEntraMSI})
	d.focusWidget(d.ddAuth)
	d.HandleKey(key(tcell.KeyF4))
	d.HandleKey(key(tcell.KeyDown))
	if !d.ddAuth.OverlayActive() || d.authMethod() != config.AuthEntraMSI ||
		d.fUser.Enabled() || d.fPassword.Enabled() || !d.fClientID.Enabled() {
		t.Fatal("arrow browsing used an AllAuthMethods index or deferred credential gates until Enter")
	}
	d.HandleKey(key(tcell.KeyEscape))
	if d.authMethod() != config.AuthEntraMSI {
		t.Fatal("closing the popup rolled back immediate auth browsing")
	}
	d.PreFill(&config.Connection{Server: "s", AuthMethod: config.AuthSQLServer})
	if d.authMethod() != config.AuthSQLServer || !d.fPassword.Enabled() {
		t.Fatal("programmatic prefill did not restore typed auth and its host gates")
	}
}

func TestConnectDialogDefaultsToMandatoryEncryption(t *testing.T) {
	d := NewConnectDialog(newTestApp())
	opts := d.currentOptions()
	if opts.Encrypt != config.EncryptMandatory {
		t.Errorf("new dialog Encrypt = %q, want %q", opts.Encrypt, config.EncryptMandatory)
	}
	if opts.TrustServerCertificate {
		t.Error("new dialog bypasses server certificate validation")
	}
}

// A saved connection reopens with its own mode, not the new default — Optional
// included, which is what every entry saved before the dropdown maps to.
func TestConnectDialogPreFillKeepsTheSavedEncryptMode(t *testing.T) {
	d := NewConnectDialog(newTestApp())
	for _, m := range config.AllEncryptModes() {
		d.PreFill(&config.Connection{Server: "s", Encrypt: m, HostNameInCertificate: "cn"})
		if got := d.currentOptions(); got.Encrypt != m || got.HostNameInCertificate != "cn" {
			t.Errorf("PreFill(%q) → Encrypt %q, host %q", m, got.Encrypt, got.HostNameInCertificate)
		}
	}
	// An unknown one is kept, for db to refuse — not silently made Mandatory
	// (TestConnectRefusesAnUnknownSavedEncryptMode).
	d.PreFill(&config.Connection{Server: "s", Encrypt: "bogus"})
	if got := d.currentOptions().Encrypt; got != "bogus" {
		t.Errorf("PreFill of an unknown mode → %q, want it kept", got)
	}
}

// BUG-3: the fields a method does not read are greyed out and are not in the
// options it connects or saves with.
func TestConnectDialogSendsOnlyTheFieldsTheMethodReads(t *testing.T) {
	d := NewConnectDialog(newTestApp())
	d.Show()
	d.fServer.SetValue("s")
	d.fUser.SetValue("user")
	d.fPassword.SetValue("pw")
	d.fTenantID.SetValue("tenant")
	d.fClientID.SetValue("client")

	// Spelled out rather than read from config.FieldsFor, which is what the
	// dialog reads: a test built from the same table agrees with any mistake
	// in it. TenantID is live for every Entra method but Managed Identity, and
	// ClientID for every one that signs in through an app registration.
	type f = config.AuthFields
	cases := map[config.AuthMethod]f{
		config.AuthSQLServer:             {User: true, Password: true},
		config.AuthWindows:               {User: true, Password: true},
		config.AuthEntraDefault:          {Tenant: true},
		config.AuthEntraPassword:         {User: true, Password: true, Tenant: true, Client: true},
		config.AuthEntraMSI:              {Client: true},
		config.AuthEntraServicePrincipal: {Password: true, Tenant: true, Client: true},
		config.AuthEntraInteractive:      {User: true, Tenant: true, Client: true},
		config.AuthEntraDeviceCode:       {Tenant: true, Client: true},
		config.AuthEntraAzCLI:            {Tenant: true},
	}
	if len(cases) != len(config.AllAuthMethods()) {
		t.Fatalf("%d cases for %d auth methods", len(cases), len(config.AllAuthMethods()))
	}
	for m, want := range cases {
		selectAuth(t, d, m)
		enabled := f{User: d.fUser.Enabled(), Password: d.fPassword.Enabled(), Tenant: d.fTenantID.Enabled(), Client: d.fClientID.Enabled()}
		if enabled != want {
			t.Errorf("%s: enabled user/password/tenant/client = %+v, want %+v", config.AuthMethodName(m), enabled, want)
		}
		o := d.currentOptions()
		sent := f{User: o.User != "", Password: o.Password != "", Tenant: o.TenantID != "", Client: o.ClientID != ""}
		if sent != want {
			t.Errorf("%s: options carry user/password/tenant/client = %+v, want %+v", config.AuthMethodName(m), sent, want)
		}
	}

	// Switching back finds the text still there: disabling is not clearing.
	selectAuth(t, d, config.AuthSQLServer)
	if o := d.currentOptions(); o.User != "user" || o.Password != "pw" {
		t.Errorf("after a round trip through other methods, user/password = %q/%q, want user/pw", o.User, o.Password)
	}
}

// Tab steps over a greyed-out field rather than parking focus where no key
// does anything.
func TestConnectDialogTabSkipsDisabledFields(t *testing.T) {
	d := NewConnectDialog(newTestApp())
	d.Show()
	// User, Password, Remember Password and Tenant ID are all greyed for
	// Managed Identity; Client ID is the next live control after the method
	// dropdown.
	selectAuth(t, d, config.AuthEntraMSI)
	d.focusWidget(d.ddAuth)

	d.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	if d.focusedWidget() != d.fClientID {
		t.Fatalf("Tab from Authentication focused %T, want the Client ID field", d.focusedWidget())
	}
	d.HandleKey(tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModNone))
	if d.focusedWidget() != d.ddAuth {
		t.Fatalf("Backtab from Client ID focused %T, want Authentication", d.focusedWidget())
	}
}

// A service principal saved with its application id in User (the only place
// it reached gosmo before) reopens with it in the Client ID field — the one
// that is live for the method — so it is still sent.
func TestConnectDialogPreFillMovesALegacyServicePrincipalId(t *testing.T) {
	d := NewConnectDialog(newTestApp())
	d.PreFill(&config.Connection{Server: "s", AuthMethod: config.AuthEntraServicePrincipal, User: "app-id", Password: "pw"})
	if got := d.currentOptions().ClientID; got != "app-id" {
		t.Errorf("ClientID = %q, want app-id carried over from User", got)
	}
}

// BUG-2: a bad Extra Properties entry is reported in the preview, before
// Connect, instead of the preview showing a string that will not dial.
func TestConnectDialogPreviewReportsABadExtraProperty(t *testing.T) {
	d := NewConnectDialog(newTestApp())
	d.fServer.SetValue("s")
	d.fExtraProps.SetText("database=other")
	d.refreshConnStrPreview()
	if got := d.fConnStrPreview.Text(); len(got) < 6 || got[:6] != "Cannot" {
		t.Errorf("preview = %q, want the refusal", got)
	}
	d.fExtraProps.SetText("ApplicationIntent=ReadOnly")
	d.refreshConnStrPreview()
	if got := d.fConnStrPreview.Text(); len(got) < 12 || got[:12] != "sqlserver://" {
		t.Errorf("preview = %q, want a connection string", got)
	}
}

// Escape on an open dropdown list closes the list only, as in Backup,
// Restore and Options; a second Escape closes the dialog.
func TestConnectDialogEscapeClosesAnOpenListNotTheDialog(t *testing.T) {
	for _, tc := range []struct {
		name string
		dd   func(*ConnectDialog) *widgets.DropDown
	}{
		{"authentication", func(d *ConnectDialog) *widgets.DropDown { return d.ddAuth }},
		{"encrypt", func(d *ConnectDialog) *widgets.DropDown { return d.ddEncrypt }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := func(d *ConnectDialog, k tcell.Key) { d.HandleKey(tcell.NewEventKey(k, "", tcell.ModNone)) }
			d := withScreen(NewConnectDialog(newTestApp()), tuikittest.NewScreen(80, 30))
			d.Show()
			dd := tc.dd(d)
			d.focusWidget(dd)
			key(d, tcell.KeyF4)
			if !dd.OverlayActive() {
				t.Fatal("F4 did not open the list")
			}
			key(d, tcell.KeyEscape)
			if dd.OverlayActive() || !d.Visible() {
				t.Fatalf("after Escape: list open %v, dialog visible %v; want closed list, open dialog",
					dd.OverlayActive(), d.Visible())
			}
			key(d, tcell.KeyEscape)
			if d.Visible() {
				t.Error("a second Escape left the dialog open")
			}
		})
	}
}
