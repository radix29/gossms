# Database and permission rules

Rules for the code between the UI and gosmo — permission gating, emitted T-SQL,
Object Explorer filters, query execution. Each is a bug that shipped.

## Permission gating

- **A DML trigger's toggle, Delete and Rename name the selected parent.** Pass
  the node's captured table/view name to `Trigger.SetEnabledOn`, `DropOn` and
  `RenameOn`, so the write itself checks that parent. Do not look up a
  replacement trigger's parent after gating or confirmation. This is not an
  object-id guard against recreation on the same parent.
- **Every writable Properties page declares the rights its writes need — per
  page, not per dialog.** `withRequires` on the `[]propPage` constructor, or
  `withRequiresOn` when any right is schema- or object-scoped: an object right
  asked without a securable answers for nobody, so `gate.ObjectWriteRights()`
  under plain `withRequires` shows read-only to the one principal who could
  write. The securable for an index, statistic or key is the **table**. (Login
  General = ALTER ANY LOGIN, Server Roles = ALTER ANY SERVER ROLE, Securables =
  CONTROL SERVER — one list per dialog is wrong on two of three.)
  `prop_page_requires_test.go` fails on a page declaring nothing (unless in
  `pagesThatOnlyRead`, for pages with no `apply`), a stale exemption, an
  object-scoped page with no securable, and an unlisted `[]propPage`
  constructor.
- **The banner's check and the menus' gate are one function,
  `gate.RightsAllow` (`internal/tui/gate`) — never a second copy.** The copies
  diverged: the banner knew only server/database scope, so object rights
  showed a false read-only and msdb Agent memberships never fired. Callers
  differ only in how database capabilities are reached (cached on the UI
  goroutine; probing in a page's `load`).
- **Object-scope DENY is asked first and separately** (`gate.ObjectDenial`,
  before the loop): rights in a set are alternatives that only add, but a DENY
  on the object beats all of them. It exempts sysadmin — the probe reads
  through `public`, and a DENY to public never applies to sysadmin. **A DENY on
  one column is asked next**, via gosmo's `DeniedOnAnyColumn` (column rows are
  a separate map): every gated action touches the whole object, so one denied
  column withholds it.
- **Gate on Object Explorer's connection, never on a panel's own dial.** Only
  a `db.RoleExplorer` connection is capability-probed (`newServerConn`); one a
  panel opens from `CloneOpts()` under any other role never is, and an
  unprobed connection fails open. Activity Monitor's Install in master asked
  its tab's dial and was live for every login. Ask the `sc` the panel was
  opened on (same login), as Kill's gate beside it always did.
- **A right set is what the server checks, not the family's usual shape.**
  Don't add `gate.AlterDatabase` "for symmetry": database-scoped credentials
  work under `GRANT CONTROL ON DATABASE` and are refused under `GRANT ALTER`,
  so `gate.DBScopedCredentialRights` is `CONTROL` alone. Probe with a `WITHOUT LOGIN`
  user before writing a set. A *server*-scope permission asked of a database
  via `HAS_PERMS_BY_NAME` returns **NULL, not 0** (`ALTER ANY CREDENTIAL`),
  which gates as `CapabilityUnknown` forever.
- **A schemaless node never falls to `gate.ObjectWriteRights()`** — only ALTER
  ANY SCHEMA is left, which permits no schemaless DROP. Ten families shipped
  so; `TestSchemalessDatabaseOpsAreGated` refuses an eleventh.
- **Fixed-role contents vary by version**: db_ddladmin has ALTER ANY EXTERNAL
  DATA SOURCE / FILE FORMAT on major 17, not 13/14. A right's `role` must
  confer it on every supported major; one version's probe doesn't settle it.
- **`ALTER` on a table, view, procedure, function, sequence or synonym renames
  it and does not drop it** (Msg 3701; the drop needs CONTROL on it or ALTER on
  its schema): Delete asks `objectDropRightGroups` (`gate.ClassOneDropRights`),
  Rename `objectDataRightGroups`. DENY ALTER on the object withholds the rename
  only. A column, key, constraint, index, statistic or trigger is dropped under
  ALTER on its *table*: name the table to the gate, never the trigger.
  `TestLiveObjectOpsGateMatchesTheServer` runs every Delete, Rename, Move and
  Script As against the server; add a new family or right there.
