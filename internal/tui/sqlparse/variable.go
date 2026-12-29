package sqlparse

import (
	"slices"
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
)

// ---------------------------------------------------------------------------
// Local variables and routine parameters
//
// The cursor's batch is all there is to read: a variable dies at GO, and a
// parameter's routine is a batch of its own. A table variable's columns are
// ScanBindings' business; here it is only a name.
// ---------------------------------------------------------------------------

// Variable is one @name a DECLARE or a routine header puts in scope.
type Variable struct {
	Name string // sigil included
	// Type is the declared type as written, on one line; a name that is
	// neither qualified nor quoted is lower-cased ("nvarchar(50)").
	Type string
	// Table marks a table variable (DECLARE @t TABLE, RETURNS @t TABLE), which
	// is no scalar operand. ReadOnly marks a table-valued parameter, which is
	// both a FROM source and an EXEC argument.
	Table, ReadOnly bool
	Start           int // rune offset of the name
}

// ScanVariables returns the variables usable at the end of tokens, the
// cursor's batch up to the cursor, in declaration order. A DECLARE the cursor
// is still inside contributes nothing: T-SQL does not let one of its items
// read another. stmtStart is the offset after the last ';' above the cursor,
// which closes every DECLARE before it.
//
// naming reports a position that introduces a name or sits in a routine header,
// where no variable may be read.
func ScanVariables(buf []rune, tokens []Token, stmtStart int) (vars []Variable, naming bool) {
	for i := 0; i < len(tokens); {
		if name, ok := routineNameAt(tokens, i); ok {
			params, next, closed := scanRoutineHeader(buf, tokens, name)
			if !closed {
				return nil, true
			}
			vars, i = params, next // nothing above a routine is visible in it
			continue
		}
		if !isKeyword(tokens[i], "DECLARE") {
			i++
			continue
		}
		start := i
		items, next, wantName, closed := scanDeclareItems(buf, tokens, i+1)
		i = next
		if closed || tokens[start].Start < stmtStart {
			vars = append(vars, items...)
		} else if wantName {
			return nil, true
		}
	}
	return vars, false
}

// routineNameAt reports whether tokens[i] opens a CREATE [OR ALTER] or ALTER
// of a routine, and the index of the routine's name. GRANT CREATE PROCEDURE
// names a permission.
func routineNameAt(tokens []Token, i int) (name int, ok bool) {
	if !isKeyword(tokens[i], "CREATE") && !isKeyword(tokens[i], "ALTER") {
		return 0, false
	}
	if i > 0 && (tokens[i-1].Kind == TokenComma || isWord(tokens[i-1], "GRANT", "DENY", "REVOKE")) {
		return 0, false
	}
	j := i + 1
	if j+1 < len(tokens) && isKeyword(tokens[j], "OR") && isKeyword(tokens[j+1], "ALTER") {
		j += 2
	}
	if j >= len(tokens) || !isWord(tokens[j], "PROC", "PROCEDURE", "FUNCTION", "TRIGGER") {
		return 0, false
	}
	return j + 1, true
}

// scanRoutineHeader reads a routine's parameters from its name at index i up to
// its body, returning the index the body starts at. closed is false while the
// body has not begun.
func scanRoutineHeader(buf []rune, tokens []Token, i int) (params []Variable, next int, closed bool) {
	for i < len(tokens) && (tokens[i].Kind == TokenIdent && !isVariable(tokens[i]) || tokens[i].Kind == TokenDot) {
		// A trigger's or parameterless procedure's options also pass here.
		i++
	}
	if i < len(tokens) && tokens[i].Kind == TokenParenOpen {
		i++
	}
	returns, depth := false, 0
	for i < len(tokens) {
		t := tokens[i]
		switch {
		case isVariable(t) && isVariableNamePosition(tokens, i):
			if v, after, ok := scanVariableItem(buf, tokens, i); ok {
				params = append(params, v)
				i = after
				continue
			}
		case t.Kind == TokenParenOpen:
			depth++
		case t.Kind == TokenParenClose:
			depth = max(0, depth-1) // the parameter list's own '(' is not counted
		case depth > 0:
		case isWord(t, "READONLY") && len(params) > 0:
			params[len(params)-1].ReadOnly = true
		case isWord(t, "RETURNS"):
			returns = true
		// Neither EXECUTE AS, an option, nor a parameter's own AS, its type untyped.
		case isKeyword(t, "AS") && !isWord(tokens[i-1], "EXEC", "EXECUTE") && !isVariable(tokens[i-1]),
			// A function may leave AS out.
			returns && isWord(t, "BEGIN", "RETURN"):
			return params, i + 1, true
		}
		i++
	}
	return nil, i, false
}

