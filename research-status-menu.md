# Status Menu

Proposal: a bottom action row that changes with the focused pane. Show every action that
fits; More depends only on available width, not a fixed item count. Reuse existing
actions and availability rules.
Quit is always the last action, inside More when it does not fit on the bar.

Narrow-window example with the query editor focused. Status text, spacer, and menu share one
full-width base background. MC Retro uses black, with cyan action fields and numbers
on black, like Midnight Commander. Every theme shows the same left-aligned
authenticated SQL or Entra ID login prompt:

```text
+-------------------+----------------------------------------------------------+
| Object Explorer   | Query 1 - master                                         |
|                   |                                                          |
| - localhost       | SELECT TOP (100) *                                        |
|   + Databases     | FROM dbo.Customers;                                      |
|   + Security      |                                                          |
+-------------------+----------------------------------------------------------+
Ready | localhost | master
rust $
1Help   2New   3Execute   4Est. Plan   5Act. Plan   6Save   7Close   8Reconnect   9More
```

Selection priority: everyday work in the focused pane, then Refresh/Reconnect,
conditional Properties and Details navigation, and finally Quit.
Explorer keeps Refresh at 5 and Monitor at 6 as its explicit ordering exception.
Rare settings and specialist diagnostics stay in existing menus/toolbars. This is a
workflow-based assessment, not measured usage frequency.

Numbers touch their action labels; shorter numbers are right-aligned in the number field.
Alt+1..9 activates
the corresponding currently visible position, including More on a narrow terminal.
Plain digits still enter the editor; dialogs and open menus own their keys first.

**1Help** is always the first visible action, before More even when actions overflow;
it opens the same Help dialog as Help > Help and F1. Only the status row uses the
abbreviated action names Monitor, Act. Plan and Est. Plan. Main/context
menus and toolbar labels/tooltips retain their original names. Query context alone
shortens New Query to New.
Use Object Explorer Details in full when all actions fit. If not, shorten it to
OE Details before introducing More; restore the full label when the row grows.

Across contexts, **OE Details** is offered only when Object Explorer is visible
and Object Explorer Details is not the currently displayed panel. It opens/focuses
Details for Explorer's selected live node, never a query/report row. It follows the
pane's primary actions. If Explorer is hidden, replace OE Details with **Object
Explorer**; it reveals and focuses the tree. Query Reconnect precedes this optional
navigation tail, so conditional Properties and OE Details remain the last group before
Quit. Renumber after optional actions and overflow layout.

## Object Explorer

```text
1Help   2Connect   3New Query   4Disconnect   5Refresh   6Monitor   7Properties   8Object Explorer Details   9Quit
```

1. **Help** opens the existing Help dialog.
2. **Connect** opens the connection dialog to connect to a server.
3. **New Query** opens a query window for the selected node's server/database.
4. **Disconnect** disconnects the selected node's Explorer server connection; independent
   query sessions remain connected.
5. **Refresh** reloads the selected Explorer node and its details, including leaf nodes.
   On a schema group, refreshes the owning folder.
6. **Monitor** opens Activity Monitor for the selected node's server, subject to
   existing permission and engine rules. Omitted without a live connection;
   Refresh remains in position 5.
7. **Properties** opens the selected node's existing object-specific properties dialog;
   omitted when that node has no Properties action.
8. **OE Details** opens and focuses Object Explorer Details for the selected node,
   reusing the existing panel. Uses View > Object Explorer Details; disabled without
   a selected live node. Omitted while Details is already displayed.
9. **Quit** uses the normal exit flow.

The shared prefix keeps its order and positions when the right pane changes.
Conditional Properties and OE Details follow it; Quit is always last.

## Query Editor

On a wide terminal, all ten actions are visible:

```text
1Help   2New   3Execute   4Est. Plan   5Act. Plan   6Save   7Close   8Reconnect   9Object Explorer Details   10Quit
```

