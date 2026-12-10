package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/radix29/gokit/secret"
)

// testConn is a saved connection with pwd as its password; its identity is the
// AAD.
func testConn(pwd string) Connection {
	return Connection{
		Name: "prod", Server: "sql-prod", Port: 1433, Database: "app",
		AuthMethod: AuthSQLServer, User: "sa", Password: pwd,
		Encrypt: EncryptMandatory,
	}
}

func TestEncryptDecryptPasswordRoundTrip(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}

	cases := []string{"s3cr3t!", "with spaces and 'quotes'", "unicode: пароль 密码"}
	for _, plaintext := range cases {
		c := testConn(plaintext)
		enc, err := encryptPassword(key, c)
		if err != nil {
			t.Fatalf("encryptPassword(%q): %v", plaintext, err)
		}
		if enc == plaintext {
			t.Errorf("encryptPassword(%q) returned the plaintext unchanged", plaintext)
		}
		c.Password = enc
		got, ok := decryptPassword(key, c)
		if !ok || got != plaintext {
			t.Errorf("decryptPassword(encryptPassword(%q)) = (%q, %v), want (%q, true)",
				plaintext, got, ok, plaintext)
		}
	}
}

func TestEncryptEmptyPassword(t *testing.T) {
	key := make([]byte, 32)
	enc, err := encryptPassword(key, testConn(""))
	if err != nil {
		t.Fatalf("encryptPassword(\"\"): %v", err)
	}
	if enc != "" {
		t.Errorf("encryptPassword(\"\") = %q, want \"\"", enc)
	}
}

func TestDecryptEmptyString(t *testing.T) {
	key := make([]byte, 32)
	// An empty stored password is not a failed open: ok is true, so Save
	// re-seals normally.
	got, ok := decryptPassword(key, testConn(""))
	if !ok || got != "" {
		t.Errorf("decryptPassword(key, \"\") = (%q, %v), want (\"\", true)", got, ok)
	}
}

func TestDecryptGarbageReturnsEmpty(t *testing.T) {
	key := make([]byte, 32)
	cases := []string{
		"not base64!!", "aGVsbG8=", "AAAA", aadPrefix + "not base64!!", aadPrefix + "AAAA",
		aadPrefix, aadPrefixV3, aadPrefixV2,
	}
	for _, garbage := range cases {
		got, ok := decryptPassword(key, testConn(garbage))
		if ok || got != "" {
			t.Errorf("decryptPassword(key, %q) = (%q, %v), want (\"\", false) — garbage should fail closed and report it",
				garbage, got, ok)
		}
	}
}

func TestPrefixOnlyPasswordsRemainUnreadableOnSave(t *testing.T) {
	for _, prefix := range []string{aadPrefix, aadPrefixV3, aadPrefixV2} {
		t.Run(prefix, func(t *testing.T) {
			cfgDir := scratchConfigDir(t)
			if err := os.MkdirAll(cfgDir, 0o700); err != nil {
				t.Fatal(err)
			}
			c := testConn(prefix)
			c.RememberPassword = true
			data, err := json.Marshal(&Config{Connections: []Connection{c}})
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(cfgDir, "config.json")
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			cfg := Load()
			if len(cfg.Connections) != 1 {
				t.Fatalf("loaded %d connections, want 1", len(cfg.Connections))
			}
			if !cfg.Connections[0].PasswordUnreadable() {
				t.Error("prefix-only password was not marked unreadable")
			}
			if cfg.NeedsReseal() {
				t.Error("prefix-only password requested legacy resealing")
			}
			cfg.MaxCellLength = 77
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
			if got := readStoredPassword(t, path); got != prefix {
				t.Errorf("saved password = %q, want original %q", got, prefix)
			}
		})
	}
}

