package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
)

var userDetailTabs = []string{"General", "Roles", "Permissions", "Ownership"}

func userDetailsSummary(_ context.Context, _ *dbconn.ServerConn, node *explorerNode) ([][]string, error) {
	return basicDetailRows(node), nil
}

func userDetailsFolders(_ context.Context, _ *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	var rows [][]string
	for i, typ := range []NodeType{NodeUser, NodeUserMembership, NodeUserPermissions, NodeUserOwnership} {
		data := node.data
		data.Type = typ
		rows = append(rows, []string{userDetailTabs[i], "View"})
		*objs = append(*objs, data)
	}
	return []string{"Property", "Value"}, rows, nil
}

func (db *DetailBrowser) loadUserDetails(fetchCtx context.Context, app *App, sc *dbconn.ServerConn, node *explorerNode, seq int) {
	snap := node.snapshot()
	app.safegoRepair("loading user details", db.panicRepair(node, seq), func() {
		ctx, cancel := context.WithTimeout(fetchCtx, childFetchTimeout)
		defer cancel()
		result := userDetailsResult(ctx, sc, snap)
		result.uncacheable = result.uncacheable || ctx.Err() != nil || summaryRetryable(result.err)
		db.postFinalResult(app, node, seq, result)
	})
}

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
		for _, failure := range []struct {
			label string
			err   error
		}{{"Object/schema/database permissions", err}, {"Column permissions", columnErr}} {
			if failure.err != nil {
				r.uncacheable = true
				r.rows = append(r.rows, []string{"Unavailable", failure.label + ": " + displayError(failure.err).Error(), "", "", ""})
			}
		}
	case NodeUserOwnership:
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
		for _, failure := range []struct {
			label string
			err   error
		}{{"Schemas", err}, {"Database roles", roleErr}} {
			if failure.err != nil {
				r.uncacheable = true
				r.rows = append(r.rows, []string{"Unavailable", failure.label + ": " + displayError(failure.err).Error(), ""})
			}
		}
	}
	return r
}
