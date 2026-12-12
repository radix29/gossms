package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
)

var serverRoleDetailTabs = []string{"General", "Members", "Member of", "Permissions", "Ownership"}

func isServerRoleDetailType(typ NodeType) bool {
	switch typ {
	case NodeServerRole, NodeServerRoleMembers, NodeServerRoleMembership, NodeServerRolePermissions, NodeServerRoleOwnership:
		return true
	}
	return false
}

func serverRoleDetailsSummary(_ context.Context, _ *dbconn.ServerConn, node *explorerNode) ([][]string, error) {
	return basicDetailRows(node), nil
}

func serverRoleDetailsFolders(_ context.Context, _ *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	var rows [][]string
	for i, typ := range []NodeType{NodeServerRole, NodeServerRoleMembers, NodeServerRoleMembership, NodeServerRolePermissions, NodeServerRoleOwnership} {
		data := node.data
		data.Type = typ
		rows = append(rows, []string{serverRoleDetailTabs[i], "View"})
		*objs = append(*objs, data)
	}
	return []string{"Property", "Value"}, rows, nil
}

func serverRoleDetailsInfo(node *explorerNode, tab int) string {
	switch tab {
	case 1:
		if node.data.Name == publicRoleName {
			return "All server logins belong to public implicitly, including new logins.\nVisible logins only; this is not an explicit membership list."
		}
		return "Direct login and server-role members only; no nested expansion.\nWindows/Entra groups are not expanded. Catalog visibility applies."
	case 2:
		return "Roles this server role directly belongs to; no nested expansion.\nNot members of this role. Catalog visibility applies."
	case 3:
		return "Explicit SERVER permissions only; no login or endpoint securables.\nInherited and fixed-role rights are not listed; not effective access."
	case 4:
		return "Owned server roles only; not a full server securable inventory.\nOwnership is not membership or a grant. Catalog visibility applies."
	default:
		return "SQL Server role identity; owner and membership are separate.\nCatalog visibility applies; use Properties to make changes."
	}
}

func (db *DetailBrowser) loadServerRoleDetails(fetchCtx context.Context, app *App, sc *dbconn.ServerConn, node *explorerNode, seq int) {
	snap := node.snapshot()
	app.safegoRepair("loading server role details", db.panicRepair(node, seq), func() {
		ctx, cancel := context.WithTimeout(fetchCtx, childFetchTimeout)
		defer cancel()
		result := serverRoleDetailsResult(ctx, sc, snap)
		result.uncacheable = result.uncacheable || ctx.Err() != nil || summaryRetryable(result.err)
		db.postFinalResult(app, node, seq, result)
	})
}

func serverRoleDetailsResult(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) *detailResult {
	r := &detailResult{}
	role, err := sc.Server.ServerRoleByName(ctx, node.data.Name)
	if err != nil {
		r.err, r.uncacheable = err, true
		return r
	}
	unavailable := func(label string, err error) {
		if err != nil {
			r.uncacheable = true
			row := make([]string, len(r.cols))
			row[0], row[1] = "Unavailable", label+": "+displayError(err).Error()
			r.rows = append(r.rows, row)
		}
	}
	collation := serverCollation(sc)
	switch node.data.Type {
	case NodeServerRole:
		sid := "N/A"
		if len(role.SID) > 0 {
			sid = fmt.Sprintf("0x%X", role.SID)
		}
		label, members := "Visible direct members", strconv.Itoa(len(role.Members))
		if role.Name == publicRoleName {
			label, members = "Membership", "All logins (implicit)"
		}
		r.cols, r.rows, r.err = propertyRows(
			"Role name", role.Name, "Role type", serverRoleDetailsType(role),
			"Owner", orDefault(role.Owner, "N/A (not visible)"), "Principal ID", strconv.Itoa(role.ID),
			"SID", sid, "Created", formatSQLDate(role.CreateDate), "Modified", formatSQLDate(role.ModifyDate),
			label, members,
		)
	case NodeServerRoleMembers:
		r.cols = []string{"Member", "Type", "Membership"}
		if role.Name == publicRoleName {
			logins, err := sc.Server.Logins(ctx)
			for _, login := range logins {
				r.rows = append(r.rows, []string{login.Name, string(login.LoginType), "Implicit"})
			}
			unavailable("Visible logins", err)
		} else {
			members, err := sc.Server.ServerRoleMembers(ctx, role.Name)
			for _, member := range members {
				r.rows = append(r.rows, []string{member.Name, string(member.Type), "Direct"})
			}
			unavailable("Direct members", err)
		}
	case NodeServerRoleMembership, NodeServerRoleOwnership:
		r.cols = []string{"Role", "Type", "Owner"}
		if node.data.Type == NodeServerRoleOwnership {
			r.cols = []string{"Type", "Name", "Owner"}
		}
		roles, err := sc.Server.ServerRoles(ctx)
		for _, related := range roles {
			if node.data.Type == NodeServerRoleOwnership {
				if gosmo.SameName(collation, related.Owner, role.Name) {
					r.rows = append(r.rows, []string{"Server role", related.Name, related.Owner})
				}
			} else if related.Name != publicRoleName && slices.ContainsFunc(related.Members, func(member string) bool {
				return gosmo.SameName(collation, member, role.Name)
			}) {
				r.rows = append(r.rows, []string{related.Name, serverRoleDetailsType(related),
					orDefault(related.Owner, "N/A (not visible)")})
			}
		}
		unavailable("Server roles", err)
	case NodeServerRolePermissions:
		r.cols = []string{"Permission", "Grantor", "State"}
		permissions, err := sc.Server.ServerPermissions(ctx)
		for _, permission := range permissions {
			if gosmo.SameName(collation, permission.Principal, role.Name) {
				r.rows = append(r.rows, []string{string(permission.Permission), permission.Grantor, string(permission.State)})
			}
		}
		unavailable("Explicit server permissions", err)
	}
	return r
}

func serverRoleDetailsType(role *gosmo.ServerRole) string {
	if role.Name == publicRoleName {
		return "Public"
	}
	if role.IsFixedRole {
		return "Fixed"
	}
	return "User-defined"
}