func TestDecryptWithWrongKeyReturnsEmpty(t *testing.T) {
	key1 := make([]byte, 32)
	key2 := make([]byte, 32)
	for i := range key2 {
		key2[i] = 0xFF
	}

	c := testConn("s3cr3t!")
	enc, err := encryptPassword(key1, c)
	if err != nil {
		t.Fatalf("encryptPassword: %v", err)
	}
	c.Password = enc
	got, ok := decryptPassword(key2, c)
	if ok || got != "" {
		t.Errorf("decryptPassword with wrong key = (%q, %v), want (\"\", false) (GCM auth should fail)", got, ok)
	}
}

// A sealed password must not open under a different connection identity;
// otherwise someone with write access to config.json could move it onto an
// entry aimed at their own host.
func TestPasswordCiphertextIsBoundToItsConnection(t *testing.T) {
	key := make([]byte, 32)
	orig := testConn("s3cr3t!")
	enc, err := encryptPassword(key, orig)
	if err != nil {
		t.Fatalf("encryptPassword: %v", err)
	}

	for _, c := range []struct {
		label  string
		mutate func(Connection) Connection
	}{
		{"retargeted server", func(c Connection) Connection { c.Server = "attacker-host"; return c }},
		{"different user", func(c Connection) Connection { c.User = "other"; return c }},
		{"different auth method", func(c Connection) Connection { c.AuthMethod = AuthWindows; return c }},
		{"different port", func(c Connection) Connection { c.Port = 14330; return c }},
		// Transport settings: changing any downgrades or redirects the
		// connection.
		{"encryption turned down", func(c Connection) Connection { c.Encrypt = EncryptOptional; return c }},
		{"certificate trusted", func(c Connection) Connection { c.TrustServerCertificate = true; return c }},
		{"host name in certificate", func(c Connection) Connection { c.HostNameInCertificate = "attacker-host"; return c }},
		{"extra properties", func(c Connection) Connection { c.ExtraProperties = "failoverpartner=attacker-host"; return c }},
		// Entra: the secret is presented to this tenant and application.
		{"different tenant", func(c Connection) Connection { c.TenantID = "attacker-tenant"; return c }},
		{"different client", func(c Connection) Connection { c.ClientID = "attacker-app"; return c }},
	} {
		t.Run(c.label, func(t *testing.T) {
			moved := c.mutate(orig)
			moved.Password = enc
			got, ok := decryptPassword(key, moved)
			if ok || got != "" {
				t.Errorf("decryptPassword after %s = (%q, %v), want (\"\", false) — the ciphertext was not bound to its connection",
					c.label, got, ok)
			}
		})
	}
}

// Renaming a connection or pointing it at another database on the same server
// is an ordinary edit; neither is in the AAD, so the password survives both.
// (Port is bound since v3: it picks the instance.)
func TestPasswordSurvivesNameAndDatabaseEdits(t *testing.T) {
	key := make([]byte, 32)
	orig := testConn("s3cr3t!")
	enc, err := encryptPassword(key, orig)
	if err != nil {
		t.Fatalf("encryptPassword: %v", err)
	}

	edited := orig
	edited.Name = "production (renamed)"
	edited.Database = "reporting"
	edited.Password = enc
	got, ok := decryptPassword(key, edited)
	if !ok || got != "s3cr3t!" {
		t.Errorf("decryptPassword after a rename/database edit = (%q, %v), want (%q, true)", got, ok, "s3cr3t!")
	}
}

// A pre-binding value (no aadPrefix) must still decrypt, or upgrading empties
// every saved password.
func TestLegacyUnboundPasswordStillDecrypts(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i * 3)
	}
	const plaintext = "legacy-s3cr3t"

	legacy, err := sealLegacyForTest(key, plaintext)
	if err != nil {
		t.Fatalf("sealLegacyForTest: %v", err)
	}
	if strings.HasPrefix(legacy, aadPrefix) {
		t.Fatalf("legacy fixture should not carry %q", aadPrefix)
	}

	c := testConn(legacy)
	got, ok := decryptPassword(key, c)
	if !ok || got != plaintext {
		t.Errorf("decryptPassword(legacy) = (%q, %v), want (%q, true)", got, ok, plaintext)
	}

	// Re-sealing moves it to the bound format.
	c.Password = plaintext
	reSealed, err := encryptPassword(key, c)
	if err != nil {
		t.Fatalf("encryptPassword: %v", err)
	}
	if !strings.HasPrefix(reSealed, aadPrefix) {
		t.Errorf("re-sealed password = %q, want the %q prefix", reSealed, aadPrefix)
	}
}

