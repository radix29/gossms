package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
)

// dirtyPanel adds a query panel with unsaved editor content.
func dirtyPanel(a *App, title, text string) *QueryPanel {
	qp := NewQueryPanel(a, title)
	qp.editor.SetText(text)
	a.panels.AddPanel(qp)
	return qp
}

func esc() *tcell.EventKey { return tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone) }

// answer drives the open confirm dialog by tabbing to a button and pressing
// Enter — 0 Yes, 1 No, 2 Cancel.
func answer(a *App, button int) {
	for range button {
		a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	}
	a.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
}

// With nothing unsaved there's nothing to ask about, so Ctrl+Q still quits
// on the spot.
func TestRequestQuitWithNothingDirtyQuitsImmediately(t *testing.T) {
	a := newTestApp()
	NewQueryPanel(a, "Query 1") // never added, never dirtied

	if quitting := a.requestQuit(); !quitting {
		t.Error("requestQuit reported false with no dirty panels")
	}
	if !a.wake.Closed() {
		t.Error("app did not quit with no dirty panels")
	}
	if a.confirmDialog().Visible() {
		t.Error("prompted about nothing")
	}
}

// The bug: Ctrl+Q used to call quit() straight through, discarding every
// unsaved panel with no prompt at all, even though closing one panel has
// always asked.
func TestRequestQuitPromptsBeforeDiscardingUnsavedWork(t *testing.T) {
	a := newTestApp()
	dirtyPanel(a, "Query 1", "SELECT 1")

	if quitting := a.requestQuit(); quitting {
		t.Error("requestQuit reported true while a prompt is still pending")
	}
	if a.wake.Closed() {
		t.Fatal("app quit without asking about an unsaved query panel")
	}
	if !a.confirmDialog().Visible() {
		t.Fatal("no prompt shown for an unsaved query panel")
	}
}

func TestRequestQuitCancelledLeavesEverythingOpen(t *testing.T) {
	a := newTestApp()
	dirtyPanel(a, "Query 1", "SELECT 1")
	a.requestQuit()

	answer(a, 2) // Cancel

	if a.wake.Closed() {
		t.Error("app quit even though the prompt was cancelled")
	}
	if a.panels.Count() != 1 {
		t.Errorf("panel count after Cancel = %d, want 1 — Cancel closes nothing", a.panels.Count())
	}
	if a.confirmDialog().Visible() {
		t.Error("prompt still up after Cancel")
	}
}

// Escape is the reflex for dismissing a dialog, and it must not be read as
// "discard my work" — that's why Close Query and this prompt are three-way.
func TestRequestQuitEscapeIsCancelNotDiscard(t *testing.T) {
	a := newTestApp()
	dirtyPanel(a, "Query 1", "SELECT 1")
	a.requestQuit()

	a.confirmDialog().HandleKey(esc())

	if a.wake.Closed() {
		t.Error("Escape on the exit prompt quit and discarded the unsaved query")
	}
}

// Each dirty panel gets its own prompt, and the app only quits once the
// last one has been answered.
func TestRequestQuitAsksAboutEveryDirtyPanel(t *testing.T) {
	a := newTestApp()
	dirtyPanel(a, "Query 1", "SELECT 1")
	dirtyPanel(a, "Query 2", "SELECT 2")
	dirtyPanel(a, "Query 3", "SELECT 3")

	a.requestQuit()
	for i := range 3 {
		if !a.confirmDialog().Visible() {
			t.Fatalf("no prompt for dirty panel %d", i+1)
		}
		if a.wake.Closed() {
			t.Fatalf("quit after only %d of 3 prompts", i)
		}
		answer(a, 1) // No — don't save, but keep going
	}

	if !a.wake.Closed() {
		t.Error("app did not quit after every prompt was answered")
	}
}

// A clean panel between two dirty ones must not be asked about.
func TestQuitPromptSkipsSavedAndNonQueryPanels(t *testing.T) {
	a := newTestApp()
	d1 := dirtyPanel(a, "Query 1", "SELECT 1")
	clean := dirtyPanel(a, "Query 2", "SELECT 2")
	clean.markSaved() // as if it had just been saved
	d2 := dirtyPanel(a, "Query 3", "SELECT 3")
	a.panels.AddPanel(NewDetailBrowser("Object Explorer Details"))

	got := a.queryPanelsToAskBeforeQuit()
	if len(got) != 2 || got[0] != d1 || got[1] != d2 {
		t.Fatalf("queryPanelsToAskBeforeQuit() = %v, want exactly the two dirty query panels", got)
	}
}

// Ctrl+W's own prompt has the same shape and the same hazard: "No" here
// discards the panel, so Escape must cancel the close instead.
func TestCloseQueryEscapeKeepsThePanel(t *testing.T) {
	a := newTestApp()
	dirtyPanel(a, "Query 1", "SELECT 1")

	a.requestClosePanel(0)
	if !a.confirmDialog().Visible() {
		t.Fatal("no prompt shown when closing a dirty panel")
	}
	a.confirmDialog().HandleKey(esc())

	if a.panels.Count() != 1 {
		t.Error("Escape on the close prompt discarded the unsaved query")
	}
}

