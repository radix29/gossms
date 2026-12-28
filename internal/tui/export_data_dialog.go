package tui

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/dataload"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

// export_data_dialog.go is Export Data's sheet, the cascade's Choose Rows and
// Columns: the command line's data export --where, --order-by and --columns. OK
// asks for the file and starts the export; Script Changes opens its SELECT.

// exportPrefetch is the table's or view's columns.
type exportPrefetch struct{ cols []*gosmo.Column }

// ExportDataDialog is the Export Data sheet.
type ExportDataDialog struct {
	newObjectDialog[exportPrefetch]

	source nodeData
	// format and text are what OK exports, set by preflight.
	format exportDataFormat
	text   string
}

// The sheet's pages.
const (
	exportGeneralPage = iota
	exportColumnsPage
)

// NewExportDataDialog creates the dialog and wires its callbacks.
func NewExportDataDialog(app *App) *ExportDataDialog {
	d := &ExportDataDialog{}
	d.init(app, newObjectConfig[exportPrefetch]{
		title: "Export Data",
		noun:  "Export",
		pages: []string{"General", "Columns"},
		build: d.build,
	})
	d.OnOK = func() { d.export(true) }
	d.OnApply = func() { d.export(false) }
	d.OnScript = func() {
		if d.ready() {
			d.app.openQueryWithText(d.sc, d.source.DBName, strings.TrimSuffix(d.text, "\n")+"\n")
		}
	}
	return d
}

// showExportData opens the sheet on the table or view n of sc.
func (a *App) showExportData(sc *db.ServerConn, n nodeData) {
	if !a.requireConn(sc) {
		return
	}
	d := a.exportDataDialog()
	d.source = n
	d.fetch = func(ctx context.Context, sc *db.ServerConn) (*exportPrefetch, error) {
		cols, err := relationColumns(ctx, sc, n)
		return &exportPrefetch{cols: cols}, err
	}
	d.show(sc)
	d.SetHeader("Instance: "+sc.Opts.Server, "Database: "+n.DBName)
}

// relationColumns reads the columns of the table or view n that SELECT * gives.
func relationColumns(ctx context.Context, sc *db.ServerConn, n nodeData) ([]*gosmo.Column, error) {
	dbase, err := sc.Server.DatabaseByName(ctx, n.DBName)
	if err != nil {
		return nil, err
	}
	var rel interface {
		Columns(context.Context) ([]*gosmo.Column, error)
	}
	if n.Type == NodeView {
		rel, err = dbase.ViewByName(ctx, n.Schema, n.Name)
	} else {
		rel, err = dbase.TableByName(ctx, n.Schema, n.Name)
	}
	if err != nil {
		return nil, err
	}
	cols, err := rel.Columns(ctx)
	return slices.DeleteFunc(slices.Clone(cols), func(c *gosmo.Column) bool { return !dataload.Loadable(c) }), err
}

func (d *ExportDataDialog) build(pf *exportPrefetch) {
	name := gosmo.QualifiedName(d.source.Schema, d.source.Name)
	format := propsheet.Select("Format", slicex.Map(exportDataFormats, func(f exportDataFormat) string {
		return strings.TrimSuffix(strings.TrimPrefix(f.label, "To "), " File...")
	}), 0)
	where := propsheet.Text("WHERE", "", 60)
	orderBy := propsheet.Text("ORDER BY", "", 60)
	d.forms[exportGeneralPage] = propsheet.NewForm(
		propsheet.Section("Source"),
		propsheet.Static("Object", name),
		propsheet.Section("Rows"),
		where,
		orderBy,
		propsheet.Note("A condition and a sort list, as T-SQL writes them: OrderDate >= '20260101', and OrderID DESC. "+
			"Blank is every row, in no particular order."),
		propsheet.Section("File"),
		format,
		propsheet.Note("JSON Lines keeps the types, every NULL and every value as it is, and Import Data reads it back. "+
			"CSV and tab-separated files do too, but for the ' Options' \"Neutralize spreadsheet formulas\" puts before a "+
			"text starting with =, +, - or @. OK asks for the file and exports in the background."),
	)

	grid := propsheet.NewToggleGrid([]string{"Export", "Column", "Type"}, []int{0}, 16)
	ticked := make([][]bool, len(pf.cols))
	for i := range ticked {
		ticked[i] = []bool{true}
	}
	grid.SetRows(slicex.Map(pf.cols, func(c *gosmo.Column) []string { return []string{c.Name, c.TypeString()} }), ticked)
	d.forms[exportColumnsPage] = propsheet.NewForm(propsheet.Section("Columns"), grid)

	d.objectName = func() string { return name }
	d.preflight = func() error {
		f := dataload.Fragments{Where: strings.TrimSpace(where.Value()), OrderBy: strings.TrimSpace(orderBy.Value())}
		if open := dataload.OpenToken(f.Where); open != "" {
			return errors.New("WHERE: " + open + " is not closed")
		}
		if open := dataload.OpenToken(f.OrderBy); open != "" {
			return errors.New("ORDER BY: " + open + " is not closed")
		}
		var columns []string
		for i, v := range grid.Values() {
			if v[0] {
				columns = append(columns, pf.cols[i].Name)
			}
		}
		switch len(columns) {
		case 0:
			return &pageError{exportColumnsPage, errors.New("no column is exported: tick at least one")}
		case len(pf.cols):
			columns = nil // SELECT *
		}
		text := dataload.SelectStatement(columns, name, f)
		if _, why := dataload.NotOneRead(text); why != "" {
			return errors.New("WHERE and ORDER BY must leave the statement one SELECT: " + why)
		}
		d.format, d.text = exportDataFormats[max(format.Selected(), 0)], text
		return nil
	}
}

// export asks for the file and starts the export; hideOnStart, OK's, closes the
// sheet once it runs.
func (d *ExportDataDialog) export(hideOnStart bool) {
	if !d.ready() {
		return
	}
	// The format is the one the file was named for. The rest is read again once
	// the picker answers: it does not block the sheet.
	showing, f := d.ctx, d.format
	d.app.chooseSaveFile(exportPrompt(d.source), exportDataFileName(d.source, f), func(path string) {
		if d.ready() && d.app.startExport(d.sc, d.source, f, d.text, path) && hideOnStart {
			d.Dismiss()
		}
	}, func() bool { return d.Visible() && d.ctx == showing })
}
