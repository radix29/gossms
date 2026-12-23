package sqledit

import (
	"strings"
	"testing"

	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/tuikit/controls/editor"
)

// markPairs returns text with the caret '|' removed and what PairAt marks
// there wrapped in «».
func markPairs(t *testing.T, text string) string {
	t.Helper()
	before, after, ok := strings.Cut(text, "|")
	if !ok {
		t.Fatalf("no caret in %q", text)
	}
	e := editor.NewEditor(nil)
	e.SetText(before + after)
	row := strings.Count(before, "\n")
	col := len([]rune(before[strings.LastIndex(before, "\n")+1:]))
	doc := e.Document()
	lines := make([]string, doc.Len())
	spans := PairAt(doc, row, col)
	for i := range lines {
		var sb strings.Builder
		for j, r := range doc.Line(i) {
			for _, s := range spans {
				if s.Row == i && s.Start == j {
					sb.WriteString("«")
				}
			}
			sb.WriteRune(r)
			for _, s := range spans {
				if s.Row == i && s.Start+s.Len-1 == j {
					sb.WriteString("»")
				}
			}
		}
		lines[i] = sb.String()
	}
	return strings.Join(lines, "\n")
}

func TestPairAt(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"before opener", "SELECT |(1)", "SELECT «(»1«)»"},
		{"after opener", "SELECT (|1)", "SELECT «(»1«)»"},
		{"after closer", "SELECT (1)|", "SELECT «(»1«)»"},
		{"before closer", "SELECT (1|)", "SELECT «(»1«)»"},
		{"nested, closer just typed", "f(g(1)|)", "f(g«(»1«)»)"},
		{"nested, opener right", "(|(1))", "(«(»1«)»)"},
		{"across lines", "IN (\n1\n|)", "IN «(»\n1\n«)»"},
		{"not at a token", "SELECT (1|1)", "SELECT (11)"},
		{"unclosed", "SELECT (|1", "SELECT (1"},
		{"stray closer", "SELECT 1)|", "SELECT 1)"},
		{"string, comment and names", "(|')' /* ) */ [)] \")\" -- )\n)", "«(»')' /* ) */ [)] \")\" -- )\n«)»"},
		{"caret in a string", "SELECT '(|)'", "SELECT '()'"},
		{"caret in a comment", "/*\n(|)\n*/", "/*\n()\n*/"},
		{"caret in a name", "SELECT [a(|b)]", "SELECT [a(b)]"},
		{"literal over lines", "(|'\n)\n')", "«(»'\n)\n'«)»"},
		{"not across a statement", "SELECT (|1; SELECT 2)", "SELECT (1; SELECT 2)"},
		{"not across GO", "SELECT (|1\nGO\n)", "SELECT (1\nGO\n)"},
		{"GO in a comment", "(|/*\nGO\n*/)", "«(»/*\nGO\n*/«)»"},
		{"batch after GO", "((\nGO\n(1)|", "((\nGO\n«(»1«)»"},

		{"case", "SELECT CA|SE WHEN 1=1 THEN 2 END", "SELECT «CASE» WHEN 1=1 THEN 2 «END»"},
		{"lower case", "select case when 1=1 then 2 end|", "select «case» when 1=1 then 2 «end»"},
		{"case aliased by a tag word", "BEGIN TRY SELECT CASE WHEN 1=1 THEN 2 END| try END TRY", "BEGIN TRY SELECT «CASE» WHEN 1=1 THEN 2 «END» try END TRY"},
		{"case in a block", "BEGIN| SELECT CASE WHEN 1=1 THEN 2 END END", "«BEGIN» SELECT CASE WHEN 1=1 THEN 2 END «END»"},
		{"nested blocks", "BEGIN\nBEGIN\nEND\n|END", "«BEGIN»\nBEGIN\nEND\n«END»"},
		{"paren next to a keyword", "(|CASE WHEN 1=1 THEN 2 END)", "(«CASE» WHEN 1=1 THEN 2 «END»)"},
		{"unclosed case ends with its parens", "BEGIN SELECT (CASE WHEN 1=1) E|ND", "«BEGIN» SELECT (CASE WHEN 1=1) «END»"},
		{"unclosed case ends at ;", "BEGIN SELECT CASE; E|ND", "«BEGIN» SELECT CASE; «END»"},
		{"opener left beats closer right", "SELECT (CASE|)", "SELECT (CASE)"},
		{"unclosed case", "BEGIN SELECT CASE|; END", "BEGIN SELECT CASE; END"},
		{"transaction", "BEGIN TRAN; BEGIN SELECT 1 END| COMMIT", "BEGIN TRAN; «BEGIN» SELECT 1 «END» COMMIT"},
		{"caret on a transaction", "BEGIN| TRANSACTION; END", "BEGIN TRANSACTION; END"},
		{"transaction word on the next line", "BEGIN|\n-- c\nTRAN\nEND", "BEGIN\n-- c\nTRAN\nEND"},
		{"dialog and conversation", "BEGIN| BEGIN DIALOG @h; END CONVERSATION @h; END", "«BEGIN» BEGIN DIALOG @h; END CONVERSATION @h; «END»"},
		{"caret on END CONVERSATION", "BEGIN END| CONVERSATION @h END", "BEGIN END CONVERSATION @h END"},
		{"try", "BEGIN| TRY BEGIN SELECT 1 END END TRY BEGIN CATCH END CATCH", "«BEGIN» TRY BEGIN SELECT 1 END «END» TRY BEGIN CATCH END CATCH"},
		{"catch", "BEGIN TRY END TRY BEGIN CATCH E|ND CATCH", "BEGIN TRY END TRY «BEGIN» CATCH «END» CATCH"},
		{"END TRY past an unfinished block", "BEGIN TRY BEGIN SELECT 1 END| TRY", "«BEGIN» TRY BEGIN SELECT 1 «END» TRY"},
		{"plain END does not close a TRY", "BEGIN BEGIN TRY END|", "BEGIN BEGIN TRY END"},
		{"atomic", "BEGIN| ATOMIC WITH (LANGUAGE = N'x') END", "«BEGIN» ATOMIC WITH (LANGUAGE = N'x') «END»"},
		{"part of a word", "SELECT end|_date, @case", "SELECT end_date, @case"},
		{"quoted keyword", "BEGIN SELECT [END] END|", "«BEGIN» SELECT [END] «END»"},
		{"dotted name", "BEGIN SELECT t.end END|", "«BEGIN» SELECT t.end «END»"},
		{"wide runes", "SELECT N'日本' + (1)|", "SELECT N'日本' + «(»1«)»"},
	} {
		if got := markPairs(t, c.in); got != c.want {
			t.Errorf("%s: %q\n got %q\nwant %q", c.name, c.in, got, c.want)
		}
	}
}

