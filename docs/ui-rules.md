# UI rules

Rules for `internal/tui` that the code doesn't make obvious — each is a bug
that shipped. `ARCHITECTURE.md` has the reasoning behind the mouse and async
rules. The library-level form of the widget, dialog, overlay and gesture rules
(stated without goSSMS's types) is tuikit's `ARCHITECTURE.md` (`~/go/tuikit`),
which owns them; the entries here say how goSSMS applies them.

## Editor, widgets and grids

- **Modal actions use the retained native ButtonGroup.** Connect, Backup and
  Restore declare stable action IDs, live gates and domain handlers; tuikit owns
  selection, arrow navigation, draw/hit geometry and activation. Bind the actual
  group with ModalDialog.SetButtonGroup, preserving modal FreshPress and popup
  priority. Replace actions on mode/task transitions, not every Draw; completed
  tasks cannot invoke an obsolete Cancel. FormDialog and existing form button
  rows use the same group. SQL, validation, outer field focus and task lifetime
  remain application policy.
  Restore retires its separate Files capture on mode changes and releases it
  before native form dispatch.

- **A path on this machine goes through `App.chooseSaveFile`/`chooseOpenFile`/
  `chooseOpenFiles`/`chooseFolder`**, never `fileDialog().ShowSave` directly: they
  open the desktop's picker and fall back to the File dialog (SSH, no display, no
  zenity, or Options' "Always use the built-in file dialog"). A path on the SQL Server host (backup, restore, attach, certificate and
  key files) keeps `ShowOpenOn`/`ShowSaveOn`. The desktop's picker asks about an
  overwrite itself.

- **A picker callback re-checks what it captured.** The desktop's picker is not
  modal to the TUI, so anything can change while it is up:
  - Capture what the user agreed to (session, database) before the prompt; if it
    differs in the callback, do nothing and say so in the status bar. Still being
    connected is not enough: a confirmed DELETE ran in the database switched to
    under the picker (`QueryPanel.runConfirmed`).
  - Read a dialog's choices in the callback, not before the prompt, and repeat
    their validation there (`GenerateScriptsDialog.script`).
  - Pass `wanted` when the asking dialog can close, and make it identify the
    *showing*, not just `d.Visible`: a sheet closed and reopened under the picker
    is visible too. Compare something each `Show` replaces
    (`import_policy_dialog.go`'s `d.ctx` is the model), or a counter it bumps
    where Apply rebuilds the rows as well (`OptionsDialog.showing`).

- **Follow-up fixes preserve component ownership.** Reusable UI mechanics are
  fixed in tuikit, not patched around in App. SQL, permissions, loading and
  application policy remain in goSSMS.

- **Passive report readouts belong to tuikit.** TempDB uses `PassiveTable`;
  Instance limits use `FactList` for column-major label/value packing.
  Supply formatted rows, fixed widths and empty text; keep clipping, padding,
  clearing and live palette styles native. Neither readout adds focus, copy
  selection or an independent scrollbar to its parent chart canvas.

- **History/Sample sections are native chart compositions.** Declare their groups
  through `ChartSections`, with History Waits choosing its wait panel at narrow widths.
  Sample uses `ChartSidePanel` for the optional Load Factor allocation and
  `StackedBar.Panel` for its proportionally sized snapshot; padding stays native.
  Keep metric ordering, percentage/latency scales and sample timestamps here;
  never rebuild section offsets, panel rectangles or plot hits in the host.

- **Status presentation belongs to native StateRegion.** Connect supplies the
  actual ButtonGroup gap; Backup/Restore supply their available form rows.
  AG composes its refresh child through HeaderBar and keeps the note/error in
  an independent StateRegion. Native code owns fitting, wrapping, clipping,
  spinner/elapsed output and severity styles. The host owns messages, accepted
  timestamps, pause/deferred state, cancellation and animation subscriptions.
  Draw, measurement and animation queries never start work or infer success.
  Supply `StateOptions.State` for an available snapshot; use `Frame` for a pure
  read of current UI-memory state. A supplied `Frame` overrides `State`.
  Activity Monitor supplies a StateFrame snapshot through TabGroup.HeaderNote.
  Native controls own the reserved row and clipping; collector state stays here.

- **Global status separates the query target from the last event.** Read the
  active query tab's profile or server and database on each draw, or show that
  it is connecting or not connected. When both do not fit, the event takes
  priority; the query header still shows the connection. Tab changes must not
  replace the last status message or add an entry to status history.

- **Properties selection bindings belong to tuikit.** Use `StaticBlock.BindGrid`
  for selected-record readouts and `BindGridSelection` for composite readouts;
  project source indices, and clear composite content on `-1`.
  Permissions/Securables compose native `FilterGrid` rows, not parallel filtered
  arrays or selected indices. Filtering selects the first visible item; source
  updates retain a still-visible typed identity. Keep permission catalogs,
  pending-edit caches, loaded column targets, write gates and Apply order here.
  Files and Extended Properties have distinct Add-draft semantics; do not force
  them through a list editor that commits the current draft before Add.

- **Native single choices own presentation and dispatch.** AM rates, Replication,
  Query Store and Fabric bind `containers.ChoiceSelector` to accepted values.
  Fabric hosts `ChoicePicker` for clipping, drawing and fresh presses.
  Refresh inline spans before native row layout during Draw or explicit rebuilds.
  Input uses painted geometry, not a relayout from unpainted status text.
  Invalidate bindings when
  leaving a source or owner, not on Draw or when a click first focuses a panel.
  Query Store drill entry and exit both retire bindings: a nil/drill/nil round
  trip otherwise revives old category-list actions despite context checks.
  Query Store's native HeaderBar names the current report above the two
  ToolRows and uses the same focus style as the workspace tab.
  Recreate popup button bindings before painting after invalidation; retained
  retired tickets leave controls disabled after an owner round trip.
  Keep timers, SQL, eligibility, same-value policy and reloads in the host.
  Connect Authentication/Encrypt/Theme, Profile Allowed Operations and
  Backup/Restore database/compression/history choices use
  `widgets.BindDropDown` on their actual persistent fields. Native binding owns
  option labels and typed index/event mapping; the child owns the only selected
  index and immediate browsing. Keep auth gates, unknown encryption/default
  policy, ceiling validation and persistence here. Do not overwrite a bound
  child's items or callback independently, or mirror its draft selection.
  Compression's server-default annotation uses native `RefreshLabels`, not
  save-index/relabel/restore-index. Restore offers actual backup records; a
  present nil means the restore plan, while absence means no offered source.
  Keep uncapped plan history, restorable filtering, caps and restore SQL here;
  do not keep a parallel history projection or infer the plan from row zero.
  Backup/Restore radio fields use `widgets.BindRadioBox` on the same actual
  children. Offer backup actions, recovery states and relocation modes directly;
  select and gate by value, not row number. Native binding owns option snapshots,
  labels and index/event/eligibility mapping, not a second selection. Source
  replacement silently resets option gates without releasing the original held
  press. Keep refusal reasons, Full fallback, file/history meaning, standby
  validation, paths, plan policy and SQL here; no parallel recovery/relocation map.

- **Native checklists own draft and refresh state.** Log Select Files uses
  `containers.ChecklistSelector` in staged mode; XE Columns and Grouping are
  controlled live bindings. Do not retain another pending selection in the
  viewer. Log keeps unlisted Type+Num refs until Clear/Select All/Read and
  reseeds accepted refs on reopen. XE keeps nesting order, last-column refusal,
  configuration saves and source identities in the application. Plain trailing
  actions retain their closing/keep-open behavior through the existing menu.
  XE checks and last-column refusal use `visibleColumns()`: raw saved flags
  can hide everything, while a paused grid's `columns` can lag new field defaults.

- **Native group bindings own disclosure UI.** XE supplies group state and
  expansion callbacks through `controls.GridGroupBinding`. Keep glyph labels,
  group keys and press hit testing in tuikit, using the actual grid's gutter
  and aggregate clipping. Domain grouping, aggregates and typed keys stay here.

- **The framed workspace owns child activation.** App supplies region focus
  through `PanelManager.Focus`; native tab selection propagates that focus to
  the selected child. Do not follow either operation with a direct child
  `SetActive`. Shared App fixtures must use the production framed manager.
  The framed manager's `Focused()` is the only root selection bit (true: the
  panels, false: Explorer); App keeps no mirror field and no root FocusGroup.
  Production changes it only through `focusPanels` (`explorer.Focus(false)`,
  then `panels.Focus(true)`) and `focusExplorer` (`explorer.Focus(true)`,
  `panels.Focus(false)`, then `showExplorer`). Layout, draw, modal changes and
  an undersized start never reapply it; deferred checks snapshot it as a bool.

- **Nonmodal child focus belongs to `core.FocusGroup`.** Plan Compare, Query
  Store, Replication Monitor, Always On and object Details bind actual children
  and visibility predicates. Do not retain parallel focus flags or synchronize
  focus in Draw. The host chooses boundary wrapping/Explorer handoff, not Tab
  index arithmetic. Form keeps first refusal for row traversal; source editors
  reserve plain Tab for outer traversal. Use `core.TabDirection` for both
  reverse-Tab encodings without taking Ctrl/Alt chords.
  Multi-grid panels use those same registrations for overlays, clipboard
  targets, cancellation and release delivery. Object Details also binds its
  definition/summary/tab children to native overlay and release routing while
  retaining its viewer-only clipboard policy. Do not keep parallel child lists
  for those capabilities. An inactive panel exposes no retained clipboard
  preference. Other flat compositions use `core.ReleaseMouse` in popup-priority
  order, with hidden-child resets kept outside the visible composition.
  Gesture ownership, wheel policy, SQL commands and deferred readings remain
  with their existing owners.

- **Tuikit resolves grid Copy, not the App dispatcher.** Use
  `core.ClipboardCopyText` for delivery and `core.ClipboardCanCopy` for menu
  availability. DataGrid's additive `ClipboardCopySource` gives viewer text
  selection priority, then copies native cells, blocks or marked rows in display
  order. An unselected viewer retains the cell fallback. Empty cells can copy
  empty text; empty grids cannot copy. Existing viewer-only selection methods
  and GridRow's row/cell fallback stay unchanged. Normal protected-text refusal
  still applies. goSSMS owns target selection, OS/OSC52 delivery and status.
  Explorer focus must not expose an inactive panel's clipboard target; modal
  fields and an owned panel popup retain their normal priority.
  Delegate panel ownership to `PanelManager.FocusedClipboardTarget`, not directly
  to `ActivePanel`: its native tab dropdown owns input without a text target.
  An inactive GridDetailView must not expose its retained filter preference as
  a clipboard target. Its owned value popup takes clipboard priority without
  exposing the ordinary grid as a target after the popup closes.

