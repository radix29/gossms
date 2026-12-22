package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/tuikittest"
	"github.com/radix29/tuikit/widgets"
)

// restoreFormWithOptions is restoreForm plus the option widgets a restore
// request snapshots.
func restoreFormWithOptions() *RestoreDialog {
	d := restoreForm()
	d.rbRecovery = widgets.NewRadioBox("Recovery Options:", nil)
	d.recoveryChoice = widgets.BindRadioBox(d.rbRecovery,
		[]gosmo.RestoreRecovery{gosmo.RestoreWithRecovery, gosmo.RestoreWithNoRecovery, gosmo.RestoreWithStandBy}, restoreRecoveryLabel)
	d.cbReplace = widgets.NewCheckBox("Replace")
	d.cbVerify = widgets.NewCheckBox("Verify")
	d.cbClose = widgets.NewCheckBox("Close")
	d.fStandby = widgets.NewInputField("Standby file: ", 40, false)
	d.fStopAt = widgets.NewInputField("Point in time:", 19, false)
	return d
}

// pickHistory puts hist behind the Backup History source and selects entry i.
func pickHistory(d *RestoreDialog, hist []*gosmo.BackupInfo, i int) {
	d.historyChoice.SetValues(hist)
	d.rbSource.SetSelected(1)
	d.ddHistSet.SetSelected(i)
}

func TestRestoreHistoryBindingSeparatesPlanAndDuplicateLabels(t *testing.T) {
	d := restoreFormWithOptions()
	first := &gosmo.BackupInfo{BackupSetID: 7, DeviceName: `E:\first\same.bak`, Position: 2}
	second := &gosmo.BackupInfo{BackupSetID: 42, DeviceName: `E:\second\same.bak`, Position: 5}
	if restoreHistoryLabel(first) != restoreHistoryLabel(second) {
		t.Fatal("setup: expected duplicate display labels")
	}
	d.rbSource.SetSelected(1)
	d.historyChoice.SetValues([]*gosmo.BackupInfo{second, nil, first})
	d.ddHistSet.Focus(true)
	d.ddHistSet.HandleKey(key(tcell.KeyF4))
	d.ddHistSet.HandleKey(key(tcell.KeyDown))
	if !d.planPicked() || d.historyPick() != nil {
		t.Fatal("a present plan choice was confused with the first backup or absence")
	}
	d.ddHistSet.HandleKey(key(tcell.KeyDown))
	src := d.sourceForRestore()
	if d.planPicked() || d.historyPick() != first || src.setNumber != 2 ||
		!slices.Equal(src.devices, []string{first.DeviceName}) {
		t.Fatal("duplicate labels or reordered plan retargeted the restore")
	}
	d.historyChoice.SetValues([]*gosmo.BackupInfo{second})
	if d.planPicked() || d.historyPick() != second || d.sourceForRestore().setNumber != 5 {
		t.Fatal("source replacement retained a stale plan/backup")
	}
	d.historyChoice.SetValues(nil)
	if d.planPicked() || d.historyPick() != nil || len(d.sourceForRestore().devices) != 0 {
		t.Fatal("an empty history became a plan or retained an old device")
	}
}

// A backup striped over two files is one history entry, and the restore has
// to read every stripe: one alone is refused, "The media set has 2 media
// families but only 1 are provided". The entry used to be two, each naming a
// single stripe.
func TestSourceForRestoreNamesEveryStripe(t *testing.T) {
	d := restoreForm()
	striped := &gosmo.BackupInfo{DeviceName: `E:\b\s1.bak`, Devices: []string{`E:\b\s1.bak`, `E:\b\s2.bak`}, Position: 1}
	pickHistory(d, []*gosmo.BackupInfo{striped}, 0)

	src := d.sourceForRestore()
	if !slices.Equal(src.devices, striped.Devices) {
		t.Errorf("devices = %q, want both stripes %q", src.devices, striped.Devices)
	}
	if got := len(src.targets()); got != 2 {
		t.Errorf("targets() has %d entries, want 2", got)
	}
	if got, want := sourceLabel(src.devices), "s1.bak (2 files)"; got != want {
		t.Errorf("sourceLabel = %q, want %q", got, want)
	}
	if got, want := sourceLabel([]string{`E:\b\one.bak`}), "one.bak"; got != want {
		t.Errorf("sourceLabel of one file = %q, want %q", got, want)
	}
	// The dropdown clips from the right, so there the count leads.
	if got, want := historyDeviceLabel(src.devices), "[2 files] s1.bak"; got != want {
		t.Errorf("historyDeviceLabel = %q, want %q", got, want)
	}
	if got, want := historyDeviceLabel([]string{`E:\b\one.bak`}), "one.bak"; got != want {
		t.Errorf("historyDeviceLabel of one file = %q, want %q", got, want)
	}
}

