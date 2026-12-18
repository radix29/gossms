package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/loop"
	"github.com/radix29/tuikit/widgets"
)

// loadHistoryDatabases fetches the server's database list for the history
// Database dropdown, then loads the selected database's backup history.
func (d *RestoreDialog) loadHistoryDatabases() {
	app, sc := d.app, d.sc
	ctx, seq := d.dbListRun.BeginTimeout(sc.Server.Context(), childFetchTimeout)
	app.safego("loading the restore database list", func() {
		// Every database, offline ones included: this dropdown picks whose backup
		// *history* to read out of msdb, which outlives the database's current state; see
		// databaseNames.
		names, err := databaseNames(ctx, sc)
		app.postAndWake(func() {
			if !d.dbListRun.Done(seq) || !d.Visible() {
				return
			}
			if err != nil {
				d.setStatusMsg(fmt.Sprintf("Load databases: %v", err), true)
				return
			}
			cur := d.ddHistDB.Value()
			dd := widgets.NewDropDown("Database:   ", names, 40)
			for i, n := range names {
				if n == cur {
					dd.SetSelected(i)
					break
				}
			}
			d.ddHistDB = dd
			d.rebuildFocusable()
			d.setFocus(d.focusIdx)
			d.prevHistDB = d.ddHistDB.Value()
			d.loadHistory(d.prevHistDB)
			d.autoFillTarget(d.prevHistDB)
		})
	})
}

// loadHistory fetches dbName's msdb backup history into the Backup Set
// dropdown, most recent first, capped at maxHistorySets.
func (d *RestoreDialog) loadHistory(dbName string) {
	d.history, d.allHistory, d.planOffered = nil, nil, false
	d.ddHistSet = widgets.NewDropDown("Backup Set: ", nil, histSetWidth)
	d.rebuildFocusable()
	if dbName == "" {
		return
	}
	app, sc := d.app, d.sc
	ctx, seq := d.historyRun.BeginTimeout(sc.Server.Context(), childFetchTimeout)
	d.setStatusMsg("Loading backup history for "+dbName+"...", false)
	app.safego("loading backup history", func() {
		hist, err := sc.Server.BackupHistory(ctx, dbName)
		app.postAndWake(func() {
			if !d.historyRun.Done(seq) || !d.Visible() {
				return
			}
			if err != nil {
				d.setStatusMsg(fmt.Sprintf("Backup history: %v", err), true)
				return
			}
			hist, deviceless := restorableHistory(hist)
			d.allHistory = hist
			d.planOffered = slices.ContainsFunc(hist, func(b *gosmo.BackupInfo) bool { return b.SetType == gosmo.BackupSetDatabase })
			if len(hist) > maxHistorySets {
				hist = hist[:maxHistorySets]
			}
			d.history = hist
			var labels []string
			if d.planOffered {
				labels = append(labels, planEntryLabel)
			}
			for _, b := range hist {
				labels = append(labels, b.BackupFinish.Format("2006-01-02 15:04")+"  "+
					core.PadRight(backupSetLabel(b.SetType), 15)+" "+historyDeviceLabel(historyDevices(b)))
			}
			d.ddHistSet = widgets.NewDropDown("Backup Set: ", labels, histSetWidth)
			d.rebuildFocusable()
			d.setFocus(d.focusIdx)
			if len(hist) == 0 && deviceless > 0 {
				// Form mode wraps the status to two lines; keep it inside them.
				d.setStatusMsg(fmt.Sprintf("No restorable backups for %s — its %d are automated (no device); "+
					"use Azure point-in-time restore.", dbName, deviceless), true)
			} else if len(hist) == 0 {
				d.setStatusMsg("No backup history for "+dbName, true)
			} else {
				d.setRestingStatus()
			}
		})
	})
}

// restorableHistory drops the history entries no RESTORE can name
// (gosmo.BackupInfo.Restorable), returning the rest in order and how many were
// dropped.
//
// On a Managed Instance (t-qmi-01) deviceless automated backups were every row of
// every database's history, so they are dropped before loadHistory's cap or they
// crowd out the user's own URL backups. Filtered here, not in BackupHistory: the
// Backup History viewer and Database Properties list the same rows, and there they
// are true history.
func restorableHistory(hist []*gosmo.BackupInfo) ([]*gosmo.BackupInfo, int) {
	kept := slices.DeleteFunc(slices.Clone(hist), func(b *gosmo.BackupInfo) bool {
		return !b.Restorable()
	})
	return kept, len(hist) - len(kept)
}

