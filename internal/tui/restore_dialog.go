package tui

import (
	"errors"
	"slices"
	"strings"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/widgets"
)

// RestoreDialog modes: the option form, the backup-inspection view Analyze Backup
// switches to, the file-relocation view Files switches to, and the in-place
// progress view once the restore runs.
const (
	restoreModeForm = iota
	restoreModeInspect
	restoreModeFiles
	restoreModeProgress
)

// File-relocation modes, in the order the Files view's radio lists them.
// relocation maps each onto gosmo.RelocationMode, which owns the rules.
const (
	// relocAuto relocates every file to the server's default data/log folders, but
	// only when the target name differs from the backup's: restoring a copy next to
	// the original would otherwise have the two databases fighting over the same
	// physical files. The dialog's default.
	relocAuto = iota
	// relocOriginal restores every file to the path recorded in the backup.
	relocOriginal
	// relocFolder relocates every file into the folders named in the Files view,
	// whether or not the database is being renamed.
	relocFolder
)

// Recovery Options radio entries, in the order it lists them; recoveryStates maps
// each onto gosmo's recovery state.
const (
	recoverOnline = iota
	recoverNoRecovery
	recoverStandby
)

var recoveryStates = []gosmo.RestoreRecovery{
	recoverOnline:     gosmo.RestoreWithRecovery,
	recoverNoRecovery: gosmo.RestoreWithNoRecovery,
	recoverStandby:    gosmo.RestoreWithStandBy,
}

const (
	restoreDialogW = 72
	restoreDialogH = 26
)

// maxHistorySets caps how many backup-history entries the Backup Set dropdown
// lists (most recent first); its open list doesn't scroll.
const maxHistorySets = 10

// histSetWidth is the Backup Set dropdown's width: as wide as the form leaves
// room for, since the device name is the last thing on each entry and the first
// thing clipped.
const histSetWidth = 53

// Button rows. The form's labels are kept short deliberately: five buttons at
// "Analyze Backup" width don't fit inside restoreDialogW. The inspect row has room
// to spell "File Locations" out but says "Files" like the form, because both open
// the same view and two names read as two destinations.
var (
	restoreFormButtons    = []string{"Analyze", "Files", "Script", "Start Restore", "Cancel"}
	restoreInspectButtons = []string{"Files", "Restore", "Back"}
	restoreFilesButtons   = []string{"Restore", "Back"}
)

