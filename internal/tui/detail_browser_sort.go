package tui

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/theme"
)

// detail_browser_sort.go binds Details rows to DataGrid's native presentation.
// Per-node preferences and SQL object identities stay with the pane.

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
	// extListing is an External Data Source folder listing (Type column).
	extListing bool
	// icons points at the owning browser's DetailBrowser.icons, read at draw
	// time so an Options change reaches rows already on screen; nil is none.
	icons *config.IconStyle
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

// CellPrefix decorates the Name column: when the palette shows item icons, an object row
// takes its Object Explorer glyph and a fixed folder the folder glyph, as SSMS
// 2012's list does; otherwise a fixed folder takes the palette's folder prefix.
// Rows that stand for no object (property lists, Query Store reports) get no
// icon.
func (s detailRowSource) CellPrefix(row, col int) string {
	if col != 0 {
		return ""
	}
	folder := s.isFixedFolder(row)
	if style := s.iconStyle(); style != config.IconStyleNone && !s.queryStore {
		var icon rune
		switch {
		case len(s.objs) == s.Len():
			icon = nodeIcon(s.objs[row], style, false)
		case folder:
			icon = folderIcon(style, false)
		}
		if icon != 0 {
			text := nodeIconText(icon, style)
			if text == "" {
				text = string(icon)
			}
			return text + " "
		}
	}
	if folder && s.extListing {
		return "/"
	}
	if folder {
		return theme.Active().GridFolderPrefix
	}
	return ""
}

func (s detailRowSource) iconStyle() config.IconStyle {
	if s.icons == nil {
		return config.IconStyleNone
	}
	return *s.icons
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
		return isFixedExplorerFolder(s.objs[row].Type) || listsFolder(s.objs[row])
	}
	cells := s.Row(row)
	if s.extListing {
		return len(cells) > 1 && cells[1] == detailFolderValue
	}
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
// row it was on, and the scroll and dragged column widths
// with it, when the columns are the same ones; everything else starts at the
// top.
func (db *DetailBrowser) showRows(cols []string, rows [][]string, objs []nodeData) {
	defer func() {
		if db.objectPane != nil {
			db.objectPane.selectFolder()
		}
		if db.onRowsChanged != nil {
			db.onRowsChanged()
		}
	}()
	if db.reload == nil || db.reload != db.currentNode {
		db.grid.SetData(nil, nil)
	}
	db.reload = nil
	db.base = detailRows{cols: cols, rows: rows, objs: objs}
	db.setRowObjects(rows, objs)
	if db.objectPane != nil && db.objectPane.tabs != nil {
		db.objectPane.setFolderTabs()
		return
	}
	node := db.currentNode
	db.grid.SetView(controls.GridData{
		Columns: cols, Rows: detailRowSource{SliceRowSource: rows, cols: cols, objs: objs,
			queryStore: node != nil && node.data.Type == NodeQueryStore, extListing: db.extRoot != "", icons: &db.icons},
		RowKey:   func(row int) any { return detailRowIDOf(node, rows, objs, row) },
		Sortable: !isPropertyValueColumns(cols), FillLastColumn: isPropertyValueColumns(cols),
		Compare: func(col int) func(a, b string) int {
			if isVersionColumn(node, cols, col) {
				return compareVersionText
			}
			return nil
		},
	})
	// A two-part version reads as a number to listAutoAlign too. A list with a
	// version column has no numeric one, so all of its columns stay left; nil
	// hands back to the classifier.
	var aligns []controls.ColumnAlign
	for col := range cols {
		if isVersionColumn(node, cols, col) {
			aligns = make([]controls.ColumnAlign, len(cols))
		}
	}
	db.grid.SetColumnAlignments(aligns)
}

// isVersionColumn reports a list's column of versions, which are neither
// decimals nor plain text: 1.10 comes after 1.5.
func isVersionColumn(node *explorerNode, cols []string, col int) bool {
	return node != nil && node.data.Type == NodeCryptographicProviders && cols[col] == "Version"
}

// compareVersionText orders two versions of any shape: runs of ASCII digits by
// value and ahead of text, the text between them case-insensitively, and a
// version before its own extension ("1.0", "1.0-1"). Not compareVersions, which
// reads goSSMS's semver tags.
func compareVersionText(a, b string) int {
	a, b = strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
	for a != "" && b != "" {
		runA, numA := versionRun(a)
		runB, numB := versionRun(b)
		a, b = a[len(runA):], b[len(runB):]
		var c int
		switch {
		case numA && numB:
			// By length first: a run may be too long for an integer.
			runA, runB = strings.TrimLeft(runA, "0"), strings.TrimLeft(runB, "0")
			c = cmp.Or(cmp.Compare(len(runA), len(runB)), strings.Compare(runA, runB))
		case numA:
			c = -1
		case numB:
			c = 1
		default:
			c = strings.Compare(runA, runB)
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(a), len(b))
}

// versionRun is the leading run of s, not empty, that is all ASCII digits or
// has none, and which of the two it is.
func versionRun(s string) (run string, digits bool) {
	isDigit := func(c byte) bool { return c >= '0' && c <= '9' }
	digits = isDigit(s[0])
	end := 1
	for end < len(s) && isDigit(s[end]) == digits {
		end++
	}
	return s[:end], digits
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
func detailRowIDOf(node *explorerNode, rows [][]string, objs []nodeData, i int) detailRowID {
	if len(objs) == len(rows) {
		return detailRowID{obj: objs[i].key(), hasObj: true}
	}
	if node != nil {
		fields := 0
		switch node.data.Type {
		case NodeUserPermissions, NodeRolePermissions:
			fields = 4 // Scope, securable, column and permission; state may change.
		case NodeSchemaPermissions:
			if len(rows[i]) >= 5 {
				// Principal, permission and grantor; state may change.
				return detailRowID{text: fmt.Sprintf("%q", []string{rows[i][0], rows[i][2], rows[i][4]})}
			}
		case NodeServerRolePermissions:
			fields = 2 // Permission and grantor, not mutable state.
		case NodeUserOwnership, NodeRoleOwnership, NodeServerRoleOwnership:
			fields = 2 // Kind and name, not the current owner.
		case NodeLoginPermissions, NodeLoginUserMapping:
			fields = 2 // Permission/grantor or database/user; values may change.
		case NodePolicyFacet:
			fields = 2 // The dependents share a property name.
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

// clearRows forgets the list view on screen, for every path that replaces it
// with something no header click may reorder (an error, the loading state).
func (db *DetailBrowser) clearRows() {
	db.dismissRowMenu()
	db.base = detailRows{}
}

// dismissRowMenu invalidates actions captured against the rows on screen before
// they are replaced or reordered: it bumps rowRevision, discards a held press,
// and closes the grid's overlay. An embedded child's own discard is enough: the
// hosting TabGroup keeps routing the held press here, where it is swallowed.
func (db *DetailBrowser) dismissRowMenu() {
	db.rowRevision++
	if _, held := db.dragZone.Owner(); held {
		db.discardMouseGesture = true
	}
	if db.grid.OverlayActive() {
		db.grid.DismissOverlay()
		db.grid.ResetParentClickPair()
	}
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
