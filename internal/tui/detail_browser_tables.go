package tui

import (
	"context"
	"slices"
	"strings"

	gosmo "github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/core"
)

// tablesFolderColumns are the Tables folder's detail-grid columns: the name
// first, then row count and size figures filled in once the two aggregate
// queries return (see loadTablesFolderDetails).
var tablesFolderColumns = []string{
	"Name", "Row Count", "Data (MB)", "Index (MB)", "Unused (MB)",
}

// tableStorageDetailDependent reports whether target is a table-listing folder
// whose per-table storage figures a write to source's table can change.
func tableStorageDetailDependent(source, target nodeData) bool {
	if source.OnView || source.Type == NodeViewColumn || source.Type == NodeViewColumns ||
		target.DBName != source.DBName {
		return false
	}
	kind := target.Type
	if kind == NodeSchemaGroup && target.Schema == source.Schema {
		kind = target.GroupOf
	}
	switch kind {
	case NodeTables, NodeSystemTables, NodeFileTables, NodeExternalTables, NodeGraphTables:
		return true
	}
	return false
}

// Table-child catalogs overlap: a key owns an index/statistic, and column
// names appear in several folders. Invalidate their caches, not their trees.
// The source folder is already refreshed by the write's completion callback.
func tableChildDetailDependents(source nodeData, cascade bool) func(nodeData) bool {
	folder, table := source.Type, source.Name
	var related []NodeType
	switch source.Type {
	case NodeColumn:
		folder, table = NodeColumns, source.TableName
	case NodeViewColumn:
		folder, table = NodeViewColumns, source.TableName
	case NodeKey:
		folder, table = NodeKeys, source.TableName
	case NodeIndex:
		folder, table = NodeIndexes, source.TableName
	case NodeStatistic:
		folder, table = NodeStatistics, source.TableName
	case NodeColumns, NodeViewColumns, NodeKeys, NodeIndexes, NodeStatistics:
	case NodeTable:
		if !cascade {
			return nil
		}
	default:
		return nil
	}
	if table == "" || source.DBName == "" {
		return nil
	}
	switch folder {
	case NodeColumns, NodeViewColumns:
		related = []NodeType{NodeKeys, NodeIndexes, NodeChecks, NodeStatistics}
	case NodeKeys:
		related = []NodeType{NodeIndexes, NodeStatistics, NodeColumns}
	case NodeIndexes:
		related = []NodeType{NodeKeys, NodeStatistics, NodeColumns}
	case NodeStatistics:
		related = []NodeType{NodeKeys, NodeIndexes}
	}
	return func(n nodeData) bool {
		if n.DBName != source.DBName {
			return false
		}
		if tableStorageDetailDependent(source, n) {
			// Child writes change aggregates, not the table listing.
			return source.Type == NodeTable
		}
		sameOwner := n.Schema == source.Schema && n.Name == table
		if sameOwner && n.Type == folder {
			return false
		}
		if cascade && n.Type == NodeKeys {
			return true
		}
		if cascade && source.Type == NodeIndex && indexClustered(source.IndexType) && n.Type == NodeIndexes && n.OnView {
			return true
		}
		return sameOwner && (objectDetailEnabled(n.Type) || slices.Contains(related, n.Type))
	}
}

func (a *App) staleTableChildDetails(sc *dbconn.ServerConn, cascade bool, sources ...nodeData) {
	a.detailBrowser.batchInvalidations(a, func() {
		var matches []func(nodeData) bool
		for _, source := range sources {
			if match := tableChildDetailDependents(source, cascade); match != nil {
				matches = append(matches, match)
				if source.Type != NodeTable {
					a.staleObjectSummary(sc, source)
				}
			}
		}
		if len(matches) == 0 {
			return
		}
		a.detailBrowser.InvalidateWhere(a, func(n *explorerNode) bool {
			if resolveConn(n) != sc {
				return false
			}
			for _, match := range matches {
				if match(n.data) {
					return true
				}
			}
			return false
		})
	})
}

func (a *App) staleMaintenanceDetails(sc *dbconn.ServerConn, source nodeData, rebuild bool) {
	a.detailBrowser.batchInvalidations(a, func() {
		if rebuild {
			a.staleObjectSummary(sc, source)
		}
		a.detailBrowser.InvalidateWhere(a, func(n *explorerNode) bool {
			data := n.data
			if resolveConn(n) != sc || data.DBName != source.DBName || data.Schema != source.Schema {
				return false
			}
			if objectDetailEnabled(data.Type) {
				return data.Name == source.TableName
			}
			switch data.Type {
			case NodeStatistics:
				return data.Name == source.TableName
			case NodeStatistic:
				return data.TableName == source.TableName && data.Name == source.Name
			case NodeIndexes, NodeKeys:
				return rebuild && data.Name == source.TableName
			}
			return false
		})
	})
}

