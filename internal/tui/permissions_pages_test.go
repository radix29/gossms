package tui

import (
	"context"
	"database/sql/driver"
	"slices"
	"strings"
	"testing"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
)

// Five Properties pages hand buildPermissionsMatrix a different principal
// list, permission catalog and apply func, and are otherwise the same editor:
// Server Properties > Permissions, Database Properties > Permissions, and the
// Permissions page of Schema, Table and Sequence Properties. The matrix itself is
// covered by server_permissions_page_test.go, which drives the single-principal
// form; what is untested is each page's own wiring, and that is where the
// damage is. All five write GRANT/DENY/REVOKE, and the scope is carried by the
// apply func alone — a page wired to the wrong one grants on the whole database
// what the user granted on one table, and the grid shows the change it asked
// for either way.

const permDatabase = "appdb"

// permPrincipalResponses are the users, roles and application role every
// database-scoped page here lists. Two of each, so the principal acted on is never the first row and
// never the only one of its kind: a page that ignored the principal grid
// entirely would pass against a one-principal fake.
func permPrincipalResponses() []fakeResponse {
	users := fakeResponse{match: usersListRead, db: permDatabase, cols: 11, rows: userListRows(
		[]driver.Value{"appreader", int64(5), "SQL_USER", "dbo", time.Time{}, time.Time{}, "INSTANCE"},
		[]driver.Value{"appwriter", int64(6), "SQL_USER", "dbo", time.Time{}, time.Time{}, "INSTANCE"},
	)}
	roles := fakeResponse{match: "WHERE  r.type = 'R'", db: permDatabase, cols: 5, rows: [][]driver.Value{
		{"db_datareader", int64(7), true, "dbo", nil},
		{"reporting", int64(8), false, "dbo", nil},
	}}
	appRoles := fakeResponse{match: "WHERE  type = 'A'", db: permDatabase, cols: 5, rows: [][]driver.Value{
		{permAppRole, "dbo", int64(9), time.Time{}, time.Time{}},
	}}
	return []fakeResponse{principalsResponse(users, roles, appRoles)}
}

// permAppRole is the application role every database-scoped page must list
// beside the users and roles (review A1: none of them did).
const permAppRole = "billing_app"

// permEntryResponse answers whichever sys.database_permissions read the page
// under test runs — all three share a SELECT list and differ only in their
// WHERE, so one response covers each page in turn.
func permEntryResponse(match string, rows ...[]driver.Value) fakeResponse {
	return fakeResponse{match: match, db: permDatabase, cols: 5, rows: rows}
}

// matrixGrids returns the page's two grids in layout order: principals on top,
// that principal's permissions below.
func matrixGrids(t *testing.T, f *propsheet.Form) (*controls.DataGrid, *propsheet.GridRow) {
	t.Helper()
	var grids []*propsheet.GridRow
	for _, r := range f.Rows() {
		if gr, ok := r.(*propsheet.GridRow); ok {
			grids = append(grids, gr)
		}
	}
	if len(grids) != 2 {
		t.Fatalf("this page has %d grids, want the principal grid and the permission grid", len(grids))
	}
	return grids[0].Grid, grids[1]
}

// permScope is one of the five pages, named by what its writes are scoped to.
type permScope struct {
	name string
	// page builds the page under test.
	page func(sc *db.ServerConn) propPage
	// extra is the permission read the page runs, on top of the shared
	// principal lists.
	extra fakeResponse
	// permission is a name from this scope's catalog, and on is the ON clause
	// its statements must carry — empty for a scope that has none.
	permission string
	on         string
	// catalog is the permission list the page must offer: the class's own,
	// which is all that tells a table's page from a sequence's apart (both
	// write ON [schema].[name]).
	catalog []string
}

