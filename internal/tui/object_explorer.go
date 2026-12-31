package tui

import (
	"slices"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
)

// explorerItem is the tree bookkeeping controls.TreeModel keeps in every
// explorerNode (Parent, Children, Expanded, Loaded, ID, Retired). An alias, so
// the embedded field, and a literal setting it, read explorerItem.
type explorerItem = controls.TreeItem[*explorerNode]

// explorerNode is one node of Object Explorer's tree. It owns the SQL Server
// data (Type, Schema, DBName, the load guard); the tree structure and its
// lazy loading are the embedded explorerItem's, run by ObjectExplorer.tree.
type explorerNode struct {
	explorerItem
	label string
	data  nodeData

	// flat and groups are a groupedFolderTypes folder's Group by Schema state:
	// flat is its loaded children in the loader's order, the source children is
	// derived from, and groups the schema nodes last built from it, kept once
	// retired so a rebuilt group comes back expanded. See applyGrouping.
	flat   []*explorerNode
	groups []*explorerNode

	// load guards this node's in-flight fetch of its children (App.loadChildren): a
	// result arriving after a newer fetch started drops itself, and the superseded
	// fetch is cancelled outright. See latest.
	load latest
	// stateLoad is independent: refreshing an in-place label must not cancel
	// the same node's children read, or accept an older state afterward.
	stateLoad latest
	// detailsStale marks a folder a Details invalidation left out of date
	// without reloading the tree; the next Details drill reloads it first.
	detailsStale bool
}

// snapshot returns a detached copy of n carrying only what a loader reads: its
// label and its nodeData, by value. Every background fetch takes one instead of
// the live node, because the UI goroutine writes n.data while the fetch runs
// (applyNodeFilter sets data.Filter, and the object ops write it too), so
// reading it from the fetch is a data race, not merely stale. The live node
// still travels alongside as the identity the posted callback keys off, but
// nothing dereferences it off the UI goroutine.
//
// The explorerItem (id, parent, children) is deliberately dropped: no loader
// reads it, and leaving it out stops a snapshot being used as a tree node by
// mistake.
func (n *explorerNode) snapshot() *explorerNode {
	return &explorerNode{label: n.label, data: n.data}
}

// ObjectExplorer wraps a tuikit controls.TreeView, driven by a
// controls.TreeModel over explorerNodes: the model owns the lazy-tree mechanics
// (IDs, the "Loading..." row, retiring a replaced subtree, putting the
// selection back after a rebuild); ObjectExplorer supplies what a node means,
// how its children load, and where a renamed object's selection goes.
type ObjectExplorer struct {
	app  *App
	view *controls.TreeView
	tree *controls.TreeModel[*explorerNode]

	// contextConn and contextDB are the active query panel's connection and
	// database as of the last syncActiveDatabase: nil and "" when the active
	// tab is not a connected query panel. row matches by IdentityKey
	// (onExplorerConnection), but a pointer suffices here: a panel's conn is
	// only ever replaced by a connect, so every identity change is a new
	// pointer, and a reconnect under the same identity costs one spare rebuild.
	contextConn *db.ServerConn
	contextDB   string
	// selectedDB is the database node the selection is on or inside, as of the
	// last syncActiveDatabase (nil outside every database); row draws it Bold.
	selectedDB *explorerNode

	// follow is a rename's or Move to Schema's forwarding address (see Follow),
	// pending until the reload of the folder it names lands.
	follow *followHint

	// drill is an Object Explorer Details double-click waiting for its folder's
	// children to load (DrillInto), cleared on selection or a relevant collapse.
	drill *drillHint
	// suppressDetailActivation keeps a drill landing late from activating its
	// target or switching tabs away from one the user picked meanwhile.
	suppressDetailActivation bool
}

