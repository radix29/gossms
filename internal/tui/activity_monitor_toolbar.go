package tui

import (
	"slices"
	"time"

	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/tui/dashboard"
	fabricui "github.com/radix29/gossms/internal/tui/fabricdw"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/widgets"
)

func (am *ActivityMonitor) bindRateChoices() {
	am.rateChoice.SetConfig(containers.ChoiceConfig[time.Duration]{
		Values:  func() []time.Duration { return am.feed().rates },
		Current: func() (time.Duration, bool) { return am.feed().rate(), true },
		Label: func(rate time.Duration) string {
			f := am.feed()
			return f.rateLabels[slices.Index(f.rates, rate)]
		},
		Enabled: func(time.Duration) bool { return am.rateEnabled() },
		Choose:  func(rate time.Duration) { am.setRate(slices.Index(am.feed().rates, rate)) },
		Context: func() any {
			return struct {
				feed      *amFeed
				warehouse string
			}{am.feed(), am.warehouse}
		},
	})
}

// rateEnabled reports whether the active feed's rate may change: the toolbar's
// rate choice and the +/- keys share it.
func (am *ActivityMonitor) rateEnabled() bool {
	f := am.feed()
	return !f.stopped() || am.tab.fabricTab() && f.paused
}

// buildTools rebuilds the shared Refresh and the active tab's controls.
func (am *ActivityMonitor) buildTools() {
	am.tools.Cells = am.tools.Cells[:0]
	refresh := &am.refreshTools.Cells[0]
	refresh.Disabled, refresh.Reason = false, ""
	history := -1
	switch {
	case am.tab.canvasTab():
		// One arm for all dashboards, via feed().
		f := am.feed()
		am.toolPrefix = "Refresh rate:"
		refresh.Disabled = am.connecting
		if am.tab.fabricTab() {
			if am.fabric.Columns <= 0 {
				refresh.Disabled = true
				refresh.Reason = "Select a warehouse or widen the panel"
			}
		} else if !am.connecting && !f.collecting && am.feedConn == nil {
			refresh.Disabled = true
			refresh.Reason = "Not connected"
		}
		off := f.stopped()
		if am.tab.fabricTab() && f.paused {
			off = false
		}
		if err := am.rateChoice.AppendInline(&am.tools); err != nil {
			am.app.setStatus(err.Error())
		}
		retry := off
		if am.tab.fabricTab() {
			retry = !am.connecting && !f.paused && (off || (!f.collecting && am.feedConn == nil))
		}
		if retry {
			// A stopped collector leaves nothing to pause; Retry is the one
			// control that can act. The distinct IDs keep an open More menu's
			// Pause from running Retry's slot, or the reverse.
			cell := controls.ToolCell{ID: "retry", Label: "Retry", Action: am.restartCollector}
			if am.tab.fabricTab() {
				cell.Action = am.refreshFabric
				cell.Disabled = am.warehouse == "" || am.fabric.Columns <= 0
				cell.Reason = "Select a warehouse or widen the panel"
			}
			cell.KeepVisible = am.tab.fabricTab()
			am.tools.Cells = append(am.tools.Cells, cell)
		} else {
			label := "Pause"
			if f.paused {
				label = "Continue"
			}
			am.tools.Cells = append(am.tools.Cells, controls.ToolCell{
				ID: "pause", Label: label, KeepVisible: am.tab.fabricTab(), Action: func() { am.setPaused(!f.paused) },
			})
		}
		if am.tab.fabricTab() {
			history = len(am.tools.Cells)
			pauseWidth := core.DisplayWidth(am.tools.Cells[history-1].Label) + 2 + controls.ToolRowGap
			historyWidth := min(core.DisplayWidth(fabricui.HistoryNote)+2,
				am.toolRect.W-core.DisplayWidth(controls.Strings.More)-2-controls.ToolRowGap-1-pauseWidth)
			cell := am.fabric.HistoryChoice.Button(&am.tools, history, am.app.contextMenu, func() core.Rect { return am.toolRect })
			cell.KeepVisible, cell.MinWidth = true, historyWidth
			am.tools.Cells = append(am.tools.Cells, cell)
		}
	case am.conn.IsFabricDW() && am.tab == amTabBlock:
		am.toolPrefix = ""
		refresh.Disabled = am.blk.busy
		am.tools.Cells = append(am.tools.Cells, controls.ToolCell{ID: amFilterID, Label: "Filter...", Action: am.blk.openFilter})
	default:
		pt := am.procTab()
		am.toolPrefix = ""
		refresh.Disabled = pt.busy
		// Each switch re-runs the procedure, so it waits for an in-flight run.
		for i := range pt.proc.Options {
			am.tools.Cells = append(am.tools.Cells, controls.ToolCell{
				ID: pt.optionID(i),
				// The check box alone shows the state, as the XEvent
				// viewer's Auto Scroll does; Selected is the rate radio's look.
				Label:    pt.optionLabel(i),
				Disabled: pt.busy,
				Action:   func() { pt.toggleOption(i) },
			})
		}
		am.tools.Cells = append(am.tools.Cells, controls.ToolCell{ID: amFilterID, Label: "Filter...", Action: pt.openFilter})
		// Installing into master needs sysadmin; a db_owner gets "Cannot alter the
		// procedure 'sp_block'...". CONTROL SERVER rather than a role test, since
		// HAS_PERMS_BY_NAME answers 1 for sysadmin while IS_SRVROLEMEMBER doesn't.
		// Asked of the panel's connection, which the app probed, as the Kill
		// item is: the tab's own is a clone nothing probes, and an unprobed
		// connection fails open, so asking it left Install live for every login.
		denied := !gate.Allows(am.conn, "", gate.ControlServer)
		// Install while master lacks the procedure; Update while master's copy
		// is not this build's. Update is hidden, not dimmed, without
		// CONTROL SERVER: a login that can't read the definition sees it as
		// differing, so the offer would claim a staleness nobody checked.
		// Named for the procedure and the write, so an open More item or a painted
		// cell for one tab's Install cannot run the other's, or an Update.
		label := "Install in master"
		offer := pt.loc != activity.ProcMaster
		if !offer && pt.masterStale && !denied {
			label, offer = "Update in master", true
		}
		if offer {
			// The right is named only when it is why the cell is grey: while a
			// read is out the grey speaks for itself, and naming CONTROL SERVER
			// to a sysadmin would name a right that is not the reason.
			reason := ""
			if denied && !pt.busy && pt.conn != nil {
				reason = gate.RequiresText(gate.ControlServer)
			}
			am.tools.Cells = append(am.tools.Cells, controls.ToolCell{
				ID:       label + ":" + pt.proc.MasterName,
				Label:    label,
				Disabled: pt.busy || pt.conn == nil || denied,
				Reason:   reason,
				Action:   pt.confirmInstallInMaster,
			})
		}
	}
	am.layoutTools()
	am.syncLoading()
}

