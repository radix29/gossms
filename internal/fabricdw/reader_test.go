package fabricdw

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"math"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
)

func TestFabricPoolReadsExactEventStates(t *testing.T) {
	from := time.Date(2026, 12, 1, 11, 30, 0, 0, time.UTC)
	change := from.Add(2*time.Minute + 17*time.Second)
	unknown := from.Add(4*time.Minute + 11*time.Second)
	idle := from.Add(7*time.Minute + 2*time.Second)
	to := from.Add(15 * time.Minute)
	sc, _ := fabricTestConn(t, gosmotest.Rows(
		[]any{"SELECT", from.Add(-time.Hour), change, int64(4), int64(8), false},
		[]any{"SELECT", change, unknown, int64(6), int64(8), false},
		[]any{"SELECT", unknown, idle, nil, int64(8), false},
		[]any{"SELECT", idle, to, int64(0), int64(8), false},
	), gosmotest.Rows())
	s, err := Read(t.Context(), sc, "dw", 5*time.Minute, 3)
	if err != nil || s.PoolError != nil {
		t.Fatalf("raw pool events must allow a prior state and non-bucket timestamps: %+v, %v", s, err)
	}
	p := s.Pools[0]
	if len(p.Usage) != 4 || p.Usage[0] != 50 || p.Usage[1] != 75 ||
		p.Used[0] != 4 || p.Used[1] != 6 || !p.Times[1].Equal(change) ||
		!p.Times[0].Equal(from.Add(-time.Hour)) ||
		!math.IsNaN(p.Used[2]) || !math.IsNaN(p.Usage[2]) || p.Used[3] != 0 || p.Usage[3] != 0 {
		t.Fatalf("event values must not be summed or averaged into buckets: %+v", p)
	}
}

func TestFabricSnapshotCohortsAndPoolRollups(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	w, _ := NewFabricWindow(now, 15*time.Minute, 2)
	number := func(n float64) sql.NullFloat64 { return sql.NullFloat64{Float64: n, Valid: true} }
	name := func(n string) sql.NullString { return sql.NullString{String: n, Valid: true} }
	pools := []fabricPoolRow{
		{name: name("SELECT"), at: w.From, until: w.To, used: number(8), available: number(12), cache: sql.NullBool{Bool: true, Valid: true}},
		{name: name("NONSELECT"), at: w.From, until: w.To, used: number(12), available: number(8)},
		{name: name("custom"), at: w.From, until: w.To},
	}
	requests := []fabricRequestRow{
		{pool: name("SELECT"), at: w.From, count: 2, cpuCount: 2, cpu: number(1800000), remoteCount: 1, remote: number(900), disk: number(1), memory: number(9), cacheMemory: number(9), cacheTotal: number(10)},
		{pool: name("custom"), at: w.From, count: 1, cpu: number(0), remote: number(0), disk: number(90), memory: number(0), cacheMemory: number(0), cacheTotal: number(90)},
		{at: w.From, count: 1, cpu: number(3000)},
		{pool: name(""), at: w.From, count: 1, cpu: number(2000)},
		{pool: name("SELECT"), at: w.From.Add(w.Interval), count: 1, cpu: number(0), remote: number(0), disk: number(0), memory: number(0), cacheMemory: number(0), cacheTotal: number(0)},
	}
	s := fabricSnapshot(w, now, "dw", pools, requests, nil, nil)
	if len(s.Pools) != 3 || s.Pools[1].Name != "NONSELECT" {
		t.Fatalf("default NONSELECT pool duplicated or missing: %+v", s.Pools)
	}
	if !(math.Abs(s.Pools[0].Usage[0]-100*8.0/12) <= 1e-8) || s.Pools[1].Usage[0] != 150 {
		t.Fatalf("ratios/cohorts %+v", s.Pools)
	}
	if !s.Pools[0].CacheVnodes[0] || !math.IsNaN(s.Pools[2].Usage[0]) || len(s.Pools[0].Usage) != 1 {
		t.Fatal("lost cache flag or manufactured pool zeros")
	}
	cpu := map[string]float64{}
	for _, series := range s.CPU {
		cpu[series.Name] = series.Values[0]
		if len(series.Values) != len(s.Times) {
			t.Fatal("short CPU")
		}
	}
	if cpu["SELECT"] != 2 || cpu["custom"] != 0 || !(math.Abs(cpu["No pool"]-5.0/900) <= 1e-12) {
		t.Fatalf("CPU pooling %+v", cpu)
	}
	if s.Remote[0] != 900 || s.Disk[0] != 91 || s.Memory[0] != 9 || s.Cache[0] != 9 {
		t.Fatalf("rollups remote=%v disk=%v memory=%v cache=%v", s.Remote, s.Disk, s.Memory, s.Cache)
	}
	if s.Remote[1] != 0 || !math.IsNaN(s.Cache[1]) {
		t.Fatal("zero MB lost or zero-denominator cache invented")
	}
	for _, values := range [][]float64{s.Remote, s.Disk, s.Memory, s.Cache} {
		if len(values) != len(s.Times) {
			t.Fatal("short series")
		}
	}
	if len(s.Details[0]) < 15 {
		t.Fatal("missing source/raw/coverage diagnostics")
	}
}

