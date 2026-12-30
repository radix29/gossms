package tui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
)

// log_viewer_load.go is the read: which files the panel is pointed at, the
// concurrent read of each, and the recycle that renumbers them. Rows are
// shaped for the grid in log_viewer_rows.go.

// ShowLog points the panel at a single log file by number alone and reads it.
// A pick from a list goes through ShowLogs with its Stamp instead.
func (lv *LogViewer) ShowLog(logType gosmo.ErrorLogType, logNum int) {
	lv.ShowLogs(logType, []logFileRef{{Type: logType, Num: logNum}})
}

// ShowLogs points the panel at a set of files and reads them. The set may span
// families; logType is what the selectors fall back to then. An empty set is
// the current log of logType: an emptied selection would leave the grid with
// nothing to describe and no way back. Reopening from another tree node comes
// through here too, so an open viewer switches files instead of a second being
// created.
func (lv *LogViewer) ShowLogs(logType gosmo.ErrorLogType, refs []logFileRef) {
	if len(refs) == 0 {
		refs = []logFileRef{{Type: logType, Num: 0}}
	}
	lv.sel = slices.Clone(refs)
	// By family, then archive number. The merge order is the selection's order
	// (sortLogRowsDesc), so a set ticked in arbitrary order must be canonicalised
	// or the same two files would merge differently by tick order.
	slices.SortFunc(lv.sel, func(a, b logFileRef) int {
		if a.Type != b.Type {
			return int(a.Type) - int(b.Type)
		}
		return a.Num - b.Num
	})
	// The selectors address exactly one family (Recycle and the single-file picker
	// can only mean one): the selection's own, or what was on screen when mixed.
	lv.logType = selectionFamily(lv.sel, logType)
	lv.Details.Scroll = 0
	lv.Load()
}

// Refresh re-reads the current file and re-enumerates every family (F5 or the
// toolbar). The enumeration is dropped, not refreshed: a cycled log renumbers
// every archive, so the cached list is stale.
func (lv *LogViewer) Refresh() {
	lv.files = make(map[gosmo.ErrorLogType][]*gosmo.ErrorLogFile)
	lv.Load()
}

