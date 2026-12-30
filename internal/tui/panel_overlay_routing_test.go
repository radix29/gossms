package tui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func TestMultiGridPanelRetiresOriginalCapture(t *testing.T) {
	type eventPanel interface {
		SetBounds(int, int, int, int)
		SetActive(bool)
		HandleMouse(*tcell.EventMouse) bool
		HandleKey(*tcell.EventKey) bool
	}
	type fixture struct {
		panel eventPanel
		grid  *controls.DataGrid
		split *layout.Splitter
	}
	for _, kind := range []string{"compare", "query-store", "replication"} {
		for _, action := range []string{"popup-release", "resize", "blur", "callback-resize"} {
			t.Run(kind+"/"+action, func(t *testing.T) {
				a := newTestApp()
				var f fixture
				switch kind {
				case "compare":
					plan := mustParsePlan(t, comparePlanXML("IX_date", 10, 1))
					p := NewPlanComparePanel(a, "Compare", plan, plan)
					f = fixture{p, p.props, p.split}
				case "query-store":
					p := NewQueryStorePanel(a, nil, "appdb", "")
					f = fixture{p, p.grid, p.planSplit}
				case "replication":
					p := NewReplicationMonitorPanel(a, nil)
					f = fixture{p, p.pubsGrid, p.splits[0]}
				}
				f.panel.SetBounds(0, 0, 120, 60)
				f.panel.SetActive(true)
				rows := make([][]string, 80)
				for i := range rows {
					rows[i] = []string{fmt.Sprintf("owned-row-%03d", i)}
				}
				f.grid.OnSelectRow = nil
				f.grid.OnShowValue = nil
				f.grid.SetMaxCellWidth(40)
				f.grid.SetData([]string{"Value"}, rows)
				screen := core.NewBuffer(120, 60)
				f.grid.Draw(screen)
				x, y := -1, -1
				for row := range 60 {
					if col := strings.Index(screen.Row(row), "owned-row-001"); col >= 0 {
						x, y = col, row
						break
					}
				}
				if x < 0 {
					t.Fatal("fixture did not render the second actual data row")
				}
				if action == "callback-resize" {
					f.grid.OnSelectRow = func(int) { f.panel.SetBounds(1, 0, 119, 60) }
				}
				f.panel.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
				if f.grid.SelectedRow() != 1 {
					t.Fatal("fixture did not capture the actual grid press")
				}
				if action == "popup-release" {
					f.grid.ShowValue()
					if !f.grid.OverlayActive() {
						t.Fatal("fixture did not open the actual value viewer")
					}
				} else {
					switch action {
					case "resize":
						f.panel.SetBounds(1, 0, 119, 60)
					case "blur":
						f.panel.SetActive(false)
						f.panel.SetActive(true)
					}
					snapshot := func() string {
						screen := core.NewBuffer(120, 60)
						f.grid.Draw(screen)
						var text strings.Builder
						for row := range 60 {
							text.WriteString(screen.Row(row))
						}
						return text.String()
					}
					before, split := snapshot(), f.split.SplitPos()
					f.panel.HandleMouse(tcell.NewEventMouse(x, y+1, tcell.Button1, 0))
					f.panel.HandleMouse(tcell.NewEventMouse(x, f.split.SplitPos(), tcell.Button1, 0))
					f.panel.HandleMouse(tcell.NewEventMouse(x, y, tcell.WheelDown, 0))
					if snapshot() != before || f.split.SplitPos() != split {
						t.Fatal("held motion or wheel reached the retired owner's layout")
					}
				}
				f.panel.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
				if action == "popup-release" {
					f.panel.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
					if f.grid.OverlayActive() {
						t.Fatal("Escape did not dismiss the viewer")
					}
				}
				x, y = f.split.Bounds().X+2, f.split.SplitPos()
				f.panel.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
				f.panel.HandleMouse(tcell.NewEventMouse(x, y+2, tcell.Button1, 0))
				f.panel.HandleMouse(tcell.NewEventMouse(x, y+2, tcell.ButtonNone, 0))
				if f.split.SplitPos() != y+2 {
					t.Fatal("the first fresh splitter drag was lost after physical release")
				}
			})
		}
	}
}

