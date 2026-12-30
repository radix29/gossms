package tui

import (
	"context"
	"fmt"
	"strconv"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/gossms/internal/tui/dashboard"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/theme"
)

// DetailBrowser shows details of the selected Object Explorer node — a Panel
// wrapping controls.DataGrid with a title bar and the SQL Server loading
// logic. Tables add a property bag and an embedded child DetailBrowser.
type DetailBrowser struct {
	// frame places the title bar, which embedded browsers omit, above the body.
	frame         *layout.TitleFrame
	title         string
	tabTitle      string
	grid          *controls.DataGrid
	active        bool
	embedded      bool
	objectPane    *objectDetailPane
	principalPane *principalDetailPane
	onRowsChanged func()
	// recovering counts the reloads of a database found RECOVERING
	// (reloadRecovering).
	recovering struct {
		node  *explorerNode
		tries int
	}

	// OnRefresh runs on a click of the title bar's refresh button — the same
	// action as F5 / Edit > Refresh. Nil makes the button a no-op.
	OnRefresh func()

	// OnRowEnter opens the selected child after the grid declines plain Enter.
	OnRowEnter func(row int) bool

	// header is the title row with the refresh button; it owns the button's
	// geometry and click.
	header *controls.HeaderBar

	// dragZone is what claimed the current gesture's press — the grid, or the
	// panel itself (the refresh button, the chart strip, a click dismissing a
	// readout) — and the rest of the gesture goes there until release (the
	// mouseDragging idiom). Hit-testing each event instead let a grid drag
	// released over the strip leave the grid latched, and a held grid press
	// drifting onto the strip pin a readout.
	dragZone            core.Gesture[dbDragZone]
	discardMouseGesture bool

	// currentNode is the node ShowNodeDetails last displayed, so Invalidate can
	// tell whether to refetch immediately or just drop the cache entry.
	currentNode       *explorerNode
	invalidationDepth int
	invalidatedNode   *explorerNode
	// freshRow is a sys.databases row its Refresh has just read, for
	// freshNode's load to use instead of reading it again (withDatabaseRow).
	freshNode *explorerNode
	freshRow  *gosmo.Database

	// cache holds the last successful fetch per node, so reselecting a node
	// already shown doesn't re-hit the network. Only a Refresh or a fresh node
	// forces a refetch (a folder reload replaces its children with new
	// *explorerNode values, which miss the cache). Final results only.
	cache map[*explorerNode]*detailResult
	// childCache is the embedded child pane's cache, owned here so it outlives
	// one object's pane; embeddedFolders is the folder nodes each object's pane
	// built, so revisiting it hits childCache. Both are dropped with the owner.
	childCache      map[*explorerNode]*detailResult
	embeddedFolders map[*explorerNode]map[nodeKey]*explorerNode
	// rowRevision counts row replacements and reorders (dismissRowMenu); a row
	// action captured under an older revision is stale.
	rowRevision uint64
	// sharedColumns is the owner's in-flight Azure SQL column read, joined by
	// the Columns child instead of a second query (tableColumnsLoad).
	sharedColumns *tableColumnsLoad

	// rowObjs borrows objects in source order (see detailResult.objs);
	// rowObject maps displayed indices through the grid's native order.
	// Every path that changes the display resets it, so it never describes the
	// previous node's rows.
	rowObjs []nodeData

	// rowObjsNode is the node rowObjs was installed for. detailMenuItems refuses a
	// Delete when it is not currentNode, so a reset missed on some new path costs
	// the menu item, not a DROP of the previous node's objects on the new node's
	// connection.
	rowObjsNode *explorerNode

	// charts are the composition bars drawn under the grid for the node on
	// screen (detail_browser_charts.go). Reset like rowObjs.
	charts []detailChart

	// tooltip is the chart readout pinned by the last click on the strip,
	// nil when none shows — see detail_browser_charts.go.
	tooltip *charts.Pin

	// sorts remembers the order picked
	// for every node, so reselecting one (a cache hit or a refetch) and a Refresh
	// keep it. Keyed by what the node stands for, not its pointer: a folder reload
	// replaces its children with new nodes, and the sort carries over to them
	// (Forget leaves it). The entries go with their connection (PurgeConn); a
	// node never sorted has none.
	sorts map[nodeSortKey]controls.GridSort

	// base borrows the loader's rows and objects; DataGrid owns their presentation.
	base         detailRows
	folderPrefix string
	// icons is the glyph set Details draws before object names, IconStyleNone
	// for none; detailIcons, when set, recomputes it at each draw.
	icons       config.IconStyle
	detailIcons func() config.IconStyle

	// reload marks a same-node refetch whose first rows preserve the retained
	// grid's view. Its old RowKey binding remains readable while loading.
	reload *explorerNode

	// run is the fetch lifecycle: which run's result is still wanted, and the
	// cancel that stops a superseded one's reads.
	run     detailRuns
	listing *listingLease
	closed  bool

	// extDir is the folder an External Data Source listing shows, "" for its
	// Location; extRoot is the cleaned Location of the listing on screen, ""
	// when none is (detail_browser_external.go).
	extDir  string
	extRoot string
}

