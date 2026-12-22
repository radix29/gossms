package tui

import (
	"slices"

	gosmo "github.com/radix29/gosmo"
)

// policy_targets.go is the model behind the policy dialogs' Against targets
// grid, no widgets: a policy's target sets, each with the condition on every
// level, as grid lines and as what a write takes.

// policyTarget is one kind of object a policy can apply to.
type policyTarget struct {
	skeleton string
	object   string // shown for a target with no levels: Server
	on       bool
	levels   []policyTargetLevel // outermost first, as gosmo has them
}

// policyTargetLevel is one level and the condition that restricts it, empty for
// every object.
type policyTargetLevel struct {
	gosmo.PolicyFacetTargetLevel
	condition string
}

func (t policyTarget) equal(o policyTarget) bool {
	return t.skeleton == o.skeleton && t.on == o.on && slices.Equal(t.levels, o.levels)
}

type policyTargets []policyTarget

func (ts policyTargets) clone() policyTargets {
	out := slices.Clone(ts)
	for i := range out {
		out[i].levels = slices.Clone(out[i].levels)
	}
	return out
}

func (ts policyTargets) equal(o policyTargets) bool {
	return slices.EqualFunc(ts, o, policyTarget.equal)
}

// newPolicyTargets are the targets a new policy on facet starts with, as in
// SSMS: a facet's only one is ticked, several are left for the user to choose.
func newPolicyTargets(facet *gosmo.PolicyFacetInfo) policyTargets {
	if facet == nil {
		return nil
	}
	var ts policyTargets
	for _, ft := range facet.Targets {
		t := policyTarget{skeleton: ft.TypeSkeleton, object: ft.Object, on: len(facet.Targets) == 1}
		for _, l := range ft.Levels {
			t.levels = append(t.levels, policyTargetLevel{PolicyFacetTargetLevel: l})
		}
		ts = append(ts, t)
	}
	return ts
}

// storedPolicyTargets are an object set's targets. Only those stored: a facet
// may have gained some since, and a write that names one the set does not have
// fails. facet gives the levels their class names; without it their stored
// names stand in.
func storedPolicyTargets(facet *gosmo.PolicyFacetInfo, set *gosmo.PolicyObjectSet) policyTargets {
	var ts policyTargets
	for _, stored := range set.TargetSets {
		t := policyTarget{skeleton: stored.TypeSkeleton, object: stored.TypeSkeleton, on: stored.IsEnabled}
		var known []gosmo.PolicyFacetTargetLevel
		if facet != nil {
			for _, ft := range facet.Targets {
				if ft.TypeSkeleton == stored.TypeSkeleton {
					t.object, known = ft.Object, ft.Levels
				}
			}
		}
		for _, l := range stored.Levels {
			level := gosmo.PolicyFacetTargetLevel{TypeSkeleton: l.TypeSkeleton, Name: l.Name, Object: l.Name}
			for _, k := range known {
				if k.TypeSkeleton == l.TypeSkeleton {
					level = k
				}
			}
			t.levels = append(t.levels, policyTargetLevel{level, l.ConditionName})
		}
		ts = append(ts, t)
	}
	return ts
}

// specs are the targets as a write takes them, unticked ones included: they
// keep their conditions.
func (ts policyTargets) specs() []gosmo.PolicyTargetSpec {
	out := make([]gosmo.PolicyTargetSpec, len(ts))
	for i, t := range ts {
		out[i] = gosmo.PolicyTargetSpec{TypeSkeleton: t.skeleton, IsEnabled: t.on}
		for _, l := range t.levels {
			if l.condition != "" {
				out[i].Levels = append(out[i].Levels, gosmo.PolicyTargetLevelSpec{TypeSkeleton: l.TypeSkeleton, Condition: l.condition})
			}
		}
	}
	return out
}

// anyOn reports whether the policy applies to anything.
func (ts policyTargets) anyOn() bool {
	return slices.ContainsFunc(ts, func(t policyTarget) bool { return t.on })
}

// policyTargetLine is one line of the grid: a level of a target, or a target
// that has none.
type policyTargetLine struct {
	target int
	level  int  // -1 for a target with no levels
	first  bool // the line that carries the target's checkbox
}

// lines lists the targets the way SSMS reads them, innermost level first:
// "Every Table / in Every Database".
func (ts policyTargets) lines() []policyTargetLine {
	var out []policyTargetLine
	for i, t := range ts {
		if len(t.levels) == 0 {
			out = append(out, policyTargetLine{i, -1, true})
		}
		for l := len(t.levels) - 1; l >= 0; l-- {
			out = append(out, policyTargetLine{i, l, l == len(t.levels)-1})
		}
	}
	return out
}

const policyEvery = "Every"

var policyTargetColumns = []string{"Check", "Target", "Which"}

func (ts policyTargets) cells() [][]string {
	lines := ts.lines()
	rows := make([][]string, len(lines))
	for i, l := range lines {
		t := ts[l.target]
		check, name, which := "", t.object, ""
		if l.level >= 0 {
			name, which = t.levels[l.level].Object, orDefault(t.levels[l.level].condition, policyEvery)
		}
		if l.first {
			check = mapCell(t.on)
		} else {
			name = "  in " + name
		}
		rows[i] = []string{check, name, which}
	}
	return rows
}