// NewObjectExplorer creates the object explorer panel.
func NewObjectExplorer(app *App) *ObjectExplorer {
	oe := &ObjectExplorer{app: app, view: controls.NewTreeView()}
	oe.view.SetHideInactiveSelection(true)
	oe.view.SetContentLeftPadding(1)
	// Its right border is the explorer | panels splitter bar (newVerticalSplitter),
	// whose drag takes every press on it: the scrollbar can't live there.
	oe.view.SetInsetScrollbar(true)
	oe.view.SetRootContentLeftPadding(0)
	oe.view.SetConnectedBranches(oe.connectedBranches())
	oe.tree = controls.NewTreeModel[*explorerNode](oe.view)
	collapse := oe.view.OnCollapse
	oe.view.OnCollapse = func(id controls.TreeNodeID) {
		if h := oe.drill; h != nil {
			for n := h.parent; n != nil; n = n.Parent {
				if n.ID() == id {
					oe.drill = nil
					break
				}
			}
		}
		collapse(id)
	}
	oe.tree.Row = oe.row
	oe.tree.Placeholder = func(*explorerNode) controls.TreeNode {
		return controls.TreeNode{Label: "Loading...", Icon: oe.icon(nodeData{Type: NodeLoading}, false)}
	}
	oe.tree.Load = app.loadChildren
	oe.tree.Same = sameObject
	oe.tree.Redirect = oe.redirect
	oe.tree.OnSelect = oe.handleSelect
	oe.tree.OnReselect = oe.handleReselect
	// Retirement ends both the in-flight load and Details ownership before
	// the tree rebuild. Release cancels again: a stale row could start a load.
	oe.tree.OnRetire = func(n *explorerNode) {
		oe.app.forgetListingOwner(n)
		n.load.Abandon()
		n.stateLoad.Abandon()
		oe.app.detailBrowser.Forget([]*explorerNode{n})
	}
	oe.tree.OnRelease = func(ns []*explorerNode) {
		for _, n := range ns {
			oe.app.forgetListingOwner(n)
			n.load.Abandon()
			n.stateLoad.Abandon()
		}
		oe.app.detailBrowser.Forget(ns)
	}
	oe.view.SetTitle("Object Explorer")
	// The mouse surface of Group by Schema (Alt+G, View menu): "[⋮]" for the
	// flat list, "[Σ]" while grouped.
	oe.view.SetTitleButton("⋮", "Σ",
		func() bool { return app.groupBySchema },
		func() { app.toggleGroupBySchema() })
	oe.view.SetTitleButtonTip("Group by Schema (Alt+G)")
	oe.view.SetCloseButton(app.hideExplorer)
	oe.view.OnRightClick = oe.handleRightClick
	oe.view.OnActivate = oe.handleActivate
	return oe
}

func (oe *ObjectExplorer) SetBounds(x, y, w, h int)              { oe.view.SetBounds(x, y, w, h) }
func (oe *ObjectExplorer) Focus(v bool)                          { oe.view.Focus(v) }
func (oe *ObjectExplorer) DrawOverlay(s tcell.Screen)            { oe.view.DrawOverlay(s) }
func (oe *ObjectExplorer) HandleMouse(ev *tcell.EventMouse) bool { return oe.view.HandleMouse(ev) }

func (oe *ObjectExplorer) Draw(s tcell.Screen) { oe.view.Draw(s) }

// HandleKey is the tree's. A key that opens the node's context menu
// (Shift+F10, the Menu key, Ctrl+Space) leaves it on its first item, so
// Enter acts at once and Down moves to the second — the grids' Ctrl+Space
// cell menu does the same; a right-click leaves the highlight to the
// pointer.
func (oe *ObjectExplorer) HandleKey(ev *tcell.EventKey) bool {
	menu := oe.app.contextMenu
	open := menu.OverlayActive()
	handled := oe.view.HandleKey(ev)
	if !open && menu.OverlayActive() {
		hoverFirstItem(menu)
	}
	return handled
}

// hoverFirstItem puts m's keyboard cursor on its first selectable item: not
// a divider, not disabled (what ContextMenu.SetHover accepts).
func hoverFirstItem(m *controls.ContextMenu) {
	for i, it := range m.Items() {
		if !it.Divider && (it.Enabled == nil || it.Enabled()) {
			m.SetHover(i)
			return
		}
	}
}

// syncActiveDatabase rebuilds the tree when the active query panel's
// connection or database, or the database the selection is in, differs from
// the last call's, so row's marks on those databases follow them. App.handleEvent
// runs it after every event and every drained post — every way they change
// (tab switch, connect, close, setResult, changeDatabase, a selection move or
// a reload re-creating the node) — rather than Draw: state is set in the
// handler, never in Draw (docs/ui-rules.md § Mouse).
func (oe *ObjectExplorer) syncActiveDatabase() {
	var conn *db.ServerConn
	var database string
	if oe.app.panels != nil {
		if qp := oe.app.activeQueryPanel(); qp != nil && qp.connected() {
			conn, database = qp.conn, qp.database
		}
	}
	var selectedDB *explorerNode
	if sel, ok := oe.tree.SelectedOwner(); ok {
		selectedDB = databaseNodeOf(sel)
	}
	if conn != oe.contextConn || database != oe.contextDB || selectedDB != oe.selectedDB {
		oe.contextConn, oe.contextDB, oe.selectedDB = conn, database, selectedDB
		oe.rebuild()
	}
}

