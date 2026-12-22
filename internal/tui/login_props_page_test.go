package tui

import (
	"context"
	"database/sql/driver"
	"github.com/radix29/gosmo/gosmotest"
	"strings"
	"testing"
	"time"

	"github.com/radix29/gosmo"
)

// loginResponses scripts an enabled SQL login with no CONNECT SQL permission
// entry of its own and no active sessions — the four reads the Status page
// makes, plus the server-role list the Server Roles page needs.
func loginResponses() []fakeResponse {
	return []fakeResponse{
		{match: "type IN ('S','U','G','E','X','C','K') AND sp.name", cols: 10, rows: [][]driver.Value{{
			"appuser", []byte{0x01, 0x02}, "SQL_LOGIN", false, "master", time.Now(), time.Now(), "us_english", true, false,
		}}},
		{match: "LOGINPROPERTY(@p1, 'IsLocked')", cols: 12, rows: [][]driver.Value{{
			int64(0), int64(0), int64(0), true, false,
			time.Now(), nil, int64(0), nil, "us_english", "", "",
		}}},
		{match: "sys.dm_exec_sessions s", cols: 29, rows: nil},
	}
}

// TestLoginStatusConnectPermissionWritesTheStateItShows is the three-way
// index-to-statement table on this page, and the reason it is worth pinning
// by name: Grant, Deny and Default are three *different* verbs on the same
// permission, the row records only an index, and apply switches on that index.
// Swapping two arms leaves the page working in the UI while a Deny grants.
//
// DENY on CONNECT SQL is also how a login is locked out without being
// disabled, so getting it backwards is the kind of mistake that is noticed by
// the person who can no longer connect.
func TestLoginStatusConnectPermissionWritesTheStateItShows(t *testing.T) {
	for _, tc := range []struct{ loaded, option, want string }{
		{"", "Grant", "GRANT CONNECT SQL TO [appuser]"},
		{"", "Deny", "DENY CONNECT SQL TO [appuser]"},
		// REVOKE takes FROM, not TO — a difference gosmo owns, restated here
		// only so the three arms are compared against real statements. The
		// login loads granted, so Default is a real change from what it has.
		{"GRANT", "Default", "REVOKE CONNECT SQL FROM [appuser]"},
	} {
		t.Run(tc.option, func(t *testing.T) {
			resp := loginResponses()
			resp[1].rows[0][11] = tc.loaded
			name := "appuser"
			sc, inst := newGConn(t, resp...)
			form, apply := loadPageG(t, pageLoginStatus(sc, &name), inst)

			editRadio(t, form, "Permission to connect to database engine", tc.option)

			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}
			stmts := inst.Statements()
			if len(stmts) != 1 {
				t.Fatalf("want exactly one statement, got %d: %q", len(stmts), stmts)
			}
			// gosmo prefixes every server-scoped grant with USE master, which
			// SQL Server requires; the verb is what this test is about.
			if !strings.Contains(stmts[0], tc.want) {
				t.Errorf("%q wrote:\n%s\nwant it to contain: %s", tc.option, stmts[0], tc.want)
			}
		})
	}
}

// A login granted CONNECT SQL WITH GRANT OPTION shows as "Grant" (the page
// has no fourth choice). Moving it to Deny or Default must carry CASCADE —
// SQL Server refuses either without it (Msg 4611). And "Grant" there stands
// for the state the login has, not a plain GRANT: read as GRANT it would turn
// into REVOKE GRANT OPTION FOR, quietly taking away a right the user never saw.
func TestLoginStatusConnectPermissionFromGrantWithGrantOption(t *testing.T) {
	const connectLabel = "Permission to connect to database engine"
	for _, tc := range []struct{ option, want string }{
		{"Deny", "DENY CONNECT SQL TO [appuser] CASCADE"},
		{"Default", "REVOKE CONNECT SQL FROM [appuser] CASCADE"},
	} {
		t.Run(tc.option, func(t *testing.T) {
			resp := loginResponses()
			resp[1].rows[0][11] = "GRANT_WITH_GRANT_OPTION"
			name := "appuser"
			sc, inst := newGConn(t, resp...)
			form, apply := loadPageG(t, pageLoginStatus(sc, &name), inst)

			editRadio(t, form, connectLabel, tc.option)

			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}
			stmts := inst.Statements()
			if len(stmts) != 1 {
				t.Fatalf("want exactly one statement, got %d: %q", len(stmts), stmts)
			}
			if !strings.Contains(stmts[0], tc.want) {
				t.Errorf("%q wrote:\n%s\nwant it to contain: %s", tc.option, stmts[0], tc.want)
			}
		})
	}
	if got := connectPermissionState(permStateGrantWith, 0); got != permStateGrantWith {
		t.Errorf("Grant over a grant WITH GRANT OPTION reads as %q, want it unchanged", got)
	}
}

