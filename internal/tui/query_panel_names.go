package tui

import (
	"context"
	"time"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// ---------------------------------------------------------------------------
// Unknown table names, underlined (Tools > Options, off by default)
//
// The script's table names are found off the UI goroutine once typing pauses;
// whether each is known is asked on every Draw, against the IntelliSense
// inventories already loaded. Nothing here starts a load, and without a loaded
// inventory nothing is marked. A mark can still be wrong: the inventory is as
// old as its last load (Ctrl+R), a name may be created by dynamic SQL, and the
// login may not see the object.
// ---------------------------------------------------------------------------

// nameScanDelay is how long the text must rest before its names are read.
const nameScanDelay = 400 * time.Millisecond

// nameMarks is one panel's table names as last read. UI goroutine only.
type nameMarks struct {
	run latest

	// asked says a read of doc at version was started; the names stay the
	// previous read's until it lands.
	asked   bool
	doc     *editor.Document
	version uint64

	byRow map[int][]nameMark
}

// nameMark is one table name on a line, with the text it was read from: a mark
// whose line has since changed under it is not drawn.
type nameMark struct {
	sqlparse.TableName
	start int // rune index on the line
	text  string
}

func (p *QueryPanel) marksUnknownTables() bool {
	return p.app.cfg.MarkUnknownTables && !p.app.cfg.IntelliSenseDisabled && p.lang == format.LangSQL
}

// scanTableNames reads the script's table names again if its text changed
// since the last read. Called from Draw, which every edit reaches.
func (p *QueryPanel) scanTableNames() {
	m := &p.nameMarks
	if !p.marksUnknownTables() || p.conn == nil {
		if m.asked {
			m.run.Abandon()
			m.asked, m.byRow = false, nil
		}
		return
	}
	doc := p.editor.Document()
	if m.asked && m.doc == doc && m.version == doc.Version() {
		return
	}
	m.asked, m.doc, m.version = true, doc, doc.Version()
	ctx, seq := m.run.Begin(context.Background())
	p.app.safego("reading the script's table names", func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(nameScanDelay):
		}
		// The text is copied only now, on the UI goroutine: not per keystroke.
		p.app.postAndWake(func() {
			if !m.run.Current(seq) {
				return
			}
			buf := sqlparse.FlattenLinesInto(nil, doc.Lines())
			p.app.safego("reading the script's table names", func() {
				byRow := tableNameMarks(buf)
				p.app.postAndWake(func() {
					if m.run.Done(seq) {
						m.byRow = byRow
					}
				})
			})
		})
	})
}

// tableNameMarks is buf's table names by line. One spread over lines is left
// out.
func tableNameMarks(buf []rune) map[int][]nameMark {
	byRow := map[int][]nameMark{}
	names := sqlparse.TableNames(buf)
	row, rowStart, at := 0, 0, 0
	for _, n := range names {
		if n.Start < at { // the names come in tree order, not text order
			row, rowStart, at = 0, 0, 0
		}
		for ; at < n.Start; at++ {
			if buf[at] == '\n' {
				row, rowStart = row+1, at+1
			}
		}
		text := string(buf[n.Start:n.End])
		byRow[row] = append(byRow[row], nameMark{TableName: n, start: n.Start - rowStart, text: text})
	}
	return byRow
}

// unknownTableSpans is the query editor's editor.Underliner: the names on line
// row that are in no loaded inventory. The name the caret touches is left
// alone, as it is probably still being typed.
func (p *QueryPanel) unknownTableSpans(doc *editor.Document, row int) []editor.LineSpan {
	m := &p.nameMarks
	if m.doc != doc || len(m.byRow[row]) == 0 || !p.marksUnknownTables() {
		return nil
	}
	line := doc.Line(row)
	curRow, curCol := p.editor.CursorPos()
	var spans []editor.LineSpan
	for _, n := range m.byRow[row] {
		size := n.End - n.Start
		end := n.start + size
		if end > len(line) || string(line[n.start:end]) != n.text ||
			p.editorHasFocus() && row == curRow && curCol >= n.start && curCol <= end ||
			!p.tableUnknown(n.TableName) {
			continue
		}
		spans = append(spans, editor.LineSpan{Start: n.start, Len: size})
	}
	return spans
}

// tableUnknown reports whether n is certainly missing from the loaded
// inventory of the database it means; false whenever that is not known.
func (p *QueryPanel) tableUnknown(n sqlparse.TableName) bool {
	if p.conn == nil || !p.app.isConnected(p.conn) {
		return false
	}
	inv := p.currentInventory()
	switch {
	case n.Database != "":
		inv = p.loadedInventory(n.Database)
	case n.Use != "" && !gosmo.SameName(serverCollation(p.conn), n.Use, p.database):
		return false
	}
	if inv == nil || inv.tableNames == nil || inv.reloading || inv.olderThan(p.openedAt) {
		return false
	}
	if n.Schema == "" {
		// Any schema's: which one is meant depends on the user's default schema
		// and, in a module, on the module's own.
		return !inv.tableNames.Has(n.Name)
	}
	// The old system tables answer to dbo too (dbo.sysobjects).
	return !inv.tableNames.Has(qualifiedKey(n.Schema, n.Name)) &&
		!(inv.sameName(n.Schema, "dbo") && inv.tableNames.Has(qualifiedKey("sys", n.Name)))
}

// loadedInventory is databaseInventory without its loads: nil unless the named
// database's inventory is ready to read.
func (p *QueryPanel) loadedInventory(name string) *completionInventory {
	if gosmo.SameName(serverCollation(p.conn), name, p.database) {
		return p.currentInventory()
	}
	dir := p.app.completion.directories[sysCompletionInventoryKey(p.conn.Opts)]
	if dir == nil || dir.loading {
		return nil
	}
	entry, ok := dir.byName.Get(name)
	if !ok {
		return nil
	}
	inv := p.app.completion.inventories[completionInventoryKey(p.conn.Opts, entry.name)]
	if inv == nil || inv.loading || inv.err != nil {
		return nil
	}
	return inv
}
