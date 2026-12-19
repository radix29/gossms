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

### 1. Multi-child panel composition — done 2026-12-19 (first batch)

tuikit `containers.Panes[T]` (embeds `core.FocusGroup[T]`; splitters,
`OnLayout`, `Intercept`/`Claim`/`Dispatch`, `WheelToOwner`, `WheelFocus`;
`FocusGroup.Stop`/`StopCount` added) generalizes GridDetailView's routing:
release to every child and splitter, held gesture routed before overlays
after `DropWithHeld`, original-owner capture, retire on blur/resize/splitter
key. PlanCompare, QueryStore, ReplMon and AGDashboard migrated: their zone
enums, `routeDrag`, `overlayGrid` and `dragGrid`/`dragSplit` are gone; hosts
only `Claim` toolbar/title presses. The open-thread "multi-grid resize/blur
paths do not retire their outer capture" was already pinned by
`TestMultiGridPanelRetiresOriginalCapture` (green before and after) and is
closed. `TestEveryGridDrawIsPairedWithDrawOverlay` now also reads Panes
bindings made in constructors.

Not migrated, would be forced: QueryPanel (the editor hit-tests itself, the
results TabGroup takes a fresh/held verdict, `wentToLine` keeps a press from
refocusing), PlanView's `operatorPage` (zones are scrollbars/tiles inside one
view, not children), PicturePanel and DetailBrowser (own routing). GridDetailView
itself keeps its router (its field/tool row is not a focus stop); rebasing it
on Panes is optional cleanup. Driven 2026-12-19 in the built binary on
win10cli: ReplMon, Query Store and Plan Compare (splitter drags whose burst
wanders over Object Explorer, row selection feeding child grids, wheel to the
grid under the pointer, Tab); AGDashboard not driven (needs the AG cluster),
covered by its unit tests only.

### 2. Event loop — done 2026-12-19