// detailResult is a cached or in-flight-result payload for one node.
type detailResult struct {
	cols       []string
	rows       [][]string
	properties [][]string
	// objs identifies the object each row describes, for views whose rows are
	// objects: the handle the pane's Delete needs, since a row is [][]string
	// shared with every other node type and its Name cell is only a rendering. nil
	// elsewhere, which withholds Delete.
	objs []nodeData
	// charts are the composition bars drawn under the grid, empty for every
	// view that has none.
	charts       []detailChart
	err          error
	uncacheable  bool
	tableColumns *tableColumnsResult
	raw          *listingRaw
	rawOnly      bool
	// extRoot marks an External Data Source folder listing: its root; extDir
	// is the folder listed, "" for the root.
	extRoot string
	extDir  string
}

// NewDetailBrowser creates a detail browser.
func NewDetailBrowser(title string) *DetailBrowser {
	grid := controls.NewDataGrid()
	grid.SetCellCursor(true)
	grid.SetFrameEdges(true, true) // flush in the panel frame: docs/ui-rules.md § Panels
	grid.SetLeadingSeparator(theme.Active().ShowGridLeadingSeparator)
	grid.SetTrailingSeparator(theme.Active().ShowGridTrailingSeparator)
	// Numeric columns right-align; re-derived as backfilled cells land, since
	// that runs RefreshColumnWidths.
	grid.SetAutoAlign(listAutoAlign)
	db := new(DetailBrowser{
		title:           title,
		tabTitle:        title,
		grid:            grid,
		cache:           make(map[*explorerNode]*detailResult),
		childCache:      make(map[*explorerNode]*detailResult),
		embeddedFolders: make(map[*explorerNode]map[nodeKey]*explorerNode),
		sorts:           make(map[nodeSortKey]controls.GridSort),
		run:             detailRuns{pending: make(map[*explorerNode]int)},
		icons:           config.IconStyleNone,
	})
	db.frame = layout.NewTitleFrame(detailBody{db})
	db.header = newRefreshHeader(func() {
		if db.OnRefresh != nil {
			db.OnRefresh()
		}
	})
	db.frame.SetHeader(db.header)
	grid.CanSort = func() bool { return db.base.cols != nil }
	grid.OnSourceChanging = db.dismissRowMenu
	grid.OnSortChanged = func(order controls.GridSort) {
		if db.currentNode != nil {
			db.sorts[sortKeyOf(db.currentNode)] = order
		}
	}
	return db
}

// Title returns the fixed tab label (Panel interface).
func (db *DetailBrowser) Title() string { return db.tabTitle }

func (db *DetailBrowser) Bounds() core.Rect { return db.frame.Bounds() }

func (db *DetailBrowser) Focus(v bool) { db.SetActive(v) }

func (db *DetailBrowser) Focused() bool { return db.active }

// setEmbedded marks a browser hosted inside another one's detail pane, which
// omits the title bar and its refresh button.
func (db *DetailBrowser) setEmbedded(on bool) {
	db.embedded = on
	db.frame.SetTitleRow(!on)
}

// refreshButton is the title bar's refresh button as last placed; zero while
// the title row is hidden or too narrow for it.
func (db *DetailBrowser) refreshButton() core.Rect {
	if db.embedded {
		return core.Rect{}
	}
	return db.header.ActionRect()
}

// SetBounds positions the panel; embedded browsers omit the title bar.
func (db *DetailBrowser) SetBounds(x, y, w, h int) {
	db.frame.SetBounds(x, y, w, h)
}

// detailBody is the browser below its title bar: the grid or a detail pane,
// and the chart strip.
type detailBody struct{ db *DetailBrowser }

func (b detailBody) SetBounds(x, y, w, h int)   { b.db.layout() }
func (b detailBody) Draw(s tcell.Screen)        { b.db.drawBody(s) }
func (b detailBody) DrawOverlay(s tcell.Screen) { b.db.drawBodyOverlay(s) }

// SetActive marks this panel focused: the title bar's colour, and the grid's
// own, so selected rows draw as a selection rather than in the alternating-row
// grey an inactive grid falls back to — the selection is what Delete acts on.
func (db *DetailBrowser) SetActive(v bool) {
	if !v && db.objectPane != nil && db.objectPane.summary != nil {
		db.objectPane.summary.CancelMouseDrag()
	}
	db.active = v
	db.grid.Focus(v)
	if db.objectPane != nil {
		db.objectPane.focus()
	}
	if db.principalPane != nil {
		db.grid.Focus(false)
		db.syncPrincipalPane()
	}
}

func (db *DetailBrowser) Close() {
	if db == nil {
		return
	}
	db.invalidatedNode = nil
	db.closed = true
	releaseListing(db.listing)
	db.listing = nil
	db.run.supersede()
	db.sharedColumns = nil
	if db.principalPane != nil {
		db.principalPane.close()
		db.principalPane = nil
	}
	if db.objectPane != nil {
		db.objectPane.child.Close()
	}
	if !db.embedded {
		clear(db.cache)
		clear(db.childCache)
		clear(db.embeddedFolders)
	} else {
		db.currentNode = nil
		db.showEmpty()
	}
}

