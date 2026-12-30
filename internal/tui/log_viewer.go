package tui

import (
	"fmt"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/widgets"
)

// log_viewer.go is SSMS's Log File Viewer: one panel per server showing one
// error log file, or several of one family merged into one date-sorted grid.
// This file holds state, construction and layout; see log_viewer_toolbar.go,
// _load.go (the read), _rows.go (grid rows), _files.go (file selection and
// export), _draw.go and _input.go.

// logReadTimeout bounds one enumeration or one read. xp_readerrorlog parses
// the log server-side and a busy instance's current log runs to tens of
// thousands of lines, so this is generous.
const logReadTimeout = 60 * time.Second

// logFollowInterval is the pause between two of Follow's reads.
// xp_readerrorlog parses the whole file whatever it returns, so not every
// second.
const logFollowInterval = 5 * time.Second

// logFollowOverlap is how far before the newest entry a follow read starts.
// Sessions write the log side by side, so an entry can land behind one stamped a
// little later; entries read twice are dropped (newLogRows).
const logFollowOverlap = 10 * time.Second

// logFollowKeep is how many entries Follow lets the grid grow to before it drops
// the oldest. A read of more keeps them all, and Follow keeps that many.
const logFollowKeep = 100_000

// logFilterLabel and logFilterWidth size the toolbar's filter field, the only
// editable control on the row; the policy viewers use them too. The log viewer
// reserves this room (ReserveField); theirs shows only if the buttons leave it.
const (
	logFilterLabel = "Filter:"
	logFilterWidth = 24
)

// logFileRef names one log file: the log type and number gosmo.Server.ReadLog
// takes. A LogViewer holds an ordered set of these so several files can merge
// into one grid; the single-file view is the one-element case.
type logFileRef struct {
	Type gosmo.ErrorLogType
	Num  int
	// Stamp says which file Num was when it was listed (logFileStamp), so Load can
	// refuse an archive renumbered since. "" is unpinned: the current log, or
	// whatever Num now names.
	Stamp string
}

// newLogFileRef is the pick of one listed file.
func newLogFileRef(t gosmo.ErrorLogType, f *gosmo.ErrorLogFile) logFileRef {
	return logFileRef{Type: t, Num: f.Number, Stamp: logFileStamp(f)}
}

// logFileStamp identifies an archive across a renumbering: a closed file keeps
// its last-written date and size. The size tells apart two cycles in one minute,
// the date's precision. "" for the current log, which is still being written.
func logFileStamp(f *gosmo.ErrorLogFile) string {
	if f.Number == 0 || f.Date == "" {
		return ""
	}
	return fmt.Sprintf("%s/%d", f.Date, f.SizeBytes)
}

// logFileRef is the file a NodeSQLServerLog or NodeAgentErrorLog leaf stands for.
func (d nodeData) logFileRef() logFileRef {
	return logFileRef{Type: d.LogType, Num: d.LogNumber, Stamp: d.LogStamp}
}

// logFamilies are the log families the panel enumerates, offers and can merge
// across, in the order a mixed selection is merged and labelled in. The order
// breaks a timestamp tie between two families deterministically (ShowLogs,
// sortLogRowsDesc).
//
// The Database Mail log is gosmo's own family, read from
// msdb.dbo.sysmail_event_log rather than a file: one "file", number 0, which
// cannot be cycled (the Recycle cell purges it instead, deleteMailLog). A login
// without msdb access fails its enumeration, which leaves it out of the
// checklist as an instance without an Agent is left out.
var logFamilies = []gosmo.ErrorLogType{gosmo.ErrorLogSQLServer, gosmo.ErrorLogAgent, gosmo.ErrorLogDatabaseMail}

// logFamilyShortName names a family for a label that already carries other
// text. gosmo spells the Agent family "SQL Server Agent", which would repeat
// the instance's name in every row of a merged grid.
func logFamilyShortName(t gosmo.ErrorLogType) string {
	switch t {
	case gosmo.ErrorLogAgent:
		return "Agent"
	case gosmo.ErrorLogDatabaseMail:
		return "Mail"
	}
	return t.String()
}

// logRow is one entry together with the file it was read from. The file is not
// recoverable from the entry, and a merged grid has to name it (File column,
// details pane).
type logRow struct {
	entry *gosmo.ErrorLogEntry
	ref   logFileRef
}

// logFileError is one selected file that could not be read. A merged read
// reports these beside what did come back: one unreadable archive must not
// empty a grid holding three good files.
type logFileError struct {
	ref logFileRef
	err error
}

