package tui

import (
	"runtime"
	"strings"

	gosmoversion "github.com/radix29/gosmo/version"
	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/gossms/internal/version"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
)

// buildMenus assembles the top-level menu bar (File, Edit, View, Query, Tools,
// Help). It is the single place the structure is defined; MenuBar
// (tuikit/controls) knows nothing about gossms and just renders and navigates
// what it is given.
//
// An item marked Global owns its Shortcut app-wide (MenuBar.DispatchShortcut
// from handleKey), gated by its Enabled; the rest are display-only, the key
// belonging to the focused control (Copy, Undo) or to handleGlobalKey (F3,
// F5, Ctrl+Q, Alt+P). Alt+Z and Alt+Shift+F follow VS Code; Alt+G and Alt+P
// have no SSMS default (G for Group, P for Profiler).
func (a *App) buildMenus() []controls.Menu {
	return []controls.Menu{
		{Label: "File", Items: []controls.MenuItem{
			{Label: "Connect...", Shortcut: "F9", Global: true, Action: func() { a.connectDialog().Show() }},
			{Label: "Disconnect", Action: func() { a.disconnectActive() },
				Enabled: func() bool { return a.selectedServerConn() != nil }},
			{Label: "Clear Microsoft Entra Sign-ins", Action: func() { a.clearEntraSignIns() },
				Enabled: db.HasEntraSignIns},
			{Divider: true},
			{Label: "Open", Shortcut: "Ctrl+O", Global: true, Action: func() { a.openQueryFile() }},
			{Label: "Close", Shortcut: "Ctrl+W", Global: true, Action: func() { a.closeActivePanel() },
				Enabled: func() bool {
					p := a.panels.ActivePanel()
					return p != nil && layout.PanelClosable(p)
				}},
			{Label: "Save", Shortcut: "Ctrl+S", Global: true, Action: func() { a.saveQuery(false) },
				Enabled: a.canSaveActivePanel},
			{Label: "Save As...", Action: func() { a.saveQuery(true) },
				Enabled: a.canSaveActivePanel},
			{Label: "Reopen as Windows-1252", Action: func() { a.reopenAsWindows1252() },
				Enabled: a.canReopenAsWindows1252},
			{Label: "Save Execution Plan As...", Action: func() { a.saveExecutionPlanAs() },
				Enabled: func() bool { return a.activePlan() != nil }},
			exportResultsMenu(a.activeQueryPanel),
			{Divider: true},
			{Label: "Merge Extended Event Files...", Action: func() { a.promptMergeXEventFilesActive() },
				Enabled: func() bool { return a.activeServerConn() != nil }, Note: "not connected"},
			{Divider: true},
			{Label: "Exit", Shortcut: "Ctrl+Q", Action: func() { a.requestQuit() }},
		}},
		{Label: "Edit", Items: []controls.MenuItem{
			{Label: "Undo", Shortcut: "Ctrl+Z", Action: func() { a.editorUndo() },
				Enabled: func() bool { t, ok := a.activeClipboardTarget().(undoTarget); return ok && t.CanUndo() }},
			{Label: "Redo", Shortcut: "Ctrl+Y", Action: func() { a.editorRedo() },
				Enabled: func() bool { t, ok := a.activeClipboardTarget().(undoTarget); return ok && t.CanRedo() }},
			{Divider: true},
			{Label: "Cut", Shortcut: "Ctrl+X", Action: func() { a.cutSelection() },
				Enabled: func() bool {
					t := a.activeClipboardTarget()
					return t != nil && (t.CanCut() || t.CanPaste() && lineClipboardTarget(t) != nil)
				}},
			{Label: "Copy", Shortcut: "Ctrl+C", Action: func() { a.copySelection() },
				Enabled: func() bool {
					t := a.activeClipboardTarget()
					return core.ClipboardCanCopy(t) || lineClipboardTarget(t) != nil
				}},
			{Label: "Paste", Shortcut: "Ctrl+V", Action: func() { a.pasteFromClipboard() },
				Enabled: func() bool { t := a.activeClipboardTarget(); return t != nil && t.CanPaste() }},
			{Divider: true},
			{Label: "Select All", Shortcut: "Ctrl+A", Action: func() { a.selectAllInTarget() },
				Enabled: func() bool { return a.activeClipboardTarget() != nil }},
			{Divider: true},
			{Label: "Find...", Shortcut: "Ctrl+F", Global: true, Action: func() { a.findDialog().ShowFind() },
				Enabled: func() bool { return a.activeQueryPanel() != nil || a.activeXEventViewer() != nil }},
			{Label: "Replace...", Action: func() { a.findDialog().ShowReplace() },
				Enabled: func() bool { return a.activeQueryPanel() != nil }},
			{Label: "Find Next", Shortcut: "F3", Action: func() { a.findNextInEditor(1) },
				Enabled: a.hasEditorSearch},
			{Label: "Find Previous", Shortcut: "Shift+F3", Action: func() { a.findNextInEditor(-1) },
				Enabled: a.hasEditorSearch},
			{Label: "Go to Line...", Shortcut: "Ctrl+G", Global: true, Action: func() { a.promptGoToLine() },
				Enabled: func() bool { return a.activeQueryPanel() != nil }},
			{Divider: true},
			{Label: "Duplicate Line", Shortcut: "Ctrl+D", Action: func() { a.editorAction(func(e *editor.Editor) { e.DuplicateLines() }) },
				Enabled: func() bool { return a.activeQueryPanel() != nil }},
			{Label: "Delete Line", Shortcut: "Ctrl+L", Action: func() { a.editorAction(func(e *editor.Editor) { e.DeleteLines() }) },
				Enabled: func() bool { return a.activeQueryPanel() != nil }},
			{Label: "Move Line Up", Shortcut: "Ctrl+Shift+Up", Action: func() { a.editorAction(func(e *editor.Editor) { e.MoveLinesUp() }) },
				Enabled: func() bool { return a.activeQueryPanel() != nil }},
			{Label: "Move Line Down", Shortcut: "Ctrl+Shift+Down", Action: func() { a.editorAction(func(e *editor.Editor) { e.MoveLinesDown() }) },
				Enabled: func() bool { return a.activeQueryPanel() != nil }},
			{Label: "Comment/Uncomment Line", Shortcut: "Ctrl+/", Action: func() { a.editorAction(func(e *editor.Editor) { e.ToggleLineComments() }) },
				Enabled: a.activePanelIsSQL},
			{Label: "Uppercase Selection", Shortcut: "Ctrl+Shift+U", Action: func() { a.editorAction(func(e *editor.Editor) { e.UppercaseSelection() }) },
				Enabled: func() bool { return a.activeQueryPanel() != nil }},
			{Label: "Lowercase Selection", Shortcut: "Ctrl+U", Action: func() { a.editorAction(func(e *editor.Editor) { e.LowercaseSelection() }) },
				Enabled: func() bool { return a.activeQueryPanel() != nil }},
			{Divider: true},
			a.formatDocumentMenuItem(),
			{Divider: true},
			{Label: "Word Wrap", Shortcut: "Alt+Z", Global: true, Action: func() { a.toggleWordWrap() },
				Checked: func() bool { return a.wordWrap }},
		}},
		{Label: "View", Items: []controls.MenuItem{
			{Label: "Object Explorer", Action: func() { a.focusExplorer() }},
			{Label: "Object Explorer Details", Action: func() { a.showObjectExplorerDetails() }},
			{Label: "Next Panel", Shortcut: "Ctrl+Shift+Right", Global: true, Action: func() { a.nextPanel() },
				Enabled: func() bool { return a.panels.Count() > 1 }},
			{Label: "Prev Panel", Shortcut: "Ctrl+Shift+Left", Global: true, Action: func() { a.prevPanel() },
				Enabled: func() bool { return a.panels.Count() > 1 }},
			{Divider: true},
			{Label: "Search Objects...", Shortcut: "Ctrl+P", Global: true, Action: func() { a.showObjectSearch() },
				Enabled: func() bool { return a.activeServerConn() != nil }, Note: "not connected"},
			{Label: "Group by Schema", Shortcut: "Alt+G", Global: true, Action: func() { a.toggleGroupBySchema() },
				Checked: func() bool { return a.groupBySchema }},
			{Divider: true},
			{Label: "Refresh", Shortcut: "F5", Action: func() { a.refreshSelected() },
				// Greyed while hidden: it would refresh a tree nobody sees.
				// Group by Schema stays live — a view setting its ✓ shows.
				Enabled: func() bool { return !a.explorerHidden() && a.explorer.Selected() != nil }},
		}},
		{Label: "Query", Items: []controls.MenuItem{
			{Label: "New Query", Shortcut: "Ctrl+N", Global: true, Action: func() { a.newQueryPanel() }},
			{Divider: true},
			{Label: "Execute", Shortcut: "F5", Action: func() { a.executeActiveQuery() },
				Enabled: func() bool { return a.activeQueryPanel() != nil }},
			{Label: "Execute at Cursor", Shortcut: "Ctrl+Enter", Action: func() {
				a.withQueryPanel(func(qp *QueryPanel) { qp.selectStatementAtCursor() })
			}, Enabled: a.activePanelIsSQL},
			{Label: "Cancel Executing Query", Action: func() { a.cancelExecutingQuery() },
				Enabled: func() bool { qp := a.activeQueryPanel(); return qp != nil && qp.cancellable() }},
			{Label: "Reconnect", Action: func() { a.reconnectActiveQuery() },
				Enabled: func() bool {
					qp := a.activeQueryPanel()
					return qp != nil && qp.conn != nil && !qp.executing && qp.connectingTo == ""
				}},
			{Divider: true},
			{Label: "Commit Transaction", Action: func() { a.commitActiveTransaction() },
				Enabled: a.activeHasOpenTransaction},
			{Label: "Rollback Transaction", Action: func() { a.rollbackActiveTransaction() },
				Enabled: a.activeHasOpenTransaction},
			{Divider: true},
			{Label: "Refresh IntelliSense Cache", Shortcut: "Ctrl+R", Action: func() { a.refreshCompletionCache() },
				Enabled: func() bool { return a.activeQueryPanel() != nil }},
			{Divider: true},
			{Label: "Estimated Execution Plan", Action: func() { a.showEstimatedExecutionPlan() },
				Enabled: func() bool { return a.activeQueryPanel() != nil }},
			{Label: "Actual Execution Plan", Action: func() { a.toggleActualExecutionPlan() },
				Checked: func() bool { return a.actualPlanEnabled }, Enabled: a.actualPlanAvailable},
			{Label: "Live Query Statistics", Action: func() { a.toggleLiveQueryStatistics() },
				Checked: func() bool { return a.liveStatsEnabled }, Enabled: a.actualPlanAvailable},
			{Label: "Output Column Metadata", Action: func() { a.toggleOutputColumnMeta() },
				Checked: func() bool { return a.metaEnabled }},
			{Divider: true},
			{Label: "Compare Showplan...", Action: func() { a.compareShowplan() },
				Enabled: func() bool { return a.activePlan() != nil }, Note: "no execution plan"},
			a.activeCompareWithItem(),
			{Divider: true},
			{Label: "Results To Text", Action: func() { a.setResultsMode(ResultsModeText) },
				Enabled: func() bool { return a.activeQueryPanel() != nil }},
			{Label: "Results To Grid", Action: func() { a.setResultsMode(ResultsModeGrid) },
				Enabled: func() bool { return a.activeQueryPanel() != nil }},
			{Label: "Results To File", Action: func() { a.setResultsMode(ResultsModeFile) },
				Enabled: func() bool { return a.activeQueryPanel() != nil }},
		}},
		{Label: "Tools", Items: []controls.MenuItem{
			{Label: "Server Properties", Action: func() { a.showServerProperties() },
				Enabled: func() bool { return len(a.connections) > 0 }},
			{Label: "Database Properties", Action: func() { a.showDatabaseProperties() },
				Enabled: func() bool {
					node := a.explorer.Selected()
					return node != nil && node.data.DBName != ""
				}},
			{Label: "Activity Monitor", Action: a.showActivityMonitor, Enabled: a.activityMonitorEnabled},
			a.xeProfilerMenu(),
			{Label: "Deadlocks", Action: func() { a.showDeadlocks(a.activeServerConn()) },
				Enabled: func() bool { return deadlocksAvailable(a.activeServerConn()) }},
			{Label: "Replication Monitor", Action: func() { a.showReplicationMonitor() },
				Enabled: func() bool {
					sc := a.activeServerConn()
					return sc != nil && sc.Server != nil && !replicationHidden(sc.Server.Info()) &&
						explorerSupport(sc).has(oeMonitorTools)
				}},
			{Label: "Query List", Action: func() { a.showQueryList() }},
			{Label: "Background Tasks", Action: func() { a.tasksDialog().Show() }},
			{Divider: true},
			{Label: "Options", Action: func() { a.optionsDialog().Show() }},
		}},
		{Label: "Help", Items: []controls.MenuItem{
			{Label: "Help", Shortcut: "F1", Global: true, Action: func() { a.helpDialog().Show() }},
			{Label: "Key Diagnostics", Action: func() { a.keyDiagDialog().Show() }},
			{Divider: true},
			{Label: "Check for Updates", Action: func() { a.checkForUpdates() }},
			{Label: "About goSSMS", Action: func() { a.showAbout() }},
		}},
	}
}

