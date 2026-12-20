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
	"github.com/radix29/tuikit/propsheet"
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

func restoreSourceLabel(history bool) string {
	if history {
		return "Backup History"
	}
	return "Backup File"
}

func restoreRecoveryLabel(recovery gosmo.RestoreRecovery) string {
	return "WITH " + string(recovery)
}

func restoreRelocationLabel(mode gosmo.RelocationMode) string {
	switch mode {
	case gosmo.RelocateNone:
		return "Keep the locations recorded in the backup"
	case gosmo.RelocateToFolders:
		return "Relocate all files to the folders below"
	default:
		return "Relocate to the default folders when renaming the database"
	}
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
	*propsheet.FormDialog
	app *App
	sc  *db.ServerConn

	mode int

	rbSource        *widgets.RadioBox
	sourceChoice    *widgets.RadioBoxBinding[bool]
	fFile           *widgets.InputField
	btnBrowse       *widgets.Button
	ddHistDB        *widgets.DropDown
	ddHistSet       *widgets.DropDown
	historyDBChoice *widgets.DropDownBinding[string]
	historyChoice   *widgets.DropDownBinding[*gosmo.BackupInfo]
	fTarget         *widgets.InputField
	rbRecovery      *widgets.RadioBox
	recoveryChoice  *widgets.RadioBoxBinding[gosmo.RestoreRecovery]
	cbReplace       *widgets.CheckBox
	cbVerify        *widgets.CheckBox
	cbClose         *widgets.CheckBox
	// cbTail backs up the tail of the log before a plan's restore, in the form
	// only while the plan entry is picked (planPicked).
	cbTail *widgets.CheckBox
	// fStandby is WITH STANDBY's undo file, in the form only while that option is
	// picked; fStopAt is the optional point in time (STOPAT) for a log set.
	fStandby *widgets.InputField
	fStopAt  *widgets.InputField

	// Files view (restoreModeFiles): where the restored database's files land, and
	// the folders the custom-location option puts them in.
	rbReloc          *widgets.RadioBox
	relocationChoice *widgets.RadioBoxBinding[gosmo.RelocationMode]
	fDataDir         *widgets.InputField
	fLogDir          *widgets.InputField
	btnDefLoc        *widgets.Button
	// filesFocus is the Files view's focusIdx, over filesFocusable.
	filesFocus int

	formFile     propsheet.Row
	formHistory  []propsheet.Row
	formTarget   propsheet.Row
	formRecovery [2]propsheet.Row
	formStandby  propsheet.Row
	formStopAt   propsheet.Row

	status    string
	statusErr bool
	// statusResting marks status as restingStatus's, which applyDeviceRules may
	// replace as the form changes; any other message stays until the next one.
	statusResting bool

	// Source-change detection (syncSourceState): prevSource tracks the Restore From
	// radio, prevHistDB the history-database dropdown.
	prevSource   bool
	prevHistDB   string
	prevRecovery gosmo.RestoreRecovery
	prevPlan     bool

	// lastAutoTarget mirrors BackupDialog.lastAutoDest: the target name the dialog
	// filled in itself, so it only overwrites an unedited field.
	lastAutoTarget string
	// lastAutoStandby is the same for the standby file: the default autoFillStandby
	// last put there, followed while unedited.
	lastAutoStandby string

	// histLoaded records that the history-database list fetch has been kicked off for
	// this show(). historyChoice holds the offered records; a present nil is a plan.
	histLoaded bool
	// allHistory is the selected database's uncapped restorable plan history.
	allHistory []*gosmo.BackupInfo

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
	d := &RestoreDialog{
		app: app,
		FormDialog: propsheet.NewFormDialog("Restore Database", restoreDialogW, restoreDialogH,
			propsheet.NewForm(), nil),
	}
	d.FooterRows = 2
	d.OnCancel = d.Hide
	d.FieldGesture = &d.drag
	d.setModeButtons()
	return d
}

