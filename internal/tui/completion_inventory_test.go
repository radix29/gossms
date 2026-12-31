package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls/editor"
)

func TestCompletionInventoryLoadsFabricQueryInsights(t *testing.T) {
	for _, visible := range []bool{true, false} {
		name := "visible"
		if !visible {
			name = "metadata hidden"
		}
		t.Run(name, func(t *testing.T) {
			f := gosmotest.New(t)
			f.Info.EngineEdition = gosmo.EngineAzureSynapseSrvls
			srv := f.Server()
			f.OnFunc(func(q gosmotest.Query) bool {
				return q.Database == "warehouse" && strings.Contains(q.Text, "o.type IN ('U','V')")
			}, func(q gosmotest.Query) gosmotest.Result {
				objects := gosmotest.Set{
					Columns: []string{"object_id", "schema", "name", "type"},
					Rows:    [][]any{{int64(1), "dbo", "Orders", "U"}},
				}
				columns := gosmotest.Set{
					Columns: []string{"object_id", "name", "type", "length", "precision", "scale", "nullable", "hidden",
						"identity", "computed", "sparse", "columnset", "generated", "starhidden", "graph"},
					Rows: [][]any{{int64(1), "OrderID", "int", int64(4), int64(10), int64(0), false, false, false, false, false, false, int64(0), false, int64(0)}},
				}
				if visible && strings.Contains(q.Text, "sys.all_objects") &&
					strings.Contains(q.Text, "sys.all_columns") && strings.Contains(q.Text, "queryinsights") {
					objects.Rows = append(objects.Rows,
						[]any{int64(10), "queryinsights", "exec_requests_history", "V"},
						[]any{int64(20), "queryinsights", "sql_pool_insights", "V"})
					columns.Rows = append(columns.Rows,
						[]any{int64(10), "distributed_statement_id", "varchar", int64(64), int64(0), int64(0), false, false, false, false, false, false, int64(0), false, int64(0)},
						[]any{int64(20), "current_workspace_capacity", "nvarchar", int64(32), int64(0), int64(0), true, false, false, false, false, false, int64(0), false, int64(0)})
				}
				empty := gosmotest.Set{Columns: []string{"unused"}}
				return gosmotest.Sets(objects, columns, empty, empty, empty, empty)(q)
			})
			f.OnFunc(func(gosmotest.Query) bool { return true }, gosmotest.Fail(errors.New("optional metadata unavailable")))
			qp := newTestQueryPanelWithInventory(t, "warehouse", nil)
			qp.conn.Server = srv
			inv := qp.currentInventory()
			qp.app.refreshCompletionInventory(qp.conn, qp.database)
			drainUntil(t, qp.app, func() bool { return !inv.loading }, "the Fabric catalog to load")
			if inv.err != nil {
				t.Fatalf("catalog load failed: %v", inv.err)
			}
			for _, tt := range []struct {
				sql   string
				label string
				want  bool
			}{
				{"SELECT * FROM |", "dbo.Orders", true},
				{"SELECT * FROM query|", "queryinsights", visible},
				{"SELECT * FROM queryinsights.|", "queryinsights.exec_requests_history", visible},
				{"SELECT * FROM [queryinsights].sql_|", "queryinsights.sql_pool_insights", visible},
				{"SELECT h.| FROM queryinsights.exec_requests_history AS h", "distributed_statement_id", visible},
				{"SELECT p.| FROM queryinsights.sql_pool_insights AS p", "current_workspace_capacity", visible},
			} {
				lines, row, col := linesAndCursor(t, tt.sql)
				items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				if got := containsLabel(items, tt.label); got != tt.want {
					t.Errorf("%s: %q present = %v, want %v; items = %v", tt.sql, tt.label, got, tt.want, labels(items))
				}
			}
			if visible {
				qp.editor.SetText("SELECT * FROM queryinsights.")
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
				for _, r := range "sql_p" {
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
				}
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
				if got, want := qp.editor.Text(), "SELECT * FROM queryinsights.sql_pool_insights"; got != want {
					t.Fatalf("accepting view produced %q, want %q", got, want)
				}
			}
		})
	}
}

