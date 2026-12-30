package tui

import (
	"errors"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
)

// loadServerChildren returns a connected server's top-level folders: Databases,
// Security, Server Objects (linked servers), Replication, Always On High
// Availability, Management (the SQL Server logs), Integration Services Catalogs,
// and SQL Server Agent — the last four siblings of Databases rather than nested
// under Server Objects, in SSMS's own top-level order. A static, no-query loader (unlike loadDatabasesChildren
// etc.) so it stays safe to call directly in tests; the Agent node's " (Stopped)"
// label suffix is filled in by a follow-up async check — see
// refreshAgentRootLabel in app_explorer_data.go. The Always On folder is listed
// on supported engines, as in SSMS: whether the instance has Always On enabled is a
// query, and the answer belongs in the folder's own expansion
// (loadAlwaysOnChildren), not in whether it appears.
//
// Engine support is read from cached metadata, so this loader issues no query.
func loadServerChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	features := explorerSupport(l.sc)
	out := l.folders("",
		explorerFolder{"Databases", NodeDatabases, 0},
		explorerFolder{"Security", NodeSecurity, 0},
	)
	if features&oeServerObjectFeatures != 0 {
		out = append(out, l.node("Server Objects", NodeServerObjects, "", "", ""))
	}
	if features.has(oeReplication) {
		out = append(out, l.node("Replication", NodeReplication, "", "", ""))
	}
	out = append(out, l.folders("", explorerFolder{alwaysOnRootLabel, NodeAlwaysOn, oeAlwaysOn})...)
	if features&oeManagementFeatures != 0 {
		out = append(out, l.node("Management", NodeManagement, "", "", ""))
	}
	return append(out, l.folders("",
		explorerFolder{ssisRootLabel, NodeSSISCatalogs, oeSSISCatalogs},
		explorerFolder{agentRootLabel, NodeAgentJobs, oeAgent},
	)...), nil
}

// agentRootLabel is the "SQL Server Agent" node's base label — the literal
// string refreshAgentRootLabel matches against when appending " (Stopped)"
// so the two stay in sync.
const agentRootLabel = "SQL Server Agent"

// loadDatabasesChildren lists user databases, with a "System Databases" folder
// listed first if the server has any, then "Database Snapshots" — matching SSMS. A
// database that belongs to an availability group carries its synchronization state
// in the label, the same way the Availability Databases folder writes it; see
// agLocalDatabaseStates for why the state shown here is the local replica's alone.
//
// A snapshot is an ordinary row in sys.databases, so it comes back from Databases
// with the user databases and has to be excluded here or it appears twice.
// Database.IsSnapshot answers from the source_database_id the listing already
// read, so the exclusion costs no second query. The Detail Browser's Databases
// list makes the same exclusion (see loadDatabasesFolderDetails): the two panes
// describe the same folder.
//
// The Database Snapshots folder is listed whether or not the server has any,
// unlike System Databases: it is where New Snapshot lives, so a server with no
// snapshots is exactly the server that needs to reach it. An Azure engine edition
// is the exception — see below.
//
// The read is readDatabaseListing's, which the Detail Browser's Databases list
// shares (see explorer_listings_databases.go); this loader is the fallback the
// shared gateway uses when no shared listing is available.
func loadDatabasesChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	records, err := databasesListing(l.ctx, l.sc, node.data)
	if err != nil {
		return nil, err
	}
	children := records.children()
	records.decorateChildren(l.ctx, children)
	return children, nil
}

func databasesSubfolders(l loaderCtx, hasSystem bool) []*explorerNode {
	folders := []*explorerNode{}
	if hasSystem {
		folders = append(folders, l.node("System Databases", NodeSystemDatabases, "", "", ""))
	}
	// Not on an Azure engine edition: CREATE DATABASE ... AS SNAPSHOT OF is
	// not implemented there at all, so the folder could only ever be empty
	// and the New Snapshot item inside it is already edition-gated.
	if !serverIsAzure(l.sc) {
		folders = append(folders, l.node("Database Snapshots", NodeDatabaseSnapshots, "", "", ""))
	}
	return folders
}

