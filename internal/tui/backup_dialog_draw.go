package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/widgets"
)

// Draw renders whichever mode the dialog is in.
func (d *BackupDialog) Draw(s tcell.Screen) {
	if !d.Visible() {
		return
	}
	if d.mode == backupModeProgress {
		d.DrawBase(s)
		d.drawProgress(s)
		return
	}
	d.FormDialog.DrawContent(s)
	d.drawStatus(s)
	d.FormDialog.DrawOverlay(s)
}

// drawStatus uses the form's reserved footer rows above the separator.
func (d *BackupDialog) drawStatus(s tcell.Screen) {
	frame := widgets.StateFrame{Text: "Status: " + d.status}
	if d.statusErr {
		frame.Severity = widgets.StateError
	}
	inner := d.InnerRect()
	height := min(max(0, d.FooterRows), max(0, d.ButtonRowY()-1-inner.Y))
	region := widgets.StateRegion{
		Rect: core.Rect{X: inner.X + 1, Y: d.ButtonRowY() - 1 - height, W: inner.W - 2, H: height},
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
