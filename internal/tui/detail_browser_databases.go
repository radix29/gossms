package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	gosmo "github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/core"
)

// databasesFolderColumns are the Databases folder's detail-grid columns:
// identity fields from the listing, then the allocated sizes one server-wide
// sys.master_files read answers for every database (gosmo's DatabaseSizes).
// Free space is not shown: it needs FILEPROPERTY, a query per database.
var databasesFolderColumns = []string{
	"Name", "State", "Recovery", "Total (MB)", "Data (MB)", "Log (MB)",
}

// fabricDatabasesFolderColumns replace the size columns on Fabric DW, where a
// warehouse has no database files: SpaceUsed and DiskUsage only fail there.
// Every value comes from the listing's own sys.databases row. State, Recovery
// and Read Only are left out: they are the same for every warehouse.
var fabricDatabasesFolderColumns = []string{
	"Name", "Created", "Collation", "Compatibility",
}

// formatMB renders a database size in MB, rounded to the nearest whole MB
// with a thousands separator, e.g. 123456.7 -> "123,457 MB".
func formatMB(mb float64) string {
	return core.FormatThousands(int64(mb+0.5)) + " MB"
}

// formatSizeShort renders a size in MB as a whole number in the largest
// unit that still leaves it two digits or more: "786 MB", "9,800 MB",
// "45 GB", "12 TB". It is the chart total's form, where the width is taken
// from the bar — formatMB's "1,234,567 MB" would be twelve columns of it.
// Never a fraction: "0.786 GB" reads as a smaller number than it is.
func formatSizeShort(mb float64) string {
	switch {
	case mb >= 10*1024*1024:
		return core.FormatThousands(int64(mb/(1024*1024)+0.5)) + " TB"
	case mb >= 10*1024:
		return core.FormatThousands(int64(mb/1024+0.5)) + " GB"
	}
	return formatMB(mb)
}

// loadDatabasesFolderDetails shows the Databases folder's rows as soon as the
// database listing returns, then fills every row's sizes from one server-wide
// sys.master_files read: never a query per database. An engine without that
// catalog shows N/A sizes, and Fabric DW shows catalog columns instead.
//
// The listing is the shared one the folder's tree children project (see
// explorer_listings_databases.go): selecting and expanding Databases together,
// or Details first, issue one sys.databases read between them, and the tree
// never waits for the sizes. A tree load that finished earlier keeps no
// records, so a later selection reads again.
func (db *DetailBrowser) loadDatabasesFolderDetails(fetchCtx context.Context, app *App, sc *dbconn.ServerConn, node *explorerNode, seq int) {
	// data, not node: the worker must not read node.data, which the UI
	// goroutine writes (see explorerNode.snapshot).
	data := node.data
	data.conn = sc
	lease := app.acquireListing(node, node, sc, data, listingProviderFor(NodeDatabases))
	db.listing = lease
	ctx, cancel := context.WithTimeout(fetchCtx, childFetchTimeout)
	app.safegoRepair("loading database details", db.panicRepair(node, seq), func() {
		defer cancel()
		out := lease.wait(ctx)
		if out.raw == nil {
			db.failSharedListing(app, node, seq, lease, out.err)
			return
		}
		raw := out.raw
		records := raw.records.(*databaseListing)
		cols, rows, objs, sized := records.projection()
		current := func() bool {
			return db.sharedListingCurrent(app, node, seq, lease) && app.acceptListing(lease, raw)
		}
		app.postAndWake(func() {
			if current() {
				db.setCharts(nil)
				db.showRows(cols, rows, objs)
			}
		})
		if !sized {
			app.postAndWake(func() {
				if current() {
					db.cacheIfCurrent(node, seq, &detailResult{cols: cols, rows: rows, objs: objs, raw: raw})
				}
			})
			return
		}

		sizes, sizeErr := sc.Server.DatabaseSizes(ctx)
		// Only a retryable failure keeps the result out of the cache; the rows,
		// already on screen, stay. A refused read (no permission) is the answer.
		var cacheErr error
		if summaryRetryable(sizeErr) || ctx.Err() != nil {
			cacheErr = errors.Join(sizeErr, ctx.Err())
		}
		app.postAndWake(func() {
			if !current() {
				return
			}
			offset := len(records.folders)
			for i, record := range records.databases {
				row := rows[offset+i]
				size, ok := sizes[record.database.ID]
				if sizeErr != nil || !ok {
					row[3], row[4], row[5] = "N/A", "N/A", "N/A"
					continue
				}
				row[3] = formatMB(float64(size.DataKB+size.LogKB) / 1024)
				row[4] = formatMB(float64(size.DataKB) / 1024)
				row[5] = formatMB(float64(size.LogKB) / 1024)
			}
			db.grid.RefreshColumnWidths()
			db.cacheIfCurrent(node, seq, &detailResult{cols: cols, rows: rows, objs: objs, raw: raw, err: cacheErr})
			if db.base.cols != nil && db.grid.Sort().Column != "" {
				db.grid.SetSort(db.grid.Sort())
			}
		})
	})
}