// The set number a restore sends. A history entry carries its own position —
// on a file written with NOINIT, leaving the clause off restores set 1, the
// oldest backup in it, whichever entry was picked. The inspect view's set
// counts only for the devices it was read from: after Analyze of file A at
// set 3, a history entry on file B used to be restored WITH FILE = 3.
func TestFileNumberForFollowsTheSource(t *testing.T) {
	a := restoreSource{devices: []string{`E:\b\a.bak`}}
	b3 := restoreSource{devices: []string{`E:\b\b.bak`}, setNumber: 3}
	b1 := restoreSource{devices: []string{`E:\b\b.bak`}, setNumber: (&gosmo.BackupInfo{Position: 1}).SetNumber()}

	d := &RestoreDialog{}
	if got := d.fileNumberFor(b3); got != 3 {
		t.Errorf("history entry at position 3, nothing analyzed: %d, want 3", got)
	}
	if got := d.fileNumberFor(b1); got != 0 {
		t.Errorf("history entry at position 1: %d, want 0 (no clause reads set 1)", got)
	}

	// Analyze file A and move to its third set.
	d.headers = []*gosmo.BackupHeader{hdr(1, "AppDB"), hdr(2, "AppDB"), hdr(3, "AppDB")}
	d.inspectDevs = a.devices
	d.headerIdx = 2
	if got := d.fileNumberFor(a); got != 3 {
		t.Errorf("the analyzed file at its third set: %d, want 3", got)
	}
	if got := d.fileNumberFor(b1); got != 0 {
		t.Errorf("history entry on another file after analyzing A at set 3: %d, want 0", got)
	}
	if got := d.fileNumberFor(restoreSource{devices: []string{`E:\b\b.bak`}}); got != 0 {
		t.Errorf("a typed path other than the analyzed one: %d, want 0", got)
	}
	// One stripe of a set is not the set.
	d.inspectDevs = []string{`E:\b\a.bak`, `E:\b\a2.bak`}
	if got := d.fileNumberFor(a); got != 0 {
		t.Errorf("a source naming part of the analyzed devices: %d, want 0", got)
	}
}

// Analyze on a history entry opens on that entry's set, not on set 1: the
// entry picked is the backup the user meant, and the inspect view's set is
// what the restore then sends.
func TestHeaderAtFindsTheHistoryEntrysSet(t *testing.T) {
	headers := []*gosmo.BackupHeader{hdr(1, "AppDB"), hdr(2, "AppDB"), hdr(3, "Other")}
	for _, tc := range []struct{ setNumber, want int }{{0, 0}, {2, 1}, {3, 2}, {9, 0}} {
		if got := headerAt(headers, tc.setNumber); got != tc.want {
			t.Errorf("headerAt(set %d) = %d, want %d", tc.setNumber, got, tc.want)
		}
	}
	if got := headerAt(nil, 2); got != 0 {
		t.Errorf("headerAt(no headers) = %d, want 0", got)
	}
}

// fileListOnlyResponse scripts RESTORE FILELISTONLY, by column name as gosmo
// scans it.
func fileListOnlyResponse(rows ...[]driver.Value) fakeResponse {
	names := []string{"LogicalName", "PhysicalName", "Type", "FileGroupName", "Size", "MaxSize"}
	return fakeResponse{match: "RESTORE FILELISTONLY", cols: len(names), colNames: names, rows: rows}
}

