package tui

import (
	"context"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/slicex"
	"github.com/radix29/tuikit/propsheet"
)

func pageServerPermissions(sc *db.ServerConn) propPage {
	return propPage{
		title: "Permissions",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			perms, err := sc.Server.ServerPermissions(ctx)
			if err != nil {
				return nil, nil, err
			}
			logins, err := sc.Server.Logins(ctx)
			if err != nil {
				return nil, nil, err
			}
			roles, err := sc.Server.ServerRoles(ctx)
			if err != nil {
				return nil, nil, err
			}

			entries := slicex.Map(perms, func(p *gosmo.ServerPermissionEntry) permEntry {
				return permEntry{
					Principal: p.Principal, PrincipalType: p.PrincipalType,
					Grantor: p.Grantor, Permission: string(p.Permission), State: p.State,
				}
			})
			principals := make([]permPrincipal, 0, len(logins)+len(roles))
			for _, l := range logins {
				principals = append(principals, permPrincipal{Name: l.Name, Type: l.LoginType})
			}
			for _, r := range roles {
				principals = append(principals, permPrincipal{Name: r.Name, Type: gosmo.PrincipalServerRole})
			}

			f, apply := buildPermissionsMatrix(principals, gosmo.ServerPermissionNames(), entries,
				serverPermApply(sc.Server))
			// sys.server_permissions and sys.server_principals are both
			// metadata-visibility filtered, so without VIEW ANY DEFINITION a
			// grant that exists simply is not in the grid — and the cell for it
			// reads "(none)", which is a positive claim that it is not granted.
			// There is no cell to blank, so the caveat goes on the page.
			f.Prepend(visibilityNote(sc.Capabilities(), "VIEW ANY DEFINITION",
				"logins, server roles and permissions")...)
			return f, apply, nil
		},
	}
}