func TestCompletionInventoryLoadsScalarFunctionsInExpressionContexts(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		for _, denied := range []bool{false, true} {
			t.Run(fmt.Sprintf("fabric=%v/denied=%v", fabric, denied), func(t *testing.T) {
				f := gosmotest.New(t)
				if fabric {
					f.Info.EngineEdition = gosmo.EngineAzureSynapseSrvls
				}
				srv := f.Server()
				empty := gosmotest.Set{Columns: []string{"unused"}}
				f.OnFunc(func(q gosmotest.Query) bool {
					return strings.Contains(q.Text, "o.type IN ('U','V')")
				}, gosmotest.Sets(empty, empty,
					gosmotest.Set{Columns: []string{"object_id", "schema", "name", "type"},
						Rows: [][]any{{int64(3), "dbo", "TableValue", "IF"}}},
					gosmotest.Set{Columns: []string{"object_id", "name", "type", "length", "precision", "scale", "nullable", "hidden",
						"identity", "computed", "sparse", "columnset", "generated", "starhidden", "graph"},
						Rows: [][]any{{int64(3), "Value", "int", int64(4), int64(10), int64(0), false, false, false, false, false, false, int64(0), false, int64(0)}}},
					empty, empty))
				functions := gosmotest.Rows(
					[]any{int64(1), "dbo", "ScalarValue", time.Unix(0, 0), time.Unix(0, 0), "FN"},
					[]any{int64(2), "dbo", "ClrValue", time.Unix(0, 0), time.Unix(0, 0), "FS"},
					[]any{int64(5), "dbo", "GETDATE", time.Unix(0, 0), time.Unix(0, 0), "FN"},
					[]any{int64(3), "dbo", "TableValue", time.Unix(0, 0), time.Unix(0, 0), "IF"})
				external := gosmotest.Rows([]any{int64(4), "dbo", "HW3", time.Unix(0, 0), time.Unix(0, 0), "XF"})
				if denied {
					functions = gosmotest.Fail(errors.New("function metadata denied"))
					external = functions
				}
				f.OnFunc(func(q gosmotest.Query) bool {
					return q.Database == "testdb" && strings.Contains(q.Text, "o.type IN ('FN','TF','IF','FS','FT')")
				}, functions)
				f.OnFunc(func(q gosmotest.Query) bool {
					return q.Database == "testdb" && strings.Contains(q.Text, "o.type = 'XF'")
				}, external)
				f.OnFunc(func(gosmotest.Query) bool { return true }, gosmotest.Fail(errors.New("optional metadata unavailable")))
				qp := newTestQueryPanelWithInventory(t, "testdb", nil)
				qp.conn.Server = srv
				inv := qp.currentInventory()
				qp.app.refreshCompletionInventory(qp.conn, qp.database)
				drainUntil(t, qp.app, func() bool { return !inv.loading }, "scalar function inventory")
				if inv.err != nil {
					t.Fatalf("optional function read disabled the catalog: %v", inv.err)
				}
				for _, sql := range []string{
					"SELECT dbo.|", "SELECT [dbo].|", "SELECT |",
					"SELECT * FROM dbo.Customers WHERE dbo.|",
					"SELECT * FROM dbo.Customers WHERE Id = dbo.|",
					"SELECT * FROM dbo.|", "SELECT * FROM dbo.Customers CROSS APPLY dbo.|",
					"SELECT dbo.| FROM dbo.Customers AS dbo", "SELECT 1 AS dbo.|",
				} {
					lines, row, col := linesAndCursor(t, sql)
					items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
					scalar := !strings.HasSuffix(sql, "FROM dbo.|") &&
						!strings.Contains(sql, "APPLY dbo.") && !strings.Contains(sql, "AS dbo")
					for _, label := range []string{"dbo.ScalarValue", "dbo.ClrValue", "dbo.HW3"} {
						want := scalar && !denied && (label != "dbo.HW3" || fabric)
						if containsLabel(items, label) != want {
							t.Errorf("%s: %s present != %v: %v", sql, label, want, labels(items))
						}
					}
					source := strings.HasSuffix(sql, "FROM dbo.|") || strings.Contains(sql, "APPLY dbo.")
					if containsLabel(items, "dbo.TableValue") != source {
						t.Errorf("%s: table-valued function context is incorrect: %v", sql, labels(items))
					}
				}
				if !denied {
					for _, sql := range []string{"SELECT dbo.GET|", "SELECT GET|"} {
						lines, row, col := linesAndCursor(t, sql)
						items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
						found := false
						for _, item := range items {
							if item.Label == "dbo.GETDATE" {
								found = true
								if item.CursorOffset != -1 {
									t.Errorf("%s: UDF arguments caret offset = %d, want -1", sql, item.CursorOffset)
								}
							}
						}
						if !found {
							t.Errorf("%s: missing scalar UDF named like a built-in", sql)
						}
					}
					qp.editor.SetText("SELECT dbo.")
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
					for _, r := range "ScalarV" {
						qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
					}
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
					if got := qp.editor.Text(); got != "SELECT dbo.ScalarValue()" {
						t.Fatalf("scalar function insertion = %q", got)
					}
				}
			})
		}
	}
}

func TestSQLCompletionSchemaSeparatesSourcesExpressionsAndProcedures(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		t.Run(fmt.Sprintf("fabric=%v", fabric), func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if fabric {
				f := gosmotest.New(t)
				f.Info.EngineEdition = gosmo.EngineAzureSynapseSrvls
				qp.conn.Server = f.Server()
			}
			inv := qp.currentInventory()
			inv.catalog.Functions = []gosmo.CatalogObject{{Schema: "dbo", Name: "TableValue", Type: gosmo.CatalogFunction}}
			inv.applyCatalog(inv.catalog, inv.collation)
			inv.setScalarFunctions([]*gosmo.UserDefinedFunction{
				{Schema: "dbo", Name: "ScalarValue", FuncType: "FN"},
				{Schema: "dbo", Name: "HW3", FuncType: "XF"},
			})
			inv.procedures = []*gosmo.StoredProcedure{{Schema: "dbo", Name: "GetCustomers"}}
			for _, sql := range []string{
				"SELECT * FROM dbo.C|", "SELECT * FROM dbo.[C|",
				"SELECT * FROM dbo.Customers JOIN dbo.C|",
			} {
				lines, row, col := linesAndCursor(t, sql)
				items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				if !containsLabel(items, "dbo.Customers") {
					t.Errorf("%s: missing table source: %v", sql, labels(items))
				}
			}
			for _, sql := range []string{
				"SELECT | FROM dbo.Customers",
				"SELECT * FROM dbo.Customers WHERE |",
				"SELECT * FROM dbo.Customers WHERE d|",
				"SELECT * FROM dbo.Customers GROUP BY |",
				"SELECT * FROM dbo.Customers GROUP BY d|",
				"SELECT 1 GROUP BY |",
				"SELECT 1 GROUP BY d|",
				"SELECT * FROM |",
				"SELECT * FROM d|",
				"SELECT * FROM dbo.Customers JOIN |",
				"EXEC |",
				"EXEC d|",
			} {
				lines, row, col := linesAndCursor(t, sql)
				items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				found := false
				for _, item := range items {
					if item.Label == "dbo" && item.Detail == "schema" {
						found = true
					}
					source := strings.HasSuffix(sql, "FROM |") || strings.HasSuffix(sql, "FROM d|") ||
						strings.HasSuffix(sql, "JOIN |")
					if !source && (item.Detail == "table" || item.Detail == "view" || item.Detail == "table-valued function") {
						t.Errorf("%s: unexpected source object %q", sql, item.Label)
					}
				}
				if !found {
					t.Errorf("%s: missing dbo schema: %v", sql, labels(items))
				}
				if strings.HasSuffix(sql, " |") && strings.Contains(sql, "FROM dbo.Customers ") &&
					!strings.Contains(sql, " JOIN ") && !containsLabel(items, "Id") {
					t.Errorf("%s: schema suggestions displaced columns: %v", sql, labels(items))
				}
			}
			for _, tt := range []struct {
				sql, kind string
			}{
				{"SELECT dbo.|", "expression"},
				{"SELECT [dbo].|", "expression"},
				{"SELECT dbo.[|", "expression"},
				{"SELECT dbo.Sca| FROM dbo.Customers", "expression"},
				{"SELECT * FROM dbo.Customers WHERE dbo.|", "expression"},
				{"SELECT * FROM dbo.Customers GROUP BY dbo.|", "expression"},
				{"SELECT * FROM dbo.Customers ORDER BY dbo.|", "expression"},
				{"SELECT * FROM dbo.|", "source"},
				{"SELECT * FROM dbo.[|", "source"},
				{"SELECT * FROM dbo.Customers JOIN dbo.|", "source"},
				{"SELECT * FROM dbo.Customers CROSS APPLY dbo.|", "apply"},
				{"EXEC dbo.|", "procedure"},
				{"EXEC dbo.[|", "procedure"},
				{"EXECUTE dbo.|", "procedure"},
				{"EXEC @rc = dbo.|", "procedure"},
				{"SELECT dbo.| FROM dbo.Customers AS dbo", "columns"},
				{"SELECT 1 FROM dbo.Customers dbo WHERE EXISTS (SELECT dbo.| FROM dbo.Orders)", "columns"},
			} {
				lines, row, col := linesAndCursor(t, tt.sql)
				items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				for _, item := range items {
					if item.Detail == "keyword" {
						continue
					}
					valid := tt.kind == "expression" && item.Detail == "function" ||
						tt.kind == "source" && (item.Detail == "table" || item.Detail == "view" || item.Detail == "table-valued function") ||
						tt.kind == "apply" && item.Detail == "table-valued function" ||
						tt.kind == "procedure" && item.Detail == "stored procedure" ||
						tt.kind == "columns" && item.Label != "dbo.ScalarValue" && item.Label != "dbo.HW3" &&
							item.Label != "dbo.Customers" && item.Label != "dbo.Orders" && item.Label != "dbo.vActiveCustomers" &&
							item.Label != "dbo.GetCustomers" && item.Label != "dbo.TableValue"
					if !valid {
						t.Errorf("%s: unexpected %s %q", tt.sql, item.Detail, item.Label)
					}
				}
				want := map[string]string{"expression": "dbo.ScalarValue", "source": "dbo.Customers",
					"apply": "dbo.TableValue", "procedure": "dbo.GetCustomers", "columns": "Id"}[tt.kind]
				if !containsLabel(items, want) {
					t.Errorf("%s: missing %q: %v", tt.sql, want, labels(items))
				}
				if tt.kind == "source" && (!containsLabel(items, "dbo.vActiveCustomers") || !containsLabel(items, "dbo.TableValue")) {
					t.Errorf("%s: missing view or TVF: %v", tt.sql, labels(items))
				}
			}
		})
	}
}

