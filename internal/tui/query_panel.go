package tui

import (
	"context"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gokit/textenc"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/planview"
	"github.com/radix29/gossms/internal/tui/sqledit"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/theme"
)

// ResultsMode selects how QueryPanel renders a successful result set —
// matching SSMS's Query > Results To Grid/Text/File.
type ResultsMode int

const (
	ResultsModeGrid ResultsMode = iota
	ResultsModeText
	ResultsModeFile
)

// QueryPanel holds a SQL editor above a results area, separated by a resizable
// horizontal Splitter. Once a query has run, the results area grows a tab bar:
// one tab per result set plus a Messages tab (PRINT output, rows-affected
// counts, errors). It implements layout.Panel.
type QueryPanel struct {
	frame       *layout.TitleFrame
	title       string
	editor      *editor.Editor
	results     *controls.DataGrid
	messages    *editor.Editor     // read-only; backs the Messages tab (see onMessagesTab)
	resultsText *editor.Editor     // read-only; backs Results To Text (see renderActiveTab, textTabActive)
	planView    *planview.PlanView // nil until the first Show Estimated/Actual Execution Plan; see planTabActive
	splitter    *layout.Splitter
	active      bool

	// The connection row and its database picker (query_panel_database.go).
	connectionHeader *controls.HeaderBar

	// resultsShown is false until the first run, or the first notice a run attempt
	// leaves (showResultsPane): until then the editor takes the whole panel and the
	// splitter, tab bar and results are neither laid out nor drawn, as in SSMS. An
	// empty grid there drew a lone "|" header over a separator in every new window.
	// Once shown, the pane stays.
	resultsShown bool
	conn         *db.ServerConn // nil = none; may outlive a disconnect
	database     string         // the session's DB_NAME() as of its last run
	app          *App

	// session is the one SQL Server session every run of this panel executes on,
	// taken out of conn's pool by connectForQueryPanel; nil exactly when conn is nil
	// or closed. conn itself still serves IntelliSense. See query.Session.
	session *query.Session

	// connectingTo is the server connectForQueryPanel is still dialling for this
	// panel, "" when none. Connecting is async and an Entra login fetches a token
	// first, so a new window can sit unconnected for seconds. Without it, F5 in that
	// gap reports "No active connection" and a second Reconnect starts a second dial
	// whose connection the first one's result overwrites.
	connectingTo string
	// connectingDB is the database that dial asked for ("" for the login's default),
	// cleared with connectingTo. qp.database stays the previous connection's until
	// the dial succeeds.
	connectingDB string
	// connectRun is the in-flight dial: a newer one or Close supersedes it, and
	// its late result closes the connection instead of installing it.
	connectRun latest
	// profile is the saved profile conn was opened from, "" for none: the
	// connection bar's name for the server. Kept here because conn's own options
	// carry the database the panel opened in, which matches no saved entry when
	// it differs from the profile's.
	profile string

	// tranCount is the session's @@TRANCOUNT as its last run left it, deciding
	// whether closing, reconnecting or quitting must first ask to commit. Nothing
	// else runs on the session between runs, so it goes stale only if the session
	// dies, which rolls the transaction back.
	tranCount int
	// tranUnknown is set when a run's post-run state read failed (timeout, SET
	// NOEXEC ON, an empty answer): tranCount is then from before that run, which
	// may have opened a transaction, so the close, reconnect and quit prompts treat
	// the session as possibly holding one (confirmOpenTransactions re-reads first).
	// Cleared by the next state that is read, and with the session.
	tranUnknown bool

	filePath    string      // last path used by Save; "" if never saved
	savedText   string      // editor text as of the last save/load; compared by Dirty; set only by markSaved
	fileStamp   fileStamp   // filePath on disk as last read or written; see saveQueryPanel
	resultsMode ResultsMode // Grid/Text/File — set via Query menu

	// lang is what the editor's text is written in: it picks the highlighter,
	// Edit > Format Document's formatter and whether T-SQL's editing rules apply
	// (setLanguage). Set only through setLanguage, so they never disagree; the zero value, SQL, matches NewQueryPanel's editor.
	lang format.Language

	// dirty caches Dirty's answer for document version dirtyVer; dirtyValid
	// false forces a recompute (markSaved clears it).
	dirty      bool
	dirtyVer   uint64
	dirtyValid bool

	// fileEnc and fileEOL are how the opened file was encoded on disk, so Save
	// writes it back in the same shape rather than converting to LF-separated UTF-8.
	// Zero values suit a panel with no file. See decodeTextFile.
	fileEnc textenc.Encoding
	fileEOL textenc.EOL
	// fileLossy says filePath holds bytes that could not be decoded, shown as
	// U+FFFD: saving over it destroys them, so saveQueryPanel asks.
	fileLossy bool

	// runMode is the resultsMode the in-flight or most recent execution started
	// under, snapshotted by runQuery. Anything that must agree with how that run went
	// reads this, not resultsMode, which the Query menu can change mid-run.
	runMode ResultsMode

	result *query.Result // last execution's result; nil until first run
	tabs   *controls.TabGroup

	// sorts is the column order picked for each grid tab of result, with a header
	// click or the cell menu (query_panel_sort.go).
	sorts resultSorts

	// runText is the script last run, whose table Copy As INSERT names.
	runText string

	// textMemo is the last Results to Text rendering and what it was rendered from,
	// so switching back to a set already seen reuses it (formatting is a pass over
	// every cell). A result's sets never change once setResult installs it, so
	// textKey is the whole key.
	textMemo struct {
		key   textKey
		lines *editor.LineBuffer
	}

	// textRun formats a set too large to format on the UI goroutine, and textRunKey
	// is the rendering it is producing; see showResultsText.
	textRun    latest
	textRunKey textKey

	// sortRun sorts a set too large to sort on the UI goroutine, and sortRunKey is
	// the order it is producing; see setResultSort.
	sortRun    latest
	sortRunKey sortRunKey

	// formatRun is a Format Document too large to run on the UI goroutine,
	// and formatJob what it read, for abandonStaleFormat (nil when none);
	// see formatActiveDocument.
	formatRun latest
	formatJob *formatJob

	// execStart marks when the in-flight execution began, read by
	// updateResultsStatus for the live elapsed timer, which the execDone ticker wakes
	// the event loop to repaint.
	execStart time.Time

	// progress is the in-flight run's live row counter, non-nil only while a query
	// (not an estimated plan, which scans no rows) is executing. The executor
	// goroutine bumps it as rows are scanned and resultsStatusText reads it on the UI
	// goroutine (query.Progress), so "Executing..." shows how much has loaded.
	progress *query.Progress

	// resultsNotice is a one-shot message ("No query to execute", "Not connected")
	// outranking the computed status in updateResultsStatus until the next execution
	// starts. Without it the next Draw recomputes the line from the last real result
	// before the user sees it.
	resultsNotice string

	// messageErrorLines marks which rendered line of p.messages belongs to an error
	// message; built in renderActiveTab alongside the text, one entry per line so it
	// stays in sync with a message spanning several lines. Read by
	// messagesHighlighter.
	messageErrorLines []bool

	// messageLines is messageErrorLines's partner: per rendered line, the 1-based
	// editor line its error points at (query.Message.Line), 0 for none. Read by
	// goToMessageLine.
	messageLines []int

	// wentToLine is set by goToMessageLine, so the click that called it (through
	// the Messages editor's OnDoubleClick) leaves focus in the query editor
	// instead of taking it for the results area. Reset before each press.
	wentToLine bool

	// resultsFocused tracks which sub-region gets keyboard input: false (default) the
	// editor, true the results grid; set by whichever a click last landed in. It also
	// gates the splitter's Ctrl+Up/Down resize to the results grid, as
	// App.handleKey gates the explorer splitter to explorer focus; otherwise it
	// steals Ctrl+Up/Down from the editor.
	resultsFocused bool

	// dragZone is the sub-region that claimed the Button1 press being held. tcell resends Button1 on every motion while the
	// button is down, and the results tab bar sits a row below the splitter, itself
	// directly below the editor, so a text-selection drag heading down out of the
	// editor would grab the splitter and then flip the active tab on every motion.
	// Mirrors propsheet.PropertySheet.dragZone; released on ButtonNone.
	dragZone core.Gesture[queryDragZone]

	// completionBuf is the flattened editor text sqlCompletionCandidates scans, kept
	// across keystrokes so a large script isn't re-copied on each one (see
	// sqlparse.FlattenLinesInto). Valid only within one call.
	completionBuf []rune

	// completionPrefix makes that scan's batch-boundary pass incremental, resuming
	// from the last boundary above the edit instead of relexing the whole prefix per
	// keystroke (sqlparse.PrefixCache). Unlike completionBuf it stays live *across*
	// calls and needs no reset: it falls back to a full scan whenever it cannot
	// justify a resume.
	completionPrefix sqlparse.PrefixCache

	// completionBatch does the same for the batch-wide temp-table and table-variable
	// scan: it diffs the text against the last scan's and re-lexes only the changed
	// window (sqlparse.BatchCache). Also live across calls, never reset.
	completionBatch sqlparse.BatchCache

	// nameMarks are the script's table names, for underlining the unknown ones
	// (query_panel_names.go).
	nameMarks nameMarks

	executing bool
	cancel    context.CancelFunc
	// ending is "Committing" or "Rolling back" while endTransactions holds the
	// latch (executing, no cancel), "Checking" while recheckTransactions does, ""
	// otherwise; CancelExecution reads it.
	ending string

	// liveRun is the in-flight run's Live Query Statistics poller, idle when the run
	// has none. See query_panel_live.go.
	liveRun latest

	// execDone is closed when the in-flight run's goroutine exits, telling launch's
	// App.animateUntil ticker to stop. Both execute paths close it from a defer, so a
	// panic can't leave the ticker waking the event loop every second for the life of
	// the process.
	execDone chan struct{}
}

