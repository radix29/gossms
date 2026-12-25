package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/radix29/gokit/textenc"
	"github.com/radix29/tuikit/layout"
)

const ansiScript = "SELECT N'caf\xe9'\r\n"

func openAnsi(t *testing.T) (a *App, qp *QueryPanel, path string) {
	t.Helper()
	a, _ = newStatusTestApp(t, 120, 40)
	path = filepath.Join(writeQueryFiles(t, map[string]string{"a.sql": ansiScript}), "a.sql")
	return a, a.openPath(path), path
}

// Saving over a file that could not be decoded destroys its bytes: every way
// there asks first, and Enter alone (No) keeps the file.
func TestSaveOverAnUndecodableFileAsks(t *testing.T) {
	for _, tt := range []struct {
		name string
		save func(a *App, qp *QueryPanel, path string)
	}{
		{"Save", func(a *App, _ *QueryPanel, _ string) { a.saveQuery(false) }},
		{"Save As onto itself", func(a *App, _ *QueryPanel, path string) {
			a.saveQuery(true)
			a.fileDialog().OnChoose(path)
		}},
		{"Save on close", func(a *App, qp *QueryPanel, _ string) {
			a.requestClosePanel(a.panels.FindIndex(func(p layout.Panel) bool { return p == qp }))
			answer(a, 0) // Yes, save before closing
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, qp, path := openAnsi(t)
			qp.editor.Paste("x")
			tt.save(a, qp, path)
			if !a.confirmDialog().Visible() {
				t.Fatalf("no question; file %q", readText(t, path))
			}
			answer(a, 0) // No
			if got := readText(t, path); got != ansiScript || !qp.Dirty() || !a.panelHosted(qp) {
				t.Fatalf("No: file %q, dirty %v, open %v", got, qp.Dirty(), a.panelHosted(qp))
			}
			tt.save(a, qp, path)
			answer(a, 1) // Yes
			if got := readText(t, path); got != "xSELECT N'caf\uFFFD'\r\n" {
				t.Fatalf("Yes: file %q", got)
			}
		})
	}

	a, qp, path := openAnsi(t)
	other := filepath.Join(filepath.Dir(path), "b.sql")
	a.saveQuery(true)
	a.fileDialog().OnChoose(other)
	if a.confirmDialog().Visible() || readText(t, path) != ansiScript || qp.filePath != other {
		t.Error("Save As to another file asked, or touched the original")
	}
	qp.editor.Paste("x")
	if a.saveQuery(false); a.confirmDialog().Visible() {
		t.Error("the new file, valid UTF-8, asks too")
	}
}

func TestReopenAsWindows1252(t *testing.T) {
	a, qp, path := openAnsi(t)
	if !a.canReopenAsWindows1252() {
		t.Fatal("not offered for a file read as UTF-8")
	}
	qp.editor.Paste("x")
	a.reopenAsWindows1252()
	answer(a, 0) // No
	if !strings.HasPrefix(qp.editor.Text(), "x") {
		t.Fatal("No discarded the changes")
	}
	a.reopenAsWindows1252()
	answer(a, 1) // Yes
	if got := qp.editor.Text(); got != "SELECT N'café'\n" || qp.Dirty() || a.canReopenAsWindows1252() {
		t.Fatalf("text %q, dirty %v, still offered %v", got, qp.Dirty(), a.canReopenAsWindows1252())
	}

	qp.editor.Paste("€")
	a.saveQuery(false)
	if got := readText(t, path); a.confirmDialog().Visible() || got != "\x80"+ansiScript {
		t.Fatalf("save: asked %v, file %q", a.confirmDialog().Visible(), got)
	}

	// A character the encoding lacks: No writes nothing, Yes converts.
	qp.editor.Paste("日")
	a.saveQuery(false)
	answer(a, 0)
	if got := readText(t, path); got != "\x80"+ansiScript || !qp.Dirty() {
		t.Fatalf("No: file %q, dirty %v", got, qp.Dirty())
	}
	a.saveQuery(false)
	answer(a, 1)
	if got := readText(t, path); got != textenc.BOMUTF8+"€日SELECT N'café'\r\n" || qp.Dirty() {
		t.Fatalf("Yes: file %q, dirty %v", got, qp.Dirty())
	}
	if a.saveQuery(false); a.confirmDialog().Visible() {
		t.Error("the converted file asks again")
	}
}

func TestReopenAsWindows1252IsNotOfferedForAMarkedOrUnsavedFile(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 40)
	if a.canReopenAsWindows1252() {
		t.Error("offered with no query panel")
	}
	a.newQueryPanel()
	if a.canReopenAsWindows1252() {
		t.Error("offered for a panel with no file")
	}
	dir := writeQueryFiles(t, map[string]string{"bom.sql": textenc.BOMUTF8 + "SELECT 1"})
	a.openPath(filepath.Join(dir, "bom.sql"))
	if a.canReopenAsWindows1252() {
		t.Error("offered for a file whose mark says it is UTF-8")
	}
}

// Ctrl+F3 takes a variable
// with its sigil, so it does not stop at the column of the same name.
func TestSQLNamesInTheEditor(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 40)
	a.newQueryPanel()
	e := a.activeQueryPanel().editor
	e.SetText("SELECT id, @id, x.id FROM t WHERE id = @id")
	e.SelectRange(0, 13, 0, 13)
	a.findWordAtCursor()
	if q, n := e.SearchOpts().Query, e.MatchCount(); q != "@id" || n != 2 {
		t.Errorf("Ctrl+F3 on @id searched %q with %d matches, want @id with 2", q, n)
	}
	a.findNextInEditor(1)
	a.findNextInEditor(1)
	if !strings.HasSuffix(a.statusText, "(wrapped)") {
		t.Errorf("F3 past the last match: status %q", a.statusText)
	}
}

// Running text that holds an undecoded byte's stand-in says so; running a
// selection without one does not.
func TestRunningUndecodableTextIsNoted(t *testing.T) {
	a := newTestApp()
	qp, _ := hostedSessionPanel(t, a, 0)
	qp.editor.SetText("SELECT 'caf\uFFFD'\nSELECT 1")
	qp.fileLossy = true
	for _, tt := range []struct {
		row  int
		want bool
	}{{0, true}, {1, false}} {
		qp.editor.SelectRange(tt.row, 0, tt.row, 100)
		qp.Execute()
		drainUntil(t, a, func() bool { return !qp.executing }, "the run to finish")
		if got := strings.Contains(qp.messages.Text(), lossyRunMessage); got != tt.want {
			t.Errorf("line %d: noted = %v, want %v; messages %q", tt.row+1, got, tt.want, qp.messages.Text())
		}
	}
}
