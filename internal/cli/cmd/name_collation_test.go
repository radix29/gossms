package cmd

import (
	"testing"

	"github.com/radix29/gossms/internal/cli/clitest"
)

// equalFoldAllowed is every function of this package that may call
// strings.EqualFold, with why: docs/db-rules.md's rule is that SQL Server
// names compare under the scope's collation (gosmo.SameName with
// serverCollation or catalogCollation), never case-blind. Each entry is the
// enclosing function (Type.method for a method) and the reason it is not a
// name comparison, or is the rule's exact-first convenience.
var equalFoldAllowed = map[string]string{
	// matchName convenience: exact first, then a unique fold — over catalog
	// spelling, not a comparison.
	"matchName":              "matchName convenience: exact first, unique fold",
	"matchColumns":           "matchName convenience: exact first, unique fold",
	"matchFileColumn":        "matchName convenience: exact first, unique fold",
	"resolveStep":            "matchName convenience: exact first, unique fold",
	"resolveType":            "matchName convenience: exact first, then fold",
	"explicitMoves":          "matchName convenience: exact first, then fold",
	"plannedPaths":           "matchName convenience: exact first, then fold (one database's files, by id)",
	"Deps.maintIndexRebuild": "matchName convenience: exact first, then fold",
	"Deps.maintUpdateStats":  "matchName convenience: exact first, then fold",

	// Names case-insensitive by definition.
	"aliasOf":             "configuration name, case-insensitive by definition",
	"resolveConfig":       "configuration name, case-insensitive by definition",
	"plannedSet":          "configuration name, case-insensitive by definition",
	"resolveScopedConfig": "configuration name, case-insensitive by definition",
	"Deps.dbCreate":       "collation name, case-insensitive by definition",

	// Not names: values and status text.
	"Deps.dbList":            "database state value (--state), not a name",
	"Deps.dbScopedConfigSet": "a scoped configuration's value, not a name",
	"checkAgentRunning":      "Agent status text, not a name",

	// User-facing list filters, case-insensitive by design.
	"listFilter.matches":           "object list filter is case-insensitive by design",
	"sessionFilter.keep":           "session list filter is case-insensitive by design",
	"Deps.maintIndexFragmentation": "--schema list filter is case-insensitive by design, as object list's",
	"Deps.jobList":                 "job category list filter is case-insensitive by design",

	// Refusing a duplicate in any case only refuses more.
	"readParams":   "--param given twice in any case is refused: refusing more is safe",
	"parseRestore": "--with-move naming a file twice in any case is refused: refusing more is safe",
}

// TestCLIComparesNamesUnderCollation fails on any strings.EqualFold call in
// this package's non-test files outside equalFoldAllowed, and on an entry
// that no longer calls it. The rule was broken here three reviews running
// (2026-11-23 B4, 2026-11-27 B3, 2026-11-27 second pass B3); package safety
// has its own (TestSafetyComparesNoNamesCaseBlind).
func TestCLIComparesNamesUnderCollation(t *testing.T) {
	clitest.CheckNoEqualFold(t, equalFoldAllowed)
}
