package tui

import (
	"database/sql/driver"
	"reflect"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
)

func TestTableColumnsReadoutFollowsNavigationAndClearsNoSelection(t *testing.T) {
	sc, inst := newGConn(t, dbByNameResp(idxDatabase, 5), idxTableResp(), typedColumnResp())
	form, _ := loadPageG(t, pageTableColumns(sc, idxDatabase, idxSchema, idxTable), inst)
	grid := plainGrid(t, form)
	if got := staticValue(t, form, "Name"); got != "PlacedAt" {
		t.Fatalf("initial selected column = %q", got)
	}
	gridKey(t, grid, tcell.KeyDown)
	if name, typ := staticValue(t, form, "Name"), staticValue(t, form, "Data type"); name != "ContactPhone" || typ != "[sales].[Phone]" {
		t.Fatalf("selected column = %q, type = %q", name, typ)
	}
	grid.SetData([]string{"Column", "Type", "Null", "Key"}, nil)
	grid.OnSelectRow(-1)
	for _, label := range []string{"Name", "Data type", "Nullable", "Identity", "Identity seed",
		"Identity increment", "Default", "Collation", "Computed", "RowGuidCol"} {
		if got := staticValue(t, form, label); got != "" {
			t.Errorf("%s retained %q without a selected column", label, got)
		}
	}
	assertNoStatementsIn(t, inst, idxDatabase)
}

// The Object Explorer's column label and Table Properties' Columns grid show
// the same column's type, and both have to go through gosmo's renderer. The
// tree once had its own copy, which dropped a zero scale — datetime2(0) read
// as datetime2, which is scale 7 — and printed an alias type bare, so the tree
// and the dialog disagreed about the same column.

// typedColumnResp answers Table.Columns with a datetime2(0) column and an
// alias-typed one, in columnSelect's scan order.
func typedColumnResp() fakeResponse {
	row := func(name string, ord int64, typ string, maxLen, prec, scale int64, typeSchema string, userDefined bool) []driver.Value {
		return []driver.Value{
			name, ord,
			typ, maxLen, prec, scale,
			true, false, false,
			"", "", "",
			false, "",
			int64(0), int64(0),
			false,
			typeSchema, userDefined,
			false, false,
			false, false,
			"",
			int64(0), false, false,
			int64(0), false,
			"", "", "",
			"", "", false, int64(0), "",
			"", "", "", "", false,
			false, false,
		}
	}
	return fakeResponse{match: "FROM   sys.all_columns c", db: idxDatabase, cols: 44, rows: [][]driver.Value{
		row("PlacedAt", 1, "datetime2", 6, 19, 0, "sys", false),
		row("ContactPhone", 2, "Phone", 50, 0, 0, "sales", true),
	}}
}

func TestColumnTypeReadsTheSameInTreeAndTableProperties(t *testing.T) {
	want := []string{"datetime2(0)", "[sales].[Phone]"}

	sc, inst := newGConn(t, dbByNameResp(idxDatabase, 5), idxTableResp(), typedColumnResp())
	form, _ := loadPageG(t, pageTableColumns(sc, idxDatabase, idxSchema, idxTable), inst)
	grid := plainGrid(t, form)
	for i, w := range want {
		row := grid.Row(i)
		if row == nil {
			t.Fatalf("Table Properties grid has no row %d — the fake is under-scripted", i)
		}
		if row[1] != w {
			t.Errorf("Table Properties row %d type = %q, want %q", i, row[1], w)
		}
	}

	sc, _ = newGConn(t, dbByNameResp(idxDatabase, 5), idxTableResp(), typedColumnResp())
	l := loaderCtx{ctx: t.Context(), sc: sc}
	children, err := loadColumnsChildren(l, &explorerNode{data: nodeData{
		Type: NodeColumns, DBName: idxDatabase, Schema: idxSchema, Name: idxTable, conn: sc}})
	if err != nil {
		t.Fatalf("loadColumnsChildren: %v", err)
	}
	if len(children) != len(want) {
		t.Fatalf("got %d column nodes, want %d", len(children), len(want))
	}
	for i, w := range want {
		if !strings.Contains(children[i].label, "("+w+", ") {
			t.Errorf("OE label %q does not carry the type %q Table Properties shows", children[i].label, w)
		}
	}
}

