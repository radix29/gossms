package tui

import (
	"fmt"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls"
)

// query_panel_copy_as.go is Copy As (the results grid's cell menu): the
// selected rows on the clipboard as INSERT statements, an IN (...) list or a
// Markdown table. The literals are gosmo's (ValueLiteral), as Script Data's.

// copiedCells is the part of a result set a Copy As takes: rows and columns by
// their index in the set.
type copiedCells struct {
	set        query.ResultSet
	rows, cols []int
}

// copyAsMenuItem is the Copy As cascade.
func (p *QueryPanel) copyAsMenuItem() controls.MenuItem {
	return controls.MenuItem{Label: "Copy As", Sub: []controls.MenuItem{
		{Label: "INSERT Statements", Action: func() { p.copyAs(true, copyAsInsert(p.runText)) }},
		{Label: "IN (...) List", Action: func() { p.copyAs(false, copyAsInList) }},
		{Label: "Markdown Table", Action: func() { p.copyAs(true, copyAsMarkdown) }},
	}}
}

// gridCellMenuItems is the results grid's cell menu below its Sort items.
func (p *QueryPanel) gridCellMenuItems() []controls.MenuItem {
	items := p.gridExportMenuItems()
	if len(items) == 0 {
		return nil
	}
	return append([]controls.MenuItem{p.copyAsMenuItem()}, items...)
}

// copyAs copies the selection as render writes it. status says what was
// copied; an error is why nothing was.
func (p *QueryPanel) copyAs(byRow bool, render func(copiedCells) (text, status string, err error)) {
	c, ok := p.selectedCells(byRow)
	if !ok {
		p.app.setStatus("No rows selected")
		return
	}
	text, status, err := render(c)
	if err != nil {
		p.app.setStatus("Nothing copied: " + err.Error())
		return
	}
	p.app.writeClipboard(text)
	p.app.setStatus(status)
}

// selectedCells is the grid's selection in the order shown. byRow takes whole
// rows, or a block's columns when it spans several: one cell or a run of one
// column stands for its rows. Otherwise the one column the cursor is in.
func (p *QueryPanel) selectedCells(byRow bool) (copiedCells, bool) {
	set, ok := p.activeResultSet()
	rows := p.results.SelectedRows()
	if !ok || len(rows) == 0 {
		return copiedCells{}, false
	}
	c := copiedCells{set: set, rows: slicex.Map(rows, p.results.SourceRow)}
	_, c0, _, c1 := p.results.SelectionBounds()
	switch {
	case !byRow:
		_, col := p.results.SelectedCell()
		c0, c1 = col, col
	case c0 == c1:
		c0, c1 = 0, len(set.Columns)-1
	}
	for col := max(c0, 0); col <= min(c1, len(set.Columns)-1); col++ {
		c.cols = append(c.cols, col)
	}
	return c, len(c.cols) > 0
}

// insertTargetUnknown stands for the table of a result that is not one table's.
const insertTargetUnknown = "[table_name]"

// insertTarget is the table the script text reads, when it names exactly one;
// ok is false otherwise.
func insertTarget(text string) (name string, ok bool) {
	for _, t := range sqlparse.TableNames([]rune(text)) {
		n := gosmo.QuoteName(t.Name)
		switch {
		case t.Schema != "":
			n = gosmo.QualifiedName(t.Schema, t.Name)
		case t.Database != "":
			n = "." + n // db..t
		}
		if t.Database != "" {
			n = gosmo.QuoteName(t.Database) + "." + n
		}
		if name != "" && !strings.EqualFold(name, n) {
			return insertTargetUnknown, false
		}
		name = n
	}
	if name == "" {
		return insertTargetUnknown, false
	}
	return name, true
}

// insertBatch is how many rows one INSERT holds, the most VALUES takes
// (Msg 10738).
const insertBatch = 1000

// copyAsInsert writes INSERTs into the table script read.
func copyAsInsert(script string) func(copiedCells) (string, string, error) {
	return func(c copiedCells) (string, string, error) {
		table, found := insertTarget(script)
		text, err := insertStatements(c, table)
		if err != nil {
			return "", "", err
		}
		status := fmt.Sprintf("Copied %d row(s) as INSERT", len(c.rows))
		if !found {
			status += "; replace " + table + " with the table's name"
		}
		return text, status + c.variantNote(), nil
	}
}

