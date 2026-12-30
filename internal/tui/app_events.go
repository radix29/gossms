package tui

import (
	"cmp"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/loop"
)

// handleKey processes keyboard events; returns true to quit.
func (a *App) handleKey(ev *tcell.EventKey) (quit bool) {
	// Keyboard navigation ends the OE drag, even if its overlay closes before
	// the pointer is released.
	a.drag.Cancel()
	if !a.schemaMoveRun.Idle() {
		a.schemaMoveRun.Abandon()
	}
	defer a.releaseClipboardMenu()
	if a.detailBrowser != nil {
		a.detailBrowser.grid.ResetParentClickPair()
		if p := a.detailBrowser.objectPane; p != nil {
			p.child.grid.ResetParentClickPair()
		}
	}
	// Log every key while the diagnostics dialog is open, before anything
	// consumes it, including clipboard keys and whatever closes the dialog.
	if kd, ok := builtDialog[*dialogs.KeyDiagnosticsDialog](a); ok && kd.Visible() {
		kd.RecordKey(ev)
	}

	// Folded once here, not just inside tuikit's widgets: the app's own
	// dispatch below (Ctrl+C/X/V, Ctrl+Shift+O) matches the KeyCtrlA..Z form.
	ev = core.NormalizeKey(ev)

	small := a.screenTooSmall()
	if small && ev.Key() != tcell.KeyEscape && ev.Key() != tcell.KeyCtrlQ {
		return false
	}

	// Clipboard shortcuts are handled centrally before dialogs or focus:
	// SetClipboard/GetClipboard are Screen methods, available only here.
	switch ev.Key() {
	case tcell.KeyCtrlC:
		a.copySelection()
		return false
	case tcell.KeyCtrlX:
		a.cutSelection()
		return false
	case tcell.KeyCtrlV:
		a.pasteFromClipboard()
		return false
	// The CUA keys SSMS also binds, on exactly these modifiers. Shift+Delete
	// with nothing selected goes on as a plain Delete.
	case tcell.KeyDelete:
		if t := a.activeClipboardTarget(); ev.Modifiers() == tcell.ModShift && t != nil && t.HasSelection() {
			a.cutSelection()
			return false
		}
	case tcell.KeyInsert:
		switch ev.Modifiers() {
		case tcell.ModCtrl:
			a.copySelection()
			return false
		case tcell.ModShift:
			a.pasteFromClipboard()
			return false
		}
	}

	// The context menu is above the dialogs: one opened from a dialog's field
	// (the Connect dialog's connection string) must get its keys first.
	if a.contextMenu.OverlayActive() {
		a.contextMenu.HandleKey(ev)
		return false
	}
	if a.modals.HandleKey(ev) {
		return false
	}
	if a.menuBar.HandleKey(ev) {
		return false
	}

	if small {
		if ev.Key() == tcell.KeyCtrlQ {
			return a.requestQuit()
		}
		return false
	}

	// Menu items marked Global own their Shortcut app-wide, gated as the
	// menu row is (menu.go); handleGlobalKey has the rest.
	if a.menuBar.DispatchShortcut(ev) {
		return false
	}
	if handled, quit := a.handleGlobalKey(ev); handled {
		return quit
	}

	if a.panels.OverlayActive() {
		a.panels.HandleKey(ev)
		return false
	}

	// Explorer splitter resize (Ctrl+Left/Right), only with explorer focus so
	// the editor keeps word jump.
	if !a.panels.Focused() && a.explorerSplit.HandleKey(ev) {
		a.layoutAll()
		return false
	}

	if !a.panels.Focused() {
		a.explorer.HandleKey(ev)
	} else {
		a.panels.HandleKey(ev)
	}
	return false
}

