package tui

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/color"
	"github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/theme"
)

func TestQueryStoreReportHeaderMatchesTabFocusAndKeepsMenusBelow(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	theme.SetPalette(theme.MCRetro)

	a := newTestApp()
	p := NewQueryStorePanel(a, nil, "HealthClinic", "Queries With High Variation")
	a.panels.SetActiveIndex(a.panels.AddPanel(p))
	a.panels.SetBounds(2, 1, 100, 30)
	screen := core.NewBuffer(104, 33)

	for _, report := range []string{"Queries With High Variation", "Top Resource Consuming Queries"} {
		p.ShowReport(report)
		for _, focused := range []bool{true, false} {
			a.panels.Focus(focused)
			a.panels.Draw(screen)
			if got := strings.Trim(screen.Row(2), " │"); got != "Query Store — "+report {
				t.Fatalf("report header = %q, want Query Store — %s", got, report)
			}
			want := theme.StyleTitleInactive()
			if focused {
				want = theme.StyleTitleActive()
			}
			_, tabStyle, _ := screen.Get(4, 1)
			_, headerStyle, _ := screen.Get(4, 2)
			if tabStyle != want || headerStyle != want {
				t.Fatalf("focused=%v: tab style %v and header style %v, want %v", focused, tabStyle, headerStyle, want)
			}
			if !strings.Contains(screen.Row(3), "Report: "+report) ||
				!strings.Contains(screen.Row(4), "Force Plan") ||
				p.sel.Cells[qsToolReport].Rect.Y != 3 || p.acts.Cells[qsActForce].Rect.Y != 4 {
				t.Fatalf("menu rows below %q missing or out of sync with hits", report)
			}
			for _, y := range []int{3, 4} {
				_, style, _ := screen.Get(4, y)
				if style.GetBackground() != theme.StyleMenuBar().GetBackground() {
					t.Fatalf("menu row %d lost its toolbar background", y)
				}
			}
		}
	}

	a.panels.Focus(true)
	a.panels.Draw(screen)
	cell := p.sel.Cells[qsToolReport].Rect
	a.panels.HandleMouse(tcell.NewEventMouse(cell.X, 2, tcell.Button1, 0))
	a.panels.HandleMouse(tcell.NewEventMouse(cell.X, cell.Y, tcell.Button1, 0))
	a.panels.HandleMouse(tcell.NewEventMouse(cell.X, cell.Y, tcell.ButtonNone, 0))
	if a.contextMenu.OverlayActive() {
		t.Fatal("a drag from the report header opened the Report menu")
	}
	a.panels.HandleMouse(tcell.NewEventMouse(cell.X, cell.Y, tcell.Button1, 0))
	a.panels.HandleMouse(tcell.NewEventMouse(cell.X, cell.Y, tcell.ButtonNone, 0))
	if !a.contextMenu.OverlayActive() {
		t.Fatal("a fresh click below the header did not open the Report menu")
	}
}

