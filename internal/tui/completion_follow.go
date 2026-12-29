package tui

import (
	"slices"
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqlparse"
)

// statementFollowChoices completes the fixed words that follow a statement's
// leading keyword or a set operator, positions the clause analysis knows
// nothing about: COMMIT TRAN, TRUNCATE TABLE, WAITFOR DELAY, MERGE INTO,
// UNION ALL SELECT, and the statement a WITH's common table expressions
// lead into. sourceComplete is false only where a table name may follow
// directly (MERGE dbo.t), so the catalog still answers there.
func statementFollowChoices(tokens []sqlparse.Token, fabric bool) (choices []string, sourceComplete, ok bool) {
	n := len(tokens)
	if n == 0 {
		return nil, false, false
	}
	last := tokens[n-1]
	switch {
	case keywordIs(last, "UNION"):
		return []string{"ALL", "SELECT"}, true, true
	case keywordIs(last, "EXCEPT"), keywordIs(last, "INTERSECT"),
		keywordIs(last, "ALL") && n >= 2 && keywordIs(tokens[n-2], "UNION"):
		return []string{"SELECT"}, true, true
	case n >= 4 && keywordIs(tokens[0], "WITH") && last.Kind == sqlparse.TokenParenClose && keywordIs(tokens[n-2], "AS") &&
		!slices.ContainsFunc(tokens[1:n-1], func(tok sqlparse.Token) bool {
			// Still in the CTE list: a WINDOW w AS (…) of the main query also ends "AS )".
			return keywordIs(tok, "SELECT") || keywordIs(tok, "INSERT") || keywordIs(tok, "UPDATE") ||
				keywordIs(tok, "DELETE") || keywordIs(tok, "MERGE")
		}):
		return []string{"SELECT", "INSERT", "UPDATE", "DELETE", "MERGE"}, true, true
	}
	if n != 1 {
		return nil, false, false
	}
	switch {
	case keywordIs(last, "COMMIT"), keywordIs(last, "ROLLBACK"):
		return append([]string{"TRAN", "TRANSACTION"}, statementKeywordChoices(fabric)...), true, true
	case keywordIs(last, "SAVE") && !fabric:
		return []string{"TRAN", "TRANSACTION"}, true, true
	case keywordIs(last, "TRUNCATE"):
		return []string{"TABLE"}, true, true
	case keywordIs(last, "WAITFOR"):
		return []string{"DELAY", "TIME"}, true, true
	case keywordIs(last, "MERGE"):
		return []string{"INTO"}, false, true
	}
	return nil, false, false
}

// clauseTemplate is what follows a keyword completed whole, "|" marking the
// caret: OFFSET's row count, FETCH NEXT's, WAITFOR's quoted delay or time
// (TIME is a data type everywhere else), and the header a CREATE [OR ALTER]
// FUNCTION, VIEW or PROCEDURE shares whatever its body, or CREATE STATISTICS'
// (a line break takes the statement's indent).
func clauseTemplate(label string, tokens []sqlparse.Token) string {
	switch label {
	case "OFFSET":
		return " | ROWS"
	case "FETCH NEXT":
		return " | ROWS ONLY"
	case "DELAY", "TIME":
		if len(tokens) == 1 && keywordIs(tokens[0], "WAITFOR") {
			return " '|'"
		}
	case "FUNCTION", "VIEW", "PROCEDURE", "PROC", "STATISTICS":
		create := len(tokens) == 1 && keywordIs(tokens[0], "CREATE") ||
			len(tokens) == 3 && keywordIs(tokens[0], "CREATE") && keywordIs(tokens[1], "OR") && keywordIs(tokens[2], "ALTER")
		switch {
		case !create:
		case label == "FUNCTION":
			return " | ()\nRETURNS\nAS"
		case label == "VIEW":
			return " |\nAS"
		case label == "STATISTICS":
			return " |\nON "
		default:
			return " |\nAS BEGIN\n\nEND"
		}
	}
	return ""
}

// statementFinalWords end a statement, so nothing follows them to commit:
// fully typed, Enter after them breaks the line instead of adding a space.
var statementFinalWords = map[string]bool{"ON": true, "OFF": true, "TRAN": true, "TRANSACTION": true,
	"END": true, "BREAK": true, "CONTINUE": true, "COMMIT": true, "ROLLBACK": true, "GO": true}

// completionLineTailEmpty reports whether only blanks follow cursor on its
// line: a template that writes whole lines would otherwise duplicate the text
// already there ("ORDER BY Id | 5 ROWS").
func completionLineTailEmpty(buf []rune, cursor int) bool {
	for i := cursor; i < len(buf); i++ {
		switch buf[i] {
		case ' ', '\t':
		case '\n', '\r':
			return true
		default:
			return false
		}
	}
	return true
}

// unmatchedEndFollows reports an END after cursor that no later BEGIN or CASE
// opens: the block it closes is already written, so BEGIN completes alone.
// The scan stops at a GO, which ends the batch.
func unmatchedEndFollows(buf []rune, cursor int) bool {
	depth := 0
	for pos, n := cursor, 0; n < 20000; n++ {
		tok, _ := sqltext.Next(buf, pos, len(buf), sqltext.State{})
		if tok.Kind == sqltext.KindEnd {
			return false
		}
		pos = tok.End
		if tok.Kind != sqltext.KindWord {
			continue
		}
		switch strings.ToUpper(string(buf[tok.Start:tok.End])) {
		case "BEGIN":
			if !keywordNextIs(buf, tok.End, "TRAN") && !keywordNextIs(buf, tok.End, "TRANSACTION") &&
				!keywordNextIs(buf, tok.End, "DISTRIBUTED") {
				depth++
			}
		case "CASE":
			depth++
		case "END":
			if depth--; depth < 0 {
				return true
			}
		case "GO":
			return false
		}
	}
	return false
}
