package tui

import (
	"strings"
	"testing"

	"github.com/radix29/gossms/internal/tui/sqledit"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/theme"
)

// TestEveryCompletionBuiltinIsHighlighted: the editor colours every function
// and type completion offers. The two lists are separate (sqledit cannot
// import this package), so a name added to builtinDefinitions alone would
// complete but render as a plain identifier.
func TestEveryCompletionBuiltinIsHighlighted(t *testing.T) {
	hl := sqledit.Highlighter(&theme.Default)
	var missing []string
	for _, b := range builtinDefinitions {
		// Operators, multi-word predicates and type::method calls are not one word.
		if strings.ContainsAny(b.name, " |:") {
			continue
		}
		e := editor.NewEditor(nil)
		e.SetText(b.name)
		runs := hl(e.Document(), 0)
		if len(runs) != 1 || runs[0].Start != 0 || runs[0].Len != len([]rune(b.name)) {
			missing = append(missing, b.name)
		}
	}
	if len(missing) > 0 {
		t.Errorf("completion offers %d names the highlighter does not colour: %s",
			len(missing), strings.Join(missing, " "))
	}
}
