package tui

import (
	"strings"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// globalFunction is one @@ function offered beside the variables. warehouse is
// false where it reports on something Fabric Warehouse does not have.
type globalFunction struct {
	name, typ string
	warehouse bool
}

// globalFunctions are the common @@ functions, not every documented one: the
// statistical counters (@@CPU_BUSY, @@PACK_SENT, ...) would only pad the list.
var globalFunctions = []globalFunction{
	{"@@CURSOR_ROWS", "int", false},
	{"@@DATEFIRST", "tinyint", true},
	{"@@DBTS", "varbinary(8)", false},
	{"@@ERROR", "int", true},
	{"@@FETCH_STATUS", "int", false},
	{"@@IDENTITY", "numeric(38,0)", false},
	{"@@LANGUAGE", "nvarchar(128)", true},
	{"@@LOCK_TIMEOUT", "int", true},
	{"@@NESTLEVEL", "int", true},
	{"@@OPTIONS", "int", true},
	{"@@PROCID", "int", true},
	{"@@ROWCOUNT", "int", true},
	{"@@SERVERNAME", "nvarchar(128)", true},
	{"@@SERVICENAME", "nvarchar(128)", false},
	{"@@SPID", "smallint", true},
	{"@@TRANCOUNT", "int", true},
	{"@@VERSION", "nvarchar(300)", true},
}

// variableCandidates answers for a name starting with '@': the variables and
// parameters declared above it in its batch, then the @@ functions, or only
// table variables where a table goes. Where a procedure call's argument starts,
// the procedure's parameters lead. The rest is read from the text alone, so it
// neither waits for the inventory nor falls through to it: nothing else in a
// catalog is spelled this way unbracketed.
func (p *QueryPanel) variableCandidates(pos *completionPosition, post *completionPost) ([]editor.CompletionItem, bool) {
	if pos.state != sqlparse.LexNormal || !strings.HasPrefix(pos.prefix, "@") ||
		pos.hasQualifier || len(pos.chain) > 0 || pos.memberAccess {
		return nil, false
	}
	vars, use := p.completionBatch.Variables(pos.req.Lines, pos.buf, pos.req.Row, pos.pre.BatchStart, pos.at)
	if use == sqlparse.VariableNone {
		return nil, true
	}
	// The instance's collation compares variable names, not the database's.
	post.collation = serverCollation(p.conn)
	pl := strings.ToLower(pos.prefix)
	var items []editor.CompletionItem
	add := func(name, detail string, icon rune) {
		if ok, partial := nameMatch(name, pl); ok {
			items = append(items, editor.CompletionItem{Text: name, Label: name, Detail: detail, Icon: icon, Partial: partial})
		}
	}
	seen := map[string]bool{}
	for _, v := range vars {
		key := gosmo.NameKey(post.collation, v.Name)
		if seen[key] {
			continue
		}
		seen[key] = true
		switch {
		case use == sqlparse.VariableTable:
			if v.Table {
				add(v.Name, "table variable", p.tableIcon(gosmo.CatalogTable))
			} else if v.ReadOnly {
				add(v.Name, v.Type, p.tableIcon(gosmo.CatalogTable))
			}
		case !v.Table:
			add(v.Name, v.Type, p.columnIcon())
		}
	}
	sortCompletionItems(items)
	if use == sqlparse.VariableValue {
		locals := items
		items = nil
		for _, g := range globalFunctions {
			if g.warehouse || !p.conn.IsFabricDW() {
				add(g.name, g.typ, p.tableIcon(gosmo.CatalogFunction))
			}
		}
		items = append(locals, items...)
	}
	return p.withCallParameters(pos, items), true
}
