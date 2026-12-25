package tui

import (
	"strings"
	"testing"
)

// The status bar's right end is the active editor's caret, and a long message
// is cut short of it rather than run through it.
func TestStatusBarShowsTheCaretPosition(t *testing.T) {
	a, s := newStatusTestApp(t, 100, 25)
	status := func() string {
		a.layoutAll()
		a.draw()
		return strings.TrimRight(s.Row(a.statusRect.Y), " ")
	}
	if got := status(); strings.Contains(got, "Ln ") {
		t.Errorf("no query panel: status %q shows a position", got)
	}

	a.newQueryPanel()
	qp := a.activeQueryPanel()
	qp.editor.SetText("SELECT 1\n界 x")
	a.setStatus("Ready")
	if got := status(); !strings.Contains(got, "Ready") || !strings.HasSuffix(got, "  Ln 1, Col 1") {
		t.Errorf("status %q, want the message and Ln 1, Col 1", got)
	}
	qp.editor.SelectRange(1, 2, 1, 2)
	a.setStatus(strings.Repeat("long ", 40))
	if got := status(); !strings.HasSuffix(got, "…  Ln 2, Col 4") {
		t.Errorf("status %q, want the message cut before Ln 2, Col 4", got)
	}

	s.SetSize(30, 25)
	if got := status(); strings.Contains(got, "Ln ") {
		t.Errorf("30 columns: status %q, want the message only", got)
	}
}
