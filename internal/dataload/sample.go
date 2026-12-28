package dataload

import (
	"io"
	"unicode/utf8"
)

// sample.go reads the start of a file before it is loaded, to show it.

// Sample is the start of a file.
type Sample struct {
	Columns []string
	// Rows are the first rows, Nulls their NULL cells.
	Rows  [][]string
	Nulls [][]bool
	// More reports that the file has more rows.
	More bool
	// Encoding is what a .csv or .tsv was read as, "" for a .jsonl.
	Encoding string
}

// ReadSample reads up to limit rows of the file at path. A row that does not
// read is the *FileError a load would end on; so is UTF-8 that is not, which
// only a string column's load would refuse.
func ReadSample(path string, f Format, o Options, limit int) (*Sample, error) {
	file, closer, err := Open(path, f, o)
	if err != nil {
		return nil, err
	}
	defer closer.Close()
	s := &Sample{Columns: file.Columns()}
	if c, ok := file.(*csvImport); ok {
		s.Encoding = c.encoding
	}
	for _, name := range s.Columns {
		if !utf8.ValidString(name) {
			return nil, &FileError{Line: 1, Err: encodingError(UTF8)}
		}
	}
	for {
		cells, isNull, line, err := file.Next()
		if err == io.EOF {
			return s, nil
		}
		if err != nil {
			return nil, err
		}
		for i, c := range cells {
			if !utf8.ValidString(c) {
				return nil, &FileError{Line: line, Column: s.Columns[i], Err: encodingError(UTF8)}
			}
		}
		if len(s.Rows) == limit {
			s.More = true
			return s, nil
		}
		s.Rows, s.Nulls = append(s.Rows, cells), append(s.Nulls, isNull)
	}
}