func TestReportRegionsActualAppRouteKeepsHeldWheelAndPopupOwnership(t *testing.T) {
	for _, kind := range []string{"query-store", "replication", "compare", "always-on"} {
		t.Run(kind, func(t *testing.T) {
			a, _ := newStatusTestApp(t, 150, 60)
			var panel layout.Panel
			var first, second *controls.DataGrid
			switch kind {
			case "query-store":
				p := NewQueryStorePanel(a, nil, "appdb", "")
				panel, first, second = p, p.grid, p.plansGrid
			case "replication":
				p := NewReplicationMonitorPanel(a, nil)
				panel, first, second = p, p.pubsGrid, p.agentsGrid
			case "compare":
				plan := mustParsePlan(t, comparePlanXML("IX_date", 10, 1))
				p := NewPlanComparePanel(a, "Compare", plan, plan)
				panel, first, second = p, p.props, p.ops
			case "always-on":
				p := &AGDashboard{app: a, topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid()}
				panel, first, second = p, p.topGrid, p.bottomGrid
			}
			a.panels.SetActiveIndex(a.panels.AddPanel(panel))
			a.focusPanels()
			a.layoutAll()
			for _, grid := range []*controls.DataGrid{first, second} {
				grid.OnSelectRow, grid.OnShowValue = nil, nil
				grid.SetMaxCellWidth(40)
				rows := make([][]string, 100)
				for i := range rows {
					rows[i] = []string{fmt.Sprintf("record-%03d", i)}
				}
				grid.SetData([]string{"Value"}, rows)
			}
			snapshot := func(grid *controls.DataGrid) string {
				buffer := core.NewBuffer(150, 60)
				grid.Draw(buffer)
				var text strings.Builder
				for y := range 60 {
					text.WriteString(buffer.Row(y))
				}
				return text.String()
			}
			if first.Bounds().H < 4 || second.Bounds().H < 4 ||
				!strings.Contains(snapshot(second), "record-000") {
				t.Fatal("fixture did not expose both actual populated report grids")
			}
			x, y := first.Bounds().X+2, first.Bounds().Y+2
			a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			before := snapshot(second)
			x, y = second.Bounds().X+2, second.Bounds().Y+2
			a.handleMouse(tcell.NewEventMouse(x, y, tcell.WheelDown, 0))
			if snapshot(second) != before || a.activeClipboardTarget() != clipboardTarget(first) {
				t.Fatal("App-level held wheel escaped the original report child")
			}
			a.handleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
			a.handleMouse(tcell.NewEventMouse(x, y, tcell.WheelDown, 0))
			if snapshot(second) == before {
				t.Fatal("first independent wheel after physical release did not scroll the second grid")
			}
			a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			a.handleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
			second.ShowValue()
			if !a.panels.OverlayActive() {
				t.Fatal("the actual replacement focus child could not open its popup")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
			if a.panels.OverlayActive() {
				t.Fatal("App Escape did not reach the native report overlay")
			}
		})
	}
}

func TestPanelValuePopupComposesAfterWorkspaceFrames(t *testing.T) {
	for _, kind := range []string{"details", "nested-details", "query"} {
		for _, ratio := range []float64{0.2, 0.3} {
			t.Run(fmt.Sprintf("%s/%.1f", kind, ratio), func(t *testing.T) {
				a, s := newStatusTestApp(t, 100, 30)
				a.explorerSplit.SetRatio(ratio)
				var grid *controls.DataGrid
				if kind == "query" {
					qp := NewQueryPanel(a, "Query")
					a.panels.SetActiveIndex(a.panels.AddPanel(qp))
					qp.setResult(&query.Result{Sets: []query.ResultSet{{
						Columns: []string{"Value"}, Rows: [][]string{{"┌│└─ popup value"}},
					}}}, false)
					grid = qp.results
				} else {
					db := NewDetailBrowser("Details")
					a.panels.SetActiveIndex(a.panels.AddPanel(db))
					t.Cleanup(db.Close)
					grid = db.grid
					if kind == "nested-details" {
						db.prepareObjectPane(a, &explorerNode{data: nodeData{Type: NodeTable, Name: "Table"}})
						db.objectPane.tabs.SetPages([]controls.TabPage{{Label: "Columns"}})
						grid = db.objectPane.child.grid
					}
					grid.SetData([]string{"Value"}, [][]string{{"┌│└─ popup value"}})
				}
				a.focusPanels()
				a.layoutAll()
				a.draw()
				baseline := tuikittest.NewScreen(100, 30)
				s.Blit(baseline, core.Rect{W: 100, H: 30}, core.Rect{W: 100, H: 30})
				expected := tuikittest.NewScreen(100, 30)
				s.Blit(expected, core.Rect{W: 100, H: 30}, core.Rect{W: 100, H: 30})
				grid.ShowValue()
				if !a.panels.OverlayActive() {
					t.Fatal("fixture did not open the real Show Value popup")
				}
				grid.DrawOverlay(expected)
				if expected.RuneAt(20, 9) != '┌' || expected.RuneAt(20, 20) != '└' ||
					expected.StyleAt(20, 9) != theme.On(theme.Active().DialogBg, theme.Active().DialogBorder) {
					t.Fatal("fixture no longer has the reported 60x12 popup at (20,9)")
				}
				if ratio == 0.2 && a.explorerSplit.SplitPos() != 20 {
					t.Fatalf("splitter is at %d, want column 20", a.explorerSplit.SplitPos())
				}
				a.draw()
				for _, point := range [][2]int{{20, 9}, {20, 10}, {20, 20}, {79, 9}, {5, 6}, {20, 6}} {
					x, y := point[0], point[1]
					if s.RuneAt(x, y) != expected.RuneAt(x, y) || s.StyleAt(x, y) != expected.StyleAt(x, y) {
						t.Errorf("popup composition at (%d,%d) = %q %v, want %q %v",
							x, y, s.RuneAt(x, y), s.StyleAt(x, y), expected.RuneAt(x, y), expected.StyleAt(x, y))
					}
				}
				a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
				a.draw()
				for y := range 30 {
					for x := range 100 {
						if s.RuneAt(x, y) != baseline.RuneAt(x, y) || s.StyleAt(x, y) != baseline.StyleAt(x, y) {
							t.Fatalf("dismissal did not restore the background at (%d,%d)", x, y)
						}
					}
				}
			})
		}
	}
}

func TestQueryPhasesOnlyPaintTheVisibleResultsOverlay(t *testing.T) {
	for _, mode := range []string{"grid", "messages", "text", "hidden"} {
		t.Run(mode, func(t *testing.T) {
			qp := NewQueryPanel(newTestApp(), "Query")
			qp.SetBounds(0, 0, 100, 30)
			qp.setResult(&query.Result{Sets: []query.ResultSet{{
				Columns: []string{"Value"}, Rows: [][]string{{"retained value"}},
			}}}, false)
			switch mode {
			case "messages":
				qp.tabs.SetActiveIndex(qp.messagesTabIndex())
			case "text":
				qp.SetResultsMode(ResultsModeText)
			case "hidden":
				qp.resultsShown = false
				qp.SetBounds(0, 0, 100, 30)
			}
			expected := tuikittest.NewScreen(100, 30)
			qp.DrawContent(expected)
			qp.results.ShowValue()
			if !qp.results.OverlayActive() {
				t.Fatal("fixture did not retain the real grid viewer")
			}
			actual := tuikittest.NewScreen(100, 30)
			compare := func(phase string) {
				t.Helper()
				for y := range 30 {
					for x := range 100 {
						if actual.RuneAt(x, y) != expected.RuneAt(x, y) ||
							actual.StyleAt(x, y) != expected.StyleAt(x, y) {
							t.Fatalf("%s painted an unexpected overlay at (%d,%d)", phase, x, y)
						}
					}
				}
			}
			qp.DrawContent(actual)
			compare("content phase")
			if mode == "grid" {
				qp.results.DrawOverlay(expected)
			}
			qp.DrawOverlay(actual)
			compare("overlay phase")
		})
	}
}

func TestPlainDetailsIgnoresKeysWithoutVisibleRows(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	theme.SetPalette(theme.Default)
	for _, height := range []int{5, 7, 8, 9} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			a, s := newStatusTestApp(t, 100, 30)
			browser := a.detailBrowser
			browser.showRows([]string{"Name"}, [][]string{{"first"}, {"second"}, {"third"}}, nil)
			browser.grid.SetSelectedCell(1, 0)
			activated := -1
			browser.OnRowEnter = func(row int) bool { activated = row; return true }
			a.focusPanels()
			s.SetSize(100, height)
			a.layoutAll()
			a.draw()
			if browser.grid.Bounds().H > 3 || browser.objectPane != nil {
				t.Fatal("fixture has a visible data row or nested pane")
			}
			for _, key := range []tcell.Key{tcell.KeyDown, tcell.KeyHome, tcell.KeyEnd, tcell.KeyEnter} {
				a.handleKey(tcell.NewEventKey(key, "", 0))
				if row, col := browser.grid.CursorCell(); row != 1 || col != 0 || activated != -1 {
					t.Errorf("key %v navigated or activated hidden Details: cursor=(%d,%d), activated=%d",
						key, row, col, activated)
				}
			}
			browser.grid.ShowValue()
			if !browser.grid.OverlayActive() {
				t.Fatal("fixture did not retain the real viewer above short bounds")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
			if browser.grid.OverlayActive() {
				t.Fatal("hidden-row guard blocked dismissal of the visible viewer")
			}
			s.SetSize(100, 30)
			a.layoutAll()
			a.draw()
			a.handleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
			a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
			if row, _ := browser.grid.CursorCell(); row != 2 || activated != 2 {
				t.Fatal("growing Details did not restore visible row navigation and activation")
			}
		})
	}
}

