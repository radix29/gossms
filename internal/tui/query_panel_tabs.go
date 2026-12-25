package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gokit/slicex"
	"github.com/radix29/gokit/textenc"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

// messagesHighlighter colors an entire line in the Messages tab red when it
// belongs to an error message (query.Message.IsError and the parallel
// messageErrorLines slice built in renderActiveTab).
func (p *QueryPanel) messagesHighlighter(doc *editor.Document, idx int) []editor.ColorRun {
	if idx >= len(p.messageErrorLines) || !p.messageErrorLines[idx] {
		return nil
	}
	pal := theme.Active()
	errStyle := tcell.StyleDefault.Background(pal.EditorBg).Foreground(pal.Error)
	return []editor.ColorRun{{Start: 0, Len: len(doc.Line(idx)), Style: errStyle}}
}

// onMessagesTab reports whether the active tab is Messages rather than a
// result-set grid or execution plan.
func (p *QueryPanel) onMessagesTab() bool {
	return p.tabs.ActiveContent() == p.messages
}

// tabCount returns how many result tabs there are (the count resultTabs would
// return), without allocating or formatting labels. See resultTabs for what each
// index means.
func (p *QueryPanel) tabCount() int {
	if p.planView != nil && p.result == nil {
		return 2 // Execution Plan, Messages
	}
	if p.result == nil {
		return 0
	}
	n := len(p.result.Sets) + 1 // result set(s) + Messages
	if p.planView != nil {
		n++ // Execution Plan, inserted before Messages
	}
	return n
}

// messagesTabIndex returns the Messages tab's index (always the last, per
// resultTabs' ordering), or -1 when there are no tabs at all.
func (p *QueryPanel) messagesTabIndex() int {
	if n := p.tabCount(); n > 0 {
		return n - 1
	}
	return -1
}

// textTabActive reports whether the active child renders a result set as plain
// text (Query > Results To Text) rather than the grid.
func (p *QueryPanel) textTabActive() bool {
	return p.result != nil && p.tabs.ActiveContent() == p.resultsText
}

// planTabActive reports whether the active tab is the graphical Execution Plan
// view rather than Messages or a Results tab (onMessagesTab, resultTabs).
// Estimated mode (p.result == nil) puts it first; Actual mode (p.result and
// p.planView both set, see setResultPlan) puts it right after the Results tab(s).
func (p *QueryPanel) planTabActive() bool {
	return p.planView != nil && p.tabs.ActiveContent() == p.planView
}

// bindResultTabs replaces the page bindings when results, plans or mode change.
// Result pages borrow one control; Messages and PlanView are explicit children.
func (p *QueryPanel) bindResultTabs(selected int) {
	labels := p.resultTabs()
	pages := make([]controls.TabPage, len(labels))
	planIndex := len(labels) - 2
	for i, label := range labels {
		pages[i] = controls.TabPage{Label: label}
		switch {
		case i == p.messagesTabIndex():
			pages[i].Content = p.messages
		case p.planView != nil && i == planIndex:
			pages[i].Content = p.planView
		default:
			pages[i].HideFooter = p.resultsMode != ResultsModeText
		}
	}
	var shared controls.TabContent = p.results
	if p.resultsMode == ResultsModeText && p.result != nil {
		shared = p.resultsText
	}
	if len(pages) == 0 {
		// Before a result exists the grid still displays execution/connection notices.
		pages = []controls.TabPage{{HideFooter: true}}
	}
	p.tabs.Layout.Hidden = len(labels) == 0
	p.tabs.Navigation.Paging = len(labels) > 0
	p.tabs.SetSharedContent(shared)
	p.tabs.SetPages(pages)
	p.layoutChildren()
	if p.tabs.ActiveIndex() == selected {
		p.renderActiveTab()
	} else {
		p.tabs.SetActiveIndex(selected)
	}
}

// resultTabs returns the tab labels for the last result: one per result set
// ("Results" alone when there's only one), plus Messages, with "Execution Plan"
// inserted depending on how planView got populated (setEstimatedPlan and
// setResultPlan): alone with Messages when there's no real result (Estimated mode,
// which never runs the query, and a Live Query Statistics run still executing,
// whose tab is labelled for it, planTabLabel), or between the Results tab(s) and
// Messages in Actual mode ("Include Actual Execution Plan"; planTabActive mirrors
// this ordering).
func (p *QueryPanel) resultTabs() []string {
	if p.planView != nil && p.result == nil {
		return []string{p.planTabLabel(), "Messages"}
	}
	if p.result == nil {
		return nil
	}
	tabs := make([]string, 0, len(p.result.Sets)+2)
	if len(p.result.Sets) == 1 {
		tabs = append(tabs, "Results")
	} else {
		for i := range p.result.Sets {
			tabs = append(tabs, fmt.Sprintf("Results %d", i+1))
		}
	}
	if p.planView != nil {
		tabs = append(tabs, p.planTabLabel())
	}
	return append(tabs, "Messages")
}

