package gate

import (
	"testing"

	"github.com/radix29/gosmo"
)

// The answers here are the server's, probed on majors 13, 14 and 17 with one
// throwaway principal per case (2026-12-22, identical): see docs/decisions.md
// § Permission gating.
func TestMayChangeServerRoleMembers(t *testing.T) {
	fixed := func(n string) *gosmo.ServerRole { return &gosmo.ServerRole{Name: n, IsFixedRole: true} }
	custom := func(n string) *gosmo.ServerRole { return &gosmo.ServerRole{Name: n} }
	// caps answers for every probed role, as the server does.
	caps := func(anyRole gosmo.CapabilityState, in ...string) *gosmo.Capabilities {
		c := &gosmo.Capabilities{ServerRoles: map[string]bool{},
			ServerPermissions: map[string]gosmo.CapabilityState{"ALTER ANY SERVER ROLE": anyRole}}
		for _, n := range gosmo.ProbedServerRoles {
			c.ServerRoles[n] = false
		}
		for _, n := range in {
			c.ServerRoles[n] = true
		}
		// ALTER on each user-defined role follows the wide right until a case says
		// otherwise.
		c.ServerRolePermissions = map[string]map[string]gosmo.CapabilityState{
			"app": {"ALTER": anyRole}, "other": {"ALTER": anyRole}}
		return c
	}
	alterOn := func(c *gosmo.Capabilities, role string) *gosmo.Capabilities {
		c.ServerRolePermissions[role]["ALTER"] = gosmo.CapabilityGranted
		return c
	}
	// A DENY reads 0 for everyone but a sysadmin.
	denied := func(c *gosmo.Capabilities, role string) *gosmo.Capabilities {
		if !c.IsSysadmin() {
			c.ServerRolePermissions[role]["ALTER"] = gosmo.CapabilityDenied
		}
		c.ExplicitServerPermissions = map[string]map[string]gosmo.CapabilityState{
			gosmo.ServerSecurableKey(gosmo.ServerSecurableServerRole, role): {"ALTER": gosmo.CapabilityDenied}}
		return c
	}
	const yes, no = gosmo.CapabilityGranted, gosmo.CapabilityDenied
	for _, tc := range []struct {
		name string
		caps *gosmo.Capabilities
		role *gosmo.ServerRole
		want bool
	}{
		{"ALTER ANY SERVER ROLE reaches no fixed role", caps(yes), fixed("processadmin"), false},
		{"nor a 2022 one", caps(yes), fixed("##MS_LoginManager##"), false},
		{"but reaches a user-defined one", caps(yes), custom("app"), true},
		{"a member changes its own fixed role", caps(no, "processadmin"), fixed("processadmin"), true},
		{"a member of a 2022 one too", caps(no, "##MS_LoginManager##"), fixed("##MS_LoginManager##"), true},
		{"and no other", caps(yes, "processadmin"), fixed("diskadmin"), false},
		{"securityadmin changes no user-defined role", caps(no, "securityadmin"), custom("app"), false},
		{"the owner of one role, or ALTER on it", alterOn(caps(no), "app"), custom("app"), true},
		{"and no other", alterOn(caps(no), "app"), custom("other"), false},
		{"a role created since the probe", caps(no), custom("new"), true},
		{"DENY on the role", denied(caps(yes), "app"), custom("app"), false},
		{"DENY on another role", denied(caps(yes), "app"), custom("other"), true},
		{"sysadmin, fixed", caps(yes, "sysadmin"), fixed("diskadmin"), true},
		{"sysadmin, past a DENY", denied(caps(yes, "sysadmin"), "app"), custom("app"), true},
		{"public is nobody's to change", caps(yes, "sysadmin"), custom("public"), false},
		{"unprobed, fixed", &gosmo.Capabilities{}, fixed("sysadmin"), true},
		{"unprobed, user-defined", &gosmo.Capabilities{}, custom("app"), true},
		{"a fixed role the probe does not know", caps(yes), fixed("##MS_Future##"), true},
	} {
		if got := MayChangeServerRoleMembers(tc.caps, tc.role); got != tc.want {
			t.Errorf("%s: %s = %v, want %v", tc.name, tc.role.Name, got, tc.want)
		}
		if got := ServerRoleMembersRefusal(tc.caps, tc.role); (got == "") != tc.want {
			t.Errorf("%s: %s refusal = %q, want one: %v", tc.name, tc.role.Name, got, !tc.want)
		}
	}
	for _, tc := range []struct {
		caps *gosmo.Capabilities
		role *gosmo.ServerRole
		want string
	}{
		{caps(yes), fixed("diskadmin"), "Requires membership of diskadmin or sysadmin."},
		{caps(yes), fixed("sysadmin"), "Requires membership of sysadmin."},
		{caps(no), custom("app"), "Requires ALTER on the role, or ALTER ANY SERVER ROLE (sysadmin)."},
		{denied(caps(yes), "app"), custom("app"), "ALTER is denied on server role app."},
		{caps(yes), custom("public"), publicMembersText},
	} {
		if got := ServerRoleMembersRefusal(tc.caps, tc.role); got != tc.want {
			t.Errorf("%s refusal = %q, want %q", tc.role.Name, got, tc.want)
		}
	}
}

