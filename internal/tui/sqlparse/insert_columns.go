package sqlparse

import (
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
)

// InsertColumns is the INSERT whose column list holds the cursor.
type InsertColumns struct {
	// Target is the table's dotted name, "" for an omitted part ("db..t").
	Target []string
	// Listed holds the columns already named, on either side of the cursor.
	Listed []string
}

// InsertColumnsAt returns the INSERT in whose column list a name starts at
// offset at: "INSERT [TOP (n) [PERCENT]] [INTO] target [WITH (hints)] ( a, b,".
// tokens is the statement up to at, and upTo the end of the name being typed.
//
// It parses the list strictly, so a VALUES row, a parenthesised SELECT and a
// MERGE's INSERT, which names no target, are none.
func InsertColumnsAt(buf []rune, tokens []Token, at, upTo int) (ins InsertColumns, ok bool) {
	start := -1
	for _, t := range tokens {
		if isKeyword(t, "INSERT") && t.Start < at {
			start = t.Start + len("INSERT")
		}
	}
	if start < 0 {
		return ins, false
	}
	r := newCallReader(buf, start, at)
	if r.word("TOP") {
		r.next()
		if !r.group() {
			return ins, false
		}
		if r.word("PERCENT") {
			r.next()
		}
	}
	if r.word("INTO") {
		r.next()
	}
	if r.variable() {
		ins.Target = []string{r.text()}
		r.next()
	} else if ins.Target = r.name(); ins.Target == nil {
		return ins, false
	}
	if r.word("WITH") {
		r.next()
		if !r.group() {
			return ins, false
		}
	}
	if !r.punct('(') {
		return ins, false
	}
	for r.next(); r.tok.Kind != sqltext.KindEnd; r.next() {
		name, ok := r.column()
		if !ok || !r.punct(',') {
			return ins, false
		}
		ins.Listed = append(ins.Listed, name)
	}

	r = newCallReader(buf, upTo, len(buf))
	for {
		if name, ok := r.column(); ok {
			ins.Listed = append(ins.Listed, name)
		}
		if !r.punct(',') {
			return ins, true
		}
		r.next()
	}
}

func (r *callReader) word(text string) bool {
	return r.tok.Kind == sqltext.KindWord && strings.EqualFold(r.text(), text)
}

// group skips a parenthesised group, reporting false when none starts here or
// it is not closed.
func (r *callReader) group() bool {
	depth := 0
	for r.tok.Kind != sqltext.KindEnd {
		switch {
		case r.punct('('):
			depth++
		case r.punct(')'):
			depth--
		}
		if depth == 0 && !r.punct(')') {
			return false
		}
		r.next()
		if depth == 0 {
			return true
		}
	}
	return false
}

// column reads one bare or quoted column name.
func (r *callReader) column() (string, bool) {
	if r.tok.Kind == sqltext.KindWord {
		if _, keyword := sqlKeywordCanonical(r.buf, r.tok.Start, r.tok.End); keyword {
			return "", false
		}
	}
	name := r.name()
	if len(name) != 1 {
		return "", false
	}
	return name[0], true
}
