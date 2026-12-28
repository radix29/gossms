package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/radix29/tuikit/propsheet"
)

// Database Properties > General has only two editable rows, and both are
// server-scoped writes against the database as a whole: ALTER AUTHORIZATION,
// which hands the database to another principal, and SET RECOVERY, which on
// the way to SIMPLE breaks the log backup chain — the change that quietly
// costs point-in-time recovery until the next full backup.
//
// The Owner row is also one of the propsheet.SelectPreserving dropdowns: an owner the
// login list does not contain is shown as a stand-in, and the write is gated
// on ChangedTo so the stand-in itself can never be sent as a principal name.

const genDatabase = "appdb"

// databaseGeneralResponses scripts the six reads the page runs. The owner
// (appwriter) is deliberately neither the first login nor the last.
func databaseGeneralResponses(owner string) []fakeResponse {
	return []fakeResponse{
		dbByNameResp(genDatabase, 5),
		{match: "AS total_mb", db: genDatabase, cols: 5, rows: [][]driver.Value{
			{12.0, 8.0, 4.0, 3.0, 2.0},
		}},
		{match: "page_verify_option_desc", cols: 35, rows: [][]driver.Value{{
			owner, "CHECKSUM", "MULTI_USER", "NONE", false, "OFF",
			false, false, true,
			true, false,
			false, true, true,
			true, true, true,
			false, true, false,
			false, false,
			false, false, false,
			"OFF", "",
			false, false, false, false, "DISABLED", int64(60), false, false,
		}}},
		{match: usersListRead, db: genDatabase, cols: 11, rows: userListRows(
			[]driver.Value{"appreader", int64(5), "SQL_USER", "dbo", time.Time{}, time.Time{}, "INSTANCE"},
		)},
		{match: "msdb.dbo.backupset", cols: 12, rows: nil},
		loginListResponse(),
	}
}

func loadDatabaseGeneral(t *testing.T, owner string) (*gFake, propApply, *propsheet.Form) {
	t.Helper()
	sc, inst := newGConn(t, databaseGeneralResponses(owner)...)
	form, apply := loadPageG(t, pageDatabaseGeneral(sc, genDatabase), inst)
	return inst, apply, form
}

// TestDatabaseGeneralOwnerChangeNamesTheDatabaseAndThePrincipal. ALTER
// AUTHORIZATION hands over CONTROL of the database; naming the wrong one of
// the two identifiers gives it away to somebody else, and neither mistake
// shows on the page that made it.
func TestDatabaseGeneralOwnerChangeNamesTheDatabaseAndThePrincipal(t *testing.T) {
	inst, apply, form := loadDatabaseGeneral(t, "appuser")

	editSelect(t, form, "Owner", "otheruser")

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "ALTER AUTHORIZATION ON DATABASE::[appdb] TO [otheruser]")
}

// TestDatabaseGeneralRecoveryModelWritesTheKeyword insists the model sent is
// the one the row is showing. The dropdown's items are the T-SQL keywords
// themselves, so there is no separate label table to fall out of step — what
// this catches is the write reading the wrong row, which on the way to SIMPLE
// breaks the log backup chain and costs point-in-time recovery until the next
// full backup.
func TestDatabaseGeneralRecoveryModelWritesTheKeyword(t *testing.T) {
	for _, model := range []string{"SIMPLE", "BULK_LOGGED"} {
		t.Run(model, func(t *testing.T) {
			inst, apply, form := loadDatabaseGeneral(t, "appuser")

			editSelect(t, form, "Recovery model", model)

			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}
			assertOneStatement(t, inst, "ALTER DATABASE [appdb] SET RECOVERY "+model)
		})
	}
}

// TestDatabaseGeneralChangesTheOwnerLast. A login that may alter the database
// only because it owns it may not once it has given it away (Msg 5011).
func TestDatabaseGeneralChangesTheOwnerLast(t *testing.T) {
	inst, apply, form := loadDatabaseGeneral(t, "appuser")

	editSelect(t, form, "Owner", "otheruser")
	editSelect(t, form, "Recovery model", "SIMPLE")

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	stmts := inst.Statements()
	if len(stmts) != 2 || !strings.Contains(stmts[0], "SET RECOVERY SIMPLE") ||
		!strings.Contains(stmts[1], "ALTER AUTHORIZATION ON DATABASE::[appdb] TO [otheruser]") {
		t.Errorf("want the recovery model, then the owner, got:\n%s", strings.Join(stmts, "\n"))
	}
}

// TestDatabaseGeneralKeepsAnOwnerTheLoginListDoesNotHave. An owner with no
// matching login — a Windows principal removed from AD, an msdb restored from
// another instance — must not be reported as one of the logins that *is*
// listed, and above all must not be written back. The stand-in is what the row
// shows instead, and ChangedTo is what keeps it out of the statement.
func TestDatabaseGeneralKeepsAnOwnerTheLoginListDoesNotHave(t *testing.T) {
	inst, apply, form := loadDatabaseGeneral(t, "OLDDOMAIN\\dba")

	if got := selectRow(t, form, "Owner").Value(); got != "OLDDOMAIN\\dba" {
		t.Errorf("Owner shows %q, want the real owner the server reported", got)
	}

	// Applying an untouched page must not write the stand-in — or anything.
	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Errorf("an untouched page wrote:\n%s", strings.Join(stmts, "\n"))
	}
}