// restoreSource is the backup the form names: every device it is read from, and
// where on them the set sits.
//
// devices is one path for a plain backup and every stripe of a striped one: a
// RESTORE, and each read the dialog makes before it, has to name them all, and one
// stripe alone is refused ("The media set has 2 media families but only 1 are
// provided").
//
// setNumber is the history entry's WITH FILE = n (gosmo.BackupInfo.SetNumber), 0
// for a typed path or set 1. A file written with NOINIT holds one set per backup
// appended to it, and a RESTORE that leaves WITH FILE off reads set 1, the oldest,
// so picking the newest history entry restored the oldest backup in the file.
type restoreSource struct {
	devices   []string
	setNumber int
}

// first is the source's first device, "" for none: what the URL and Browse rules
// look at, since a striped set's stripes share one kind.
func (s restoreSource) first() string {
	if len(s.devices) == 0 {
		return ""
	}
	return s.devices[0]
}

// targets is the source as RESTORE's FROM list.
func (s restoreSource) targets() []gosmo.BackupTarget {
	t := make([]gosmo.BackupTarget, len(s.devices))
	for i, dev := range s.devices {
		t[i] = gosmo.DiskTarget(dev)
	}
	return t
}

// sourceLabel names devices for display: the first one's file name, and how
// many files a striped set spans.
func sourceLabel(devices []string) string {
	if len(devices) == 0 {
		return ""
	}
	label := gosmo.ServerPathBase(devices[0])
	if len(devices) > 1 {
		label += fmt.Sprintf(" (%d files)", len(devices))
	}
	return label
}

// historyDeviceLabel is sourceLabel for a Backup Set dropdown entry, where the
// file name comes last and is clipped first: the file count goes in front of it,
// so a striped set still says so when its name does not fit.
func historyDeviceLabel(devices []string) string {
	if len(devices) > 1 {
		return fmt.Sprintf("[%d files] %s", len(devices), gosmo.ServerPathBase(devices[0]))
	}
	return sourceLabel(devices)
}

// historyDevices is b's device list, falling back to DeviceName for an entry built
// with only that.
func historyDevices(b *gosmo.BackupInfo) []string {
	if len(b.Devices) > 0 {
		return b.Devices
	}
	if b.DeviceName != "" {
		return []string{b.DeviceName}
	}
	return nil
}

// sourceForRestore returns the backup the current form selects: the typed
// file path, or the picked history entry's devices and position. For a plan it
// is the previewed plan's full backup, the set Analyze and Files show — the only
// one that places the database's files — and nothing when there is no plan.
func (d *RestoreDialog) sourceForRestore() restoreSource {
	if d.rbSource.Selected() == 0 {
		if dev := strings.TrimSpace(d.fFile.Value()); dev != "" {
			return restoreSource{devices: []string{dev}}
		}
		return restoreSource{}
	}
	b := d.historyPick()
	if d.planPicked() {
		if plan, err := d.previewPlan(); err == nil {
			b = plan.Sets[0]
		}
	}
	if b != nil {
		return restoreSource{devices: historyDevices(b), setNumber: b.SetNumber()}
	}
	return restoreSource{}
}

// deviceForRestore returns the first device of the backup the form selects,
// "" for none.
func (d *RestoreDialog) deviceForRestore() string { return d.sourceForRestore().first() }

// selectedHeader returns the backup set the inspect view is showing and the
// restore will target, or nil when there are no headers. The nil return is not
// decoration: this runs on the UI goroutine, where safego's recovery cannot reach, so an
// index into an empty slice takes the process down with the terminal still on the
// alternate screen. A stale headerIdx falls back to the first set.
func (d *RestoreDialog) selectedHeader() *gosmo.BackupHeader {
	if len(d.headers) == 0 {
		return nil
	}
	if d.headerIdx < 0 || d.headerIdx >= len(d.headers) {
		return d.headers[0]
	}
	return d.headers[d.headerIdx]
}

// selectHeader moves the inspect view to backup set i, clamped: left/right at
// either end stays put rather than wrapping, so holding an arrow can't cycle past
// the set the user meant to stop on.
//
// Each set on a device has its own file list, so moving between them re-reads it.
// Without that the Files Included panel shows the first set's files under a header
// naming a different one.
func (d *RestoreDialog) selectHeader(i int) {
	was := d.headerIdx
	d.headerIdx = core.Clamp(i, 0, len(d.headers)-1)
	if d.headerIdx != was {
		d.loadFileList()
	}
}

