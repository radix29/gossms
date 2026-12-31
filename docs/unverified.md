# Unverified

Built, but not run against a live system that could prove it. Not known to be
broken. Delete an item once verified; a bug it finds goes to
`docs/open-threads.md`. **V IDs are permanent, never reused** (commits cite them).

## Availability groups: not verified on WSFC

No WSFC instance exists here, so AUTOMATIC failover mode has never been written
live. General's Apply takes a replica out of AUTOMATIC before making it
asynchronous (`applyAGReplicaModes`): pinned offline, from the documented rule.

## Standalone LivePlan: never verified populated

The Activity Monitor Sessions entry installs/updates
`tempdb.dbo.usp_WhoIsActive` on open, so it is not read-only: get authorization
or use a server with a current helper.

## Principal Details: live verification

- User, Login, Database Role, Server Role (19 pages): offline only.
- Login Details: restricted metadata visibility, inaccessible databases,
  certificate/key-mapped logins.
- Server Role Details: restricted metadata visibility.

## Parallel-blocker live test: no parallel request on 2022

`TestLiveBlockProcShowsAParallelBlocker`, parallel case, passes on 13, 14 and 17
but timed out on a 2022 instance: the blocked reader (`LCK_M_S`) ran DOP 1
despite 8 schedulers and MAXDOP 0. Needs a 2022 instance to diagnose the plan.

## Built-in completion: service prerequisites

- MI update policy is not probed: `AI_GENERATE_EMBEDDINGS` needs
  Always-up-to-date, `AI_GENERATE_CHUNKS` that or 2025. External-model setup,
  permissions and preview rollout are unprobed too.
- AI and BULK argument suggestions never executed against Fabric/Azure. Fabric
  OPENROWSET `DATA_SOURCE` is offered against the docs' limitations: it read a
  Lakehouse-rooted source on daily only (msit/prod untried).

## System procedure groups: unprobed platforms

`completion_system_parameters.go`'s groups were probed live on SQL Server 2022,
Azure SQL Database and Fabric Warehouse only. Managed Instance is taken to run
all but `sqlServerOnlyProcedures` (`sp_detach_db`: MI does not detach), Fabric
SQL database to match Azure SQL Database. Other instance procedures MI may lack
are unprobed. Azure SQL Database refuses `sp_add_trusted_assembly` with Msg
15247 (permission), not 2812: kept instance-only, unproven.

## IntelliSense: unprobed

- `BUCKET_COUNT`, `MEMORY_OPTIMIZED` lists, `NATIVE_COMPILATION`, a procedure's
  `SCHEMABINDING`, `SNAPSHOT` and hash index hints: parsed at most, never
  executed (no memory-optimized filegroup). `OPENROWSET(BULK)` hints likewise.
- `ON ALL SERVER` triggers and events (`LOGON` included) are from the docs;
  Azure is offered SQL Server's `ON DATABASE` events; Fabric module options
  follow the docs.
- Fabric `CORR`, `COVAR`, `COVARP`, `KURTOSIS`, `SKEWNESS`, `MIN_BY`, `MAX_BY`
  are undocumented, taken as aggregates with a `PARTITION BY`-only `OVER`: the
  CLI refuses the Daily profile's entra-interactive login.

## Fabric DW: live verification

Not run on a live warehouse:

- IntelliSense: discovery of `queryinsights` views/columns via
  `sys.all_objects`/`sys.all_columns`, per role.
- IntelliSense FROM-first templates (`WITH … AS (FROM …) FROM … SELECT`,
  `EXISTS (FROM …)`, `UNION (FROM …)`) follow the Microsoft Learn FROM-first
  page; not run live. Nor are Fabric's masks (default, email, random,
  partial; no `datetime()`) or the security predicate snippet.
- Activity Monitor (Query Insights reader, Fabric tab): both source schemas,
  role denial/empty, `datetime2`/`DATE_BUCKET` parameters, `GENERATE_SERIES`
  overlap expansion and scan cost (24 h at 5 min), warehouse identity, late
  arrival/retention, server-side cancellation. Drive open, custom pools,
  refresh/Pause/scale/resize, source failures, close mid-load; then a native
  server regression.
- `current_workspace_capacity` `TOP (1)` and its bar: capacity changes,
  null/empty, read failure.
- Default non-SELECT pool name: Microsoft docs disagree (`NONSELECT` /
  `NON SELECT`); show returned names as is.

## Object ops gate test: kinds not covered

`TestLiveObjectOpsGateMatchesTheServer` has no CLR type (needs an assembly), no
graph table (2017+), and no memory-optimized table (its DDL is refused in a
transaction).

## Object Explorer Databases

Not verified live: Managed Instance, Fabric SQL Database, Synapse (serverless
has no unit case either), Bring Online/Take Offline from the app menu,
snapshot-node Refresh, databases under System Databases, a login without
CONNECT. Harness: `sys.dm_exec_query_stats` read counts are shared with other
sessions; only repeated `1/1` runs are evidence.

## External Data Source folder listing

Whether `xp_fileexist` answers a non-sysadmin: if it answers 0, an empty
Location shows "cannot be listed" and an empty subfolder goes back to the
Location.

Fabric's Files node: production's REST host (`api.`) is untried (daily and msit
ran), as is a workspace or item name with a space or `#` in OPENROWSET.

Lakehouse LOCATION completion: a data source at the GUID root it writes, and
`OPENROWSET(BULK '/Files/…', DATA_SOURCE=…)` through it, ran on daily only
(`TestLiveLakehouseLocation -live-onelake-write`); msit and prod are untried.

## Command line

- Kerberos off Windows never dialled with `go-krb5/krb5` (no KDC); only
  provider registration and options checked.
