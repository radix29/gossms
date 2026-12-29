package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azdatalake/filesystem"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azdatalake/service"
	gosmo "github.com/radix29/gosmo"
)

func TestStorageRootMapsLocations(t *testing.T) {
	for _, c := range []struct{ typ, location, credential, want string }{
		{"NONE", "abfss://samples@Acct.dfs.core.windows.net/tpch1tb/", "", "https://acct.dfs.core.windows.net/samples/tpch1tb"},
		{"NONE", "abfss://c@acct.dfs.core.windows.net/my%20dir/", "", "https://acct.dfs.core.windows.net/c/my%20dir"},
		{"NONE", "https://acct.dfs.core.windows.net/fs?sv=1&sig=x", "", "https://acct.dfs.core.windows.net/fs"},
		{"NONE", "https://acct.dfs.core.windows.net/fs/dir#frag", "", "https://acct.dfs.core.windows.net/fs/dir"},
		{"NONE", "https://acct.blob.core.windows.net/public/curated/", "", "https://acct.dfs.core.windows.net/public/curated"},
		{"NONE", "https://onelake.dfs.fabric.microsoft.com/ws/lh.Lakehouse/Files", "", "https://onelake.dfs.fabric.microsoft.com/ws/lh.Lakehouse/Files"},
		{"", "adls://acct.dfs.core.windows.net/fs", "", "https://acct.dfs.core.windows.net/fs"},
		{"", "abs://c@acct.blob.core.usgovcloudapi.net/", "", "https://acct.dfs.core.usgovcloudapi.net/c"},
		{"HADOOP", "wasbs://c@acct.blob.core.windows.net/", "", ""},
		{"NONE", "abfss://c@acct.dfs.core.windows.net/", "cred", ""},
		{"NONE", "https://acct.dfs.core.windows.net/", "", "https://acct.dfs.core.windows.net"},
		{"NONE", "https://acct.z01.blob.storage.azure.net/c", "", "https://acct.z01.dfs.storage.azure.net/c"},
		{"NONE", "https://acct.dfs.core.windows.net:443/c", "", "https://acct.dfs.core.windows.net:443/c"},
		{"NONE", "https://example.com/c/p", "", ""},
		// Not Azure's: the listing would send these the user's token.
		{"NONE", "https://acct.dfs.example.com/c", "", ""},
		{"NONE", "abfss://c@acct.dfs.core.windows.net.example.com/p", "", ""},
		{"NONE", "abfss://c@example.com:1.dfs.core.windows.net/p", "", ""},
		{"NONE", "https://acct.blob.example.com/c", "", ""},
		{"NONE", "https://acct.dfs.core.windows.net:443@example.com/c", "", ""},
		{"NONE", "abfss://c@acct.dfs.core.windows.net:443@example.com/p", "", ""},
		{"NONE", "abfss://c@user@acct.dfs.core.windows.net/p", "", ""},
		{"NONE", "s3://bucket/p", "", ""},
		{"NONE", "asdsda", "", ""},
		{"BLOB_STORAGE", `C:\data`, "", ""},
	} {
		got, ok := storageRoot(&gosmo.ExternalDataSource{Type: c.typ, Location: c.location, Credential: c.credential})
		if got != c.want || ok != (c.want != "") {
			t.Errorf("%s %q: %q, %v; want %q", c.typ, c.location, got, ok, c.want)
		}
	}
	p := storagePaths{}
	if got := p.Parent(p.Join("https://a.dfs.x/fs/p/", "q r")); got != "https://a.dfs.x/fs/p" {
		t.Errorf("Parent(Join) = %q", got)
	}
}