// databaseNodeOf is n itself or its nearest ancestor that is a database node,
// or nil when n is not inside one.
func databaseNodeOf(n *explorerNode) *explorerNode {
	for ; n != nil; n = n.Parent {
		if n.data.Type == NodeDatabase {
			return n
		}
	}
	return nil
}

// AddRoot adds a new server root node and selects it, so Object Explorer Details
// populates immediately after a connect (controls.TreeModel.AddRoot).
func (oe *ObjectExplorer) AddRoot(label string, sc *db.ServerConn) *explorerNode {
	n := &explorerNode{label: label, data: nodeData{Type: NodeServer, conn: sc}}
	oe.tree.AddRoot(n)
	return n
}

// rebuild projects the tree into the TreeView and puts the selection back
// (controls.TreeModel.Rebuild): after anything that changes what a row shows.
func (oe *ObjectExplorer) rebuild() {
	oe.tree.RebuildWithConnectedBranches(oe.connectedBranches())
}

func (oe *ObjectExplorer) connectedBranches() bool {
	return oe.app.cfg.TreeStyleFor(oe.app.cfg.Theme) == config.TreeStyleLines
}

func isFixedExplorerFolder(t NodeType) bool {
	// Schema groups carry a named schema's glyph, not a fixed folder label.
	return isContainerNode(t) && t != NodeSchemaGroup
}

func (oe *ObjectExplorer) icon(data nodeData, expanded bool) rune {
	style := oe.app.cfg.IconStyle
	if oe.connectedBranches() && style != config.IconStyleEmoji &&
		(style != config.IconStyleSymbols || isFixedExplorerFolder(data.Type) || listsFolder(data)) {
		return 0
	}
	return nodeIcon(data, style, expanded)
}

// ExpandNode expands n and fetches its children if not loaded: the path a click
// on the expander glyph takes. connect uses it to open a new server node as SSMS
// does.
func (oe *ObjectExplorer) ExpandNode(n *explorerNode) {
	if n == nil {
		return
	}
	oe.tree.Expand(n)
}

// RemoveRootByConn removes the root belonging to the given connection.
func (oe *ObjectExplorer) RemoveRootByConn(sc *db.ServerConn) {
	for _, r := range oe.tree.Roots() {
		if r.data.conn == sc {
			oe.tree.RemoveRoot(r)
			return
		}
	}
}

// ReloadFolders reloads every node of sc's tree that match accepts, without
// looking below one. It is the one refresh after a write (create, attach,
// restore, delete, rename or state change), and the match is why:
//
//   - A write that finishes later than it started cannot hold on to the node it
//     started from. A Refresh above it meanwhile retires that node, and Reload
//     of a retired node is a no-op, so the write's own refresh was silently
//     lost. A match names the folder by what it is (folderOf, sameNodeAs) and
//     finds whichever node stands for it now.
//   - The folder, not the object's node: the folder's loader builds the label,
//     and a rename leaves the node's name stale, so every later menu action on
//     it would name the old object.
//
// Returns whether a real tree folder was reloaded. An embedded Details view
// can exist before that folder does and needs its own invalidation on a miss.
func (oe *ObjectExplorer) ReloadFolders(sc *db.ServerConn, match func(nodeData) bool) bool {
	var found bool
	oe.app.detailBrowser.batchInvalidations(oe.app, func() {
		found = oe.reloadFolders(sc, match)
	})
	return found
}

func (oe *ObjectExplorer) reloadFolders(sc *db.ServerConn, match func(nodeData) bool) bool {
	for _, r := range oe.tree.Roots() {
		if r.data.conn != sc {
			continue
		}
		if match(r.data) {
			oe.Reload(r)
			return true
		}
		var hits []*explorerNode
		var walk func(*explorerNode)
		walk = func(n *explorerNode) {
			for _, c := range n.Children {
				if match(c.data) {
					hits = append(hits, c)
					continue
				}
				walk(c)
			}
		}
		walk(r)
		for _, n := range hits {
			oe.Reload(n)
		}
		return len(hits) > 0
	}
	return false
}

