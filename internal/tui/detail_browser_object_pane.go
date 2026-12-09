package tui

import (
	"context"

	"github.com/gdamore/tcell/v3"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/sqledit"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/theme"
)

type objectDetailConfig struct {
	summary          func(context.Context, *dbconn.ServerConn, *explorerNode) [][]string
	folders          detailLoader
	selectorWidth    int
	topRatio         float64
	sqlText          bool
	definitionOnly   bool
	hideSingleFolder bool
}

var objectDetailConfigs = map[NodeType]objectDetailConfig{
	NodeTable:           {summary: tableSummaryRows},
	NodeView:            {summary: viewDefinitionRows, sqlText: true, hideSingleFolder: true},
	NodeStoredProcedure: {summary: moduleDefinitionRows, sqlText: true, definitionOnly: true},
	NodeFunction:        {summary: moduleDefinitionRows, sqlText: true, definitionOnly: true},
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
	_, ok := objectDetailConfigFor(typ)
	return ok
}

func (db *DetailBrowser) loadObjectDetails(fetchCtx context.Context, app *App, sc *dbconn.ServerConn, node *explorerNode, seq int, config objectDetailConfig) {
	snap := node.snapshot()
	app.safegoRepair("loading object details", db.panicRepair(node, seq), func() {
		ctx, cancel := context.WithTimeout(fetchCtx, childFetchTimeout)
		defer cancel()
		if config.definitionOnly {
			properties := config.summary(ctx, sc, snap)
			db.postFinalResult(app, node, seq, &detailResult{properties: properties})
			return
		}
		var objs []nodeData
		cols, rows, err := config.folders(ctx, sc, snap, &objs)
		if err != nil {
			db.postFinal(app, node, seq, nil, nil, err)
			return
		}
		db.postPartialObjects(app, seq, cols, rows, objs)
		properties := config.summary(ctx, sc, snap)
		expired := ctx.Err() != nil
		result := &detailResult{cols: cols, rows: rows, objs: objs, properties: properties}
		app.postAndWake(func() {
			if expired {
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

type objectDetailPane struct {
	app               *App
	owner, child      *DetailBrowser
	node              *explorerNode
	key               nodeKey
	folders           map[nodeKey]*explorerNode
	split             *layout.Splitter
	properties        [][]string
	propsRect         core.Rect
	propsScroll       int
	childFocused      bool
	definitionFocused bool
	selectorHidden    bool
	definition        *editor.Editor
	definitionSource  string
	gesture           core.Gesture[objectDetailZone]
	config            objectDetailConfig
}

func (db *DetailBrowser) prepareObjectPane(app *App, node *explorerNode) {
	if db.embedded {
		return
	}
	var config objectDetailConfig
	enabled := false
	if node != nil {
		config, enabled = objectDetailConfigFor(node.data.Type)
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
	// A nil callback disables parent chrome for this grid, regardless of palette.
	child.grid.OnParentClick = nil
	child.sorts = db.sorts
	db.objectPane = &objectDetailPane{
		app: app, owner: db, child: child, node: node, key: node.data.key(),
		config:     config,
		folders:    make(map[nodeKey]*explorerNode),
		split:      layout.NewStackSplitter("─── Details ─── " + layout.ResizeHint),
		properties: basicDetailRows(node),
	}
	if config.sqlText {
		p := db.objectPane
		p.properties = nil
		p.definition = editor.NewEditor(sqledit.Highlighter(theme.Active()))
		sqledit.Configure(p.definition)
		p.definition.SetReadOnly(true)
		p.definition.SetWrapMode(app.wordWrap)
		p.definition.SetText("-- Loading definition...")
		p.definition.OnRightClick = func(x, y int) { app.showClipboardMenu(p.definition, x, y) }
	}
	db.objectPane.split.SetRatio(config.topRatio)
	db.layout()
}

func (p *objectDetailPane) layout(body core.Rect) {
	if p.config.definitionOnly {
		p.owner.grid.SetBounds(body.X, body.Y, 0, 0)
		p.child.SetBounds(body.X, body.Y, 0, 0)
		p.propsRect = body
		p.definition.SetBounds(body.X, body.Y, body.W, body.H)
		p.focus()
		return
	}
	p.split.SetBounds(body.X, body.Y, body.W, body.H)
	top, bottom := p.split.FirstRect(), p.split.SecondRect()
	leftW := min(p.config.selectorWidth, max(top.W/3, 0))
	p.owner.grid.SetBounds(top.X, top.Y, leftW, top.H)
	p.propsRect = core.Rect{X: top.X + leftW + 1, Y: top.Y, W: max(top.W-leftW-1, 0), H: top.H}
	if p.selectorHidden {
		p.owner.grid.SetBounds(top.X, top.Y, 0, top.H)
		p.propsRect = top
	}
	p.propsScroll = min(p.propsScroll, max(len(p.properties)-p.propsRect.H, 0))
	if p.definition != nil {
		p.definition.SetBounds(p.propsRect.X, p.propsRect.Y, p.propsRect.W, p.propsRect.H)
	}
	p.child.SetBounds(bottom.X, bottom.Y, bottom.W, bottom.H)
	p.focus()
}

func (db *DetailBrowser) focusTabEntry(reverse bool) {
	if p := db.objectPane; p != nil {
		p.childFocused = reverse && !p.config.definitionOnly
		p.definitionFocused = p.config.definitionOnly || (!reverse && p.selectorHidden)
		p.focus()
	}
}

func (p *objectDetailPane) focus() {
	if p.config.definitionOnly {
		p.childFocused, p.definitionFocused = false, true
	}
	if p.selectorHidden {
		p.definitionFocused = !p.childFocused
	}
	p.owner.grid.Focus(p.owner.active && !p.childFocused && !p.definitionFocused)
	p.child.SetActive(p.owner.active && p.childFocused)
	if p.definition != nil {
		p.definition.Focus(p.owner.active && p.definitionFocused)
	}
	p.split.Focus(p.owner.active)
}

func (p *objectDetailPane) setProperties(rows [][]string) {
	p.properties = rows
	p.propsScroll = 0
	if p.definition != nil && len(rows) > 0 && len(rows[0]) > 1 && p.definitionSource != rows[0][1] {
		p.definition.SetText(rows[0][1])
		p.definitionSource = rows[0][1]
	}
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
	hidden := p.config.hideSingleFolder && p.definition != nil && len(db.rowObjs) == 1
	if hidden != p.selectorHidden {
		p.selectorHidden = hidden
		_, held := p.gesture.Owner()
		db.discardMouseGesture = db.discardMouseGesture || held
		p.layout(db.bodyRect())
	}
	row := db.grid.SelectedRow()
	if hidden && row != 0 {
		db.grid.SetSelectedRow(0)
		row = 0
	}
	if row < 0 || row >= len(db.rowObjs) {
		return
	}
	data := db.rowObjs[row]
	key := data.key()
	if p.child.currentNode != nil && p.child.currentNode.data.key() == key {
		return
	}
	if p.child.currentNode != nil {
		p.app.explorer.drill = nil
	}
	node := p.folders[key]
	if node == nil {
		node = &explorerNode{label: db.grid.Row(row)[0], Parent: db.currentNode, data: data}
		p.folders[key] = node
	}
	p.split.SetLabel("─── " + node.label + " ─── " + layout.ResizeHint)
	p.child.ShowNodeDetails(p.app, node)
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
		p.child.grid.DrawOverlay(s)
		return
	}
	if !p.config.definitionOnly {
		p.split.Draw(s)
	}
	if p.definition != nil {
		if p.propsRect.W > 0 && p.propsRect.H > 0 {
			clip := core.NewClipScreen(s)
			clip.SetClip(p.propsRect)
			p.definition.Draw(clip)
			if !p.selectorHidden && !p.config.definitionOnly {
				for y := 0; y < p.propsRect.H; y++ {
					core.DrawTextClipped(s, p.propsRect.X-1, p.propsRect.Y+y, 1, theme.StyleGridRow(), "│")
				}
			}
		}
		if !p.config.definitionOnly {
			p.child.Draw(s)
		}
		return
	}
	r := p.propsRect
	core.FillRect(s, r, ' ', theme.StyleGridRow())
	labelW := 0
	for _, row := range p.properties {
		if len(row) >= 2 {
			labelW = max(labelW, core.DisplayWidth(row[0])+1)
		}
	}
	labelW = min(labelW, max(r.W/2, 0))
	for y := 0; y < r.H && r.W > 0; y++ {
		core.DrawTextClipped(s, r.X-1, r.Y+y, 1, theme.StyleGridRow(), "│")
		i := p.propsScroll + y
		if i >= len(p.properties) || len(p.properties[i]) < 2 {
			continue
		}
		row := p.properties[i]
		core.DrawTextClipped(s, r.X, r.Y+y, labelW, theme.StyleGridRow(), row[0]+":")
		core.DrawTextClipped(s, r.X+labelW+1, r.Y+y, max(r.W-labelW-1, 0), theme.StyleGridRow(), row[1])
	}
	p.child.Draw(s)
}

func (p *objectDetailPane) handleKey(ev *tcell.EventKey) bool {
	p.owner.grid.ResetParentClickPair()
	p.child.grid.ResetParentClickPair()
	if p.child.OverlayActive() {
		return p.child.HandleKey(ev)
	}
	if p.owner.grid.OverlayActive() {
		return p.owner.grid.HandleKey(ev)
	}
	if ev.Key() == tcell.KeyF5 && p.owner.OnRefresh != nil {
		p.owner.OnRefresh()
		return true
	}
	if ev.Key() == tcell.KeyTab || ev.Key() == tcell.KeyBacktab {
		if p.config.definitionOnly {
			return false
		}
		reverse := ev.Key() == tcell.KeyBacktab || ev.Modifiers()&tcell.ModShift != 0
		if reverse && !p.childFocused && (!p.definitionFocused || p.selectorHidden) &&
			!p.app.explorerHidden() {
			return false
		}
		if !reverse && p.childFocused && !p.app.explorerHidden() {
			p.childFocused = false
			p.definitionFocused = p.selectorHidden
			p.focus()
			return false
		}
		if p.selectorHidden {
			p.childFocused = !p.childFocused
			p.definitionFocused = !p.childFocused
		} else if p.definition == nil {
			p.childFocused = !p.childFocused
		} else {
			focus := 0
			if p.definitionFocused {
				focus = 1
			} else if p.childFocused {
				focus = 2
			}
			if reverse {
				focus = (focus + 2) % 3
			} else {
				focus = (focus + 1) % 3
			}
			p.definitionFocused, p.childFocused = focus == 1, focus == 2
		}
		p.focus()
		return true
	}
	if !p.definitionFocused && p.split.HandleKey(ev) {
		p.layout(p.owner.bodyRect())
		return true
	}
	if p.childFocused {
		return p.child.HandleKey(ev)
	}
	if p.definitionFocused {
		return p.definition.HandleKey(ev)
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
)

func (p *objectDetailPane) routeMouse(ev *tcell.EventMouse, zone objectDetailZone) bool {
	switch zone {
	case objectSelector:
		return p.owner.grid.HandleMouse(ev)
	case objectChild:
		return p.child.HandleMouse(ev)
	case objectSplitter:
		p.split.HandleMouse(ev)
		p.layout(p.owner.bodyRect())
	case objectDefinition:
		return p.definition.HandleMouse(ev)
	}
	return true
}

func (p *objectDetailPane) handleMouse(ev *tcell.EventMouse) bool {
	if ev.Buttons() == tcell.ButtonNone {
		p.gesture.Release()
		p.owner.grid.HandleMouse(ev)
		p.child.HandleMouse(ev)
		p.split.HandleMouse(ev)
		if p.definition != nil {
			p.definition.HandleMouse(ev)
		}
		return true
	}
	if p.child.OverlayActive() {
		return p.child.HandleMouse(ev)
	}
	if p.owner.grid.OverlayActive() {
		return p.owner.grid.HandleMouse(ev)
	}
	if zone, held := p.gesture.Owner(); held {
		return p.routeMouse(ev, zone)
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
		switch ev.Buttons() {
		case tcell.WheelDown:
			p.propsScroll = min(p.propsScroll+1, max(len(p.properties)-p.propsRect.H, 0))
		case tcell.WheelUp:
			p.propsScroll = max(p.propsScroll-1, 0)
		case tcell.Button1:
			p.gesture.Arm(ev, objectActed)
		}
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
		p.definitionFocused = false
		p.childFocused = zone == objectChild
		p.focus()
	}
	if ev.Buttons() == tcell.Button1 {
		p.gesture.Arm(ev, zone)
	}
	return p.routeMouse(ev, zone)
}
