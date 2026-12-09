package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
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

func TestStatusDetailsLabelShrinksBeforeOverflow(t *testing.T) {
	a, s := newStatusTestApp(t, 240, 30)
	a.panels.SetActiveIndex(a.panels.AddPanel(NewQueryPanel(a, "Query")))
	a.focusPanels()
	for _, tc := range []struct {
		name, label string
		width       int
		overflow    bool
	}{
		{"wide", "Object Explorer Details", 240, false},
		{"shorten first", "OE Details", 110, false},
		{"overflow last", "OE Details", 70, true},
		{"grow again", "Object Explorer Details", 240, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.SetSize(tc.width, 30)
			a.layoutAll()
			a.draw()
			details := slices.IndexFunc(a.statusActions(), func(action statusAction) bool { return action.key == "details" })
			if details < 0 || a.statusMenu.Cells[details].Label != tc.label {
				t.Fatalf("width %d: Details must use %q", tc.width, tc.label)
			}
			if got := !a.statusMenu.More.Rect.IsZero(); got != tc.overflow {
				t.Fatalf("width %d: More = %v, want %v", tc.width, got, tc.overflow)
			}
			if !tc.overflow && !strings.Contains(s.Row(a.statusMenuRect.Y), tc.label) {
				t.Fatalf("width %d: Details label is not rendered", tc.width)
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
	custom := theme.Default
	custom.StatusBarSpacerPrefix = ">"
	for _, p := range []theme.Palette{theme.MCRetro, theme.Default, theme.Light, theme.MC, custom, theme.MCRetro} {
		theme.SetPalette(p)
		a.draw()
		if a.statusRect.Y != 22 || a.statusSpacerRect.Y != 23 || a.statusMenuRect.Y != 24 ||
			a.explorerSplit.FirstRect().Bottom() > 22 || a.panels.Bounds().Bottom() > 22 {
			t.Fatal("footer must reserve status, spacer, and menu below the content")
		}
		for x := range 120 {
			for _, y := range []int{22, 23} {
				_, style, _ := s.Get(x, y)
				if style.GetBackground() != p.StatusBar {
					t.Fatalf("(%d,%d) does not use the live status background", x, y)
				}
			}
		}
		if got, want := s.Row(23), "$"+strings.Repeat(" ", 119); got != want {
			t.Fatalf("spacer = %q, want %q", got, want)
		}
		if !strings.Contains(s.Row(24), "Execute") || strings.Contains(s.Row(22), "Execute") {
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
			prompt := "$"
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
				sc.Server.Info().Login = "dashboard_user"
				report := &AGDashboard{
					app: a, conn: sc, kick: make(chan struct{}, 1),
					topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid(),
				}
				if kind == "availability group" {
					report.agName = "group"
				}
				panel, prompt = report, "dashboard_user $"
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
				if got := s.Row(height - 3); got != status+strings.Repeat(" ", 180-core.DisplayWidth(status)) {
					t.Fatalf("height %d: report painted over status message: %q", height, got)
				}
				if got := s.Row(height - 2); got != prompt+strings.Repeat(" ", 180-core.DisplayWidth(prompt)) {
					t.Fatalf("height %d: report painted over login prompt: %q", height, got)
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

func TestStatusPromptTracksSelectedServerAndFocusedPanelInEveryTheme(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	a, s := newStatusTestApp(t, 160, 30)
	details := a.detailBrowser
	a.detailBrowser = nil
	sql, sqlFake := newGConn(t)
	entra, entraFake := newGConn(t)
	queryConn, queryFake := newGConn(t)
	sql.Server.Info().Login, sql.Opts.User = "rust", "not-the-authenticated-login"
	sql.Opts.Server, entra.Opts.Server = "sql-one", "entra-two"
	entra.Server.Info().Login, entra.Opts.AuthMethod = "user@example.test", config.AuthEntraDefault
	entra.Opts.User = ""
	queryConn.Server.Info().Login = "query_user"
	addTestConnOf(a, sql)
	sqlNode := a.explorer.Selected()
	addTestConnOf(a, entra)
	entraNode := a.explorer.Selected()
	qp := NewQueryPanel(a, "Query")
	qp.conn = queryConn
	queryIndex := a.panels.AddPanel(qp)
	reads := sqlFake.QueryCount() + entraFake.QueryCount() + queryFake.QueryCount()
	clickServer := func(name string, node *explorerNode) {
		t.Helper()
		a.draw()
		bounds := a.explorerSplit.FirstRect()
		for y := bounds.Y; y < bounds.Bottom(); y++ {
			if x := strings.Index(s.Row(y), name); x >= 0 {
				a.testClickAt(core.DisplayWidth(s.Row(y)[:x])+1, y)
				if a.explorer.Selected() != node || a.focus != focusOnExplorer {
					t.Fatal("click did not select and focus the intended server")
				}
				return
			}
		}
		t.Fatalf("server %q was not rendered in Object Explorer", name)
	}
	for _, step := range []struct {
		name, prompt string
		selectView   func()
	}{
		{"SQL selection", "rust $", func() { clickServer("sql-one", sqlNode) }},
		{"Entra selection", "user@example.test $", func() { clickServer("entra-two", entraNode) }},
		{"query connection", "query_user $", func() { a.panels.SetActiveIndex(queryIndex); a.focusPanels() }},
		{"disconnected query", "$", func() { qp.conn = nil }},
		{"Details connection", "rust $", func() { details.currentNode = sqlNode; a.panels.SetActiveIndex(0) }},
		{"back to Entra", "user@example.test $", func() {
			clickServer("sql-one", sqlNode)
			clickServer("entra-two", entraNode)
		}},
	} {
		step.selectView()
		for _, palette := range []theme.Palette{theme.Default, theme.Light, theme.MC, theme.MCRetro} {
			theme.SetPalette(palette)
			a.draw()
			want := step.prompt + strings.Repeat(" ", 160-core.DisplayWidth(step.prompt))
			if got := s.Row(a.statusSpacerRect.Y); got != want {
				t.Fatalf("%s: prompt = %q, want %q", step.name, got, want)
			}
		}
	}
	if got := sqlFake.QueryCount() + entraFake.QueryCount() + queryFake.QueryCount(); got != reads {
		t.Fatal("drawing the login prompt issued database reads instead of using authenticated connection metadata")
	}
}

func TestStatusPromptUsesReportConnectionsAndClearsUnavailableIdentities(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t)
	sc.Server.Info().Login = "report_user"
	details := NewDetailBrowser("Details")
	details.currentNode = &explorerNode{data: nodeData{conn: sc}}
	query := NewQueryPanel(a, "Query")
	query.conn = sc
	xe := NewXEventViewer(a, sc, "session", "", false)
	xe.conn = sc
	for _, panel := range []layout.Panel{
		query, details,
		NewQueryStorePanel(a, sc, "db", ""),
		NewLogViewer(a, sc, gosmo.ErrorLogSQLServer, 0),
		NewActivityMonitor(a, sc),
		NewReplicationMonitorPanel(a, sc),
		&AGDashboard{app: a, conn: sc, topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid()},
		xe, newLivePlanPanel(a, sc, 1),
	} {
		a.panels.SetActiveIndex(a.panels.AddPanel(panel))
		a.focusPanels()
		if got := a.statusPrompt(40); got != "report_user $" {
			t.Fatalf("%T prompt = %q, want report_user $", panel, got)
		}
	}
	reader, _ := newGConn(t)
	reader.Server.Info().Login = "reader_user"
	xe.conn = reader
	a.panels.SetActiveIndex(a.panels.FindIndex(func(p layout.Panel) bool { return p == xe }))
	if got := a.statusPrompt(40); got != "reader_user $" {
		t.Fatalf("XEvent viewer ignored its own authenticated reader: %q", got)
	}
	xe.conn = nil
	if got := a.statusPrompt(40); got != "report_user $" {
		t.Fatalf("connecting XEvent viewer lost its host's identity: %q", got)
	}
	a.panels.SetActiveIndex(a.panels.AddPanel(NewPlanPanel(a, "File", new(showplan.Plan))))
	if got := a.statusPrompt(40); got != "$" {
		t.Fatalf("a file-only panel invented a connection identity: %q", got)
	}
	a.panels.SetActiveIndex(0)
	for _, unavailable := range []*db.ServerConn{nil, {}, {Server: new(gosmo.Server)}} {
		query.conn = unavailable
		if got := a.statusPrompt(40); got != "$" {
			t.Fatalf("unavailable connection retained an identity: %q", got)
		}
	}
	query.conn = sc
	sc.Opts.User = "requested_user"
	sc.Server.Info().Login = ""
	if got := a.statusPrompt(40); got != "$" {
		t.Fatalf("missing authenticated identity rendered %q", got)
	}
	sc.Server.Info().Login = "closed_user"
	sc.Close()
	if got := a.statusPrompt(40); got != "$" {
		t.Fatalf("closed connection retained its identity: %q", got)
	}
}

func TestStatusPromptKeepsItsDollarWhenAWideLoginIsClipped(t *testing.T) {
	a, s := newStatusTestApp(t, 20, 12)
	sc, _ := newGConn(t)
	sc.Server.Info().Login = strings.Repeat("界", 16)
	qp := NewQueryPanel(a, "Query")
	qp.conn = sc
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	a.draw()
	if got := strings.TrimRight(s.Row(a.statusSpacerRect.Y), " "); got != strings.Repeat("界", 8)+"… $" {
		t.Fatalf("clipped prompt = %q; keep display-width alignment and the trailing dollar", got)
	}
	sc.Server.Info().Login = "u"
	a.draw()
	if got := s.Row(a.statusSpacerRect.Y); got != "u $"+strings.Repeat(" ", 17) {
		t.Fatalf("shorter login left the previous identity on screen: %q", got)
	}
}

func TestStatusActivityMonitorPromptUsesItsActiveReaderAfterExplorerDisconnect(t *testing.T) {
	a, s := newStatusTestApp(t, 160, 30)
	details := a.detailBrowser
	a.detailBrowser = nil
	host, _ := newGConn(t)
	feed, _ := newGConn(t)
	sessions, _ := newGConn(t)
	block, _ := newGConn(t)
	host.Server.Info().Login = "explorer_user"
	feed.Server.Info().Login = "collector_user"
	sessions.Server.Info().Login = "sessions_user"
	block.Server.Info().Login = "block_user"
	addTestConnOf(a, host)
	a.detailBrowser = details
	monitor := NewActivityMonitor(a, host)
	monitor.feedConn, monitor.sess.conn, monitor.blk.conn = feed, sessions, block
	monitor.owned = []*db.ServerConn{feed, sessions, block}
	t.Cleanup(monitor.Close)
	a.panels.SetActiveIndex(a.panels.AddPanel(monitor))
	a.focusPanels()
	checkPrompt := func(tab amTab, want string) {
		t.Helper()
		monitor.tab = tab
		a.draw()
		if got := strings.TrimRight(s.Row(a.statusSpacerRect.Y), " "); got != want {
			t.Fatalf("tab %d prompt = %q, want %q", tab, got, want)
		}
	}
	checkPrompt(amTabHistory, "collector_user $")
	checkPrompt(amTabSessions, "sessions_user $")
	checkPrompt(amTabBlock, "block_user $")
	monitor.sess.conn = nil
	checkPrompt(amTabSessions, "explorer_user $")
	monitor.sess.conn = sessions
	a.disconnect(host)
	if host.IsOpen() || !feed.IsOpen() || !sessions.IsOpen() || !block.IsOpen() {
		t.Fatal("Explorer disconnect did not preserve the monitor's independently owned readers")
	}
	checkPrompt(amTabHistory, "collector_user $")
	checkPrompt(amTabSessions, "sessions_user $")
	checkPrompt(amTabBlock, "block_user $")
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
	want := []string{"Help", "New", "Execute", "Est. Plan", "Act. Plan", "Save", "Close", "Reconnect", "OE Details", "Quit"}
	if !slices.Equal(statusLabels(a), want) {
		t.Fatalf("query actions = %v, want %v", statusLabels(a), want)
	}
	qp.editor.SetText("select 1")
	qp.editor.SelectAll()
	if got := statusLabels(a)[2]; got != "Execute Selection" {
		t.Fatalf("selection action = %q", got)
	}
	qp.executing = true
	if got := statusLabels(a)[2]; got != "Stop" {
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
		if (action.Label == "Execute Selection" || action.Label == "Est. Plan") &&
			action.Enabled != nil && !action.Enabled() {
			t.Fatal("disconnection alone must not disable query connection flow")
		}
	}
}

func TestStatusFooterShortcutSurvivesInvisibleTabDropdown(t *testing.T) {
	a, s := newStatusTestApp(t, 180, 30)
	a.panels.SetActiveIndex(a.panels.AddPanel(NewQueryPanel(a, "Query")))
	a.focusPanels()
	a.draw()
	bounds := a.panels.Bounds()
	a.testClickAt(bounds.Right()-2, bounds.Y)
	if !a.panels.OverlayActive() {
		t.Fatal("the normal-sized tab dropdown did not open")
	}
	s.SetSize(180, 5)
	a.layoutAll()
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
			if a.focus != focusOnExplorer || a.panels.ActivePanel() != qp {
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

func TestStatusFooterMouseHistorySpacerAndPressOwnership(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 25)
	a.draw()
	a.testClickAt(2, a.statusSpacerRect.Y)
	if a.statusHistoryDialog.Visible() {
		t.Fatal("spacer opened history")
	}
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
	a.handleMouse(tcell.NewEventMouse(2, a.statusSpacerRect.Y, tcell.Button1, 0))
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
	if got := statusLabels(a); !slices.Equal(got, []string{"Help", "Close", "OE Details", "Quit"}) {
		t.Fatalf("live viewer must not turn F5/start feed into Refresh: %v", got)
	}
	p := NewQueryStorePanel(a, nil, "db", "")
	p.busy = true
	a.panels.SetActiveIndex(a.panels.AddPanel(p))
	actions := a.statusActions()
	if !slices.Equal(statusLabels(a), []string{"Help", "Close", "Refresh", "OE Details", "Quit"}) ||
		actions[2].Enabled == nil || actions[2].Enabled() {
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
	row.RunCell(2)
	if cancelled {
		t.Fatal("stale Execute click became cancellation of a newer run")
	}
	qp.executing = false
	a.draw()
	a.statusMenu.RunCell(2)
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
		if slices.Contains(statusLabels(a), "OE Details") {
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
	child.embedded = true
	child.currentNode = columns
	child.SetBounds(0, 0, 80, 20)
	child.showRows([]string{"Name"}, [][]string{{"ID"}}, []nodeData{column.data})
	pane.objectPane = &objectDetailPane{
		owner: pane, child: child, split: layout.NewStackSplitter(""),
		config: objectDetailConfig{selectorWidth: 20},
	}
	a.panels.SetActiveIndex(a.panels.AddPanel(pane))
	a.focusPanels()
	pane.SetBounds(0, 0, 80, 20)
	for _, childFocused := range []bool{false, true} {
		pane.objectPane.childFocused = childFocused
		want := columns
		if childFocused {
			want = column
		}
		target := a.statusDetailsPropertyTarget(pane)
		if target == nil || target.data.key() != want.data.key() {
			t.Fatalf("childFocused=%v: Properties did not target the focused inner pane", childFocused)
		}
		if slices.Contains(statusLabels(a), "OE Details") {
			t.Fatal("embedded Details offered a redundant More details action")
		}
	}
	pane.objectPane.childFocused, pane.objectPane.definitionFocused = false, true
	if slices.Contains(statusLabels(a), "OE Details") {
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
	common := []string{"Help", "Connect", "New Query", "Disconnect", "Refresh", "Monitor"}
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
				want = append(want, "OE Details")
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
	if !slices.Equal(labels[:4], []string{"Help", "Enter", "New Query", "Refresh"}) ||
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