// Load reads the selected files in the background and applies the merged
// result on the UI goroutine. The family's enumeration rides along so the file
// selector needs no second round trip.
func (lv *LogViewer) Load() {
	if !lv.app.isConnected(lv.conn) {
		lv.stopFollow()
		lv.entries, lv.shown, lv.readErrs = nil, nil, nil
		lv.Grid.SetData(lv.gridColumns(), nil)
		lv.setStatus("Not connected")
		return
	}
	// Begin supersedes and cancels whatever read is out. One cancel for the panel
	// to pull, but a fresh deadline per file read below: a shared logReadTimeout
	// would let a slow sp_enumerrorlogs eat the file read's half. The context is
	// released on the UI goroutine (Done in the callback or readPanicked), never
	// from the read goroutine, which must not touch lv.
	ctx, seq := lv.read.Begin(lv.conn.Server.Context())
	lv.busy = true
	lv.deferred = nil // a follow read is the superseded read's
	if lv.follow && (lv.currentRef().Num != 0 || lv.followRefusal() != "") {
		lv.stopFollow() // the new selection cannot be followed
	}
	lv.setStatus(fmt.Sprintf("Reading %s%s...", lv.scopeLabel(), lv.searchSuffix()))
	lv.refreshToolLabels()

	search := lv.search
	// Snapshotted: the selection can change while this read is out, and the result
	// must describe the files it asked for.
	refs := slices.Clone(lv.sel)
	sc := lv.conn
	// safegoRepair, not safego: busy is cleared in the callback below, which a
	// panic on the read goroutine never reaches, and toolsEnabled gates the whole
	// toolbar on it, leaving it inert until the panel closed.
	lv.app.safegoRepair("reading an error log", func() { lv.readPanicked(seq) }, func() {
		// Every family, not only the one on screen: the checklist offers cross-family
		// selection, so it needs the other families' numbering before it opens, and
		// lazy fetching would put a round trip behind a keypress. A family that cannot
		// be enumerated (no Agent, no msdb access) is left out.
		//
		// Run alongside the reads, not ahead: nothing in the read depends on it, and it
		// saves ~50 ms of a ~150 ms load on 2016 and 2017 (no gain on 2025, which
		// appears to serialise the two server-side).
		// The exception is a family an archive is read from: its list comes first, to
		// check the archive is still the file that was picked (checkLogArchives).
		enums := make(map[gosmo.ErrorLogType][]*gosmo.ErrorLogFile, len(logFamilies))
		enumerate := func(t gosmo.ErrorLogType) error {
			enumCtx, enumCancel := context.WithTimeout(ctx, logReadTimeout)
			defer enumCancel()
			files, err := sc.Server.EnumErrorLogs(enumCtx, t)
			if err == nil {
				enums[t] = files
			}
			return err
		}
		rest, checkErr := checkLogArchives(refs, enumerate, enums)
		mailOwnOnly := false
		var enumerated sync.WaitGroup
		enumerated.Add(1)
		lv.app.safego("enumerating error logs", func() {
			defer enumerated.Done()
			if slices.ContainsFunc(refs, func(r logFileRef) bool { return r.Type == gosmo.ErrorLogDatabaseMail }) {
				visCtx, visCancel := context.WithTimeout(ctx, logReadTimeout)
				mailOwnOnly = !mailVisibility(visCtx, sc).AllEvents
				visCancel()
			}
			for _, t := range rest {
				_ = enumerate(t)
			}
		})
		var rows []logRow
		var readErrs []logFileError
		if checkErr == nil {
			rows, readErrs = readLogFiles(lv.app, ctx, sc, refs, search)
		}
		enumerated.Wait()
		lv.app.postAndWake(func() {
			if !lv.read.Done(seq) {
				return
			}
			lv.busy = false
			lv.mailOwnOnly = mailOwnOnly
			maps.Copy(lv.files, enums)
			if checkErr != nil {
				lv.refuseRead(checkErr)
				return
			}
			lv.sel = refs // now pinned
			lv.refreshToolLabels()
			// Only a selection where *nothing* could be read is an error: with one of four
			// archives unreadable the grid holds the other three and summary says how many
			// landed.
			if len(readErrs) == len(refs) && len(readErrs) > 0 {
				lv.stopFollow()
				lv.refreshToolLabels()
				lv.entries, lv.shown, lv.readErrs = nil, nil, nil
				lv.Grid.SetError(displayError(readErrs[0].err))
				return
			}
			lv.readErrs = readErrs
			lv.entries = sortLogRowsDesc(rows)
			lv.keep, lv.dropped = max(logFollowKeep, len(lv.entries)), 0
			if lv.follow {
				lv.scheduleFollow()
			}
			lv.applyFilter() // resets detail.Scroll itself
		})
	})
}

// errLogRenumbered is a picked archive that is no longer the file it was listed
// as: the family was cycled outside gossms (a restart, an Agent job, another
// client).
type errLogRenumbered struct{ ref logFileRef }

func (e errLogRenumbered) Error() string {
	return fmt.Sprintf("%s logs were recycled, %s is now another file — pick a file again",
		logFamilyShortName(e.ref.Type), logFileShortLabel(e.ref))
}

// checkLogArchives enumerates each family refs reads an archive from and checks
// every pinned archive against it, pinning the unpinned ones in place. It returns
// the families left to enumerate. It runs on the read goroutine.
//
// A list that can't be read fails only a pinned archive: reading it unchecked
// could show another file under its name.
func checkLogArchives(refs []logFileRef, enumerate func(gosmo.ErrorLogType) error,
	enums map[gosmo.ErrorLogType][]*gosmo.ErrorLogFile) (rest []gosmo.ErrorLogType, err error) {
	errs := make(map[gosmo.ErrorLogType]error)
	for _, t := range logFamilies {
		if slices.ContainsFunc(refs, func(r logFileRef) bool { return r.Type == t && r.Num > 0 }) {
			errs[t] = enumerate(t)
		} else {
			rest = append(rest, t)
		}
	}
	for i, r := range refs {
		if r.Num == 0 {
			continue
		}
		if errs[r.Type] != nil {
			if r.Stamp != "" {
				return rest, errs[r.Type]
			}
			continue
		}
		now := ""
		for _, f := range enums[r.Type] {
			if f.Number == r.Num {
				now = logFileStamp(f)
			}
		}
		if r.Stamp != "" && r.Stamp != now {
			return rest, errLogRenumbered{r}
		}
		refs[i].Stamp = now
	}
	return rest, nil
}

