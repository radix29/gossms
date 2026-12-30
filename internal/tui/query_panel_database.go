package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/controls"
)

// onExplorerConnection reports whether p is connected under the same identity
// (server, login, auth) as Object Explorer's sc, so a database node of sc
// names a database p could be in. Identity, not pointer: a query panel opens
// its own connection from the same options. A nil p is never on it.
func (p *QueryPanel) onExplorerConnection(sc *db.ServerConn) bool {
	return p != nil && p.connected() && sc != nil &&
		p.conn.Opts.IdentityKey() == sc.Opts.IdentityKey()
}

// activeDatabase reports whether the database name on Object Explorer's
// connection sc is p's current database: the one row draws emphasized.
func activeDatabase(p *QueryPanel, sc *db.ServerConn, name string) bool {
	return p.onExplorerConnection(sc) && p.database == name
}

// databaseChangeRequiresConnection reports whether the engine behind info
// cannot switch databases with USE (Azure SQL Database and Synapse): there a
// database change means a new connection, so Use Database stays disabled.
func databaseChangeRequiresConnection(info *gosmo.ServerInfo) bool {
	return info.IsDatabaseScoped() || info != nil && info.EngineEdition == gosmo.EngineAzureSynapse
}

// canChangeDatabase reports whether p's session can switch databases with USE
// now: connected, idle, and on an engine that allows it.
func (p *QueryPanel) canChangeDatabase() bool {
	return p.connected() && p.connectingTo == "" && !p.executing && p.conn.Server != nil &&
		!databaseChangeRequiresConnection(p.conn.Server.Info())
}

// canUseDatabase reports whether Use Database on node can run in p now: p can
// change databases on sc's identity and open, and node is an online database
// other than p's current one.
func (p *QueryPanel) canUseDatabase(sc *db.ServerConn, node *explorerNode) bool {
	return p.onExplorerConnection(sc) && p.canChangeDatabase() && sc.IsOpen() &&
		!node.data.IsOffline && node.data.DBName != "" && p.database != node.data.DBName
}

// useDatabaseMenuItem is a database node's Use Database context-menu item: it
// switches the active query panel to node's database, disabled while that is
// already the panel's database. It has no Checked mark: a toggle reserves a
// mark column for every row of the menu, indenting the whole database menu.
func (a *App) useDatabaseMenuItem(sc *db.ServerConn, node *explorerNode) controls.MenuItem {
	return controls.MenuItem{
		Label: "Use Database",
		Enabled: func() bool {
			return a.activeQueryPanel().canUseDatabase(sc, node)
		},
		Note: "Changing databases requires a new connection on this engine.",
		NoteWhen: func() bool {
			return sc != nil && sc.Server != nil && !sc.Server.Info().IsDatabaseScoped() &&
				databaseChangeRequiresConnection(sc.Server.Info())
		},
		Action: func() {
			p := a.activeQueryPanel()
			if !p.canUseDatabase(sc, node) {
				a.setStatus("Database context cannot be changed for the active query panel")
				return
			}
			p.changeDatabase(node.data.DBName)
		},
	}
}

// changeDatabase runs USE database on p's session and takes the database the
// server reports afterwards as p's, reporting a failure in an alert.
func (p *QueryPanel) changeDatabase(database string) {
	p.editor.CloseCompletion()
	p.launchSession("changing the query database", fmt.Sprintf("Changing database to %s...", database), nil,
		func(ctx context.Context, sess *query.Session) *query.Result {
			ctx, cancel := context.WithTimeout(ctx, serverWriteTimeout)
			defer cancel()
			return sess.Execute(ctx, "USE "+gosmo.QuoteName(database)+";")
		},
		func(res *query.Result, cancelled bool) {
			if res.SessionLost {
				return
			}
			if res.Database != "" {
				p.database = res.Database
			} else if !res.HasErrors() && !cancelled {
				// USE succeeded even if its post-run state read was unavailable.
				p.database = database
			}
			switch {
			case cancelled:
				p.app.setStatus("Database change cancelled")
			case res.HasErrors():
				var errors []string
				for _, msg := range res.Messages {
					if msg.IsError {
						errors = append(errors, msg.Text)
					}
				}
				p.app.setStatus("Could not change database")
				p.app.alertDialog().ShowAlert("Change Database", strings.Join(errors, "\n"))
			default:
				p.app.setStatus(fmt.Sprintf("Current database: %s", p.database))
			}
		})
}

// openDatabasePicker shows the current database and the server+login's shared
// database list (completionDirectory, loaded at connect). A list not yet read
// shows a disabled "Loading..." row; the next open shows it, and a failed read
// is retried.
func (p *QueryPanel) openDatabasePicker() {
	if !p.canChangeDatabase() {
		return
	}
	if dir := p.app.ensureCompletionDirectory(p.conn, p.openedAt); !dir.loading && dir.byName == nil {
		p.app.refreshCompletionDirectory(p.conn)
	}
	anchor := p.connectionHeader.ActionRect()
	p.app.contextMenu.Show(anchor.X, anchor.Bottom(), p.databaseChoiceItems())
}

// databaseChoiceItems lists the current database first, then every other
// online database by name, or "Loading..." until that list is read. Choosing
// one runs USE, the current one included: its state read corrects a stale header.
func (p *QueryPanel) databaseChoiceItems() []controls.MenuItem {
	var others []string
	dir := p.app.completion.directories[sysCompletionInventoryKey(p.conn.Opts)]
	if dir != nil {
		for e := range dir.byName.Values() {
			if e.state == gosmo.DatabaseOnline && !gosmo.SameName(serverCollation(p.conn), p.database, e.name) {
				others = append(others, e.name)
			}
		}
	}
	slices.SortFunc(others, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	names := append([]string{p.database}, others...)
	items := controls.ChoiceItems(names, p.database, func(name string) string { return name }, p.changeDatabase)
	for i := range items {
		items[i].Enabled = p.canChangeDatabase
	}
	if dir == nil || dir.loading {
		items = append(items, controls.MenuItem{Label: "Loading...", Enabled: func() bool { return false }})
	}
	return items
}