- **User Details is read-only SQL catalog information.** Reuse gosmo's user,
  role, permission and schema results; do not infer effective access or expand
  external identities. Explain direct memberships, column exceptions and the
  schema/database-role ownership scope above the grid. Preserve partial
  results with visible unavailable rows, and do not cache partial failures.
  Reload identities use securable/column/permission or ownership kind/name,
  never a repeated scope label or a deletable object identity.
  Tabs own their entire mouse gesture. Ctrl+PgUp/PgDn also reaches tabs in
  narrow panes, where the strip shows the active tab's number and name.
  User, Login, Database Role and Server Role Details share native and Fabric
  Activity Monitor's palette-aware tab chrome;
  inactive tabs and the empty row above them use the same section background.
  Scope summaries use two concise authored lines, 125 +/-15 characters total.
  Use `core.WrapParagraphsLimit` with the available width and row count to
  reflow narrow panes and mark omitted text with an ellipsis. Both rows share
  the explanation background across the full pane width, including blank
  space, so metadata starts at the same height on every tab. Full scope and
  keyboard guidance stays in F1; Ctrl+PgUp/PgDn changes inner Details tabs,
  while Ctrl+Shift+Left/Right changes panels.
  All four principal families declare retained children through tuikit
  GridTabs over TabGroup: four User pages and five pages for each other family.
  General and Login Status borrow actual read-only Forms through GridTab.Content;
  GridTabs constructs DataGrids for the other list pages. Form owns property
  wrapping, measurement, navigation, scrolling, previews and full-value Copy.
  Keep the Form instance on same-record refresh and use SetRows to retire old
  input while retaining positional row focus and scroll. New principals get new
  Forms. DynamicNote presents loading, empty, error and partial-read status;
  accepted errors remove old fields. No hidden property grids remain.
  GridTabs binds source-change cancellation to
  TabGroup; DataGrid owns optional native sorting/keyed refresh. Inject its
  HeaderBar through GridTabsOptions rather than setting header row flags.
  Update actual list-page `Grid(index)` controls with DataGrid's data/status/error
  APIs; borrowed-content pages return nil. GridTabs does not mirror child data.
  Its source hook protects direct grid setters too; cancel page input before
  replacing borrowed content data.
  The selected page never comes from a hidden grid. Keep data acquisition and
  generation/cache guards in the shared principal binding, not in the control.
  Embedded/root and standalone pseudo-folder loads retain their flat read-only
  path. Source lower tabs host one persistent embedded DetailBrowser
  through TabGroup.SharedContent; active page identity comes from ActiveIndex,
  never a hidden selector grid. The group owns lower-child layout, rendering,
  input and overlays; the host retains the definition/splitter and its two-stop
  focus eligibility through FocusGroup. Columns/Parameters/Used by reuse existing folder loaders and cache guards.
  The existing sqlText/tabs configuration selects this composition for View,
  Procedure and all Function variants, including Fabric external functions;
  do not keep a parallel host or introduce object-type exclusions.
- **Query Results hosts all lower views in one persistent TabGroup.** Result
  pages borrow the existing grid or text editor; Messages and Estimated/Actual/
  Live plans are actual explicit children. ActiveIndex is the only selection
  authority. TabGroup owns drawing, geometry, input, overlays and clipboard
  routing; its footer is suppressed for the grid's own status row. Keep Query's
  editor/results focus ring with ContentFocusOnly and offer HandleNavigation
  while the SQL editor has focus. SQL execution, typed sorting, exports, message
  activation and async result/cache guards remain application policy.
- **Login Details reuses the User/Role tab host.** General, Server
  Roles, User Mapping, Permissions and Status are read-only; Properties still
  targets the owning login. Membership is direct, with implicit public; mappings
  are SID-based and may skip inaccessible/offline databases. Missing mapping
  rows do not prove absence or effective access. Permissions contain only
  explicit SERVER entries, not login/endpoint securables or inherited/fixed-role
  rights. Password status is N/A for non-SQL logins; last visible login is not
  login history. Keep good rows when related reads fail, mark them unavailable
  and do not cache partial failures. Reload keys are permission/grantor and
  database/user, not mutable state, schema or role lists.
- **Server Role Details reuses the User/Database Role tab host.**
  General, Members, Member of, Permissions and Ownership are read-only;
  Properties targets the owning server role. Membership is direct without
  nested-role or external-group expansion; public lists visible logins
  implicitly. Permissions contain only explicit SERVER entries, not
  login/endpoint securables or inherited/fixed-role rights. Ownership lists
  owned server roles only. Catalog visibility applies; retain available rows,
  mark failed reads Unavailable and do not cache failures. Reload keys are
  permission/grantor and ownership kind/name, not mutable state or owner.
- **Reports share fixed footer actions.** Every report in the right pane uses
  Close, NewQuery, ObjectExplorerDetails and Refresh at buttons 2 through 5,
  between Help and Quit. Unsupported actions stay visible but disabled,
  regardless of engine or Explorer visibility; other pane contexts stay separate.
- **Footer fitting belongs to ToolRow.** Declare full labels and `Shorts`, then
  use `LayoutCompact`; do not keep another display-width candidate search here.
  Ten-slot placement, captured application context and live action eligibility
  remain goSSMS policy. Overflow keeps the original row, not the next redraw.
- **Table/Schema summaries use Form/StaticRow.** Build the
  small Form when accepted summary data arrives, not on Draw or resize. The
  host owns splitter placement and declares summary/content focus stops; Form owns row
  rendering, navigation, scrolling and clipping to the summary rectangle.
  Enable only `SetAutoLabelWidth(true)`: the widest static label plus one space,
  clipped in a narrow pane so the values keep a readable column.
  Form's default hover preview shows up to 300 value characters only when some
  content is clipped, not when wrapping still leaves the whole value visible.
  Standard wrapping, dialog styles and browsable focus replace the old custom
  layout and Alt+Up/Down shortcut. Retire held input before
  replacing the child with Form.CancelMouseDrag, retaining its row/scroll state.
  The host still retires its outer gesture; hover-leave uses ReleaseNowhere.
- **Table/Schema folder tabs host the existing browser.** Properties spans the
  upper region; a native `TabGroup` below the splitter places, clips, draws and
  routes the one persistent embedded `DetailBrowser`. Accepted folder metadata
  supplies labels and typed page identities, including version/edition gates;
  no hidden selector grid chooses the active page. Preserve native selection
  during loading and restore it by typed identity when folders are reordered.
  `ContentFocusOnly` keeps the strip out of the outer focus ring. Ctrl+PgUp/PgDn
  switches folders without moving focus; a strip click focuses lower content.
  Existing SQL, shared table-column work, caches, refresh, actions and cleanup
  remain application policy. Drawing and resizing never load data.
- **Execution Plan hosts its inner pages in one native TabGroup.** Plan/Tree
  share a real operator child containing one native vertical Splitter and Form.
  XML is the actual editor; Summary is the actual full-width DataGrid.
  ActiveIndex owns selection, and the group owns strip/tools/body geometry,
  drawing, child focus, input, overlays and clipboard routing. Empty/error
  messages hide the covered XML caret only while PlanView owns focus.
  There are no bottom modes. Merge only proven direct-RelOp aliases
  using exact literals; keep other ordered occurrences in the Form's visible
  Additional XML attributes section. StaticRow bindings exclude SectionRows.
  Keep missing-sample live fields stable, update values without rebuilding,
  and never substitute parsed Actual counters for absent live samples.
  Form owns content clipping, wrapping, row focus, scrolling, copy and passive
  value previews. Use Form.CancelMouseDrag for child lifetime cancellation;
  keep operator gestures inside the shared child and common-header gestures
  in PlanView. Tree supplies visible depths to core.TreePrefixLayout.Prefixes,
  as Block does; tuikit owns sibling connectors and ancestor continuation.
  Rebuild prefixes with visible rows, not drawing or live metric changes.
  Keep plan traversal, collapse and selection here; PrefixColumns remains
  the shared reveal and expander-hit geometry.
  Tab/Backtab uses only native strip/content stops. Enter reveals
  Properties, including at narrow widths; Escape returns to the operator.
  Ctrl+PgUp/PgDn remains outer Query Results navigation.
  Inner focus is one `findSelected` bit plus the operator page's own side
  (Surface/Details); there is no PlanView selector or FocusGroup. Find is
  selectable and owns the clipboard only when its row is allocated and at
  least 10 columns wide; otherwise the prior side keeps focus. A positive-width
  one-row operator slot normalizes Details to Surface before choosing the
  splitter state. Properties' header and Form are allocated together only with
  positive width and at least two rows. Plan install, inner tab change and
  statement stepping return to Surface; SelectNode and same-plan live
  snapshots keep the side. Properties/Summary captions are `controls.HeaderBar`.
  Visible tabs/toolbars expose commands without an Actions aggregation or legacy
  letter/digit aliases. Persistent native ToolRows own button geometry, gates
  and overflow. Commands, statement arrows and the missing-index banner use
  mouse activation, without additional keyboard stops. The host supplies
  actions and the shared popup, not another cell index. If shrinking removes
  content, the native group exposes only its remaining strip. Native Find input owns its
  editable clipboard target; adjacent Previous/Next buttons are
  disabled without matches. The existing Save/Compare context menu also copies
  the selected operator, independent of the right-click location, and the focused
  property value when a visible Form row is eligible.
  Summary borrows preorder nodes, freezes one live sample on entry/Refresh,
  labels its acceptance time and uses native DataGrid typed prepared sorting,
  cell copy/menu/viewer and SourceRow-based operator navigation. Compatible
  snapshots refresh once through SetSortedViewPreservingView; keep the typed
  comparator, snapshot eligibility and missing-column fallback in PlanView.
  Retire Summary child capture through DataGrid.CancelMouseDrag, not synthetic
  releases; its native TabGroup discards held input until the physical release.
  Plan/Tree retain independent viewports; Tree live facts are inline rather
  than a pinned column with synthetic overflow. Selected graph cards retain an
  explicit live-state label. Source replacement/hide/resize retires original
  held input and overlays; ordinary live polls do not dismiss inspected popups.
  Form.DismissPreview clears passive hover on external keys without synthetic
  mouse releases. Native TabGroup/PanelManager retain right-press ownership
  across page/panel changes so physical release restores the original child.
  Full-operator copy, source XML saving and host capabilities stay application
  policy. F1 owns the keyboard reference.
- **Log/XE use real native child composition.** `containers.GridDetailView`
  owns toolbar/grid/readout/splitter geometry, clipping, focus and captured
  child routing, plus the optional Log filter field. `InfoPane` owns the
  identity/width text cache and scroll bounds. The native composition binds
  `DataGrid.OnSelectRow` to its details-scroll reset; do not
  infer selection changes around separate key/mouse calls. Held row-selection
  drags and same-row Ctrl marking reset details in both viewers. Ordinary
  same-row presses and horizontal navigation preserve scroll. Programmatic
  setters are silent: keep explicit Log filter and XE Find resets. XE retains
  its pre-click row only to distinguish group selection from label activation;
  group glyphs still toggle immediately.
- **XE hierarchy is a borrowed typed projection.** `HierarchyProjection`
  owns visible rows, expansion and nearest-visible-ancestor resolution.
  Keep grouping/aggregates, row labels, input meaning, feed/overlay catch-up
  and follow-tail eligibility in XE. Capture the typed anchor before changing
  mutable rows or grouping mode, and pass it through regroup instead of
  recapturing from the reinterpreted source. Preserve native keyed columns and
  `DropLeadingRows`, and distinguish same-row refresh from a changed-row
  selection collapse. Restore XE domain status after every grouped source
  replacement, including expansion and Find/bookmark ancestry opening.
  DataGrid deliberately resets a replacement source's status to its row count.
