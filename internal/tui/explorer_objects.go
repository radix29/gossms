package tui

import (
	"fmt"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
)

// loadTablesChildren returns the Tables folder: SSMS's four table-family
// sub-folders first, then the plain user tables (the shape the System Databases
// folder gives the Databases node).
//
// The user list is TableKindUser, which excludes the three families that have a
// folder of their own; otherwise a FileTable would be listed twice, here and under
// FileTables.
//
// Which folders appear follows SSMS: System Tables and FileTables where supported, External
// Tables only where the database has one (PolyBase-specific, empty elsewhere),
// Graph Tables only on an instance whose sys.tables has is_node/is_edge at all
// (2017+). An absent folder and an empty one are different answers; only the
// absent one is honest about a server that cannot have the objects.
func loadTablesChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	dbObj, err := l.sc.Server.DatabaseByName(l.ctx, node.data.DBName)
	if err != nil {
		return nil, err
	}
	folders, err := tableSubFolders(l, node, dbObj)
	if err != nil {
		return nil, err
	}
	tables, err := loadTablesOfKind(l, node, dbObj, gosmo.TableKindUser, false)
	if err != nil {
		return nil, err
	}
	return append(folders, tables...), nil
}

// tableSubFolders builds the folders listed above the user tables. The presence
// read is one aggregate over sys.tables, not a listing per folder; each
// folder's own loader lists it once expanded.
func tableSubFolders(l loaderCtx, node *explorerNode, dbObj *gosmo.Database) ([]*explorerNode, error) {
	dbName := node.data.DBName
	features := explorerSupport(l.sc)
	folders := l.folders(dbName,
		explorerFolder{"System Tables", NodeSystemTables, oeSystemTables},
		explorerFolder{"FileTables", NodeFileTables, oeFileTables},
	)
	if !features.has(oeExternalTables) {
		return folders, nil
	}
	present, err := dbObj.TableKindsPresent(l.ctx)
	if err != nil {
		return nil, err
	}
	if present.External {
		folders = append(folders, l.node("External Tables", NodeExternalTables, "", "", dbName))
	}
	// The same call External Libraries gets (see loadExternalResourcesChildren):
	// gosmo refuses the graph listing below 2017, so a folder there could only
	// ever show that refusal. An unread version (or Azure) is treated as
	// newest.
	if features.has(oeGraphTables) {
		folders = append(folders, l.node("Graph Tables", NodeGraphTables, "", "", dbName))
	}
	return folders, nil
}

// loadTablesOfKind lists one table family as NodeTable leaves. Every leaf is a
// NodeTable whatever folder it came from: a FileTable, external table and graph
// table are all tables, with the same Columns/Keys/Indexes children, Properties
// dialog and scripts. system marks the System Tables folder's leaves, which
// keeps Delete and Rename off their menu.
func loadTablesOfKind(l loaderCtx, node *explorerNode, dbObj *gosmo.Database,
	kind gosmo.TableKind, system bool,
) ([]*explorerNode, error) {
	// The folder's filter goes to the server where it can be expressed; what comes
	// back is filtered again by fetchChildren, the authority on what the filter
	// means (see nodeFilter.pushdown). Each sub-folder has its own filter, like
	// System Views, not the parent's.
	filter := serverFilter(node.data.Filter)
	return listChildren(
		func() ([]*gosmo.Table, error) {
			return dbObj.Tables(l.ctx, gosmo.TableQuery{Kind: kind, Filter: filter})
		},
		func(t *gosmo.Table) *explorerNode {
			n := l.node(tableLabel(t), NodeTable, t.Schema, t.Name, node.data.DBName)
			n.data.CreateDate = t.CreateDate
			n.data.IsMemoryOptimized = t.IsMemoryOptimized
			n.data.IsSystem = system
			return n
		})
}

