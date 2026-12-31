# DACPAC and BACPAC: what the formats are

Research for `docs/sqlpackage-plan.md`, 2026-12-31. Every claim is marked:

- **[D]** documented by Microsoft (source in § Sources).
- **[O]** observed: in a package written by Microsoft's sqlpackage 170.4.83.3,
  or in what that tool did with a package we altered. Source databases were
  disposable ones on SQL Server 2016 SP3, 2017 and 2025.
- **[I]** inferred; to be proved by the step that depends on it.
- **[T]** reported by a third-party project, not checked here.

Nothing here comes from decompiling DacFx, and implementation work must keep to
that: the tool is a black box we feed and observe.

## Published specifications

- **[MS-DACPAC] does not describe today's files.** [D] It covers the DAC 1.x/2.x
  XML (namespaces `…/RelationalEngine/Serialization/2009/08`, `2010/11`,
  `2011/03`, root element `Instances`; SQL Server 2008 R2 and 2012 era).
  Current packages use root `DataSchemaModel` in
  `http://schemas.microsoft.com/sqlserver/dac/Serialization/2012/02`. [O]
- [MS-DPDACPAC] is an overview of the same older format. [D]
- `schemas.microsoft.com/sqlserver/dac/Serialization/2012/02` returned no
  schema document when fetched. [O]
- No Microsoft document was found for `model.xml`'s vocabulary, `Origin.xml`,
  or the row encoding. The bcp native-format page describes bcp, and **the
  BACPAC encoding differs from it** (§ Row data).
- `github.com/microsoft/DacFx` (MIT) holds the Microsoft.Build.Sql project SDK,
  templates and release notes, not the source of DacFx or sqlpackage. [O]
- The public API reference (`Microsoft.SqlServer.Dac.Model`) is the best
  documented source for object types, property names and enum numbers. The
  numbers match the XML where checked: `PermissionType` Select 2, Connect 1035,
  Execute 1070, ViewDefinition 1088. [D][O]

## Container

A zip in Open Packaging form. [O]

| Part | dacpac | bacpac | Contents |
|---|---|---|---|
| `model.xml` | yes | yes | the schema |
| `DacMetadata.xml` | yes | yes | `DacType`: `Name`, `Version` (bacpac: `0.0.0.0`), optional description |
| `Origin.xml` | yes | yes | provenance, versions, checksum |
| `[Content_Types].xml` | yes | yes | `xml` → `text/xml`; bacpac adds `BCP` and `BIN` → `application/octet-stream`, `rels` |
| `_rels/.rels` | no | yes | two relationships per data file, types `table=<name>` and `schema=<name>` |
| `Data/<schema>.<table>/TableData-NNN-MMMMM.BCP` | optional | yes | rows |
| `Data/<schema>.<table>/BlobData-<GUID>.BIN` | [I] | yes | one large binary value (§ Files and sizes) |
| `predeploy.sql`, `postdeploy.sql` | optional | no | deployment scripts |
| `refactor.xml` | optional | no | rename log |

- XML parts are UTF-8; some start with a byte-order mark. Deflate. [O]
- Table folder names are percent-encoded: `dbo.[we ird.$%/x]` →
  `dbo.we%20ird.%24%25%2Fx`. [O]
  All but ASCII letters, digits and `-_.~` is encoded, as UTF-8 bytes. [O]
- **A folder does not name its table**: `[a.b].[c]` and `[a].[b.c]` share
  `a.b.c`. Export fails when both have rows; with one, only `_rels/.rels` tells
  whose they are. [O]
- **A table with no rows has no folder.** [O]
- **Export fails when two tables with rows differ only in case** (`dbo.Item`,
  `dbo.ITEM`): "Bacpac package part already exists". [O]
- `BlobData` files have no relationship. [O]
- `Script` accepts a package without `DacMetadata.xml`, with parts it does not
  know, with folder entries, with `origin.xml` for `Origin.xml`, and with a
  lower-case checksum. Without `[Content_Types].xml` it finds no part at all. [O]
- `_rels/.rels` may be empty: Import still loaded every table. We write it
  anyway. [O]
- Part order in the zip does not matter; Go's `archive/zip` output, both
  streamed (data descriptors) and `CreateRaw` with pre-compressed data, is
  accepted. [O]
