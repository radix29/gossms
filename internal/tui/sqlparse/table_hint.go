package sqlparse

import "slices"

// table_hint.go finds the hints of a table reference: "FROM t WITH (NOLOCK, ".

// TableHintsAt reads the table hints a word starts at offset at in, tokens
// being the statement up to there. The list's owner is what the hinted table is
// to its statement, one of the OptionsHint values. ok is false in any other
// parentheses, and after the sources that take no hint: a function's call (a
// rowset function's WITH declares columns), a derived table, a table variable.
func TableHintsAt(buf []rune, tokens []Token, at int) (l OptionList, ok bool) {
	for len(tokens) > 0 && tokens[len(tokens)-1].Start >= at {
		tokens = tokens[:len(tokens)-1]
	}
	// The cursor may be in a hint's own group: INDEX (, FORCESEEK (i (.
	for open := openParen(tokens); open > 0; open = openParen(tokens[:open]) {
		if !isKeyword(tokens[open-1], "WITH") {
			continue
		}
		owner, ok := hintOwner(tokens[:open-1])
		if !ok {
			return l, false
		}
		groups := optionGroups(buf, tokens[open].Start, at)
		l.Owner = owner
		for _, words := range groups[1 : len(groups)-1] {
			items := splitItems(words)
			l.Path = append(l.Path, items[len(items)-1])
		}
		l.Items = splitItems(groups[len(groups)-1])
		return l, true
	}
	return l, false
}

// hintOwner is the owner of the hints after the table reference toks ends with.
func hintOwner(toks []Token) (OptionOwner, bool) {
	depth := 0
	for i := len(toks) - 1; i >= 0; i-- {
		t := toks[i]
		switch t.Kind {
		case TokenParenClose:
			depth++
			continue
		case TokenParenOpen:
			if depth == 0 { // FROM (a WITH (NOLOCK) JOIN b ON ...)
				return OptionsHintSource, opensJoin(toks, i) && hintableRef(toks, i+1)
			}
			depth--
			continue
		}
		if depth > 0 {
			continue
		}
		target := false
		if verb := dmlVerb(toks, i); verb {
			_, next := dmlTarget(toks, i+1)
			target = next == len(toks) && !isVariable(toks[next-1])
		}
		switch {
		case isKeyword(t, "INSERT"):
			return OptionsHintInsert, target
		case isKeyword(t, "MERGE") && !isJoinHint(toks, i):
			return OptionsHintMerge, target
		case isKeyword(t, "UPDATE"), isKeyword(t, "DELETE"):
			return OptionsHintUpdate, target
		case isKeyword(t, "FROM"):
			if i > 0 && isWord(toks[i-1], "SYSTEM_TIME") || IsDistinctFrom(toks, i) || deleteTargetFrom(toks, i) {
				continue // the DELETE before it answers
			}
			return OptionsHintSource, hintableRef(toks, i+1)
		case isKeyword(t, "JOIN"), isKeyword(t, "APPLY"),
			atMergeUsing(toks, i, slices.ContainsFunc(toks[:i], func(t Token) bool { return isKeyword(t, "MERGE") })):
			return OptionsHintSource, hintableRef(toks, i+1)
		case t.Kind == TokenComma:
			return OptionsHintSource, inFromList(toks[:i]) && hintableRef(toks, i+1)
		case isKeyword(t, "SELECT"), isKeyword(t, "WHERE"), isKeyword(t, "SET"):
			return 0, false
		}
	}
	return 0, false
}

// dmlVerb reports whether toks[i] is a verb a target follows; BULK INSERT's and
// UPDATE STATISTICS's take no hints.
func dmlVerb(toks []Token, i int) bool {
	switch {
	case isKeyword(toks[i], "INSERT"):
		return i == 0 || !isWord(toks[i-1], "BULK")
	case isKeyword(toks[i], "UPDATE"):
		return i+1 < len(toks) && !isWord(toks[i+1], "STATISTICS")
	}
	return isKeyword(toks[i], "DELETE") || isKeyword(toks[i], "MERGE")
}

// deleteTargetFrom reports whether the FROM at toks[i] is the one before a
// DELETE's target: DELETE [TOP (n) [PERCENT]] FROM.
func deleteTargetFrom(toks []Token, i int) bool {
	j := i - 1
	if j >= 0 && isWord(toks[j], "PERCENT") {
		j--
	}
	if j >= 0 && toks[j].Kind == TokenParenClose {
		if j = openParen(toks[:j]) - 1; j < 0 || !isKeyword(toks[j], "TOP") {
			return false
		}
		j--
	}
	return j >= 0 && isKeyword(toks[j], "DELETE")
}

// inFromList reports whether a comma after toks separates a FROM's sources.
func inFromList(toks []Token) bool {
	depth := 0
	for i := len(toks) - 1; i >= 0; i-- {
		switch t := toks[i]; {
		case t.Kind == TokenParenClose:
			depth++
		case t.Kind == TokenParenOpen:
			if depth--; depth < 0 {
				return opensJoin(toks, i)
			}
		case depth > 0 || t.Kind != TokenKeyword:
		case t.Text == "FROM" && !IsDistinctFrom(toks, i) && !(i > 0 && isWord(toks[i-1], "SYSTEM_TIME")):
			return !deleteTargetFrom(toks, i)
		case slices.Contains([]string{"SELECT", "WHERE", "GROUP", "HAVING", "ORDER", "SET", "VALUES", "INSERT", "UPDATE", "DELETE", "MERGE"}, t.Text):
			return false
		}
	}
	return false
}

// hintableRef reports whether toks[i:] is one table's name, with the period and
// alias it may have.
func hintableRef(toks []Token, i int) bool {
	if i >= len(toks) || toks[i].Kind != TokenIdent || isVariable(toks[i]) {
		return false
	}
	p, q := queryParser{toks: toks, i: i}, Query{}
	if !p.parseRef(&q) || p.i != len(toks) || len(q.From) != 1 {
		return false
	}
	ref := q.From[0]
	return !ref.Call && ref.Pivot == nil
}