- **ALTER and DROP can take different rights — then they get different
  entries.** A Service Broker queue (majors 13, 14, 17): `ALTER ON
  OBJECT::<queue>` alters but can't drop (Msg 15151; drop needs CONTROL on the
  queue or ALTER on its schema), so `gate.QueueAlterRights` gates Properties and
  `gate.ClassOneDropRights` Delete; Move to Schema is a third set
  (`gate.ClassOneTransferRights`). Probe per verb, not per family.
- **`gate.AlterOnObject` means ALTER *or* CONTROL; `gate.ControlOnObject` means
  CONTROL** (object owner included). gosmo's object block matches `CONTROL`
  alongside the named permission, so the `O:ALTER` map reads 1 for either —
  right for rename/drop, wrong for `ALTER SCHEMA ... TRANSFER`. Gate transfers
  and anything else needing CONTROL on `gate.ControlOnObject`.
- **Probing trap: a transfer or ownership change deletes the object's explicit
  permissions.** A script that grants CONTROL to several users then transfers
  once finds every later grantee refused, which looks like "CONTROL is not
  enough" (a wrong answer on 2026-09-16). Recreate or re-grant between cases.
  A database's own transfer keeps them (13 and 17, 2026-12-28).
- **An owner change is a run's last statement, except a schema's.** A login
  that could alter a database, certificate or key only as its owner is refused
  every later write once it is another's (Msg 5011, 916, 15151), so its page
  sets `propPage.givesAway`, and New Database sets the owner after Options and
  Filegroups. A schema's transfer drops its grants, so its General page stays
  ahead of Permissions. A role's order does not matter: the rename needs ALTER
  ANY ROLE / ANY SERVER ROLE, which owning the role does not give. Probed on 13
  and 17; `TestLiveOwnerChangedLast`.
- **Probing trap: a procedure that reads a visibility-filtered catalog
  succeeds and does the wrong thing.** As msdb db_owner,
  `sysmail_update_account_sp` (even with `@no_credential_change = 1`) and
  `sysmail_delete_account_sp` return cleanly, but `sys.credentials` is empty
  to them, so the account's credential is unlinked or orphaned (W14). A probe
  that checks only "did it error" misses this — check the side effects as sa.
  Likewise the `sysmail_allitems`/`sysmail_event_log` views filter on
  `IS_SRVROLEMEMBER('sysadmin')`: CONTROL SERVER sees only its own rows
  there (gosmo reads the base tables for it instead — `docs/decisions.md`).
- **Probing trap: an empty dependency list is not an answer.**
  `sys.sql_expression_dependencies` and `sys.dm_sql_referencing_entities`
  list no rows at all without VIEW DEFINITION on the *database* — object- or
  schema-level grants show nothing (checked on 17, 2026-11-05). `public` has
  no SELECT on the view (Msg 229); db_datareader does. Check
  `gosmo.Database.HasPermission(ctx, "VIEW DEFINITION")` before believing an
  empty result.
- **Probing trap: CONTROL SERVER is not sysadmin to a procedure that asks.**
  `sp_set_sqlagent_properties` under CONTROL SERVER alone writes the registry,
  then its `sp_sqlagent_notify` checks the role and refuses Msg 14260 — an
  error with the change made. Gate such a write on `gate.Sysadmin`, and check
  the side effect as sa, not only the error. Likewise a registry write on
  Linux (`xp_instance_regwrite`) succeeds and stores nothing; read it back.
- **msdb db_owner is not dbo to a procedure that asks either.** Every
  `sp_syspolicy_*` write calls `sp_syspolicy_check_membership`, which takes
  `PolicyAdministratorRole` or user id 1: msdb db_owner and CONTROL SERVER may
  execute it and are refused Msg 15003 (13, 14, 17). Gate on
  `gate.PolicyWriteRights`, never the Agent or Mail set's shape; the `Enabled`
  setting is `gate.PolicyEnableRights` (`docs/policy-management.md`
  § Permissions).
