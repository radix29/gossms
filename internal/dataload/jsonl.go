package dataload

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"unicode/utf8"

	"github.com/radix29/gokit/textenc"
	"github.com/radix29/gossms/internal/cli/output"
)

// jsonl.go reads gossms's own .jsonl.

// jsonlImport reads gossms's jsonl: a _resultSet line naming the columns
// and their keys, then one object per row; a _summary line ends it. A file
// that says it is not the whole result — cut by a limit, a cell clipped, or
// written by a command that failed — is an error: query run -o jsonl keeps 200
// rows and 256 characters a cell by default, and loading that as if whole,
// after a TRUNCATE above all, loses the rest.
type jsonlImport struct {
	r    *bufio.Reader
	line int
	cols []string // names
	keys []string // the row objects' keys, by column
	done bool
	// noSummary is a file that ended without its _summary line, so nothing
	// says whether it is whole. Set at io.EOF.
	noSummary bool
}

// exportAgain is the hint for a file that is not the whole result.
const exportAgain = "Write the file again with gossms data export --out-file, which keeps every row and whole cells."

func newJSONLImport(r io.Reader) (*jsonlImport, error) {
	j := &jsonlImport{r: bufio.NewReader(r)}
	b, err := j.readLine()
	if err == io.EOF {
		return nil, fileErrorf(1, "the file is empty: it needs a _resultSet line naming the columns")
	}
	if err != nil {
		return nil, err
	}
	var head struct {
		Set *struct {
			Columns []struct {
				Name string `json:"name"`
				Key  string `json:"key"`
			} `json:"columns"`
		} `json:"_resultSet"`
	}
	if json.Unmarshal(b, &head) != nil || head.Set == nil || len(head.Set.Columns) == 0 {
		return nil, fileErrorf(j.line, "not a _resultSet line: data import reads the jsonl gossms writes "+
			"(a _resultSet line naming the columns, then one object per row)")
	}
	for i, c := range head.Set.Columns {
		if c.Name == "" || c.Key == "" {
			return nil, fileErrorf(j.line, "_resultSet column %d has no name or no key", i+1)
		}
		j.cols, j.keys = append(j.cols, c.Name), append(j.keys, c.Key)
	}
	return j, nil
}

func (j *jsonlImport) Columns() []string { return j.cols }

// readLine is the next line that is not blank, without its line break. One
// that is not UTF-8 is an error: encoding/json reads each such byte as U+FFFD,
// which would load in place of the text.
func (j *jsonlImport) readLine() ([]byte, error) {
	for {
		b, err := j.r.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return nil, err
		}
		if err == io.EOF && len(b) == 0 {
			return nil, io.EOF
		}
		j.line++
		if b = bytes.TrimRight(b, "\r\n"); len(bytes.TrimSpace(b)) > 0 {
			if !utf8.Valid(b) {
				return nil, &FileError{Line: j.line, Err: encodingError(UTF8)}
			}
			return b, nil
		}
		if err == io.EOF {
			return nil, io.EOF
		}
	}
}