func TestStartRestoreKeepsOptionsDuringTargetCheck(t *testing.T) {
	path := `E:\b\app.bak`
	stop := errors.New("stop at verify")
	sc, inst := newGConn(t,
		fakeResponse{match: "FROM sys.databases"},
		headerOn(path, 1),
		fakeResponse{match: "RESTORE VERIFYONLY", err: stop},
	)
	app := newTestApp()
	d := NewRestoreDialog(app)
	d.show(nil, "AppDB")
	d.sc = sc
	d.fFile.SetValue(path)
	d.cbVerify.SetChecked(true)
	d.startRestore()
	for deadline := time.Now().Add(5 * time.Second); !app.hasPending(); {
		if time.Now().After(deadline) {
			t.Fatal("target check did not queue completion")
		}
		time.Sleep(time.Millisecond)
	}
	d.cbVerify.SetChecked(false)
	app.drainPending()
	tasks := app.tasks.All()
	if len(tasks) != 1 {
		t.Fatalf("expected one restore task: %s", d.status)
	}
	drainUntil(t, app, func() bool { return tasks[0].Done }, "restore reaches verification")
	if !errors.Is(tasks[0].Err, stop) {
		t.Fatalf("restore did not stop at the requested verification: %v; %v", tasks[0].Err, inst.Queries())
	}
}

func TestRestoreOverwriteConfirmationKeepsSubmittedOptions(t *testing.T) {
	path := `E:\b\app.bak`
	stop := errors.New("stop at verify")
	sc, _ := newGConn(t, agentDatabaseListResponse(), headerOn(path, 1),
		fakeResponse{match: "RESTORE VERIFYONLY", err: stop})
	app := newTestApp()
	d := NewRestoreDialog(app)
	d.show(nil, "appdb")
	d.sc = sc
	d.fFile.SetValue(path)
	d.startRestore()
	drainUntil(t, app, app.confirmTypedDialog().Visible, "the overwrite confirmation")
	d.cbVerify.SetChecked(false)
	for _, r := range "appd" {
		app.confirmTypedDialog().HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	app.confirmTypedDialog().HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	tasks := app.tasks.All()
	if len(tasks) != 1 {
		t.Fatalf("the confirmation did not start one restore: %d tasks, status %q", len(tasks), d.status)
	}
	drainUntil(t, app, func() bool { return tasks[0].Done }, "restore reaches verification")
	if !errors.Is(tasks[0].Err, stop) {
		t.Fatalf("the confirmed restore lost its submitted verification: %v", tasks[0].Err)
	}
}

func TestRestoreProgressSurvivesQueuedAnalyze(t *testing.T) {
	path := `E:\b\app.bak`
	sc, _ := newGConn(t, headerOn(path, 1), fileListOnlyResponse(
		[]driver.Value{"AppDB", `D:\SQL\AppDB.mdf`, "D", "PRIMARY", int64(1), int64(0)},
	))
	app := newTestApp()
	screen := tuikittest.NewScreen(100, 40)
	d := withScreen(NewRestoreDialog(app), screen)
	d.show(nil, "AppDB")
	d.sc = sc
	d.fFile.SetValue(path)
	d.analyze()
	for deadline := time.Now().Add(5 * time.Second); !app.hasPending(); {
		if time.Now().After(deadline) {
			t.Fatal("Analyze never posted its result")
		}
		time.Sleep(time.Millisecond)
	}

	task, _ := app.tasks.Start(t.Context(), "Restore AppDB")
	d.showProgress(task, "AppDB", path)
	app.drainPending()
	d.Draw(screen)
	if screen.RowOf("Restore Database - Progress") < 0 || screen.RowOf("[ Cancel ]") < 0 {
		t.Fatalf("Analyze replaced the running Restore view:\n%s", screen.Snapshot())
	}
}

// The statement a restore from a striped, appended history entry builds:
// every read and the RESTORE itself name both stripes, and the set is the
// entry's own position.
func TestBuildRestoreOptionsForAStripedHistoryEntry(t *testing.T) {
	finish := time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC)
	sc, inst := newGConn(t,
		headerOnlyResponse(
			[]driver.Value{"full", int64(1), int64(1), "AppDB", "SRV", finish, int64(1024)},
			[]driver.Value{"log", int64(2), int64(2), "AppDB", "SRV", finish, int64(1024)},
			[]driver.Value{"full2", int64(1), int64(3), "AppDB", "SRV", finish, int64(1024)},
		),
		fileListOnlyResponse(
			[]driver.Value{"AppDB", `D:\SQL\AppDB.mdf`, "D", "PRIMARY", int64(1), int64(0)},
			[]driver.Value{"AppDB_log", `D:\SQL\AppDB_log.ldf`, "L", "", int64(1), int64(0)},
		),
	)
	d := restoreFormWithOptions()
	// The dialog's connection, so automatic relocation's default directories are the
	// server's (restoreRequest snapshots them through defaultDirs).
	d.sc = sc
	entry := &gosmo.BackupInfo{DeviceName: `E:\b\s1.bak`, Devices: []string{`E:\b\s1.bak`, `E:\b\s2.bak`}, Position: 3}
	pickHistory(d, []*gosmo.BackupInfo{entry}, 0)
	d.relocationChoice.Select(gosmo.RelocateIfRenamed)

	req := d.restoreRequest(d.sourceForRestore(), "AppDB_Copy")
	ropts, err := buildRestoreOptions(context.Background(), sc.Server, req)
	if err != nil {
		t.Fatalf("buildRestoreOptions: %v", err)
	}
	stmt, err := sc.Server.BuildRestoreStatement(ropts)
	if err != nil {
		t.Fatalf("BuildRestoreStatement: %v", err)
	}
	for _, want := range []string{
		`FROM DISK = N'E:\b\s1.bak', DISK = N'E:\b\s2.bak'`,
		"FILE = 3",
		`MOVE N'AppDB' TO N'C:\Data\AppDB_Copy_AppDB.mdf'`,
	} {
		if !strings.Contains(stmt, want) {
			t.Errorf("restore statement lacks %q:\n%s", want, stmt)
		}
	}
	files := inst.Reads("RESTORE FILELISTONLY")
	if len(files) != 1 || !strings.Contains(files[0], `DISK = N'E:\b\s2.bak'`) || !strings.Contains(files[0], "FILE = 3") {
		t.Errorf("file list read = %q, want both stripes at set 3", files)
	}
}