// queryDragZone names the QueryPanel sub-region that owns the in-progress mouse
// gesture; see the dragZone field.
type queryDragZone int

const (
	qZoneSplitter queryDragZone = iota
	qZoneEditor
	qZoneResults
	// qZoneUnclaimed is a press no sub-region wanted. It still owns the gesture, so
	// the repeats are swallowed rather than landing wherever the pointer drifts.
	qZoneUnclaimed
)

// NewQueryPanel creates a query panel bound to the given App (for connection
// lookup and status updates) and titled accordingly.
func NewQueryPanel(app *App, title string) *QueryPanel {
	results := controls.NewDataGrid()
	results.SetCellCursor(true)
	results.SetRowNumbers(true)
	results.SetFrameEdges(true, true) // flush in the panel frame: docs/ui-rules.md § Panels
	results.SetFrameBottom(true)      // the frame's bottom border is the next row
	results.SetTrailingSeparator(theme.Active().ShowGridTrailingSeparator)
	results.OnCopyRequest = app.copyWithStatus
	p := new(QueryPanel{
		app:      app,
		title:    title,
		editor:   editor.NewEditor(sqledit.Highlighter(theme.Active())),
		results:  results,
		splitter: layout.NewStackSplitter("─── Results ─── " + layout.ResizeHint),
	})
	results.SetStatusStyle(p.resultsStatusStyle)
	// SSMS's query/results splitter is the document's own bar, not the gap
	// between tool windows (theme.StyleInnerSplitter).
	p.splitter.SetInner(true)
	p.frame = layout.NewTitleFrame(queryPanelBody{p})
	p.connectionHeader = &controls.HeaderBar{Title: true, ActionAfterLeft: true, OnAction: p.openDatabasePicker}
	p.frame.SetHeader(p.connectionHeader)
	// Before anything sets text: SetText expands code tabs at the editor's current width,
	// and savedText is seeded from Text() afterwards; see controls.SetIndentWidth.
	p.editor.SetIndentWidth(app.cfg.IndentWidth)
	p.editor.SetIndentRule(sqledit.IndentRule(p.editor))
	sqledit.Configure(p.editor)
	p.editor.SetWrapMode(app.wordWrap)
	p.editor.SetCurrentLineHighlight(true)
	p.editor.SetPairFinder(sqledit.PairAt)
	p.editor.SetUnderliner(p.unknownTableSpans)
	// Flush in the panel frame (docs/ui-rules.md § Panels), above either the
	// results splitter bar or the frame's bottom border.
	p.editor.SetFrameEdges(true, true)
	p.messages = editor.NewEditor(p.messagesHighlighter)
	p.messages.SetReadOnly(true)
	p.messages.OnDoubleClick = p.goToMessageLine
	p.syncMessagesGutter()
	p.resultsText = editor.NewEditor(nil)
	p.resultsText.SetReadOnly(true)
	// Against the frame's side; below them is the results status row, not a line.
	p.messages.SetFrameEdges(true, false)
	p.resultsText.SetFrameEdges(true, false)
	// The read-only views get the same right-click menu as the SQL editor, which
	// offers them Copy and Select All (showClipboardMenu).
	p.messages.OnRightClick = func(x, y int) { app.showClipboardMenu(p.messages, x, y) }
	p.resultsText.OnRightClick = func(x, y int) { app.showClipboardMenu(p.resultsText, x, y) }
	p.tabs = controls.NewTabGroupWithPages([]controls.TabPage{{HideFooter: true}}, func(int) {
		p.renderActiveTab()
	})
	p.tabs.Layout = controls.TabGroupLayout{FooterRows: 1, MinHeight: 2, Hidden: true}
	p.tabs.Navigation = controls.TabNavigation{ConsumeBoundary: true}
	p.tabs.ActiveSummary = false
	p.tabs.ContentFocusOnly = true
	p.tabs.SetSharedContent(results)
	results.OnSourceChanging = func() { p.tabs.CancelPageInput(p.tabs.ActiveIndex()) }
	// An XML or JSON cell opens as a value tree (or, as text, in its own query
	// tab with matching highlighting) instead of the grid's 60-column popup;
	// anything else falls through to the popup. The declared column type comes
	// from the active result set, since a value's text isn't a reliable XML
	// tell (classifyCellKind).
	results.OnShowValue = func(col int, column, value string) bool {
		// Any row of a top-level FOR JSON/XML result shows the whole document,
		// titled by its language rather than the server's GUID column name,
		// and decoded by that language even when the joined text doesn't look
		// like it (cut at Max fetch rows: "Not valid …", opened as text).
		if rs, ok := p.activeResultSet(); ok {
			if whole, isXML, ok := query.ForClauseValue(rs); ok && strings.TrimSpace(whole) != "" {
				if isXML {
					return app.openValueTree("", format.LangXML, whole, controls.XMLValue)
				}
				return app.openValueTree("", format.LangJSON, whole, controls.JSONValue)
			}
		}
		return app.openCellValuePanel(p.columnType(col), column, value)
	}
	// A double-click shows the clicked cell's value, as right-click > Show Value:
	// the first press has already selected that cell.
	results.OnRowDoubleClick = func(int) { results.ShowValue() }
	results.OnSortRequest = p.setResultSort
	results.CanSort = func() bool {
		_, ok := p.activeResultSet()
		return ok && p.resultsMode != ResultsModeText
	}
	results.OnMenuItems = p.gridCellMenuItems
	results.OnGridMenuItems = p.gridExportMenuItems
	p.editor.OnRightClick = func(x, y int) { app.showClipboardMenu(p.editor, x, y) }
	// A triple-click, or a double-click on a line number, selects the statement
	// there, as Ctrl+Enter does at the cursor. A single click on a line number
	// selects the line (the editor's own); one on the text only places the cursor.
	// Declined outside SQL rather than unset there: unset, a line number would
	// no longer select its line.
	p.editor.OnBlockClick = func(row, col int) bool {
		return p.lang == format.LangSQL && sqledit.SelectStatementAt(p.editor, row, col)
	}
	p.editor.SetCompletionProvider(p.newCompletionProvider())
	return p
}

