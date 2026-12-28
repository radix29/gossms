package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
)

// Draw renders the title bar, editor, splitter, results tab bar, and grid.
func (p *QueryPanel) Draw(s tcell.Screen) {
	p.DrawContent(s)
	p.DrawOverlay(s)
}

func (p *QueryPanel) DrawContent(s tcell.Screen) {
	p.updateConnectionHeader()
	p.scanTableNames()
	p.frame.DrawContent(s, "")
}

// syncMessagesGutter shows Messages' line numbers unless the palette hides
// them. Run when the panel is built and on a theme change (App.setColorTheme),
// not in Draw: clicks are hit-tested against the gutter.
func (p *QueryPanel) syncMessagesGutter() {
	p.messages.SetGutterVisible(!theme.Active().HideOutputLineNumbers)
}

func (p *QueryPanel) DrawOverlay(s tcell.Screen) { p.frame.DrawOverlay(s) }

func (p *QueryPanel) updateConnectionHeader() {
	header := p.connectionHeader
	header.Left, header.ActionLabel = p.connInfoParts()
	header.ActionDisabled = !p.canChangeDatabase()
	// The connection bar marks where keys go: lit only while the editor, not the
	// results, holds the panel's focus.
	header.Active = p.editorHasFocus()
	header.Badge = p.tranMark()
}

// tranMark is the open-transaction mark of the connection row and the tab
// drop-down: "TRAN 2" (@@TRANCOUNT), "TRAN ?" when the last run's state read
// failed, "" with none open and while connecting or disconnected.
func (p *QueryPanel) tranMark() string {
	switch {
	case p.connectingTo != "" || !p.connected():
		return ""
	case p.tranUnknown:
		return "TRAN ?"
	case p.tranCount > 0:
		return fmt.Sprintf("TRAN %d", p.tranCount)
	}
	return ""
}

// connInfoParts builds the single connection row above the editor. The database
// is the picker action only on engines where this session can change it with USE.
func (p *QueryPanel) connInfoParts() (text, action string) {
	if p.connectingTo != "" {
		if p.connectingDB != "" {
			return fmt.Sprintf("Connecting to %s | %s...", p.connectingTo, p.connectingDB), ""
		}
		return fmt.Sprintf("Connecting to %s...", p.connectingTo), ""
	}
	if p.conn == nil {
		return "(not connected)", ""
	}
	user := p.conn.Opts.User
	if (user == "" || config.IsEntraMethod(p.conn.Opts.AuthMethod)) &&
		p.conn.Server != nil && p.conn.Server.Info() != nil && p.conn.Server.Info().Login != "" {
		// An Entra or Windows sign-in's user field is empty, a client id or
		// only a hint: the login the server authenticated is the one to show.
		user = p.conn.Server.Info().Login
	}
	if user == "" {
		user = config.AuthMethodName(p.conn.Opts.AuthMethod)
	}
	if p.session != nil {
		user += fmt.Sprintf(" (%d)", p.session.SPID())
	}
	prefix := fmt.Sprintf("%s | %s |", p.shortServerName(headerProfileMax), user)
	if !p.connected() {
		return prefix + " " + p.database + " (disconnected)", ""
	}
	if databaseChangeRequiresConnection(p.conn.Server.Info()) {
		return prefix + " " + p.database, ""
	}
	return prefix, p.database + " ▾"
}

func (p *QueryPanel) statusConnection() string {
	var server, database string
	switch {
	case p.connectingTo != "":
		server, database = "Connecting to "+p.connectingTo, p.connectingDB
	case p.connected():
		server, database = p.shortServerName(headerProfileMax), p.database
	default:
		return "Not connected"
	}
	if database != "" {
		return server + " / " + database
	}
	return server
}

// headerProfileMax caps the profile (or server) name on the connection row, so a
// long one cannot push the user and database picker off it.
const headerProfileMax = 20

