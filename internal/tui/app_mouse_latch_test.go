package tui

import (
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/tuikittest"
)

// newLatchTestApp builds an App with the menu/toolbar row widgets and one alert
// dialog to open from a button.
func newLatchTestApp() *App {
	a := newTestApp()
	a.setScreen(tuikittest.NewScreen(100, 30))
	a.menuBar = controls.NewMenuBar()
	a.toolbar = controls.NewToolbar()
	a.menuBar.SetToolbar(a.toolbar)
	a.contextMenu = &controls.ContextMenu{}
	installDialog(a, dialogs.NewAlertDialog())
	a.modals.Register(a.alertDialog())
	a.explorerSplit = newVerticalSplitter()
	a.explorerSplit.SetBounds(0, 1, 100, 28)
	return a
}

// testClickAt drives handleMouse as Run's loop does, with modals.Sync
// between events, so a dialog opened on the press is on the stack when the
// release arrives.
func (a *App) testClickAt(x, y int) {
	a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
	a.modals.Sync()
	a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	a.modals.Sync()
}

// A dialog-opening toolbar button must not leave Toolbar latched, or the next
// click reads as a resend and does nothing.
func TestToolbarClickWorksAfterDialogOpeningClick(t *testing.T) {
	a := newLatchTestApp()

	fired := 0
	a.toolbar.SetButtons([]controls.ToolbarButton{
		{Icon: "X", Tooltip: "Opens a dialog", Action: func() {
			fired++
			a.alertDialog().ShowAlert("Test", "hi")
		}},
	})
	a.menuBar.SetBounds(0, 0, 100)
	a.toolbar.SetBounds(0, 0, 100)

	// One button (icon width 1 plus a pad column each side), right-aligned in
	// 100 columns: columns 97..99.
	const buttonX = 98

	a.testClickAt(buttonX, 0)
	if fired != 1 {
		t.Fatalf("first click fired the action %d times, want 1", fired)
	}
	a.alertDialog().Hide()
	a.modals.Sync()

	a.testClickAt(buttonX, 0)
	if fired != 2 {
		t.Errorf("click after a dialog-opening one fired the action %d times, want 2 "+
			"(Toolbar.mouseDragging left latched by the swallowed release)", fired)
	}
}

func TestMenuRowRoutesHeldInputToNativeToolbar(t *testing.T) {
	a, screen := newStatusTestApp(t, 100, 30)
	const firstTip, secondTip = "FIRST HELD TOOLBAR", "SECOND HELD TOOLBAR"
	var calls [2]int
	a.toolbar.SetButtons([]controls.ToolbarButton{
		{Icon: "X", Tooltip: firstTip, Action: func() { calls[0]++ }},
		{Icon: "Y", Tooltip: secondTip, Action: func() { calls[1]++ }},
	})
	a.menuBar.Draw(screen)
	firstX, firstY, firstFound := screen.Find("X")
	secondX, secondY, secondFound := screen.Find("Y")
	if !firstFound || !secondFound {
		t.Fatal("setup did not draw both native toolbar buttons")
	}
	mouse := func(x, y int, buttons tcell.ButtonMask) {
		a.handleMouse(tcell.NewEventMouse(x, y, buttons, tcell.ModNone))
		a.modals.Sync()
	}
	hasHint := func(tip string) bool {
		s := tuikittest.NewScreen(100, 30)
		a.menuBar.DrawOverlay(s)
		_, _, found := s.Find(tip)
		return found
	}
	mouse(firstX, firstY, tcell.Button1)
	if calls != [2]int{1, 0} || !hasHint(firstTip) {
		t.Fatal("toolbar press did not activate and show its real native hint")
	}
	mouse(secondX, secondY, tcell.Button1)
	if calls != [2]int{1, 0} || !hasHint(secondTip) || hasHint(firstTip) {
		t.Fatal("held motion within the toolbar failed to move its native hint or repeated an action")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyF10, "", 0))
	a.modals.Sync()
	if !a.menuBar.OverlayActive() || hasHint(firstTip) || hasHint(secondTip) {
		t.Fatal("keyboard menu did not replace the held toolbar hint")
	}
	mouse(secondX, secondY, tcell.Button1)
	a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
	a.modals.Sync()
	mouse(secondX, secondY, tcell.Button1)
	if calls != [2]int{1, 0} || hasHint(secondTip) {
		t.Fatal("keyboard overlay changes revived the retired toolbar gesture")
	}
	mouse(80, 10, tcell.Button1)
	if hasHint(firstTip) || hasHint(secondTip) {
		t.Fatal("held pointer leaving the menu row did not reach the native toolbar")
	}
	mouse(secondX, secondY, tcell.WheelDown)
	mouse(2, 0, tcell.Button1)
	if calls != [2]int{1, 0} || a.menuBar.OverlayActive() {
		t.Fatal("held toolbar input repeated its action or transferred into a menu")
	}
	mouse(80, 10, tcell.ButtonNone)
	a.testClickAt(secondX, secondY)
	if calls != [2]int{1, 1} {
		t.Fatal("the first fresh toolbar click after the held gesture was lost")
	}
}

