package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

// ssis_catalog_props.go is Catalog Properties, SSISDB's own settings, and what
// the property sheets of its contents share.

// ssisRefusal is a propPage.refusal for a change to the catalog: never by a SQL
// Server login, and otherwise by whom may holds for. A nil may asks nothing
// more.
func ssisRefusal(sc *db.ServerConn, may func(ctx context.Context, access gosmo.SSISAccess) (string, error)) func(context.Context) string {
	return func(ctx context.Context) string {
		access, err := sc.Server.IntegrationServices().Access(ctx)
		if err != nil {
			return "" // the page's own read says why
		}
		if access.SQLLogin {
			return ssisLoginRefusal
		}
		if may == nil {
			return ""
		}
		why, err := may(ctx, access)
		if err != nil {
			return ""
		}
		return why
	}
}

func ssisAdminOnly(_ context.Context, access gosmo.SSISAccess) (string, error) {
	if access.Admin {
		return "", nil
	}
	return "This needs membership in SSISDB's ssis_admin role, or sysadmin.", nil
}

// ssisSecurable is an object of the catalog with permissions of its own.
type ssisSecurable interface {
	Permissions(ctx context.Context) ([]gosmo.SSISPermissionEntry, error)
	ApplyPermission(ctx context.Context, verb gosmo.PermissionVerb, perm gosmo.SSISPermission, principal string) error
	Rights(ctx context.Context) (gosmo.SSISRights, error)
}

func ssisRightsOf[T ssisSecurable](object func() T) func(context.Context) (gosmo.SSISRights, error) {
	return func(ctx context.Context) (gosmo.SSISRights, error) { return object().Rights(ctx) }
}

// ssisNeeds is an ssisRefusal condition: one of the object's own rights, named
// as SSMS names the permission.
func ssisNeeds(rights func(context.Context) (gosmo.SSISRights, error), has func(gosmo.SSISRights) bool, permission string) func(context.Context, gosmo.SSISAccess) (string, error) {
	return func(ctx context.Context, access gosmo.SSISAccess) (string, error) {
		if access.Admin {
			return "", nil
		}
		r, err := rights(ctx)
		if err != nil || has(r) {
			return "", err
		}
		return "This needs the " + permission + " permission on the object, or membership in SSISDB's ssis_admin role.", nil
	}
}

func ssisMayModify(r gosmo.SSISRights) bool            { return r.Modify }
func ssisMayManagePermissions(r gosmo.SSISRights) bool { return r.ManagePermissions }

func ssisCatalogPropPages(sc *db.ServerConn) []propPage {
	p := pageSSISCatalogGeneral(sc)
	p.refusal = ssisRefusal(sc, ssisAdminOnly)
	return []propPage{p}
}

func (a *App) showSSISCatalogPropertiesFor(sc *db.ServerConn) {
	a.propDialog().show(sc, "", "Catalog Properties", "Catalog: "+gosmo.SSISCatalogName, "Server: "+sc.Opts.Server,
		func() []propPage { return ssisCatalogPropPages(sc) })
}

// ssisLoggingLevels are the levels offered. SSISLoggingCustomized is not: the
// catalog's own customized levels are out of scope, and one already set is kept.
var ssisLoggingLevels = []gosmo.SSISLoggingLevel{gosmo.SSISLoggingNone, gosmo.SSISLoggingBasic,
	gosmo.SSISLoggingPerformance, gosmo.SSISLoggingVerbose, gosmo.SSISLoggingRuntimeLineage}

