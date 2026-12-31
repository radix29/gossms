package tui

import (
	"context"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azdatalake/filesystem"
	dbconn "github.com/radix29/gossms/internal/db"
)

// onelake_files.go adds, first under a Fabric DW database's External Data
// Sources, a "Files" node standing for its Lakehouse's own OneLake Files
// folder — no CREATE EXTERNAL DATA SOURCE names it. The node is always there
// (the tree asks no network); selecting it looks the folder up. A Lakehouse's
// SQL analytics endpoint lists and drills into it like a storage data source,
// and Query reads a file with OPENROWSET(BULK '/Files/…'), the Lakehouse's
// implicit root. A Warehouse has no such folder and refuses that prefix (Msg
// 46548): its Files shows a status line saying so. Where the workspace lookup
// fails (oneLakeNoWorkspace) there is no Files node. Checked on Fabric daily
// and msit, 2026-12-30.
//
// The path is by names, which OneLake wants for both workspace and item or for
// neither (FriendlyNameSupportDisabled): the workspace's comes from the Fabric
// REST API, the item's is the database's. Whether .Lakehouse/Files exists is
// the one way to tell a SQL analytics endpoint from a Warehouse (item names are
// unique in a workspace; a Warehouse's is ArtifactNotFound).
//
// Fabric's own SystemDefinedOneLakeShortcut data source is hidden
// (hiddenDataSource): Fabric creates it, not the user.

// oneLakeFilesLabel is the node's label and Name; the MC themes draw it
// "/Files", as every folder.
const oneLakeFilesLabel = "Files"

// hiddenDataSource reports Fabric DW's own data source, left out of Object
// Explorer.
func hiddenDataSource(sc *dbconn.ServerConn, name string) bool {
	return strings.EqualFold(name, "SystemDefinedOneLakeShortcut") && sc.IsFabricDW()
}

// oneLakeResolveTimeout bounds the lookup.
var oneLakeResolveTimeout = 10 * time.Second

// oneLakeKey is a database by its SQL host, not its connection: a key holding
// the *ServerConn kept every closed connection (and its secrets) alive.
type oneLakeKey struct{ host, db string }

// oneLakeRoots caches each database's lookup per SQL host: its Files root, or
// oneLakeNone when it has none (a Warehouse). Any other failure is asked again
// next time, but for a lookup that timed out (a firewalled API): that one is
// remembered until oneLakeMissTTL passes, as it would hold every selection
// oneLakeResolveTimeout. A root that no longer lists (a renamed workspace) is
// forgotten (forgetOneLakeRoot).
var oneLakeRoots sync.Map // oneLakeKey → string, oneLakeNone or oneLakeMiss

// oneLakeNone is a database OneLake has no Lakehouse Files folder for.
type oneLakeNone struct{}

// oneLakeMiss is a timed-out lookup, not asked again before the time it holds.
type oneLakeMiss time.Time

const oneLakeMissTTL = 5 * time.Minute

// oneLakeWorkspaces caches each SQL host's workspace (the host names it): the
// Fabric REST call is made once, at connect (warmOneLakeWorkspace), not per
// database. A lookup that failed is remembered too (oneLakeNoWorkspace).
var oneLakeWorkspaces sync.Map // host → oneLakeWorkspace or oneLakeNoWorkspace

type oneLakeWorkspace struct{ name, dfs string }

// oneLakeNoWorkspace is a host whose workspace lookup failed — an API host
// that does not answer (prod's api.fabric.microsoft.com is documented but
// untried), a refused token: its Files node is left out, and selecting one
// already shown says N/A, until the next connect asks again
// (warmOneLakeWorkspace).
type oneLakeNoWorkspace struct{ err error }

// errNoWorkspace wraps every failed workspace lookup.
var errNoWorkspace = errors.New("N/A")

// oneLakeFilesHidden reports a host whose workspace lookup failed.
func oneLakeFilesHidden(sc *dbconn.ServerConn) bool {
	v, _ := oneLakeWorkspaces.Load(sqlHost(sc.Opts.Server))
	_, failed := v.(oneLakeNoWorkspace)
	return failed
}

// forgetOneLakeRoot drops dbName's cached root if it is still root, a folder
// that is gone, and its host's workspace, whose name may be what changed.
func forgetOneLakeRoot(sc *dbconn.ServerConn, dbName, root string) {
	host := sqlHost(sc.Opts.Server)
	if oneLakeRoots.CompareAndDelete(oneLakeKey{host, dbName}, root) {
		oneLakeWorkspaces.Delete(host)
	}
}