// tableLabel names a table in the tree. A graph table says which half of the
// graph it is: node and edge tables share a folder, nothing else in the row
// distinguishes them, and they are not interchangeable in a MATCH.
func tableLabel(t *gosmo.Table) string {
	label := t.Schema + "." + t.Name
	switch {
	case t.IsNode:
		label += " (node)"
	case t.IsEdge:
		label += " (edge)"
	}
	return label
}

// tablesOfKindLoader is the childLoader for one of the four sub-folders.
func tablesOfKindLoader(kind gosmo.TableKind, system bool) childLoader {
	return func(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
		dbObj, err := l.sc.Server.DatabaseByName(l.ctx, node.data.DBName)
		if err != nil {
			return nil, err
		}
		return loadTablesOfKind(l, node, dbObj, kind, system)
	}
}

// loadTableChildren returns one table's object-family folders, matching
// SSMS: Columns, Keys, Constraints, Triggers, Indexes, Statistics, then Used by. Each
// folder node carries the owning table's Schema/Name so its own loader
// knows which table to query.
func loadTableChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	folders := l.folders(node.data.DBName,
		explorerFolder{"Columns", NodeColumns, 0},
		explorerFolder{"Keys", NodeKeys, 0},
		explorerFolder{"Constraints", NodeChecks, oeCheckConstraints},
		explorerFolder{"Triggers", NodeTriggers, oeTableTriggers},
		explorerFolder{"Indexes", NodeIndexes, oeTableIndexes},
		explorerFolder{"Statistics", NodeStatistics, 0},
	)
	for _, folder := range folders {
		folder.data.Schema, folder.data.Name = node.data.Schema, node.data.Name
	}
	return append(folders, usedByFolder(l, node)), nil
}

// loadViewChildren returns one view's object-family folders, in SSMS's order:
// its columns, its INSTEAD OF triggers (which SSMS also files under the view
// rather than under the database), and an indexed view's indexes and
// statistics, followed by Used by. Indexes and Statistics are the table's folder types, marked OnView: every
// index and statistic action is the same DDL on a view.
func loadViewChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	folders := l.folders(node.data.DBName,
		explorerFolder{"Columns", NodeViewColumns, 0},
		explorerFolder{"Triggers", NodeTriggers, oeViewTriggers},
		explorerFolder{"Indexes", NodeIndexes, oeIndexedViews},
		explorerFolder{"Statistics", NodeStatistics, oeIndexedViews},
	)
	for _, folder := range folders {
		folder.data.Schema, folder.data.Name = node.data.Schema, node.data.Name
		folder.data.OnView = folder.data.Type == NodeIndexes || folder.data.Type == NodeStatistics
	}
	return append(folders, usedByFolder(l, node)), nil
}

// tableFor resolves node's owning table — node.data.Schema/Name are the
// table's own, propagated onto it by loadTableChildren above.
func tableFor(l loaderCtx, node *explorerNode) (*gosmo.Table, error) {
	dbObj, err := l.sc.Server.DatabaseByName(l.ctx, node.data.DBName)
	if err != nil {
		return nil, err
	}
	return dbObj.TableByName(l.ctx, node.data.Schema, node.data.Name)
}

// indexedFor is tableFor for an Indexes or Statistics folder, which hangs
// under a table or, marked OnView, a view.
func indexedFor(l loaderCtx, node *explorerNode) (indexedObject, error) {
	dbObj, err := l.sc.Server.DatabaseByName(l.ctx, node.data.DBName)
	if err != nil {
		return nil, err
	}
	if node.data.OnView {
		return dbObj.ViewByName(l.ctx, node.data.Schema, node.data.Name)
	}
	return dbObj.TableByName(l.ctx, node.data.Schema, node.data.Name)
}

