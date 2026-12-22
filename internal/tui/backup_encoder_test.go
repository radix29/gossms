package tui

import (
	"errors"
	"github.com/radix29/tuikit/tuikittest"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/tuikit/widgets"
)

// backupForm builds just the widgets currentOptions reads, the way show()
// constructs them — no App, no screen, no server. currentOptions and
// selectedAction touch nothing else, which is what makes the whole encoder
// reachable without a connection.
func backupForm(dbName string) *BackupDialog {
	d := NewBackupDialog(nil)
	d.ddDatabase = widgets.NewDropDown("Database: ", []string{dbName}, 40)
	d.databaseChoice = widgets.BindDropDown(d.ddDatabase, []string{dbName}, nil)
	d.rbType = widgets.NewRadioBox("Backup Type:", nil)
	d.typeChoice = widgets.BindRadioBox(d.rbType,
		[]gosmo.BackupAction{gosmo.BackupActionDatabase, gosmo.BackupActionDifferential, gosmo.BackupActionLog}, backupTypeLabel)
	d.fDest = widgets.NewInputField("", 40, false)
	d.btnBrowse = widgets.NewButton("Browse", nil)
	d.ddCompress = widgets.NewDropDown("Compression: ", nil, 38)
	d.compressionChoice = widgets.BindDropDown(d.ddCompress,
		[]int{compressServerDefault, compressOn, compressOff}, d.compressionLabel)
	d.cbVerify = widgets.NewCheckBox("Verify backup after completion")
	d.cbChecksum = widgets.NewCheckBox("Use backup checksum")
	d.cbCopyOnly = widgets.NewCheckBox("Copy-only backup")
	return d
}

// The visible option and the emitted action must agree, not just round-trip
// through the same mapping. Naming the pairs catches swapped labels.
func TestBackupTypeRadioMatchesItsAction(t *testing.T) {
	want := []struct {
		label  string
		action gosmo.BackupAction
	}{
		{"Full", gosmo.BackupActionDatabase},
		{"Differential", gosmo.BackupActionDifferential},
		{"Transaction Log", gosmo.BackupActionLog},
	}
	// Files backups have a label but no radio entry — this dialog cannot
	// take one, but a caller handing it a Files action still gets it named.
	if got := backupTypeLabel(gosmo.BackupActionFiles); got != "Files" {
		t.Errorf("backupTypeLabel(Files) = %q, want \"Files\"", got)
	}

	d := backupForm("AppDB")
	for i, w := range want {
		d.rbType.SetSelected(i)
		if got := d.selectedAction(); got != w.action {
			t.Errorf("radio index %d (%q) selects action %v, want %v", i, w.label, got, w.action)
		}
		// The label the dialog shows for that action has to agree, or the
		// progress view names a different backup than the one running.
		if got := backupTypeLabel(w.action); got != w.label {
			t.Errorf("backupTypeLabel(%v) = %q, want %q", w.action, got, w.label)
		}
	}
}

