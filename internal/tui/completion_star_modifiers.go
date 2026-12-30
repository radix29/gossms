package tui

import (
	"slices"
	"strings"

	"github.com/radix29/gossms/internal/tui/sqlparse"
)

// completion_star_modifiers.go completes Fabric DW's star modifiers: a
// projection's * (or t.*) takes EXCLUDE(column, …), REPLACE(expression AS
// column, …), RENAME(column AS name, …), LIKE 'pattern' and NOT LIKE
// 'pattern', chained in any order and repeated. AS is required in both REPLACE
// and RENAME, and REPLACE's target must be a source column (Msg 16232).
// Checked on Fabric daily, 2026-12-30.

// starModifierChoices follow a star or one of its finished modifiers.
var starModifierChoices = []string{"EXCLUDE(", "REPLACE(", "RENAME(", "LIKE", "NOT LIKE"}

// starModifierTail reads a projection's last item: star when it is a star
// whose modifiers so far are whole, pending the word it still waits for —
// "NOT" (its LIKE) or "LIKE" (its pattern, a literal the tokens omit, so the
// caller checks the text).
func starModifierTail(projection []sqlparse.Token) (star bool, pending string) {
	item := projection[lastItemStart(projection):]
	j := 0
	for j+1 < len(item) && item[j].Kind == sqlparse.TokenIdent && item[j+1].Kind == sqlparse.TokenDot {
		j += 2
	}
	if j >= len(item) || item[j].Kind != sqlparse.TokenStar {
		return false, ""
	}
	for j++; j < len(item); {
		switch {
		case j+1 < len(item) && starModifierCallWord(item[j]) && item[j+1].Kind == sqlparse.TokenParenClose:
			j += 2
		case keywordIs(item[j], "LIKE"):
			j++
		case keywordIs(item[j], "NOT") && j+1 < len(item) && keywordIs(item[j+1], "LIKE"):
			j += 2
		case keywordIs(item[j], "NOT") && j+1 == len(item):
			return true, "NOT"
		default:
			return false, ""
		}
	}
	if keywordIs(item[len(item)-1], "LIKE") {
		return true, "LIKE"
	}
	return true, ""
}

func starModifierCallWord(tok sqlparse.Token) bool {
	return keywordIs(tok, "EXCLUDE") || keywordIs(tok, "REPLACE") || keywordIs(tok, "RENAME")
}

// lastItemStart is where the list item after the last comma starts.
func lastItemStart(tokens []sqlparse.Token) int {
	i := len(tokens)
	for i > 0 && tokens[i-1].Kind != sqlparse.TokenComma {
		i--
	}
	return i
}

// starModifierCall is the star modifier (EXCLUDE, REPLACE, RENAME) whose
// parentheses hold the cursor, or "".
func starModifierCall(buf []rune, stack []completionFrame) string {
	parent := stack[len(stack)-2].tokens
	if len(parent) < 2 || !starModifierCallWord(parent[len(parent)-1]) {
		return ""
	}
	outer := completionContext{frame: stack[len(stack)-2], selectStart: -1}
	outer.clauseScan(buf)
	if outer.clause != "SELECT" || outer.selectStart < 0 || outer.selectStart > len(parent)-1 {
		return ""
	}
	if star, pending := starModifierTail(keywordProjection(parent[outer.selectStart : len(parent)-1])); !star || pending != "" {
		return ""
	}
	return strings.ToUpper(parent[len(parent)-1].Text)
}

// starModifierArgument classifies the cursor inside modifier mod's
// parentheses, one comma-separated item at a time: EXCLUDE takes a column;
// REPLACE an expression, AS, then the source column it replaces; RENAME a
// column, AS, then a new name, which nothing completes.
func starModifierArgument(buf []rune, mod string, f completionFrame, from int, c *completionContext) {
	c.parenthesized = true
	k := lastItemStart(f.tokens)
	item := f.tokens[k:]
	as := slices.IndexFunc(item, func(t sqlparse.Token) bool { return keywordIs(t, "AS") })
	switch {
	case len(item) == 0 && mod != "REPLACE":
		// a column
	case mod == "EXCLUDE":
		c.only = true // after a column: a comma or the close
	case as < 0:
		// REPLACE's expression, or RENAME's column; either, once whole, takes AS.
		start := f.start
		if k > 0 {
			start = f.tokens[k-1].Start + 1
		}
		if complete, _ := keywordExpressionComplete(buf, start, from, "VALUE"); complete {
			c.choices, c.only = []string{"AS"}, true
		} else {
			c.scalar = true
		}
	case as == len(item)-1 && mod == "REPLACE":
		// the source column it replaces
	default:
		c.only = true // RENAME's new name, or past the target
	}
}
