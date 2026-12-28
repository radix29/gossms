package cmd

import (
	"strings"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/dataload"
)

// Each type family gets the aggregates SQL Server accepts on it (verified
// live on 17: MIN(bit), COUNT(DISTINCT xml/text/geography), MIN(xml) and
// LEN(text/sql_variant) are Msg 8117/8116), pinned by type name.
func TestProfileAggForTypeFamilies(t *testing.T) {
	full := profileAgg{distinct: true, minMax: "%s"}
	for _, tc := range []struct {
		types []string
		want  profileAgg
	}{
		{[]string{"bit", "BIT"}, profileAgg{distinct: true, minMax: "CAST(%s AS tinyint)"}},
		{[]string{"char", "varchar", "nchar", "NVarChar", "sysname"}, profileAgg{distinct: true, minMax: "%s", length: "LEN"}},
		{[]string{"binary", "varbinary"}, profileAgg{distinct: true, minMax: "%s", length: "DATALENGTH"}},
		{[]string{"tinyint", "smallint", "int", "bigint", "decimal", "numeric", "money", "smallmoney", "float", "real"}, full},
		{[]string{"date", "time", "datetime", "datetime2", "smalldatetime", "datetimeoffset"}, full},
		{[]string{"uniqueidentifier", "sql_variant", "hierarchyid", "rowversion", "timestamp"}, full},
		{[]string{"xml", "text", "ntext", "image", "geography", "geometry", "vector", "json", ""}, profileAgg{}},
	} {
		for _, typ := range tc.types {
			if got := profileAggFor(typ, false); got != tc.want {
				t.Errorf("%q: %+v, want %+v", typ, got, tc.want)
			}
		}
	}
}

func TestProfiledColumnsResolveTheBaseType(t *testing.T) {
	cols := []*gosmo.Column{
		// An alias type: its base type's aggregates.
		{Name: "phone", DataType: "Phone", TypeSchema: "dbo", IsUserDefinedType: true},
		// A user-defined type that is no alias: a CLR type.
		{Name: "pt", DataType: "Point", TypeSchema: "dbo", IsUserDefinedType: true},
		// A type the login cannot see: DataType is its base type.
		{Name: "hidden", DataType: "int", IsUserDefinedType: true, IsTypeHidden: true},
		// Ciphertext has no order.
		{Name: "ssn", DataType: "char", ColumnEncryptionKey: "CEK1"},
		{Name: "id", DataType: "int"},
	}
	got := profiledColumns(cols, map[string]string{"dbo.Phone": "varchar"})
	want := []profileAgg{
		{distinct: true, minMax: "%s", length: "LEN"}, {}, {distinct: true, minMax: "%s"}, {}, {distinct: true, minMax: "%s"},
	}
	for i := range want {
		if got[i].col != cols[i] || got[i].agg != want[i] {
			t.Errorf("%s: %+v, want %+v", cols[i].Name, got[i].agg, want[i])
		}
	}
}

func TestProfileableLeavesOutInternalColumns(t *testing.T) {
	for _, tc := range []struct {
		c    gosmo.Column
		want bool
	}{
		{gosmo.Column{Name: "id"}, true},
		{gosmo.Column{Name: "ValidFrom", IsHidden: true, GeneratedAlwaysType: 1}, true},
		{gosmo.Column{Name: "graph_id_X", IsHidden: true, GraphType: gosmo.GraphColumnID}, false},
		{gosmo.Column{Name: "$node_id_X", GraphType: gosmo.GraphColumnIDComputed}, false},
		{gosmo.Column{Name: "MSSQL_DroppedLedgerColumn_x", IsDroppedLedgerColumn: true}, false},
	} {
		if got := profileable(&tc.c); got != tc.want {
			t.Errorf("%s: %v", tc.c.Name, got)
		}
	}
}

