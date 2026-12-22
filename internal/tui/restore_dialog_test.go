package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/vt"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/tuikittest"
	"github.com/radix29/tuikit/widgets"
)

func TestRestoreNativeRecoveryRemainsVisibleOnShortScreen(t *testing.T) {
	a := newTestApp()
	s := tuikittest.NewScreen(100, 20)
	d := withScreen(NewRestoreDialog(a), s)
	d.show(nil, "AppDB")
	d.FocusField(d.rbRecovery)
	d.HandleKey(key(tcell.KeyDown))
	d.HandleKey(tuikittest.Rune(' ')) // the arrow moves the cursor; Space chooses
	d.Draw(s)
	if _, _, ok := s.Find("(o) WITH NORECOVERY"); !ok || d.selectedRecovery() != gosmo.RestoreWithNoRecovery {
		t.Fatal("the native form did not reveal the selected recovery option")
	}
}

func TestRestoreNativeFormRetainsConditionalChildrenAndFocus(t *testing.T) {
	a := newTestApp()
	s := tuikittest.NewScreen(100, 40)
	d := withScreen(NewRestoreDialog(a), s)
	d.show(nil, "AppDB")
	d.histLoaded = true
	d.fFile.SetValue("retained-native-backup")
	d.Draw(s)
	file, target := d.fFile, d.fTarget
	wide := file.Width()
	d.FocusField(target)
	d.rbSource.SetSelected(1)
	d.syncSourceState()
	d.Draw(s)
	if d.Form.FocusedField() != target || !target.Focused() ||
		d.Form.FocusField(file) {
		t.Fatal("history mode lost the retained target or exposed its hidden file input")
	}
	if _, _, ok := s.Find("Backup Set:"); !ok {
		t.Fatal("the actual history controls were not rendered")
	}
	d.mode = restoreModeInspect
	d.setModeButtons()
	if target.Focused() || d.FocusedClipboardTarget() != nil {
		t.Fatal("the hidden form retained an active input or clipboard target")
	}
	d.backToForm()
	if !target.Focused() || d.ButtonGroup().Focused() || d.Form.FocusedField() != target {
		t.Fatal("returning from inspection did not restore one actual focus owner")
	}
	s.SetSize(35, 18)
	d.Relayout()
	d.FocusField(d.rbSource)
	d.rbSource.SetSelected(0)
	d.syncSourceState()
	d.Draw(s)
	d.rbSource.SetSelected(1)
	d.syncSourceState()
	d.Draw(s)
	d.rbSource.SetSelected(0)
	d.syncSourceState()
	d.Draw(s)
	s.SetSize(100, 40)
	d.Relayout()
	d.Draw(s)
	if d.fFile != file || file.Value() != "retained-native-backup" || file.Width() != wide {
		t.Fatal("source changes during narrow layout lost the actual field or its preferred width")
	}
}

// hdr builds a backup header at a given device position.
func hdr(pos int, db string) *gosmo.BackupHeader {
	return &gosmo.BackupHeader{Position: pos, DatabaseName: db}
}

func TestRestoreInspectReverseTabPreservesHeaderNavigation(t *testing.T) {
	for _, advanced := range []bool{false, true} {
		t.Run(fmt.Sprintf("advanced=%v", advanced), func(t *testing.T) {
			d := NewRestoreDialog(nil)
			d.headers = []*gosmo.BackupHeader{hdr(1, "AppDB"), hdr(2, "AppDB")}
			d.mode = restoreModeInspect
			d.setModeButtons()
			d.ModalDialog.Show()
			d.ButtonGroup().SetFocusedID("restore")
			ev := tcell.NewEventKey(tcell.KeyTab, "", tcell.ModShift)
			if advanced {
				ev = tcell.NewEventKeyEx(tcell.KeyTab, "", tcell.ModShift, true, 0, 1)
			}
			d.HandleKey(ev)
			if d.ButtonGroup().FocusedID() != "files" {
				t.Fatalf("reverse Tab selected button %s, want files", d.ButtonGroup().FocusedID())
			}
			d.HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", 0))
			if d.headerIdx != 0 || d.ButtonGroup().FocusedID() != "files" {
				t.Fatal("Left at the first header moved button focus or escaped the boundary")
			}
			d.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", 0))
			if d.headerIdx != 1 || d.ButtonGroup().FocusedID() != "files" {
				t.Fatal("Right must select the next backup header, not the next button")
			}
		})
	}
}

