package tui

import (
	"slices"
	"strings"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// completion_table_hints.go is the hints in a table reference's WITH (...).
// sqlparse.TableHintsAt reads the statement. Which hint goes where, and which
// two conflict, was run on 2016, 2017 and 2025, but for SNAPSHOT (needs a
// memory-optimized table) and the BULK ones. A Fabric Warehouse documents only
// query and join hints, so it is offered none.

var (
	sourceHints = []string{"FORCESCAN", "FORCESEEK", "HOLDLOCK", "INDEX", "NOEXPAND", "NOLOCK", "NOWAIT", "PAGLOCK",
		"READCOMMITTED", "READCOMMITTEDLOCK", "READPAST", "READUNCOMMITTED", "REPEATABLEREAD", "ROWLOCK", "SERIALIZABLE",
		"SNAPSHOT", "SPATIAL_WINDOW_MAX_CELLS =", "TABLOCK", "TABLOCKX", "UPDLOCK", "XLOCK"}
	// A target takes no dirty read, and only MERGE's an access path.
	mergeHints = withoutWords(sourceHints, "NOEXPAND", "NOLOCK", "READUNCOMMITTED", "SPATIAL_WINDOW_MAX_CELLS =")
	// Msg 1069, 10724 and 10745.
	updateHints = withoutWords(mergeHints, "FORCESCAN", "FORCESEEK", "INDEX")
	// Msg 4140 and 4102. bulkHints are added where the source is a file.
	insertHints = slices.Sorted(slices.Values(append(withoutWords(updateHints, "READCOMMITTEDLOCK", "READPAST"), bulkHints...)))

	// bulkHints are Msg 8171 but in INSERT ... SELECT FROM OPENROWSET(BULK ...).
	bulkHints = []string{"IGNORE_CONSTRAINTS", "IGNORE_TRIGGERS", "KEEPDEFAULTS", "KEEPIDENTITY"}

	// bareHints are the hints a source takes without WITH, alone (a comma list
	// there is read as arguments, Msg 207): run on 2025.
	bareHints = []string{"HOLDLOCK", "NOEXPAND", "NOLOCK", "NOWAIT", "PAGLOCK", "READCOMMITTED", "READCOMMITTEDLOCK",
		"READPAST", "READUNCOMMITTED", "REPEATABLEREAD", "ROWLOCK", "SERIALIZABLE", "SNAPSHOT", "TABLOCK", "TABLOCKX",
		"UPDLOCK", "XLOCK"}

	// hintConflicts are the hints of which a table takes one (Msg 1047, 650 and
	// 10746). HOLDLOCK is SERIALIZABLE and NOLOCK is READUNCOMMITTED: the server
	// takes both of a pair, which says nothing more than one.
	hintConflicts = [][]string{
		{"HOLDLOCK", "NOLOCK", "READCOMMITTED", "READCOMMITTEDLOCK", "READUNCOMMITTED", "REPEATABLEREAD", "SERIALIZABLE"},
		{"HOLDLOCK", "NOLOCK", "READPAST", "READUNCOMMITTED", "SERIALIZABLE"},
		{"NOLOCK", "PAGLOCK", "READUNCOMMITTED", "ROWLOCK", "TABLOCK", "TABLOCKX"},
		{"NOLOCK", "READUNCOMMITTED", "UPDLOCK", "XLOCK"},
		{"FORCESCAN", "FORCESEEK"},
	}
)

func withoutWords(words []string, drop ...string) []string {
	return slices.DeleteFunc(slices.Clone(words), func(w string) bool { return slices.Contains(drop, w) })
}

func hintOptions(names []string) []setOption {
	options := make([]setOption, len(names))
	for i, name := range names {
		options[i] = setOption{name: name, on: settingSQLServer, bare: name != "SPATIAL_WINDOW_MAX_CELLS ="}
	}
	return options
}

// tableHintCandidates answers inside a table reference's WITH (...): the hints
// the table takes there beside those listed before the cursor, and the table's
// indexes where INDEX or FORCESEEK names one, and that index's key columns in
// FORCESEEK's inner group. Inside any other group it offers nothing.
func (p *QueryPanel) tableHintCandidates(pos *completionPosition, post *completionPost) ([]editor.CompletionItem, bool) {
	l, ok := sqlparse.TableHintsAt(pos.buf, pos.tokens, pos.at)
	if !ok {
		return p.bareHintCandidates(pos, post)
	}
	if len(l.Path) == 2 && len(l.Path[0]) == 1 && l.Path[0][0] == "FORCESEEK" &&
		(l.Owner == sqlparse.OptionsHintSource || l.Owner == sqlparse.OptionsHintMerge) {
		return p.hintKeyItems(pos, post, l), true
	}
	if hint := indexHintAt(l); hint != "" {
		return p.hintIndexItems(pos, post, l, hint), true
	}
	if len(l.Path) > 0 || sqlparse.HasSigil(pos.prefix) {
		return nil, true
	}
	bulk := slices.ContainsFunc(pos.stmtTokens, func(tok sqlparse.Token) bool { return keywordIs(tok, "OPENROWSET") })
	options := slices.DeleteFunc(p.serverOptions(optionLists[l.Owner]), func(o setOption) bool {
		if !bulk && slices.Contains(bulkHints, o.name) {
			return true
		}
		return slices.ContainsFunc(l.Items[:len(l.Items)-1], func(listed []string) bool {
			return len(listed) > 0 && slices.ContainsFunc(hintConflicts, func(one []string) bool {
				return slices.Contains(one, o.name) && slices.Contains(one, listed[0])
			})
		})
	})
	words, _ := optionWords(options, l.Items, false)
	return securityKeywordItems(pos, words), true
}

// indexHintAt is the hint whose index name is next in l: "INDEX" after INDEX (,
// a comma there or INDEX =, "FORCESEEK" after FORCESEEK (. Else "".
func indexHintAt(l sqlparse.OptionList) string {
	item := l.Items[len(l.Items)-1]
	switch {
	case l.Owner != sqlparse.OptionsHintSource && l.Owner != sqlparse.OptionsHintMerge:
	case len(l.Path) == 0 && slices.Equal(item, []string{"INDEX", "="}):
		return "INDEX"
	case len(l.Path) != 1 || len(item) > 0 || len(l.Path[0]) != 1:
	case l.Path[0][0] == "INDEX", l.Path[0][0] == "FORCESEEK" && len(l.Items) == 1:
		return l.Path[0][0]
	}
	return ""
}

// hintIndexItems is the indexes of l's table that hint takes, those already in
// its group left out. A temp table's are not known.
func (p *QueryPanel) hintIndexItems(pos *completionPosition, post *completionPost, l sqlparse.OptionList, hint string) []editor.CompletionItem {
	if p.conn.IsFabricDW() || pos.hasQualifier || pos.memberAccess || l.Table.Server != "" || sqlparse.HasSigil(l.Table.Name) {
		return nil
	}
	inv, wait := p.ddlInventory(post)
	if inv == nil {
		return wait
	}
	if l.Table.Schema == "" && l.Table.Database == "" {
		if _, cte := findCTE(inv.collation, pos.scope.CTEs, l.Table.Name); cte {
			return nil
		}
	}
	pending := false
	in, table := joinTable(p.panelResolveCtx(inv, nil, nil, &pending), l.Table)
	if pending {
		return []editor.CompletionItem{loadingCompletionItem}
	}
	if table == nil {
		return nil
	}
	var listed []string
	for _, tok := range slices.Backward(pos.tokens) {
		if tok.Kind == sqlparse.TokenParenOpen {
			break
		}
		if tok.Start < pos.at && tok.Kind == sqlparse.TokenIdent {
			listed = append(listed, tok.Text)
		}
	}
	pl := strings.ToLower(pos.prefix)
	var items []editor.CompletionItem
	for _, o := range in.named {
		if o.Kind != gosmo.CatalogIndex || o.Schema != table.Schema || o.Parent != table.Name || !hintTakesIndex(hint, o) ||
			slices.ContainsFunc(listed, func(name string) bool { return in.sameName(name, o.Name) }) {
			continue
		}
		if ok, partial := nameMatch(o.Name, pl); ok {
			items = append(items, editor.CompletionItem{Text: gosmo.QuoteNameIfNeeded(o.Name), Label: o.Name, Detail: "index",
				Partial: partial, AppendSpace: hint == "FORCESEEK"}) // its columns follow
		}
	}
	sortCompletionItems(items)
	return items
}

// bareHintCandidates answers in the old form FROM t (NOLOCK), where t is a
// temp table or a table or view of the catalog: a function's parentheses hold
// its arguments, so anything else is left to the other answers. Past the one
// hint that form takes, it offers nothing.
func (p *QueryPanel) bareHintCandidates(pos *completionPosition, post *completionPost) ([]editor.CompletionItem, bool) {
	ref, first, ok := sqlparse.BareHintAt(pos.tokens, pos.at)
	if !ok || p.conn.IsFabricDW() || pos.hasQualifier || pos.memberAccess || sqlparse.HasSigil(pos.prefix) ||
		ref.Server != "" {
		return nil, false
	}
	// No function is named #x, so a temp table needs no catalog.
	if !strings.HasPrefix(ref.Name, "#") {
		if sqlparse.HasSigil(ref.Name) {
			return nil, false
		}
		inv, wait := p.ddlInventory(post)
		if inv == nil {
			return wait, wait != nil
		}
		pending := false
		_, table := joinTable(p.panelResolveCtx(inv, nil, nil, &pending), ref)
		if table == nil || table.Type == gosmo.CatalogFunction {
			return nil, false
		}
	}
	if !first {
		return nil, true
	}
	words, _ := optionWords(p.serverOptions(hintOptions(bareHints)), [][]string{nil}, false)
	return securityKeywordItems(pos, words), true
}

// hintKeyItems is the next key column of the index FORCESEEK ( ix ( names: the
// list is a leading run of the key, in order (Msg 362).
func (p *QueryPanel) hintKeyItems(pos *completionPosition, post *completionPost, l sqlparse.OptionList) []editor.CompletionItem {
	if pos.hasQualifier || pos.memberAccess || l.Table.Server != "" || l.Table.Database != "" || sqlparse.HasSigil(l.Table.Name) {
		return nil
	}
	var listed []string
	index := ""
	for i, tok := range slices.Backward(pos.tokens) {
		if tok.Start >= pos.at {
			continue
		}
		if tok.Kind == sqlparse.TokenParenOpen {
			if i > 0 {
				index = pos.tokens[i-1].Text
			}
			break
		}
		if tok.Kind == sqlparse.TokenIdent {
			listed = append(listed, tok.Text)
		}
	}
	slices.Reverse(listed)
	inv, wait := p.ddlInventory(post)
	if inv == nil {
		return wait
	}
	pending := false
	_, table := joinTable(p.panelResolveCtx(inv, nil, nil, &pending), l.Table)
	if table == nil {
		return nil
	}
	names, loading := p.securityNames("index-keys")
	var key []string
	for _, n := range names {
		if n.schema == table.Schema && n.parent == table.Name && inv.sameName(n.index, index) {
			key = append(key, n.name)
		}
	}
	if len(listed) >= len(key) || !slices.EqualFunc(listed, key[:len(listed)], inv.sameName) {
		if loading {
			return []editor.CompletionItem{loadingCompletionItem}
		}
		return nil
	}
	next := key[len(listed)]
	ok, partial := nameMatch(next, strings.ToLower(pos.prefix))
	if !ok {
		return nil
	}
	return []editor.CompletionItem{{Text: gosmo.QuoteNameIfNeeded(next), Label: next, Detail: "key column", Partial: partial}}
}

// hintTakesIndex reports whether the server takes ix in hint, whatever the
// query: run on 2025, and but for the spatial and JSON ones on 2016. A disabled
// index is Msg 315 and an XML one 309; FORCESEEK takes no columnstore (366),
// spatial or JSON one (363) either.
func hintTakesIndex(hint string, ix gosmo.CatalogNamedObject) bool {
	switch {
	case ix.Disabled || ix.IndexType == gosmo.IndexTypeXML:
		return false
	case hint == "FORCESEEK":
		return ix.IndexType == gosmo.IndexTypeClustered || ix.IndexType == gosmo.IndexTypeNonClustered ||
			ix.IndexType == gosmo.IndexTypeNonClusteredHash
	}
	return true
}
