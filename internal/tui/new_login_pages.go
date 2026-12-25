package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/slicex"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/propsheet"
)

// serverDefaultLangItem is the Default language row's sentinel for "don't set
// DEFAULT_LANGUAGE; let the server's default apply", the nil-means-omit
// convention noneItem/credItems use on Login Properties' Credential row.
const serverDefaultLangItem = "(Server default)"

// nloginSources are the General page's Authentication options in radio order.
// The labels match loginAuthLabel's wording (login_props.go), so a login created
// here and reopened in Login Properties describes itself the same way.
type nloginSource struct {
	label  string
	source gosmo.LoginSource
}

var nloginSources = []nloginSource{
	{"SQL Server Authentication", gosmo.LoginSourceSQL},
	{"Windows Authentication", gosmo.LoginSourceWindows},
	{"Microsoft Entra Authentication", gosmo.LoginSourceExternalProvider},
	{"Mapped to a certificate", gosmo.LoginSourceCertificate},
	{"Mapped to an asymmetric key", gosmo.LoginSourceAsymmetricKey},
}

// nloginSourcesFor is nloginSources on this server: Entra is left off where
// entraPrincipalsOffered says the server refuses it.
func nloginSourcesFor(sc *db.ServerConn) []nloginSource {
	var info *gosmo.ServerInfo
	if sc != nil && sc.Server != nil {
		info = sc.Server.Info()
	}
	var out []nloginSource
	for _, src := range nloginSources {
		if src.source == gosmo.LoginSourceExternalProvider && !entraPrincipalsOffered(info) {
			continue
		}
		out = append(out, src)
	}
	return out
}

// nloginNoMappable is the Mapped-object picker's content for a source that maps
// to nothing, and for one that does when the instance offers no candidate. It is
// never a name, so the apply's "pick one" refusal cannot be satisfied by leaving
// the picker alone.
const nloginNoMappable = "(None)"

