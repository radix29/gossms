package tui

import (
	"context"
	"strings"

	dbconn "github.com/radix29/gossms/internal/db"
)

func viewDefinitionRows(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([][]string, error) {
	n := node.data
	body := ""
	database, err := sc.Server.DatabaseByName(ctx, n.DBName)
	if err == nil {
		body, err = database.ViewRef(n.Schema, n.Name).Definition(ctx)
		body = strings.TrimSpace(body)
	}
	if err != nil {
		body = "-- Definition unavailable: " + strings.ReplaceAll(displayError(err).Error(), "\n", "\n-- ")
	} else if body == "" {
		body = "-- Definition unavailable (encrypted or VIEW DEFINITION permission is missing)."
	}
	return [][]string{{"Definition", body}}, err
}