// RestoreDialog is the Restore Database dialog (Object Explorer, database node and
// Databases folder). The source is either a backup file path or an entry picked
// from msdb backup history; the restore runs as a background Task (tasks.go), so
// Hide can dismiss the progress view while it keeps running.
//
// When the target database name differs from the one in the backup, every file is
// relocated (MOVE) to the server's default data/log directories under a
// "<target>_<logical name>" name, so restoring a copy next to the original works
// without the two databases fighting over the same files.
type RestoreDialog struct {
	dialogs.ModalDialog
	app *App
	sc  *db.ServerConn

	mode int

	rbSource   *widgets.RadioBox
	fFile      *widgets.InputField
	btnBrowse  *widgets.Button
	ddHistDB   *widgets.DropDown
	ddHistSet  *widgets.DropDown
	fTarget    *widgets.InputField
	rbRecovery *widgets.RadioBox
	cbReplace  *widgets.CheckBox
	cbVerify   *widgets.CheckBox
	cbClose    *widgets.CheckBox
	// cbTail backs up the tail of the log before a plan's restore, in the form
	// only while the plan entry is picked (planPicked).
	cbTail *widgets.CheckBox
	// fStandby is WITH STANDBY's undo file, in the form only while that option is
	// picked; fStopAt is the optional point in time (STOPAT) for a log set.
	fStandby *widgets.InputField
	fStopAt  *widgets.InputField

	// Files view (restoreModeFiles): where the restored database's files land, and
	// the folders relocFolder puts them in.
	rbReloc   *widgets.RadioBox
	fDataDir  *widgets.InputField
	fLogDir   *widgets.InputField
	btnDefLoc *widgets.Button
	// filesFocus is the Files view's focusIdx, over filesFocusable.
	filesFocus int

	// focusIdx == len(focusable) is the form's button row, the stop after the
	// last field (dialogs.RingStep, ButtonRowKey), and filesFocus ==
	// len(filesFocusable()) the Files view's; the view's fields are blurred
	// while it holds focus. btnFocus is the button the row would press: the
	// first while focus is in a field, so Enter from one presses it.
	focusIdx  int
	focusable []focusable
	btnFocus  int

	status    string
	statusErr bool
	// statusResting marks status as restingStatus's, which applyDeviceRules may
	// replace as the form changes; any other message stays until the next one.
	statusResting bool

	// Label rows computed by layoutForm, read by Draw.
	sourceLabelY int
	targetLabelY int

	// Source-change detection (syncSourceState): prevSource tracks the Restore From
	// radio, prevHistDB the history-database dropdown.
	prevSource   int
	prevHistDB   string
	prevRecovery int
	prevPlan     bool

	// lastAutoTarget mirrors BackupDialog.lastAutoDest: the target name the dialog
	// filled in itself, so it only overwrites an unedited field.
	lastAutoTarget string
	// lastAutoStandby is the same for the standby file: the default autoFillStandby
	// last put there, followed while unedited.
	lastAutoStandby string

	// histLoaded records that the history-database list fetch has been kicked off for
	// this show(); history holds the selected database's backup sets, in the Backup
	// Set dropdown's order.
	histLoaded bool
	history    []*gosmo.BackupInfo
	// allHistory is the selected database's restorable history uncapped, what a
	// plan is previewed from; planOffered puts the plan entry (planEntryLabel)
	// first in the Backup Set dropdown, ahead of history, when it holds a full
	// backup to start one.
	allHistory  []*gosmo.BackupInfo
	planOffered bool

	// One latest per kind of load, so a newer load supersedes and cancels only its own
	// kind: a single shared token let a history load started during "Checking target
	// database..." drop startRestore's answer, and the restore never began. Every one
	// is abandoned by show and Hide (abandonLoads).
	dbListRun  latest // the history Database dropdown (loadHistoryDatabases)
	historyRun latest // the selected database's backup sets (loadHistory)
	infoRun    latest // Analyze's headers and file list (loadBackupInfo)
	fileRun    latest // the file list of the set arrowed to (loadFileList)
	checkRun   latest // OK's does-the-target-exist check (startRestore)
	scriptRun  latest // Script's statement build (script)

	// defDirs is the server's default data and log directories as read when the dialog
	// opened (Server.DefaultPaths), nil until that read lands; defaultDirs falls back
	// to the connect-time snapshot until then. The snapshot alone went stale: a
	// default moved in SSMS since connect sent a relocated restore's files to the old
	// directory.
	defDirs  *gosmo.DefaultPaths
	defPaths latest

	// drag is the text-selection gesture a click in one of the dialog's text fields
	// starts; see dialogs.FieldGesture for the ordering its three calls depend on.
	drag dialogs.FieldGesture

	// Inspection data (restoreModeInspect), from Analyze Backup. inspectDevs is the
	// device list headers and files were read from: one path, or every stripe of a
	// striped set.
	headers     []*gosmo.BackupHeader
	files       []*gosmo.BackupFile
	inspectDevs []string

	// headerIdx is which of headers the inspect view shows and the restore targets,
	// carried into RestoreOptions.FileNumber. A device written with NOINIT holds
	// several backup sets (a full at position 1, then differentials or logs), and
	// RESTORE without WITH FILE = n always takes the first, so leaving this at 0 would
	// restore the full backup whichever set the user was looking at.
	headerIdx int

	// task is the running (or finished) restore the progress view renders.
	task       *Task
	taskTarget string
	taskSource string
}

// NewRestoreDialog creates the dialog. Widgets are built per show().
func NewRestoreDialog(app *App) *RestoreDialog {
	d := &RestoreDialog{app: app}
	d.InitModal("Restore Database", restoreDialogW, restoreDialogH)
	d.FieldGesture = &d.drag
	return d
}

