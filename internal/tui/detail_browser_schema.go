package tui

import (
	"context"
	"slices"
	"strconv"

	dbconn "github.com/radix29/gossms/internal/db"
)

func schemaSummaryRows(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([][]string, error) {
	rows := basicDetailRows(node)
	schema, err := findSchema(ctx, sc, node.data.DBName, node.data.Name)
	if err != nil {
		return rows, err
	}
	rows[1][1] = strconv.Itoa(schema.ID)
	rows[2][1] = schema.Owner
	rows[3][1] = boolStr(schema.IsSystem())
	return rows, nil
}

func schemaFoldersDetail(_ context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	var rows [][]string
	for _, folder := range []struct {
		name string
		typ  NodeType
	}{
		{"Tables", NodeTables},
		{"Views", NodeViews},
		{"Procedures", NodeStoredProcedures},
		{"Functions", NodeFunctions},
		{"Permissions", NodeSchemaPermissions},
	} {
		rows = append(rows, []string{folder.name, detailFolderValue})
		*objs = append(*objs, nodeData{Type: folder.typ, DBName: node.data.DBName, Schema: node.data.Name, conn: sc})
	}
	return propertyValueColumns, rows, nil
}

// These folders exist only in the schema's Details selector, not in the tree.
func isSchemaDetailFolder(node *explorerNode) bool {
	return node != nil && node.Parent != nil && node.Parent.data.Type == NodeSchema
}

func schemaDetailDependsOn(node *explorerNode, source nodeData) bool {
	if !isSchemaDetailFolder(node) || node.data.DBName != source.DBName ||
		source.Schema != "" && node.data.Schema != source.Schema {
		return false
	}
	typ := source.Type
	if typ == NodeSchemaGroup {
		typ = source.GroupOf
	}
	switch typ {
	case NodeTables, NodeFileTables, NodeExternalTables, NodeGraphTables, NodeTable:
		typ = NodeTables
	case NodeView, NodeViews:
		typ = NodeViews
	case NodeStoredProcedure, NodeStoredProcedures:
		typ = NodeStoredProcedures
	case NodeFunctions, NodeExternalFunctions, NodeFunction:
		typ = NodeFunctions
	default:
		return false
	}
	return node.data.Type == typ
}

func (db *DetailBrowser) loadSchemaContents(fetchCtx context.Context, app *App, sc *dbconn.ServerConn, node *explorerNode, seq int) {
	snap := node.snapshot()
	app.safegoRepair("loading schema details", db.panicRepair(node, seq), func() {
		ctx, cancel := context.WithTimeout(fetchCtx, childFetchTimeout)
		defer cancel()
		cols, rows, err := schemaContentsDetail(ctx, sc, snap)
		db.postFinalResult(app, node, seq, &detailResult{
			cols: cols, rows: rows, err: err, uncacheable: ctx.Err() != nil,
		})
	})
}

func schemaContentsDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([]string, [][]string, error) {
	if node.data.Type == NodeTables || node.data.Type == NodeSchemaPermissions {
		d, err := sc.Server.DatabaseByName(ctx, node.data.DBName)
		if err != nil {
			return nil, nil, err
		}
		var rows [][]string
		if node.data.Type == NodeTables {
			tables, err := d.TablesBySchema(ctx, node.data.Schema)
			if err != nil {
				return nil, nil, err
			}
			for _, t := range tables {
				rows = append(rows, []string{t.Schema + "." + t.Name, formatSQLDate(t.CreateDate), formatSQLDate(t.ModifyDate)})
			}
			return moduleFolderColumns, rows, nil
		}
		perms, err := d.SchemaPermissions(ctx, node.data.Schema)
		if err != nil {
			return nil, nil, err
		}
		for _, p := range perms {
			rows = append(rows, []string{p.Principal, string(p.PrincipalType), string(p.Permission), string(p.State), p.Grantor})
		}
		return []string{"Principal", "Type", "Permission", "State", "Grantor"}, rows, nil
	}
	var objs []nodeData
	cols, rows, err := fetchNodeDetails(ctx, sc, node, &objs)
	if err != nil {
		return nil, nil, err
	}
	rows, objs = rowsInSchema(rows, objs, node.data.Schema)
	if node.data.Type == NodeFunctions {
		if sc.IsFabricDW() {
			external := node.snapshot()
			external.data.Type = NodeExternalFunctions
			var externalObjs []nodeData
			_, externalRows, err := fetchNodeDetails(ctx, sc, external, &externalObjs)
			if err != nil {
				return nil, nil, err
			}
			externalRows, externalObjs = rowsInSchema(externalRows, externalObjs, node.data.Schema)
			rows, objs = append(rows, externalRows...), append(objs, externalObjs...)
		}
		cols = append(slices.Clone(cols), "Type")
		for i := range rows {
			rows[i] = append(rows[i], string(objs[i].FuncType))
		}
	}
	return cols, rows, nil
}
