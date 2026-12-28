package tui

import (
	"slices"

	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// ALTER AUTHORIZATION ON class::name, which names a securable as GRANT does
// (completion_security.go). The owner after its TO is sqlparse.DDLAt's.

// authorizationVerb stands for the statement where GRANT, DENY and REVOKE have
// their word.
const authorizationVerb = "ALTER AUTHORIZATION"

// authorizationCandidates answers between the ON and the TO. tokens is the
// statement's.
func (p *QueryPanel) authorizationCandidates(pos *completionPosition, tokens []sqltext.Token) ([]editor.CompletionItem, bool) {
	buf := pos.stmt
	if len(tokens) < 3 || securityWords(buf, tokens[:3]) != authorizationVerb+" ON" || tokens[2].Start >= pos.at {
		return nil, false
	}
	tail := tokens[3:]
	head := tail
	for i, tok := range tail {
		if tok.Start >= pos.at {
			head = tail[:i]
			break
		}
	}
	if securityClauseAt(buf, head, "TO") >= 0 {
		return nil, false
	}
	target := securityTargetIn(buf, tail)
	return p.securityTargetCandidates(pos, head, target, []string{"TAKE OWNERSHIP"}, authorizationVerb), true
}

// authorizationClass reports a class ALTER AUTHORIZATION takes, of those that
// have an owner to take over. Fabric Warehouse documents two.
func (p *QueryPanel) authorizationClass(class string) bool {
	if p.conn.IsFabricDW() {
		return class == "OBJECT" || class == "SCHEMA"
	}
	return class != "APPLICATION ROLE" // the permissions in the code give it one
}

// authorizationNames is the names of class whose owner can be changed, out of
// names. A database is any on the server, not the current one alone.
func (p *QueryPanel) authorizationNames(class string, names []securityName) []securityName {
	names = slices.Clone(names)
	if class == "DATABASE" {
		for _, item := range p.databaseItems("") {
			names = append(names, securityName{class: class, name: item.Label})
		}
	}
	return slices.DeleteFunc(names, authorizationRefused)
}

// authorizationRefused reports a name whose owner no login can change: Msg
// 15150 for a schema, 15109 for a database. A fixed server role is worse:
// SQL Server 2025 ends the session (error 17310). A fixed database role's owner
// does change.
func authorizationRefused(name securityName) bool {
	switch name.class {
	case "SCHEMA":
		return ddlRefused(sqlparse.DDLDropped, name)
	case "SERVER ROLE":
		return name.fixed || name.name == "public"
	case "DATABASE":
		return slices.Contains([]string{"master", "model", "tempdb", "distribution"}, name.name)
	}
	return false
}