// LogViewer is the Log File Viewer panel: a grid of one or more log files'
// entries over a details pane showing the selected entry in full.
//
// Reads run on the panel's host connection rather than one of its own: each is
// a one-shot query bounded by logReadTimeout, so no background traffic queues
// behind the shared connection.
type LogViewer struct {
	*containers.GridDetailView

	app  *App
	conn *db.ServerConn

	// logType is the family the two selectors address: the one whose files the
	// file selector lists and the one Recycle acts on. It is *not* a constraint on
	// sel, which may span families. A selection entirely of one family sets it; a
	// mixed one leaves it. Switching it always lands on that family's current log.
	logType gosmo.ErrorLogType

	// sel is the ordered set of files on screen, never empty, not necessarily of
	// one family. Its order is the merge order, which breaks timestamp ties
	// deterministically (sortLogRowsDesc).
	sel []logFileRef

	filesChecklist containers.ChecklistSelector[logFileRef]

	// readErrs are the selected files the last read could not fetch, so the status
	// line can say how much of the selection the grid shows.
	readErrs []logFileError

	// files caches each family's enumeration so opening the file selector doesn't
	// re-run sp_enumerrorlogs on every click. Refresh drops it.
	files map[gosmo.ErrorLogType][]*gosmo.ErrorLogFile

	// search is the server-side narrowing in force (xp_readerrorlog's search
	// strings and date range, edited by the Search dialog); zero means the whole
	// file. Distinct from the filter field, which narrows what was already read.
	search gosmo.LogSearch

	// entries is everything the last read returned, merged and sorted newest
	// first; shown is the filtered subset the grid is built from. entries is kept
	// whole so clearing the filter needs no second read.
	entries []logRow
	shown   []logRow

	// mailOwnOnly is the last read's answer to whether this login sees only its
	// own mail items' Database Mail entries (gosmo.Mail.Visibility), said in
	// the status line and the Delete warning, since the purge is of every entry.
	// Asked only when the selection holds the Database Mail log.
	mailOwnOnly bool

	// follow reads what the server adds to the current log every
	// logFollowInterval (log_viewer_follow.go). followGen stops a superseded
	// timer; keep is how many entries it keeps and dropped how many it has let go
	// since the last whole read.
	follow        bool
	followGen     int
	keep, dropped int
	// held is a mouse button down on the panel, and deferred a follow read that
	// landed during that gesture or under the grid's popup (receiveFollow).
	held     bool
	deferred *logFollowRead

	filter *widgets.InputField

	// read guards the in-flight file or follow read: a superseded result applies only if
	// still the most recent, and Close cancels it so a closed panel doesn't leave
	// the query running. See latest.
	read latest
	busy bool
}

// NewLogViewer creates the panel for one server connection, pointed at the
// given log file. Nothing is read until Load runs.
func NewLogViewer(app *App, sc *db.ServerConn, logType gosmo.ErrorLogType, logNum int) *LogViewer {
	lv := new(LogViewer{
		GridDetailView: newViewerPanel(app, "─── Selected row details ─── "+layout.ResizeHint, 0.7),
		app:            app,
		conn:           sc,
		logType:        logType,
		sel:            []logFileRef{{Type: logType, Num: logNum}},
		files:          make(map[gosmo.ErrorLogType][]*gosmo.ErrorLogFile),
		filter:         widgets.NewInputField(logFilterLabel, logFilterWidth, false),
	})
	lv.Field = lv.filter
	// The filter keeps its room: a dated file name fills the File selector, and
	// buttons going behind More cost less than the filter going altogether.
	lv.ReserveField = true
	lv.ToolsDisabled = func() bool { return !lv.toolsEnabled() }
	lv.OnFieldMenu = func(field *widgets.InputField, x, y int) {
		lv.app.showClipboardMenu(field, x, y)
		lv.app.contextMenu.MarkContext()
	}
	lv.Details.Empty = "No entry selected"
	lv.Details.Key = func() any {
		if row, ok := lv.selectedLogRow(); ok {
			return row.entry
		}
		return nil
	}
	lv.Details.Lines = func(width int) []string {
		row, _ := lv.selectedLogRow()
		return lv.detailLines(row, width)
	}
	// Message takes whatever Date and Source leave rather than its own longest
	// entry.
	lv.Grid.SetFillLastColumn(true)
	lv.buildTools()
	return lv
}

// Title returns the panel's tab title (Panel interface).
func (lv *LogViewer) Title() string { return "Logs — " + lv.conn.Opts.Server }

// SetActive marks this panel focused (Activatable interface). Losing the focus
// ends the gesture, whose release may go elsewhere.
func (lv *LogViewer) SetActive(v bool) {
	lv.Focus(v)
	if !v {
		lv.held = false
		lv.flushFollow()
	}
}

// Close stops Follow, cancels any in-flight read and rejects its queued result.
// App.closePanelAt calls it. The connection belongs to App. Without cancellation
// the query runs on the shared host connection until logReadTimeout.
func (lv *LogViewer) Close() {
	lv.stopFollow()
	lv.CancelMouseDrag()
	lv.read.Abandon()
}
