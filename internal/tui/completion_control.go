package tui

import (
	"slices"
	"strings"

	"github.com/radix29/gossms/internal/tui/sqlparse"
)

// controlBodyChoices completes where a control-of-flow header has just opened
// the next statement: after BEGIN, BEGIN TRY/CATCH, ELSE, or an IF/WHILE
// condition that is complete. The statement splitter starts a statement only
// at a leading keyword, so a body still being typed ("BEGIN se|") is part of
// the header's tokens and would otherwise get no statement keyword at all.
// A bare BEGIN also continues as TRY or a transaction; a finished condition
// takes AND/OR as well. Inside a function only its own statements are offered.
func controlBodyChoices(buf []rune, tokens []sqlparse.Token, from int, fabric, function bool) ([]string, bool) {
	n := len(tokens)
	if n == 0 {
		return nil, false
	}
	statements := slices.DeleteFunc(statementKeywordChoices(fabric), func(choice string) bool {
		return choice == "GO" // A batch separator would cut the block in two.
	})
	if function {
		// No PRINT, TRY, transaction, EXEC or DDL inside a function.
		statements = slices.Concat([]string{"DECLARE", "SET", "SELECT", "INSERT", "UPDATE", "DELETE", "RETURN", "BEGIN"}, functionFlowChoices)
	}
	last := tokens[n-1]
	prevIs := func(word string) bool { return n >= 2 && keywordIs(tokens[n-2], word) }
	switch {
	case keywordIs(last, "BEGIN") && function:
		return statements, true
	case keywordIs(last, "BEGIN"):
		choices := []string{"TRY", "TRAN", "TRANSACTION"}
		if !fabric {
			choices = append(choices, "DISTRIBUTED TRANSACTION")
		}
		return append(choices, statements...), true
	case (keywordIs(last, "TRY") || keywordIs(last, "CATCH")) && prevIs("BEGIN"),
		keywordIs(last, "ELSE"):
		return statements, true
	}
	// The frame's tokens are one nesting level: a parenthesized condition
	// ("EXISTS (SELECT …)") is already folded, so no SELECT or IF inside it
	// shows here.
	header := -1
	for i, tok := range tokens {
		if keywordIs(tok, "IF") || keywordIs(tok, "WHILE") {
			header = i
		}
	}
	if header < 0 || header == n-1 {
		return nil, false
	}
	// A body already started ("IF @x = 1 PRINT 'x' |") is its own statement.
	for _, tok := range tokens[header+1:] {
		if statementLeader(tok) {
			return nil, false
		}
	}
	// DROP … IF EXISTS name and ALTER TABLE … DROP [COLUMN] IF EXISTS name are
	// options, not conditions: a condition's EXISTS takes a (subquery).
	exists := header + 1
	if keywordIs(tokens[exists], "NOT") && exists+1 < n {
		exists++
	}
	if keywordIs(tokens[exists], "EXISTS") &&
		(exists+1 >= n || tokens[exists+1].Kind != sqlparse.TokenParenClose) {
		return nil, false
	}
	conditionStart := tokens[header].Start + len(tokens[header].Text)
	if complete, _ := keywordExpressionComplete(buf, conditionStart, from, "WHERE"); !complete {
		return nil, false
	}
	// "IF @a BETWEEN 1 |" still owes its AND.
	if f, _ := scanPredicate(buf, conditionStart, from); f.operand && f.between == 1 && f.cases == 0 {
		return []string{"AND"}, true
	}
	return slices.Concat([]string{"AND", "OR"}, statements), true
}

// statementLeaders are the first words of every statement offered anywhere
// (statementKeywordChoices, both engines): none can continue a condition.
var statementLeaders = func() map[string]bool {
	leaders := map[string]bool{}
	for _, choice := range slices.Concat(statementKeywordChoices(false), statementKeywordChoices(true)) {
		word, _, _ := strings.Cut(choice, " ")
		leaders[word] = true
	}
	delete(leaders, "FROM") // Fabric's FROM-first query; FROM also continues a condition's subquery
	return leaders
}()

func statementLeader(tok sqlparse.Token) bool {
	return !tok.Quoted && statementLeaders[strings.ToUpper(tok.Text)]
}
