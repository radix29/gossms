# DataGrid refactoring plan

## 1. Status, scope and source baseline

**Status: DG01, DG02, DG04, DG05 and DG06 accepted; DG07 Log/XE composition accepted;
DG08 bounded hierarchy projection accepted; DG03 deferred locally.**

This document records the remaining reusable grid behavior in goSSMS and its
proposed ownership in tuikit. It does not propose a replacement DataGrid.
The goal is to remove application-owned widget mechanisms, not application
data adapters, SQL behavior or a few short helper functions.

Original audit baseline, inspected on 2026-12-16:

| Repository | Revision | Relevant module resolution |
|---|---|---|
| goSSMS | `29c93a9d` | `github.com/radix29/tuikit v0.2.2 => ../tuikit` |
| tuikit | `7ebef1f` | The sibling development checkout supplies the actual API |

Paths without a repository prefix are relative to goSSMS. A pointer prefixed
with `tuikit:` is relative to that repository. Source pointers use file paths
plus function/type names, not line offsets. Resolve those symbols in the current
checkout before editing; other contributors may move their implementations.

The audit included production constructors, shared factories and related input,
draw, refresh, sorting and clipboard code. It excluded test constructors from
the inventory counts. Existing tests were inspected as regression starting points.

Sections 2-16 preserve the original audit, proposals and illustrative contracts,
with DG02 implementation and verification in section 6 and DG04 in section 8.
Section 17 records the DG01 implementation and offline verification; section
18 records live acceptance and subsequent integration. Section 19 records DG05;
section 20 records DG06, the Log/XE DG07 batch and the bounded DG08 decision.
The original analysis
included seven offline public-API characterization checks, listed in section 15.

## 2. Ownership rules

Tuikit owns reusable presentation and interaction mechanisms:

- Grid selection, navigation, scrolling, widths and hit testing.
- Sort requests, indicators, standard menus and accepted permutation installation.
- Source-to-display row mapping and generic refresh-state restoration.
- Native widget cancellation and widget-specific clipboard resolution.
- Child geometry, focus and input routing after a real composition adopts them.

goSSMS keeps application data and policy:

- SQL execution, catalog reads, permissions and connection ownership.
- Typed object identities, SQL comparisons and the meaning of a row action.
- Request generations, stale-result rejection, caches and refresh scheduling.
- Pending edits, validation, Apply/Revert semantics and persistence.
- Export snapshots and application XML, JSON, SQL and picture panels.

DataGrid must not learn about publications, sessions, query IDs, plan operators
or XE aggregates. The host supplies stable identities, data and handlers.

An extraction is complete only when the old host algorithm disappears.
Moving a router behind a callback or renaming a host does not transfer ownership.
Do not retain parallel focus, active-child or gesture state after migration.

## 3. Inventory and adopter families

### 3.1 Static construction sites

The production scan covered `internal` and `cmd`.

| Construction | Sites |
|---|---:|
| `controls.NewDataGrid` | 79 |
| `propsheet.NewGridRow` | 79 |
| `propsheet.NewToggleGrid` | 21 |
| `propsheet.NewCellToggleGrid` | 6 |
| `propsheet.NewListEditor` | 4 |
| `controls.NewGridTabs` | 1 |

These are source sites, not runtime object counts. A GridRow wraps an existing
grid, and GridTabs or a shared factory can construct multiple runtime children.
Do not add these counts together as independent grid instances.

The scan identified 124 candidate files. That includes indirect adopters,
companion files and incidental mentions, not 124 independent DataGrid hosts.

### 3.2 Runtime families

| Family | Main files and symbols | Assessment |
|---|---|---|
| Object Explorer Details | `internal\tui\detail_browser.go`; `internal\tui\detail_browser_sort.go`, `DetailBrowser.showRows` | Native view, sorting and source-row mapping already adopted |
| User/Login/Role Details | `internal\tui\detail_browser_principal.go`, `newPrincipalDetailPane`; `tuikit: controls\grid_tabs.go`, `GridTabs` | Real persistent DataGrid children already hosted by GridTabs |
| Query Results | `internal\tui\query_panel_sort.go`, `showResultSet`, `setResultSort`, `applyResultSort`; `internal\tui\query_panel_tabs.go` | Native sort integration already adopted; typed comparison and async policy remain application-owned |
| Activity Monitor Sessions/Block | `internal\tui\activity_monitor_proctab.go`, `amProcTab.newGrid`, `applyResult`; `internal\tui\activity_monitor_block.go` | Native grid and page hosting already adopted; Block is a passive hierarchy display |
| Query Store | `internal\tui\query_store_panel.go`, `newQSGrid`; `internal\tui\query_store_panel_input.go`; `internal\tui\query_store_panel_load.go`, `applyResult` | Reusable multi-child composition remains; report semantics and dependent reads stay local |
| Replication Monitor | `internal\tui\replication_monitor_panel.go`; `internal\tui\replication_monitor_panel_load.go`; `internal\tui\replication_monitor_panel_input.go` | Strong existing-API adopter for keyed refresh; later multi-grid composition candidate |
| Always On Dashboard | `internal\tui\ag_dashboard.go`, `setRows`, `HandleKey`, `HandleMouse`; `internal\tui\ag_dashboard_draw.go` | Composition candidate; metrics, polling and deferred readings remain application policy |
| Log Viewer | `internal\tui\viewer_panel.go`; `internal\tui\log_viewer_input.go`; `internal\tui\log_viewer_rows.go` | Existing selection callback reuse and later grid/detail composition |
| Extended Events Viewer | `internal\tui\xevent_viewer_rows.go`; `internal\tui\xevent_viewer_group.go`; `internal\tui\xevent_viewer_input.go` | Shared selection/composition opportunities; mutable refresh and hierarchy need a separate contract |
| Plan Summary | `internal\tui\planview\summary.go`, `initSummary`, `refreshSummary`; `internal\tui\planview\planview_input.go`, `releaseSummaryMouse` | Concrete cancellation and prepared-refresh API gaps |
| Plan Compare | `internal\tui\plan_compare_panel.go`, `NewPlanComparePanel`, `compare`, `HandleKey`, `HandleMouse` | Multi-grid composition candidate; plan comparison stays application-owned |
| Properties and creation dialogs | GridRow/ToggleGrid/ListEditor callers; `internal\tui\prop_grid_helpers.go`; `internal\tui\securables_matrix.go` | Most leaf mechanics already shared; ordered-list command flow remains |
| Application clipboard | `internal\tui\clipboard.go`, `App.copySelection`; `internal\tui\planview\planview_clipboard.go` | Application still interprets grid-specific clipboard selection |

Shared factories matter when tracing adopters:

- `newViewerPanel` constructs the Log/XE grid and splitter shell.
- `newQSGrid` supplies grids to Query Store, Replication Monitor and Plan Compare.
- `indexKeyColumnGrid` supplies the common read-only index/key column grid.
- GridTabs constructs principal-page grids internally.

## 4. Existing tuikit capabilities: reuse, do not rebuild

| Capability | Current source pointer |
|---|---|
| RowSource and optional NULL/decorative interfaces | `tuikit: controls\datagrid.go` |
| Native view and stable row-key refresh | `tuikit: controls\datagrid_view.go`, `DataGrid.SetView` |
| Display-to-source mapping | `tuikit: controls\datagrid_view.go`, `DataGrid.SourceRow` |
| Fresh prepared-order installation | `tuikit: controls\datagrid_view.go`, `DataGrid.SetSortedView` |
| Accepted custom permutation | `tuikit: controls\datagrid_view.go`, `DataGrid.ApplySort` |
| Pending versus applied sort state | `tuikit: controls\datagrid_view.go`, `DataGrid.SetPendingSort` |
| Native sort toggling and menu entries | `tuikit: controls\datagrid_view.go`, `SortByColumn`; `SortMenuItems` |
| Column-key-aware preserving refresh | `tuikit: controls\datagrid.go`, `SetSourcePreservingViewKeyed`; `SetSourceKeepingSelectionKeyed` |
| Streaming front eviction | `tuikit: controls\datagrid_selection.go`, `DropLeadingRows` |
| Cell/block/marked-row copy text | `tuikit: controls\datagrid_overlay.go`, `SelectedCellsText` |
| Grid/detail commit and show binding | `tuikit: propsheet\griddetail.go`, `BindGridDetail` |
| Item editor composition | `tuikit: propsheet\listeditor.go`, `ListEditorSpec`; `NewListEditor` |
| Persistent tabbed grids | `tuikit: controls\grid_tabs.go`, `NewGridTabs` |

