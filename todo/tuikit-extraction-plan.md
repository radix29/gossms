# tuikit extraction plan

Goal: move the remaining TUI, keyboard and mouse logic from goSSMS into tuikit
so it is reusable by other hosts (pgms), and remove duplication. Written
2026-12-16 from a review of `internal/tui`'s input, routing, layout, dialog
and footer layers; revised 2026-12-17 against gossms `3350943` and tuikit
`7a9b813` (gokit and gosmo unchanged since).

Companion: `todo/refactoring/datagrid-refactoring.md` (DG01–DG08) did much of
this plan's ground work; where the two overlap it owns the grid contracts and
this plan points at it rather than repeating them.

## Where things stand

Done since the first draft (tuikit owner → goSSMS adopter):

- `containers.GridDetailView` + `InfoPane` → Log and XE (DG07). Removes
  `viewerPanel`'s shell, both routers, zone enums, focus flags and the
  hand-written details pane (old step 7 TextPane).
- `controls.GridGroupBinding` + `HierarchyProjection` → XE grouping (DG08).
  Glyph hit-testing uses the real gutter (old step 7 GroupLabelX).
- `containers.ChecklistSelector` → Log Select Files, XE Columns/Grouping.
- `core.FocusGroup[T]` + `core.TabDirection` → Plan Compare, Query Store,
  Replication Monitor, AGDashboard, object Details (most of old step 4).
- `ToolRow.LayoutCompact` + `ToolCell.Shorts` → footer (old step 5; ten-slot
  placement and context stay goSSMS policy per `docs/ui-rules.md`).
- `Gesture.ArmButton` → PlanView right-press capture (old step 7 PressLatch).
- PlanView inner pages in one native `TabGroup`; `MenuBar.SetToolbar` owns
  the shared menu/toolbar row; `DataGrid.CancelMouseDrag`, `ClipboardCopySource`,
  `SetSortedViewPreservingView`; `propsheet.BindGridMove` (DG06).
- The stranded-gesture bug is fixed in all five panels (release first,
  `ReleaseNowhere` to non-overlay children); open-threads entry removed.
- Prerequisite TabGroup hidden-chrome focus stop: fixed in tuikit.

Settled calls this plan respects (`docs/decisions.md`): Connect, Back Up and
Restore keep their own mouse handling; LogViewer and XEventViewer are not
merged beyond their shared composition; group-row expand/collapse stays the
host's rebuild; the App-level `layout.Shell` router was declined.

## Prerequisites (docs/open-threads.md)

- A height-2 DataGrid answers clicks on a header it does not draw
  (§ tuikit DataGrid: invisible header mouse target at H=2). Still open.
- § Event ownership: pending source findings, the tuikit-owned parts:
  dialog `FieldRing` and `propsheet.Form` treat `Tab+Shift` as forward (switch
  them to `core.TabDirection`); MenuBar's captured row does not forward held
  motion to the Toolbar for hover. Fix before steps 1 and 3 build on them.

## Plan, by payoff

### 1. Multi-child panel composition (DG07's deferred multi-grid batch)

Still hand-written: `routeDrag` + zone enum + `dragZone` in QueryStorePanel,
ReplicationMonitorPanel, PlanComparePanel, QueryPanel, PicturePanel and
PlanView's `operatorPage`; `overlayGrid()` in QueryStore, ReplMon, PlanCompare
and AGDashboard; DetailBrowser's own routing. Their release ordering is now
correct, so this is deduplication, not a bug fix.

- Generalize GridDetailView's routing core (release every child before
  overlays, original-owner capture, retire on resize/source change/blur,
  aggregate `OverlayActive`) into a composition over N actual children and
  splitters, with `FocusGroup` for focus. No callbacks into the old host
  router (DG07 § Proposed boundary); respect tuikit's package graph.
- Absorbs the open-thread "multi-grid panel resize/blur paths do not retire
  their outer capture": write that held-input regression first.
