# Open threads

Open work only. Add an item when something is knowingly left undone; close it
by deleting it. Settled answers move to `docs/decisions.md`, not history here.

## Unattributed TUI full-suite failure after fork synchronization

P06 follow-up cycle 6 on goSSMS `8c294be8` / tuikit `d5bdab0` returned
`FAIL github.com/radix29/gossms/internal/tui` without a named failed test or
assertion in the preserved package output. Do not attribute this to the
separate Windows config-sharing failure or call it pre-existing without
evidence. The fresh whole-TUI JSON diagnostic passed; that does not identify
or fix the cause. Preserve `p06-cycle006-gossms-full.log` and
`p06-cycle006-tui-diagnostic.jsonl` in the session artifacts. Subsequent full
runs use JSON test events so a recurrence can identify its test. No
speculative runtime or fixture change was made.

## Merged full-race text rendering wait timeout

The merged Tables/Views full race run timed out in
`TestResultsToTextFormatsALargeSetOffTheUIGoroutine` waiting for text rendering
(4.56 s). Query-panel sources/tests were unchanged and the frozen effective
inputs stayed identical through validation. The subsequent complete serial
ordinary/race control passed; it did not identify or fix this timeout's cause.
Keep the original named failure unclassified rather than calling it pre-existing
or resolved by that passing control.

## Object Explorer: independent tree and Details listing reads

Investigate the reported Fabric Users folder showing completed Details while
its tree children still show Loading. `usersFolderDetail` and
`loadUsersChildren` independently call `DatabaseByName` and `Database.Users`;
expansion does not consume the Details result. Details can already be cached
or start on selection before expansion. A temporary offline probe on both
native and Fabric fixtures reproduced cached Details remaining visible while
the second Users read was gated, then children appearing on release: two
database lookups and two user-list reads in total, without per-user queries.

`TestTablesDetailsDisplaysBeforeSlowTreeListing` covers the first Tables
expander mouse click with an empty Details cache, using the real app loaders
and rendered panes on native and Fabric fixtures. With only the tree SQL read
delayed by three simulated seconds, Details displays `dbo.Orders` at time zero
while the tree displays Loading; the tree table appears at three seconds.
Zero-delay controls complete both panes immediately. Each case makes two
independent table-list reads. This models the symptom without cached Details,
but the injected delay does not establish why the live tree query is slow.

Further investigation reproduced an active child-read context surviving
collapse, and re-expansion cancelling that context and starting a second
database/user read, on both native and Fabric fixtures. Collapsed reads can
therefore compete with the newly opened folder for pool connections; this
existing behavior is not proof of the reported live delay. Mouse selection
starts Details before expansion, so even a cold Details fetch can acquire a
warm connection first. Parallel reads may require another physical login;
the existing dialog measurements in `docs/decisions.md` show that cost, not
a timing measurement of this Fabric folder.

Users is a full metadata read, including login/SID joins and mapped-object
fields, not a name-only list. Transient reads get up to three attempts; the
SDK backoffs themselves are only 50 and 100 ms. Source inspection found no
global tree-worker queue, I/O under the filter lock, or missing completion
wake. Rebuild processes all projected rows, not just viewport rows, so large
expanded trees remain a lower-priority CPU candidate. The capability probe
is normally already cached after database expansion.

This proves independent reads, not the source of the live delay. Measure pool
acquisition/login, SQL execution and UI delivery on the affected connection
before choosing a fix. Preserve the intentional Details cache/freshness rules
and the measured-only `DatabaseRef` decision; no SDK or production change was
made during the investigation.

## Catalog child recovery: intermittent race-suite assertions

The post-event cycle-3 full TUI race run fails
`TestReviewGenericChildTransientRecovery/16/permanent/replace=true` with
`permanent failure was incorrectly retried`, without a data-race warning.
The test and catalog child sources are unchanged from the pre-event baseline.
A control restoring all 29 changed App/native Go files to
`aaca319c`/`ed1b3ee` through an overlay fails the same test's
`16/healthy/replace=false` case in 20 runs: `healthy child lost its warm cache`.
The exact permanent case passes 100 baseline runs; that does not reproduce or
resolve the original assertion. Distinguish a fixture timing dependency from
a runtime cache defect before changing either. Clipboard/dashboard focused
race checks and the native layout race suite pass, but the complete App TUI
race lane is not green. No unrelated cache fix was included.

## Estimated Plan: comment-only SQL reports a parser error

Read-only production verification on SqlServer/master with
`-- edge case: no executable statements` reports
`showplan: parse statement 1: showplan: document contains no statements`
and `Could not parse execution plan` instead of an empty-plan explanation.
The previous plan and its tabs are correctly removed. This is deferred
empty-result handling in the estimated-plan/parser path, not a TabGroup
navigation or child-hosting failure. No parser change was made.

## Standalone LivePlan: read-only verification boundary

Populated production verification of the separate LivePlan panel remains open.
Its Activity Monitor Sessions entry point can automatically install or update
`tempdb.dbo.usp_WhoIsActive` while resolving the helper. An Install button is
not an installation gate. A production route probe created this helper;
explicitly authorized cleanup matched its object ID, creation/modification
times and definition hash, removed it, and verified its absence.
Do not treat that probe as read-only or as populated LivePlan acceptance.
Future verification needs prior authorization for helper resolution or a
verified existing current helper. No Activity Monitor behavior was changed.

## Table/Schema summary: existing Form trial

The shared summary uses Form/StaticRow with only `SetAutoLabelWidth(true)`
enabled after user evaluation exposed the fixed-width gap. Focused rows are not
yet connected to App clipboard dispatch or a full-value viewer. This is a
visible limitation for evaluation, not an automatic request for more APIs.
Clipped values have Form's default passive preview, capped at 300 characters.
Keep clipping safe and never copy a neighboring grid on behalf of the summary.
The old custom Alt+Up/Down shortcut and artificial malformed-row slots are gone.
Review the concrete display before deciding whether any library extension is
worth adding. Populated live acceptance needs an explicitly selected target.

## Principal Details containers: remaining acceptance

User, Login, Database Role and Server Role have populated offline App coverage
for all nineteen pages.
Populated production-binary verification still needs an explicitly selected
live target.
The isolated production startup/Connect/resize/quit check does not cover that
lane. The complete App TUI race suite now passes using a session-private compiler.

