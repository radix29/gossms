package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/radix29/tuikit/layout"
)

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// writeOutside replaces path's content as another program would, at a time no
// file system's clock granularity can hide.
func writeOutside(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
}

// Save As onto a file another panel shows is refused, whatever kind of panel is
// saving: two editors on one file overwrite each other's saves.
func TestSaveAsRefusesAFileOpenInAnotherPanel(t *testing.T) {
	const mine = "SELECT 'a'"
	plan := string(readFixturePlan(t))
	for _, tt := range []struct {
		name string
		// open adds the saving panel, active, and returns its filePath.
		open func(t *testing.T, a *App, dir string) func() string
	}{
		{"query", func(t *testing.T, a *App, dir string) func() string {
			qp := a.openPath(filepath.Join(dir, "b.sql"))
			return func() string { return qp.filePath }
		}},
		{"plan", func(t *testing.T, a *App, dir string) func() string {
			a.openPath(filepath.Join(dir, "p.sqlplan"))
			pp := a.panels.ActivePanel().(*PlanPanel)
			return func() string { return pp.filePath }
		}},
		{"picture", func(t *testing.T, a *App, dir string) func() string {
			a.openPath(filepath.Join(dir, "pic.png"))
			pp := a.panels.ActivePanel().(*PicturePanel)
			drainUntil(t, a, func() bool { return !pp.loading }, "the picture decode")
			return func() string { return pp.filePath }
		}},
	} {
		for _, save := range []string{"Save As", "Save Execution Plan As"} {
			if save != "Save As" && tt.name != "plan" {
				continue
			}
			t.Run(tt.name+" "+save, func(t *testing.T) {
				a, _ := newStatusTestApp(t, 120, 40)
				dir := writeQueryFiles(t, map[string]string{
					"a.sql": mine, "b.sql": "SELECT 'b'", "p.sqlplan": plan, "pic.png": string(encodePicture(t, "png")),
				})
				target := filepath.Join(dir, "a.sql")
				a.openPath(target)
				filePath := tt.open(t, a, dir)
				before := filePath()

				if save == "Save As" {
					a.saveQuery(true)
				} else {
					a.saveExecutionPlanAs()
				}
				// Another spelling of the open file's path.
				a.fileDialog().OnChoose(dir + string(filepath.Separator) + "." + string(filepath.Separator) + "a.sql")

				if got := readText(t, target); got != mine {
					t.Errorf("the other panel's file was overwritten: %.40q", got)
				}
				if got := filePath(); got != before {
					t.Errorf("filePath = %q, want it unchanged, %q", got, before)
				}
				if !a.alertDialog().Visible() || !strings.Contains(a.alertDialog().Message(), "a.sql") {
					t.Errorf("no alert naming the other panel: %q", a.alertDialog().Message())
				}
			})
		}
	}
}

// A query panel's own plan saved over its own script would destroy the script.
func TestSavePlanOverTheQuerysOwnScriptIsRefused(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 40)
	dir := writeQueryFiles(t, map[string]string{"a.sql": "SELECT 'a'"})
	path := filepath.Join(dir, "a.sql")
	qp := a.openPath(path)
	plan, err := parsePlanFile(readFixturePlan(t))
	if err != nil {
		t.Fatal(err)
	}
	a.saveExecutionPlanSource(openPlan{panel: qp, plan: plan})
	a.fileDialog().OnChoose(path)
	if got := readText(t, path); got != "SELECT 'a'" {
		t.Errorf("the script was overwritten: %.40q", got)
	}
}

// Save As onto the panel's own file is an ordinary save.
func TestSaveAsOntoItsOwnFileSaves(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 40)
	dir := writeQueryFiles(t, map[string]string{"a.sql": "SELECT 'a'"})
	path := filepath.Join(dir, "a.sql")
	qp := a.openPath(path)
	qp.editor.SetText("SELECT 'edited'")
	a.saveQuery(true)
	a.fileDialog().OnChoose(path)
	if got := readText(t, path); got != "SELECT 'edited'" || qp.Dirty() {
		t.Errorf("file = %q, dirty = %v", got, qp.Dirty())
	}
}

