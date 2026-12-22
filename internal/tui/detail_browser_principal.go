package tui

import (
	"context"
	"slices"

	"github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
)

type principalDetailLoader func(context.Context, *dbconn.ServerConn, *explorerNode) *detailResult

type principalDetailConfig struct {
	types []NodeType
	tabs  []string
	info  func(*explorerNode, int) string
	load  principalDetailLoader
}

var principalDetailConfigs = []principalDetailConfig{
	{[]NodeType{NodeUser, NodeUserMembership, NodeUserPermissions, NodeUserOwnership},
		userDetailTabs, userDetailsInfo, userDetailsResult},
	{[]NodeType{NodeLogin, NodeLoginServerRoles, NodeLoginUserMapping, NodeLoginPermissions, NodeLoginStatus},
		loginDetailTabs, loginDetailsInfo, loginDetailsResult},
	{[]NodeType{NodeDatabaseRole, NodeRoleMembers, NodeRoleMembership, NodeRolePermissions, NodeRoleOwnership},
		roleDetailTabs, roleDetailsInfo, roleDetailsResult},
	{[]NodeType{NodeServerRole, NodeServerRoleMembers, NodeServerRoleMembership, NodeServerRolePermissions, NodeServerRoleOwnership},
		serverRoleDetailTabs, serverRoleDetailsInfo, serverRoleDetailsResult},
}

func principalDetailConfigFor(typ NodeType) (principalDetailConfig, bool) {
	for _, config := range principalDetailConfigs {
		if slices.Contains(config.types, typ) {
			return config, true
		}
	}
	return principalDetailConfig{}, false
}

func (r *detailResult) addUnavailable(label string, err error) {
	if err == nil {
		return
	}
	r.uncacheable = true
	row := make([]string, len(r.cols))
	row[0], row[1] = "Unavailable", label+": "+displayError(err).Error()
	r.rows = append(r.rows, row)
}

func databasePrincipalPermissions(ctx context.Context, d *gosmo.Database, name string) *detailResult {
	r := &detailResult{cols: []string{"Scope", "Securable", "Column", "Permission", "State"}}
	entries, err := d.PermissionsForPrincipal(ctx, name)
	if err == nil {
		for _, entry := range entries {
			label := securable{Type: entry.SecurableType, Schema: entry.Schema, Name: entry.Name}.label()
			r.rows = append(r.rows, []string{string(entry.SecurableType), label, "", entry.Permission, string(entry.State)})
		}
	}
	columns, columnErr := d.ColumnPermissionsForPrincipal(ctx, name)
	if columnErr == nil {
		for _, entry := range columns {
			r.rows = append(r.rows, []string{"COLUMN", gosmo.QualifiedName(entry.Schema, entry.Object),
				entry.Column, string(entry.Permission), string(entry.State)})
		}
	}
	r.addUnavailable("Object/schema/database permissions", err)
	r.addUnavailable("Column permissions", columnErr)
	return r
}

func databasePrincipalOwnership(ctx context.Context, d *gosmo.Database, name string) *detailResult {
	r := &detailResult{cols: []string{"Type", "Name", "Owner"}}
	schemas, err := d.Schemas(ctx)
	if err == nil {
		for _, schema := range schemas {
			if schema.Owner == name {
				r.rows = append(r.rows, []string{"Schema", schema.Name, schema.Owner})
			}
		}
	}
	roles, roleErr := d.Roles(ctx)
	if roleErr == nil {
		for _, role := range roles {
			if role.Owner == name {
				r.rows = append(r.rows, []string{"Database role", role.Name, role.Owner})
			}
		}
	}
	r.addUnavailable("Schemas", err)
	r.addUnavailable("Database roles", roleErr)
	return r
}

func fetchPrincipalDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, load principalDetailLoader) *detailResult {
	ctx, cancel := context.WithTimeout(ctx, childFetchTimeout)
	defer cancel()
	result := load(ctx, sc, node)
	result.uncacheable = result.uncacheable || ctx.Err() != nil || summaryRetryable(result.err)
	return result
}

