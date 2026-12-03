// Package db wraps gosmo for gossms connection management.
package db

import (
	"cmp"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
)

// maxOpenConns and maxIdleConns bound gosmo's pool per connection. Detail panels
// fan out one connection per row; gosmo's default MaxIdleConns (2) would close
// them again and pay full setup on every refresh. sql.DB queues past
// MaxOpenConns rather than erroring. On Azure SQL Database both are per pool,
// and gosmo opens one per database browsed; it caps those pools' idle
// sessions itself (see gosmo.ConnectionOptions.MaxOpenConns).
//
// ConnMaxIdleTime is left at gosmo's default (5 minutes). gossms held it at
// 60 s while a database-scoped write left its pooled session inside the
// database, holding a shared lock until the next checkout reset it: someone
// else's RESTORE, SET OFFLINE or SET SINGLE_USER failed "Exclusive access
// could not be obtained" meanwhile, and an AUTO_CLOSE database stayed open.
// Since gosmo's procRead (reads, 2026-10-23) and execIn (writes, 2026-10-24)
// a pooled session never leaves its login database, so an idle one holds
// nothing. A query panel's session (gosmo.AcquireConn) is discarded on close,
// not pooled, and query.Execute discards a connection its run left in another
// database.
const (
	maxOpenConns = 20
	maxIdleConns = 10
)

// connectTimeout bounds one connection attempt (dial, TLS, login, gosmo's
// server-info read). Also written into the DSN, so the driver's limit agrees.
const connectTimeout = 30 * time.Second

// Role says what a connection is for, which decides the program_name it reports
// (Activity Monitor, sp_who2, XEvents), as SSMS names sessions per window type.
type Role int

const (
	// RoleExplorer is Object Explorer and everything reading through it: detail
	// panes, property sheets, dashboards, AG peers.
	RoleExplorer Role = iota
	// RoleQuery is a query panel's own connection.
	RoleQuery
	// RoleActivityMonitor is the Activity Monitor's collectors.
	RoleActivityMonitor
	// RoleXEventProfiler is an Extended Events viewer's reads (Watch Live
	// Data, View Target Data) — SSMS's own name for its XEvent Profiler
	// connection.
	RoleXEventProfiler
	// RoleCLI is a command-line call's connection (internal/cli): one per
	// process, so agents' sessions are told apart from the TUI's in DMVs.
	RoleCLI
)

// ApplicationName returns the program_name a connection in role r reports.
func (r Role) ApplicationName() string {
	switch r {
	case RoleQuery:
		return "goSSMS - Query"
	case RoleActivityMonitor:
		return "goSSMS - Activity Monitor"
	case RoleXEventProfiler:
		return "goSSMS - XEvent Profiler"
	case RoleCLI:
		return "goSSMS - CLI"
	default:
		return "goSSMS"
	}
}

// ConnectionError is Connect's error type. Err is the underlying failure (via
// Unwrap, for errors.Is/AsType or gosmo.IsRetryable); Cause is the display
// message.
type ConnectionError struct {
	Server string
	Cause  string
	Err    error
}

func (e *ConnectionError) Error() string {
	return fmt.Sprintf("connect to %s: %s", e.Server, e.Cause)
}

// Unwrap exposes the underlying connect failure to errors.Is/As/AsType.
func (e *ConnectionError) Unwrap() error { return e.Err }

// ServerConn wraps a gosmo server connection plus its config.
type ServerConn struct {
	Opts   config.Connection
	Server *gosmo.Server

	// closed is atomic: Close runs on the UI goroutine while Peer's cache
	// lookups call IsOpen from loader goroutines. Not derived from
	// Server.Context(), so a bare &ServerConn{} (tests) reads open.
	closed atomic.Bool

	// role is what Connect opened this connection for; peers inherit
	// it, so AG replica reads report Object Explorer's program_name.
	role Role

	// peerFields caches connections to other instances in the topology (Always
	// On replicas); see peer.go.
	peerFields

	// capabilityFields caches what the login may do; see capabilities.go.
	capabilityFields
}