## Query Results: remaining verification

Native custom-sort binding and child-hosting TabGroup have populated offline App
and authorized production TUI coverage on SqlServer / HealthClinic, including
typed/NULL ordering, cached results and Estimated/Actual/running Live plans in
Graph/Tree/XML with scrolling, operator Details and narrow/tiny restoration.
The complete App TUI and PlanView race suites now pass using a session-private compiler.
The separate Stop/TDS finding and its verified resolution are recorded below.

## Live actual-plan Stop: session lost during capture cleanup (fixed)

After the populated running-Live interaction matrix on SqlServer / HealthClinic,
Stop cancelled the read-only computation and retired Live to Messages, but
actual-plan cleanup reported `Invalid TDS stream: did not get cancellation
confirmation` and the session became disconnected. No database objects or data
were modified; an independent DMV read confirmed the fixture request ended.
The same late-Stop failure reproduces after forty seconds on a build restoring
the twelve changed goSSMS runtime files from HEAD through a Go overlay, with
the same local libraries. It does not require the Results refactor.
An early-Stop comparison preserves the session in both builds, as does a short
CLI actual-plan timeout; those controls do not resolve the late failure.
Investigate the driver/capture cleanup path separately.

Post-pull Windows verification reproduced this with a read-only cross-join
aggregate on SqlServer / HealthClinic. Unlike the earlier fixture, these
requests remained active in `sys.dm_exec_requests` after Stop and client exit:
a disconnected window does not prove the server stopped the query. Ordinary
cancellation and early actual-plan Stop preserved the session. After late Stop,
**Query > Reconnect** and a fresh query in HealthClinic were verified. Cleanup
explicitly matched only this run's request IDs, start times, database and SQL
marker before killing them; a final DMV read confirmed no fixture requests
remained. At that stage the late-Stop defect was still open; successful
reconnect was recovery, not a fix.

Fixed in the local gosmo dependency: its 30-second connection timeout armed
socket deadlines during later queries, not just login. The connector now
bounds login I/O separately and clears that deadline before returning the
connection; the Entra sign-in probe retains the same login bound.
The kept old binary still loses the session after forty seconds. Two complete
fixed-binary runs on SqlServer / HealthClinic cancelled after forty seconds,
independently confirmed zero active fixture requests before cleanup, and ran
the next query on the same SPID. Early Stop, close while running, replacement
sessions and reconnect also passed. A live one-second SDK connect timeout
allowed a two-second quiet query and actual-plan Stop at three seconds, with
capture OFF/ON and the original session verified afterwards.

## Database-owner save: intermittent Properties test fixture

`TestUserDetailsDatabaseOwnerSaveInvalidatesDbo` opens Database Properties but
scripts only the database lookup, not the General page's background
`sys.database_files` reads. If the loader runs before Hide cancels it, the full
suite fails on an unscripted query. Reproduced from the unchanged HEAD fixture
by waiting deterministically for that loader; an isolated 100-run pass does
not resolve the timing dependency. Script the page's reads and await its
lifecycle without removing the owner-save invalidation assertions.
This fixture is outside the Query Results/DataGrid diff and remains unchanged.
The primary cycle-20 full run reproduced the same unscripted General-page read.
The fixture and direct Database Properties sources still match the review baseline.
The primary cycle-73 full UI race run reproduces this same unscripted
`sys.database_files` query. The fixture still matches HEAD. A session-private
compiler now runs race checks successfully for the affected viewer tests and
native UI packages. The current complete App UI race suite passes without a
fixture correction; that does not resolve this intermittent unscripted read.

## Concurrent config reads: intermittent Windows sharing violation

The post-review full suite failed `TestConcurrentSavesDoNotLoseEachOther`:
`Load()` could not read `config.json` while another save held the file, returned
an empty configuration and refused to overwrite it. The assertion then saw
`ExtraProperties = "<missing>"`; this does not establish persisted data loss.
The config source/tests are unchanged in the Query Results diff. Five isolated
runs with the HEAD-runtime overlay passed, so the isolated control did not
reproduce or resolve the full-suite failure. Investigate the read-side sharing
window separately; a later passing suite does not resolve this failure.
The primary-only ordered-grid review reproduced the same read-side failure with
`GOMAXPROCS=2` and `go test -p 2 -count=1 ./...`: `inst1 round 5` read
`"<missing>"`. Config sources/tests and `go.mod` still matched the review
baseline. The complete TUI package, native suite and static checks passed;
this does not resolve the full-app failure.
The cycle-20 full run repeated the sharing violation at `inst0 round 123`.
It also hit the separate Database-owner fixture above. Both original failures
remain preserved; the native full suite and both modules' static checks passed.
The primary cycle-75 full run repeats the sharing violation at `inst0 round 51`.
Config sources and tests still match HEAD. The complete ordinary UI package,
full UI race suite and App static checks passed at that checkpoint, but its
complete App suite was not green. The current full App suite also passes;
no config fix was made, so this intermittent failure remains open.
P23 cycle 3 repeated the same sharing violation at `inst0 round 4`.
Config sources/tests and module files match HEAD; the config dependency graph
does not contain tuikit. The original full-suite failure remains recorded in
`p23-c03-app-final.log`; an isolated passing control does not resolve it.

## DataGrid/TabGroup: deferred refactoring

Keep further componentization outside the principal/Activity Monitor,
source Details and Query Results changes unless separately requested.

- XE cursor restoration overlaps partly with DataGrid's keyed refresh, but its
  mutable source, keyed columns, collapsed-group fallback and follow-tail policy
  prevent a direct substitution. Defer until a concrete, behavior-preserving
  shared mechanism is established; do not add another grid or presenter.

## Source Details TabGroup: deferred integration cleanup

Table/Schema now shares the native lower-page composition with source Details.
Do not add artificial tabs to definition-only views just to remove conditionals.

- Reassess the child's `hostedTabs` back-reference and the
  `CancelPageInput(ActiveIndex())` call in `detail_browser_sort.go`. Their purpose is
  to retire captured input before row replacement/reordering, but the necessity of
  this exact call has not been established by an isolated reproduction.
  Focused ordinary-grid and overlay-origin row-replacement probes also pass with
  this call removed; that does not establish redundancy for every input sequence.
  Establish a distinguishing regression and mutation before retaining, relocating or
  removing it; preserve release/discard behavior. This is not a confirmed bug fix.

