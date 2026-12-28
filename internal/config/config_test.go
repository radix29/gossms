package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestConnectionName(t *testing.T) {
	got := ConnectionName("myserver", 1433, "mydb", "sa")
	want := "myserver,1433,mydb,sa"
	if got != want {
		t.Errorf("ConnectionName(...) = %q, want %q", got, want)
	}
}

func TestConnectionDisplayName(t *testing.T) {
	cases := []struct {
		name string
		c    Connection
		want string
	}{
		{"explicit name wins", Connection{Name: "saved-name", Server: "srv"}, "saved-name"},
		{"falls back to server", Connection{Server: "srv"}, "srv"},
		{"falls back to unnamed", Connection{}, "(unnamed)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.c.DisplayName(); got != c.want {
				t.Errorf("DisplayName() = %q, want %q", got, c.want)
			}
		})
	}
}

func TestAddOrUpdateGeneratesName(t *testing.T) {
	cfg := &Config{}
	cfg.AddOrUpdate(Connection{Server: "srv", Port: 1433, Database: "db", User: "sa"})
	if len(cfg.Connections) != 1 {
		t.Fatalf("len(Connections) = %d, want 1", len(cfg.Connections))
	}
	want := "srv,1433,db,sa"
	if got := cfg.Connections[0].Name; got != want {
		t.Errorf("Name = %q, want %q", got, want)
	}
}

// The generated name (AddOrUpdate's dedup key) must separate distinct
// connections: two service principals on one server (User empty for both), and
// Windows vs every Entra method without a User.
func TestGeneratedNameSeparatesIdentitiesAndMethods(t *testing.T) {
	base := Connection{Server: "srv", Port: 1433, Database: "db"}
	with := func(m AuthMethod, user, client string) Connection {
		c := base
		c.AuthMethod, c.User, c.ClientID = m, user, client
		return c
	}
	cases := []struct {
		c    Connection
		want string
	}{
		// SQL Server Authentication names are unchanged.
		{with(AuthSQLServer, "sa", ""), "srv,1433,db,sa"},
		{with(AuthWindows, "", ""), "srv,1433,db, (Windows)"},
		{with(AuthEntraDefault, "", ""), "srv,1433,db, (Entra Default)"},
		{with(AuthEntraAzCLI, "", ""), "srv,1433,db, (Entra Azure CLI)"},
		{with(AuthEntraServicePrincipal, "", "app-1"), "srv,1433,db,app-1 (Entra Service Principal)"},
		{with(AuthEntraServicePrincipal, "", "app-2"), "srv,1433,db,app-2 (Entra Service Principal)"},
		// Saved before ClientID was the method's field.
		{with(AuthEntraServicePrincipal, "app-3", ""), "srv,1433,db,app-3 (Entra Service Principal)"},
		{with(AuthEntraMSI, "", "mi-1"), "srv,1433,db,mi-1 (Entra Managed Identity)"},
		{with(AuthEntraMSI, "", ""), "srv,1433,db, (Entra Managed Identity)"},
		{with(AuthEntraInteractive, "ann@contoso.com", "app"), "srv,1433,db,ann@contoso.com (Entra MFA)"},
		{with(AuthEntraInteractive, "bob@contoso.com", "app"), "srv,1433,db,bob@contoso.com (Entra MFA)"},
		{with(AuthEntraPassword, "ann@contoso.com", "app"), "srv,1433,db,ann@contoso.com (Entra Password)"},
		{with(AuthEntraDeviceCode, "", ""), "srv,1433,db, (Entra Device Code)"},
	}
	seen := map[string]bool{}
	for _, c := range cases {
		got := c.c.GeneratedName()
		if got != c.want {
			t.Errorf("%s user %q client %q: GeneratedName = %q, want %q",
				AuthMethodName(c.c.AuthMethod), c.c.User, c.c.ClientID, got, c.want)
		}
		if seen[got] {
			t.Errorf("GeneratedName %q generated twice", got)
		}
		seen[got] = true
	}

	cfg := &Config{}
	for _, c := range cases {
		cfg.AddOrUpdate(c.c)
	}
	if len(cfg.Connections) != len(cases) {
		t.Errorf("%d distinct connections saved as %d entries", len(cases), len(cfg.Connections))
	}
}

// Labels are the Connect dropdown items (SSMS names). Relabelling is free — the
// method is stored as its number — but order and numbers are not.
func TestAuthMethodTable(t *testing.T) {
	want := []struct {
		m     AuthMethod
		n     int
		label string
		entra bool
	}{
		{AuthSQLServer, 0, "SQL Server Authentication", false},
		{AuthWindows, 1, "Windows Authentication", false},
		{AuthEntraDefault, 2, "Microsoft Entra Default", true},
		{AuthEntraPassword, 3, "Microsoft Entra Password", true},
		{AuthEntraMSI, 4, "Microsoft Entra Managed Identity", true},
		{AuthEntraServicePrincipal, 5, "Microsoft Entra Service Principal", true},
		{AuthEntraInteractive, 9, "Microsoft Entra MFA", true},
		{AuthEntraDeviceCode, 10, "Microsoft Entra Device Code", true},
		{AuthEntraAzCLI, 11, "Microsoft Entra Azure CLI", true},
	}
	all := AllAuthMethods()
	if len(all) != len(want) {
		t.Fatalf("AllAuthMethods has %d methods, want %d", len(all), len(want))
	}
	for i, w := range want {
		if all[i] != w.m || int(w.m) != w.n {
			t.Errorf("AllAuthMethods()[%d] = %d, want %d", i, all[i], w.n)
		}
		if got := AuthMethodName(w.m); got != w.label {
			t.Errorf("AuthMethodName(%d) = %q, want %q", w.n, got, w.label)
		}
		if got := IsEntraMethod(w.m); got != w.entra {
			t.Errorf("IsEntraMethod(%d) = %v, want %v", w.n, got, w.entra)
		}
	}
	// An unknown method (hand-edited config.json) dials as SQL Server
	// Authentication (db.toGosmoAuth), so it reads that one's fields.
	if AuthMethodName(7) != "Unknown" || IsEntraMethod(7) || FieldsFor(7) != FieldsFor(AuthSQLServer) {
		t.Errorf("unknown method 7: %q, entra %v, fields %+v", AuthMethodName(7), IsEntraMethod(7), FieldsFor(7))
	}
}