func (db *DetailBrowser) loadPrincipalDetails(fetchCtx context.Context, app *App, sc *dbconn.ServerConn, node *explorerNode, seq int, load principalDetailLoader) {
	snap := node.snapshot()
	app.safegoRepair("loading principal details", db.panicRepair(node, seq), func() {
		db.postFinalResult(app, node, seq, fetchPrincipalDetail(fetchCtx, sc, snap, load))
	})
}

// principalDetailPane is a data binding, not a second browser or UI router.
type principalDetailPane struct {
	app      *App
	node     *explorerNode
	load     principalDetailLoader
	group    *controls.GridTabs
	pages    []*principalDetailPage
	cache    map[*explorerNode]*detailResult
	attached func() bool
}

type principalDetailPage struct {
	currentNode *explorerNode
	run         detailRuns
	ready       bool
	detached    bool
	form        *propsheet.Form
	note        *propsheet.NoteRow
}

func newPrincipalDetailPane(app *App, node *explorerNode, config principalDetailConfig, folders map[nodeKey]*explorerNode,
	cache map[*explorerNode]*detailResult, sorts map[nodeSortKey]controls.GridSort) *principalDetailPane {
	p := &principalDetailPane{app: app, node: node, load: config.load, cache: cache}
	pages := make([]controls.GridTab, 0, len(config.tabs))
	for index, typ := range config.types {
		data := node.data
		data.Type = typ
		folder := folders[data.key()]
		if folder == nil {
			folder = &explorerNode{label: config.tabs[index], Parent: node, data: data}
			folders[data.key()] = folder
		}
		page := &principalDetailPage{
			currentNode: folder, run: detailRuns{pending: make(map[*explorerNode]int)},
		}
		order := sorts[sortKeyOf(folder)]
		tab := controls.GridTab{
			Label: config.tabs[index], Text: config.info(node, index),
			Sort: order,
		}
		if index == 0 || typ == NodeLoginStatus {
			page.note = propsheet.DynamicNote("")
			page.form = propsheet.NewForm(page.note)
			page.form.SetAutoLabelWidth(true)
			page.form.SetReadOnly(true)
			page.form.SetFrameRight(true)
			page.form.SetPane(true)
			tab.Content = page.form
		}
		p.pages = append(p.pages, page)
		pages = append(pages, tab)
	}
	p.group = controls.NewGridTabs(pages, controls.GridTabsOptions{
		Header:    &controls.HeaderBar{Title: true, ActionLabel: refreshButtonLabel},
		AutoAlign: listAutoAlign, OnCopyRequest: app.copyWithStatus, OnShowValue: app.showSQLCellValue,
		OnSelect: p.activate,
		OnSortChanged: func(index int, order controls.GridSort) {
			sorts[sortKeyOf(p.pages[index].currentNode)] = order
		},
	})
	return p
}

func (p *principalDetailPane) activate(index int) {
	for i, page := range p.pages {
		if i != index && !page.run.Idle() {
			page.run.supersede()
			p.setPageStatus(i, "Unavailable - load cancelled")
		}
	}
	page := p.pages[index]
	if page.ready || !page.run.Idle() || page.detached || !p.attached() {
		return
	}
	if cached := p.cache[page.currentNode]; cached != nil && !cached.rawOnly {
		p.install(index, cached)
		return
	}
	sc := resolveConn(p.node)
	if p.node.Retired() || p.node.Parent != nil && p.node.Parent.Retired() || !p.app.isConnected(sc) {
		if page.form != nil {
			p.setPageStatus(index, "Not connected")
		} else {
			p.group.Grid(index).SetView(controls.GridData{
				Columns: []string{"Property", "Value"}, Rows: controls.SliceRowSource{{"Status", "Not connected"}},
				FillLastColumn: true,
			})
		}
		return
	}
	p.setPageStatus(index, "Loading...")
	ctx, seq := page.run.begin(sc.Server.Context(), page.currentNode)
	snap := page.currentNode.snapshot()
	p.app.safegoRepair("loading principal details", func() {
		p.finish(index, seq, &detailResult{err: errDetailFetchPanicked, uncacheable: true})
	}, func() {
		result := fetchPrincipalDetail(ctx, sc, snap, p.load)
		p.app.postAndWake(func() { p.finish(index, seq, result) })
	})
}

