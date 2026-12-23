package tui

import (
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
)

func newReturnTestPanel(t *testing.T) *QueryPanel {
	t.Helper()
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	inv := qp.currentInventory()
	inv.setScalarFunctions([]*gosmo.UserDefinedFunction{
		{Schema: "dbo", Name: "ScalarValue", FuncType: "FN"},
		{Schema: "sales", Name: "ScalarNet", FuncType: "FN"},
	})
	inv.catalog.Types = []gosmo.CatalogType{{Schema: "dbo", Name: "ScAlias"}}
	return qp
}

func TestSQLReturnValueCompletion(t *testing.T) {
	const fn = "CREATE FUNCTION dbo.f(@g geography) RETURNS int AS BEGIN "
	for _, tt := range []struct{ sql, want, absent string }{
		{fn + "RETURN sc|", "dbo.ScalarValue", "ScAlias"},
		{fn + "RETURN sc|", "SCHEMA_ID", "Customers"},
		{fn + "RETURN db|", "dbo", ""},
		{fn + "RETURN ca|", "CASE", "END"},
		{fn + "RETURN dbo.sc|", "dbo.ScalarValue", "sales.ScalarNet"},
		{fn + "RETURN dbo.sc|", "dbo.ScalarValue", "dbo.ScAlias"},
		{fn + "RETURN dbo.[sc|", "dbo.ScalarValue", "SCHEMA_ID"},
		{fn + "RETURN dbo.ScalarValue(1) + sales.|", "sales.ScalarNet", "dbo.ScalarValue"},
		{fn + "IF 1 = 1 RETURN 0 ELSE sc|", "", "dbo.ScalarValue"},
		{fn + "RETURN 1; sc|", "", "dbo.ScalarValue"},
		{fn + "RETURN testdb.dbo.|", "", "dbo.Customers"},
		{fn + "RETURN @g.sc|", "", "dbo.ScalarValue"},
		{fn + "RETURN geography::sc|", "", "dbo.ScalarValue"},
		{fn + "RETURN geography::po|", "", "POWER"},
		{fn + "DECLARE @v dbo.sc|", "dbo.ScAlias", "dbo.ScalarValue"},
		{"CREATE FUNCTION dbo.f() RETURNS dbo.sc|", "dbo.ScAlias", "dbo.ScalarValue"},
		{"CREATE PROCEDURE dbo.p AS BEGIN RETURN sc|", "dbo.ScalarValue", "ScAlias"},
		{"CREATE PROCEDURE dbo.p AS BEGIN RETURN ab|", "ABS", ""},
		{"CREATE PROCEDURE dbo.p AS BEGIN RETURN\nab|", "", "ABS"},
		{"CREATE TRIGGER dbo.t ON dbo.Customers AFTER INSERT AS RETURN ab|", "", "ABS"},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			qp := newReturnTestPanel(t)
			lines, row, col := linesAndCursor(t, tt.sql)
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if tt.want != "" && !containsLabel(items, tt.want) {
				t.Errorf("missing %q in %v", tt.want, labels(items))
			}
			if tt.absent != "" && containsLabel(items, tt.absent) {
				t.Errorf("unexpected %q in %v", tt.absent, labels(items))
			}
		})
	}
}

// The built-ins do not wait for the catalog; the UDFs' place is marked.
func TestSQLReturnValueCompletionWhileLoading(t *testing.T) {
	qp := newReturnTestPanel(t)
	qp.currentInventory().loading = true
	lines, row, col := linesAndCursor(t, "CREATE FUNCTION dbo.f() RETURNS int AS BEGIN RETURN ab|")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if !containsLabel(items, "ABS") || !containsLabel(items, loadingCompletionItem.Label) {
		t.Errorf("items = %v, want ABS and the loading row", labels(items))
	}
}

func TestSQLReturnValueCompletionCommit(t *testing.T) {
	for typed, want := range map[string]string{"scalarv": "dbo.ScalarValue()", "dbo.sca": "dbo.ScalarValue()", "dbo.[sca": "dbo.[ScalarValue]()"} {
		qp := newReturnTestPanel(t)
		const before = "CREATE FUNCTION dbo.f() RETURNS char(10) AS\nBEGIN\n  RETURN "
		qp.editor.SetText(before)
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
		for _, r := range typed {
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
		}
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
		if got := qp.editor.Text(); got != before+want {
			t.Errorf("%q committed %q, want %q", typed, got, before+want)
		}
	}
}
