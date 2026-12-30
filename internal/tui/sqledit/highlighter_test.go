package sqledit

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/theme"
)

// docOf returns a fresh Document holding lines: a fresh line-state cache, so
// highlighting it is a full replay.
func docOf(lines [][]rune) *editor.Document {
	e := editor.NewEditor(nil)
	parts := make([]string, len(lines))
	for i, l := range lines {
		parts[i] = string(l)
	}
	e.SetText(strings.Join(parts, "\n"))
	return e.Document()
}

// highlightWords runs the highlighter over a single-line document and
// returns the substrings it colored as keywords (style == kwStyle would
// require exporting the style, so instead this just returns every colored
// run's text — enough to confirm a given word got recognized at all).
func highlightWords(t *testing.T, line string) []string {
	t.Helper()
	return highlightLineWords(t, [][]rune{[]rune(line)}, 0)
}

// highlightLineWords is highlightWords for a multi-line document, so tests
// can exercise cross-line state (block comments spanning several lines).
func highlightLineWords(t *testing.T, lines [][]rune, idx int) []string {
	t.Helper()
	hl := Highlighter(&theme.Default)
	done := make(chan []editor.ColorRun, 1)
	go func() { done <- hl(docOf(lines), idx) }()
	select {
	case runs := <-done:
		line := lines[idx]
		out := make([]string, len(runs))
		for i, run := range runs {
			out[i] = string(line[run.Start : run.Start+run.Len])
		}
		return out
	case <-time.After(2 * time.Second):
		t.Fatal("Highlighter did not return — infinite loop?")
		return nil
	}
}

// A word starting with '@'/'#' must not be left for the identifier-body
// loop to consume (see the comment in Highlighter's Word branch) — that
// loop's condition is already false there, so the tokenizer never advances
// and spins forever. Covers local variables, system variables (@@ROWCOUNT),
// and temp tables (#Temp, ##Global).
func TestSQLHighlighterDoesNotHangOnAtOrHashPrefixedWords(t *testing.T) {
	for _, line := range []string{
		"DECLARE @id INT",
		"SELECT @@ROWCOUNT",
		"SELECT * FROM #TempTable",
		"SELECT * FROM ##GlobalTemp",
		"@",
		"#",
		"@@",
	} {
		highlightWords(t, line) // must return within the test's timeout
	}
}

