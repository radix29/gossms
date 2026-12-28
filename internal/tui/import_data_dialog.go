package tui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/dataload"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/propsheet"
)

// import_data_dialog.go is Import Data (a table): the file is chosen first,
// then the sheet shows what it holds — General (the file and how it is written,
// how its rows go in), Columns (what each file column loads into), Preview (its
// first rows). internal/dataload reads and loads it, as the command line's data
// import. The sheet is a New dialog's (new_object_dialog.go) whose OK runs one
// load instead of a CREATE and its later pages.

// importPreviewRows is how many rows of the file are read to show.
const importPreviewRows = 100

// importPrefetch is the file's start and the table it goes into.
type importPrefetch struct {
	importSample
	target *dataload.Target
}

// importSample is the file's start as its options read it, or why it does not
// read: the wrong options are chosen again on General, so that is no failure of
// the sheet's.
type importSample struct {
	sample  *dataload.Sample
	readErr error
}

// importColumnItem is one file column on the Columns page.
type importColumnItem struct {
	file, first string        // its name, and its first value for the grid
	into        *gosmo.Column // the table column it loads into, nil for none
	why         string        // why it was not matched: "computed"; "" for no column of its name
}

// ImportDataDialog is the Import Data sheet.
type ImportDataDialog struct {
	newObjectDialog[importPrefetch]

	path   string
	format dataload.Format
	source nodeData // the table

	// options are General's File rows; importSample is what they read, shown on
	// General's Rows line and the pages after it.
	options dataload.Options
	importSample
	rows  *propsheet.StaticRow
	items []*importColumnItem
	// rereadRun is the file being read again under changed options, reading set
	// until it lands.
	rereadRun latest
	reading   bool

	// spec is what OK and Script Changes run, and confirm what OK asks first,
	// "" for nothing: set by preflight.
	spec    dataload.LoadSpec
	confirm string
}

// The sheet's pages.
const (
	importGeneralPage = iota
	importColumnsPage
	importPreviewPage
)

// NewImportDataDialog creates the dialog and wires its callbacks.
func NewImportDataDialog(app *App) *ImportDataDialog {
	d := &ImportDataDialog{}
	d.init(app, newObjectConfig[importPrefetch]{
		title: "Import Data",
		noun:  "Table",
		pages: []string{"General", "Columns", "Preview"},
		build: d.build,
	})
	d.OnApply = func() { d.runLoad(false) }
	d.OnOK = func() { d.runLoad(true) }
	d.OnScript = d.scriptLoad
	return d
}

// showImportData opens Import Data on the table n of sc, its file asked first.
func (a *App) showImportData(sc *db.ServerConn, n nodeData) {
	if !a.requireConn(sc) {
		return
	}
	a.chooseOpenFile("Import Data (.csv, .tsv, .jsonl)", "", func(path string) {
		f, ok := dataload.FormatOf(path)
		if !ok {
			a.setStatus(filepath.Base(path) + " was not imported: only .csv, .tsv and .jsonl (as gossms writes it) are read")
			return
		}
		if a.requireConn(sc) {
			a.importDataDialog().show(sc, n, path, f)
		}
	}, nil)
}

func (d *ImportDataDialog) show(sc *db.ServerConn, n nodeData, path string, f dataload.Format) {
	d.rereadRun.Abandon()
	d.path, d.format, d.source = path, f, n
	d.options, d.importSample, d.items, d.reading = dataload.Options{}, importSample{}, nil, false
	d.fetch = func(ctx context.Context, sc *db.ServerConn) (*importPrefetch, error) {
		return fetchImport(ctx, sc, n, path, f)
	}
	d.newObjectDialog.show(sc)
	d.SetHeader("Instance: "+sc.Opts.Server, "Database: "+n.DBName)
}

// fetchImport reads the file's start and the table.
func fetchImport(ctx context.Context, sc *db.ServerConn, n nodeData, path string, f dataload.Format) (*importPrefetch, error) {
	pf := &importPrefetch{importSample: readImportSample(path, f, dataload.Options{})}
	if _, badFile := errors.AsType[*dataload.FileError](pf.readErr); pf.readErr != nil && (!badFile || f == dataload.JSONL) {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), importReadError(pf.readErr))
	}
	dbase, err := sc.Server.DatabaseByName(ctx, n.DBName)
	if err != nil {
		return nil, err
	}
	table, err := dbase.TableByName(ctx, n.Schema, n.Name)
	if err != nil {
		return nil, err
	}
	pf.target, err = dataload.ReadTarget(ctx, dbase, table)
	return pf, err
}