tuikit `loop.EventLoop` (`loop/eventloop.go`): `Dispatch` drains the
`Poster`, runs `Before`, offers `Filter` (the clipboard's paste/OSC 52 share)
first, routes resize (`Screen.Sync` + `Resize`), keys (`Key` reports quit),
mouse and other events, runs `After`, and returns a `loop.Frame`; `Run` draws,
skipping a motion frame while more is queued. `LastButtons`/`SetLastButtons`
replace gossms's `lastButtons`; `loop.WheelButtons` its `wheelButtons`.
`App.Run` is now `a.eventLoop().Run()`; `handleEvent` forwards to `Dispatch`
so tests keep counting frames. Driven in the binary: startup draw, connect
and async results arriving with no keypress, 401-line bracketed paste as one
edit, resize, Ctrl+Q through the save prompt.

Left with the host, deliberately: dropping gestures on a too-small screen and
the repeated right-button drop (`app_events.go`) — both sit inside the
mouse router after the undersize check, `DropWithHeld` and release routing,
and need `routeRelease`/`drag`; hoisting them into the loop would reorder
those checks.

### 3. One source for keyboard shortcuts — done 2026-12-19

tuikit `core.Chord` (`core/chord.go`): `ParseChord`/`MustParseChord`,
`String`, `Matches` (folds `NormalizeKey`, `IsCtrlEnter`, both reverse-Tab
encodings, Ctrl+/ as a C0 code; a printable letter without Ctrl ignores case
and Shift, so Alt+Z = Alt+Shift+Z as before). `MenuItem.Global` opts an item
in; `MenuBar.DispatchShortcut(ev)` runs it gated by `Enabled` (a cascade
parent's gate included), re-running `OnBeforeOpen` on a match so Format
Document's style cascade is fresh; a disabled match is consumed and reported
through `OnShortcutDisabled(path, note)`. Parsed chords are indexed in
`SetMenus`, so a non-matching key calls no gate.

goSSMS: F1, F9, Ctrl+N/O/W/S/F, Ctrl+Shift+Left/Right, Alt+Z, Alt+G and
Alt+Shift+F (Alt+F too) are now Global menu items, dispatched from
`handleKey` before `handleGlobalKey`; `App.newMenuBar` wires the bar for
buildUI and `newKeyTestApp`. A greyed item's key now says "<Label> is not
available" (or its note) instead of the action's own message ("No active
query to save"), and Ctrl+Shift+Left/Right with one panel says so instead of
nothing. Kept in `handleGlobalKey` because the key does more than the item:
Ctrl+Q (reports the quit; also the small-screen path), F3/Shift+F3 (opens
Find with nothing to repeat, where Find Next is greyed), Alt+P (says why the
profiler refuses, `TestXEventProfilerShortcutRefusesFabricDW`), F5
(panel-first), plus Ctrl+Shift+O, Ctrl+F3, Tab, Alt/Ctrl+digits. Tests:
`TestEveryMenuShortcutParses`, `TestEveryGlobalShortcutIsInHelp`,
`TestGlobalShortcutFollowsItsGate`; tuikit `TestChordMatchesEveryEncoding`,
`TestMenuBarDispatchShortcutRunsGlobalItemsOnly`. Driven in the built binary
(tmux, no connection): every Global key, the greyed-key status, Format
Document through the cascade, F3 opening Find, Ctrl+Q through the save
prompt.

### 4. Formal Tab-entry interface — done 2026-12-19

tuikit `core.FocusEntrant` (`FocusEntry(reverse bool)`) names the contract
`FocusGroup` (so `Panes`), `TabGroup` and `propsheet.Form` already met;
`FocusGroup` forwards entry through it and the control tests pin it. App's
Tab/Shift+Tab from Object Explorer asserts `core.FocusEntrant` instead of the
anonymous `focusTabEntry`; AGDashboard and DetailBrowser renamed theirs, and
PlanCompare, Query Store and ReplMon now implement it, so Shift+Tab from
Explorer enters their last grid rather than wherever Tab last left them
(`TestTabFromExplorerEntersPanelByDirection`, fails without the call). The
DetailBrowser synthetic-Up open-thread was stale (DataGrid owns parent focus
via `FocusParent` since `845b3c9`/`f47631a`) and is closed. Driven in the built binary on win10cli: Replication Monitor
Tab walks the four grids to Explorer and Shift+Tab from Explorer enters the
last grid; PlanCompare and Query Store covered by the unit test only.

### 5. Two dialogs to `propsheet.FormDialog` — done 2026-12-19

tuikit `propsheet.FieldsRow` (`fieldsrow.go`): a label column then several
borrowed fields on one line, one Form stop with its own field index; keys a
field declines walk the row, then fall to the Form, which now enters a
`core.FocusEntrant` row at its first/last field by direction (`Form.enter`).
A press focuses the field under it first and stays with it until release;
`Form.FocusCopyableAt` defers to a row's `core.ClipboardFocuser`.
`FormDialog.DefaultButton` (Enter on a field, footer entry) and
`FormDialog.FocusRow` (validation back to a field) added. Tests:
`fieldsrow_test.go`.

goSSMS: ProfileDialog is FieldRow name + dropdown, Notes, the FormDialog
status line (H 14 -> 15 so the second note keeps its row); FilterDialog is a
FieldsRow per property rebuilt with `Form.SetRows`, `DefaultButton` = OK, a
bad value refocused through `FocusRow`. Their headers are a small
`styledLinesRow`. Their FieldRings, layout and Draw/HandleKey/HandleMouse are
gone; `dialogs.FieldRing` stays for Find/Replace. Behaviour change taken: the
wheel inside either dialog is the Form's, no longer left to the host. Driven
in the built binary on win10cli: Filter Settings on HealthClinic Tables (Tab
ring, Enter opening an operator list, a bad date refocusing its field with
the status, OK applying, click-open and click-pick of an operator, a value
drag crossing other rows, right-click menu on a value field and none on an
operator, Cancel); Connection Profile (refusal shown and cleared by an edit,
Enter = OK saving the name, click-open/pick of Allowed Operations, OK by
click saving `max_allow`).

### 6. Child-input retirement on row replacement — done 2026-12-19

No distinguishing regression exists: 16 held-input sequences through the
object pane (row/header/divider motion, wheel, right-button menu and chord,
overlay-origin presses, async re-sort, Ctrl+PgDn mid-press) gave identical
selection, sort, overlay, capture and post-release state with and without
`hostedTabs.CancelPageInput`; only which layer discards differed (the child's
`discardMouseGesture` vs the TabGroup's cancelled gesture). The call, the
`hostedTabs` field and its open-thread are gone; the rule is in
`docs/decisions.md` § Explorer, Details pane and dialogs. No tuikit change
(DataGrid already retires its own gesture in `resetView`).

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

1. All six steps done.

Each step: tuikit change through the `replace` directive
(`dev-with-local-gosmo` skill), tuikit `go test`/`staticcheck`, goSSMS
migration, `go test ./...`, `staticcheck`/`deadcode`, then drive the
affected panels in the built binary (`docs/testing.md`). Update tuikit's
README/ARCHITECTURE for new types, and goSSMS's ARCHITECTURE.md § The
mouseDragging idiom when the panel routers change.