// show resets the dialog to a fresh form for sc/dbName and displays it.
func (d *RestoreDialog) show(sc *db.ServerConn, dbName string) {
	d.sc = sc
	d.mode = restoreModeForm
	d.btnFocus = 0
	d.task = nil
	d.headers, d.files, d.inspectDevs = nil, nil, nil
	d.headerIdx = 0
	d.history, d.allHistory, d.planOffered = nil, nil, false
	d.histLoaded = false
	d.abandonLoads()
	d.SetTitle("Restore Database")
	// Literal, not restingStatus(): the widgets it reads through deviceForRestore are
	// built below and are nil on the first showing. applyDeviceRules refreshes it once
	// they exist.
	d.setStatusMsg("Ready", false)

	d.rbSource = widgets.NewRadioBox("Restore From:", []string{"Backup File", "Backup History"})
	d.btnBrowse = widgets.NewButton("Browse", d.browseFile)
	d.fFile = widgets.NewInputField("", d.fileFieldWidth(), false)
	var histItems []string
	if dbName != "" {
		histItems = []string{dbName}
	}
	d.ddHistDB = widgets.NewDropDown("Database:   ", histItems, 40)
	d.ddHistSet = widgets.NewDropDown("Backup Set: ", nil, histSetWidth)
	// As wide as the Backup File row above it: its field, the gap and Browse.
	d.fTarget = widgets.NewInputField("", d.fileFieldWidth()+1+d.btnBrowse.Width(), false)
	d.rbRecovery = widgets.NewRadioBox("Recovery Options:", []string{"WITH RECOVERY", "WITH NORECOVERY", "WITH STANDBY"})
	d.cbReplace = widgets.NewCheckBox("Replace existing database (WITH REPLACE)")
	d.cbVerify = widgets.NewCheckBox("Verify backup before restore")
	d.cbVerify.SetChecked(true)
	d.cbClose = widgets.NewCheckBox("Close existing connections")
	d.cbClose.SetChecked(true)
	d.cbTail = widgets.NewCheckBox("Tail-log backup first")
	d.fStandby = widgets.NewInputField("Standby file: ", standbyFieldWidth, false)
	d.fStopAt = widgets.NewInputField("Point in time:", stopAtFieldWidth, false)
	d.prevRecovery = recoverOnline
	d.prevPlan = false
	d.lastAutoStandby = ""

	d.rbReloc = widgets.NewRadioBox("File Locations:", []string{
		"Relocate to the default folders when renaming the database",
		"Keep the locations recorded in the backup",
		"Relocate all files to the folders below",
	})
	d.btnDefLoc = widgets.NewButton("Default Location", d.fillDefaultLocation)
	d.fDataDir = widgets.NewInputField("Data folder:", d.dirFieldWidth(), false)
	d.fLogDir = widgets.NewInputField("Log folder: ", d.dirFieldWidth(), false)
	d.filesFocus = 0
	// Pre-filled so the Relocate option is usable the moment it's picked; Default
	// Location puts these same values back after an edit.
	d.defDirs = nil
	d.fillDefaultLocation()
	d.loadDefaultPaths()

	d.prevSource = 0
	d.prevHistDB = d.ddHistDB.Value()
	d.lastAutoTarget = dbName
	d.fTarget.SetValue(dbName)

	d.applyDeviceRules()

	d.rebuildFocusable()
	d.ModalDialog.Show()
	// A latch must not survive into the next showing: a dialog dismissed mid-drag
	// would reopen still routing every click to that field.
	d.drag.Clear()
	d.setFocus(0)
}

// Hide closes the dialog and abandons every load still out, so none keeps holding
// a connection for a dialog no one is looking at. A running restore is a Task, not
// a load, and carries on.
func (d *RestoreDialog) Hide() {
	d.abandonLoads()
	d.ModalDialog.Hide()
}

func (d *RestoreDialog) abandonLoads() {
	for _, l := range []*latest{&d.dbListRun, &d.historyRun, &d.infoRun, &d.fileRun, &d.checkRun, &d.scriptRun, &d.defPaths} {
		l.Abandon()
	}
}

// fileFieldWidth computes the backup-file input's content width so the input box
// plus the Browse button fill the dialog's inner width.
func (d *RestoreDialog) fileFieldWidth() int {
	return restoreDialogW - 2 /*border*/ - 2 /*margins*/ - 2 /*brackets*/ - 1 /*gap*/ - d.btnBrowse.Width()
}

// Content widths of the standby-file and point-in-time inputs. The standby file
// runs to the right margin past its 14-column label; the point in time holds
// "YYYY-MM-DD HH:MM:SS" and leaves room for stopAtHint beside it.
const (
	standbyFieldWidth = restoreDialogW - 2 /*border*/ - 2 /*margins*/ - 15 /*label + gap*/ - 2 /*brackets*/
	stopAtFieldWidth  = 19
)

