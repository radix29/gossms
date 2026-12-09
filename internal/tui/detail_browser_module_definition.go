package tui

import (
	"context"
	"strings"

	dbconn "github.com/radix29/gossms/internal/db"
)

func moduleDefinitionRows(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([][]string, error) {
	n := node.data
	var body string
	var err error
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
	return [][]string{{"Definition", body}}, err
}
