package tui

import (
	"context"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/loop"
	"github.com/radix29/tuikit/tuikittest"
)

func key(k tcell.Key) *tcell.EventKey { return tcell.NewEventKey(k, "", tcell.ModNone) }

// Backup's and Restore's button rows are a Tab stop past either end of the
// form's ring, as Connect's is (TestConnectTabReachesTheButtonRow): F1 used to
// be the only keyboard way to reach Script, Validate or OK.
func TestBackupAndRestoreTabReachTheButtonRow(t *testing.T) {
	quietLog(t)
	key := func(h interface{ HandleKey(*tcell.EventKey) bool }, k tcell.Key) {
		h.HandleKey(tcell.NewEventKey(k, "", tcell.ModNone))
	}

	a := newTestApp()
	a.setScreen(tuikittest.NewScreen(100, 40))
	b := withScreen(NewBackupDialog(a), a.screen)
	a.setScreen(nil)
	b.show(&db.ServerConn{}, "testdb")
	// Backtab from the first field: Tab past the last one would count the
	// greyed controls RingStep passes over.
	key(b, tcell.KeyBacktab)
	if !b.ButtonsFocused() || b.ButtonGroup().FocusedID() != "start" {
		t.Fatalf("Backup: Backtab from the first field: onButtons=%v button=%s", b.ButtonsFocused(), b.ButtonGroup().FocusedID())
	}
	key(b, tcell.KeyRight)
	key(b, tcell.KeyRight)
	if b.ButtonGroup().FocusedID() != "validate" {
		t.Errorf("Backup: Right twice reached button %s, want Validate", b.ButtonGroup().FocusedID())
	}
	key(b, tcell.KeyBacktab)
	if b.ButtonsFocused() || !b.cbCopyOnly.Focused() || b.ButtonGroup().FocusedID() != "start" {
		t.Errorf("Backup: Backtab off the row: field=%T button=%s", b.Form.FocusedField(), b.ButtonGroup().FocusedID())
	}
	key(b, tcell.KeyTab)
	key(b, tcell.KeyRight)
	key(b, tcell.KeyRight)
	key(b, tcell.KeyRight)
	key(b, tcell.KeyEnter) // Cancel
	if b.Visible() {
		t.Error("Backup: Enter on Cancel did not close the dialog")
	}

	a = newTestApp()
	a.setScreen(tuikittest.NewScreen(100, 40))
	r := withScreen(NewRestoreDialog(a), a.screen)
	a.setScreen(nil)
	r.show(&db.ServerConn{}, "testdb")
	key(r, tcell.KeyBacktab)
	if !r.ButtonsFocused() {
		t.Fatal("Restore: Backtab from the first field did not reach the button row")
	}
	if r.FocusedClipboardTarget() != nil {
		t.Error("Restore: a field still answers Copy/Paste while the buttons have focus")
	}
	// Files needs an analysed backup to open on; this is where it lands.
	r.enterFilesMode()
	if r.onFilesButtons() {
		t.Fatal("Restore: the Files view opened with focus on its button row")
	}
	// The Files view's own row, then Back to the form, into its fields.
	key(r, tcell.KeyBacktab)
	if !r.onFilesButtons() {
		t.Fatal("Restore Files: Backtab from the first field did not reach the button row")
	}
	key(r, tcell.KeyRight) // Back
	key(r, tcell.KeyEnter)
	if r.mode != restoreModeForm || r.ButtonsFocused() {
		t.Errorf("Restore: Back from the Files row: mode=%d onButtons=%v", r.mode, r.ButtonsFocused())
	}
}

func TestProgressCompletionRetiresTheSelectedCancelBeforeEnter(t *testing.T) {
	for _, restore := range []bool{false, true} {
		t.Run(map[bool]string{false: "backup", true: "restore"}[restore], func(t *testing.T) {
			var tasks loop.Tasks
			task, ctx := tasks.Start(context.Background(), "owned fixture")
			t.Cleanup(task.Cancel)
			var modal *dialogs.ModalDialog
			var input interface{ HandleKey(*tcell.EventKey) bool }
			if restore {
				d := NewRestoreDialog(nil)
				d.FormDialog.Show()
				d.showProgress(task, "DB", "backup.bak")
				modal, input = &d.ModalDialog, d
			} else {
				d := NewBackupDialog(nil)
				d.FormDialog.Show()
				d.showProgress(task, "DB", "Full", "backup.bak")
				modal, input = &d.ModalDialog, d
			}
			input.HandleKey(key(tcell.KeyRight))
			if modal.ButtonGroup().FocusedID() != "progress-cancel" {
				t.Fatal("fixture did not select the running task's actual Cancel")
			}
			task.Done = true
			input.HandleKey(key(tcell.KeyEnter))
			if modal.Visible() || ctx.Err() != nil {
				t.Fatal("completed task invoked its obsolete Cancel instead of Close")
			}
		})
	}
}
