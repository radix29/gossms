# Open threads

Open work only: bugs, and things that could be built. Close an item by deleting
it. A check that could not be run goes to `docs/unverified.md`, an accepted
limitation to `docs/decisions.md` § Accepted limitations.

## Bugs, cause unknown

### Intermittent test failures, cause unknown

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

### Object Explorer: Fabric Users folder delay

Reported live, unexplained. Measure pool acquisition/login, SQL execution and UI
delivery on that connection first. Users is a full metadata read, not a name
list.

### Activity Monitor: Azure SQL Database empty feeds

Reported empty charts and missing timestamps on History and other tabs (not the
MI-only Instance tab; idleness does not explain it). Capture the collector error
from the monitor's header note.

## Could be built: IntelliSense

- FileTable and Stretch options.
- `CREATE SECURITY POLICY` (only the predicate function snippet is offered).
- `WITH RESULT SETS (`: column types, `AS OBJECT`/`TYPE`/`FOR XML`.
- Table hints: a temp table's indexes in `INDEX (`; the bare `(` after a system
  view (`FROM sys.objects (ro`) offers database names, not hints.
- `.` committing the selection, as SSMS does: a tuikit commit-character feature.
- CLR (`EXTERNAL NAME`) module options.
- Completion tests cannot write `||` (Fabric string concatenation):
  `linesAndCursor` takes the first `|` as the cursor. `||` itself completes
  right (checked with an explicit cursor); the tests use `+`/`CONCAT`.
- An unclosed `(` in the select list hides the `FROM` after it: `SELECT (Sc|
  FROM dbo.t` offers only `SCHEMA_ID`/`SCHEMA_NAME`/…, not the column `Score`
  (`SELECT Sc|` offers it). Same after `TOP n [WITH TIES]`.
- After an unterminated `SELECT TOP n` line, a CTE named exactly `ties` with
  a column list (`WITH ties (k) AS (…)`) reads as `WITH TIES` in both
  splitters. Invalid SQL anyway: a CTE must follow `;`.
- Completion popup group separators: a line between the query's own
  continuations, the set operators and a new statement's leaders, or each
  group in its own color. Needs a tuikit `CompletionItem` field the popup
  draws (and, for a line, navigation skips).
- Select list, not yet offered: `INTO` after a top-level item (`SELECT a
  INTO #t FROM …`); time zone names after
  `AT TIME ZONE` (it offers any expression); sequences after `NEXT VALUE
  FOR` (SQL Server only). `JSON_OBJECT(|` lists its `NULL ON NULL` options
  before the key-value columns.
- `COLLATE` is typed by a column, a variable, a CAST/CONVERT target and the
  built-ins' results; a user function's result, and a CTE column computed by
  an expression (`SELECT LEN(Name) AS n`), are untyped, so still offer it
  (Msg 447 on run).
- `*` modifiers are ignored in a derived table's, CTE's or view's columns:
  `queryColumns` (`completion_relations.go:588`) expands `*` to the source's
  columns and types. Live on Daily, over `v(a, b, c)` all int, `d.|` offers
  `a b c` for `* EXCLUDE (b) RENAME (c AS cc)` (server: `a cc`) and for
  `* REPLACE (… AS a) EXCLUDE (a)` (server: `b c`). REPLACE keeps the name
  and position but changes the type, so over `sys.objects`,
  `d.object_id |` after `* REPLACE (CAST(object_id AS varchar(20)) AS
  object_id)` misses COLLATE. Fix: apply the modifiers in written order, as
  the server does (EXCLUDE/LIKE drop, RENAME renames and keeps the type,
  REPLACE leaves the column untyped); `completion_star_modifiers.go`
  already reads them.
- `LAG(Id) |OVER` offers nothing: IGNORE NULLS / RESPECT NULLS are missing.
- Column-only arguments not narrowed and not checked live: CONTAINS/FREETEXT's
  column list and UPDATE() in a trigger.
