package tui

import (
	"context"
	"strings"

	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/layout"
)

// detail_browser_drill.go is child navigation in Object Explorer Details:
// a row standing for one of the shown node's children selects that child in
// the tree, so the pane navigates into it. A row that stands for no child (a
// Property/Value record, a history or report line) shows its cell's value
// instead on double-click, as right-click > Show Value. Plain Enter shares
// child navigation without the value-popup fallback. A child with a default
// tree action also opens its viewer or launches its gated action.
//
// The child may not be loaded yet: the pane lists a folder by its own query,
// and the tree loads the folder's children only on its first expand. The
// navigation then expands the folder and waits for that load (drillHint).

// drillHint is a Details child activation waiting for parent's children to load.
type drillHint struct {
	parent             *explorerNode
	match              func(*explorerNode) bool
	next               func(*explorerNode)
	miss               func()
	source             *DetailBrowser
	sourceRow          int
	sourceRevision     uint64
	panel              layout.Panel
	panelsFocused      bool
	suppressActivation bool
}

func (a *App) detailParent(db *DetailBrowser) *explorerNode {
	node := db.currentNode
	if node == nil || node.Retired() || node.Parent == nil || node.Parent.Retired() ||
		!a.isConnected(resolveConn(node)) {
		return nil
	}
	if !db.embedded {
		current, ok := a.explorer.tree.ByID(node.ID())
		if !ok || current != node {
			return nil
		}
	}
	parent, ok := a.explorer.tree.ByID(node.Parent.ID())
	if !ok || parent != node.Parent {
		return nil
	}
	return parent
}

func (a *App) enterDetailRow(db *DetailBrowser, row int) bool {
	node := db.currentNode
	if row < 0 || row >= len(db.base.rows) || node == nil || node.Retired() ||
		!hasChildren(node.data.Type) || node.data.Type == NodeFunctionParameters ||
		isSchemaDetailFolder(node) || !a.isConnected(resolveConn(node)) {
		return false
	}
	target := node
	if db.embedded {
		target = node.Parent
	}
	if target == nil || target.Retired() {
		return false
	}
	current, ok := a.explorer.tree.ByID(target.ID())
	return ok && current == target && a.drillIntoRow(db, row)
}

// drillIntoRow navigates the tree into the child Details row row stands for,
// and reports whether row stands for one.
func (a *App) drillIntoRow(db *DetailBrowser, row int) bool {
	match := db.drillMatch(row)
	if match == nil {
		return false
	}
	if db.embedded {
		folder := db.currentNode
		if folder.Parent == nil || folder.Parent.Retired() {
			return false
		}
		a.explorer.drillInto(folder.Parent,
			func(n *explorerNode) bool { return n.data.key() == folder.data.key() },
			func(realFolder *explorerNode) {
				a.explorer.DrillInto(realFolder, match)
				if h := a.explorer.drill; h != nil {
					h.source = db
					h.sourceRow, h.sourceRevision = db.grid.SelectedRow(), db.rowRevision
				}
			})
	} else {
		a.explorer.DrillInto(db.currentNode, match)
	}
	if h := a.explorer.drill; h != nil {
		h.source = db
		h.sourceRow, h.sourceRevision = db.grid.SelectedRow(), db.rowRevision
	}
	return true
}

// drillMatch recognises the tree child Details row row describes: by its
// object's nodeKey where the view has row objects, else by the row's first
// cell against the child's label (a generic folder lists its children by
// label). In a Property/Value record only a childFolderRows row qualifies;
// any other names a field, never a child. nil when the row describes no child.
func (db *DetailBrowser) drillMatch(row int) func(*explorerNode) bool {
	parent := db.currentNode
	if parent == nil || parent.Retired() {
		return nil
	}
	cells := db.grid.Row(row)
	if len(cells) == 0 {
		return nil
	}
	label := cells[0]
	if isPropertyValueColumns(db.base.cols) {
		if len(cells) < 2 || cells[1] != detailFolderValue {
			return nil
		}
		// The tree may decorate a folder's label with its state, as the Agent
		// node's " (Stopped)"; the row carries the loader's plain label.
		return func(c *explorerNode) bool {
			return c.label == label || strings.HasPrefix(c.label, label+" (")
		}
	}
	var key *nodeKey
	if obj, ok := db.rowObject(row); ok {
		key = new(obj.key())
	}
	if parent.data.Type == NodeEventSession && (key == nil || key.Type != NodeEventTarget) {
		return nil // event rows have no corresponding tree child
	}
	return func(c *explorerNode) bool {
		if key != nil {
			return c.data.key() == *key && (key.Name != "" || c.label == label)
		}
		return c.label == label
	}
}