func TestFabricPoolUsageUsesEachObservedPoolLimit(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	w, _ := NewFabricWindow(now, 15*time.Minute, 1)
	for _, tc := range []struct {
		name            string
		used, available float64
		want            float64
	}{
		{"large pool", 2, 512, .390625},
		{"small pool", 2, 8, 25},
		{"changed pool size", 5, 104, 100 * 5.0 / 104},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := fabricSnapshot(w, now, "dw", []fabricPoolRow{{
				name: sql.NullString{String: "SELECT", Valid: true}, at: w.From, until: w.To,
				used:      sql.NullFloat64{Float64: tc.used, Valid: true},
				available: sql.NullFloat64{Float64: tc.available, Valid: true},
			}}, nil, nil, nil)
			if !(math.Abs(s.Pools[0].Usage[0]-tc.want) <= 1e-10) {
				t.Fatalf("usage = %v, want %v", s.Pools[0].Usage[0], tc.want)
			}
		})
	}
}

func TestFabricVnodesUsedIsIndependentOfAvailableCapacity(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	w, _ := NewFabricWindow(now, 5*time.Minute, 3)
	s := fabricSnapshot(w, now, "dw", []fabricPoolRow{
		{name: sql.NullString{String: "SELECT", Valid: true}, at: w.From, until: w.From.Add(w.Interval),
			used: sql.NullFloat64{Float64: 150, Valid: true}},
		{name: sql.NullString{String: "SELECT", Valid: true}, at: w.From.Add(w.Interval), until: w.To,
			used: sql.NullFloat64{Float64: 0, Valid: true}},
	}, nil, nil, nil)
	pool := s.Pools[0]
	if len(pool.Used) != 2 || pool.Used[0] != 150 || pool.Used[1] != 0 {
		t.Fatalf("absolute vnode history lost its event count or measured zero: %v", pool.Used)
	}
	for _, value := range pool.Usage {
		if !math.IsNaN(value) {
			t.Fatal("unknown available capacity invented utilization percentages")
		}
	}
}

