package tui

import (
	"fmt"
	"strings"

	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
)

// detail_browser_ops.go is the Object Explorer Details pane's write path: the
// Delete its grid's context menu offers over whatever the block selection covers.
//
// It lives in the pane rather than the tree because controls.TreeView has a single
// selection, so SSMS's multi-object "Delete Object" dialog can't come from there.
//
// Rename and Move to Schema stay in the tree deliberately: neither means anything
// applied to a set, and both are one click away there.

// selectedRowObjects is the object each selected row describes, in row order, or
// nil when this view's rows are not objects (rowObjs empty) or the selection runs
// past them.
//
// DataGrid.SelectedRows, never SelectionBounds: Ctrl+click builds a selection of
// rows that no rectangle describes, and the bounds would name every row between
// two picked ones too. Rows, never cells: which columns a selection covers says
// nothing about which objects it covers.
//
// Nil also when the objects were installed for another node than the current one:
// detailMenuItems pairs them with currentNode's connection.
func (db *DetailBrowser) selectedRowObjects() []nodeData {
	if db.objectPane != nil {
		return nil
	}
	if len(db.rowObjs) == 0 || db.rowObjsNode != db.currentNode {
		return nil
	}
	rows := db.grid.SelectedRows()
	objs := make([]nodeData, 0, len(rows))
	for _, r := range rows {
		obj, ok := db.rowObject(r)
		if !ok {
			return nil
		}
		objs = append(objs, obj)
	}
	if len(objs) == 0 {
		return nil
	}
	return objs
}

// detailMenuItems is the pane's contribution to the grid's cell context menu
// (DataGrid.OnMenuItems), rebuilt every time the menu opens so it describes the
// selection in force rather than the one current when the view loaded.
func (a *App) detailMenuItems(db *DetailBrowser) []controls.MenuItem {
	if db.extRoot != "" {
		return a.extQueryItems(db)
	}
	objs := db.selectedRowObjects()
	if len(objs) == 0 || !db.sourceLive() {
		return nil
	}
	sc := resolveConn(db.currentNode)
	if sc == nil {
		return nil
	}
	// Every selected object has to be deletable, not just the first: a batch that
	// dropped what it could and skipped the rest would be a partial delete nobody
	// asked for.
	for _, n := range objs {
		op := objectOpFor(n.Type)
		if op == nil || (op.drop == nil && op.dropWithOption == nil) {
			return nil
		}
	}
	// A type deleted on its own (a database, a principal, an encryption key) is
	// offered as a withheld item naming the row to keep, not left out of the menu:
	// a Delete that vanishes when a second row is selected reads as the pane
	// having no Delete. confirmDeleteObjects refuses the batch too; this is the
	// half that says so before the click.
	if len(objs) > 1 {
		for _, n := range objs {
			if op := objectOpFor(n.Type); deletedAlone(op, n) {
				return []controls.MenuItem{{
					Label:   deleteItemLabel(objs),
					Enabled: func() bool { return false },
					Note:    soloDeleteReason(op, n),
				}}
			}
		}
	}
	// The folder, not the rows: the objects are gone, and it is the folder's
	// listing that has to be read again — the same reason the tree refreshes a
	// deleted node's parent.
	node := db.currentNode
	revision := db.rowRevision
	valid := func() bool {
		return db.currentNode == node && db.rowRevision == revision &&
			db.rowObjsNode == node && db.sourceLive()
	}
	item := controls.MenuItem{
		Label: deleteItemLabel(objs),
		Action: func() {
			a.confirmDeleteObjectsWhen(sc, objs, func() { a.reloadDetailSource(sc, node) }, valid)
		},
	}
	item = gateDeleteSelection(item, sc, objs)
	permitted := item.Enabled
	item.Enabled = func() bool { return valid() && permitted() }
	return []controls.MenuItem{item}
}

// sourceLive reports whether the node on screen, and every ancestor, is still in
// the tree and its connection open: row actions are offered only then.
func (db *DetailBrowser) sourceLive() bool {
	if db.currentNode == nil {
		return false
	}
	for node := db.currentNode; node != nil; node = node.Parent {
		if node.Retired() {
			return false
		}
	}
	sc := resolveConn(db.currentNode)
	return sc != nil && sc.IsOpen()
}