// The restore is a Task that outlives Hide, so the dialog can be reopened on
// another server — show() assigning d.sc — while the first restore is still
// verifying. Everything after that point used to be read through d.sc: the
// headers, the file list and the default directories came from the second
// server while the RESTORE ran on the first. Run it with -race: the old
// reads were also a data race on d.sc.
func TestRestoreKeepsTheServerItStartedOn(t *testing.T) {
	finish := time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC)
	verifying := make(chan struct{})
	stop := errors.New("stop before the RESTORE")
	sc1, inst1 := newGConn(t,
		fakeResponse{match: "RESTORE VERIFYONLY", blockExec: verifying},
		headerOnlyResponse([]driver.Value{"full", int64(1), int64(1), "AppDB", "SRV", finish, int64(1024)}),
		fakeResponse{match: "RESTORE FILELISTONLY", err: stop},
	)
	sc2, inst2 := newGConn(t)

	app := newTestApp()
	d := restoreFormWithOptions()
	d.app, d.sc = app, sc1
	d.fFile.SetValue(`E:\b\app.bak`)
	d.cbVerify.SetChecked(true)
	d.relocationChoice.Select(gosmo.RelocateIfRenamed)

	d.beginRestore(d.restoreRequest(d.sourceForRestore(), "AppDB_Copy"))
	task := app.tasks.All()[0]
	deadline := time.Now().Add(5 * time.Second)
	for len(inst1.Statements()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the restore never reached VERIFYONLY")
		}
		time.Sleep(time.Millisecond)
	}
	d.sc = sc2 // what show(sc2) does
	close(verifying)

	for !task.Done {
		if time.Now().After(deadline) {
			t.Fatal("the restore task never finished")
		}
		app.drainPending()
		time.Sleep(time.Millisecond)
	}
	if !errors.Is(task.Err, stop) {
		t.Errorf("task error = %v, want the scripted file-list failure", task.Err)
	}
	if got := inst1.Reads("RESTORE"); len(got) != 2 {
		t.Errorf("the first server got %d RESTORE reads, want HEADERONLY and FILELISTONLY: %q", len(got), got)
	}
	if got := inst2.Reads("RESTORE"); len(got) != 0 {
		t.Errorf("the server the dialog was reopened on got the restore's reads: %q", got)
	}
}