// rebuildFocusable assembles the Tab cycle for the current source mode (the file
// input + Browse button, or the two history dropdowns) and recovery option (the
// standby file only for WITH STANDBY). Focus on the button row stays there: its
// index moves with the cycle's length.
func (d *RestoreDialog) rebuildFocusable() {
	onButtons := d.focusable != nil && d.onButtons()
	if d.rbSource.Selected() == 0 {
		d.focusable = []focusable{d.rbSource, d.fFile, d.btnBrowse, d.fTarget}
	} else {
		d.focusable = []focusable{d.rbSource, d.ddHistDB, d.ddHistSet, d.fTarget}
	}
	d.focusable = append(d.focusable, d.rbRecovery, d.cbReplace, d.cbVerify, d.cbClose)
	if d.planPicked() {
		d.focusable = append(d.focusable, d.cbTail)
	}
	if d.rbRecovery.Selected() == recoverStandby {
		d.focusable = append(d.focusable, d.fStandby)
	}
	d.focusable = append(d.focusable, d.fStopAt)
	if onButtons || d.focusIdx > len(d.focusable) {
		d.focusIdx = len(d.focusable)
	}
}

// setFocus focuses the form's focusable[i], or its button row at
// len(focusable). setFocus(d.focusIdx) re-applies focus after rebuildFocusable
// swapped a widget, leaving it on the button row if it was there; see
// BackupDialog.setFocus.
func (d *RestoreDialog) setFocus(i int) {
	d.focusIdx = dialogs.SetFocusIn(d.focusable, i, i)
}

// onButtons reports whether the form's button row has focus.
func (d *RestoreDialog) onButtons() bool { return d.focusIdx == len(d.focusable) }

// focused is the form's focused field, or nil on its button row.
func (d *RestoreDialog) focused() focusable {
	if d.focusIdx < 0 || d.focusIdx >= len(d.focusable) {
		return nil
	}
	return d.focusable[d.focusIdx]
}

// moveFocus steps the form's ring by dir, past a greyed control
// (dialogs.RingStep). Leaving the button row resets it to Analyze, the button
// Enter presses from a field.
func (d *RestoreDialog) moveFocus(dir int) {
	d.setFocus(dialogs.RingStep(d.focusable, d.focusIdx, dir))
	if !d.onButtons() {
		d.btnFocus = 0
	}
}

// focusTo moves focus to w, if it's in the focusable list.
func (d *RestoreDialog) focusTo(w focusable) {
	if i := dialogs.IndexOfFocusable(d.focusable, w); i >= 0 {
		d.setFocus(i)
	}
}

func (d *RestoreDialog) setStatusMsg(msg string, isErr bool) {
	d.status, d.statusErr, d.statusResting = msg, isErr, false
}

// setRestingStatus puts the status line back to restingStatus.
func (d *RestoreDialog) setRestingStatus() {
	d.setStatusMsg(d.restingStatus(), false)
	d.statusResting = true
}

// syncSourceState reacts to input that changed the Restore From radio, the
// history-database selection or the Recovery Options radio: it swaps the Tab
// cycle, kicks off the lazy history fetches, and keeps an unedited
// target-database field following the picked source database.
func (d *RestoreDialog) syncSourceState() {
	if d.mode != restoreModeForm {
		return
	}
	if src := d.rbSource.Selected(); src != d.prevSource {
		d.prevSource = src
		d.rebuildFocusable()
		d.setFocus(d.focusIdx)
		if src == 1 && !d.histLoaded {
			d.histLoaded = true
			d.loadHistoryDatabases()
		}
	}
	if d.rbSource.Selected() == 1 {
		if dbName := d.ddHistDB.Value(); dbName != d.prevHistDB {
			d.prevHistDB = dbName
			d.loadHistory(dbName)
			d.autoFillTarget(dbName)
		}
	}
	if plan := d.planPicked(); plan != d.prevPlan {
		d.prevPlan = plan
		d.rebuildFocusable()
		d.setFocus(d.focusIdx)
	}
	if rec := d.rbRecovery.Selected(); rec != d.prevRecovery {
		d.prevRecovery = rec
		d.rebuildFocusable()
		d.setFocus(d.focusIdx)
		if rec == recoverStandby {
			d.autoFillStandby()
		}
	}
	d.applyDeviceRules()
}

// autoFillTarget sets the target-database field to name unless the user has
// already typed their own.
func (d *RestoreDialog) autoFillTarget(name string) {
	if strings.TrimSpace(d.fTarget.Value()) == "" || d.fTarget.Value() == d.lastAutoTarget {
		d.lastAutoTarget = name
		d.fTarget.SetValue(name)
	}
}