// TestLoginStatusEnableAndDisable pins the other two-arm switch on the page.
// Disabling a login is the most direct thing this dialog can do to lock
// somebody out, and Enabled/Disabled is an index pair like every other.
func TestLoginStatusEnableAndDisable(t *testing.T) {
	for _, tc := range []struct{ option, want string }{
		{"Disabled", "ALTER LOGIN [appuser] DISABLE"},
		{"Enabled", "ALTER LOGIN [appuser] ENABLE"},
	} {
		t.Run(tc.option, func(t *testing.T) {
			name := "appuser"
			sc, inst := newGConn(t, loginResponses()...)
			form, apply := loadPageG(t, pageLoginStatus(sc, &name), inst)

			// The scripted login is enabled, so selecting Enabled is not a
			// change — set the row the other way first, without dirtying it,
			// so the edit under test is a real one in both directions.
			if tc.option == "Enabled" {
				radioRow(t, form, "Login").SetSelected(1)
			}
			editRadio(t, form, "Login", tc.option)

			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}
			stmts := inst.Statements()
			if len(stmts) != 1 {
				t.Fatalf("want exactly one statement, got %d: %q", len(stmts), stmts)
			}
			if stmts[0] != tc.want {
				t.Errorf("got:  %s\nwant: %s", stmts[0], tc.want)
			}
		})
	}
}

// TestLoginStatusWritesNothingWhenUntouched: the page has two editable rows
// and opening it must not touch either. A page that revoked CONNECT SQL just
// for being opened would lock out every login an admin inspected.
func TestLoginStatusWritesNothingWhenUntouched(t *testing.T) {
	name := "appuser"
	sc, inst := newGConn(t, loginResponses()...)
	_, apply := loadPageG(t, pageLoginStatus(sc, &name), inst)

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Errorf("an untouched Status page wrote %d statements: %q", len(stmts), stmts)
	}
}

// TestLoginStatusReadsTheConnectStateBackAsTheServerReportsIt covers the load
// half of the same table. GRANT_WITH_GRANT_OPTION has to read as Grant: the
// server reports it for a login that can pass the permission on, and falling
// through to the Default arm would show a granted login as unset — and then
// write a REVOKE the moment anything else on the page changed.
func TestLoginStatusReadsTheConnectStateBackAsTheServerReportsIt(t *testing.T) {
	for _, tc := range []struct{ state, want string }{
		{"GRANT", "Grant"},
		{"GRANT_WITH_GRANT_OPTION", "Grant"},
		{"DENY", "Deny"},
		{"", "Default"},
	} {
		t.Run(tc.state+"/"+tc.want, func(t *testing.T) {
			resp := loginResponses()
			resp[1].rows[0][11] = tc.state
			name := "appuser"
			sc, inst := newGConn(t, resp...)
			form, _ := loadPageG(t, pageLoginStatus(sc, &name), inst)

			row := radioRow(t, form, "Permission to connect to database engine")
			if got := row.Options()[row.Selected()]; got != tc.want {
				t.Errorf("server state %q showed as %q, want %q", tc.state, got, tc.want)
			}
			if row.Dirty() {
				t.Error("the row is dirty straight out of load: apply would write it unasked")
			}
		})
	}
}