func TestSQLHighlighterRecognizesNewKeywordCategories(t *testing.T) {
	tests := []struct {
		line string
		want string
	}{
		{"MERGE INTO Foo", "MERGE"},                      // reserved keyword
		{"DECLARE @x SQL_VARIANT", "SQL_VARIANT"},        // data type
		{"SELECT @@ROWCOUNT", "@@ROWCOUNT"},              // system variable
		{"BEGIN TRY", "TRY"},                             // control flow
		{"SELECT DATEADD(day, 1, GETDATE())", "DATEADD"}, // built-in function
		{"SELECT JSON_VALUE(x, '$.a')", "JSON_VALUE"},    // JSON function
		{"SELECT x FOR JSON PATH", "PATH"},
		{"SELECT x FOR JSON path, WITHOUT_ARRAY_WRAPPER", "path"},
		{"SELECT x FOR JSON PATH, WITHOUT_ARRAY_WRAPPER", "WITHOUT_ARRAY_WRAPPER"},
		{"SELECT x FOR JSON AUTO, INCLUDE_NULL_VALUES", "INCLUDE_NULL_VALUES"},
		{"SELECT geometry::STGeomFromText(x, 0)", "STGEOMFROMTEXT"}, // spatial (uppercased match)

		{"SELECT * FROM t QUALIFY rn = 1", "QUALIFY"},
		{"select * from t qualify rn = 1", "qualify"},
	}
	for _, tt := range tests {
		words := highlightWords(t, tt.line)
		found := false
		for _, w := range words {
			if strings.EqualFold(w, tt.want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("highlightWords(%q) = %v, want it to include %q", tt.line, words, tt.want)
		}
	}
}

func TestSQLHighlighterStarModifiers(t *testing.T) {
	keywordStyle := theme.On(theme.Default.EditorBg, theme.Default.EditorKeyword).Bold(true)
	for _, tt := range []struct {
		sql, word string
		keyword   bool
	}{
		{"SELECT * EXCLUDE(Id) FROM t", "EXCLUDE", true},
		{"from t select * exclude(Id, Name)", "EXCLUDE", true},
		{"SELECT [EXCLUDE], 'EXCLUDE' FROM t /* EXCLUDE */", "EXCLUDE", false},
		{"SELECT * RENAME(Id AS I) FROM t", "RENAME", true},
	} {
		t.Run(tt.sql, func(t *testing.T) {
			doc := docOf([][]rune{[]rune(tt.sql)})
			found := false
			for _, run := range Highlighter(&theme.Default)(doc, 0) {
				text := string(doc.Line(0)[run.Start : run.Start+run.Len])
				if strings.EqualFold(text, tt.word) && run.Style == keywordStyle {
					found = true
				}
			}
			if found != tt.keyword {
				t.Fatalf("%s keyword highlight = %v, want %v", tt.word, found, tt.keyword)
			}
		})
	}
}

// TestSQLHighlighterBlockCommentSingleLine confirms a /* ... */ comment
// that opens and closes on the same line is colored as one run, and that
// code after the closing "*/" is highlighted normally again.
func TestSQLHighlighterBlockCommentSingleLine(t *testing.T) {
	lines := [][]rune{[]rune("SELECT 1 /* a comment */ , 2")}
	words := highlightLineWords(t, lines, 0)
	found := false
	for _, w := range words {
		if w == "/* a comment */" {
			found = true
		}
	}
	if !found {
		t.Errorf("highlightLineWords = %v, want a run for %q", words, "/* a comment */")
	}
}

func TestSQLHighlighterFabricAggregatesAndOrderByAll(t *testing.T) {
	for _, fn := range []struct{ name, args string }{
		{"MEDIAN", "x"}, {"QUANTILE", "0.5, x"},
		{"APPROX_MEDIAN", "x"}, {"APPROX_QUANTILE", "0.5, x"},
		{"CORR", "x, y"}, {"COVAR", "x, y"}, {"COVARP", "x, y"}, {"KURTOSIS", "x"}, {"SKEWNESS", "x"},
		{"MIN_BY", "x, y, 2"}, {"MAX_BY", "x, y"},
	} {
		for _, over := range []string{"", " OVER (PARTITION BY k)"} {
			sql := "SELECT " + fn.name + "(" + fn.args + ")" + over + " FROM t"
			if words := highlightWords(t, sql); !slices.Contains(words, fn.name) {
				t.Errorf("highlightWords(%q) = %q, missing %s", sql, words, fn.name)
			}
		}
	}
	for _, direction := range []string{"", "ASC", "DESC"} {
		sql := "SELECT * FROM t ORDER BY ALL " + direction
		want := []string{"SELECT", "FROM", "ORDER", "BY", "ALL"}
		if direction != "" {
			want = append(want, direction)
		}
		if got := highlightWords(t, sql); !slices.Equal(got, want) {
			t.Errorf("highlightWords(%q) = %q, want %q", sql, got, want)
		}
	}
}

// TestSQLHighlighterBlockCommentSpansMultipleLines covers multi-line block
// comments: one opened on one line and closed two lines later colors every
// rune in between — including entire lines that are nothing but comment
// body — and stops once the closing "*/" is reached.
func TestSQLHighlighterBlockCommentSpansMultipleLines(t *testing.T) {
	lines := [][]rune{
		[]rune("SELECT 1 /* start"),
		[]rune("this whole line is inside the comment"),
		[]rune("end */ SELECT 2"),
	}
	hl := Highlighter(&theme.Default)
	doc := docOf(lines)

	runs0 := hl(doc, 0)
	if len(runs0) == 0 || runs0[len(runs0)-1].Start+runs0[len(runs0)-1].Len != len(lines[0]) {
		t.Fatalf("line 0 runs = %v, want the comment to extend to end of line", runs0)
	}

	runs1 := hl(doc, 1)
	if len(runs1) != 1 || runs1[0].Start != 0 || runs1[0].Len != len(lines[1]) {
		t.Fatalf("line 1 (entirely inside the comment) runs = %v, want one run covering the whole line", runs1)
	}

	runs2 := hl(doc, 2)
	if len(runs2) == 0 || runs2[0].Start != 0 {
		t.Fatalf("line 2 runs = %v, want the comment's closing segment to start at column 0", runs2)
	}
	closeEnd := runs2[0].Start + runs2[0].Len
	if string(lines[2][:closeEnd]) != "end */" {
		t.Errorf("line 2 comment run = %q, want %q", string(lines[2][:closeEnd]), "end */")
	}
	// "SELECT 2" after the comment closes must be highlighted as code again
	// (SELECT recognized as a keyword), not swallowed into the comment run.
	words := highlightLineWords(t, lines, 2)
	foundSelect := false
	for _, w := range words {
		if strings.EqualFold(w, "SELECT") {
			foundSelect = true
		}
	}
	if !foundSelect {
		t.Errorf("highlightLineWords(line 2) = %v, want SELECT recognized after the comment closes", words)
	}
}

// T-SQL nests block comments, so the first "*/" closes only the inner one: the
// GO below it is comment text, not code — the executor does not split on it
// (sqltext.SplitBatches), and colouring it as code would claim it does. Checked
// on one line and across lines, since the second goes through the per-line
// depth the cache carries.
func TestSQLHighlighterNestedBlockComment(t *testing.T) {
	oneLine := [][]rune{[]rune("/* outer /* inner */ SELECT */ SELECT 1")}
	if got, want := highlightLineWords(t, oneLine, 0), []string{"/* outer /* inner */ SELECT */", "SELECT", "1"}; !slices.Equal(got, want) {
		t.Errorf("one line: runs = %q, want %q", got, want)
	}

	lines := [][]rune{
		[]rune("SELECT 1"),
		[]rune("/* outer /* inner */"),
		[]rune("GO"),
		[]rune("*/ SELECT 2"),
		[]rune("SELECT 3"),
	}
	if got, want := highlightLineWords(t, lines, 2), []string{"GO"}; !slices.Equal(got, want) {
		t.Errorf("line 2: runs = %q, want the whole line as one comment run %q", got, want)
	}
	hl := Highlighter(&theme.Default)
	doc := docOf(lines)
	if runs := hl(doc, 2); len(runs) != 1 || runs[0] != (editor.ColorRun{Start: 0, Len: 2, Style: hl(doc, 1)[0].Style}) {
		t.Errorf("line 2 runs = %v, want one comment-styled run over the whole line", runs)
	}
	if got, want := highlightLineWords(t, lines, 3), []string{"*/", "SELECT", "2"}; !slices.Equal(got, want) {
		t.Errorf("line 3: runs = %q, want %q — the outer comment closes here", got, want)
	}
	if got, want := highlightLineWords(t, lines, 4), []string{"SELECT", "3"}; !slices.Equal(got, want) {
		t.Errorf("line 4: runs = %q, want %q", got, want)
	}
}

// TestSQLHighlighterUnterminatedBlockCommentDoesNotHang guards the same
// class of bug as the @/# test above: an unterminated /* (the old
// blockCommentEnd returning -1 forever) must not spin — every line after it is treated as
// fully inside the comment.
func TestSQLHighlighterUnterminatedBlockCommentDoesNotHang(t *testing.T) {
	lines := [][]rune{
		[]rune("SELECT 1 /* never closed"),
		[]rune("SELECT 2"),
	}
	highlightLineWords(t, lines, 0)
	highlightLineWords(t, lines, 1)
}

// memoCorpus is the document the memoization differential tests below run
// over: every shape whose highlighting depends on carried-over block-comment
// state, plus the ones that deliberately don't (a /* inside a string or after
// a --, which this highlighter documents itself as not tracking — the point
// is that both code paths agree, not that either is clever about it).
var memoCorpus = [][]rune{
	[]rune("SELECT 1"),
	[]rune("SELECT /* closed on this line */ 2"),
	[]rune("SELECT /* opens here"),
	[]rune("still inside the comment"),
	[]rune(""),
	[]rune("*/ SELECT 3"),
	[]rune("SELECT 4 -- line comment with /* inside it"),
	[]rune("SELECT '/* in a string literal */' AS s"),
	[]rune("*/ closes then /* reopens"),
	[]rune("SELECT 5"),
	[]rune("/**/ SELECT 6 /**/"),
	[]rune("/* a */ /* b */ /* c"),
	[]rune("*/"),
	[]rune("SELECT @@ROWCOUNT, #tmp.x FROM #tmp"),
	[]rune("SELECT 7 /* trailing, never closed"),
	[]rune("dangling"),
}

// reference highlights one line with no cache to reuse: docOf builds a fresh
// Document, whose empty line-state cache replays every line before idx, so this
// is the cached implementation's own uncached answer rather than a second copy
// of it maintained alongside.
func reference(lines [][]rune, idx int) []editor.ColorRun {
	return Highlighter(&theme.Default)(docOf(lines), idx)
}

func sameRuns(a, b []editor.ColorRun) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestSQLHighlighterMemoMatchesFullReplayInDrawOrder is the equivalence test
// for the block-comment memo: one long-lived closure walked in Draw's own
// strictly-increasing order — where every row but the first takes the O(1)
// path — must colour every line exactly as the full replay does.
func TestSQLHighlighterMemoMatchesFullReplayInDrawOrder(t *testing.T) {
	hl := Highlighter(&theme.Default)
	doc := docOf(memoCorpus)
	for idx := range memoCorpus {
		got := hl(doc, idx)
		want := reference(memoCorpus, idx)
		if !sameRuns(got, want) {
			t.Errorf("line %d (%q): memoized = %v, full replay = %v",
				idx, string(memoCorpus[idx]), got, want)
		}
	}
}

// TestSQLHighlighterMemoMatchesFullReplayOnJumps covers the access orders a
// real Draw pass produces that aren't a simple walk: restarting at the top
// (a redraw after an edit), resuming mid-document (the view scrolled), and
// re-highlighting the same line twice in a row. Each must fall back to the
// replay rather than reusing a state that doesn't belong to idx-1.
func TestSQLHighlighterMemoMatchesFullReplayOnJumps(t *testing.T) {
	orders := map[string][]int{
		"restart at top":                        {0, 1, 2, 3, 0, 1, 2, 3},
		"scrolled forward":                      {0, 1, 2, 8, 9, 10, 11},
		"scrolled backward":                     {10, 11, 12, 2, 3, 4},
		"same line repeated":                    {3, 3, 3, 4, 4},
		"reverse":                               {15, 14, 13, 12, 11, 10},
		"single jump into unterminated comment": {14, 15},
	}
	for name, order := range orders {
		t.Run(name, func(t *testing.T) {
			hl := Highlighter(&theme.Default)
			doc := docOf(memoCorpus)
			for _, idx := range order {
				got := hl(doc, idx)
				want := reference(memoCorpus, idx)
				if !sameRuns(got, want) {
					t.Errorf("line %d (%q): memoized = %v, full replay = %v",
						idx, string(memoCorpus[idx]), got, want)
				}
			}
		})
	}
}

// TestSQLHighlighterMemoSurvivesDocumentReplacement pins the SetText case the
// memo's correctness argument rests on: Editor.SetText resets scrollRow to 0,
// so the next pass starts at line 0 — where no line can already be inside a
// block comment — and the state left over from the previous document is never
// consulted. Highlighting a document that ends mid-comment and then starting a
// different one at line 0 must not colour that new line 0 as a comment.
func TestSQLHighlighterMemoSurvivesDocumentReplacement(t *testing.T) {
	hl := Highlighter(&theme.Default)
	for idx := range memoCorpus {
		hl(docOf(memoCorpus), idx)
	}
	replacement := [][]rune{
		[]rune("SELECT 1"),
		[]rune("SELECT 2"),
	}
	for idx := range replacement {
		got := hl(docOf(replacement), idx)
		want := reference(replacement, idx)
		if !sameRuns(got, want) {
			t.Errorf("replacement line %d: memoized = %v, full replay = %v", idx, got, want)
		}
	}
}

// A "/*" inside a "--" line comment or a string literal used to poison every
// line after it: the per-line comment scan counted it regardless of context, so
// the scan stayed "inside a comment" for the rest of the document and coloured
// the following lines as comment text.
func TestSQLHighlighterIgnoresBlockCommentOpenerInsideCommentsAndStrings(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		idx   int
		want  []string
	}{
		{
			name: "opener inside a line comment",
			lines: []string{
				"SELECT 4 -- line comment with /* inside it",
				"SELECT '/* in a string literal */' AS s",
			},
			idx:  1,
			want: []string{"SELECT", "'/* in a string literal */'", "AS"},
		},
		{
			name: "opener inside a string literal",
			lines: []string{
				"SELECT '/*' AS s",
				"SELECT 5 FROM dbo.T",
			},
			idx:  1,
			want: []string{"SELECT", "5", "FROM"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lines := make([][]rune, len(tc.lines))
			for i, l := range tc.lines {
				lines[i] = []rune(l)
			}
			got := highlightLineWords(t, lines, tc.idx)
			if strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Errorf("runs on %q = %q, want %q", tc.lines[tc.idx], got, tc.want)
			}
		})
	}
}