// Connect opens a connection for role. Cancelling ctx aborts the attempt
// in flight; connectTimeout always applies too. ctx covers only the attempt; the
// connection lives until Close.
//
// A NeedsSignIn method signs in first under SignInTimeout (see SignIn), so the
// connect timeout never has to cover finding a phone.
//
// Failures are *ConnectionError, including option errors before dialling (an
// unknown auth method, a malformed Extra Properties entry, or one naming a
// dialog-owned setting).
func Connect(ctx context.Context, opts config.Connection, role Role) (*ServerConn, error) {
	co, err := toGosmoOptions(opts, role)
	if err != nil {
		return nil, &ConnectionError{Server: opts.Server, Cause: err.Error(), Err: err}
	}
	if NeedsSignIn(opts.AuthMethod) {
		if err := signIn(ctx, opts, co); err != nil {
			return nil, err
		}
	}
	if config.IsEntraMethod(opts.AuthMethod) {
		entraUsed.Store(true)
	}
	// The probe below gets the caller's ctx, not the dial's timeout: a slow
	// dial must not eat the probe's own budget.
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	// A sign-in SignIn couldn't do ahead happens in the dial; a device code
	// shown then cancels the same way.
	ctx = withSignInCanceller(ctx, cancel)

	srv, err := gosmo.Connect(ctx, co)
	if err != nil {
		err = explainExtraProperty(err)
		return nil, &ConnectionError{Server: opts.Server, Cause: err.Error() + certStoreHint(err) + trustHint(opts, err), Err: err}
	}
	return newServerConn(parent, opts, srv, role), nil
}

// newServerConn is Connect's tail over a connected srv; ctx is the
// caller's, for the capability probe.
//
// Only Object Explorer's connection gates on the server-scope capability set;
// other roles would pay a round trip for an answer nothing reads. AG peers
// inherit RoleExplorer, so they still probe.
func newServerConn(ctx context.Context, opts config.Connection, srv *gosmo.Server, role Role) *ServerConn {
	sc := &ServerConn{Opts: opts, Server: srv, role: role}
	if role == RoleExplorer {
		sc.ProbeCapabilities(ctx)
	}
	return sc
}

// IsFabricDW reports whether the connection is to a Fabric Warehouse, as
// gosmo decided at connect (gosmo.Server.IsFabricDW()); false with no Server.
func (sc *ServerConn) IsFabricDW() bool { return sc != nil && sc.Server.IsFabricDW() }

