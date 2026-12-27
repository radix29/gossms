package tui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

// Options Cancel must leave the config, palette and the already-drawn classic
// tree untouched even after the widgets were edited, and must not write config.
func TestOptionsCancelKeepsClassicExplorerAndConfig(t *testing.T) {
	cfgDir := scratchConfigHome(t)
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })

	st := newSelectionTree(t)
	a := st.a
	a.cfg.Theme, a.cfg.IconStyle = config.ThemeDark, config.IconStylePortable
	a.explorer.rebuild()
	st.selectNode(t, st.alice)
	before := *theme.Active()

	d := withScreen(NewOptionsDialog(a), a.screen)
	d.Show()
	d.ddTheme.SetSelected(slices.Index(config.AllColorThemes(), config.ThemeMC))
	d.ddIconStyle.SetSelected(1)
	pressOptionsButton(d, optionsCancel)

	if a.cfg.Theme != config.ThemeDark || a.cfg.IconStyle != config.IconStylePortable {
		t.Fatalf("cancel changed cfg: %v/%v", a.cfg.Theme, a.cfg.IconStyle)
	}
	if *theme.Active() != before {
		t.Fatal("cancel changed the active palette")
	}
	s := tuikittest.NewScreen(40, 30)
	a.explorer.Draw(s)
	snap := s.Snapshot()
	if _, _, ok := s.Find("├"); ok {
		t.Fatalf("cancel switched to MC rows\n%s", snap)
	}
	if a.explorer.Selected() != st.alice {
		t.Fatalf("selection moved: %v", a.explorer.Selected())
	}
	savesInFlight.Wait()
	if _, err := os.Stat(filepath.Join(cfgDir, "config.json")); err == nil {
		t.Fatal("cancel wrote a config file")
	} else if !os.IsNotExist(err) {
		t.Fatalf("checking cancelled config file: %v", err)
	}
}

// Applying MC from Options with a deep node selected keeps exactly that one
// selected node, fires no selection callback, and the menu anchor is the row
// the tree actually draws that node on, in every icon style.
func TestOptionsApplyMCKeepsSelectionAndAnchorAcrossIconStyles(t *testing.T) {
	scratchConfigHome(t)
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })

	for i, style := range config.AllIconStyles() {
		st := newSelectionTree(t)
		a := st.a
		a.cfg.Theme, a.cfg.IconStyle = config.ThemeDark, config.IconStylePortable
		a.explorer.rebuild()
		st.selectNode(t, st.bob)

		d := withScreen(NewOptionsDialog(a), a.screen)
		d.Show()
		d.ddTheme.SetSelected(slices.Index(config.AllColorThemes(), config.ThemeMCRetro))
		d.ddIconStyle.SetSelected(i)
		d.apply()

		if a.cfg.Theme != config.ThemeMCRetro || a.cfg.IconStyle != style {
			t.Fatalf("%v: cfg = %v/%v", style, a.cfg.Theme, a.cfg.IconStyle)
		}
		if !a.explorer.connectedBranches() {
			t.Fatalf("%v: tree not in connected-branch mode", style)
		}
		if a.explorer.Selected() != st.bob || len(st.selects) != 0 {
			t.Fatalf("%v: selection %v, selects %d", style, a.explorer.Selected(), len(st.selects))
		}
		s := tuikittest.NewScreen(40, 30)
		a.explorer.Draw(s)
		_, y, found := s.Find("bob")
		_, ay, ok := a.explorer.SelectionAnchor()
		if !found || !ok || ay != y {
			t.Fatalf("%v: anchor y=%d ok=%v, bob drawn at y=%d found=%v\n%s", style, ay, ok, y, found, s.Snapshot())
		}
		if _, _, ok := s.Find("├"); !ok {
			if _, _, ok := s.Find("└"); !ok {
				t.Fatalf("%v: no connector drawn\n%s", style, s.Snapshot())
			}
		}
		savesInFlight.Wait()
	}
}
