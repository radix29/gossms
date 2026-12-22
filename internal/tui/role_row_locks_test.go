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