// loadDatabaseDetails is one database's Property/Value view, its folders
// listed above the properties (detail_browser_drill.go), plus the disk usage
// strip under it. It has its own loader rather than an arm of
// fetchNodeDetails because it is the only detail view with charts, and
// gosmo's DiskUsage answers both halves in a single round trip — the file
// sizes the properties show and the allocation breakdown the bars split
// them by.
func (db *DetailBrowser) loadDatabaseDetails(fetchCtx context.Context, app *App, sc *dbconn.ServerConn, node *explorerNode, seq int) {
	// data, not node: the fetch runs on a background goroutine while the UI
	// goroutine may write node.data — see explorerNode.snapshot.
	name := node.data.DBName
	snap := node.snapshot()
	fresh := db.takeDatabaseRow(node)
	app.safegoRepair("loading database details", db.panicRepair(node, seq), func() {
		ctx, cancel := context.WithTimeout(fetchCtx, childFetchTimeout)
		defer cancel()

		d := fresh
		if d == nil {
			var err error
			if d, err = sc.Server.DatabaseByName(ctx, name); err != nil {
				db.postFinal(app, node, seq, nil, nil, err)
				return
			}
		}
		// The fresh row decides, not the tree's: a database gone offline since
		// its listing offers no folders to drill, and the tree adopts the
		// state so the folders it does offer can be drilled there. RECOVERING
		// is transient (adoptDatabaseState): the tree's state stands.
		reasked := false
		if d.State != gosmo.DatabaseRecovering {
			// The folder rows below would ask a denial from the old state.
			reasked = forgetStaleDenial(ctx, sc, name, d.State, snap.data.IsOffline)
			snap.data.IsOffline = d.State != gosmo.DatabaseOnline
		}
		app.postAndWake(func() {
			// Only the current load: a superseded one (a Refresh restarted
			// it) read a state the Refresh has since replaced.
			if db.run.Current(seq) {
				app.syncDatabaseState(node, sc, d, reasked)
			}
		})
		// A Fabric DW warehouse has no database files: DiskUsage only fails
		// there, so it is not asked and the size rows are left out.
		if sc.IsFabricDW() {
			rows := childFolderRows(ctx, sc, snap)
			db.postFinalResult(app, node, seq, &detailResult{uncacheable: ctx.Err() != nil,
				cols: []string{"Property", "Value"}, rows: append(rows, fabricDatabaseIdentityRows(d)...)})
			return
		}
		rows := childFolderRows(ctx, sc, snap)
		if d.State == gosmo.DatabaseRecovering && ctx.Err() == nil {
			// An access probe made while the database recovers reads
			// HAS_DBACCESS 0: not an answer to keep.
			sc.ForgetDatabaseCapabilities(name)
		}
		if d.State == gosmo.DatabaseOnline && d.Collation == "" {
			// AUTO_CLOSE had closed it, and sys.databases reports no collation
			// for a closed database; a refused read leaves the cell empty.
			_, _ = d.ReadCollation(ctx)
		}
		rows = append(rows, databaseIdentityRows(d)...)
		sizeRows := func(size, data, log, availData, availLog string) [][]string {
			return [][]string{
				{"Size (MB)", size},
				{"Data (MB)", data},
				{"Log (MB)", log},
				{"Avail. Data (MB)", availData},
				{"Avail. Log (MB)", availLog},
			}
		}
		// A database that is offline, restoring or otherwise unreadable
		// answers its sys.databases metadata and nothing else, so the space
		// figures are reported as N/A and the strip is left off rather than
		// drawn empty — the properties are still worth showing. One not ONLINE
		// is not asked: DiskUsage could only fail there.
		var usage gosmo.DiskUsage
		usageErr := errDatabaseNotOnline
		if d.State == gosmo.DatabaseOnline {
			// The folders and properties are shown before DiskUsage reads the
			// allocation of every object, which takes longest on a database
			// with many tables and indexes.
			db.postPartial(app, seq, []string{"Property", "Value"},
				append(slices.Clone(rows), sizeRows("…", "…", "…", "…", "…")...))
			usage, usageErr = d.DiskUsage(ctx)
		}

		sizeStr, dataStr, logStr, availDataStr, availLogStr := "N/A", "N/A", "N/A", "N/A", "N/A"
		var cs []detailChart
		if usageErr == nil {
			sizeStr = formatMB(usage.DataFilesMB + usage.LogFilesMB)
			dataStr, logStr = formatMB(usage.DataFilesMB), formatMB(usage.LogFilesMB)
			availDataStr, availLogStr = formatMB(usage.UnallocatedMB), formatMB(usage.LogUnusedMB)
			cs = diskUsageCharts(usage)
		}
		// The rows are shown whatever DiskUsage answered, but a retryable
		// failure (a deadline, an exhausted deadlock retry) keeps them out of
		// the cache, or every reselect shows N/A and no strip until an
		// explicit Refresh. A permanent one — an offline or restoring
		// database — is the answer, cached like a healthy one. ctx.Err()
		// covers a deadline that cut the folder rows short, which
		// childFolderRows reports as no rows rather than an error.
		// RECOVERING is transient, notably an AUTO_CLOSE database waking on
		// selection: reselecting it reads again instead of keeping no folders.
		uncacheable := ctx.Err() != nil || summaryRetryable(usageErr) || d.State == gosmo.DatabaseRecovering
		db.postFinalResult(app, node, seq, &detailResult{uncacheable: uncacheable, cols: []string{"Property", "Value"},
			rows: append(rows, sizeRows(sizeStr, dataStr, logStr, availDataStr, availLogStr)...), charts: cs})
		recovering := d.State == gosmo.DatabaseRecovering && ctx.Err() == nil
		app.postAndWake(func() { db.reloadRecovering(app, node, seq, recovering) })
	})
}

