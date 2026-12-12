package tui

import (
	"context"
	"strings"

	dbconn "github.com/radix29/gossms/internal/db"
)

func (p *objectDetailPane) usedByRowsChanged() {
	child := p.child
	empty := child.currentNode != nil && child.currentNode.data.Type == NodeUsedBy &&
		child.currentNode.data.Filter == nil && child.rowObjsNode == child.currentNode &&
		child.base.cols != nil && len(child.base.rows) == 0
	if empty == p.usedByHidden {
		return
	}
	p.usedByHidden = empty
	_, held := p.gesture.Owner()
	p.owner.discardMouseGesture = p.owner.discardMouseGesture || held
	p.layout(p.owner.bodyRect())
}

func (db *DetailBrowser) loadUsedByDetails(fetchCtx context.Context, app *App, sc *dbconn.ServerConn, node *explorerNode, seq int) {
	snap := node.snapshot()
	app.safegoRepair("loading dependency details", db.panicRepair(node, seq), func() {
		ctx, cancel := context.WithTimeout(fetchCtx, childFetchTimeout)
		defer cancel()
		children, err := loadUsedByChildren(loaderCtx{ctx: ctx, sc: sc}, snap)
		if err != nil {
			db.postFinal(app, node, seq, nil, nil, err)
			return
		}
		children = filterChildren(snap.data.Filter, children)
		cols := []string{"Name", "Type", "Created", "Modified"}
		rows := make([][]string, len(children))
		objs := make([]nodeData, len(children))
		for i, child := range children {
			objs[i] = child.data
			rows[i] = []string{child.label, "", "", ""}
			if child.data.Type == NodeUsedByObject {
				typ, _ := dependencyObjectType(child.data.DependencyType)
				label := child.data.DependencyType
				if typ != NodeUsedByObject {
					label = nodeTypeName(typ)
				}
				rows[i][1], rows[i][2], rows[i][3] = label, "...", "..."
			}
		}
		db.postPartialObjects(app, seq, cols, rows, objs)
		database := sc.Server.DatabaseRef(snap.data.DBName)
		markFailed := func(i int) { rows[i][2], rows[i][3] = "N/A", "N/A" }
		rowErrs := make([]error, len(children))
		db.backfillRows(app, fetchCtx, seq, len(children), "loading dependency dates",
			func(ctx context.Context, i int) func() {
				n := objs[i]
				if n.Type != NodeUsedByObject {
					return func() {}
				}
				object, err := database.ObjectByName(ctx, n.Schema, n.Name)
				rowErrs[i] = err
				return func() {
					if err != nil {
						markFailed(i)
						return
					}
					rows[i][2], rows[i][3] = formatSQLDate(object.Created), formatSQLDate(object.Modified)
				}
			}, markFailed)
		var cacheErr error
		for _, err := range append(rowErrs, fetchCtx.Err()) {
			if summaryRetryable(err) {
				cacheErr = err
				break
			}
		}
		db.cacheOnlyObjects(app, node, seq, cols, rows, objs, cacheErr)
	})
}

func usedByDefinitionRows(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([][]string, error) {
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
