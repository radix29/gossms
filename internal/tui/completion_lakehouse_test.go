package tui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	dbconn "github.com/radix29/gossms/internal/db"
)

const (
	lobRoot  = "https://daily-onelake.dfs.fabric.microsoft.com/ws/lh1"
	textRoot = "https://daily-onelake.dfs.fabric.microsoft.com/ws/lh2"
)

// newLakehousePanel is a query panel on server, Fabric DW or not, whose
// Lakehouse list is d.
func newLakehousePanel(t *testing.T, fabric bool, d *lakehouseDirectory) *QueryPanel {
	t.Helper()
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	if fabric {
		qp.conn = addTestFabricConn(t, a, dailyFabricServer)
	} else {
		qp.conn = addTestConn(a, "sql.example.com")
	}
	qp.database = "appdb"
	a.completion.lakehouses = map[string]*lakehouseDirectory{sysCompletionInventoryKey(qp.conn.Opts): d}
	return qp
}

func loadedLakehouses() *lakehouseDirectory {
	return &lakehouseDirectory{list: []fabricLakehouse{{"LobLH", lobRoot}, {"TextLH", textRoot}}}
}

// The popup lists Lakehouse names, and the one committed writes its root URL,
// the parent of /Files, between the quotes — only in a CREATE EXTERNAL DATA
// SOURCE's LOCATION on Fabric DW.
func TestLakehouseLocationCompletion(t *testing.T) {
	both := []string{"LobLH", "TextLH"}
	for _, tt := range []struct {
		sql    string
		fabric bool
		want   []string
	}{
		{"CREATE EXTERNAL DATA SOURCE s WITH (LOCATION = '|')", true, both},
		{"CREATE EXTERNAL DATA SOURCE s\nWITH (LOCATION='te|')", true, []string{"TextLH"}},
		{"create external data source [s] with (type = hadoop, location = N'|", true, both},
		{"SELECT 1;\nCREATE EXTERNAL DATA SOURCE s WITH (LOCATION = '|')", true, both},
		{"CREATE EXTERNAL DATA SOURCE s WITH (LOCATION = '|')", false, nil},
		{"ALTER EXTERNAL DATA SOURCE s SET LOCATION = '|'", true, nil},
		{"CREATE EXTERNAL FILE FORMAT f WITH (LOCATION = '|')", true, nil},
		{"CREATE EXTERNAL DATA SOURCE s WITH (CREDENTIAL = c, DATABASE_NAME = '|')", true, nil},
		{"CREATE EXTERNAL DATA SOURCE s WITH (LOCATION = 'x\n|')", true, nil},
		{"SELECT '|'", true, nil},
		{"CREATE EXTERNAL DATA SOURCE s WITH (LOCATION = 'Te|xtLH')", true, []string{"TextLH"}},
		{"CREATE EXTERNAL DATA SOURCE s WITH (LOCATION = '|https://old/ws/lh')", true, both},
		{"CREATE EXTERNAL DATA SOURCE s WITH (LOCATION = 'Te|xt", true, nil},
		{"CREATE EXTERNAL DATA SOURCE s WITH (LOCATION = '|it''s')", true, nil},
	} {
		qp := newLakehousePanel(t, tt.fabric, loadedLakehouses())
		lines, row, col := linesAndCursor(t, tt.sql)
		items, from := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		if got := labels(items); !slices.Equal(got, tt.want) {
			t.Errorf("%q (fabric=%v): %v, want %v", tt.sql, tt.fabric, got, tt.want)
			continue
		}
		if len(items) > 0 {
			if want := slices.Index(lines[row], '\'') + 1; from != want {
				t.Errorf("%q: replaced from %d, want %d (after the quote)", tt.sql, from, want)
			}
			if last := items[len(items)-1]; last.Text != textRoot || last.AppendSpace {
				t.Errorf("%q: TextLH inserts %q (AppendSpace %v), want %q", tt.sql, last.Text, last.AppendSpace, textRoot)
			}
			// The whole literal is replaced, up to its closing quote.
			if rest := lines[row][col:]; items[0].ReplaceAfter != max(slices.Index(rest, '\''), 0) {
				t.Errorf("%q: ReplaceAfter %d, want up to the quote in %q", tt.sql, items[0].ReplaceAfter, string(rest))
			}
		}
	}
}

// A workspace lookup that failed at connect does not turn the list off: it has
// its own load, error and retries.
func TestLakehouseLocationCompletionAfterAFailedWorkspaceLookup(t *testing.T) {
	host := sqlHost(dailyFabricServer)
	oneLakeWorkspaces.Store(host, oneLakeNoWorkspace{errNoWorkspace})
	t.Cleanup(func() { oneLakeWorkspaces.Delete(host) })
	qp := newLakehousePanel(t, true, loadedLakehouses())
	lines, row, col := linesAndCursor(t, "CREATE EXTERNAL DATA SOURCE s WITH (LOCATION = '|')")
	if items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col)); len(items) != 2 {
		t.Errorf("items %v, want both Lakehouses", labels(items))
	}
}

