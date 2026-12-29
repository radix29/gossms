package activity

import (
	"slices"
	"testing"
)

func TestCategorizeGroupsByWaitFamily(t *testing.T) {
	for wait, want := range map[string]WaitCategory{
		"LCK_M_X":             WaitLock,
		"LCK_M_SCH_M":         WaitLock,
		"PAGEIOLATCH_SH":      WaitDiskIO,
		"IO_COMPLETION":       WaitDiskIO,
		"PAGELATCH_EX":        WaitLatch,
		"LATCH_EX":            WaitLatch,
		"WRITELOG":            WaitLog,
		"LOGBUFFER":           WaitLog,
		"RESOURCE_SEMAPHORE":  WaitMemory,
		"CMEMTHREAD":          WaitMemory,
		"ASYNC_NETWORK_IO":    WaitNetwork,
		"SOS_SCHEDULER_YIELD": WaitCPU,
		"CXPACKET":            WaitCPU,
		"SOMETHING_BRAND_NEW": WaitOther,

		// An AG primary's commit latency is log latency.
		"HADR_SYNC_COMMIT":            WaitLog,
		"HADR_DATABASE_FLOW_CONTROL":  WaitLog,
		"HADR_TRANSPORT_FLOW_CONTROL": WaitLog,

		"LOG_RATE_GOVERNOR":               WaitLog,
		"POOL_LOG_RATE_GOVERNOR":          WaitLog,
		"INSTANCE_LOG_RATE_GOVERNOR":      WaitLog,
		"HADR_THROTTLE_LOG_RATE_LOG_SIZE": WaitLog,
	} {
		if got := WaitCategoryOf(wait); got != want {
			t.Errorf("WaitCategoryOf(%q) = %s, want %s", wait, WaitCategoryNames[got], WaitCategoryNames[want])
		}
	}
}

func waits(rows map[string][3]int64) waitSet {
	set := make(waitSet, len(rows))
	for name, v := range rows {
		set[name] = waitRow{waitMs: v[0], signalMs: v[1], tasks: v[2]}
	}
	return set
}

// Signal time stays against the waiting category (the bar splits
// resource/signal), not moved into CPU where it'd look like real CPU waits.
func TestWaitRatesKeepSignalTimeAgainstItsCategory(t *testing.T) {
	prev := waits(map[string][3]int64{"PAGEIOLATCH_SH": {1000, 100, 5}})
	cur := waits(map[string][3]int64{"PAGEIOLATCH_SH": {3000, 500, 9}})

	byCat, signal, signalPct := sumWaitRates(waitTypeRates(prev, cur, 2))

	// 2000ms of wait over 2s, 400ms of it signal.
	if got := byCat[WaitDiskIO]; got != 1000 {
		t.Errorf("disk I/O waits = %v ms/sec, want the whole wait (2000ms/2s)", got)
	}
	if got := signal[WaitDiskIO]; got != 200 {
		t.Errorf("disk I/O signal waits = %v ms/sec, want 400ms/2s", got)
	}
	if got := byCat[WaitCPU]; got != 0 {
		t.Errorf("CPU waits = %v ms/sec, want 0 — no CPU wait type moved", got)
	}
	if signalPct != 20 {
		t.Errorf("CPU %% of waits = %v, want 400/2000 = 20", signalPct)
	}
}

// The resource half (total minus signal) must never go negative; excess signal
// is clamped.
func TestWaitRatesClampSignalToTotalWait(t *testing.T) {
	prev := waits(map[string][3]int64{"LCK_M_X": {1000, 100, 1}})
	cur := waits(map[string][3]int64{"LCK_M_X": {1100, 900, 2}})

	byCat, signal, _ := sumWaitRates(waitTypeRates(prev, cur, 1))
	if signal[WaitLock] != byCat[WaitLock] {
		t.Errorf("signal = %v against a total wait of %v; want it clamped to the total",
			signal[WaitLock], byCat[WaitLock])
	}
}

