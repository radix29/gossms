package tui

import (
	"context"
	"errors"
	"strings"

	dbconn "github.com/radix29/gossms/internal/db"
)

func hasFunctionParametersDetails(sc *dbconn.ServerConn, node *explorerNode) bool {
	return sc != nil && sc.IsFabricDW() && node.data.Type == NodeFunction && node.data.FuncType == "XF"
}

func functionParametersRows(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([]string, [][]string, error) {
	n := node.data
	database, err := sc.Server.DatabaseByName(ctx, n.DBName)
	if err != nil {
		return nil, nil, err
	}
	parameters, err := database.Parameters(ctx, n.Schema, n.Name)
	if err != nil {
		return nil, nil, err
	}
	rows := make([][]string, 0, len(parameters))
	for _, parameter := range parameters {
		rows = append(rows, []string{parameter.Name, parameter.TypeString(), yesNo(parameter.IsOutput), yesNo(parameter.HasDefault)})
	}
	return []string{"Name", "Data Type", "Output", "Has Default"}, rows, nil
}

func moduleDefinitionRows(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([][]string, error) {
	n := node.data
	var body string
	var err error
	var returnType string
	var returnErr error
	if n.Type == NodeServerTrigger {
		trigger, readErr := sc.Server.ServerTriggerByName(ctx, n.Name)
		err = readErr
		if err == nil {
			body = trigger.Definition
		}
	} else {
		database, readErr := sc.Server.DatabaseByName(ctx, n.DBName)
		err = readErr
		if err == nil {
			switch n.Type {
			case NodeStoredProcedure:
				body, err = database.StoredProcedureRef(n.Schema, n.Name).Definition(ctx)
			case NodeFunction:
				body, err = database.UserDefinedFunctionRef(n.Schema, n.Name).Definition(ctx)
				if hasFunctionParametersDetails(sc, node) {
					result, readErr := database.ReturnType(ctx, n.Schema, n.Name)
					returnErr = readErr
					if readErr == nil && result != nil {
						returnType = result.TypeString()
					}
				}
			case NodeTrigger:
				body, err = database.TriggerRef(n.Schema, n.Name).Definition(ctx)
			case NodeDatabaseTrigger:
				trigger, readErr := database.DatabaseTriggerByName(ctx, n.Name)
				err = readErr
				if err == nil {
					body = trigger.Definition
				}
			}
		}
	}
	if err != nil {
		message := strings.ReplaceAll(displayError(err).Error(), "\r\n", "\n")
		message = strings.ReplaceAll(message, "\r", "\n")
		body = "-- Definition unavailable: " + strings.ReplaceAll(message, "\n", "\n-- ")
	} else if strings.TrimSpace(body) == "" {
		body = "-- Definition unavailable (encrypted, insufficient permissions, or no SQL module definition)."
	}
	rows := [][]string{{"Definition", body}}
	if returnType != "" {
		rows = append(rows, []string{"Return Type", returnType})
	}
	if returnErr != nil {
		err = errors.Join(err, returnErr)
	}
	return rows, err
}