func TestSQLCompletionScalarScopeReview(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
	qp.conn.Server = fabricConn(t).Server
	inv := qp.currentInventory()
	inv.setScalarFunctions([]*gosmo.UserDefinedFunction{
		{Schema: "dbo", Name: "ScalarValue", FuncType: "FN"},
		{Schema: "dbo", Name: "HW3", FuncType: "XF"},
		{Schema: "odd schema", Name: "two words", FuncType: "FN"},
	})
	for _, sql := range []string{
		"SELECT * FROM dbo.Customers GROUP BY Sca|",
		"SELECT 1 GROUP BY HW|",
	} {
		lines, row, col := linesAndCursor(t, sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		want := "dbo.ScalarValue"
		if strings.Contains(sql, "HW|") {
			want = "dbo.HW3"
		}
		if !containsLabel(items, want) {
			t.Errorf("%s: missing scalar function %q: %v", sql, want, labels(items))
		}
	}
	for _, sql := range []string{
		"SELECT dbo.| FROM dbo.Unavailable dbo",
		"SELECT 1 FROM dbo.Unavailable dbo WHERE EXISTS (SELECT dbo.|)",
	} {
		lines, row, col := linesAndCursor(t, sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		if len(items) != 0 {
			t.Errorf("%s: unresolved alias exposed schema objects: %v", sql, labels(items))
		}
	}
	for _, tt := range []struct{ sql, text string }{
		{"SELECT [odd schema].[tw|", "[two words]()"},
		{"SELECT [odd schema].[tw|](1)", "[two words]"},
	} {
		lines, row, col := linesAndCursor(t, tt.sql)
		items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		found := false
		for _, item := range items {
			if item.Label == "odd schema.two words" {
				found = true
				if item.Text != tt.text {
					t.Errorf("%s: quoted function text = %q, want %q", tt.sql, item.Text, tt.text)
				}
			}
		}
		if !found {
			t.Errorf("%s: function-only quoted schema was not recognized", tt.sql)
		}
	}
}

func TestSQLScalarFunctionCompletionPreservesCallSuffixInEditor(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		for _, tt := range []struct {
			schema, name, sql, want string
		}{
			{"dbo", "ScalarValue", "SELECT dbo.Sca|(1)", "SELECT dbo.ScalarValue(|1)"},
			{"dbo", "GETDATE", "SELECT dbo.GET| /* keep */ (1)", "SELECT dbo.GETDATE /* keep */ (|1)"},
			{"odd schema", "two words", "SELECT [odd schema].[tw|](1)", "SELECT [odd schema].[two words](|1)"},
			{"odd]schema", "value]name", "SELECT [odd]]schema].[va|](1)", "SELECT [odd]]schema].[value]]name](|1)"},
			{"dbo", "ScalarValue", "SELECT 1;\nSELECT dbo.Sca| -- keep\n(1)", "SELECT 1;\nSELECT dbo.ScalarValue -- keep\n(|1)"},
		} {
			t.Run(fmt.Sprintf("fabric=%v/%s", fabric, tt.sql), func(t *testing.T) {
				qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
				function := &gosmo.UserDefinedFunction{Schema: tt.schema, Name: tt.name, FuncType: "FN"}
				if fabric {
					qp.conn.Server = fabricConn(t).Server
					function.FuncType = "XF"
				}
				qp.currentInventory().setScalarFunctions([]*gosmo.UserDefinedFunction{function})
				_, row, col := linesAndCursor(t, tt.sql)
				qp.editor.SetText(strings.Replace(tt.sql, "|", "", 1))
				qp.editor.SelectRange(row, col, row, col)
				qp.editor.ClearSelection()
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl))
				if qp.editor.OverlayActive() {
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
				}
				_, wantRow, wantCol := linesAndCursor(t, tt.want)
				gotRow, gotCol := qp.editor.CursorPos()
				if got := qp.editor.Text(); got != strings.Replace(tt.want, "|", "", 1) ||
					gotRow != wantRow || gotCol != wantCol {
					t.Fatalf("completion = %q at %d:%d, want %q at %d:%d",
						got, gotRow, gotCol, tt.want, wantRow, wantCol)
				}
				qp.editor.Undo()
				gotRow, gotCol = qp.editor.CursorPos()
				if got := qp.editor.Text(); got != strings.Replace(tt.sql, "|", "", 1) || gotRow != row || gotCol != col {
					t.Fatalf("undo = %q at %d:%d, want %q at %d:%d", got, gotRow, gotCol, tt.sql, row, col)
				}
				qp.editor.Redo()
				gotRow, gotCol = qp.editor.CursorPos()
				if got := qp.editor.Text(); got != strings.Replace(tt.want, "|", "", 1) ||
					gotRow != wantRow || gotCol != wantCol {
					t.Fatalf("redo = %q at %d:%d, want %q at %d:%d", got, gotRow, gotCol, tt.want, wantRow, wantCol)
				}
			})
		}
	}
}

