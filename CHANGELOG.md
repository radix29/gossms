# Changelog

All notable changes to goSSMS are documented in this file. Format loosely
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); detailed
entries start with v0.0.2 onward.

## [1.1.0] - 2026-12-29

**Policy Management**, **Search Objects**, data import and export, a
**Deadlocks** viewer, visible transactions and much wider IntelliSense, with
fixes across the editor, availability groups and replication. Built on gosmo
v0.7.2, tuikit v0.3.1 and gokit v0.0.4.

### Added

- **Policy Management** (Management): policies, conditions, facets and
  categories; New and Properties dialogs with a condition expression editor;
  Import and Export of SSMS policy files; Evaluate for the database, login,
  server and naming facets (it changes nothing); View History; feature
  properties. [Details](docs/policy-management.md).
- **Search Objects** (View, Ctrl+P): find an object by name, column or
  definition, in one database or all, and go to it or open its definition.
- **Import Data** on a table (`.csv`, `.tsv`, `.jsonl`) and **Export Data** on
  a table or view, both run as Background Tasks.
- **Data scripting**: Generate Scripts writes schema, data or both, with
  progress and Cancel; **Script Data as INSERT** on a table.
- **Deadlocks** (Tools > Deadlocks): the deadlocks `system_health` recorded,
  with who waited for what and the statements involved.
- **Transactions**: query windows show open transactions (`TRAN n`), with
  Query > Commit Transaction and Rollback Transaction. The status bar names the
  active query's connection.
- **Confirm destructive statements** option, off by default: asks before an
  `UPDATE`/`DELETE` with no `WHERE` or join, `TRUNCATE TABLE`, `DROP TABLE`
  and `DROP DATABASE`.
- **IntelliSense**: variables, parameters and `@@` functions; procedure
  parameters; foreign-key join conditions; `SELECT *` expansion and `INSERT`
  column lists; `CREATE`/`ALTER`/`DROP`, DDL option lists, `SET` and
  `ALTER DATABASE` options; security statements; statement templates,
  control-of-flow, `PIVOT`, `APPLY` and `RETURN`; nested scopes and
  parenthesised joins; names are bracketed when needed; an option underlines
  unknown table names.
- **Editor**: matching parenthesis and `BEGIN`/`CASE`/`END` highlighting, Go to
  Line (Ctrl+G), line and column in the status bar, column selection, marks on
  invisible characters, word-at-a-time undo/redo, whole-line copy and cut,
  extra clipboard keys, and File > Reopen as Windows-1252.
- **Results**: the cell menu's **Copy As** copies rows as `INSERT` statements
  or a Markdown table, or a column as an `IN (...)` list.
- **Activity Monitor**: `/` filters Sessions and Block, with `column:word`.
- **External Data Sources**: Details lists the files of a folder on the SQL
  Server host or in Azure Storage (Fabric Warehouse for storage), with a
  right-click OPENROWSET query.
- **Files**: the desktop's own open and save windows (the built-in dialog over
  SSH or by option), several files opened at once, a SQL script folder option,
  and a warning when a file changed on disk before Save.
- **Query header**: a database picker (`db ▾`) and query tab previews.
- **Connect**: **New** starts a `[NEW]` entry that **Profile...** names, and a
  theme selector.
- **Command line**: `job create`, `job set` and `job delete`.
- **Availability groups**: a configuration-only (witness) replica can be added,
  in New Availability Group and Add Replica, under cluster type `EXTERNAL`.

### Changed

- **Classic** is the default theme.
- New query tabs are named Q1, Q2, ... instead of Query 1, Query 2, ...
- In a database, Programmability now comes directly after Views.
- Delete confirmations default to **No**.
- The query header shortens long names and shows the authenticated login for
  Entra and Windows sign-ins.
- **Help > Check for Updates** shows the upgrade command for Homebrew and APT
  installs.
- Changing permissions on a whole object warns that column permissions are
  removed; on the command line it needs `--confirm`.
- Grid rows follow edits in the detail fields below them.
- Built on `gosmo` v0.7.2, `tuikit` v0.3.1 and `gokit` v0.0.4; Go
  dependencies are bumped.

### Fixed

- **Files and text**: tabs inside string literals and quoted names are no
  longer turned into spaces; files that are not UTF-8 are no longer damaged on
  save; a `.jsonl` import that is truncated or not UTF-8 is refused; a
  recovered query with a very long file name is saved; a pipe or device is
  refused instead of hanging the app; Windows sharing violations on read.
- **Editor**: Ctrl+Enter no longer takes a following `SET` or Service Broker
  statement; XML, JSON and text panels no longer edit as T-SQL; indentation
  after comments; message pane alignment with a lone carriage return.
- **IntelliSense**: CTEs in DML statements, a `WITH` that is not a CTE, names
  after a join's comma and control-of-flow expressions.
- **Availability groups**: deleting a stale entry on a removed replica no
  longer drops the live group; a distributed group no longer breaks group
  lists; dashboard scroll position is kept across refreshes.
- **Availability groups after failover and suspend**: through a listener, a
  write meant for the old instance no longer runs on the new primary; role
  labels and folders refresh; Suspend and Resume follow this instance's own
  copy and Resume names replicas still suspended; the dashboard's data loss and
  recovery time are corrected; IPv6 endpoint URLs are accepted.
- **Replication**: agent names, expired subscriptions, shared, anonymous and
  merge pull agents, article and join filters, synonym articles, and clearer
  permission messages.
- **Security**: role membership is locked where the server would refuse it, in
  New Login, New User, Login Properties and the role pages; index-owned
  statistics no longer offer Delete or Script; permission-gated menus refresh
  after Apply.
- **Query execution**: `DBCC CHECKDB` after result sets no longer hangs; lost
  connections and failed commits are reported; server warnings are shown;
  invalid sqlcmd scripts are refused.
- **Execution plans**: no false row misestimate under a merge join that stopped
  early; scroll, Find row and value column layout.
- **Object Explorer**: database snapshot details, shared user listing, F5 on
  Details, collation of AUTO_CLOSE databases, filters after detach, rename and
  drop, renumbered log archives, and deleting indexes that take others with
  them.
- **Connect**: small terminals, a hidden History list taking keys, and
  instance names in Recent Connections.
- **Other**: Database Properties script output, Extended Events values above
  2^53, Format Document on dotted names, Activity Monitor F5 and tooltips,
  Disk Usage readout in a narrow panel, picture Zoom, negative numbers as
  command-line values, and `agent guide` output for names with line breaks.

## [1.0.3] - 2026-12-22

Execution plans are rebuilt as **Plan**, **Tree**, **XML** and **Summary** views
with a shared Operator Properties pane and a toolbar. Table and Schema Details
move to folder tabs under their properties, the Databases folder and database
Details load faster, and most screen plumbing moved from goSSMS into tuikit.
Built on gosmo v0.6.2, tuikit v0.3.0 and gokit v0.0.3.

### Added

- **Plan Summary view**: the current statement's operators in a sortable grid;
  Enter shows the selected operator in Plan. In Live Query Statistics the rows
  are a snapshot, updated by Refresh.
- **Operator Properties** pane beside Plan and Tree, with value previews, copy
  and an **[x]** button to hide it.
- **Plan toolbar**: commands with a More overflow, statement arrows, operator
  Find with previous/next, and Next Warning. Right-click (Shift+F10) also
  copies the selected operator.
- **SQL editor**: triple-click, or a click on a line number, selects the
  statement as Ctrl+Enter does.
- **Activity Monitor**: Ctrl+C copies selected cells or viewer text on
  Sessions and Block.
- **Query Store**: a header names the current report.

### Changed

- **Plan keys**: the single-key shortcuts (`1`/`2`/`3`, `[`/`]`, `m`, `/`,
  `n`/`N`) are gone. Use the view strip and toolbar; F1 lists the keys.
- **Table and Schema Details**: full-width Properties above folder tabs
  (Ctrl+PgUp/PgDn switches), replacing the side selector and Alt+Up/Down.
- **Principal Details**: the General and Login Status tabs are property
  readouts instead of grids.
- **Databases folder**: tree and Details share one listing, sizes come from a
  single `sys.master_files` read, and the *Avail. Data/Log* columns are gone.
  Azure SQL Database, Fabric SQL Database and Synapse show `N/A` for sizes;
  Fabric Warehouse lists Name, Created, Collation and Compatibility.
- **Database Details** shows properties at once and fills the disk usage
  figures when they arrive.
- **Indexes** and **Keys** tabs load much faster on wide tables (510 indexes:
  about 500 ms to under 40 ms).
- **Activity Monitor**: the Instance tab is offered on Managed Instance only,
  not Azure SQL Database, where its source view does not exist.
- Dialogs, panels, menus, toolbars and dashboards are composed from tuikit
  components; focus, Tab order and popup handling are now consistent.
- Built on `gosmo` v0.6.2, `tuikit` v0.3.0 and `gokit` v0.0.3; Go
  dependencies are bumped.

### Fixed

- Database state stays in step between Object Explorer and Details, including
  Refresh, offline and recovering databases.
- A connection timeout no longer limits queries: it bounds login only.
- A query or read cancelled as it finished no longer returns a partial result
  as success.
- Slow column, table space and disk usage reads on large or wide databases.
- A held mouse button no longer acts on a popup, menu, panel or grid that
  replaced its target.
- Enabling or disabling a trigger checks that it is still on the selected
  table or view.
- A wrongly typed setting in `config.json` no longer discards the others.
- Command line: a three-part name's database is matched under the server
  collation; a `datetime`/`smalldatetime` `--param` with more than three
  fraction digits is refused before connecting.
- The EXECUTE script of a procedure with a `@return_value` parameter no longer
  declares the variable twice.
- Table health reads report cancellation.
- Shift+Tab, file dialog drive and rooted paths, and a combo click after a
  resize that could panic.
- Decoding of UTF-16LE and UTF-32LE text.

## [1.0.2] - 2026-12-15

Object Explorer Details gains read-only Login, Server Role, Database Role,
User and Schema details and a **Used by** dependency folder. A contextual
footer function-key bar, a vertical splitter with consistent panel frames and
Tools > Options tree styles reshape the interface. Fabric Data Warehouse gets
blocking monitoring, Query Insights browsing and improved reports. Built on
gosmo v0.6.1, tuikit v0.2.2 and gokit v0.0.2.

### Added

- **Principal Details**: read-only Login, Server Role, Database Role and User
  details built on shared principal tabs, with two-line summaries and schema
  permission tabs. Schema Details are expanded.
