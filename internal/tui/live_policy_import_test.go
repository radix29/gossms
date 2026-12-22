//go:build livedb

// Live check of Import Policy and Export Policy: a throwaway policy is exported,
// dropped, imported through the dialog's own page, changed and imported over.
//
//	go test -tags livedb ./internal/tui/ -run TestLivePolicyImport -v \
//	  -livedb 'sqlserver://sa:PASS@host?TrustServerCertificate=true'
//
// The writes run in a transaction that is rolled back.
package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	gosmo "github.com/radix29/gosmo"
)

func TestLivePolicyImport(t *testing.T) {
	sc, ctx := livePropConn(t)
	pm := sc.Server.Policies()
	rollback := errors.New("rolled back on purpose")
	err := sc.Server.InTransaction(ctx, func(ctx context.Context) error {
		const policy, condition = "gossms_live_import", "gossms_live_import_c"
		if _, err := pm.CreateCondition(ctx, gosmo.CreatePolicyConditionRequest{Name: condition, Facet: "IDatabaseOptions",
			Expression: policyCmp(t, "AutoClose", "=", "False")}); err != nil {
			return err
		}
		if _, err := pm.CreatePolicy(ctx, gosmo.CreatePolicyRequest{Name: policy, Condition: condition, Facet: "IDatabaseOptions", HelpText: "first",
			Targets: []gosmo.PolicyTargetSpec{{TypeSkeleton: "Server/Database", IsEnabled: true}}, EvaluationMode: gosmo.PolicyOnChangeLogOnly}); err != nil {
			return err
		}
		data, err := policyFileOf(ctx, sc, policy)
		if err != nil {
			return err
		}
		path := filepath.Join(t.TempDir(), "p.xml")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return err
		}
		run := func(wantRows [][2]string) *gosmo.Policy {
			t.Helper()
			read, err := readPolicyImport(ctx, sc, path)
			if err != nil {
				t.Fatal(err)
			}
			for i, row := range read.rows() {
				if i >= len(wantRows) || row[0] != wantRows[i][0] || row[2] != wantRows[i][1] {
					t.Errorf("row %d = %q, want %q", i, row, wantRows)
				}
			}
			d := &ImportPolicyDialog{}
			buildNew(t, &d.newObjectDialog, 1, func() { d.sc = sc; d.buildPages() })
			editText(t, d.forms[0], "Policy file", path)
			d.read = read
			if err := d.preflight(); err != nil {
				t.Fatal(err)
			}
			if err := d.applyFns[0](ctx); err != nil {
				t.Fatal(err)
			}
			p, err := pm.PolicyByName(ctx, policy)
			if err != nil {
				t.Fatal(err)
			}
			return p
		}
		if err := errors.Join(pm.PolicyRef(policy).Drop(ctx), pm.ConditionRef(condition).Drop(ctx)); err != nil {
			return err
		}
		if p := run([][2]string{{"Policy", "New"}, {"Condition", "New"}}); p.IsEnabled || p.HelpText != "first" || p.EvaluationMode != gosmo.PolicyOnChangeLogOnly {
			t.Errorf("imported %+v", *p)
		}
		help := "second"
		if err := errors.Join(pm.PolicyRef(policy).Alter(ctx, gosmo.PolicyChanges{HelpText: &help}),
			pm.ConditionRef(condition).Alter(ctx, gosmo.PolicyConditionChanges{Expression: policyCmp(t, "AutoClose", "=", "True")})); err != nil {
			return err
		}
		if p := run([][2]string{{"Policy", "Exists: will be replaced"}, {"Condition", "Differs: will be replaced"}}); p.HelpText != "first" {
			t.Errorf("replaced %+v", *p)
		}
		again, err := policyFileOf(ctx, sc, policy)
		if err != nil {
			return err
		}
		a, errA := gosmo.ParsePolicyFile(data)
		b, errB := gosmo.ParsePolicyFile(again)
		if err := errors.Join(errA, errB); err != nil {
			return err
		}
		b.ObjectSet = a.ObjectSet // a replaced policy's object set has a new name
		if again, err = gosmo.FormatPolicyFile(b); err != nil || string(again) != string(data) {
			t.Errorf("exported again (%v):\n%s\nwant\n%s", err, again, data)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
