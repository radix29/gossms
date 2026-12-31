# Decisions

Settled decisions and deliberate exclusions: do not re-raise. Work knowingly
left undone is in `docs/open-threads.md`, unrun checks in `docs/unverified.md`.

## Azure SQL Managed Instance

Supported. Live gaps: `docs/unverified.md` V2–V6, V8, V9.

- **MI reports `ProductVersion` `12.0.2000.8`** on engine 18.0, so
  `VersionMajor` isn't a feature level on Azure. Version gates use
  `ServerInfo.AtLeast` (Azure counts as newest, `docs/db-rules.md`); edition
  refusals gate on `EngineEdition` (`internal/tui/edition_gate.go`, the
  counterpart of `internal/tui/gate/gate.go`).
- **Database Properties > Resource Governance is read-only, Azure-only** (values
  change only by resizing). Pairs `sys.dm_db_resource_stats` with
  `sys.dm_user_db_resource_governance` (the limit). Missing rights (Msg 262 or
  zero rows) become a note (`pageDatabaseResourceGovernance`).
- **`WITH INIT` is hardcoded on a URL device** (no append to media set):
  changing it for URL alone would change every on-prem backup
  (`TestBackupOptionsBuildTheExpectedStatement`).
- **`RESTORE ... WITH MOVE` isn't gated on MI**, though MI places files itself:
  withholding a working option is the worse error (MI refuses `CREATE DATABASE`
  file clauses, Msg 41918).
- **Restore's Backup History source drops entries with no device**: MI's
  automated backups (NULL `physical_device_name`, `device_type` 9) restore only
  via PITR. `restorableHistory` (`restore_dialog_ops.go`) filters *before*
  `maxHistorySets` and says when nothing's left. In the dialog, not gosmo:
  history viewers show them as real history.
- **`URL` is the right device keyword**: `FROM DISK = N'https://…'` gives MI Msg
  41902.
- **Entra**: a failed Service Principal secret isn't served from `EntraCache`. A
  recreated account fails 18456 "Could not find a user matching the name
  provided" after a good token (login holds the old SID): recreate the login.
- **An expiring token renews silently**: a window opened within
  `entraTokenMargin` (5 min) fetches one new token, no prompt; connected
  sessions are unaffected (`TestEntraCacheRenewsAnExpiringToken`).
- **Blank TenantID: MFA and Device Code sign in to the server's tenant.**
  azidentity's `organizations` refuses a personal account that's a tenant
  member. gosmo's `Warm` opens a login, abandons it once SPN and STS URL are
  named, signs in to that tenant, caches per server (~0.25 s). Each probe logs
  one **Error 33155, severity 20** on MI. Don't go back to a DNS-suffix guess.
  `TestLiveEntraProbe` (gosmo, `-tags livedb`).

## Fabric Activity Monitor

- **Monitoring-SQL exceptions.** `internal/fabricdw` owns the Query Insights
  clock/context read and two parameterized aggregates, over gosmo's pinned
  `database/sql` access. The Block tab's batches (`internal/fabricdw/sql`) read
  session/request DMVs on the selected warehouse; `internal/tui/fabricdw` builds
  chains client-side and holds Fabric presentation. Connection metadata adds
  optional idle SQL text; denial never hides the chain. Visibility follows the
  workspace role; no claim of native parallel-worker completeness.
- `internal/fabricdw` owns complete UTC windows, `internal/activity` polls;
  reads enforce each source's permissions, never a fake `VIEW SERVER STATE`.
  Shared tuikit controls give age units, pin captions and styled tool rows. All
  feeds share completion-based intervals and immediate reads on resume.
- Fabric shows two Query Insights tabs and a manually refreshed Block grid: no
  native collectors/procedures, no Install/Update or plan actions. Kill Process
  uses a warehouse-scoped identity read, confirmation and gosmo's KILL; Fabric
  enforces its own permission (no ALTER ANY CONNECTION probe). Success closes
  the popup and refreshes (rollback may keep the row).
- Block wait resources stay raw in both engines (no tooltip, metadata action or
  name cache: a name lookup can wait behind schema changes); Copy and Show Value
  give the full resource. Wait-type tooltips describe the requested lock without
  guessing the blocker's. No engine-availability flag; non-Fabric server-state
  gates remain.
- **A clicked axis callout, popup and Details show the same source bucket**, not
  the geometric time of a compressed column (which can be off by several
  buckets); the click instant only positions the pin. Clocks are local, plus a
  UTC row.

## Deferred scope (repeatedly, deliberately)

- **No CI on push or PR** (the release workflow runs the tests on a tag),
  including no guard against an uncommented `replace`: spare-time single-author
  project; checks are local discipline (`CLAUDE.md` § Build & verify). The one
  thing only CI would catch (gosmo needing a tag first) is a release step.
  Re-raising needs a new reason.
- **`DatabaseByName` calls in `internal/tui` stay.** `DatabaseRef` would save a
  round trip but leaves `id` 0 (`IsSystem()`/`IsSnapshot()` false), and the gain
  is unmeasured. Reopen only with a measured expand.
- **Login authentication kind isn't editable**: `ALTER LOGIN` can't, and
  drop-and-recreate orphans users.
- **No principal-browse picker**: Windows logins are typed `DOMAIN\name`.
- **Read-only schema-object families** (no create/edit; still Script as, Delete,
  and Rename/Move to Schema where SQL Server has them):
  - Rules and Defaults: deprecated, no ALTER (use constraints).
  - Assemblies: need the binary; `PERMISSION_SET`/`VISIBILITY` are scripted.
  - Alias, table, CLR types: no ALTER.
  - External data sources (ALTER exists, editing not offered; created by the
    folder's Add External Data Source / Add Lakehouse, § below), file formats (no
    ALTER), libraries (ALTER replaces a binary).
  - Exception: **Plan Guides**' General enables/disables
    (`sp_control_plan_guide`, needs ALTER on the database).
- **Five of seven Service Broker families are read-only (a deferral)**, each
  props file giving its reason: message type/service ALTERs change a live wire
  contract; contract has no ALTER; a binding's ALTER needs a user owning the
  remote certificate (§ Keys and certificates); broker priority writes can only
  be gated on ALTER database. Queue and Route are editable. **No New-X dialogs
  for any of the seven** (they're authored with the application). Easy to undo:
  - No rename in the family.
  - `scripting.azureRefused` withholds the remote service binding's CREATE and
    DROP And CREATE on Azure (Msg 41906), not DROP; drawn greyed `N/A`, no
    submenu (`TestTheBindingsCreateIsWithheldOnAzure`).
  - **Route Msg 41943 isn't gated** (only hand-typed text hits it).
  - Writable pages: nil field = leave alone, only changes sent;
    `QueueChanges.Activation` is restated in full (partial ACTIVATION is
    refused), so an empty procedure = `ACTIVATION (DROP)`, an error if there is
    none; **`RouteChanges` can't clear a setting**, so Route Properties refuses
    an emptied row.
- **State that changes under an open tree isn't gated**: the gate answers what
  the *login* may do; other state is read at click. Only the object's own stable
  state, or state making the action impossible until the user changes it, may
  withhold an item (Remove Private Key without one; Send Test E-Mail, § Resource
  Governor and Database Mail).
  - *Start/Stop Job* aren't greyed: they read state first and refuse ("Job X is
    already running"), refreshing the node; gating would hide Stop for a job
    started since load.
  - *A snapshot's subtree* (Tables, Views, Programmability) offers Delete/Rename,
    refused "read-only", as SSMS does.
- **System Data Types has no Properties dialog** (nor does SSMS).
- **A Locks tab is not built.** Author's call.
- **No Health Report** (panel or `maint health`) **and no SSH tunnel on the
  Connect dialog**: pgms has both; not to be ported here. Author's call.

## Permission gating: what is settled — do not re-raise

- **A queue's Properties and Delete use different rights** (`docs/db-rules.md`).
  Knowingly excluded: the owner is withheld Delete.
- **Move to Schema on every class-1 family gates on CONTROL on the object** (one
  set for all seven, `docs/db-rules.md`). `TRANSFER` needs CONTROL plus ALTER on
  the target schema. Probed on 17:

  | right held | `O:ALTER` | `O:CONTROL` | transfer |
  |---|---|---|---|
  | ALTER on the object | 1 | 0 | refused, 15151 |
  | CONTROL on the object, or ownership | 1 | 1 | works |
  | CONTROL on the object, DENY ALTER on it | 0 | 1 | **works** |
  | CONTROL on the database | 1 | 1 | works |
  | db_ddladmin | 1 | 0 | refused, 15151 |
  | CONTROL on the database, DENY CONTROL on the object | 0 | 0 | refused, 15151 |

  So `objectTransferRights` falls back to `gate.ClassOneTransferRights` (CONTROL
  on object or database) for table, view, procedure, function, sequence, synonym
  and queue, never `objectDataRights`. Row three is why three ALTER-denial menu
  tests exempt Move to Schema. Knowingly excluded: CONTROL on the source schema
  reads as ALTER through gosmo's probe, so it isn't offered the move (as with
  `gate.ClassOneDropRights`).

**Gated classes: 0, 1, 3, 4, 5, 6, 10, 23, 24, 25, 26, 29, 31, 101, 105, 108**
(23, 29, 31: § Full-Text Search; 24–26: § Keys and certificates).

**Every schemaless database-level family has an explicit set**
(`dbScopedOpRights`, probed 13/14/17); `TestSchemalessDatabaseOpsAreGated` fails
a new one without. The OBJECT-scope plan guide is answered by the routine
(`planGuideRights`).

**A security policy's Delete and Disable/Enable need both** ALTER ANY SECURITY
POLICY and ALTER on its schema (Msg 3701/33268; probed 13/17). The schema half
is `gate.AlterOnSchema` alone (`conjoinedOpRights`, via
`gate.ItemOnAll`/`gate.AllowsAllOn`; the note names the first failing group).
CONTROL on the policy permits neither; a schema DENY beats database ALTER.

### The behaviour table, probed live

13/17 for server classes, 13/14/17 for database ones, the Pacemaker cluster for
108. Identical everywhere.

| DENY ALTER on | withholds | does **not** withhold |
|---|---|---|
| `USER::u` (4) | `ALTER USER ... WITH NAME`, `DROP USER` | `ALTER ROLE ... ADD/DROP MEMBER u` |
| `ROLE::r` (4) | `ALTER ROLE r ADD/DROP MEMBER` | rename, `DROP ROLE` |
| `LOGIN::x` (101) | `ALTER LOGIN`, `DROP LOGIN` | being *added* to a server role |
| `SERVER ROLE::r` (101) | `ALTER SERVER ROLE ... ADD/DROP MEMBER` | rename, `DROP SERVER ROLE` |
| `ENDPOINT::e` (105) | `ALTER ENDPOINT` | — |
| `AVAILABILITY GROUP::g` (108) | every `ALTER AVAILABILITY GROUP` (`SET`, `ADD`/`REMOVE DATABASE`, `MODIFY REPLICA`, `FAILOVER`) | `ALTER DATABASE ... SET HADR` |

Refusals are Msg 15151 (endpoint: **6004**). `HAS_PERMS_BY_NAME` reads 0 even for
actions the server allows, so ask **per action, not per object**
(`gate.AlterAnyDBRole`/`…Members`, `gate.AlterAnyServerRole`/`…Members`).

- **Membership checks the role, never the member**, at both scopes: a user or
  login carrying DENY ALTER/CONTROL is still added to and dropped from an
  undenied role. Don't probe with `db_datareader` (refuses all but db_owner). So
  Database User > Membership and Login > Server Roles have no arm
  (`TestUserMembershipDeclaresNoUserDenialArm`).
- **There is no class 110.** Logins and server roles are both **101**, split by
  `type_desc`.
- **Class 108 can't be read from the catalog** (`major_id` maps to no name):
  gosmo asks `HAS_PERMS_BY_NAME` per group
  (`ProbedAvailabilityGroupPermissions`). A 0 is a *denial* only while `ALTER
  ANY AVAILABILITY GROUP` is held
  (`TestAGroupIsNotDeniedWhenTheWideRightIsMissing`).
- **Changing a role's members is answered per role** (13/14/17, refusals Msg
  15151):

  | Role | takes | does **not** suffice |
  |---|---|---|
  | fixed server role | membership in that role, or sysadmin | ALTER ANY SERVER ROLE, CONTROL SERVER |
  | user-defined server role | ALTER on the role (owner has it) | securityadmin, TAKE OWNERSHIP, membership |
  | fixed database role | db_owner | ALTER ANY ROLE, db_securityadmin, ALTER/CONTROL on database, CONTROL SERVER, membership |
  | user-defined database role | ALTER on the role (owner has it), or db_owner even past a DENY | db_accessadmin, membership |

  `HAS_PERMS_BY_NAME(role, …, 'ALTER')` reads 1 for fixed roles the server
  refuses; for user-defined roles it is exact, so gosmo probes per role
  (`ServerRolePermissions`, `DatabaseSecurableRole`). Server `public` refuses
  everyone (15081), `is_fixed_role` 0. Gate:
  `gate.MayChangeServerRoleMembers`/`MayChangeDatabaseRoleMembers`.

