package sqlparse

import (
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
)

// Output is the OUTPUT clause holding the cursor.
type Output struct {
	// Verb is the statement's: INSERT, UPDATE, DELETE or MERGE.
	Verb string
	// Start is the rune offset just past the word OUTPUT.
	Start int
	// Refs are the names a column there can be qualified with: inserted and
	// deleted, each the target under that alias, then the statement's other
	// sources. The target's own name is none (Msg 4104), and a column with no
	// qualifier is refused even when only one source has it (Msg 207).
	Refs []FromRef
}

// OutputAt returns the OUTPUT clause of q, a query of tokens, that the offset
// at is in, up to its INTO or the statement's next clause.
func OutputAt(buf []rune, tokens []Token, q *Query, at int) (out Output, ok bool) {
	if q == nil {
		return out, false
	}
	toks := tokens[q.tokStart:q.tokEnd]
	var target FromRef
	depth := 0
	ready := false // past what comes before an OUTPUT: the target, SET, WHEN … THEN
	for i := 0; i < len(toks) && toks[i].Start < at; i++ {
		t := toks[i]
		switch t.Kind {
		case TokenParenOpen:
			depth++
		case TokenParenClose:
			depth--
		}
		if depth > 0 {
			continue
		}
		if out.Verb == "" {
			switch {
			case isKeyword(t, "SELECT"):
				return out, false
			case isKeyword(t, "INSERT"), isKeyword(t, "UPDATE"), isKeyword(t, "DELETE"), isKeyword(t, "MERGE"):
				var next int
				if target, next = dmlTarget(toks, i+1); next < 0 {
					return out, false
				}
				out.Verb, i = t.Text, next-1
				ready = t.Text == "INSERT" || t.Text == "DELETE"
			}
			continue
		}
		switch {
		case isKeyword(t, "SET") && out.Verb == "UPDATE", isKeyword(t, "THEN") && out.Verb == "MERGE":
			ready = true
		case isKeyword(t, "INTO"):
			// "OUTPUT … INTO @t OUTPUT …" is legal.
			ok = false
		case isKeyword(t, "FROM") && !IsDistinctFrom(toks, i) && out.Verb != "MERGE",
			isKeyword(t, "WHERE"), isKeyword(t, "SELECT"),
			isWord(t, "VALUES", "EXEC", "EXECUTE", "OPTION") && out.Verb != "MERGE":
			return out, false
		case ready && opensOutput(buf, toks, i):
			ok, out.Start = true, t.Start+len("OUTPUT")
		}
	}
	if ok {
		out.Refs = outputRefs(q, out.Verb, target)
	}
	return out, ok
}

// dmlTarget reads the target after a DML verb: "[TOP (n) [PERCENT]] [INTO |
// FROM] name". next is the index just past it, -1 when there is none.
func dmlTarget(toks []Token, i int) (target FromRef, next int) {
	if i < len(toks) && isKeyword(toks[i], "TOP") {
		p := queryParser{toks: toks, i: i + 1}
		if p.at(TokenParenOpen) {
			p.skipParenGroup()
		}
		if p.atIdentFold("PERCENT") || p.atKeyword("PERCENT") {
			p.i++
		}
		i = p.i
	}
	if i < len(toks) && (isKeyword(toks[i], "INTO") || isKeyword(toks[i], "FROM")) {
		i++
	}
	if i >= len(toks) || toks[i].Kind != TokenIdent {
		return target, -1
	}
	parts, next := multipartName(toks, i)
	target = refFromParts(parts)
	target.Start = toks[i].Start
	return target, next
}

// opensOutput reports whether toks[i] is the word OUTPUT opening its clause.
// It is a legal column name too, so it is none where an expression needs an
// operand.
func opensOutput(buf []rune, toks []Token, i int) bool {
	if !endsMergeArms(toks, i) {
		return false
	}
	if isWord(toks[i-1], "CASE", "WHEN", "THEN", "ELSE", "IN", "LIKE", "BETWEEN", "IS", "DISTINCT") {
		return false
	}
	// The tokens leave operators and literals out: "SET a = output".
	var last sqltext.Token
	for pos, st := toks[i-1].Start, (sqltext.State{}); pos < toks[i].Start; {
		var t sqltext.Token
		t, st = sqltext.Next(buf, pos, toks[i].Start, st)
		if t.Kind == sqltext.KindEnd {
			break
		}
		if t.Kind != sqltext.KindComment && t.Kind != sqltext.KindNewline {
			last = t
		}
		pos = max(t.End, pos+1)
	}
	return last.Kind != sqltext.KindPunct || buf[last.Start] == ')'
}

// outputRefs is Output.Refs for a statement of q changing target.
func outputRefs(q *Query, verb string, target FromRef) []FromRef {
	var others []FromRef
	if verb != "INSERT" { // its SELECT's sources are out of reach
		for _, r := range q.From {
			if !r.Into && (r.Derived != nil || r.Start != target.Start) {
				others = append(others, r)
			}
		}
	}
	if verb == "UPDATE" || verb == "DELETE" {
		// "UPDATE c … FROM dbo.Customers c": the FROM says what c is.
		if i := targetSource(others, target); i >= 0 {
			target = others[i]
			others = append(others[:i:i], others[i+1:]...)
		}
	}
	var refs []FromRef
	for _, name := range []string{"inserted", "deleted"} {
		if verb == "INSERT" && name == "deleted" || verb == "DELETE" && name == "inserted" {
			continue
		}
		ref := target
		ref.Alias, ref.Into = name, false
		refs = append(refs, ref)
	}
	return append(refs, others...)
}

// targetSource is the index of the FROM source an UPDATE's or DELETE's target
// names, -1 for none: by alias first, then the table itself, bare before
// aliased.
func targetSource(refs []FromRef, target FromRef) int {
	bare := target.Schema == "" && target.Database == "" && target.Server == ""
	part := func(a, b string) bool { return a == "" || b == "" || strings.EqualFold(a, b) }
	same := func(r FromRef) bool {
		return r.Derived == nil && strings.EqualFold(r.Name, target.Name) && part(r.Schema, target.Schema) &&
			part(r.Database, target.Database) && part(r.Server, target.Server)
	}
	for _, match := range []func(FromRef) bool{
		func(r FromRef) bool { return bare && r.Alias == target.Name },
		func(r FromRef) bool { return bare && strings.EqualFold(r.Alias, target.Name) },
		func(r FromRef) bool { return r.Alias == "" && same(r) },
		same,
	} {
		for i, r := range refs {
			if match(r) {
				return i
			}
		}
	}
	return -1
}