// toGosmoOptions is the single conversion from config.Connection to dialled
// gosmo.ConnectionOptions, used by Connect and BuildConnectionString so the
// dialog preview is exactly what's sent.
//
// Dialog fields don't map one-to-one: a service principal's application id is
// gosmo's User (secret as Password); the app registration for Password, MFA and
// Device Code is ApplicationClientID; only a user-assigned managed identity uses
// ClientID. A service principal saved with its id in User is the fallback. MFA's
// User is a login hint. Fields a method doesn't use (config.FieldsFor) are not
// passed. Every Entra method gets the shared entraCache and device-code prompt
// (entra.go).
func toGosmoOptions(opts config.Connection, role Role) (gosmo.ConnectionOptions, error) {
	auth, err := toGosmoAuth(opts.AuthMethod)
	if err != nil {
		return gosmo.ConnectionOptions{}, err
	}
	encrypt, err := encryptString(opts.Encrypt)
	if err != nil {
		return gosmo.ConnectionOptions{}, err
	}
	co := gosmo.ConnectionOptions{
		Server:                 opts.Server,
		Port:                   config.DialPort(opts.Port),
		Database:               opts.Database,
		Auth:                   auth,
		TrustServerCertificate: opts.TrustServerCertificate,
		Encrypt:                encrypt,
		HostNameInCertificate:  strings.TrimSpace(opts.HostNameInCertificate),
		ApplicationName:        role.ApplicationName(),
		ConnectTimeout:         connectTimeout,
		MaxOpenConns:           maxOpenConns,
		MaxIdleConns:           maxIdleConns,
	}
	switch opts.AuthMethod {
	case config.AuthEntraMSI:
		co.ClientID = opts.ClientID
	case config.AuthEntraServicePrincipal:
		co.User = cmp.Or(opts.ClientID, opts.User)
		co.Password = opts.Password
	case config.AuthEntraPassword:
		co.User, co.Password = opts.User, opts.Password
		co.ApplicationClientID = opts.ClientID
	case config.AuthEntraInteractive:
		co.User = opts.User // the login hint
		co.ApplicationClientID = opts.ClientID
	case config.AuthEntraDeviceCode:
		co.ApplicationClientID = opts.ClientID
	case config.AuthEntraDefault, config.AuthEntraAzCLI:
		// The credential chain / az login supplies the identity.
	default: // SQL Server, Windows
		co.User, co.Password = opts.User, opts.Password
	}
	if config.FieldsFor(opts.AuthMethod).Tenant {
		co.TenantID = opts.TenantID
	}
	if config.IsEntraMethod(opts.AuthMethod) {
		co.EntraCache = entraCache
		co.DeviceCodePrompt = promptDeviceCode
	}
	if err := missingCredential(opts.AuthMethod, co); err != nil {
		return gosmo.ConnectionOptions{}, err
	}

	extra, err := ParseExtraProperties(opts.ExtraProperties)
	if err != nil {
		return gosmo.ConnectionOptions{}, err
	}
	co.ExtraParams = extra
	return co, nil
}

// missingCredential refuses a missing required credential using the Connect
// dialog's field names; gosmo's own error would name "User", a field the dialog
// greys out for a service principal.
func missingCredential(m config.AuthMethod, co gosmo.ConnectionOptions) error {
	var field string
	switch m {
	case config.AuthEntraPassword:
		switch {
		case co.User == "":
			field = "a User (the account's user principal name)"
		case co.Password == "":
			field = "a Password"
		}
	case config.AuthEntraServicePrincipal:
		switch {
		case co.User == "":
			field = "a ClientID (the application's client ID)"
		case co.Password == "":
			field = "a Password (the client secret)"
		}
	}
	if field == "" {
		return nil
	}
	return fmt.Errorf("%s needs %s", config.AuthMethodName(m), field)
}

// ParseExtraProperties parses the Extra Properties text into driver parameters:
// "key=value" entries separated by ';', '&' or newlines, trimmed. Empty entries
// are skipped. Values are literal (no decoding or quoting), so can't contain a
// separator.
//
// An entry without '=' or with an empty key is an error. gosmo refuses keys
// owned by the dialog's fields (ConnectionOptions.ExtraParams).
func ParseExtraProperties(s string) (url.Values, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	out := url.Values{}
	for entry := range strings.FieldsFuncSeq(s, func(r rune) bool {
		return r == ';' || r == '&' || r == '\n' || r == '\r'
	}) {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		k, v, ok := strings.Cut(entry, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" {
			return nil, fmt.Errorf("extra property %q is not key=value", entry)
		}
		out.Add(k, strings.TrimSpace(v))
	}
	return out, nil
}

// Close disconnects. gosmo's Close cancels Server.Context() (every statement in
// flight) before closing the pool; it runs before closePeers so a peer dial in
// progress is cancelled rather than cached.
func (sc *ServerConn) Close() {
	// First, so a concurrent Peer lookup never hands out a peer mid-close.
	sc.closed.Store(true)
	if sc.Server != nil {
		sc.Server.Close()
	}
	sc.closePeers()
}