## Login Details: remaining verification

The five-tab Login view has offline regression coverage and a user-confirmed
UI smoke check. The complete App TUI race suite now passes. Comprehensive live SQL
acceptance for restricted metadata visibility, inaccessible databases and
certificate/key-mapped logins has not been run.

## Server Role Details: remaining verification

The five-tab view has offline regression coverage for catalog data, direct and
implicit membership, collation, failure/retry, refresh identity, Properties and
tab navigation. Comprehensive live SQL acceptance with restricted metadata
visibility has not been run. The complete App TUI race suite now passes.

## Object Explorer Details: remaining SDK/editor contracts

The app-only Details fixes leave B02 (lossless partial SQL
Copy), B04 (catalog collation/identity), B06 (full-line rendering), I01 (expected
owner kind) and I12 (trigger mutation-parent identity) open. Do not substitute
app check-then-write guards for an atomic SDK identity contract. B24 remains
deferred by user decision: implement targeted temporal-history invalidation when
the SDK exposes the relationship, not broad same-database cache eviction.
The fixes have offline regression coverage and a Windows ConPTY startup/help/quit
check, not live SQL/Entra verification. The complete App TUI race suite now passes.

## Details fault injection: panic inside driver QueryContext

A Used by metadata probe that panics inside a gosmotest `QueryContext`
responder blocks before the app's worker recovery: gosmo's deferred
`sql.Conn.Close` waits on `database/sql`'s connection closing mutex while the
panicking query still owns its read lock. The synctest probe reports deadlock.
This is a synthetic deep-driver fault, not a reproduced live SQL failure.
An independent fault injected after `ObjectByName` returns verifies the app's
bounded workers recover, fill N/A, continue later rows and finish caching.
Do not claim that result covers panics originating inside driver query entry.
No SDK/standard-library change or app-specific connection workaround was made.

## gosmo storage aggregates: allocation-unit container identity

Strict review G1 confirms that both `Table.SpaceUsed` and
`Database.TableSpaceUsedAll` join every allocation-unit type on
`partitions.partition_id`. Rowstore types 1/3 require the HoBT identity; type 2
requires the partition identity, with the columnstore delta-store contract
handled separately. Distinct IDs can silently omit allocated storage.
Correct both SDK queries and add type-specific distinct-ID regressions there;
do not duplicate catalog SQL or compensate arithmetically in goSSMS.
Evidence: actual SDK source via `go doc -src`, Microsoft Learn's container_id
contract, and the local pass05 exact-query relational fixture/equal-ID control.
Original review artifacts are archived outside the repository, not part of the PR.
This is not live SQL acceptance; no library change was made.

## tuikit progress completion: cancellation ordering

`TestProgressRunUninterruptibleIgnoresCancel` failed once during OE validation:
`ProgressDialog.Run` queues its done callback before the worker's deferred
cancellation, so the callback can observe an uncancelled context. Implementation
and test are unchanged from the review base. An isolated 100-run repeat and full
retry passed; the intermittent ordering issue still needs a separate tuikit fix.

## Table health cancellation: corrected read acceptance

Historical reports:

An uncached TUI run failed
`TestReviewHealthCancellationAfterScanIsNotSuccessful`: scanned metrics were
returned without the expected cancellation error. Its fixture/context hooks and
`readTableHealthRows` match HEAD; 120 isolated repetitions then passed. Investigate
separately from DataGrid/TabGroup, without treating retries as proof of resolution.
No health implementation or fixture change was made.
The same assertion recurred in P23 cycle 5's complete App race lane
(`p23-c05-a02-app-final.log`); ordinary full and static checks passed.
The original failure remains unresolved; scoped input/live passes do not fix it.

Authorized follow-up confirmed a real read-acceptance defect, not only a fixture
ordering problem. Explicit SQL Rows.Close can precede the watcher's cancellation
record, leaving Rows.Err nil. Health reads now check the caller context directly
after close/error checks. The regression uses a normal cancellable context and
cancels while scanning the final column; the old Err-call-counting context was
removed. This reproduces the original failure without watcher assumptions.
Focused Health tests pass 100 repetitions; restoring the old reader fails.
Complete App tests/build/static checks and whole TUI race now pass with the
correction, as do the unchanged native module's required checks. The cancellation
regression passes 100 race repetitions; reverting the reader detects the bug.
Earlier failures remain historical evidence. SQL Server integration passes,
but no real Fabric health-procedure live acceptance is claimed.

## tuikit DataGrid: invisible header mouse target at H=2

Strict review T1 reproduces a standalone DataGrid at height 2 rendering no
header but still dispatching its invisible header click callback; H=3/H=4
controls pass. The defect predates these goSSMS changes and also reproduces
without the app wrapper. Fix rendering/hit-test consistency in tuikit, not
with a goSSMS-specific mouse workaround. Original and repeated evidence is
preserved in the externally archived resolution pass03 report.
B02/B06 remain separate tuikit contracts; this does not add a gosmo finding.

## Config/fileutil concurrency: Windows sharing and lock timeouts

`TestConcurrentSavesDoNotLoseEachOther` failed in the broad Windows suite and
one of three subsequent isolated config runs: loading the shared config hit
"being used by another process", then `ExtraProperties` was missing at rounds
59/80. The config/fileutil source and effective dependencies were unchanged
by the Details fixes. Investigate this separate baseline/validation problem;
do not report the last whole-repository suite as green or attribute it to
tuikit/gosmo. No config implementation change was made in this Details pass.
The later broad run repeats the sharing violation at round 12 and also times
out in `TestConcurrentTrackedSavesDoNotLoseEachOther` and fileutil's
`TestWaitersOnAStaleLockTakeTurns` under concurrent review/test load. A later
serial `go test ./internal/config ./internal/fileutil -p 1 -count=1` passes
both packages; this does not erase the broad-suite failures or establish their
cause. Keep this separate from the resolved Q1-Q6 Details review findings.

The later all-package `livedb` run repeats the missing connection value at
round 34. Complete config, fileutil and CLI audit suites subsequently pass
three isolated runs each. The failed broad run remains evidence; these passes
do not resolve the intermittency or establish its cause.