func insertStatements(c copiedCells, table string) (string, error) {
	names := slicex.Map(c.cols, func(col int) string {
		if c.set.Columns[col] == "" {
			return fmt.Sprintf("[Column%d]", col+1)
		}
		return gosmo.QuoteName(c.set.Columns[col])
	})
	head := "INSERT INTO " + table + " (" + strings.Join(names, ", ") + ") VALUES\n"
	var b strings.Builder
	for i, row := range c.rows {
		if i%insertBatch == 0 {
			b.WriteString(head)
		}
		for j, col := range c.cols {
			lit, err := c.literal(row, col)
			if err != nil {
				return "", err
			}
			if j == 0 {
				b.WriteString("  (")
			} else {
				b.WriteString(", ")
			}
			b.WriteString(lit)
		}
		if i == len(c.rows)-1 || i%insertBatch == insertBatch-1 {
			b.WriteString(");\n")
		} else {
			b.WriteString("),\n")
		}
	}
	return b.String(), nil
}

// copyAsInList writes the first column's distinct values, in order, NULLs left
// out: IN never matches one.
func copyAsInList(c copiedCells) (text, status string, err error) {
	col, typ := c.cols[0], c.typeName(c.cols[0])
	switch typ {
	case "xml", "text", "ntext", "image", "geometry", "geography":
		return "", "", fmt.Errorf("IN cannot compare %s values", typ)
	}
	nulls := 0
	seen := map[string]bool{}
	var list []string
	for _, row := range c.rows {
		if c.set.IsNull(row, col) {
			nulls++
			continue
		}
		v, err := c.literal(row, col)
		if err != nil {
			return "", "", err
		}
		if typ == "real" {
			// Bare, it is a float, which 0.1 in a real column does not equal.
			v = "CAST(" + v + " AS real)"
		}
		if !seen[v] {
			seen[v] = true
			list = append(list, v)
		}
	}
	if len(list) == 0 {
		return "", "", fmt.Errorf("every value is NULL, which IN never matches")
	}
	status = fmt.Sprintf("Copied %d distinct value(s) of %s", len(list), c.set.Columns[col])
	if nulls > 0 {
		status += fmt.Sprintf("; %d NULL(s) left out, which IN never matches", nulls)
	}
	return "IN (" + strings.Join(list, ", ") + ")", status + c.variantNote(), nil
}

// literal is a cell as T-SQL writes its value.
func (c copiedCells) literal(row, col int) (string, error) {
	if c.set.IsNull(row, col) {
		return "NULL", nil
	}
	typ := ""
	if col < len(c.set.ColumnTypes) {
		typ = c.set.ColumnTypes[col]
	}
	return gosmo.ValueLiteral(typ, c.set.Rows[row][col])
}

// typeName is a column's type without its length, "" when unknown.
func (c copiedCells) typeName(col int) string {
	if col >= len(c.set.ColumnTypes) {
		return ""
	}
	name, _, _ := strings.Cut(c.set.ColumnTypes[col], "(")
	return name
}

// variantNote warns of a sql_variant, whose values' own types the driver does
// not report.
func (c copiedCells) variantNote() string {
	for _, col := range c.cols {
		if c.typeName(col) == "sql_variant" {
			return "; sql_variant values are written as text"
		}
	}
	return ""
}

// markdownEscaper keeps a cell in its cell: a | and a line break would end it,
// and < would start HTML.
var markdownEscaper = strings.NewReplacer(`\`, `\\`, "|", `\|`, "&", "&amp;", "<", "&lt;", ">", "&gt;",
	"\r\n", "<br>", "\n", "<br>", "\r", "<br>")

func copyAsMarkdown(c copiedCells) (text, status string, err error) {
	var b strings.Builder
	line := func(cell func(col int) string) {
		b.WriteString("| " + strings.Join(slicex.Map(c.cols, cell), " | ") + " |\n")
	}
	aligns := resultColumnAligns(c.set)
	line(func(col int) string { return markdownEscaper.Replace(c.set.Columns[col]) })
	line(func(col int) string {
		if col < len(aligns) && aligns[col] == controls.AlignRight {
			return "---:"
		}
		return "---"
	})
	for _, row := range c.rows {
		line(func(col int) string { return markdownEscaper.Replace(c.set.Rows[row][col]) })
	}
	return b.String(), fmt.Sprintf("Copied %d row(s) as a Markdown table", len(c.rows)), nil
}