// Variables for the tests.
var (
	recoveringRetryDelay = time.Second
	recoveringRetries    = 5
)

// reloadRecovering reads node's Details again shortly after load seq found its
// database RECOVERING, which an AUTO_CLOSE database is only while it wakes. A
// bounded count: a database in crash recovery stays so for minutes, and F5 or a
// reselect still reads it.
func (db *DetailBrowser) reloadRecovering(app *App, node *explorerNode, seq int, recovering bool) {
	if !db.run.Current(seq) {
		return
	}
	if !recovering || db.recovering.node != node {
		db.recovering.node, db.recovering.tries = node, 0
	}
	if !recovering || db.recovering.tries >= recoveringRetries {
		return
	}
	db.recovering.tries++
	time.AfterFunc(recoveringRetryDelay, func() {
		app.postAndWake(func() {
			// Current: nothing else has been selected or reloaded since.
			if db.run.Current(seq) && db.currentNode == node {
				db.ShowNodeDetails(app, node)
			}
		})
	})
}

// withDatabaseRow runs reload, and has a Details load of node it starts use d,
// the row node's Refresh has just read. The load owns d from then on (it may
// fill in the collation). d is nil after a failed read, and a RECOVERING row is
// transient: Details reads its own then. Nil-safe.
func (db *DetailBrowser) withDatabaseRow(node *explorerNode, d *gosmo.Database, reload func()) {
	if db == nil || d == nil || d.State == gosmo.DatabaseRecovering {
		reload()
		return
	}
	db.freshNode, db.freshRow = node, d
	defer func() { db.freshNode, db.freshRow = nil, nil }()
	reload()
}

// takeDatabaseRow is the row withDatabaseRow offers node's load, once; nil
// means read it.
func (db *DetailBrowser) takeDatabaseRow(node *explorerNode) *gosmo.Database {
	if db.freshNode != node {
		return nil
	}
	d := db.freshRow
	db.freshNode, db.freshRow = nil, nil
	return d
}

// forgetStaleDenial drops the cached access answer of a database or snapshot
// whose fresh row reads ONLINE, and reports whether it did: a denial may have
// been probed while it was offline or recovering (HAS_DBACCESS reads 0 then).
// It is asked once more, unless this load was superseded (its context is
// cancelled then). wasOffline is the state the tree has.
func forgetStaleDenial(ctx context.Context, sc *dbconn.ServerConn, name string, state gosmo.DatabaseState, wasOffline bool) bool {
	if ctx.Err() != nil || state != gosmo.DatabaseOnline {
		return false
	}
	if caps := sc.CachedDatabaseCapabilities(name); !wasOffline && (caps == nil || caps.Accessible) {
		return false
	}
	sc.ForgetDatabaseCapabilities(name)
	return true
}

// errDatabaseNotOnline stands for the DiskUsage read a database that is not
// ONLINE is not asked: a permanent answer, cached like a refused read.
var errDatabaseNotOnline = errors.New("database is not online")

