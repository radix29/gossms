package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/propsheet"
)

// loginPropPages builds the page set for Login Properties. Securables models
// only the server itself as a securable (pagePrincipalServerPermissions) and
// Effective Permissions is read-only by design (effectivePermsNote); every
// other page is editable.
//
// loginName is boxed in a *string shared by every page: renaming a login
// changes the identity every page's lookup depends on. The rename is the last
// write of an Apply/OK run (propPage.renames), and commitRename then updates
// the box so PropDialog.InvalidateAll's reload re-fetches under the new name.
// Key Properties' pageKeyGeneral and Server Role Properties'
// pageServerRoleGeneral box their names the same way.
func loginPropPages(d *PropDialog, sc *db.ServerConn, loginName string) []propPage {
	namePtr := &loginName
	return []propPage{
		// withRequiresOn, not withRequires: gate.AlterAnyLogin carries the class-101
		// arm, and a page naming no securable asks about nothing and withholds
		// nothing. DENY ALTER ON LOGIN::x withholds the rename and the password alike,
		// so this page and Status below are read-only under it.
		//
		// loginName by value, not *namePtr: the gate reads the capability probe, which
		// recorded the name the dialog opened with and is not re-run on a rename; a
		// DENY that would change the answer refuses the rename anyway.
		// docs/decisions.md § Permission gating, The rest.
		withRequiresOn(pageLoginGeneral(sc, namePtr), "", "", loginName, gate.AlterAnyLogin),
		// Server Roles declares nothing, deliberately. Its write is ALTER SERVER ROLE r
		// ADD/DROP MEMBER, and what permits it depends on the role: a member of one
		// fixed role, or the owner of one role, holds no server-wide right and may still
		// change that one. The page locks the other rows itself. See
		// gate.MayChangeServerRoleMembers.
		pageLoginServerRoles(sc, namePtr),
		// User Mapping deliberately declares nothing. Its writes create and drop
		// *database* users, permitted by ALTER ANY USER in each mapped database: a
		// different answer per grid row that one banner cannot state. A wrong banner
		// would tell a db_accessadmin they cannot do the one thing they can.
		pageLoginUserMapping(sc, namePtr),
		withRequires(pageLoginSecurables(sc, namePtr), "", gate.ControlServer),
		pageLoginEffectivePermissions(d, sc, namePtr),
		withRequiresOn(pageLoginStatus(sc, namePtr), "", "", loginName, gate.AlterAnyLogin),
	}
}

// findLogin wraps gosmo.Server.LoginByName so every page's closure has one
// short name to call.
func findLogin(ctx context.Context, sc *db.ServerConn, name string) (*gosmo.Login, error) {
	return sc.Server.LoginByName(ctx, name)
}

// noneItem is the stand-in for a mapping the server reports as absent (a login
// with no credential, a user with no login, an alert or operator in no
// category). Passed to propsheet.SelectPreserving as its unset value, so a mapping naming
// something the list doesn't carry shows that name.
const noneItem = "(None)"

// loginAuthLabel renders a login's type_desc as SSMS's authentication wording.
// Each type gets its own wording: the certificate-mapped ##MS_* logins the
// Logins folder lists are not Windows logins.
func loginAuthLabel(loginType gosmo.PrincipalType) string {
	switch loginType {
	case gosmo.PrincipalSQLLogin:
		return "SQL Server Authentication"
	case gosmo.PrincipalWindowsLogin, gosmo.PrincipalWindowsGroup:
		return "Windows Authentication"
	case gosmo.PrincipalExternalLogin, gosmo.PrincipalExternalGroup:
		return "Microsoft Entra Authentication"
	case gosmo.PrincipalCertificateMappedLogin:
		return "Mapped to a certificate"
	case gosmo.PrincipalAsymmetricKeyMappedLogin:
		return "Mapped to an asymmetric key"
	}
	return string(loginType)
}

