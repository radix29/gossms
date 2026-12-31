# Plan: SqlPackage in pure Go

Status: questions settled 2026-12-31 (§ Settled questions, S1–S7).
W01 (`gosmo/dac/testdata/README.md`), W02 (`gosmo/dac/dacpac`), W03
(`gosmo/dac/model`), W04 (`gosmo/dac/bcp`) and W05 (`internal/cli/sqlpackage`,
`gosmo/dac`) done 2026-12-31, and with them phase 1; W06 (`gosmo/dac/ddl`) the
same day. Next: W07. Facts it rests on: `docs/sqlpackage-format.md`.

Goal: `gossms sqlpackage …` first, then the SSMS wizards in the TUI. The logic
is a public part of gosmo; gossms parses the command line and draws. No CGO, no
.NET, DacFx, sqlpackage or bcp at run time. Packages interoperate with
Microsoft's in both directions.

## Decisions the plan makes

1. **The model is a generic element graph with typed views over it**, as the
   file format is. An element we do not know is kept, reported, and never
   silently dropped.
2. **Fail closed.** Extract, Export, Import and Publish stop, listing every
   object they cannot carry faithfully, before anything is written. Leaving
   objects out takes an explicit option. The same holds for an attribute of a
   supported object, such as change tracking on a table.
3. **One DDL generator, from the model.** Import, Script and Publish all start
   from a file, so gosmo's `Scripter`, which reads the live catalog as it
   writes, cannot serve them. It stays as an independent cross-check in tests.
4. **Comparison is its own package**, knowing nothing of deployment, so the
   later Schema Compare in gossms uses it directly.
5. **No T-SQL parser.** Module heads get a small parser, module text a token
   comparison, expressions the server's own normaliser (§ Comparison).
6. **Microsoft's sqlpackage is the test oracle**, never a dependency.

## Feature matrix

v1 = in the W steps below. Later = wanted, after v1. Never = with the reason.

### Actions

| Action | Mark | Reason |
|---|---|---|
| Extract | v1 | the model writer everything else needs |
| Export, Import | v1 | the first goal |
| Script, DeployReport, Publish | v1 | needed; after Import, on the same generator |
| DriftReport | v1 | small once comparison exists; needs registration in msdb |
| Inspect *(ours)* | v1 | offline contents, checksum and row check of a package |
| Compare *(ours)* | v1 | the comparison result itself, as text or JSON |

### Parameters

| Parameter | Mark | Reason |
|---|---|---|
| `Action`, `SourceFile`, `TargetFile`, `OutputPath`, `OverwriteFiles`, `Properties`, `Variables`, `Profile`, `DeployScriptPath`, `DeployReportPath`, `Quiet`, `MaxParallelism`, `Help`, `Version`, `@file` | v1 | core |
| `Source…`/`Target…` `ServerName`, `DatabaseName`, `User`, `Password`, `Timeout`, `EncryptConnection`, `TrustServerCertificate`, `HostNameInCertificate`, `ConnectionString` | v1 | connection; password handling is S1 |
| `AccessToken`, `TenantId` | v1 | gosmo already signs in with Entra; `AccessToken` needs a new option there |
| `Diagnostics`, `DiagnosticsFile`, `DiagnosticsLevel` | v1 | our own log lines, not Microsoft's text |
| `ModelFilePath` | v1 | Import/Publish with an edited model; trivial, and useful for support |
| `UniversalAuthentication` | later | interactive sign-in is refused on the command line today (`docs/cli.md`) |
| `ReferencePaths` | later | composite projects |
| `AzureKeyVaultAuthMethod`, `ClientId`, `Secret` | later | only for Always Encrypted data migration |
| `AzureCloudConfig` | later | sovereign clouds; no way to test |
| `DiagnosticsPackageFile` | never | Microsoft's support format |
| `ThreadMaxStackSize` | never | a .NET stack setting; accepted and ignored with a warning |

### Properties

Defaults are Microsoft's throughout; only the Deploy and Upgrade dialogs differ, in column order (S7). An unknown
`/p:` is an error. An unknown element of a publish profile is a warning, since
Visual Studio writes some of its own. A "later" or "never" property is accepted
at its default value and refused at any other.

