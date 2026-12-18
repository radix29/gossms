# tuikit extraction plan

Goal: move the remaining TUI, keyboard and mouse logic from goSSMS into tuikit
so it is reusable by other hosts (pgms), and remove duplication. Written
2026-12-16 from a review of `internal/tui`'s input, routing, layout, dialog
and footer layers; revised 2026-12-18 against gossms `8c294be` and tuikit
`416e5d1` (branch `refactor/tuikit_ex_1`, not yet on main). gokit (`5b9cb18`)
and gosmo (`e95ed44`) have no commits since 2026-12-15, before the plan was
written; nothing here touches them.

Companion: `todo/refactoring/datagrid-refactoring.md` (DG01–DG08) did much of
this plan's ground work; where the two overlap it owns the grid contracts and
this plan points at it rather than repeating them.

## Already done (not repeated below)

Everything listed in the 2026-12-17 revision (GridDetailView/InfoPane,
GridGroupBinding/HierarchyProjection, ChecklistSelector, FocusGroup/
TabDirection, ToolRow compact layout, Gesture.ArmButton, PlanView TabGroup,
MenuBar.SetToolbar, stranded-gesture fix, TabGroup hidden-chrome stop), plus
since then: `ChoiceSelector`/`ChoicePicker` (AM rates, Replication, Query
Store, Fabric), `ChartCanvas`/`ChartSections`/`PassiveTable` (Activity
Monitor, TempDB, Query Store), `StaticBlock.BindGrid`/`BindGridSelection`/
`FilterGrid` (Properties), `propsheet.StatusAction`, retained `ButtonGroup`
for modal actions, `TreePrefixLayout.Prefixes` for Plan Tree and Block,
DataGrid's own parent-only key handling (Details), `TabGroup` mixed pages,
`PanelManager.FocusedClipboardTarget`, `core.TabDirection` in `FocusRing`,
`ButtonRowKey` (so `ListDialog` too) and `propsheet.Form`; and in tuikit
`416e5d1`: an undrawn (H<3) DataGrid claims presses inertly instead of hitting
its invisible header, and MenuBar's retired press keeps feeding the hosted
Toolbar's hover once a keyboard-opened menu closes.

Settled calls this plan respects (`docs/decisions.md`): Connect, Back Up and
Restore keep their own mouse handling; LogViewer and XEventViewer are not
merged beyond their shared composition; group-row expand/collapse stays the
host's rebuild; the App-level `layout.Shell` router was declined.

## Prerequisites (docs/open-threads.md)

- Done 2026-12-18: H=2 header and MenuBar held hover (tuikit `416e5d1`)
  driven in the built binary; both open-threads entries removed.
- Done 2026-12-19: the remaining raw `KeyTab`/`KeyBacktab` sites (Confirm,
  Prompt, TypedConfirm, File dialogs, PropertySheet zones, GridDetailView,
  TabGroup cycling) use `core.TabDirection`; `EditorRow` already declined
  every Tab. Open-threads bullet removed.

## Plan, by payoff

### 1. Multi-child panel composition (DG07's deferred multi-grid batch)

Still hand-written (re-verified 2026-12-18; `ui-rules.md` now says multi-grid
panels share registrations for overlays, clipboard and release, but the
per-panel `dragZone`/`routeDrag`/`overlayGrid` code is unchanged): `routeDrag` + zone enum + `dragZone` in QueryStorePanel,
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

`FocusGroup.FocusEntry` and `TabGroup.FocusEntry` exist, but App still finds it through the anonymous
`interface{ focusTabEntry(bool) }` (`app_events.go:184`), implemented by
AGDashboard and DetailBrowser only. Name the interface in tuikit (or have
panels expose their `FocusGroup`), and implement it on the other FocusGroup
panels. Also from open-threads: DetailBrowser's synthetic Up key for parent-chrome
focus is partly delegated to DataGrid (845b3c9); finish or close the entry.

### 5. Two dialogs to `propsheet.FormDialog`

Unchanged; both still embed `dialogs.ModalDialog`.

- ProfileDialog: text field + dropdown + status line.
- FilterDialog: needs a label + operator DropDown + value InputField row
  (no such row exists yet: e.g. `ChoiceFieldRow`).

### 6. New: child-input retirement on row replacement

Found 2026-12-18 (open-threads § Source Details TabGroup): `DetailBrowser`'s
child keeps a `hostedTabs` back-reference only to call
`TabGroup.CancelPageInput(ActiveIndex())` before row replacement/reordering
(`detail_browser_sort.go`). Probes pass without the call, so first write a
distinguishing regression; if one exists, have DataGrid retire its own
capture on `SetRows`/sorted-view replacement and drop the back-reference.
Otherwise delete the call. Not a confirmed bug.

## Previously declined — reopen only if wanted

Declined as "one consumer"; pgms would be the second.

- PlanView's Tree tab (`planview/tree.go`, still ~400 lines hand-written; it
  now takes prefixes from `TreePrefixLayout.Prefixes`) → `TreeView`. Now hosted in the native TabGroup, so the
  swap is page-local.
- PlanView's graph layout (`planview/graph_layout.go`) → `controls.TreeDiagram`.
- App-wide `layout.Shell` router — only if pgms ends up copying
  `app_events.go`.

## Stays in goSSMS

Domain logic: completion, `sqlparse`, `gate`, dashboard data, menu and
footer contents and wording, footer slot placement, Object Explorer node
kinds/filters/drag rules, status messages, grid domain grouping/feeds (see
decisions.md § Shared mechanics live in tuikit — Stays in gossms, and
`docs/ui-rules.md`'s ownership bullets).

## Order

1. Steps 1 → 4 (4 benefits from 1's composition) → 6 → 3 → 2 → 5.

Each step: tuikit change through the `replace` directive
(`dev-with-local-gosmo` skill), tuikit `go test`/`staticcheck`, goSSMS
migration, `go test ./...`, `staticcheck`/`deadcode`, then drive the
affected panels in the built binary (`docs/testing.md`). Update tuikit's
README/ARCHITECTURE for new types, and goSSMS's ARCHITECTURE.md § The
mouseDragging idiom when the panel routers change.