func permScopes() []permScope {
	return []permScope{{
		name:       "database",
		page:       func(sc *db.ServerConn) propPage { return pageDatabasePermissions(sc, permDatabase) },
		extra:      permEntryResponse("dp.class_desc = 'DATABASE'"),
		permission: "ALTER ANY SCHEMA",
		catalog:    gosmo.DatabasePermissionNames(),
	}, {
		name:       "schema",
		page:       func(sc *db.ServerConn) propPage { return pageSchemaPermissions(sc, permDatabase, "sales") },
		extra:      permEntryResponse("dp.class_desc = 'SCHEMA'"),
		permission: "EXECUTE",
		on:         "ON SCHEMA::[sales]",
		catalog:    gosmo.SecurableSchema.PermissionNames(),
	}, {
		name: "table",
		page: func(sc *db.ServerConn) propPage {
			return pageObjectPermissions(sc, permDatabase, gosmo.SecurableTable, "sales", "Orders")
		},
		extra:      permEntryResponse("dp.major_id = OBJECT_ID(@p1)"),
		permission: "UPDATE",
		on:         "ON [sales].[Orders]",
		catalog:    gosmo.SecurableTable.PermissionNames(),
	}, {
		name: "sequence",
		page: func(sc *db.ServerConn) propPage {
			return pageObjectPermissions(sc, permDatabase, gosmo.SecurableSequence, "sales", "OrderNo")
		},
		extra:      permEntryResponse("dp.major_id = OBJECT_ID(@p1)"),
		permission: "UPDATE",
		on:         "ON [sales].[OrderNo]",
		catalog:    gosmo.SecurableSequence.PermissionNames(),
	}}
}

// loadPermScope loads one scope's page and checks it actually listed its
// principals — an under-scripted fake yields an empty grid, on which every
// assertion below passes for the wrong reason.
func loadPermScope(t *testing.T, s permScope) (*gFake, propApply, *propsheet.Form) {
	t.Helper()
	responses := append([]fakeResponse{dbByNameResp(permDatabase, 5), s.extra}, permPrincipalResponses()...)
	sc, inst := newGConn(t, responses...)
	form, apply := loadPageG(t, s.page(sc), inst)
	principals, _ := matrixGrids(t, form)
	if principals.Row(3) == nil {
		t.Fatal("the principal grid has fewer than four rows — the fake is under-scripted, not the page wrong")
	}
	return inst, apply, form
}

// TestPermissionsMatrixWritesAtItsOwnScope is the claim each of these pages
// makes and none of them could previously be caught getting wrong. The verb
// and permission are the matrix's, already covered; the ON clause is the
// page's, and it is the difference between granting UPDATE on one table and
// granting it on every table in the database.
func TestPermissionsMatrixWritesAtItsOwnScope(t *testing.T) {
	for _, s := range permScopes() {
		t.Run(s.name, func(t *testing.T) {
			inst, apply, form := loadPermScope(t, s)

			principals, perms := matrixGrids(t, form)
			selectGridRow(t, principals, 0, "reporting")
			cyclePermTo(t, perms, permRowIndex(t, perms, s.permission), "Grant")

			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}
			want := "GRANT " + s.permission + " TO [reporting]"
			if s.on != "" {
				want = "GRANT " + s.permission + " " + s.on + " TO [reporting]"
			}
			assertOneStatementIn(t, inst, permDatabase, want)
		})
	}
}

// TestPermissionsMatrixOffersItsOwnCatalog. Table and sequence share one page
// builder (pageObjectPermissions) and the same ON clause, so the permission
// list is the only thing that differs between them: a builder that ignored its
// class would offer SELECT on a sequence and write a GRANT the server refuses.
func TestPermissionsMatrixOffersItsOwnCatalog(t *testing.T) {
	for _, s := range permScopes() {
		t.Run(s.name, func(t *testing.T) {
			_, _, form := loadPermScope(t, s)
			_, perms := matrixGrids(t, form)
			var got []string
			for i := 0; perms.Grid.Row(i) != nil; i++ {
				got = append(got, perms.Grid.Row(i)[0])
			}
			if !slices.Equal(got, s.catalog) {
				t.Errorf("offers %v\nwant %v", got, s.catalog)
			}
		})
	}
}

