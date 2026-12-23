package tui

import (
	"context"
	"database/sql/driver"
	"slices"
	"testing"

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