func TestBackupRadioBindingUsesOfferedActionsForSQLAndEligibility(t *testing.T) {
	d := backupForm("AppDB")
	d.typeChoice.SetValues([]gosmo.BackupAction{
		gosmo.BackupActionLog, gosmo.BackupActionDatabase, gosmo.BackupActionDifferential,
	})
	d.fDest.SetValue(`E:\backups\AppDB.trn`)
	stmt, err := (&gosmo.Server{}).BuildBackupStatement(d.currentOptions())
	if err != nil || !strings.Contains(stmt, "BACKUP LOG [AppDB]") {
		t.Fatalf("first offered log action built %q, %v", stmt, err)
	}
	if dest := d.autoDest(); !strings.Contains(dest, "_LOG_") || !strings.HasSuffix(dest, ".trn") {
		t.Fatalf("log action generated destination %q", dest)
	}
	d.dbFacts = map[string]backupDBFacts{
		"AppDB": {db: &gosmo.Database{Name: "AppDB", RecoveryModel: gosmo.RecoveryModelSimple}},
	}
	d.applyTypeRules()
	if d.selectedAction() != gosmo.BackupActionDatabase || d.rbType.Selected() != 1 ||
		d.typeChoice.OptionEnabled(gosmo.BackupActionLog) || !d.typeChoice.OptionEnabled(gosmo.BackupActionDatabase) ||
		d.status != typeHintSimple {
		t.Fatal("SIMPLE recovery gated or pinned by radio position instead of backup action")
	}
	d.rbType.Focus(true)
	if !d.rbType.HandleKey(key(tcell.KeyDown)) || !d.rbType.HandleKey(tuikittest.Rune(' ')) || d.selectedAction() != gosmo.BackupActionDifferential {
		t.Fatal("actual radio navigation did not choose the offered differential action")
	}
	d.rbType.HandleKey(key(tcell.KeyUp))
	d.rbType.HandleKey(tuikittest.Rune(' '))
	if d.rbType.HandleKey(key(tcell.KeyUp)) {
		t.Fatal("disabled log option consumed the upper boundary")
	}
	if dest := d.autoDest(); !strings.Contains(dest, "_FULL_") || !strings.HasSuffix(dest, ".bak") {
		t.Fatalf("fallback Full generated destination %q", dest)
	}
}

// currentOptions is the whole form-to-request encoder, and gosmo's statement
// builder reads nothing from the server, so the two can be checked together: the assertion is on
// the T-SQL that would actually run, not on an intermediate struct that
// might still build the wrong statement.
func TestBackupOptionsBuildTheExpectedStatement(t *testing.T) {
	t.Run("a full backup with every option on", func(t *testing.T) {
		d := backupForm("AppDB")
		d.fDest.SetValue(`C:\backups\AppDB_full.bak`)
		d.ddCompress.SetSelected(compressOn)
		d.cbChecksum.SetChecked(true)
		d.cbCopyOnly.SetChecked(true)

		stmt, err := (&gosmo.Server{}).BuildBackupStatement(d.currentOptions())
		if err != nil {
			t.Fatalf("BuildBackupStatement: %v", err)
		}
		for _, want := range []string{"BACKUP DATABASE", "[AppDB]", `C:\backups\AppDB_full.bak`,
			"COMPRESSION", "CHECKSUM", "COPY_ONLY", "INIT"} {
			if !strings.Contains(stmt, want) {
				t.Errorf("statement is missing %q:\n%s", want, stmt)
			}
		}
	})

	t.Run("a transaction log backup", func(t *testing.T) {
		d := backupForm("AppDB")
		d.rbType.SetSelected(2)
		d.fDest.SetValue(`C:\backups\AppDB.trn`)

		stmt, err := (&gosmo.Server{}).BuildBackupStatement(d.currentOptions())
		if err != nil {
			t.Fatalf("BuildBackupStatement: %v", err)
		}
		if !strings.Contains(stmt, "BACKUP LOG") {
			t.Errorf("a Transaction Log selection produced:\n%s", stmt)
		}
	})

	// Every checkbox off must drop its clause rather than emit a negated one.
	// Compression is the exception, a dropdown precisely because it has three
	// states: "server default" emits nothing, which is not NO_COMPRESSION.
	t.Run("options off emit no clause", func(t *testing.T) {
		d := backupForm("AppDB")
		d.fDest.SetValue(`C:\backups\AppDB.bak`)
		d.ddCompress.SetSelected(compressServerDefault)
		d.cbChecksum.SetChecked(false)
		d.cbCopyOnly.SetChecked(false)

		opts := d.currentOptions()
		if opts.Compression != nil {
			t.Error("Compression is set on the server-default entry — a nil pointer is what means \"use the server default\"")
		}
		stmt, err := (&gosmo.Server{}).BuildBackupStatement(opts)
		if err != nil {
			t.Fatalf("BuildBackupStatement: %v", err)
		}
		for _, unwanted := range []string{"COPY_ONLY", "CHECKSUM", "COMPRESSION"} {
			if strings.Contains(stmt, unwanted) {
				t.Errorf("statement carries %q with the option off:\n%s", unwanted, stmt)
			}
		}
	})

	// "Do not compress" has to say so: with the server's "backup compression
	// default" at 1, emitting nothing still compresses.
	t.Run("do not compress emits NO_COMPRESSION", func(t *testing.T) {
		d := backupForm("AppDB")
		d.fDest.SetValue(`C:\backups\AppDB.bak`)
		d.ddCompress.SetSelected(compressOff)

		stmt, err := (&gosmo.Server{}).BuildBackupStatement(d.currentOptions())
		if err != nil {
			t.Fatalf("BuildBackupStatement: %v", err)
		}
		if !strings.Contains(stmt, "NO_COMPRESSION") {
			t.Errorf("Do not compress produced no NO_COMPRESSION:\n%s", stmt)
		}
	})

	// Init is hardcoded true — the dialog has no "append to media set"
	// option, so every backup it takes overwrites. Pinned because dropping
	// it silently turns the dialog into an appending one, and a media set
	// that grows without bound is not something the user would notice
	// quickly.
	t.Run("init is always set", func(t *testing.T) {
		d := backupForm("AppDB")
		d.fDest.SetValue(`C:\b.bak`)
		if !d.currentOptions().Init {
			t.Error("Init is false — the dialog has no append option, so it must overwrite")
		}
	})
}

