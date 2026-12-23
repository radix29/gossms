package tui

import (
	"os"
	"path/filepath"
	"testing"
)

// Open, edit, undo, save: a tab inside a value is still a tab, and a file that
// is not SQL is byte for byte what it was.
func TestSavedFileKeepsDataTabs(t *testing.T) {
	for _, tc := range []struct{ file, in, want string }{
		{"a.sql", "\tSELECT 'a\tb', [c\td]\n", "    SELECT 'a\tb', [c\td]\n"},
		{"a.xml", "<r>\n\t<a>x\ty</a>\n</r>\n", "<r>\n\t<a>x\ty</a>\n</r>\n"},
		{"a.json", "{\n\t\"a\":\t1\n}\n", "{\n\t\"a\":\t1\n}\n"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.file)
			if err := os.WriteFile(path, []byte(tc.in), 0o644); err != nil {
				t.Fatal(err)
			}
			a := newKeyTestApp(t)
			qp := a.openPath(path)
			if qp == nil {
				t.Fatal("the file did not open in a query panel")
			}
			if qp.Dirty() {
				t.Error("the file is dirty as opened")
			}
			qp.editor.Paste("x\t'\t'")
			qp.editor.Undo()
			if !a.writeQueryFile(qp, path) {
				t.Fatal("save failed")
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("saved %q, want %q", got, tc.want)
			}
		})
	}
}

// What is sent to the server has the literal's tab too.
func TestScriptToRunKeepsLiteralTabs(t *testing.T) {
	a := newKeyTestApp(t)
	qp := a.openQueryWithTextThen(nil, "", "SELECT\t'a\tb'", nil)
	if got, _ := qp.scriptToRun(); got != "SELECT    'a\tb'" {
		t.Errorf("script = %q", got)
	}
}