// TestRestoreFileNumberSingleSet pins that a device holding one backup set
// emits no WITH FILE clause — SQL Server's own default is the first set, so
// the clause would be noise on the overwhelmingly common case.
func TestRestoreFileNumberSingleSet(t *testing.T) {
	d := &RestoreDialog{headers: []*gosmo.BackupHeader{hdr(1, "AppDB")}}
	if got := d.restoreFileNumber(); got != 0 {
		t.Errorf("restoreFileNumber() = %d, want 0 for a single-set device", got)
	}
}

// TestRestoreFileNumberFollowsSelection is the regression test for the
// shipped behaviour: the dialog always restored backup set 1 no matter which
// set the inspect view was showing, because RestoreOptions had no FILE = n
// and buildRestoreOptions read headers[0] unconditionally. A .bak written
// with NOINIT (full at 1, differential at 2) could not restore the
// differential at all.
func TestRestoreFileNumberFollowsSelection(t *testing.T) {
	d := &RestoreDialog{headers: []*gosmo.BackupHeader{
		hdr(1, "AppDB"), hdr(2, "AppDB"), hdr(3, "AppDB"),
	}}
	// Set 1 sends no clause, which SQL Server reads as set 1.
	for i, want := range []int{0, 2, 3} {
		d.headerIdx = i
		if got := d.restoreFileNumber(); got != want {
			t.Errorf("headerIdx %d: restoreFileNumber() = %d, want %d", d.headerIdx, got, want)
		}
	}
}

// TestRestoreFileNumberUsesPositionNotIndex pins that the number sent to SQL
// Server is the set's own Position, not its slice index. The two only
// coincide when the device's sets are contiguous from 1.
func TestRestoreFileNumberUsesPositionNotIndex(t *testing.T) {
	d := &RestoreDialog{headers: []*gosmo.BackupHeader{hdr(4, "AppDB"), hdr(7, "AppDB")}}
	d.headerIdx = 1
	if got := d.restoreFileNumber(); got != 7 {
		t.Errorf("restoreFileNumber() = %d, want 7 (the header's Position, not index+1)", got)
	}
}

// TestSelectHeaderClamps pins that arrowing past either end stays put rather
// than wrapping — holding an arrow must not cycle past the intended set.
func TestSelectHeaderClamps(t *testing.T) {
	d := &RestoreDialog{headers: []*gosmo.BackupHeader{hdr(1, "A"), hdr(2, "A")}}
	d.selectHeader(-5)
	if d.headerIdx != 0 {
		t.Errorf("selectHeader(-5) = %d, want 0", d.headerIdx)
	}
	d.selectHeader(99)
	if d.headerIdx != 1 {
		t.Errorf("selectHeader(99) = %d, want 1", d.headerIdx)
	}
}

// TestSelectedHeaderSurvivesAStaleIndex pins the guard: headerIdx is UI
// state and headers is replaced by every Analyze, so a stale index must fall
// back rather than panic.
func TestSelectedHeaderSurvivesAStaleIndex(t *testing.T) {
	d := &RestoreDialog{headers: []*gosmo.BackupHeader{hdr(1, "AppDB")}, headerIdx: 9}
	if got := d.selectedHeader(); got == nil || got.DatabaseName != "AppDB" {
		t.Errorf("selectedHeader() = %v, want the first header", got)
	}
}

