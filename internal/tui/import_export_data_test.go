package tui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	mssql "github.com/microsoft/go-mssqldb"
	"github.com/radix29/gokit/export"
	"github.com/radix29/gossms/internal/cli/clitest"
	"github.com/radix29/gossms/internal/dataload"
	"github.com/radix29/tuikit/propsheet"
)

func TestDataMenuItems(t *testing.T) {
	a := newTestApp()
	sql, _ := newGConn(t)
	fabric, _ := newGConnFabric(t, true)
	table := &explorerNode{data: nodeData{Type: NodeTable, DBName: "app", Schema: "Sales", Name: "T", conn: sql}}
	load := findMenuItem(a.contextMenuItemsForNode(table), "Import Data...")
	if load == nil || load.Enabled != nil && !load.Enabled() {
		t.Fatal("a table does not offer Import Data")
	}
	table.data.IsSystem = true
	if load = findMenuItem(a.contextMenuItemsForNode(table), "Import Data..."); load.Enabled() || load.Note == "" {
		t.Error("Import Data offered on a system table")
	}
	table.data.IsSystem, table.data.conn = false, fabric
	items := a.contextMenuItemsForNode(table)
	if findMenuItem(items, "Import Data...") != nil || findMenuItem(items, "Export Data") == nil {
		t.Error("a Fabric Warehouse table must offer Export Data alone")
	}
	view := &explorerNode{data: nodeData{Type: NodeView, DBName: "app", Schema: "Sales", Name: "V", conn: sql}}
	items = a.contextMenuItemsForNode(view)
	if findMenuItem(items, "Import Data...") != nil || findMenuItem(items, "Export Data") == nil {
		t.Error("a view must offer Export Data alone")
	}
}

// openImportData is Import Data open on file text over a LoadTable, its pages built.
func openImportData(t *testing.T, name, text string) (*ImportDataDialog, *clitest.LoadTable) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	sc, g := newGConn(t)
	lt := &clitest.LoadTable{Columns: clitest.LoadColumns()}
	lt.Serve(g.Fake)
	d := newTestApp().importDataDialog()
	f, _ := dataload.FormatOf(path)
	d.show(sc, nodeData{Type: NodeTable, DBName: "app", Schema: "Sales", Name: "T", conn: sc}, path, f)
	drainUntil(t, d.app, func() bool { return d.prefetch != nil }, "the pages")
	return d, lt
}

func selectImportRow(f *propsheet.Form, row int) {
	g := f.Grids()[0]
	g.SetSelectedRow(row)
	if g.OnSelectRow != nil {
		g.OnSelectRow(row)
	}
}

func runImport(t *testing.T, d *ImportDataDialog, press func()) {
	t.Helper()
	press()
	drainUntil(t, d.app, func() bool { return !d.Applying() }, "the load")
}

// File columns find the table's by name; the server's own are named as such,
// and a load needs one column and no two into one.
func TestImportDataMatchesColumns(t *testing.T) {
	d, lt := openImportData(t, "t.tsv", "name\ttwice\tother\nx\t1\t2\n")
	page := d.forms[importColumnsPage]
	if d.items[0].into == nil || d.items[0].into.Name != "Name" || d.items[1].into != nil || d.items[1].why != "computed" || d.items[2].into != nil {
		t.Fatalf("matched %+v, %+v, %+v", d.items[0], d.items[1], d.items[2])
	}
	if items := selectRow(t, page, "Loads into").Items(); !slices.Equal(items, []string{notLoaded, "id", "Name", "v"}) {
		t.Errorf("offered %q", items)
	}
	selectImportRow(page, 2)
	editSelect(t, page, "Loads into", "Name")
	d.OnOK()
	if !strings.Contains(d.Message(), "both load into [Name]") || d.CurrentPage() != importColumnsPage {
		t.Errorf("two into one: %q on page %d", d.Message(), d.CurrentPage())
	}
	for _, row := range []int{0, 2} {
		selectImportRow(page, row)
		selectRow(t, page, "Loads into").Edit(0)
	}
	d.OnOK()
	if !strings.Contains(d.Message(), "no column is loaded") || len(lt.Writes) != 0 {
		t.Errorf("nothing loaded: %q, writes %q", d.Message(), lt.Writes)
	}
}