func pageLoginGeneral(sc *db.ServerConn, loginName *string) propPage {
	return propPage{
		title:   "General",
		renames: loginName,
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			l, err := findLogin(ctx, sc, *loginName)
			if err != nil {
				return nil, nil, err
			}
			det, err := l.Details(ctx)
			if err != nil {
				return nil, nil, err
			}
			isSQLLogin := l.IsSQLLogin()
			authType := loginAuthLabel(l.LoginType)

			dbNames, err := databaseNames(ctx, sc)
			if err != nil {
				return nil, nil, err
			}
			langs, err := sc.Server.Languages(ctx)
			if err != nil {
				return nil, nil, err
			}
			langNames := make([]string, len(langs))
			for i, lg := range langs {
				langNames[i] = lg.Name
			}
			creds, err := sc.Server.Credentials(ctx)
			if err != nil {
				return nil, nil, err
			}
			credItems := append([]string{noneItem}, credNames(creds)...)

			// The ## logins are the one thing on this page the server would let through:
			// ALTER LOGIN ... WITH NAME succeeds on [##MS_PolicyEventProcessingLogin##] and
			// silently orphans the matching users in master and msdb. See
			// gosmo.Login.IsSystem.
			builtin := l.IsSystem()
			var nameRow *propsheet.TextRow
			var identityRow propsheet.Row = propsheet.Static("Login name", l.Name)
			if !builtin {
				nameRow = propsheet.Text("Login name", l.Name, 24)
				identityRow = nameRow
			}
			passwordRow := propsheet.Password("Password", 20)
			confirmRow := propsheet.Password("Confirm password", 20)
			// The mismatch check must live on passwordRow, not confirmRow: Form.Validate
			// runs a row's validator only while that row is dirty, so a user who types a
			// new password but never touches Confirm (at its blank baseline) would skip it.
			// passwordRow is dirty exactly when non-blank.
			passwordRow.SetValidate(func(v string) error {
				if v != confirmRow.Value() {
					return fmt.Errorf("passwords do not match")
				}
				return nil
			})
			if !isSQLLogin {
				passwordRow.SetEnabled(false)
				confirmRow.SetEnabled(false)
			}
			policyRow := propsheet.Check("Enforce password policy", det.IsPolicyChecked)
			expirationRow := propsheet.Check("Enforce password expiration", det.IsExpirationChecked)
			mustChangeRow := propsheet.Check("User must change password at next login", det.MustChangePassword)
			unlockRow := propsheet.Check("Unlock login", false)
			if !isSQLLogin {
				policyRow.SetChecked(false)
				expirationRow.SetChecked(false)
				mustChangeRow.SetChecked(false)
				unlockRow.SetChecked(false)
			}
			// On all three rows: a row's validator runs only while it is dirty, and any of
			// them can be the one edit that makes the combination one SQL Server refuses.
			policyValidate := func(bool) error {
				return loginPolicyError(policyRow.Checked(), expirationRow.Checked(), mustChangeRow.Checked(),
					unlockRow.Checked(), passwordRow.Value() != "", det.MustChangePassword)
			}
			policyRow.SetValidate(policyValidate)
			expirationRow.SetValidate(policyValidate)
			mustChangeRow.SetValidate(policyValidate)
			unlockRow.SetValidate(policyValidate)

			defaultDBRow := propsheet.SelectPreserving("Default database", dbNames, l.DefaultDatabase, unsetItem)
			defaultLangRow := propsheet.SelectPreserving("Default language", langNames, det.DefaultLanguage, unsetItem)
			origCredential := det.CredentialName
			credentialRow := propsheet.SelectPreserving("Map to credential", credItems, origCredential, noneItem)
			if !isSQLLogin {
				// Only a SQL login can hold a credential: ALTER LOGIN ... ADD CREDENTIAL on any
				// other kind is Msg 15080 at Apply.
				credentialRow.SetEnabled(false)
			}

			rows := []propsheet.Row{
				propsheet.Section("Login identity"),
				identityRow,
				propsheet.Static("Authentication", authType),
				// Static, and the reason must be on the page or the row reads as a bug. ALTER
				// LOGIN cannot change the kind; only drop and recreate, which issues a new SID
				// and orphans every database user mapped to the old one.
				propsheet.Note("The authentication kind can't be changed. ALTER LOGIN has no form for it, and recreating the login gives it a new SID, orphaning every database user mapped to it."),
				propsheet.Section("Password"),
				passwordRow, confirmRow,
				propsheet.Note("Leave both password fields blank to keep the current password."),
				propsheet.Section("Password policy"),
				policyRow, expirationRow, mustChangeRow, unlockRow,
				propsheet.Note("\"User must change password\" and \"Unlock login\" only take effect together with a password change above — SQL Server's ALTER LOGIN only accepts MUST_CHANGE/UNLOCK alongside PASSWORD =."),
				propsheet.Section("Defaults"),
				defaultDBRow, defaultLangRow,
				propsheet.Section("Credential"),
				credentialRow,
				propsheet.Section("Summary"),
				propsheet.Static("Login type", string(l.LoginType)),
				propsheet.Static("SID", fmt.Sprintf("0x%X", l.SID)),
				propsheet.Static("Created", formatSQLDate(l.CreateDate)),
				propsheet.Static("Modified", formatSQLDate(l.ModifyDate)),
			}
			if builtin {
				rows = append(rows,
					propsheet.Section("Built-in login"),
					propsheet.Note("This is a built-in login SQL Server manages for itself. Its name can't be changed."),
				)
			}

			f := propsheet.NewForm(rows...)

			apply := func(ctx context.Context) error {
				l, err := findLogin(ctx, sc, *loginName)
				if err != nil {
					return err
				}
				// With a password typed the policy rows ride in its own statement: as a
				// separate ALTER before or after it, one order fails turning MUST_CHANGE on over
				// a policy-off login (Msg 15122) and the other turning the policy off on a
				// must-change login (Msg 15128), the password already changed.
				policyDirty := policyRow.Dirty() || expirationRow.Dirty()
				switch {
				case isSQLLogin && passwordRow.Value() != "":
					opts := gosmo.ChangePasswordOptions{MustChange: mustChangeRow.Checked(), Unlock: unlockRow.Checked()}
					if policyDirty {
						opts.CheckPolicy = new(policyRow.Checked())
						opts.CheckExpiration = new(expirationRow.Checked())
					}
					if err := l.ChangePassword(ctx, passwordRow.Value(), opts); err != nil {
						return err
					}
				case isSQLLogin && policyDirty:
					if err := l.SetPasswordPolicy(ctx, gosmo.PasswordPolicy{
						CheckPolicy:     policyRow.Checked(),
						CheckExpiration: expirationRow.Checked(),
					}); err != nil {
						return err
					}
				}
				if db, ok := defaultDBRow.ChangedTo(); ok {
					if err := l.SetDefaultDatabase(ctx, db); err != nil {
						return err
					}
				}
				if lang, ok := defaultLangRow.ChangedTo(); ok {
					if err := l.SetDefaultLanguage(ctx, lang); err != nil {
						return err
					}
				}
				if credentialRow.Dirty() {
					if origCredential != "" {
						if err := l.UnmapCredential(ctx, origCredential); err != nil {
							return err
						}
					}
					if v := credentialRow.PreservedValue(); v != "" {
						if err := l.MapCredential(ctx, v); err != nil {
							return err
						}
					}
				}
				// Renaming last keeps every write above addressed by the name the server still
				// has; see propPage.renames.
				if nameRow != nil && nameRow.Dirty() {
					if err := l.Rename(ctx, nameRow.Value()); err != nil {
						return err
					}
					commitRename(ctx, loginName, nameRow.Value())
				}
				return nil
			}
			return f, apply, nil
		},
	}
}