// TestSelectedHeaderOnNoHeaders pins the nil return. The stale-index guard
// above used to fall back to headers[0], which panics when there is no
// headers[0] — on the UI goroutine, where safego's recovery cannot catch it.
func TestSelectedHeaderOnNoHeaders(t *testing.T) {
	d := &RestoreDialog{}
	if got := d.selectedHeader(); got != nil {
		t.Errorf("selectedHeader() on no headers = %v, want nil", got)
	}
	d.selectHeader(3) // must not leave an index selectedHeader would index with
	if got := d.selectedHeader(); got != nil {
		t.Errorf("selectedHeader() after selectHeader = %v, want nil", got)
	}
	if got := d.restoreFileNumber(); got != 0 {
		t.Errorf("restoreFileNumber() on no headers = %d, want 0", got)
	}
}

// bfile builds a backup file-list entry.
func bfile(logical, physical string, typ gosmo.BackupFileType) *gosmo.BackupFile {
	return &gosmo.BackupFile{LogicalName: logical, PhysicalName: physical, Type: typ}
}

// The set of files every relocation case below is built from: a data and a
// log file recorded under the source database's own Windows paths.
func backupSetFiles() []*gosmo.BackupFile {
	return []*gosmo.BackupFile{
		bfile("AppDB", `D:\SQL\DATA\AppDB.mdf`, "D"),
		bfile("AppDB_log", `E:\SQL\LOG\AppDB_log.ldf`, "L"),
	}
}

// The relocation rules themselves — which mode moves what, the minted names,
// the folder fallback, the collation — are gosmo's (RestoreRelocation) and
// pinned in its restore_plan_test.go.

// analyze opens the inspect view on headers[0] and reads that set's file
// list; selectHeader's reload reads the selected set's. On a device whose
// first set is the selected one they must produce the same number, or
// arrowing off set 1 and back onto it would swap the Files Included panel
// for a different set's files.
func TestAnalyzeAndSelectionAgreeOnTheFirstSet(t *testing.T) {
	headers := []*gosmo.BackupHeader{hdr(1, "AppDB"), hdr(2, "AppDB")}
	d := &RestoreDialog{headers: headers, headerIdx: 0}
	if opened, selected := headers[headerAt(headers, 0)].SetNumber(), d.restoreFileNumber(); opened != selected {
		t.Errorf("analyze reads set %d but the selection reports %d", opened, selected)
	}
}

// filesDialog builds just enough of a RestoreDialog for the Files view's
// focus ring — its four widgets, with the folder fields enabled to match
// the custom-folder choice.
func filesDialog() *RestoreDialog {
	d := NewRestoreDialog(nil)
	d.mode = restoreModeFiles
	d.setModeButtons()
	d.rbReloc = widgets.NewRadioBox("File Locations:", nil)
	d.relocationChoice = widgets.BindRadioBox(d.rbReloc,
		[]gosmo.RelocationMode{gosmo.RelocateIfRenamed, gosmo.RelocateNone, gosmo.RelocateToFolders}, restoreRelocationLabel)
	d.fDataDir = widgets.NewInputField("Data folder:", 40, false)
	d.fLogDir = widgets.NewInputField("Log folder: ", 40, false)
	d.btnDefLoc = widgets.NewButton("Default Location", func() {})
	d.relocationChoice.Select(gosmo.RelocateToFolders)
	d.syncRelocState()
	return d
}

// TestFilesFocusLeavesAControlGreyedUnderIt pins that leaving custom folders
// while focus sits on Default Location lands back on the radio: the folder
// fields and the button grey out the moment the mode changes, and focus left
// on one would sit on a control that refuses every key.
func TestFilesFocusLeavesAControlGreyedUnderIt(t *testing.T) {
	d := filesDialog()
	d.setFilesFocus(3)
	if got := d.filesFocus; got != 3 {
		t.Fatalf("setFilesFocus(3) = %d, want 3", got)
	}

	d.relocationChoice.Select(gosmo.RelocateNone)
	d.syncRelocState()

	if d.filesFocus != 0 || !d.rbReloc.Focused() {
		t.Errorf("filesFocus = %d, want the radio (0)", d.filesFocus)
	}
}

