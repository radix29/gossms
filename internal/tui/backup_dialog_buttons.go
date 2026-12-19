package tui

import (
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/widgets"
)

func (d *BackupDialog) setFormButtons() {
	group := widgets.NewButtonGroup([]widgets.ButtonAction{
		{ID: "start", Label: "Start Backup", Run: d.startBackup},
		{ID: "script", Label: "Script", Run: d.script},
		{ID: "validate", Label: "Validate", Run: d.validate},
		{ID: "cancel", Label: "Cancel", Run: d.Hide},
	})
	group.SetOptions(dialogs.ModalButtonOptions("start", d.Hide, d.FocusForm))
	d.SetButtonGroup(group)
}