// CloneOpts is Opts for another connection to the same instance (a query
// window, the Activity Monitor, an Extended Events viewer). A named database
// is the one sc's pool logs in to now: gosmo moves the pool off its login
// database when that database stops accepting logins — a write through sc
// drops, detaches, renames, takes offline, restores WITH NORECOVERY or sets it
// SINGLE_USER, or a dial finds it refused for any other reason
// (gosmo.Server.InitialDatabase) — and a clone still naming it would be
// refused at login ("Cannot open database "X" requested by the login").
// An empty Database stays empty, as sc was given it.
func (sc *ServerConn) CloneOpts() config.Connection {
	opts := sc.Opts
	if opts.Database != "" && sc.Server != nil {
		opts.Database = cmp.Or(sc.Server.InitialDatabase(), opts.Database)
	}
	return opts
}

// IsOpen reports whether sc is non-nil and not yet closed. Safe from any
// goroutine.
func (sc *ServerConn) IsOpen() bool {
	return sc != nil && !sc.closed.Load()
}

// Label builds the Object Explorer root label: "host[\instance or ,port] (user,
// SQL Server version)". An instance beats a port; 1433 is never shown. A nil
// sc.Server leaves the version blank.
func (sc *ServerConn) Label() string {
	host, instance, port := gosmo.ParseServerAddress(sc.Opts.Server)
	if port == 0 {
		port = sc.Opts.Port
	}
	name := host
	switch {
	case instance != "":
		name += `\` + instance
	case port != 0 && port != 1433:
		name += fmt.Sprintf(",%d", port)
	}

	// Prefer SUSER_NAME() over Opts.User, which for Windows/Entra is often
	// empty or unresolved.
	var user string
	if sc.Server != nil && sc.Server.Info() != nil {
		user = sc.Server.Info().Login
	}
	if user == "" {
		user = sc.Opts.User
	}
	if user == "" {
		user = config.AuthMethodName(sc.Opts.AuthMethod)
	}

	var version string
	if sc.Server != nil && sc.Server.Info() != nil {
		version = sc.Server.Info().ProductVersion
	}

	return fmt.Sprintf("%s (%s, SQL Server %s)", name, user, version)
}

// encryptString renders the mode as the driver's "encrypt" parameter. ""
// (in-memory entry) dials as Optional, matching how config reads it from disk.
//
// Any other value gossms does not write (a hand-edited config.json: "true",
// "Optional", "disable") is refused, as toGosmoAuth refuses an unknown method,
// rather than handed to go-mssqldb, which reads its own synonyms for some and
// would dial a mode the Connect dialog never offered. Connect, the dialog
// preview and a peer dial all come through here.
func encryptString(m config.EncryptMode) (string, error) {
	if m == "" {
		return string(config.EncryptOptional), nil
	}
	if !slices.Contains(config.AllEncryptModes(), m) {
		return "", fmt.Errorf("unknown encryption mode %q in the saved connection; choose one in the Connect dialog", string(m))
	}
	return string(m), nil
}

// toGosmoAuth maps config.AuthMethod to gosmo.AuthMethod with an explicit
// switch; the enums aren't guaranteed to align. An unknown method (hand-edited
// config.json, or written by a newer gossms) is refused, not dialled as some
// other login mode: the Connect dialog opens it on its first method, so picking
// one there is the repair.
func toGosmoAuth(m config.AuthMethod) (gosmo.AuthMethod, error) {
	switch m {
	case config.AuthSQLServer:
		return gosmo.AuthSQLServer, nil
	case config.AuthWindows:
		return gosmo.AuthWindows, nil
	case config.AuthEntraDefault:
		return gosmo.AuthEntraDefault, nil
	case config.AuthEntraPassword:
		return gosmo.AuthEntraPassword, nil
	case config.AuthEntraMSI:
		return gosmo.AuthEntraMSI, nil
	case config.AuthEntraServicePrincipal:
		return gosmo.AuthEntraServicePrincipal, nil
	case config.AuthEntraInteractive:
		return gosmo.AuthEntraInteractive, nil
	case config.AuthEntraDeviceCode:
		return gosmo.AuthEntraDeviceCode, nil
	case config.AuthEntraAzCLI:
		return gosmo.AuthEntraAzCLI, nil
	default:
		return 0, fmt.Errorf("unknown authentication method %d in the saved connection; choose one in the Connect dialog", int(m))
	}
}

// BuildConnectionString renders the DSN Connect would dial for opts
// (Object Explorer role), via the same toGosmoOptions and gosmo builder, with
// passwords, secrets and tokens masked. Settings Connect would refuse
// return the same error, which the dialog preview shows.
func BuildConnectionString(opts config.Connection) (string, error) {
	co, err := toGosmoOptions(opts, RoleExplorer)
	if err != nil {
		return "", err
	}
	s, err := co.ConnectionString(true)
	return s, explainExtraProperty(err)
}

// extraPropertyError is gosmo's refusal of an Extra Properties entry, worded
// for the Connect dialog; unwraps to *gosmo.ExtraParamError.
type extraPropertyError struct {
	msg string
	err error
}

func (e *extraPropertyError) Error() string { return e.msg }
func (e *extraPropertyError) Unwrap() error { return e.err }

// explainExtraProperty rewords a *gosmo.ExtraParamError in dialog terms
// (gosmo's text names ConnectionOptions and ExtraParams); other errors pass
// through.
func explainExtraProperty(err error) error {
	pe, ok := errors.AsType[*gosmo.ExtraParamError](err)
	if !ok {
		return err
	}
	if pe.Reserved {
		return &extraPropertyError{
			msg: fmt.Sprintf("extra property %q is one of this dialog's own settings — set it in its field instead", pe.Key),
			err: err,
		}
	}
	return &extraPropertyError{msg: "extra properties: " + strings.TrimPrefix(err.Error(), "gosmo: "), err: err}
}

// certStoreHint is a suffix for a connect or sign-in cause that failed
// certificate validation while SSL_CERT_FILE or SSL_CERT_DIR is set; "" otherwise.
//
// From Go 1.27 either variable makes Windows and macOS load roots from disk
// instead of the platform store (GODEBUG x509sslcertoverrideplatform), so an
// enterprise CA present only in the system store stops validating. The variables
// are often set by unrelated installs (Python, corporate images). The hint is
// also true on Linux, so there is no GOOS branch.
//
// The text match backs up the type check: go-mssqldb's Mandatory-mode handshake
// wraps with %v (tds.go), losing the *x509.UnknownAuthorityError.
func certStoreHint(err error) string {
	if os.Getenv("SSL_CERT_FILE") == "" && os.Getenv("SSL_CERT_DIR") == "" {
		return ""
	}
	if _, ok := errors.AsType[x509.UnknownAuthorityError](err); !ok &&
		!strings.Contains(err.Error(), "certificate signed by unknown authority") {
		return ""
	}
	return " (SSL_CERT_FILE/SSL_CERT_DIR is set, so the system certificate store is not consulted)"
}

// trustHint is a suffix for a connect cause that failed certificate validation
// with Trust Server Certificate off; "" otherwise. Since Trust defaults off
// (docs/decisions.md § Connection settings), SQL Server's self-signed fallback
// cert fails every new connection to an instance without a real one, and the
// x509 text alone doesn't say which setting gets past it.
//
// Matched by text as well as type, for the reason certStoreHint gives.
func trustHint(opts config.Connection, err error) string {
	if opts.TrustServerCertificate {
		return ""
	}
	_, unknown := errors.AsType[x509.UnknownAuthorityError](err)
	_, host := errors.AsType[x509.HostnameError](err)
	_, invalid := errors.AsType[x509.CertificateInvalidError](err)
	if !unknown && !host && !invalid && !strings.Contains(err.Error(), "x509: ") {
		return ""
	}
	return " (to connect without validating the certificate, tick Trust Server Certificate)"
}