func readImportSample(path string, f dataload.Format, o dataload.Options) importSample {
	s, err := dataload.ReadSample(path, f, o, importPreviewRows)
	return importSample{sample: s, readErr: err}
}

// importReadError is err with what to do about it, where the file's reader
// knows.
func importReadError(err error) error {
	if fe, ok := errors.AsType[*dataload.FileError](err); ok && fe.Hint != "" {
		return fmt.Errorf("%w. %s", err, fe.Hint)
	}
	return err
}

func (d *ImportDataDialog) build(pf *importPrefetch) {
	d.importSample = pf.importSample
	d.rows = propsheet.Static("Rows", "")
	name := gosmo.QualifiedName(d.source.Schema, d.source.Name)
	rows := []propsheet.Row{
		propsheet.Section("File"),
		propsheet.Static("File", d.path),
		propsheet.Static("Format", string(d.format)),
	}
	if d.format != dataload.JSONL {
		rows = append(rows, d.optionRows()...)
	}
	truncate := propsheet.Check("Truncate the table first", false)
	check := propsheet.Check("Check constraints", true)
	triggers := propsheet.Check("Fire triggers", false)
	lock := propsheet.Check("Lock the table", false)
	d.forms[importGeneralPage] = propsheet.NewForm(append(rows,
		d.rows,
		propsheet.Section("Destination"),
		propsheet.Static("Table", name),
		truncate,
		check,
		triggers,
		lock,
		propsheet.Note("The rows are bulk-loaded as one batch: all of them, or none. A truncated table's old rows do not "+
			"come back: the whole file is read and checked first, but a load the server then refuses leaves the table empty."),
		propsheet.Note("An empty field is NULL, \"\" an empty string. Without Check constraints, CHECK and FOREIGN KEY "+
			"constraints are left untrusted."),
	)...)

	d.objectName = func() string { return name }
	d.preflight = func() error {
		switch {
		case d.reading:
			return errors.New("the file is still being read: try again in a moment")
		case d.readErr != nil:
			return importReadError(d.readErr)
		}
		columns, err := importMappings(d.items)
		if err != nil {
			return &pageError{importColumnsPage, err}
		}
		o := d.options
		// Named, so the load reads the file as the sample was.
		o.Encoding = d.sample.Encoding
		d.spec = dataload.LoadSpec{Path: d.path, Format: d.format, Options: o, Columns: columns, Truncate: truncate.Checked(),
			Bulk: gosmo.BulkOptions{CheckConstraints: check.Checked(), FireTriggers: triggers.Checked(), TableLock: lock.Checked()}}
		d.confirm = ""
		if d.spec.Truncate {
			d.confirm = "Delete every row of " + name + " in database " + d.source.DBName + ", then load the file?"
		}
		return nil
	}
	d.buildFilePages()
}

// importDelimiters are the delimiters offered.
var importDelimiters = []struct {
	label string
	r     rune
}{
	{"Comma  ,", ','}, {"Semicolon  ;", ';'}, {"Tab", '\t'}, {"Vertical bar  |", '|'},
	{"Colon  :", ':'}, {"Caret  ^", '^'}, {"Tilde  ~", '~'}, {"Space", ' '},
}

