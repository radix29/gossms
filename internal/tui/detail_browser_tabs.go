package tui

import (
	"context"

	"github.com/gdamore/tcell/v3"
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

func (p *objectDetailPane) sourceTabs() bool {
	return p.config.sqlText && len(p.config.tabs) > 0
}

func (p *objectDetailPane) detailTabsRect() core.Rect {
	if p.definitionOnly() {
		return core.Rect{}
	}
	tabs, _ := resultsPaneLayout(p.split.SecondRect(), true)
	bar := resultsTabBar(nil, 0, tabs, nil)
	if p.owner.bodyRect().H < 7 || tabs.W <= bar.Inset+2 {
		return core.Rect{}
	}
	return tabs
}

func (p *objectDetailPane) detailTabBar() *controls.TabBar {
	body := p.detailTabsRect()
	bar := resultsTabBar(p.config.tabs, max(p.owner.grid.SelectedRow(), 0), body, p.selectDetailTab)
	view, _ := bar.SummaryView()
	return view
}

func (p *objectDetailPane) selectDetailTab(index int) {
	if index < 0 || index >= len(p.owner.rowObjs) {
		return
	}
	p.owner.grid.SetSelectedRow(index)
	p.selectFolder()
	p.layout(p.owner.bodyRect())
}

func (p *objectDetailPane) layoutDetailTabs(body core.Rect) {
	p.owner.grid.SetBounds(body.X, body.Y, 0, 0)
	p.split.SetBounds(body.X, body.Y, body.W, body.H)
	ratio := p.split.Ratio()
	minRatio, maxRatio := 0.0, 1.0
	minLowerH := 4
	bar := resultsTabBar(nil, 0, body, nil)
	if body.H >= 7 && body.W > bar.Inset+2 {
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
	_, content := resultsPaneLayout(p.split.SecondRect(), p.detailTabsRect().H > 0)
	p.propsRect = top
	p.definition.SetBounds(top.X, top.Y, top.W, top.H)
	p.child.SetBounds(content.X, content.Y, content.W, content.H)
	p.focus()
}

func (p *objectDetailPane) handleDetailTabKey(ev *tcell.EventKey) bool {
	return handleResultsTabKey(ev, max(p.owner.grid.SelectedRow(), 0), len(p.config.tabs), p.selectDetailTab)
}
