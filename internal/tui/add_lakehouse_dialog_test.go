package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/config"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

// showAddLakehouse opens Add Lakehouse on a Fabric DW's External Data Sources
// folder and waits for its Lakehouse list.
func showAddLakehouse(t *testing.T, responses ...fakeResponse) (*AddLakehouseDialog, *gFake) {
	t.Helper()
	a := newTestApp()
	sc, f := newGConnFabric(t, true, responses...)
	sc.Opts = config.Connection{Server: dailyFabricServer}
	addTestConnOf(a, sc)
	node := &explorerNode{label: "External Data Sources", data: nodeData{Type: NodeExternalDataSources, DBName: "appdb", conn: sc}}
	a.showAddLakehouseDialog(sc, node)
	d := a.addLakehouseDialog()
	drainUntil(t, a, func() bool { return d.ddLakehouse.Enabled() || d.status.Text() != "" }, "the Lakehouse list")
	return d, f
}

// The dropdown lists the workspace's Lakehouses by name, and OK creates the
// data source at the chosen one's OneLake root.
func TestAddLakehouseCreatesAtItsRoot(t *testing.T) {
	fakeLakehouses(t)
	d, f := showAddLakehouse(t, fakeResponse{match: "FROM   sys.external_data_sources s", cols: 10,
		rows: [][]driver.Value{{"lh_src", int64(65536), textRoot, "", "", "", "", "", "", ""}}})
	if got := d.ddLakehouse.Items(); !slices.Equal(got, []string{"LobLH", "TextLH"}) {
		t.Fatalf("Lakehouse offers %v (%s)", got, d.status.Text())
	}
	d.fName.SetValue(" lh_src ")
	d.ddLakehouse.SetSelected(1)
	d.accept()
	drainUntil(t, d.app, func() bool { return !d.creating }, "the CREATE")
	want := "CREATE EXTERNAL DATA SOURCE [lh_src] WITH (LOCATION = N'" + textRoot + "')"
	if !slices.Contains(f.StatementsIn("appdb"), want) {
		t.Errorf("statements %q, want %q (%s)", f.StatementsIn("appdb"), want, d.status.Text())
	}
	if d.Visible() {
		t.Errorf("still open after creating: %s", d.status.Text())
	}
}

// A list that could not be read says why and keeps OK from creating; so does
// a blank name.
func TestAddLakehouseRefusals(t *testing.T) {
	oneLakeCredential = func(context.Context, *dbconn.ServerConn) (azcore.TokenCredential, error) {
		return nil, errors.New("no sign-in")
	}
	t.Cleanup(func() {
		oneLakeCredential = func(ctx context.Context, sc *dbconn.ServerConn) (azcore.TokenCredential, error) {
			return sc.StorageCredential(ctx)
		}
	})
	d, f := showAddLakehouse(t)
	if got := d.status.Text(); !strings.Contains(got, "could not be listed") || !strings.Contains(got, "no sign-in") {
		t.Errorf("status %q", got)
	}
	for name, want := range map[string]string{"": "Name is required.", "lh_src": "Choose a Lakehouse."} {
		d.fName.SetValue(name)
		d.accept()
		if got := d.status.Text(); got != want || d.creating {
			t.Errorf("name %q: status %q, want %q", name, got, want)
		}
	}
	if got := f.StatementsIn("appdb"); len(got) != 0 {
		t.Errorf("sent %q", got)
	}
}

// Add Lakehouse reads the LOCATION IntelliSense's cached list, and a purge
// (Refresh, Ctrl+R) while it is open reads it again for both.
func TestAddLakehouseSharesTheCompletionList(t *testing.T) {
	asked := fakeLakehouses(t)
	d, _ := showAddLakehouse(t)
	a, key := d.app, sysCompletionInventoryKey(d.sc.Opts)
	if c := a.completion.lakehouses[key]; c == nil || !slices.Equal(c.list, d.lakehouses) || len(asked()) != 2 {
		t.Fatalf("dialog %v, cache %v, %d API calls", d.lakehouses, c, len(asked()))
	}
	d.Hide()
	a.showAddLakehouseDialog(d.sc, d.node)
	if len(asked()) != 2 || len(d.ddLakehouse.Items()) != 2 {
		t.Fatalf("reopened: %v after %d API calls, want the cached list", d.ddLakehouse.Items(), len(asked()))
	}
	a.purgeLakehouseCompletion(key)
	drainUntil(t, a, func() bool { c := a.completion.lakehouses[key]; return c != nil && !c.loading }, "the reload")
	if len(asked()) != 4 || len(d.ddLakehouse.Items()) != 2 || !d.ddLakehouse.Enabled() {
		t.Errorf("after a purge: %v after %d API calls (%s)", d.ddLakehouse.Items(), len(asked()), d.status.Text())
	}
}

