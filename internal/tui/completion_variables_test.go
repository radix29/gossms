package tui

import (
	"slices"
	"testing"

	"github.com/gdamore/tcell/v3"
)

func variableItemsAt(t *testing.T, qp *QueryPanel, sql string) []string {
	t.Helper()
	lines, row, col := linesAndCursor(t, sql)
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	var out []string
	for _, item := range items {
		out = append(out, item.Text+" "+item.Detail)
	}
	return out
}

func TestSQLCompletionOffersVariables(t *testing.T) {
	for _, c := range []struct {
		sql  string
		want []string
	}{
		{"DECLARE @RowId int = 1, @RowName nvarchar(50);\nSELECT * FROM dbo.Orders WHERE Id = @Row|",
			[]string{"@RowId int", "@RowName nvarchar(50)", "@@ROWCOUNT int"}},
		{"CREATE PROCEDURE dbo.p @cust int, @ids dbo.Ids READONLY AS SELECT * FROM dbo.Orders WHERE CustomerId = @c|",
			[]string{"@cust int", "@@CURSOR_ROWS int"}},
		{"CREATE PROCEDURE dbo.p @cust int, @ids dbo.Ids READONLY AS SELECT * FROM @|", []string{"@ids dbo.Ids"}},
		{"DECLARE @rows TABLE (Id int); DECLARE @n int; SELECT * FROM @|", []string{"@rows table variable"}},
		{"DECLARE @rows TABLE (Id int); DECLARE @n int; SET @|", []string{"@n int"}},
		{"CREATE FUNCTION dbo.f(@cust int) RETURNS @r TABLE (Ref int) AS BEGIN INSERT INTO @|", []string{"@r table variable"}},
		{"CREATE FUNCTION dbo.f(@cust int) RETURNS int AS BEGIN RETURN @cu|", []string{"@cust int", "@@CURSOR_ROWS int"}},
		{"SELECT @@tran|", []string{"@@TRANCOUNT int"}},
		{"DECLARE @|", nil},
		{"DECLARE @n int; SELECT 1 AS @|", nil},
		{"SELECT * FROM @|\nDECLARE @rows TABLE (Id int)", nil},
	} {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		if got := variableItemsAt(t, qp, c.sql); !slices.Equal(got, c.want) {
			t.Errorf("%q: items = %q, want %q", c.sql, got, c.want)
		}
	}
}

// Variables come from the text, so a catalog still loading does not hide them.
func TestSQLCompletionVariablesDoNotWaitForInventory(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", nil)
	for _, inv := range qp.app.completion.inventories {
		inv.loading = true
	}
	if got := variableItemsAt(t, qp, "DECLARE @n int; SELECT @n|"); !slices.Contains(got, "@n int") {
		t.Errorf("items = %q, want @n", got)
	}
}

func TestSQLCompletionVariablesFabric(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", nil)
	qp.conn = addTestFabricConn(t, qp.app, "fabric")
	got := variableItemsAt(t, qp, "SELECT @@|")
	if slices.Contains(got, "@@FETCH_STATUS int") || !slices.Contains(got, "@@ROWCOUNT int") {
		t.Errorf("items = %q, want @@ROWCOUNT and no cursor function", got)
	}
}

// Through the editor: typing '@' opens the list, and the commit replaces the
// sigil instead of doubling it.
func TestSQLCompletionVariableCommit(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.editor.SetText("DECLARE @customer int; SELECT ")
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
	for _, r := range "@cu" {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
		if !qp.editor.OverlayActive() {
			t.Fatalf("no popup after %q", r)
		}
	}
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	if got, want := qp.editor.Text(), "DECLARE @customer int; SELECT @customer"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
}