// An empty destination must produce no device at all rather than one empty
// string: startBackup gates on len(Devices) == 0 to refuse the backup, and a
// single blank entry passes that check while producing a statement that
// names an unnamed device.
func TestBackupBlankDestinationYieldsNoDevice(t *testing.T) {
	for _, dest := range []string{"", "   ", "\t"} {
		d := backupForm("AppDB")
		d.fDest.SetValue(dest)
		if got := d.currentOptions().Devices; len(got) != 0 {
			t.Errorf("destination %q produced devices %q, want none so startBackup refuses", dest, got)
		}
	}
	d := backupForm("AppDB")
	d.fDest.SetValue(`  C:\backups\AppDB.bak  `)
	if got := d.currentOptions().Devices; len(got) != 1 || got[0].String() != `C:\backups\AppDB.bak` {
		t.Errorf("a padded path produced %q, want it trimmed", got)
	}
}

// The progress view's buttons change once the task finishes: a running
// backup can be hidden or cancelled, a finished one only closed. Offering
// "Cancel Backup" on a finished task cancels a context nothing is listening
// to and leaves the user thinking the backup was stopped.
func TestBackupProgressButtonsFollowTheTask(t *testing.T) {
	d := NewBackupDialog(nil)
	syncProgressButtons(&d.ModalDialog, d.task, "Cancel Backup", d.Hide)
	if got := d.ButtonGroup().Labels(); len(got) != 2 {
		t.Errorf("with no task at all: %q, want the running pair", got)
	}
	d.task = &Task{}
	d.SetButtonGroup(progressButtonGroup(d.task, "Cancel Backup", d.Hide))
	if got, want := strings.Join(d.ButtonGroup().Labels(), ","), "Hide,Cancel Backup"; got != want {
		t.Errorf("running task buttons = %q, want %q", got, want)
	}
	d.task.Done = true
	syncProgressButtons(&d.ModalDialog, d.task, "Cancel Backup", d.Hide)
	if got, want := strings.Join(d.ButtonGroup().Labels(), ","), "Close"; got != want {
		t.Errorf("finished task buttons = %q, want %q", got, want)
	}
}

