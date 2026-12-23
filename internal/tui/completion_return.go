package tui

import (
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// returnValueCandidates answers where an operand goes in the RETURN of a scalar
// function or a procedure: the scalar built-ins, the schemas and the scalar UDFs, or after
// "schema." that schema's UDFs. RETURN is no clause to the statement scan,
// which would read the position as part of the statement above it, so this
// goes first. Inside the value's parentheses and CASE the general path answers.
func (p *QueryPanel) returnValueCandidates(pos *completionPosition, post *completionPost) ([]editor.CompletionItem, bool) {
	if len(pos.routine) == 0 || sqlparse.HasSigil(pos.prefix) || len(pos.chain) > 0 && sqlparse.HasSigil(pos.chain[0]) {
		return nil, false
	}
	// Classify before the qualifier: the '.' would hide what precedes it.
	tokens, at := aheadOfQualifier(pos.routine, pos.at)
	start, ok := sqlparse.ReturnValueAt(pos.buf, tokens, at)
	if !ok {
		return nil, false
	}
	complete, last := keywordExpressionComplete(pos.buf, start, at, "VALUE")
	if complete || last.Kind == sqltext.KindPunct && (pos.buf[last.Start] == ':' || pos.buf[last.Start] == '.') {
		return nil, false // past the operand, or a member of one
	}
	if len(pos.chain) > 1 {
		return nil, true // a UDF in another database has no inventory to come from
	}
	if len(pos.chain) == 0 && pos.state == sqlparse.LexNormal {
		post.keywords = p.scalarOperandItems(pos)
		post.keywordsNoPrefix = pos.prefix == ""
	}
	inv := p.app.ensureCompletionInventory(p.conn, p.database)
	if inv.loading {
		return []editor.CompletionItem{loadingCompletionItem}, true
	}
	if inv.err != nil || inv.catalog == nil {
		return nil, true
	}
	post.collation = inv.collation
	items := p.scalarFunctionCandidates(inv, pos.qualifier, pos.prefix, pos.buf, pos.forwardFrom)
	if len(pos.chain) == 0 {
		items = append(p.schemaItems(inv.catalog.Schemas, strings.ToLower(pos.prefix)), items...)
	}
	return items, true
}

// aheadOfQualifier is tokens, those before offset at, without the "a.b." that
// ends them, and the offset the qualified name starts at.
func aheadOfQualifier(tokens []sqlparse.Token, at int) ([]sqlparse.Token, int) {
	for n := len(tokens); n >= 2 && tokens[n-1].Kind == sqlparse.TokenDot; n = len(tokens) {
		all := tokens
		tokens = tokens[:n-1]
		if tokens[n-2].Kind == sqlparse.TokenIdent {
			tokens = tokens[:n-2]
		}
		at = all[len(tokens)].Start
	}
	return tokens, at
}

// scalarOperandItems is CASE and the scalar built-ins the connection has.
func (p *QueryPanel) scalarOperandItems(pos *completionPosition) []editor.CompletionItem {
	var items []editor.CompletionItem
	if strings.HasPrefix("CASE", strings.ToUpper(pos.prefix)) {
		items = append(items, caseCompletionItem(pos.buf, pos.upTo))
	}
	for _, item := range expressionCompletionItems(pos.buf, pos.upTo, pos.prefix, completionContext{scalar: true}, p.conn.IsFabricDW(), nil) {
		if p.builtinCompletionSupported(item.Label, false) {
			items = append(items, item)
		}
	}
	return items
}