The primary workspace-focus verification also hit `TestAppendParallelProcesses`
lock timeouts while two module suites and compiled mutation checks overlapped.
The audit/config/args sources and `go.mod` still matched HEAD. Three isolated
audit repetitions and the subsequent complete `go test -p 2 -count=1 ./...`
with `GOMAXPROCS=2` passed. This preserves the failure evidence; it does not
resolve the known Windows lock intermittency or establish its cause.

## Live parallel-blocker test fixture does not obtain a parallel request

On the supplied SQL Server 2022 test instance, the parallel case of
`TestLiveBlockProcShowsAParallelBlocker` repeatedly times out before reaching
the Block procedure assertions. Its reader is genuinely blocked by the test's
head session (`LCK_M_S`), but reports DOP 1 and one task. The serial control
passes. The instance reports eight online schedulers and server MAXDOP 0, so
this is not established to be a single-core or MAXDOP-1 server limitation.

Prebuilding full-scan predicate statistics before taking the lock did not make
the fixture parallel. Diagnose the plan/fixture before claiming parallel-worker
coverage. This is a reproduced verification gap, not evidence that the shipped
Block procedure loses a parallel blocker: that assertion has not been reached.
Production code and server-wide settings were not changed.

## Test preservation: unlimited sink errors and conditional focus assertions

The test-preservation audit found one lost regression scenario.
`TestStreamResultSetIsNotExhaustedWhenASinkRowFailed` in
`internal/query/executor_drain_test.go` changed `maxRows` from 0 to 2 while
adapting the new return signature. A mutation reporting an unlimited stream
as exhausted after a sink row error passes the entire default query suite
(77 top-level tests, 112 passing events). Restoring the original unlimited
fixture rejects it. Keep both limits, 0 and 2, rather than replacing the old
scenario. The current production return is correct; this finding concerns
test protection against a regression, not a reproduced production defect.

`TestObjectDetailsAppTabReturnsToExplorer` in
`internal/tui/detail_browser_table_pane_test.go` now conditions child
focus/menu assertions on production `childVisible()`. Hiding View children
incorrectly passes this test but fails its original body. Two unchanged View
tests still reject the same mutation in the complete TUI suite, so this is a
weakened individual oracle, not demonstrated suite-wide loss. Assert expected
visibility from the fixture before branching. Neither test was changed during
the initial audit; both follow-ups were left open then.

The targeted follow-up now covers both limits, 0 and 2, and makes expected
child visibility independent of the production predicate. Only these two
tests were rerun, ten times each, with no failures or skips. Both previously
accepted mutations now fail the intended assertions. Their statement coverage
profiles are identical before and after: the correction restores assertion
sensitivity, not additional covered statements. Both test-preservation
follow-ups are resolved; production code was not changed. The separate live
parallel fixture and Windows concurrent-save issues above remain open.

## Object Explorer Details: staged Server row ownership

The Server Details worker posts partial rows, then writes the Available Memory
and NUMA cells through the same inner slices retained by the UI/sorted view
(`internal\tui\detail_browser_server.go`, `detail_browser_runs.go`,
`detail_browser_sort.go`). Source review establishes shared mutable ownership;
this has not yet been exercised under the race detector. The Retro folder-flag
plan includes the directly coupled correction: independent worker/UI row
storage, guarded UI backfill, and separate final disk rows/immutable flags.
Preserve Loading -> memory/NUMA -> disk staging and the user's view. Verify with
the real staged loader under `-race`, not only prebuilt callback payloads.

## Details delete-refresh test: incomplete async fixture

`TestTheDetailPaneDeleteRefreshesTheFolder` can fail with an unanswered
`sys.tables` query. `opTestConn` supplies only the database lookup, while
`waitAndDrain` returns when the delete progress completes, before the newly
started Details fetch finishes. The fixture and immediate-refetch behavior
predate the MC diff. A follow-up should supply the refresh response, observe
invalidation while that response is gated, and drain the final fetch before
cleanup. Observed once in the integrated suite; ten isolated repetitions passed.

## Built-in completion: service prerequisites

- **AI completion does not probe Managed Instance update policy.** The catalog
  has server edition/version and database compatibility, not the MI policy.
  `AI_GENERATE_EMBEDDINGS` needs Always-up-to-date; `AI_GENERATE_CHUNKS` needs
  SQL Server 2025 or Always-up-to-date. Suggestions on MI can therefore precede
  the required policy. External-model setup, permissions and preview rollout
  are likewise not capability-probed. Unknown compatibility follows the
  existing fail-open completion policy; refreshing the inventory refreshes it.
- **The new AI and BULK argument suggestions are documentation-checked and
  editor-tested, not executed against live Fabric/Azure services.** Fabric's
  OPENROWSET documentation lists DATA_SOURCE in its syntax but explicitly
  marks it unavailable under limitations; completion follows the limitation.

## IntelliSense: scalar UDFs in routine bodies (deferred)

Qualified UDF suggestions inside a procedure's SELECT/SET and scalar-function
RETURN expressions remain incomplete. The routine-signature path can mistake
scalar builtin names such as CHAR for data-type suggestions; RETURN also uses
a keyword-only scalar list that does not merge catalog UDFs.

Extending these paths failed existing RETURN builtin/template and qualified
parameter/return-type regressions. The attempted runtime changes were reversed
before release. Keep the existing rules; revisit with explicit routine-scope
and type-position handling, not broader keyword-list heuristics.
Fuzz seeds cover these bodies for crashes and replacement ranges, not correct
UDF candidate presence. Common query/DML/function-argument contexts retain
candidate assertions. No live routine-body acceptance is claimed.

## Fabric DW IntelliSense: live metadata verification

Verify discovery of visible `queryinsights` views and their columns through
`sys.all_objects`/`sys.all_columns`, including role-specific metadata visibility.
Offline catalog and editor tests do not probe a live Fabric warehouse.

## Fabric DW Activity Monitor: live verification

