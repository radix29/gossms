package tui

import (
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/controls/editor"
)

func TestEditorMenuHistoryRespectsReadOnlyAndRetainsHistory(t *testing.T) {
	for _, action := range []string{"undo", "redo"} {
		t.Run(action, func(t *testing.T) {
			a := newClipboardTestApp()
			qp := focusedQueryPanel(t, a)
			qp.editor.SetText("SELECT 1;")
			qp.editor.Paste("-- note\n")
			run := a.editorUndo
			want := "SELECT 1;"
			if action == "redo" {
				a.editorUndo()
				run = a.editorRedo
				want = "-- note\nSELECT 1;"
			}
			if a.activeClipboardTarget() != clipboardTarget(qp.editor) {
				t.Fatal("fixture did not route the Edit menu to the actual query editor")
			}
			qp.editor.SetReadOnly(true)
			before, version := qp.editor.Text(), qp.editor.Document().Version()
			run()
			if qp.editor.Text() != before || qp.editor.Document().Version() != version {
				t.Fatalf("Edit > %s changed the locked editor: %q -> %q", action, before, qp.editor.Text())
			}
			qp.editor.SetReadOnly(false)
			run()
			if got := qp.editor.Text(); got != want {
				t.Fatalf("Edit > %s after unlocking = %q, want %q", action, got, want)
			}
		})
	}
}

func TestEditorAppRoutingCannotCommitCompletionAfterReadOnlyTransition(t *testing.T) {
	a := newClipboardTestApp()
	a.menuBar = controls.NewMenuBar()
	qp := focusedQueryPanel(t, a)
	qp.editor.SetText("")
	qp.editor.SetCompletionProvider(func(editor.CompletionRequest) ([]editor.CompletionItem, int) {
		return []editor.CompletionItem{{Text: "Customers", Label: "Customers"}}, 0
	})
	for _, r := range "Cu" {
		a.handleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	if !qp.editor.OverlayActive() {
		t.Fatal("fixture did not open completion through actual App input routing")
	}
	qp.editor.SetReadOnly(true)
	before, version := qp.editor.Text(), qp.editor.Document().Version()
	a.handleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if qp.editor.Text() != before || qp.editor.Document().Version() != version {
		t.Fatalf("App Enter committed completion into a locked editor: %q -> %q", before, qp.editor.Text())
	}
	if qp.editor.OverlayActive() {
		t.Fatal("locked editor retained an active completion overlay")
	}
}
