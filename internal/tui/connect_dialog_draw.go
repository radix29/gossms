package tui

import (
	"fmt"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

// ---------------------------------------------------------------------------
// Drawing and layout
// ---------------------------------------------------------------------------

// layoutFields positions every control for the current pane mode. Both modes
// are computed here rather than in Draw, so the mouse code reads the same
// geometry that was painted.
func (d *ConnectDialog) layoutFields() {
	if d.Rect() != d.layoutRect {
		d.cancelInput()
		d.layoutRect = d.Rect()
	}
	wasTwoPane := d.twoPane
	d.twoPane = d.Rect().W >= connectTwoPaneWidth
	inner := d.InnerRect()
	// The last row content may use: the separator sits one above the button
	// row, and nothing a dialog draws belongs at or below it.
	bottom := d.ButtonRowY() - 2

	rx := inner.X + 1
	d.paneRuleX = -1
	if d.twoPane {
		d.paneRuleX = inner.X + connectHistoryPane
		rx = d.paneRuleX + 2
		d.historyHeaderY = inner.Y
		listY := inner.Y + 2
		d.history.SetBounds(inner.X, listY, connectHistoryPane, max(0, bottom-listY+1))
	} else {
		d.history.SetBounds(0, 0, 0, 0)
	}
	d.rightX = rx
	w := max(0, min(connectRightWidth, inner.Right()-rx))

	// The Custom Properties section is anchored to the bottom of the pane, so
	// it stays put as the tab above it changes height.
	d.extraPropsLabelY = max(inner.Y, bottom-3)
	d.fExtraProps.SetBounds(rx, d.extraPropsLabelY+1, w, max(0, bottom-d.extraPropsLabelY))
	d.tabs.SetBounds(rx, inner.Y, w, max(0, d.extraPropsLabelY-1-inner.Y))
	if d.focusable == nil || wasTwoPane != d.twoPane {
		d.rebuildFocusable()
	}
}

// drawButtonRow paints both button groups, laid out together so a clamped
// dialog drops the left group to the row below rather than overlapping them.
func (d *ConnectDialog) drawButtonRow(s tcell.Screen) {
	d.DrawSplitButtons(s, connectLeftButtons, connectRightButtons, d.btnFocus, d.buttonsDisabled())
}

// Draw renders the dialog.
func (d *ConnectDialog) Draw(s tcell.Screen) {
	if !d.Visible() {
		return
	}
	d.DrawBase(s)

	labelStyle := theme.StyleDialog()

	if d.twoPane {
		d.drawHistoryPane(s, labelStyle)
	}
	d.tabs.BarStyle = labelStyle
	d.tabs.CaptionStyle = labelStyle
	d.tabs.SeparatorStyle = theme.StyleDialogLine()
	d.tabs.DrawContent(s)

	d.drawSection(s, "Custom Properties", d.extraPropsLabelY)
	d.fExtraProps.Draw(s)

	d.DrawSeparator(s)
	d.drawButtonRow(s)
	// After the buttons, never before: on a clamped rect DrawButtonsGated
	// clears the whole button row, which would wipe the spinner.
	d.drawConnecting(s, labelStyle)

	// Drawn last, so neither dropdown's open list is painted over by the
	// fields and buttons below it.
	d.tabs.DrawOverlay(s)
}

// drawHistoryPane renders the saved-connection list, its count header and the
// vertical rule dividing it from the tabbed pane.
func (d *ConnectDialog) drawHistoryPane(s tcell.Screen, labelStyle tcell.Style) {
	core.DrawTextClipped(s, d.InnerRect().X, d.historyHeaderY, connectHistoryPane,
		labelStyle.Bold(true), fmt.Sprintf("Recent Connections (%d)", len(d.historyConns)))
	ruleStyle := theme.StyleDialogLine()
	for y := d.InnerRect().Y; y <= d.ButtonRowY()-2; y++ {
		core.DrawText(s, d.paneRuleX, y, ruleStyle, "│")
	}
	d.history.Draw(s)
}

// drawSection draws a titled horizontal rule across the tabbed pane.
func (d *ConnectDialog) drawSection(s tcell.Screen, title string, y int) {
	ruleStyle := theme.StyleDialogLine()
	titleStyle := theme.StyleDialogHighlight()
	core.DrawHLine(s, d.rightX, y, d.fExtraProps.Bounds().W, ruleStyle)
	core.DrawText(s, d.rightX+1, y, titleStyle, " "+title+" ")
}

// drawConnecting paints the spinner and its label in the gap between Profile...
// and the right-hand button group.
//
// The label is clipped to what is left before that group. A one-pane dialog is
// only just wide enough for the four buttons, and drawn last — after
// DrawButtonsGated, so the spinner survives a clamped rect's row clear — an
// unclipped "Connecting..." painted over the leading '[' of New.
func (d *ConnectDialog) drawConnecting(s tcell.Screen, style tcell.Style) {
	if !d.connecting {
		return
	}
	// Between the two groups: Delete and Profile... hold the left end of the
	// row, unless a narrow terminal dropped them to the row below.
	l := d.SplitButtonLayout(connectLeftButtons, connectRightButtons)
	if l.GapW <= 0 {
		return
	}
	x, y := l.GapX, l.RightY
	connectSpinner.DrawSince(s, x, y, style, d.connectStarted)
	lx := x + connectSpinner.Width() + 1
	core.DrawText(s, lx, y, style, core.Truncate(d.connectLabel, max(0, l.GapX+l.GapW-lx)))
}