// buildNewLoginGeneralPage builds the General page: identity (name,
// authentication source and what it needs), password/policy (SQL Server auth
// only), and defaults (database, language). Windows logins are typed as
// "DOMAIN\name"; there is no principal-browse picker.
//
// The Authentication group drives the rest of the page through
// RadioRow.SetOnChange: rows a source does not use are disabled or emptied
// rather than left inviting input CREATE LOGIN cannot carry. gosmo refuses every
// such combination too, so the gating is honesty about what will be sent, not
// the only check.
func buildNewLoginGeneralPage(sc *db.ServerConn, pf *nloginPrefetch) (*propsheet.Form, propApply, *propsheet.TextRow) {
	nameField := propsheet.Text("Login name", "", 30)
	sources := nloginSourcesFor(sc)
	labels := slicex.Map(sources, func(src nloginSource) string { return src.label })
	authRow := propsheet.Radio("Authentication", labels, 0)
	source := func() gosmo.LoginSource { return sources[authRow.Selected()].source }

	// The object id is optional even for an Entra login: with none, SQL Server
	// resolves the name against the directory itself. It is needed only for a
	// display name the directory cannot resolve.
	objectIDRow := propsheet.Text("Entra object ID", "", 36)
	mappedRow := propsheet.Select("Mapped to", []string{nloginNoMappable}, 0)

	passwordRow := propsheet.Password("Password", 20)
	confirmRow := propsheet.Password("Confirm password", 20)
	// Whether a password is required depends on authRow, a sibling, and
	// Form.Validate only runs a row's validator while that row is dirty, so an
	// untouched-but-required password can't be caught here (the apply closure checks
	// it). This validator guards only what needs live dirty-gating: a typed password
	// that doesn't match its confirmation.
	passwordRow.SetValidate(func(v string) error {
		if source() != gosmo.LoginSourceSQL {
			return nil // only a SQL login has a password
		}
		if v != confirmRow.Value() {
			return fmt.Errorf("passwords do not match")
		}
		return nil
	})

	policyRow := propsheet.Check("Enforce password policy", true)
	expirationRow := propsheet.Check("Enforce password expiration", false)
	mustChangeRow := propsheet.Check("Must change password at next login", false)

	defaultDBRow := propsheet.Select("Default database", pf.dbNames, indexOf(pf.dbNames, "master"))
	langItems := append([]string{serverDefaultLangItem}, pf.langNames...)
	defaultLangRow := propsheet.Select("Default language", langItems, 0)

	// syncSource repoints the source-specific rows at the selected source. Password
	// and object id are TextRows and can be disabled outright; the Mapped-to picker
	// has its items replaced, since a stale certificate name left under "Windows
	// Authentication" is what the apply would otherwise have to guess about.
	syncSource := func() {
		src := source()
		isSQL := src == gosmo.LoginSourceSQL
		passwordRow.SetEnabled(isSQL)
		confirmRow.SetEnabled(isSQL)
		objectIDRow.SetEnabled(src == gosmo.LoginSourceExternalProvider)

		var items []string
		switch src {
		case gosmo.LoginSourceCertificate:
			items = pf.certNames
		case gosmo.LoginSourceAsymmetricKey:
			items = pf.asymKeyNames
		}
		if len(items) == 0 {
			items = []string{nloginNoMappable}
		}
		mappedRow.SetItems(items)
	}
	authRow.SetOnChange(func(int) { syncSource() })
	syncSource()

	f := propsheet.NewForm(
		propsheet.Section("Login identity"),
		nameField, authRow,
		objectIDRow, mappedRow,
		propsheet.Note("Type a Windows login as DOMAIN\\name. An Entra object ID is only needed when the display name is ambiguous in the directory."),
		propsheet.Section("Password"),
		passwordRow, confirmRow,
		policyRow, expirationRow, mustChangeRow,
		propsheet.Note("Password fields apply to SQL Server Authentication only."),
		propsheet.Section("Defaults"),
		defaultDBRow, defaultLangRow,
		propsheet.Note("A login mapped to a certificate or asymmetric key has no default database or language — SQL Server refuses both."),
	)

	apply := func(ctx context.Context) error {
		name := strings.TrimSpace(nameField.Value())
		src := source()
		isSQL := src == gosmo.LoginSourceSQL
		mapped := src == gosmo.LoginSourceCertificate || src == gosmo.LoginSourceAsymmetricKey

		password := ""
		if isSQL {
			password = passwordRow.Value()
			if password == "" {
				return fmt.Errorf("a password is required for SQL Server Authentication")
			}
		}
		opts := &gosmo.CreateLoginRequest{Name: name, Password: password, Source: src, MustChange: isSQL && mustChangeRow.Checked()}
		if src == gosmo.LoginSourceExternalProvider {
			opts.ObjectID = strings.TrimSpace(objectIDRow.Value())
		}
		if mapped {
			// Refused rather than dropped: the user picked a database or language on a page
			// that then sent neither, and SQL Server's own message would arrive after the
			// login exists.
			if defaultDBRow.Dirty() || defaultLangRow.Dirty() {
				return fmt.Errorf("a login mapped to a certificate or asymmetric key cannot have a default database or language")
			}
			if mappedRow.Value() == nloginNoMappable {
				return fmt.Errorf("select the %s this login maps to", mappedNoun(src))
			}
			if src == gosmo.LoginSourceCertificate {
				opts.CertificateName = mappedRow.Value()
			} else {
				opts.AsymmetricKeyName = mappedRow.Value()
			}
		}
		if !mapped && defaultDBRow.Dirty() {
			opts.DefaultDatabase = defaultDBRow.Value()
		}
		if !mapped && defaultLangRow.Dirty() {
			opts.DefaultLanguage = langItems[defaultLangRow.Selected()]
		}
		// The policy rides in the CREATE, not a follow-up ALTER: CREATE runs under
		// CHECK_POLICY = ON otherwise and refuses a weak password (Msg 15118) before the
		// ALTER could turn it off. An untouched row is left nil for the server default.
		if isSQL && policyRow.Dirty() {
			opts.CheckPolicy = new(policyRow.Checked())
		}
		if isSQL && expirationRow.Dirty() {
			opts.CheckExpiration = new(expirationRow.Checked())
		}
		_, err := sc.Server.CreateLogin(ctx, *opts)
		return err
	}
	return f, apply, nameField
}

// mappedNoun names the object a mapped source maps to, for the refusal when
// nothing is picked.
func mappedNoun(src gosmo.LoginSource) string {
	if src == gosmo.LoginSourceCertificate {
		return "certificate"
	}
	return "asymmetric key"
}

