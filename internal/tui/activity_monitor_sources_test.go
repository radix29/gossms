package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	fabricdata "github.com/radix29/gossms/internal/fabricdw"
	fabricui "github.com/radix29/gossms/internal/tui/fabricdw"
	"github.com/radix29/tuikit/charts"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
	"github.com/radix29/tuikit/widgets"
)

func TestNativeMonitorRefreshHeadingUpdatesOnPostedSamples(t *testing.T) {
	for _, tab := range []amTab{amTabHistory, amTabSample, amTabTempDB, amTabInstance, amTabSessions, amTabBlock} {
		t.Run(amTabLabels[tab], func(t *testing.T) {
			am := newTestActivityMonitor(150, 40)
			am.app.panels.AddPanel(am)
			defer am.Close()
			am.tab = tab
			am.SetBounds(0, 0, 150, 40)
			scr := &eventQScreen{Screen: tuikittest.NewScreen(150, 40), q: make(chan tcell.Event, 8)}
			am.app.wake.SetScreen(scr)
			for _, second := range []int{45, 47} {
				at := time.Date(2026, 12, 3, 15, 32, second, 0, time.UTC)
				am.app.postAndWake(func() {
					am.applySample(activity.Sample{At: at})
					am.applyTempDBSample(activity.TempDBSample{At: at.Add(time.Minute)})
					am.applyInstanceSample(amInstanceSample{At: at.Add(2 * time.Minute)})
				})
				select {
				case <-scr.q:
					am.app.drainPending()
				default:
					t.Fatal("a new sample did not wake the UI")
				}
				switch tab {
				case amTabTempDB:
					at = at.Add(time.Minute)
				case amTabInstance:
					at = at.Add(2 * time.Minute)
				}
				am.Draw(scr)
				want := "Refresh time: " + at.Format("15:04:05")
				if row := scr.Row(am.rect.Y); !strings.Contains(row, want) {
					t.Fatalf("new sample left a stale refresh heading: want %q in %q", want, row)
				}
			}
		})
	}
}

func newFabricActivityMonitor(t *testing.T) *ActivityMonitor {
	t.Helper()
	sc := fabricConn(t)
	sc.Opts.Database = "Warehouse A"
	am := NewActivityMonitor(newTestApp(), sc)
	am.app.panels.AddPanel(am)
	am.SetBounds(0, 0, 110, 30)
	t.Cleanup(am.Close)
	return am
}

func TestFabricSharedHeadingPrecedesBothTabsAndStaysVisible(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.conn.Opts.Server = "workspace.datawarehouse.fabric.microsoft.com"
	am.SetBounds(3, 2, 110, 30)
	rows := amRender(am, 116, 35)
	if labels := am.tabBar().Labels; strings.Join(labels, ",") != "Pool Activity,Warehouse Activity" {
		t.Fatalf("want two real tabs below the heading, got %v", labels)
	}
	for _, want := range []string{"workspace (Fabric DW)", "Warehouse: Warehouse A", "History:", "Refresh:"} {
		y := -1
		for i, row := range rows {
			if strings.Contains(row, want) {
				y = i
				break
			}
		}
		if y < am.rect.Y || y >= am.tabRect.Y {
			t.Fatalf("%q is not in the shared heading above the tabs: %v", want, rows)
		}
	}
	heading := strings.Join(rows[am.rect.Y:am.tabRect.Y], "\n")
	metadata := strings.Join(rows[am.rect.Y:am.fabric.HeaderRect.Bottom()], "\n")
	for _, duplicate := range []string{"History:", "Bucket:", "Refresh:"} {
		if strings.Contains(metadata, duplicate) {
			t.Fatalf("shared metadata repeats a control: %s", duplicate)
		}
	}
	segments := am.tabBar().Segments()
	x, y := segments[1][0].X+1, am.tabRect.Y
	am.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	am.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	if am.tab != amTabFabricWarehouse || am.app.contextMenu.OverlayActive() {
		t.Fatal("clicking Warehouse Activity did not switch tabs directly")
	}
	for _, scroll := range []bool{false, true} {
		if scroll {
			amKey(am, tcell.KeyPgDn)
		}
		rows = amRender(am, 116, 35)
		if strings.Join(rows[am.rect.Y:am.tabRect.Y], "\n") != heading {
			t.Fatal("switching tabs or scrolling moved/changed the shared heading")
		}
	}
}

func TestFabricSharedLayoutStaysInsideSmallPanelBounds(t *testing.T) {
	am := newFabricActivityMonitor(t)
	for _, width := range []int{32, 60, 110} {
		for _, height := range []int{0, 1, 3, 4, 5, 6, 7, 12, 30} {
			am.SetBounds(3, 2, width, height)
			for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
				am.setTab(tab)
				c := core.NewBuffer(width+6, height+4)
				c.Fill('!', theme.StylePanel())
				am.Draw(c)
				for y := range height + 4 {
					for x := range width + 6 {
						if !am.rect.Contains(x, y) {
							if value, _, _ := c.Get(x, y); value != "!" {
								t.Fatalf("%dx%d %s painted outside panel at %d,%d", width, height, amTabLabels[tab], x, y)
							}
						}
					}
				}
			}
		}
	}
}

func TestFabricSharedControlsPrecedeTabsAndPoolStaysLocal(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.SetBounds(3, 2, 240, 30)
	for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
		am.setTab(tab)
		spacerY := am.tabRect.Y - 1
		if am.toolRect.Y != am.fabric.HeaderRect.Bottom() || am.tabRect.Y != am.toolRect.Y+2 ||
			am.fabric.PoolRect.Y != am.tabRect.Y+1 || am.contentRect.Y != am.fabric.PoolRect.Bottom() {
			t.Fatal("want heading, shared controls, dark spacer, tabs, optional pool row, charts")
		}
		if (am.fabric.PoolRect.H == 1) != (tab == amTabFabricPools) {
			t.Fatal("pool control row must exist only on Pool Activity")
		}
		c := core.NewBuffer(246, 34)
		c.Fill('!', theme.StylePanel())
		am.Draw(c)
		p, bar := theme.Active(), am.tabBar()
		for i, segments := range bar.Segments() {
			if i == bar.Active {
				continue
			}
			_, style, _ := c.Get(segments[0].X, am.tabRect.Y)
			_, above, _ := c.Get(segments[0].X, spacerY)
			if style.GetBackground() != above.GetBackground() || style.GetBackground() != p.ChartSectionBg {
				t.Fatal("inactive tab and spacer must match the shared toolbar's background")
			}
		}
		for x := am.rect.X; x < am.rect.Right(); x++ {
			text, style, _ := c.Get(x, spacerY)
			if text != " " || style != theme.StyleChartSectionText() {
				t.Fatal("shared controls and tabs must be separated by one empty toolbar-background row")
			}
		}
		if row := c.Rows()[am.toolRect.Y]; !strings.Contains(row, "History:") || !strings.Contains(row, "24 h") {
			t.Fatalf("history controls are missing below %s: %q", amTabLabels[tab], row)
		}
		for _, cell := range am.tools.Cells {
			if cell.Label == "6 h" {
				am.HandleMouse(tcell.NewEventMouse(cell.Rect.X+1, cell.Rect.Y, tcell.Button1, 0))
				am.HandleMouse(tcell.NewEventMouse(cell.Rect.X+1, cell.Rect.Y, tcell.ButtonNone, 0))
				if am.fabric.HistoryIndex != 1 {
					t.Fatal("history buttons below tabs do not respond to clicks")
				}
				break
			}
		}
	}
}

func TestFabricPeriodNoteIsBesideWarehouseBelowRefreshTime(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	am := newFabricActivityMonitor(t)
	am.SetBounds(3, 2, 160, 30)
	am.fabric.sampleTime = "12:34:56 +01:00"
	const note = "(local; latest 15 min excluded)"
	for _, p := range []theme.Palette{theme.Default, theme.Light, theme.MC, theme.MCRetro} {
		theme.SetPalette(p)
		for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
			am.setTab(tab)
			for _, loading := range []bool{false, true} {
				if loading {
					am.fabric.Loading = make(chan struct{})
				}
				c := core.NewBuffer(166, 34)
				c.Fill('!', theme.StylePanel())
				am.Draw(c)
				y := am.fabric.HeaderRect.Y + 1
				if !strings.Contains(c.Rows()[y], "Warehouse: Warehouse A") ||
					!strings.Contains(c.Rows()[y-1], "Refresh time: 12:34:56 +01:00") ||
					strings.Count(strings.Join(c.Rows(), "\n"), note) != 1 ||
					!strings.HasSuffix(c.Rows()[y][:am.rect.Right()], note+" ") {
					t.Fatal("period note must appear once, beside Warehouse and below Refresh time")
				}
				for x := am.rect.Right() - 1 - core.DisplayWidth(note); x < am.rect.Right()-1; x++ {
					if _, style, _ := c.Get(x, y); style != theme.StyleChartSectionText() {
						t.Fatal("period note does not use the shared header label style")
					}
				}
				am.fabric.Loading = nil
			}
		}
	}
}

func TestFabricControlRowsUseConsistentBackgrounds(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	am := newFabricActivityMonitor(t)
	native := newTestActivityMonitor(160, 30)
	defer native.Close()
	for _, p := range []theme.Palette{theme.Default, theme.Light, theme.MC, theme.MCRetro} {
		theme.SetPalette(p)
		sql := core.NewBuffer(160, 30)
		native.Draw(sql)
		poolBarStyle := theme.StylePanel()
		poolPrefixStyle := theme.On(p.PanelBg, p.TextDim)
		barStyle := theme.StyleChartSectionText()
		if barStyle.GetBackground() != native.tabBar().BarStyle.GetBackground() {
			t.Fatal("Fabric chrome must reuse the native tab background")
		}
		_, selectedStyle, _ := sql.Get(native.tools.Cells[native.act.rateIdx].Rect.X+1, native.toolRect.Y)
		_, cellStyle, _ := sql.Get(native.tools.Cells[len(native.tools.Cells)-1].Rect.X+1, native.toolRect.Y)
		for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
			am.setTab(tab)
			for _, width := range []int{32, 110} {
				am.SetBounds(3, 2, width, 30)
				c := core.NewBuffer(width+6, 34)
				c.Fill('!', theme.StylePanel())
				am.Draw(c)
				if _, style, _ := c.Get(am.fabric.HeaderRect.X+1, am.fabric.HeaderRect.Y); style != theme.StyleChartSection().Bold(true) {
					t.Fatal("Fabric server name does not use emphasis matched to its shared background")
				}
				bar := am.tabBar()
				for i, segments := range bar.Segments() {
					want := barStyle
					if i == bar.Active {
						want = theme.StyleTitleActive()
					}
					_, style, _ := c.Get(segments[0].X, am.tabRect.Y)
					if style.GetBackground() != want.GetBackground() || style.GetForeground() != want.GetForeground() {
						t.Fatal("tab colors do not follow the current theme's base/active surfaces")
					}
				}
				for x := am.rect.X; x < am.rect.Right(); x++ {
					for _, y := range []int{am.fabric.HeaderRect.Y, am.fabric.HeaderRect.Y + 1, am.fabric.HeaderRect.Y + 2, am.tabRect.Y - 1} {
						if _, style, _ := c.Get(x, y); style.GetBackground() != barStyle.GetBackground() {
							t.Fatal("metadata, shared controls and blank separator must share one background")
						}
					}
					if am.fabric.PoolRect.H == 1 {
						_, style, _ := c.Get(x, am.fabric.PoolRect.Y)
						want := poolBarStyle
						if am.fabric.PoolTools.CellAt(x, am.fabric.PoolRect.Y) >= 0 {
							want = cellStyle
						} else if am.fabric.PoolTools.PrefixShown(am.fabric.PoolRect) &&
							x > am.fabric.PoolRect.X && x <= am.fabric.PoolRect.X+core.DisplayWidth("Pool:") {
							want = poolPrefixStyle
						}
						if style != want {
							t.Fatalf("%s width %d: pool row differs from tab content at column %d",
								amTabLabels[tab], width, x)
						}
					}
					want := barStyle
					if i := am.tools.CellAt(x, am.toolRect.Y); i >= 0 {
						want = cellStyle
						if am.tools.Cells[i].Selected {
							want = selectedStyle
						}
					} else if am.tools.More.Rect.Contains(x, am.toolRect.Y) ||
						am.fabric.RefreshTools.CellAt(x, am.toolRect.Y) >= 0 {
						want = cellStyle
					} else if am.prefixVisible() && x > am.toolRect.X && x <= am.toolRect.X+core.DisplayWidth(am.toolPrefix) {
						want = barStyle
					}
					if _, style, _ := c.Get(x, am.toolRect.Y); style != want {
						t.Fatal("shared toolbar text/background differs from its normal or selected role")
					}
				}
				if _, style, _ := c.Get(am.viewRect.X, am.viewRect.Y); style != theme.StylePanel() {
					t.Fatal("tab content lost its separate panel surface")
				}
				am.fabric.Loading = make(chan struct{})
				am.Draw(c)
				if _, style, _ := c.Get(am.fabric.HeaderRect.X+1, am.fabric.HeaderRect.Y+2); style != barStyle.Bold(true) {
					t.Fatal("loading text does not use the current native header surface")
				}
				am.fabric.Loading = nil
			}
		}
	}
}