- **Details property emphasis is semantic, not selection.** `detailRowSource`
  marks both cells of `Name`, `Size`, `Size (MB)` and `Size on disk` only in
  Property/Value records through `CellEmphasisSource`. `GridEmphasisText` owns
  the color; do not check theme names or embed color escapes in raw values.
  Query Store report names also use this role, keyed by the current node and
  report registry; descriptions and state metadata stay ordinary. Other object
  lists and fixed folders stay unmarked; reloads retain classification.
- **Details keeps fixed subfolders in flat and grouped lists.** Tables reuses
  `tableSubFolders`, including its edition/version and external-presence checks;
  Views and Stored Procedures keep their system folders. Folder figures stay
  blank, and table aggregate writes offset past them. Grouped lists retain
  typed folder and schema-group identities without making either deletable.
  Schema-specific lists exclude those fixed folders. Drill matching must use
  an installed row identity exclusively: a schema and a fixed folder can
  share the same label.
- **Schema Details' virtual lists share write invalidation.** Their keys include
  the schema, unlike database-level folders. Both folder refresh and Properties
  Apply must invalidate the affected lists; principal writes also invalidate
  schema owner and permission metadata. Reuse `schemaDetailDependsOn` and
  `principalDetailDependents`, not a separate refresh event.
  Schema permission reload keys include principal, permission and grantor,
  never mutable permission state.
- **Databases Details keeps the tree's fixed folders.** Share
  `databasesSubfolders`: System Databases requires a visible system/distributor
  database; Database Snapshots is omitted on Azure engines. Determine folder
  presence before filtering user databases. Folder rows have blank non-name
  cells. Sizes come from one server-wide `sys.master_files` read
  (`DatabaseSizes`), never a query per database, written past the folder rows;
  a database it does not cover, or an engine without it (Azure SQL Database,
  Fabric SQL Database, Synapse), shows N/A. On Fabric DW the folder columns
  are Name, Created, Collation and Compatibility. A warehouse's Details keeps
  its navigation folder rows, then only Name, Create Date, Collation and
  Compatibility Level. Always On labels are tree-only, within a budget.
- **Fabric DW Tables Details skips aggregates.** The shared Tables listing
  skips the row-count and space reads and shows N/A.
- **Object Explorer database marks.** The active query tab's database is drawn
  current (`TreeNode.Emphasis`); the database the selection is on or inside is
  bold (`TreeNode.Bold`, colours kept), visible while the tree is unfocused.
  Both are synced after each event (`syncActiveDatabase`), never in Draw.
- **Database state and Refresh.** Object Explorer Refresh (the tree's F5 or
  menu, not the Details title-bar Refresh) on a database or snapshot node reads
  its state first, then reloads once (from the old state if the read failed),
  and always asks that database's access again. A database's Details reads its
  fresh state too; only the current Details run, with no Refresh of the node
  pending, makes the tree take a changed state, in either direction. An ONLINE
  Details read asks a cached access denial again and reloads the tree's
  children. RECOVERING is transient (an AUTO_CLOSE database waking): Details
  shows it as the State but keeps the tree's folders, the tree keeps its state,
  that Details answer is not cached, and an access denial probed meanwhile is
  dropped. An ONLINE Details read reloads a tree node showing an access-denied
  leaf. An offline node is not probed for
  access on selection (HAS_DBACCESS reads 0 there). Refreshing Databases,
  System Databases or Database Snapshots asks the listed databases' access
  again. Details skips DiskUsage unless the row is ONLINE.
- **Details folder prefixes are display-only and palette-owned.**
  `GridFolderPrefix` is `/` in MC Retro and empty in other built-ins; never
  gate on the theme name. `detailRowSource` implements `CellPrefixSource` for
  fixed folder types or marked Property/Value folder rows matching `nodeKinds`.
  Object names, schema groups, cached rows, sorting, copy and drill identity stay
  raw. Query Store report leaves are the explicit exception: emphasize their
  names but never prefix them as folders. Read the live prefix and refresh
  column widths when it changes.
- **Details parent navigation is chrome, not data.** A palette's
  `GridShowParentRow` replaces the separator only in grids with `OnParentClick`;
  only MC Retro enables it by default. Details wires that callback and
  `CanNavigateParent` once, reading the current live node at activation.
  Select its actual `Parent` through TreeModel, letting normal selection update
  Details; never prepend navigation into rows or fetch Details a second time.
  Server-root, retired and disconnected clicks are inert. The grid owns the
  parent press through synchronous and asynchronous source resets to release,
  including release taken by an overlay. Exception: an External Data Source
  folder listing sets the grid's ShowParentRow in every theme; /.. goes up one
  folder (extUp) until the Location, then selects the tree Parent. While a
  folder loads (no extRoot yet) /.. is inert.
  Outer input owners call `ResetParentClickPair` for keys and fresh presses
  consumed outside the grid. `ParentRowAt` shares the rendered hit area with
  App, so inert root chrome does not steal Explorer focus.
  Keyboard focus uses the same rendered-parent setting, not a theme-name gate:
  plain Up from data row zero focuses the parent, Enter activates it, and Down
  returns to the first data row. Parent focus reports no data selection, so
  clipboard/value/object actions cannot use the remembered data cursor.
  Same-view reload/reorder keeps chrome focus: restore its data position with
  `SetCursorCell`, not `SetSelectedCell`. A new object/plain source replacement
  still resets it.
  An empty source automatically selects visible parent chrome, so Enter needs
  no preceding Up; a newly shown populated view starts on its first data row.
  At selector H=3, visible parent chrome remains keyboard-reachable without
  exposing the remembered hidden data cursor; DataGrid owns this focus/key
  normalization. App only gates hidden grids without visible parent chrome.
  Never send a focus-establishing
  key through an open grid overlay: defer it until dismissal, then normalize
  only if the same pane still owns the view.
- **Undersize App input is gated centrally.** Below 20x5, draw the resize hint
  and route only Escape/Ctrl+Q. Clipboard target resolution must also reject the
  size, not only its shortcut, because terminal/async paste bypasses key routing.
  Cancel old mouse ownership without completing a drop, and require release
  before a press spanning the undersize screen can activate grown controls.
- **Details Enter shares child drill-down, not cell editing.** Let the grid
  handle overlays and parent Enter first, then invoke `OnRowEnter` for a valid
  data cursor. Require an installed row and a live same-tree node capable of
  children before the existing `drillIntoRow`, independently of the parent-row
  setting. Never use `OnActivateCell`: it makes the grid editable
  and changes single-click/block-selection behavior. Enter on a property row
  does not open Show Value; only double-click keeps that fallback. Both routes
  must share the installed-row, live-node, connection and child-capability
  checks; bypassing them lets stale rows drill during refresh and swallows
  Show Value on leaf report rows.
  After selecting the child, use the tree's default activation, including when
  the child list loads asynchronously. This opens the full Query Store/log/target
  viewer and preserves Profiler launch gates without duplicating its dispatch.
  Plain tree selection still shows the Details preview; report data rows keep
  Show Value. Mixed Extended Events rows carry typed target identities; event
  rows never drill, even when a label matches a target.
- **Block tree branches are decoration, not session identity.** Keep SPIDs raw
  through `CellPrefixSource`; Show Value, copy and command generation must not
  include branch glyphs. Terminate only a validated positive session ID after
  reading its current identity and asking for confirmation, never copied or
  decorated cell text. Require one selected row, not merely the cursor: a
  Ctrl-click can deselect the cursor row while leaving a different row marked.
  The returned identity must name the requested SPID. Refresh after KILL;
  do not merely hide the selected row.
  Keep that refresh pending if another read is in flight: its older snapshot
  does not verify the termination.
  A missing fresh identity may mean visibility or scope changed, not that the
  session ended. Refuse termination and refresh without claiming it ended.
  Keep the pre-confirmation lookup latest-only across the monitor's tabs;
  abandon it when leaving the tab or panel, and never replace an open question
  with its delayed result.
  Re-read the same scoped identity after Yes, before KILL: refuse if lookup
  fails or the confirmed login/host/program/database/client identity changed
  while the dialog was open. Live request/counter changes are not identity
  changes. This metadata check is not an atomic server-side session handle.
- **Fabric preserves every distinct session/blocker edge.** Requests sharing
  that pair may use the longest-waiting representative, but another blocker
  must not disappear. Expand a session's descendants once; every occurrence
  still carries its real SPID. Classify cycles using the complete session
  graph, including non-representative waits.
  Native and Fabric Block share amProcTab and blockGridRows: wait explanations,
  clipped-value previews, raw SPID/resource copy, wait-time formatting and SQL
  Show Value use the same presentation. Keep platform-specific reads,
  permissions and supported actions separate, not a second presenter.
- **Unwrap only the Block report's native XML SQL envelope.** The monitoring
  procedure contains its own `?>`, so SQL Server can serialize the remaining
  text with an escaped final `--?&gt;`. Decode only that XML text tail, once;
  SQL literals inside the processing instruction must stay literal. Preserve
  malformed/unrecognized envelopes, Fabric's plain text and the server result.
- **Block wait resources stay raw.** No resource tooltip, metadata lookup or
  object-name cache: metadata reads can themselves block. Copy and Show Value
  retain the full resource. Wait-type hints name the requested lock, briefly
  explain its compatibility and identify the direct blocker without inferring
  which lock that session holds. Resource prefixes and explicit lock attributes
  can refine the wording without resolving IDs. A lock-manager partition is
  not a table partition; a queued schema-change request can also delay readers.
  An ALTER TABLE waiting for Sch-S needs a stable definition; Sch-M serves the
  schema change itself. Do not infer the operation's full execution phase.
  Compatibility describes other sessions, not a ban on its own ALTER.
  Distinguish an object's definition from an entire named SQL schema.
  State one-object scope only when an OBJECT/OBJECTLOCK resource confirms it;
  METADATA may have a different or broader scope. Describe the metadata resource
  without guessing its owner. Do not insert fixed catalog-view examples into key
  wait hints: a KEY may hold table data or catalog metadata, regardless of the
  table/view named in the SQL text. Never imply Sch-M leaves data access free.
  PAGE may mean a data or index page; intent locks do not themselves reserve a
  row. Describe a requested lock as waiting, not already granted. TID waits end
  when the transaction commits or rolls back, not when its session disconnects.
  APP/APPLICATION/applicationlock resources coordinate application work, not
  table data or object definitions. Explain their mode compatibility without
  guessing their business purpose or transaction-versus-session ownership.
  Command-specific hints match requested lock, command and resource family.
  Prefer the active request's command; only missing/EXEC/EXECUTE commands fall
  back to a short, unambiguous single SQL statement, never keywords inside
  comments or strings. Unknown commands and ambiguous batches keep general hints.
  Add a portable workload example in
  `todo/sql/workload-with-blocking.yml` for every specific template; physical waits can differ
  by engine and isolation.
  Block declares per-cell `CellAltTextSource` metadata: explanations on hover,
  ordinary values only if clipped, resources suppressed. DataGrid owns hover,
  visible bounds and preview limits (300 characters by default for this API);
  raw values, Copy and Show Value remain complete. Other pages are not migrated.
