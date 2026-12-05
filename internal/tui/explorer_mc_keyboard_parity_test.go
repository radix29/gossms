package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/tuikittest"
)

// The connected-branch themes change only presentation: the same key sequence
// through the real ObjectExplorer.HandleKey must give the same handled results,
// selections, expansion states and OnSelect reports as the classic theme, in a
// short viewport (paging) and across collapsing an ancestor of the selection.
func TestExplorerKeyboardSequenceMatchesClassicInMC(t *testing.T) {
	key := func(k tcell.Key, r string) *tcell.EventKey { return tcell.NewEventKey(k, r, tcell.ModNone) }
	seq := []*tcell.EventKey{
		key(tcell.KeyEnd, ""), key(tcell.KeyPgUp, ""), key(tcell.KeyPgDn, ""), key(tcell.KeyHome, ""),
		key(tcell.KeyUp, ""), key(tcell.KeyDown, ""), key(tcell.KeyEnd, ""),
		key(tcell.KeyLeft, ""), key(tcell.KeyLeft, ""), key(tcell.KeyLeft, ""), // alice -> Logins -> collapse -> Security
		key(tcell.KeyLeft, ""), key(tcell.KeyRight, ""), key(tcell.KeyRight, ""),
		key(tcell.KeyHome, ""), key(tcell.KeyLeft, ""), key(tcell.KeyLeft, ""), key(tcell.KeyRight, ""),
		key(tcell.KeyRune, "-"), key(tcell.KeyRune, "+"), key(tcell.KeyEnd, ""),
	}
	run := func(theme config.ColorTheme) string {
		st := newSelectionTree(t)
		st.a.cfg.Theme, st.a.cfg.IconStyle = theme, config.IconStyleNone
		oe := st.a.explorer
		oe.SetBounds(0, 0, 40, 6) // 4 inner rows: the 7-row tree must page and scroll
		oe.tree.Load = func(*explorerNode) { t.Fatal("keyboard on loaded nodes started a load") }
		oe.rebuild()
		scr := tuikittest.NewScreen(40, 6)
		oe.Draw(scr)
		st.selects = nil
		var trace strings.Builder
		for i, ev := range seq {
			handled := oe.HandleKey(ev)
			oe.Draw(scr)
			sel := oe.Selected()
			name := "<nil>"
			if sel != nil {
				name = sel.label
			}
			fmt.Fprintf(&trace, "%d handled=%v sel=%s root=%v sec=%v logins=%v selects=%d\n",
				i, handled, name, st.root.Expanded, st.security.Expanded, st.logins.Expanded, len(st.selects))
		}
		return trace.String()
	}
	want := run(config.ThemeDark)
	for name, theme := range mcThemes() {
		if got := run(theme); got != want {
			t.Errorf("%s keyboard trace differs from classic:\n got:\n%s want:\n%s", name, got, want)
		}
	}
}
