package tui

import (
	"context"
	"database/sql/driver"
	"strings"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
)

// The database Securables page is the widest write surface in the app: one
// grid of securables of three different kinds, each routed to a different
// gosmo call by applySecurable, plus a column-permission editor that writes at
// a fourth scope. The routing is the part worth pinning — a schema securable
// sent down the object path grants on a table named after the schema, and the
// grid shows the state the user asked for either way, because it redraws from
// the page's own edit state and not from the server.
//
// securables_search_test.go already covers the Add picker's search. This is
// the load-and-apply half, which needed both gosmo.NewServer and a PropDialog
// the column editor's button could run through.

const secDatabase = "appdb"

// securableResponses scripts a principal holding permissions on four
// securables of four kinds — the database, a schema, a procedure and a table —
// so no one row's routing can stand in for another's, and the table (the one
// most of these act on) is last.
func securableResponses() []fakeResponse {
	return []fakeResponse{
		dbByNameResp(secDatabase, 5),
		{match: "dp.class_desc IN ('DATABASE','SCHEMA','OBJECT_OR_COLUMN','TYPE','CERTIFICATE')", db: secDatabase, cols: 6, rows: [][]driver.Value{
			{"DATABASE", "CONNECT", "GRANT", "", "", ""},
			{"SCHEMA", "SELECT", "GRANT", "sales", "", ""},
			{"OBJECT_OR_COLUMN", "EXECUTE", "GRANT", "sales", "PlaceOrder", "P"},
			{"OBJECT_OR_COLUMN", "SELECT", "GRANT", "sales", "Orders", "U"},
		}},
		{match: "dp.minor_id > 0", db: secDatabase, cols: 9, rows: nil},
		{match: "x.qualified LIKE", db: secDatabase, cols: 3, rows: nil},
	}
}

// securableGrids returns the page's three grids in layout order: securables,
// that securable's permissions, and its columns.
func securableGrids(t *testing.T, f *propsheet.Form) (secs *controls.DataGrid, perms, cols *propsheet.GridRow) {
	t.Helper()
	var grids []*propsheet.GridRow
	for _, r := range f.Rows() {
		if gr, ok := r.(*propsheet.GridRow); ok {
			grids = append(grids, gr)
		}
	}
	if len(grids) != 3 {
		t.Fatalf("this page has %d grids, want securables, permissions and columns", len(grids))
	}
	return grids[0].Grid, grids[1], grids[2]
}

func loadSecurablesPage(t *testing.T) (*gFake, *App, propApply, *propsheet.Form) {
	t.Helper()
	sc, inst := newGConn(t, securableResponses()...)
	d, app := newFakeDialog(t)
	principal := "appwriter"
	form, apply := loadPageG(t, pageDatabasePrincipalSecurables(d, sc, secDatabase, &principal), inst)
	secs, _, _ := securableGrids(t, form)
	if secs.Row(3) == nil {
		t.Fatal("the securables grid has fewer than four rows — the fake is under-scripted, not the page wrong")
	}
	return inst, app, apply, form
}

// TestSecurablesRouteEachKindToItsOwnScope is applySecurable's switch, seen
// from the page. The securables carry different ON clauses, and picking the
// wrong one writes a valid statement about the wrong object.
func TestSecurablesRouteEachKindToItsOwnScope(t *testing.T) {
	for _, tc := range []struct{ row, permission, want string }{
		{"[sales].[Orders]", "UPDATE", "GRANT UPDATE ON [sales].[Orders] TO [appwriter]"},
		{"[sales]", "EXECUTE", "GRANT EXECUTE ON SCHEMA::[sales] TO [appwriter]"},
		{"(database)", "ALTER ANY SCHEMA", "GRANT ALTER ANY SCHEMA TO [appwriter]"},
		{"[sales].[PlaceOrder]", "VIEW DEFINITION", "GRANT VIEW DEFINITION ON [sales].[PlaceOrder] TO [appwriter]"},
	} {
		t.Run(tc.row, func(t *testing.T) {
			inst, _, apply, form := loadSecurablesPage(t)

			secs, perms, _ := securableGrids(t, form)
			selectGridRow(t, secs, 0, tc.row)
			cyclePermTo(t, perms, permRowIndex(t, perms, tc.permission), "Grant")

			if err := apply(context.Background()); err != nil {
				t.Fatalf("apply: %v", err)
			}
			assertOneStatementIn(t, inst, secDatabase, tc.want)
		})
	}
}

