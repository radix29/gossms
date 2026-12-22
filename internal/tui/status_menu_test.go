package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func newStatusTestApp(t testing.TB, w, h int) (*App, *tuikittest.Screen) {
	t.Helper()
	a := newTestApp()
	s := tuikittest.NewScreen(w, h)
	a.setScreen(presentingScreen{s})
	a.buildUI()
	a.layoutAll()
	return a, s
}

func TestStatusDetailsMultiSelectionAvoidsRowEnumeration(t *testing.T) {
	a, _ := newStatusTestApp(t, 180, 30)
	d := a.detailBrowser
	rows := make([][]string, 10000)
	for i := range rows {
		rows[i] = []string{"row"}
	}
	d.showRows([]string{"Name"}, rows, nil)
	for i := 1; i < len(rows); i++ {
		d.grid.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModShift))
	}
	if d.grid.SelectedRowCount() != len(rows) {
		t.Fatal("fixture did not select every row")
	}
	var target *explorerNode
	allocations := testing.AllocsPerRun(10, func() {
		target = a.detailsPropertyTarget(d, d, 0)
	})
	if target != nil || allocations != 0 {
		t.Fatalf("ambiguous multi-selection returned %v with %g allocations", target, allocations)
	}
}

func BenchmarkStatusDetailsMultiSelectionDraw(b *testing.B) {
	for _, selection := range []struct {
		name string
		rows int
	}{{"two", 2}, {"ten-thousand", 10000}} {
		b.Run(selection.name, func(b *testing.B) {
			a, s := newStatusTestApp(b, 180, 30)
			rows := make([][]string, selection.rows)
			for i := range rows {
				rows[i] = []string{"row"}
			}
			a.detailBrowser.showRows([]string{"Name"}, rows, nil)
			for i := 1; i < len(rows); i++ {
				a.detailBrowser.grid.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModShift))
			}
			if a.detailBrowser.grid.SelectedRowCount() != len(rows) {
				b.Fatal("fixture did not select every row")
			}
			a.focusPanels()
			b.ReportAllocs()
			for b.Loop() {
				a.drawStatusMenu(s)
			}
		})
	}
}

func statusLabels(a *App) []string {
	var labels []string
	for _, action := range a.statusActions() {
		labels = append(labels, action.Label)
	}
	return labels
}

// TestStatusDetailsLabelShrinksBeforeOverflow: footer labels step down
// through their shorter forms, to four columns, before the uniform slots give
// way to the packed row, which shortens the same way before anything goes
// behind More; a hidden action is listed in More by its full label.
func TestStatusDetailsLabelShrinksBeforeOverflow(t *testing.T) {
	a, s := newStatusTestApp(t, 240, 30)
	a.panels.SetActiveIndex(a.panels.AddPanel(NewQueryPanel(a, "Query")))
	a.focusPanels()
	for _, tc := range []struct {
		name, drawn   string
		width         int
		uniform, more bool
	}{
		{"wide", "9ObjectExplorerDetails", 240, true, false},
		{"first short", "9OEDetails", 120, true, false},
		{"second short", "9Details", 100, true, false},
		{"four columns", "9Dtls", 80, true, false},
		// From 74 columns the leftover columns widen Close's slot to 8.
		{"widened slot holds Close", "7Close", 74, true, false},
		{"packed keeps four columns", "7Close", 73, false, true},
		{"overflow last", "", 30, false, true},
		{"grow again", "9ObjectExplorerDetails", 240, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.SetSize(tc.width, 30)
			a.layoutAll()
			a.draw()
			row := a.statusMenu
			footer := s.Row(a.statusMenuRect.Y)
			if row.Uniformed() != tc.uniform || row.More.Rect.IsZero() == tc.more {
				t.Fatalf("width %d: uniform = %v, More = %+v: %q", tc.width, row.Uniformed(), row.More.Rect, footer)
			}
			if tc.drawn != "" && !strings.Contains(footer, tc.drawn) {
				t.Fatalf("width %d: footer %q lacks %q", tc.width, footer, tc.drawn)
			}
			if !tc.uniform {
				for _, c := range row.Cells {
					if c.Label == "" || c.Rect.IsZero() {
						continue
					}
					// Label stays whole for the refusal and More to name.
					if !slices.ContainsFunc(a.statusActions(), func(s statusAction) bool { return s.Label == c.Label }) {
						t.Fatalf("width %d: packed cell's Label %q is not an action's full label", tc.width, c.Label)
					}
					drawn := strings.TrimLeft(footer[c.Rect.X:c.Rect.Right()], " 0123456789")
					if w := core.DisplayWidth(strings.TrimSpace(drawn)); w > 4 && c.Label != "Close" && strings.TrimSpace(drawn) != c.Label {
						t.Fatalf("width %d: packed row kept long label %q: %q", tc.width, drawn, footer)
					}
				}
			}
			if tc.more {
				details := statusCellIndex(a, "details")
				if !slices.Contains(row.Hidden, details) || row.Cells[details].Label != "ObjectExplorerDetails" {
					t.Fatalf("width %d: hidden Details = %q, hidden %v", tc.width, row.Cells[details].Label, row.Hidden)
				}
			}
		})
	}
}

