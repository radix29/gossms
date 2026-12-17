package tui

import (
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/theme"
)

// newViewerPanel makes the shell: a cell-cursor grid wired to the app's
// copy-with-status and cell-width setting, under a splitter titled title
// giving the grid ratio of the height.
func newViewerPanel(app *App, title string, ratio float64) *containers.GridDetailView {
	grid := controls.NewDataGrid()
	grid.SetCellCursor(true)
	grid.SetFrameEdges(true, true) // flush in the panel frame: docs/ui-rules.md § Panels
	grid.SetFrameBottom(true)      // above the details splitter bar
	grid.SetStatusStyle(theme.StyleGridStatus)
	grid.OnCopyRequest = app.copyWithStatus
	grid.SetMaxCellWidth(app.cfg.MaxCellLength + 2)
	splitter := layout.NewStackSplitter(title)
	splitter.SetRatio(ratio)
	p := containers.NewGridDetailView(grid, &containers.InfoPane{
		LinePane: core.LinePane{More: "▾ more (Alt+↓)"},
	}, splitter)
	p.Menu = app.contextMenu
	return p
}