// newMenuBar builds the menu bar over buildMenus, wired as buildUI uses it.
func (a *App) newMenuBar() *controls.MenuBar {
	mb := controls.NewMenuBar()
	mb.SetMenus(a.buildMenus())
	// Rebuilt on every open, for Query > Compare with ▸: its submenu lists the
	// plans open right now, which no toggle's rebuild would keep current. A
	// Global shortcut rebuilds too, for Format Document's style cascade.
	mb.OnBeforeOpen = func() { mb.SetMenus(a.buildMenus()) }
	mb.OnShortcutDisabled = a.reportDisabledShortcut
	return mb
}

// reportDisabledShortcut answers a Global item's key pressed while the item
// is greyed (MenuBar.OnShortcutDisabled): the status line says what the grey
// row would: "Save is not available", or the item's disabled note after its
// label. path[0] is the menu header, left out.
func (a *App) reportDisabledShortcut(path []string, note string) {
	labels := make([]string, 0, len(path))
	for _, l := range path[min(1, len(path)):] {
		labels = append(labels, strings.TrimSuffix(l, "..."))
	}
	what := strings.Join(labels, " > ")
	if note != "" {
		a.setStatus(what + ": " + note)
		return
	}
	a.setStatus(what + " is not available")
}

// activePanelIsSQL gates the entries that act on T-SQL text: the active panel is
// a query panel whose language is SQL.
func (a *App) activePanelIsSQL() bool {
	qp := a.activeQueryPanel()
	return qp != nil && qp.lang == format.LangSQL
}