// refuseRead empties the grid for a selection checkLogArchives would not read.
// A renumbered one also falls back to the current log, unread, as
// reanchorAfterCycle does: kept, F5 could only refuse it again. The tree's folder
// is reloaded with it, since the stale pick may have come from there.
func (lv *LogViewer) refuseRead(err error) {
	lv.stopFollow()
	lv.entries, lv.shown, lv.readErrs = nil, nil, nil
	lv.Grid.SetError(displayError(err))
	if stale, ok := errors.AsType[errLogRenumbered](err); ok {
		lv.logType = stale.ref.Type
		lv.sel = []logFileRef{{Type: stale.ref.Type}}
		lv.setStatus(stale.Error())
		lv.reloadLogFolder(stale.ref.Type)
	}
	lv.refreshToolLabels()
}

// reloadLogFolder reloads Object Explorer's folder of a family cycled outside
// gossms, whose archives it still lists by their old numbers.
func (lv *LogViewer) reloadLogFolder(t gosmo.ErrorLogType) {
	lv.app.explorer.ReloadFolders(lv.conn, func(d nodeData) bool {
		return d.Type == NodeSQLServerLogs && t == gosmo.ErrorLogSQLServer ||
			d.Type == NodeAgentErrorLogs && t == gosmo.ErrorLogAgent
	})
}

// readLogFiles reads every ref and returns the rows in ref order with whichever
// files failed. It runs on the read goroutine.
//
// Each read gets its own logReadTimeout under the panel's one cancellable ctx:
// a shared deadline would let the first slow archive eat the rest's budget. The
// pool is bounded as the Databases folder's is: an instance can keep 99
// archives and xp_readerrorlog parses the file server-side.
//
// Results go into a slice indexed by ref, not appended as they finish, so merge
// order is the selection's however reads interleave, and a timestamp tie breaks
// the same way twice.
func readLogFiles(app *App, ctx context.Context, sc *db.ServerConn, refs []logFileRef, search gosmo.LogSearch) ([]logRow, []logFileError) {
	per := make([][]logRow, len(refs))
	errs := make([]error, len(refs))
	// Seeded failed and cleared on success, not the reverse: a worker whose read
	// panicked reaches neither assignment, and a never-read file must report as
	// unread, not pass for an empty one.
	for i := range errs {
		errs[i] = errLogFileNotRead
	}

	// No onPanic: the errLogFileNotRead seed already reports a panicked read.
	app.fanOut(len(refs), "reading an error log", func(i int) {
		readCtx, cancel := context.WithTimeout(ctx, logReadTimeout)
		defer cancel()
		entries, err := sc.Server.ReadLog(readCtx, refs[i].Type, refs[i].Num, search)
		if err != nil {
			errs[i] = err
			return
		}
		rows := slicex.Map(entries, func(e *gosmo.ErrorLogEntry) logRow { return logRow{entry: e, ref: refs[i]} })
		per[i], errs[i] = rows, nil
	}, nil)

	total := 0
	for _, rows := range per {
		total += len(rows)
	}
	out := make([]logRow, 0, total)
	var failed []logFileError
	for i := range refs {
		if errs[i] != nil {
			failed = append(failed, logFileError{ref: refs[i], err: errs[i]})
			continue
		}
		out = append(out, per[i]...)
	}
	return out, failed
}

// errLogFileNotRead is readLogFiles' seed for a file whose read never
// finished: it panicked, fanOut recovered it, leaving the seed. Never the
// reason a read *failed*, only why one is missing.
var errLogFileNotRead = errors.New("the read did not finish")

// readPanicked releases the busy latch after a panic on the read goroutine
// (Load's safegoRepair step). Guarded by seq like the normal completion: a
// newer Load set busy for itself, and clearing it would re-enable a toolbar
// whose read is still out.
func (lv *LogViewer) readPanicked(seq int) {
	if !lv.read.Done(seq) {
		return
	}
	lv.busy = false
	lv.stopFollow()
	lv.refreshToolLabels()
	lv.setStatus("Read stopped unexpectedly — see the log for details")
}