// isVariableNamePosition reports whether the header variable at index i is a
// declared name rather than part of a default value.
func isVariableNamePosition(tokens []Token, i int) bool {
	prev := tokens[i-1]
	return prev.Kind == TokenParenOpen || prev.Kind == TokenComma || prev.Kind == TokenIdent && !isVariable(prev)
}

// scanDeclareItems reads "@a int = 1, @b ..." from index i, just past DECLARE.
// closed reports that a later statement ended it; wantName that the tokens end
// where a name comes next.
func scanDeclareItems(buf []rune, tokens []Token, i int) (items []Variable, next int, wantName, closed bool) {
	for {
		if i >= len(tokens) {
			return items, i, true, false
		}
		v, after, ok := scanVariableItem(buf, tokens, i)
		if !ok {
			// DECLARE c CURSOR, or a name with no type yet.
			return items, i + 1, false, i+1 < len(tokens)
		}
		items = append(items, v)
		i = after
		for depth := 0; ; i++ {
			if i >= len(tokens) {
				return items, i, false, false
			}
			t := tokens[i]
			if t.Kind == TokenParenOpen {
				depth++
			} else if t.Kind == TokenParenClose {
				depth--
			} else if depth > 0 {
				continue
			} else if t.Kind == TokenComma {
				i++
				break
			} else if !t.Quoted && (t.Kind == TokenKeyword || t.Kind == TokenIdent) && sqltext.StartsStatement(strings.ToUpper(t.Text)) {
				return items, i, false, true
			}
		}
	}
}

// scanVariableItem reads "@name [AS] type[(args)]" at index i, returning the
// index past the type.
func scanVariableItem(buf []rune, tokens []Token, i int) (Variable, int, bool) {
	if !isVariable(tokens[i]) {
		return Variable{}, i, false
	}
	v := Variable{Name: tokens[i].Text, Start: tokens[i].Start}
	i++
	if i < len(tokens) && isKeyword(tokens[i], "AS") {
		i++
	}
	if i >= len(tokens) {
		return Variable{}, i, false
	}
	if isKeyword(tokens[i], "TABLE") {
		v.Type, v.Table = "table", true
		return v, i + 1, true
	}
	if tokens[i].Kind != TokenIdent || isVariable(tokens[i]) {
		return Variable{}, i, false
	}
	first, last := i, i
	for last+2 < len(tokens) && tokens[last+1].Kind == TokenDot && tokens[last+2].Kind == TokenIdent {
		last += 2
	}
	builtin := last == first && !tokens[first].Quoted
	// The tokenizer drops "=", and the '(' of an initializer is no argument list.
	if last+1 < len(tokens) && tokens[last+1].Kind == TokenParenOpen &&
		strings.TrimSpace(string(buf[spelledEnd(buf, tokens[last]):tokens[last+1].Start])) == "" {
		for j := last + 2; j < len(tokens); j++ {
			if tokens[j].Kind == TokenParenClose {
				last = j
				break
			}
		}
	}
	v.Type = strings.Join(strings.Fields(string(buf[tokens[first].Start:spelledEnd(buf, tokens[last])])), " ")
	if builtin && !strings.Contains(v.Type, ".") { // xml(dbo.Schema) names an object
		v.Type = strings.ToLower(v.Type)
	}
	return v, last + 1, true
}