// loadDatabaseSnapshotsChildren lists the server's database snapshots. The
// label is the snapshot's own name, as SSMS writes it; which database it was
// taken of is in the detail pane and on its Properties dialog, since two
// snapshots of the same source differ only by name.
//
// A snapshot node is a database node in every other respect — DBName is the
// snapshot's own name — so its contents are browsable the way any other
// database's are; see loadDatabaseSnapshotChildren for the folders it gets.
func loadDatabaseSnapshotsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return listChildren(
		func() ([]*gosmo.DatabaseSnapshot, error) { return l.sc.Server.DatabaseSnapshots(l.ctx) },
		func(s *gosmo.DatabaseSnapshot) *explorerNode {
			n := l.node(s.Name, NodeDatabaseSnapshot, "", s.Name, s.Name)
			n.data.CreateDate = s.CreateDate
			n.data.IsOffline = s.State != gosmo.DatabaseOnline
			n.data.SourceDatabase = s.SourceDatabase
			return n
		})
}

// inSystemDatabases reports whether d belongs in the System Databases folder
// rather than among the user databases: the four built-ins and, as in SSMS, a
// Distributor's distribution database(s), whose nodes are IsSystem too.
// Database.IsSystem alone means the four built-ins, so the distribution
// database would otherwise be listed — and offered Delete, Detach and Rename —
// as a user database.
func inSystemDatabases(d *gosmo.Database) bool { return d.IsSystem() || d.IsDistributor }

// loadSystemDatabasesChildren lists master/tempdb/model/msdb and any
// distribution database (see inSystemDatabases).
func loadSystemDatabasesChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	dbs, err := l.sc.Server.Databases(l.ctx)
	if err != nil {
		return nil, err
	}
	var out []*explorerNode
	for _, d := range dbs {
		if inSystemDatabases(d) {
			n := l.node(d.Name, NodeDatabase, "", d.Name, d.Name)
			n.data.IsOffline = d.State != gosmo.DatabaseOnline
			n.data.DBState = d.State
			n.data.DBReadOnly = d.IsReadOnly
			n.data.CreateDate = d.CreateDate
			n.data.IsSystem = true
			n.data.IsDistributor = d.IsDistributor
			out = append(out, n)
		}
	}
	return out, nil
}

// loadDatabaseSnapshotChildren returns a snapshot's folders: the object families,
// and only those.
//
// Query Store, Storage and Security are absent. A snapshot is read-only by
// construction — no transaction log, no file to add, no recovery model — and each
// of those folders' menus leads to Database Properties pages that write: the files
// page, the recovery model, New User. The snapshot's own read-only Properties
// dialog is on its context menu instead (see database_snapshot_props.go).
//
// What is left is what a snapshot is *for*: reading the data as it was.
func loadDatabaseSnapshotChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	if node.data.IsOffline {
		return []*explorerNode{l.node("(Snapshot is not online)", NodeError, "", "", node.data.DBName)}, nil
	}
	dbName := node.data.DBName
	if !l.sc.DatabaseCapabilities(l.ctx, dbName).Accessible {
		if databaseGone(l, dbName) {
			return []*explorerNode{l.node("(Snapshot no longer exists)", NodeError, "", "", dbName)}, nil
		}
		return []*explorerNode{l.node(accessDeniedLabel+"CONNECT permission on this snapshot is required.",
			NodeError, "", "", dbName)}, nil
	}
	return []*explorerNode{
		l.node("Tables", NodeTables, "", "", dbName),
		l.node("Views", NodeViews, "", "", dbName),
		l.node("Programmability", NodeProgrammability, "", "", dbName),
	}, nil
}