// optionRows are how a .csv or .tsv is written; a change reads the file again.
// The encoding is never guessed.
func (d *ImportDataDialog) optionRows() []propsheet.Row {
	at := 0
	labels := make([]string, len(importDelimiters))
	for i, x := range importDelimiters {
		if labels[i] = x.label; d.format == dataload.TSV && x.r == '\t' {
			at = i
		}
	}
	delimiter := propsheet.Select("Delimiter", labels, at)
	encoding := propsheet.Select("Encoding", append([]string{"Automatic (byte order mark, else utf-8)"},
		slicex.Map(dataload.Encodings, func(e dataload.Encoding) string { return e.Name + " (" + e.About + ")" })...), 0)
	encoding.SetFitItems(true)
	header := propsheet.Check("First row names the columns", true)
	changed := func() {
		o := dataload.Options{Delimiter: importDelimiters[max(delimiter.Selected(), 0)].r, NoHeader: !header.Checked()}
		if i := encoding.Selected(); i > 0 {
			o.Encoding = dataload.Encodings[i-1].Name
		}
		d.reread(o)
	}
	delimiter.SetOnChange(func(string) { changed() })
	encoding.SetOnChange(func(string) { changed() })
	header.SetOnChange(func(bool) { changed() })
	return []propsheet.Row{delimiter, encoding, header}
}

// reread reads the file's start under o and rebuilds the pages showing it:
// what was chosen on Columns was about other columns.
func (d *ImportDataDialog) reread(o dataload.Options) {
	if d.created {
		return // loaded already: the sheet only says so
	}
	d.options, d.reading = o, true
	d.rows.SetValue("reading the file...")
	_, token := d.rereadRun.Begin(d.ctx)
	path, f := d.path, d.format
	land := func(s importSample) {
		if !d.rereadRun.Done(token) {
			return
		}
		d.importSample, d.reading = s, false
		d.buildFilePages()
		d.InvalidatePages([]int{importColumnsPage, importPreviewPage})
	}
	d.app.safegoRepair("reading a file to import", func() { land(importSample{readErr: errPageLoadPanicked}) }, func() {
		s := readImportSample(path, f, o)
		d.app.postAndWake(func() { land(s) })
	})
}

// buildFilePages builds what shows the file: General's Rows line, Columns and
// Preview.
func (d *ImportDataDialog) buildFilePages() {
	if d.readErr != nil {
		d.items = nil
		d.rows.SetValue("not read: " + d.readErr.Error())
		for _, page := range []int{importColumnsPage, importPreviewPage} {
			d.forms[page] = propsheet.NewForm(propsheet.Section("The file does not read"), propsheet.Note(d.readErr.Error()),
				propsheet.Note("Choose its delimiter and encoding on General."))
		}
		return
	}
	target := d.prefetch.target
	n := core.FormatThousands(int64(len(d.sample.Rows)))
	if d.sample.More {
		n = "more than " + n
	}
	d.rows.SetValue(n)
	d.items = importItems(d.sample, target, d.options.NoHeader)
	d.forms[importColumnsPage] = importColumnsForm(d.items, importTargets(target))
	d.forms[importPreviewPage] = importPreviewForm(d.sample)
	autoAlignFormGrids(d.forms[importColumnsPage])
	autoAlignFormGrids(d.forms[importPreviewPage])
}

// importTargets are the columns a file's can load into.
func importTargets(t *dataload.Target) []*gosmo.Column {
	return slices.DeleteFunc(slices.Clone(t.Columns), func(c *gosmo.Column) bool {
		return t.SkipReason(c) != "" || !dataload.Loadable(c)
	})
}

// importItems are the file's columns, each matched to the table's column of its
// name (dataload.Target.Match), or by position when the file names none.
func importItems(s *dataload.Sample, t *dataload.Target, byPosition bool) []*importColumnItem {
	targets := importTargets(t)
	taken := map[*gosmo.Column]bool{}
	items := make([]*importColumnItem, len(s.Columns))
	for i, name := range s.Columns {
		it := &importColumnItem{file: name}
		for r := range s.Rows {
			if !s.Nulls[r][i] {
				it.first = s.Rows[r][i]
				break
			}
		}
		var c *gosmo.Column
		if !byPosition {
			c = t.Match(name)
		} else if i < len(targets) {
			c = targets[i]
		}
		switch {
		case c == nil:
		case slices.Contains(targets, c) && !taken[c]:
			it.into, taken[c] = c, true
		default:
			it.why = t.SkipReason(c)
		}
		items[i] = it
	}
	return items
}

// notLoaded is the picker's and the grid's word for a file column left out.
const notLoaded = "(not loaded)"