// The inverse: a genuinely open block comment must still swallow the lines
// under it, and a "*/" after what looks like a string literal's opening quote
// still closes it — quotes carry no meaning inside a comment.
func TestSQLHighlighterRealBlockCommentStillSwallowsFollowingLines(t *testing.T) {
	lines := [][]rune{
		[]rune("SELECT 1 /* opened here"),
		[]rune("SELECT 2 FROM dbo.T"),
		[]rune("'*/ SELECT 3"),
		[]rune("SELECT 4 FROM dbo.U"),
	}
	if got := highlightLineWords(t, lines, 1); len(got) != 1 || got[0] != "SELECT 2 FROM dbo.T" {
		t.Errorf("runs on line 1 = %q, want the whole line as one comment run", got)
	}
	if got := highlightLineWords(t, lines, 2); strings.Join(got, "|") != "'*/|SELECT|3" {
		t.Errorf("runs on line 2 = %q, want the comment to close at */", got)
	}
	if got := highlightLineWords(t, lines, 3); strings.Join(got, "|") != "SELECT|4|FROM" {
		t.Errorf("runs on line 3 = %q, want the comment to have closed on line 2", got)
	}
}

// The highlighter lexes what the executor and Ctrl+Enter lex. A keyword inside
// a [bracketed] or "quoted" identifier is a name, not a keyword; a "/*" inside
// one opens no comment; and a literal or identifier left open at the end of a
// line carries onto the next, as it does for the server. Before sqltext.Next,
// "[a/*b]" commented out the rest of the document, and a string ended at its
// line's end.
func TestSQLHighlighterLexesQuotedIdentifiersAndCarriesLiterals(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		idx   int
		want  []string
	}{
		{"keyword in brackets", []string{"SELECT [select], [from] FROM t"}, 0, []string{"SELECT", "FROM"}},
		{"keyword in double quotes", []string{`SELECT "order" FROM t`}, 0, []string{"SELECT", "FROM"}},
		{"QUALIFY in brackets", []string{"SELECT [QUALIFY] FROM t QUALIFY rn = 1"}, 0, []string{"SELECT", "FROM", "QUALIFY", "1"}},
		{"comment opener in brackets", []string{"SELECT [a/*b] FROM t", "SELECT 1"}, 1, []string{"SELECT", "1"}},
		{"comment opener in double quotes", []string{`SELECT "a/*b" FROM t`, "SELECT 1"}, 1, []string{"SELECT", "1"}},
		{"doubled bracket stays inside", []string{"SELECT [a]]select] FROM t"}, 0, []string{"SELECT", "FROM"}},
		{"string carried over", []string{"SELECT 'one", "SELECT two'", "SELECT 3"}, 1, []string{"SELECT two'"}},
		{"after a carried string", []string{"SELECT 'one", "SELECT two'", "SELECT 3"}, 2, []string{"SELECT", "3"}},
		{"bracket carried over", []string{"SELECT [one", "select two] FROM t"}, 1, []string{"FROM"}},
		{"line comment ends with its line", []string{"SELECT 1 -- x", "SELECT 2"}, 1, []string{"SELECT", "2"}},
		{"number with a decimal point", []string{"SELECT 1.5"}, 0, []string{"SELECT", "1.5"}},
		{"keyword case folded", []string{"select @@rowcount from t"}, 0, []string{"select", "@@rowcount", "from"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lines := make([][]rune, len(tc.lines))
			for i, l := range tc.lines {
				lines[i] = []rune(l)
			}
			got := highlightLineWords(t, lines, tc.idx)
			if strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Errorf("runs on %q = %q, want %q", tc.lines[tc.idx], got, tc.want)
			}
		})
	}
}