// loadFileList re-reads the selected backup set's file list in the background.
// Held left/right fires one per set crossed; fileRun cancels each one the next
// replaces and drops every answer but the newest.
func (d *RestoreDialog) loadFileList() {
	src, fileNumber := restoreSource{devices: d.inspectDevs}, d.restoreFileNumber()
	if len(src.devices) == 0 {
		return
	}
	// Captured here, never read as d.sc inside the goroutine: show() replaces d.sc
	// when the dialog is reopened, on another server as like as not.
	app, sc := d.app, d.sc
	ctx, seq := d.fileRun.BeginTimeout(sc.Server.Context(), childFetchTimeout)
	app.safego("reading a backup set's file list", func() {
		files, err := sc.Server.BackupFileList(ctx, fileNumber, src.targets()...)
		app.postAndWake(func() {
			if !d.fileRun.Done(seq) || !d.Visible() {
				return
			}
			if err != nil {
				d.setStatusMsg(err.Error(), true)
				return
			}
			d.files = files
		})
	})
}

// restoreFileNumber is the WITH FILE = n for the set the inspect view is showing
// (gosmo.BackupHeader.SetNumber), 0 with no headers.
//
// Every path that names a set derives it from SetNumber: the restore, the MOVE
// clauses built from that set's file list, and the Files Included panel. They must
// agree: a file list read from a different set names logical files the restored
// set does not contain, which fails the whole RESTORE.
func (d *RestoreDialog) restoreFileNumber() int {
	if h := d.selectedHeader(); h != nil {
		return h.SetNumber()
	}
	return 0
}

// fileNumberFor is the WITH FILE = n a restore of src sends: the set the inspect
// view is showing when src is the backup it analyzed, or else the history entry's
// own position.
//
// The inspect view's set only counts for the devices it was read from. Analyze a
// multi-set file, move to set 3, then pick a history entry on another file: its
// restore must not send WITH FILE = 3 against a file that may lack a third set
// or hold a different backup there.
//
// Set 1 sends no clause, by SetNumber's rule: it is what SQL Server reads without
// one.
func (d *RestoreDialog) fileNumberFor(src restoreSource) int {
	if len(d.headers) > 0 && len(src.devices) > 0 && slices.Equal(d.inspectDevs, src.devices) {
		return d.restoreFileNumber()
	}
	return src.setNumber
}

// headerAt is the index of the header for setNumber, 0 when none matches: where
// the inspect view opens for a history entry.
func headerAt(headers []*gosmo.BackupHeader, setNumber int) int {
	for i, h := range headers {
		if h.SetNumber() == setNumber {
			return i
		}
	}
	return 0
}

// analyze reads the backup's header and file list in the background and switches
// to the inspection view (the mockup's "Backup Information").
func (d *RestoreDialog) analyze() { d.loadBackupInfo(restoreModeInspect) }

// loadBackupInfo reads the backup's header and file list in the background, then
// switches to next: the inspection view, or the Files view, both of which render
// that same data.
func (d *RestoreDialog) loadBackupInfo(next int) {
	src := d.sourceForRestore()
	if len(src.devices) == 0 {
		d.setStatusMsg("Select a backup file or history entry first.", true)
		return
	}
	d.setStatusMsg("Analyzing backup...", false)
	app, sc := d.app, d.sc // see loadFileList
	// The file list an arrow key was re-reading is for the device this replaces.
	d.fileRun.Abandon()
	ctx, seq := d.infoRun.BeginTimeout(sc.Server.Context(), childFetchTimeout)
	app.safego("analyzing the backup device", func() {
		headers, err := sc.Server.BackupHeaders(ctx, src.targets()...)
		// A history entry opens the view on its own set, a typed path on the first: the
		// entry the user picked is the backup they meant.
		idx := headerAt(headers, src.setNumber)
		var files []*gosmo.BackupFile
		if err == nil && len(headers) > 0 {
			// The file list must name the set the view opens on, by the rule selectHeader's
			// reload uses; otherwise the panel disagrees with itself the moment the user
			// arrows off and back.
			files, err = sc.Server.BackupFileList(ctx, headers[idx].SetNumber(), src.targets()...)
		}
		app.postAndWake(func() {
			if !d.infoRun.Done(seq) || !d.Visible() {
				return
			}
			if err != nil {
				d.setStatusMsg(err.Error(), true)
				return
			}
			if len(headers) == 0 {
				d.setStatusMsg("No backup sets found on "+sourceLabel(src.devices), true)
				return
			}
			d.headers, d.files, d.inspectDevs = headers, files, src.devices
			d.headerIdx = idx
			d.autoFillTarget(headers[idx].DatabaseName)
			d.setRestingStatus()
			if next == restoreModeFiles {
				d.enterFilesMode()
				return
			}
			d.mode = restoreModeInspect
			d.setModeButtons()
			d.SetTitle("Backup Information")
		})
	})
}

