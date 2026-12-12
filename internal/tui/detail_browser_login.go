package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
)

var loginDetailTabs = []string{"General", "Server Roles", "User Mapping", "Permissions", "Status"}

func isLoginDetailType(typ NodeType) bool {
	switch typ {
	case NodeLogin, NodeLoginServerRoles, NodeLoginUserMapping, NodeLoginPermissions, NodeLoginStatus:
		return true
	}
	return false
}

func loginDetailsSummary(_ context.Context, _ *dbconn.ServerConn, node *explorerNode) ([][]string, error) {
	return basicDetailRows(node), nil
}

func loginDetailsFolders(_ context.Context, _ *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	var rows [][]string
	for i, typ := range []NodeType{NodeLogin, NodeLoginServerRoles, NodeLoginUserMapping, NodeLoginPermissions, NodeLoginStatus} {
		data := node.data
		data.Type = typ
		rows = append(rows, []string{loginDetailTabs[i], "View"})
		*objs = append(*objs, data)
	}
	return []string{"Property", "Value"}, rows, nil
}

func loginDetailsInfo(_ *explorerNode, tab int) string {
	switch tab {
	case 1:
		return "Direct server roles; public is implicit, with no nested expansion.\nWindows/Entra groups are not expanded. Catalog visibility applies."
	case 2:
		return "Visible SID-based user mappings and direct database roles.\nUnavailable databases are skipped; no Windows/Entra group expansion."
	case 3:
		return "Explicit SERVER permissions only; no login or endpoint securables.\nInherited and fixed-role rights are not listed; not effective access."
	case 4:
		return "Last visible login is from current sessions, not login history.\nPassword status is SQL-login only. Catalog visibility applies."
	default:
		return "SQL Server login identity, defaults and certificate/key mapping.\nCatalog visibility applies; use Properties to make changes."
	}
}

func (db *DetailBrowser) loadLoginDetails(fetchCtx context.Context, app *App, sc *dbconn.ServerConn, node *explorerNode, seq int) {
	snap := node.snapshot()
	app.safegoRepair("loading login details", db.panicRepair(node, seq), func() {
		ctx, cancel := context.WithTimeout(fetchCtx, childFetchTimeout)
		defer cancel()
		result := loginDetailsResult(ctx, sc, snap)
		result.uncacheable = result.uncacheable || ctx.Err() != nil || summaryRetryable(result.err)
		db.postFinalResult(app, node, seq, result)
	})
}

func loginDetailsResult(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) *detailResult {
	r := &detailResult{}
	login, err := sc.Server.LoginByName(ctx, node.data.Name)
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
	status := "Enabled"
	if login.IsDisabled {
		status = "Disabled"
	}
	collation := serverCollation(sc)
	switch node.data.Type {
	case NodeLogin:
		mappingErr := login.ResolveMapping(ctx)
		sid := "N/A"
		if len(login.SID) > 0 {
			sid = fmt.Sprintf("0x%X", login.SID)
		}
		r.cols, r.rows, r.err = propertyRows(
			"Login name", login.Name, "Authentication", loginAuthLabel(login.LoginType),
			"Login type", string(login.LoginType), "Login status", status,
			"Default database", orDefault(login.DefaultDatabase, "N/A"),
			"Default language", orDefault(login.DefaultLanguage, "N/A"),
			"Mapped object", orDefault(login.MappedObject, "N/A (not visible or not applicable)"),
			"System login", boolStr(login.IsSystem()), "SID", sid,
			"Created", formatSQLDate(login.CreateDate), "Modified", formatSQLDate(login.ModifyDate),
		)
		unavailable("Certificate/key mapping", mappingErr)
	case NodeLoginServerRoles:
		r.cols = []string{"Role", "Membership", "Type", "Owner"}
		r.rows = append(r.rows, []string{publicRoleName, "Implicit", "Public", ""})
		roles, err := sc.Server.ServerRoles(ctx)
		for _, role := range roles {
			if role.Name == publicRoleName || !slices.ContainsFunc(role.Members, func(member string) bool {
				return gosmo.SameName(collation, member, login.Name)
			}) {
				continue
			}
			kind := "User-defined"
			if role.IsFixedRole {
				kind = "Fixed"
			}
			r.rows = append(r.rows, []string{role.Name, "Direct", kind, orDefault(role.Owner, "N/A (not visible)")})
		}
		unavailable("Server role membership", err)
	case NodeLoginUserMapping:
		r.cols = []string{"Database", "User", "Default schema", "Database roles"}
		mappings, err := login.UserMappings(ctx)
		for _, mapping := range mappings {
			roles := append([]string{"public (implicit)"}, mapping.Roles...)
			r.rows = append(r.rows, []string{mapping.Database, mapping.User,
				orDefault(mapping.DefaultSchema, "N/A"), strings.Join(roles, ", ")})
		}
		unavailable("User mappings", err)
	case NodeLoginPermissions:
		r.cols = []string{"Permission", "Grantor", "State"}
		permissions, err := sc.Server.ServerPermissions(ctx)
		for _, permission := range permissions {
			if gosmo.SameName(collation, permission.Principal, login.Name) {
				r.rows = append(r.rows, []string{string(permission.Permission), permission.Grantor, string(permission.State)})
			}
		}
		unavailable("Explicit server permissions", err)
	case NodeLoginStatus:
		r.cols = []string{"Property", "Value"}
		r.rows = append(r.rows, []string{"Login status", status})
		details, err := login.Details(ctx)
		if err != nil {
			unavailable("Login status", err)
			break
		}
		sqlValue := func(value string) string {
			if !login.IsSQLLogin() {
				return "N/A"
			}
			return value
		}
		_, rows, _ := propertyRows(
			"CONNECT SQL", orDefault(string(details.ConnectSQLState), "Default (no explicit entry)"),
			"Is locked out", sqlValue(boolStr(details.IsLocked)),
			"Password expired", sqlValue(boolStr(details.IsExpired)),
			"Must change password", sqlValue(boolStr(details.MustChangePassword)),
			"Password policy checked", sqlValue(boolStr(details.IsPolicyChecked)),
			"Password expiration checked", sqlValue(boolStr(details.IsExpirationChecked)),
			"Last password set", sqlValue(orDefault(formatSQLDate(details.PasswordLastSet), "Unknown")),
			"Failed login count", sqlValue(strconv.Itoa(details.BadPasswordCount)),
			"Last failed login", sqlValue(orDefault(formatSQLDate(details.BadPasswordTime), "Unknown")),
			"Last visible login", orDefault(formatSQLDate(details.LastLogin), "Unknown (no visible session)"),
			"Credential", orDefault(details.CredentialName, "N/A (not visible or not mapped)"),
		)
		r.rows = append(r.rows, rows...)
	}
	return r
}