- **SQL Agent alerts are SQLAgentOperatorRole's, not every Agent role's.**
  msdb grants `sysalerts`, `sysnotifications` and every alert-listing
  procedure to Operator only; jobs, operators (`sp_help_operator`), a job's
  alerts (`sp_get_job_alerts`) and `sysjobs_view` reach SQLAgentUserRole.
  Gate an alert read on `gate.AgentAlertReadRights` and leave the UI out
  (`agentAlertsReadable`: no Alerts folder, a summary or note on the job and
  operator pages), as SSMS does — never an Access denied placeholder.
- **Alert, operator and notification writes are sysadmin's**: the procedures
  check `IS_SRVROLEMEMBER('sysadmin')` themselves (Msg 15003), so neither an msdb
  role, db_owner nor CONTROL SERVER passes. Gate them on `gate.AgentAdminRights`;
  `gate.AgentWriteRights` is for jobs and schedules.
- **msdb's procedures cut a text longer than their parameter and say nothing**,
  and trim names: a job made under a 200-character name exists under 128 of them,
  and the pages after its first do not find it. Every Agent name goes through
  `agentNameValidate` and every other text through `agentTextValidate`. An
  omitted date is not "unchanged" either: `@active_start_date = 0` is today.
- **Move to Schema is not the Rename/Delete set.** `TRANSFER` needs CONTROL on
  the securable; ALTER on the database, db_ddladmin, ALTER ANY SCHEMA and
  ALTER on the source schema all permit drop and are refused the move (Msg
  15151; 13, 14, 17). Two sets, one per class: types and XML schema
  collections (class 6/10) use `securableTransferRights`; every other
  transferable family — table, view, procedure, function, sequence, synonym,
  queue — is a class-1 `sys.objects` row sharing
  `gate.ClassOneTransferRights`. A rule or default needs nothing on itself, only
  ALTER on the target schema, so its item is not gated. **A DENY of ALTER does not withhold the move**
  (CONTROL granted + ALTER denied reads `O:ALTER` 0, `O:CONTROL` 1 and
  transfers; probed 2026-09-17), a DENY of CONTROL does. ALTER-denial tests
  exempt Move to Schema, pointing at
  `TestTheClassOneTransferGateMatchesWhatTheServerAllowed`, which holds the
  live table.
- **"Edition doesn't implement this" is separate from "login may not" —
  `edition_gate.go`.** Same shape (disabled item + note), composed outside the
  permission gate: `gateAzure(gate(item, …), sc)`, edition's note winning. No
  third mechanism. A page-level refusal is a read-only row plus a
  `propsheet.Note`, not a blocked dialog (Azure `CREATE DATABASE` works without
  file/filegroup clauses). The note names the engine edition, never "Azure".
- **Ask the edition through gosmo's `ServerInfo` derivations, never
  `EngineEdition == <constant>`.** `IsAzure` (version gates),
  `IsDatabaseScoped` (no `USE`, msdb or server scope: Azure SQL Database *and*
  SQL database in Fabric), `IsManagedInstance`. Eleven sites compared with
  `EngineAzureSQLDatabase` and all missed Fabric's edition 12 (2026-11-18
  review, E1/E2). All three are nil-safe.
- **Gate a version through `ServerInfo.AtLeast`/`AtLeastBuild`, never by
  comparing `VersionMajor`/`VersionBuild`.** They count nil, an unread
  version and an Azure edition (12 on a Managed Instance) as newest, as
  gosmo's own gates do; the eight hand-written forms they replaced spelled
  that four ways, one missing the unread case. In `internal/tui`,
  `serverAtLeast(sc, v)` is the same with a nil connection counted as newest.
  `TestVersionGatesGoThroughAtLeast` enforces it, including the derived
  `major >= int(gosmo.X)` form (the 2026-11-23 review's B3: nine copies, one
  without the `== 0`, hid Resource Governor's tempdb rows on Managed
  Instance). `serverMajor` (a 0-for-unknown major) is only for a caller that
  consumes the number itself — `compatItemsFor`'s table, the XEvent Advanced
  page's known-on-prem `major >= 17 && !azure` (allow-listed, V3).
