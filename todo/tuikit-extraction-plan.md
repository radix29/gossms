# tuikit extraction plan

Goal: move the remaining TUI, keyboard and mouse logic from goSSMS into tuikit
so it is reusable by other hosts (pgms), and remove duplication. Written
2026-12-16 from a review of `internal/tui`'s input, routing, layout, dialog
and footer layers (not every one of its 771 files line by line).

## Where things stand

Most generic work has already moved: `internal/tui` has almost no raw cell
drawing left, and drag-and-drop (`core.Drag`), gestures (`core.Gesture`,
`PressLatch`), the clipboard (`clipboard.Dispatcher`), dialogs, grids, trees,
toolbars and tab groups are tuikit's. What remains is composition glue,
repeated across about ten panels, plus the App's event loop and key dispatch.

Settled calls this plan respects (`docs/decisions.md`): Connect, Back Up and
Restore keep their own mouse handling; LogViewer and XEventViewer are not
merged beyond `viewerPanel`; group-row expand/collapse stays the host's
rebuild; the App-level `layout.Shell` router was declined.

## Prerequisites: known tuikit bugs (docs/open-threads.md)

Fix before building more on these controls:

- TabGroup with `Layout.Hidden` keeps an invisible focus stop on its tab strip
  (§ tuikit TabGroup: hidden chrome retains an invisible focus stop).
- A height-2 DataGrid answers clicks on a header it does not draw
  (§ tuikit DataGrid: invisible header mouse target at H=2).

## Bug found in this review

**Panel routers: a release taken by a grid overlay strands the panel
gesture** — recorded in `docs/open-threads.md` under that heading.

LogViewer, XEventViewer, QueryStorePanel, ReplicationMonitorPanel and
PlanComparePanel hand every event to an open grid popup *before* their
`ButtonNone` branch, so `dragZone.Release()` never runs for a press armed on
the grid. If the popup opened while Button1 was held, the next press anywhere
in the panel (splitter bar, filter field, toolbar) is routed to the grid; the
following release heals it. Reproduced with a throwaway probe on LogViewer.
QueryPanel, AGDashboard and DetailBrowser release first and are unaffected.
Low severity (needs a popup opened mid-press, e.g. by a key).

- Quick fix: release `dragZone` and forward the release to splitters/fields
  before the overlay early-return, as the three unaffected panels do.
- Structural fix: step 1 below.

## Plan, by payoff

### 1. Shared panel mouse router — new `layout.Composite` / `core.ZoneRouter`

Each of QueryPanel, LogViewer, XEventViewer, QueryStorePanel,
ReplicationMonitorPanel, PlanComparePanel, DetailBrowser, AGDashboard,
PicturePanel and PlanView hand-writes the same skeleton:

- an open child popup gets the event first (`overlayGrid()` per panel);
- the release goes to every latch-bearing child;
- `Gesture.Route` before hit-testing, `Arm` on every claiming branch;
- its own zone enum and `routeDrag` switch;
- `layoutChildren()` after a splitter moves; Ctrl+Up/Down offered to the
  splitters before the focused child.

Replace with a declarative zone list: `{hit rect/func, MouseHandler,
overlay, onClaim (focus change), relayout}`. The router implements the
ordering once (release first — fixes the bug above), aggregates
`OverlayActive`, and has an option for "the owner also takes the wheel
mid-gesture" (`Owner()` mode, used by DetailBrowser and AGDashboard).

Not the declined `layout.Shell`: that is App-wide routing; this is inside one
panel.

Verify: existing `dialog_drag_test.go`/panel gesture tests, plus a regression
test for the stranded-gesture bug in each migrated panel; drive each panel in
the built binary (splitter drag, grid drag ending outside, popup open/close).

### 2. Event loop — `loop.EventLoop` / `loop.Run`

`App.Run` / `handleEvent` (`app.go:197-300`) contains logic every tcell host
needs:

- motion coalescing (`frameNeed`, `frameUnlessQueued`, `lastButtons`, the
  wheel mask) — a 400-event drag once drew 406 frames;
- paste handling first (`clipboard.Dispatcher.HandleEvent`);
- drain posts / sync dialogs ordering, relayout on resize;
- dropping a mouse gesture while the screen is too small;
- dropping repeated right-button events (`app_events.go:341`).

Host supplies `HandleKey`, `HandleMouse`, `Draw`, `Layout`, `Before/AfterEvent`
hooks. pgms would otherwise copy this verbatim.

### 3. One source for keyboard shortcuts