// A v3 value (no tenant/client binding) must open and re-seal as the current
// format; the gap closes at the next Save.
func TestV3PasswordStillDecryptsAndResealsAsCurrent(t *testing.T) {
	key := make([]byte, 32)
	c := testConn("")
	c.AuthMethod, c.TenantID, c.ClientID = AuthEntraServicePrincipal, "tenant", "app"
	sealed, err := sealWithForTest(key, aadPrefixV3, connectionAADv3(c), "v3-s3cr3t")
	if err != nil {
		t.Fatalf("sealWithForTest: %v", err)
	}
	c.Password = sealed
	if got, ok := decryptPassword(key, c); !ok || got != "v3-s3cr3t" {
		t.Fatalf("decryptPassword(v3) = (%q, %v), want (v3-s3cr3t, true)", got, ok)
	}

	// Still bound to what v3 bound.
	moved := c
	moved.Encrypt = EncryptOptional
	if got, ok := decryptPassword(key, moved); ok || got != "" {
		t.Errorf("v3 value opened with encryption turned down: (%q, %v)", got, ok)
	}

	// A v3 ciphertext relabelled as current must not open: the prefix picks
	// the AAD.
	relabelled := c
	relabelled.Password = aadPrefix + strings.TrimPrefix(sealed, aadPrefixV3)
	if got, ok := decryptPassword(key, relabelled); ok || got != "" {
		t.Errorf("v3 ciphertext opened as current: (%q, %v)", got, ok)
	}

	c.Password = "v3-s3cr3t"
	resealed, err := encryptPassword(key, c)
	if err != nil {
		t.Fatalf("encryptPassword: %v", err)
	}
	if !strings.HasPrefix(resealed, aadPrefix) {
		t.Errorf("re-sealed = %q, want the %q prefix", resealed, aadPrefix)
	}
}

// A v2 value (bound to server/user/auth method) must open and re-seal as the
// current format. v2 didn't bind transport settings; that closes at the next
// Save.
func TestV2PasswordStillDecryptsAndResealsAsCurrent(t *testing.T) {
	key := make([]byte, 32)
	c := testConn("")
	sealed, err := sealV2ForTest(key, c, "v2-s3cr3t")
	if err != nil {
		t.Fatalf("sealV2ForTest: %v", err)
	}
	c.Password = sealed
	if got, ok := decryptPassword(key, c); !ok || got != "v2-s3cr3t" {
		t.Fatalf("decryptPassword(v2) = (%q, %v), want (v2-s3cr3t, true)", got, ok)
	}

	// Still bound to what v2 bound.
	moved := c
	moved.Server = "attacker-host"
	if got, ok := decryptPassword(key, moved); ok || got != "" {
		t.Errorf("v2 value opened under another server: (%q, %v)", got, ok)
	}

	// A v2 ciphertext relabelled as current must not open: the prefix picks
	// the AAD.
	relabelled := c
	relabelled.Password = aadPrefix + strings.TrimPrefix(sealed, aadPrefixV2)
	if got, ok := decryptPassword(key, relabelled); ok || got != "" {
		t.Errorf("v2 ciphertext opened as current: (%q, %v)", got, ok)
	}

	c.Password = "v2-s3cr3t"
	resealed, err := encryptPassword(key, c)
	if err != nil {
		t.Fatalf("encryptPassword: %v", err)
	}
	if !strings.HasPrefix(resealed, aadPrefix) {
		t.Errorf("re-sealed = %q, want the %q prefix", resealed, aadPrefix)
	}
}

