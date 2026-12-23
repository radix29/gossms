# Open threads

Open work only. Add an item when something is knowingly left undone; close it
by deleting it. Settled answers move to `docs/decisions.md`, not history here.

## Role membership gates that disagree with the server

Found by the 2026-12-22 probe (majors 13, 14, 17) behind the role-row locks,
and left as they were:

- **A login holding only a fixed server role sees Login > Server Roles
  read-only**, though it may add members to that role; likewise the owner of one
  role, or a holder of ALTER on it alone, at both scopes.
- **The banner says securityadmin confers ALTER ANY SERVER ROLE; it does not**
  (`Role` on `gate.AlterAnyServerRole` and `AlterAnyServerRoleMembers`).
- **New Login > Server Roles and New User > Membership still offer every role**,
  so a refused one fails after the principal was created.

## CLI and catalog fixture failures with local gosmo

Failures from the Back Up / Restore refactor's broad run reproduced on
clean goSSMS HEAD with the same local module replacements: 12 tests in
`internal/cli` and `internal/cli/cmd`, plus `TestScriptDatabaseSecurityOpensUnexecutedScript`,
`TestModuleFoldersShareCreatedAndModifiedDetails`, and
`TestFabricDWExternalFunctionsUseTheFunctionListing`. The failures include
fixture row-width mismatches (index usage and permissions) and listing SQL
assertions. Check the fixtures against the effective gosmo query contracts
before changing runtime code. This is separate from the Windows config race.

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

## Object Explorer: independent Users tree and Details listing reads

Tables (including special table folders), Views, Procedures and Functions now
share a listing producer and reusable raw result between tree and Details.
Cold/concurrent and cached-Details-first regressions assert one catalog listing
read. The earlier Tables slow-tree/double-read finding is superseded by this
refactor; it is not an outstanding issue for those families. Users is not a
shared-listing provider and still follows the independent paths below.

Investigate the reported Fabric Users folder showing completed Details while
its tree children still show Loading. `usersFolderDetail` and
`loadUsersChildren` independently call `DatabaseByName` and `Database.Users`;
expansion does not consume the Details result. Details can already be cached
or start on selection before expansion. A temporary offline probe on both
native and Fabric fixtures reproduced cached Details remaining visible while
the second Users read was gated, then children appearing on release: two
database lookups and two user-list reads in total, without per-user queries.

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

## Object Explorer Databases: deferred work and unverified lanes

The Databases folder shares one `sys.databases` listing between tree and
Details. Database state is synchronized by node Refresh and by a database's
Details read. The items below are knowingly left open.

Deferred:

- **Duplicated capability-cache evictions.** One state change can evict the
  same database's answer twice. Examples: Refresh forgets the answer and the
  state adoption forgets it again; Details forgets a denial on its worker and
  `syncDatabaseState` then forgets it again. Each eviction can start a new
  `HAS_DBACCESS` probe or discard a healthy probe that just completed. A
  selected database's Refresh also reads `DatabaseByName` twice: once for the
  state, once for its Details. Evict once per accepted state change, and pass
  the Refresh row to the Details load it starts.
- **A finished tree-only listing is not reused.** Expanding Databases and then
  selecting it later reads `sys.databases` again (2 reads). This matches
  Tables and was accepted.
- **System Databases and Database Snapshots are not shared listings.** Their
  tree and Details still read independently.
- **Snapshot Details does not reconcile tree state.** Only regular database
  nodes adopt the state that their Details reads. A snapshot follows a new
  state only after its own Refresh.
- **RECOVERING is not retried.** A selected database that stays RECOVERING
  shows that state until it is reselected or refreshed. The answer is not
  cached, but nothing polls.
- **Remaining per-row reads.** The Always On labels read members once per
  availability group. The dependency-list `backfillRows` reads per row. Both
  predate this work.
- **FILESTREAM size undercount.** The size columns come from
  `sys.master_files`, which does not report FILESTREAM container data the way
  per-database Disk Usage does. Not changed.

Verified live after the state-sync changes and the merge of the fork's main:
SqlServer, Fabric DW (Daily) and Azure SQL Database (AzureSQL). Not verified
live:

- Managed Instance and Fabric SQL Database. No profile exists for them.
- Synapse dedicated and serverless have never run live. The unit-test fixture
  treats edition 11 without a Synapse host as Fabric DW, so Synapse serverless
  has no unit case either.
- Bring Online and Take Offline from the app menu. The live harness changes
  state with `ALTER DATABASE`.
- Snapshot-node Refresh, databases under System Databases, and a real
  permission denial (a login without CONNECT).
- The race detector. cgo is disabled on this machine.

Harness note: listing-read counts come from `sys.dm_exec_query_stats`, which
other sessions' processes also touch. Negative or inflated deltas are noise.
Only repeated `1/1` runs count as evidence.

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
race lane is not green. Passing complete TUI race runs at other checkpoints
do not resolve these intermittent assertions. No unrelated cache fix was included.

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

## Policy conditions: no Advanced Edit

The condition editor compares a facet property with a typed or listed value.
SSMS's "..." also takes free text with functions on either side (`Len(@Name)`,
`ExecuteSql(...)`, `DateAdd(...)`). gossms shows such a clause and stores it back,
but cannot write one: gosmo parses the XML, not the text form.

## Principal Details containers: remaining acceptance

User, Login, Database Role and Server Role have populated offline App coverage
for all nineteen pages.
Populated production-binary verification still needs an explicitly selected
live target.
The isolated production startup/Connect/resize/quit check does not cover that
lane.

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
The original failure remains preserved; the native full suite and both modules'
static checks passed.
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

## Login Details: remaining verification

The five-tab Login view has offline regression coverage and a user-confirmed
UI smoke check. Comprehensive live SQL acceptance for restricted metadata
visibility, inaccessible databases and certificate/key-mapped logins has not been run.

## Server Role Details: remaining verification

The five-tab view has offline regression coverage for catalog data, direct and
implicit membership, collation, failure/retry, refresh identity, Properties and
tab navigation. Comprehensive live SQL acceptance with restricted metadata
visibility has not been run.

## Object Explorer Details: remaining SDK/editor contracts

The app-only Details fixes leave B02 (lossless partial SQL
Copy), B04 (catalog collation/identity), B06 (full-line rendering), I01 (expected
owner kind) and I12 (trigger mutation-parent identity) open. Do not substitute
app check-then-write guards for an atomic SDK identity contract. B24 remains
deferred by user decision: implement targeted temporal-history invalidation when
the SDK exposes the relationship, not broad same-database cache eviction.
I12 Enable/Disable now uses `Trigger.SetEnabledOn` with the parent captured
before confirmation: SQL Server checks that parent in the write, without a
second lookup. Drop/Rename and replacement on the same parent remain outside
that guarantee; I12 is not closed as a whole.
The expected-parent toggle has live `SqlServer` table/view coverage, including
script replay, rejection after recreation on a different parent and verified
disposable-database cleanup. The other fixes have offline regression coverage
and a Windows ConPTY startup/help/quit check, not live SQL/Entra verification.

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

## IntelliSense: a CTE before an INSERT is out of scope

In `WITH c AS (...) INSERT INTO t SELECT c.| FROM c` the statement splitter
(`sqlparse/statement.go`) starts a new statement at INSERT, so the CTE is not
visible: its columns are not offered, and one named like a table resolves to
that table, `SELECT *` expansion included. Found 2026-12-23, not fixed.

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

A standalone Fabric panel, a redesigned common feed/controller API, and broad
renaming/comment/style cleanup belong in a separate PR if justified. This
change keeps Fabric's physical separation and required integration; the
explicitly requested native heading move is presentation-only.

## Activity Monitor: Azure SQL Database empty feeds

Empty charts and missing timestamps were also reported on History and other
Azure SQL Database tabs; the actual collector errors have not been captured.
Those feeds are independent of the MI-only Instance tab. Inactivity is not an
explanation for a missing successful-read time: an empty successful Instance
read still sets its timestamp. Investigate separately from the Refresh refactor.
Capture the collector error from the monitor's fixed header note.