func TestFabricCPURateIsIndependentOfBucketWidth(t *testing.T) {
	for _, interval := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 2 * time.Hour, 6 * time.Hour, 24 * time.Hour} {
		t.Run(interval.String(), func(t *testing.T) {
			from := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
			w := FabricWindow{From: from, To: from.Add(3 * interval), Interval: interval}
			cpu := func(cores float64) sql.NullFloat64 {
				return sql.NullFloat64{Float64: cores * interval.Seconds() * 1000, Valid: true}
			}
			s := fabricSnapshot(w, w.To, "dw", nil, []fabricRequestRow{
				{pool: sql.NullString{String: "A", Valid: true}, at: from, cpu: cpu(2)},
				{pool: sql.NullString{String: "B", Valid: true}, at: from, cpu: cpu(.5)},
				{pool: sql.NullString{String: "A", Valid: true}, at: from.Add(interval), cpu: cpu(0)},
				{pool: sql.NullString{String: "B", Valid: true}, at: from.Add(interval)},
			}, nil, nil)
			if len(s.CPU) != 2 || s.CPU[0].Name != "A" || s.CPU[1].Name != "B" ||
				s.CPU[0].Values[0] != 2 || s.CPU[1].Values[0] != .5 {
				t.Fatalf("bucket %v changed average allocated CPU: %+v", interval, s.CPU)
			}
			if s.CPU[0].Values[1] != 0 || !math.IsNaN(s.CPU[1].Values[1]) ||
				!math.IsNaN(s.CPU[0].Values[2]) || !math.IsNaN(s.CPU[1].Values[2]) {
				t.Fatal("CPU normalization lost the distinction between zero and missing")
			}
		})
	}
}

func TestFabricSnapshotDetailsUseRoundedDecimalNumbers(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	w, err := NewFabricWindow(now, 15*time.Minute, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		value float64
		want  string
	}{
		{1800000, "1800000"},
		{1234567.89, "1234568"},
		{12.34, "12"},
		{12.36, "12"},
		{12.99, "13"},
		{0.14, "0.1"},
		{0.16, "0.2"},
		{0.000001, "0"},
		{0, "0"},
	} {
		s := fabricSnapshot(w, now, "dw", nil, []fabricRequestRow{{
			at: w.From, remote: sql.NullFloat64{Float64: tc.value, Valid: true},
		}}, nil, nil)
		found := false
		for _, d := range s.Details[0] {
			if d.Label == "Attributed MB remote / disk / memory" {
				found = true
				if want := tc.want + " / 0 / 0"; d.Value != want {
					t.Errorf("remote %v: got %q, want %q", tc.value, d.Value, want)
				}
			}
		}
		if !found || s.Remote[0] != tc.value {
			t.Fatal("formatting removed the detail or changed its numeric observation")
		}
	}
}

func fabricTestConn(t *testing.T, pool, request gosmotest.Responder, metadata ...gosmotest.Responder) (*gosmo.Server, *gosmotest.Fake) {
	t.Helper()
	f := gosmotest.New(t)
	f.On("SELECT DB_NAME()", gosmotest.Rows([]any{"dw"}))
	f.On("SELECT SYSUTCDATETIME(), DB_NAME()", gosmotest.Rows([]any{time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), "dw"}))
	capacity, poolMetadata := gosmotest.Rows(), gosmotest.Rows()
	if len(metadata) > 0 {
		capacity = metadata[0]
	}
	if len(metadata) > 1 {
		poolMetadata = metadata[1]
	}
	f.On("WITH latest_pool_metadata AS", poolMetadata)
	f.On("SELECT TOP (1) current_workspace_capacity", capacity)
	f.On("FROM queryinsights.sql_pool_insights", pool)
	f.On("FROM queryinsights.exec_requests_history", request)
	return f.Server(), f
}