| Property | Mark | Reason |
|---|---|---|
| **All actions:** `CommandTimeout`, `LongRunningCommandTimeout`, `DatabaseLockTimeout`, `HashObjectNamesInLogs` | v1 | plain settings |
| `Storage` | never | our memory model differs; accepted and ignored with a warning |
| `AzureStorage…` (5), `AzureSharedAccessSignatureToken` | never | Parquet to blob storage, for Synapse and Fabric |
| **Extract:** `ExtractAllTableData`, `TableData`, `CompressionOption`, `DacApplicationName`, `…Description`, `DacMajorVersion`, `DacMinorVersion`, `ExtractApplicationScopedObjectsOnly=True`, `IgnoreExtendedProperties`, `IgnorePermissions`, `IgnoreUserLoginMappings`, `VerifyExtraction` | v1 | |
| `ExtractReferencedServerScopedElements` | v1 | logins of mapped users; audits and credentials later |
| `ExtractTarget` = `File`, `Flat`, `ObjectType`, `Schema`, `SchemaObjectType` | later | cheap once the generator exists; overlaps Generate Scripts |
| `ExtractTarget=SqlProject`, `ScriptSortElementsByName` | later | after the file targets |
| `ExtractUsageProperties` | later | statistics nobody reads back |
| `ExtractApplicationScopedObjectsOnly=False` | later | server objects |
| `TempDirectoryForTableData` | v1 | accepted; unused unless spooling is on (§ Large data) |
| **Export:** `TableData`, `CompressionOption`, `VerifyExtraction`, `TargetEngineVersion` | v1 | |
| `VerifyFullTextDocumentTypesSupported`, `IgnoreIndexesStatisticsOnEnclaveEnabledColumns` | later | follow full-text and Always Encrypted |
| **Import:** `DatabaseEdition`, `DatabaseServiceObjective`, `DatabaseMaximumSize` | v1 | the `CREATE DATABASE` options of Azure |
| `DisableIndexesForDataPhase`, `DisableParallelismForEnablingIndexes`, `RebuildIndexesOfflineForDataPhase`, `PreserveIdentityLastValues` | v1 | |
| `ImportContributors`, `…Paths`, `…Arguments` | never | loads .NET assemblies |
| **Publish safety:** `BlockOnPossibleDataLoss`, `BackupDatabaseBeforeChanges`, `AllowTableRecreation`, `AllowIncompatiblePlatform`, `VerifyDeployment`, `TreatVerificationErrorsAsWarnings`, `DeployDatabaseInSingleUserMode`, `IncludeTransactionalScripts`, `AllowUnsafeRowLevelSecurityDataMovement`, `VerifyCollationCompatibility`, `BlockWhenDriftDetected`, `UnmodifiableObjectWarnings` | v1 | the point of the tool |
| **Publish scope:** all `Drop…NotInSource` (8), `DoNotDropObjectType(s)`, `ExcludeObjectType(s)` | v1 | |
| **Publish comparison:** `Ignore…` for whitespace, comments, keyword casing, semicolons, quoted identifiers, ANSI nulls, column order, column collation, index options, padding, fill factor, lock hints, identity seed, increment, not-for-replication, authorizer, default schema, permissions, role membership, extended properties, table options, trigger state and order (DML, DDL), `WITH NOCHECK` (check, foreign key), partition schemes, partition options, placement on a partition scheme, filegroup placement, file size, file path, login SIDs, user settings objects; `CompareUsingTargetCollation` | v1 | each is one row of the option table |
| `IgnoreFullTextCatalogFilePath`, `IgnoreRouteLifetime`, `IgnoreCryptographicProviderFilePath` | later | with their object types |
| `IgnoreSensitivityClassifications` | v1 | with classifications, phase 8 |
| **Publish script:** `CreateNewDatabase`, `GenerateSmartDefaults`, `ScriptDatabaseOptions`, `ScriptDatabaseCollation`, `ScriptDatabaseCompatibility`, `ScriptNewConstraintValidation`, `ScriptRefreshModule`, `ScriptDeployStateChecks`, `CommentOutSetVarDeclarations`, `DoNotEvaluateSqlCmdVariables`, `DisableAndReenableDdlTriggers`, `RestoreSequenceCurrentValue`, `PreserveIdentityLastValues`, `PerformIndexOperationsOnline`, `ScriptFileSize`, `PopulateFilesOnFileGroups`, `IgnorePreDeployScript`, `IgnorePostDeployScript`, `RegisterDataTierApplication`; the Azure `Database…` three and the data-phase index three | v1 | |
| `DoNotAlterReplicatedObjects`, `DoNotAlterChangeDataCaptureObjects` | v1 | true only: such objects are refused. False is later |
| `IncludeCompositeObjects`, `NoAlterStatementsToChangeClrTypes`, `AllowDropBlockingAssemblies`, `IsAlwaysEncryptedParameterizationEnabled`, `EnclaveAttestation…` (2) | later | composite projects, CLR, Always Encrypted |
| `AllowExternalLibraryPaths`, `AllowExternalLanguagePaths` | never | R/Python/Java libraries; unused in gossms |
| `AdditionalDeploymentContributor…` (3), `RunDeploymentPlanExecutors` | never | loads .NET assemblies |
| `DoNotDropDatabaseWorkloadGroups`, `DoNotDropWorkloadClassifiers`, `IgnoreDatabaseWorkloadGroups`, `IgnoreWorkloadClassifiers` | never | Synapse |