// TestSecurablesRevokeCarriesTheObjectItWasGrantedOn is the destructive
// direction: the page's own read said this principal holds SELECT on
// sales.Orders, and taking it away has to name that object. A revoke aimed at
// the schema instead removes access to every table in it.
func TestSecurablesRevokeCarriesTheObjectItWasGrantedOn(t *testing.T) {
	inst, _, apply, form := loadSecurablesPage(t)

	secs, perms, _ := securableGrids(t, form)
	selectGridRow(t, secs, 0, "[sales].[Orders]")
	cyclePermTo(t, perms, permRowIndex(t, perms, "SELECT"), "(none)")

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatementIn(t, inst, secDatabase, "REVOKE SELECT ON [sales].[Orders] FROM [appwriter]")
}

// TestSecurablesColumnGrantNamesTheColumnAndItsObject drives the column
// editor: Load Columns fetches on a background goroutine through the dialog,
// and each loaded row carries the securable and permission it was loaded for,
// so a cycled cell must write against those rather than against whatever is
// selected when apply runs.
func TestSecurablesColumnGrantNamesTheColumnAndItsObject(t *testing.T) {
	sc, inst := newGConn(t, append(securableResponses(),
		// ObjectColumns, not Table.Columns — the editor works on views too.
		fakeResponse{match: "OBJECT_ID(@p1)", db: secDatabase, cols: 44, rows: [][]driver.Value{
			{"OrderID", int64(1), "int", int64(4), int64(10), int64(0), false, false, false, "", "", "", false, "", int64(0), int64(0), false, "sys", false, false, false, false, false, "", int64(0), false, false, int64(0), false, "", "", "", "", "", false, int64(0), "", "", "", "", "", false, false, false},
			{"CustomerID", int64(2), "int", int64(4), int64(10), int64(0), false, false, false, "", "", "", false, "", int64(0), int64(0), false, "sys", false, false, false, false, false, "", int64(0), false, false, int64(0), false, "", "", "", "", "", false, int64(0), "", "", "", "", "", false, false, false},
			{"Total", int64(3), "money", int64(8), int64(19), int64(4), false, false, false, "", "", "", false, "", int64(0), int64(0), false, "sys", false, false, false, false, false, "", int64(0), false, false, int64(0), false, "", "", "", "", "", false, int64(0), "", "", "", "", "", false, false, false},
		}},
	)...)
	d, app := newFakeDialog(t)
	principal := "appwriter"
	form, apply := loadPageG(t, pageDatabasePrincipalSecurables(d, sc, secDatabase, &principal), inst)

	secs, _, cols := securableGrids(t, form)
	selectGridRow(t, secs, 0, "[sales].[Orders]")
	chooseSelect(t, form, "Column permission", "UPDATE")
	clickButton(t, form, "Load Columns")
	drainDialog(t, app, func() bool { return cols.Grid.Row(0) != nil }, "the column list to arrive")

	// The third column, not the first: the grid is read back index-parallel
	// against the column list it was built from.
	cyclePermTo(t, cols, permRowIndex(t, cols, "Total"), "Grant")

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatementIn(t, inst, secDatabase, "GRANT UPDATE ([Total]) ON [sales].[Orders] TO [appwriter]")
}

// TestSecurablesWriteNothingWhenUntouched. Browsing securables builds an edit
// slice for each one visited and apply walks every slice built, so a page
// comparing against the wrong baseline reissues a GRANT for every permission
// of every securable the user merely clicked on.
func TestSecurablesWriteNothingWhenUntouched(t *testing.T) {
	inst, _, apply, form := loadSecurablesPage(t)

	secs, _, _ := securableGrids(t, form)
	selectGridRow(t, secs, 0, "[sales]")
	selectGridRow(t, secs, 0, "[sales].[Orders]")

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if stmts := inst.StatementsIn(secDatabase); len(stmts) != 0 {
		t.Errorf("an untouched page wrote:\n%s", strings.Join(stmts, "\n"))
	}
}