// An entry with no Encrypt reads back from disk as Optional; seal and open must
// agree, or the password is unreadable after one round trip.
func TestEmptyEncryptModeSealsAsOptional(t *testing.T) {
	key := make([]byte, 32)
	c := testConn("s3cr3t!")
	c.Encrypt = ""
	enc, err := encryptPassword(key, c)
	if err != nil {
		t.Fatalf("encryptPassword: %v", err)
	}
	c.Password, c.Encrypt = enc, EncryptOptional
	if got, ok := decryptPassword(key, c); !ok || got != "s3cr3t!" {
		t.Errorf("decryptPassword with Encrypt read back as Optional = (%q, %v), want (s3cr3t!, true)", got, ok)
	}
}

// A config holding passwords under every earlier binding reports NeedsReseal,
// and one save leaves all of them under aadPrefix: the app makes that save at
// startup, so a session that changes nothing still retires an unprefixed,
// transplantable blob. A ciphertext that fails to open does not count and is
// written back verbatim; a config already current does not ask for a save.
func TestLoadFlagsLegacyPasswordsAndOneSaveResealsThem(t *testing.T) {
	cfgDir := scratchConfigDir(t)
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i * 7)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, keyFileName), key, 0o600); err != nil {
		t.Fatal(err)
	}

	entry := func(user string) Connection {
		c := testConn("")
		c.User = user
		c.Name = c.GeneratedName()
		return c
	}
	seal := func(c Connection, plain string, sealer func(Connection) (string, error)) Connection {
		t.Helper()
		c.Password = plain
		enc, err := sealer(c)
		if err != nil {
			t.Fatal(err)
		}
		c.Password = enc
		return c
	}
	unprefixed := seal(entry("u1"), "pw-legacy", func(c Connection) (string, error) { return sealLegacyForTest(key, c.Password) })
	v2 := seal(entry("u2"), "pw-v2", func(c Connection) (string, error) { return sealV2ForTest(key, c, c.Password) })
	v3 := seal(entry("u3"), "pw-v3", func(c Connection) (string, error) {
		return sealWithForTest(key, aadPrefixV3, connectionAADv3(c), c.Password)
	})
	v4 := seal(entry("u4"), "pw-v4", func(c Connection) (string, error) { return encryptPassword(key, c) })
	broken := entry("u5")
	broken.Password = aadPrefixV2 + "bm90IGEgY2lwaGVydGV4dA=="

	writeConns := func(conns ...Connection) {
		t.Helper()
		data, err := json.Marshal(&Config{Connections: conns})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	onDisk := func() map[string]string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(cfgDir, "config.json"))
		if err != nil {
			t.Fatal(err)
		}
		var c Config
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, conn := range c.Connections {
			out[conn.User] = conn.Password
		}
		return out
	}

	writeConns(v4, broken)
	if Load().NeedsReseal() {
		t.Error("NeedsReseal with only current and unopenable passwords, want false")
	}

	writeConns(unprefixed, v2, v3, v4, broken)
	cfg := Load()
	if !cfg.NeedsReseal() {
		t.Fatal("NeedsReseal = false with legacy passwords loaded, want true")
	}
	want := map[string]string{"u1": "pw-legacy", "u2": "pw-v2", "u3": "pw-v3", "u4": "pw-v4", "u5": ""}
	for _, c := range cfg.Connections {
		if c.Password != want[c.User] {
			t.Errorf("%s: loaded password %q, want %q", c.User, c.Password, want[c.User])
		}
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if cfg.NeedsReseal() {
		t.Error("NeedsReseal still true after a save")
	}
	for user, pw := range onDisk() {
		if user == "u5" {
			if pw != broken.Password {
				t.Errorf("unopenable ciphertext rewritten: %q, want %q", pw, broken.Password)
			}
			continue
		}
		if !strings.HasPrefix(pw, aadPrefix) {
			t.Errorf("%s: on disk %q after save, want the %q prefix", user, pw, aadPrefix)
		}
	}

	reloaded := Load()
	if reloaded.NeedsReseal() {
		t.Error("NeedsReseal after reloading the re-sealed config, want false")
	}
	for _, c := range reloaded.Connections {
		if c.Password != want[c.User] {
			t.Errorf("%s: reloaded password %q, want %q", c.User, c.Password, want[c.User])
		}
	}
}

