# Open threads

Open work only. Add an item when something is knowingly left undone; close it
by deleting it. Settled answers move to `docs/decisions.md`, not history here.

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

## Tree input: inherited clipping behavior

- **Tree double-click targets include clipped wide glyph cells.** TreeView's
  inherited virtual-column hit-test includes the blank cell left when a wide
  icon straddles the horizontal viewport edge. This exists in classic and
  connected layouts. A grapheme-aware hit-test would change existing event
  behavior, explicitly excluded from the current rendering-only work.

## Plan viewer: selection beneath collapsed ancestors

- **Summary and Graph selections do not reveal collapsed Tree ancestors.**
  Collapse the Tree root, select a descendant in Summary, and press Enter:
  Details and Properties show that operator, but the Tree has no selected row.
  Graph selection has the same issue. These routes call `selectNode`, unlike
  search and public `SelectNode`, which call `revealAndSelect`. Reproduced during
  MC review; these call paths are unchanged on `origin/main`, so this is not an
  MC regression. Keep the rendering-only change separate; a follow-up should
  reveal ancestors on these cross-view selections and cover both routes.

## Plan viewer: scroll after growing the viewport

- **A taller Tree viewport can retain an unnecessary scroll offset.** Select
  the last operator with End in a short pane, then grow the pane until the
  whole tree fits. The root can remain hidden above the viewport until further
  navigation. Selection stays correct. Reproduced with real ConPTY resizing in
  MC review; `origin/main` has the same behavior. A follow-up should clamp the
  scroll offset to the new viewport height without changing selection.

## Plan viewer: live column hidden by one operator name

- **A partially clipped operator can hide live figures for every visible row.**
  In a live Tree pane 50 columns wide and three rows high, scroll from `Top`,
  `Nested Loops`, `Nested Loops` to include a depth-3 `Compute Scalar`.
  Recovering two clipped name characters hides the whole live column,
  including figures on the other rows whose names fit. Scrolling back restores
  it; per-operator Details retains the figures. This is introduced by the MC
  visible-row name-fit policy, not inherited from `origin/main`. The user chose
  to retain the current behavior after integrated review; no fix was applied.
  A follow-up should reconsider pane-wide suppression versus clipping names
  while keeping live comparisons visible, and cover the one-row scroll case.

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

Later screenshots (`18:58` versus `19:03`, then `18:54` versus `19:14`)
confirmed a display inconsistency: the popup named the selected source bucket,
but the axis callout named the geometric click time. That case is now fixed:
the callout, popup and Details identify the same source bucket. The physical
click time remains only for pin tracking through redraws, refresh and resize.
The displayed clock is local; the popup's additional UTC row is the same
source instant. No source-value or bucket-selection change was needed.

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
  the documentation alone. To check, with the Fabric contributor: connect,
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
  alias is therefore taken for Fabric. To check, with the Fabric contributor:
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