// NeedsPassword is the one rule the TUI (Peer seeding) and the CLI (refusing
// before dialling) share: only a method whose credential is the password needs
// one. Windows Authentication with a bare user is a Kerberos keytab /
// credential-cache login and is accepted. Spelled out rather than read from
// the table, so a mistake in authMethods fails here.
func TestNeedsPassword(t *testing.T) {
	required := map[AuthMethod]bool{
		AuthSQLServer:             true,
		AuthWindows:               false,
		AuthEntraDefault:          false,
		AuthEntraPassword:         true,
		AuthEntraMSI:              false,
		AuthEntraServicePrincipal: true,
		AuthEntraInteractive:      false,
		AuthEntraDeviceCode:       false,
		AuthEntraAzCLI:            false,
	}
	if len(required) != len(AllAuthMethods()) {
		t.Fatalf("%d cases for %d auth methods", len(required), len(AllAuthMethods()))
	}
	for _, m := range AllAuthMethods() {
		if got := PasswordRequired(m); got != required[m] {
			t.Errorf("PasswordRequired(%s) = %v, want %v", AuthMethodName(m), got, required[m])
		}
		for _, user := range []string{"", "someone"} {
			c := Connection{AuthMethod: m, User: user}
			if got := c.NeedsPassword(); got != required[m] {
				t.Errorf("%s, user %q, no password: NeedsPassword = %v, want %v", AuthMethodName(m), user, got, required[m])
			}
			c.Password = "pw"
			if c.NeedsPassword() {
				t.Errorf("%s, user %q, with a password: NeedsPassword = true", AuthMethodName(m), user)
			}
		}
	}
}

func TestAddOrUpdateReplacesExistingAndMovesToEnd(t *testing.T) {
	cfg := &Config{}
	cfg.AddOrUpdate(Connection{Server: "a", Port: 1433, Database: "db", User: "u"})
	cfg.AddOrUpdate(Connection{Server: "b", Port: 1433, Database: "db", User: "u"})
	// Re-adding "a" with a new password replaces it in place and makes it the
	// last (most recent) entry.
	cfg.AddOrUpdate(Connection{Server: "a", Port: 1433, Database: "db", User: "u", Password: "new", RememberPassword: true})

	if len(cfg.Connections) != 2 {
		t.Fatalf("len(Connections) = %d, want 2 (no duplicate)", len(cfg.Connections))
	}
	if cfg.Connections[0].Server != "b" {
		t.Errorf("Connections[0].Server = %q, want b", cfg.Connections[0].Server)
	}
	last := cfg.Connections[len(cfg.Connections)-1]
	if last.Server != "a" || last.Password != "new" {
		t.Errorf("Connections[last] = %+v, want Server=a Password=new", last)
	}
}

func TestAddOrUpdateEvictsOldestBeyondCap(t *testing.T) {
	cfg := &Config{}
	for i := range MaxSavedConnections + 3 {
		cfg.AddOrUpdate(Connection{Server: "srv", Port: i, Database: "db", User: "u"})
	}
	if len(cfg.Connections) != MaxSavedConnections {
		t.Fatalf("len(Connections) = %d, want %d", len(cfg.Connections), MaxSavedConnections)
	}
	// The oldest 3 (Port 0,1,2) are evicted; Port == MaxSavedConnections+2 is
	// last.
	first := cfg.Connections[0]
	if first.Port != 3 {
		t.Errorf("Connections[0].Port = %d, want 3 (oldest 3 evicted)", first.Port)
	}
	last := cfg.Connections[len(cfg.Connections)-1]
	if last.Port != MaxSavedConnections+2 {
		t.Errorf("Connections[last].Port = %d, want %d", last.Port, MaxSavedConnections+2)
	}
}

func TestMatchByServer(t *testing.T) {
	cfg := &Config{}
	cfg.AddOrUpdate(Connection{Server: "prod-db-1", Database: "db", User: "u"})
	cfg.AddOrUpdate(Connection{Server: "other", Database: "db", User: "u"})
	cfg.AddOrUpdate(Connection{Server: "prod-db-2", Database: "db", User: "u"})

	matches := cfg.MatchByServer("PROD-")
	if len(matches) != 2 {
		t.Fatalf("len(matches) = %d, want 2", len(matches))
	}
	// Most-recently-used first.
	if matches[0].Server != "prod-db-2" || matches[1].Server != "prod-db-1" {
		t.Errorf("matches = [%q, %q], want [prod-db-2, prod-db-1] (MRU first)", matches[0].Server, matches[1].Server)
	}
}

func TestMatchByServerNoMatch(t *testing.T) {
	cfg := &Config{}
	cfg.AddOrUpdate(Connection{Server: "prod-db-1", Database: "db", User: "u"})
	if matches := cfg.MatchByServer("staging"); len(matches) != 0 {
		t.Errorf("len(matches) = %d, want 0", len(matches))
	}
}

func TestLoadMissingFileReturnsEmptyConfig(t *testing.T) {
	scratchConfigDir(t)
	cfg := Load()
	if cfg == nil {
		t.Fatal("Load() = nil, want an empty *Config")
	}
	if len(cfg.Connections) != 0 {
		t.Errorf("len(Connections) = %d, want 0", len(cfg.Connections))
	}
	if cfg.Theme != ThemeClassic {
		t.Errorf("Theme = %s, want Classic", ColorThemeName(cfg.Theme))
	}
	if cfg.MaxCellLength != DefaultMaxCellLength {
		t.Errorf("MaxCellLength = %d, want default %d", cfg.MaxCellLength, DefaultMaxCellLength)
	}
	if cfg.MaxTextColumnLength != DefaultMaxTextColumnLength {
		t.Errorf("MaxTextColumnLength = %d, want default %d", cfg.MaxTextColumnLength, DefaultMaxTextColumnLength)
	}
}

func TestLoadThemeFromExistingConfig(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
		want ColorTheme
	}{
		{"missing", `{}`, ThemeClassic},
		{"dark", `{"theme":0}`, ThemeDark},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(scratchConfigDir(t), "config.json")
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.data), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := Load().Theme; got != tc.want {
				t.Errorf("Theme = %s, want %s", ColorThemeName(got), ColorThemeName(tc.want))
			}
		})
	}
}