// backupHistoryQuery interpolates a database name into T-SQL that is then
// opened in a query window and run. It is the only place in this file that
// builds SQL from a value the user did not type, and msdb will happily run
// whatever comes out — so the quoting is the whole test. gosmo.QuoteLiteral
// is the guard: N'...' with embedded quotes doubled.
func TestBackupHistoryQueryQuotesTheDatabaseName(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"AppDB", "N'AppDB'"},
		{"O'Brien", "N'O''Brien'"},
		{"a''b", "N'a''''b'"},
		{"", "N''"},
		// The shape an injection attempt takes here: closing the literal and
		// appending a statement. Doubling the quote keeps it one literal.
		{"x'; DROP TABLE t--", "N'x''; DROP TABLE t--'"},
	} {
		if got := gosmo.QuoteLiteral(tc.in); got != tc.want {
			t.Errorf("gosmo.QuoteLiteral(%q) = %q, want %q", tc.in, got, tc.want)
		}
		q := backupHistoryQuery(tc.in)
		if !strings.Contains(q, "WHERE  bs.database_name = "+tc.want) {
			t.Errorf("backupHistoryQuery(%q) did not carry the quoted literal %s:\n%s", tc.in, tc.want, q)
		}
		// An odd number of quotes anywhere in the finished statement means a
		// literal was left open, which is what an escape failure looks like.
		if strings.Count(q, "'")%2 != 0 {
			t.Errorf("backupHistoryQuery(%q) left an unbalanced quote:\n%s", tc.in, q)
		}
	}
}

// "View Backup History" names every backupset.type msdb writes. G, P and Q
// (differential file, partial, differential partial) once fell through to the
// raw letter.
func TestBackupHistoryQueryNamesEverySetType(t *testing.T) {
	q := backupHistoryQuery("AppDB")
	for _, letter := range []string{"D", "I", "L", "F", "G", "P", "Q"} {
		if !strings.Contains(q, "WHEN '"+letter+"' THEN '") {
			t.Errorf("backupHistoryQuery has no CASE arm for backupset.type %q:\n%s", letter, q)
		}
	}
}

// backupmediafamily has a row per mirror; without bmf.mirror = 0 a MIRROR TO
// backup listed once per copy, which read as two backups.
func TestBackupHistoryQuerySkipsMirrors(t *testing.T) {
	q := backupHistoryQuery("AppDB")
	if !strings.Contains(q, "bmf.media_set_id = bs.media_set_id AND bmf.mirror = 0") {
		t.Errorf("backupHistoryQuery joins every mirror of a media set:\n%s", q)
	}
	if !strings.Contains(q, "bs.backup_set_id DESC, bmf.family_sequence_number;") {
		t.Errorf("backupHistoryQuery does not keep a striped set's devices together:\n%s", q)
	}
}

// sqlServerProductName turns a backup header's version major into the name
// the Inspect view shows. The mapping is not arithmetic — SQL Server skipped
// major 11's usual naming and there is no 2010 — so it is a table, and a
// table is worth stating.
func TestSQLServerProductName(t *testing.T) {
	for major, want := range map[int]string{
		17: "SQL Server 2025",
		16: "SQL Server 2022",
		15: "SQL Server 2019",
		14: "SQL Server 2017",
		13: "SQL Server 2016",
		12: "SQL Server 2014",
		11: "SQL Server 2012",
		10: "SQL Server 2008",
		9:  "SQL Server 2005",
	} {
		if got := sqlServerProductName(major); got != want {
			t.Errorf("sqlServerProductName(%d) = %q, want %q", major, got, want)
		}
	}
	// An unknown major must report the number rather than guess a name: a
	// backup written by a newer release than this build knows about is
	// exactly when the reader needs the raw fact.
	got := sqlServerProductName(99)
	if !strings.Contains(got, "99") {
		t.Errorf("sqlServerProductName(99) = %q, want the raw version number in it", got)
	}
}

func TestYesNo(t *testing.T) {
	if yesNo(true) != "Yes" || yesNo(false) != "No" {
		t.Errorf("yesNo = %q/%q, want Yes/No", yesNo(true), yesNo(false))
	}
}

// compressionDefaultResponse answers loadCompressionDefault's read of the
// server's "backup compression default".
func compressionDefaultResponse(inUse int64) gRule {
	return gRule{"sys.configurations", gosmotest.Rows([]any{
		int64(1579), "backup compression default", inUse, inUse, int64(0), int64(1),
		true, false, "Enable compression of backups by default",
	})}
}