func TestFabricMonitorHasOnlyApplicableTabsAndControls(t *testing.T) {
	am := newFabricActivityMonitor(t)
	if am.tab != amTabFabricPools || strings.Join(tabLabels(am), ",") != "Pool Activity,Warehouse Activity" {
		t.Fatalf("initial tab = %v, visible tabs = %v", am.tab, tabLabels(am))
	}
	for _, tab := range amAllTabs {
		am.setTab(tab)
		if !am.tab.fabricTab() {
			t.Fatalf("switched Fabric to unsupported %s", amTabLabels[tab])
		}
	}
	am.setTab(amTabFabricPools)
	if am.feed() != &am.fabric.amFeed || len(am.feeds()) != 1 {
		t.Fatal("Fabric dispatches to a native collector")
	}
	for _, text := range []string{"Pool Activity", "SELECT Pool Usage (%)"} {
		if !amRowsContain(amRender(am, 110, 30), text) {
			t.Errorf("missing %s from Fabric canvas", text)
		}
	}
	if len(am.hits) != 1 {
		t.Fatal("Pool Activity must show only the selected pool")
	}
	if amRowsContain(amRender(am, 110, 30), "CPU Allocation") {
		t.Fatal("warehouse charts leaked into the pool tab")
	}
	am.setTab(amTabFabricWarehouse)
	if rows := amRender(am, 110, 30); !amRowsContain(rows, "CPU Allocation") ||
		amRowsContain(rows, "Pool Usage (%)") {
		t.Fatal("warehouse tab did not isolate its charts")
	}
	for _, want := range []string{"1 h", "6 h", "24 h"} {
		found := false
		for _, cell := range am.tools.Cells {
			found = found || cell.Label == want
		}
		if !found {
			t.Errorf("Fabric toolbar lacks %s (including overflow)", want)
		}
	}
	if am.drawInterval() != 5*time.Minute || am.fabric.rate() != 15*time.Minute || am.fabricBuckets() != 288 {
		t.Fatal("expected 24 hours in five-minute buckets, refreshed every 15 minutes")
	}
	am.setRate(2)
	if am.fabric.rate() != 30*time.Minute || am.drawInterval() != 5*time.Minute {
		t.Fatal("refresh choice changed bucket resolution")
	}
	am.setFabricHistory(0)
	if am.fabric.rate() != 30*time.Minute || am.drawInterval() != 5*time.Minute || am.fabricBuckets() != 12 {
		t.Fatal("changing history changed the fixed bucket or refresh")
	}
}

func TestFabricHeaderRefreshIntervalFollowsDropdown(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.fabric.sampleTime = "12:34:56 +01:00"
	for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
		am.setTab(tab)
		for _, label := range []string{"5 min", "15 min", "30 min"} {
			am.fabric.ShowRefreshMenu(0, 0)
			chooseMenuItem(t, am.app, "Refresh: "+label)
			rows := amRender(am, 160, 40)
			want := "Refresh time: 12:34:56 +01:00  (" + label + ")"
			if !strings.Contains(rows[am.fabric.HeaderRect.Y], want) {
				t.Fatalf("refresh header does not follow dropdown %q: %q", label, rows[am.fabric.HeaderRect.Y])
			}
			if am.fabricInterval() != 5*time.Minute {
				t.Fatal("refresh caption changed the selected data bucket")
			}
		}
	}
}

func TestFabricHistoryOffersOnlyThreeRangesAndNoBucketControl(t *testing.T) {
	for _, width := range []int{110, 32} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.SetBounds(0, 0, width, 30)
			if len(am.tools.Cells) != 3 {
				t.Fatal("want only three history controls")
			}
			for i, label := range []string{"1 h", "6 h", "24 h"} {
				if am.tools.Cells[i].Label != label {
					t.Fatalf("unexpected history control %q", am.tools.Cells[i].Label)
				}
				am.tools.Cells[i].Action()
				if am.fabric.HistoryIndex != i || am.fabricInterval() != 5*time.Minute {
					t.Fatal("history selection changed the fixed bucket")
				}
			}
			am.setFabricHistory(3)
			if am.fabric.HistoryIndex != 2 {
				t.Fatal("unsupported seven-day history was accepted")
			}
		})
	}
}

func TestFabricFixedBucketAndSnapshotStaySharedAcrossTabs(t *testing.T) {
	for width := 170; width <= 200; width++ {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.SetBounds(0, 0, width, 30)
			s := fabricdata.FabricSnapshot{
				Times:    []time.Time{time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)},
				Pools:    []fabricdata.FabricPool{{Name: "SELECT", Usage: []float64{50}}},
				CPU:      []fabricdata.FabricSeries{{Name: "SELECT", Values: []float64{1e12}}},
				PoolRows: 1, RequestRows: 1,
			}
			for range 2 {
				s.Window.Interval = am.fabricInterval()
				am.applyFabricSnapshot(s)
			}
			snapshot, interval, bucket := am.fabric.Snapshot, am.fabricInterval(), am.fabricBucketLabel()
			if snapshot == nil {
				t.Fatal("snapshot did not settle after measuring data-bearing axes")
			}
			for _, tab := range []amTab{amTabFabricWarehouse, amTabFabricPools} {
				am.setTab(tab)
				if am.fabric.Snapshot != snapshot || am.fabricInterval() != interval || am.fabricBucketLabel() != bucket {
					t.Fatal("switching tabs changed the shared automatic bucket or discarded its snapshot")
				}
			}
		})
	}
}

func TestFabricResizeKeepsFixedResolution(t *testing.T) {
	am := newFabricActivityMonitor(t)
	for _, width := range []int{220, 32, 220} {
		am.SetBounds(0, 0, width, 30)
		if len(am.tools.Cells) != 3 || am.fabricInterval() != 5*time.Minute || am.fabricBuckets() != 288 {
			t.Fatalf("width %d: resize changed data resolution or range", width)
		}
	}
}

func TestFabricRefreshDropdownIsSharedAboveTabsAtWideAndNarrowWidths(t *testing.T) {
	for _, width := range []int{240, 60, 30} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.SetBounds(0, 0, width, 30)
			for _, cell := range am.tools.Cells {
				if strings.HasPrefix(cell.Label, "Refresh:") {
					t.Fatal("refresh setting is still a primary toolbar control")
				}
			}
			r := am.fabric.RefreshTools.Cells[0].Rect
			if r.Right() != am.rect.Right() || r.Y != am.toolRect.Y || r.Y >= am.tabRect.Y {
				t.Fatalf("refresh dropdown is not at the right of the shared controls above tabs: %v", r)
			}
			if am.toolRect.Right() > am.fabric.RefreshRect.X {
				t.Fatal("History/Bucket controls overlap Refresh")
			}
			if strings.Count(strings.Join(amRender(am, width, 30), "\n"), "Refresh:") != 1 {
				t.Fatal("Refresh must appear once, only in the shared control row")
			}
			if r.IsZero() || !am.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.Button1, 0)) {
				t.Fatal("refresh dropdown is not reachable")
			}
			am.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.ButtonNone, 0))
			rates := 0
			for _, item := range am.app.contextMenu.Items() {
				if item.Label == controls.Strings.More {
					t.Fatal("overflow menu contains a nested More instead of settings")
				}
				label := strings.TrimPrefix(item.Label, controls.ChoiceMark)
				if strings.HasPrefix(label, "Refresh: ") {
					rates++
					if item.Checked != nil || strings.HasPrefix(item.Label, controls.ChoiceMark) != (label == "Refresh: 15 min") {
						t.Fatalf("menu does not mark the active refresh rate: %q", item.Label)
					}
				}
			}
			if rates != 3 {
				t.Fatalf("refresh dropdown offers %d rates, want 5/15/30 min", rates)
			}
			chooseMenuItem(t, am.app, "Refresh: 5 min")
			if am.fabric.rate() != 5*time.Minute || am.fabric.HistoryIndex != 2 {
				t.Fatal("refresh menu changed history or requested bucket")
			}
			amKey(am, tcell.KeyTab)
			r = am.fabric.RefreshTools.Cells[0].Rect
			if am.tab != amTabFabricWarehouse || r.Right() != am.rect.Right() || r.Y != am.toolRect.Y {
				t.Fatal("warehouse tab lost the right-aligned refresh dropdown")
			}
		})
	}
}

func TestFabricNarrowSharedControlsRemainReachableThroughOverflow(t *testing.T) {
	for _, width := range []int{9, 12, 20, 29} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.SetBounds(0, 0, width, 30)
			am.fabric.SetPool("NONSELECT")
			am.fabric.SetPool("SELECT")
			openMore := func() {
				t.Helper()
				more := am.tools.More.Rect
				if more.IsZero() {
					t.Fatal("shared controls have no reachable overflow")
				}
				am.HandleMouse(tcell.NewEventMouse(more.X+1, more.Y, tcell.Button1, 0))
				am.HandleMouse(tcell.NewEventMouse(more.X+1, more.Y, tcell.ButtonNone, 0))
			}
			openMore()
			chooseMenuItem(t, am.app, "6 h")
			if am.fabric.HistoryIndex != 1 {
				t.Fatal("overflow did not change shared history")
			}
			openMore()
			chooseMenuItem(t, am.app, "Refresh: 15 min v")
			chooseMenuItem(t, am.app, "Refresh: 5 min")
			if am.fabric.rate() != 5*time.Minute {
				t.Fatal("overflow did not expose the refresh dropdown")
			}
		})
	}
}

func TestFabricFixedBucketsFitEveryHistoryWithoutHorizontalScrolling(t *testing.T) {
	for history, count := range []int{12, 72, 288} {
		t.Run(amFabricHistoryLabels[history], func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.setFabricHistory(history)
			for _, width := range []int{32, 110, 220} {
				am.SetBounds(0, 0, width, 30)
				cw, _ := am.canvasSize()
				if cw != am.viewRect.W || am.fabricBuckets() != count || am.fabricInterval() != 5*time.Minute {
					t.Fatalf("width %d: fixed history changed with layout", width)
				}
			}
		})
	}
}

func TestFabricWarehouseResolverAndPanelIdentity(t *testing.T) {
	am := newFabricActivityMonitor(t)
	a, sc := am.app, am.conn
	addTestConnOf(a, sc)
	root := a.explorer.Selected()
	root.Expanded = true
	for _, warehouse := range []string{"Warehouse A", "Warehouse B"} {
		if warehouse != am.warehouse {
			other := NewActivityMonitor(a, sc)
			other.warehouse = warehouse
			a.panels.AddPanel(other)
			t.Cleanup(other.Close)
		}
		node := &explorerNode{data: nodeData{Type: NodeDatabase, DBName: warehouse, conn: sc}}
		a.explorer.SetChildren(root, []*explorerNode{node})
		a.explorer.tree.Select(node)
		if got := a.activityMonitorWarehouse(sc); got != warehouse {
			t.Fatalf("selected warehouse = %q, want %q", got, warehouse)
		}
		before := a.panels.Count()
		a.showActivityMonitorFor(sc)
		if a.panels.Count() != before || a.panels.ActivePanel().(*ActivityMonitor).warehouse != warehouse {
			t.Fatal("reopening reused another warehouse's panel")
		}
	}
	a.explorer.tree.Select(root)
	sc.Opts.Database = ""
	if got := a.activityMonitorWarehouse(sc); got != "" {
		t.Fatalf("missing explicit warehouse fell back to %q", got)
	}
	before := a.panels.Count()
	a.showActivityMonitorFor(sc)
	if a.panels.Count() != before+1 {
		t.Fatal("missing warehouse should open an empty monitor")
	}
	empty := a.panels.ActivePanel().(*ActivityMonitor)
	t.Cleanup(empty.Close)
	empty.SetBounds(0, 0, 110, 30)
	for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
		empty.setTab(tab)
		if empty.tab != tab || strings.Count(strings.Join(amRender(empty, 110, 30), "\n"), "Select a warehouse") != 1 {
			t.Fatal("empty monitor must keep both tabs available and explain missing scope exactly once")
		}
	}
	if empty.feedConn != nil || empty.fabric.started || empty.warehouse != "" {
		t.Fatal("empty monitor automatically chose or queried a warehouse")
	}
}

