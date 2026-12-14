package tui

import (
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/fabricdw"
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
	return fabricdw.QueryInsightsPreviewSQL(data.Schema, data.Name)
}
