package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

// Options OK is the only user path that switches theme/icon style at run time:
// it must reproject the already-loaded Object Explorer in both directions, not
// only on the next load.
func TestOptionsApplyReprojectsLoadedExplorerBothWays(t *testing.T) {
	scratchConfigHome(t)
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })

	st := newSelectionTree(t)
	a := st.a
	a.cfg.Theme, a.cfg.IconStyle = config.ThemeDark, config.IconStylePortable
	a.explorer.rebuild()
	s := tuikittest.NewScreen(40, 30)
	draw := func() string { a.explorer.Draw(s); return s.Snapshot() }
	if got := draw(); !strings.Contains(got, "[-]") || strings.Contains(got, "├") {
		t.Fatalf("classic baseline wrong\n%s", got)
	}

	d := withScreen(NewOptionsDialog(a), a.screen)
	d.Show()
	d.ddTheme.SetSelected(slices.Index(config.AllColorThemes(), config.ThemeMC))
	d.apply()
	got := draw()
	if strings.Contains(got, "[-]") || !strings.Contains(got, "├") || !strings.Contains(got, "/ testsrv") ||
		!strings.Contains(got, "/Security") {
		t.Fatalf("apply(MC) did not reproject loaded rows\n%s", got)
	}
	if a.explorer.Selected() != st.root {
		t.Fatalf("selection moved by apply: %v", a.explorer.Selected())
	}

	d.ddTheme.SetSelected(0) // Dark
	d.apply()
	if got = draw(); !strings.Contains(got, "[-]") || strings.Contains(got, "├") || strings.Contains(got, "/Security") {
		t.Fatalf("apply(Dark) did not restore classic rows\n%s", got)
	}
}
