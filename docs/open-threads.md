# Open threads

Open work only. Add an item when something is knowingly left undone; close it
by deleting it. Settled answers move to `docs/decisions.md`, not history here.

## Intermittent test failures, cause unknown

None has been diagnosed; a passing rerun is not a fix. Run full suites with
`-json` so a recurrence names its test.

- **`internal/tui` full suite**: one `FAIL` with no named test or assertion.
- **`TestResultsToTextFormatsALargeSetOffTheUIGoroutine`**: timed out waiting
  for text rendering (4.56 s) in a full race run.
- **`TestReviewGenericChildTransientRecovery/16`** (race suite):
  `permanent/replace=true` reported `permanent failure was incorrectly retried`;
  `healthy/replace=false` reported `healthy child lost its warm cache` in 20
  runs of an older baseline. No data-race warning. Decide whether it is a
  fixture timing dependency or a cache defect before changing either.
- **Windows lock timeouts under full-suite load** (isolated and `-p 1` runs
  pass): `TestConcurrentTrackedSavesDoNotLoseEachOther`,
  `TestConcurrentSavesDoNotLoseEachOther`,
  `TestWaitersOnAStaleLockTakeTurns` (once also "Access is denied" opening
  `config.json.lock`), `TestAppendParallelProcesses`,
  `TestAppendRotationLosesNothing`. Do not call such a run green; keep its log.

## Object Explorer: Fabric Users folder delay is unmeasured

Users is now a shared listing (`explorer_listings_users.go`): tree and Details
make one database lookup and one user-list read between them, and a cached
Details result fills the tree without a read. That fixes the double read and
Loading beside a filled Details. It does not explain the delay reported live on
Fabric: measure pool acquisition/login, SQL execution and UI delivery on the
affected connection before changing anything else. Users is a full metadata
read (login/SID joins, mapped objects), not a name-only list.

## Object Explorer Databases: deferred work and unverified lanes

The Databases folder shares one `sys.databases` listing between tree and
Details. Database state is synchronized by node Refresh and by a database's
or snapshot's Details read.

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
- **RECOVERING is not retried.** A selected database that stays RECOVERING
  shows that state until it is reselected or refreshed. The answer is not
  cached, but nothing polls.
- **Remaining per-row reads.** The Always On labels read members once per
  availability group. The dependency-list `backfillRows` reads per row. Both
  predate this work.
- **FILESTREAM size undercount.** The size columns come from
  `sys.master_files`, which does not report FILESTREAM container data the way
  per-database Disk Usage does. Not changed.

Not verified live:

- Managed Instance and Fabric SQL Database. No profile exists for them.
- Synapse dedicated and serverless have never run live. The unit-test fixture
  treats edition 11 without a Synapse host as Fabric DW, so Synapse serverless
  has no unit case either.
- Bring Online and Take Offline from the app menu. The live harness changes
  state with `ALTER DATABASE`.
- Snapshot-node Refresh, databases under System Databases, and a real
  permission denial (a login without CONNECT).

Harness note: listing-read counts come from `sys.dm_exec_query_stats`, which
other sessions' processes also touch. Negative or inflated deltas are noise.
Only repeated `1/1` runs count as evidence.

## Standalone LivePlan: populated verification

The separate LivePlan panel has never been verified populated. Its Activity
Monitor Sessions entry point installs or updates `tempdb.dbo.usp_WhoIsActive`
while resolving the helper (the Install button is not an installation gate), so
a probe of that route is not read-only. Get authorization for that first, or
use a server that already has a current helper.

## Table/Schema summary: Form trial

The shared summary is a Form with `SetAutoLabelWidth(true)`, under user
evaluation. Focused rows are not connected to App clipboard dispatch or a
full-value viewer; clipped values have Form's passive preview (300 characters).
Never copy a neighboring grid on the summary's behalf. Review the display
before adding any library extension. Not accepted live with populated data.

## Policy conditions: no Advanced Edit

The condition editor compares a facet property with a typed or listed value.
SSMS's "..." also takes free text with functions on either side (`Len(@Name)`,
`ExecuteSql(...)`, `DateAdd(...)`). gossms shows such a clause and stores it back,
but cannot write one: gosmo parses the XML, not the text form.

## Principal Details: remaining live verification

- **User, Login, Database Role, Server Role** (nineteen pages): covered offline
  only; no populated production-binary run.
- **Login Details**: restricted metadata visibility, inaccessible databases and
  certificate/key-mapped logins not run live.
- **Server Role Details**: restricted metadata visibility not run live.

## DataGrid/TabGroup: deferred refactoring

XE cursor restoration overlaps DataGrid's keyed refresh, but its mutable
source, keyed columns, collapsed-group fallback and follow-tail policy prevent
a direct substitution. Wait for a concrete behavior-preserving shared
mechanism; do not add another grid or presenter.

## Object Explorer Details: remaining SDK/editor contracts

Open: B02 (lossless partial SQL Copy), B04 (catalog collation/identity), B06
(full-line rendering), I01 (expected owner kind), I12 (trigger mutation-parent
identity). Do not substitute app check-then-write guards for an atomic SDK
identity contract.

- B24 is deferred by user decision: add targeted temporal-history invalidation
  when the SDK exposes the relationship, not broad same-database eviction.
- I12: Enable/Disable checks the parent in the write
  (`Trigger.SetEnabledOn`); Drop/Rename and replacement on the same parent are
  not covered.
- The other fixes in this group have no live SQL/Entra verification.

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

## IntelliSense in DDL: not offered

