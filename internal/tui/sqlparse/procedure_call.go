package sqlparse

import (
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
)

// ProcedureCall is the call whose next argument starts at the cursor.
type ProcedureCall struct {
	// Name is the procedure's dotted name, "" for an omitted part ("db..p").
	Name []string
	// Positional counts the arguments before the cursor passed without a name.
	Positional int
	// Before counts every argument before the cursor, named or not.
	Before int
	// Named holds the @names already given a value, on either side of the cursor.
	Named []string
	// NamedOnly reports a named argument before the cursor: the server takes
	// no positional one after it (Msg 119).
	NamedOnly bool
	// Assigned reports that an '=' already follows the cursor.
	Assigned bool
}

// ProcedureCallAt returns the call an argument starting at offset at belongs
// to: "EXEC [@rc =] name args", or the EXEC-less call a batch may open with.
// tokens is the cursor's batch up to at, and upTo the cursor, the end of what
// is typed of the argument.
//
// It parses the call strictly, so anything that is not one argument list from
// the name to at (a later statement, an argument's value, EXEC ('...'),
// EXEC @proc) is no call. Nor is a position with a positional argument after
// it, which could not follow a name.
func ProcedureCallAt(buf []rune, tokens []Token, at, upTo int) (call ProcedureCall, ok bool) {
	if len(tokens) == 0 {
		return call, false
	}
	start := tokens[0].Start
	for i := len(tokens) - 1; i >= 0; i-- {
		if isWord(tokens[i], "EXEC", "EXECUTE") {
			start = tokens[i].Start + len([]rune(tokens[i].Text))
			break
		}
	}
	r := newCallReader(buf, start, at)
	if r.variable() {
		r.next()
		if !r.punct('=') {
			return call, false
		}
		r.next()
	}
	if call.Name = r.name(); call.Name == nil || r.end == at {
		return call, false
	}
	for r.tok.Kind != sqltext.KindEnd {
		name, ok := r.argument()
		if !ok || !r.punct(',') {
			return call, false
		}
		if name == "" {
			call.Positional++
		} else {
			call.Named = append(call.Named, name)
			call.NamedOnly = true
		}
		r.next()
	}
	call.Before = call.Positional + len(call.Named)

	r = newCallReader(buf, upTo, len(buf))
	switch {
	case r.punct('='):
		call.Assigned = true
		r.next()
		if !r.value() {
			return call, true
		}
	case r.variable():
		// The argument the cursor is in front of, its comma not typed yet.
		name, ok := r.argument()
		if !ok || name == "" {
			return call, true
		}
		call.Named = append(call.Named, name)
	default:
		r.output()
	}
	for r.punct(',') {
		r.next()
		name, ok := r.argument()
		if !ok {
			break
		}
		if name == "" {
			return call, false
		}
		call.Named = append(call.Named, name)
	}
	return call, true
}

// callReader walks a procedure call's tokens, comments and newlines skipped.
// It reads sqltext's tokens, not this package's: those drop '=' and literals.
type callReader struct {
	buf   []rune
	limit int
	tok   sqltext.Token
	end   int // the end of the token before tok
}

func newCallReader(buf []rune, from, limit int) *callReader {
	r := &callReader{buf: buf, limit: limit, tok: sqltext.Token{End: from}}
	r.next()
	return r
}

func (r *callReader) next() {
	r.end = r.tok.End
	for i := r.end; ; i = r.tok.End {
		r.tok, _ = sqltext.Next(r.buf, i, r.limit, sqltext.State{})
		if r.tok.Kind != sqltext.KindComment && r.tok.Kind != sqltext.KindNewline {
			return
		}
	}
}

func (r *callReader) text() string { return string(r.buf[r.tok.Start:r.tok.End]) }

func (r *callReader) punct(c rune) bool {
	return r.tok.Kind == sqltext.KindPunct && r.buf[r.tok.Start] == c
}

func (r *callReader) variable() bool {
	return r.tok.Kind == sqltext.KindWord && r.buf[r.tok.Start] == '@'
}

// bareWord reports a word that is no variable and starts no statement.
func (r *callReader) bareWord() bool {
	return r.tok.Kind == sqltext.KindWord && !r.variable() && !sqltext.StartsStatement(strings.ToUpper(r.text()))
}

// name reads a dotted name, or returns nil.
func (r *callReader) name() []string {
	var parts []string
	for {
		switch {
		case r.tok.Kind == sqltext.KindQuotedIdent:
			body := r.buf[r.tok.Start:r.tok.End]
			closer := body[0]
			if closer == '[' {
				closer = ']'
			}
			if len(body) < 2 || body[len(body)-1] != closer {
				return nil
			}
			parts = append(parts, unquoteIdent(body[1:len(body)-1], closer))
			r.next()
		case r.bareWord():
			parts = append(parts, r.text())
			r.next()
		case r.punct('.') && len(parts) > 0:
			parts = append(parts, "")
		default:
			return nil
		}
		if !r.punct('.') {
			return parts
		}
		r.next()
	}
}

// argument reads "[@name =] value [OUTPUT]"; name is "" for a positional one.
func (r *callReader) argument() (name string, ok bool) {
	if r.variable() {
		name = r.text()
		r.next()
		if !r.punct('=') {
			r.output()
			return "", true
		}
		r.next()
	}
	return name, r.value()
}

// value reads a constant, a variable, DEFAULT or a bare word, all an argument
// can be: the server takes no expression here.
func (r *callReader) value() bool {
	for r.punct('-') || r.punct('+') || r.punct('$') || r.punct('.') {
		r.next()
	}
	switch {
	case r.tok.Kind == sqltext.KindNumber, r.tok.Kind == sqltext.KindString,
		r.tok.Kind == sqltext.KindQuotedIdent, r.variable():
		r.next()
	case r.bareWord():
		national := strings.EqualFold(r.text(), "N")
		r.next()
		if national && r.tok.Kind == sqltext.KindString && r.tok.Start == r.end {
			r.next()
		}
	default:
		return false
	}
	r.output()
	return true
}

func (r *callReader) output() {
	if r.tok.Kind == sqltext.KindWord && (strings.EqualFold(r.text(), "OUTPUT") || strings.EqualFold(r.text(), "OUT")) {
		r.next()
	}
}