// setLanguage makes l the panel's language and gives the editor l's highlighter
// (none for plain text) and, for SQL, its paired-token marks, smart indent, line
// comment and tab expansion (the other languages keep every tab, so set the
// language before the text). Completion and statement selection check p.lang
// when asked. A fresh highlighter each time: the built-ins carry per-Editor
// comment state and must not be shared (controls.SetHighlighter).
func (p *QueryPanel) setLanguage(l format.Language) {
	p.lang = l
	var h editor.Highlighter
	var pairs editor.PairFinder
	var tabs editor.DataSpans
	var indent func(left string) int
	var comment string
	var word func(r rune) bool
	switch l {
	case format.LangSQL:
		h, pairs, tabs = sqledit.Highlighter(theme.Active()), sqledit.PairAt, sqledit.TabData
		indent, comment = sqledit.IndentRule(p.editor), sqledit.LineComment
		word = sqltext.IsWordContinue
	case format.LangXML:
		h = editor.XMLHighlighter(theme.Active())
	case format.LangJSON:
		h = editor.JSONHighlighter(theme.Active())
	}
	p.editor.SetHighlighter(h)
	p.editor.SetPairFinder(pairs)
	p.editor.SetTabExpansion(tabs)
	p.editor.SetIndentRule(indent)
	p.editor.SetLineComment(comment)
	p.editor.SetWordRune(word)
	p.editor.CloseCompletion()
}