The Query Insights reader and Fabric tab are covered offline, not run against
a live Fabric warehouse in this environment. Verify both source schemas and
role-specific denial/empty behavior, bound `datetime2`/`DATE_BUCKET` parameters,
correlated `GENERATE_SERIES` CPU/scan overlap expansion and its scan cost
at fixed five-minute resolution over the maximum 24-hour history,
warehouse identity, late arrival/retention, bounded scan cost and cancellation
of server work. Drive opening, custom pools, refresh/Pause/scale/resize, source
failures and closing mid-load against Fabric, plus a native-server regression.
Offline tests and rendering do not establish those runtime facts.
Also verify the separate `TOP (1)` latest `current_workspace_capacity` read
and its section bar against actual capacity changes, null/empty data and
metadata-read failures. It is latest reported workspace metadata, independent
of the historical window and its ingestion-lag cutoff, not a live SKU lookup.
Also confirm the default non-SELECT pool's exact source name: current Microsoft
references disagree between `NONSELECT` and `NON SELECT`. Keep actual returned
pool names visible rather than guessing that they are aliases.

## Activity Monitor: deferred structural cleanup

Native collector error text can disappear when it does not fit beside the
toolbar controls; the fixed native heading also omits status. This predates
the Fabric control refinements. Retry/Pause and the PAUSED marker remain,
but full failure details need a separate fallback-display UX change.

A standalone Fabric panel, a redesigned common feed/controller API, and broad
renaming/comment/style cleanup belong in a separate PR if justified. This
change keeps Fabric's physical separation and required integration; the
explicitly requested native heading move is presentation-only.

## Activity Monitor: Azure SQL Database empty feeds

The Instance tab and poller use `serverIsAzure`, and gosmo's
`ServerResourceStats` likewise accepts any `IsAzure()` edition before querying
`sys.server_resource_stats`. That view is Managed-Instance-only;
`ServerInfo.IsManagedInstance()` already exists. Decide separately whether to
restrict the tab to MI or provide a database-scoped source, with edition tests.
This capability mismatch is not fixed by adding a common Refresh button.

Empty charts and missing timestamps were also reported on History and other
Azure SQL Database tabs; the actual collector errors have not been captured.
The Instance mismatch alone does not explain those tabs. Inactivity is not an
explanation for a missing successful-read time: an empty successful Instance
read still sets its timestamp. Investigate separately from the Refresh refactor,
including the error-display gap above.

## Activity Monitor: retry after failed procedure preparation

Sessions/Block keep their connection when procedure discovery or installation
fails, but leave the location as `ProcNone`. `amProcTab.refresh` then reports
"is not available" instead of retrying preparation. A transient preparation
failure therefore needs closing and reopening the monitor after its cause is
resolved. This predates the shared Refresh changes (`activity_monitor_proctab.go`).
Consider a separate retry path for preparation; do not loop permission failures.

## Fabric DW Activity Monitor: reported pin-time mismatch

The earlier intermittent report remains unconfirmed: its cropped screenshot
showed `02:23` in both the tooltip and its axis callout.

## Version support: the policy, and how it is held

Target: **SQL Server 2016 SP1 and later** (SP1 because `procedure.go`,
`scripter_module.go` and `internal/activity/block.go` emit `CREATE OR ALTER`).

Live on-premises instances: majors **13** (`win10cli\SQL2016` SP3), **14**
(`win10cli\SQL2017`), **17**. No 15/16 can run here (no Docker, 3 GB RAM), so
those are argued from catalog docs and pinned by tests. Azure SQL Managed
Instance is a fourth environment, not swept — `docs/decisions.md` § Azure SQL
Managed Instance.

**Standing check: `TestLiveVersionSweep`**
(`~/go/gosmo/live_versionsweep_test.go`) calls every gosmo read and reports
rejections. Run it on the *oldest* instance after any query change — a missing
column fails the whole read and `go test ./...` says nothing. Expected
refusals: every on-prem major refuses the seven Azure-only reads (six DMVs
plus database-scoped XEvent sessions); 13 also refuses six 2017+ reads with
`ErrUnsupportedVersion` (two Query Store wait reads, three external-library
reads, graph tables). Last run on 13 (2026-11-22): 442 calls, 0 failed.
Compare failures, not call totals (those vary with each instance's
logins/jobs). Zero failures proves nothing if a read was never reached — log
the `call` labels to confirm.

The per-column gate table is gosmo's (`~/go/gosmo/OPEN-THREADS.md` § Version
support); this section covers only the environment.

## Environment: what the instances can and cannot do

- **win10cli can never be an availability replica.** `IsHadrEnabled` and
  `IsClustered` are 0, `sys.dm_os_cluster_nodes` is empty, and Windows 10 Pro
  has no Failover Clustering; a Windows replica in a Linux AG is unsupported
  anyway (only a distributed AG crosses platforms). Don't add it to AAG1.
- **It can host everything an AG is built on** — endpoints, certificates, their
  principals and CONNECT grants need no HADR; gossms checks HADR only on the
  instance the endpoint dialog opens from. That lets Add Replica's Connect read
  a real endpoint off a third instance.
- **It is ubusql1's mirroring peer, deliberately.** win10cli: database master
  key, `win10cli_Cert`, imported `ubusql1_Cert`, `ubusql1_login`/`ubusql1_user`,
  endpoint `AGEP` STARTED on 5022; ubusql1 has the matching `win10cli_*`
  objects. Inert; rebuilding costs a live run. Leave it.
- **`xp_cmdshell` is on on win10cli and impossible on ubusql1** (Linux: Msg
  15392); file moves on ubusql1/2 go through ssh. Linux still lists it in
  `sys.configurations` at 0, so `xpCmdshellRow` tests `ServerInfo.Platform`.
- **A live AG test's teardown runs `DROP AVAILABILITY GROUP` on a real
  cluster** — `liveDropGroupEverywhere` runs before the create too, so
  `-liveag-create-name` drops groups. It fatally refuses any group whose cluster
  type isn't NONE.
- **`TestLiveAvailabilityGroupOperations` skips Drop and RemoveReplica** on
  AAG1; only add/remove database, suspend/resume, listener round trip and the
  failover refusal run there.