// folderOf matches, for ReloadFolders, the folders of the given types that belong
// to database dbName ("" for the server-scope ones).
func folderOf(dbName string, types ...NodeType) func(nodeData) bool {
	return func(d nodeData) bool {
		return slices.Contains(types, d.Type) && d.DBName == dbName
	}
}

// reloadDatabasesFolder reloads sc's Databases folder: what every write that
// adds, removes or replaces a database ends with (New Database, Attach,
// Detach, New Snapshot, a restore, a revert to a snapshot).
func (a *App) reloadDatabasesFolder(sc *db.ServerConn) {
	a.explorer.ReloadFolders(sc, folderOf("", NodeDatabases))
}

// nodeKey is what names a node: equal keys stand for the same server object or
// folder. TableName, AGName, XESession and RGPool each tell apart folders of one
// type and database with different parents; AgentScheduleID tells apart schedules
// of one name; ReplPublisher and ReplPublisherDB tell apart a database's
// subscriptions to two publications of one name; SSISFolder and SSISProject tell
// apart the catalog's projects, packages and environments. GroupOf distinguishes schema
// groups of different object families. A node type whose name isn't
// its identity adds its key here, so sameNodeAs and sameObject (the selection's
// survivor) can't disagree; both once missed the schedule id.
type nodeKey struct {
	Type                                                       NodeType
	GroupOf                                                    NodeType
	DBName, Schema, Name, TableName, AGName, XESession, RGPool string
	AgentScheduleID                                            int
	ReplPublisher, ReplPublisherDB                             string
	SSISFolder, SSISProject                                    string
}

func (d nodeData) key() nodeKey {
	return nodeKey{d.Type, d.GroupOf, d.DBName, d.Schema, d.Name, d.TableName, d.AGName, d.XESession, d.RGPool, d.AgentScheduleID,
		d.ReplPublisher, d.ReplPublisherDB, d.SSISFolder, d.SSISProject}
}

// sameNodeAs matches, for ReloadFolders, the nodes standing for the same object
// or folder as n (same nodeKey): n itself while live, or the node that replaced
// it after a Refresh above retired it. Nil matches nothing.
func sameNodeAs(n *explorerNode) func(nodeData) bool {
	if n == nil {
		return func(nodeData) bool { return false }
	}
	w := n.data.key()
	return func(d nodeData) bool { return d.key() == w }
}

// findDescendantByType searches n's subtree depth-first for the first node
// of type t, not including n itself.
func findDescendantByType(n *explorerNode, t NodeType) *explorerNode {
	for _, c := range n.Children {
		if c.data.Type == t {
			return c
		}
		if found := findDescendantByType(c, t); found != nil {
			return found
		}
	}
	return nil
}

// Selected returns the application-level node currently highlighted.
func (oe *ObjectExplorer) Selected() *explorerNode {
	n, _ := oe.tree.Selected()
	return n
}

// NodeAt returns the node drawn at screen position (mx, my), or nil when that
// position isn't over one (scrollbar, border and blank space below the last
// node). Unlike Selected, it says what a press landed on, which drag-and-drop
// arming needs.
func (oe *ObjectExplorer) NodeAt(mx, my int) *explorerNode {
	n, _ := oe.tree.NodeAt(mx, my)
	return n
}

// RefreshSelected forces the selected node to reload its children (F5 and Edit >
// Refresh). Everything a Refresh does is Reload's, so this path and the context
// menu's cannot drift apart.
func (oe *ObjectExplorer) RefreshSelected() {
	n := oe.Selected()
	if n == nil {
		oe.app.setStatus("Select an item in Object Explorer first")
		return
	}
	oe.Reload(n)
}

// Invalidation does not disturb tree expansion or retire visible children.
// The next Details drill reloads the matching folder before trusting its nodes.
func (oe *ObjectExplorer) staleDetailFolders(match func(*explorerNode) bool, listingChanged bool) {
	var walk func(*explorerNode)
	walk = func(n *explorerNode) {
		if n.Retired() {
			return
		}
		if listingChanged && listingProviderFor(n.data.Type) != nil &&
			(match(n) || slices.ContainsFunc(n.groups, match)) {
			n.detailsStale = true
		}
		switch n.data.Type {
		case NodeColumns, NodeViewColumns, NodeKeys, NodeIndexes, NodeStatistics, NodeChecks, NodeTriggers, NodeQueryInsights, NodeUsedBy:
			if match(n) {
				n.detailsStale = true
				return
			}
		}
		for _, child := range n.Children {
			walk(child)
		}
	}
	for _, root := range oe.tree.Roots() {
		walk(root)
	}
}

