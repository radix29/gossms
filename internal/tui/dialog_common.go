package tui

import (
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/widgets"
)

// dialog_common.go holds the goSSMS-specific behaviours shared by the
// hand-rolled dialogs — the ones that lay out widgets directly and drive focus
// with a flat slice, rather than delegating to propsheet.Form's rows: Connect,
// Backup, Restore, Find/Replace and Log Search. The generic operations over
// that focus ring (focus and scroll movement, the button-row keyboard, the
// clipboard hit test, release forwarding) are tuikit's, in
// dialogs/focus_ring.go; what stays here needs a *Task or the App — the
// Backup/Restore progress button and the discard-changes confirmation.

// focusable is a dialog's focus-ring entry: any tuikit control that takes
// keyboard focus. Ask a ring entry for more through core's other control
// interfaces (core.Enabler, core.KeyHandler), not a switch over widget types.
type focusable = core.Focusable

func progressActions(task *Task, cancelLabel string, hide func()) []widgets.ButtonAction {
	label := "Hide"
	if task != nil && task.Done {
		label = "Close"
	}
	actions := []widgets.ButtonAction{{ID: "progress-dismiss", Label: label, Run: hide}}
	if task == nil || !task.Done {
		actions = append(actions, widgets.ButtonAction{
			ID: "progress-cancel", Label: cancelLabel, Run: func() {
				if task == nil || task.Done {
					hide()
				} else {
					task.Cancel()
				}
			},
		})
	}
	return actions
}

func progressButtonGroup(task *Task, cancelLabel string, hide func()) *widgets.ButtonGroup {
	group := widgets.NewButtonGroup(progressActions(task, cancelLabel, hide))
	group.SetOptions(dialogs.ModalButtonOptions("progress-dismiss", hide, nil))
	return group
}

func syncProgressButtons(modal *dialogs.ModalDialog, task *Task, cancelLabel string, hide func()) {
	group := modal.ButtonGroup()
	if group.DefaultID() != "progress-dismiss" {
		modal.SetButtonGroup(progressButtonGroup(task, cancelLabel, hide))
	} else if task != nil && task.Done && group.Len() != 1 {
		group.SetActions(progressActions(task, cancelLabel, hide))
	}
}

// confirmDiscardChanges asks before throwing away a property page's unsaved
// edits, running proceed only if the user agrees. Shared by PropDialog and
// newObjectDialog, which pass it to propsheet as the same callback.
func (a *App) confirmDiscardChanges(proceed func()) {
	a.confirmDialog().ShowConfirm("Discard Changes",
		"This page has unsaved changes. Discard them and refresh from the server?",
		func(confirmed bool) {
			if confirmed {
				proceed()
			}
		})
}