func TestProfilerPromotionRelayoutsExistingViewerWithoutLosingSelection(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	for name, palette := range map[string]theme.Palette{
		"Dark": theme.Default, "Light": theme.Light, "MC": theme.MC, "Retro": theme.MCRetro, "Classic": theme.Classic, "Norton": theme.Norton,
	} {
		t.Run(name, func(t *testing.T) {
			theme.SetPalette(palette)
			for _, kind := range xeProfilerKinds {
				t.Run(kind.label, func(t *testing.T) {
					a := newTestApp()
					sc, inst := newGConn(t)
					sc.Opts.Server = "sql.example.com"
					v := NewXEventViewer(a, sc, kind.session, "", true)
					t.Cleanup(v.Close)
					idx := a.panels.AddPanel(v)
					a.panels.SetBounds(3, 2, 140, 30)
					v.Grid.SetData([]string{"Event"}, [][]string{{"first"}, {"selected"}})
					v.Grid.SetSelectedCell(1, 0)
					before := len(inst.Queries())
					a.openXEventViewer(sc, v.scope, kind.session, "", true, true)
					if a.panels.PanelAt(idx) != v || a.panels.ActivePanel() != v ||
						!v.profiler || v.Title() != "XEvent("+kind.label+")" {
						t.Fatal("Profiler did not promote and reuse the existing viewer")
					}
					if v.Tools.Cells[0].Rect.Y != v.frame.Bounds().Y+1 || v.Grid.Bounds().Y <= v.Tools.Cells[0].Rect.Y {
						t.Fatal("Profiler promotion left commands or data under the new header")
					}
					if v.Grid.SelectedRow() != 1 || v.Grid.Row(1)[0] != "selected" ||
						len(inst.Queries()) != before {
						t.Fatal("Profiler promotion reset the event selection or started another connection")
					}
					screen := core.NewBuffer(146, 36)
					v.Draw(screen)
					if !strings.Contains(screen.Row(v.frame.Bounds().Y), "sql.example.com") ||
						strings.Contains(screen.Row(v.frame.Bounds().Y), v.Tools.Cells[0].Label) {
						t.Fatal("Profiler header was overpainted by the existing command row")
					}
				})
			}
		})
	}
}

func TestMonitorConnectionHeadersKeepCommandsBelow(t *testing.T) {
	for _, profile := range []string{"", "Daily"} {
		t.Run("profile="+profile, func(t *testing.T) {
			a := newTestApp()
			sc, _ := newGConnWith(t, func(info *gosmotest.Info) {
				info.EngineEdition, info.ProductVersion = gosmo.EngineEnterprise, "16.0.1200.3"
			})
			sc.Opts.Server = "sql.example.com"
			want := "sql.example.com (SQL Server 16.0.1200.3)"
			if profile != "" {
				a.cfg.AddOrUpdate(sc.Opts)
				if err := a.cfg.SetProfile(sc.Opts.GeneratedName(), profile, config.AllowRead); err != nil {
					t.Fatal(err)
				}
				want = profile + " (SQL Server 16.0.1200.3)"
			}
			rm := NewReplicationMonitorPanel(a, sc)
			defer rm.Close()
			standard := NewXEventViewer(a, sc, xeProfilerKinds[0].session, "", true)
			tsql := NewXEventViewer(a, sc, xeProfilerKinds[1].session, "", true)
			standard.setProfiler(true)
			tsql.setProfiler(true)
			for _, tc := range []struct {
				title string
				panel interface {
					layout.Panel
					SetActive(bool)
				}
				tools *controls.ToolRow
			}{
				{"Replication Monitor", rm, &rm.tools},
				{"XEvent(Standard)", standard, &standard.Tools},
				{"XEvent(TSQL)", tsql, &tsql.Tools},
			} {
				t.Run(tc.title, func(t *testing.T) {
					panels := layout.NewPanelManager()
					panels.SetFramed(true)
					panels.AddPanel(tc.panel)
					panels.SetBounds(2, 1, 142, 32)
					screen := core.NewBuffer(146, 34)
					for _, focused := range []bool{false, true} {
						panels.Focus(focused)
						tc.panel.SetActive(focused)
						panels.Draw(screen)
						want := theme.StyleTitleInactive()
						if focused {
							want = theme.StyleTitleActive()
						}
						_, captionStyle, _ := screen.Get(4, 1)
						_, headerStyle, _ := screen.Get(4, 2)
						if captionStyle != want || headerStyle != want {
							t.Fatal("monitor/profiler tab and header must share panel focus")
						}
					}
					heading := strings.Trim(screen.Row(2), " │")
					if tc.title == "Replication Monitor" {
						heading = strings.TrimSpace(strings.TrimSuffix(heading, refreshButtonLabel))
					}
					if tc.panel.Title() != tc.title || heading != want {
						t.Fatalf("tab %q, heading %q; want %q, %q", tc.panel.Title(), screen.Row(2), tc.title, want)
					}
					_, style, _ := screen.Get(4, 2)
					if style != theme.StyleTitleActive() {
						t.Fatal("connection header must use the shared active title style")
					}
					cell := tc.tools.Cells[0].Rect
					if cell.Y != 3 {
						t.Fatalf("first command row = %d, want 3", cell.Y)
					}
					if tc.title == "Replication Monitor" && strings.Contains(screen.Row(3), "Refresh (F5)") {
						t.Fatal("Refresh must not be duplicated on the command row")
					}
					calls := 0
					tc.tools.Cells[0].Action = func() { calls++ }
					tc.tools.Disabled, tc.tools.Reason = nil, nil
					tc.panel.HandleMouse(tcell.NewEventMouse(4, 2, tcell.Button1, 0))
					tc.panel.HandleMouse(tcell.NewEventMouse(cell.X, cell.Y, tcell.Button1, 0))
					if calls != 0 {
						t.Fatal("dragging from the header activated a command")
					}
					tc.panel.HandleMouse(tcell.NewEventMouse(cell.X, cell.Y, tcell.ButtonNone, 0))
					tc.panel.HandleMouse(tcell.NewEventMouse(cell.X, cell.Y, tcell.Button1, 0))
					tc.panel.HandleMouse(tcell.NewEventMouse(cell.X, cell.Y, tcell.Button1, 0))
					tc.panel.HandleMouse(tcell.NewEventMouse(cell.X, cell.Y, tcell.ButtonNone, 0))
					if calls != 1 {
						t.Fatalf("command click ran %d times, want 1", calls)
					}
				})
			}
		})
	}
}

