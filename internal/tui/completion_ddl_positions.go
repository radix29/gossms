package tui

import (
	"slices"
	"strings"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// What a place inside a CREATE, ALTER or DROP takes, past the name of a table,
// view or routine (catalogCandidates) and outside a column's type
// (completion_ddl.go): the objects of the kind named there, the table's columns
// or constraints, an expression. sqlparse.DDLAt tells which. Where completion
// has no names of the kind, a certificate or a full-text catalog, nothing is
// offered. The kinds the catalog leaves out are in completion_ddl_names.go.

// ddlPositionCandidates answers for a position sqlparse.DDLAt knows.
func (p *QueryPanel) ddlPositionCandidates(pos *completionPosition, post *completionPost) ([]editor.CompletionItem, bool) {
	end := 0
	for end < len(pos.tokens) && pos.tokens[end].Start < pos.at {
		end++
	}
	before := pos.tokens[:end]
	d, ok := sqlparse.DDLAt(before)
	if !ok {
		return nil, false
	}
	if d.ExternalHeader {
		_, unit := p.completionIndent(pos.buf, pos.upTo)
		return externalDDLKeywords(pos, d.Keywords, keywordIs(before[0], "DROP"), keywordIs(before[0], "CREATE"), unit), true
	}
	if d.Assigned && !strings.HasSuffix(strings.TrimSpace(string(pos.buf[before[len(before)-1].Start:pos.at])), "=") {
		return nil, true // WITH DEFAULT_SCHEMA, its '=' to come
	}
	qualified := pos.hasQualifier || pos.memberAccess || len(pos.chain) > 0
	if d.Place == sqlparse.DDLExpression {
		return p.ddlExpressionCandidates(pos, post, before, d, qualified)
	}
	items := p.ddlKeywordItems(pos, before, d)
	if d.Place == sqlparse.DDLNothing || qualified && d.Place != sqlparse.DDLObject {
		return items, true
	}
	inv, waiting := p.ddlInventory(post)
	if inv == nil {
		return append(items, waiting...), true
	}
	var found []editor.CompletionItem
	var wait bool
	switch d.Place {
	case sqlparse.DDLObject:
		found, wait = p.ddlObjectCandidates(pos, inv, d)
	case sqlparse.DDLColumn:
		var cols []gosmo.CatalogColumn
		cols, _, _, wait = p.ddlTable(pos, inv, d)
		found = p.columnItemsFor(slices.DeleteFunc(slices.Clone(cols), func(c gosmo.CatalogColumn) bool {
			return slices.ContainsFunc(d.Listed, func(name string) bool { return inv.sameName(name, c.Name) })
		}), pos.prefix)
	case sqlparse.DDLConstraint:
		_, in, obj, pending := p.ddlTable(pos, inv, d)
		wait = pending
		if obj != nil {
			found = p.constraintItems(in, obj, d, pos.prefix)
		}
	}
	if wait {
		found = []editor.CompletionItem{loadingCompletionItem}
	}
	return append(items, found...), true
}

// ddlInventory is the panel's inventory when it can be read. Otherwise nil,
// with the loading row while it is on its way.
func (p *QueryPanel) ddlInventory(post *completionPost) (*completionInventory, []editor.CompletionItem) {
	inv := p.app.ensureCompletionInventory(p.conn, p.database, p.openedAt)
	if inv.loading {
		return nil, []editor.CompletionItem{loadingCompletionItem}
	}
	if inv.err != nil || inv.catalog == nil {
		return nil, nil
	}
	post.collation = inv.collation
	return inv, nil
}

// ddlKeywordItems is d's keywords, and the words that start a statement when
// one is begun on a line below a statement that may be over.
func (p *QueryPanel) ddlKeywordItems(pos *completionPosition, before []sqlparse.Token, d sqlparse.DDL) []editor.CompletionItem {
	words := slices.Clone(d.Keywords)
	if p.conn.IsFabricDW() {
		// No CHECK, FOREIGN KEY action, trigger, index or scoped configuration there.
		words = slices.DeleteFunc(words, func(w string) bool {
			return slices.Contains([]string{"CHECK", "WITH CHECK", "WITH NOCHECK", "CHECK CONSTRAINT", "NOCHECK CONSTRAINT",
				"ENABLE TRIGGER", "DISABLE TRIGGER", "REBUILD", "SWITCH", "SET", "ON DELETE", "ON UPDATE", "DEFAULT",
				"SCOPED CONFIGURATION", "CONFIGURATION", "FOR SECONDARY", "SECONDARY", "CLEAR PROCEDURE_CACHE", "PROCEDURE_CACHE"}, w)
		})
		if len(before) > 1 && keywordIs(before[1], "STATISTICS") {
			words = slices.DeleteFunc(words, func(w string) bool { return w == "WHERE" }) // no filtered statistics
		}
	}
	last := before[len(before)-1]
	if pos.prefix != "" && !d.Open && (d.Place != sqlparse.DDLObject || d.Optional) && last.Kind != sqlparse.TokenComma &&
		slices.Contains(pos.buf[last.Start:pos.at], '\n') {
		for _, w := range statementKeywordChoices(p.conn.IsFabricDW()) {
			if !slices.Contains(words, w) {
				words = append(words, w)
			}
		}
	}
	return securityKeywordItems(pos, words)
}

func externalDDLKeywords(pos *completionPosition, choices []string, drop, create bool, unit string) (items []editor.CompletionItem) {
	if pos.state != sqlparse.LexNormal || pos.hasQualifier || pos.memberAccess {
		return nil
	}
	prefix := strings.ToUpper(pos.prefix)
	for _, choice := range choices {
		if strings.HasPrefix(choice, prefix) {
			if item, ok := externalDDLKeyword(pos.stmt, pos.upTo, pos.prefix, choice, drop, create, unit); ok {
				items = append(items, item)
			}
		}
	}
	return items
}

// externalDDLKeyword completes label, an object kind of an EXTERNAL header. A
// CREATE's kind ending the line expands to the whole header, the caret on the
// name: unit indents FORMAT_TYPE under a file format's WITH (.
func externalDDLKeyword(buf []rune, cursor int, prefix, label string, drop, create bool, unit string) (editor.CompletionItem, bool) {
	item := editor.CompletionItem{Text: label, Label: label, Detail: "keyword", AppendSpace: true, Soft: prefix == ""}
	tok := keywordNextToken(buf, cursor)
	if tok.Kind != sqltext.KindWord {
		if create && externalLineTailEmpty(buf, cursor) {
			indent, with := externalLineIndent(buf, cursor), ""
			switch {
			case strings.HasSuffix(label, "SOURCE"):
				with = "\n" + indent + "WITH (LOCATION='')"
			case strings.HasSuffix(label, "FORMAT"):
				with = "\n" + indent + "WITH (\n" + indent + unit + "FORMAT_TYPE = )"
			}
			if with != "" {
				item.Text, item.AppendSpace, item.CursorOffset = label+" "+with, false, -len(with)
			}
		}
		return item, true
	}
	word := strings.ToUpper(string(buf[tok.Start:tok.End]))
	switch word {
	case "DATA", "FILE", "SOURCE", "FORMAT":
	default:
		return item, true
	}
	kindStart := word == "DATA" || word == "FILE"
	if kindStart && !strings.Contains(label, " ") {
		return item, true
	}
	next := keywordNextToken(buf, tok.End)
	// A bare DATA ending a DROP is the object name.
	if drop && word == "DATA" && next.Kind != sqltext.KindWord && next.Kind != sqltext.KindQuotedIdent {
		return item, true
	}
	nextWord := ""
	if next.Kind == sqltext.KindWord {
		nextWord = strings.ToUpper(string(buf[next.Start:next.End]))
	}
	// Treat a word before the option clause as the object name, not a keyword.
	if nextWord == "WITH" || nextWord == "SET" {
		return item, true
	}
	// A keyword already on the right selects the object kind. Preserve it
	// and any intervening comments, even if the rest of the phrase is missing.
	head, tail, matches := strings.Cut(" "+label+" ", " "+word+" ")
	if !matches {
		return item, false
	}
	head, tail = strings.TrimPrefix(head, " "), strings.TrimSuffix(tail, " ")
	end := tok.End
	if tail != "" && nextWord == tail {
		end, tail = next.End, ""
	}
	if head == "" && tail == "" && prefix == "" {
		return item, false
	}
	existing := string(buf[cursor:end])
	if head == "" {
		existing = strings.TrimLeft(existing, " \t")
	}
	item.Text, item.ReplaceAfter = head+existing, end-cursor
	if tail != "" {
		item.Text += " " + tail
	}
	return item, true
}

// externalKindFollows reports an EXTERNAL header's kind word (DATA, FILE,
// SOURCE, FORMAT) right of cursor.
func externalKindFollows(buf []rune, cursor int) bool {
	tok := keywordNextToken(buf, cursor)
	if tok.Kind != sqltext.KindWord {
		return false
	}
	switch strings.ToUpper(string(buf[tok.Start:tok.End])) {
	case "DATA", "FILE", "SOURCE", "FORMAT":
		return true
	}
	return false
}

// externalLineTailEmpty reports whether only blanks follow cursor on its line.
func externalLineTailEmpty(buf []rune, cursor int) bool {
	for _, r := range buf[cursor:] {
		if r == '\n' || r == '\r' {
			return true
		}
		if r != ' ' && r != '\t' {
			return false
		}
	}
	return true
}

// externalLineIndent is the leading blanks of cursor's line.
func externalLineIndent(buf []rune, cursor int) string {
	start := cursor
	for start > 0 && buf[start-1] != '\n' {
		start--
	}
	end := start
	for end < cursor && (buf[end] == ' ' || buf[end] == '\t') {
		end++
	}
	return string(buf[start:end])
}

// ddlTable is the columns of the table d is about, and the object with the
// inventory it is in when it is one of a database's own.
func (p *QueryPanel) ddlTable(pos *completionPosition, inv *completionInventory, d sqlparse.DDL) (cols []gosmo.CatalogColumn, in *completionInventory, obj *gosmo.CatalogObject, pending bool) {
	if d.Created {
		for _, name := range sqlparse.CreatedColumns(pos.stmtTokens) {
			cols = append(cols, gosmo.CatalogColumn{Name: name})
		}
		return cols, nil, nil, false
	}
	if len(d.Table) == 0 || len(d.Table) > 3 {
		return nil, nil, nil, false
	}
	ref := targetRef(d.Table)
	rc := p.panelResolveCtx(inv, nil, nil, &pending)
	if sqlparse.HasSigil(ref.Name) {
		rc.bindings = p.completionBatch.Bindings(pos.req.Lines, pos.buf, pos.req.Row)
		if b, ok := findBinding(rc.bindings, ref.Name); ok {
			cols = bindingColumns(rc, b)
		}
		return cols, nil, nil, pending
	}
	if in, obj = joinTable(rc, ref); obj != nil {
		cols = obj.Columns
	}
	return cols, in, obj, pending
}

// constraintItems is the constraints of obj that d takes, those already listed
// left out.
func (p *QueryPanel) constraintItems(inv *completionInventory, obj *gosmo.CatalogObject, d sqlparse.DDL, prefix string) []editor.CompletionItem {
	pl := strings.ToLower(prefix)
	var items []editor.CompletionItem
	for _, c := range inv.constraints[obj] {
		if d.Checks && c.Kind != gosmo.CatalogCheckConstraint && c.Kind != gosmo.CatalogForeignKey ||
			slices.ContainsFunc(d.Listed, func(name string) bool { return inv.sameName(name, c.Name) }) {
			continue
		}
		if ok, partial := nameMatch(c.Name, pl); ok {
			items = append(items, editor.CompletionItem{Text: gosmo.QuoteNameIfNeeded(c.Name), Label: c.Name,
				Detail: constraintDetail(c.Kind), Icon: p.columnIcon(), Partial: partial})
		}
	}
	sortCompletionItemsInContext(items, false, false, false)
	return items
}

// constraintDetail is a constraint's popup detail. A foreign key's is not
// joinConditionDetail, which leads the list.
func constraintDetail(kind gosmo.CatalogConstraintKind) string {
	switch kind {
	case gosmo.CatalogPrimaryKey:
		return "primary key"
	case gosmo.CatalogUniqueConstraint:
		return "unique constraint"
	case gosmo.CatalogForeignKey:
		return "foreign key constraint"
	case gosmo.CatalogCheckConstraint:
		return "check constraint"
	case gosmo.CatalogDefaultConstraint:
		return "default constraint"
	case gosmo.CatalogEdgeConstraint:
		return "edge constraint"
	}
	return "constraint"
}

// ddlObjectCandidates offers the objects of d's kinds after the typed
// qualifier.
func (p *QueryPanel) ddlObjectCandidates(pos *completionPosition, inv *completionInventory, d sqlparse.DDL) (items []editor.CompletionItem, wait bool) {
	chain, pl := pos.chain, strings.ToLower(pos.prefix)
	if len(chain) == 0 && (pos.hasQualifier || pos.memberAccess) {
		return nil, false
	}
	if d.Kinds&(sqlparse.DDLIndex|sqlparse.DDLTrigger|sqlparse.DDLSequence|sqlparse.DDLSynonym) != 0 {
		return p.ddlNamedItems(pos, inv, d)
	}
	if d.Kinds&ddlLazyKinds != 0 {
		return p.ddlLazyItems(pos, inv, d)
	}
	if d.Local && len(chain) > 0 &&
		(len(chain) > 1 || !slices.ContainsFunc(inv.catalog.Schemas, func(s string) bool { return inv.sameName(s, chain[0]) }) && d.Kinds != sqlparse.DDLType) {
		return nil, false
	}
	switch d.Kinds {
	case sqlparse.DDLType:
		return p.ddlTypeItems(inv, chain, pl), false
	case sqlparse.DDLDatabase:
		if len(chain) > 0 {
			return nil, false
		}
		items = p.databaseItems(pl)
		sortCompletionItems(items)
		return items, false
	}
	relation := ddlRelation
	if d.Kinds&sqlparse.DDLView == 0 {
		relation = "TABLE"
	}
	items, wait = p.ddlTargetCandidates(inv, "ALTER", relation, chain, pos.prefix)
	if wait {
		return nil, true
	}
	if d.Local {
		items = slices.DeleteFunc(items, func(item editor.CompletionItem) bool { return strings.HasPrefix(item.Detail, "database") })
	}
	if d.Kinds&sqlparse.DDLRoutine != 0 {
		if len(chain) < 2 {
			items = append(items, p.ddlRoutineItems(inv, chain, pos.prefix)...)
		}
	} else if !d.Local && len(chain) == 0 && sqlparse.ContainsSigil(pos.buf, 0) {
		bindings := p.completionBatch.Bindings(pos.req.Lines, pos.buf, pos.req.Row)
		items = append(items, slices.DeleteFunc(p.bindingItems(bindings, pos.prefix), func(item editor.CompletionItem) bool {
			return item.Detail != "temp table"
		})...)
	}
	sortCompletionItems(items)
	return items, false
}

// ddlRoutineItems is the procedures and functions named, not called.
func (p *QueryPanel) ddlRoutineItems(inv *completionInventory, chain []string, prefix string) []editor.CompletionItem {
	items := append(procedureItems(inv, chain, prefix, false), p.functionNameItems(inv, inv.catalog.Functions, chain, prefix)...)
	return append(items, p.scalarFunctionNames(inv, chain, prefix)...)
}

// ddlNameItem is one schema-scoped object named in DDL, not called: qualified
// unless its schema is typed. ok is false when prefix or chain is not its.
func ddlNameItem(inv *completionInventory, schema, name, detail string, chain []string, prefix string) (item editor.CompletionItem, ok bool) {
	ok, partial := nameMatch(name, strings.ToLower(prefix))
	if !ok || len(chain) > 1 || len(chain) == 1 && !inv.sameName(schema, chain[0]) {
		return item, false
	}
	text := gosmo.QuoteNameIfNeeded(name)
	if len(chain) == 0 {
		text = gosmo.QuoteNameIfNeeded(schema) + "." + text
	}
	return editor.CompletionItem{Text: text, Label: schema + "." + name, Detail: detail, Partial: partial, AppendSpace: true}, true
}

// functionNameItems is the table-valued functions named in DDL.
func (p *QueryPanel) functionNameItems(inv *completionInventory, functions []gosmo.CatalogObject, chain []string, prefix string) []editor.CompletionItem {
	var items []editor.CompletionItem
	for _, f := range functions {
		if item, ok := ddlNameItem(inv, f.Schema, f.Name, "function", chain, prefix); ok {
			item.Icon = p.tableIcon(gosmo.CatalogFunction)
			items = append(items, item)
		}
	}
	return items
}

// scalarFunctionNames is functionNameItems for the scalar functions.
func (p *QueryPanel) scalarFunctionNames(inv *completionInventory, chain []string, prefix string) []editor.CompletionItem {
	var items []editor.CompletionItem
	for _, f := range inv.scalarFunctions {
		if item, ok := ddlNameItem(inv, f.Schema, f.Name, "function", chain, prefix); ok {
			item.Icon = p.tableIcon(gosmo.CatalogFunction)
			items = append(items, item)
		}
	}
	return items
}

// ddlTypeItems is the user-defined types, after their schema when typed.
func (p *QueryPanel) ddlTypeItems(inv *completionInventory, chain []string, pl string) []editor.CompletionItem {
	var items []editor.CompletionItem
	for _, typ := range inv.catalog.Types {
		ok, partial := nameMatch(typ.Name, pl)
		if !ok || len(chain) == 1 && !inv.sameName(typ.Schema, chain[0]) {
			continue
		}
		item := editor.CompletionItem{Text: ddlUserTypeLabel(typ), Label: typ.Schema + "." + typ.Name,
			Detail: ddlUserTypeDetail(typ), Partial: partial}
		if len(chain) == 1 {
			item.Text = gosmo.QuoteNameIfNeeded(typ.Name)
		}
		items = append(items, item)
	}
	sortCompletionItems(items)
	return items
}

// filterOperators are the operators a filtered index's WHERE takes.
var filterOperators = []string{"=", "<>", "!=", ">", ">=", "<", "<=", "IS NULL", "IS NOT NULL", "IN"}

// ddlExpressionCandidates completes a CHECK, DEFAULT, computed column or index
// filter: its operands (the table's columns, built-ins, scalar UDFs), the
// operators of a condition, and past the expression d's keywords.
func (p *QueryPanel) ddlExpressionCandidates(pos *completionPosition, post *completionPost, before []sqlparse.Token, d sqlparse.DDL, qualified bool) ([]editor.CompletionItem, bool) {
	switch kind, _ := dataTypePosition(pos.buf, before, pos.at); {
	case kind == dataTypeConversion, kind == dataTypeParse, !pos.cc.datatype && pos.cc.only && len(pos.cc.choices) > 0:
		return nil, false // CAST(x AS ‸), DATEADD(‸
	}
	_, at := aheadOfQualifier(before, pos.at)
	operand := false
	var words []string
	if d.Condition {
		operand, _ = predicateExpressionPosition(pos.buf, d.Start, at)
		if !operand {
			words, _, _ = predicateChoices(pos.buf, d.Start, at, append([]string{"AND", "OR"}, d.Keywords...))
			if d.Filter {
				words = slices.DeleteFunc(slices.Clone(words), func(w string) bool {
					return w == "OR" || strings.Contains(w, "DISTINCT") || w != "AND" && slices.Contains(predicateOperators, w) && !slices.Contains(filterOperators, w)
				})
			}
		}
	} else {
		complete, last := keywordExpressionComplete(pos.buf, d.Start, at, "VALUE")
		if operand = !complete; complete {
			words = d.Keywords
		}
		if last.Kind == sqltext.KindPunct && pos.buf[last.Start] == '.' {
			return nil, true
		}
	}
	if !operand {
		if qualified {
			return nil, true
		}
		d.Keywords = words
		return p.ddlKeywordItems(pos, before, d), true
	}
	if len(pos.chain) > 1 || qualified && (d.Filter || len(pos.chain) == 0) {
		return nil, true
	}
	if !qualified && !d.Filter && pos.state == sqlparse.LexNormal {
		// They do not wait for the catalog.
		post.keywords, post.keywordsNoPrefix = p.scalarOperandItems(pos), pos.prefix == ""
	}
	inv, waiting := p.ddlInventory(post)
	if inv == nil {
		return waiting, true
	}
	var items []editor.CompletionItem
	if d.Columns && !qualified {
		cols, _, _, pending := p.ddlTable(pos, inv, d)
		if pending {
			return []editor.CompletionItem{loadingCompletionItem}, true
		}
		items = p.columnItemsFor(cols, pos.prefix)
	}
	if !d.Filter {
		items = append(items, p.scalarFunctionCandidates(inv, pos.qualifier, pos.prefix, pos.stmt, pos.forwardFrom)...)
	}
	return items, true
}