// A pick names an empty Name after the Lakehouse, and a later pick renames it
// while it is still that name; a typed name stays.
func TestAddLakehouseNamesAfterThePick(t *testing.T) {
	fakeLakehouses(t)
	d, _ := showAddLakehouse(t)
	pick := func(i int) string { d.ddLakehouse.SetSelected(i); d.ddLakehouse.OnChange(i); return d.fName.Value() }
	if got := d.fName.Value(); got != "LobLH" {
		t.Errorf("listed: Name %q, want LobLH", got)
	}
	if got := pick(1); got != "TextLH" {
		t.Errorf("picked TextLH: Name %q", got)
	}
	d.fName.SetValue("mine")
	if got := pick(0); got != "mine" {
		t.Errorf("typed name replaced by %q", got)
	}
}

// Add External Data Source creates at the typed URL; off Fabric DW it lists
// the database scoped credentials, the one picked binds the source, and an
// https:// URL is implicitly BLOB_STORAGE.
func TestAddExternalDataSource(t *testing.T) {
	const abs, https = "abs://acct.blob.core.windows.net/data", "HTTPS://acct.blob.core.windows.net/data"
	creds := fakeResponse{match: "FROM   sys.database_scoped_credentials c", cols: 5,
		rows: [][]driver.Value{{int64(1), "blobcred", "SHARED ACCESS SIGNATURE", time.Time{}, time.Time{}}}}
	for _, tt := range []struct {
		name   string
		fabric bool
		url    string
		want   string
	}{
		{"SQL Server", false, abs, "CREATE EXTERNAL DATA SOURCE [ext] WITH (LOCATION = N'" + abs + "', CREDENTIAL = [blobcred])"},
		{"SQL Server https", false, https, "CREATE EXTERNAL DATA SOURCE [ext] WITH (TYPE = BLOB_STORAGE, LOCATION = N'" + https + "', CREDENTIAL = [blobcred])"},
		{"Fabric DW", true, abs, "CREATE EXTERNAL DATA SOURCE [ext] WITH (LOCATION = N'" + abs + "')"},
		{"Fabric DW https", true, https, "CREATE EXTERNAL DATA SOURCE [ext] WITH (LOCATION = N'" + https + "')"},
	} {
		readBack := fakeResponse{match: "FROM   sys.external_data_sources s", cols: 10,
			rows: [][]driver.Value{{"ext", int64(65536), tt.url, "", "", "", "", "", "", ""}}}
		a := newTestApp()
		sc, f := newGConnFabric(t, tt.fabric, readBack, creds)
		addTestConnOf(a, sc)
		a.showAddExternalDataSourceDialog(sc, &explorerNode{label: "External Data Sources",
			data: nodeData{Type: NodeExternalDataSources, DBName: "appdb", conn: sc}})
		d := a.addExternalDataSourceDialog()
		if got := slices.Contains(d.Form.Rows(), propsheet.Row(d.rowCredential)); got == tt.fabric {
			t.Errorf("%s: Credential shown %v", tt.name, got)
		}
		d.fName.SetValue("ext")
		d.accept()
		if got := d.status.Text(); got != "URL is required." {
			t.Errorf("%s: no URL: %q", tt.name, got)
		}
		d.fLocation.SetValue(tt.url)
		if !tt.fabric {
			drainUntil(t, a, d.ddCredential.Enabled, "the credentials")
			if got := d.ddCredential.Items(); !slices.Equal(got, []string{noCredential, "blobcred"}) {
				t.Fatalf("%s: credentials %v", tt.name, got)
			}
			d.ddCredential.SetSelected(1)
		}
		d.accept()
		drainUntil(t, a, func() bool { return !d.creating }, "the CREATE")
		if !slices.Contains(f.StatementsIn("appdb"), tt.want) || d.Visible() {
			t.Errorf("%s: statements %q, want %q (%s)", tt.name, f.StatementsIn("appdb"), tt.want, d.status.Text())
		}
	}
}

// showAddExternalDataSource opens Add External Data Source on sc's appdb with
// Name ext and the URL typed.
func showAddExternalDataSource(t *testing.T, sc *dbconn.ServerConn, url string) *AddExternalDataSourceDialog {
	t.Helper()
	a := newTestApp()
	addTestConnOf(a, sc)
	a.showAddExternalDataSourceDialog(sc, &explorerNode{label: "External Data Sources",
		data: nodeData{Type: NodeExternalDataSources, DBName: "appdb", conn: sc}})
	d := a.addExternalDataSourceDialog()
	d.fName.SetValue("ext")
	d.fLocation.SetValue(url)
	if !sc.IsFabricDW() {
		drainUntil(t, a, d.ddCredential.Enabled, "the credentials")
	}
	return d
}