### Object types

v1 A comes with the first Import and Extract, v1 B in phase 5, v1 C in phase 8,
before Publish. Until its phase, a database holding such an object is refused
with a list.

| Type | Mark | Reason |
|---|---|---|
| Schemas, tables, columns (identity, computed, sparse, column set, masked, rowguid, collation), alias types, table types | v1 A | |
| Primary key, unique, foreign key, check, default constraints; trusted and disabled state | v1 A | |
| Indexes: rowstore, filtered, included, columnstore, XML, spatial, view indexes; compression; statistics | v1 A | |
| Views, procedures, functions, DML and database triggers | v1 A | |
| Sequences, synonyms, rules, defaults, XML schema collections | v1 A | |
| Partition functions and schemes, filegroups | v1 A | |
| Temporal, graph (node, edge, edge constraint) | v1 A | |
| Roles, users, memberships, permissions, logins of mapped users | v1 A | a SQL user's password is never in a package |
| Extended properties, database options, scoped configuration in the model | v1 A | |
| Row-level security policies | v1 A | |
| Attributes: change tracking, trigger order, lock escalation, `ANSI_NULLS`/`QUOTED_IDENTIFIER` per module | v1 A | carried on supported objects; lost silently if not modelled |
| Sensitivity classifications | v1 C | the same, less common |
| `json`, `vector` columns | v1 A | seen in real packages; SQL Server 2025 |
| Full-text catalogs, indexes, stoplists, search property lists | v1 B | common, AdventureWorks included; gosmo reads them |
| Service Broker: message types, contracts, queues, services, routes, bindings, priorities | v1 C | Microsoft's Extract writes them |
| Memory-optimized tables, native modules | v1 B | WideWorldImporters; needs a filegroup on import |
| Selective XML indexes, plain signatures, application roles | v1 C | small |
| Assemblies, CLR types, aggregates, CLR modules | later | binaries, trust settings, and a driver panic on their columns |
| Column master and encryption keys, encrypted columns | later | the metadata is easy; moving encrypted rows needs its own design |
| Certificates, asymmetric and symmetric keys, database credentials, encryption keys, master keys | later | secrets are not in packages; a stub needs a decision |
| External tables, data sources, file formats | later | PolyBase; little to test on |
| Ledger tables, JSON and vector indexes | later | no packages seen yet |
| Database audit specifications, event sessions, event notifications | later | gosmo reads the first two; rarely packaged |
| FILESTREAM columns, FileTables | later | on-premises only, not exportable to a bacpac |
| Server objects: endpoints, linked servers, server triggers, roles, audits, credentials, messages, resource governor | later | only with `ExtractApplicationScopedObjectsOnly=False` |
| External libraries, languages, streams, streaming jobs, workload groups and classifiers; HTTP, SOAP, mirroring endpoints | never | Synapse, SQL Edge, or removed features |
| Encrypted modules (`WITH ENCRYPTION`) | never | the text cannot be read; refused by name |

## gosmo API

```text
gosmo/dac            Extract, Export, Import, Plan, Publish, Drift; options, progress
gosmo/dac/dacpac     the container: Open, Create, Origin, metadata, checksum, data parts
gosmo/dac/model      the element graph, typed views, defaults, XML read and write
gosmo/dac/bcp        the row codec; standard library only
gosmo/dac/ddl        model to T-SQL, and creation order
gosmo/dac/compare    two models to a Diff
```