**Classes 5, 6, 10 are answered by effective CONTROL, no DENY arm** (13/14/17;
CONTROL = gosmo `SecurablePermissions`; ALTER on target schema held):

| Held | CONTROL | DROP | `ALTER SCHEMA ... TRANSFER` |
|---|---|---|---|
| CONTROL on securable, or ownership | 1 | yes | yes |
| CONTROL on/ownership of the schema (types, collections) | 1 | yes | yes |
| CONTROL on the database | 1 | yes | yes |
| ALTER on database, db_ddladmin | 0 | yes | **no** |
| ALTER ANY SCHEMA, ALTER on schema (types, collections) | 0 | yes | **no** |
| ALTER ANY ASSEMBLY (assemblies) | 0 | yes | — |
| ALTER on the securable alone | 0 (ALTER 1) | no | no |
| db_ddladmin or ALTER ANY ASSEMBLY + DENY ALTER on securable (assemblies, collections) | 0 | yes | no |
| any of the database/schema/assembly rights above + DENY CONTROL on securable (db_ddladmin also with DENY to public) | 0 | no | no |

An alias type's rename matched DROP (13/17), so Rename shares Delete's set. Move
to Schema asks CONTROL alone (`securableTransferRights`); Delete/Rename ask it
beside the wider rights (`securableOpRights`, `dbScopedOpRights`). DENY CONTROL
needs no gate (the securable disappears from the catalog), so gosmo reads no
DENY rows at these classes. ALTER is the wrong question here.

### Per-row role membership: where it is stated

A banner wrong for some rows is never shown. Login > **User Mapping** (`ALTER
ANY USER` per mapped database) declares nothing. Login > **Server Roles** and
Database User > **Membership** mark it per row: an unchangeable role draws ✓/✗
for the checkbox, with a note (`role_row_locks.go`); unknown stays editable.
Neither declares a page right (a member or owner of one role may change it with
none). Role and Server Role Properties > **Members** edit one role, so the page
asks about it (`propPage.refusal`). Login > User Mapping, New Login > Server
Roles and User Mapping, and New User > Membership lock the same rows. Server
Role > **Owned Roles** has no arm: `ALTER AUTHORIZATION` is refused on an
*undenied* role at both scopes (needs CONTROL on the role plus IMPERSONATE on
the new owner), so it proves nothing.

### The rest

- **No other class is reachable.** Service Broker families gate on their
  database-wide `ALTER ANY …` rights (`gate.go`); column master/encryption keys,
  partition functions and schemes have no securable class.
- **The column path is dormant.** `ProbedObjectPermissions` is `ALTER` (not
  column-grantable), so `DeniedOnAnyColumn` never fires, and
  `gate.ObjectDenial` asks columns only for listed rights (only
  `gate.AlterOnObject`/`ControlOnObject`). Firing needs an action gated on object
  `SELECT`; Select Top 1000 runs ungated. The machinery stays, T-SQL-verified. If
  picked up: `SELECT` brings public's catalog-view grants (don't filter by
  `is_ms_shipped`), and `gate/names_test.go` checks object rights against
  `ProbedDatabasePermissions`, so a new one would silently gate nothing.
- **A read-only Properties page's grids browse; other rows focus only to copy**
  (`docs/ui-rules.md`): a grid picks which row the details describe.
  `Form.SetReadOnly` makes `propsheet.Browsable` grids browse-only
  (`DataGrid.SetBrowseOnly`, gated in the grid, `OnMenuItems` off). A read-only
  form is **never** `Dirty()`, so a lossy commit-back can't turn a look into a
  write. Flat rows are copyable; edits refused; long values wrap (`drawFlat`).
- **A renamed principal's page gate keeps asking about the old name** (Login,
  User, Role, Server Role: `withRequiresOn` gets the opening name, not
  `namePtr`). The capability probe is keyed by name; only an Apply that changed
  rights (`adoptRights`) re-runs it while the dialog is open. For login/user, a
  DENY making the page read-only also refuses rename; for roles, reading the new
  name would open Members editable under a DENY.
- **A schema *node* is excluded from the schema-scoped gate**: ALTER on a schema
  doesn't permit dropping or renaming it.

Object-scope facts: **db_owner isn't exempt** from an object DENY, **sysadmin
is**, and the probe includes `public`, hence the explicit sysadmin bypass.
**Ownership needs no exception** (DENY to an owner is refused; `ALTER
AUTHORIZATION` deletes DENY rows). Schema scope needs its own read
(`explicitSchemaCapabilityQuery`, `E:` rows): `HAS_PERMS_BY_NAME` returns 0 for
never-granted and denied alike.

## gosmo: deliberate API decisions

- **No `Drop*` method carries `IF EXISTS`** (`TestDropStatementsAreNotIdempotent`);
  DROP-and-CREATE *scripts* keep it.
- **`CertificateByName`/`AsymmetricKeyByName` return `ErrNotFound`** like every
  `*ByName`; test with `errors.Is` (`findCertificateIfAny`,
  `TestLiveCertificateNotFoundIsErrNotFound`).
- **Missing and invisible principals are the same `ErrNotFound`** (SQL Server's
  metadata visibility; `TestLiveNotFoundCannotSeePastMetadataVisibility`). A
  caller wanting an idempotent write ignores the server's error.
  `IsAlreadyExists` matches error numbers only
  (15025, 15023 among them, across `All`); non-SQL errors never match.
- **`JobState` follows Agent's encoding**: 1 Executing, 2 WaitingForWorker, 3
  BetweenRetries, 4 Idle, 5 Suspended, 6 WaitingForStepToFinish, 7
  PerformingCompletionActions, 0 not run by Agent.
- **Lookup-free handles carry `Ref`; lookups are `*ByName`; `Database` catalog
  state is exported fields** (`CLAUDE.md`, `~/go/gosmo/CLAUDE.md`). Rejected:
  plain name for the lookup; a handle with `Load(ctx)`. `Server.Name()` stays a
  method.
- **`Server.InTransaction(ctx, fn)` binds a transaction into ctx** (like
  `WithScript`): every read and write runs on it, never retried; observers hear
  after COMMIT only; nested calls join; under `WithScript` it just runs `fn` (no
  BEGIN TRANSACTION). Paths needing their own session (Backup/Restore progress,
  `BulkInsert`, impersonation probes) return `ErrUnsupported`. Rollback doesn't
  undo receiver mirroring (`setIfApplied`): re-read.
- **Module listings carry no text; `Definition(ctx)` reads by name**
  (`StoredProcedure`, `View`, `UserDefinedFunction`, DML `Trigger`, `Rule`,
  `Default` have no field: a listing-zero field is the `Ref` trap). Works on a
  `Ref`; `""` for encrypted/CLR, `ErrNotFound` if missing or another kind. One
  read per row.
- **Secrets are redacted in gosmo by default** (captures and observers carry
  `PasswordPlaceholder` and siblings, via `execSecret`).
  `WithScriptSecrets(ctx)` opts a *capture* in; observers never. Rejected: no
  opt-in (narrows capability); redacting observers only.
- **Deprecated `UsernamePasswordCredential` is kept** (`AuthEntraPassword` in
  `entra.go`, verified on MI, `//lint:ignore SA1019`). Watch for removal
  (`~/go/gosmo/OPEN-THREADS.md` § azidentity).
- **One permission write: `ApplyPermission(ctx, verb, Securable, perm,
  principal, opts)`** on `Server` (`SecurableServer`) or `Database` (the rest);
  no per-class `Grant`/`Deny`/`Revoke` methods or `User` wrappers. Per-class
  allowlists come from probing 2016 and 2025 (docs are wrong: a procedure takes
  REFERENCES, a synonym ALTER, a view refuses VIEW CHANGE TRACKING). gossms uses
  `securablePermApply`/`serverPermApply`; grids use
  `SecurableClass.PermissionNames()`.
- **`ScriptDatabase` honours `Verb`** (DROP guarded after `USE [master]`; Script
  as offers CREATE, DROP, DROP And CREATE). CREATE carries file layout,
  collation, containment, FILESTREAM, non-default options, Query Store, owner;
  omissions in `~/go/gosmo/OPEN-THREADS.md` § Scripter fidelity.
- **A write is a method on its handle** (`Table.SetChangeTracking`,
  `AddSignature`/`DropSignature` on procedure/function/trigger); no `Database`
  forms.
- **gosmo stays one package; features are facets** (`d.QueryStore()`,
  `d.ServiceBroker()`, `d.FullText()`, `s.Mail()`, `XEvents()`), not
  sub-packages, which would force exporting the exec/query/script/retry plumbing
  and moving tests off shared fakes. Resource Governor, Backup and
  `FullTextInfo` stay unprefixed on `Server`.

Job-state read, load-bearing:

- **The `INSERT ... EXECUTE` table matches the procedure's 13 columns exactly**
  (`jobStateColumns`, from `sp_get_composite_job_info`); don't trim.
- **A failed state read isn't a failed listing**: `applyJobStates` swallows it
  and keeps the `sysjobactivity` derivation (same encoding; Agent stopped = zero
  rows).
- **`JobState.Running` is "unknown" for Unknown and Suspended** (ambiguous), so
  `jobStateRefusal` and `job start`/`stop` refuse nothing.

## FILESTREAM — settled, do not re-raise

`internal/tui/live_filestream_test.go` (`livedb`), win10cli.

- **The filegroup alone makes a file FILESTREAM** (`ADD FILE` has no type
  keyword), so `addableFileTypes` stays two items.
- **SIZE and FILEGROWTH are refused (Msg 5509), MAXSIZE accepted**: the page
  omits them, greys the spinners, records FILESTREAM.
- `gosmo.FileGroup.Type`/`IsFileStream()` carry it; `is_default` is per filegroup
  type; fakes report `max_size` -1.

Enabling FILESTREAM on win10cli needs an OS admin (Configuration Manager);
registry + `sp_configure` via `xp_cmdshell` silently do nothing. The test skips
at effective level 0.

## Always On: what is deliberately out of scope

- **New AG and Add Replica don't roll back a group whose CREATE succeeded.** JOIN
  preconditions are all checked before CREATE; only a peer dying in between
  remains, and a rollback would destroy the group and couldn't be complete.
- No Read-Only Routing page in the create dialog (AG Properties has it).
- The endpoint dialog assumes a full mesh and one shared master-key password.
- **Add Replica offers no initial data sync**: AUTOMATIC seeding, or restore by
  hand and Join.
- A listener address can't be removed nor a listener renamed (needs REMOVE +
  ADD; the dialog says so). Under EXTERNAL an added address is recorded OFFLINE.
- No T-SQL failover under `cluster_type = EXTERNAL` (`agFailoverRefusal` names
  Pacemaker; Msg 47104). NONE rejects only lossless (47122).
- **New AG offers no backup**: unbacked-up databases (Msg 1475) show under "Not
  offered", naming the Backup dialog. Backup history is wrong both ways.

Peer credentials, easy to undo:

- **Come from connections already made** (`ServerConn.SetPeerCredentials`
  resolver in `peerOptions`). A saved connection is taken whole. Keyed by
  `config.InstanceKey`; a saved connection is also registered under its short
  host at lower priority (`@@SERVERNAME`). An alias shared by different keys is
  refused; exact names win.
