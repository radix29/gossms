package tui

import (
	"context"

	"github.com/gdamore/tcell/v3"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/sqledit"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/theme"
)

type objectDetailConfig struct {
	summary           func(context.Context, *dbconn.ServerConn, *explorerNode) ([][]string, error)
	folders           detailLoader
	selectorWidth     int
	topRatio          float64
	sqlText           bool
	definitionOnly    bool
	hideEmptyUsedBy   bool
	shareTableColumns bool
	tabs              []string
}

var objectDetailConfigs = map[NodeType]objectDetailConfig{
	NodeTable:           {summary: tableSummaryRows, shareTableColumns: true},
	NodeSchema:          {summary: schemaSummaryRows, folders: schemaFoldersDetail, selectorWidth: 26},
	NodeView:            {summary: viewDefinitionRows, folders: moduleDetailsFolders, sqlText: true, topRatio: 0.5, tabs: []string{"Columns", "Used by"}},
	NodeStoredProcedure: {summary: moduleDefinitionRows, folders: moduleDetailsFolders, sqlText: true, hideEmptyUsedBy: true, topRatio: 0.5, tabs: []string{"Used by"}},
	NodeFunction:        {summary: moduleDefinitionRows, folders: moduleDetailsFolders, sqlText: true, hideEmptyUsedBy: true, topRatio: 0.5, tabs: []string{"Used by"}},
	NodeUsedByObject:    {summary: usedByDefinitionRows, sqlText: true, definitionOnly: true},
	NodeTrigger:         {summary: moduleDefinitionRows, sqlText: true, definitionOnly: true},
	NodeDatabaseTrigger: {summary: moduleDefinitionRows, sqlText: true, definitionOnly: true},
	NodeServerTrigger:   {summary: moduleDefinitionRows, sqlText: true, definitionOnly: true},
}

func objectDetailConfigFor(typ NodeType) (objectDetailConfig, bool) {
	config, ok := objectDetailConfigs[typ]
	if !ok || config.summary == nil {
		return objectDetailConfig{}, false
	}
	if config.folders == nil {
		config.folders = fetchChildObjectsDetail
	}
	if config.selectorWidth <= 0 {
		config.selectorWidth = 14
	}
	if config.topRatio <= 0 || config.topRatio >= 1 {
		config.topRatio = 0.4
	}
	return config, true
}

func objectDetailEnabled(typ NodeType) bool {
	if config, ok := principalDetailConfigFor(typ); ok {
		return typ == config.types[0]
	}
	_, ok := objectDetailConfigFor(typ)
	return ok
}

// The owner publishes once before closing done. Child waiters can cancel without
// cancelling the owner's read or holding up navigation to another folder.
type tableColumnsLoad struct {
	node    *explorerNode
	done    chan struct{}
	result  *tableColumnsResult
	claimed bool // UI-owned: the first child consumes even a completed failure.
}

func (l *tableColumnsLoad) reusable() bool {
	if !l.claimed {
		l.claimed = true
		return true
	}
	select {
	case <-l.done:
		return !summaryRetryable(l.result.err)
	default:
		return true
	}
}

