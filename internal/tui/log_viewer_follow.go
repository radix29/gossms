package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
)

// log_viewer_follow.go is Follow: reading again what the server has added to the
// current log since. The log has no position to continue from, only entry times,
// which repeat, so each read starts a little before the newest entry held and
// what is held already is dropped.

// followID is the Follow cell's ID now. Follow stops itself (a failed read, a
// file that cannot be followed): a press on the "Follow: On" still painted must
// not start it again.
func (lv *LogViewer) followID() string { return fmt.Sprintf("follow:%t", lv.follow) }

// followRefusal says why what is on screen cannot be followed, or "". An archive
// can: following it goes to the current log.
func (lv *LogViewer) followRefusal() string {
	switch {
	case lv.multiFile():
		return "follows one file, not a merged selection"
	case lv.currentRef().Type == gosmo.ErrorLogDatabaseMail:
		return "not available for the Database Mail log"
	case !lv.search.To.IsZero():
		return "the search has an end date"
	}
	return ""
}

// setFollow turns Follow on or off. On an archive it goes to the current log
// first, the one being written.
func (lv *LogViewer) setFollow(on bool) {
	if on == lv.follow {
		return
	}
	if !on {
		lv.stopFollow()
		lv.refreshToolLabels()
		lv.setStatus(lv.summary())
		return
	}
	if reason := lv.followRefusal(); reason != "" {
		lv.setStatus("Follow: " + reason)
		return
	}
	if !lv.app.requireConn(lv.conn) {
		return
	}
	lv.follow = true
	lv.refreshToolLabels()
	if lv.currentRef().Num != 0 || len(lv.entries) == 0 {
		lv.ShowLog(lv.currentRef().Type, 0) // its end schedules the first read
		return
	}
	lv.setStatus(lv.summary())
	lv.followStep()
}

// stopFollow ends Follow, its timer and what it holds back. A read in flight is
// dropped as it lands (receiveFollow).
func (lv *LogViewer) stopFollow() {
	lv.follow = false
	lv.followGen++
	lv.deferred = nil
}

// scheduleFollow posts the next follow read logFollowInterval from now. A
// generation change (Follow off, another read's schedule, Close) drops it.
func (lv *LogViewer) scheduleFollow() {
	lv.followGen++
	gen := lv.followGen
	time.AfterFunc(logFollowInterval, func() {
		lv.app.postAndWake(func() {
			if gen != lv.followGen || !lv.follow {
				return
			}
			if lv.busy { // a read or a recycle is out
				lv.scheduleFollow()
				return
			}
			lv.followStep()
		})
	})
}

// logFollowRead is what one follow read brings back: rows are the entries not
// held yet, unless recycled, when the file is no longer the one on screen.
type logFollowRead struct {
	rows     []logRow
	recycled bool
	err      error
}

// followStep reads the end of the current log. It is not busy: the toolbar stays
// live while following, and a read started meanwhile supersedes this one.
func (lv *LogViewer) followStep() {
	if !lv.app.isConnected(lv.conn) {
		lv.failFollow("Not connected")
		return
	}
	ctx, seq := lv.read.Begin(lv.conn.Server.Context())
	sc, ref, search := lv.conn, lv.currentRef(), lv.search
	var held []*gosmo.ErrorLogEntry
	if len(lv.entries) > 0 {
		// To the second, as xp_readerrorlog reads a bound. The search's own start
		// stays if later.
		from := lv.entries[0].entry.Date.Add(-logFollowOverlap).Truncate(time.Second)
		if from.After(search.From) {
			search.From = from
		}
		for _, r := range lv.entries { // newest first
			if r.entry.Date.Before(from) {
				break
			}
			held = append(held, r.entry)
		}
	}
	lv.app.safegoRepair("following an error log", func() {
		if lv.read.Done(seq) {
			lv.failFollow("unexpectedly — see the log for details")
		}
	}, func() {
		readCtx, cancel := context.WithTimeout(ctx, logReadTimeout)
		defer cancel()
		r := new(logFollowRead)
		entries, err := sc.Server.ReadLog(readCtx, ref.Type, ref.Num, search)
		if err != nil {
			r.err = err
		} else {
			added, ok := newLogEntries(held, entries)
			r.recycled = !ok
			r.rows = slicex.Map(added, func(e *gosmo.ErrorLogEntry) logRow { return logRow{entry: e, ref: ref} })
		}
		lv.app.postAndWake(func() {
			if lv.read.Done(seq) {
				lv.receiveFollow(r)
			}
		})
	})
}