func (a *App) staleObjectSummary(sc *dbconn.ServerConn, source nodeData) {
	a.detailBrowser.invalidateProjection(a, func(n *explorerNode) bool {
		data := n.data
		return resolveConn(n) == sc && (tableStorageDetailDependent(source, data) ||
			objectDetailEnabled(data.Type) && data.DBName == source.DBName &&
				data.Schema == source.Schema && data.Name == source.TableName)
	})
}

func constraintsFolderDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	table, err := tableFor(loaderCtx{ctx: ctx, sc: sc}, node)
	if err != nil {
		return nil, nil, err
	}
	constraints, err := table.CheckConstraints(ctx)
	if err != nil {
		return nil, nil, err
	}
	n := node.data
	object := func(c *gosmo.CheckConstraint) nodeData {
		return nodeData{Type: NodeCheck, DBName: n.DBName, Schema: n.Schema, Name: c.Name, TableName: n.Name, conn: sc}
	}
	constraints = filterObjects(n.Filter, constraints, object)
	rows := make([][]string, 0, len(constraints))
	for _, c := range constraints {
		rows = append(rows, []string{c.Name, boolStr(!c.IsDisabled), c.Column, c.Definition, boolStr(c.IsNotForReplication)})
		*objs = append(*objs, object(c))
	}
	return []string{"Name", "Enabled", "Column", "Definition", "Not for Replication"}, rows, nil
}

func indexesFolderDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	owner, err := indexedFor(loaderCtx{ctx: ctx, sc: sc}, node)
	if err != nil {
		return nil, nil, err
	}
	indexes, err := owner.Indexes(ctx)
	if err != nil {
		return nil, nil, err
	}
	n := node.data
	object := func(idx *gosmo.Index) nodeData {
		return nodeData{
			Type: NodeIndex, DBName: n.DBName, Schema: n.Schema, Name: idx.Name, TableName: n.Name,
			OnView: n.OnView, IsEnabled: !idx.IsDisabled, IndexType: idx.Type, IsHypothetical: idx.IsHypothetical, conn: sc,
		}
	}
	indexes = filterObjects(n.Filter, indexes, object)
	rows := make([][]string, 0, len(indexes))
	for _, idx := range indexes {
		filter := idx.FilterDefinition
		if idx.IsFilterHidden {
			filter = "N/A"
		}
		rows = append(rows, []string{
			idx.Name, indexTypeName(idx.Type), boolStr(idx.IsUnique), boolStr(!idx.IsDisabled),
			detailIndexColumnNames(idx.KeyColumns), detailIndexColumnNames(idx.IncludedColumns), filter,
		})
		*objs = append(*objs, object(idx))
	}
	return []string{"Name", "Type", "Unique", "Enabled", "Key Columns", "Included Columns", "Filter"}, rows, nil
}

func detailIndexColumnNames(columns []gosmo.IndexColumn) string {
	names := make([]string, len(columns))
	for i, c := range columns {
		names[i] = c.Name
	}
	return strings.Join(names, ", ")
}

func triggersFolderDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	n := node.data
	d, err := sc.Server.DatabaseByName(ctx, n.DBName)
	if err != nil {
		return nil, nil, err
	}
	triggers, err := d.ObjectTriggers(ctx, n.Schema, n.Name)
	if err != nil {
		return nil, nil, err
	}
	object := func(t *gosmo.Trigger) nodeData {
		return nodeData{
			Type: NodeTrigger, DBName: n.DBName, Schema: n.Schema, Name: t.Name,
			TableName: t.TableName, IsEnabled: t.IsEnabled, conn: sc,
		}
	}
	triggers = filterObjects(n.Filter, triggers, object)
	rows := make([][]string, 0, len(triggers))
	for _, t := range triggers {
		rows = append(rows, []string{t.Name, boolStr(t.IsEnabled), strings.Join(t.Events, ", ")})
		*objs = append(*objs, object(t))
	}
	return []string{"Name", "Enabled", "Events"}, rows, nil
}

func keysFolderDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	table, err := tableFor(loaderCtx{ctx: ctx, sc: sc}, node)
	if err != nil {
		return nil, nil, err
	}
	indexes, err := table.Indexes(ctx)
	if err != nil {
		return nil, nil, err
	}
	foreignKeys, err := table.ForeignKeys(ctx)
	if err != nil {
		return nil, nil, err
	}
	n := node.data
	indexes = filterObjects(n.Filter, indexes, func(idx *gosmo.Index) nodeData {
		return nodeData{Name: idx.Name}
	})
	foreignKeys = filterObjects(n.Filter, foreignKeys, func(fk *gosmo.ForeignKey) nodeData {
		return nodeData{Name: fk.Name}
	})
	rows := make([][]string, 0, len(indexes)+len(foreignKeys))
	for _, idx := range indexes {
		if !idx.IsPrimaryKey && !idx.IsUniqueConstraint {
			continue
		}
		kind := "Unique"
		if idx.IsPrimaryKey {
			kind = "Primary Key"
		}
		names := make([]string, len(idx.KeyColumns))
		for i, c := range idx.KeyColumns {
			names[i] = c.Name
		}
		rows = append(rows, []string{idx.Name, kind, boolStr(!idx.IsDisabled), strings.Join(names, ", "), ""})
		*objs = append(*objs, nodeData{
			Type: NodeKey, DBName: n.DBName, Schema: n.Schema, Name: idx.Name,
			TableName: n.Name, IsPrimaryKey: idx.IsPrimaryKey, conn: sc,
		})
	}
	for _, fk := range foreignKeys {
		rows = append(rows, []string{
			fk.Name, "Foreign Key", boolStr(!fk.IsDisabled), strings.Join(fk.Columns, ", "),
			orDefault(dottedName(fk.ReferencedSchema, fk.ReferencedTable), "N/A"),
		})
		*objs = append(*objs, nodeData{
			Type: NodeForeignKey, DBName: n.DBName, Schema: n.Schema, Name: fk.Name, TableName: n.Name, conn: sc,
		})
	}
	return []string{"Name", "Type", "Enabled", "Columns", "Referenced Table"}, rows, nil
}

func columnsFolderDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	n := node.data
	var columns []*gosmo.Column
	var err error
	if n.Type == NodeViewColumns {
		d, loadErr := sc.Server.DatabaseByName(ctx, n.DBName)
		if loadErr != nil {
			return nil, nil, loadErr
		}
		columns, err = d.ObjectColumns(ctx, n.Schema, n.Name)
	} else {
		table, loadErr := tableFor(loaderCtx{ctx: ctx, sc: sc}, node)
		if loadErr != nil {
			return nil, nil, loadErr
		}
		columns, err = table.Columns(ctx)
	}
	if err != nil {
		return nil, nil, err
	}
	cols, rows := columnDetailRows(n, columns, objs)
	return cols, rows, nil
}

func columnDetailRows(n nodeData, columns []*gosmo.Column, objs *[]nodeData) ([]string, [][]string) {
	columnType := NodeColumn
	if n.Type == NodeViewColumns {
		columnType = NodeViewColumn
	}
	object := func(c *gosmo.Column) nodeData {
		return nodeData{
			Type: columnType, DBName: n.DBName, Schema: n.Schema,
			Name: c.Name, TableName: n.Name, IsPrimaryKey: columnType == NodeColumn && c.IsPrimaryKey,
		}
	}
	columns = filterObjects(n.Filter, columns, object)
	rows := make([][]string, 0, len(columns))
	for _, c := range columns {
		nullable := "NOT NULL"
		if c.IsNullable {
			nullable = "NULL"
		}
		rows = append(rows, []string{c.Name, c.TypeString(), nullable, c.Collation})
		*objs = append(*objs, object(c))
	}
	return []string{"Name", "Data Type", "Nullability", "Collation"}, rows
}

// tableKindForNode maps a table folder's node type to the gosmo listing it
// shows. The four sub-folders and the Tables folder itself share this pane;
// only the kind differs.
func tableKindForNode(t NodeType) gosmo.TableKind {
	switch t {
	case NodeSystemTables:
		return gosmo.TableKindSystem
	case NodeFileTables:
		return gosmo.TableKindFileTable
	case NodeExternalTables:
		return gosmo.TableKindExternal
	case NodeGraphTables:
		return gosmo.TableKindGraph
	default:
		return gosmo.TableKindUser
	}
}