- Batch: PlanCompare (two grids, one splitter) → QueryStore → ReplMon (four
  grids; its DG03 keyed refresh stays deferred, no replication target) →
  AGDashboard (owner takes the wheel mid-gesture). QueryPanel, DetailBrowser,
  PicturePanel and `operatorPage` only if the first batch fits them unforced.

Verify: `panel_overlay_routing_test.go`, `dialog_drag_test.go`, the new
held-input regression per migrated panel; drive each panel in the built
binary (splitter drag, grid drag ending outside, popup opened mid-press).

### 2. Event loop — `loop.EventLoop` / `loop.Run`

Unchanged: `App.Run`/`handleEvent` (`app.go:197`) still owns motion
coalescing (`frameNeed`, `frameUnlessQueued`, `lastButtons`), paste first,
post draining, resize relayout, dropping gestures on a too-small screen and
repeated right-button events (`app_events.go:332`). Host supplies
`HandleKey`, `HandleMouse`, `Draw`, `Layout`, before/after hooks.

### 3. One source for keyboard shortcuts

Unchanged: `MenuItem.Shortcut` is display-only; `handleGlobalKey`
(`app_events.go:101`) is a parallel switch; F1 help is a third list.

- `core.ParseChord`/`Chord.Matches(ev)` (handle `NormalizeKey`, `IsCtrlEnter`
  and both reverse-Tab encodings as `TabDirection` does).
- `MenuBar.DispatchShortcut(ev) bool` next to the new `MenuBar.HandleKey`
  (F10), so an item's live gate applies to its key.
- Host keeps Tab/Backtab, Alt/Ctrl+digits, F5's panel-first rule, keys with
  no menu item. Test: every `Shortcut` in the menus parses.

### 4. Formal Tab-entry interface (remainder)

`FocusGroup.FocusEntry` exists, but App still finds it through the anonymous
`interface{ focusTabEntry(bool) }` (`app_events.go:184`), implemented by
AGDashboard and DetailBrowser only. Name the interface in tuikit (or have
panels expose their `FocusGroup`), and implement it on the other FocusGroup
panels. Also from open-threads: replace DetailBrowser's synthetic Up key for
parent-chrome focus with the existing DataGrid focus mechanism.

### 5. Two dialogs to `propsheet.FormDialog`

Unchanged; both still embed `dialogs.ModalDialog`.

- ProfileDialog: text field + dropdown + status line.
- FilterDialog: needs a label + operator DropDown + value InputField row
  (no such row exists yet: e.g. `ChoiceFieldRow`).

## Previously declined — reopen only if wanted

Declined as "one consumer"; pgms would be the second.

- PlanView's Tree tab (`planview/tree.go`, still ~400 lines hand-written) →
  `TreeView` with guide lines. Now hosted in the native TabGroup, so the
  swap is page-local.
- PlanView's graph layout (`planview/graph_layout.go`) → `controls.TreeDiagram`.
- `BarChart.Legend`.
- App-wide `layout.Shell` router — only if pgms ends up copying
  `app_events.go`.

## Stays in goSSMS

Domain logic: completion, `sqlparse`, `gate`, dashboard data, menu and
footer contents and wording, footer slot placement, Object Explorer node
kinds/filters/drag rules, status messages, grid domain grouping/feeds (see
decisions.md § Shared mechanics live in tuikit — Stays in gossms, and
`docs/ui-rules.md`'s ownership bullets).

## Order

1. Prerequisites (H=2 header; FieldRing/Form reverse Tab; MenuBar hover).
2. Steps 1 → 4 (4 benefits from 1's composition) → 3 → 2 → 5.

Each step: tuikit change through the `replace` directive
(`dev-with-local-gosmo` skill), tuikit `go test`/`staticcheck`, goSSMS
migration, `go test ./...`, `staticcheck`/`deadcode`, then drive the
affected panels in the built binary (`docs/testing.md`). Update tuikit's
README/ARCHITECTURE for new types, and goSSMS's ARCHITECTURE.md § The
mouseDragging idiom when the panel routers change.
