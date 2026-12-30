//go:build livedb

package tui

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/radix29/gossms/internal/db"
)

var (
	liveOneLakeProfile = flag.String("live-onelake-profile", "", "saved Fabric DW profile for the live OneLake Files test")
	liveOneLakeDBs     = flag.String("live-onelake-dbs", "OpenRowsetLakehouse", "comma-separated SQL analytics endpoints to check (Files lists)")
	liveOneLakeDWs     = flag.String("live-onelake-dws", "AiFunctionsDW", "comma-separated warehouses to check (Files says not accessible)")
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
