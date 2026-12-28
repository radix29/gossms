//go:build livedb

// Live verification of Copy As: the INSERT copied from a table of every type
// fills an empty copy with the same rows, and each column's IN list finds
// every row its values came from, under a day-first DATEFORMAT.
//
//	go test -tags livedb ./internal/tui/ -run TestLiveCopyAs -v \
//	  -livedb 'sqlserver://sa:PASS@host?TrustServerCertificate=true'
//
// Creates and drops its own database; touches nothing else.
package tui

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/query"
)

func TestLiveCopyAs(t *testing.T) {
	_, ctx := livePropConn(t)
	raw, err := sql.Open("sqlserver", *liveDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	dbName := fmt.Sprintf("gossms_copy_as_%08x", rand.Uint32())
	run := func(ctx context.Context, script string) *query.Result {
		t.Helper()
		res := query.Execute(ctx, raw, script)
		for _, m := range res.Messages {
			if m.IsError {
				t.Errorf("%s\nin %.2000s", m.Text, script)
			}
		}
		return res
	}
	run(ctx, "CREATE DATABASE ["+dbName+"]")
	t.Cleanup(func() {
		run(context.Background(), "ALTER DATABASE ["+dbName+"] SET SINGLE_USER WITH ROLLBACK IMMEDIATE; DROP DATABASE ["+dbName+"]")
	})
	use := "USE [" + dbName + "];\nSET LANGUAGE British; SET DATEFORMAT ydm;\n"

	// Each type with two values that are easy to lose.
	columns := []struct{ typ, a, b string }{
		{"bit", "1", "0"}, {"tinyint", "255", "0"}, {"smallint", "-32768", "1"}, {"int", "-2147483648", "7"},
		{"bigint", "-9223372036854775808", "9007199254740993"},
		{"decimal(38,10)", "1234567890123456789012345678.0123456789", "-0.0000000001"},
		{"numeric(5,0)", "-99999", "3"}, {"money", "-922337203685477.5808", "12.5"}, {"smallmoney", "214748.3647", "1"},
		{"float", "0.1E0", "-1.7976931348623157E+308"}, {"real", "0.1", "3.4028235E+38"},
		{"date", "'2024-03-05'", "'0001-01-01'"}, {"time(7)", "'23:59:59.9999999'", "'01:02:03'"},
		{"datetime", "'2024-03-05T10:11:12.997'", "'1753-01-01T00:00:00'"}, {"smalldatetime", "'2024-03-05T10:11:00'", "'1900-02-01T00:00:00'"},
		{"datetime2(7)", "'2024-03-05T10:11:12.1234567'", "'9999-12-31T23:59:59.9999999'"}, {"datetime2(0)", "'2024-03-05T10:11:12'", "'2024-05-03T10:11:12'"},
		{"datetimeoffset(7)", "'2024-03-05T10:11:12.1234567-07:00'", "'2024-03-05T10:11:12+14:00'"},
		{"char(5)", "'a''b'", "''"}, {"varchar(20)", "N'é $(x)'", "'2024'"}, {"varchar(max)", "REPLICATE(CAST('x' AS varchar(max)), 9000)", "'a' + CHAR(13) + CHAR(10) + 'GO' + CHAR(10)"},
		{"nchar(4)", "N'Ω'", "N''"}, {"nvarchar(20)", "N'日本😀'", "N'a\\' + NCHAR(10) + N'b'"}, {"nvarchar(max)", "REPLICATE(CAST(N'é' AS nvarchar(max)), 9000) + NCHAR(10)", "N'NULL'"},
		{"text", "'t''x'", "N'é'"}, {"ntext", "N'Ω'", "N''"}, {"sysname", "N'[a]'", "N'b'"},
		{"binary(3)", "0x0102", "0xFFFFFF"}, {"varbinary(max)", "0x", "0x00FF"}, {"image", "0x01", "0x02"},
		{"uniqueidentifier", "'6F9619FF-8B86-D011-B42D-00C04FC964FF'", "'00000000-0000-0000-0000-000000000000'"},
		{"xml", "N'<a b=\"1\">é &lt; <c/></a>'", "N'<x/>'"},
		{"hierarchyid", "'/1/2.5/'", "'/'"}, {"geometry", "geometry::STGeomFromText('POINT(1 2)', 0)", "geometry::STGeomFromText('LINESTRING(0 0, 1 1)', 4326)"},
		{"geography", "geography::Point(47.6, -122.3, 4326)", "geography::Point(1, 2, 4326)"},
	}
	var defs, as, bs, nulls string
	for i, c := range columns {
		defs += fmt.Sprintf(", c%d %s NULL", i, c.typ)
		as, bs, nulls = as+", "+c.a, bs+", "+c.b, nulls+", NULL"
	}
	run(ctx, use+"CREATE TABLE dbo.src (id int"+defs+"); SELECT * INTO dbo.dst FROM dbo.src;\n"+
		"INSERT dbo.src VALUES (1"+as+"); INSERT dbo.src VALUES (2"+bs+"); INSERT dbo.src VALUES (3"+nulls+");")

	read := func(table string) query.ResultSet {
		t.Helper()
		res := run(ctx, use+"SELECT * FROM dbo."+table+" ORDER BY id")
		if len(res.Sets) != 1 || len(res.Sets[0].Rows) != 3 {
			t.Fatalf("%s: %d sets", table, len(res.Sets))
		}
		return res.Sets[0]
	}
	src := read("src")
	c := copiedCells{set: src, rows: []int{0, 1, 2}}
	for i := range src.Columns {
		c.cols = append(c.cols, i)
	}
	text, _, err := copyAsInsert("SELECT * FROM dbo.dst")(c)
	if err != nil {
		t.Fatal(err)
	}
	run(ctx, use+text)
	dst := read("dst")
	for row := range src.Rows {
		for col := range src.Columns {
			if src.Rows[row][col] != dst.Rows[row][col] || src.IsNull(row, col) != dst.IsNull(row, col) {
				t.Errorf("row %d, %s: %.80q became %.80q", row, src.ColumnTypes[col], src.Rows[row][col], dst.Rows[row][col])
			}
		}
	}

	refused := []string{"xml", "text", "ntext", "image", "geometry", "geography"}
	for i, column := range columns {
		list, _, err := copyAsInList(copiedCells{set: src, rows: c.rows, cols: []int{i + 1}})
		if want := slices.Contains(refused, column.typ); (err != nil) != want {
			t.Errorf("%s: IN list %v", column.typ, err)
		}
		if err != nil {
			continue
		}
		res := run(ctx, fmt.Sprintf("%sSELECT COUNT(*) FROM dbo.src WHERE %s %s", use, gosmo.QuoteName(src.Columns[i+1]), list))
		if len(res.Sets) != 1 || res.Sets[0].Rows[0][0] != "2" {
			t.Errorf("%s: %.200s did not find both rows", column.typ, list)
		}
	}
}