// serverRolesResponse scripts the fixed server roles in the order
// ServerRoles returns them (ORDER BY name), with appuser already a
// member of dbcreator and of nothing else.
func serverRolesResponse() fakeResponse {
	member := func(names ...string) driver.Value {
		if len(names) == 0 {
			return nil
		}
		return jsonNames(names...)
	}
	rows := [][]driver.Value{
		{"bulkadmin", int64(3), true, "sa", member()},
		{"dbcreator", int64(4), true, "sa", member("appuser", "otheruser")},
		{"diskadmin", int64(5), true, "sa", member()},
		{"processadmin", int64(6), true, "sa", member()},
		{"public", int64(2), true, "sa", member()},
		{"securityadmin", int64(7), true, "sa", member()},
		{"serveradmin", int64(8), true, "sa", member()},
		{"setupadmin", int64(9), true, "sa", member()},
		{"sysadmin", int64(10), true, "sa", member("sa")},
	}
	for i := range rows {
		rows[i] = append(rows[i], time.Time{}, time.Time{})
	}
	return fakeResponse{match: "WHERE r.type = 'R'", cols: 7, rows: rows}
}

// TestServerRolesGrantsTheRoleTheRowIsNamedFor is the index-alignment test.
//
// The page builds its grid from ServerRoles's slice and reads it back
// with `for i, v := range rolesGrid.Values()` against `roles[i]` — so the
// checkbox and the role it grants are related by nothing but position. Ticking
// the row labelled sysadmin has to grant *sysadmin*; if the two lists ever
// slip, this dialog hands out unrestricted control of the instance while
// showing the user a tick next to something else. That is why this toggles by
// name and asserts on the role in the statement.
func TestServerRolesGrantsTheRoleTheRowIsNamedFor(t *testing.T) {
	for _, role := range []string{"sysadmin", "securityadmin", "bulkadmin"} {
		t.Run(role, func(t *testing.T) {
			name := "appuser"
			sc, inst := newGConn(t, append(loginResponses(), serverRolesResponse(), noServerPermissions())...)
			form, apply := loadPageG(t, pageLoginServerRoles(sc, &name), inst)

			toggleByName(t, toggleGrid(t, form), role, 0)

			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}
			stmts := inst.Statements()
			if len(stmts) != 1 {
				t.Fatalf("want exactly one statement, got %d: %q", len(stmts), stmts)
			}
			if !strings.Contains(stmts[0], "["+role+"]") {
				t.Errorf("ticking %q wrote:\n%s", role, stmts[0])
			}
			if !strings.Contains(stmts[0], "ADD MEMBER") {
				t.Errorf("ticking a role did not add a member:\n%s", stmts[0])
			}
		})
	}
}

// TestServerRolesUntickingRemovesMembership covers the other direction, on the
// one role the scripted login is actually in. The page decides add-vs-remove
// by comparing against the membership it loaded, so a row that starts ticked
// is the only place that comparison is exercised.
func TestServerRolesUntickingRemovesMembership(t *testing.T) {
	name := "appuser"
	sc, inst := newGConn(t, append(loginResponses(), serverRolesResponse(), noServerPermissions())...)
	form, apply := loadPageG(t, pageLoginServerRoles(sc, &name), inst)

	grid := toggleGrid(t, form)
	// The membership read has to have landed on the right row for the untick
	// to mean anything — a page that showed every role unticked would "pass"
	// a remove test by doing an add.
	for i, row := range grid.Text() {
		if row[0] == "dbcreator" && !grid.Values()[i][0] {
			t.Fatal("dbcreator is not shown as a membership: the members column was not read back onto the row")
		}
	}
	toggleByName(t, grid, "dbcreator", 0)

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	stmts := inst.Statements()
	if len(stmts) != 1 {
		t.Fatalf("want exactly one statement, got %d: %q", len(stmts), stmts)
	}
	if !strings.Contains(stmts[0], "DROP MEMBER") || !strings.Contains(stmts[0], "[dbcreator]") {
		t.Errorf("unticking dbcreator wrote:\n%s", stmts[0])
	}
}

