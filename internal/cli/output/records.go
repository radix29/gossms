package output

import (
	"io"

	"github.com/radix29/gokit/export"
	"github.com/radix29/gokit/textutil"

	"github.com/radix29/gossms/internal/slicex"
)

// recordWriter is csv or tsv over export.RecordWriter, the writer the TUI's
// Results To File uses: NULL an empty field, the empty string "", sets
// separated by a blank line (docs/decisions.md § SQL NULL in results). Rows
// only — no envelope, no cell clipping: a delimited file is an export, and
// exports are lossless.
type recordWriter struct {
	rw        *export.RecordWriter
	noHeaders bool
	visible   bool // spell out control characters (stdout on a terminal)
	cells     []string
	isNull    []bool
}

// newRecordWriter returns f's writer onto w; o gives NoHeaders and
// NeutralizeFormulas.
func newRecordWriter(w io.Writer, f Format, o Options) *recordWriter {
	sep := rune(export.CSV)
	if f == FormatTSV {
		sep = export.TSV
	}
	rw := export.NewRecordWriter(w, sep)
	rw.NeutralizeFormulas = o.NeutralizeFormulas
	return &recordWriter{rw: rw, noHeaders: o.NoHeaders}
}

// beginSet starts a set; its column types exempt numeric columns from
// NeutralizeFormulas.
func (w *recordWriter) beginSet(cols []Column) error {
	if w.noHeaders {
		if err := w.rw.BeginHeaderlessSet(); err != nil {
			return err
		}
	} else {
		names := slicex.Map(cols, func(c Column) string { return w.show(c.Name) })
		if err := w.rw.BeginSet(names); err != nil {
			return err
		}
	}
	w.rw.SetColumnKinds(kinds(cols))
	return nil
}

// row writes cells (nil for NULL), padded to ncols.
func (w *recordWriter) row(row []*string, ncols int) error {
	w.cells, w.isNull = w.cells[:0], w.isNull[:0]
	for i := range ncols {
		var c *string
		if i < len(row) {
			c = row[i]
		}
		if c == nil {
			w.cells, w.isNull = append(w.cells, ""), append(w.isNull, true)
			continue
		}
		w.cells, w.isNull = append(w.cells, w.show(*c)), append(w.isNull, false)
	}
	return w.rw.WriteRecord(w.cells, w.isNull)
}

func (w *recordWriter) show(s string) string {
	if w.visible {
		return textutil.Visible(s)
	}
	return s
}

func (w *recordWriter) flush() error { return w.rw.Flush() }

// renderRecords writes r's sets as csv or tsv.
func renderRecords(w io.Writer, r *Result, o Options) error {
	rw := newRecordWriter(w, o.Format, o)
	rw.visible = o.Terminal
	for _, s := range r.Sets {
		if s.InFile {
			continue
		}
		if err := rw.beginSet(s.Columns); err != nil {
			return err
		}
		for _, row := range s.Rows {
			if err := rw.row(row, len(s.Columns)); err != nil {
				return err
			}
		}
	}
	return rw.flush()
}
