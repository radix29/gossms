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

// On a terminal shorter than the dialog, a click in the open Authentication
// list picks the method drawn on that row. At 80x15 the ninth method's row was
// drawn as the dialog's border and still selected it.
func TestConnectDialogSmallTerminalClickPicksTheDrawnMethod(t *testing.T) {
	for h := 14; h <= connectDialogHeight; h++ {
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