func TestSQLScalarInventoryPreservesBuiltinSelectionInEditor(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		for _, tt := range []struct{ name, want string }{
			{"SUM", "SELECT SUM(|)"},
			{"ROW_NUMBER", "SELECT ROW_NUMBER() OVER (ORDER BY |)"},
			{"GETDATE", "SELECT GETDATE()|"},
		} {
			t.Run(fmt.Sprintf("fabric=%v/%s", fabric, tt.name), func(t *testing.T) {
				qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
				function := &gosmo.UserDefinedFunction{Schema: "dbo", Name: tt.name, FuncType: "FN"}
				if fabric {
					qp.conn.Server = fabricConn(t).Server
					function.FuncType = "XF"
				}
				qp.currentInventory().setScalarFunctions([]*gosmo.UserDefinedFunction{function})
				sql := "SELECT " + strings.ToLower(tt.name)
				lines, row, col := linesAndCursor(t, sql+"|")
				items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				if !containsLabel(items, tt.name) || !containsLabel(items, "dbo."+tt.name) {
					t.Fatalf("builtin or UDF candidate missing: %v", labels(items))
				}
				qp.editor.SetText(sql)
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl))
				if qp.editor.OverlayActive() {
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
				}
				_, wantRow, wantCol := linesAndCursor(t, tt.want)
				gotRow, gotCol := qp.editor.CursorPos()
				if got := qp.editor.Text(); got != strings.Replace(tt.want, "|", "", 1) ||
					gotRow != wantRow || gotCol != wantCol {
					t.Fatalf("completion = %q at %d:%d, want %q at %d:%d",
						got, gotRow, gotCol, tt.want, wantRow, wantCol)
				}
			})
		}
	}
}

func TestSQLScalarFunctionCompletionGrammar(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		t.Run(fmt.Sprintf("fabric=%v", fabric), func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if fabric {
				qp.conn.Server = fabricConn(t).Server
			}
			inv := qp.currentInventory()
			inv.catalog.Functions = []gosmo.CatalogObject{{Schema: "dbo", Name: "TableValue", Type: gosmo.CatalogFunction}}
			inv.applyCatalog(inv.catalog, inv.collation)
			inv.setScalarFunctions([]*gosmo.UserDefinedFunction{{Schema: "dbo", Name: "ScalarValue", FuncType: "FN"}})
			for _, tt := range []struct {
				sql  string
				want bool
			}{
				{"SELECT Sca| FROM dbo.Customers", true},
				{"SELECT COUNT(Sca|) FROM dbo.Customers", true},
				{"SELECT * FROM dbo.Customers WHERE Id = Sca|", true},
				{"SELECT * FROM dbo.Customers GROUP BY Sca|", true},
				{"SELECT * FROM dbo.Customers GROUP BY Name, Sca|", true},
				{"SELECT * FROM dbo.Customers GROUP BY dbo.ScalarValue(Sca|)", true},
				{"SELECT * FROM dbo.Customers GROUP BY (Sca|)", true},
				{"SELECT * FROM dbo.Customers GROUP BY (dbo.Sca|)", true},
				{"SELECT * FROM dbo.Customers GROUP BY ROLLUP(Sca|)", true},
				{"SELECT * FROM dbo.Customers GROUP BY dbo.ScalarValue(dbo.Sca|)", true},
				{"SELECT SUM(Id) OVER (PARTITION BY Sca|) FROM dbo.Customers", true},
				{"WITH q AS (SELECT * FROM dbo.Customers) SELECT * FROM q GROUP BY Sca|", true},
				{"SELECT * FROM dbo.TableValue(Sca|)", true},
				{"UPDATE dbo.Customers SET Name = Sca|", true},
				{"UPDATE dbo.Customers SET Name = dbo.ScalarValue(1 Sca|)", false},
				{"INSERT INTO dbo.Customers (Name) VALUES (dbo.ScalarValue(1 Sca|))", false},
				{"DELETE FROM dbo.Customers WHERE Id = Sca|", true},
				{"SELECT * FROM dbo.Sca|", false},
				{"SELECT * FROM dbo.Customers CROSS APPLY dbo.Sca|", false},
				{"SELECT 1 AS dbo.Sca|", false},
				{"SELECT Name COLLATE dbo.Sca| FROM dbo.Customers", false},
				{"SELECT * FROM dbo.Customers GROUP BY Name Sca|", false},
				{"SELECT * FROM dbo.Customers GROUP BY Name dbo.Sca|", false},
				{"SELECT * FROM dbo.Customers GROUP BY Name COLLATE dbo.Sca|", false},
				{"SELECT * FROM dbo.Customers GROUP BY dbo.ScalarValue(Name) Sca|", false},
				{"SELECT * FROM dbo.Customers GROUP BY dbo.ScalarValue(Name Sca|)", false},
				{"SELECT ) + dbo.ScalarValue(1 Sca|", false},
				{"SELECT * FROM dbo.Customers GROUP BY (Name COLLATE dbo.Sca|)", false},
				{"SELECT CAST(Name AS dbo.Sca|) FROM dbo.Customers", false},
				{"SELECT DATEPART(Sca|, GETDATE())", false},
				{"SELECT JSON_VALUE(Name, Sca|) FROM dbo.Customers", false},
				{"EXEC dbo.Sca|", false},
				{"EXEC dbo.proc @p = Sca|", false},
				{"INSERT INTO dbo.Customers (Sca|)", false},
				{"CREATE TABLE dbo.NewTable (Sca|)", false},
			} {
				lines, row, col := linesAndCursor(t, tt.sql)
				items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				if containsLabel(items, "dbo.ScalarValue") != tt.want {
					t.Errorf("%s: scalar function present != %v: %v", tt.sql, tt.want, labels(items))
				}
			}
		})
	}
}

