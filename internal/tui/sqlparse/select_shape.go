package sqlparse

import (
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
)

// ---------------------------------------------------------------------------
// Certain select lists
//
// The token stream drops literals and operators, so "x = a", "x a" and "'s' a"
// all classify alike. Offering a name read that way is a tolerable guess;
// writing a whole column list from it is not. The checks here go back to the
// text to tell whether a select list produces exactly the names Query.Select
// says.
// ---------------------------------------------------------------------------

// selectSpan is one select-list entry and the text it covers, delimiters
// excluded. named is false for one Query.Select leaves out; end is -1 when the
// tokens stop inside it.
type selectSpan struct {
	item       SelectItem
	named      bool
	start, end int
}

// StarAt returns the "*" or "q.*" select item whose '*' is at offset off: where
// its text starts, and its qualifier. ok is false for a '*' that is anything
// else (a product, COUNT(*)) or that something precedes or renames.
func (q *Query) StarAt(buf []rune, off int) (start int, qualifier string, ok bool) {
	if off < 0 || off >= len(buf) || buf[off] != '*' {
		return 0, "", false
	}
	for _, s := range q.spans {
		if !s.named || !s.item.Star || s.item.Alias != "" || len(s.item.StarMods) > 0 || off < s.start || s.end >= 0 && off >= s.end {
			continue
		}
		toks := spanTokens(buf, s.start, off+1)
		if starShape(buf, toks) && toks[len(toks)-1].Start == off {
			return toks[0].Start, s.item.StarQual, true
		}
	}
	return 0, "", false
}

// NamesCertain reports whether Select holds every column of q's select list
// under the name the server gives it. A query with no select list has none.
func (q *Query) NamesCertain(buf []rune) bool {
	for _, s := range q.spans {
		if !s.named || s.end < s.start || s.end > len(buf) || !certainName(buf, spanTokens(buf, s.start, s.end)) {
			return false
		}
	}
	return len(q.spans) > 0
}

// certainName reports whether toks, one select item, is a star, a plain column
// or an expression with a trailing alias. "alias = expression" is not: it reads
// as the expression's last name.
func certainName(buf []rune, toks []sqltext.Token) bool {
	if starShape(buf, toks) {
		return true
	}
	n := len(toks)
	if n == 0 || !isName(buf, toks[n-1]) {
		return false
	}
	if n == 1 {
		return true
	}
	switch prev := toks[n-2]; prev.Kind {
	case sqltext.KindPunct:
		if buf[prev.Start] == ')' {
			return true
		}
		return n == 3 && buf[prev.Start] == '.' && isName(buf, toks[0])
	case sqltext.KindWord:
		// COLLATE's operand is no alias.
		return !strings.EqualFold(string(buf[prev.Start:prev.End]), "COLLATE")
	}
	return true
}

func starShape(buf []rune, toks []sqltext.Token) bool {
	punct := func(i int, c rune) bool { return toks[i].Kind == sqltext.KindPunct && buf[toks[i].Start] == c }
	switch len(toks) {
	case 1:
		return punct(0, '*')
	case 3:
		return isName(buf, toks[0]) && punct(1, '.') && punct(2, '*')
	}
	return false
}

func isName(buf []rune, t sqltext.Token) bool {
	return t.Kind == sqltext.KindQuotedIdent || t.Kind == sqltext.KindWord && buf[t.Start] != '@'
}

// spanTokens lexes buf[from:to] without its comments and newlines.
func spanTokens(buf []rune, from, to int) []sqltext.Token {
	var toks []sqltext.Token
	for r := newCallReader(buf, from, to); r.tok.Kind != sqltext.KindEnd; r.next() {
		toks = append(toks, r.tok)
	}
	return toks
}