// loadColumnsChildren returns one table's columns. Columns that are part of
// the primary key get NodeColumn's icon overridden by nodeIcon (via
// nodeData.IsPrimaryKey) with the primary-key glyph.
func loadColumnsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	table, err := tableFor(l, node)
	if err != nil {
		return nil, err
	}
	cols, err := table.Columns(l.ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*explorerNode, 0, len(cols))
	for _, c := range cols {
		n := l.node(columnLabel(c), NodeColumn, node.data.Schema, c.Name, node.data.DBName)
		// The owning table, as the Keys and Indexes loaders carry it: Name here is
		// the column's own, so without this nothing downstream can say which table an
		// ALTER TABLE ... DROP COLUMN belongs to.
		n.data.TableName = node.data.Name
		n.data.IsPrimaryKey = c.IsPrimaryKey
		out = append(out, n)
	}
	return out, nil
}

// loadViewColumnsChildren returns one view's columns, read by name through
// gosmo's Database.ObjectColumns (a View carries no Columns method). They are
// NodeViewColumn, not NodeColumn: a view's column has no Delete or Rename.
// TableName carries the view's name, as a table column's carries its table's.
func loadViewColumnsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	dbObj, err := l.sc.Server.DatabaseByName(l.ctx, node.data.DBName)
	if err != nil {
		return nil, err
	}
	return listChildren(
		func() ([]*gosmo.Column, error) {
			return dbObj.ObjectColumns(l.ctx, node.data.Schema, node.data.Name)
		},
		func(c *gosmo.Column) *explorerNode {
			n := l.node(columnLabel(c), NodeViewColumn, node.data.Schema, c.Name, node.data.DBName)
			n.data.TableName = node.data.Name
			return n
		})
}

// columnLabel is a column node's label: "name (type, null|not null)".
func columnLabel(c *gosmo.Column) string {
	nullWord := "null"
	if !c.IsNullable {
		nullWord = "not null"
	}
	return fmt.Sprintf("%s (%s, %s)", c.Name, c.TypeString(), nullWord)
}

// loadKeysChildren returns one table's Keys folder: its primary key and
// unique-constraint indexes (NodeKey), plus its foreign keys (NodeForeignKey)
// — a flat list, matching SSMS's Keys folder rather than nested subfolders.
func loadKeysChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	table, err := tableFor(l, node)
	if err != nil {
		return nil, err
	}
	indexes, err := table.Indexes(l.ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*explorerNode, 0, len(indexes))
	for _, idx := range indexes {
		if idx.IsPrimaryKey || idx.IsUniqueConstraint {
			n := l.node(idx.Name, NodeKey, node.data.Schema, idx.Name, node.data.DBName)
			n.data.TableName = node.data.Name
			n.data.IsPrimaryKey = idx.IsPrimaryKey
			out = append(out, n)
		}
	}
	fks, err := table.ForeignKeys(l.ctx)
	if err != nil {
		return nil, err
	}
	for _, fk := range fks {
		n := l.node(fk.Name, NodeForeignKey, node.data.Schema, fk.Name, node.data.DBName)
		n.data.TableName = node.data.Name
		out = append(out, n)
	}
	return out, nil
}

// loadConstraintsChildren returns one table's Constraints folder: its CHECK
// constraints.
func loadConstraintsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	table, err := tableFor(l, node)
	if err != nil {
		return nil, err
	}
	return listChildren(func() ([]*gosmo.CheckConstraint, error) { return table.CheckConstraints(l.ctx) },
		func(cc *gosmo.CheckConstraint) *explorerNode {
			n := l.node(cc.Name, NodeCheck, node.data.Schema, cc.Name, node.data.DBName)
			n.data.TableName = node.data.Name
			return n
		})
}

// loadIndexesChildren returns one table's or view's Indexes folder.
func loadIndexesChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	table, err := indexedFor(l, node)
	if err != nil {
		return nil, err
	}
	indexes, err := table.Indexes(l.ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*explorerNode, 0, len(indexes))
	for _, idx := range indexes {
		n := l.node(indexNodeLabel(idx), NodeIndex, node.data.Schema, idx.Name, node.data.DBName)
		n.data.TableName = node.data.Name
		n.data.OnView = node.data.OnView
		n.data.IsEnabled = !idx.IsDisabled
		n.data.IndexType = idx.Type
		n.data.IsHypothetical = idx.IsHypothetical
		out = append(out, n)
	}
	return out, nil
}

