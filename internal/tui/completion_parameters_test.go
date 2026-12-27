package tui

import (
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
)

// loadingRow is loadingCompletionItem as variableItemsAt renders it.
const loadingRow = " "

func seedParameters(inv *completionInventory, schema, name string, params ...*gosmo.Parameter) {
	inv.procedures = append(inv.procedures, &gosmo.StoredProcedure{Schema: schema, Name: name})
	if inv.parameters == nil {
		inv.parameters = map[string]*procedureParameters{}
	}
	inv.parameters[qualifiedKey(schema, name)] = &procedureParameters{list: params}
}

func newParameterTestPanel(t *testing.T) *QueryPanel {
	t.Helper()
	qp := newCrossDBPanel(t)
	seedParameters(qp.currentInventory(), "dbo", "AddOrder",
		&gosmo.Parameter{Name: "@CustomerId", DataType: "int"},
		&gosmo.Parameter{Name: "@Note", DataType: "nvarchar", MaxLength: 100},
		&gosmo.Parameter{Name: "@OrderId", DataType: "int", IsOutput: true})
	seedParameters(qp.currentInventory(), "dbo", "NoArgs")
	seedParameters(qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, "Billing")], "dbo", "Pay",
		&gosmo.Parameter{Name: "@Amount", DataType: "int"})
	return qp
}

// parameterItemsAt is the items offered at sql's cursor, @@ functions left out.
func parameterItemsAt(t *testing.T, qp *QueryPanel, sql string) []string {
	t.Helper()
	return slices.DeleteFunc(variableItemsAt(t, qp, sql), func(s string) bool { return strings.HasPrefix(s, "@@") })
}

func TestSQLCompletionProcedureParameters(t *testing.T) {
	const cust, note, order = "@CustomerId = int", "@Note = nvarchar(50)", "@OrderId = int OUTPUT"
	for _, c := range []struct {
		sql  string
		want []string
	}{
		{"EXEC dbo.AddOrder @|", []string{cust, note, order}},
		{"EXEC dbo.AddOrder |", []string{cust, note, order}},
		{"DECLARE @rc int; EXEC @rc = AddOrder @|", []string{cust, note, order, "@rc int"}},
		{"[dbo].[AddOrder] @|", []string{cust, note, order}},
		{"EXEC testdb..addorder @no|", []string{note}},
		{"DECLARE @cust int; EXEC dbo.AddOrder @cust|", []string{cust, "@cust int"}},
		{"EXEC Billing.dbo.Pay @|", []string{"@Amount = int"}},

		// Already supplied, by name on either side or by position.
		{"DECLARE @n int; EXEC dbo.AddOrder @customerid = 1, @|", []string{note, order}},
		{"DECLARE @n int; EXEC dbo.AddOrder @|, @Note = 'x'", []string{cust, order, "@n int"}},
		{"DECLARE @n int; EXEC dbo.AddOrder 1, @|", []string{note, order, "@n int"}},
		{"DECLARE @n int; EXEC dbo.AddOrder @CustomerId = 1, @Note = 'x', @OrderId = @n OUTPUT, @|", nil},
		{"EXEC dbo.AddOrder @cu| = 1", []string{"@CustomerId int"}},

		// The argument's value, and calls with nothing to name.
		{"DECLARE @n int; EXEC dbo.AddOrder @CustomerId = @|", []string{"@n int"}},
		{"DECLARE @n int; EXEC dbo.AddOrder @|, 5", []string{"@n int"}},
		{"DECLARE @n int; EXEC dbo.NoArgs @|", []string{"@n int"}},
		{"DECLARE @n int; EXEC dbo.Missing @|", []string{"@n int"}},
		{"DECLARE @n int; EXEC srv.testdb.dbo.AddOrder @|", []string{"@n int"}},
		{"DECLARE @n int; EXEC Pending.dbo.P @|", []string{loadingRow, "@n int"}},
		{"EXEC dbo.AddOrder 1; SELECT @|", nil},
	} {
		if got := parameterItemsAt(t, newParameterTestPanel(t), c.sql); !slices.Equal(got, c.want) {
			t.Errorf("%q:\n got %q\nwant %q", c.sql, got, c.want)
		}
	}
}