// TestSQLKeywordsFitTheFoldBuffer: isSQLKeyword rejects any word longer than
// its stack buffer, so a keyword that outgrew it would silently stop being
// coloured.
func TestSQLKeywordsFitTheFoldBuffer(t *testing.T) {
	for kw := range sqlKeywords {
		if len(kw) > maxSQLKeywordLen {
			t.Errorf("keyword %q is %d bytes, over maxSQLKeywordLen (%d)", kw, len(kw), maxSQLKeywordLen)
		}
		if !isSQLKeyword([]rune(strings.ToLower(kw))) {
			t.Errorf("isSQLKeyword(%q) = false", strings.ToLower(kw))
		}
	}
}

// Colouring a line allocates its run slice and nothing per word.
func TestSQLHighlighterDoesNotAllocatePerWord(t *testing.T) {
	hl := Highlighter(&theme.Default)
	doc := docOf([][]rune{[]rune("SELECT a, b, c FROM dbo.T WHERE x = 1 AND y IN (SELECT z FROM u) ORDER BY a DESC")})
	hl(doc, 0) // warm the line-state cache
	if n := testing.AllocsPerRun(100, func() { hl(doc, 0) }); n > 2 {
		t.Errorf("Highlighter allocated %v times per line, want at most 2 (the run slice and its growth)", n)
	}
}