- **No instance has a case-sensitive *server* collation**, so nothing that
  compares server-scoped names under it has run live. gosmo's login-database
  retarget (`connection_retarget.go`: `retarget`, and Connect's `master`
  check) compares under `ServerInfo.Collation`, pinned only offline by
  `TestWriteOnLoginDatabaseFollowsServerCollation` and
  `TestRefusedDialOnCaseSensitiveServerMovesMASTER`. To check: connect with
  `Database: "sales"` to a `Latin1_General_CS_AS` server holding both `Sales`
  and `sales`, drop `Sales`, and see `InitialDatabase` stay `sales`. Format
  Document's keyword case (below) waits on the same instance, as does gosmo's
  `Database.BackupRefusal` on a `DatabaseRef` (names under the server's
  collation, pinned offline by `TestDatabaseBackupRefusal`'s CS cases):
  create user databases `TempDB` and `Master`, and see a differential/log backup of each go through, not refused
  as tempdb's or master's. The CLI's server-collation checks (pinned
  offline by `TestSecurityGrantDatabaseCaseSensitive`
  and `TestDBDropCaseSensitive`) wait on it too: connected to `sales`,
  `security grant CONNECT --on DATABASE::Sales` is refused; `db drop Sales`
  is not refused as the connection's own database, nor blocked by an AG
  holding `sales`. `query run --allow write --max-rows-affected 10` connected
  to `sales`, with a trigger on a table in `Sales` only, refuses
  `UPDATE x SET a=1; USE Sales; UPDATE x SET a=1` naming that trigger
  (`checkWriteTargets`, pinned offline by
  `TestWriteTargetsCaseSensitiveServer`). The backup and restore commands
  (pinned offline by `TestMaintBackupCaseSensitive` and
  `TestMaintRestoreCaseSensitive`) too: with `Sales` and `sales` both
  backed up, `maint backup-history sales --last` reports `sales`'s row;
  `backup-history --all` lists a user database `TempDB`; `maint restore
  MASTER --from … --dry-run` is not refused as master; `maint restore Sales`
  connected to `sales` is not refused as the connection's own database;
  `maint restore sales --with-move` onto a `Sales` file is refused; `maint
  restore sales --verify-only` of a `Sales` set warns.

- **No SQL database in Fabric (EngineEdition 12) has ever been connected.**
  gosmo counts it as Azure (version gates treat its 12.x as newest) and as
  single-database (`IsDatabaseScoped`: no msdb, Agent, server scope, USE) from
  the documentation alone. To check, with Jovan Popovic (Fabric DW author): connect,
  run gosmo's `TestLiveVersionSweep` against it, and walk Object Explorer —
  no "needs SQL Server 2016" refusals, and whether the instance folders and
  actions it keeps today work (kept on purpose: `docs/decisions.md` § By
  design, Explorer). Also online
  rebuild and the per-index ALL expansion: `gossms
  maint index-rebuild --online` (gosmo allows it on 12) and without
  `--index`, with and without `--reorganize` — gosmo sends one `ALTER INDEX
  [name]` per index there, since the docs say Fabric refuses `ALTER INDEX
  ALL` — and Object Explorer's Rebuild All Indexes script on a table and an
  indexed view; confirm Fabric really refuses `ALL` (if not, the expansion
  can go).
- **Fabric Warehouse vs. Synapse serverless is told apart by hostname.**
  gosmo decides `Server.IsFabricDW()` at connect
  (`detectFabricDW`): EngineEdition 11 is Fabric unless the host ends in a
  Synapse serverless domain (`.sql.azuresynapse.net` and its sovereign
  forms); an unknown edition falls back to the
  `datawarehouse.fabric.microsoft.com` suffix. A Synapse pool behind a DNS
  alias is therefore taken for Fabric. To check, with Jovan Popovic (Fabric DW author):
  connect to a warehouse (and, if one is reachable, a Synapse serverless pool),
  confirm it reports EngineEdition 11 (known so far only from the
  documentation), and read `DATABASEPROPERTYEX(DB_NAME(), 'Edition')` and
  `@@VERSION`; if either differs, make it the test in `detectFabricDW` and
  keep the hostname only as the fallback.

## Windows clipboard: what is left

- **One clipboard-manager run hung once** (no stack captured, not reproduced
  with Ditto on win10cli). Likely the probe's own format listener, unproven.
  If a Windows user reports a frozen copy, suspect this first. A hang no longer takes Paste with it: tuikit's `Dispatcher.Paste`
  waits at most `toolTimeout + 1s` for earlier copies.

## File lock (`fileutil.WithLock`): what is left

- **Starvation past the 10 s cap is possible, not seen since the fix** (issue
  #56). The priority marker has no memory, so a waiter that keeps losing the
  race for it on a loaded host fails with "is busy: waited 10s". If it
  recurs, record each failing waiter's marker tries and wins before revisiting
  the ticket queue `docs/decisions.md` declined — that is the user's call.

- **Windows concurrent config reads can hit a sharing violation.**
  During footer verification, `TestConcurrentSavesDoNotLoseEachOther` failed
  because loading `config.json` returned "used by another process", then its
  on-disk `ExtraProperties` assertion saw `<missing>`. Reproduced with serial
  package execution (`-p 1`) and `-count=3`, as well as the full suite.
  No config or file-lock implementation changed in the footer work; root cause
  remains unconfirmed. `TestAppendRotationLosesNothing` also timed out on a lock
  under full-suite load; isolated audit and fileutil package runs passed three
  repetitions. Do not describe the current full Windows suite as fully green.
  A later full run also hit "Access is denied" opening `config.json.lock` in
  `TestWaitersOnAStaleLockTakeTurns`. Three isolated repetitions passed; fileutil
  still matched HEAD. Preserve failing-run logs even when a full retry passes.
  Late-Stop verification reproduced the audit lock timeout and config sharing
  violation again; both passed three isolated repetitions afterwards.
  Config/audit sources and gokit remained unchanged. This is not a resolution
  of either intermittent failure.

## Format Document: what is left

Settled design: `docs/decisions.md` § Format Document.

- **Keyword case on a case-sensitive *server* is untried** — see Environment
  (no case-sensitive server collation). Run live in a `Latin1_General_CS_AS`
  *database* only; `sysname` and the CLR types are left alone for want of a CS
  server to check them.

## Command line: what is left

- **Kerberos (`AuthWindows` off Windows) not dialled live since go-mssqldb
  v1.12.0** swapped `jcmturner/gokrb5` for the `go-krb5/krb5` fork — no KDC is
  reachable. Checked: the `krb5` provider still registers and `KerberosOptions`
  reach it (a missing `ConfigFile` fails naming the file). A ticket exchange
  against a real realm is unverified.
- **Entra methods through the command line not run live** — no Azure instance
  is available; resolution and refusals are unit-tested only.
- **A bulk load cannot carry a character the database's code page lacks to
  a varchar column whose code page has it.** INSERT BULK declares the columns
  without COLLATE, so the server reads char bytes in the *database's* default
  code page; in a non-UTF-8 database `Ж` cannot reach a Cyrillic varchar column
  of a Latin1 database. gosmo's `BulkInsert` checks and encodes every value and
  refuses it by name rather than storing `?`. **Blocked on go-mssqldb** (v1.12.0
  checked): it writes the column list itself (`makeDecl` in
  `bulkcopy.go`, never a COLLATE) and sends each column's wire type from the
  table's own metadata. Reopen when the driver lets a caller declare a column's
  collation (an upstream PR; a forked `replace` would not reach gosmo's
  dependents).
- **Multi-volume grouping and pre-2016-SP2 VLFs are unit-tested only**
  — every instance here has one volume, and none is older than
  2016 SP3.
- **`maint index-rebuild --online` → exit 11 is unit-tested only**:
  every instance here is Developer or Enterprise, so the refusal on
  an edition without online index operations (gosmo
  `SupportsOnlineIndexOperations`) was never driven. An Express or Standard
  instance would close it.

## Packaging: .sql file association

- **macOS has no `.sql` association.** Windows registers one in the MSIX
  manifest (`packaging/windows/AppxManifest.xml.in`), and Linux lists goSSMS
  under Open With via `MimeType=` in `packaging/linux/gossms.desktop`. A
  Homebrew formula cannot do the same, because LaunchServices learns document
  types only from an `.app` bundle's `Info.plist` (`CFBundleDocumentTypes` plus
  a `UTImportedTypeDeclarations` entry for `.sql`). Closing this would take
  three things: a launcher `goSSMS.app` that receives the open-document event
  and runs `gossms <file>` in a terminal, a Homebrew Cask that installs it to
  `/Applications`, and Developer ID signing plus notarization so Gatekeeper
  lets the app run.