// TestDatabaseGeneralWritesNothingWhenUntouched.
func TestDatabaseGeneralWritesNothingWhenUntouched(t *testing.T) {
	inst, apply, _ := loadDatabaseGeneral(t, "appuser")

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Errorf("an untouched page wrote:\n%s", strings.Join(stmts, "\n"))
	}
}

func TestDatabaseGeneralFabricShowsUnavailableValuesAsNA(t *testing.T) {
	for _, tc := range []struct {
		name                                string
		fabric, missingSpace, missingBackup bool
		zeroSpace                           bool
	}{
		{"SQL Server success", false, false, false, false},
		{"Fabric success", true, false, false, false},
		{"Fabric zero space", true, false, false, true},
		{"Fabric missing space", true, true, false, false},
		{"Fabric missing backups", true, false, true, false},
		{"Fabric missing both", true, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			responses := databaseGeneralResponses("appuser")
			for i := range responses {
				switch responses[i].match {
				case "AS total_mb":
					if tc.zeroSpace {
						responses[i].rows = [][]driver.Value{{0.0, 0.0, 0.0, 0.0, 0.0}}
					}
					if tc.missingSpace {
						responses[i].err = errors.New("FILEPROPERTY is not supported on Fabric DW")
					}
				case "msdb.dbo.backupset":
					if tc.missingBackup {
						responses[i].err = errors.New("msdb is not supported on Fabric DW")
					}
				}
			}
			sc, inst := newGConnFabric(t, tc.fabric, responses...)
			form, apply := loadPageG(t, pageDatabaseGeneral(sc, genDatabase), inst)
			wantSize, wantAvailable, wantBackup := "12.00", "3.00", "Never"
			if tc.zeroSpace {
				wantSize, wantAvailable = "0.00", "0.00"
			}
			if tc.missingSpace {
				wantSize, wantAvailable = "n/a", "n/a"
			}
			if tc.missingBackup {
				wantBackup = "n/a"
			}
			for label, want := range map[string]string{
				"Size (MB)":                wantSize,
				"Space available (MB)":     wantAvailable,
				"Name":                     genDatabase,
				"Page verify":              "CHECKSUM",
				"Last database backup":     wantBackup,
				"Last differential backup": wantBackup,
				"Last log backup":          wantBackup,
			} {
				if got := staticValue(t, form, label); got != want {
					t.Errorf("%s = %q, want %q", label, got, want)
				}
			}
			if got := selectRow(t, form, "Owner").Value(); got != "appuser" {
				t.Errorf("Owner = %q, want appuser", got)
			}
			if err := apply(context.Background()); err != nil {
				t.Fatal(err)
			}
			if stmts := inst.Statements(); len(stmts) != 0 {
				t.Errorf("untouched page wrote %v", stmts)
			}
		})
	}
}

func TestDatabaseGeneralDoesNotHideOtherReadErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fabric bool
		match  string
	}{
		{"SQL Server space error", false, "AS total_mb"},
		{"SQL Server history error", false, "msdb.dbo.backupset"},
		{"Fabric options error", true, "page_verify_option_desc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := errors.New("permission denied")
			responses := databaseGeneralResponses("appuser")
			for i := range responses {
				if responses[i].match == tc.match {
					responses[i].err = want
				}
			}
			sc, _ := newGConnFabric(t, tc.fabric, responses...)
			_, _, err := pageDatabaseGeneral(sc, genDatabase).load(context.Background())
			if !errors.Is(err, want) {
				t.Fatalf("load error = %v, want %v", err, want)
			}
		})
	}
}

func TestDatabaseGeneralPropagatesMetadataFailures(t *testing.T) {
	for _, match := range []string{"AS total_mb", "msdb.dbo.backupset"} {
		for _, cause := range []error{
			context.Canceled, context.DeadlineExceeded, io.EOF, driver.ErrBadConn,
			&net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset")},
		} {
			t.Run(fmt.Sprintf("%s/%v", match, cause), func(t *testing.T) {
				responses := databaseGeneralResponses("appuser")
				for i := range responses {
					if responses[i].match == match {
						responses[i].err = fmt.Errorf("nested metadata read: %w", cause)
					}
				}
				sc, _ := newGConnFabric(t, true, responses...)
				form, apply, err := pageDatabaseGeneral(sc, genDatabase).load(context.Background())
				if !errors.Is(err, cause) || form != nil || apply != nil {
					t.Fatalf("load returned form=%v apply=%v error=%v, want only %v", form != nil, apply != nil, err, cause)
				}
			})
		}
	}
}

func TestFabricPropertyFallbackRejectsInactiveContexts(t *testing.T) {
	for _, state := range []string{"live", "canceled", "deadline", "closed server"} {
		t.Run(state, func(t *testing.T) {
			sc, _ := newGConnFabric(t, true)
			ctx := t.Context()
			switch state {
			case "canceled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "deadline":
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, time.Unix(1, 0))
				defer cancel()
			case "closed server":
				sc.Close()
				if sc.Server.Context().Err() == nil {
					t.Fatal("server context is still live after Close")
				}
			}
			if got, want := fabricPropertyUnavailable(ctx, sc, errors.New("metadata unavailable")), state == "live"; got != want {
				t.Errorf("fallback allowed = %v, want %v", got, want)
			}
		})
	}
}