// Closable reports false: Object Explorer Details is a fixed, always-present
// panel, so the tab bar's [x] and Ctrl+W can't close it.
func (db *DetailBrowser) Closable() bool { return false }

// ShowNodeDetails loads detail data for node asynchronously: every fetch is a
// network round trip and this fires on every tree-selection change, so running
// it inline would freeze the app on each arrow key against a slow server. A
// node already shown is served from cache. Nil-safe like Invalidate.
//
// Whatever was in flight is cancelled first: this call supersedes it, same node
// or not.
func (db *DetailBrowser) ShowNodeDetails(app *App, node *explorerNode) {
	if db == nil || app.wake.Closed() {
		return
	}
	oldListing := db.listing
	// fetch acquires the replacement before this exact old handle is released.
	defer func() {
		if db.listing == oldListing {
			db.listing = nil
		}
		releaseListing(oldListing)
	}()
	db.closed = false
	db.run.supersede()
	db.invalidatedNode = nil
	prev := db.currentNode
	var reload *explorerNode
	if prev == node {
		reload = node
	} else {
		db.extDir = ""
	}
	// A same-node refetch of a folder listing (a drill, /.., F5) keeps /.. on
	// screen but not the rows of the folder being left.
	relist := prev == node && db.grid.ShowParentRow
	db.currentNode = node
	if db.preparePrincipalPane(app, node) {
		db.title = detailTitle(app, node)
		db.syncPrincipalPane()
		db.principalPane.activate(db.principalPane.group.ActiveIndex())
		return
	}
	db.prepareObjectPane(app, node)
	db.reload = nil
	if prev != node {
		db.grid.SetData(nil, nil)
	}
	order := db.sorts[sortKeyOf(node)]
	if db.grid.Sort() != order {
		db.grid.SetSort(order)
	}

	if node == nil {
		db.showEmpty()
		return
	}

	db.title = detailTitle(app, node)
	sc := resolveConn(node)
	if db.embedded {
		db.updateEmbeddedFilter(app, sc, node)
	}

	if node.Retired() || node.Parent != nil && node.Parent.Retired() || !app.isConnected(sc) {
		// Not showEmpty: that rewrites the title, and this pane is showing a node.
		// Everything else it drops still has to go, or the status row sits under the
		// previous node's charts with its row objects live and the context menu
		// offers Delete on one of them.
		//
		// Reached when a node outlives its connection's close: a peer connection
		// closed under a node still in the tree, or a selection change queued behind
		// one. File > Disconnect goes to showEmpty.
		db.resetForNewNode()
		db.extDir = ""
		db.grid.SetFillLastColumn(true)
		db.grid.SetData([]string{"Property", "Value"}, [][]string{{"Status", "Not connected"}})
		if db.objectPane != nil {
			db.objectPane.setProperties([][]string{{"Status", "Not connected"}})
			db.objectPane.child.ShowNodeDetails(app, nil)
		}
		return
	}

	if cached, ok := db.cache[node]; ok && !cached.rawOnly &&
		(cached.raw == nil || app.listingSourceLive(cached.raw.source)) {
		db.applyResult(cached)
		return
	}

	// A different node's rows must not stay on screen under "Loading...": the
	// fetch can take childFetchTimeout, and until it lands the context menu and
	// Show Value would pair those rows with this node's connection (a Delete of
	// the previous node's objects on this node's server). A Refresh of the node on
	// screen keeps its rows but not their objects, as nothing pins which of them
	// the reload removes.
	if prev == node && !relist {
		// Before resetForNewNode, which drops the rows this reads.
		db.reload = reload
	}
	// The listing's own columns, for its placeholder: resetForNewNode forgets
	// which listing it was.
	relistCols := extColumns
	if isStorageURL(db.extRoot) {
		relistCols = storageColumns
	}
	db.resetForNewNode()
	if prev != node {
		db.grid.SetFillLastColumn(false)
		db.grid.SetData(nil, nil)
		if node.data.Type == NodeExternalDataSource || node.data.Type == NodeOneLakeFiles {
			db.grid.SetData([]string{"Property", "Value"}, [][]string{{"Status", "Loading..."}})
		}
	}
	if relist {
		db.grid.SetData(relistCols, [][]string{{"Loading..."}})
		db.grid.ShowParentRow = true
	}
	db.grid.SetStatus("Loading...")
	ctx, seq := db.run.begin(sc.Server.Context(), node)
	db.fetch(ctx, app, sc, node, seq)
}

// updateEmbeddedFilter gives an embedded folder the filter its live tree twin
// carries (the saved one when it has none), dropping its cached result when
// the filter changed.
func (db *DetailBrowser) updateEmbeddedFilter(app *App, sc *dbconn.ServerConn, node *explorerNode) {
	previous := node.data.Filter
	node.data.Filter = nil
	if real := drillChild(node.Parent, func(n *explorerNode) bool {
		return n.data.key() == node.data.key()
	}); real != nil {
		node.data.Filter = real.data.Filter
	} else {
		app.restoreFilters(sc, []*explorerNode{node})
	}
	if previous != node.data.Filter {
		delete(db.cache, node)
	}
}

