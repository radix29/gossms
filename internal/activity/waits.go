package activity

import (
	"context"
	"slices"
	"strings"
)

// WaitCategory groups the hundreds of wait types into the few buckets the
// dashboard plots.
type WaitCategory int

const (
	WaitCPU WaitCategory = iota
	WaitDiskIO
	WaitLock
	WaitLatch
	WaitMemory
	WaitLog
	WaitNetwork
	WaitOther
	waitCategoryCount
)

// WaitCategoryNames label the categories, indexed by WaitCategory.
var WaitCategoryNames = [waitCategoryCount]string{
	"CPU", "Disk IO", "Locking", "Latches", "Memory", "Log", "Network", "Other",
}

// waitRow is one wait type's cumulative totals.
type waitRow struct {
	waitMs   int64
	signalMs int64
	tasks    int64
	// ongoingMs is what the tasks waiting now have waited so far, which waitMs
	// takes in only when their waits end.
	ongoingMs int64
	// owed says the total fell below base, the total already counted; see
	// waitTypeRates.
	owed bool
	base int64
}

func (r waitRow) totalMs() int64 { return r.waitMs + r.ongoingMs }

// waitSet is one sample of sys.dm_os_wait_stats, keyed by wait type.
type waitSet map[string]waitRow

// benignWaits are idle/background waits that accumulate constantly; left in
// they dwarf every real wait. benignFamilies covers whole families.
var benignWaits = []string{
	"CHECKPOINT_QUEUE", "CHKPT", "DIRTY_PAGE_POLL", "DISPATCHER_QUEUE_SEMAPHORE",
	"EXECSYNC", "FSAGENT", "KSOURCE_WAKEUP", "LAZYWRITER_SLEEP", "LOGMGR_QUEUE",
	"MEMORY_ALLOCATION_EXT", "ONDEMAND_TASK_QUEUE",
	"REDO_THREAD_PENDING_WORK", "REQUEST_FOR_DEADLOCK_SEARCH", "RESERVED_MEMORY_ALLOCATION_EXT",
	"RESOURCE_QUEUE", "SERVER_IDLE_CHECK", "SNI_HTTP_ACCEPT", "SOS_WORK_DISPATCHER",
	"SP_SERVER_DIAGNOSTICS_SLEEP", "WAIT_FOR_RESULTS", "WAITFOR", "WAITFOR_TASKSHUTDOWN",
	"WAIT_ON_SYNC_STATISTICS_REFRESH", "PREEMPTIVE_XE_GETTARGETSTATE",
	"PREEMPTIVE_OS_DMV_PDH_QUERY", "PREEMPTIVE_XE_DISPATCHER",
	"PREEMPTIVE_SP_SERVER_DIAGNOSTICS", "PREEMPTIVE_HADR_LEASE_MECHANISM",
	"PVS_PREALLOCATE", "AZURE_IMDS_VERSIONS", "UCS_SESSION_REGISTRATION",
	"VDI_CLIENT_OTHER",
	// The idle HADR waits by name, not the HADR_ family: HADR_SYNC_COMMIT is a
	// primary's commit waiting on synchronous secondaries, and the flow-control
	// waits are real throttling — on an AG primary, where the time goes.
	"HADR_CLUSAPI_CALL", "HADR_FILESTREAM_IOMGR_IOCOMPLETION", "HADR_LOGCAPTURE_WAIT",
	"HADR_NOTIFICATION_DEQUEUE", "HADR_TIMER_TASK", "HADR_WORK_QUEUE",
}

// benignFamilies are background-wait prefixes, excluded by family: names alone
// let PWAIT_EXTENSIBILITY_CLEANUP_TASK through on SQL Server 2025 (300,000 ms in
// one 2s sample), and releases keep adding more.
var benignFamilies = []string{
	"SLEEP", "QDS_", "XE_", "BROKER_", "PWAIT_",
	"FT_", "PARALLEL_REDO_", "DBMIRROR", "SQLTRACE_", "CLR_",
	"WAIT_XTP_",
}

// IsBenignWait reports a wait left out of the picture: one of benignWaits by
// name, or of benignFamilies by prefix. Case-insensitive, as the server's
// collation would be.
func IsBenignWait(waitType string) bool {
	w := strings.ToUpper(waitType)
	if slices.Contains(benignWaits, w) {
		return true
	}
	return slices.ContainsFunc(benignFamilies, func(prefix string) bool { return strings.HasPrefix(w, prefix) })
}

// collectWaits reads cumulative wait totals, minus benign ones.
func collectWaits(ctx context.Context, src Source) (waitSet, error) {
	stats, err := src.WaitStats(ctx)
	if err != nil {
		return nil, err
	}
	set := make(waitSet, len(stats))
	for _, w := range stats {
		if IsBenignWait(w.WaitType) {
			continue
		}
		set[w.WaitType] = waitRow{waitMs: w.WaitTimeMs, signalMs: w.SignalWaitTimeMs, tasks: w.WaitingTasks}
	}
	return set, nil
}