`dac` imports the root package; the root never imports `dac`. `dacpac`, `model`,
`bcp`, `compare` need no connection, so a package can be read or compared
offline. Names follow gosmo's rules: context first, one form, `%w` errors.

```go
// package dac
func Extract(ctx context.Context, db *gosmo.Database, w io.Writer, o ExtractOptions) (*Result, error)
func Export(ctx context.Context, db *gosmo.Database, w io.Writer, o ExportOptions) (*Result, error)
func Import(ctx context.Context, s *gosmo.Server, p *dacpac.Package, name string, o ImportOptions) (*Result, error)
func ReadModel(ctx context.Context, db *gosmo.Database, o ReadOptions) (*model.Model, error)

// Plan compares and orders; it changes nothing. A Plan renders and runs.
func NewPlan(ctx context.Context, p *dacpac.Package, target Target, o PublishOptions) (*Plan, error)
func (p *Plan) Script(w io.Writer) error       // SQLCMD script
func (p *Plan) Report(w io.Writer) error       // DeployReport XML
func (p *Plan) Steps() []Step                  // for the TUI preview
func (p *Plan) Alerts() []Alert                // data loss, rebuilds
func (p *Plan) Run(ctx context.Context, progress func(Progress)) error

// package compare
func Compare(ctx context.Context, source, target *model.Model, o Options) (*Diff, error)
type Diff struct { Changes []Change }
type Change struct {
	Kind           ChangeKind       // Create, Drop, Alter, Rename
	Source, Target *model.Element   // nil on the missing side
	Properties     []PropertyChange // which property, both values
	Uncertain      string           // why the two may in fact be equal
}
```

- `Options.Normalize` is an interface, implemented in `dac` over a connection,
  so `compare` stays offline and testable.
- `compare` works between any two of file and database. Schema Compare later
  adds a view and a choice of changes; `NewPlan` takes a filter for that.
- Existing gosmo surface is only extended: `BulkInsert` gets a reusable
  prepared loader, and the ordering code a form that takes nodes and edges.

## Command line

`gossms sqlpackage /Action:Export /SourceServerName:srv /TargetFile:db.bacpac`

- Same names, short forms (`/a:`, `/ssn:`, `/p:Name=Value`, `/v:Name=Value`),
  case-insensitive, `True`/`False` values. A working sqlpackage command line
  should run with `gossms` put in front.
- It needs its own argument reader ahead of the ordinary parser, which knows
  only `--name`. `@file` is read in Microsoft's form.

| Difference | Why |
|---|---|
| `-a:` and `--Action:` are accepted too | Git Bash on Windows rewrites `/a:…` as a path |
| `/SourceProfile:`, `/TargetProfile:` name a saved gossms connection | `/Profile:` already means a publish profile |
| `/SourcePasswordEnv:`, `/TargetPasswordEnv:`; `/SourcePasswordStdin`, `/TargetPasswordStdin` | the advised way to pass a password (S1) |
| `/Action:Inspect`, `/Action:Compare`, `/OutputFormat:json` | ours |
| `/ConfirmDatabase:<name>` | needed only for `CreateNewDatabase=True` over an existing database (S2) |
| Exit codes are gossms's (`docs/cli.md`), 0 on success, non-zero otherwise | one table for every command |
| Messages and progress are ours; `SQL7xxxx` numbers are not imitated | not a documented contract |
| `/p:` extras: `AllowUnsupportedObjects`, `SnapshotIsolation` | listed under their own heading in `docs/cli.md` |

A profile's Allowed Operations ceiling applies: Extract, Export, Script and
reports need `read`; Import and Publish `admin`. The audit log records the
action, target and property names, never a password or connection string.

## TUI

One dialog per wizard, its pages as tabs, as Generate Scripts and Backup do;
work runs in the Tasks dialog with progress and Cancel.

