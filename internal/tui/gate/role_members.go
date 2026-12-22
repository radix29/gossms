package gate

import "github.com/radix29/gosmo"

// role_members.go answers, per role, whether the connected login may change who
// is in it. Page-level rights cannot: ALTER ANY [SERVER] ROLE reaches no fixed
// role, and a DENY sits on one role. Probed on majors 13, 14 and 17 (2026-12-22,
// identical; every refusal Msg 15151); the table is in docs/decisions.md
// § Permission gating. HAS_PERMS_BY_NAME(role, ..., 'ALTER') is no substitute:
// it reads 1 on fixed roles the server refuses.

// dbOwnerMember is membership in db_owner itself, not a permission it carries:
// CONTROL on the database, and CONTROL SERVER, are refused a fixed role.
func dbOwnerMember(dbName string) Right {
	return Right{Name: "db_owner", Role: "db_owner", Membership: true, InDB: dbName}
}

// MayChangeServerRoleMembers reports whether ALTER SERVER ROLE r ADD/DROP MEMBER
// may be offered. A fixed role takes membership in that role (or sysadmin); any
// other takes ALTER on it. public's membership cannot be changed by anyone (Msg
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
	return RightsAllow(server, nil, "", "", r.Name, AlterAnyServerRoleMembers)
}

// MayChangeDatabaseRoleMembers reports whether ALTER ROLE r ADD/DROP MEMBER may
// be offered. A fixed role takes db_owner; any other takes ALTER on it. db_owner
// is asked on its own, first: its members change a role they carry a DENY on,
// which in one set with AlterAnyDBRoleMembers the DENY would withhold.
func MayChangeDatabaseRoleMembers(server *gosmo.Capabilities, caps *gosmo.DatabaseCapabilities, dbName string, r *gosmo.DatabaseRole) bool {
	dbCaps := func(string) *gosmo.DatabaseCapabilities { return caps }
	if RightsAllow(server, dbCaps, dbName, "", r.Name, dbOwnerMember(dbName)) {
		return true
	}
	return !r.IsFixedRole && RightsAllow(server, dbCaps, dbName, "", r.Name, AlterAnyDBRoleMembers)
}
