//go:build livedb

// Live check of New Policy and Policy Properties: every system policy loads
// without becoming dirty, and a throwaway policy is created, edited and read
// back.
//
//	go test -tags livedb ./internal/tui/ -run TestLivePolicyProperties -v \
//	  -livedb 'sqlserver://sa:PASS@host?TrustServerCertificate=true'
//
// The writes run in a transaction that is rolled back, and the policy is never
// enabled on change.
package tui

import (
	"context"
	"errors"
	"testing"

	gosmo "github.com/radix29/gosmo"
)

func TestLivePolicyProperties(t *testing.T) {
	sc, ctx := livePropConn(t)
	pm := sc.Server.Policies()
	policies, err := pm.Policies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range policies {
		for _, page := range policyPropPages(sc, p.Name) {
			f, _, err := page.load(ctx)
			if err != nil {
				t.Errorf("%s, %s: %v", p.Name, page.title, err)
			} else if f.Dirty() || p.IsSystem != f.ReadOnly() {
				t.Errorf("%s, %s: dirty %v, read-only %v", p.Name, page.title, f.Dirty(), f.ReadOnly())
			}
		}
	}

	rollback := errors.New("rolled back on purpose")
	err = sc.Server.InTransaction(ctx, func(ctx context.Context) error {
		const name = "gossms_live_policy"
		condition := func(name, facet, property string) {
			t.Helper()
			if _, err := pm.CreateCondition(ctx, gosmo.CreatePolicyConditionRequest{Name: name, Facet: facet,
				Expression: &gosmo.PolicyOperator{Op: "!=", Left: &gosmo.PolicyAttribute{Name: property, TypeClass: "String"},
					Right: policyString("gossms_none")}}); err != nil {
				t.Fatal(err)
			}
		}
		condition("gossms_live_check", "IDatabaseOptions", "Name")
		condition("gossms_live_multi", "IMultipartNameFacet", "Name")
		condition("gossms_live_db", "Database", "Name")
		condition("gossms_live_owner", "Database", "Owner")
		condition("gossms_live_server", "Server", "Name")
		sch, err := sc.Server.CreateSchedule(ctx, gosmo.CreateScheduleRequest{Name: "gossms_live_sched", Enabled: false,
			FreqType: gosmo.FreqDaily, FreqInterval: 1, FreqSubdayType: gosmo.SubdayOnce})
		if err != nil {
			return err
		}

		pf, err := fetchPolicyPrefetch(ctx, sc)
		if err != nil {
			return err
		}
		d := &NewPolicyDialog{}
		buildNew(t, &d.newObjectDialog, 2, func() { d.sc = sc; d.buildPages(pf) })
		f := d.forms[0]
		editText(t, f, "Policy name", name)
		chooseSelect(t, f, "Check condition", "Database Options: gossms_live_check")
		chooseSelect(t, f, "Selected line applies to", "gossms_live_db")
		chooseSelect(t, f, "Evaluation mode", "On schedule")
		chooseSelect(t, f, "Schedule", "gossms_live_sched")
		chooseSelect(t, f, "Server restriction", "gossms_live_server")
		editSelect(t, d.forms[1], "Category", pf.categories[0].Name)
		editText(t, d.forms[1], "Address", "http://example.com/x")
		if err := d.preflight(); err != nil {
			return err
		}
		if err := d.applyFns[0](ctx); err != nil {
			return err
		}
		read := func() (*gosmo.Policy, *gosmo.PolicyObjectSet) {
			t.Helper()
			p, err := pm.PolicyByName(ctx, name)
			if err != nil {
				t.Fatal(err)
			}
			set, err := pm.ObjectSetByName(ctx, p.ObjectSetName)
			if err != nil {
				t.Fatal(err)
			}
			return p, set
		}
		p, set := read()
		if p.EvaluationMode != gosmo.PolicyOnSchedule || p.ScheduleUID != sch.UID || p.RootConditionName != "gossms_live_server" ||
			p.Category != pf.categories[0].Name || p.HelpLink != "http://example.com/x" || p.IsEnabled ||
			!set.TargetSets[0].IsEnabled || set.TargetSets[0].Levels[0].ConditionName != "gossms_live_db" {
			t.Errorf("created %+v, %+v", p, set.TargetSets[0])
		}

		edit := func(page int) {
			t.Helper()
			f, apply, err := policyPropPages(sc, name)[page].load(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if f.Dirty() {
				t.Error("dirty as loaded")
			}
			switch page {
			case 0:
				chooseSelect(t, f, "Evaluation mode", "On change: log only")
			case 1:
				editText(t, f, "Address", "")
			}
			if err := f.Validate(); err != nil {
				t.Fatal(err)
			}
			if err := apply(ctx); err != nil {
				t.Fatal(err)
			}
		}
		edit(1)
		if p, _ := read(); p.HelpLink != "" || p.ScheduleUID != sch.UID || p.RootConditionName == "" {
			t.Errorf("after the address: %+v", p)
		}
		edit(0)
		if p, _ := read(); p.EvaluationMode != gosmo.PolicyOnChangeLogOnly || p.ScheduleUID != "" || p.RootConditionName != "" || p.IsEnabled {
			t.Errorf("after the mode: %+v", p)
		}

		// Another facet, with a second object set in place of the first.
		f, apply, err := policyPropPages(sc, name)[0].load(ctx)
		if err != nil {
			return err
		}
		chooseSelect(t, f, "Check condition", "Multipart Name: gossms_live_multi")
		activateGridCell(t, plainGrid(t, f), 1, "Table", 0)
		if err := apply(ctx); err != nil {
			return err
		}
		if _, set := read(); set.Facet != "IMultipartNameFacet" || len(set.TargetSets) != 8 || !storedPolicyTargets(nil, set).anyOn() {
			t.Errorf("after the facet: %+v", set)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Errorf("writes: %v", err)
	}
	for _, c := range []struct {
		name string
		read func() error
	}{{"policy", func() error { _, err := pm.PolicyByName(ctx, "gossms_live_policy"); return err }},
		{"condition", func() error { _, err := pm.ConditionByName(ctx, "gossms_live_db"); return err }}} {
		if err := c.read(); !errors.Is(err, gosmo.ErrNotFound) {
			t.Errorf("the throwaway %s is still there: %v", c.name, err)
		}
	}
}