// Reload re-reads n: its children if expanded, and its details. It is the one
// body behind every Refresh (F5, the context menu's, the reload after a write),
// so what a Refresh releases or re-reads is done once, here.
//
// n's children are replaced, not updated: the load makes new nodes. The old ones
// are retired and released by controls.TreeModel.Reload, or every Refresh leaked
// them.
//
// Three connection-level extras ride along:
//   - on the server node, the cached capability answers are re-read. Rights
//     granted to a connected login take effect on its existing sessions, so a
//     Refresh that re-reads the objects must re-read what may be done with them,
//     or the tree comes back current and every gate on it stale. Per-database
//     answers are dropped (and the selection's re-primed); the server-scope set
//     is re-probed off the UI goroutine.
//   - in the Always On subtree, the cached peer connect failures are dropped
//     (forgetPeerFailuresForRefresh);
//   - on the server and External Data Sources nodes, the autocomplete
//     Lakehouse list (purgeLakehouseCompletion).
//
// And the node-level ones: the Policy Management, Resource Governor and Database
// Mail nodes' labels carry their state, which Management's loader reads, so a
// Refresh of the node itself re-reads it in place (refreshPolicyManagementLabel,
// refreshResourceGovernorLabel, refreshDatabaseMailLabel), or a change from a query window would show only
// after a Refresh of Management.
func (oe *ObjectExplorer) Reload(n *explorerNode) {
	if n != nil && n.data.Type == NodeSchemaGroup {
		// A schema group is a regrouping of its folder's children with no loader
		// of its own: its Refresh (F5 included) is the folder's.
		n = n.Parent
	}
	if n == nil || n.Retired() {
		return
	}
	// A database node keeps the state its parent's listing read: its Refresh
	// reads that state first and then reloads once, from the fresh state
	// (refreshDatabaseState), so neither pane shows the stale one meanwhile.
	if n.data.Type == NodeDatabase || n.data.Type == NodeDatabaseSnapshot {
		oe.app.refreshDatabaseState(n)
		return
	}
	// A group node likewise carries its role in its label.
	if n.data.Type == NodeAvailabilityGroup {
		oe.app.refreshAGRole(n, func() { oe.reload(n, nil) })
		return
	}
	oe.reload(n, nil)
}

// reload is Reload past a database node's state read. also runs inside the
// same invalidation batch, before n's own invalidation.
func (oe *ObjectExplorer) reload(n *explorerNode, also func()) {
	oe.app.detailBrowser.batchInvalidations(oe.app, func() {
		if also != nil {
			also()
		}
		oe.app.retireListings(func(owner *explorerNode) bool {
			return owner == n || resolveConn(owner) == resolveConn(n) && owner.data.key() == n.data.key()
		})
		oe.app.detailBrowser.Invalidate(oe.app, n)
		if !slices.Contains(oe.app.listings.reloads, n) {
			oe.app.listings.reloads = append(oe.app.listings.reloads, n)
		}
	})
}

// resetChildren drops n's children for the tree to load again, now if n is
// expanded, else on its next expansion.
func (oe *ObjectExplorer) resetChildren(n *explorerNode) {
	n.flat = nil
	// A collapsed reload starts no replacement fetch to supersede the old one.
	n.load.Abandon()
	oe.tree.Reload(n)
}

