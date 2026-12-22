//go:build livedb

// Live check of Object Explorer's Policy Management tree: the folders' listings,
// and Enable, Rename, Script as and Delete on a throwaway policy and condition.
//
//	go test -tags livedb ./internal/tui/ -run TestLivePolicyExplorer -v \
//	  -livedb 'sqlserver://sa:PASS@host?TrustServerCertificate=true'
//
// The writes run in a transaction that is rolled back.
package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/scripting"
)

func TestLivePolicyExplorer(t *testing.T) {
	sc, ctx := livePropConn(t)
	pm := sc.Server.Policies()
	const name = "gossms_live_policy_explorer"

	list := func(ctx context.Context, folder NodeType) []*explorerNode {
		t.Helper()
		children, err := childLoaders[folder](loaderCtx{ctx: ctx, sc: sc}, &explorerNode{})
		if err != nil {
			t.Fatalf("%s: %v", nodeTypeName(folder), err)
		}
		return children
	}
	for folder, want := range map[NodeType]int{NodeSystemPolicies: 16, NodeSystemPolicyConditions: 17, NodePolicyFacets: 92} {
		got := list(ctx, folder)
		if len(got) != want {
			t.Errorf("%s lists %d, want %d", nodeTypeName(folder), len(got), want)
		}
		for _, n := range got {
			if folder != NodePolicyFacets && (!n.data.IsSystem || n.data.CreateDate.IsZero()) {
				t.Errorf("%s: IsSystem %v, created %v", n.label, n.data.IsSystem, n.data.CreateDate)
			}
		}
	}

	details := func(ctx context.Context, n nodeData) [][]string {
		t.Helper()
		var objs []nodeData
		_, rows, err := fetchNodeDetails(ctx, sc, &explorerNode{data: n}, &objs)
		if err != nil {
			t.Fatalf("%s details: %v", nodeTypeName(n.Type), err)
		}
		return rows
	}
	for folder, want := range map[NodeType]int{NodeSystemPolicies: 16, NodeSystemPolicyConditions: 17, NodePolicyFacets: 92} {
		rows := details(ctx, nodeData{Type: folder})
		if len(rows) != want {
			t.Errorf("%s details list %d, want %d", nodeTypeName(folder), len(rows), want)
		}
		for _, r := range rows {
			if slices.Contains(r[:len(r)-1], "") || strings.Contains(strings.Join(r, ""), "<TypeClass>") {
				t.Errorf("%s details: %q", nodeTypeName(folder), r)
			}
		}
	}

	rollback := errors.New("rolled back on purpose")
	err := sc.Server.InTransaction(ctx, func(ctx context.Context) error {
		cond, err := pm.CreateCondition(ctx, gosmo.CreatePolicyConditionRequest{Name: name, Facet: "ApplicationRole",
			Expression: &gosmo.PolicyOperator{Op: "!=", Left: &gosmo.PolicyAttribute{Name: "Name", TypeClass: "String"},
				Right: &gosmo.PolicyConstant{Type: "System.String", Value: "x"}}})
		if err != nil {
			return err
		}
		if _, err := pm.CreatePolicy(ctx, gosmo.CreatePolicyRequest{Name: name, Condition: cond.Name,
			Facet: cond.Facet, EvaluationMode: gosmo.PolicyOnChangeLogOnly}); err != nil {
			return err
		}
		if got := labelsOfNodes(list(ctx, NodePolicies)); !slices.Contains(got, name+" (Disabled)") {
			t.Errorf("Policies = %q, want the disabled policy", got)
		}
		if err := pm.PolicyRef(name).SetEnabled(ctx, true); err != nil {
			return err
		}
		if got := labelsOfNodes(list(ctx, NodePolicies)); !slices.Contains(got, name) {
			t.Errorf("Policies = %q, want the policy without a suffix", got)
		}
		facet := details(ctx, nodeData{Type: NodePolicyFacet, Name: "ApplicationRole"})
		for _, want := range []string{policyDependentCondition, policyDependentPolicy} {
			if !slices.ContainsFunc(facet, func(r []string) bool { return r[0] == want && r[1] == name }) {
				t.Errorf("facet details have no %s %s: %q", want, name, facet)
			}
		}
		for _, typ := range []NodeType{NodePolicy, NodePolicyCondition} {
			n := nodeData{Type: typ, Name: name}
			if err := objectOps[typ].rename(ctx, sc, n, name+"2"); err != nil {
				return err
			}
			n.Name += "2"
			for _, v := range scripting.Verbs(scriptFamilies[typ].family) {
				text, err := scriptVerbFor(scriptFamilies[typ].family, v).gen(ctx, sc, n)
				if err != nil || !strings.Contains(text, n.Name) {
					t.Errorf("%s: %s = %q, %v", nodeTypeName(typ), scriptVerbLabels[v], text, err)
				}
			}
			// The policy goes first: it holds the condition.
			if err := objectOps[typ].drop(ctx, sc, n); err != nil {
				return err
			}
		}
		for _, folder := range []NodeType{NodePolicies, NodePolicyConditions} {
			for _, l := range labelsOfNodes(list(ctx, folder)) {
				if strings.HasPrefix(l, name) {
					t.Errorf("%s still lists %q", nodeTypeName(folder), l)
				}
			}
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Errorf("writes: %v", err)
	}
}
