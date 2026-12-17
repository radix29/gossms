// Package fabricdw owns the Fabric Warehouse monitor's presentation and UI state.
// App connections and shared feed scheduling stay with the hosting panel.
package fabricdw

import (
	"context"
	"time"

	fabricdata "github.com/radix29/gossms/internal/fabricdw"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

var Rates = []time.Duration{5 * time.Minute, 15 * time.Minute, 30 * time.Minute}
var RateLabels = []string{"5 min", "15 min", "30 min"}
var Histories = []time.Duration{time.Hour, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour}
var HistoryLabels = []string{"1 h", "2 h", "6 h", "12 h", "24 h"}

const Interval = 5 * time.Minute

// Host connects feature controls and progress to the application's UI goroutine.
// BeginLoad posts worker updates through Post; the other callbacks run on the UI.
type Host struct {
	Post       func(func())
	Hosted     func() bool
	Animate    func(string, time.Duration, <-chan struct{})
	Changed    func()
	Menu       controls.MenuShower
	Source     func() any
	SetHistory func(int)
}

type State struct {
	HistoryIndex    int
	Columns, Gutter int
	Pool            string
	Snapshot        *fabricdata.FabricSnapshot
	PinTime         time.Time // the clicked column's instant; relocates the pin
	Buckets         map[string][]int
	SourceErrors    *fabricdata.FabricSourceErrors

	HeaderRect, NoteRect core.Rect
	PoolPicker           containers.ChoicePicker[string]
	HistoryChoice        containers.ChoiceSelector[time.Duration]
	controlsBound        bool

	Loading   <-chan struct{}
	LoadingAt time.Time

	host                       Host
	active                     bool
	pinViewport                core.Viewport
	loadingContext             context.Context
	stopLoading, stopAnimation context.CancelFunc
}

func NewState(host Host) State {
	return State{Pool: "SELECT", host: host}
}

func (f *State) PinNeedsRefresh(rebuilt bool, viewport core.Viewport) bool {
	changed := rebuilt || viewport != f.pinViewport
	f.pinViewport = viewport
	return changed
}

func (f *State) SetActive(active bool) {
	if f.active != active {
		if !active {
			f.PoolPicker.Choice.Invalidate()
			f.HistoryChoice.Invalidate()
		}
		f.active = active
		f.syncAnimation()
	}
}

func (f *State) Close() {
	f.PoolPicker.Choice.SetConfig(containers.ChoiceConfig[string]{})
	f.HistoryChoice.SetConfig(containers.ChoiceConfig[time.Duration]{})
	if f.stopLoading != nil {
		f.stopLoading()
		f.stopLoading = nil
	}
	f.Loading, f.loadingContext, f.Snapshot = nil, nil, nil
	f.syncAnimation()
}