// loginPolicyError refuses, before Apply sends anything, the General page's
// password-policy combinations SQL Server refuses: expiration without policy
// (Msg 15122), MUST_CHANGE without both (gosmo turns both on with it, so an
// unticked one would be silently overridden), and either turned off on a login
// that must change its password with no new password set in the same Apply
// (Msg 15128 — a new password clears the flag, so gosmo can sequence that one).
//
// It also refuses Unlock, or a change to "must change", with no new password:
// ALTER LOGIN takes UNLOCK and MUST_CHANGE only after PASSWORD =, so Apply
// would send nothing for the box and report success over a login still locked.
func loginPolicyError(policy, expiration, mustChange, unlock, passwordTyped, isMustChange bool) error {
	switch {
	case expiration && !policy:
		return fmt.Errorf("\"Enforce password expiration\" needs \"Enforce password policy\" ticked")
	case passwordTyped && mustChange && !(policy && expiration):
		return fmt.Errorf("\"User must change password at next login\" needs both password policy and expiration enforced")
	case !passwordTyped && isMustChange && !(policy && expiration):
		return fmt.Errorf("this login must change its password at next login, and SQL Server refuses turning password policy or expiration off until it has (Msg 15128); set a new password in the same Apply to do both")
	case !passwordTyped && unlock:
		return fmt.Errorf("\"Unlock login\" needs a new password in the same Apply")
	case !passwordTyped && mustChange != isMustChange:
		return fmt.Errorf("changing \"User must change password at next login\" needs a new password in the same Apply")
	}
	return nil
}

