package tui

import (
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/widgets"
)

// planHistoryRows is AppDB's msdb history as BackupHistory reads it, newest
// first: a full at 01:00, a differential on it at 03:00, a log at 04:00 that
// continues the chain past the differential, and an older log the
// differential already covers.
func planHistoryRows() fakeResponse {
	at := func(h int) time.Time { return time.Date(2026, 10, 27, h, 0, 0, 0, time.UTC) }
	row := func(typ string, h int, device string, setID int64, first, last, guid, base string) []driver.Value {
		return []driver.Value{"AppDB", "", "", typ, at(h), at(h), int64(1024), device, "sa", "SRV",
			int64(957), int64(160), int64(1), setID, setID, int64(1), false, first, last, guid, base, "", "", ""}
	}
	return fakeResponse{match: "msdb.dbo.backupset", cols: 24, rows: [][]driver.Value{
		row("L", 4, `E:\b\log2.trn`, 4, "200", "400", "g4", ""),
		row("I", 3, `E:\b\diff.bak`, 3, "300", "320", "g3", "g1"),
		row("L", 2, `E:\b\log1.trn`, 2, "90", "200", "g2", ""),
		row("D", 1, `E:\b\full.bak`, 1, "100", "120", "g1", ""),
	}}
}

// headerOn is RESTORE HEADERONLY's answer for device alone: one set of
// backupType (1 full, 2 log, 5 differential).
func headerOn(device string, backupType int64) fakeResponse {
	r := headerOnlyResponse([]driver.Value{"set", backupType, int64(1), "AppDB", "SRV", time.Now(), int64(1024)})
	r.match = "RESTORE HEADERONLY FROM DISK = N'" + device + "'"
	return r
}

// planForm is a restore form with AppDB's history loaded and the plan
// entry picked.
func planForm(t *testing.T) *RestoreDialog {
	t.Helper()
	d := restoreFormWithOptions()
	d.ddHistDB = widgets.NewDropDown("Database:   ", []string{"AppDB"}, 40)
	d.cbTail = widgets.NewCheckBox("Tail-log backup first")
	d.cbClose.SetChecked(true)
	d.relocationChoice.Select(gosmo.RelocateIfRenamed)
	at := func(h int) time.Time { return time.Date(2026, 10, 27, h, 0, 0, 0, time.UTC) }
	d.allHistory = []*gosmo.BackupInfo{
		{BackupSetID: 4, SetType: gosmo.BackupSetLog, BackupFinish: at(4), DeviceName: `E:\b\log2.trn`, Devices: []string{`E:\b\log2.trn`}, FirstLSN: "200", LastLSN: "400"},
		{BackupSetID: 3, SetType: gosmo.BackupSetDifferential, BackupFinish: at(3), DeviceName: `E:\b\diff.bak`, Devices: []string{`E:\b\diff.bak`}, FirstLSN: "300", LastLSN: "320", DifferentialBaseGUID: "g1"},
		{BackupSetID: 2, SetType: gosmo.BackupSetLog, BackupFinish: at(2), DeviceName: `E:\b\log1.trn`, Devices: []string{`E:\b\log1.trn`}, FirstLSN: "90", LastLSN: "200"},
		{BackupSetID: 1, SetType: gosmo.BackupSetDatabase, BackupFinish: at(1), DeviceName: `E:\b\full.bak`, Devices: []string{`E:\b\full.bak`}, FirstLSN: "100", LastLSN: "120", BackupSetGUID: "g1"},
	}
	pickHistory(d, d.allHistory, 0)
	d.historyChoice.SetValues(append([]*gosmo.BackupInfo{nil}, d.allHistory...))
	d.ddHistSet.SetSelected(0)
	d.buildForm()
	return d
}

