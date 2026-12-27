package tui

import (
	"fmt"
	"strings"

	"github.com/radix29/gokit/slicex"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/core"
)

// applyHistory pre-fills the right pane from History row i. Choosing a saved
// row leaves New; the [NEW] row stays listed as it reads until the next Show
// or New, and choosing it again is New on an empty form, the name it was given
// still its own. The rows must not move here: this runs from the ListBox's
// OnSelect, and dropping a row under the pointer paired a double-click's
// second press with the next connection, and under Down made the list report
// the key unused (focus left History).
func (d *ConnectDialog) applyHistory(i int) {
	if i < 0 || i >= len(d.historyConns) {
		return
	}
	if d.newRow(i) {
		if !d.isNew {
			d.clearForm()
			d.isNew = true
		}
		return
	}
	conn := d.historyConns[i]
	d.PreFill(&conn)
}

// newRow reports whether History row i is the [NEW] row.
func (d *ConnectDialog) newRow(i int) bool { return d.newRowShown && i == 0 }

// syncHistorySelection moves the History highlight onto the row the form is
// showing, matched on the saved-connection key; in New, the [NEW] row. Without
// it a reopened dialog highlights a stale row (the list survives Hide and
// reloadHistory renumbers). A form matching nothing saved leaves the highlight.
func (d *ConnectDialog) syncHistorySelection() {
	if d.isNew {
		d.history.SetSelected(0)
		return
	}
	name := d.currentOptions().GeneratedName()
	for i, c := range d.historyConns {
		if c.GeneratedName() == name {
			d.history.SetSelected(i)
			return
		}
	}
}

// deleteSelectedHistory removes the highlighted saved connection after a
// confirmation naming it; the entry carries the sealed password, so it is
// not recoverable by retyping.
//
// The confirmation is a nested dialog, leaving this one inert (see
// dialog_stack.go), so the selection cannot move under the callback.
func (d *ConnectDialog) deleteSelectedHistory() {
	i := d.history.Selected()
	if i < 0 || i >= len(d.historyConns) || d.newRow(i) {
		return
	}
	name := d.historyConns[i].GeneratedName()
	d.app.confirmDialog().ShowConfirmDefaultNo("Delete Connection",
		"Remove "+name+" from the saved connections? Any password saved with it is deleted too.",
		func(confirmed bool) {
			if !confirmed || !d.app.cfg.RemoveConnection(name) {
				return
			}
			d.refreshConnectionTitles()
			d.app.saveConfig(func(err error) {
				if err != nil {
					d.app.alertDialog().ShowAlert("Delete Connection",
						"Removed, but the configuration could not be saved: "+err.Error())
				}
			})
			d.reloadHistory()
			if len(d.historyConns) == 0 {
				d.resetForm()
				return
			}
			// Land on the row that took the deleted one's place, so the
			// highlight and the right pane still agree.
			next := min(i, len(d.historyConns)-1)
			d.history.SetSelected(next)
			d.applyHistory(next)
		})
}

// profileSelectedHistory opens the Profile dialog on the highlighted saved
// connection: the name the command line addresses it by, and its operation
// ceiling (config.Config.SetProfile). The highlight stays on the same entry,
// which reloadHistory may renumber. On the [NEW] row it names the connection
// being typed instead (profileNew).
func (d *ConnectDialog) profileSelectedHistory() {
	i := d.history.Selected()
	if i < 0 || i >= len(d.historyConns) {
		return
	}
	if d.newRow(i) {
		d.applyHistory(i) // New, if a saved row had left it
		d.profileNew()
		return
	}
	conn := d.historyConns[i]
	key := conn.GeneratedName()
	d.app.profileDialog().ShowProfile(conn, func(name string, allow config.AllowClass) error {
		if err := d.app.cfg.SetProfile(key, name, allow); err != nil {
			return err
		}
		d.app.saveConfig(func(err error) {
			if err != nil {
				d.app.alertDialog().ShowAlert("Connection Profile",
					"Named, but the configuration could not be saved: "+err.Error())
			}
		})
		d.reloadHistory()
		d.refreshConnectionTitles()
		for j, c := range d.historyConns {
			if c.GeneratedName() == key {
				d.history.SetSelected(j)
				break
			}
		}
		return nil
	})
}

// profileNew is Profile... on the [NEW] row: the name and ceiling are kept
// for the connection the form makes, and saved with it once it succeeds. Only
// a name no saved connection has is taken, as SetProfile would refuse.
func (d *ConnectDialog) profileNew() {
	conn := d.currentOptions()
	conn.Profile, conn.MaxAllow = d.newProfile, d.newAllow
	d.app.profileDialog().ShowProfile(conn, func(name string, allow config.AllowClass) error {
		if name != "" {
			for _, e := range d.app.cfg.Connections {
				if strings.EqualFold(e.Profile, name) {
					return fmt.Errorf("the profile name %q is already used by %s", e.Profile, e.GeneratedName())
				}
			}
		} else {
			allow = ""
		}
		d.newProfile, d.newAllow = name, allow
		d.historyItems[0] = d.newRowLabel()
		d.history.SetItems(d.historyItems)
		return nil
	})
}

