//go:build livedb

package tui

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azdatalake/filesystem"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls/editor"
)

var (
	liveOneLakeProfile = flag.String("live-onelake-profile", "", "saved Fabric DW profile for the live OneLake Files test")
	liveOneLakeDBs     = flag.String("live-onelake-dbs", "OpenRowsetLakehouse", "comma-separated SQL analytics endpoints to check (Files lists)")
	liveOneLakeDWs     = flag.String("live-onelake-dws", "AiFunctionsDW", "comma-separated warehouses to check (Files says not accessible)")
	liveOneLakeWrite   = flag.Bool("live-onelake-write", false, "TestLiveLakehouseLocation also creates, reads through and drops a data source")
)

// parseOnly has the server parse text without running it (SSMS's Parse).
func parseOnly(ctx context.Context, pool *sql.DB, text string) error {
	conn, err := pool.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "SET PARSEONLY ON"); err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, text)
	if _, off := conn.ExecContext(ctx, "SET PARSEONLY OFF"); off != nil {
		return errors.Join(err, off)
	}
	return err
}

// The Files node and every listing External Data Source, side by side on each
// database: External Data Sources starts with Files, which lists on a SQL
// analytics endpoint and says it is not accessible on a Warehouse, and never
// shows Fabric's own
// SystemDefinedOneLakeShortcut; each lists, drills into
// its first subfolder and back up (/..), and its first file with a Query
// offers SQL the server parses (a file it cannot read is fine). Read-only.
//
//	go test -tags livedb ./internal/tui -run TestLiveOneLakeFiles -v -live-onelake-profile Daily
func TestLiveOneLakeFiles(t *testing.T) {
	if *liveOneLakeProfile == "" {
		t.Skip("no -live-onelake-profile")
	}
	cfg, err := readLiveIndexKeysConfig()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	files := map[string]bool{}
	for _, name := range strings.Split(*liveOneLakeDBs, ",") {
		names, files[name] = append(names, name), true
	}
	names = append(names, strings.Split(*liveOneLakeDWs, ",")...)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			opts, err := cfg.ProfileByName(*liveOneLakeProfile)
			if err != nil {
				t.Fatal(err)
			}
			opts.Database = name
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
			defer cancel()
			sc, err := db.Connect(ctx, opts, db.RoleExplorer)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(sc.Close)
			pool := sc.Server.DB()
			var database string
			if err := pool.QueryRowContext(ctx, "SELECT DB_NAME()").Scan(&database); err != nil || database != name {
				t.Fatalf("DB_NAME() = %q, %v", database, err)
			}
			if !sc.IsFabricDW() {
				t.Fatal("not a Fabric DW connection")
			}

			sources, err := childLoaders[NodeExternalDataSources](loaderCtx{ctx: ctx, sc: sc},
				&explorerNode{data: nodeData{Type: NodeExternalDataSources, DBName: name, conn: sc}})
			if err != nil {
				t.Fatal(err)
			}
			if len(sources) == 0 || sources[0].data.Type != NodeOneLakeFiles ||
				slices.ContainsFunc(sources, func(n *explorerNode) bool { return n.label == "SystemDefinedOneLakeShortcut" }) {
				t.Fatalf("External Data Sources = %v, want Files first, no SystemDefinedOneLakeShortcut", labelsOfNodes(sources))
			}

			a := newTestApp()
			addTestConnOf(a, sc)
			root := a.explorer.Selected()
			root.Expanded = true
			for _, s := range sources {
				s.data.conn = sc
			}
			a.explorer.SetChildren(root, sources)
			browser := a.newDetailBrowser()
			browser.SetBounds(0, 0, 160, 40)
			a.detailBrowser = browser
			wait := func(what string) {
				t.Helper()
				deadline := time.Now().Add(time.Minute)
				for !browser.run.Idle() {
					if time.Now().After(deadline) {
						t.Fatalf("%s: timed out", what)
					}
					a.drainPending()
					time.Sleep(5 * time.Millisecond)
				}
				a.drainPending()
			}
			rows := func() [][]string {
				var out [][]string
				for i := range len(browser.base.rows) {
					out = append(out, browser.grid.Row(i))
				}
				return out
			}

			checked := 0
			for _, node := range sources {
				if !node.data.LocalFolder {
					t.Logf("%s: no folder listing (not a storage or host Location)", node.label)
					continue
				}
				what := node.label + " (" + kindOf(node.data.Type).name + ")"
				browser.extDir = ""
				browser.ShowNodeDetails(a, node)
				wait(what)
				listing := rows()
				if node.data.Type == NodeOneLakeFiles && !files[name] {
					if len(listing) != 1 || listing[0][0] != "Status" || !strings.HasPrefix(listing[0][1], "Files are not accessible: ") {
						t.Errorf("%s on a Warehouse: %v, want its not-accessible Status", what, listing)
					} else {
						t.Logf("%s: %s", what, listing[0][1])
					}
					continue
				}
				if browser.extRoot == "" {
					// A Location that does not list (a gone container, a refused
					// token) is fine when Details says so.
					if node.data.Type == NodeExternalDataSource && len(listing) > 0 && listing[0][0] == "Status" &&
						strings.HasPrefix(listing[0][1], "The content cannot be listed: ") {
						t.Logf("%s: %s", what, listing[0][1])
					} else {
						t.Errorf("%s: no listing: %v", what, listing)
					}
					continue
				}
				checked++
				t.Logf("%s: %d entries at %s", what, len(listing), browser.extRoot)

				// Down into folders until a file offers a Query (three levels).
				queried := false
				for depth := 0; depth < 4 && !queried; depth++ {
					folder := -1
					for i, r := range rows() {
						if len(r) > 1 && r[1] == "File" {
							browser.grid.SetSelectedRow(i)
							items := a.detailMenuItems(browser)
							if len(items) != 1 {
								continue
							}
							before := a.panels.Count()
							items[0].Action()
							qp := a.activeQueryPanel()
							if a.panels.Count() != before+1 || qp == nil {
								t.Fatalf("%s: Query on %s opened no panel", what, r[0])
							}
							text := qp.editor.Text()
							if err := parseOnly(ctx, pool, text); err != nil {
								t.Fatalf("%s: Query on %s does not parse: %v\n%s", what, r[0], err, text)
							}
							var n int
							rs, err := pool.QueryContext(ctx, text)
							if err == nil {
								for rs.Next() {
									n++
								}
								err = rs.Err()
								rs.Close()
							}
							if err != nil {
								// It parsed, so the server failed reading the file (e.g. Msg 19785 on a UTF-16 CSV).
								t.Logf("%s: Query on %s parsed, file unreadable: %v\n%s", what, r[0], err, text)
							} else {
								t.Logf("%s: Query on %s read %d rows:\n%s", what, r[0], n, text)
							}
							a.closePanelAt(a.panels.Count() - 1)
							queried = true
							break
						}
						if folder < 0 && len(r) > 1 && r[1] == detailFolderValue {
							folder = i
						}
					}
					if queried || folder < 0 {
						break
					}
					name := rows()[folder][0]
					if !browser.enterExtFolder(a, folder) {
						t.Fatalf("%s: Enter on folder %s did not drill", what, name)
					}
					wait(what + "/" + name)
					if browser.extDir == "" {
						t.Fatalf("%s: drilling into %s left extDir empty: %v", what, name, rows())
					}
					t.Logf("%s: %s/ has %d entries", what, name, len(rows()))
				}
				if !queried {
					t.Logf("%s: no file with a Query within four levels", what)
				}
				// /.. climbs back to the Location.
				for browser.extDir != "" {
					browser.extUp(a)
					wait(what + " /..")
				}
				if got := rows(); len(got) != len(listing) {
					t.Errorf("%s: back at the Location %d entries, want %d", what, len(got), len(listing))
				}
			}
			t.Logf("%d listing sources checked of %v", checked, labelsOfNodes(sources))
		})
	}
}