// A theme switch must recolour an editor already open: the highlighter is
// handed the live palette and must read it per call, not once at construction.
// (controls' TestHighlightersFollowAPaletteSwitch covers the XML and JSON ones.)
func TestHighlighterFollowsAPaletteSwitch(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)

	h := Highlighter(theme.Active())
	doc := docOf([][]rune{[]rune("select 1")})
	theme.SetPalette(theme.Default)
	if before := h(doc, 0); len(before) == 0 {
		t.Fatal("no runs for \"select 1\"")
	}
	theme.SetPalette(theme.Light)
	after := h(doc, 0)
	if len(after) == 0 {
		t.Fatal("no runs for \"select 1\" after the switch")
	}
	if bg := after[0].Style.GetBackground(); bg != theme.Light.EditorBg {
		t.Errorf("after switching to Light the first run's background is %v, want %v", bg, theme.Light.EditorBg)
	}
}

// runStyleAt is the style of the run covering rune col of line, under hl, and
// whether any run covers it.
func runStyleAt(hl editor.Highlighter, line string, col int) (tcell.Style, bool) {
	var st tcell.Style
	found := false
	for _, r := range hl(docOf([][]rune{[]rune(line)}), 0) {
		if col >= r.Start && col < r.Start+r.Len {
			st, found = r.Style, true
		}
	}
	return st, found
}

