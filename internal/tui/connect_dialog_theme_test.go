package tui

import (
	"reflect"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

// The Theme dropdown on Connect switches the app's theme as Options does:
// opening the dialog changes nothing, and each pick sets and saves the theme
// and repaints, Object Explorer's tree style included.
func TestConnectThemePickAppliesAndSavesTheTheme(t *testing.T) {
	scratchConfigHome(t)
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })

	st := newSelectionTree(t)
	a := st.a
	a.cfg.Theme = config.ThemeLight
	applyColorTheme(a.screen, a.cfg.Theme)
	a.explorer.rebuild()
	s := tuikittest.NewScreen(40, 30)
	tree := func() string { a.explorer.Draw(s); return s.Snapshot() }

	ds := tuikittest.NewScreen(120, 30)
	d := withScreen(NewConnectDialog(a), ds)
	d.Show()
	if d.ddTheme.Value() != config.ColorThemeName(config.ThemeLight) || a.cfg.Theme != config.ThemeLight {
		t.Fatalf("Show: dropdown %q, theme %v", d.ddTheme.Value(), a.cfg.Theme)
	}

	key := func(k tcell.Key) { d.HandleKey(tcell.NewEventKey(k, "", tcell.ModNone)) }
	d.focusWidget(d.ddTheme)
	key(tcell.KeyEnter)
	key(tcell.KeyUp) // Light -> Dark: palette and tree style
	if a.cfg.Theme != config.ThemeDark || !reflect.DeepEqual(*theme.Active(), theme.Default) || !strings.Contains(tree(), "[-]") {
		t.Fatalf("Up: theme %v, Dark palette active %v, tree\n%s", a.cfg.Theme, reflect.DeepEqual(*theme.Active(), theme.Default), tree())
	}
	for range 3 {
		key(tcell.KeyDown) // Light, Classic, MC
	}
	key(tcell.KeyEnter)
	if a.cfg.Theme != config.ThemeMC || !strings.Contains(tree(), "├") {
		t.Fatalf("MC: theme %v, tree\n%s", a.cfg.Theme, tree())
	}

	// Below Custom Properties the open list spills past the button row: a
	// click on a drawn item picks it rather than pressing what is beneath.
	click := func(x, y int) {
		d.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
		d.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	}
	b := d.ddTheme.Bounds()
	click(b.Right()-2, b.Y)
	d.Draw(ds)
	x := b.Right() - d.ddTheme.Width() - 1
	row := -1
	for y := range 30 {
		if y != b.Y && strings.TrimSpace(screenRow(ds, y, x, x+d.ddTheme.Width())) == config.ColorThemeName(config.ThemeLight) {
			row = y
		}
	}
	if !d.ddTheme.OverlayActive() || row < 0 {
		t.Fatalf("a click did not open the list (open %v, Light on row %d)", d.ddTheme.OverlayActive(), row)
	}
	click(x+1, row)
	if a.cfg.Theme != config.ThemeLight || d.ddTheme.OverlayActive() || !d.Visible() {
		t.Fatalf("click on Light: theme %v, open %v, visible %v", a.cfg.Theme, d.ddTheme.OverlayActive(), d.Visible())
	}

	// An open list takes right-clicks from the form's clipboard route: on a
	// short terminal it opens upward over the fields.
	key(tcell.KeyEnter)
	if !d.ddTheme.OverlayActive() || d.FocusClipboardTargetAt(d.fServer.InputX()+1, d.fServer.Bounds().Y) {
		t.Fatalf("open list %v: a right-click focused the field beneath it", d.ddTheme.OverlayActive())
	}
	key(tcell.KeyEscape)

	waitForSaves(t, a)
	if got := config.Load().Theme; got != config.ThemeLight {
		t.Fatalf("saved theme %v, want Light", got)
	}
}

func TestConnectThemeOverlayBlocksPreviewMenu(t *testing.T) {
	const width, height = 80, 14
	a, s := newStatusTestApp(t, width, height)
	d := withScreen(NewConnectDialog(a), a.screen)
	d.Show()
	installDialog(a, d)
	a.modals.Register(d)
	a.modals.Sync()
	d.fServer.SetValue("myhost")
	d.tabs.SetActiveIndex(connectTabString)
	d.focusWidget(d.ddTheme)
	d.HandleKey(tcell.NewEventKey(tcell.KeyF4, "", 0))
	d.Draw(s)

	preview, field := d.fConnStrPreview.Bounds(), d.ddTheme.Bounds()
	x := field.Right() - d.ddTheme.Width() - 1
	row := -1
	for y := preview.Y; y < preview.Bottom(); y++ {
		if strings.Contains(screenRow(s, y, x, x+d.ddTheme.Width()), "Classic") {
			row = y
			break
		}
	}
	if !d.ddTheme.OverlayActive() || row < 0 || !preview.Contains(x+1, row) {
		t.Fatalf("fixture: Theme list open %v, item row %d, preview %+v", d.ddTheme.OverlayActive(), row, preview)
	}
	x++
	rightPress(a, x, row)
	if a.contextMenu.OverlayActive() || !d.ddTheme.OverlayActive() {
		t.Fatal("right-click on a Theme item reached the underlying preview")
	}

	a.handleMouse(tcell.NewEventMouse(x, row, tcell.ButtonNone, 0))
	a.events.SetLastButtons(tcell.ButtonNone)
	a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
	rightPress(a, x, row)
	if _, enabled := menuState(a); !a.contextMenu.OverlayActive() || !enabled["Copy Connection String"] {
		t.Fatal("right-click did not open the preview menu after closing the Theme list")
	}
}

// Under Norton, Connect to Server, a container, is grounded in NC's menu cyan
// with its text boxes in the editor's blue; Connection Profile, opened from
// it, stays a grey dialog.
func TestConnectDialogNortonGround(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	theme.SetPalette(theme.Norton)
	a, d := connectDialogOnStack(t)
	s := tuikittest.NewScreen(120, 40)
	ground := func(x, y int) tcell.Color { return s.StyleAt(x, y).GetBackground() }
	a.modals.Draw(s)
	in := d.InnerRect()
	if got := ground(in.X, in.Y+1); got != theme.Norton.ContainerDialogBg {
		t.Errorf("Connect ground = %v, want %v", got, theme.Norton.ContainerDialogBg)
	}
	if x, y, ok := s.Find("Connect to Server"); !ok {
		t.Error("Connect title not drawn")
	} else if st := s.StyleAt(x, y); st.GetForeground() != theme.Norton.ContainerDialogBg || st.GetBackground() != theme.Norton.ContainerDialogTitleBg {
		t.Errorf("Connect title = %v on %v, want NC's ground %v on %v", st.GetForeground(), st.GetBackground(), theme.Norton.ContainerDialogBg, theme.Norton.ContainerDialogTitleBg)
	}
	if r := d.fExtraProps.Bounds(); ground(r.X, r.Y) != theme.Norton.EditorBg {
		t.Errorf("Custom Properties ground = %v, want %v", ground(r.X, r.Y), theme.Norton.EditorBg)
	}
	p := installDialog(a, NewProfileDialog())
	a.modals.Register(p)
	p.ShowProfile(config.Connection{Server: "x"}, func(string, config.AllowClass) error { return nil })
	a.modals.Sync()
	a.modals.Draw(s)
	if pin := p.InnerRect(); ground(pin.X, pin.Y) != theme.Norton.DialogBg {
		t.Errorf("Connection Profile ground = %v, want %v", ground(pin.X, pin.Y), theme.Norton.DialogBg)
	}
}