// Called only after every invalidation in the outer write/refresh batch.
func (oe *ObjectExplorer) reloadTree(n *explorerNode) {
	sc := resolveConn(n)
	if n.data.Type == NodeServer && sc != nil {
		oe.app.rereadRights(sc)
	}
	if (n.data.Type == NodeServer || n.data.Type == NodeExternalDataSources) && sc != nil {
		oe.app.purgeLakehouseCompletion(sysCompletionInventoryKey(sc.Opts))
	}
	forgetPeerFailuresForRefresh(sc, n)
	// A refreshed database folder re-lists its databases' states, so each
	// one's access answer, probed in the old state, is asked again.
	if sc != nil && (n.data.Type == NodeDatabases || n.data.Type == NodeSystemDatabases ||
		n.data.Type == NodeDatabaseSnapshots) {
		for _, c := range n.Children {
			if c.data.Type == NodeDatabase || c.data.Type == NodeDatabaseSnapshot {
				sc.ForgetDatabaseCapabilities(c.data.DBName)
			}
		}
	}
	if n.data.Type == NodeResourceGovernor && sc != nil {
		oe.app.refreshResourceGovernorLabel(sc)
	}
	if n.data.Type == NodePolicyManagement && sc != nil {
		oe.app.refreshPolicyManagementLabel(sc)
	}
	if n.data.Type == NodeDatabaseMail && sc != nil {
		oe.app.refreshDatabaseMailLabel(sc)
	}
	oe.resetChildren(n)
	// Legacy loaders retain their lazy-drill retry marker. Shared providers
	// already replace the listing through this explicit tree reload.
	oe.staleDetailFolders(func(owner *explorerNode) bool { return owner == n }, false)
	if n.data.Type == NodeUsedBy {
		// The tree reload already replaces this exact dependency snapshot.
		n.detailsStale = false
	}
}

// SetChildren installs a node's children on the UI goroutine and rebuilds
// the flat view. IDs are allocated
// there (controls.TreeModel.SetChildren), not during the fetch, since the
// allocation mutates shared state. A retired node takes nothing.
func (oe *ObjectExplorer) SetChildren(n *explorerNode, children []*explorerNode) {
	if !oe.tree.SetChildren(n, children) {
		return
	}
	if n.data.Type == NodeUsedBy && len(children) == 1 && children[0].data.Type == NodeError {
		// A loaded error is not a dependency snapshot that Details can drill.
		n.detailsStale = true
	}
	if groupedFolderTypes[n.data.Type] {
		n.flat = children
		oe.applyGrouping(n)
	}
	f := oe.follow
	if f != nil && n.data.key() == f.folder && resolveConn(n) == f.conn {
		f.reveal(children)
		defer func() { oe.follow = nil }() // this was the reload it waited for
	}
	oe.rebuild()
	oe.landDrill(n)
}

// followHint is where a selection on a renamed or moved object goes when the
// folder reload the write started replaces its node: survivor matches by
// nodeKey, which the new name or schema no longer satisfies, so the selection
// fell to the folder (or the schema group) and the next keyboard action went to
// it.
type followHint struct {
	from   *explorerNode // the node the write ran on, retired by the reload
	to     nodeKey       // the object's key after the write
	folder nodeKey       // the listing folder whose reload carries it
	conn   *db.ServerConn
	// parked is where the tree moved the selection (handleReselect) when a
	// rebuild between the Reload and its load landing (the folder shows
	// "Loading...") took it off from: the selection is still from's while it
	// sits there untouched.
	parked *explorerNode
}

// Follow records that n's object now has key to, for the reload of n's listing
// folder that the caller starts next: if the selection is still on n when that
// reload lands, it moves to the node standing for to, not to the folder. It is
// dropped when that folder's load lands, or when the user selects a node.
func (oe *ObjectExplorer) Follow(n *explorerNode, to nodeKey) {
	folder := n.listingParent()
	if folder == nil {
		return
	}
	oe.follow = &followHint{from: n, to: to, folder: folder.data.key(), conn: resolveConn(n)}
}

// reveal expands the schema group holding the followed object among the
// folder's freshly loaded children: Move to Schema lands it in a group that may
// be collapsed, and a hidden node can't take the selection.
func (f *followHint) reveal(children []*explorerNode) {
	for _, c := range children {
		if c.data.key() == f.to {
			if g := c.Parent; g != nil && g.data.Type == NodeSchemaGroup {
				g.Expanded = true
			}
			return
		}
	}
}

// target is the shown node f forwards a selection on prev to, or nil when prev
// isn't the followed selection or the object isn't on screen.
func (f *followHint) target(prev *explorerNode, shown map[*explorerNode]bool) *explorerNode {
	if f == nil || prev != f.from && prev != f.parked {
		return nil
	}
	for n := range shown {
		if n.data.key() == f.to && !n.Retired() && resolveConn(n) == f.conn {
			return n
		}
	}
	return nil
}

// renamedKey is n's key once its object is renamed to newName. A database
// node carries its name in DBName too, and a catalog folder in SSISFolder.
func renamedKey(n nodeData, newName string) nodeKey {
	k := n.key()
	k.Name = newName
	switch n.Type {
	case NodeDatabase:
		k.DBName = newName
	case NodeSSISFolder:
		k.SSISFolder = newName
	}
	return k
}

