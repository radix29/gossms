# Open threads

Open work only, kept terse: what is open and what is needed to act on it.
Close an item by deleting it. Settled answers move to `docs/decisions.md`.

## Intermittent test failures, cause unknown

None diagnosed; a passing rerun is not a fix. Run full suites with `-json`.

- `internal/tui` full suite: one `FAIL` with no named test or assertion.
- `TestReviewGenericChildTransientRecovery/16` (race): `permanent/replace=true`
  "permanent failure was incorrectly retried"; also seen as
  `healthy/replace=false` "healthy child lost its warm cache". No race warning;
  a recurrence prints rows and reads. Fixture timing or cache defect is
  undecided.
- Windows lock timeouts under full-suite load (isolated and `-p 1` pass):
  `TestConcurrentTrackedSavesDoNotLoseEachOther`,
  `TestConcurrentSavesDoNotLoseEachOther`,
  `TestWaitersOnAStaleLockTakeTurns` (once "Access is denied" on
  `config.json.lock`), `TestAppendParallelProcesses`,
  `TestAppendRotationLosesNothing`. Not green; keep the log.
- `TestExportPolicyWritesTheFile` (full suite, Windows): `readPolicyFile`
  failed with `open <path>` right after `os.Stat` saw the file; 3 isolated
  reruns pass.

## Availability groups: not verified on WSFC

No WSFC instance exists here. Suspected, unconfirmed: General's Apply writes a
replica's availability mode before its failover mode (`applyAGReplicaEdits`), so
going from synchronous/automatic to asynchronous/manual in one Apply should be
refused, since asynchronous commit does not allow automatic failover.

## `monitor deadlocks`: truncated ring_buffer

`deadlock.Read` reports a truncated `ring_buffer` and the Deadlocks viewer says
so; the CLI ignores it, so the oldest deadlocks can be missing without a
warning. Only a `system_health` without its event_file is affected.

## Object Explorer: Fabric Users folder delay

Reported live, unexplained. Measure pool acquisition/login, SQL execution and UI
delivery on that connection first. Users is a full metadata read, not a name
list.

## Object Explorer Databases

Deferred:

- System Databases and Database Snapshots are not shared listings.
- RECOVERING is not retried until reselect or refresh.
- Per-row reads remain: AG labels (members per group), dependency-list
  `backfillRows`.
- Size columns (`sys.master_files`) undercount FILESTREAM data.

Not verified live: Managed Instance, Fabric SQL Database, Synapse (serverless
has no unit case either), Bring Online/Take Offline from the app menu,
snapshot-node Refresh, databases under System Databases, a login without
CONNECT.

Harness: `sys.dm_exec_query_stats` read counts are shared with other sessions;
only repeated `1/1` runs are evidence.

## Standalone LivePlan: never verified populated

The Activity Monitor Sessions entry installs/updates
`tempdb.dbo.usp_WhoIsActive` on open, so it is not read-only: get authorization
or use a server with a current helper.

## Table/Schema summary: Form trial

