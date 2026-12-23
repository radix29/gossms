package tui

import (
	"fmt"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/widgets"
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
	wasHistoryStop := d.historyStop()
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
	// it stays put as the tab above it changes height. On a short terminal it
	// gives up editor rows, then the blank row above it, until the tab shows
	// connectMinFieldRows; at its full height the tab had none at 80x12. One
	// editor row always stays, so the section keeps its focus stop and click.
	rows := max(0, bottom-inner.Y+1)
	spare := rows - connectTabChromeRows - connectMinFieldRows - 1 // -1: the rule
	editorRows := min(connectExtraPropsRows, max(1, spare-1))
	gap := min(1, max(0, spare-editorRows))
	d.extraPropsLabelY = max(inner.Y, bottom-editorRows)
	d.fExtraProps.SetBounds(rx, d.extraPropsLabelY+1, w, max(0, bottom-d.extraPropsLabelY))
	d.tabs.SetBounds(rx, inner.Y, w, max(0, d.extraPropsLabelY-gap-inner.Y))
	if d.focusable == nil || wasHistoryStop != d.historyStop() {
		d.rebuildFocusable()
	}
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

	dialogs.DrawSectionRule(s, d.rightX, d.extraPropsLabelY, d.fExtraProps.Bounds().W, "Custom Properties")
	d.fExtraProps.Draw(s)

	d.DrawSeparator(s)
	d.DrawButtonGroup(s)
	// After the buttons, never before: on a clamped rect DrawButtonGroup
	// clears the whole button row, which would wipe the spinner.
	d.drawConnecting(s)

	// Drawn last, so neither dropdown's open list is painted over by the
	// fields and buttons below it.
	d.tabs.DrawOverlay(s)
}

// drawHistoryPane renders the saved-connection list, its count header and the
// vertical rule dividing it from the tabbed pane.
func (d *ConnectDialog) drawHistoryPane(s tcell.Screen, labelStyle tcell.Style) {
	core.DrawTextClipped(s, d.InnerRect().X, d.historyHeaderY, connectHistoryPane,
		theme.StyleTitleWeight(labelStyle), fmt.Sprintf("Recent Connections (%d)", len(d.historyConns)))
	ruleStyle := theme.StyleDialogLine()
	core.DrawVLine(s, d.paneRuleX, d.InnerRect().Y, max(0, d.ButtonRowY()-1-d.InnerRect().Y), ruleStyle)
	d.history.Draw(s)
}

// drawConnecting borrows the actual free gap after the button group is drawn.
func (d *ConnectDialog) drawConnecting(s tcell.Screen) {
	if !d.connecting {
		return
	}
	l := d.ButtonGroup().Layout()
	region := widgets.StateRegion{
		Rect: core.Rect{X: l.GapX, Y: l.RightY, W: l.GapW, H: 1},
		StateOptions: widgets.StateOptions{
			Frame: func() widgets.StateFrame {
				return widgets.StateFrame{Text: d.connectLabel, BusySince: d.connectStarted, Animate: true}
			},
			Spinner: connectSpinner,
		},
	}
	region.Draw(s)
}