- Entra methods not run live.
- Unit-tested only: multi-volume grouping, pre-2016-SP2 VLFs, `maint
  index-rebuild --online` → exit 11 (needs Express/Standard).
- Import Data is not offered on a Fabric Warehouse (gosmo's `BulkInsert` never
  ran there); `data import` does not refuse one.

## Progress dialog: not driven live

Failover dialogs (need the cluster) and "Cancelling …" (covered only by
`TestProgressDialogCancelAsksOnceAndStaysOpen`).

## Desktop integration

- Desktop file pickers: the macOS `osascript` scripts are never run, nor zenity
  3 on Linux.
- Linux `.sql` association unverified in a desktop session; under Linuxbrew
  usually invisible (`share` not on `XDG_DATA_DIRS`), as is the launcher.

## Watch on recurrence

- Windows clipboard: one clipboard-manager run hung once (not reproduced;
  probably the probe's own format listener). Suspect this first on a
  frozen-copy report. Paste is not blocked by it.
- `fileutil.WithLock`: starvation past the 10 s cap is possible. Record each
  failing waiter's marker tries/wins before revisiting the ticket queue
  `docs/decisions.md` declined (user's call).

## Verification gaps

- **V2 — Azure Extended Events not run end to end.** Azure SQL Database scoped
  sessions (`xeScope`) are fake-driver only. Blob `event_file` write/watch/read
  with real storage and SAS (MI: only CREATE has run), and the wildcard pattern
  listing rollover blobs.
- **V3 — MI low-privilege XE run unfinished** (t-qmi-01 refuses logins, Msg
  40532). MI answers all 9 granular names via `HAS_PERMS_BY_NAME`, so
  `gate.EventSession*` `Alt`s decide. To run: `xeReadsOnlyByPattern` live (Watch
  Live Data, View Target Data, Merge on `system_health`); Properties read-only;
  Profiler refused; `gossms_w6_alt` (Profiler works, Properties editable);
  `gossms_w6_gran` (Profiler allowed, Delete and Events greyed). Drop from
  t-qmi-01 afterwards: logins `gossms_w6_vss`, `gossms_w6_alt`, `gossms_w6_gran`
  (password `W6-inSecure123!`), session `gossms_test_xe_w6`. Also whether MI
  accepts `MAX_DURATION` (`xevent_session_advanced.go` hides it, gosmo reads
  it); make it one gosmo capability.
- **V4 — MI unverified** (all fake-driver only):
  - Resource Governor: reads, `CREATE RESOURCE POOL`/`ALTER RESOURCE GOVERNOR`;
    add an `edition_gate.go` entry if refused.
  - Database Mail: `sysmail_*` reads, writes, test send.
  - Version sweep of those reads and a tmux live pass (`explorerSupport`).
  - Agent Properties ▸ Alert System: `xp_instance_regread`/
    `sp_set_sqlagent_properties` for the mail profile.
  - `TestLiveKillDatabaseSessionsLockWait`, `TestLiveCatalogCollation`,
    `TestLiveGatedColumnsMatchTheCatalog` (catalog collation also on Azure SQL
    Database `WITH CATALOG_COLLATION`).
  - Details "Max tempdb data" rows show, limits unset.
- **V5 — Edition gates never met a refusal** (all instances Developer). Needs
  Standard/Web/Express: `resourceGovernorSupported`; Database Mail on Express
  (test mail should stay `unsent` to the 30 s timeout); Back Up Compression
  greyed (`SupportsBackupCompression`).
- **V6 — Live Query Statistics never run on Azure.** MI: long query with Live on,
  as `testgo` and without `VIEW SERVER STATE`; Azure SQL Database: `VIEW
  DATABASE STATE` path. Activity Monitor Show Live Execution Plan likewise (MI
  should match 2019+).
- **V8 — Full-Text verified on 17 and 14 only** (cascade and
  `STATISTICAL_SEMANTICS` 17 only; 2016 has no component). Unrun: Azure SQL
  Database, MI, Linux (`mssql-server-fts`). Unknown: `index_version` floor (no
  2019/2022 instance); `FULLTEXTSERVICEPROPERTY`/`sys.fulltext_document_types`
  on Azure SQL Database; whether its `HAS_PERMS_BY_NAME` takes class words for
  23/29/31 (rejection fails the whole database probe).
- **V9 — New Login's Entra form:** run the dialog's `WITH OBJECT_ID` form on MI
  (the bare form works there).
- **V10 — gosmo per-database pools never met Azure SQL Database** (cap 2 idle
  for 1 min, 8 cached, retired on drop/rename; cross-database in
  `InTransaction` refuses). Browse 8+ databases watching
  `sys.dm_exec_sessions`; drop and rename one, expand again.
- **V11 — `--max-rows-affected` on a CS server never run.** With `Sales.dbo.x`
  untriggered and `sales.dbo.x` triggered, `USE Sales; UPDATE dbo.x …; USE
  sales; UPDATE dbo.x …` must be `BLOCKED`.
- **V12 — Policy Management never met a server evaluation** (test instances
  refuse on change/schedule, Msg 3991: `docs/policy-management.md` § Recorded
  history). On an ordinary-locale instance: log-only and scheduled policy with a
  compliant and a violating database, compare View History with SSMS; prevent
  policy on a throwaway database.
- **V13 — Integration Services met one server, 2025.** Create Catalog on 2016
  takes another path (an asymmetric key and login where 2017+ trusts the
  assembly by hash), and no 2016/2017 instance here has SSIS installed. Create,
  deploy and execute on one. Nothing was compared with SSMS side by side.
- **V14 — Follow never met a real recycle.** Every test instance holds as many
  archives as it keeps, so a cycle would delete one; only the unit test shows the
  Log File Viewer reading the new log whole
  (`TestLogViewerFollowReadsARecycledLogWhole`).