// The plan's script: the tail-log backup first, WITH NORECOVERY, then the
// full, the differential and the log after it — each WITH NORECOVERY — and the
// tail log last, WITH RECOVERY. REPLACE and the connection-closing batch go
// with the first RESTORE only, and the log the differential covers is left out.
func TestRestorePlanScript(t *testing.T) {
	sc, _ := newGConn(t,
		planHistoryRows(),
		headerOn(`E:\b\full.bak`, 1),
		headerOn(`E:\b\diff.bak`, 5),
		headerOn(`E:\b\log2.trn`, 2),
	)
	d := planForm(t)
	d.sc = sc
	d.cbReplace.SetChecked(true)
	d.cbTail.SetChecked(true)
	if !d.planPicked() || !d.checkPlanFields("AppDB") {
		t.Fatalf("plan not picked or refused: %s", d.status)
	}

	req := d.restoreRequest(d.sourceForRestore(), "AppDB")
	if req.plan == nil || !strings.HasPrefix(req.plan.tailDevice, `C:\Backup\AppDB_LogBackup_`) {
		t.Fatalf("plan request = %+v, want a tail log in the default backup folder", req.plan)
	}
	script, err := planScript(t.Context(), sc.Server, req)
	if err != nil {
		t.Fatalf("planScript: %v", err)
	}
	stmts := strings.Split(script, "\nGO\n")
	stmts = stmts[:len(stmts)-1] // after the last GO
	want := []struct{ has, with string }{
		{"BACKUP LOG [AppDB] TO DISK = N'" + req.plan.tailDevice + "'", "NORECOVERY"},
		{"RESTORE DATABASE [AppDB]\nFROM DISK = N'E:\\b\\full.bak'", "NORECOVERY"},
		{"RESTORE DATABASE [AppDB]\nFROM DISK = N'E:\\b\\diff.bak'", "NORECOVERY"},
		{"RESTORE LOG [AppDB]\nFROM DISK = N'E:\\b\\log2.trn'", "NORECOVERY"},
		{"RESTORE LOG [AppDB]\nFROM DISK = N'" + req.plan.tailDevice + "'", "RECOVERY"},
	}
	if len(stmts) != len(want) {
		t.Fatalf("script has %d batches, want %d:\n%s", len(stmts), len(want), script)
	}
	for i, w := range want {
		if !strings.Contains(stmts[i], w.has) || !strings.Contains(stmts[i], w.with) {
			t.Errorf("batch %d lacks %q with %s:\n%s", i, w.has, w.with, stmts[i])
		}
		first := i == 1
		if got := strings.Contains(stmts[i], "REPLACE"); got != first {
			t.Errorf("batch %d: REPLACE %v, want %v", i, got, first)
		}
		if got := strings.Contains(stmts[i], "SINGLE_USER"); got != first {
			t.Errorf("batch %d: closes connections %v, want %v", i, got, first)
		}
	}
	if strings.Contains(stmts[4], "NORECOVERY") {
		t.Errorf("the last RESTORE is WITH NORECOVERY:\n%s", stmts[4])
	}
	if strings.Contains(script, "log1.trn") {
		t.Errorf("the plan restores the log the differential covers:\n%s", script)
	}
}

// A point in time goes on the logs only — a full or differential read with
// STOPAT fails or ignores it — and stops the plan at the log holding it.
func TestRestorePlanScriptStopAt(t *testing.T) {
	sc, _ := newGConn(t,
		planHistoryRows(),
		headerOn(`E:\b\full.bak`, 1),
		headerOn(`E:\b\log1.trn`, 2),
	)
	d := planForm(t)
	d.sc = sc
	d.fStopAt.SetValue("2026-10-27 01:30")
	req := d.restoreRequest(d.sourceForRestore(), "AppDB")
	script, err := planScript(t.Context(), sc.Server, req)
	if err != nil {
		t.Fatalf("planScript: %v", err)
	}
	stmts := strings.Split(script, "\nGO\n")
	if len(stmts) != 3 || !strings.Contains(stmts[0], "full.bak") || !strings.Contains(stmts[1], "log1.trn") {
		t.Fatalf("script is not the full then log1:\n%s", script)
	}
	if strings.Contains(stmts[0], "STOPAT") || !strings.Contains(stmts[1], "STOPAT = '2026-10-27T01:30:00'") {
		t.Errorf("STOPAT is not on the log alone:\n%s", script)
	}
}

// A tail-log backup leaves its database RESTORING, so it is refused for a
// restore into another database — before anything runs.
func TestRestorePlanRefusesATailLogForAnotherTarget(t *testing.T) {
	sc, _ := newGConn(t)
	d := planForm(t)
	d.sc = sc
	d.cbTail.SetChecked(true)
	if d.checkPlanFields("AppDB_Copy") {
		t.Fatal("a tail log of AppDB restored into AppDB_Copy was not refused")
	}
	if !d.statusErr || !strings.Contains(d.status, "RESTORING") {
		t.Errorf("status = %q, want the RESTORING refusal", d.status)
	}
	d.cbTail.SetChecked(false)
	if !d.checkPlanFields("AppDB_Copy") {
		t.Errorf("a plan into AppDB_Copy without a tail log was refused: %s", d.status)
	}
}