func TestProfileStatementsChunk(t *testing.T) {
	var cols []profiledColumn
	for i := range 2*maxProfileColumns + 1 {
		cols = append(cols, profiledColumn{col: &gosmo.Column{Name: "c" + string(rune('a'+i%26))}, agg: profileAgg{}})
	}
	stmts := profileStatements(cols, "[dbo].[t]", dataload.Fragments{Where: "x = 1"})
	if len(stmts) != 3 {
		t.Fatalf("%d statements", len(stmts))
	}
	for i, s := range stmts {
		if !strings.HasPrefix(s, "SELECT COUNT_BIG(*) AS [rows],") || !strings.HasSuffix(s, "\nFROM [dbo].[t]\nWHERE (x = 1\n)") {
			t.Errorf("statement %d:\n%s", i, s)
		}
	}
	// The aliases restart in each statement: index within the chunk.
	if !strings.Contains(stmts[2], "[nulls_0]") || strings.Contains(stmts[2], "[nulls_1]") {
		t.Errorf("last chunk:\n%s", stmts[2])
	}
	if got := profileStatements(nil, "[dbo].[t]", dataload.Fragments{}); len(got) != 1 || got[0] != "SELECT COUNT_BIG(*) AS [rows]\nFROM [dbo].[t]" {
		t.Errorf("no columns: %q", got)
	}
}

func TestNullPct(t *testing.T) {
	s := func(v string) *string { return &v }
	for _, tc := range []struct {
		nulls, rows *string
		want        any
	}{
		{s("1"), s("3"), "33.33"}, {s("0"), s("5"), "0.00"}, {s("2"), s("2"), "100.00"},
		{s("0"), s("0"), nil}, {nil, s("1"), nil}, {s("1"), nil, nil},
	} {
		got := nullPct(tc.nulls, tc.rows)
		if (got == nil) != (tc.want == nil) || got != nil && *got != tc.want {
			t.Errorf("%v/%v: %v, want %v", tc.nulls, tc.rows, got, tc.want)
		}
	}
}

// A (MAX) column gets its byte length and nothing that reads the value, and
// --top-values (one GROUP BY per column with distinct) skips it.
func TestProfileMaxColumnsAreLengthOnly(t *testing.T) {
	lenOnly := profileAgg{length: "DATALENGTH"}
	for _, typ := range []string{"varchar", "nvarchar", "varbinary"} {
		if got := profileAggFor(typ, true); got != lenOnly {
			t.Errorf("%s(max): %+v, want %+v", typ, got, lenOnly)
		}
	}
	if got, want := profileAggFor("int", true), profileAggFor("int", false); got != want {
		t.Errorf("int: %+v, want %+v", got, want)
	}
	cols := profiledColumns([]*gosmo.Column{
		{Name: "v", DataType: "varchar", MaxLength: -1},
		{Name: "n", DataType: "nvarchar", MaxLength: -1},
		{Name: "b", DataType: "varbinary", MaxLength: -1},
		{Name: "s", DataType: "varchar", MaxLength: 20},
	}, nil)
	sql := profileStatement(cols, "[dbo].[t]", dataload.Fragments{})
	for _, bad := range []string{"DISTINCT [v]", "MIN([v])", "MAX([n])", "DISTINCT [b]", "MIN([b])"} {
		if strings.Contains(sql, bad) {
			t.Errorf("statement reads a MAX value (%s):\n%s", bad, sql)
		}
	}
	for _, want := range []string{"MIN(DATALENGTH([v]))", "MAX(DATALENGTH([b]))", "DISTINCT [s]"} {
		if !strings.Contains(sql, want) {
			t.Errorf("statement lacks %s:\n%s", want, sql)
		}
	}
	for i, pc := range cols {
		if pc.agg.distinct != (i == 3) {
			t.Errorf("%s: distinct = %v", pc.col.Name, pc.agg.distinct)
		}
	}
}

// ORDER BY takes a bare name as an output alias first, so a column named count
// would be the count again (Msg 169): ties are ordered by position.
func TestTopValuesStatementColumnNamedCount(t *testing.T) {
	got := topValuesStatement(&gosmo.Column{Name: "count"}, 3, "[dbo].[t]", dataload.Fragments{})
	want := "SELECT TOP (3) [count] AS [value], COUNT_BIG(*) AS [count]\nFROM [dbo].[t]" +
		"\nGROUP BY [count]\nORDER BY COUNT_BIG(*) DESC, 1"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
