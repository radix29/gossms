//go:build livedb

// Live check of Policy History and Policy Management Properties: an evaluation
// logged with the server's own procedures reads back as rows, and the settings
// page writes what it shows. The logged rows are deleted again, and the settings
// change runs in a transaction that is rolled back.
//
//	go test -tags livedb ./internal/tui/ -run TestLivePolicyHistory -v \
//	  -livedb 'sqlserver://sa:PASS@host?TrustServerCertificate=true'
package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestLivePolicyHistory(t *testing.T) {
	sc, ctx := livePropConn(t)
	pm := sc.Server.Policies()
	before, err := pm.Configuration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	policies, err := pm.Policies(ctx)
	if err != nil || len(policies) == 0 {
		t.Fatalf("%d policies, %v", len(policies), err)
	}
	p := policies[0]

	// A failed evaluation of one target, then one never finished.
	var first, second int64
	err = sc.Server.DB().QueryRowContext(ctx, `SET NOCOUNT ON; DECLARE @h bigint, @r bigint;
EXEC msdb.dbo.sp_syspolicy_log_policy_execution_start @policy_id = @p1, @is_full_run = 1, @history_id = @h OUTPUT;
EXEC msdb.dbo.sp_syspolicy_log_policy_execution_detail @history_id = @h, @target_query_expression = N'SQLSERVER:\SQL\h\DEFAULT\Databases\x',
     @target_query_expression_with_id = N'SQLSERVER:\x', @result = 0, @result_detail = @p2;
EXEC msdb.dbo.sp_syspolicy_log_policy_execution_end @history_id = @h, @result = 0;
EXEC msdb.dbo.sp_syspolicy_log_policy_execution_start @policy_id = @p1, @is_full_run = 1, @history_id = @r OUTPUT;
SELECT @h, @r;`, p.ID, evaluatedXML).Scan(&first, &second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := sc.Server.DB().ExecContext(context.Background(),
			`DELETE msdb.dbo.syspolicy_policy_execution_history_details_internal WHERE history_id IN (@p1, @p2);
DELETE msdb.dbo.syspolicy_policy_execution_history_internal WHERE history_id IN (@p1, @p2)`, first, second); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	for _, failedOnly := range []bool{false, true} {
		h, err := readPolicyHistory(ctx, sc, p.Name, failedOnly)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range h.rows {
			got = append(got, strings.Join(r.cells[1:], "|"))
		}
		all := strings.Join(got, "\n")
		for _, want := range []string{
			"Failed|" + p.Name + `|Databases\x||@AutoClose = True: is False`,
			"Not finished|" + p.Name + "|||",
		} {
			if !strings.Contains(all, want) {
				t.Errorf("failed only %v: no %q in\n%s", failedOnly, want, all)
			}
		}
	}

	rollback := errors.New("rolled back on purpose")
	err = sc.Server.InTransaction(ctx, func(ctx context.Context) error {
		f, apply, err := policyManagementPropPages(sc)[0].load(ctx)
		if err != nil {
			return err
		}
		if f.Dirty() {
			t.Error("the settings page loads dirty")
		}
		editText(t, f, "Keep history for", "12")
		if err := apply(ctx); err != nil {
			return err
		}
		if after, err := pm.Configuration(ctx); err != nil || after.HistoryRetentionDays != 12 ||
			after.Enabled != before.Enabled || after.LogOnSuccess != before.LogOnSuccess {
			t.Errorf("settings after = %+v, %v", after, err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if after, err := pm.Configuration(ctx); err != nil || *after != *before {
		t.Errorf("settings left as %+v, were %+v, %v", after, before, err)
	}
}