func TestFabricEmptyMonitorBindsAnExplicitWarehouseOnlyOnce(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.warehouse = ""
	node := &explorerNode{data: nodeData{DBName: "master", conn: am.conn}}
	if am.bindFabricWarehouse(node) {
		t.Fatal("master was used as the activity source")
	}
	node.data.DBName = "Warehouse B"
	if !am.bindFabricWarehouse(node) || am.warehouse != "Warehouse B" {
		t.Fatal("explicit warehouse did not fill the empty monitor")
	}
	node.data.DBName = "Warehouse C"
	if am.bindFabricWarehouse(node) || am.warehouse != "Warehouse B" {
		t.Fatal("an existing monitor silently changed its warehouse")
	}
}

func TestFabricFailedSourceKeepsGapsAndStaleTimes(t *testing.T) {
	am := newFabricActivityMonitor(t)
	now := time.Date(2026, 12, 1, 23, 0, 0, 0, time.UTC)
	s := fabricdata.FabricSnapshot{
		At: now, Window: fabricdata.FabricWindow{From: now.Add(-time.Minute), To: now, Interval: time.Minute},
		Times: []time.Time{now.Add(-time.Minute)},
		Pools: []fabricdata.FabricPool{
			{Name: "SELECT", Usage: []float64{math.NaN()}},
			{Name: "NONSELECT", Usage: []float64{math.NaN()}},
		},
		CPU:         []fabricdata.FabricSeries{{Name: "SELECT", Values: []float64{1800}}},
		RequestRows: 1,
		Remote:      []float64{1}, Disk: []float64{0}, Memory: []float64{4}, Cache: []float64{80},
		PoolError: errors.New("pool access denied"),
	}
	am.applyFabricSnapshot(s)
	v := am.buildFabricView()
	if v.CPU[0].Values[0] != 1800 || !math.IsNaN(v.Pools[0].Series[0].Values[0]) ||
		!strings.Contains(v.PoolStatus, "pool access denied") {
		t.Fatal("source failure discarded accessible data or fabricated an idle pool")
	}
	if v.RequestStatus != "" {
		t.Fatalf("successful request data still displays aggregate/coverage diagnostics: %s", v.RequestStatus)
	}
	times := am.fabricTimes()
	if !strings.Contains(times[0], now.Add(-time.Minute).Local().Format("2006-01-02 15:04 -07:00")) ||
		!strings.Contains(times[0], now.Local().Format("2006-01-02 15:04 -07:00")) {
		t.Fatalf("ambiguous bucket identity: %v", times)
	}
	am.feedError(&am.fabric.amFeed, errors.New("both reads failed"))
	if am.fabricTimes()[0] != times[0] || !strings.Contains(am.fabric.status, "Stale") {
		t.Fatal("failed refresh relabeled previous values or omitted stale state")
	}
}

func TestFabricSuccessfulSourcesHideCoverageDiagnostics(t *testing.T) {
	am := newFabricActivityMonitor(t)
	if v := am.buildFabricView(); v.PoolStatus != "" || v.RequestStatus != "" {
		t.Fatal("waiting for the first snapshot still shows static diagnostic notes")
	}
	am.fabric.Snapshot = &fabricdata.FabricSnapshot{
		Window:   fabricdata.FabricWindow{Interval: 15 * time.Minute},
		Times:    []time.Time{time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)},
		Pools:    []fabricdata.FabricPool{{Name: "SELECT", Usage: []float64{50}}},
		PoolRows: 88, RequestRows: 6,
	}
	v := am.buildFabricView()
	if v.PoolStatus != "" || v.RequestStatus != "" {
		t.Fatalf("successful sources still show diagnostics: pool=%q warehouse=%q", v.PoolStatus, v.RequestStatus)
	}
}

func TestFabricNarrowPoolSelectorKeepsItsDropdownArrow(t *testing.T) {
	am := newFabricActivityMonitor(t)
	for _, width := range []int{12, 14, 20} {
		am.SetBounds(0, 0, width, 30)
		cell := am.fabric.PoolTools.Cells[0]
		if cell.Rect.IsZero() || !strings.HasSuffix(cell.Label, "[v]") {
			t.Fatalf("width %d: truncated pool selector lost its arrow: %q", width, cell.Label)
		}
		am.HandleMouse(tcell.NewEventMouse(cell.Rect.X+1, cell.Rect.Y, tcell.Button1, 0))
		am.HandleMouse(tcell.NewEventMouse(cell.Rect.X+1, cell.Rect.Y, tcell.ButtonNone, 0))
		chooseMenuItem(t, am.app, "NONSELECT")
	}
}

type fabricRunnerTest struct {
	started  chan struct{}
	release  chan struct{}
	emit     func(int)
	triggers int
}

func (r *fabricRunnerTest) Run(ctx context.Context, _ time.Duration) {
	close(r.started)
	<-ctx.Done()
	if r.release != nil {
		<-r.release
	}
}

func (*fabricRunnerTest) SetRate(time.Duration) {}

func (*fabricRunnerTest) SetPaused(bool) {}

func (*fabricRunnerTest) Stop() {}

func (r *fabricRunnerTest) Trigger() { r.triggers++ }

func TestFabricManualRefreshDoesNotResumePausedFeed(t *testing.T) {
	for _, width := range []int{240, 60} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.SetBounds(0, 0, width, 30)
			r := &fabricRunnerTest{}
			am.fabric.runner, am.fabric.collecting = r, true
			am.setPaused(true)
			if !amRune(am, 'r') || r.triggers != 1 || !am.fabric.paused {
				t.Fatal("manual Refresh must request one read without resuming")
			}
			button := am.fabric.RefreshTools.Cells[0].Rect
			if button.IsZero() || !am.HandleMouse(tcell.NewEventMouse(button.X+1, button.Y, tcell.Button1, 0)) {
				t.Fatal("refresh dropdown is not clickable")
			}
			am.HandleMouse(tcell.NewEventMouse(button.X+1, button.Y, tcell.ButtonNone, 0))
			chooseMenuItem(t, am.app, "Refresh now")
			if r.triggers != 2 || !am.fabric.paused || am.fabric.HistoryIndex != 2 ||
				am.fabric.rate() != 15*time.Minute {
				t.Fatal("Refresh changed pause/history/bucket/rate instead of requesting one read")
			}
		})
	}
}

func TestMonitorReplacementSerializesLoadsAndDropsQueuedOldResults(t *testing.T) {
	am := newTestActivityMonitor(100, 30)
	am.app.panels.AddPanel(am)
	synctest.Test(t, func(t *testing.T) {
		defer am.Close()
		var applied []int
		makeRunner := func(release chan struct{}) *fabricRunnerTest {
			r := &fabricRunnerTest{started: make(chan struct{}), release: release}
			startFeed(am, &am.act, t.Context(), "test activity feed",
				func(emit func(int), _ func(error)) amRunner { r.emit = emit; return r },
				func(n int) { applied = append(applied, n) })
			return r
		}
		release := make(chan struct{})
		releaseOld := sync.OnceFunc(func() { close(release) })
		defer releaseOld()
		old := makeRunner(release)
		<-old.started
		old.emit(1)
		superseded := makeRunner(nil)
		current := makeRunner(nil)
		synctest.Wait()
		select {
		case <-current.started:
			t.Fatal("new scan overlapped the old canceled scan")
		default:
		}
		releaseOld()
		<-current.started
		select {
		case <-superseded.started:
			t.Fatal("superseded pending scan started")
		default:
		}
		current.emit(2)
		am.app.drainPending()
		if len(applied) != 1 || applied[0] != 2 {
			t.Fatalf("queued obsolete result applied: %v", applied)
		}
	})
}

func TestMonitorCanceledBeforeRunnerStartsClearsCollecting(t *testing.T) {
	for _, waiting := range []bool{false, true} {
		t.Run(fmt.Sprint(waiting), func(t *testing.T) {
			am := hostedActivityMonitor(t)
			synctest.Test(t, func(t *testing.T) {
				defer am.Close()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				previous := make(chan struct{})
				if waiting {
					am.act.done = previous
				} else {
					cancel()
				}
				r := &fabricRunnerTest{started: make(chan struct{})}
				startFeed(am, &am.act, ctx, "test canceled activity feed",
					func(func(int), func(error)) amRunner { return r }, func(int) {})
				if waiting {
					synctest.Wait()
					cancel()
					close(previous)
				}
				synctest.Wait()
				am.app.drainPending()
				select {
				case <-r.started:
					t.Fatal("canceled feed started a runner")
				default:
				}
				if am.act.collecting || am.act.status != collectionStoppedStatus {
					t.Fatalf("canceled feed still claims to collect: %+v", am.act)
				}
			})
		})
	}
}

func TestFabricUnknownCPUIsNotSynthesizedAsZero(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.fabric.Snapshot = &fabricdata.FabricSnapshot{
		Times: []time.Time{time.Now()}, Window: fabricdata.FabricWindow{Interval: time.Minute},
	}
	v := am.buildFabricView()
	if got := charts.FormatValue(v.CPU[0].Values[0]); got != "n/a" {
		t.Fatalf("empty request history CPU = %q, want n/a", got)
	}
}

func TestFabricStartupRunsNoNativeFeedOrPermissionProbe(t *testing.T) {
	now := time.Date(2026, 12, 1, 23, 0, 0, 0, time.UTC)
	sc, inst := newGConnFabric(t, true,
		fakeResponse{match: "SELECT SYSUTCDATETIME(), DB_NAME()", cols: 2,
			rows: [][]driver.Value{{now, "dw"}}},
		fakeResponse{match: "queryinsights.sql_pool_insights", err: errors.New("pool read denied")},
		fakeResponse{match: "queryinsights.exec_requests_history", err: errors.New("request read denied")})
	sc.Opts.Database = "dw"
	a := newTestApp()
	am := NewActivityMonitor(a, sc)
	a.panels.AddPanel(am)
	am.SetBounds(0, 0, 100, 30)
	defer am.Close()
	before := len(inst.Reads(""))
	am.startCollector(sc)
	drainUntil(t, a, func() bool { return strings.Contains(am.fabric.status, "pool read denied") }, "Fabric source errors")
	if !am.fabric.started || am.act.started || am.td.started || am.inst.started {
		t.Fatal("Fabric started a native collector or failed to start its own feed")
	}
	queries := inst.Reads("")[before:]
	clock, pools, requests := 0, 0, 0
	for _, q := range queries {
		switch {
		case q == "SELECT DB_NAME()":
			// AcquireConn/Release verify the pinned connection's context.
		case q == "SELECT SYSUTCDATETIME(), DB_NAME()":
			clock++
		case strings.Contains(q, "FROM queryinsights.sql_pool_insights"):
			pools++
		case strings.Contains(q, "FROM queryinsights.exec_requests_history"):
			requests++
		default:
			t.Fatalf("Fabric executed unsupported native monitoring SQL: %s", q)
		}
	}
	if clock != 1 || pools != 1 || requests != 1 {
		t.Fatalf("want one clock and one read per source; got clock=%d pool=%d request=%d", clock, pools, requests)
	}
	am.Close()
	<-am.fabric.done
}