func TestKeyboardMenuDoesNotTakeHeldWheelFromExplorer(t *testing.T) {
	for _, tc := range []struct {
		name    string
		buttons tcell.ButtonMask
	}{
		{"wheel only", tcell.WheelDown},
		{"wheel with held button", tcell.Button1 | tcell.WheelDown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, s := newStatusTestApp(t, 100, 12)
			const first = "EXTERNAL HELD FIRST"
			items := make([]controls.MenuItem, 24)
			for i := range items {
				items[i] = controls.MenuItem{Label: "Filler", Action: func() {}}
			}
			items[0].Label = first
			a.menuBar.OnBeforeOpen = nil
			a.menuBar.SetMenus([]controls.Menu{{Label: "Edit", Items: items}})
			a.handleMouse(tcell.NewEventMouse(2, 5, tcell.Button1, 0))
			if owner, held := a.gestureOwner.Owner(); !held || owner != ownerExplorer {
				t.Fatal("setup: the original press was not captured by Explorer")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyF10, "", 0))
			a.draw()
			x, y, found := s.Find(first)
			if !a.menuBar.OverlayActive() || !found {
				t.Fatal("setup: keyboard did not open a populated, scrollable menu")
			}
			a.handleMouse(tcell.NewEventMouse(x+1, y+1, tc.buttons, 0))
			a.draw()
			if _, _, found := s.Find(first); !found {
				t.Fatal("wheel from the old held gesture scrolled the new keyboard menu")
			}
			a.handleMouse(tcell.NewEventMouse(x+1, y+1, tcell.ButtonNone, 0))
			a.handleMouse(tcell.NewEventMouse(x+1, y+1, tcell.WheelDown, 0))
			a.draw()
			if _, _, found := s.Find(first); found {
				t.Fatal("first independent wheel after release did not scroll the menu")
			}
		})
	}
}

func TestKeyboardMenuDoesNotTakeOutsideRightHeldWheel(t *testing.T) {
	a, s := newStatusTestApp(t, 100, 12)
	const first = "RIGHT EXTERNAL FIRST"
	calls := 0
	items := make([]controls.MenuItem, 24)
	for i := range items {
		items[i] = controls.MenuItem{Label: "Filler", Action: func() { calls++ }}
	}
	items[0].Label = first
	a.menuBar.OnBeforeOpen = nil
	a.menuBar.SetMenus([]controls.Menu{{Label: "Edit", Items: items}})
	a.handleMouse(tcell.NewEventMouse(2, 5, tcell.Button2, 0))
	if a.contextMenu.OverlayActive() || a.menuBar.OverlayActive() {
		t.Fatal("setup: outside right press unexpectedly opened a menu")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyF10, "", 0))
	a.draw()
	x, y, found := s.Find(first)
	if !a.menuBar.OverlayActive() || !found {
		t.Fatal("setup: F10 did not open a populated, scrollable menu")
	}
	a.handleMouse(tcell.NewEventMouse(x+1, y+1, tcell.WheelDown, 0))
	a.draw()
	if _, _, found := s.Find(first); !found || !a.menuBar.OverlayActive() || calls != 0 {
		t.Fatal("wheel from the old outside right press changed the keyboard menu")
	}
	a.handleMouse(tcell.NewEventMouse(x+1, y+1, tcell.ButtonNone, 0))
	a.handleMouse(tcell.NewEventMouse(x+1, y+1, tcell.WheelDown, 0))
	a.draw()
	if _, _, found := s.Find(first); found {
		t.Fatal("first independent wheel after release did not scroll")
	}
	a.handleMouse(tcell.NewEventMouse(x+1, y+1, tcell.WheelUp, 0))
	a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	if calls != 1 || a.menuBar.OverlayActive() {
		t.Fatal("first fresh action after right release did not work")
	}
}

func TestClosedMenuRowKeepsPanelOverlayPriority(t *testing.T) {
	a, s := newStatusTestApp(t, 100, 30)
	a.menuBar.OnBeforeOpen = nil
	a.menuBar.SetMenus([]controls.Menu{{Label: "File", Items: []controls.MenuItem{{Label: "Action"}}}})
	a.detailBrowser.showRows([]string{"Value"}, [][]string{{"Original popup value"}}, nil)
	a.focusPanels()
	a.layoutAll()
	a.draw()
	a.detailBrowser.grid.ShowValue()
	a.draw()
	x, y, found := s.Find("File")
	if !found || y != 0 || !a.panels.OverlayActive() {
		t.Fatal("setup: real grid viewer or menu-row target is missing")
	}
	a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	if a.menuBar.OverlayActive() {
		t.Fatal("closed menu row stole the click from the active native panel overlay")
	}
	a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
}