- `predeploy.sql`, `postdeploy.sql` and `refactor.xml` are the names a
  project-built package uses; hand-added to an extracted package they were
  honoured too, SQLCMD variables included. Content types gain `sql` →
  `text/plain`. In `refactor.xml` the root `Operations` has **no namespace**
  while each `Operation` has the 2012/02 one. [O]
- Zip64 for entries or archives over 4 GiB: expected to work, not tested. [I]

### Origin.xml

`DacOrigin` holds `PackageProperties` (`Version` 3.0.0.0 for most dacpacs, 3.1.0.0
for a bacpac, a project-built package and the corpus's `14/server.dacpac`; `ContainsExportedData`; `StreamVersions` with
`Data` 2.0.0.0 and `DeploymentContributors` 1.0.0.0), `Operation` (identity
GUID, start, end, product name, version, schema), `Server` (`@@VERSION` text and
`ObjectCounts`), `ExportStatistics` (`SourceDatabaseSize`,
`TableRowCountTotalTag`), `Checksums`, `ModelSchemaVersion`. [O]

- **The checksum is mandatory and enforced**: upper-case hex SHA-256 of the raw
  `model.xml` bytes. Wrong: "calculated checksum … is different". Absent:
  "missing or corrupted". [O]
- Only `model.xml` has a checksum. **Row data has none.** [O]
- No signature or secret is involved, so any tool can write a valid package. [O]

## model.xml

```xml
<DataSchemaModel FileFormatVersion="1.2" SchemaVersion="3.5"
  DspName="Microsoft.Data.Tools.Schema.Sql.Sql170DatabaseSchemaProvider"
  CollationLcid="1033" CollationCaseSensitive="False" xmlns="…/2012/02">
  <Header>…</Header>?
  <Model> <Element Type="SqlTable" Name="[dbo].[T]"> … </Element> … </Model>
</DataSchemaModel>
```

A generic graph, not a schema per object type. [O]

- `Element` (`Type`, `Name`, sometimes `Disambiguator`) holds `Property`,
  `Relationship`, `Annotation`, `AttachedAnnotation`.
- `Property` is `Name` + `Value` attribute, or a `<Value>` child with CDATA for
  scripts, carrying `QuotedIdentifiers` and `AnsiNulls` for module bodies.
- `Relationship` holds `Entry`s, each a nested `Element` or a `References`
  (`Name`, `ExternalSource="BuiltIns"` for system types, `[dbo]`, `[PRIMARY]`).
- `DspName` tracks the platform: `Sql130` (2016), `Sql140`, `Sql170` seen;
  `SqlAzureV12` for Azure SQL Database [T].
- **`SchemaVersion` rises with the features used**: the same tool wrote 2.9,
  3.3, 3.5 and 3.6 for different databases. A 3.5 model relabelled 2.9 was
  accepted; 9.9 was refused as "not supported". [O]
- Most defaults are left out: `IsNullable` appears only when `False`, a clustered
  primary key has no `IsClustered`; table types reverse both. [O] The table of
  defaults is the tags in `gosmo/dac/model/views_*.go`; written out in full, they
  make no difference to `Script`. [O]
- `Script` refuses a property name that its element type does not have, so it can
  check a name. [O]
- `Header` holds `CustomData` (`Category`) with `Metadata` name and value:
  `AnsiNulls`, `QuotedIdentifier`, `CompatibilityMode`, `SqlCmdVariables`. Only
  the project-built package had one; a variable's default was **not** carried. [O]
  A reference to another project is there too, `Category="Reference"
  Type="SqlSchema"` with `FileName` (the **absolute path on the build host**),
  `LogicalName` and `ExternalParts` (`[$(ShopDb)]`). [O]

### Observed element types

