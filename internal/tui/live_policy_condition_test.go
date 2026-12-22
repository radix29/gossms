//go:build livedb

// Live check of New Condition and Condition Properties: every system condition
// survives the expression editor, and a throwaway condition is created, edited
// and read back.
//
//	go test -tags livedb ./internal/tui/ -run TestLivePolicyCondition -v \
//	  -livedb 'sqlserver://sa:PASS@host?TrustServerCertificate=true'
//
// The writes run in a transaction that is rolled back.
package tui

import (
	"context"
	"errors"
	"testing"

	gosmo "github.com/radix29/gosmo"
)

func TestLivePolicyCondition(t *testing.T) {
	sc, ctx := livePropConn(t)
	pm := sc.Server.Policies()
	conditions, err := pm.Conditions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	system := 0
	for _, c := range conditions {
		if !c.IsSystem {
			continue
		}
		system++
		e, err := c.ParseExpression()
		if err != nil {
			t.Fatal(err)
		}
		facet, ok := gosmo.PolicyFacetInfoByName(c.Facet)
		if !ok {
			t.Errorf("%s: no facet %s", c.Name, c.Facet)
		}
		ed := newPolicyConditionEditor(facet, e)
		got, err := ed.expression()
		if err != nil || got.Text() != e.Text() {
			t.Errorf("%s: %v, %v, want %s", c.Name, got, err, e.Text())
		}
		for i, clause := range ed.m.items {
			ed.reselect(i)
			if p := ed.currentProperty(); clause.whole != nil || p == nil || !ed.value.Enabled() && !ed.pick.Enabled() {
				t.Errorf("%s: clause %d cannot be edited", c.Name, i+1)
			}
		}
	}
	if system != 17 {
		t.Errorf("%d system conditions, want 17", system)
	}

	rollback := errors.New("rolled back on purpose")
	err = sc.Server.InTransaction(ctx, func(ctx context.Context) error {
		const name = "gossms_live_condition"
		d := newConditionDialog(t)
		d.sc = sc
		pf, err := fetchPolicyConditionPrefetch(ctx, sc)
		if err != nil {
			return err
		}
		d.buildPages(pf)
		f := d.forms[0]
		editText(t, f, "Condition name", name)
		editSelect(t, f, "Facet", "Database Options")
		for _, c := range [][3]string{{"@Name", "LIKE", "it's%"}, {"@ID", "NOT IN", "1, 2"}, {"@CreateDate", ">", "2020-01-02"}} {
			clickButton(t, f, "Add")
			chooseSelect(t, f, "Field", c[0])
			chooseSelect(t, f, "Operator", c[1])
			typeInto(t, f, "Value", c[2])
		}
		editEditor(t, d.forms[1], "Description", "line 1\nline 2")
		if err := d.preflight(); err != nil {
			return err
		}
		if err := d.applyFns[0](ctx); err != nil {
			return err
		}
		read := func(want string) {
			t.Helper()
			c, err := pm.ConditionByName(ctx, name)
			if err != nil {
				t.Fatal(err)
			}
			if e, err := c.ParseExpression(); err != nil || e.Text() != want {
				t.Errorf("stored %v, %v, want %s", e, err, want)
			}
		}
		read("@Name LIKE 'it''s%' AND @ID NOT IN (1, 2) AND @CreateDate > DateTime('2020-01-02')")
		if c, err := pm.ConditionByName(ctx, name); err != nil || c.Description != "line 1\r\nline 2" {
			t.Errorf("stored description: %+v, %v", c, err)
		}

		pages := policyConditionPropPages(sc, name)
		f, apply, err := pages[0].load(ctx)
		if err != nil {
			return err
		}
		clickButton(t, f, "Remove")
		chooseSelect(t, f, "Operator", "=")
		typeInto(t, f, "Value", "5")
		if err := apply(ctx); err != nil {
			return err
		}
		read("@ID = 5 AND @CreateDate > DateTime('2020-01-02')")
		f, apply, err = pages[1].load(ctx)
		if err != nil {
			return err
		}
		editEditor(t, f, "Description", "changed")
		if err := apply(ctx); err != nil {
			return err
		}
		if c, err := pm.ConditionByName(ctx, name); err != nil || c.Description != "changed" || c.ModifiedBy == "" {
			t.Errorf("after the description: %+v, %v", c, err)
		}
		read("@ID = 5 AND @CreateDate > DateTime('2020-01-02')")
		_, _, err = pages[2].load(ctx)
		return errors.Join(err, rollback)
	})
	if !errors.Is(err, rollback) {
		t.Errorf("writes: %v", err)
	}
}
