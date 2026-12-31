package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// ---------------------------------------------------------------------------
// A Lakehouse as an external data source's LOCATION, on Fabric DW: in
// CREATE EXTERNAL DATA SOURCE s WITH (LOCATION = '|') the popup lists the
// workspace's Lakehouses by name, and the one committed writes its OneLake
// root by GUIDs (fabricLakehouse). The list is read once per server+login, on
// first use, and again after a Refresh of External Data Sources or the server
// in Object Explorer, or Ctrl+R; a failure stays until then. Add Lakehouse
// (add_lakehouse_dialog.go) lists the same directory.
// ---------------------------------------------------------------------------

// lakehouseDirectory is one server+login's Lakehouses.
type lakehouseDirectory struct {
	loading bool
	err     error
	list    []fabricLakehouse
	load    latest
}

// purgeLakehouseCompletion drops serverKey's Lakehouse list, stopping its load,
// so the next lookup reads it afresh; a popup waiting on that load asks again.
func (a *App) purgeLakehouseCompletion(serverKey string) {
	if d, ok := a.completion.lakehouses[serverKey]; ok {
		d.load.Abandon()
		delete(a.completion.lakehouses, serverKey)
		a.refreshSysCompletionPopups(serverKey)
	}
	if dlg := a.waitingAddLakehouse(serverKey); dlg != nil {
		dlg.fill()
	}
}

// waitingAddLakehouse is the open Add Lakehouse dialog on serverKey, if any.
func (a *App) waitingAddLakehouse(serverKey string) *AddLakehouseDialog {
	dlg, ok := builtDialog[*AddLakehouseDialog](a)
	if !ok || !dlg.Visible() || dlg.sc == nil || sysCompletionInventoryKey(dlg.sc.Opts) != serverKey {
		return nil
	}
	return dlg
}

// lakehousesSettled hands serverKey's finished load (nil: evicted) to an open
// Add Lakehouse dialog waiting on it. An eviction of a load another
// connection started — closed mid-fetch, say a query tab's — refills the
// dialog on its own connection; one of the dialog's own load ends it.
func (a *App) lakehousesSettled(serverKey string, from *db.ServerConn, d *lakehouseDirectory) {
	dlg := a.waitingAddLakehouse(serverKey)
	switch {
	case dlg == nil:
	case d == nil && dlg.sc != from && dlg.sc.IsOpen():
		dlg.fill()
	default:
		dlg.settled(d)
	}
}

// ensureLakehouses returns sc's Lakehouse list, starting its load if there is
// no entry.
func (a *App) ensureLakehouses(sc *db.ServerConn) *lakehouseDirectory {
	key := sysCompletionInventoryKey(sc.Opts)
	if d, ok := a.completion.lakehouses[key]; ok {
		return d
	}
	d := &lakehouseDirectory{loading: true}
	if a.completion.lakehouses == nil {
		a.completion.lakehouses = make(map[string]*lakehouseDirectory)
	}
	a.completion.lakehouses[key] = d
	startCompletionLoad(a, sc, completionLoad[[]fabricLakehouse]{
		what: "loading the autocomplete Lakehouse list", timeout: oneLakeResolveTimeout, load: &d.load,
		owned: func() bool { return a.completion.lakehouses[key] == d },
		evict: func() {
			delete(a.completion.lakehouses, key)
			a.lakehousesSettled(key, sc, nil)
		},
		fetch: func(ctx context.Context) ([]fabricLakehouse, error) { return connLakehouses(ctx, sc) },
		apply: func(list []fabricLakehouse, err error) {
			d.loading, d.list, d.err = false, list, err
			a.lakehousesSettled(key, sc, d)
			switch {
			case errors.Is(err, errNoOneLakeIdentity):
				a.setStatus("Autocomplete Lakehouse list unavailable: " + err.Error())
			case err != nil:
				a.setStatus(fmt.Sprintf("Autocomplete Lakehouse list unavailable: %v (Refresh in Object Explorer or Ctrl+R retries)", err))
			}
		},
	})
	return d
}

// lakehouseLocation reports whether tokens[name] is the LOCATION at the top of
// the parenthesis a CREATE EXTERNAL DATA SOURCE's WITH opens after its name.
func lakehouseLocation(tokens []sqlparse.Token, name int) bool {
	j := enclosingParen(tokens, name)
	return keywordIs(tokens[name], "LOCATION") && j >= 6 && keywordIs(tokens[j-1], "WITH") &&
		keywordIs(tokens[j-3], "SOURCE") && keywordIs(tokens[j-4], "DATA") &&
		keywordIs(tokens[j-5], "EXTERNAL") && keywordIs(tokens[j-6], "CREATE")
}

// lakehouseCandidates are the Lakehouses whose names start with what is typed
// in the literal, on Fabric DW only.
func (p *QueryPanel) lakehouseCandidates(pos *completionPosition) []editor.CompletionItem {
	if !p.conn.IsFabricDW() {
		return nil
	}
	d := p.app.ensureLakehouses(p.conn)
	if d.loading {
		return []editor.CompletionItem{loadingCompletionItem}
	}
	var items []editor.CompletionItem
	prefix := strings.ToLower(pos.prefix)
	for _, lh := range d.list {
		if strings.HasPrefix(strings.ToLower(lh.Name), prefix) {
			items = append(items, editor.CompletionItem{Text: lh.Root, Label: lh.Name})
		}
	}
	return items
}