func TestStatusFooterGeometryAndLivePalette(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	a, s := newStatusTestApp(t, 120, 25)
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	a.layoutAll()
	for _, p := range []theme.Palette{theme.MCRetro, theme.Default, theme.Light, theme.MC, theme.Classic, theme.MCRetro, theme.Norton} {
		theme.SetPalette(p)
		a.draw()
		if a.statusRect.Y != 23 || a.statusMenuRect.Y != 24 ||
			a.explorerSplit.FirstRect().Bottom() > 23 || a.panels.Bounds().Bottom() > 23 {
			t.Fatal("footer must reserve status and menu below the content")
		}
		for x := range 120 {
			_, style, _ := s.Get(x, 23)
			if style.GetBackground() != p.StatusBar {
				t.Fatalf("(%d,23) does not use the live status background", x)
			}
		}
		if !strings.Contains(s.Row(24), "Execute") || strings.Contains(s.Row(23), "Execute") {
			t.Fatal("actions must be on the last row, not the message row")
		}
	}
	s.SetSize(16, 3)
	a.layoutAll()
	a.draw()
	if !a.statusMenuRect.IsZero() || !a.statusRect.IsZero() {
		t.Fatal("too-small layout retained footer hit targets")
	}
	for _, c := range a.statusMenu.Cells {
		if !c.Rect.IsZero() {
			t.Fatal("too-small layout retained a clickable action")
		}
	}
}

func TestStatusFooterRemainsVisibleAndActionableBelowShortPanels(t *testing.T) {
	for _, kind := range []string{
		"query store", "all availability groups", "availability group",
		"execution plan", "multi-statement plan", "live plan",
	} {
		t.Run(kind, func(t *testing.T) {
			a, s := newStatusTestApp(t, 180, 30)
			var panel layout.Panel
			var prepareRefresh func()
			var refreshed func() bool
			if kind == "query store" {
				report := NewQueryStorePanel(a, nil, "db", "")
				panel = report
				prepareRefresh = func() { report.grid.SetStatus("before") }
				refreshed = func() bool { return report.grid.Status() == "Not connected" }
			} else if strings.Contains(kind, "plan") {
				plan := new(showplan.Plan)
				if kind != "execution plan" {
					plan.Statements = []*showplan.Statement{
						{Text: "SELECT id FROM dbo.t", MissingIndexes: []showplan.MissingIndex{
							{Database: "db", Schema: "dbo", Table: "t", Equality: []string{"id"}},
						}},
						{Text: "SELECT 2"},
					}
				}
				report := NewPlanPanel(a, "Plan", plan)
				if kind == "live plan" {
					report.planView.SetLive(plan, nil)
				}
				panel = report
			} else {
				sc, _ := newGConn(t)
				report := &AGDashboard{
					app: a, conn: sc, kick: make(chan struct{}, 1),
					topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid(),
				}
				if kind == "availability group" {
					report.agName = "group"
				}
				panel = report
				prepareRefresh = func() {
					select {
					case <-report.kick:
					default:
					}
				}
				refreshed = func() bool { return len(report.kick) == 1 }
			}
			a.panels.SetActiveIndex(a.panels.AddPanel(panel))
			a.focusPanels()
			a.setStatus("Footer marker")
			a.layoutAll()
			a.draw()
			menu := s.Row(29)
			var menuStyles [180]tcell.Style
			for x := range 180 {
				_, menuStyles[x], _ = s.Get(x, 29)
			}
			for _, height := range []int{5, 6, 7, 8, 9, 10, 12, 30} {
				s.SetSize(180, height)
				a.layoutAll()
				a.draw()
				status := " Footer marker"
				if got := s.Row(height - 2); got != status+strings.Repeat(" ", 180-core.DisplayWidth(status)) {
					t.Fatalf("height %d: report painted over status message: %q", height, got)
				}
				row := s.Row(height - 1)
				if row != menu {
					t.Fatalf("height %d: report painted over action row: %q", height, row)
				}
				for x := range 180 {
					_, style, _ := s.Get(x, height-1)
					if style != menuStyles[x] {
						t.Fatalf("height %d: report changed footer style at column %d", height, x)
					}
				}
				if prepareRefresh != nil {
					prepareRefresh()
					a.testClickAt(core.DisplayWidth(row[:strings.Index(row, "Refresh")]), height-1)
					if !refreshed() {
						t.Fatalf("height %d: visible Refresh did not activate its report", height)
					}
				}
			}
		})
	}
}

