package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azdatalake/filesystem"
	dbconn "github.com/radix29/gossms/internal/db"
)

// The Fabric daily endpoint the lookup was verified on: its workspace is
// 8a04b8d0-c963-40af-8f01-ad6604f2e3de (@@SERVERNAME there).
const dailyFabricServer = "tcp:X6EPS4XRQ2XUDENLFV6NAEO3I4-2c4ajctdzgxubdybvvtaj4xd3y.daily-datawarehouse.fabric.microsoft.com,1433"

func TestFabricHostNamesItsWorkspaceAndAPI(t *testing.T) {
	host := sqlHost(dailyFabricServer)
	if ws, ok := fabricWorkspaceID(host); !ok || ws != "8a04b8d0-c963-40af-8f01-ad6604f2e3de" {
		t.Errorf("workspace %q, %v", ws, ok)
	}
	if _, ok := fabricWorkspaceID("sql.example.com"); ok {
		t.Error("a non-Fabric host named a workspace")
	}
	for host, want := range map[string]string{
		"a-b.datawarehouse.fabric.microsoft.com":       "api.fabric.microsoft.com",
		"a-b.daily-datawarehouse.fabric.microsoft.com": "dailyapi.fabric.microsoft.com",
		"a-b.msit-datawarehouse.fabric.microsoft.com":  "msitapi.fabric.microsoft.com",
		"a-b.datawarehouse.pbidedicated.windows.net":   "",
		"a-b.x.y-datawarehouse.fabric.microsoft.com":   "",
		"a-b.-datawarehouse.fabric.microsoft.com":      "",
	} {
		if got, _ := fabricAPIHost(host); got != want {
			t.Errorf("%s: API host %q, want %q", host, got, want)
		}
	}
}

// redirect sends every request, whatever its host, to srv.
type redirect struct{ srv *httptest.Server }

func (r redirect) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Host = strings.TrimPrefix(r.srv.URL, "https://")
	return r.srv.Client().Transport.RoundTrip(req)
}

// hangs is the apiStatus of a Fabric API that never answers.
const hangs = -1

// fakeOneLakeWS is the workspace fakeOneLake serves.
var fakeOneLakeWS = "ws1"

// fakeOneLake serves the Fabric API's workspace fakeOneLakeWS and a OneLake
// holding items, recording each request's path and directory.
func fakeOneLake(t *testing.T, apiStatus int, items ...string) func() []string {
	t.Helper()
	oneLakeRoots.Clear()
	oneLakeWorkspaces.Clear()
	t.Cleanup(func() { oneLakeRoots.Clear(); oneLakeWorkspaces.Clear() })
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dir := r.URL.Query().Get("directory")
		mu.Lock()
		asked = append(asked, r.URL.Path+"?"+dir)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if apiStatus == hangs {
			<-r.Context().Done()
			return
		}
		if strings.HasPrefix(r.URL.Path, "/v1/workspaces/") {
			if r.URL.Path != "/v1/workspaces/8a04b8d0-c963-40af-8f01-ad6604f2e3de" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if apiStatus != http.StatusOK {
				w.WriteHeader(apiStatus)
				return
			}
			w.Write([]byte(`{"id":"8a04b8d0-c963-40af-8f01-ad6604f2e3de","displayName":` + strconv.Quote(fakeOneLakeWS) + `,` +
				`"oneLakeEndpoints":{"dfsEndpoint":"https://daily-onelake.dfs.fabric.microsoft.com/"}}`))
			return
		}
		item, _, _ := strings.Cut(dir, "/")
		if r.URL.Path != "/"+fakeOneLakeWS || !slices.Contains(items, item) {
			w.Header().Set("x-ms-error-code", "ArtifactNotFound")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(`{"paths":[{"name":"` + dir + `/a.parquet","contentLength":"1"}]}`))
	}))
	t.Cleanup(srv.Close)
	fabricAPIClient = &http.Client{Transport: redirect{srv}}
	storageClientOptions = &filesystem.ClientOptions{ClientOptions: azcore.ClientOptions{Transport: toServer{srv}}}
	oneLakeCredential = func(context.Context, *dbconn.ServerConn) (azcore.TokenCredential, error) { return staticCred{}, nil }
	t.Cleanup(func() {
		fabricAPIClient, storageClientOptions = http.DefaultClient, nil
		oneLakeCredential = func(ctx context.Context, sc *dbconn.ServerConn) (azcore.TokenCredential, error) {
			return sc.StorageCredential(ctx)
		}
	})
	return func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(asked) }
}