// loadTablesFolderDetails shows the Tables folder's Name column as soon as the
// fast table-list query returns, then fills every row's row count and space
// columns from two whole-database aggregate queries.
//
// Two queries for the folder, not two per table. Fanning Table.RowCount and
// Table.SpaceUsed out per row costs 2N round trips, each on its own pooled
// connection, so a database with a few hundred tables visibly trickles in.
// gosmo's TableRowCounts and TableSpaceUsedAll answer the same question for every
// table at once. loadDatabasesFolderDetails still fans out — see the note there
// for why the same collapse isn't available for database sizes.
//
// data is the folder's: node's own, or for a NodeSchemaGroup the folder it
// groups (schemaGroupFolder), with schema keeping only that schema's tables; ""
// keeps every one.
func (db *DetailBrowser) loadTablesFolderDetails(fetchCtx context.Context, app *App, sc *dbconn.ServerConn, node *explorerNode, data nodeData, schema string, seq int) {
	if listingProviderFor(data.Type) != nil && (node.data.Type != NodeSchemaGroup || node.Parent != nil) {
		db.loadSharedFolderDetails(fetchCtx, app, sc, node, data, schema, false, seq)
		return
	}
	// data, not node.data: this runs on a background goroutine and the UI
	// goroutine writes node.data underneath it (see explorerNode.snapshot). node
	// stays behind as the identity panicRepair and postFinal key off.
	app.safegoRepair("loading table details", db.panicRepair(node, seq), func() {
		ctx, cancel := context.WithTimeout(fetchCtx, childFetchTimeout)
		defer cancel()

		dbObj, tables, err := folderTables(ctx, sc, data)
		if err != nil {
			db.postFinal(app, node, seq, nil, nil, err)
			return
		}
		if schema != "" {
			tables = slices.DeleteFunc(tables, func(t *gosmo.Table) bool { return t.Schema != schema })
		}

		var folders []*explorerNode
		if data.Type == NodeTables && schema == "" {
			folders, err = tableSubFolders(loaderCtx{ctx: ctx, sc: sc}, &explorerNode{data: data}, dbObj)
			if err != nil {
				db.postFinal(app, node, seq, nil, nil, err)
				return
			}
		}
		rowOffset := len(folders)
		rows := make([][]string, rowOffset+len(tables))
		objs := make([]nodeData, len(rows))
		for i, folder := range folders {
			rows[i] = make([]string, len(tablesFolderColumns))
			rows[i][0], objs[i] = folder.label, folder.data
		}
		for i, t := range tables {
			rows[rowOffset+i] = []string{tableLabel(t), "…", "…", "…", "…"}
			objs[rowOffset+i] = nodeData{
				Type: NodeTable, DBName: data.DBName, Schema: t.Schema, Name: t.Name,
				IsSystem: data.Type == NodeSystemTables,
			}
		}
		db.postPartialObjects(app, seq, tablesFolderColumns, rows, objs)

		// Either aggregate failing leaves only its own columns as "N/A" —
		// they're independent queries and one answering is better than
		// neither. A table absent from a map has no allocated pages at all,
		// which reads as zero, not as a failure.
		counts, countsErr := dbObj.TableRowCounts(ctx)
		space, spaceErr := dbObj.TableSpaceUsedAll(ctx)

		// rows is written inside the posted closure, so every write lands on
		// the UI goroutine — the same one Draw runs on. cacheOnlyObjects's own post
		// is queued after this one and App.postEvent's queue is FIFO, so the
		// cache never sees a row still showing "…".
		app.postAndWake(func() {
			for i, t := range tables {
				row := rows[rowOffset+i]
				if countsErr != nil {
					row[1] = "N/A"
				} else {
					row[1] = core.FormatThousands(counts[t.ObjectID])
				}
				if spaceErr != nil {
					row[2], row[3], row[4] = "N/A", "N/A", "N/A"
					continue
				}
				s := space[t.ObjectID]
				if s == nil {
					s = &gosmo.TableSpaceInfo{}
				}
				row[2] = formatMB(float64(s.DataKB) / 1024)
				row[3] = formatMB(float64(s.IndexKB) / 1024)
				row[4] = formatMB(float64(s.UnusedKB) / 1024)
			}
			if db.run.Current(seq) {
				db.grid.RefreshColumnWidths()
			}
		})

		var cacheErr error
		for _, err := range []error{ctx.Err(), countsErr, spaceErr} {
			if summaryRetryable(err) {
				cacheErr = err
				break
			}
		}
		db.cacheOnlyObjects(app, node, seq, tablesFolderColumns, rows, objs, cacheErr)
	})
}

// folderTables lists the tables of the folder data describes, filtered as the
// tree filters it. Narrowed at the server where the filter can be expressed,
// and by filterObjects either way — see nodeFilter.pushdown. The kind is what
// makes the pane agree with the tree: the Tables folder lists the plain user
// tables only, and each sub-folder its own family.
func folderTables(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (*gosmo.Database, []*gosmo.Table, error) {
	dbObj, err := sc.Server.DatabaseByName(ctx, data.DBName)
	if err != nil {
		return nil, nil, err
	}
	tables, err := dbObj.Tables(ctx, gosmo.TableQuery{Kind: tableKindForNode(data.Type), Filter: serverFilter(data.Filter)})
	if err != nil {
		return nil, nil, err
	}
	tables = filterObjects(data.Filter, tables, func(t *gosmo.Table) nodeData {
		return nodeData{
			Name: t.Name, Schema: t.Schema,
			CreateDate: t.CreateDate, IsMemoryOptimized: t.IsMemoryOptimized,
		}
	})
	return dbObj, tables, nil
}
