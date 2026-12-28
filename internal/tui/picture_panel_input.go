package tui

import (
	"fmt"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gokit/fileutil"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

// picture_panel_input.go is PicturePanel's toolbar, keys, mouse and Save.

// Cell IDs the keys run, so a key follows its command wherever the cell is.
const (
	picIDFit          = "fit"
	picIDActual       = "actual"
	picIDZoomIn       = "zoom-in"
	picIDZoomOut      = "zoom-out"
	picIDMode         = "mode"
	picIDBrighter     = "brighter"
	picIDDarker       = "darker"
	picIDMoreContrast = "more-contrast"
	picIDLessContrast = "less-contrast"
	picIDResetTone    = "reset-tone"
)

// buildTools defines the toolbar, in picTool* order.
func (pp *PicturePanel) buildTools() {
	pp.tools.Cells = []controls.ToolCell{
		{ID: picIDFit, Label: "Fit", Action: func() { pp.setZoom(0) }},
		{ID: picIDActual, Label: "1:1", Action: pp.zoomActual},
		{ID: picIDZoomIn, Label: "Zoom +", Action: func() { pp.zoomBy(1) }},
		{ID: picIDZoomOut, Label: "Zoom -", Action: func() { pp.zoomBy(-1) }},
		{ID: picIDMode, Action: pp.toggleMode},
		{ID: picIDBrighter, Label: "Bright +", Action: func() { pp.adjustTone(1, 0) }},
		{ID: picIDDarker, Label: "Bright -", Action: func() { pp.adjustTone(-1, 0) }},
		{ID: picIDMoreContrast, Label: "Contrast +", Action: func() { pp.adjustTone(0, 1) }},
		{ID: picIDLessContrast, Label: "Contrast -", Action: func() { pp.adjustTone(0, -1) }},
		{ID: picIDResetTone, Label: "Reset", Action: pp.resetTone},
		{Label: "Save As...", Action: func() { pp.app.savePicturePanel(pp, true) }},
	}
	pp.tools.Disabled, pp.tools.Reason, pp.tools.Status = pp.toolDisabled, pp.toolReason, pp.app.setStatus
	pp.refreshToolLabels()
}

// refreshToolLabels names the mode the Mode cell is in, and marks Fit while
// fitting.
func (pp *PicturePanel) refreshToolLabels() {
	label := "Mode: Sextant"
	if pp.ascii {
		label = "Mode: ASCII"
	}
	pp.tools.Cells[picToolMode].Label = label
	pp.tools.Cells[picToolFit].Selected = !pp.zoomed()
}

// toolDisabled reports whether cell i is inert: every cell needs a decoded
// picture except the mode switch, which is a preference, and Reset needs a
// tone to undo.
func (pp *PicturePanel) toolDisabled(i int) bool {
	switch {
	case i == picToolMode:
		return false
	case !pp.ready():
		return true
	}
	return i == picToolResetTone && !pp.toned()
}

// toolReason says why a cell is withheld.
func (pp *PicturePanel) toolReason(i int) string {
	switch {
	case !pp.toolDisabled(i) || pp.loading:
		return ""
	case !pp.ready():
		return "no picture decoded"
	}
	return "brightness and contrast are the picture's own"
}

// HandleKey: + / - zoom, b / B brighter / darker, c / C more / less contrast,
// r resets both, 0 or f fits, 1 shows actual size, m switches mode,
// arrows / PgUp / PgDn / Home / End pan a zoomed picture.
func (pp *PicturePanel) HandleKey(ev *tcell.EventKey) bool {
	// The scroll keys are claimed even when nothing moves (the view keeps
	// them, as it always has).
	if bound, _ := pp.viewport().ScrollKey(ev, 2); bound {
		return true
	}
	switch ev.Key() {
	case tcell.KeyRune:
		if ev.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) != 0 {
			return false
		}
		switch ev.Str() {
		case "+", "=":
			pp.tools.RunID(picIDZoomIn)
		case "-", "_":
			pp.tools.RunID(picIDZoomOut)
		case "0", "f", "F":
			pp.tools.RunID(picIDFit)
		case "1":
			pp.tools.RunID(picIDActual)
		case "m", "M":
			pp.tools.RunID(picIDMode)
		case "b":
			pp.tools.RunID(picIDBrighter)
		case "B":
			pp.tools.RunID(picIDDarker)
		case "c":
			pp.tools.RunID(picIDMoreContrast)
		case "C":
			pp.tools.RunID(picIDLessContrast)
		case "r", "R":
			pp.tools.RunID(picIDResetTone)
		default:
			return false
		}
	default:
		return false
	}
	return true
}