// showEmpty resets the panel to its nothing-selected state.
func (db *DetailBrowser) showEmpty() {
	db.preparePrincipalPane(nil, nil)
	db.prepareObjectPane(nil, nil)
	db.title = "Object Explorer Details"
	db.grid.SetFillLastColumn(false)
	db.grid.SetData([]string{"Name", "Type"}, nil)
	db.resetForNewNode()
	db.extDir = ""
}

// resetForNewNode drops everything that described the node leaving the screen.
// applyResult and postPartial reset the same fields by installing new ones;
// every path that installs none (showEmpty, and the "Not connected" and loading
// branches of ShowNodeDetails) calls this instead.
//
// setCharts, not `db.charts = nil`: it also re-splits the panel, giving the
// grid the rows the strip held, and drops the pinned tooltip, which nothing
// else clears.
func (db *DetailBrowser) resetForNewNode() {
	db.rowObjs, db.rowObjsNode = nil, nil
	db.clearRows()
	db.setCharts(nil)
	db.extRoot = ""
	db.grid.ShowParentRow = false
}

// applyResult renders a completed (cached or freshly finished) result.
func (db *DetailBrowser) applyResult(r *detailResult) {
	// extRoot before showRows, which reads it; a result that is no listing ends
	// the folder navigation, and a listing says which folder it is (not the one
	// asked for when the Location changed under it).
	db.extRoot = r.extRoot
	defer func() {
		db.grid.ShowParentRow = r.extRoot != ""
		db.extDir = r.extDir
	}()
	if r.err != nil {
		db.reload = nil
		db.resetForNewNode()
		db.grid.SetError(displayError(r.err))
		if db.objectPane != nil {
			db.objectPane.setProperties([][]string{{"Status", displayError(r.err).Error()}})
			db.objectPane.child.ShowNodeDetails(db.objectPane.app, nil)
		}
		if db.onRowsChanged != nil {
			db.onRowsChanged()
		}
		return
	}
	db.setCharts(r.charts)
	db.showRows(r.cols, r.rows, r.objs)
	if db.objectPane != nil {
		db.objectPane.setProperties(r.properties)
	}
}

// setCharts installs the chart strip for what is now on screen and re-splits
// the panel: the strip's presence decides the grid's height, and the two are
// set together so a repaint never draws a grid over it.
func (db *DetailBrowser) setCharts(c []detailChart) {
	db.charts = c
	db.layout()
}

// setRowObjects installs the row-to-object mapping for what is now on screen,
// and refuses one that does not line up with the rows: the pane deletes by row
// index, so a mapping one short would delete the *next* row's object. Losing
// Delete is the safe failure; the wrong DROP is not.
func (db *DetailBrowser) setRowObjects(rows [][]string, objs []nodeData) {
	if len(objs) != len(rows) {
		db.rowObjs, db.rowObjsNode = nil, nil
		return
	}
	db.rowObjs, db.rowObjsNode = objs, db.currentNode
}

func (db *DetailBrowser) rowObject(row int) (nodeData, bool) {
	index := db.grid.SourceRow(row)
	if db.rowObjsNode != db.currentNode || index < 0 || index >= len(db.rowObjs) {
		return nodeData{}, false
	}
	return db.rowObjs[index], true
}

// isPropertyValueColumns reports whether cols is the Property/Value shape of a
// single-record detail view rather than a list of rows, which decides whether
// the Value column stretches to fill the panel.
func isPropertyValueColumns(cols []string) bool {
	return len(cols) == 2 && cols[0] == "Property" && cols[1] == "Value"
}

// Retitle re-reads the title from node's label when node is the one shown. A
// label re-read in place (the Resource Governor and Database Mail nodes' state)
// lands after the Refresh that re-fetched the grid, which titled the pane with
// the old label. Nil-safe like Invalidate.
func (db *DetailBrowser) Retitle(app *App, node *explorerNode) {
	if db == nil || node == nil || db.currentNode != node {
		return
	}
	db.title = detailTitle(app, node)
	if p := db.objectPane; p != nil && p.node == node && hasFunctionParametersDetails(resolveConn(node), node) {
		for _, row := range p.properties {
			if len(row) > 1 && row[0] == "Return Type" && row[1] != "" {
				db.title += " RETURNING " + row[1]
				break
			}
		}
	}
}

// detailTitle names the selected object after the shared connection caption.
func detailTitle(app *App, node *explorerNode) string {
	prefix := "Object Explorer Details"
	if sc := resolveConn(node); sc != nil {
		prefix = dashboard.ConnectionTitle(connectionHeader(app, sc))
		if node.Parent == nil && node.data.Type == NodeServer {
			return prefix
		}
	}
	return fmt.Sprintf("%s — %s", prefix, node.label)
}