// layoutTools assigns control rects, collapsing what doesn't fit into "More ▾".
func (am *ActivityMonitor) layoutTools() {
	bar := am.tabBar()
	bar.LayoutTools()
	am.refreshRect = bar.Header.ActionRect()
	am.refreshTools.Cells[0].Rect = am.refreshRect
	if am.tab.fabricTab() && len(am.tools.Cells) > 0 {
		am.buildFabricControls(len(am.tools.Cells) - 1)
	}
}

func (am *ActivityMonitor) refresh() {
	if pt := am.procTab(); pt != nil {
		pt.refresh()
	} else if am.tab.fabricTab() {
		am.refreshFabric()
	} else if f := am.feed(); f.collecting && f.runner != nil {
		f.runner.Trigger()
	} else {
		am.restartCollector()
	}
}

func (am *ActivityMonitor) initialLoading() bool {
	if pt := am.procTab(); pt != nil {
		return pt.busy && pt.sampleAt.IsZero()
	}
	f := am.feed()
	return !am.tab.fabricTab() && f.collecting && f.sampleAt.IsZero() && f.status == ""
}

// Only the visible first load needs a redraw clock; data and failures already wake the UI.
func (am *ActivityMonitor) syncLoading() {
	loading := am.active && am.initialLoading()
	if loading == (am.loadingDone != nil) {
		return
	}
	if am.loadingDone != nil {
		close(am.loadingDone)
		am.loadingDone = nil
		return
	}
	am.loadingDone, am.loadingAt = make(chan struct{}), time.Now()
	am.app.animateUntil("loading activity monitor", widgets.SpinnerDots3.Interval(), am.loadingDone)
}

func (am *ActivityMonitor) collectionStatus() string {
	status := am.feed().status
	if am.tab.fabricTab() {
		if am.fabric.Loading != nil {
			status = "Loading" + widgets.SpinnerDots3.Frame(time.Since(am.fabric.LoadingAt))
		} else if am.warehouse == "" && (status == "" || status == noSamplesStatus) {
			status = fabricui.SelectWarehouseStatus
		}
	}
	return status
}

// header is both dashboards' identification strip, from the connection and
// collector state.
func (am *ActivityMonitor) header() dashboard.Header {
	f := am.feed()
	h := connectionHeader(am.app, am.conn)
	h.SampleTime, h.SampleAt, h.Status, h.Paused = f.sampleTime, f.sampleAt, f.status, f.paused
	if pt := am.procTab(); pt != nil {
		h.SampleTime, h.SampleAt, h.Status, h.Paused = "", pt.sampleAt, "", false
	}
	return h
}