func TestSQLSchemaCompletionGrammar(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		t.Run(fmt.Sprintf("fabric=%v", fabric), func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if fabric {
				qp.conn.Server = fabricConn(t).Server
			}
			qp.currentInventory().setScalarFunctions([]*gosmo.UserDefinedFunction{{Schema: "dbo", Name: "ScalarValue", FuncType: "FN"}})
			for _, tt := range []struct {
				sql  string
				want bool
			}{
				{"SELECT db| FROM dbo.Customers", true},
				{"SELECT * FROM db|", true},
				{"EXEC db|", true},
				{"SELECT * FROM dbo.Customers WHERE Id = db|", true},
				{"SELECT * FROM dbo.Customers GROUP BY db|", true},
				{"SELECT 1 GROUP BY [|", true},
				{"SELECT * FROM dbo.Customers GROUP BY Name, db|", true},
				{"SELECT * FROM dbo.Customers GROUP BY (db|)", true},
				{"SELECT * FROM dbo.Customers GROUP BY Name db|", false},
				{"SELECT 1 GROUP BY 1 db|", false},
				{"SELECT 1 GROUP BY 1 [|", false},
				{"SELECT * FROM dbo.Customers GROUP BY dbo.ScalarValue(Name) db|", false},
				{"SELECT * FROM dbo.Customers GROUP BY Name COLLATE db|", false},
				{"SELECT * FROM dbo.Customers ORDER BY Name db|", false},
				{"SELECT * FROM dbo.Customers WHERE Id = 1 db|", false},
			} {
				lines, row, col := linesAndCursor(t, tt.sql)
				items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				if containsLabel(items, "dbo") != tt.want {
					t.Errorf("%s: schema present != %v: %v", tt.sql, tt.want, labels(items))
				}
			}
		})
	}
}

func TestSQLScalarInventoryPreservesBuiltinCompletion(t *testing.T) {
	builtins := func(items []editor.CompletionItem) []editor.CompletionItem {
		return slices.DeleteFunc(items, func(item editor.CompletionItem) bool {
			_, builtin := completionBuiltins[strings.ToUpper(item.Label)]
			return !builtin && item.Detail != "keyword"
		})
	}
	for _, fabric := range []bool{false, true} {
		for _, sql := range []string{
			"SELECT ab| FROM dbo.Customers",
			"SELECT su| FROM dbo.Orders",
			"SELECT * FROM dbo.Customers WHERE Id = ab|",
			"SELECT Name FROM dbo.Customers GROUP BY ab|",
			"SELECT Name FROM dbo.Customers GROUP BY ROLLUP(ab|)",
			"SELECT Name FROM dbo.Customers GROUP BY Name HAVING su|",
			"SELECT * FROM dbo.Customers ORDER BY row_n|",
			"SELECT SUM(Id) OVER (PARTITION BY ab|) FROM dbo.Customers",
			"SELECT COALESCE(ab|, 0) FROM dbo.Customers",
			"SELECT * FROM dbo.fnOrdersFor(ab|)",
			"SELECT * FROM dbo.Customers c CROSS APPLY dbo.fnOrdersFor(ab|) f",
			"SELECT * FROM dbo.Customers c OUTER APPLY dbo.fnOrdersFor(ab|) f",
			"WITH q AS (SELECT * FROM dbo.Customers) SELECT COALESCE(ab|, 0) FROM q",
			"SELECT 1;\nSELECT ab| FROM dbo.Customers",
			"DECLARE @p int;\nUPDATE dbo.Customers SET Id = ab|",
			"SELECT DATEPART(mo|, GETDATE())",
			"SELECT CAST(Name AS in|) FROM dbo.Customers",
			"SELECT JSON_VALUE(Name, |) FROM dbo.Customers",
			"SELECT 1 AS ab|",
			"SELECT Name COLLATE ab| FROM dbo.Customers",
			"CREATE PROCEDURE dbo.p @p in| AS BEGIN SELECT 1; END",
			"CREATE FUNCTION dbo.f() RETURNS int AS BEGIN RETURN ab| END",
			"EXEC dbo.GetCustomers @value = ab|",
		} {
			t.Run(fmt.Sprintf("fabric=%v/%s", fabric, sql), func(t *testing.T) {
				qp := newTestQueryPanelWithFunctions(t)
				if fabric {
					qp.conn.Server = fabricConn(t).Server
				}
				lines, row, col := linesAndCursor(t, sql)
				before, from := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				before = builtins(before)
				if strings.Contains(sql, " APPLY ") || strings.HasPrefix(sql, "WITH ") || strings.Contains(sql, "\n") {
					if !containsLabel(before, "ABS") {
						t.Fatalf("complex-path baseline did not exercise ABS: %v", labels(before))
					}
				}
				functions := []*gosmo.UserDefinedFunction{
					{Schema: "dbo", Name: "ScalarValue", FuncType: "FN"},
					{Schema: "dbo", Name: "ClrValue", FuncType: "FS"},
					{Schema: "dbo", Name: "ABS", FuncType: "FN"},
					{Schema: "dbo", Name: "GETDATE", FuncType: "FN"},
				}
				if fabric {
					functions = append(functions, &gosmo.UserDefinedFunction{Schema: "dbo", Name: "HW3", FuncType: "XF"})
				}
				qp.currentInventory().setScalarFunctions(functions)
				after, gotFrom := qp.sqlCompletionCandidates(completionReq(lines, row, col))
				after = builtins(after)
				if gotFrom != from || !slices.Equal(before, after) {
					t.Fatalf("UDF inventory changed builtin templates/caret/replacement: from %d/%d, before %+v, after %+v",
						from, gotFrom, before, after)
				}
			})
		}
	}
}