// A config.json from before the text-column cap existed, or with a
// non-positive one, loads with SSMS's default rather than a zero cap that
// would render every text column empty.
func TestLoadDefaultsMaxTextColumnLength(t *testing.T) {
	for _, tc := range []struct {
		data string
		want int
	}{
		{`{}`, DefaultMaxTextColumnLength},
		{`{"max_text_column_length": 0}`, DefaultMaxTextColumnLength},
		{`{"max_text_column_length": -5}`, DefaultMaxTextColumnLength},
		{`{"max_text_column_length": 8192}`, 8192},
	} {
		cfgDir := scratchConfigDir(t)
		if err := os.MkdirAll(cfgDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(tc.data), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := Load().MaxTextColumnLength; got != tc.want {
			t.Errorf("%s: MaxTextColumnLength = %d, want %d", tc.data, got, tc.want)
		}
	}
}

// A config.json with the removed Max Result Rows key must still load.
func TestLoadIgnoresRemovedMaxResultRows(t *testing.T) {
	cfgDir := scratchConfigDir(t)
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := `{"max_result_rows": 500, "max_cell_length": 42}`
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg := Load(); cfg.MaxCellLength != 42 {
		t.Errorf("MaxCellLength = %d, want 42", cfg.MaxCellLength)
	}
}

func TestLoadCorruptFileReturnsEmptyConfig(t *testing.T) {
	cfgDir := scratchConfigDir(t)
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Load()
	if len(cfg.Connections) != 0 {
		t.Errorf("len(Connections) = %d, want 0 for a corrupt file", len(cfg.Connections))
	}
}

// An existing but unreadable config must not be saved over: an empty Config
// written back would destroy a file that's still fine.
func TestLoadRefusesToSaveOverAnUnreadableConfig(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("a 0000 file is still readable (root) or mode bits do not gate reads (Windows)")
	}
	cfgDir := scratchConfigDir(t)
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cfgDir, "config.json")
	original := `{"connections":[{"name":"prod","server":"sql-prod"}],"max_cell_length":42}`
	if err := os.WriteFile(path, []byte(original), 0o000); err != nil {
		t.Fatal(err)
	}

	cfg := Load()
	if len(cfg.Connections) != 0 {
		t.Fatalf("len(Connections) = %d, want 0 — the file was never read", len(cfg.Connections))
	}

	if err := cfg.Save(); err == nil {
		t.Error("Save() = nil error over an unreadable config, want a refusal")
	}

	// The refusal only matters if the file is still intact.
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != original {
		t.Errorf("config.json was rewritten:\n got %s\nwant %s", after, original)
	}
}

// No file at all is an ordinary first run and must stay saveable.
func TestLoadMissingConfigStillSaves(t *testing.T) {
	scratchConfigDir(t)

	cfg := Load()
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save() after a first-run Load: %v", err)
	}
	if _, err := os.Stat(configPath()); err != nil {
		t.Errorf("config.json was not written: %v", err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	cfgDir := scratchConfigDir(t)

	cfg := &Config{}
	cfg.AddOrUpdate(Connection{
		Server:                 "myserver",
		Port:                   1433,
		Database:               "mydb",
		AuthMethod:             AuthSQLServer,
		User:                   "sa",
		Password:               "s3cr3t!",
		RememberPassword:       true,
		TrustServerCertificate: true,
		Encrypt:                EncryptStrict,
		HostNameInCertificate:  "sql.example.com",
		ExtraProperties:        "packetsize=4096",
	})
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save(): %v", err)
	}

	// The config directory (config.json plus the key) must be owner-only. On a
	// fresh install Save's MkdirAll runs first and MkdirAll never chmods an
	// existing directory, so Save's mode is what sticks.
	info, err := os.Stat(cfgDir)
	if err != nil {
		t.Fatalf("stat config dir: %v", err)
	}
	if perm := info.Mode().Perm(); runtime.GOOS != "windows" && perm != 0o700 {
		t.Errorf("config dir permissions = %o, want 0700", perm)
	}

	loaded := Load()
	if len(loaded.Connections) != 1 {
		t.Fatalf("len(loaded.Connections) = %d, want 1", len(loaded.Connections))
	}
	got := loaded.Connections[0]
	want := cfg.Connections[0]
	if got.Server != want.Server || got.Port != want.Port || got.Database != want.Database ||
		got.User != want.User || got.ExtraProperties != want.ExtraProperties ||
		got.Encrypt != want.Encrypt || got.HostNameInCertificate != want.HostNameInCertificate ||
		got.TrustServerCertificate != want.TrustServerCertificate {
		t.Errorf("loaded connection = %+v, want %+v", got, want)
	}
	if got.Password != "s3cr3t!" {
		t.Errorf("Password after round trip = %q, want s3cr3t! (encryption should be transparent)", got.Password)
	}
}

func TestIconStyleDefaultsToEmoji(t *testing.T) {
	cfg := &Config{}
	if cfg.IconStyle != IconStyleEmoji {
		t.Errorf("IconStyle = %v, want IconStyleEmoji (zero value)", cfg.IconStyle)
	}
}

func TestIconStyleRoundTrip(t *testing.T) {
	scratchConfigDir(t)

	cfg := &Config{IconStyle: IconStylePortable}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save(): %v", err)
	}

	loaded := Load()
	if loaded.IconStyle != IconStylePortable {
		t.Errorf("loaded.IconStyle = %v, want IconStylePortable", loaded.IconStyle)
	}
}

func TestSavePasswordIsEncryptedOnDisk(t *testing.T) {
	dir := scratchConfigDir(t)

	cfg := &Config{}
	cfg.AddOrUpdate(Connection{Server: "srv", Database: "db", User: "sa", Password: "s3cr3t!", RememberPassword: true})
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save(): %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "s3cr3t!") {
		t.Error("config.json contains the plaintext password; it should be AES-GCM encrypted")
	}
}

// Save must never leave a partial config.json: a truncated file is invalid JSON
// and Load discards it, losing every connection.
func TestSaveIsAtomic(t *testing.T) {
	scratchConfigDir(t)

	cfg := &Config{}
	cfg.AddOrUpdate(Connection{Server: "myserver", Port: 1433, User: "sa", Password: "hunter2", RememberPassword: true})
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save() = %v", err)
	}

	dir := filepath.Dir(configPath())
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp") {
			t.Errorf("Save left a temp file behind: %s", e.Name())
		}
	}

	// The renamed file must be owner-only, not CreateTemp's mode.
	info, err := os.Stat(configPath())
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); runtime.GOOS != "windows" && perm != 0o600 {
		t.Errorf("config.json mode = %04o, want 0600", perm)
	}

	if got := Load(); len(got.Connections) != 1 || got.Connections[0].Password != "hunter2" {
		t.Errorf("Load() after atomic Save didn't round-trip: %+v", got.Connections)
	}
}

// Save must copy the whole Config so fields added later aren't dropped.
func TestSaveCarriesUnnamedFields(t *testing.T) {
	scratchConfigDir(t)

	cfg := &Config{
		IconStyle:            IconStylePortable,
		Theme:                ThemeLight,
		MaxCellLength:        123,
		MaxTextColumnLength:  512,
		IntelliSenseDisabled: true,
		MarkUnknownTables:    true,
		ConfirmDestructive:   true,
		BuiltInFileDialog:    true,
		IndentWidth:          2,
		SQLFormatStyle:       "lowercase",
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save() = %v", err)
	}
	got := Load()
	if got.IconStyle != IconStylePortable || got.Theme != ThemeLight || got.MaxCellLength != 123 || got.MaxTextColumnLength != 512 ||
		!got.IntelliSenseDisabled || !got.MarkUnknownTables || !got.ConfirmDestructive || !got.BuiltInFileDialog || got.IndentWidth != 2 || got.SQLFormatStyle != "lowercase" {
		t.Errorf("round-tripped config = %+v, want every field preserved", got)
	}
}

