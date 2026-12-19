package tui

import (
	"context"
	"errors"

	gosmo "github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/core"
)

var listingProviders = map[NodeType]listingProvider{
	NodeTables: readTableListing, NodeSystemTables: readTableListing,
	NodeFileTables: readTableListing, NodeExternalTables: readTableListing,
	NodeGraphTables: readTableListing,
}

func listingProviderFor(kind NodeType) listingProvider {
	if childLoaders[kind] == nil {
		return nil
	}
	return listingProviders[kind]
}

type listingChild struct {
	label string
	data  nodeData
}

type tableListingRecord struct {
	listingChild
	objectID int
}

// The adapter owns SDK/rich data. No SDK Table pointer or mutable projection
// slice escapes into the shared records.
type tableListing struct {
	database *gosmo.Database
	folders  []listingChild
	tables   []tableListingRecord
}

func readTableListing(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (listingRecords, error) {
	database, tables, err := folderTables(ctx, sc, data)
	if err != nil {
		return nil, err
	}
	result := &tableListing{database: database}
	if data.Type == NodeTables {
		folders, err := tableSubFolders(loaderCtx{ctx: ctx, sc: sc}, &explorerNode{data: data}, database)
		if err != nil {
			return nil, err // successful Tables alone is not a complete parent
		}
		for _, folder := range folders {
			result.folders = append(result.folders, listingChild{label: folder.label, data: folder.data})
		}
	}
	for _, table := range tables {
		result.tables = append(result.tables, tableListingRecord{
			listingChild: listingChild{label: tableLabel(table), data: nodeData{
				Type: NodeTable, DBName: data.DBName, Schema: table.Schema, Name: table.Name,
				CreateDate: table.CreateDate, IsMemoryOptimized: table.IsMemoryOptimized,
				IsSystem: data.Type == NodeSystemTables, conn: sc,
			}},
			objectID: table.ObjectID,
		})
	}
	return result, nil
}

func (r *tableListing) children() []*explorerNode {
	children := make([]*explorerNode, 0, len(r.folders)+len(r.tables))
	for _, folder := range r.folders {
		children = append(children, &explorerNode{label: folder.label, data: folder.data})
	}
	for _, table := range r.tables {
		children = append(children, &explorerNode{label: table.label, data: table.data})
	}
	return children
}

func (r *tableListing) projection(data nodeData, schema string, grouped bool) ([][]string, []nodeData, []tableListingRecord) {
	var rows [][]string
	var objects []nodeData
	var tables []tableListingRecord
	if schema == "" {
		for _, folder := range r.folders {
			row := make([]string, len(tablesFolderColumns))
			row[0] = folder.label
			rows = append(rows, row)
			objects = append(objects, folder.data)
		}
	}
	for _, table := range r.tables {
		if schema != "" && table.data.Schema != schema {
			continue
		}
		tables = append(tables, table)
		rows = append(rows, []string{table.label, "…", "…", "…", "…"})
		objects = append(objects, table.data)
	}
	if grouped {
		rows = nil
		for _, folder := range r.folders {
			rows = append(rows, []string{folder.label, ""})
		}
		objects = objects[:len(r.folders)]
		var flat []nodeData
		for _, table := range tables {
			flat = append(flat, table.data)
		}
		for _, row := range schemaCountRows(flat) {
			rows = append(rows, row)
			objects = append(objects, nodeData{
				Type: NodeSchemaGroup, DBName: data.DBName, Schema: row[0],
				GroupOf: data.Type, conn: data.conn,
			})
		}
	}
	return rows, objects, tables
}

func (db *DetailBrowser) loadSharedTablesDetails(fetchCtx context.Context, app *App, sc *dbconn.ServerConn, node *explorerNode, data nodeData, schema string, grouped bool, seq int) {
	canonical := node
	if node.data.Type == NodeSchemaGroup && node.Parent != nil {
		canonical = node.Parent
	}
	data.conn = sc
	lease := app.acquireListing(node, canonical, sc, data, listingProviderFor(data.Type))
	db.listing = lease
	// This original request budget includes waiting, not just aggregates.
	ctx, cancel := context.WithTimeout(fetchCtx, childFetchTimeout)
	app.safegoRepair("loading table details", db.panicRepair(node, seq), func() {
		defer cancel()
		out := lease.wait(ctx)
		if out.raw == nil {
			err := out.err
			if err == nil {
				err = errListingUnavailable
			}
			app.postAndWake(func() {
				if db.sharedListingCurrent(app, node, seq, lease) {
					releaseListing(lease)
					db.listing = nil
					result := &detailResult{err: err, uncacheable: errors.Is(err, errChildFetchPanicked)}
					db.cacheIfCurrent(node, seq, result)
					db.applyResult(result)
				}
			})
			return
		}
		raw := out.raw
		records := raw.records.(*tableListing)
		rows, objects, tables := records.projection(data, schema, grouped)
		cols := tablesFolderColumns
		if grouped {
			cols = groupedFolderColumns
		}
		app.postAndWake(func() {
			if db.sharedListingCurrent(app, node, seq, lease) && app.acceptListing(lease, raw) {
				db.setCharts(nil)
				db.showRows(cols, rows, objects)
			}
		})
		if grouped {
			app.postAndWake(func() {
				if db.sharedListingCurrent(app, node, seq, lease) && app.acceptListing(lease, raw) {
					db.cacheIfCurrent(node, seq, &detailResult{cols: cols, rows: rows, objs: objects, raw: raw})
				}
			})
			return
		}
		counts, countsErr := records.database.TableRowCounts(ctx)
		space, spaceErr := records.database.TableSpaceUsedAll(ctx)
		// Rows already handed to the UI are never written by this worker.
		// Backfill and cache happen in one guarded UI callback.
		expired := ctx.Err()
		app.postAndWake(func() {
			if !db.sharedListingCurrent(app, node, seq, lease) || !app.acceptListing(lease, raw) {
				return
			}
			offset := len(rows) - len(tables)
			for i, table := range tables {
				row := rows[offset+i]
				if countsErr != nil {
					row[1] = "N/A"
				} else {
					row[1] = core.FormatThousands(counts[table.objectID])
				}
				if spaceErr != nil {
					row[2], row[3], row[4] = "N/A", "N/A", "N/A"
					continue
				}
				s := space[table.objectID]
				if s == nil {
					s = &gosmo.TableSpaceInfo{}
				}
				row[2] = formatMB(float64(s.DataKB) / 1024)
				row[3] = formatMB(float64(s.IndexKB) / 1024)
				row[4] = formatMB(float64(s.UnusedKB) / 1024)
			}
			db.grid.RefreshColumnWidths()
			var cacheErr error
			for _, err := range []error{expired, countsErr, spaceErr} {
				if summaryRetryable(err) {
					cacheErr = err
					break
				}
			}
			db.cacheIfCurrent(node, seq, &detailResult{cols: cols, rows: rows, objs: objects, raw: raw, err: cacheErr})
			if db.base.cols != nil && db.grid.Sort().Column != "" {
				db.grid.SetSort(db.grid.Sort())
			}
		})
	})
}

func (db *DetailBrowser) sharedListingCurrent(app *App, node *explorerNode, seq int, lease *listingLease) bool {
	if db.closed || app.wake.Closed() || db.currentNode != node || db.listing != lease ||
		!db.run.Current(seq) || db.run.pending[node] != seq {
		return false
	}
	// Closing the connection forbids publication, not completing its current
	// request. Obsolete callbacks must not release a replacement's lease.
	if !app.isConnected(lease.source.scope.conn) {
		releaseListing(lease)
		db.listing = nil
		result := &detailResult{err: errNotConnected, uncacheable: true}
		db.cacheIfCurrent(node, seq, result)
		db.applyResult(result)
		return false
	}
	return app.listingLeaseLive(lease)
}
