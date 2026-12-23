package sqlparse

import (
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
)

// ReturnValueAt reports whether offset at, the end of tokens (the batch up to
// it), is in the value of a scalar function's RETURN, outside any parenthesis
// or CASE there, and returns the offset the value starts at. Everything else
// that may write RETURN takes no value of any type: a procedure's is a status,
// a table-valued function's a query or nothing.
func ReturnValueAt(buf []rune, tokens []Token, at int) (start int, ok bool) {
	body, ok := scalarFunctionBody(buf, tokens)
	if !ok {
		return 0, false
	}
	start = -1
	depth, cases := 0, 0
	for i := body; i < len(tokens); i++ {
		t := tokens[i]
		switch {
		case t.Kind == TokenParenOpen:
			depth++
		case t.Kind == TokenParenClose:
			depth--
		case depth > 0 || tokens[i-1].Kind == TokenDot:
		case isWord(t, "CASE"):
			cases++
		case isWord(t, "END") && cases > 0:
			cases--
		case cases > 0:
		case isWord(t, "RETURN"):
			start = t.Start + len("RETURN")
		// "IF ... RETURN 0 ELSE" goes on with a statement.
		case isWord(t, "END", "ELSE"),
			!t.Quoted && sqltext.StartsStatement(strings.ToUpper(t.Text)):
			start = -1
		}
	}
	if start < 0 || depth != 0 || cases != 0 {
		return 0, false
	}
	// The tokenizer drops ';'.
	for i := start; i < at; {
		t, _ := sqltext.Next(buf, i, at, sqltext.State{})
		if t.Kind == sqltext.KindPunct && buf[t.Start] == ';' {
			return 0, false
		}
		i = max(t.End, i+1)
	}
	return start, true
}

// scalarFunctionBody returns the index the body starts at when tokens open
// with the CREATE or ALTER of a function that RETURNS a data type.
func scalarFunctionBody(buf []rune, tokens []Token) (body int, ok bool) {
	if len(tokens) == 0 {
		return 0, false
	}
	name, ok := routineNameAt(tokens, 0)
	if !ok || !isWord(tokens[name-1], "FUNCTION") {
		return 0, false
	}
	_, body, closed := scanRoutineHeader(buf, tokens, name)
	if !closed {
		return 0, false
	}
	params := false // the function may itself be named Returns
	for i := name; i+1 < body; i++ {
		params = params || tokens[i].Kind == TokenParenOpen
		if params && isWord(tokens[i], "RETURNS") {
			return body, !isVariable(tokens[i+1]) && !isWord(tokens[i+1], "TABLE")
		}
	}
	return 0, false
}