// OK loads once: a failure keeps the sheet open to try again, a success closes
// it; a TRUNCATE asks first.
func TestImportDataRuns(t *testing.T) {
	d, lt := openImportData(t, "t.csv", "id,Name\n1,a\n2,\n")
	general := d.forms[importGeneralPage]
	lt.LoadErr = mssql.Error{Number: 547, Message: "conflicted with the CHECK constraint"}
	runImport(t, d, d.OnOK)
	if !d.Visible() || !strings.HasPrefix(d.Message(), "Nothing was loaded: ") || strings.Contains(d.Message(), "truncated") {
		t.Fatalf("after a failure: visible %v, %q", d.Visible(), d.Message())
	}

	editCheck(t, general, "Truncate the table first", true)
	lt.Writes = nil
	d.OnOK()
	if d.Applying() || !d.app.confirmDialog().Visible() {
		t.Fatal("a TRUNCATE ran unasked")
	}
	d.app.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0)) // opens on No
	if d.Applying() || len(lt.Writes) != 0 {
		t.Fatal("No ran it")
	}
	yes := func() {
		d.OnOK()
		d.app.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyLeft, "", 0))
		d.app.confirmDialog().HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	}
	runImport(t, d, yes)
	if !strings.Contains(d.Message(), "truncated and is empty") {
		t.Errorf("a refused load after the TRUNCATE: %q", d.Message())
	}

	lt.LoadErr, lt.Writes = nil, nil
	runImport(t, d, yes)
	if d.Visible() || len(lt.Writes) != 4 || lt.Writes[0] != "TRUNCATE" || !strings.Contains(d.app.statusText, "loaded into [Sales].[T]") {
		t.Errorf("visible %v, writes %q, status %q", d.Visible(), lt.Writes, d.app.statusText)
	}
	if !strings.Contains(lt.Options, `"CheckConstraints":true`) || !strings.Contains(lt.Options, `"FireTriggers":false`) {
		t.Errorf("options %s", lt.Options)
	}
}

func TestImportDataLoadsOnce(t *testing.T) {
	d, lt := openImportData(t, "t.csv", "id\n1\n")
	runImport(t, d, d.OnApply)
	n := len(lt.Writes)
	d.OnApply()
	if !d.Visible() || n == 0 || len(lt.Writes) != n || !strings.Contains(d.Message(), "already loaded") {
		t.Errorf("a second Apply: writes %q, %q", lt.Writes, d.Message())
	}
	if d.OnOK(); d.Visible() {
		t.Error("OK after Apply left the sheet open")
	}
}

// Changed options read the file again and rebuild Columns; a file that does not
// read leaves General to choose others, and nothing loads until it does.
func TestImportDataFileOptions(t *testing.T) {
	d, lt := openImportData(t, "t.csv", "1;Jos\xe9\n2;x\n")
	general := d.forms[importGeneralPage]
	d.OnOK()
	if !strings.Contains(d.Message(), "another encoding") {
		t.Fatalf("a Latin 1 file read as UTF-8: %q", d.Message())
	}
	editSelect(t, general, "Delimiter", "Semicolon  ;")
	editCheck(t, general, "First row names the columns", false)
	editSelect(t, general, "Encoding", "windows-1252 (Western European)")
	d.OnOK()
	if !strings.Contains(d.Message(), "still being read") {
		t.Errorf("while the file is read: %q", d.Message())
	}
	drainUntil(t, d.app, func() bool { return !d.reading }, "the file")
	if d.items[0].into.Name != "id" || d.items[1].into.Name != "Name" || d.sample.Rows[0][1] != "José" {
		t.Errorf("by position: %+v, %+v, rows %q", d.items[0], d.items[1], d.sample.Rows)
	}
	runImport(t, d, d.OnOK)
	if len(lt.Writes) != 3 || !strings.Contains(lt.Writes[1], "José") {
		t.Errorf("writes %q, %q", lt.Writes, d.Message())
	}
}

