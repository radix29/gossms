package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/core"
)

// ---------------------------------------------------------------------------
// Whole column lists: "SELECT *|" and "SELECT o.*|" expand into the columns
// the star stands for, "INSERT INTO t (|" into the ones an INSERT can name.
//
// A list is written into the script at once, so a column missing from it goes
// unnoticed: where any part of it is a guess (resolveCtx.doubt), none is
// offered.
// ---------------------------------------------------------------------------

const allColumnsLabel = "all columns"

// columnListWidth is the display column a written list wraps at.
const columnListWidth = 100

// starCandidates answers right after a select list's "*" or "q.*" with the
// columns it stands for, in the server's order, qualified when typed so or when
// the query reads more than one table. It passes on when they are not certain.
func (p *QueryPanel) starCandidates(pos *completionPosition) ([]editor.CompletionItem, bool) {
	if pos.state != sqlparse.LexNormal || pos.at != pos.upTo || pos.upTo == 0 || pos.buf[pos.upTo-1] != '*' || pos.scope.Query == nil {
		return nil, false
	}
	start, qualifier, ok := pos.scope.Query.StarAt(pos.buf, pos.upTo-1)
	if !ok {
		return nil, false
	}
	var refs []sqlparse.FromRef
	for _, ref := range pos.scope.Query.From {
		if !ref.Into {
			refs = append(refs, ref)
		}
	}
	if len(refs) == 0 {
		return nil, false
	}
	inv := p.app.ensureCompletionInventory(p.conn, p.database, p.openedAt)
	if inv.loading {
		return []editor.CompletionItem{loadingCompletionItem}, true
	}
	if inv.err != nil || inv.catalog == nil {
		return nil, false
	}
	if qualifier != "" {
		refs = slices.DeleteFunc(refs, func(ref sqlparse.FromRef) bool { return !inv.sameName(refName(ref), qualifier) })
		if len(refs) != 1 {
			return nil, false
		}
	}
	var bindings []sqlparse.Binding
	if sqlparse.ContainsSigil(pos.buf, 0) {
		bindings = p.completionBatch.Bindings(pos.req.Lines, pos.buf, pos.req.Row)
	}
	var pending, doubt bool
	rc := p.panelResolveCtx(inv, pos.scope.CTEs, bindings, &pending)
	rc.doubt, rc.buf = &doubt, pos.buf
	rels := resolveRefs(rc, refs)
	if pending {
		return []editor.CompletionItem{loadingCompletionItem}, true
	}
	if doubt {
		return nil, false
	}
	var names []string
	seen := newNameSet(inv.collation)
	for _, rel := range rels {
		prefix := ""
		if qualifier != "" || len(rels) > 1 {
			if rel.name == "" || seen.Has(rel.name) {
				return nil, false
			}
			seen.Add(rel.name)
			prefix = gosmo.QuoteNameIfNeeded(rel.name) + "."
		}
		for _, col := range starColumns(rel.columns()) {
			names = append(names, prefix+starColumnName(col))
		}
	}
	item, ok := columnListItem(names, pos.buf, start)
	if !ok {
		return nil, false
	}
	item.Icon, item.ReplaceBefore = p.columnIcon(), pos.upTo-start
	return []editor.CompletionItem{item}, true
}

// insertColumnCandidates answers inside an INSERT's column list with the
// target's columns not listed yet and, while the list is empty, all of them at
// once: those an INSERT can give a value, so no identity, computed, rowversion
// or generated column. The identity stays on offer alone, for IDENTITY_INSERT.
func (p *QueryPanel) insertColumnCandidates(pos *completionPosition, post *completionPost) ([]editor.CompletionItem, bool) {
	if pos.hasQualifier || len(pos.chain) > 0 || pos.memberAccess || sqlparse.HasSigil(pos.prefix) {
		return nil, false
	}
	ins, ok := sqlparse.InsertColumnsAt(pos.buf, pos.tokens, pos.at, pos.forwardFrom)
	if !ok || len(ins.Target) > 3 {
		return nil, false
	}
	inv := p.app.ensureCompletionInventory(p.conn, p.database, p.openedAt)
	if inv.loading {
		return []editor.CompletionItem{loadingCompletionItem}, true
	}
	if inv.err != nil || inv.catalog == nil {
		return nil, false
	}
	ref := targetRef(ins.Target)
	var pending bool
	rc := p.panelResolveCtx(inv, pos.scope.CTEs, nil, &pending)
	var cols []gosmo.CatalogColumn
	// A view's columns do not say which of them are computed, nor a SELECT
	// INTO's which inherited the identity.
	all := false
	if sqlparse.HasSigil(ref.Name) {
		rc.bindings = p.completionBatch.Bindings(pos.req.Lines, pos.buf, pos.req.Row)
		b, ok := findBinding(rc.bindings, ref.Name)
		if !ok {
			return nil, false
		}
		cols, all = bindingColumns(rc, b), b.Query == nil
	} else {
		if _, cte := findCTE(inv.collation, rc.ctes, ref.Name); cte && len(ins.Target) == 1 {
			return nil, false
		}
		_, obj := joinTable(rc, ref)
		if obj != nil {
			cols, all = obj.Columns, obj.Type == gosmo.CatalogTable
		}
	}
	if pending {
		return []editor.CompletionItem{loadingCompletionItem}, true
	}
	if len(cols) == 0 {
		return nil, false
	}
	post.collation = inv.collation

	listed := newNameSet(inv.collation)
	for _, name := range ins.Listed {
		listed.Add(name)
	}
	var single []gosmo.CatalogColumn
	var names []string
	hasColumnSet := slices.ContainsFunc(cols, func(c gosmo.CatalogColumn) bool { return c.IsColumnSet })
	for _, col := range cols {
		if !insertableColumn(col) {
			continue
		}
		if col.GraphType == 0 && !listed.Has(col.Name) {
			single = append(single, col)
		}
		// The column set is how a table that has one takes its sparse columns.
		if !col.IsIdentity && !(hasColumnSet && col.IsSparse) {
			names = append(names, starColumnName(col))
		}
	}
	items := p.columnItemsFor(single, pos.prefix)
	if !all || len(ins.Listed) > 0 || pos.state != sqlparse.LexNormal || !strings.HasPrefix(allColumnsLabel, strings.ToLower(pos.prefix)) {
		return items, true
	}
	if item, ok := columnListItem(names, pos.buf, pos.at); ok {
		item.Icon = p.columnIcon()
		// It leads an untyped list; a started word is a column's first.
		at := 0
		if pos.prefix != "" {
			for at < len(items) && !items[at].Partial {
				at++
			}
		}
		items = slices.Insert(items, at, item)
	}
	return items, true
}