// The dialog opens on the server default, never on "Compress": Express and Web
// refuse WITH COMPRESSION (Msg 1844), and a forced-on default failed every
// backup there. The first entry names what the default is.
func TestBackupCompressionDefaultsToTheServerSetting(t *testing.T) {
	_, d := backupDestDialog(t, compressionDefaultResponse(1))
	if d.ddCompress.Selected() != compressServerDefault || !d.ddCompress.Enabled() {
		t.Errorf("Developer: selected %d enabled %v, want the server default, enabled",
			d.ddCompress.Selected(), d.ddCompress.Enabled())
	}
	if got, want := d.ddCompress.Value(), compressDefaultLabel+" (on)"; got != want {
		t.Errorf("first entry = %q, want %q", got, want)
	}
	if opts := d.currentOptions(); opts.Compression != nil {
		t.Errorf("a fresh dialog forces compression %v; it must leave it to the server", *opts.Compression)
	}
}

// A refused or failed read leaves the entry bare rather than guessing.
func TestBackupCompressionDefaultUnreadLeavesTheLabelBare(t *testing.T) {
	_, d := backupDestDialog(t, gRule{"sys.configurations", gosmotest.Fail(errors.New("denied"))})
	if got := d.ddCompress.Value(); got != compressDefaultLabel {
		t.Errorf("first entry = %q, want %q", got, compressDefaultLabel)
	}
}

// On an edition without backup compression the dropdown is pinned to the
// server default and greyed, so no path through the form emits COMPRESSION.
func TestBackupCompressionPinnedOnExpressAndWeb(t *testing.T) {
	for _, tc := range []struct {
		name    string
		edition string
		engine  int64
	}{
		{"Express", "Express Edition (64-bit)", 4},
		{"Web", "Web Edition (64-bit)", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := backupFake(t, func(i *gosmotest.Info) {
				i.Edition = tc.edition
				i.EngineEdition = gosmo.EngineEdition(tc.engine)
			})

			_, d := backupDialogOn(t, sc)
			if d.ddCompress.Enabled() {
				t.Error("the Compression dropdown is enabled on an edition that refuses it")
			}

			if d.ddCompress.Selected() != compressServerDefault {
				t.Errorf("selected %d, want the server default", d.ddCompress.Selected())
			}
			stmt, err := (&gosmo.Server{}).BuildBackupStatement(d.currentOptions())
			if err != nil {
				t.Fatalf("BuildBackupStatement: %v", err)
			}
			if strings.Contains(stmt, "COMPRESSION") {
				t.Errorf("statement carries a compression clause on %s:\n%s", tc.name, stmt)
			}
		})
	}
}

func TestBackupCompressionBindingUsesOfferedIdentityAcrossRelabel(t *testing.T) {
	d := backupForm("AppDB")
	d.fDest.SetValue(`C:\backups\AppDB.bak`)
	d.compressionChoice.SetValues([]int{compressOn, compressOff, compressServerDefault})
	d.ddCompress.Focus(true)
	d.ddCompress.HandleKey(key(tcell.KeyF4))
	d.ddCompress.HandleKey(key(tcell.KeyDown))
	d.compressionDefault = "on"
	d.compressionChoice.RefreshLabels()
	stmt, err := (&gosmo.Server{}).BuildBackupStatement(d.currentOptions())
	if err != nil || !strings.Contains(stmt, "NO_COMPRESSION") {
		t.Fatalf("relabel or reordered options changed the offered compression: %s, %v", stmt, err)
	}
	d.compressionChoice.Select(compressServerDefault)
	if d.ddCompress.Value() != compressDefaultLabel+" (on)" || d.currentOptions().Compression != nil {
		t.Fatal("updated server default label changed its no-clause meaning")
	}
	d.databaseChoice.SetValues([]string{"OtherDB", "AppDB"})
	d.databaseChoice.Select("AppDB")
	d.setDatabaseItems([]string{"FirstDB", "OtherDB"})
	if d.currentOptions().Database != "AppDB" {
		t.Fatal("a missing offered database silently retargeted the backup")
	}
}