// editorAction runs fn against the active query panel's editor, if any. For
// entries meaningful only for the SQL editor (Duplicate/Delete Line, Move Line,
// Comment/Uncomment, Uppercase/Lowercase), unlike
// Cut/Copy/Paste/Select All, which also work on dialog input fields via
// activeClipboardTarget.
func (a *App) editorAction(fn func(e *editor.Editor)) {
	if qp := a.activeQueryPanel(); qp != nil {
		fn(qp.editor)
	}
}

// undoTarget is a clipboard target with an undo history: editor.Editor and
// widgets.InputField.
type undoTarget interface {
	Undo()
	Redo()
	CanUndo() bool
	CanRedo() bool
}

// editorUndo and editorRedo act on whichever text Cut/Copy/Paste would act on
// (the query editor, a panel's Find or Filter field) rather than going through
// editorAction, which is query-editor-only.
func (a *App) editorUndo() {
	if e, ok := a.activeClipboardTarget().(undoTarget); ok {
		e.Undo()
	}
}

func (a *App) editorRedo() {
	if e, ok := a.activeClipboardTarget().(undoTarget); ok {
		e.Redo()
	}
}

// showAbout displays the About goSSMS properties dialog. gosmo's Commit/Built
// rows appear only when gosmo recorded them for this binary (gosmo/version): a
// plain semver dependency or a local `replace ... => ../gosmo` checkout carries
// no decodable commit info, so they stay omitted rather than show "unknown".
func (a *App) showAbout() {
	rows := []PropertyRow{
		PropertySection("Application"),
		{Key: "Name", Value: version.Name},
		{Key: "Description", Value: "Go SQL Server Management Studio TUI"},
		{Key: "Version", Value: version.Version},
		{Key: "Commit", Value: version.Commit},
		{Key: "Built", Value: version.Date},
		{Key: "Author", Value: "Radu Colceriu"},
		{Key: "Co-Author", Value: "Jovan Popovic"},
		{Key: "Repository", Value: "github.com/radix29/gossms"},

		PropertySection("Contributors"),
		{Key: "Claudio Ferrari", Value: "https://github.com/cferr72"},

		PropertySection("License"),
		{Key: "License", Value: version.License},
		{Key: "Copyright", Value: version.Copyright},
		{Key: "Source", Value: "https://github.com/radix29/gossms"},

		PropertySection("Runtime"),
		{Key: "Platform", Value: version.Runtime()},
		{Key: "Go Version", Value: strings.TrimPrefix(runtime.Version(), "go")},

		PropertySection("Components"),
		{Key: "DB Framework", Value: "github.com/radix29/gosmo " + gosmoversion.Version},
	}
	if gosmoversion.Commit != "unknown" {
		rows = append(rows, PropertyRow{Key: "DB Framework Commit", Value: gosmoversion.Commit})
	}
	if gosmoversion.Date != "unknown" {
		rows = append(rows, PropertyRow{Key: "DB Framework Built", Value: gosmoversion.Date})
	}
	rows = append(rows,
		PropertyRow{Key: "TUI Library", Value: strings.TrimSpace("github.com/radix29/tuikit " + version.Dependency("github.com/radix29/tuikit"))},
		PropertyRow{Key: "TUI Backend", Value: "github.com/gdamore/tcell/v3"},

		// The Activity Monitor's Sessions tab installs and runs somebody else's
		// GPL-3.0 procedure, so it is listed as a bundled component. Author and licence
		// are deliberately not repeated here: whoIsActiveCredit draws both on the
		// Sessions tab and the embedded whoisactive.sql carries the upstream copyright
		// header alongside LICENSE.sp_whoisactive. Dropping either would cost the
		// attribution, not this list.
		PropertyRow{Key: "Sessions Procedure", Value: "sp_WhoIsActive " + activity.WhoIsActiveVersion()},
		PropertyRow{Key: "Sessions Procedure Source", Value: activity.WhoIsActiveRepo},
	)
	// Sized to the whole list so the box doesn't open scrolled on a normal
	// terminal; recentre clamps it on a small one.
	a.propsDialog().ShowGenericPropertiesSized("About goSSMS", rows, 82, len(rows)+7)
}