// selectStatementAtCursor is Ctrl+Enter and Query > Execute at Cursor: it selects
// the T-SQL statement at the cursor. Other languages have none.
func (p *QueryPanel) selectStatementAtCursor() {
	if p.lang == format.LangSQL {
		sqledit.SelectStatementAtCursor(p.editor)
	}
}

// Title returns the panel's tab title: the file's base name once associated with
// one, otherwise the counter-based "QN" (nextQueryTitle).
func (p *QueryPanel) Title() string {
	if p.filePath != "" {
		return filepath.Base(p.filePath)
	}
	return p.title
}
func (p *QueryPanel) SetTitle(t string) { p.title = t }

// FilePath returns the path this panel was last saved to, or "" if never saved.
func (p *QueryPanel) FilePath() string { return p.filePath }

// Dirty reports whether the editor holds changes not yet saved to filePath, or
// any content at all for a panel never saved. It is layout.Dirty, so the tab bar
// can show a "*".
//
// The tab bar asks this from both tabSegments and Draw every frame, and Text()
// materialises the whole script (a 20k-line script cost ~90 ms per keystroke,
// B10). So the answer is cached per document version, and a recompute walks the
// document's lines against savedText rather than building Text(). It compares
// text rather than versions because undoing back to the saved text must read as
// clean and the version never repeats.
func (p *QueryPanel) Dirty() bool {
	doc := p.editor.Document()
	if v := doc.Version(); !p.dirtyValid || v != p.dirtyVer {
		p.dirty = !docEquals(doc, p.savedText)
		p.dirtyVer, p.dirtyValid = v, true
	}
	return p.dirty
}

