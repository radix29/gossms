package tui

import (
	"context"
	"slices"

	"github.com/radix29/gokit/slicex"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/propsheet"
)

// permEntry is the common shape of gosmo.ServerPermissionEntry and
// gosmo.DatabasePermissionEntry (Principal/PrincipalType/Grantor/Permission/
// State), normalized at the call site so the permissions-grid editor,
// identical for both scopes, is built once. Permission is a plain string
// because each scope types it differently.
type permEntry struct {
	Principal     string
	PrincipalType gosmo.PrincipalType
	Grantor       string
	Permission    string
	State         gosmo.PermissionState
}

// permEdit tracks one grid row's pending state through nextPermState's cycle,
// driven by Space/Enter/click on the State column. orig is kept alongside
// current because the applying statement depends on both; see permTransition.
type permEdit struct {
	entry   permEntry
	orig    gosmo.PermissionState
	current gosmo.PermissionState
}

// permPrincipal is one row in the Permissions page's principal list —
// every login/user or role that could be granted a permission at this
// scope, not just the ones with an existing GRANT/DENY entry.
type permPrincipal struct {
	Name string
	Type gosmo.PrincipalType
}

// databasePermPrincipals is the principal list every database-scope
// Permissions page offers: every user, then every database role, then every
// application role — all three are valid grantees (GRANT … TO [approle]), and
// SSMS lists all three. The database, schema and object pages differ only in
// the permission catalog they pair it with, so the list is built once.
func databasePermPrincipals(users []*gosmo.User, roles []*gosmo.DatabaseRole, appRoles []*gosmo.ApplicationRole) []permPrincipal {
	principals := make([]permPrincipal, 0, len(users)+len(roles)+len(appRoles))
	for _, u := range users {
		principals = append(principals, permPrincipal{Name: u.Name, Type: u.UserType})
	}
	for _, r := range roles {
		principals = append(principals, permPrincipal{Name: r.Name, Type: gosmo.PrincipalDatabaseRole})
	}
	for _, r := range appRoles {
		principals = append(principals, permPrincipal{Name: r.Name, Type: gosmo.PrincipalApplicationRole})
	}
	return principals
}

// objectPermEntries normalizes the schema- and object-scope entries, whose
// Permission is an ObjectPermission.
func objectPermEntries(perms []*gosmo.PermissionEntry) []permEntry {
	return slicex.Map(perms, func(p *gosmo.PermissionEntry) permEntry {
		return permEntry{
			Principal: p.Principal, PrincipalType: p.PrincipalType,
			Grantor: p.Grantor, Permission: string(p.Permission), State: p.State,
		}
	})
}

// pageObjectPermissions is the Permissions page of a schema-scoped securable
// (table, sequence — and any later object page: views, procedures, functions
// and synonyms each have one in SSMS): one page for every class, which only
// picks the permission catalog and the securable the edits apply to.
func pageObjectPermissions(sc *db.ServerConn, dbName string, class gosmo.SecurableClass, schema, name string) propPage {
	return propPage{
		title: "Permissions",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			d, err := sc.Server.DatabaseByName(ctx, dbName)
			if err != nil {
				return nil, nil, err
			}
			perms, err := d.Permissions(ctx, schema, name)
			if err != nil {
				return nil, nil, err
			}
			principals, err := loadDatabasePrincipals(ctx, d)
			if err != nil {
				return nil, nil, err
			}
			var columns []*gosmo.ColumnPermissionEntry
			if class.HasColumns() {
				if columns, err = d.ColumnPermissions(ctx, schema, name); err != nil {
					return nil, nil, err
				}
			}
			f, changes := permissionsMatrix(principals.grantees(), class.PermissionNames(), objectPermEntries(perms))
			f.SetApplyConfirm(func() string { return principalColumnsTaken(changes(), columns) })
			write := securablePermApply(d, gosmo.Securable{Class: class, Schema: schema, Name: name})
			return f, applyPermEdits(changes,
				func(ctx context.Context, verb gosmo.PermissionVerb, opts gosmo.PermissionOptions, permission, principal string) error {
					opts = db.CascadeOverColumns(verb, opts, permission, columnsHeldBy(columns, principal))
					return write(ctx, verb, opts, permission, principal)
				}), nil
		},
	}
}

// The Permissions page's two grids' heights, in rows: every scope's page uses
// the same layout.
const (
	permPrincipalsHeight = 8
	permCatalogHeight    = 12
)

// columnsHeldBy is principal's entries among columns.
func columnsHeldBy(columns []*gosmo.ColumnPermissionEntry, principal string) []*gosmo.ColumnPermissionEntry {
	var held []*gosmo.ColumnPermissionEntry
	for _, c := range columns {
		if c.Principal == principal {
			held = append(held, c)
		}
	}
	return held
}