// Save asks before overwriting a file another program changed since it was
// opened or last saved: Enter alone (No) keeps the other's text, Yes writes.
func TestSaveAsksWhenTheFileChangedOnDisk(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 40)
	dir := writeQueryFiles(t, map[string]string{"a.sql": "SELECT 'a'"})
	path := filepath.Join(dir, "a.sql")
	qp := a.openPath(path)

	// Unchanged on disk: no question, and the save itself is not taken for one.
	for _, text := range []string{"SELECT 1", "SELECT 22"} {
		qp.editor.SetText(text)
		a.saveQuery(false)
		if a.confirmDialog().Visible() || readText(t, path) != text {
			t.Fatalf("plain save of %q: asked %v, file %q", text, a.confirmDialog().Visible(), readText(t, path))
		}
	}

	writeOutside(t, path, "SELECT 33") // same size: only the time differs
	qp.editor.SetText("SELECT 'mine'")
	a.saveQuery(false)
	if !a.confirmDialog().Visible() || !strings.Contains(a.confirmDialog().Message(), "a.sql") {
		t.Fatalf("save over a changed file did not ask: file %q", readText(t, path))
	}
	answer(a, 0) // Enter on the focused button
	if got := readText(t, path); got != "SELECT 33" || !qp.Dirty() {
		t.Fatalf("Enter overwrote: file %q, dirty %v", got, qp.Dirty())
	}

	a.saveQuery(false)
	answer(a, 1) // No -> Yes
	if got := readText(t, path); got != "SELECT 'mine'" || qp.Dirty() {
		t.Fatalf("Yes: file %q, dirty %v", got, qp.Dirty())
	}
	qp.editor.SetText("SELECT 'again'")
	a.saveQuery(false)
	if a.confirmDialog().Visible() || readText(t, path) != "SELECT 'again'" {
		t.Error("the save after a confirmed overwrite asked again")
	}
}

// A file deleted meanwhile has nothing to lose: Save puts it back unasked.
func TestSaveRecreatesADeletedFile(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 40)
	dir := writeQueryFiles(t, map[string]string{"a.sql": "SELECT 'a'"})
	path := filepath.Join(dir, "a.sql")
	qp := a.openPath(path)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	qp.editor.SetText("SELECT 'b'")
	a.saveQuery(false)
	if a.confirmDialog().Visible() || readText(t, path) != "SELECT 'b'" {
		t.Error("save of a deleted file asked or did not write")
	}
}

// Save on close closes the panel only once the overwrite is confirmed.
func TestSaveOnCloseWaitsForTheOverwriteAnswer(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 40)
	dir := writeQueryFiles(t, map[string]string{"a.sql": "SELECT 'a'"})
	path := filepath.Join(dir, "a.sql")
	qp := a.openPath(path)
	qp.editor.SetText("SELECT 'mine'")
	writeOutside(t, path, "SELECT 'theirs'")
	closeAndSave := func() {
		a.requestClosePanel(a.panels.FindIndex(func(p layout.Panel) bool { return p == qp }))
		answer(a, 0) // Yes, save before closing
	}

	closeAndSave()
	if !a.confirmDialog().Visible() || !a.panelHosted(qp) {
		t.Fatalf("before the answer: asked %v, panel open %v", a.confirmDialog().Visible(), a.panelHosted(qp))
	}
	answer(a, 0) // No
	if !a.panelHosted(qp) || readText(t, path) != "SELECT 'theirs'" {
		t.Fatalf("No: panel open %v, file %q", a.panelHosted(qp), readText(t, path))
	}

	closeAndSave()
	answer(a, 1) // Yes
	if a.panelHosted(qp) || readText(t, path) != "SELECT 'mine'" {
		t.Errorf("Yes: panel open %v, file %q", a.panelHosted(qp), readText(t, path))
	}
}

// A recovered document keeps its language's extension, so it opens again as
// what it was.
func TestEmergencySaveKeepsTheLanguagesExtension(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 40)
	dir := writeQueryFiles(t, map[string]string{"plan.xml": "<a/>", "conf.json": "{}", "notes.txt": "x", "q.sql": "SELECT 1"})
	for _, name := range []string{"plan.xml", "conf.json", "notes.txt", "q.sql"} {
		a.openPath(filepath.Join(dir, name)).editor.SetText("\tedited")
	}
	out := t.TempDir()
	paths, errs := a.emergencySaveTo(out, time.Date(2026, 9, 23, 14, 5, 6, 0, time.UTC))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	var got []string
	for _, p := range paths {
		got = append(got, strings.TrimPrefix(filepath.Base(p), "20260923-140506-"))
	}
	// A .txt opens as T-SQL (format.LanguageForExt), so it is recovered as such.
	if want := "plan.xml conf.json notes.txt.sql q.sql"; strings.Join(got, " ") != want {
		t.Errorf("recovered %v, want %s", got, want)
	}
}