// markSaved records the editor's current text as the saved state. Every write of
// savedText goes through here, so the Dirty cache never answers for the old
// baseline. It ends the undo step being typed, so that Undo stops at the saved
// text (and the panel reads clean there).
func (p *QueryPanel) markSaved() {
	p.editor.BreakUndoRun()
	p.savedText = p.editor.Text()
	p.dirtyValid = false
}

// docEquals reports whether doc's text is s (doc's lines joined by '\n', as
// Editor.Text builds it) without building that string.
func docEquals(doc *editor.Document, s string) bool {
	pos := 0
	for i := range doc.Len() {
		if i > 0 {
			if pos >= len(s) || s[pos] != '\n' {
				return false
			}
			pos++
		}
		for _, r := range doc.Line(i) {
			if !utf8.ValidRune(r) {
				r = utf8.RuneError // what string(line) writes for it
			}
			c, n := utf8.DecodeRuneInString(s[pos:])
			if n == 0 || c != r {
				return false
			}
			pos += n
		}
	}
	return pos == len(s)
}

// SetResultsMode changes how results render; the active tab re-renders at once,
// so Grid/Text applies to the result already on screen.
func (p *QueryPanel) SetResultsMode(m ResultsMode) {
	p.resultsMode = m
	label := map[ResultsMode]string{
		ResultsModeGrid: "Results To Grid",
		ResultsModeText: "Results To Text",
		ResultsModeFile: "Results To File",
	}[m]
	p.bindResultTabs(p.tabs.ActiveIndex())
	p.app.setStatus(label + " selected for " + p.title)
}