// indexNodeLabel is an Indexes-folder node's label: the name, then its kind.
//
// The index's own type, not just clustered-vs-not: a columnstore, XML or
// spatial index would read as "Nonclustered" under an IsClustered test, as
// would a clustered columnstore index, which gosmo reports as clustered.
//
// A hypothetical (tuning advisor) index is listed, marked, rather than hidden:
// it has no data, and dropping the advisor's leftovers is the usual reason to
// look for one. A disabled index is marked too: it holds no data and no query
// uses it, and its menu offers Rebuild only (indexMenuItems).
func indexNodeLabel(idx *gosmo.Index) string {
	kind := indexTypeName(idx.Type)
	if idx.IsUnique {
		kind += ", Unique"
	}
	if idx.IsHypothetical {
		kind += ", Hypothetical"
	}
	if idx.IsDisabled {
		kind += ", Disabled"
	}
	return fmt.Sprintf("%s (%s)", idx.Name, kind)
}

// statisticIndexOwned is whether st is an index's own statistic: the one kind
// neither a user nor the server created as a statistic.
func statisticIndexOwned(st *gosmo.Statistic) bool { return !st.IsAutoCreated && !st.IsUserCreated }

// loadStatisticsChildren returns one table's or view's Statistics folder.
func loadStatisticsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	table, err := indexedFor(l, node)
	if err != nil {
		return nil, err
	}
	return listChildren(func() ([]*gosmo.Statistic, error) { return table.Statistics(l.ctx) },
		func(st *gosmo.Statistic) *explorerNode {
			n := l.node(st.Name, NodeStatistic, node.data.Schema, st.Name, node.data.DBName)
			n.data.IndexOwned = statisticIndexOwned(st)
			n.data.TableName = node.data.Name
			n.data.OnView = node.data.OnView
			return n
		})
}

// Views, stored procedures and functions are the same folder three times over:
// each has a user list carrying a "System ..." folder in front of it and a
// system list behind that folder, and each builds "schema.name" nodes with a
// CreateDate. The six loaders below are the registry entries
// explorer_loaders.go binds to a NodeType; loadSchemaScoped is all the
// behaviour.

// schemaScoped names the three fields a gosmo object needs for a tree node.
// gosmo.View, gosmo.StoredProcedure and gosmo.UserDefinedFunction have them as
// plain struct fields, which a type parameter can't reach, so each kind
// supplies a two-line accessor.
type schemaScoped[T any] func(T) (schema, name string, created time.Time)

func viewFields(v *gosmo.View) (string, string, time.Time) { return v.Schema, v.Name, v.CreateDate }

func procFields(p *gosmo.StoredProcedure) (string, string, time.Time) {
	return p.Schema, p.Name, p.CreateDate
}

// loadSchemaScoped lists one kind of schema-scoped object from node's
// database as "schema.name" nodes of type nt, marking them system or not.
func loadSchemaScoped[T any](l loaderCtx, node *explorerNode, nt NodeType, system bool,
	fetch func(*gosmo.Database) ([]T, error), fields schemaScoped[T],
) ([]*explorerNode, error) {
	dbObj, err := l.sc.Server.DatabaseByName(l.ctx, node.data.DBName)
	if err != nil {
		return nil, err
	}
	return listChildren(func() ([]T, error) { return fetch(dbObj) },
		func(it T) *explorerNode {
			schema, name, created := fields(it)
			n := l.node(schema+"."+name, nt, schema, name, node.data.DBName)
			n.data.CreateDate = created
			n.data.IsSystem = system
			return n
		})
}

