package tui

import (
	"fmt"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/widgets"
)

// Draw renders whichever mode the dialog is in.
func (d *RestoreDialog) Draw(s tcell.Screen) {
	if !d.Visible() {
		return
	}
	switch d.mode {
	case restoreModeInspect:
		d.DrawBase(s)
		d.drawInspect(s)
		return
	case restoreModeFiles:
		d.DrawBase(s)
		d.drawFiles(s)
		return
	case restoreModeProgress:
		d.DrawBase(s)
		d.drawProgress(s)
		return
	}
	d.FormDialog.DrawContent(s)
	d.drawStatus(s, 2)
	d.FormDialog.DrawOverlay(s)
}

// drawStatus reserves the mode's available rows above the separator.
func (d *RestoreDialog) drawStatus(s tcell.Screen, maxLines int) {
	frame := widgets.StateFrame{Text: "Status: " + d.status}
	if d.statusErr {
		frame.Severity = widgets.StateError
	}
	inner := d.InnerRect()
	height := min(max(0, maxLines), max(0, d.ButtonRowY()-1-inner.Y))
	region := widgets.StateRegion{
		Rect: core.Rect{X: inner.X + 1, Y: d.ButtonRowY() - 1 - height, W: inner.W - 2, H: height},
		StateOptions: widgets.StateOptions{
			Frame: func() widgets.StateFrame { return frame },
			Wrap:  true, Bottom: true,
		},
	}
	region.Draw(s)
}

// drawInspect renders the Backup Information view: the selected backup set's
// header fields plus the files it contains.
func (d *RestoreDialog) drawInspect(s tcell.Screen) {
	defer d.DrawButtonGroup(s)
	defer d.DrawSeparator(s)
	labelStyle := theme.StyleDialog()
	dimStyle := theme.StyleDialogDim()
	inner := d.InnerRect()
	lx := inner.X + 1
	w := inner.W - 2
	h := d.selectedHeader()

	row := inner.Y + 1
	core.DrawTextClipped(s, lx, row, w, labelStyle, "File: "+sourceLabel(d.inspectDevs))
	row += 2

	if h == nil {
		core.DrawTextClipped(s, lx, row, w, dimStyle, "No backup sets on this device.")
		return
	}

	size := core.FormatBytes(h.BackupSize)
	if h.Compressed && h.CompressedSize > 0 {
		size += "  (compressed: " + core.FormatBytes(h.CompressedSize) + ")"
	}
	lines := []string{
		"Database      : " + h.DatabaseName,
		"Backup Type   : " + backupSetLabel(h.SetType),
		"Backup Date   : " + formatSQLDate(h.BackupFinish),
		"SQL Version   : " + sqlServerProductName(h.SoftwareVersionMajor),
		"Size          : " + size,
		"Compressed    : " + yesNo(h.Compressed),
		"Checksum      : " + yesNo(h.HasChecksums),
	}
	var metadata core.LinePane
	metadata.Draw(s, core.Rect{
		X: inner.X, Y: row, W: inner.W,
		H: min(len(lines), max(0, d.ButtonRowY()-2-row)),
	}, labelStyle, lines, nil)
	row += len(lines)
	if row >= d.ButtonRowY()-2 {
		return
	}
	if len(d.headers) > 1 {
		core.DrawTextClipped(s, lx, row, w, dimStyle,
			fmt.Sprintf("Backup set %d of %d  (←/→ to change — the restore uses the one shown)",
				d.headerIdx+1, len(d.headers)))
	}
	row += 2

	row = dialogs.DrawSectionHeading(s, lx, row, w, "Files Included")
	files := make([]string, len(d.files))
	for i, f := range d.files {
		group := f.FileGroupName
		if f.Type == gosmo.BackupFileLog {
			group = "LOG"
		}
		files[i] = core.PadRight(f.LogicalName, 28) + " " + core.PadRight(group, 12) + " " + core.PadLeft(core.FormatBytes(f.Size), 10)
	}
	pane := core.LinePane{Omitted: func(count int) (string, tcell.Style) {
		return fmt.Sprintf("... and %d more", count), theme.StyleDialogDim()
	}}
	pane.Draw(s, core.Rect{X: inner.X, Y: row, W: inner.W, H: d.ButtonRowY() - 2 - row}, labelStyle, files, nil)
}

// drawProgress renders the progress view from the running/finished task.
func (d *RestoreDialog) drawProgress(s tcell.Screen) {
	dialogs.DrawTaskProgress(s, d.InnerRect(), d.ButtonRowY()-1, d.task, dialogs.TaskProgressView{
		Header: []string{
			"Database : " + d.taskTarget,
			"Source   : " + d.taskSource,
		},
		Message: taskProgressMessage("Restore"),
	})
	if d.task == nil {
		return
	}
	d.DrawSeparator(s)
	syncProgressButtons(&d.ModalDialog, d.task, "Cancel", d.Hide)
	d.DrawButtonGroup(s)
}
