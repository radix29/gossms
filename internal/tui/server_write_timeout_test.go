package tui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/radix29/gossms/internal/db"
)

// TestServerWriteContextOutlivesAFolderRead.
//
// Object Explorer's Delete, Rename and Move-to-schema, the database
// online/offline toggle, the Agent enable/delete/start/stop actions and every
// Always On operation used to share childFetchTimeout with every read in the
// package, and 30s is a folder listing's budget, not a write's. A drop or
// rename waits on locks another session holds; SET OFFLINE WITH ROLLBACK
// IMMEDIATE waits for everything it killed to roll back; SET ONLINE waits for
// recovery; a failover waits for the target to catch up. Minutes, routinely. On
// the read budget the statement was abandoned mid-flight, and gosmo's MULTI_USER
// repair then ran on a context that had already expired.
//
// Asserted as a deadline rather than by comparing the two constants, because
// the mutant worth killing is serverWriteContext quietly going back to
// childFetchTimeout — which leaves serverWriteTimeout declared and unused, and
// a constants-only comparison still passing.
func TestServerWriteContextOutlivesAFolderRead(t *testing.T) {
	if serverWriteTimeout <= childFetchTimeout {
		t.Fatalf("serverWriteTimeout is %v, not longer than childFetchTimeout's %v", serverWriteTimeout, childFetchTimeout)
	}

	// A connection without a Server: gosmo's Server.Context() is Background
	// for a nil Server, so the budget can be measured without one.
	ctx, cancel := serverWriteContext(&db.ServerConn{})
	defer cancel()

	deadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("serverWriteContext returned a context with no deadline; a dead connection would leave the status line pending forever")
	}
	got := time.Until(deadline)
	if got <= childFetchTimeout {
		t.Errorf("serverWriteContext's budget is %v, no more than the read timeout %v — a write is not a read", got, childFetchTimeout)
	}
	if delta := serverWriteTimeout - got; delta < 0 || delta > time.Second {
		t.Errorf("serverWriteContext's budget is %v, want serverWriteTimeout (%v)", got, serverWriteTimeout)
	}
}

// readTimeoutSites is every reference to childFetchTimeout the package is meant
// to have, by file. The declaration itself counts as one, which is why
// app_explorer_data.go is one higher than its two reads.
//
// Every entry is a *read*. Writes go
// through serverWriteContext, and nothing at run time tells the two budgets
// apart: the wrong one only shows as a write abandoned part-done, against a
// server slow enough to reach it. The habit that put the read's timeout on the
// writes is a keystroke away from returning on the next action added, and
// several of these files hold reads and writes side by side.
//
// So: a new read raises its file's number here, on purpose and in the same
// commit. A new write does not appear here at all — it wants
// serverWriteContext.
//
// restore_dialog_ops.go had a seventh, the dialog's own SET MULTI_USER after a
// failed restore, deliberately on the short budget. The repair is gosmo's now
// (RestoreOptions.CloseExistingConnections), on gosmo's own 10s.
var readTimeoutSites = map[string]int{
	// Which delete applies, read before the question is asked.
	"ag_delete.go":       1,
	"alwayson_menu.go":   2,
	"app_connections.go": 1,
	// 4: includes refreshStateLabel, the Resource Governor and Database Mail
	// nodes' label re-reads.
	"app_explorer_data.go": 4,
	// 3: the database list, the default backup directory the destination
	// is generated in — see BackupDialog.loadDefaultPaths — and the server's
	// "backup compression default" (loadCompressionDefault).
	"backup_dialog.go": 3,
	// Start Backup's xp_fileexist probe of the destination (checkDestThen).
	"backup_dialog_actions.go": 1,
	// Re-reading a Query Store query's text for "Show Value" — see
	// DetailBrowser.showQueryStoreValue.
	"detail_browser.go":          1,
	"detail_browser_backfill.go": 1,
	// 2: the Databases folder's list-and-backfill loader, and one database's
	// own properties-plus-disk-usage fetch.
	"detail_browser_databases.go":    2,
	"detail_browser_dependencies.go": 1,
	// A storage folder listing's half of the node-detail budget.
	"detail_browser_external.go": 1,
	"detail_browser_logins.go":   1,
	// 2: a schema group's narrowed folder listing, a grouped folder's schema counts.
	"detail_browser_group_schema.go": 2,
	// The node-detail fetch — see DetailBrowser.fetch.
	"detail_browser_runs.go":        1,
	"detail_browser_schema.go":      1,
	"detail_browser_server.go":      1,
	"detail_browser_snapshots.go":   1,
	"detail_browser_tables.go":      1,
	"detail_browser_object_pane.go": 2,
	"detail_browser_principal.go":   1,
	// A group node's Refresh re-reading its role.
	"explorer_alwayson.go": 1,
	// A database node's Refresh re-reading its state.
	"explorer_databases.go":        1,
	"explorer_listings.go":         1,
	"explorer_listings_details.go": 1,
	"explorer_object_actions.go":   1,
	// 3: the index read before each cascade action, the check for a
	// population after one that may start it, and each read of a followed
	// population.
	"fulltext_index_ops.go": 3,
	"policy_export.go":      1, // reads the policy to export; the file write has none
	"properties_dialog.go":  1,
	// The folders to move to, and a project's versions.
	"explorer_ssis.go":       1,
	"ssis_job_step.go":       1,
	"ssis_object_dialogs.go": 1,
	// The default data and log directories — RestoreDialog.loadDefaultPaths.
	"restore_dialog_files.go": 1,
	"restore_dialog_ops.go":   6,
	"scripting.go":            1,
	// The Objects page's checklist.
	"generate_scripts_dialog.go": 1,
}

// TestOnlyReadsUseTheReadTimeout pins readTimeoutSites against the package.
func TestOnlyReadsUseTheReadTimeout(t *testing.T) {
	got := map[string]int{}
	fset := token.NewFileSet()

	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("listing the package: %v", err)
	}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parsing %s: %v", name, err)
		}
		// Identifiers inside comments are not in the AST, so the doc comments
		// naming childFetchTimeout don't count — only real references do.
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Name == "childFetchTimeout" {
				got[name]++
			}
			return true
		})
	}

	for name, want := range readTimeoutSites {
		if _, err := os.Stat(name); err != nil {
			t.Errorf("readTimeoutSites names %s, which no longer exists", name)
			continue
		}
		if got[name] != want {
			t.Errorf("%s references childFetchTimeout %d times, want %d\n"+
				"a new write wants serverWriteContext; a new read wants this number raised on purpose",
				name, got[name], want)
		}
	}
	for name, n := range got {
		if _, ok := readTimeoutSites[name]; !ok {
			t.Errorf("%s references childFetchTimeout %d times and is not in readTimeoutSites\n"+
				"if that is a write it wants serverWriteContext; if it is a read, add the file here",
				name, n)
		}
	}
}