// A wait type absent from the previous sample has no delta.
func TestWaitRatesIgnoreUnpairedAndResetWaits(t *testing.T) {
	prev := waits(map[string][3]int64{"LCK_M_X": {9_000_000, 0, 1}})
	cur := waits(map[string][3]int64{
		"LCK_M_X":          {10, 0, 1},          // the server restarted
		"ASYNC_NETWORK_IO": {4_000_000, 0, 100}, // first seen this sample
	})

	byCat, _, _ := sumWaitRates(waitTypeRates(prev, cur, 2))
	if byCat[WaitLock] != 0 {
		t.Errorf("lock waits across a restart = %v, want 0", byCat[WaitLock])
	}
	if byCat[WaitNetwork] != 0 {
		t.Errorf("a newly appeared wait type contributed %v, want 0", byCat[WaitNetwork])
	}
}

func TestWaitRatesWithNoElapsedTime(t *testing.T) {
	cur := waits(map[string][3]int64{"WRITELOG": {100, 0, 1}})
	if byCat, _, pct := sumWaitRates(waitTypeRates(nil, cur, 0)); byCat[WaitLog] != 0 || pct != 0 {
		t.Error("a zero-length interval produced wait rates")
	}
}

// Each type keeps its own time, signal part and wait count; one that did not
// move is left out, one that only began a wait is not.
func TestWaitTypeRatesKeepEachType(t *testing.T) {
	prev := waits(map[string][3]int64{"LCK_M_X": {100, 10, 5}, "WRITELOG": {50, 5, 7}, "LCK_M_S": {0, 0, 0}})
	cur := waits(map[string][3]int64{"LCK_M_X": {500, 30, 9}, "WRITELOG": {50, 5, 7}, "LCK_M_S": {0, 0, 2}})
	want := []WaitTypeRate{{Type: "LCK_M_S", WaitsSec: 1}, {Type: "LCK_M_X", MsSec: 200, SignalMsSec: 10, WaitsSec: 2}}
	if got := waitTypeRates(prev, cur, 2); !slices.Equal(got, want) {
		t.Errorf("rates = %+v, want %+v", got, want)
	}
}

// These waits accumulate on an idle server and one dwarfs the panel.
// PWAIT_EXTENSIBILITY_CLEANUP_TASK on SQL Server 2025 reports 300,000 ms in one
// 2s sample — hence family prefixes.
func TestBackgroundWaitsAreExcluded(t *testing.T) {
	for _, w := range []string{
		"PWAIT_EXTENSIBILITY_CLEANUP_TASK", "LAZYWRITER_SLEEP", "XE_TIMER_EVENT",
		"WAITFOR", "SLEEP_TASK", "QDS_ASYNC_QUEUE", "HADR_WORK_QUEUE",
		"BROKER_TO_FLUSH", "SQLTRACE_WAIT_ENTRIES", "CLR_AUTO_EVENT",
		"WAIT_XTP_HOST_WAIT", "CHECKPOINT_QUEUE",
		// Idle HADR waits; ~10 M ms/day each on an idle AG replica.
		"HADR_CLUSAPI_CALL", "HADR_FILESTREAM_IOMGR_IOCOMPLETION", "HADR_LOGCAPTURE_WAIT",
		"HADR_NOTIFICATION_DEQUEUE", "HADR_TIMER_TASK",
		// The AG health check's sp_server_diagnostics: ~500 ms/sec, forever,
		// on every replica.
		"PREEMPTIVE_SP_SERVER_DIAGNOSTICS", "PREEMPTIVE_XE_DISPATCHER",
		// Accelerated database recovery's version-store preallocator (2019+).
		"PVS_PREALLOCATE", "AZURE_IMDS_VERSIONS",
	} {
		if !IsBenignWait(w) {
			t.Errorf("%s is not excluded; it accumulates constantly on an idle server", w)
		}
	}
}

// Real waits must survive; an over-broad pattern empties the panel.
func TestRealWaitsSurviveTheExclusions(t *testing.T) {
	for _, w := range []string{
		"LCK_M_X", "PAGEIOLATCH_SH", "WRITELOG", "SOS_SCHEDULER_YIELD",
		"CXPACKET", "RESOURCE_SEMAPHORE", "ASYNC_NETWORK_IO", "THREADPOOL",
		// An AG primary's commit and throttling waits.
		"HADR_SYNC_COMMIT", "HADR_DATABASE_FLOW_CONTROL", "HADR_TRANSPORT_FLOW_CONTROL",
	} {
		if IsBenignWait(w) {
			t.Errorf("%s is excluded, but it is a wait worth showing", w)
		}
	}
}