| SSMS | Where in gossms | Pages |
|---|---|---|
| Extract Data-tier Application | database > Tasks | Properties (name, version, description, file, options), Summary |
| Export Data-tier Application | database > Tasks | File, Tables (tick list), Summary |
| Import Data-tier Application | Databases folder | File (checked on opening), Database (name, file paths; Azure edition, size, objective), Summary |
| Deploy Data-tier Application | Databases folder | Package, Database, Options, Script preview |
| Upgrade Data-tier Application | database > Tasks | Package, Drift (if registered), Options, Changes with data-loss alerts, Script preview |
| Register, Delete Data-tier Application | later | registration is an option of Deploy; Delete only removes the msdb row |

Save to Azure storage: later. The Introduction page: never, it says nothing.

## Behaviour

### Targets

SQL Server 2016 SP1 and later, and Azure SQL Database and Managed Instance by
design. **Azure cannot be tested today** (S4); until it is, it is labelled
untested and recorded in `docs/unverified.md`. Synapse and Fabric: refused.
Publishing to an older version than the package's platform is refused unless
`AllowIncompatiblePlatform`.

### Large data and memory

- Export: N readers (default 8, `MaxParallelism`), each encoding and compressing
  a part of about 4 MiB in memory; one writer appends finished parts to the zip
  (`zip.CreateRaw`). **No temporary copy of the data**, where Microsoft needs up
  to the size of the database.
- Text, `xml`, `json`: cast on the server to UTF-16 bytes, so the reader copies.
  Other types: driver value, exact by type, or a cast to binary; W20 decides by
  measurement.
- Import: parts are independent, so each is one bulk load and one commit; N at a
  time. The zip is read through its index; parts stream.
- Limit: `N × (part + the largest single value)`, because the driver holds a
  whole `(max)` value. Target: under 300 MB for a 10 GB database whose values
  are under 1 MB. A 2 GB value needs that much memory; documented.
- `sql_variant` columns, and `varchar` columns whose code page is not the
  database's, cannot go through the driver. Those tables load into a `#stage`
  table (`nvarchar`, `varbinary`) and are moved by `INSERT … SELECT`.
  This keeps `sql_variant` types that Microsoft's own Import loses.

### Consistency

Export reads each table by itself, as Microsoft's does. If the database allows
snapshot isolation, `/p:SnapshotIsolation=True` makes all readers use it, still not at one common instant. A
database snapshot, made by the user and exported instead, gives one instant on SQL Server.
The default is Microsoft's behaviour, stated in the output (S3).

### Cancellation, progress, failure

- Every call takes a context. Output goes to a temporary name and is renamed
  when complete, so a cancelled Export leaves no file.
- Progress: phase, object, rows and bytes done, total from the catalog.
- Import that fails or is cancelled leaves the new database and says so, with
  what was loaded. It never drops it by itself; the TUI offers to.
- Import refuses an existing database that is not empty.
- Publish runs batch by batch; on failure it reports the step, the statement and
  what is already applied, and points at `IncludeTransactionalScripts`.

### Data-loss safeguards on Publish

1. `BlockOnPossibleDataLoss=True` by default: Microsoft's guard before each
   risky step, in Script and Publish. Publish also checks before **anything**
   runs, so a blocked publish changes nothing. With a pre-deployment script,
   which may legitimately move the rows first, that early check only warns, and a
   guard can then stop a publish that is part-way.
2. Dropping a table or column, narrowing or converting a type, a NOT NULL column
   without a default, and a rebuild are each an alert, in the report, the
   script's head and the TUI.
3. `DropObjectsNotInSource=False` by default. Constraints, indexes, DML
   triggers, statistics and extended properties are dropped by default, as by
   Microsoft, so each such drop is listed as an alert too. Objects of a type we
   do not support are never dropped, and **a table carrying an object or
   attribute we do not model is never rebuilt or dropped**: `DROP TABLE` takes a
   full-text index with it without a word.
4. A rebuild counts rows in the old and new table before dropping the old one,
   inside its transaction. Ours, additional.
5. An `Uncertain` change never causes a rebuild or a drop of data.
6. Publish reads the target's model again just before running, compares it with
   the one the plan was made from, and stops on any difference. Modification
   dates would miss grants, role members, statistics and extended properties.
7. `CreateNewDatabase=True` over an existing database emits `DROP DATABASE`. It
   needs the name confirmed (S2); in the dialogs, typed.

### Comparison