func TestFabricLatestPoolMetadataCannotDiscardHistory(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows gosmotest.Responder
		want int
	}{
		{"reported", gosmotest.Rows(
			[]any{"SELECT", false, float64(80)},
			[]any{"custom", true, float64(25)},
			[]any{"unknown", nil, nil},
			[]any{"No pool", false, float64(0)}), 4},
		{"empty", gosmotest.Rows(), 0},
		{"denied", gosmotest.Fail(errors.New("metadata denied")), 0},
		{"malformed", gosmotest.Rows([]any{"SELECT", true}), 0},
		{"negative maximum", gosmotest.Rows([]any{"SELECT", false, float64(-1)}), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool := gosmotest.Rows([]any{"SELECT", time.Date(2026, 12, 1, 11, 40, 0, 0, time.UTC),
				time.Date(2026, 12, 1, 11, 45, 0, 0, time.UTC), float64(2), float64(4), false})
			sc, fake := fabricTestConn(t, pool, gosmotest.Rows(), gosmotest.Rows([]any{"F64"}), tc.rows)
			s, err := Read(t.Context(), sc, "dw", 5*time.Minute, 12)
			if err != nil || s == nil || s.PoolError != nil || s.RequestError != nil {
				t.Fatalf("latest metadata discarded readable history: %+v, %v", s, err)
			}
			if len(s.PoolMetadata) != tc.want || s.Pools[0].Usage[0] != 50 ||
				s.Pools[0].Used[0] != 2 || s.WorkspaceCapacity != "F64" {
				t.Fatalf("incorrect metadata or altered history: %+v", s)
			}
			if tc.name == "reported" {
				first, second := s.PoolMetadata["SELECT"], s.PoolMetadata["custom"]
				if first.OptimizedForReads == nil ||
					*first.OptimizedForReads || first.MaxResourcePercentage == nil || *first.MaxResourcePercentage != 80 ||
					second.OptimizedForReads == nil ||
					!*second.OptimizedForReads || second.MaxResourcePercentage == nil || *second.MaxResourcePercentage != 25 {
					t.Fatal("latest metadata crossed pools or lost measured false values")
				}
				missing := s.PoolMetadata["unknown"]
				if missing.OptimizedForReads != nil || missing.MaxResourcePercentage != nil {
					t.Fatal("NULL metadata became measured false or zero")
				}
				unassigned := s.PoolMetadata["No pool"]
				if unassigned.MaxResourcePercentage == nil || *unassigned.MaxResourcePercentage != 0 {
					t.Fatal("canonical No pool metadata lost its measured zero maximum")
				}
			}
			if tc.name == "negative maximum" && s.PoolMetadata["SELECT"].MaxResourcePercentage != nil {
				t.Fatal("negative maximum usage became a valid percentage")
			}
			reads := 0
			for _, q := range fake.Queries() {
				if q.Text == fabricPoolMetadataSQL {
					reads++
					if len(q.Args) != 0 || !strings.Contains(q.Text, "PARTITION BY COALESCE(NULLIF(sql_pool_name, ''), 'No pool')") ||
						!strings.Contains(q.Text, "ORDER BY [timestamp] DESC") {
						t.Fatal("latest metadata must be per pool and independent of history bounds")
					}
					if _, ok := q.Ctx.Deadline(); !ok {
						t.Fatal("latest metadata read is unbounded")
					}
				}
			}
			if reads != 1 || sc.DB().Stats().InUse != 0 {
				t.Fatal("latest metadata was not read exactly once or leaked the connection")
			}
		})
	}
}

func TestFabricCapacityIsLatestMetadataAndCannotDiscardHistory(t *testing.T) {
	denied := errors.New("capacity read denied")
	for _, tc := range []struct {
		name string
		rows gosmotest.Responder
		want string
	}{
		{"reported", gosmotest.Rows([]any{"F64"}), "F64"},
		{"trimmed", gosmotest.Rows([]any{" F128 "}), "F128"},
		{"null", gosmotest.Rows([]any{nil}), ""},
		{"empty", gosmotest.Rows(), ""},
		{"failed", gosmotest.Fail(denied), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool := gosmotest.Rows([]any{"SELECT", time.Date(2026, 12, 1, 11, 40, 0, 0, time.UTC),
				time.Date(2026, 12, 1, 11, 45, 0, 0, time.UTC), float64(2), float64(4), false})
			sc, f := fabricTestConn(t, pool, gosmotest.Rows(), tc.rows)
			s, err := Read(context.Background(), sc, "dw", 5*time.Minute, 12)
			if err != nil || s == nil {
				t.Fatalf("capacity metadata discarded source history: %v", err)
			}
			if s.WorkspaceCapacity != tc.want ||
				s.PoolError != nil || s.RequestError != nil || len(s.Times) != 12 || s.Pools[0].Usage[0] != 50 {
				t.Fatalf("want capacity %q, got %q; pool=%v request=%v buckets=%d",
					tc.want, s.WorkspaceCapacity, s.PoolError, s.RequestError, len(s.Times))
			}
			reads := 0
			for _, q := range f.Queries() {
				if strings.Contains(q.Text, "SELECT TOP (1) current_workspace_capacity") {
					reads++
					if len(q.Args) != 0 || !strings.Contains(q.Text, "ORDER BY [timestamp] DESC") {
						t.Fatal("latest capacity must not be restricted to the selected history window")
					}
					if _, ok := q.Ctx.Deadline(); !ok {
						t.Fatal("capacity read has no timeout")
					}
				}
			}
			if reads != 1 || sc.DB().Stats().InUse != 0 {
				t.Fatal("latest capacity must be read once without leaking the pinned connection")
			}
		})
	}
}