func TestStatusQueryActionsFollowFocusAndExecutionState(t *testing.T) {
	a, _ := newStatusTestApp(t, 140, 30)
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusExplorer()
	if slices.Contains(statusLabels(a), "Execute") {
		t.Fatal("active query leaked its menu into Explorer focus")
	}
	a.focusPanels()
	want := []string{"Help", "Execute", "New", "EstPlan", "ActPlan", "Save", "Close", "Reconnect", "ObjectExplorerDetails", "Quit"}
	if !slices.Equal(statusLabels(a), want) {
		t.Fatalf("query actions = %v, want %v", statusLabels(a), want)
	}
	qp.editor.SetText("select 1")
	qp.editor.SelectAll()
	if got := statusLabels(a)[1]; got != "ExecuteSelection" {
		t.Fatalf("selection action = %q", got)
	}
	qp.executing = true
	if got := statusLabels(a)[1]; got != "Stop" {
		t.Fatalf("running action = %q", got)
	}
	qp.ending = "COMMIT"
	for _, action := range a.statusActions() {
		if action.Label == "Stop" && (action.Enabled == nil || action.Enabled()) {
			t.Fatal("protected transaction completion must not be cancellable")
		}
	}
	qp.executing, qp.ending = false, ""
	for _, action := range a.statusActions() {
		if (action.Label == "ExecuteSelection" || action.Label == "EstPlan") &&
			action.Enabled != nil && !action.Enabled() {
			t.Fatal("disconnection alone must not disable query connection flow")
		}
	}
}

func TestStatusFooterShortcutSurvivesInvisibleTabDropdown(t *testing.T) {
	a, _ := newStatusTestApp(t, 180, 30)
	a.panels.SetActiveIndex(a.panels.AddPanel(NewQueryPanel(a, "Query")))
	a.focusPanels()
	a.draw()
	bounds := a.panels.Bounds()
	a.testClickAt(bounds.Right()-2, bounds.Y)
	if !a.panels.OverlayActive() {
		t.Fatal("the normal-sized tab dropdown did not open")
	}
	// A one-row panel area leaves the dropdown no list row. The app's own
	// layout no longer gets there (the smallest terminal leaves two rows), so
	// shrink the panels directly.
	a.panels.SetBounds(bounds.X, bounds.Y, bounds.W, 1)
	a.draw()
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "1", tcell.ModAlt))
	if !a.helpDialog().Visible() {
		t.Fatal("an invisible tab dropdown blocked the visible Help shortcut")
	}
}