func TestFabricFirstReadUsesFixedHistoryRegardlessOfLayoutOrder(t *testing.T) {
	for _, connectionFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "layout first", true: "connection first"}[connectionFirst], func(t *testing.T) {
			now := time.Date(2026, 12, 1, 23, 56, 23, 0, time.UTC)
			to := now.Add(-15 * time.Minute).Truncate(time.Minute)
			sc, inst := newGConnFabric(t, true,
				fakeResponse{match: "SELECT SYSUTCDATETIME(), DB_NAME()", cols: 2,
					rows: [][]driver.Value{{now, "dw"}}},
				fakeResponse{match: "queryinsights.sql_pool_insights", cols: 7,
					rows: [][]driver.Value{{"SELECT", to.Add(-2 * time.Hour), int64(1), int64(1), int64(50), int64(100), false}}},
				fakeResponse{match: "queryinsights.exec_requests_history", cols: 15})
			sc.Opts.Database = "dw"
			a := newTestApp()
			am := NewActivityMonitor(a, sc)
			a.panels.AddPanel(am)
			defer am.Close()
			if connectionFirst {
				am.startCollector(sc)
			}
			am.SetBounds(0, 0, 50, 30)
			if !connectionFirst {
				am.startCollector(sc)
			}
			drainUntil(t, a, func() bool { return am.fabric.Snapshot != nil }, "initial Fabric history")
			s := am.fabric.Snapshot
			interval := am.fabricInterval()
			if len(s.Times) != int(24*time.Hour/interval) || s.Window.Interval != interval ||
				!s.Window.To.Equal(to) || s.Window.To.Sub(s.Window.From) != 24*time.Hour {
				t.Fatalf("first read did not load the complete default window: %+v", s.Window)
			}
			measured := 0
			for _, value := range am.buildFabricView().Pools[0].Series[0].Values {
				if !math.IsNaN(value) {
					measured++
				}
			}
			if s.PoolRows != 1 || measured != 1 {
				t.Fatal("sparse initial observations were dropped or empty buckets filled")
			}
			am.Draw(core.NewBuffer(50, 30))
			vp := am.viewport()
			if vp.X != 0 || vp.View.W != vp.ContentW {
				t.Fatalf("narrow initial view does not fit its history: %+v", vp)
			}
			reads := 0
			for _, q := range inst.Queries() {
				if strings.Contains(q.Text, "queryinsights.") {
					reads++
					if q.Arg(0) != to.Add(-24*time.Hour).Format("2006-01-02T15:04:05.000000") ||
						q.Arg(1) != to.Format("2006-01-02T15:04:05.000000") || q.Arg(2) != int64(interval/time.Minute) {
						t.Fatalf("initial query does not use its displayed bucket: %v", q.Args)
					}
				}
			}
			if reads != 2 {
				t.Fatalf("initial collection ran %d source reads, want 2", reads)
			}
			runner := am.fabric.runner
			queries := len(inst.Queries())
			am.SetBounds(0, 0, 180, 40)
			if am.fabric.Snapshot != s || am.fabric.runner != runner || len(inst.Queries()) != queries {
				t.Fatal("resizing replaced the snapshot or restarted the source feed")
			}
			am.setTab(amTabFabricWarehouse)
			am.setFabricHistory(1)
			drainUntil(t, a, func() bool {
				return am.fabric.Snapshot != nil && len(am.fabric.Snapshot.Times) == 72
			}, "six-hour history in fixed five-minute buckets")
			if am.fabric.Snapshot.Window.Interval != 5*time.Minute {
				t.Fatal("six-hour history did not query five-minute buckets")
			}
			am.setFabricHistory(0)
			drainUntil(t, a, func() bool {
				return am.fabric.Snapshot != nil && len(am.fabric.Snapshot.Times) == 12
			}, "one-hour history in fixed five-minute buckets")
			if am.fabric.Snapshot.Window.Interval != 5*time.Minute {
				t.Fatal("one-hour history changed the fixed bucket")
			}
			countSourceReads := func() int {
				n := 0
				for _, q := range inst.Queries() {
					if strings.Contains(q.Text, "queryinsights.") {
						n++
					}
				}
				return n
			}
			am.SetBounds(0, 0, 5, 30)
			if am.fabric.Columns != 0 || am.fabric.collecting || !strings.Contains(am.fabric.status, "Widen the panel") {
				t.Fatal("an unfittable history kept collecting or failed to explain the required width")
			}
			before, sourceReads := am.fabric.Snapshot, countSourceReads()
			am.SetBounds(0, 0, 180, 40)
			drainUntil(t, a, func() bool {
				return am.fabric.Snapshot != nil && am.fabric.Snapshot != before &&
					len(am.fabric.Snapshot.Times) == 12 && am.fabric.Snapshot.Window.Interval == 5*time.Minute
			}, "collection after widening the tiny panel")
			if !am.fabric.collecting || strings.Contains(am.fabric.status, "Widen the panel") ||
				am.fabric.HistoryIndex != 0 || countSourceReads() < sourceReads+2 {
				t.Fatal("widening did not restore collection with the selected history and bucket")
			}
			am.Close()
			<-am.fabric.done
		})
	}
}

func TestFabricCanvasUpdatesPaletteWhilePaused(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	am := newFabricActivityMonitor(t)
	am.setPaused(true)
	cw, ch := am.canvasSize()
	before := am.dashboardCanvas(cw, ch)
	p := saved
	p.ChartGreen = p.ChartRed
	theme.SetPalette(p)
	if am.dashboardCanvas(cw, ch) == before || am.hits[0].Series[0].Color != p.ChartGreen {
		t.Fatal("paused Fabric canvas retained its old colors")
	}
}

func TestFabricExpandedDailyPinsKeepOriginalDatesValuesAndDetails(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.setTab(amTabFabricWarehouse)
	am.setFabricHistory(2)
	am.SetBounds(0, 0, 32, 40)
	start := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	times := []time.Time{start, start.Add(24 * time.Hour), start.Add(48 * time.Hour)}
	am.applyFabricSnapshot(fabricdata.FabricSnapshot{
		At: start.Add(72 * time.Hour),
		Window: fabricdata.FabricWindow{
			From: start, To: start.Add(72 * time.Hour), Interval: 24 * time.Hour,
		},
		Times: times, CPU: []fabricdata.FabricSeries{{Name: "SELECT", Values: []float64{10, 20, 30}}},
		RequestRows: 3,
		Details: [][]fabricdata.FabricDetail{
			{{Group: "CPU", Label: "Day source", Value: "28"}},
			{{Group: "CPU", Label: "Day source", Value: "29"}},
			{{Group: "CPU", Label: "Day source", Value: "30"}},
		},
	})
	for _, width := range []int{32, 28} {
		am.SetBounds(0, 0, width, 40)
		c := core.NewBuffer(width, 40)
		am.Draw(c)
		if len(am.fabric.Snapshot.Times) != 3 || len(am.fabric.Snapshot.CPU[0].Values) != 3 {
			t.Fatal("drawing expanded the underlying source observations")
		}
		hit := am.hits[0]
		if hit.Plot.W <= len(times) {
			t.Fatal("daily buckets did not expand to the available plot width")
		}
		for col := range hit.Plot.W {
			i := col * len(times) / hit.Plot.W
			x, y := am.viewport().ToScreen(hit.Plot.X+col, hit.Plot.Y)
			p := am.pinTooltip(x, y)
			if p == nil || p.Time != fabricui.BucketTime(times[i], 24*time.Hour) ||
				p.Rows[0].Value != []string{"10", "20", "30"}[i] {
				t.Fatalf("width=%d col=%d: pin does not describe the original day: %+v", width, col, p)
			}
			found := false
			for _, row := range p.Rows {
				found = found || row.Label == "Day source" && row.Value == []string{"28", "29", "30"}[i]
			}
			if !found {
				t.Fatalf("width=%d col=%d: pin lost its source-day diagnostics: %+v", width, col, p.Rows)
			}
			am.tooltip = p
		}
		am.Draw(c)
		if am.tooltip == nil || am.tooltip.Time != fabricui.BucketTime(times[2], 24*time.Hour) {
			t.Fatal("pin lost its original day after redraw or resize")
		}
	}
}

func TestFabricLocalDisplayKeepsUTCSourceAndDistinctFallBackPins(t *testing.T) {
	const child = "GOSSMS_TEST_FABRIC_FALLBACK"
	if os.Getenv(child) != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestFabricLocalDisplayKeepsUTCSourceAndDistinctFallBackPins$", "-test.timeout=30s")
		cmd.Env = append(os.Environ(), child+"=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("isolated fall-back fixture: %v\n%s", err, output)
		}
		return
	}
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	time.Local = zone
	am := newFabricActivityMonitor(t)
	early := time.Date(2026, 10, 25, 0, 15, 0, 0, time.UTC)
	late := early.Add(time.Hour)
	if early.Local().Format("15:04") != late.Local().Format("15:04") {
		t.Fatal("the fixture does not repeat a local wall clock")
	}
	am.fabric.Snapshot = &fabricdata.FabricSnapshot{
		Window: fabricdata.FabricWindow{Interval: 5 * time.Minute},
		Times:  []time.Time{early, late},
		Details: [][]fabricdata.FabricDetail{
			{{Label: "Occurrence", Value: "first"}},
			{{Label: "Occurrence", Value: "second"}},
		},
	}
	v := am.buildFabricView()
	for i, at := range []time.Time{early, late} {
		if !v.Times[i].Equal(at) || v.Times[i].Location() != time.Local ||
			am.fabric.Snapshot.Times[i].Location() != time.UTC {
			t.Fatal("local display changed an instant or mutated its UTC source")
		}
		times := am.fabricTimes()
		if times[0] == times[len(times)-1] {
			t.Fatal("fall-back clock times lost their distinct UTC offsets")
		}
		for i, label := range []string{times[0], times[len(times)-1]} {
			pin := &charts.Pin{Time: label}
			am.fabricPinDetails(pin)
			if len(pin.Rows) == 0 || pin.Rows[0].Value != []string{"first", "second"}[i] {
				t.Fatalf("local-time pin selected the wrong source occurrence: %+v", pin)
			}
		}

	}
}

func TestFabricRefreshRetriesAnInitialConnectionFailure(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.conn.Server.Close()
	for range 2 {
		am.fabric.status = "Waiting for retry"
		am.refreshFabric()
		am.refreshFabric()
		drainUntil(t, am.app, func() bool {
			return strings.HasPrefix(am.fabric.status, "Connection failed:")
		}, "failed connection retry")
	}
}

func TestFabricRetryMenuReflectsUnavailableFeed(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.conn.Server.Close()
	am.refreshFabric()
	drainUntil(t, am.app, func() bool {
		return strings.HasPrefix(am.fabric.status, "Connection failed:")
	}, "initial failed dial")
	am.fabric.ShowRefreshMenu(0, 0)
	findRetry := func() controls.MenuItem {
		t.Helper()
		for _, item := range am.app.contextMenu.Items() {
			if item.Label == "Pause" || item.Label == "Continue" {
				t.Fatal("unavailable feed offers Pause/Continue instead of Retry")
			}
			if item.Label == "Retry" {
				return item
			}
		}
		t.Fatal("unavailable feed has no Retry")
		return controls.MenuItem{}
	}
	retry := findRetry()
	if retry.Enabled != nil && !retry.Enabled() {
		t.Fatal("failed dial cannot be retried")
	}
	am.fabric.status = "Waiting for menu retry"
	chooseMenuItem(t, am.app, "Retry")
	drainUntil(t, am.app, func() bool {
		return strings.HasPrefix(am.fabric.status, "Connection failed:")
	}, "retrying the failed dial from its menu")
	am.fabric.started = true
	am.SetBounds(0, 0, 1, 30)
	am.fabric.ShowRefreshMenu(0, 0)
	retry = findRetry()
	if retry.Enabled == nil || retry.Enabled() {
		t.Fatal("Retry remains enabled when no plot columns fit")
	}
}

func TestFabricLoadingDoesNotOverwriteScrolledPlots(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.SetBounds(0, 0, 110, 24)
	am.setTab(amTabFabricWarehouse)
	amRender(am, 110, 24)
	if !amKey(am, tcell.KeyPgDn) || am.viewport().Y == 0 {
		t.Fatal("test did not scroll into the warehouse charts")
	}
	before := amRender(am, 110, 24)
	canvas := am.canvas
	done := make(chan struct{})
	defer close(done)
	am.fabric.Loading, am.fabric.LoadingAt = done, time.Now()
	after := amRender(am, 110, 24)
	for y := am.viewRect.Y; y < am.viewRect.Bottom(); y++ {
		if after[y] != before[y] {
			t.Fatal("loading banner overwrote a scrolled chart row")
		}
	}
	if !strings.Contains(after[am.fabric.HeaderRect.Y+2], "Loading") || am.canvas != canvas {
		t.Fatal("loading must animate in the fixed heading without rebuilding charts")
	}
}

func TestFabricPinsRenderCompactValuesAndKeepFullDetails(t *testing.T) {
	am := newFabricActivityMonitor(t)
	at := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	am.fabric.Snapshot = &fabricdata.FabricSnapshot{
		Window: fabricdata.FabricWindow{Interval: am.fabricInterval()},
		Times:  []time.Time{at},
		Pools:  []fabricdata.FabricPool{{Name: "SELECT", Usage: []float64{25}}},
		CPU: []fabricdata.FabricSeries{
			{Name: "No pool", Values: []float64{math.NaN()}},
			{Name: "SELECT", Values: []float64{123}},
			{Name: "SYSTEM", Values: []float64{0}},
		},
		Remote: []float64{17}, Disk: []float64{3}, Memory: []float64{5}, Cache: []float64{20},
		Details: [][]fabricdata.FabricDetail{{
			{Label: "Full source explanation", Value: strings.Repeat("Long diagnostic. ", 25)},
			{Group: "IO", Label: "Raw read detail", Value: "17 / 3 / 5 MB"},
		}},
	}
	for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
		am.setTab(tab)
		amRender(am, 90, 32)
		for i := range len(am.hits) {
			am.tooltip = nil
			am.viewport().Y = max(0, am.hits[i].Plot.Y-2)
			am.viewport().Clamp()
			amRender(am, 90, 32)
			hit := am.hits[i]
			x, y := am.viewport().ToScreen(hit.Plot.X, hit.Plot.Y)
			amClick(am, x, y)
			if am.tooltip == nil {
				t.Fatalf("%s created no pin", hit.Title)
			}
			originalValue := am.tooltip.Rows[0].Value
			rows := amRender(am, 90, 32)
			if !amRowsContain(rows, "Details") || !amRowsContain(rows, "[D]") {
				t.Fatalf("%s rendered no compact readout at ordinary terminal width", hit.Title)
			}
			if amRowsContain(rows, "n/a") || am.tooltip.Rows[0].Value != originalValue {
				t.Fatal("compact readout retained n/a or overwrote the full source value")
			}
			if originalValue == "n/a" {
				foundZero := false
				for _, row := range rows {
					foundZero = foundZero || strings.Contains(row, am.tooltip.Rows[0].Label) &&
						strings.Contains(row, fabricdata.FormatFabricNumber(0))
				}
				if !foundZero || !math.IsNaN(am.fabric.Snapshot.CPU[0].Values[0]) {
					t.Fatal("missing series must display zero without changing the observation")
				}
			}
			originalTime := am.tooltip.Time
			if !am.HandleKey(tcell.NewEventKey(tcell.KeyRune, "d", 0)) ||
				!am.app.propsDialog().Visible() || am.tooltip.Time != originalTime {
				t.Fatal("D did not open full diagnostics or changed the pin's identity")
			}
			d := am.app.propsDialog()
			d.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
			if strings.ContainsAny(d.SelectedText(), "eE") || d.SelectedText() == "n/a" {
				t.Fatal("full details retained a scientific or missing numeric value")
			}
			d.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", 0))
			if d.SelectedText() != "Latest 15 min excluded; later arrivals possible" {
				t.Fatal("full details were silently truncated")
			}
			d.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
		}
	}
}

