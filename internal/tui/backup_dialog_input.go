package tui

import "github.com/gdamore/tcell/v3"

func (d *BackupDialog) HandleKey(ev *tcell.EventKey) bool {
	if !d.Visible() {
		return false
	}
	if d.mode == backupModeProgress {
		return d.FormDialog.HandleKey(ev)
	}
	handled := d.FormDialog.HandleKey(ev)
	d.syncAutoDest()
	return handled
}

func (d *BackupDialog) HandleMouse(ev *tcell.EventMouse) bool {
	if !d.Visible() {
		return false
	}
	if d.mode == backupModeProgress {
		return d.FormDialog.HandleMouse(ev)
	}
	handled := d.FormDialog.HandleMouse(ev)
	d.syncAutoDest()
	return handled
}
