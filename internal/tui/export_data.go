package tui

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/radix29/gokit/export"
	"github.com/radix29/gokit/fileutil"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/cli/output"
	"github.com/radix29/gossms/internal/dataload"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/loop"
)

// export_data.go is Export Data (Object Explorer, a table or a view): its rows
// streamed to a file as a Background Task, past the grid's Max fetch rows, in
// Export Results' formats or the command line's .jsonl. The cascade writes every
// row and column; export_data_dialog.go chooses.

// exportDataFormat is a file format Export Data writes.
type exportDataFormat struct {
	label, ext string
	format     export.Format
	// jsonl is the command line's .jsonl instead of format: typed rows, which
	// Import Data reads back.
	jsonl bool
}

// exportDataFormats are Export Data's formats, in menu order.
var exportDataFormats = func() []exportDataFormat {
	var out []exportDataFormat
	for _, f := range resultsExportFormats {
		out = append(out, exportDataFormat{label: f.label, ext: f.ext, format: f.format})
	}
	return append(out, exportDataFormat{label: "To JSON Lines File...", ext: "jsonl", jsonl: true})
}()

// exportFile is a sink writing one result set to a file, which finish replaces
// or, when the run failed, leaves as it was.
type exportFile interface {
	query.TypedRowSink
	finish(failed bool) error
}

// newExportFile opens path as format f. database is what a .jsonl's last line
// names; neutralize is export.RecordWriter.NeutralizeFormulas.
func newExportFile(path, database string, f exportDataFormat, neutralize bool) (exportFile, error) {
	if f.jsonl {
		out, err := output.NewFileSink(path, output.FormatJSONL)
		if err != nil {
			return nil, err
		}
		return &jsonlSink{Sink: out, database: database, start: time.Now()}, nil
	}
	st, err := fileutil.CreateStream(path, 0o644)
	if err != nil {
		return nil, err
	}
	return &tableSink{st: st, format: f.format, neutralize: neutralize}, nil
}

// jsonlSink is an exportFile writing the command line's .jsonl.
type jsonlSink struct {
	*output.Sink
	database string
	start    time.Time
}

func (s *jsonlSink) finish(failed bool) error {
	return s.Finish(&output.Result{Command: "data export", Database: s.database, Duration: time.Since(s.start)}, failed)
}

// tableSink is an exportFile writing gokit export's formats as the rows
// arrive.
type tableSink struct {
	st         *fileutil.Stream
	format     export.Format
	neutralize bool

	write func(cells []string, isNull []bool) error
	end   func() error
}

func (s *tableSink) BeginSet(columns []string) error { return s.BeginTypedSet(columns, nil, nil) }

func (s *tableSink) BeginTypedSet(columns, types []string, _ []bool) error {
	kinds := sqltext.ExportKinds(types)
	switch s.format {
	case export.FormatJSON:
		w := export.NewJSONWriter(s.st, columns, kinds)
		s.write, s.end = w.WriteRecord, w.Close
	case export.FormatXML:
		w := export.NewXMLWriter(s.st, columns)
		s.write, s.end = w.WriteRecord, w.Close
	default:
		sep := export.CSV
		if s.format == export.FormatTSV {
			sep = export.TSV
		}
		w := export.NewRecordWriter(s.st, rune(sep))
		w.NeutralizeFormulas = s.neutralize
		if err := w.BeginSet(columns); err != nil {
			return err
		}
		w.SetColumnKinds(kinds)
		s.write, s.end = w.WriteRecord, w.Flush
	}
	return nil
}

func (s *tableSink) Row(cells []string, isNull []bool) error { return s.write(cells, isNull) }

// EndSet also runs for a set whose BeginSet failed (query.RowSink).
func (s *tableSink) EndSet(int) error {
	if s.end == nil {
		return nil
	}
	return s.end()
}

func (s *tableSink) finish(failed bool) error {
	if failed {
		s.st.Abort()
		return nil
	}
	return s.st.Commit()
}

// exportProgressEvery is the least time between two progress reports.
const exportProgressEvery = 200 * time.Millisecond

// countingSink is an exportFile counting its rows.
type countingSink struct {
	exportFile
	progress func(rows int64)
	rows     int64
	told     time.Time
}

func (s *countingSink) Row(cells []string, isNull []bool) error {
	s.rows++
	if now := time.Now(); now.Sub(s.told) >= exportProgressEvery {
		s.told = now
		s.progress(s.rows)
	}
	return s.exportFile.Row(cells, isNull)
}