func pageLoginServerRoles(sc *db.ServerConn, loginName *string) propPage {
	return propPage{
		title: "Server Roles",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			roles, err := sc.Server.ServerRoles(ctx)
			if err != nil {
				return nil, nil, err
			}
			ratings := serverRoleRatings(roles, serverPermissionsForRating(ctx, sc))
			text := make([][]string, len(roles))
			values := make([][]bool, len(roles))
			// Every login is in public, which lists no members.
			isMember := func(r *gosmo.ServerRole) bool {
				return r.Name == "public" || slices.Contains(r.Members, *loginName)
			}
			for i, r := range roles {
				text[i] = []string{r.Name, ratings[r.Name].impact}
				values[i] = []bool{isMember(r)}
			}
			rolesGrid := propsheet.NewToggleGrid([]string{"Member", "Role", "Impact"}, []int{0}, 10)
			rolesGrid.SetRows(text, values)
			caps := sc.Capabilities()
			locked := lockRoleRows(rolesGrid, len(roles), func(i int) bool {
				return gate.MayChangeServerRoleMembers(caps, roles[i])
			})
			// public is locked for everyone and says so in its description; the note
			// is about what this connection lacks.
			locked = slices.DeleteFunc(locked, func(i int) bool { return roles[i].Name == "public" })

			roleNameStatic := propsheet.Static("Role name", "")
			descStatic := propsheet.Static("Description", "")
			membersStatic := propsheet.Static("Members", "")
			detail := propsheet.NewStaticBlock(roleNameStatic, descStatic, membersStatic)
			detail.BindGrid(rolesGrid.Grid, func(row int) []string {
				r := roles[row]
				return []string{r.Name, ratings[r.Name].description, strconv.Itoa(len(r.Members))}
			})

			rows := []propsheet.Row{propsheet.Section("Server role membership"), rolesGrid}
			if len(locked) > 0 {
				rows = append(rows, propsheet.Note(serverRolesLockedNote))
			}
			rows = append(rows,
				propsheet.Section("Selected role"),
				roleNameStatic, descStatic, membersStatic,
				propsheet.Note("Membership in sysadmin grants unrestricted control over the SQL Server instance."),
			)
			f := propsheet.NewForm(rows...)

			apply := func(ctx context.Context) error {
				l, err := findLogin(ctx, sc, *loginName)
				if err != nil {
					return err
				}
				for i, v := range rolesGrid.Values() {
					member := v[0]
					if member == isMember(roles[i]) {
						continue
					}
					if member {
						if err := l.Server().ServerRoleRef(roles[i].Name).AddMember(ctx, l.Name); err != nil {
							return err
						}
					} else {
						if err := l.Server().ServerRoleRef(roles[i].Name).RemoveMember(ctx, l.Name); err != nil {
							return err
						}
					}
				}
				return nil
			}
			return f, apply, nil
		},
	}
}

// mapEdit tracks one User Mapping row's pending state: whether the database is
// mapped and, if so, the user's default schema and role membership. Schema and
// role edits need a mapping, so apply skips rows that end up unmapped.
type mapEdit struct {
	dbName     string
	origMapped bool
	mapped     bool
	user       string
	origSchema string
	schema     string
	roleNames  []string
	origRoles  []bool
	roles      []bool

	// roleLocked marks, parallel to roleNames, the roles whose members this
	// connection may not change (gate.MayChangeDatabaseRoleMembers).
	roleLocked []bool
}

// setRoleToggles fills a one-checkbox-per-role toggle grid from the parallel
// name/checked slices both User Mapping pages keep (this one and
// buildNewLoginUserMappingPage's, new_login_pages.go).
func setRoleToggles(g *propsheet.ToggleGridRow, names []string, checked []bool) {
	text := make([][]string, len(names))
	vals := make([][]bool, len(names))
	for i, name := range names {
		text[i] = []string{name}
		vals[i] = []bool{checked[i]}
	}
	g.SetRows(text, vals)
}

// userMappingColumns are the User Mapping grid's columns, shared with
// buildNewLoginUserMappingPage (the same grid).
var userMappingColumns = []string{"Map", "Database", "User", "Schema"}

