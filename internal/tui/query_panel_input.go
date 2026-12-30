package tui

import (
	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
)

// HandleKey routes keys to result tab switching (Ctrl+PgUp/PgDn), F5 execute, or
// whichever of the editor/results grid last got a mouse click (resultsFocused).
// The splitter's Ctrl+Up/Down resize gets first refusal only while the results
// grid holds focus; while the editor holds it, Ctrl+arrows must reach the
// editor's word-jump/line-select bindings instead of being swallowed for resize.
func (p *QueryPanel) HandleKey(ev *tcell.EventKey) bool {
	// The results grid's context menu or "Show Value" popup, if open, must get every
	// key unconditionally: both are centred on the whole screen
	// (controls.DataGrid.DrawOverlay), independent of resultsFocused, so otherwise
	// their keys (Shift+arrows, Ctrl+A, Escape) would fall through to the editor
	// whenever it holds focus.
	if p.resultsShown && p.tabs.OverlayActive() {
		return p.tabs.HandleKey(ev)
	}
	// Same for the SQL editor's completion popup: it floats over the editor's rect
	// independently of resultsFocused, so it must get every key before
	// F5/Ctrl+PgUp/splitter routing can misroute one meant for it. F5, Ctrl+Enter
	// and Ctrl+R never are: left to the editor, F5 and Ctrl+R did nothing while
	// suggestions showed, and Ctrl+Enter typed a line break.
	if p.editor.OverlayActive() {
		if ev.Key() != tcell.KeyF5 && ev.Key() != tcell.KeyCtrlR && !core.IsCtrlEnter(ev) {
			return p.editor.HandleKey(ev)
		}
		p.editor.CloseCompletion()
	}
	if ev.Key() == tcell.KeyF5 {
		// A no-op while the panel's dial is in flight, as Query > Execute is
		// greyed: handleGlobalKey hands F5 to the panel, so this is its only gate.
		if !p.connecting() {
			p.Execute()
		}
		return true
	}
	// Ctrl+R reloads this panel's autocomplete inventory, only while the editor holds
	// focus (as Ctrl+Up/Down's resultsFocused gating below), so it doesn't collide
	// with a future results-grid binding on the same key.
	if ev.Key() == tcell.KeyCtrlR && !p.resultsFocused {
		p.refreshCompletionCache()
		return true
	}
	// Ctrl+Enter selects the T-SQL statement at the cursor
	// (selectStatementAtCursor), the first step toward "execute current
	// statement"; it only selects. In an XML, JSON or text panel it does nothing,
	// but is still consumed: the editor would type a line break.
	//
	// Two encodings must be accepted. A terminal with a modern keyboard protocol
	// reports Enter with Ctrl held. Every other terminal (xfce4-terminal and the VTE
	// family) sends a bare LF (0x0A), which tcell decodes as KeyCtrlJ since plain
	// Enter is CR (0x0D). KeyCtrlJ isn't KeyEnter, so handling only the first made
	// the key do nothing on an ordinary terminal, while Menu > Query > Execute at
	// Cursor kept working. core.IsCtrlEnter accepts both; nothing here binds
	// Ctrl+J, so its LF reading costs nothing.
	if core.IsCtrlEnter(ev) {
		p.selectStatementAtCursor()
		return true
	}
	// Ctrl+PgUp/PgDn cycle the result tabs. Like Ctrl+Tab (app_events), the Ctrl
	// modifier is reported only by terminals with a modern keyboard protocol;
	// elsewhere they stay plain PgUp/PgDn and fall through to the editor.
	if p.tabs.HandleNavigation(ev) {
		return true
	}
	if !p.resultsFocused {
		// A no-op dedent still belongs to the SQL editor, not the focus ring.
		return p.editor.HandleKey(ev) || ev.Key() == tcell.KeyTab || ev.Key() == tcell.KeyBacktab
	}
	if p.splitter.HandleKey(ev) {
		p.layoutChildren()
		return true
	}
	if p.onMessagesTab() && ev.Key() == tcell.KeyEnter && ev.Modifiers() == tcell.ModNone {
		if row, _ := p.messages.CursorPos(); p.goToMessageLine(row) {
			return true
		}
	}
	if p.tabs.HandleKey(ev) {
		return true
	}
	if ev.Key() == tcell.KeyEscape {
		p.setResultsFocused(false)
		return true
	}
	return false
}

// setResultsFocused switches keyboard focus between the editor and results grid,
// updating both sub-regions' visual focus state (syncFocusVisuals).
func (p *QueryPanel) setResultsFocused(v bool) {
	p.resultsFocused = v
	p.syncFocusVisuals()
}

// enterCtrlCycle selects the stop App's Ctrl+Tab cycle enters the panel at:
// the results in reverse when there is a result to show, otherwise the editor.
func (p *QueryPanel) enterCtrlCycle(reverse bool) {
	p.setResultsFocused(reverse && p.result != nil)
}

// stepCtrlCycle takes the cycle's inner step: results to editor in reverse,
// even with no result, or editor to results forward when there is a result.
// false, with the selection unchanged, means the cycle leaves the panel.
func (p *QueryPanel) stepCtrlCycle(reverse bool) bool {
	if reverse != p.resultsFocused || !reverse && p.result == nil {
		return false
	}
	p.setResultsFocused(!reverse)
	return true
}

