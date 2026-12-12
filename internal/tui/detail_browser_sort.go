package tui

import (
	"fmt"
	"slices"

	"github.com/gdamore/tcell/v3"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/theme"
)

// detail_browser_sort.go is the Object Explorer Details pane's column sort: a
// click on a list view's column header orders its rows by that column, a second
// click on the same header reverses it. The rows are sorted here, in the pane,
// never by the query: the loaders fill cells in place after the first paint
// (the Tables and Databases folders' sizes), and only the pane holds the
// row-to-object mapping the order has to carry along (rowObjs, which Delete
// indexes by grid row).

// detailSort is the order the user picked for the node on screen: a column, by
// name, and a direction. The zero value is the loader's own order.
//
// By name rather than index: a Refresh re-installs the node's columns from a
// new result, and the name is what still means the same column there.
type detailSort struct {
	col  string
	desc bool
}

// detailRows is a list view as its loader handed it over, in the loader's
// order: what every sort reorders. rows' inner []string are the loader's own,
// so a backfill writing cells in place reaches the sorted view as well.
type detailRows struct {
	cols []string
	rows [][]string
	objs []nodeData
}

// detailRowSource keeps decoration out of loader data and object identity.
type detailRowSource struct {
	controls.SliceRowSource
	cols       []string
	objs       []nodeData
	queryStore bool
}

func (s detailRowSource) CellEmphasis(row, col int) bool {
	if col < 0 || col > 1 {
		return false
	}
	cells := s.Row(row)
	if len(cells) == 0 {
		return false
	}
	if s.queryStore {
		_, report := queryStoreReportByTitle(cells[0])
		return col == 0 && report
	}
	if !isPropertyValueColumns(s.cols) {
		return false
	}
	switch cells[0] {
	case "Name", "Size", "Size (MB)", "Size on disk":
		return true
	default:
		return false
	}
}

func (s detailRowSource) CellPrefix(row, col int) string {
	if col == 0 && s.isFixedFolder(row) {
		return theme.Active().GridFolderPrefix
	}
	return ""
}

func (s detailRowSource) CellForeground(row, col int) tcell.Color {
	if s.isFixedFolder(row) {
		return tcell.ColorDefault
	}
	return theme.StyleGridItem().GetForeground()
}

func (s detailRowSource) isFixedFolder(row int) bool {
	// Query Store reports are emphasized report leaves, never fixed folders.
	if s.queryStore {
		return false
	}
	if len(s.objs) == s.Len() {
		return isFixedExplorerFolder(s.objs[row].Type)
	}
	cells := s.Row(row)
	if isPropertyValueColumns(s.cols) && len(cells) > 1 && cells[1] == detailFolderValue {
		for t, kind := range nodeKinds {
			if isFixedExplorerFolder(NodeType(t)) && kind.name == cells[0] {
				return true
			}
		}
	}
	return false
}

// showRows installs a loader's rows, sorted by the order in force. Every path
// that puts a result on screen goes through it, so a Refresh or a progressive
// loader's first stage keeps the sort the user picked.
//
// The first rows a Refresh of the node on screen shows keep the cursor on the
// row it was on (see detailReload), and the scroll and dragged column widths
// with it, when the columns are the same ones; everything else starts at the
// top.
func (db *DetailBrowser) showRows(cols []string, rows [][]string, objs []nodeData) {
	db.dismissRowMenu()
	db.settingRows = true
	defer func() {
		db.settingRows = false
		if db.objectPane != nil {
			db.objectPane.selectFolder()
		}
		if db.onRowsChanged != nil {
			db.onRowsChanged()
		}
	}()
	reload := db.reload
	if reload.node == db.currentNode && db.base.cols == nil {
		reload = db.cursorForReload()
	}
	db.reload = detailReload{}
	db.base = detailRows{cols: cols, rows: rows, objs: objs}
	sorted, sortedObjs, perm := db.sortedRows()
	source := detailRowSource{SliceRowSource: sorted, cols: cols, objs: sortedObjs,
		queryStore: db.currentNode != nil && db.currentNode.data.Type == NodeQueryStore}
	if reload.node == nil || reload.node != db.currentNode || !slices.Equal(reload.cols, cols) {
		db.grid.SetSource(cols, source)
	} else {
		db.grid.SetSourcePreservingView(cols, source)
		// On a miss (the row is gone) the cursor stays on its index.
		for i := range sorted {
			if db.detailRowIDOf(sorted, sortedObjs, i) == reload.id {
				db.grid.SetCursorCell(i, reload.col)
				break
			}
		}
	}
	db.perm = perm
	db.setRowObjects(sorted, sortedObjs)
	db.grid.SetSortIndicator(db.sortColumn())
}