// The status line describes the plan, and Analyze/Files read its full.
func TestRestorePlanPreview(t *testing.T) {
	sc, _ := newGConn(t)
	d := planForm(t)
	d.sc = sc
	if got, want := d.restingStatus(), "Restore plan: full 2026-10-27 01:00, differential 2026-10-27 03:00, 1 log."; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	if src := d.sourceForRestore(); len(src.devices) != 1 || src.devices[0] != `E:\b\full.bak` {
		t.Errorf("source = %+v, want the plan's full", src)
	}
	d.fStopAt.SetValue("2026-10-27 05:00")
	if got := d.restingStatus(); !strings.Contains(got, "tail-log") {
		t.Errorf("status past the chain = %q, want the tail-log refusal", got)
	}
	d.cbTail.SetChecked(true)
	if got := d.restingStatus(); !strings.HasSuffix(got, "1 log, the tail log.") {
		t.Errorf("status with the tail = %q", got)
	}
	// An entry below the plan entry is the history entry above it in the list.
	d.ddHistSet.SetSelected(2)
	if d.planPicked() || d.historyPick() != d.allHistory[1] {
		t.Errorf("entry 2 picks %+v, want history[1]", d.historyPick())
	}
}

// The plan is read before the tail-log backup: a plan that cannot run must
// not leave the database RESTORING.
func TestRestorePlanReadsHistoryBeforeTheTailLog(t *testing.T) {
	broken := errors.New("history unreadable")
	sc, inst := newGConn(t, fakeResponse{match: "msdb.dbo.backupset", err: broken})
	app := newTestApp()
	d := planForm(t)
	d.app, d.sc = app, sc
	d.cbTail.SetChecked(true)

	d.beginRestore(d.restoreRequest(d.sourceForRestore(), "AppDB"))
	task := app.tasks.All()[0]
	deadline := time.Now().Add(5 * time.Second)
	for !task.Done {
		if time.Now().After(deadline) {
			t.Fatal("the restore task never finished")
		}
		app.drainPending()
		time.Sleep(time.Millisecond)
	}
	if !errors.Is(task.Err, broken) {
		t.Errorf("task error = %v, want the history failure", task.Err)
	}
	for _, q := range append(inst.Statements(), inst.Reads("BACKUP")...) {
		if strings.Contains(q, "BACKUP LOG") {
			t.Errorf("the tail log was backed up although the plan failed: %s", q)
		}
	}
}

// runPlanTask runs d's plan as the Restore button does, into AppDB, and waits
// for the task to finish.
func runPlanTask(t *testing.T, d *RestoreDialog) *Task {
	t.Helper()
	app := newTestApp()
	d.app = app
	d.beginRestore(d.restoreRequest(d.sourceForRestore(), "AppDB"))
	task := app.tasks.All()[0]
	deadline := time.Now().Add(5 * time.Second)
	for !task.Done {
		if time.Now().After(deadline) {
			t.Fatal("the restore task never finished")
		}
		app.drainPending()
		time.Sleep(time.Millisecond)
	}
	return task
}

// assertNoTailLog fails the test when inst saw the tail-log backup.
func assertNoTailLog(t *testing.T, inst *gFake) {
	t.Helper()
	for _, q := range inst.Queries() {
		if strings.Contains(q.Text, "BACKUP LOG") {
			t.Errorf("the tail log was backed up although the plan was refused: %s", q.Text)
		}
	}
}

// B1: every set's header is read before the tail-log backup. A backup file
// deleted since the history recorded it must refuse the plan while the
// database is still online, not after the tail log has left it RESTORING.
func TestRestorePlanReadsEverySetBeforeTheTailLog(t *testing.T) {
	gone := errors.New("Cannot open backup device 'E:\\b\\diff.bak'")
	sc, inst := newGConn(t,
		planHistoryRows(),
		headerOn(`E:\b\full.bak`, 1),
		fakeResponse{match: `RESTORE HEADERONLY FROM DISK = N'E:\b\diff.bak'`, err: gone},
		headerOn(`E:\b\log2.trn`, 2),
	)
	d := planForm(t)
	d.sc = sc
	d.cbTail.SetChecked(true)
	task := runPlanTask(t, d)
	if task.Err == nil || !strings.Contains(task.Err.Error(), "Cannot open backup device") {
		t.Errorf("task error = %v, want the header failure", task.Err)
	}
	assertNoTailLog(t, inst)
}

// B1: with Verify ticked, every history set is verified before the tail-log
// backup, so a set that fails verification refuses the plan with the database
// still online.
func TestRestorePlanVerifiesEverySetBeforeTheTailLog(t *testing.T) {
	bad := errors.New("the backup set on file 1 is not valid")
	sc, inst := newGConn(t,
		planHistoryRows(),
		headerOn(`E:\b\full.bak`, 1),
		headerOn(`E:\b\diff.bak`, 5),
		headerOn(`E:\b\log2.trn`, 2),
		fakeResponse{match: `RESTORE VERIFYONLY FROM DISK = N'E:\b\diff.bak'`, err: bad},
		fakeResponse{match: "RESTORE VERIFYONLY"},
	)
	d := planForm(t)
	d.sc = sc
	d.cbTail.SetChecked(true)
	d.cbVerify.SetChecked(true)
	task := runPlanTask(t, d)
	if task.Err == nil || !strings.Contains(task.Err.Error(), "not valid") {
		t.Errorf("task error = %v, want the verify failure", task.Err)
	}
	assertNoTailLog(t, inst)
}