func pageSSISCatalogGeneral(sc *db.ServerConn) propPage {
	return propPage{
		title: "General",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			c, err := sc.Server.IntegrationServices().Catalog(ctx)
			if err != nil {
				return nil, nil, err
			}
			algorithm := propsheet.SelectPreserving("Encryption algorithm", gosmo.SSISEncryptionAlgorithms, c.EncryptionAlgorithm, "")
			cleanOps := propsheet.Check("Clean up operations", c.CleanupOperations)
			retention := propsheet.Int("Keep operations for", int64(c.RetentionDays), 1, 3650, "days")
			cleanVersions := propsheet.Check("Clean up project versions", c.CleanupVersions)
			versions := propsheet.Int("Versions kept per project", int64(c.MaxProjectVersions), 1, 9999, "")
			levels := slicex.Map(ssisLoggingLevels, gosmo.SSISLoggingLevel.String)
			at := slices.Index(ssisLoggingLevels, c.LoggingLevel)
			if at < 0 {
				levels = append(levels, ssisLoggingText(c.LoggingLevel, c.CustomizedLoggingLevel))
				at = len(levels) - 1
			}
			logging := propsheet.Select("Default logging level", levels, at)

			f := propsheet.NewForm(
				propsheet.Section("Catalog"),
				propsheet.Static("Schema version", strconv.Itoa(c.SchemaVersion)),
				propsheet.Static("Schema build", c.SchemaBuild),
				propsheet.Static("Scale Out", yesNo(c.ScaleOutEnabled)),
				propsheet.Section("Encryption"),
				algorithm,
				propsheet.Note("Changing it encrypts every sensitive value again."),
				propsheet.Section("Operations log"),
				logging,
				propsheet.Note("What an execution records unless it names its own level."),
				cleanOps, retention,
				propsheet.Section("Project versions"),
				cleanVersions, versions,
				propsheet.Note("The maintenance job removes what is over either limit."),
			)
			f.SetApplyConfirm(func() string {
				if !algorithm.Dirty() {
					return ""
				}
				return "Changing the encryption algorithm needs SSISDB to itself: every other session in it is disconnected and its transactions are rolled back. The server refuses it while an operation runs."
			})
			return f, func(ctx context.Context) error {
				var ch gosmo.SSISCatalogChanges
				if cleanOps.Dirty() {
					ch.CleanupOperations = new(cleanOps.Checked())
				}
				if cleanVersions.Dirty() {
					ch.CleanupVersions = new(cleanVersions.Checked())
				}
				for _, r := range []struct {
					row *propsheet.TextRow
					to  **int
				}{{retention, &ch.RetentionDays}, {versions, &ch.MaxProjectVersions}} {
					if r.row.Dirty() {
						n, err := r.row.IntValue()
						if err != nil {
							return err
						}
						*r.to = new(int(n))
					}
				}
				if i := logging.Selected(); logging.Dirty() && i < len(ssisLoggingLevels) {
					ch.LoggingLevel = new(ssisLoggingLevels[i])
				}
				if algorithm.Dirty() {
					ch.EncryptionAlgorithm = new(algorithm.Value())
				}
				return c.Alter(ctx, ch)
			}, nil
		},
	}
}

// pageSSISPermissions is the Permissions page of a folder, a project or an
// environment: grants and denials to SSISDB's users and roles, on this object
// alone.
func pageSSISPermissions[T ssisSecurable](sc *db.ServerConn, t gosmo.SSISObjectType, object func() T) propPage {
	return propPage{
		title: "Permissions",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			held, err := object().Permissions(ctx)
			if err != nil {
				return nil, nil, err
			}
			principals, err := loadDatabasePrincipals(ctx, sc.Server.DatabaseRef(gosmo.SSISCatalogName))
			if err != nil {
				return nil, nil, err
			}
			byName := map[string]gosmo.SSISPermission{}
			var names []string
			for _, p := range gosmo.SSISPermissions(t) {
				names = append(names, p.String())
				byName[p.String()] = p
			}
			var entries []permEntry
			for _, e := range held {
				if e.Principal == "" {
					continue // its user was dropped
				}
				state := permStateGrant
				if e.Deny {
					state = permStateDeny
				}
				entries = append(entries, permEntry{Principal: e.Principal, PrincipalType: gosmo.PrincipalType(e.PrincipalType),
					Grantor: e.Grantor, Permission: e.Permission.String(), State: state})
			}
			// The catalog has no grant option.
			f, changes := permissionsMatrixOf(principals.grantees(), names, entries, nextSSISPermState,
				"Space/Enter (or click) on State cycles Grant → Deny → (none).")
			f.Prepend(propsheet.Note("The principals are SSISDB's users and roles. Members of ssis_admin and sysadmin may do everything already."))
			return f, applyPermEdits(changes, func(ctx context.Context, verb gosmo.PermissionVerb, _ gosmo.PermissionOptions, permission, principal string) error {
				p, ok := byName[permission]
				if !ok {
					return fmt.Errorf("unknown catalog permission %q", permission)
				}
				return object().ApplyPermission(ctx, verb, p, principal)
			}), nil
		},
	}
}

// nextSSISPermState is nextPermState without Grant With Grant.
func nextSSISPermState(s gosmo.PermissionState) gosmo.PermissionState {
	if s == permStateGrant {
		return permStateDeny
	}
	return nextPermState(s)
}