// TestServerRolesMembershipIsNotSubstringMatched: "otheruser" is a member of
// dbcreator and "appuser" is a substring of nothing here, but the members
// column arrives as one comma-joined string, so a membership test done by
// strings.Contains rather than by element would tick roles the login is not
// in — and then silently remove it from them on the next Apply.
func TestServerRolesMembershipIsNotSubstringMatched(t *testing.T) {
	name := "user"
	sc, inst := newGConn(t, append(loginResponses(), serverRolesResponse(), noServerPermissions())...)
	form, _ := loadPageG(t, pageLoginServerRoles(sc, &name), inst)

	grid := toggleGrid(t, form)
	for i, row := range grid.Text() {
		// public holds every login; it is no row of the members column.
		if row[0] != "public" && grid.Values()[i][0] {
			t.Errorf("login %q is shown as a member of %q, but is not one", name, row[0])
		}
	}
}

// TestServerRolesWritesNothingWhenUntouched: nine rows, no edit, no write.
func TestServerRolesWritesNothingWhenUntouched(t *testing.T) {
	name := "appuser"
	sc, inst := newGConn(t, append(loginResponses(), serverRolesResponse(), noServerPermissions())...)
	_, apply := loadPageG(t, pageLoginServerRoles(sc, &name), inst)

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Errorf("an untouched Server Roles page wrote %d statements: %q", len(stmts), stmts)
	}
}

// Every login type but SQL used to read "Windows Authentication" on the
// General page. The Logins folder now lists certificate- and asymmetric-key-
// mapped logins, which are neither.
func TestLoginAuthLabelNamesEachLoginType(t *testing.T) {
	for _, tc := range []struct {
		typ  gosmo.PrincipalType
		want string
	}{
		{"SQL_LOGIN", "SQL Server Authentication"},
		{"WINDOWS_LOGIN", "Windows Authentication"},
		{"WINDOWS_GROUP", "Windows Authentication"},
		{"EXTERNAL_LOGIN", "Microsoft Entra Authentication"},
		{"EXTERNAL_GROUP", "Microsoft Entra Authentication"},
		{"CERTIFICATE_MAPPED_LOGIN", "Mapped to a certificate"},
		{"ASYMMETRIC_KEY_MAPPED_LOGIN", "Mapped to an asymmetric key"},
	} {
		if got := loginAuthLabel(tc.typ); got != tc.want {
			t.Errorf("loginAuthLabel(%q) = %q, want %q", tc.typ, got, tc.want)
		}
	}
	// An unknown type_desc reads as itself rather than as a wrong claim.
	if got := loginAuthLabel("SOMETHING_NEW"); got != "SOMETHING_NEW" {
		t.Errorf("loginAuthLabel of an unknown type = %q", got)
	}
}

// TestLoginStatusCountsSessionsUnderTheServerCollation pins B2: a Windows
// session can report its login in a different case from the one
// sys.server_principals holds, and on a case-insensitive server it is still
// that login's session; on a case-sensitive one it is not.
func TestLoginStatusCountsSessionsUnderTheServerCollation(t *testing.T) {
	session := func(id int64, login string) []driver.Value {
		return []driver.Value{id, login, "host", "app", "master", "sleeping",
			int64(0), int64(0), int64(0), nil, nil, "", "",
			int64(0), int64(0), int64(0), int64(0),
			int64(0), nil, int64(0), "", int64(0), false, true,
			int64(0), int64(0), int64(0), int64(0), int64(0)}
	}
	for _, tc := range []struct{ collation, want string }{
		{"SQL_Latin1_General_CP1_CI_AS", "2"},
		{"Latin1_General_CS_AS", "1"},
	} {
		resp := loginResponses()
		resp[2].rows = [][]driver.Value{session(51, "appuser"), session(52, "APPUSER"), session(53, "other")}
		sc, inst := newGConnWith(t, func(i *gosmotest.Info) { i.Collation = tc.collation }, resp...)
		name := "appuser"
		form, _ := loadPageG(t, pageLoginStatus(sc, &name), inst)
		if got := staticValue(t, form, "Active sessions"); got != tc.want {
			t.Errorf("%s: Active sessions = %s, want %s", tc.collation, got, tc.want)
		}
	}
}

// noServerPermissions answers the server-role page's sys.server_permissions
// read (the role descriptions' permission list) with no entries; a gosmotest
// server fails on an unanswered query.
func noServerPermissions() fakeResponse {
	return fakeResponse{match: "FROM   sys.server_permissions sp", cols: 5}
}