// shortServerName is the panel's profile, or its server when it has none, in at
// most limit columns. The address is ConnectionAddress, not Opts.Server: the
// Connect dialog keeps the port in Opts.Port.
func (p *QueryPanel) shortServerName(limit int) string {
	if p.profile != "" {
		return shortName(p.profile, limit)
	}
	return shortAddress(config.ConnectionAddress(p.conn.Opts), limit)
}

// shortAddress is shortName for a server address: it cuts the host and keeps
// the "\instance" or port after it, which is all that tells two instances on one
// host apart. The end is itself cut, from the front, only when it alone is wider
// than limit.
func shortAddress(server string, limit int) string {
	if core.DisplayWidth(server) <= limit {
		return server
	}
	end := len(server)
	if i := strings.IndexByte(server, '\\'); i >= 0 {
		end = i
	} else if _, _, port := gosmo.ParseServerAddress(server); port != 0 {
		end = strings.LastIndexAny(server, ",:")
	}
	host, tail := server[:end], server[end:]
	tailW := core.DisplayWidth(tail)
	switch {
	case tailW > limit:
		return "..." + strings.TrimPrefix(core.TruncateLeft(tail, limit-2), "…")
	case tailW+len("...") > limit:
		return tail
	}
	return shortName(host, limit-tailW) + tail
}

// shortName is name, or its first limit-3 columns and "..." when it is wider
// than limit.
func shortName(name string, limit int) string {
	if core.DisplayWidth(name) <= limit {
		return name
	}
	return strings.TrimSuffix(core.Truncate(name, limit-2), "…") + "..."
}

// listProfileMax caps the profile (or server) in the tab drop-down's label.
// The tab title is never cut here: files that differ only near the end of a
// long name must stay apart, so the list widens for it, and where it cannot,
// the session and profile are what get cut off.
const listProfileMax = 14

// ListTitle is the panel's label in the tab bar's drop-down (layout.ListTitled):
// its short tab title alone says nothing there, so it adds what the connection
// header shows first — the session id and the profile or server, shortened. An
// open transaction's mark goes before the server, which is cut off first.
func (p *QueryPanel) ListTitle() string {
	if p.conn == nil {
		return ""
	}
	title := p.Title()
	if p.session != nil {
		title += fmt.Sprintf(" (%d)", p.session.SPID())
	}
	if mark := p.tranMark(); mark != "" {
		title += " " + mark
	}
	return title + " " + p.shortServerName(listProfileMax)
}

// ListPreview is the start of the panel's query, shown while the mouse
// hovers its row in the tab bar's drop-down (layout.ListPreviewer). The list
// shows ten lines of fifty columns, so only that much is read: a minified
// one-line script must not be copied whole on every frame of a hover.
func (p *QueryPanel) ListPreview() string {
	const lines, runes = 10, 200
	doc := p.editor.Document()
	out := make([]string, 0, lines)
	for i := range min(lines, doc.Len()) {
		l := doc.Line(i)
		out = append(out, string(l[:min(len(l), runes)]))
	}
	return strings.Join(out, "\n")
}

// notConnectedMessage is runQuery/runEstimatedPlan's resultsNotice when
// connected() is false, distinguishing a panel that was connected and had its
// connection silently dropped (p.conn still this panel's own *db.ServerConn, no
// longer open; see Reconnect) from one never connected, since Query > Reconnect
// has something to redial only in the former case. A connect still in flight is
// neither, and says so.
func (p *QueryPanel) notConnectedMessage() string {
	if p.connectingTo != "" {
		return fmt.Sprintf("Still connecting to %s — try again once it connects", p.connectingTo)
	}
	if p.conn != nil {
		return "Not connected — use Query > Reconnect"
	}
	return notConnectedMessage
}