- **A peer never retargets registered credentials** (address, port, auth, TLS
  kept). Unregistered/ambiguous: refused (`db.PeerNotRegisteredError`). A failed
  peer login never retries with the parent's. **Security boundary.**
  Undecryptable entries are skipped (`loadPeerCredentials`).
- **A refused peer is prompted for, never silently dialled.** Where the user is
  present (`newObjectDialog.probe`, `runAGOperation`, OE note, property-sheet
  load via `offerPeerConnectForSheet`, AG Dashboard latched once per showing),
  `App.offerPeerConnect` opens Connect pre-filled (`peerConnectTemplate`:
  sign-in, refused name, no database or Host Name In Certificate, port only for
  the parent's instance). Connect is the approval. A probe re-runs and a sheet
  reloads errored pages; a confirmed AG write isn't repeated.
- **`ServerConn.Peer` blanks `Opts.Database`** (a named one fails at ping). The
  other `sc.Opts` clones (query panel, Activity Monitor ×2) keep it.
- **Peer failure cache is short** (`peerFailureTTL` 30 s, per `InstanceKey`),
  invalidated by a successful File > Connect or a Refresh in the Always On
  subtree. The 15 s connect timeout stays.
- **A closed parent's `Peer` answers `db.ErrServerConnClosed`** (checked before
  `isSelf`/caches and again under `peerMu`); it wraps `context.Canceled`.
- **An unknown saved auth method is refused, not dialled as SQL auth**
  (`db.toGosmoAuth`); the dialog opens it on the first method. config.json is
  never rewritten for it.
- **A non-canonical `encrypt_mode` is likewise refused** (only `optional`,
  `mandatory`, `strict`; `db.encryptString`; `""` from memory dials Optional);
  the dialog shows it on an extra Encrypt row. config.json not rewritten.

## Always Encrypted: what the two create dialogs leave out

- **Key material is pasted, never computed** (the private key is in a Windows
  store/CNG/Key Vault, unreachable without CGO): paste `0x…` from SSMS or the
  cmdlets. A signature with "Allow enclave computations" unticked is refused.
- One encrypted value per create; rotate with `AddValue`/`DropValue`.
- `RSA_OAEP` is a static row (the only algorithm).

## Log File Viewer: what is deliberately out of it

- No Windows event log (needs WMI).
- **A merged selection (Select Files...) can span both families; selectors
  can't.** Mixed sets label files by family; the family selector, list and
  Recycle address one family. A cycle of either re-anchors a mixed selection.
  Every read enumerates both; an unenumerable family is left out.
- **A cycle re-anchors a merged selection to the current log**; a single-file
  view keeps its number.
- **A cycle from outside gossms refuses the read**: `Load` checks
  `logFileRef.Stamp` (date, size) against a fresh list, falls back to the current
  log unread.
- **Filter and Search... differ; don't merge.** Filter narrows what was read;
  Search changes `xp_readerrorlog` args 3–6 (named in the status line). Date
  bounds go as **text** (`YYYY-MM-DD HH:MM:SS`); the two strings are AND-ed.
- **Follow is for one current SQL Server or Agent log**, not a merged selection,
  the mail log or a search with an end date. It re-reads from 10 s before the
  newest entry and drops what is held; entries stamped earlier than that (the
  hour repeated when daylight saving ends, a clock set back) appear on Refresh.
  A held entry missing from the read means a recycle: the new log is read whole.
- The busy latch is taken **before** the cycle confirmation (F5 would clear it);
  after a tree-started cycle an open viewer gets `Refresh`, never `Load` (which
  re-enumerates only one family).

## Query Store: what is deliberately out of it

- Plan comparison is two grids, not graphs. Operators pair on physical operator +
  object without index. No saved `.sqlplan` or cross-query comparison.
- No "Configure" button (a Database Properties page, as SSMS).
- Plot History doesn't dim Top or the execution floor, though
  `QueryStore.TrackedQuery` ignores `Top`, `MinExecCount`, `MinRegressionPct`,
  `QueryIDs`.
- Reads on demand only.
- One metric and statistic across all seven views (defaults per report; the
  user's choice persists).
- Regressed Queries' baseline stays inside the reported window.

## Object Explorer folder filter: what is deliberately out of it

- **Only seven families push down** (Tables, Views, Procedures, Functions, three
  System variants; `ObjectFilter`). Every other filterable folder filters
  client-side (`docs/db-rules.md`), on Name + Creation Date unless its family's
  section says otherwise.
- **No Owner or Durability Type filter on Tables** (a `TableDetail` query per
  table).
- Filters are per-session (`App.savedFilters`, survive reconnects), as SSMS.
  Rule: transient scope is per-session; display preferences re-applied each time
  (XEvent hidden columns, view settings) go to config.

## Delete/Rename: what is deliberately out of it

- No partition or filegroup Delete from the tree (no node; filegroups via
  Database Properties).
- Triggers, indexes, statistics, keys, constraints: never Move to Schema.
- Agent objects and AGs keep their own Delete; only Rename is shared. **A system
  Agent job offers `Delete Job...`** (SSMS does) but no Rename, **with the name
  typed** (`TestDeletingASystemJobNeedsItsNameTyped`).
- No tree Rename for audit objects: a server audit specification has no `MODIFY
  NAME`; an audit renames only while disabled, on Properties.
- **Multi-select delete only in the OE Details pane.** Only schema-scoped objects
  delete as a set; database, login, server role, user, database role, AE key
  delete alone (`objectOp.solo`, about the selection). Rename/Move stay in the
  tree. Non-object views offer nothing.

## Clipboard in a dialog: what is deliberately out of it

- A dialog with no text entry has an inert clipboard (not `core.ClipboardHost`),
  unless it has text to copy (`DeviceCodeDialog`'s code, via `core.CopyOnly`).
- **Key Diagnostics and Status History prepend (`dialogs.LogDialog.Sync`), never
  `SetText`**: they log the very copy, and `SetText` would drop the selection.
  Only `Show` uses `SetText`.

## Server-level families: what is deliberately out of them

- No viewing audit records (`fn_get_audit_file`): not offered rather than empty.
- No registering cryptographic providers (server-side DLL); folder read-only.
- Only Database Mirroring endpoints can be created.
- Tape/virtual backup devices: listed, scripted, dropped; only disk created.
- **Audit Properties is one page**: `ALTER SERVER AUDIT` replaces everything.
- **An audit's destination is editable** (SSMS greys it) on a disabled audit.
  Leaving FILE discards the file block; resuming starts a new file. Empty FILE
  path refused before disabling (Msg 33072 comes after).
- Database audit specification actions aren't edited in place (drop + add could
  fail between): untick to drop, add via four fields.
- One specification per audit per database (Msg 33230): only free audits listed.
- **Folder filters**: Backup Devices and Endpoints on Name only (zero
  `CreateDate` would reject all); Cryptographic Providers has none.

## Policy Management: what the design settled — do not re-raise

Details and departures from SSMS: `docs/policy-management.md`.

- **Evaluate is gosmo's own, read-only** (no T-SQL call). Unsupported facets say
  "Not supported"; "No targets" and "Does not apply" aren't "Passed". No history
  written.
- **Out for good**: applying a policy to fix targets; evaluating
  `ExecuteSql()`/`ExecuteWql()`.
- Database category subscriptions are counted, not edited.
- Facets come from a catalogue embedded in gosmo (server refuses names to policy
  admins, Msg 229).
- An unknown expression is shown and stored unchanged.
- System policies/conditions are read-only in gossms.
- **Import leaves policies disabled unless told otherwise** (an "On change:
  prevent" policy acts server-wide at once).

## Full-Text Search: what the writes leave out — settled, do not re-raise

- **No population schedules** (they're Agent jobs; make one with New Job).
- **No Repopulate catalog** (needs ALTER on each table, which a page can't
  declare); use each table's Start Full Population.
- Owners are set on create only (`ALTER AUTHORIZATION` rights unprobed, and it
  drops explicit permissions). Differs from § Keys and certificates on purpose.
- A loaded index column is removed and re-added, not edited.
- **Gates** (probed 14/17, gosmo `ProbedSecurablePermissions`): New items on
  `CREATE FULLTEXT CATALOG`; catalog General (AS DEFAULT) on `ALTER ANY FULLTEXT
  CATALOG` (catalog `ALTER` is refused); Maintenance, Stopwords, Properties on
  effective object `ALTER`; index pages and Define on table `ALTER`. Define also
  needs `REFERENCES` on the catalog and on any named user stoplist/property list
  (checked in preflight/validation). Database `ALTER` and `ALTER ANY FULLTEXT
  CATALOG` hold no `REFERENCES` (Msg 7666, 30023, 30025); database `CONTROL`,
  `db_ddladmin`, object `REFERENCES`/`CONTROL` do.
- **Delete** (catalogs, stoplists, property lists): `ALTER ANY FULLTEXT CATALOG`,
  database `ALTER`/`CONTROL`, or object `CONTROL`. Script as ungated; no Rename.
  Probed: `db_ddladmin` drops; `CREATE FULLTEXT CATALOG`, `ALTER ANY SCHEMA`,
  object `ALTER`/`TAKE OWNERSHIP` don't; DENY `ALTER` refuses nothing; DENY
  `CONTROL` hides. An in-use one is refused (Msg 7668, 30034, 30036).

## External Data Source folder listing: how it behaves

- Lists a credentialless local Location on the SQL Server host and, from the
  client, an Azure Storage Location (ADLS Gen2/OneLake DFS: abfss, adls, abs,
  wasbs, https dfs/blob; Azure's own hosts only, as the user's token goes there)
  as the connection's Entra user, anonymously without one or when the storage
  refuses that user.
- Listing never starts a sign-in: an interactive (MFA, device code) identity
  lists only while its sign-in is cached, else anonymously, as does a storage
  token that needs one (consent, Conditional Access). Only a connection's login
  opens the browser or shows a device code.
- Query on a storage file is offered on Fabric DW only (verified there).
  A name with `*` offers none: Fabric reads it as a wildcard in the `BULK`
  path, and no escape is known.
- An ALTER of the Location while in a subfolder lists the new Location on
  refresh.
- The DMF lists a missing path or a file as an empty folder, so an empty listing
  asks `xp_fileexist` (verified on 2022 as sysadmin). A subfolder found missing
  (`xp_fileexist` 0, or a storage 404) lists the Location; any other failure
  shows "The content cannot be listed" (storage: with its status) above the
  properties. An unreadable folder still lists empty.
- A OneLake file's Query is offered although the Msit Fabric DW fails every
  OneLake OPENROWSET with Msg 13840: a server/tenant limit, not a query-shape bug.
- A Location naming one file (`…/multi/a.b.c.csv`) lists it, but its Query
  (`BULK N'a.b.c.csv'` + DATA_SOURCE) fails, and only the full URL without
  DATA_SOURCE reads it. A user error Fabric allows; left as is.
- **Fabric DW's own Files folder** (`onelake_files.go`): a Fabric DW
  database's External Data Sources always starts with a **Files** node (no
  catalog row), shown at once with no network call. Selecting it looks up its
  Lakehouse's OneLake Files folder: a SQL analytics endpoint's lists and
  queries like a storage source; a Warehouse's shows a `Status` line "Files
  are not accessible: …" with the reason. A failed workspace lookup (an API
  host that does not answer — prod's documented `api.fabric.microsoft.com`
  is untried — a refused token, a host naming no workspace) leaves Files out
  of the tree and the Details until the next connect asks again; one already
  shown says `Status: N/A: …`. The path is by names, as OneLake refuses a workspace GUID
  beside an item name (FriendlyNameSupportDisabled): workspace GUID from the
  SQL host (= @@SERVERNAME) → name and DFS endpoint from Fabric REST
  `GET /v1/workspaces/{id}` (`dailyapi.` for daily, `msitapi.` for msit), asked once per host
  right after connecting → `{ws}/{DB_NAME()}.Lakehouse/Files`. Whether that
  exists is what tells a SQL analytics endpoint from a Warehouse — nothing in
  SQL does; item names are unique in a workspace, so a Warehouse's is a 404:
  Query is `BULK '/Files/…'` (the Lakehouse's implicit root), which a
  Warehouse refuses (Msg 46548), and its absolute-URL read failed too.
  Verified on Fabric daily and msit, 2026-12-30. The lookup's answer is remembered per
  SQL host and database (found, or none: a Warehouse asks once) until a found
  folder 404s, when the listing looks it up again (a renamed workspace); a
  timed-out OneLake probe for 5 minutes; any other failure, or no
  Entra identity, asks again on the next selection. Files does not drag: it
  has no catalog name.
- **Fabric's own data source is hidden**: on Fabric DW the tree and the
  External Data Sources Details leave out `SystemDefinedOneLakeShortcut`,
  which Fabric creates, not the user; elsewhere that name is the user's and
  shows.

## Replication: read-only — settled, do not re-raise

- **Browsed, never configured**: no create/alter/drop, reinitialize, agent
  start/stop, tracer tokens or Generate Scripts. Publication and Subscription
  Properties are SSMS's pages with no apply (`replication_props.go`, in
  `pagesThatOnlyRead`); no Delete. A wizard would need accounts and shares a
  terminal can't check (example script: gosmo
  `testdata/replication/setup.sql`). Replication Monitor is read-only too.