Under user evaluation, not accepted live with data. Focused rows have no
clipboard dispatch or full-value viewer (Form's 300-character preview only).
Never copy a neighboring grid on its behalf. Review before extending tuikit.

## Policy conditions: no Advanced Edit

Function clauses (`Len(@Name)`, `ExecuteSql(...)`, `DateAdd(...)`) are shown and
stored back but cannot be written: gosmo parses the XML, not the text form.

## Principal Details: live verification

- User, Login, Database Role, Server Role (19 pages): offline only.
- Login Details: restricted metadata visibility, inaccessible databases,
  certificate/key-mapped logins.
- Server Role Details: restricted metadata visibility.

## DataGrid/TabGroup: deferred refactoring

XE cursor restoration overlaps DataGrid keyed refresh, but its mutable source,
keyed columns, collapsed-group fallback and follow-tail block substitution. Wait
for a shared mechanism; no second grid or presenter.

## Object Explorer Details: SDK/editor contracts

Open: B02 (lossless partial SQL Copy), B04 (catalog collation/identity), B06
(full-line rendering), I01 (expected owner kind), I12 (trigger mutation-parent
identity). No app check-then-write substitute for an atomic SDK identity
contract.

- B24, deferred by user: targeted temporal-history invalidation once the SDK
  exposes the relationship.
- I12: Enable/Disable, Drop and Rename check the parent
  (`Trigger.SetEnabledOn`/`DropOn`/`RenameOn`). Open: replacement on the same
  parent, and a natively compiled trigger's Drop/Rename, which checks just before
  the write because the server refuses both in a transaction.

## External Data Source folder listing: deferred

Lists a credentialless local Location on the SQL Server host and, from the
client, an Azure Storage Location (ADLS Gen2/OneLake DFS: abfss, adls, abs,
wasbs, https dfs/blob; Azure's own hosts only, as the user's token goes there)
as the connection's Entra user, anonymously without one or when the storage
refuses that user. Query on a storage file is offered on
Fabric DW only (verified there); elsewhere no form is verified. An interactive
(MFA, device code) identity lists only while its sign-in is cached: after Clear
sign-ins it lists anonymously, never starting a sign-in. A storage token that
needs one (consent, Conditional Access) fails and lists anonymously too: only
a connection's login opens the browser or shows a device code.
Deferred: a non-HNS (flat) Blob account (DFS refuses it; needs `azblob`
hierarchy listing), s3://, UNC paths, a credential the login cannot see
(looks like none). An ALTER of the Location while in a subfolder lists the
new Location on refresh. The DMF lists
a missing path or a file as an empty folder, so an empty listing asks
`xp_fileexist` (verified on 2022 as sysadmin). A subfolder found missing
(`xp_fileexist` 0, or a storage 404) lists the Location; any other failure
shows "The content cannot be listed" (storage: with its status) above the
properties. An unreadable folder still lists empty, and whether `xp_fileexist`
answers a non-sysadmin is not verified: if it answers 0, an empty Location shows
"cannot be listed" and an empty subfolder goes back to the Location.
Minor, not fixed: a SQL Server on Linux given a Windows-style Location
(`C:\data`) shows its properties, not a listing; an ALTER that only changes the
Location's letter case returns to the Location (paths compare case-sensitively);
a pre-2017 non-sysadmin (`xp_dirtree`) sees an empty listing, not a permission
message, until its role is known. A file with no extension offers no Query.
A storage file name with `*` offers no Query: Fabric reads `*` in the `BULK`
path as a wildcard (it would read other files too), and no escape is known.
A storage subfolder that 404s and then a slow Location re-list can spend the
whole detail budget, leaving the properties fallback a timeout error.
A storage folder is listed whole, every page, within half of
`childFetchTimeout` (15 s): one with tens of thousands of entries times out
and shows "cannot be listed: timed out" instead of a first page.
A OneLake Location lists and drills fine (the client token reads it), but on
the Msit Fabric DW every OneLake OPENROWSET fails server-side with Msg 13840
("Access token couldn't be fetched … unsupported URL"): the generated Query,
a hand-written full https/abfss/blob URL, a wildcard and a Lakehouse `Files`
path alike, while an ADLS Location's Query runs. A server/tenant limit, not a
query-shape bug; the Query item is still offered for OneLake files.
A Location naming one file (`…/multi/a.b.c.csv`), which Fabric DW accepts,
lists that file, but its Query (`BULK N'a.b.c.csv'` + DATA_SOURCE) reads
`…/a.b.c.csv/a.b.c.csv` and fails; no relative path reads it ('' is refused,
'/' and '.' hang past 60 s), only the full URL without DATA_SOURCE. A user
error Fabric allows; left as is.

## Value tree (Show Value on JSON/XML): deferred

- tuikit's copy-only `core.ClipboardTarget` method set (`Cut`/`Paste`/
  `SelectAll`/`Can*` returning false) is repeated in 5 places:
  `PropertiesDialog`, `propsheet.StaticRow`, `controls.treeCopyTarget`,
  `DeviceCodeDialog`, `planview.operatorPage`. An embeddable `core.CopyOnly`
  would remove them.
- Not driven in a real terminal (no tmux here): verified through the App's
  Show Value path on a test screen against SqlServer/HealthClinic and Fabric
  Daily/TextDW. The tree's own frame inside the dialog frame is unjudged by eye.
  `TestLiveValueTree` (`livedb`, its own `health.HealthLogs` fixture) drives it.