// oneLakeCredential is the identity the lookup uses (the listing asks
// sc.StorageCredential itself); tests replace it.
var oneLakeCredential = func(ctx context.Context, sc *dbconn.ServerConn) (azcore.TokenCredential, error) {
	return sc.StorageCredential(ctx)
}

// fabricAPIClient sends the Fabric REST call; tests point it at a local server.
var fabricAPIClient = http.DefaultClient

// oneLakeFilesNode is the OneLake Files node for database dbName on Fabric
// DW, or nil elsewhere or when the host's workspace lookup failed.
func oneLakeFilesNode(l loaderCtx, dbName string) *explorerNode {
	if !l.sc.IsFabricDW() || dbName == "" || oneLakeFilesHidden(l.sc) {
		return nil
	}
	n := l.node(oneLakeFilesLabel, NodeOneLakeFiles, "", oneLakeFilesLabel, dbName)
	n.data.LocalFolder = true
	return n
}

var (
	// errNoOneLake: the database has no Lakehouse Files folder (a Warehouse).
	errNoOneLake = errors.New("only a Lakehouse's SQL analytics endpoint has a OneLake Files folder; this database is not one")
	// errNoOneLakeIdentity: the connection signs in with no Entra identity.
	errNoOneLakeIdentity = errors.New("OneLake needs a Microsoft Entra sign-in; this connection has none")
	// errOneLakeTimedOut: a lookup timed out a moment ago (oneLakeMiss).
	errOneLakeTimedOut = errors.New("the Fabric lookup timed out; it is asked again in a few minutes")
)

// oneLakeFilesRoot is the https URL of dbName's OneLake Files folder, or why
// there is none.
func oneLakeFilesRoot(ctx context.Context, sc *dbconn.ServerConn, dbName string) (string, error) {
	if !sc.IsFabricDW() || dbName == "" {
		return "", errNoOneLake
	}
	// The identity first: a connection without one must not see the root
	// another connection to the host found.
	cred, err := oneLakeCredential(ctx, sc)
	if err != nil {
		return "", err
	}
	if cred == nil {
		return "", errNoOneLakeIdentity
	}
	k := oneLakeKey{sqlHost(sc.Opts.Server), dbName}
	switch v, _ := oneLakeRoots.Load(k); v := v.(type) {
	case string:
		return v, nil
	case oneLakeNone:
		return "", errNoOneLake
	case oneLakeMiss:
		if time.Now().Before(time.Time(v)) {
			return "", errOneLakeTimedOut
		}
	}
	lctx, cancel := context.WithTimeout(ctx, oneLakeResolveTimeout)
	defer cancel()
	root, err := resolveOneLakeFiles(lctx, sc, cred, dbName)
	switch {
	case err == nil:
		oneLakeRoots.Store(k, root)
	case errors.Is(err, errNoOneLake):
		oneLakeRoots.Store(k, oneLakeNone{})
	case errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil:
		oneLakeRoots.Store(k, oneLakeMiss(time.Now().Add(oneLakeMissTTL)))
	}
	return root, err
}

// warmOneLakeWorkspace looks sc's workspace up ahead of the first expand,
// asking again where an earlier lookup failed.
func warmOneLakeWorkspace(ctx context.Context, sc *dbconn.ServerConn) {
	if cred, err := oneLakeCredential(ctx, sc); err == nil && cred != nil {
		host := sqlHost(sc.Opts.Server)
		if v, _ := oneLakeWorkspaces.Load(host); v != nil {
			if _, failed := v.(oneLakeNoWorkspace); failed {
				oneLakeWorkspaces.CompareAndDelete(host, v)
			}
		}
		ctx, cancel := context.WithTimeout(ctx, oneLakeResolveTimeout)
		defer cancel()
		fabricWorkspaceOf(ctx, cred, host)
	}
}