func TestStatusTinyTerminalClicksDoNotReachHiddenPanels(t *testing.T) {
	for _, size := range []struct {
		name string
		w, h int
	}{
		{"narrow", 19, 30},
		{"short", 180, 4},
	} {
		t.Run(size.name, func(t *testing.T) {
			a, s := newStatusTestApp(t, 180, 30)
			qp := NewQueryPanel(a, "Query")
			a.panels.SetActiveIndex(a.panels.AddPanel(qp))
			a.focusExplorer()
			a.draw()
			a.handleKey(tcell.NewEventKey(tcell.KeyF10, "", 0))
			if !a.menuBar.OverlayActive() {
				t.Fatal("normal F10 did not open the main menu")
			}
			s.SetSize(size.w, size.h)
			a.layoutAll()
			a.draw()
			if a.menuBar.OverlayActive() {
				t.Fatal("resizing to a too-small terminal retained an invisible main menu")
			}
			a.testClickAt(2, 0)
			if a.menuBar.OverlayActive() {
				t.Fatal("row-zero click opened an invisible main menu")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyF10, "", 0))
			if a.menuBar.OverlayActive() {
				t.Fatal("F10 opened an invisible main menu")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
			if a.connectDialog().Visible() {
				t.Fatal("hidden main-menu input activated Connect")
			}
			a.testClickAt(2, size.h-1)
			if a.panels.Focused() || a.panels.ActivePanel() != qp {
				t.Fatal("clicking the too-small terminal transferred focus to a hidden panel")
			}
			if a.statusHistoryDialog.Visible() || a.contextMenu.OverlayActive() {
				t.Fatal("clicking the too-small terminal activated hidden footer controls")
			}
			s.SetSize(180, 30)
			a.layoutAll()
			a.draw()
			a.handleKey(tcell.NewEventKey(tcell.KeyF10, "", 0))
			if !a.menuBar.OverlayActive() {
				t.Fatal("normal main-menu input did not recover after resizing back")
			}
			a.menuBar.Close()
			a.testClickAt(2, a.statusRect.Y)
			if !a.statusHistoryDialog.Visible() {
				t.Fatal("normal footer input did not recover after resizing back")
			}
		})
	}
}

func TestStatusFooterMouseHistoryAndPressOwnership(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 25)
	a.draw()
	a.testClickAt(2, a.statusRect.Y)
	if !a.statusHistoryDialog.Visible() {
		t.Fatal("status line did not open history")
	}
	a.statusHistoryDialog.Hide()
	a.modals.Sync()
	a.draw()
	var connect core.Rect
	for _, c := range a.statusMenu.Cells {
		if c.Label == "Connect" {
			connect = c.Rect
		}
	}
	if connect.IsZero() {
		t.Fatal("Connect not visible")
	}
	a.handleMouse(tcell.NewEventMouse(2, a.statusRect.Y-1, tcell.Button1, 0))
	a.handleMouse(tcell.NewEventMouse(connect.X+2, connect.Y, tcell.Button1, 0))
	a.handleMouse(tcell.NewEventMouse(connect.X+2, connect.Y, tcell.ButtonNone, 0))
	if a.connectDialog().Visible() {
		t.Fatal("drag across menu activated Connect")
	}
	a.testClickAt(connect.X+2, connect.Y)
	if !a.connectDialog().Visible() || a.statusHistoryDialog.Visible() {
		t.Fatal("Connect click must open only its connection dialog")
	}
}

func TestStatusReportsExposeOnlyActualRefreshCapabilities(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 25)
	v := NewXEventViewer(a, nil, "session", "", true)
	a.panels.SetActiveIndex(a.panels.AddPanel(v))
	a.focusPanels()
	if got := statusLabels(a); !slices.Equal(got, []string{"Help", "Close", "NewQuery", "ObjectExplorerDetails", "Refresh", "Quit"}) {
		t.Fatalf("live viewer lost the standard report footer: %v", got)
	}
	if refresh := a.statusActions()[4]; refresh.Enabled == nil || refresh.Enabled() || refresh.Action != nil {
		t.Fatal("live viewer must disable Refresh rather than start its feed")
	}
	p := NewQueryStorePanel(a, nil, "db", "")
	p.busy = true
	a.panels.SetActiveIndex(a.panels.AddPanel(p))
	actions := a.statusActions()
	if !slices.Equal(statusLabels(a), []string{"Help", "Close", "NewQuery", "ObjectExplorerDetails", "Refresh", "Quit"}) ||
		actions[4].Enabled == nil || actions[4].Enabled() {
		t.Fatal("busy Query Store must expose but disable its refresh action")
	}
}

func TestStatusOverflowKeepsItsOriginalActionsAcrossRedraws(t *testing.T) {
	a, _ := newStatusTestApp(t, 45, 25)
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	a.draw()
	row := a.statusMenu
	items := row.OverflowItems(nil, nil, row.RunCell)
	count := a.panels.Count()
	if len(items) == 0 {
		t.Fatal("narrow query footer did not overflow")
	}
	a.focusExplorer()
	a.draw()
	for _, item := range items {
		if item.Enabled() {
			t.Fatalf("old query action %q stayed enabled in Explorer", item.Label)
		}
		item.Action()
	}
	if a.connectDialog().Visible() || a.actualPlanEnabled || a.panels.Count() != count {
		t.Fatal("old overflow item ran a replacement context's action")
	}
}