func (db *DetailBrowser) loadObjectDetails(fetchCtx context.Context, app *App, sc *dbconn.ServerConn, node *explorerNode, seq int, config objectDetailConfig) {
	snap := node.snapshot()
	var known *tableColumnsResult
	var shared *tableColumnsLoad
	shareColumns := config.shareTableColumns && sc.Server.Info().IsDatabaseScoped() && !sc.IsFabricDW()
	if shareColumns {
		for _, folder := range db.objectPane.folders {
			if cached := db.childCache[folder]; folder.data.Type == NodeColumns && cached != nil {
				known = cached.tableColumns
			}
		}
		shared = &tableColumnsLoad{
			node: node, done: make(chan struct{}),
			result: &tableColumnsResult{err: context.Canceled},
		}
		child := db.objectPane.child
		rejoin := child.currentNode != nil && child.currentNode.Parent == node &&
			child.currentNode.data.Type == NodeColumns &&
			(!child.run.Idle() || child.cache[child.currentNode] == nil)
		child.sharedColumns = shared
		if rejoin {
			// A summary-only restart replaces the producer without invalidating
			// this child. Supersede its old waiter as well, not just its promise.
			child.refetchInvalidated(app, child.currentNode)
		}
	}
	app.safegoRepair("loading object details", db.panicRepair(node, seq), func() {
		published := false
		defer func() {
			if shared != nil && !published {
				close(shared.done)
			}
		}()
		ctx, cancel := context.WithTimeout(fetchCtx, childFetchTimeout)
		defer cancel()
		if config.definitionOnly {
			properties, err := config.summary(ctx, sc, snap)
			db.postFinalResult(app, node, seq, &detailResult{
				properties: properties, uncacheable: ctx.Err() != nil || summaryRetryable(err),
			})
			return
		}
		var objs []nodeData
		cols, rows, err := config.folders(ctx, sc, snap, &objs)
		if err != nil {
			db.postFinal(app, node, seq, nil, nil, err)
			return
		}
		db.postPartialObjects(app, seq, cols, rows, objs)
		if shareColumns && known == nil {
			known = &tableColumnsResult{}
			table, err := findTable(ctx, sc, snap.data.DBName, snap.data.Schema, snap.data.Name)
			known.err = err
			if err == nil {
				known.columns, known.err = table.Columns(ctx)
			}
		}
		if shareColumns {
			shared.result = known
			close(shared.done)
			published = true
			columnsReady := known.err == nil && ctx.Err() == nil
			config.summary = func(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([][]string, error) {
				return tableSummaryWithColumns(ctx, sc, node, known)
			}
			app.postAndWake(func() {
				if db.run.Current(seq) && db.objectPane != nil && columnsReady {
					db.objectPane.seedTableColumns(sc, objs, known)
				}
			})
		}
		properties, summaryErr := config.summary(ctx, sc, snap)
		expired := ctx.Err() != nil
		result := &detailResult{cols: cols, rows: rows, objs: objs, properties: properties}
		app.postAndWake(func() {
			if expired || summaryRetryable(summaryErr) {
				db.run.end(seq)
				db.run.evict(node, seq)
			} else {
				db.cacheIfCurrent(node, seq, result)
			}
			if db.run.Current(seq) && db.objectPane != nil {
				db.objectPane.setProperties(properties)
			}
		})
	})
}

// loadTableColumns is an embedded Columns folder on Azure SQL Database: it
// waits for the owner's shared read when there is one, else reads alone.
func (db *DetailBrowser) loadTableColumns(fetchCtx context.Context, app *App, sc *dbconn.ServerConn, node *explorerNode, seq int, shared *tableColumnsLoad) {
	snap := node.snapshot()
	app.safegoRepair("loading table columns", db.panicRepair(node, seq), func() {
		ctx, cancel := context.WithTimeout(fetchCtx, childFetchTimeout)
		defer cancel()
		result := &detailResult{}
		if shared == nil {
			known := &tableColumnsResult{}
			table, err := tableFor(loaderCtx{ctx: ctx, sc: sc}, snap)
			known.err = err
			if err == nil {
				known.columns, known.err = table.Columns(ctx)
			}
			result.tableColumns = known
		} else {
			select {
			case <-ctx.Done():
				result.err = ctx.Err()
			case <-shared.done:
				result.tableColumns = shared.result
			}
		}
		if known := result.tableColumns; known != nil {
			result.err = known.err
			if known.err == nil {
				result.cols, result.rows = columnDetailRows(snap.data, known.columns, &result.objs)
			}
		}
		result.uncacheable = ctx.Err() != nil || summaryRetryable(result.err)
		db.postFinalResult(app, node, seq, result)
	})
}

// seedTableColumns caches the Columns folder from the owner's read, so the
// summary's count and the folder's rows come from the same result.
func (p *objectDetailPane) seedTableColumns(sc *dbconn.ServerConn, folders []nodeData, known *tableColumnsResult) {
	for _, data := range folders {
		if data.Type != NodeColumns {
			continue
		}
		key := data.key()
		folder := p.folders[key]
		if folder == nil {
			folder = &explorerNode{label: "Columns", Parent: p.node, data: data}
			p.folders[key] = folder
		}
		p.child.updateEmbeddedFilter(p.app, sc, folder)
		result := &detailResult{tableColumns: known}
		result.cols, result.rows = columnDetailRows(folder.data, known.columns, &result.objs)
		p.child.cache[folder] = result
	}
}

type objectDetailPane struct {
	app               *App
	owner, child      *DetailBrowser
	node              *explorerNode
	key               nodeKey
	folders           map[nodeKey]*explorerNode
	split             *layout.Splitter
	preferredRatio    float64
	layoutRatio       float64
	properties        [][]string
	propsRect         core.Rect
	summary           *propsheet.Form
	summaryFocused    bool
	childFocused      bool
	definitionFocused bool
	selectorHidden    bool
	usedByHidden      bool
	definition        *editor.Editor
	definitionSource  string
	gesture           core.Gesture[objectDetailZone]
	config            objectDetailConfig
	tabs              *controls.TabGroup
}

func (db *DetailBrowser) prepareObjectPane(app *App, node *explorerNode) {
	if db.embedded {
		return
	}
	var config objectDetailConfig
	enabled := false
	if node != nil {
		config, enabled = objectDetailConfigFor(node.data.Type)
		if enabled && hasFunctionParametersDetails(resolveConn(node), node) {
			config.tabs = []string{"Parameters", "Used by"}
			config.hideEmptyUsedBy = false
		}
	}
	if db.objectPane != nil && enabled &&
		db.objectPane.key == node.data.key() && db.objectPane.node == node {
		return
	}
	_, held := db.dragZone.Owner()
	if db.objectPane != nil {
		_, tableHeld := db.objectPane.gesture.Owner()
		held = held || tableHeld
	}
	// A disappearing target cannot hand its still-held press to the new layout.
	db.discardMouseGesture = db.discardMouseGesture || held
	if db.objectPane != nil {
		db.objectPane.cancelDrill()
		if db.objectPane.definition != nil {
			db.objectPane.app.clearClipboardMenu(db.objectPane.definition)
		}
		db.objectPane.child.Close()
		db.objectPane = nil
	}
	if !enabled {
		db.grid.Focus(db.active)
		db.layout()
		return
	}
	child := app.newDetailBrowser()
	child.embedded = true
	child.cache = db.childCache
	// A nil callback disables parent chrome for this grid, regardless of palette.
	child.grid.OnParentClick = nil
	child.sorts = db.sorts
	folders := db.embeddedFolders[node]
	if folders == nil {
		folders = make(map[nodeKey]*explorerNode)
		db.embeddedFolders[node] = folders
	}
	db.objectPane = &objectDetailPane{
		app: app, owner: db, child: child, node: node, key: node.data.key(),
		config:         config,
		selectorHidden: config.sqlText && len(config.tabs) > 0,
		usedByHidden:   config.hideEmptyUsedBy,
		folders:        folders,
		split:          layout.NewStackSplitter("─── Details ─── " + layout.ResizeHint),
		properties:     basicDetailRows(node),
	}
	p := db.objectPane
	if p.sourceTabs() {
		pages := make([]controls.TabPage, len(config.tabs))
		for i, label := range config.tabs {
			pages[i].Label = label
		}
		p.tabs = controls.NewTabGroupWithPages(pages, func(int) { p.selectFolder() })
		p.tabs.SharedContent = child
		p.tabs.Layout = controls.TabGroupLayout{MinWidth: 4, MinContentRows: 4}
		p.tabs.Navigation = controls.TabNavigation{Paging: true, ConsumeBoundary: true}
		// The source editor and lower content retain their existing two-stop ring.
		p.tabs.OnFocus = func() { p.tabs.FocusContent(true) }
		child.hostedTabs = p.tabs
	}
	if db.objectPane.sourceTabs() {
		db.objectPane.split.SetLabel("─── Properties ─── " + layout.ResizeHint)
	}
	if config.hideEmptyUsedBy {
		child.onRowsChanged = db.objectPane.usedByRowsChanged
	}
	if config.sqlText {
		p := db.objectPane
		p.properties = nil
		p.definition = editor.NewEditor(sqledit.Highlighter(theme.Active()))
		sqledit.Configure(p.definition)
		p.definition.SetReadOnly(true)
		// Against the panel frame's side, above the child pane's splitter bar
		// (or, definition only, the frame's bottom): docs/ui-rules.md § Panels.
		p.definition.SetFrameEdges(true, true)
		p.definition.SetWrapMode(app.wordWrap)
		p.definition.SetText("-- Loading definition...")
		p.definition.OnRightClick = func(x, y int) { app.showClipboardMenu(p.definition, x, y) }
	} else {
		p.setProperties(p.properties)
	}
	db.objectPane.split.SetRatio(config.topRatio)
	db.layout()
}

func (p *objectDetailPane) definitionOnly() bool {
	return p.config.definitionOnly || p.usedByHidden
}

func (p *objectDetailPane) layout(body core.Rect) {
	if p.definitionOnly() {
		p.owner.grid.SetBounds(body.X, body.Y, 0, 0)
		if p.tabs != nil {
			p.tabs.SetBounds(body.X, body.Y, 0, 0)
		} else {
			p.child.SetBounds(body.X, body.Y, 0, 0)
		}
		p.propsRect = body
		p.definition.SetBounds(body.X, body.Y, body.W, body.H)
		p.focus()
		return
	}
	if p.tabs != nil {
		p.layoutDetailTabs(body)
		return
	}
	p.split.SetBounds(body.X, body.Y, body.W, body.H)
	top, bottom := p.split.FirstRect(), p.split.SecondRect()
	leftW := min(p.config.selectorWidth, max(top.W/3, 0))
	if p.key.Type == NodeSchema {
		leftW = min(p.config.selectorWidth, max(top.W/2, 0))
	}
	// The selector's right edge is the │ draw puts before the properties
	// (propsRect.X-1), which stands in for a frame there: no column bar or │
	// scrollbar track beside it. Its last column's bar is dropped too
	// (DetailBrowser.Draw), since a narrow column puts it short of the edge.
	p.owner.grid.SetFrameEdges(true, true)
	p.owner.grid.SetFrameBottom(true) // the child pane's splitter bar is below
	p.owner.grid.SetBounds(top.X, top.Y, leftW, top.H)
	p.propsRect = core.Rect{X: top.X + leftW + 1, Y: top.Y, W: max(top.W-leftW-1, 0), H: top.H}
	if p.selectorHidden {
		p.owner.grid.SetBounds(top.X, top.Y, 0, top.H)
		p.propsRect = top
	}
	if p.definition != nil {
		p.definition.SetBounds(p.propsRect.X, p.propsRect.Y, p.propsRect.W, p.propsRect.H)
	} else if p.summary != nil {
		p.summary.SetBounds(p.propsRect.X, p.propsRect.Y, p.propsRect.W, p.propsRect.H)
	}
	p.child.SetBounds(bottom.X, bottom.Y, bottom.W, bottom.H)
	p.focus()
}

// focusTabEntry lands focus on the pane's first visible stop (Tab from
// Object Explorer) or its last (Shift+Tab).
func (db *DetailBrowser) focusTabEntry(reverse bool) {
	if db.principalPane != nil {
		db.principalPane.group.FocusEntry(reverse)
		return
	}
	p := db.objectPane
	if p == nil {
		return
	}
	stops := p.tabStops()
	if p.definitionOnly() || len(stops) == 0 {
		p.childFocused, p.definitionFocused = false, p.definitionOnly()
		p.focus()
		return
	}
	stop := stops[0]
	if reverse {
		stop = stops[len(stops)-1]
	}
	p.definitionFocused, p.childFocused, p.summaryFocused = stop == objectDefinition, stop == objectChild, stop == objectSummary
	if p.summaryFocused {
		if reverse {
			p.summary.FocusLast()
		} else {
			p.summary.FocusFirst()
		}
	}
	p.focus()
}

// tabStops lists the zones Tab visits, in order, skipping any the current
// size leaves undrawn.
func (p *objectDetailPane) tabStops() []objectDetailZone {
	stops := make([]objectDetailZone, 0, 3)
	if p.selectorVisible() {
		stops = append(stops, objectSelector)
	}
	if p.definitionVisible() {
		stops = append(stops, objectDefinition)
	}
	if p.summaryVisible() {
		stops = append(stops, objectSummary)
	}
	if p.childVisible() {
		stops = append(stops, objectChild)
	}
	return stops
}

func (p *objectDetailPane) focus() {
	if p.selectorParentOnly() && !p.owner.grid.OverlayActive() {
		p.owner.focusParentKeepingCursor()
	}
	switch {
	case p.childFocused && p.childVisible():
		p.definitionFocused, p.summaryFocused = false, false
	case p.definitionFocused && p.definitionVisible():
		p.childFocused, p.summaryFocused = false, false
	case p.summaryFocused && p.summaryVisible():
		p.childFocused, p.definitionFocused = false, false
	default:
		p.childFocused, p.definitionFocused, p.summaryFocused = false, false, false
		if !p.selectorVisible() {
			p.definitionFocused = p.definitionVisible()
			p.summaryFocused = !p.definitionFocused && p.summaryVisible()
			p.childFocused = !p.definitionFocused && !p.summaryFocused && p.childVisible()
		}
	}
	p.owner.grid.Focus(p.owner.active && p.selectorVisible() && !p.childFocused && !p.definitionFocused && !p.summaryFocused)
	if p.tabs != nil {
		p.tabs.FocusContent(true)
		p.tabs.Focus(p.owner.active && p.childFocused)
	} else {
		p.child.SetActive(p.owner.active && p.childFocused)
	}
	if p.definition != nil {
		p.definition.Focus(p.owner.active && p.definitionFocused)
	}
	if p.summary != nil {
		p.summary.Focus(p.owner.active && p.summaryFocused)
	}
	p.split.Focus(p.owner.active)
}

func (p *objectDetailPane) selectorVisible() bool {
	if p.sourceTabs() {
		return false
	}
	r := p.owner.grid.Bounds()
	return !p.definitionOnly() && !p.selectorHidden && r.W > 0 && (r.H > 3 || p.selectorParentOnly())
}

func (p *objectDetailPane) selectorParentOnly() bool {
	r := p.owner.grid.Bounds()
	return r.H == 3 && p.owner.grid.ParentRowAt(r.X, r.Y+1)
}

func (p *objectDetailPane) definitionVisible() bool {
	return p.definition != nil && p.propsRect.W > 0 && p.propsRect.H > 0
}

func (p *objectDetailPane) summaryVisible() bool {
	return p.summary != nil && len(p.summary.Rows()) > 0 && p.propsRect.W > 0 && p.propsRect.H > 0
}

func (p *objectDetailPane) childVisible() bool {
	r := p.child.grid.Bounds()
	return !p.definitionOnly() && r.W > 0 && r.H > 3
}

// cancelDrill drops a pending drill started from this pane, whose destination
// the pane's replacement or invalidation has made stale.
func (p *objectDetailPane) cancelDrill() {
	if h := p.app.explorer.drill; h != nil && (h.source == p.child || h.source == p.owner) {
		p.app.explorer.drill = nil
	}
}

func (p *objectDetailPane) setProperties(rows [][]string) {
	p.properties = rows
	if p.definition == nil {
		if p.summary != nil {
			p.summary.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
		}
		if zone, held := p.gesture.Owner(); held && zone == objectSummary {
			p.gesture.Cancel()
		}
		var fields []propsheet.Row
		for _, row := range rows {
			if len(row) >= 2 {
				fields = append(fields, propsheet.Static(row[0], row[1]))
			}
		}
		p.summary = propsheet.NewForm(fields...)
		p.summary.SetAutoLabelWidth(true)
		p.summary.SetBounds(p.propsRect.X, p.propsRect.Y, p.propsRect.W, p.propsRect.H)
		p.focus()
	}
	if p.tabs != nil {
		p.layout(p.owner.bodyRect())
	}
	if p.definition != nil && len(rows) > 0 && len(rows[0]) > 1 && p.definitionSource != rows[0][1] {
		p.definition.SetText(rows[0][1])
		p.definitionSource = rows[0][1]
	}
	p.owner.Retitle(p.app, p.node)
}

func (p *objectDetailPane) selectFolder() {
	if p.config.definitionOnly {
		return
	}
	db := p.owner
	if db.currentNode == nil || db.currentNode.Retired() ||
		db.rowObjsNode != db.currentNode {
		return
	}
	row := -1
	var data nodeData
	var ok bool
	if p.tabs != nil {
		row = p.tabs.ActiveIndex()
		if row >= 0 && row < len(db.rowObjs) {
			data, ok = db.rowObjs[row], true
		}
	} else {
		row = db.grid.SelectedRow()
		data, ok = db.rowObject(row)
	}
	if !ok {
		return
	}
	key := data.key()
	if p.child.currentNode != nil && p.child.currentNode.data.key() == key {
		return
	}
	if p.child.currentNode != nil {
		p.app.explorer.drill = nil
	}
	node := p.folders[key]
	if node == nil {
		var label []string
		if p.tabs != nil {
			label = db.base.rows[row]
		} else {
			label = db.grid.Row(row)
		}
		node = &explorerNode{label: label[0], Parent: db.currentNode, data: data}
		p.folders[key] = node
	}
	if !p.sourceTabs() {
		p.split.SetLabel("─── " + node.label + " ─── " + layout.ResizeHint)
	}
	p.child.ShowNodeDetails(p.app, node)
	if p.tabs != nil {
		p.layout(p.owner.bodyRect())
	}
}

func (p *objectDetailPane) matches(match func(*explorerNode) bool) bool {
	for _, n := range p.folders {
		if match(n) {
			return true
		}
	}
	for _, data := range p.owner.rowObjs {
		if match(&explorerNode{Parent: p.owner.currentNode, data: data}) {
			return true
		}
	}
	return false
}

func (p *objectDetailPane) draw(s tcell.Screen) {
	body := p.owner.bodyRect()
	if body.W <= 0 || body.H <= 0 {
		return
	}
	if !p.definitionOnly() {
		p.split.Draw(s)
	}
	if p.definition != nil {
		if p.propsRect.W > 0 && p.propsRect.H > 0 {
			clip := core.NewClipScreen(s)
			clip.SetClip(p.propsRect)
			p.definition.Draw(clip)
			if !p.selectorHidden && !p.definitionOnly() {
				for y := 0; y < p.propsRect.H; y++ {
					p.drawDivider(s, p.propsRect.X-1, p.propsRect.Y+y)
				}
			}
		}
		if !p.definitionOnly() {
			if p.tabs != nil {
				p.tabs.DrawContent(s)
			} else {
				p.child.DrawContent(s)
			}
		}
		return
	}
	r := p.propsRect
	if r.W > 0 && r.H > 0 {
		clip := core.NewClipScreen(s)
		clip.SetClip(r)
		p.summary.Draw(clip)
		if !p.selectorHidden {
			for y := 0; y < r.H; y++ {
				p.drawDivider(s, r.X-1, r.Y+y)
			}
		}
	}
	p.child.DrawContent(s)
}

// drawDivider draws one cell of the │ between the selector and the
// properties: ┤ where a line the selector drew runs into it (its header
// separator), so the line meets the divider as it meets the panel frame. A
// hidden selector leaves nothing to join; the cell is then the frame's edge.
func (p *objectDetailPane) drawDivider(s tcell.Screen, x, y int) {
	divider := "│"
	if !p.selectorHidden {
		switch left, _, _ := s.Get(x-1, y); left {
		case "─", "┼", "├", "┬", "┴", "┌", "└":
			divider = "┤"
		}
	}
	core.DrawTextClipped(s, x, y, 1, theme.StyleGridRow(), divider)
}

func (p *objectDetailPane) handleKey(ev *tcell.EventKey) bool {
	p.owner.grid.ResetParentClickPair()
	p.child.grid.ResetParentClickPair()
	if p.child.OverlayActive() {
		if p.tabs != nil {
			return p.tabs.HandleKey(ev)
		}
		return p.child.HandleKey(ev)
	}
	if p.owner.grid.OverlayActive() {
		handled := p.owner.grid.HandleKey(ev)
		if p.owner.objectPane == p {
			p.focus()
		}
		return handled
	}
	p.focus()
	if ev.Key() == tcell.KeyF5 && p.owner.OnRefresh != nil {
		p.owner.OnRefresh()
		return true
	}
	if p.tabs != nil && p.detailTabsRect().H > 0 &&
		p.tabs.Navigation.HandleKey(ev, p.tabs.ActiveIndex(), len(p.tabs.Labels), false, p.tabs.SetActiveIndex) {
		return true
	}
	if ev.Key() == tcell.KeyTab || ev.Key() == tcell.KeyBacktab {
		if p.summaryFocused && p.summary.HandleKey(ev) {
			return true
		}
		if p.definitionOnly() {
			return false
		}
		stops := p.tabStops()
		if len(stops) == 0 {
			return false
		}
		focus := 0
		for i, stop := range stops {
			if stop == objectChild && p.childFocused ||
				stop == objectDefinition && p.definitionFocused ||
				stop == objectSummary && p.summaryFocused {
				focus = i
			}
		}
		// Tab past the last stop, or Shift+Tab before the first, hands focus
		// back to Object Explorer (when it is shown); App re-enters through
		// focusTabEntry.
		reverse := ev.Key() == tcell.KeyBacktab || ev.Modifiers()&tcell.ModShift != 0
		exit := !p.app.explorerHidden() &&
			(reverse && focus == 0 || !reverse && focus == len(stops)-1)
		if reverse {
			focus = (focus + len(stops) - 1) % len(stops)
		} else {
			focus = (focus + 1) % len(stops)
		}
		p.definitionFocused, p.childFocused, p.summaryFocused = stops[focus] == objectDefinition, stops[focus] == objectChild, stops[focus] == objectSummary
		if p.summaryFocused {
			if reverse {
				p.summary.FocusLast()
			} else {
				p.summary.FocusFirst()
			}
		}
		p.focus()
		return !exit
	}
	ratio := p.split.Ratio()
	if !p.definitionFocused && p.split.HandleKey(ev) {
		if p.tabs != nil && p.childFocused {
			if p.tabs.Layout.Split(p.split.SecondRect()).Content.H <= 3 {
				p.split.SetRatio(ratio)
			}
		}
		p.layout(p.owner.bodyRect())
		return true
	}
	if p.childFocused {
		if !p.childVisible() {
			return false
		}
		if p.tabs != nil {
			return p.tabs.HandleKey(ev)
		}
		return p.child.HandleKey(ev)
	}
	if p.definitionFocused {
		return p.definition.HandleKey(ev)
	}
	if p.summaryFocused {
		return p.summary.HandleKey(ev)
	}
	if !p.selectorVisible() {
		return false
	}
	if p.selectorParentOnly() && (ev.Key() != tcell.KeyEnter || ev.Modifiers() != 0) {
		return false
	}
	return p.owner.handleGridKey(ev)
}

type objectDetailZone int

const (
	objectSelector objectDetailZone = iota
	objectChild
	objectSplitter
	objectActed
	objectDefinition
	objectSummary
)

func (p *objectDetailPane) routeMouse(ev *tcell.EventMouse, zone objectDetailZone) bool {
	switch zone {
	case objectSelector:
		return p.owner.grid.HandleMouse(ev)
	case objectChild:
		if p.tabs != nil {
			return p.tabs.HandleMouseWithFresh(ev, false)
		}
		return p.child.HandleMouse(ev)
	case objectSplitter:
		p.split.HandleMouse(ev)
		p.layout(p.owner.bodyRect())
	case objectDefinition:
		return p.definition.HandleMouse(ev)
	case objectSummary:
		return p.summary.HandleMouse(ev)
	}
	return true
}

func (p *objectDetailPane) handleMouse(ev *tcell.EventMouse) bool {
	if ev.Buttons() == tcell.ButtonNone {
		p.gesture.Release()
		p.owner.grid.HandleMouse(ev)
		if p.tabs != nil {
			p.tabs.HandleMouseWithFresh(ev, false)
		} else {
			p.child.HandleMouse(ev)
		}
		p.split.HandleMouse(ev)
		if p.definition != nil {
			p.definition.HandleMouse(ev)
		}
		if p.summary != nil {
			if p.owner.OverlayActive() {
				p.summary.HandleMouse(core.ReleaseNowhere(ev))
			} else {
				p.summary.HandleMouse(ev)
			}
		}
		return true
	}
	if p.child.OverlayActive() {
		if p.tabs != nil {
			return p.tabs.HandleMouseWithFresh(ev, true)
		}
		return p.child.HandleMouse(ev)
	}
	if p.owner.grid.OverlayActive() {
		handled := p.owner.grid.HandleMouse(ev)
		if p.owner.objectPane == p {
			p.focus()
		}
		return handled
	}
	if zone, held := p.gesture.Owner(); held {
		if p.gesture.Cancelled() {
			return true
		}
		return p.routeMouse(ev, zone)
	}
	if p.summary != nil {
		p.summary.HandleMouse(core.ReleaseNowhere(ev))
	}
	x, y := ev.Position()
	if ev.Buttons() == tcell.Button1 {
		if !p.owner.grid.Bounds().Contains(x, y) {
			p.owner.grid.ResetParentClickPair()
		}
		if !p.child.grid.Bounds().Contains(x, y) {
			p.child.grid.ResetParentClickPair()
		}
	}
	if ev.Buttons() == tcell.Button1 && p.owner.refreshRect.Contains(x, y) {
		p.gesture.Arm(ev, objectActed)
		if p.owner.OnRefresh != nil {
			p.owner.OnRefresh()
		}
		return true
	}
	if p.propsRect.Contains(x, y) {
		if p.definition != nil {
			if ev.Buttons() == tcell.Button1 || ev.Buttons() == tcell.Button2 {
				p.definitionFocused, p.childFocused = true, false
				p.focus()
			}
			if ev.Buttons() == tcell.Button1 {
				p.gesture.Arm(ev, objectDefinition)
			}
			return p.definition.HandleMouse(ev)
		}
		if ev.Buttons() == tcell.Button1 || ev.Buttons() == tcell.Button2 {
			p.summaryFocused, p.childFocused, p.definitionFocused = true, false, false
			p.focus()
		}
		p.gesture.Arm(ev, objectSummary)
		p.summary.HandleMouse(ev)
		return true
	}
	zone := objectSelector
	switch {
	case p.split.SecondRect().Contains(x, y):
		zone = objectChild
	case p.split.FirstRect().Contains(x, y):
		zone = objectSelector
	default:
		if !p.split.HandleMouse(ev) {
			if ev.Buttons() == tcell.Button1 && p.owner.rect.Contains(x, y) {
				p.gesture.Arm(ev, objectActed)
				return true
			}
			return false
		}
		p.gesture.Arm(ev, objectSplitter)
		p.layout(p.owner.bodyRect())
		return true
	}
	if ev.Buttons() == tcell.Button1 || ev.Buttons() == tcell.Button2 {
		if p.tabs == nil || !p.tabs.Rects().Tabs.Contains(x, y) {
			p.definitionFocused = false
			p.summaryFocused = false
			p.childFocused = zone == objectChild
			p.focus()
		}
	}
	if ev.Buttons() == tcell.Button1 {
		p.gesture.Arm(ev, zone)
	}
	if zone == objectChild && p.tabs != nil {
		return p.tabs.HandleMouseWithFresh(ev, true)
	}
	return p.routeMouse(ev, zone)
}
