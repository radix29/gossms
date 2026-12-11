package tui

import (
	"context"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
)

func loadUsedByChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	database, err := l.sc.Server.DatabaseByName(l.ctx, node.data.DBName)
	if err != nil {
		return nil, err
	}
	dependents, err := database.Dependents(l.ctx, node.data.Schema, node.data.Name)
	if err != nil {
		return nil, err
	}
	if len(dependents) == 0 {
		visible, err := database.HasPermission(l.ctx, "VIEW DEFINITION")
		if err != nil {
			return nil, err
		}
		if !visible {
			return []*explorerNode{l.node("N/A", NodeError, "", "", node.data.DBName)}, nil
		}
	}
	children := make([]*explorerNode, 0, len(dependents))
	for _, dep := range dependents {
		child := l.schemaNode(NodeUsedByObject, dep.Schema, dep.Name, node.data.DBName)
		child.data.DependencyType = dep.TypeDesc
		children = append(children, child)
	}
	return children, nil
}

// dependencyObjectType supplies the original object's icon and definition
// reader without giving the reference its children or write operations.
func dependencyObjectType(typeDesc string) (NodeType, gosmo.FunctionType) {
	switch typeDesc {
	case "VIEW":
		return NodeView, ""
	case "SQL_STORED_PROCEDURE", "CLR_STORED_PROCEDURE", "EXTENDED_STORED_PROCEDURE":
		return NodeStoredProcedure, ""
	case "SQL_SCALAR_FUNCTION":
		return NodeFunction, gosmo.FunctionTypeScalar
	case "SQL_INLINE_TABLE_VALUED_FUNCTION":
		return NodeFunction, gosmo.FunctionTypeInlineTable
	case "SQL_TABLE_VALUED_FUNCTION":
		return NodeFunction, gosmo.FunctionTypeTable
	case "CLR_SCALAR_FUNCTION":
		return NodeFunction, gosmo.FunctionTypeCLRScalar
	case "CLR_TABLE_VALUED_FUNCTION":
		return NodeFunction, gosmo.FunctionTypeCLRTable
	case "SQL_TRIGGER", "CLR_TRIGGER":
		return NodeTrigger, ""
	case "USER_TABLE":
		return NodeTable, ""
	}
	return NodeUsedByObject, ""
}

func usedByDefinitionRows(ctx context.Context, sc *db.ServerConn, node *explorerNode) ([][]string, error) {
	n := node.data
	body := ""
	database, err := sc.Server.DatabaseByName(ctx, n.DBName)
	if err == nil {
		typ, _ := dependencyObjectType(n.DependencyType)
		switch typ {
		case NodeView:
			body, err = database.ViewRef(n.Schema, n.Name).Definition(ctx)
		case NodeStoredProcedure:
			body, err = database.StoredProcedureRef(n.Schema, n.Name).Definition(ctx)
		case NodeFunction:
			body, err = database.UserDefinedFunctionRef(n.Schema, n.Name).Definition(ctx)
		case NodeTrigger:
			body, err = database.TriggerRef(n.Schema, n.Name).Definition(ctx)
		}
	}
	if err != nil || strings.TrimSpace(body) == "" {
		body = "N/A"
	}
	return [][]string{{"Definition", body}}, err
}