func TestStatusQueryRunCannotBecomeStopAndDigitsRemainEditorInput(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 25)
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "8", tcell.ModNone))
	if qp.editor.Text() != "8" {
		t.Fatal("position number intercepted ordinary editor input")
	}
	a.draw()
	row := a.statusMenu
	cancelled := false
	qp.executing = true
	qp.cancel = func() { cancelled = true }
	row.RunCell(1)
	if cancelled {
		t.Fatal("stale Execute click became cancellation of a newer run")
	}
	qp.executing = false
	a.draw()
	a.statusMenu.RunCell(1)
	if !a.connectDialog().Visible() {
		t.Fatal("disconnected Execute did not open the existing connection flow")
	}
}

func TestStatusActualPlanRetainsEngineGateAndToggle(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, runStatusTestAction func(*testing.T, *App, string)) {
		a, _ := newStatusTestApp(t, 120, 25)
		qp := NewQueryPanel(a, "Query")
		a.panels.SetActiveIndex(a.panels.AddPanel(qp))
		a.focusPanels()
		a.draw()
		runStatusTestAction(t, a, "actual")
		a.draw()
		if !a.actualPlanEnabled || !a.statusMenu.Cells[4].Selected {
			t.Fatal("Actual Plan did not expose its toggled state")
		}
		qp.conn = fabricConn(t)
		runStatusTestAction(t, a, "actual")
		if !a.actualPlanEnabled {
			t.Fatal("Fabric gate allowed the disabled plan toggle")
		}
	})
}

func TestStatusDetailsUsesTypedSelectionAndRejectsStaleOrMultipleRows(t *testing.T) {
	testStatusActionPaths(t, func(t *testing.T, runStatusTestAction func(*testing.T, *App, string)) {
		a, pane, folder := drillTree(t, drillObjs(), true)
		a.panels.SetActiveIndex(a.panels.AddPanel(pane))
		a.focusPanels()
		pane.SetBounds(0, 0, 80, 20)
		pane.grid.SetSelectedCell(1, 0)
		target := a.detailsPropertyTarget(pane, pane, 1)
		if target == nil || target.data.Name != "Beta" || target.data.Schema != "sales" ||
			target.Parent != folder {
			t.Fatal("Properties target was reconstructed from display text, not typed identity")
		}
		selectPaneRows(pane, 1, 2)
		if a.detailsPropertyTarget(pane, pane, 1) != nil {
			t.Fatal("ambiguous multi-object selection acquired Properties")
		}
		selectPaneRows(pane, 1, 1)
		pane.rowObjsNode = folder.Parent
		if a.detailsPropertyTarget(pane, pane, 1) != nil {
			t.Fatal("stale typed rows acquired Properties on another node")
		}
		pane.rowObjsNode = folder
		if slices.Contains(statusLabels(a), "ObjectExplorerDetails") {
			t.Fatal("already visible Details offered a redundant More details action")
		}
		runStatusTestAction(t, a, "up")
		if a.explorer.Selected() != folder.Parent {
			t.Fatal("Up did not navigate from the displayed Details node")
		}
	})
}