func TestReplicationMonitorRefreshTitleMatchesActivityMonitor(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t)
	sc.Opts.Server = "sql.example.com"
	rm := NewReplicationMonitorPanel(a, sc)
	defer rm.Close()
	am := NewActivityMonitor(a, sc)
	defer am.Close()
	rm.updated = time.Date(2026, 12, 1, 12, 34, 56, 0, time.UTC)
	am.act.sampleAt, am.act.collecting = rm.updated, true
	rm.SetBounds(3, 2, 140, 30)
	am.SetBounds(3, 2, 140, 30)
	rm.SetActive(true)
	am.SetActive(true)
	replication, activity := core.NewBuffer(146, 34), core.NewBuffer(146, 34)
	rm.Draw(replication)
	am.Draw(activity)
	if replication.Row(2) != activity.Row(2) || rm.refreshButton() != am.refreshRect {
		t.Fatalf("headers differ:\nreplication: %s\nactivity:    %s", replication.Row(2), activity.Row(2))
	}
	if !strings.Contains(replication.Row(2), "Refresh time:") ||
		!strings.Contains(replication.Row(2), refreshButtonLabel) {
		t.Fatal("the shared title must show the sample time and Refresh button")
	}
	for _, busy := range []bool{false, true} {
		rm.busy = busy
		rm.Draw(replication)
		r := rm.refreshButton()
		_, style, _ := replication.Get(r.X, r.Y)
		if style.HasDim() != busy {
			t.Fatal("Refresh must be dimmed exactly when its action is gated")
		}
	}
}