Separately, gosmo's `ServerResourceStats` still accepts every `IsAzure()`
edition before querying the MI-only `sys.server_resource_stats`. The App's
MI-only tab/poller guard avoids that call on Azure SQL Database, but the SDK's
own capability gate remains to be corrected.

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
  repetitions. Do not describe those failing full Windows runs as green.
  A later full run also hit "Access is denied" opening `config.json.lock` in
  `TestWaitersOnAStaleLockTakeTurns`. Three isolated repetitions passed; fileutil
  still matched HEAD. Preserve failing-run logs even when a full retry passes.
  Late-Stop verification reproduced the audit lock timeout and config sharing
  violation again; both passed three isolated repetitions afterwards.
  Config/audit sources and gokit remained unchanged. This is not a resolution
  of either intermittent failure.

  The typed Connect/Profile dropdown pass repeats the ordinary-suite lock
  timeouts in `TestAppendRotationLosesNothing` and
  `TestConcurrentSavesDoNotLoseEachOther`. Neither package depends on the
  changed UI. A retained-baseline overlay reproduces audit starvation in two
  of three repetitions; three isolated baseline config repetitions pass.
  Original full-run and baseline JSON remain in the session evidence.
  No config, audit or gokit implementation was changed; the lock issue is
  still open, not fixed by the dropdown extraction.

  The Connection Profile FormDialog pass repeats the ordinary-suite lock
  timeouts in `TestAppendParallelProcesses` and `TestAppendRotationLosesNothing`.
  The complete TUI package, scoped Profile race and static checks pass. Three
  isolated audit repetitions with the retained pre-Profile overlay pass;
  that control neither reproduces nor resolves the full-suite failure.
  Original full-run and control JSON remain in the session evidence.

  The separately requested Profile live follow-up passes fresh complete App
  and tuikit ordinary/race suites (12,122 and 3,478 tests respectively), with
  serial package execution (`-p 1`, `GOMAXPROCS=2`). The exact binary also
  passes detailed private-config Profile flows and real read-only SQL on
  SqlServer. No config, audit or lock implementation changed. The earlier
  failures remain preserved; this passing run does not resolve intermittency.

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

## Norton theme: unfocused grid selection text (deferred)