func TestStatusDetailsSourceFollowsItsInnerFocus(t *testing.T) {
	a, pane, folder := drillTree(t, drillObjs(), true)
	folder.Expanded = true
	owner := folder.Children[0]
	columns := &explorerNode{label: "Columns", data: nodeData{Type: NodeColumns}}
	column := &explorerNode{label: "ID", data: nodeData{Type: NodeColumn, Name: "ID"}}
	a.explorer.SetChildren(owner, []*explorerNode{columns})
	a.explorer.SetChildren(columns, []*explorerNode{column})
	pane.currentNode = owner
	pane.showRows([]string{"Property", "Value"}, [][]string{{"Columns", detailFolderValue}}, nil)
	child := a.newDetailBrowser()
	child.setEmbedded(true)
	child.currentNode = columns
	child.SetBounds(0, 0, 80, 20)
	child.showRows([]string{"Name"}, [][]string{{"ID"}}, []nodeData{column.data})
	pane.objectPane = &objectDetailPane{
		owner: pane, child: child, split: layout.NewStackSplitter(""),
		summary: propsheet.NewForm(propsheet.Static("Name", owner.data.Name)),
		tabs:    controls.NewTabGroupWithPages([]controls.TabPage{{Label: "Columns", Content: child}}, nil),
	}
	pane.objectPane.tabs.ContentFocusOnly = true
	a.panels.SetActiveIndex(a.panels.AddPanel(pane))
	a.focusPanels()
	pane.SetBounds(0, 0, 80, 20)
	for _, childFocused := range []bool{false, true} {
		zone := objectSummary
		if childFocused {
			zone = objectChild
		}
		pane.objectPane.focusGroup.Select(zone)
		want := owner
		if childFocused {
			want = column
		}
		target := a.statusDetailsPropertyTarget(pane)
		if target == nil || target.data.key() != want.data.key() {
			t.Fatalf("childFocused=%v: Properties did not target the focused inner pane", childFocused)
		}
		if slices.Contains(statusLabels(a), "ObjectExplorerDetails") {
			t.Fatal("embedded Details offered a redundant More details action")
		}
	}
	p := pane.objectPane
	p.definition = editor.NewEditor(nil)
	p.definition.SetText("CREATE VIEW dbo.example AS SELECT 1;")
	p.definition.SetBounds(p.propsRect.X, p.propsRect.Y, p.propsRect.W, p.propsRect.H)
	p.focus()
	p.focusGroup.Select(objectDefinition)
	if slices.Contains(statusLabels(a), "ObjectExplorerDetails") {
		t.Fatal("definition focus offered a redundant More details action")
	}
	if a.statusDetailsPropertyTarget(pane) != owner {
		t.Fatal("definition focus did not preserve the displayed object's Properties target")
	}
	enter := a.statusActions()[1]
	if enter.key != "enter" || enter.Enabled() {
		t.Fatal("definition focus enabled row navigation")
	}
	a.runStatusAction(a.currentStatusContext(), "enter")
	if a.explorer.drill != nil {
		t.Fatal("definition focus navigated a stale row")
	}
	pane.objectPane.focusGroup.Select(objectSummary)
	if a.statusDetailsPropertyTarget(pane) != owner {
		t.Fatal("summary focus targeted the neighboring selector instead of its owner")
	}
	enter = a.statusActions()[1]
	if enter.key != "enter" || enter.Enabled() {
		t.Fatal("summary focus enabled neighboring row navigation")
	}
}

func TestSummaryPropertiesIgnoresNeighborMultiSelection(t *testing.T) {
	for _, typ := range []NodeType{NodeTable, NodeSchema} {
		t.Run(nodeTypeName(typ), func(t *testing.T) {
			a := newTestApp()
			pane := a.newDetailBrowser()
			defer pane.Close()
			owner := tablePaneNode(nodeData{})
			owner.data.Type = typ
			pane.currentNode = owner
			pane.SetBounds(0, 0, 100, 25)
			pane.SetActive(true)
			pane.showRows([]string{"Name"}, [][]string{{"First"}, {"Second"}}, nil)
			pane.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModShift))
			if pane.grid.SelectedRowCount() != 2 {
				t.Fatal("fixture did not select both previous list rows")
			}
			pane.prepareObjectPane(a, owner)
			pane.objectPane.setProperties([][]string{{"Name", owner.data.Name}})
			pane.Draw(core.NewBuffer(100, 25))
			if !pane.objectPane.summary.Focused() {
				t.Fatal("summary did not receive initial focus")
			}
			if a.statusDetailsPropertyTarget(pane) != owner {
				t.Fatal("inactive selector multi-selection suppressed owner Properties")
			}
		})
	}
}

func TestStatusDetailsPropertiesRejectPlaceholdersAndUnloadedFolders(t *testing.T) {
	a, pane, folder := drillTree(t, drillObjs(), true)
	for _, kind := range []NodeType{NodeLoading, NodeError} {
		pane.rowObjs[0] = nodeData{Type: kind}
		if a.detailsPropertyTarget(pane, pane, 0) != nil {
			t.Fatalf("placeholder type %v acquired Properties", kind)
		}
	}
	owner := folder.Children[0]
	columns := &explorerNode{label: "Columns", data: nodeData{Type: NodeColumns}}
	a.explorer.SetChildren(owner, []*explorerNode{columns})
	pane.currentNode = owner
	pane.showRows([]string{"Property", "Value"}, [][]string{{"Columns", detailFolderValue}}, nil)
	if a.detailsPropertyTarget(pane, pane, 0) != columns {
		t.Fatal("installed untyped folder did not resolve its actual tree child")
	}
	a.explorer.SetChildren(owner, nil)
	if a.detailsPropertyTarget(pane, pane, 0) != nil {
		t.Fatal("unloaded folder acquired a fabricated Properties target")
	}
	pane.showRows([]string{"Property", "Value"}, [][]string{{"Name", "display-only"}}, nil)
	if a.detailsPropertyTarget(pane, pane, 0) != owner {
		t.Fatal("ordinary property row did not use the displayed object's Properties")
	}
}