// recycle closes the current log of the family on screen and starts a new one,
// after confirming. On success it reloads, replacing the archive numbering the
// file selector draws from.
func (lv *LogViewer) recycle() {
	if !lv.app.requireConn(lv.conn) {
		return
	}
	sc, logType := lv.conn, lv.logType
	// Latched before the question: busy stops a read starting under the cycle, and
	// the confirm dialog doesn't stop F5 reaching the panel; a Load begun while the
	// question was up would clear busy from under the cycle.
	lv.busy = true
	lv.app.confirmDialog().ShowConfirm("Recycle Log", cycleLogMessage(logType, sc.Opts.Server), func(confirmed bool) {
		if !confirmed {
			lv.busy = false
			return
		}
		lv.setStatus(fmt.Sprintf("Recycling the %s error log...", logType))
		// The job's repair for Load's reason (safegoRepair): busy is cleared in the
		// completion, which a panic never reaches, and toolsEnabled gates the toolbar.
		lv.app.runWithProgress(progressJob{
			title:   "Recycle Log",
			message: fmt.Sprintf("Recycling the %s error log...", logType),
			what:    "cycling an error log",
			sc:      sc,
			timeout: logReadTimeout,
			repair:  lv.recyclePanicked,
		}, func(ctx context.Context, _ progressReport) error {
			return sc.Server.CycleLog(ctx, logType)
		}, func(err error, cancelled bool) {
			lv.busy = false
			switch {
			case cancelled:
				// Reloaded anyway: the cycle may have landed before the cancel reached the
				// server.
				lv.app.setStatus(fmt.Sprintf("Recycling the %s error log cancelled", logType))
				lv.reanchorAfterCycle(logType)
				lv.Refresh()
			case err != nil:
				lv.setStatus(fmt.Sprintf("Recycle failed: %v", withPermissionAdvice(err)))
			default:
				lv.reanchorAfterCycle(logType)
				lv.Refresh()
			}
		})
	})
}

// reanchorAfterCycle drops a multi-file selection back to the current log when
// a family it draws from has just been cycled.
//
// A cycle renumbers every archive one higher and deletes the oldest, so the
// numbers a set was chosen by no longer name its files; re-reading would
// silently return a different set, one file of which may not exist. A
// single-file view keeps its number: "Archive #1" gets whatever is now #1, so it
// is unpinned for Load to accept the new file.
//
// A mixed selection is re-anchored when *any* family in it is cycled, not only
// the one the selectors address: half a merged set going stale is the same
// silent lie as all of it.
func (lv *LogViewer) reanchorAfterCycle(logType gosmo.ErrorLogType) {
	if !slices.ContainsFunc(lv.sel, func(r logFileRef) bool { return r.Type == logType }) {
		return
	}
	if !lv.multiFile() {
		lv.sel = []logFileRef{{Type: logType, Num: lv.sel[0].Num}}
		return
	}
	lv.logType = logType
	lv.sel = []logFileRef{{Type: logType, Num: 0}}
}

// recyclePanicked releases the busy latch after a panic on the cycle goroutine
// (recycle's safegoRepair step). No seq guard, unlike readPanicked: busy was
// held across the whole cycle.
func (lv *LogViewer) recyclePanicked() {
	lv.busy = false
	lv.setStatus("Recycle stopped unexpectedly — see the log for details")
}

// mailLogDeleteAll is what the Delete prompt takes for "every entry": the
// prompt refuses an empty value, too easy to accept by accident to mean the
// whole log.
const mailLogDeleteAll = "all"

