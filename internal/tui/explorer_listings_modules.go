package tui

import (
	"context"
	"time"

	dbconn "github.com/radix29/gossms/internal/db"
)

type moduleListingRecord struct {
	listingChild
	modified time.Time
}

type moduleListing struct {
	folders []listingChild
	modules []moduleListingRecord
}

func readModuleListing(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (listingRecords, error) {
	return folderModules(ctx, sc, data)
}

func folderModules(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (*moduleListing, error) {
	database, err := sc.Server.DatabaseByName(ctx, data.DBName)
	if err != nil {
		return nil, err
	}
	system := data.Type == NodeSystemViews || data.Type == NodeSystemProcedures || data.Type == NodeSystemFunctions
	result := &moduleListing{}
	add := func(object nodeData, modified time.Time) {
		object.DBName, object.IsSystem, object.conn = data.DBName, system, sc
		result.modules = append(result.modules, moduleListingRecord{
			listingChild: listingChild{label: object.Schema + "." + object.Name, data: object},
			modified:     modified,
		})
	}
	filter := serverFilter(data.Filter)
	switch data.Type {
	case NodeViews, NodeSystemViews:
		list := database.Views
		if system {
			list = database.SystemViews
		}
		views, err := list(ctx, filter)
		if err != nil {
			return nil, err
		}
		for _, view := range views {
			add(nodeData{Type: NodeView, Schema: view.Schema, Name: view.Name,
				CreateDate: view.CreateDate}, view.ModifyDate)
		}
	case NodeStoredProcedures, NodeSystemProcedures:
		list := database.StoredProcedures
		if system {
			list = database.SystemStoredProcedures
		}
		procedures, err := list(ctx, filter)
		if err != nil {
			return nil, err
		}
		for _, procedure := range procedures {
			add(nodeData{Type: NodeStoredProcedure, Schema: procedure.Schema, Name: procedure.Name,
				CreateDate: procedure.CreateDate}, procedure.ModifyDate)
		}
	case NodeFunctions, NodeSystemFunctions, NodeExternalFunctions:
		list := database.UserDefinedFunctions
		switch data.Type {
		case NodeSystemFunctions:
			list = database.SystemFunctions
		case NodeExternalFunctions:
			list = database.ExternalFunctions
		}
		functions, err := list(ctx, filter)
		if err != nil {
			return nil, err
		}
		for _, function := range functions {
			add(nodeData{Type: NodeFunction, Schema: function.Schema, Name: function.Name,
				CreateDate: function.CreateDate, FuncType: function.FuncType}, function.ModifyDate)
		}
	default:
		return nil, errListingUnavailable
	}
	result.modules = filterObjects(data.Filter, result.modules, func(record moduleListingRecord) nodeData {
		return record.data
	})
	fixed := NodeError
	switch data.Type {
	case NodeViews:
		fixed = NodeSystemViews
	case NodeStoredProcedures:
		fixed = NodeSystemProcedures
	case NodeFunctions:
		fixed = NodeSystemFunctions
	}
	if fixed != NodeError {
		result.folders = []listingChild{{label: nodeTypeName(fixed),
			data: nodeData{Type: fixed, DBName: data.DBName, conn: sc}}}
	}
	return result, nil
}

func (r *moduleListing) children() []*explorerNode {
	children := make([]*explorerNode, 0, len(r.folders)+len(r.modules))
	for _, folder := range r.folders {
		children = append(children, &explorerNode{label: folder.label, data: folder.data})
	}
	for _, module := range r.modules {
		children = append(children, &explorerNode{label: module.label, data: module.data})
	}
	return children
}

func (r *moduleListing) projection(schema string) ([][]string, []nodeData) {
	var rows [][]string
	var objects []nodeData
	if schema == "" {
		for _, folder := range r.folders {
			rows = append(rows, []string{folder.label, "", ""})
			objects = append(objects, folder.data)
		}
	}
	for _, module := range r.modules {
		if schema == "" || module.data.Schema == schema {
			rows = append(rows, []string{module.label, formatSQLDate(module.data.CreateDate), formatSQLDate(module.modified)})
			objects = append(objects, module.data)
		}
	}
	return rows, objects
}

// folderDetails implements listingFolderDetails.
func (r *moduleListing) folderDetails(data nodeData, schema string, grouped bool) ([]string, [][]string, []nodeData) {
	rows, objects := r.projection(schema)
	if grouped {
		rows, objects = groupedFolderRows(data, objects)
		return groupedFolderColumns, rows, objects
	}
	return moduleFolderColumns, rows, objects
}