func TestPanelRefreshRenderingHasVisibleThemeHighlight(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	am := newTestActivityMonitor(80, 6)
	defer am.Close()
	am.act.sampleAt = time.Now()
	db := NewDetailBrowser("Object Explorer Details")
	for _, palette := range []theme.Palette{theme.Default, theme.Light, theme.MC, theme.MCRetro, theme.Classic, theme.Norton} {
		theme.SetPalette(palette)
		for _, active := range []bool{false, true} {
			am.SetActive(active)
			db.SetActive(active)
			for _, disabled := range []bool{false, true} {
				am.act.collecting = !disabled
				db.OnRefresh = func() {}
				if disabled {
					db.OnRefresh = nil
				}
				for _, size := range [][2]int{{8, 6}, {9, 6}, {80, 6}, {80, 0}} {
					w, h := size[0], size[1]
					am.SetBounds(3, 2, w, h)
					db.SetBounds(3, 2, w, h)
					a, b := core.NewBuffer(w+6, 10), core.NewBuffer(w+6, 10)
					am.Draw(a)
					db.Draw(b)
					if am.refreshRect != db.refreshButton() {
						t.Fatalf("size %v: drawing and hit areas differ between panels", size)
					}
					if w < 9 || h == 0 {
						if !am.refreshRect.IsZero() {
							t.Fatalf("size %v: refresh hit area exists without a visible button", size)
						}
						continue
					}
					if w == 80 && (!strings.Contains(a.Row(am.rect.Y), "SQLDEMO01") ||
						!strings.Contains(b.Row(db.frame.Bounds().Y), db.title)) {
						t.Fatal("shared rendering must preserve both panels' title labels")
					}
					r := am.refreshRect
					if r.W != 5 || r.Right() != am.rect.Right()-1 {
						t.Fatal("refresh must have symmetric padding and a one-column right inset")
					}
					titleStyle := theme.StylePanelTitle(active)
					for i, want := range []string{"[", " ", "⟳", " ", "]"} {
						ac, as, _ := a.Get(r.X+i, r.Y)
						bc, bs, _ := b.Get(r.X+i, r.Y)
						if ac != want || bc != want || as != bs {
							t.Fatalf("active %v disabled %v: column %d differs between refresh buttons", active, disabled, i)
						}
						// On a static info bar (Classic) the button sits plain on the bar.
						if theme.PanelTitleIsStatic() {
							if as.GetBackground() != titleStyle.GetBackground() || as.GetForeground() != titleStyle.GetForeground() {
								t.Fatal("refresh on an info bar must sit plain on the bar")
							}
							continue
						}
						br, bg, bb := as.GetBackground().RGB()
						tr, tg, tb := titleStyle.GetBackground().RGB()
						deltas := []int32{br - tr, bg - tg, bb - tb}
						maxChange := int32(0)
						for _, delta := range deltas {
							maxChange = max(maxChange, delta, -delta)
							if delta < -64 || delta > 64 {
								t.Fatal("refresh tint must stay close to the title background")
							}
						}
						if maxChange < 30 || as.GetForeground() != titleStyle.GetForeground() {
							t.Fatal("refresh needs a visible tint with the existing title foreground")
						}
						if panelRefreshContrast(as) < min(4.5, panelRefreshContrast(titleStyle)) {
							t.Fatalf("active %v: refresh contrast %.2f (title %.2f), foreground %#x, background %#x",
								active, panelRefreshContrast(as), panelRefreshContrast(titleStyle),
								as.GetForeground().Hex(), as.GetBackground().Hex())
						}
						if !as.HasBold() || as.HasUnderline() {
							t.Fatal("refresh must be bold without an underline")
						}

						if as.HasDim() != disabled {
							t.Fatal("refresh availability must be reflected in both panels")
						}
					}
					for _, buf := range []*core.Buffer{a, b} {
						_, style, _ := buf.Get(r.Right(), r.Y)
						if style != titleStyle {
							t.Fatal("refresh styling leaked into the surrounding title bar")
						}
					}
				}
			}
		}
	}
}

