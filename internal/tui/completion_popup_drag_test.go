package tui

import (
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls/editor"
)

// A press outside the completion popup closes it and is still the start of a
// drag: gestureOverlay dropped the rest of it, so the first text selection or
// splitter drag after typing did nothing.
func TestPressDismissingCompletionStillDrags(t *testing.T) {
	setup := func(t *testing.T) (*App, *QueryPanel, func(x, y int, b tcell.ButtonMask)) {
		a, _ := newStatusTestApp(t, 180, 40)
		qp := NewQueryPanel(a, "Query")
		a.panels.SetActiveIndex(a.panels.AddPanel(qp))
		qp.setResult(newTestResult(1, false), false)
		a.focusPanels()
		qp.setResultsFocused(false)
		qp.editor.SetCompletionProvider(func(editor.CompletionRequest) ([]editor.CompletionItem, int) {
			return []editor.CompletionItem{{Text: "select", Label: "select"}, {Text: "set", Label: "set"}}, 0
		})
		qp.editor.SetText("\n0123456789012345678901234567890123456789")
		a.draw()
		a.handleKey(tcell.NewEventKey(tcell.KeyRune, "s", tcell.ModNone))
		a.draw()
		if !qp.editor.OverlayActive() {
			t.Fatal("setup: no completion popup")
		}
		return a, qp, func(x, y int, b tcell.ButtonMask) {
			a.handleMouse(tcell.NewEventMouse(x, y, b, tcell.ModNone))
			a.draw()
		}
	}

	t.Run("text", func(t *testing.T) {
		_, qp, mouse := setup(t)
		r := qp.editor.Bounds()
		x, y := r.X+30, r.Y+1
		mouse(x, y, tcell.Button1)
		mouse(x+2, y, tcell.Button1)
		mouse(x+5, y, tcell.Button1)
		mouse(x+5, y, tcell.ButtonNone)
		if got := qp.editor.SelectedText(); len(got) != 5 || qp.editor.OverlayActive() {
			t.Errorf("selected %q (popup open %v), want the 5 characters dragged over", got, qp.editor.OverlayActive())
		}
	})
	t.Run("splitter", func(t *testing.T) {
		_, qp, mouse := setup(t)
		r := qp.splitter.FirstRect()
		mouse(r.X+20, r.Bottom(), tcell.Button1)
		mouse(r.X+20, r.Bottom()+4, tcell.Button1)
		mouse(r.X+20, r.Bottom()+4, tcell.ButtonNone)
		if got := qp.splitter.FirstRect().H; got != r.H+4 {
			t.Errorf("editor height %d, want %d", got, r.H+4)
		}
	})
	t.Run("item double-click", func(t *testing.T) {
		a, qp, mouse := setup(t)
		r := qp.editor.Bounds()
		x, y := r.X+7, r.Y+2 // "set", under the token on row 0
		mouse(x, y, tcell.Button1)
		mouse(x, y, tcell.ButtonNone)
		mouse(x, y, tcell.Button1) // commits, closing the popup
		mouse(x+4, y+1, tcell.Button1)
		mouse(x+4, y+1, tcell.ButtonNone)
		if row, col := qp.editor.CursorPos(); row != 0 || col != 3 || qp.editor.HasSelection() || a.panels.OverlayActive() {
			t.Errorf("caret %d,%d, selection %q: the held double-click moved on into the text", row, col, qp.editor.SelectedText())
		}
	})
}
