//go:build livedb

package db

import (
	"context"
	"strconv"
	"testing"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/query"
)

func TestLiveConnectTimeoutDoesNotLimitQueriesOrLatePlanCancellation(t *testing.T) {
	opts := liveConnectOpts(t)
	co, err := toGosmoOptions(opts, RoleQuery)
	if err != nil {
		t.Fatal(err)
	}
	co.ConnectTimeout = time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	srv, err := gosmo.Connect(ctx, co)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	s, _, err := query.Open(ctx, srv.DB(), opts.Database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	spid := s.SPID()

	result := s.Execute(ctx, "WAITFOR DELAY '00:00:02'; SELECT 49127 AS ConnectTimeoutMustNotLimitQueries")
	if result.HasErrors() || result.SessionLost || len(result.Sets) != 1 || result.Sets[0].Rows[0][0] != "49127" {
		t.Fatalf("query beyond ConnectTimeout: errors=%v, lost=%v, sets=%v", result.Messages, result.SessionLost, result.Sets)
	}

	// A bounded, read-only WAITFOR ends by itself even if the old transport
	// bug prevents attention from reaching the server.
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	start := time.Now()
	done := make(chan *query.Result, 1)
	go func() {
		done <- s.ExecuteWithPlan(runCtx, "/* GOSMO-LATE-STOP-REGRESSION */ WAITFOR DELAY '00:00:08'; SELECT 1")
	}()
	activeRequests := func() int {
		t.Helper()
		var active int
		if err := srv.DB().QueryRowContext(ctx, `
			SELECT COUNT(*) FROM sys.dm_exec_requests r
			CROSS APPLY sys.dm_exec_sql_text(r.sql_handle) t
			WHERE r.session_id = @p1 AND r.session_id <> @@SPID
			  AND r.database_id = DB_ID()
			  AND t.text LIKE N'/* GOSMO-LATE-STOP-REGRESSION */%'`, spid).Scan(&active); err != nil {
			t.Fatal(err)
		}
		return active
	}
	for activeRequests() != 1 {
		if time.Since(start) > 2*time.Second {
			t.Fatal("marked request never became active before the late-Stop interval")
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(3 * time.Second)
	if active := activeRequests(); active != 1 {
		t.Fatalf("request was not running beyond the 1s connect timeout: %d", active)
	}
	stop()
	select {
	case result = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not return before the workload's natural completion")
	}
	cancelled := false
	for _, message := range result.Messages {
		if message.Text == "Query was cancelled by user." {
			cancelled = true
		} else if message.IsError {
			t.Errorf("unexpected cancellation error: %s", message.Text)
		}
	}
	if result.SessionLost || !cancelled {
		t.Fatalf("late actual-plan Stop: errors=%v, lost=%v", result.Messages, result.SessionLost)
	}
	if elapsed := time.Since(start); elapsed > 6*time.Second {
		t.Fatalf("Stop did not interrupt the 8s workload promptly: %v", elapsed)
	}
	if activeRequests() != 0 {
		t.Fatalf("Stop left SPID %d running on the server", spid)
	}

	result = s.Execute(ctx, "SELECT TOP (1) @@SPID FROM sys.objects ORDER BY name")
	if result.HasErrors() || result.SessionLost || len(result.PlanXML) != 0 ||
		len(result.Sets) != 1 || result.Sets[0].Rows[0][0] != strconv.Itoa(spid) {
		t.Fatalf("original session/capture cleanup not preserved: %+v", result)
	}
	result = s.ExecuteWithPlan(ctx, "SELECT TOP (1) name AS PlanCaptureStillWorks FROM sys.objects ORDER BY name")
	if result.HasErrors() || len(result.PlanXML) != 1 || len(result.Sets) != 1 {
		t.Fatalf("actual plan capture after late Stop: %+v", result)
	}
	t.Logf("ConnectTimeout=1s: 2s quiet query and actual-plan Stop at 3s retained SPID %d; zero active requests; capture OFF/ON verified", spid)
}