`SetView` preserves keyed cursor identity only when its preserving conditions
hold, including matching column headers. Its row keys describe source rows,
not the displayed permutation.

The keyed-column setters support independent column identities. `GridData`
does not currently expose that independent column-key contract.

`SetSortedView` intentionally resets cursor, scroll and widths.
`ApplySort` preserves the current view while installing an accepted permutation.
Neither alone supplies a prepared-order preserving source refresh.

## 5. DG01: explicit DataGrid gesture cancellation

**Priority: high. Classification: extend the existing control.**

### Baseline mechanism and current owners

| Source | Symbol or behavior |
|---|---|
| `internal\tui\planview\planview_input.go` | `PlanView.releaseSummaryMouse`: originally synthetic release; now native child cancellation plus `TabGroup.CancelPageInput` for outer capture |
| `internal\tui\planview\planview_input.go` | `PlanView.releaseHeldMouse` cancels native Summary input while retaining the merged TabGroup/operator-page routing |
| `internal\tui\planview\planview_input.go` | `PlanView.retireInput` retires multiple child interactions |
| `tuikit: core\control.go` | Existing `DragCanceller` interface |
| `tuikit: controls\datagrid_input.go` | DataGrid selection, resize, scrollbar and parent-row gesture state |
| `tuikit: controls\datagrid_overlay.go` | `DismissOverlay` closes overlays; it does not cancel captured gestures |
| `tuikit: propsheet\gridrow.go` | GridRow currently forwards grid input and overlays |

At the original audit baseline, DataGrid did not implement `core.DragCanceller`.
DG01 adds that capability and removes direct synthetic Summary cancellation.

### Implemented boundary

`DataGrid.CancelMouseDrag` implements the existing interface.
This method was unavailable at the audit baseline; DG01 now implements it.
See section 17 for the completed ownership transfer and verification.

The control owns cancellation of its selection drag, resize, scrollbar and
other internal mouse state. Preserve the cursor, selection, scroll and widths.
Do not implement cancellation by resetting the source.

GridRow and child containers can then use the native capability where needed.
Do not add forwarding methods without migrating a real cancellation path.

The outer host still owns its captured child and discards continued held input.
An off-screen hover-leave notification and a real physical release remain
different operations. Do not remove every `ReleaseNowhere` call.

### Required characterization and acceptance

- Cancel selection, row-number selection, resize and both scrollbar drags.
- Preserve cell cursor, block selection, Ctrl-click marks, scroll and widths.
- Test cancellation inside a callback and outside mouse dispatch separately.
- Accept the first fresh press after detachment without the old release.
- Prevent held input from transferring to replacement content.
- Specify overlay cancellation separately from gesture cancellation.

Start with `tuikit: controls\datagrid_gesture_test.go` and
`internal\tui\planview\summary_overlay_mouse_test.go`.

## 6. DG02: native grid clipboard integration

**Priority: high. Classification: additive integration contract.**

### Current implementation

| Source | Symbol or behavior |
|---|---|
| `internal\tui\clipboard.go` | `App.activeClipboardTarget` selects the application target |
| `internal\tui\clipboard.go` | `gridClipboardTarget` handles a nil grid interface |
| `internal\tui\clipboard.go` | `App.copySelection` special-cases `*controls.DataGrid` |
| `tuikit: controls\datagrid_overlay.go` | `SelectedCellsText` serializes selected cells and rows |
| `tuikit: controls\datagrid_overlay.go` | `HasSelection` describes the value viewer |
| `tuikit: controls\datagrid_overlay.go` | `SelectedText` reads the value viewer |
| `tuikit: controls\datagrid_overlay.go` | `CanCopy` describes the value viewer |
| `tuikit: propsheet\gridrow.go` | `GridRow.CopyText` and subsequent clipboard forwarding |
| `internal\tui\planview\planview_clipboard.go` | Summary grid clipboard behavior within PlanView |

The application knows that a grid can have copyable cells while its ordinary
clipboard interface reports no selection. It chooses the cell/block fallback.
This is widget-specific knowledge in the application dispatcher.

### Proposed boundary

Give DataGrid an additive clipboard capability or adapter that resolves its own
cell/block and value-viewer behavior. Select the exact API during implementation.
Do not silently redefine existing methods that other library users consume.

The application keeps target selection, OS clipboard access, OSC52 fallback,
asynchronous delivery and status acknowledgements.

Preserve GridRow behavior and popup priority. An empty grid, an empty cell,
a NULL cell and an open viewer without selected text are distinct cases.
Protected text elsewhere must not lose its existing refusal semantics.

### Acceptance

- Copy one cell, a rectangle and discontiguous Ctrl-click rows.
- Copy displayed sorted rows without losing source mapping.
- Characterize empty cells, NULL values and an empty grid separately.
- Characterize the open viewer with and without a text selection.
- Preserve read-only Cut/Paste behavior.
- Remove the application DataGrid type branch only after equivalent behavior exists.

Start with `internal\tui\clipboard_menu_test.go`,
`internal\tui\planview\summary_overlay_test.go` and
`tuikit: controls\datagrid_tooltip_test.go`.

### Implemented DG02: native copy capability

The actual development checkout is `C:\GitHubProjects\tuikit-2`, resolved by
goSSMS's `go.work`. The original source pointers above remain historical.

| Screen or mechanism | Library owner | Removed host logic | Retained policy and behavior |
|---|---|---|---|
| Query Results and App-resolved grid targets | DataGrid implements `core.ClipboardCopySource`; `core.ClipboardCopyText` resolves Copy | `App.copySelection` no longer recognizes DataGrid or chooses cell fallback | Active target, native/OSC52 delivery, async dispatcher and status |
| Plan Summary | The same native resolver | PlanView's DataGrid-specific `SelectedText` branch | Focused-child selection and read-only operator data |
| Edit Copy and shared text menus | `core.ClipboardCanCopy` and native `CanClipboardCopy` | Selection-only Copy enablement | Empty-grid refusal, protected text and existing Cut/Paste gates |
| GridRow/PropertySheet | Existing row and viewer contracts, unchanged | None | Row/cell fallback and explicit viewer selection retain their previous behavior |

`ClipboardCopyText() (string, bool)` distinguishes an allowed empty value from
refusal. `CanClipboardCopy()` checks menu availability without serializing
rows. Existing DataGrid `HasSelection`, `SelectedText` and `CanCopy` remain
viewer-only. An unselected viewer retains App's existing cell fallback;
PlanView now delegates to that same rule instead of keeping a divergent branch.

Both full uncached module suites, builds, vet and staticcheck pass; goSSMS
deadcode and whitespace checks pass. Focused tests cover cells, rectangles,
discontiguous marks, sorted display order, empty/NULL values, viewer selection,
GridRow, read-only editing and protected-text refusal.
Four behavioral mutations fail their targeted regressions.
The exact production binary passes nineteen SqlServer/master UI steps,
including populated/empty/NULL Copy menu availability and viewer selection.
Payload delivery is asserted in populated App tests with an intercepted native
writer. The production UI check does not alter or claim to verify the shared
OS clipboard. Original configuration and isolated-process cleanup are verified.
DG01 and the other agent's separate `tuikit` checkout are outside this slice.

## 7. DG03: Replication Monitor keyed refresh

**Priority: high. Classification: reuse existing `SetView` and `RowKey`.**

### Current implementation

All three paths below live in
`internal\tui\replication_monitor_panel_load.go`.

| Pointer | Current work |
|---|---|
| `ReplicationMonitorPanel.applySnapshot` | Captures the publication key, replaces rows, scans for the old publication and restores selection |
| `ReplicationMonitorPanel.showAgents` | Captures the agent key, rebuilds rows and scans for the selected agent |
| `ReplicationMonitorPanel.applySessions` | Captures session start time, rebuilds rows and searches for the same session |
| `ReplicationMonitorPanel.selectedPubKey` | Application publication identity |
| `ReplicationMonitorPanel.selectedAgentKey` | Application agent identity |
| `ReplicationMonitorPanel.selectedSession` | Selected session data |