// refreshDatabaseState is a database node's Refresh (ObjectExplorer.Reload):
// it re-reads the database's state, then reloads the node once. The node keeps
// the state its parent's listing read, so a database brought back ONLINE would
// otherwise keep its "(Database is offline)" leaf until the Databases folder
// is refreshed. A failed read reloads from the state the node had. A newer
// Refresh supersedes this one. Every Refresh drops the database's cached
// access answer, changed state or not: the tree's state can be as stale as
// the answer (a listing read just before the database went offline).
func (a *App) refreshDatabaseState(n *explorerNode) {
	sc := resolveConn(n)
	if sc == nil || sc.Server == nil || n.data.DBName == "" {
		a.explorer.reload(n, nil)
		return
	}
	name := n.data.DBName
	ctx, seq := n.stateLoad.BeginTimeout(sc.Server.Context(), childFetchTimeout)
	a.safegoRepair("refreshing the database state", func() { n.stateLoad.Done(seq) }, func() {
		d, err := sc.Server.DatabaseByName(ctx, name)
		a.postAndWake(func() {
			if !n.stateLoad.Done(seq) || n.Retired() {
				return
			}
			changed := err == nil && adoptDatabaseState(n, d)
			sc.ForgetDatabaseCapabilities(name)
			// The menu of a selected node reads the answer; a collapsed one
			// loads no children to ask it again.
			if a.explorer.Selected() == n {
				a.primeDatabaseCapabilities(n)
			}
			if err != nil {
				d = nil
			}
			a.detailBrowser.withDatabaseRow(n, d, func() {
				a.explorer.reload(n, func() {
					if changed {
						a.invalidateDatabaseParent(n)
					}
				})
			})
			if changed && !n.Expanded {
				// A collapsed node loads no children, whose arrival would
				// redraw its dimming.
				a.explorer.rebuild()
			}
		})
	})
}

// adoptDatabaseState writes a fresh sys.databases row's state onto a database
// or snapshot node and reports whether the state changed: ONLINE or not, or
// one known state for another (a node built without DBState has none to
// compare). The caller drops the database's cached access answer, which was
// probed in the old state, once per change: a second drop throws away the
// probe the first one started. The read-only flag is written but changes neither
// the children nor the dimming. RECOVERING is not adopted: it is transient,
// notably an AUTO_CLOSE database (the default on Express) waking because it
// was selected, and taking it would leave "(Database is offline)" behind.
func adoptDatabaseState(n *explorerNode, d *gosmo.Database) bool {
	if d.State == gosmo.DatabaseRecovering {
		return false
	}
	offline := d.State != gosmo.DatabaseOnline
	changed := offline != n.data.IsOffline
	n.data.IsOffline = offline
	// A snapshot node carries only IsOffline (loadDatabaseSnapshotsChildren).
	if n.data.Type == NodeDatabase {
		changed = changed || n.data.DBState != "" && n.data.DBState != d.State
		n.data.DBState, n.data.DBReadOnly = d.State, d.IsReadOnly
	}
	return changed
}

// invalidateDatabaseParent drops the parent folder's Details rows and shared
// listing, which carry a database's old state (and the Delete warning's
// offline flag).
func (a *App) invalidateDatabaseParent(n *explorerNode) {
	if p := n.Parent; p != nil {
		a.detailBrowser.Invalidate(a, p)
	}
}

// syncDatabaseState is the Details side of the same rule: a database's (or
// snapshot's) own Details read its fresh row, and a state that differs from
// the tree's is adopted there too, so both panes offer the same folders and
// the menu the same Bring Online or Take Offline. RECOVERING is not adopted
// (adoptDatabaseState). reasked reports that Details dropped the cached access
// answer after reading the row, so what is cached or being probed now is of the
// new state and stays; and an ONLINE row under an access-denied leaf (probed
// while the database recovered) is no longer evidence either: the tree's
// children load again too. A pending Refresh of the node wins: its state read reloads both
// panes when it lands.
func (a *App) syncDatabaseState(n *explorerNode, sc *db.ServerConn, d *gosmo.Database, reasked bool) {
	if n.Retired() || n.Parent == nil || !n.stateLoad.Idle() ||
		n.data.Type != NodeDatabase && n.data.Type != NodeDatabaseSnapshot {
		return
	}
	changed := adoptDatabaseState(n, d)
	if changed && !reasked {
		sc.ForgetDatabaseCapabilities(n.data.DBName)
	}
	if !changed && !reasked && (d.State != gosmo.DatabaseOnline || !showsAccessDenied(n)) {
		return
	}
	if changed {
		a.detailBrowser.batchInvalidations(a, func() { a.invalidateDatabaseParent(n) })
	}
	a.explorer.resetChildren(n)
	if !n.Expanded {
		a.explorer.rebuild()
	}
}

