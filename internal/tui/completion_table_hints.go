package tui

import (
	"slices"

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
// the table takes there beside those listed before the cursor. Inside a hint's
// own group (INDEX's indexes) it offers nothing.
func (p *QueryPanel) tableHintCandidates(pos *completionPosition) ([]editor.CompletionItem, bool) {
	l, ok := sqlparse.TableHintsAt(pos.buf, pos.tokens, pos.at)
	if !ok {
		return nil, false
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
