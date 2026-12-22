package fabricdw

import (
	"slices"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/widgets"
)

const HistoryNote = "(latest 15 min excluded)"

// BindControls binds the final State address, after assigning NewState's value.
func (f *State) BindControls() {
	if f.controlsBound {
		return
	}
	f.controlsBound = true
	f.PoolPicker.Menu = f.host.Menu
	f.PoolPicker.Choice.SetConfig(containers.ChoiceConfig[string]{
		Values:  f.PoolNames,
		Current: func() (string, bool) { return f.Pool, true },
		Label:   func(name string) string { return name },
		Choose:  f.SetPool,
		Context: f.host.Source,
		Prefix:  "Pool:", Indicator: "[v]",
	})
	f.HistoryChoice.SetConfig(containers.ChoiceConfig[time.Duration]{
		Values:  func() []time.Duration { return Histories },
		Current: func() (time.Duration, bool) { return Histories[f.HistoryIndex], true },
		Label:   func(period time.Duration) string { return HistoryLabels[slices.Index(Histories, period)] },
		Choose:  func(period time.Duration) { f.host.SetHistory(slices.Index(Histories, period)) },
		Context: f.host.Source,
		Prefix:  "History:", Indicator: "[v]",
	})
}

func (f *State) SetPool(name string) {
	if name == f.Pool || !slices.Contains(f.PoolNames(), name) {
		return
	}
	f.Pool = name
	f.host.Changed()
}

type ToolbarLayout struct {
	Extra, History core.Rect
	PoolTab        bool
}

func (f *State) BuildControls(view ToolbarLayout) {
	f.BindControls()
	poolRect := view.Extra
	noteWidth := min(core.DisplayWidth(HistoryNote), max(poolRect.W-2, 0))
	poolMinimum := 0
	if view.PoolTab {
		poolMinimum = f.PoolPicker.MinWidth()
		noteWidth = min(noteWidth, max(poolRect.W-poolMinimum-2, 0))
	}
	x := poolRect.Right() - 1 - noteWidth
	if !view.History.IsZero() {
		x = view.History.X + 1
	}
	x = max(x, poolRect.X+poolMinimum+1)
	noteWidth = min(noteWidth, max(poolRect.Right()-1-x, 0))
	f.NoteRect = core.Rect{X: x, Y: view.Extra.Y, W: noteWidth, H: poolRect.H}
	if noteWidth > 0 {
		poolRect.W = max(f.NoteRect.X-poolRect.X-1, 0)
	}
	if !view.PoolTab {
		poolRect.H = 0
	}
	f.PoolPicker.SetBounds(poolRect.X, poolRect.Y, poolRect.W, poolRect.H)
}

func (f *State) DrawControls(s tcell.Screen) {
	f.PoolPicker.Draw(s)
	if f.NoteRect.H == 1 {
		note := widgets.StateRegion{Rect: f.NoteRect, StateOptions: widgets.StateOptions{
			State: widgets.StateFrame{Text: HistoryNote, Severity: widgets.StateDim},
			Style: widgets.PanelStateStyle,
		}}
		note.Draw(s)
	}
}