// showsAccessDenied reports a database or snapshot node whose only child is
// the access-denied leaf its loader installs.
func showsAccessDenied(n *explorerNode) bool {
	return len(n.Children) == 1 && n.Children[0].data.Type == NodeError &&
		strings.HasPrefix(n.Children[0].label, accessDeniedLabel)
}

// loadDatabaseChildren returns one database's object-family folders, or a
// single explanatory leaf if the database is offline. SQL Server can't run
// any metadata query against an offline database (USE fails outright), so
// the normal folder list would just let each of Tables/Views/.../Security
// expand into the same "cannot open database" error; this short-circuits
// to one clear leaf.
func loadDatabaseChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	accessible := true
	if !node.data.IsOffline {
		accessible = l.sc.DatabaseCapabilities(l.ctx, node.data.DBName).Accessible
	}
	if !accessible && databaseGone(l, node.data.DBName) {
		return []*explorerNode{l.node("(Database no longer exists)", NodeError, "", "", node.data.DBName)}, nil
	}
	return databaseChildren(l, node, accessible), nil
}

// databaseGone reports whether a database the access probe refused has left
// sys.databases since it was listed: HAS_DBACCESS answers a dropped database
// the way it answers one the login cannot open. Only a completed lookup that
// found no row counts; a failed one leaves the refusal standing.
func databaseGone(l loaderCtx, name string) bool {
	_, err := l.sc.Server.DatabaseByName(l.ctx, name)
	return errors.Is(err, gosmo.ErrNotFound)
}

// databaseChildren builds known folders without SQL; accessible comes from
// either the UI's cached answer or the background loader's completed probe.
func databaseChildren(l loaderCtx, node *explorerNode, accessible bool) []*explorerNode {
	if node.data.IsOffline {
		return []*explorerNode{l.node("(Database is offline)", NodeError, "", "", node.data.DBName)}
	}
	dbName := node.data.DBName
	// Same reasoning as the offline case one line up, for the same reason: SQL
	// Server lists a database the login cannot open, every folder below it
	// opens with a USE that fails, and the user gets one copy of Msg 916 per
	// folder instead of one answer. Accessible is only false when the server
	// itself said so — a probe that could not run leaves the folders in place.
	if !accessible {
		return []*explorerNode{l.node(accessDeniedLabel+"CONNECT permission on this database is required.",
			NodeError, "", "", dbName)}
	}
	features := explorerSupport(l.sc)
	folders := l.folders(dbName,
		explorerFolder{"Tables", NodeTables, 0},
		explorerFolder{"Views", NodeViews, 0},
		explorerFolder{"Programmability", NodeProgrammability, 0},
	)
	if features&oeExternalResources != 0 {
		folders = append(folders, l.node("External Resources", NodeExternalResources, "", "", dbName))
	} else {
		folders = append(folders, l.node("External Data Sources", NodeExternalDataSources, "", "", dbName))
	}
	queryHistory := explorerFolder{"Query Store", NodeQueryStore, oeQueryStore}
	if l.sc.IsFabricDW() {
		queryHistory = explorerFolder{"Query Insights", NodeQueryInsights, 0}
	}
	return append(folders, l.folders(dbName,
		queryHistory,
		explorerFolder{"Service Broker", NodeServiceBroker, oeServiceBroker},
		explorerFolder{"Security", NodeDatabaseSecurity, 0},
		explorerFolder{"Storage", NodeStorage, oeStorage},
		explorerFolder{"Extended Events", NodeExtendedEvents, oeDatabaseXEvents},
	)...)
}

// loadProgrammabilityChildren returns the module families SSMS files under
// Programmability, in SSMS's order.
//
// The folder exists because Database Triggers needed a home. Database-scope DDL
// triggers are a third trigger family (gosmo's database_trigger.go) and a
// "Database Triggers" label beside a flat "Triggers" folder listing DML triggers
// reads as a distinction without a difference — so there is no DML roll-up here: a
// DML trigger belongs to a table or a view and is reachable under that object's
// own Triggers folder, as in SSMS.
func loadProgrammabilityChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	dbName := node.data.DBName
	return l.folders(dbName,
		explorerFolder{"Stored Procedures", NodeStoredProcedures, 0},
		explorerFolder{"Functions", NodeFunctions, 0},
		explorerFolder{"External Functions", NodeExternalFunctions, oeExternalFunctions},
		explorerFolder{"Database Triggers", NodeDatabaseTriggers, oeDatabaseTriggers},
		explorerFolder{"Assemblies", NodeAssemblies, oeCLR},
		explorerFolder{"Types", NodeTypes, oeTypes},
		explorerFolder{"Rules", NodeRules, oeRules},
		explorerFolder{"Defaults", NodeDefaults, oeDefaults},
		explorerFolder{"Plan Guides", NodePlanGuides, oePlanGuides},
		explorerFolder{"Sequences", NodeSequences, oeSequences},
		explorerFolder{"Synonyms", NodeSynonyms, oeSynonyms},
	), nil
}