func TestSQLScalarAndSchemaCompletionEditor(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		t.Run(fmt.Sprintf("fabric=%v", fabric), func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			if fabric {
				qp.conn.Server = fabricConn(t).Server
			}
			qp.currentInventory().setScalarFunctions([]*gosmo.UserDefinedFunction{{Schema: "dbo", Name: "ScalarValue", FuncType: "FN"}})
			qp.editor.SetText("SELECT 1 GROUP BY ")
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
			for _, r := range "Sca" {
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
			}
			if !qp.editor.OverlayActive() {
				t.Fatal("GROUP BY scalar UDF did not open the editor completion popup")
			}
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
			if got := qp.editor.Text(); got != "SELECT 1 GROUP BY dbo.ScalarValue()" {
				t.Fatalf("scalar completion committed %q", got)
			}
			for _, tt := range []struct {
				text string
				want bool
			}{
				{"SELECT 1 GROUP BY [", true},
				{"SELECT 1 GROUP BY 1 [", false},
			} {
				qp.editor.SetText(tt.text)
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl))
				if qp.editor.OverlayActive() != tt.want {
					t.Errorf("%s: forced editor completion popup != %v", tt.text, tt.want)
				}
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
			}
		})
	}
}

func TestCompletionInventoryLoadsProcedureSuggestions(t *testing.T) {
	for _, tt := range []struct {
		name   string
		denied bool
	}{{"available", false}, {"denied", true}} {
		t.Run(tt.name, func(t *testing.T) {
			f := gosmotest.New(t)
			srv := f.Server()
			empty := gosmotest.Set{Columns: []string{"unused"}}
			f.OnFunc(func(q gosmotest.Query) bool {
				return strings.Contains(q.Text, "o.type IN ('U','V')")
			}, gosmotest.Sets(empty, empty, empty, empty, empty, empty))
			procedures := gosmotest.Rows([]any{int64(10), "dbo", "GetCustomers", time.Unix(0, 0), time.Unix(0, 0)})
			if tt.denied {
				procedures = gosmotest.Fail(errors.New("procedure metadata denied"))
			}
			f.OnFunc(func(q gosmotest.Query) bool {
				return q.Database == "testdb" && strings.Contains(q.Text, "sys.procedures")
			}, procedures)
			f.OnFunc(func(q gosmotest.Query) bool {
				return q.Database == "testdb" && strings.Contains(q.Text, "sys.all_objects") &&
					strings.Contains(q.Text, "o.type IN ('P','PC','X')")
			}, gosmotest.Rows(
				[]any{int64(20), "sys", "sp_help", time.Unix(0, 0), time.Unix(0, 0)},
				[]any{int64(21), "sys", "sp_describe_first_result_set", time.Unix(0, 0), time.Unix(0, 0)},
				[]any{int64(22), "sys", "xp_msver", time.Unix(0, 0), time.Unix(0, 0)},
			))
			f.OnFunc(func(gosmotest.Query) bool { return true }, gosmotest.Fail(errors.New("optional metadata unavailable")))
			qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
			qp.conn.Server = srv
			inv := qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, qp.database)]
			qp.app.refreshCompletionInventory(qp.conn, qp.database)
			drainUntil(t, qp.app, func() bool { return !inv.loading }, "the procedure inventory to load")
			if inv.err != nil || inv.catalog == nil {
				t.Fatalf("procedure read disabled the catalog: %v", inv.err)
			}
			lines, row, col := linesAndCursor(t, "|")
			items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
			if !containsLabel(items, "sys.sp_help") || !containsLabel(items, "sys.sp_describe_first_result_set") ||
				containsLabel(items, "sys.xp_msver") {
				t.Errorf("items %v: want both system sp_ procedures, but not xp_msver", labels(items))
			}
			if got := containsLabel(items, "dbo.GetCustomers"); got == tt.denied {
				t.Fatalf("items %v: procedure present = %v, want %v", labels(items), got, !tt.denied)
			}
			if !tt.denied {
				qp.editor.SetText("EXEC dbo.")
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
				for _, r := range "get" {
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
				}
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
				if got, want := qp.editor.Text(), "EXEC dbo.GetCustomers "; got != want {
					t.Fatalf("accepting procedure produced %q, want %q", got, want)
				}
			}
		})
	}
}

// evictInventory must only drop the entry the finishing load actually
// belongs to. The sys-schema loader used to delete unconditionally, so this
// sequence stranded a live load: disconnect (purgeCompletionInventories
// drops the entry) → reconnect to the same server (a new entry goes in under
// the same key, with its own fetch in flight) → the old connection's fetch
// finally fails and evicts the *new* entry. Its load then completed into an
// object no longer in the map, leaving sys completion unavailable until some
// later lookup started a third load.
func TestEvictInventoryOnlyDropsItsOwnEntry(t *testing.T) {
	stale := &completionInventory{}
	live := &completionInventory{}
	const key = "srv,1433,,sa"

	m := map[string]*completionInventory{key: live}

	evictInventory(m, key, stale)
	if m[key] != live {
		t.Fatal("a stale load's eviction removed the newer entry installed after a reconnect")
	}

	evictInventory(m, key, live)
	if _, ok := m[key]; ok {
		t.Error("the current entry's own eviction did not remove it, so the next lookup won't retry")
	}
}