// importColumnsForm is the Columns page: a list editor over items with nothing
// to add or remove. It keeps items as its own: a page the file was read again
// under may outlive them in the dialog.
func importColumnsForm(items []*importColumnItem, targets []*gosmo.Column) *propsheet.Form {
	into := propsheet.Select("Loads into", append([]string{notLoaded},
		slicex.Map(targets, func(c *gosmo.Column) string { return c.Name })...), 0)
	into.SetFitItems(true)
	loaded := slicex.Map(items, func(it *importColumnItem) importColumnItem { return *it })
	l := propsheet.NewListEditor(propsheet.ListEditorSpec[*importColumnItem]{
		Noun:       "column",
		Headers:    []string{"File column", "Table column", "Type", "First value"},
		GridHeight: 12,
		Items:      func() []*importColumnItem { return items },
		Cells: func(it *importColumnItem) []string {
			switch {
			case it.into != nil:
				return []string{it.file, it.into.Name, it.into.TypeString(), it.first}
			case it.why != "":
				return []string{it.file, "(" + dataload.NotLoaded + ": " + it.why + ")", "", it.first}
			}
			return []string{it.file, notLoaded, "", it.first}
		},
		Show: func(it *importColumnItem) {
			if it != nil {
				into.SetSelected(slices.Index(targets, it.into) + 1)
			}
		},
		Commit: func(it *importColumnItem) {
			it.into = nil
			if i := into.Selected(); i > 0 {
				it.into = targets[i-1]
			}
		},
		Dirty: func() bool {
			return !slices.EqualFunc(items, loaded, func(a *importColumnItem, b importColumnItem) bool { return *a == b })
		},
		Revert: func() {
			for i, it := range items {
				*it = loaded[i]
			}
		},
	})
	detail := []propsheet.Row{into}
	onDetailEdit(detail, func() {
		l.Commit()
		l.Redraw()
	})
	return l.NewForm(
		propsheet.Section("File columns"), l.GridRow(),
		propsheet.Section("Selected column"), into,
		propsheet.Note("A table column nothing loads into takes its default. Computed, rowversion and GENERATED ALWAYS "+
			"columns are the server's and are not listed. An identity column keeps the file's values."),
	)
}

// importPreviewForm shows the file's first rows.
func importPreviewForm(s *dataload.Sample) *propsheet.Form {
	set := query.ResultSet{Columns: s.Columns, Rows: make([][]string, len(s.Rows))}
	for r, cells := range s.Rows {
		set.Rows[r] = slices.Clone(cells)
		for c, null := range s.Nulls[r] {
			if null {
				set.Rows[r][c] = "NULL"
				set.MarkNull(r, c)
			}
		}
	}
	grid := controls.NewDataGrid()
	grid.SetSource(set.Columns, set)
	grid.SetCellCursor(true)
	return propsheet.NewForm(
		propsheet.Section(fmt.Sprintf("First %d rows", len(s.Rows))),
		propsheet.NewGridRow(grid, 18),
	)
}

// importMappings is items as a load's columns.
func importMappings(items []*importColumnItem) ([]dataload.Mapping, error) {
	from := map[*gosmo.Column]string{}
	out := make([]dataload.Mapping, len(items))
	for i, it := range items {
		out[i] = dataload.Mapping{File: it.file, Col: it.into}
		if it.into == nil {
			continue
		}
		if other, ok := from[it.into]; ok {
			return nil, fmt.Errorf("file columns %s and %s both load into %s", other, it.file, gosmo.QuoteName(it.into.Name))
		}
		from[it.into] = it.file
	}
	if len(from) == 0 {
		return nil, errors.New("no column is loaded: choose at least one")
	}
	return out, nil
}

// runLoad runs the load, asking first when it truncates. hideOnSuccess is OK's.
func (d *ImportDataDialog) runLoad(hideOnSuccess bool) {
	if d.created {
		if hideOnSuccess {
			d.Dismiss()
			return
		}
		d.SetMessage("The rows are already loaded — close this dialog and open it again to load more.", true)
		return
	}
	if !d.ready() {
		return
	}
	spec := d.spec // what was agreed to
	if d.confirm == "" {
		d.startLoad(spec, hideOnSuccess)
		return
	}
	showing := d.ctx
	d.app.confirmDialog().ShowConfirmDefaultNo(d.title, d.confirm, func(yes bool) {
		if yes && d.Visible() && d.ctx == showing {
			d.startLoad(spec, hideOnSuccess)
		}
	})
}