func (d *ConnectDialog) refreshConnectionTitles() {
	d.app.explorer.rebuild()
	if db := d.app.detailBrowser; db != nil {
		db.Retitle(d.app, db.currentNode)
	}
}

// reloadHistory refills the History pane from the saved connections, most
// recent first (MatchByServer with an empty prefix), after the [NEW] row
// while it is shown.
func (d *ConnectDialog) reloadHistory() {
	d.historyConns = d.app.cfg.MatchByServer("")
	d.historyItems = slicex.Map(d.historyConns, matchLabel)
	if d.newRowShown {
		d.historyConns = append([]config.Connection{{}}, d.historyConns...)
		d.historyItems = append([]string{d.newRowLabel()}, d.historyItems...)
	}
	d.history.SetItems(d.historyItems)
}

// newRowLabel is the [NEW] row's label: "[NEW]", or once Profile... named it
// "[name]" alone, as a saved row leads; then, once an attempt has failed, that
// connection follows as a saved row would read it. Not the form as typed: the
// row would change on every keystroke.
func (d *ConnectDialog) newRowLabel() string {
	conn := d.newTried
	conn.Profile = d.newProfile
	lead := "[NEW] "
	if conn.Profile != "" {
		lead = ""
	}
	if conn.Server == "" {
		if conn.Profile != "" {
			return "[" + core.Truncate(conn.Profile, matchProfileWidth) + "]"
		}
		return "[NEW]"
	}
	return labelAfter(lead, conn)
}

// newAttemptFailed names the [NEW] row after the attempt that just failed.
func (d *ConnectDialog) newAttemptFailed(opts config.Connection) {
	if !d.isNew || len(d.historyItems) == 0 {
		return
	}
	d.newTried = opts
	d.historyItems[0] = d.newRowLabel()
	d.history.SetItems(d.historyItems)
}

// savedCount is how many saved connections History lists, the [NEW] row not
// one of them.
func (d *ConnectDialog) savedCount() int {
	if d.newRowShown {
		return len(d.historyConns) - 1
	}
	return len(d.historyConns)
}

// History row label budget. A row is the ListBox's selection marker ("▸ ")
// then the label, and once the list overflows the pane its scrollbar paints
// the last column; both are reserved, or the end of the label — the login,
// the part that tells two entries for one server apart — is what gets cut.
const (
	historyMarkerWidth    = 2 // controls.ListBox.Draw's "▸ " / "  "
	historyScrollbarWidth = 1
	historyLabelWidth     = connectHistoryPane - historyMarkerWidth - historyScrollbarWidth
)

// Floors a long server or database name is clipped no shorter than (ellipsis
// included), and the budget for a profile name.
const (
	matchServerFloor   = 6
	matchDatabaseFloor = 6
	matchProfileWidth  = 10
)

// truncateServer is server cut to width columns. A named instance gives up its
// host's end, or its start when the instance leaves the host no room: cut at the
// end, HOST\SQL2016 and HOST\SQL2017 were the same row.
func truncateServer(server string, width int) string {
	i := strings.IndexByte(server, '\\')
	if i < 0 || core.DisplayWidth(server) <= width {
		return core.Truncate(server, width)
	}
	host, instance := server[:i], server[i:]
	if room := width - core.DisplayWidth(instance); room > 0 {
		return core.Truncate(host, room) + instance
	}
	return core.TruncateLeft(server, width)
}

// matchLabel is a saved connection's History name: GeneratedName fitted to
// historyLabelWidth. The port, login and auth tag are never clipped; a long
// database gives up room first, down to matchDatabaseFloor, then the server,
// down to matchServerFloor (ellipsis on whatever is cut; a named instance keeps
// its end, see truncateServer). A named connection
// leads with its profile name in brackets — the name is what the user chose —
// and the server and database share what is left. Display only: the stored
// Name is the dedup key and stays whole.
func matchLabel(c config.Connection) string { return labelAfter("", c) }

// labelAfter is matchLabel led by lead, which the server and database give
// room to (the [NEW] row's "[NEW] ").
func labelAfter(lead string, c config.Connection) string {
	prefix := lead
	if c.Profile != "" {
		prefix += "[" + core.Truncate(c.Profile, matchProfileWidth) + "] "
	}
	// Everything but the server and database: the commas, port, login and tag.
	rest := c
	rest.Server, rest.Database = "", ""
	avail := historyLabelWidth - core.DisplayWidth(prefix) - core.DisplayWidth(rest.GeneratedName())

	sw, dw := core.DisplayWidth(c.Server), core.DisplayWidth(c.Database)
	if sw+dw > avail {
		dw = min(dw, max(matchDatabaseFloor, avail-sw))
		sw = min(sw, max(matchServerFloor, avail-dw))
		c.Server = truncateServer(c.Server, sw)
		c.Database = core.Truncate(c.Database, dw)
	}
	return prefix + c.GeneratedName()
}