// Classic colours as SSMS does: the DBCC command name after DBCC teal
// (EditorBuiltin), punctuation and logical operator words grey
// (EditorOperator, regular weight). Default, whose palette sets both roles to
// Text, colours none of them, as before.
func TestSQLHighlighterOperatorAndDBCCCommandRoles(t *testing.T) {
	const line = "DBCC /* c */ CHECKDB(N'x'); SELECT checkdb WHERE a = 1 AND b IS NULL"
	at := func(word string, nth int) int {
		i := -1
		for range nth + 1 {
			i += 1 + strings.Index(line[i+1:], word)
		}
		return i
	}
	classic := Highlighter(&theme.Classic)
	op := theme.On(theme.Classic.EditorBg, theme.Classic.EditorOperator)
	cases := []struct {
		name string
		col  int
		want tcell.Style
	}{
		{"DBCC command after DBCC and a comment", at("CHECKDB", 0), theme.On(theme.Classic.EditorBg, theme.Classic.EditorBuiltin)},
		{"opening parenthesis", at("(", 0), op},
		{"semicolon", at(";", 0), op},
		{"equals", at("=", 0), op},
		{"AND", at("AND", 0), op},
		{"NULL", at("NULL", 0), op},
	}
	for _, tc := range cases {
		if got, ok := runStyleAt(classic, line, tc.col); !ok || got != tc.want {
			t.Errorf("Classic %s: style = %v (run %v), want %v", tc.name, got, ok, tc.want)
		}
	}
	if _, ok := runStyleAt(classic, line, at("checkdb", 0)); ok {
		t.Error("Classic: checkdb not after DBCC is coloured, want plain text")
	}
	if got, _ := runStyleAt(classic, line, at("SELECT", 0)); got.GetForeground() != theme.Classic.EditorKeyword {
		t.Errorf("Classic SELECT foreground = %v, want the keyword colour", got.GetForeground())
	}

	def := Highlighter(&theme.Default)
	for _, col := range []int{at("CHECKDB", 0), at("(", 0), at(";", 0), at("=", 0)} {
		if st, ok := runStyleAt(def, line, col); ok {
			t.Errorf("Default colours %q at %d (%v), want plain text as before", line[col:col+1], col, st)
		}
	}
	kw := theme.On(theme.Default.EditorBg, theme.Default.EditorKeyword).Bold(true)
	for _, word := range []string{"AND", "NULL"} {
		if got, ok := runStyleAt(def, line, at(word, 0)); !ok || got != kw {
			t.Errorf("Default %s style = %v, want the bold keyword style as before", word, got)
		}
	}
}