// TestSecurablesListAndRevokeAProcedureGrant. The page once read tables and
// views only, so a principal's EXECUTE on a procedure was neither listed nor
// revocable here (review plan 2026-10-15 § P3). Listed with the procedure's
// own catalog, it shows as granted and revokes against the procedure.
func TestSecurablesListAndRevokeAProcedureGrant(t *testing.T) {
	inst, _, apply, form := loadSecurablesPage(t)

	secs, perms, _ := securableGrids(t, form)
	selectGridRow(t, secs, 0, "[sales].[PlaceOrder]")
	if got := secs.Row(secs.SelectedRow())[1]; got != "PROCEDURE" {
		t.Errorf("the procedure's Type column reads %q", got)
	}
	row := permRowIndex(t, perms, "EXECUTE")
	if got := perms.Grid.Row(row)[1]; got != "Grant" {
		t.Errorf("EXECUTE on the procedure reads %q, want Grant", got)
	}
	for i := 0; perms.Grid.Row(i) != nil; i++ {
		if perms.Grid.Row(i)[0] == "SELECT" {
			t.Error("a procedure offers SELECT, which the server refuses on one")
		}
	}
	cyclePermTo(t, perms, row, "(none)")

	if err := apply(context.Background()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	assertOneStatementIn(t, inst, secDatabase, "REVOKE EXECUTE ON [sales].[PlaceOrder] FROM [appwriter]")
}

func TestFabricDWExternalFunctionPermissionsCanBeRevoked(t *testing.T) {
	for _, principal := range []string{"fabric_user", "fabric_role"} {
		for _, state := range []struct{ sql, label string }{{"GRANT", "Grant"}, {"DENY", "Deny"}} {
			t.Run(principal+"/"+state.sql, func(t *testing.T) {
				responses := securableResponses()
				responses[1].rows = append(responses[1].rows,
					[]driver.Value{"OBJECT_OR_COLUMN", "EXECUTE", state.sql, "analytics", "external_sf", "XF"},
				)
				sc, inst := newGConnFabric(t, true, responses...)
				d, _ := newFakeDialog(t)
				form, apply := loadPageG(t, pageDatabasePrincipalSecurables(d, sc, secDatabase, &principal), inst)

				secs, perms, _ := securableGrids(t, form)
				selectGridRow(t, secs, 0, "[analytics].[external_sf]")
				if got := secs.Row(secs.SelectedRow())[1]; got != "SCALAR FUNCTION" {
					t.Fatalf("external function type = %q, want SCALAR FUNCTION", got)
				}
				row := permRowIndex(t, perms, "EXECUTE")
				if got := perms.Grid.Row(row)[1]; got != state.label {
					t.Fatalf("EXECUTE state = %q, want %q", got, state.label)
				}
				cyclePermTo(t, perms, row, "(none)")

				if err := apply(context.Background()); err != nil {
					t.Fatalf("apply: %v", err)
				}
				assertOneStatementIn(t, inst, secDatabase,
					"REVOKE EXECUTE ON [analytics].[external_sf] FROM ["+principal+"]")
			})
		}
	}
}

// TestSecurablesFilterMatchingNothingEmptiesThePermissions: a filter that
// hides every securable must leave nothing selected. Left on the previously
// selected securable, the permissions grid kept offering its states to cycle,
// and Apply wrote them against a securable the page no longer listed.
func TestSecurablesFilterMatchingNothingEmptiesThePermissions(t *testing.T) {
	_, _, _, form := loadSecurablesPage(t)

	secs, perms, _ := securableGrids(t, form)
	selectGridRow(t, secs, 0, "[sales].[Orders]")
	typeInto(t, form, "Filter securables", "no-such-securable")

	if row := perms.Grid.Row(0); row != nil {
		t.Fatalf("the permissions grid still shows %v with no securable listed", row)
	}
}

// TestSecurablesShowAViewsExistingColumnGrant: a view's column grants key
// under VIEW, the Type the securable list gives the view. Keyed as TABLE, the
// loaded column read "(none)" though the server holds a GRANT on it, and
// cycling it from there wrote a statement against the wrong baseline.
func TestSecurablesShowAViewsExistingColumnGrant(t *testing.T) {
	resps := securableResponses()
	for i, r := range resps {
		switch r.match {
		case "dp.class_desc IN ('DATABASE','SCHEMA','OBJECT_OR_COLUMN','TYPE','CERTIFICATE')":
			resps[i].rows = append(resps[i].rows, []driver.Value{"OBJECT_OR_COLUMN", "SELECT", "GRANT", "sales", "OrderTotals", "V"})
		case "dp.minor_id > 0":
			resps[i].rows = [][]driver.Value{{"appwriter", "SQL_USER", "dbo", "sales", "OrderTotals", "V", "Total", "SELECT", "GRANT"}}
		}
	}
	sc, inst := newGConn(t, append(resps,
		fakeResponse{match: "OBJECT_ID(@p1)", db: secDatabase, cols: 44, rows: [][]driver.Value{
			{"Total", int64(1), "money", int64(8), int64(19), int64(4), false, false, false, "", "", "", false, "", int64(0), int64(0), false, "sys", false, false, false, false, false, "", int64(0), false, false, int64(0), false, "", "", "", "", "", false, int64(0), "", "", "", "", "", false, false, false},
		}},
	)...)
	d, app := newFakeDialog(t)
	principal := "appwriter"
	form, _ := loadPageG(t, pageDatabasePrincipalSecurables(d, sc, secDatabase, &principal), inst)

	secs, _, cols := securableGrids(t, form)
	selectGridRow(t, secs, 0, "[sales].[OrderTotals]")
	chooseSelect(t, form, "Column permission", "SELECT")
	clickButton(t, form, "Load Columns")
	drainDialog(t, app, func() bool { return cols.Grid.Row(0) != nil }, "the column list to arrive")

	if got := cols.Grid.Row(permRowIndex(t, cols, "Total"))[1]; got != "Grant" {
		t.Errorf("the view's Total column reads %q, want the server's Grant", got)
	}
}

// TestSecurablesAskBeforeTakingColumnEntries: a statement on the table clears
// the same permission's column entries (probed on 13 and 17), which this page
// shows only after Load Columns. Apply names them first.
func TestSecurablesAskBeforeTakingColumnEntries(t *testing.T) {
	load := func(t *testing.T) (*propsheet.Form, *propsheet.GridRow) {
		t.Helper()
		responses := securableResponses()
		for i := range responses {
			if responses[i].match == "dp.minor_id > 0" {
				responses[i].rows = [][]driver.Value{
					{"appwriter", "SQL_USER", "dbo", "sales", "Orders", "U", "Total", "SELECT", "DENY"},
					{"appwriter", "SQL_USER", "dbo", "sales", "Orders", "U", "OrderID", "SELECT", "GRANT"},
					{"appwriter", "SQL_USER", "dbo", "sales", "Orders", "U", "Total", "UPDATE", "DENY"},
				}
			}
		}
		sc, inst := newGConn(t, responses...)
		d, _ := newFakeDialog(t)
		principal := "appwriter"
		form, _ := loadPageG(t, pageDatabasePrincipalSecurables(d, sc, secDatabase, &principal), inst)
		secs, perms, _ := securableGrids(t, form)
		selectGridRow(t, secs, 0, "[sales].[Orders]")
		return form, perms
	}
	for _, tc := range []struct{ permission, state, want string }{
		{"SELECT", "(none)", "[sales].[Orders]: GRANT SELECT on [OrderID]; DENY SELECT on [Total]."},
		{"SELECT", "Deny", "[sales].[Orders]: GRANT SELECT on [OrderID]."},
		{"UPDATE", "Grant", "[sales].[Orders]: DENY UPDATE on [Total]."},
		{"DELETE", "Grant", ""},
	} {
		t.Run(tc.permission+" "+tc.state, func(t *testing.T) {
			form, perms := load(t)
			if w := form.ApplyConfirm(); w != "" {
				t.Fatalf("an untouched page asks %q", w)
			}
			cyclePermTo(t, perms, permRowIndex(t, perms, tc.permission), tc.state)
			if w := form.ApplyConfirm(); (w == "") != (tc.want == "") || !strings.HasSuffix(w, tc.want) {
				t.Errorf("asks %q, want it to end %q", w, tc.want)
			}
		})
	}
}

// TestSecurablesColumnEditsAreNotAskedAbout: an entry edited in the same Apply
// is written after the table's statement, so it is not lost — but for Grant
// With Grant to Grant, whose statement only takes the option away.
func TestSecurablesColumnEditsAreNotAskedAbout(t *testing.T) {
	table := securable{Type: gosmo.SecurableTable, Schema: "sales", Name: "Orders"}
	for _, tc := range []struct {
		orig, current gosmo.PermissionState
		asks          bool
	}{
		{permStateDeny, permStateDeny, true},
		{permStateDeny, permStateGrant, false},
		{permStateDeny, permStateNone, false},
		{permStateGrantWith, permStateGrant, true},
	} {
		p := &securablesMatrix{
			securables: []securable{table},
			// Grant With Grant to none: the REVOKE carries CASCADE.
			editsBySecurable: map[string][]*securableEdit{table.key(): {{sec: table, permission: "SELECT", orig: permStateGrantWith}}},
			colEdits: map[string]*columnEdit{columnEditKey(table, "SELECT", "Total"): {
				sec: table, permission: "SELECT", column: "Total", orig: tc.orig, current: tc.current}},
		}
		if w := p.columnsTaken(); (w != "") != tc.asks {
			t.Errorf("%q to %q: asks %q", tc.orig, tc.current, w)
		}
	}
}