// B1: a plan that runs reads and verifies every history set, then backs up the
// tail, then restores — and verifies the tail only once its file exists, just
// before restoring it.
func TestRestorePlanRunsInOrder(t *testing.T) {
	sc, inst := newGConn(t,
		planHistoryRows(),
		headerOn(`E:\b\full.bak`, 1),
		headerOn(`E:\b\diff.bak`, 5),
		headerOn(`E:\b\log2.trn`, 2),
		fakeResponse{match: "RESTORE VERIFYONLY"},
		fakeResponse{match: "BACKUP LOG"},
		fakeResponse{match: "RESTORE DATABASE"},
		fakeResponse{match: "RESTORE LOG"},
		fakeResponse{match: "ALTER DATABASE"},
		detachAccessResponse(),
	)
	d := planForm(t)
	d.sc = sc
	d.cbTail.SetChecked(true)
	d.cbVerify.SetChecked(true)
	if task := runPlanTask(t, d); task.Err != nil {
		t.Fatalf("task error = %v", task.Err)
	}
	var order []string
	for _, q := range inst.Queries() {
		for _, k := range []string{"RESTORE HEADERONLY", "RESTORE VERIFYONLY", "BACKUP LOG", "RESTORE DATABASE", "RESTORE LOG"} {
			if strings.Contains(q.Text, k) {
				order = append(order, k)
			}
		}
	}
	want := []string{
		"RESTORE HEADERONLY", "RESTORE HEADERONLY", "RESTORE HEADERONLY",
		"RESTORE VERIFYONLY", "RESTORE VERIFYONLY", "RESTORE VERIFYONLY",
		"BACKUP LOG",
		"RESTORE DATABASE", "RESTORE DATABASE", "RESTORE LOG",
		"RESTORE VERIFYONLY", "RESTORE LOG", // the tail, once its file exists
	}
	if strings.Join(order, "|") != strings.Join(want, "|") {
		t.Errorf("order =\n  %q\nwant\n  %q", order, want)
	}
}

// A point past the newest log in history is the tail log's: the plan runs to
// the end of the chain and the tail is restored to the point.
func TestRestorePlanScriptStopAtInTheTail(t *testing.T) {
	sc, _ := newGConn(t,
		planHistoryRows(),
		headerOn(`E:\b\full.bak`, 1),
		headerOn(`E:\b\diff.bak`, 5),
		headerOn(`E:\b\log2.trn`, 2),
	)
	d := planForm(t)
	d.sc = sc
	d.cbTail.SetChecked(true)
	d.fStopAt.SetValue("2026-10-27 05:00")
	req := d.restoreRequest(d.sourceForRestore(), "AppDB")
	script, err := planScript(t.Context(), sc.Server, req)
	if err != nil {
		t.Fatalf("planScript: %v", err)
	}
	stmts := strings.Split(script, "\nGO\n")
	tail := stmts[len(stmts)-2]
	if !strings.Contains(tail, "RESTORE LOG") || !strings.Contains(tail, req.plan.tailDevice) ||
		!strings.Contains(tail, "STOPAT = '2026-10-27T05:00:00'") {
		t.Errorf("the tail log is not restored to the point:\n%s", tail)
	}
}

// The tail-log device and the standby file are named after a database, a
// sysname that may hold `\ / : * ? " < > |`. The form has no field for the
// tail-log path, so a "\" in the name named a missing directory and a ":" an
// NTFS stream, with no way for the user to correct it. Each is one element
// under the backup directory.
func TestRestoreGeneratedPathsAreFileNameSafe(t *testing.T) {
	at := time.Date(2026, 11, 27, 10, 30, 0, 0, time.UTC)
	tail := tailLogDevice(`C:\Backup`, `a\b`, at)
	if want := `C:\Backup\a_b_LogBackup_2026-11-27_10-30-00.bak`; tail != want {
		t.Errorf("tailLogDevice = %q, want %q", tail, want)
	}

	sc, _ := newGConn(t)
	d := restoreFormWithOptions()
	d.sc = sc
	d.fTarget.SetValue("x?y")
	d.autoFillStandby()
	dir := sc.Server.Info().DefaultBackupPath
	got := d.fStandby.Value()
	if want := gosmo.JoinServerPath(dir, "ROLLBACK_UNDO_x_y.BAK"); got != want {
		t.Errorf("standby file = %q, want %q", got, want)
	}
	if gosmo.ServerPathDir(got) != gosmo.ServerPathDir(gosmo.JoinServerPath(dir, "f")) {
		t.Errorf("standby file %q is not directly in the backup directory %q", got, dir)
	}
}