func TestFabricDetailsRoundRawSeriesWithoutChangingThePin(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.setTab(amTabFabricWarehouse)
	at := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	am.fabric.Snapshot = &fabricdata.FabricSnapshot{
		Window: fabricdata.FabricWindow{From: at, To: at.Add(15 * time.Minute), Interval: 15 * time.Minute},
		Times:  []time.Time{at},
		Remote: []float64{1234567.89}, Disk: []float64{12.36}, Memory: []float64{0.000001},
	}
	amRender(am, 110, 50)
	hit := am.hits[1]
	x, y := am.viewport().ToScreen(hit.Plot.X, hit.Plot.Y)
	amClick(am, x, y)
	if am.tooltip == nil {
		t.Fatal("data-read click created no pin")
	}
	before := slices.Clone(am.tooltip.Rows)
	rows := amRender(am, 110, 50)
	for _, want := range []struct{ label, value string }{
		{"Remote", "1234568"}, {"Disk", "12"}, {"Memory", "0"},
	} {
		found := false
		for _, row := range rows {
			fields := strings.Fields(row)
			for i := 1; i < len(fields); i++ {
				found = found || fields[i-1] == want.label && fields[i] == want.value
			}
		}
		if !found {
			t.Errorf("clicked readout did not round %s to %s", want.label, want.value)
		}
	}
	if !am.HandleKey(tcell.NewEventKey(tcell.KeyRune, "d", 0)) || !am.app.propsDialog().Visible() {
		t.Fatal("D did not open Details")
	}
	d := am.app.propsDialog()
	for _, want := range []string{"1234568", "12", "0"} {
		d.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
		if got := d.SelectedText(); got != want {
			t.Errorf("Details value = %q, want %q", got, want)
		}
	}
	if !slices.Equal(before, am.tooltip.Rows) || am.fabric.Snapshot.Remote[0] != 1234567.89 ||
		am.fabric.Snapshot.Memory[0] != 0.000001 {
		t.Fatal("Details formatting changed the compact pin or its source observation")
	}
}

func TestFabricClickedAxisCalloutNamesItsBucketWithoutMovingThePin(t *testing.T) {
	for _, tc := range []struct {
		tab     amTab
		history int
	}{
		{amTabFabricPools, 0}, {amTabFabricWarehouse, 0},
		{amTabFabricPools, 1}, {amTabFabricWarehouse, 1},
		{amTabFabricPools, 2}, {amTabFabricWarehouse, 2},
	} {
		t.Run(fmt.Sprint(tc.tab, "-", tc.history), func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.setFabricHistory(tc.history)
			am.setTab(tc.tab)
			at := time.Date(2026, 12, 2, 12, 11, 0, 0, time.Local)
			interval, span := amFabricInterval, amFabricHistories[tc.history]
			times := make([]time.Time, span/interval)
			values := make([]float64, len(times))
			for i := range times {
				times[i] = at.Add(time.Duration(i) * interval)
			}
			bucketIndex := len(times) / 2
			values[bucketIndex] = 50
			snapshot := fabricdata.FabricSnapshot{
				At: at.Add(span + 15*time.Minute + 37*time.Second),
				Window: fabricdata.FabricWindow{
					From: at, To: at.Add(span), Interval: interval,
				},
				Times: times,
				Pools: []fabricdata.FabricPool{{Name: "SELECT", Usage: values}},
				CPU:   []fabricdata.FabricSeries{{Name: "SELECT", Values: values}},
			}
			am.applyFabricSnapshot(snapshot)
			amRender(am, 110, 40)
			vp := am.viewport()
			if vp.ContentW != vp.View.W {
				t.Fatal("fixed history became horizontally scrollable")
			}
			hit := am.hits[0]
			mapping := am.fabric.Buckets[hit.Title]
			first := slices.Index(mapping, bucketIndex)
			if first < 0 {
				t.Fatal("the original peak was not represented")
			}
			last := first
			for last+1 < len(mapping) && mapping[last+1] == bucketIndex {
				last++
			}
			col := hit.Plot.X + (first+last)/2
			x, y := am.viewport().ToScreen(col, hit.Plot.Y)
			amClick(am, x, y)
			// The callout names the bucket, as the readout does, not the
			// clicked column's instant inside or after it.
			want := times[bucketIndex].Local().Format("15:04")
			bucket := fabricui.BucketTime(snapshot.Times[bucketIndex], snapshot.Window.Interval)
			wantValue := charts.FormatValue(values[bucketIndex])
			for range 3 {
				rows := amRender(am, 110, 40)
				_, axisY := am.viewport().ToScreen(0, hit.TimeRow.Y)
				if am.tooltip == nil || !strings.Contains(rows[axisY], want) {
					t.Fatalf("clicked axis does not show its bucket's start %q: %v", want, rows)
				}
				if strings.Contains(rows[axisY], "Dec") {
					t.Fatal("the readout's date changed the compact axis callout")
				}
				caption := false
				for y := vp.View.Y; y < vp.View.Bottom(); y++ {
					caption = caption || y != axisY && strings.Contains(rows[y], times[bucketIndex].Local().Format("02 Jan 15:04"))
				}
				if !caption {
					t.Error("clicked readout is missing the selected bucket's day, month and clock time")
				}
				if am.tooltip.Col != col || am.tooltip.Time != bucket || am.tooltip.Rows[0].Value != wantValue {
					t.Fatalf("redraw moved the clicked point or changed its aggregate: %+v", am.tooltip)
				}
			}
			if !am.HandleKey(tcell.NewEventKey(tcell.KeyRune, "d", 0)) ||
				am.app.propsDialog().SelectedText() != times[bucketIndex].Local().Format("02 Jan 15:04") {
				t.Fatal("Details lost the selected bucket's day, month or clock time")
			}
			am.app.propsDialog().HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))

			snapshot.At = snapshot.At.Add(interval)
			snapshot.Window.From = snapshot.Window.From.Add(interval)
			snapshot.Window.To = snapshot.Window.To.Add(interval)
			snapshot.Times = make([]time.Time, len(times))
			nextValues := make([]float64, len(values))
			for i := range times {
				snapshot.Times[i] = times[i].Add(interval)
			}
			copy(nextValues, values[1:])
			snapshot.Pools[0].Usage = nextValues
			snapshot.CPU[0].Values = nextValues
			am.applyFabricSnapshot(snapshot)
			rows := amRender(am, 110, 40)
			_, axisY := am.viewport().ToScreen(0, am.tooltip.TimeRow.Y)
			if am.tooltip == nil || !strings.Contains(rows[axisY], want) ||
				am.tooltip.Time != bucket || am.tooltip.Rows[0].Value != wantValue || am.tooltip.Col > col {
				t.Fatalf("refresh did not track the original point and aggregate: %+v", am.tooltip)
			}
			if interval > time.Minute {
				snapshot.At = snapshot.At.Add(time.Minute)
				snapshot.Window.From = snapshot.Window.From.Add(time.Minute)
				snapshot.Window.To = snapshot.Window.To.Add(time.Minute)
				for i := range snapshot.Times {
					snapshot.Times[i] = snapshot.Times[i].Add(time.Minute)
				}
				am.applyFabricSnapshot(snapshot)
				amRender(am, 110, 40)
				if am.tooltip != nil {
					t.Fatal("a shifted aggregate retained a pin for an obsolete bucket")
				}
			}
		})
	}
}

func TestFabricFittedChartsResolveTheirOwnPeaksAndDetails(t *testing.T) {
	end := time.Date(2026, 12, 3, 17, 25, 0, 0, time.Local)
	for _, history := range []int{0, 2} {
		am := newFabricActivityMonitor(t)
		am.setFabricHistory(history)
		am.setTab(amTabFabricWarehouse)
		am.SetBounds(0, 0, 32, 50)
		n := am.fabricBuckets()
		cpu, remote := make([]float64, n), make([]float64, n)
		cpu[n-7], remote[n-6] = 200, 12.36
		s := fabricdata.FabricSnapshot{
			At: end.Add(15 * time.Minute),
			Window: fabricdata.FabricWindow{
				From: end.Add(-amFabricHistories[history]), To: end, Interval: 5 * time.Minute,
			},
			Times: make([]time.Time, n), Details: make([][]fabricdata.FabricDetail, n),
			CPU: []fabricdata.FabricSeries{{Name: "SELECT", Values: cpu}}, Remote: remote,
		}
		for i := range n {
			s.Times[i] = s.Window.From.Add(time.Duration(i) * s.Window.Interval)
			s.Details[i] = []fabricdata.FabricDetail{{Label: "Source bucket", Value: fmt.Sprint(i)}}
		}
		am.applyFabricSnapshot(s)
		amRender(am, 32, 50)
		for chart, source := range []int{n - 7, n - 6} {
			hit := am.hits[chart]
			column := slices.Index(am.fabric.Buckets[hit.Title], source)
			if column < 0 {
				t.Fatal("fitting lost a chart's peak")
			}
			am.tooltip = nil
			x, y := am.viewport().ToScreen(hit.Plot.X+column, hit.Plot.Y)
			amClick(am, x, y)
			if am.tooltip == nil || am.tooltip.Time != fabricui.BucketTime(s.Times[source], s.Window.Interval) {
				t.Fatalf("chart %s selected another chart's source time: %+v", hit.Title, am.tooltip)
			}
			found := false
			for _, row := range am.tooltip.Rows {
				found = found || row.Label == "Source bucket" && row.Value == fmt.Sprint(source)
			}
			if !found || !am.showFabricPinDetails() {
				t.Fatal("fitted click lost the selected source diagnostics")
			}
			d := am.app.propsDialog()
			if d.SelectedText() != s.Times[source].Local().Format("02 Jan 15:04") {
				t.Fatal("Details used a display-column time instead of the selected peak")
			}
			d.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
			if d.SelectedText() != []string{"200", "12"}[chart] {
				t.Fatal("Details changed the peak or retained extra decimal places")
			}
			d.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
		}
	}
}

func TestFabricPinSurvivesResizeButRejectsUndrawnData(t *testing.T) {
	for _, details := range []bool{false, true} {
		am := newFabricActivityMonitor(t)
		am.setFabricHistory(0)
		at := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
		s := fabricdata.FabricSnapshot{
			Window: fabricdata.FabricWindow{From: at, To: at.Add(time.Hour), Interval: 5 * time.Minute},
			Times:  make([]time.Time, 12),
			Pools:  []fabricdata.FabricPool{{Name: "SELECT", Usage: make([]float64, 12)}},
		}
		for i := range s.Times {
			s.Times[i] = at.Add(time.Duration(i) * s.Window.Interval)
		}
		s.Pools[0].Usage[6] = 50
		am.applyFabricSnapshot(s)
		amRender(am, 110, 50)
		hit := am.hits[0]
		col := hit.Plot.X + slices.Index(am.fabric.Buckets[hit.Title], 6)
		x, y := am.viewport().ToScreen(col, hit.Plot.Y)
		amClick(am, x, y)
		if am.tooltip == nil {
			t.Fatal("no initial pin")
		}
		identity := am.tooltip.Time
		am.SetBounds(0, 0, 180, 50)
		amRender(am, 180, 50)
		if am.tooltip == nil || am.tooltip.Time != identity {
			t.Fatal("a positive-width resize discarded a still-represented source bucket")
		}
		hit = am.hits[0]
		col = hit.Plot.X + slices.Index(am.fabric.Buckets[hit.Title], 7)
		x, y = am.viewport().ToScreen(col, hit.Plot.Y)
		s.Times = slices.Clone(s.Times)
		for i := range s.Times {
			s.Times[i] = s.Times[i].Add(time.Minute)
		}
		s.Window.From, s.Window.To = s.Window.From.Add(time.Minute), s.Window.To.Add(time.Minute)
		am.app.postAndWake(func() { am.applyFabricSnapshot(s) })
		am.app.drainPending()
		if details {
			if !am.showFabricPinDetails() || am.app.propsDialog().Visible() {
				t.Fatal("D opened diagnostics using a different snapshot than the rendered frame")
			}
		} else {
			if am.pinTooltip(x, y) != nil {
				t.Fatal("the old hit map resolved a pin against undrawn data")
			}
			amClick(am, x, y)
			if am.tooltip != nil {
				t.Fatal("an old hit map was combined with undrawn source data")
			}
		}
		amRender(am, 180, 50)
		if am.tooltip != nil {
			t.Fatal("a pin survived the loss of its source bucket identity")
		}
	}
}