// Invalidate drops any cached detail data for node, so every Refresh action
// reaches the Detail Browser and not just the tree. A node on screen is
// refetched at once rather than on reselect. Nil-safe.
func (db *DetailBrowser) Invalidate(app *App, node *explorerNode) {
	if node == nil {
		return
	}
	sc := resolveConn(node)
	owner := node
	if !objectDetailEnabled(owner.data.Type) {
		owner = node.Parent
	}
	ownerRefresh := objectDetailEnabled(node.data.Type)
	countRefresh := node.data.Type == NodeColumns || node.data.Type == NodeViewColumns
	matches := func(n *explorerNode) bool {
		if resolveConn(n) != sc {
			return false
		}
		if n.data.key() == node.data.key() {
			return true
		}
		if schemaDetailDependsOn(n, node.data) {
			return true
		}
		if owner == nil || !objectDetailEnabled(owner.data.Type) {
			return false
		}
		if countRefresh && n.data.key() == owner.data.key() {
			return true
		}
		return ownerRefresh && n.Parent != nil && n.Parent.data.key() == owner.data.key()
	}
	if db != nil && db.objectPane != nil {
		if node == db.currentNode || db.objectPane.matches(matches) {
			db.objectPane.cancelDrill()
		}
	}
	db.InvalidateWhere(app, matches)
}

// InvalidateWhere drops every cached and pending entry whose node matches, and
// refetches the one on screen: Invalidate for a change that stales a class of
// nodes.
//
// The predicate runs over cached nodes and over currentNode separately: a node
// whose fetch failed or is in flight has no cache entry and is still the one on
// screen.
func (db *DetailBrowser) InvalidateWhere(app *App, match func(*explorerNode) bool) {
	db.batchInvalidations(app, func() {
		app.retireListings(match)
		if db != nil {
			db.invalidateWhere(app, match, false)
		}
	})
}

// A projection/summary refresh keeps certified listing data, but never treats
// its old rich rows as a cache hit. Wrappers are replaced, not mutated.
func (db *DetailBrowser) invalidateProjection(app *App, match func(*explorerNode) bool) {
	if db == nil {
		return
	}
	db.batchInvalidations(app, func() { db.invalidateWhere(app, match, true) })
}

func (db *DetailBrowser) invalidateWhere(app *App, match func(*explorerNode) bool, projection bool) {
	if !db.embedded {
		app.explorer.staleDetailFolders(match, !projection)
	}
	tableChanged := db.objectPane != nil && db.objectPane.matches(match)
	if db.principalPane != nil {
		tableChanged = db.principalPane.invalidate(match) || tableChanged
	}
	if db.objectPane != nil {
		db.objectPane.child.invalidateWhere(app, match, projection)
	}
	drop := func(cache map[*explorerNode]*detailResult, node *explorerNode) {
		if r := cache[node]; projection && r != nil && r.raw != nil && app.listingSourceLive(r.raw.source) {
			cache[node] = &detailResult{raw: r.raw, rawOnly: true}
		} else {
			delete(cache, node)
		}
	}
	for node := range db.cache {
		if match(node) {
			drop(db.cache, node)
			db.run.forget(node)
		}
	}
	for node := range db.childCache {
		if match(node) {
			drop(db.childCache, node)
		}
	}
	for node := range db.run.pending {
		if match(node) {
			db.run.forget(node)
		}
	}
	if db.currentNode != nil && (match(db.currentNode) || tableChanged) {
		if drill := app.explorer.drill; drill != nil && drill.source == db {
			app.explorer.drill = nil
		}
		db.sharedColumns = nil
		drop(db.cache, db.currentNode)
		db.run.forget(db.currentNode)
		db.refetchInvalidated(app, db.currentNode)
	}
}

func (db *DetailBrowser) refetchInvalidated(app *App, node *explorerNode) {
	if db.invalidationDepth > 0 {
		db.invalidatedNode = node
		return
	}
	if app.listings.batchDepth > 0 {
		for _, request := range app.listings.refetches {
			if request.browser == db && request.node == node {
				return
			}
		}
		app.listings.refetches = append(app.listings.refetches, listingRefetch{db, node})
		return
	}
	db.ShowNodeDetails(app, node)
}

func (db *DetailBrowser) batchInvalidations(app *App, action func()) {
	app.listings.batchDepth++
	defer func() {
		app.listings.batchDepth--
		app.flushListingInvalidations()
	}()
	if db == nil {
		action()
		return
	}
	db.invalidationDepth++
	var child *DetailBrowser
	if db.objectPane != nil {
		child = db.objectPane.child
		child.invalidationDepth++
	}
	defer func() {
		// Restart the owner before its child joins the fresh shared metadata load.
		db.endInvalidations(app)
		if child != nil {
			child.endInvalidations(app)
		}
	}()
	action()
}

func (db *DetailBrowser) endInvalidations(app *App) {
	db.invalidationDepth--
	if db.invalidationDepth != 0 {
		return
	}
	node := db.invalidatedNode
	db.invalidatedNode = nil
	if node != nil && db.currentNode == node {
		db.refetchInvalidated(app, node)
	}
}

