package safety

import (
	"testing"

	"github.com/radix29/gossms/internal/cli/clitest"
)

// equalFoldAllowed is every function of this package that may call
// strings.EqualFold, with why. The package has no collation, so it never
// decides that two SQL Server names are one: it reports spellings exactly and
// leaves the call to its caller, or refuses (2026-12-03 second review, C1).
var equalFoldAllowed = map[string]string{
	"cteAs":        "a false match with a CTE only refuses more",
	"targetSource": "finds the FROM entry a warning is about; nothing is refused or run on it",
	"aliasOf":      "finds an alias matching only ignoring case, to refuse it",
}

// TestSafetyComparesNoNamesCaseBlind is TestCLIComparesNamesUnderCollation for
// this package.
func TestSafetyComparesNoNamesCaseBlind(t *testing.T) {
	clitest.CheckNoEqualFold(t, equalFoldAllowed)
}
