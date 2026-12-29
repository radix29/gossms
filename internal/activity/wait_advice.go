package activity

import "strings"

// WaitAdvice is what a wait type means and what to look at when it is high.
type WaitAdvice struct {
	Meaning string
	Check   string
}

// batchHashAdvice is by operation, not HT*: the HTTP_ waits are calls to a web
// service, such as Azure storage.
var batchHashAdvice = WaitAdvice{"Parallel batch-mode hash work",
	"columnstore and batch-mode queries with uneven rows between threads, MAXDOP."}

// logRateAdvice is one limit under a name per level: database, elastic pool,
// managed instance.
var logRateAdvice = WaitAdvice{"Azure is limiting the log rate",
	"the service tier's log rate limit, large loads and index rebuilds, batch sizes."}

// waitAdvice covers the wait types a busy server shows; an entry ending in *
// covers a family, the longest matching prefix first.
var waitAdvice = map[string]WaitAdvice{
	"PAGEIOLATCH_*": {"Reading data pages from disk",
		"queries with high logical reads, missing indexes, disk latency (History > Database IO), memory size."},
	"IO_COMPLETION": {"Non-data page I/O, such as sort spills",
		"sorts and hashes that spill to tempdb, their memory grants, disk latency."},
	"ASYNC_IO_COMPLETION": {"Bulk file I/O: backup, file growth",
		"backups and file growth at busy times, instant file initialization, disk latency."},
	"WRITE_COMPLETION": {"Waiting for a write to finish",
		"disk latency, database snapshots, DBCC CHECKDB at busy times."},
	"BACKUPIO": {"Backup reading data or writing its target",
		"backup target speed, the backup schedule against busy hours."},
	"BACKUPBUFFER": {"Backup waiting for a buffer",
		"backup target speed, the backup schedule against busy hours."},
	"BACKUPTHREAD": {"Waiting for a backup thread to finish",
		"what the backup itself waits on, file initialization during a restore."},
	"LCK_M_*": {"Waiting for a lock: see the Block tab",
		"the head blocker in the Block tab, long open transactions, missing indexes, isolation level."},
	"LCK_M_SCH_M": {"Schema change waiting for a lock",
		"index rebuilds and other DDL at busy times, long queries holding schema locks (Block tab)."},
	"LCK_M_SCH_S": {"Blocked by a schema change",
		"index rebuilds and other DDL at busy times: see the head blocker in the Block tab."},
	"CXPACKET": {"Parallel threads waiting for each other",
		"cost threshold for parallelism, MAXDOP, uneven rows between threads, stale statistics."},
	"CXCONSUMER": {"Parallel consumer waiting for rows",
		"usually harmless; if high, uneven rows between threads in the longest parallel queries."},
	"CXSYNC_*": {"Parallel threads synchronizing",
		"cost threshold for parallelism, MAXDOP, uneven rows between threads, stale statistics."},
	"HTBUILD*":       batchHashAdvice,
	"HTDELETE*":      batchHashAdvice,
	"HTMEMO*":        batchHashAdvice,
	"HTREINIT*":      batchHashAdvice,
	"HTREPARTITION*": batchHashAdvice,
	"SOS_SCHEDULER_YIELD": {"Long-running work giving up its CPU turn",
		"top CPU queries, scans of cached tables, CPU use and Load Factor on the Sample tab."},
	"THREADPOOL": {"No worker thread free: requests cannot start",
		"blocking that piles up sessions, too much parallelism, max worker threads."},
	"WRITELOG": {"Commits waiting for the log to reach disk",
		"log disk latency, many tiny transactions, unused indexes that every write must maintain."},
	"LOGBUFFER": {"Waiting for space in the log buffer",
		"log disk latency, large data changes run at the same time."},
	"LOG_RATE_GOVERNOR":               logRateAdvice,
	"POOL_LOG_RATE_GOVERNOR":          logRateAdvice,
	"INSTANCE_LOG_RATE_GOVERNOR":      logRateAdvice,
	"HADR_THROTTLE_LOG_RATE_GOVERNOR": logRateAdvice,
	"HADR_THROTTLE_LOG_RATE_*": {"Log rate held back for a replica or log space",
		"how far the replicas are behind, free log space, large loads and index rebuilds, batch sizes."},
	"HADR_SYNC_COMMIT": {"Commits waiting for a synchronous replica",
		"the secondary's log disk latency, the network between replicas, sync or async commit mode."},
	"HADR_DATABASE_FLOW_CONTROL": {"Log sending to a replica is throttled",
		"the secondary's log disk and CPU, the network between replicas, large data changes."},
	"HADR_TRANSPORT_FLOW_CONTROL": {"Messages to a replica are throttled",
		"the network between replicas, the secondary's CPU."},
	"ASYNC_NETWORK_IO": {"Client is slow to read its results",
		"client code that processes rows one at a time, very large result sets, the network."},
	"RESOURCE_SEMAPHORE": {"Queries queueing for a memory grant",
		"queries with large sorts or hashes, oversized memory grants, stale statistics."},
	"RESOURCE_SEMAPHORE_QUERY_COMPILE": {"Queries queueing for memory to compile",
		"very large or ad hoc queries compiled at the same time, plan reuse."},
	"CMEMTHREAD": {"Contention on a shared memory object",
		"many ad hoc plans, optimize for ad hoc workloads, the latest cumulative update."},
	"PAGELATCH_*": {"Hot in-memory page, often in tempdb",
		"tempdb file count (TempDB tab), inserts into an ever-increasing key."},
	"LATCH_*": {"Contention on an internal structure",
		"sys.dm_os_latch_stats for the class; often large parallel scans or file growth."},
	"OLEDB": {"Waiting for a linked server or a DMV",
		"linked server queries, DBCC CHECKDB, monitoring tools that poll often."},
	"MSQL_XP": {"Waiting for an extended stored procedure",
		"which extended procedures run, and how long they take."},
	"TRANSACTION_MUTEX": {"Several batches sharing one transaction",
		"clients that use MARS or bound sessions."},
	"DTC*": {"Waiting for a distributed transaction",
		"the Distributed Transaction Coordinator, linked server transactions, the network."},
	"PREEMPTIVE_OS_WRITEFILEGATHER": {"Zeroing a file as it grows",
		"instant file initialization, log file growth size, growing files ahead of need."},
	"PREEMPTIVE_OS_AUTHENTICATIONOPS": {"Windows authentication",
		"domain controller latency, connection pooling in the client."},
	"PREEMPTIVE_OS_*": {"A call out to the operating system",
		"what the named Windows call does: file, network, security or COM work."},
	"SESSION_WAIT_STATS_CHILDREN": {"Parallel threads collecting wait statistics",
		"parallel queries that start many short threads, MAXDOP."},
}

// WaitAdviceFor is wait type's advice, and false for one this list lacks.
func WaitAdviceFor(waitType string) (WaitAdvice, bool) {
	w := strings.ToUpper(waitType)
	if a, ok := waitAdvice[w]; ok {
		return a, true
	}
	for i := len(w); i > 0; i-- {
		if a, ok := waitAdvice[w[:i]+"*"]; ok {
			return a, true
		}
	}
	return WaitAdvice{}, false
}