// loadDatabaseTriggersChildren lists a database's DDL triggers, each labelled
// with its state — the same "(Disabled)" suffix the server-scope folder uses,
// and for the same reason: a disabled trigger enforces nothing and nothing
// else in the row says so.
func loadDatabaseTriggersChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return listDatabaseChildren(l, node, (*gosmo.Database).DatabaseTriggers,
		func(t *gosmo.DatabaseTrigger) *explorerNode {
			return l.enabledNode(NodeDatabaseTrigger, node.data.DBName, t.Name, t.IsEnabled, t.CreateDate)
		})
}

// loadQueryStoreChildren returns the Query Store folder's seven report
// leaves — the views SSMS shows under the same folder, in the same order.
//
// The folder is listed whether or not Query Store is turned on: deciding here
// would cost a sys.database_query_store_options read on every database
// expansion, for a folder the user may never open. Each report answers for
// itself instead — see queryStoreReportDetail.
func loadQueryStoreChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	out := slicex.Map(queryStoreReportTitles, func(title string) *explorerNode {
		return l.node(title, NodeQueryStoreReport, "", title, node.data.DBName)
	})
	return out, nil
}

// The context menus for this family's nodes, looked up through nodeMenus
// (explorer_loaders.go).

func (a *App) newDatabaseMenuItem(sc *db.ServerConn) controls.MenuItem {
	item := gate.Item(controls.MenuItem{Label: "New Database...", Action: func() {
		if !explorerSupport(sc).has(oeCreateDatabase) {
			a.setStatus("Database creation is not available on this engine")
			return
		}
		a.showNewDatabaseDialog(sc)
	}}, sc, "", gate.CreateAnyDatabase, gate.AlterAnyDatabase)
	if !explorerSupport(sc).has(oeCreateDatabase) {
		item.Enabled = func() bool { return false }
		item.Note = "N/A"
		item.NoteWhen = func() bool { return true }
	}
	return item
}

func serverMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	items := []controls.MenuItem{
		newQuery,
		{Divider: true},
		{Label: "Disconnect", Action: func() { a.disconnectActive() }},
		{Divider: true},
		a.newDatabaseMenuItem(sc),
	}
	features := explorerSupport(sc)
	items = append(items, controls.MenuItem{Divider: true}, a.activityMonitorMenuItem(sc))
	if features.has(oeServerLogs) {
		items = append(items, controls.MenuItem{Label: "View SQL Server Log", Action: func() {
			a.showLogViewerFor(sc, logFileRef{Type: gosmo.ErrorLogSQLServer})
		}})
	}
	return append(items,
		controls.MenuItem{Divider: true},
		refresh,
		controls.MenuItem{Label: "Properties...", Action: func() { a.showServerPropertiesFor(sc) }},
	)
}

func databasesMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	items := []controls.MenuItem{
		newQuery,
		{Divider: true},
		a.newDatabaseMenuItem(sc),
		gateAzure(gate.Item(controls.MenuItem{Label: "Attach Database...", Action: func() { a.showAttachDatabaseDialog(sc) }},
			sc, "", gate.CreateAnyDatabase, gate.AlterAnyDatabase), sc),
	}
	features := explorerSupport(sc)
	if features&(oeBackup|oeRestore) != 0 {
		items = append(items, controls.MenuItem{Divider: true})
	}
	if features.has(oeBackup) {
		items = append(items, controls.MenuItem{Label: "Back Up Database...", Action: func() { a.showBackupDialog(sc, "") }})
	}
	if features.has(oeRestore) {
		items = append(items, controls.MenuItem{Label: "Restore Database...", Action: func() { a.showRestoreDialog(sc, "") }})
	}
	return append(items, controls.MenuItem{Divider: true}, refresh)
}

func databaseMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	items := []controls.MenuItem{
		a.useDatabaseMenuItem(sc, node),
		newQuery,
		{Divider: true},
	}
	if sc.IsFabricDW() {
		items = append(items, a.activityMonitorMenuItem(sc))
	}
	features := explorerSupport(sc)
	if features.has(oeBackup) {
		items = append(items, gate.Item(controls.MenuItem{Label: "Back Up Database...",
			Action: func() { a.showBackupDialog(sc, node.data.DBName) }},
			sc, node.data.DBName, gate.BackupDatabase, gate.AlterAnyDatabase))
	}
	if features.has(oeRestore) {
		items = append(items, gate.Item(controls.MenuItem{Label: "Restore Database...",
			Action: func() { a.showRestoreDialog(sc, node.data.DBName) }},
			sc, node.data.DBName, gate.ControlDB, gate.AlterAnyDatabase, gate.CreateAnyDatabase))
	}
	if features.has(oeBackupHistory) {
		items = append(items, controls.MenuItem{Label: "View Backup History",
			Action: func() { a.showBackupHistoryFor(sc, node.data.DBName) }})
	}
	// Reads the catalog and opens a script; nothing runs, so it is not gated.
	items = append(items, controls.MenuItem{Label: "Generate Scripts...", Action: func() { a.showGenerateScriptsFor(sc, node.data.DBName) }})
	// SSMS offers neither Take Offline nor Bring Online on a distribution
	// database: offline, it stops every distribution and cleanup agent.
	// ALTER DATABASE ... SET OFFLINE is Msg 5008 on an Azure edition, so the
	// toggle is withheld there in both directions.
	if toggle, ok := databaseStateToggle(a, sc, node); ok && !node.data.IsDistributor {
		items = append(items, gateAzure(toggle, sc))
	}
	// Snapshotting a system database is refused by the server, so the
	// item follows Detach's rule below rather than being offered and
	// failing.
	if !node.data.IsSystem {
		items = append(items,
			gateAzure(gate.Item(controls.MenuItem{Label: "New Snapshot...", Action: func() {
				a.showNewSnapshotDialog(sc, node.data.DBName)
			}}, sc, "", gate.CreateAnyDatabase, gate.AlterAnyDatabase), sc))
	}
	// Detach is offered on user databases only: sp_detach_db refuses a
	// system database outright, and a permanently grey item explains
	// nothing the name doesn't already say.
	if !node.data.IsSystem {
		items = append(items,
			gateAzure(gate.Item(controls.MenuItem{Label: "Detach Database...", Action: func() {
				a.showDetachDatabaseDialog(sc, node.data.DBName)
			}}, sc, node.data.DBName, gate.ControlDB, gate.AlterAnyDatabase), sc))
	}
	if shrink, ok := shrinkMenuItem(a, sc, node); ok {
		items = append(items, shrink)
	}
	return append(items,
		controls.MenuItem{Divider: true},
		refresh,
		controls.MenuItem{Label: "Properties...", Action: func() { a.showDatabasePropertiesFor(sc, node.data.DBName) }},
	)
}