// handleGlobalKey runs the app-wide shortcuts no Global menu item owns
// (MenuBar.DispatchShortcut runs those first): keys with no menu item, keys
// that do more than their item (Ctrl+Q reports the quit; F3 opens Find with
// nothing to repeat, where Find Next is greyed; Alt+P says why the profiler
// refuses; F5 asks the panel first), and
// focus traversal. handled is false for a key that is not one, or a modifier
// variant that falls through to the focused half (Shift+F10, plain Ctrl+Left).
func (a *App) handleGlobalKey(ev *tcell.EventKey) (handled, quit bool) {
	switch ev.Key() {
	case tcell.KeyCtrlQ:
		// Returns true only if quitting went through; with unsaved panels
		// requestQuit prompts and quits from its callback.
		return true, a.requestQuit()
	case tcell.KeyCtrlO:
		// File > Open owns plain Ctrl+O. Ctrl+Shift+O arrives as
		// KeyCtrlO+ModShift only via core.NormalizeKey on modern-protocol
		// terminals; elsewhere it's plain Ctrl+O. F9 works everywhere.
		if ev.Modifiers()&tcell.ModShift != 0 {
			a.connectDialog().Show()
			return true, false
		}
	case tcell.KeyF3:
		// Ctrl+F3 finds the word under the caret, Shift+F3 steps back; both
		// decorate plain F3.
		switch {
		case ev.Modifiers()&tcell.ModCtrl != 0:
			a.findWordAtCursor()
		case ev.Modifiers()&tcell.ModShift != 0:
			a.findNextInEditor(-1)
		default:
			a.findNextInEditor(1)
		}
		return true, false
	case tcell.KeyF5:
		// A panel overlay owns F5 even when Explorer retains underlying focus.
		// Explorer focused: refresh the selection. Otherwise the active panel
		// sees F5 first (like Tab below), so panels that refresh rather than
		// execute (the Always On dashboard) get it; QueryPanel's F5 executes,
		// unless its dial is in flight (QueryPanel.HandleKey).
		switch {
		case a.panels.OverlayActive():
			a.panels.HandleKey(ev)
		case !a.panels.Focused():
			a.refreshSelected()
		case !a.panels.HandleKey(ev):
			a.executeActiveQuery()
		}
		return true, false
	case tcell.KeyTab, tcell.KeyBacktab:
		if a.panels.OverlayActive() {
			a.panels.HandleKey(ev)
			return true, false
		}
		reverse := ev.Key() == tcell.KeyBacktab || ev.Modifiers()&tcell.ModShift != 0
		// tcell has no KeyCtrlTab: Ctrl(+Shift)+Tab arrive as KeyTab with ModCtrl (and
		// ModShift) on modern-protocol terminals. Elsewhere, including emulators that
		// reserve Ctrl+Tab, they look like plain Tab; Ctrl+Shift+Right/Left and
		// Ctrl+0..9 are the reliable alternatives.
		//
		// Ctrl+Tab cycles focus forward through Object Explorer, the query editor and
		// its results; Ctrl+Shift+Tab reverses.
		switch {
		case ev.Modifiers()&tcell.ModCtrl != 0:
			a.cycleFocus(reverse)
			return true, false
		case !a.panels.Focused():
			a.focusPanels()
			// The panel picks its entry stop by direction: Shift+Tab lands on
			// its last stop, the one a Tab out of it would leave from.
			if panel, ok := a.panels.ActivePanel().(core.FocusEntrant); ok {
				panel.FocusEntry(reverse)
			}
			return true, false
		}
		// Tab/Backtab go to the focused panel first, preserving editor
		// indent/dedent. A refusing panel hands focus back to Explorer.
		if a.panels.HandleKey(ev) {
			return true, false
		}
		if !a.explorerHidden() {
			a.focusExplorer()
		}
		return true, false
	case tcell.KeyRune:
		if ev.Modifiers() == tcell.ModAlt {
			// Alt+1..9 and Alt+0 (the tenth, as F10 follows F9) press the
			// numbered footer buttons.
			if r := core.EvRune(ev); r >= '0' && r <= '9' {
				if a.panels.OverlayActive() {
					a.panels.HandleKey(ev)
				} else if a.statusMenu != nil {
					position := cmp.Or(int(r-'0'), 10)
					a.statusMenu.RunPosition(position, a.contextMenu, a.statusMenuRect)
				}
				return true, false
			}
		}
		// Alt+P is the XEvent Profiler's Standard session, on the connection
		// Object Explorer has selected. Not its menu item's (Global) key: the
		// launch says why it refuses, where the greyed item cannot.
		if ev.Modifiers()&^tcell.ModShift == tcell.ModAlt {
			if r := core.EvRune(ev); r == 'p' || r == 'P' {
				a.launchXEventProfilerActive(xeProfilerKinds[0])
				return true, false
			}
		}
		// Ctrl+0..9 jumps to panel N from the left (Object Explorer Details is
		// 0), only while a panel has focus.
		if a.panels.Focused() && ev.Modifiers()&tcell.ModCtrl != 0 {
			if r := core.EvRune(ev); r >= '0' && r <= '9' {
				a.jumpToPanel(int(r - '0'))
				return true, false
			}
		}
	}
	return false, false
}