- **Share tree-prefix rendering, not input policies.** Object Explorer's MC
  themes use `core.AppendTreePrefix`; Plan Tree and both native/Fabric Block
  use `TreePrefixLayout.Prefixes` to derive connected branches from depths.
  Keep each view's existing indentation. Native Block decodes report prefixes;
  Fabric supplies visible traversal depths. Edge/cycle policy stays in goSSMS.
  Missing ancestors in a rooted partial report have no continuation bars;
  their appearance must not depend on a previously rendered subtree.
  OE hit areas follow `PrefixColumns`; Plan shares only rendering and keeps
  row-based hit-testing. Distinct click/Enter policies remain.
  OE's `/Name` decoration is projected in Row, never stored in explorerNode.label.
  MC profile roots use `/ Profile (server)` without an icon in every icon style;
  roots stay at the first inner column; their child connectors start one column
  to the right of `/`, preserving the fixed branch gutter. Below that level,
  connectors remain beneath their parent's first content character.
  MC Symbols keeps `/` on fixed folders and glyphs on objects, including schema
  groups; Portable keeps `/` on expandable rows without icons.
- **Read colours from `theme.Active()` (or a `theme.Style*()` call) at draw
  time, never once at construction** — Options switches the palette live
  (Dark/Light/Classic/Midnight/Midnight Blue/Norton), and a style captured earlier keeps the old theme. The editor
  highlighters did exactly that until they built their styles per call. A
  palette switch must also go through `applyColorTheme`
  (`options_dialog.go`), which resets the screen's default style and `Sync`s:
  cells drawn with no background (chart gutters) otherwise keep the old ground.
  Grid/property-viewer column bars use `core.GridVerticalSeparatorRune()`, which
  reads the live palette and falls back to ASCII for unset or invalid glyphs.
  Query result grids and Details read `ShowGridTrailingSeparator` at draw time;
  Details also reads `ShowGridLeadingSeparator`, though it draws nothing there
  while the grid is flush against the panel frame (`SetFrameEdges`, § Panels),
  nor does a trailing bar its width puts on the frame. MC Retro and Norton set both false;
  the other built-ins keep both true. Query results retain their row-number
  gutter's bar. `GridHeaderJunctionRune` joins column bars to the horizontal
  line below headings: all built-ins use `┼`; zero or invalid glyphs keep the
  plain line in custom palettes. Parent navigation rows remain unchanged.
  Intercell bars and MC Retro's `│`
  remain palette-owned. Widths, resize handles and copied data are unchanged.
  Current-line shading uses `StyleEditorCurrentLine`; inactive grid selections
  use `StyleGridInactiveSelected`. Their separate background roles inherit
  `GridRowAlt` only when unset; never read that row colour directly for highlights.
- **Pick the foreground that belongs to the ground** — on `DialogBg` use the
  `Dialog*` foregrounds (`DialogText`, `DialogTextDim`, `DialogLine`,
  `DialogAccent`, `DialogError`, …), on `MenuBar` the `Menu*` ones, on
  `GridHeader` `GridHeaderText`; text on an accent ground (`BorderActive`,
  `TreeSelected`, `GridSelected`) is `SelectedText`, not `color.White` (a
  tree selection has its own pair, `StyleTreeSelected` or
  `StyleTreeCurrentSelected`), and a ground with its own text role uses it
  (`StatusBarText`, `ButtonActiveText`, `MenuSelectedText`, `EditorMatchText`,
  `GridStatusText`, `AlertText`). An `AlertDialog`, a `TextDialog`, a dialog
  section heading, a tree's title, an editor's completion popup and a
  property form inside a panel (`Form.SetPane(true)`) have their own roles
  (`StyleAlertDialog*`, `StyleTextDialog*`, `StyleDialogSection`,
  `StyleTreeCaption`, `StyleCompletion*`, `StylePropertyPane*`) that fall
  back to the dialog/panel ones. Open-menu labels use `StyleMenuBarOpen`;
  plain popup labels/shortcuts use `StylePopupMenu`/`StylePopupMenuShortcut`,
  which inherit legacy menu roles when unset. Selected/disabled popup rows use
  `StylePopupMenuSelected`/`StylePopupMenuDisabled`. A right-click menu calls
  `ContextMenu.MarkContext()` after `Show` and draws (with its submenus) in
  `StyleContextMenu*`, which fall back to the popup roles; drop-downs, choice
  lists and menu-bar pull-downs stay unmarked. White on the mc themes' cyan status bar, grid selection
  and focused button read 2.9:1, as does Classic's white-on-#3399FF selection
  (SSMS 2012's own); Norton keeps Norton Commander's measured pairs (white on
  light grey dialogs, white on cyan menus) under documented contrast floors. A new `theme.Style*` function goes in `styleFuncs`
  (`contrast_test.go`) so `TestEveryStyleMeetsTheContrastFloor` checks it in every
  palette; a list highlight on a `MenuBar` ground is `StyleMenuSelected()`, not
  `StyleSelected()`. Dark and
  Light set each pair equal, so a mismatch only shows in the mc themes
  (panels blue, dialogs light grey, menus/selection cyan), Norton (likewise)
  and Classic (navy
  status bar, blue-grey menu bar, #F0F0F0 dialogs on white panels):
  `p.Text` on `DialogBg` is grey on grey, `StyleSelected` in a menu vanishes.
- **Build a style with a `theme.Style*()` helper, or `theme.On(bg, fg)` for a
  pair no helper names** — never `tcell.StyleDefault.Background(…).Foreground(…)`
  inline in new code (tuikit has none; `internal/tui` still carries older
  ones). A pair repeated across files earns a named helper (and a
  `styleFuncs` entry).
- **Fill a `core.Buffer` with a styled ground before rendering a chart onto it** —
  `NewBuffer` starts every cell colourless and `Blit` copies cells as they are,
  so whatever a render leaves unpainted (Activity Monitor's column gutters, the
  corner under each Y axis) shows the screen's default ground as a strip, and
  `core.DimArea` skips it, leaving it bright behind a dialog.
- **Seed `QueryPanel.savedText` through `qp.markSaved()`, never from the string
  passed to `SetText` and never by assigning it** — `markSaved` reads
  `editor.Text()` and drops `Dirty`'s per-version cache, which a direct
  assignment leaves answering for the old baseline. `SetText` normalizes (tabs, CRLF, invalid UTF-8 →
  U+FFFD), so seeding from the source marks the panel dirty on open and the
  prompted save rewrites the file — `File > Open` once turned a UTF-16 script
  into U+FFFD-laden UTF-8. Text files go through `decodeTextFile`/
  `encodeTextFile` (`text_encoding.go`, over gokit's `textenc`, the decoder
  the command line's `--file` shares): encoding **from a BOM only** (never
  guessed: Windows-1252 is the user's pick, File > Reopen as Windows-1252, and
  `QueryPanel.fileLossy` makes Save ask before replacing undecodable bytes), and the *majority* line ending preserved (`textenc.DetectEOL`:
  LF, CRLF or CR) — the editor folds CRLF and lone CR on load, and testing
  mere CRLF presence rewrote a mostly-LF file over one stray CR.
- **Auto-indent lives in the `KeyEnter` branch of `editor_input.go`, never in
  `insertNewline`** — `Paste`/`blockPaste` call `insertNewline` per line, so
  indenting there staircases a paste. The branch reads `blockEditing()`
  *before* `deleteSelection` (which clears it), and the spaces go under the
  existing `pushUndoLocal` so one Ctrl+Z undoes the Enter. T-SQL's rule
  (`SetIndentRule(sqledit.IndentRule(e))`) adds a level when the text left of the cursor ends with `(` or has
  `select`/`from`/`where` as its **last token** (not "line starts with", which
  drifts right per clause), never when it ends in a comment, literal or quoted
  identifier; on only for T-SQL editors
  (`QueryPanel.setLanguage`, with the other T-SQL-only editing rules).
- **Call `Editor.SetIndentWidth` at construction, before any `SetText`** —
  `SetText` expands tabs at the current width and `savedText` is seeded after,
  so a later width change reads as an edit. A runtime change (Options > OK)
  doesn't re-expand text; it pushes the width to every open `QueryPanel`, every
  property sheet's `EditorRow`s (`PropertySheet.SetEditorIndentWidth` — the
  Agent job-step Command box is the one writable non-`QueryPanel` editor), and
  `controls.SetDefaultIndentWidth` (for read-only T-SQL rows built without
  config). A writable editor outside a `QueryPanel` takes `cfg.IndentWidth` at
  construction, from its caller.
- **`HandleKey`/`HandleMouse` return `true` only for events acted on** — never
  "focused, so consumed". `propsheet.Form` falls back to its own Tab/Up/Down
  only on `false`, so an always-`true` widget is a keyboard trap. Check Up/Down
  at list boundaries and Escape with nothing open. **A widget fine standalone
  can trap as a form row; the wrapper translates.** `DataGrid` answers `true`
  to every arrow, which made all 21 `NewGridRow` pages swallow Down/Up at the
  edges and Left; `propsheet.GridRow` snapshots `SelectedCell`/`ScrollCol`
  around the key and reports what moved (changing `DataGrid` would break
  QueryPanel, DetailBrowser, Activity Monitor). Detect movement, never predict
  it — a cursor-less grid scrolls without changing `SelectedCell`.
- **Never `DataGrid.SetData` on a grid being navigated — use `redrawGrid`
  (`prop_grid_helpers.go`), or `resetGrid(grid, headers, rows, row)` when the
  row set changed.** `SetData` drops cursor, scroll and dragged column widths.
  Inside the grid's own `OnSelectRow` it undoes the move, `GridRow` reports
  "not handled" and focus leaves on the first arrow (six sites shipped, rows
  unselectable). Restoring only the cursor isn't enough: `ensureVisible`
  scrolls from zero and pins the row to the bottom. `redrawGrid` wraps
  `SetDataPreservingView` (widths, scroll, cursor — a multi-row selection
  collapses; `SetSourceKeepingSelection` keeps it, only for a rebuild whose
  rows did not move: a new column, appended rows); outside `internal/tui`
  call that directly (`propsheet.ToggleGridRow`) — never hand-roll the pair.
  After Add/Remove/Revert use `resetGrid`, not `SetData` + `SetSelectedRow`
  (which silently drops widths). Packaged idioms: tuikit's
  `propsheet.BindGridDetail` for grid + detail editor (`ListEditor` when it
  also has Add/Remove), plus `BindGridMove` for commit-before-move, visible
  bounds, typed model refusal and preserving redraw/reselection. Job Steps
  supplies `PendingEdits.Swap` over visible edits; Mail also redraws its parent
  profile. Keep unlike Add/New flows and SQL order meaning outside the helper;
  `propsheet.BindCellToggle`/`NewCellToggleGrid` for "activate a cell to
  change the row"; `propsheet.StaticBlock` for a read-only detail block (build
  its rows with literal `propsheet.Static` labels, so
  `TestNoPropertySheetLabelIsTruncated` still reads them) — its `Set()` clears
  every row not given, so a missed row can't keep describing the previous
  selection. A grid with Add
  and Remove keeps its rows in tuikit's `propsheet.PendingEdits`, built by
  `newPendingEdits` (`pending_edits.go`) to compare names under the scope's
  collation: the row type embeds `propsheet.PendingState`, and the list owns
  dirty, visible, revert, add/remove and the name checks the pages each used
  to rewrite. When the page also has a detail form and a name field to add by,
  the UI half is tuikit's `propsheet.ListEditor` (selection, commit before
  the cursor moves, the Add/Remove/Revert flow and its hint) — Resource
  Governor pools and groups, Database Mail accounts and profiles.