// principalColumnsTaken is the object Permissions page's Apply question: the
// column entries changes take with them. The page does not list those, so
// without it they went without a word.
func principalColumnsTaken(changes []*permEdit, columns []*gosmo.ColumnPermissionEntry) string {
	var taken []string
	for _, e := range changes {
		held := columnsHeldBy(columns, e.entry.Principal)
		verb, opts := permTransition(e.orig, e.current)
		opts = db.CascadeOverColumns(verb, opts, e.entry.Permission, held)
		if lost := db.ColumnEntriesTaken(verb, opts, e.entry.Permission, held); len(lost) > 0 {
			taken = append(taken, e.entry.Principal+": "+db.ColumnEntriesText(lost, opts, columnsTakenLimit))
		}
	}
	return columnsTakenWarning(taken)
}

// buildPermissionsMatrix is permissionsMatrix and the page's apply, wired to
// applyFn for whichever scope (server-, database-, schema- or object-level
// GRANT/DENY/REVOKE) the caller needs.
func buildPermissionsMatrix(
	principals []permPrincipal, catalog []string, entries []permEntry,
	applyFn permApplyFn,
) (*propsheet.Form, propApply) {
	f, changes := permissionsMatrix(principals, catalog, entries)
	return f, applyPermEdits(changes, applyFn)
}

// applyPermEdits is a matrix page's apply: applyFn for each of changes,
// stopping at the first failure.
func applyPermEdits(changes func() []*permEdit, applyFn permApplyFn) propApply {
	return func(ctx context.Context) error {
		for _, e := range changes() {
			if err := applyPermChange(ctx, applyFn, e.orig, e.current, e.entry.Permission, e.entry.Principal); err != nil {
				return err
			}
		}
		return nil
	}
}

// permissionsMatrix builds the Permissions page's two-pane editor: a
// principal list (top grid) and, for the selected principal, the full catalog
// of grantable permissions at this scope (bottom grid), not just those with an
// existing GRANT/DENY entry, so a principal with no ACL rows still shows every
// permission it could be granted. Tab switches focus between the grids; the
// bottom grid's State column cycles Grant -> Grant With Grant -> Deny -> (none)
// on activation. A filter box above each grid narrows it live. changes is the
// edits that differ from the server, in principal-list order.
func permissionsMatrix(
	principals []permPrincipal, catalog []string, entries []permEntry,
) (f *propsheet.Form, changes func() []*permEdit) {
	return permissionsMatrixOf(principals, catalog, entries, nextPermState, permStateCycleNote)
}

// permissionsMatrixOf is permissionsMatrix over a scope with another cycle of
// states, which cycleNote spells out.
func permissionsMatrixOf(
	principals []permPrincipal, catalog []string, entries []permEntry,
	next func(gosmo.PermissionState) gosmo.PermissionState, cycleNote string,
) (f *propsheet.Form, changes func() []*permEdit) {
	type entryKey struct{ principal, permission string }
	existing := make(map[entryKey]permEntry, len(entries))
	for _, e := range entries {
		existing[entryKey{e.Principal, e.Permission}] = e
	}
	principals = withEntryPrincipals(principals, entries)

	// editsByPrincipal is built lazily, one principal at a time, as the
	// user browses the principal grid — a principal never selected has by
	// definition nothing to apply or check for dirtiness.
	editsByPrincipal := make(map[string][]*permEdit)
	editsFor := func(p permPrincipal) []*permEdit {
		if e, ok := editsByPrincipal[p.Name]; ok {
			return e
		}
		edits := make([]*permEdit, len(catalog))
		for i, perm := range catalog {
			ent, ok := existing[entryKey{p.Name, perm}]
			if !ok {
				ent = permEntry{Principal: p.Name, PrincipalType: p.Type, Permission: perm}
			}
			edits[i] = &permEdit{entry: ent, orig: ent.State, current: ent.State}
		}
		editsByPrincipal[p.Name] = edits
		return edits
	}

	permissions := propsheet.NewFilterGrid(propsheet.FilterGridSpec[*permEdit]{
		Headers: permissionStateColumns, Height: permCatalogHeight,
		FilterLabel: "Filter permissions", FilterWidth: 28,
		Match: func(e *permEdit, term string) bool { return core.MatchesAny(term, e.entry.Permission) },
		Cells: func(e *permEdit) []string {
			return []string{e.entry.Permission, displayPermState(e.current)}
		},
	})
	permissions.BindCellToggle(1, func(e *permEdit) { e.current = next(e.current) })

	permSection := propsheet.Section("Explicit permissions")
	principalList := propsheet.NewFilterGrid(propsheet.FilterGridSpec[permPrincipal]{
		Headers: []string{"Name", "Type"}, Height: permPrincipalsHeight,
		FilterLabel: "Filter principals", FilterWidth: 28,
		Match: func(p permPrincipal, term string) bool {
			return core.MatchesAny(term, p.Name, string(p.Type))
		},
		Cells: func(p permPrincipal) []string { return []string{p.Name, string(p.Type)} },
		Show: func(p permPrincipal, present bool) {
			if !present {
				permissions.SetItems(nil)
				permSection.SetTitle("Explicit permissions")
				return
			}
			permissions.SetItems(editsFor(p))
			permSection.SetTitle("Explicit permissions for " + p.Name)
		},
	})
	principalList.SetItems(principals)
	permsRow := permissions.Row
	permsRow.DirtyFn = func() bool {
		for _, edits := range editsByPrincipal {
			for _, e := range edits {
				if e.current != e.orig {
					return true
				}
			}
		}
		return false
	}
	permsRow.RevertFn = func() {
		for _, edits := range editsByPrincipal {
			for _, e := range edits {
				e.current = e.orig
			}
		}
		permissions.Refresh()
	}

	f = propsheet.NewForm(
		propsheet.Section("Principals"),
		principalList.Filter,
		principalList.Row,
		permSection,
		permissions.Filter,
		permsRow,
		propsheet.Note(cycleNote+" Tab switches between the principal list and its permissions. The filter boxes narrow each grid as you type; a hidden row keeps whatever edit it already had."),
	)

	changes = func() []*permEdit {
		// Walked over principals, not editsByPrincipal: ranging a map picks a different
		// order every run, so which statements landed before a mid-apply failure isn't
		// reproducible and Script Changes would reorder its output between presses.
		// editsFor is only called with a principal from this slice, so nothing is
		// missed.
		var out []*permEdit
		for _, p := range principals {
			for _, e := range editsByPrincipal[p.Name] {
				if e.current != e.orig {
					out = append(out, e)
				}
			}
		}
		return out
	}
	return f, changes
}

