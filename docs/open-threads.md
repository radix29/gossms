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

- Object names after `HISTORY_TABLE =`, `MOVE TO`, `STOPLIST =`; FileTable and
  Stretch options.
- `CREATE SECURITY POLICY` (only the predicate function snippet is offered).
- `WITH RESULT SETS (`: column types, `AS OBJECT`/`TYPE`/`FOR XML`.
- Table hints: a temp table's indexes in `INDEX (`; the bare `(` after a system
  view (`FROM sys.objects (ro`) offers database names, not hints.
- `ADD MASKED`: filter masks by column type (all offered; a wrong pick is Msg
  16003).
- `.` committing the selection, as SSMS does: a tuikit commit-character feature.
- CLR (`EXTERNAL NAME`) module options.
- A derived table's column-alias list (`FROM (VALUES (1,2)) AS v(x, y)`) gives
  no columns: `SELECT |`, and Fabric's `* EXCLUDE(|)`/`REPLACE(… AS |)` over
  it, offer objects instead (a `(SELECT 1 AS x) AS v` derived table works).
- Completion tests cannot write `||` (Fabric string concatenation):
  `linesAndCursor` takes the first `|` as the cursor. `||` itself completes
  right (checked with an explicit cursor); the tests use `+`/`CONCAT`.
- An unclosed `(` in the select list hides the `FROM` after it: `SELECT (Sc|
  FROM dbo.t` offers only `SCHEMA_ID`/`SCHEMA_NAME`/…, not the column `Score`
  (`SELECT Sc|` offers it). Same after `TOP n [WITH TIES]`.
- After an unterminated `SELECT TOP n` line, a CTE named exactly `ties` with
  a column list (`WITH ties (k) AS (…)`) reads as `WITH TIES` in both
  splitters. Invalid SQL anyway: a CTE must follow `;`.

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
  retry RECOVERING; batch the per-row reads (AG labels, dependency
  `backfillRows`).
- macOS `.sql` association: a launcher `goSSMS.app`
  (`CFBundleDocumentTypes`, `UTImportedTypeDeclarations`), a Homebrew Cask,
  Developer ID signing and notarization.

## Table/Schema summary: Form trial

Under user evaluation, not accepted live with data. Focused rows have no
clipboard dispatch or full-value viewer (Form's 300-character preview only).
Never copy a neighboring grid on its behalf. Review before extending tuikit.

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

## Blocked on go-mssqldb (v1.12.0 is the latest release)

- CLR user-defined type columns other than hierarchyid/geometry/geography panic
  in `ColumnTypeLength`; `gosmo.ColumnTypes` recovers it as `ErrUnsupported`.
  Bump once microsoft/go-mssqldb#364 ships; keep the recover.
- Bulk load cannot send a character outside the database code page to a varchar
  column whose code page has it (`makeDecl` writes no COLLATE); gosmo refuses it
  by name. Needs an upstream PR.
- An emoji split by a FOR JSON/XML chunk break becomes two U+FFFD in Show Value
  (each row's UTF-16 is decoded alone). Needs the rows' raw bytes.
