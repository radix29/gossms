package tui

import (
	"errors"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/tuikittest"
)

// A loading folder keeps its selected Loading row and ID while the theme or
// icon style changes, and each delivery shape (empty, error) then lands on the
// owner with connector-prefixed rows from the final mode.
func TestExplorerMCLoadingRowSurvivesDisplayChangeBeforeDelivery(t *testing.T) {
	for name, deliver := range map[string]func() []*explorerNode{
		"empty": func() []*explorerNode { return nil },
		"error": func() []*explorerNode { return []*explorerNode{errExplorerNode(errors.New("boom"))} },
	} {
		t.Run(name, func(t *testing.T) {
			st := newSelectionTree(t)
			a := st.a
			a.explorer.tree.Load = func(*explorerNode) { t.Fatal("display change started a load") }
			st.security.Loaded = false
			st.security.Children = nil
			a.explorer.rebuild()
			st.selectNode(t, st.security)
			a.explorer.view.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
			ph, ok := a.explorer.view.SelectedNode().Tag.(controls.TreePlaceholder[*explorerNode])
			if !ok || ph.Owner != st.security {
				t.Fatalf("setup: not on Security's Loading row: %+v", a.explorer.view.SelectedNode())
			}
			id := a.explorer.view.SelectedNode().ID
			st.selects = nil

			for _, c := range []struct {
				theme config.ColorTheme
				style config.IconStyle
			}{{config.ThemeMC, config.IconStylePortable}, {config.ThemeDark, config.IconStyleSymbols}, {config.ThemeMCRetro, config.IconStyleNone}} {
				a.cfg.Theme, a.cfg.IconStyle = c.theme, c.style
				a.explorer.rebuild()
				if tn := a.explorer.view.SelectedNode(); tn == nil || tn.ID != id || len(st.selects) != 0 {
					t.Fatalf("%v/%v moved the Loading selection: %+v selects=%d", c.theme, c.style, tn, len(st.selects))
				}
			}

			a.explorer.SetChildren(st.security, deliver())
			if got := a.explorer.Selected(); got != st.security {
				t.Fatalf("Selected() after delivery = %v, want Security", got)
			}
			s := tuikittest.NewScreen(40, 30)
			a.explorer.Draw(s)
			if _, _, found := s.Find("Loading..."); found {
				t.Fatalf("Loading row survived delivery\n%s", s.Snapshot())
			}
			if name == "error" {
				x, y, found := s.Find("boom")
				if !found || x != 1+2*3 || s.RuneAt(1+3, y) != '└' {
					t.Fatalf("error child not drawn as connected child (x=%d)\n%s", x, s.Snapshot())
				}
			}
		})
	}
}
