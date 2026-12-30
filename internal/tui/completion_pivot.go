package tui

import (
	"slices"
	"strings"

	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// pivotAggregates are the built-in aggregates a PIVOT takes (CHECKSUM_AGG and
// STRING_AGG it refuses, Msg 406: pivotAggregateType).
var pivotAggregates = []string{"SUM", "COUNT", "AVG", "MIN", "MAX", "COUNT_BIG", "STDEV", "STDEVP", "VAR", "VARP"}

// pivotCandidates answers inside a PIVOT/UNPIVOT clause still being typed,
// which the query parser cannot read yet:
//
//	PIVOT   ( <aggregate> ( <column> ) FOR <column> IN ( values ) )
//	UNPIVOT ( new_value FOR new_name IN ( <column>, … ) )
//
// A column is one of the scope's sources, the clause's input; the aggregate
// is a built-in call. A new name or a pivoted value is the user's own, so
// nothing is offered there rather than the table list.
func (p *QueryPanel) pivotCandidates(pos *completionPosition) ([]editor.CompletionItem, bool) {
	if pos.state != sqlparse.LexNormal || pos.hasQualifier || len(pos.chain) > 0 || pos.memberAccess ||
		sqlparse.HasSigil(pos.prefix) {
		return nil, false
	}
	var toks []sqlparse.Token
	var open []int // indexes of the '(' still open at the cursor
	for _, tok := range pos.stmtTokens {
		if tok.Start >= pos.at {
			break
		}
		switch tok.Kind {
		case sqlparse.TokenParenOpen:
			open = append(open, len(toks))
		case sqlparse.TokenParenClose:
			if len(open) > 0 {
				open = open[:len(open)-1]
			}
		}
		toks = append(toks, tok)
	}
	// The clause's own '(' is the innermost one open, or the one around it
	// (an aggregate's argument list, an IN list).
	depth := 0
	clause := -1
	for d := 1; d <= 2 && d <= len(open); d++ {
		if i := open[len(open)-d]; i > 0 && pivotKeyword(toks[i-1]) != "" {
			depth, clause = d, i
			break
		}
	}
	if clause < 0 {
		return nil, false
	}
	unpivot := pivotKeyword(toks[clause-1]) == "UNPIVOT"
	// The clause's own level: FOR, IN and the '(' each list opens with.
	var level []sqlparse.Token
	nest := 0
	for _, tok := range toks[clause+1:] {
		if nest == 0 {
			level = append(level, tok)
		}
		switch tok.Kind {
		case sqlparse.TokenParenOpen:
			nest++
		case sqlparse.TokenParenClose:
			nest--
		}
	}
	forAt := slices.IndexFunc(level, func(tok sqlparse.Token) bool { return !tok.Quoted && strings.EqualFold(tok.Text, "FOR") })
	inAt := slices.IndexFunc(level, func(tok sqlparse.Token) bool { return keywordIs(tok, "IN") })
	keyword := func(word string) ([]editor.CompletionItem, bool) {
		if !strings.HasPrefix(word, strings.ToUpper(pos.prefix)) {
			return nil, true
		}
		return []editor.CompletionItem{{Text: word, Label: word, Detail: "keyword", AppendSpace: true,
			Soft: strings.EqualFold(pos.prefix, word)}}, true
	}
	if depth == 2 {
		list := open[len(open)-1]
		switch {
		case list > 0 && keywordIs(toks[list-1], "IN") && !unpivot:
			return nil, true // the values to spread are the user's: [2024], [2025]
		case list > 0 && keywordIs(toks[list-1], "IN"):
			listed := map[string]bool{}
			for _, tok := range toks[list+1:] {
				if tok.Kind == sqlparse.TokenIdent {
					listed[strings.ToLower(tok.Text)] = true
				}
			}
			return p.pivotSourceColumns(pos, clause-1, listed)
		case forAt < 0 && !unpivot:
			return p.pivotSourceColumns(pos, clause-1, nil) // SUM(|)
		}
		return nil, false
	}
	switch {
	case forAt < 0 && len(level) == 0 && unpivot:
		return nil, true // the new value column's name
	case forAt < 0 && len(level) == 0:
		var items []editor.CompletionItem
		for _, name := range pivotAggregates {
			if strings.HasPrefix(name, strings.ToUpper(pos.prefix)) {
				items = append(items, completionCallItem(pos.buf, pos.upTo, name, "function", false))
			}
		}
		return items, true
	case forAt < 0:
		return keyword("FOR")
	case forAt == len(level)-1:
		if unpivot {
			return nil, true // the new name column's name
		}
		return p.pivotSourceColumns(pos, clause-1, nil)
	case inAt < 0:
		return keyword("IN")
	}
	return nil, true
}

// pivotKeyword is PIVOT or UNPIVOT for a bare word spelling one, else "".
func pivotKeyword(tok sqlparse.Token) string {
	if tok.Quoted || tok.Kind != sqlparse.TokenIdent && tok.Kind != sqlparse.TokenKeyword {
		return ""
	}
	if word := strings.ToUpper(tok.Text); word == "PIVOT" || word == "UNPIVOT" {
		return word
	}
	return ""
}

// pivotSourceColumns offers the columns of the sources in scope before the
// PIVOT/UNPIVOT keyword at stmtTokens-relative index kw, less the ones listed.
func (p *QueryPanel) pivotSourceColumns(pos *completionPosition, kw int, listed map[string]bool) ([]editor.CompletionItem, bool) {
	inv := p.app.ensureCompletionInventory(p.conn, p.database, p.openedAt)
	if inv.loading {
		return []editor.CompletionItem{loadingCompletionItem}, true
	}
	if inv.err != nil || inv.catalog == nil {
		return nil, true
	}
	// The source ends at the keyword: parsed without the half-typed clause,
	// the query's refs are what the clause reads.
	before := pos.stmtTokens[:kw]
	scope := sqlparse.ScopeAt(before, pos.stmtTokens[kw].Start)
	refs := scope.Query.FromRefs()
	if scope.Query == nil {
		refs = sqlparse.ParseFromScope(before)
	}
	var bindings []sqlparse.Binding
	if sqlparse.ContainsSigil(pos.buf, 0) {
		bindings = p.completionBatch.Bindings(pos.req.Lines, pos.buf, pos.req.Row)
	}
	var pending bool
	rels := resolveRefs(p.panelResolveCtx(inv, scope.CTEs, bindings, &pending), refs)
	if pending && len(rels) == 0 {
		return []editor.CompletionItem{loadingCompletionItem}, true
	}
	var cols []editor.CompletionItem
	for _, rel := range rels {
		for _, item := range p.columnItemsFor(rel.columns(), pos.prefix) {
			if !listed[strings.ToLower(item.Label)] && !slices.ContainsFunc(cols, func(c editor.CompletionItem) bool {
				return strings.EqualFold(c.Label, item.Label)
			}) {
				cols = append(cols, item)
			}
		}
	}
	return cols, true
}