The cursor search is generic presentation work. The meaning of each key and the
decision to retain dependent panes are application policy.

### Proposed migration

Bind accepted immutable row snapshots through `DataGrid.SetView`.
Supply a comparable `RowKey` derived from the typed publication, agent or
session identity. Let the grid restore its cursor instead of repeating scans.

The key closure must retain the installed snapshot. A closure reading
`p.snap` or `p.sessions` after replacement cannot identify the old selected row.
Do not mutate the old key binding before the grid captures its cursor key.

Session identity currently uses `time.Time.Equal`. Preserve instant equality
with a canonical key; raw `time.Time` structural equality is not equivalent
for every location or monotonic representation.

### Behavior that stays in goSSMS

- `wantPub` and the explicitly requested initial publication.
- Note/error transitions and removal of the note's wide column override.
- Resetting a missing session to row zero where currently required.
- Whether a changed parent invalidates agents, sessions or actions.
- Async request ownership and stale-completion rejection.
- Server/report ordering; this migration does not enable text sorting.

`SetView` falls back to its retained/clamped position when a key disappears.
The host must still enforce a different domain fallback when required.
It can compare old and new selected identities to calculate dependent `keep`.

Use preserving refresh for the same parent only. In `showAgents` and
`applySessions`, `keep=false` currently resets cursor, scroll and widths.
Retain that reset boundary instead of always calling `SetView`.

### Acceptance

Cover reorder, deletion, duplicate labels, initial selection, note/error recovery,
widths, scroll and dependent reads. Include replacement during captured input.

Starting tests in `internal\tui\replication_monitor_panel_test.go`:

- `TestReplicationMonitorKeepsThePublicationAcrossARefresh`
- `TestReplicationMonitorNoteWidthDoesNotOutliveTheNote`
- `TestReplicationMonitorTickWaitsForAnOpenPopup`
- `TestReplicationMonitorCloseDropsQueuedRefresh`

## 8. DG04: prepared-order preserving refresh

**Priority: high. Classification: extend existing DataGrid view operations.**

### Current implementation

| Source | Symbol |
|---|---|
| `internal\tui\planview\summary.go` | `summarySource.data` supplies source rows and stable operator keys |
| `internal\tui\planview\summary.go` | `PlanView.initSummary` binds custom sorting |
| `internal\tui\planview\summary.go` | `PlanView.refreshSummary` installs a fresh or preserved snapshot |
| `tuikit: controls\datagrid_view.go` | `DataGrid.SetView` |
| `tuikit: controls\datagrid_view.go` | `DataGrid.SetSortedView` |
| `tuikit: controls\datagrid_view.go` | `DataGrid.ApplySort` |

The preserving Summary path currently performs this sequence:

```text
remember the applied sort
clear that sort on the old binding
install the new snapshot through SetView
resolve the retained column or the Summary fallback
install the host-computed permutation through ApplySort
```

Clearing the sort on the old binding is significant. `SetView` otherwise applies
native text comparison during refresh, even when `OnSortRequest` is configured.
That callback delegates user requests, not this internal refresh comparison.

`SetSortedView` avoids text comparison but intentionally resets the view.
The host combines multiple operations because no preserving prepared refresh
currently provides both properties.

### Proposed boundary

Add a preserving prepared-order operation to the existing DataGrid API.
Its final name is not specified here.

The operation captures old cursor identity, accepts the new source and prepared
permutation, and restores the supported view state without text comparison.
Preserve the current public defaults of `SetView` and `SetSortedView`.

PlanView keeps the typed comparator, accepted live sample, source generation,
statement identity and fallback when a metric column disappears.
Do not move showplan types or counter interpretation into tuikit.

Specify block/marked-selection behavior explicitly. Preserving a cursor does
not justify retaining old row-index selections across a changed source.

### Acceptance

Verify stable keyed selection, widths, scroll, reordered rows, missing metrics,
source decorations and exact integers above `2^53`. Confirm that no intermediate
native text sort runs.

Starting tests:

- `internal\tui\planview\summary_page_test.go`,
  `TestSummaryPageNativeSortPreservesInt64AndMissingLast`
- `internal\tui\planview\summary_page_test.go`,
  `TestSummaryPageSnapshotRefreshFreezesCountersAndPreservesKey`
- `tuikit: controls\datagrid_view_test.go`, `TestDataGridPreparedViewResetsAndRestoresPendingSort`
- `tuikit: controls\datagrid_view_test.go`,
  `TestDataGridDeferredSortKeepsTheAppliedViewUntilCompletion`

### Implemented DG04 and acceptance

`DataGrid.SetSortedViewPreservingView` now shares the existing view installer
with `SetView` and `SetSortedView`. The existing public setters retain their
defaults; the new operation installs the supplied order without text comparison.
Matching headers and a native binding preserve the keyed cursor, widths and
scroll. Missing keys retain the clamped cursor index; changed headers or retired
bindings reset the view. Nil rows become an empty source, and nil permutation
means source order. Blocks/marks collapse, pending sorts and overlays retire,
and the source-change callback runs once before replacement without sort
notifications. Source decorations and borrowed rows remain intact.

`PlanView.refreshSummary` replaces its SetSort/SetView/ApplySort sequence with
one prepared installation. Typed comparisons, exact integers above `2^53`,
missing-last values, missing-column fallback, frozen counter samples and
generation/statement/live compatibility remain application policy.

Native regressions cover sorted key mapping, missing keys, unkeyed refresh,
widths/scroll, selection collapse, retired/empty sources, decoration, pending
sort retirement and one width-sampling pass without text sorting. Summary
regressions cover one replacement, moved operator identity, exact live counters
and fallback. The one-replacement regression fails on the previous host code.
Three compiled behavioral mutations are rejected. Both full module suites,
builds, vet and staticcheck pass; goSSMS deadcode also passes.

The exact production binary and recorded Live PlanView replay pass 27 bounded
offline stages, including actual Refresh Snapshot, preserved operator/dragged
width, frozen counters, sorting, menus/viewer and shrink/grow. Configuration is
isolated and cleaned up; no SQL connection or shared clipboard write occurs.
This is offline production/replay acceptance, not a new live SQL Server run.

Subsequent verification on the selected `SqlServer`/`master` target passes
54 production-check stages on the same rebuilt executable. Running Live
coverage includes frozen snapshots, new accepted counter samples, typed sorting,
retained operator/dragged width/visible scroll, and collapse of old blocks and
Ctrl marks. A shorter bounded query completes naturally and verifies the final
Actual Summary, fresh widths, native menus/viewer, tiny-size recovery and the
expected database/result. Completed stages are reused only with an identical
executable hash; failed harness attempts remain separate.

Fresh full uncached suites, builds, vet and staticcheck pass in both modules;
goSSMS deadcode also passes. The CGO-enabled race command is attempted but
blocked by missing `gcc`, not accepted. All live SQL is read-only and bounded
with MAXDOP 1. No helper installation or clipboard write occurs. Original
config/key hashes remain unchanged and private processes/configs are removed.

## 9. DG05: use selection callbacks for Log/XE details

**Priority: medium. Classification: existing API, with modifier characterization.**

Implemented and accepted in section 19. The following preserves the original audit.

### Original implementation

| Source | Symbol or range |
|---|---|
| `internal\tui\log_viewer_input.go` | `LogViewer.HandleKey` compares the selected row before and after grid input |
| `internal\tui\log_viewer_input.go` | `LogViewer.HandleMouse` repeats the comparison |
| `internal\tui\xevent_viewer_input.go` | `XEventViewer.HandleKey` repeats the same details-scroll reset pattern |
| `internal\tui\xevent_viewer_input.go` | `XEventViewer.HandleMouse` combines details reset and group-click handling |
| `tuikit: controls\datagrid_input.go` | Native `OnSelectRow` dispatch for keyboard, press and selection drag |

Use the existing `OnSelectRow` notification for details updates instead of
observing the grid around separate key and mouse calls.
The details pane's scroll-reset action remains a host callback.

### Important exceptions

Programmatic selection setters do not emit user callbacks. Keep deliberate
details resets during filter, source and other programmatic changes.

XE's `clickGroup` uses the row selected before the click to distinguish first
selection from activation. Do not delete that old-row comparison as duplicate
details notification code.