// deleteMailLog purges Database Mail log entries logged before a time the user
// gives, or all of them: the Recycle cell's action on that family, which has no
// archives to cycle into. The prompt is pre-filled with the selected row's
// time (server-local, the clock every row's Date is on). Nothing is latched
// until the confirmation, since the prompt has no cancel callback to release it.
func (lv *LogViewer) deleteMailLog() {
	if !lv.app.requireConn(lv.conn) {
		return
	}
	initial := ""
	if r, ok := lv.selectedLogRow(); ok && !r.entry.Date.IsZero() {
		initial = formatLogSearchTime(r.entry.Date)
	}
	lv.app.promptDialog().ShowPrompt("Delete Database Mail Log",
		"Delete the entries logged before this server time (yyyy-mm-dd [hh:mm[:ss]]), "+
			"or type "+mailLogDeleteAll+" to delete every entry. Mail items are kept.",
		"Before:", initial, func(v string) {
			before, _ := parseMailLogCutoff(v)
			lv.confirmDeleteMailLog(before)
		})
	lv.app.promptDialog().Validate = func(v string) error {
		_, err := parseMailLogCutoff(v)
		return err
	}
}

// parseMailLogCutoff reads the Delete prompt's value: a time, or
// mailLogDeleteAll for the zero time, which Mail.DeleteLog takes as "no bound".
func parseMailLogCutoff(v string) (time.Time, error) {
	if strings.EqualFold(strings.TrimSpace(v), mailLogDeleteAll) {
		return time.Time{}, nil
	}
	t, err := parseLogSearchTime(v)
	if err != nil || t.IsZero() {
		return time.Time{}, fmt.Errorf("enter yyyy-mm-dd [hh:mm[:ss]], or %s", mailLogDeleteAll)
	}
	return t, nil
}

// confirmDeleteMailLog asks before purging, then purges and reloads. busy is
// latched before the question for recycle's reason.
func (lv *LogViewer) confirmDeleteMailLog(before time.Time) {
	sc := lv.conn
	what := "every Database Mail log entry"
	if !before.IsZero() {
		what = "the Database Mail log entries logged before " + formatLogSearchTime(before)
	}
	warn := "This cannot be undone."
	if lv.mailOwnOnly {
		// The purge is of the table, not of the filtered view this login reads.
		// Unreachable today (DatabaseMailConfigRights, which Delete needs, all
		// read the whole log; docs/decisions.md) but kept for a login granted
		// the purge procedure alone.
		warn = "You see only the entries of your own mail items; this deletes the others too. It cannot be undone."
	}
	lv.busy = true
	lv.app.confirmDialog().ShowConfirmDefaultNo("Delete Database Mail Log",
		fmt.Sprintf("Delete %s on %s?\n\n%s", what, sc.Opts.Server, warn), func(confirmed bool) {
			if !confirmed {
				lv.busy = false
				return
			}
			lv.app.runWithProgress(progressJob{
				title:   "Delete Database Mail Log",
				message: "Deleting " + what + "...",
				what:    "deleting the Database Mail log",
				sc:      sc,
				timeout: logReadTimeout,
				repair:  lv.deletePanicked,
			}, func(ctx context.Context, _ progressReport) error {
				return sc.Server.Mail().DeleteLog(ctx, before, "")
			}, func(err error, cancelled bool) {
				lv.busy = false
				switch {
				case cancelled:
					// Reloaded anyway: the delete may have landed before the cancel reached the
					// server.
					lv.app.setStatus("Deleting the Database Mail log cancelled")
				case err != nil:
					lv.setStatus(fmt.Sprintf("Delete failed: %v", withPermissionAdvice(err)))
					return
				default:
					lv.app.setStatus("Deleted " + what)
				}
				lv.Refresh()
			})
		})
}

// deletePanicked releases the busy latch after a panic on the purge goroutine
// (recyclePanicked's twin).
func (lv *LogViewer) deletePanicked() {
	lv.busy = false
	lv.setStatus("Delete stopped unexpectedly — see the log for details")
}

// cycleLogMessage is the confirmation question for recycling a log, shared by
// the toolbar and the Object Explorer folder's menu. It names what is lost:
// archives are renumbered, and the instance drops the oldest once it holds as
// many as configured.
func cycleLogMessage(logType gosmo.ErrorLogType, server string) string {
	return fmt.Sprintf(
		"Close the current %s error log on %s and start a new one?\n\n"+
			"Each archive is renumbered one higher, and the oldest is deleted once "+
			"the instance holds as many archives as it is configured to keep.",
		logType, server)
}