func panelRefreshContrast(style tcell.Style) float64 {
	luminance := func(c color.Color) float64 {
		r, g, b := c.RGB()
		linear := func(v int32) float64 {
			x := float64(v) / 255
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
	}
	fg, bg := luminance(style.GetForeground()), luminance(style.GetBackground())
	return (max(fg, bg) + 0.05) / (min(fg, bg) + 0.05)
}

func TestDetailBrowserConnectionHeadingKeepsTabTitle(t *testing.T) {
	for _, tc := range []struct {
		name, server, profile, want string
		edition                     gosmo.EngineEdition
		port                        int
	}{
		{"native server", "sql.example.com", "", "sql.example.com (SQL Server 16.0.1200.3)", gosmo.EngineEnterprise, 0},
		{"native profile", "sql.example.com", "Daily", "Daily (SQL Server 16.0.1200.3)", gosmo.EngineEnterprise, 0},
		{"Fabric server", "warehouse.example.com", "", "warehouse (Fabric DW)", gosmo.EngineAzureSynapseSrvls, 0},
		{"Fabric profile", "warehouse.example.com", "Daily", "Daily (Fabric DW)", gosmo.EngineAzureSynapseSrvls, 0},
		{"Azure SQL", "sql.example.com", "", "sql (Azure SQL Database)", gosmo.EngineAzureSQLDatabase, 0},
		{"Managed Instance", "mi.example.com", "", "mi (Azure SQL Managed Instance)", gosmo.EngineAzureManagedInst, 0},
		{"native port 1500", "sql.example.com", "", "sql.example.com:1500 (SQL Server 16.0.1200.3)", gosmo.EngineEnterprise, 1500},
		{"native port 1600", "sql.example.com", "", "sql.example.com:1600 (SQL Server 16.0.1200.3)", gosmo.EngineEnterprise, 1600},
		{"Fabric port", "warehouse.example.com", "", "warehouse:1500 (Fabric DW)", gosmo.EngineAzureSynapseSrvls, 1500},
		{"embedded Azure port", "sql.example.com,1500", "", "sql:1500 (Azure SQL Database)", gosmo.EngineAzureSQLDatabase, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			sc, _ := newGConnWith(t, func(info *gosmotest.Info) {
				info.EngineEdition, info.ProductVersion = tc.edition, "16.0.1200.3"
			})
			sc.Opts.Server, sc.Opts.Database, sc.Opts.Port = tc.server, "app", tc.port
			if tc.profile != "" {
				a.cfg.AddOrUpdate(sc.Opts)
				if err := a.cfg.SetProfile(sc.Opts.GeneratedName(), tc.profile, config.AllowRead); err != nil {
					t.Fatal(err)
				}
			}

			am := NewActivityMonitor(a, sc)
			defer am.Close()
			am.SetBounds(0, 0, 140, 20)
			db := NewDetailBrowser("Object Explorer Details")
			db.SetBounds(0, 0, 140, 20)
			root := &explorerNode{label: tc.server, data: nodeData{Type: NodeServer, conn: sc}}
			node := &explorerNode{label: "Tables", explorerItem: explorerItem{Parent: root}, data: nodeData{Type: NodeTables}}
			db.cache[root] = &detailResult{cols: []string{"Name"}}
			db.ShowNodeDetails(a, root)
			if db.title != tc.want || db.Title() != "Object Explorer Details" {
				t.Fatalf("server root must show only connection identity, got %q", db.title)
			}
			db.cache[node] = &detailResult{cols: []string{"Name"}}
			db.ShowNodeDetails(a, node)
			if db.Title() != "Object Explorer Details" {
				t.Fatal("selecting an object changed the fixed tab label")
			}
			details, monitor := core.NewBuffer(140, 20), core.NewBuffer(140, 20)
			db.Draw(details)
			am.Draw(monitor)
			if !strings.Contains(details.Row(0), tc.want+" — Tables") ||
				!strings.Contains(monitor.Row(0), tc.want) {
				t.Fatalf("connection identity differs: details %q, monitor %q", details.Row(0), monitor.Row(0))
			}
			node.label = "Views"
			db.Retitle(a, node)
			if db.title != tc.want+" — Views" || db.Title() != "Object Explorer Details" {
				t.Fatal("retitling must update the selected object, not the tab label")
			}
			db.ShowNodeDetails(a, nil)
			if db.title != "Object Explorer Details" || db.Title() != "Object Explorer Details" {
				t.Fatal("clearing the selection left the previous connection identity")
			}
		})
	}
}
