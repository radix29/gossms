package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

func resultsPaneLayout(bottom core.Rect, showTabs bool) (tabs, content core.Rect) {
	content = bottom
	if showTabs && bottom.H > 1 {
		tabs = core.Rect{X: bottom.X, Y: bottom.Y, W: bottom.W, H: 1}
		content.Y++
		content.H--
	}
	return tabs, content
}

func resultsTabBar(labels []string, active int, bounds core.Rect, selectTab func(int)) *controls.TabBar {
	bar := &controls.TabBar{Labels: labels, Active: active, Inset: 1, OnSelect: selectTab}
	bar.SetBounds(bounds.X, bounds.Y, bounds.W)
	return bar
}

func handleResultsTabKey(ev *tcell.EventKey, active, count int, selectTab func(int)) bool {
	if count == 0 || ev.Modifiers()&tcell.ModCtrl == 0 {
		return false
	}
	switch ev.Key() {
	case tcell.KeyPgUp:
		selectTab(active - 1)
	case tcell.KeyPgDn:
		selectTab(active + 1)
	default:
		return false
	}
	return true
}
