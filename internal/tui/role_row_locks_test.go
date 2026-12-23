package tui

import (
	"context"
	"database/sql/driver"
	"slices"
	"strings"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/propsheet"
)

// lockedRoles is the roles whose row on form's toggle grid is locked. It also
// checks that a locked row refuses the toggle, so a lock that only draws fails.
func lockedRoles(t *testing.T, form *propsheet.Form) []string {
	t.Helper()
	tg := toggleGrid(t, form)
	var out []string
	for i, row := range tg.Text() {
		if !tg.RowReadOnly(i) {
			continue
		}
		out = append(out, row[0])
		tg.Toggle(i, 0)
		if tg.Dirty() {
			t.Fatalf("the locked row %q was toggled", row[0])
		}
	}
	return out
}

func hasNote(form *propsheet.Form, text string) bool {
	return slices.ContainsFunc(form.Rows(), func(r propsheet.Row) bool {
		n, ok := r.(*propsheet.NoteRow)
		return ok && n.Text() == text
	})
}

// roleLockResponses scripts the capability probe ahead of the role listings. The two
// role maps are what IS_SRVROLEMEMBER and IS_ROLEMEMBER answer.
func roleLockResponses(srvRoles map[string]int64, dbRolesIn ...string) []fakeResponse {
	caps := capabilityResponsesWithRoles(true, []string{"ALTER ANY SERVER ROLE"}, nil, dbRolesIn, []string{"db_accessadmin"})
	for i, r := range caps {
		switch r.match {
		case "IS_SRVROLEMEMBER":
			for n, v := range srvRoles {
				r.rows = append(r.rows, []driver.Value{"R", n, v})
			}
		case "IS_ROLEMEMBER":
			r.rows = append(r.rows, []driver.Value{"P", "ALTER ANY ROLE", int64(1)})
		}
		caps[i] = r
	}
	return append(append(caps, noServerPermissions()), membershipResponses()...)
}

func TestLoginServerRolesLocksTheRolesTheLoginMayNotChange(t *testing.T) {
	login := "appuser"
	for _, tc := range []struct {
		name     string
		roles    map[string]int64
		want     []string
		wantNote bool
	}{
		{"ALTER ANY SERVER ROLE and securityadmin", map[string]int64{"sysadmin": 0, "securityadmin": 1},
			[]string{"public", "sysadmin"}, true},
		{"sysadmin", map[string]int64{"sysadmin": 1, "securityadmin": 0}, []string{"public"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, inst := newGConn(t, roleLockResponses(tc.roles)...)
			sc.ProbeCapabilities(sc.Server.Context())
			form, apply := loadPageG(t, pageLoginServerRoles(sc, &login), inst)
			if got := lockedRoles(t, form); !slices.Equal(got, tc.want) {
				t.Errorf("locked %q, want %q", got, tc.want)
			}
			if got := hasNote(form, serverRolesLockedNote); got != tc.wantNote {
				t.Errorf("note shown = %v, want %v", got, tc.wantNote)
			}
			// public reads as held, and holding it is not an edit to write.
			if tg := toggleGrid(t, form); tg.Text()[0][0] != "public" || !tg.Values()[0][0] {
				t.Errorf("public does not show as a membership: %q %v", tg.Text()[0], tg.Values()[0])
			}
			toggleByName(t, toggleGrid(t, form), "securityadmin", 0)
			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}
			assertOneStatement(t, inst, "ALTER SERVER ROLE [securityadmin] ADD MEMBER [appuser]")
		})
	}
}

func TestUserMembershipLocksTheRolesTheLoginMayNotChange(t *testing.T) {
	user := "alice"
	for _, tc := range []struct {
		name  string
		roles []string
		want  []string
	}{
		{"ALTER ANY ROLE", nil, []string{"db_owner", "db_datawriter"}},
		{"db_owner", []string{"db_owner"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, inst := newGConn(t, roleLockResponses(nil, tc.roles...)...)
			form, _ := loadPageG(t, pageUserMembership(sc, "appdb", &user), inst)
			if got := lockedRoles(t, form); !slices.Equal(got, tc.want) {
				t.Errorf("locked %q, want %q", got, tc.want)
			}
			if got := hasNote(form, databaseRolesLockedNote); got != (tc.want != nil) {
				t.Errorf("note shown = %v, want %v", got, tc.want != nil)
			}
		})
	}
}

