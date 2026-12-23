package tui

import (
	"slices"
	"strings"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// joinConditionDetail is a foreign-key join condition's Detail, and what
// completionPost.apply leads the list by.
const joinConditionDetail = "foreign key"

// foreignKeyJoin is one foreign key with both its tables found in the
// inventory: cols[i] on the key's own table references refCols[i] on ref.
type foreignKeyJoin struct {
	ref           *gosmo.CatalogObject
	cols, refCols []string
}

// setForeignKeys indexes keys by the table each is on. A key whose other side
// the login cannot see (gosmo leaves it empty) joins nothing. Called after
// applyCatalog, whose objects it points into.
func (inv *completionInventory) setForeignKeys(keys []*gosmo.ForeignKey) {
	inv.foreignKeys = make(map[*gosmo.CatalogObject][]foreignKeyJoin, len(keys))
	for _, k := range keys {
		table, ok := inv.byQualifiedName.Get(qualifiedKey(k.Schema, k.TableName))
		ref, refOK := inv.byQualifiedName.Get(qualifiedKey(k.ReferencedSchema, k.ReferencedTable))
		if !ok || !refOK || len(k.Columns) == 0 || len(k.Columns) != len(k.ReferencedColumns) {
			continue
		}
		inv.foreignKeys[table] = append(inv.foreignKeys[table], foreignKeyJoin{ref: ref, cols: k.Columns, refCols: k.ReferencedColumns})
	}
}

// joinSide is one table an ON can name: the name that qualifies its columns
// there, and the inventory holding its foreign keys.
type joinSide struct {
	name string
	inv  *completionInventory
	obj  *gosmo.CatalogObject // nil for a CTE, derived table, temp table, ...
}

// joinConditionCandidates offers, right after a join's ON, the whole condition
// each foreign key between its two sides makes, in either direction, the
// joined table's columns first ("o.CustomerId = c.Id" after "JOIN dbo.Orders o
// ON"). It offers nothing where a condition already follows the cursor, or for
// a name both sides carry.
func (p *QueryPanel) joinConditionCandidates(pos *completionPosition, rc resolveCtx) []editor.CompletionItem {
	if pos.state != sqlparse.LexNormal || pos.scope.Query == nil {
		return nil
	}
	join, ok := joinAtCursor(pos)
	if !ok || operandFollows(pos.stmt, pos.forwardFrom) {
		return nil
	}
	left, right := joinSides(rc, pos.scope.Query, join.Left), joinSides(rc, pos.scope.Query, join.Right)
	carriers := func(name string) (n int) {
		for _, s := range slices.Concat(left, right) {
			if rc.inv.sameName(s.name, name) {
				n++
			}
		}
		return n
	}
	pl := strings.ToLower(pos.prefix)
	var items []editor.CompletionItem
	seen := map[string]bool{}
	add := func(joined, other joinSide, joinedCols, otherCols []string) {
		text := joinCondition(joined.name, other.name, joinedCols, otherCols)
		if seen[text] {
			return // two keys over the same columns
		}
		seen[text] = true
		ok, partial := nameMatch(text, pl)
		if !ok || partial {
			// Typed from the other table's end: "c" wants c.Id = o.CustomerId.
			swapped := joinCondition(other.name, joined.name, otherCols, joinedCols)
			if ok2, partial2 := nameMatch(swapped, pl); ok2 && (!ok || !partial2) {
				text, ok, partial = swapped, true, partial2
			}
		}
		if ok {
			items = append(items, editor.CompletionItem{
				Text: text, Label: text, Detail: joinConditionDetail, Icon: p.columnIcon(), Partial: partial,
			})
		}
	}
	for _, r := range right {
		for _, l := range left {
			if r.obj == nil || l.obj == nil || carriers(r.name) > 1 || carriers(l.name) > 1 {
				continue
			}
			for _, k := range r.inv.foreignKeys[r.obj] {
				if k.ref == l.obj {
					add(r, l, k.cols, k.refCols)
				}
			}
			for _, k := range l.inv.foreignKeys[l.obj] {
				if k.ref == r.obj {
					add(r, l, k.refCols, k.cols)
				}
			}
		}
	}
	sortCompletionItemsInContext(items, false, false, false)
	return items
}

// joinAtCursor returns the join whose ON is the last thing before the replaced
// span. The token stream drops operators and literals, so the raw text decides
// that nothing else stands between.
func joinAtCursor(pos *completionPosition) (sqlparse.Join, bool) {
	for _, j := range pos.scope.Query.Joins {
		if after := j.On + len("ON"); after <= pos.at && keywordNextToken(pos.buf[:pos.at], after).Kind == sqltext.KindEnd {
			return j, true
		}
	}
	return sqlparse.Join{}, false
}

// joinSides resolves q.From's refs at the given indexes. Every ref gives a
// side, so one that is no catalog table still counts as carrying its name.
func joinSides(rc resolveCtx, q *sqlparse.Query, refs []int) []joinSide {
	var sides []joinSide
	for _, i := range refs {
		ref := q.From[i]
		side := joinSide{name: ref.Alias}
		if side.name == "" {
			side.name = ref.Name
		}
		if rel, ok := resolveRef(rc, ref); ok && rel.obj != nil && ref.Server == "" {
			side.inv, side.obj = joinTable(rc, ref)
		}
		sides = append(sides, side)
	}
	return sides
}

// joinTable finds the table ref names the way the server would. Column lookup
// takes an unqualified name from any schema; a condition built on that guess
// could join the wrong table.
func joinTable(rc resolveCtx, ref sqlparse.FromRef) (*completionInventory, *gosmo.CatalogObject) {
	inv := rc.inv
	if ref.Database != "" {
		other, ok := rc.database(ref.Database)
		if !ok {
			return nil, nil
		}
		inv = other
	}
	for _, schema := range inv.qualifierSchemas(ref.Schema) {
		if obj, ok := inv.byQualifiedName.Get(qualifiedKey(schema, ref.Name)); ok {
			return inv, obj
		}
	}
	return nil, nil
}

// joinCondition is "a.x = b.y", AND-ed over a composite key's column pairs.
func joinCondition(a, b string, aCols, bCols []string) string {
	a, b = gosmo.QuoteNameIfNeeded(a), gosmo.QuoteNameIfNeeded(b)
	pairs := make([]string, len(aCols))
	for i := range aCols {
		pairs[i] = a + "." + gosmo.QuoteNameIfNeeded(aCols[i]) + " = " + b + "." + gosmo.QuoteNameIfNeeded(bCols[i])
	}
	return strings.Join(pairs, " AND ")
}

// operandFollows reports whether the text at from goes on with an expression,
// which a whole condition inserted before it would break. A reserved word is
// the next clause or statement unless it starts an expression itself.
func operandFollows(buf []rune, from int) bool {
	tok := keywordNextToken(buf, from)
	switch tok.Kind {
	case sqltext.KindEnd:
		return false
	case sqltext.KindPunct:
		return buf[tok.Start] != ')' && buf[tok.Start] != ';'
	case sqltext.KindWord:
	default:
		return true
	}
	word := strings.ToUpper(string(buf[tok.Start:tok.End]))
	switch word {
	case "AND", "OR", "WHERE", "OPTION", "WITH", "SELECT":
		return false
	case "CASE", "NOT", "NULL", "CURRENT_TIMESTAMP", "CURRENT_USER", "SESSION_USER", "SYSTEM_USER", "USER":
		return true
	}
	// LEFT and RIGHT are joins, or calls.
	return !gosmo.IsReservedKeyword(word) || keywordNextIs(buf, tok.End, "(")
}