// M7: Verify checks the set being restored, not VERIFYONLY's default of set 1
// — on a file appended to, the oldest backup — and asks for CHECKSUM exactly
// when that set has checksums (the server refuses it on one without).
func TestRestoreVerifiesTheSetBeingRestored(t *testing.T) {
	finish := time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name      string
		checksums int64
		want      string
	}{
		{"with checksums", 1, "WITH FILE = 2, CHECKSUM"},
		{"without checksums", 0, "WITH FILE = 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stop := errors.New("stop before the RESTORE")
			names := []string{"BackupName", "BackupType", "Position", "DatabaseName", "ServerName",
				"BackupFinishDate", "BackupSize", "HasBackupChecksums"}
			sc, inst := newGConn(t,
				fakeResponse{match: "RESTORE HEADERONLY", cols: len(names), colNames: names, rows: [][]driver.Value{
					{"full", int64(1), int64(1), "AppDB", "SRV", finish, int64(1024), int64(1 - tc.checksums)},
					{"full2", int64(1), int64(2), "AppDB", "SRV", finish, int64(1024), tc.checksums},
				}},
				fakeResponse{match: "RESTORE FILELISTONLY", err: stop},
			)
			app := newTestApp()
			d := restoreFormWithOptions()
			d.app, d.sc = app, sc
			pickHistory(d, []*gosmo.BackupInfo{{DeviceName: `E:\b\app.bak`, Position: 2}}, 0)
			d.cbVerify.SetChecked(true)
			d.relocationChoice.Select(gosmo.RelocateIfRenamed)

			d.beginRestore(d.restoreRequest(d.sourceForRestore(), "AppDB_Copy"))
			task := app.tasks.All()[0]
			deadline := time.Now().Add(5 * time.Second)
			for !task.Done {
				if time.Now().After(deadline) {
					t.Fatal("the restore task never finished")
				}
				app.drainPending()
				time.Sleep(time.Millisecond)
			}
			if !errors.Is(task.Err, stop) {
				t.Fatalf("task error = %v, want the scripted file-list failure", task.Err)
			}
			stmts := inst.Statements()
			if len(stmts) != 1 || !strings.Contains(stmts[0], "RESTORE VERIFYONLY") || !strings.HasSuffix(strings.TrimSpace(stmts[0]), tc.want) {
				t.Errorf("verify = %q, want VERIFYONLY ending %q", stmts, tc.want)
			}
		})
	}
}