// autoFillStandby puts SSMS's default undo file, ROLLBACK_UNDO_<target>.BAK in
// the server's default backup folder, into an empty or unedited standby-file
// field. It is the server's folder because RESTORE writes the file there.
func (d *RestoreDialog) autoFillStandby() {
	if d.sc == nil {
		return
	}
	cur := d.fStandby.Value()
	if strings.TrimSpace(cur) != "" && cur != d.lastAutoStandby {
		return
	}
	name := "ROLLBACK_UNDO_" + gosmo.FileNameSafe(strings.TrimSpace(d.fTarget.Value())) + ".BAK"
	d.lastAutoStandby = gosmo.JoinServerPath(d.sc.Server.Info().DefaultBackupPath, name)
	d.fStandby.SetValue(d.lastAutoStandby)
}

// stopAtLayouts are what the point in time may be typed as. Go accepts
// fractional seconds after the seconds field without a layout for them, so
// "…:05.250" parses too; gosmo sends the milliseconds.
var stopAtLayouts = []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04"}

// stopAtHint follows the point-in-time field.
const stopAtHint = "(server time; log set or plan)"

// parseStopAt parses the point-in-time field: nil for an empty one, which
// restores the whole log. The time is the server's local wall clock, as
// gosmo.RestoreOptions.StopAt reads it, so it is parsed with no zone at all.
func parseStopAt(s string) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	for _, layout := range stopAtLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return &t, nil
		}
	}
	return nil, errors.New("expected YYYY-MM-DD HH:MM:SS")
}

// checkRecoveryFields refuses a STANDBY with no undo file and a point in time
// that does not parse, before any read: it reports on the form, whichever view
// Restore was pressed in, and focuses the field to fix.
func (d *RestoreDialog) checkRecoveryFields() bool {
	refuse := func(msg string, f focusable) bool {
		if d.mode != restoreModeForm {
			d.backToForm()
		}
		d.setStatusMsg(msg, true)
		d.focusTo(f)
		return false
	}
	if d.rbRecovery.Selected() == recoverStandby && strings.TrimSpace(d.fStandby.Value()) == "" {
		return refuse("WITH STANDBY needs a standby file.", d.fStandby)
	}
	if _, err := parseStopAt(d.fStopAt.Value()); err != nil {
		return refuse("Point in time: "+err.Error()+".", d.fStopAt)
	}
	return true
}

// restoreURLHint is the resting status line for a blob source: the RESTORE half
// of backupURLHint, and the same credential.
const restoreURLHint = "From URL: the container needs a credential named for it."

// restingStatus is the status line when nothing has gone wrong.
func (d *RestoreDialog) restingStatus() string {
	if d.planPicked() {
		return d.planSummary()
	}
	if t, ok := d.selectedSetType(); ok {
		if hint := restoreSequenceHint(t); hint != "" {
			return hint
		}
	}
	if gosmo.IsBackupURL(d.deviceForRestore()) {
		return restoreURLHint
	}
	return "Ready"
}

// selectedSetType is the type of the backup set a restore would read, when the
// dialog knows it: the analyzed header's for the devices the inspect view read
// (fileNumberFor's rule for which set that is), else the picked history entry's.
// ok is false for a typed path not yet analyzed.
func (d *RestoreDialog) selectedSetType() (gosmo.BackupSetType, bool) {
	src := d.sourceForRestore()
	if len(src.devices) == 0 {
		return "", false
	}
	if h := d.selectedHeader(); h != nil && slices.Equal(d.inspectDevs, src.devices) {
		return h.SetType, true
	}
	if d.rbSource.Selected() == 1 {
		if b := d.historyPick(); b != nil {
			return b.SetType, true
		}
	}
	return "", false
}

// restoreSequenceHint says, for a log or differential set, that it restores only
// onto a database an earlier restore left RESTORING, whichever Recovery option is
// picked. Onto an online database (or none) the server refuses it with a message
// about files not ready to roll forward, which never says why. "" for a set that
// starts a restore sequence.
func restoreSequenceHint(t gosmo.BackupSetType) string {
	if t != gosmo.BackupSetLog && !t.IsDifferential() {
		return ""
	}
	return backupSetTypeName(t) + " backup: the target must be RESTORING, left so by an earlier restore WITH NORECOVERY."
}