// fabricWorkspaceOf is host's workspace, cached (oneLakeWorkspaces); any
// failure is errNoWorkspace.
func fabricWorkspaceOf(ctx context.Context, cred azcore.TokenCredential, host string) (oneLakeWorkspace, error) {
	switch v, _ := oneLakeWorkspaces.Load(host); v := v.(type) {
	case oneLakeWorkspace:
		return v, nil
	case oneLakeNoWorkspace:
		return oneLakeWorkspace{}, v.err
	}
	ws, ok := fabricWorkspaceID(host)
	api, ok2 := fabricAPIHost(host)
	var name, dfs string
	err := errors.New("the host names no Fabric workspace")
	if ok && ok2 {
		name, dfs, err = fabricWorkspace(ctx, cred, api, ws)
	}
	if err != nil {
		err = fmt.Errorf("%w: the Fabric workspace lookup failed: %v", errNoWorkspace, err)
		// A selection left (canceled) says nothing of the API.
		if !errors.Is(ctx.Err(), context.Canceled) {
			oneLakeWorkspaces.Store(host, oneLakeNoWorkspace{err})
		}
		return oneLakeWorkspace{}, err
	}
	w := oneLakeWorkspace{name, dfs}
	oneLakeWorkspaces.Store(host, w)
	return w, nil
}

func resolveOneLakeFiles(ctx context.Context, sc *dbconn.ServerConn, cred azcore.TokenCredential, dbName string) (string, error) {
	w, err := fabricWorkspaceOf(ctx, cred, sqlHost(sc.Opts.Server))
	if err != nil {
		return "", err
	}
	name, dfs := w.name, w.dfs
	// Only .Lakehouse is asked: item names are unique in a workspace, so a
	// Lakehouse of the database's name is this SQL analytics endpoint's, and
	// none (a 404) means a Warehouse, whose '/Files' query fails (Msg 46548).
	dir := dbName + ".Lakehouse/Files"
	err = oneLakeFolderExists(ctx, cred, dfs+"/"+url.PathEscape(name), dir)
	if re, ok := errors.AsType[*azcore.ResponseError](err); ok && re.StatusCode == http.StatusNotFound {
		return "", errNoOneLake
	}
	if err != nil {
		return "", err
	}
	return dfs + "/" + name + "/" + dir, nil
}