// FuzzPairAt checks that pairing is mutual — the partner's partner is the token
// itself — and that only real tokens of opposite sense pair.
func FuzzPairAt(f *testing.F) {
	for _, s := range []string{
		"BEGIN TRY SELECT (CASE WHEN 1=1 THEN (2) END) END TRY\nBEGIN CATCH END CATCH",
		"BEGIN BEGIN TRAN; END CONVERSATION @h; END\nGO\n)(",
		"((CASE) END /* ( */ ')' [END] ; BEGIN END TRY",
		"BEGIN TRY BEGIN CASE ( BEGIN END ) END END TRY",
		"a.END.CASE (\nGO 5\n) BEGIN\n--x\nTRAN END",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if len(text) > 400 {
			return
		}
		e := editor.NewEditor(nil)
		e.SetText(text)
		doc := e.Document()
		kind := func(s editor.PairSpan) pairKind {
			return pairKindOf(doc.Line(s.Row), firstToken(doc.Line(s.Row), s.Start))
		}
		for row := range doc.Len() {
			for col := range len(doc.Line(row)) + 1 {
				spans := PairAt(doc, row, col)
				if spans == nil {
					continue
				}
				at, partner := spans[0], spans[1]
				if at.Row != row || col < at.Start || col > at.Start+at.Len {
					t.Fatalf("%q at %d,%d: caret does not touch %v", text, row, col, at)
				}
				if kind(at).closer() == kind(partner).closer() {
					t.Fatalf("%q at %d,%d: %v and %v are both openers or both closers", text, row, col, at, partner)
				}
				if back, ok := partnerOf(doc, partner); !ok || back != at {
					t.Fatalf("%q: %v pairs with %v, which pairs with %v (%v)", text, at, partner, back, ok)
				}
			}
		}
	})
}

func firstToken(line []rune, from int) sqltext.Token {
	t, _ := sqltext.Next(line, from, len(line), sqltext.State{})
	return t
}

// The worst case, a block spanning a whole 20,000-line batch, runs in a Draw.
func BenchmarkPairAt20k(b *testing.B) {
	e := editor.NewEditor(nil)
	e.SetText("BEGIN\n" + strings.Repeat("SELECT (a + 1) AS b, CASE WHEN c = 'x' THEN 1 END FROM dbo.t;\n", 20000) + "END")
	doc := e.Document()
	for b.Loop() {
		if PairAt(doc, doc.Len()-1, 0) == nil {
			b.Fatal("no pair")
		}
	}
}