// roleOwnerResponses is a login with no server- or database-wide right over
// roles: it is in processadmin, and holds ALTER on the roles called mine alone.
func roleOwnerResponses() []fakeResponse {
	caps := capabilityResponses(true, nil, []string{"ALTER ANY SERVER ROLE"}, nil, []string{"ALTER ANY ROLE"})
	for i, r := range caps {
		switch r.match {
		case "IS_SRVROLEMEMBER":
			r.rows = append(r.rows,
				[]driver.Value{"R", "sysadmin", int64(0)}, []driver.Value{"R", "processadmin", int64(1)},
				[]driver.Value{"L:ALTER", "mine", int64(1)}, []driver.Value{"L:ALTER", "theirs", int64(0)})
		case "IS_ROLEMEMBER":
			r.rows = append(r.rows, []driver.Value{"R", "db_owner", int64(0)},
				[]driver.Value{"K:ALTER", gosmo.DatabaseSecurableKey(gosmo.DatabaseSecurableRole, "", "mine"), int64(1)},
				[]driver.Value{"K:ALTER", gosmo.DatabaseSecurableKey(gosmo.DatabaseSecurableRole, "", "theirs"), int64(0)})
		}
		caps[i] = r
	}
	// The by-name reads go ahead of the listings, whose match they contain.
	var byName []fakeResponse
	srv := fakeResponse{match: "FROM sys.server_principals r", cols: 7}
	for i, n := range []string{"public", "sysadmin", "processadmin", "mine", "theirs"} {
		srv.rows = append(srv.rows, []driver.Value{n, int64(i), i == 1 || i == 2, "sa", nil, principalEpoch, principalEpoch})
		byName = append(byName, fakeResponse{match: "\tWHERE r.type = 'R' AND r.name = @p1", arg: n, cols: 8, rows: [][]driver.Value{
			{n, int64(i), i == 1 || i == 2, "sa", nil, principalEpoch, principalEpoch, nil}}})
	}
	dbRoles := fakeResponse{match: "r.type = 'R'", db: "appdb", cols: 5}
	for i, n := range []string{"public", "db_owner", "mine", "theirs"} {
		dbRoles.rows = append(dbRoles.rows, []driver.Value{n, int64(i), i == 1, "dbo", nil})
		byName = append(byName, fakeResponse{match: "WHERE  r.type = 'R' AND r.name = @p1", arg: n, cols: 8, rows: [][]driver.Value{
			{n, int64(i), i == 1, "dbo", nil, principalEpoch, principalEpoch, nil}}})
	}
	return slices.Concat(caps, []fakeResponse{noServerPermissions()}, byName, []fakeResponse{srv, dbRoles}, membershipResponses())
}

// A member of one fixed role, and the owner of one role, hold no wide right and
// may still change that role: the page is theirs to edit, row by row.
func TestRoleGridsStayEditableForOneRole(t *testing.T) {
	sc, inst := newGConn(t, roleOwnerResponses()...)
	sc.ProbeCapabilities(sc.Server.Context())
	for _, tc := range []struct {
		pages []propPage
		title string
		want  []string
	}{
		{loginPropPages(nil, sc, "appuser"), "Server Roles", []string{"public", "sysadmin", "theirs"}},
		{userPropPages(nil, sc, "appdb", "alice"), "Membership", []string{"db_owner", "theirs"}},
	} {
		page := tc.pages[slices.IndexFunc(tc.pages, func(p propPage) bool { return p.title == tc.title })]
		if got := pageReadOnlyReason(t.Context(), sc, page); got != "" {
			t.Errorf("%s is read-only: %q", tc.title, got)
		}
		form, _ := loadPageG(t, page, inst)
		if got := lockedRoles(t, form); !slices.Equal(got, tc.want) {
			t.Errorf("%s locked %q, want %q", tc.title, got, tc.want)
		}
	}
}