- **Replication Monitor uses SSMS's procedures, never `MS*` tables**
  (`sp_replmonitorhelp*`, `sp_MSenum_*`, `sp_MSget_repl_error`): `replmonitor`
  can't SELECT them. It monitors the local distribution databases (remote
  distributor: told to connect there). Not gated; the panel measures
  `CanMonitor` and says what's missing.
- A subscription is named by publisher, publisher database and publication,
  case-insensitively (`findLocalSubscription`).
- Publisher/merge reads and Monitor met real rows on 17 only (2016/2017 lack the
  feature, Msg 21028); columns predate 2016. Accepted unverified: the folder on MI (`replicationHidden`), Linux beyond
  not-configured, the remote-distributor note.

## Database-scoped credentials: what the design settled

- **CONTROL on the database is the whole right set, not `ALTER`**
  (`gate.DBScopedCredentialRights`, `docs/db-rules.md`).
- **No ALTER script verb** (it would overwrite the secret with the placeholder),
  **no rename**.
- An identity change with a blank password is refused (`ALTER` would NULL the
  secret), as server Credential Properties.
- A SAS credential bound to an active file can't change identity (Msg 33253);
  the server's message is surfaced.

## Keys and certificates: what the design settled — do not re-raise

A database's Security folder holds Asymmetric Keys, Certificates, Symmetric Keys
(after Schemas), on every database including `master`. All probes: `WITHOUT
LOGIN` users on 13, 14, 17 and MI, identical.

- **Keys are generated, never imported**: `FROM FILE`/`EXECUTABLE FILE`/
  `ASSEMBLY`/`PRIVATE KEY (FILE=…)` read the server's filesystem (query window).
- EKM (`FROM PROVIDER`) offered only with an *enabled* provider
  (`providerKeyFields`, `key_actions.go`; failed read = none). Never run live.
- No Rename, no Move to Schema.
- **Owner is the one General-page write**, gated on effective object `CONTROL`;
  `ALTER AUTHORIZATION` drops explicit permissions (noted). `IMPERSONATE` is left
  to the server. Certificates and asymmetric keys can't be role-owned (Msg
  15345), so only the symmetric picker lists roles; all list application roles.
  The current owner stays listed.
- No other Properties rows: other ALTERs are private-key operations
  (context-menu actions) or `ACTIVE FOR BEGIN_DIALOG` (scripted ALTER).
- **Signatures**: `ADD SIGNATURE` needs signer `CONTROL` + module `ALTER`;
  `DROP` only module `ALTER`. Gated on signer `CONTROL` or database-wide rights
  carrying module `ALTER`. Counter signatures listed and removable, not addable.
- **Back Up Certificate is ungated** (public cert backs up for anyone who sees
  it; private key needs `CONTROL`, Msg 15247). Server paths, service account,
  never overwritten; password checked first. No asymmetric-key backup.
- **Remove Private Key is a confirmation**, gated on object `ALTER`
  (`gate.AlterOnCertificate`/`AlterOnAsymmetricKey`), withheld "no private key"
  when `!HasPrivateKey`. Only the certificate warning mentions a prior backup.
- **Certificate CREATE script emits `FROM BINARY`** (13+), no private key, and
  says so. Key CREATE scripts make a *new* key and say so.
- Expired certificates show `(Expired)`.
- **The database master key is a node** (first child of Symmetric Keys, only when
  visible; else `MasterKey` nil). Properties: General (read-only) + Encryption
  (add/drop SMK and password encryptions); Regenerate and Back Up are dialogs.
  Writes need database `CONTROL` (Msg 15151 otherwise); a key not encrypted by
  the SMK must be opened by password (15581). **No Delete** (15580). New
  Certificate/Asymmetric Key create it on demand (`EnsureMasterKey`).
- New Symmetric Key offers no encryption by another symmetric key (create with a
  password, add it on Encryption). `KEY_SOURCE` and `IDENTITY_VALUE` go together.
- The Encryption decryptor is a section, not a modal; chains resolve only if
  every link opens without password. Removing a password encryption needs the
  password (15313). Remove is disabled on the last one (15558).
- **Classify encryptions by `crypt_type_desc` prefix, never `crypt_type`** (codes
  vary by major; MI shows 13/14 codes).

**Rights, per verb** (all three families):

| Holder | CREATE | DROP | Sees others' rows | Sym key ADD/DROP ENCRYPTION |
|---|---|---|---|---|
| `CREATE X` | yes | own only | no | own only |
| `ALTER ANY X`, `ALTER`/`CONTROL` on database, `db_ddladmin` | yes | yes | yes | yes |
| `db_securityadmin` | no | no | yes | no |
| `ALTER` on the object | no | **no** | yes | yes |
| `CONTROL` on the object, or owner | no | yes | yes | yes |
| `VIEW DEFINITION` on the object | no | no | yes | no |

- **Gates follow the table.** New: `CREATE X`, `ALTER ANY X`, database
  `ALTER`/`CONTROL`. Delete: `ALTER ANY X`, database `ALTER`/`CONTROL`, or object
  `CONTROL` (per-securable probe, classes 25/26/24), `dbScopedOpRights` in
  `explorer_object_rights.go`. Script as ungated.
- **Symmetric Encryption page gates on effective key `ALTER` alone**
  (`gate.AlterOnSymmetricKey`, 13/17); the Delete set is wrong both ways.