// Ctrl+R and a disconnect drop the list, stopping its load.
func TestLakehouseListPurges(t *testing.T) {
	for name, purge := range map[string]func(qp *QueryPanel){
		// Closed first: Ctrl+R also reloads the catalogs, which the fake does not serve.
		"Ctrl+R":     func(qp *QueryPanel) { qp.conn.Close(); qp.refreshCompletionCache() },
		"disconnect": func(qp *QueryPanel) { qp.app.purgeCompletionInventories(qp.conn) },
	} {
		qp := newLakehousePanel(t, true, loadedLakehouses())
		key := sysCompletionInventoryKey(qp.conn.Opts)
		d := qp.app.completion.lakehouses[key]
		_, seq := d.load.BeginTimeout(context.Background(), time.Minute)
		purge(qp)
		if qp.app.completion.lakehouses[key] == d || d.load.Done(seq) {
			t.Errorf("%s: the list or its load survived", name)
		}
	}
}

func TestLakehouseLocationCompletionWhileLoading(t *testing.T) {
	qp := newLakehousePanel(t, true, &lakehouseDirectory{loading: true})
	lines, row, col := linesAndCursor(t, "CREATE EXTERNAL DATA SOURCE s WITH (LOCATION = '|')")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if len(items) != 1 || !items[0].Placeholder {
		t.Errorf("items %v, want the loading placeholder", labels(items))
	}
}

// fakeLakehouses serves workspace ws1's Lakehouses over two pages through the
// Fabric API, returning the paths asked.
func fakeLakehouses(t *testing.T) func() []string {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/workspaces/8a04b8d0-c963-40af-8f01-ad6604f2e3de/lakehouses":
			switch r.URL.Query().Get("continuationToken") {
			case "":
				// Fabric may point continuationUri at another front-door host.
				w.Write([]byte(`{"value":[
					{"displayName":"TextLH","properties":{"oneLakeFilesPath":"` + textRoot + `/Files"}},
					{"displayName":"Elsewhere","properties":{"oneLakeFilesPath":"https://evil.example.com/ws/x/Files"}},
					{"displayName":"Provisioning","properties":{}}],
					"continuationToken":"a+b/2",
					"continuationUri":"https://redirect.example.com/steal?continuationToken=a%2Bb%2F2"}`))
			case "a+b/2":
				w.Write([]byte(`{"value":[{"displayName":"LobLH","properties":{"oneLakeFilesPath":"` + lobRoot + `/Files"}}]}`))
			default:
				w.WriteHeader(http.StatusBadRequest)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	fabricAPIClient = &http.Client{Transport: redirect{srv}}
	oneLakeCredential = func(context.Context, *dbconn.ServerConn) (azcore.TokenCredential, error) { return staticCred{}, nil }
	t.Cleanup(func() {
		fabricAPIClient = http.DefaultClient
		oneLakeCredential = func(ctx context.Context, sc *dbconn.ServerConn) (azcore.TokenCredential, error) {
			return sc.StorageCredential(ctx)
		}
	})
	return func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(asked) }
}

// Every page is read, by its token on the API host (the token goes there,
// never to the continuationUri's), and only a OneLake root is offered.
func TestFabricLakehousesPagesAndKeepsTheTokenHome(t *testing.T) {
	asked := fakeLakehouses(t)
	got, err := fabricLakehouses(context.Background(), staticCred{}, "dailyapi.fabric.microsoft.com", "8a04b8d0-c963-40af-8f01-ad6604f2e3de")
	if err != nil {
		t.Fatal(err)
	}
	if want := []fabricLakehouse{{"LobLH", lobRoot}, {"TextLH", textRoot}}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if slices.Contains(asked(), "/steal") {
		t.Error("the continuationUri was followed")
	}
	// A failed page is an error, never a short list passed off as complete.
	if got, err := fabricLakehouses(context.Background(), staticCred{}, "dailyapi.fabric.microsoft.com", "unknown-ws"); err == nil {
		t.Errorf("a 404 gave %v and no error", got)
	}
}

// The list is read once per server, and a Refresh of External Data Sources
// in Object Explorer reads it again.
func TestLakehouseListLoadsOnceAndReloadsOnRefresh(t *testing.T) {
	asked := fakeLakehouses(t)
	qp := newLakehousePanel(t, true, nil)
	a, key := qp.app, sysCompletionInventoryKey(qp.conn.Opts)
	delete(a.completion.lakehouses, key)
	lines, row, col := linesAndCursor(t, "CREATE EXTERNAL DATA SOURCE s WITH (LOCATION = '|')")
	complete := func() []string {
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		return labels(items)
	}
	complete()
	drainUntil(t, a, func() bool { d := a.completion.lakehouses[key]; return d != nil && !d.loading }, "the Lakehouse list")
	if got := complete(); !slices.Equal(got, []string{"LobLH", "TextLH"}) {
		t.Fatalf("got %v", got)
	}
	if n := len(asked()); n != 2 {
		t.Fatalf("%d API calls, want 2 (one list, two pages)", n)
	}

	root := a.explorer.tree.Roots()[0]
	folder := &explorerNode{label: "External Data Sources", data: nodeData{Type: NodeExternalDataSources, DBName: "appdb", conn: qp.conn}}
	a.explorer.SetChildren(root, []*explorerNode{folder})
	for _, n := range []*explorerNode{folder, root} {
		a.completion.lakehouses[key] = loadedLakehouses()
		menuRefresh(t, a, n)
		drainUntil(t, a, func() bool { return a.completion.lakehouses[key] == nil }, "a Refresh of "+n.label+" to drop the list")
	}
}