func TestFabricActivityRecoversRequestsAfterThePoolSessionDies(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 45, 0, 0, time.UTC)
	sc, f := fabricTestConn(t, func(gosmotest.Query) gosmotest.Result {
		return gosmotest.Result{Err: driver.ErrBadConn, DropConn: true}
	}, gosmotest.Rows([]any{"dw", "SELECT", at,
		int64(1), int64(1), int64(1), int64(1), int64(1), int64(1),
		float64(600000), float64(12), float64(3), float64(5), float64(5), float64(20)}))
	sc.DB().SetMaxOpenConns(1)
	s, err := Read(context.Background(), sc, "dw", 5*time.Minute, 12)
	if err != nil || s == nil || !errors.Is(s.PoolError, driver.ErrBadConn) || s.RequestError != nil {
		t.Fatalf("the bad pool session suppressed a healthy request source: %+v, %v", s, err)
	}
	if s.RequestRows != 1 || !s.Times[0].Equal(at) || s.CPU[0].Values[0] != 2 ||
		s.Remote[0] != 12 || s.Disk[0] != 3 || s.Memory[0] != 5 || s.Cache[0] != 25 {
		t.Fatal("the replacement's aligned request data was discarded or decoded incorrectly")
	}
	clocks, requests := 0, 0
	for _, q := range f.Queries() {
		if strings.Contains(q.Text, "SYSUTCDATETIME()") {
			clocks++
		}
		if strings.Contains(q.Text, "FROM queryinsights.exec_requests_history") {
			requests++
			if q.Arg(0) != s.Window.From.Format("2006-01-02T15:04:05.000000") ||
				q.Arg(1) != s.Window.To.Format("2006-01-02T15:04:05.000000") {
				t.Fatal("the replacement session changed the shared source window")
			}
		}
	}
	if clocks != 1 || requests != 1 || sc.DB().Stats().InUse != 0 {
		t.Fatal("the source retry changed clocks, skipped requests, or leaked a pin")
	}
}

func TestFabricActivityNeverQueriesRequestsOnARetargetedReplacement(t *testing.T) {
	f := gosmotest.New(t)
	failed := false
	f.On("SELECT DB_NAME()", func(q gosmotest.Query) gosmotest.Result {
		name := "dw"
		if failed {
			name = "master"
		}
		return gosmotest.Rows([]any{name})(q)
	})
	f.On("SELECT SYSUTCDATETIME(), DB_NAME()", gosmotest.Rows([]any{time.Now().UTC(), "dw"}))
	f.On("FROM queryinsights.sql_pool_insights", func(gosmotest.Query) gosmotest.Result {
		failed = true
		return gosmotest.Result{Err: driver.ErrBadConn, DropConn: true}
	})
	f.On("FROM queryinsights.exec_requests_history", gosmotest.Rows())
	sc := f.Server()
	s, err := Read(context.Background(), sc, "dw", 5*time.Minute, 12)
	if s != nil || err == nil || !strings.Contains(err.Error(), `expected "dw", connected to "master"`) {
		t.Fatalf("the replacement was not checked against the original warehouse: %+v, %v", s, err)
	}
	for _, q := range f.Queries() {
		if strings.Contains(q.Text, "FROM queryinsights.exec_requests_history") {
			t.Fatal("request history was queried on the wrong replacement")
		}
	}
	if sc.DB().Stats().InUse != 0 {
		t.Fatal("a rejected replacement leaked its pin")
	}
}

