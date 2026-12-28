package clitest

import (
	"fmt"
	"strings"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
)

// LoadTable is a fake server's one table, app.[Sales].[T], taking a load: its
// writes recorded in the order sent.
type LoadTable struct {
	Columns []*gosmo.Column
	// Writes are "TRUNCATE", "OPEN <columns>" for each load, and one
	// "ROW <values>" per row sent, in order.
	Writes  []string
	Options string // the last load's INSERTBULK configuration
	LoadErr error  // fails every row
}

// Serve answers f's reads of the table and takes its writes. Every collation is
// in code page 1252.
func (lt *LoadTable) Serve(f *gosmotest.Fake) {
	on := func(rows func() [][]any, parts ...string) {
		f.OnFunc(func(q gosmotest.Query) bool {
			for _, p := range parts {
				if !strings.Contains(q.Text, p) {
					return false
				}
			}
			return !q.Exec
		}, func(q gosmotest.Query) gosmotest.Result { return gosmotest.Rows(rows()...)(q) })
	}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	on(func() [][]any { return [][]any{DatabaseRow("app", 5, at)} }, "FROM sys.databases", "WHERE name = @p1")
	on(func() [][]any {
		return [][]any{TableRow(&gosmo.Table{ObjectID: 11, Schema: "Sales", Name: "T"}, at)}
	}, "FROM   sys.tables t", "AND  t.name")
	on(func() [][]any {
		var rows [][]any
		for _, c := range lt.Columns {
			rows = append(rows, ColumnRow(c))
		}
		return rows
	}, "FROM   sys.all_columns c", "WHERE  c.object_id = @p1")
	on(func() [][]any { return [][]any{{1252}} }, "COLLATIONPROPERTY(@p1, 'CodePage')")
	// BulkInsert's own read of the columns opens a load.
	opened := false
	on(func() [][]any {
		opened = true
		var rows [][]any
		for _, c := range lt.Columns {
			length := c.MaxLength
			if c.DataType == "nvarchar" {
				length /= 2
			}
			rows = append(rows, []any{c.Name, string(c.DataType), length, c.Precision, c.Scale, 1252, 1252})
		}
		return rows
	}, "FROM sys.columns c", "WHERE c.object_id = OBJECT_ID(@p1)")
	f.OnFunc(func(q gosmotest.Query) bool { return q.Exec && strings.HasPrefix(q.Text, "TRUNCATE TABLE ") },
		func(gosmotest.Query) gosmotest.Result {
			lt.Writes = append(lt.Writes, "TRUNCATE")
			return gosmotest.Result{}
		})
	f.OnFunc(func(q gosmotest.Query) bool { return q.Exec && strings.HasPrefix(q.Text, "INSERTBULK ") },
		func(q gosmotest.Query) gosmotest.Result {
			if opened {
				lt.Options, opened = strings.TrimPrefix(q.Text, "INSERTBULK "), false
				lt.Writes = append(lt.Writes, "OPEN")
			}
			if lt.LoadErr != nil {
				return gosmotest.Result{Err: lt.LoadErr}
			}
			if len(q.Args) > 0 {
				lt.Writes = append(lt.Writes, fmt.Sprint("ROW ", q.Args))
			}
			return gosmotest.Result{}
		})
}

// LoadColumns are columns for a LoadTable: an identity, a string, a computed
// one and a column no file can load.
func LoadColumns() []*gosmo.Column {
	return []*gosmo.Column{
		{Name: "id", DataType: "int", IsIdentity: true, TypeSchema: "sys"},
		{Name: "Name", DataType: "nvarchar", MaxLength: 20, IsNullable: true, TypeSchema: "sys"},
		{Name: "twice", DataType: "int", IsComputed: true, ComputedText: "([id]*(2))", TypeSchema: "sys"},
		{Name: "v", DataType: "sql_variant", IsNullable: true, TypeSchema: "sys"},
	}
}