func TestMayChangeDatabaseRoleMembers(t *testing.T) {
	fixed := &gosmo.DatabaseRole{Name: "db_datareader", IsFixedRole: true}
	custom := &gosmo.DatabaseRole{Name: "app"}
	caps := func(anyRole gosmo.CapabilityState, deniedRole string, in ...string) *gosmo.DatabaseCapabilities {
		c := &gosmo.DatabaseCapabilities{Accessible: true, Roles: map[string]bool{},
			Permissions: map[string]gosmo.CapabilityState{"ALTER ANY ROLE": anyRole}}
		for _, n := range in {
			c.Roles[n] = true
		}
		app := anyRole
		if deniedRole == "app" {
			app = gosmo.CapabilityDenied
		}
		c.SecurablePermissions = map[string]map[string]gosmo.CapabilityState{
			gosmo.DatabaseSecurableKey(gosmo.DatabaseSecurableRole, "", "app"): {"ALTER": app}}
		if deniedRole != "" {
			c.ExplicitPrincipalPermissions = map[string]map[string]gosmo.CapabilityState{
				deniedRole: {"ALTER": gosmo.CapabilityDenied}}
		}
		return c
	}
	const yes, no = gosmo.CapabilityGranted, gosmo.CapabilityDenied
	owner := caps(no, "")
	owner.SecurablePermissions[gosmo.DatabaseSecurableKey(gosmo.DatabaseSecurableRole, "", "app")]["ALTER"] = yes
	for _, tc := range []struct {
		name                  string
		caps                  *gosmo.DatabaseCapabilities
		wantFixed, wantCustom bool
	}{
		{"ALTER ANY ROLE", caps(yes, ""), false, true},
		{"db_securityadmin", caps(yes, "", "db_securityadmin"), false, true},
		{"a member of the fixed role", caps(yes, "", "db_datareader"), false, true},
		{"DENY on the role", caps(yes, "app"), false, false},
		{"DENY on another role", caps(yes, "other"), false, true},
		{"db_owner", caps(yes, "", "db_owner"), true, true},
		{"db_owner past a DENY on the role", caps(yes, "app", "db_owner"), true, true},
		{"db_owner past a DENY of ALTER ANY ROLE", caps(no, "", "db_owner"), true, true},
		{"nothing", caps(no, ""), false, false},
		{"the owner of the role, or ALTER on it", owner, false, true},
		{"unprobed", &gosmo.DatabaseCapabilities{Accessible: true}, true, true},
	} {
		for _, r := range []struct {
			role *gosmo.DatabaseRole
			want bool
		}{{fixed, tc.wantFixed}, {custom, tc.wantCustom}} {
			if got := MayChangeDatabaseRoleMembers(&gosmo.Capabilities{}, tc.caps, "appdb", r.role); got != r.want {
				t.Errorf("%s: %s = %v, want %v", tc.name, r.role.Name, got, r.want)
			}
			if got := DatabaseRoleMembersRefusal(&gosmo.Capabilities{}, tc.caps, "appdb", r.role); (got == "") != r.want {
				t.Errorf("%s: %s refusal = %q, want one: %v", tc.name, r.role.Name, got, !r.want)
			}
		}
	}
	for _, tc := range []struct {
		caps *gosmo.DatabaseCapabilities
		role *gosmo.DatabaseRole
		want string
	}{
		{caps(yes, ""), fixed, "Requires membership of db_owner."},
		{caps(no, ""), custom, "Requires ALTER on the role, or ALTER ANY ROLE (db_securityadmin)."},
		{caps(yes, "app"), custom, "ALTER is denied on principal app."},
		{caps(yes, "", "db_owner"), &gosmo.DatabaseRole{Name: "public"}, publicMembersText},
	} {
		if got := DatabaseRoleMembersRefusal(&gosmo.Capabilities{}, tc.caps, "appdb", tc.role); got != tc.want {
			t.Errorf("%s refusal = %q, want %q", tc.role.Name, got, tc.want)
		}
	}
}
