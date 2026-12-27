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
	if d.twoPane {
		d.paneRuleX = inner.X + connectHistoryPane
		rx = d.paneRuleX + 2
		listY := inner.Y + 2
		d.history.SetBounds(inner.X, listY, connectHistoryPane, max(0, bottom-listY+1))
	} else {
		d.history.SetBounds(0, 0, 0, 0)
	}
	d.rightX = rx
	w := max(0, min(connectRightWidth, inner.Right()-rx))

	// The Custom Properties and Appearance sections are anchored to the bottom
	// of the pane, so they stay put as the tab above them changes height. On a
	// short terminal Custom Properties gives up editor rows, then the blank
	// rows above the sections, to keep connectMinFieldRows in the tab; past
	// that the tab shrinks (to one scrolling field row at 80x12, where it once
	// had none). One editor row and the Theme row always stay, so both keep
	// their focus stop and click.
	rows := max(0, bottom-inner.Y+1)
	spare := rows - connectTabChromeRows - connectMinFieldRows - 3 // -3: two rules, Theme
	editorRows := min(connectExtraPropsRows, max(1, spare-2))
	gaps := max(0, spare-editorRows)
	gap, themeGap := min(1, gaps), min(1, max(0, gaps-1))
	d.themeLabelY = max(inner.Y, bottom-1)
	d.ddTheme.SetBounds(rx, d.themeLabelY+1)
	propsBottom := d.themeLabelY - 1 - themeGap
	d.extraPropsLabelY = max(inner.Y, propsBottom-editorRows)
	d.fExtraProps.SetBounds(rx, d.extraPropsLabelY+1, w, max(0, propsBottom-d.extraPropsLabelY))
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
	dialogs.DrawSectionRule(s, d.rightX, d.themeLabelY, d.fExtraProps.Bounds().W, "Appearance")
	d.ddTheme.Draw(s)

	d.DrawSeparator(s)
	d.DrawButtonGroup(s)
	// After the buttons, never before: on a clamped rect DrawButtonGroup
	// clears the whole button row, which would wipe the spinner.
	d.drawConnecting(s)

	// Drawn last, so no open dropdown list is painted over by the fields and
	// buttons below it.
	d.tabs.DrawOverlay(s)
	d.ddTheme.DrawOverlay(s)
}

// drawHistoryPane renders the saved-connection list, its count header and the
// vertical rule dividing it from the tabbed pane.
func (d *ConnectDialog) drawHistoryPane(s tcell.Screen, labelStyle tcell.Style) {
	core.DrawTextClipped(s, d.InnerRect().X, d.InnerRect().Y, connectHistoryPane,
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