// detailReload is the cursor of a list view whose node is being refetched: the
// node, the columns shown, the cursor's column, and id, what its row stands
// for. Index alone is not enough: the reload may add or drop rows above it, or
// reorder a sorted view (its figures changed, or a progressive loader's read
// "…" until they land and sort last), so the cursor's index names another row
// by then.
type detailReload struct {
	node *explorerNode
	cols []string
	col  int
	id   detailRowID
	ids  []detailRowID
}

// detailRowID is what a list-view row stands for across a reload: its object,
// for a view whose rows are objects, a read-only list's composite key, or its
// first cell (a name, or a Property/Value view's property).
type detailRowID struct {
	obj    nodeKey
	hasObj bool
	text   string
}

// detailRowIDOf is row i's detailRowID, objs being parallel to rows or nil.
func (db *DetailBrowser) detailRowIDOf(rows [][]string, objs []nodeData, i int) detailRowID {
	if len(objs) == len(rows) {
		return detailRowID{obj: objs[i].key(), hasObj: true}
	}
	if db.currentNode != nil {
		fields := 0
		switch db.currentNode.data.Type {
		case NodeUserPermissions, NodeRolePermissions:
			fields = 4 // Scope, securable, column and permission; state may change.
		case NodeSchemaPermissions:
			if len(rows[i]) >= 5 {
				// Principal, permission and grantor; state may change.
				return detailRowID{text: fmt.Sprintf("%q", []string{rows[i][0], rows[i][2], rows[i][4]})}
			}
		case NodeUserOwnership, NodeRoleOwnership:
			fields = 2 // Kind and name, not the current owner.
		case NodeLoginPermissions, NodeLoginUserMapping:
			fields = 2 // Permission/grantor or database/user; values may change.
		}
		if fields > 0 && len(rows[i]) >= fields {
			return detailRowID{text: fmt.Sprintf("%q", rows[i][:fields])}
		}
	}
	if len(rows[i]) == 0 {
		return detailRowID{}
	}
	return detailRowID{text: rows[i][0]}
}

// cursorForReload captures the cursor and column view for a refetch of the
// same node. An empty view still needs its columns preserved.
func (db *DetailBrowser) cursorForReload() detailReload {
	row, col := db.grid.CursorCell()
	if db.base.cols == nil {
		reload := db.reload
		if reload.node != db.currentNode {
			return detailReload{}
		}
		if row >= 0 && row < len(reload.ids) {
			reload.id, reload.col = reload.ids[row], col
		}
		return reload
	}
	reload := detailReload{node: db.currentNode, cols: db.base.cols, col: col}
	if row < 0 || row >= len(db.perm) {
		return reload
	}
	reload.ids = make([]detailRowID, len(db.perm))
	for i, p := range db.perm {
		reload.ids[i] = db.detailRowIDOf(db.base.rows, db.base.objs, p)
	}
	reload.id = reload.ids[row]
	return reload
}

// clearRows forgets the list view on screen, for every path that replaces it
// with something no header click may reorder (an error, the loading state).
func (db *DetailBrowser) clearRows() {
	db.dismissRowMenu()
	db.base, db.perm = detailRows{}, nil
}

// dismissRowMenu invalidates actions captured against the rows on screen before
// they are replaced or reordered: it bumps rowRevision, discards a held press,
// and closes the grid's overlay.
func (db *DetailBrowser) dismissRowMenu() {
	db.rowRevision++
	if _, held := db.dragZone.Owner(); held {
		db.discardMouseGesture = true
	}
	if p := db.objectPane; p != nil {
		if zone, held := p.gesture.Owner(); held && zone == objectSelector {
			db.discardMouseGesture = true
		}
	}
	if db.grid.OverlayActive() {
		db.grid.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
	}
}

// sortByColumn is the grid's OnHeaderClick: the clicked column ascending, or the
// order reversed when it is the column already sorted on. A Property/Value view
// is a record, not a list, and keeps the order its fields were given in.
func (db *DetailBrowser) sortByColumn(col int) {
	if col < 0 || col >= len(db.base.cols) || isPropertyValueColumns(db.base.cols) {
		return
	}
	name := db.base.cols[col]
	if db.sort.col == name {
		db.setSort(detailSort{col: name, desc: !db.sort.desc})
	} else {
		db.setSort(detailSort{col: name})
	}
}

