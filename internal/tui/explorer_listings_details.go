package tui

import (
	"context"
	"errors"

	gosmo "github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/core"
)

// listingFolderDetails is a listing whose Details rows are complete once it is
// read: no aggregates to fill in afterwards, as the Tables folders have.
type listingFolderDetails interface {
	folderDetails(data nodeData, schema string, grouped bool) (cols []string, rows [][]string, objects []nodeData)
}

func (db *DetailBrowser) loadSharedFolderDetails(fetchCtx context.Context, app *App, sc *dbconn.ServerConn, node *explorerNode, data nodeData, schema string, grouped bool, seq int) {
	canonical := node
	if node.data.Type == NodeSchemaGroup && node.Parent != nil {
		canonical = node.Parent
	}
	data.conn = sc
	lease := app.acquireListing(node, canonical, sc, data, listingProviderFor(data.Type))
	db.listing = lease
	// This original request budget includes waiting, not just aggregates.
	ctx, cancel := context.WithTimeout(fetchCtx, childFetchTimeout)
	app.safegoRepair("loading shared folder details", db.panicRepair(node, seq), func() {
		defer cancel()
		out := lease.wait(ctx)
		if out.raw == nil {
			db.failSharedListing(app, node, seq, lease, out.err)
			return
		}
		raw := out.raw
		if records, ok := raw.records.(listingFolderDetails); ok {
			cols, rows, objects := records.folderDetails(data, schema, grouped)
			result := &detailResult{cols: cols, rows: rows, objs: objects, raw: raw, uncacheable: ctx.Err() != nil}
			app.postAndWake(func() {
				if db.sharedListingCurrent(app, node, seq, lease) && app.acceptListing(lease, raw) {
					db.cacheIfCurrent(node, seq, result)
					db.applyResult(result)
				}
			})
			return
		}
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
		// Fabric DW keeps no row counts or allocation in sys.partitions: the
		// reads fail or answer zero there, so they are not sent.
		var counts map[int]int64
		var space map[int]*gosmo.TableSpaceInfo
		countsErr, spaceErr := errFabricTableAggregates, errFabricTableAggregates
		if !sc.IsFabricDW() {
			counts, countsErr = records.database.TableRowCounts(ctx)
			space, spaceErr = records.database.TableSpaceUsedAll(ctx)
		}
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

// failSharedListing ends a shared Details load whose listing produced nothing.
func (db *DetailBrowser) failSharedListing(app *App, node *explorerNode, seq int, lease *listingLease, err error) {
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
}

// errFabricTableAggregates stands in for the Tables aggregates Fabric DW
// cannot answer; it is permanent, so the N/A rows are cached.
var errFabricTableAggregates = errors.New("table row counts and sizes are not available on Fabric DW")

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