// sqlHost is the host name in a Connect dialog server string
// (tcp:host,port or host\instance).
func sqlHost(server string) string {
	s := strings.TrimSpace(server)
	if len(s) > 4 && strings.EqualFold(s[:4], "tcp:") {
		s = s[4:]
	}
	s, _, _ = strings.Cut(s, ",")
	s, _, _ = strings.Cut(s, `\`)
	return strings.ToLower(strings.TrimSpace(s))
}

// fabricWorkspaceID is the workspace GUID a Fabric SQL host names: its first
// label is <tenant>-<workspace>, each a GUID's bytes (.NET order) in 26
// unpadded base32 letters — the GUID @@SERVERNAME returns there.
func fabricWorkspaceID(host string) (string, bool) {
	label, _, _ := strings.Cut(host, ".")
	_, ws, ok := strings.Cut(label, "-")
	if !ok || len(ws) != 26 {
		return "", false
	}
	b, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(ws))
	if err != nil || len(b) != 16 {
		return "", false
	}
	return fmt.Sprintf("%08x-%04x-%04x-%x-%x", binary.LittleEndian.Uint32(b[0:4]),
		binary.LittleEndian.Uint16(b[4:6]), binary.LittleEndian.Uint16(b[6:8]), b[8:10], b[10:16]), true
}

// fabricAPIHost is the Fabric REST API host for a Fabric SQL host:
// api.fabric.microsoft.com for <id>.datawarehouse.fabric.microsoft.com, and
// <env>api for an <env>-datawarehouse one (dailyapi for daily, msitapi for
// msit; both verified — prod's is the documented host, untried).
func fabricAPIHost(host string) (string, bool) {
	_, rest, _ := strings.Cut(host, ".")
	const suffix = "datawarehouse.fabric.microsoft.com"
	env, ok := strings.CutSuffix(rest, suffix)
	if !ok {
		return "", false
	}
	if env == "" {
		return "api.fabric.microsoft.com", true
	}
	env, ok = strings.CutSuffix(env, "-")
	if !ok || env == "" || strings.Trim(env, "abcdefghijklmnopqrstuvwxyz0123456789") != "" {
		return "", false
	}
	return env + "api.fabric.microsoft.com", true
}

// fabricWorkspace reads workspace ws's name and OneLake DFS endpoint (https URL,
// no trailing slash) from the Fabric REST API at host api.
func fabricWorkspace(ctx context.Context, cred azcore.TokenCredential, api, ws string) (name, dfs string, err error) {
	var w struct {
		DisplayName      string
		OneLakeEndpoints struct{ DfsEndpoint string }
	}
	if err := fabricGet(ctx, cred, "https://"+api+"/v1/workspaces/"+ws, &w); err != nil {
		return "", "", err
	}
	h, ok := strings.CutPrefix(strings.ToLower(strings.TrimSuffix(w.OneLakeEndpoints.DfsEndpoint, "/")), "https://")
	// The listing sends the user's storage token to this host.
	if w.DisplayName == "" || strings.Contains(w.DisplayName, "/") || !ok || !isAzureDFSHost(h) {
		return "", "", errNoOneLake
	}
	return w.DisplayName, "https://" + h, nil
}

// fabricGet reads the Fabric REST API's JSON answer at u into v.
func fabricGet(ctx context.Context, cred azcore.TokenCredential, u string, v any) error {
	tk, err := cred.GetToken(ctx, policy.TokenRequestOptions{Scopes: []string{"https://api.fabric.microsoft.com/.default"}})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tk.Token)
	resp, err := fabricAPIClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fabric API: %s", resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(v)
}

// fabricLakehouse is a Lakehouse of the connection's workspace: Root is its
// OneLake https URL by GUIDs, the parent of /Files — the LOCATION of an
// external data source whose OPENROWSET reads BULK '/Files/…'.
type fabricLakehouse struct{ Name, Root string }

// fabricLakehouses lists workspace ws's Lakehouses, by name, from the Fabric
// REST API at host api. Every page is asked of api by its continuationToken,
// never at the continuationUri (the token would go to its host), and no Root
// off OneLake is offered.
func fabricLakehouses(ctx context.Context, cred azcore.TokenCredential, api, ws string) ([]fabricLakehouse, error) {
	var out []fabricLakehouse
	list := "https://" + api + "/v1/workspaces/" + ws + "/lakehouses"
	next := list
	for page := 0; next != "" && page < 100; page++ {
		var p struct {
			Value []struct {
				DisplayName string
				Properties  struct{ OneLakeFilesPath string }
			}
			ContinuationToken string
		}
		if err := fabricGet(ctx, cred, next, &p); err != nil {
			return nil, err
		}
		for _, lh := range p.Value {
			root, ok := strings.CutSuffix(strings.TrimSuffix(lh.Properties.OneLakeFilesPath, "/"), "/Files")
			if u, err := url.Parse(root); ok && err == nil && u.Scheme == "https" && isAzureDFSHost(strings.ToLower(u.Host)) {
				out = append(out, fabricLakehouse{lh.DisplayName, root})
			}
		}
		next = ""
		if p.ContinuationToken != "" {
			next = list + "?continuationToken=" + url.QueryEscape(p.ContinuationToken)
		}
	}
	slices.SortFunc(out, func(a, b fabricLakehouse) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}

// connLakehouses lists the Lakehouses of sc's workspace, as sc's Entra user.
func connLakehouses(ctx context.Context, sc *dbconn.ServerConn) ([]fabricLakehouse, error) {
	cred, err := oneLakeCredential(ctx, sc)
	if err != nil {
		return nil, err
	}
	if cred == nil {
		return nil, errNoOneLakeIdentity
	}
	host := sqlHost(sc.Opts.Server)
	ws, ok := fabricWorkspaceID(host)
	api, ok2 := fabricAPIHost(host)
	if !ok || !ok2 {
		return nil, errors.New("the host names no Fabric workspace")
	}
	return fabricLakehouses(ctx, cred, api, ws)
}

// oneLakeFolderExists lists at most one entry of dir in the file system at
// fsURL: nil when it exists, a 404 ResponseError when it does not.
func oneLakeFolderExists(ctx context.Context, cred azcore.TokenCredential, fsURL, dir string) error {
	c, err := filesystem.NewClient(fsURL, cred, storageClientOptions)
	if err != nil {
		return err
	}
	one := int32(1)
	_, err = c.NewListPathsPager(false, &filesystem.ListPathsOptions{Prefix: &dir, MaxResults: &one}).NextPage(ctx)
	return err
}

// oneLakeBulkPath is what OPENROWSET(BULK) reads file rel, relative to the
// Files folder root, as: the SQL analytics endpoint's implicit Lakehouse root.
func oneLakeBulkPath(rel string) string {
	return "/Files/" + rel
}
