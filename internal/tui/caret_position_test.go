package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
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

func TestStatusBarFollowsTheActiveQuery(t *testing.T) {
	a, s := newStatusTestApp(t, 140, 25)
	firstIndex := a.panels.Count()
	first, _ := hostedSessionPanelOn(t, a, true, 0)
	first.profile, first.database = "Fabric", "Warehouse"
	second, _ := hostedSessionPanel(t, a, 0)
	second.conn.Opts.Server, second.database = "sqlserver", "HealthClinic"
	a.panels.AddPanel(NewQueryPanel(a, "Disconnected"))
	a.panels.AddPanel(NewDetailBrowser("Details"))
	a.jumpToPanel(firstIndex)
	a.focusPanels()

	const message = "Query failed: previous error"
	a.setStatus(message)
	next := tcell.NewEventKey(tcell.KeyRight, "", tcell.ModCtrl|tcell.ModShift)
	for _, want := range []string{
		"Query: Fabric / Warehouse",
		"Query: sqlserver / HealthClinic",
		"Query: Not connected",
		"",
	} {
		a.draw()
		got := strings.TrimSpace(s.Row(a.statusRect.Y))
		if want == "" {
			if got != message {
				t.Errorf("non-query tab: status %q, want only %q", got, message)
			}
		} else if !strings.HasPrefix(got, want+"  |  "+message) {
			t.Errorf("status %q, want %q followed by the unchanged message", got, want)
		}
		a.handleKey(next)
	}
}

func TestStatusBarPrioritizesTheMessageWhenSpaceIsTight(t *testing.T) {
	a, s := newStatusTestApp(t, 30, 25)
	qp, _ := hostedSessionPanel(t, a, 0)
	qp.profile, qp.database = "SqlServer", "HealthClinic"
	a.jumpToPanel(a.panels.Count() - 1)

	for _, tc := range []struct {
		width         int
		message, want string
	}{
		{30, "Query failed: divide by zero", "Query failed: divide by zero"},
		{30, "", "Query: SqlServer"},
		{100, "Query failed: divide by zero", "Query: SqlServer / HealthClinic  |  Query failed: divide by zero"},
	} {
		s.SetSize(tc.width, 25)
		a.layoutAll()
		a.setStatus(tc.message)
		a.draw()
		if got := strings.TrimSpace(s.Row(a.statusRect.Y)); !strings.HasPrefix(got, tc.want) {
			t.Errorf("%d columns: status %q, want it to start with %q", tc.width, got, tc.want)
		}
	}
}