// withSystemFolder puts the "System ..." folder ahead of the user objects,
// matching the "System Databases" precedent in loadDatabasesChildren. The
// folder's contents (identical in every database on the server) are fetched
// only once it is expanded, by its own loader below.
func withSystemFolder(l loaderCtx, node *explorerNode, label string, nt NodeType, objs []*explorerNode) []*explorerNode {
	folder := l.node(label, nt, "", "", node.data.DBName)
	return append([]*explorerNode{folder}, objs...)
}

// loadViewsChildren returns a database's user views, plus a "System Views"
// folder listed first.
func loadViewsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	views, err := loadSchemaScoped(l, node, NodeView, false,
		func(d *gosmo.Database) ([]*gosmo.View, error) {
			return d.Views(l.ctx, serverFilter(node.data.Filter))
		}, viewFields)
	if err != nil {
		return nil, err
	}
	return withSystemFolder(l, node, "System Views", NodeSystemViews, views), nil
}

// loadSystemViewsChildren returns the views SQL Server ships in the
// INFORMATION_SCHEMA and "sys" schemas.
func loadSystemViewsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return loadSchemaScoped(l, node, NodeView, true,
		func(d *gosmo.Database) ([]*gosmo.View, error) {
			return d.SystemViews(l.ctx, serverFilter(node.data.Filter))
		}, viewFields)
}

// loadStoredProceduresChildren returns a database's user stored procedures,
// plus a "System Procedures" folder listed first.
func loadStoredProceduresChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	procs, err := loadSchemaScoped(l, node, NodeStoredProcedure, false,
		func(d *gosmo.Database) ([]*gosmo.StoredProcedure, error) {
			return d.StoredProcedures(l.ctx, serverFilter(node.data.Filter))
		}, procFields)
	if err != nil {
		return nil, err
	}
	return withSystemFolder(l, node, "System Procedures", NodeSystemProcedures, procs), nil
}

// loadSystemProceduresChildren returns the "sys" schema's own stored
// procedures.
func loadSystemProceduresChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return loadSchemaScoped(l, node, NodeStoredProcedure, true,
		func(d *gosmo.Database) ([]*gosmo.StoredProcedure, error) {
			return d.SystemStoredProcedures(l.ctx, serverFilter(node.data.Filter))
		}, procFields)
}

// loadFunctionsChildren returns a database's user functions, plus a
// "System Functions" folder listed first.
func loadFunctionsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	funcs, err := loadFunctionNodes(l, node, false,
		func(d *gosmo.Database) ([]*gosmo.UserDefinedFunction, error) {
			return d.UserDefinedFunctions(l.ctx, serverFilter(node.data.Filter))
		})
	if err != nil {
		return nil, err
	}
	return withSystemFolder(l, node, "System Functions", NodeSystemFunctions, funcs), nil
}

// loadSystemFunctionsChildren returns the "sys" schema's own functions.
func loadSystemFunctionsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return loadFunctionNodes(l, node, true,
		func(d *gosmo.Database) ([]*gosmo.UserDefinedFunction, error) {
			return d.SystemFunctions(l.ctx, serverFilter(node.data.Filter))
		})
}

func loadExternalFunctionsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return loadFunctionNodes(l, node, false,
		func(d *gosmo.Database) ([]*gosmo.UserDefinedFunction, error) {
			return d.ExternalFunctions(l.ctx, serverFilter(node.data.Filter))
		})
}

// loadFunctionNodes is loadSchemaScoped for functions, which need one field
// beyond the three that generic reads: FuncType decides which call template
// "Script Function as SELECT" produces.
func loadFunctionNodes(l loaderCtx, node *explorerNode, system bool,
	fetch func(*gosmo.Database) ([]*gosmo.UserDefinedFunction, error),
) ([]*explorerNode, error) {
	dbObj, err := l.sc.Server.DatabaseByName(l.ctx, node.data.DBName)
	if err != nil {
		return nil, err
	}
	return listChildren(func() ([]*gosmo.UserDefinedFunction, error) { return fetch(dbObj) },
		func(f *gosmo.UserDefinedFunction) *explorerNode {
			n := l.schemaNode(NodeFunction, f.Schema, f.Name, node.data.DBName)
			n.data.CreateDate = f.CreateDate
			n.data.IsSystem = system
			n.data.FuncType = f.FuncType
			return n
		})
}

