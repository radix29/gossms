package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
)

// textSpan is one piece of a styledLinesRow line: text at column x of the row,
// clipped to w columns (0: to the row's right edge). style is read at draw
// time, so a theme switch repaints it.
type textSpan struct {
	x, w  int
	style func() tcell.Style
	text  string
}

// styledLinesRow is a propsheet.Row of fixed, unfocusable lines of styled text: a
// dialog's header (Filter Settings' Server and column captions, the Connection
// Profile's connection name). An empty line is a blank row.
type styledLinesRow struct {
	lines   [][]textSpan
	x, y, w int
}

func (r *styledLinesRow) Height(int) int     { return len(r.lines) }
func (r *styledLinesRow) Layout(x, y, w int) { r.x, r.y, r.w = x, y, w }
func (r *styledLinesRow) Focusable() bool    { return false }

func (r *styledLinesRow) Draw(s tcell.Screen, _ bool) {
	for i, line := range r.lines {
		for _, sp := range line {
			w := r.w - sp.x
			if sp.w > 0 {
				w = min(w, sp.w)
			}
			core.DrawTextClipped(s, r.x+sp.x, r.y+i, max(0, w), sp.style(), sp.text)
		}
	}
}