// planTabLabel is the plan tab's label: "Live Query Statistics" while a run with
// that toggle on is executing (startLiveStats), "Execution Plan" once the actual
// plan replaces it, and for every other plan.
func (p *QueryPanel) planTabLabel() string {
	if p.planView != nil && p.planView.Live() {
		return "Live Query Statistics"
	}
	return "Execution Plan"
}

// renderActiveTab loads the active tab's content into the results grid or
// resultsText editor, honouring the panel's Grid/Text results mode.
func (p *QueryPanel) renderActiveTab() {
	res := p.result
	if res == nil {
		return
	}
	// +2 to convert the Options dialog's "max default cell length" (a character
	// count) into a column-width clamp, matching computeColWidths's header-width
	// convention of content width + 1 column of padding on each side.
	p.results.SetMaxCellWidth(p.app.cfg.MaxCellLength + 2)
	if p.onMessagesTab() {
		p.setMessages(res.Messages)
		return
	}
	if p.planTabActive() {
		return // planView draws itself; nothing to push into it
	}
	set, ok := p.activeResultSet()
	if !ok {
		return
	}
	if p.resultsMode == ResultsModeText {
		p.showResultsText(set)
		return
	}
	p.showResultSet(set)
}

// setMessages installs msgs into the Messages tab's read-only editor. A message's
// Text may itself span lines (a detailed SQL Server error), so each is split
// first, keeping messageErrorLines and messageLines per rendered line in step with
// what SetText produces: it ends a line at a CRLF and a lone CR too, so those are
// folded to "\n" before the split. Shared by a normal query's Messages
// tab (renderActiveTab) and the execution-plan paths, which report a compile
// failure the same way.
func (p *QueryPanel) setMessages(msgs []query.Message) {
	var textLines []string
	var errLines []bool
	var lineNos []int
	for _, m := range msgs {
		for l := range strings.SplitSeq(textenc.NormalizeEOL(m.Text), "\n") {
			textLines = append(textLines, l)
			errLines = append(errLines, m.IsError)
			lineNos = append(lineNos, m.Line)
		}
	}
	p.messageErrorLines = errLines
	p.messageLines = lineNos
	p.messages.SetText(strings.Join(textLines, "\n"))
}

// goToMessageLine moves the query editor's caret to the line the error on the
// Messages pane's line idx points at, and focuses the editor: Enter or a
// double-click there, as SSMS's double-click on an error. Reports whether idx had
// a line to go to; anything else (a notice, an error inside a procedure) is left
// to the pane.
//
// The line is where the error was when the script ran: an edit since then can
// leave it pointing elsewhere, as in SSMS.
func (p *QueryPanel) goToMessageLine(idx int) bool {
	if idx < 0 || idx >= len(p.messageLines) || p.messageLines[idx] <= 0 {
		return false
	}
	line := p.messageLines[idx]
	p.editor.GoToLine(line - 1)
	p.setResultsFocused(false)
	p.wentToLine = true
	p.app.setStatus(fmt.Sprintf("Line %d", line))
	return true
}

// textKey is what one Results to Text rendering depends on: the set (a result and
// a tab in it), the column cap, and the tab width a cell's own tabs expand to.
type textKey struct {
	result         *query.Result
	tab, max, tabW int
}

// textKeyNow is the key of the rendering the active tab wants now.
func (p *QueryPanel) textKeyNow() textKey {
	maxW := p.app.cfg.MaxTextColumnLength
	if maxW <= 0 { // a Config not from config.Load
		maxW = config.DefaultMaxTextColumnLength
	}
	return textKey{result: p.result, tab: p.tabs.ActiveIndex(), max: maxW, tabW: p.resultsText.IndentWidth()}
}

// textSyncCells is the largest set, in cells, that Results to Text formats on the
// UI goroutine. A million rows of eight columns took 2.1 s to format, 1.1 s to
// install through SetText and 370 ms more in the first Draw, with input frozen;
// below this it is a few tens of milliseconds, and a "Formatting..." flash would
// cost more than it saves.
const textSyncCells = 100_000