func (a *App) reloadDetailSource(sc *dbconn.ServerConn, node *explorerNode) {
	if node == nil {
		return
	}
	source := sameNodeAs(node)
	owner := node.Parent
	isOwner := func(n *explorerNode) bool {
		return owner != nil && objectDetailEnabled(owner.data.Type) &&
			resolveConn(n) == sc && n.data.key() == owner.data.key()
	}
	if !a.explorer.ReloadFolders(sc, source) {
		a.detailBrowser.InvalidateWhere(a, func(n *explorerNode) bool {
			return (resolveConn(n) == sc && source(n.data)) || isOwner(n)
		})
	} else if owner != nil && objectDetailEnabled(owner.data.Type) && a.detailBrowser != nil &&
		(a.detailBrowser.currentNode == nil || !isOwner(a.detailBrowser.currentNode)) {
		a.detailBrowser.InvalidateWhere(a, isOwner)
	}
}

// deleteItemLabel names what the item deletes: the plain verb for one object,
// the count and the shared noun for a selection of one kind, and a bare count
// for a mixed one.
func deleteItemLabel(objs []nodeData) string {
	if len(objs) == 1 {
		return "Delete..."
	}
	noun := objectOpFor(objs[0].Type).noun
	for _, n := range objs[1:] {
		if objectOpFor(n.Type).noun != noun {
			return fmt.Sprintf("Delete %d Objects...", len(objs))
		}
	}
	return fmt.Sprintf("Delete %d %s...", len(objs), pluralNoun(noun))
}

// pluralNoun pluralises an objectOp noun. Two rules cover the table
// (TestEveryObjectOpNounPluralises keeps that true as it grows): "Index" is the
// only one taking -es, and "Security Policy" the only one taking -ies ("Key"
// keeps its -s, its y following a vowel).
func pluralNoun(noun string) string {
	switch {
	case strings.HasSuffix(noun, "x") || strings.HasSuffix(noun, "s") ||
		strings.HasSuffix(noun, "ch") || strings.HasSuffix(noun, "sh"):
		return noun + "es"
	case strings.HasSuffix(noun, "y") && !strings.ContainsAny(noun[len(noun)-2:len(noun)-1], "aeiou"):
		return noun[:len(noun)-1] + "ies"
	}
	return noun + "s"
}

// gateDeleteSelection withholds Delete unless every selected object may be
// deleted: the rights objectOpsMenuItems gates the tree's Delete on, asked per
// object, plus the two rules the tree applies through nodeData.IsSystem and
// nodeData.IndexOwned.
//
// Per object rather than once for the folder: gate.AlterOnSchema and
// gate.AlterOnObject answer about a named securable, so a selection spanning two
// schemas can be permitted in one and refused in the other.
//
// The note names the offending object, which gate's does not: "needs ALTER" on a
// forty-row selection doesn't say which row to deselect.
func gateDeleteSelection(item controls.MenuItem, sc *dbconn.ServerConn, objs []nodeData) controls.MenuItem {
	firstDenied := func() (nodeData, bool) {
		for _, n := range objs {
			if n.IsSystem || n.IndexOwned || ssisLoginRefuses(n) {
				return n, true
			}
			if !gate.AllowsAllOn(sc, n.DBName, objectDataSchema(n), objectDataObject(n), objectDropRightGroups(n)...) {
				return n, true
			}
		}
		return nodeData{}, false
	}
	item.Enabled = func() bool { _, denied := firstDenied(); return !denied }
	if n, denied := firstDenied(); denied {
		if n.IsSystem {
			item.Note = objectDataName(n) + " is a system object"
		} else if n.IndexOwned {
			item.Note = objectDataName(n) + " " + indexOwnedNote
		} else if ssisLoginRefuses(n) {
			item.Note = ssisLoginNote
		} else {
			r, _ := gate.Missing(sc, n.DBName, objectDataSchema(n), objectDataObject(n), objectDropRightGroups(n)...)
			item.Note = objectDataName(n) + " needs " + gate.NoteName(r)
		}
	}
	return item
}

// objectDataSchema and objectDataObject are objectOpSchema/objectOpName for a
// nodeData on its own — see those two for why a schema node answers "" to both.
//
// A plan guide answers with the routine an OBJECT-scoped guide is bound to,
// and "" for the other scopes: the guide itself is no securable gosmo probes,
// and the routine's ALTER is what permits the drop — see objectDataRights.
func objectDataSchema(n nodeData) string {
	switch n.Type {
	case NodeSchema:
		return ""
	case NodePlanGuide:
		return n.ScopeSchema
	}
	return n.Schema
}

func objectDataObject(n nodeData) string {
	switch n.Type {
	// A trigger is a sys.objects row, but its rights are its table's or view's: no
	// permission can be granted on the trigger itself.
	case NodeColumn, NodeIndex, NodeStatistic, NodeKey, NodeForeignKey, NodeCheck, NodeTrigger:
		return n.TableName
	case NodeSchema:
		return ""
	case NodePlanGuide:
		return n.ScopeName
	}
	return n.Name
}