`sqlparse.DDLAt` knows these places but completion has no names for them: index,
trigger, sequence, synonym, statistic, principal and filegroup names; the schema
of a `DROP SCHEMA`, since the catalog lists only schemas that hold something.
`DROP FUNCTION` and `ALTER FUNCTION` offer table-valued functions, not scalar
ones (`ddlTargetCandidates`). Nor are options inside parentheses (`WITH (...)`, `QUERY_STORE = ON (...)`),
after `ALTER TABLE` and `ALTER INDEX ... SET`, or of `ALTER DATABASE SCOPED
CONFIGURATION SET`.

## IntelliSense: a FROM item after a join's comma is not read

In `FROM a JOIN b ON …, c` the comma offers tables, but `c` never enters scope:
`c.` offers no columns. `sqlparse.parseBranch` and `ParseFromScope` read a list
only right after FROM/JOIN/APPLY; `JoinComma` (`scope.go`) finds the comma.
pgms reads it in its `parseBranch` (`TestFromItemAfterJoin`).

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
renaming/comment/style cleanup belong in a separate PR if justified.

## Activity Monitor: Azure SQL Database empty feeds

Empty charts and missing timestamps were reported on History and other Azure
SQL Database tabs; the collector errors have not been captured.
Those feeds are independent of the MI-only Instance tab, and inactivity does
not explain a missing successful-read time. Capture the collector error from
the monitor's fixed header note.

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
reads, graph tables).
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

- **Starvation past the 10 s cap is possible** (issue #56). The priority marker has no memory, so a waiter that keeps losing the
  race for it on a loaded host fails with "is busy: waited 10s". If it
  recurs, record each failing waiter's marker tries and wins before revisiting
  the ticket queue `docs/decisions.md` declined — that is the user's call.

## Format Document: what is left

Settled design: `docs/decisions.md` § Format Document.

- **Keyword case on a case-sensitive *server* is untried** — see Environment
  (no case-sensitive server collation). Run live in a `Latin1_General_CS_AS`
  *database* only; `sysname` and the CLR types are left alone for want of a CS
  server to check them.

## Connect dialog: Recent Connections cuts the instance name

`matchLabel` cuts the end of the server, so without a profile name
`win10cli\SQL2016` and `win10cli\SQL2017` are both `win10cli\SQ…`. The query
header's `shortAddress` keeps the instance; the History list does not use it.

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

## Classic/Norton themes: deferred cleanups

Behaviour is correct; these are simplifications left out to keep the change
small.

- `ButtonDisabledText` and `DialogButtonDisabledText` hold the same colour in
  Classic and Norton and differ only in fallback (`TextDim` vs
  `TextDisabled`); consider one role.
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
- Bold current database: every selection move into another database rebuilds
  the tree (~7 ms at 33k rows); restyling only the two rows would avoid it.
  Database snapshots are not bolded (same as the existing "current" emphasis).
- `QueryPanel.DrawContent` sets the Messages gutter visibility while drawing
  (`HideOutputLineNumbers`), which ui-rules forbids; correct today because the
  gutter width is recomputed every draw.

## Toolbar and menu stale-command safety

Fix one item at a time, each with a regression that fails first. Background:
the plan repository (gossm-refactorig-plan, specs/05-toolbar-menus; the §
references below are its ledger) and local branches `p05-toolbar-menus-verbose`
and `p05-toolbar-menus-aprime`. Do not restore the A1/A2/A3 publication APIs as
a whole.

- Unkeyed More items remain positional (inherited): an in-place replacement
  can lend its Disabled state. Give the cell an ID for live safety.
- Keys that reach a command other than by cell ID; none skips a gate today.
  Detail Browser F5 has separate branches
  (`detail_browser.go:830-845`, `detail_browser_object_pane.go:532`).
  XE F7 opens the filter prompt directly (its cell has no gate). Log F5 and
  QS F5 call cells by index. Picture has 10 `RunCell(index)` keys
  (`picture_panel_input.go:84-102`). Ledger §8.1 B8, §9.1 items 3 and 8.
- Painted versus live dispatch. Header Refresh acts on the live target, not
  the painted one, in AM, Replication and Detail Browser (C5-1, C5-2,
  C5-S1, A3-F1; §9.1 item 3). Footer toggles, Execute, Stop and Properties
  resolve live by a plain key across panels (C6-5, `status_menu.go:65-112`;
  §8.1 B4). A ToolRow press or Enter after a relayout with no paint can run
  another cell where the cells have no `ToolCell.ID`/`LiveID` (C2-1, C3-1,
  C3-4, C6-4). An open More rebuilt after a
  relayout can show commands that were never painted (§8.1 B1).
- Async and identity latent defects (proofs in ledger §1.1): PlanView Find
  arrows, Properties and Open Source rely only on `guardAction`
  (`planview/commands.go:78-94`; §8.1 B7, §9.1 item 7).
- The Details pane of a log-file leaf (`errorLogFileDetail`) still reads by
  archive number alone, so after an external rotation it shows another file's
  size and entries under the old label. The Log Viewer checks
  `nodeData.LogStamp`; do the same there.
- Popup lifetime. Retained callbacks (Bulk, Extra, Empty, cascades, More
  refresh) have no per-showing identity after Escape (C6-1; §8.1 N10, §9.1
  item 9). A successor popup (for example Select Files from a File popup
  opened through More) reads the anchor again after a resize (§9.1 item 6).
- The plan view's statement bar still shows a leading `;`
  (`planview/planview_draw.go:122`); Plan Compare trims it
  (`statementCaption`).
- Ownership moves to tuikit, only if justified: Fabric note and picker
  layout (`fabricdw/controls.go:52-75`), footer slot padding and gate
  forwarding (`status_menu.go:50-62`), Plan Compare label clipping and marks
  (`plan_compare_panel.go`, `refreshPickerLabels`), Log checklist Select All/Clear rows
  (`log_viewer_files.go:113-120`). §8.1 N13.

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