// Fabric DW's External Data Sources always start with Files, asking no
// network: whether it is a SQL analytics endpoint's is found when it is
// selected. Elsewhere there is none.
func TestFabricDWAlwaysHasAFilesNode(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		t.Run(fmt.Sprintf("fabric=%v", fabric), func(t *testing.T) {
			asked := fakeOneLake(t, http.StatusOK, "appdb.Lakehouse")
			sc, _ := newGConnFabric(t, fabric, treeFamilyDatabaseRow(), dataSourceRow("https://acct.dfs.core.windows.net/c", ""))
			sc.Opts.Server = dailyFabricServer
			got := loadFamily(t, sc, NodeExternalDataSources)
			var types []NodeType
			for _, n := range got {
				types = append(types, n.data.Type)
			}
			want := []NodeType{NodeExternalDataSource}
			if fabric {
				want = []NodeType{NodeOneLakeFiles, NodeExternalDataSource}
				if got[0].label != oneLakeFilesLabel || !got[0].data.LocalFolder {
					t.Errorf("Files node %+v", got[0])
				}
			}
			if !slices.Equal(types, want) {
				t.Errorf("children %v, want %v", types, want)
			}
			if len(asked()) != 0 {
				t.Errorf("listing the folder asked %q", asked())
			}
		})
	}
}

// Selecting a Warehouse's Files says it has none, and the answer is remembered.
func TestOneLakeFilesOfAWarehouseSayWhy(t *testing.T) {
	asked := fakeOneLake(t, http.StatusOK, "appdb.Warehouse")
	sc, _ := newGConnFabric(t, true)
	sc.Opts.Server = dailyFabricServer
	node := &explorerNode{data: nodeData{Type: NodeOneLakeFiles, DBName: "appdb", Name: oneLakeFilesLabel, LocalFolder: true, conn: sc}}
	for range 2 {
		r, ok := externalDataSourceListing(context.Background(), sc, node, "")
		if !ok || !slices.Equal(r.cols, propertyValueColumns) || len(r.rows) != 1 || r.rows[0][0] != "Status" ||
			r.rows[0][1] != "Files are not accessible: "+errNoOneLake.Error() || !r.uncacheable {
			t.Fatalf("listing %+v", r)
		}
	}
	if len(asked()) != 2 { // the workspace, then OneLake once
		t.Errorf("asked %q", asked())
	}
}