// buildNewLoginServerRolesPage reuses Login Properties' Server Roles page idiom
// (pageLoginServerRoles, login_props.go) minus the "already a member" diff: the
// login doesn't exist, so every checked row is a pending ADD. public is excluded
// (implicit, mandatory membership; see nloginDBRoles). A role the login may not
// change is locked there and here: its refusal would arrive after the login was
// created.
func buildNewLoginServerRolesPage(sc *db.ServerConn, pf *nloginPrefetch, loginName func() string) (*propsheet.Form, propApply) {
	var toggleable []*gosmo.ServerRole
	for _, r := range pf.serverRoles {
		if r.Name == "public" {
			continue
		}
		toggleable = append(toggleable, r)
	}
	ratings := serverRoleRatings(pf.serverRoles, pf.serverPerms)
	text := make([][]string, len(toggleable))
	values := make([][]bool, len(toggleable))
	for i, r := range toggleable {
		text[i] = []string{r.Name, ratings[r.Name].impact}
		values[i] = []bool{false}
	}
	rolesGrid := propsheet.NewToggleGrid([]string{"Member", "Role", "Impact"}, []int{0}, 10)
	rolesGrid.SetRows(text, values)
	caps := sc.Capabilities()
	locked := lockRoleRows(rolesGrid, len(toggleable), func(i int) bool {
		return gate.MayChangeServerRoleMembers(caps, toggleable[i])
	})

	roleNameStatic := propsheet.Static("Role name", "")
	descStatic := propsheet.Static("Description", "")
	detail := propsheet.NewStaticBlock(roleNameStatic, descStatic)
	detail.BindGrid(rolesGrid.Grid, func(row int) []string {
		r := toggleable[row]
		return []string{r.Name, ratings[r.Name].description}
	})

	rows := []propsheet.Row{propsheet.Section("Server role membership"), rolesGrid}
	if len(locked) > 0 {
		rows = append(rows, propsheet.Note(serverRolesLockedNote))
	}
	rows = append(rows,
		propsheet.Note("public is granted to every login automatically and cannot be removed."),
		propsheet.Section("Selected role"),
		roleNameStatic, descStatic,
		propsheet.Note("Membership in sysadmin grants unrestricted control over the SQL Server instance."),
	)
	f := propsheet.NewForm(rows...)

	apply := func(ctx context.Context) error {
		name := loginName()
		for i, v := range rolesGrid.Values() {
			if !v[0] {
				continue
			}
			if err := sc.Server.ServerRoleRef(toggleable[i].Name).AddMember(ctx, name); err != nil {
				return err
			}
		}
		return nil
	}
	return f, apply
}

// nloginMapRow tracks one User Mapping row's pending state for a login that
// doesn't exist yet. Unlike Login Properties' mapEdit (login_props.go) there is
// no "already mapped" baseline, and the user is always the new login's own name
// (plain CREATE USER [login] FOR LOGIN [login], the default Login Properties
// falls back to), so it isn't a separately editable field.
type nloginMapRow struct {
	dbName    string
	mapped    bool
	schema    string
	roleNames []string
	roles     []bool

	// roleLocked is nloginDBRoles.roleLocked.
	roleLocked []bool

	// schemaNames is the database's own schema list for the Default schema picker,
	// held per row because it differs per database.
	schemaNames []string
}

// schemaItemsFor is a database's schema list as picker items, never empty: a
// database whose schemas couldn't be listed still needs a usable default.
func schemaItemsFor(names []string) []string {
	if len(names) == 0 {
		return []string{"dbo"}
	}
	return names
}

// defaultSchemaFor picks the schema a newly mapped user starts on: dbo where it
// exists (every ordinary database), else the first schema the database has.
func defaultSchemaFor(names []string) string {
	if slices.Contains(names, "dbo") || len(names) == 0 {
		return "dbo"
	}
	return names[0]
}