// show resets the dialog to a fresh form for sc/dbName and displays it.
func (d *RestoreDialog) show(sc *db.ServerConn, dbName string) {
	d.sc = sc
	d.mode = restoreModeForm
	d.setModeButtons()
	d.task = nil
	d.headers, d.files, d.inspectDevs = nil, nil, nil
	d.headerIdx = 0
	d.allHistory = nil
	d.histLoaded = false
	d.abandonLoads()
	d.SetTitle("Restore Database")
	// Literal, not restingStatus(): the widgets it reads through deviceForRestore are
	// built below and are nil on the first showing. applyDeviceRules refreshes it once
	// they exist.
	d.setStatusMsg("Ready", false)

	d.rbSource = widgets.NewRadioBox("Restore From:", nil)
	d.sourceChoice = widgets.BindRadioBox(d.rbSource, []bool{false, true}, restoreSourceLabel)
	d.btnBrowse = widgets.NewButton("Browse", d.browseFile)
	d.fFile = widgets.NewInputField("", restoreDialogW, false)
	var histItems []string
	if dbName != "" {
		histItems = []string{dbName}
	}
	d.ddHistDB = widgets.NewDropDown("Database:   ", nil, 40)
	d.historyDBChoice = widgets.BindDropDown(d.ddHistDB, histItems, nil)
	d.ddHistSet = widgets.NewDropDown("Backup Set: ", nil, histSetWidth)
	d.historyChoice = widgets.BindDropDown(d.ddHistSet, nil, restoreHistoryLabel)
	// As wide as the Backup File row above it: its field, the gap and Browse.
	d.fTarget = widgets.NewInputField("", restoreDialogW, false)
	d.rbRecovery = widgets.NewRadioBox("Recovery Options:", nil)
	d.recoveryChoice = widgets.BindRadioBox(d.rbRecovery,
		[]gosmo.RestoreRecovery{gosmo.RestoreWithRecovery, gosmo.RestoreWithNoRecovery, gosmo.RestoreWithStandBy}, restoreRecoveryLabel)
	d.cbReplace = widgets.NewCheckBox("Replace existing database (WITH REPLACE)")
	d.cbVerify = widgets.NewCheckBox("Verify backup before restore")
	d.cbVerify.SetChecked(true)
	d.cbClose = widgets.NewCheckBox("Close existing connections")
	d.cbClose.SetChecked(true)
	d.cbTail = widgets.NewCheckBox("Tail-log backup first")
	d.fStandby = widgets.NewInputField("Standby file: ", standbyFieldWidth, false)
	d.fStopAt = widgets.NewInputField("Point in time:", stopAtFieldWidth, false)
	d.prevRecovery = gosmo.RestoreWithRecovery
	d.prevPlan = false
	d.lastAutoStandby = ""

	d.rbReloc = widgets.NewRadioBox("File Locations:", nil)
	d.relocationChoice = widgets.BindRadioBox(d.rbReloc,
		[]gosmo.RelocationMode{gosmo.RelocateIfRenamed, gosmo.RelocateNone, gosmo.RelocateToFolders}, restoreRelocationLabel)
	d.btnDefLoc = widgets.NewButton("Default Location", d.fillDefaultLocation)
	d.fDataDir = widgets.NewInputField("Data folder:", d.dirFieldWidth(), false)
	d.fLogDir = widgets.NewInputField("Log folder: ", d.dirFieldWidth(), false)
	d.filesFocus = 0
	// Pre-filled so the Relocate option is usable the moment it's picked; Default
	// Location puts these same values back after an edit.
	d.defDirs = nil
	d.fillDefaultLocation()
	d.loadDefaultPaths()

	d.prevSource = false
	d.prevHistDB = d.ddHistDB.Value()
	d.lastAutoTarget = dbName
	d.fTarget.SetValue(dbName)

	d.applyDeviceRules()

	d.buildForm()
	d.FormDialog.Show()
	// A latch must not survive into the next showing: a dialog dismissed mid-drag
	// would reopen still routing every click to that field.
	d.drag.Clear()
}

// Hide closes the dialog and abandons every load still out, so none keeps holding
// a connection for a dialog no one is looking at. A running restore is a Task, not
// a load, and carries on.
func (d *RestoreDialog) Hide() {
	d.abandonLoads()
	d.FormDialog.Hide()
}

func (d *RestoreDialog) abandonLoads() {
	for _, l := range []*latest{&d.dbListRun, &d.historyRun, &d.infoRun, &d.fileRun, &d.checkRun, &d.scriptRun, &d.defPaths} {
		l.Abandon()
	}
}

// Content widths of the standby-file and point-in-time inputs. The standby file
// runs to the right margin past its 14-column label; the point in time holds
// "YYYY-MM-DD HH:MM:SS" and leaves room for stopAtHint beside it.
const (
	standbyFieldWidth = restoreDialogW - 2 /*border*/ - 2 /*margins*/ - 15 /*label + gap*/ - 2 /*brackets*/
	stopAtFieldWidth  = 19
)

