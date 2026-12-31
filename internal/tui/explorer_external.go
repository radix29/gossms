package tui

import (
	"slices"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
)

// The External Resources folder — SSMS's home for the PolyBase and Machine
// Learning Services objects, a sibling of Views rather than anything under
// Programmability. Three folders and three leaf loaders, kept in their own
// file for that reason.

// loadExternalResourcesChildren returns the folder's three families.
//
// External Libraries is omitted outright on SQL Server 2016 and older, which
// has no sys.external_libraries at all: gosmo refuses that read with
// ErrUnsupportedVersion, and a folder whose only possible answer is an error
// is worse than no folder. explorerSupport also omits it on engines without
// external-language libraries, including Azure SQL Database.
func loadExternalResourcesChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return l.folders(node.data.DBName,
		explorerFolder{"External Data Sources", NodeExternalDataSources, 0},
		explorerFolder{"External File Formats", NodeExternalFileFormats, oeExternalFileFormats},
		explorerFolder{"External Libraries", NodeExternalLibraries, oeExternalLibraries},
	), nil
}

// loadExternalDataSourcesChildren lists the data sources, on Fabric DW after
// the item's own OneLake Files folder (oneLakeFilesNode) and without Fabric's
// own (hiddenDataSource).
func loadExternalDataSourcesChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	out, err := listDatabaseChildren(l, node, (*gosmo.Database).ExternalDataSources,
		func(s *gosmo.ExternalDataSource) *explorerNode {
			n := l.node(s.Name, NodeExternalDataSource, "", s.Name, node.data.DBName)
			_, n.data.LocalFolder = listingRoot(l.sc, s)
			return n
		})
	if err != nil {
		return nil, err
	}
	out = slices.DeleteFunc(out, func(n *explorerNode) bool { return hiddenDataSource(l.sc, n.data.Name) })
	if n := oneLakeFilesNode(l, node.data.DBName); n != nil {
		out = append([]*explorerNode{n}, out...)
	}
	return out, nil
}

func loadExternalFileFormatsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return listDatabaseChildren(l, node, (*gosmo.Database).ExternalFileFormats,
		func(f *gosmo.ExternalFileFormat) *explorerNode {
			return l.node(f.Name, NodeExternalFileFormat, "", f.Name, node.data.DBName)
		})
}

// loadExternalLibrariesChildren lists the R/Python packages registered with
// CREATE EXTERNAL LIBRARY. The label carries the language, which is the one
// thing separating two libraries of the same name in different runtimes.
func loadExternalLibrariesChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return listDatabaseChildren(l, node, (*gosmo.Database).ExternalLibraries,
		func(lib *gosmo.ExternalLibrary) *explorerNode {
			label := lib.Name
			if lib.Language != "" {
				label += " (" + lib.Language + ")"
			}
			return l.node(label, NodeExternalLibrary, "", lib.Name, node.data.DBName)
		})
}

// The context menus for this family's nodes, looked up through nodeMenus
// (explorer_loaders.go).

// externalDataSourcesMenuItems is the folder's menu: Add External Data Source
// everywhere, and Add Lakehouse on Fabric DW (add_external_data_source_dialog.go).
func externalDataSourcesMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	item := func(label string, show func(*db.ServerConn, *explorerNode)) controls.MenuItem {
		return gate.Item(controls.MenuItem{Label: label, Action: func() { show(sc, node) }}, sc, node.data.DBName,
			gate.ExternalDataSourceCreateRights()...)
	}
	items := []controls.MenuItem{item("Add External Data Source...", a.showAddExternalDataSourceDialog)}
	if sc.IsFabricDW() {
		items = append(items, item("Add Lakehouse...", a.showAddLakehouseDialog))
	}
	return folderMenu(newQuery, refresh, items...)
}

func externalDataSourceMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return propertiesOnlyMenu(newQuery, refresh, func() {
		a.showExternalDataSourcePropertiesFor(sc, node.data.DBName, node.data.Name)
	})
}

func externalFileFormatMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return propertiesOnlyMenu(newQuery, refresh, func() {
		a.showExternalFileFormatPropertiesFor(sc, node.data.DBName, node.data.Name)
	})
}

func externalLibraryMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return propertiesOnlyMenu(newQuery, refresh, func() {
		a.showExternalLibraryPropertiesFor(sc, node.data.DBName, node.data.Name)
	})
}