Matching: by type family and name, by the database's collation. Unnamed
constraints match by table and column, or by content. Then, per property, in
order, stopping at the first equal: exact text; tokens, ignoring what the
options ignore; the server's normal form, from a `#temp` table; else a change,
marked `Uncertain` when only an expression's text differs.

The `#temp` step is what makes project-built packages usable. It writes only to
tempdb. It cannot call user functions, so those names are replaced by a
placeholder built-in of the same shape and put back afterwards (W27 must prove
this). Offline, or where that fails, the change is reported as uncertain rather
than hidden. Publish applies it, and lists it, since skipping could leave a real
change out.

## Phases and steps

Sizes: S, M, L relative to each other. Each phase ends in something usable.
Every step carries unit tests; "MS" is Microsoft's sqlpackage.

Import comes before Extract: Microsoft's packages prove our reading of the model
and the generator before we write a model of our own, and it needs no catalog
reader.

### Phase 1: read any package, offline

- **W01 (M)** Test corpus and **strict oracle** (§ Verification): source databases
  on 2016, 2017, 2025; small MS-made packages checked in, extracted, exported and
  built from SQL projects (S5); the comparisons; and a
  mutation test that removes each element and property type in turn from a
  package and requires the oracle to notice.
- **W02 (S)** `dacpac`: open, list, checksum, metadata, create; size and path
  limits against hostile files.
- **W03 (M)** Done. `model`: graph, XML both ways, defaults table, typed views. Test:
  read and rewrite an MS model, MS sees no difference. The views list what is
  known: `View` refuses an element with more, `Model.Check` reports them all. A
  name is added only once a package in the corpus has it.
- **W04 (M)** Done. `bcp`: decode and encode, every type, both `(max)` forms and the
  `BlobData-….BIN` files (MS writes one from 4,116,480 bytes); fuzzed.
  Test: decode every MS part and re-encode it to the same bytes; rows are as many
  as `Origin.xml` says. `model.Index.DataColumns` gives a table's columns for it.
- **W05 (M)** Done. The `gossms sqlpackage` argument reader, passwords as in S1, help,
  and `Inspect` (`docs/cli.md` § sqlpackage; the check itself is `dac.Inspect`). The
  tables of parameters and properties are complete for every action, each marked as
  above. An action's step gives it a `run` in `actions`, its required parameters, its
  connection (`Request.SourcePassword`, `TargetPassword`) and its audit class.

*Usable:* inspect and validate any dacpac or bacpac. *Done:* every corpus
package decodes with row counts equal to `Origin.xml`.

### Phase 2: Import

- **W06 (M)** Done. `ddl`: schemas, types, tables, columns, constraints, indexes,
  partitioning, filegroups, by target version. `Generator.Create` gives the batches
  of one element, unordered, and refuses an attribute that belongs to a later step.
  A batch that disables an index is marked `AfterRows`. Test: MS extracts what we
  created, on all three versions, and the models are equal.
- **W07 (M)** `ddl`: modules, triggers, sequences, synonyms, XML schemas, rules,
  defaults, temporal, graph, row-level security.
- **W08 (S)** `ddl`: principals, permissions, extended properties, database
  options, change tracking.
- **W09 (M)** Creation order from the model's dependencies, marked bound or
  unbound so that a cycle is broken only where SQL Server resolves late. For a
  package without them, names found by the lexer, then a retry of what failed.
- **W10 (M)** Loader: parts to bulk load, prepared once per table; identity,
  graph, temporal, `char` padding; **`KeepNulls` on**, or a NULL becomes the
  column's default; triggers off.
- **W11 (M)** Staging path for `sql_variant` and foreign code pages.
- **W12 (M)** `Import`: unknown elements refused before the database is created;
  schema, data, indexes, constraints re-checked `WITH CHECK` and left trusted as
  the model says; failure report; Azure options.

*Usable:* `/Action:Import` of Microsoft's bacpacs. *Done when* rows and schema
equal those of the source, on all three versions.

### Phase 3: Extract

- **W13 (M)** Module head parser: name, parameters, defaults, options, returned
  table; split at `AS`. Checked against `sys.parameters` for every module.
- **W14 (M)** Set-based catalog reads to model: tables, types, constraints,
  indexes, partitioning.
- **W15 (M)** The same: modules with parameters and columns, and **dependencies,
  always written**, from `sys.sql_expression_dependencies` and column references.