- **A detail field with a column in the grid above follows each edit**, through
  `onDetailEdit` (`prop_detail_edit.go`): `BindGridDetail` and `ListEditor`
  redraw only when the selection moves. Use `previewEdit`, which leaves the item
  alone, where the name field also names what Add makes (Files:
  committing each key renames the selected row and Add finds the name taken)
  or where a field holds a number (typing 7 and clearing it left 7 behind).
- **A read-only page's grids browse, so their `OnSelectRow` runs there too.**
  `Form.SetReadOnly` leaves grids focusable and browse-only, and flat rows
  focusable only to be copied; everything else is inert, and the form reports
  clean whatever its rows say. A row that draws flat refuses every edit path
  itself (keys, mouse, Cut, Paste, Select All) — focus reaches it. An `OnSelectRow`
  may fill detail rows (with `SetValue`, never `Edit`) and commit the previous
  row's unchanged values back — but must never open, write or dirty anything
  else on the strength of a selection.
- **Don't rely on a mouse modifier — Shift especially.** VTE terminals
  (xfce4-terminal, GNOME Terminal) take Shift+mouse for their own selection and
  forward nothing. So a Shift+mouse gesture needs a second modifier
  (`extendSelectionMods` in `datagrid_input.go` is `ModShift | ModAlt`) and a
  keyboard route. Key Diagnostics logs mouse events and tells a swallowed
  modifier from a bad binding; tmux cannot (injected SGR bypasses the terminal).
- **`Ctrl+Shift+<letter>` never arrives as `KeyCtrlX`** — tcell folds to
  `KeyCtrlA..Z` only when Ctrl is the sole modifier, so it arrives as `KeyRune`
  with `ModCtrl|ModShift` (Kitty/xterm modifyOtherKeys) or a plain control
  byte (legacy). `core.NormalizeKey` (tuikit; top of `handleKey`, `app_events.go`)
  folds it back, on modern protocols only — anything that must work everywhere
  also needs a function key or Ctrl+non-letter (Connect has F9). Verify by
  injecting encodings with `tmux send-keys -H` and reading Key Diagnostics.
- **An app-wide key with a menu item is that item's `Global: true`**
  (`menu.go`), not a `handleGlobalKey` case: `MenuBar.DispatchShortcut` runs
  it from the `Shortcut` text under the item's own `Enabled`, and a greyed
  item's key reports "<Label> is not available" (`reportDisabledShortcut`).
  `handleGlobalKey` keeps keys with no item and keys that deliberately do
  more than their item (F3, F5, Ctrl+Q, Alt+P — its comment says why). Add
  the key to F1 help too (`TestEveryGlobalShortcutIsInHelp`).
- **Every menu item and toolbar button is context-gated** — never a no-op,
  wrong action or crash on an unmet precondition. Use `Enabled func() bool`;
  the reactive fallback is a guard plus `setStatus(...)` in existing wording
  ("Not connected — use File > Connect", "No active query panel"). A writing
  context-menu item (Delete, Enable, Start, Stop, …) also needs a permission
  `gate`; `TestEveryWriteMenuItemIsGated` enforces it, and its exemption list
  says why for deliberate exceptions.
- **A dropdown row's `OnChange` never gives that same row its items again.** It
  fires on every arrow key while the list is open, and `SetItems` closes the
  list. The condition editor's Field did this through a "show everything"
  helper: the second Down landed on another row. For the same reason, keep what
  a change discards (`policyClause.kept`): browsing past an item is not choosing it.
