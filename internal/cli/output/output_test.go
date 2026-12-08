package output

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/clipperhouse/displaywidth"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden from the current renderers")

func str(s string) *string { return &s }

// goldenCases are the envelopes the renderers are pinned on, one per shape.
var goldenCases = map[string]*Result{
	// A record answer, as `gossms version` gives it.
	"record": {
		Status: StatusOK, Command: "version",
		Fields: []Field{{Key: "version", Value: "v0.2.0"}, {Key: "commit", Value: "72a0e3c"}, {Key: "cliSchema", Value: "1.0"}},
	},
	// A record with a Verbatim field (CRLF line ends, a forged marker line, a
	// backtick run), a null one and a null Verbatim one, then named sets, as
	// `object definition`/`object describe` give them.
	"verbatim": {
		Status: StatusOK, Command: "object definition", Server: "srv", Database: "db",
		Fields: []Field{
			{Key: "schema", Value: "Sales"}, {Key: "returns", Null: true},
			{Key: "definition", Value: "CREATE VIEW Sales.v\r\nAS\r\n=== WARNINGS ===\r\nSELECT '```' AS x\r\n", Verbatim: true},
			{Key: "body", Null: true, Verbatim: true},
		},
		Sets: []Set{
			{Name: "columns", Columns: []Column{{"name", "sysname", false}}, Rows: [][]*string{{str("id")}}, TotalRowCount: 1},
			{Name: "indexes", Columns: []Column{{"name", "sysname", false}}},
		},
	},
	// Two result sets: wide (CJK, emoji) and combining cells, NULL, a cell
	// with a line break and tab, truncation, rows affected, a short row.
	"sets": {
		Status: StatusOK, Command: "query run", Server: `localhost\SQL2022`, Database: "AdventureWorks",
		Duration: 38 * time.Millisecond,
		Sets: []Set{
			{
				Columns: []Column{{"name", "sysname", false}, {"note", "nvarchar", true}},
				Rows: [][]*string{
					{str("Customer"), str("日本語")},
					{str("Café"), nil},
					{str("multi\r\nline\there"), str("<a & b>")},
					{str("short")},
				},
				TotalRowCount: 18432, Truncated: true, TruncatedBy: TruncatedByMaxRows,
			},
			{
				Columns:       []Column{{"n", "", false}},
				Rows:          [][]*string{{str("1")}},
				TotalRowCount: 1, RowsAffected: new(int64(1)),
			},
			{Columns: []Column{{"empty", "int", true}}},
		},
		Messages: []Message{{"info", "(1 row affected)"}},
		Warnings: []string{"a warning\nspanning lines"},
	},
	// Typed columns, a SQL error, rows affected, a long cell, markdown's
	// specials and a jsonl key clash.
	"typed": {
		Status: StatusError, Command: "query run", Server: "srv", Database: "db",
		Duration: 5 * time.Millisecond, RowsAffected: new(int64(3)),
		Sets: []Set{{
			Columns: []Column{{"id", "int", false}, {"ok", "bit", true}, {"f", "float", true},
				{"amount", "decimal(18,2)", true}, {"", "nvarchar(max)", true}, {"id", "bigint", false},
				{"_summary", "nvarchar(10)", true}},
			Rows: [][]*string{
				{str("1"), str("1"), str("1E+300"), str("12.50"), str("a|b\\c\nd"), str("-9"), str("x")},
				{str("2"), str("0"), str("-0.5"), nil, str(strings.Repeat("é", 300)), str("0"), nil},
				{str("3"), nil, nil, str("0.00"), str(""), str("12"), str("")},
			},
			TotalRowCount: 3,
		}},
		Messages: []Message{{"info", "(3 rows affected)"}},
		Errors: []*Error{{Code: CodeSQLError, SQL: &SQLError{Number: 208, Severity: 16, State: 1, Line: 4},
			Message: "Invalid object name 'Sales.Customers'.", Hint: "Check the name."}},
	},
	// A usage error, as Main renders a parse failure.
	"error": {
		Status: StatusError, Command: "",
		Errors: []*Error{NewError(CodeUsageError, `unknown command "verison"`, "Did you mean `gossms version`?")},
	},
	"cancelled": {
		Status: StatusCancelled, Command: "version",
		Errors: []*Error{NewError(CodeCancelled, "cancelled by interrupt", "")},
	},
}