// buildNewLoginUserMappingPage adapts loginUserMappingForm's grid/role idiom
// (login_props.go) for a login that doesn't exist yet: every row starts
// unmapped, and only checked rows get an apply-time CREATE USER/ALTER ROLE ADD
// MEMBER.
func buildNewLoginUserMappingPage(sc *db.ServerConn, pf *nloginPrefetch, loginName func() string) (*propsheet.Form, propApply) {
	rows := slicex.Map(pf.dbRoles, func(dr nloginDBRoles) *nloginMapRow {
		return &nloginMapRow{
			dbName: dr.dbName, schema: defaultSchemaFor(dr.schemaNames),
			schemaNames: dr.schemaNames,
			roleNames:   dr.roleNames, roles: make([]bool, len(dr.roleNames)),
			roleLocked: dr.roleLocked,
		}
	})

	// The User column shows a fixed placeholder rather than loginName(): this page's
	// Form is built once, synchronously, right after the dialog opens (see
	// NewLoginDialog.buildPages), possibly before a login name is typed on General,
	// and grid text set via SetData isn't recomputed on revisit. loginName() is read
	// fresh at apply time.
	const userPlaceholder = "(same as login name)"
	rowsFor := func() [][]string {
		return slicex.Map(rows, func(e *nloginMapRow) []string {
			return []string{mapCell(e.mapped), e.dbName, userPlaceholder, e.schema}
		})
	}
	grid := propsheet.NewCellToggleGrid(userMappingColumns, 0, func() int { return len(rows) },
		func(row int) { rows[row].mapped = !rows[row].mapped }, rowsFor)

	dbStatic := propsheet.Static("Database", "")
	// A picker over the selected database's own schemas, not a text box: the schema
	// must exist in *that* database, and a typo surfaced only as a failed CREATE USER
	// at apply.
	schemaPick := propsheet.Select("Default schema", []string{"dbo"}, 0)
	rolesGrid := propsheet.NewToggleGrid([]string{"Member", "Role"}, []int{0}, 8)

	selected := -1
	commitCurrent := func() {
		if selected < 0 || selected >= len(rows) {
			return
		}
		e := rows[selected]
		e.schema = schemaPick.Value()
		vals := rolesGrid.Values()
		for i := range e.roles {
			if i < len(vals) {
				e.roles[i] = vals[i][0]
			}
		}
	}
	syncFromSelection := func() {
		selected = grid.SelectedRow()
		if selected < 0 || selected >= len(rows) {
			dbStatic.SetValue("")
			schemaPick.SetItems([]string{"dbo"})
			rolesGrid.SetRows(nil, nil)
			return
		}
		e := rows[selected]
		dbStatic.SetValue(e.dbName)
		schemaPick.SetItems(schemaItemsFor(e.schemaNames))
		schemaPick.SetSelected(indexOf(schemaPick.Items(), e.schema))
		setRoleToggles(rolesGrid, e.roleNames, e.roles)
		lockRoleRows(rolesGrid, len(e.roleLocked), func(i int) bool { return !e.roleLocked[i] })
	}
	reload := propsheet.BindGridDetail(grid, userMappingColumns, rowsFor, commitCurrent, syncFromSelection)
	onDetailEdit([]propsheet.Row{schemaPick}, func() {
		commitCurrent()
		redrawGrid(grid, userMappingColumns, rowsFor())
	})

	mappingRow := propsheet.NewGridRow(grid, 10)
	mappingRow.DirtyFn = func() bool {
		return slices.ContainsFunc(rows, func(e *nloginMapRow) bool { return e.mapped })
	}
	mappingRow.RevertFn = func() {
		for _, e := range rows {
			e.mapped = false
			e.schema = defaultSchemaFor(e.schemaNames)
			for i := range e.roles {
				e.roles[i] = false
			}
		}
		// reload, never syncFromSelection directly: reload redraws and reloads the
		// editor *without* committing first. The schema picker and role toggles still
		// hold the pre-revert values, so a commit would write the selected row straight
		// back to what Revert undid.
		reload()
	}

	formRows := []propsheet.Row{
		propsheet.Section("Users mapped to this login"),
		mappingRow,
		propsheet.Note("Space/Enter (or click) on Map toggles a database's user mapping. A newly mapped database uses the login's own name as the username."),
		propsheet.Section("Selected mapping"),
		dbStatic, schemaPick,
		propsheet.Section("Database role membership"),
		rolesGrid,
	}
	// Shown when any database has a locked role, not only the selected one: the
	// form's rows are fixed once built.
	if slices.ContainsFunc(rows, func(e *nloginMapRow) bool { return slices.Contains(e.roleLocked, true) }) {
		formRows = append(formRows, propsheet.Note(databaseRolesLockedNote))
	}
	formRows = append(formRows,
		propsheet.Note("Schema/role changes only take effect for a mapped database. Space/Enter (or click) on Member toggles role membership."),
	)
	f := propsheet.NewForm(formRows...)
	f.SetCommit(commitCurrent)

	apply := func(ctx context.Context) error {
		name := loginName()
		l := sc.Server.LoginRef(name)
		for _, e := range rows {
			if !e.mapped {
				continue
			}
			if err := l.MapToDatabase(ctx, e.dbName, name, e.schema); err != nil {
				return err
			}
		}
		for _, e := range rows {
			if !e.mapped {
				continue
			}
			var rolesChanged bool
			for _, checked := range e.roles {
				if checked {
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
			for i, roleName := range e.roleNames {
				if !e.roles[i] {
					continue
				}
				if err := d.RoleRef(roleName).AddMember(ctx, name); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return f, apply
}

// buildNewServerPrincipalSecurablesPage reuses Login Properties' Securables
// page idiom (pagePrincipalSecurables, login_props.go): same single SERVER-scope
// securable model and permission-state cycling grid, seeded with no explicit
// permissions since the principal doesn't exist yet. New Login and New Server
// Role both use it; principalName returns the typed name of either.
func buildNewServerPrincipalSecurablesPage(sc *db.ServerConn, principalName func() string) (*propsheet.Form, propApply) {
	catalog := gosmo.ServerPermissionNames()
	type secEdit struct {
		permission string
		current    gosmo.PermissionState
	}
	edits := slicex.Map(catalog, func(perm string) *secEdit { return &secEdit{permission: perm} })

	rowsFor := func() [][]string {
		return slicex.Map(edits, func(e *secEdit) []string { return []string{e.permission, displayPermState(e.current)} })
	}
	grid := propsheet.NewCellToggleGrid(permissionStateColumns, 1, func() int { return len(edits) },
		func(row int) { edits[row].current = nextPermState(edits[row].current) }, rowsFor)

	gridRow := propsheet.NewGridRow(grid, 12)
	gridRow.DirtyFn = func() bool {
		return slices.ContainsFunc(edits, func(e *secEdit) bool { return e.current != permStateNone })
	}
	gridRow.RevertFn = func() {
		for _, e := range edits {
			e.current = permStateNone
		}
		redrawGrid(grid, permissionStateColumns, rowsFor())
	}

	f := propsheet.NewForm(
		propsheet.Section("Explicit server-level permissions"),
		gridRow,
		propsheet.Note(permStateCycleNote+" Database and endpoint securables aren't modeled here yet."),
	)

	apply := func(ctx context.Context) error {
		name := principalName()
		for _, e := range edits {
			// From no entry, so Grant With Grant goes out as GRANT … WITH
			// GRANT OPTION: the state is not a verb, and gosmo refuses it as one.
			if err := applyPermChange(ctx, serverPermApply(sc.Server), permStateNone, e.current, e.permission, name); err != nil {
				return err
			}
		}
		return nil
	}
	return f, apply
}

// buildNewLoginStatusPage reuses Login Properties' Status page idiom
// (pageLoginStatus, login_props.go) minus every read-only server-reported stat
// (last login, bad password count, ...) that doesn't exist for an uncreated
// login. Baselines are SQL Server's defaults for a bare CREATE LOGIN: no
// explicit CONNECT SQL grant/deny (public's implicit grant covers it), enabled.
func buildNewLoginStatusPage(sc *db.ServerConn, loginName func() string) (*propsheet.Form, propApply) {
	connectRow := propsheet.Radio("Permission to connect to database engine", connectPermissionItems, 2)
	enabledRow := propsheet.Radio("Login", []string{"Enabled", "Disabled"}, 0)

	f := propsheet.NewForm(
		propsheet.Section("Permission to connect to database engine"),
		connectRow,
		propsheet.Section("Login"),
		enabledRow,
		propsheet.Note("A new login is created enabled by default; disabling it takes effect immediately after creation."),
	)

	apply := func(ctx context.Context) error {
		name := loginName()
		// Default is a no-op here: a new login has no explicit entry to revoke, and
		// applyPermChange sends nothing for none -> none.
		if connectRow.Dirty() {
			current := connectPermissionState(permStateNone, connectRow.Selected())
			if err := applyPermChange(ctx, serverPermApply(sc.Server), permStateNone, current, "CONNECT SQL", name); err != nil {
				return err
			}
		}
		if enabledRow.Dirty() && enabledRow.Selected() == 1 {
			if err := sc.Server.LoginRef(name).SetEnabled(ctx, false); err != nil {
				return err
			}
		}
		return nil
	}
	return f, apply
}
