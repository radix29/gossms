package dataload

import (
	"fmt"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/cli/safety"
	"github.com/radix29/gossms/internal/cli/spec"
	"github.com/radix29/gossms/internal/sqltext"
)

// select.go composes the SELECT an export runs, for the command line's data
// commands and the TUI's Export Data alike.

// Fragments are a search condition and an ORDER BY list as typed, "" for none.
// The caller checks that each closes what it opens (OpenToken) and that the
// SELECT made of them is still one read (NotOneRead).
type Fragments struct{ Where, OrderBy string }

// Compose is the clauses after FROM: WHERE (<where>\n) and ORDER BY
// <order-by>\n. Each fragment ends at a line break, so a trailing -- comment
// ends there and cannot swallow what follows (D9).
func (f Fragments) Compose() string {
	var b strings.Builder
	if f.Where != "" {
		b.WriteString("\nWHERE (" + f.Where + "\n)")
	}
	if f.OrderBy != "" {
		b.WriteString("\nORDER BY " + f.OrderBy + "\n")
	}
	return b.String()
}

// SelectList is the SELECT list: every column (*), or the columns named,
// each bracketed.
func SelectList(cols []string) string {
	if len(cols) == 0 {
		return "*"
	}
	return strings.Join(slicex.Map(cols, gosmo.QuoteName), ", ")
}

// SelectStatement is an export's SELECT of object, a name as T-SQL writes it.
func SelectStatement(cols []string, object string, f Fragments) string {
	return "SELECT " + SelectList(cols) + "\nFROM " + object + f.Compose()
}

// OpenToken names what s leaves open at its end — a string, a quoted name, a
// block comment — or "". Spliced into a statement, an open one would swallow
// the rest of it (D9).
func OpenToken(s string) string {
	buf := []rune(s)
	st := sqltext.State{}
	for i := 0; i < len(buf); {
		var t sqltext.Token
		t, st = sqltext.Next(buf, i, len(buf), st)
		if t.Kind == sqltext.KindEnd {
			break
		}
		i = t.End
	}
	switch st.Mode {
	case sqltext.ModeString:
		return "a string literal"
	case sqltext.ModeBracket, sqltext.ModeQuoted:
		return "a quoted name"
	case sqltext.ModeBlockComment:
		return "a /* comment"
	}
	return ""
}

// NotOneRead is why stmt, a composed SELECT, is not one read statement in one
// batch with no flag and no ';' outside a literal or comment, "" when it is:
// what a fragment spliced in can then add is a condition or an ordering, never
// another statement (D9). sc is stmt's classification.
func NotOneRead(stmt string) (sc *safety.Script, why string) {
	sc = safety.Classify(stmt)
	batches := 0
	for _, b := range sqltext.SplitBatches(stmt) {
		batches += b.Count
	}
	switch {
	case batches != 1:
		why = "a GO line splits it into batches"
	case hasSemicolon(stmt):
		why = "a ';' ends the SELECT early"
	case len(sc.Statements) != 1:
		why = fmt.Sprintf("it holds %d statements", len(sc.Statements))
	case sc.Class != spec.ClassRead || sc.Statements[0].Leader != "SELECT":
		why = "it is not a read"
	case sc.Flags != 0:
		why = "it has " + strings.Join(sc.Flags.Names(), ", ")
	}
	return sc, why
}

// hasSemicolon reports a ';' in s outside literals, quoted names and comments.
func hasSemicolon(s string) bool {
	buf := []rune(s)
	st := sqltext.State{}
	for i := 0; i < len(buf); {
		var t sqltext.Token
		t, st = sqltext.Next(buf, i, len(buf), st)
		if t.Kind == sqltext.KindEnd {
			return false
		}
		if t.Kind == sqltext.KindPunct && buf[t.Start] == ';' {
			return true
		}
		i = t.End
	}
	return false
}