// WaitCategoryOf maps a wait type to its plot bucket. Prefix-based because waits
// are named by family (PAGELATCH_*, LCK_M_*) and families gain members every
// release.
func WaitCategoryOf(waitType string) WaitCategory {
	w := strings.ToUpper(waitType)
	switch {
	case strings.HasPrefix(w, "LCK_M_"):
		return WaitLock
	case strings.HasPrefix(w, "PAGEIOLATCH_"), w == "IO_COMPLETION", w == "ASYNC_IO_COMPLETION",
		w == "BACKUPIO", w == "WRITE_COMPLETION", w == "DISKIO_SUSPEND":
		return WaitDiskIO
	case strings.HasPrefix(w, "PAGELATCH_"), strings.HasPrefix(w, "LATCH_"),
		strings.HasPrefix(w, "TREE"):
		return WaitLatch
	case strings.HasPrefix(w, "WRITELOG"), strings.HasPrefix(w, "LOGBUFFER"),
		strings.HasPrefix(w, "LOGMGR"),
		// Azure's log rate limits: LOG_RATE_GOVERNOR for a database, POOL_ and
		// INSTANCE_ for what holds it, HADR_THROTTLE_LOG_RATE_* for its replicas.
		strings.Contains(w, "LOG_RATE_"),
		// Commit latency an AG adds: the log hardening on secondaries.
		w == "HADR_SYNC_COMMIT", w == "HADR_DATABASE_FLOW_CONTROL", w == "HADR_TRANSPORT_FLOW_CONTROL":
		return WaitLog
	case strings.HasPrefix(w, "RESOURCE_SEMAPHORE"), w == "CMEMTHREAD", w == "MEMORY_GRANT_UPDATE",
		strings.HasPrefix(w, "MEMORY_"):
		return WaitMemory
	case strings.HasPrefix(w, "ASYNC_NETWORK_IO"), strings.HasPrefix(w, "NETWORK_IO"),
		strings.HasPrefix(w, "PREEMPTIVE_OS_WAITFORSINGLEOBJECT"), w == "EXTERNAL_SCRIPT_NETWORK_IO":
		return WaitNetwork
	case strings.HasPrefix(w, "SOS_SCHEDULER_YIELD"), strings.HasPrefix(w, "THREADPOOL"),
		strings.HasPrefix(w, "CXPACKET"), strings.HasPrefix(w, "CXCONSUMER"),
		strings.HasPrefix(w, "CXSYNC_"):
		return WaitCPU
	default:
		return WaitOther
	}
}

// WaitTypeRate is one wait type's activity over a sample's interval.
type WaitTypeRate struct {
	Type string
	// MsSec is wait time per second, SignalMsSec the signal part of it.
	MsSec, SignalMsSec float64
	// WaitsSec is how many waits began per second.
	WaitsSec float64
}

// waitTypeRates turns two cumulative samples into per-second rates, one per
// wait type that moved, by name.
//
// Wait time is counted as it accrues: the total is the DMV's plus the waits
// still going on, so a session blocked for minutes adds a second per second and
// nothing more when it ends. The two are read one after the other, statistics
// first, so a wait ending in between is in neither and the total dips by its
// whole length. The dip is owed for one sample: the next one counts from the
// total before it, or takes the lower total as the new start if it stays.
//
// A wait type absent from prev contributes nothing (restart or new type): its
// cumulative total isn't a delta.
func waitTypeRates(prev, cur waitSet, elapsed float64) []WaitTypeRate {
	if elapsed <= 0 {
		return nil
	}
	var rates []WaitTypeRate
	for name, c := range cur {
		p, ok := prev[name]
		if !ok {
			continue
		}
		s := float64(c.signalMs - p.signalMs)
		n := float64(c.tasks - p.tasks)
		if c.waitMs < p.waitMs || s < 0 || n < 0 {
			continue
		}
		base := p.totalMs()
		if p.owed {
			base = p.base
		}
		d := float64(c.totalMs() - base)
		if d < 0 {
			if !p.owed {
				c.owed, c.base = true, base
				cur[name] = c
			}
			d = 0
		}
		if d == 0 && n == 0 {
			continue
		}
		rates = append(rates, WaitTypeRate{Type: name, MsSec: d / elapsed, SignalMsSec: min(s, d) / elapsed, WaitsSec: n / elapsed})
	}
	slices.SortFunc(rates, func(a, b WaitTypeRate) int { return strings.Compare(a.Type, b.Type) })
	return rates
}

// sumWaitRates totals the rates by category, their signal part by category, and
// the overall signal share (time runnable after the resource was ready: the
// DMV's view of CPU pressure).
//
// wait_time_ms includes signal_wait_time_ms, so resource time = byCategory -
// signalByCategory. Keeping signal per category (not folded into WaitCPU) lets
// one bar show both halves; a mostly-signal category is queueing for CPU.
func sumWaitRates(rates []WaitTypeRate) (byCategory, signalByCategory [waitCategoryCount]float64, signalPct float64) {
	var total, signal float64
	for _, r := range rates {
		cat := WaitCategoryOf(r.Type)
		byCategory[cat] += r.MsSec
		signalByCategory[cat] += r.SignalMsSec
		total += r.MsSec
		signal += r.SignalMsSec
	}
	if total > 0 {
		signalPct = signal / total * 100
	}
	return byCategory, signalByCategory, signalPct
}