// Forget drops every cached and pending entry for nodes that have left the tree
// (the tree's OnRelease, set in NewObjectExplorer, calls it for the nodes a
// Reload replaced or a disconnect removed), so neither map holds them alive
// until the connection closes. A released current owner is detached immediately;
// a surviving tree placeholder need not send a replacement selection. After a disconnect's
// PurgeConn it finds nothing left to drop. Nil-safe.
func (db *DetailBrowser) Forget(nodes []*explorerNode) {
	if db == nil {
		return
	}
	for _, n := range nodes {
		if db.listing != nil && (db.listing.owner == n || db.listing.source.owner == n) {
			releaseListing(db.listing)
			db.listing = nil
		}
		if db.run.node == n {
			db.run.stop()
		}
		delete(db.cache, n)
		db.run.forget(n)
		for _, folder := range db.embeddedFolders[n] {
			delete(db.childCache, folder)
		}
		delete(db.embeddedFolders, n)
		if db.currentNode == n {
			db.run.supersede()
			db.currentNode = nil
			db.showEmpty()
		}
	}
}

// RefreshCurrent re-fetches whatever node the panel is showing, independently of
// the tree's selection — what the title bar's refresh button runs. Nil-safe.
func (db *DetailBrowser) RefreshCurrent(app *App) {
	if db == nil || db.currentNode == nil {
		return
	}
	db.Invalidate(app, db.currentNode)
}

// PurgeConn drops every cached and pending entry belonging to sc, whose nodes
// are about to leave the tree, so neither map holds a disconnected server's
// nodes and rows for the session's life. Nil-safe.
func (db *DetailBrowser) PurgeConn(sc *dbconn.ServerConn) {
	if db == nil {
		return
	}
	if db.listing != nil && db.listing.source.scope.conn == sc {
		releaseListing(db.listing)
		db.listing = nil
	}
	if db.objectPane != nil {
		db.objectPane.child.PurgeConn(sc)
	}
	// supersede, not stop: the run belongs to a connection being torn down, so its
	// result has nowhere to go and must not stay current. The currentNode branch
	// below covers this only while ShowNodeDetails assigns currentNode in the same
	// call that begins the run, an invariant nothing pins. See
	// TestDetailBrowserPurgeConnSupersedes.
	if db.run.node != nil && resolveConn(db.run.node) == sc {
		db.run.supersede()
	}
	for node := range db.cache {
		if resolveConn(node) == sc {
			delete(db.cache, node)
		}
	}
	for node := range db.childCache {
		if resolveConn(node) == sc {
			delete(db.childCache, node)
		}
	}
	for owner := range db.embeddedFolders {
		if resolveConn(owner) == sc {
			delete(db.embeddedFolders, owner)
		}
	}
	for k := range db.sorts {
		if k.conn == sc {
			delete(db.sorts, k)
		}
	}
	for node := range db.run.pending {
		if resolveConn(node) == sc {
			db.run.forget(node)
		}
	}
	if db.currentNode != nil && resolveConn(db.currentNode) == sc {
		// Disconnecting the last server empties the tree and fires no OnSelect, so
		// nothing else repaints the grid and it keeps showing the disconnected
		// server's rows. Superseding also drops the result of the fetch stopped
		// above.
		db.currentNode = nil
		db.run.supersede()
		db.showEmpty()
	}
}

// Draw renders the header, grid and optional Table detail panes.
func (db *DetailBrowser) Draw(s tcell.Screen) {
	db.DrawContent(s)
	db.DrawOverlay(s)
}

func (db *DetailBrowser) DrawContent(s tcell.Screen) {
	if db.principalPane != nil {
		db.syncPrincipalPane()
		db.principalPane.group.DrawContent(s)
		return
	}
	if !db.embedded {
		setRefreshHeader(db.header, dashboard.Header{Instance: db.title}, db.active, db.OnRefresh == nil)
	}
	db.frame.DrawContent(s, "")
}

func (db *DetailBrowser) drawBody(s tcell.Screen) {
	prefix := theme.Active().GridFolderPrefix
	icons := config.IconStyleNone
	if db.detailIcons != nil {
		icons = db.detailIcons()
	}
	if prefix != db.folderPrefix || icons != db.icons {
		db.folderPrefix, db.icons = prefix, icons
		db.grid.RefreshColumnWidths()
	}
	if r := db.grid.Bounds(); r.W > 0 && r.H > 0 {
		db.grid.SetLeadingSeparator(theme.Active().ShowGridLeadingSeparator)
		db.grid.SetTrailingSeparator(theme.Active().ShowGridTrailingSeparator)
		db.grid.Draw(s)
	}
	if db.objectPane != nil {
		db.objectPane.draw(s)
	}
	db.drawCharts(s)
}

func (db *DetailBrowser) DrawOverlay(s tcell.Screen) {
	if db.principalPane != nil {
		db.principalPane.group.DrawOverlay(s)
		return
	}
	db.frame.DrawOverlay(s)
}

func (db *DetailBrowser) drawBodyOverlay(s tcell.Screen) {
	if db.objectPane != nil {
		db.objectPane.focusGroup.DrawOverlay(s)
	}
	db.drawChartTooltip(s)
	// After the strip: the grid's "Show Value" viewer and cell menu open over
	// the whole panel, chart rows included.
	if db.objectPane == nil {
		db.grid.DrawOverlay(s)
	}
}