// Role Properties > Members edits one role, so the whole page answers for it.
func TestRoleMembersPagesAskAboutTheirRole(t *testing.T) {
	sc, _ := newGConn(t, roleOwnerResponses()...)
	sc.ProbeCapabilities(sc.Server.Context())
	members := func(pages []propPage) propPage {
		return pages[slices.IndexFunc(pages, func(p propPage) bool { return p.title == "Members" })]
	}
	for _, tc := range []struct {
		scope, role string
		want        string
	}{
		{"server", "mine", ""},
		{"server", "processadmin", ""},
		{"server", "theirs", "Requires ALTER on the role, or ALTER ANY SERVER ROLE (sysadmin)."},
		{"server", "sysadmin", "Requires membership of sysadmin."},
		{"database", "mine", ""},
		{"database", "theirs", "Requires ALTER on the role, or ALTER ANY ROLE (db_securityadmin)."},
		{"database", "db_owner", "Requires membership of db_owner."},
	} {
		page := members(serverRolePropPages(sc, tc.role))
		if tc.scope == "database" {
			page = members(rolePropPages(nil, sc, "appdb", tc.role))
		}
		want := tc.want
		if want != "" {
			want = readOnlyBannerPrefix + want
		}
		if got := pageReadOnlyReason(t.Context(), sc, page); got != want {
			t.Errorf("%s role %s: %q, want %q", tc.scope, tc.role, got, want)
		}
	}
}

// An unprobed connection knows nothing, so nothing but public is locked.
func TestAnUnprobedConnectionLocksNoRoleRow(t *testing.T) {
	login := "appuser"
	sc, inst := newGConn(t, append(membershipResponses(), noServerPermissions())...)
	form, _ := loadPageG(t, pageLoginServerRoles(sc, &login), inst)
	if got := lockedRoles(t, form); !slices.Equal(got, []string{"public"}) {
		t.Errorf("locked %q, want public alone", got)
	}
}

// newPrincipalResponses scripts what the New Login and New User prefetches read
// beyond the roles and the capability probe.
func newPrincipalResponses() []fakeResponse {
	return append([]fakeResponse{
		{match: "FROM sys.databases", cols: 11, rows: [][]driver.Value{csDatabaseRow("appdb").rows[0]}},
		{match: "FROM   sys.certificates", cols: 8},
		{match: "FROM   sys.asymmetric_keys", cols: 10},
		{match: "FROM sys.syslanguages", cols: 3, rows: [][]driver.Value{{int64(0), "us_english", "English"}}},
		{match: "d.page_verify_option_desc", cols: 35},
	}, databaseSchemaResponses()...)
}

// A refusal here would arrive after CREATE LOGIN ran. Both go through the real
// prefetch, so one that stops reading the rights fails too.
func TestNewLoginLocksTheRolesTheLoginMayNotChange(t *testing.T) {
	for _, tc := range []struct {
		name             string
		srvRoles         map[string]int64
		dbRoles          []string
		wantSrv, wantMap []string
	}{
		{"ALTER ANY [SERVER] ROLE and securityadmin", map[string]int64{"sysadmin": 0, "securityadmin": 1}, nil,
			[]string{"sysadmin"}, []string{"db_owner", "db_datawriter"}},
		{"sysadmin and db_owner", map[string]int64{"sysadmin": 1, "securityadmin": 0}, []string{"db_owner"}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, _ := newGConn(t, append(roleLockResponses(tc.srvRoles, tc.dbRoles...), newPrincipalResponses()...)...)
			sc.ProbeCapabilities(sc.Server.Context())
			pf, err := fetchNewLoginPrefetch(context.Background(), sc)
			if err != nil {
				t.Fatalf("prefetch: %v", err)
			}
			if len(pf.dbRoles) != 1 {
				t.Fatalf("prefetch holds %d databases, want appdb alone", len(pf.dbRoles))
			}
			name := func() string { return "newlogin" }
			roles, _ := buildNewLoginServerRolesPage(sc, pf, name)
			if got := lockedRoles(t, roles); !slices.Equal(got, tc.wantSrv) {
				t.Errorf("Server Roles locked %q, want %q", got, tc.wantSrv)
			}
			if got := hasNote(roles, serverRolesLockedNote); got != (tc.wantSrv != nil) {
				t.Errorf("Server Roles note shown = %v", got)
			}
			mapping, _ := buildNewLoginUserMappingPage(sc, pf, name)
			if got := lockedRoles(t, mapping); !slices.Equal(got, tc.wantMap) {
				t.Errorf("User Mapping locked %q, want %q", got, tc.wantMap)
			}
			if got := hasNote(mapping, databaseRolesLockedNote); got != (tc.wantMap != nil) {
				t.Errorf("User Mapping note shown = %v", got)
			}
		})
	}
}

