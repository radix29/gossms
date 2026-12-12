package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
)

var roleDetailTabs = []string{"General", "Members", "Member of", "Permissions", "Ownership"}

func roleDetailsSummary(_ context.Context, _ *dbconn.ServerConn, node *explorerNode) ([][]string, error) {
	return basicDetailRows(node), nil
}

func roleDetailsFolders(_ context.Context, _ *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	var rows [][]string
	for i, typ := range []NodeType{NodeDatabaseRole, NodeRoleMembers, NodeRoleMembership, NodeRolePermissions, NodeRoleOwnership} {
		data := node.data
		data.Type = typ
		rows = append(rows, []string{roleDetailTabs[i], "View"})
		*objs = append(*objs, data)
	}
	return []string{"Property", "Value"}, rows, nil
}

func roleDetailsInfo(node *explorerNode, tab int) string {
	var info string
	switch tab {
	case 1:
		info = "Direct users, groups and roles in this role. Nested membership and group contents are not expanded. Catalog visibility applies."
		if node.data.Name == publicRoleName {
			info = "Every database user belongs to public implicitly. Only visible database users are listed, not an explicit membership list."
		}
	case 2:
		info = "Roles this role directly belongs to, not members of this role. Nested membership is not expanded. Catalog visibility applies."
	case 3:
		info = "Explicit SQL permissions assigned directly to this role: database, schema, supported objects, types, certificates and columns only. Other classes and inherited rights are omitted. Fixed-role built-in rights are not listed. Catalog visibility applies."
	case 4:
		info = "Owned schemas and database roles only, not a complete object inventory. Ownership is not membership or an explicit grant. Catalog visibility applies."
	default:
		info = "SQL database role identity. The owner is separate from the role's members. Catalog visibility applies."
	}
	return info + " Ctrl+PgUp/PgDn: tabs."
}

func (db *DetailBrowser) loadRoleDetails(fetchCtx context.Context, app *App, sc *dbconn.ServerConn, node *explorerNode, seq int) {
	snap := node.snapshot()
	app.safegoRepair("loading database role details", db.panicRepair(node, seq), func() {
		ctx, cancel := context.WithTimeout(fetchCtx, childFetchTimeout)
		defer cancel()
		result := roleDetailsResult(ctx, sc, snap)
		result.uncacheable = result.uncacheable || ctx.Err() != nil || summaryRetryable(result.err)
		db.postFinalResult(app, node, seq, result)
	})
}

func roleDetailsResult(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) *detailResult {
	r := &detailResult{}
	d, err := sc.Server.DatabaseByName(ctx, node.data.DBName)
	if err != nil {
		r.err = err
		return r
	}
	name := node.data.Name
	unavailable := func(label string, err error) {
		if err != nil {
			r.uncacheable = true
			row := make([]string, len(r.cols))
			row[0], row[1] = "Unavailable", label+": "+displayError(err).Error()
			r.rows = append(r.rows, row)
		}
	}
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
			"Role name", role.Name, "Database", d.Name, "Role type", roleDetailsType(role),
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
				r.rows = append(r.rows, []string{role.Name, roleDetailsType(role), role.Owner})
			}
		}
	case NodeRolePermissions:
		r.cols = []string{"Scope", "Securable", "Column", "Permission", "State"}
		entries, err := d.PermissionsForPrincipal(ctx, name)
		if err == nil {
			for _, entry := range entries {
				label := securable{Type: entry.SecurableType, Schema: entry.Schema, Name: entry.Name}.label()
				r.rows = append(r.rows, []string{string(entry.SecurableType), label, "", entry.Permission, string(entry.State)})
			}
		}
		columns, columnErr := d.ColumnPermissionsForPrincipal(ctx, name)
		if columnErr == nil {
			for _, entry := range columns {
				r.rows = append(r.rows, []string{"COLUMN", gosmo.QualifiedName(entry.Schema, entry.Object),
					entry.Column, string(entry.Permission), string(entry.State)})
			}
		}
		unavailable("Object/schema/database permissions", err)
		unavailable("Column permissions", columnErr)
	case NodeRoleOwnership:
		r.cols = []string{"Type", "Name", "Owner"}
		schemas, err := d.Schemas(ctx)
		if err == nil {
			for _, schema := range schemas {
				if schema.Owner == name {
					r.rows = append(r.rows, []string{"Schema", schema.Name, schema.Owner})
				}
			}
		}
		roles, roleErr := d.Roles(ctx)
		if roleErr == nil {
			for _, role := range roles {
				if role.Owner == name {
					r.rows = append(r.rows, []string{"Database role", role.Name, role.Owner})
				}
			}
		}
		unavailable("Schemas", err)
		unavailable("Database roles", roleErr)
	}
	return r
}

func roleDetailsType(role *gosmo.DatabaseRole) string {
	if role.Name == publicRoleName {
		return "Public"
	}
	if role.IsFixedRole {
		return "Fixed"
	}
	return "User-defined"
}
