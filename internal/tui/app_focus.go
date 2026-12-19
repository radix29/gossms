package tui

import (
	"github.com/radix29/tuikit/layout"
)

// The framed PanelManager's Focused() is the only root selection bit: true
// means the panel area has the keyboard, false means Object Explorer. Only
// focusExplorer and focusPanels change it.
//
// focusExplorer focuses Explorer before blurring the panels, so the active
// panel's SetActive(false) already sees Explorer focused, then reveals it.
func (a *App) focusExplorer() {
	a.explorer.Focus(true)
	a.panels.Focus(false)
	a.showExplorer()
}

// showExplorer un-hides Object Explorer without moving focus: a connect
// reveals the tree it adds to (addServerRoot), as SSMS does, but must not pull
// the keyboard off the editor.
func (a *App) showExplorer() {
	if a.explorerHidden() {
		a.explorerSplit.SetCollapsed(layout.CollapseNone)
		a.layoutAll()
	}
}

// hideExplorer collapses the explorer's side of the split (the [x] on its
// border). The splitter keeps its ratio for showExplorer, and while collapsed
// takes no key or mouse event and gives the panels the whole width.
func (a *App) hideExplorer() {
	a.explorerSplit.SetCollapsed(layout.CollapseFirst)
	a.drag.Cancel()
	a.focusPanels()
	a.layoutAll()
}

// explorerHidden reports whether the [x] hid Object Explorer. The nil check
// is for the test fixtures that build an App with no splitter.
func (a *App) explorerHidden() bool {
	return a.explorerSplit != nil && a.explorerSplit.Collapsed() == layout.CollapseFirst
}

// focusPanels blurs Explorer before focusing the panels, so the active panel's
// SetActive(true) already sees Explorer blurred. It never reveals Explorer.
func (a *App) focusPanels() {
	a.explorer.Focus(false)
	a.panels.Focus(true)
}

// cycleFocus advances keyboard focus one step (Ctrl+Tab): Object Explorer ->
// the active query panel's editor -> its results pane -> Object Explorer, or
// backwards (Ctrl+Shift+Tab). The query panel owns its inner stops
// (enterCtrlCycle, stepCtrlCycle); a non-query panel has none and degrades to
// a two-way explorer/panels toggle. A hidden explorer is skipped: the cycle
// wraps to the panels' entry stop.
func (a *App) cycleFocus(reverse bool) {
	qp := a.activeQueryPanel()
	if a.panels.Focused() {
		if qp != nil && qp.stepCtrlCycle(reverse) {
			return
		}
		if !a.explorerHidden() {
			a.focusExplorer()
			return
		}
	}
	a.focusPanels()
	if qp != nil {
		qp.enterCtrlCycle(reverse)
	}
}

// nextPanel and prevPanel run the tab-bar's Next/Prev panel action
// (Ctrl+Shift+Right/Left and the View menu) without changing keyboard focus.
func (a *App) nextPanel() {
	a.panels.Next()
}

func (a *App) prevPanel() {
	a.panels.Prev()
}

// jumpToPanel switches to panel i, counted from the left (Ctrl+0..9; 0 is
// always Object Explorer Details). Out-of-range i is a silent no-op.
func (a *App) jumpToPanel(i int) {
	a.panels.SetActiveIndex(i)
}