1. **Help** opens the existing Help dialog.
2. **New** opens another query window using the existing New Query action.
3. **Execute** runs the script; becomes Execute Selection when SQL is selected, running
   only that selection. Becomes Stop during a query or estimated-plan fetch; cancellation
   remains disabled during protected transaction completion.
4. **Est. Plan** fetches the estimated plan for the selection, or the whole script,
   without executing it.
5. **Act. Plan** toggles inclusion of an actual plan on subsequent executions and shows
   its on/off state. Respects existing engine restrictions.
6. **Save** saves the active query script, prompting for a file path when needed.
7. **Close** closes the active query window through the existing close flow, including
   unsaved-change and transaction handling.
8. **Reconnect** reconnects this query window using its previous server/login and current
   database. Creates a new session; temporary tables and session state do not carry over.
   Disabled without a previous connection or while executing/connecting. Kept near the
   end because it resets the session rather than merely refreshing the view.
9. **OE Details** focuses Explorer's Details view when Explorer is visible;
   **Object Explorer** replaces it when Explorer is hidden.
10. **Quit** uses the normal exit flow. More appears only when the width cannot fit all
    actions and retains the remaining suffix in order. Action 10 has no single-digit Alt
    shortcut, but remains clickable and keyboard-selectable inside More.

Live Query Statistics and Metadata remain in the existing menu/toolbar.

## Object Explorer Details

```text
1Help   2Enter   3New Query   4Up   5Refresh   6Properties   7Quit
```

1. **Help** opens the existing Help dialog.
2. **Enter** opens the selected child/folder using the existing Enter-key behavior.
   Ordinary property rows do not navigate; definition-editor focus disables the action.
3. **New Query** opens a query window for the current Details node's server/database.
4. **Up** navigates to the current node's parent; omitted at the server root without
   moving Enter or New Query.
5. **Refresh** reloads the node currently displayed in Details, not an unrelated
   Explorer selection. Follows the other pane actions, before conditional Properties.
6. **Properties** opens the selected child's existing object dialog, or the current
   node's when no child is selected; omitted when no corresponding action exists.
7. **Quit** uses the existing exit flow, including unsaved-change and transaction checks.

Do not show OE Details, Connect or Disconnect while Details has focus. Enter/double-click
still opens the selected child. Object Explorer is inserted before Quit when the tree is hidden.

## Reports

```text
1Help   2Close   3Refresh   4OE Details   5Quit
```

1. **Help** opens the existing Help dialog.
2. **Close** closes the active report panel through the existing close action; only
   offered for a closable panel.
3. **Refresh** reloads the active report using its existing refresh action, not Explorer;
   omitted for panels without a refresh action and disabled while that action is busy.
4. **OE Details** focuses Explorer's Details view when the tree is visible;
   **Object Explorer** replaces it when the tree is hidden.

Existing report-specific controls remain in their toolbars.

## Optional and Disabled Actions

The lists above are candidates, not a promise that every item always appears.

| Action/context | Availability |
|---|---|
| Explorer Refresh | Not folder-only: a leaf can refresh its Details data. Requires a selected live node; no selection is not a reason to redirect to another node. |
| Details Refresh | Requires a current live node. Uses `RefreshCurrent`, independently of Explorer selection. |
| Properties | Optional per object type: use that object's existing Properties action and its gates. No matching action means omit, not invent a generic dialog. |
| OE Details (Explorer/query/report) | Only while Explorer is visible and Details is not displayed. Requires a selected live Explorer node, but not children: leaf properties can also be shown in Details. |
| Details Up | Omitted without a live parent. Child navigation uses the second Enter action or Enter/double-click. |
| Object Explorer (all contexts) | Before Quit only while Explorer is hidden; reveals and focuses it without changing its selection. |
| Quit (all contexts) | Always last, inside More on overflow. Uses the existing unsaved-change and transaction checks. |
| Disconnect / Monitor | Require the correct owning connection. Monitor also retains existing permission/engine checks. |
| Reconnect / Stop / Act. Plan | Reconnect needs previous connection options and an idle panel. Stop needs a cancellable run. Act. Plan is disabled on Fabric DW. |
| Connect / New Query / Save | Connect and New Query remain usable without an existing server connection. Save does not require a connection or a previous file path. |