func (j *jsonlImport) Next() ([]string, []bool, int, error) {
	if j.done {
		return nil, nil, 0, io.EOF
	}
	b, err := j.readLine()
	if err != nil {
		if err == io.EOF {
			j.done, j.noSummary = true, true
		}
		return nil, nil, 0, err
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(b, &obj); err != nil {
		return nil, nil, 0, fileErrorf(j.line, "not a JSON object: %v", err)
	}
	if raw, ok := obj["_summary"]; ok {
		if err := j.checkSummary(raw); err != nil {
			return nil, nil, 0, err
		}
		// The envelope's summary closes the file; nothing after it is rows.
		j.done = true
		return nil, nil, 0, io.EOF
	}
	if _, ok := obj["_resultSet"]; ok {
		return nil, nil, 0, fileErrorf(j.line, "a second result set: import one set per file")
	}
	if len(obj) != len(j.keys) {
		return nil, nil, 0, fileErrorf(j.line, "%d values, and the _resultSet line names %d columns", len(obj), len(j.keys))
	}
	cells, isNull := make([]string, len(j.keys)), make([]bool, len(j.keys))
	for i, k := range j.keys {
		raw, ok := obj[k]
		if !ok {
			return nil, nil, 0, fileErrorf(j.line, "no value for key %q", k)
		}
		var err error
		if cells[i], isNull[i], err = jsonCellText(raw); err != nil {
			return nil, nil, 0, &FileError{Line: j.line, Column: j.cols[i], Err: err}
		}
		if raw[0] == '"' && output.Clipped(cells[i]) {
			return nil, nil, 0, &FileError{Line: j.line, Column: j.cols[i],
				Err:  errors.New("the value was cut by --max-col-width: it ends in the …[+n chars] marker"),
				Hint: exportAgain + " If the marker is the value's own text, export to .csv, which is not checked for it."}
		}
	}
	return cells, isNull, j.line, nil
}

// checkSummary is the _summary line's word on the rows before it: an error
// when they are not the whole result.
func (j *jsonlImport) checkSummary(raw json.RawMessage) error {
	var sum struct {
		Status     output.Status `json:"status"`
		ResultSets []struct {
			RowCount      int    `json:"rowCount"`
			TotalRowCount int    `json:"totalRowCount"`
			Truncated     bool   `json:"truncated"`
			TruncatedBy   string `json:"truncatedBy"`
		} `json:"resultSets"`
	}
	if err := json.Unmarshal(raw, &sum); err != nil {
		return fileErrorf(j.line, "not a _summary line gossms writes: %v", err)
	}
	incomplete := func(format string, args ...any) error {
		e := fileErrorf(j.line, format, args...)
		e.Hint = exportAgain
		return e
	}
	if sum.Status != output.StatusOK {
		return incomplete("the command that wrote the file ended with status %q, so its rows may not be all of them", sum.Status)
	}
	for _, s := range sum.ResultSets {
		if s.Truncated {
			by := "a limit"
			if s.TruncatedBy != "" {
				by = "--" + s.TruncatedBy
			}
			return incomplete("the file holds %d of the result's %d rows: it was cut by %s", s.RowCount, s.TotalRowCount, by)
		}
	}
	return nil
}

// jsonCellText is a jsonl cell as the grid's text: null a NULL, a string as
// it is, a number as written (decimal digits are not rounded through a
// float), true and false a bit's 1 and 0.
func jsonCellText(raw json.RawMessage) (text string, null bool, err error) {
	switch raw[0] {
	case 'n':
		return "", true, nil
	case 't':
		return "1", false, nil
	case 'f':
		return "0", false, nil
	case '"':
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return "", false, err
		}
		return s, false, nil
	case '{', '[':
		return "", false, errors.New("an object or array, not a cell value")
	}
	return string(raw), false, nil
}

// CheckJSONL reads r to the end as the load will and returns it to be read
// again from the start: a TRUNCATE before the load cannot be undone, and what says a
// .jsonl is incomplete is its last line. A regular file is rewound; anything
// else (stdin, a pipe) reads once, so it is copied to a temporary file that
// closing removes.
func CheckJSONL(ctx context.Context, r io.Reader) (_ io.ReadCloser, err error) {
	var again io.ReadSeekCloser
	f, ok := r.(*os.File)
	if ok {
		fi, err := f.Stat()
		ok = err == nil && fi.Mode().IsRegular()
	}
	if ok {
		// The caller's closer closes f.
		again = struct {
			io.ReadSeeker
			io.Closer
		}{f, io.NopCloser(nil)}
	} else {
		tmp, err := os.CreateTemp("", "gossms-import-*")
		if err != nil {
			return nil, err
		}
		again = tempFile{tmp}
		r = io.TeeReader(r, tmp)
	}
	defer func() {
		if err != nil {
			again.Close()
		}
	}()
	j, err := newJSONLImport(textenc.SkipUTF8BOM(r))
	for err == nil {
		if err = ctx.Err(); err == nil {
			_, _, _, err = j.Next()
		}
	}
	if err != io.EOF {
		return nil, err
	}
	if _, err = again.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return again, nil
}

// tempFile is a temporary file removed when closed.
type tempFile struct{ *os.File }

func (t tempFile) Close() error {
	return errors.Join(t.File.Close(), os.Remove(t.Name()))
}