func TestFabricOpenrowsetQueryReadsByDataSource(t *testing.T) {
	fabric, _ := newGConnFabric(t, true)
	other, _ := newGConn(t)
	got, ok := fabricOpenrowsetQuery(fabric, "nation/it's.parquet", "ds")
	if !ok || !strings.Contains(got, "OPENROWSET(BULK N'nation/it''s.parquet',\n                DATA_SOURCE = N'ds') AS r") {
		t.Errorf("parquet: %q, %v", got, ok)
	}
	if got, ok := fabricOpenrowsetQuery(other, "a.parquet", "ds"); ok {
		t.Errorf("SQL Server offered %q", got)
	}
	// '*' is a Fabric wildcard: the query would read every file it matches.
	if got, ok := fabricOpenrowsetQuery(fabric, "sub/a*b.parquet", "ds"); ok {
		t.Errorf("a name with '*' offered %q", got)
	}
	if got, ok := fabricOpenrowsetQuery(fabric, "a.json", "ds"); !ok ||
		!strings.Contains(got, "DATA_SOURCE = N'ds',\n                FORMAT = 'JSONL') AS r") {
		t.Errorf("a.json: %q, %v", got, ok)
	}
	if got, ok := fabricOpenrowsetQuery(fabric, "a.csv", "ds"); !ok ||
		!strings.Contains(got, "FORMAT = 'CSV',\n                HEADER_ROW = FALSE) AS r") {
		t.Errorf("a.csv: %q, %v", got, ok)
	}
	for rel, term := range map[string]string{"a.TXT": "0x00", "a.xml": "0x00", "a.fmt": `\t`} {
		if got, ok := fabricOpenrowsetQuery(fabric, rel, "ds"); !ok || !strings.Contains(got,
			"FORMAT = 'CSV',\n                DATAFILETYPE = 'char',\n                CODEPAGE = '65001',\n                ROWTERMINATOR = '\\n',\n                FIELDTERMINATOR = '"+term+"',\n                FIELDQUOTE = '') AS r") {
			t.Errorf("%s: %q, %v", rel, got, ok)
		}
	}
	if got, ok := fabricOpenrowsetQuery(fabric, "README", "ds"); ok {
		t.Errorf("README offered %q", got)
	}
}

type staticCred struct{}

func (staticCred) GetToken(context.Context, policy.TokenRequestOptions) (azcore.AccessToken, error) {
	return azcore.AccessToken{Token: "tok", ExpiresOn: time.Now().Add(time.Hour)}, nil
}

// A public container that refuses the signed-in user lists anonymously.
func TestStorageListingFallsBackToAnonymous(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			w.Header().Set("x-ms-error-code", "AuthorizationPermissionMismatch")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"paths":[{"name":"p/sub","isDirectory":"true","lastModified":"Sun, 26 Jan 2025 12:21:39 GMT"},` +
			`{"name":"p/a.csv","contentLength":"2048","lastModified":"Sun, 26 Jan 2025 12:21:39 GMT","owner":"o"}]}`))
	}))
	defer srv.Close()
	storageClientOptions = &filesystem.ClientOptions{ClientOptions: azcore.ClientOptions{Transport: srv.Client()}}
	defer func() { storageClientOptions = nil }()

	rows, err := listStorageAs(context.Background(), srv.URL+"/fs", staticCred{}, &filesystem.ListPathsOptions{})
	if err != nil || len(rows) != 2 || !slices.Equal(rows[0][:3], []string{"sub", detailFolderValue, ""}) ||
		!slices.Equal(rows[1][:3], []string{"a.csv", "File", "2.0 KB"}) || rows[1][4] != "o" {
		t.Errorf("rows %v, err %v", rows, err)
	}
	// So does a person whose storage token needs a sign-in gosmo won't start.
	if rows, err := listStorageAs(context.Background(), srv.URL+"/fs", signInCred{}, &filesystem.ListPathsOptions{}); err != nil || len(rows) != 2 {
		t.Errorf("needing a sign-in: rows %v, err %v", rows, err)
	}
}

// A listing the service pages (x-ms-continuation) lists every page.
func TestStorageListingReadsEveryPage(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("continuation") == "" {
			w.Header().Set("x-ms-continuation", "next")
			w.Write([]byte(`{"paths":[{"name":"p/a.csv","contentLength":"1"}]}`))
			return
		}
		w.Write([]byte(`{"paths":[{"name":"p/b.csv","contentLength":"1"}]}`))
	}))
	defer srv.Close()
	storageClientOptions = &filesystem.ClientOptions{ClientOptions: azcore.ClientOptions{Transport: srv.Client()}}
	defer func() { storageClientOptions = nil }()

	rows, err := listStoragePaths(context.Background(), srv.URL+"/fs", nil, &filesystem.ListPathsOptions{})
	if err != nil || len(rows) != 2 || rows[1][0] != "b.csv" {
		t.Errorf("rows %v, err %v", rows, err)
	}
}

// A claims challenge is answered by gosmo's credential with ErrUnsupported,
// after the storage has refused the first token: the container still lists
// anonymously.
func TestStorageListingFallsBackOnAClaimsChallenge(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			w.Header().Set("WWW-Authenticate", `Bearer authorization_uri="https://login.microsoftonline.com/t/oauth2/authorize", `+
				`error="insufficient_claims", claims="eyJhY2Nlc3NfdG9rZW4iOnt9fQ=="`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"paths":[{"name":"a.csv","contentLength":"1"}]}`))
	}))
	defer srv.Close()
	storageClientOptions = &filesystem.ClientOptions{ClientOptions: azcore.ClientOptions{Transport: srv.Client()}}
	defer func() { storageClientOptions = nil }()

	rows, err := listStorageAs(context.Background(), srv.URL+"/fs", claimsCred{}, &filesystem.ListPathsOptions{})
	if err != nil || len(rows) != 1 || rows[0][0] != "a.csv" {
		t.Errorf("rows %v, err %v", rows, err)
	}
}