func (p *principalDetailPane) finish(index, seq int, result *detailResult) {
	page := p.pages[index]
	if !p.attached() || page.detached || !page.run.Current(seq) ||
		p.group.ActiveIndex() != index {
		return
	}
	page.run.end(seq)
	page.run.forget(page.currentNode)
	if !result.uncacheable && !summaryRetryable(result.err) {
		p.cache[page.currentNode] = result
	}
	p.install(index, result)
}

func (p *principalDetailPane) install(index int, result *detailResult) {
	page := p.pages[index]
	page.ready = !result.uncacheable && !summaryRetryable(result.err)
	if page.form != nil {
		p.group.CancelPageInput(index)
		rows := make([]propsheet.Row, 1, len(result.rows)+1)
		rows[0] = page.note
		page.note.SetText("")
		if result.err != nil {
			page.note.SetText(displayError(result.err).Error())
		} else {
			for _, row := range result.rows {
				if len(row) >= 2 {
					rows = append(rows, propsheet.Static(row[0], row[1]))
				}
			}
			if !page.ready {
				page.note.SetText("Unavailable - partial results; revisit to retry")
			} else if len(rows) == 1 {
				page.note.SetText("No properties")
			}
		}
		page.form.SetRows(rows...)
		return
	}
	if result.err != nil {
		p.group.Grid(index).SetError(displayError(result.err))
	} else {
		p.group.Grid(index).SetView(controls.GridData{
			Columns: result.cols, Rows: detailRowSource{SliceRowSource: result.rows, cols: result.cols},
			RowKey:   func(row int) any { return detailRowIDOf(page.currentNode, result.rows, nil, row) },
			Sortable: !isPropertyValueColumns(result.cols), FillLastColumn: isPropertyValueColumns(result.cols),
		})
		if !page.ready {
			p.group.Grid(index).SetStatus("Unavailable - partial results; revisit to retry")
		}
	}
}

func (p *principalDetailPane) setPageStatus(index int, status string) {
	if page := p.pages[index]; page.form != nil {
		page.note.SetText(status)
	} else {
		p.group.Grid(index).SetStatus(status)
	}
}

// invalidate retires every affected generation before any active reload.
func (p *principalDetailPane) invalidate(match func(*explorerNode) bool) bool {
	ownerChanged, changed := match(p.node), false
	for index, page := range p.pages {
		if !ownerChanged && !match(page.currentNode) {
			continue
		}
		changed = true
		page.run.supersede()
		page.ready = false
		delete(p.cache, page.currentNode)
		p.group.InvalidatePage(index, "Stale - refresh required")
		if page.form != nil {
			p.setPageStatus(index, "Stale - refresh required")
		}
	}
	return changed
}

func (p *principalDetailPane) close() {
	for _, page := range p.pages {
		page.detached = true
		page.run.supersede()
	}
	p.group.SetPages(nil)
}

func (db *DetailBrowser) preparePrincipalPane(app *App, node *explorerNode) bool {
	var config principalDetailConfig
	enabled := false
	if !db.embedded && node != nil {
		config, enabled = principalDetailConfigFor(node.data.Type)
		enabled = enabled && node.data.Type == config.types[0]
	}
	if p := db.principalPane; p != nil {
		if enabled && p.node == node {
			return true
		}
		db.discardMouseGesture = db.discardMouseGesture || p.group.MouseCaptured()
		p.close()
		db.principalPane = nil
	}
	if !enabled {
		return false
	}
	db.prepareObjectPane(app, nil)
	db.resetForNewNode()
	db.grid.SetBounds(0, 0, 0, 0)
	folders := db.embeddedFolders[node]
	if folders == nil {
		folders = make(map[nodeKey]*explorerNode)
		db.embeddedFolders[node] = folders
	}
	p := newPrincipalDetailPane(app, node, config, folders, db.childCache, db.sorts)
	p.attached = func() bool { return db.principalPane == p && db.currentNode == node && !app.wake.Closed() }
	db.principalPane = p
	return true
}

func (db *DetailBrowser) syncPrincipalPane() {
	p := db.principalPane
	g := p.group
	g.Header.Left = db.title
	g.Header.ActionDisabled = db.OnRefresh == nil
	g.Header.OnAction = db.OnRefresh
	r := db.frame.Bounds()
	g.SetBounds(r.X, r.Y, r.W, r.H)
	g.Focus(db.active)
}