// startRestore validates the form, then checks whether the target database
// already exists: if so the restore would overwrite it, so beginRestore only runs
// after confirmOverwrite's typed confirmation.
func (d *RestoreDialog) startRestore() {
	src := d.sourceForRestore()
	target := strings.TrimSpace(d.fTarget.Value())
	if len(src.devices) == 0 {
		d.setStatusMsg("Select a backup file or history entry first.", true)
		return
	}
	if target == "" {
		d.setStatusMsg("Target database name is required.", true)
		return
	}
	if !d.checkRecoveryFields() || d.planPicked() && !d.checkPlanFields(target) {
		return
	}

	d.setStatusMsg("Checking target database...", false)
	app, sc := d.app, d.sc
	ctx, seq := d.checkRun.BeginTimeout(sc.Server.Context(), childFetchTimeout)
	app.safego("preparing the restore", func() {
		dbs, err := sc.Server.Databases(ctx)
		app.postAndWake(func() {
			if !d.checkRun.Done(seq) || !d.Visible() {
				return
			}
			if err != nil {
				d.setStatusMsg(fmt.Sprintf("Check target database: %v", err), true)
				return
			}
			d.setRestingStatus()
			existing := newNameSet(serverCollation(sc))
			for _, dbo := range dbs {
				existing.Add(dbo.Name)
			}
			if existing.Has(target) {
				d.confirmOverwrite(target, func() { d.beginRestore(src, target) })
				return
			}
			d.beginRestore(src, target)
		})
	})
}

// confirmOverwrite gates a restore that would overwrite an existing database
// behind retyping its first 4 characters. Shorter than the Always On prompts,
// which ask for the whole name: a target typed into this dialog is already in
// front of the user, so the prompt is a pause rather than a transcription.
func (d *RestoreDialog) confirmOverwrite(target string, proceed func()) {
	runes := []rune(target)
	prefix := target
	if len(runes) > 4 {
		prefix = string(runes[:4])
	}
	d.app.confirmTypedDialog().ShowTypedConfirm(
		"Confirm Overwrite",
		fmt.Sprintf("Database %q already exists. Restoring will overwrite it.", target),
		prefix,
		func(confirmed bool) {
			if confirmed {
				proceed()
			}
		},
	)
}

// beginRestore switches to the progress view and runs the restore as a background
// Task: startRestore's working half, run immediately for a new target or after
// confirmOverwrite for an existing one.
func (d *RestoreDialog) beginRestore(src restoreSource, target string) {
	// Snapshotted on the UI goroutine: runRestore reads them from a background one,
	// where the dialog's state must not be touched.
	req := d.restoreRequest(src, target)
	req.verify = d.cbVerify.Checked()

	app, sc := d.app, d.sc
	task, ctx := app.tasks.Start(sc.Server.Context(), "Restore "+target)
	d.task = task
	d.taskTarget = target
	d.taskSource = sourceLabel(src.devices)
	if req.plan != nil {
		d.taskSource = "restore plan from " + req.plan.database + "'s backup history"
	}
	d.mode = restoreModeProgress
	d.setModeButtons()
	d.SetTitle("Restore Database - Progress")

	// safegoRepair for the same reason as startBackup's.
	app.safegoRepair("the restore", func() { app.tasks.Finish(task, loop.ErrTaskPanicked) }, func() {
		var err error
		if req.plan != nil {
			err = runRestorePlan(ctx, app, sc.Server, task, req)
		} else {
			err = runRestore(ctx, app, sc.Server, task, req)
		}
		if err == nil {
			app.postAndWake(func() { app.reloadDatabasesFolder(sc) })
		}
		app.tasks.Done(task, err)
	})
}

