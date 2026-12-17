package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
)

// log_viewer_draw.go renders the Log File Viewer panel: the toolbar row, the
// entry grid, the splitter, and the details pane.

// Draw renders the panel (Panel interface).
func (lv *LogViewer) Draw(s tcell.Screen) {
	lv.DrawContent(s)
	lv.DrawOverlay(s)
}

func (lv *LogViewer) DrawContent(s tcell.Screen) {
	// Both selectors are labelled with what they point at, so labels change
	// without a resize, and a rect laid out for the old label would let the next
	// button overpaint its tail. Relaying out here is a few width measurements.
	lv.refreshToolLabels()
	lv.GridDetailView.DrawContent(s)
}

// detailLines renders one entry into the details pane's lines, wrapped to w.
// InfoPane owns caching and the common draw/scroll line count.
func (lv *LogViewer) detailLines(row logRow, w int) []string {
	// Three columns, not one: the body is indented by two, so a narrower pane
	// leaves WrapText a width <= 0, which returns the paragraph unwrapped, and
	// DrawTextClipped then cuts it at the edge with no ellipsis.
	if w < 3 {
		return nil
	}
	e := row.entry
	lines := []string{
		"Date    " + formatSQLDate(e.Date),
		// The row's own file, not the selection's: with several merged this is the
		// only place a row names its file at full width.
		"Log     " + row.ref.Type.String() + " (" + lv.fileLabel(row.ref) + ")",
		"Source  " + e.Source(),
		"Message",
	}
	for _, para := range splitLogLines(e.Text) {
		for _, line := range core.WrapText(para, w-2) {
			lines = append(lines, "  "+line)
		}
	}
	return lines
}