Schema objects: `SqlTable`, `SqlSimpleColumn`, `SqlComputedColumn`,
`SqlColumnSet`, `SqlTypeSpecifier`, `SqlXmlTypeSpecifier`,
`SqlVectorTypeSpecifier`, `SqlPrimaryKeyConstraint`, `SqlUniqueConstraint`,
`SqlForeignKeyConstraint`, `SqlCheckConstraint`, `SqlDefaultConstraint`,
`SqlIndex`, `SqlColumnStoreIndex`, `SqlXmlIndex`, `SqlSpatialIndex`,
`SqlIndexedColumnSpecification`, `SqlDataCompressionOption`, `SqlStatistic`,
`SqlView`, `SqlProcedure`, `SqlScalarFunction`,
`SqlInlineTableValuedFunction`, `SqlMultiStatementTableValuedFunction`,
`SqlScriptFunctionImplementation`, `SqlSubroutineParameter`, `SqlDmlTrigger`,
`SqlDatabaseDdlTrigger`, `SqlUserDefinedDataType`, `SqlTableType` (with its own
`SqlTableType…` children), `SqlSequence`, `SqlSynonym`, `SqlSchema`, `SqlRole`,
`SqlRoleMembership`, `SqlUser`, `SqlPermissionStatement`,
`SqlExtendedProperty`, `SqlPartitionFunction`, `SqlPartitionScheme`,
`SqlPartitionValue`, `SqlFilegroupSpecifier`, `SqlXmlSchemaCollection`,
`SqlSecurityPolicy`, `SqlSecurityPredicate`, `SqlRule`, `SqlDefault`,
`SqlMessageType`, `SqlContract`, `SqlQueue`, `SqlService`,
`SqlDatabaseOptions`. [O]

### Details that will bite

- **Module text is split.** `BodyScript`/`QueryScript` holds what follows `AS`;
  the `CREATE … AS` head is in a `SysCommentsObjectAnnotation`
  (`HeaderContents`, `FooterContents`, `Length`). With it, the original text is
  replayed; without it, DacFx regenerates a head from the model. [O]
- Parameters, their defaults, and a multi-statement function's returned table
  are modelled apart from the text. The catalog does not expose T-SQL parameter
  defaults, so **the head must be parsed**. [O]
- System-named constraints are elements with no `Name`; the real name sits in a
  `SqlInlineConstraintAnnotation`, tied to its column or table by
  `Disambiguator`. [O]
- An identity column records its current value (`OnlinePropertyAnnotation`
  `[LastValue]`), a sequence its `[CurrentValue]`. [O]
- An unresolved reference is a `PersistedResolvableAnnotation`; one `Entry` can
  hold several, one for each kind of object it could be. An `Entry` can be
  empty: a dependency without an element. [O]
- **Line ends in a script are kept raw inside the CDATA**, CR LF and lone CR
  alike, and Publish restores them. In an attribute they are `&#xD;&#xA;`. An
  XML reader that normalises line ends, Go's `encoding/xml` among them, loses
  them. White space at the end of a module is dropped. [O]
- A control character is written as `&#x1;`, outside the CDATA
  (`]]>&#x1;<![CDATA[`), which XML 1.0 forbids and Go refuses. `]]>` is split into two
  sections. Half a surrogate pair in a module makes Extract fail. [O]
- `Length` counts the UTF-16 units of `HeaderContents` + body +
  `FooterContents`. [O]
- A reference is spelled as its target is declared, also in a project whose
  source spells it otherwise. [O]
- **An absent `Scale` is 0**, not the type's default: `datetime2` has `Scale="7"`,
  `datetime2(0)` has none. [O]
- An absent sequence `StartValue` is the server's default, the lowest value of an
  ascending sequence and the highest of a descending one. [O]
- An automatic spatial grid has no `Tessellation` and four densities of 0; a
  manual one leaves out densities of `MEDIUM`. [O]
- `RetentionUnit` is numbered as in `sys.tables`: 3 day to 6 year. [O]
- Whether an absent `QueryStoreDesiredState` is off or on depends on the
  platform. An absent `ServiceBrokerOption` is `DISABLE_BROKER`. [O]
- **Extract loses, without a word**: that a unique constraint is disabled, and
  its compression then; that an index inside a table type is clustered; the
  scoped configurations `IDENTITY_CACHE` and `OPTIMIZE_FOR_AD_HOC_WORKLOADS`. [O]
- **A boundary value of a date type is written `'02/03/2024 04:05:06'`, month
  first**, so a session in German or `DATEFORMAT dmy` creates another partition
  function without an error. Extract also drops its fraction of a second. [O]
- `Filegroup` is written for all that is not in the default filegroup, and for an
  index in the default one when its table is elsewhere. `FilegroupForTextImage` is
  written even if it is the table's own; without it the texts are in the default
  one, where `CREATE TABLE … ON fg2` alone would not put them. [O]
- `MaskingFunction` has its quotes doubled, as in a literal. [O]
- A `date` column has `IsMax="True"` in some packages; it means nothing. [O]
- A disabled constraint has a `Name` also when the server made it up; the inline
  annotation with the same name tells. Created again, the name is the user's. [O]