- A variable offered for a builtin argument is not filtered by type (int vs
  nvarchar); the server reports a mismatch. Likewise STRING_AGG's `N''`
  separator beside a varchar expression is 8116 (SqlServer and Fabric, live):
  `''` works for both.
- `query_panel_test.go:1162`'s comment has a `”` gofmt made of `''`.
- Builtin arguments, beyond the planned number / string-or-variable /
  number-or-variable narrowings (all live-checked):
  - `GROUPING(|`/`GROUPING_ID(|` could offer only the GROUP BY columns
    (8161 otherwise); needs a GROUP BY scan of the whole statement.
  - Datepart abbreviations find nothing: `DATEADD(mm|` is empty, though the
    server takes `mm`, `yy`, `dd`, … (not plurals like `days`).
  - `AI_TRANSLATE(x, |` could offer its ten codes `'de'`, `'en'`, `'fr'`,
    `'it'`, `'es'`, `'el'`, `'pl'`, `'sv'`, `'fi'`, `'cs'` (others: 31743).
  - Literal-only arguments still offer everything: STRING_SPLIT's
    enable_ordinal (8748, not even a variable), IDENTITY's seed and increment.
  - `JSON_VALUE(x, |` (and JSON_QUERY/JSON_MODIFY's path) offers nothing; it
    could offer `''`/`N''` and variables. Both the JSON block in
    `parenthesizedPosition` and `jsonFunctionChoices` answer `only` there.

## Could be built: other

- External data source listing: flat (non-HNS) Blob accounts (`azblob`
  hierarchy listing), s3://, UNC; show a first page instead of timing out on
  tens of thousands of entries.
- Import into a new table (guess types from values); pgms's Copy Table To.
  Deferred by the author.
- Integration Services: a `gossms ssis` CLI (deploy, execute, wait on the
  result); deploying straight to or from another server's catalog.
- Policy conditions: Advanced Edit for function clauses (`Len(@Name)`,
  `ExecuteSql(...)`). gosmo parses the XML, not the text form: needs a parser.
- Object Explorer Databases: share the System Databases and Snapshots listings;
  batch the per-row reads (AG labels, dependency `backfillRows`).
- macOS `.sql` association: a launcher `goSSMS.app`
  (`CFBundleDocumentTypes`, `UTImportedTypeDeclarations`), a Homebrew Cask,
  Developer ID signing and notarization.

## Table/Schema summary: Form trial

Under user evaluation, not accepted live with data. Focused rows have no
clipboard dispatch or full-value viewer (Form's 300-character preview only).
Never copy a neighboring grid on its behalf. Review before extending tuikit.

## Object Explorer Details: SDK/editor contracts

Open: B02 (lossless partial SQL Copy), B04 (catalog collation/identity), B06
(full-line rendering), I01 (expected owner kind), I12 (trigger mutation-parent
identity). No app check-then-write substitute for an atomic SDK identity
contract.

- B24, deferred by user: targeted temporal-history invalidation once the SDK
  exposes the relationship.
- I12: a trigger replaced on the same parent, and a natively compiled trigger's
  Drop/Rename, which checks the parent just before the write because the server
  refuses both in a transaction.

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

## Blocked on go-mssqldb (v1.12.0 is the latest release)

- CLR user-defined type columns other than hierarchyid/geometry/geography panic
  in `ColumnTypeLength`; `gosmo.ColumnTypes` recovers it as `ErrUnsupported`.
  Bump once microsoft/go-mssqldb#364 ships; keep the recover.
- Bulk load cannot send a character outside the database code page to a varchar
  column whose code page has it (`makeDecl` writes no COLLATE); gosmo refuses it
  by name. Needs an upstream PR.
- An emoji split by a FOR JSON/XML chunk break becomes two U+FFFD in Show Value
  (each row's UTF-16 is decoded alone). Needs the rows' raw bytes.