Preserve existing behavior when enabling actions: Execute and Est. Plan can invoke the
query connection flow when disconnected; do not disable them solely for that reason.
Report refresh availability comes from the specific panel, not from its title or the
Explorer selection.

Sources: `internal/tui/object_explorer.go:320`,
`internal/tui/detail_browser.go:493`, `internal/tui/detail_browser_drill.go:28`,
`internal/tui/query_panel_exec.go:275`, `internal/tui/menu.go:110`.

## Action Targets

Connect always opens the existing connection dialog. Disconnect explicitly disconnects
the owning Explorer server connection, not an independent query session; disable it
when no such connection exists. Details actions must use the displayed node rather
than blindly reusing Explorer-selection callbacks. Context-specific targeting is new
wiring of existing actions.

## Footer Layout and Palette

Reserve exactly three terminal rows below the content, in this order:

1. **Existing status line**: preserve its message, connection/task counts, and click
   action opening message history.
2. **One login-prompt spacer line**: explicitly paint its background. Every theme
   starts at column zero with `username $`, using the focused connection's actual
   authenticated SQL or Entra ID identity, or `$` when unavailable. It is not a command input.
3. **Status menu**: one row of numbered clickable actions, without square brackets or
   real box borders. The ASCII preview does not add rows around individual buttons.

All three rows use the **same full-width base background** for status text, the
spacer, numbers, gaps, and unused columns. The latest Midnight Commander reference
supersedes the earlier requirement for identical action-field backgrounds: **MC Retro
uses black beneath all three rows, with contrasting cyan button fields and black text**.
Selected and disabled fields retain the button background, using bold/dim emphasis
for their state. The colors belong to the palette, not hardcoded drawing logic.
Resolve the connection on every draw: Explorer follows the selected server;
queries, Details and reports use their own connection. Read its cached authenticated
login without database queries. Clear the previous text when selection, connection
or focus changes, and preserve the trailing `$` when clipping a long login.

The required palette role already exists: **`theme.Palette.StatusBar`** is the
background, **`StatusBarText`** its foreground, and **`theme.StyleStatusBar()`** combines
them. Reuse these instead of adding a duplicate `StatusBarColor`. Optional palette
roles **`StatusBarButtonBg`** and **`StatusBarButtonText`** control action fields,
falling back to the base status colors when unset. Read the active palette at draw
time so all three rows update together on theme changes. Configuration means the
existing palette mechanism, not a new color-picker UI or config format.

Alt+1..9 activates the displayed position only; an absent position is a no-op,
not a hidden action. Retain existing F-keys and plain-digit text input.
Omit actions with no applicable target/action; disable temporarily unavailable ones.
On narrow terminals, preserve action order: show the fitting prefix, then More as
the last visible item in place of the first remaining action. More contains that
action and the entire remaining suffix in the same order. Do not retain later
priority actions beside or after More. There is no fixed item-count limit;
Help remains visibly first and More appears only when the width requires it.
Inside More, show each action's original number, not new local numbering.
Single-digit numbers retain Alt+number shortcuts; action 10 remains mouse/Enter-accessible.
These shortcuts act only on items in the open menu; numbers
belonging to visible bar actions, absent items, disabled actions or a stale
context do nothing. Mouse and Enter use the same gated callbacks as Alt+number.
Measure visual width with `core.DisplayWidth`.

## Implementation Feasibility Review

**Feasible, but not a menu-only change.** Action handlers and palette roles exist;
footer geometry, routing, context adapters, and status-style rendering need integration.
The following requirements define the implementation and its verification.