// newLogEntries is what read holds beyond held, in its own order; two entries
// can be the same in every column, so they are counted. ok is false when one of
// held is missing: the log only grows, so this is another file, the old one
// having been recycled outside gossms.
func newLogEntries(held, read []*gosmo.ErrorLogEntry) (added []*gosmo.ErrorLogEntry, ok bool) {
	// The server ends the file's last entry with a line break, and no longer once
	// another follows it.
	key := func(e *gosmo.ErrorLogEntry) gosmo.ErrorLogEntry {
		k := *e
		k.Text = strings.TrimRight(k.Text, "\r\n")
		return k
	}
	left := make(map[gosmo.ErrorLogEntry]int, len(held))
	for _, e := range held {
		left[key(e)]++
	}
	found := 0
	for _, e := range read {
		if k := key(e); left[k] > 0 {
			left[k]--
			found++
			continue
		}
		added = append(added, e)
	}
	return added, found == len(held)
}

// receiveFollow installs a follow read, or holds it while a mouse gesture or the
// grid's popup is up, since new rows end both. The event that ends them installs
// it (flushFollow), and only then is the next read scheduled.
func (lv *LogViewer) receiveFollow(r *logFollowRead) {
	if !lv.follow {
		return // turned off while it was out
	}
	if lv.busy {
		// A recycle is out, which reads again when it is done; a Refresh from here
		// would release its latch.
		lv.scheduleFollow()
		return
	}
	if lv.held || lv.OverlayActive() {
		lv.deferred = r
		return
	}
	lv.deferred = nil
	lv.applyFollow(r)
}

// flushFollow offers a held follow read again.
func (lv *LogViewer) flushFollow() {
	if lv.deferred != nil {
		lv.receiveFollow(lv.deferred)
	}
}

// applyFollow adds a follow read's rows to the grid. A recycled log is read whole
// under its own list of files, and followed on.
func (lv *LogViewer) applyFollow(r *logFollowRead) {
	switch {
	case r.err != nil:
		lv.failFollow(displayError(r.err).Error())
		return
	case r.recycled:
		t := lv.currentRef().Type
		lv.app.setStatus(fmt.Sprintf("The %s error log was recycled; following the new one", t))
		lv.reloadLogFolder(t)
		lv.Refresh()
		return
	}
	if len(r.rows) > 0 {
		// After the held rows: the sort is stable, and entries of one time stay in
		// the order the log wrote them.
		lv.entries = sortLogRowsDesc(slices.Concat(lv.entries, r.rows))
		if n := len(lv.entries) - lv.keep; n > 0 {
			clear(lv.entries[lv.keep:]) // release the rows, not only the length
			lv.entries = lv.entries[:lv.keep]
			lv.dropped += n
		}
		lv.refreshShown()
	}
	lv.scheduleFollow()
}

// failFollow ends Follow where it cannot go on and says why, keeping the rows.
func (lv *LogViewer) failFollow(why string) {
	lv.stopFollow()
	lv.refreshToolLabels()
	lv.setStatus("Follow stopped: " + why)
}

// followSuffix says Follow is on and what it has let go, for the summary.
func (lv *LogViewer) followSuffix() string {
	s := ""
	if lv.dropped > 0 {
		s = fmt.Sprintf(" — the oldest %d dropped (Refresh reads them again)", lv.dropped)
	}
	if lv.follow {
		s += fmt.Sprintf(" — following (every %d s)", int(logFollowInterval/time.Second))
	}
	return s
}