func TestFabricPausedResizeDoesNotReadUntilExplicitRefresh(t *testing.T) {
	sc, inst := newGConnFabric(t, true,
		fakeResponse{match: "SELECT SYSUTCDATETIME(), DB_NAME()", cols: 2,
			rows: [][]driver.Value{{time.Now().UTC(), "dw"}}},
		fakeResponse{match: "queryinsights.sql_pool_insights", cols: 7},
		fakeResponse{match: "queryinsights.exec_requests_history", cols: 15})
	sc.Opts.Database = "dw"
	a := newTestApp()
	am := NewActivityMonitor(a, sc)
	a.panels.AddPanel(am)
	am.SetBounds(0, 0, 110, 40)
	defer am.Close()
	am.startCollector(sc)
	drainUntil(t, a, func() bool { return am.fabric.Snapshot != nil }, "initial data")
	am.setPaused(true)
	am.SetBounds(0, 0, 5, 40)
	<-am.fabric.done
	a.drainPending()
	before, snapshot := len(inst.Queries()), am.fabric.Snapshot
	am.SetBounds(0, 0, 110, 40)
	if am.fabric.runner != nil || len(inst.Queries()) != before {
		t.Fatal("widening a paused feed restarted SQL reads")
	}
	am.refreshFabric()
	drainUntil(t, a, func() bool { return am.fabric.Snapshot != snapshot }, "manual paused refresh")
	if !am.fabric.paused || len(inst.Queries()) <= before {
		t.Fatal("manual refresh did not retain Pause or failed to read")
	}
}

func TestFabricDialCloseCancelsAttemptAndPanicAllowsRetry(t *testing.T) {
	am := newFabricActivityMonitor(t)
	started := make(chan context.Context, 1)
	am.app.dialActivityMonitor(am, am.conn,
		func(ctx context.Context, _ config.Connection, _ db.Role) (*db.ServerConn, error) {
			started <- ctx
			<-ctx.Done()
			return nil, ctx.Err()
		})
	ctx := <-started
	am.Close()
	if ctx.Err() == nil || am.conn.Server.Context().Err() != nil {
		t.Fatal("close did not cancel just the panel's dial")
	}
	drainUntil(t, am.app, func() bool { return !am.connecting }, "cancelled dial completion")
	am.app.dialActivityMonitor(am, am.conn,
		func(context.Context, config.Connection, db.Role) (*db.ServerConn, error) { panic("test dial failure") })
	drainUntil(t, am.app, func() bool { return !am.connecting }, "panic repair")
	am.app.dialActivityMonitor(am, am.conn,
		func(context.Context, config.Connection, db.Role) (*db.ServerConn, error) {
			return nil, errors.New("retry reached")
		})
	drainUntil(t, am.app, func() bool { return !am.connecting }, "retry completion")
	if !strings.Contains(am.fabric.status, "retry reached") {
		t.Fatal("the recovered dial left Retry latched")
	}
}

func TestFabricWarehouseReuseFollowsServerCollation(t *testing.T) {
	for _, cs := range []bool{false, true} {
		sc, _ := newGConnWith(t, func(i *gosmotest.Info) {
			i.EngineEdition, i.Collation = gosmo.EngineAzureSynapseSrvls, "Latin1_General_CI_AS"
			if cs {
				i.Collation = "Latin1_General_CS_AS"
			}
		})
		sc.Opts.Database = "finance"
		a := newTestApp()
		first := NewActivityMonitor(a, sc)
		a.panels.AddPanel(first)
		t.Cleanup(first.Close)
		sc.Opts.Database = "Finance"
		sc.Opts.AuthMethod = config.AuthMethod(-1)
		a.showActivityMonitorFor(sc)
		var monitors []*ActivityMonitor
		a.panels.FindIndex(func(p layout.Panel) bool {
			if am, ok := p.(*ActivityMonitor); ok {
				monitors = append(monitors, am)
			}
			return false
		})
		want := 1
		if cs {
			want = 2
		}
		if len(monitors) != want {
			t.Fatalf("case-sensitive=%t: got %d monitors, want %d", cs, len(monitors), want)
		}
		for _, am := range monitors {
			if am.connecting {
				drainUntil(t, a, func() bool { return !am.connecting }, "test dial completion")
			}
			t.Cleanup(am.Close)
		}
		unbound := NewActivityMonitor(a, sc)
		unbound.warehouse = ""
		a.panels.AddPanel(unbound)
		t.Cleanup(unbound.Close)
		if unbound.bindFabricWarehouse(&explorerNode{data: nodeData{conn: sc, DBName: "Finance"}}) {
			t.Fatal("late binding duplicated an existing warehouse panel")
		}
	}
}

func TestFabricTotalFailureKeepsIndependentCurrentSourceErrors(t *testing.T) {
	for _, retain := range []bool{false, true} {
		am := newFabricActivityMonitor(t)
		var original *fabricdata.FabricSnapshot
		if retain {
			am.applyFabricSnapshot(fabricdata.FabricSnapshot{At: time.Now(), Times: []time.Time{time.Now()}})
			original = am.fabric.Snapshot
		}
		am.feedError(&am.fabric.amFeed, &fabricdata.FabricSourceErrors{
			Pool: errors.New(strings.Repeat("long pool error ", 20)), Request: errors.New("warehouse request denied"),
		})
		for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
			am.setTab(tab)
			v := am.buildFabricView()
			if !strings.Contains(v.PoolStatus, "long pool error") || v.RequestStatus != "Unavailable: warehouse request denied" {
				t.Fatal("a total failure hid or replaced one source's current error")
			}
			want := "Unavailable: long pool error"
			if tab == amTabFabricWarehouse {
				want = "Unavailable: warehouse request denied"
			}
			if !strings.Contains(strings.Join(amRender(am, 110, 50), "\n"), want) {
				t.Fatalf("the selected tab did not render its current source error: %s", want)
			}
		}
		if am.fabric.Snapshot != original || retain && !strings.HasPrefix(am.fabric.status, "Stale: ") {
			t.Fatal("error publication replaced retained data or removed its stale marker")
		}
	}
}

func TestFabricPausedHistoryChangeSupersedesAnInflightRefresh(t *testing.T) {
	for _, resume := range []bool{false, true} {
		sc, f := newGConnFabric(t, true)
		sc.Opts.Database = "dw"
		clock := fakeResponse{match: "SELECT SYSUTCDATETIME(), DB_NAME()", cols: 2,
			rows: [][]driver.Value{{time.Now().UTC(), "dw"}}}
		pool := fakeResponse{match: "queryinsights.sql_pool_insights", cols: 7}
		request := fakeResponse{match: "queryinsights.exec_requests_history", cols: 15}
		f.Rescript([]fakeResponse{clock, pool, request})
		a := newTestApp()
		am := NewActivityMonitor(a, sc)
		a.panels.AddPanel(am)
		am.SetBounds(0, 0, 110, 40)
		t.Cleanup(am.Close)
		am.startCollector(sc)
		drainUntil(t, a, func() bool { return am.fabric.Snapshot != nil }, "initial history")
		am.setPaused(true)
		pool.block = make(chan struct{})
		f.Rescript([]fakeResponse{clock, pool, request})
		am.refreshFabric()
		drainUntil(t, a, func() bool {
			n := 0
			for _, q := range f.Queries() {
				if strings.Contains(q.Text, "FROM queryinsights.sql_pool_insights") {
					n++
				}
			}
			return n >= 2
		}, "blocked old-history refresh")
		oldDone := am.fabric.done
		am.setFabricHistory(0)
		if am.fabric.runner != nil || am.fabric.Snapshot != nil || !am.fabric.paused {
			t.Fatal("changing paused history retained the superseded worker")
		}
		select {
		case <-oldDone:
		case <-time.After(3 * time.Second):
			t.Fatal("history change did not cancel its predecessor")
		}
		a.drainPending()
		if am.fabric.Snapshot != nil {
			t.Fatal("the old history published after supersession")
		}
		pool.block = nil
		f.Rescript([]fakeResponse{clock, pool, request})
		if resume {
			am.setPaused(false)
		} else {
			am.refreshFabric()
		}
		drainUntil(t, a, func() bool { return am.fabric.Snapshot != nil }, "new one-hour history")
		s := am.fabric.Snapshot
		if len(s.Times) != 12 || s.Window.To.Sub(s.Window.From) != time.Hour || am.fabric.paused == resume {
			t.Fatal("explicit refresh/resume used the superseded window or changed pause incorrectly")
		}
	}
}

func TestFabricContinueRestartsAPanickedPausedWorker(t *testing.T) {
	sc, _ := newGConnFabric(t, true,
		fakeResponse{match: "SELECT SYSUTCDATETIME(), DB_NAME()", cols: 2, rows: [][]driver.Value{{time.Now().UTC(), "dw"}}},
		fakeResponse{match: "queryinsights.sql_pool_insights", cols: 7},
		fakeResponse{match: "queryinsights.exec_requests_history", cols: 15})
	sc.Opts.Database = "dw"
	a := newTestApp()
	am := NewActivityMonitor(a, sc)
	a.panels.AddPanel(am)
	am.SetBounds(0, 0, 110, 40)
	t.Cleanup(am.Close)
	am.feedConn = sc
	am.setPaused(true)
	reads := 0
	var poller *activity.Poller[fabricdata.FabricSnapshot]
	startFeed(am, &am.fabric.amFeed, sc.Server.Context(), "test Fabric panic", func(onSample func(fabricdata.FabricSnapshot), onError func(error)) amRunner {
		poller = activity.NewPoller(nil, func(context.Context) (*fabricdata.FabricSnapshot, error) {
			reads++
			if reads == 2 {
				panic("one failed manual refresh")
			}
			return &fabricdata.FabricSnapshot{}, nil
		}, onSample, onError)
		return poller
	}, am.applyFabricSnapshot)
	drainUntil(t, a, func() bool { return am.fabric.Snapshot != nil }, "initial paused sample")
	before := am.fabric.Snapshot
	poller.Trigger()
	drainUntil(t, a, func() bool { return !am.fabric.collecting }, "panic repair")
	am.setPaused(false)
	drainUntil(t, a, func() bool { return am.fabric.Snapshot != before }, "Continue after panic")
	if !am.fabric.collecting || am.fabric.paused {
		t.Fatal("Continue did not restart collection")
	}
}

func TestFabricLeftEdgePinSurvivesShrinkingWhenItsSourceRemains(t *testing.T) {
	am := newFabricActivityMonitor(t)
	from := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	s := fabricdata.FabricSnapshot{
		Window: fabricdata.FabricWindow{From: from, To: from.Add(24 * time.Hour), Interval: 5 * time.Minute},
		Times:  make([]time.Time, 288), Pools: []fabricdata.FabricPool{{Name: "SELECT", Usage: make([]float64, 288)}},
	}
	for i := range s.Times {
		s.Times[i] = from.Add(time.Duration(i) * s.Window.Interval)
	}
	s.Pools[0].Usage[0] = 100
	am.applyFabricSnapshot(s)
	am.SetBounds(0, 0, 180, 50)
	amRender(am, 180, 50)
	hit := am.hits[0]
	x, y := am.viewport().ToScreen(hit.Plot.X, hit.Plot.Y)
	amClick(am, x, y)
	if am.tooltip == nil {
		t.Fatal("no left-edge pin")
	}
	identity, physical := am.tooltip.Time, am.fabric.PinTime
	am.SetBounds(0, 0, 60, 50)
	rows := amRender(am, 60, 50)
	if am.tooltip == nil || am.tooltip.Time != identity || am.fabric.PinTime != physical {
		t.Fatal("shrinking dropped or changed a still-represented source identity")
	}
	_, axisY := am.viewport().ToScreen(0, am.hits[0].TimeRow.Y)
	if !strings.Contains(rows[axisY], from.Local().Format("15:04")) {
		t.Fatal("shrinking changed the axis callout away from its bucket")
	}
	am.showFabricPinDetails()
	if am.app.propsDialog().SelectedText() != from.Local().Format("02 Jan 15:04") {
		t.Fatal("shrinking changed Details source time")
	}
}