// restoreRequest is everything a restore reads off the form, snapshotted on the
// UI goroutine for runRestore and script(), which run on another.
type restoreRequest struct {
	src                         restoreSource
	target                      string
	replace, verify, closeConns bool
	recovery                    gosmo.RestoreRecovery
	// standbyFile is WITH STANDBY's undo file, "" for any other recovery.
	standbyFile string
	// stopAt is the point in time to stop a log restore at, nil for the whole log.
	stopAt *time.Time
	// fileNumber is the backup set to restore (WITH FILE = n), 0 for the first; see
	// fileNumberFor.
	fileNumber int
	reloc      gosmo.RestoreRelocation
	// plan restores a plan from history instead of src (planRequest), nil for one
	// set.
	plan *planRequest
}

// restoreRequest snapshots the form for a restore or script of src into target.
// verify is left for the caller: only a real restore verifies. The recovery
// fields are checkRecoveryFields', already passed: an unparsable point in time
// cannot reach here.
func (d *RestoreDialog) restoreRequest(src restoreSource, target string) restoreRequest {
	req := restoreRequest{
		src:        src,
		target:     target,
		recovery:   recoveryStates[d.rbRecovery.Selected()],
		replace:    d.cbReplace.Checked(),
		closeConns: d.cbClose.Checked(),
		fileNumber: d.fileNumberFor(src),
		reloc:      d.relocation(),
	}
	if d.planPicked() {
		req.plan = &planRequest{database: d.ddHistDB.Value()}
		if d.cbTail.Checked() && d.sc != nil {
			req.plan.tailDevice = tailLogDevice(d.sc.Server.Info().DefaultBackupPath, req.plan.database, time.Now())
		}
	}
	if req.recovery == gosmo.RestoreWithStandBy {
		req.standbyFile = strings.TrimSpace(d.fStandby.Value())
	}
	req.stopAt, _ = parseStopAt(d.fStopAt.Value())
	return req
}

// runRestore is the background body of startRestore: verify (optional), read
// metadata, relocate files for a renamed target, then the RESTORE itself with
// progress, closing existing connections in the same batch when asked.
//
// It is a function of srv, not a method reading d.sc: the restore is a Task that
// outlives Hide, and reopening the dialog on another server replaces d.sc while
// this is still in VerifyBackup. Read through the dialog, the headers, file list
// and default directories came from the second server while the RESTORE ran on
// the first, giving MOVE clauses naming the wrong server's folders.
func runRestore(ctx context.Context, app *App, srv *gosmo.Server, task *Task, req restoreRequest) error {
	app.tasks.Progress(task, -1, "Reading backup metadata...")
	h, err := restoreSet(ctx, srv, req)
	if err != nil {
		return err
	}
	if req.verify {
		app.tasks.Progress(task, -1, "Verifying backup...")
		// The set being restored, not VERIFYONLY's default of set 1: on a file
		// appended to, that is the oldest backup, so a damaged chosen set passed and a
		// damaged set 1 failed a good restore. CHECKSUM only where the set has them:
		// the server refuses it on a set taken without.
		vopts := gosmo.VerifyOptions{FileNumber: h.SetNumber(), Checksum: h.HasChecksums}
		if err := srv.VerifyBackup(ctx, vopts, req.src.targets()...); err != nil {
			return err
		}
	}

	ropts, err := restoreOptionsFor(ctx, srv, req, h)
	if err != nil {
		return err
	}

	app.tasks.Progress(task, -1, "Restoring...")
	ropts.Progress = func(pct int, msg string) { app.tasks.Progress(task, pct, msg) }
	return srv.Restore(ctx, ropts)
}

// buildRestoreOptions resolves req into a gosmo.RestoreOptions, including the
// MOVE clauses its plan asks for: the read-only metadata lookup shared by
// runRestore, which executes the result, and script(), which only renders it as
// T-SQL. It reads srv only, never the dialog; see runRestore.
//
// closeConns is left to gosmo, which closes the connections in the RESTORE's own
// batch. As a separate SET SINGLE_USER first, the freed slot was anyone's until
// the RESTORE arrived (gossms's own background reads included) and a Managed
// Instance refused the statement outright; gosmo also puts the database back to
// MULTI_USER, including after a cancelled restore.
func buildRestoreOptions(ctx context.Context, srv *gosmo.Server, req restoreRequest) (gosmo.RestoreOptions, error) {
	h, err := restoreSet(ctx, srv, req)
	if err != nil {
		return gosmo.RestoreOptions{}, err
	}
	return restoreOptionsFor(ctx, srv, req, h)
}

