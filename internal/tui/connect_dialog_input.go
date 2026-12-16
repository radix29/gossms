package tui

import (
	"fmt"
	"github.com/radix29/tuikit/dialogs"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/core"
)

// ---------------------------------------------------------------------------
// Input
// ---------------------------------------------------------------------------

// HandleKey routes keyboard events.
func (d *ConnectDialog) HandleKey(ev *tcell.EventKey) bool {
	if !d.Visible() {
		return false
	}

	// While an attempt is in flight every control but Cancel is inert, so the
	// fields can't be edited out from under the connection being made. Escape
	// and Enter both reach Cancel, which is where focus already is; everything
	// else is swallowed rather than passed on, so Tab can't walk into a
	// disabled field.
	if d.connecting {
		switch ev.Key() {
		case tcell.KeyEscape, tcell.KeyEnter:
			d.btnFocus = connectBtnCancel
			d.doButton()
		}
		return true
	}

	// The tabs answer the same keys the query panel's result tabs do.
	if d.tabs.HandleNavigation(ev) {
		return true
	}

	if d.onButtons() {
		return dialogs.ButtonRowKey(ev, &d.btnFocus, connectButtonCount, d.buttonsDisabled(), d.doButton, d.Hide, d.moveFocus)
	}

	before := d.focusedWidget()
	focused := d.focusedScope()
	// Tab and Backtab never reach an editor, which would indent with them:
	// they are the only way out of it (propsheet.EditorRow's rule).
	if _, ok := before.(*editor.Editor); ok {
		switch ev.Key() {
		case tcell.KeyTab:
			d.moveFocus(+1)
			return true
		case tcell.KeyBacktab:
			d.moveFocus(-1)
			return true
		}
	}
	// The focused widget gets the key first (dialogs.FieldRingKey): History
	// its arrows and Enter (connect to the highlighted row), an open list its
	// arrows, Enter and Escape, a closed dropdown Enter (opens it), a
	// checkbox Enter, an editor Enter (a new line). What it declines is the
	// ring's; Enter left over presses Connect.
	dialogs.FieldRingKey(ev, focused, d.doButton, d.Hide, d.moveFocus)
	// setFocus already refreshes when the outer scope changes.
	if focused == d.focusedScope() && before != d.focusedWidget() {
		if !d.onButtons() {
			d.btnFocus = connectBtnConnect
		}
		d.refreshConnStrPreview()
	}
	return true
}

// doButton runs the focused button. Every button but Cancel refuses to act
// while it is drawn gated, so a click or an Enter on a greyed button does
// nothing rather than quietly working anyway.
func (d *ConnectDialog) doButton() {
	if gated := d.buttonsDisabled(); d.btnFocus >= 0 && d.btnFocus < len(gated) && gated[d.btnFocus] {
		if d.btnFocus == connectBtnConnect && !d.connecting {
			d.app.setStatus("Enter a server name to connect")
		}
		return
	}
	switch d.btnFocus {
	case connectBtnConnect:
		if _, _, ok := d.serverParts(); !ok {
			d.app.alertDialog().ShowAlert("Connect",
				fmt.Sprintf("The port in %q must be a number from 1 to 65535",
					strings.TrimSpace(d.fServer.Value())))
			return
		}
		d.startConnect(d.currentOptions())
	case connectBtnNew:
		d.resetForm()
	case connectBtnDelete:
		d.deleteSelectedHistory()
	case connectBtnProfile:
		d.profileSelectedHistory()
	case connectBtnCancel:
		d.Hide()
	}
}

// buttonClicked is ModalDialog.SplitButtonClicked over both button groups,
// answering an index into the whole row.
func (d *ConnectDialog) buttonClicked(ev *tcell.EventMouse) int {
	return d.SplitButtonClicked(ev, connectLeftButtons, connectRightButtons)
}

// HandleMouse routes mouse events; the embedded ModalDialog blocks clicks
// outside its bounds via ConsumeOutsideClick.
func (d *ConnectDialog) HandleMouse(ev *tcell.EventMouse) bool {
	if !d.Visible() {
		return false
	}
	d.TrackPress(ev)
	if ev.Buttons() == tcell.ButtonNone {
		d.gesture.Release()
		d.tabs.HandleMouseWithFresh(ev, false)
		d.history.HandleMouse(ev)
		d.fExtraProps.HandleMouse(ev)
		return true
	}
	if d.connecting {
		if i := d.buttonClicked(ev); i == connectBtnCancel {
			d.btnFocus = connectBtnCancel
			d.doButton()
		}
		return true
	}
	if d.gesture.Route(ev, d.routeMouse) {
		return true
	}
	// Other text fields use the app's clipboard route. Only this editor has
	// its own menu; a declined right-click must not focus a field under a list.
	if ev.Buttons() == tcell.Button2 {
		if !d.tabs.OverlayActive() && d.tabs.ActiveContent() == d.fConnStrPreview && d.fConnStrPreview.Bounds().Contains(ev.Position()) {
			d.setFocus(dialogs.IndexOfFocusable(d.focusable, d.tabs))
			d.tabs.HandleMouseWithFresh(ev, false)
		}
		return true
	}
	if d.tabs.OverlayActive() {
		d.gesture.Arm(ev, d.tabs)
		if d.tabs.HandleMouseWithFresh(ev, d.FreshPress(ev)) {
			return true
		}
	}
	if d.ConsumeOutsideClick(ev) {
		d.gesture.Arm(ev, nil)
		return true
	}
	if ev.Buttons() == tcell.Button1 && !d.FreshPress(ev) {
		return true
	}
	if ev.Buttons() == tcell.Button1 {
		if i := d.buttonClicked(ev); i >= 0 {
			d.gesture.Arm(ev, nil)
			d.btnFocus = i
			d.doButton()
			return true
		}
	}
	mx, my := ev.Position()
	for i, scope := range d.focusable {
		if bounded, ok := scope.(core.Bounded); ok && bounded.Bounds().Contains(mx, my) {
			d.gesture.Arm(ev, scope)
			if ev.Buttons() == tcell.Button1 {
				d.setFocus(i)
			}
			before := d.focusedWidget()
			d.routeMouse(ev, scope)
			if before != d.focusedWidget() {
				d.refreshConnStrPreview()
			}
			return true
		}
	}
	d.gesture.Arm(ev, nil)
	return true
}

func (d *ConnectDialog) routeMouse(ev *tcell.EventMouse, scope focusable) {
	if scope == d.tabs {
		d.tabs.HandleMouseWithFresh(ev, d.FreshPress(ev))
	} else if mouse, ok := scope.(core.MouseHandler); ok {
		mouse.HandleMouse(ev)
	}
}

func (d *ConnectDialog) cancelInput() {
	if owner, cancelled := d.gesture.Cancel(); cancelled {
		d.routeMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0), owner)
	}
}