// A failed workspace lookup (an API host that does not answer, a refused
// token, a host naming none) leaves Files out of the tree and the folder's
// Details; one already shown says N/A. The next connect asks again.
func TestFabricAPIFailureHidesFiles(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		server string
		why    string
	}{
		{"API refuses", http.StatusForbidden, dailyFabricServer, "403"},
		{"no such API", http.StatusNotFound, "tcp:X6EPS4XRQ2XUDENLFV6NAEO3I4-aaaaaaaaaaaaaaaaaaaaaaaaaa.daily-datawarehouse.fabric.microsoft.com", "404"},
		{"API hangs", hangs, dailyFabricServer, "deadline"},
		{"not a Fabric host", http.StatusOK, "warehouse.example.com", "names no Fabric workspace"},
	} {
		t.Run(c.name, func(t *testing.T) {
			asked := fakeOneLake(t, c.status, "appdb.Lakehouse")
			oneLakeResolveTimeout = 50 * time.Millisecond
			t.Cleanup(func() { oneLakeResolveTimeout = 10 * time.Second })
			sc, _ := newGConnFabric(t, true, treeFamilyDatabaseRow(), dataSourceRow("https://acct.dfs.core.windows.net/c", ""))
			sc.Opts.Server = c.server
			warmOneLakeWorkspace(context.Background(), sc)

			for _, n := range loadFamily(t, sc, NodeExternalDataSources) {
				if n.data.Type == NodeOneLakeFiles {
					t.Error("Files in the tree")
				}
			}
			var objs []nodeData
			_, rows, _ := externalFolderDetail(context.Background(), sc,
				&explorerNode{data: nodeData{Type: NodeExternalDataSources, DBName: "appdb", conn: sc}}, &objs)
			if len(objs) == 0 || objs[0].Type == NodeOneLakeFiles {
				t.Errorf("Details %q", rows)
			}
			node := &explorerNode{data: nodeData{Type: NodeOneLakeFiles, DBName: "appdb", Name: oneLakeFilesLabel, LocalFolder: true, conn: sc}}
			r, ok := externalDataSourceListing(context.Background(), sc, node, "")
			if !ok || len(r.rows) != 1 || r.rows[0][0] != "Status" || !strings.HasPrefix(r.rows[0][1], "N/A: ") ||
				!strings.Contains(r.rows[0][1], c.why) || !r.uncacheable {
				t.Fatalf("listing %+v", r)
			}
			first := len(asked())
			if first > 1 {
				t.Errorf("asked %q", asked())
			}
			warmOneLakeWorkspace(context.Background(), sc)
			if len(asked()) != 2*first {
				t.Errorf("reconnecting did not ask again: %q", asked())
			}
		})
	}
}

// A Lakehouse's Files folder lists like a storage data source, and Query reads
// a file by the SQL analytics endpoint's implicit root, with no data source.
func TestOneLakeFilesListsAndQueriesByImplicitRoot(t *testing.T) {
	asked := fakeOneLake(t, http.StatusOK, propTypeDB+".Lakehouse")
	sc, _ := newGConnFabric(t, true, propTypeDBRow())
	sc.Opts.Server = dailyFabricServer
	a := newTestApp()
	addTestConnOf(a, sc)
	root := a.explorer.Selected()
	root.Expanded = true
	node := &explorerNode{label: "Files", data: nodeData{Type: NodeOneLakeFiles, DBName: propTypeDB, Name: "Files", LocalFolder: true, conn: sc}}
	a.explorer.SetChildren(root, []*explorerNode{node})
	db := a.newDetailBrowser()
	db.SetBounds(0, 0, 80, 20)
	a.detailBrowser = db

	db.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool {
		return db.run.Idle() && len(db.base.rows) == 1 && db.grid.Row(0)[0] == "a.parquet"
	}, "the Files folder's listing")
	want := []string{"/v1/workspaces/8a04b8d0-c963-40af-8f01-ad6604f2e3de?",
		"/ws1?" + propTypeDB + ".Lakehouse/Files", "/ws1?" + propTypeDB + ".Lakehouse/Files"}
	if !slices.Equal(asked(), want) {
		t.Errorf("asked %q, want %q", asked(), want)
	}
	db.grid.SetSelectedRow(0)
	items := a.detailMenuItems(db)
	if len(items) != 1 {
		t.Fatalf("a file offers %v, want Query", items)
	}
	items[0].Action()
	if qp := a.activeQueryPanel(); qp == nil || !strings.Contains(qp.editor.Text(), "OPENROWSET(BULK N'/Files/a.parquet') AS r") {
		t.Errorf("Query opened %v", qp)
	}
}