func mapCell(mapped bool) string {
	if mapped {
		return "[x]"
	}
	return "[ ]"
}

func pageLoginUserMapping(sc *db.ServerConn, loginName *string) propPage {
	return propPage{
		title: "User Mapping",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			l, err := findLogin(ctx, sc, *loginName)
			if err != nil {
				return nil, nil, err
			}
			dbs, err := sc.Server.Databases(ctx)
			if err != nil {
				return nil, nil, err
			}
			edits, err := loginUserMappingEdits(ctx, sc, l, dbs, *loginName)
			if err != nil {
				return nil, nil, err
			}
			return loginUserMappingForm(edits), loginUserMappingApply(sc, loginName, edits), nil
		},
	}
}

// loginUserMappingEdits is the User Mapping page's rows, one per online
// database, as the login is mapped there now.
func loginUserMappingEdits(ctx context.Context, sc *db.ServerConn, l *gosmo.Login, dbs []*gosmo.Database, loginName string) ([]*mapEdit, error) {
	mappings, err := l.UserMappingsIn(ctx, dbs)
	if err != nil {
		return nil, err
	}
	mappingByDB := make(map[string]*gosmo.LoginUserMapping, len(mappings))
	for _, m := range mappings {
		mappingByDB[m.Database] = m
	}

	// One round trip per ONLINE database on top of the one batch UserMappings reads
	// them in, plus two for a capability probe not yet cached, so this page is up
	// to 3N+2 latencies deep. A database whose roles can't be
	// read drops out of the list as an offline one does: one unreadable
	// availability-group secondary must not fail a page with every other database
	// to show.
	return eachDatabase(ctx, onlineDatabases(dbs), func(ctx context.Context, d *gosmo.Database) (*mapEdit, error) {
		m, isMapped := mappingByDB[d.Name]
		user := loginName
		schema := "dbo"
		if isMapped {
			user = m.User
			if m.DefaultSchema != "" {
				schema = m.DefaultSchema
			}
		}
		roles, err := d.Roles(ctx)
		if err != nil {
			return nil, err
		}
		caps := sc.DatabaseCapabilities(ctx, d.Name)
		var roleNames []string
		var origRoles, roleLocked []bool
		for _, r := range roles {
			// public's membership is implicit and ALTER ROLE public ADD/DROP MEMBER is a
			// syntax error; same exclusion as user_props.go's Membership page.
			if r.Name == "public" {
				continue
			}
			roleNames = append(roleNames, r.Name)
			origRoles = append(origRoles, isMapped && slices.Contains(m.Roles, r.Name))
			// Locked, as on New Login: the refusal would arrive after the database
			// user was created.
			roleLocked = append(roleLocked, !gate.MayChangeDatabaseRoleMembers(sc.Capabilities(), caps, d.Name, r))
		}
		return &mapEdit{
			dbName: d.Name, origMapped: isMapped, mapped: isMapped,
			user: user, origSchema: schema, schema: schema,
			roleNames: roleNames, origRoles: origRoles,
			roles:      append([]bool(nil), origRoles...),
			roleLocked: roleLocked,
		}, nil
	})
}