// claimsCred refuses a claims challenge as gosmo's silentCredential does.
type claimsCred struct{}

func (claimsCred) GetToken(ctx context.Context, o policy.TokenRequestOptions) (azcore.AccessToken, error) {
	if o.Claims != "" {
		return azcore.AccessToken{}, fmt.Errorf("a new sign-in is needed: %w", gosmo.ErrUnsupported)
	}
	return staticCred{}.GetToken(ctx, o)
}

type signInCred struct{}

func (signInCred) GetToken(context.Context, policy.TokenRequestOptions) (azcore.AccessToken, error) {
	return azcore.AccessToken{}, &azidentity.AuthenticationRequiredError{}
}

// A Location naming only the account lists its file systems as folders.
func TestStorageAccountListsFileSystems(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?><EnumerationResults><Containers>` +
			`<Container><Name>zeta</Name><Properties><Last-Modified>Fri, 06 Sep 2024 19:06:10 GMT</Last-Modified></Properties></Container>` +
			`<Container><Name>Alpha</Name><Properties/></Container></Containers><NextMarker/></EnumerationResults>`))
	}))
	defer srv.Close()
	storageServiceOptions = &service.ClientOptions{ClientOptions: azcore.ClientOptions{Transport: srv.Client()}}
	defer func() { storageServiceOptions = nil }()

	rows, err := listFileSystems(context.Background(), srv.URL+"/", staticCred{})
	if err != nil || len(rows) != 2 || rows[0][0] != "Alpha" || rows[1][0] != "zeta" ||
		rows[1][1] != detailFolderValue || rows[1][3] == "" {
		t.Errorf("rows %v, err %v", rows, err)
	}
}

// toServer sends every request, whatever its storage host, to a test server.
type toServer struct{ srv *httptest.Server }

func (t toServer) Do(r *http.Request) (*http.Response, error) {
	r.URL.Host = strings.TrimPrefix(t.srv.URL, "https://")
	return t.srv.Client().Do(r)
}

// A Fabric data source in storage lists its Location (escaped once), drills
// into a folder, queries a file by its path relative to the Location, and /..
// returns to the Location.
func TestExternalDataSourceListsStorage(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	listed := func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(asked) }
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dir := r.URL.Query().Get("directory")
		mu.Lock()
		asked = append(asked, dir)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch dir {
		case "my dir/gone":
			w.Header().Set("x-ms-error-code", "PathNotFound")
			w.WriteHeader(http.StatusNotFound)
		case "my dir/denied":
			w.Header().Set("x-ms-error-code", "AuthorizationPermissionMismatch")
			w.WriteHeader(http.StatusForbidden)
		case "my dir":
			w.Write([]byte(`{"paths":[{"name":"my dir/a.csv","contentLength":"1"},{"name":"my dir/sub","isDirectory":"true"}]}`))
		default:
			w.Write([]byte(`{"paths":[{"name":"` + dir + `/b.parquet","contentLength":"1"}]}`))
		}
	}))
	defer srv.Close()
	storageClientOptions = &filesystem.ClientOptions{ClientOptions: azcore.ClientOptions{Transport: toServer{srv}}}
	defer func() { storageClientOptions = nil }()

	sc, _ := newGConnFabric(t, true, propTypeDBRow(), dataSourceRow("abfss://fs@acct.dfs.core.windows.net/my dir/", ""))
	a := newTestApp()
	addTestConnOf(a, sc)
	root := a.explorer.Selected()
	root.Expanded = true
	node := &explorerNode{label: "Files", data: nodeData{Type: NodeExternalDataSource, DBName: propTypeDB, Name: "Files", conn: sc}}
	a.explorer.SetChildren(root, []*explorerNode{node})
	db := a.newDetailBrowser()
	db.SetBounds(0, 0, 80, 20)
	a.detailBrowser = db
	rowsAre := func(want ...string) func() bool {
		return func() bool {
			var got []string
			for i := range len(db.base.rows) {
				got = append(got, db.grid.Row(i)[0])
			}
			return db.run.Idle() && slices.Equal(got, want)
		}
	}

	db.ShowNodeDetails(a, node)
	drainUntil(t, a, rowsAre("sub", "a.csv"), "the Location's listing, folders first")
	if !db.OnRowEnter(0) {
		t.Fatal("Enter on a folder did not drill")
	}
	if w := db.grid.ColumnWidth(len(storageColumns) - 1); w == 0 {
		t.Error("the loading placeholder dropped the storage columns")
	}
	drainUntil(t, a, rowsAre("b.parquet"), "the subfolder")
	if asked := listed(); !slices.Equal(asked, []string{"my dir", "my dir/sub"}) {
		t.Errorf("listed %q", asked)
	}
	db.grid.SetSelectedRow(0)
	items := a.detailMenuItems(db)
	if len(items) != 1 {
		t.Fatalf("a file offers %v, want Query", items)
	}
	items[0].Action()
	if qp := a.activeQueryPanel(); qp == nil || !strings.Contains(qp.editor.Text(), "OPENROWSET(BULK N'sub/b.parquet',\n                DATA_SOURCE = N'Files') AS r") {
		t.Errorf("Query opened %v", qp)
	}
	db.extUp(a)
	drainUntil(t, a, rowsAre("sub", "a.csv"), "/.. back to the Location")
	if db.extDir != "" {
		t.Errorf("at the Location extDir is %q", db.extDir)
	}
	db.extUp(a) // at the Location: nothing to climb to
	if asked := listed(); db.extDir != "" || len(asked) != 3 {
		t.Errorf("Up at the Location: extDir %q, listed %q", db.extDir, asked)
	}
	// A refresh in a folder an ALTER moved the Location away from lists the
	// Location.
	db.extDir = "https://old.dfs.core.windows.net/fs/x"
	db.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool { return rowsAre("sub", "a.csv")() && len(listed()) == 4 }, "the Location again")
	if asked := listed(); db.extDir != "" || asked[3] != "my dir" {
		t.Errorf("after the move: extDir %q, listed %q", db.extDir, asked)
	}
	// A folder deleted since it was listed (404) lists the Location.
	db.extDir = db.extRoot + "/gone"
	db.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool { return rowsAre("sub", "a.csv")() && len(listed()) == 6 }, "the Location after a 404")
	if asked := listed(); db.extDir != "" || asked[4] != "my dir/gone" {
		t.Errorf("after a 404: extDir %q, listed %q", db.extDir, asked)
	}
	// A folder the user may not read (403) says so rather than listing the
	// Location.
	db.extDir = db.extRoot + "/denied"
	db.ShowNodeDetails(a, node)
	drainUntil(t, a, func() bool { return db.run.Idle() && db.grid.Status() != "Loading..." }, "a 403")
	if r := db.grid.Row(0); r[0] != "Status" || !strings.Contains(r[1], "Forbidden") {
		t.Errorf("after a 403: row 0 %v", r)
	}
}

func TestUnderRoot(t *testing.T) {
	for _, c := range []struct {
		dir, root string
		want      bool
	}{
		{"", "https://a/fs", true},
		{"https://a/fs/x", "https://a/fs", true},
		{"https://a/fsx", "https://a/fs", false},
		{`C:\data\In`, `C:\data`, true},
		{`C:\In`, `C:\`, true},
		{`C:\dataX`, `C:\data`, false},
		{"/var/x", "/var", true},
	} {
		if got := underRoot(c.dir, c.root); got != c.want {
			t.Errorf("underRoot(%q, %q) = %v", c.dir, c.root, got)
		}
	}
}
