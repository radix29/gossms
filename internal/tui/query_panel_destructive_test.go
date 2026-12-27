package tui

import (
	"strings"
	"testing"
)

// destructivePanel is a connected query window with the option on and text in
// its editor.
func destructivePanel(t *testing.T, text string) (*App, *QueryPanel, *gFake) {
	t.Helper()
	a := newTestApp()
	a.cfg.ConfirmDestructive = true
	qp, inst := hostedSessionPanel(t, a, 0)
	qp.editor.SetText(text)
	return a, qp, inst
}

// sentScript reports whether a run sent text: a session's scripts are recorded
// as reads, so sentStatement does not see them.
func sentScript(inst *gFake, text string) bool { return len(inst.Reads(text)) > 0 }

func TestDestructiveQuestionDefaultsToNo(t *testing.T) {
	a, qp, inst := destructivePanel(t, "SELECT 1\nDELETE dbo.t\nUSE other\nDROP TABLE [a\nb]")
	qp.Execute()
	if !a.confirmDialog().Visible() || qp.executing {
		t.Fatalf("visible = %v, executing = %v, want the question before the run", a.confirmDialog().Visible(), qp.executing)
	}
	msg := a.confirmDialog().Message()
	for _, want := range []string{"Line 2: DELETE dbo.t (no WHERE)\n", "Line 4: DROP TABLE [a b]\n",
		"Server: fake\n", "Database: master (the script changes it with USE)"} {
		if !strings.Contains(msg, want) {
			t.Errorf("question = %q, want %q in it", msg, want)
		}
	}
	answer(a, 0) // Enter straight through
	if qp.executing || sentScript(inst, "DELETE") {
		t.Error("Enter on the opening question ran the script")
	}
}

// Yes runs the text asked about, whatever the editor holds by then.
func TestDestructiveYesRunsTheCapturedText(t *testing.T) {
	a, qp, inst := destructivePanel(t, "DELETE dbo.t")
	qp.Execute()
	qp.editor.SetText("DROP TABLE dbo.other")
	answer(a, 1)
	drainUntil(t, a, func() bool { return !qp.executing && qp.result != nil }, "the run to finish")
	if !sentScript(inst, "DELETE dbo.t") || sentScript(inst, "DROP TABLE") {
		t.Errorf("statements = %q, want only the captured DELETE", inst.Reads(""))
	}
}

func TestDestructiveYesRechecksThePanel(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(*QueryPanel)
		status string
	}{
		{"disconnected", func(qp *QueryPanel) { qp.closeConnection() }, "onnect"},
		{"running", func(qp *QueryPanel) { qp.executing = true }, "already executing"},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, qp, inst := destructivePanel(t, "DELETE dbo.t")
			qp.Execute()
			c.change(qp)
			answer(a, 1)
			if sentScript(inst, "DELETE") || qp.result != nil {
				t.Error("the script ran")
			}
			if !strings.Contains(a.statusText, c.status) {
				t.Errorf("status = %q, want %q in it", a.statusText, c.status)
			}
		})
	}
}

// Nothing is asked with the option off (the default) or for a harmless script.
func TestDestructiveNotAsked(t *testing.T) {
	for _, c := range []struct {
		on   bool
		text string
	}{{false, "DELETE dbo.t"}, {true, "DELETE dbo.t WHERE id = 1"}} {
		a, qp, _ := destructivePanel(t, c.text)
		a.cfg.ConfirmDestructive = c.on
		qp.Execute()
		if a.confirmDialog().Visible() || !qp.executing {
			t.Errorf("option %v, %q: visible = %v, executing = %v, want it run unasked", c.on, c.text, a.confirmDialog().Visible(), qp.executing)
		}
		drainUntil(t, a, func() bool { return !qp.executing }, "the run to finish")
	}
}

// A selection's lines are the editor's, and only a few statements are named.
func TestDestructiveQuestionNumbersTheSelection(t *testing.T) {
	a, qp, _ := destructivePanel(t, "")
	qp.runQuery(strings.Repeat("DELETE t\n", 7), 10)
	msg := a.confirmDialog().Message()
	if !strings.Contains(msg, "Line 11: DELETE t") || strings.Contains(msg, "Line 16:") || !strings.Contains(msg, "and 2 more") {
		t.Errorf("question = %q, want lines 11 to 15 and 2 more", msg)
	}
}

func TestOptionsConfirmDestructive(t *testing.T) {
	scratchConfigHome(t)
	a := newTestApp()
	d := withScreen(NewOptionsDialog(a), a.screen)
	d.Show()
	if d.cbDestructive.Checked() {
		t.Fatal("a fresh config shows the confirmation on")
	}
	d.cbDestructive.SetChecked(true)
	d.apply()
	if !a.cfg.ConfirmDestructive {
		t.Error("checking the box left ConfirmDestructive false")
	}
	d.Show()
	if !d.cbDestructive.Checked() {
		t.Error("the reopened dialog shows the box unchecked")
	}
}