- `RetentionUnit="-1"` is written for an infinite temporal retention on 2017 and
  2025, not on 2016. [O]
- An XML schema collection is stored as the server's rewritten XSD. [O]
- Permission element names encode grant, permission, class, grantee, grantor and
  object: `[Grant.Select.Object].[app_role].[dbo].[dbo].[Customer]`. [O]
- `SqlLogin` and `SqlApplicationRole` have a `Password`: random text, new in each
  package, never the real one. [O]
- A node or edge table's hidden index is there as `GRAPH_UNIQUE_INDEX_<32 hex>`,
  a new name in each database. [O]
- `rowversion`, not `timestamp`; geography is `[sys].[geography]`. [O]

### Packages built from a SQL project

One small project, Microsoft.Build.Sql 2.2.0, .NET SDK 10.0.405. [O]

- Expressions are the author's text (`qty between 1 and 5`, `1`, `qty*2`), where
  an extracted package has the server's (`[qty]>=(1) AND [qty]<=(5)`, `((1))`).
- Unnamed constraints have an inline annotation with a `Disambiguator` and no
  name at all.
- `SysCommentsObjectAnnotation` adds `Offset`.
- Database options are the project's defaults, not a server's.

### How exact must a writer be?

Tested by altering an extracted package, fixing its checksum, and asking
sqlpackage to `Script` it against the database it came from. "No difference"
means it planned nothing. The four "no difference" rows were repeated under the
strict settings below. [O]

| Removed from model.xml | Result |
|---|---|
| nothing (re-zipped only) | no difference |
| all dependency relationships (`BodyDependencies`, `QueryDependencies`, `ExpressionDependencies`, …) | no difference against the source, but **creating from empty can fail**, below |
| `SysCommentsObjectAnnotation` | no difference; a create script regenerates module heads |
| inline-constraint annotations | no difference; constraints print as `<unnamed>` |
| view columns | **refused** when an index references `[dbo].[V].[id]` |
| module parameters, dependencies kept | **refused**: dangling reference to `[@a]` |
| module parameters and dependencies | accepted, but **every such module is altered** |
| queue columns | accepted, but the queue is altered on every publish |

So every reference must resolve, and parameters and columns must be complete.

**Dependencies are needed for creation order.** A table whose computed column
and check constraint call `dbo.Zf` publishes with its dependency relationships
and fails without them: "Creating Table", Msg 4121, function not found. DacFx
recovers some order by itself (the 60 KB model above still created), not all. [O]

**A default `Script` is a weak judge.** It planned nothing for a package from
which a table, a procedure and every permission had been removed: drops of
objects, permissions and role members are off by default, and many `Ignore…`
options are on. With every `Drop…NotInSource=True` and every `Ignore…=False` the
missing table and permissions were reported, and an unaltered package still
showed no difference. [O]

Two false reports of the strict settings, against the database a package came
from: a multi-statement function is altered when its returned table has a `CHECK`
or a numeric `DEFAULT`; and `EXECUTE sys.sp_db_selective_xml_index …, 'ON'` is
written whenever the package has a selective XML index. [O]

`Script` also takes a second package as the target (`/TargetFile:`,
`/TargetDatabaseName:` still required), which needs no server and takes about 3 s
instead of 20 to 45. [O]

Attributes of supported objects travel too, and are easy to miss:
`IsChangeTrackingOn`, `IsTrackColumnsUpdatedOn`,
`ChangeTrackingRetentionPeriod`, `SensitivityLabel`,
`SensitivityInformationType`, `LockEscalation`, `InsertOrderRestriction`
(trigger order). [O]

### What Export refuses

Export validates and fails (exit 1) where Extract does not: a view on a dropped
table or a missing column (SQL71501), a three-part name to another database,
`msdb` included (SQL71562). [O] Objects are limited to Azure SQL Database's
surface area. [D]

## Row data (`.BCP`)

Rows only: no header, count, delimiter or trailer. Columns are in `model.xml`
order. [O] Encoding was **identical from 2016, 2017 and 2025**. [O]

Prefix = little-endian byte length. All bits set = NULL, but for `sql_variant`.
Length 0 = empty.

