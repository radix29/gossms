package tui

import (
	"testing"

	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

// T-SQL's pairs are marked only while the panel holds SQL: an XML or JSON
// document's parentheses are plain text.
func TestQueryPanelMarksPairsOnlyInSQL(t *testing.T) {
	p := NewQueryPanel(&App{cfg: &config.Config{}}, "Q")
	p.editor.SetGutterVisible(false)
	p.editor.SetBounds(0, 0, 10, 3)
	p.editor.SetText("(1)")
	p.editor.Focus(true)
	marked := func() bool {
		s := tuikittest.NewScreen(10, 3)
		p.editor.Draw(s)
		return s.StyleAt(0, 0) == theme.StyleEditorPair() && s.StyleAt(2, 0) == theme.StyleEditorPair()
	}
	if !marked() {
		t.Error("a new panel does not mark the pair at the caret")
	}
	for _, c := range []struct {
		lang format.Language
		want bool
	}{{format.LangXML, false}, {format.LangJSON, false}, {format.LangSQL, true}} {
		p.setLanguage(c.lang)
		if got := marked(); got != c.want {
			t.Errorf("language %v: pair marked = %v, want %v", c.lang, got, c.want)
		}
	}
}
