package tui

import (
	"testing"
)

// Pressing where an expander would be but the node cannot expand (a leaf), or
// on the blank row space past a folder's label, only selects: no toggle, no
// load, no second OnSelect from the resends or the release.
func TestExplorerMCPressesThatMustOnlySelect(t *testing.T) {
	for name, theme := range mcThemes() {
		t.Run(name, func(t *testing.T) {
			st := mcMouseTree(t, theme, 40, 30)
			oe := st.a.explorer
			// Rows: root 1, Databases 2, Security 3, Logins 4, alice 5 (depth 3: connector x 7..9).
			for _, c := range []struct {
				what string
				x, y int
				want *explorerNode
			}{
				{"leaf connector", 8, 5, st.alice},
				{"blank past a folder label", 30, 3, st.security},
			} {
				st.selects = nil
				before := []bool{st.root.Expanded, st.dbs.Expanded, st.security.Expanded, st.logins.Expanded}
				press(oe, c.x, c.y)
				press(oe, c.x, c.y) // resend of the held press
				release(oe, c.x, c.y)
				if oe.Selected() != c.want || len(st.selects) != 1 || st.selects[0] != c.want {
					t.Fatalf("%s: selected %v, selects %d", c.what, oe.Selected().label, len(st.selects))
				}
				after := []bool{st.root.Expanded, st.dbs.Expanded, st.security.Expanded, st.logins.Expanded}
				for i := range before {
					if before[i] != after[i] {
						t.Fatalf("%s toggled node %d: %v -> %v", c.what, i, before[i], after[i])
					}
				}
			}
		})
	}
}

// The connector of a collapsed, never-loaded folder is a real expander: one
// press expands it and asks for its children exactly once (the lazy load), and
// collapsing it again asks for nothing.
func TestExplorerMCConnectorOnUnloadedFolderLoadsOnce(t *testing.T) {
	for name, theme := range mcThemes() {
		t.Run(name, func(t *testing.T) {
			st := mcMouseTree(t, theme, 40, 30)
			oe := st.a.explorer
			var loads []*explorerNode
			oe.tree.Load = func(n *explorerNode) { loads = append(loads, n) }
			if st.dbs.Expanded || st.dbs.Loaded {
				t.Fatal("setup: Databases must start collapsed and unloaded")
			}
			press(oe, 2, 2) // depth 1 connector columns are 1..3
			press(oe, 2, 2)
			release(oe, 2, 2)
			if !st.dbs.Expanded || len(loads) != 1 || loads[0] != st.dbs {
				t.Fatalf("expanded=%v loads=%v, want expanded with one load of Databases", st.dbs.Expanded, loads)
			}
			press(oe, 2, 2)
			release(oe, 2, 2)
			if st.dbs.Expanded || len(loads) != 1 {
				t.Fatalf("collapse: expanded=%v loads=%d, want collapsed and no new load", st.dbs.Expanded, len(loads))
			}
		})
	}
}