// LOCATION = '|' of a CREATE EXTERNAL DATA SOURCE lists the workspace's
// Lakehouses by name, each committing a GUID https root, and the statement
// parses (PARSEONLY checks syntax, not the URL). Read-only, but with
// -live-onelake-write, which reads a file through a data source at the root
// (liveReadThroughLakehouse).
//
//	go test -tags livedb ./internal/tui -run TestLiveLakehouseLocation -v -live-onelake-profile Daily [-live-onelake-write]
func TestLiveLakehouseLocation(t *testing.T) {
	if *liveOneLakeProfile == "" {
		t.Skip("no -live-onelake-profile")
	}
	cfg, err := readLiveIndexKeysConfig()
	if err != nil {
		t.Fatal(err)
	}
	opts, err := cfg.ProfileByName(*liveOneLakeProfile)
	if err != nil {
		t.Fatal(err)
	}
	opts.Database = strings.Split(*liveOneLakeDBs, ",")[0]
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	sc, err := db.Connect(ctx, opts, db.RoleExplorer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sc.Close)
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.conn, qp.database = addTestConnOf(a, sc), opts.Database
	const head = "CREATE EXTERNAL DATA SOURCE gossms_live_lh WITH (LOCATION = '"
	lines, row, col := linesAndCursor(t, head+"|')")
	key := sysCompletionInventoryKey(sc.Opts)
	qp.sqlCompletionCandidates(completionReq(lines, row, col))
	drainUntil(t, a, func() bool { d := a.completion.lakehouses[key]; return d != nil && !d.loading }, "the Lakehouse list")
	if err := a.completion.lakehouses[key].err; err != nil {
		t.Fatal(err)
	}
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !slices.Contains(labels(items), opts.Database) {
		t.Fatalf("%s not among %v", opts.Database, labels(items))
	}
	for _, it := range items {
		if strings.Contains(it.Label, "/") || !strings.HasPrefix(it.Text, "https://") || strings.HasSuffix(it.Text, "/Files") {
			t.Errorf("%s inserts %q", it.Label, it.Text)
		}
	}
	text := head + items[0].Text + "')"
	if err := parseOnly(ctx, sc.Server.DB(), text); err != nil {
		t.Errorf("%s: %v", text, err)
	}
	t.Logf("%d Lakehouses: %v; parsed %s", len(items), labels(items), text)
	if *liveOneLakeWrite {
		liveReadThroughLakehouse(ctx, t, sc, items[slices.IndexFunc(items, func(it editor.CompletionItem) bool { return it.Label == opts.Database })].Text)
	}
}