- **The Linux association goes unverified in a desktop session**, and under
  Linuxbrew it is usually invisible: `/home/linuxbrew/.linuxbrew/share` is
  not on `XDG_DATA_DIRS` by default. The same applies to the launcher itself.

## go-mssqldb: CLR user-defined type columns

go-mssqldb v1.12.0 panics in `ColumnTypeLength` for a CLR UDT other than
hierarchyid/geometry/geography. `gosmo.ColumnTypes` (used by `newRowScanner`
and `Statistic.Histogram`) recovers that panic as an `ErrUnsupported` error,
so such a set is an error line, not data. The upstream fix is
microsoft/go-mssqldb#364 (open, unmerged; commented 2026-12-03). When a
release carries it, bump the dependency: CLR columns then render as hex and
the recover never fires (keep it as a fallback).

## Fix order

Outstanding work by priority. Each item points to where
the reasoning lives. **IDs are permanent, never reused or renumbered** (commit
messages cite them); a new item takes the next unused number and is inserted by
priority. **Maintained on request only** — don't regenerate it in ordinary
work; close an item by deleting it when fixed.

### Verification gaps

- **V2 — Azure Extended Events not run end to end.** Azure SQL Database's database-scoped sessions
  (`xeScope`) are pinned by fake-driver tests only — no Azure SQL Database is
  available. On the Managed Instance a blob `event_file` was created and
  refused its START (fake SAS, 25602), and a blob URL pattern merged to zero
  events; writing, watching and reading a blob with a real storage account
  and SAS, and whether the wildcard pattern gosmo builds lists a container's
  rollover blobs, are unrun.
- **V3 — Managed Instance low-privilege Extended Events run unfinished**
  (t-qmi-01 refuses every login, `testgo` too, Msg 40532). MI answers all nine
  granular event-session names through `HAS_PERMS_BY_NAME` (not NULL as on
  13–16), so the `gate.EventSession*` `Alt`s decide there.
  **Still to run:** `xeReadsOnlyByPattern` live (Watch Live Data, View
  Target Data, Merge on `system_health` — tests only so far);
  Properties read-only and browsable; the Profiler refused; then
  `gossms_w6_alt` (Profiler creates and watches, Properties editable) and
  `gossms_w6_gran` (granular CREATE/ENABLE/DISABLE only: Profiler allowed,
  Delete and Properties' Events greyed). **Left on t-qmi-01 to drop:** logins
  `gossms_w6_vss`, `gossms_w6_alt`, `gossms_w6_gran` (password
  `W6-inSecure123!`), session `gossms_test_xe_w6`. Also: whether MI accepts
  `MAX_DURATION` on an event session — gossms's Advanced page hides it off-box
  (`major >= 17 && !azure`, `xevent_session_advanced.go`) while gosmo reads
  `max_duration` there; the answer becomes one gosmo capability gossms asks.

- **V4 — Resource Governor and Database Mail unverified on Managed
  Instance** (t-qmi-01 refuses logins). Both
  shipped shown and ungated on EngineEdition 8, pinned by fake-driver tests
  only (`explorerSupport` in `explorer_features.go`).
  To run when MI is back: RG catalog/DMV reads and `CREATE RESOURCE POOL` /
  `ALTER RESOURCE GOVERNOR` rights; Database Mail `sysmail_*` reads, writes and
  a test send; the gosmo version sweep of every new read; the tmux live pass
  for both. If MI refuses RG DDL, add an `edition_gate.go` entry. Also SQL
  Server Agent Properties ▸ Alert System: whether MI's `xp_instance_regread`/
  `sp_set_sqlagent_properties` answer for Agent's mail profile at all (MI's
  Agent is documented to use the profile named
  `AzureManagedInstance_dbmail_profile`). And gosmo's
  `killDatabaseSessionsBatch` (forced drop/rename, restore closing
  connections): `TestLiveKillDatabaseSessionsLockWait` on MI (passes on 17).
  And gosmo's
  `Database.CatalogCollation` (what gossms compares names inside a database
  under, `databaseCollation`): live on 13/14/17 with a contained `_CS_`
  database, never on MI, nor on an Azure SQL Database created `WITH
  CATALOG_COLLATION` (none in the estate) — `TestLiveCatalogCollation` and
  `TestLiveGatedColumnsMatchTheCatalog` on MI. And the Details pane's
  workload-group "Max tempdb data" rows: gated through `serverAtLeast`, so MI
  should show them with both limits unset — never seen on MI.