// loadTriggersChildren backs the NodeTriggers folder, which hangs under a table or
// a view; node.data.Schema/Name are the owning object's, set by loadTableChildren
// or loadViewChildren.
//
// It reads by name through gosmo's Database.ObjectTriggers rather than resolving
// the parent to a *Table first, because the parent is not always a table: a view's
// INSTEAD OF triggers list here too, and gosmo's View is a plain row struct with
// no Triggers method. OBJECT_ID does not care which it is, and it is one round
// trip instead of two.
//
// There is no database-wide arm: a flat database-level Triggers folder would list
// every DML trigger a second time and read as the sibling of Programmability >
// Database Triggers, a different family (see loadProgrammabilityChildren).
func loadTriggersChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	dbObj, err := l.sc.Server.DatabaseByName(l.ctx, node.data.DBName)
	if err != nil {
		return nil, err
	}
	return listChildren(
		func() ([]*gosmo.Trigger, error) {
			return dbObj.ObjectTriggers(l.ctx, node.data.Schema, node.data.Name)
		},
		func(t *gosmo.Trigger) *explorerNode {
			// A disabled trigger fires on nothing, and nothing else in the row
			// says so. TableName is what Enable/Disable is gated on.
			n := l.node(disabledLabel(t.Name, t.IsEnabled), NodeTrigger, node.data.Schema, t.Name, node.data.DBName)
			n.data.TableName = t.TableName
			n.data.IsEnabled = t.IsEnabled
			return n
		})
}

func loadSequencesChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return listDatabaseChildren(l, node, (*gosmo.Database).Sequences,
		func(seq *gosmo.Sequence) *explorerNode {
			return l.schemaNode(NodeSequence, seq.Schema, seq.Name, node.data.DBName)
		})
}

func loadSynonymsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return listDatabaseChildren(l, node, (*gosmo.Database).Synonyms,
		func(syn *gosmo.Synonym) *explorerNode {
			return l.schemaNode(NodeSynonym, syn.Schema, syn.Name, node.data.DBName)
		})
}

// The context menus for this family's nodes, looked up through nodeMenus
// (explorer_loaders.go).

func tableMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	tableFQN := gosmo.QualifiedName(node.data.Schema, node.data.Name)
	items := []controls.MenuItem{
		newQuery,
		{Divider: true},
		{Label: "Select Top 1000 Rows", Action: func() {
			a.openQueryWithTextAndExecute(sc, node.data.DBName, "SELECT TOP 1000 *\nFROM "+tableFQN)
		}},
		{Divider: true},
	}
	items = append(append(items, a.dataMenuItems(sc, node)...), controls.MenuItem{Divider: true})
	features := explorerSupport(sc)
	if features.has(oeTableIndexes) {
		items = append(items, rebuildAllIndexesItem(a, sc, node.data))
	}
	items = append(items,
		controls.MenuItem{Label: "View Dependencies", Action: func() { a.showDependencies(node) }},
		controls.MenuItem{Divider: true},
	)
	if features.has(oeFullText) {
		items = append(items, tableFullTextMenu(a, sc, node), controls.MenuItem{Divider: true})
	}
	return append(items,
		refresh,
		controls.MenuItem{Label: "Properties...", Action: func() {
			a.showTablePropertiesFor(sc, node.data.DBName, node.data.Schema, node.data.Name)
		}},
	)
}

func viewMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	viewFQN := gosmo.QualifiedName(node.data.Schema, node.data.Name)
	return []controls.MenuItem{
		newQuery,
		{Divider: true},
		{Label: "Select Top 1000 Rows", Action: func() {
			a.openQueryWithTextAndExecute(sc, node.data.DBName, "SELECT TOP 1000 *\nFROM "+viewFQN)
		}},
		{Divider: true},
		a.exportDataMenuItem(sc, node.data),
		{Divider: true},
		{Label: "View Dependencies", Action: func() { a.showDependencies(node) }},
		{Divider: true},
		refresh,
	}
}

func keyMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return propertiesOnlyMenu(newQuery, refresh, func() {
		a.showKeyPropertiesFor(sc, node.data.DBName, node.data.Schema, node.data.TableName, node.data.Name, node.data.IsPrimaryKey)
	})
}

func foreignKeyMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return propertiesOnlyMenu(newQuery, refresh, func() {
		a.showForeignKeyPropertiesFor(sc, node.data.DBName, node.data.Schema, node.data.TableName, node.data.Name)
	})
}

func indexesMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return []controls.MenuItem{
		newQuery,
		{Divider: true},
		gate.ItemOn(controls.MenuItem{Label: "New Index", Sub: a.newIndexMenuItems(sc, node)},
			sc, node.data.DBName, node.data.Schema, node.data.Name, gate.ObjectWriteRights()...),
		{Divider: true},
		rebuildAllIndexesItem(a, sc, node.data),
		{Divider: true},
		refresh,
	}
}

func statisticsMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return folderMenu(newQuery, refresh,
		gate.ItemOn(controls.MenuItem{Label: "New Statistics...",
			Action: func() { a.showNewStatisticsDialog(sc, node) }},
			sc, node.data.DBName, node.data.Schema, node.data.Name, gate.ObjectWriteRights()...),
	)
}

func statisticMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return []controls.MenuItem{
		newQuery,
		{Divider: true},
		{Label: "Update Statistics", Action: func() {
			a.generateScript(sc, node.data, statisticUpdateVerb, func(text string) {
				a.openQueryWithText(sc, node.data.DBName, text)
			})
		}},
		{Divider: true},
		refresh,
		{Label: "Properties...", Action: func() {
			a.showStatisticPropertiesFor(sc, node.data.DBName, node.data.Schema, node.data.TableName, node.data.Name, node.data.OnView)
		}},
	}
}

// triggerMenuItems is a DML trigger's menu. Enable/Disable is gated on ALTER
// on the table or view it is on, which is what ENABLE/DISABLE TRIGGER checks:
// probed on majors 13 and 17 with a WITHOUT LOGIN user per case, ALTER or
// CONTROL on the parent, ALTER on its schema, ALTER ANY SCHEMA, db_ddladmin and
// ALTER or CONTROL on the database each permitted both verbs on a table and on a
// view, while no right, and ALTER on the parent beside DENY ALTER on its
// schema, were refused (Msg 1088): gate.ObjectWriteRights() on the parent.
func triggerMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	toggle := "Disable"
	if !node.data.IsEnabled {
		toggle = "Enable"
	}
	return []controls.MenuItem{
		newQuery,
		{Divider: true},
		gate.ItemOn(controls.MenuItem{Label: toggle, Action: func() { a.toggleTrigger(sc, node) }},
			sc, node.data.DBName, node.data.Schema, node.data.TableName, gate.ObjectWriteRights()...),
		{Divider: true},
		refresh,
	}
}

func storedProcedureMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	procFQN := gosmo.QualifiedName(node.data.Schema, node.data.Name)
	return []controls.MenuItem{
		newQuery,
		{Divider: true},
		{Label: "Execute Stored Procedure", Action: func() {
			a.openQueryWithText(sc, node.data.DBName, "EXEC "+procFQN)
		}},
		{Divider: true},
		{Label: "View Dependencies", Action: func() { a.showDependencies(node) }},
		{Divider: true},
		refresh,
	}
}