// Eviction of a key that isn't there at all (both entries already purged)
// must be a no-op rather than panicking or inserting anything.
func TestEvictInventoryMissingKeyIsNoOp(t *testing.T) {
	m := map[string]*completionInventory{}
	evictInventory(m, "gone", &completionInventory{})
	if len(m) != 0 {
		t.Errorf("evicting a missing key left the map with %d entries, want 0", len(m))
	}
}

// A disconnect must supersede every load it purges, not merely stop it. The
// purge deletes the entry, so a fetch that completed just before the
// disconnect has nowhere to land — but Cancel leaves seq untouched, so its
// callback still passed Done, applied the catalog to an entry no longer in the
// map, and called setStatus, replacing "Disconnected" on the status bar with
// "Autocomplete ready for <db>". Abandon is the one that supersedes; see
// latest, and ARCHITECTURE.md § Latest-only loads.
//
// Mutation check: put either Abandon back to Cancel and the matching subtest
// fails.
func TestPurgeCompletionInventoriesAbandonsInFlightLoads(t *testing.T) {
	opts := config.Connection{Server: "srv", User: "sa"}
	sc := &db.ServerConn{Opts: opts}
	serverKey := sysCompletionInventoryKey(opts)

	perDB := &completionInventory{loading: true, serverKey: serverKey}
	sys := &completionInventory{loading: true, serverKey: serverKey}

	// Each entry has a fetch in flight, exactly as loadCompletionInventory
	// leaves it: a token the callback will hand back to Done.
	_, perDBToken := perDB.load.Begin(context.Background())
	_, sysToken := sys.load.Begin(context.Background())

	a := newTestApp()
	a.completion.inventories = map[string]*completionInventory{
		completionInventoryKey(opts, "AdventureWorks"): perDB,
	}
	a.completion.sysInventories = map[string]*completionInventory{serverKey: sys}

	a.purgeCompletionInventories(sc)

	if len(a.completion.inventories) != 0 || len(a.completion.sysInventories) != 0 {
		t.Fatalf("purge left %d per-database and %d sys entries, want 0 and 0",
			len(a.completion.inventories), len(a.completion.sysInventories))
	}

	if perDB.load.Done(perDBToken) {
		t.Error("a purged per-database load is still current, so its result would apply a catalog to a dropped entry and overwrite the Disconnected status")
	}
	if sys.load.Done(sysToken) {
		t.Error("a purged sys-schema load is still current, so its result would apply a catalog to a dropped entry and overwrite the Disconnected status")
	}
}

// Two identities on one server — Windows and Entra Default, both with an
// empty User — get their own catalogs and saved OE filters, and disconnecting
// one leaves the other's alone. They shared one key when it was built from
// User: the second connection was served a catalog filtered by the first's
// metadata visibility, and a disconnect purged both.
func TestTwoIdentitiesOnOneServerKeepTheirOwnCaches(t *testing.T) {
	win := &db.ServerConn{Opts: config.Connection{Server: "srv", AuthMethod: config.AuthWindows}}
	entra := &db.ServerConn{Opts: config.Connection{Server: "srv", AuthMethod: config.AuthEntraDefault}}
	if sysCompletionInventoryKey(win.Opts) == sysCompletionInventoryKey(entra.Opts) {
		t.Error("Windows and Entra Default on one server share a completion key")
	}

	a := newTestApp()
	a.completion.inventories = map[string]*completionInventory{}
	a.completion.sysInventories = map[string]*completionInventory{}
	for _, sc := range []*db.ServerConn{win, entra} {
		k := sysCompletionInventoryKey(sc.Opts)
		a.completion.inventories[completionInventoryKey(sc.Opts, "appdb")] = &completionInventory{serverKey: k}
		a.completion.sysInventories[k] = &completionInventory{serverKey: k}
	}
	folder := nodeData{Type: NodeTables, DBName: "appdb"}
	a.rememberFilter(entra, folder, nameFilter("cust"))

	a.purgeCompletionInventories(win)

	if _, ok := a.completion.sysInventories[sysCompletionInventoryKey(entra.Opts)]; !ok {
		t.Error("disconnecting the Windows login purged the Entra login's sys catalog")
	}
	if _, ok := a.completion.inventories[completionInventoryKey(entra.Opts, "appdb")]; !ok {
		t.Error("disconnecting the Windows login purged the Entra login's appdb catalog")
	}
	if len(a.completion.inventories) != 1 || len(a.completion.sysInventories) != 1 {
		t.Errorf("after the purge: %d per-database and %d sys entries, want 1 and 1 (the Entra login's)",
			len(a.completion.inventories), len(a.completion.sysInventories))
	}

	winTables := []*explorerNode{{data: folder}}
	a.restoreFilters(win, winTables)
	if winTables[0].data.Filter != nil {
		t.Error("the Entra login's saved filter was restored on the Windows login's Tables folder")
	}
	entraTables := []*explorerNode{{data: folder}}
	a.restoreFilters(entra, entraTables)
	if entraTables[0].data.Filter == nil {
		t.Error("the Entra login's saved filter was not restored on its own Tables folder")
	}
}

// openPlaceholderPopup hosts qp, points it at a database whose inventory is
// still loading, and types a FROM-clause prefix so its popup opens on the
// "Loading suggestions..." row. It returns a pointer to the items the
// provider answered last, which the editor keeps no public view of.
func openPlaceholderPopup(t *testing.T, qp *QueryPanel, database string) *[]editor.CompletionItem {
	t.Helper()
	qp.app.panels.AddPanel(qp)
	qp.database = database
	qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, database)] = &completionInventory{
		loading: true, serverKey: sysCompletionInventoryKey(qp.conn.Opts),
	}
	last := new([]editor.CompletionItem)
	qp.editor.SetCompletionProvider(func(req editor.CompletionRequest) ([]editor.CompletionItem, int) {
		items, from := qp.sqlCompletionCandidates(req)
		*last = items
		return items, from
	})
	for _, r := range "SELECT * FROM C" {
		qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	if !qp.editor.OverlayActive() || len(*last) != 1 || !(*last)[0].Placeholder {
		t.Fatalf("setup: popup open = %v, items = %+v; want the placeholder alone", qp.editor.OverlayActive(), *last)
	}
	return last
}