// A log set picked from history restores with RESTORE LOG and no MOVE, even
// onto a renamed target: the files were placed by the restore before it.
// Its file list is not read either — nothing it could say goes into the
// statement.
func TestBuildRestoreOptionsForALogSet(t *testing.T) {
	finish := time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC)
	sc, inst := newGConn(t,
		headerOnlyResponse(
			[]driver.Value{"full", int64(1), int64(1), "AppDB", "SRV", finish, int64(1024)},
			[]driver.Value{"log", int64(2), int64(2), "AppDB", "SRV", finish, int64(1024)},
		),
		fileListOnlyResponse(
			[]driver.Value{"AppDB", `D:\SQL\AppDB.mdf`, "D", "PRIMARY", int64(1), int64(0)},
			[]driver.Value{"AppDB_log", `D:\SQL\AppDB_log.ldf`, "L", "", int64(1), int64(0)},
		),
	)
	d := restoreFormWithOptions()
	d.sc = sc
	full := &gosmo.BackupInfo{DeviceName: `E:\b\app.bak`, Position: 1, SetType: gosmo.BackupSetDatabase}
	log := &gosmo.BackupInfo{DeviceName: `E:\b\app.bak`, Position: 2, SetType: gosmo.BackupSetLog}
	pickHistory(d, []*gosmo.BackupInfo{full, log}, 1)
	d.relocationChoice.Select(gosmo.RelocateIfRenamed)

	req := d.restoreRequest(d.sourceForRestore(), "AppDB_Copy")
	ropts, err := buildRestoreOptions(context.Background(), sc.Server, req)
	if err != nil {
		t.Fatalf("buildRestoreOptions: %v", err)
	}
	stmt, err := sc.Server.BuildRestoreStatement(ropts)
	if err != nil {
		t.Fatalf("BuildRestoreStatement: %v", err)
	}
	if !strings.Contains(stmt, "RESTORE LOG [AppDB_Copy]") || !strings.Contains(stmt, "FILE = 2") {
		t.Errorf("restore statement is not RESTORE LOG of set 2:\n%s", stmt)
	}
	if strings.Contains(stmt, "MOVE") {
		t.Errorf("a log restore carries MOVE clauses:\n%s", stmt)
	}
	if got := inst.Reads("RESTORE FILELISTONLY"); len(got) != 0 {
		t.Errorf("the file list of a log set was read: %q", got)
	}
}

// The status line says a log or differential set needs a RESTORING target,
// for the set the restore would actually read: the history entry picked, or
// the analyzed header of those same devices.
func TestRestoreStatusNamesARestoreSequenceSet(t *testing.T) {
	const dev = `E:\b\app.bak`
	full := &gosmo.BackupInfo{DeviceName: dev, Position: 1, SetType: gosmo.BackupSetDatabase}
	diff := &gosmo.BackupInfo{DeviceName: dev, Position: 2, SetType: gosmo.BackupSetDifferential}
	log := &gosmo.BackupInfo{DeviceName: dev, Position: 3, SetType: gosmo.BackupSetLog}
	file := &gosmo.BackupInfo{DeviceName: dev, Position: 4, SetType: gosmo.BackupSetFile}
	hist := []*gosmo.BackupInfo{full, diff, log, file}

	for _, tc := range []struct {
		pick int
		want string
	}{
		{0, "Ready"},
		{1, "Differential backup: the target must be RESTORING"},
		{2, "Transaction Log backup: the target must be RESTORING"},
		// A file restore onto an online database is allowed (Enterprise's
		// online restore); it needs no hint.
		{3, "Ready"},
	} {
		d := restoreForm()
		pickHistory(d, hist, tc.pick)
		if got := d.restingStatus(); !strings.HasPrefix(got, tc.want) {
			t.Errorf("history set %d: status %q, want it to start %q", tc.pick+1, got, tc.want)
		}
	}

	// A typed path says nothing until analyzed; then the arrowed-to header
	// decides, and only while the path still names the analyzed device.
	d := restoreForm()
	d.fFile.SetValue(dev)
	if got := d.restingStatus(); got != "Ready" {
		t.Errorf("unanalyzed path: status %q, want Ready", got)
	}
	d.headers = []*gosmo.BackupHeader{
		{Position: 1, SetType: gosmo.BackupSetDatabase},
		{Position: 2, SetType: gosmo.BackupSetLog},
	}
	d.inspectDevs = []string{dev}
	d.headerIdx = 1 // what ←/→ in the inspect view moves
	if got := d.restingStatus(); !strings.HasPrefix(got, "Transaction Log backup:") {
		t.Errorf("analyzed log set: status %q, want the RESTORING hint", got)
	}
	d.fFile.SetValue(`E:\b\other.bak`)
	if got := d.restingStatus(); got != "Ready" {
		t.Errorf("path changed after analyze: status %q, want Ready", got)
	}
}
