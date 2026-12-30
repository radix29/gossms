package tui

import (
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/tuikit/controls/editor"
)

// reloadPanel is a panel on a testdb whose cached catalog holds Customers and
// Orders and was read before the panel opened; the server now has nothing, or
// refuses. catalogs and names count the reads of the catalog and of the roles.
func reloadPanel(t *testing.T, refuse *atomic.Bool) (qp *QueryPanel, inv *completionInventory, catalogs, names *atomic.Int32) {
	t.Helper()
	catalogs, names = new(atomic.Int32), new(atomic.Int32)
	f := gosmotest.New(t)
	srv := f.Server()
	empty := gosmotest.Set{Columns: []string{"unused"}}
	f.OnFunc(func(q gosmotest.Query) bool {
		return strings.Contains(q.Text, "o.type IN ('U','V')") && !strings.Contains(q.Text, "i.type")
	},
		func(q gosmotest.Query) gosmotest.Result {
			catalogs.Add(1)
			if refuse.Load() {
				return gosmotest.Fail(errors.New("refused"))(q)
			}
			return gosmotest.Sets(empty, empty, empty, empty, empty, empty)(q)
		})
	f.OnFunc(func(q gosmotest.Query) bool { return strings.Contains(q.Text, "sys.database_principals") },
		func(q gosmotest.Query) gosmotest.Result {
			names.Add(1)
			return gosmotest.Fail(errors.New("refused"))(q)
		})
	f.OnFunc(func(gosmotest.Query) bool { return true }, gosmotest.Fail(errors.New("optional metadata unavailable")))
	qp = newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.conn.Server = srv
	qp.app.panels.AddPanel(qp)
	inv = qp.currentInventory()
	inv.loadedAt = qp.openedAt.Add(-time.Minute)
	return qp, inv, catalogs, names
}

