package safety

import (
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
)

// onTypes are the object types whose name an ON clause scopes: INDEX ix ON t,
// STATISTICS s ON t, TRIGGER tr ON {t | DATABASE | ALL SERVER}. Statement.Object
// names the table as well, since the index or trigger name alone does not say
// what the statement touches.
var onTypes = map[string]bool{
	"INDEX": true, "XML INDEX": true, "SELECTIVE XML INDEX": true, "FULLTEXT INDEX": true,
	"STATISTICS": true, "TRIGGER": true,
}

// objectList is what a CREATE, ALTER, DROP, DISABLE or ENABLE whose object
// type is typ names, read from toks[i] as written: the name, every name of the
// comma-separated list when list is set (DROP TABLE a, b → "a, b"), each with
// its ON clause when typ takes one (onTypes: "ix ON dbo.t"). ALL ON dbo.t and
// a FULLTEXT INDEX, which has no name of its own, are the table alone; ALL ON
// DATABASE and ALL ON ALL SERVER stay as written.
func objectList(toks []token, i int, typ string, list bool) string {
	var items []string
	for {
		item, next := "", i
		if onTypes[typ] && i < len(toks) && toks[i].is("ON") {
			item, next = onTarget(toks, i+1)
		} else {
			n, after, ok := readName(toks, i)
			if !ok {
				break
			}
			item, next = n.raw, after
			if onTypes[typ] && next < len(toks) && toks[next].is("ON") {
				var target string
				target, next = onTarget(toks, next+1)
				if toks[i].is("ALL") && after == i+1 && target != "ALL SERVER" && target != "DATABASE" {
					item = target
				} else {
					item += " ON " + target
				}
			}
		}
		if item != "" {
			items = append(items, item)
		}
		// The legacy DROP INDEX ix ON t WITH (…), ix2 ON t2.
		if next+1 < len(toks) && toks[next].is("WITH") && toks[next+1].punct("(") {
			d := toks[next].depth
			for next += 2; next < len(toks) && toks[next].depth > d; next++ {
			}
		}
		if !list || next >= len(toks) || !toks[next].punct(",") || next == i {
			break
		}
		i = next + 1
	}
	return strings.Join(items, ", ")
}

// onTarget reads an ON clause's target from toks[j]: ALL SERVER, DATABASE or a
// table's name as written, and the index after it.
func onTarget(toks []token, j int) (string, int) {
	switch {
	case j+1 < len(toks) && toks[j].is("ALL") && toks[j+1].is("SERVER"):
		return "ALL SERVER", j + 2
	case j < len(toks) && toks[j].is("DATABASE"):
		return "DATABASE", j + 1
	}
	n, next, _ := readName(toks, j)
	return n.raw, next
}

// backupRestore gives a BACKUP or RESTORE statement its leader and object:
// BACKUP DATABASE d, RESTORE SERVICE MASTER KEY, RESTORE HEADERONLY (no
// object: FROM DISK = … is where it reads, not what it acts on).
func backupRestore(st *Statement, toks []token) {
	if len(toks) < 2 || toks[1].kind != sqltext.KindWord {
		return
	}
	typ := objectType(toks, 1)
	j := 1 + len(strings.Fields(typ))
	st.Leader += " " + typ
	if unnamedObjects[typ] || j < len(toks) && (toks[j].is("FROM") || toks[j].is("TO") || toks[j].is("WITH")) {
		return
	}
	st.Object = objectName(toks, j)
}

// objectType is the object type whose first word is toks[i], continued
// through objectWords: MASTER KEY, SERVICE MASTER KEY, DATABASE SCOPED
// CONFIGURATION. "" when toks[i] is no word.
func objectType(toks []token, i int) string {
	if i >= len(toks) || toks[i].kind != sqltext.KindWord {
		return ""
	}
	typ := toks[i].word
	for j := i + 1; j < len(toks) && toks[j].kind == sqltext.KindWord && objectWords[typ+" "+toks[j].word]; j++ {
		typ += " " + toks[j].word
	}
	return typ
}
