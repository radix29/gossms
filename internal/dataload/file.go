// Package dataload loads a file's rows into a table through bulk copy: the
// files a load reads (.csv, .tsv and gossms's .jsonl), how their columns map
// onto a table's, and the conversion of each cell; and composes the SELECT an
// export runs. The command line's data import and data export and the TUI's
// Import Data and Export Data share it. No TUI dependency.
package dataload

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/radix29/gokit/export"
	"github.com/radix29/gokit/textenc"
)

// file.go reads the files a load takes: what data export (or --out-file) writes
// as .csv, .tsv and .jsonl, one result set per file, and any other .csv or .tsv
// its Options describe (options.go).

// Format is a file's format.
type Format string

const (
	CSV   Format = "csv"
	TSV   Format = "tsv"
	JSONL Format = "jsonl"
)

// Formats are the formats, each also the extension that names it.
var Formats = []string{string(CSV), string(TSV), string(JSONL)}

// File is an input file's columns, then its rows.
type File interface {
	// Columns is the file's column names, from its header row or its
	// _resultSet line.
	Columns() []string
	// Next is the next row: one cell per column, isNull marking a NULL, and
	// the line the row began on. io.EOF at the end; any other error is an
	// *FileError.
	Next() (cells []string, isNull []bool, line int, err error)
}

// FileError is a file that cannot be read or a cell that cannot be
// converted: where, and why.
type FileError struct {
	Line   int
	Column string // "" when the fault is the row's, not a cell's
	Err    error
	Hint   string // what to do about it, when there is more to say than "fix the file"
}

func (e *FileError) Error() string {
	if e.Column == "" {
		return fmt.Sprintf("line %d: %v", e.Line, e.Err)
	}
	return fmt.Sprintf("line %d, column %s: %v", e.Line, e.Column, e.Err)
}

func (e *FileError) Unwrap() error { return e.Err }

// FormatOf is the format path's extension names, ok false for any other.
func FormatOf(path string) (f Format, ok bool) {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	return Format(ext), slices.Contains(Formats, ext)
}

// NewFile reads r as format f, written as o says, a byte order mark skipped:
// its columns at once, its rows as Next asks. A header that does not read is a
// *FileError.
func NewFile(r io.Reader, f Format, o Options) (File, error) {
	if f == JSONL {
		return newJSONLImport(textenc.SkipUTF8BOM(r))
	}
	r, enc, err := decoded(r, o.Encoding)
	if err != nil {
		return nil, err
	}
	sep := o.Delimiter
	if sep == 0 {
		if sep = export.CSV; f == TSV {
			sep = export.TSV
		}
	}
	return newCSVImport(r, sep, enc, o.NoHeader)
}

// Open is NewFile of the regular file at path; a pipe, which a dialog could
// wait on for ever and not read twice, is refused. The caller closes the
// closer, nil only with an error.
func Open(path string, f Format, o Options) (File, io.Closer, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s is not a regular file", path)
	}
	r, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	file, err := NewFile(r, f, o)
	if err != nil {
		r.Close()
		return nil, nil, err
	}
	return file, r, nil
}

func fileErrorf(line int, format string, args ...any) *FileError {
	return &FileError{Line: line, Err: fmt.Errorf(format, args...)}
}

// recordError is an export.RecordReader failure as an *FileError.
func recordError(err error) error {
	if pe, ok := errors.AsType[*export.ParseError](err); ok {
		return &FileError{Line: pe.Line, Err: pe.Err}
	}
	return err
}

// csvImport reads a .csv or .tsv: a header row naming the columns, unless the
// file has none, then the rows, with RecordReader's NULL convention (an empty
// field NULL, "" the empty string).
type csvImport struct {
	rr       *export.RecordReader
	cols     []string
	encoding string // what the file is read as
	// first is a headerless file's first row, read to count the columns.
	first *csvRow
	// width names the row the columns were counted on, for a message.
	width string
}

type csvRow struct {
	cells  []string
	isNull []bool
	line   int
}

func newCSVImport(r io.Reader, sep rune, encoding string, noHeader bool) (*csvImport, error) {
	c := &csvImport{rr: export.NewRecordReader(r, sep), encoding: encoding, width: "the header row"}
	row, err := c.read()
	switch {
	case err == io.EOF && noHeader:
		return nil, fileErrorf(1, "the file is empty")
	case err == io.EOF:
		return nil, fileErrorf(1, "the file is empty: it needs a header row naming the columns")
	case err != nil:
		return nil, err
	case len(row.cells) == 0 && noHeader:
		return nil, fileErrorf(1, "a blank line where the first row belongs")
	case len(row.cells) == 0:
		return nil, fileErrorf(1, "a blank line where the header row naming the columns belongs")
	}
	if noHeader {
		c.width, c.first = "the first row", &row
		for i := range row.cells {
			c.cols = append(c.cols, fmt.Sprintf("column%d", i+1))
		}
		return c, nil
	}
	for i, name := range row.cells {
		if name == "" {
			return nil, fileErrorf(1, "header field %d is empty: every column needs a name", i+1)
		}
		if encoding != UTF8 && notDecoded(name) {
			return nil, &FileError{Line: 1, Err: encodingError(encoding)}
		}
	}
	c.cols = row.cells
	return c, nil
}

func (c *csvImport) Columns() []string { return c.cols }

func (c *csvImport) Next() ([]string, []bool, int, error) {
	row, err := c.read()
	if err != nil {
		return nil, nil, 0, err
	}
	if len(row.cells) == 0 {
		// A blank line separates result sets: only blank lines may follow.
		for {
			more, err := c.read()
			if err != nil {
				return nil, nil, 0, err
			}
			if len(more.cells) > 0 {
				return nil, nil, 0, fileErrorf(more.line,
					"a second result set after the blank line on line %d: import one set per file", row.line)
			}
		}
	}
	if len(row.cells) != len(c.cols) {
		return nil, nil, 0, fileErrorf(row.line, "%d fields, and %s has %d", len(row.cells), c.width, len(c.cols))
	}
	if c.encoding != UTF8 {
		for i, cell := range row.cells {
			if notDecoded(cell) {
				return nil, nil, 0, &FileError{Line: row.line, Column: c.cols[i], Err: encodingError(c.encoding)}
			}
		}
	}
	return row.cells, row.isNull, row.line, nil
}

// read is the next record: a headerless file's first, then the reader's.
func (c *csvImport) read() (csvRow, error) {
	if c.first != nil {
		row := *c.first
		c.first = nil
		return row, nil
	}
	cells, isNull, err := c.rr.Read()
	if err != nil {
		return csvRow{}, recordError(err)
	}
	return csvRow{cells: cells, isNull: isNull, line: c.rr.Line()}, nil
}