func TestFabricActivityIndependentSourcesAndBoundParameters(t *testing.T) {
	poolDenied, requestDenied := errors.New("pool source denied"), errors.New("request source denied")
	for _, tc := range []struct {
		name                string
		poolErr, requestErr bool
	}{
		{"empty", false, false}, {"pool denied", true, false}, {"request denied", false, true}, {"both denied", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool, request := gosmotest.Rows(), gosmotest.Rows()
			if tc.poolErr {
				pool = gosmotest.Fail(poolDenied)
			}
			if tc.requestErr {
				request = gosmotest.Fail(requestDenied)
			}
			sc, f := fabricTestConn(t, pool, request)
			s, err := Read(context.Background(), sc, "dw", time.Minute, 15)
			capacityReads := 0
			for _, q := range f.Queries() {
				if q.Text == fabricCapacitySQL {
					capacityReads++
				}
			}
			wantCapacityReads := 1
			if tc.poolErr {
				wantCapacityReads = 0
			}
			if capacityReads != wantCapacityReads {
				t.Fatalf("capacity reads = %d, want %d", capacityReads, wantCapacityReads)
			}
			if tc.poolErr && tc.requestErr {
				causes, ok := errors.AsType[*FabricSourceErrors](err)
				if !ok || !errors.Is(causes.Pool, poolDenied) || !errors.Is(causes.Request, requestDenied) ||
					!errors.Is(err, poolDenied) || !errors.Is(err, requestDenied) || s != nil {
					t.Fatalf("both failed: %v %v", s, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if (s.PoolError != nil) != tc.poolErr || (s.RequestError != nil) != tc.requestErr {
				t.Fatal("lost independent status")
			}
			if len(s.Times) != 15 || !math.IsNaN(s.Remote[0]) || len(s.Pools[0].Usage) != 0 || !math.IsNaN(s.CPU[0].Values[0]) {
				t.Fatal("empty/failed data became zero")
			}
			reads := 0
			for _, q := range f.Queries() {
				if strings.Contains(q.Text, "queryinsights.") && len(q.Args) > 0 {
					reads++
					if strings.Contains(q.Text, "USE ") || !strings.Contains(q.Text, "CAST(@from_bound AS datetime2(6))") {
						t.Fatal("unsafe context/type")
					}
					if q.Arg(0) != "2026-12-01T11:30:00.000000" || q.Arg(1) != "2026-12-01T11:45:00.000000" || q.Arg(2) != int64(1) {
						t.Fatalf("bounds %v", q.Args)
					}
					if strings.Contains(q.Text, "queryinsights.exec_requests_history") &&
						(!strings.Contains(q.Text, "AND database_name = @database_bound") || q.Arg(3) != "dw") {
						t.Fatalf("request history is not restricted to its warehouse: %v", q.Args)
					}
					if _, ok := q.Ctx.Deadline(); !ok {
						t.Fatal("unbounded read")
					}
				}
				if strings.Contains(q.Text, "HAS_PERMS") || strings.Contains(q.Text, "USE ") {
					t.Fatal("native rights or database switch")
				}
			}
			if reads != 2 {
				t.Fatalf("aggregate reads %d", reads)
			}
			if sc.DB().Stats().InUse != 0 {
				t.Fatal("pin leaked")
			}
		})
	}
}

func TestFabricActivityRejectsMixedOrMissingRequestIdentity(t *testing.T) {
	for _, identity := range []any{"other", nil, ""} {
		request := gosmotest.Rows([]any{identity, "SELECT", time.Date(2026, 12, 1, 11, 59, 0, 0, time.UTC), int64(1), int64(1), int64(1), int64(1), int64(1), int64(1), float64(1000), float64(1), float64(1), float64(1), float64(1), float64(3)})
		sc, _ := fabricTestConn(t, gosmotest.Rows(), request)
		s, err := Read(context.Background(), sc, "dw", time.Minute, 1)
		if err != nil || s.RequestError == nil || !strings.Contains(s.RequestError.Error(), "scope") || !math.IsNaN(s.Remote[0]) {
			t.Fatalf("scope %v: %v, %v", identity, s, err)
		}
	}
	sc, f := fabricTestConn(t, gosmotest.Rows(), gosmotest.Rows())
	if _, err := Read(context.Background(), sc, "not-dw", time.Minute, 1); err == nil {
		t.Fatal("wrong connection context accepted")
	}
	for _, q := range f.Queries() {
		if strings.Contains(q.Text, "queryinsights.") {
			t.Fatal("read history before checking context")
		}
	}
	if _, err := Read(context.Background(), sc, "", time.Minute, 1); err == nil {
		t.Fatal("missing target accepted")
	}
}

func TestFabricActivityReadsTypedEventsAndRejectsBadPeriods(t *testing.T) {
	bucket := time.Date(2026, 12, 1, 11, 44, 0, 0, time.UTC)
	for _, badPeriod := range []bool{false, true} {
		at, until := bucket.Add(time.Second), bucket.Add(time.Minute)
		if badPeriod {
			until = at
		}
		sc, _ := fabricTestConn(t,
			gosmotest.Rows([]any{"SELECT", at, until, int64(8), int64(12), int64(1)}),
			gosmotest.Rows([]any{"dw", nil, bucket, int64(1), int64(0), int64(0), int64(0), int64(1), int64(0), float64(600000), nil, nil, nil, nil, nil}))
		s, err := Read(context.Background(), sc, "dw", time.Minute, 1)
		if err != nil {
			t.Fatal(err)
		}
		if s.CPU[0].Name != "No pool" || s.CPU[0].Values[0] != 10 || !math.IsNaN(s.Remote[0]) || !math.IsNaN(s.Cache[0]) {
			t.Fatalf("typed nullable request: %+v", s)
		}
		if badPeriod {
			if s.PoolError == nil || len(s.Pools[0].Usage) != 0 {
				t.Fatal("invalid event period accepted")
			}
		} else if s.PoolError != nil || !(math.Abs(s.Pools[0].Usage[0]-200.0/3) <= 1e-8) ||
			!s.Pools[0].CacheVnodes[0] || s.Pools[0].Used[0] != 8 || !s.Pools[0].Times[0].Equal(at) {
			t.Fatalf("typed pool row: %+v", s.Pools[0])
		}
		if sc.DB().Stats().InUse != 0 {
			t.Fatal("pin leaked")
		}
	}
}

func TestFabricActivityNeverAdoptsThePoolsFallbackWarehouse(t *testing.T) {
	f := gosmotest.New(t)
	f.On("SELECT DB_NAME()", gosmotest.Rows([]any{"master"}))
	f.On("SELECT SYSUTCDATETIME(), DB_NAME()", gosmotest.Rows([]any{time.Now().UTC(), "master"}))
	f.On("FROM queryinsights.sql_pool_insights", gosmotest.Rows())
	f.On("FROM queryinsights.exec_requests_history", gosmotest.Rows())
	sc := f.Server()
	for range 2 {
		if _, err := Read(t.Context(), sc, "Finance", 5*time.Minute, 12); err == nil ||
			!strings.Contains(err.Error(), `expected "Finance"`) {
			t.Fatalf("the explicit warehouse was replaced by the connection target: %v", err)
		}
	}
	for _, q := range f.Queries() {
		if strings.Contains(q.Text, "queryinsights.") {
			t.Fatal("a scope mismatch reached Query Insights")
		}
	}
}

func TestFabricActivityUsesSlidingOriginAndRejectsCalendarBuckets(t *testing.T) {
	now := time.Date(2026, 12, 3, 14, 56, 23, 0, time.UTC)
	from := time.Date(2026, 12, 3, 14, 11, 0, 0, time.UTC)
	for _, tc := range []struct {
		name                    string
		poolShift, requestShift time.Duration
		poolError, requestError bool
	}{
		{"sliding origins", 0, 0, false, false},
		{"non-bucket pool event", 4 * time.Minute, 0, false, false},
		{"calendar request", 0, 4 * time.Minute, false, true},
		{"end excluded", 30 * time.Minute, 0, true, false},
		{"before window", 0, -30 * time.Minute, false, true},
		{"sub-minute pool event", time.Second, 0, false, false},
		{"state before window", -time.Hour, 0, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := gosmotest.New(t)
			f.On("SELECT DB_NAME()", gosmotest.Rows([]any{"dw"}))
			f.On("SELECT SYSUTCDATETIME(), DB_NAME()", gosmotest.Rows([]any{now, "dw"}))
			f.On("FROM queryinsights.sql_pool_insights", gosmotest.Rows(
				[]any{"SELECT", from.Add(tc.poolShift), from.Add(30 * time.Minute), int64(8), int64(12), int64(1)}))
			f.On("FROM queryinsights.exec_requests_history", gosmotest.Rows(
				[]any{"dw", "SELECT", from.Add(15*time.Minute + tc.requestShift),
					int64(1), int64(1), int64(0), int64(0), int64(1), int64(0),
					float64(900000), float64(30), nil, nil, nil, nil}))
			sc := f.Server()
			s, err := Read(t.Context(), sc, "dw", 15*time.Minute, 2)
			if err != nil {
				t.Fatal(err)
			}
			if !s.Window.From.Equal(from) || !s.Window.To.Equal(from.Add(30*time.Minute)) ||
				len(s.Times) != 2 || !s.Times[1].Equal(from.Add(15*time.Minute)) {
				t.Fatalf("wrong sliding window: %+v", s.Window)
			}
			if (s.PoolError != nil) != tc.poolError || (s.RequestError != nil) != tc.requestError {
				t.Fatalf("sliding bucket validation: pool=%v request=%v", s.PoolError, s.RequestError)
			}
			if !tc.poolError && !(math.Abs(s.Pools[0].Usage[0]-200.0/3) <= 1e-8) {
				t.Fatal("valid sliding pool observation was lost")
			}
			if !tc.requestError && (s.CPU[0].Values[1] != 1 || s.Remote[1] != 30) {
				t.Fatal("valid sliding CPU/IO observation was lost")
			}
			for _, q := range f.Queries() {
				if strings.Contains(q.Text, "queryinsights.") && len(q.Args) > 0 &&
					(q.Arg(0) != "2026-12-03T14:11:00.000000" || q.Arg(1) != "2026-12-03T14:41:00.000000" || q.Arg(2) != int64(15)) {
					t.Fatalf("source bounds do not share the sliding origin: %v", q.Args)
				}
			}
		})
	}
}

func TestFabricActivityCancelsReadAndReleasesPin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, _ := fabricTestConn(t, gosmotest.Hold(make(chan struct{}), gosmotest.Rows()), gosmotest.Rows())
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); _, _ = Read(ctx, sc, "dw", time.Minute, 1) }()
		synctest.Wait()
		cancel()
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("read not cancelled")
		}
		if sc.DB().Stats().InUse != 0 {
			t.Fatal("cancel leaked pin")
		}
	})
}

func TestFabricActivitySourceTimeoutIsPartial(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, _ := fabricTestConn(t, gosmotest.Hold(make(chan struct{}), gosmotest.Rows()), gosmotest.Rows())
		start := time.Now()
		s, err := Read(context.Background(), sc, "dw", time.Minute, 1)
		if err != nil || !errors.Is(s.PoolError, context.DeadlineExceeded) || s.RequestError != nil {
			t.Fatalf("source timeout: %+v %v", s, err)
		}
		if time.Since(start) != fabricReadTimeout {
			t.Fatalf("read deadline %v", time.Since(start))
		}
		if sc.DB().Stats().InUse != 0 {
			t.Fatal("timeout leaked pin")
		}
	})
}