// A workspace name with URL characters is asked for whole, not cut at '?'
// (another workspace's files), and its root keeps the name as written.
func TestOneLakeWorkspaceNameIsEscapedInTheRequest(t *testing.T) {
	fakeOneLakeWS = "a?b #1"
	t.Cleanup(func() { fakeOneLakeWS = "ws1" })
	fakeOneLake(t, http.StatusOK, "appdb.Lakehouse")
	sc, _ := newGConnFabric(t, true)
	sc.Opts.Server = dailyFabricServer
	root, err := oneLakeFilesRoot(context.Background(), sc, "appdb")
	if root != "https://daily-onelake.dfs.fabric.microsoft.com/a?b #1/appdb.Lakehouse/Files" {
		t.Fatalf("root %q, %v", root, err)
	}
	rows, err := storageListing(context.Background(), sc, root)
	if err != nil || len(rows) != 1 || rows[0][0] != "a.parquet" {
		t.Errorf("listing %v, %v", rows, err)
	}
}

// A renamed workspace: the cached root 404s, and the listing looks it up again
// and lists the new folder.
func TestOneLakeRenamedWorkspaceListsTheNewFolder(t *testing.T) {
	asked := fakeOneLake(t, http.StatusOK, "appdb.Lakehouse")
	sc, _ := newGConnFabric(t, true, propTypeDBRow())
	sc.Opts.Server = dailyFabricServer
	oneLakeFilesRoot(context.Background(), sc, "appdb")
	fakeOneLakeWS = "ws2"
	t.Cleanup(func() { fakeOneLakeWS = "ws1" })
	node := &explorerNode{data: nodeData{Type: NodeOneLakeFiles, DBName: "appdb", Name: "Files", LocalFolder: true, conn: sc}}
	r, ok := externalDataSourceListing(context.Background(), sc, node, "")
	const now = "https://daily-onelake.dfs.fabric.microsoft.com/ws2/appdb.Lakehouse/Files"
	if !ok || r.extRoot != now || len(r.rows) != 1 || r.rows[0][0] != "a.parquet" {
		t.Fatalf("listing %+v, asked %q", r, asked())
	}
	if got, _ := oneLakeFilesRoot(context.Background(), sc, "appdb"); got != now {
		t.Error("the new root was not remembered")
	}
}

// A connection with no Entra identity finds no folder, though another
// connection to the host found it.
func TestOneLakeRootNeedsTheConnectionsOwnIdentity(t *testing.T) {
	fakeOneLake(t, http.StatusOK, "appdb.Lakehouse")
	sc, _ := newGConnFabric(t, true)
	sc.Opts.Server = dailyFabricServer
	if root, _ := oneLakeFilesRoot(context.Background(), sc, "appdb"); root == "" {
		t.Fatal("no root")
	}
	oneLakeCredential = func(context.Context, *dbconn.ServerConn) (azcore.TokenCredential, error) { return nil, nil }
	other, _ := newGConnFabric(t, true)
	other.Opts.Server = dailyFabricServer
	if root, err := oneLakeFilesRoot(context.Background(), other, "appdb"); root != "" || !errors.Is(err, errNoOneLakeIdentity) {
		t.Errorf("a connection without an identity got %q, %v", root, err)
	}
}

// A OneLake lookup that timed out is not asked again on the next selection.
func TestOneLakeLookupThatTimedOutIsRemembered(t *testing.T) {
	asked := fakeOneLake(t, hangs)
	oneLakeResolveTimeout = 50 * time.Millisecond
	t.Cleanup(func() { oneLakeResolveTimeout = 10 * time.Second })
	sc, _ := newGConnFabric(t, true)
	sc.Opts.Server = dailyFabricServer
	oneLakeWorkspaces.Store(sqlHost(sc.Opts.Server), oneLakeWorkspace{"ws1", "https://daily-onelake.dfs.fabric.microsoft.com"})
	for range 2 {
		if root, _ := oneLakeFilesRoot(context.Background(), sc, "appdb"); root != "" {
			t.Fatalf("root %q", root)
		}
	}
	if n := len(asked()); n != 1 {
		t.Errorf("asked %q", asked())
	}
	if _, err := oneLakeFilesRoot(context.Background(), sc, "appdb"); !errors.Is(err, errOneLakeTimedOut) {
		t.Errorf("err %v", err)
	}
}