// redirect is the TreeModel's Redirect hook: a selection on a renamed or moved
// object (Follow) goes to the node now standing for it, once the folder reload
// lands. Until then the model parks it on its survivor (the folder or its
// "Loading..." row), and handleReselect records where.
func (oe *ObjectExplorer) redirect(prev *explorerNode, shown map[*explorerNode]bool) (*explorerNode, bool) {
	t := oe.follow.target(prev, shown)
	if t == nil || t == prev {
		return nil, false
	}
	oe.follow = nil
	return t, true
}

// sameObject reports whether a and b stand for the same server object, how a
// node a reload re-created is recognised (the TreeModel's Same hook, which the
// selection's survivor uses). By nodeKey: by name alone, a reload
// moved the selection from one of two schedules named Daily to the other, and
// Delete then took the one the user hadn't picked. A node with no Name (a
// folder, a log entry) is told apart by its label too; a changed label fails to
// match and the selection goes to the parent, the safe miss.
func sameObject(a, b *explorerNode) bool {
	if a.data.key() != b.data.key() {
		return false
	}
	return a.data.Name != "" || a.label == b.label
}

// profileOf is the profile name opts is saved under, or "" when it has none.
// Display only: the connection itself is never renamed. Nil-safe.
func (a *App) profileOf(opts config.Connection) string {
	if a == nil || a.cfg == nil {
		return ""
	}
	if saved, err := a.cfg.ProfileByName(opts.GeneratedName()); err == nil {
		return saved.Profile
	}
	return ""
}

// row is the TreeModel's Row hook: what n's row shows.
func (oe *ObjectExplorer) row(n *explorerNode, depth int) controls.TreeNode {
	// The suffix is added here rather than written into n.label, so clearing the
	// filter needn't unpick it from a string the loaders own.
	label := n.label
	// The active query window's database is drawn in theme.StyleTreeCurrent.
	current := false
	if n.data.Type == NodeDatabase && oe.app.panels != nil {
		current = activeDatabase(oe.app.activeQueryPanel(), resolveConn(n), n.data.DBName)
	}
	// A server root saved under a profile name leads with it. Display only:
	// n.label stays the connection label sameObject matches by (the status-bar
	// breadcrumb and the Details title add the profile name themselves).
	if depth == 0 && n.data.Type == NodeServer && n.data.conn != nil {
		if profile := oe.app.profileOf(n.data.conn.Opts); profile != "" {
			label = profile + " (" + label + ")"
		}
	}
	if n.data.Filter.active() {
		label += " (filtered)"
	}
	style := oe.app.cfg.IconStyle
	hasKids := hasChildren(n.data.Type)
	mc := oe.connectedBranches()
	icon := oe.icon(n.data, n.Expanded)
	if mc && depth == 0 && n.data.Type == NodeServer {
		label = "/ " + label
		icon = 0
	} else if mc && (style == config.IconStyleSymbols || style == config.IconStylePortable) {
		if (style == config.IconStyleSymbols && (isFixedExplorerFolder(n.data.Type) || listsFolder(n.data))) ||
			(style == config.IconStylePortable && (hasKids || listsFolder(n.data))) {
			label = "/" + label
		}
		if style == config.IconStylePortable && n.data.Type == NodeEventSession && !n.data.IsEnabled {
			label += " (Stopped)"
		}
	}
	return controls.TreeNode{
		Label:    label,
		Icon:     icon,
		IconText: nodeIconText(icon, style),
		Dim:      n.data.dimmed(),
		Emphasis: current,
		Bold:     n == oe.selectedDB,
		HasKids:  hasKids,
	}
}

// ---- TreeView callback adapters ----