// TestGolden renders every goldenCases entry as text, quiet text and JSON and
// compares with testdata/<case>.<variant>.golden. Run with -update to
// regenerate, then read the diff.
func TestGolden(t *testing.T) {
	variants := []struct {
		name   string
		format Format
		quiet  bool
	}{
		{"txt", FormatText, false},
		{"quiet.txt", FormatText, true},
		{"json", FormatJSON, false},
		{"jsonl", FormatJSONL, false},
		{"md", FormatMarkdown, false},
		{"csv", FormatCSV, false},
		{"tsv", FormatTSV, false},
	}
	for name, r := range goldenCases {
		for _, v := range variants {
			t.Run(name+"."+v.name, func(t *testing.T) {
				var buf bytes.Buffer
				o := DefaultOptions(v.format)
				o.Quiet = v.quiet
				if err := Render(&buf, r, o); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join("testdata", name+"."+v.name+".golden")
				if *update {
					if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
						t.Fatal(err)
					}
					return
				}
				want, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if buf.String() != string(want) {
					t.Errorf("got:\n%s\nwant:\n%s", buf.String(), want)
				}
			})
		}
	}
}

// The JSON envelope's keys come in a fixed order, and a record's data keeps
// Fields order rather than encoding/json's sorted map order.
func TestJSONKeyOrder(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, goldenCases["record"], DefaultOptions(FormatJSON)); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	order := []string{`"schemaVersion"`, `"status"`, `"command"`, `"server"`, `"database"`, `"durationMs"`,
		`"rowsAffected"`, `"outFile"`, `"data"`, `"version"`, `"commit"`, `"cliSchema"`, `"resultSets"`, `"messages"`, `"warnings"`, `"errors"`}
	last := -1
	for _, k := range order {
		i := strings.Index(out[last+1:], k+":")
		if i < 0 {
			t.Fatalf("%s out of order in\n%s", k, out)
		}
		last += 1 + i
	}
	if !strings.HasSuffix(out, "}\n") || strings.HasSuffix(out, "\n\n") {
		t.Errorf("want exactly one trailing newline: %q", out[len(out)-5:])
	}
	var v map[string]any
	if err := json.Unmarshal(buf.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	if v["schemaVersion"] != SchemaVersion {
		t.Errorf("schemaVersion = %v", v["schemaVersion"])
	}
}

// A tabular or error envelope has no "data" key.
func TestJSONDataOnlyForRecords(t *testing.T) {
	for name, r := range goldenCases {
		var buf bytes.Buffer
		if err := Render(&buf, r, DefaultOptions(FormatJSON)); err != nil {
			t.Fatal(err)
		}
		if has := strings.Contains(buf.String(), `"data"`); has != (len(r.Fields) > 0) {
			t.Errorf("%s: data present = %v", name, has)
		}
	}
}

func TestExitCodes(t *testing.T) {
	seen := map[int]bool{}
	for _, e := range ExitCodes {
		if seen[e.Exit] {
			t.Errorf("exit %d twice", e.Exit)
		}
		seen[e.Exit] = true
		if e.Code.Exit() != e.Exit {
			t.Errorf("%s.Exit() = %d, want %d", e.Code, e.Code.Exit(), e.Exit)
		}
	}
	for code, want := range map[Code]int{CodeOK: 0, CodeGeneralError: 1, CodeUsageError: 2, CodeCancelled: 130, "NOPE": 1} {
		if got := code.Exit(); got != want {
			t.Errorf("%s.Exit() = %d, want %d", code, got, want)
		}
	}
}

func TestHelpers(t *testing.T) {
	for in, want := range map[string]string{"cliSchema": "CLI_SCHEMA", "version": "VERSION", "durationMs": "DURATION_MS"} {
		if got := upperSnake(in); got != want {
			t.Errorf("upperSnake(%q) = %q", in, got)
		}
	}
	for in, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 18432: "18,432", 1234567: "1,234,567", -1234: "-1,234"} {
		if got := thousands(in); got != want {
			t.Errorf("thousands(%d) = %q, want %q", in, got, want)
		}
	}
}