// loginUserMappingForm is the User Mapping page's form: the databases in a
// grid, and the selected one's default schema and role membership below it.
func loginUserMappingForm(edits []*mapEdit) *propsheet.Form {
	rowsFor := func() [][]string {
		rows := make([][]string, len(edits))
		for i, e := range edits {
			// e.schema, not e.origSchema: the redraw after each commit must report what
			// the editor just wrote; the loaded value left an edited schema invisible until
			// Apply.
			rows[i] = []string{mapCell(e.mapped), e.dbName, e.user, e.schema}
		}
		return rows
	}
	grid := propsheet.NewCellToggleGrid(userMappingColumns, 0, func() int { return len(edits) },
		func(row int) { edits[row].mapped = !edits[row].mapped }, rowsFor)

	dbStatic := propsheet.Static("Database", "")
	schemaText := propsheet.Text("Default schema", "", 20)
	rolesGrid := propsheet.NewToggleGrid([]string{"Member", "Role"}, []int{0}, 8)

	selected := -1
	commitCurrent := func() {
		if selected < 0 || selected >= len(edits) {
			return
		}
		e := edits[selected]
		e.schema = schemaText.Value()
		vals := rolesGrid.Values()
		for i := range e.roles {
			if i < len(vals) {
				e.roles[i] = vals[i][0]
			}
		}
	}
	syncFromSelection := func() {
		selected = grid.SelectedRow()
		if selected < 0 || selected >= len(edits) {
			dbStatic.SetValue("")
			schemaText.SetValue("")
			rolesGrid.SetRows(nil, nil)
			return
		}
		e := edits[selected]
		dbStatic.SetValue(e.dbName)
		schemaText.SetValue(e.schema)
		setRoleToggles(rolesGrid, e.roleNames, e.roles)
		lockRoleRows(rolesGrid, len(e.roleLocked), func(i int) bool { return !e.roleLocked[i] })
	}
	reload := propsheet.BindGridDetail(grid, userMappingColumns, rowsFor, commitCurrent, syncFromSelection)

	mappingRow := propsheet.NewGridRow(grid, 10)
	mappingRow.DirtyFn = func() bool {
		for _, e := range edits {
			if e.mapped != e.origMapped || e.schema != e.origSchema {
				return true
			}
			for i := range e.roles {
				if e.roles[i] != e.origRoles[i] {
					return true
				}
			}
		}
		return false
	}
	mappingRow.RevertFn = func() {
		for _, e := range edits {
			e.mapped = e.origMapped
			e.schema = e.origSchema
			e.roles = append([]bool(nil), e.origRoles...)
		}
		// reload, never syncFromSelection directly: reload redraws and reloads the
		// editor *without* committing first. The schema box and role toggles still hold
		// the pre-revert values, so a commit would write the selected row straight back
		// to what Revert undid.
		reload()
	}

	rows := []propsheet.Row{
		propsheet.Section("Users mapped to this login"),
		mappingRow,
		propsheet.Note("Space/Enter (or click) on Map toggles a database's user mapping. A newly mapped database uses the login's own name as the username."),
		propsheet.Section("Selected mapping"),
		dbStatic, schemaText,
		propsheet.Section("Database role membership"),
		rolesGrid,
	}
	// Shown when any database has a locked role, not only the selected one: the
	// form's rows are fixed once built.
	if slices.ContainsFunc(edits, func(e *mapEdit) bool { return slices.Contains(e.roleLocked, true) }) {
		rows = append(rows, propsheet.Note(databaseRolesLockedNote))
	}
	rows = append(rows,
		propsheet.Note("Schema/role changes only take effect for a mapped database. Space/Enter (or click) on Member toggles role membership."),
	)
	f := propsheet.NewForm(rows...)
	f.SetCommit(commitCurrent)
	return f
}

