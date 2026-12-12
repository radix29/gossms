package tui

import gosmo "github.com/radix29/gosmo"

func usedByFolder(l loaderCtx, node *explorerNode) *explorerNode {
	return l.node(nodeTypeName(NodeUsedBy), NodeUsedBy, node.data.Schema, node.data.Name, node.data.DBName)
}

func loadModuleChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return []*explorerNode{usedByFolder(l, node)}, nil
}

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
