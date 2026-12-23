package tui

import (
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqlparse"
)

// setOption is one session option a standalone SET names. onOff options take
// ON or OFF and can be listed with commas; fabric marks the ones Fabric
// Warehouse documents (each option's "applies to": ANSI_NULLS, XACT_ABORT and
// the like are not among them).
type setOption struct {
	name          string
	onOff, fabric bool
}

// setOptions are offered after a standalone SET, the common ones first.
// Deprecated options (FMTONLY, REMOTE_PROC_TRANSACTIONS) are left out.
var setOptions = []setOption{
	{"NOCOUNT", true, true},
	{"XACT_ABORT", true, false},
	{"ANSI_NULLS", true, false},
	{"QUOTED_IDENTIFIER", true, true},
	{"ANSI_WARNINGS", true, true},
	{"ANSI_PADDING", true, true},
	{"ARITHABORT", true, true},
	{"CONCAT_NULL_YIELDS_NULL", true, true},
	{"IMPLICIT_TRANSACTIONS", true, true},
	{"TRANSACTION ISOLATION LEVEL", false, false},
	{"STATISTICS IO", false, false},
	{"STATISTICS TIME", false, false},
	{"STATISTICS XML", false, false},
	{"STATISTICS PROFILE", false, false},
	{"SHOWPLAN_XML", true, true},
	{"SHOWPLAN_ALL", true, false},
	{"SHOWPLAN_TEXT", true, false},
	{"IDENTITY_INSERT", false, false},
	{"LOCK_TIMEOUT", false, false},
	{"DEADLOCK_PRIORITY", false, false},
	{"ROWCOUNT", false, false},
	{"TEXTSIZE", false, false},
	{"DATEFIRST", false, false},
	{"DATEFORMAT", false, true},
	{"LANGUAGE", false, true},
	{"CONTEXT_INFO", false, false},
	{"ANSI_DEFAULTS", true, true},
	{"ANSI_NULL_DFLT_ON", true, true},
	{"ANSI_NULL_DFLT_OFF", true, true},
	{"ARITHIGNORE", true, true},
	{"NUMERIC_ROUNDABORT", true, true},
	{"CURSOR_CLOSE_ON_COMMIT", true, false},
	{"FORCEPLAN", true, false},
	{"NOEXEC", true, false},
	{"PARSEONLY", true, true},
	{"QUERY_GOVERNOR_COST_LIMIT", false, false},
}

