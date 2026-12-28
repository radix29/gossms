package sqlparse

import "math"

// ---------------------------------------------------------------------------
// Parenthesised joins: "FROM (a JOIN b ON ...) JOIN c ON ..."
//
// Unlike every other group these bind their names in the query around them, so
// both the tree parser and CurrentClause read through the parentheses.
// ---------------------------------------------------------------------------

// parenJoin is the text inside one parenthesised join.
type parenJoin struct{ start, end int }

// StartAt is where the text off belongs to starts: q's innermost parenthesised
// join around off, or q itself.
func (q *Query) StartAt(off int) int {
	start := q.Start
	for _, j := range q.parenJoins {
		if off >= j.start && off <= j.end {
			start = max(start, j.start)
		}
	}
	return start
}

// opensJoin reports whether the '(' at toks[i] opens a parenthesised join: one
// where a FROM item starts, holding a table or a derived table with an alias
// rather than a query. UPDATE's is left out: "IF UPDATE(col)" is a trigger's
// test.
func opensJoin(toks []Token, i int) bool {
	if i == 0 || toks[i].Kind != TokenParenOpen {
		return false
	}
	switch p := toks[i-1]; {
	case p.Kind == TokenParenOpen, p.Kind == TokenComma, isKeyword(p, "FROM"), isKeyword(p, "JOIN"):
	case identFold(p, "USING") && !p.Quoted:
	default:
		return false
	}
	j := i
	for j < len(toks) && toks[j].Kind == TokenParenOpen {
		j++
	}
	switch {
	case j == len(toks):
		return false
	case toks[j].Kind == TokenIdent:
		return true
	case toks[j].Kind != TokenKeyword || j-i < 2:
		return false
	}
	// Several parentheses, then a query: "((SELECT 1) UNION (SELECT 2))" is one,
	// "((SELECT 1) a JOIN b ON ...)" a join. What follows the query's own ')'
	// tells. open counts the leading parentheses not closed yet, depth all.
	for open, depth := j-i, j-i; j < len(toks); j++ {
		switch toks[j].Kind {
		case TokenParenOpen:
			depth++
		case TokenParenClose:
			depth--
			if depth >= open {
				continue
			}
			open = depth
			if open == 0 {
				return false
			}
			if j+1 < len(toks) && toks[j+1].Kind != TokenParenClose && !isKeyword(toks[j+1], "ORDER") &&
				!(toks[j+1].Kind == TokenKeyword && setOperators[toks[j+1].Text]) {
				return true
			}
		}
	}
	return false
}

// parseParenJoin parses the parenthesised join at p.i into q's refs and ONs. A
// half-typed one, its ')' missing, ends at the query's next clause.
func (p *queryParser) parseParenJoin(q *Query) {
	outer := len(q.From)
	var ops joinOperands
	operand := func(at int) {
		first := len(q.From)
		p.parseRef(q)
		ops.add(q, p.toks, at, first, first)
	}
	open := p.i
	p.i++
	// opensJoin saw a token past the '('.
	at := len(q.parenJoins)
	q.parenJoins = append(q.parenJoins, parenJoin{start: p.toks[p.i].Start, end: math.MaxInt})
	operand(open)
	for p.i < len(p.toks) && !endsSelectList(p.toks, p.i) {
		t := p.toks[p.i]
		if t.Kind == TokenParenClose {
			q.parenJoins[at].end = t.Start
			p.i++
			break
		}
		word := p.i
		switch {
		case t.Kind == TokenParenOpen:
			p.parseParenGroup(q)
			continue
		case isKeyword(t, "ON"):
			ops.on(q, t.Start)
		}
		p.i++
		if isKeyword(t, "JOIN") || isKeyword(t, "APPLY") {
			operand(word)
		}
	}
	p.item = outer
}
