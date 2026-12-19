package tui

import (
	"regexp"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

// walkMenuItems calls fn on every non-divider item, cascades included.
func walkMenuItems(items []controls.MenuItem, fn func(controls.MenuItem)) {
	for _, it := range items {
		if it.Divider {
			continue
		}
		fn(it)
		walkMenuItems(it.Sub, fn)
	}
}

// menuItemsWithQueryPanel is buildMenus' items with a query panel open, so
// Format Document is its cascade and the default style carries the key.
func menuItemsWithQueryPanel(t *testing.T) []controls.MenuItem {
	t.Helper()
	a := newKeyTestApp(t)
	a.newQueryPanel()
	var all []controls.MenuItem
	for _, m := range a.buildMenus() {
		walkMenuItems(m.Items, func(it controls.MenuItem) { all = append(all, it) })
	}
	for _, m := range newKeyTestApp(t).buildMenus() { // and without one
		walkMenuItems(m.Items, func(it controls.MenuItem) { all = append(all, it) })
	}
	return all
}

// A Shortcut is both the label and, on a Global item, the binding: one that
// does not parse would show a key that never fires.
func TestEveryMenuShortcutParses(t *testing.T) {
	globals := 0
	for _, it := range menuItemsWithQueryPanel(t) {
		if it.Shortcut == "" {
			if it.Global {
				t.Errorf("%q is Global with no Shortcut", it.Label)
			}
			continue
		}
		c, err := core.ParseChord(it.Shortcut)
		if err != nil {
			t.Errorf("%q: %v", it.Label, err)
			continue
		}
		if it.Global {
			globals++
			if c.String() != it.Shortcut {
				t.Errorf("%q: Shortcut %q is not canonical (%q)", it.Label, it.Shortcut, c.String())
			}
		}
	}
	if globals == 0 {
		t.Fatal("no Global menu item: handleKey's DispatchShortcut binds nothing")
	}
}

// F1 help is the keyboard reference: every key a Global item owns is in it.
func TestEveryGlobalShortcutIsInHelp(t *testing.T) {
	help := strings.Join(helpLines, "\n")
	for _, it := range menuItemsWithQueryPanel(t) {
		if !it.Global {
			continue
		}
		re := regexp.MustCompile(`(^|[^A-Za-z0-9+])` + regexp.QuoteMeta(it.Shortcut) + `($|[^A-Za-z0-9+])`)
		if !re.MatchString(help) {
			t.Errorf("%q's Shortcut %s is not in the F1 help", it.Label, it.Shortcut)
		}
	}
}

// A Global item's key follows the item's gate: greyed, it runs nothing and
// the status line says so, instead of the action's own guess.
func TestGlobalShortcutFollowsItsGate(t *testing.T) {
	a := newKeyTestApp(t)
	ctrlS := tcell.NewEventKey(tcell.KeyCtrlS, "", tcell.ModCtrl)
	if a.handleKey(ctrlS) {
		t.Fatal("Ctrl+S signalled quit")
	}
	if a.statusText != "Save is not available" {
		t.Fatalf("status = %q, want the greyed Save's report", a.statusText)
	}
	if a.fileDialog().Visible() {
		t.Fatal("Ctrl+S with nothing to save opened the file dialog")
	}

	a.newQueryPanel()
	a.statusText = ""
	a.handleKey(ctrlS)
	if !a.fileDialog().Visible() {
		t.Fatalf("Ctrl+S on an untitled query did not open Save As (status %q)", a.statusText)
	}
}