- **Used by**: tables, views, procedures and functions list the objects that
  reference them, with navigation to the referencing object. View, procedure
  and function Details show full-width SQL above **Columns**/**Parameters**
  and **Used by** tabs (Ctrl+PgUp/PgDn switches).
- **Footer status bar**: context-sensitive function-key actions (Alt+1..9,
  Alt+0) that follow the focused pane, with adaptive Details labels and a
  More overflow.
- **Fabric blocking monitor**: warehouse-scoped blocking snapshots and chains,
  compact native blocking rows, resource-aware wait explanations and bounded
  SQL previews. Session actions resolve from the marked row and recheck
  identity before Kill; Block can open a session's SQL text in an unconnected
  editor.
- **Fabric Query Insights**: browse its views from Object Explorer; improved
  Query Insights reports.
- **Vertical splitter** with consistent frames and separators around panels,
  grids and Details; theme grid edges apply to results and Details.
- **Options**: Tree style (boxes or lines, per theme), dropdowns, aligned
  decimal fields; the default button is OK.
- **Plan view**: operator details tooltip.
- IntelliSense: scalar-function fixes and `SUM` completion.
- New Object Explorer icons, an icon-generation script and a larger
  HealthClinic sample database.

### Fixed

- Object Explorer and Details: asynchronous refresh and action ownership, press
  identity, delayed previews cancelled when rows, overlays or connections
  change, Explorer focus kept during activation, pending navigation cancelled
  on collapse.
- Popup corruption, modal key leaks and hidden Details activation.
- Dashboards: focus stays on visible grids, chrome gestures stay out of
  grids, partial all-groups read failures are reported, AG refreshes wait for
  mouse gestures.
- Commits under `SET NOEXEC ON` and unknown transaction state after a failed
  state read are reported correctly.
- Statistics sampling reflects actual ratios; retryable database size
  failures are no longer cached; chart tooltips and size totals align.
- Plan view selection reveals collapsed ancestors.
- Undersized terminals give clear feedback; query focus and viewports survive
  relayout; MC Retro Details colors.
- Fabric pool activity keeps short-lived peaks; six-row activity charts use
  six Y-axis levels.

### Changed

- Built on `gosmo` v0.6.1, `tuikit` v0.2.2 and `gokit` v0.0.2; JSON, XML and
  text handling moved to `gokit`, and Go dependencies are bumped.
- Fabric DW queries refactored; execution-plan rendering handles partially
  visible tiles.
- Status menu and footer layout simplified.

## [1.0.1] - 2026-12-08

Object Explorer Details grows up: Tables and Views get composite panels,
procedures, functions and triggers show their SQL definition, and the Midnight
Commander look is reworked. Activity Monitor gains a Fabric Data Warehouse
dashboard and a shared header. The command line and write-safety checks get
another hardening pass, and `.sql` files open on startup. Built on gosmo
v0.6.0 and tuikit v0.2.1.

### Added

- **Fabric Data Warehouse Activity Monitor**: warehouse-scoped Query Insights
  with fixed history buckets, peak-preserving display, cancellable polling and
  source-aware details, kept apart from the native monitor code
  (`internal/fabricdw`, `internal/tui/fabricdw`).
- **Table and View Details**: composite panels with native or Fabric table
  metrics, or a wide read-only View definition, above embedded grids for
  columns, indexes, triggers and statistics. They reuse the folder loaders,
  sorting, navigation and cache; the parent row is hidden in embedded grids and
  a View's selector is hidden when only one folder is available.
- **Module definitions**: selecting a procedure, any function (including
  external ones) or a DML, database or server trigger shows its stored
  definition full-panel, read-only, with syntax highlighting. Errors and an
  unavailable definition appear as SQL comments. Rules, Defaults and Views are
  unchanged.
- **Open `.sql` files on startup**: `gossms script.sql`; on Linux the desktop
  launcher and `.sql` file association open files in goSSMS.
- **Statistics dialog**: `AUTO_DROP` and `PERSIST_SAMPLE_PERCENT`.
- **Microsoft Store**: submission workflow (`msstore.yml`, called by
  `release.yml`), store listing text and a privacy policy
  (`docs/privacy.md`).
- **Midnight Commander presentation** (MC and MC Retro): connected branches
  with three-column levels, icon-free `/ Profile (server)` roots, slash-prefixed
  fixed folders, parent `/..` row in Details, richer Databases listings,
  and a `(Stopped)` cue for event sessions.
- IntelliSense for Fabric Query Insights schema and views.

### Fixed

- Text matching ignores trailing spaces, consistent with the server.
- Case-sensitive servers: database names and aliases differing only in case
  are told apart by the write-safety checks; `strings.EqualFold` is banned
  for SQL names by a test.
- Write safety refuses when a foreign key references a table the login cannot
  see, and guards edge constraints and cascading actions.
- CLR user-defined type columns no longer panic and report a clear error.
- Statement classification names triggers and service master keys correctly.
- Azure SQL Database connection pools are handled per database.
- Details: Tab from the last Table/View control returns focus to Object
  Explorer; an unchanged F5 keeps a View definition's selection, caret and
  scroll.
- Activity Monitor: one connection identity (saved profile, short Azure or
  Fabric host, correct engine label) across native and Fabric monitors;
  Refresh is a single header button with the first successful timestamp and
  keeps paused history.
- Fabric pin time: callout and readout show the same bucket time.
- Replication Monitor and XEvent Profiler share the header and no longer
  advance the timestamp or restart reads after a disconnect or close.
- Plan tree uses the shared marker-free prefix rendering.

### Changed

- Built on `gosmo` v0.6.0 and `tuikit` v0.2.1.
- Activity Monitor and Details share panel-title captions, active/inactive
  styling and a compact Refresh button.
- Activity Monitor header and Sample layout are aligned across native and
  Fabric monitors.
- Many new regression tests for Details, Activity Monitor sources and the
  Fabric reader.

## [1.0.0] - 2026-12-01

The first stable release. Object Explorer learns which database a query tab
is using and can switch it, Details gains catalog-backed columns for most
folders, Azure SQL Database is recognised by engine edition, IntelliSense
completes security statements, and the command line checks parameter values
more strictly. Built on gosmo v0.5.0 and tuikit v0.2.0.

### Added

- **Active database in Object Explorer**: the current database of the active
  query tab is drawn in bold (bright yellow in the dark theme) in every icon
  style. **Use Database**, first in a database's right-click menu, changes
  that tab's session without editing its SQL or clearing results; it is
  disabled while busy, for another connection identity and where `USE` is not
  possible (Azure SQL Database, SQL database in Fabric, Synapse dedicated
  pools).
- **Object Explorer Details**: column names, types, nullability and collation;
  keys, constraints, indexes (key, included columns, filter), table and view
  triggers; statistics folders with row counts, sampling and last update
  (Fabric: creation flags, header on selection); security folders with owners,
  member counts, authentication and mapped logins. Unavailable metadata shows
  `N/A`.
- **Azure SQL Database** is identified by engine edition; Object Explorer, its
  menus and Details omit what the service lacks.
- **IntelliSense**: `GRANT`, `DENY` and `REVOKE` (permission lists, `ON
  <class>::` securables, columns, principals, options) with the permission
  vocabulary from `sys.fn_builtin_permissions`, loaded lazily and refreshed
  with Ctrl+R; `QUALIFY` ordering; `OVER` and required `ORDER BY` after window
  functions, including Fabric `ANY_VALUE(DISTINCT ...)`.
- **Microsoft Store**: MSIX packaging script, manifest and assets, with the
  publishing guide in `docs/release/windows_store.md`.
- **Activity Monitor article** with a load-generation script.
- Application Role has its own Object Explorer glyph.

### Fixed

- Name comparison follows the database collation across the command line, new
  object dialogs and write-target checks.
- Backup and snapshot names are made file-name safe.
- **Command line**: dates are ISO 8601 only; `time`, `bit`, `money`,
  `smallmoney` and `uniqueidentifier` values are validated before sending;
  `char`/`varchar` values are checked against the session collation's code
  page; `--timeout` range is enforced; `SET ANSI_DEFAULTS ON`, uncounted DDL
  and `ALTER TABLE` operations are guarded under `--max-rows-affected`.
- Unqualified object candidates insert schema-qualified names (#65).
- Plan tree: drag gestures no longer select by accident, and its scroll is
  clamped after a collapse. Scrollbar drags in Activity Monitor, the picture
  panel and plans are recognised correctly.
- Activity Monitor keeps dragged column widths across column changes.
- `datetime` and `smalldatetime` parsing follows server rounding rules.
- SQL input preserves line endings.
- Selected nodes are readable in every theme (white on blue; the current
  database yellow on blue); 17 text-default emoji icons render with emoji
  presentation.
- Offline and dimmed databases keep the right icon.

### Changed

- Built on `gosmo` v0.5.0 (`AcquireConn` returns a `PinnedConn`) and `tuikit`
  v0.2.0 (tree selection roles, column state follows header text).
- Query execution and database-context changes share one session launcher.
- Fabric Warehouse databases use the bank emoji; `master` keeps the ordinary
  database icon.
- Object Explorer platform support is centralised in one feature table.
- The Discord announcement lives in `docs/articles/discord.md`.

## [0.2.2] - 2026-11-24

A hardening and completion release: Object Explorer can be hidden and
restored, IntelliSense learns user-defined types, DDL positions and a much
larger set of built-ins, pictures gain brightness and contrast, and the
command line gets stricter safety checks and safer output. Built on gosmo
v0.4.0 and tuikit v0.1.0.

### Added

- **Hide and restore Object Explorer**: the `[x]` in its top-right corner
  hides it without disconnecting or clearing the tree; View > Object Explorer
  shows and focuses it again at its previous width.
- **IntelliSense**: data-type completion outside `CREATE TABLE` and routine
  headers, user-defined types (qualified, unqualified, bracketed), DDL and
  DML positions, platform-aware built-in functions (Fabric Warehouse AI
  functions apart from SQL Server embeddings and chunking) and `OPENROWSET(BULK)`
  options by engine and file format.
- **Picture viewer**: brightness and contrast adjustments; File > Open
  recognizes a picture file by its content, not its extension.
- **CSV/TSV formula neutralization**: a text cell starting with `=`, `+`, `-`
  or `@` gets a leading `'` so a spreadsheet does not run it. On by default in
  the GUI (Tools > Options), `--csv-neutralize-formulas` on the command line.
- **Activity Monitor**: procedure option switches on the toolbar.
- **Find and Replace**: rescope the search from the open dialog.
- **Numeric columns** are right-aligned in grids and dialogs.
- **Command line**: `--max-rows-affected` reads every write target for
  triggers and cascading foreign keys and refuses what it cannot count; bound
  parameter values that would change (truncated, rounded, blank) are refused
  before connecting; UTF-16 and UTF-32 response and script files.
- Plan and Tree views identify columnstore scans.
- Windows: native clipboard through the Win32 API.

### Fixed

- Object Explorer reveals on connect and its menu states follow its
  visibility.
- Plan cost badges are no longer mistaken for errors; badge logic and
  operator-name clipping corrected.
- Mouse press on a statement without a plan tree no longer panics.
- Server version gates go through one check, so features appear on the right
  engine versions.
- Name comparison on the command line follows the scope's collation
  (including Turkish case rules).
- `RECEIVE`, `WRITETEXT BULK` and `UPDATETEXT BULK` split and count correctly;
  statements that cannot run in a transaction are flagged.
- Safety classification of DDL and DML statements is stricter.
- Config file locking is safer when several instances wait.
- Windows: file handling, locking, path and fixture byte-exactness issues.
- Command-line output never lets control characters, DEL, C1 controls or bidi
  overrides reach a terminal; JSON keeps integers beyond 2^53 as strings;
  Markdown cells escape inline formatting and HTML; `--no-messages` is honoured
  by the stderr summary.
- Formatting can be cancelled.
- Enter at an alias position commits keywords (#57); locking and completion
  fixes (#56).

### Changed

- Built on `gosmo` v0.4.0 and `tuikit` v0.1.0 (lazy dialogs, shared
  clipboard and loop packages, `ListDialog` and `MessageDialog` throughout).
- Fabric Data Warehouse is detected from the engine edition, not the host name.
- Copyright is now "Radu Colceriu"; the README credits Fabric DW contributor
  Jovan Popovic.
- README advises Windows Terminal on Windows.

## [0.2.1] - 2026-11-17

A Fabric and polish release: Microsoft Fabric Data Warehouse connections get
their own Object Explorer, editor syntax and property pages, every text field
gains a right-click clipboard menu, and result grids can show pictures. Built
on gosmo v0.3.0 and tuikit v0.0.3.

### Added

- **Fabric Data Warehouse** (hostnames ending in
  `datawarehouse.fabric.microsoft.com`): a per-connection Object Explorer
  tree (Databases and Security only, External Data Sources and External
  Functions, no Constraints/Triggers/Indexes), context menus without the
  actions Fabric lacks (Back Up, Restore, Rename, Delete, Shrink, New User,
  Rebuild All Indexes), statistics read through `sys.stats` with
  `DBCC SHOW_STATISTICS` details, and database/table property pages that show
  `n/a` for metadata Fabric does not expose. Actual Execution Plan and Live
  Query Statistics are disabled there; Estimated Plan still works.
- **Fabric T-SQL in the editor**: `QUALIFY`, FROM-first queries, named
  `WINDOW` clauses, and highlighting for `MEDIAN`, `QUANTILE`,
  `APPROX_MEDIAN` and `APPROX_QUANTILE`.
- **Right-click clipboard menu** (Cut, Copy, Paste, Select All) on every text
  field in every dialog; read-only text views get Copy and Select All. The
  query Messages and Results-to-Text views, plan XML tabs and the Log Viewer
  filter box use it too.
- **Picture viewer**: Show Value on a binary result cell that holds a PNG,
  JPEG, GIF, BMP, TIFF or WebP image opens it with fit, zoom, pan and Save.
- **Result export** to CSV, tab-separated, JSON and XML files.
- **Saved profile name** on the Object Explorer root.
- **Database security** nodes (users, roles, schemas, keys, audit
  specifications) with create and manage menus, and role member add/remove.
- New database mirroring endpoint configuration and more Query Store reports.

### Fixed

- Service Broker `BEGIN DIALOG ... FROM SERVICE`, `RECEIVE ... FROM` and
  `GET CONVERSATION GROUP ... FROM` no longer split at `FROM`, so F5 runs the
  whole statement.
- Ctrl+C did nothing in the Plan, Live Plan, Plan Compare, Query Store and
  Replication Monitor panels; the Log Viewer filter box ignored Ctrl+C/X/V and
  terminal paste; Restore's File Locations folder fields had no clipboard.
- Application Roles are listed in permission matrices and principal lists.
- Query text keeps its file's line endings; lone CR counts as a line break
  when formatting, and the audit hash covers the original script.
- Text files are decoded and re-encoded by byte-order mark (UTF-8, UTF-8 BOM,
  UTF-16), and a lossy decode is refused on the command line.
- Update Statistics performs a full scan when required.
- Backup and restore planning refuses snapshots and log/differential backups
  without a prerequisite full backup, with clearer messages.
- Unknown connection encryption modes are refused instead of passed through.
- Stale config lock files are broken safely when several instances wait.
- Status messages no longer overlap, and overlays take mouse input correctly.
- Config tests no longer touch the real `config.json` on Windows and macOS (#23).

### Changed

- `gosmo` v0.3.0 and `tuikit` v0.0.3; the local `replace` directives are off.
- The **Reset** button in the connection dialog is now **New**.
- `xp_` read procedures are classified by an explicit list.
- `internal/textenc`, `internal/textutil` and a shared Log Viewer/XEvent
  viewer panel replace duplicated helpers.

### Contributors

- [Jovan Popovic](https://www.linkedin.com/in/jovan-popovic/): Fabric Data
  Warehouse support (#22, #30, #33, #34) and the saved profile name on the
  Object Explorer root (#26).

## [0.2.0] - 2026-11-10

The command-line release: `gossms <command>` runs goSSMS without its
interface, for scripts and AI agents, alongside new Generate Scripts and New
Server Role dialogs, a SQL format style option, themed colors and a permission
pass over SQL Agent. Built on gosmo v0.2.0.

### Added

- **Command line** (`gossms help`, `docs/cli.md`): profiles, safety-classified
  queries with an Allowed Operations ceiling, `--dry-run` on every writing
  command, an audit log, and the formats text, json, jsonl, csv, tsv and
  markdown. Command groups: `agent` (guide, schema, context), `profile`, `db`
  (list, info, files, space, log-usage, table-sizes, set, scoped-config),
  `server` (info, memory, volumes, log, config, traceflag), `object` (list,
  search, describe, definition, dependencies, indexes, stats), `query`
  (classify, run with `--param`, parse), `plan` (estimated, actual, cached),
  `script` (object, db), `data` (top, sample, count, profile, export, import),
  `monitor` (sessions, blocking, waits, top-queries, querystore, deadlocks,
  kill), `xevent`, `security`, `job` and `maint`.
- **Audit log**: every command that reads or changes a server, or is refused,
  appends one JSON line to `audit.jsonl` beside `config.json`. T-SQL is hashed
  and passwords never recorded; the file rotates by size without losing writes.
- **Generate Scripts...** on a database: every user object in dependency order,
  optionally with permissions, to a query window or a file; runs as a
  Background Task with progress and Cancel. `gossms script db --objects
  --include-permissions` does the same.
- **Script As without a screen**: the new `internal/scripting` package serves
  both Object Explorer and the command line.
- **New Server Role** dialog.
- **SQL format style** in Tools > Options picks the default style for
  Edit > Format Document.
- **Disabled objects dimmed** in the Object Explorer tree.
- **Group by Schema** covers more object families.
- Warnings for hidden index filters (no `VIEW DEFINITION`) and for
  `NEXT VALUE FOR` advancing a sequence inside a rolled-back transaction.

### Fixed

- SQL Agent alerts, operators and job notifications show only to logins that
  may read them; job history uses the right access path per role.
- Application Roles appear as valid principals (key owners, securables) and
  their visibility follows the caller's permissions.
- `--confirm` refusals are audited with their target.
- Sequence dialogs accept ranges beyond bigint for decimal sequences.
- Role properties reload after a rename.
- Object dependency and DROP script errors name the missing permission and
  schema-bound dependents.
- Text, menu, status and selection colors meet WCAG contrast in every theme.
- Object Explorer History rows clip server and database names correctly.

### Changed

- `gosmo` v0.2.0, `golang.org/x/term` v0.48.0 and the other `x/` modules
  bumped.
- Dialogs, scrollbars, grids and menus take their colors from the theme
  palette (new Dialog*, status-bar and menu-highlight entries).
- Test suite grown with gosmotest-backed fakes and fixtures for security,
  scripting, objects and the command line.

## [0.1.2] - 2026-11-03

A creation-dialog and navigation release: five new object dialogs, Group by
Schema in the Object Explorer, double-click navigation, and a Query Store
wait-category drill-down. Built on gosmo v0.1.2.

### Added

- **Group by Schema** (View menu, Alt+G, or the button at the right end of the
  Object Explorer title; a hover tooltip names it): Tables, Views, Synonyms,
  Stored Procedures and Functions sit under one node per schema, as in SSMS.
  It applies to every connected server, keeps expanded nodes open across
  toggles and refreshes, and is off at each start. The Details pane groups the
  same way.
- **New Schema**, **New Database Role**, **New Application Role**,
  **New Sequence** and **New Synonym** dialogs, each with General, Permissions
  and Extended Properties pages where the object supports them. They check the
  caller's permissions first (Application Roles gate on `ALTER ANY APPLICATION
  ROLE`), and validate names and passwords.
- **Application Role and Sequence properties**: alter an existing role or
  sequence (data type, increment, minimum and maximum, cache), gated the same
  way; Application Roles are listed beside Database Roles.
- **Double-click in Object Explorer Details** navigates the tree into that
  object, loading its folder first when needed; a row that stands for no child
  (a Property/Value record, a history line) shows its cell's value instead.
- **Double-click in the data grid**: `DataGrid.OnRowDoubleClick`; a result
  cell opens Show Value. A held press, a press on a different row or an
  editable grid is not a double-click. Clicking a row number selects the whole
  row, and dragging down the numbers selects several.
- **Query Store drill-down**: Enter or double-click on a Query Wait Statistics
  category lists its queries; an "All categories" row covers every category
  (only Avg and Total can rank it); Esc or Backspace goes back.
- **`ToolRow.Run`**: one place that runs a toolbar cell's action, refuses a
  disabled cell and reports why as "Label: reason".

### Fixed

- **Withheld toolbar actions** in Activity Monitor, Log Viewer, Extended Events
  viewer and Replication Monitor now say why instead of doing nothing.
- **Create-dialog page actions** (such as the Securables search) run once at a
  time, under a timeout, and a panic releases the latch; a result for a dialog
  since closed is dropped.

### Changed

- `gosmo` v0.1.2 (application roles, sequences, `CREATE ROLE`, audit
  specifications, `CREATE SYNONYM` capability), `azcore` v1.24.0.
- Comments across the codebase tightened; the help dialog lists the new keys
  and double-click behaviors.

## [0.1.1] - 2026-10-27

A feature and hardening release: Format Document, shrink and restore dialogs,
index and trigger maintenance, sorting, a light theme, and stricter connection
defaults. Built on gosmo v0.1.1.

### Added

- **Format Document** (Alt+Shift+F) for SQL, JSON and XML: the selection's
  lines or the whole text, in one undo step; a selection inside a string or
  comment is refused with a message.
- **Editor**: Execute at Cursor (Ctrl+Enter), Find and Replace, F3 / Shift+F3,
  comment toggle, duplicate/delete/move line, upper/lower case; the help
  dialog lists them.
- **Light color theme** (Tools > Options > Color Theme).
- **Shrink Database and Shrink Files dialogs**; a log file's minimum is shown
  as a lower bound.
- **Restore**: `WITH STANDBY` with its undo file, and point-in-time (stop at),
  validated, with a restore plan built from backup history.
- **DML triggers**: enable or disable from the Explorer, with confirmation and
  permission checks; the Explorer shows each trigger's state.
- **Index maintenance**: Rebuild, Reorganize and Disable on indexes, gated by
  the parent table's permissions; a disabled index offers Rebuild only.
- **Column sorting** in Object Explorer details and query results (header
  click, Ctrl+Space menu), with mixed-unit sizes and decimals ordered by value.
- **Max fetch rows** (Tools > Options): caps rows kept per result set;
  reaching it cancels the rest of the script and the status line says so.
- **Indexed views** in the index and statistics dialogs; **database security
  script** (roles, users, permissions).
- **Always On peer prompts**: actions needing a replica with no saved
  connection open a pre-filled Connect dialog.
- **Unsupported-version warning** when connecting to SQL Server older than 2016
  SP1.
- **Node-type table** (`tree_node_kinds.go`) gives each Explorer node its
  kind, display name and glyph, so the Details pane no longer says "Object".
- **`core.Gesture`**: one record of a mouse press's claim on a gesture, used by
  the Extended Events viewer and property sheets in place of drag zones.

### Fixed

- **Trust Server Certificate is off by default**: server certificates are
  validated; existing saved connections keep their setting, and a certificate
  error hints at the option.
- **Peer credentials** are pinned to the registered destination; a failed peer
  connection never retries with another server's credentials.
- **Grid scrolling** keeps the last column visible with the horizontal and
  vertical scrollbars.
- **Cancel** is gated during COMMIT; a panic clears the running state;
  Execute connections outside the login database are discarded.
- **Database-scoped reads and writes** keep the right database context on
  pooled connections.
- **Read-only properties** show long values whole.
- **Windows file names**: reserved device names and over-long names are made
  safe.
- **Clipboard** status messages match what the terminal supports.
- **Subscription matching** prefers an exact publication name over case
  variants; Send Test Mail handles no selected profile.
- **Extended Events filters** compare case-insensitively.

### Changed

- `gosmo` v0.1.1 (handle types for Query Store, Mail and Extended Events;
  one listing method per family; typed enums), `golang.org/x/net` v0.62.0.
- Faster drawing (`core.FillRect`), asynchronous config saves, DataGrid column
  and selection code split into their own files, new logo.
- Wiki split into 25 pages; the old single page and screenshots removed.

### Contributors

- [Jovan Popovic](https://www.linkedin.com/in/jovan-popovic/): peer
  credentials pinned to registered destinations (#6).

## [0.1.0] - 2026-10-20

The first minor release: a hardening pass over the whole tool. Backup and
restore check what they are about to do, files the tool writes are replaced
atomically, property sheets show what is configured against what is running,
and the permission and database-state rules follow SSMS more closely. Built on
gosmo v0.1.0.

### Added

- **Windows on ARM release binary.** `windows/arm64` is back among the release
  targets, with the same embedded icon and version info as the amd64 build
  (`go-winres` now generates a `.syso` for both architectures).
- **Backup dialog checks.** Each destination name is unique per second; an
  existing destination file asks before it is overwritten (skipped for URL
  targets); compression defaults to the server setting and is pinned off on
  Express and Web; backup types the database cannot take (log on SIMPLE or
  with no full backup, differential with no base) are greyed with the reason,
  and the choice follows the database. Databases backup refuses (snapshots,
  tempdb) are not listed.
- **Greyed options in radio boxes** (`widgets.RadioBox`): an unavailable
  choice is skipped by the keys and the mouse.
- **State toggle in the database menu** (Take Offline / Bring Online and
  Detach-style entries follow the current state); the menu of a distribution
  database matches SSMS, and it is listed under System Databases.
- **Database Files.** Lowering a size shrinks the file and says where a shrink
  stopped; raising it grows the file. Database snapshots show their size on
  disk.
- **Change Tracking columns** on databases and tables: turning on column
  tracking for a tracked table asks first; an untracked database starts from
  the server defaults.
- **Login policy and unlock** ride in the same statement as the password
  change, and policy combinations the server refuses are refused up front.
- **Server role ratings** cover every fixed role and rate user-defined roles
  from their grants (`role_descriptions.go`).
- **Securables** list and revoke grants on every securable class (procedures,
  types, certificates and the rest).
- **Server properties** show the configured and the running value of
  `sp_configure` options that differ, and write nothing untouched.
- **Messages pane** jumps to the error's line in the script on Enter or
  double-click; Script to Run starts on the selection's line.
- **Editor**: `GoToLine`, a double-click hook, and Up/Down in an empty context
  menu highlights the last or first item.
- **Activity Monitor** replaces an out-of-date helper procedure copy in
  `tempdb` and offers Update in `master` for a stale one; tempdb file bars mark
  the log file.

### Fixed

- **Results To File replaced the destination with partial output** when a run
  was stopped or failed; the file now stays as it was and the status says so.
- **CSV export of a one-column NULL** wrote a blank line that readers drop; it
  is written as `""`.
- **Copying from an empty results grid** crashed; a selection that outlives
  its rows, or ends at column 0, no longer copies or edits the wrong lines.
- **Ctrl+click inside a Shift-selected run** did not toggle the row; selection
  is now a range plus toggles, fast on very large results.
- **Config files** are replaced atomically; a corrupt file is kept as a copy
  before being overwritten (and not overwritten when it cannot be kept); stale
  temp files are swept; a read-only file is refused; the log file is narrowed
  from world-readable.
- **An unknown authentication method** and a closed parent connection are
  refused with a message instead of connecting differently; a bad port suffix
  keeps its own instance key.
- **Money values** keep their precision in the grid and export.
- **Restore** verifies it is restoring the set chosen (and its checksum when
  present); a filegroup without a first file cannot be Read-only or Default.
- **Drop and offline drop** say which files an offline drop leaves; a forced
  drop restores the database's access mode.
- **Containment change** asks before it kills sessions; Query Store offers
  only the intervals and modes the server accepts.
- **Availability groups**: databases the join would refuse are not offered, and
  case-different database names stay distinct; New AG offers only what the
  version can create.
- **Blocking and memory views**: parallel blockers show, every memory clerk
  group is known, and the Agent job history breaks ties by instance.
- **Properties dialogs** fit the longest value whole; long drop-down values end
  in an ellipsis clear of the arrow; role pages count every securable class.
- **Index options** write `PAD_INDEX` only when edited and offer nothing for
  columnstore and memory-optimized indexes; table owner text marks an
  inherited owner; dependency labels mark caller-dependent edges.
- **Processor affinity** at CPU 31 stayed in range of `sp_configure`.
- **Security Policies** in the Explorer label the disabled ones.
- **Extended Events export** quotes names and literals through gosmo.
- **Full-text population** retries a read chosen as a deadlock victim.

### Changed

- `gosmo` v0.1.0 (first minor release; boolean mode parameters are named
  types), `shopspring/decimal` v1.6.0.
- Code comments across `tuikit`, `activity`, `sqlparse`, `showplan` and the
  dialogs were compacted and made consistent; no behavior change.

## [0.0.15] - 2026-10-13

### Added

- **Live Query Statistics** in the query toolbar: a running statement shows
  its plan live, with per-operator row counts, elapsed time and progress,
  filled in from the query-profile DMVs and switching to the actual plan when
  the statement ends (`query_panel_live.go`). Operators without an estimate get
  one filled in by `internal/showplan`.
- **Show Live Execution Plan** in Activity Monitor: another session's
  in-flight plan in a read-only panel (`live_plan_panel.go`), with an idle
  note when the session is not running a statement.
- **Replication** under the server: Local Publications and Local
  Subscriptions with read-only Properties (general, articles, filter rows,
  snapshot, subscription options; `replication_props.go`), and **Launch
  Replication Monitor** (`replication_monitor_panel.go`) listing publications,
  subscriptions and agents with their error detail, keeping the selection
  across refreshes.
- **Full-text dialogs.** New Full-Text Catalog, New Full-Text Index, New
  Search Property List and New Full-Text Stoplist.
- **Blocked-run label.** A property-sheet Apply that waits on another
  session names the blocker beside the spinner ("Blocked 12s by session 57
  (login@host, program)") instead of spinning silently
  (`watchBlocking`, `PropertySheet.SetApplyingLabel`).
- **Restore sequence hint.** Choosing a log or differential set says the
  target must be RESTORING from an earlier `NORECOVERY` restore, instead of the
  server's message about files not ready to roll forward.

### Fixed

- **A failed or cancelled connect in a query window** paired the old
  connection with the attempted database, so Reconnect and IntelliSense could
  target the wrong server; the previous connection is kept intact.
- **A commit that lost its session** now says the server rolled the work back
  and leaves the window disconnected, instead of offering a retry.
- **Whole-word search** missed T-SQL variables and temp tables (`@id`,
  `#tmp`) and non-ASCII words (`café`); regex replace now uses line context.
- **Extended Events filters** mishandled negated conditions, and grouping did
  not follow the filter's equality (case-insensitive text, numbers).
- **Disabling Change Tracking** on a database with tracked tables now says
  why it cannot, and the enable/disable order is correct.
- **Database Files** showed non-whole MB sizes rounded; KB and MB are told
  apart.
- **A lone `!` in a filter** hung the UI.
- **Backup set types** other than full were offered for restore as full;
  they now carry their own names (Transaction Log, Differential, Files,
  Partial) and unknown types say Unknown.
- **Login CONNECT SQL** applied over a `GRANT WITH GRANT OPTION` revoked the
  grant option, and a DENY/REVOKE away from one failed (Msg 4611); it now goes
  through the shared permission-change path with `CASCADE`.
- **Parallel plan CPU time** took the largest thread instead of the sum.
- **Menu bar and toolbar hover** lit up behind an open dialog or context
  menu, and a menu label stayed lit after the pointer left it downwards.

### Changed

- `gosmo` v0.0.16 → v0.0.17. The `replace` directive is commented out for
  the release.
- Source comments compacted; loops moved to `range` syntax; tests added for
  the SQL parser, terminal controls, grapheme clusters, the new `ToolRow`
  control and a filter-parsing fuzz target.

## [0.0.14] - 2026-10-06

### Added

- **Resource Governor** under Management: Resource Pools with their Workload
  Groups nested beneath, and External Resource Pools, with live DMV counters
  (blank without `VIEW SERVER STATE`), an unsupported-edition row and a
  not-visible row (`explorer_resource_governor.go`). **Resource Governor
  Properties** (`resource_governor_props.go`) has General, Resource Pools,
  External Resource Pools and Workload Groups pages and applies in dependency
  order followed by one `RECONFIGURE` (or `DISABLE`); pool pages edit CPU and
  NUMA scheduler affinity, Automatic or per scheduler (processor group 0
  only).
- **Database Mail > Send Test E-Mail** (`send_test_mail_dialog.go`) calls
  `sp_send_dbmail`, then follows the item and its error rows, so a failure
  shows the SMTP error instead of a silent success.
- **Cross-database IntelliSense.** `db.schema.` chains complete tables and
  columns from another database, loaded on demand and only for databases the
  login can access (`HAS_DBACCESS`); a per-server database directory feeds the
  list (`completion_crossdb.go`). **Linked servers** complete the same way,
  four-part names included.
- **Extended Events grouping and aggregation.** Events group by one or more
  columns into collapsible groups with COUNT, SUM, AVG, MIN and MAX; the
  display is saved by name under the viewer's Settings menu
  (`xevent_viewer_group.go`, `internal/xevent`).
- **PIVOT and rowset functions** in the SQL parser: qualified aggregate
  calls in `PIVOT`, and `OPENJSON`, `OPENROWSET` and `OPENXML` column
  definitions, so their columns complete.
- **Lexer batch cache.** Tokens and batch marks are cached between
  keystrokes (`BatchCache`), so typing in a large script no longer re-lexes it.

### Fixed

- **Agent schedules sharing a name** opened, edited or deleted the wrong one;
  every schedule path now uses the schedule ID. Duplicate schedule and job
  step names are refused across pending edits.
- **Name uniqueness ignored the database collation** in extended
  properties, column encryption keys and other pending-edit pages; checks now
  follow the collation.
- **Database Mail Apply** left `Database Mail XPs` changed after a failed
  plan; the option is now set outside the transaction and rolled back.
- **New Job** defaulted to no owner; it now defaults to the connected login.
- **Server addresses with a port** (`host`, `host\instance`, `host,port`)
  resolve consistently, and instances are keyed distinctly so two instances
  on one host no longer share saved credentials or peers
  (`ResolveServer`, `InstanceKey`).
- **Identifiers containing `$`, `#` or `@`** were split mid-word by
  IntelliSense and word-boundary movement.
- **Text rendering.** Combining marks drew in the wrong cell in the editor;
  data grid cells with line breaks or tabs were mis-measured; the scrollbar
  thumb was mis-sized and mis-positioned; pasting text with line breaks into
  single-line fields and composed keys (AltGr, dead keys) were mishandled;
  Backspace could split a grapheme cluster.
- **A cancelled task** was reported as an error; the status bar now says
  Cancelled.
- **Rule and Default properties** showed the wrong definition; **symmetric
  key** encryption changes no longer script an unneeded password.
- **Linked-server and completion-directory failures** were silent; they now
  say the list is unavailable, and partial results survive a scan error.
- **Restore relocation** edge cases around file lists now follow gosmo's
  relocation modes.
- Dragging in Object Explorer and word-wrap caret and scrollbar width
  corrected; property-sheet controls no longer overflow their row.

### Changed

- `gosmo` v0.0.15 → v0.0.16; `shopspring/decimal` v1.5.0. The `replace`
  directive is commented out for the release.
- Restore relocation, user and role membership, and context handling use
  gosmo's own types and methods (`gosmo.RestoreRelocation`, `Server.Context()`)
  instead of local copies.
- Pending-edit lists share one `pendingState` model (resource governor,
  symmetric keys, agent pages).
- Source comments across `internal/` condensed; SQL lexer and parser fuzz
  coverage extended.

## [0.0.13] - 2026-09-29

### Added

- **Certificates, asymmetric keys and symmetric keys** under each database's
  Security folder, `master` included: listing, Object Explorer Details,
  Script as CREATE/DROP, Delete, Properties and a **New** dialog for each.
  New Certificate and New Asymmetric Key generate the key (RSA 2048/3072/4096
  for the latter) with the private key under the master key or a password;
  New Symmetric Key takes AES 128/192/256, encrypted by a certificate, an
  asymmetric key and/or a password, with optional `KEY_SOURCE` /
  `IDENTITY_VALUE`. Each creates the database master key first when one is
  needed (`master_key.go`). An expired certificate is labelled `(Expired)`.
  Keys are generated, never imported — importing reads files on the server's
  host and is left to a query window.
  - **Symmetric Key Properties** adds and removes the key's encryptions, each
    opening the key in the same batch (`symmetric_key_props.go`).
  - **Certificate backup** (`certificate_backup_dialog.go`) writes `BACKUP
    CERTIFICATE` to files on the server's host, the private key optionally
    with it. **Remove Private Key** on a certificate or asymmetric key asks
    first — the one irreversible step here.
  - **Module signatures.** Certificate and Asymmetric Key Properties gain a
    Signatures page listing the modules the key signs, with `ADD` / `DROP
    SIGNATURE`; a procedure's, function's or trigger's Details show who
    signed it (`key_signatures_page.go`).
  - **Database Master Key** node: Properties (General, and Encryption — the
    service master key's and password encryptions), **Back Up** and
    **Regenerate** (`master_key_props.go`, `master_key_dialogs.go`).
  - Owner changes on all three go through `ALTER AUTHORIZATION`
    (`key_actions.go`).
- **New User dialog** (`new_user_dialog.go`) covering every `CREATE USER`
  form — for a login, with a password (contained database), without login,
  Windows, mapped to a certificate or asymmetric key, and Microsoft Entra on
  Azure and SQL Server 2022+ — plus Owned Schemas and Membership pages.
- **Word wrap in the query editor.** Edit > Word Wrap (Alt+Z) soft-wraps long
  lines in every query tab. Display only: the text is unchanged, and line
  numbers stay on each logical line.
- **IntelliSense matches anywhere in a name** — `ord` finds `CustomerOrders`.
  Names that start with the typed text are listed first; a list of only
  mid-name matches opens with nothing selected (Down picks). Ctrl+Space with
  nothing typed always shows the list.
- **Results to Text column width** in Tools > Options (`Max characters per
  column`, default 256 as in SSMS).
- **Unsaved queries survive a crash or a closed terminal.** A panic on the UI
  goroutine, `SIGHUP` (terminal closed, ssh dropped) or `SIGTERM` writes every
  unsaved query tab to `<config dir>/recovered/` before exiting
  (`emergency_save.go`); nothing is overwritten, and every path is logged.
- **`GO n` repeats a batch**, as in SSMS, adding `Batch execution completed n
  times.` to Messages. `GO 0` runs the batch no times.
- **Read Committed Snapshot asks how to get exclusive access.** Database
  Properties > Options confirms before applying it with `ROLLBACK IMMEDIATE`,
  which rolls back other sessions' open transactions.
- Server addresses in the Azure Portal's `tcp:host,port` form are accepted;
  `np:`, `lpc:` and `admin:` are refused by name.

### Changed

- `gosmo` v0.0.14 → v0.0.15 — the key, signature and master-key families,
  table scripting fidelity, `ApplyConfiguration`, `ReleaseIdleConnections`,
  `WithStatementObserver`, and a breaking API pass (one context-taking form
  per method, `Create*Request` types, writes as methods on `Ref` handles,
  typed mode constants). `go-mssqldb` v1.11.2, `azcore` v1.23.2, MSAL for Go
  v1.10.1.
- **Large Results to Text sets format off the UI goroutine.** Above a size
  threshold the text is built in the background behind a `Formatting...`
  status and installed when it lands (a million rows of eight columns froze
  input for ~3.5 s before); `controls.LineBuffer` avoids building one huge
  string. Switching tabs mid-format keeps the work.
- **Server Properties sends one batch per page.** The six `sp_configure`
  pages (Memory, Processors, Security, Connections, Database Settings,
  Advanced) apply every change in one statement batch.
- **A failed Apply keeps what did not reach the server.** Pages whose
  statements executed reload; the others keep their edits, and a New-object
  dialog whose first page ran counts as created.
- **Backup and Restore re-read the server's default directories** when the
  dialog opens, instead of using the value read at connect. The progress view
  gives a failure's full SQL Server message every row left.
- **Two gossms instances no longer overwrite each other's saved connections.**
  `config.json` and `tracked_queries.json` are re-read and merged on save,
  under a lock file (`fileutil.WithLock`).
- New-object dialogs' "already exists" check follows the scope's collation
  (`name_set.go`): case-insensitive only where the server, database or `msdb`
  is.
- New Login offers Microsoft Entra only where the server accepts it (Azure,
  or SQL Server 2022+), as New User does.
- Nested block comments (`/* /* */ GO */`) are handled alike by the batch
  splitter, Ctrl+Enter, IntelliSense and the syntax highlighter.
- IntelliSense filtering no longer allocates per catalog name — 15 ms and
  50,000 allocations per keystroke against a 50k-object catalog before.
- Results cells of integer type format ~4x faster.

### Fixed

- **`GO -- step 2` ran the batch twice.** The executor used go-mssqldb's
  `batch.Split`, which read a digit in a trailing comment as a repeat count,
  and ran `GO 5` at the end of a script once. Scripts now split by the
  editor's own rule (`internal/tuikit/sqltext`); `GO;` and `GO/*x*/` are not
  separators.
- **Script Table as CREATE silently changed the table**: `datetime2(0)`,
  `time(0)`, `datetimeoffset(0)` lost their scale, CHECK constraints,
  `PERSISTED`, `ROWGUIDCOL` and an alias type's schema were dropped, index
  `STATISTICS_NORECOMPUTE` / `OPTIMIZE_FOR_SEQUENTIAL_KEY` were missing, and a
  nonclustered columnstore index scripted with no columns (gosmo).
- A scripted `CREATE SCHEMA` or `CREATE PROCEDURE` failed with Msg 111; module
  scripts dropped `SET ANSI_NULLS` / `SET QUOTED_IDENTIFIER`.
- Statistics Properties' Script as CREATE lost the filter and options.
- **Changing a database's containment** was a syntax error (`SET CONTAINMENT
  = …`).
- **Server Properties could not set an advanced option** on a server with
  `show advanced options` off (Msg 15123).
- **Index Properties > Included Columns** rebuilt the index with different
  options and filegroup; the page now keeps every option and applies only to
  a rowstore nonclustered index. Index Properties > Storage counted rows ×3 on
  tables with LOB columns.
- **Delete Table with "Also drop the foreign keys"** could drop the keys and
  keep the table; both now go in one atomic batch.
- **Detach, rename, forced drop and Restore's "Close existing connections"**
  raced for the single-user slot, could be blocked by gossms's own idle
  pooled sessions, and could leave a database single-user after a failure.
  Restore's variant also failed on Managed Instance (Msg 5008).
- **Non-ASCII file paths and names** were mangled — literals are now `N'…'`.
- **Renaming an enabled server audit** could leave auditing off; Audit
  Properties now reports it when the re-enable is refused.
- Restore and the Availability Group views compared database names without
  regard to the server's collation; they now match under it.
- AG Listener Properties: after Script Changes the grid still listed "To be
  added" addresses on a page no longer dirty, and the next Apply sent nothing.
- Queue Properties with no activation showed an empty procedure schema that
  gosmo refused; it offers `dbo`.
- Activity Monitor averages whose base counter keeps the `(ms)` suffix read 0.
- A superseded Always On peer connect waited out up to two 30 s timeouts, and
  one expansion could dial the same primary several times.
- Backup History listed a striped backup once per stripe; Restore's Analyze
  Backup reads every stripe.

## [0.0.12] - 2026-09-22

### Added

- **Service Broker in Object Explorer.** Every database gains a **Service
  Broker** folder with the seven SSMS families: Message Types, Contracts,
  Queues, Services, Routes, Remote Service Bindings and Broker Priorities
  (`internal/tui/explorer_service_broker.go`). Each has a listing, an Object
  Explorer Details view (`detail_browser_service_broker.go`), a Properties
  dialog, Script as CREATE/DROP and Delete. The folder is listed whether or
  not the broker is enabled on the database, as SSMS does — the objects exist
  either way.
  - **Queue and Route Properties are editable** (`queue_props.go`,
    `route_props.go`) and send only the settings that changed, as one
    `ALTER QUEUE` / `ALTER ROUTE`. They are the two whose settings change
    while an application runs — status, retention, activation, poison-message
    handling; address, lifetime, mirror address. The Queues listing and a
    queue's details view show its message count.
  - **The other five are read-only.** What a message type, contract, service,
    remote service binding or broker priority defines is part of the
    application's schema and belongs in the script that ships it.
  - **Permission-gated per family**, including Move to Schema on a queue,
    which reads the class-1 object map like any other `sys.objects` family.
  - **Azure SQL Managed Instance:** a remote service binding cannot be created
    there, so the script action is withheld. A route with a `TRANSPORT`
    address or any mirror address is refused by the server (Msg 41943); Route
    Properties accepts both and reports the refusal rather than disabling the
    fields. README's Known issues says so.
- **A redesigned Connect dialog.** A **History** pane on the left lists saved
  connections most recent first — select one to fill the form, Enter or a
  second click to connect; it is hidden on a terminal narrower than ~96
  columns, where nothing it fills in becomes unreachable. The form is split
  into **Connection Properties** and **Connection String** tabs
  (Ctrl+PgUp/PgDn), with **Custom Properties** visible under both. **Reset**
  empties the form without touching saved connections; **Delete** removes the
  highlighted saved connection, and its saved password, after asking, and
  sits alone at the left of the button row, away from Connect. F1 cycles the
  buttons.
- **Remember Password.** A new checkbox decides whether the password is
  written to `config.json` at all. Off for a new connection; connecting with
  it unticked also removes a password stored earlier. A saved connection that
  has one opens with it ticked, so existing entries keep working. Greyed, with
  the other unused fields, for a method that sends no password.
- **Configurable indent size and smart indentation in the query editor.**
  Tools > Options gains an indent size (spaces per level, default 4). Tab,
  Shift+Tab and the indent/dedent commands shift by it; Enter keeps the
  current line's indentation and adds one level after a line ending in `(` or
  in `SELECT`/`FROM`/`WHERE`. Pasted text keeps the indentation it came with.
  Changing the setting applies to every open query window and to the SQL
  editors inside open property sheets.
- **IntelliSense resolves query structure, not only the flat FROM list.**
  `sqlparse.ScopeAt` builds a query tree, so columns complete from CTEs,
  derived tables, sub-SELECTs, `UNION`/`EXCEPT`/`INTERSECT` chains and
  `PIVOT`/`UNPIVOT` output, including a `SELECT *` over one
  (`completion_relations.go`). `sqlparse.ScanBindings` reads the batch's
  `CREATE TABLE #t` and `DECLARE @t TABLE` declarations, so temp tables and
  table variables complete with their columns, and typing `#` or `@` now
  opens the suggestion list. Shapes it does not model — table-valued function
  results, `OPENJSON`/`OPENROWSET ... WITH`, cross-database chains — answer
  with nothing rather than a wrong list; `docs/open-threads.md` N1.
- **Linux desktop launcher and icons.** `packaging/linux/gossms.desktop`
  (`Terminal=true`) and the hicolor icon set from `docs/ico/linux` ship in the
  Linux release archives, and both the Homebrew formula (on Linux) and the
  `.deb` install them, so goSSMS appears in the desktop's application menu.

### Changed

- `gosmo` v0.0.13 → v0.0.14 — the Service Broker families, `AcquireConn`,
  batched Agent writes, and the `Ref`-suffixed lookup-free handles
  (`DatabaseRef`, `TableRef`, …), which every call site now uses by name.
- **SQL Server Agent Properties apply in one statement.** Job, Alert,
  Operator and Schedule pages send one `sp_update_*` call with every changed
  field, rename included, instead of one round trip per field.
- **Connect dialog labels match SSMS**: `Client ID`, `Tenant ID`, `Host Name
  In Certificate`, `Custom Properties` (was `ClientID`, `TenantID`,
  `CertHost`, `Extra Properties`). **Server Name** carries the port as SSMS
  spells it — `host,1500`, `host:1500`, `host\instance,1500`.
- **The completion prefix scan is incremental** (`sqlparse.PrefixCache`): a
  keystroke re-lexes from the last statement boundary above the edit rather
  than from the top of the script, so IntelliSense stays responsive in a
  long script. The scan below the cursor is still linear;
  `docs/open-threads.md` N3.
- Properties dialogs own a per-page cancel: refreshing a page, or re-applying,
  cancels the load it replaces and releases its connection immediately rather
  than at the 30-second fetch timeout.
- Query and Query Store panels share one latest-only read helper
  (`internal/tui/latest.go`); report and plan reads superseded by a newer one
  are cancelled, not just ignored.

### Fixed

- **Move to Schema was gated on the wrong right** for tables, views,
  procedures, functions and the other `sys.objects` families. It was offered
  on the Rename/Delete set — to a principal holding only `ALTER`, or
  `db_ddladmin`, which the server refuses with Msg 15151 — and withheld from
  one holding `CONTROL` with `ALTER` denied, which the server allows. It now
  asks for `CONTROL` on the object, the right `ALTER SCHEMA ... TRANSFER`
  actually checks, verified live against six grant shapes.
- **Deleting a database-scoped credential or a database audit specification**
  looked the database up first, costing a `sys.databases` round trip and
  failing with "database not found" where every other family emits the
  `DROP`.
- **Pressing F5 on a Properties page still loading** started a second load
  without stopping the first; four presses held four pooled connections for up
  to 30 seconds.
- A Properties dialog reused for another object could show the previous
  object's dependency list when its fetch finished late; the fetch is now
  cancelled when the dialog is repurposed.
- **A scripted sequence over a user-defined alias type** lost the type's
  schema, so the script resolved a different type — or none — when run by a
  principal with another default schema (gosmo v0.0.14).
- The query editor's wrap-mode switch left the previous mode's block
  selection and scroll position behind.
- The Connect dialog's encryption fallback recursed through a mode it assumed
  was always present; dropping that mode would have been a stack overflow.

## [0.0.11] - 2026-09-15

### Added

- **Microsoft Entra ID sign-in, seven methods, verified against a live
  tenant.** MFA, Device Code, Password, Service Principal, Managed Identity,
  Default and Azure CLI. `internal/db/entra.go` holds the pieces gossms adds
  on top of gosmo's authentication: a process-wide `gosmo.EntraCache`, the
  device-code prompt hook, and a sign-in phase that runs before the dial.
  - **The cache is shared by every connection, not one per pool.** Object
    Explorer, each query window, Activity Monitor and each Always On peer
    open their own `ConnectContext`; a cache per pool would open an MFA
    browser window per pool. It is keyed by identity, so one sign-in covers
    every server in the same tenant, and every reconnect. Sign-ins are held
    in memory only — restarting gossms signs in again — and **File > Clear
    Microsoft Entra Sign-ins** forgets them sooner, which is how you switch
    accounts.
  - **MFA and Device Code sign in as a step of their own**, before the
    connection is dialled, with up to five minutes to finish and the status
    bar saying where to go. `DeviceCodeDialog`
    (`internal/tui/device_code_dialog.go`) shows the code, copies it with
    **Copy Code** or Ctrl+C, and cancels the attempt on Escape. It exists
    because `azidentity` otherwise prints the code to standard output — the
    terminal tcell is drawing on — where the next redraw erases it.
  - **TenantID is optional for every method that has one.** Left blank, MFA,
    Device Code, Password and Service Principal sign in to the tenant the
    server itself belongs to, as SSMS does, which is what lets a personal
    Microsoft account added to that tenant sign in at all. Learning that
    tenant costs one login the client starts and abandons per server per
    session; Azure SQL records it as Error 33155 and README's Known issues
    says so.
  - **The dialog greys the fields the chosen method does not read**, from a
    single `config.FieldsFor` table, and sends only those on the attempt —
    a leftover password from a previous SQL Authentication entry is not
    dialled with an Entra method.
- **A query window now runs on a session it holds, not on a pooled
  connection.** `internal/query/session.go` is one SQL Server session kept
  for as long as its owner wants it: temp tables, `SET` options, `USE` and
  open transactions survive between runs, which is what an SSMS query window
  has always done and what package-level `Execute` could not do.
  `database/sql` marks a returned connection for reset and go-mssqldb sets
  the TDS reset-connection bit on its next use — `SET` options back to login
  defaults, `#temp` dropped, an open transaction rolled back — and if the
  next run landed on a different pooled connection, the first sat idle
  holding that transaction's locks.
  - **The connection bar names the session and its open transactions**:
    `server | user (spid) | database`, with `| 2 open transactions`
    appended when there are any. An open transaction holds locks and closing
    the window ends it, so the panel says so rather than leaving it to
    `@@TRANCOUNT`.
  - **Closing, reconnecting or quitting with `@@TRANCOUNT > 0` asks to commit
    first** (`confirmOpenTransactions`), instead of dropping the session and
    letting the server roll the transaction back whenever it notices.
  - A lost session is reported as lost — `Query > Reconnect` redials, and is
    disabled while a connect is in flight rather than opening a second one.
- **A progress dialog for long writes.** `dialogs.ProgressDialog` and
  `internal/tui/progress_job.go`: from the moment a confirmation is answered
  until the server comes back, a Delete, Rename, Take Offline, failover,
  Agent Start/Stop/Enable/Disable and the rest run behind a dialog with a
  spinner, elapsed time and a working Cancel that cancels the statement.
  - **It holds back before drawing** (`progressRevealDelay`), so a `DROP`
    the server answers at once never flashes a box, while a slow one appears
    before the user wonders whether the Yes registered.
  - **Cancel is greyed, with a reason, on the jobs that cannot be safely
    interrupted** — a failover and a revert to a snapshot.
  - The dialog stays up after Cancel until the server confirms the statement
    stopped: the write is not over because the client asked it to be.
  - The property sheet has the same applying state — OK/Apply/Script Changes
    show a spinner and disable, and Escape or Cancel stops the run rather
    than closing over it.
- **Object Explorer: the remaining SSMS database families.** Each new leaf
  has Properties, Script and Delete where the object supports them.
  - **Database Snapshots**, with **New Snapshot...** on the folder and on a
    database (`CREATE DATABASE … AS SNAPSHOT OF`), **Revert to Snapshot**,
    and read-only Properties. The file grid is derived from the source's
    ROWS files and re-derived whenever the source or the name changes, so
    the paths always match the snapshot actually being created; a log file
    or a FILESTREAM container is never listed, which is the usual way a
    hand-written snapshot statement fails.
  - **Tables now has System, FileTables, External and Graph sub-folders**,
    as SSMS does.
  - **Programmability > Types**, with its five SSMS sub-folders — System
    Data Types, User-Defined Data Types, User-Defined Table Types,
    User-Defined Types (CLR) — plus **XML Schema Collections**,
    **Assemblies**, **Rules**, **Defaults** and **Plan Guides**.
  - **External Resources** — External Data Sources, External File Formats
    and External Libraries, a sibling of Views rather than anything under
    Programmability, matching SSMS. External Libraries is omitted outright
    on SQL Server 2016, which has no `sys.external_libraries`: a folder
    whose only possible answer is an error is worse than no folder.
  - **Plan Guide Properties can enable and disable the guide**
    (`sp_control_plan_guide`), the one writable page among the new families.
    A disabled guide shapes no plan and is otherwise invisible in the tree
    but for its label suffix, so this is a real write, gated on
    `ALTER DATABASE` — which is what the procedure actually checks; there is
    no "ALTER ANY PLAN GUIDE" for it to take.
  - The rest are **read-only by the objects' shape, not by omission**:
    `CREATE TYPE`, `CREATE RULE`, `CREATE DEFAULT`, `CREATE EXTERNAL DATA
    SOURCE` and `CREATE EXTERNAL FILE FORMAT` have no `ALTER` at all, and
    the two that do — `ALTER ASSEMBLY`, `ALTER EXTERNAL LIBRARY` — replace
    a compiled binary a form cannot supply. Every such page is named in
    `prop_page_requires_test.go`'s `pagesThatOnlyRead`.
  - **Move to another schema** (`ALTER SCHEMA … TRANSFER`) for the new type
    families that permit it, gated on `CONTROL` on the securable itself.
- **Permission gating now understands per-securable rights.** An assembly, a
  user-defined type and an XML schema collection are securable classes of
  their own (5, 6 and 10), so `CONTROL` on one is not `CONTROL` on the
  database. `requiredRight` carries a `gosmo.DatabaseSecurableKind`, the
  gate asks `PermitsOnSecurable` rather than a database-wide question, and
  a withheld item's note names the right at its real scope ("CONTROL on the
  assembly", not "CONTROL"). `gateOnAll` ANDs several right groups while
  keeping one note, which two nested `gateOn`s could not do.
- **Resource Governance, a database Properties page on Azure editions.** The
  percentages an Azure database reports are percentages *of something*, and
  that something is invisible everywhere else: "CPU 0.6%" against an unnamed
  limit says nothing, "0.6% of 4 vCores" does.
  `sys.dm_db_resource_stats` supplies the reading and
  `sys.dm_user_db_resource_governance` the scale, and the page pairs them.
  Read-only throughout — every value on it changes by resizing the instance
  or the database, a control-plane operation no statement from a dialog
  could make.
- **Disk-usage charts in Object Explorer Details.** A stacked composition
  strip under the detail grid for a database, with a pinned readout that a
  click opens naming what each colour under the pointer is worth. The
  readout box is shared with Activity Monitor's (`chart_tooltip.go`), so the
  two read as the same thing.
- **Live row counter while a query runs.** The results status line reads
  `00:00:07 | Executing... | 128413 rows` — the count ticks with the elapsed
  timer that was already there, so a long-running script shows how much has
  loaded rather than only how long it has taken. The executor bumps a
  `query.Progress` (an atomic, since the count is read on the UI goroutine
  while the run scans on another) as each row is scanned, on the retaining
  and the Results To File streaming paths alike; a caller that wants no
  count passes none, which is why an estimated plan — it scans no rows —
  shows the elapsed timer alone.
- **The Connect dialog accepts an IPv6 address** bare (`fe80::1`),
  bracketed, or with a port as `[fe80::1]:1433` or `fe80::1,1433`.
- **F1 documents the progress dialog and the property sheet's Escape**, both
  of which now stop a running write rather than closing over it.

### Changed

- `gosmo` v0.0.12 → v0.0.13, `tcell/v3` v3.4.2 → v3.5.0.
- **New connections default to `Encrypt: Mandatory` with Trust Server
  Certificate ticked**, so an instance using SQL Server's own self-signed
  certificate still connects while the session is encrypted. A saved
  connection keeps the mode it was saved with; a hand-edited `config.json`
  with no mode selects Mandatory rather than leaving the field blank.
- **A saved password is bound to its connection's server, port, user,
  authentication method and encryption settings** through the AES-GCM
  additional data. Editing any of those in `config.json` by hand makes the
  password unreadable, and it has to be typed again — which is the point:
  the sealed password cannot be moved to a different server by editing the
  file next to it.
- **The recent-connections list holds 30**, up from 15.
- **Closing a panel returns its memory to the OS.** A query panel holds every
  row of its last result set while it is open, which for a large one runs to
  gigabytes, so `closePanelAt` follows the removal with `debug.FreeOSMemory`
  — a collection *and* a scavenge, since Go's pacer would otherwise sit on
  the freed pages and leave RSS where it was for a user who closed the tab
  precisely because the machine was struggling. It runs on a background
  goroutine (a full GC on a multi-gigabyte heap would stall the redraw) and
  a flag coalesces a burst of closes into one sweep.
- **A closed panel now cancels what it was reading.** `layout.Disposable`,
  implemented by `QueryPanel` and `QueryStorePanel`: `closePanelAt` disposes
  the panel it removes, so its in-flight reads are cancelled instead of
  running to completion against a panel nobody will ever see.
- **Refresh releases the nodes it replaces, and there is one Refresh.** Six
  copies of the same code became `ObjectExplorer.Reload`, which cancels the
  replaced subtree's fetches and releases it rather than leaking it, and
  re-reads server-scope capabilities as well as database-scope — the old
  behaviour depended on how Refresh had been invoked.
- **Agent screens show booleans as Yes/No**, not `true`/`false`, at all ten
  sites.
- **`InstanceKey` includes the port** for an address with no instance name,
  so two instances on one host reached by port are no longer the same key.
- **Check for Updates ranks pre-releases by semver 2.0.0.** The
  pseudo-version Go stamps into a build from a checkout *is* a pre-release —
  `v0.0.11-0.20260911113756-cf929d309586` is after v0.0.10 and before
  v0.0.11 — and the old numeric-segment comparison called it equal to
  v0.0.11 and reported "up to date".
- **The Restore dialog drops history entries no `RESTORE` can name.** An
  Azure automated backup has no device, so it cannot be restored by
  statement at all; when a database's whole history is of that kind, the
  dialog says so and points at Azure point-in-time restore instead of
  showing an empty set with no explanation.
- **The Detail Browser cancels a fetch it has moved past**, rather than
  letting a superseded read finish and, worse, cache its result under the
  node now selected.
- **The per-database capability probe is single-flight.** Several panels
  asking about one database at once ran one probe each.
- **Log File Viewer merges SQL Server and SQL Agent files together**, not
  only several files of one kind.
- `internal/tui` grew `explorer_programmability.go`, `explorer_external.go`
  and `explorer_management.go`; the module families that predate them
  (stored procedures, functions, sequences, synonyms) stayed in
  `explorer_objects.go` rather than being moved, since moving working code
  buys nothing.
- `docs/review-plan-2026-09-11.md` records the whole-codebase review this
  release's fixes came out of, item by item, with what each one's evidence
  and test was.

### Fixed

- **Object Explorer selection jumped to a different node after an async
  load.** `TreeView.SetNodes` re-applied the old selected *index* to the new
  list, so a background load that changed the row count moved the selection
  under the user — and a context menu opened on whatever had taken that row.
- **Copy and paste garbled non-ASCII text on Windows.** `clip.exe` reads
  standard input in the console code page, not UTF-8, so `öööö äää` pasted
  as `├╢├╢├╢├╢ ├ñ├ñ├ñ`. Copy now writes UTF-16LE with a BOM. Paste had the
  matching bug in the other direction — PowerShell writes redirected output
  in the OEM code page — and now sets `[Console]::OutputEncoding` to UTF-8
  before `Get-Clipboard` and strips a stray BOM. Confirmed round-tripping on
  Windows.
- **A Properties dialog's previous showing could reach its next one.** A
  page load or an error from a showing that had already closed landed in the
  dialog the user had since reopened, on a different object.
- **SQL Server Agent Start, Stop, Enable, Disable and Delete were offered
  with no permission gate**, and failed at the server instead of being
  withheld with a note.
- **Closing a Query Store panel did not cancel its reads.**
- **An empty `varbinary` scripted as `0x00`, a different value** —
  `DATALENGTH(0x)` is 0 and `DATALENGTH(0x00)` is 1. Fixed in gosmo
  v0.0.13.
- **A schema-qualified security policy or trigger was named unqualified** in
  its toggle's confirmation prompt and error message, so two same-named
  objects in different schemas were indistinguishable.
- **A long server or database name overflowed the Connect dialog's saved
  connection list.**

## [0.0.10] - 2026-09-09

### Added

- **Homebrew and APT distribution.** `brew install radix29/tap/gossms` on
  macOS and Linux, and an APT repository at
  [radix29.github.io/apt](https://radix29.github.io/apt) for Debian, Ubuntu
  and derivatives. Both are produced by the release workflow itself
  (`.github/workflows/release.yml`), from the same archives the GitHub release
  publishes, so a tag pushes one set of binaries and every channel serves it.
  - The `homebrew` job renders `Formula/gossms.rb` into `radix29/homebrew-tap`
    with four bottles (macOS arm64/Intel, Linux arm64/amd64). Every `sha256`
    is read back out of the release's own `checksums.txt` rather than
    re-hashed from a local `dist/`, which also proves each asset the formula
    references is really downloadable. The hashes are resolved *before* the
    heredoc that renders the formula: a command substitution inside it runs in
    a subshell, so a missing checksum would have exited that subshell only and
    pushed a formula with an empty `sha256` field.
  - The `apt` job builds a `.deb` per architecture, verifies each downloaded
    archive against `checksums.txt` before packaging it — a package built from
    an unverified download would launder a corrupt file into a signed
    repository — and regenerates `Packages`, `Packages.gz` and `Release` in
    `radix29/apt`. The `Release` file is GPG clear-signed and detach-signed,
    then verified in the job with `gpgv` against the *published* public key,
    which is exactly what apt does on the client: a broken signature fails the
    release instead of every user's next `apt-get update`.
  - `Packages` is regenerated over the whole pool, not appended to. An index
    carrying only the newest version makes every older one uninstallable and
    breaks `apt-get install gossms=<old>`.
- **`gossms --version`** (`-version`, `-v`) prints name, version, commit,
  build date, platform, licence and the gosmo version, then exits. Handled
  before anything else in `main` and deliberately not through the `flag`
  package: gossms takes no other arguments, and every path past that point
  opens either a log file or a tcell screen. `brew test`, CI and a user
  pasting their version into a bug report all run without a TTY, where
  `App.Run` cannot start at all. Kept in step with `newAboutRows` in
  `internal/tui/menu.go`, so Help > About and the flag say the same thing.
- **macOS Intel binaries are published again** — the release matrix is five
  targets: `windows/amd64`, `linux/amd64`, `linux/arm64`, `darwin/amd64`,
  `darwin/arm64`. Homebrew needs an Intel bottle, and dropping it in `v0.0.9`
  would have left `on_intel` unsatisfiable.
- **Azure SQL Managed Instance is supported rather than merely reachable.**
  Seven defects and one missing feature from the 2026-09-08 live audit of a
  General Purpose Gen5 instance are closed; what outlived the audit is in
  `docs/open-threads.md` § Azure SQL Managed Instance.
  - **`internal/tui/edition_gate.go`** — the edition's counterpart to
    `permission_gate.go`. It withholds what the *engine edition* refuses, in
    the same shape a permission gate uses (a disabled item carrying a short
    note), and the two compose: `gateAzure` wraps `gate`'s result and the
    edition's note wins, because no permission gets a user past an edition
    that does not implement the statement at all. Every entry was driven live
    against the instance and is named with the message it produced — Detach
    Database and Attach Database (`sp_detach_db` does not exist), Take
    Database Offline and the recovery model (Msg 5008), and New Database's
    file and filegroup rows (Msg 41918). New Database is gated row by row
    rather than wholesale, because `CREATE DATABASE` itself succeeds on a
    Managed Instance as long as the file clauses are left off; blocking the
    dialog would withhold something that works.
  - **The Activity Monitor's "Instance" tab**, offered on Azure editions only.
    It draws CPU against the instance's own cap, storage against the quota, IO
    requests and bytes per second, and a limits grid — worker, IOPS,
    outstanding-IO, job-memory and working-set ceilings — from
    `sys.server_resource_stats`, `sys.dm_instance_resource_governance` and
    `sys.dm_os_job_object`, all three added to gosmo as `azure_resources.go`.
    - The tab bar became a slice: `visibleTabs()` filters `amAllTabs` by
      `serverIsAzure`, `tabSegments` pairs with it by index, and `stepTab`
      walks it, so Tab and Backtab cannot stop on a tab the bar does not draw.
      `amTabLabels` and the per-tab scroll arrays stay indexed by `amTab` and
      sized `amTabCount` — a withheld tab still has a scroll position, it is
      simply unreachable — and `setTab` is the one gate every key, click and
      caller goes through. A new conditional tab needs nothing but an
      `azureOnly`-style predicate.
    - `internal/activity` gained **`Poller[S]`** — the shared ticking half
      (rate selector, Pause, Stop, the `VIEW SERVER STATE` prologue, failure
      backoff) over a caller-supplied probe. It is what lets the reads live in
      gosmo without `internal/activity` importing it, and it exists because
      this is the one feed whose source is already aggregated:
      `sys.server_resource_stats` is the server's own 15-second history kept
      for two weeks, so one tick reads the whole thing and running it through
      `rates.go` would average an average.
    - `drawInterval()` returns the *server's* 15-second window on this tab,
      not the panel's poll rate — scaling the axis by a 30-second poll would
      label every column with twice the span it covers. The IO ceilings are
      section-bar KPIs rather than chart axes: an axis pinned to a 6,000 IOPS
      limit renders an ordinary workload as a flat line on the baseline. The
      storage chart *does* take the quota as its maximum, because there the
      proportion is the point.
  - **Backup and Restore emit `TO URL` / `FROM URL`** for a blob destination.
    gosmo picks the device keyword off the path itself (`gosmo.IsBackupURL`),
    so a blob path emits `TO URL` on any edition; `applyDeviceRules` supplies
    the other half, switching off what an Azure engine cannot carry — it
    refuses a `DISK` device outright (Msg 41902, "supports database restore
    from URI backup device only"). The Back Up dialog carries a standing
    status line for a blob destination, because `BACKUP TO URL` authenticates
    through a credential *named for the container* and without one the
    statement fails at run time with an error that never mentions credentials.
    Confirmed live: MI answers `RESTORE VERIFYONLY FROM DISK = N'https://…'`
    with Msg 41902 and the same statement spelled `FROM URL` with Msg 3078
    about the blob itself — the device type is accepted.
- **Object Explorer gains four families.**
  - **Database Triggers** (database-scope DDL, `parent_class = 0`) under every
    database, with Properties, Enable/Disable, Script and Delete. There is no
    New dialog — a `CREATE TRIGGER` body is T-SQL a form cannot usefully
    build, and SSMS offers none either; editing one is Script Database Trigger
    as > ALTER To. Disabling asks first, naming what stops applying.
  - **Database Audit Specifications**, with Properties, Enable/Disable,
    Script, Delete and a **New Database Audit Specification** dialog covering
    action groups and per-securable actions.
  - **Database Scoped Credentials**, with Properties, Script, Delete and a
    **New Database Scoped Credential** dialog.
  - **Cryptographic Providers** under server Security, with Properties and
    Script.
- **A view carries a Triggers folder.** `NodeView` is no longer a leaf: it
  holds INSTEAD OF triggers, which until now were reachable only through the
  database-wide roll-up that this release removes. Both the table's folder and
  the view's read through gosmo's new `Database.ObjectTriggers`.
- **Query Store: Plot History.** The panel's chart has a second mode — the
  query the report grid's cursor is on, plotted per plan, interval by
  interval, the way SSMS plots it under Tracked Queries
  (`query_store_series.go`). It is a mode of the chart rather than an eighth
  report, because it belongs to the row exactly as the plan pane and the two
  plan actions do. The button says what the press does, not what is on screen.
  The series read gets its own sequence and cancel pair, not a share of the
  plan pane's: both fire from the same cursor move and must not supersede one
  another.
- **The Log File Viewer merges files.** **Select Files...** opens a checklist
  and the grid becomes one date-sorted view across the selection, with a File
  column naming each row's origin. One unreadable archive is reported beside
  what did come back rather than emptying a grid holding three good files.
  - A merged selection is one family: archive numbers are not comparable
    across families, and the family selector is what the file list, Recycle
    and the enumeration all key off. `logFileRef` carries the family anyway,
    so a cross-family merge is a UI change rather than a data-model one.
  - A cycle re-anchors a *merged* selection to the current log, and a
    single-file view keeps its number. The cycle renumbers every archive and
    deletes the oldest, so a set chosen by number would silently come back as
    a different set; a user who asked for "Archive #1" still gets whatever is
    now Archive #1.
- **`widgets.Spinner`** — a busy-indicator catalogue (`SpinnerBraille`,
  `SpinnerCodex`, `SpinnerDots3`, …), walkable via `widgets.Spinners` and
  resolvable from a config string with `SpinnerByName`. It holds no start time
  and starts no goroutine: `Frame(elapsed)` / `FrameSince(start)` answer which
  frame shows and the host drives the redraw from a clock it already has.
  Every frame of one Spinner is the same display width, so a repaint overwrites
  the previous frame exactly — a narrower frame leaves the tail of the last one
  on screen, which no static frame listing reveals and only animation does
  (`TestSpinnerFramesAreUniformWidth`). `cmd/spindemo` renders the whole
  catalogue side by side for picking one by eye.
- **The Connect dialog stays open while it connects.** Every control but
  Cancel goes inert, a spinner and "Connecting..." run on the button row, and
  Cancel abandons the attempt. `db.Connect` takes no context, so an attempt in
  flight cannot be aborted — an abandoned one is wound back instead of
  half-applied: a connection that arrives anyway is closed rather than
  appearing in Object Explorer under a dialog the user dismissed, and a
  failure lands on the status bar instead of popping an alert over whatever
  they moved on to.
- **Explicit DENY is honoured at four more scopes.** A `right` can now declare
  the permission whose DENY beats it at DATABASE_PRINCIPAL (class 4), server
  (class 101 and friends) and AVAILABILITY GROUP (class 108) scope, against
  gosmo's new `DeniedOn*` capability reads. The declared name is deliberately
  not the right's own: the right is the database-wide `ALTER ANY USER` while
  the DENY that beats it sits on the user itself as plain `ALTER`. Declaring
  it is also what keeps `objectDenial` from firing on the wrong family — it is
  asked about a table by the same name as a denied user just as readily, and a
  login and an endpoint of the same name are two different securables.
- **`SetEnabled(bool)` / `Enabled() bool` on `Button`, `CheckBox` and
  `RadioBox`**, holding `InputField`'s contract: a disabled control draws
  greyed out, refuses keys and clicks, and keeps its place in the caller's
  focus ring rather than vanishing from it. `theme.StyleControlDisabled` is
  the shared style; `StyleButtonDisabled` is separate because a button has no
  border to lose, so dropping its background would leave nothing on screen to
  click at all.
- **FILESTREAM files in Database Properties > Files.** A file in a FILESTREAM
  filegroup is recognised, and its size and growth rows are switched off:
  `SIZE` and `FILEGROWTH` on one are refused outright (Msg 5509) while
  `MAXSIZE` is accepted — both measured on a real FILESTREAM database rather
  than assumed, since the two clauses read as one family and are not. The type
  picker offers only what `ALTER DATABASE ... ADD FILE` names in the statement
  (`ROWS`, `LOG`), because a file becomes FILESTREAM purely by going into a
  FILESTREAM filegroup; the same clause aimed at a `ROWS` filegroup produces
  an ordinary data file. Both the type and filegroup pickers widen themselves
  when the selected file's own value is outside the offered set, rather than
  showing a stand-in that would read as the server's answer.
- **Query > Execute at Cursor** and **Edit > Delete Line** in the menus.
- **`docs/ui-rules.md`, `docs/db-rules.md` and `docs/testing.md`** — the
  enforceable rules that had been living in `CLAUDE.md`, now owned by the
  document for the area: every `internal/tui` / `internal/tuikit` idiom,
  permission gating and emitted T-SQL, and what counts as verification.
- **`TestPermissionGateCoverage`** asserts every writable property page is
  gated, so a new page cannot ship ungated.

### Changed

- `gosmo` v0.0.11 → v0.0.12.
- **A database has no flat Triggers folder any more.** A DML trigger belongs
  to one table or one view and is listed under that object's own Triggers
  folder, which is where SSMS puts it and where it was already listed — the
  database-wide roll-up listed every one of them a second time, and keeping it
  would have put a folder called "Triggers" (DML) beside one called "Database
  Triggers" (DDL), which reads as a distinction without a difference.
  `Database.TriggersContext` still exists in gosmo and is still the
  database-wide read; gossms simply has no folder for it.
- **Server Properties > Advanced is editable.** It was read-only as a "100+
  row raw config dump"; it is now a group of `sp_configure` rows over a
  read-only grid of every remaining option. General stays read-only — it is an
  info page with no apply at all.
- **Database Role Properties > Members is gated on the role itself**, alone on
  that dialog: a class-4 DENY on the role withholds `ADD`/`DROP MEMBER` while
  leaving the rename and the drop the other pages make alone.
- **Database Role and Server Role Properties share one General page.**
  `role_general_page.go` holds the shape both scopes report identically plus
  the four facts they answer differently, over a deliberately narrow
  `roleWriter` interface — rename and change-owner and nothing else, so a
  third write cannot creep into a function two dialogs depend on.
- **Database-scoped credentials are gated on `CONTROL` on the database, with
  no `ALTER` beside it.** Probed live: CREATE/ALTER/DROP DATABASE SCOPED
  CREDENTIAL all went through under `GRANT CONTROL ON DATABASE` and all three
  were refused under `GRANT ALTER ON DATABASE`. Every other database-scoped
  set pairs its narrow right with `rightAlterDatabase`; adding it here "for
  symmetry" would offer New/Delete/Properties to a principal the server then
  refuses. `ALTER ANY CREDENTIAL` is not the narrower twin either — it is
  server-scope, and `HAS_PERMS_BY_NAME` asked of a *database* returns NULL
  rather than 0, which a gate built on it would read as "unknown" forever.
  There is no ALTER script verb and no Rename: the secret cannot be read from
  any catalog view, so every generated script carries a placeholder in its
  place, and an ALTER verb would be a statement that silently rewrites the
  stored secret to it. Changing the identity with the password blank is
  refused rather than applied, for the same reason as at server scope.
- **The Backup and Restore progress views share one keyboard**
  (`progressModeKey`): Escape hides, Enter fires the focused button,
  Tab/F1 and Backtab rotate. Focus is clamped on Enter rather than on every
  rotation, because the button list shrinks under the view — Cancel
  disappears the moment the task finishes — and an index recorded against the
  longer list would otherwise index past the shorter one. It always reports
  handled: a progress view is modal over its dialog, and a key falling through
  would edit a page the user cannot see.
- **Copy reaches two more surfaces** — the Detail Browser's grid and the
  Always On dashboard's focused grid, alongside the query panel's results
  views.
- The Column Encryption Key page is no longer counted among the read-only
  property families: it writes, and only to move the key between master keys.
- `CLAUDE.md` is short and routing-only; `ARCHITECTURE.md`'s ownership table
  names the four documents that now own the detail. `PLAN.md` describes where
  the project stands rather than what is scheduled.
- Dependencies: the `golang.org/x` chain; toolchain go1.27.1.

### Fixed

- **Database Properties > General was empty on a Managed Instance.** A NULL in
  msdb's backup history killed the whole read (gosmo `BackupHistory`
  nullability).
- **Every version gate silently degraded on a Managed Instance.** It reports
  `ProductVersion` 12.0.2000.8 while running an 18.x engine, which put it
  below every `colSince` / `VersionMajor` gate — so columns and features the
  instance actually has returned nothing. An Azure engine edition is now gated
  as newest, on `EngineEdition` rather than on the version it reports.
- SQL Server Agent status read "Unknown" on a Managed Instance, where
  `sys.dm_server_services` is empty.
- Server Properties showed Platform "Unknown" on a Managed Instance —
  `@@VERSION` there carries no ` on Windows` / ` on Linux` suffix.
- Disk-space rows were nonsense, and duplicated, on a Managed Instance.
- The server filesystem reads took the pre-2017 path on Azure, losing size and
  modification time for no reason.
- A scripted column encryption key rotation mutated the handle, so the
  pre-flight check read the wrong value count.
- Adding a file to a FILESTREAM filegroup failed the whole Add with Msg 5509,
  because the page sent `SIZE` and `FILEGROWTH` a FILESTREAM file cannot
  carry.
- The Back Up dialog's device rules were applied only on the passes that
  regenerated the destination path, not on every pass — so a destination
  typed by hand did not re-gate what the device can carry.
- A connection attempt that failed after its dialog had been dismissed popped
  an alert over whatever the user had moved on to; one that succeeded after
  Cancel leaked a live session for the rest of the process's lifetime.
- `EndpointSpec.EncryptionAlgorithm` accepted values the server rejects; they
  now fail client-side (gosmo).

## [0.0.9] - 2026-09-04

### Added

- **Query Store**, SSMS's seven views under every database
  (`query_store_reports.go`, `query_store_panel*.go`) — Regressed Queries,
  Overall Resource Consumption, Top Resource Consuming Queries, Queries With
  Forced Plans, Queries With High Variation, Query Wait Statistics and Tracked
  Queries. One report layer serves two surfaces: the Detail Browser grid a
  tree leaf shows, and `QueryStorePanel`, which plots the same rows and makes
  the metric, the statistic, the time window and the row count selectable.
  Opening a leaf raises the panel. From there **Force Plan** / **Unforce
  Plan** (confirmed, with a Script alternative that opens the
  `sp_query_store_force_plan` call instead of running it), **Show Plan** into
  the same graphical plan view an executed query gets, **Track Query**, and
  **Compare Plans**.
  - The Detail Browser's own reports open on a wider window than SSMS's hour
    (`queryStoreDetailWindow`): the pane has no time selector to widen it
    with, and an empty hour of a development instance reads as "Query Store is
    broken" rather than "nothing ran".
  - Tracked-query sets live in `tracked_queries.json` beside `config.json`
    (`internal/config/tracked.go`), keyed by server and database. Its own file
    on purpose — a set of query ids is neither a connection profile nor an
    application setting, and every pin would otherwise rewrite the file
    holding the encrypted passwords.
  - The report grid's Query column is a flattened rendering, so **Show Value**
    is handed the original statement rather than the cell: `queryStoreOneLine`
    joins a statement onto one line, and a first line ending in `-- comment`
    would otherwise arrive in a runnable query panel with its whole FROM
    clause inside the comment. The panel resolves it from `qsResultRow.
    queryText`; the Detail Browser, whose grid is `[][]string` shared with
    every other node type, re-reads it by the row's Query ID.
- **Compare Showplan** (`internal/showplan/compare.go`,
  `plan_compare_panel.go`) — two plans of one query paired over the operator
  tree, with what differs about each row named. Two grids rather than two plan
  graphs: an operator tile is eighteen columns wide, and the question a
  comparison answers is a list, not a picture. `showplan.CompareStatements` is
  pure data and decides what counts as a difference; the panel decides nothing.
- **Detach and Attach Database.** Detach (`detach_database_dialog.go`) runs
  `sp_detach_db` with its three options — drop connections, update statistics,
  drop the full-text index files — and shows the paths it leaves on disk.
  Attach (`attach_database_dialog.go`) browses the *server's* filesystem for a
  primary `.mdf`, reads the database's whole file list back out of it with
  `DBCC CHECKPRIMARYFILE`, lets the path of any file that has moved be
  corrected, and attaches under a chosen name and owner — or rebuilds a lost
  log. Detach is offered on user databases only: `sp_detach_db` refuses a
  system database outright, and a permanently grey item explains nothing the
  name doesn't already say.
- **Six server-level families in Object Explorer** — Credentials, Audits,
  Server Audit Specifications, Backup Devices, Server Triggers and Endpoints,
  each with a loader, icon, filter entry, Detail Browser view, Script entries,
  Delete and Properties (`explorer_management.go`,
  `detail_browser_security.go`, `detail_browser_server.go`, `audit_props.go`,
  `audit_specification_props.go`, `backup_device_props.go`,
  `credential_props.go`, `server_trigger_props.go`, `endpoint_props.go`), plus
  **New Credential**, **New Audit**, **New Server Audit Specification** and
  **New Backup Device**. An audit, an audit specification and a server trigger
  get Enable/Disable, with `IsEnabled` carried on the node so the label says
  which state it is in — a disabled DDL trigger is inert and nothing else in
  the row says so.
  - Rename is deliberately absent from three of them, each for its own reason
    measured against a server: `ALTER SERVER AUDIT ... MODIFY NAME` works only
    on a *disabled* audit, so wiring it would silently stop auditing for the
    duration; `ALTER SERVER AUDIT SPECIFICATION` has no `MODIFY NAME` form at
    all (a parse error, verified live); and `sp_rename` has no class for a
    server-scope trigger or an endpoint.
  - The five built-in endpoints are listed, as SSMS lists them — an endpoint
    missing from the folder is one whose port nothing explains — and marked
    `IsSystem`, which is what withholds Rename and Delete.
  - A backup device's Detail Browser view does not open the media:
    `RESTORE HEADERONLY` on a missing file or an offline tape would be
    reported as the device being unreadable. That read belongs to the Media
    Contents page of Backup Device Properties.
- **Object Explorer Details deletes a selection, not a row**
  (`detail_browser_ops.go`). `Ctrl+click` picks rows out one at a time and
  `Shift+click` (or `Alt+click`) extends a run; the grid's context menu then
  offers one Delete over the whole set, in one confirmation. It lives in the
  pane rather than the tree because `controls.TreeView` has a single
  selection, so SSMS's Delete Object dialog listing several objects can never
  come from there.
  - The pane reads `DataGrid.SelectedRows()`, never `SelectionBounds()`: the
    bounds are a rectangle, and rows 1 and 3 come back as 1..3 — a Details
    pane reading them deletes the row the user deliberately left out.
  - `setRowObjects` refuses a row-to-object mapping that does not line up with
    the rows on screen. The pane deletes by row index, so a mapping one short
    would drop the object the *next* row describes; losing Delete is the safe
    failure, the wrong DROP is not.
  - Principals and databases are marked `solo` and still delete one at a time:
    their drop is a server- or database-wide act with consequences elsewhere
    (orphaned users, a login's sessions, every connection to a database),
    where a batch confirmation's shared warning stops being enough.
- **Every delete confirmation has a Script button**
  (`dialogs.ConfirmDialog.ShowConfirmScript`,
  `TypedConfirmDialog.ShowTypedConfirmScript`) — a third way out of a question
  about a write: neither running it nor abandoning it, but reading the DROP
  statements in a query window. Script is not gated on the typed text of a
  typed confirmation, since it runs nothing and there is nothing for the
  retyping to protect; Escape still answers No.
- **New Login creates any of SQL Server's five login kinds**
  (`new_login_pages.go`) — SQL Server, Windows, Microsoft Entra, and mapped to
  a certificate or an asymmetric key. The Authentication radio group drives
  the rest of the page: rows a source does not use are disabled or emptied
  rather than left inviting input `CREATE LOGIN` cannot carry, and the
  mapped-object picker's items are *replaced* per source, since a stale
  certificate name left showing under "Windows Authentication" is what the
  apply would otherwise have to guess about.
- **Column encryption key rotation** (`column_key_props.go`). A column master
  key has no `ALTER`, so it is rotated by re-encrypting the column encryption
  keys under a new one: `ALTER ... ADD VALUE` puts the key under a second
  master key and `ALTER ... DROP VALUE` retires the first once every client
  has it. Add runs before drop in a single apply, so a failure part-way leaves
  the rotation half done rather than the data unreadable, and `checkRotation`
  refuses the combinations that are not a rotation before the round trip.
- **A job step's command is edited in the query editor itself** —
  `propsheet.EditorRow` embeds a `controls.Editor` as a form row, so the
  command is multi-line, SQL-highlighted, with line numbers, mouse
  drag-selection and its own undo. `agent_job_step_panel.go` is the ten-row
  step panel shared by Job Properties > Steps and New Job > Steps: one type
  rather than a copy per page, because the two read the same rows back into a
  `jobStepEdit` and a mapping right in one copy and wrong in the other writes
  a step with somebody else's settings.
- **A toolbar too narrow for its buttons collapses them into a "More ▾"
  menu** (`layoutToolButtonsOverflow`, `panel_toolbar.go`), used by Activity
  Monitor, the Log File Viewer and Query Store. The hidden set is always a
  suffix, and the More cell takes the row prefix's place on a row too narrow
  for both.
- **New Availability Group asks every secondary whether it could join, before
  anything is written** (`preflightReplicas`, `replicaJoinProblem`). CREATE is
  one statement on the primary, but the JOIN that follows runs on each
  secondary, and every ordinary reason it fails — the peer down, Always On off
  there, no endpoint or a stopped one, no rights — is knowable first. It also
  re-reads the endpoint URL the CREATE is about to write, which was read when
  the replica was added and may name an endpoint since recreated on another
  port: a group naming the old one is created, looks right, and never
  connects. The check asks `Allows`, not `Has`, so a peer whose probe could
  not run is let through to try the JOIN exactly as before.
- **Key Diagnostics logs mouse events** — button, modifiers and position, with
  a drag's resends collapsed to the press, the release and each wheel tick.
  A modifier the terminal keeps for itself is invisible from inside the app:
  xfce4-terminal (VTE) handles Shift+click as its own text selection while
  mouse reporting is on and never forwards it, which reads exactly like a
  broken binding. One line in this log, or none, tells the two apart.
- **A read-only Properties page stops drawing controls** — rows implement
  `propsheet.ReadOnlyDrawer` and render as a flat label/value pair, with
  `ToggleGridRow`'s toggle columns drawn as ticks and crosses. `SetReadOnly`
  already made a gated page impossible to edit; a row still drawing its
  `[value]` box read as a field the terminal was refusing to type into.
- **`dialogs.FieldGesture`** — the drag latch a dialog with a text field needs,
  as a type rather than an idiom repeated per dialog. The idiom is only correct
  in one order, and the order is a property of what `ConsumeOutsideClick` and a
  dialog's mode switch do to the events the latch depends on. See
  ARCHITECTURE.md § dialogs.FieldGesture.
- **Index and Key Properties rebuild what needs rebuilding** — fill factor, pad
  index and data compression are grouped as `rebuildOptions`, with a note
  saying why Apply issues a rebuild of its own, and nothing is issued when none
  of the three changed.
- **Supported version floor, stated and enforced** — SQL Server 2016 SP1
  (13.0.4001) and later, set by the three unconditional `CREATE OR ALTER`
  statements. Features the connected instance is too old for are withheld
  rather than offered and then refused: Query Store's CUSTOM capture mode and
  its `QUERY_CAPTURE_POLICY` (2019+), `WAIT_STATS_CAPTURE_MODE` (2017+),
  compatibility levels the server rejects (`maxCompatForMajor`), and
  enclave-enabled column master keys.

### Changed

- `gosmo` dependency updated `v0.0.10` → `v0.0.11`.
- **The Connect dialog's Port field is no longer pre-filled with `1433`,** and
  an empty one now means *unspecified* rather than 1433. A port pinned onto a
  `host\instance` address suppresses the SQL Browser lookup that resolves the
  instance's real, dynamically assigned port — `win10cli\sql2017` listens on
  55253, so an appended 1433 silently reached the *default* instance instead.
  `config.Connection`'s dedup spells an unspecified port as the 1433 it dials,
  so an entry saved before this change still matches the same server connected
  to today rather than doubling in the list.
- **Connect is gated on a non-empty Server.** The driver rejects an empty one
  outright, so pressing Enter on the dialog goSSMS opens at startup produced
  "Could not connect to : ConnectionOptions.Server is required".
- **The permission banner and the menus' gate are one function,
  `rightsAllow`.** They had diverged: the banner's copy knew only server and
  database scope, so it showed a false read-only for every object-scoped right
  and never fired at all for SQL Agent's msdb memberships. The callers now
  differ in one thing only — how a database's capabilities are reached, cached
  for the UI goroutine, probing for a page's `load`.
  - **Object- and schema-scoped rights are asked with their securable**
    (`allowsActionOn`, `withRequiresOn`, `propPage.requiresSchema`/
    `requiresObject`). A grant of ALTER made directly on one table is reflected
    at no wider scope, so without the securable every other right in the set
    denies and the page that principal *can* write comes up read-only.
  - **An object-scope DENY is asked first and separately** (`objectDenial`).
    Every right in a set is an alternative that can only add permission, but
    SQL Server resolves a DENY on the object over all of them — a principal
    holding database-wide ALTER, or `db_owner`, reads `HAS_PERMS_BY_NAME` 0 on
    a denied table and its rename fails Msg 297. A DENY on one *column* is
    asked right after (gosmo's `DeniedOnAnyColumn`): every gated action touches
    the whole object, so one denied column withholds it. A DENY on the object's
    *schema* is asked last, for the same reason. sysadmin is exempt — the probe
    reads through `public`, and a DENY to public is recorded for the one login
    the server never applies it to.
  - The refusal's wording gathers the roles into one trailing clause instead of
    following each permission: three alternatives spelled out gave "ALTER
    (db_owner) or CONTROL (db_owner) or ALTER ANY DATABASE (dbcreator)", which
    names db_owner twice and reads as six things to ask for rather than three.
- **A menu-driven write gets its own timeout** (`serverWriteContext`,
  `serverWriteTimeout`), far longer than `childFetchTimeout`. A drop, a rename,
  an offline or a failover waits — for a lock another session holds, and, on a
  database, for `WITH ROLLBACK IMMEDIATE` to roll back every transaction it
  just killed. On the 30-second read budget the statement was abandoned
  mid-flight, leaving gosmo's repair pass to put the database back to
  MULTI_USER on an expired context. A write the user waits *in* a dialog for
  takes no deadline at all — `PropDialog.runPipeline` runs against the dialog's
  own context, so Escape is what stops it.
- **A failed connect to a peer instance is cached briefly** and can be
  forgotten (`peerFailureTTL`, `ForgetPeerFailure`, `ForgetPeerFailures`), so
  expanding three folders of one availability group does not dial the same
  unreachable primary three times, while a Refresh or a successful direct
  connect retries at once. Forgetting recurses into cached peers, because a
  peer read chains: the failure to reach a third instance is recorded on the
  primary's connection, not on the one the user is looking at.
- **Database Properties > Options and New Database > Options are one row set**
  (`databaseOptionRows`), tracked for a `Dirty()`-gated apply. Restrict access
  stays outside it deliberately: it is written with `SetUserAccessContext`,
  whose ALTER carries `WITH ROLLBACK IMMEDIATE`, where the same choice through
  `SetDatabaseOption` emits a bare `SET SINGLE_USER` that blocks until every
  other connection leaves — a dialog that appears to hang, on a database nobody
  can reconnect to.
- **Highlighting a large script is no longer bounded by the highlighter.**
  `SQLHighlighter` and `XMLHighlighter` replay the document once and cache the
  per-line block-comment state, rebuilt only when the document's version
  counter changes — so a pass that only scrolled costs nothing and an edit
  costs one replay rather than one per pass. `controls.Document` gained
  per-line width caches invalidated from the first line a mutation could have
  changed, and `replaceRange` uses `slices.Replace` and a narrow `touch`, so
  undoing a one-line edit in a 20,000-line script no longer re-measures every
  rune in the buffer.
- **The server filesystem listing filters server-side**, on
  `sys.dm_os_enumerate_filesystem`, which stops a listing walking the whole
  subtree — roughly an eightfold cut in the wait `showBusy` was written for.
- **`SelectRow`, `EditorRow` and the other rows keep two independent read-only
  gates.** A page's own gate (a non-T-SQL job step) and the form's permission
  gate are separate fields, because whichever is set last must not cancel the
  other out — lifting the permission gate must not make a non-T-SQL step
  editable.
- **Release binaries are built for four targets**, not six:
  `windows/amd64`, `linux/amd64`, `linux/arm64` and `darwin/arm64`.
  `windows/arm64` and `darwin/amd64` are dropped.
- `docs/journal.md` and `docs/permissions-plan.md` are removed, and
  `docs/open-threads.md` pruned to open work and settled decisions only.

### Fixed

- **A query could come back with an empty grid, no error and no Messages
  tab** (`internal/query/executor.go`). The `sqlexp.ReturnMessage` loop drained
  a result set on `!scanNext(...)`, i.e. whenever the set *failed* — but two of
  those failures are reported on a set already read to its end:
  `streamResultSet`'s deferred `EndSet` and `scanPlanXML`'s trailing
  `rows.Err()`. Draining one of those spends the extra `Next()` that makes the
  driver consume the protocol message `retmsg.Message(ctx)` is waiting for.
  `scanNext` now reports whether the set was *abandoned mid-scan*, which is a
  different question from whether it failed, and `streamResultSet` and
  `scanPlanXML` return `exhausted` alongside their error rather than having it
  inferred. `executor_drain_test.go` and `live_drain_test.go` cover it; unit
  tests alone do not catch it.
- **Saving a mostly-LF script no longer rewrites every line ending in it.**
  `decodeTextFile` reported CRLF on its mere *presence*, so one stray CRLF in
  an otherwise LF file turned Save into a whole-file rewrite. `majorityCRLF`
  now decides, which is the best available answer: the editor folds CRLF to LF
  when the text is set, so which lines carried a CR is gone before Save can
  ask. Pure LF and pure CRLF are unaffected; a tie keeps CRLF.
- **Saving a file no longer re-widens its permissions.** `fileutil`'s atomic
  write created a new inode and applied a default mode, so a `.sql` the user
  had chmodded 0600 came back 0644 on the next `Ctrl+S`. `os.WriteFile` does
  not do that, and this no longer does either.
- **A toolbar button that did not fit was silently deleted.**
  `layoutToolButtons` gives an overflowing cell a zero rect, and a zero rect is
  neither painted nor clickable — so Export and Recycle were unreachable in the
  Log File Viewer on any ordinary terminal (the row wants 121 columns, the pane
  gets 70% of the terminal), Activity Monitor's Pause went off the row below 68
  columns, and Query Store's Compare Plans and Track Query below 170 and 132.
  None of the four has a key binding. Every unit test passed throughout.
- **A `DataGrid` scrolled right went blank on an error.** `SetError` builds one
  column at index 0, and `drawRow` starts its walk at `scrollCol`, so the
  message was never reached; it now resets `scrollCol` with the rest of the
  view state and drops a queued `RefreshColumnWidths`, which would otherwise
  recompute over the hand-sized column and clip the message to the width of the
  word "Error".
- **A grid reached before its first `SetBounds` scrolled past its own rows.**
  `rect.H` is 0 there, so `ensureVisible`'s `dataH` arrived negative and the
  scroll jumped past the whole list, painting the header and "N rows" over
  blank lines; the horizontal half walked `scrollCol` all the way to `selCol`.
  `SetSelectedCell` via `SetDataPreservingView` is a legitimate such caller.
- **`SetData` + `SetSelectedRow` dropped a dragged column width at seventeen
  sites.** `resetGrid` (`prop_grid_helpers.go`) is the pair done right, for an
  Add/Remove/Revert where the cursor is placed deliberately: `SetSource` clears
  `colWidthOverride` along with the cursor, and the cursor being set explicitly
  hid the loss, which is why those sites never showed the `GridRow` keyboard
  trap `redrawGrid` documents.
- **`Ctrl+Z` inside a job step's command box reverted the whole page** and took
  every other row's edits with it. The sheet still handles `Ctrl+Z`, but the
  focused row now gets first refusal, because `EditorRow`'s `controls.Editor`
  is the one row widget with an undo of its own. A read-only editor refuses the
  key, so a non-T-SQL step still reverts.
- **A read-only label and its value ran together** —
  "Maximum concurrent connections0", live. A label may be exactly `LabelWidth`
  wide, so `drawFlatValue` starts the value at `flatValueX`, which is also
  where the same row's text sits when it is editable, so a row switching
  between the two no longer jogs its value sideways by a column.
- **`ToggleGridRow.SetDrawReadOnly` blanked the grid it was gating.** `Form`
  calls it from `SetReadOnly`, which a page runs before the sheet has laid the
  grid out, and preserving the view of a grid with no rect ends in
  `ensureVisible` scrolling past every row — the affinity grid drew four blank
  lines under its header. It renders outright instead.
- **A Properties page whose apply failed after changing the server showed
  stale values.** Audit Properties is the case: its ALTER runs inside a disable
  window, and a window that cannot re-enable the audit reports the restore's
  error with the ALTER committed and auditing stopped, leaving the State row
  claiming Enabled for an audit the server had switched off.
  `applyCommitted`/`committedApplyError` marks such a failure so the sheet
  reloads before the message is shown.
- **A Properties page whose load panicked read "Loading..." for the rest of
  the showing**, with F5 the only way out: `PropertySheet.startLoad` latches the
  slot at `PageLoading` and only the posted callback clears it, and a panic
  unwinds straight past that callback. The load runs under `safegoRepair` now.
  The connection guard also moved into `PropDialog.show`, so one of the
  twenty-three entry points forgetting it no longer opens a dialog whose every
  page fails to load, one error per page.
- **The Detail Browser's backfilled rows are found by label, not by a fixed
  index** — adding a row above them silently redirected the backfill into the
  wrong row.
- **The `xp_cmdshell` checkbox is disabled on a Linux host.** SQL Server on
  Linux has no `xp_cmdshell` at all but still lists the option in
  `sys.configurations` at 0, so the ordinary checkbox rendered, ticked, and
  failed on OK with Msg 15392 — a row that can only produce that error.
- **The Activity Monitor's Blocking-tab install button is gated on CONTROL
  SERVER.** Installing a procedure in `master` is a sysadmin act; offered to a
  `db_owner` it returned "Cannot alter the procedure 'sp_block', because it does
  not exist or you do not have permission." `HAS_PERMS_BY_NAME` is the test
  rather than a role check, because it answers 1 for a sysadmin while
  `IS_SRVROLEMEMBER` does not fold sysadmin into anything else.
- **SQL Agent's New Job / Schedule / Alert / Operator gates read an unprobed
  `msdb` and failed open for the whole session.** An Agent node carries no
  `DBName` — it hangs off the server, not a database — but what permits its
  actions is membership of an msdb role, so msdb is the database its menu now
  asks about.
- **Start/Stop on a job no longer refuses an action that would have worked.**
  `jobIsRunning` answers "unknown" for `JobStateUnknown` (which Agent reports
  for a job it does not run itself, and gosmo falls back to whenever
  `xp_sqlagent_enum_jobs` is unreachable) and for `JobStateSuspended`, which is
  genuinely ambiguous — the request is sent and the server answers.
- **Database Properties > Query Store no longer writes back a value the server
  never reported.** Below 2017 the wait-stats read has no column and returns
  `""`, which `indexOf` resolved to the first item — written back on Apply as
  though the server had said it. `indexOfOK` keeps "not found" apart from
  "index 0", and a capture mode the list no longer offers still displays.
- **New Database Mirroring Endpoint no longer imports an instance's own
  certificate.** `addInstance` answers with the instance's own `@@SERVERNAME`,
  so an alias, an address or a hostname for an instance already listed got past
  the typed-name check and landed as a second entry for one instance;
  `configure`'s pairwise loop skips on pointer identity, so that instance then
  created `<inst>_login` and `<inst>_user` in its own master and granted
  CONNECT on its own endpoint.
- **The connection-string preview and the connection agree.** `encryptString`
  is one function shared by `Connect` and `BuildConnectionString`; the two were
  copies, and the preview wrote `:1433` onto a named instance the connection
  itself dialed without one — copying the previewed DSN out reached the default
  instance.
- **The server filesystem picker says when it cannot know.** A pre-2017
  instance is listed through `xp_dirtree`, which reports names and the
  directory flag only, so every Size was drawn as "0 B" and every date as
  0001-01-01.
- **`sqlparse`'s `GO` scan no longer walks each line to its end.** It runs once
  per line of the whole prefix on every keystroke while the IntelliSense popup
  is open, and now bails on the first rune that cannot be part of a separator.
  `TestGoSeparatorLineCases` pins the same list of lines in `sqlparse` and
  `controls`, so the two copies — which exist because `tuikit` must not import
  `tui` — cannot drift.

## [0.0.8] - 2026-08-25

### Added

- **Permission awareness, end to end** — goSSMS as a login that is not
  `sysadmin`, built in five phases against two real non-admin logins on two
  instances. `README.md` § Required rights is the user-facing half.
  - **P0 — connect at all.** `gosmo.Server.loadInfo` read fifteen values in
    one statement, thirteen public and two from `sys.dm_os_sys_info`, so the
    DMV's permission check failed the whole SELECT and `Connect` failed with
    it: a `db_owner` could not open a connection. The statement is split, only
    the first half fatal, and the second sets `ServerInfo.SysInfoUnavailable`.
    `withAllMessages` (gosmo) rewrites a refused statement's error to carry
    every message of severity 11 and up, because `database/sql` hands back only
    the last one — Msg 5069 "ALTER DATABASE statement failed" without the Msg
    5011 that says why.
  - **P1 — the capability probe.** `gosmo/capabilities.go` plus
    `internal/db/capabilities.go`: one round trip at Connect asking
    `HAS_PERMS_BY_NAME` what this login may do, cached on `ServerConn`, with a
    lazy per-database probe on first touch. `HAS_PERMS_BY_NAME` has three
    answers, not two — `NULL` means the instance does not define that
    permission name, so `CapabilityState` keeps "granted", "denied" and
    "unknown" apart, and `Has`/`Allows` are the two questions that need them:
    "known granted, so offer this" and "not known denied, so don't withhold
    this".
  - **P2 — the read paths stop lying** (`permission_display.go`). A value the
    login could not read renders as `N/A`, never `0` and never a total taken
    over the rows it happens to see; a page whose main reads succeed opens with
    the refused row blank rather than failing; a grid built from a
    visibility-filtered catalog view says so at the top. One rule decides every
    placeholder and it is the fail-open one: blank a value only when the server
    actually answered "no" (`!Allows`, never `!Has`), so an unprobed connection
    renders exactly as before.
  - **P3 — an action you cannot do is not offered** (`permission_gate.go`).
    `allowsAction` withholds a menu item, toolbar button or context-menu entry
    only when the server answered "no" to *every* right that would permit it;
    the lists are alternatives, never a conjunction. A Properties page whose
    writes would be rejected opens read-only, with the right it needs at the
    top and **Close / Script Changes** in place of OK/Apply.
  - **P4 — from "denied" to "you need this"** (`permission_error.go`). The
    message table was measured against a real server rather than designed:
    eight statements run as a `db_datareader`, the multi-message pairs read
    through the driver's `All`. A refusal is rendered as *Access denied —
    Requires SELECT on msdb.dbo.sysjobservers*; an ambiguous message (Msg 5011,
    Msg 3701 — "does not have permission, the database does not exist, or…")
    is never called access denied, and a server whose messages are not in
    English shows its own sentence unchanged.
  - A database this login cannot open expands to a single *Access denied* node
    instead of nine folders that each fail separately
    (`explorer_databases.go`), and `DatabaseCapabilities.Permits` (gosmo) is
    the accessibility-aware test behind it.
- **`Script <object> as ▸` on every family the tree shows** (`scripting.go`) —
  one table of which verbs each `NodeType` offers and how each is generated,
  plus SSMS's three destinations (New Query Editor Window / File... /
  Clipboard). Sixteen node types script; CREATE, ALTER, DROP, DROP And CREATE
  and the SELECT/INSERT/UPDATE/DELETE/EXECUTE templates. An index adds REBUILD,
  REORGANIZE and UPDATE STATISTICS, generated by running gosmo's own methods
  under `WithScript` so they cannot drift from what the app executes; a
  statistics object gets Update Statistics, which opens the script rather than
  running it. The three hardcoded per-type Script items and `scriptObject` are
  gone.
- **Menu cascades** (`internal/tuikit/controls/menu_cascade.go`) — `MenuItem.
  Sub []MenuItem` makes an item open a submenu, shared by `MenuBar` and
  `ContextMenu`. The open chain stores a *path of indexes* rather than item
  lists, so every level is re-derived from the host's current menu each frame
  and a rebuilt menu cannot be navigated through a stale pointer.
- **New Index** (`new_index_dialog.go`, `new_index_pages.go`) — clustered and
  nonclustered (unique, included columns, filter, fill factor, PAD_INDEX,
  ONLINE, partition scheme), clustered and nonclustered columnstore, XML
  (primary and secondary with their secondary types) and spatial with
  tessellation scheme, bounding box and grid density. **New Statistics**
  (`new_statistics_dialog.go`) — ordered column list, filter, FULLSCAN or
  sample percentage, NORECOMPUTE, INCREMENTAL. Both offer Script Changes.
- **Four object families in the tree**: a database's new **Storage** folder
  (Partition Functions, Partition Schemes) and its Security folder's
  **Security Policies** and **Always Encrypted Keys** (Column Master Keys,
  Column Encryption Keys) — eleven node types with loaders, icons, filter
  entries, Delete, Properties, a Detail Browser view and Script entries. A
  security policy gets Enable/Disable, the disable confirmed first because it
  stops filtering and every protected row becomes visible.
- **New Column Master Key / New Column Encryption Key**
  (`new_column_master_key_dialog.go`, `new_column_encryption_key_dialog.go`) —
  both take the `0x…` blob SSMS or the PowerShell cmdlets print, because the
  enclave signature and the encrypted value are computed client-side from a
  private key that lives in a certificate store, a CSP/CNG provider or a Key
  Vault, none of which a portable no-CGO build can reach.
- **Missing-index banner on an execution plan**, with `m` or a click opening
  the `CREATE INDEX` script in a query window
  (`internal/showplan/missing_index.go`), and **`.sqlplan` open/save** — the
  same files SSMS reads and writes.
- **Log File Viewer: Recycle** (gosmo `CycleLog`, `EXEC sp_cycle_errorlog` /
  `EXEC msdb.dbo.sp_cycle_agent_errorlog`) and **a search the server runs**
  (`log_search_dialog.go`), rather than a filter over what was already read.
  `TreeView.OnActivate` gives Enter and double-click on a log leaf, falling
  back to expand/collapse when a node refuses.
- **Job Properties > Steps: Move Up / Move Down**, applied as a fourth pass
  after update/delete/add because a reorder names the step ids those three
  leave behind (`reorderedStepIDs`). gosmo gained `Job.InsertStep`,
  `JobStep.SetFlow`, `Job.MoveStep` and `Job.ReorderSteps`, plus the six
  `sp_add_jobstep` columns `JobStep` did not model — `proxy_id`,
  `additional_parameters`, `cmdexec_success_code`, `server`,
  `database_user_name`, `os_run_priority` — so a moved step keeps its proxy,
  run-as user and flags. `sp_delete_jobstep` silently resets any "go to step N"
  reference at or after the deleted step, which `ReorderSteps` repairs.
- **Start/Stop a job know its state** — both already fetched the job through
  `JobByNameContext`, so a Start on a running job is refused locally. The items
  stay ungreyed deliberately: a node's cached state is as old as the last
  folder load.
- **Delete a column, drop a table with cascade, Move to Schema, Rename a
  column.** gosmo gained `Table.DropColumn`, `Table.RenameColumn` and
  `Database.TransferObject`; `dialogs.ConfirmDialog` gained
  `ShowConfirmOption`, one checkbox above the separator leading the Tab cycle.
  The column-rename warning is asked *before* the rename, since `sp_rename`
  updates the column and nothing that names it.
- **Key Diagnostics can copy its log.** The hand-drawn list became a read-only
  `controls.Editor` with the gutter hidden, which buys mouse drag-selection,
  `Shift`+arrows, `Ctrl+A` and a scrollbar, plus a Copy button beside Close.
- **Peer credentials** (`app_peer_creds.go`, `db.ServerConn.SetPeerCredentials`)
  — a `Peer` connection used to reach every instance with the login the tree
  was registered with. A saved connection for that instance is preferred now,
  with the parent's own options retried once behind it, and an entry whose
  password this session cannot decrypt is never seeded.
- **Add Database to an availability group checks the full-backup
  prerequisite** — gosmo's `Server.DatabaseRecoveryStatuses` /
  `Database.RecoveryStatus` over `sys.database_recovery_status`, whose
  `LogBackupChainStarted` is what `ADD DATABASE` actually tests. msdb cannot
  answer it: a database whose backup history was deleted still qualifies.
- **New Endpoint's Script Changes groups by instance** — one collector per
  instance rather than one for the pipeline, with each statement labelled with
  the server it targets.

### Changed

- `gosmo` dependency updated `v0.0.9` → `v0.0.10` — the rest of the object
  families in the scripter (`ScriptTrigger`, `ScriptIndex`,
  `ScriptCheckConstraint`, `ScriptForeignKey`, `ScriptSequence`,
  `ScriptSynonym`, `ScriptSchema`, `ScriptUser`, `ScriptDatabaseRole`, a
  `ServerScripter` for `ScriptLogin`/`ScriptServerRole`, the DML templates and
  the `Database.Parameters` behind them, plus partition function/scheme,
  security policy and both Always Encrypted key scripters), `ScriptOptions.
  Verb` in place of the `ScriptDrops` bool, ten `…ByNameContext` finders,
  `ObjectFilter` and seven `…FilteredContext` listings,
  `Schema.ObjectCountsByType`, `CycleLog`, `Table.DropColumn`/`RenameColumn`,
  `Database.TransferObject`, `CreateColumnEncryptionKey`, the job-step
  insert/move/reorder family, `DataSpace` on `Table` and `Index`, the
  capability probe and `DatabaseCapabilities.Permits`.
- **Go 1.26 → 1.27; `tcell` v3.4.1 → v3.4.2.** `App.safego`/`safegoRepair` set
  their `what` string as a `runtime/pprof` label, so Go 1.27 heads the
  traceback of a panicking background goroutine with `{op: "loading the
  thing"}` instead of an anonymous func literal.
- **Connect is `F9`.** `Ctrl+Shift+O` works only where the terminal has a
  modern keyboard protocol, and `normalizeCtrlRune` (`app_events.go`) folds the
  chord back app-wide where it does.
- **The Object Explorer folder filter is pushed into gosmo's
  `…FilteredContext` listings.** The push-down is an optimisation and never the
  meaning of the filter: `filterChildren`/`filterObjects` still run over
  whatever comes back, so `nodeFilter.pushdown` either reproduces the client
  comparison exactly or refuses the whole filter, and a refusal reads the
  folder whole. gosmo's clause builder compares `LOWER(col) LIKE LOWER(@p)`
  (a bare LIKE follows the database collation) and escapes the pattern with
  `ESCAPE`, since `%`, `_` and `[` are legal in an identifier.
- **Ten lookups stopped fetching a listing to keep one row** — schema, index,
  statistic, foreign key, change-tracked table, partition function, partition
  scheme, security policy, column master key and column encryption key, each of
  which scanned every object of its kind on every Properties open and every
  Detail Browser selection. Every bulk listing stays; the finders were added
  additively.
- **Schema Properties' Object summary went from six listings to one query.**
  Five of the six were database-wide, and `ViewsContext`/
  `StoredProceduresContext` join `sys.sql_modules`, so counting six integers
  pulled every view and procedure's full definition across the wire. Now
  `Schema.ObjectCountsByType`.
- **`ExecutionPlan` gained `All []string`** — a batch of several statements
  produces several plan documents and `capturePlan` overwrote its field on each
  one. `XML` is still the last of them, so no existing caller changes
  behaviour. Settled live afterwards: across ten batch shapes under both
  `SHOWPLAN_XML` and `STATISTICS XML`, every showplan result set holds exactly
  one row.
- **Every `propPage` with a real Apply is now driven end to end by a test.**
  An audit found 52, of which 17 were covered; the rest landed in five phases
  over `internal/tui/fakedb_test.go`, which grew `db:` and `arg:` response
  scoping, `newFakeDialog`/`drainDialog` for the two pages that need an `App`,
  and `editText`/`editSelect`/`editRadio`/`toggleByName` — a row set with
  `SetValue` moves its dirty baseline and is skipped by Apply, so the first
  version of these tests proved nothing.
- **`internal/activity` went from 65% to 97% coverage.** What was uncovered was
  every DMV reader, where a scan into the wrong field yields a plausible number
  and no error at all.
- Comment pass across 65 files, keeping the "why" only where getting it wrong
  reintroduces a shipped bug.
- Repeated column-header literals hoisted to named vars — `database_props_
  files.go` spelled its seven-column header at four call sites,
  `securables_matrix.go` three headers at three to five each, and
  `{"Permission","State"}` appeared seventeen times. These pages read their
  grids back positionally, so a drifting header misaligns a column against its
  neighbour.
- Status-bar messages no longer end in a full stop (six literals across two
  files), matching every other `setStatus` in the app.
- `WriteAtomic`'s doc comment now records what the rename does *not* preserve
  (the original file's uid/gid), a decision rather than a fix: the alternative
  is new `runtime.GOOS` branching to serve a case goSSMS does not support.

### Fixed

- **Connect was unreachable by keyboard on every terminal.** tcell folds a
  Ctrl-modified rune into `KeyCtrlA..KeyCtrlZ` only when Ctrl is the *sole*
  modifier, so the `KeyCtrlO`+`ModShift` binding matched nothing on a modern
  keyboard protocol and arrived as plain `Ctrl+O` — File > Open — on a legacy
  one. `Ctrl+Shift+U` (Uppercase Selection) was dead the same way, and its unit
  test passed only because it synthesized an event tcell never produces. Found
  by injecting raw encodings with `tmux send-keys -H` and reading Key
  Diagnostics.
- **Server Properties > Processors wrote `affinity mask = 0`** on a login
  without VIEW SERVER STATE. `cpuCount` comes from the connect-time
  `sys.dm_os_sys_info` read, which that login is refused, so the affinity grid
  was built with zero rows while `affMask` still came from `sp_configure` —
  which reads fine. Apply compared an empty selection against a live mask,
  found them different, and unpinned the instance from its processors with
  nothing on screen having said so.
- **`Ctrl+X` in the Find dialog cut the query editor's text behind it.**
  `App.handleKey` consumes Ctrl+C/X/V centrally, before any dialog sees them,
  and `activeClipboardTarget` resolved the target from a switch naming three of
  thirty dialogs with a fall-through to the active panel. It now asks the
  frontmost dialog through `core.ClipboardHost` and never falls past it; a
  dialog with no text entry is deliberately not a host.
- **A paste followed focus to the next row.** `PropertySheet` answers
  `FocusedClipboardTarget` with itself and resolves the row on every call,
  which defeats `pasteInto`'s "is this still the target" guard — a paste aimed
  at Name and delivered after a Tab landed in Description. Fixed with
  `core.ClipboardTargetTokener`.
- **A click on a cell-cursor `DataGrid` moved the highlight without firing
  `OnSelectRow`.** Eleven pages wire a selection callback onto such a grid, and
  every one of them left its detail panel describing whatever row the keyboard
  had last selected.
- **`redrawGrid` lost the scroll position and any dragged column width.**
  Restoring the cell cursor alone is not enough: `SetSelectedCell` ends in
  `ensureVisible`, which scrolls from zero and lands the user's row against the
  bottom edge — Server Properties > Permissions moved the whole list on every
  toggle. `SetDataPreservingView` restores widths, then scroll, then selection.
- **A menu bar dropdown taller than the terminal lost its last items,
  silently.** `dropdownGeometry` never consulted the screen height: at 100×20,
  Edit's 21 items painted three of them past the bottom edge, invisible and
  unclickable, with the keyboard highlight walking onto them. `MenuBar` scrolls
  now (`scrollTop`, ▲/▼ marks, wheel support); `ContextMenu.geometry` is
  clamped instead, its upward shift having gone negative and taken the top rows
  off the other side. A context menu can be moved; a dropdown anchored under
  its header cannot.
- **The panel drop-down ran off the bottom of the screen.** `PanelManager.Draw`
  drew one row per panel with no bound, so with 24 panels on a 20-row terminal
  everything past Query 16 was undrawn and unreachable — including, often, the
  active panel. The list is capped and scrolls, its scrollbar is draggable
  (it was the only `core.DrawScrollbar` site in either repo with no
  `HandleScrollbarDrag`), and it takes the wheel and Page Up/Down.
- **Two mouse-latch defects in the same drop-down**: clicking an entry closed
  the list, leaving the held press to fall through to the query editor behind
  it, and `comboSbDragging` survived an `Escape` that closed the list mid-drag
  — so the next opening's first click anywhere on screen jumped the scroll.
- **`ShowConfirmOption`'s checkbox could be pressed once and never again.**
  `ConsumeOutsideClick` answers true for every event outside the rect,
  `ButtonNone` included, so the widget never saw the release and its
  `mouseDragging` latch outlived the gesture.
- **Key Diagnostics stopped recording after its own Copy button.** `copyAll`
  left the selection standing, `syncIfDirty` refuses to rebuild the editor
  while one is live, and a read-only editor rejects a non-movement key without
  clearing the selection — so the log froze on exactly the keys the dialog
  exists to decode.
- **Loaders read the live tree node from a background goroutine.**
  `App.loadChildren` passed the `*explorerNode` into `safegoRepair` and
  `fetchChildren` read `node.data` from it while the UI goroutine wrote it;
  `DetailBrowser.fetch` did the same. Both take a `nodeData` by value now, the
  way `deleteObject`, `runRename` and the Script generators already did.
- **The Status History ring was written from a loader goroutine.**
  `fetchChildren` calls `logStatus`, which appended to `d.lines` while the UI
  goroutine drew from it, and `Record` called `SetText` on the dialog's editor
  from the same goroutine. A mutex over the slice, and the editor rebuild moved
  onto the UI goroutine.
- **A scripted partitioned table came back unpartitioned.** `ScriptTable`
  emitted no `ON` clause, so the script ran clean and produced a
  single-partition heap on the target's default filegroup. gosmo carries
  `DataSpace` on `Table` and `Index` now, including the partitioning column,
  since `ON [scheme]([column])` is the whole clause.
- **`buildLoginScript` dropped the SID and mis-parsed its own output.**
  `Login.SID` was never scripted, so a login recreated on another server
  orphaned every database user mapped to it — the main reason to script a login
  at all. And `strings.Contains(stmt, " WITH ")` chose between opening and
  continuing a WITH list, so a login named `[svc WITH rights]` produced a
  statement that does not parse. Pinned live: the login is created, scripted,
  dropped and replayed, and the SIDs compared.
- **`FILEGROWTH = 0` was inexpressible**, so autogrowth could not be turned
  off from Database Properties > Files: `gosmo.FileModify`'s zero value means
  "leave this alone", and the value that disables growth is the same value.
- **`CREATE COLUMN MASTER KEY`'s enclave clause was never valid syntax.**
  `ENCLAVE_COMPUTATIONS = YES` raises Msg 102, a parse error TRY/CATCH cannot
  catch; the clause takes a signature computed client-side, which the bool
  signature could never supply. `CreateColumnMasterKeyWithSignature` replaces
  it.
- **The missing-index suggestion generated an index that could not seek.** The
  parser folded INEQUALITY columns in among the EQUALITY ones — every equality
  column has to come first — which reads harmlessly and silently costs the seek
  the suggestion existed to buy. `Inequality` is its own field now.
- **New Endpoint's Script Changes was live and wrong.** The shell's `OnScript`
  emitted every collected statement in one batch with nothing saying they
  belong to different instances; run whole against the connected one, the
  certificate imports fail and the endpoint GRANTs land on the wrong endpoint.
- **`newScopedConfigIntEditor` swallowed its parse error.**
  `sys.database_scoped_configurations.value` is a `sql_variant` and a readable
  secondary can hold `PRIMARY`, which rendered as `0` — a number the server
  never held, on the dirty baseline so Apply would not correct it either. The
  actual value now shows in a disabled row.
- **Three places the permission layer said something it had not measured**: Msg
  297's advice named VIEW SERVER STATE unconditionally, where a refused KILL or
  `sp_readerrorlog` raises it too; the Activity Monitor's gate read
  `selectedServerConn()` while the action resolves through `connOrFirst`, so
  with nothing selected the gate failed open onto a connection that refuses;
  and Recycle was gated in the Object Explorer and ungated on the Log File
  Viewer's own toolbar.
- **`deniedReadNote` asked for more privilege than the job needs.** Every read
  it covers is in the *performance* half SQL Server 2022 split VIEW SERVER
  STATE into, so it names both the wide right (for 2019 and earlier) and the
  narrow one. Server Properties > General also rendered physical memory with a
  bare `FormatInt` where Object Explorer Details uses `formatMB` — two
  spellings of one quantity read as two readings.
- **gosmo: `Capabilities.Allows` fails open on a database that cannot be
  opened.** Such a database answers `CapabilityUnknown` to every permission, so
  `Allows("BACKUP DATABASE")` returned true for one the login cannot connect
  to. `DatabaseCapabilities.Permits` is the accessibility-aware test, added
  additively; goSSMS's private `dbAllows` workaround is gone.
- **gosmo: a scripted sequence restart moved the handle anyway.**
  `Sequence.RestartContext` assigned `CurrentValue` straight after an ALTER
  that `WithScript` only captured, so the handle claimed a value the server
  would not hand out for another five thousand calls.
- **gosmo: `CreateDatabaseMirroringEndpointContext` returned `(nil, nil)` under
  `WithScript`**, alone among the scripted creates, so `ensureEndpoint` had to
  bail out of the rest of the pipeline.

## [0.0.7] - 2026-08-19

### Added

- **Always On Availability Groups**, built in seven phases and end to end —
  reading a topology, editing it, watching it, and creating one.
  - **Object Explorer** grows an `Always On High Availability` folder between
    Server Objects and SQL Server Agent, with nine node types over
    availability groups, replicas, availability databases and listeners
    (`explorer_alwayson.go`). The folder is listed unconditionally and reports
    "Always On is not enabled on this instance" on expansion rather than being
    hidden behind a query. Labels distinguish a group with no visible primary
    as `(Not synchronizing)` rather than `(Secondary)`, and a database shows
    every distinct state across replicas instead of collapsing them.
  - **Everything follows the primary.** `sys.availability_groups` and
    `sys.availability_replicas` are cluster-wide, but the `sys.dm_hadr_*` DMVs
    describe only what the connected instance can see, so a topology read from
    a secondary comes back with every peer's role, connection state and health
    blank. `db.ServerConn.Peer` (`internal/db/peer.go`) opens and caches a
    connection to another instance with the same credentials, and every loader
    re-reads through it when the local instance is not the primary; the tree
    says so with a `(read from primary <host>)` note. An unreachable primary
    degrades to the partial local view with a `NodeError` naming the host,
    rather than failing.
  - **AG Properties** — General, Backup Preferences and Read-Only Routing over
    the existing `PropDialog` shell. Everything routes through `agOnPrimary`,
    which errors rather than degrades, since `ALTER AVAILABILITY GROUP` is
    rejected on a secondary. Apply re-resolves the primary and diffs against
    the values captured at load, so a concurrent change to a replica this user
    never touched is not written back. Read-only routing is written in three
    phases (`planAGRoutingOps`) — URLs being set, then every list, then URLs
    being cleared — because the server refuses a list naming a replica with no
    URL and refuses to clear a URL a list still names.
  - **AG Dashboard** — a panel rather than a dialog, in two modes: one group
    (header rollup, replica grid, per-database grid) or every group from the
    Always On root. The two numbers worth having are the two SQL Server does
    not report: estimated data loss, measured against the *primary's* row for
    the same database, and estimated recovery time from redo queue over redo
    rate. Both render an em dash when unknown and never 0s — "no data loss"
    and "we cannot tell" are opposite answers. Refresh rate is `+`/`-` over
    5/10/30/60 s, matching the Activity Monitor's keys.
  - **Operations** (`alwayson_menu.go`) — add and remove a database, join and
    unjoin a secondary's own copy, suspend and resume data movement, add and
    remove a replica, add, modify and remove a listener, fail over (planned or
    forced with data loss), and drop a group. Where an operation runs is part
    of what it means: membership changes go to the primary, suspend and resume
    to the tree's own connection, and the confirmation says which instance the
    user is about to affect. Failover lives on the replica being promoted.
    `agFailoverRefusal` explains rather than sending a statement the cluster
    type forbids, naming Pacemaker's `crm resource move` for an EXTERNAL
    group.
  - **New Availability Group** — four statements across three instances:
    CREATE on the connected instance, then JOIN and (for automatic seeding)
    GRANT CREATE ANY DATABASE run by each secondary against itself through
    `Peer`. `annotateScript` labels every statement in Script Changes with the
    instance it targets, since running the set whole against the primary would
    join the primary to its own group. A group created whose secondary cannot
    join reports exactly that rather than a plain failure.
  - **Add Replica**, **Add Database**, **Add Listener** and **Listener
    Properties**. Add Replica reads the endpoint URL through a Connect button
    rather than at apply time, and replaces what was typed with the instance's
    own `@@SERVERNAME`; the URL stays editable afterwards for a topology where
    only the FQDN resolves, with `validateEndpointURL` behind it. A listener
    takes a list of addresses, and the typed IP/mask counts toward the spec
    without pressing Add Address.
  - **New Database Mirroring Endpoint** — creates the certificates, logins,
    users, endpoints and grants across every replica, exchanging **public**
    certificates over connections gossms already has (`CERTENCODED` /
    `CREATE CERTIFICATE ... FROM BINARY`) instead of the documented
    BACKUP-to-file-and-copy route. No private key is read, transmitted or
    written. Every step is skipped when what it creates already exists, so a
    half-configured pair is completed rather than refused.
  - A database in an availability group carries its state in the **Databases
    folder** label. The state shown is the local replica's alone.
- **Log File Viewer** (`log_viewer.go`) — SQL Server and SQL Agent error logs,
  current or archived, over a grid of Date/Source/Message with a details pane
  under a draggable divider, a filter field, Refresh and Export. Rows are
  newest first with the direction marked in the header, and the sort is stable
  so a startup sequence keeps the order the log wrote it in. Object Explorer
  grows a **Management** folder (SQL Server Logs) and **Error Logs** under SQL
  Server Agent.
- **Object Explorer folder filter** — SSMS's Filter Settings on a folder node,
  over Name, Schema, Creation Date and Is Memory Optimized. Filtering runs in
  `fetchChildren` on whatever the loader returned, so a filter survives
  Refresh, collapse/expand and reconnect without any loader knowing it exists.
  Sub-folders and error nodes are never filtered out, and the `(filtered)`
  suffix is rendered rather than stored. `App.savedFilters`, keyed by
  connection/database/schema/table/node type, keeps a filter across a
  disconnect for the session; nothing is written to disk.
- **General Delete and Rename** (`explorer_object_ops.go`) — one table of what
  each verb means per node type, so a node type absent from it offers neither.
  Confirmations scale with the blast radius: a plain Yes/No for one object,
  the retype-the-name dialog for a database. Renaming a database offers the
  forced form, since the tree's own metadata connections are enough to deny
  `ALTER DATABASE ... MODIFY NAME` exclusive access, and MULTI_USER is
  restored even when the rename fails.
- **Backup and Restore now browse the *server's* filesystem.** Both Browse
  buttons listed the client's disks and built every path with
  `path/filepath`, so on a Linux client browsing a Windows instance
  `C:\...\db.bak` was treated as relative and joined onto the working
  directory — a destination that could never work, scripted with no error.
  `dialogs.FileSystem` and `PathRules` (`WindowsPathRules`/`PosixPathRules`)
  now follow the host being browsed, over gosmo's directory listing and fixed
  drives. A slow listing paints `Listing <dir> ...` rather than looking hung.
- **Restore File Locations** (`restore_dialog_files.go`) — a view of its own
  for relocation, with three explicit choices (relocate when renaming, keep
  the backup's locations, relocate everything into two named folders), the
  locations recorded in the backup, a per-file preview, and a Default Location
  button that fills in the server's own data and log paths. The preview and
  the `MOVE` clauses come from one function, so they cannot drift.
- **`Ctrl+Z` reverts a Properties page** to the values it loaded with, without
  a round trip, reporting either what it restored or that there was nothing to
  revert. Handled beside `F5` at the top of `HandleKey`, so it works from the
  page list and button row too. Also a Properties Dialogs section in Help.
- **Text files keep their encoding.** `internal/tui/text_encoding.go` detects
  UTF-8, UTF-8-with-BOM and UTF-16 **from a BOM and nothing else** — a guessed
  encoding rewrites a script in one the user never chose — reports the line
  ending alongside it, and re-encodes through both on save.
- **Open dialogs follow a terminal resize.** `ModalDialog.Relayout()`,
  broadcast from `App.layoutAll` over the dialog stack, above the
  small-terminal early return.
- **`internal/fileutil`** — `WriteAtomic`/`syncDir`, extracted from
  `internal/config` and now behind saved `.sql` scripts and the Log File
  Viewer's export as well as `config.json`, `gossms.key` and the `.corrupt`
  sidecar.
- `dialogs.PromptDialog` — a one-line input with OK/Cancel, a selected initial
  value and a `Validate` hook — and `core.ClipScreen`.

### Changed

- `gosmo` dependency updated `v0.0.8` → `v0.0.9` — availability groups end to
  end, certificates and the database master key (including the binary
  certificate exchange), the database mirroring endpoint, the error log, the
  server's filesystem, `ErrNotFound`, the `Drop`/`Rename` gaps filled in, and
  a `Table.Indexes` that no longer costs a round trip per index.
- **`Table.Indexes` went from N+1 to two queries**, whatever the index count.
  Measured ~640 ms → ~50-120 ms over an 18-index database, with the output
  byte-for-byte identical across every index shape.
- **A per-database fan-out was built, measured, and thrown away.** An 8-wide
  fan-out of the New Login and User Mapping per-database work was slower than
  serial on every run at every width from 2 to 8, because each worker needs a
  physical connection and a handshake costs ~180 ms against ~3.6 ms of query
  latency. Both halves stay serial, with the numbers in a comment. What was
  kept is the policy: a database whose fetch fails is skipped rather than
  failing the whole page, so one inaccessible availability-group secondary no
  longer takes down a page with 45 other databases on it.
- **gosmo's `Drop*` methods no longer carry `IF EXISTS`**, so "deleted" means
  deleted rather than "the object was already gone". Generated *scripts* keep
  it, since Scripter's output exists to be re-run.
- `core.Min`/`core.Max` retired in favour of Go's builtins across 145 call
  sites in 51 files; `core.Clamp` stays, being generic over `cmp.Ordered`.
  `core.Itoa` is gone in favour of `strconv`.
- `redrawGrid` and `wireGridEditor` are the one implementation of the
  grid-plus-detail-editor idiom, and `preservingItems`/`selectPreserving` the
  one implementation of a dropdown that must not misreport a server value.
  The six schema-scoped Object Explorer loaders became `loadSchemaScoped` plus
  `withSystemFolder`, and the two history charts one `historySpec`, each
  verified byte-identical against the code it replaced.
- `panel_toolbar.go` holds the toolbar geometry Activity Monitor and the Log
  Viewer had been duplicating; `dialog_common.go` and `system_principals.go`
  likewise.
- `RESTORE` statements are scripted one clause per line, so a relocating
  restore's `MOVE` clauses are visible in the editor rather than running past
  the right edge of a ~300-column single line.
- Backup and Restore failure messages wrap to the space available instead of
  clipping to one line, in the progress view and the option form both.
- `applyConfigRows` reads `sys.configurations` once per Apply rather than once
  per dirty option.
- The T-SQL for every gosmo write method is now pinned by test (107 cases over
  the 84 that had no coverage at all), and `dialog_registration_test.go`
  reflects over `App`'s fields to pin `allDialogs` completeness.

### Fixed

- **Every replica but the first was unreachable on six grid pages** — three AG
  Properties pages, three New Availability Group pages, plus the owner-transfer
  dropdown. `DataGrid.SetData` resets the selection to 0,0, and these called it
  from inside the grid's own `OnSelectRow`, *after* the grid had moved: the
  move was undone, `propsheet.GridRow` correctly reported "not handled", and
  `Form` took that as its cue to move focus out of the grid on the very first
  arrow key. There was no way, mouse or keyboard, to select a second replica —
  and therefore no way to set its availability mode, failover mode, seeding
  mode, backup priority, routing URL or routing list, or to include any
  database but the first in a new group.
- **`File > Open` was lossy and `File > Save` destroyed the original.**
  `savedText` was seeded from the raw bytes rather than from what the editor
  actually held, so a file with a tab, a CRLF or a BOM opened marked dirty —
  which prompted to save on close, and the save rewrote it. A UTF-8 BOM was
  sent to the server inside the first batch (`Incorrect syntax near '﻿'`),
  UTF-16 loaded as mojibake, and a UTF-16 script saved back came out
  U+FFFD-laden and unrecoverable. The same one-line defect sat in
  `openCellValuePanel`, under a comment promising the opposite.
- **`End` on an empty `DataGrid` took the application down.** The four
  whole-list jumps had no empty-grid guard, so `selRow` reached -1, `Draw`
  bounded it only from above, and `SliceRowSource.Row(-1)` panicked on the UI
  goroutine. Three keystrokes from any zero-row query result.
- **Delete and Rename were offered on system objects, and one of them did
  damage before failing.** The System * folders emit the same node types as
  the user ones, so `master` carried both. Rename on a system database ran
  `SINGLE_USER WITH ROLLBACK IMMEDIATE` *first* and only then found out the
  server refuses — dropping every connection on the way to an error.
  `nodeData.IsSystem` now gates the menu and again at the statement.
- **Login Properties could rename a `##MS_*` login**, which the server permits
  and does not follow up by fixing the matching users in master and msdb.
- **A panic left every "busy" latch set for the object's lifetime**, across 16
  sites. Query execution was the worst: one panic left the panel refusing
  every later Execute, the context uncancelled, and a ticker waking the event
  loop once a second for the rest of the process's life. Also both Properties
  Apply pipelines, where the applying latch makes the sheet ignore *every*
  button including Cancel; the Log File Viewer's whole toolbar; an Activity
  Monitor tab stuck at "Running..."; IntelliSense never returning for a
  database; a backup or restore counted as running forever; and an Object
  Explorer node or Detail Browser pane stuck on "Loading...".
  `App.safegoRepair` is the one mechanism.
- **Wrapped text never broke an over-long word, and every caller clipped it.**
  A hostname longer than the wrap width was cut at the pane's right edge with
  no ellipsis, so a connection error showed forty `a`s and never the
  informative end of the name the user got wrong. Behind the Log File Viewer's
  details pane, every Alert/Confirm/Prompt dialog, `propsheet`'s notes and the
  backup and restore messages.
- **Dialog content overflowed a clamped rect.** On a terminal smaller than the
  dialog, content still drew at the offsets of the size it asked for: at 30x8
  the Connect dialog's rows ran past the border and the button row landed on
  top of them. Content is now clipped to `InnerRect` when clamped, and
  dialog-level scrollbars go through `ModalDialog.DrawContentScrollbar`.
- **Ten property-page dropdowns displayed the first option as fact** when the
  server's own value was not in the list — a job owned by a dropped login, a
  login whose default database no longer exists. One of the ten wrote it back:
  ticking E-mail on a job with no operator sent whichever operator sorted
  first.
- **`Ctrl+Z` lied on four grids** — the New Availability Group dialog's
  databases, replicas and backup-priority grids and the New Endpoint dialog's
  instances grid set `DirtyFn` with no `RevertFn`, so the sheet reported
  "Reverted to the loaded values" while the grid kept every change. OK from
  there would have created a group with a database the user had just told the
  app to forget.
- **Both user-mapping pages committed the row the user was looking at back
  over its own Revert**, and the Schema column showed the loaded value rather
  than the edited one, so a schema change was invisible until Apply.
- **Config could be lost in two ways.** `Load` treated any read error — a
  permission change, EIO — as "there is no config", and the next `Save` of
  some unrelated setting wrote that emptiness over a file that was very likely
  intact; only `fs.ErrNotExist` is a first run now, and anything else makes
  `Save` refuse. And `gossms.key`, the one file that can read `config.json`,
  was the only thing not written atomically — a crash between the two left
  every saved password unrecoverable. `writeFileAtomic` also now flushes the
  directory.
- **`WriteAtomic` re-widened the files it replaced and broke symlinks.** A
  rename creates a new inode, so a `.sql` chmodded 0600 came back 0644 on the
  next `Ctrl+S`; the existing mode is now kept with the caller's constant as a
  ceiling. A symlinked path was replaced by a regular file with the real file
  left stale, including — after a second pass — when the link dangles.
- **The Detail Browser's backfill bounded the fetches but not the goroutines**,
  parking one per row (399 over baseline for 400 rows) whose only job was to
  wait in line, and could deadlock the loader outright if a worker died. Now a
  fixed pool of at most 8 workers over a pre-filled queue.
- **`Restore` used the wrong backup set's file list, `Analyze` reported it, and
  the Destination field drew empty.** The last is an `InputField` bug of long
  standing: replacing a long value with a short one scrolled the box past the
  end of its own text, so every character sat off-screen to the left while the
  caret was visible.
- **The endpoint pipeline treated any lookup error as "the login isn't
  there"**, so a dropped connection surfaced as a failed `CREATE LOGIN` on the
  dialog where telling those apart is the whole diagnosis; it now tests
  `gosmo.ErrNotFound` and falls back to the collision on CREATE, which is
  stronger evidence than a lookup that metadata visibility can silently filter.
  It also trusted a peer certificate by name, so a reinstalled instance left a
  stale public certificate in place and the endpoint then refused every
  connection with nothing saying why; thumbprints are now compared. And its
  principal names survive a named instance, where `@@SERVERNAME`'s backslash
  had been producing `[HOST\INST_login]`.
- **"Jobs Without Schedules" hid the jobs it could not check** — a failed
  per-job round trip dropped the job from a report whose entire subject is
  jobs that are missing something. It now reports `Unknown` alongside `None`.
- **F5 never reached a dashboard panel**, being intercepted globally for query
  execution; the active panel now gets first refusal, exactly as Tab already
  did.
- A UTF-16 file with an unpaired surrogate was decoded lossily and reported as
  clean; `streamResultSet` skipped `EndSet` for a set whose `BeginSet` failed;
  `PadRight`/`PadLeft` could return one column wider than asked for on invalid
  UTF-8; folding an over-long message re-injected spaces into hard-broken
  words; `scrollToShow` scrolled past the row it was asked to reveal on a
  zero-height viewport; the New-object dialogs reported `Database "x" created`
  for a database merely added to a group; the Log File Viewer's details pane
  left a 1- or 2-column pane unwrapped; and `Clamp`'s behaviour on an empty
  range is now documented rather than guessed at.

## [0.0.6] - 2026-08-11

### Added

- **Activity Monitor** (View > Activity Monitor) — five tabs over live DMV
  data, backed by three new packages: `internal/activity` (DMV collection,
  `cntr_type` decode, wait categorization, a 30-minute store and the
  collector goroutines), `internal/tuikit/charts` (an off-screen canvas plus
  eighth-block history/stacked/bar/KPI charts over generic series), and
  `internal/tui/dashboard` (the layouts, drawable without an `App` — which is
  what `cmd/amdemo`, a deterministic mock harness, drives).
  - **History** and **Sample** share one collector, so both tabs describe the
    same instant: batches/transactions/compiles, wait categories split into
    their resource and signal halves, memory composition and cache ratios,
    page activity, per-file database I/O latency, log flushes and
    checkpoints. The refresh rate is selectable (2/3/5/10 s), collection
    pauses, and a stopped feed offers **Retry** rather than freezing into a
    static picture. Nothing is persisted.
  - **TempDB** tracks tempdb space, per-file usage, temp tables and the
    version store on its own slower cadence (10/30/60 s), from a second
    collector.
  - **Block** and **Sessions** each run one stored procedure into a full
    result grid — the current blocking chains, and everything currently
    running. Neither refreshes on a timer. Each procedure is used where it is
    found (`master.dbo.sp_block` / `master.dbo.sp_WhoIsActive`) or installed
    into tempdb as `usp_block` / `usp_WhoIsActive`, with an "Install in
    master" button behind a confirmation. `internal/activity/proc.go` is the
    one implementation both tabs share.
  - **A click pins a chart readout**, and the box tracks the sample it names:
    it is anchored to the bucket's clock time, not to a screen spot, so it
    follows the data left across the plot and closes itself once that sample
    is pruned or scrolls off.
  - **`VIEW SERVER STATE` is checked once per collector** and its absence
    stops that feed with a message rather than being worked around per
    metric.
- **Find and Replace in the query editor** — `Ctrl+F`, `F3` / `Shift+F3`,
  `Ctrl+F3` (search for the word under the caret), and Edit >
  Find.../Replace...; one dialog in two modes over a new search engine on
  `controls.Editor` (`editor_search.go`). Match case, whole word, regular
  expressions, and Replace All confined to the selection. Everything goes
  through one regexp — a literal term is `regexp.QuoteMeta`'d — so iteration,
  replacement and group references have a single implementation. Replace All
  is one undo step. `Ctrl+H` is deliberately unbound: terminals send it as
  the same byte many of them send for Backspace.
- **Block (column) editing.** An `Alt+Shift+Arrow` selection could previously
  only be selected and deleted; typing, `Tab`, `Backspace` and `Delete` now
  apply to every row at once (padding short rows on insert, as SSMS and
  Notepad++ do), and a block copied this way pastes back rectangularly rather
  than as a run of lines.
- **Double-click selects the word under the pointer** in the editor, using
  the same word/punctuation split `Ctrl+Left`/`Right` navigate by
  (`core.WordBoundsAt`).
- **Resizable result-grid columns** — drag a header separator to resize the
  column to its left, double-click it to restore that column's default width.
  A dragged width ignores the max-cell-length clamp, which is what makes a
  60-character value readable in a grid capped at 24; Options' "Max cell
  length (Query Results)" is now "Max default cell length" to say so.
- **Permissions editing completed.** Every permissions and securables grid
  cycles none → Grant → Grant With Grant → Deny, and `internal/tui/perm_state.go`
  derives the statement from the *pair* of states, so leaving Grant With
  Grant carries `CASCADE` and the step back down to Grant is a
  `REVOKE GRANT OPTION FOR ... CASCADE` rather than a no-op re-GRANT. Plus:
  per-column grants on a table or view behind an explicit "Load Columns",
  filter boxes on every long grid, a read-only **Effective Permissions** page
  on Login and Database User Properties, and a server-side **securable
  search** box that replaces loading a database's whole catalog into a
  dropdown.
- **Editable Members / owner-transfer pages** gained a default-schema picker
  on New Login, replacing a free-text box whose typo only surfaced as a
  failed `CREATE USER` at apply time.
- **`internal/tui/sqlparse`** — the T-SQL tokenizer and statement-scope
  scanner behind IntelliSense, extracted as a leaf package with zero outbound
  references to the application shell. The move is pinned by the golden
  prefix-scan file, whose diff was two header lines.

### Changed

- **goSSMS is now licensed GPL-3.0-or-later** (`LICENSE`, README § License,
  and Help > About). The Activity Monitor's Sessions tab embeds Adam
  Machanic's **sp_WhoIsActive**, which is GPL-3.0; its own licence text is
  carried as `internal/activity/LICENSE.sp_whoisactive`, and the embedded
  `internal/activity/whoisactive.sql` opens with the GPL §5(a) notice
  recording the two modifications (the release script's SET-options and
  stub-`CREATE` batches removed, and the declaration rewritten at install
  time so the tempdb copy can be named `usp_WhoIsActive`).
- **Editor undo is per-edit deltas, not a whole-document snapshot.** A
  keystroke on a 20,000-line script cost 4.5 ms, 5.25 MB and 20,002
  allocations; it now costs 90 µs, 1.05 KB and 5 allocations. An undo step is
  the span of lines the edit touched, left open at push time and closed by
  `finalizeStep`; `undo` and `redo` are the same operation. The stack is
  capped at 500 steps *and* 64 MB, with the newest step exempt so a document
  larger than the cap still has one undo.
- **The Activity Monitor's chart drawing lost 90% of its allocations.** A
  canvas cell holds a primary rune plus the rest of its grapheme rather than
  a composed string, and both history charts' `Draw` returns the plot rect it
  just used instead of recomputing the layout for the hit test:
  `BenchmarkDrawHistory` 20,685 → 2,183 allocations and 6.36 ms → 3.05 ms,
  with the rendered output byte-identical including every SGR sequence.
- **Find's draw path is no longer quadratic in matches.** `styleForRune`
  scanned the whole match list per drawn column; an advancing cursor with a
  binary-searched first lookup took `EditorDrawManyMatchesWideLine` from
  131 µs to 37 µs and the wrapped case from 1.31 ms to 147 µs. `byteRuneIndex`
  no longer allocates a mapping for a pure-ASCII line.
- **The two collectors and the two sample stores became one implementation
  each** (`collector[S, Snap]`, `sampleStore[T]`), and the panel's seven
  duplicated collector-facing fields became one `amFeed` held twice — which
  is what stopped the same fix having to be written twice, and gave the
  TempDB tab the collector-state line it had been computing and never
  drawing.
- **36 hand-rolled panic-guarded goroutines became `App.safego`** across 19
  files, so the next one is copied from a form that cannot omit the guard.
  `detail_browser_backfill.go` keeps its own `recover`, and ARCHITECTURE.md
  says why.
- **Which databases a dropdown offers is now one rule**
  (`internal/tui/database_list.go`), turning on *when the name is resolved*:
  stored now and used later (job step, alert, login default database, restore
  history) lists every database, system and non-ONLINE alike; acted on now
  lists only what the action accepts. Backup is the only dialog in the second
  class, and both its exclusions were verified against the server.
- **The Securables page searches the server instead of listing the catalog.**
  Backed by gosmo's `Database.FindSecurables`, capped at 200 with a hint when
  there are more, and coalescing rather than queueing keystrokes so an early
  answer can't land last.
- **"Show Value" routes by declared column type**, not by the shape of the
  text: an `xml` or `json` column opens in its highlighted panel even when the
  value's own brackets are entity-escaped (SQL Server's serialization of an
  `xml` value ends `--?&gt;`, which reads as plain text). An `nvarchar(max)`
  holding XML still opens as XML through the old sniff.
- **Output Column Metadata bracket-quotes column names** (`]` doubled), so a
  name with a space or a keyword reads as one identifier and pastes into a
  query. An unnamed column still shows its bare 1-based position.
- **`gosmo` dependency updated `v0.0.7` → `v0.0.8`** — `PermissionOptions`
  and a `WithOptions` form of every GRANT/DENY/REVOKE, column-level and
  effective permissions, `Database.FindSecurables`, `Database.ObjectColumns`
  (a view's columns, which `Table.Columns` cannot reach),
  `Server.BackupFileListForSet`, `JobStep.LastRunDate`/`LastRunElapsed`, the
  `setIfApplied` sweep finishing on six state-mirroring setters, and fixes to
  `IsRetryable`, `sp_update_jobstep`'s output file, and a scripted `ExecProc`'s
  declared types. **BREAKING there:** `Table.AddColumn` and `Table.DropColumn`
  are gone (author's call — `DropColumn` failed on any column an index
  referenced, and neither had a caller here).
- Documentation: `ARCHITECTURE.md`'s package map covers the three new
  packages and the Activity Monitor's files; `internal/tuikit/README.md`
  covers `charts` and the editor's search/undo files; `docs/journal.md` is
  trimmed to this release, with `docs/open-threads.md` carrying what is still
  open and what must not be re-raised.

### Fixed

- **Every property-sheet grid was a partial keyboard trap.**
  `DataGrid.HandleKey` ends in an unconditional `return true`, so Up at row 0,
  Down at the last row and `Left` at column 0 all claimed to be handled having
  done nothing — and `propsheet.Form` falls back to its own navigation only on
  `false`. 21 pages use `NewGridRow`; on all of them the keys that leave the
  grid (including `Left`, which is how `PropertySheet` returns to its page
  list) did nothing, and an empty grid ate every arrow key. Fixed in
  `GridRow`, which snapshots `SelectedCell`/`ScrollCol` around the key and
  reports what actually moved — not in `DataGrid`, whose blanket answer is
  right for QueryPanel, the Activity Monitor and the Detail Browser.
- **RESTORE built its `MOVE` clauses from the wrong backup set.**
  `RESTORE FILELISTONLY` was issued without `WITH FILE = n`, so it always
  described set 1 while the restore ran with the selected set — and appending
  to a `.bak` is SSMS's default. Every rename-restore from an appended device
  failed with "Logical file 'x' is not part of database 'y'". The Files
  Included panel had the same defect from the other end: it was read once and
  never re-read when the selected set changed, contradicting its own caption.
  The set number now has one home (`backupSetNumber`).
- **The Job Steps page rewrote every non-T-SQL step as T-SQL.** `Job.Steps`
  returns every row of `sysjobsteps` and the page hardcoded
  `Subsystem: "TSQL"`, so a PowerShell or CmdExec step it touched became a
  T-SQL step still carrying its original script — and merely selecting a
  second step was enough to make the page dirty. Such steps are now listed
  (with a Type column) but read-only.
- **The same page, and New Job, silently rewrote a step's target database.**
  A step whose `database_name` is NULL or dropped resolved to index 0 of the
  dropdown — the alphabetically first database on the server — and was written
  straight back. Both lists now lead with a sentinel (`(unchanged)`,
  `(default)`) that maps back to an empty value.
- **Database Properties > Files showed `PRIMARY` as a log file's filegroup**,
  for the same not-found-0 reason, and committed it on the next row change.
  The LOG case now swaps the dropdown for a single `(not applicable)` entry.
- **Column permissions were broken end-to-end for views.**
  `ColumnPermissionEntry` reported no object type, so gossms keyed a view's
  grants as `TABLE`: existing grants showed as "(none)" (and cycling one
  would have issued a statement computed from the wrong baseline), and "Load
  Columns" hard-errored on any view because it went through `sys.tables`.
- **Effective Permissions was offered on two dialogs where it can never
  work.** Everything behind it resolves by impersonating the principal, and
  SQL Server refuses to impersonate a role (Msg 15517 / 15406), so the page
  is gone from Database Role and Server Role Properties — as it is in SSMS.
  The server-scope query also needed its `USE master` prefix: `EXECUTE AS
  LOGIN` keeps the session's database, so it failed with Msg 916 for exactly
  the restricted logins the page is most useful on.
- **A permissions Apply issued its statements in Go map order and never moved
  a cell's baseline.** Both are now ordered walks of the principal/securable
  lists, and a successful statement commits `orig` onto `current` — unless the
  run was under Script Changes. With a stale baseline, undoing an edit that
  had already landed left the grid claiming a grant the server no longer had.
- **A filter matching nothing left the lower grids live and editable** on the
  previous selection, so a cycle could reach a cell the page no longer showed.
- **A disabled `TextRow` rendered identically to a live one** and silently
  ignored every click — `InputField` had no notion of being disabled at all,
  which affected three shipped pages. It now drops the input background,
  paints no caret, and refuses keys and clicks.
- **`Revert` on a dirty-tracking-disabled row reverted anyway**, so
  `Form.Revert` blanked a filter box while the grid it filters stayed narrowed
  on the old term (`TextRow` and `SelectRow`).
- **A second click put two round trips in flight** on every asynchronous
  property-page action — Effective Permissions' Show, Load Columns, and (via
  `asyncStatusButton`) Check Syntax, Rebuild, Reorganize and Update
  Statistics — with the older answer able to win. `runPageActionOnce` latches
  them.
- **A text-selection drag that left the field stopped selecting.**
  `InputField`'s own drag latch now takes priority over its hit test, and the
  four hosts that hit-tested every `Button1` first (Connect, Backup, Restore,
  and tuikit's FileDialog) forward the motion. The Options dialog's
  `ButtonNone` reset list was missing its one field, so a release outside the
  dialog left it armed and it swallowed the next press.
- **A dead Activity Monitor collector went on reporting itself as
  collecting.** Two of `Run`'s three exits returned silently, so the sample
  time froze while Pause went on toggling its own label and every send was
  dropped; the goroutine now posts a stopped-callback (checked against the
  *current* collector, since a Retry's predecessor is still in flight).
- **A zero refresh rate panicked the application.** `time.NewTicker` was
  reached before either of the guards meant to stop it, and the collector runs
  under `safego`, so that is the process. The rate is normalized at both
  places it is written.
- **The pinned chart tooltip was wrong in three different ways** across this
  release: stale (it kept its old numbers while the column under it changed),
  then dismissed by its own data (a tick two seconds later cleared it, and a
  tempdb tick cleared a History pin), then drifting (it re-resolved from the
  click coordinates, so it started reporting whichever sample slid under it).
  It is now anchored to the sample's clock time. Two rendering bugs went with
  it: the box covered the time callout it is paired with, and the callout
  overwrote the middle of the axis's age labels, leaving their tails standing
  as numbers of their own.
- **Right-click did nothing on the Activity Monitor's Block and Sessions
  grids.** `DataGrid.DrawOverlay` is a separate call that has to come after
  everything else in the frame; without it the menu opened, swallowed every
  event, and was never drawn.
- **`completionInventory.endLoad` dropped a `context.CancelFunc` without
  calling it** — the same defect as `explorerNode.endLoad`, in its
  copy-sibling.
- **`Editor.SetText` cleared four of its five mouse latches**, leaving the
  horizontal-scrollbar drag armed into the editor's next showing.
- **Object Explorer Details' refresh button refreshed the wrong node** — it
  ran the *explorer's* selection rather than the node the panel was showing.
- The Backup dialog offered `tempdb` and offline databases, both of which the
  server refuses outright; narrowing the list then exposed a worse bug caught
  before it shipped — right-clicking an offline database and choosing Back Up
  retargeted the dialog at whichever database sorted first, so an unlisted
  selection is now kept at the front of the dropdown.

## [0.0.5] - 2026-08-04

### Added

- **Output Column Metadata toggle** — the toolbar's `Meta` button (also
  Query > Output Column Metadata) appends a block to the Messages tab for
  every result set, naming each column and its declared type the way SSMS
  writes it (`nvarchar(50)`, `decimal(18,2)`, `varchar(max)`, …); a column
  the query didn't name shows its position instead. Backed by
  `internal/query/coltype.go` and `ResultSet.ColumnTypes`, filled once per
  result set rather than per row.
- **JSON syntax highlighting** (`controls.JSONHighlighter`) joins the SQL
  and XML highlighters. It deliberately has no `prefixStates` cache — no
  JSON token can span a line, so each line stands alone.
- **XML and JSON cell values open in their own highlighted query panel** —
  "Show Value" on a cell whose text is bracketed by `<>`, `{}`, or a
  JSON-shaped `[]` routes through the new `DataGrid.OnShowValue` hook to a
  panel with the matching highlighter instead of the plain 60-column popup.
  A bracket-quoted SQL Server name (`[dbo]`) still gets the popup.
- **Save-before-exit prompt** — `Ctrl+Q` and File > Exit discarded every
  unsaved query panel with no prompt. They now walk the dirty panels one at
  a time, and `dialogs.ConfirmDialog` gained a three-way
  `ShowConfirmCancel` (Yes/No/Cancel, Escape answering Cancel) for
  questions where *No* is itself the destructive answer.
- **Panic containment** — `App.safego`/`App.recoverPanic` wrap every
  background goroutine in the `tui` package, and `cmd/gossms` recovers on
  the UI goroutine after `screen.Fini()` has restored the terminal. A panic
  now leaves a stack trace in the log file and a readable line on the
  restored screen instead of taking the process down mid-alternate-screen
  with the user's unsaved query text. This is reachable in practice:
  go-mssqldb panics outright on a column type ID it doesn't know.
- **Saved passwords are bound to the connection they belong to** — each is
  sealed with AES-GCM additional authenticated data naming the
  server/user/auth-method triple, so a ciphertext copied onto another entry
  in `config.json` no longer decrypts. This closes an exfiltration path
  that needed no decryption at all: edit a saved entry to point at a host
  you control and goSSMS would dial out with the original password. Values
  written by earlier versions still open, and are rewritten bound on the
  next save.
- **Config and key-file damage is now recoverable** — a `config.json` that
  doesn't parse is preserved as `config.json.corrupt` before the app falls
  back to defaults; a password that fails to decrypt keeps its original
  ciphertext through subsequent saves instead of being overwritten with an
  encryption of `""`; and a `gossms.key` that isn't 32 bytes is an error
  rather than a reason to generate a fresh key over the only thing that
  could still have opened those passwords.
- **`Ctrl+C` on a focused results grid** copies the selected cell or block,
  matching the right-click "Copy" — it used to copy the *editor's*
  selection. Copy actions from the grid and the plan summary now
  acknowledge on the status bar.
- **Editor horizontal scrollbar**, and the results status line is now drawn
  on the Text, Plan, and Messages tabs, not just the grid.
- Reusable **Members** and **owner-transfer** property pages
  (`membership_page.go`, `owner_transfer_page.go`) behind Database Role /
  Server Role Members, Schema Ownership, and Owned Roles — all four are
  editable, applied on OK/Apply, and discarded on Cancel.
- New tuikit API: `TreeView.NodeIDAt`, `DataGrid.ScrollRow`/
  `SelectedCellsText`/`OnShowValue`, `propsheet.Hint()`,
  `core.ColumnOfRune`/`RuneIndexAtColumn`, and `controls.Document`.

### Changed

- **The Max Result Rows cap is gone entirely** — the Options field, the
  `max_result_rows` config key, and every `maxRows` parameter behind it.
  A result set is retained in full, matching SSMS's "you get what you asked
  for"; a large enough query is now limited only by available memory. An
  existing `config.json` carrying the old key loads cleanly and ignores it.
- **Result sets cost far less to keep.** A new `cellArena`
  (`internal/query/arena.go`) packs a set's cell text into 64 KiB chunks and
  its per-row slices into 4096-slot chunks, and every cell is rendered
  through one reused buffer. Measured over 50k rows × 5 columns: 800k
  allocations → 100k, 21.1 MB → 14.9 MB allocated, ~148 ms → ~101 ms.
  Results To File retains nothing and bypasses the arena entirely.
- **The editor and every input field are display-column aware.** Text
  positions stay rune indices; screen quantities (scroll, caret, click,
  scrollbar) are terminal columns, converted only through the new
  `core.ColumnOfRune`/`RuneIndexAtColumn`. Block (column) selection stays
  rune-indexed deliberately — a rectangle over mixed-width text has no
  single right answer, and that is the SSMS-parity choice.
- **Editor redraw is no longer O(document).** `controls.Document` is now
  the single mutation chokepoint for the buffer and carries a version
  counter, which the highlighters' block-comment state cache and the
  word-wrap cache are keyed on; the block-comment replay resumes from the
  edited line and stops as soon as it rejoins the previous scan, and line
  widths are cached per line. At 10,000 lines a keystroke went from 10.4 ms
  to 0.38 ms, and a redraw with no edit is 0.37 ms with no
  document-proportional work left.
- **A rename is now the last write of a Properties Apply or Script run**
  (`propPage.renames`), so sibling pages address the object by the name the
  server still has — and a generated script doesn't put statements naming
  the old object *below* the rename that invalidates it.
- **Mouse gestures have a single owner from press to release** —
  `App.gestureOwner` plus a modal-layer snapshot, `PropertySheet.dragZone`,
  and a `Splitter` press latch. An overlay that opened or closed while the
  button was already down no longer receives that button.
- `query_panel.go`, `restore_dialog.go`, `backup_dialog.go`, and
  `planview/planview.go` split along the existing draw/input seam
  (`*_draw.go`, `*_input.go`, plus `planview_clipboard.go`); every one is
  now under 400 lines. No file-split candidates remain outstanding.
- Deduplicated Properties pages: `pageUserSecurables`/`pageRoleSecurables`
  were byte-identical (now `pageDatabasePrincipalSecurables`), and seven
  `page*ExtendedProperties` wrappers collapsed into one
  `pageExtendedProperties`. All six "New \<object\>" dialogs now share one
  generic `newObjectDialog` shell.
- 33 hand-written `postEvent` + `wakeEventLoop` pairs became `postAndWake`;
  `QueryPanel`'s elapsed-timer tick is the only remaining bare wake.
- Toolbar labels compacted so the toggles stay equal-width (`Est.Plan`,
  `Act.Plan[ON--]`, `Meta[-OFF]`).
- `db.ConnectionError` now wraps the underlying failure (`Unwrap`), so a
  caller can reach the driver error, an `mssql.Error` number, or
  `gosmo.IsRetryable`.
- The log file is created `0600`, matching `config.json` and the key file
  beside it — it records server names, login names, and error text.
- The Connect dialog's connection-string preview omits `database=` when no
  database is set, matching the DSN actually dialed.
- `gosmo` dependency updated `v0.0.6` → `v0.0.7` — `Scripting(ctx)` and
  no-I/O Agent handles (which is what makes Script Changes work on the
  create dialogs), whole-database space/row-count reads in one round trip
  instead of one query per table, file/filegroup backup and restore, and a
  long list of scripting fixes (parameterised writes captured with `@p1`
  placeholders still in them, `ScriptTable`'s unparsable `IF NOT EXISTS`
  wrapper, unique constraints scripted as indexes, fragmentation reads
  returning numbers for the wrong table, `SetQueryStoreOptions` rejected
  outright, `BACKUP FILES` not being T-SQL). **BREAKING there:** every
  `*Seq()` iterator now takes a `context.Context`.
- `go-colorful` updated `v1.4.0` → `v1.4.1` (indirect).
- Documentation: `ARCHITECTURE.md` substantially expanded (which document
  owns what, how a query runs, threading model, common tasks, the
  `mouseDragging` idiom, `postAndWake`), and two new documents —
  `docs/journal.md` (why a design is the way it is) and
  `docs/open-threads.md` (known bugs, deferred scope, decisions not to
  re-raise).
- Test coverage expanded substantially across `tui`, `tuikit`, and `query`,
  including a golden-file freeze of the T-SQL completion lexer
  (`testdata/completion_prefix_scan.golden`) that retired a second,
  hand-maintained T-SQL state machine kept only as a test baseline.

### Fixed

- **`Ctrl+V` did nothing in the query editor** whenever the results pane
  happened to be showing Messages, the execution plan, or Results To Text —
  any `PRINT`, `SET`, error, or non-`SELECT` batch left it there. Paste was
  routed by which tab was visible, ignoring which half of the panel had
  keyboard focus, and every one of those views is read-only, so the paste
  silently went nowhere.
- **A terminal paste was replayed as typing.** tcell brackets a paste but
  still delivers its content as ordinary key events, and nothing handled the
  markers — so each pasted newline arrived as `Enter`, and with the
  IntelliSense popup open it committed the selected candidate instead.
  Pasting `objects\nWHERE type = 'U'` over `sys.` produced
  `sys.objectsWHERE type = 'U'`. A paste is now applied as one edit and one
  undo step, and anything that isn't a rune, newline, or tab is dropped
  rather than acted on.
- **Wide characters were being eaten** by the editor and every input field.
  Recorded as a cursor-position bug, it was worse: typing `世界ab` into the
  Connect dialog's Server field rendered `世ab`, and 32 ideographs in a
  wrap-mode field collapsed onto one row of 16 glyphs. Every second rune was
  overwritten by the previous one's continuation cell.
- **A `GO` inside a block comment or string literal started a new batch**
  for IntelliSense scoping, so `SELECT * FROM dbo.Patients p /* GO */ WHERE
  p.` offered no completions. Batch detection now falls out of the lexer's
  own state machine, which covers comments, string literals, and bracketed
  identifiers in one rule.
- **A `/*` inside a `--` comment or a string literal** left the SQL
  highlighter believing it was inside a block comment for the rest of the
  document.
- **A scrollbar drag in a Properties dialog could fire Script Changes** —
  the form's scrollbar column and `[ Script Changes ]`'s last column are the
  same column, and the button row was hit-tested before the form.
- **Script Changes on the create dialogs failed with "not found."** gosmo's
  Agent `Create*` methods ended with a read-back that went to a real server
  under scripting mode, looking for an object whose `sp_add_*` had merely
  been collected. Fixed in both repos; the dialogs now use name-only
  handles.
- **Date and time columns ignored their declared scale** — `time(0)`
  rendered as `.0000000`.
- **A create dialog re-ran a successful create on a second Apply**, coming
  back with the server's "already exists"; a fast page switch could also
  start a second prefetch and rebuild every form from it.
- **The status bar stuck on "Executing query…" forever** after a query
  panel was closed mid-execution.
- **A modal dialog's mouse latch survived into its next showing**, freezing
  the first click of every reopened dialog.
- **A press on the Object Explorer's scrollbar or empty space started a
  drag** of whatever node happened to be selected; drag arming now asks what
  the press actually landed on (`TreeView.NodeIDAt`).
- **The "Show Value" popup was dismissed by any stray click** while reading
  a long value, and could be left stranded over stale text when new results
  arrived — it now closes only on Escape or its own Close button, and is
  closed explicitly when the grid's data is replaced.
- **`Form.scroll` was never re-clamped on resize**, and
  `DetailBrowser.PurgeConn` left a disconnected connection's rows on screen.
- Long messages could overflow a dialog's height on a short terminal,
  drawing over the separator and button row.

## [0.0.4] - 2026-07-28

### Added

- **XML syntax highlighting** for the Execution Plan Viewer's XML tab
  (`controls.xml_highlighter.go`) — tags, attribute names/values, comments,
  and CDATA sections are now colour-highlighted instead of plain text.
- **`TypedConfirmDialog`** promoted to a reusable `tuikit/dialogs` control
  (retype-to-confirm), backing the app's confirm-typed flows from a single
  shared instance instead of ad-hoc per-caller logic.
- **File dialog path tab-completion** — completes the current path segment
  against matching entries in the directory being browsed.
- **`PropertySheet` clipboard support** — copy/paste text directly in a
  Properties form field.
- **"SQL Server Agent (Stopped)" label** on the Object Explorer root —
  a background `AgentInfoContext` check appends it once the service is
  confirmed not running; a failed or inconclusive check leaves the label
  alone rather than guessing.
- Cell-level selection (`DataGrid.SetCellCursor`) extended to more result
  and detail grids that previously only supported whole-row selection.
- **`ServerConn.Login`** — the real server login a connection authenticated
  as (`SUSER_NAME()`), fetched once at connect time and now shown in the
  connection label instead of just the configured (often empty, for
  Windows/Entra auth) `Opts.User`.
- **Connection pool caps and per-connection cancellation** —
  `MaxOpenConns`/`MaxIdleConns` (20/10) bound the pool a connection opens,
  and the new `ServerConn.Context()` is cancelled by `Close`, so
  disconnecting now promptly cancels every background load still scoped to
  that connection instead of leaving it to idle out on its own timeout.

### Changed

- `internal/tuikit/controls`' `menu.go` split and rebuilt into
  `menu_bar.go`, `context_menu.go`, and `menu_item.go` — `MenuBar` and
  right-click `ContextMenu`s (Object Explorer and tree nodes) now share one
  `MenuItem`/`Menu` model instead of separate implementations.
- `internal/tuikit/dialogs` split further: `file_dialog.go` (state) now
  has `file_dialog_draw.go`/`file_dialog_input.go`/`file_dialog_complete.go`
  siblings, and a new `common.go` holds `fitMessage`, the shared
  message-driven dialog-sizing logic `AlertDialog`/`ConfirmDialog` both use.
- `propsheet.PropertySheet` split further: `sheet.go` (state/page list) now
  has `sheet_draw.go`/`sheet_input.go`/`sheet_clipboard.go` siblings.
- The `mouseDragging` idiom (see `ARCHITECTURE.md`) extended to
  `Button`/`CheckBox`/`DropDown`/`RadioBox` in `tuikit/widgets` — the same
  tcell all-motion resend issue already fixed elsewhere could fire these
  widgets' actions more than once per physical click.
- Background loads — tree-node expand (`loadChildren`), the IntelliSense
  completion inventory, and Detail Browser fetches — now derive their
  context from the owning `ServerConn.Context()` instead of
  `context.Background()`, so a disconnect actually cancels them.
- Detail Browser and completion-inventory loaders now track a per-entry
  sequence number so an older in-flight fetch can never overwrite a newer
  one's already-landed result.
- Per-row detail backfill (Databases/Tables folders) and other row-level
  fan-out loaders are now bounded by a shared `maxRowFetchConcurrency` (8)
  semaphore instead of unbounded per-row goroutine fan-out.
- `gosmo` dependency updated `v0.0.5` → `v0.0.6` — completes SQL Server
  Agent (alerts, operators, shared schedules, categories, and a rounded-out
  Job surface: rename/description/category/owner/start step/auto-delete/
  completion-email, in-place step edit, cross-job history); fixes a
  connection-pool leak where every rows-returning read permanently
  consumed one connection (an app capping `MaxOpenConns` would wedge
  completely; an uncapped one grew connections without bound), extends
  automatic retry to server-level reads and to failures single-row reads
  previously couldn't catch, and adds index/statistics administration and
  diagnostics, server-role administration parity, and DDL-value validation
  wherever a value has to be spliced into SQL text.

### Fixed

- **Stale in-flight fetch could win a race** — reselecting a tree node (or
  refreshing IntelliSense) while its previous fetch was still in flight let
  the older fetch's result land after the newer one's, silently overwriting
  good data with stale or erroneous data. Fixed in both the Detail Browser
  and the completion-inventory loader with the sequence-number guard above.
- **`ConnectDialog`'s auth-method dropdown** didn't get first refusal of
  clicks landing on its open list where it visually overlapped the
  Connect/Cancel button row — the same overlay-ordering fix already applied
  to the Backup/Restore dialogs.
- **`Button`/`CheckBox`/`DropDown`/`RadioBox`** could fire their action more
  than once from a single click, because tcell resends `Button1` on every
  motion event while the mouse button stays physically down.
- **Database Properties Owner field** showed an unrelated real login as the
  owner when a database's `owner_sid` didn't resolve to any login on the
  server (`SUSER_SNAME` returns NULL) — now shows a clear
  "(unresolved owner)" placeholder instead.
- **Database User Properties stale name after rename** — renaming a user
  left every other page looking up the old, now-nonexistent name on the
  next reload; same bug class already fixed in Key Properties and Server
  Role Properties, now fixed here too.
- **File dialog path completion** computed the common prefix of matching
  names byte-by-byte instead of rune-by-rune, which could cut a multi-byte
  UTF-8 filename mid-character.
- **`PropertySheet` `Form`** let `PgUp`/`PgDn` scroll the row list out from
  under an open dropdown or "Show Value" popup, leaving it floating at a
  stale position instead of tracking its row.
- **Take/Bring Database Offline/Online** didn't refresh the Object
  Explorer node's own state immediately — it caught up only on the next
  unrelated refresh.

## [0.0.3] - 2026-07-20

### Added

- **Execution Plan Viewer** — Query > Estimated Execution Plan, or toggle
  Include Actual Execution Plan on before running a query. A Plan tab
  renders the graphical operator plan (cost-weighted icons, a draggable
  Properties strip for the selected operator), a Tree tab gives an
  expandable operator tree plus a summary grid, and an XML tab shows the
  raw ShowPlanXML; any of the three can be popped out into its own
  closable panel. Backed by two new packages: `internal/showplan` (parses
  ShowPlanXML, UTF-8 or UTF-16LE-with-BOM, into a navigable operator tree)
  and `internal/tui/planview` (the reusable tabbed viewer control), plus a
  `cmd/plandemo` dev harness for checking it against real plan files
  outside the full application.
- **Detail Browser now shows real, progressively-loaded data** for the
  Server node and the Databases/Logins/Tables folders — fast columns
  (name, state, recovery model, connect-time server info) appear as soon
  as the cheap list query returns, then per-row size/row-count/available-
  memory/disk-volume figures backfill concurrently as their own round
  trips complete, instead of the previous flat placeholder rows.
- **Backup Database / Restore Database dialogs** — full SSMS-style option
  forms (destination, backup type including differential, media,
  compression; restore source, backup-set/file-list inspection, and
  point-in-time/history browsing) in front of the existing cancellable
  background-task execution.
- **Table, Schema, Database Role, and Database User Properties** —
  multi-page editable dialogs matching the SSMS mockups, joining the
  existing Server/Database/Login Properties on the same `PropertySheet`
  framework.
- **New Database / New Login dialogs** — the same multi-page form pattern
  as Properties, but building a `CREATE DATABASE`/`CREATE LOGIN` statement
  from scratch instead of diffing an existing object.
- **File browser dialog** (`tuikit/dialogs.FileDialog`) — directory
  listing, up/new folder, and overwrite confirmation — now backs every
  file path prompt (Open, Save, Save As, Results To File), replacing the
  old plain path-entry prompt.
- **Generic completion/IntelliSense popup** (`controls.Editor`'s
  `editor_completion.go`) — the autocomplete popup's open/close,
  keyboard/mouse navigation, and overlay drawing are now a reusable
  `Editor` capability driven by any `CompletionProvider`, not SQL-specific
  logic baked into the editor; gossms's own SQL provider is the first of
  potentially several.
- **Check for Updates** (Help menu) — compares the running version against
  the latest GitHub Release and shows the result in a new UpdateDialog.
- **Status History dialog** — a read-only, timestamped log of every
  status-bar message, capped at the most recent 256.
- **Object Explorer drag-and-drop** — drag a database or object node into
  a query editor to insert its quoted T-SQL name (schema-qualified for
  tables, views, procs, functions, sequences, synonyms, and triggers).
- **Take Database Offline / Bring Database Online** — new Object Explorer
  context-menu action and icon for a database node.
- **System Views / System Stored Procedures / System Functions folders**
  under a database's Views/Programmability nodes, matching SSMS.
- **Context-gated menu bar and toolbar** — every `MenuItem`/`ToolbarButton`
  can now take an `Enabled func() bool` predicate; items that don't apply
  to the current selection or state (Disconnect with nothing selected,
  Cancel Executing Query with nothing running, Save with no query panel
  active, and others) grey out and refuse both keyboard and mouse
  activation instead of silently no-op'ing.
- **Max Result Rows** option (Tools > Options) — caps how many rows a
  Grid/Text result set keeps in memory (default 100,000); Results To File
  ignores the cap and still writes every row a query returns.

### Changed

- `gosmo` dependency updated `v0.0.4` → `v0.0.5` — notably backs the new
  Table/Schema/Role/User Properties pages, Query Store and Database Scoped
  Configuration pages, Take/Bring Database Offline/Online, backup/restore
  diagnostics (verify, header/file-list, differential backups), and
  disk-volume/processor info; also fixes a login-creation bug (passwords
  were sent as `HASHED` hex instead of a plain string literal, so a
  created login could never authenticate) and an Agent Job dialog bug
  (last-run outcome/duration and running-state always read as empty).
- `tcell` dependency updated `v3.4.0` → `v3.4.1`.
- `internal/tui`, `internal/tuikit/controls` (`DataGrid`, `Editor`,
  completion), and `internal/tui/database_props.go` split further along
  the project's one-file-per-type/purpose convention as they grew — see
  the Architecture section in `README.md` and `internal/tuikit/README.md`.

### Fixed

- **Data race in the Databases/Tables folder detail loaders** — per-row
  background goroutines wrote size/row-count results directly into the
  results grid's shared row slice before notifying the UI, racing against
  the UI goroutine's own redraw; all writes now happen exclusively inside
  the existing `postEvent` callback, serializing every mutation onto the
  UI goroutine.
- **TreeView click/drag flicker** — tcell's all-motion mouse tracking
  resends the same `Button1` press while the button is held, causing a
  tree node's expand/collapse to double-fire or flicker; fixed with the
  same `mouseDragging` idiom already used by the editor, `DataGrid`,
  `MenuBar`, and `Toolbar`. Clicking an already-selected row no longer
  toggles its expand state either.
- **Menu bar auto-closing** — hovering the mouse outside an open dropdown
  no longer closes it; only an actual click outside does.
- **Right-click context menu divider navigation** — Up/Down could
  previously land the highlight on a `────` divider row in any tree
  node's context menu.
- **Mouse wheel over a grid inside a Properties dialog** scrolled the
  whole form instead of the grid under the cursor.
- **Expanding an offline database** used to cascade a raw per-folder error
  into the tree; it now collapses to a single, clear "(offline)" leaf.
- **`DropDown` closing on mouse move** — moving the mouse over an open
  `DropDown`'s list could close it on its own, without an actual click
  outside.
- **Databases folder going stale** — creating or dropping a database left
  the Object Explorer's Databases folder showing the old list until a
  manual refresh; it now refreshes itself automatically.
- **`Ctrl+Enter`/Execute at Cursor statement-boundary ambiguity** — picking
  the T-SQL statement at the cursor could pick the wrong adjacent
  statement when two segments' boundaries were ambiguous (first-match-wins
  picked incorrectly).
- **Execution Plan Viewer fixes**: `showplan.Indent` no-op'd on a
  single-line plan with a trailing end-of-file newline; the Tree tab's
  `Enter` always toggled node expand instead of letting the summary grid
  jump to a node; the Tree tab's raw Properties view never showed
  Warnings (the parser rejected `"1"`/`"0"` boolean attributes, only
  `"true"`/`"false"`); and a real, deeply-nested plan's root tile could
  land off-screen.
- **Object Explorer selection after first connect** — `TreeView.SetNodes`
  clamped the selection index but never fired `OnSelect`, leaving the
  Detail Browser empty until a second click; a new `SelectID` method fixes
  it.
- **Options dialog width** increased to stop text overflow.
- **Config directory permissions** — `~/.config/gossms` (and
  `%APPDATA%\gossms` on Windows) is now created `0700`, not `0755`,
  matching the encryption key file's already-private posture.

## [0.0.2] - 2026-07-14

### Added

- **Toolbar** — icon-only quick-action row sharing the menu bar's line,
  right-aligned, with hover tooltips styled like SSMS's query-status bar
  (New Query, Execute, Execute Selection, Stop Execution).
- **Results grid status bar** redesigned to match SQL Server Management
  Studio's style — elapsed time, selected row/column, and row count,
  live-updating while a query executes.
- **SQL syntax highlighter** (keywords, strings, comments, numbers) and
  `Ctrl+Enter` **T-SQL statement/batch selection**, splitting on `;` and
  `GO` while ignoring comments and string literals.
- **Word-wrap mode** for the editor — soft-wrap segmentation, visual-row
  mapping, and mouse handling.
- **Editor actions**: line duplication, deletion, movement, indentation,
  and commenting; word-aware navigation and deletion; more undo/redo
  coverage.
- **`PropertySheet` framework** (`internal/tuikit/propsheet`) and the
  first multi-page editable Properties dialogs built on it — Server,
  Database, and Login: page list on the left, OK/Cancel/Apply/Script
  Changes below, async per-page loads, F5 refresh, any value copyable to
  the clipboard, Script Changes opens the generated SQL in a new query
  window instead of running it.
- **Object Dependencies** viewer — View Dependencies on a table, view, or
  procedure lists what it depends on and what depends on it.
- **Background Tasks** — Back Up Database and Rebuild All Indexes run as
  cancellable background tasks; Tools > Background Tasks shows live
  progress, including percent-complete for backups.
- **Key Diagnostics dialog** (Help > Key Diagnostics) — shows tcell's
  decoded Key/Modifiers/rune for every keypress, for diagnosing terminals
  that don't deliver an expected shortcut.
- **Configurable Object Explorer tree icons** — Emoji (default), Symbols,
  Portable, or None — picked from Tools > Options and persisted to
  `config.json`.
- **Dialog stack** (`dialog_stack.go`) to manage nested, z-ordered modal
  dialogs with correct draw and input routing.
- **OS clipboard integration** shared between the editor and dialog text
  fields.
- **Encrypted saved passwords** — AES-256-GCM, with the key stored in a
  separate `gossms.key` file (mode `0600`) alongside `config.json`.
- **Recent-connections lookup** in the Connect dialog — typing 4+
  characters into Server shows matching saved profiles.
- Connect dialog: editable Extra Properties field and a read-only
  connection-string preview that updates on focus loss.
- Query panel: multiple result sets per execution, a Messages tab
  collecting `PRINT` output/row counts/errors, and "execute selected
  text" as distinct from "execute whole script".
- **GitHub Actions release workflow** (`.github/workflows/release.yml`) —
  builds and cosign-signs binaries for every Go-supported target on a
  `v*` tag push and publishes a GitHub Release.

### Changed

- `gosmo` dependency updated `v0.0.3` → `v0.0.4`.
- Menu, context-menu, and shortcut wording harmonized in several places
  (Object Explorer and connection nodes).
- `internal/tuikit` package layout split further for maintainability —
  see `internal/tuikit/README.md`.

### Fixed

- Object Explorer node expand/collapse and icon rendering — closing nodes
  via mouse or Backspace now behaves correctly.
- Focus-navigation edge cases in `DropDown`, `InputField`, and `RadioBox`
  no longer swallow unhandled keys, so focus cycling works correctly
  inside `PropertySheet` forms.

## [0.0.1] - 2026-07-09

Initial internal milestone: the core TUI skeleton — Object Explorer tree,
Connect dialog (SQL Server Authentication, Windows Integrated, and Azure
Entra ID via gosmo), a T-SQL query editor with basic execution and a
results grid, local config persistence
(`~/.config/gossms/config.json`), and Copy/Cut/Paste in the editor. No
GitHub Release was published for this tag — the release workflow didn't
exist yet.