- **W16 (S)** The same: principals, permissions, options, properties.
- **W17 (M)** Inventory: refuse every object type **and every non-default
  attribute** the model does not hold. A test lists the catalog columns of each
  view we read, and fails when one is neither read nor marked ignorable.
- **W18 (S)** `Extract` and its properties, table data excepted.

*Usable:* `/Action:Extract`. *Done when* the strict oracle finds no difference
between our dacpac and its source, and MS publishes it to an empty database.

### Phase 4: Export

- **W19 (M)** Validation: unresolved references, cross-database names, types a
  bacpac cannot hold.
- **W20 (S)** Row SELECT per table, in model column order, with casts, measured.
- **W21 (L)** Parallel readers, part cutting, compression, single writer; memory
  measured.
- **W22 (S)** `Export`; `ExtractAllTableData` and `TableData` for Extract.

*Usable:* `/Action:Export`; a full move between servers. *Done when* MS imports
our bacpac and rows and schema match.

### Phase 5: real databases, and the first wizards

- **W23 (M)** v1 B: full-text, through reading, writing and DDL.
- **W24 (M)** v1 B: memory-optimized tables, native modules.
- **W25 (M)** Extract, Export and Import dialogs.

*Usable:* SSMS's three data-tier tasks in the TUI. *Done when* AdventureWorks and
WideWorldImporters round-trip both ways.

### Phase 6: Compare

- **W26 (M)** Matching, property comparison, option table, tokens of modules.
- **W27 (M)** Server normaliser, with user functions and alias types.
- **W28 (S)** `/Action:Compare`, text and JSON.

*Usable:* compare any two of package and database; the base of Schema Compare.
*Done when* a database compares equal to its own package, MS-made or ours, and
seeded changes are all found, and nothing else.

### Phase 7: Script and DeployReport

- **W29 (M)** Planner: order of drops, alters and creates.
- **W30 (M)** Planner: dependents dropped and restored around a change; module
  refresh.
- **W31 (M)** `ALTER` for tables, columns, constraints, indexes.
- **W32 (S)** `ALTER` for modules, principals, permissions, options, the rest.
- **W33 (M)** Table rebuild, with the refusal of safeguard 3.
- **W34 (M)** Alerts, guards, smart defaults.
- **W35 (M)** SQLCMD script and DeployReport writers; profiles, variables,
  pre- and post-deployment scripts, rename log.

*Usable:* `/Action:Script`, `/Action:DeployReport`: reviewed and run by hand.
Nothing here writes to a target. *Done when* our script, run by sqlcmd, leaves a
database in which the strict oracle finds no difference.

### Phase 8: the remaining object types

- **W36 (M)** v1 C: Service Broker, plain signatures, application roles,
  selective XML indexes, classifications, through every layer.

*Usable:* those databases stop being refused by every action so far.

### Phase 9: Publish and DriftReport

- **W37 (M)** Runner: our own batches, not the SQLCMD text; early check, target
  re-read, `/ConfirmDatabase:`, cancellation, failure report, backup first, single user.
- **W38 (S)** `/Action:Publish`.
- **W39 (M)** Registration, `BlockWhenDriftDetected`, `/Action:DriftReport`.

*Usable:* all of SqlPackage's actions. *Done when* the upgrade pairs pass.

### Phase 10: Deploy and Upgrade wizards

- **W40 (M)** Deploy and Upgrade dialogs; Ignore column order ticked at first (S7).
- **W41 (S)** Documentation: `docs/cli.md`, F1 help, README line; the list of Azure checks for
  the later test (S4).

Schema Compare in the TUI is a separate plan, on `compare`.

## Verification

Each comparison uses a tool other than the code under test.

| Check | How |
|---|---|
| Schema equal: the **strict oracle** | MS `Script` with every `Drop…NotInSource=True`, every `Ignore…=False`, collation and compatibility scripted, permissions extracted. It must plan nothing. A default `Script` misses lost tables and permissions |
| Both directions | MS extracts both databases and the two `model.xml` are compared as sorted elements, system-made names left out: finds what no deployment option looks at |
| Rows equal | MS exports both databases; the parts are compared as sorted rows, by a small script independent of our codec. `rowversion` left out; `sql_variant` compared by value where MS did the import, and by type with a query otherwise |
| Generator right | our DDL and gosmo's `Scripter` DDL, run into two empty databases, compared by the strict oracle |