// Classic is persisted as 4, after the themes that predate it.
func TestThemeClassicRoundTrip(t *testing.T) {
	scratchConfigDir(t)
	if err := (&Config{Theme: ThemeClassic}).Save(); err != nil {
		t.Fatalf("Save() = %v", err)
	}
	if got := Load().Theme; got != ThemeClassic || int(got) != 4 || ColorThemeName(got) != "Classic" {
		t.Errorf("Theme after round trip = %d (%s), want 4 (Classic)", got, ColorThemeName(got))
	}
}

// Norton is persisted as 5, after Classic.
func TestThemeNortonRoundTrip(t *testing.T) {
	scratchConfigDir(t)
	if err := (&Config{Theme: ThemeNorton}).Save(); err != nil {
		t.Fatalf("Save() = %v", err)
	}
	if got := Load().Theme; got != ThemeNorton || int(got) != 5 || ColorThemeName(got) != "Norton" {
		t.Errorf("Theme after round trip = %d (%s), want 5 (Norton)", got, ColorThemeName(got))
	}
}

// Load clamps an out-of-range or absent indent width to the default, in every
// branch: no file, a parsed file, and an unparseable one.
func TestLoadClampsIndentWidth(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string // "" means write no file at all
		want int
	}{
		{"no file", "", DefaultIndentWidth},
		{"absent", `{}`, DefaultIndentWidth},
		{"zero", `{"indent_width":0}`, DefaultIndentWidth},
		{"negative", `{"indent_width":-3}`, DefaultIndentWidth},
		{"over ceiling", `{"indent_width":99}`, DefaultIndentWidth},
		{"corrupt", `{"indent_width":2`, DefaultIndentWidth},
		{"in range", `{"indent_width":2}`, 2},
		{"at ceiling", `{"indent_width":16}`, MaxIndentWidth},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfgDir := scratchConfigDir(t)
			if tc.raw != "" {
				if err := os.MkdirAll(cfgDir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(tc.raw), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if got := Load().IndentWidth; got != tc.want {
				t.Errorf("Load().IndentWidth = %d, want %d", got, tc.want)
			}
		})
	}
}