// Outside custom-folder mode Tab passes over the greyed folder fields and Default
// Location (dialogs.RingStep): the radio and the button row are the only stops.
func TestFilesTabSkipsTheGreyedFolderControls(t *testing.T) {
	d := filesDialog()
	d.relocationChoice.Select(gosmo.RelocateIfRenamed)
	d.syncRelocState()
	d.setFilesFocus(0)
	tab := tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone)
	d.handleFilesKey(tab)
	if !d.onFilesButtons() {
		t.Fatalf("Tab from the radio: filesFocus = %d, want the button row (%d)", d.filesFocus, len(d.filesFocusable()))
	}
	d.handleFilesKey(tab)
	if d.filesFocus != 0 {
		t.Fatalf("Tab off the button row: filesFocus = %d, want the radio (0)", d.filesFocus)
	}
}

// restoreForm builds only the widgets the accessors below read, the way
// show() constructs them — no App, no screen, no server. defaultDirs already
// answers "", "" for a nil connection, which is what makes the whole preview
// path reachable without one.
func restoreForm() *RestoreDialog {
	d := NewRestoreDialog(nil)
	d.rbSource = widgets.NewRadioBox("Restore From:", nil)
	d.sourceChoice = widgets.BindRadioBox(d.rbSource, []bool{false, true}, restoreSourceLabel)
	d.fFile = widgets.NewInputField("", 40, false)
	d.btnBrowse = widgets.NewButton("Browse", nil)
	d.ddHistSet = widgets.NewDropDown("Backup Set: ", nil, 48)
	d.historyChoice = widgets.BindDropDown(d.ddHistSet, nil, restoreHistoryLabel)
	d.fTarget = widgets.NewInputField("", 40, false)
	d.rbReloc = widgets.NewRadioBox("File Locations:", nil)
	d.relocationChoice = widgets.BindRadioBox(d.rbReloc,
		[]gosmo.RelocationMode{gosmo.RelocateIfRenamed, gosmo.RelocateNone, gosmo.RelocateToFolders}, restoreRelocationLabel)
	d.fDataDir = widgets.NewInputField("Data folder:", 30, false)
	d.fLogDir = widgets.NewInputField("Log folder: ", 30, false)
	return d
}

// The device is read from whichever source the radio selects, and the two
// sources are unrelated: a path the user typed, or the device recorded on
// the picked history entry. Reading the wrong one restores from a file the
// user is not looking at.
func TestDeviceForRestoreFollowsTheSourceRadio(t *testing.T) {
	d := restoreForm()
	d.fFile.SetValue(`  C:\backups\AppDB.bak  `)
	history := []*gosmo.BackupInfo{
		{DeviceName: `E:\hist\one.bak`},
		{DeviceName: `E:\hist\two.bak`},
	}

	d.rbSource.SetSelected(0)
	if got := d.deviceForRestore(); got != `C:\backups\AppDB.bak` {
		t.Errorf("file source gave %q, want the trimmed typed path", got)
	}

	// The dropdown has to carry items for a selection to stick — it is
	// populated from the same history slice in loadHistory.
	d.historyChoice.SetValues(history)
	d.rbSource.SetSelected(1)
	d.ddHistSet.SetSelected(1)
	if got := d.deviceForRestore(); got != `E:\hist\two.bak` {
		t.Errorf("history source gave %q, want the second entry's device", got)
	}

	// An empty history with the radio on it must yield nothing rather than
	// index into it — the callers gate on "" to refuse the restore.
	d.historyChoice.SetValues(nil)
	if got := d.deviceForRestore(); got != "" {
		t.Errorf("empty history gave %q, want empty", got)
	}
}