// setSort makes s the order of the node on screen, remembered for it (see
// DetailBrowser.sorts), and applies it.
func (db *DetailBrowser) setSort(s detailSort) {
	db.sort = s
	if db.currentNode != nil {
		db.sorts[sortKeyOf(db.currentNode)] = s
	}
	db.resort()
}

// nodeSortKey names a node for DetailBrowser.sorts: the same server object or
// folder on the same connection, whichever *explorerNode stands for it now.
type nodeSortKey struct {
	conn *dbconn.ServerConn
	node nodeKey
}

// sortKeyOf is n's nodeSortKey; the zero key for nil, which nothing is
// stored under.
func sortKeyOf(n *explorerNode) nodeSortKey {
	if n == nil {
		return nodeSortKey{}
	}
	return nodeSortKey{conn: resolveConn(n), node: n.data.key()}
}

// sortMenuItems are the cell menu's keyboard route to the header click (the
// menu opens on the cursor's cell with Ctrl+Space): the cursor's column in
// either direction, the one it is already sorted in withheld.
func (db *DetailBrowser) sortMenuItems() []controls.MenuItem {
	_, col := db.grid.SelectedCell()
	if col < 0 || col >= len(db.base.cols) || isPropertyValueColumns(db.base.cols) {
		return nil
	}
	name := db.base.cols[col]
	return controls.SortMenuItems(
		func(desc bool) bool { return db.sort == detailSort{col: name, desc: desc} },
		func(desc bool) { db.setSort(detailSort{col: name, desc: desc}) },
	)
}

// resort re-applies the order in force to the rows on screen, keeping the
// cursor on the row it was on (not on its old index, which now holds another
// object), the scroll and the dragged column widths. Run after a header click,
// and after a progressive loader's last cells land: rows sorted while their
// figures still read "…" are otherwise left in the order the placeholders had.
func (db *DetailBrowser) resort() {
	if db.base.cols == nil {
		return
	}
	db.dismissRowMenu()
	sorted, sortedObjs, perm := db.sortedRows()
	source := detailRowSource{SliceRowSource: sorted, cols: db.base.cols, objs: sortedObjs,
		queryStore: db.currentNode != nil && db.currentNode.data.Type == NodeQueryStore}
	db.grid.SetSourceReordered(db.base.cols, source, db.perm, perm)
	db.perm = perm
	db.setRowObjects(sorted, sortedObjs)
	db.grid.SetSortIndicator(db.sortColumn())
}

// sortColumn is the index of the sorted column in the rows on screen and its
// direction, -1 when nothing is sorted or the view lacks the column.
func (db *DetailBrowser) sortColumn() (int, bool) {
	if db.sort.col == "" || isPropertyValueColumns(db.base.cols) {
		return -1, false
	}
	return slices.Index(db.base.cols, db.sort.col), db.sort.desc
}

// sortedRows is db.base in the order in force: the rows, the row objects
// permuted alongside them (nil when they do not line up with the rows, which
// setRowObjects refuses anyway), and perm, where perm[i] is the base index of
// the i-th row shown.
func (db *DetailBrowser) sortedRows() ([][]string, []nodeData, []int) {
	b := db.base
	perm := make([]int, len(b.rows))
	for i := range perm {
		perm[i] = i
	}
	if c, desc := db.sortColumn(); c >= 0 {
		// A row too short for the column keeps the zero key, a blank.
		keys := make([]controls.TextCellKey, len(b.rows))
		for i, r := range b.rows {
			if c < len(r) {
				keys[i] = controls.NewTextCellKey(r[c])
			}
		}
		// Stable, so rows tied on the column keep the loader's order between them.
		slices.SortStableFunc(perm, func(i, j int) int {
			return controls.CompareTextCells(keys[i], keys[j], desc)
		})
	}
	rows := make([][]string, len(perm))
	for i, p := range perm {
		rows[i] = b.rows[p]
	}
	var objs []nodeData
	if len(b.objs) == len(b.rows) {
		objs = make([]nodeData, len(perm))
		for i, p := range perm {
			objs[i] = b.objs[p]
		}
	}
	return rows, objs, perm
}