// TestPermissionsMatrixActsOnTheSelectedPrincipal. The page holds one edit
// slice per principal and applies all of them, so a page that wrote the grid's
// selection back onto the wrong principal grants a permission to somebody the
// user never picked — and the grid, which redraws from the page's own edit
// state, shows exactly what was asked for.
func TestPermissionsMatrixActsOnTheSelectedPrincipal(t *testing.T) {
	for _, s := range permScopes() {
		t.Run(s.name, func(t *testing.T) {
			inst, apply, form := loadPermScope(t, s)

			principals, perms := matrixGrids(t, form)
			// The second user, not the first, and a user rather than a role:
			// databasePermPrincipals concatenates the two lists, and an
			// off-by-one between them lands on the other kind.
			selectGridRow(t, principals, 0, "appwriter")
			cyclePermTo(t, perms, permRowIndex(t, perms, s.permission), "Deny")

			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}
			stmts := inst.StatementsIn(permDatabase)
			if len(stmts) != 1 {
				t.Fatalf("want exactly one statement, got %d:\n%s", len(stmts), strings.Join(stmts, "\n"))
			}
			if !strings.Contains(stmts[0], "TO [appwriter]") {
				t.Errorf("wrote:\n%s\nwant it to name the selected principal", stmts[0])
			}
			if !strings.HasPrefix(stmts[0], "DENY ") {
				t.Errorf("wrote:\n%s\nwant a DENY", stmts[0])
			}
		})
	}
}

// TestPermissionsMatrixReadsStateOntoTheRightPrincipal. Every page fills the
// matrix from one flat list of entries keyed by principal *and* permission, so
// an entry attributed to the wrong principal shows another user's DENY as this
// one's — and Apply then leaves it there, because the page believes it is the
// server's own state.
func TestPermissionsMatrixReadsStateOntoTheRightPrincipal(t *testing.T) {
	s := permScopes()[0] // database scope; the fill is shared by all five
	s.extra = permEntryResponse("dp.class_desc = 'DATABASE'",
		[]driver.Value{"appreader", "SQL_USER", "dbo", s.permission, "DENY"},
	)
	_, _, form := loadPermScope(t, s)

	principals, perms := matrixGrids(t, form)
	selectGridRow(t, principals, 0, "appreader")
	if got := perms.Grid.Row(permRowIndex(t, perms, s.permission))[1]; got != "Deny" {
		t.Errorf("appreader's %s shows as %q, want Deny", s.permission, got)
	}

	selectGridRow(t, principals, 0, "appwriter")
	if got := perms.Grid.Row(permRowIndex(t, perms, s.permission))[1]; got != "(none)" {
		t.Errorf("appwriter's %s shows as %q: another principal's entry was read onto this row", s.permission, got)
	}
}

// TestPermissionsMatrixGrantsToAnApplicationRole. An application role is a
// grantee like any other (GRANT … TO [approle]); every database-scope page
// once offered only users and roles, so it could be granted nothing.
func TestPermissionsMatrixGrantsToAnApplicationRole(t *testing.T) {
	for _, s := range permScopes() {
		t.Run(s.name, func(t *testing.T) {
			inst, apply, form := loadPermScope(t, s)

			principals, perms := matrixGrids(t, form)
			selectGridRow(t, principals, 0, permAppRole)
			if got := principals.Row(principals.SelectedRow())[1]; got != "APPLICATION_ROLE" {
				t.Errorf("%s typed %q, want APPLICATION_ROLE", permAppRole, got)
			}
			cyclePermTo(t, perms, permRowIndex(t, perms, s.permission), "Grant")

			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}
			want := "GRANT " + s.permission + " TO [" + permAppRole + "]"
			if s.on != "" {
				want = "GRANT " + s.permission + " " + s.on + " TO [" + permAppRole + "]"
			}
			assertOneStatementIn(t, inst, permDatabase, want)
		})
	}
}

// TestPermissionsMatrixShowsAGranteeTheListLacks. A grant held by a principal
// the page's list leaves out (application roles, before A1) was read and then
// dropped: the page claimed it did not exist, and it could not be revoked.
func TestPermissionsMatrixShowsAGranteeTheListLacks(t *testing.T) {
	s := permScopes()[0]
	s.extra = permEntryResponse("dp.class_desc = 'DATABASE'",
		[]driver.Value{"ghost", "SQL_USER", "dbo", s.permission, "GRANT"},
	)
	inst, apply, form := loadPermScope(t, s)

	principals, perms := matrixGrids(t, form)
	selectGridRow(t, principals, 0, "ghost")
	row := permRowIndex(t, perms, s.permission)
	if got := perms.Grid.Row(row)[1]; got != "Grant" {
		t.Fatalf("ghost's %s shows as %q, want Grant", s.permission, got)
	}
	cyclePermTo(t, perms, row, "(none)")
	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatementIn(t, inst, permDatabase, "REVOKE "+s.permission+" FROM [ghost]")
}