// DrillInto selects the child of parent that match picks, expanding parent
// (and the schema group holding the child) on the way. When parent's children
// aren't loaded it starts the load and selects the child once it lands
// (SetChildren); a selection or relevant collapse meanwhile cancels that. No child
// matching leaves the selection on parent.
func (oe *ObjectExplorer) DrillInto(parent *explorerNode, match func(*explorerNode) bool) {
	oe.drillInto(parent, match, nil)
}

func (oe *ObjectExplorer) drillInto(parent *explorerNode, match func(*explorerNode) bool, next func(*explorerNode)) {
	oe.drillIntoOr(parent, match, next, nil)
}

// drillIntoOr is drillInto running miss when parent's children are in the tree
// and match picks none of them.
func (oe *ObjectExplorer) drillIntoOr(parent *explorerNode, match func(*explorerNode) bool, next func(*explorerNode), miss func()) {
	oe.drill = nil
	if parent.data.Type == NodeSchemaGroup && parent.Parent != nil && parent.Parent.detailsStale &&
		listingProviderFor(parent.data.GroupOf) != nil {
		schema, childMatch := parent.data.Schema, match
		match = func(n *explorerNode) bool {
			return n.data.Type != NodeSchemaGroup && n.data.Schema == schema && childMatch(n)
		}
		parent = parent.Parent
		oe.app.detailBrowser.transferGroupListings(oe.app)
	}
	if parent.detailsStale {
		parent.detailsStale = false
		parent.load.Abandon()
		oe.tree.Reload(parent)
	}
	if parent.Loaded {
		oe.selectDrillChild(parent, match, next, miss)
		return
	}
	oe.drill = &drillHint{
		parent: parent, match: match, next: next, miss: miss,
		panel: oe.app.panels.ActivePanel(), panelsFocused: oe.app.panels.Focused(),
		suppressActivation: oe.suppressDetailActivation,
	}
	if !parent.Expanded {
		oe.tree.Expand(parent)
	}
	// Already expanded and not loaded: its load is in flight, and SetChildren
	// finishes the drill when it lands.
}

// landDrill finishes a pending DrillInto once n's children are in the tree.
func (oe *ObjectExplorer) landDrill(n *explorerNode) {
	h := oe.drill
	if h == nil || h.parent != n {
		return
	}
	oe.drill = nil
	oe.app.modals.Sync()
	if oe.app.panels.Focused() != h.panelsFocused || oe.app.overlaySnapshot() != (overlayStack{}) {
		return
	}
	if h.source != nil && (h.source.grid.SelectedRow() != h.sourceRow || h.source.rowRevision != h.sourceRevision) {
		return
	}
	previous := oe.suppressDetailActivation
	oe.suppressDetailActivation = h.suppressActivation || oe.app.panels.ActivePanel() != h.panel
	defer func() { oe.suppressDetailActivation = previous }()
	oe.selectDrillChild(n, h.match, h.next, h.miss)
}

func (oe *ObjectExplorer) selectDrillChild(parent *explorerNode, match func(*explorerNode) bool, next func(*explorerNode), miss func()) {
	c := drillChild(parent, match)
	if c == nil {
		if miss != nil {
			miss()
		}
		return
	}
	parent.Expanded = true
	c.Parent.Expanded = true // the schema group under a grouped folder
	oe.rebuild()
	if next != nil {
		next(c)
		return
	}
	oe.tree.Select(c)
	if oe.Selected() == c && !oe.suppressDetailActivation {
		oe.handleActivate(c.ID())
	}
}

// drillChild is the first of parent's children match picks, looking inside
// schema groups too: under Group by Schema a folder's objects are its groups'
// children. A group is itself a candidate, for the schema rows a grouped
// folder's Details lists.
func drillChild(parent *explorerNode, match func(*explorerNode) bool) *explorerNode {
	for _, c := range parent.Children {
		if c.Retired() {
			continue
		}
		if match(c) {
			return c
		}
		if c.data.Type == NodeSchemaGroup {
			for _, gc := range c.Children {
				if !gc.Retired() && match(gc) {
					return gc
				}
			}
		}
	}
	return nil
}

// detailFolderValue is the Value cell of a childFolderRows row: what tells a
// child folder from a property in a Property/Value record.
const detailFolderValue = "Folder"

// childFolderRows is node's child folders as Property/Value rows, from the
// tree's own loader so the two panes list the same folders. node is a snapshot
// (this runs off the UI goroutine). A loader error or a note in place of the
// folders (an offline or inaccessible database) lists none: the properties
// below still show.
func childFolderRows(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) [][]string {
	load, ok := childLoaders[node.data.Type]
	if !ok {
		return nil
	}
	children, err := load(loaderCtx{ctx: ctx, sc: sc}, node)
	if err != nil {
		return nil
	}
	var rows [][]string
	for _, c := range children {
		if c.data.Type != NodeError {
			rows = append(rows, []string{c.label, detailFolderValue})
		}
	}
	return rows
}