// SetBounds positions the panel: the title row, then the editor/splitter/results.
func (p *QueryPanel) SetBounds(x, y, w, h int) { p.frame.SetBounds(x, y, w, h) }

// queryPanelBody is the panel below its connection bar: the editor and, once
// shown, the splitter and results.
type queryPanelBody struct{ p *QueryPanel }

func (b queryPanelBody) SetBounds(x, y, w, h int) {
	b.p.splitter.SetBounds(x, y, w, h)
	b.p.layoutChildren()
}

func (b queryPanelBody) Draw(s tcell.Screen) {
	p := b.p
	p.editor.Draw(s)
	if !p.resultsShown {
		return
	}
	p.splitter.Focus(p.resultsHasFocus())
	p.splitter.Draw(s)
	p.updateResultsStatus()
	p.results.SetTrailingSeparator(theme.Active().ShowGridTrailingSeparator)
	p.tabs.DrawContent(s)
}

func (b queryPanelBody) DrawOverlay(s tcell.Screen) {
	p := b.p
	if p.resultsShown {
		p.tabs.DrawOverlay(s)
	}
	// Drawn last, after the results grid's own overlay; see the "overlays drawn last"
	// rule in ~/go/tuikit/ARCHITECTURE.md § Overlays.
	p.editor.DrawOverlay(s)
}

func (p *QueryPanel) layoutChildren() {
	if !p.resultsShown {
		r := p.splitter.Bounds()
		p.editor.SetBounds(r.X, r.Y, r.W, r.H)
		p.tabs.SetBounds(0, 0, 0, 0)
		return
	}
	top := p.splitter.FirstRect()
	bottom := p.splitter.SecondRect()
	p.editor.SetBounds(top.X, top.Y, top.W, top.H)
	p.tabs.SetBounds(bottom.X, bottom.Y, bottom.W, bottom.H)
}

// showResultsPane lays out the results area below the editor; see resultsShown.
func (p *QueryPanel) showResultsPane() {
	if p.resultsShown {
		return
	}
	p.resultsShown = true
	p.layoutChildren()
}

// SetActive marks this panel as focused.
func (p *QueryPanel) SetActive(v bool) {
	p.active = v
	p.syncFocusVisuals()
}

// editorHasFocus and resultsHasFocus report whether that sub-region holds real
// keyboard focus. Both require the panel itself to be focused, not merely
// visible, so switching tabs while Object Explorer has focus doesn't make the
// newly shown panel look focused.
func (p *QueryPanel) editorHasFocus() bool  { return p.active && !p.resultsFocused }
func (p *QueryPanel) resultsHasFocus() bool { return p.active && p.resultsFocused }

// syncFocusVisuals applies editorHasFocus/resultsHasFocus to the editor's cursor,
// the active results child's highlight/cursor. Called
// whenever p.active or p.resultsFocused changes, so at most one sub-region shows
// as focused.
func (p *QueryPanel) syncFocusVisuals() {
	p.editor.Focus(p.editorHasFocus())
	p.tabs.Focus(p.resultsHasFocus())
}

// activeResultSet returns the result set the active tab shows, or ok false when
// the active tab isn't one (Messages, Execution Plan) or there is no result.
// The group's selected index is the only selection authority.
func (p *QueryPanel) activeResultSet() (query.ResultSet, bool) {
	index := p.tabs.ActiveIndex()
	if p.result == nil || index < 0 || index >= len(p.result.Sets) {
		return query.ResultSet{}, false
	}
	return p.result.Sets[index], true
}

// columnType returns the declared SQL Server type of the active result set's
// col'th column, or "" when there is no such column or no types.
func (p *QueryPanel) columnType(col int) string {
	rs, ok := p.activeResultSet()
	if !ok || col < 0 || col >= len(rs.ColumnTypes) {
		return ""
	}
	return rs.ColumnTypes[col]
}
