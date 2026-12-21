package tui

import (
	"context"
	"fmt"
	"slices"
	"time"

	gosmo "github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
)

// databaseListingRecord is one user database of a shared Databases listing.
// database is the read-only sys.databases row the Details projection reads
// (state, recovery, collation, database_id for the size read); it never
// reaches a tree node.
type databaseListingRecord struct {
	listingChild
	database *gosmo.Database
}

// databaseListing is one sys.databases read that the Databases folder's tree
// children and its Details list both project, so selecting and expanding the
// folder costs one listing query, not two.
type databaseListing struct {
	folders   []listingChild
	databases []databaseListingRecord
	// fabric selects the Fabric DW projection: a warehouse has no files, so
	// its Details row carries catalog facts instead of sizes.
	fabric bool
	// noFileCatalog is an engine without a documented sys.master_files (Azure
	// SQL Database, Fabric SQL Database, Synapse): its size cells are N/A
	// without a read.
	noFileCatalog bool
	sc            *dbconn.ServerConn
}

// agLabelBudget bounds the Always On label lookup of the Databases tree
// children (decorateChildren). The labels are decoration the Details list never
// shows: a stalled availability-group read must leave the databases plain, not
// hold back or time out the tree. A slow catalog read leaves less: the lookup
// gets at most half of what remains, so the children still arrive in time.
var agLabelBudget = 5 * time.Second

func agLabelContext(ctx context.Context) (context.Context, context.CancelFunc) {
	budget := agLabelBudget
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)/2)
	}
	return context.WithTimeout(ctx, budget)
}

func readDatabaseListing(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (listingRecords, error) {
	return databasesListing(ctx, sc, data)
}

// databasesListing reads the Databases folder: the System Databases and
// Database Snapshots subfolders, then the user databases, filtered by the
// folder's filter. See loadDatabasesChildren for what is listed and why.
func databasesListing(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (*databaseListing, error) {
	if data.Type != NodeDatabases {
		return nil, errListingUnavailable
	}
	all, err := sc.Server.Databases(ctx)
	if err != nil {
		return nil, err
	}
	l := loaderCtx{ctx: ctx, sc: sc}
	result := &databaseListing{fabric: sc.IsFabricDW(), sc: sc}
	result.noFileCatalog = !result.fabric && noFileCatalog(sc.Server.Info())
	for _, folder := range databasesSubfolders(l, slices.ContainsFunc(all, inSystemDatabases)) {
		result.folders = append(result.folders, listingChild{label: folder.label, data: folder.data})
	}
	for _, d := range all {
		if inSystemDatabases(d) || d.IsSnapshot() {
			continue
		}
		result.databases = append(result.databases, databaseListingRecord{
			listingChild: listingChild{label: d.Name, data: nodeData{
				Type: NodeDatabase, Name: d.Name, DBName: d.Name, conn: sc,
				IsOffline: d.State != gosmo.DatabaseOnline, DBState: d.State,
				DBReadOnly: d.IsReadOnly, CreateDate: d.CreateDate,
			}},
			database: d,
		})
	}
	result.databases = filterObjects(data.Filter, result.databases, func(r databaseListingRecord) nodeData {
		return r.data
	})
	return result, nil
}

// noFileCatalog reports an engine whose Databases sizes are N/A without a
// read: sys.master_files is documented only for SQL Server and Managed
// Instance.
func noFileCatalog(info *gosmo.ServerInfo) bool {
	if info == nil {
		return false
	}
	switch info.EngineEdition {
	case gosmo.EngineAzureSynapse, gosmo.EngineAzureSynapseSrvls:
		return true
	}
	return info.IsDatabaseScoped()
}

// decorateChildren adds the Always On labels to the database children, within
// agLabelBudget. Only the tree runs it, after the shared read, so selecting the
// folder for its Details list never waits for, or issues, the AG read.
func (r *databaseListing) decorateChildren(ctx context.Context, children []*explorerNode) {
	if !slices.ContainsFunc(children, func(c *explorerNode) bool { return c.data.Type == NodeDatabase }) {
		return
	}
	agCtx, cancel := agLabelContext(ctx)
	defer cancel()
	states := agLocalDatabaseStates(loaderCtx{ctx: agCtx, sc: r.sc})
	for _, c := range children {
		if c.data.Type == NodeDatabase {
			c.label = agLabelForDatabase(c.data.DBName, states)
		}
	}
}

func (r *databaseListing) children() []*explorerNode {
	children := make([]*explorerNode, 0, len(r.folders)+len(r.databases))
	for _, folder := range r.folders {
		children = append(children, &explorerNode{label: folder.label, data: folder.data})
	}
	for _, database := range r.databases {
		children = append(children, &explorerNode{label: database.label, data: database.data})
	}
	return children
}

// projection builds fresh Details rows: subfolders with empty cells, then one
// row per user database. Where sys.master_files exists its size cells wait for
// the single DatabaseSizes read (sized reports whether it is due); elsewhere
// the row is complete, its sizes N/A or, on Fabric DW, replaced by catalog facts.
func (r *databaseListing) projection() (cols []string, rows [][]string, objects []nodeData, sized bool) {
	cols = databasesFolderColumns
	if r.fabric {
		cols = fabricDatabasesFolderColumns
	}
	rows = make([][]string, 0, len(r.folders)+len(r.databases))
	objects = make([]nodeData, 0, cap(rows))
	for _, folder := range r.folders {
		row := make([]string, len(cols))
		row[0] = folder.label
		rows = append(rows, row)
		objects = append(objects, folder.data)
	}
	for _, database := range r.databases {
		d := database.database
		if r.fabric {
			rows = append(rows, []string{d.Name, formatSQLDate(d.CreateDate), d.Collation,
				fmt.Sprintf("%d", d.CompatibilityLevel)})
		} else {
			size := "…"
			if r.noFileCatalog {
				size = "N/A"
			}
			rows = append(rows, []string{d.Name, string(d.State), string(d.RecoveryModel), size, size, size})
		}
		objects = append(objects, database.data)
	}
	return cols, rows, objects, !r.fabric && !r.noFileCatalog && len(r.databases) > 0
}
