package tui

import (
	"github.com/radix29/tuikit/dialogs"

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
			d.ButtonGroup().Run(connectBtnCancel)
		}
		return true
	}

	// The tabs answer the same keys the query panel's result tabs do.
	if d.tabs.HandleNavigation(ev) {
		return true
	}

	if d.onButtons() {
		return d.ButtonGroup().HandleKey(ev)
	}

	before := d.focusedWidget()
	focused := d.focusedScope()
	// Tab and Backtab never reach an editor, which would indent with them:
	// they are the only way out of it (propsheet.EditorRow's rule).
	if _, ok := before.(*editor.Editor); ok {
		if dir := core.TabDirection(ev); dir != 0 {
			d.moveFocus(dir)
			return true
		}
	}
	// The focused widget gets the key first (dialogs.FieldRingKey): History
	// its arrows and Enter (connect to the highlighted row), an open list its
	// arrows, Enter and Escape, a closed dropdown Enter (opens it), a
	// checkbox Enter, an editor Enter (a new line). What it declines is the
	// ring's; Enter left over presses Connect.
	dialogs.FieldRingKey(ev, focused, d.ButtonGroup().RunFocused, d.Hide, d.moveFocus)
	// setFocus already refreshes when the outer scope changes.
	if focused == d.focusedScope() && before != d.focusedWidget() {
		if !d.onButtons() {
			d.ButtonGroup().SetFocusedID(connectBtnConnect)
		}
		d.refreshConnStrPreview()
	}
	return true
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
		d.ddTheme.HandleMouse(ev)
		return true
	}
	if d.connecting {
		d.HandleButtonGroupMouse(ev)
		return true
	}
	if d.gesture.Route(ev, d.routeMouse) {
		return true
	}
	if d.ddTheme.OverlayActive() {
		d.gesture.Arm(ev, d.ddTheme)
		// The list ignores right-clicks; the preview underneath must too.
		if d.ddTheme.HandleMouse(ev) || ev.Buttons() == tcell.Button2 {
			return true
		}
	}
	// The preview has its own menu; other fields use the app's clipboard route.
	if ev.Buttons() == tcell.Button2 && !d.tabs.OverlayActive() &&
		d.tabs.ActiveContent() == d.fConnStrPreview && d.fConnStrPreview.Bounds().Contains(ev.Position()) {
		d.setFocus(dialogs.IndexOfFocusable(d.focusable, d.tabs))
		d.tabs.HandleMouseWithFresh(ev, false)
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
		if d.ButtonGroup().HitTest(ev.Position()) {
			d.gesture.Arm(ev, nil)
			d.HandleButtonGroupMouse(ev)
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
			d.routeMouse(ev, scope)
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