// Classic colours built-in and @@ functions magenta (EditorSystemFunction) and
// a reserved word that is also a function (CONVERT) as a keyword; Default,
// whose EditorSystemFunction is its keyword colour, keeps the bold keyword.
func TestSQLHighlighterSystemFunctionRole(t *testing.T) {
	const line = "SELECT GETDATE(), @@SPID, CONVERT(int, 1)"
	at := func(w string) int { return strings.Index(line, w) }
	classic := Highlighter(&theme.Classic)
	fn := theme.On(theme.Classic.EditorBg, theme.Classic.EditorSystemFunction).Bold(!theme.Classic.EditorKeywordPlain)
	for _, w := range []string{"GETDATE", "@@SPID"} {
		if got, ok := runStyleAt(classic, line, at(w)); !ok || got != fn {
			t.Errorf("Classic %s style = %v, want the system-function style", w, got)
		}
	}
	if got, _ := runStyleAt(classic, line, at("CONVERT")); got.GetForeground() != theme.Classic.EditorKeyword {
		t.Errorf("Classic CONVERT foreground = %v, want the keyword colour", got.GetForeground())
	}
	kw := theme.On(theme.Default.EditorBg, theme.Default.EditorKeyword).Bold(true)
	def := Highlighter(&theme.Default)
	for _, w := range []string{"GETDATE", "@@SPID", "CONVERT"} {
		if got, ok := runStyleAt(def, line, at(w)); !ok || got != kw {
			t.Errorf("Default %s style = %v, want the bold keyword style as before", w, got)
		}
	}
}