// updateResultsStatus pushes the current status line into the results grid,
// recomputed on every Draw so it tracks row/column navigation and, while a query
// is executing, ticks live off execStart (the launch ticker repaints). The other
// three tabs get the same line through TabGroup's footer.
func (p *QueryPanel) updateResultsStatus() {
	text := p.resultsStatusText()
	p.results.SetStatus(text)
	p.tabs.FooterText = text
	p.tabs.FooterStyle = p.resultsStatusStyle()
}

// resultsStatusStyle is the status line's style: the usual one, or a bold alert
// while the line carries truncatedNotice, which must not read as a routine count.
func (p *QueryPanel) resultsStatusStyle() tcell.Style {
	if p.truncatedNotice() == "" {
		return theme.StyleGridStatus()
	}
	return theme.StyleAlert()
}

// truncatedNotice is the status line's shout that Max fetch rows cut a result
// short: for the active set on a grid or text tab, for any set on the others. ""
// when nothing was cut, or the line shows something else (resultsNotice, a run
// in flight).
func (p *QueryPanel) truncatedNotice() string {
	if p.resultsNotice != "" || p.executing || p.result == nil {
		return ""
	}
	// The cap is a cut set's own length, not cfg's: Options may have changed it
	// since the run.
	cut := -1
	if set, ok := p.activeResultSet(); ok {
		if set.Truncated {
			cut = len(set.Rows)
		}
	} else if i := slices.IndexFunc(p.result.Sets, func(rs query.ResultSet) bool { return rs.Truncated }); i >= 0 {
		cut = len(p.result.Sets[i].Rows)
	} else if p.result.SinkSetsTruncated > 0 { // Results To File
		cut = p.result.MaxRows
	}
	if cut < 0 {
		return ""
	}
	return fmt.Sprintf("MORE ROWS NOT FETCHED - MAX FETCH ROWS IS %d", cut)
}

// resultsStatusText builds the results area's status line for the active tab,
// led by truncatedNotice when a result was cut short. resultsNotice, when set,
// takes priority (see its field doc).
func (p *QueryPanel) resultsStatusText() string {
	text := p.statusDetailText()
	if n := p.truncatedNotice(); n != "" {
		return n + " | " + text
	}
	return text
}

// statusDetailText is resultsStatusText without truncatedNotice.
func (p *QueryPanel) statusDetailText() string {
	if p.resultsNotice != "" {
		return p.resultsNotice
	}
	if p.executing {
		text := core.FormatClock(time.Since(p.execStart)) + " | Executing..."
		// Only for a run that scans rows: an estimated plan leaves p.progress nil, where
		// a "0 rows" that never moves would be noise.
		if p.progress != nil {
			text += fmt.Sprintf(" | %d rows", p.progress.Rows())
		}
		return text
	}
	if p.result == nil {
		// Estimated plan: nothing ran, so there's no elapsed time or row count to report,
		// and the previous run's (left over from before setEstimatedPlan cleared
		// p.result) would be a lie.
		if p.planView != nil {
			return "Estimated execution plan"
		}
		return ""
	}
	elapsed := core.FormatClock(p.result.Elapsed)
	switch {
	case p.onMessagesTab():
		return fmt.Sprintf("%s | %d message(s)", elapsed, len(p.result.Messages))
	case p.planTabActive():
		return elapsed + " | Actual execution plan"
	}
	set, ok := p.activeResultSet()
	if !ok {
		return elapsed
	}
	if p.textTabActive() {
		if p.textFormatting() {
			return fmt.Sprintf("%s | %d rows | Formatting as text...", elapsed, len(set.Rows))
		}
		return fmt.Sprintf("%s | %d rows", elapsed, len(set.Rows))
	}
	row, col := 0, 0
	if len(set.Rows) > 0 {
		r, c := p.results.SelectedCell()
		row, col = r+1, c+1
	}
	if p.sorting() {
		return fmt.Sprintf("%s | Row: %d, Col: %d | %d rows | Sorting...", elapsed, row, col, len(set.Rows))
	}
	return fmt.Sprintf("%s | Row: %d, Col: %d | %d rows", elapsed, row, col, len(set.Rows))
}