func (d *RestoreDialog) buildForm() {
	d.formFile = propsheet.Columns(
		propsheet.FormColumn{MinWidth: 20, Rows: []propsheet.Row{propsheet.NewFieldRow(d.fFile)}},
		propsheet.FormColumn{Width: d.btnBrowse.Width(), Rows: []propsheet.Row{propsheet.NewFieldRow(d.btnBrowse)}},
	)
	d.formHistory = []propsheet.Row{propsheet.NewFieldRow(d.ddHistDB), propsheet.NewFieldRow(d.ddHistSet)}
	d.formTarget = propsheet.NewFieldRow(d.fTarget)
	for plan := range d.formRecovery {
		checks := []propsheet.Row{
			propsheet.Note(""), propsheet.NewFieldRow(d.cbReplace),
			propsheet.NewFieldRow(d.cbVerify), propsheet.NewFieldRow(d.cbClose),
		}
		if plan == 1 {
			checks = append(checks, propsheet.NewFieldRow(d.cbTail))
		}
		d.formRecovery[plan] = propsheet.Columns(
			propsheet.FormColumn{Width: 21, Rows: []propsheet.Row{propsheet.NewFieldRow(d.rbRecovery)}},
			propsheet.FormColumn{MinWidth: 30, Rows: checks},
		)
	}
	d.formStandby = propsheet.NewFieldRow(d.fStandby)
	d.formStopAt = propsheet.Columns(
		propsheet.FormColumn{Width: d.fStopAt.Bounds().W, Rows: []propsheet.Row{propsheet.NewFieldRow(d.fStopAt)}},
		propsheet.FormColumn{MinWidth: 12, Rows: []propsheet.Row{propsheet.Note(stopAtHint)}},
	)
	d.setFormRows()
}

func (d *RestoreDialog) setFormRows() {
	rows := []propsheet.Row{propsheet.NewFieldRow(d.rbSource), propsheet.Note("")}
	if !d.fromHistory() {
		rows = append(rows, propsheet.Note("Backup File:"), d.formFile)
	} else {
		rows = append(rows, d.formHistory...)
	}
	rows = append(rows, propsheet.Note(""), propsheet.Note("Target Database:"), d.formTarget, propsheet.Note(""))
	plan := 0
	if d.planPicked() {
		plan = 1
	}
	rows = append(rows, d.formRecovery[plan])
	if plan == 0 {
		rows = append(rows, propsheet.Note(""))
	}
	if d.selectedRecovery() == gosmo.RestoreWithStandBy {
		rows = append(rows, d.formStandby)
	} else {
		rows = append(rows, propsheet.Note(""))
	}
	d.Form.SetRows(append(rows, d.formStopAt)...)
}

func (d *RestoreDialog) fromHistory() bool {
	history, _ := d.sourceChoice.Selected()
	return history
}

func (d *RestoreDialog) selectedRecovery() gosmo.RestoreRecovery {
	if recovery, ok := d.recoveryChoice.Selected(); ok {
		return recovery
	}
	return gosmo.RestoreWithRecovery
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
	if src := d.fromHistory(); src != d.prevSource {
		d.prevSource = src
		d.setFormRows()
		if src && !d.histLoaded {
			d.histLoaded = true
			d.loadHistoryDatabases()
		}
	}
	if d.fromHistory() {
		if dbName := d.ddHistDB.Value(); dbName != d.prevHistDB {
			d.prevHistDB = dbName
			d.loadHistory(dbName)
			d.autoFillTarget(dbName)
		}
	}
	if plan := d.planPicked(); plan != d.prevPlan {
		d.prevPlan = plan
		d.setFormRows()
	}
	if rec := d.selectedRecovery(); rec != d.prevRecovery {
		d.prevRecovery = rec
		d.setFormRows()
		if rec == gosmo.RestoreWithStandBy {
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
	refuse := func(msg string, f propsheet.Field) bool {
		if d.mode != restoreModeForm {
			d.backToForm()
		}
		d.setStatusMsg(msg, true)
		d.FocusField(f)
		return false
	}
	if d.selectedRecovery() == gosmo.RestoreWithStandBy && strings.TrimSpace(d.fStandby.Value()) == "" {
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
	if d.fromHistory() {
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

// backToForm returns from the inspect or files view to the option form.
func (d *RestoreDialog) backToForm() {
	d.mode = restoreModeForm
	d.setModeButtons()
	d.SetTitle("Restore Database")
	// Into the field the form was left from, even if the view being left had focus on
	// its buttons. A form left from its own button row comes back on its first
	// field: the view was opened from there.
	if d.ButtonsFocused() {
		d.FocusForm(+1)
	} else {
		d.FocusField(d.Form.FocusedField())
	}
	// The inspect view's ←/→ may have picked a set of another type.
	d.applyDeviceRules()
}

// FocusClipboardTargetAt implements core.ClipboardFocuser: a right-click on a
// path field of the form, or on a folder field of the Files view, focuses it.
// The progress and Inspect views have no field.
func (d *RestoreDialog) FocusClipboardTargetAt(x, y int) bool {
	switch d.mode {
	case restoreModeForm:
		return d.FormDialog.FocusClipboardTargetAt(x, y)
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
		return d.FormDialog.FocusedClipboardTarget()
	case restoreModeFiles:
		// The Files view's folder fields: without this arm Ctrl+C/V there did nothing.
		return dialogs.FocusedClipboardTarget(d.filesFocusable(), d.filesFocus)
	}
	return nil
}