func typeSQL(qp *QueryPanel, text string) {
	for _, r := range text {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
}

// settleApp runs what is posted for long enough for a loop to show itself.
func settleApp(a *App) {
	for range 60 {
		a.drainPending()
		time.Sleep(time.Millisecond)
	}
}

// A catalog older than the editor is read again once, answering meanwhile.
func TestCompletionReloadsForANewerEditor(t *testing.T) {
	qp, inv, catalogs, _ := reloadPanel(t, new(atomic.Bool))
	ask := func() []editor.CompletionItem {
		lines, row, col := linesAndCursor(t, "SELECT * FROM |")
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		return items
	}
	readNames(qp, "SELECT 1 FROM Nowhere")
	inv.setTableNames([]gosmo.CatalogName{{Schema: "dbo", Name: "Orders"}})
	if got := unknownIn(qp); got != nil {
		t.Errorf("a list older than the editor marked %q", got)
	}
	items := ask()
	if !inv.reloading || !containsLabel(items, "dbo.Customers") || slices.ContainsFunc(items, func(i editor.CompletionItem) bool { return i.Placeholder }) {
		t.Fatalf("reloading %v, items %v; want the old tables while it reloads", inv.reloading, labels(items))
	}
	drainUntil(t, qp.app, func() bool { return !inv.reloading }, "the reload")
	if items := ask(); containsLabel(items, "dbo.Customers") {
		t.Errorf("items %v: still the old catalog", labels(items))
	}
	settleApp(qp.app)
	if n := catalogs.Load(); n != 1 || inv.reloading {
		t.Errorf("%d catalog reads, want one", n)
	}
	// An editor opened before the read does not start another.
	qp.openedAt = qp.openedAt.Add(-time.Hour)
	if ask(); inv.reloading {
		t.Error("reloaded for an editor older than the catalog")
	}
}

// A reload that fails with the popup open is one attempt: the next keystroke
// tries again, the refresh its own failure causes does not.
//
// Mutation check: drop landing from completionReloadDue and this fails.
func TestCompletionFailedReloadDoesNotRepeat(t *testing.T) {
	var refuse atomic.Bool
	refuse.Store(true)
	qp, inv, catalogs, _ := reloadPanel(t, &refuse)
	typeSQL(qp, "SELECT * FROM C")
	if !qp.editor.OverlayActive() {
		t.Fatal("no popup")
	}
	settleApp(qp.app) // the keystrokes' own attempts
	before := catalogs.Load()
	if before == 0 || inv.reloadErr == nil || inv.err != nil {
		t.Fatalf("%d reads, reloadErr %v, err %v", before, inv.reloadErr, inv.err)
	}
	typeSQL(qp, "u")
	settleApp(qp.app)
	if n := catalogs.Load() - before; n != 1 {
		t.Errorf("a keystroke made %d attempts, want 1", n)
	}
	if !qp.editor.OverlayActive() || !containsLabel(qpItems(t, qp, "SELECT * FROM Cu|"), "dbo.Customers") {
		t.Error("the failure took the old list away")
	}
	settleApp(qp.app)

	refuse.Store(false)
	typeSQL(qp, "s")
	drainUntil(t, qp.app, func() bool { return inv.reloadErr == nil && !inv.reloading }, "the retry")
	if inv.olderThan(qp.openedAt) {
		t.Error("a reload that succeeded left the catalog stale")
	}
}

func qpItems(t *testing.T, qp *QueryPanel, marked string) []editor.CompletionItem {
	t.Helper()
	lines, row, col := linesAndCursor(t, marked)
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	return items
}

// Ctrl+R keeps the old catalog on show too, failing or not.
func TestCompletionRefreshKeepsTheCatalog(t *testing.T) {
	var refuse atomic.Bool
	refuse.Store(true)
	qp, inv, _, _ := reloadPanel(t, &refuse)
	inv.loadedAt = qp.openedAt.Add(time.Minute)
	qp.app.refreshCompletionInventory(qp.conn, qp.database)
	for _, when := range []string{"while it reloads", "after it failed"} {
		if !containsLabel(qpItems(t, qp, "SELECT * FROM |"), "dbo.Customers") {
			t.Errorf("no tables %s", when)
		}
		drainUntil(t, qp.app, func() bool { return !inv.reloading }, "the refresh")
	}
	if !strings.Contains(qp.app.statusText, "not refreshed for testdb") {
		t.Errorf("status %q", qp.app.statusText)
	}
}

// The database list and the names only DDL takes follow the same rule; the
// permission vocabulary is the server's own and is not read again.
func TestCompletionNamesReloadForANewerEditor(t *testing.T) {
	qp, _, _, names := reloadPanel(t, new(atomic.Bool))
	a, old := qp.app, qp.openedAt.Add(-time.Minute)
	dir := a.completion.directories[sysCompletionInventoryKey(qp.conn.Opts)]
	dir.loadedAt = old
	roles := &securityInventory{kind: "ROLE", database: "testdb", names: []securityName{{class: "ROLE", name: "clerks"}}}
	roles.loadedAt = old
	perms := &securityInventory{kind: "permissions"}
	perms.loadedAt = old
	a.completion.security[securityInventoryKey(qp.conn, "testdb", "ROLE")] = roles
	a.completion.security[securityInventoryKey(qp.conn, "", "permissions")] = perms

	if d := a.ensureCompletionDirectory(qp.conn, qp.openedAt); !d.reloading || d.loading {
		t.Errorf("database list: reloading %v, loading %v", d.reloading, d.loading)
	}
	if got, loading := qp.securityNames("ROLE"); !roles.reloading || loading || len(got) != 1 {
		t.Errorf("roles: reloading %v, loading %v, %v", roles.reloading, loading, got)
	}
	if a.ensureSecurityInventory(qp.conn, "", "permissions", qp.openedAt); perms.reloading {
		t.Error("the permissions were read again")
	}
	drainUntil(t, a, func() bool { return !roles.reloading && !dir.reloading }, "the reloads")
	if _, ok := dir.byName.Get("testdb"); !ok || len(roles.names) != 1 || names.Load() == 0 {
		t.Errorf("a failed reload lost the old names: %v, %d reads", roles.names, names.Load())
	}
}
