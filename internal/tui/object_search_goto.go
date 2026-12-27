package tui

import (
	"fmt"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
)

// object_search_goto.go finds a search result's node in Object Explorer: which
// folders lead to each kind of object, and the walk down them, which loads
// what is not loaded and says what stopped it.

// databaseHome is the folder a database is listed in.
type databaseHome int

const (
	homeUser databaseHome = iota
	homeSystem
	homeSnapshot
)

func databaseHomeOf(d *gosmo.Database) databaseHome {
	switch {
	case d.IsSnapshot():
		return homeSnapshot
	case inSystemDatabases(d):
		return homeSystem
	}
	return homeUser
}

// objectHit is one search result and the database it is in.
type objectHit struct {
	*gosmo.ObjectMatch
	database string
	home     databaseHome
}

// objectKind is where Object Explorer files a kind of object: its node type
// and the folders to it from the database.
type objectKind struct {
	node    NodeType
	folders []NodeType
}

// objectKindOf is a matched object's kind; ok is false for one Object Explorer
// has no node for.
func objectKindOf(m *gosmo.ObjectMatch) (k objectKind, ok bool) {
	switch m.TypeDesc {
	case gosmo.TypeDescAliasType:
		return objectKind{NodeUserDefinedDataType, []NodeType{NodeProgrammability, NodeTypes, NodeUserDefinedDataTypes}}, true
	case gosmo.TypeDescTableType:
		return objectKind{NodeUserDefinedTableType, []NodeType{NodeProgrammability, NodeTypes, NodeUserDefinedTableTypes}}, true
	case gosmo.TypeDescCLRType:
		return objectKind{NodeUserDefinedType, []NodeType{NodeProgrammability, NodeTypes, NodeUserDefinedTypes}}, true
	}
	switch m.Type {
	case "U":
		folders := []NodeType{NodeTables}
		switch m.TableKind {
		case gosmo.TableKindSystem:
			folders = append(folders, NodeSystemTables)
		case gosmo.TableKindFileTable:
			folders = append(folders, NodeFileTables)
		case gosmo.TableKindExternal:
			folders = append(folders, NodeExternalTables)
		case gosmo.TableKindGraph:
			folders = append(folders, NodeGraphTables)
		}
		return objectKind{NodeTable, folders}, true
	case "V":
		return objectKind{NodeView, []NodeType{NodeViews}}, true
	case "P", "PC", "X":
		return objectKind{NodeStoredProcedure, []NodeType{NodeProgrammability, NodeStoredProcedures}}, true
	case "FN", "IF", "TF", "FS", "FT":
		return objectKind{NodeFunction, []NodeType{NodeProgrammability, NodeFunctions}}, true
	case "XF":
		return objectKind{NodeFunction, []NodeType{NodeProgrammability, NodeExternalFunctions}}, true
	case "TR", "TA":
		// The folders are its table's or view's; objectSteps adds them.
		return objectKind{NodeTrigger, nil}, true
	case "SO":
		return objectKind{NodeSequence, []NodeType{NodeProgrammability, NodeSequences}}, true
	case "SN":
		return objectKind{NodeSynonym, []NodeType{NodeProgrammability, NodeSynonyms}}, true
	case "R":
		return objectKind{NodeRule, []NodeType{NodeProgrammability, NodeRules}}, true
	case "D":
		return objectKind{NodeDefault, []NodeType{NodeProgrammability, NodeDefaults}}, true
	}
	return objectKind{}, false
}

// nodeData is h's object (a column match's table or view) as Object Explorer
// describes it, for the actions a node offers.
func (h objectHit) nodeData(sc *db.ServerConn) (nodeData, bool) {
	k, ok := objectKindOf(h.ObjectMatch)
	if !ok {
		return nodeData{}, false
	}
	d := nodeData{
		Type: k.node, Schema: h.Schema, Name: h.Name, DBName: h.database, conn: sc,
		IsSystem: h.Type == "U" && h.TableKind == gosmo.TableKindSystem,
	}
	switch k.node {
	case NodeFunction:
		d.FuncType = gosmo.FunctionType(h.Type)
	case NodeTrigger:
		d.TableName = h.ParentName
	}
	return d, true
}

// gotoStep is one level of the walk to a node. object marks a level that
// lists objects, whose children a reload or a filter can change; the other
// levels are fixed folders.
type gotoStep struct {
	match  func(*explorerNode) bool
	object bool
}

func folderStep(t NodeType) gotoStep {
	return gotoStep{match: func(n *explorerNode) bool { return n.data.Type == t }}
}

func objectStep(t NodeType, schema, name string) gotoStep {
	return gotoStep{object: true, match: func(n *explorerNode) bool {
		return n.data.Type == t && n.data.Schema == schema && n.data.Name == name
	}}
}