// handleActivate is a node's default action (Enter, or a double-click). Only
// leaves standing for something openable claim it; everything else answers false
// and keeps Enter's expand.
//
// Deliberately narrow: an object node's menu offers several actions and none is
// obviously "the" one, so guessing would make Enter unpredictable.
func (oe *ObjectExplorer) handleActivate(id controls.TreeNodeID) bool {
	n, ok := oe.tree.ByID(id)
	if !ok {
		return false
	}
	switch n.data.Type {
	case NodeQueryInsightsView:
		return oe.app.openQueryInsightsView(n)
	case NodeSQLServerLog, NodeAgentErrorLog:
		sc := resolveConn(n)
		if sc == nil {
			return false
		}
		oe.app.showLogViewerFor(sc, n.data.logFileRef())
		return true
	case NodeQueryStoreReport:
		sc := resolveConn(n)
		if sc == nil {
			return false
		}
		oe.app.showQueryStorePanelFor(sc, n.data.DBName, n.data.Name)
		return true
	case NodeEventTarget:
		sc := resolveConn(n)
		if sc == nil {
			return false
		}
		oe.app.showXEventTargetData(sc, n)
		return true
	case NodeXEventProfilerSession:
		sc := resolveConn(n)
		if sc == nil {
			return false
		}
		oe.app.launchXEventProfilerNamed(sc, n.data.Name)
		return true
	case NodeError:
		sc := resolveConn(n)
		if sc == nil || n.data.UnregisteredPeer == "" {
			return false
		}
		// The note's loader is its parent's; re-running it follows the primary
		// through the connection just registered. Matched by key, not pointer:
		// a Refresh while the prompt was open replaces the parent.
		parent := sameNodeAs(n.listingParent())
		return oe.app.offerPeerConnect(sc, &db.PeerNotRegisteredError{Server: n.data.UnregisteredPeer}, func() {
			oe.ReloadFolders(sc, parent)
		})
	}
	return false
}

func (oe *ObjectExplorer) handleSelect(n *explorerNode) {
	oe.app.schemaMoveRun.Abandon()
	oe.follow = nil // the user moved on; the selection is no longer the write's
	oe.drill = nil
	oe.app.onNodeSelected(n)
}

// handleReselect is a selection the tree moved itself, off a node a rebuild no
// longer shows. A followed node's selection parked on its survivor is still
// the write's: Follow's target answers for it there too.
func (oe *ObjectExplorer) handleReselect(from, n *explorerNode) {
	if f := oe.follow; f != nil && from == f.from {
		f.parked = n
	}
	h := oe.drill
	rebind := h != nil && h.source != nil && h.source == oe.app.detailBrowser &&
		from.data.Type == NodeSchemaGroup && n.data.Type == NodeSchemaGroup &&
		from.Parent == h.parent && n.Parent == h.parent && sameObject(from, n) &&
		h.source.grid.SelectedRow() == h.sourceRow && h.source.rowRevision == h.sourceRevision
	oe.app.onNodeReselected(from, n)
	if rebind && oe.drill == h {
		// The same schema's replacement is not a user change of drill source.
		h.sourceRow, h.sourceRevision = h.source.grid.SelectedRow(), h.source.rowRevision
	}
}

func (oe *ObjectExplorer) handleRightClick(id controls.TreeNodeID, x, y int) {
	if n, ok := oe.tree.ByID(id); ok {
		oe.app.showContextMenu(n, x, y)
	}
}

// SelectionAnchor is where a menu about the selected node should open — see
// controls.TreeView.SelectionAnchor.
func (oe *ObjectExplorer) SelectionAnchor() (x, y int, ok bool) {
	return oe.view.SelectionAnchor()
}

// FormatNodePath returns a breadcrumb path for the node ("Server > DB > Tables").
func FormatNodePath(n *explorerNode) string {
	if n == nil {
		return ""
	}
	parts := make([]string, 0, 8)
	for cur := n; cur != nil; cur = cur.Parent {
		parts = append(parts, cur.label)
	}
	slices.Reverse(parts)
	return strings.Join(parts, " > ")
}

// nodePath is FormatNodePath for the status bar: a server root saved under a
// profile is called by the profile name, as in the Details title.
func (a *App) nodePath(n *explorerNode) string {
	path := FormatNodePath(n)
	if n == nil {
		return path
	}
	root := n
	for root.Parent != nil {
		root = root.Parent
	}
	if root.data.Type == NodeServer && root.data.conn != nil {
		if profile := a.profileOf(root.data.conn.Opts); profile != "" {
			return profile + path[len(root.label):]
		}
	}
	return path
}

// resolveConn walks up the explorer tree to find the owning connection. Every
// node fetchChildren creates carries its connection; the walk matters only for
// nodes without one, such as error placeholders.
func resolveConn(n *explorerNode) *db.ServerConn {
	for cur := n; cur != nil; cur = cur.Parent {
		if cur.data.conn != nil {
			return cur.data.conn
		}
	}
	return nil
}
