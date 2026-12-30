package tui

import (
	"strings"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// completion_order_by.go offers a select list's own names where ORDER BY takes
// them (sqlparse.OrderNamesAt).

// selectAliasDetail is a select list alias's Detail.
const selectAliasDetail = "alias"

// orderNamesAt is sqlparse.OrderNamesAt for pos; a qualified name is never an
// alias.
func orderNamesAt(pos *completionPosition) (sqlparse.OrderNames, bool) {
	if pos.hasQualifier || len(pos.chain) > 0 || pos.memberAccess {
		return sqlparse.OrderNames{}, false
	}
	return sqlparse.OrderNamesAt(pos.stmt, pos.stmtTokens, pos.scope.Query, pos.at, pos.forwardFrom)
}

// orderColumns is the columns q, a set operation's first branch, returns, less
// those it gives no certain name.
func orderColumns(rc resolveCtx, q *sqlparse.Query, buf []rune) []gosmo.CatalogColumn {
	named := *q
	named.Select = q.NamedItems(buf)
	if len(named.Select) == 0 {
		return nil
	}
	named.From = nil
	for _, ref := range q.From {
		if !ref.Into {
			named.From = append(named.From, ref)
		}
	}
	return queryColumns(rc, &named)
}

// orderAliasItems is q's select list aliases, less those rels already offer a
// column of the same name for.
func (p *QueryPanel) orderAliasItems(q *sqlparse.Query, buf []rune, rels []relation, collation, prefix string) []editor.CompletionItem {
	seen := newNameSet(collation)
	for _, rel := range rels {
		for _, col := range rel.columns() {
			seen.Add(col.Name)
		}
	}
	pl := strings.ToLower(prefix)
	var items []editor.CompletionItem
	for _, it := range q.NamedItems(buf) {
		if it.Alias == "" || seen.Has(it.Alias) {
			continue
		}
		seen.Add(it.Alias)
		if ok, partial := nameMatch(it.Alias, pl); ok {
			items = append(items, editor.CompletionItem{Text: gosmo.QuoteNameIfNeeded(it.Alias), Label: it.Alias,
				Detail: selectAliasDetail, Icon: p.columnIcon(), Partial: partial})
		}
	}
	return items
}