// FocusedClipboardTarget preserves the editor/results ring and gives only the
// visible page's overlay precedence over the SQL editor.
func (p *QueryPanel) FocusedClipboardTarget() core.ClipboardTarget {
	if p.resultsShown && (p.resultsHasFocus() || p.tabs.OverlayActive()) {
		return p.tabs.FocusedClipboardTarget()
	}
	return p.editor
}

// OverlayActive implements layout.OverlayPanel: one of the three overlays
// HandleMouse gives first refusal to is open.
func (p *QueryPanel) OverlayActive() bool {
	return p.resultsShown && p.tabs.OverlayActive() || p.editor.OverlayActive()
}

// HandleMouse routes mouse events to the splitter (drag), result tabs,
// editor, results grid, or results-text view.
func (p *QueryPanel) HandleMouse(ev *tcell.EventMouse) bool {
	if ev.Buttons() == tcell.ButtonNone {
		p.dragZone.Release()
		if !p.resultsShown {
			p.tabs.HandleMouseWithFresh(core.ReleaseNowhere(ev), false)
			return core.ReleaseMouse(ev, p.editor, p.splitter)
		}
		return core.ReleaseMouse(ev, p.tabs, p.editor, p.splitter)
	}
	_, held := p.dragZone.Owner()
	// Same reasoning as the OverlayActive check at the top of HandleKey: the
	// popup/menu can overlap the editor's rect, so it must get every mouse event
	// (including the drag-release after a click-drag selection inside it) before
	// position-based routing hands the click to the editor.
	if p.resultsShown && p.tabs.OverlayActive() {
		p.dragZone.Arm(ev, qZoneResults)
		p.setResultsFocused(true)
		return p.tabs.HandleMouseWithFresh(ev, !held)
	}
	// Same reasoning, for the SQL editor's own completion popup.
	if p.editor.OverlayActive() {
		handled := p.editor.HandleMouse(ev)
		if handled && !held {
			// The press may have closed the popup: the rest of it is still the editor's.
			p.dragZone.Arm(ev, qZoneEditor)
		}
		return handled
	}
	mx, my := ev.Position()
	// Everything from the press that armed dragZone through its release belongs to
	// the sub-region that claimed it, wherever the pointer drifts (including out of
	// the panel's columns), which is why this outranks the bounds check. See the
	// field's doc comment.
	//
	// A wheel tick mid-gesture is swallowed rather than routed, as in
	// App.handleMouse's gestureOwner and PropertySheet's dragZone: it isn't part of
	// the gesture, and positional routing would hand it to whichever sub-region the
	// pointer drifted over. App's gestureOwner (armed as ownerPanels for any press in
	// this column) swallows it one level up today, so this is belt-and-braces, but
	// the invariant belongs to whoever owns the gesture, not a caller that might stop
	// arming one.
	if p.dragZone.Route(ev, p.routeDrag) {
		return true
	}
	if r := p.frame.Bounds(); mx < r.X || mx >= r.X+r.W {
		return false
	}
	if p.resultsShown && p.splitter.HandleMouse(ev) {
		p.layoutChildren()
		p.dragZone.Arm(ev, qZoneSplitter)
		return true
	}
	// A left- or right-click decides which sub-region owns keyboard focus from now on
	// (resultsFocused), as ordinary click-to-focus, and is the only way focus moves
	// into the results grid (Escape is the way out, see HandleKey).
	if ev.Buttons() == tcell.Button1 || ev.Buttons() == tcell.Button2 {
		if p.editor.HandleMouse(ev) {
			p.dragZone.Arm(ev, qZoneEditor)
			p.setResultsFocused(false)
			return true
		}
		p.wentToLine = false
		if p.resultsShown && p.tabs.Bounds().Contains(mx, my) {
			p.dragZone.Arm(ev, qZoneResults)
			contentPress := p.tabs.Rects().Content.Contains(mx, my)
			handled := p.tabs.HandleMouseWithFresh(ev, true)
			// Except the double-click on an error in Messages that just sent the caret to
			// its line: that hands focus to the editor, and this click must not take it back.
			if handled && contentPress {
				p.setResultsFocused(!p.wentToLine)
			}
			return handled
		}
		p.dragZone.Arm(ev, qZoneUnclaimed)
		return p.frame.HandleHeaderMouse(ev, true)
	}
	if p.editor.HandleMouse(ev) {
		return true
	}
	return p.resultsShown && p.tabs.HandleMouseWithFresh(ev, true)
}

// routeDrag delivers a held-Button1 event to the sub-region that armed the
// gesture. The TabGroup owns capture within the lower results region.
func (p *QueryPanel) routeDrag(ev *tcell.EventMouse, zone queryDragZone) {
	switch zone {
	case qZoneSplitter:
		if p.splitter.HandleMouse(ev) {
			p.layoutChildren()
		}
	case qZoneEditor:
		p.editor.HandleMouse(ev)
	case qZoneResults:
		p.tabs.HandleMouseWithFresh(ev, false)
	}
}