func TestFabricRefreshRetiresARetargetedDedicatedPool(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.conn.Opts.AuthMethod = config.AuthMethod(-1)
	old, _ := newGConnFabric(t, true,
		fakeResponse{match: "SELECT SYSUTCDATETIME(), DB_NAME()", cols: 2, rows: [][]driver.Value{{time.Now().UTC(), "master"}}})
	old.Opts.Database = "master"
	am.feedConn = old
	am.adopt(old)
	am.refreshFabric()
	drainUntil(t, am.app, func() bool { return !am.connecting }, "redial attempt")
	if am.feedConn != nil || old.Server.Context().Err() == nil || am.conn.Server.Context().Err() != nil ||
		slices.Contains(am.owned, old) || am.warehouse != "Warehouse A" {
		t.Fatal("refresh reused the wrong pool or retired Explorer instead")
	}
	fresh, _ := newGConnFabric(t, true,
		fakeResponse{match: "SELECT SYSUTCDATETIME(), DB_NAME()", cols: 2, rows: [][]driver.Value{{time.Now().UTC(), "Warehouse A"}}},
		fakeResponse{match: "queryinsights.sql_pool_insights", cols: 7},
		fakeResponse{match: "queryinsights.exec_requests_history", cols: 15})
	am.app.dialActivityMonitor(am, am.conn, func(_ context.Context, opts config.Connection, _ db.Role) (*db.ServerConn, error) {
		if opts.Database != "Warehouse A" {
			return nil, errors.New("redial lost the original warehouse")
		}
		fresh.Opts = opts
		return fresh, nil
	})
	drainUntil(t, am.app, func() bool { return am.fabric.Snapshot != nil }, "recovered warehouse read")
}

func TestFabricPoolDropdownChangesOnlyTheDisplayedPool(t *testing.T) {
	for _, width := range []int{240, 60} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.SetBounds(0, 0, width, 35)
			at := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
			s := fabricdata.FabricSnapshot{
				At: at, Window: fabricdata.FabricWindow{Interval: am.fabricInterval()},
				Times: []time.Time{at},
				Pools: []fabricdata.FabricPool{
					{Name: "SELECT", Usage: []float64{10}},
					{Name: "NONSELECT", Usage: []float64{20}},
					{Name: "SYSTEM", Usage: []float64{83}},
				},
				PoolRows: 3,
			}
			am.applyFabricSnapshot(s)
			amRender(am, width, 35)
			if len(am.hits) != 1 || am.hits[0].Title != "SELECT Pool Usage (%)" {
				t.Fatal("SELECT must be the only initial pool chart")
			}
			before := am.fabric.Snapshot
			interval := am.fabricInterval()
			open := func() {
				t.Helper()
				cell := am.fabric.PoolTools.Cells[0]
				x, y := cell.Rect.X+1, cell.Rect.Y
				if !am.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0)) {
					t.Fatal("pool dropdown is not reachable")
				}
				am.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
				if !am.app.contextMenu.OverlayActive() {
					t.Fatal("clicking the selected pool did not open its menu")
				}
			}
			cell := am.fabric.PoolTools.Cells[0]
			if cell.Label != "SELECT [v]" || cell.Rect.X <= am.fabric.PoolRect.X+core.DisplayWidth("Pool:") ||
				cell.Rect.Y <= am.tabRect.Y || cell.Rect.Y >= am.viewRect.Y {
				t.Fatalf("want Pool: label before a separate selected-pool dropdown: %+v", cell)
			}
			if !strings.Contains(amRender(am, width, 35)[cell.Rect.Y], "Pool:") {
				t.Fatal("Pool: label is not rendered before the dropdown")
			}
			open()
			items := am.app.contextMenu.Items()
			if len(items) != 3 {
				t.Fatalf("want only pool names, got %+v", items)
			}
			for i, name := range []string{"SELECT", "NONSELECT", "SYSTEM"} {
				if i == 0 {
					name = controls.ChoiceMark + name
				}
				if items[i].Label != name || items[i].Checked != nil {
					t.Fatalf("pool choice %d is not labelled/checked correctly", i)
				}
			}
			am.tooltip = &charts.Pin{}
			chooseMenuItem(t, am.app, "SYSTEM")
			amRender(am, width, 35)
			if len(am.hits) != 1 || am.hits[0].Title != "SYSTEM Pool Usage (%)" ||
				am.hits[0].Series[0].Values[0] != 83 || am.tooltip != nil {
				t.Fatal("choosing SYSTEM did not replace the chart and dismiss the old pin")
			}
			if am.fabric.Snapshot != before || am.fabricInterval() != interval ||
				am.fabric.HistoryIndex != 2 || am.fabric.rate() != 15*time.Minute {
				t.Fatal("pool selection reloaded or changed the source history")
			}
			am.applyFabricSnapshot(s)
			if v := am.buildFabricView(); len(v.Pools) != 1 || v.Pools[0].Name != "SYSTEM" {
				t.Fatal("refresh forgot the selected pool")
			}
			before = am.fabric.Snapshot
			amKey(am, tcell.KeyTab)
			amRender(am, width, 50)
			if am.tab != amTabFabricWarehouse || len(am.hits) != 3 {
				t.Fatal("pool choice changed the warehouse charts")
			}
			if len(am.fabric.PoolTools.Cells) != 0 || amRune(am, 'v') {
				t.Fatal("pool dropdown leaked into Warehouse Activity")
			}
			amKey(am, tcell.KeyBacktab)
			if !amRune(am, 'v') || !am.app.contextMenu.OverlayActive() {
				t.Fatal("V did not open the pool-only dropdown")
			}
			chooseMenuItem(t, am.app, "SYSTEM")
			if am.tab != amTabFabricPools || am.fabric.Snapshot != before {
				t.Fatal("returning to the selected pool failed or reloaded history")
			}
			s.Pools = s.Pools[:2]
			for _, poolErr := range []error{errors.New("temporary pool read failure"), nil} {
				s.PoolError = poolErr
				am.applyFabricSnapshot(s)
				if am.buildFabricView().Pools[0].Name != "SYSTEM" {
					t.Fatal("missing or failed source forgot the selected pool")
				}
				amRender(am, width, 35)
				hit := am.hits[0]
				x, y := am.viewport().ToScreen(hit.Plot.X, hit.Plot.Y)
				pin := am.pinTooltip(x, y)
				if pin == nil || pin.Rows[0].Value != "n/a" {
					t.Fatalf("unobserved pool manufactured an idle measurement: %+v", pin)
				}
			}
		})
	}
}

func TestFabricHeaderUsesProfileOrShortHost(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.conn.Opts.Server = "tcp:workspace.datawarehouse.fabric.microsoft.com,1433"
	am.conn.Opts.Name = am.conn.Opts.Server
	if got := am.buildFabricView().Header.Instance; got != "workspace" {
		t.Fatalf("header instance = %q, want short host", got)
	}
	am.conn.Opts.Profile = "finance-prod"
	am.app.cfg.AddOrUpdate(am.conn.Opts)
	if got := am.buildFabricView().Header.Instance; got != "finance-prod" {
		t.Fatalf("header instance = %q, want connection profile", got)
	}
	amRender(am, 110, 30)
	if err := am.app.cfg.SetProfile(am.conn.Opts.GeneratedName(), "renamed-prod", config.AllowRead); err != nil {
		t.Fatal(err)
	}
	if !amRowsContain(amRender(am, 110, 30), "renamed-prod (Fabric DW)") {
		t.Fatal("cached header did not pick up the current saved profile")
	}
	if err := am.app.cfg.SetProfile(am.conn.Opts.GeneratedName(), "", config.AllowRead); err != nil {
		t.Fatal(err)
	}
	if !amRowsContain(amRender(am, 110, 30), "workspace (Fabric DW)") {
		t.Fatal("cleared profile did not revert to the short host")
	}
}

func TestFabricPauseDuringDialHonorsOnlyExplicitRefresh(t *testing.T) {
	for _, refresh := range []bool{false, true} {
		t.Run(fmt.Sprint(refresh), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				am := newFabricActivityMonitor(t)
				sc, fake := newGConnFabric(t, true,
					fakeResponse{match: "SELECT SYSUTCDATETIME(), DB_NAME()", cols: 2,
						rows: [][]driver.Value{{time.Now(), "Warehouse A"}}},
					fakeResponse{match: "queryinsights.sql_pool_insights", cols: 7},
					fakeResponse{match: "queryinsights.exec_requests_history", cols: 15})
				release := make(chan struct{})
				am.app.dialActivityMonitor(am, am.conn,
					func(_ context.Context, opts config.Connection, _ db.Role) (*db.ServerConn, error) {
						<-release
						sc.Opts = opts
						return sc, nil
					})
				settle := func() {
					for range 3 {
						synctest.Wait()
						am.app.drainPending()
					}
				}
				settle()
				am.setPaused(true)
				if refresh {
					am.refreshFabric()
					am.refreshFabric()
				}
				close(release)
				settle()
				reads := func() int {
					n := 0
					for _, q := range fake.Queries() {
						if strings.Contains(q.Text, "SYSUTCDATETIME()") {
							n++
						}
					}
					return n
				}
				want := 0
				if refresh {
					want = 1
				}
				if got := reads(); got != want || !am.fabric.paused {
					t.Fatalf("paused dial completion: reads=%d, want %d; paused=%v", got, want, am.fabric.paused)
				}
				if !refresh {
					am.setPaused(false)
					settle()
					if got := reads(); got != 1 {
						t.Fatalf("Continue made %d reads, want one", got)
					}
				}
				am.Close()
				settle()
			})
		})
	}
}

func TestFabricHiddenLoadStopsOnlyAnimation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		sc, fake := newGConnFabric(t, true,
			fakeResponse{match: "SELECT SYSUTCDATETIME(), DB_NAME()", cols: 2,
				rows: [][]driver.Value{{time.Now(), "dw"}}, block: release},
			fakeResponse{match: "queryinsights.sql_pool_insights", cols: 7},
			fakeResponse{match: "queryinsights.exec_requests_history", cols: 15})
		sc.Opts.Database = "dw"
		a := newTestApp()
		am := NewActivityMonitor(a, sc)
		a.panels.AddPanel(am)
		am.SetBounds(0, 0, 110, 30)
		defer am.Close()
		scr := &eventQScreen{Screen: tuikittest.NewScreen(110, 30), q: make(chan tcell.Event, 128)}
		a.wake.SetScreen(scr)
		drain := func() int {
			n := 0
			for {
				select {
				case <-scr.q:
					n++
					a.drainPending()
				default:
					return n
				}
			}
		}
		am.startCollector(sc)
		synctest.Wait()
		a.drainPending()
		synctest.Wait()
		drain()
		tick := func() int {
			time.Sleep(widgets.SpinnerDots3.Interval())
			synctest.Wait()
			return drain()
		}
		if tick() != 1 {
			t.Fatal("visible loading did not wake the event loop")
		}
		token := am.fabric.Loading
		am.SetActive(false)
		synctest.Wait()
		drain()
		for range 3 {
			if tick() != 0 {
				t.Fatal("hidden loading still wakes the event loop")
			}
		}
		if am.fabric.Loading != token || !am.fabric.collecting {
			t.Fatal("hiding the panel replaced or stopped its read")
		}
		select {
		case <-token:
			t.Fatal("hiding canceled the load")
		default:
		}
		am.SetActive(true)
		synctest.Wait()
		if tick() != 1 {
			t.Fatal("reactivating loading did not restart animation")
		}
		reads := 0
		for _, q := range fake.Queries() {
			if strings.Contains(q.Text, "SYSUTCDATETIME()") {
				reads++
			}
		}
		if reads != 1 {
			t.Fatalf("visibility changes started %d reads, want one", reads)
		}
		am.Close()
		synctest.Wait()
		a.drainPending()
	})
}