// TestMarkdownCell: GitHub renders inline HTML in a table cell, so a cell's
// own & < > must come out as entities, while the <br> markdownCell writes for
// a line break stays markup, and inline Markdown (images, links, emphasis,
// code, strikethrough) is backslash-escaped so a value renders as its text.
func TestMarkdownCell(t *testing.T) {
	for in, want := range map[string]string{
		"![t](https://example.test/p.png)": `\!\[t\](https://example.test/p.png)`,
		"[x](https://example.test)":        `\[x\](https://example.test)`,
		"*bold* _it_ `code` ~~s~~":         "\\*bold\\* \\_it\\_ \\`code\\` \\~\\~s\\~\\~",
		`\*`:                               `\\\*`,
		"order_id":                         `order\_id`,
		"-5 #1 +2 >3":                      "-5 #1 +2 &gt;3",
		`<root a="1"/>`:                    `&lt;root a="1"/&gt;`,
		"a<b>c":                            "a&lt;b&gt;c",
		"&amp;":                            "&amp;amp;",
		"&lt;":                             "&amp;lt;",
		"<br>":                             "&lt;br&gt;",
		"x\r\ny\nz":                        "x<br>y<br>z",
		`a|b\c`:                            `a\|b\\c`,
		"a & b\t<c>":                       "a &amp; b &lt;c&gt;",
		"plain":                            "plain",
	} {
		if got := markdownCell(in); got != want {
			t.Errorf("markdownCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRenderUnknownFormat(t *testing.T) {
	if err := Render(&bytes.Buffer{}, &Result{}, DefaultOptions("parquet")); err == nil {
		t.Error("parquet rendered; want an error for a format with no renderer")
	}
}

// TestControlCharactersNeverReachTheTerminal pins Bug 1 of round 8: ESC, BEL,
// DEL, C1 and bidi controls in a column name, cell, message, warning or error
// are spelled out in text and markdown, and in csv/tsv when stdout is a
// terminal; a pipe or file keeps the bytes.
func TestControlCharactersNeverReachTheTerminal(t *testing.T) {
	const evil = "a\x1b]52;c;ZQ==\a\x7f\u0085\u202e"
	cell := evil
	r := &Result{
		Sets:     []Set{{Columns: []Column{{Name: evil}}, Rows: [][]*string{{&cell}}}},
		Messages: []Message{{Text: evil}},
		Warnings: []string{evil},
		Errors:   []*Error{NewError(CodeGeneralError, evil, evil)},
	}
	bad := func(s string) bool {
		for _, c := range s {
			if (c < 0x20 && c != '\n') || (c >= 0x7f && c <= 0x9f) || c == 0x202e {
				return true
			}
		}
		return false
	}
	for _, f := range []Format{FormatText, FormatMarkdown, FormatCSV, FormatTSV} {
		o := DefaultOptions(f)
		o.Terminal = true
		var b bytes.Buffer
		if err := Render(&b, r, o); err != nil {
			t.Fatal(err)
		}
		if f == FormatCSV || f == FormatTSV {
			// rows only: strip the quoting newline question by checking bytes
			if strings.ContainsAny(b.String(), "\x1b\a\x7f\u202e") {
				t.Errorf("%s on a terminal holds a control: %q", f, b.String())
			}
			o.Terminal = false
			b.Reset()
			Render(&b, r, o)
			if !strings.Contains(b.String(), "\x1b") {
				t.Errorf("%s off a terminal lost its bytes: %q", f, b.String())
			}
			continue
		}
		if bad(b.String()) {
			t.Errorf("%s holds a control: %q", f, b.String())
		}
		if !strings.Contains(b.String(), `\u001b]52`) {
			t.Errorf("%s lacks the spelled escape: %q", f, b.String())
		}
	}
}

// TestJSONSpellsHiddenCharacters pins B2: DEL, C1 controls and bidi overrides
// in a key, cell or message leave json and jsonl as \uXXXX, whatever the
// destination, and decode to the original.
func TestJSONSpellsHiddenCharacters(t *testing.T) {
	for _, evil := range []string{"a\x1b\x7f\u0085\u009b\u202e\u2066b", "plain \u00e9"} {
		cell := evil
		r := &Result{
			Sets:     []Set{{Columns: []Column{{Name: evil}}, Rows: [][]*string{{&cell}}}},
			Messages: []Message{{Text: evil}},
			Fields:   []Field{{Key: evil, Value: evil}},
		}
		for _, f := range []Format{FormatJSON, FormatJSONL} {
			var b bytes.Buffer
			if err := Render(&b, r, DefaultOptions(f)); err != nil {
				t.Fatal(err)
			}
			for _, c := range b.String() {
				if c == 0x7f || (c >= 0x80 && c <= 0x9f) || (c >= 0x202a && c <= 0x202e) || (c >= 0x2066 && c <= 0x2069) {
					t.Errorf("%s holds raw %U: %q", f, c, b.String())
				}
			}
			dec := json.NewDecoder(&b)
			found := false
			for dec.More() {
				var v any
				if err := dec.Decode(&v); err != nil {
					t.Fatal(err)
				}
				if strings.Contains(fmtAny(v), evil) {
					found = true
				}
			}
			if !found {
				t.Errorf("%s: %q does not round-trip", f, evil)
			}
		}
	}
}

// fmtAny is every string in a decoded JSON value (keys too), NUL-separated.
func fmtAny(v any) string {
	switch x := v.(type) {
	case string:
		return x + "\x00"
	case []any:
		var o string
		for _, e := range x {
			o += fmtAny(e)
		}
		return o
	case map[string]any:
		var o string
		for k, e := range x {
			o += k + "\x00" + fmtAny(e)
		}
		return o
	}
	return ""
}

// TestTablesCloseTrailingPrepend: a cell ending in a Unicode Prepend
// character (U+06DD END OF AYAH) joins whatever follows it (UAX #29 GB9b),
// so its padding space, or the separator after an exact-width cell, vanished
// into its cluster and every later column on that row moved one left. Each
// separator must sit at the same display column on every line.
func TestTablesCloseTrailingPrepend(t *testing.T) {
	head := []string{"a", "b", "c"}
	rows := [][]string{{"x\u06dd", "1", "z"}, {"yy", "2\u06dd", "z"}, {"\u06dd", "3", "z"}}
	cols := func(line string, sep rune) []int {
		var out []int
		for i, r := range line {
			if r == sep {
				out = append(out, displaywidth.String(line[:i]))
			}
		}
		return out
	}
	for name, lines := range map[string][]string{
		"alignedTable":  alignedTable(head, rows, 3),
		"markdownTable": markdownTable(head, rows, 3),
	} {
		want := cols(lines[0], '|')
		for _, l := range lines[1:] {
			if strings.HasPrefix(l, "-") { // alignedTable's -+- rule
				if got := cols(l, '+'); !slices.Equal(got, want) {
					t.Errorf("%s: rule %q has + at %v, want %v", name, l, got, want)
				}
				continue
			}
			if got := cols(l, '|'); !slices.Equal(got, want) {
				t.Errorf("%s: %q has | at %v, want %v", name, l, got, want)
			}
		}
	}
}

// TestTextRenderKeepsPrependAligned: the same through Render, so a cell
// sanitiser that changed U+06DD would not hide the case from the test above.
func TestTextRenderKeepsPrependAligned(t *testing.T) {
	a, b, c, d := "x\u06dd", "1", "yy", "2"
	r := &Result{Sets: []Set{{
		Columns: []Column{{Name: "a"}, {Name: "b"}},
		Rows:    [][]*string{{&a, &b}, {&c, &d}},
	}}}
	for _, f := range []Format{FormatText, FormatMarkdown} {
		var out bytes.Buffer
		if err := Render(&out, r, DefaultOptions(f)); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "\u06dd") {
			t.Fatalf("%s: U+06DD did not reach the output: %q", f, out.String())
		}
		var at []int
		for l := range strings.Lines(out.String()) {
			if i := strings.Index(l, "| "); i >= 0 && !strings.HasPrefix(l, "|-") {
				if f == FormatMarkdown {
					i = strings.Index(l[1:], "|") + 1
				}
				at = append(at, displaywidth.String(l[:i]))
			}
		}
		if len(at) != 3 || at[0] != at[1] || at[1] != at[2] {
			t.Errorf("%s: separator columns %v, want three equal:\n%s", f, at, out.String())
		}
	}
}