- **Gate an edition refusal only when it's compile-time.** `CREATE REMOTE
  SERVICE BINDING` on MI (Msg 41906) aborts the whole batch before anything
  runs, hence `azureRefusedScriptVerbs`. `CREATE`/`ALTER ROUTE` with
  `ADDRESS = 'TRANSPORT'` or a same-instance `MIRROR_ADDRESS` (Msg 41943) is
  runtime — earlier statements have run, and the server's own message is what a
  gate would say anyway. Gate it only if something else in the batch must
  survive. (Both probed on `t-qmi-01`, 2026-09-16/17.)

- **A catalog view lists only what the login holds a permission on — "none"
  can mean "none visible".** `sys.fulltext_catalogs` (and the other securable
  views) hide a catalog the login has no right on, so New Full-Text Index
  first told a login with ALTER on one table that the database had "no
  catalog yet" beside two (W19, driven). Word an empty list as "none visible
  to this login", and name the right that would show one.
- **`ALTER` on the database does not imply `REFERENCES` on what is in it.**
  It reads 0 for REFERENCES on a full-text catalog, stoplist or property list,
  and CREATE FULLTEXT INDEX naming one is refused (Msg 7666) however much
  ALTER the login holds; CONTROL on the database does imply it. Ask the right
  the statement checks on the object it names (`gate.ReferencesOn…`), not the
  wider-looking one.

- **Hidden related metadata must not hide a visible object.** A role or
  schema can be visible while its owner is not, and a foreign key while its
  referenced table is not. Catalog reads keep those rows with nullable outer
  joins; unavailable related names stay blank (or `N/A`), never an invented
  owner or reference.

- **Fabric blocking DMVs need explicit warehouse membership.** Workspace
  Admins see sessions across the workspace, so verifying `DB_NAME()` does not
  filter the snapshot. Both the snapshot and fresh termination lookup require
  `s.database_id=DB_ID()`. Preserve a raw blocker ID that refers outside that
  membership; do not broaden termination scope to retrieve its head.

- **A statement on a whole table, view or TVF clears the same permission's
  column entries**, whoever granted them, with no message (13 and 17,
  2026-12-26): REVOKE all, DENY and GRANT too, except that a plain GRANT
  leaves a column's Grant With Grant. Statements on the schema or database,
  and CONTROL on the object, clear none. One column held WITH GRANT OPTION
  makes a DENY or REVOKE without CASCADE fail (Msg 4611), nothing lost. Any
  code issuing such a statement asks first through `db.ColumnEntriesTaken`; the
  TUI adds the CASCADE itself (`db.CascadeOverColumns`), the CLI wants
  `--cascade`.

- **SSISDB refuses a SQL Server login every change to its contents**, a
  sysadmin's and `sa`'s included (Msg 27123; 2025, 2026-12-30), and
  `get_project` (Export) with them. Reads, creating the catalog and dropping it
  work under either kind. So the login's kind is asked first
  (`IntegrationServices().Access`, `SQLLogin`): menus withhold through
  `ssisItem`, property pages through `ssisRefusal`. From Linux a Windows login
  is SQL Server Authentication with a `DOMAIN\user` name (NTLM).
- **SSISDB's rights are its own**, not `HAS_PERMS_BY_NAME`'s: held per folder,
  project and environment, all held by `ssis_admin` and sysadmin. A page asks
  `Rights` on its object; a menu command is left to the server, whose refusal
  reads the same for a missing object and a missing right.

## T-SQL and filters

- **Quote names with gosmo's helpers, never `"[" + x + "]"` or
  `strings.Trim(x, "[]")`.** `gosmo.QuoteName` always; `QuoteNameIfNeeded`
  for text a person reads (completion) — a bare `User` column is the USER
  function and returns `dbo` in every row; `UnquoteName` for a name the server
  hands back quoted (`[a]]b]`). `internal/showplan` stays driver-free, so it
  imports the stdlib-only `github.com/radix29/gosmo/tsql` (`tsql.QuoteName`,
  `tsql.UnquoteName`), never the gosmo root package. The rule: `tsql.*` only
  in a leaf package that doesn't otherwise import gosmo, or for a helper gosmo
  doesn't forward (`tsql.CommentSafe`); everywhere else the `gosmo.*` form.
- **A typed secret never reaches Script Changes in clear — gosmo redacts it.**
  Pass the real password, secret or key source to gosmo on both Apply and
  Script; under `gosmo.WithScript` its exec chokepoint captures
  `gosmo.PasswordPlaceholder` (and `SecretPlaceholder`, `KeySourcePlaceholder`,
  `IdentityValuePlaceholder`) in its place. Never add a gossms-side
  substitution: the 2026-10 one covered only the dialogs that remembered to
  call it, and New Login and Login Properties scripted passwords in clear. A
  secret in T-SQL gossms writes itself (not through gosmo) needs the same
  placeholder, by hand.
- **Compare SQL Server names under the scope's collation, never with
  `strings.EqualFold`.** `gosmo.SameName` (or `nameSet`/`nameMap` in the TUI)
  under the server's collation for databases, logins, server roles and
  availability groups; the database's catalog collation (`databaseCollation`
  in the TUI, `catalogCollation` in the CLI) for schemas, objects, users and
  everything else that lives in it; msdb's for Agent. On a `_CS_` server
  `DATABASE::sales` is not `Sales` — a case-blind check let a database-scoped
  GRANT pass and land on the connection's database (review 2026-11-23 B4).
  `EqualFold` stays only for names case-insensitive by definition: system
  type names, XEvent package/object names, host and DNS names, gossms profile
  names. A lookup that falls back to a case-blind match only when the exact
  one misses and only when it is unique (the CLI's `matchName`) is a
  convenience over catalog spelling, not a comparison, and may keep it.
  In `internal/cli/cmd`, `TestCLIComparesNamesUnderCollation` fails on any
  `EqualFold` outside its allowlist, each entry with its reason;
  `TestSafetyComparesNoNamesCaseBlind` does the same in `internal/cli/safety`,
  which has no collation, so it reports spellings exactly and leaves the
  comparison to its caller, or refuses (review 2026-12-03 second pass, C1).
- **Never give a procedure installed outside `master` an `sp_` prefix** — `sp_`
  falls back to `master`: `CREATE OR ALTER dbo.sp_x` in tempdb fails "Invalid
  object name", and `DROP PROCEDURE IF EXISTS dbo.sp_x` in tempdb **deleted
  master's copy**, live. `internal/activity/block.go`: `sp_block` in master,
  `usp_block` in tempdb, every `EXEC` names its database.
- **An Object Explorer filter applies twice — tree and Detail Browser.** Tree:
  `filterChildren` in `fetchChildren`. Pane loaders (`detail_browser_*.go`) use
  `filterObjects` on the gosmo collection *before* building rows — a
  progressive loader backfills by index, so filtering rows later misaligns
  counts and sizes. **Both also push the filter into the gosmo
  listing, which takes an `ObjectFilter` — an optimisation, never the meaning.**
  `filterChildren`/`filterObjects` stay authoritative, so `nodeFilter.pushdown`
  either reproduces their comparison exactly (trimmed like `matchText`, whole
  days like `matchDate`) or refuses (`serverFilter` then reads the whole
  folder). gosmo's clause builder keeps `LOWER(col) LIKE LOWER(@p)` (bare LIKE
  follows a case-sensitive collation) and `likeEscape` + `ESCAPE` (`%`, `_`,
  `[` are legal in identifiers — `pct_1` would match `pct1100`). Text
  matching on the client *is* `gosmo.MatchText`, the clause's Go twin, never
  a local comparison: `=`/`<>` pad trailing spaces and `LIKE` does not, and a
  byte compare hid `[Orders ]` from both Equals and Not Equals `Orders`.
- **Keep statistics folders catalog-only.** Fabric's catalog returns creation
  flags and `STATS_DATE`, but NULL counts. Show those flags instead of issuing
  a DBCC header read per statistic just for presentation; load a header only
  for the selected statistic. SQL Server counts already come from its listing.
- **`sys.database_audit_specification_details.class_desc` isn't the ADD
  keyword.** Object rows say `OBJECT_OR_COLUMN`, which `ADD (SELECT ON
  OBJECT_OR_COLUMN::x BY y)` rejects and a `WHEN 'OBJECT'` arm never matches.
  gosmo translates out (`database_audit_specification.go`) and accepts it as
  `OBJECT` in. Found live on major 17 with unit tests green.
- **SQL Server ends a `--` comment at CR as well as LF; every lexer and every
  comment writer must too.** A lone `\r` hid an INSERT from the CLI safety
  classifier (`sqltext.lineComment`, gosmo `tsql.Spans`) and let an object
  name inject T-SQL into a Generate Scripts warning comment (2026-11-10, 17).
  Write any name or message into a comment through `tsql.CommentSafe`.
- **A name that becomes part of a server file name goes through
  `gosmo.FileNameSafe`, then `gosmo.JoinServerPath`.** A database or snapshot
  name may hold `\ / : * ? " < > |`. On Windows a `:` does not fail: BACKUP
  and CREATE DATABASE … AS SNAPSHOT succeeded, writing the file into an NTFS
  stream of a 0-byte file that `dir` shows empty, and DROP left that file
  behind (17, 2026-11-27). Back Up, Restore's tail log and standby file, the
  CLI's backup default and gosmo's sparse files all do this now.

- **A statement the server ignores answers with a warning, which only
  `gosmo.WithMessages` delivers** — a nil error is not "it happened". Apply and
  the New dialogs report the numbers in `serverWarnings`
  (`internal/tui/server_warnings.go`); a write anywhere else still drops them. `ALTER FULLTEXT INDEX
  … STOP POPULATION` under AUTO/MANUAL tracking and `START … POPULATION`
  while one runs both return cleanly and do nothing (17, 2026-10-07); so does
  START FULL/INCREMENTAL under AUTO tracking, where the "running" population
  is a permanent AUTO row in `sys.dm_fts_index_population` that the
  `TableFulltextPopulateStatus` idle check cannot see (14 and 17, 2026-10-08
  — W18's tests were green and the drive used a MANUAL table). Read the
  state first and refuse what the server would ignore
  (`fulltext_index_ops.go`), or compare a stamp before and after.
- **Some severity-16 errors end the batch — check before relying on "the rest
  still runs".** A failed `sp_configure` (Msg 15392, 15123) lets the batch go
  on; a refused `RECONFIGURE` (Msg 5807) ends it, so a cleanup step after it
  never ran and `show advanced options` was left on (13, 2026-10-29). Prove it
  with a `PRINT` after the statement; put cleanup in a `CATCH` that
  `THROW`s, as gosmo's `ApplyConfiguration` now does. Once a value runs
  outside the recommended range, every plain `RECONFIGURE` on that server is
  refused, even one undoing it.

## Query execution

- **Never call `rows.Next()` speculatively in `internal/query/executor.go`'s
  `sqlexp.ReturnMessage` loop** — one extra `Next()` on an exhausted set
  consumes the message `retmsg.Message(ctx)` waits for: empty grid, no error,
  no Messages tab. Drain only after abandoning a set mid-scan (`scanNext`'s
  bool). Only a live query catches it.
- **A set cut at Max fetch rows is cancelled, not drained** (`cancelBatch`):
  `rows.Close()` sends an attention and waits for its confirmation, keeping the
  session. Nothing after it runs: not the batch's later statements, nor later
  GO batches (`runScript` stops on `res.cut`).
- **A query window's SQL runs on its `query.Session`, never a pool.** A pooled
  `*sql.Conn` is reset on next checkout (temp tables, SET options, open
  transaction gone) and the pool reuses the latest-returned connection — the
  user's own (BUG-1: `#t` vanished between F5s, `COMMIT` failed Msg 3902).
  Ending a session discards its connection (`Session.Close`), never pools it.
