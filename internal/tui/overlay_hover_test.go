package tui

import (
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

// TestOverlayBlocksHoverUnderneath: pointer motion arrives as ButtonNone, which
// routeRelease hands to every layer so latches reset. Under a dialog or context
// menu that hover must not reach the toolbar behind it — its button lit up and
// its tooltip showed while the Properties dialog was open.
func TestOverlayBlocksHoverUnderneath(t *testing.T) {
	const tip = "TOOLTIP"
	for _, tc := range []struct {
		name    string
		overlay func(a *App)
		want    bool
	}{
		{"no overlay", func(*App) {}, true},
		{"dialog", func(a *App) { a.alertDialog().ShowAlert("Title", "Message") }, false},
		{"context menu", func(a *App) {
			a.contextMenu.Show(40, 10, []controls.MenuItem{{Label: "Item"}})
		}, false},
		{"main menu", openHoverMenuBar, false},
		{"panel menu", func(a *App) { openHoverPanelMenu(t, a) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newDragTestApp(t, 0)
			a.toolbar.SetButtons([]controls.ToolbarButton{{Icon: "X", Tooltip: tip}})
			a.toolbar.SetBounds(0, 0, dragTestScreenW)
			tc.overlay(a)
			a.modals.Sync()

			// The button is the toolbar's last cell; a hover from a previous motion
			// must be cleared too, not only a new one refused.
			a.toolbar.HandleMouse(tcell.NewEventMouse(dragTestScreenW-2, 0, tcell.ButtonNone, 0))
			a.handleMouse(tcell.NewEventMouse(dragTestScreenW-2, 0, tcell.ButtonNone, 0))

			s := tuikittest.NewScreen(dragTestScreenW, dragTestScreenH)
			s.Fill('~', tcell.StyleDefault) // so a drawn space shows too
			blank := s.Snapshot()
			a.toolbar.DrawOverlay(s)
			if got := s.Snapshot() != blank; got != tc.want {
				t.Errorf("tooltip drawn = %v, want %v", got, tc.want)
			}
		})
	}
}

func openHoverMenuBar(a *App) {
	a.menuBar.SetBounds(0, 0, dragTestScreenW)
	a.menuBar.SetMenus([]controls.Menu{{Label: "File", Items: []controls.MenuItem{{Label: "Item"}}}})
	a.menuBar.Open()
}

func openHoverPanelMenu(t *testing.T, a *App) {
	t.Helper()
	d := NewDetailBrowser("Details")
	a.detailBrowser = d
	a.panels.SetBounds(31, 1, 69, 28)
	a.panels.AddPanel(d)
	d.grid.SetCellCursor(true)
	d.grid.SetData([]string{"Value"}, [][]string{{"cell"}})
	r := d.grid.Bounds()
	d.grid.HandleMouse(tcell.NewEventMouse(r.X+2, r.Y+2, tcell.Button2, 0))
	if !a.panels.OverlayActive() {
		t.Fatal("setup: Details cell menu did not open")
	}
}

func TestOverlayBlocksExplorerTitleHint(t *testing.T) {
	for _, owner := range []string{"none", "main menu", "panel menu"} {
		t.Run(owner, func(t *testing.T) {
			a := newDragTestApp(t, 0)
			switch owner {
			case "main menu":
				openHoverMenuBar(a)
			case "panel menu":
				openHoverPanelMenu(t, a)
			}
			ev := tcell.NewEventMouse(23, 1, tcell.ButtonNone, 0)
			a.explorer.HandleMouse(ev)
			a.handleMouse(ev)
			s := tuikittest.NewScreen(dragTestScreenW, dragTestScreenH)
			blank := s.Snapshot()
			a.explorer.DrawOverlay(s)
			if got, want := s.Snapshot() != blank, owner == "none"; got != want {
				t.Errorf("underlying OE hint drawn = %v, want %v", got, want)
			}
			if owner == "main menu" && !a.menuBar.OverlayActive() ||
				owner == "panel menu" && !a.panels.OverlayActive() {
				t.Error("release closed the owning overlay")
			}
		})
	}
}

func TestKeyboardOverlaySuppressesExistingHints(t *testing.T) {
	for _, owner := range []string{"main menu", "dialog"} {
		t.Run(owner, func(t *testing.T) {
			a, s := newStatusTestApp(t, 120, 50)
			tip := "Group by Schema (Alt+G)"
			key := tcell.KeyF10
			if owner == "dialog" {
				tip = "PREEXISTING TOOLBAR HINT"
				a.toolbar.SetButtons([]controls.ToolbarButton{{Icon: "X", Tooltip: tip}})
				a.modals.Register(a.connectDialog())
				key = tcell.KeyF9
			}
			a.draw()
			x, y, found := s.Find("⋮")
			if owner == "dialog" {
				x, y, found = a.toolbar.Bounds().X+1, 0, true
			}
			if !found {
				t.Fatal("setup: Explorer title button is not visible")
			}
			a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
			a.draw()
			if _, _, found := s.Find(tip); !found {
				t.Fatal("setup: native hint is not actually drawn")
			}
			a.handleKey(tcell.NewEventKey(key, "", 0))
			a.modals.Sync()
			if owner == "main menu" && !a.menuBar.OverlayActive() ||
				owner == "dialog" && a.modals.Top() == nil {
				t.Fatal("setup: keyboard input did not open the requested overlay")
			}
			a.draw()
			if _, _, found := s.Find(tip); found {
				t.Fatal("a keyboard-opened overlay left the lower native hint visible")
			}
		})
	}
}

func TestPanelOverlayBlocksClosedMenuHeaderHover(t *testing.T) {
	for _, owner := range []string{"none", "main menu", "panel menu", "Show Value"} {
		t.Run(owner, func(t *testing.T) {
			a := newDragTestApp(t, 0)
			openHoverMenuBar(a)
			a.menuBar.Close()
			ev := tcell.NewEventMouse(2, 0, tcell.ButtonNone, 0)
			a.handleMouse(ev)
			switch owner {
			case "main menu":
				a.menuBar.Open()
			case "panel menu", "Show Value":
				openHoverPanelMenu(t, a)
				if owner == "Show Value" {
					a.detailBrowser.grid.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
					a.detailBrowser.grid.ShowValue()
					if !a.panels.OverlayActive() {
						t.Fatal("Show Value did not open a panel overlay")
					}
				}
			}
			check := func(want bool) {
				t.Helper()
				a.handleMouse(ev)
				s := tuikittest.NewMockScreen(t, dragTestScreenW, dragTestScreenH)
				a.menuBar.Draw(s)
				_, style, _ := s.Get(2, 0)
				if got := style == theme.StyleMenuSelected(); got != want {
					t.Errorf("menu header highlighted = %v, want %v", got, want)
				}
			}
			check(owner == "none" || owner == "main menu")
			switch owner {
			case "main menu":
				if !a.menuBar.OverlayActive() {
					t.Fatal("owning main menu lost its overlay")
				}
				a.menuBar.Close()
			case "panel menu", "Show Value":
				if !a.panels.OverlayActive() {
					t.Fatal("owning panel lost its overlay")
				}
				a.detailBrowser.grid.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
				if a.panels.OverlayActive() {
					t.Fatal("panel overlay did not dismiss")
				}
			}
			check(true)
		})
	}
}