- **A disabled control keeps its place in the focus ring.** `Button`,
  `CheckBox`, `RadioBox`, `InputField`, `DropDown` share `SetEnabled`/`Enabled`:
  still drawn greyed (`theme.StyleControlDisabled`; `StyleButtonDisabled` for
  buttons, `StyleDialogButtonDisabled` in a `ModalDialog`'s own button row),
  refusing input, but not removed — removal renumbers focus indexes.
  In a property sheet, a control another row switches off uses the row's
  `SetEnabled` (`TextRow`, `SelectRow`, `CheckRow`: greyed, out of the focus
  cycle); `SetReadOnly` draws a row flat and is for a page or panel that cannot
  be written at all. Mixing the two on one page made a switched-off select look
  like a heading beside greyed text boxes.
- **A busy indicator is a function of elapsed time.** `widgets.Spinner` has no
  start time or goroutine: `Frame(elapsed)`/`DrawSince(…, start)`, redrawn from
  the host's clock. Don't add a goroutine.
- **`SetBounds` does nothing when the rect hasn't changed** — hosts lay out in
  `Draw`, every frame. A `ListBox` re-running `ensureVisible` there snapped the
  wheel back to the selection. Compare first; re-clamp only on real change.
  `DataGrid` included: a host that changes cells in place calls
  `RefreshColumnWidths`, and a setter that changes widths (`SetMaxCellWidth`,
  `SetRowNumbers`) defers its recompute to `Draw` — never rely on a relayout.
- **Draw a cell with `core.PutRune` or `Screen.Put`, never `SetContent`.**
  tcell's `SetContent` re-packs its rune into a string per call: two
  allocations per visible cell per frame before W24 (a full-screen grid went
  from 25,028 to 393 allocations a frame). Fill a rect with `core.FillRect`,
  which calls `Screen.FillArea`: since tcell 3.6 that converts the rune once
  and takes the screen lock once, ~7x faster than a `Put` per cell (one lock
  each). A test draws into a `tuikittest.Screen` (a `core.Buffer`, which
  implements both), not a hand-written fake.
- **Setting a value programmatically drops the selection** — an anchor past a
  shorter new value paints blanks as selected. `SetValue` clears `selecting`
  and re-anchors on the caret; a new `SetXxx` does the same.
- **Pre-filled fields read from their start.** `SetValue` leaves the caret at
  the end, showing the tail — right for a typed path
  (`TestInputFieldSetValueLongValueShowsItsTail`), wrong for a picked value:
  call `InputField.ShowFromStart()` after (Connect's `PreFill` does, per field).

## Dialogs and the clipboard

- **A dialog's button row is reachable with Tab**, never only through a
  function key or the mouse. A propsheet dialog has `zoneButtons`; a dialog
  driving a flat `focusable` slice makes the row the stop past either end of
  its ring and hands keys to tuikit's `dialogs.ButtonRowKey` while it is there.
  Backup and Restore use FormDialog with their actual ButtonGroups.
  F1 is Help; it once cycled these rows, and was the only way to
  reach Restore's OK from the keyboard.
- **A hand-rolled dialog's ring is `propsheet.Form`'s.** The row is one stop
  (Left/Right inside it, Up/Down leaving it), Tab/Backtab wrap at both ends, and on a field the
  focused widget gets every key first (an open dropdown's list, a radio box's
  arrows, a checkbox's Enter); what it declines moves focus (Up/Down too) or
  fires the default button. Use `dialogs.FieldRingKey` + `ButtonRowKey` with
  `dialogs.RingStep` (Find/Replace, Connect and Restore's Files view) rather
  than a per-dialog
  switch: eight of them had drifted into two models and more semantics, one of
  which trapped Tab on OK/Cancel and another Tabbed onto greyed controls. The
  button row is `focusIdx == len(focusable)`, not a flag: re-applying focus
  after a rebuild is `setFocus(focusIdx)`, and a rebuild that changes the
  ring's length moves a row index with it. An `editor.Editor` in the ring is
  the one key the dialog takes first: Tab/Backtab, which it would indent with
  (`propsheet.EditorRow`'s rule); Enter still goes to it.
- **Its mouse is `dialogs.RingMouse`**, the whole `HandleMouse` over the same
  ring (Find/Replace). It fixes the order
  of § Mouse's calls — `TrackPress`, the release to every latch, an open
  dropdown's first refusal, `ConsumeOutsideClick`, `Replay`, buttons, `Claim` —
  which the hand-rolled copies had in different variants, and leaves the wheel
  inside the box to the host. A dialog with tabs, a scrollable pane or a mode
  keeps its own or composes FormDialog; do not stretch the helper to fit.
- **A dialog whose whole surface is that ring holds a `dialogs.FieldRing`**
  (Find/Replace): it owns `focusIdx`,
  `btnFocus` and the `FieldGesture` and wires `FieldRingKey`/`ButtonRowKey`,
  `RingMouse` and the clipboard pair over them. Set its callbacks once in the
  constructor, call `ring.Reset()` on the opening path (the gesture latch's
  `Clear` — `TestFieldGestureCallsAreOrderedCorrectly` checks it) and forward
  `HandleKey`/`HandleMouse`/the clipboard methods. A new flat-ring dialog
  starts from `propsheet.FormDialog` (below), not from either.
- **Options uses a Form of borrowed native fields.** Section and FieldRow
  rows declare grouping and order once. Form owns row layout, scrolling,
  navigation, overlays and clipboard hit-testing. Its FormDialog owns the
  body/footer geometry, focus boundary, mouse capture and clipboard parent
  focus. Keep native fields, config callbacks and initial OK focus in the
  application. FormDialog.Show resets interaction without replacing rows.
- **Search Log also uses Form/FieldRow.** Its four native inputs retain their
  identity and search semantics; Note rows own the two format hints. Form
  handles layout, scrolling and field navigation. The same FormDialog owns
  the status line above Search/Clear/Cancel and all body/footer input, including
  overlay priority and cancellation across resize. Search parsing, delivery
  and callback cleanup stay in goSSMS. Reopening focuses Contains.
- **Connection Profile uses the same native FormDialog.** Its retained name
  and typed Allowed Operations fields are actual FieldRows; Note and Hint rows
  own the connection heading, guidance and validation readout. FormDialog owns
  layout, focus, overlays, captured input and clipboard routing. Native notes
  wrap instead of truncating the heading, and the form consumes its wheel.
  Keep name validation, ceiling defaults and accept/save policy here. Clear
  refusals through the name field's OnChange so typing, Cut and Paste agree.
- **Backup and Restore form bodies use actual native Forms.** FieldRow
  hosts multiline radios. Columns owns adjacent inputs/buttons and recovery
  options, including stacking, clipping, focus and captured input.
  FormDialog retains the existing stable-ID action groups and default policies.
  Retain input rows across source/recovery changes to preserve requested widths.
  Refresh dropdown items on their actual widgets, without replacing focus owners.
  Passive labels use native dimmed Note styling. Native Forms own scrolling.
  SQL, validation, auto-fill, accepted loads, modes and tasks remain application policy.
  FormDialog also owns wrapped status placement (two rows in the forms, one
  in Restore Files) and the percentage progress view's Hide/Cancel/Close
  buttons and input. The application supplies status, task and progress text;
  Inspect and Files retain their own bodies.
- **Filter Settings and Connection Profile are FormDialogs too.** Profile is
  two FieldRows; Filter is one `propsheet.FieldsRow` per property (label, then
  operator DropDown and value InputField, one Form stop whose fields Tab walks
  in turn), rebuilt with `Form.SetRows` on every showing, with
  `DefaultButton` = OK so Enter from a field applies. Their headers are
  `styledLinesRow`s; validation text is the FormDialog status line, and a bad
  value goes back to its field through `FormDialog.FocusRow`. The wheel inside
  them is the Form's, no longer left to the host.
- **A dialog-level scrollbar uses `ModalDialog.DrawContentScrollbar`, not
  `core.DrawScrollbar` at `Rect().Right()-1`.** On a too-small terminal content
  is clipped to `InnerRect` (`dialogs.Stack.Draw`'s `core.ClipScreen`, narrowed by
  `DrawBase` when `clamped()`), and the border column is outside the clip. A
  child widget's own scrollbar needs nothing.
- **A dialog's content rows stop above `ButtonRowY()` — derive the count from
  it, not from `InnerRect().H`.** Rows drawn from `inner.Y+1` fit
  `ButtonRowY() - inner.Y - 1` (one fewer again above a `DrawSeparator` line);
  `inner.H - 2` ran one row onto the buttons, so Help, Tasks and Query List hid
  their last entry for good (B20, B22).
- **Key Diagnostics (tuikit's `dialogs.KeyDiagnosticsDialog`, Help menu; fed
  by `handleKey`/`handleMouse` in `app_events.go`) is a permanent
  feature**, not debug scaffolding — never trim it. It separates app bugs from
  terminal limits.
- **An open dialog owns the clipboard — `activeClipboardTarget` never falls past
  `modals.Top()`.** Ctrl+C/X/V (and Ctrl+Insert, Shift+Delete, Shift+Insert)
  are handled centrally in `App.handleKey`; the
  target is the frontmost dialog's focused field via `core.ClipboardHost`. The
  old switch named 3 of 30 dialogs and fell through, so Ctrl+X in Find cut the
  editor behind it. Dialogs without text entry are deliberately not hosts —
  except a read-only key/value list whose values are worth copying
  (tuikit's `PropertiesDialog`: About, Object Dependencies), which hosts its
  cursor row and copies that row's Value. A
  new dialog with a text field implements `FocusedClipboardTarget`, returning an
  **explicit** nil on a miss (a typed nil is not a nil interface).
  `TestEveryDialogWithTextEntryIsAClipboardHost` catches a missing host, not a
  reintroduced fall-through. A dialog reacting to edits implements
  `core.ClipboardEditHandler` and checks the target it's handed.
- **Clipboard traffic goes through `App.clip()`** — tuikit's
  `clipboard.Dispatcher`, wired to `activeClipboardTarget`,
  `clipboardTargetToken`, `postAndWake` and `safego`. Never call
  `clipboard.Write`/`Read` or `SetClipboard`/`GetClipboard` directly: the
  dispatcher is what keeps the newest copy, drops a paste whose target changed
  before the text arrived (reads are async), ignores an unsolicited OSC 52
  reply, and applies a bracketed paste as one edit. `App.handleEvent` offers it
  every event first.
- **Every text field gets the right-click Cut/Copy/Paste menu through one route,
  never a per-field handler.** A dialog that is a `core.ClipboardHost` is also a
  `core.ClipboardFocuser`: `FocusClipboardTargetAt` focuses the field under the
  pointer (caret and selection untouched) and `App.openDialogClipboardMenu`
  opens `showClipboardMenu` (tuikit's `controls.ClipboardMenuItems`) there, on
  the fresh Button2 press only, ahead of the dialog's own routing. A flat-slice
  dialog answers with tuikit's `dialogs.ClipboardFieldAt`; a propsheet one
  inherits `PropertySheet`'s. Return false for a field with its own menu
  (Connect's preview) and in any mode where the field can't take input.
  `TestEveryDialogWithTextEntryIsAClipboardHost` checks both interfaces. Outside
  dialogs, a text widget's `OnRightClick` calls `showClipboardMenu` with **the
  widget itself** — an editor fires it inside `HandleMouse`, before its panel
  moves focus, so `activeClipboardTarget` still names the previous one. Whether
  Cut and Paste appear is the target's `CanPaste`/`CanCut` (part of
  `core.ClipboardTarget`; read-only → Copy and Select All only). **A panel
  is a `core.ClipboardHost`, never a forwarding `ClipboardTarget`**: it names
  its focused copyable widget, or an explicit nil (Log Viewer's filter, Plan's
  PlanView, Query Store's focused grid, or a hosted Details/Activity Monitor grid).
  Hosted panels delegate to `TabGroup.FocusedClipboardTarget`; page wrappers
  expose their actual grid. Strip/canvas focus and inactive pages return nil.
  `activeClipboardTarget` asks PanelManager for the active keyboard owner, so
  Ctrl+C/X/V and a terminal paste reach it. A host answering a different
  widget per focus needs no `ClipboardTargetTokener` — `Dispatcher.Deliver`'s
  identity check sees the move; only a host answering with itself does. Return a grid
  through `gridClipboardTarget` (a typed-nil `*DataGrid` is a non-nil
  interface).
- **`App.contextMenu` sits above the dialogs** — drawn after `modals.Draw`,
  and offered keys and mouse ahead of `modals`, so a dialog field's
  `OnRightClick` can open it (Connect's connection string preview). Its items
  reach the field through the clipboard target, so the right-click must focus
  the field first.
- **A bracketed-paste newline arrives as `KeyEnter` (CR) or `KeyCtrlJ` (LF)**
  — tcell's legacy key mode decodes a raw LF as Ctrl+J. tuikit's
  `clipboard.PasteBuffer.Key` maps both to `\n`, skipping the LF of a CRLF. Dropping `KeyCtrlJ` ran every
  line together from Alacritty and tmux `paste-buffer -r`.
- **Every dialog is modal: a query window opened from one is unreachable
  until it closes.** `modals.Top()` takes all input, so a button that hands the
  user T-SQL to edit and run (not Script Changes, which needs no edit) closes
  the dialog first, confirming when it is `Dirty()`. Resource Governor's New
  classifier... shipped leaving it open with "create it, then F5 here" —
  impossible (`rgNewClassifier`).
- **A tabbed dialog hosts actual children in `TabGroup`.** Connect supplies a
  retained `propsheet.Form` of borrowed native fields and its preview editor.
  The group owns page focus, geometry, overlays and capture; Form owns field
  navigation and scrolling. Connect's outer ring contains History when visible,
  the group, the shared Custom Properties editor, the shared Theme dropdown
  (Connect routes and draws its open list, above the buttons) and the button
  row. Shared focus survives tab changes; hidden pages expose no clipboard
  target. Offer right-clicks to the group's open Form overlay instead of
  guarding them in Connect; only the preview's application-specific menu needs
  a separate route.
- **A dialog sized from the terminal re-decides its layout in `Show` and
  `Relayout`**, not only the constructor — `ModalDialog.Relayout` recentres at
  the last requested size, so override it to recompute and `SetSize`.
  Hit-testing reads the geometry established before drawing, not a second layout.

## Panels, toolbars and grid hosts

- **Sectional reports delegate actual children to `ReportRegions`.**
  Query Store, Replication Monitor, PlanCompare and Always On supply their
  retained controls, section tree, focus eligibility and domain commands;
  native code owns layout, clipping, focus, splitters, overlays and capture.
  Do not restore host gesture zones or grid-routing loops. Always On reserves
  disjoint header/hint rows and omits the first section title when it cannot
  coexist with four grid rows; an eight-row report keeps its first data row.
  Its deferred reading and polling policy remain application-owned.
- **A panel's title row comes from tuikit `layout.TitleFrame`.** The frame
  reserves the row, gives the body the rect below it (never a negative height)
  and clips the body's content draw. Overlays draw after it, unclipped. A
  plain title uses the frame's title bar and `SetActive`; a connection title
  with data or the ⟳ action passes a `controls.HeaderBar` (`panelHeader`) to
  `SetHeader`. The header owns the ⟳ click: route presses through
  `TitleFrame.HandleHeaderMouse` (or `HeaderBar.HandleMouseWithFresh` inside a
  `ReportRegions` node) and keep the bar persistent (`newRefreshHeader`,
  `setRefreshHeader`); never hit-test the button yourself. A panel that
  sometimes has no title row (an embedded Details
  browser, a viewer the XEvent Profiler did not open) calls `SetTitleRow`. Do
  not hand-roll the title with `DrawTitleBar`, a `rect` field and `y+1`/`h-1`
  in `SetBounds`. A sectional report (above) puts its title row in its
  `ReportRegions` tree instead, and a connection title there still draws
  through `panelHeader`.

- **Activity Monitor hosts actual pages in one persistent `TabGroup`.**
  Sessions/Block retain their procedure grid controls; each dashboard hosts a
  persistent `charts.ChartCanvas` owning buffer/cache, viewport, scrollbars,
  canvas input and render-hit-readout ordering. App callbacks retain metric
  layout, native/Fabric source resolution and pin policy; Fabric keeps its extra
  controls row. The group owns page
  geometry, focus, overlays and gesture cancellation, including source
  replacement and resize. Wheel over the strip is consumed without scrolling
  the dashboard. Do not force charts into `GridTabs` or restore a second
  application-level tab/content router.
  Waits is the one mixed page: a `ReportRegions` of its chart canvas and two
  grids. Tab still cycles the monitor's tabs; F6 moves between its panes. Its
  grids refresh on a timer: a grid with a hover, menu, drag or block selection
  keeps its rows until let go (`amWaitsPane.held`), and says so in its status.
  Progress is one such grid (`amProgressPane`), without a canvas.
  Procedure pages use a persistent `HeaderBar` for their credit line. Keep SQL
  column mapping and millisecond interpretation in the App; render clock values
  with `core.FormatClockSeconds` without narrowing them to `time.Duration`.

  TempDB declares native `ChartSections`, `charts.Panel` and `PassiveTable`.
  Their owners handle section/panel geometry, titles, legends, advisory space,
  table clipping and numeric alignment. Use the report's measured height for
  the canvas: every displayed file and its advisory must fit before sessions.
  SQL, metric formatting, file/session caps and configuration advice stay in
  goSSMS; an explicit file cap must say how many files are omitted.

  Query Store composes report bars and per-query history through native
  `charts.Panel`. The panel owns clearing, title/message placement and body
  insets. It uses the standard chart title style and retains its heading
  above an empty report message. SQL, sparse intervals, report order, units
  and status wording stay in goSSMS. This does not add chart pin interactions.

- **One line between frames, never two or three.** Object Explorer and the
  panels share the splitter bar as one border (`newVerticalSplitter`,
  tuikit `Splitter.SetJoinedFrames`), drawn after both frames so it joins
  their lines (┬ ┴ ├ ┤ ┼), but before floating panel overlays; the explorer's scrollbar is inset
  (`TreeView.SetInsetScrollbar`) because a press on the bar is a resize. A
  grid flush against the panel frame calls `SetFrameEdges` for each side
  that touches it, so neither a column bar nor a │ scrollbar track doubles
  the frame's line, and `SetFrameBottom` when a frame or splitter line is the
  next row down, so its horizontal scrollbar's track is ░, not a ─ above it
  (not over a text bar: the Always On dashboard's grids, Details over its
  chart strip, a query panel's plan tabs — `PlanView.SetFrameBottom`).
  A panel editor (the SQL editor,
  Messages, results as text, the Details definition, PlanView's XML) calls
  tuikit `Editor.SetFrameEdges` for the right side and, where a frame or
  splitter line is the next row down, the bottom: its scrollbar tracks are
  then ░, not a │ or ─ beside the border. A `core.Viewport` there (the plan
  graph, Activity Monitor's dashboards, the picture viewer) sets
  `FrameRight`/`FrameBottom` the same way, and a bare `DrawScrollbar` beside
  a splitter bar (the plan Tree tab) uses `DrawScrollbarTrack` with ░. A new
  panel grid, editor or viewport does the same. Property sheets need no call:
  tuikit `PropertySheet` frames every page's form (`Form.SetFrameRight`),
  which shades its own track and, while it doesn't scroll, a grid or editor
  row's, and shades the page list's beside the │ divider.

- **Tab routing keeps panel overlays ahead of the main focus ring.** Tab and
  Shift+Tab enter Details at the first/last visible control and return to Explorer
  at the opposite boundary. A hidden Explorer stays skipped. The SQL editor keeps
  indent/dedent, dialogs keep their own rings, and open panel menus receive even
  Ctrl+Tab before global cycling. Footer actions are not Tab stops.
  A fresh press on a hosted Details tab strip takes inner focus from the grid,
  even on the selected tab or a narrow summary; arrows then navigate tabs and
  Enter/Down enters the grid. Activity Monitor deliberately keeps whole-page
  navigation through the group's existing OnFocus callback.
- **Database Role Details uses read-only tabs, not actionable object rows.**
  Members and Member of are opposite direct-membership directions; `public`
  lists visible users with implicit membership. Permissions keeps raw states,
  including column REVOKE, and discloses its supported scopes and the omission
  of inherited and fixed-role built-in rights. Ownership covers schemas and
  database roles only. Partial reads retain successful rows with an Unavailable
  row and are not cached. Ctrl+PgUp/PgDn cycles tabs; Left/Right/Home/End selects
  while the tab strip is focused, Enter/Down enters its table. A narrow strip
  shows the active tab's ordinal and name; keyboard cycling remains available.
  Refresh keeps the tab and logical row, not just its repeated first cell.
  Footer Properties targets the role on every tab, never the hidden selector
  or its read-only metadata rows.
- **View, procedure and function Details share the query-style split.**
  Full-width read-only SQL sits above the Properties splitter; the lower shared
  tab strip hosts Columns/Used by for views and Used by for procedures/functions.
  Views keep the lower pane while loading or empty. Procedures/functions start
  with full-size source, adding the lower pane only when Used by returns rows;
  confirmed empty results keep it hidden. Errors and unavailable metadata stay
  visible, not disguised as empty dependencies. No left selector or parent chrome
  is shown. Ctrl+PgUp/PgDn switches tabs without moving source/grid focus;
  ordinary arrows stay with that control. Tab moves between source and grid,
  and tab presses own their gesture through release. Reuse the existing child
  browser, loaders, refresh and cache behavior. Table/Schema uses the same
  lower child-hosting composition with a summary Form above it; principal
  User/Role layouts remain separate. Source strip presses preserve source
  selection/focus, unlike the summary composition's content-entry policy.
  Keyboard shrinking keeps a focused lower grid's data row visible so the reverse
  shortcut can grow it again; source-focused Ctrl+arrows still belong to the editor.
  Terminal shrinking keeps one SQL row and that grid minimum when both fit, even
  if the old split hid the strip; growing restores the preferred split rather
  than the temporary clamp. Accepted divider moves save the same cell-centered
  preference regardless of intermediate mouse events.
  Hiding the strip removes only its row, not the grid's minimum.
  A strip too narrow to show a label or too short to fit above a usable grid
  reserves no row and cannot consume source paging; growing the pane restores
  its tabs.
  For Used by, Explorer refresh invalidates Details without re-staling the exact
  tree folder it just reloaded successfully. A failed tree read remains stale
  so a recovered Details row can retry it; Details-only refresh still stales it
  for the next drill. Other folders retain their existing invalidation and retry.
- **The footer is ten fixed buttons, Midnight Commander's function-key bar.**
  Help is always 1 and Quit always 10; the focused pane's actions fill the slots
  between, the rest drawn as blank buttons that do nothing. The slots share the
  width equally (`ToolRow.Uniform`). Labels are CamelCase with no spaces or
  dots; each action lists shorter forms (`statusAction.abbreviated`), the last
  at most four columns (Close stays whole: "Clos" reads as a typo), and `layoutStatusRow` steps every label down to its
  longest form that fits before giving up on the slots. Alt+1..9 and Alt+0 (the
  tenth) press them.
- **Footer overflow is width-only.** Only when a slot cannot hold even a
  four-column label does the row fall back to the packed layout; blank slots
  then vanish but keep their numbers (a packed row still ends `10Quit`, and
  More takes its first action's number), labels shrink the same way, and only then does the remaining
  suffix go behind More, listed by full label with its slot number (Quit is 10,
  Alt+0). Never force More by item count while all actions fit. Keep numbers
  beside their labels when numbering reaches two digits.
- **Explorer footer actions keep a stable shared prefix.** Put conditional Properties
  and ObjectExplorerDetails after the common actions, with Quit last, so switching the right
  pane does not renumber or move the shared commands. Query Reconnect precedes the
  optional navigation tail. Explorer keeps Refresh at 5 and Monitor at 6 when live.
  Other panes put Refresh/Reconnect after the other pane actions,
  followed only by conditional Properties, ObjectExplorerDetails/ObjectExplorer and final Quit.
  Details keeps Enter at 2 and NewQuery at 3, then optional Up, Refresh and Properties.
- **Panel-owned overlays paint above the footer; empty child bounds paint
  nothing.** Nested splitters once overwrote Query Store's footer at height six.
  Empty controls cannot claim fresh input, but a drag begun before a resize must
  still receive its release and stop before the bounds become usable again.
  Fixed-height headers also respect the panel height: clip ordinary paint, never
  the floating overlays.
  Retained panel popups cannot process hidden input in the too-small frame.
- **A panel's text toolbar is a `controls.ToolRow`** — it collapses the cells
  that don't fit into "More ▾" and paints itself (`ToolRow.Draw`, given the
  same `disabled` predicate as `Run`, so a dimmed cell is a refused one); the
  gate's predicates and anything else on the row stay with the panel, and every path that acts on a cell (click, key, More menu) goes
  through `ToolRow.Run` with the pair it gives `OverflowItems`, so a refusal
  reads "Label: reason" in every panel (Query Store's two rows excepted: their
  reasons are whole sentences naming the report, and a selector label such as
  "Metric: CPU ▾" before one reads worse than none). A cell whose command or
  target can change without a click (a toggle, an action on the selected row)
  sets `ToolCell.ID` or `LiveID`, or a stale click or open More item runs the
  replacement. A cell
  without a rect is neither painted nor clickable, so a `NoOverflow` row
  deletes what doesn't fit (Query Store's filters once removed `Refresh` below
  ~150 columns, tests green). Check against the real pane width (Object
  Explorer takes ~60 columns).
- **Hosts acting on whole objects read `DataGrid.SelectedRows()`, never
  `SelectionBounds()`** — bounds are a rectangle, so Ctrl+click rows 1 and 3
  deletes row 2 too. `selectedRowObjects` (`detail_browser_ops.go`) is the
  example; bounds are for cell ranges (block copy). Native `SetView` indices
  map through `SourceRow` before indexing source-order domain objects.
  `rowObject` also checks the owning node; error/invalid rows have no source index.
- **Details reorders invalidate captured actions too.** Progressive final
  resort uses the grid's native `SetSort`, preserving cursor/scroll/marked
  identities while collapsing Shift selection. `OnSourceChanging` calls
  `dismissRowMenu` before any replacement or reorder. While same-node loading
  retains readable rows, `CanSort` withholds sort actions and SQL object
  bindings are cleared. `SetView` restores only the cursor's current `RowKey`;
  a different node or fresh result resets the view. Do not retain all-row key
  snapshots or a second permutation in the host.
- **A timer-driven refresh skips while a grid's overlay is open**
  (`DataGrid.OverlayActive()`): `SetData`/`redrawGrid` close the value popup
  and cell menu, so Replication Monitor's 10 s tick closed the error a user had
  opened to read. `ReplicationMonitorPanel.onTick` is the example.
- **A panel drawing a `DataGrid` also calls `grid.DrawOverlay(s)` after every
  grid** — the cell menu and value popup draw outside the grid rect. Without it
  the menu opens invisibly and swallows keys until Escape (shipped in Query
  Store). Such panels implement `layout.LayeredPanel`: `DrawContent` draws
  only content, `DrawOverlay` draws the floating children, and the standalone
  `Draw` calls both. Nested Details uses the same phases for its child.
  `App.draw` draws panel content, joins the workspace splitter, then draws
  panel overlays (with the panel combo above them), before application menus.
  Never repaint a popup to repair frame damage: Show Value dims its backdrop,
  so a second overlay draw darkens it twice.
- **A flattened cell is a rendering; "Show Value" gets the original.**
  `queryStoreOneLine` joins lines for the grid, and `OnShowValue` opens a
  *runnable* panel — a flattened `-- comment` swallows the rest of the query.
  `OnShowValue`'s first parameter is the **column**; the row is
  `grid.SelectedRow()`. `QueryStorePanel.showValue` uses `qsResultRow.queryText`;
  `DetailBrowser.showQueryStoreValue` (shared `[][]string` grid) re-reads by
  `Query ID` via `QueryStore().QueryText`. Test the bound id with
  `gFake.ReadArgs` — the fake answers every id alike.

## Mouse, overlays, and async UI

**Read `ARCHITECTURE.md` § The mouseDragging idiom before touching any
`HandleMouse`.** Invariants:

1. A gesture belongs to what claimed its first press until release — a
   `core.Gesture[Z]` per router (`App.gestureOwner`, each panel's and
   `PropertySheet`'s `dragZone`): `Release` on `ButtonNone`, `Route` before
   hit-testing, `Arm` at every claiming branch. A new router holds one, never
   a hand-rolled zone field.
2. `App` snapshots the modal layer (`gestureOverlay`, a `core.OverlayGuard`
   over `overlaySnapshot`) and drops held events across a change.
   `DropWithHeld` uses the existing router latch to include held wheel events;
   the first independent wheel after release remains available to the overlay.
   Pass those same fresh/held verdicts to `ContextMenu.HandleMouseWithFresh`;
   the native menu owns source-generation rejection, including deferred
   replacements that leave App's open/closed layer snapshot unchanged.
3. A widget acting on `Button1` has a press latch (`core.PressLatch`), set on
   press, cleared on `ButtonNone`. A dialog routing anything ahead of
   `ConsumeOutsideClick` calls `ModalDialog.TrackPress` first.
4. A new showing after dismissal resets stale latches — `ModalDialog.Show()`
   clears both; `FieldGesture.Clear` also drops the field's own latch.
   Replacing a visible ContextMenu or showing one from its own input callback
   instead retires the captured input until release, not as a fresh gesture.
5. A host returning early from `HandleMouse` still forwards `ButtonNone` to
   latch-bearing children.

- **A release goes to every open dialog, not just the front one**
  (`App.routeRelease`). A dialog that opened a child from a button press never
  sees that release, so its next press is refused as a continuation (Connect's
  Delete confirmation shipped that way). Underlying dialogs only reset latches;
  acting needs `Button1`.
- **A dialog with a text field uses `dialogs.FieldGesture`, never a hand-rolled
  `dragField`**: `Release` above `ConsumeOutsideClick` and any mode switch,
  `Replay` after `ConsumeOutsideClick` and before hit-tests, `Clear` in `Show`
  (`ARCHITECTURE.md` § dialogs.FieldGesture has why). Enforced by
  `TestEveryDialogWithATextFieldOwnsAFieldGesture` and
  `TestFieldGestureCallsAreOrderedCorrectly` — both needed. Options, Prompt and
  TypedConfirm hand-rolled it wrong with all tests passing: a drag to the
  button row pressed the button, *accepting* a rename or a typed confirmation.
  A ring dialog gets all three from `dialogs.RingMouse` (§ Dialogs and the
  clipboard); the order test then checks only `Clear`, and tuikit's
  `TestRingMouse` pins the rest.
- **The release to the *focused* field goes through
  tuikit's `dialogs.ForwardReleaseToFocusedField`**, not a type switch — it
  covers the focused `*editor.Editor`, which no dialog here `Claim`s (it
  forwards to any focused text field: a `core.ClipboardTarget` that is a
  `core.MouseHandler`). (Its `InputField` case is belt-and-braces; `FieldGesture.Clear` +
  `InputField.CancelMouseDrag` closed the one gap,
  `TestConnectDialogShowClearsTheFieldLatchTooNotJustTheGesture`.) The `!=
  Button1` early return stays at the call site — Connect reads the wheel in
  between. `TestFieldGestureCallsAreOrderedCorrectly` fails a gesture-owning
  dialog whose `HandleMouse` type-asserts to `InputField` or `Editor`.
- **A failed completion reload is retried by a keystroke, never by its own
  landing**: refresh popups through `App.refreshSysCompletionPopups` and test
  `completionReloadDue` before reading an entry again. The refresh asks the
  provider again, so a stale list that fails to reload otherwise reloads without
  end while the popup is open (`TestCompletionFailedReloadDoesNotRepeat`). An
  entry's `loading` means nothing to answer from yet; a reload sets `reloading`.
- **Not every mouse event draws.** `App.Run`'s `loop.EventLoop` (tuikit) skips
  the frame after motion-only events while more are queued (a grid drag fell 2.2 s behind). State a motion
  handler depends on is set in the handler, never in `Draw`.
- **An overlay drawn last gets first refusal** of every event while open —
  `DataGrid.OverlayActive()` atop `QueryPanel.HandleKey`/`HandleMouse`; the
  focused row before positional routing in `propsheet.Form.HandleMouse`, the
  wheel included. A `DropDown`'s open list is clamped to the *screen*, not the
  dialog, so a dialog routing one by hand offers it every event before
  `ConsumeOutsideClick` (Filter, Back Up, Restore). One level up, a panel
  with such a child implements `layout.OverlayPanel` (`OverlayActive`), and
  `App.handleMouse` offers `a.panels` every event before routing by position
  — without it a press on Object Explorer left the Details cell menu open.
  `panel_overlay_routing_test.go` lists the implementers; add a new panel there.
- **The main row is a native MenuBar with a borrowed Toolbar.** Configure
  menus, buttons and domain handlers in App; MenuBar owns their shared geometry,
  drawing, F10, hover and child input. Forward captured row input to
  `HandleMouseWithFresh(ev, false)`, including held motion outside the row.
- **Passive hints follow App's input-overlay stack.** Suppress Explorer hints
  behind any input overlay and the closed menu row's toolbar hint behind panel
  overlays, dialogs or context menus. Opening an overlay by keyboard must not
  require pointer motion to hide an existing hint. Native controls still own
  hint rendering; App only supplies global layer priority.
- **Report with `App.postAndWake(fn)`**, never `a.wake.Queue` + `wakeEventLoop` by
  hand (tree nodes stuck on "Loading..."). `ARCHITECTURE.md` § Async result delivery:
  postAndWake. The elapsed-timer tick is the one legit bare `wakeEventLoop()`.
  Queued panic repairs use the same hosted-panel or latest-token guard as
  successful results; dropping a closed panel's repair must retain App panic reporting.
- **An apply closure never writes page state.** `propApply` runs on the
  pipeline goroutine while page callbacks read the same variables on the UI
  goroutine, and it also runs under Script Changes. It only issues statements;
  a real Apply reloads the page (`InvalidateAll`), and a failed one reloads
  every page that reached the server, which is what puts baselines right — an
  apply never moves them. (AG Listener Properties cleared pending addresses in
  its apply; after Script Changes the next Apply sent nothing.)
  - A grid-plus-detail page copies its editor into the model with
    `form.SetCommit(commitCurrent)` (a `ListEditor` page: `list.NewForm`),
    never by calling it in the apply: the
    host runs every form's hook on the UI goroutine before reading
    dirtiness (`PropDialog.runApply`/`runScript`, `newObjectDialog.runPipeline`).
  - A New-object dialog builds its request in `preflight` and the step
    captures it (`var req …; d.applyFns[0] = func(ctx) error { return
    d.create(ctx, req) }`), never `d.applyFns[0] = d.create` reading widgets.
    A result the run hands back (New Endpoint's per-instance script) goes
    through a destination the run puts in its context; so does what a create
    step hands a later page of the same run (`withCreatedHandoff` — New
    Schedule's Jobs page attaches the schedule General created, by id).
  - An apply may *read* its page's rows: `PropertySheet` locks the form while
    applying (`formLocked` — no keys, clicks, paste, Ctrl+Z or F5; the page
    list, the button row and Escape still work), so nothing writes a widget
    the pipeline goroutine is reading. It only greyed its buttons before, and
    a field typed into mid-Apply raced ~340 reads in ~80 applies (review plan
    T5). A widget value set from a callback — a page action finishing
    mid-Apply — would still race; none is known.
  - `TestApplyClosuresDoNotWritePageState` checks every
    `func(ctx context.Context) error` literal and method value, following
    captured closures, func fields, methods of captured values and package
    functions handed captured state. `runPageAction`/`runPageActionOnce`/`probe` work
    closures and `commitRename` are exempt. Blind spot: a local aliasing page
    state (a range variable, `r := d.rows`) — without types a copy can't be
    told from a pointer.
- **An apply closure writes on the context it's handed, only through gosmo.**
  `runApplySteps` wraps it in `gosmo.WithStatementObserver`, which is how a
  failed Apply knows which pages reached the server (those reload; others keep
  edits; a New-object dialog whose first page completed counts as created).
  Writes on `d.ctx`, `sc.Server.Context()`, `context.Background()` or raw
  `database/sql` are invisible and get re-sent. Derived contexts (`WithTimeout`,
  `WithoutCancel`) keep the observer. Unseeable case: a gosmo disable window
  whose re-enable is refused — re-read and mark `applyCommitted` (Audit
  Properties).
- **A Properties dialog that can rename its object, or change a state its tree
  label or icon carries, opens with `showReloading`** and the matcher of the
  folder listing it (`folderOf`). The folder, not the node: its loader builds
  the label, and a renamed node keeps the old name every later menu action
  uses. `TestPropertiesApplyReloadsTheFolderListingTheObject` lists them; a new
  one joins it. Details staleness is `staleDetails`, already generic.
- **A load a newer one replaces uses `latest` (tuikit's `loop.Latest`)**, never a
  hand-rolled token or cancel. `Begin`/`BeginTimeout` supersede and cancel;
  `Done` checks and releases; `Cancel` stops without superseding; `Abandon`
  does both. Token-only copies were bugs. Wrap for extra bookkeeping
  (`detailRuns`). `ARCHITECTURE.md` § Latest-only loads: latest.
  Reloading a parent retires queued descendant reads too; do not combine a new
  parent with an old child's identity while the replacement is still pending.
  A disconnected fallback also abandons the pending read and clears its busy
  latch before showing the fallback; a queued success must not restore old data.
- **No file save on the UI goroutine — config goes through `App.saveConfig`,
  tracked queries through `App.saveTracked` (`app_saves.go`).** `Config.Save`
  waits up to two seconds on another instance's lock, reads the key file and
  fsyncs; on the UI goroutine every one of those froze the screen (T58).
  Change `a.cfg` first, then ask; report in the callback. `Config.Save` itself
  stays for tests and `FlushSaves`.
- **A confirmed write runs through `App.runWithProgress` (`progress_job.go`),
  never a bare `safego`** — otherwise nothing shows a DROP waiting on a lock and
  it can't be stopped. The job (`dialogs.ProgressDialog.Run` underneath) owns
  context, spinner clock and dialog release (panic included); `done` gets `cancelled` only if Cancel was pressed *and*
  the work failed, and a cancelled write still re-reads its folder (the cancel
  may land after commit). `uninterruptible` for statements worse half-stopped
  (Restore from Snapshot, failovers). Batches check `ctx.Err()` per item and
  report via `progressReport`.
- **A node label re-read in place also re-titles the Details pane** —
  `DetailBrowser.Retitle(node)` after the label lands. The Refresh that
  re-fetched the grid titled it first, with the old label (Resource Governor
  and Database Mail both shipped a "(Disabled)" title over a started view).
- **An operation that latches UI state before starting uses
  `App.safegoRepair`**, not `safego` — a panic skips the posted release and the
  latch lives forever (inert Log Viewer toolbar, Activity Monitor tab stuck at
  "Running...", dead page button). A single-flight busy flag goes through
  `loop.Runner.GoOnce`, which owns the release (a dialog page button:
  `runPageActionOnce`). Test like
  `TestPageActionLatchClearsWhenTheActionPanics`.
- **Immediate page buttons use native `propsheet.StatusAction` feedback**
  through `PropDialog.asyncStatusButton`. Tuikit owns busy/result/error text
  and reads the existing `Runner.GoOnce` latch; it neither runs work nor owns
  another latch. Keep showing-context acceptance, scripting/uncertain-write
  classification and post-write invalidation in goSSMS. Invalidation precedes
  the showing guard, so closing the dialog cannot hide a completed write.
  An action on the page's selection or edits uses `asyncStatusButtonFor`, whose
  `prepare` reads them on the UI goroutine.