// A failed listing names the root it listed.
func TestOneLakeFailedListingNamesTheRootListed(t *testing.T) {
	fakeOneLake(t, http.StatusInternalServerError)
	sc, _ := newGConnFabric(t, true)
	sc.Opts.Server = dailyFabricServer
	const now = "https://daily-onelake.dfs.fabric.microsoft.com/ws1/appdb.Lakehouse/Files"
	oneLakeRoots.Store(oneLakeKey{sqlHost(sc.Opts.Server), "appdb"}, now)
	node := &explorerNode{data: nodeData{Type: NodeOneLakeFiles, DBName: "appdb", Name: "Files", LocalFolder: true, conn: sc}}
	r, _ := externalDataSourceListing(context.Background(), sc, node, "")
	if len(r.rows) != 2 || r.rows[1][1] != now {
		t.Errorf("rows %q", r.rows)
	}
}

// Fabric DW's own SystemDefinedOneLakeShortcut is hidden in the tree and the
// folder's Details, which start with Files; elsewhere a source of that name is
// the user's and shows.
func TestFabricHidesItsOwnDataSource(t *testing.T) {
	sources := fakeResponse{match: "FROM   sys.external_data_sources s", cols: 10, rows: [][]driver.Value{
		{"src", int64(65536), "https://acct.dfs.core.windows.net/c", "BLOB_STORAGE", "", "", "", "", "", ""},
		{"SystemDefinedOneLakeShortcut", int64(65537), "https://acct.dfs.core.windows.net/d", "BLOB_STORAGE", "", "", "", "", "", ""},
	}}
	for _, fabric := range []bool{false, true} {
		t.Run(fmt.Sprintf("fabric=%v", fabric), func(t *testing.T) {
			fakeOneLake(t, http.StatusForbidden)
			sc, _ := newGConnFabric(t, fabric, treeFamilyDatabaseRow(), sources)
			want := []string{"src", "SystemDefinedOneLakeShortcut"}
			if fabric {
				want = []string{oneLakeFilesLabel, "src"}
			}
			var tree []string
			for _, n := range loadFamily(t, sc, NodeExternalDataSources) {
				tree = append(tree, n.label)
			}
			var objs []nodeData
			_, rows, err := externalFolderDetail(context.Background(), sc,
				&explorerNode{data: nodeData{Type: NodeExternalDataSources, DBName: "appdb", conn: sc}}, &objs)
			var details []string
			for _, r := range rows {
				details = append(details, r[0])
			}
			if !slices.Equal(tree, want) || err != nil || !slices.Equal(details, want) {
				t.Errorf("tree %q, Details %q (%v), want %q", tree, details, err, want)
			}
			if fabric && (objs[0].Type != NodeOneLakeFiles || !objs[0].LocalFolder) {
				t.Errorf("Files row object %+v", objs[0])
			}
		})
	}
}

// The workspace is asked once per host, ahead of any selection (at connect):
// each database's lookup then only probes OneLake.
func TestOneLakeWorkspaceIsAskedOncePerHost(t *testing.T) {
	asked := fakeOneLake(t, http.StatusOK, "appdb.Lakehouse")
	sc, _ := newGConnFabric(t, true)
	sc.Opts.Server = dailyFabricServer
	warmOneLakeWorkspace(context.Background(), sc)
	oneLakeFilesRoot(context.Background(), sc, "appdb")
	oneLakeFilesRoot(context.Background(), sc, "other")
	want := []string{"/v1/workspaces/8a04b8d0-c963-40af-8f01-ad6604f2e3de?",
		"/ws1?appdb.Lakehouse/Files", "/ws1?other.Lakehouse/Files"}
	if !slices.Equal(asked(), want) {
		t.Errorf("asked %q, want %q", asked(), want)
	}
}
