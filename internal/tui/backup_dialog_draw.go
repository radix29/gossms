package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/widgets"
)

// Draw renders whichever mode the dialog is in.
func (d *BackupDialog) Draw(s tcell.Screen) {
	if !d.Visible() {
		return
	}
	d.DrawBase(s)
	if d.mode == backupModeProgress {
		d.drawProgress(s)
		return
	}
	d.layoutForm()

	labelStyle := theme.StyleDialog()
	inner := d.InnerRect()
	lx := inner.X + 1

	server := d.sc.Opts.Server
	core.DrawTextClipped(s, lx, d.serverRowY, inner.W-2, labelStyle, "Server:   "+server)
	d.ddDatabase.Draw(s)
	d.rbType.Draw(s)
	core.DrawText(s, lx, d.destLabelY, labelStyle, "Destination:")
	d.fDest.Draw(s)
	d.btnBrowse.Draw(s)
	d.ddCompress.Draw(s)
	d.cbVerify.Draw(s)
	d.cbChecksum.Draw(s)
	d.cbCopyOnly.Draw(s)

	d.drawStatus(s)
	d.DrawSeparator(s)
	d.DrawButtonGroup(s)

	// Drawn last so an open list isn't painted over by the widgets
	// positioned below it.
	d.ddDatabase.DrawOverlay(s)
	d.ddCompress.DrawOverlay(s)
}

func (d *BackupDialog) layoutForm() {
	inner := d.InnerRect()
	lx := inner.X + 1
	row := inner.Y + 1
	d.serverRowY = row
	row++
	d.ddDatabase.SetBounds(lx, row)
	row += 2
	d.rbType.SetBounds(lx, row)
	row += d.rbType.Height() + 1
	d.destLabelY = row
	row++
	d.fDest.SetBounds(lx, row)
	d.btnBrowse.SetBounds(lx+d.fDest.Width()+3, row)
	row += 2
	d.ddCompress.SetBounds(lx, row)
	row++
	d.cbVerify.SetBounds(lx, row)
	row++
	d.cbChecksum.SetBounds(lx, row)
	row++
	d.cbCopyOnly.SetBounds(lx, row)
}

// drawStatus reserves the rows between the last field and the separator.
func (d *BackupDialog) drawStatus(s tcell.Screen) {
	frame := widgets.StateFrame{Text: "Status: " + d.status}
	if d.statusErr {
		frame.Severity = widgets.StateError
	}
	inner := d.InnerRect()
	top := d.cbCopyOnly.Bounds().Y + 1
	region := widgets.StateRegion{
		Rect: core.Rect{X: inner.X + 1, Y: top, W: inner.W - 2, H: d.ButtonRowY() - 1 - top},
		StateOptions: widgets.StateOptions{
			Frame: func() widgets.StateFrame { return frame },
			Wrap:  true, Bottom: true,
		},
	}
	region.Draw(s)
}

// drawProgress renders the progress view from the running/finished task.
func (d *BackupDialog) drawProgress(s tcell.Screen) {
	dialogs.DrawTaskProgress(s, d.InnerRect(), d.ButtonRowY()-1, d.task, dialogs.TaskProgressView{
		Header: []string{
			"Database : " + d.taskDB,
			"Type     : " + d.taskType,
			"Target   : " + d.taskDest,
		},
		ProgressLabel: true,
		Message:       taskProgressMessage("Backup"),
	})
	if d.task == nil {
		return
	}
	d.DrawSeparator(s)
	syncProgressButtons(&d.ModalDialog, d.task, "Cancel Backup", d.Hide)
	d.DrawButtonGroup(s)
}