// A credential list that fails leaves (none) and says why; one named (none)
// binds by position; Synapse takes https:// without TYPE; a refused CREATE
// stays open with the server's reason.
func TestAddExternalDataSourceEdges(t *testing.T) {
	const url = "https://acct.blob.core.windows.net/data"
	listFails := fakeResponse{match: "FROM   sys.database_scoped_credentials c", err: errors.New("denied")}
	sc, _ := newGConn(t, listFails)
	d := showAddExternalDataSource(t, sc, url)
	if got := d.ddCredential.Items(); !slices.Equal(got, []string{noCredential}) || !strings.Contains(d.status.Text(), "denied") {
		t.Errorf("list failed: %v, %q", got, d.status.Text())
	}

	named := fakeResponse{match: "FROM   sys.database_scoped_credentials c", cols: 5,
		rows: [][]driver.Value{{int64(1), noCredential, "SAS", time.Time{}, time.Time{}}}}
	refused := fakeResponse{match: "CREATE EXTERNAL DATA SOURCE", err: errors.New("Msg 46530")}
	sc, f := newGConnWith(t, func(i *gosmotest.Info) { i.EngineEdition = gosmo.EngineAzureSynapse }, named, refused)
	d = showAddExternalDataSource(t, sc, url)
	d.ddCredential.SetSelected(1)
	d.accept()
	drainUntil(t, d.app, func() bool { return !d.creating }, "the CREATE")
	want := "CREATE EXTERNAL DATA SOURCE [ext] WITH (LOCATION = N'" + url + "', CREDENTIAL = [(none)])"
	if got := f.StatementsIn("appdb"); !slices.Contains(got, want) {
		t.Errorf("statements %q, want %q", got, want)
	}
	if !d.Visible() || !strings.Contains(d.status.Text(), "46530") {
		t.Errorf("refused: visible %v, status %q", d.Visible(), d.status.Text())
	}
}

// Cancel stops a CREATE in flight, and its result, landing after the dialog
// was shown again, leaves the new showing alone.
func TestAddExternalDataSourceCancelAndStale(t *testing.T) {
	const url = "abs://acct.blob.core.windows.net/data"
	hold := make(chan struct{})
	sc, _ := newGConn(t, fakeResponse{match: "CREATE EXTERNAL DATA SOURCE", blockExec: hold},
		fakeResponse{match: "FROM   sys.database_scoped_credentials c", cols: 5})
	d := showAddExternalDataSource(t, sc, url)
	d.accept()
	d.close()
	drainUntil(t, d.app, func() bool { return !d.creating }, "the cancelled CREATE")
	if d.Visible() || strings.Contains(d.app.statusText, "created") {
		t.Errorf("Cancel: visible %v, status bar %q", d.Visible(), d.app.statusText)
	}

	d.app.showAddExternalDataSourceDialog(sc, d.node)
	drainUntil(t, d.app, d.ddCredential.Enabled, "the credentials")
	d.fName.SetValue("ext")
	d.fLocation.SetValue(url)
	d.accept()
	d.close()
	d.app.showAddExternalDataSourceDialog(sc, d.node)
	drainUntil(t, d.app, d.ddCredential.Enabled, "the credentials again")
	status := d.status.Text()
	settleApp(d.app)
	if !d.Visible() || d.creating || d.status.Text() != status {
		t.Errorf("reopened showing touched: visible %v, creating %v, status %q", d.Visible(), d.creating, d.status.Text())
	}
	close(hold)
}

// Add External Data Source is offered everywhere, Add Lakehouse on Fabric DW
// only.
func TestExternalDataSourcesMenu(t *testing.T) {
	sql, _ := newGConn(t)
	for _, tt := range []struct {
		name   string
		fabric bool
	}{{"SQL Server", false}, {"Fabric DW", true}} {
		sc := sql
		if tt.fabric {
			sc = fabricConn(t)
		}
		node := &explorerNode{label: "External Data Sources", data: nodeData{Type: NodeExternalDataSources, DBName: "appdb", conn: sc}}
		labels := menuLabels(t, node)
		offered := func(l string) bool {
			return slices.ContainsFunc(labels, func(s string) bool { return strings.HasPrefix(s, l) })
		}
		if !offered("Add External Data Source...") || offered("Add Lakehouse...") != tt.fabric {
			t.Errorf("%s: %v", tt.name, labels)
		}
	}
}