// spelledEnd is the offset past t, whose Text may be shorter than its spelling.
func spelledEnd(buf []rune, t Token) int {
	end, _ := sqltext.Next(buf, t.Start, len(buf), sqltext.State{})
	return end.End
}

// VariableUse is what an @name typed at a position could stand for.
type VariableUse int

const (
	// VariableNone is a position no variable fits, or one not recognised.
	VariableNone VariableUse = iota
	// VariableTable is a table source or DML target.
	VariableTable
	// VariableLocal takes a variable but no @@ function: an assignment target,
	// a cursor variable, FETCH ... INTO.
	VariableLocal
	// VariableValue is a scalar operand.
	VariableValue
)

// VariableUseAt classifies the position at, the start of an @name, from tokens,
// the cursor's batch up to it. It reads backwards from the name instead of
// asking CurrentClause, whose statement can be one too early here: PRINT and IF
// do not end a SELECT for it, and it takes any FROM or INTO for a table clause.
func VariableUseAt(buf []rune, tokens []Token, at int) VariableUse {
	n := len(tokens)
	if n == 0 {
		return VariableNone
	}
	prev := tokens[n-1]
	// The tokenizer drops operators and literals, so look for one in the gap.
	first, st := sqltext.Next(buf, prev.Start, at, sqltext.State{})
	for i := first.End; i < at; {
		var t sqltext.Token
		t, st = sqltext.Next(buf, i, at, st)
		if t.Kind == sqltext.KindPunct {
			if buf[t.Start] == ';' {
				return VariableNone
			}
			return VariableValue
		}
		i = max(t.End, i+1)
	}
	before := func(back int) Token {
		if n-1-back < 0 {
			return Token{Kind: TokenComma}
		}
		return tokens[n-1-back]
	}
	switch prev.Kind {
	case TokenStar:
		return VariableValue
	case TokenComma:
		return listVariableUse(tokens[:n-1])
	case TokenParenOpen:
		if t := before(1); t.Kind == TokenKeyword {
			switch t.Text {
			case "FROM", "JOIN", "APPLY", "INTO", "TABLE", "AS":
				return VariableNone
			}
		}
		return VariableValue
	case TokenParenClose:
		// SELECT TOP (5) @x
		if open := openParen(tokens[:n-1]); open > 1 && isKeyword(tokens[open-1], "TOP") && !isKeyword(tokens[open-2], "DELETE") {
			return VariableValue
		}
		return VariableNone
	case TokenKeyword:
		switch prev.Text {
		case "FROM":
			switch {
			case isKeyword(before(1), "DISTINCT"), isWord(before(1), "SYSTEM_TIME"):
				return VariableValue
			case fetches(tokens[:n-1]):
				return VariableLocal
			case fromInCall(tokens[:n-1]):
				return VariableValue
			}
			return VariableTable
		case "INTO":
			if fetches(tokens[:n-1]) {
				return VariableLocal
			}
			return VariableTable
		case "JOIN", "UPDATE", "INSERT", "DELETE", "MERGE":
			return VariableTable
		case "SET", "EXEC", "EXECUTE":
			return VariableLocal
		case "SELECT", "DISTINCT", "ALL", "TOP", "WHERE", "HAVING", "QUALIFY", "ON", "BY", "AND", "OR",
			"NOT", "LIKE", "IN", "BETWEEN", "CASE", "WHEN", "THEN", "ELSE":
			return VariableValue
		}
	case TokenIdent:
		switch {
		case isWord(prev, "IF", "WHILE", "PRINT", "RETURN", "THROW", "OF", "OFFSET", "ESCAPE", "DELAY", "TIME", "TO"),
			isKeyword(before(1), "TOP"),
			isWord(prev, "ZONE") && isWord(before(1), "TIME") && isWord(before(2), "AT"):
			return VariableValue
		case isWord(prev, "OPEN", "CLOSE", "DEALLOCATE", "TRAN", "TRANSACTION"):
			return VariableLocal
		case isWord(prev, "USING"):
			return VariableTable
		case !isVariable(prev) && callsProcedure(tokens):
			return VariableValue
		}
	}
	return VariableNone
}