// withEntryPrincipals returns principals plus, in first-seen order, every
// principal entries names that it lacks, typed from the entry. The grid shows
// only listed principals, so a grant held by one the caller's list left out
// (application roles once were) read as "(none)" — a positive claim that it
// is not granted — and could not be revoked from the page. principals is not
// modified.
func withEntryPrincipals(principals []permPrincipal, entries []permEntry) []permPrincipal {
	listed := make(map[string]bool, len(principals))
	for _, p := range principals {
		listed[p.Name] = true
	}
	out := slices.Clip(principals) // the first append copies, never writing into the caller's array
	for _, e := range entries {
		if !listed[e.Principal] {
			listed[e.Principal] = true
			out = append(out, permPrincipal{Name: e.Principal, Type: e.PrincipalType})
		}
	}
	return out
}

// pagePrincipalServerPermissions builds a "Securables" page listing every
// server-scoped permission (gosmo.ServerPermissionNames) with a
// Grant/Deny/(none) state cyclable per row, scoped to one principal (a login or
// server role). Shared by Login Properties and Server Role Properties, both
// server-level principals that can hold explicit server-scoped GRANT/DENY
// entries. Unlike buildPermissionsMatrix, which browses every principal at once,
// this shows only principalName's own entries: no principal picker.
func pagePrincipalServerPermissions(sc *db.ServerConn, principalName string) propPage {
	return propPage{
		title: "Securables",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			perms, err := sc.Server.ServerPermissions(ctx)
			if err != nil {
				return nil, nil, err
			}
			states := make(map[string]gosmo.PermissionState, len(perms))
			for _, p := range perms {
				if p.Principal == principalName {
					states[string(p.Permission)] = p.State
				}
			}

			catalog := gosmo.ServerPermissionNames()
			edits := make([]*permEdit, len(catalog))
			for i, perm := range catalog {
				state := states[perm]
				entry := permEntry{Principal: principalName, Permission: perm, State: state}
				edits[i] = &permEdit{entry: entry, orig: state, current: state}
			}

			permissions := propsheet.NewFilterGrid(propsheet.FilterGridSpec[*permEdit]{
				Headers: permissionStateColumns, Height: 12,
				FilterLabel: "Filter permissions", FilterWidth: 28,
				Match: func(e *permEdit, term string) bool { return core.MatchesAny(term, e.entry.Permission) },
				Cells: func(e *permEdit) []string {
					return []string{e.entry.Permission, displayPermState(e.current)}
				},
			})
			permissions.BindCellToggle(1, func(e *permEdit) { e.current = nextPermState(e.current) })
			permissions.SetItems(edits)
			gridRow := permissions.Row
			gridRow.DirtyFn = func() bool {
				return slices.ContainsFunc(edits, func(e *permEdit) bool { return e.current != e.orig })
			}
			gridRow.RevertFn = func() {
				for _, e := range edits {
					e.current = e.orig
				}
				permissions.Refresh()
			}

			f := propsheet.NewForm(
				propsheet.Section("Explicit server-level permissions"),
				permissions.Filter,
				gridRow,
				propsheet.Note(permStateCycleNote+" The filter box narrows the list as you type. Database and endpoint securables aren't modeled here yet."),
			)

			applyFn := serverPermApply(sc.Server)
			apply := func(ctx context.Context) error {
				for _, e := range edits {
					if err := applyPermChange(ctx, applyFn, e.orig, e.current, e.entry.Permission, principalName); err != nil {
						return err
					}
				}
				return nil
			}
			return f, apply, nil
		},
	}
}