func TestStatusExplorerCommonActionsStayFirstAcrossNodesAndPanels(t *testing.T) {
	a, _ := newStatusTestApp(t, 180, 30)
	details := a.detailBrowser
	a.detailBrowser = nil
	sc, _ := newGConn(t)
	addTestConnOf(a, sc)
	root := a.explorer.Selected()
	folder := &explorerNode{label: "Databases", data: nodeData{Type: NodeDatabases}}
	a.explorer.tree.OnSelect = nil
	root.Expanded = true
	a.explorer.SetChildren(root, []*explorerNode{folder})
	a.detailBrowser = details
	panels := []int{
		0,
		a.panels.AddPanel(NewQueryPanel(a, "Query")),
		a.panels.AddPanel(NewActivityMonitor(a, sc)),
	}
	common := []string{"Help", "Connect", "NewQuery", "Disconnect", "Refresh", "Monitor"}
	var positions []core.Rect
	for _, node := range []*explorerNode{root, folder} {
		a.explorer.tree.Select(node)
		for _, panel := range panels {
			a.panels.SetActiveIndex(panel)
			a.focusExplorer()
			a.draw()
			want := slices.Clone(common)
			if node == root {
				want = append(want, "Properties")
			}
			if panel != 0 {
				want = append(want, "ObjectExplorerDetails")
			}
			want = append(want, "Quit")
			if got := statusLabels(a); !slices.Equal(got, want) {
				t.Fatalf("node %q panel %d: actions = %v, want %v", node.label, panel, got, want)
			}
			for i := range common {
				r := a.statusMenu.Cells[i].Rect
				if len(positions) < len(common) {
					positions = append(positions, r)
				} else if r != positions[i] {
					t.Fatalf("node %q panel %d: common action %q moved", node.label, panel, common[i])
				}
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyRune, "2", tcell.ModAlt))
			if !a.connectDialog().Visible() {
				t.Fatalf("node %q panel %d: Alt+2 no longer opens Connect", node.label, panel)
			}
			a.connectDialog().Hide()
			a.modals.Sync()
		}
	}
}

func TestStatusExplorerRefreshKeepsItsPositionWhenMonitorDisappears(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t)
	addTestConnOf(a, sc)
	actions := a.statusActions()
	if actions[4].key != "refresh" || actions[5].key != "activity" {
		t.Fatalf("connected Explorer actions = %v", statusLabels(a))
	}
	sc.Close()
	actions = a.statusActions()
	if actions[4].key != "refresh" ||
		slices.ContainsFunc(actions, func(action statusAction) bool { return action.key == "activity" }) {
		t.Fatalf("closed connection moved Refresh or kept Monitor: %v", statusLabels(a))
	}
}

func TestStatusExplorerPropertiesExistOnlyForSupportedNodes(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t)
	addTestConnOf(a, sc)
	root := a.explorer.Selected()
	if !slices.Contains(statusLabels(a), "Properties") {
		t.Fatal("server's existing Properties action was not offered")
	}
	folder := &explorerNode{label: "Tables", data: nodeData{Type: NodeTables}}
	a.explorer.SetChildren(root, []*explorerNode{folder})
	root.Expanded = true
	a.explorer.rebuild()
	a.explorer.tree.Select(folder)
	if slices.Contains(statusLabels(a), "Properties") {
		t.Fatal("folder without Properties acquired an invented properties action")
	}
}

func TestStatusDetailsExcludesConnectionActionsAndRootUp(t *testing.T) {
	a := newTestApp()
	displayed := addTestConn(a, "displayed")
	node := a.explorer.Selected()
	other := addTestConn(a, "selected-in-explorer")
	pane := a.newDetailBrowser()
	pane.currentNode = node
	a.panels.SetActiveIndex(a.panels.AddPanel(pane))
	a.focusPanels()
	labels := statusLabels(a)
	if !slices.Equal(labels[:4], []string{"Help", "Enter", "NewQuery", "Refresh"}) ||
		slices.Contains(labels, "Up") ||
		slices.Contains(labels, "Connect") || slices.Contains(labels, "Disconnect") {
		t.Fatalf("server Details actions = %v", labels)
	}
	a.runStatusAction(a.currentStatusContext(), "connect")
	a.runStatusAction(a.currentStatusContext(), "disconnect")
	if !displayed.IsOpen() || !other.IsOpen() || len(a.connections) != 2 || a.connectDialog().Visible() {
		t.Fatal("removed Details connection action still ran")
	}
}