| Type | Prefix, nullable | Prefix, NOT NULL | Value |
|---|---|---|---|
| `tinyint` `smallint` `int` `bigint` | 1 | none | little-endian |
| `real`, `float(1-24)` / `float` | 1 | none | IEEE 4 / 8 bytes |
| `money` / `smallmoney` | 1 | none | 8 bytes, high dword first / 4 bytes; ×10⁻⁴ |
| `bit` | 1 | **1** | 1 byte |
| `decimal` `numeric` | 1 | **1** | always 0x13: precision, scale, sign (1 = positive), 16-byte LE magnitude |
| `uniqueidentifier` | 1 | **1** | 16 bytes, SQL Server order |
| `date` | 1 | none | 3 bytes, days since 0001-01-01 |
| `time(n)` | 1 | none | **always 5 bytes at scale 7** |
| `datetime2(n)` | 1 | none | **always 8 bytes at scale 7**: time, then date |
| `datetimeoffset(n)` | 1 | none | **always 10 bytes at scale 7**: UTC time, UTC date, offset in minutes (int16) |
| `datetime` / `smalldatetime` | 1 | none | days int32 + 1/300 s uint32 / days uint16 + minutes uint16 |
| `char(n)` | 2 | **none** | UTF-16LE, exactly 2n bytes, space-padded |
| `nchar(n)` `varchar(n)` `nvarchar(n)` `sysname` | 2 | 2 | **UTF-16LE, `varchar` too** |
| `binary(n)` `varbinary(n)` `rowversion` | 2 | 2 | bytes |
| `text` `ntext` / `image` | 4 | 4 | UTF-16LE / bytes |
| `varchar(max)` `nvarchar(max)` `xml` `json` `vector` | 8 | 8 | UTF-16LE text; `xml` with no BOM; `vector` as `[1,2,3]` |
| `varbinary(max)` `geometry` `geography` `hierarchyid` | 8 | 8 | bytes, the CLR serialization |
| `sql_variant` | 4, **NULL is length 0** | 4 | type byte, property-length byte, properties, value |
| alias type | as its base type | | the alias's own nullability applies |

[O] for every row, from chosen values. `gosmo/dac/bcp` reads every data file of
the corpus and writes the same bytes again.

- **All character data is UTF-16LE**, whatever the collation, UTF-8 and
  double-byte ones included. No code page is needed to decode. [O]
- `char(n)` NOT NULL is 2n bytes even where the column's n counts bytes:
  `N'日本'` in a Japanese `char(8)` is 2 characters and 6 spaces. An importer
  must drop the surplus spaces. [O]
- **8-byte prefix, chunked form**: `FE FF FF FF FF FF FF FF`, then chunks of
  4-byte length + data, ended by a zero length. Microsoft uses it, with 4 MiB
  chunks, for `varchar(max)`, `nvarchar(max)` and `xml` of **more than 5 MiB**
  (5,242,880 bytes of UTF-16 is still plain). [O] `json` and `vector` the same [I].
  `image` (12 MB) and `geometry` (6.4 MB) stay plain. [O]
  **Import accepts both forms** at 24 MB, and 2-byte chunks. [O]
