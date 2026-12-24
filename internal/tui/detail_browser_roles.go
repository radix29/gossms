package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	dbconn "github.com/radix29/gossms/internal/db"
)

var roleDetailTabs = []string{"General", "Members", "Member of", "Permissions", "Ownership"}

func roleDetailsInfo(node *explorerNode, tab int) string {
	var info string
	switch tab {
	case 1:
		info = "Direct users, groups and roles only; no nested or group expansion.\nMembership shows visible catalog entries, not effective access."
		if node.data.Name == publicRoleName {
			info = "All database users belong to public implicitly, including new users.\nVisible users only; this is not an explicit membership list."
		}
	case 2:
		info = "Roles this role directly belongs to; no nested membership expansion.\nNot members of this role. Catalog visibility applies."
	case 3:
		info = "Explicit database/schema/object/type/certificate/column permissions.\nExcludes fixed-role and inherited rights. Catalog visibility applies."
	case 4:
		info = "Owned schemas and database roles only; not a full object inventory.\nOwnership is not membership or a grant. Catalog visibility applies."
	default:
		info = "SQL database role identity; ownership and membership are separate.\nUse Properties to make changes. Catalog visibility applies."
	}
	return info
}

func roleDetailsResult(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) *detailResult {
	r := &detailResult{}
	d, err := sc.Server.DatabaseByName(ctx, node.data.DBName)
	if err != nil {
		r.err = err
		return r
	}
	name := node.data.Name
	switch node.data.Type {
	case NodeDatabaseRole:
		r.cols = []string{"Property", "Value"}
		role, err := d.RoleByName(ctx, name)
		if err != nil {
			r.err = err
			return r
		}
		sid := "N/A"
		if len(role.SID) > 0 {
			sid = fmt.Sprintf("0x%X", role.SID)
		}
		label, members := "Visible direct members", strconv.Itoa(len(role.Members))
		if role.Name == publicRoleName {
			label, members = "Membership", "All database users (implicit)"
		}
		r.cols, r.rows, r.err = propertyRows(
			"Role name", role.Name, "Database", d.Name, "Role type", roleDetailsType(role.Name, role.IsFixedRole),
			"Owner", orDefault(role.Owner, "N/A (not visible)"), "Principal ID", strconv.Itoa(role.ID),
			"SID", sid, "Created", formatSQLDate(role.CreateDate), "Modified", formatSQLDate(role.ModifyDate),
			label, members,
		)
	case NodeRoleMembers:
		r.cols = []string{"Member", "Type", "Membership"}
		if name == publicRoleName {
			users, err := d.Users(ctx)
			if err != nil {
				r.err = err
				return r
			}
			for _, user := range users {
				r.rows = append(r.rows, []string{user.Name, string(user.UserType), "Implicit"})
			}
		} else {
			members, err := d.RoleMembers(ctx, name)
			if err != nil {
				r.err = err
				return r
			}
			for _, member := range members {
				r.rows = append(r.rows, []string{member.Name, string(member.Type), "Direct"})
			}
		}
	case NodeRoleMembership:
		r.cols = []string{"Role", "Type", "Owner"}
		roles, err := d.Roles(ctx)
		if err != nil {
			r.err = err
			return r
		}
		for _, role := range roles {
			if role.Name != publicRoleName && slices.Contains(role.Members, name) {
				r.rows = append(r.rows, []string{role.Name, roleDetailsType(role.Name, role.IsFixedRole), role.Owner})
			}
		}
	case NodeRolePermissions:
		return databasePrincipalPermissions(ctx, d, name)
	case NodeRoleOwnership:
		return databasePrincipalOwnership(ctx, d, name)
	}
	return r
}

func roleDetailsType(name string, fixed bool) string {
	if name == publicRoleName {
		return "Public"
	}
	if fixed {
		return "Fixed"
	}
	return "User-defined"
}