func (a *App) handleMouse(ev *tcell.EventMouse) {
	defer a.releaseClipboardMenu()
	// As handleKey: log first, since what the terminal delivered is what this
	// dialog shows.
	if kd, ok := builtDialog[*dialogs.KeyDiagnosticsDialog](a); ok && kd.Visible() {
		kd.RecordMouse(ev)
	}
	mx, my := ev.Position()

	// freshPress is true only for the Button1 event starting a gesture, not
	// tcell's resends while held.
	if a.buttonPress.Release(ev) {
		a.gestureOwner.Release()
	}
	freshPress := a.buttonPress.Fresh(ev)
	// New input abandons a pending picker; its initiating held press/release
	// must still finish without canceling the lookup it just started.
	if !a.schemaMoveRun.Idle() && (freshPress || ev.Buttons()&^tcell.Button1 != tcell.ButtonNone) {
		a.schemaMoveRun.Abandon()
	}
	if db := a.detailBrowser; db != nil {
		reset := func(pane *DetailBrowser) {
			interrupt := ev.Buttons() != tcell.ButtonNone && ev.Buttons() != tcell.Button1
			if freshPress {
				overGrid := a.panels.ActivePanel() == db && pane.grid.Bounds().Contains(mx, my)
				interrupt = interrupt || !overGrid || a.overlaySnapshot() != (overlayStack{})
			}
			if interrupt {
				pane.grid.ResetParentClickPair()
			}
		}
		reset(db)
		if p := db.objectPane; p != nil {
			reset(p.child)
		}
	}

	if a.screenTooSmall() || a.discardMouseGesture {
		if ev.Buttons() == tcell.ButtonNone {
			a.discardMouseGesture = false
			a.drag.Release()
			a.routeRelease(core.ReleaseNowhere(ev))
		} else if ev.Buttons()&^loop.WheelButtons != tcell.ButtonNone {
			a.discardMouseGesture = true
		}
		return
	}

	// An overlay that opened or closed mid-press must not get that button:
	// ModalDialog.ButtonClicked and ContextMenu.HandleMouse treat the first Button1
	// they see as a fresh press, so a resend could activate a button on a dialog a
	// menu action just opened. Releases still pass so latches reset.
	// Wheel ticks may omit Button1 while the router still owns the press.
	if a.gestureOverlay.DropWithHeld(ev, freshPress, a.buttonPress.Held(), a.overlaySnapshot) {
		a.drag.Cancel()
		return
	}

	if qp := a.activeQueryPanel(); freshPress && qp != nil && qp.editor.OverlayActive() {
		defer a.keepPressPastCompletion(ev)
	}

	// A release never takes the early returns below; see routeRelease.
	if ev.Buttons() == tcell.ButtonNone {
		a.routeRelease(ev)
		return
	}
	if ev.Buttons() == tcell.Button2 && a.events.LastButtons()&tcell.Button2 != 0 {
		return
	}

	// An open context menu gets first refusal on every mouse event — ahead of the
	// dialogs too, since one can open over a dialog's field — and decides what
	// closes it: any press outside. A right-click that closed it falls through
	// (core.MouseHandler), so it opens the next menu where it landed instead of
	// needing a second right-click.
	if a.contextMenu.OverlayActive() && a.contextMenu.HandleMouseWithFresh(ev, freshPress, a.buttonPress.Held()) {
		return
	}
	// A fresh right-click on a dialog's text field opens its Cut/Copy/Paste menu
	// (openDialogClipboardMenu) ahead of the dialog's own routing, which mostly
	// answers Button1 alone. Only the press: a held right button resends Button2
	// on every motion, and the menu, once open, takes those above.
	if ev.Buttons() == tcell.Button2 && a.events.LastButtons()&tcell.Button2 == 0 && a.openDialogClipboardMenu(mx, my) {
		return
	}
	if a.modals.HandleMouse(ev) {
		return
	}
	// A closed bar observes outside presses without taking their owner. Its own
	// row still routes below panel overlays.
	if (a.menuBar.OverlayActive() || !a.menuBar.Bounds().Contains(mx, my)) && a.menuBar.HandleMouseWithFresh(ev, freshPress) {
		return
	}
	// Then the active panel's overlay (a grid's cell menu or Show Value popup,
	// the editor's completion list, the tab drop-down), by the same rule: routed
	// by position, a right-click on Object Explorer opened the tree's menu
	// beside the grid's still-open one (layout.OverlayPanel).
	if a.panels.Bounds().W > 0 && core.RouteOverlay(a.panels, ev) {
		return
	}

	// Object Explorer -> editor drag-and-drop: once armed, the drag takes every
	// event ahead of the menu row, status row and splitter, or a drag crossing
	// them pops a menu or Status History. Every Button1 event is swallowed so the
	// drag stays on its node; any other button disarms it. The drop happens on
	// release, in routeRelease.
	if a.drag.Route(ev) {
		return
	}

	// From the arming press to its release, events belong to the region that
	// claimed it, wherever the pointer goes. A mid-gesture wheel tick is swallowed
	// rather than routed to whatever the pointer is over (wheeling while dragging
	// the splitter would scroll the panels).
	if a.gestureOwner.Route(ev, a.routeGesture) {
		return
	}
	w, h := a.screen.Size()
	if w < 20 || h < 5 {
		return
	}

	if a.menuBar.Bounds().Contains(mx, my) {
		a.gestureOwner.Arm(ev, ownerMenuRow)
		a.menuBar.HandleMouseWithFresh(ev, freshPress)
		return
	}

	if a.statusRect.Contains(mx, my) {
		// freshPress, so a drag drifting across the status row doesn't pop the
		// dialog.
		a.gestureOwner.Arm(ev, ownerStatusRow)
		if freshPress {
			a.statusHistoryDialog.Show()
		}
		return
	}
	if a.statusMenuRect.Contains(mx, my) {
		a.gestureOwner.Arm(ev, ownerStatusRow)
		if freshPress && a.statusMenu != nil {
			a.statusMenu.Press(a.statusMenuRect, mx, my, a.contextMenu, a.statusMenuRect)
		}
		return
	}
	// Explorer/panel splitter drag. A collapsed splitter (explorer hidden)
	// takes nothing, and its empty FirstRect fails the hit test below.
	if a.explorerSplit.HandleMouse(ev) {
		a.gestureOwner.Arm(ev, ownerSplitter)
		a.layoutAll()
		return
	}

	left := a.explorerSplit.FirstRect()
	if mx < left.Right() {
		a.gestureOwner.Arm(ev, ownerExplorer)
		if a.panels.Focused() {
			a.focusExplorer()
		}
		// Collapsing can scroll a different row under this coordinate.
		var pressed *explorerNode
		if freshPress {
			pressed = a.explorer.NodeAt(mx, my)
		}
		a.explorer.HandleMouse(ev)
		// Armed from what the press hit (NodeAt), only on a fresh press. Selected() may
		// be a node never touched (a press on the scrollbar, border or blank space
		// leaves the selection), and arming from it drags the wrong object and kills
		// the scrollbar drag.
		if freshPress {
			if n := pressed; n != nil && !n.Retired() && isDraggableNode(n.data.Type) {
				a.drag.Arm(n, mx, my)
			}
		}
		return
	}
	a.gestureOwner.Arm(ev, ownerPanels)
	inertParent := false
	if db := a.detailBrowser; db != nil && a.panels.ActivePanel() == db && ev.Buttons() == tcell.Button1 {
		inertParent = db.inertParentAt(mx, my)
	}
	if !a.panels.Focused() && !inertParent {
		a.focusPanels()
	}
	a.panels.HandleMouse(ev)
}