- A top-level FOR JSON / FOR XML result keeps the server's ~2,033-character
  chunk rows everywhere (grid, text, export, CLI), as SSMS does; only the query
  panel's Show Value joins them (`query.ForClauseValue`). A set cut at Max fetch
  rows joins a fragment: cut FOR JSON opens as text ("Not valid JSON"); cut FOR
  XML does too unless the cut falls between elements (then a shorter tree) or
  the value is plain text from an empty-named PATH — neither says it was cut.
- A character outside the BMP (an emoji) split by a chunk break comes back as
  two U+FFFD in the joined value: go-mssqldb decodes each row's UTF-16 on its
  own (`ucs22str`), so the halves are lost before `ForClauseValue` joins them.
  Fixing it needs the rows' raw bytes from the driver.
- Dialog vertical spacing, to consider for every dialog (shared, so not changed
  for the value tree alone): `ModalDialog` keeps an empty row above the buttons
  (the separator row, blank where no separator is drawn) and one below them
  (`ButtonRowY = Y+H-3`). `TreeDialog` also pads a small tree with empty rows up
  to `treeDialogMinH = 12`. A compact tree dialog showed all three gaps.

## Parallel-blocker live test gets no parallel request

`TestLiveBlockProcShowsAParallelBlocker`, parallel case, times out on the 2022
instance: the blocked reader (`LCK_M_S`) runs DOP 1 despite 8 schedulers and
MAXDOP 0; prebuilt statistics did not help. Diagnose the plan. The assertion is
never reached, so parallel-worker coverage is unproven.

## Built-in completion: service prerequisites

- MI update policy is not probed: `AI_GENERATE_EMBEDDINGS` needs
  Always-up-to-date, `AI_GENERATE_CHUNKS` that or 2025. External-model setup,
  permissions and preview rollout are unprobed too.
- AI and BULK argument suggestions never executed against Fabric/Azure. Fabric
  OPENROWSET `DATA_SOURCE` is omitted per the docs' limitations.

## System procedure groups: unprobed platforms

`completion_system_parameters.go`'s groups were probed live on SQL Server 2022,
Azure SQL Database and Fabric Warehouse only. Managed Instance is taken to run
all but `sqlServerOnlyProcedures` (`sp_detach_db`: MI does not detach), Fabric
SQL database to match Azure SQL Database. Other instance procedures MI may lack
are unprobed. Azure SQL Database refuses `sp_add_trusted_assembly` with Msg
15247 (permission), not 2812: kept instance-only, unproven.

## IntelliSense in DDL: not offered

- Options of XML, spatial, full-text, JSON and vector indexes, of a FileTable
  and Stretch, and names inside an option list (`HISTORY_TABLE =`, `MOVE TO`).
- `BUCKET_COUNT` and `MEMORY_OPTIMIZED` lists parsed on the servers but never
  executed: no test database has a memory-optimized filegroup.
- `expr AT |` offers the object list (an alias reading), not `TIME ZONE`.
- `OUTPUT Cust|` in an UPDATE without FROM offers the target table as a table
  reference; only `inserted`/`deleted` qualify there.
- The DML splitter sees no `;`: `optionsWith` (statistics, BACKUP/RESTORE,
  module headers) reads a WITH followed by an option word as options, so a CTE
  named `NAME`, `FILE` or the like right after such a statement in the same
  batch is not split there.
- Typing `.` with the popup open does not commit the selection (SSMS does):
  `FROM sa.` keeps `sa`. Only Tab/Enter commit; a tuikit commit-character
  feature.

## Fabric DW: live verification

No live warehouse has been used.

- IntelliSense: discovery of `queryinsights` views/columns via
  `sys.all_objects`/`sys.all_columns`, per role.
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

## Activity Monitor: Azure SQL Database empty feeds

Reported empty charts and missing timestamps on History and other tabs (not the
MI-only Instance tab; idleness does not explain it). Capture the collector error
from the monitor's header note.

## Object ops gate test: kinds not covered

`TestLiveObjectOpsGateMatchesTheServer` has no CLR type (needs an assembly), no
graph table (2017+), and no memory-optimized table (its DDL is refused in a
transaction).

## Version support

