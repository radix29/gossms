package tui

import (
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
)

func loadQueryInsightsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	database, err := l.sc.Server.DatabaseByName(l.ctx, node.data.DBName)
	if err != nil {
		return nil, err
	}
	return listChildren(func() ([]*gosmo.View, error) {
		return database.ViewsInSchema(l.ctx, "queryinsights")
	}, func(view *gosmo.View) *explorerNode {
		child := l.node(view.Name, NodeQueryInsightsView, view.Schema, view.Name, node.data.DBName)
		child.data.IsSystem = true
		child.data.CreateDate = view.CreateDate
		return child
	})
}

func queryInsightsViewMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return []controls.MenuItem{
		newQuery,
		{Divider: true},
		{Label: "Select Top 100 Rows",
			Action:  func() { a.openQueryInsightsView(node) },
			Enabled: func() bool { return sc != nil && sc.IsOpen() }},
		{Divider: true},
		refresh,
	}
}

func (a *App) openQueryInsightsView(node *explorerNode) bool {
	sc := resolveConn(node)
	if sc == nil || !sc.IsOpen() {
		return false
	}
	a.openQueryWithTextAndExecute(sc, node.data.DBName, queryInsightsPreviewSQL(node.data))
	return true
}

func queryInsightsPreviewSQL(data nodeData) string {
	sql := "SELECT TOP (100) *\nFROM " + gosmo.QualifiedName(data.Schema, data.Name)
	switch data.Name {
	case "exec_requests_history":
		// Zero-duration failures and cancellations are still useful diagnostics.
		sql += "\nWHERE [total_elapsed_time_ms] > 0 OR [status] IN (N'Failed', N'Canceled')" +
			"\nORDER BY [submit_time] DESC"
	case "exec_sessions_history":
		sql += "\nWHERE [total_query_elapsed_time_ms] > 0 OR [status] IN (N'Failed', N'Killed')" +
			"\nORDER BY [session_start_time] DESC"
	case "long_running_queries":
		sql += "\nWHERE [median_total_elapsed_time_ms] > 0 OR [last_run_total_elapsed_time_ms] > 0" +
			"\nORDER BY [median_total_elapsed_time_ms] DESC"
	case "frequently_run_queries":
		// The rounded average can be zero even when some executions took time.
		// Avoid the canceled/cancelled counter spelling that differs from the docs.
		sql += "\nWHERE [max_run_total_elapsed_time_ms] > 0 OR [number_of_runs] > [number_of_successful_runs]" +
			"\nORDER BY [number_of_runs] DESC"
	case "sql_pool_insights":
		sql += "\nORDER BY [timestamp] DESC"
	}
	return sql + ";"
}
