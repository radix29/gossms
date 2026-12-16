package tui

import (
	"context"

	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

func moduleDetailsFolders(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	l := loaderCtx{ctx: ctx, sc: sc}
	var children []*explorerNode
	if node.data.Type == NodeView {
		children = append(children, l.node("Columns", NodeViewColumns, node.data.Schema, node.data.Name, node.data.DBName))
	} else if hasFunctionParametersDetails(sc, node) {
		children = append(children, l.node("Parameters", NodeFunctionParameters, node.data.Schema, node.data.Name, node.data.DBName))
	}
	children = append(children, usedByFolder(l, node))
	var rows [][]string
	for _, child := range children {
		rows = append(rows, []string{child.label})
		*objs = append(*objs, child.data)
	}
	return []string{"Name"}, rows, nil
}

func (p *objectDetailPane) setFolderTabs() {
	db := p.owner
	pages := make([]controls.TabPage, len(db.rowObjs))
	active := max(p.tabs.ActiveIndex(), 0)
	var selected nodeKey
	known := active < len(p.tabFolders)
	if known {
		selected = p.tabFolders[active].key()
		active = 0
	}
	changed := len(pages) != len(p.tabs.Labels)
	for i, data := range db.rowObjs {
		if len(db.base.rows[i]) > 0 {
			pages[i].Label = db.base.rows[i][0]
		}
		changed = changed || pages[i].Label != p.tabs.Labels[i]
		if known && selected == data.key() {
			active = i
		}
	}
	p.tabFolders = db.rowObjs
	if changed {
		p.tabs.SetPages(pages)
	}
	p.tabs.SetActiveIndex(active)
	p.layout(db.bodyRect())
}

func (p *objectDetailPane) detailTabsRect() core.Rect {
	if p.tabs == nil || p.definitionOnly() {
		return core.Rect{}
	}
	return p.tabs.Rects().Tabs
}

func (p *objectDetailPane) layoutDetailTabs(body core.Rect) {
	p.owner.grid.SetBounds(body.X, body.Y, 0, 0)
	p.split.SetBounds(body.X, body.Y, body.W, body.H)
	ratio := p.split.Ratio()
	minRatio, maxRatio := 0.0, 1.0
	minLowerH := 4
	p.tabs.Layout.Hidden = body.H < 7
	if p.tabs.Layout.Split(body).Tabs.H > 0 {
		minLowerH++
	}
	if body.W > 0 && body.H >= minLowerH+2 {
		minRatio = 1 / float64(body.H)
		maxRatio = float64(body.H-minLowerH-1) / float64(body.H)
	}
	// Compare accepted cells so blocked moves keep the preference; save
	// their centers so sampled and coalesced drags agree at either limit.
	p.split.SetRatio(core.Clamp(ratio, minRatio, maxRatio))
	position := p.split.SplitPos()
	p.split.SetRatio(core.Clamp(p.layoutRatio, minRatio, maxRatio))
	if p.preferredRatio == 0 {
		p.preferredRatio = ratio
	} else if p.split.SplitPos() != position {
		p.split.SetRatio(core.Clamp((float64(position-body.Y)+0.5)/float64(body.H), minRatio, maxRatio))
		p.preferredRatio = p.split.Ratio()
	}
	p.split.SetRatio(core.Clamp(p.preferredRatio, minRatio, maxRatio))
	p.layoutRatio = p.split.Ratio()
	top := p.split.FirstRect()
	p.propsRect = top
	if p.definition != nil {
		p.definition.SetBounds(top.X, top.Y, top.W, top.H)
	} else if p.summary != nil {
		p.summary.SetBounds(top.X, top.Y, top.W, top.H)
	}
	bottom := p.split.SecondRect()
	p.tabs.SetBounds(bottom.X, bottom.Y, bottom.W, bottom.H)
	p.tabs.Navigation.Paging = p.tabs.Rects().Tabs.H > 0
	p.focus()
}