// A view's Columns folder reads through Database.ObjectColumns (by name — a
// View has no Columns method) and labels its columns as a table's are. They
// are NodeViewColumn, which has no Delete or Rename: both are ALTER TABLE,
// which a view refuses.
func TestViewColumnsLoadAndOfferNoTableColumnOps(t *testing.T) {
	cols := typedColumnResp()
	cols.match = "OBJECT_ID(@p1)"
	cols.arg = "[" + idxSchema + "].[vOrders]"
	sc, _ := newGConn(t, dbByNameResp(idxDatabase, 5), cols)
	l := loaderCtx{ctx: t.Context(), sc: sc}
	children, err := loadViewColumnsChildren(l, &explorerNode{data: nodeData{
		Type: NodeViewColumns, DBName: idxDatabase, Schema: idxSchema, Name: "vOrders", conn: sc}})
	if err != nil {
		t.Fatalf("loadViewColumnsChildren: %v", err)
	}
	want := []string{"PlacedAt (datetime2(0), null)", "ContactPhone ([sales].[Phone], null)"}
	if len(children) != len(want) {
		t.Fatalf("got %d column nodes, want %d", len(children), len(want))
	}
	for i, c := range children {
		if c.label != want[i] {
			t.Errorf("column %d label = %q, want %q", i, c.label, want[i])
		}
		if c.data.Type != NodeViewColumn || c.data.TableName != "vOrders" || c.data.Schema != idxSchema {
			t.Errorf("column %d data = %+v, want a NodeViewColumn of %s.vOrders", i, c.data, idxSchema)
		}
	}
	if op := objectOpFor(NodeViewColumn); op != nil {
		t.Errorf("objectOpFor(NodeViewColumn) = %+v, want nil — a view column cannot be dropped or renamed", op)
	}
}

func TestColumnsDetailsShowSeparateMetadataAndKeepRowObjects(t *testing.T) {
	for _, folder := range []NodeType{NodeColumns, NodeViewColumns} {
		t.Run(nodeKinds[folder].name, func(t *testing.T) {
			response := typedColumnResp()
			response.rows[0][6] = false
			response.rows[0][16] = true
			response.rows[1][13] = "Latin1_General_100_CI_AS"
			stringColumn := append([]driver.Value(nil), response.rows[1]...)
			stringColumn[0], stringColumn[1] = "Description", int64(3)
			stringColumn[2], stringColumn[3] = "nvarchar", int64(-1)
			stringColumn[17], stringColumn[18] = "sys", false
			response.rows = append(response.rows, stringColumn)
			childType := NodeColumn
			if folder == NodeViewColumns {
				response.match = "OBJECT_ID(@p1)"
				response.arg = "[" + idxSchema + "].[" + idxTable + "]"
				childType = NodeViewColumn
			}
			sc, _ := newGConn(t, dbByNameResp(idxDatabase, 5), idxTableResp(), response)
			node := &explorerNode{data: nodeData{
				Type: folder, DBName: idxDatabase, Schema: idxSchema, Name: idxTable, conn: sc,
			}}
			var objects []nodeData
			headers, rows, err := fetchNodeDetails(t.Context(), sc, node, &objects)
			if err != nil {
				t.Fatal(err)
			}
			if want := []string{"Name", "Data Type", "Nullability", "Collation"}; !reflect.DeepEqual(headers, want) {
				t.Fatalf("headers = %v, want %v", headers, want)
			}
			want := [][]string{
				{"PlacedAt", "datetime2(0)", "NOT NULL", ""},
				{"ContactPhone", "[sales].[Phone]", "NULL", "Latin1_General_100_CI_AS"},
				{"Description", "nvarchar(MAX)", "NULL", "Latin1_General_100_CI_AS"},
			}
			if !reflect.DeepEqual(rows, want) {
				t.Fatalf("rows = %v, want %v", rows, want)
			}
			if len(objects) != len(want) {
				t.Fatalf("row objects = %d, want %d", len(objects), len(want))
			}
			for i, object := range objects {
				if object.Type != childType || object.Name != want[i][0] ||
					object.TableName != idxTable || object.Schema != idxSchema || object.DBName != idxDatabase {
					t.Errorf("row %d object = %+v, want its original column identity", i, object)
				}
				if object.IsPrimaryKey != (i == 0 && folder == NodeColumns) {
					t.Errorf("row %d primary key = %v", i, object.IsPrimaryKey)
				}
			}
		})
	}
}