// sealV2ForTest produces the v2 format: "v2:" + base64(nonce||ciphertext) with
// the server/user/auth-method AAD.
func sealV2ForTest(key []byte, c Connection, plaintext string) (string, error) {
	return sealWithForTest(key, aadPrefixV2, connectionAADv2(c), plaintext)
}

// sealWithForTest produces prefix + base64(nonce||ciphertext) sealed under aad.
func sealWithForTest(key []byte, prefix string, aad []byte, plaintext string) (string, error) {
	sealed, err := secret.Seal(key, plaintext, aad)
	return prefix + sealed, err
}

// sealLegacyForTest produces the pre-binding format: base64(nonce||ciphertext),
// no AAD or prefix.
func sealLegacyForTest(key []byte, plaintext string) (string, error) {
	return secret.Seal(key, plaintext, nil)
}

func TestLoadOrCreateKeyGeneratesAndPersists(t *testing.T) {
	dir := t.TempDir()

	key1, err := loadOrCreateKey(dir)
	if err != nil {
		t.Fatalf("loadOrCreateKey: %v", err)
	}
	if len(key1) != 32 {
		t.Fatalf("len(key1) = %d, want 32", len(key1))
	}

	if _, err := os.Stat(filepath.Join(dir, keyFileName)); err != nil {
		t.Fatalf("key file was not created: %v", err)
	}

	key2, err := loadOrCreateKey(dir)
	if err != nil {
		t.Fatalf("loadOrCreateKey (second call): %v", err)
	}
	if string(key1) != string(key2) {
		t.Error("loadOrCreateKey returned a different key on the second call; it should reuse the persisted one")
	}
}

func TestLoadOrCreateKeyDifferentDirsGetDifferentKeys(t *testing.T) {
	key1, err := loadOrCreateKey(t.TempDir())
	if err != nil {
		t.Fatalf("loadOrCreateKey: %v", err)
	}
	key2, err := loadOrCreateKey(t.TempDir())
	if err != nil {
		t.Fatalf("loadOrCreateKey: %v", err)
	}
	if string(key1) == string(key2) {
		t.Error("two independently generated keys collided; RNG or generation logic is broken")
	}
}

// The key is written atomically so a crash can't leave a short key that the
// next run rejects with passwords already encrypted under it. Atomicity isn't
// observable here; what is: no temp file left behind and owner-only
// permissions.
func TestLoadOrCreateKeyLeavesOnlyTheKeyFileBehind(t *testing.T) {
	dir := t.TempDir()

	if _, err := loadOrCreateKey(dir); err != nil {
		t.Fatalf("loadOrCreateKey: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != keyFileName {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Fatalf("directory holds %v, want just [%s] — a temp file was left behind", names, keyFileName)
	}

	info, err := entries[0].Info()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("key file mode = %v, want 0600", info.Mode().Perm())
	}
	if info.Size() != 32 {
		t.Errorf("key file is %d bytes, want 32", info.Size())
	}
}

// A malformed existing key file is an error, not a reason to generate a new one
// — overwriting it would destroy the only way to decrypt saved passwords.
func TestLoadOrCreateKeyRejectsWrongSizedKeyFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, keyFileName)
	truncated := []byte("only-sixteen-byt")
	if err := os.WriteFile(path, truncated, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := loadOrCreateKey(dir); err == nil {
		t.Fatal("loadOrCreateKey() = nil error, want a refusal for a wrong-sized key file")
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(truncated) {
		t.Errorf("key file was rewritten (%d bytes), want it left untouched for manual recovery", len(after))
	}
}