// targetRef is the table a statement's dotted name of up to three parts means.
func targetRef(name []string) sqlparse.FromRef {
	n := len(name)
	ref := sqlparse.FromRef{Name: name[n-1]}
	if n > 1 {
		ref.Schema = name[n-2]
	}
	if n > 2 {
		ref.Database = name[0]
	}
	return ref
}

// insertableColumn reports whether an INSERT may name col; an identity one
// only under IDENTITY_INSERT. Of a graph table's own columns, an edge's two
// ends.
func insertableColumn(col gosmo.CatalogColumn) bool {
	switch strings.ToLower(string(col.DataType)) {
	case "timestamp", "rowversion":
		return false
	}
	return !col.IsComputed && col.GeneratedAlwaysType == 0 &&
		(col.GraphType == 0 || col.GraphType == gosmo.GraphColumnFromIDComputed || col.GraphType == gosmo.GraphColumnToIDComputed)
}

// columnListItem is the item that writes names as one list starting at offset
// at of buf, wrapped and aligned there. ok is false for an empty list, or one
// with a name that cannot be written (hasControlChar).
func columnListItem(names []string, buf []rune, at int) (editor.CompletionItem, bool) {
	if len(names) == 0 || slices.ContainsFunc(names, hasControlChar) {
		return editor.CompletionItem{}, false
	}
	line := at
	for line > 0 && buf[line-1] != '\n' {
		line--
	}
	indent := core.DisplayWidth(string(buf[line:at]))
	if indent > columnListWidth/2 {
		indent = 4
	}
	var text strings.Builder
	col := core.DisplayWidth(string(buf[line:at]))
	for i, name := range names {
		w := core.DisplayWidth(name) + len(", ")
		switch {
		case i == 0:
		case col+w > columnListWidth:
			text.WriteString(",\n")
			text.WriteString(strings.Repeat(" ", indent))
			col = indent
		default:
			text.WriteString(", ")
		}
		text.WriteString(name)
		col += w
	}
	detail := fmt.Sprintf("%d columns", len(names))
	if len(names) == 1 {
		detail = "1 column"
	}
	return editor.CompletionItem{Text: text.String(), Label: allColumnsLabel, Detail: detail, Soft: true}, true
}

// starColumns is what "*" returns of a relation's columns: no hidden one, and
// the column set in place of the sparse columns it covers.
func starColumns(cols []gosmo.CatalogColumn) []gosmo.CatalogColumn {
	hasColumnSet := slices.ContainsFunc(cols, func(c gosmo.CatalogColumn) bool { return c.IsColumnSet })
	out := make([]gosmo.CatalogColumn, 0, len(cols))
	for _, c := range cols {
		if !c.IsHidden && !(hasColumnSet && c.IsSparse) {
			out = append(out, c)
		}
	}
	return out
}

// starColumnName writes col's name. A graph table's own columns go by their
// pseudo-column, bare: the catalog has "$node_id_<32 hex digits>".
func starColumnName(col gosmo.CatalogColumn) string {
	if col.GraphType != 0 {
		if i := strings.LastIndexByte(col.Name, '_'); i > 0 && strings.HasPrefix(col.Name, "$") {
			return col.Name[:i]
		}
	}
	return gosmo.QuoteNameIfNeeded(col.Name)
}

// refName is the name ref's columns are qualified by.
func refName(ref sqlparse.FromRef) string {
	if ref.Alias != "" {
		return ref.Alias
	}
	return ref.Name
}

// panelResolveCtx is newResolveCtx with this panel's other databases and
// linked servers; pending is set when one a name needs is still loading.
func (p *QueryPanel) panelResolveCtx(inv *completionInventory, ctes []sqlparse.CTE, bindings []sqlparse.Binding, pending *bool) resolveCtx {
	rc := newResolveCtx(inv, p.app.ensureSysCompletionInventory(p.conn), ctes, bindings)
	rc.buf = p.completionBuf
	rc.otherDB = func(name string) (*completionInventory, bool) { return p.databaseInventory(inv, name) }
	rc.linked = p.linkedObject
	rc.pending = pending
	return rc
}
