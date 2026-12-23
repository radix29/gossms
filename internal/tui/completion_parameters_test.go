package tui

import (
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"

	gosmo "github.com/radix29/gosmo"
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
