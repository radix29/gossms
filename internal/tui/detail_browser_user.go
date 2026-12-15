package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	dbconn "github.com/radix29/gossms/internal/db"
)

var userDetailTabs = []string{"General", "Roles", "Permissions", "Ownership"}

func userDetailsResult(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) *detailResult {
	r := &detailResult{}
	d, err := sc.Server.DatabaseByName(ctx, node.data.DBName)
	if err != nil {
		r.err = err
		return r
	}
	name := node.data.Name
	switch node.data.Type {
	case NodeUser:
		r.cols = []string{"Property", "Value"}
		u, err := d.UserByName(ctx, name)
		if err != nil {
			r.err = err
			return r
		}
		login := orDefault(u.LoginName, "N/A")
		if u.IsExternal() || u.IsMapped() {
			login = "N/A"
		}
		sid := "N/A"
		if len(u.SID) > 0 {
			sid = fmt.Sprintf("0x%X", u.SID)
		}
		r.cols, r.rows, r.err = propertyRows(
			"User name", u.Name, "Database", d.Name,
			"User type", userTypeLabel(u), "Principal type", string(u.UserType),
			"Authentication", orDefault(u.AuthType, "N/A"),
			"Default schema", orDefault(u.DefaultSchema, "N/A"),
			"Login", login, "Login disabled", loginDisabledStr(u),
			"Mapped object", orDefault(u.MappedObject, "N/A"),
			"Principal ID", strconv.Itoa(u.ID), "SID", sid,
			"Created", formatSQLDate(u.CreateDate), "Modified", formatSQLDate(u.ModifyDate),
		)
	case NodeUserMembership:
		r.cols = []string{"Role", "Membership", "Type", "Owner"}
		roles, err := d.Roles(ctx)
		if err != nil {
			r.err = err
			return r
		}
		r.rows = append(r.rows, []string{publicRoleName, "Implicit", "Public", ""})
		for _, role := range roles {
			if role.Name == publicRoleName || !slices.Contains(role.Members, name) {
				continue
			}
			kind := "User-defined"
			if role.IsFixedRole {
				kind = "Fixed"
			}
			r.rows = append(r.rows, []string{role.Name, "Direct", kind, role.Owner})
		}
	case NodeUserPermissions:
		return databasePrincipalPermissions(ctx, d, name)
	case NodeUserOwnership:
		return databasePrincipalOwnership(ctx, d, name)
	}
	return r
}