// TestPermissionsMatrixWritesNothingWhenUntouched. Browsing principals builds
// an edit slice for each one visited, and apply walks every slice it built — so
// a page that compared against the wrong baseline would reissue a GRANT for
// every permission of every principal the user merely looked at.
func TestPermissionsMatrixWritesNothingWhenUntouched(t *testing.T) {
	for _, s := range permScopes() {
		t.Run(s.name, func(t *testing.T) {
			inst, apply, form := loadPermScope(t, s)

			principals, _ := matrixGrids(t, form)
			selectGridRow(t, principals, 0, "reporting")
			selectGridRow(t, principals, 0, "appwriter")

			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}
			assertNoStatementsIn(t, inst, permDatabase)
		})
	}
}

// -- Server Properties > Permissions -----------------------------------------

// loginListResponse and serverRoleListResponse are the server page's two
// principal lists. Two of each again, and the login acted on is neither first
// nor last.
func loginListResponse() fakeResponse {
	return fakeResponse{match: "WHERE sp.type IN ('S','U','G','E','X','C','K')\n\tORDER BY sp.name", cols: 10, rows: [][]driver.Value{
		{"appuser", []byte{0x01}, "SQL_LOGIN", false, "master", time.Time{}, time.Time{}, "us_english", true, false},
		{"otheruser", []byte{0x02}, "SQL_LOGIN", false, "master", time.Time{}, time.Time{}, "us_english", true, false},
	}}
}

func serverRoleListResponse() fakeResponse {
	return fakeResponse{match: "WHERE r.type = 'R'", cols: 7, rows: [][]driver.Value{
		{"reportrole", int64(10), false, "sa", nil, time.Time{}, time.Time{}},
		{"sysadmin", int64(3), true, "sa", nil, time.Time{}, time.Time{}},
	}}
}

// The server page has no database to be pinned to and its own two principal
// lists, so it is scripted separately rather than bent into permScope.
func loadServerPermissionsPage(t *testing.T) (*gFake, propApply, *propsheet.Form) {
	t.Helper()
	sc, inst := newGConn(t,
		fakeResponse{match: "sp.class_desc = 'SERVER'", cols: 5, rows: [][]driver.Value{
			{"appuser", "SQL_LOGIN", "sa", "ALTER ANY LOGIN", "GRANT"},
		}},
		loginListResponse(),
		serverRoleListResponse(),
	)
	form, apply := loadPageG(t, pageServerPermissions(sc), inst)
	principals, _ := matrixGrids(t, form)
	if principals.Row(3) == nil {
		t.Fatal("the principal grid has fewer than four rows — the fake is under-scripted, not the page wrong")
	}
	return inst, apply, form
}

// TestServerPropertiesPermissionsGrantsToTheSelectedPrincipal. Server-scoped
// permissions are the ones worth getting wrong: CONTROL SERVER handed to the
// login below the one the user picked is a privilege escalation that looks
// right on the page that did it.
func TestServerPropertiesPermissionsGrantsToTheSelectedPrincipal(t *testing.T) {
	inst, apply, form := loadServerPermissionsPage(t)

	principals, perms := matrixGrids(t, form)
	selectGridRow(t, principals, 0, "reportrole")
	cyclePermTo(t, perms, permRowIndex(t, perms, "VIEW SERVER STATE"), "Grant")

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatement(t, inst, "GRANT VIEW SERVER STATE TO [reportrole]")
}

// TestServerPropertiesPermissionsWritesNothingWhenUntouched.
func TestServerPropertiesPermissionsWritesNothingWhenUntouched(t *testing.T) {
	inst, apply, form := loadServerPermissionsPage(t)

	principals, _ := matrixGrids(t, form)
	selectGridRow(t, principals, 0, "reportrole")

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.Statements(); len(stmts) != 0 {
		t.Errorf("an untouched page wrote:\n%s", strings.Join(stmts, "\n"))
	}
}