// HandleKey closes a pinned chart readout on Escape, refreshes on F5, and gives
// the grid first refusal before opening a selected child. Escape is claimed
// only while a box is showing: with none it belongs to whatever the panel is
// inside.
func (db *DetailBrowser) HandleKey(ev *tcell.EventKey) bool {
	if p := db.principalPane; p != nil {
		db.syncPrincipalPane()
		if !p.group.OverlayActive() && ev.Key() == tcell.KeyF5 && db.OnRefresh != nil {
			db.OnRefresh()
			return true
		}
		return p.group.HandleKey(ev)
	}
	if db.objectPane != nil {
		return db.objectPane.handleKey(ev)
	}
	if ev.Key() == tcell.KeyEscape && db.tooltip != nil {
		db.tooltip = nil
		return true
	}
	if !db.grid.OverlayActive() && ev.Key() == tcell.KeyF5 && db.OnRefresh != nil {
		db.OnRefresh()
		return true
	}
	if !db.grid.OverlayActive() {
		r := db.grid.Bounds()
		if (r.W <= 0 || r.H <= 3) && !db.grid.ParentRowAt(r.X, r.Y+1) {
			return false
		}
	}
	return db.handleGridKey(ev)
}

func (db *DetailBrowser) handleGridKey(ev *tcell.EventKey) bool {
	if db.grid.HandleKey(ev) {
		return true
	}
	if ev.Key() == tcell.KeyEnter && ev.Modifiers() == tcell.ModNone && db.OnRowEnter != nil {
		if row := db.grid.SelectedRow(); row >= 0 {
			return db.OnRowEnter(row)
		}
	}
	return false
}

// dbDragZone names what owns the current mouse gesture.
type dbDragZone int

const (
	dbZoneGrid  dbDragZone = iota
	dbZonePanel            // the panel acted on the press; the rest of the gesture is swallowed
)

// OverlayActive implements layout.OverlayPanel: the grid's cell menu or Show
// Value popup is open, so a press anywhere on screen reaches it first.
func (db *DetailBrowser) OverlayActive() bool {
	if db.principalPane != nil {
		return db.principalPane.group.OverlayActive()
	}
	if p := db.objectPane; p != nil {
		return p.focusGroup.OverlayActive()
	}
	return db.grid.OverlayActive()
}

func (db *DetailBrowser) inertParentAt(x, y int) bool {
	return db.grid.ParentRowAt(x, y) && db.grid.CanNavigateParent != nil && !db.grid.CanNavigateParent()
}

// HandleMouse fires OnRefresh for a press on the title bar's refresh button,
// pins or dismisses a chart readout for one on the strip, and delegates the
// rest to the grid.
func (db *DetailBrowser) HandleMouse(ev *tcell.EventMouse) bool {
	if db.discardMouseGesture {
		if ev.Buttons() != tcell.ButtonNone {
			return true
		}
		db.discardMouseGesture = false
		db.dragZone.Release()
	}
	if db.principalPane != nil {
		db.syncPrincipalPane()
		return db.principalPane.group.HandleMouse(ev)
	}
	if db.objectPane != nil {
		return db.objectPane.handleMouse(ev)
	}
	if ev.Buttons() == tcell.ButtonNone {
		// The release reaches the grid wherever it lands, strip and refresh
		// button included, so its latch can't stick (invariant 5).
		db.dragZone.Release()
		return db.grid.HandleMouse(ev)
	}
	// The grid's "Show Value" viewer and cell menu open over the whole panel,
	// chart rows included, so they get first refusal.
	if db.grid.OverlayActive() {
		return db.grid.HandleMouse(ev)
	}
	if zone, held := db.dragZone.Owner(); held {
		// The grid takes every button mid-gesture, the wheel included.
		return zone == dbZonePanel || db.grid.HandleMouse(ev)
	}
	mx, my := ev.Position()
	strip := db.chartsRect()
	if ev.Buttons() == tcell.Button1 {
		switch {
		case db.tooltip != nil:
			// A showing box is dismissed by the next click wherever it lands, so one
			// click never both closes a box and opens another.
			db.grid.ResetParentClickPair()
			db.dragZone.Arm(ev, dbZonePanel)
			db.tooltip = nil
			return true
		case strip.Contains(mx, my):
			db.grid.ResetParentClickPair()
			db.dragZone.Arm(ev, dbZonePanel)
			db.tooltip = db.pinChartTooltip(mx, my)
			return true
		case db.frame.HandleHeaderMouse(ev, true):
			// The header ran its refresh action (or refused a disabled one).
			db.grid.ResetParentClickPair()
			db.dragZone.Arm(ev, dbZonePanel)
			return true
		}
		db.dragZone.Arm(ev, dbZoneGrid)
		return db.grid.HandleMouse(ev)
	}
	if strip.Contains(mx, my) {
		// The strip is not the grid: a wheel or right-click on it must not
		// scroll or select behind the charts.
		return true
	}
	return db.grid.HandleMouse(ev)
}