// HandleMouse routes through the toolbar/view regions (ReportRegions), which
// keep a held gesture with the region that took its press. A press on the
// title row is the panel's and goes no further.
func (pp *PicturePanel) HandleMouse(ev *tcell.EventMouse) bool {
	if pp.regions.HandleMouse(ev) {
		return true
	}
	mx, my := ev.Position()
	return ev.Buttons() == tcell.Button1 && pp.frame.Bounds().Contains(mx, my)
}

// handleViewMouse is the view region's mouse: the wheel scrolls (Shift or a
// horizontal wheel sideways), the scrollbars drag, and a Button1 drag pans.
// ReportRegions gives it the press and then the held repeats.
func (pp *PicturePanel) handleViewMouse(ev *tcell.EventMouse) bool {
	mx, my := ev.Position()
	if ev.Buttons() == tcell.ButtonNone {
		bars := pp.vp.Release()
		held := pp.dragging || bars
		pp.dragging = false
		return held
	}
	// Three rows a tick, six columns sideways (Shift turns the wheel too).
	if wheel, _ := pp.viewport().Wheel(ev, 6, 3); wheel {
		return true
	}
	if ev.Buttons() != tcell.Button1 {
		return false
	}
	switch {
	case pp.vp.Dragging():
		// The bar latched on the press keeps the drag (core.Viewport).
		pp.viewport().HandleScrollbars(ev, false)
	case pp.dragging:
		if pp.art != nil {
			// Grab-and-drag: the picture follows the pointer.
			pp.scrollBy(pp.dragFrom[0]-mx, pp.dragFrom[1]-my)
			pp.dragFrom = [2]int{mx, my}
		}
	case pp.zoomed() && pp.art != nil && pp.viewport().HandleScrollbars(ev, true):
		// The bars are drawn only while zoomed (picture_panel_draw.go).
	default:
		pp.dragging = true
		pp.dragFrom = [2]int{mx, my}
	}
	return true
}

// savePicturePanel runs File > Save / Save As... for a picture panel, writing
// the cell's original bytes — not the rendering — under the format's
// extension. A second Save goes back to the file the first one wrote.
func (a *App) savePicturePanel(pp *PicturePanel, saveAs bool) {
	if len(pp.data) == 0 {
		a.setStatus("No picture to save")
		return
	}
	data := pp.data
	write := func(path string) {
		if err := fileutil.WriteAtomic(path, data, 0o644); err != nil {
			a.setStatus(fmt.Sprintf("Save failed: %v", err))
			return
		}
		pp.filePath = path
		a.setStatus("Saved " + path)
	}
	if !saveAs && pp.filePath != "" {
		write(pp.filePath)
		return
	}
	initial := pp.filePath
	if initial == "" {
		initial = core.SafeFileName(pp.title)
		if ext := pictureExt(pp.format); len(initial) < len(ext) || initial[len(initial)-len(ext):] != ext {
			initial += ext
		}
	}
	a.chooseSaveFile("Save Picture", initial, func(path string) {
		if !a.refuseSaveOverOpenFile(path, pp) {
			write(path)
		}
	}, nil)
}