// listVariableUse is VariableUseAt after a comma ending tokens: the keyword that
// opened the list decides.
func listVariableUse(tokens []Token) VariableUse {
	depth := 0
	for i := len(tokens) - 1; i >= 0; i-- {
		t := tokens[i]
		switch t.Kind {
		case TokenParenClose:
			depth++
			continue
		case TokenParenOpen:
			if depth--; depth < 0 {
				return VariableValue
			}
			continue
		}
		if depth > 0 {
			continue
		}
		if isWord(t, "OUTPUT", "THROW") {
			return VariableValue
		}
		if t.Kind != TokenKeyword {
			continue
		}
		switch t.Text {
		case "FROM", "JOIN", "ON":
			return VariableTable
		case "INTO":
			if fetches(tokens[:i]) {
				return VariableLocal
			}
			return VariableNone
		case "SET":
			return VariableLocal
		case "SELECT", "BY", "EXEC", "EXECUTE":
			return VariableValue
		case "UPDATE", "INSERT", "DELETE", "MERGE", "CREATE", "ALTER", "DROP", "DECLARE":
			return VariableNone
		}
	}
	// A batch may open with a procedure call that leaves EXEC out.
	if len(tokens) > 0 && tokens[0].Kind == TokenIdent && !isVariable(tokens[0]) {
		return VariableValue
	}
	return VariableNone
}

// callsProcedure reports whether tokens end with the procedure name of an
// "EXEC [@rc =] a.b.c", or are nothing but a name: the EXEC-less call a batch
// may open with.
func callsProcedure(tokens []Token) bool {
	i := len(tokens) - 1
	for i > 0 && tokens[i-1].Kind == TokenDot {
		i--
		if i > 0 && tokens[i-1].Kind == TokenIdent {
			i--
		}
	}
	if i > 1 && isVariable(tokens[i-1]) {
		i--
	}
	return i == 0 || isKeyword(tokens[i-1], "EXEC") || isKeyword(tokens[i-1], "EXECUTE")
}

// fetches reports whether tokens, ending before a FROM or INTO, belong to a
// FETCH: "FETCH ABSOLUTE 5 FROM GLOBAL c" is the longest.
func fetches(tokens []Token) bool {
	for i := len(tokens) - 1; i >= max(0, len(tokens)-6); i-- {
		if isWord(tokens[i], "FETCH") {
			return true
		}
		if tokens[i].Kind != TokenIdent && !isKeyword(tokens[i], "FROM") {
			return false
		}
	}
	return false
}

// fromInCall reports whether a FROM after tokens is a function's own, as in
// TRIM('x' FROM @s): its parenthesis holds no query.
func fromInCall(tokens []Token) bool {
	open := openParen(tokens)
	return open >= 0 && (open+1 >= len(tokens) ||
		tokens[open+1].Kind != TokenKeyword || !sqltext.StartsStatement(tokens[open+1].Text))
}

// openParen is the index of the '(' still open at the end of tokens, or -1.
func openParen(tokens []Token) int {
	depth := 0
	for i := len(tokens) - 1; i >= 0; i-- {
		switch tokens[i].Kind {
		case TokenParenClose:
			depth++
		case TokenParenOpen:
			if depth--; depth < 0 {
				return i
			}
		}
	}
	return -1
}

func isVariable(t Token) bool {
	return t.Kind == TokenIdent && !t.Quoted && strings.HasPrefix(t.Text, "@")
}

// isWord reports whether t is one of words, upper-case, written unquoted.
func isWord(t Token, words ...string) bool {
	if t.Quoted || t.Kind != TokenIdent && t.Kind != TokenKeyword {
		return false
	}
	return slices.ContainsFunc(words, func(w string) bool { return strings.EqualFold(t.Text, w) })
}