// An unparseable config.json is kept as .corrupt before being discarded, so
// server/user/database stay readable by hand.
func TestLoadCorruptFileKeepsACopy(t *testing.T) {
	cfgDir := scratchConfigDir(t)
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"connections":[{"server":"myserver"`) // truncated mid-write
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	Load()

	if got := corruptCopies(t, filepath.Join(cfgDir, "config.json")); len(got) != 1 || got[0] != string(raw) {
		t.Errorf(".corrupt copies = %q, want one holding the original bytes %q", got, raw)
	}
}

// wronglyTypedConfig has two connections and a setting of the wrong type, as a
// hand edit or another build might write it.
const wronglyTypedConfig = `{"connections":[` +
	`{"name":"a","server":"srv-a","port":1433},` +
	`{"name":"b","server":"srv-b","port":1434}],` +
	`"max_cell_length":"40","indent_width":2}`

// One wrongly typed setting must not discard the rest of the file: it once hid
// every saved connection, and the next Save wrote the file back without them.
func TestLoadWronglyTypedSettingKeepsConnections(t *testing.T) {
	cfgDir := scratchConfigDir(t)
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cfgDir, "config.json")
	if err := os.WriteFile(path, []byte(wronglyTypedConfig), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := Load()

	if got := connectionNames(cfg); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("connections = %q, want [a b]", got)
	}
	if cfg.MaxCellLength != DefaultMaxCellLength {
		t.Errorf("MaxCellLength = %d, want the default %d", cfg.MaxCellLength, DefaultMaxCellLength)
	}
	if cfg.IndentWidth != 2 {
		t.Errorf("IndentWidth = %d, want 2 (decoded after the bad value)", cfg.IndentWidth)
	}
	if got := corruptCopies(t, path); len(got) != 1 || got[0] != wronglyTypedConfig {
		t.Errorf(".corrupt copies = %q, want one holding the original bytes", got)
	}

	// Save keeps both connections and rewrites the bad value as a valid one.
	cfg.AddOrUpdate(Connection{Name: "c", Server: "srv-c"})
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	reloaded := Load()
	if got, want := connectionNames(reloaded), []string{"a", "b", ConnectionName("srv-c", 0, "", "")}; !slices.Equal(got, want) {
		t.Errorf("after Save, connections = %q, want %q", got, want)
	}
	if reloaded.MaxCellLength != DefaultMaxCellLength || reloaded.IndentWidth != 2 {
		t.Errorf("after Save, MaxCellLength, IndentWidth = %d, %d; want %d, 2",
			reloaded.MaxCellLength, reloaded.IndentWidth, DefaultMaxCellLength)
	}
}

// A wrongly typed field inside one connection costs that field only: the entry
// keeps its other fields, and the connections after it still load.
func TestLoadWronglyTypedConnectionFieldKeepsTheRest(t *testing.T) {
	cfgDir := scratchConfigDir(t)
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw := `{"connections":[` +
		`{"name":"a","server":"srv-a","port":"1433","encrypt":true},` +
		`{"name":"b","server":"srv-b","port":1434}],"indent_width":2}`
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, load := range []func() *Config{Load, func() *Config {
		c, err := LoadReadOnly()
		if err != nil {
			t.Fatalf("LoadReadOnly: %v, want the wrongly typed field tolerated", err)
		}
		return c
	}} {
		cfg := load()
		if got := connectionNames(cfg); !slices.Equal(got, []string{"a", "b"}) {
			t.Fatalf("connections = %q, want [a b]", got)
		}
		a, b := cfg.Connections[0], cfg.Connections[1]
		if a.Server != "srv-a" || a.Port != 0 || a.Encrypt != EncryptMandatory {
			t.Errorf("a = server %q, port %d, encrypt %q; want srv-a, 0, %q",
				a.Server, a.Port, a.Encrypt, EncryptMandatory)
		}
		if b.Server != "srv-b" || b.Port != 1434 {
			t.Errorf("b = server %q, port %d; want srv-b, 1434", b.Server, b.Port)
		}
		if cfg.IndentWidth != 2 {
			t.Errorf("IndentWidth = %d, want 2", cfg.IndentWidth)
		}
	}
}

// LoadReadOnly reads past a wrongly typed setting as Load does, rather than
// failing every command that needs a profile.
func TestLoadReadOnlyWronglyTypedSettingKeepsConnections(t *testing.T) {
	cfgDir := scratchConfigDir(t)
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cfgDir, "config.json")
	if err := os.WriteFile(path, []byte(wronglyTypedConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	if got := connectionNames(cfg); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("connections = %q, want [a b]", got)
	}
	if got := corruptCopies(t, path); len(got) != 0 {
		t.Errorf("LoadReadOnly kept %d .corrupt copies, want none (it writes nothing)", len(got))
	}
}

// A syntax error still starts empty; the original bytes survive in .corrupt.
func TestLoadSyntaxErrorStillStartsEmpty(t *testing.T) {
	cfgDir := scratchConfigDir(t)
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cfgDir, "config.json")
	raw := `{"connections":[{"name":"a","server":"srv-a"}],"max_cell_length":40,}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Load()
	if len(cfg.Connections) != 0 || cfg.MaxCellLength != DefaultMaxCellLength {
		t.Errorf("connections = %q, MaxCellLength = %d; want none, %d",
			connectionNames(cfg), cfg.MaxCellLength, DefaultMaxCellLength)
	}
	if got := corruptCopies(t, path); len(got) != 1 || got[0] != raw {
		t.Errorf(".corrupt copies = %q, want one holding the original bytes", got)
	}
	if _, err := LoadReadOnly(); err == nil {
		t.Error("LoadReadOnly on a syntax error: nil error, want one")
	}
}

func connectionNames(cfg *Config) []string {
	var names []string
	for _, c := range cfg.Connections {
		names = append(names, c.Name)
	}
	return names
}

// corruptCopies returns the contents of each recovery copy of path
// (path.corrupt*).
func corruptCopies(t *testing.T, path string) []string {
	t.Helper()
	matches, err := filepath.Glob(path + ".corrupt*")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range matches {
		data, err := os.ReadFile(m)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, string(data))
	}
	return got
}

// A config corrupted a second time keeps both recovery copies: one fixed
// .corrupt name lost the first.
func TestASecondCorruptConfigKeepsTheFirstCopy(t *testing.T) {
	cfgDir := scratchConfigDir(t)
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{"connections":[{"server":"first"`, `{"connections":[{"server":"second"`} {
		if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		Load()
	}
	got := corruptCopies(t, filepath.Join(cfgDir, "config.json"))
	slices.Sort(got)
	if want := []string{`{"connections":[{"server":"first"`, `{"connections":[{"server":"second"`}; !slices.Equal(got, want) {
		t.Errorf(".corrupt copies = %q, want %q", got, want)
	}
}

// failKeepCorrupt makes every recovery copy fail for the test's duration.
func failKeepCorrupt(t *testing.T) {
	t.Helper()
	orig := keepCorrupt
	keepCorrupt = func(string, []byte, time.Time) (string, error) {
		return "", errors.New("disk full")
	}
	t.Cleanup(func() { keepCorrupt = orig })
}

// When the corrupt bytes can't be copied aside, config.json is their only
// copy, so Save must not write over it.
func TestACorruptConfigThatCannotBeKeptIsNotSavedOver(t *testing.T) {
	cfgDir := scratchConfigDir(t)
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cfgDir, "config.json")
	raw := `{"connections":[{"server":"myserver"`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	failKeepCorrupt(t)

	cfg := Load()
	cfg.IndentWidth = 2
	if err := cfg.Save(); err == nil {
		t.Error("Save wrote over a corrupt config.json that was kept nowhere else")
	}
	if data, _ := os.ReadFile(path); string(data) != raw {
		t.Errorf("config.json = %q, want it untouched", data)
	}
}

// The same when the file is found corrupt at Save's re-read, not at Load.
func TestSaveDoesNotWriteOverAConfigCorruptedSinceLoadThatCannotBeKept(t *testing.T) {
	scratchConfigDir(t)
	cfg := Load()
	cfg.IndentWidth = 2
	if err := cfg.Save(); err != nil {
		t.Fatalf("first Save: %v", err)
	}
	path := configPath()
	raw := `{"indent_width":`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	failKeepCorrupt(t)

	cfg.IndentWidth = 3
	if err := cfg.Save(); err == nil {
		t.Error("Save wrote over a corrupt config.json that was kept nowhere else")
	}
	if data, _ := os.ReadFile(path); string(data) != raw {
		t.Errorf("config.json = %q, want it untouched", data)
	}
}

// Load sweeps the temp files a save the process died in left behind — each a
// full copy of the config, encrypted passwords included — but not one young
// enough to be another instance's save in progress.
func TestLoadRemovesStaleSaveTempFiles(t *testing.T) {
	cfgDir := scratchConfigDir(t)
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	files := map[string]bool{ // name → want removed
		"config.json.tmp1234567": true,
		"gossms.key.tmp7654321":  true,
		"config.json.tmp42":      false, // fresh
	}
	for name, stale := range files {
		p := filepath.Join(cfgDir, name)
		if err := os.WriteFile(p, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		if stale {
			if err := os.Chtimes(p, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}

	Load()

	for name, want := range files {
		_, err := os.Stat(filepath.Join(cfgDir, name))
		if gone := errors.Is(err, fs.ErrNotExist); gone != want {
			t.Errorf("%s: removed = %v, want %v", name, gone, want)
		}
	}
}

// A pre-binding config.json must still load its plaintext, and the next Save
// rewrites it bound. Otherwise every saved password empties on upgrade.
func TestLoadMigratesLegacyUnboundPasswordOnNextSave(t *testing.T) {
	dir := scratchConfigDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	key, err := loadOrCreateKey(dir)
	if err != nil {
		t.Fatalf("loadOrCreateKey: %v", err)
	}

	const plaintext = "legacy-s3cr3t"
	legacy, err := sealLegacyForTest(key, plaintext)
	if err != nil {
		t.Fatalf("sealLegacyForTest: %v", err)
	}
	onDisk := &Config{Connections: []Connection{{
		Name: "prod", Server: "sql-prod", Port: 1433, Database: "app",
		AuthMethod: AuthSQLServer, User: "sa", Password: legacy,
	}}}
	data, err := json.MarshalIndent(onDisk, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath(), data, 0o600); err != nil {
		t.Fatal(err)
	}

	// Load reads the pre-binding format.
	cfg := Load()
	if len(cfg.Connections) != 1 {
		t.Fatalf("len(Connections) = %d, want 1", len(cfg.Connections))
	}
	if got := cfg.Connections[0].Password; got != plaintext {
		t.Fatalf("Load() password = %q, want %q — legacy config did not migrate", got, plaintext)
	}

	// Saving rewrites it bound, and it still round-trips.
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save(): %v", err)
	}
	raw, err := os.ReadFile(configPath())
	if err != nil {
		t.Fatal(err)
	}
	var reread Config
	if err := json.Unmarshal(raw, &reread); err != nil {
		t.Fatal(err)
	}
	stored := reread.Connections[0].Password
	if !strings.HasPrefix(stored, aadPrefix) {
		t.Errorf("stored password = %q, want the %q prefix after re-save", stored, aadPrefix)
	}
	if strings.Contains(string(raw), plaintext) {
		t.Error("plaintext password appears in the saved file")
	}
	if got := Load().Connections[0].Password; got != plaintext {
		t.Errorf("password after migration round trip = %q, want %q", got, plaintext)
	}
}

// A password whose ciphertext no longer opens (key file replaced) must survive
// an unrelated save, so a restored key can still read it.
func TestUndecryptablePasswordSurvivesAnUnrelatedSave(t *testing.T) {
	scratchConfigDir(t)

	cfg := &Config{}
	cfg.AddOrUpdate(Connection{Server: "srv", User: "sa", Password: "s3cr3t!", RememberPassword: true})
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save(): %v", err)
	}
	cfgPath := configPath()
	sealedBefore := readStoredPassword(t, cfgPath)
	if sealedBefore == "" {
		t.Fatal("nothing was stored for the password")
	}

	// Replace the key so the ciphertext can't be opened; keep the real one to
	// restore at the end.
	keyPath := filepath.Join(filepath.Dir(cfgPath), keyFileName)
	origKey, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, bytes.Repeat([]byte{0xAB}, 32), 0o600); err != nil {
		t.Fatal(err)
	}

	loaded := Load()
	if len(loaded.Connections) != 1 {
		t.Fatalf("Load() returned %d connections, want 1", len(loaded.Connections))
	}
	if got := loaded.Connections[0].Password; got != "" {
		t.Errorf("Password = %q, want \"\" — an unopenable ciphertext must not surface as plaintext", got)
	}

	// An unrelated setting changes and the config is written back.
	loaded.MaxCellLength = 99
	if err := loaded.Save(); err != nil {
		t.Fatalf("Save() after failed decrypt: %v", err)
	}

	if got := readStoredPassword(t, cfgPath); got != sealedBefore {
		t.Errorf("stored password after an unrelated Save = %q, want the original ciphertext %q — "+
			"it was overwritten and is now unrecoverable", got, sealedBefore)
	}

	// Restoring the original key brings the password back.
	if err := os.WriteFile(keyPath, origKey, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Load(); len(got.Connections) != 1 || got.Connections[0].Password != "s3cr3t!" {
		t.Errorf("Load() after restoring the key = %+v, want the password back as %q",
			got.Connections, "s3cr3t!")
	}
}

// The preserved ciphertext isn't sticky: reconnecting goes through AddOrUpdate
// with empty sealed, replacing it.
func TestReenteredPasswordReplacesAnUnopenableOne(t *testing.T) {
	scratchConfigDir(t)

	cfg := &Config{}
	cfg.AddOrUpdate(Connection{Server: "srv", User: "sa", Password: "old-secret", RememberPassword: true})
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save(): %v", err)
	}
	cfgPath := configPath()
	stale := readStoredPassword(t, cfgPath)

	keyPath := filepath.Join(filepath.Dir(cfgPath), keyFileName)
	if err := os.WriteFile(keyPath, bytes.Repeat([]byte{0xCD}, 32), 0o600); err != nil {
		t.Fatal(err)
	}

	loaded := Load()
	loaded.AddOrUpdate(Connection{Server: "srv", User: "sa", Password: "new-secret", RememberPassword: true})
	if err := loaded.Save(); err != nil {
		t.Fatalf("Save() after re-entry: %v", err)
	}

	if got := readStoredPassword(t, cfgPath); got == stale {
		t.Error("re-entering the password left the old unopenable ciphertext in place")
	}
	if got := Load(); len(got.Connections) != 1 || got.Connections[0].Password != "new-secret" {
		t.Errorf("Load() after re-entry didn't return the new password: %+v", got.Connections)
	}
}

// A key file that can't be used doesn't block the save (T68): settings and
// connections are written, every stored ciphertext goes back as it was, and
// only the passwords that would need the key are left out, named in the error.
func TestABadKeyFileStillSavesEverythingButNewPasswords(t *testing.T) {
	scratchConfigDir(t)

	cfg := &Config{}
	cfg.AddOrUpdate(Connection{Server: "srv", User: "sa", Password: "s3cr3t!", RememberPassword: true})
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save(): %v", err)
	}
	cfgPath := configPath()
	sealedBefore := readStoredPassword(t, cfgPath)
	keyPath := filepath.Join(filepath.Dir(cfgPath), keyFileName)
	origKey, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}

	loaded := Load()
	loaded.MaxCellLength = 77
	// Re-entering the saved password, and a new connection with one: neither
	// can be sealed.
	loaded.AddOrUpdate(Connection{Server: "srv", User: "sa", Password: "changed", RememberPassword: true})
	loaded.AddOrUpdate(Connection{Server: "other", User: "u", Password: "pw", RememberPassword: true})
	err = loaded.Save()
	if err == nil || !strings.Contains(err.Error(), "expected 32") {
		t.Fatalf("Save() = %v, want the key file's error", err)
	}
	for _, conn := range loaded.Connections {
		if !strings.Contains(err.Error(), conn.Name) {
			t.Errorf("error %q doesn't name %s, whose password wasn't saved", err, conn.Name)
		}
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var onDisk Config
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatal(err)
	}
	if onDisk.MaxCellLength != 77 {
		t.Errorf("MaxCellLength on disk = %d, want the changed 77", onDisk.MaxCellLength)
	}
	if len(onDisk.Connections) != 2 {
		t.Fatalf("connections on disk = %d, want 2", len(onDisk.Connections))
	}
	for _, conn := range onDisk.Connections {
		switch conn.Server {
		case "srv":
			if conn.Password != sealedBefore {
				t.Errorf("srv's stored password = %q, want the original ciphertext kept", conn.Password)
			}
		case "other":
			if conn.Password != "" {
				t.Errorf("other's stored password = %q, want none: it could not be sealed", conn.Password)
			}
		}
	}

	// The session keeps what was typed; a restored key opens the old one.
	if got := loaded.Connections[len(loaded.Connections)-1].Password; got != "pw" {
		t.Errorf("in-memory password = %q, want the typed one kept for this session", got)
	}
	if err := os.WriteFile(keyPath, origKey, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, conn := range Load().Connections {
		if conn.Server == "srv" && conn.Password != "s3cr3t!" {
			t.Errorf("srv's password after restoring the key = %q, want %q", conn.Password, "s3cr3t!")
		}
	}
}

// readStoredPassword reads the single saved connection's raw encrypted password
// from config.json.
func readStoredPassword(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var onDisk struct {
		Connections []struct {
			Password string `json:"password"`
		} `json:"connections"`
	}
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatal(err)
	}
	if len(onDisk.Connections) != 1 {
		t.Fatalf("config.json has %d connections, want 1", len(onDisk.Connections))
	}
	return onDisk.Connections[0].Password
}

// PasswordUnreadable separates "no password saved" from "saved but unopenable"
// — Load blanks Password for both, but the second is a guaranteed login
// failure.
func TestPasswordUnreadableDistinguishesNoPasswordFromASealedOne(t *testing.T) {
	for _, tc := range []struct {
		name string
		conn Connection
		want bool
	}{
		{"no password at all", Connection{Server: "a"}, false},
		{"password available", Connection{Server: "a", Password: "pw"}, false},
		{"sealed and not opened", Connection{Server: "a", sealed: "gAAA-nope"}, true},
		// Can't come out of Load, but the password is what a caller uses, so it
		// wins.
		{"opened, ciphertext retained", Connection{Server: "a", Password: "pw", sealed: "gAAA"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.conn.PasswordUnreadable(); got != tc.want {
				t.Errorf("PasswordUnreadable() = %v, want %v", got, tc.want)
			}
		})
	}
}

// Load produces this state: an unopenable ciphertext yields an empty Password
// with the ciphertext stashed.
func TestLoadMarksAnUndecryptablePasswordUnreadable(t *testing.T) {
	cfgDir := scratchConfigDir(t)
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := `{"connections": [
		{"server": "ubusql2", "user": "sa", "password": "not-a-ciphertext"},
		{"server": "ubusql3", "auth_method": 1}
	]}`
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := Load()
	if len(cfg.Connections) != 2 {
		t.Fatalf("len(Connections) = %d, want 2", len(cfg.Connections))
	}
	if !cfg.Connections[0].PasswordUnreadable() {
		t.Error("an undecryptable password did not report as unreadable")
	}
	if cfg.Connections[1].PasswordUnreadable() {
		t.Error("a connection that never had a password reports as unreadable")
	}
}

// The legacy boolean "encrypt" maps onto the two modes it could express;
// "encrypt_mode" wins when present.
func TestLoadMapsTheLegacyEncryptBoolean(t *testing.T) {
	cases := []struct {
		json string
		want EncryptMode
	}{
		{`{"server":"s","encrypt":true}`, EncryptMandatory},
		{`{"server":"s","encrypt":false}`, EncryptOptional},
		{`{"server":"s"}`, EncryptOptional},
		{`{"server":"s","encrypt":false,"encrypt_mode":"strict"}`, EncryptStrict},
		{`{"server":"s","encrypt":true,"encrypt_mode":"optional"}`, EncryptOptional},
	}
	for _, c := range cases {
		var conn Connection
		if err := json.Unmarshal([]byte(c.json), &conn); err != nil {
			t.Fatalf("Unmarshal(%s): %v", c.json, err)
		}
		if conn.Encrypt != c.want || conn.Server != "s" {
			t.Errorf("Unmarshal(%s) → Encrypt %q, Server %q; want %q, s", c.json, conn.Encrypt, conn.Server, c.want)
		}
	}
}

// Older releases decode "encrypt" as a bool and a string fails the whole file,
// so the boolean is still written (true unless Optional).
func TestSaveKeepsTheLegacyEncryptBooleanForADowngrade(t *testing.T) {
	for mode, legacy := range map[EncryptMode]bool{
		EncryptOptional: false, EncryptMandatory: true, EncryptStrict: true, "": false,
	} {
		data, err := json.Marshal(Connection{Server: "s", Encrypt: mode})
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		var old struct {
			Server  string `json:"server"`
			Encrypt bool   `json:"encrypt"`
		}
		if err := json.Unmarshal(data, &old); err != nil {
			t.Fatalf("an old release could not read %s: %v", data, err)
		}
		if old.Encrypt != legacy || old.Server != "s" {
			t.Errorf("mode %q wrote encrypt=%v (%s), want %v", mode, old.Encrypt, data, legacy)
		}
	}
}

// A log past the limit moves to .1 and a fresh one starts; one under it is
// appended to. Only one generation is kept.
func TestOpenLogFileRotatesOnlyPastTheLimit(t *testing.T) {
	scratchConfigDir(t)
	path, err := LogFilePath()
	if err != nil {
		t.Fatal(err)
	}

	writeLog := func(content string) {
		t.Helper()
		f, err := OpenLogFile()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(content); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	read := func(p string) string {
		t.Helper()
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	writeLog("small\n")
	writeLog("more\n")
	if got := read(path); got != "small\nmore\n" {
		t.Fatalf("a log under the limit was not appended to: %q", got)
	}
	if _, err := os.Stat(path + ".1"); !os.IsNotExist(err) {
		t.Fatalf("a log under the limit was rotated (stat .1: %v)", err)
	}

	big := strings.Repeat("x", MaxLogSize+1)
	if err := os.WriteFile(path, []byte(big), 0o600); err != nil {
		t.Fatal(err)
	}
	writeLog("fresh\n")
	if got := read(path); got != "fresh\n" {
		t.Errorf("after rotation the log holds %d bytes, want only the new line", len(got))
	}
	if got := read(path + ".1"); got != big {
		t.Errorf(".1 holds %d bytes, want the %d-byte old log", len(got), len(big))
	}

	if err := os.WriteFile(path, []byte(big+"second"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeLog("third\n")
	if got := read(path + ".1"); got != big+"second" {
		t.Errorf("the second rotation did not replace .1 (%d bytes)", len(got))
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("fresh log mode = %v, want 0600", fi.Mode().Perm())
	}
}

// Remember Password gates whether a password reaches config.json at all.
// Unchecked, the entry is still saved — it is what the Connect dialog's
// History pane lists — but with no password and, crucially, no ciphertext
// left over from an earlier save that had one: a reload must report "no
// password saved", not "saved but unreadable", or the next connect dials
// with "" and reads as a login failure instead of a prompt.
func TestRememberPasswordGatesWhatIsStored(t *testing.T) {
	scratchConfigDir(t)

	conn := Connection{Server: "srv", User: "sa", Password: "s3cr3t!", RememberPassword: true}
	cfg := &Config{}
	cfg.AddOrUpdate(conn)
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save() with the box checked: %v", err)
	}
	loaded := Load()
	if len(loaded.Connections) != 1 || loaded.Connections[0].Password != "s3cr3t!" {
		t.Fatalf("checked: loaded = %+v, want the password back", loaded.Connections)
	}
	if !loaded.Connections[0].RememberPassword {
		t.Error("checked: RememberPassword did not round-trip")
	}

	// The same connection reconnected with the box unchecked.
	conn.RememberPassword = false
	loaded.AddOrUpdate(conn)
	if got := loaded.Connections[0].Password; got != "" {
		t.Errorf("unchecked: AddOrUpdate stored %q, want the password dropped", got)
	}
	if err := loaded.Save(); err != nil {
		t.Fatalf("Save() with the box unchecked: %v", err)
	}
	again := Load()
	if len(again.Connections) != 1 {
		t.Fatalf("unchecked: len(Connections) = %d, want the entry kept", len(again.Connections))
	}
	if got := again.Connections[0]; got.Password != "" || got.PasswordUnreadable() {
		t.Errorf("unchecked: Password = %q, PasswordUnreadable = %v; want empty and readable",
			got.Password, got.PasswordUnreadable())
	}

	// The caller's own copy still carries the password — App.connectServer
	// hands the same value to rememberPeerCredentials for live peer connects.
	if conn.Password != "s3cr3t!" {
		t.Errorf("AddOrUpdate mutated the caller's connection: Password = %q", conn.Password)
	}
}

// RemoveConnection is the Connect dialog's Delete button: the entry goes, and
// with it the sealed password it carried.
func TestRemoveConnection(t *testing.T) {
	c := &Config{}
	c.AddOrUpdate(Connection{Server: "a", User: "sa", Password: "p", RememberPassword: true})
	c.AddOrUpdate(Connection{Server: "b", User: "sa"})
	name := c.Connections[0].Name

	if !c.RemoveConnection(name) {
		t.Fatalf("RemoveConnection(%q) found nothing", name)
	}
	if len(c.Connections) != 1 || c.Connections[0].Server != "b" {
		t.Fatalf("connections after the removal: %+v", c.Connections)
	}
	if c.RemoveConnection(name) {
		t.Error("removing the same connection twice reported a second hit")
	}

	// An entry saved by an older build may carry a Name that isn't its
	// generated one; matching on the generated name too keeps it deletable.
	legacy := Connection{Name: "hand written", Server: "c", User: "sa"}
	c.Connections = append(c.Connections, legacy)
	if !c.RemoveConnection(legacy.GeneratedName()) {
		t.Errorf("a connection named %q could not be removed by its generated name %q",
			legacy.Name, legacy.GeneratedName())
	}
}

// Older configs can hold entries with distinct custom names that generate the
// same name; saving over them must remove every one, or a stale duplicate stays
// in Recent Connections.
func TestAddOrUpdateReplacesEveryLegacyDuplicate(t *testing.T) {
	c := &Config{}
	c.Connections = []Connection{
		{Name: "prod (old)", Server: "srv", User: "sa", Database: "Sales"},
		{Name: "other", Server: "elsewhere", User: "sa"},
		{Name: "prod (older)", Server: "srv", User: "sa", Database: "Sales"},
	}
	conn := Connection{Server: "srv", User: "sa", Database: "Sales"}
	c.AddOrUpdate(conn)

	var names []string
	for _, existing := range c.Connections {
		names = append(names, existing.Name)
	}
	if want := []string{"other", conn.GeneratedName()}; !slices.Equal(names, want) {
		t.Errorf("connections after saving over two legacy duplicates = %q, want %q", names, want)
	}

	// RemoveConnection likewise takes every copy in one call.
	c.Connections = append(c.Connections,
		Connection{Name: "a", Server: "x", User: "u"},
		Connection{Name: "b", Server: "x", User: "u"})
	if !c.RemoveConnection(Connection{Server: "x", User: "u"}.GeneratedName()) {
		t.Fatal("RemoveConnection found neither legacy copy")
	}
	for _, existing := range c.Connections {
		if existing.Server == "x" {
			t.Errorf("RemoveConnection left a copy behind: %+v", existing)
		}
	}
}

// T58: the UI goroutine snapshots with BeginSave and adopts with EndSave while
// Run writes the file elsewhere. A connection added and a setting changed in
// between must stay in memory and reach the file on the next save — neither
// adopted as written, nor overwritten by the adoption.
func TestEndSaveKeepsChangesMadeWhileTheJobRan(t *testing.T) {
	scratchConfigDir(t)
	servers := func(conns []Connection) (out []string) {
		for _, c := range conns {
			out = append(out, c.Server)
		}
		return out
	}
	c := Load()
	c.AddOrUpdate(Connection{Server: "a"})
	j := c.BeginSave()
	c.AddOrUpdate(Connection{Server: "b"})
	c.IndentWidth = 2
	if err := j.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	c.EndSave(j)
	if got := servers(c.Connections); strings.Join(got, ",") != "a,b" {
		t.Fatalf("in memory after EndSave: %v, want [a b]", got)
	}
	disk := Load()
	if got := servers(disk.Connections); strings.Join(got, ",") != "a" || disk.IndentWidth != DefaultIndentWidth {
		t.Fatalf("on disk after the job: %v, indent %d — want [a] and the default indent", got, disk.IndentWidth)
	}
	c.EndSave(j) // a second end must not replay anything
	if got := servers(c.Connections); strings.Join(got, ",") != "a,b" {
		t.Fatalf("after ending the job twice: %v", got)
	}

	if err := c.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	disk = Load()
	if got := servers(disk.Connections); strings.Join(got, ",") != "a,b" || disk.IndentWidth != 2 {
		t.Errorf("on disk after the next save: %v, indent %d — want [a b] and 2", got, disk.IndentWidth)
	}
}

// A job that wrote nothing adopts nothing: its connection changes stay pending
// for the next save.
func TestEndSaveOfAFailedJobKeepsTheChangesPending(t *testing.T) {
	scratchConfigDir(t)
	c := Load()
	c.AddOrUpdate(Connection{Server: "a"})
	j := c.BeginSave()
	j.unreadable = os.ErrPermission
	if err := j.Run(); err == nil {
		t.Fatal("Run wrote over a file marked unreadable")
	}
	c.EndSave(j)
	if len(c.ops) != 1 {
		t.Fatalf("pending ops after a failed job: %d, want 1", len(c.ops))
	}
	if err := c.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if got := Load().Connections; len(got) != 1 || got[0].Server != "a" {
		t.Errorf("on disk after the retry: %+v", got)
	}
}

// Each theme has its own tree style: the mc themes and Norton default to
// lines, the rest to [+]; a default is stored as no entry, and a saved one
// survives JSON.
func TestTreeStylePerTheme(t *testing.T) {
	c := new(Config)
	for _, th := range AllColorThemes() {
		want := TreeStylePlus
		if th == ThemeMC || th == ThemeMCRetro || th == ThemeNorton {
			want = TreeStyleLines
		}
		if got := c.TreeStyleFor(th); got != want {
			t.Errorf("default for %v = %v, want %v", ColorThemeName(th), got, want)
		}
	}
	c.SetTreeStyle(ThemeDark, TreeStyleLines)
	c.SetTreeStyle(ThemeMC, TreeStylePlus)
	c.SetTreeStyle(ThemeLight, TreeStylePlus) // its default: no entry
	if len(c.TreeStyles) != 2 {
		t.Fatalf("TreeStyles = %v, want only Dark and mc", c.TreeStyles)
	}
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeConfig(data)
	if err != nil {
		t.Fatal(err)
	}
	if got.TreeStyleFor(ThemeDark) != TreeStyleLines || got.TreeStyleFor(ThemeMC) != TreeStylePlus ||
		got.TreeStyleFor(ThemeLight) != TreeStylePlus || got.TreeStyleFor(ThemeMCRetro) != TreeStyleLines {
		t.Errorf("after round trip %s: %v", data, got.TreeStyles)
	}
	c.SetTreeStyle(ThemeDark, TreeStylePlus)
	c.SetTreeStyle(ThemeMC, TreeStyleLines)
	if c.TreeStyles != nil {
		t.Errorf("all defaults again, TreeStyles = %v, want nil", c.TreeStyles)
	}
}