| Phase | MS package, ours reads | Our package, MS reads | Versions |
|---|---|---|---|
| 1 | every part byte-exact | rewritten model, no difference | 2016, 2017, 2025 |
| 2 | our Import; schema and rows | – | all, plus 2016 to 2025 |
| 3 | – | no difference; publish to empty | all, plus 2016 package to 2025 |
| 4 | – | Import; schema and rows; our own round trip | all, plus 2016 to 2025 |
| 5, 8 | the above for the new types | the same | all |
| 6 | compare to source: equal | the same | all |
| 7, 9 | our script or Publish of MS package; no difference left | MS Publish of ours | all; upgrade pairs |

- The corpus must hold what small samples miss: nullable columns with defaults,
  a computed column calling a function, unpaired surrogates, foreign code pages,
  untrusted constraints, dependency cycles, change tracking, trigger order,
  names with `]`, `.`, quotes and line breaks, a case-sensitive database.
- Upgrade pairs (phases 7 and 9): about 60 small before-and-after schemas, one
  change each, with rows. Checked for final schema, rows kept, and that a second
  Publish plans nothing.
- AdventureWorks and WideWorldImporters from phase 5 on, once per phase; before
  it they are refused for their full-text and memory-optimized objects.
- Large data once in phases 2 and 4: 10 GB, watching memory and cancellation.
- Hostile input: zip bombs, path escapes, truncated parts, wrong lengths.
- The live jobs run one after another, in disposable databases.

## Risks

| Risk | Answer |
|---|---|
| False differences make Publish rebuild or alter things needlessly | normaliser, `Uncertain`, "second publish plans nothing" as a test |
| Publish destroys data | the seven safeguards; Script ships two phases before Publish |
| `model.xml` is undocumented and changes with releases | black-box tests per release; unknown elements kept and refused |
| A check passes while something was lost | strict oracle, its mutation test, and the catalog-column test of W17 |
| Dependencies the catalog does not report (dynamic SQL, unresolved names) | as Microsoft: a warning on Extract, refused by Export |
| Module head parsing | small grammar, checked against the catalog on every module read |
| Scope: the matrix is long | tiers A, B and C; each phase is usable alone |
| Driver gaps | staging now; an upstream fix may later remove it (S6) |
| Packages built from SQL projects differ (author's text, references, no constraint names) | samples from W01 (S5); the normaliser, W27 |
| License | no code from unlicensed projects, no decompiling of DacFx |

Unknown until tested: zip64 with MS; AlwaysOn or read-only targets; Azure in general.

## Settled questions

Decided by the author on 2026-12-31.

- **S1. Passwords.** `/SourcePassword:` (`/sp:`) and `/TargetPassword:` (`/tp:`)
  are accepted, for this command only: a warning on stderr, masked in every log
  and in the audit log. `/SourcePasswordEnv:`, `/TargetPasswordEnv:` and stdin are
  the advised forms. Every other gossms command still refuses them. (W05)
- **S2. Permission to write.** Import and Publish need no `--allow admin`: the
  action names the intent, and a profile's Allowed Operations ceiling still
  refuses. `CreateNewDatabase=True` over an existing database needs
  `/ConfirmDatabase:<name>`, or it is refused before anything runs. (W12, W37)
- **S3. Export consistency.** As Microsoft's by default, and the output says so;
  `/p:SnapshotIsolation=True` is opt-in. (W21, W22)
- **S4. Azure.** Another developer tests Azure SQL Database later. Until then it
  ships labelled untested, in `docs/unverified.md`, with the list of what to run.
  Nothing waits for it. (W12, W41)
- **S5. SQL-project packages.** Built on win11cli, where .NET SDK 10.0.405 was
  installed on 2026-12-31 and proved with a Microsoft.Build.Sql project. Only for
  test packages; never a dependency of gosmo or gossms. (W01)
- **S6. Driver gaps.** gosmo stages those columns now; the `COLLATE` fix goes
  upstream to go-mssqldb separately, and nothing waits for it. (W11)
- **S7. Column order.** The command line keeps Microsoft's
  `IgnoreColumnOrder=False`; the Deploy and Upgrade dialogs start with Ignore
  column order ticked. (W26, W40)