- The second securable is the server's call (encrypt needs `VIEW
  DEFINITION`/`REFERENCES`/`ALTER`; drop/open needs `CONTROL`).
- Passed through: Msg 15559, 15352, 15581. No right on a key = no row.
- `HasMasterKey` also reads `sys.databases.is_master_key_encrypted_by_server`
  (`CREATE X`-only principals can't see it); with SMK encryption dropped it
  stays invisible to them.

## Database-scope DDL triggers: what the design settled

- **No flat database Triggers folder** (DML triggers sit under table/view);
  `Database.Triggers` is gosmo's, unused.
- **A view isn't a leaf**: `NodeView` has Triggers, Columns (own
  `NodeViewColumns`/`Column` types, so no table-column Delete/Rename), Indexes
  and Statistics (reuse the table's types marked `nodeData.OnView`, which picks
  the property level and New Index kinds). Pages/dialogs resolve table-then-view
  (`findIndexed`). gosmo: `View.Indexes`…, `Index.View()`, `Table()` nil. New
  Index on a view: Clustered/Non-Clustered, no Filter page, preflights Msg
  1939/1940/1941; New Statistics 1940. `Database.ObjectTriggers` serves both.
- DDL triggers: read/enable/disable/script/drop, no New; edit via Script as >
  ALTER To.

## Connection settings: what the live run settled

Repeatable part: `internal/db/live_connect_test.go` (13, 17, MI).

- **Strict verified on MI only.** win10cli has only the self-signed fallback cert
  (`TLS Handshake failed: EOF`); server config, not a defect.
- **Trust Server Certificate defaults off beside Mandatory** (SSMS 20+; on would
  allow MITM of SQL passwords). Cost: every on-prem instance here needs the box
  ticked. Saved connections keep their setting.
- `net_packet_size` reads 58 high when encrypted; 8192 caps to 8000 (test asks
  16000).
- Azure encrypts every session; Optional is checked only off Azure.
- MI can't connect with `packet size` below 4096 (go-mssqldb handshake buffer).
- Every Entra method's driver mapping is pinned
  (`TestEveryEntraMethodBuildsADriverConnector`).
- IPv6 literal + named instance needs an explicit port; gosmo refuses without.
- Custom Properties separate on `;`, `&`, line breaks, not spaces.
- **A downgrade loses saved passwords until the next upgrade** (current prefix
  `v4:`, older `v3:`; pre-v3 also drops `encrypt_mode`). First launch re-seals
  everything (`Config.NeedsReseal`). The `encrypt` boolean is still written.

## Connect dialog: what the SSMS 21 redesign settled — do not re-raise

History pane + two tabs (Connection Properties / Connection String). Ask the
author before reopening.

- **A password is stored only with Remember Password ticked (off for new).**
  `Config.AddOrUpdate` blanks it otherwise, keeping the entry; it takes the
  connection by value, so live peer connects still work. Entries with a password
  pre-fill ticked.
- `RememberPassword` isn't in `connectionAAD`.
- **Port folds into Server Name for display only**; `config.Connection.Port`
  stays stored (in `connectionAAD` and `GeneratedName`; `config.DialPort` drops
  1433 so named instances use Browser). Split with `gosmo.ParseServerAddress`,
  re-join with `config.ResolveServer`; no string surgery
  (`TestConnectDialogFoldingThePortKeepsTheConnectionIdentity`).
- History is the picker (no autocomplete, no filter box), ordered by
  `MatchByServer("")`; first row opens only into an empty form.
- **Below ~96 columns the History pane is dropped** (author's call; no narrow
  picker without asking).
- **Out by author's decision**: Browse, Favorites, connection-string
  Copy/Paste/Apply/Reset, Name/Color rows, Server Type line. The string stays a
  masked preview.
- The button row is a Tab stop, not F1 (`docs/ui-rules.md`); modifier chords
  lose their modifier in VTE. Enter in a field fires the default button.

## Extended Events: what the design settled — do not re-raise

gosmo holds model, DDL, scripter, readers (`EventSession`, `XEvents.ReadFile`,
`ReadRingBuffer`, `DecodeEventXML`).

- **Live data is polled from a target**, never the undocumented
  `fn_MSxe_read_event_stream`: `event_file` by (file, offset) cursor,
  `ring_buffer` re-read and deduped on `event_sequence`. 1–3 s lag accepted.
- Timestamps come from event XML (2016 lacks `timestamp_utc`).
- **`Alter` stops a running session around option changes** (Msg 25707; all but
  `STARTUP_STATE`) and restarts, even on failure; ring_buffer contents are lost.
- `XEvents.Objects` uses `OPTION (HASH JOIN)` (7 s → 0.4 s).
- **Session verb rights: wide name, 2022 granular as `Alt`**
  (`gate.EventSessionStart`/`Stop`/`Drop`); a server-scope `Alt` counts only when
  granted (`Has`; 2016–2019 answer NULL). Same for `gate.ViewServerState`.
- System sessions are handled like any other; Delete needs the name typed
  (`objectOp.typedFor`), excluding them from batch delete.
- State is the glyph alone; the Sessions Details grid has a State column.
- **Watch Live Data on `event_file` starts at the current file**, read whole,
  then follows rollovers.
- Pause freezes the grid while reading continues; Stop Data Feed ends the reader,
  keeping its cursor. Both on the `goSSMS - XEvent Profiler` connection, listed
  in Background Tasks.
- **Filter is one text line**: `column op value` with AND/OR (AND tighter, no
  parentheses), else free text. A missing column is NULL to all but IS NULL.
  Filter by This Value ANDs onto every OR branch.
- Filter by This Group adds one term per group on the path (`Group.Terms`),
  `is null` for "(no value)"; a field sharing an action's name is `field:x`.
- Choose Columns saves *hidden* columns per session name
  (`config.XEventHiddenColumns`).
- **Profiler sessions are gossms's own** (`gossms_QuickSessionStandard`/`_TSQL`):
  SSMS's events/actions/predicate plus a target (four 20 MB `event_file`s;
  `ring_buffer` on MI), 3 s latency. SSMS's have no target, and altering them
  would change someone else's session. Existing copies are reused as is. Launch
  gates on create **and** start (2022 CREATE ANY alone fails START); watch-only
  logins use Watch Live Data.
- Closing the Profiler viewer asks to stop the session (No focused, Esc = No);
  quitting and other viewers don't ask.
- XEvent Profiler sits under Extended Events, beside Sessions.
- **View Target Data reads newest file first** when `XEvents.Files` lists them,
  up to capacity, reporting unread files (counting events first costs ~60 s; byte
  offsets can't be guessed, Msg 25722). Else oldest-first.
- A live file deleted by rollover resumes at the oldest left
  (`ErrEventFileGone`), warning of loss.
- **Each Session Properties page ALTERs on its own** (re-reads, replaces its
  part, `Alter` sends the diff; minimal Script Changes). Cost: two stop/starts if
  both General and Advanced change. New Session is one CREATE.
- An event filter is the catalog's text; the builder only appends (a grid round
  trip would rewrite predicates). Quoting follows XE type (N'…' or (n)); both
  LIKE comparators offered.
- **Templates are gosmo's reconstructions** (`XESessionTemplates`: Profiler ×2,
  Connection Tracking, Count Query Locks, Deadlocks, Query Batch/Detail
  Tracking, Query Wait Statistics; verified 13/14/17). What the server lacks is
  dropped and reported.
- On 2022+, Events/Storage pages are editable with either granular half
  (`EventSessionEvents`, `EventSessionTargets`).
- "Start after creation" and "Watch live data" are read-only for create-only
  logins; watching requires starting.
- **Grouping regroups on every read**, selection kept by identity (group Key,
  event ID).
- Group rows are a tuikit `RowKindSource` capability (`RowGroup`); the host
  rebuilds on expand/collapse. Label spills across empty cells, excluded from
  width sampling. Groups open collapsed, sorted by value, "(no value)" last.
- **Aggregates show on group rows only, under their columns** (inert ungrouped;
  several share a cell, `SUM 275068 · MAX 44955`). An aggregate stays in the
  label (`SUM(duration) = 125`) only if its column is hidden or first. The
  width-measured alternative was rejected (host doesn't know widths; cells would
  jump). Accepted: scrolled so an aggregate column is first, the label has no
  room.
- Find and bookmarks walk all events including collapsed groups, opening the
  hit's group; Ctrl+F/F3 route via Edit menu (`activeXEventViewer`). Bookmarks
  age out with events.
- Display settings are named config entries (`XEventViewSettings`), keyed
  `field:duration`, `SUM:field:duration`; unreadable entries are named, not
  fatal.
- **Export to Table is a script** (CREATE TABLE with inferred types, 1 000-row
  INSERTs, ≤ 10 000 events to a query window), not a write.
- **Deadlocks is the viewer on `system_health`'s deadlock events alone**, one
  read in time order with the newest selected; F5 reads again. Its columns
  (victims, processes, databases, objects) are made from the graph and saved
  under their own key. The Deadlock section of the details pane is on every
  `xml_deadlock_report`, whichever session recorded it. A report that does not
  decode stays listed, saying why. Text, not a drawn graph.
- Merge reads server-side files by wildcard (no local `.xel` decoder), sorts by
  timestamp, drops oldest past twice capacity (counted). Ungated.
- **Azure SQL Database sessions hang off each database** (database-scoped; no
  Management node on edition 5). Same node types, `DBName` = scope (`xeScope`).
  Every verb needs `ALTER ANY DATABASE EVENT SESSION`
  (`gate.DatabaseEventSession`).
- No XEvent Profiler on SQL Database (menu and Alt+P say so).
- **Azure event_file is a blob URL, checked before send** (path: Msg 40538, also
  for unresolvable storage accounts; a bad credential fails only at START,
  25602). Data Storage offers container-URL credentials as `account/container`
  and fills `<container>/<session>.xel`. An existing target is exempt
  (`system_health` uses a local file).
- **On Azure a local file is read only by the session wildcard**
  (`xeReadsOnlyByPattern`; only `system_health*.xel` works, else 40538). So Watch
  Live reads from the start, View Target/Merge don't list files, Merge prompts
  `system_health*.xel`. URLs read as given.

## Resource Governor and Database Mail: what the design settled — do not re-raise

gosmo: `resource_governor*.go`, `database_mail*.go`, `ErrorLogDatabaseMail`.
Unverified on MI and non-Enterprise (`docs/unverified.md` V4, V5).

- **Database Mail is one leaf with a Properties dialog** replacing SSMS's wizard
  (parts aren't independent objects). Pages see each other's unapplied edits
  (`mailModel`): one Apply.
- RG nests workload groups under pools and lists External Pools on every major
  (≥ 13), no ML probe. Workload Groups picks the pool from a dropdown including
  unapplied ones (`rgModel`).
- **Pool affinity: Automatic box + a tick per scheduler** (CPU for external),
  from `Server.Schedulers` with NUMA node; no NUMA picker. Writes AFFINITY
  SCHEDULER/CPU by id. **Processor group 0 only**: beyond it, or unlisted
  schedulers, shown not edited. Unticked-all is refused on Apply. No VIEW SERVER
  STATE: read-only with note.
- **Classifier picker**: schema-bound parameterless master functions plus New
  classifier..., which closes the dialog and opens a template (modal dialogs,
  `docs/ui-rules.md`).
- **Gate presence on `EngineEdition`, not `serverIsAzure`**: 5 hides both; 8 as
  on-prem. RG needs Enterprise/Developer on 13–16, plus Standard on 17
  (presence gate, node says so). `AzureManagedInstance_dbmail_profile` is a Note.
- **RG writes apply at once; disabled stays disabled**: every Apply/Delete ends
  in RECONFIGURE if enabled, DISABLE if not (never both). gosmo writes never
  reconfigure; per-object scripts end in a comment.
- **Apply is a phase-ordered plan** (`PropDialog.applyPlan`).
  - RG: one transaction (`InTransaction`); RECONFIGURE/DISABLE follow the COMMIT
    (Msg 574), failure there reloads every page.
  - Mail: likewise, credentials included; 'Database Mail XPs' runs last, after
    COMMIT.
- **Nothing in Database Mail is sysadmin-only**: config
  `gate.DatabaseMailConfigRights()` = {msdb `db_owner`, CONTROL SERVER}; sending
  adds `DatabaseMailUserRole`. Basic accounts also need ALTER ANY CREDENTIAL, or
  procs silently orphan the credential, so existing Basic accounts are refused on
  Apply and Remove.
- **Blank password keeps the credential** (`@no_credential_change = 1`) only with
  the same user name; `@username` has no NULL fallback, so "send only changes"
  would turn Basic anonymous.
- **Send Test E-Mail is withheld while stopped** (Msg 14641). It follows the
  item's *event log*, not only `sent_status` (errors appear while `retrying`).
- **Below sysadmin, mail items/log are read from base tables** (views filter on
  sysadmin): gosmo reads `sysmail_mailitems`/`sysmail_log` when SELECT is
  granted, else views, in one `IF … ELSE` batch. DatabaseMailUserRole sees only
  its own, and the UI says so from `Mail.Visibility`, not role probes.
- The mail log is a third Log Viewer family, with **Delete...** (older than a
  date) instead of Recycle.
- Agent's mail profile gates on sysadmin or msdb `db_owner`, not CONTROL SERVER
  (`AgentPropertiesRights()`); everyone reads it.
- **Agent Properties is one page, Alert System's mail profile.** Obsolete SQL
  Mail settings not offered; enabling with no profile refused. On Linux it's a
  note naming `mssql-conf set sqlagent.databasemailprofile`
  (`ErrAgentSettingsInMssqlConf`). Other pages and fail-safe operator aren't
  built.

## IntelliSense: linked-server four-part names — what the design settled

`internal/tui/completion_linked.go`; gosmo `linked_server.go`.

- **Remote catalog views via `OPENQUERY`**, not `sp_columns_ex` (misreports
  types, drops CLR columns). Needs only data access and sees what the mapped
  login sees. **SQL Server remotes only.**
- Three lazy latest-only loads, 10 s bound (`linkedLoadTimeout`): linked servers
  (`is_data_access_enabled = 1`), remote ONLINE databases with `HAS_DBACCESS`,
  tables/views with columns. Failure is cached until Ctrl+R. go-mssqldb may take
  ~15 s to cancel; the editor never waits.
- **The local reading of a chain wins**; linked is tried only if local names
  nothing.
- An omitted part (`LS..s.t` etc.) answers nothing (server refuses, Msg 7313).
- No remote TVFs or `sys`.

## IntelliSense: a Lakehouse as an external data source's LOCATION — settled

`internal/tui/completion_lakehouse.go`; listing in `onelake_files.go`.

- **Fabric DW only, CREATE only**: inside `CREATE EXTERNAL DATA SOURCE … WITH
  (… LOCATION = '|')` the popup lists the connection's workspace Lakehouses
  (Fabric REST `GET /v1/workspaces/{id}/lakehouses`) **by name only**; commit
  writes the `https://<onelake>/<ws>/<lakehouseId>` root by GUIDs, the parent
  of `/Files` (`OPENROWSET(BULK '/Files/…', DATA_SOURCE=…)`). No `abfss://`,
  no Warehouses, no `ALTER … SET LOCATION`. Every other string completes nothing.
- Read once per server+login on first use; dropped on Refresh of the server or
  External Data Sources node, Ctrl+R and disconnect. A failure (no Entra
  identity, API refused) stays until then, reported once on the status bar.
- Every page is asked of the API host by its `continuationToken`, never at
  the `continuationUri` (Fabric may point it at another front-door host, and
  the token would go there); a root off Azure's DFS hosts is not offered.
- Verified on Fabric daily, 2026-12-31: a data source at the committed root
  reads `OPENROWSET(BULK '/Files/…', DATA_SOURCE=…)` from a Lakehouse's SQL
  analytics endpoint (`TestLiveLakehouseLocation -live-onelake-write`).

## Creating an external data source: two small dialogs — settled

`internal/tui/add_external_data_source_dialog.go`, `add_lakehouse_dialog.go`.

- The External Data Sources folder offers **Add External Data Source** on every
  server and **Add Lakehouse** on Fabric DW. Both are ProfileDialog-sized forms
  (Name, then the location), not property sheets.
- **No TYPE, no other WITH options** (Shard Map Manager, RDBMS, PUSHDOWN,
  CONNECTION_OPTIONS…): write the T-SQL for those. The one implicit TYPE: an
  `https://` URL on SQL Server, Managed Instance and Azure SQL DB becomes
  `BLOB_STORAGE` (without it the server reads a PolyBase GENERIC source and,
  lacking PolyBase, refuses 46530). Synapse and Fabric DW take it as typed.
- **Credential** only off Fabric DW (Fabric takes no CREDENTIAL), listing the
  database scoped credentials after `(none)`. They are visible only under
  CONTROL on the database, which binding one needs (46516 otherwise); the
  menu is gated on `gate.ExternalDataSourceCreateRights`, enough without one.
- Add Lakehouse lists the LOCATION IntelliSense's cached Lakehouses (same
  refresh rules as above) and creates at the picked one's OneLake root; a pick
  names an empty Name after the Lakehouse.
- Verified live 2026-12-31: SqlServer/HealthClinic with a credential, Fabric
  Daily/OpenRowsetLakehouse (`TestLiveAddExternalDataSource`,
  `TestLiveAddLakehouse`).

## T-SQL lexing: one lexer, two statement splitters — settled, do not re-raise

`internal/sqltext` (editor SQL pieces: `internal/tui/sqledit`).

- **One lexer**, `sqltext.Next`: `SplitBatches`, `StatementAt`, highlighter,
  `sqlparse.lexSQL`.
- **Two splitters on purpose**: Ctrl+Enter splits on every verb (F5 runs the
  selection); IntelliSense keeps its DML splitter (`sqlparse/statement.go`),
  whose sweep and `PrefixCache`/`BatchCache` resume depend on start keywords.
  Both share verb tables (`IsDMLLeader`, `EndsDML`, `statementLeaders`).