Target: SQL Server 2016 SP1+ (`CREATE OR ALTER` in `procedure.go`,
`scripter_module.go`, `internal/activity/proc.go`). Live on-prem majors: 13
(`win10cli\SQL2016` SP3), 14 (`win10cli\SQL2017`), 17. 15/16 cannot run here:
argued from docs, pinned by tests. MI: `docs/decisions.md` § Azure SQL Managed
Instance.

Run `TestLiveVersionSweep` (`~/go/gosmo/live_versionsweep_test.go`) on the
oldest instance after any query change; `go test ./...` will not catch a missing
column. Expected refusals: all on-prem refuse the 7 Azure-only reads; 13 also
refuses six 2017+ reads with `ErrUnsupportedVersion`. Compare failures, not call
totals, and check the `call` labels were reached. Per-column gates:
`~/go/gosmo/OPEN-THREADS.md` § Version support.

## Environment: what the instances can and cannot do

- win10cli cannot be an AG replica (no HADR/clustering); don't add it to AAG1.
  It can host endpoints, certificates, principals and grants, so Add Replica's
  Connect can read a real endpoint there.
- win10cli is deliberately ubusql1's mirroring peer (certificates, login/user,
  endpoint `AGEP` on 5022, matching `win10cli_*` objects on ubusql1). Leave it.
- `xp_cmdshell`: on on win10cli, impossible on ubusql1/2 (Msg 15392; use ssh).
  Linux still lists it, so `xpCmdshellRow` tests `ServerInfo.Platform`.
- Live AG test teardown (and pre-create) runs `DROP AVAILABILITY GROUP`, so
  `-liveag-create-name` drops groups; it refuses any cluster type but NONE.
- `TestLiveAvailabilityGroupOperations` skips Drop and RemoveReplica on AAG1.
- No instance has a case-sensitive server collation. To run on one (all pinned
  offline):
  - Login-database retarget (`connection_retarget.go`): connect with
    `Database: "sales"` beside `Sales`, drop `Sales`, `InitialDatabase` stays
    `sales`.
  - Format Document keyword case (run live only in a CS database).
  - V11.
  - `Database.BackupRefusal` on a `DatabaseRef`: differential/log backups of
    user databases `TempDB` and `Master` go through.
  - CLI, connected to `sales`: `security grant CONNECT --on DATABASE::Sales` is
    refused; `db drop Sales` is not refused as current nor blocked by an AG
    holding `sales`.
  - CLI, `Sales` and `sales` backed up: `maint backup-history sales --last`
    reports `sales`; `--all` lists `TempDB`; `maint restore MASTER --from …
    --dry-run` is not refused as master; `restore Sales` while in `sales` is not
    refused; `restore sales --with-move` onto a `Sales` file is refused;
    `restore sales --verify-only` of a `Sales` set warns.
- SQL database in Fabric (EngineEdition 12) never connected; gosmo treats it as
  Azure and `IsDatabaseScoped` from docs alone. Ask Jovan Popovic (Fabric DW
  author). Connect, run `TestLiveVersionSweep`, walk Object Explorer
  (`docs/decisions.md` § By design, Explorer), then check `gossms maint
  index-rebuild --online`, the no-`--index` form with and without
  `--reorganize`, and OE Rebuild All Indexes (table, indexed view). If Fabric
  accepts `ALTER INDEX ALL`, drop the per-index expansion.
- Fabric Warehouse vs Synapse serverless is told apart by hostname
  (`detectFabricDW`), so an aliased Synapse pool reads as Fabric. With Jovan
  Popovic: confirm EngineEdition 11 and compare `DATABASEPROPERTYEX(DB_NAME(),
  'Edition')` and `@@VERSION`; if they differ, test those and keep the hostname
  as fallback.

## Windows clipboard

One clipboard-manager run hung once (not reproduced; probably the probe's own
format listener). Suspect this first on a frozen-copy report. Paste is not
blocked by it.

## File lock (`fileutil.WithLock`)