// keepPressPastCompletion lets a press that dismissed the SQL editor's
// completion popup go on as the drag it began: selecting text, moving the
// splitter, dragging an Explorer node. gestureOverlay would drop the rest of it,
// as the overlays changed under it, but a press outside the popup acted on what
// is underneath, and one on an item is held inert by the editor. Nothing changes
// if any overlay is open now.
func (a *App) keepPressPastCompletion(ev *tcell.EventMouse) {
	if a.overlaySnapshot() != (overlayStack{}) {
		return
	}
	a.gestureOverlay.Drop(ev, true, a.overlaySnapshot)
	// The panel's overlay took the press before any region was armed for it.
	if _, held := a.gestureOwner.Owner(); !held {
		a.gestureOwner.Arm(ev, ownerPanels)
	}
}

// appGestureOwner names the region owning the in-progress gesture; see
// App.gestureOwner.
type appGestureOwner int

const (
	ownerMenuRow appGestureOwner = iota // menu bar / toolbar (row 0)
	ownerStatusRow
	ownerSplitter
	ownerExplorer
	ownerPanels
)

// routeRelease handles a Button1 release. Unlike other events it can't stop at the
// first taker: it resets per-widget mouseDragging latches, and the latch holder
// often isn't where the release would route.
//
// Dialogs open on the press, so they're on the stack when the release arrives.
// Returning early there would leave MenuBar's and Toolbar's latches armed, so the
// next click reads as a resend (same for editor, grid or tree latches when an
// alert pops mid-drag). It's ModalDialog's "a latch must not survive into the
// next showing" rule one layer up.
//
// So the top overlay gets the release first, then every latch owner regardless.
// Off-bounds, each only resets: MenuBar/Toolbar clear their flag off-row; Splitter
// clears dragging; TreeView clears its latch before its bounds check and acts only
// on Button1/Button2; PanelManager forwards any release to the active panel.
func (a *App) routeRelease(ev *tcell.EventMouse) {
	allowDrop := a.overlaySnapshot() == (overlayStack{})
	// Every open dialog gets the release, bottom to top, not only the front one
	// (dialogs.Stack.HandleMouse): a dialog that opened a nested one from a button
	// press never saw its release while the child was up, so the Connect dialog
	// ignored the first click after a Delete confirmation.
	//
	// An open context menu is above the dialogs and takes the event first; the
	// dialogs then get a release nowhere (core.ReleaseNowhere), which resets
	// their latches without lighting hover under the menu.
	modalEv := ev
	if a.contextMenu.OverlayActive() {
		a.contextMenu.HandleMouseWithFresh(ev, false, false)
		modalEv = core.ReleaseNowhere(ev)
	}
	a.modals.HandleMouse(modalEv)

	// Complete a pending Object Explorer drop only if the drag started (moved past
	// the threshold) and no input overlay owns the release. Release disarms it
	// either way; armed, it swallows all later mouse events.
	if n, started := a.drag.Release(); started && allowDrop {
		mx, my := ev.Position()
		a.dropExplorerNode(n, mx, my)
	}

	// Under a dialog or context menu the layer beneath only resets its latches.
	// Pointer motion arrives as ButtonNone too, so the real position would light
	// up the menu bar, toolbar and panels behind the overlay as the pointer
	// crosses them; core.ReleaseNowhere resets the latches and clears any hover.
	base := ev
	if a.modals.Top() != nil || a.contextMenu.OverlayActive() {
		base = core.ReleaseNowhere(ev)
	}
	menuEv := base
	if a.panels.OverlayActive() && !a.menuBar.OverlayActive() {
		menuEv = core.ReleaseNowhere(menuEv)
	}
	a.menuBar.HandleMouseWithFresh(menuEv, false)
	if a.menuBar.OverlayActive() {
		base = core.ReleaseNowhere(base)
	}
	panelEv := base
	if a.panels.OverlayActive() {
		base = core.ReleaseNowhere(base)
	}
	a.explorerSplit.HandleMouse(base)
	a.explorer.HandleMouse(base)
	if a.panels.Bounds().W <= 0 {
		panelEv = core.ReleaseNowhere(panelEv)
	}
	a.panels.HandleMouse(panelEv)
}

