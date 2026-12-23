package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/tuikittest"
)

func newNamesTestPanel(t *testing.T) *QueryPanel {
	t.Helper()
	qp := newTestQueryPanelWithInventory(t, "testdb", nil)
	qp.app.cfg.MarkUnknownTables = true
	qp.currentInventory().setTableNames([]gosmo.CatalogName{
		{Schema: "dbo", Name: "Orders"}, {Schema: "sales", Name: "Region"}, {Schema: "sys", Name: "sysobjects"},
	})
	return qp
}

// unknownIn returns the names underlined in the panel's text.
func unknownIn(qp *QueryPanel) []string {
	var out []string
	doc := qp.editor.Document()
	for row, line := range doc.Lines() {
		for _, s := range qp.unknownTableSpans(doc, row) {
			out = append(out, string(line[s.Start:s.Start+s.Len]))
		}
	}
	return out
}

func readNames(qp *QueryPanel, sql string) {
	qp.editor.SetText(sql)
	qp.nameMarks.doc = qp.editor.Document()
	qp.nameMarks.byRow = tableNameMarks(sqlparse.FlattenLinesInto(nil, qp.editor.Document().Lines()))
}

func TestUnknownTablesAreMarked(t *testing.T) {
	qp := newNamesTestPanel(t)
	const sql = "SELECT 1\nFROM Orders, dbo.ORDERS, Region, dbo.Region, sales.Region, [Ordrs] o, dbo.sysobjects, testdb.dbo.X,\n" +
		"  testdb..Orders, testdb..Y, other.dbo.Z, sales.sysobjects"
	want := []string{"dbo.Region", "[Ordrs]", "testdb.dbo.X", "testdb..Y", "sales.sysobjects"}
	check := func(when string, want []string) {
		t.Helper()
		if got := unknownIn(qp); !slices.Equal(got, want) {
			t.Errorf("%s: marked %q, want %q", when, got, want)
		}
	}
	readNames(qp, sql)
	check("loaded", want)

	inv := qp.currentInventory()
	inv.loading = true
	check("while the inventory reloads", nil)
	inv.loading = false
	names := inv.tableNames
	inv.tableNames = nil
	check("without the names", nil)
	inv.tableNames = names

	qp.app.cfg.IntelliSenseDisabled = true
	check("IntelliSense off", nil)
	qp.app.cfg.IntelliSenseDisabled = false
	qp.app.cfg.MarkUnknownTables = false
	check("option off", nil)
	qp.app.cfg.MarkUnknownTables = true
	qp.setLanguage(format.LangXML)
	check("not SQL", nil)
	qp.setLanguage(format.LangSQL)
	qp.conn = nil
	check("not connected", nil)
}

// Another database's names are checked only once its inventory is loaded.
func TestUnknownTablesInAnotherDatabase(t *testing.T) {
	qp := newNamesTestPanel(t)
	sysKey := sysCompletionInventoryKey(qp.conn.Opts)
	qp.app.completion.directories[sysKey].byName.Set("Other", directoryEntry{name: "Other", state: gosmo.DatabaseOnline})
	readNames(qp, "SELECT 1 FROM other.dbo.A, other.dbo.B")
	if got := unknownIn(qp); got != nil {
		t.Errorf("marked %q with the other inventory not loaded", got)
	}
	if n := len(qp.app.completion.inventories); n != 1 {
		t.Errorf("%d inventories after marking: it started a load", n)
	}
	other := newCompletionInventory(&gosmo.Catalog{})
	other.setTableNames([]gosmo.CatalogName{{Schema: "dbo", Name: "A"}})
	qp.app.completion.inventories[completionInventoryKey(qp.conn.Opts, "Other")] = other
	if got := unknownIn(qp); !slices.Equal(got, []string{"other.dbo.B"}) {
		t.Errorf("marked %q, want other.dbo.B", got)
	}
}

func TestUnknownTablesFollowUse(t *testing.T) {
	qp := newNamesTestPanel(t)
	readNames(qp, "SELECT 1 FROM a\nUSE TestDb\nSELECT 1 FROM b\nUSE other\nSELECT 1 FROM c")
	if got := unknownIn(qp); !slices.Equal(got, []string{"b"}) {
		t.Errorf("marked %q, want b", got)
	}
}

// The name at the caret is left alone, and so is a mark whose text changed.
func TestUnknownTableMarkAtCaretAndAfterEdit(t *testing.T) {
	qp := newNamesTestPanel(t)
	readNames(qp, "SELECT 1 FROM Ordrs, Bad")
	qp.active = true
	qp.editor.Focus(true)
	qp.editor.SelectRange(0, 19, 0, 19)
	if got := unknownIn(qp); !slices.Equal(got, []string{"Bad"}) {
		t.Errorf("caret after Ordrs: marked %q, want Bad", got)
	}
	qp.editor.SelectRange(0, 0, 0, 0)
	if got := unknownIn(qp); !slices.Equal(got, []string{"Ordrs", "Bad"}) {
		t.Errorf("caret elsewhere: marked %q", got)
	}
	marks := qp.nameMarks.byRow
	qp.editor.SetText("SELECT 11 FROM Ordrs, Bad")
	qp.nameMarks.doc, qp.nameMarks.byRow = qp.editor.Document(), marks
	if got := unknownIn(qp); got != nil {
		t.Errorf("shifted text: marked %q before it was read again", got)
	}
}

// The whole path: a drawn panel reads its names after the pause and underlines
// them, and turning the option off clears them.
func TestUnknownTableIsUnderlinedOnScreen(t *testing.T) {
	qp := newNamesTestPanel(t)
	qp.editor.SetText("SELECT 1 FROM Ordrs")
	s := tuikittest.NewScreen(60, 10)
	qp.SetBounds(0, 0, 60, 10)
	underlined := func() string {
		s.Clear()
		qp.Draw(s)
		var b strings.Builder
		for y := range 10 {
			for x := range 60 {
				if s.StyleAt(x, y).HasUnderline() {
					str, _, _ := s.Get(x, y)
					b.WriteString(str)
				}
			}
		}
		return b.String()
	}
	deadline := time.Now().Add(10 * time.Second)
	got := underlined()
	for got == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		qp.app.drainPending()
		got = underlined()
	}
	if got != "Ordrs" {
		t.Fatalf("underlined %q, want Ordrs", got)
	}
	qp.app.cfg.MarkUnknownTables = false
	if got := underlined(); got != "" || qp.nameMarks.byRow != nil {
		t.Errorf("option off: %q underlined, marks %v", got, qp.nameMarks.byRow)
	}
}