// objectSteps is the path from the server node to h, nil for a kind Object
// Explorer has no node for. A column match leads to the column.
func objectSteps(sc *db.ServerConn, h objectHit) []gotoStep {
	kind, ok := objectKindOf(h.ObjectMatch)
	if !ok {
		return nil
	}
	steps := []gotoStep{folderStep(NodeDatabases)}
	database := NodeDatabase
	switch h.home {
	case homeSystem:
		steps = append(steps, folderStep(NodeSystemDatabases))
	case homeSnapshot:
		steps = append(steps, folderStep(NodeDatabaseSnapshots))
		database = NodeDatabaseSnapshot
	}
	collation := serverCollation(sc)
	steps = append(steps, gotoStep{object: true, match: func(n *explorerNode) bool {
		return n.data.Type == database && gosmo.SameName(collation, n.data.DBName, h.database)
	}})

	object := objectStep(kind.node, h.Schema, h.Name)
	if kind.node == NodeTrigger {
		parent := NodeTable
		kind.folders = []NodeType{NodeTables}
		if h.ParentTypeDesc == "VIEW" {
			parent, kind.folders = NodeView, []NodeType{NodeViews}
		} else if h.TableKind != gosmo.TableKindAll {
			k, _ := objectKindOf(&gosmo.ObjectMatch{Type: "U", TableKind: h.TableKind})
			kind.folders = k.folders
		}
		object = objectStep(parent, h.ParentSchema, h.ParentName)
	}
	for _, f := range kind.folders {
		steps = append(steps, folderStep(f))
	}
	steps = append(steps, object)
	switch {
	case kind.node == NodeTrigger:
		steps = append(steps, folderStep(NodeTriggers), objectStep(NodeTrigger, h.Schema, h.Name))
	case h.Column != "" && kind.node == NodeView:
		steps = append(steps, folderStep(NodeViewColumns), objectStep(NodeViewColumn, h.Schema, h.Column))
	case h.Column != "":
		steps = append(steps, folderStep(NodeColumns), objectStep(NodeColumn, h.Schema, h.Column))
	}
	return steps
}

// goToObject selects h's node in Object Explorer, revealing and focusing the
// pane and loading the folders on the way. Any selection, collapse on the way
// or focus change by the user meanwhile ends the walk (drillIntoOr).
func (a *App) goToObject(sc *db.ServerConn, h objectHit) {
	if !a.requireConn(sc) {
		return
	}
	what := objectHitLabel(h)
	steps := objectSteps(sc, h)
	if steps == nil {
		a.setStatus("Object Explorer has no node for " + what)
		return
	}
	for _, root := range a.explorer.tree.Roots() {
		if root.data.conn == sc {
			a.focusExplorer()
			a.setStatus("Opening " + what + " in Object Explorer...")
			a.goToNode(root, steps, what, false)
			return
		}
	}
	a.setStatus("The server is no longer in Object Explorer")
}

// goToNode walks steps down from parent. reloaded says parent's children were
// just read for this walk, so a miss is not a stale folder.
func (a *App) goToNode(parent *explorerNode, steps []gotoStep, what string, reloaded bool) {
	if parent.Retired() {
		a.setStatus("Object Explorer changed; search again to go to " + what)
		return
	}
	step := steps[0]
	reloaded = reloaded || !parent.Loaded || parent.detailsStale
	a.explorer.drillIntoOr(parent, step.match, func(n *explorerNode) {
		if len(steps) > 1 {
			a.goToNode(n, steps[1:], what, false)
			return
		}
		a.explorer.tree.Select(n)
		a.setStatus(a.nodePath(n))
	}, func() { a.goToMissed(parent, steps, what, reloaded) })
}

// goToMissed handles a level that does not list the next node: a folder read
// before the object was created is read again, and a filter that may hide it
// is offered for removal.
func (a *App) goToMissed(parent *explorerNode, steps []gotoStep, what string, reloaded bool) {
	if len(parent.Children) == 1 && parent.Children[0].data.Type == NodeError {
		a.setStatus(fmt.Sprintf("Cannot go to %s: %s", what, parent.Children[0].label))
		return
	}
	if steps[0].object && !reloaded {
		a.explorer.Reload(parent)
		a.goToNode(parent, steps, what, true)
		return
	}
	if f := parent.data.Filter; f.active() {
		a.setStatus("")
		a.confirmDialog().ShowConfirm("Folder Is Filtered",
			fmt.Sprintf("The filter on %s (%s) hides what leads to %s. Remove the filter?", parent.label, f.summary(), what),
			func(confirmed bool) {
				if !confirmed || parent.Retired() {
					return
				}
				a.applyNodeFilter(parent, nil)
				a.goToNode(parent, steps, what, true)
			})
		return
	}
	a.setStatus(fmt.Sprintf("%s is not listed under %s", what, a.nodePath(parent)))
}
