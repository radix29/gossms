package tui

import (
	"slices"
	"strings"
	"testing"

	gosmo "github.com/radix29/gosmo"
)

// A BULK read's DATA_SOURCE lists the database's external data sources by
// name, on every dialect, and the one committed fills the literal.
func TestDataSourceLiteralCompletion(t *testing.T) {
	both := []string{"Blob", "it's"}
	for _, tt := range []struct {
		sql    string
		fabric bool
		want   []string
	}{
		{"SELECT * FROM OPENROWSET(BULK '/Files/*.parquet', DATA_SOURCE = '|')", true, both},
		{"SELECT * FROM OPENROWSET(BULK '/Files/*.parquet', DATA_SOURCE = '|')", false, both},
		{"SELECT * FROM OPENROWSET(BULK 'a.csv', FORMAT = 'CSV',\n  data_source = N'b|') AS r", false, []string{"Blob"}},
		{"SELECT * FROM OPENROWSET(BULK 'f', FORMATFILE_DATA_SOURCE = '|', SINGLE_CLOB)", false, both},
		{"SELECT * FROM OPENROWSET(BULK 'f', ERRORFILE_DATA_SOURCE = '|')", false, both},
		{"BULK INSERT dbo.Orders FROM 'o.csv' WITH (DATA_SOURCE = '|')", false, both},
		{"BULK INSERT dbo.Orders FROM N'o.csv' WITH (DATA_SOURCE = '|')", false, both},
		{"bulk\n  insert [dbo].[Orders]\nFROM 'o.csv'\nWITH (FIELDTERMINATOR = ',', DATA_SOURCE = '|')", false, both},
		{"XBULK INSERT dbo.Orders FROM 'o.csv' WITH (DATA_SOURCE = '|')", false, nil},
		{"BULK INSERT dbo.Orders FROM 'o.csv' WITH (FORMAT = 'CSV', ERRORFILE_DATA_SOURCE = 'I|')", true, []string{"it's"}},
		{"SELECT * FROM OPENROWSET(BULK 'f', DATA_SOURCE = 'B|lob')", false, []string{"Blob"}},
		{"SELECT * FROM OPENROWSET(BULK 'f', DATA_SOURCE = 'Blob|')", false, []string{"Blob"}},
		{"INSERT t FROM 'f' WITH (DATA_SOURCE = '|')", false, nil},
		{"SELECT * FROM OPENROWSET('SQLNCLI', 'x', DATA_SOURCE = '|')", false, nil},
		{"SELECT * FROM dbo.OPENROWSET(BULK 'f', DATA_SOURCE = '|')", false, nil},
		{"SELECT * FROM OPENROWSET(BULK 'f', FORMAT = '|')", false, nil},
		{"INSERT dbo.Orders WITH (DATA_SOURCE = '|')", false, nil},
		{"CREATE EXTERNAL TABLE t (a int) WITH (DATA_SOURCE = '|')", false, nil},
		{"SELECT * FROM OPENROWSET(BULK 'f', DATA_SOURCE = 'x\n|')", false, nil},
	} {
		qp := newLakehousePanel(t, tt.fabric, nil)
		qp.app.completion.inventories = map[string]*completionInventory{
			completionInventoryKey(qp.conn.Opts, qp.database): {catalog: &gosmo.Catalog{}, dataSources: []string{"Blob", "it's"}},
		}
		lines, row, col := linesAndCursor(t, tt.sql)
		items, from := qp.sqlCompletionCandidates(completionReq(lines, row, col))
		if got := labels(items); !slices.Equal(got, tt.want) {
			t.Errorf("%q (fabric=%v): %v, want %v", tt.sql, tt.fabric, got, tt.want)
			continue
		}
		if len(items) == 0 {
			continue
		}
		if want := strings.LastIndex(string(lines[row][:col]), "'") + 1; from != len([]rune(string(lines[row][:col])[:want])) {
			t.Errorf("%q: replaced from %d, want %d (after the quote)", tt.sql, from, want)
		}
		if last := items[len(items)-1]; tt.want[len(tt.want)-1] == "it's" && last.Text != "it''s" {
			t.Errorf("%q: it's inserts %q, want it''s", tt.sql, last.Text)
		}
		if rest := lines[row][col:]; items[0].ReplaceAfter != max(slices.Index(rest, '\''), 0) {
			t.Errorf("%q: ReplaceAfter %d, want up to the quote in %q", tt.sql, items[0].ReplaceAfter, string(rest))
		}
		// Enter on a Soft item is a newline, inside the string.
		if items[0].Soft {
			t.Errorf("%q: %s is Soft", tt.sql, items[0].Label)
		}
	}
}

func TestDataSourceLiteralCompletionWhileLoading(t *testing.T) {
	qp := newLakehousePanel(t, false, nil)
	qp.app.completion.inventories = map[string]*completionInventory{
		completionInventoryKey(qp.conn.Opts, qp.database): {loading: true},
	}
	lines, row, col := linesAndCursor(t, "SELECT * FROM OPENROWSET(BULK 'f', DATA_SOURCE = '|')")
	items, _ := qp.sqlCompletionCandidates(completionReq(lines, row, col))
	if len(items) != 1 || !items[0].Placeholder {
		t.Errorf("items %v, want the loading placeholder", labels(items))
	}
}