// liveReadThroughLakehouse creates a data source at root, reads the
// Lakehouse's first Parquet or CSV file under Files through it with
// OPENROWSET(BULK '/Files/…'), and drops it.
func liveReadThroughLakehouse(ctx context.Context, t *testing.T, sc *db.ServerConn, root string) {
	cred, err := oneLakeCredential(ctx, sc)
	if err != nil || cred == nil {
		t.Fatalf("no OneLake identity: %v", err)
	}
	ws, lh := path.Split(root)
	fs, err := filesystem.NewClient(strings.TrimSuffix(ws, "/"), cred, nil)
	if err != nil {
		t.Fatal(err)
	}
	var file, format string
	pager := fs.NewListPathsPager(true, &filesystem.ListPathsOptions{Prefix: to.Ptr(lh + "/Files")})
	for file == "" && pager.More() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range page.Paths {
			name := strings.ToLower(*p.Name)
			// Spark writes x.parquet as a folder of part files.
			if p.IsDirectory != nil && *p.IsDirectory {
				continue
			}
			if strings.HasSuffix(name, ".parquet") || strings.HasSuffix(name, ".csv") {
				file, format = strings.TrimPrefix(*p.Name, lh), strings.ToUpper(path.Ext(name)[1:])
				break
			}
		}
	}
	if file == "" {
		t.Skipf("no Parquet or CSV file under %s/Files", root)
	}
	pool := sc.Server.DB()
	name := fmt.Sprintf("gossms_live_lh_%d", time.Now().UnixNano())
	if _, err := pool.ExecContext(ctx, "CREATE EXTERNAL DATA SOURCE "+name+" WITH (LOCATION = '"+root+"')"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.ExecContext(context.Background(), "DROP EXTERNAL DATA SOURCE "+name); err != nil {
			t.Errorf("drop %s: %v", name, err)
		}
		var n int
		if err := pool.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM sys.external_data_sources WHERE name = @p1", name).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s left behind (%d, %v)", name, n, err)
		}
	})
	q := fmt.Sprintf("SELECT TOP 1 * FROM OPENROWSET(BULK '%s', DATA_SOURCE = '%s', FORMAT = '%s') AS r", file, name, format)
	rows, err := pool.QueryContext(ctx, q)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	got := rows.Next()
	if err := rows.Err(); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	t.Logf("%s through %s (%s): %d columns, a row: %v", file, name, root, len(cols), got)
}
