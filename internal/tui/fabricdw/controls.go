package fabricdw

import (
	"slices"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

const HistoryNote = "(latest 15 min excluded)"

func (f *State) ShowPoolMenu(x, y int) {
	items := controls.ChoiceItems(f.PoolNames(), f.Pool,
		func(name string) string { return name }, f.SetPool)
	f.host.ShowMenu(x, y, items)
}

func (f *State) SetPool(name string) {
	if name == f.Pool || !slices.Contains(f.PoolNames(), name) {
		return
	}
	f.Pool = name
	f.host.Changed()
}

func (f *State) ShowHistoryMenu(x, y int) {
	items := controls.ChoiceItems(HistoryLabels, HistoryLabels[f.HistoryIndex],
		func(label string) string { return label },
		func(label string) { f.host.SetHistory(slices.Index(HistoryLabels, label)) })
	f.host.ShowMenu(x, y, items)
}

type ToolbarLayout struct {
	Bounds, Rect, History core.Rect
	PoolTab               bool
}

func (f *State) BuildControls(view ToolbarLayout) {
	y := view.Rect.Bottom()
	f.PoolRect = core.Rect{X: view.Bounds.X, Y: y, W: view.Bounds.W, H: min(max(view.Bounds.Bottom()-y, 0), 1)}
	noteWidth := min(core.DisplayWidth(HistoryNote), max(f.PoolRect.W-2, 0))
	poolMinimum := 0
	if view.PoolTab {
		poolMinimum = core.DisplayWidth("Pool:") + core.DisplayWidth("[v]") + 4
		noteWidth = min(noteWidth, max(f.PoolRect.W-poolMinimum-2, 0))
	}
	x := f.PoolRect.Right() - 1 - noteWidth
	if !view.History.IsZero() {
		x = view.History.X + 1
	}
	x = max(x, f.PoolRect.X+poolMinimum+1)
	noteWidth = min(noteWidth, max(f.PoolRect.Right()-1-x, 0))
	f.NoteRect = core.Rect{X: x, Y: y, W: noteWidth, H: f.PoolRect.H}
	if noteWidth > 0 {
		f.PoolRect.W = max(f.NoteRect.X-f.PoolRect.X-1, 0)
	}
	f.PoolTools = controls.ToolRow{NoOverflow: true}
	if view.PoolTab {
		poolLabel := core.Truncate(f.Pool, max(f.PoolRect.W-3-core.DisplayWidth("Pool:")-1-core.DisplayWidth(" [v]"), 0))
		if poolLabel != "" {
			poolLabel += " "
		}
		poolLabel += "[v]"
		f.PoolTools.Cells = []controls.ToolCell{{
			Label: poolLabel,
			Action: func() {
				x, y := f.PoolTools.MenuAnchor(0, f.PoolRect)
				f.ShowPoolMenu(x, y)
			},
		}}
	} else {
		f.PoolRect.H = 0
	}
	f.PoolTools.Layout(f.PoolRect, "Pool:")
}

func (f *State) DrawControls(s tcell.Screen) {
	p := theme.Active()
	style := theme.On(p.PanelBg, p.TextDim)
	f.PoolTools.DrawWithStyle(s, f.PoolRect, theme.StylePanel(), nil, false)
	if f.PoolRect.H == 1 && f.PoolTools.PrefixShown(f.PoolRect) {
		core.DrawTextClipped(s, f.PoolRect.X+1, f.PoolRect.Y, max(f.PoolRect.W-2, 0), style, "Pool:")
	}
	if f.NoteRect.H == 1 {
		core.DrawTextClipped(s, f.NoteRect.X, f.NoteRect.Y, f.NoteRect.W, style, HistoryNote)
	}
}