At this baseline, Ctrl-click marking invokes `OnSelectRow` even when the cursor
row stays unchanged. See `tuikit: controls\datagrid_input.go`,
`DataGrid.press` and `DataGrid.rowHeaderPress`.
Do not assume every callback means a new record.
Preserve or explicitly align the same-record details-scroll behavior.

Log Viewer's current `routeDrag` forwards held grid input without the outer
row comparison. Moving details updates into `OnSelectRow` also resets details
when selection moves during that drag. Record this as intentional alignment,
not strict behavior parity.

### Acceptance

Cover keyboard movement, ordinary press, held selection drag, modifiers and
same-row marking. Verify that row selection cannot reset itself through redraw.
Keep group glyph activation and second-click behavior unchanged.

Start with `internal\tui\log_viewer_test.go`,
`internal\tui\xevent_viewer_test.go` and
`internal\tui\xevent_viewer_extras_test.go`.

## 10. DG06: ordered grid-list editing

**Priority: medium. Classification: extend existing propsheet composition.**

### Concrete repeated adopters

| Source | Function | Repeated mechanism |
|---|---|---|
| `internal\tui\new_statistics_dialog.go` | `orderedColumnRows` | Move bounds, swap, reload, cursor restoration and buttons |
| `internal\tui\new_index_pages.go` | `NewIndexDialog.keyColumnRows` | Commit detail settings, move the chosen column and reselect it |
| `internal\tui\agent_job_props_steps.go` | `pageJobSteps`, local `moveSelected` | Commit, move through visible pending edits, redraw and restore selection |
| `internal\tui\database_mail_props_profiles.go` | `mailProfileAccountRows`, local `moveAccount` | Move an account in failover order and refresh both lists |
| `tuikit: propsheet\listeditor.go` | `ListEditorSpec`, `ListEditor` | Existing item-editor flow, currently without Move operations |
| `tuikit: propsheet\griddetail.go` | `BindGridDetail` | Existing commit/show/redraw sequence |

### Proposed boundary

Extend ListEditor or its existing grid/detail mechanism to own reusable move
command boundaries, commit-before-move, redraw/reselection and button flow.
Do not make DataGrid mutate arbitrary application models.

The host supplies the typed reorder operation and retains the SQL meaning of
order. Statistics leading columns, index key order, job step order and mail
failover order are different application concepts.

Pending removals require a visible-to-model mapping. Preserve Job Steps'
`edits.Swap` behavior instead of swapping an unrelated presentation slice.

### Do not force unlike Add flows together

Current ListEditor assumes a name-field Add flow and commits before Add.
Some adopters use dropdown choices or intentionally reuse a field as the seed
for a new item without committing it into the old item.

Job Steps and Extended Properties contain explicit explanations for that
distinction. A move-flow extraction must not overwrite those policies.
Do not expand this slice into a universal CRUD framework.

### Acceptance

Cover empty, first and last positions; commit before moving; selection following
the moved item; pending removals; Revert; width retention and focus continuity.
Keep domain validation and dirty-state calculation in the host.

Start with `tuikit: propsheet\listeditor_test.go` and
`tuikit: propsheet\griddetail_test.go`, including
`TestBindGridDetailCommitsBeforeShowingTheNewRow` and
`TestListEditorRevertDoesNotCommitTheDetail`.

## 11. DG07: real grid/detail and multi-grid composition

**Priority: later. Classification: composition above DataGrid, not inside it.**

### Existing composition code

| Source | Symbols or responsibilities |
|---|---|
| `internal\tui\viewer_panel.go` | `viewerPanel`, shared Log/XE shell |
| `internal\tui\viewer_panel.go` | `setShellBounds` reserves toolbar space |
| `internal\tui\viewer_panel.go` | `layoutChildren` places the grid and details pane |
| `internal\tui\viewer_panel.go` | `scrollDetailLines` clamps details scrolling |
| `internal\tui\log_viewer_input.go` | `HandleKey`, `HandleMouse`, `routeDrag`, filter/grid focus |
| `internal\tui\xevent_viewer_input.go` | `HandleKey`, `HandleMouse`, `routeDrag`, details input |
| `internal\tui\query_store_panel_input.go` | Report/plans focus, splitters, overlays and captured-child routing |
| `internal\tui\replication_monitor_panel_input.go` | Four-grid traversal, splitters and original gesture owner |
| `internal\tui\plan_compare_panel.go` | `HandleKey`, `HandleMouse`, `overlayGrid`, two-grid focus |
| `internal\tui\ag_dashboard.go` | `HandleKey`, `HandleMouse`, `overlayGrid`, visible-grid focus |
| `internal\tui\ag_dashboard_draw.go` | `SetBounds`, grid section geometry and tiny-height policy |

### Proposed boundary

A generic composition hosts actual persistent controls. It owns selected child
geometry, drawing, splitter dispatch, visible-child focus, overlay priority and
gesture delivery to the child that received the original press.

Start by characterizing Log/XE's common grid/detail shape. Treat multi-grid
reports as a separate adopter batch with their own minimum-size policies.
Do not hide incompatible layouts in one large configuration tree.

Use existing controls, splitters and core interfaces. Respect tuikit's package
graph. Do not introduce a `layout -> controls` dependency or place panel
splitters, toolbars and report focus state inside DataGrid.

A composition that calls the old host renderer/router through callbacks fails
the ownership goal. Its adoption must remove the corresponding host mechanics.

### Application behavior that stays outside

- Log filter semantics and full details text.
- XE feed, pause, overlay catch-up and group interpretation.
- Query Store drill-down and dependent plan/chart reads.
- Replication Monitor parent/child loading.
- AG health calculations, polling, peer connections and deferred readings.
- Global shortcuts, resource cleanup and connection lifetime.

`core.OpenOverlay` is already reused in some hosts. Replacing another short
overlay loop with a helper is not the larger composition extraction.

### Acceptance

Verify focus entry/exit, modifiers, boundary keys, tiny layouts, splitter state,
overlays outside child bounds, clipboard resolution and held drags across
regions. Constructors, Draw and resize must not start SQL reads.

## 12. DG08: XE hierarchy and mutable-source refresh

**Priority: conditional. Not approved as a mandatory new component.**

### Current source

| Source | Symbols |
|---|---|
| `internal\tui\xevent_viewer_group.go` | `regroup` |
| `internal\tui\xevent_viewer_group.go` | `rebuildDisplay` |
| `internal\tui\xevent_viewer_group.go` | `selectionAnchor` |
| `internal\tui\xevent_viewer_group.go` | `restoreSelection`, with visible-ancestor fallback |
| `internal\tui\xevent_viewer_group.go` | `groupPath`, `setExpanded`, `expandAll` |
| `internal\tui\xevent_viewer_input.go` | `handleGroupKey` |
| `internal\tui\xevent_viewer_input.go` | `clickGroup`, including glyph hit geometry |
| `internal\tui\xevent_viewer_rows.go` | `columnKeys` |
| `internal\tui\xevent_viewer_rows.go` | `rebuild` |
| `internal\tui\xevent_viewer_rows.go` | `followTail` |
| `internal\tui\xevent_viewer_rows.go` | `trimShown` |

### Why a direct SetView replacement fails

XE combines independently keyed columns, mutable growing rows, grouping,
eviction, marked/block selection and follow-tail policy.

`SetView` captures the old selected key from the old binding during the call.
Replacing a mutable binding first loses the old identity before capture.
Its matching-header condition also differs from XE's changing column set.

A selected event inside a newly collapsed group needs its nearest visible
ancestor, not just its former row index. Generic keyed refresh alone does not
provide that hierarchy fallback.

The existing keyed-column setters already preserve widths and column cursor
identity. `DropLeadingRows` already shifts cursor, scroll and selection during
front eviction. Preserve these capabilities instead of rebuilding them.

### Conditional extraction boundary

A justified hierarchy projection can own opaque node identities, visible-row
projection, expanded IDs, glyph/key activation and visible-ancestor fallback.
It must keep the existing DataGrid as the actual grid.

XE retains grouping, aggregation, event IDs, filtering, bookmarks, feed lifetime
and follow-tail eligibility. RowGroup rendering remains a DataGrid capability.

Activity Monitor Block and Plan Compare display passive indentation.
They do not supply a second interactive expansion adopter.
Do not manufacture reuse by assigning them behavior they do not have.

### Acceptance before implementation approval