// showResultsText puts set into the resultsText editor: from the memo when it was
// the last one rendered, formatted in place when small, otherwise formatted off
// the UI goroutine behind a placeholder and installed when it lands if the tab
// still wants it. A run for the same rendering already in flight is left to
// finish, so switching away and back mid-format does not throw the work away.
func (p *QueryPanel) showResultsText(set query.ResultSet) {
	p.tabs.CancelPageInput(p.tabs.ActiveIndex())
	key := p.textKeyNow()
	if m := &p.textMemo; m.lines != nil && m.key == key {
		p.resultsText.SetLineBuffer(m.lines)
		return
	}
	if len(set.Rows)*max(len(set.Columns), 1) <= textSyncCells {
		lines, _ := formatResultsAsText(context.Background(), set, key.max, key.tabW)
		p.textMemo.key, p.textMemo.lines = key, lines
		p.resultsText.SetLineBuffer(lines)
		return
	}
	p.resultsText.SetText(fmt.Sprintf("Formatting %d rows as text...", len(set.Rows)))
	if p.textFormatting() {
		return
	}
	// Rooted at Background because formatting reads no connection: the rows are
	// already in memory, and a disconnect leaves them worth showing. The latest still
	// cancels it on a newer rendering, a new run, or a close.
	ctx, token := p.textRun.Begin(context.Background())
	p.textRunKey = key
	repair := func() { p.textRun.Done(token) }
	p.app.safegoRepair("formatting results as text", repair, func() {
		lines, err := formatResultsAsText(ctx, set, key.max, key.tabW)
		p.app.postAndWake(func() {
			if !p.textRun.Done(token) || err != nil {
				return
			}
			p.textMemo.key, p.textMemo.lines = key, lines
			if p.textTabActive() && p.textKeyNow() == key {
				p.tabs.CancelPageInput(p.tabs.ActiveIndex())
				p.resultsText.SetLineBuffer(lines)
			}
		})
	})
}

// textFormatting reports whether the rendering the active tab wants is being
// formatted off the UI goroutine right now.
func (p *QueryPanel) textFormatting() bool {
	return !p.textRun.Idle() && p.textRunKey == p.textKeyNow()
}

// textCancelEvery is how many rows formatResultsAsText formats between checks of
// its context: often enough that a superseded run stops within a few
// milliseconds, rarely enough that the check costs nothing.
const textCancelEvery = 4096

// formatResultsAsText renders set as SSMS's Results To Text look: a header row, a
// dashed separator, then one line per data row, each column padded to its widest
// value.
//
// No column is wider than maxW; a longer value or header is cut to it with no
// ellipsis, as SSMS does. Uncapped, one megabyte-long cell padded every row of its
// result to a megabyte.
//
// It builds a LineBuffer rather than a string so a large set can be formatted,
// split and measured entirely off the UI goroutine (showResultsText). A cancelled
// ctx stops it with ctx's error.
func formatResultsAsText(ctx context.Context, set query.ResultSet, maxW, tabW int) (*editor.LineBuffer, error) {
	widths := slicex.Map(set.Columns, func(c string) int { return core.DisplayWidthAtMost(c, maxW) })
	for r, row := range set.Rows {
		if r%textCancelEvery == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		for i, cell := range row {
			if w := core.DisplayWidthAtMost(cell, maxW); w > widths[i] {
				widths[i] = w
			}
		}
	}
	// Numeric columns' values right-aligned, as SSMS's text results do; headers
	// stay left.
	right := make([]bool, len(widths))
	for i := range min(len(right), len(set.ColumnTypes)) {
		right[i] = resultColumnIsNumeric(set.ColumnTypes[i])
	}
	lines := editor.NewLineBuffer(tabW)
	var sb strings.Builder
	writeRow := func(cells []string, align bool) {
		sb.Reset()
		for i, cell := range cells {
			if i > 0 {
				sb.WriteByte(' ')
			}
			if align && right[i] {
				sb.WriteString(core.PadLeft(cell, widths[i]))
			} else {
				sb.WriteString(core.PadRight(cell, widths[i]))
			}
		}
		lines.AppendText(sb.String())
	}
	writeRow(set.Columns, false)
	seps := slicex.Map(widths, func(w int) string { return strings.Repeat("-", w) })
	writeRow(seps, false)
	for r, row := range set.Rows {
		if r%textCancelEvery == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		writeRow(row, true)
	}
	return lines, nil
}