// databaseIdentityRows are a database's sys.databases facts, the part of its
// Property/Value view every engine answers.
func databaseIdentityRows(d *gosmo.Database) [][]string {
	return [][]string{
		{"Name", d.Name},
		{"State", string(d.State)},
		{"Recovery Model", string(d.RecoveryModel)},
		{"Compatibility Level", fmt.Sprintf("%d", d.CompatibilityLevel)},
		{"Collation", d.Collation},
		{"Create Date", formatSQLDate(d.CreateDate)},
		{"Read Only", boolStr(d.IsReadOnly)},
	}
}

// fabricDatabaseIdentityRows are a Fabric DW warehouse's Property/Value facts:
// the ones that tell warehouses apart.
func fabricDatabaseIdentityRows(d *gosmo.Database) [][]string {
	return [][]string{
		{"Name", d.Name},
		{"Create Date", formatSQLDate(d.CreateDate)},
		{"Collation", d.Collation},
		{"Compatibility Level", fmt.Sprintf("%d", d.CompatibilityLevel)},
	}
}

// diskUsageCharts are the two composition bars of the Disk Usage strip, in SSMS's
// Disk Usage report order and split the same way: the data files against what
// their pages hold, the log files against how much of them is live.
//
// The segments are read against each other, not against the file total —
// StackedBar's zero Scale fills the width — which is why the data-file bar carries
// the file size as its total and the parts, which sum to slightly less (see
// gosmo.DiskUsage), still fill it. Format puts megabytes on the tooltip a click
// pins: the legend under the bar has room for the names only. TotalFormat puts
// a unit on the total after the bar.
func diskUsageCharts(u gosmo.DiskUsage) []detailChart {
	cyan, green, _, blue, _, purple, _ := chartColors()
	return []detailChart{
		{Title: "DATA FILES SPACE USAGE", Format: formatMB, TotalFormat: formatSizeShort, Series: []charts.Series{
			{Label: "Data", Short: "Dat", Color: blue, Values: []float64{u.DataMB}},
			{Label: "Index", Short: "Idx", Color: purple, Values: []float64{u.IndexMB}},
			{Label: "Unused", Short: "Unu", Color: cyan, Values: []float64{u.UnusedMB}},
			{Label: "Unallocated", Short: "Unall", Color: green, Values: []float64{u.UnallocatedMB}},
		}},
		{Title: "TRANSACTION LOG SPACE USAGE", Format: formatMB, TotalFormat: formatSizeShort, Series: []charts.Series{
			{Label: "Used", Short: "Use", Color: blue, Values: []float64{u.LogUsedMB}},
			{Label: "Unused", Short: "Unu", Color: green, Values: []float64{u.LogUnusedMB}},
		}},
	}
}

// databaseTriggersFolderDetail lists a database's DDL triggers. It reads
// gosmo independently of the tree, so the folder's filter is applied here too
// — over the gosmo objects, before the rows are built.
func databaseTriggersFolderDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	dbObj, err := sc.Server.DatabaseByName(ctx, node.data.DBName)
	if err != nil {
		return nil, nil, err
	}
	triggers, err := dbObj.DatabaseTriggers(ctx)
	if err != nil {
		return nil, nil, err
	}
	rows := folderRows(node.data.Filter, triggers, objs, func(t *gosmo.DatabaseTrigger) ([]string, nodeData) {
		return []string{
			t.Name, enabledText(t.IsEnabled), strings.Join(t.Events, ", "),
			formatSQLDate(t.CreateDate), formatSQLDate(t.ModifyDate),
		}, nodeData{Type: NodeDatabaseTrigger, DBName: node.data.DBName, Name: t.Name, CreateDate: t.CreateDate}
	})
	return []string{"Name", "Status", "Events", "Created", "Modified"}, rows, nil
}

// databaseTriggerDetail is one DDL trigger's Property/Value view. The
// definition is not shown here — it is multi-line, which a grid row flattens;
// the Properties dialog's Definition page is where it belongs.
func databaseTriggerDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([]string, [][]string, error) {
	dbObj, err := sc.Server.DatabaseByName(ctx, node.data.DBName)
	if err != nil {
		return nil, nil, err
	}
	t, err := dbObj.DatabaseTriggerByName(ctx, node.data.Name)
	if err != nil {
		return nil, nil, err
	}
	return propertyRows(
		"Name", t.Name,
		"Status", enabledText(t.IsEnabled),
		"Scope", "Database",
		"Events", strings.Join(t.Events, ", "),
		"Created", formatSQLDate(t.CreateDate),
		"Modified", formatSQLDate(t.ModifyDate),
	)
}
