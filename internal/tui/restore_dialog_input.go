package tui

import "github.com/gdamore/tcell/v3"

func (d *RestoreDialog) HandleKey(ev *tcell.EventKey) bool {
	if !d.Visible() {
		return false
	}
	switch d.mode {
	case restoreModeProgress:
		syncProgressButtons(&d.ModalDialog, d.task, "Cancel", d.Hide)
		return d.ButtonGroup().HandleKey(ev)
	case restoreModeFiles:
		return d.handleFilesKey(ev)
	case restoreModeInspect:
		switch ev.Key() {
		case tcell.KeyLeft:
			d.selectHeader(d.headerIdx - 1)
		case tcell.KeyRight:
			d.selectHeader(d.headerIdx + 1)
		default:
			return d.ButtonGroup().HandleKey(ev)
		}
		return true
	}
	handled := d.FormDialog.HandleKey(ev)
	d.syncSourceState()
	return handled
}

func (d *RestoreDialog) HandleMouse(ev *tcell.EventMouse) bool {
	if !d.Visible() {
		return false
	}
	d.drag.Release(ev)
	if d.mode == restoreModeForm {
		if d.drag.Field() != nil {
			return true
		}
		handled := d.FormDialog.HandleMouse(ev)
		d.syncSourceState()
		return handled
	}
	d.TrackPress(ev)
	if ev.Buttons() == tcell.ButtonNone {
		d.FormDialog.HandleMouse(ev)
		d.rbReloc.HandleMouse(ev)
		d.btnDefLoc.HandleMouse(ev)
	}
	if d.ConsumeOutsideClick(ev) {
		return true
	}
	switch d.mode {
	case restoreModeProgress:
		syncProgressButtons(&d.ModalDialog, d.task, "Cancel", d.Hide)
		d.HandleButtonGroupMouse(ev)
	case restoreModeFiles:
		if ev.Buttons() == tcell.Button1 && d.drag.Replay(ev) {
			return true
		}
		return d.handleFilesMouse(ev)
	case restoreModeInspect:
		d.HandleButtonGroupMouse(ev)
	}
	return true
}