// FocusedClipboardTarget implements core.ClipboardHost: the grid, but only
// while its "Show Value" viewer is open — the one time it holds a selection.
// Otherwise nil, so Ctrl+C in Object Explorer Details leaves the clipboard
// alone rather than copying the cell under the cursor.
func (db *DetailBrowser) FocusedClipboardTarget() core.ClipboardTarget {
	if db.principalPane != nil {
		return db.principalPane.group.FocusedClipboardTarget()
	}
	if p := db.objectPane; p != nil {
		if p.tabs != nil && (p.focusGroup.Selected() == objectChild || p.tabs.OverlayActive()) {
			return p.tabs.FocusedClipboardTarget()
		}
		if p.definition != nil && p.definition.Focused() {
			return p.definition
		}
		return nil
	}
	if db.grid.HasSelection() {
		return db.grid
	}
	return nil
}

// newDetailBrowser builds the Object Explorer Details panel wired to this
// app: the title bar's refresh button, the Query Store reports' "Query" column
// opening its full statement in a query panel, the cell menu's Delete over
// the selected rows (detail_browser_ops.go) and, above it, the sort items
// (detail_browser_sort.go).
func (a *App) newDetailBrowser() *DetailBrowser {
	db := NewDetailBrowser("Object Explorer Details")
	db.detailIcons = a.detailIconStyle
	db.OnRefresh = func() { db.RefreshCurrent(a) }
	db.OnRowEnter = func(row int) bool { return db.enterExtFolder(a, row) || a.enterDetailRow(db, row) }
	// A folder listing navigates its folders first; while one loads (/.. shown,
	// no root yet) /.. does nothing.
	db.grid.CanNavigateParent = func() bool {
		return !(db.grid.ShowParentRow && db.extRoot == "") && (db.extDir != "" || a.detailParent(db) != nil)
	}
	db.grid.OnParentClick = func() {
		if db.extDir != "" {
			db.extUp(a)
			return
		}
		if parent := a.detailParent(db); parent != nil {
			a.explorer.tree.Select(parent)
		}
	}
	// A double-click navigates into the row's child node, as in SSMS; a row
	// standing for none shows the clicked cell's value (detail_browser_drill.go).
	db.grid.OnRowDoubleClick = func(row int) {
		if db.enterExtFolder(a, row) {
			return
		}
		if !a.enterDetailRow(db, row) {
			db.grid.ShowValue()
		}
	}
	db.grid.OnShowValue = func(col int, column, value string) bool {
		return db.showQueryStoreValue(a, col, column, value)
	}
	db.grid.OnMenuItems = func() []controls.MenuItem {
		return a.detailMenuItems(db)
	}
	return db
}

// detailIconStyle is the glyph set Object Explorer Details draws before
// object names: the Object Explorer icon style when the active palette asks
// for item icons in catalog grids (ShowGridItemIcons, Classic's SSMS 2012 look),
// IconStyleNone otherwise.
func (a *App) detailIconStyle() config.IconStyle {
	if !theme.Active().ShowGridItemIcons {
		return config.IconStyleNone
	}
	return a.cfg.IconStyle
}

// showQueryStoreValue is the grid's "Show Value" hook. On a Query Store report's
// Query column it re-reads the statement from the server by the row's query id
// rather than opening the cell.
//
// The cell cannot be opened: queryStoreOneLine collapses the statement onto one
// line for the grid, so a `-- comment` anywhere in it swallows every line after
// it. This grid holds only [][]string, shared with every other node type, so the
// id is the only handle back to the statement (QueryStorePanel keeps the real text
// and needs no round trip).
//
// Every path that cannot produce an id (another column, another node type, a row
// whose id cell is a dash) falls through to the flattened cell.
func (db *DetailBrowser) showQueryStoreValue(a *App, col int, column, value string) bool {
	if column != qsQueryColumn || db.currentNode == nil ||
		db.currentNode.data.Type != NodeQueryStoreReport {
		return a.showSQLCellValue(col, column, value)
	}
	node := db.currentNode
	sc := resolveConn(node)
	idCol := db.grid.ColumnIndex(qsQueryIDColumn)
	// By name, never by position: these grids are built from whatever the
	// loader returned, and the reports do not share one column list.
	cells := db.grid.Row(db.grid.SelectedRow())
	if sc == nil || idCol < 0 || idCol >= len(cells) {
		return a.showSQLCellValue(col, column, value)
	}
	queryID, err := strconv.ParseInt(cells[idCol], 10, 64)
	if err != nil {
		return a.showSQLCellValue(col, column, value)
	}
	dbName := node.data.DBName
	a.setStatus(fmt.Sprintf("Reading the text of query %d...", queryID))
	// safego, not safegoRepair: nothing is latched here. The status line is the
	// only thing written before the read, and the next action overwrites it.
	a.safego("reading a Query Store query's text", func() {
		ctx, cancel := context.WithTimeout(sc.Server.Context(), childFetchTimeout)
		defer cancel()
		text, err := queryStoreQueryText(ctx, sc, dbName, queryID)
		a.postAndWake(func() {
			if err != nil {
				a.setStatus(fmt.Sprintf("Query %d: %v", queryID, displayError(err)))
				return
			}
			if text == "" {
				// Query Store no longer holds the statement; only the flattened cell is
				// left.
				text = value
			}
			a.openValuePanel(column, format.LangSQL, text)
		})
	})
	return true
}