// TestTablePermissionsAskBeforeTakingColumnEntries: the object page never
// lists column entries, so Apply has to name the ones its statement clears —
// the edited principal's only.
func TestTablePermissionsAskBeforeTakingColumnEntries(t *testing.T) {
	responses := append([]fakeResponse{
		dbByNameResp(permDatabase, 5),
		{match: "dp.minor_id > 0", db: permDatabase, cols: 9, rows: [][]driver.Value{
			{"appreader", "SQL_USER", "dbo", "sales", "Orders", "U", "OrderID", "SELECT", "DENY"},
			{"reporting", "DATABASE_ROLE", "dbo", "sales", "Orders", "U", "Total", "SELECT", "DENY"},
		}},
		permEntryResponse("dp.major_id = OBJECT_ID(@p1)"),
	}, permPrincipalResponses()...)
	sc, inst := newGConn(t, responses...)
	form, _ := loadPageG(t, pageObjectPermissions(sc, permDatabase, gosmo.SecurableTable, "sales", "Orders"), inst)
	principals, perms := matrixGrids(t, form)

	selectGridRow(t, principals, 0, "appwriter")
	cyclePermTo(t, perms, permRowIndex(t, perms, "SELECT"), "Grant")
	if w := form.ApplyConfirm(); w != "" {
		t.Errorf("a principal with no column entries: asks %q", w)
	}
	selectGridRow(t, principals, 0, "reporting")
	cyclePermTo(t, perms, permRowIndex(t, perms, "SELECT"), "Grant")
	if w := form.ApplyConfirm(); !strings.HasSuffix(w, "reporting: DENY SELECT on [Total].") || strings.Contains(w, "OrderID") {
		t.Errorf("asks %q", w)
	}
}

// TestColumnGrantOptionCascadesTheTableStatement: one column held WITH GRANT
// OPTION makes the server refuse a DENY or REVOKE on the table without CASCADE
// (Msg 4611), though the table's own entry never had the option. Both pages
// send it, after asking.
func TestColumnGrantOptionCascadesTheTableStatement(t *testing.T) {
	colRead := fakeResponse{match: "dp.minor_id > 0", db: permDatabase, cols: 9, rows: [][]driver.Value{
		{"appwriter", "SQL_USER", "dbo", "sales", "Orders", "U", "Total", "SELECT", "GRANT_WITH_GRANT_OPTION"},
	}}
	const named = "GRANT SELECT WITH GRANT OPTION on [Total]"
	pages := map[string]func(t *testing.T) (*gFake, *propsheet.Form, propApply, *propsheet.GridRow){
		"object": func(t *testing.T) (*gFake, *propsheet.Form, propApply, *propsheet.GridRow) {
			sc, inst := newGConn(t, append([]fakeResponse{dbByNameResp(permDatabase, 5), colRead,
				permEntryResponse("dp.major_id = OBJECT_ID(@p1)",
					[]driver.Value{"appwriter", "SQL_USER", "dbo", "SELECT", "GRANT"})}, permPrincipalResponses()...)...)
			form, apply := loadPageG(t, pageObjectPermissions(sc, permDatabase, gosmo.SecurableTable, "sales", "Orders"), inst)
			principals, perms := matrixGrids(t, form)
			selectGridRow(t, principals, 0, "appwriter")
			return inst, form, apply, perms
		},
		"securables": func(t *testing.T) (*gFake, *propsheet.Form, propApply, *propsheet.GridRow) {
			sc, inst := newGConn(t, append([]fakeResponse{colRead}, securableResponses()...)...)
			d, _ := newFakeDialog(t)
			principal := "appwriter"
			form, apply := loadPageG(t, pageDatabasePrincipalSecurables(d, sc, secDatabase, &principal), inst)
			secs, perms, _ := securableGrids(t, form)
			selectGridRow(t, secs, 0, "[sales].[Orders]")
			return inst, form, apply, perms
		},
	}
	for page, load := range pages {
		for state, want := range map[string]string{
			"Deny":   "DENY SELECT ON [sales].[Orders] TO [appwriter] CASCADE",
			"(none)": "REVOKE SELECT ON [sales].[Orders] FROM [appwriter] CASCADE",
		} {
			t.Run(page+" "+state, func(t *testing.T) {
				inst, form, apply, perms := load(t)
				cyclePermTo(t, perms, permRowIndex(t, perms, "SELECT"), state)
				if w := form.ApplyConfirm(); !strings.Contains(w, named) || !strings.Contains(w, "CASCADE") {
					t.Errorf("asks %q", w)
				}
				if err := apply(context.Background()); err != nil {
					t.Fatal(err)
				}
				assertOneStatementIn(t, inst, permDatabase, want)
			})
		}
	}
}