// applyDeviceRules switches off what the source device cannot offer, the RESTORE
// counterpart of BackupDialog.applyDeviceRules (see its comment for why gosmo
// already emits FROM URL without help from here).
//
// Only Browse is gated: it walks the *server's filesystem*, which a blob container
// is not, and an Azure engine has no filesystem to browse for backups. The
// recovery, replace and relocation options are left alone deliberately: none was
// driven against a Managed Instance in the audit, and withholding one that works
// is the worse error. See docs/decisions.md § Azure SQL Managed Instance.
func (d *RestoreDialog) applyDeviceRules() {
	d.btnBrowse.SetEnabled(!serverIsAzure(d.sc) && !gosmo.IsBackupURL(d.deviceForRestore()))
	if !d.statusErr && (d.status == "" || d.status == "Ready" || d.statusResting) {
		d.setRestingStatus()
	}
}

// browseFile opens the shared file dialog to pick the backup file. Like Backup's
// Browse it browses the server's filesystem: RESTORE reads the device on the SQL
// Server host.
func (d *RestoreDialog) browseFile() {
	fs, ok := newServerFS(d.sc)
	if !ok {
		d.setStatusMsg("Not connected — cannot browse the server's filesystem.", true)
		return
	}
	start := strings.TrimSpace(d.fFile.Value())
	if start == "" {
		start = gosmo.JoinServerPath(d.sc.Server.Info().DefaultBackupPath, "")
	}
	d.app.fileDialog().ShowOpenOn(fs, "Select Backup File", start, func(path string) {
		d.fFile.SetValue(path)
		d.applyDeviceRules()
	})
}

func (d *RestoreDialog) progressButtons() []string {
	if d.task != nil && d.task.Done {
		return []string{"Close"}
	}
	return []string{"Hide", "Cancel"}
}

func (d *RestoreDialog) doFormButton() {
	switch d.btnFocus {
	case 0:
		d.analyze()
	case 1:
		d.showFileLocations()
	case 2:
		d.script()
	case 3:
		d.startRestore()
	case 4:
		d.Hide()
	}
}

func (d *RestoreDialog) doInspectButton() {
	switch d.btnFocus {
	case 0:
		d.showFileLocations()
	case 1:
		d.startRestore()
	case 2:
		d.backToForm()
	}
}

func (d *RestoreDialog) doFilesButton() {
	switch d.btnFocus {
	case 0:
		d.startRestore()
	case 1:
		d.backToForm()
	}
}

// backToForm returns from the inspect or files view to the option form.
func (d *RestoreDialog) backToForm() {
	d.mode = restoreModeForm
	d.btnFocus = 0
	d.SetTitle("Restore Database")
	// Into the field the form was left from, even if the view being left had focus on
	// its buttons. A form left from its own button row comes back on its first
	// field: the view was opened from there.
	if d.onButtons() {
		d.focusIdx = dialogs.RingStep(d.focusable, d.focusIdx, +1)
	}
	d.setFocus(d.focusIdx)
	// The inspect view's ←/→ may have picked a set of another type.
	d.applyDeviceRules()
}

func (d *RestoreDialog) doProgressButton() {
	runProgressButton(d.task, d.btnFocus, d.Hide)
}

// FocusClipboardTargetAt implements core.ClipboardFocuser: a right-click on a
// path field of the form, or on a folder field of the Files view, focuses it.
// The progress and Inspect views have no field.
func (d *RestoreDialog) FocusClipboardTargetAt(x, y int) bool {
	switch d.mode {
	case restoreModeForm:
		if i := dialogs.ClipboardFieldAt(d.focusable, x, y); i >= 0 {
			d.setFocus(i)
			return true
		}
	case restoreModeFiles:
		if i := dialogs.ClipboardFieldAt(d.filesFocusable(), x, y); i >= 0 {
			d.setFilesFocus(i)
			return true
		}
	}
	return false
}

// FocusedClipboardTarget implements core.ClipboardHost: the backup-file or
// target-database field while the option form is showing and has it focused. The
// inspect, files and progress views drive their own focus, so each answers nil.
func (d *RestoreDialog) FocusedClipboardTarget() core.ClipboardTarget {
	switch d.mode {
	case restoreModeForm:
		return dialogs.FocusedClipboardTarget(d.focusable, d.focusIdx)
	case restoreModeFiles:
		// The Files view's folder fields: without this arm Ctrl+C/V there did nothing.
		return dialogs.FocusedClipboardTarget(d.filesFocusable(), d.filesFocus)
	}
	return nil
}
