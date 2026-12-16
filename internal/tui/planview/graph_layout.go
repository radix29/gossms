package planview

import (
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/core"
)

// Tile geometry, in virtual canvas cells: a fixed-width "operator card".
const (
	graphTileW = 20
	// Name, logical operation, qualified object and metrics have distinct rows.
	graphTileH     = 6
	graphLiveTileH = 7
	graphHGap      = 4 // horizontal gap between a tile and its children's column
	graphVGap      = 1 // vertical gap between sibling tiles
)

// tile is one operator's placed position on the virtual canvas.
type tile struct {
	node *showplan.Node
	rect core.Rect
}

// edge is one parent→child connector in three straight segments: horizontal
// from the parent's right edge to midX, vertical at midX between the two rows,
// horizontal from midX to the child's left edge (virtual-canvas cells).
type edge struct {
	x1, y1 int // parent tile's right-edge midpoint
	x2, y2 int // child tile's left-edge midpoint
	midX   int // the connector's vertical trunk column
}

// graphLayout is one statement's operator tree laid out left to right, root at
// the smallest X, as SSMS does.
type graphLayout struct {
	tiles   []tile
	edges   []edge
	rects   map[int]core.Rect // NodeID -> placed rect, for hit-testing/navigation
	canvasW int
	canvasH int
	lines   map[graphPoint]uint8
	arrows  []graphPoint
}

// layoutGraph places root's operator tree on a virtual canvas. A pure function
// of the tree shape (no tcell/theme), so testable without a screen. Each tile
// is top-aligned with its first child's, as SSMS does, so the root lands on
// the first row. A childless node occupies one band of tileH rows.
func layoutGraph(root *showplan.Node, tileH int) *graphLayout {
	g := &graphLayout{rects: make(map[int]core.Rect)}
	if root == nil {
		return g
	}

	var place func(n *showplan.Node, depth, top int) (bandBottom, tileY int)
	place = func(n *showplan.Node, depth, top int) (int, int) {
		x := depth * (graphTileW + graphHGap)
		if len(n.Children) == 0 {
			r := core.Rect{X: x, Y: top, W: graphTileW, H: tileH}
			g.tiles = append(g.tiles, tile{node: n, rect: r})
			g.rects[n.ID] = r
			return top + tileH, top
		}
		cursor := top
		selfY := 0
		for i, c := range n.Children {
			cBottom, cTileY := place(c, depth+1, cursor)
			if i == 0 {
				selfY = cTileY
			}
			cursor = cBottom + graphVGap
		}
		r := core.Rect{X: x, Y: selfY, W: graphTileW, H: tileH}
		g.tiles = append(g.tiles, tile{node: n, rect: r})
		g.rects[n.ID] = r
		return cursor - graphVGap, selfY
	}
	bottom, _ := place(root, 0, 0)
	g.canvasH = bottom

	for _, t := range g.tiles {
		if right := t.rect.Right(); right > g.canvasW {
			g.canvasW = right
		}
		for _, c := range t.node.Children {
			cr := g.rects[c.ID]
			midX := t.rect.Right() + (cr.X-t.rect.Right())/2
			g.edges = append(g.edges, edge{
				x1: t.rect.Right(), y1: t.rect.Y + tileH/2,
				x2: cr.X, y2: cr.Y + tileH/2,
				midX: midX,
			})
		}
	}
	g.buildConnectors()
	return g
}

type graphPoint struct{ x, y int }

const (
	lineLeft uint8 = 1 << iota
	lineRight
	lineUp
	lineDown
)

func (g *graphLayout) buildConnectors() {
	g.lines = make(map[graphPoint]uint8)
	link := func(x, y, endX, endY int) {
		dx, dy := 0, 0
		forward, back := lineRight, lineLeft
		switch {
		case x < endX:
			dx = 1
		case x > endX:
			dx, forward, back = -1, lineLeft, lineRight
		case y < endY:
			dy, forward, back = 1, lineDown, lineUp
		case y > endY:
			dy, forward, back = -1, lineUp, lineDown
		}
		for x != endX || y != endY {
			g.lines[graphPoint{x, y}] |= forward
			x, y = x+dx, y+dy
			g.lines[graphPoint{x, y}] |= back
		}
	}
	// Each parent's children are adjacent in edges. Draw their common trunk
	// once, joining direction bits instead of overwriting elbows and tees.
	for i := 0; i < len(g.edges); {
		e := g.edges[i]
		j, top, bottom := i, e.y1, e.y1
		for j < len(g.edges) && g.edges[j].x1 == e.x1 && g.edges[j].y1 == e.y1 {
			top, bottom = min(top, g.edges[j].y2), max(bottom, g.edges[j].y2)
			j++
		}
		link(e.x1, e.y1, e.midX, e.y1)
		link(e.midX, top, e.midX, bottom)
		g.arrows = append(g.arrows, graphPoint{e.x1, e.y1})
		for _, child := range g.edges[i:j] {
			link(child.midX, child.y2, child.x2-1, child.y2)
		}
		i = j
	}
}

func connectorRune(bits uint8) rune {
	switch bits {
	case lineUp, lineDown, lineUp | lineDown:
		return '│'
	case lineRight | lineDown:
		return '┌'
	case lineLeft | lineDown:
		return '┐'
	case lineRight | lineUp:
		return '└'
	case lineLeft | lineUp:
		return '┘'
	case lineUp | lineDown | lineRight:
		return '├'
	case lineUp | lineDown | lineLeft:
		return '┤'
	case lineLeft | lineRight | lineDown:
		return '┬'
	case lineLeft | lineRight | lineUp:
		return '┴'
	case lineLeft | lineRight | lineUp | lineDown:
		return '┼'
	default:
		return '─'
	}
}