Norton Commander draws the unfocused panel's cursor-bar text BrightCyan
(#55FFFF); goSSMS Norton draws it White. tuikit `StyleGridInactiveSelected`
takes its text from the shared `TextHighlight`, which the plan view also uses,
so a value change alone would recolour it. The fix is a new colour-only field
(e.g. `GridInactiveSelectionText`, `or()` fallback to `TextHighlight`) pinned
to today's value in every built-in palette, BrightCyan in Norton. Its ground
already matches Norton Commander (#0000AA, no bar).

## Classic/Norton themes: deferred cleanups (from the pre-commit audit)

Behaviour is correct; these are simplifications left out to keep the change
small.

- `ButtonDisabledText` and `DialogButtonDisabledText` hold the same colour in
  Classic and Norton and differ only in fallback (`TextDim` vs
  `TextDisabled`); consider one role. tuikit `widgets/button_group.go` inlines
  that fallback instead of calling the `Style*Disabled` helper.
- tuikit `theme/contrast_test.go` `styleFuncs` omits `StyleSplitter` and
  `StylePanelTitle` (new), and also `StyleTitleActive`, `StyleDialogWarning`,
  `StyleDialogHighlight`, `StyleToolCellSelected` and `StyleInputSelected`
  (already missing on HEAD); ARCHITECTURE.md says every helper must be in.
- goSSMS-only flags live in tuikit's palette "Host hints" block
  (`EditorKeywordPlain`, `EditorOperatorWordsAsOperators`,
  `ShowGridItemIcons`, `HideOutputLineNumbers`); a host-side theme extension
  would keep goSSMS policy out of the library.
- `activity_monitor_history.go` `otherWaitColor`/`abs32` work around Classic's
  chart grid colour in code; pinning `ChartGrid` in Classic could replace it.
- `sqledit/highlighter.go`: `isDBCC` repeats `foldedIn`; `orColor` copies
  tuikit's unexported `theme.or`.
- Classic deferred drawing work: hotkey letters, shadows, double frames,
  gradients, menu icon gutter, hovered-item border, completion-popup border,
  red `N` prefix of `N'…'`. Norton: hotkey letters, shadows, double frames.
- Norton drop-down lists draw no frame, so the field's brackets show beside
  the open list (clicks there still close it correctly).
- Classic drop-down list frame (`DropDownListBorder`) is decoration only: a
  click on it closes the list and also reaches the widget drawn underneath
  (the overlay convention). Treating the frame as part of the popup would
  swallow it; low severity, Classic only.
- Classic highlighter: `DBCC`/`sys.` colouring does not carry across a line
  break, and one colour run is emitted per punctuation token (linear, but
  adjacent same-style runs could be merged).
- Details icons: scrolled right in a Details grid whose columns overflow only
  because of icons, switching the icon style to None makes every column fit,
  so `DataGrid` drops the horizontal scrollbar but keeps `scrollCol`; the
  leading columns stay hidden (Left with the grid focused, or Shift+wheel,
  recovers; Home and clicks do not). The same happens on HEAD when the
  terminal or the Details splitter is widened; the grid should clamp
  `scrollCol` to 0 when all columns fit.
- Bold current database: every selection move into another database rebuilds
  the tree (~7 ms at 33k rows); restyling only the two rows would avoid it.
  Database snapshots are not bolded (same as the existing "current" emphasis).
- `QueryPanel.DrawContent` sets the Messages gutter visibility while drawing
  (`HideOutputLineNumbers`), which ui-rules forbids; correct today because the
  gutter width is recomputed every draw.

## Pre-existing bugs found by the theme regression pass (also on HEAD)

- **Batch with a result set then `DBCC CHECKDB` never completes.**
  `SELECT 1; DBCC CHECKDB;` finishes on the server in ~2 s, but the query tab
  stays running until Cancel; `gossms query run` hangs the same way, so the
  cause is below the UI (gosmo result-set loop or the driver's handling of the
  DBCC informational messages). Worth fixing: common admin script.
- Connect dialog at 80x15: the Authentication drop-down list is clipped at the
  bottom; clicking the last visible row (drawn as the dialog border) selects
  the hidden 9th item.
- Connect dialog at 80x12 shows no form fields (not checked on HEAD).
- F1 help says Ctrl+Up/Down resizes the editor, but with the editor focused
  those keys go to the editor (tests require that); fix the help text.
- 100k-row grid: the id column is sized from the first rows, so after Ctrl+End
  it shows `999…`.
- The Delete Table confirmation opens with focus on [Yes]
  (`explorer_object_actions.go`); a destructive default worth reconsidering.
- Help viewer: Home, End, Ctrl+Home and Ctrl+End do nothing.
- Database Properties → Script Changes omits a QUOTED_IDENTIFIER change when
  another option changes too (OK applies it correctly).
- Plan Operator Properties at minimum width shrinks the value column to 0–1
  characters.
- Expanding an Object Explorer database that another session dropped shows
  "Access denied — CONNECT…" instead of saying the database no longer exists.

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

- **V12 — Policy Management never met an evaluation by the server.** The three test
  instances refuse to evaluate on change or schedule (Windows locale, Msg 3991:
  `docs/policy-management.md` § Recorded history), so no enabled policy has
  prevented, logged or run on schedule there. View History has shown only
  rows written through the server's log procedures, in a test. To run, on an
  instance with an ordinary locale: a log-only and a scheduled policy with one
  compliant and one violating database, then View History and SSMS's Log File
  Viewer side by side; and a prevent policy on a throwaway database.

## Toolbar and menu stale-command safety (deferred from P05)

Basic P05 (2026-12-20) added `ToolRow.ShowMenu`, `ToolRow.RunID` and an
optional `ToolCell.ID` that an open More item resolves live. It fixed D1 (an
open More's AM Pause ran after Retry replaced it), D2 (More disabled-reason
notes are live for a cell with an ID; Log Recycle has one), C1-2 (a narrow
menu keeps the label, clips a note and draws a shortcut whole or not at all),
C4-1 (AM `p` and `+`/`-` follow the toolbar's Pause and rate rule) and C2-3
for an open More (XE feed and pause cells carry state IDs). The items below
were found by the larger P05 designs and are not fixed. Line numbers are at
goSSMS `b1a86097` / tuikit `3161c00` (the cited files are unchanged at the P05
bases `164b1e07` / `af64287`). Earlier work is on local branches
`p05-toolbar-menus-verbose` (A1/A2/A3: goSSMS `d243e0b8`, tuikit `e2cbe5f`)
and `p05-toolbar-menus-aprime` (option (a′) slice 1 and part of slice 2:
goSSMS `edd1d0c1`, tuikit `ea701e3`). Analysis is in the plan repository
(gossm-refactorig-plan, folder specs/05-toolbar-menus): the diff analysis, the
(a′) ledger §8-§9 (baseline proofs in §1.1), the verification cycles and
architecture reviews A1-A3.

- Unkeyed More items remain positional (inherited): an in-place replacement
  can lend its Disabled state. Give the cell an ID for live safety.
- Keyboard routes bypass toolbar gates. AM F5 does nothing (C4-2). AM proc
  digits and Pool `v`/`V` (`activity_monitor_input.go:30-37`) skip
  their cell gates. Detail Browser F5 has two branches
  (`detail_browser.go:815-821`, `detail_browser_object_pane.go:523-531`).
  XE F5/F7 (`xevent_viewer_input.go:13-29`), Log F5 and QS F5 call cells by
  index. Picture has 10 `RunCell(index)` keys
  (`picture_panel_input.go:84-102`). Ledger §8.1 B8, §9.1 items 3 and 8.
- Painted versus live dispatch. Header Refresh acts on the live target, not
  the painted one, in AM, Replication and Detail Browser (C5-1, C5-2,
  C5-S1, A3-F1; §9.1 item 3). Footer toggles, Execute, Stop and Properties
  resolve live by a plain key across panels (C6-5, `status_menu.go:65-112`;
  §8.1 B4). A ToolRow press or Enter after a relayout with no paint runs
  another cell (C2-1, C3-1, C3-4, C6-4). An open More rebuilt after a
  relayout can show commands that were never painted (§8.1 B1).
- Async and identity latent defects (proofs in ledger §1.1): C2-2, a Log
  Recycle/File item survives a family switch. C2-3, an XE Stop item runs
  Start after a stop or a feed end, and toggles restart the feed (fixed only
  for an open More item). C3-2, a QS
  Track item pins another query after report completion (`applyResult`).
  C6-3, external log rotation renumbers archives, so staged File and Select
  Files refs name other files. QS has no per-command identity
  (`{conn, db, report}` plus target; §9.1 item 2). PlanView Find arrows,
  Properties and Open Source rely only on `guardAction`
  (`planview/commands.go:78-94`; §8.1 B7, §9.1 item 7).
- Popup lifetime. Retained callbacks (Bulk, Extra, Empty, cascades, More
  refresh) have no per-showing identity after Escape (C6-1; §8.1 N10, §9.1
  item 9). A successor popup (for example Select Files from a File popup
  opened through More) reads the anchor again after a resize (§9.1 item 6).
- Selectors. `ChoiceSelector` open reads `Values` 2,001 times for 2,000
  options and 4,001 times after one `Enabled` pass (C2-4). A per-show cache
  must not show a withdrawn value as enabled (C3-3; §8.1 B9).
  `ChoicePicker.SetBounds` invalidates on zero bounds, so an open Pool popup
  shows only disabled items after a shrink (C5-5, `choice_picker.go:22-27`;
  §8.1 B6).
- Plan Compare caption keeps a leading `;` (`A: statement 2/3 ; SELECT…`;
  C1-4, cosmetic). The verbose branch has
  `TestComparePanelStatementCaptionsDropLeadingSeparators`.
- Ownership moves to tuikit, only if justified: Fabric note and picker
  layout (`fabricdw/controls.go:52-75`), footer slot padding and gate
  forwarding (`status_menu.go:50-62`), Plan Compare label clipping and marks
  (`plan_compare_panel.go:172-181`), Log checklist Select All/Clear rows
  (`log_viewer_files.go:113-120`). §8.1 N13.

Fix one item at a time, each with a regression that fails on the current
base first. Do not restore the A1/A2/A3 publication APIs as a whole.
