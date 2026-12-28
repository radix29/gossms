package tui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/query"
)

// The desktop's picker leaves the window usable: a script asked about on one
// database or session must not run on what replaced it.
func TestResultsToFileRunsOnlyWhereItWasAskedFor(t *testing.T) {
	const script = "DELETE dbo.t"
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, p *QueryPanel)
		runs   bool
		status string
	}{
		{"nothing changed", func(*testing.T, *QueryPanel) {}, true, ""},
		{"database switched", func(_ *testing.T, p *QueryPanel) { p.database = "other" }, false, "database"},
		{"session replaced", func(t *testing.T, p *QueryPanel) {
			sess, _, err := query.Open(context.Background(), p.conn.Server.DB(), "")
			if err != nil {
				t.Fatal(err)
			}
			old := p.session
			p.session = sess
			t.Cleanup(old.Close)
		}, false, "connection"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			z := newFakeZenity(t)
			a := newTestApp()
			a.cfg.ConfirmDestructive = true
			p, inst := hostedSessionPanel(t, a, 0, fakeResponse{match: script})
			p.editor.SetText(script)
			p.resultsMode = ResultsModeFile
			p.Execute()
			if q := a.confirmDialog().Message(); !strings.Contains(q, "Database: master") {
				t.Fatalf("asked %q", q)
			}
			answer(a, 1) // Yes: No is the default

			tc.change(t, p)
			p.runMode = ResultsModeGrid // as a grid run under the picker leaves it
			path := filepath.Join(t.TempDir(), "out.csv")
			z.pick(t, a, path)
			drainUntil(t, a, func() bool { return !p.executing }, "the run to finish")

			ran := slices.ContainsFunc(inst.Queries(), func(q gosmotest.Query) bool { return strings.Contains(q.Text, script) })
			if ran != tc.runs {
				t.Errorf("ran = %v, want %v", ran, tc.runs)
			}
			if tc.runs {
				return
			}
			if !strings.Contains(a.statusText, "Not executed") || !strings.Contains(a.statusText, tc.status) {
				t.Errorf("status = %q, want it to say nothing ran and that the %s changed", a.statusText, tc.status)
			}
			if p.runMode != ResultsModeGrid {
				t.Error("the refusal changed how the results on screen are shown")
			}
			if _, err := os.Stat(path); err == nil {
				t.Error("the refusal wrote the file")
			}
		})
	}
}