// restoreSet reads the header of the backup set req restores.
func restoreSet(ctx context.Context, srv *gosmo.Server, req restoreRequest) (*gosmo.BackupHeader, error) {
	headers, err := srv.BackupHeaders(ctx, req.src.targets()...)
	if err != nil {
		return nil, err
	}
	if len(headers) == 0 {
		return nil, fmt.Errorf("no backup sets found on %s", sourceLabel(req.src.devices))
	}
	// The set actually being restored: a device can hold sets from more than one
	// database, and its own name decides whether MOVE clauses are needed. A history
	// entry whose file was since overwritten WITH INIT names a set the device no
	// longer has; restoring set 1 instead would restore a different backup.
	h := gosmo.BackupSetAt(headers, req.fileNumber)
	if h == nil {
		return nil, fmt.Errorf("backup set %d is no longer on %s", req.fileNumber, sourceLabel(req.src.devices))
	}
	// Refused here, before Verify: a full or differential set read with STOPAT
	// either fails (the point is before it) or ignores it, and neither is the
	// point-in-time restore asked for. A restore sequence takes its point on the
	// log that holds it.
	if req.stopAt != nil && h.SetType != gosmo.BackupSetLog {
		return nil, fmt.Errorf("a point in time applies to a transaction log backup, and the set restored is a %s backup",
			strings.ToLower(backupSetTypeName(h.SetType)))
	}
	return h, nil
}

// restoreOptionsFor is buildRestoreOptions for the set h restoreSet read.
func restoreOptionsFor(ctx context.Context, srv *gosmo.Server, req restoreRequest, h *gosmo.BackupHeader) (gosmo.RestoreOptions, error) {
	// Only a set that lays the files down takes MOVE clauses (FromHeader), so only its
	// file list is worth reading.
	var files []*gosmo.BackupFile
	if h.SetType.PlacesFiles() && req.reloc.NeedsFileList(h.DatabaseName, req.target) {
		// The file list must name the same set as WITH FILE. Asking for the device without
		// one describes set 1, whose logical file names belong to a different database
		// whenever backups were appended, and MOVE clauses naming files the restored set
		// lacks fail the RESTORE.
		var err error
		if files, err = srv.BackupFileList(ctx, h.SetNumber(), req.src.targets()...); err != nil {
			return gosmo.RestoreOptions{}, err
		}
	}

	opts := gosmo.RestoreOptions{
		Database:    req.target,
		Devices:     req.src.targets(),
		Recovery:    req.recovery,
		StandByFile: req.standbyFile,
		StopAt:      req.stopAt,
		Replace:     req.replace,

		CloseExistingConnections: req.closeConns,
	}
	opts.FromHeader(h, files, req.reloc)
	return opts, nil
}

// script builds the RESTORE statement's T-SQL, including the file relocation this
// dialog would perform for a renamed target, and opens it in a new query window.
// Only buildRestoreOptions' read-only metadata lookup touches the server.
func (d *RestoreDialog) script() {
	src := d.sourceForRestore()
	target := strings.TrimSpace(d.fTarget.Value())
	if len(src.devices) == 0 {
		d.setStatusMsg("Select a backup file or history entry first.", true)
		return
	}
	if target == "" {
		d.setStatusMsg("Target database name is required.", true)
		return
	}
	if !d.checkRecoveryFields() || d.planPicked() && !d.checkPlanFields(target) {
		return
	}
	req := d.restoreRequest(src, target) // snapshots on the UI goroutine — see beginRestore

	d.setStatusMsg("Building script...", false)
	app, sc := d.app, d.sc
	ctx, seq := d.scriptRun.BeginTimeout(sc.Server.Context(), childFetchTimeout)
	app.safego("scripting the restore", func() {
		var stmt string
		var err error
		if req.plan != nil {
			stmt, err = planScript(ctx, sc.Server, req)
		} else if ropts, berr := buildRestoreOptions(ctx, sc.Server, req); berr != nil {
			err = berr
		} else {
			// The instance's own form: on a Managed Instance, closing connections is KILLs
			// rather than the SINGLE_USER it refuses.
			stmt, err = sc.Server.BuildRestoreStatement(ropts)
		}
		app.postAndWake(func() {
			if !d.scriptRun.Done(seq) || !d.Visible() {
				return
			}
			if err != nil {
				d.setStatusMsg(err.Error(), true)
				return
			}
			d.setRestingStatus()
			app.openQueryWithText(sc, "", stmt)
		})
	})
}
