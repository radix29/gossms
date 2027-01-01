package tui

import (
	"slices"
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// windowContinuationItems is the OVER or WITHIN GROUP a finished call takes
// next; required when nothing else may follow it (a ranking or offset
// function's OVER, an ordered set's WITHIN GROUP), even where the prefix
// matches neither.
func (p *QueryPanel) windowContinuationItems(buf []rune, tokens []sqlparse.Token, query *sqlparse.Query, from, cursor int, prefix string, cc completionContext) (items []editor.CompletionItem, required bool) {
	if cc.only || keywordNextIs(buf, cursor, "OVER") || keywordNextIs(buf, cursor, "WITHIN") {
		return nil, false
	}
	tail := cc.frame.tokens
	if len(tail) < 2 {
		return nil, false
	}
	end := keywordNextToken(buf, tail[len(tail)-1].Start).End
	modifier := keywordIs(tail[len(tail)-1], "NULLS") &&
		(keywordIs(tail[len(tail)-2], "IGNORE") || keywordIs(tail[len(tail)-2], "RESPECT"))
	if modifier {
		tail = tail[:len(tail)-2]
	}
	if len(tail) < 2 || tail[len(tail)-1].Kind != sqlparse.TokenParenClose ||
		keywordNextToken(buf[:from], end).Kind != sqltext.KindEnd {
		return nil, false
	}
	i := len(tail) - 2
	ordered := i >= 3 && keywordIs(tail[i], "GROUP") && keywordIs(tail[i-1], "WITHIN") &&
		tail[i-2].Kind == sqlparse.TokenParenClose
	close := tail[len(tail)-1]
	if ordered {
		close, i = tail[i-2], i-3
	}
	function := tail[i]
	if function.Quoted || i > 0 && tail[i-1].Kind == sqlparse.TokenDot {
		return nil, false
	}
	name := strings.ToUpper(function.Text)
	kind := completionBuiltins[name].kind
	if !ordered && !modifier && (kind&builtinOrdered != 0 || name == "STRING_AGG") {
		// An ordered set's WITHIN GROUP comes first (STRING_AGG's is optional).
		open := keywordNextToken(buf, keywordNextToken(buf, function.Start).End)
		if callEnd, closed := keywordCallEnd(buf, open); !closed || callEnd != close.Start+1 || !p.builtinCompletionSupported(name, false) {
			return nil, false
		}
		required = kind&builtinOrdered != 0
		if !strings.HasPrefix("WITHIN GROUP", strings.ToUpper(prefix)) {
			return nil, required
		}
		item := editor.CompletionItem{Text: "WITHIN GROUP (ORDER BY )", Label: "WITHIN GROUP", Detail: "keyword", CursorOffset: -1, Soft: prefix == ""}
		if from > 0 && !keywordWhitespace(buf[from-1]) {
			item.Text = " " + item.Text
		}
		return []editor.CompletionItem{item}, required
	}
	if kind&builtinWindow == 0 || !p.builtinCompletionSupported(name, false) ||
		ordered != (kind&builtinOrdered != 0) ||
		modifier && !slices.Contains([]string{"LAG", "LEAD", "FIRST_VALUE", "LAST_VALUE"}, name) {
		return nil, false
	}
	open := keywordNextToken(buf, keywordNextToken(buf, function.Start).End)
	callEnd, closed := keywordCallEnd(buf, open)
	if !closed || callEnd != close.Start+1 {
		return nil, false
	}
	if kind&builtinAggregate != 0 && keywordNextIs(buf, open.End, "DISTINCT") {
		return nil, false
	}
	if ordered {
		if !keywordNextIs(buf, callEnd, "WITHIN GROUP") {
			return nil, false
		}
		group := keywordNextToken(buf, keywordNextToken(buf, callEnd).End)
		groupEnd, closed := keywordCallEnd(buf, keywordNextToken(buf, group.End))
		if !closed || groupEnd != tail[len(tail)-1].Start+1 {
			return nil, false
		}
	}
	if modifier && !keywordNextIs(buf, callEnd, "IGNORE NULLS") && !keywordNextIs(buf, callEnd, "RESPECT NULLS") {
		return nil, false
	}
	// Check the call's original frame: WITHIN GROUP changes the later clause
	// scan, but must not hide a valid window continuation.
	callContext := p.analyzeCompletionContext(buf, tokens, query, function.Start)
	if !callContext.frame.analytic {
		return nil, false
	}
	// Only an aggregate goes without OVER; PERCENTILE_CONT is one on Fabric DW alone.
	required = kind&builtinAggregate == 0 && (kind&builtinFabricAggregate == 0 || !p.conn.IsFabricDW())
	if !strings.HasPrefix("OVER", strings.ToUpper(prefix)) {
		return nil, required
	}
	item := completionCallItem(buf, cursor, "OVER", "keyword", false)
	next := keywordNextToken(buf, cursor)
	requiresOrder := kind&builtinPartitionOnly == 0 && kind&(builtinAggregate|builtinFabricAggregate) == 0
	if next.Kind != sqltext.KindPunct || buf[next.Start] != '(' {
		item.Text = "OVER ()"
		if requiresOrder {
			item.Text = "OVER (ORDER BY )"
		}
		item.CursorOffset = -1
	} else if requiresOrder {
		contents := keywordNextToken(buf, next.End)
		if contents.Kind == sqltext.KindPunct && buf[contents.Start] == ')' ||
			contents.Kind == sqltext.KindEnd && strings.TrimSpace(string(buf[next.End:contents.Start])) == "" {
			item.Text = "OVER" + string(buf[cursor:contents.Start]) + "ORDER BY )"
			item.ReplaceAfter = contents.End - cursor
			item.CursorOffset = -1
		}
	}
	if from > 0 && !keywordWhitespace(buf[from-1]) {
		item.Text = " " + item.Text
	}
	item.Soft = prefix == ""
	return []editor.CompletionItem{item}, required
}

func completionCallItem(buf []rune, cursor int, label, detail string, window bool) editor.CompletionItem {
	if completionBuiltins[label].kind&builtinBare != 0 {
		return editor.CompletionItem{Text: label, Label: label, Detail: detail}
	}
	text, after, offset := keywordFunctionTemplate(buf, cursor, label, window)
	return editor.CompletionItem{Text: text, Label: label, Detail: detail, ReplaceAfter: after, CursorOffset: offset}
}

// fabricExists makes a fresh EXISTS subquery FROM-first, as a Fabric
// warehouse takes it: EXISTS (FROM |).
func fabricExists(item editor.CompletionItem, fabric bool) editor.CompletionItem {
	if fabric {
		if body, ok := strings.CutSuffix(item.Text, "(SELECT 1 FROM )"); ok {
			item.Text = body + "(FROM )"
		}
	}
	return item
}

// consumed is an absolute buffer offset; caret is relative to inserted text.
// Keep trivia and existing call contents verbatim when reusing the suffix.
func completionCallEdit(buf []rune, cursor int, label string, rebuild bool) (text string, consumed, caret int, closed bool) {
	text, consumed = completionPhrasePrefix(buf, cursor, label)
	open := keywordNextToken(buf, consumed)
	if open.Kind == sqltext.KindPunct && buf[open.Start] == '(' {
		caret = len([]rune(text)) + open.End - cursor
		if !rebuild && completionBuiltins[label].kind&builtinNoArgs == 0 {
			return text, cursor, caret, true
		}
		end, ok := keywordCallEnd(buf, open)
		if !ok || !rebuild {
			if ok && completionBuiltins[label].kind&builtinNoArgs != 0 {
				caret = len([]rune(text)) + end - cursor
			}
			return text, cursor, caret, ok
		}
		text += string(buf[cursor:end])
		if completionBuiltins[label].kind&builtinNoArgs != 0 {
			caret = len([]rune(text))
		}
		return text, end, caret, true
	}
	text += string(buf[cursor:consumed])
	if label == "OPENROWSET" {
		text += "(BULK '')"
		return text, consumed, len([]rune(text)) - len("')"), true
	}
	if label == "CAST" || label == "TRY_CAST" || label == "PARSE" || label == "TRY_PARSE" {
		text += "( AS )"
		return text, consumed, len([]rune(text)) - len(" AS )"), true
	}
	if label == "CONVERT" || label == "TRY_CONVERT" {
		text += "(, )"
		return text, consumed, len([]rune(text)) - len(", )"), true
	}
	if label == "VALUES" {
		text += " "
	}
	if strings.HasSuffix(label, "EXISTS") && label != "JSON_PATH_EXISTS" {
		text += " (SELECT 1 FROM )" // the caret on the table; fabricExists drops SELECT 1
		return text, consumed, len([]rune(text)) - 1, true
	}
	if args, rest, ok := strings.Cut(builtinSignatures[label].insert, "|"); ok {
		text += args
		caret = len([]rune(text))
		return text + rest, consumed, caret, true
	}
	text += "()"
	caret = len([]rune(text))
	if completionBuiltins[label].kind&builtinNoArgs == 0 {
		caret--
	}
	return text, consumed, caret, true
}

func keywordFunctionTemplate(buf []rune, cursor int, label string, window bool) (text string, replaceAfter, offset int) {
	text, consumed, caret, closed := completionCallEdit(buf, cursor, label, window || completionBuiltins[label].kind&builtinOrdered != 0)
	if !closed {
		return text, consumed - cursor, caret - len([]rune(text))
	}
	appendClause := func(words, template string, focus bool) bool {
		first, _, _ := strings.Cut(words, " ")
		next := keywordNextToken(buf, consumed)
		if next.Kind == sqltext.KindWord {
			word := strings.ToUpper(string(buf[next.Start:next.End]))
			if word != first && strings.HasPrefix(first, word) {
				if focus {
					caret = len([]rune(text)) + next.End - consumed
				}
				return false
			}
		}
		if keywordNextIs(buf, consumed, first) && !keywordNextIs(buf, consumed, words) {
			return false
		}
		if keywordNextIs(buf, consumed, words) {
			pos := consumed
			for range strings.Fields(words) {
				pos = keywordNextToken(buf, pos).End
			}
			open := keywordNextToken(buf, pos)
			end, ok := keywordCallEnd(buf, open)
			if !ok {
				if focus {
					target := open.Start
					if open.Kind == sqltext.KindEnd {
						target = pos
						for target < len(buf) && keywordWhitespace(buf[target]) {
							target++
						}
					} else if open.Kind == sqltext.KindPunct && buf[open.Start] == '(' {
						target = open.End
					}
					caret = len([]rune(text)) + target - consumed
				}
				return false
			}
			if focus {
				caret = len([]rune(text)) + open.End - consumed
			}
			text += string(buf[consumed:end])
			consumed = end
			return true
		}
		text += template
		if focus {
			caret = len([]rune(text)) - 1
		}
		return true
	}
	if completionBuiltins[label].kind&builtinOrdered != 0 {
		if !appendClause("WITHIN GROUP", " WITHIN GROUP (ORDER BY )", false) {
			return text, consumed - cursor, caret - len([]rune(text))
		}
	}
	if window {
		if slices.Contains([]string{"LAG", "LEAD", "FIRST_VALUE", "LAST_VALUE"}, label) {
			modifier := keywordNextToken(buf, consumed)
			if modifier.Kind == sqltext.KindWord {
				word := strings.ToUpper(string(buf[modifier.Start:modifier.End]))
				if strings.HasPrefix("IGNORE", word) || strings.HasPrefix("RESPECT", word) {
					if !keywordNextIs(buf, consumed, "IGNORE NULLS") && !keywordNextIs(buf, consumed, "RESPECT NULLS") {
						return text, consumed - cursor, caret - len([]rune(text))
					}
					end := keywordNextToken(buf, modifier.End).End
					text += string(buf[consumed:end])
					consumed = end
				}
			}
		}
		kind := completionBuiltins[label].kind
		template := " OVER ()"
		if kind&builtinPartitionOnly == 0 && kind&(builtinAggregate|builtinFabricAggregate) == 0 {
			template = " OVER (ORDER BY )"
		}
		appendClause("OVER", template, kind&builtinNoArgs != 0)
	}
	return text, consumed - cursor, caret - len([]rune(text))
}

func keywordCallEnd(buf []rune, open sqltext.Token) (int, bool) {
	if open.Kind != sqltext.KindPunct || buf[open.Start] != '(' {
		return 0, false
	}
	depth := 0
	for pos := open.Start; pos < len(buf); {
		tok, _ := sqltext.Next(buf, pos, len(buf), sqltext.State{})
		if tok.Kind == sqltext.KindEnd {
			break
		}
		pos = tok.End
		if tok.Kind != sqltext.KindPunct {
			continue
		}
		switch buf[tok.Start] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return tok.End, true
			}
		}
	}
	return 0, false
}
