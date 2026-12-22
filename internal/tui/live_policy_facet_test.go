//go:build livedb

// Live check of Facet Properties: every listed facet's pages load, and between
// them they list every policy and condition on the server once. Reads only.
//
//	go test -tags livedb ./internal/tui/ -run TestLivePolicyFacetProperties -v \
//	  -livedb 'sqlserver://sa:PASS@host?TrustServerCertificate=true'
package tui

import "testing"

func TestLivePolicyFacetProperties(t *testing.T) {
	sc, ctx := livePropConn(t)
	pm := sc.Server.Policies()
	policies, err := pm.Policies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	conditions, err := pm.Conditions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]int{}
	for _, facet := range listedPolicyFacets() {
		for _, page := range policyFacetPropPages(sc, facet.Name) {
			f, apply, err := page.load(ctx)
			if err != nil {
				t.Fatalf("%s, %s: %v", facet.Name, page.title, err)
			}
			if f.Dirty() || apply != nil {
				t.Errorf("%s, %s: dirty %v, apply %v", facet.Name, page.title, f.Dirty(), apply != nil)
			}
			for g, i := plainGrid(t, f), 0; g.Row(i) != nil; i++ {
				listed[page.title]++
			}
		}
	}
	if p, c := listed["Dependent Policies"], listed["Dependent Conditions"]; p != len(policies) || c != len(conditions) || p == 0 {
		t.Errorf("%d policies and %d conditions listed, the server has %d and %d", p, c, len(policies), len(conditions))
	}
}
