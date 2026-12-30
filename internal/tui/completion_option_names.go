package tui

import (
	"slices"
	"strings"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// optionNameItems is the catalog names the option being typed, item, takes
// after its words: a history table, a full-text stoplist, or the filegroup or
// partition scheme MOVE TO names. Only where options has that option.
func (p *QueryPanel) optionNameItems(pos *completionPosition, post *completionPost, item []string, options []setOption) []editor.CompletionItem {
	after := func(name string) bool {
		words := strings.Fields(name)
		return slices.ContainsFunc(options, func(o setOption) bool { return o.name == name }) && len(item) >= len(words) &&
			slices.Equal(item[:len(words)], words) && (len(item) == len(words) || pos.hasQualifier)
	}
	history, stoplist, move := after("HISTORY_TABLE ="), after("STOPLIST ="), after("MOVE TO")
	if !history && !stoplist && !move || p.conn.IsFabricDW() || pos.state != sqlparse.LexNormal {
		return nil
	}
	inv, wait := p.ddlInventory(post)
	if inv == nil {
		return wait
	}
	if history {
		return historyTableItems(pos, inv)
	}
	kind := "filegroups"
	if stoplist {
		kind = "FULLTEXT STOPLIST"
	}
	all, loading := p.securityNames(kind)
	names := slices.DeleteFunc(slices.Clone(all), func(n securityName) bool {
		return move && n.class != "FILEGROUP" && n.class != "PARTITION SCHEME"
	})
	return p.securityNameCandidates(pos, names, pos.chain, nil, loading, inv.collation)
}

// historyTableItems is the database's tables as HISTORY_TABLE takes them,
// schema-qualified, or those of the schema typed. It may also name a table to
// be created, so nothing typed is taken from it: Enter does not commit the
// first one (Soft).
func historyTableItems(pos *completionPosition, inv *completionInventory) []editor.CompletionItem {
	if len(pos.chain) > 1 {
		return nil
	}
	var items []editor.CompletionItem
	for _, o := range inv.catalog.Objects {
		if o.Type != gosmo.CatalogTable || len(pos.chain) == 1 && !inv.sameName(pos.chain[0], o.Schema) {
			continue
		}
		ok, partial := nameMatch(o.Name, strings.ToLower(pos.prefix))
		if !ok {
			continue
		}
		text, label := gosmo.QuoteNameIfNeeded(o.Name), o.Name
		if len(pos.chain) == 0 {
			text, label = gosmo.QuoteNameIfNeeded(o.Schema)+"."+text, o.Schema+"."+o.Name
		}
		items = append(items, editor.CompletionItem{Text: text, Label: label, Detail: "table", Partial: partial,
			Soft: pos.prefix == ""})
	}
	sortCompletionItems(items)
	return items
}
