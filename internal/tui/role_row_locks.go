package tui

import "github.com/radix29/tuikit/propsheet"

// The notes under a role grid with locked rows. "Your login", not "this login":
// Login Properties is about another one.
const (
	serverRolesLockedNote = "✓ or ✗ in place of a checkbox marks a role your login may not change: " +
		"a fixed server role takes membership in that role or sysadmin, any other takes ALTER on the role."
	databaseRolesLockedNote = "✓ or ✗ in place of a checkbox marks a role your login may not change: " +
		"a fixed database role takes db_owner, any other takes ALTER on the role."
)

// lockRoleRows locks the first n rows of a role membership grid for which may
// is false, and returns their indexes. Call it after SetRows, which clears locks.
func lockRoleRows(grid *propsheet.ToggleGridRow, n int, may func(row int) bool) []int {
	var locked []int
	for i := range n {
		if !may(i) {
			grid.SetRowReadOnly(i, true)
			locked = append(locked, i)
		}
	}
	return locked
}