func TestNewUserLocksTheRolesTheLoginMayNotChange(t *testing.T) {
	for _, tc := range []struct {
		name  string
		roles []string
		want  []string
	}{
		{"ALTER ANY ROLE", nil, []string{"db_owner", "db_datawriter"}},
		{"db_owner", []string{"db_owner"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, inst := newGConn(t, append(roleLockResponses(nil, tc.roles...), newPrincipalResponses()...)...)
			pf, err := fetchNewUserPrefetch(context.Background(), sc, "appdb")
			if err != nil {
				t.Fatalf("prefetch: %v", err)
			}
			form, apply := buildNewUserMembershipPage(sc, "appdb", pf, func() string { return "newuser" })
			if got := lockedRoles(t, form); !slices.Equal(got, tc.want) {
				t.Errorf("locked %q, want %q", got, tc.want)
			}
			if got := hasNote(form, databaseRolesLockedNote); got != (tc.want != nil) {
				t.Errorf("note shown = %v, want %v", got, tc.want != nil)
			}
			toggleByName(t, toggleGrid(t, form), "salesrole", 0)
			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}
			assertOneStatement(t, inst, "ALTER ROLE [salesrole] ADD MEMBER [newuser]")
		})
	}
}

// A refusal here would arrive after CREATE USER ran, leaving the mapping half
// applied.
func TestLoginUserMappingLocksTheRolesTheLoginMayNotChange(t *testing.T) {
	login := "appuser"
	for _, tc := range []struct {
		name  string
		roles []string
		want  []string
	}{
		{"ALTER ANY ROLE", nil, []string{"db_owner", "db_datawriter"}},
		{"db_owner", []string{"db_owner"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, inst := newGConn(t, slices.Concat(
				[]fakeResponse{
					{match: "EXEC @proc @q", cols: 5}, // mapped nowhere
					// The read ADD MEMBER makes of the user just created.
					{match: "sp.sid = dp.sid", arg: "appuser", cols: 11, rows: [][]driver.Value{
						{"appuser", int64(7), "SQL_USER", "dbo", principalEpoch, principalEpoch, "INSTANCE", []byte{1}, "appuser", false, nil}}},
				},
				roleLockResponses(nil, tc.roles...), newPrincipalResponses())...)
			form, apply := loadPageG(t, pageLoginUserMapping(sc, &login), inst)
			if got := lockedRoles(t, form); !slices.Equal(got, tc.want) {
				t.Errorf("locked %q, want %q", got, tc.want)
			}
			if got := hasNote(form, databaseRolesLockedNote); got != (tc.want != nil) {
				t.Errorf("note shown = %v, want %v", got, tc.want != nil)
			}
			activateGridCell(t, plainGrid(t, form), mapDatabaseCol, "appdb", mapCheckCol)
			// Ticking Map redraws the grid and may reload the role rows.
			if got := lockedRoles(t, form); !slices.Equal(got, tc.want) {
				t.Errorf("after ticking Map, locked %q, want %q", got, tc.want)
			}
			toggleByName(t, toggleGrid(t, form), "salesrole", 0)
			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}
			stmts := inst.StatementsIn("appdb")
			if len(stmts) != 2 || !strings.Contains(stmts[0], "CREATE USER [appuser]") ||
				!strings.Contains(stmts[1], "ALTER ROLE [salesrole] ADD MEMBER [appuser]") {
				t.Errorf("want CREATE USER then ADD MEMBER in appdb, got:\n%s", strings.Join(stmts, "\n"))
			}
		})
	}
}