// Every theme colours system catalog objects green, as SSMS: the
// schema, the dot and the object name of sys.* and INFORMATION_SCHEMA.*, never a
// user schema. A palette whose EditorSystemObject is Text leaves them plain.
func TestSQLHighlighterSystemObjects(t *testing.T) {
	const line = "SELECT * FROM sys.all_columns JOIN INFORMATION_SCHEMA.TABLES ON dbo.t.x = sys"
	for name, p := range map[string]*theme.Palette{
		"Classic": &theme.Classic, "Dark": &theme.Default, "Light": &theme.Light,
		"MC": &theme.MC, "MCRetro": &theme.MCRetro, "Norton": &theme.Norton,
	} {
		hl := Highlighter(p)
		green := theme.On(p.EditorBg, p.EditorSystemObject)
		for _, col := range []int{
			strings.Index(line, "sys."), strings.Index(line, ".all_columns"), strings.Index(line, "all_columns"),
			strings.Index(line, "INFORMATION_SCHEMA"), strings.Index(line, "TABLES"),
		} {
			if got, ok := runStyleAt(hl, line, col); !ok || got != green {
				t.Errorf("%s %q: style = %v (run %v), want system-object green", name, line[col:], got, ok)
			}
		}
		for _, col := range []int{strings.Index(line, "dbo"), strings.Index(line, "t.x") + 2, strings.LastIndex(line, "sys")} {
			if got, ok := runStyleAt(hl, line, col); ok && got == green {
				t.Errorf("%s %q is system-object green, want not", name, line[col:])
			}
		}
	}
	plain := theme.Default
	plain.EditorSystemObject = plain.Text
	if st, ok := runStyleAt(Highlighter(&plain), line, strings.Index(line, "all_columns")); ok {
		t.Errorf("a palette without a system-object colour styles one (%v), want plain text", st)
	}
}

// Classic colours system stored procedures maroon, as SSMS, also after sys.;
// a user procedure after EXEC stays plain text.
func TestSQLHighlighterSystemProcs(t *testing.T) {
	const line = "EXEC sp_who2; EXEC sys.sp_executesql N'x'; EXEC dbo.usp_load; exec XP_CMDSHELL 'dir'"
	classic := Highlighter(&theme.Classic)
	maroon := theme.On(theme.Classic.EditorBg, theme.Classic.EditorStoredProc)
	for _, w := range []string{"sp_who2", "sp_executesql", "XP_CMDSHELL"} {
		if got, ok := runStyleAt(classic, line, strings.Index(line, w)); !ok || got != maroon {
			t.Errorf("Classic %s: style = %v (run %v), want maroon", w, got, ok)
		}
	}
	if got, ok := runStyleAt(classic, line, strings.Index(line, "usp_load")); ok && got == maroon {
		t.Error("Classic colours a user procedure maroon")
	}
	if st, ok := runStyleAt(Highlighter(&theme.Default), line, strings.Index(line, "sp_who2")); ok {
		t.Errorf("Default colours a system procedure (%v), want plain text as before", st)
	}
}

// A line break between DBCC and its command, or after "sys.", is white space
// like any other; a statement's end or another word is not.
func TestSQLHighlighterWordPairsCrossLineBreaks(t *testing.T) {
	var lines [][]rune
	for _, l := range []string{"DBCC -- c", "", "CHECKDB;", "SELECT * FROM sys.", "  objects", "CHECKDB objects"} {
		lines = append(lines, []rune(l))
	}
	doc := docOf(lines)
	bg := theme.Classic.EditorBg
	hl := Highlighter(&theme.Classic)
	styleAt := func(row, col int) (tcell.Style, bool) {
		for _, r := range hl(doc, row) {
			if col >= r.Start && col < r.Start+r.Len {
				return r.Style, true
			}
		}
		return tcell.Style{}, false
	}
	if got, _ := styleAt(2, 0); got != theme.On(bg, theme.Classic.EditorBuiltin) {
		t.Errorf("CHECKDB two lines under DBCC: style %v, want the DBCC command's", got)
	}
	if got, _ := styleAt(4, 2); got != theme.On(bg, theme.Classic.EditorSystemObject) {
		t.Errorf("objects under sys.: style %v, want the system object's", got)
	}
	for _, col := range []int{0, 8} {
		if got, ok := styleAt(5, col); ok {
			t.Errorf("column %d of the last line: style %v, want plain text", col, got)
		}
	}
}