// setStatementChoices completes a standalone SET statement (tokens is the
// statement, read up to from): its options, then ON/OFF or the option's own
// values. handled is false for SET @variable, which is an assignment, for
// IDENTITY_INSERT's table name, which the catalog answers, and for the SET of
// UPDATE or ALTER (… DATABASE, … TABLE), which is not this statement. Once the
// option is finished ("SET NOCOUNT ON\n|") the next statement's words answer,
// a function's own after an ELSE.
func setStatementChoices(buf []rune, tokens []sqlparse.Token, from int, fabric, function bool) (choices []string, handled bool) {
	end := 0
	for end < len(tokens) && tokens[end].Start < from {
		end++
	}
	set := standaloneSet(tokens[:end])
	if set < 0 {
		return nil, false
	}
	rest := tokens[set+1 : end]
	// A routine body is one statement here: a ';' or a later statement word
	// ("SET NOCOUNT ON; SELECT …") means the cursor has left the SET.
	for i, tok := range rest {
		if statementLeader(tok) {
			return nil, false
		}
		if keywordIs(tok, "ELSE") || keywordIs(tok, "END") {
			if i < len(rest)-1 {
				return nil, false
			}
			// The ON of "SET NOCOUNT ON ELSE" would read as a join's ON.
			if keywordIs(tok, "ELSE") {
				return controlBodyChoices(buf, rest[i:], from, fabric, function)
			}
			return statementKeywordChoices(fabric), true
		}
	}
	for pos := tokens[set].Start; ; {
		tok := keywordNextToken(buf[:from], pos)
		if tok.Kind == sqltext.KindEnd {
			break
		}
		if tok.Kind == sqltext.KindPunct && buf[tok.Start] == ';' {
			return nil, false
		}
		pos = tok.End
	}
	options := func(onOffOnly bool) []string {
		var names []string
		for _, o := range setOptions {
			if (!fabric || o.fabric) && (!onOffOnly || o.onOff) {
				names = append(names, o.name)
			}
		}
		return names
	}
	// finished: the option is complete, so the next statement starts here,
	// or the END of a block still open, or the ELSE of the IF whose body
	// this SET is.
	finished := func() ([]string, bool) {
		choices := statementKeywordChoices(fabric)
		open := 0
		for i, tok := range tokens[:set] {
			switch {
			case keywordIs(tok, "BEGIN"):
				if next := tokens[i+1]; !keywordIs(next, "TRAN") && !keywordIs(next, "TRANSACTION") &&
					!keywordIs(next, "DISTRIBUTED") {
					open++
				}
			case keywordIs(tok, "CASE"):
				open++
			case keywordIs(tok, "END"):
				open--
			}
		}
		if open > 0 {
			choices = append(choices, "END")
		}
		depth := 0
	scan:
		for i := set - 1; i >= 0; i-- {
			switch tok := tokens[i]; {
			case tok.Kind == sqlparse.TokenParenClose:
				depth++
			case tok.Kind == sqlparse.TokenParenOpen:
				depth--
			case depth != 0:
			case keywordIs(tok, "IF"):
				choices = append(choices, "ELSE")
				break scan
			case keywordIs(tok, "ELSE"), keywordIs(tok, "BEGIN"), keywordIs(tok, "END"), statementLeader(tok):
				break scan
			}
		}
		return choices, true
	}
	if len(rest) == 0 {
		return options(false), true
	}
	if rest[0].Quoted || sqlparse.HasSigil(rest[0].Text) {
		return nil, false
	}
	last := rest[len(rest)-1]
	onOff := []string{"ON", "OFF"}
	switch strings.ToUpper(rest[0].Text) {
	case "TRANSACTION":
		switch {
		case len(rest) == 1:
			return []string{"ISOLATION LEVEL"}, true
		case len(rest) == 2 && keywordIs(last, "ISOLATION"):
			return []string{"LEVEL"}, true
		case len(rest) == 3:
			return []string{"READ UNCOMMITTED", "READ COMMITTED", "REPEATABLE READ", "SNAPSHOT", "SERIALIZABLE"}, true
		case len(rest) == 4 && keywordIs(last, "READ"):
			return []string{"UNCOMMITTED", "COMMITTED"}, true
		case len(rest) == 4 && keywordIs(last, "REPEATABLE"):
			return []string{"READ"}, true
		}
		return finished()
	case "STATISTICS":
		if last.Kind == sqlparse.TokenComma || len(rest) == 1 {
			return []string{"IO", "TIME", "XML", "PROFILE"}, true
		}
		if keywordIs(last, "ON") || keywordIs(last, "OFF") {
			return finished()
		}
		return onOff, true
	case "IDENTITY_INSERT":
		if len(rest) == 1 || last.Kind == sqlparse.TokenDot {
			return nil, false
		}
		if keywordIs(last, "ON") || keywordIs(last, "OFF") {
			return finished()
		}
		return onOff, true
	case "DEADLOCK_PRIORITY":
		if len(rest) == 1 {
			return []string{"LOW", "NORMAL", "HIGH"}, true
		}
		return finished()
	case "DATEFORMAT":
		if len(rest) == 1 {
			return []string{"MDY", "DMY", "YMD", "YDM", "MYD", "DYM"}, true
		}
		return finished()
	}
	switch {
	case last.Kind == sqlparse.TokenComma:
		return options(true), true
	case keywordIs(last, "ON") || keywordIs(last, "OFF"):
		return finished()
	}
	for _, o := range setOptions {
		if o.onOff && keywordIs(last, o.name) {
			return onOff, true
		}
	}
	// An option and its value (LOCK_TIMEOUT 5000, LANGUAGE us_english) are
	// complete; an option alone awaits its value, which no name answers.
	if len(rest) >= 2 {
		return finished()
	}
	return nil, true
}

// standaloneSet is the index of the last SET outside parentheses when it starts
// a statement of its own, or -1. The word before it at that depth decides:
// UPDATE or ALTER own their SET; nothing, or a control-of-flow word or a
// routine's AS, leaves it standalone ("IF @a = 1 SET NOCOUNT ON").
func standaloneSet(tokens []sqlparse.Token) int {
	depth, set := 0, -1
	for i := len(tokens) - 1; i >= 0; i-- {
		switch tok := tokens[i]; {
		case tok.Kind == sqlparse.TokenParenClose:
			depth++
		case tok.Kind == sqlparse.TokenParenOpen:
			depth--
			if depth < 0 {
				// Inside an open "(": a foreign key's ON DELETE SET, not a statement.
				return -1
			}
		case depth != 0:
		case set < 0:
			if keywordIs(tok, "SET") {
				set = i
			}
		case keywordIs(tok, "UPDATE"), keywordIs(tok, "ALTER"), keywordIs(tok, "DELETE") && i == set-1:
			// UPDATE and ALTER own their SET; so does a foreign key's ON DELETE.
			return -1
		case keywordIs(tok, "IF"), keywordIs(tok, "WHILE"), keywordIs(tok, "BEGIN"), keywordIs(tok, "TRY"),
			keywordIs(tok, "CATCH"), keywordIs(tok, "ELSE"), keywordIs(tok, "AS"):
			return set
		}
	}
	return set
}