func TestDeferredContextMenuUsesRouterPressVerdict(t *testing.T) {
	for _, tc := range []struct {
		name    string
		buttons tcell.ButtonMask
	}{
		{"held button", tcell.Button1},
		{"held wheel", tcell.WheelDown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, s := newStatusTestApp(t, 100, 14)
			oldCalls, newCalls := 0, 0
			items := make([]controls.MenuItem, 24)
			for i := range items {
				items[i] = controls.MenuItem{Label: "Deferred filler", Action: func() { newCalls++ }}
			}
			items[0].Label = "DEFERRED FIRST"
			a.contextMenu.Show(10, 2, []controls.MenuItem{{
				Label: "QUEUE REPLACEMENT", Action: func() {
					oldCalls++
					a.wake.Queue(func() { a.contextMenu.Show(50, 2, items) })
				},
			}})
			a.draw()
			x, y, found := s.Find("QUEUE REPLACEMENT")
			if !found {
				t.Fatal("setup: original menu action is not drawn")
			}
			a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			if oldCalls != 1 || a.contextMenu.OverlayActive() || !a.buttonPress.Held() {
				t.Fatal("setup: original action did not close with a held router press")
			}
			drainUntil(t, a, a.contextMenu.OverlayActive, "deferred replacement menu")
			a.draw()
			x, y, found = s.Find("DEFERRED FIRST")
			if !found {
				t.Fatal("setup: queued callback did not draw the replacement source")
			}
			a.handleMouse(tcell.NewEventMouse(x, y, tc.buttons, 0))
			a.draw()
			if _, _, found := s.Find("DEFERRED FIRST"); !found || !a.contextMenu.OverlayActive() || newCalls != 0 {
				t.Fatal("held router input activated or scrolled the deferred replacement")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
			if newCalls != 0 || !a.contextMenu.OverlayActive() {
				t.Fatal("held router input selected a deferred replacement action")
			}
			a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
			if tc.buttons == tcell.WheelDown {
				a.handleMouse(tcell.NewEventMouse(x, y, tcell.WheelDown, 0))
				a.draw()
				if _, _, found := s.Find("DEFERRED FIRST"); found {
					t.Fatal("first independent wheel after release did not scroll")
				}
				a.handleMouse(tcell.NewEventMouse(x, y, tcell.WheelUp, 0))
			}
			a.testClickAt(x, y)
			if newCalls != 1 || oldCalls != 1 || a.contextMenu.OverlayActive() {
				t.Fatal("first fresh deferred replacement click did not work")
			}
		})
	}
}

// Same latch on the menu bar: a dialog-opening item must not stop the next
// header click opening its dropdown.
func TestMenuBarOpensAfterDialogOpeningItem(t *testing.T) {
	a := newLatchTestApp()
	a.menuBar.SetMenus([]controls.Menu{{
		Label: "File",
		Items: []controls.MenuItem{{Label: "Thing", Action: func() {
			a.alertDialog().ShowAlert("Test", "hi")
		}}},
	}})
	a.menuBar.SetBounds(0, 0, 100)
	a.toolbar.SetBounds(0, 0, 100)

	a.testClickAt(2, 0) // open the File menu
	if !a.menuBar.OverlayActive() {
		t.Fatal("File menu did not open on the first click")
	}
	a.testClickAt(2, 2) // activate "Thing", which opens the alert
	if !a.alertDialog().Visible() {
		t.Fatal("the menu item's action did not open the dialog")
	}
	a.alertDialog().Hide()
	a.modals.Sync()

	a.testClickAt(2, 0)
	if !a.menuBar.OverlayActive() {
		t.Error("menu header click after a dialog-opening menu item did not open the menu " +
			"(MenuBar.mouseDragging left latched by the swallowed release)")
	}
}

// releaseCountingDialog records the releases it is handed.
type releaseCountingDialog struct {
	dialogs.ModalDialog
	releases int
}

func (d *releaseCountingDialog) Draw(tcell.Screen)              {}
func (d *releaseCountingDialog) HandleKey(*tcell.EventKey) bool { return true }
func (d *releaseCountingDialog) HandleMouse(ev *tcell.EventMouse) bool {
	if ev.Buttons() == tcell.ButtonNone {
		d.releases++
	}
	return true
}

// A release reaches every open dialog, not only the front one. A dialog that
// opens a nested one from a button press never sees the release while the
// child is up, so its ModalDialog button latch stayed set and the next press
// was refused as a continuation of the click that opened the child — the
// Connect dialog ignored the first click after a Delete confirmation.
func TestReleaseReachesEveryOpenDialog(t *testing.T) {
	a := newLatchTestApp()
	bottom, top := &releaseCountingDialog{}, &releaseCountingDialog{}
	for _, d := range []*releaseCountingDialog{bottom, top} {
		d.InitModal("t", 20, 10)
		d.SetScreen(a.screen)
		d.Show()
	}
	a.modals = dialogs.Stack{}
	a.modals.Register(bottom)
	a.modals.Register(top)
	a.modals.Sync()

	a.handleMouse(tcell.NewEventMouse(1, 1, tcell.ButtonNone, tcell.ModNone))

	if bottom.releases != 1 {
		t.Errorf("the buried dialog got %d releases, want 1", bottom.releases)
	}
	if top.releases != 1 {
		t.Errorf("the front dialog got %d releases, want 1", top.releases)
	}
}
