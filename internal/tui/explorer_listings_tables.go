package tui

import (
	"context"

	gosmo "github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
)

var listingProviders = map[NodeType]listingProvider{
	NodeTables: readTableListing, NodeSystemTables: readTableListing,
	NodeFileTables: readTableListing, NodeExternalTables: readTableListing,
	NodeGraphTables: readTableListing,
	NodeViews:       readModuleListing, NodeSystemViews: readModuleListing,
	NodeStoredProcedures: readModuleListing, NodeSystemProcedures: readModuleListing,
	NodeFunctions: readModuleListing, NodeSystemFunctions: readModuleListing,
	NodeExternalFunctions: readModuleListing,
	NodeDatabases:         readDatabaseListing,
	NodeUsers:             readUserListing,
}

func listingProviderFor(kind NodeType) listingProvider {
	if childLoaders[kind] == nil {
		return nil
	}
	return listingProviders[kind]
}

type listingChild struct {
	label string
	data  nodeData
}

type tableListingRecord struct {
	listingChild
	objectID int
}

// The adapter owns SDK/rich data. No SDK Table pointer or mutable projection
// slice escapes into the shared records.
type tableListing struct {
	database *gosmo.Database
	folders  []listingChild
	tables   []tableListingRecord
}

func readTableListing(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (listingRecords, error) {
	database, tables, err := folderTables(ctx, sc, data)
	if err != nil {
		return nil, err
	}
	result := &tableListing{database: database}
	if data.Type == NodeTables {
		folders, err := tableSubFolders(loaderCtx{ctx: ctx, sc: sc}, &explorerNode{data: data}, database)
		if err != nil {
			return nil, err // successful Tables alone is not a complete parent
		}
		for _, folder := range folders {
			result.folders = append(result.folders, listingChild{label: folder.label, data: folder.data})
		}
	}
	for _, table := range tables {
		result.tables = append(result.tables, tableListingRecord{
			listingChild: listingChild{label: tableLabel(table), data: nodeData{
				Type: NodeTable, DBName: data.DBName, Schema: table.Schema, Name: table.Name,
				CreateDate: table.CreateDate, IsMemoryOptimized: table.IsMemoryOptimized,
				IsSystem: data.Type == NodeSystemTables, conn: sc,
			}},
			objectID: table.ObjectID,
		})
	}
	return result, nil
}

func (r *tableListing) children() []*explorerNode {
	children := make([]*explorerNode, 0, len(r.folders)+len(r.tables))
	for _, folder := range r.folders {
		children = append(children, &explorerNode{label: folder.label, data: folder.data})
	}
	for _, table := range r.tables {
		children = append(children, &explorerNode{label: table.label, data: table.data})
	}
	return children
}

func (r *tableListing) projection(data nodeData, schema string, grouped bool) ([][]string, []nodeData, []tableListingRecord) {
	var rows [][]string
	var objects []nodeData
	var tables []tableListingRecord
	if schema == "" {
		for _, folder := range r.folders {
			row := make([]string, len(tablesFolderColumns))
			row[0] = folder.label
			rows = append(rows, row)
			objects = append(objects, folder.data)
		}
	}
	for _, table := range r.tables {
		if schema != "" && table.data.Schema != schema {
			continue
		}
		tables = append(tables, table)
		rows = append(rows, []string{table.label, "…", "…", "…", "…"})
		objects = append(objects, table.data)
	}
	if grouped {
		rows = nil
		for _, folder := range r.folders {
			rows = append(rows, []string{folder.label, ""})
		}
		objects = objects[:len(r.folders)]
		var flat []nodeData
		for _, table := range tables {
			flat = append(flat, table.data)
		}
		for _, row := range schemaCountRows(flat) {
			rows = append(rows, row)
			objects = append(objects, nodeData{
				Type: NodeSchemaGroup, DBName: data.DBName, Schema: row[0],
				GroupOf: data.Type, conn: data.conn,
			})
		}
	}
	return rows, objects, tables
}