// A Managed Instance's automated backups carry no device, and on t-qmi-01 they
// were the whole history. Listed, each is a Backup Set that restores from
// nothing — and, filtered after the cap instead of before, ten of them would
// hide the user's own URL backup behind them.
func TestRestorableHistoryDropsDevicelessEntries(t *testing.T) {
	var hist []*gosmo.BackupInfo
	for range maxHistorySets + 2 {
		hist = append(hist, &gosmo.BackupInfo{DeviceName: ""})
	}
	own := &gosmo.BackupInfo{DeviceName: "https://acct.blob.core.windows.net/c/GoTest01.bak"}
	disk := &gosmo.BackupInfo{DeviceName: `E:\hist\one.bak`}
	hist = append(hist, own, &gosmo.BackupInfo{DeviceName: "  "}, disk)

	kept, dropped := restorableHistory(hist)
	if dropped != maxHistorySets+3 {
		t.Errorf("dropped %d, want %d (the empty and the blank device)", dropped, maxHistorySets+3)
	}
	if len(kept) != 2 || kept[0] != own || kept[1] != disk {
		t.Errorf("kept %v, want the URL and the disk entry, in order", kept)
	}
	// Filtering in place would shift the survivors down and nil the tail.
	if hist[len(hist)-1] != disk || hist[0].DeviceName != "" {
		t.Error("restorableHistory modified its input; gosmo's slice is not the dialog's to edit")
	}

	if kept, dropped := restorableHistory(nil); len(kept) != 0 || dropped != 0 {
		t.Errorf("nil history gave %v, %d", kept, dropped)
	}
}

// relocation snapshots the Files view for a background goroutine, which must
// not read widgets. A field left unread here means the restore silently
// ignores a folder the user typed.
func TestRelocationSnapshotsTheFilesView(t *testing.T) {
	d := restoreForm()
	d.relocationChoice.Select(gosmo.RelocateToFolders)
	d.fDataDir.SetValue(`  F:\NewData  `)
	d.fLogDir.SetValue(`  G:\NewLog  `)

	want := gosmo.RestoreRelocation{Mode: gosmo.RelocateToFolders, DataDir: `F:\NewData`, LogDir: `G:\NewLog`}
	if got := d.relocation(); got != want {
		t.Errorf("relocation() = %+v, want %+v (both folders trimmed)", got, want)
	}
}

// plannedPaths is the Files view's preview, and its whole claim is that it
// cannot drift from what the restore does — both go through the snapshot's
// gosmo.RestoreRelocation.Moves.
// The test states that as an equality rather than by restating the expected
// paths, so a change to the relocation rules updates both sides at once and
// only a genuine divergence fails.
func TestPlannedPathsAgreeWithTheRelocationTheRestoreWillUse(t *testing.T) {
	for _, mode := range []gosmo.RelocationMode{gosmo.RelocateIfRenamed, gosmo.RelocateNone, gosmo.RelocateToFolders} {
		d := restoreForm()
		d.files = backupSetFiles()
		d.headers = []*gosmo.BackupHeader{hdr(1, "AppDB")}
		d.fTarget.SetValue("  AppDB_Copy  ")
		d.relocationChoice.Select(mode)
		d.fDataDir.SetValue(`F:\NewData`)
		d.fLogDir.SetValue(`G:\NewLog`)

		want := d.relocation().Moves(d.files, "AppDB", "AppDB_Copy")
		got := d.plannedPaths()

		if len(got) != len(want) {
			t.Errorf("mode %d: preview has %d entries, the restore would move %d", mode, len(got), len(want))
			continue
		}
		for _, m := range want {
			if got[m.LogicalName] != m.PhysicalName {
				t.Errorf("mode %d: preview shows %s at %q, the restore would put it at %q",
					mode, m.LogicalName, got[m.LogicalName], m.PhysicalName)
			}
		}
	}
}

// The target name is read trimmed, the same way relocateFiles is given it —
// a padded name would otherwise rename the database to something with
// leading spaces and derive every relocated file name from it.
func TestPlannedPathsTrimsTheTargetName(t *testing.T) {
	d := restoreForm()
	d.files = backupSetFiles()
	d.headers = []*gosmo.BackupHeader{hdr(1, "AppDB")}
	d.relocationChoice.Select(gosmo.RelocateIfRenamed)
	d.fTarget.SetValue("   AppDB_Copy   ")

	for logical, path := range d.plannedPaths() {
		if strings.Contains(path, " AppDB_Copy") || strings.Contains(path, "AppDB_Copy ") {
			t.Errorf("%s planned at %q — the target name was not trimmed", logical, path)
		}
	}
}