- **V5 — Resource Governor, Database Mail and backup compression edition
  gates never met a real refusal.** Every
  instance in the estate is Developer, so Resource Governor's rule
  (Enterprise/Developer on 13–16, plus Standard on 17 —
  `resourceGovernorSupported`) ships from documentation, pinned by fake-driver
  tests; Database Mail on Express (procs present, no `DatabaseMail.exe`, so a
  test mail should sit `unsent` until the dialog's 30 s wait gives up) is
  unprobed. Back Up's Compression dropdown is pinned to the server default
  and greyed on Express and Web (`ServerInfo.SupportsBackupCompression`, Msg
  1844 from the edition matrix, not seen live). Run all three when a Standard,
  Web or Express instance is available.
- **V6 — Live Query Statistics never run on Azure.** Driven on 13, 14 and 17
  only (t-qmi-01 refuses the login, Msg 40532). On MI, run a long query with
  Live on (as `testgo`, and as a login without `VIEW SERVER STATE` for the
  note); Azure SQL Database's `VIEW DATABASE STATE` path is untested for want
  of one. Activity Monitor's **Show Live Execution Plan** is likewise unrun
  there: MI should behave as 2019+ (lightweight profiling on, so an unprofiled
  query shows).
- **V8 — Full-Text unverified outside 17 and 14.** Reads, folders,
  properties, writes, New dialogs and the end-to-end drive (create → populate
  → `CONTAINS` → alter → drop) ran on 17 (rows) and 14; win10cli\SQL2016 has
  the component not installed (empty path and the not-installed row only,
  writes skipped); the cascade ran on 17 only. Never run: Azure SQL Database,
  MI (Msg 40532), Linux (`mssql-server-fts`). Unknown: the `index_version`
  gate's floor (2025; absent on 13/14, present on 17, no 2019/2022 instance);
  `FULLTEXTSERVICEPROPERTY`/`sys.fulltext_document_types` on Azure SQL
  Database (assumed); whether its `HAS_PERMS_BY_NAME` accepts the class words
  for 23/29/31 (a rejection would fail the whole database probe, not just
  these rows). `STATISTICAL_SEMANTICS` ran on 17 only.
- **V9 — New Login's Entra form never executed.** `CREATE LOGIN ... FROM
  EXTERNAL PROVIDER WITH OBJECT_ID` parses (win10cli returns the same Msg
  37525 for it and the bare form); on `t-qmi-01` the bare form, run by hand
  as SQL-auth sysadmin, created working user and service-principal logins.
  Run the dialog's `WITH OBJECT_ID` form on MI.
- **V10 — gosmo's per-database pools never met Azure SQL Database.** Since
  2026-12-02 a database other than the login database gets a pool capped at 2
  idle sessions for a minute, at most 8 cached (least recently used retired),
  retired on drop/rename, and a cross-database call inside `InTransaction`
  refuses with `ErrUnsupported` before Msg 40508. All pinned by fake-driver
  tests only (`gosmo/connection_database_test.go`). To run: browse more than
  8 databases in Object Explorer and watch `sys.dm_exec_sessions` per
  database; drop and rename one, then expand it again.
- **V11 — `--max-rows-affected` on a case-sensitive server never run.** Its
  `USE` targets compare under the server collation (`USE Sales` and `USE
  sales` are two databases on a `_CS_` server, both checked), pinned by
  `TestWriteTargetsUseSpellings` (fake collation) only — no test instance has
  a case-sensitive server collation (2026-12-03 second review, C1). To run:
  on such an instance, `Sales.dbo.x` without and `sales.dbo.x` with a trigger,
  `USE Sales; UPDATE dbo.x …; USE sales; UPDATE dbo.x …` must be `BLOCKED`.

## Event ownership: pending source findings

The second event audit identified the follow-ups below.
These are source findings and ownership candidates, not newly reproduced live bugs.

- Native dialog ring handlers and `propsheet.Form` treat `KeyTab + ModShift`
  as forward navigation. `TabGroup` already recognizes both reverse encodings.
  Reconcile the existing handlers and App adapters without changing modal boundaries.
- Multi-grid panel resize/blur paths do not retire their outer capture.
  Establish a held-input regression before changing native Splitter behavior.
  Existing `Gesture.Cancel` and child cancellation APIs already supply the parts.
- App owns the combined MenuBar/Toolbar row. Its captured menu-row path does
  not forward held motion that the native Toolbar uses for hover updates.
  Verify hover after keyboard overlay changes and preserve global layer priority.
- DetailBrowser focuses native parent chrome through a synthetic Up key while
  preserving its cursor. Extend the existing DataGrid focus mechanism instead.
  SQL parent identity and navigation remain App responsibilities.

No event refactor or new automatic test cycle ran in this audit.

## MC input-selection visibility

P23 cycle 4 exposed a separate palette limitation during production verification:
MC uses the same cyan/black pair for `StyleInput` and generic `StyleSelected`.
An actual input selection can therefore have no distinct highlight.
The native palette, style and InputField sources match HEAD; P23 did not change them.
The focused selection-text regression passes, and the same production interaction
shows distinct selection colors under Default. The MC interaction checks remain separate.
Native input selection needs a contrasting role without changing tree/grid skin behavior.
Evidence: `p23-c04-fixed-operations.json` preserves the failed color observation;
`p23-c04-fixed-operations-default.json` records actual before/after colors and verified SQL cleanup.

## Live query poller: intermittent report-count assertion

The P23 cycle 4 final full TUI race lane failed
`TestPollLiveStatsMergesThreadsOfTheShownStatementOnly`: two reports, expected one.
The poller, fixture and showplan sources match HEAD; this test calls the pure
poller directly and does not construct the changed Backup/Restore UI.
The fixture closes `done` during its last profile read and uses one-millisecond
ticks. After that report, a delayed loop can select a ready timer instead of
the already-closed channel and report the repeated fake answer.
The original failure remains in `p23-c04-a02-app-final.log`.
The isolated unchanged test passed 200 race-enabled repetitions; that is not a fix.
The affected Files/form race regressions passed separately. The complete race
lane remains failed for this cycle; do not replace its result with those scoped passes.
