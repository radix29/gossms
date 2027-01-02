package tui

import (
	"strings"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// completion_call_options.go is what a procedure call takes past its
// parameters' names: "EXEC p @a = |" a value, "EXEC p WITH |" the options, run
// on 2016 and 2025 and documented for the other platforms, a Warehouse included.

var (
	optRecompile = setOption{name: "RECOMPILE", on: settingAll, bare: true}
	// Its third form is a group, "RESULT SETS ((a int))".
	optResultSets = setOption{name: "RESULT SETS", on: settingAll, values: []string{"NONE", "UNDEFINED"}}
)

// callPlaceCandidates answers at a named argument's value and in a call's WITH
// options.
func (p *QueryPanel) callPlaceCandidates(pos *completionPosition, post *completionPost) ([]editor.CompletionItem, bool) {
	if pos.state != sqlparse.LexNormal || pos.hasQualifier || len(pos.chain) > 0 || pos.memberAccess {
		return nil, false
	}
	place, l := p.completionBatch.CallPlace(pos.req.Lines, pos.buf, pos.req.Row, pos.at)
	switch place {
	case sqlparse.CallValue:
		return p.callValueItems(pos, post), true
	case sqlparse.CallOptions:
		words, complete := optionWords(p.serverOptions(optionLists[l.Owner]), l.Items, false)
		if complete && pos.prefix != "" {
			// A word past a whole option begins the next statement; the splitter
			// reads this WITH as a CTE's, so no later phase would know.
			words = append(words, statementKeywordChoices(p.conn.IsFabricDW())...)
		}
		return securityKeywordItems(pos, words), true
	}
	return nil, false
}

// callValueItems is a constant or a variable: the server takes no expression, so
// no function or column, as an argument. A name starting with '@' is
// variableCandidates', which adds the @@ functions.
func (p *QueryPanel) callValueItems(pos *completionPosition, post *completionPost) []editor.CompletionItem {
	items := append(p.variableValueItems(pos, post), stringLiteralItems(pos.prefix)...)
	typed := strings.ToUpper(pos.prefix)
	for _, word := range []string{"DEFAULT", "NULL"} {
		if strings.HasPrefix(word, typed) {
			items = append(items, editor.CompletionItem{Text: word, Label: word, Detail: "keyword", Soft: word == typed})
		}
	}
	return items
}

// variableValueItems is the batch's scalar variables, offered before anything
// is typed.
func (p *QueryPanel) variableValueItems(pos *completionPosition, post *completionPost) []editor.CompletionItem {
	if pos.prefix != "" {
		return nil
	}
	var items []editor.CompletionItem
	vars, _ := p.completionBatch.Variables(pos.req.Lines, pos.buf, pos.req.Row, pos.pre.BatchStart, pos.at)
	post.collation = serverCollation(p.conn)
	seen := map[string]bool{}
	for _, v := range vars {
		if key := gosmo.NameKey(post.collation, v.Name); !v.Table && !seen[key] {
			seen[key] = true
			items = append(items, editor.CompletionItem{Text: v.Name, Label: v.Name, Detail: v.Type, Icon: p.columnIcon()})
		}
	}
	sortCompletionItems(items)
	return items
}

// stringLiteralItems is the empty string literals, plain and N-prefixed,
// matching prefix, the caret between the quotes.
func stringLiteralItems(prefix string) []editor.CompletionItem {
	var items []editor.CompletionItem
	for _, literal := range []string{"''", "N''"} {
		if strings.HasPrefix(literal, strings.ToUpper(prefix)) {
			items = append(items, editor.CompletionItem{Text: literal, Label: literal, Detail: "string", CursorOffset: -1})
		}
	}
	return items
}
