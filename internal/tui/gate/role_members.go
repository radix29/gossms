package gate

import (
	"slices"

	"github.com/radix29/gosmo"
)

// role_members.go answers, per role, whether the connected login may change who
// is in it. Page-level rights cannot: ALTER ANY [SERVER] ROLE reaches no fixed
// role, a DENY sits on one role, and ALTER on one role or its ownership shows in
// no wider right. Probed on majors 13, 14 and 17 (2026-12-22 and 23, identical;
// every refusal Msg 15151); the table is in docs/decisions.md § Permission
// gating.
//
// HAS_PERMS_BY_NAME(role, ..., 'ALTER') is the exact answer for a user-defined
// role, db_owner's way past a DENY aside, and the wrong one for a fixed role:
// it reads 1 where the server refuses.

// dbOwnerMember is membership in db_owner itself, not a permission it carries:
// CONTROL on the database, and CONTROL SERVER, are refused a fixed role.
func dbOwnerMember(dbName string) Right {
	return Right{Name: "db_owner", Role: "db_owner", Membership: true, InDB: dbName}
}

// MayChangeServerRoleMembers reports whether ALTER SERVER ROLE r ADD/DROP MEMBER
// may be offered. A fixed role takes membership in that role (or sysadmin); any
// other takes ALTER on it, which one created since the probe is assumed to have:
// its creator owns it, and unknown stays editable. public's membership cannot be changed by anyone (Msg
// 15081), and is_fixed_role is 0 for it.
func MayChangeServerRoleMembers(server *gosmo.Capabilities, r *gosmo.ServerRole) bool {
	switch {
	case r.Name == "public":
		return false
	case r.IsFixedRole:
		// A fixed role newer than gosmo's probe list was never asked about, which
		// InServerRole reads as "not a member"; unknown stays editable.
		if server.Probed() {
			if _, asked := server.ServerRoles[r.Name]; !asked {
				return true
			}
		}
		return RightsAllow(server, nil, "", "", r.Name, Right{Name: r.Name, Role: r.Name, ServerRole: true})
	}
	return server.PermitsOnServerRole(r.Name, "ALTER")
}

// ServerRoleMembersRefusal is why MayChangeServerRoleMembers refuses r, as a
// sentence, or "" when it does not.
func ServerRoleMembersRefusal(server *gosmo.Capabilities, r *gosmo.ServerRole) string {
	switch {
	case MayChangeServerRoleMembers(server, r):
		return ""
	case r.Name == "public":
		return publicMembersText
	case r.IsFixedRole:
		return "Requires membership of " + orList(slices.Compact([]string{r.Name, "sysadmin"})) + "."
	}
	if right, at, denied := ObjectDenial(server, nil, "", "", r.Name, AlterAnyServerRoleMembers); denied {
		return DeniedText(right, at)
	}
	return "Requires ALTER on the role, or " + AlterAnyServerRoleMembers.String() + "."
}

// publicMembersText is public's refusal at both scopes: no right changes it.
const publicMembersText = "Everyone is a member of public, and that cannot be changed."

// MayChangeDatabaseRoleMembers reports whether ALTER ROLE r ADD/DROP MEMBER may
// be offered. A fixed role takes db_owner; any other takes ALTER on it, unknown
// staying editable as at server scope. db_owner is asked first: its members
// change a role whose ALTER reads 0 under a DENY.
func MayChangeDatabaseRoleMembers(server *gosmo.Capabilities, caps *gosmo.DatabaseCapabilities, dbName string, r *gosmo.DatabaseRole) bool {
	if r.Name == "public" {
		return false
	}
	dbCaps := func(string) *gosmo.DatabaseCapabilities { return caps }
	if RightsAllow(server, dbCaps, dbName, "", r.Name, dbOwnerMember(dbName)) {
		return true
	}
	return !r.IsFixedRole && caps.PermitsOnSecurable(gosmo.DatabaseSecurableRole, "", r.Name, "ALTER")
}

// DatabaseRoleMembersRefusal is ServerRoleMembersRefusal for a database role.
func DatabaseRoleMembersRefusal(server *gosmo.Capabilities, caps *gosmo.DatabaseCapabilities, dbName string, r *gosmo.DatabaseRole) string {
	switch {
	case MayChangeDatabaseRoleMembers(server, caps, dbName, r):
		return ""
	case r.Name == "public":
		return publicMembersText
	case r.IsFixedRole:
		return "Requires membership of db_owner."
	}
	dbCaps := func(string) *gosmo.DatabaseCapabilities { return caps }
	if right, at, denied := ObjectDenial(server, dbCaps, dbName, "", r.Name, AlterAnyDBRoleMembers); denied {
		return DeniedText(right, at)
	}
	return "Requires ALTER on the role, or " + AlterAnyDBRoleMembers.String() + "."
}
