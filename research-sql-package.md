# Native DACPAC/BACPAC for goSSMS: `gosqlpack`

How goSSMS could read, write, deploy, export and import `.dacpac` / `.bacpac`
files **natively in Go** — no SqlPackage process, no .NET runtime, no CGO.

This differs from the `sqlpackage` branch research
([compare](https://github.com/radix29/gossms/compare/main...jovanpop-msft:gossms:sqlpackage)),
which manages and runs `SqlPackage.exe` as an external process. That is ruled
out here: the result must be a Go library that goSSMS links in.

## 1. Verdict

**Build `github.com/radix29/gosqlpack`: pure Go, on top of gosmo, scoped to Import /
Export / Extract / Deploy-into-a-new-database, with no schema comparison** (§ 10). Port
the reference formats from the MIT Rust/C# projects where they are verified. Don't link,
embed or spawn any of them. The release claim should be *"verified portability for a
documented subset, into a fresh database"*, never *"SqlPackage compatibility except for
compare"*.

SqlPackage may still be used **at development time only**, to produce golden
fixtures and to verify that gosqlpack output is accepted (§ 8). It is never a
runtime dependency.

### 1.1 Options reviewed

Hard constraints: runs inside the goSSMS process, no external process, no CGO, no
.NET, and builds for Linux, macOS and Windows from one `go build`.

| # | Option | Constraints | Covers import/export/deploy | Effort | Risk | Verdict |
|---|---|---|---|---|---|---|
| A | **New repo `gosqlpack` (pure Go, on gosmo)** | ✅ | ✅ (what is built) | High, but incremental | Format fidelity | **Recommended** |
| B | `dac` package inside gosmo | ✅ | ✅ | Same as A | Bloats gosmo | Only the generic enablers go to gosmo (§ 5) |
| C | Port DacFx (`microsoft/DacFx/src`) | — | — | — | — | **Impossible**: `src` is only `Microsoft.Build.Sql` (MSBuild SDK, NuGet client, `.targets`); the engine (`Microsoft.SqlServer.Dac`, `TSqlModel`, compare, deploy, BACPAC) is closed-source binaries. No decompiling. |
| D | Port `microsoft/SqlScriptDOM` (MIT T-SQL parser) | ✅ | ❌ (a parser only) | Very high (~11 MB grammar + 4.8 MB C#) | Huge port | Not needed for import/export/deploy; only for building from `.sqlproj`, which is not planned (§ 10) |
| E | Port parts of MIT reference implementations | ✅ | Partial | Medium | Unverified rules | **Yes, as an input to A** (see 1.2) |
| F | Own goSSMS-only format | ✅ | ❌ (no interop) | Low | — | Rejected |
| G | Integrate `bethmaloney/rust-sqlpackage` | see 1.2 | ❌ (build only) | — | — | Reference, not a dependency |
| H | Azure SQL Import/Export REST API | ✅ (HTTP) | Azure only, via a storage account | Low | Service-bound | Possible later as an *Azure-only* convenience. It is not native or portable support. |

### 1.2 rust-sqlpackage specifically

[`bethmaloney/rust-sqlpackage`](https://github.com/bethmaloney/rust-sqlpackage):

- **Status:** MIT, single author, last push Feb 2026.
- **Scope:** a **`.sqlproj` → `.dacpac` compiler**, nothing else. It has no extract, deploy, publish, BACPAC import or BACPAC export.
- **Code:** built on `sqlparser-rs` (MsSql dialect) plus its own parser layer (~625 KB); a DACPAC writer (~770 KB); 63 test fixture directories with reported parity against .NET output.

| Integration | Constraints | Assessment |
|---|---|---|
| G1. Rust static library via FFI | ❌ CGO | Excluded. |
| G2. Run its binary | ❌ external process | Excluded, for the same reason SqlPackage is. |
| G3. Compile to `wasm32-wasip1`, embed the `.wasm`, run it in-process with [wazero](https://github.com/tetratelabs/wazero) (pure Go, no CGO) | ✅ technically | Feasible, but `rayon` needs threads that WASI preview 1 lacks, so it would need a fork or feature gating. It adds a Rust toolchain to the build and a few MB of `.wasm`. It runs on in-memory or WASI file systems, and every upstream change means a re-port of the fork. **And it only builds DACPACs from source**, which is outside the import/export/deploy scope. Not worth it now. |
| G4. **Port its `model.xml` writer shapes and fixtures to Go** (MIT, with attribution) | ✅ | **Useful.** The element, property, relationship and annotation shapes it emits for `SqlTable`, `SqlView`, `SqlProcedure` and the rest are exactly what gosqlpack's extract/export writer needs. Its pipeline (T-SQL text → model) differs from ours (live catalog → model), so we port the XML shapes and fixture expectations, not the parser or pipeline. |

The other references play the same role:

- **BCP data:** the measured decoder in `aldevtools/BusinessCentral.AL.Runner` (and its MIT C# original, `StefanMaron/BusinessCentral.DbReader`).
- **BACPAC writing:** `adrpino/tsql-lite` (MIT). Its `MAX` framing contradicts the measured reader, so nothing from it is trusted until a fixture confirms it (§ 3.4).

## 2. What the formats are

Both are OPC (Open Packaging Conventions) ZIP archives with these parts at the root:

| Part | Content | DACPAC | BACPAC |
|---|---|---|---|
| `[Content_Types].xml` | OPC content types (`xml`, `sql`, `BCP`) | yes | yes |
| `model.xml` | Serialized schema model | yes | yes |
| `Origin.xml` | Producer, operation, **SHA-256 of `model.xml`**, export statistics | yes | yes |
| `DacMetadata.xml` | DAC name, version, description | yes | yes |
| `_rels/.rels` | OPC relationships (seen in data-bearing packages; not universal) | sometimes | yes |
| `predeploy.sql` / `postdeploy.sql` | Pre/post deployment scripts (SQLCMD) | optional | — |
| `refactor.xml` | Refactor log (renames, schema moves) | optional | — |
| `Data/<schema>.<table>/TableData-NNN-NNNNN.BCP` | Table rows, native bulk-copy framing | optional | yes |

Key facts:

- **Checksum**: `Origin.xml` → `<Checksums><Checksum Uri="/model.xml">UPPERCASE_HEX_SHA256</Checksum>`
  over the *exact* uncompressed bytes. A mismatch makes DacFx refuse the package
  ("The calculated checksum for model.xml in the package is different from the saved checksum").
- **`model.xml`**: `DataSchemaModel` root (`FileFormatVersion="1.2"`, `SchemaVersion="2.9"`,
  `DspName="Microsoft.Data.Tools.Schema.Sql.Sql160DatabaseSchemaProvider"`, collation LCID and
  case sensitivity), then `Model/Element Type="SqlTable" Name="[dbo].[T]"` with `Property`,
  `Relationship/Entry` (nested `Element` or `References`, built-ins via `ExternalSource="BuiltIns"`)
  and `Annotation`. Module text lives in `QueryScript` (views) / `BodyScript` (routines) with
  `QueryDependencies` / `BodyDependencies` relationships.
- **Documentation**: [MS-DACPAC](https://learn.microsoft.com/en-us/openspecs/sql_data_portability/ms-dacpac/c62984e2-0ab5-430d-b0e1-9b38835cc244)
  has XSDs, but only for the 2009/08–2011/03 schemas; today's `2012/02` serialization is not
  normatively specified. The DacFx public API ([`TSqlModelSchema`](https://learn.microsoft.com/en-us/dotnet/api/microsoft.sqlserver.dac.model.tsqlmodelschema?view=sql-dacfx-162):
  `AllTypes`, per-type property/relationship classes) is the best catalog of element, property
  and relationship names.
- **DSP per target**: `Sql120`…`Sql170`, `SqlAzureV12`, `SqlDbFabric`, `SqlDw`, `SqlServerless`,
  `SqlDwUnified` (Fabric DW). Deploy checks it unless `AllowIncompatiblePlatform`.

## 3. Hard parts, ranked

### 3.1 Model fidelity (`model.xml` writer)

SqlPackage validates the model on load (missing references → `SQL71501`, etc.). Each gosmo
object kind must map to the right element type, properties, relationships and annotations,
for every target DSP. There is no complete spec, so this is **fixture-driven**: export a database
with SqlPackage, extract the same with gosqlpack, diff `model.xml` (canonicalized), repeat per
feature. `rust-sqlpackage` reports parity on 44+ fixtures and is the best map of element
shapes, but that parity is evidence about its `.sqlproj` corpus, not about live extraction or
BACPAC interoperability. A model that is well formed and has a valid checksum can still be
rejected by DacFx, or recreate different semantics. Acceptance means Microsoft tooling
imports it **and** the resulting catalog matches (keys, collations, expressions, defaults),
not just equal object counts.

### 3.2 Model → DDL

Deploying a package means turning model elements back into `CREATE` statements in dependency
order. Three designs were considered:

| Design | Assessment |
|---|---|
| a. Map model elements to gosmo catalog structs and call today's public scripter | **No.** `ScriptTable` resolves a live table and reads options, columns, indexes, FKs, checks and data space (`gosmo/scripter_table.go:19–126`). Modules are more coupled still: `scriptModule` queries definition and settings, then CLR/parameters, extended properties, view indexes and trigger state (`scripter_module.go:84–173, 525–548, 623–658`). Whole-database scripting enumerates live objects and dependency edges (`scripter_database_objects.go:403–539`). Even the user renderer emits a password placeholder and may propose a same-name login (`scripter_security.go:89–155`), which is fine interactively but wrong as an import default. |
| b. **Extract small, typed, connection-free renderers in gosmo** that both the live scripter and gosqlpack call | **Recommended.** The seam exists: `tableScriptParts` / `buildTableScript` are fed by values (`scripter_table.go:156–215, 385–518`), and the Kahn sorter is value-driven (`scripter_database_objects_order.go:54–64`). Start with schemas, columns, rowstore tables, keys, indexes and FKs. Renderers return statements **by phase** (table, then keys, deferred FKs, indexes, triggers), not one monolithic script: `DeferReferences` today still emits indexes and checks inline (`scripter_table.go:589–647`). |
| c. Direct model → DDL generator inside gosqlpack | Fallback for a deliberately small first subset if (b) stalls, behind the same planner interface. Never a second general-purpose scripter. |
| d. Avoid DDL for BACPAC import | **There is no shortcut.** A BACPAC holds a model plus data, not a script or a backup. Bulk copy loads tables that already exist. A *data-only* mode into a caller-provisioned schema is a separate feature, not import. |

**Module bodies are not "emitted verbatim" without checks.** For each supported module kind,
fixtures must show whether `QueryScript`/`BodyScript` carries the complete definition, or
whether a header, signature or options must be rebuilt from properties. Definition-time `SET`
options (`QUOTED_IDENTIFIER`, `ANSI_NULLS`) and batch boundaries must be preserved. That needs a
narrow module contract and a batch-aware executor, not a full T-SQL parser.

### 3.3 Schema compare and incremental deploy

Neither gosmo nor goSSMS has a schema diff, ALTER planner or data-loss detection. Publishing to a
non-empty database needs:

- model-vs-target comparison;
- object identity and rename handling (`refactor.xml`, `[dbo].[__RefactorLog]`);
- ordered plans with table rebuilds;
- a `BlockOnPossibleDataLoss` equivalent;
- pre/post scripts with SQLCMD variables.

**Out of scope** (§ 10). Without it, deployment targets only a **new or verified-empty**
database, or **emits a script** for review. A non-empty target is refused.

### 3.4 BACPAC data (BCP framing)

The rows are native bulk-copy framing that depends on the model's column type and nullability.
Only some types have been measured, from SqlPackage 170.5.76 exports, by the Business Central
reader:

| Types | Framing |
|---|---|
| int family, float, real, datetime, date, time, datetime2 | No prefix when NOT NULL; 1-byte length when nullable |
| bit, uniqueidentifier, decimal/numeric | Always a 1-byte length |
| decimal payload | precision, scale, sign, then 16 bytes little-endian |
| (n)varchar, (var)binary, rowversion | 2-byte little-endian length; character data observed as UTF-16, even for `varchar` |
| text, ntext, image | 4-byte length |
| `MAX` types | 8-byte length |
| NULL | All bits set, in the prefix's width |

Data files split around 4 MiB, at row boundaries. An empty table can have no data file.
These are **fixture-backed rules for named producer versions** (SqlPackage 170.5.76, stream
version `2.0.0.0`), not universal constants.

**Open questions**:

- **`MAX` framing**: `tsql-lite` writes PLP-style chunks; the measured reader sees an 8-byte length followed directly by the data.
- **`varchar` encoding**: CP1252 or UTF-16.
- **Undocumented types**: sql_variant, xml, geography/geometry, hierarchyid, datetimeoffset.

Rule: decode and encode only verified combinations, and refuse the rest with a clear error,
never guess.

## 4. Proposed `gosqlpack` layout

```
github.com/radix29/gosqlpack
  opc/      ZIP/OPC container: read/write parts, content types, rels, checksum,
            ZIP64, size/zip-bomb limits, path-traversal and duplicate-part rejection.  stdlib only
  model/    Generic, order-preserving Element/Property/Relationship/Annotation tree
            (keeps unknown content; unchanged parts are copied byte for byte), plus typed views (Table, Column, Index, Module…).  stdlib only
  bcp/      BACPAC table-data codec: framing + typed values per verified type/stream version.  stdlib only
  extract/  Live database → model (gosmo catalog → model.xml) and → BACPAC data (streamed reads).  gosmo
  deploy/   Model → phased create plan (gosmo connection-free renderers), new/empty-database deploy,
            BACPAC import (DDL → gosmo.BulkInsert → constraints/indexes), script-only mode.  gosmo
  compare/  NOT PLANNED (§ 10): model ↔ database diff, incremental publish.
  cmd/gosqlpack/  Optional native CLI for the same actions
                  (Extract | Export | Import | Deploy | Script).
```

Conventions follow gosmo:

- Context first, one form per operation, no CGO.
- Errors that name the unsupported object or type.
- Progress callbacks for the UI.
- Streaming throughout. A BACPAC can be many GB, so a package is never read whole into memory.

## 5. What goes where

| Layer | Additions |
|---|---|
| **gosmo** (generic, useful beyond DAC) | **Connection-free typed renderers** that return statements by phase (§ 3.2), shared with the live scripter. **Identity preservation in `BulkInsert`**: neither `gosmo.BulkOptions` (`bulkcopy.go:19–61`) nor go-mssqldb's `BulkOptions` has KeepIdentity. `BulkInsert` takes its own session and refuses the ambient transaction (`bulkcopy.go:128–178`), so a separate `SET IDENTITY_INSERT` call can't reach it; the option must be added and proved on the driver path. `BulkInsert` validation for the types it passes through today (sql_variant, CLR types). A whole-database catalog snapshot with the script-relevant fields. A consistent-read option for export. |
| **gosqlpack** (DAC-specific) | All of § 4: OPC, model XML, BCP codec, element mapping, DSP/version handling, compatibility policy, dependency graph, phased create planner, batch-aware executor. |
| **gokit** (stdlib, SQL-neutral) | Only if genuinely generic: e.g. bounded ZIP reading helpers. gosmo's `ssis_project_file.go` already has a bounded ZIP+XML reader for `.ispac` to borrow from. |
| **goSSMS** (UI) | Object Explorer → Database → Tasks: **Extract Data-tier Application…**, **Export Data-tier Application…**, **Import Data-tier Application…**, **Deploy Data-tier Application…**, plus **File > Open** for `.dacpac`/`.bacpac` as a read-only browsable model (objects, scripts, row counts). Async progress through `postAndWake`; options through propsheet; CLI `gossms dac …` per `docs/cli.md`. Dependency via a `replace … => ../gosqlpack` directive like gosmo/tuikit/gokit. |

## 6. Operation semantics to honour

- **BACPAC import**:
  - Target must be **new or empty**: SqlPackage defines empty as *no user-defined schema objects*, not just no rows, and refuses otherwise with `SQL71659`. Recheck emptiness after `CREATE DATABASE`, since the `model` database can seed objects.
  - Order: create schema without FKs, checks and nonclustered indexes; bulk load, preserving identity values (gosmo addition, § 5) and explicit NULLs (`KeepNulls`), skipping computed and rowversion columns; then add constraints `WITH CHECK` and build indexes.
  - DML triggers stay out of the load phase. Disabled or untrusted constraint state is either reproduced or the import is refused, never silently changed.
  - There is no whole-import transaction. A failure after tables load is a **partial import**: report exactly what exists. Cleanup is offered only for a database this run created; a caller-provided database is never dropped.
- **BACPAC export**:
  - Consistency is the user's responsibility in SqlPackage: either no writes, or export from a copy or database snapshot.
  - The first release requires a quiescent source or a copy. A later SNAPSHOT mode needs one transaction across all reads, plus a policy for concurrent DDL (SQL Server does not version metadata, error 3961).
  - Watch for row-level security or missing `VIEW DEFINITION` producing a silently incomplete export.
  - Validate the advertised portability profile before the file is finalized. Unsupported objects are an error, not a silent exclusion. Write to a temporary name, then rename.
- **DACPAC extract**:
  - Schema only. SqlPackage's data-bearing extract is a separate, later capability.
  - The DSP comes from the server version and engine edition.
  - Fail on encrypted or hidden definitions and on unresolved references.
  - A live catalog cannot recover the project's pre/post scripts or refactor history.
- **DACPAC deploy**:
  - New or verified-empty database, or script only; a non-empty target is refused.
  - Check the DSP and the actual engine capabilities first.
  - One ordered create plan drives both execution and the script preview.
  - Database creation and options are separate from database-local batches: Azure SQL DB needs a connection to the target database, not `USE`.
  - In the first release, refuse packages that carry data, pre/post scripts or SQLCMD variables, rather than silently skipping them.
  - Don't write DAC registration (`msdb`/`master` `sysdac_instances`); it is opt-in in SqlPackage and separate from deployment.
  - `refactor.xml` isn't needed to create final names in a fresh database.
- **Security principals**:
  - Contained SQL users need new secrets; Entra users and groups need target-tenant identities.
  - Login-mapped users need explicit mappings, never same-name guesses.
  - Never recreate server logins, and never silently substitute `WITHOUT LOGIN`.
  - Unsupported principals are refused, or listed in an explicitly labelled schema-only result.
- **Packages themselves**:
  - Packages are database exports, often containing data: treat them as sensitive.
  - The checksum is integrity only, not authenticity.
  - Cap decompressed sizes and XML depth.
  - Reject duplicate or path-traversing part names.

## 7. Phases

Ordered by shared dependencies, not by UI. Pin one Microsoft producer version and one
target (SQL Server 2022) first; each further target is its own verified profile.

| # | Deliverable | Gate | Value |
|---|---|---|---|
| 0 | **Fixture corpus**: SqlPackage-made `.dacpac`/`.bacpac` for a type × nullability matrix, with the producing scripts, in `gosqlpack/testdata` | dev-time SqlPackage | Makes everything else testable |
| 1 | **Schema-only DACPAC extract + deploy into a tool-created database + script preview**, for rowstore tables, schemas, scalar columns, defaults, PK/UQ, simple indexes and FKs | SqlPackage-made DACPAC → Go → catalog matches; Go-written DACPAC → SqlPackage Publish accepts it | Proves model ↔ DDL both ways without touching BCP |
| 2 | **BCP codec spike + identity preservation in gosmo `BulkInsert`**, independently of 1 | Byte-exact against fixtures; gapped identities and FK references survive the real driver path | De-risks the data half |
| 3 | **BACPAC import** (1 + 2) | Microsoft-made BACPAC (including an **Azure SQL DB export → SQL Server 2022** fixture, if that is the main need) imports; values match | **Highest user value** |
| 4 | **BACPAC export** | Microsoft import (SqlPackage / SSMS / Azure) accepts the Go-written BACPAC; values match | Pairs with 3 |
| 5 | Widen the subset: views, routines, triggers, sequences, types, principals; pre-created empty targets; the Azure SQL DB profile | Per-feature fixtures | Breadth |
| 6 | goSSMS UI: Tasks → Extract / Export / Import / Deploy; read-only package browser | — | The inspector is optional, not a gate |
| — | Compare / incremental publish / DeployReport XML / data-bearing DACPAC / pre-post scripts / `.sqlproj` build | — | Not planned (§ 10) |

## 8. Verification

- **Round trips** in both directions:
  - SqlPackage → gosqlpack: read the file, compare every value with the source database.
  - gosqlpack → SqlPackage and SSMS: the package is accepted, imports, and its values match.
  - Assert **values**, not just row counts.
- **Matrix**:
  - every DSP target;
  - nullable and NOT NULL columns, empty and NULL values, Unicode outside CP1252;
  - `MAX` values across chunk boundaries;
  - all decimal precisions and scales, all time scales;
  - identity, computed and rowversion columns;
  - FK cycles, empty tables, very large tables (> 4 GiB ZIP64).
- **Live lane**: SqlServer profile / HealthClinic for extract, export and import into uniquely
  named scratch databases, dropped afterwards. The Azure SQL lane covers the `SqlAzureV12` DSP.
- **Fail closed**: an unsupported type, element or stream version is an error that names it,
  never a silent skip.

## 9. Open decisions

1. Repo name and owner: `radix29/gosqlpack` (proposed) vs. a `gosmo/dac` package.
2. Which operation the user needs first. If it is "bring an Azure SQL DB export down to SQL Server", put an Azure → SQL Server 2022 BACPAC fixture first in phase 3's gate.
3. Target profiles for the first release: SQL Server 2022 only, then 2019+ and Azure SQL DB as separately verified profiles.
4. A native CLI (`cmd/gosqlpack`, actions Extract / Export / Import / Deploy / Script) in addition to the library and goSSMS UI?
5. Whether compare / incremental publish ever comes back (§ 10.4); it is not planned now.
6. A legal check of the [Microsoft Open Specifications](https://learn.microsoft.com/en-us/openspecs/sql_data_portability/ms-dpdacpac/2490dbe5-6197-493e-ac67-7a46521d2ea5) terms for implementing the published formats, and attribution for any MIT code ported from the Rust/C# references.

## 10. Scope-down: Import / Export / Extract / Deploy without schema compare

**Yes, it works**, provided deploy means *create the package's final schema in a new or
verified-empty database* rather than a reduced incremental Publish. This is also how SSMS
users mostly use these wizards: Import and Export Data-tier Application never compare. Note
that current SSMS "Deploy Data-tier Application" is Publish: it updates an existing database
incrementally and creates one only if missing. Our Deploy is the create-only half of it, and
refuses a non-empty target.

### 10.1 What is avoided

Building a target model, matching renames (`refactor.xml`), destructive-change and data-loss
analysis (`BlockOnPossibleDataLoss`), table rebuilds, drift detection, upgrade planning and
DeployReport XML. Together that is the largest and riskiest piece of DacFx (§ 3.3), and none
of it is needed.

### 10.2 What is still required

| Operation | Still required | Not needed |
|---|---|---|
| BACPAC export | Complete visible catalog and a consistent row set; interoperable model writer (§ 3.1); BCP writer per verified type; portability validation; atomic finalize | Target connection, DDL, emptiness check, registration, compare |
| BACPAC import | Package/target validation; emptiness check; phased create plan (§ 3.2); BCP reader; bulk load with identity and NULL fidelity; deferred constraints and indexes; triggers and security after the load; partial-import reporting | Model writer, pre/post scripts, upgrade plan, rename replay |
| DACPAC extract (schema only) | Complete catalog; model writer with the right DSP; failure on hidden/encrypted definitions and unresolved references | DDL renderer, BCP codec, project compiler |
| DACPAC deploy / script | Model reader; DSP and engine-capability check; one ordered create plan for execution and preview; DB creation separated from database-local batches (Azure: connect, don't `USE`) | Target diff, drops, migrations/rebuilds, drift report |

**Both directions of the model remain**: catalog → model for export and extract, and
model → DDL for import and deploy. Compare is only removed from *deploy*. The model writer
(§ 3.1) and the BCP codec (§ 3.4) are untouched by the scope cut and remain the two hardest
parts.

### 10.3 Features refused in the first release

Each of these needs its own sequencing and is refused before any write, rather than
flattened into "create, then load":

- partition schemes and filegroups (Azure SQL DB allows partitioning only on `PRIMARY`);
- memory-optimized tables;
- temporal tables (current/history ordering, enabling versioning afterwards);
- ledger tables (cryptographic history can't be recreated);
- CDC;
- Always Encrypted and enclave columns;
- CLR, external objects and cross-database references;
- logins and login-mapped users without an explicit mapping;
- packages with pre/post scripts, SQLCMD variables or data.

### 10.4 What would bring compare back

Only a requirement to **update an existing, populated database** from a DACPAC, i.e. the
Publish/Upgrade workflow. If that arrives, it is a separate project on top of the same model,
planner and renderers, with its own data-loss safety gates. Until then the honest product
claim is *verified portability for a documented subset, into a fresh database*.

## 11. Effort and risk

Estimates for the scoped-down product (§ 10), one developer working in this repo family's
usual way. These are **estimates, not measurements**. Lines of code include tests.

### 11.1 Size

| Component | Where | LOC (incl. tests) | Time | Risk |
|---|---|---|---|---|
| OPC container, checksum, limits | gosqlpack `opc` | 0.6–1k | 2–3 days | Low |
| Generic model tree + typed views (MVP subset) | gosqlpack `model` | 2–3k | 1 week | Low–medium |
| Catalog → model writer: tables, columns, PK/UQ/FK/check/default, indexes, schemas | gosqlpack `extract` | 3–5k | 2–3 weeks | **High**: DacFx acceptance |
| Connection-free renderers, split out of the live scripter | **gosmo** | 2–4k changed | 1–2 weeks | Medium: regressions in a widely used scripter |
| Phased create planner + batch executor | gosqlpack `deploy` | 2–3k | 1–2 weeks | Medium |
| BCP codec (verified types only) | gosqlpack `bcp` | 1.5–3k | 1–2 weeks | **High**: silent value corruption |
| Identity-preserving bulk load | **gosmo**, possibly go-mssqldb upstream | 0.3–1k | 2 days–2 weeks | **Unknown until spiked** |
| Import/export orchestration, validation, partial-failure reporting | gosqlpack | 2–3k | 1–2 weeks | Medium |
| Fixture corpus + harness (dev-time SqlPackage, scratch DBs) | gosqlpack `testdata` | 1–2k + fixtures | 1–2 weeks | Low, essential |
| goSSMS: four Tasks dialogs + package browser + CLI | **gossms** | 3–5k | 2–3 weeks | Low–medium |

| Milestone | Total | Calendar |
|---|---|---|
| **MVP** (phases 0–4): SQL Server 2022 profile, rowstore tables, common scalar types | ~18–30k LOC | **~2–3 months** |
| **Breadth** (phase 5): views, routines, triggers, sequences, types, principals, permissions; Azure SQL DB profile; more types | +15–25k LOC | **+3–4 months** |
| **Long tail**: every new SQL Server feature and SqlPackage schema bump (`Sql170`, schema versions) | ongoing | permanent upkeep |

For scale: gosmo is ~77k non-test LOC. `rust-sqlpackage`'s DACPAC writer alone is ~770 KB
of Rust, and it covers *building* only.

### 11.2 Risks

| Risk | Likelihood | Impact | Mitigation |
|---|---|---|---|
| **Silent data corruption** in BACPAC (wrong framing, encoding, NULL vs empty, decimal/time precision) | Low–medium | **Very high** | Value-level checks against SqlPackage-made fixtures in both directions; fail closed on any unverified type or stream version |
| **Go-written packages rejected** by SqlPackage, SSMS or Azure (model shape, missing properties) | **High** at first | Medium (loud, not silent) | Fixture-driven, per feature; ship only verified profiles |
| Identity values not preservable through go-mssqldb bulk copy | Medium | High for import | **Spike first.** Fallbacks: a driver patch upstream, or a pinned-session parameterized INSERT with `IDENTITY_INSERT` (slow), or refusing identity tables |
| gosmo scripter refactor breaks existing scripting | Medium | Medium | Existing gosmo tests; renderers extracted without changing output, byte-compared |
| Undocumented format changes in new SqlPackage releases | Medium, ongoing | Medium | Pin producer versions; a fixture rerun per new release |
| Multi-GB databases: memory, time, ZIP64 | Medium | Medium | Streaming throughout; large-table and ZIP64 fixtures |
| Users expect full SqlPackage parity | High | Product risk | State the subset clearly; refuse unsupported features before any write |
| Legal (formats, MIT ports) | Low | Medium | Microsoft Open Specifications terms; attribution for ports |

### 11.3 Go / no-go: two one-week spikes first

1. **Identity-preserving bulk load.** Through go-mssqldb, load rows with gapped identity values and FK references into an empty table, on SQL Server 2022 and Azure SQL DB. *Pass* = values and the next generated identity are as expected.
2. **Format round trip.** Use a small database with ~10 common types (NULLs, Unicode, `MAX`, decimal, `datetime2`). SqlPackage-made BACPAC → Go reader must give values equal to the source. A Go-written DACPAC for 3 tables with keys must be accepted by SqlPackage Publish and produce a matching catalog.

If both pass, the MVP estimate holds. If (1) fails, import needs a driver change or a slow path.
If (2) shows systematic rejection, extend the fixture-learning phase before any UI work.

## 12. References

- MS-DACPAC: https://learn.microsoft.com/en-us/openspecs/sql_data_portability/ms-dacpac/c62984e2-0ab5-430d-b0e1-9b38835cc244
- MS-DPBACPAC: https://learn.microsoft.com/en-us/openspecs/sql_data_portability/ms-dpbacpac/b0a6e85b-597d-4d74-b7fe-ed0c27a5a249
- MS-BCP: https://learn.microsoft.com/en-us/openspecs/sql_data_portability/ms-bcp/53a28c17-fb41-4e28-883b-0f3eb304e94a
- Native BCP format: https://learn.microsoft.com/en-us/sql/relational-databases/import-export/use-native-format-to-import-or-export-data-sql-server
- SqlPackage Publish / Import / Export: https://learn.microsoft.com/en-us/sql/tools/sqlpackage/sqlpackage-publish , …/sqlpackage-import , …/sqlpackage-export
- Target platforms (DSP): https://learn.microsoft.com/en-us/sql/tools/sql-database-projects/concepts/target-platform
- Editing a BACPAC (checksum): https://techcommunity.microsoft.com/blog/azuredbsupport/editing-a-bacpac-file/368931
- DacFx repo (Microsoft.Build.Sql only): https://github.com/microsoft/DacFx
- SqlScriptDOM (MIT parser): https://github.com/microsoft/SqlScriptDOM
- rust-sqlpackage (MIT): https://github.com/bethmaloney/rust-sqlpackage
- BusinessCentral.AL.Runner BCP reader: https://github.com/aldevtools/BusinessCentral.AL.Runner
- tsql-lite BACPAC (MIT): https://github.com/adrpino/tsql-lite
- BusinessCentral.DbReader (MIT, C#): https://github.com/StefanMaron/BusinessCentral.DbReader