func TestCloseQueryNoStillDiscards(t *testing.T) {
	a := newTestApp()
	dirtyPanel(a, "Query 1", "SELECT 1")

	a.requestClosePanel(0)
	answer(a, 1) // No — don't save

	if a.panels.Count() != 0 {
		t.Error("answering No left the panel open")
	}
}

func TestCloseQueryCancelKeepsThePanel(t *testing.T) {
	a := newTestApp()
	dirtyPanel(a, "Query 1", "SELECT 1")

	a.requestClosePanel(0)
	answer(a, 2) // Cancel

	if a.panels.Count() != 1 {
		t.Error("Cancel closed the panel anyway")
	}
}

// A desktop save picker leaves the app usable, so a panel can be edited after
// the walk passed it or was started: quitting must ask about that too, and not
// again about changes already declined.
func TestQuitAsksAboutPanelsEditedDuringTheSave(t *testing.T) {
	a := newTestApp()
	declined := dirtyPanel(a, "Query 1", "SELECT 1")
	clean := dirtyPanel(a, "Query 2", "SELECT 2")
	clean.markSaved()
	dirtyPanel(a, "Query 3", "SELECT 3")

	a.requestQuit()
	answer(a, 1) // Query 1: No
	answer(a, 0) // Query 3: Yes, which asks where
	clean.editor.SetText("SELECT 2 -- edited")
	path := filepath.Join(t.TempDir(), "q.sql")
	a.fileDialog().Hide()
	a.fileDialog().OnChoose(path)

	if a.wake.Closed() || !a.confirmDialog().Visible() {
		t.Fatal("quit without asking about the panel edited during the save")
	}
	answer(a, 1) // Query 2: No
	if !a.wake.Closed() || !declined.Dirty() {
		t.Error("did not quit once every panel was answered")
	}
}

// The same for closing one panel: edits are saved with it, and a transaction
// opened meanwhile is asked about rather than rolled back.
func TestCloseAsksAboutATransactionOpenedDuringTheSave(t *testing.T) {
	a := newTestApp()
	qp, _ := hostedSessionPanel(t, a, 0)
	qp.editor.SetText("SELECT 1")
	a.requestClosePanel(0)
	answer(a, 0)
	qp.tranCount = 1
	a.fileDialog().Hide()
	a.fileDialog().OnChoose(filepath.Join(t.TempDir(), "q.sql"))
	if !a.panelHosted(qp) || !a.confirmDialog().Visible() {
		t.Error("closed a panel holding an open transaction without asking")
	}
}

// A transaction opened under the picker is asked about too, on a panel the walk
// had already dealt with or on the one being saved: quitting rolled it back
// without a word. Changes already declined are not asked about again.
func TestQuitAsksAboutATransactionOpenedDuringTheSave(t *testing.T) {
	for _, tc := range []struct {
		name  string
		first int // the answer for the panel's own unsaved changes, 0 Yes, 1 No
	}{
		{"panel being saved", 0},
		{"panel whose changes were declined", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			qp, inst := hostedSessionPanel(t, a, 0)
			qp.editor.SetText("SELECT 1")
			if tc.first == 1 {
				dirtyPanel(a, "Query 2", "SELECT 2")
			}
			a.requestQuit()
			answer(a, tc.first)
			if tc.first == 1 {
				answer(a, 0) // Query 2: Yes, which asks where
			}
			inst.tranCount.Store(1)
			qp.tranCount = 1
			a.fileDialog().Hide()
			a.fileDialog().OnChoose(filepath.Join(t.TempDir(), "q.sql"))

			if a.wake.Closed() || !a.confirmDialog().Visible() {
				t.Fatal("quit without asking about the transaction opened during the save")
			}
			if msg := a.confirmDialog().Message(); !strings.Contains(msg, "uncommitted transactions in "+qp.Title()) {
				t.Fatalf("prompt = %q, want the transaction asked about", msg)
			}
			answer(a, 0)
			drainUntil(t, a, func() bool { return a.wake.Closed() || a.confirmDialog().Visible() }, "the commit")
			if !a.wake.Closed() {
				t.Errorf("asked again after the commit: %q", a.confirmDialog().Message())
			}
			if !sentStatement(inst, "COMMIT TRANSACTION") {
				t.Errorf("statements = %q, want the transaction committed before quitting", inst.Statements())
			}
		})
	}
}

// The same for a panel whose first transaction the walk had already ended.
func TestQuitAsksAboutASecondTransactionOpenedDuringTheSave(t *testing.T) {
	a := newTestApp()
	qp, inst := hostedSessionPanel(t, a, 1)
	qp.markSaved()
	dirtyPanel(a, "Query 2", "SELECT 2")
	a.requestQuit()
	answer(a, 0) // Query 1's transaction: commit
	drainUntil(t, a, func() bool { return !qp.executing }, "the first commit")
	answer(a, 0) // Query 2: Yes, which asks where
	inst.tranCount.Store(1)
	qp.tranCount = 1
	a.fileDialog().Hide()
	a.fileDialog().OnChoose(filepath.Join(t.TempDir(), "q.sql"))

	if a.wake.Closed() || !a.confirmDialog().Visible() {
		t.Fatal("quit without asking about the second transaction")
	}
	answer(a, 2) // Cancel
	if a.wake.Closed() || !qp.connected() || qp.tranCount != 1 {
		t.Error("Cancel did not keep the app and the transaction")
	}
}