// A run's USE moves the panel to another database while its popup waits
// on the old one's load. When that load lands, the popup must be re-asked and
// fill from the panel's new database. The refresh used to match panels by
// server+database, so the moved panel matched neither and the placeholder
// stayed until Escape.
//
// Mutation check: make forServerQueryPanels match on
// completionInventoryKey(qp.conn.Opts, qp.database), the old per-database
// rule, and this fails.
func TestInventoryLoadRefreshesPopupAfterUSEMovedDatabase(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "tempdb", testCustomersOrders())
	last := openPlaceholderPopup(t, qp, "master")

	qp.database = "tempdb" // the run's USE, via setResult
	masterKey := completionInventoryKey(qp.conn.Opts, "master")
	qp.app.completion.inventories[masterKey].applyCatalog(&gosmo.Catalog{}, "")
	qp.app.refreshSysCompletionPopups(qp.app.completion.inventories[masterKey].serverKey)

	if !qp.editor.OverlayActive() {
		t.Fatal("popup closed; want it filled from tempdb's inventory")
	}
	if got := labels(*last); !slices.Contains(got, "dbo.Customers") {
		t.Errorf("items = %v (%+v), want tempdb's tables in place of the placeholder", got, *last)
	}
}

// Running is never a completion gesture: every run entry point closes the
// popup before anything else, refused runs included, so a placeholder can't
// outlive the keystroke that opened it.
func TestRunEntryPointsCloseCompletion(t *testing.T) {
	for name, run := range map[string]func(*QueryPanel){
		"Execute":           (*QueryPanel).Execute,
		"ExecuteSelection":  (*QueryPanel).ExecuteSelection,
		"ShowEstimatedPlan": (*QueryPanel).ShowEstimatedPlan,
	} {
		t.Run(name, func(t *testing.T) {
			qp := newTestQueryPanelWithInventory(t, "tempdb", testCustomersOrders())
			openPlaceholderPopup(t, qp, "master")
			qp.executing = true // refuse the run: the fake connection has no session

			run(qp)
			if qp.editor.OverlayActive() {
				t.Fatalf("%s left the completion popup open", name)
			}
			// The load landing after the run must not reopen it...
			qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, "master")].applyCatalog(&gosmo.Catalog{}, "")
			qp.app.refreshSysCompletionPopups(sysCompletionInventoryKey(qp.conn.Opts))
			if qp.editor.OverlayActive() {
				t.Errorf("a refresh after %s reopened the popup", name)
			}
			// ...but it is closed, not Escape-dismissed: typing on in the
			// same token reopens it (in tempdb, which has a Customers).
			qp.database = "tempdb"
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, "u", tcell.ModNone))
			if !qp.editor.OverlayActive() {
				t.Errorf("typing after %s didn't reopen the popup — the token was suppressed", name)
			}
		})
	}
}

// A load that panics evicts its entry and must not leave a popup on the
// placeholder it would have replaced. It closes rather than refreshes: a
// refresh would start a fresh load that panics the same way, in a loop.
func TestLoadPanickedClosesWaitingPopup(t *testing.T) {
	qp := newTestQueryPanelWithInventory(t, "tempdb", testCustomersOrders())
	openPlaceholderPopup(t, qp, "master")
	key := completionInventoryKey(qp.conn.Opts, "master")
	inv := qp.app.completion.inventories[key]
	_, seq := inv.load.Begin(context.Background())

	m := qp.app.completion.inventories
	qp.app.completionLoadPanicked(&inv.load, seq, inv.serverKey, func() bool { return m[key] == inv }, func() { evictInventory(m, key, inv) })
	if _, ok := qp.app.completion.inventories[key]; ok {
		t.Error("the panicked load's entry is still cached")
	}
	if qp.editor.OverlayActive() {
		t.Error("popup still open on the placeholder after its load panicked")
	}
}

// The catalog load reads the external data sources' names, leaving out the
// one Fabric keeps for its own OneLake shortcut (hiddenDataSource).
func TestCompletionInventoryLoadsDataSources(t *testing.T) {
	f := gosmotest.New(t)
	f.Info.EngineEdition = gosmo.EngineAzureSynapseSrvls
	srv := f.Server()
	if !srv.IsFabricDW() {
		t.Fatal("the fake is not a Fabric DW")
	}
	empty := gosmotest.Set{Columns: []string{"unused"}}
	f.OnFunc(func(q gosmotest.Query) bool { return strings.Contains(q.Text, "o.type IN ('U','V')") },
		gosmotest.Sets(gosmotest.Set{Columns: []string{"object_id", "schema", "name", "type"}}, empty, empty, empty, empty, empty))
	source := func(name string) []any { return []any{name, int64(1), "https://a", "", "", "", "", "", "", ""} }
	f.OnFunc(func(q gosmotest.Query) bool { return strings.Contains(q.Text, "FROM   sys.external_data_sources") },
		gosmotest.Sets(gosmotest.Set{Columns: strings.Fields("name id location type rm cred db shard opts pushdown"),
			Rows: [][]any{source("Blob"), source("SystemDefinedOneLakeShortcut")}}))
	f.OnFunc(func(gosmotest.Query) bool { return true }, gosmotest.Fail(errors.New("optional metadata unavailable")))
	qp := newTestQueryPanelWithInventory(t, "warehouse", nil)
	qp.conn.Server = srv
	inv := qp.currentInventory()
	qp.app.refreshCompletionInventory(qp.conn, qp.database)
	drainUntil(t, qp.app, func() bool { return !inv.loading }, "the catalog to load")
	if inv.err != nil || !slices.Equal(inv.dataSources, []string{"Blob"}) {
		t.Errorf("data sources %v (%v), want [Blob]", inv.dataSources, inv.err)
	}
}
