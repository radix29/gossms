package tui

import (
	"path/filepath"
	"testing"

	"github.com/gdamore/tcell/v3"

	"github.com/radix29/gossms/internal/format"
)

// T-SQL's editing rules (completion, smart indent, the "--" comment,
// statement selection) apply only while the panel holds SQL, and follow the
// language both ways across Save As. A connected XML panel's "se" + Tab used to
// write "SELECT ", and Ctrl+/ commented <a/> as "-- <a/>".
func TestSQLEditingRulesFollowLanguage(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	a := qp.app
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	qp.SetBounds(0, 0, 80, 24)
	menus := a.buildMenus()
	dir := t.TempDir()

	check := func(t *testing.T, sql bool) {
		t.Helper()
		e := qp.editor
		pick := func(ifSQL, otherwise string) string {
			if sql {
				return ifSQL
			}
			return otherwise
		}

		e.SetText("")
		for _, r := range "se" {
			qp.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
		}
		if got := e.OverlayActive(); got != sql {
			t.Errorf("completion popup after \"se\" = %v, want %v", got, sql)
		}
		e.CloseCompletion()

		e.SetText("from")
		qp.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModNone))
		qp.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
		if got, want := e.Text(), pick("from\n    ", "from\n"); got != want {
			t.Errorf("Enter after \"from\" = %q, want %q", got, want)
		}

		e.SetText("<a/>")
		qp.HandleKey(tcell.NewEventKey(tcell.KeyRune, "/", tcell.ModCtrl))
		if got, want := e.Text(), pick("-- <a/>", "<a/>"); got != want {
			t.Errorf("Ctrl+/ = %q, want %q", got, want)
		}

		for name, ev := range map[string]*tcell.EventKey{
			"Ctrl+Enter":       tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModCtrl),
			"Ctrl+Enter (VTE)": tcell.NewEventKey(tcell.KeyCtrlJ, "", tcell.ModCtrl),
		} {
			e.SetText("SELECT 1")
			qp.HandleKey(ev)
			if got, want := e.SelectedText(), pick("SELECT 1", ""); got != want || e.Text() != "SELECT 1" {
				t.Errorf("%s: selected %q in %q, want %q and the text unchanged", name, got, e.Text(), want)
			}
		}

		e.SetText("SELECT 1")
		if got := e.OnBlockClick(0, 0); got != sql {
			t.Errorf("block click claimed = %v, want %v", got, sql)
		}

		// Selecting the line from its number is the editor's own, in any language.
		e.SetText("SELECT\n1")
		r := e.Bounds()
		// The press on the text first keeps this one from pairing with the last call's.
		for _, x := range []int{r.X + 10, r.X} {
			qp.HandleMouse(tcell.NewEventMouse(x, r.Y, tcell.Button1, tcell.ModNone))
			qp.HandleMouse(tcell.NewEventMouse(x, r.Y, tcell.ButtonNone, tcell.ModNone))
		}
		if got := e.SelectedText(); got != "SELECT\n" {
			t.Errorf("line-number click selected %q, want the line", got)
		}

		for menu, label := range map[string]string{"Edit": "Comment/Uncomment Line", "Query": "Execute at Cursor"} {
			if got := findMenuBarItem(t, menus, menu, label).Enabled(); got != sql {
				t.Errorf("%s enabled = %v, want %v", label, got, sql)
			}
		}
	}

	t.Run("new panel", func(t *testing.T) { check(t, true) })
	for _, name := range []string{"a.xml", "b.sql", "c.json", "d.sql"} {
		t.Run(name, func(t *testing.T) {
			if !a.writeQueryFile(qp, filepath.Join(dir, name)) {
				t.Fatal("save failed")
			}
			check(t, qp.lang == format.LangSQL)
		})
	}
	t.Run("text", func(t *testing.T) {
		qp.setLanguage(format.LangText)
		check(t, false)
	})
}