func (d *ImportDataDialog) startLoad(spec dataload.LoadSpec, hideOnSuccess bool) {
	target, name := d.prefetch.target, d.objectName()
	progress := func(rows int64) {
		d.app.postAndWake(func() { d.SetApplyingLabel(core.FormatThousands(rows) + " rows read...") })
	}
	d.pipeline(d.ctx, func(ctx context.Context) error {
		res, err := dataload.Load(ctx, target, spec, progress)
		if err != nil {
			return err
		}
		noteApply(ctx, strings.Join(append([]string{fmt.Sprintf("%s row(s) loaded into %s.",
			core.FormatThousands(res.Rows), name)}, res.Warnings...), " "))
		return nil
	}, func(err error, notes string) {
		if err == nil {
			d.created = true
			d.app.setStatus(notes)
			d.SetMessage(notes, false)
			d.app.afterLoad(d.sc, d.source)
			if hideOnSuccess {
				d.Dismiss()
			}
			return
		}
		_, emptied := errors.AsType[*dataload.EmptiedError](err)
		if emptied || d.run.cancelled {
			d.app.afterLoad(d.sc, d.source)
		}
		switch {
		case d.run.cancelled && emptied:
			d.SetMessage("Cancelled after the table was truncated: it is empty.", true)
		case d.run.cancelled && spec.Truncate:
			d.SetMessage("Cancelled: nothing was loaded. Check the table's rows: a TRUNCATE under way may have finished.", false)
		case d.run.cancelled:
			d.SetMessage("Cancelled: nothing was loaded.", false)
		default:
			d.SetMessage("Nothing was loaded: "+importReadError(err).Error(), true)
		}
	})
}

// scriptLoad opens the load in a query window, running nothing: the TRUNCATE,
// and a comment for the rows.
func (d *ImportDataDialog) scriptLoad() {
	if !d.ready() {
		return
	}
	target, spec, sc, database := d.prefetch.target, d.spec, d.sc, d.source.DBName
	ctx, script := gosmo.WithScript(d.ctx)
	d.pipeline(ctx, func(ctx context.Context) error {
		if spec.Truncate {
			return target.Table.Truncate(ctx)
		}
		return nil
	}, func(err error, _ string) {
		if err != nil {
			d.SetMessage(withPermissionAdvice(err).Error(), true)
			return
		}
		text := script.String()
		if text != "" {
			text = strings.TrimRight(text, "\n") + "\n"
		}
		d.app.openQueryWithText(sc, database, text+dataload.ScriptNote(target, spec))
	})
}

// pipeline runs fn behind the sheet's spinner; landed hears its outcome.
func (d *ImportDataDialog) pipeline(ctx context.Context, fn propApply, landed func(err error, notes string)) {
	d.app.runApplyPipeline(applyHost{
		sheet:   d.PropertySheet,
		sc:      d.sc,
		run:     &d.run,
		spinner: "animating the import dialog spinner",
		work:    "loading rows",
		panicked: func() {
			d.SetApplying(false)
			d.SetMessage("The load stopped unexpectedly — see the log for details. Check the table's rows.", true)
		},
	}, ctx, []propApply{fn}, func(_ context.Context, _ applyProgress, err error, notes string) { landed(err, notes) })
}

// afterLoad has Details read again what a load into the table n changed: the
// table's own figures, and its row in the lists naming it.
func (a *App) afterLoad(sc *db.ServerConn, n nodeData) {
	inDB := func(x *explorerNode) bool { return resolveConn(x) == sc && x.data.DBName == n.DBName }
	a.detailBrowser.batchInvalidations(a, func() {
		a.detailBrowser.invalidateProjection(a, func(x *explorerNode) bool {
			return inDB(x) && (x.data.Type == NodeTables || x.data.Type == NodeSchemaGroup && x.data.GroupOf == NodeTables)
		})
		a.detailBrowser.InvalidateWhere(a, func(x *explorerNode) bool {
			return inDB(x) && x.data.Type == NodeTable && x.data.Schema == n.Schema && x.data.Name == n.Name
		})
	})
}
