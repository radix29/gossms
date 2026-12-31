package tui

import (
	"slices"
	"strings"
	"unicode/utf8"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// ---------------------------------------------------------------------------
// Candidate resolution against a completionInventory
// ---------------------------------------------------------------------------

// statementProcedureContext recognizes a statement's first name, optionally
// after EXEC/EXECUTE and a return-status assignment. Qualifier parts precede
// the current replacement span.
func statementProcedureContext(buf []rune, tokens []sqlparse.Token, from, qualifiers int) bool {
	n := 0
	for n < len(tokens) && tokens[n].Start < from {
		n++
	}
	head := tokens[:n]
	if len(head) > 0 && (keywordIs(head[0], "EXEC") || keywordIs(head[0], "EXECUTE")) {
		head = head[1:]
		if len(head) > 0 && !head[0].Quoted && sqlparse.HasSigil(head[0].Text) {
			next := keywordNextToken(buf[:from], head[0].Start+len([]rune(head[0].Text)))
			if next.Kind != sqltext.KindPunct || buf[next.Start] != '=' {
				return false
			}
			head = head[1:]
		}
	}
	if len(head) != qualifiers*2 {
		return false
	}
	for i := 0; i < len(head); i += 2 {
		if head[i].Kind != sqlparse.TokenIdent || head[i+1].Kind != sqlparse.TokenDot {
			return false
		}
	}
	return true
}

// ddlRelation is ddlTargetCandidates' object type for a table or a view.
const ddlRelation = "TABLE OR VIEW"

// ddlTargetCandidates offers the objects of one type a DDL statement can name,
// after chain; wait reports that another database is still loading.
func (p *QueryPanel) ddlTargetCandidates(inv *completionInventory, action, objectType string, chain []string, prefix string) ([]editor.CompletionItem, bool) {
	otherDatabase := (objectType == "TABLE" || objectType == ddlRelation) && !p.conn.IsFabricDW()
	if len(chain) > 2 || len(chain) == 2 && !otherDatabase {
		return nil, false
	}
	var schemas []string
	if len(chain) == 1 {
		if slices.ContainsFunc(inv.catalog.Schemas, func(schema string) bool { return inv.sameName(schema, chain[0]) }) {
			schemas = []string{chain[0]}
		} else if otherDatabase {
			other, pending := p.databaseInventory(inv, chain[0])
			if other == nil {
				return nil, pending
			}
			return p.databaseSchemaItems(other, nil, prefix), false
		} else {
			return nil, false
		}
	} else if len(chain) == 2 {
		other, pending := p.databaseInventory(inv, chain[0])
		if other == nil {
			return nil, pending
		}
		inv, schemas = other, other.qualifierSchemas(chain[1])
	}
	var items []editor.CompletionItem
	loading := false
	if len(chain) == 0 {
		if action == "CREATE" {
			items, loading = p.createSchemaItems(prefix)
		} else {
			items = p.databaseSchemaItems(inv, nil, prefix)
		}
		if otherDatabase {
			items = append(items, qualifierItems(p.databaseItems(strings.ToLower(prefix)))...)
		}
	}
	if action != "CREATE" {
		if objectType == "PROCEDURE" {
			items = append(items, procedureItems(inv, chain, prefix, false)...)
		} else {
			objects := inv.catalog.Objects
			if objectType == "FUNCTION" {
				objects = inv.catalog.Functions
			}
			seen := newNameSet(inv.collation)
			if len(schemas) == 0 {
				schemas = []string{""}
			}
			for _, schema := range schemas {
				for i := range objects {
					obj := &objects[i]
					if schema != "" && !inv.sameName(obj.Schema, schema) ||
						objectType == "TABLE" && obj.Type != gosmo.CatalogTable ||
						objectType == "VIEW" && obj.Type != gosmo.CatalogView ||
						len(chain) > 0 && seen.Has(obj.Name) {
						continue
					}
					if ok, partial := nameMatch(obj.Name, strings.ToLower(prefix)); ok {
						item := p.objectItem(obj, partial)
						if len(chain) == 0 {
							item.Text = gosmo.QuoteNameIfNeeded(obj.Schema) + "." + item.Text
						}
						if objectType == "FUNCTION" {
							item.Detail = "function"
						}
						item.AppendSpace = true
						items = append(items, item)
						seen.Add(obj.Name)
					}
				}
			}
			if objectType == "FUNCTION" {
				items = append(items, p.scalarFunctionNames(inv, chain, prefix)...)
			}
		}
	}
	sortCompletionItems(items)
	if loading {
		items = append(items, loadingCompletionItem)
	}
	return items, false
}

// createSchemaItems is the schemas a new object can go in, the empty ones too:
// a new schema's first table is where they matter.
func (p *QueryPanel) createSchemaItems(prefix string) ([]editor.CompletionItem, bool) {
	names, loading := p.securityNames("SCHEMA")
	var schemas []string
	for _, name := range names {
		if !ddlRefused(sqlparse.DDLAltered, name) {
			schemas = append(schemas, name.name)
		}
	}
	return p.schemaItems(schemas, strings.ToLower(prefix)), loading
}

func procedureItems(inv *completionInventory, chain []string, prefix string, system bool) []editor.CompletionItem {
	if inv == nil || len(chain) > 1 {
		return nil
	}
	schema := ""
	if len(chain) == 1 {
		schema = chain[0]
	}
	detail := "stored procedure"
	procedures := inv.procedures
	if system {
		detail = "system stored procedure"
		procedures = inv.systemProcedures
	}
	var items []editor.CompletionItem
	pl := strings.ToLower(prefix)
	for _, proc := range procedures {
		if system && !strings.HasPrefix(strings.ToLower(proc.Name), "sp_") {
			continue
		}
		if schema != "" && !inv.sameName(proc.Schema, schema) {
			continue
		}
		label := proc.Schema + "." + proc.Name
		ok, partial := nameMatch(proc.Name, pl)
		if schema == "" {
			if full, mid := nameMatch(label, pl); full {
				partial = mid && (!ok || partial)
				ok = true
			}
		}
		if !ok {
			continue
		}
		text := gosmo.QuoteNameIfNeeded(proc.Name)
		if schema == "" {
			text = gosmo.QuoteNameIfNeeded(proc.Schema) + "." + text
		}
		items = append(items, editor.CompletionItem{
			Text: text, Label: label, Detail: detail, Partial: partial, AppendSpace: true,
		})
	}
	sortCompletionItemsInContext(items, false)
	return items
}

// resolveQualifierToRelation resolves a dot-qualifier to the relation it
// names: first an alias, bare table name, CTE name or derived-table alias
// already resolved out of the cursor's own query (the common case), falling
// back to a direct name match across the whole inventory for a table the
// FROM-scope parse missed or that isn't in scope yet. sysInv is consulted too,
// so an alias/bare-name over a "sys.xxx" reference (e.g. "FROM sys.objects o")
// resolves its columns the same way a user table would.
func resolveQualifierToRelation(inv, sysInv *completionInventory, rels []relation, qualifier string) (relation, bool) {
	if r, ok := findRelation(inv.collation, rels, qualifier); ok {
		return r, true
	}
	if obj := findCatalogObjectByName(inv, sysInv, qualifier); obj != nil {
		return relation{name: qualifier, obj: obj}, true
	}
	return relation{}, false
}

func findCatalogObject(inv, sysInv *completionInventory, schema, name string) *gosmo.CatalogObject {
	if schema == "" {
		return findCatalogObjectByName(inv, sysInv, name)
	}
	key := qualifiedKey(schema, name)
	if obj, ok := inv.byQualifiedName.Get(key); ok {
		return obj
	}
	if sysInv != nil {
		if obj, ok := sysInv.byQualifiedName.Get(key); ok {
			return obj
		}
	}
	return nil
}

func findCatalogObjectByName(inv, sysInv *completionInventory, name string) *gosmo.CatalogObject {
	for _, in := range []*completionInventory{inv, sysInv} {
		if in == nil || in.catalog == nil {
			continue
		}
		for i := range in.catalog.Objects {
			if in.sameName(in.catalog.Objects[i].Name, name) {
				return &in.catalog.Objects[i]
			}
		}
	}
	return nil
}

// findCatalogFunction is findCatalogObject over table-valued functions: the
// user database first, then the sys schema's (sys.dm_exec_sql_text and the
// like). An unqualified name matches in any schema, as an unqualified table
// does.
func findCatalogFunction(inv, sysInv *completionInventory, schema, name string) *gosmo.CatalogObject {
	for _, in := range []*completionInventory{inv, sysInv} {
		if in == nil || in.catalog == nil {
			continue
		}
		if schema != "" {
			if fn, ok := in.fnByQualifiedName.Get(qualifiedKey(schema, name)); ok {
				return fn
			}
			continue
		}
		for i := range in.catalog.Functions {
			if in.sameName(in.catalog.Functions[i].Name, name) {
				return &in.catalog.Functions[i]
			}
		}
	}
	return nil
}

// memberCandidates resolves "qualifier.prefix": qualifier is tried first as
// a FROM-scope alias/table/CTE/derived table (-> that relation's columns),
// then as a schema name in the connected database (-> every table/view in
// it), then as a schema name in the sys-schema inventory ("sys" or
// INFORMATION_SCHEMA), then as a database name (-> that
// database's schemas, see databaseInventory), and last as a linked server
// (-> its databases, see linkedChainCandidates). Nothing matching returns nil,
// closing the popup rather than showing something wrong; wait reports that
// the database answer is still loading.
func (p *QueryPanel) memberCandidates(inv, sysInv *completionInventory, rels []relation, qualifier, prefix string) (items []editor.CompletionItem, wait bool) {
	if r, ok := resolveQualifierToRelation(inv, sysInv, rels, qualifier); ok {
		return p.columnItemsFor(r.columns(), prefix), false
	}
	if objs, ok := inv.bySchema.Get(qualifier); ok {
		return p.objectItems(objs, prefix), false
	}
	if sysInv != nil {
		if objs, ok := sysInv.bySchema.Get(qualifier); ok {
			return p.objectItems(objs, prefix), false
		}
		if sysInv.loading && (strings.EqualFold(qualifier, "sys") || strings.EqualFold(qualifier, "INFORMATION_SCHEMA")) {
			return []editor.CompletionItem{loadingCompletionItem}, false
		}
	}
	other, pending := p.databaseInventory(inv, qualifier)
	if pending {
		return nil, true
	}
	if other == nil {
		return p.linkedChainCandidates([]string{qualifier}, prefix)
	}
	return p.databaseSchemaItems(other, sysInv, prefix), false
}

func (p *QueryPanel) scalarFunctionCandidates(inv *completionInventory, qualifier, prefix string, buf []rune, cursor int) []editor.CompletionItem {
	var items []editor.CompletionItem
	pl := strings.ToLower(prefix)
	for _, f := range inv.scalarFunctions {
		if qualifier != "" && !inv.sameName(f.Schema, qualifier) {
			continue
		}
		ok, partial := nameMatch(f.Name, pl)
		if !ok {
			continue
		}
		// Qualified templates must not inherit a built-in's argument rules.
		schemaPrefix := gosmo.QuoteNameIfNeeded(f.Schema) + "."
		name := schemaPrefix + gosmo.QuoteNameIfNeeded(f.Name)
		item := completionCallItem(buf, cursor, name, "function", false)
		if qualifier != "" {
			item.Text = strings.TrimPrefix(item.Text, schemaPrefix)
		}
		item.Label, item.Partial = f.Schema+"."+f.Name, partial
		item.Icon = p.tableIcon(gosmo.CatalogFunction)
		items = append(items, item)
	}
	return items
}

func (p *QueryPanel) bindingItems(bindings []sqlparse.Binding, prefix string) []editor.CompletionItem {
	pl := strings.ToLower(prefix)
	var items []editor.CompletionItem
	seenBinding := map[string]bool{}
	for _, binding := range slices.Backward(bindings) {
		// Backwards and deduplicated, to match findBinding: a redeclared name
		// is one candidate, and it is the later declaration's.
		name := binding.Name
		key := strings.ToLower(name)
		ok, partial := nameMatch(key, pl)
		if seenBinding[key] || !ok {
			continue
		}
		seenBinding[key] = true
		detail := "temp table"
		if strings.HasPrefix(name, "@") {
			detail = "table variable"
		}
		// Bare: "[@t]" names a column or object, not the variable, and "[#t]"
		// is legal but wanted only after a typed '[' (completionPost.bracket).
		items = append(items, editor.CompletionItem{
			Text: name, Label: name, Detail: detail, Icon: p.tableIcon(gosmo.CatalogTable),
			Partial: partial,
		})
	}
	return items
}

// tableCandidates offers every schema (the connected database's own, plus "sys"
// once its inventory has loaded), every table/view, every visible CTE name, every
// temp table/table variable the batch declares and every ONLINE database on the
// server (the start of a three-part name) and queryable linked server (a
// four-part one) whose name contains prefix — the FROM/JOIN/INTO/UPDATE/DELETE/
// TRUNCATE TABLE context, and the fallback when a column context has no FROM-scope
// yet (which passes no CTEs: a CTE name is a relation, not a column). The
// sys-schema inventory's own objects are not mixed into the unqualified list:
// there are hundreds, so they're offered only once a query qualifies with "sys."
// (see memberCandidates).
func (p *QueryPanel) tableCandidates(inv, sysInv *completionInventory, ctes []sqlparse.CTE, bindings []sqlparse.Binding, prefix string) []editor.CompletionItem {
	pl := strings.ToLower(prefix)
	var items []editor.CompletionItem
	for _, cte := range ctes {
		ok, partial := nameMatch(cte.Name, pl)
		if !ok {
			continue
		}
		items = append(items, editor.CompletionItem{
			Text: gosmo.QuoteNameIfNeeded(cte.Name), Label: cte.Name, Detail: "CTE",
			Icon: p.tableIcon(gosmo.CatalogTable), Partial: partial,
		})
	}
	items = append(items, p.bindingItems(bindings, prefix)...)
	items = append(items, p.schemaItems(inv.catalog.Schemas, pl)...)
	if sysInv != nil && sysInv.catalog != nil {
		items = append(items, p.schemaItems(sysInv.catalog.Schemas, pl)...)
	}
	items = append(items, p.qualifiedObjectItems(inv.catalog.Objects, pl)...)
	items = append(items, p.qualifiedObjectItems(inv.catalog.Functions, pl)...)
	items = append(items, qualifierItems(p.databaseItems(pl))...)
	items = append(items, p.linkedServerItems(pl)...)
	sortCompletionItems(items)
	return items
}

// schemaItems offers every schema in schemas whose name contains pl, a
// lower-cased prefix.
func (p *QueryPanel) schemaItems(schemas []string, pl string) []editor.CompletionItem {
	var items []editor.CompletionItem
	for _, schema := range schemas {
		if ok, partial := nameMatch(schema, pl); ok {
			items = append(items, qualifierItem(editor.CompletionItem{
				Text: gosmo.QuoteNameIfNeeded(schema), Label: schema, Detail: "schema", Icon: p.schemaIcon(),
				Partial: partial,
			}))
		}
	}
	return items
}

// qualifierItem is item, a schema, database or linked server that starts a
// multi-part name, committing with its '.' and reopening the popup on what
// the name goes on with.
func qualifierItem(item editor.CompletionItem) editor.CompletionItem {
	item.Text += "."
	item.Reopen = true
	return item
}

// qualifierItems is items, databases, as qualifierItem makes them.
func qualifierItems(items []editor.CompletionItem) []editor.CompletionItem {
	for i := range items {
		items[i] = qualifierItem(items[i])
	}
	return items
}

// qualifiedObjectItems offers every object in objs whose name contains pl, a
// lower-cased prefix, each committing schema-qualified: the popup shows
// "dbo.Doctors" and commit inserts what it shows (issue #65), as DDL targets
// already do.
func (p *QueryPanel) qualifiedObjectItems(objs []gosmo.CatalogObject, pl string) []editor.CompletionItem {
	var items []editor.CompletionItem
	for i := range objs {
		obj := &objs[i]
		if ok, partial := nameMatch(obj.Name, pl); ok {
			item := p.objectItem(obj, partial)
			item.Text = gosmo.QuoteNameIfNeeded(obj.Schema) + "." + item.Text
			items = append(items, item)
		}
	}
	return items
}

// objectItems offers every table/view/TVF in objs whose name contains
// prefix — a schema's member list ("dbo.").
func (p *QueryPanel) objectItems(objs []*gosmo.CatalogObject, prefix string) []editor.CompletionItem {
	pl := strings.ToLower(prefix)
	var items []editor.CompletionItem
	for _, obj := range objs {
		if ok, partial := nameMatch(obj.Name, pl); ok {
			items = append(items, p.objectItem(obj, partial))
		}
	}
	sortCompletionItems(items)
	return items
}

func (p *QueryPanel) objectItem(obj *gosmo.CatalogObject, partial bool) editor.CompletionItem {
	detail := "table"
	switch obj.Type {
	case gosmo.CatalogView:
		detail = "view"
	case gosmo.CatalogFunction:
		detail = "table-valued function"
	}
	return editor.CompletionItem{
		Text: gosmo.QuoteNameIfNeeded(obj.Name), Label: obj.Schema + "." + obj.Name,
		Detail: detail, Icon: p.tableIcon(obj.Type), Partial: partial,
	}
}

// columnItemsFor offers every column in cols whose name contains prefix —
// the "alias." / "table." member-lookup result.
func (p *QueryPanel) columnItemsFor(cols []gosmo.CatalogColumn, prefix string) []editor.CompletionItem {
	pl := strings.ToLower(prefix)
	var items []editor.CompletionItem
	for _, col := range cols {
		ok, partial := nameMatch(col.Name, pl)
		if !ok {
			continue
		}
		items = append(items, editor.CompletionItem{
			Text: gosmo.QuoteNameIfNeeded(col.Name), Label: col.Name,
			Detail: formatColumnType(col), Icon: p.columnIcon(), Partial: partial,
		})
	}
	sortCompletionItemsInContext(items, false)
	return items
}

// scopedColumnCandidates offers the union of every in-scope relation's
// columns (deduplicated by name — a column present on more than one joined
// table shows once) plus each relation's own alias/table/CTE name, committing
// with its '.' (qualifierItem) so the popup goes on to that relation's
// columns — the unqualified SELECT/WHERE/ON/GROUP BY/ORDER BY/HAVING/SET
// context. Whether two columns share a
// name is the panel's database collation's call: under a case-sensitive one
// Id and ID are both offered.
func (p *QueryPanel) scopedColumnCandidates(rels []relation, collation, prefix string) []editor.CompletionItem {
	pl := strings.ToLower(prefix)
	var items []editor.CompletionItem
	seenCol := newNameSet(collation)
	seenRef := make(map[string]bool)
	for _, rel := range rels {
		for _, col := range rel.columns() {
			ok, partial := nameMatch(col.Name, pl)
			if seenCol.Has(col.Name) || !ok {
				continue
			}
			seenCol.Add(col.Name)
			detail := formatColumnType(col)
			if rel.name != "" {
				detail += " — " + rel.name
			}
			items = append(items, editor.CompletionItem{
				Text: gosmo.QuoteNameIfNeeded(col.Name), Label: col.Name,
				Detail: detail, Icon: p.columnIcon(), Partial: partial,
			})
		}
		qkey := strings.ToLower(rel.name)
		ok, partial := nameMatch(qkey, pl)
		if rel.name == "" || seenRef[qkey] || !ok {
			continue
		}
		seenRef[qkey] = true
		objType := gosmo.CatalogTable
		if rel.obj != nil {
			objType = rel.obj.Type
		}
		items = append(items, qualifierItem(editor.CompletionItem{
			Text: gosmo.QuoteNameIfNeeded(rel.name), Label: rel.name, Detail: "table reference", Icon: p.tableIcon(objType),
			Partial: partial,
		}))
	}
	sortCompletionItemsInContext(items, false)
	return items
}

// nameMatch reports whether name contains the lower-cased fragment pl
// anywhere — "ord" offers OrderLines and CustomerOrders alike — and whether
// that match is partial, i.e. not at the start. The editor treats a list of
// nothing but partial matches differently (see editor.CompletionItem.Partial).
//
// It runs over every catalog name on every keystroke, so an ASCII name — nearly
// all of them — is searched in place: lower-casing each one first cost 15 ms
// and 50,000 allocations per keystroke against a 50k-object catalog.
func nameMatch(name, pl string) (ok, partial bool) {
	i, ascii := indexLowerASCII(name, pl)
	if !ascii {
		i = strings.Index(strings.ToLower(name), pl)
	}
	return i >= 0, i > 0
}

// indexLowerASCII is strings.Index(strings.ToLower(name), pl) for an ASCII
// name, without building the lowered copy. It reports ascii false, and no
// index, for a name holding any other byte, whose lowering can change its
// length.
func indexLowerASCII(name, pl string) (i int, ascii bool) {
	for k := range len(name) {
		if name[k] >= utf8.RuneSelf {
			return -1, false
		}
	}
	n := len(pl)
	for i = 0; i+n <= len(name); i++ {
		j := 0
		for ; j < n; j++ {
			c := name[i+j]
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != pl[j] {
				break
			}
		}
		if j == n {
			return i, true
		}
	}
	return -1, true
}

func sortCompletionItems(items []editor.CompletionItem) {
	sortCompletionItemsInContext(items, true)
}

// Prefix matches stay ahead of partial matches so automatic selection never
// commits a substring match when a prefix match is available.
func sortCompletionItemsInContext(items []editor.CompletionItem, source bool) {
	group := func(item *editor.CompletionItem) int {
		rank := 2 * completionGroup(item, source)
		if source || item.Detail != "function" {
			return rank
		}
		if strings.Contains(item.Label, ".") {
			rank++
		}
		return rank
	}
	// The keys are sorted, not the items: an item is large to swap, and a label
	// lowered and ranked in every comparison cost 42 ms a keystroke against a
	// 50k-object catalog in name order, 218 ms out of it.
	type ranked struct {
		label   string // lowered
		at      int    // in items, which breaks ties: stable without SortStableFunc's cost
		group   int
		partial bool
	}
	keys := make([]ranked, len(items))
	for i := range items {
		it := &items[i]
		keys[i] = ranked{label: strings.ToLower(it.Label), at: i, group: group(it), partial: it.Partial}
	}
	slices.SortFunc(keys, func(a, b ranked) int {
		if a.partial != b.partial {
			if a.partial {
				return 1
			}
			return -1
		}
		if a.group != b.group {
			return a.group - b.group
		}
		if c := strings.Compare(a.label, b.label); c != 0 {
			return c
		}
		return a.at - b.at
	})
	unsorted := slices.Clone(items)
	for i, k := range keys {
		items[i] = unsorted[k.at]
	}
}

// completionGroupUDF is the expression rank of a user-defined scalar
// function, T-SQL or external: after the names in scope and the string
// literals, ahead of the built-in functions.
const completionGroupUDF = 4

// completionGroup ranks item. A source (FROM) lists schemas, objects, then
// databases. An expression lists what is nearest first: the aliases, the
// columns, the outer references, the string literals, the user's scalar
// functions, the built-in scalar ones, the aggregate and window ones, then the
// schemas and databases that start a 2- or 3-part name.
func completionGroup(item *editor.CompletionItem, source bool) int {
	if item.Placeholder {
		return 12
	}
	if source {
		switch item.Detail {
		case "schema":
			return 0
		case "table", "view", "CTE", "temp table", "table variable":
			return 1
		case "table-valued function", "table-valued constructor":
			return 2
		case "database":
			return 3
		case "linked server":
			return 4
		case "string":
			return 5
		}
		return 6
	}
	if item.Label == "*" && item.Detail == "keyword" {
		return 3
	}
	switch item.Detail {
	case "table reference", "system stored procedure":
		return 0
	case "outer reference":
		return 2
	case "string":
		return 3
	case "function":
		if _, name, udf := strings.Cut(item.Label, "."); udf {
			// One named as a built-in ranks after it: "sum" Tabs to SUM.
			if _, shadows := completionBuiltins[strings.ToUpper(name)]; !shadows {
				return completionGroupUDF
			}
			item = &editor.CompletionItem{Label: name, Detail: item.Detail}
		}
		if completionBuiltins[strings.ToUpper(item.Label)].kind&(builtinAggregate|builtinFabricAggregate|builtinWindow) != 0 {
			return 6
		}
		return 5
	case "table-valued function", "expression", "predicate":
		return 5
	case "schema", "table", "view", "CTE", "temp table", "table variable":
		return 7
	case "database", "linked server":
		return 8
	case "keyword":
		return 10
	}
	return 1
}

// ---------------------------------------------------------------------------
// Icons and formatting
// ---------------------------------------------------------------------------

func (p *QueryPanel) tableIcon(t gosmo.CatalogObjectType) rune {
	nt := NodeTable
	switch t {
	case gosmo.CatalogView:
		nt = NodeView
	case gosmo.CatalogFunction:
		nt = NodeFunction
	}
	return nodeIcon(nodeData{Type: nt}, p.app.cfg.IconStyle, false)
}

func (p *QueryPanel) columnIcon() rune {
	return nodeIcon(nodeData{Type: NodeColumn}, p.app.cfg.IconStyle, false)
}

func (p *QueryPanel) schemaIcon() rune {
	return nodeIcon(nodeData{Type: NodeSchema}, p.app.cfg.IconStyle, false)
}

// formatColumnType renders a CatalogColumn's type plus, when it's not nullable, a
// ", not null" suffix — used by IntelliSense's completion detail text, where a
// nullable column's detail stays bare to save popup width.
//
// A column with no DataType is a synthetic one whose type could not be worked out
// (a derived table's or CTE's expression column). It renders as the bare word
// "column": nullability is unknown too, and a zero CatalogColumn has IsNullable
// false, so the suffix would otherwise assert NOT NULL about the columns this code
// knows least about.
func formatColumnType(col gosmo.CatalogColumn) string {
	if col.DataType == "" {
		return "column"
	}
	t := gosmo.TypeString(col.DataType, col.MaxLength, col.Precision, col.Scale)
	if !col.IsNullable {
		t += ", not null"
	}
	return t
}