// databaseStateToggle is a database node's online-state item, chosen by the
// state the node was loaded in, or false when that state has none:
//
//   - ONLINE: Take Database Offline.
//   - OFFLINE, EMERGENCY, RECOVERY_PENDING, SUSPECT: Bring Database Online —
//     ALTER DATABASE ... SET ONLINE is the documented way out of each.
//   - RESTORING: Restore With Recovery. The server refuses every ALTER
//     DATABASE on a restoring database (Msg 5052), so Bring Online could
//     never succeed there; RESTORE ... WITH RECOVERY is what finishes it.
//   - anything else (OFFLINE_SECONDARY, RECOVERING, COPYING): none. No
//     statement of the user's changes those; the server moves them on.
func databaseStateToggle(a *App, sc *db.ServerConn, node *explorerNode) (controls.MenuItem, bool) {
	dbName := node.data.DBName
	switch node.data.DBState {
	case gosmo.DatabaseOnline:
		return gate.Item(controls.MenuItem{Label: "Take Database Offline", Action: func() { a.toggleDatabaseOffline(sc, node) }},
			sc, dbName, gate.AlterDatabase, gate.AlterAnyDatabase), true
	case gosmo.DatabaseOffline, gosmo.DatabaseEmergency, gosmo.DatabaseRecoveryPending, gosmo.DatabaseSuspect:
		return gate.Item(controls.MenuItem{Label: "Bring Database Online", Action: func() { a.toggleDatabaseOffline(sc, node) }},
			sc, dbName, gate.AlterDatabase, gate.AlterAnyDatabase), true
	case gosmo.DatabaseRestoring:
		// The rights a restore over an existing database takes, as the
		// Restore Database item above.
		return gate.Item(controls.MenuItem{Label: "Restore With Recovery", Action: func() { a.recoverDatabase(sc, node) }},
			sc, dbName, gate.ControlDB, gate.AlterAnyDatabase, gate.CreateAnyDatabase), true
	}
	return controls.MenuItem{}, false
}

func databaseSnapshotsMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return folderMenu(newQuery, refresh,
		// CREATE DATABASE ... AS SNAPSHOT OF is a CREATE DATABASE, and
		// takes the same rights New Database does.
		gateAzure(gate.Item(controls.MenuItem{Label: "New Snapshot...", Action: func() {
			a.showNewSnapshotDialog(sc, "")
		}}, sc, "", gate.CreateAnyDatabase, gate.AlterAnyDatabase), sc),
	)
}

func databaseSnapshotMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	items := []controls.MenuItem{
		newQuery,
		{Divider: true},
		// RESTORE ... FROM DATABASE_SNAPSHOT is a restore of the *source*
		// database, so it takes the source's rights, not the snapshot's.
		gateAzure(gate.Item(controls.MenuItem{Label: "Restore Database from Snapshot...", Action: func() {
			a.restoreFromSnapshot(sc, node)
		}}, sc, node.data.SourceDatabase, gate.ControlDB, gate.AlterAnyDatabase), sc),
	}
	// Delete is not listed here: contextMenuItemsForNode splices it in
	// above Refresh for every type objectOps covers, and a copy here is a
	// second Delete on the menu.
	return append(items,
		controls.MenuItem{Divider: true},
		refresh,
		controls.MenuItem{Label: "Properties...", Action: func() {
			a.showDatabaseSnapshotPropertiesFor(sc, node.data.Name)
		}},
	)
}

func queryStoreMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	// The folder's own settings are a Database Properties page, not a
	// dialog of its own — the same page SSMS puts them on.
	return []controls.MenuItem{
		newQuery,
		{Divider: true},
		gate.Item(controls.MenuItem{Label: "Open Query Store...", Action: func() {
			a.showQueryStorePanelFor(sc, node.data.DBName, "")
		}}, sc, node.data.DBName, gate.ViewDBState),
		{Divider: true},
		refresh,
		{Label: "Properties...", Action: func() { a.showDatabasePropertiesFor(sc, node.data.DBName) }},
	}
}

func queryStoreReportMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	// The leaf's own Detail Browser grid is the report; this opens the
	// same view in the panel, where the metric, the statistic and the
	// window can be changed and a plan can be forced.
	return folderMenu(newQuery, refresh,
		gate.Item(controls.MenuItem{Label: "Open in Query Store Panel", Action: func() {
			a.showQueryStorePanelFor(sc, node.data.DBName, node.data.Name)
		}}, sc, node.data.DBName, gate.ViewDBState),
	)
}

func databaseTriggerMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	dbTrigToggle := "Disable"
	if !node.data.IsEnabled {
		dbTrigToggle = "Enable"
	}
	return []controls.MenuItem{
		newQuery,
		{Divider: true},
		gate.Item(controls.MenuItem{Label: dbTrigToggle, Action: func() { a.toggleDatabaseTrigger(sc, node) }},
			sc, node.data.DBName, gate.AlterAnyDatabaseDDLTrigger),
		{Divider: true},
		refresh,
		{Label: "Properties...", Action: func() {
			a.showDatabaseTriggerPropertiesFor(sc, node.data.DBName, node.data.Name)
		}},
	}
}