- `sql_variant`: `38` int, `7F` bigint, `34` smallint, `30` tinyint, `32` bit,
  `6A`/`6C` decimal/numeric (precision, scale; value sign + 16 bytes), `3C`
  money, `7A` smallmoney, `3E` float, `3B` real, `28` date, `29` time (scale;
  value 5 bytes at scale 7), `2A` datetime2, `2B` datetimeoffset, `3D` datetime,
  `3A` smalldatetime, `AF` char, `A7` varchar, `EF` nchar, `E7` nvarchar
  (5-byte collation, 2-byte length: the value's own, not the declared one),
  `AD` binary, `A5` varbinary (2-byte
  length), `24` uniqueidentifier. Text here **is** in its own code page. [O]

### Which columns are present

| Column | In the data? |
|---|---|
| identity | yes; Import keeps the values [O] |
| computed, persisted or not | no [O] |
| `rowversion` | yes; Import discards it, the server assigns new ones [O] |
| sparse, table has a column set | no; the column set XML carries them [O] |
| temporal period columns, hidden or not | yes; the history table is a table of its own [O] |
| graph `$node_id`, `$from_id`, `$to_id` | yes, as JSON text, 2-byte prefix, before the user columns [O] |

### Files and sizes

- A table's rows are split into `TableData-NNN-…` files of roughly 4 MiB each
  (4.0 to 6.7 MB seen); a file always ends at a row end, so one 24 MB row makes
  one 24 MB file. [O] `MMMMM` counts on within one `NNN`: `000-00001` followed a 24 MB value. [O]
- **A large binary value is a file of its own.** The `varbinary(max)` cell then
  holds the ASCII text `!BIN_FILE!:<GUID>` (47 bytes) and the value is
  `BlobData-<GUID>.BIN` in the same folder, raw. It starts at exactly **4,116,480
  bytes** (512 × 8040), whatever else is in the row, and only for
  `varbinary(max)`. A real value of that text is exported as it is, and Import
  keeps it when there is no such file. [O]
- Files of one table are independent of each other and unordered. [O]
- sqlpackage buffers table data in a temporary directory "relative to the full
  size of the database". [D] Azure documents up to three times the database. [D]
- Export is **not** transactionally consistent unless nobody writes. [D]

### Import, as Microsoft does it

1. Create the database and the whole schema, constraints included. [O]
2. For each temporal table, `SYSTEM_VERSIONING = OFF`, `DROP PERIOD`. [O]
3. Bulk load, up to 8 at a time by default, with indexes disabled first
   (`DisableIndexesForDataPhase`, default true). [D]
4. Rebuild those indexes. [D]
5. Re-add the period, restore `HIDDEN`, turn versioning on with
   `DATA_CONSISTENCY_CHECK = OFF`. [O]

How it treats foreign keys and triggers during the load was not observed.

**Microsoft's Import loses `sql_variant` types**: decimal(5,2) and money came
back `numeric(38,…)`, date and datetime2 as `datetime`, varchar as `nvarchar`,
binary as `varbinary`. [O] Our row comparisons must expect it.

It has other faults, all seen on 2025 with 170.4.83.3: [O]

- An edge constraint (graph) comes back disabled and untrusted.
- `COLUMNSTORE_ARCHIVE` on a partitioned, filtered nonclustered columnstore index
  is lost.
- Of two tables whose names differ only in case, one gets the other's rows:
  "Parsing error", or wrong data if the layouts agree [I].
- A table or column named like a SQLCMD variable (`[$(var)]`) fails: "The variable
  var could not be found". Export wrote it without complaint.
- A table with two `json` and two `vector` columns never loads: "The incoming
  tabular data stream (TDS) protocol stream is incorrect", retried for more than
  17 minutes. Two columns of either type, or one of each, load.

## Publish, as Microsoft does it

From scripts and reports generated against drifted databases. [O] unless noted.

- The script is SQLCMD-mode: `:setvar`, `:on error exit`, a mode check, `USE`,
  then steps separated by `GO`, each preceded by a `PRINT`.
- Data-loss guard: before the change, `IF EXISTS (select top 1 1 from T)
  RAISERROR(…, 16, 127)`, for a dropped column, a dropped table, a narrowing
  type change, and a NOT NULL column with no default. **It tests for any row,
  not for rows that would lose data.**
- Reordered or mid-table columns cause a **table rebuild**: `tmp_ms_xx_T`,
  copy with `IDENTITY_INSERT`, drop, `sp_rename` of table and constraints,
  serializable transaction. `IgnoreColumnOrder=True` gives `ALTER TABLE`.
- `GenerateSmartDefaults` adds a temporary default, then drops it.
- `IncludeTransactionalScripts` wraps each step in `@@ERROR`/`@@TRANCOUNT`
  bookkeeping through `#tmpErrors`.
- New constraints go in `WITH NOCHECK` and are checked in a final cursor loop.
- A rebuild of a table under row-level security is refused unless
  `AllowUnsafeRowLevelSecurityDataMovement`.
- DDL triggers are disabled for the run and only those meant to be on are
  re-enabled.
- `refactor.xml` becomes `sp_rename`, recorded in `dbo.__RefactorLog`.
- **DeployReport**: `DeploymentReport` (`…/dac/DeployReport/2012/02`) with
  `Alerts` (`DataMotion`, `CreateClusteredIndex`, `DataIssue`) and `Operations`
  (`Drop`, `Create`, `Alter`, `TableRebuild`; others exist [I]).
- **DriftReport**: `DriftReport` (`…/dac/DriftReport/2012/02`) with
  `Additions`, `Removals`, `Modifications` of `Object Name Parent Type`. It
  needs a registered database: `RegisterDataTierApplication` stores the package
  as a zip in `msdb.dbo.sysdac_instances_internal.type_stream`.
- Defaults that destroy: constraints, indexes, DML triggers, statistics and
  extended properties missing from the package **are dropped** by default.
  `CreateNewDatabase=True` emits `DROP DATABASE`.
- A pre-deployment script may move rows away so that a guarded drop then passes.
- **Publish profile**: an MSBuild `Project` whose `PropertyGroup` elements are
  the `/p:` names plus `TargetDatabaseName`, and whose `ItemGroup` holds
  `SqlCmdVariable Include` + `Value`. A minimal one was accepted, and
  so were unknown elements.

### Normalising expressions

The catalog stores rewritten expressions (`BETWEEN` becomes two comparisons,
`IN` an `OR` list in reverse, `CONVERT` gains brackets). A project-built package
holds the author's text, so a text comparison reports false differences. Creating
the same constraint, default, computed column or filtered index on a `#temp`
table and reading `tempdb.sys.*` back returned **the server's own form, identical
on 2016 and 2025**. [O] It needs a connection, and an
expression calling a user function fails (Msg 4121, 2016 and 2025). [O] Alias
types need replacing by their base type. [I]

## The command line of sqlpackage

Seen with 170.4.83.3; its help is wrong or silent on most of it. [O]

- The prefix is `/` or `-`; `--` is refused. The value follows a colon; `=` is
  refused. A switch may have no value, or end in `+` or `-`; `yes` and `1` are
  refused.
- A parameter given twice is refused, but for `/p:TableData`, `ExcludeObjectType`,
  `DoNotDropObjectType` and `/v:`, where the **first** value of a variable counts.
  `/p:Name=` without a value is refused.
- A response file is `@file`. The `/@file` of the help is refused. Words are parted
  by white space, double quotes group and are dropped, a backslash is literal, `#`
  at the start of a word begins a comment, and files nest, relative to the
  working directory. One that names itself ends in a stack overflow.
- `TableRowCountTotalTag` of `Origin.xml` is also in a DACPAC without data, so it is
  the catalog's count and not one of the rows written.

## go-mssqldb bulk copy (v1.12.0)

Probed live on 2025. [O]

| Case | Result |
|---|---|
| identity values, `hierarchyid`/`geometry` as bytes, `xml`, `json`, `vector` as text, extremes of `decimal`, `money`, `datetime2`, `datetimeoffset` | loaded exactly |
| column set of a sparse table | loaded |
| graph `$node_id` | loaded, using the real `$node_id_<hex>` name |
| `nvarchar` from raw UTF-16 bytes, unpaired surrogate included | loaded exactly |
| `rowversion` | refused by the server, as expected: leave it out |
| `sql_variant` | **panics** (`makeDecl` for type 0x62) |
| `varchar` whose code page differs from the database's | **wrong characters**: no `COLLATE` in the bulk declaration (already in `docs/open-threads.md` § Blocked on go-mssqldb) |
| sparse columns by name when a column set exists | not visible to the driver |
| NULL into a nullable column with a default | **stores the default** unless `KeepNulls` is set |
| 8 parallel loads into one table (clustered, unique, GUID key; heap with `TABLOCK`) | no deadlock, no lost rows |
| 200,000 rows of 1 KB | 1.2 s, 3 MB heap: it streams |

The driver decodes `nvarchar` through Go strings, so an unpaired surrogate
would be lost on read; `CAST(… AS varbinary(max))` returns the exact bytes the
BCP file wants. [I]

## Other implementations

| Project | Language, license | Covers | Wrong or missing |
|---|---|---|---|
| [gsiems/bac-tract](https://github.com/gsiems/bac-tract) | Go, MIT | reads an **unzipped** bacpac; CSV, DDL, Oracle, PostgreSQL output | Infers widths by stripping trailing zeros and special-cases "adulterated" columns through a hand-written exceptions file. All four "anomalies" in its README are the prefix rules above misread: `bit` NOT NULL has a prefix, and six stray `00` or `FF` bytes are the rest of an 8-byte `(max)` prefix read as 2. No `nchar`, `sql_variant`, `xml`, `image`, `datetimeoffset`, `hierarchyid`, `geometry` reader. No writing |
| [StefanMaron/BusinessCentral.DbReader](https://github.com/StefanMaron/BusinessCentral.DbReader) | C#, MIT | reads bacpac and bak; checks `Origin.xml`; framing proved value by value against sqlpackage | Refuses types it never saw (`money`, `smalldatetime`, `datetimeoffset`, `xml`, CLR). Read only. Its provenance notes agree with our table everywhere they overlap |
| [kineco-au/bacpac-importer](https://github.com/kineco-au/bacpac-importer) | TypeScript (Bun), MIT | to SQLite, PostgreSQL, MySQL | Refuses `sql_variant`, spatial, `hierarchyid`; its README lists many types as unconfirmed; decodes `varchar` with a code page option, though the data is UTF-16 |
| [SchizoDuckie/BCPview](https://github.com/SchizoDuckie/BCPview) | C++, no license file found | views one `.BCP` file | Tries layouts until one parses; tested on synthetic files. **No license: do not copy** |
| [Elfsquad/bacpac2sqlite](https://github.com/Elfsquad/bacpac2sqlite), [AdamRossWalker/BACPACToD](https://github.com/AdamRossWalker/BACPACToD) | C# MIT; D, no license | readers | source not examined |
| [rr-wfm/MSBuild.Sdk.SqlProj](https://github.com/rr-wfm/MSBuild.Sdk.SqlProj), DacpacMerge, dacpac-diff and similar | C#, mostly MIT | build, merge, diff | wrappers over DacFx or XML edits, by their descriptions |

**No implementation found writes a bacpac, or publishes a dacpac, without
DacFx.** A search of GitHub and the web, so absence is not proof. We take facts,
not code, from the MIT projects; the table above was derived from our own bytes.

## What gosmo has

Checked against the source on 2026-12-31.

| Need | In gosmo | Gap |
|---|---|---|
| Catalog reads | per-object readers for nearly every type in the model | many are one or more round trips per object; Extract needs set-based reads |
| Dependency order | `orderObjects`, `readOrderEdges` (unexported) | works on live catalog keys; needs a form that takes a model |
| DDL text | `Scripter`, `ScriptDatabaseObjectList` | reads the server as it writes; cannot script from a file. Useful as a cross-check of the new generator |
| Bulk load | `Database.BulkInsert`: streaming, exact value checks | one batch per call; re-reads columns each call; the two driver gaps above |
| `sql_variant` text | `variantExprs`, `variantLiteral` (unexported) | reusable for the staging path |
| Lexer | `tsql.Spans` | finds literals, comments, names; no grammar |
| Quoting, version gates, retry, script capture | yes | none |
| Packages, model, comparison, deployment plan | none | all new |

gokit has `fileutil.CreateStream` for an atomic streamed output file.

## Sources

- SqlPackage docs: [overview](https://learn.microsoft.com/en-us/sql/tools/sqlpackage/sqlpackage),
  [Extract](https://learn.microsoft.com/en-us/sql/tools/sqlpackage/sqlpackage-extract),
  [Publish](https://learn.microsoft.com/en-us/sql/tools/sqlpackage/sqlpackage-publish),
  [Export](https://learn.microsoft.com/en-us/sql/tools/sqlpackage/sqlpackage-export),
  [Import](https://learn.microsoft.com/en-us/sql/tools/sqlpackage/sqlpackage-import),
  [Script](https://learn.microsoft.com/en-us/sql/tools/sqlpackage/sqlpackage-script),
  [DeployReport and DriftReport](https://learn.microsoft.com/en-us/sql/tools/sqlpackage/sqlpackage-deploy-drift-report),
  [troubleshooting](https://learn.microsoft.com/en-us/sql/tools/sqlpackage/troubleshooting-issues-and-performance-with-sqlpackage);
  property lists and defaults from `sqlpackage /?` 170.4.83.3
- [[MS-DACPAC]](https://learn.microsoft.com/en-us/openspecs/sql_data_portability/ms-dacpac/c62984e2-0ab5-430d-b0e1-9b38835cc244),
  [[MS-DPDACPAC]](https://learn.microsoft.com/en-us/openspecs/sql_data_portability/ms-dpdacpac/2490dbe5-6197-493e-ac67-7a46521d2ea5)
- [Data-tier applications and the SSMS wizards](https://learn.microsoft.com/en-us/sql/relational-databases/data-tier-applications/data-tier-applications)
- [Microsoft.SqlServer.Dac.Model](https://learn.microsoft.com/en-us/dotnet/api/microsoft.sqlserver.dac.model),
  [microsoft/DacFx](https://github.com/microsoft/DacFx)
- [Azure SQL export limits](https://learn.microsoft.com/en-us/azure/azure-sql/database/database-export)
