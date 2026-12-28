package dataload

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	mssql "github.com/microsoft/go-mssqldb"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/cli/clitest"
)

// Names compare under the collation (docs/db-rules.md), but for the exact-first
// convenience of matching a file's.
func TestComparesNamesUnderCollation(t *testing.T) {
	clitest.CheckNoEqualFold(t, map[string]string{"Target.Match": "matchName convenience: exact first, unique fold"})
}

func write(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// readAll is f's rows, a NULL as nil.
func readAll(f File) (rows [][]any, lines []int, err error) {
	for {
		cells, isNull, line, err := f.Next()
		if err == io.EOF {
			return rows, lines, nil
		}
		if err != nil {
			return rows, lines, err
		}
		row := make([]any, len(cells))
		for i, c := range cells {
			if !isNull[i] {
				row[i] = c
			}
		}
		rows, lines = append(rows, row), append(lines, line)
	}
}

// Options: a delimiter, an encoding and no header row. The first row of a
// headerless file is data, on its own line.
func TestFileOptions(t *testing.T) {
	f, err := NewFile(strings.NewReader("1;Jos\xe9\n2;\n"), CSV, Options{Delimiter: ';', Encoding: "windows-1252", NoHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	rows, lines, err := readAll(f)
	want := [][]any{{"1", "José"}, {"2", nil}}
	if err != nil || !slices.EqualFunc(rows, want, slices.Equal) || !slices.Equal(lines, []int{1, 2}) ||
		!slices.Equal(f.Columns(), []string{"column1", "column2"}) {
		t.Errorf("columns %q, rows %q, lines %v, %v", f.Columns(), rows, lines, err)
	}
}

// A UTF-16 mark is followed unless an encoding is named; the command line names
// UTF-8, its format.
func TestFileByteOrderMark(t *testing.T) {
	utf16 := "\xff\xfea\x00\n\x001\x00\n\x00"
	f, err := NewFile(strings.NewReader(utf16), CSV, Options{})
	if err != nil || !slices.Equal(f.Columns(), []string{"a"}) {
		t.Fatalf("automatic: %v", err)
	}
	if rows, _, err := readAll(f); err != nil || len(rows) != 1 || rows[0][0] != "1" {
		t.Errorf("rows %q, %v", rows, err)
	}
	if f, err := NewFile(strings.NewReader(utf16), CSV, Options{Encoding: UTF8}); err == nil && f.Columns()[0] == "a" {
		t.Error("UTF-8 as named decoded UTF-16")
	}
	if f, err := NewFile(strings.NewReader("\xef\xbb\xbfa\n"), CSV, Options{Encoding: UTF8}); err != nil || f.Columns()[0] != "a" {
		t.Errorf("a UTF-8 mark: %v", err)
	}
}

func TestReadSample(t *testing.T) {
	s, err := ReadSample(write(t, "f.csv", "a,b\n1,\n2,x\n3,y\n"), CSV, Options{}, 2)
	if err != nil || len(s.Rows) != 2 || !s.More || !s.Nulls[0][1] || s.Encoding != UTF8 {
		t.Errorf("%+v, %v", s, err)
	}
	if s, err = ReadSample(write(t, "f.csv", "a\n1\n2\n"), CSV, Options{}, 2); err != nil || s.More {
		t.Errorf("a file of the limit's rows: %+v, %v", s, err)
	}
	// Text in another encoding is said to be, never shown mangled.
	for _, text := range []string{"a\nJos\xe9\n", "Jos\xe9\n1\n"} {
		if _, err := ReadSample(write(t, "f.csv", text), CSV, Options{}, 9); !errors.Is(err, ErrEncoding) {
			t.Errorf("%q: %v", text, err)
		}
	}
	if _, err := ReadSample(write(t, "f.csv", "a\n\x81\n"), CSV, Options{Encoding: "windows-1252"}, 9); !errors.Is(err, ErrEncoding) {
		t.Errorf("a byte windows-1252 lacks: %v", err)
	}
	if _, err := ReadSample(t.TempDir(), CSV, Options{}, 9); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("a directory: %v", err)
	}
}

// A SELECT made of fragments stays one read, whatever is typed.
func TestNotOneRead(t *testing.T) {
	stmt := func(f Fragments) string { return SelectStatement([]string{"a", "b]c"}, "[dbo].[t]", f) }
	if got, want := stmt(Fragments{Where: "a > 1 -- x", OrderBy: "a DESC"}),
		"SELECT [a], [b]]c]\nFROM [dbo].[t]\nWHERE (a > 1 -- x\n)\nORDER BY a DESC\n"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	for f, part := range map[Fragments]string{
		{Where: "a = ';' AND b = 1"}:       "",
		{Where: "1=1); DELETE FROM t; --"}: "';'",
		{Where: "1=1\nGO\nDELETE FROM t"}:  "GO",
		{Where: "1=1)\nDELETE FROM t --"}:  "statements",
	} {
		_, why := NotOneRead(stmt(f))
		if part == "" && why != "" || !strings.Contains(why, part) {
			t.Errorf("%+v: %q, want %q", f, why, part)
		}
	}
}

// loadInto is a LoadTable's Target.
func loadInto(t *testing.T, lt *clitest.LoadTable) *Target {
	t.Helper()
	f := gosmotest.New(t)
	lt.Columns = clitest.LoadColumns()
	lt.Serve(f)
	d, err := f.Server().DatabaseByName(t.Context(), "app")
	if err != nil {
		t.Fatal(err)
	}
	table, err := d.TableByName(t.Context(), "Sales", "T")
	if err != nil {
		t.Fatal(err)
	}
	target, err := ReadTarget(t.Context(), d, table)
	if err != nil {
		t.Fatal(err)
	}
	return target
}

func TestTargetMatchesColumns(t *testing.T) {
	target := loadInto(t, &clitest.LoadTable{})
	if c := target.Match("NAME"); c == nil || c.Name != "Name" {
		t.Errorf("NAME matched %v", c)
	}
	if target.Match("nope") != nil {
		t.Error("nope matched a column")
	}
	if got := target.SkipReason(target.Match("twice")); got != "computed" {
		t.Errorf("twice skipped as %q", got)
	}
}

func TestLoad(t *testing.T) {
	lt := &clitest.LoadTable{}
	target := loadInto(t, lt)
	spec := func(text string, truncate bool) LoadSpec {
		return LoadSpec{Path: write(t, "f.csv", text), Format: CSV, Truncate: truncate,
			Bulk:    gosmo.BulkOptions{CheckConstraints: true},
			Columns: []Mapping{{"id", target.Match("id")}, {"extra", nil}, {"n", target.Match("Name")}}}
	}
	load := func(s LoadSpec) error {
		lt.Writes = nil
		_, err := Load(t.Context(), target, s, func(int64) {})
		return err
	}

	if err := load(spec("id,extra,n\n1,x,a\n2,y,\n", true)); err != nil {
		t.Fatal(err)
	}
	if len(lt.Writes) != 4 || lt.Writes[0] != "TRUNCATE" || lt.Writes[1] != "OPEN" || strings.Contains(strings.Join(lt.Writes, " "), "x") {
		t.Errorf("writes %q", lt.Writes)
	}
	if !strings.Contains(lt.Options, `"KeepNulls":true`) || !strings.Contains(lt.Options, `"CheckConstraints":true`) ||
		!strings.Contains(lt.Options, `["id","Name"]`) {
		t.Errorf("options %s", lt.Options)
	}

	// A fault in the file is found before the TRUNCATE.
	err := load(spec("id,extra,n\n1,x,a\nq,y,b\n", true))
	if fe, ok := errors.AsType[*FileError](err); !ok || fe.Line != 3 || fe.Column != "[id]" || len(lt.Writes) != 0 {
		t.Errorf("%v, writes %q", err, lt.Writes)
	}
	// The server's refusal comes after it, and says so.
	lt.LoadErr = mssql.Error{Number: 547, Class: 16, Message: "conflicted with the CHECK constraint"}
	if _, ok := errors.AsType[*EmptiedError](load(spec("id,extra,n\n1,x,a\n", true))); !ok {
		t.Error("a refused load after a TRUNCATE does not say the table is empty")
	}
	if _, ok := errors.AsType[*EmptiedError](load(spec("id,extra,n\n1,x,a\n", false))); ok {
		t.Error("a refused load without a TRUNCATE says the table is empty")
	}
	lt.LoadErr = mssql.Error{Number: 5304, Class: 16, Message: "Bulk copy failed."}
	if pe, ok := errors.AsType[*PermissionError](load(spec("id,extra,n\n1,x,a\n", false))); !ok || !strings.Contains(pe.Hint, "identity column [id]") {
		t.Error("a missing permission has no hint")
	}
	lt.LoadErr = nil

	// A file changed under the dialog is not loaded by the old mapping.
	if err := load(spec("id,n,extra\n1,a,x\n", false)); err == nil || len(lt.Writes) != 0 {
		t.Errorf("changed columns: %v, writes %q", err, lt.Writes)
	}
	s := spec("id,extra,n\n1,x,a\n", false)
	s.Columns[1].Col = target.Match("v")
	if _, ok := errors.AsType[*UnsupportedError](load(s)); !ok {
		t.Error("a sql_variant column was loaded")
	}
}

// Nothing in a path ends the comment the script puts it in.
func TestScriptNoteIsAllComment(t *testing.T) {
	target := loadInto(t, &clitest.LoadTable{})
	note := ScriptNote(target, LoadSpec{Path: "/tmp/a\nDROP TABLE t\r--.csv", Columns: []Mapping{{"id", target.Match("id")}}})
	for line := range strings.SplitSeq(strings.TrimSuffix(note, "\n"), "\n") {
		if !strings.HasPrefix(line, "--") || strings.Contains(line, "\r") {
			t.Errorf("not a comment: %q", line)
		}
	}
	if !strings.Contains(note, "[Sales].[T] ([id])") {
		t.Error(note)
	}
}

// A .jsonl is UTF-8. A byte that is not, as an editor or a shell saving the
// file in the system's code page leaves, is refused on its line, not loaded
// as U+FFFD; the U+FFFD that is the value's own text loads.
func TestJSONLNotUTF8(t *testing.T) {
	const head = `{"_resultSet":{"columns":[{"name":"a","key":"a"}]}}` + "\n"
	for text, line := range map[string]int{
		head + `{"a":"Ann"}` + "\n" + `{"a":"Jos` + "\xe9" + `"}` + "\n":                             3,
		`{"_resultSet":{"columns":[{"name":"Stra` + "\xdf" + `e","key":"a"}]}}` + "\n" + `{"a":"1"}`: 1,
	} {
		path := write(t, "f.jsonl", text)
		_, err := ReadSample(path, JSONL, Options{}, 9)
		if fe, ok := errors.AsType[*FileError](err); !ok || !errors.Is(err, ErrEncoding) || fe.Line != line {
			t.Errorf("sample of %q: %v, want line %d refused", text, err, line)
		}
		// What --truncate-first reads before it empties the table.
		if _, err := CheckJSONL(t.Context(), strings.NewReader(text)); !errors.Is(err, ErrEncoding) {
			t.Errorf("check of %q: %v", text, err)
		}
	}
	f, err := NewFile(strings.NewReader(head+"{\"a\":\"\uFFFDé\"}\n"), JSONL, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if rows, _, err := readAll(f); err != nil || len(rows) != 1 || rows[0][0] != "\uFFFDé" {
		t.Errorf("rows %q, %v", rows, err)
	}
}