// loginUserMappingApply writes the User Mapping page's edits: the mappings
// first, then each mapped database's default schema and role membership.
func loginUserMappingApply(sc *db.ServerConn, loginName *string, edits []*mapEdit) propApply {
	return func(ctx context.Context) error {
		l, err := findLogin(ctx, sc, *loginName)
		if err != nil {
			return err
		}
		for _, e := range edits {
			if e.mapped == e.origMapped {
				continue
			}
			if e.mapped {
				// The schema goes into the CREATE USER, as New Login does: a separate
				// ALTER would have to read the user back first, and under Script
				// Changes the CREATE is only collected, so that read found no user.
				if err := l.MapToDatabase(ctx, e.dbName, e.user, e.schema); err != nil {
					return err
				}
			} else {
				if err := l.UnmapFromDatabase(ctx, e.dbName); err != nil {
					return err
				}
			}
		}
		for _, e := range edits {
			if !e.mapped {
				continue
			}
			if e.origMapped && e.schema != e.origSchema {
				d, err := sc.Server.DatabaseByName(ctx, e.dbName)
				if err != nil {
					return err
				}
				// UserRef: ALTER USER needs only the name.
				if err := d.UserRef(e.user).SetDefaultSchema(ctx, e.schema); err != nil {
					return err
				}
			}
			var rolesChanged bool
			for i := range e.roles {
				if e.roles[i] != e.origRoles[i] {
					rolesChanged = true
					break
				}
			}
			if !rolesChanged {
				continue
			}
			d, err := sc.Server.DatabaseByName(ctx, e.dbName)
			if err != nil {
				return err
			}
			for i, name := range e.roleNames {
				if e.roles[i] == e.origRoles[i] {
					continue
				}
				if e.roles[i] {
					if err := d.RoleRef(name).AddMember(ctx, e.user); err != nil {
						return err
					}
				} else {
					if err := d.RoleRef(name).RemoveMember(ctx, e.user); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
}

func pageLoginSecurables(sc *db.ServerConn, loginName *string) propPage {
	return propPage{
		title: "Securables",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			return pagePrincipalServerPermissions(sc, *loginName).load(ctx)
		},
	}
}

var connectPermissionItems = []string{"Grant", "Deny", "Default"}

// connectPermissionState is the permission state a connectPermissionItems
// choice stands for, given the state CONNECT SQL loaded with. The page has no
// "Grant With Grant" choice, so "Grant" over a loaded GRANT_WITH_GRANT_OPTION
// is that state unchanged and must not issue REVOKE GRANT OPTION FOR. Apply goes
// through applyPermChange with the loaded state as orig: a DENY or REVOKE away
// from WITH GRANT OPTION needs CASCADE (Msg 4611 without it).
func connectPermissionState(orig gosmo.PermissionState, selected int) gosmo.PermissionState {
	switch selected {
	case 0:
		if orig == permStateGrantWith {
			return permStateGrantWith
		}
		return permStateGrant
	case 1:
		return permStateDeny
	default:
		return permStateNone
	}
}

func pageLoginStatus(sc *db.ServerConn, loginName *string) propPage {
	return propPage{
		title: "Status",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			l, err := findLogin(ctx, sc, *loginName)
			if err != nil {
				return nil, nil, err
			}
			det, err := l.Details(ctx)
			if err != nil {
				return nil, nil, err
			}
			lastLogin := "Unknown"
			if !det.LastLogin.IsZero() {
				lastLogin = formatSQLDate(det.LastLogin)
			}
			badPasswordTime := "-"
			if !det.BadPasswordTime.IsZero() {
				badPasswordTime = formatSQLDate(det.BadPasswordTime)
			}

			sessions, err := sc.Server.ActiveSessions(ctx, gosmo.AllSessions)
			if err != nil {
				return nil, nil, err
			}
			// A Windows session can report its login in a different case from
			// sys.server_principals (connectedLoginIndex), so compare as the server does.
			activeSessions, collation := 0, serverCollation(sc)
			for _, s := range sessions {
				if gosmo.SameName(collation, s.LoginName, *loginName) {
					activeSessions++
				}
			}

			connectOrig := det.ConnectSQLState
			connectIdx := 2 // Default
			switch connectOrig {
			case permStateGrant, permStateGrantWith:
				connectIdx = 0
			case permStateDeny:
				connectIdx = 1
			}
			connectRow := propsheet.Radio("Permission to connect to database engine", connectPermissionItems, connectIdx)
			enabledRow := propsheet.Radio("Login", []string{"Enabled", "Disabled"}, boolIdx(l.IsDisabled))

			f := propsheet.NewForm(
				propsheet.Section("Permission to connect to database engine"),
				connectRow,
				propsheet.Section("Login"),
				enabledRow,
				propsheet.Section("SQL login status"),
				propsheet.Static("Is locked out", boolStr(det.IsLocked)),
				propsheet.Static("Password expired", boolStr(det.IsExpired)),
				propsheet.Static("Password policy checked", boolStr(det.IsPolicyChecked)),
				propsheet.Static("Last password set", formatSQLDate(det.PasswordLastSet)),
				propsheet.Static("Last successful login", lastLogin),
				propsheet.Static("Failed login count", strconv.Itoa(det.BadPasswordCount)),
				propsheet.Static("Bad password time", badPasswordTime),
				propsheet.Section("Active sessions"),
				propsheet.Static("Active sessions", strconv.Itoa(activeSessions)),
				propsheet.Note("Unlock and password reset are on the General page (set a new password there)."),
			)

			apply := func(ctx context.Context) error {
				l, err := findLogin(ctx, sc, *loginName)
				if err != nil {
					return err
				}
				if connectRow.Dirty() {
					current := connectPermissionState(connectOrig, connectRow.Selected())
					if err := applyPermChange(ctx, serverPermApply(sc.Server), connectOrig, current, "CONNECT SQL", *loginName); err != nil {
						return err
					}
				}
				if enabledRow.Dirty() {
					if err := l.SetEnabled(ctx, enabledRow.Selected() == 0); err != nil {
						return err
					}
				}
				return nil
			}
			return f, apply, nil
		},
	}
}
