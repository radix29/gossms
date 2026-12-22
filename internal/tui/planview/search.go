package planview

import (
	"fmt"
	"strings"

	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/widgets"
)

type searchState struct {
	active  bool
	matches []int
	idx     int
}

// findMinBox is the narrowest Find box the row's tools leave: the end caret
// takes a column of its own.
const findMinBox = 2

func (v *PlanView) searchEligibleTab() bool {
	return v.activeTab() == TabTree || v.activeTab() == TabPlan
}

func (v *PlanView) initFind() {
	v.find = widgets.NewInputField("Find: ", 20, false)
	v.find.SetOnToolbar(true)
	v.find.OnChange = func(string) { v.updateSearch() }
}

func (v *PlanView) openFind() {
	if !v.searchSt.active {
		v.initFind()
	}
	v.searchSt.active = true
	v.layout()
	if v.findEligible() {
		v.selectFind()
	}
}

func (v *PlanView) clearSearch() {
	v.searchSt = searchState{idx: -1}
	v.find.SetValue("")
	v.findSelected = false
}

func (v *PlanView) closeFind() {
	v.releaseHeldMouse()
	v.clearSearch()
	v.layout()
}

func (v *PlanView) updateSearch() {
	v.searchSt.matches = nil
	v.searchSt.idx = -1
	q := strings.ToLower(strings.TrimSpace(v.find.Value()))
	if st := v.currentStatement(); st != nil && q != "" {
		for _, n := range st.Nodes() {
			if nodeMatchesQuery(n, q) {
				v.searchSt.matches = append(v.searchSt.matches, n.ID)
			}
		}
	}
}

func (v *PlanView) searchIndicatorText() string {
	if len(v.searchSt.matches) == 0 {
		return "0 matches"
	}
	return fmt.Sprintf("%d/%d matches", v.searchSt.idx+1, len(v.searchSt.matches))
}

func nodeMatchesQuery(n *showplan.Node, q string) bool {
	return strings.Contains(strings.ToLower(n.PhysicalOp), q) ||
		strings.Contains(strings.ToLower(n.DisplayOp()), q) ||
		strings.Contains(strings.ToLower(n.LogicalOp), q) ||
		!n.Object.IsZero() && strings.Contains(strings.ToLower(n.Object.Table), q)
}

func (v *PlanView) jumpToMatch(delta int) {
	n := len(v.searchSt.matches)
	if n == 0 {
		v.notify("No matching operators")
		return
	}
	if v.searchSt.idx < 0 && delta < 0 {
		v.searchSt.idx = 0
	}
	v.searchSt.idx = ((v.searchSt.idx+delta)%n + n) % n
	v.selectNode(v.searchSt.matches[v.searchSt.idx])
}

func (v *PlanView) revealSelection(id int) {
	st := v.currentStatement()
	if st == nil {
		return
	}
	n := len(v.treeSt.collapsed)
	if v.expandAncestorsOf(st.Root, id) && len(v.treeSt.collapsed) != n {
		v.rebuildTreeRows()
	}
}

func (v *PlanView) jumpToWarning(delta int) {
	st := v.currentStatement()
	if st == nil {
		return
	}
	nodes := st.Nodes()
	start := 0
	for i, n := range nodes {
		if n.ID == v.selectedID {
			start = i
			break
		}
	}
	for step := 1; step <= len(nodes); step++ {
		i := ((start+step*delta)%len(nodes) + len(nodes)) % len(nodes)
		if len(nodes[i].Warnings) > 0 {
			v.selectNode(nodes[i].ID)
			return
		}
	}
	v.notify("No operators with warnings")
}