// routeGesture delivers held input to its owning native control. The status
// row acts only on fresh presses and consumes the rest of its gesture.
func (a *App) routeGesture(ev *tcell.EventMouse, region appGestureOwner) {
	switch region {
	case ownerMenuRow:
		a.menuBar.HandleMouseWithFresh(ev, false)
	case ownerSplitter:
		if a.explorerSplit.HandleMouse(ev) {
			a.layoutAll()
		}
	case ownerExplorer:
		// Still routed after the [x] hid the explorer mid-gesture: its
		// bounds are empty, and the release clears its own press latch.
		a.explorer.HandleMouse(ev)
	case ownerPanels:
		a.panels.HandleMouse(ev)
	}
}

// overlayStack is the modal layers open at one instant: top dialog (or nil),
// context menu, menu-bar dropdown and the active panel's overlay — the
// snapshot App.gestureOverlay compares by value to detect a change
// mid-gesture.
type overlayStack struct {
	dialog      Dialog
	contextMenu bool
	menuBar     bool
	panels      bool
}

func (a *App) overlaySnapshot() overlayStack {
	return overlayStack{
		dialog:      a.modals.Top(),
		contextMenu: a.contextMenu.OverlayActive(),
		menuBar:     a.menuBar != nil && a.menuBar.OverlayActive(),
		panels:      a.panels.OverlayActive(),
	}
}