// autoFillTarget must not overwrite a name the user typed themselves. It
// tracks its own last auto-fill to tell "still the suggestion" from "edited",
// so picking a different database in the history dropdown re-suggests, while
// a typed name survives.
func TestAutoFillTargetKeepsAUserTypedName(t *testing.T) {
	d := restoreForm()

	d.autoFillTarget("AppDB")
	if got := d.fTarget.Value(); got != "AppDB" {
		t.Fatalf("first auto-fill gave %q, want AppDB", got)
	}

	// Still holding the suggestion: a new pick replaces it.
	d.autoFillTarget("OtherDB")
	if got := d.fTarget.Value(); got != "OtherDB" {
		t.Errorf("an untouched suggestion was not replaced: %q", got)
	}

	// Edited by hand: a new pick must leave it alone.
	d.fTarget.SetValue("MyOwnName")
	d.autoFillTarget("ThirdDB")
	if got := d.fTarget.Value(); got != "MyOwnName" {
		t.Errorf("auto-fill overwrote a typed name with %q", got)
	}
}

// Same contract as Backup's: a running restore can be hidden or cancelled, a
// finished one only closed. Offering Cancel on a finished task cancels a
// context nothing is listening to.
func TestRestoreProgressButtonsFollowTheTask(t *testing.T) {
	d := NewRestoreDialog(nil)
	d.mode = restoreModeProgress
	d.setModeButtons()
	if got, want := strings.Join(d.ButtonGroup().Labels(), ","), "Hide,Cancel"; got != want {
		t.Errorf("no task: %q, want %q", got, want)
	}
	d.task = &Task{Done: true}
	syncProgressButtons(&d.ModalDialog, d.task, "Cancel", d.Hide)
	if got, want := strings.Join(d.ButtonGroup().Labels(), ","), "Close"; got != want {
		t.Errorf("finished task: %q, want %q", got, want)
	}
}

// The Target Database field was two columns too wide: its `]` landed on the
// dialog's right border and erased it on that row. It ends where the Backup
// File row's Browse button ends, inside the border.
func TestRestoreTargetFieldStaysInsideTheBorder(t *testing.T) {
	s, err := tcell.NewTerminfoScreenFromTty(vt.NewMockTerm(vt.MockOptSize{X: 100, Y: 40}))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Fini)
	a := newTestApp()
	a.setScreen(s)
	d := withScreen(NewRestoreDialog(a), a.screen)
	d.show(nil, "AppDB")
	d.Draw(s)

	cell := func(x, y int) string { str, _, _ := s.Get(x, y); return str }
	r := d.Rect()
	border := r.X + r.W - 1
	ty, fy := d.fTarget.Bounds().Y, d.fFile.Bounds().Y
	if got, want := cell(border, ty), cell(border, fy); got != want {
		t.Fatalf("border cell on the Target row = %q, want %q (as on the Backup File row)", got, want)
	}
	browseEnd := lastNonSpace(t, s, fy, border)
	if got := lastNonSpace(t, s, ty, border); got != browseEnd {
		t.Fatalf("Target field ends at column %d, want %d (where Browse ends)", got, browseEnd)
	}
	if cell(browseEnd, ty) != "]" {
		t.Fatalf("Target row's last cell = %q, want ]", cell(browseEnd, ty))
	}
}

// lastNonSpace returns the rightmost column left of limit on row y that holds
// a visible cell.
func lastNonSpace(t *testing.T, s tcell.Screen, y, limit int) int {
	t.Helper()
	for x := limit - 1; x >= 0; x-- {
		if str, _, _ := s.Get(x, y); strings.TrimSpace(str) != "" {
			return x
		}
	}
	t.Fatalf("row %d is blank", y)
	return -1
}
