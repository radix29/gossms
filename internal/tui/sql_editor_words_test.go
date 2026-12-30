package tui

import (
	"testing"

	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/propsheet"
)

// The editors built without sqledit.Configure were left on tuikit's own word rule,
// which cuts @id to id, and showed a zero-width space as nothing.
func TestPropertySheetSQLEditorsTakeNamesWhole(t *testing.T) {
	step := newJobStepPanel(defaultDatabaseItem, nil, jobStepTypes{}, 4)
	powerShell := newJobStepPanel(defaultDatabaseItem, nil, jobStepTypes{}, 4)
	powerShell.setTSQL(false)
	for _, tc := range []struct {
		name string
		ed   *editor.Editor
		word string
		cols int // the caret's column past "\u200b": 1 when it is marked
	}{
		{"job step", step.commandEditor, "@id", 1},
		{"definition", sqlBodyRow("Body", "", 5).(*propsheet.EditorRow).Editor(), "@id", 1},
		{"PowerShell step", powerShell.commandEditor, "id", 0},
	} {
		tc.ed.SetText("\u200b@id")
		tc.ed.SelectRange(0, 3, 0, 3)
		if got := tc.ed.WordAtCursor(); got != tc.word {
			t.Errorf("%s: WordAtCursor = %q, want %q", tc.name, got, tc.word)
		}
		tc.ed.SelectRange(0, 1, 0, 1)
		if got := tc.ed.CursorColumn(); got != tc.cols {
			t.Errorf("%s: a zero-width space takes %d columns, want %d", tc.name, got, tc.cols)
		}
	}
}