// TestStatusFooterHasTenSlotsWithQuitTenthOnAltZero: the mc-style footer
// always draws ten buttons — Help first, Quit tenth, blank buttons between the
// context's actions and Quit — and Alt+0 presses the tenth.
func TestStatusFooterHasTenSlotsWithQuitTenthOnAltZero(t *testing.T) {
	a, s := newStatusTestApp(t, 120, 30)
	qp := NewQueryPanel(a, "Unsaved")
	qp.editor.SetText("SELECT 1")
	a.panels.AddPanel(qp)
	a.focusExplorer()
	a.draw()
	row := a.statusMenu
	if !row.Uniformed() || len(row.Cells) != statusSlotCount {
		t.Fatalf("Explorer footer is not ten uniform slots: %q", s.Row(a.statusMenuRect.Y))
	}
	if row.Cells[0].Label != "Help" || row.Cells[9].Label != "Quit" || row.Cells[8].Label != "" {
		t.Fatalf("slots = %v", statusLabels(a))
	}
	if got := strings.TrimSpace(s.Row(a.statusMenuRect.Y)[row.Cells[8].Rect.X:row.Cells[8].Rect.Right()]); got != "9" {
		t.Fatalf("blank slot 9 shows %q", got)
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "9", tcell.ModAlt))
	if a.confirmDialog().Visible() || a.contextMenu.OverlayActive() || a.panels.Focused() {
		t.Fatal("blank slot 9 acted")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "0", tcell.ModAlt))
	if !a.confirmDialog().Visible() {
		t.Fatal("Alt+0 did not press Quit (unsaved-changes confirmation)")
	}
}

// TestStatusPackedFooterKeepsQuitTenth: a footer too narrow for slots packs
// its actions, blank slots dropped, yet Quit stays 10 and Alt+0 presses it;
// it used to be renumbered 7, leaving Alt+0 dead.
func TestStatusPackedFooterKeepsQuitTenth(t *testing.T) {
	a, s := newStatusTestApp(t, 60, 30)
	qp := NewQueryPanel(a, "Unsaved")
	qp.editor.SetText("SELECT 1")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusExplorer()
	a.draw()
	row := s.Row(a.statusMenuRect.Y)
	if a.statusMenu.Uniformed() || len(a.statusMenu.Hidden) != 0 ||
		!strings.Contains(row, "4Discon ") || !strings.Contains(row, "10Quit") {
		t.Fatalf("60-column Explorer footer should pack everything, Quit still 10: %q", row)
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "7", tcell.ModAlt))
	if a.confirmDialog().Visible() {
		t.Fatal("Alt+7 pressed Quit on a packed footer")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, "0", tcell.ModAlt))
	if !a.confirmDialog().Visible() {
		t.Fatal("Alt+0 did not press the packed footer's Quit")
	}
}

// TestStatusLabelsHaveNoSpacesAndShrinkToFourColumns: footer labels are
// CamelCase with no spaces, and each but Close shrinks to four columns
// before the footer resorts to More.
func TestStatusLabelsHaveNoSpacesAndShrinkToFourColumns(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 30)
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	check := func(context string) {
		t.Helper()
		for _, action := range a.statusActions() {
			for _, label := range append([]string{action.Label}, action.shorts...) {
				if strings.ContainsAny(label, " .") {
					t.Errorf("%s: footer label %q has a space or dot", context, label)
				}
			}
			// Close keeps its five letters: "Clos" reads as a typo.
			labels := append([]string{action.Label}, action.shorts...)
			if w := core.DisplayWidth(labels[len(labels)-1]); w > 4 && action.Label != "Close" {
				t.Errorf("%s: %q shrinks only to %d columns", context, action.Label, w)
			}
		}
	}
	a.focusExplorer()
	check("explorer")
	a.focusPanels()
	check("query")
	qp.editor.SetText("SELECT 1")
	qp.editor.SelectAll()
	check("query selection")
	a.hideExplorer()
	check("explorer hidden")
}