Starvation past the 10 s cap is possible (#56). On recurrence, record each
failing waiter's marker tries/wins before revisiting the ticket queue
`docs/decisions.md` declined (user's call).

## Import Data and Export Data: left out

- Import into a new table (needs types guessed from the values) and pgms's Copy
  Table To (rows to another table, database or server): left out of the first
  version by the author, 2026-12-28.
- Import Data is not offered on a Fabric Warehouse: gosmo's `BulkInsert` was
  never run there. `data import` does not refuse one.
- A TRUNCATE cannot share the bulk load's transaction (`BulkInsert` refuses one),
  so a load the server refuses after it leaves the table empty.

## Command line

- Kerberos off Windows never dialled with `go-krb5/krb5` (no KDC); only
  provider registration and options checked.
- Entra methods not run live.
- Bulk load cannot send a character outside the database code page to a varchar
  column whose code page has it; gosmo refuses it by name. Blocked on
  go-mssqldb (`makeDecl` in `bulkcopy.go` writes no COLLATE); needs an upstream
  PR.
- Unit-tested only: multi-volume grouping, pre-2016-SP2 VLFs, `maint
  index-rebuild --online` → exit 11 (needs Express/Standard).

## Packaging: .sql file association

- macOS has none: needs a launcher `goSSMS.app` (`CFBundleDocumentTypes`,
  `UTImportedTypeDeclarations`) that runs `gossms <file>` in a terminal, a
  Homebrew Cask, Developer ID signing and notarization.
- Linux association unverified in a desktop session; under Linuxbrew usually
  invisible (`share` not on `XDG_DATA_DIRS`), as is the launcher.

## go-mssqldb: CLR user-defined type columns

v1.12.0 panics in `ColumnTypeLength` for UDTs other than
hierarchyid/geometry/geography; `gosmo.ColumnTypes` recovers it as
`ErrUnsupported`. Bump once microsoft/go-mssqldb#364 ships; keep the recover.

## Classic/Norton themes: deferred cleanups

Behaviour is correct.

- Merge `ButtonDisabledText` and `DialogButtonDisabledText` (differ only in
  fallback).
- Move goSSMS-only "Host hints" palette flags (`EditorKeywordPlain`,
  `EditorOperatorWordsAsOperators`, `ShowGridItemIcons`,
  `HideOutputLineNumbers`) out of tuikit into a host-side theme extension.
- `otherWaitColor`/`abs32` (`activity_monitor_history.go`) exist only because
  Classic's `ChartGrid` (#008200, SSMS's own) is too close to the CPU green.
  Removing them changes a colour on screen or needs a palette role: user's call.
- Classic not drawn: hotkey letters, shadows, double frames, gradients, menu
  icon gutter, hovered-item border, completion-popup border, red `N` of `N'…'`.
  Norton: hotkey letters, shadows, double frames.
- Norton drop-down lists have no frame, so field brackets show beside them.
- Classic highlighter: one run per punctuation token.
- Bold current database rebuilds the tree per database change (~7 ms at 33k
  rows). Snapshots are not bolded.

## Toolbar and menu stale-command safety

Fix one at a time, each with a failing regression first.

- Unkeyed More items are positional, so an in-place replacement can lend its
  Disabled state. Give cells an ID if a row starts replacing them in place.
- Painted vs live dispatch: Header Refresh (AM, Replication, Detail Browser)
  acts on the live target; footer toggles, Execute, Stop, Properties resolve
  live (`status_menu.go`); after an unpainted relayout, ToolRow press/Enter
  without `ToolCell.ID`/`LiveID` can run another cell, and a rebuilt More can
  show unpainted commands.
- Popup lifetime: retained callbacks (Bulk, Extra, Empty, cascades, More
  refresh) lack per-showing identity after Escape; a successor popup re-reads
  the anchor after resize.
- Move to tuikit only if justified: `fabricdw/controls.go` note/picker layout,
  `status_menu.go` footer slot padding/gates, `plan_compare_panel.go`
  `refreshPickerLabels`, `log_viewer_files.go` Select All/Clear rows.

## Progress dialog: not driven live

Failover dialogs (need the cluster) and "Cancelling …" (covered only by
`TestProgressDialogCancelAsksOnceAndStaysOpen`).

## Desktop file pickers: gaps

Local file prompts (`App.chooseSaveFile` and siblings, over tuikit's
`ShowNative*`): the macOS `osascript` scripts are never run, nor zenity 3 on
Linux. On macOS and
Linux a desktop picker left open survives goSSMS's exit (Windows closes it ~2 s
after).

## Fix order

Outstanding work by priority. **IDs are permanent, never reused** (commits cite
them). Maintained on request only; delete an item when fixed.

### Verification gaps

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
