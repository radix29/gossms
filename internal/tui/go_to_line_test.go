package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/dialogs"
)

var ctrlG = tcell.NewEventKey(tcell.KeyCtrlG, "", tcell.ModCtrl)

func newGoToLineTestApp(t *testing.T) *App {
	t.Helper()
	a := newKeyTestApp(t)
	installDialog(a, dialogs.NewPromptDialog())
	return a
}

// Ctrl+G from Object Explorer, with the results holding the panel's focus:
// the caret moves and the keyboard follows it into the editor.
func TestGoToLineMovesTheCaretAndFocusesTheEditor(t *testing.T) {
	a := newGoToLineTestApp(t)
	a.newQueryPanel()
	qp := a.activeQueryPanel()
	qp.editor.SetText("a\nb\nc\nd")
	qp.editor.SelectRange(1, 0, 1, 1)
	qp.setResultsFocused(true)
	a.focusExplorer()

	a.handleKey(ctrlG)
	if got := a.promptDialog().Value(); !a.promptDialog().Visible() || got != "2" {
		t.Fatalf("prompt visible %v with %q, want the caret's line 2", a.promptDialog().Visible(), got)
	}
	answerPrompt(t, a, "4")

	if row, col := qp.editor.CursorPos(); row != 3 || col != 0 {
		t.Errorf("caret at %d:%d, want 3:0", row, col)
	}
	if qp.editor.HasSelection() {
		t.Error("the old selection survived")
	}
	if !a.panels.Focused() || qp.resultsFocused || !qp.editor.Focused() {
		t.Errorf("panels focused %v, results %v, editor %v; want the editor to have the keyboard",
			a.panels.Focused(), qp.resultsFocused, qp.editor.Focused())
	}
}

func TestGoToLineRefusesALineOutsideTheText(t *testing.T) {
	for _, v := range []string{"0", "4", "-1", "x", "99999999999999999999"} {
		a := newGoToLineTestApp(t)
		a.newQueryPanel()
		qp := a.activeQueryPanel()
		qp.editor.SetText("a\nb\nc")
		qp.editor.GoToLine(1)

		a.handleKey(ctrlG)
		answerPrompt(t, a, v)
		if !a.promptDialog().Visible() {
			t.Errorf("%q: the prompt closed", v)
		}
		if row, _ := qp.editor.CursorPos(); row != 1 {
			t.Errorf("%q: caret moved to row %d", v, row)
		}
	}
}

func TestGoToLineNeedsAQueryPanel(t *testing.T) {
	a := newGoToLineTestApp(t)
	a.handleKey(ctrlG)
	if a.promptDialog().Visible() {
		t.Fatal("the prompt opened with no query panel")
	}
	if !strings.Contains(a.statusText, "not available") {
		t.Errorf("status = %q, want the greyed item's report", a.statusText)
	}
}