// exportQuery writes the rows text, one SELECT, returns on a session of its
// own to path, and reports how many. A failed or cancelled export leaves path
// as it was. Off the UI goroutine.
func exportQuery(ctx context.Context, srv *gosmo.Server, database, text, path string, f exportDataFormat,
	neutralize bool, progress func(rows int64)) (int64, error) {
	file, err := newExportFile(path, database, f, neutralize)
	if err != nil {
		return 0, err
	}
	sink := &countingSink{exportFile: file, progress: progress, told: time.Now()}
	if err := runExport(ctx, srv, database, text, sink); err != nil {
		_ = file.finish(true)
		return 0, err
	}
	return sink.rows, file.finish(false)
}

func runExport(ctx context.Context, srv *gosmo.Server, database, text string, sink query.RowSink) error {
	sess, _, err := query.Open(ctx, srv.DB(), database)
	if err != nil {
		return err
	}
	defer sess.Close()
	res := sess.ExecuteToSink(ctx, text, sink)
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, m := range res.Messages {
		if m.IsError {
			return errors.New(m.Text)
		}
	}
	return nil
}

// dataMenuItems is a table's data group. Import Data is not permission-gated:
// INSERT on the one table is enough, which the capability probe does not read,
// so a gate would withhold a load the server allows; the server refuses what it
// must. Not offered on a Fabric Warehouse, where the bulk load is unproven.
func (a *App) dataMenuItems(sc *db.ServerConn, node *explorerNode) []controls.MenuItem {
	items := []controls.MenuItem{a.exportDataMenuItem(sc, node.data)}
	if sc.IsFabricDW() {
		return items
	}
	load := controls.MenuItem{Label: "Import Data...", Action: func() { a.showImportData(sc, node.data) }}
	if node.data.IsSystem {
		load.Enabled, load.Note = func() bool { return false }, "a system object"
	}
	return append([]controls.MenuItem{load}, items...)
}

// exportDataMenuItem is a table's or view's Export Data cascade: every row in a
// format each, then the sheet that chooses rows and columns. Ungated, as Select
// Top 1000 Rows: what the login cannot read, the server reports.
func (a *App) exportDataMenuItem(sc *db.ServerConn, n nodeData) controls.MenuItem {
	sub := make([]controls.MenuItem, 0, len(exportDataFormats)+2)
	for _, f := range exportDataFormats {
		sub = append(sub, controls.MenuItem{Label: f.label, Action: func() {
			if !a.requireConn(sc) {
				return
			}
			text := dataload.SelectStatement(nil, gosmo.QualifiedName(n.Schema, n.Name), dataload.Fragments{})
			a.chooseSaveFile(exportPrompt(n), exportDataFileName(n, f), func(path string) {
				a.startExport(sc, n, f, text, path)
			}, nil)
		}})
	}
	sub = append(sub, controls.MenuItem{Divider: true},
		controls.MenuItem{Label: "Choose Rows and Columns...", Action: func() { a.showExportData(sc, n) }})
	return controls.MenuItem{Label: "Export Data", Sub: sub}
}

func exportPrompt(n nodeData) string { return "Export " + gosmo.QualifiedName(n.Schema, n.Name) }

func exportDataFileName(n nodeData, f exportDataFormat) string {
	return core.SafeFileName(n.Schema+"."+n.Name) + "." + f.ext
}

// startExport writes the rows of text, a SELECT of the table or view n, to path
// as a Background Task.
func (a *App) startExport(sc *db.ServerConn, n nodeData, f exportDataFormat, text, path string) bool {
	if !a.requireConn(sc) {
		return false
	}
	name, neutralize := gosmo.QualifiedName(n.Schema, n.Name), !a.cfg.ExportKeepFormulas
	// Parented on the connection, so a disconnect cancels it.
	task, ctx := a.tasks.Start(sc.Server.Context(), "Export "+name)
	task.Progress, task.Message = -1, "reading"
	a.setStatus(task.Label + " started — Tools > Background Tasks to follow or cancel it")
	a.safegoRepair("exporting a table", func() { a.tasks.Finish(task, loop.ErrTaskPanicked) }, func() {
		rows, err := exportQuery(ctx, sc.Server, n.DBName, text, path, f, neutralize, func(rows int64) {
			a.tasks.Progress(task, -1, core.FormatThousands(rows)+" rows")
		})
		a.postAndWake(func() {
			a.tasks.Finish(task, err)
			if err == nil {
				a.setStatus(fmt.Sprintf("Exported %s row(s) of %s to %s", core.FormatThousands(rows), name, path))
			}
		})
	})
	return true
}
