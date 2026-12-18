package tui

import "github.com/gdamore/tcell/v3"

func (d *BackupDialog) HandleKey(ev *tcell.EventKey) bool {
	if !d.Visible() {
		return false
	}
	if d.mode == backupModeProgress {
		syncProgressButtons(&d.ModalDialog, d.task, "Cancel Backup", d.Hide)
		return d.ButtonGroup().HandleKey(ev)
	}
	handled := d.FormDialog.HandleKey(ev)
	d.syncAutoDest()
	return handled
}

func (d *BackupDialog) HandleMouse(ev *tcell.EventMouse) bool {
	if !d.Visible() {
		return false
	}
	if d.mode == backupModeForm {
		handled := d.FormDialog.HandleMouse(ev)
		d.syncAutoDest()
		return handled
	}
	if ev.Buttons() == tcell.ButtonNone {
		d.FormDialog.HandleMouse(ev)
	}
	if !d.ConsumeOutsideClick(ev) {
		syncProgressButtons(&d.ModalDialog, d.task, "Cancel Backup", d.Hide)
		d.HandleButtonGroupMouse(ev)
	}
	return true
}
