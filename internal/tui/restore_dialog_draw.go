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
	d.DrawBase(s)
	switch d.mode {
	case restoreModeInspect:
		d.drawInspect(s)
		return
	case restoreModeFiles:
		d.drawFiles(s)
		return
	case restoreModeProgress:
		d.drawProgress(s)
		return
	}
	d.layoutForm()

	labelStyle := theme.StyleDialog()
	inner := d.InnerRect()
	lx := inner.X + 1

	d.rbSource.Draw(s)
	if d.rbSource.Selected() == 0 {
		core.DrawText(s, lx, d.sourceLabelY, labelStyle, "Backup File:")
		d.fFile.Draw(s)
		d.btnBrowse.Draw(s)
	} else {
		d.ddHistDB.Draw(s)
		d.ddHistSet.Draw(s)
	}
	core.DrawText(s, lx, d.targetLabelY, labelStyle, "Target Database:")
	d.fTarget.Draw(s)
	d.rbRecovery.Draw(s)
	d.cbReplace.Draw(s)
	d.cbVerify.Draw(s)
	d.cbClose.Draw(s)
	if d.planPicked() {
		d.cbTail.Draw(s)
	}
	if d.rbRecovery.Selected() == recoverStandby {
		d.fStandby.Draw(s)
	}
	d.fStopAt.Draw(s)
	hx := d.fStopAt.InputX() + d.fStopAt.Width() + 3 // past both brackets and a gap
	core.DrawTextClipped(s, hx, d.fStopAt.Bounds().Y, inner.X+inner.W-1-hx,
		theme.StyleDialogDim(), stopAtHint)

	// Two lines: the form's last row (fStopAt) leaves that much room above the
	// separator.
	d.drawStatus(s, 2)
	d.DrawSeparator(s)
	d.DrawButtonGroup(s)

	// Overlays drawn last, over the widgets positioned below them.
	if d.rbSource.Selected() == 1 {
		d.ddHistDB.DrawOverlay(s)
		d.ddHistSet.DrawOverlay(s)
	}
}

func (d *RestoreDialog) layoutForm() {
	inner := d.InnerRect()
	lx := inner.X + 1
	row := inner.Y + 1
	d.rbSource.SetBounds(lx, row)
	row += d.rbSource.Height() + 1

	d.sourceLabelY = row
	if d.rbSource.Selected() == 0 {
		row++
		d.fFile.SetBounds(lx, row)
		d.btnBrowse.SetBounds(lx+d.fFile.Width()+3, row)
		row += 2
	} else {
		d.ddHistDB.SetBounds(lx, row)
		row++
		d.ddHistSet.SetBounds(lx, row)
		row += 2
	}

	d.targetLabelY = row
	row++
	d.fTarget.SetBounds(lx, row)
	row += 2
	// The checkboxes stand beside the recovery options, a row each, so the third
	// option and the two fields below fit without growing the dialog.
	d.rbRecovery.SetBounds(lx, row)
	// The tail-log box, a plan's only, takes the row under the radio's last option.
	for i, cb := range []interface{ SetBounds(x, y int) }{d.cbReplace, d.cbVerify, d.cbClose, d.cbTail} {
		cb.SetBounds(lx+restoreOptionsColX, row+1+i)
	}
	row += d.rbRecovery.Height() + 1
	d.fStandby.SetBounds(lx, row)
	row++
	d.fStopAt.SetBounds(lx, row)
}

// restoreOptionsColX is the checkbox column's offset from the form's left edge:
// past the widest recovery option, "(o) WITH NORECOVERY", with a gap.
const restoreOptionsColX = 22

// drawStatus reserves the mode's available rows above the separator.
func (d *RestoreDialog) drawStatus(s tcell.Screen, maxLines int) {
	frame := widgets.StateFrame{Text: "Status: " + d.status}
	if d.statusErr {
		frame.Severity = widgets.StateError
	}
	inner := d.InnerRect()
	region := widgets.StateRegion{
		Rect: core.Rect{X: inner.X + 1, Y: d.ButtonRowY() - 1 - maxLines, W: inner.W - 2, H: maxLines},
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
