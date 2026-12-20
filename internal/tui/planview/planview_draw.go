package planview

import (
	"fmt"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gokit/textutil"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

// Draw renders the tab bar, statement selector (when shown), and the
// active tab's content.
func (v *PlanView) Draw(s tcell.Screen) {
	clip := core.NewClipScreen(s)
	clip.SetClip(v.rect)
	s = clip
	v.commandTools()
	v.syncSummaryCopyHook()
	v.tabs.ToolsText = v.notice
	if v.activeTab() == TabXML {
		v.tabs.ToolsText = "Full plan XML (all statements)"
	}
	v.tabs.Right = ""
	if v.active && !v.tabs.ContentFocused() {
		v.tabs.Right = "Left/Right: view"
	}
	v.tabs.DrawContent(s)
	v.drawStatementBar(s)
	v.drawMissingIndexBanner(s)
	v.drawLiveRow(s)
	if st := v.currentStatement(); st != nil && v.metricsRect.H > 0 {
		v.drawStatementMetrics(s, st)
	}
	if v.findRect.H > 0 {
		// The Find row hangs off the selected Find Operators cell: one ground,
		// read at draw time so a theme switch repaints it.
		ground := theme.StyleToolCellSelected()
		core.FillRect(s, v.findRect, ' ', ground)
		if v.findRect.W >= 10 {
			v.find.SetToolbarGround(ground)
			v.find.Draw(s)
			x := v.find.Bounds().Right() + 1
			if v.findToolsRect.W > 0 {
				findTools := v.findTools()
				findTools.DrawOnGround(s, v.findToolsRect, ground, nil, false)
				x = v.findToolsRect.Right() + 1
			}
			core.DrawTextClipped(s, x, v.findRect.Y, max(0, v.findRect.Right()-x), ground.Bold(false), v.searchIndicatorText())
		}
	}
	if v.summaryHeaderRect.H > 0 {
		drawPaneHeader(s, v.summaryHeaderRect, v.summaryCaption()+"  |  Enter: Show in Plan", "")
	}
	switch {
	case v.err != nil:
		v.drawMessage(s, fmt.Sprintf("Error parsing execution plan: %v", v.err))
	case v.plan == nil && v.liveOn && v.liveNote != "":
		v.drawWrappedMessage(s, v.liveNote)
	case v.plan == nil && v.liveOn:
		v.drawMessage(s, "Waiting for the running statement's plan…")
	case v.plan == nil:
		v.drawMessage(s, "No execution plan loaded")
	}
	if v.plan == nil && v.active {
		s.HideCursor()
	}
}

// DrawOverlay renders Form tooltips and the summary grid's
// popups. Call it after every other widget in the frame has drawn: they
// float free of the grid's rect, so later drawing paints over them. Hosts
// (QueryPanel, PlanPanel) call it at the end of their Draw, as for DataGrid/
// Editor overlays.
func (v *PlanView) DrawOverlay(s tcell.Screen) {
	if !v.menu.OverlayActive() {
		v.tabs.DrawOverlay(s)
	}
	v.menu.DrawOverlay(s)
}

// OverlayActive reports whether one of those popups is showing. It carries
// controls.DataGrid.OverlayActive's contract outward: while true, a host must
// give PlanView exclusive first refusal of every key and mouse event, or input
// meant for a popup goes to whatever sits under it. PlanView applies the same
// rule in HandleKey/HandleMouse.
func (v *PlanView) OverlayActive() bool {
	return v.menu.OverlayActive() || v.tabs.OverlayActive()
}

// drawMessage fills the content area with one line of placeholder or error text.
func (v *PlanView) drawMessage(s tcell.Screen, msg string) {
	st := theme.StylePanel()
	core.FillRect(s, v.tabs.Rects().Content, ' ', st)
	if v.tabs.Rects().Content.H > 0 && v.tabs.Rects().Content.W > 2 {
		core.DrawTextClipped(s, v.tabs.Rects().Content.X+1, v.tabs.Rects().Content.Y, v.tabs.Rects().Content.W-2, st, msg)
	}
}

// drawWrappedMessage is drawMessage for a note longer than a line, wrapped
// to the content width (SetLiveNote's explanations).
func (v *PlanView) drawWrappedMessage(s tcell.Screen, msg string) {
	st := theme.StylePanel()
	core.FillRect(s, v.tabs.Rects().Content, ' ', st)
	if v.tabs.Rects().Content.W <= 2 {
		return
	}
	for i, line := range core.WrapTextLimit(msg, v.tabs.Rects().Content.W-2, v.tabs.Rects().Content.H) {
		core.DrawTextClipped(s, v.tabs.Rects().Content.X+1, v.tabs.Rects().Content.Y+i, v.tabs.Rects().Content.W-2, st, line)
	}
}

// arrowRects returns the ◀ and ▶ hit-test rectangles for the statement
// selector, matching drawStatementBar's column layout exactly.
func (v *PlanView) arrowRects() (prev, next core.Rect) {
	x0 := v.stmtRect.X + 1
	mid := fmt.Sprintf(" Statement %d/%d ", v.stmtIdx+1, len(v.plan.Statements))
	x1 := x0 + core.DisplayWidth("◀")
	x2 := x1 + core.DisplayWidth(mid)
	return core.Rect{X: x0, Y: v.stmtRect.Y, W: x1 - x0, H: 1},
		core.Rect{X: x2, Y: v.stmtRect.Y, W: core.DisplayWidth("▶"), H: 1}
}

// drawStatementBar renders the "◀ Statement i/n ▶  cost%  statement text"
// row, shown only for a multi-statement plan (see layout).
func (v *PlanView) drawStatementBar(s tcell.Screen) {
	if v.stmtRect.H != 1 {
		return
	}
	pal := theme.Active()
	st := tcell.StyleDefault.Background(pal.PanelBg).Foreground(pal.Text)
	core.FillRect(s, v.stmtRect, ' ', st)

	stmt := v.plan.Statements[v.stmtIdx]
	prev, next := v.arrowRects()
	core.DrawText(s, prev.X, prev.Y, st, "◀")
	core.DrawText(s, prev.X+prev.W, prev.Y, st,
		fmt.Sprintf(" Statement %d/%d ", v.stmtIdx+1, len(v.plan.Statements)))
	core.DrawText(s, next.X, next.Y, st, "▶")

	rest := fmt.Sprintf("  %.0f%%  %s", v.statementCostPct(v.stmtIdx), textutil.Collapse(stmt.Text))
	restX := next.X + next.W
	if w := v.stmtRect.Right() - restX; w > 0 {
		core.DrawTextClipped(s, restX, v.stmtRect.Y, w, st, rest)
	}
}
