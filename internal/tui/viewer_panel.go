package tui

import (
	"fmt"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gokit/fileutil"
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

// viewerHandleKey keeps a viewer's own keys ahead of its children's: F5 runs
// the toolbar's refresh cell, and Escape in the filter field clears it
// (applyFilter then rebuilds the rows) or, empty, passes on.
func viewerHandleKey(v *containers.GridDetailView, ev *tcell.EventKey, refreshCell int, applyFilter func()) bool {
	if v.OverlayActive() {
		return v.HandleKey(ev)
	}
	if ev.Key() == tcell.KeyF5 {
		v.Tools.RunCell(refreshCell)
		return true
	}
	if v.FieldFocused() && ev.Key() == tcell.KeyEscape {
		if v.Field.Value() == "" {
			return false
		}
		v.Field.SetValue("")
		applyFilter()
		return true
	}
	return v.HandleKey(ev)
}

// exportRows asks for a file, under title and suggesting name, and writes a
// viewer's rows to it; render returns the text and how many rows it holds.
func (a *App) exportRows(title, name string, render func() (text string, n int)) {
	a.fileDialog().ShowSave(title, name, func(path string) {
		// Rendered on the UI goroutine, with only the write off it: a viewer's filter
		// may reuse its rows' backing array, so a slice snapshot would be rewritten
		// under the goroutine by the next filter keystroke.
		text, n := render()
		a.safego("exporting a log", func() {
			// On the UI goroutine this would freeze the app: a big log to a network path
			// takes seconds.
			err := fileutil.WriteAtomic(path, []byte(text), 0o644)
			a.postAndWake(func() {
				if err != nil {
					a.setStatus(fmt.Sprintf("Export failed: %v", err))
					return
				}
				a.setStatus(fmt.Sprintf("Exported %d entries to %s", n, path))
			})
		})
		a.setStatus(fmt.Sprintf("Exporting %d entries to %s...", n, path))
	})
}