Establish a concrete generic contract and useful adopter scope first.
Cover collapse fallback, duplicate labels, renamed/hidden columns, append,
eviction, selection preservation versus collapse and overlay-held catch-up.

Existing regression starting points:

- `internal\tui\xevent_viewer_test.go`, `TestXEventViewerTrimKeepsABlockSelectionOnItsEvents`
- `internal\tui\xevent_viewer_test.go`, `TestXEventViewerFilterCollapsesABlockOntoTheCursorsEvent`
- `internal\tui\xevent_viewer_test.go`, `TestXEventViewerRenamedActionKeepsItsWidth`
- `internal\tui\xevent_viewer_extras_test.go`, `TestXEventGroupedLiveUpdateKeepsTheSelectedEvent`
- `internal\tui\xevent_viewer_extras_test.go`, `TestXEventViewerGroupedBatchWaitsForAnOpenOverlay`

## 13. Work that must not become another refactoring project

### Already transferred

Details already uses `SetView`, `RowKey`, native sorting and `SourceRow`.
Query Results already uses prepared views, native sort requests, pending order
and accepted permutations. Principal Details already hosts real GridTabs children.
Do not repeat those migrations under a new presenter or host name.

Keep Query Results' exact integer/decimal/time comparison, NULL ordering,
worker threshold, per-result caches and asynchronous acceptance in goSSMS.

### Legitimate adapters

`internal\tui\prop_grid_helpers.go` contains `redrawGrid` and `resetGrid`.
Both are short adapters over native grid methods.
Moving only their bodies does not justify another public component.

`autoAlignFormGrids` in the same file applies application classification policy
through native `Form.Grids` and `DataGrid.SetAutoAlign`.
Do not recreate numeric classification already supplied by tuikit.

AG Dashboard's `setRows` updates a borrowed source and calls native width
refresh. Mutable RowSource data is allowed; it is not evidence of a second grid.

Permissions, membership and securables pages supply data, edit state and domain
callbacks through existing GridRow, ToggleGrid and BindCellToggle mechanisms.
Do not move permission transitions or catalog Apply operations into tuikit.

### Raw values and structured viewers

Keep application classification and panel opening in
`internal\tui\cell_value.go`. Query Store and XE distinguish display text from
full SQL/XML values. Exports also have their own text contracts.

Native grid measurement/rendering already bounds its visible work.
Do not introduce a second preview subsystem or delete display adapters without
checking copy, full-value viewing, export and large-cell behavior.

### Minor existing-API cleanup

`internal\tui\log_viewer_rows.go` embeds a descending arrow in the Date headers.
`DataGrid.SetSortIndicator` can represent that presentation separately.
This is small cleanup, not a component extraction. Preserve raw export headers
and stable chronological ordering.

### Separate known issues

Read `docs\open-threads.md` before reporting either issue as new:

- Source Details' `hostedTabs` cancellation back-reference needs a distinguishing
  reproduction before removal or relocation.
- DataGrid's invisible header mouse target at height two is an existing library
  rendering/hit-test issue, not a reason for a goSSMS mouse workaround.

The XE RowGroup and structured-value decisions are recorded in
`docs\decisions.md`. This plan does not silently reverse them.

## 14. Implementation batches and completion checklist

The order below limits risk. It does not make independent existing-API migrations
depend on unrelated library changes.

| Batch | Scope | Actual prerequisite |
|---|---|---|
| A | DG01: native cancellation and its first real adopter | Characterize current gesture/lifetime behavior |
| B | DG02: native clipboard integration | Agree cell/viewer and empty-value contracts; independent of A |
| C | DG04: prepared preserving refresh and Plan Summary | Characterize existing prepared-sort and cursor behavior |
| D | DG03: Replication Monitor keyed refresh | Existing API is sufficient; immutable keys and fallback policy are required |
| E | DG05: Log/XE selection callbacks | Existing API is sufficient; characterize modifier notifications |
| F | DG06: ordered-list editing | Define a small extension to existing propsheet composition |
| G | DG07: real child composition | Stable child cancellation/clipboard contracts and one characterized layout |
| H | DG08: XE projection/mutable refresh | Explicit generic contract and justified usefulness; remains conditional |

- [x] Implement and accept DG01.
- [x] Implement and accept DG02.
- [x] Implement and accept DG04.
- [ ] Migrate and accept DG03 (deferred: no local replication target).
- [x] Migrate and accept DG05.
- [x] Implement the bounded DG06 ordered-list slice.
- [x] Characterize and migrate one complete DG07 composition.
- [x] Decide whether DG08 merits implementation; record the decision.

For each batch, record the old symbols removed, actual library owner, retained
application policy, intentional behavior changes and verification evidence.
Search all replacement paths and callers before declaring the batch complete.

Do not remove or narrow useful public tuikit capabilities because goSSMS does
not call them. Keep changes outside the selected batch separate.

## 15. Characterization and verification

### 15.1 Completed analysis checks

Seven offline public-API checks established these baseline properties:

| Check | Observed result |
|---|---|
| Immutable keyed binding, reordered rows | `SetView` restores the selected row by key |
| Mutable key closure replaced before refresh | The old selected identity is lost; direct XE substitution is invalid |
| Keyboard, press and held selection drag | `OnSelectRow` reports these paths; programmatic selection remains silent |
| Column key retained through a header rename/collision | Existing keyed setters preserve cursor column and dragged width |
| Prepared custom order followed by `SetView` | Native text comparison runs without calling `OnSortRequest` |
| Grid cell text versus clipboard interface | Cells are copyable through `SelectedCellsText` while viewer-only `HasSelection`/`CanCopy` remain false |
| `core.DragCanceller` assertion on DataGrid | The capability is absent at the baseline |

These are API characterization results, not acceptance of an implementation.
Same-row Ctrl-click notifications require the additional care described in DG05.

### 15.2 Required implementation verification

Follow `docs\testing.md` and each repository's `CLAUDE.md`.
Use existing targeted tests before broader checks.

| Area | Required outcome |
|---|---|
| Identity and refresh | Reorder, removal, duplicate labels and source replacement preserve the intended object, not its old index |
| Selection | Cursor, rectangle and marked rows follow their explicit preservation/collapse contracts |
| Sorting | Typed values, NULL/missing values, pending requests and applied/exported order stay distinct |
| Mouse lifetime | Original-owner capture survives pointer movement; replacement discards held input until release |
| Overlays | Menu/viewer input wins across child bounds; detached actions cannot affect replacement data |
| Layout and focus | Normal, narrow, tiny and restored sizes retain usable focus and consistent hit targets |
| Clipboard | Cell/block/row/viewer copy and empty/NULL cases retain their chosen contracts |
| Editable lists | Commit, reorder, pending removal, dirty state and Revert preserve the correct item |
| Application lifecycle | Loading, errors, partial data, retries, stale completions and inactive caches remain correct |
| Architecture | No SQL-aware controls, duplicate grids, parallel routing authority or forbidden dependency edges |

Run required builds, vet/staticcheck and applicable deadcode checks after runtime
changes. Run race checks for changes crossing goroutines, and report unavailable
tooling instead of marking that lane complete.

Drive the exact built application after UI changes. Verify populated content,
real input targets and clipboard behavior rather than labels or lack of panics.
Use focused mutations for important regression tests.

Live SQL requires an explicitly selected profile and database.
If verification needs blocking, follow the canonical workload procedure in
`docs\testing.md`; do not invent a replacement workload.
This document does not authorize or start a live workload.

Keep acceptance lanes separate: source analysis, offline tests, populated App
coverage, native startup and populated live verification are different evidence.

## 16. Illustrative implementation examples

These examples guide the next implementer. They do not prescribe exact API
names, package placement or implementation. Prefer a smaller existing mechanism
when it removes the same host responsibility. Sections 5-12 contain the source
pointers, retained policy and acceptance cases for each example.

**Existing** means available at the inspected baseline. **Proposed** means an
illustrative addition, not a shipped API or an approved final design.
Code fragments omit imports and unrelated branches. They are not complete patches.
Section 17 identifies additions implemented after that baseline.

### 16.1 DG01: replace the synthetic release with native cancellation

**Before: existing**, in `PlanView.releaseSummaryMouse`:

```go
v.summarySt.grid.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
```

**After: implemented in DG01**, using the existing `core.DragCanceller` contract:

```go
func (v *PlanView) releaseSummaryMouse() {
	v.tabs.CancelPageInput(int(TabSummary))
	v.summarySt.grid.CancelMouseDrag()
}
```

DataGrid now supplies `CancelMouseDrag`. Interface conformance can be checked as:

```go
var _ core.DragCanceller = (*DataGrid)(nil)
```

The method body belongs with DataGrid's gesture code, not in PlanView. Inspect
`gesture`, `parentPress`, `parentMousePress`, resize/toggle state and click pairing.
Do not blindly zero the whole grid or replace its source. Cancellation during a
callback needs special care because the current input handler can continue.
The native TabGroup retains outer capture/discard, as shown above.
This reflects the merged page-hosting implementation, not the retired
`PlanView.drag` router. `PlanView.releaseHeldMouse` also calls the native grid
cancellation method when retiring input across real child controls.

### 16.2 DG02: let the grid resolve its copy text

**Before: existing**, `App.copySelection` recognizes `*controls.DataGrid` and
selects its cell-copy fallback. A possible replacement is an additive method.

**Proposed library example**, preserving the current App-level copy preference:

```go
func (g *DataGrid) ClipboardCopyText() (string, bool) {
	if g.HasSelection() {
		text := g.SelectedText()
		return text, text != ""
	}
	if g.SelectedRowCount() == 0 {
		return "", false
	}
	return g.SelectedCellsText(), true
}
```

**Proposed caller fragment**, after the existing nil-target check:

```go
if source, ok := target.(interface {
	ClipboardCopyText() (string, bool)
}); ok {
	if text, copyable := source.ClipboardCopyText(); copyable {
		a.copyWithStatus(text)
	}
	return
}
```

Keep the existing selection/refusal path below this fragment for other targets.
The boolean distinguishes a copyable empty cell from no copy operation.
This variant retains cell fallback when the viewer has no selection.

A library adapter is also valid; the method name and anonymous capability are
not requirements. Keep existing viewer-only methods and GridRow contracts intact.
Check wrappers and menu enablement as well as Ctrl+C. Do not copy this fallback
into the generic password-field path or move OS clipboard writes into DataGrid.

### 16.3 DG03: bind publication identity instead of scanning for the cursor

**Before: existing**, the ordinary publication refresh searches after rebinding:

```go
if i := slices.IndexFunc(snap.pubs, func(x rmPub) bool {
	return x.key() == prev
}); i >= 0 {
	p.pubsGrid.SetSelectedRow(i)
}
```

**After: existing API**, a binding fragment for an accepted publication snapshot:

```go
pubs := snap.pubs
rows := make([][]string, len(pubs))
for i, pub := range pubs {
	rows[i] = pub.cells()
}
p.pubsGrid.SetView(controls.GridData{
	Columns: rmPubColumns,
	Rows:    controls.SliceRowSource(rows),
	RowKey:  func(i int) any { return pubs[i].key() },
})
```

Retain this immutable snapshot for the binding's lifetime. Do not change the key
closure to read `p.snap.pubs[i]`. Install keyed bindings on initial population
as well as refresh; the old binding must supply a key for restoration to work.
Omitted `Sortable` remains false, so report order stays application-owned.

This replaces cursor searching, not all of `applySnapshot`. Keep note/error
branches, `wantPub`, status updates and dependent-pane decisions. Compare selected
identities before and after the accepted update when calculating `keep`.
Apply the same pattern to agents and sessions only with their own key and
fallback policies. Do not mechanically reuse publication keys for those rows.

For agents/sessions, use `SetView(data)` when `keep=true`. When `keep=false`,
reset the view and install its keyed binding, for example with the existing
`SetSortedView(data, -1, false, nil)`. Moving the cursor to zero alone does not
reset the old parent's scroll and widths. Plain `SetData`/`SetError` retires the
native binding; do not assume keyed preservation across a note/error transition.

### 16.4 DG04: install a prepared refresh in one operation

**Before: existing**, the preserved Summary path combines these operations:

```go
grid.SetSort(controls.GridSort{})
grid.SetView(data)
grid.ApplySort(column, order.Descending, source.order(column, order.Descending))
```

**After: proposed**, an illustrative name is `SetSortedViewPreservingView`.
Its arguments mirror the existing `SetSortedView`; its preservation contract
follows `SetView`. A Plan Summary caller can then look like this:

```go
order := grid.Sort()
data := source.data()
column := slices.Index(data.Columns, order.Column)
if column < 0 {
	column, order.Descending = 0, true
}
v.summarySt.source = source
grid.SetSortedViewPreservingView(
	data, column, order.Descending, source.order(column, order.Descending),
)
```

Keep this inside the existing compatible-snapshot branch of `refreshSummary`.
The fresh-snapshot branch can keep `SetSortedView`. Summary's headers are unique;
do not generalize its `slices.Index` lookup to grids with duplicate/empty headers.

Inside tuikit, reuse the existing view machinery rather than call `SetView`
followed by another sort. Capture the old key through the old permutation first.
Install the new source with the supplied permutation, then restore supported
cursor/width/scroll state. Preserve source decorations and source-row mapping.
Never compare the new cells as text.

Use the existing matching-header preservation boundary unless another concrete
requirement justifies extending it. Define nil permutation, missing keys,
block/marked selections, source-change callbacks and pending-sort retirement.
The permutation remains borrowed and complete, as with `SetSortedView`.
The typed comparator and sample acceptance stay in PlanView.

### 16.5 DG05: wire one selection notification

**Before: existing**, Log Viewer observes selection around grid input:

```go
beforeRow := lv.grid.SelectedRow()
if !lv.grid.HandleKey(ev) {
	return false
}
if lv.grid.SelectedRow() != beforeRow {
	lv.detail.Scroll = 0
}
return true
```

**After: existing API**, install the callback once during setup:

```go
lv.grid.OnSelectRow = func(int) {
	lv.detail.Scroll = 0
}
```

The final grid-key delegation becomes `return lv.grid.HandleKey(ev)`.
Remove only the equivalent details-notification comparison from mouse dispatch.
Keep routing, focus changes and XE's separate group-activation comparison.
Preserve any existing callback behavior when wiring another handler.

This simple variant also resets details on same-row Ctrl-click notifications.
It adopts the held-drag details reset described in section 9 as well.
Accept the drag-reset alignment deliberately. For same-row Ctrl-clicks, accept
the extra reset or guard by record identity. Do not add a second selection
controller. Keep programmatic reset paths such as `applyFilter`,
because selection setters do not invoke `OnSelectRow`.

### 16.6 DG06: keep the model swap in the caller

Job Steps currently uses a plain grid and `BindGridDetail`, not ListEditor.
An additive helper beside that binding can supply the move command directly.
`BindGridMove` below is a **proposed** name and signature, not an existing API.

**Proposed caller fragment**, using the current Job Steps model and detail hooks:

```go
commit := func() { panel.read(current) }
propsheet.BindGridDetail(grid, cols, rowsFor, commit, syncFieldsFromSelection)
moveSelected := propsheet.BindGridMove(
	grid, cols, rowsFor, commit, syncFieldsFromSelection,
	func(from, to int) bool {
		vis := edits.Visible()
		edits.Swap(vis[from], vis[to])
		return true
	},
)
moveUpBtn := widgets.NewButton("Move Up", func() { moveSelected(-1) })
moveDownBtn := widgets.NewButton("Move Down", func() { moveSelected(1) })
```

The helper returns a delta command beside the existing selection binding.
It does not replace `OnSelectRow` or perform another initial detail load.
For a move, it commits details, checks current visible bounds, invokes the model
callback, redraws while retaining widths/scroll, selects the destination and
runs the supplied detail-show hook. Refusal must not falsely report a move or
change selection. Preserve caller-specific hints and change notifications.

Job Steps retains `edits.Swap` on visible items, not a raw presentation-slice swap.
Its New, Delete, Revert and validation paths stay outside this helper.
A `ListEditor.Move` can optionally reuse the same mechanism for compatible
editors. Do not migrate Job Steps wholesale or change its New flow for this sketch.
The target is the repeated move command, not a universal editor.

### 16.7 DG07: illustrate ownership without prescribing another framework

**Before: existing**, `viewerPanel.layoutChildren` computes grid/detail bounds,
while Log/XE input files route the splitter and grid. The intended composition
shape is:

```text
construct a composition with the persistent grid and details child
give the composition the body bounds below the application toolbar
let it place/draw the children and route their focus, overlays and gestures
keep filters, details content, reads and resource lifetime in the application
```

This is an ownership sketch, not a new Go API. It deliberately avoids naming
another container before one layout is characterized. `core.LinePane` is scroll
state and drawing support, not already a complete hosted details control.
Adapt that seam if needed; do not pretend the current pane implements a guessed
interface. A valid implementation removes the transferred host geometry/router,
rather than accepting callbacks into those same old methods.

### 16.8 DG08: preserve the old anchor before rebuilding

For conditional XE work, the useful guidance is operation order, not a mandatory
new hierarchy type:

```text
capture the selected event/group identity from the OLD visible projection
build the next projection from accepted events, groups and expansion state
resolve the same identity, or its nearest visible ancestor after collapse
install rows with stable column keys and the chosen selection contract
apply application follow-tail policy only when its eligibility holds
```

Start from `selectionAnchor`, `rebuildDisplay` and `restoreSelection` in section 12.
A direct keyed setter does not perform ancestor fallback. Do not mutate the old
binding before capturing its anchor, or invent an interactive second adopter.

### 16.9 Handoff boundary

Treat each example as a starting point for one small, verified slice.
The implementation can use different names or a simpler API if it transfers the
same responsibility and preserves the documented data/lifetime contracts.
Record any intentional alignment, remove the superseded host mechanism and use
the acceptance cases in its DG section. These examples do not mark any checkbox
complete or authorize implementation of the conditional slices.

## 17. Initial DG01 implementation record (before TabGroup integration)

The first iteration implements native mouse cancellation and migrates Plan
Summary. DG02-DG07 remain pending; DG08 remains conditional.

| Ownership | Implemented change |
|---|---|
| tuikit DataGrid | `CancelMouseDrag` releases grid gestures, press latches, click pairing and passive tooltip state without resetting cursor, selection, scroll or column widths. |
| Actual popup children | `ValueViewer.CancelMouseDrag` releases popup/editor capture; `ContextMenu.CancelMouseDrag` releases its press latch. Neither dismisses the overlay. |
| Callback dispatch | A cancellation generation prevents stale rearming, editable-cell activation or menu opening after a callback cancels input. |
| Plan Summary | Both `releaseSummaryMouse` and the Summary branch of `releaseHeldMouse` call the native method instead of synthesizing an off-screen release. |
| Retained application policy | PlanView still owns outer capture, discarding continued held input until physical release, overlay retirement and data/lifetime decisions. Ordinary release and hover-leave routing remain unchanged. |

Implementation baseline: goSSMS `b876fa77`, tuikit `a43c07a`, plus these working
changes. Before implementation, the local tuikit branch was fast-forwarded from
`7ebef1f` to the already published `a43c07a`: current goSSMS required its existing
ToolRow/Form APIs. No replacement directives or compatibility shims changed.

Verification:

- New cancellation tests cover cell/row selection, Ctrl marks, resize, both
  scrollbars, parent click pairing, callback cancellation and retained overlays.
  The Plan Summary regression covers refresh, hide/show, resize and fresh reuse.
- Four compiled mutations fail the intended behavioral assertions: stale
  rearming, stale activation, unreleased viewer and unreleased menu.
- Both modules pass `go test ./...`, `go vet ./...` and `staticcheck ./...`.
  tuikit also passes `go build ./...`; goSSMS passes `deadcode -test ./...` and
  production executable builds. Later callback cases pass focused tests and
  `staticcheck ./controls`.
- The rebuilt production executable passes 42 native offline UI stages using
  the local `actual_plan.sqlplan`: 12 populated operators, held-input rejection,
  90x22 and 40x10 resize, fresh selection, Show Value retirement and Tree/Summary
  switching. Styled-cell comparisons check selection stability, not text alone.
  The initial driver omitted right-button release; correcting that input stream
  passes on the same binary. Configuration contains zero SQL connections.

This is populated offline App acceptance, not live SQL acceptance. No goroutine
ownership changed. No commit, staging or push ran.

## 18. DG01 live acceptance and integration

Current bases are goSSMS `1e7edace` and tuikit `a43c07a`, plus local DG01 changes.
Both local `main` branches match their fetched `fork/main`. goSSMS adopted the
fork's existing upstream merge commit by fast-forward; local edits and staging
were preserved exactly. No new commit, rebase or push was created.

Incoming TabGroup ownership is retained. In
`internal\tui\planview\planview_input.go`, `PlanView.releaseHeldMouse` and
`PlanView.releaseSummaryMouse` cancel the real Summary DataGrid alongside
`TabGroup.CancelPageInput`; the retired `PlanView.drag` router is not restored.
Generic TabGroup/Form cancellation is unchanged. Its separate parent-row
pairing limitation is recorded in `docs\open-threads.md`.

The integrated code passes the full test, vet, staticcheck and build lanes in
both modules, plus goSSMS deadcode. The exact production executable passes
read-only graphical acceptance on `SqlServer`/`master`:

| Lane | Scenarios | Stages |
|---|---:|---:|
| Actual Plan, populated production App | 15 | 316 |
| Estimated Plan, populated production App | 13 | 266 |
| Native library harness using a live catalog snapshot, not production App | 16 | 272 |

Coverage includes held-input retirement and fresh reuse, selection/marks,
scrollbars, widths, sort/selection callbacks, statement/source replacement,
inner/outer page changes, narrow/tiny resize, menus and value viewers. The
library lane additionally covers callback-only contracts, parent-row pairing
and passive tooltip cleanup. Original profile/key hashes remain unchanged;
no SQL writes or helper installation ran.

The production reports are `dg01-live-actual-merged-stages.json` and
`dg01-live-estimated-merged-stages.json`; the separate library report is
`dg01-widget-matrix-result.json`. Production executable SHA256:
`086368949b7d7dbf0b05485d8fc60413fdd56a1249f94787962fae922866024e`.
These runs precede adopting the fork's existing merge commit; that fast-forward
does not change the integrated runtime sources. Source pointers throughout this
plan now use file/function/type anchors rather than drifting line numbers.

## 19. DG05: native Log/XE selection notifications

Implemented against goSSMS `4ec15201` and local tuikit `f846fc7`, resolved by
`github.com/radix29/tuikit v0.2.2 => ../tuikit`. No library API or source changes
were needed.

| Screen | Previous host mechanism | Native owner | Removed logic | Retained application policy |
|---|---|---|---|---|
| Log Viewer | Selected-row comparisons in `LogViewer.HandleKey` and `LogViewer.HandleMouse` | Existing `DataGrid.OnSelectRow`, bound in `NewLogViewer` | Both before/after details-reset observers | Details content, explicit filter reset, focus and gesture routing |
| XEvent Viewer | Selected-row comparisons in `XEventViewer.HandleKey` and `XEventViewer.HandleMouse` | Existing `DataGrid.OnSelectRow`, bound in `NewXEventViewer` | Both details-reset observers | Explicit Find reset, source policies and the pre-click row used by `clickGroup` |

Callbacks reset the actual viewer instance's `detail.Scroll`; they are not
installed on a temporary `viewerPanel` value. No selection cache or second
notification mechanism was introduced. Programmatic selection setters remain
silent. XE group labels still select first and toggle on the second click;
glyphs toggle immediately.

Intentional alignment: held row-selection drags now reset details in both
viewers, including the direct `routeDrag` path. Same-row Ctrl marking also resets
details because it is a native selection notification. Plain same-row presses,
stationary held presses, horizontal movement and boundary keys preserve scroll.

Verification:

- `TestViewerDetailsFollowSelection` in `internal\tui\viewer_panel_test.go`
  covers 11 input cases per real viewer constructor, asserting cursor, selected
  rows, handled result and details scroll. The same file preserves explicit
  Log filtering and XE Find resets.
- `TestXEventGroupMouseKeepsSelectionAndActivationDistinct` in
  `internal\tui\xevent_viewer_extras_test.go` covers second-label-click and
  direct-glyph activation. Three compiled overlay mutations fail the intended
  assertions: removing either callback and removing the old-row activation guard.
- goSSMS passes focused viewer regressions, `go test ./...`, `go vet ./...`,
  `staticcheck ./...`, `deadcode -test ./...` and the production build.
  No goroutine ownership changed.
