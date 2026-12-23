package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/tuikittest"
)

// TestHelpDialogLosesNoTail pins B20 against the real help text (the
// mechanics are dialogs.TextDialog's, tested there): at every terminal width
// the help is wrapped to the width it is drawn at, so no row is wider than the text area
// (DrawTextClipped would cut it) and the wrapped rows still carry every word of
// helpLines, in order.
func TestHelpDialogLosesNoTail(t *testing.T) {
	want := strings.Fields(strings.Join(helpLines, " "))
	for _, sz := range [][2]int{{40, 20}, {62, 28}, {80, 24}, {100, 40}, {200, 50}} {
		a := newTestApp()
		a.setScreen(tuikittest.NewScreen(sz[0], sz[1]))
		d := withScreen(NewHelpDialog(a), a.screen)
		d.Show()

		r := d.Rect()
		if r.X < 0 || r.Right() > sz[0] || r.Y < 0 || r.Y+r.H > sz[1] {
			t.Errorf("%dx%d: dialog %+v is off-screen", sz[0], sz[1], r)
		}
		// The last help row must sit above the Close button row, or the button
		// row overdraws it and the help's final line is never seen.
		if last := d.InnerRect().Y + d.DataH(); last >= d.ButtonRowY() {
			t.Errorf("%dx%d: last help row %d overlaps the button row %d", sz[0], sz[1], last, d.ButtonRowY())
		}
		textW := d.InnerRect().W - 2
		for i, l := range d.Rows() {
			if w := core.DisplayWidth(l); w > textW {
				t.Errorf("%dx%d: row %d is %d columns, text area %d: %q", sz[0], sz[1], i, w, textW, l)
			}
		}
		if got := strings.Fields(strings.Join(d.Rows(), " ")); !slices.Equal(got, want) {
			t.Errorf("%dx%d: wrapped help lost or reordered words", sz[0], sz[1])
		}
	}
}

// TestHelpDialogWideTerminalNeedsNoWrap: a terminal wider than the widest help
// line shows every line unwrapped, as written.
func TestHelpDialogWideTerminalNeedsNoWrap(t *testing.T) {
	a := newTestApp()
	a.setScreen(tuikittest.NewScreen(200, 50))
	d := withScreen(NewHelpDialog(a), a.screen)
	if len(d.Rows()) != len(helpLines) {
		t.Fatalf("at 200 columns: %d rows, want %d (no wrapping)", len(d.Rows()), len(helpLines))
	}
}

// TestHelpListsEveryMenuShortcut pins D2: F1 help is the keyboard reference,
// so every Shortcut a menu item shows is in helpLines. A help key may abbreviate
// a family with slashes — "Ctrl+C/X/V", "Ctrl+PgUp/PgDn" — and each later part
// replaces the first's last key. Keys are matched whole, so "Ctrl+D" is not
// satisfied by "Ctrl+Down".
func TestHelpListsEveryMenuShortcut(t *testing.T) {
	keys := map[string]bool{}
	for _, l := range helpLines {
		for _, f := range strings.Fields(l) {
			f = strings.TrimLeft(strings.TrimRight(f, ",;:)"), "(")
			keys[f] = true
			first, rest, ok := strings.Cut(f, "/")
			if !ok || rest == "" {
				continue
			}
			base := first[:strings.LastIndex(first, "+")+1]
			keys[first] = true
			for p := range strings.SplitSeq(rest, "/") {
				keys[base+p] = true
			}
		}
	}
	var walk func(path string, items []controls.MenuItem)
	walk = func(path string, items []controls.MenuItem) {
		for _, it := range items {
			if it.Shortcut != "" && !keys[it.Shortcut] {
				t.Errorf("%s > %s: shortcut %s is not in helpLines", path, it.Label, it.Shortcut)
			}
			walk(path+" > "+it.Label, it.Sub)
		}
	}
	for _, m := range newTestApp().buildMenus() {
		walk(m.Label, m.Items)
	}
}

// TestHelpDescribesQueryPaneResize: the help said Ctrl+Up/Down resizes the
// query panes from anywhere, and had the direction reversed. They resize only
// while the results have focus, and Ctrl+Up makes the editor smaller
// (TestQueryPanelCtrlUpDown* pin the keys themselves).
func TestHelpDescribesQueryPaneResize(t *testing.T) {
	start := slices.Index(helpLines, "Query Editor")
	if start < 0 {
		t.Fatal("no Query Editor section in helpLines")
	}
	section := helpLines[start:]
	section = section[:slices.Index(section, "")]
	help := strings.Join(strings.Fields(strings.Join(section, " ")), " ")
	const want = "Ctrl+Up/Down With the results focused: shrink / grow the editor"
	if !strings.Contains(help, want) {
		t.Errorf("the Query Editor help does not say %q", want)
	}
	if strings.Contains(help, "Ctrl+Up Grow editor") {
		t.Error("the help still says Ctrl+Up grows the editor")
	}
}