// Export's sheet composes its SELECT from the columns ticked, and refuses a
// condition that would end it.
func TestExportDataDialog(t *testing.T) {
	sc, g := newGConn(t)
	(&clitest.LoadTable{Columns: clitest.LoadColumns()}).Serve(g.Fake)
	a := newTestApp()
	a.showExportData(sc, nodeData{Type: NodeTable, DBName: "app", Schema: "Sales", Name: "T", conn: sc})
	d := a.exportDataDialog()
	drainUntil(t, a, func() bool { return d.prefetch != nil }, "the pages")
	want := func(sql string) {
		t.Helper()
		if !d.ready() || d.text != sql {
			t.Errorf("%q\n%s\nwant\n%s", d.Message(), d.text, sql)
		}
	}
	want("SELECT *\nFROM [Sales].[T]")
	general, grid := d.forms[exportGeneralPage], toggleGrid(t, d.forms[exportColumnsPage])
	grid.Toggle(2, 0)
	grid.Toggle(3, 0)
	editText(t, general, "WHERE", "id > 1 -- recent")
	editText(t, general, "ORDER BY", "id DESC")
	editSelect(t, general, "Format", "JSON Lines")
	want("SELECT [id], [Name]\nFROM [Sales].[T]\nWHERE (id > 1 -- recent\n)\nORDER BY id DESC\n")
	if !d.format.jsonl {
		t.Errorf("format %+v", d.format)
	}
	for bad, part := range map[string]string{"x = 'a": "string literal is not closed", "1=1); DELETE FROM t --": "';'"} {
		editText(t, general, "WHERE", bad)
		if d.ready() || !strings.Contains(d.Message(), part) {
			t.Errorf("%s: %q", bad, d.Message())
		}
	}
	editText(t, general, "WHERE", "id > 2")
	grid.Toggle(0, 0)
	grid.Toggle(1, 0)
	if d.ready() || d.CurrentPage() != exportColumnsPage {
		t.Error("no column ticked was accepted")
	}
}

// Each format, whatever the file is called; a failed export leaves what was
// there, and .jsonl is what Import Data reads back.
func TestExportFile(t *testing.T) {
	for f, want := range map[exportDataFormat]string{
		{format: export.FormatCSV}:  "id,s\n-1,'=x\n2,\n",
		{format: export.FormatTSV}:  "id\ts\n-1\t'=x\n2\t\n",
		{format: export.FormatJSON}: "[\n{\"id\":-1,\"s\":\"=x\"},\n{\"id\":2,\"s\":null}\n]\n",
		{jsonl: true}:               "",
	} {
		path := filepath.Join(t.TempDir(), "out.data")
		if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, failed := range []bool{true, false} {
			s, err := newExportFile(path, "app", f, true)
			if err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(s.BeginTypedSet([]string{"id", "s"}, []string{"int", "nvarchar(9)"}, []bool{false, true}),
				s.Row([]string{"-1", "=x"}, []bool{false, false}), s.Row([]string{"2", "NULL"}, []bool{false, true}),
				s.EndSet(2), s.finish(failed)); err != nil {
				t.Fatal(err)
			}
			if b, _ := os.ReadFile(path); failed && string(b) != "old" {
				t.Errorf("%+v: a failed export wrote %q", f, b)
			}
		}
		if f.jsonl {
			s, err := dataload.ReadSample(path, dataload.JSONL, dataload.Options{}, 10)
			if err != nil || len(s.Rows) != 2 || s.Rows[0][1] != "=x" || !s.Nulls[1][1] {
				t.Errorf("read back %+v, %v", s, err)
			}
		} else if b, _ := os.ReadFile(path); string(b) != want {
			t.Errorf("%+v:\n%s\nwant\n%s", f, b, want)
		}
	}
	// A set that never opened is still ended (query.RowSink).
	if err := (&tableSink{}).EndSet(0); err != nil {
		t.Error(err)
	}
}
