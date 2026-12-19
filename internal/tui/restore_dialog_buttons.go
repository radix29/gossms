package tui

import (
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/widgets"
)

func (d *RestoreDialog) setModeButtons() {
	d.drag.Cancel()
	if d.mode != restoreModeForm {
		d.CancelMouseDrag()
		d.Form.Focus(false)
	}
	var actions []widgets.ButtonAction
	defaultID := widgets.ButtonID("analyze")
	cancel, leave := d.Hide, d.FocusForm
	switch d.mode {
	case restoreModeInspect:
		actions = []widgets.ButtonAction{
			{ID: "files", Label: "Files", Run: d.showFileLocations},
			{ID: "restore", Label: "Restore", Run: d.startRestore},
			{ID: "back", Label: "Back", Run: d.backToForm},
		}
		defaultID, cancel, leave = "files", d.backToForm, nil
	case restoreModeFiles:
		actions = []widgets.ButtonAction{
			{ID: "restore", Label: "Restore", Run: d.startRestore},
			{ID: "back", Label: "Back", Run: d.backToForm},
		}
		defaultID, cancel, leave = "restore", d.backToForm, d.moveFilesFocus
	case restoreModeProgress:
		d.SetButtonGroup(progressButtonGroup(d.task, "Cancel", d.Hide))
		return
	default:
		actions = []widgets.ButtonAction{
			{ID: "analyze", Label: "Analyze", Run: d.analyze},
			{ID: "files", Label: "Files", Run: d.showFileLocations},
			{ID: "script", Label: "Script", Run: d.script},
			{ID: "restore", Label: "Start Restore", Run: d.startRestore},
			{ID: "cancel", Label: "Cancel", Run: d.Hide},
		}
	}
	group := widgets.NewButtonGroup(actions)
	group.SetOptions(dialogs.ModalButtonOptions(defaultID, cancel, leave))
	d.SetButtonGroup(group)
}