func BenchmarkFabricPinnedCachedRedraw(b *testing.B) {
	fake := gosmotest.New(b)
	fake.Info.EngineEdition = gosmo.EngineAzureSynapseSrvls
	sc := &db.ServerConn{Server: fake.Server()}
	sc.Opts.Database = "dw"
	am := NewActivityMonitor(newTestApp(), sc)
	defer am.Close()
	am.SetBounds(0, 0, 110, 30)
	at := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	s := fabricdata.FabricSnapshot{Window: fabricdata.FabricWindow{Interval: 5 * time.Minute}}
	values := make([]float64, 288)
	for i := range values {
		values[i] = float64(i % 100)
		s.Times = append(s.Times, at.Add(time.Duration(i)*s.Window.Interval))
	}
	s.Pools = []fabricdata.FabricPool{{Name: "SELECT", Usage: values}}
	am.applyFabricSnapshot(s)
	screen := core.NewBuffer(110, 30)
	am.Draw(screen)
	hit := am.hits[0]
	x, y := am.viewport().ToScreen(hit.Plot.Right()-1, hit.Plot.Y)
	am.tooltip = am.pinTooltip(x, y)
	if am.tooltip == nil {
		b.Fatal("fixture did not pin the chart")
	}
	am.Draw(screen)
	b.ReportAllocs()
	for b.Loop() {
		am.Draw(screen)
	}
}

func TestFabricLoadingFollowsActualReads(t *testing.T) {
	for _, outcome := range []string{"empty", "failure", "cancel"} {
		t.Run(outcome, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				releaseRead := sync.OnceFunc(func() { close(release) })
				defer releaseRead()
				now := time.Now()
				var readErr error
				if outcome == "failure" {
					readErr = errors.New("test read denied")
				}
				sc, inst := newGConnFabric(t, true,
					fakeResponse{match: "SELECT SYSUTCDATETIME(), DB_NAME()", cols: 2,
						rows: [][]driver.Value{{now, "dw"}}, block: release, err: readErr},
					fakeResponse{match: "queryinsights.sql_pool_insights", cols: 7},
					fakeResponse{match: "queryinsights.exec_requests_history", cols: 15})
				sc.Opts.Database = "dw"
				a := newTestApp()
				am := NewActivityMonitor(a, sc)
				a.panels.AddPanel(am)
				am.SetBounds(0, 0, 110, 30)
				defer am.Close()
				am.startCollector(sc)
				synctest.Wait()
				a.drainPending()
				before := amRender(am, 110, 30)
				canvas := am.canvas
				if !amRowsContain(before, "Loading") {
					t.Fatal("blocked first read shows empty graphs without a loading indicator")
				}
				time.Sleep(widgets.SpinnerDots3.Interval())
				synctest.Wait()
				a.drainPending()
				after := amRender(am, 110, 30)
				if strings.Join(before, "\n") == strings.Join(after, "\n") || am.canvas != canvas {
					t.Fatal("loading does not animate independently of the cached chart canvas")
				}
				if outcome == "cancel" {
					am.Close()
				} else {
					releaseRead()
				}
				synctest.Wait()
				a.drainPending()
				if amRowsContain(amRender(am, 110, 30), "Loading") {
					t.Fatal("loading continues after the read finished or was canceled")
				}
				switch outcome {
				case "empty":
					if am.fabric.Snapshot == nil || !amRowsContain(amRender(am, 110, 30), "No pool rows") {
						t.Fatal("an empty completed read is not distinguished from loading")
					}
					am.setTab(amTabFabricWarehouse)
					if !amRowsContain(amRender(am, 110, 30), "No completed requests") {
						t.Fatal("empty warehouse history is not identified")
					}
					am.setPaused(true)
					synctest.Wait()
					refresh := make(chan struct{})
					releaseRefresh := sync.OnceFunc(func() { close(refresh) })
					defer releaseRefresh()
					inst.Rescript([]fakeResponse{
						{match: "SELECT SYSUTCDATETIME(), DB_NAME()", cols: 2,
							rows: [][]driver.Value{{now, "dw"}}, block: refresh},
						{match: "queryinsights.sql_pool_insights", cols: 7},
						{match: "queryinsights.exec_requests_history", cols: 15},
					})
					before := am.fabric.Snapshot
					am.refreshFabric()
					synctest.Wait()
					a.drainPending()
					if !amRowsContain(amRender(am, 110, 30), "Loading") ||
						am.fabric.Snapshot != before || !am.fabric.paused {
						t.Fatal("paused refresh must show loading while retaining its current data")
					}
					releaseRefresh()
					synctest.Wait()
					a.drainPending()
					if amRowsContain(amRender(am, 110, 30), "Loading") ||
						am.fabric.Snapshot == before || !am.fabric.paused {
						t.Fatal("finished manual refresh did not stop loading and stay paused")
					}
				case "failure":
					if !amRowsContain(amRender(am, 110, 30), "test read denied") {
						t.Fatal("failed first read does not show its error")
					}
				}
				am.Close()
				synctest.Wait()
				a.drainPending()
			})
		})
	}
}

func TestFabricLoadingReplacementAndCloseStopTheRightClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		am := newFabricActivityMonitor(t)
		finishOld := am.fabric.BeginLoad(t.Context())
		am.app.drainPending()
		old := am.fabric.Loading
		finishCurrent := am.fabric.BeginLoad(t.Context())
		defer finishCurrent()
		am.app.drainPending()
		current := am.fabric.Loading
		if current == nil || current == old {
			t.Fatal("new load did not replace the progress token")
		}
		select {
		case <-old:
		default:
			t.Fatal("superseded animation clock was not stopped")
		}
		finishOld()
		am.app.drainPending()
		if am.fabric.Loading != current {
			t.Fatal("old completion cleared a newer loading indicator")
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		finishCanceled := am.fabric.BeginLoad(ctx)
		finishCanceled()
		am.app.drainPending()
		if am.fabric.Loading != current {
			t.Fatal("an already-canceled load replaced the active indicator")
		}
		am.Close()
		select {
		case <-current:
		default:
			t.Fatal("closing the panel left its animation clock running")
		}
		if am.fabric.Loading != nil {
			t.Fatal("closed monitor still claims to load")
		}
		synctest.Wait()
	})
}

func TestFabricPoolPinDetailsDoNotCollideWithWarehouseGroups(t *testing.T) {
	for i, name := range []string{"CPU", "IO", "Cache"} {
		t.Run(name, func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.fabric.Pool = name
			at := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
			am.fabric.Snapshot = &fabricdata.FabricSnapshot{
				Window: fabricdata.FabricWindow{Interval: am.fabricInterval()},
				Times:  []time.Time{at},
				Pools:  []fabricdata.FabricPool{{Name: name, Usage: []float64{25}}},
				CPU:    []fabricdata.FabricSeries{{Name: name, Values: []float64{2}}},
				Remote: []float64{1}, Disk: []float64{2}, Memory: []float64{3}, Cache: []float64{50},
				Details: [][]fabricdata.FabricDetail{{
					{Group: "pool:" + name, Label: "Pool diagnostic", Value: "pool source"},
					{Group: name, Label: "Warehouse diagnostic", Value: "request source"},
				}},
			}
			for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
				am.setTab(tab)
				amRender(am, 110, 50)
				hit := am.hits[0]
				want, other := "Pool diagnostic", "Warehouse diagnostic"
				if tab == amTabFabricWarehouse {
					hit = am.hits[i]
					want, other = other, want
				}
				x, y := am.viewport().ToScreen(hit.Plot.X, hit.Plot.Y)
				pin := am.pinTooltip(x, y)
				if pin == nil {
					t.Fatal("chart did not produce a pin")
				}
				found := false
				for _, row := range pin.Rows {
					if row.Label == other {
						t.Fatalf("%s pin contains another source's diagnostic", hit.Title)
					}
					found = found || row.Label == want
				}
				if !found {
					t.Fatalf("%s pin lost its source diagnostic", hit.Title)
				}
			}
		})
	}
}

func TestFabricDataReadPinKeepsAmountsAndIODetails(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.setTab(amTabFabricWarehouse)
	at := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	am.fabric.Snapshot = &fabricdata.FabricSnapshot{
		Window: fabricdata.FabricWindow{From: at, To: at.Add(15 * time.Minute), Interval: 15 * time.Minute},
		Times:  []time.Time{at},
		Remote: []float64{17}, Disk: []float64{3}, Memory: []float64{5}, Cache: []float64{20},
		Details: [][]fabricdata.FabricDetail{{
			{Group: "IO", Label: "Read estimate", Value: "Uniform over execution"},
			{Group: "CPU", Label: "CPU only", Value: "Not a read detail"},
		}},
	}
	if rows := amRender(am, 110, 50); !amRowsContain(rows, "Data Read (MB)") {
		t.Fatal("data-read chart does not identify an amount in MB")
	}
	hit := am.hits[1]
	x, y := am.viewport().ToScreen(hit.Plot.X, hit.Plot.Y)
	pin := am.pinTooltip(x, y)
	if pin == nil || pin.Chart != "Data Read (MB)" || len(pin.Rows) < 3 {
		t.Fatalf("missing data-read pin: %+v", pin)
	}
	for i, want := range []string{"17", "3.0", "5.0"} {
		if pin.Rows[i].Value != want {
			t.Fatalf("read amount changed to a rate or average: %+v", pin.Rows)
		}
	}
	palette := theme.Active()
	if pin.Rows[0].Color != palette.ChartBlue || pin.Rows[1].Color != palette.ChartYellow ||
		pin.Rows[2].Color != palette.ChartPurple {
		t.Fatal("remote, disk and memory readouts must use the shared blue, yellow and purple roles")
	}
	found := false
	for _, row := range pin.Rows {
		found = found || row.Label == "Read estimate" && row.Value == "Uniform over execution"
		if row.Label == "CPU only" {
			t.Fatal("data-read pin contains CPU-only details")
		}
	}
	if !found {
		t.Fatal("renamed chart lost its IO estimation details")
	}
	hit = am.hits[2]
	x, y = am.viewport().ToScreen(hit.Plot.X, hit.Plot.Y)
	pin = am.pinTooltip(x, y)
	if pin == nil || len(pin.Rows) == 0 || pin.Rows[0].Color != palette.ChartGreen {
		t.Fatalf("memory cache hit must use green: %+v", pin)
	}
}

// A pin's time-axis callout names the same bucket as its readout. The clicked
// column's instant (PinTime) lies inside its bucket on an expanded plot and in
// a later bucket on a compressed one, so a callout taken from it read 10:54
// against the readout's 02 Dec 10:50. Every plot column is pinned and the
// rendered row is read; both windows straddle Europe/Berlin's fall-back, where
// a local clock repeats.
func TestFabricPinCalloutMatchesReadoutOnEveryColumn(t *testing.T) {
	const child = "GOSSMS_TEST_FABRIC_CALLOUT"
	if os.Getenv(child) != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestFabricPinCalloutMatchesReadoutOnEveryColumn$", "-test.timeout=120s")
		cmd.Env = append(os.Environ(), child+"=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("isolated callout fixture: %v\n%s", err, output)
		}
		return
	}
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	time.Local = zone
	for _, tc := range []struct {
		name    string
		history int
		buckets int
		from    time.Time
	}{
		{"1 h expanded", 0, 12, time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC)},
		{"24 h compressed", 2, 288, time.Date(2026, 10, 24, 13, 0, 0, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.setFabricHistory(tc.history)
			interval := 5 * time.Minute
			s := fabricdata.FabricSnapshot{
				Window: fabricdata.FabricWindow{From: tc.from, To: tc.from.Add(time.Duration(tc.buckets) * interval), Interval: interval},
				Times:  make([]time.Time, tc.buckets),
				Pools:  []fabricdata.FabricPool{{Name: "SELECT", Usage: make([]float64, tc.buckets)}},
			}
			for i := range s.Times {
				s.Times[i] = tc.from.Add(time.Duration(i) * interval)
				s.Pools[0].Usage[i] = float64(i%7 + 1)
			}
			am.applyFabricSnapshot(s)
			const w, h = 120, 50
			amRender(am, w, h)
			plot := am.hits[0].Plot
			pinned, disagreed := 0, 0
			for col := plot.X; col < plot.Right(); col++ {
				am.tooltip = nil
				x, y := am.viewport().ToScreen(col, plot.Y)
				amClick(am, x, y)
				if am.tooltip == nil {
					continue
				}
				rows := amRender(am, w, h)
				p := am.tooltip
				if p == nil || len(p.Caption) < 5 {
					t.Fatalf("column %d: pin lost or uncaptioned: %+v", col, p)
				}
				want := p.Caption[len(p.Caption)-5:]
				rowX, rowY := am.viewport().ToScreen(p.TimeRow.X, p.TimeRow.Y)
				px, _ := am.viewport().ToScreen(p.Col, p.TimeRow.Y)
				at := min(max(px-2, rowX), rowX+p.TimeRow.W-5)
				line := []rune(rows[rowY])
				if got := string(line[at : at+5]); got != want {
					disagreed++
					if disagreed <= 3 {
						t.Errorf("column %d: callout %q, readout %q", col, got, p.Caption)
					}
				}
				pinned++
			}
			if pinned < plot.W {
				t.Errorf("pinned %d of %d plot columns", pinned, plot.W)
			}
			if disagreed > 0 {
				t.Errorf("%d of %d columns disagree", disagreed, pinned)
			}
		})
	}
}
