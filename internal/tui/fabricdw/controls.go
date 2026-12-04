package fabricdw

import (
	"slices"

	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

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

func (f *State) ShowRefreshMenu(x, y int) {
	feed := f.host.Feed()
	items := []controls.MenuItem{{Label: "Refresh now", Action: f.host.Refresh}, {Divider: true}}
	rates := controls.ChoiceItems(RateLabels, RateLabels[feed.RateIndex],
		func(label string) string { return "Refresh: " + label },
		func(label string) { f.host.SetRate(slices.Index(RateLabels, label)) })
	for i := range rates {
		rates[i].Enabled = func() bool {
			current := f.host.Feed()
			return !current.Stopped || current.Paused
		}
	}
	items = append(items, rates...)
	items = append(items, controls.MenuItem{Divider: true})
	if !feed.Connecting && !feed.Paused && (feed.Stopped || (!feed.Collecting && !feed.Connected)) {
		items = append(items, controls.MenuItem{
			Label: "Retry", Action: f.host.Refresh,
			Enabled: func() bool { return f.host.Feed().Warehouse != "" && f.Columns > 0 },
			Note:    "Select a warehouse or widen the panel",
		})
	} else {
		label := "Pause"
		if feed.Paused {
			label = "Continue"
		}
		items = append(items, controls.MenuItem{
			Label: label, Action: func() { f.host.SetPaused(!f.host.Feed().Paused) },
		})
	}
	f.host.ShowMenu(x, y, items)
}

type ToolbarLayout struct {
	Bounds, Tab, Rect core.Rect
	PoolTab           bool
	Tools             *controls.ToolRow
}

func (f *State) BuildControls(view ToolbarLayout) core.Rect {
	y := view.Rect.Y
	row := core.Rect{X: view.Bounds.X, Y: y, W: view.Bounds.W, H: min(max(view.Bounds.Bottom()-y, 0), 1)}
	label := "Refresh: " + RateLabels[f.host.Feed().RateIndex] + " v"
	if core.DisplayWidth(label)+3 > row.W {
		label = "Refresh v"
	}
	width := min(row.W, core.DisplayWidth(label)+3)
	f.RefreshRect = core.Rect{X: row.Right() - width, Y: row.Y, W: width, H: row.H}
	f.RefreshTools = controls.ToolRow{NoOverflow: true}
	view.Rect.W = max(f.RefreshRect.X-row.X-1, 0)
	if view.Rect.W < core.DisplayWidth(controls.Strings.More)+3 {
		view.Rect.W = row.W
		f.RefreshRect = core.Rect{}
		refresh := len(view.Tools.Cells)
		view.Tools.Cells = append(view.Tools.Cells, controls.ToolCell{
			Label: "Refresh: " + RateLabels[f.host.Feed().RateIndex] + " v",
			Action: func() {
				x, y := view.Tools.MenuAnchor(refresh, view.Rect)
				f.ShowRefreshMenu(x, y)
			},
		})
	} else {
		f.RefreshTools.Cells = []controls.ToolCell{{
			Label: core.Truncate(label, max(width-3, 0)),
			Action: func() {
				x, y := f.RefreshTools.MenuAnchor(0, f.RefreshRect)
				f.ShowRefreshMenu(x, y)
			},
		}}
		f.RefreshTools.Layout(f.RefreshRect, "")
	}
	y = view.Tab.Y + 1
	f.PoolRect = core.Rect{X: row.X, Y: y, W: row.W, H: min(max(view.Bounds.Bottom()-y, 0), 1)}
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
	return view.Rect
}