- The exact production executable passes read-only graphical acceptance on
  `SqlServer`: 34 Log Viewer stages using existing server logs and 38 XE stages
  using the existing `system_health` ring buffer. Captures check actual populated
  rows, styled selection, detail-scroll reset/preservation, modifiers, held drag,
  context-menu dismissal, filtering and group activation. Original config/key
  hashes remain unchanged; no SQL writes or session changes ran.

Session reports are `dg05-logs-dark-report.json`,
`dg05-events-dark-report.json` and `dg05-mutations.json`; styled frame galleries
accompany both live reports. Production executable SHA256:
`d4d75f4e0a4435b44c4fb04d622afd48e8ff3721e146b9b260fc811fd101c22b`.
The driver was corrected to use terminal-cell coordinates around wide glyphs;
both final matrices pass after that correction on the unchanged executable.

DG03 remains deferred at the user's request because replication is unavailable
locally. This record does not claim DG02 or DG04 acceptance in this checkout.
No commit, staging or push ran.

## 20. DG06-DG08: bounded ordered editing, real children and XE projection

Implemented against goSSMS `5e9263f8` and tuikit `cc405bc`, using the active
local replacement. This supersedes section 19's callback ownership, not its
notification semantics. The original audit and historical evidence above remain.

| Adopters | Removed host responsibility | Actual native owner | Application responsibility retained |
|---|---|---|---|
| Statistics, Index, Job Steps, Mail profile accounts | Repeated move bounds, commit/redraw/reselection sequence | `propsheet.BindGridMove` beside `BindGridDetail` | Typed reorder, validation, hints, unlike Add/New flows, SQL order meaning |
| Log and XE | `viewerPanel` state/layout, duplicate toolbar/detail renderers, child routers, focus flags, gesture zones and text caches | `containers.GridDetailView` with actual DataGrid, ToolRow, Splitter, InfoPane and optional InputField | Commands, filter meaning, formatted text, clipboard menus, XE overlay catch-up and Profiler header |
| XE grouped rows | `display`, `expanded`, flattening DFS, ancestry DFS and visible-ancestor search | `controls.HierarchyProjection[xeAnchor, xeDisplayRow]` | Grouping/aggregates, typed group/event IDs, labels, key/glyph meaning, source/feed/selection policy |

### DG06 contract

`BindGridMove` commits first, checks visible bounds, permits typed-model refusal,
redraws with preserved view, selects the destination and shows its detail. It
does not replace selection callbacks or perform an initial Show. Job Steps uses
`PendingEdits.Swap` over visible edits, not a presentation-slice swap. Mail also
redraws the owning profile and now commits pending profile detail before moving
an account. Add/Remove/New and Revert policies remain distinct and unchanged.

### DG07 ownership and lifetime

`newViewerPanel` now only configures the native composition; there is no shared
host shell type or parallel active/focus/geometry/capture authority. InfoPane
owns cached wrapping results and the same line count for drawing and scrolling;
domain formatting remains pure application code. A narrow present record stays
blank rather than claiming no selection. Styles resolve from the live palette.

The composition chains native selection/source callbacks, releases every child
before an overlay can return, arms before external actions, guards synchronous
replacement and discards retired held input until release. Resize/deactivation
also cancel the actual Splitter and field. Log retains grid-to-filter-to-App Tab,
hidden-field focus retirement, filter Escape semantics and explicit nil clipboard
target outside the field. XE retains raw event actions and overlay-held catch-up.
The known release-through-overlay defect is fixed for these two adopters only.

Multi-grid reports remain a separate batch; DG07 does not claim their migration.

### DG08 decision and generic contract

Approve only a borrowed hierarchy projection, not a new all-purpose HierarchyGrid
or a replacement mutable-source refresh API. TreeModel owns a different lazy
TreeView lifecycle; constructing a hidden TreeView would be a workaround.

The generic projection takes unique stable comparable keys, replayable roots and
typed child iterators. It owns expansion, visible rows, Path and Resolve to the
nearest visible ancestor. It retains neither an all-record identity index nor
presentation copies of every hidden node. XE remains the sole interactive
adopter; passive Activity Monitor and Plan Compare are not manufactured adopters.

Capture the typed anchor before mutating rows. Existing keyed-column setters,
same-row selection preservation versus changed-row collapse, DropLeadingRows,
overlay-held catch-up and follow-tail eligibility remain in XE. Do not substitute
SetView over an already-mutated binding. Intentional alignment: collapsing all
also selects the correct visible ancestor of a hidden nested *group*, not only
of an event.

### Acceptance

Native tests cover move refusal/bounds, commit/order/selection/width/focus,
readout identity/width caching and live styles, real-child focus and clipboard,
source/resize/hide/deactivation cancellation, reentrant callbacks, grid popups,
held overlay transitions and clipped tiny-layout restoration. Generic hierarchy
tests cover duplicate labels, fresh objects with stable keys, nested collapse,
reorder, append, eviction and empty replacement. Adopter tests cover index sort
direction, pending removals/Revert, Mail parent commit and nested-group fallback;
existing XE column/selection/feed/overlay regressions remain green.

Both complete module suites, vet and staticcheck pass; goSSMS deadcode passes.
Seven compiled overlay mutations fail their intended behavioral assertions.
No goroutine ownership changed, so no new race-verification claim is made.

The exact production executable passes read-only graphical acceptance:
Statistics 19 stages and Index 20 stages on `SqlServer / HealthClinic`,
`dbo.Appointments`, plus Log 42 and XE 44 stages using existing server logs and
the running `system_health` ring buffer. Ordered dialogs verify actual order,
selection styling, dragged widths, first/last boundaries and Index direction,
then Cancel without Apply/OK/Script Changes. Viewer lanes include native popups,
the first splitter drag after dismissal and 110x30, 40x10, 240x45 restoration.
The XE matrix also passes all 44 stages in the Light theme.
Agent/Mail use populated offline fixtures; they are not claimed as live Agent
or Mail acceptance on this Express instance. No SQL or clipboard writes ran.

Session evidence: `dg060708-mutations.json`, the four
`dg060708-*-dark-report.json` files and styled frame galleries. SHA256:
`8e9b80173a1302e9ad343c3afb80313ad53657d4edef4391a3cb77f5b7e2d23d`.
Original config/key hashes are unchanged; private processes/configs are removed.
The ordered driver was corrected to select the exact database name and use
cell boundaries rather than centered header text. A later catalog read briefly
reported HealthClinic RECOVERING; the final lane passed without changing the
database state. Earlier probe/failure captures are retained.

DG03 remains deferred. No commit, staging, push or edits to the `-2` checkouts ran.

### Subsequent fork integration and strict review fixes

The primary `main` checkouts fast-forwarded to goSSMS `25a84f42` and tuikit
`7d82d8e`, preserving local DG06-DG08 and unrelated edits. The only conflict was
this document's status: incoming DG04 acceptance and local DG06-DG08 acceptance
are both retained.

Strict review then corrected two affected ownership contracts. In tuikit,
GridDetailView routes an existing gesture before an overlay, after transition
guarding: a wheel from an older grid/splitter press cannot scroll a new popup.
Actual rendering tests fail before the correction for both owners, pass after,
and reject the compiled old-order mutation. In goSSMS, grouped XE rebuilds
consume the anchor captured before the grouping mode changes. Re-capturing it
through the new mode lost surviving events. Collapsed-ancestor and retained-
expansion cases fail before, pass after and reject the compiled old-anchor
mutation. This app-policy defect predated the projection; the native resolver
was not changed to conceal it.

Both full uncached suites/builds and required checks pass. The actual production
grouping oracle fails on the retained pre-fix executable and passes 13 stages on
SHA256 `a567866beb042df4aa30f0872cc7ef1ad1ab4b788ac3defd5d179f8afe9be7cc`.
XE Dark/Light pass 44 stages each; subsequent shuffled native/adopter stress and
Log Dark/Light (42 each) also pass on that hash. Evidence uses
`dg060708-fork-c01` through `c04` session prefixes. A failed Light navigation
probe is retained: the driver saw system_health in Details while the tree was
still loading; it now waits for the actual tree-scoped mouse target.

These are read-only SqlServer checks with isolated configuration, not live
Agent/Mail/race coverage. The user-requested immediate review/test/live loop
continues; no commit/push or `-2` checkout changes were made.