| Area | Required implementation |
|---|---|
| Footer geometry | Reserve three rows: status at `h-3`, spacer at `h-2`, menu at `h-1`; content height is `h-4` with the existing top menu. Use shared rectangles for layout, drawing, and hit-testing. |
| Small terminals | Reset footer/action rectangles even on early layout exits; never retain clickable stale geometry or produce negative content bounds. Provide a safe too-small display when the three-row footer and usable content cannot fit. |
| Drawing | Explicitly fill all three rows with `StyleStatusBar`, then draw text and palette-owned action fields. Keep menus, panel overlays, and dialogs above the footer. The spacer must not inherit the screen's default background. |
| Shared control | Reuse tuikit `ToolRow` layout, gates, and overflow behavior. Its current `DrawWithStyle` changes only the bar style: cells still use tooltip/selected backgrounds. Add opt-in numbered status-row rendering/style support in tuikit; preserve existing callers and defaults rather than fork the control in gossms. |
| Mouse routing | Replace the current `my == h-1` message-history shortcut with status-rectangle routing. Consume spacer presses without action. Route menu presses separately, using existing fresh-press, gesture ownership, release, and overlay guards; dragging across the footer must not activate anything. |
| Focus and targets | Derive the menu from actual App focus, not merely the active panel: Explorer may own focus while a query remains active. Keep the query menu for its editor/results subareas. Menu clicks must preserve that context unless the chosen action intentionally changes focus. |
| Properties and navigation | Details does not already have a universal Properties command. Resolve the current node or one valid typed child row to its existing object-menu action; reject stale rows and ambiguous multi-object selections. Reuse parent/Enter navigation guards rather than reconstructing nodes from visible text. |
| Report capabilities | `layout.Panel` has no generic Refresh contract. Adapt supported panels to their existing gated refresh callbacks and use `PanelClosable` for Close. Do not synthesize F5: Extended Events live mode uses F5 to start a feed, not to refresh a report. |
| Live state and overflow | Re-evaluate availability and toggle state on draw and activation. Share action/gate logic between visible items and More; More opens upward or is clamped above the last row. Omitted items are renumbered consecutively in display order. |

If implementation adds an `internal/tui` file, update the ARCHITECTURE package map.
Any tuikit changes require separate library verification; gossms tests do not run
tuikit's tests.

### Verification Required During Implementation

- Check all four contexts, empty Explorer, leaf/folder/schema nodes, Details parent
  focus, stale rows, and reports with and without refresh support.
- Exercise Execute/Selection/Stop transitions, protected transaction completion,
  reconnect restrictions, engine/permission gates, and unsaved-query Close.
- Assert the common base color across status/spacer rows and the menu's numbers,
  gaps, and unused columns; action fields use their own palette roles, including
  disabled/toggled items. Repeat after live palette switches and custom overrides.
- Resize between normal, narrow, and too-small terminals; verify content bounds,
  consecutive numbering, More placement, and removal of stale hit targets.
- Verify status-history clicks, inert spacer clicks, one activation per press, drags
  crossing the footer, and modal/overlay precedence without leaking clicks.
- Run focused gossms/tuikit checks as applicable, then drive the built binary and
  inspect the three-row footer in supported themes; source review alone is not enough.

### Implementation References

- `internal/tui/app.go:386` - layout and footer drawing.
- `internal/tui/app_events.go:235` - mouse routing and gesture lifecycle.
- `internal/tui/app_focus.go:68` - actual focus versus active panel.
- `internal/tui/detail_browser_ops.go:29` - typed Details selections and stale-row checks.
- `internal/tui/xevent_viewer_input.go:19` - F5 is not universally Refresh.
- tuikit `theme/palette.go:10`, `theme/styles.go:87` - existing status colors/style.
- tuikit `controls/tool_row.go` - reusable layout/gates, but cell drawing needs opt-in
  status styling.
- tuikit `layout/panel.go` - panel capabilities; Refresh is not part of the contract.
