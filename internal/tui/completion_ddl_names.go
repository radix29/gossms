package tui

import (
	"slices"
	"strings"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// The objects DDL names that no query does: indexes, triggers, sequences and
// synonyms, which come with the database's catalog, and those read when first
// asked for (securityNames), which are the rest.

// ddlNamedItems is the indexes, triggers, sequences or synonyms d takes. An
// index, and a database's or server's trigger, brings the ON it cannot do
// without, as does a table's trigger in ENABLE and DISABLE TRIGGER, unless the
// statement has one already, which then limits the names to its table's.
func (p *QueryPanel) ddlNamedItems(pos *completionPosition, inv *completionInventory, d sqlparse.DDL) (items []editor.CompletionItem, wait bool) {
	var after []sqlparse.Token
	for i, tok := range pos.stmtTokens {
		if tok.Start >= pos.upTo {
			after = pos.stmtTokens[i:]
			break
		}
	}
	target, onServer, on := sqlparse.DDLOnTarget(after, d.Kinds == sqlparse.DDLTrigger)
	ofTable := len(d.Table) > 0 // ALTER TABLE t DISABLE TRIGGER
	onDatabase := on && len(target) == 1 && d.Kinds == sqlparse.DDLTrigger && strings.EqualFold(target[0], "DATABASE")
	onTable := on && !onDatabase && !onServer
	if onTable {
		d.Table = target
	}
	var table *gosmo.CatalogObject
	if ofTable || onTable {
		if _, inv, table, wait = p.ddlTable(pos, inv, d); table == nil {
			return nil, wait
		}
	}
	// "[IX" is closed around what is inserted, so nothing may follow the name.
	nameOnly := on || pos.state != sqlparse.LexNormal
	pl := strings.ToLower(pos.prefix)
	unqualified := func(name, detail, onWhat string) {
		ok, partial := nameMatch(name, pl)
		if !ok || len(pos.chain) > 0 {
			return
		}
		item := editor.CompletionItem{Text: gosmo.QuoteNameIfNeeded(name), Label: name, Detail: detail, Partial: partial, AppendSpace: !ofTable}
		if onWhat != "" {
			item.Label += " ON " + onWhat
			if !nameOnly {
				item.Text += " ON " + onWhat
			}
		}
		items = append(items, item)
	}
	for _, o := range inv.named {
		if onServer || table != nil && (o.Schema != table.Schema || o.Parent != table.Name) ||
			slices.ContainsFunc(d.Listed, func(name string) bool { return inv.sameName(name, o.Name) }) {
			continue
		}
		detail, parent := "", ""
		switch {
		case o.Kind == gosmo.CatalogIndex && d.Kinds == sqlparse.DDLIndex:
			if d.Use == sqlparse.DDLDropped && o.Constraint {
				continue
			}
			unqualified(o.Name, "index", gosmo.QuoteNameIfNeeded(o.Schema)+"."+gosmo.QuoteNameIfNeeded(o.Parent))
			continue
		case o.Kind == gosmo.CatalogDatabaseTrigger && d.Kinds == sqlparse.DDLTrigger:
			unqualified(o.Name, "database trigger", "DATABASE")
			continue
		case o.Kind == gosmo.CatalogTrigger && d.Kinds == sqlparse.DDLTrigger && !onDatabase:
			if ofTable {
				unqualified(o.Name, "trigger", "")
				continue
			}
			detail = "trigger"
			if d.Toggled {
				parent = " ON " + gosmo.QuoteNameIfNeeded(o.Schema) + "." + gosmo.QuoteNameIfNeeded(o.Parent)
			}
		case o.Kind == gosmo.CatalogSequence && d.Kinds == sqlparse.DDLSequence:
			detail = "sequence"
		case o.Kind == gosmo.CatalogSynonym && d.Kinds == sqlparse.DDLSynonym:
			detail = "synonym"
		default:
			continue
		}
		if item, ok := ddlNameItem(inv, o.Schema, o.Name, detail, pos.chain, pos.prefix); ok {
			item.Label += parent
			if !nameOnly {
				item.Text += parent
			}
			items = append(items, item)
		}
	}
	loading := false
	if d.Kinds == sqlparse.DDLTrigger && !ofTable && (!on || onServer) && p.securityClassSupported("SERVER") {
		var triggers []securityName
		triggers, loading = p.securityNames("server-triggers")
		for _, t := range triggers {
			if !slices.ContainsFunc(d.Listed, func(name string) bool { return gosmo.SameName(serverCollation(p.conn), name, t.name) }) {
				unqualified(t.name, "server trigger", "ALL SERVER")
			}
		}
	}
	sortCompletionItems(items)
	if loading {
		items = append(items, loadingCompletionItem)
	}
	return items, false
}

// ddlLazyClass is the securityName class of each kind ddlLazyItems offers,
// statistics apart.
var ddlLazyClass = map[string]sqlparse.DDLKind{
	"SCHEMA": sqlparse.DDLSchema, "USER": sqlparse.DDLUser, "ROLE": sqlparse.DDLRole,
	"APPLICATION ROLE": sqlparse.DDLApplicationRole, "LOGIN": sqlparse.DDLLogin, "SERVER ROLE": sqlparse.DDLServerRole,
	"FILEGROUP": sqlparse.DDLFileGroup, "FILESTREAM FILEGROUP": sqlparse.DDLOtherFileGroup,
	"MEMORY-OPTIMIZED FILEGROUP": sqlparse.DDLOtherFileGroup, "PARTITION SCHEME": sqlparse.DDLPartitionScheme,
}

const (
	ddlServerKinds  = sqlparse.DDLLogin | sqlparse.DDLServerRole
	ddlStorageKinds = sqlparse.DDLFileGroup | sqlparse.DDLOtherFileGroup | sqlparse.DDLPartitionScheme
	ddlLazyKinds    = sqlparse.DDLSchema | sqlparse.DDLStatistic | sqlparse.DDLUser | sqlparse.DDLRole |
		sqlparse.DDLApplicationRole | ddlServerKinds | ddlStorageKinds
)

// ddlLazyItems is the schemas, statistics, principals, filegroups or partition
// schemes d takes.
func (p *QueryPanel) ddlLazyItems(pos *completionPosition, inv *completionInventory, d sqlparse.DDL) (items []editor.CompletionItem, wait bool) {
	if d.Kinds == sqlparse.DDLStatistic {
		return p.ddlStatisticItems(pos, inv, d)
	}
	kind, collation := "database-principals", inv.collation
	switch {
	case d.Kinds == sqlparse.DDLSchema:
		kind = "schemas"
	case d.Kinds&ddlStorageKinds != 0:
		if p.conn.IsFabricDW() || d.Database != "" && !gosmo.SameName(serverCollation(p.conn), d.Database, p.database) {
			return nil, false
		}
		kind = "filegroups"
	case d.Kinds&ddlServerKinds != 0:
		if !p.securityClassSupported("SERVER") {
			return nil, false
		}
		kind, collation = "server-principals", serverCollation(p.conn)
		if d.Kinds == sqlparse.DDLLogin {
			kind = "server-logins"
		}
	}
	all, loading := p.securityNames(kind)
	if kind == "schemas" && !loading && len(all) == 0 { // the read failed
		all, loading = p.securityNames("SCHEMA")
	}
	var names []securityName
	for _, name := range all {
		if d.Kinds&ddlLazyClass[name.class] != 0 && !ddlRefused(d.Use, name) &&
			!slices.ContainsFunc(d.Listed, func(s string) bool { return gosmo.SameName(collation, s, name.name) }) {
			names = append(names, name)
		}
	}
	return p.securityNameCandidates(pos, names, pos.chain, nil, loading, collation), false
}

// ddlRefused reports a name the server refuses for use whatever the login's
// rights: probed on SQL Server 2025.
func ddlRefused(use sqlparse.DDLUse, name securityName) bool {
	switch name.class {
	case "USER":
		switch name.name {
		case "sys", "INFORMATION_SCHEMA":
			return true
		case "dbo":
			return use != sqlparse.DDLOwner
		case "guest":
			return use == sqlparse.DDLDropped
		}
	case "ROLE", "SERVER ROLE":
		return name.name == "public" || name.fixed && (use == sqlparse.DDLDropped || use == sqlparse.DDLMember)
	case "LOGIN":
		return name.fixed && (use == sqlparse.DDLDropped || use == sqlparse.DDLMember || use == sqlparse.DDLMapped)
	case "SCHEMA":
		// A fixed role's schema can be dropped.
		switch name.name {
		case "sys", "INFORMATION_SCHEMA":
			return use != sqlparse.DDLNamed
		case "dbo", "guest":
			return use == sqlparse.DDLDropped
		}
	case "FILEGROUP":
		return name.fixed && use == sqlparse.DDLDropped
	}
	return false
}

// ddlStatisticItems is the statistics d takes: those of its table alone (UPDATE
// STATISTICS), else each under its table's name (DROP STATISTICS), which the
// typed prefix may match as well.
func (p *QueryPanel) ddlStatisticItems(pos *completionPosition, inv *completionInventory, d sqlparse.DDL) (items []editor.CompletionItem, wait bool) {
	pl := strings.ToLower(pos.prefix)
	schema, parent, bare := "", "", false // what is typed or named already
	if len(d.Table) > 0 {
		_, in, table, pending := p.ddlTable(pos, inv, d)
		if table == nil || in != inv || len(pos.chain) > 0 {
			return nil, pending
		}
		schema, parent, bare = table.Schema, table.Name, true
	} else {
		switch len(pos.chain) {
		case 0:
		case 1:
			if slices.ContainsFunc(inv.catalog.Schemas, func(s string) bool { return inv.sameName(s, pos.chain[0]) }) {
				schema = pos.chain[0]
				break
			}
			fallthrough
		case 2:
			name := targetRef(pos.chain)
			for _, s := range inv.qualifierSchemas(name.Schema) {
				if obj := findCatalogObject(inv, nil, s, name.Name); obj != nil {
					schema, parent, bare = obj.Schema, obj.Name, true
					break
				}
			}
			if !bare {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	names, loading := p.securityNames("statistics")
	for _, st := range names {
		if d.Use == sqlparse.DDLDropped && st.class == "INDEX STATISTIC" || // the server refuses it
			schema != "" && !inv.sameName(schema, st.schema) || parent != "" && !inv.sameName(parent, st.parent) ||
			slices.ContainsFunc(d.Listed, func(s string) bool { return inv.sameName(s, st.name) }) {
			continue
		}
		ok, partial := nameMatch(st.name, pl)
		if !bare {
			if byTable, within := nameMatch(st.parent, pl); byTable && (!ok || partial) {
				ok, partial = true, within
			}
		}
		if !ok {
			continue
		}
		item := editor.CompletionItem{Text: gosmo.QuoteNameIfNeeded(st.name), Label: st.name, Detail: strings.ToLower(st.class),
			Partial: partial, AppendSpace: !d.Open, Soft: d.Optional && pos.prefix == ""}
		if !bare {
			item.Text = gosmo.QuoteNameIfNeeded(st.parent) + "." + item.Text
			item.Label = st.schema + "." + st.parent + "." + st.name
			if schema == "" {
				item.Text = gosmo.QuoteNameIfNeeded(st.schema) + "." + item.Text
			}
		}
		items = append(items, item)
	}
	sortCompletionItems(items)
	if loading {
		items = append(items, loadingCompletionItem)
	}
	return items, false
}