- **`core.IsWordRune` isn't the T-SQL word rule** (it drives Ctrl+arrow).
  Lexing/completion use `sqltext.IsWordRune`/`IsWordContinue` (`$#@`);
  double-click and Ctrl+F3 follow T-SQL (`Editor.SetWordRune`).
- **`GO 0` skips the batch silently** (SSMS 22); the "completed n times" notice
  is for n > 1 (`TestExecuteRunsGoBatchesByTheEditorsRule`).

## SQL NULL in results: what each consumer writes — settled, do not re-raise

NULL's text is "NULL" wherever a result is held; `query.ResultSet`'s bitmap
(`RowSink.Row`'s `isNull`) distinguishes the string.

- **Grid**: dims only marked cells (`controls.NullSource`); Show Value of NULL is
  the plain popup.
- **Copy**: "NULL" (user's call, as SSMS).
- **Results To File (CSV)**: NULL empty, empty string `""`, 'NULL' `NULL`. Limit:
  a one-column NULL row is `""`, same as empty string.
- **Results to Text**: "NULL".
- **Export Results**: CSV/TSV as above; JSON `null` (int/float numbers, integers
  beyond ±2^53−1 strings, bit boolean, decimal/money strings;
  `sqltext.ExportKind`); XML empty element `xsi:nil="true"`, FOR XML name
  encoding, unique names, xml columns escaped. Active set, grid order
  (`query_panel_export.go`).
- **Copy As** (`query_panel_copy_as.go`): INSERT writes NULL, IN leaves it out
  (it never matches) and says so. sql_variant values go as text: the driver
  drops their base type. A real in an IN list is cast, a bare 0.1 being a float.

## CSV/TSV formula neutralization — settled, do not re-raise

Cells starting `=+-@` execute in spreadsheets (CWE-1236); quoting doesn't help,
and changing text breaks the `data import` round trip, so it's a switch
(`export.RecordWriter.NeutralizeFormulas`).

- Text cells (headers too) starting `= + - @`, tab or CR get a leading `'`.
  Numeric types (`KindNumber`, `KindDecimal`) exempt; NULL, empty, JSON, XML
  untouched.
- **TUI: on** (Tools > Options > Results; `config.ExportKeepFormulas`, inverted).
- **CLI: off** (`--csv-neutralize-formulas`): feeds pipes and import.
- Not done: stripping on import; full-width look-alikes.

## Format Document: how each language is formatted — settled, do not re-raise

`internal/format`; `internal/tui/format_document.go`.

- **Only whitespace between tokens moves** (plus keyword case). Exception:
  Lowercase style rewrites `expr AS name` as `name = expr` (author's choice,
  `sql_alias.go`). Comments, literals, quoted identifiers, `GO`, XML tags, JSON
  values are byte-exact. Parse failure: untouched, position reported.
- **A sqlcmd script is refused whole** (naming the first `:r`/`:setvar`/`!!`
  line; only sqlcmd's commands count); a surrounding SQL selection still formats.
- **Runtime token guard** (`verify`, `ErrGuard`): re-lexes and compares token
  streams; a language without a case fails closed. The XML guard is independent
  of the formatter's tree.
- **JSON: `json.Indent`**, never Unmarshal/Marshal (order, number spelling,
  escapes); `json.Valid` first (Indent can use 200 MB before erroring).
- **XML: own raw-text re-indenter**, never `encoding/xml`'s Encoder (rewrites
  prefixes, CDATA, quoting). `RawToken` checks well-formedness; own lexer matches
  end tags. Mixed-text, whitespace-only and `xml:space="preserve"` elements are
  verbatim. Fragments accepted.
- **SQL styles are switches over one layout** (`sqlStyle`, `sql_rules.go`):
  Standard upper-cases; Lowercase also moves aliases and puts main clauses alone
  (`clauseAlone`, `indentJoins`).
- **A layout pass over tokens, not a parser**: unknown statements (EXEC, ALTER
  TABLE, GRANT, …) keep line breaks. Keywords upper-cased only where they can't
  be names; identifiers never re-cased; built-ins are calls only if followed by
  `(` and not in a name position (`sqlLayout.namePos`, `sqlTableFunctions`).
  Leading commas; `;` never added/removed; no wrapping.
- Table hints upper-cased only inside `WITH (…)` (bare `(nolock)` may be TVF
  args).
- Language from extension/origin only; Save As re-derives.
- **One undo step.** A selection formats whole lines, re-indented before the
  guard (`Options.LineIndent`), then `format.Verify` on the whole document
  (selected lines may be inside a literal; SQL refuses via `sqledit.LineState`).
  Disabled for block selection and read-only.

## Accepted limitations

Known and left as they are; reopen only on a user's request.

- **Integration Services leaves out** Scale Out, SSISDB in an availability
  group, customized logging levels, the legacy msdb package store and single
  package deployment. Projects cannot be renamed: the catalog has no procedure
  for it.

- **Value tree:** a top-level FOR JSON/XML result keeps the server's
  ~2,033-character chunk rows (grid, text, export, CLI), as SSMS does. One cut
  at Max fetch rows opens in Show Value as text, or as a shorter XML tree, and
  neither says it was cut.
- **External Data Source listing:** a credential the login cannot see looks like
  none; a pre-2017 non-sysadmin (`xp_dirtree`) sees an empty listing until its
  role is known; a file with no extension offers no Query; a Windows-style
  Location on Linux shows its properties; an ALTER changing only the Location's
  letter case returns to it; a subfolder 404 then a slow re-list can exhaust the
  Details budget.
- **Databases:** size columns (`sys.master_files`) undercount FILESTREAM data.
- **Desktop pickers:** on macOS and Linux an open picker survives goSSMS's exit.
- **Dialog spacing:** `ModalDialog`'s empty rows around the buttons and
  `TreeDialog`'s minimum height are shared layout, not changed for one dialog.

## By design — not issues, do not re-raise

**SSMS parity rule:** match SSMS unless that loses data or safety, or a stated
usability reason outweighs it.

### Explorer, Details pane and dialogs

- Definition-only Details views get no artificial tabs.
- **The Details pane caches every node shown, uncapped** (`db.cache`), until
  Refresh, `Invalidate`/`InvalidateWhere`, `Forget` or `PurgeConn`.
- **Databases folder reads sizes once** (`Server.DatabaseSizes`, only with user
  databases listed); misses show `N/A`. No free space (`FILEPROPERTY` is per
  database). Azure SQL DB, Fabric SQL DB, Synapse: `N/A`; Fabric DW shows Name,
  Created, Collation, Compatibility.
- A tree-only Databases listing isn't reused by Details.
- **Dialog prefetches are serial**: parallel was measured slower (each needs a
  new TCP+TLS+login). Gating on idle connections not pursued.
- **Narrow terminal: toolbar hides buttons, never overlaps menus**
  (`MenuBar.LabelsEnd()`, `ToolbarButton.DropRank`): Meta, Live, Act.Plan,
  Est.Plan, Activity Monitor, Execute Selection, New Query, Stop, Execute last.
- **Dropdown database lists** (`database_list.go`): stored for later → all,
  incl. system and offline; acted on now → only acceptable (only Backup). Don't
  unify. Backup opened on a database swaps the list asynchronously, so
  `setDatabaseItems` keeps a missing selection at the front; any future narrowed
  dropdown needs the same.
- `indexOf` with a sentinel suits fixed vocabularies and New-X defaults; for
  server-supplied names use `PreservedValue`/`ChangedTo`
  (`TestIndexOfSentinelListFallsBackToSentinel`).
- Merging the two user-mapping page builders is a non-goal (shared part is
  `propsheet.BindGridDetail`).
- **`Ctrl+Z` on a PropertySheet reverts the page** (`RevertPage`,
  `Form.Revert`), handled before the zone switch, but the focused row gets first
  refusal (`focusedRowHandles`) for `propsheet.EditorRow`
  (`prop_grid_helpers.go`, `type_props.go`, `agent_job_step_panel.go`). An edited
  `InputField` undoes and keeps the key when history is spent. A new row type
  with its own `Ctrl+Z` and no `KeyHandler` needs another key.
- **Hand-rolled dialogs share one focus ring** (`ButtonRowKey`): button row is
  one Tab stop, the focused widget gets keys first. Accepted: Enter on a
  Find/Replace checkbox toggles; Up/Down leave the button row (not in
  `ListDialog`). Options, Log Search, Filter Settings, Connection Profile use
  `propsheet.FormDialog`.
- A combining mark doesn't shift rows; only `tmux capture-pane -p` text looks so
  (`TestGridCombiningMarkKeepsSeparatorColumn`).
- **Fabric SQL database (edition 12) is kept apart from Azure SQL DB (5).**
  `explorerSupport` applies Azure exclusions to 5 only; 12 gets just the
  `IsDatabaseScoped` branch. Change only after a live walk
  (`docs/testing.md` § Environment). Pinned by the `fabric-sql-database` rows in
  `TestExplorerRootSupportUsesEditionNotConnectionHostname` and
  `TestExplorerFeatureMenusKeepManagedInstanceAndFabricDistinct`.
- XE cursor restoration stays apart from DataGrid's keyed refresh: its mutable
  source, keyed columns, collapsed-group fallback and follow-tail block
  substitution. No second grid or presenter.
- Classic does not draw hotkey letters, shadows, double frames, gradients, the
  menu icon gutter, hovered-item and completion-popup borders, or the red `N` of
  `N'…'`; its highlighter makes one run per punctuation token. Norton does not
  draw hotkey letters, shadows or double frames, and its drop-down lists have no
  frame, so field brackets show beside them.
- Bolding the current database rebuilds the tree per database change (~7 ms at
  33k rows). Snapshots are not bolded.

### Objects, scripting and Restore

- **Hypothetical indexes are scripted as a comment and shown marked**; Delete
  works; the full-text key picker omits them.
- **Shrink Database unticked scripts bare `DBCC SHRINKDATABASE (N'db')`**, ticked
  `(N'db', N)`; no TRUNCATEONLY/NOTRUNCATE (SSMS 21; Microsoft's doc is wrong).
  WAIT_AT_LOW_PRIORITY rows (2022+) are a gossms extra.
- **A log's UNLIMITED shows as 2097152 MB** (stored as 268435456 pages), as SSMS
  21.
- **`masterMappableNames` swallows read errors** (needs master permission); an
  empty picker becomes a refusal. `DEFAULT_DATABASE`/`LANGUAGE` are refused for
  cert/key-mapped logins.
- No per-file Restore destinations. gosmo `restore_plan.go` rules: set number
  only from `BackupHeader`/`BackupInfo.SetNumber`; preview and MOVE share
  `RestoreRelocation.Moves`; `RestoreOptions.FromHeader` sets both.
- Server GRANT's `USE master;` doesn't strand pooled connections (TDS
  `ResetSession`).

### SQL Agent

- **Job History shows the 100 latest job-level runs** across all jobs, not each
  job's latest.
- Dropping a login can't orphan a job (refused); a schedule's owner can be
  dropped. Orphaned job owners come from restored msdb or removed AD principals.
- `sp_delete_jobstep` resets references to the deleted step **and to the one
  after it** to quit (it renumbers first, then clears by the deleted number),
  hence `ReorderSteps`' repair and `loosenedByDelete` (`TestLiveJobSteps`).
- **The step dialog edits T-SQL, CmdExec, PowerShell and SSIS**; replication and
  Analysis Services steps open read-only. An SSIS command is `dtexec`'s arguments
  as text: Choose Package writes a new one from Execute Package's options, and
  does not read the one there back into them. On Linux only T-SQL is offered: msdb
  accepts the others there, but Agent has no subsystem to run them.
- A step's proxy the login is not granted has no name to it, only an id: the step
  dialog shows "Proxy 9 (not granted to this login)". msdb refuses the owner any
  edit or move of such a step but taking it off the proxy (Msg 14516).
- **A job's last step is saved quitting where it says "Go to the next step"**
  (`markLastJobStep`; Agent fails the job otherwise), as SSMS does but noted on
  the page, not asked. A stored last step that quits is left so when a step is
  added after it: the new one runs only once that is changed.
- Job Properties > Steps is one transaction. The job's start step follows its
  step through inserts, moves and deletes, except that a job starting at step 1
  starts at a step inserted first, and one whose start step is deleted keeps the
  number, or goes to step 1 when that is past the last step. Previous/Next in the step dialog keep the
  edits of the step they leave, as OK does.

### Query windows and results

- **Session differs from SSMS three ways**: closing mid-run cancels and ends the
  session unasked; a lost session disconnects rather than reconnecting on F5
  (Options > Results > "Reconnect when the connection is lost", off by default,
  dials a new session at once instead, saying that the old one's temp tables,
  SET options and transaction are gone: in Messages after a run, in the alert
  or status bar after Query > Commit/Rollback; close/quit never redial);
  commit-on-close loop is bounded by starting `@@TRANCOUNT`. If the post-run
  state read fails, close/reconnect/quit re-read only state, else ask "may have
  uncommitted transactions". Scripts are never retried.
- **`ARITHABORT ON` as SSMS** (`query.Open`), so plan cache keys match
  (`TestLiveSessionOpensWithArithAbortOn`).
- **`sql_variant` renders from its value** (go-mssqldb drops the inner type;
  `query.appendVariant` infers). Accepted: decimal-looking varbinary shows as
  text; `date`/`time` show as datetimes, GUID as wire hex, money 4 decimals
  (`TestLiveVariantCells`). Fix belongs upstream.
- **Grid/Text results are unlimited by default** (as SSMS). Opt-in cap
  `config.MaxFetchRows`/`query.WithMaxRows` (`docs/db-rules.md` § Query
  execution). Don't make it default.
- Meta block is grid-only, applies next run; don't thread `ColumnTypes` through
  the sink.
- **Results To File writes only on a clean run** (stop or any error discards,
  `csvSink.finish`; `TestCSVSinkFinishKeepsTheFileOnStopOrError`), unlike SSMS.
  The row cap is a notice, so capped runs are written.
- Cell-viewer popup is unhighlighted; `<>`, `{}`, `[]` values open as a value
  tree (`cell_value.go`, `value_tree_dialog.go`), whose Open in New Window, and
  a value over 100 KB, invalid or with nothing to expand, give a panel with
  XML/JSON highlighting.
- **Redo stack is uncapped in bytes, `applyStep`'s slice unguarded, on purpose**
  (`editor_undo.go`, `TestEditorRedoStackBound`): a redo cap would drop history
  (undo cap bounds it); a clamp would hide corruption.
- **Editor expands tabs in code, never in data** (`sqledit.TabData`,
  `editor_tabs.go`). **Author's call.** Tabs in literals/quoted identifiers stay;
  non-T-SQL editors keep all; kept tabs draw as fixed blanks; Tab types spaces.
- `appendValue`'s `case float32` is unreachable but kept.
- **float/real keep shortest round-trip digits, not SSMS's 15**
  (`TestFormatFloatRoundTrips`); exponent form matches SSMS.
- `scanPlanXML`'s append isn't live-testable (one row per showplan set,
  `TestLivePlanEveryShowplanSetHoldsOneRow`):
  `TestScanNextKeepsEveryShowplanRow`.
- "Columnstore Scan", not "Columnstore Index Scan" (`DisplayOp`, tile width);
  display only.
- **Completion Enter breaks the line where committing changes nothing; Tab always
  commits.** A non-keyword already equal under collation is `Soft`
  (`softenExactMatches`). Enter commits a keyword at an alias position (`FROM t
  WH⏎` → `WHERE `; alias without `AS` needs Esc first). With nothing typed
  keywords are Soft; full `from⏎` commits `FROM `
  (`TestSQLKeywordCompletionKeepsFullyTypedKeywords`,
  `TestSQLKeywordCompletionEnterCommitsAtAliasPosition`). Statement-final words
  (`statementFinalWords`) and fully typed template keywords (`BEGIN`, `PIVOT`,
  …) are Soft.
- Completion brackets when needed or after a typed `[` (`bracketNameParts`;
  typed parts and table variables untouched). Before a `]` nothing is Soft.
- **DDL offers the kind the place takes, or nothing** (`sqlparse/ddl.go`,
  `completion_ddl_positions.go`): FK targets local tables; index may be on a
  view; `NOCHECK CONSTRAINT` lists checks and FKs; no-name places never offer
  tables; `CREATE TABLE` constraints see later columns; filtered-index `WHERE`
  gets columns and operators; index/trigger insertion adds `ON` unless present;
  `DROP INDEX` omits key-backing indexes. Other name kinds load lazily
  (`completion_ddl_names.go`), omitting what the server refuses (`ddlRefused`;
  non-empty schemas stay in `DROP SCHEMA`). `CREATE`, `GRANT ON SCHEMA::`, `ALTER
  AUTHORIZATION` list empty schemas. `ALTER AUTHORIZATION` omits fixed owners; a
  fixed server role there kills the session on 2025 (17310): don't probe.
  `ENABLE`/`DISABLE TRIGGER` without preceding `;` gets no names.
- **`SET` options come from code tables** (`sqlparse/setting.go`,
  `completion_settings.go`), run on 2016/2017/2025; other gates follow docs. `=`
  is part of the name where required; no numbers or languages offered.
  `SCOPED CONFIGURATION` and parenthesised options (`option_list.go`,
  `completion_option_lists.go`) likewise. Rebuild lists both compressions.
  An XML or spatial index's `ONLINE`/`IGNORE_DUP_KEY` offer only `OFF` (`ON` is
  refused); a vector index's `METRIC`/`TYPE` strings aren't offered.
  `QUERY_STORE = OFF (FORCED)` omitted (2017 GDR refuses).
- Catalog names with control characters aren't offered (`hasControlChar`).

### Activity Monitor

- **Activity Monitor's tab bar is a slice**: `visibleTabs()` filters
  `amAllTabs`; `amTabLabels` and scroll arrays stay indexed by `amTab` (size
  `amTabCount`). `setTab` is the one gate; a conditional tab only needs a skip
  in `visibleTabs`.
- **Activity Monitor DMV reads live in gosmo** (`Server.PerformanceCounters`,
  `WaitStats`, `FileIOStats`, `MemoryClerks`, `Schedulers`, `RequestActivity`,
  `HostCPU`, four `TempDB*`), behind `internal/activity.Source`, so
  `TestLiveVersionSweep` runs them on every major. gossms keeps the monitoring
  opinions (counters, benign-wait list, categories, rates, stores) and the
  Block/Sessions helper procedures (§ Command-line monitoring and Extended
  Events).
- **The Instance tab charts scale by the server's 15 s window**, not the refresh
  rate; `activity.Poller` keeps pre-aggregated sources out of `rates.go`. IO
  ceilings are section-bar KPIs (MI reports a fixed limit, not a series). Tab
  and poller are MI-only: `sys.server_resource_stats` isn't on SQL Database.
- **Progress rides on the activity collector** (its rate and Pause), like Waits.
  Backup, restore, DBCC and rollback show before they report a percentage;
  other statements only once they do.
- Block tab listing its own session is intended; `spid <> @@spid` **rejected
  (author's call)**.
- `sp_block`'s `cross apply dm_exec_sql_text` and no `ecid = 0` filter stay
  (**author's call**; proposed fixes not reproducible).
- `VIEW SERVER STATE` is probed once per collector, so Retry asks again.
- `counterInstances` (`""`, `_Total`) drops no read counter; no `IS NULL` arm.
- **Cache hit ratios are `cntr_value / base`, no delta** (`cntrFraction`): the
  buffer ratio is already a window, plan cache `_Total` sums resetting stores
  (deltas read 100%+). "Always 99.9%" is the engine.
  `TestNeitherCacheHitRatioIsReadAsADelta`. No `prev` arm.

### Code and dependency hygiene

- **Splitting `internal/tui` into packages is closed** (`App` dependency cuts
  through). File splitting is `CLAUDE.md` § Coding conventions.
- `mssql.ServerError` is fatal-only, so `IsRetryable` treating it as retryable is
  right.
- `App.fanOut` (`safego.go`) is the one pool outside `safego`, via
  `loop.Runner.FanOut`.
- `StackedHistoryChart.Draw` stays (advertised API). `widgets.SpinnerByName`
  (tuikit API) and `config.UseTrackedQueries` stay in production files.
- Five U1000 suppressions in `clipboard_host_test.go`/`dialog_gesture_test.go`
  are reflection fixtures.
- `gate.AlterAnyLinkedSrv`, `gate.CreateTable` unused deliberately.
- **`fileutil.WithLock`: portable O_EXCL files**, no flock/GOOS.
  - Stale `.lock` (> `lockStale` 10 s) removed only under `.lock.break` after
    re-check; release removes only its own token.
  - Starvation: after `lockPriorityAfter` (100 ms) a waiter creates `.lock.wait`
    (one at a time). Jitter and FIFO declined.
  - `lockWait` (2 s) is time unchanged (stat only; reading blocks remove on
    Windows); `lockMaxWait` (10 s) gives "busy". Raising/ageing declined. Release
    retries removal (antivirus).
- `InputField.HandleKey` claims all its keys, edges included (tuikit
  `ARCHITECTURE.md` § Widgets and grids).
- **An open Show Value popup swallows all clicks until Esc/Close** (modal
  `core.Overlay`).
- `sqlparse.unquoteIdent` keeps its own unquoter (leaf package; closed
  identifiers only).
- **Duplication left on purpose** (`dupl -t 90`):
  - View vs procedure OE menus (`explorer_objects.go`), until a third kind.
  - Dashboard chart sections (`history.go`, `tempdb.go`, `instance.go`).
  - Max-size text: CLI (`db_files.go`) vs Database Properties differ in format.
  - Full-text/rule/default pages, key-signature pair, detail-browser
    `filterObjects` loops: helpers would need > 4 parameters.
  - LogViewer vs XEventViewer beyond `newViewerPanel`.
  - gosmo: struct scans, Add/Drop twins, `Create*` exec+wrap (only read-back
    shared, `createdByName`).
  - tuikit: palette tables; `newTestEditor` in both repos (import cycle).
- **Shared mechanics live in tuikit.**
  - *Declined:* planview trees as `TreeDiagram`/`TreeView` options;
    `core.AlignKV`; `BarChart.Legend`; per-caller section-bar style;
    `lastAbsorbs` on `SplitColumns`; `layout.Shell`; `Viewport.StartPan`/`PanTo`;
    clamping `LinePane.Wheel`; stable-permutation helper and host placeholder set
    (fixed: `""`, `…`, `...`, `N/A`, `-`, `—`); "Enter always presses default".
  - *Author's calls:* End in canvas keeps column; Shift+Wheel vertical over
    `LinePane`; menu toggles `✓`/blank (`MenuTick`), toolbar toggles bold
    `StyleMenuSelected`; Restore headings bold; AG dashboard uses
    `ChartHeading`; panics finish a task with `loop.ErrTaskPanicked`; `Task`
    fields exported, UI-goroutine-only.
  - *Rules (each a shipped bug):* open dropdown before `ConsumeOutsideClick`;
    non-`Button1` in dialog returns false (`RingMouse`); Tab skips greyed,
    Up/Down move only if declined; buttons-only dialogs wrap/clamp
    (`ButtonsKey`); `Cancelled` only for failure after Cancel, never panic;
    panic releases single-flight latch and spinner (`GoOnce`/`Tick`); late result
    for a reopened showing dropped (`goPageActionOnce`); unregistered dialog
    never drawn (`dialogs.Lazy`); Ctrl+Enter is `KeyEnter`+`ModCtrl` or bare LF
    (`IsCtrlEnter`, not in `NormalizeKey`: Ctrl+J); `FormatBytes` rounds before
    choosing unit.
  - *Stays in gossms:* clipboard target, menus/status wording, Group by Schema,
    filters, hints, per-node `latest`, drag rules, bucket-time meaning, Apply
    order, Query Store `ReasonOnly`, task messages.
- **Package-level `var`s aren't state to refactor**: sentinels, regexps, tables,
  test seams, plus documented process-wide ones (`config.Tracked`,
  `db.entraCache`/`entraUsed`/`deviceCodePrompt`, `savesInFlight`,
  `clipboard.methodOnce`, gosmo `browserReplies`, `version.*`, tuikit
  `theme.active`, `defaultIndentWidth`, `blockClip`).
- **Contrast floor holds in every palette; exemptions only for fidelity** (MC
  Retro menu 3.18; Classic selection 2.9, dim text 3.3, chart, from SSMS 2012;
  Norton 2.17–3.3; `paletteStyleFloor`). Default DialogAccent 86,156,214,
  DialogError 244,135,113; Light 0,106,177, dim 105; mc skins MenuTextDim Black,
  `DialogDim`/`DialogRed` off-palette where no VGA colour reads.

### Distribution

- Credentials: Homebrew `HOMEBREW_TAP_DEPLOY_KEY` (write deploy key on
  `radix29/homebrew-tap`); APT `APT_REPO_DEPLOY_KEY` (on `radix29/apt`, Pages
  https://radix29.github.io/apt) and `APT_REPO_GPG_KEY` (RSA-4096,
  `468B0CE5FFDEE82439741EC393F25CAB61497D93`; public `gossms.asc`). See
  `.github/workflows/release.yml`.
- **Launchpad PPA rejected**: no network in builders, Ubuntu Go too old.
  (`go mod vendor` does resolve `replace ../gosmo`.)

## Release workflow

`homebrew` and `apt` jobs guard against pushing nothing (stage first, compare to
index) and end in a **Verify** step against the remote: tap — every URL in
`Formula/gossms.rb` points at `releases/download/<tag>/`; apt — both `.deb`s in
`pool/`, `Version:` in each `Packages`, `Release`, `InRelease`, `Release.gpg`.

- Verify uses `git`, never HTTP (stale caches).
- Verify is a separate step: the push step `exit 0`s when nothing to do.
- The formula is binary, with no `version` line (`brew audit --strict`).

## Progress dialog: what is deliberately out of it

Confirmed writes from OE, Details, Always On, Agent, Log Viewer, Query Store and
Activity Monitor run behind `dialogs.ProgressDialog` (`App.runWithProgress`), as
do the unconfirmed half of toggles and unconfirmed Agent writes (250 ms reveal
delay). Not: Properties and New … (own spinner/Cancel; closing would hide partial
apply results), Back Up and Restore (percentage view), Script.

## Details pane: the "Not connected" branch — settled, do not re-raise

`ShowNodeDetails`' branch (`detail_browser.go`) is defensive, unreachable today,
kept: nodes use their root's connection, and `App.disconnect` closes, purges and
removes the root. Staged, it shows one `Status | Not connected` row and drops
previous state
(`TestShowNodeDetailsNotConnectedDropsThePreviousNode`).

## Agent schedules: identity is the id — settled, do not re-raise

Schedule names aren't unique; by a shared name attach/update/delete fail Msg
14371 (detach works).

- **Everything works by `schedule_id`** (`nodeData.AgentScheduleID`,
  `ScheduleByID`, `findAgentSchedule`; New Schedule uses `withCreatedHandoff`).
  `ScheduleByName` returns `ErrAmbiguous`.
- Duplicate labels stay identical in OE; the detail pane distinguishes.
- New Schedule still refuses a taken name (SSMS allows it).

## Command-line argument parser: hand-written — settled, do not re-raise

`internal/cli/args` over `internal/cli/spec`, not Cobra: help and `agent schema`
print the same data, so they can't drift (`docs/cli.md` § Syntax).

## Command-line safety and output — settled, do not re-raise

Contract: `docs/cli.md`. Turned down alternatives:

- **Classifier = leader rule + keyword floor** (class raised by any word token
  outside literals/comments/quotes: DML → write, DDL → ddl, `KILL`, `BACKUP`,
  `GRANT`… → admin), since the splitter cuts only at known leaders and would fail
  open. Over-classification accepted, word named. `statementLeaders` not extended
  (affects Ctrl+Enter, Format). `LOGIN` isn't a floor word; CREATE/ALTER/DROP of
  an administration object is admin anywhere.
  - `master.dbo.xp_…` stays `read`, `dbo.xp_…` elsewhere `write` (a user
    database's `dbo.xp_msver` runs its own; master runs the system one;
    `readProcedure`).
- **The rollback hole is reported, not refused**: a proc's `COMMIT` ends the
  wrapping transaction → `SQL_ERROR` "the script ended the wrapping transaction".
  Refusing `EXEC` would make rollback useless for testing procedures.
- **csv/tsv carry no envelope**: stdout rows only, summary to stderr, status via
  exit code; all sets in Results To File layout. TSV uses CSV quoting with tabs.
- **`--out-file`**: format from extension (`.csv .tsv .jsonl .json .md .txt`),
  independent of `-o`; no limits; temp file, discarded on error; existing file
  needs `--force`.

## Command-line discovery and the agent guide — settled, do not re-raise

Contract: `docs/cli.md` § Discovery, § Commands, § Agent guide.

- **One-part names resolve across schemas, not as `dbo`**: several = exit 2
  listing them; none = NOT_FOUND with suggestions; catalog collation, no Go
  case-folding.
- **`object definition` is a record with one verbatim field** (`=== DEFINITION (n
  lines) ===`), not a result set (would clip/flatten). Encrypted/CLR:
  `definition: null` + warning, exit 0.
- Guide format is `--output` (markdown default, `-o text`); `-o json` is
  `sections[]{id,title,body}` outside the envelope. No `--format`.

## Command-line storage reporting — settled, do not re-raise

Contract: `docs/cli.md` § Storage.

- **`db space`/`table-sizes` reproduce `sp_spaceused`** (`Database.SpaceReport`,
  `TableSizes`), differing by design from the TUI's `TableSpaceUsedAll`.
- **Log figures from `dm_db_log_space_usage` and `dm_db_log_info`** per database,
  not DBCC. VLFs need 13.0.5026 (else NULL + warning). Both need **VIEW SERVER
  STATE** (else exit 9).
- Warning thresholds are fixed (file free < 10 %, ≥ 90 % of `max_size`, percent
  autogrowth, volume free < 10 %, `log_reuse_wait_desc` ≠ NOTHING), one per row
  and reason. `--max-free-pct` filters; no `--warn-free-pct`.

## Command-line writes and server configuration — settled, do not re-raise

Contract: `docs/cli.md` § Server configuration, § Writes.

- **`--allow`/`--dry-run` are per writing command** (`writeOptions()`), not
  global; gated before connecting (`BLOCKED`, exit 7). Dry run needs `--allow
  admin` too.
- **Dry run is `STATUS: OK` + `dryRun: "true"`**, not a new status; `tsql` is
  gosmo's exact `WithScript` batch plus `planned_change`. Writes always carry
  `dryRun`.
- **Risky override is `--accept-risk`**, not `--force` (which means overwrite
  `--out-file`).
- **Defaults are the engine's, per major, in gosmo**
  (`ConfigurationOption.Default`/`HasDefault`), not Setup recommendations.
  Unknown options: NULL + warning, excluded from `--non-default`, `reset` exit
  11. `--non-default` compares configured values.
- **`db set` maps keys to gosmo calls through a fixed table**, never raw `ALTER
  DATABASE … SET` passthrough. In order, no transaction, first failure exit 5.
  `--rollback-immediate` needs `--confirm <db>`. `USER_ACCESS`, `OFFLINE`,
  `ONLINE` not offered.

## Command-line plans, scripting and data — settled, do not re-raise

Contract: `docs/cli.md` § Execution plans, § Scripting, § Data.

- **`plan actual` is `query run` with plan capture**, same gate and core, counts
  rows (`result_sets`) instead of returning them. `plan estimated` has no
  `--param` (SHOWPLAN plans only the EXEC).
- **One Script As in headless `internal/scripting`** (TUI and CLI map onto it; no
  parity test). `script object` takes no options, writes via `--script-file`.
  `create-or-alter`, `--include-*` not offered.
- **`script db` is Script Database As**; `--objects [--include-permissions]` is
  CREATE-only over `ScriptDatabaseObjectList`, no selection/data/DROP.
- **Generate Scripts dialog streams data and names omissions**: unselected
  dependencies warned, not added; FKs/triggers follow tables; asks for a file;
  edge tables, history rows, AE and masked columns omitted by name. Exact except
  `float32` vector components < 0.01. Line breaks as `NCHAR`. No snapshot read or
  disabled triggers.
- **`--where`/`--order-by` are spliced then the whole statement classified** (one
  read SELECT, one batch, else exit 7; each ends at a line break). `--columns`
  matched to the catalog. No expression parser.
- **`data import`: bulk copy, KEEPNULLS always, CHECK_CONSTRAINTS on**
  (`--no-check-constraints` off). `.csv .tsv .jsonl` only (`--in-format` for
  stdin). Computed, rowversion, GENERATED ALWAYS skipped. One batch;
  `--truncate-first` can't share it, so `ddl` + `--confirm`, and a failed load
  leaves it empty.
- `agent context` omits table rights for `data` (database probe can't know them;
  refusal is exit 9). SHOWPLAN and VIEW DEFINITION are listed.

## Command-line monitoring and Extended Events — settled, do not re-raise

Contract: `docs/cli.md` § Monitoring, § Extended Events.

- **`monitor sessions`/`blocking` read `ActiveSessions`, never the TUI procs**
  (`sp_WhoIsActive` is GPL-3.0, so gossms-only; a read command must not install,
  and using one only if present would vary columns). Chains are a pure gossms
  function.
- **No `monitor waits --reset-baseline`** (server-wide wipe); `--interval` diffs
  two reads. Benign list/categories from `internal/activity`.
- `monitor top-queries` ranks; `plan cached <handle>` fetches one plan via
  `dm_exec_text_query_plan`.
- **`xevent capture` is `admin`** (creates a server object).
- It makes its own ring_buffer session per run, dropped on every exit;
  `max_events_limit` = `--max-events`, truncation reported. gosmo templates plus
  gossms `errors` (severity ≥ 11), minus Count Query Locks. Server-side predicate
  only.

## Command-line administration — settled, do not re-raise

Contract: `docs/cli.md` § Security, § Agent jobs, § Maintenance, § Writes,
§ Audit log.

- **Class is what `query run` gives the T-SQL**: backup, restore (incl.
  verify-only), checkdb, grant/deny/revoke, role membership, job start/stop, db
  create/drop are `admin`; index-rebuild, update-stats (`sp_updatestats`,
  `sp_createstats`, `ddlProcs`) are `ddl`. "Class follows server change"
  rejected (a `read` profile could run hours of I/O).
- **`--confirm <name>` for what overwrites or destroys:** `db drop`, `job delete`,
  `monitor kill` (takes spid), `db set --rollback-immediate`, `data import
  --truncate-first`; `maint restore` whenever the target exists, `--replace` or
  not (except diff/log onto RESTORING); `backup --init`; grant/deny/revoke only
  when it would drop column entries no opposite statement restores. Not other
  grants, role membership or job start/stop (reversible; use `--dry-run`).
  `--close-connections` never substitutes.
- **`maint restore` restores one set per call** (no chains/PITR; chain with
  `--norecovery`). Multiple sets without `--file-number` is exit 2.
  `--move-to-default` names `<db>_<logical><ext>`. System databases and occupied
  paths refused. **No REPAIR on `checkdb`, ever**; corruption is exit 0 with a
  warning naming the repair level.
- **Audit log is always on; an unrecordable write isn't made.** One JSON line per
  call above `read` and per refusal. No opt-in or opt-out (an agent could set
  it). T-SQL and values hashed. Rotates at 10 MiB to `.1` under the append lock;
  failed rename fails the append.

## File modes: new files honour the umask — settled, do not re-raise

- New files from `fileutil.WriteAtomic`/`CreateAtomic` get `perm &^ umask`;
  existing keep their mode capped at `perm` (`modeFor`). No chmod after
  `CreateTemp`. The umask is probed by creating a file (`probeUmask`), not
  `syscall.Umask` (POSIX-only, racy); failed probe = no mask.
- **`RemoveStaleTemps` may delete a user's `x.sql.tmp123`** older than
  `StaleTempAge`; accepted, since leftovers of `config.json` hold encrypted
  passwords.

## Go version

Declined: lowering the `go` directive for distro Go.