// In a case-sensitive database @customerid does not bind @CustomerId, and
// dbo.addorder is not dbo.AddOrder.
func TestSQLCompletionProcedureParametersCaseSensitive(t *testing.T) {
	qp := newParameterTestPanel(t)
	qp.currentInventory().collation = "Latin1_General_CS_AS"
	if got := parameterItemsAt(t, qp, "EXEC dbo.AddOrder @customerid = 1, @c|"); !slices.Equal(got, []string{"@CustomerId = int"}) {
		t.Errorf("items = %q, want @CustomerId still offered", got)
	}
	if got := parameterItemsAt(t, qp, "EXEC dbo.addorder @|"); len(got) != 0 {
		t.Errorf("dbo.addorder got dbo.AddOrder's parameters: %q", got)
	}
}

func TestSQLCompletionProcedureParameterCommit(t *testing.T) {
	qp := newParameterTestPanel(t)
	qp.editor.SetText("EXEC dbo.AddOrder ")
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
	for _, r := range "@cu" {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	if got, want := qp.editor.Text(), "EXEC dbo.AddOrder @CustomerId = "; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
}

// newParameterLoadPanel is a panel whose dbo.AddOrder parameters are not read
// yet, over a server answering that read with r.
func newParameterLoadPanel(t *testing.T, r fakeResponse) *QueryPanel {
	t.Helper()
	qp := newParameterTestPanel(t)
	r.match, r.arg = "FROM   sys.parameters p", "AddOrder"
	sc, _ := newGConn(t, r)
	qp.conn.Server = sc.Server
	inv := qp.currentInventory()
	inv.database, inv.parameters = "testdb", nil
	return qp
}

// The popup shows the variables while the parameters load, fills in when they
// land, reads them once, and reads them again after a catalog refresh.
func TestSQLCompletionProcedureParametersLoad(t *testing.T) {
	qp := newParameterLoadPanel(t, fakeResponse{cols: 16, rows: [][]driver.Value{
		{"@CustomerId", int64(1), "int", int64(4), int64(10), int64(0), false, false,
			"sys", false, "", "", false, int64(0), "", false},
	}})
	const sql = "DECLARE @n int; EXEC dbo.AddOrder @|"
	if got, want := parameterItemsAt(t, qp, sql), []string{loadingRow, "@n int"}; !slices.Equal(got, want) {
		t.Fatalf("while loading: %q, want %q", got, want)
	}
	inv := qp.currentInventory()
	key := qualifiedKey("dbo", "AddOrder")
	entry := inv.parameters[key]
	drainUntil(t, qp.app, func() bool { return !entry.loading }, "the parameter load")
	if got, want := parameterItemsAt(t, qp, sql), []string{"@CustomerId = int", "@n int"}; !slices.Equal(got, want) {
		t.Errorf("loaded: %q, want %q", got, want)
	}
	if inv.parameters[key] != entry {
		t.Error("a second lookup read the parameters again")
	}
	inv.applyCatalog(inv.catalog, "")
	if len(inv.parameters) != 0 {
		t.Error("a new catalog kept the old parameters")
	}
}

// A refused read is reported once and leaves the variables.
func TestSQLCompletionProcedureParametersFailure(t *testing.T) {
	qp := newParameterLoadPanel(t, fakeResponse{err: errors.New("denied")})
	const sql = "DECLARE @n int; EXEC dbo.AddOrder @|"
	parameterItemsAt(t, qp, sql)
	entry := qp.currentInventory().parameters[qualifiedKey("dbo", "AddOrder")]
	drainUntil(t, qp.app, func() bool { return !entry.loading }, "the parameter load")
	if got, want := parameterItemsAt(t, qp, sql), []string{"@n int"}; !slices.Equal(got, want) {
		t.Errorf("items = %q, want %q", got, want)
	}
	if !strings.Contains(qp.app.statusText, "parameters unavailable for dbo.AddOrder") {
		t.Errorf("status = %q", qp.app.statusText)
	}
}

// System procedures resolve as the server does: unqualified ahead of a user
// procedure of the same name, through dbo only for sp_ names, from
// systemParameters without any inventory.
func TestSQLCompletionSystemProcedureParameters(t *testing.T) {
	qp := newParameterTestPanel(t)
	seedParameters(qp.currentInventory(), "dbo", "sp_help", &gosmo.Parameter{Name: "@Mine", DataType: "int"})
	// Unlisted in systemParameters: read through the catalog like a user one.
	inv := qp.currentInventory()
	seedParameters(inv, "sys", "sp_addlogin", &gosmo.Parameter{Name: "@loginame", DataType: "sysname"})
	inv.systemProcedures, inv.procedures = inv.procedures[len(inv.procedures)-1:], inv.procedures[:len(inv.procedures)-1]
	const addlogin = "@loginame = sysname"
	const objname = "@objname = nvarchar(776)"
	const tsql, params, mode = "@tsql = nvarchar(MAX)", "@params = nvarchar(MAX)", "@browse_information_mode = tinyint"
	for _, c := range []struct {
		sql  string
		want []string
	}{
		{"EXEC sp_help @|", []string{objname}},
		{"EXEC SYS.SP_HELP @|", []string{objname}},
		{"EXEC dbo.sp_help @|", []string{"@Mine = int"}},
		{"EXEC sp_rename @objname = N't', @|", []string{"@newname = sysname", "@objtype = varchar(13)"}},
		{"EXEC dbo.sp_describe_first_result_set @t|", []string{tsql}},
		{"DECLARE @n int; EXEC dbo.xp_logininfo @|", []string{"@n int"}},
		{"DECLARE @n int; EXEC sp_xml_preparedocument @|", []string{"@n int"}},
		{"sys.sp_addlogin |", []string{addlogin}},
		{"EXEC sp_addlogin @|", []string{addlogin}},
		{"EXEC dbo.sp_addlogin @|", []string{addlogin}},

		// An extended procedure binds by position: only the next one fits.
		{"sys.sp_describe_first_result_set @|", []string{tsql}},
		{"EXEC sp_describe_first_result_set N'SELECT 1', @|", []string{params}},
		{"EXEC sp_describe_first_result_set @tsql = N'x', @params = NULL, @b|", []string{mode}},
		{"EXEC sp_describe_first_result_set @tsql = N'x', @b|", nil},
		{"EXEC sp_describe_first_result_set @params = N'SELECT 1', @|", []string{params}},
		{"EXEC sp_describe_first_result_set N'x', @|, @browse_information_mode = 0", []string{params}},
		{"EXEC sp_describe_first_result_set N'x', NULL, 0, @|", nil},
	} {
		if got := parameterItemsAt(t, qp, c.sql); !slices.Equal(got, c.want) {
			t.Errorf("%q:\n got %q\nwant %q", c.sql, got, c.want)
		}
	}
}

// Each procedure sits in one group, so a platform's union lists it once; the
// platform picks the groups its server runs (probed live, see the groups).
func TestSystemProcedureGroups(t *testing.T) {
	seen := map[string]bool{}
	for _, g := range allSystemProcedureGroups {
		for name := range g {
			if seen[name] {
				t.Errorf("%s is in two groups", name)
			}
			seen[name] = true
		}
	}
	for name := range extendedProcedures {
		if !seen[name] {
			t.Errorf("extended %s is in no group", name)
		}
	}
	for _, c := range []struct {
		edition gosmo.EngineEdition
		offered []string
		refused []string
	}{
		{gosmo.EngineEnterprise, []string{"sp_help", "sp_configure", "sp_addlinkedserver", "sp_detach_db"}, nil},
		{gosmo.EngineAzureManagedInst, []string{"sp_help", "sp_configure", "sp_addlinkedserver"}, []string{"sp_detach_db"}},
		{gosmo.EngineAzureSQLDatabase, []string{"sp_help", "sp_executesql"}, []string{"sp_configure", "sp_addlinkedserver", "sp_lock", "sp_detach_db"}},
		{gosmo.EngineAzureSynapseSrvls, []string{"sp_executesql", "sp_configure", "sp_helpindex"}, []string{"sp_help", "sp_addlinkedserver"}},
	} {
		sc, _ := newGConnWith(t, func(i *gosmotest.Info) { i.EngineEdition = c.edition })
		groups := systemProcedureGroups(sc)
		for _, name := range c.offered {
			if !supportedSystemProcedure(groups, name) {
				t.Errorf("edition %d: %s refused", c.edition, name)
			}
		}
		for _, name := range c.refused {
			if supportedSystemProcedure(groups, name) {
				t.Errorf("edition %d: %s offered", c.edition, name)
			}
		}
		if !supportedSystemProcedure(groups, "sp_unlisted") {
			t.Errorf("edition %d: an unlisted catalog procedure is refused", c.edition)
		}
	}
}
