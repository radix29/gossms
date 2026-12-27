package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/tuikittest"
)

// connectMinTestHeight is the shortest terminal the dialog must be usable on.
const connectMinTestHeight = 12

// Every field, Custom Properties and Theme can be reached and seen on a short
// terminal. At 80x12 the tab had no rows left for any field; now it keeps one,
// which scrolls, after giving two rows to Appearance.
func TestConnectDialogSmallTerminalShowsEveryField(t *testing.T) {
	for _, w := range []int{80, 120} {
		for h := connectMinTestHeight; h <= connectDialogHeight; h++ {
			t.Run(fmt.Sprintf("%dx%d", w, h), func(t *testing.T) {
				s := tuikittest.NewMockScreen(t, w, h)
				d := withScreen(NewConnectDialog(newTestApp()), s)
				d.Show()
				var st dialogs.Stack
				st.Register(d)
				st.Sync()
				d.focusWidget(d.fServer)
				st.Draw(s)
				if n := d.properties.Bounds().H; n < 1 {
					t.Errorf("the tab shows %d field rows, want at least 1", n)
				}
				if got := screenRow(s, d.fServer.Bounds().Y, 0, w); !strings.Contains(got, "Server Name") {
					t.Errorf("Server Name is not drawn: %q", got)
				}
				d.focusWidget(d.fHostCert)
				st.Draw(s)
				if got := screenRow(s, d.fHostCert.Bounds().Y, 0, w); !strings.Contains(got, "Host Name In Certificate") {
					t.Errorf("the last field is not scrolled into view: %q", got)
				}

				st.HandleKey(key(tcell.KeyTab))
				if d.focusedWidget() != focusable(d.fExtraProps) {
					t.Fatal("Tab from the last field did not reach Custom Properties")
				}
				st.HandleKey(tcell.NewEventKey(tcell.KeyRune, "k", tcell.ModNone))
				st.Draw(s)
				b := d.fExtraProps.Bounds()
				if got := screenRow(s, b.Y, b.X, b.Right()); !strings.HasPrefix(got, "k") {
					t.Errorf("Custom Properties does not show what was typed: %q", got)
				}
				if got := screenRow(s, b.Y-1, 0, w); !strings.Contains(got, "Custom Properties") {
					t.Errorf("Custom Properties has no heading: %q", got)
				}
				if b.Bottom()-1 >= d.themeLabelY {
					t.Errorf("Custom Properties ends on row %d, at or past Appearance %d", b.Bottom()-1, d.themeLabelY)
				}

				st.HandleKey(key(tcell.KeyTab))
				st.Draw(s)
				if d.focusedWidget() != focusable(d.ddTheme) {
					t.Fatal("Tab from Custom Properties did not reach Theme")
				}
				if got := screenRow(s, d.themeLabelY, 0, w); !strings.Contains(got, "Appearance") {
					t.Errorf("Theme has no Appearance heading: %q", got)
				}
				if got := screenRow(s, d.ddTheme.Bounds().Y, 0, w); !strings.Contains(got, "Theme") {
					t.Errorf("Theme is not drawn: %q", got)
				}
				if last := d.ButtonRowY() - 2; d.ddTheme.Bounds().Y > last {
					t.Errorf("Theme is on row %d, past %d", d.ddTheme.Bounds().Y, last)
				}

				d.focusWidget(d.fServer)
				st.HandleMouse(tcell.NewEventMouse(b.X, b.Y, tcell.Button1, tcell.ModNone))
				st.HandleMouse(tcell.NewEventMouse(b.X, b.Y, tcell.ButtonNone, tcell.ModNone))
				if d.focusedWidget() != focusable(d.fExtraProps) {
					t.Error("a click did not focus Custom Properties")
				}
			})
		}
	}
}

// On a terminal shorter than the dialog, a click in the open Authentication
// list picks the method drawn on that row. At 80x15 the ninth method's row was
// drawn as the dialog's border and still selected it.
func TestConnectDialogSmallTerminalClickPicksTheDrawnMethod(t *testing.T) {
	for h := connectMinTestHeight; h <= connectDialogHeight; h++ {
		t.Run(fmt.Sprintf("80x%d", h), func(t *testing.T) {
			reached := map[config.AuthMethod]bool{}
			for y := range h {
				s := tuikittest.NewMockScreen(t, 80, h)
				d := withScreen(NewConnectDialog(newTestApp()), s)
				d.Show()
				d.Relayout()
				var st dialogs.Stack
				st.Register(d)
				st.Sync()
				d.focusWidget(d.ddAuth)
				st.Draw(s)
				if y == d.ddAuth.Bounds().Y {
					continue // the control itself: a click closes the list
				}
				st.HandleKey(key(tcell.KeyF4))
				st.Draw(s)
				if !d.ddAuth.OverlayActive() {
					t.Fatal("F4 did not open the list")
				}
				x := d.ddAuth.Bounds().Right() - d.ddAuth.Width() - 1
				drawn := strings.TrimSpace(screenRow(s, y, x, x+d.ddAuth.Width()-1))

				before := d.authMethod()
				st.HandleMouse(tcell.NewEventMouse(x+1, y, tcell.Button1, tcell.ModNone))
				st.HandleMouse(tcell.NewEventMouse(x+1, y, tcell.ButtonNone, tcell.ModNone))
				got := d.authMethod()
				if name := config.AuthMethodName(got); got != before && drawn != name {
					t.Errorf("row %d shows %q but selected %q", y, drawn, name)
				}
				reached[got] = true
			}
			if last := config.AuthMethodName(config.AuthEntraAzCLI); h >= 15 && !reached[config.AuthEntraAzCLI] {
				t.Errorf("no visible row selects %q", last)
			}
		})
	}
}
