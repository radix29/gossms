package sqlparse

import (
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
)

// ---------------------------------------------------------------------------
// A select list's names in ORDER BY
//
// Run on SQL Server 2016 and 2025. ORDER BY takes a select list's alias only as
// a whole item, extra parentheses aside: "ORDER BY total + 1", "-total",
// "ABS(total)" and "total COLLATE x" read the tables' columns alone (Msg 207),
// and so do a window's and WITHIN GROUP's ORDER BY and OFFSET's count. GROUP BY
// takes no alias at all. After a set operation ORDER BY takes nothing but the
// first branch's names (Msg 104). "(SELECT ...) ORDER BY" sorts as the query in
// the parentheses would.
// ---------------------------------------------------------------------------

// OrderNames is the select list whose names an ORDER BY item can be.
type OrderNames struct {
	Query *Query
	// Only reports that no other name fits: the ORDER BY of a set operation.
	Only bool
}

// OrderNamesAt returns what the ORDER BY item typed over buf[at:end] can name of
// a select list, given tokens as ScopeAt was handed them and the q it found. ok
// is false where the cursor is not at a whole item of q's own ORDER BY.
func OrderNamesAt(buf []rune, tokens []Token, q *Query, at, end int) (names OrderNames, ok bool) {
	if q == nil {
		return OrderNames{}, false
	}
	by, depth := -1, 0
	for i := q.tokStart; i < q.tokEnd && tokens[i].Start < at; i++ {
		switch t := tokens[i]; {
		case t.Kind == TokenParenOpen:
			depth++
		case t.Kind == TokenParenClose:
			depth--
		case depth == 0 && isKeyword(t, "BY"):
			by = -1
			if i > q.tokStart && isKeyword(tokens[i-1], "ORDER") {
				by = tokenEnd(t)
			}
		}
	}
	if by < 0 || !startsOrderItem(buf, by, at) || !endsOrderItem(buf, end) {
		return OrderNames{}, false
	}
	if q.chained != nil {
		return OrderNames{Query: q.chained.unwrapped(), Only: true}, true
	}
	inner := q.unwrapped()
	return OrderNames{Query: inner, Only: inner.isChain()}, true
}

// startsOrderItem reports whether an item of the ORDER BY list starting at from
// starts at at. It reads the text: the token stream drops literals and
// operators, so "'x' + |" would look like a start.
func startsOrderItem(buf []rune, from, at int) bool {
	start, depth := true, 0
	for _, t := range spanTokens(buf, from, at) {
		punct := rune(0)
		if t.Kind == sqltext.KindPunct {
			punct = buf[t.Start]
		}
		switch {
		case punct == '(':
			depth++
		case punct == ')':
			depth, start = depth-1, false
		case punct == ',' && depth == 0:
			start = true
		case t.Kind == sqltext.KindWord && depth == 0 && !start && endsOrderBy(string(buf[t.Start:t.End])):
			return false
		default:
			start = false
		}
	}
	return start
}

// endsOrderBy reports a word that ends an ORDER BY's list where no item can
// start; at an item's start OFFSET is a column's name.
func endsOrderBy(word string) bool {
	switch strings.ToUpper(word) {
	case "OFFSET", "FOR", "OPTION":
		return true
	}
	return false
}

// endsOrderItem reports whether the item can end at from: no operator, call or
// COLLATE makes it part of an expression.
func endsOrderItem(buf []rune, from int) bool {
	toks := spanTokens(buf, from, len(buf))
	if len(toks) == 0 {
		return true
	}
	switch t := toks[0]; t.Kind {
	case sqltext.KindPunct:
		return strings.ContainsRune(",);", buf[t.Start])
	case sqltext.KindWord:
		return !strings.EqualFold(string(buf[t.Start:t.End]), "COLLATE")
	}
	return true
}

// isChain reports whether q is the first branch of a set operation.
func (q *Query) isChain() bool {
	for _, s := range q.Subqueries {
		if s.chained == q {
			return true
		}
	}
	return false
}

// unwrapped is the query in q's parentheses when q is nothing else:
// "(SELECT ...) ORDER BY".
func (q *Query) unwrapped() *Query {
	for len(q.spans) == 0 && len(q.From) == 0 && len(q.Subqueries) > 0 && q.Subqueries[0].chained == nil {
		q = q.Subqueries[0]
	}
	return q
}

// NamedItems is q's select list without the items the server gives no name, or
// whose name Select only guesses ("Total * 2" reads as an alias "2"), and with
// "name = expression" under its name.
func (q *Query) NamedItems(buf []rune) []SelectItem {
	var items []SelectItem
	for _, s := range q.spans {
		if s.end < s.start || s.end > len(buf) {
			continue
		}
		toks := spanTokens(buf, s.start, s.end)
		if s.named && certainName(buf, toks) {
			items = append(items, s.item)
		} else if name, ok := assignedAlias(buf, toks); ok {
			items = append(items, SelectItem{Alias: name})
		}
	}
	return items
}

// assignedAlias reads the alias of "name = expression".
func assignedAlias(buf []rune, toks []sqltext.Token) (string, bool) {
	if len(toks) < 3 || !isName(buf, toks[0]) || toks[1].Kind != sqltext.KindPunct || buf[toks[1].Start] != '=' {
		return "", false
	}
	names, _, _, _ := TokenizeRange(buf, toks[0].Start, toks[0].End, false)
	if len(names) != 1 {
		return "", false
	}
	return names[0].Text, true
}