func TestPlainDetailsParentOnlyKeysKeepVisibleParentReachable(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	theme.SetPalette(theme.MCRetro)
	a, s := newStatusTestApp(t, 100, 30)
	browser := a.detailBrowser
	browser.showRows([]string{"Name"}, [][]string{{"first"}, {"second"}}, nil)
	browser.grid.SetSelectedCell(1, 0)
	parentCalls, rowCalls := 0, 0
	browser.grid.OnParentClick = func() { parentCalls++ }
	browser.grid.CanNavigateParent = func() bool { return true }
	browser.OnRowEnter = func(int) bool { rowCalls++; return true }
	a.focusPanels()
	s.SetSize(100, 9)
	a.layoutAll()
	a.draw()
	r := browser.grid.Bounds()
	if r.H != 3 || !browser.grid.ParentRowAt(r.X, r.Y+1) {
		t.Fatal("fixture does not show only parent chrome")
	}
	browser.grid.ShowValue()
	if !browser.grid.OverlayActive() {
		t.Fatal("fixture did not open the actual value viewer")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
	if browser.grid.OverlayActive() || browser.grid.SelectedRow() != 1 {
		t.Fatal("overlay dismissal normalized parent focus or failed to close the viewer")
	}
	for _, key := range []tcell.Key{
		tcell.KeyDown, tcell.KeyHome, tcell.KeyEnd, tcell.KeyPgUp,
		tcell.KeyPgDn, tcell.KeyUp, tcell.KeyLeft, tcell.KeyRight,
	} {
		a.handleKey(tcell.NewEventKey(key, "", 0))
		if row, col := browser.grid.CursorCell(); row != 1 || col != 0 {
			t.Error("parent-only navigation changed the remembered hidden data cursor")
		}
		if browser.grid.SelectedRow() != -1 {
			t.Error("parent-only navigation exposed the hidden data selection")
		}
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	if parentCalls != 1 || rowCalls != 0 {
		t.Fatalf("parent-only Enter: parent=%d data=%d", parentCalls, rowCalls)
	}
}

func TestBottomResultsMenuStaysVisibleAndClickableOverTheFooter(t *testing.T) {
	a, s := newStatusTestApp(t, 180, 30)
	a.cfg.MaxCellLength = 80
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	rows := make([][]string, 30)
	for i := range rows {
		rows[i] = []string{"value"}
	}
	qp.setResult(&query.Result{Sets: []query.ResultSet{{Columns: []string{"Value"}, Rows: rows}}}, false)
	a.draw()
	g := qp.results.Bounds()
	x, y := -1, -1
	for row := g.Bottom() - 1; row >= g.Y; row-- {
		if col := strings.Index(s.Row(row), "value"); col >= 0 {
			x, y = core.DisplayWidth(s.Row(row)[:col]), row
			break
		}
	}
	if y < 0 {
		t.Fatal("fixture did not render a results data row")
	}
	a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button2, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	if !qp.results.OverlayActive() {
		t.Fatal("fixture did not open the bottom data row's menu")
	}
	clickVisible := func(label string) {
		t.Helper()
		a.draw()
		for y := range 30 {
			if x := strings.Index(s.Row(y), label); x >= 0 {
				a.testClickAt(core.DisplayWidth(s.Row(y)[:x]), y)
				return
			}
		}
		t.Fatalf("open panel menu's %q was painted over by the footer", label)
	}
	clickVisible("Export Results")
	clickVisible("To CSV File...")
	if !a.fileDialog().Visible() {
		t.Fatal("clicking the visible export cascade did not open its save dialog")
	}
	a.fileDialog().Hide()
}

func TestTinyTerminalRetainsPanelMenuWithoutDispatchingHiddenInput(t *testing.T) {
	for _, size := range []struct {
		name string
		w, h int
	}{{"narrow", 19, 30}, {"short", 180, 4}} {
		inputs := []string{"keyboard", "mouse", "quit"}
		if size.w < 20 {
			inputs = append(inputs, "hover")
		}
		for _, input := range inputs {
			t.Run(size.name+"/"+input, func(t *testing.T) {
				a, s := newStatusTestApp(t, 180, 30)
				a.cfg.MaxCellLength = 80
				qp := NewQueryPanel(a, "Query")
				a.panels.SetActiveIndex(a.panels.AddPanel(qp))
				a.focusPanels()
				a.hideExplorer()
				qp.setResult(&query.Result{Sets: []query.ResultSet{{
					Columns: []string{"Value"}, Rows: [][]string{{"value"}},
				}}}, false)
				copied := ""
				qp.results.OnCopyRequest = func(text string) { copied = text }
				a.draw()
				for y := range 30 {
					if x := strings.Index(s.Row(y), "value"); x >= 0 {
						a.handleMouse(tcell.NewEventMouse(core.DisplayWidth(s.Row(y)[:x]), y, tcell.Button2, 0))
						a.handleMouse(tcell.NewEventMouse(0, 0, tcell.ButtonNone, 0))
						break
					}
				}
				if !qp.results.OverlayActive() {
					t.Fatal("fixture did not open the results cell menu")
				}
				a.handleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
				a.draw()
				hoverX, hoverY := -1, -1
				for y := range 30 {
					if x := strings.Index(s.Row(y), "Show Value"); x >= 0 {
						hoverX, hoverY = core.DisplayWidth(s.Row(y)[:x]), y
						break
					}
				}
				if input == "hover" && (hoverX < 0 || hoverX >= size.w || hoverY >= size.h) {
					t.Fatal("fixture's alternate menu item is not inside the resized terminal")
				}
				s.SetSize(size.w, size.h)
				a.layoutAll()
				a.draw()
				switch input {
				case "quit":
					qp.editor.SetText("SELECT 1")
					if a.handleKey(tcell.NewEventKey(tcell.KeyCtrlQ, "", 0)) || !a.confirmDialog().Visible() {
						t.Fatal("hidden panel menu prevented the unsaved-changes quit prompt")
					}
					return
				case "keyboard":
					a.handleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
					a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
				case "hover":
					a.handleMouse(tcell.NewEventMouse(hoverX, hoverY, tcell.ButtonNone, 0))
				default:
					a.testClickAt(2, 0)
				}
				if copied != "" || !qp.results.OverlayActive() {
					t.Fatal("hidden panel menu processed input in a too-small terminal")
				}
				// Undersize input is limited to Escape and Ctrl+Q
				// (screenTooSmall); Escape must still reach the top modal.
				a.alertDialog().ShowAlert("Alert", "Visible modal")
				a.modals.Sync()
				a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
				a.modals.Sync()
				if a.alertDialog().Visible() || !qp.results.OverlayActive() {
					t.Fatal("hidden panel menu interfered with the visible modal")
				}
				s.SetSize(180, 30)
				a.layoutAll()
				a.draw()
				a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
				if copied != "value" || qp.results.OverlayActive() {
					t.Fatal("restored menu did not retain and activate its original selection")
				}
			})
		}
	}
}

func TestNarrowQueryGuttersPreserveWorkspaceSides(t *testing.T) {
	a, s := newStatusTestApp(t, 120, 26)
	a.cfg.MaxCellLength = 80
	a.explorerSplit.SetRatio(0.8)
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	rows := make([][]string, 40)
	for i := range rows {
		rows[i] = []string{"value"}
	}
	for _, results := range []bool{false, true} {
		if results {
			qp.setResult(&query.Result{Sets: []query.ResultSet{{
				Columns: []string{"Value"}, Rows: rows,
			}}}, false)
		}
		for _, wrap := range []bool{false, true} {
			qp.editor.SetWrapMode(wrap)
			for _, width := range []int{120, 35, 30, 20, 60} {
				s.SetSize(width, 26)
				a.layoutAll()
				a.draw()
				r := a.panels.Bounds()
				for y := r.Y + 1; y < r.Bottom()-1; y++ {
					for _, x := range []int{r.X, r.Right() - 1} {
						sides := "│┤"
						if x == r.X {
							sides = "│├┤┼"
						}
						if got := s.RuneAt(x, y); !strings.ContainsRune(sides, got) {
							t.Fatalf("results=%v wrap=%v terminal=%d: workspace side (%d,%d) = %q",
								results, wrap, width, x, y, got)
						}
					}
				}
			}
		}
	}
}

func TestMinimumHeightKeepsResultsPopupVisibleAndActionable(t *testing.T) {
	a, s := newStatusTestApp(t, 100, 30)
	a.cfg.MaxCellLength = 80
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	a.focusPanels()
	qp.setResult(&query.Result{Sets: []query.ResultSet{{
		Columns: []string{"Value"}, Rows: [][]string{{"value"}},
	}}}, false)
	copied := ""
	qp.results.OnCopyRequest = func(text string) { copied = text }
	a.draw()
	for y := range 30 {
		if x := strings.Index(s.Row(y), "value"); x >= 0 {
			a.handleMouse(tcell.NewEventMouse(core.DisplayWidth(s.Row(y)[:x]), y, tcell.Button2, 0))
			a.handleMouse(tcell.NewEventMouse(0, 0, tcell.ButtonNone, 0))
			break
		}
	}
	if !qp.results.OverlayActive() {
		t.Fatal("fixture did not open the native results menu")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
	s.SetSize(100, 5)
	a.layoutAll()
	a.draw()
	visible := false
	for y := range 5 {
		visible = visible || strings.Contains(s.Row(y), "Copy")
	}
	if !visible {
		t.Fatal("supported minimum height hid the still-active results popup")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	if copied != "value" || qp.results.OverlayActive() {
		t.Fatal("visible Copy action did not copy the selected cell and dismiss the menu")
	}
	a.draw()
	r := a.panels.Bounds()
	// The left corner is on the splitter bar the explorer's frame shares: the
	// focused frame's corner.
	corner := '┘'
	if a.panels.Focused() {
		corner = '└'
	}
	if s.RuneAt(r.X, r.Bottom()-1) != corner || s.RuneAt(r.Right()-1, r.Bottom()-1) != '┘' {
		t.Fatal("dismissing the popup did not restore the empty workspace frame")
	}
}

// Every panel whose HandleMouse gives a child overlay first refusal reports it
// through layout.OverlayPanel, or App.handleMouse routes a press outside the
// panel by position and the overlay never sees it.
var (
	_ layout.LayeredPanel = (*ActivityMonitor)(nil)
	_ layout.LayeredPanel = (*AGDashboard)(nil)
	_ layout.LayeredPanel = (*DetailBrowser)(nil)
	_ layout.LayeredPanel = (*LivePlanPanel)(nil)
	_ layout.LayeredPanel = (*LogViewer)(nil)
	_ layout.LayeredPanel = (*PlanComparePanel)(nil)
	_ layout.LayeredPanel = (*PlanPanel)(nil)
	_ layout.LayeredPanel = (*PolicyEvaluationPanel)(nil)
	_ layout.LayeredPanel = (*PolicyHistoryPanel)(nil)
	_ layout.LayeredPanel = (*SSISOperationsPanel)(nil)
	_ layout.LayeredPanel = (*QueryPanel)(nil)
	_ layout.LayeredPanel = (*QueryStorePanel)(nil)
	_ layout.LayeredPanel = (*ReplicationMonitorPanel)(nil)
	_ layout.LayeredPanel = (*XEventViewer)(nil)

	_ layout.OverlayPanel = (*ActivityMonitor)(nil)
	_ layout.OverlayPanel = (*AGDashboard)(nil)
	_ layout.OverlayPanel = (*DetailBrowser)(nil)
	_ layout.OverlayPanel = (*LivePlanPanel)(nil)
	_ layout.OverlayPanel = (*LogViewer)(nil)
	_ layout.OverlayPanel = (*PlanComparePanel)(nil)
	_ layout.OverlayPanel = (*PlanPanel)(nil)
	_ layout.OverlayPanel = (*PolicyEvaluationPanel)(nil)
	_ layout.OverlayPanel = (*PolicyHistoryPanel)(nil)
	_ layout.OverlayPanel = (*SSISOperationsPanel)(nil)
	_ layout.OverlayPanel = (*QueryPanel)(nil)
	_ layout.OverlayPanel = (*QueryStorePanel)(nil)
	_ layout.OverlayPanel = (*ReplicationMonitorPanel)(nil)
	_ layout.OverlayPanel = (*XEventViewer)(nil)
)

// The Details pane's cell menu stayed open when a press landed in Object
// Explorer: App.handleMouse routed by position, so the grid never saw the
// press that core.MouseHandler says dismisses it. It must close; a right-click
// then falls through to the tree row (to open the next menu there), a left
// click stops at the dismissal (controls.ContextMenu.HandleMouse).
func TestAPressInTheExplorerClosesTheDetailsCellMenu(t *testing.T) {
	for _, button := range []tcell.ButtonMask{tcell.Button1, tcell.Button2} {
		a := newDragTestApp(t, 3)
		db := NewDetailBrowser("Details")
		a.panels.AddPanel(db)
		right := a.explorerSplit.SecondRect()
		a.panels.SetBounds(right.X, right.Y, right.W, right.H)
		db.grid.SetData([]string{"Name"}, [][]string{{"a"}, {"b"}, {"c"}})

		g := db.grid.Bounds()
		a.handleMouse(tcell.NewEventMouse(g.X+2, g.Y+2, tcell.Button2, 0))
		a.handleMouse(tcell.NewEventMouse(g.X+2, g.Y+2, tcell.ButtonNone, 0))
		if !db.OverlayActive() {
			t.Fatal("setup: the right-click opened no cell menu")
		}

		y := draggableChildRow(t, a)
		before := a.explorer.Selected()
		a.handleMouse(tcell.NewEventMouse(dragTestLabelX, y, button, 0))
		a.handleMouse(tcell.NewEventMouse(dragTestLabelX, y, tcell.ButtonNone, 0))
		if db.OverlayActive() {
			t.Errorf("button %v in Object Explorer left the Details cell menu open", button)
		}
		want := before
		if button == tcell.Button2 {
			want = a.explorer.NodeAt(dragTestLabelX, y)
		}
		if got := a.explorer.Selected(); got != want {
			t.Errorf("button %v: tree selection = %q, want %q (Button2 falls through, Button1 stops)",
				button, got.label, want.label)
		}
	}
}

// countingComparePanel counts the App's mouse deliveries to the real panel.
type countingComparePanel struct {
	*PlanComparePanel
	mouse int
}

func (p *countingComparePanel) HandleMouse(ev *tcell.EventMouse) bool {
	p.mouse++
	return p.PlanComparePanel.HandleMouse(ev)
}

// TestPlanCompareAppRouteRightClickFallThroughAndResendGate: a
// right-click outside one grid's menu closes it and opens the other grid's
// menu in the same App event, and a resend of that press over the first grid
// never reaches the panel.
func TestPlanCompareAppRouteRightClickFallThroughAndResendGate(t *testing.T) {
	a, screen := newStatusTestApp(t, 150, 60)
	plan := mustParsePlan(t, comparePlanXML("IX_date", 10, 1))
	p := &countingComparePanel{PlanComparePanel: NewPlanComparePanel(a, "Compare", plan, plan)}
	a.panels.SetActiveIndex(a.panels.AddPanel(p))
	a.focusPanels()
	a.layoutAll()
	first, second := p.props, p.ops
	builds := map[*controls.DataGrid]int{}
	for i, grid := range []*controls.DataGrid{first, second} {
		grid.OnSelectRow, grid.OnShowValue = nil, nil
		grid.SetMaxCellWidth(40)
		rows := make([][]string, 100)
		for r := range rows {
			rows[r] = []string{fmt.Sprintf("grid%d-%03d", i, r)}
		}
		grid.SetData([]string{"Value"}, rows)
		grid.OnMenuItems = func() []controls.MenuItem {
			builds[grid]++
			return []controls.MenuItem{{Label: fmt.Sprintf("Grid %d Action", i), Action: func() {}}}
		}
	}
	// painted returns a fully painted data cell of grid at least skip rows
	// below its top that the given menu label does not cover.
	painted := func(grid *controls.DataGrid, prefix string, skip int) (int, int) {
		t.Helper()
		a.draw()
		b := grid.Bounds()
		for y := b.Y + skip; y < b.Bottom(); y++ {
			row := screen.Row(y)
			if loc := regexp.MustCompile(prefix + `\d{3}`).FindStringIndex(row); loc != nil &&
				b.Contains(loc[0], y) && !strings.Contains(row, " Action") {
				return loc[0] + 1, y
			}
		}
		t.Fatalf("no painted %s cell outside the open menu", prefix)
		return -1, -1
	}
	mouse := func(x, y int, button tcell.ButtonMask) {
		a.handleEvent(tcell.NewEventMouse(x, y, button, 0))
	}
	x, y := painted(first, "grid0-", 2)
	mouse(x, y, tcell.Button2)
	mouse(x, y, tcell.ButtonNone)
	if !first.OverlayActive() || builds[first] != 1 {
		t.Fatal("setup: the right-click did not open the first grid's menu")
	}
	x, y = painted(second, "grid1-", 2)
	mouse(x, y, tcell.Button2)
	if first.OverlayActive() || !second.OverlayActive() || builds[first] != 1 || builds[second] != 1 {
		t.Fatalf("the right-click did not move the menu: first open=%t second open=%t builds=%v",
			first.OverlayActive(), second.OverlayActive(), builds)
	}
	x, y = painted(first, "grid0-", 2)
	calls := p.mouse
	mouse(x, y, tcell.Button2)
	if p.mouse != calls {
		t.Fatal("the held right-click resend reached the panel")
	}
	if first.OverlayActive() || !second.OverlayActive() || builds[first] != 1 || builds[second] != 1 {
		t.Fatalf("the resend changed menu ownership: first open=%t second open=%t builds=%v",
			first.OverlayActive(), second.OverlayActive(), builds)
	}
	mouse(x, y, tcell.ButtonNone)
	a.handleEvent(tcell.NewEventKey(tcell.KeyEscape, "", 0))
	if second.OverlayActive() {
		t.Fatal("Escape did not dismiss the second grid's menu")
	}
	x, y = painted(second, "grid1-", 2)
	mouse(x, y, tcell.Button2)
	mouse(x, y, tcell.ButtonNone)
	if !second.OverlayActive() || builds[second] != 2 {
		t.Fatal("a fresh right-click did not reopen the second grid's menu")
	}
}