`MenuItem.Shortcut` is display-only; `handleGlobalKey` (`app_events.go:102`)
is a parallel switch of ~20 keys; F1 help is a third list. A test pins help to
the menus (`TestHelpListsEveryMenuShortcut`) but nothing pins the switch.

- Add `core.ParseChord("Ctrl+Shift+Up")` and `Chord.Matches(ev)` (handling
  `NormalizeKey` and `IsCtrlEnter` forms).
- Add `MenuBar.DispatchShortcut(ev) bool`: runs the enabled item whose
  Shortcut matches, so a menu item's gate applies to its key automatically.
- Keep in the host: Tab/Backtab routing, Alt+digits, Ctrl+digits, F5's
  panel-first rule, anything with no menu item.
- Test: every `Shortcut` in the menus parses.

### 4. Panel focus ring and a formal Tab-entry interface

Dialogs have `dialogs.FieldRing`; panels hand-roll focus (`setFilterFocused`,
`setFocus(qsFocus)`, `focusedGrid()`). App detects Tab entry through an
anonymous `interface{ focusTabEntry(bool) }` (`app_events.go:194`), which only
AGDashboard and DetailBrowser implement.

- Add `layout.TabEntry` (`FocusEntry(reverse bool)`) and a `core.FocusRing`
  for panel children (Tab/Backtab stepping, "decline at the end" so App moves
  focus out, skip hidden/disabled children).
- Ties into the TabGroup hidden-chrome prerequisite.

### 5. Footer function-key bar — `controls.KeyBar` (or ToolRow options)

`status_menu.go` has three generic pieces:

- `MenuItem` → `ToolCell` adapter (Enabled/Checked/Note/NoteWhen →
  Disabled/Selected/Reason);
- fixed slots: Help in 1, Quit in 10, blanks between (`statusSlots`);
- the second layout pass that shrinks all labels together
  (`layoutStatusRow`).

The context resolution (`statusContext`, which actions per focus) stays in
goSSMS.

### 6. Two dialogs to `propsheet.FormDialog`

- **ProfileDialog** (text field + dropdown + status line): same shape as Log
  Search, which already moved.
- **FilterDialog**: needs one new propsheet row type — label, operator
  DropDown, value InputField (e.g. `ChoiceFieldRow`). Gives pgms a filter
  dialog for free.

### 7. Small items

- `controls.TextPane`: `core.LinePane` is scroll state only; the viewers'
  details pane re-implements wrap + cache, draw, wheel, Alt+Up/Down, clamp and
  reset-on-row-change. (Pane widget only; the viewers stay separate.)
- `core.PressLatch` for any button (e.g. `FreshButton(ev, btn)`): PlanView's
  `mouseDragging` is a hand-rolled right-button latch, needed when PlanView
  runs outside App (plandemo).
- `DataGrid.GroupLabelX(row)` or `OnGroupClick(row, onGlyph)`: XEventViewer
  computes the ▸/▾ position itself (`gridRect.X+1+2*Level`,
  `xevent_viewer_input.go`) and ignores the row-number gutter; correct only
  while row numbers are off. The rebuild stays the host's.

## Previously declined — reopen only if wanted

These were declined as "one consumer"; pgms would be the second.

- PlanView's Tree tab (`planview/tree.go`, ~400 lines of hand-written
  select/expand/parent/scroll) → `TreeView` with guide lines.
- PlanView's graph layout (`planview/graph_layout.go`) →
  `controls.TreeDiagram`, generic over a node interface. A Postgres plan
  viewer needs both.
- `BarChart.Legend`.
- App-wide `layout.Shell` router — only if pgms ends up copying
  `app_events.go`.

## Stays in goSSMS

Domain logic: completion, `sqlparse`, `gate`, dashboard data, menu and
footer contents and wording, Object Explorer node kinds/filters/drag rules,
status messages (see decisions.md § Shared mechanics live in tuikit — Stays
in gossms).

## Order

1. Quick fix for the stranded-gesture bug (or go straight to step 1).
2. Prerequisite tuikit bugs.
3. Steps 1 → 2 → 3 → 4 → 5 → 6 → 7.

Each step: tuikit change through the `replace` directive
(`dev-with-local-gosmo` skill), tuikit `go test`/`staticcheck`, goSSMS
migration, `go test ./...`, `staticcheck`/`deadcode`, then drive the
affected panels in the built binary (`docs/testing.md`). Update tuikit's
README/ARCHITECTURE for new types, and goSSMS's ARCHITECTURE.md § The
mouseDragging idiom when the panel routers change.
