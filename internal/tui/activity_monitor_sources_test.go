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

func fabricTestPool(name string, times []time.Time, usage ...float64) fabricdata.FabricPool {
	available := make([]float64, len(usage))
	for i := range available {
		available[i] = 100
	}
	return fabricdata.FabricPool{Name: name, Times: times, Usage: usage, Used: usage,
		Available: available, CacheVnodes: make([]bool, len(usage))}
}

func TestNativeMonitorRefreshHeadingUpdatesOnPostedSamples(t *testing.T) {
	for _, tab := range []amTab{amTabHistory, amTabSample, amTabTempDB, amTabWaits, amTabInstance} {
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
				want := "Refresh time: " + at.Local().Format("15:04:05 -07:00")
				if row := scr.Row(am.rect.Y); !strings.Contains(row, want) {
					t.Fatalf("new sample left a stale refresh heading: want %q in %q", want, row)
				}
			}
		})
	}
}

func TestMonitorInitialLoadingClockStopsWithItsVisibleLoad(t *testing.T) {
	for _, outcome := range []string{"sample", "error", "stop", "inactive", "close"} {
		t.Run(outcome, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				am := newTestActivityMonitor(130, 30)
				am.app.panels.AddPanel(am)
				am.app.focusPanels()
				am.SetBounds(0, 0, 130, 30)
				defer am.Close()
				scr := &eventQScreen{Screen: tuikittest.NewScreen(130, 30), q: make(chan tcell.Event, 8)}
				am.app.wake.SetScreen(scr)
				r := &fabricRunnerTest{started: make(chan struct{})}
				var report func(error)
				startFeed(am, &am.act, t.Context(), "test first load",
					func(emit func(int), onError func(error)) amRunner {
						r.emit, report = emit, onError
						return r
					}, func(int) { am.applySample(activity.Sample{At: time.Now()}) })
				synctest.Wait()
				clock := am.loadingDone
				if clock == nil {
					t.Fatal("the active initial load has no animation clock")
				}
				if !am.refreshRect.IsZero() {
					t.Fatal("Refresh appeared before the first successful load time")
				}
				time.Sleep(widgets.SpinnerDots3.Interval())
				synctest.Wait()
				select {
				case <-scr.q:
				default:
					t.Fatal("the spinner did not wake the idle UI")
				}
				switch outcome {
				case "sample":
					r.emit(1)
					am.app.drainPending()
					if am.refreshRect.IsZero() ||
						!strings.Contains(amRender(am, 130, 30)[0], "Refresh time: ") {
						t.Fatal("first success did not show Refresh with its stored time")
					}
				case "error":
					report(errors.New("read failed"))
					am.app.drainPending()
				case "stop":
					am.act.cancel()
					synctest.Wait()
					am.app.drainPending()
				case "inactive":
					am.SetActive(false)
				case "close":
					am.Close()
				}
				select {
				case <-clock:
				default:
					t.Fatalf("%s left the animation clock running", outcome)
				}
			})
		})
	}
}

func newFabricActivityMonitor(t *testing.T) *ActivityMonitor {
	t.Helper()
	sc := fabricConn(t)
	sc.Opts.Database = "Warehouse A"
	am := NewActivityMonitor(newTestApp(), sc)
	am.app.panels.AddPanel(am)
	am.app.focusPanels()
	am.SetBounds(0, 0, 110, 30)
	t.Cleanup(am.Close)
	return am
}

func TestFabricRefreshButtonWaitsForSuccessfulSnapshot(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.feedError(&am.fabric.amFeed, errors.New("first read failed"))
	if !am.refreshRect.IsZero() {
		t.Fatal("an unread Fabric source already offers the Refresh button")
	}
	am.applyFabricSnapshot(fabricdata.FabricSnapshot{At: time.Now()})
	for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
		am.setTab(tab)
		if am.refreshRect.IsZero() ||
			!strings.Contains(amRender(am, 110, 30)[0], "Refresh time: ") {
			t.Fatal("loaded Fabric tabs must share the Refresh button and successful time")
		}
	}
}

func clickFabricTool(t *testing.T, am *ActivityMonitor, label string) {
	t.Helper()
	cells := am.tools.Cells
	if label == "Refresh" {
		cells = am.refreshTools.Cells
	}
	for _, cell := range cells {
		if cell.Label != label {
			continue
		}
		r := cell.Rect
		if r.IsZero() {
			r = am.tools.More.Rect
			if r.IsZero() {
				t.Fatalf("toolbar control %q is unreachable", label)
			}
			am.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.Button1, 0))
			am.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.ButtonNone, 0))
			chooseMenuItem(t, am.app, label)
		} else {
			am.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.Button1, 0))
			am.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.ButtonNone, 0))
		}
		return
	}
	t.Fatalf("toolbar lacks %q", label)
}

func TestMonitorRefreshTimeMatchesAcrossEngines(t *testing.T) {
	native := newTestActivityMonitor(160, 40)
	defer native.Close()
	native.app.panels.AddPanel(native)
	native.SetBounds(0, 0, 160, 40)
	fabric := newFabricActivityMonitor(t)
	at := time.Date(2026, 12, 4, 12, 30, 45, 0, time.FixedZone("source", 5*3600+45*60))
	native.applySample(activity.Sample{At: at})
	native.applyTempDBSample(activity.TempDBSample{At: at})
	native.applyInstanceSample(amInstanceSample{At: at})
	native.blk.sampleAt, native.sess.sampleAt = at, at
	fabric.applyFabricSnapshot(fabricdata.FabricSnapshot{At: at.UTC()})
	fabric.blk.sampleAt = at
	want := "Refresh time: " + at.Local().Format("15:04:05 -07:00")
	for _, am := range []*ActivityMonitor{native, fabric} {
		for _, tab := range am.visibleTabs() {
			am.tab = tab
			am.SetBounds(0, 0, 160, 40)
			rows := amRender(am, 160, 40)
			if !strings.Contains(rows[am.rect.Y], want) {
				t.Fatalf("%s: refresh time differs from the shared local clock: %q", amTabLabels[tab], rows[am.rect.Y])
			}
			if am == native && ((am.procTab() == nil && am.header().SampleTime != at.Format("15:04:05")) ||
				(tab == amTabSample && am.bucketTime(0) != native.history.Times[len(native.history.Times)-1])) {
				t.Fatal("refresh heading formatting changed native chart/pin clock labels")
			}
		}
	}
}

func TestFabricSharedHeadingPrecedesBothTabsAndStaysVisible(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.conn.Opts.Server = "workspace.datawarehouse.fabric.microsoft.com"
	am.SetBounds(3, 2, 110, 30)
	rows := amRender(am, 116, 35)
	if labels := am.tabBar().Labels; strings.Join(labels, ",") != "Pool Activity,Warehouse Activity,Block" {
		t.Fatalf("want Fabric dashboards and Block below the heading, got %v", labels)
	}
	for _, want := range []string{"workspace (Fabric DW)"} {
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
	for _, duplicate := range []string{"Warehouse:", "History:", "Bucket:", "Refresh rate:"} {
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

func TestFabricSharedControlsFollowTabsAndPoolStaysLocal(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.SetBounds(3, 2, 240, 30)
	for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
		am.setTab(tab)
		spacerY := am.tabRect.Y - 1
		if am.tabRect.Y != am.fabric.HeaderRect.Bottom()+1 || am.toolRect.Y != am.tabRect.Y+1 ||
			am.fabric.PoolPicker.Bounds().Y != am.toolRect.Y+1 || am.contentRect.Y != am.fabric.NoteRect.Bottom() {
			t.Fatal("want heading, dark spacer, tabs, shared controls, optional pool row, charts")
		}
		if (am.fabric.PoolPicker.Bounds().H == 1) != (tab == amTabFabricPools) {
			t.Fatal("pool control row must exist only on Pool Activity")
		}
		c := core.NewBuffer(246, 34)
		c.Fill('!', theme.StylePanel())
		am.Draw(c)
		bar := am.tabBar()
		for i, segments := range bar.Segments() {
			if i == bar.Active {
				continue
			}
			_, style, _ := c.Get(segments[0].X, am.tabRect.Y)
			_, above, _ := c.Get(segments[0].X, spacerY)
			if style.GetBackground() != above.GetBackground() || style.GetBackground() != theme.StyleTabGroupBar().GetBackground() {
				t.Fatal("inactive tab and spacer must match the shared toolbar's background")
			}
		}
		for x := am.rect.X; x < am.rect.Right(); x++ {
			text, style, _ := c.Get(x, spacerY)
			if text != " " || style != theme.StyleTabGroupBar() {
				t.Fatal("shared controls and tabs must be separated by one empty toolbar-background row")
			}
		}
		if row := c.Rows()[am.toolRect.Y]; !strings.Contains(row, "History: "+amFabricHistoryLabels[am.fabric.HistoryIndex]) {
			t.Fatalf("history controls are missing below %s: %q", amTabLabels[tab], row)
		}
		clickFabricTool(t, am, "History: "+amFabricHistoryLabels[am.fabric.HistoryIndex]+" [v]")
		chooseMenuItem(t, am.app, "6 h")
		if amFabricHistories[am.fabric.HistoryIndex] != 6*time.Hour {
			t.Fatal("history dropdown below tabs does not respond to clicks")
		}
	}
}

func TestFabricPoolCapacityUsesReportedMetadataAndSharedHeading(t *testing.T) {
	am := newFabricActivityMonitor(t)
	at := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		capacity string
		want     string
	}{
		{"F64", "F64"},
		{"F128", "F128"},
		{"", "N/A"},
	} {
		am.applyFabricSnapshot(fabricdata.FabricSnapshot{
			Window: fabricdata.FabricWindow{From: at, To: at.Add(5 * time.Minute), Interval: 5 * time.Minute},
			At:     at, Times: []time.Time{at}, WorkspaceCapacity: tc.capacity,
			Pools: []fabricdata.FabricPool{fabricTestPool("SELECT", []time.Time{at}, 25)},
			CPU:   []fabricdata.FabricSeries{{Name: "SELECT", Values: []float64{1}}}, PoolRows: 1, RequestRows: 1,
		})
		for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
			am.setTab(tab)
			c := core.NewBuffer(110, 30)
			am.Draw(c)
			want := "Warehouse: Warehouse A"
			if tab == amTabFabricPools {
				want = "Pool capacity: " + tc.want
			}
			if !strings.Contains(c.Rows()[am.viewport().View.Y], want) {
				t.Fatalf("%v: wrong capacity or section position: %v", tab, c.Rows())
			}
			if _, style, _ := c.Get(am.viewport().View.X, am.viewport().View.Y); style != theme.StyleChartSection() {
				t.Fatal("pool and warehouse headings must use the same section surface")
			}
			if tab == amTabFabricWarehouse && amRowsContain(c.Rows(), "Pool capacity:") {
				t.Fatal("pool capacity heading leaked into Warehouse Activity")
			}
		}
	}
}

func TestFabricHistoryNoteStaysBelowDropdownAndClearOfPoolPicker(t *testing.T) {
	saved := *theme.Active()
	defer theme.SetPalette(saved)
	am := newFabricActivityMonitor(t)
	am.fabric.sampleTime = "12:34:56 +01:00"
	for _, p := range []theme.Palette{theme.Default, theme.Light, theme.MC, theme.MCRetro, theme.Classic, theme.Norton} {
		theme.SetPalette(p)
		for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
			am.setTab(tab)
			for _, width := range []int{32, 60, 110, 160} {
				am.SetBounds(3, 2, width, 30)
				c := core.NewBuffer(width+6, 34)
				c.Fill('!', theme.StylePanel())
				am.Draw(c)
				note := am.fabric.NoteRect
				if note.Y != am.toolRect.Bottom() || note.Bottom() > am.contentRect.Y ||
					note.Right() >= am.rect.Right() || (am.fabric.PoolPicker.Bounds().H == 1 && am.fabric.PoolPicker.Bounds().Right() >= note.X) {
					t.Fatal("history note is not directly below controls or overlaps the pool picker")
				}
				metadata := strings.Join(c.Rows()[am.rect.Y:am.fabric.HeaderRect.Bottom()], "\n")
				if strings.Contains(metadata, "excluded") || strings.Contains(metadata, "local;") {
					t.Fatal("ingestion note is still in the top heading")
				}
				if width >= 60 && !strings.Contains(c.Rows()[note.Y], fabricui.HistoryNote) {
					t.Fatal("history note is missing below the toolbar")
				}
				// A note squeezed narrower than its text says it was cut ("…")
				// instead of ending mid-word as if that were the whole note.
				if full := core.DisplayWidth(fabricui.HistoryNote); note.W > 1 && note.W < full {
					want := core.Truncate(fabricui.HistoryNote, note.W)
					if got := string([]rune(c.Rows()[note.Y])[note.X:note.Right()]); got != want {
						t.Fatalf("width %d: narrow history note = %q, want %q", width, got, want)
					}
				}
				for _, cell := range am.tools.Cells {
					if strings.HasPrefix(cell.Label, "History:") && !cell.Rect.IsZero() &&
						note.W == core.DisplayWidth(fabricui.HistoryNote) && note.X != cell.Rect.X+1 {
						t.Fatal("visible history dropdown and its note do not share a text column")
					}
				}
				for x := note.X; x < note.Right(); x++ {
					if _, style, _ := c.Get(x, note.Y); style != theme.On(p.PanelBg, p.TextDim) {
						t.Fatal("history note does not use readable text paired with the panel surface")
					}
				}
				if tab == amTabFabricPools {
					am.fabric.Pool = strings.Repeat("Long pool ", 20)
					am.buildTools()
					am.Draw(c)
					if am.fabric.PoolPicker.Row.Cells[0].Rect.Right() > am.fabric.NoteRect.X {
						t.Fatal("a long pool name overlaps the history note")
					}
					am.fabric.Pool = "SELECT"
					am.buildTools()
				}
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
	for _, p := range []theme.Palette{theme.Default, theme.Light, theme.MC, theme.MCRetro, theme.Classic, theme.Norton} {
		theme.SetPalette(p)
		sql := core.NewBuffer(160, 30)
		native.Draw(sql)
		poolBarStyle := theme.StylePanel()
		poolPrefixStyle := theme.On(p.PanelBg, p.TextDim)
		barStyle := theme.StyleTabGroupBar()
		toolbarStyle := theme.StyleMenuBar()
		prefixStyle := theme.StyleMenuDim()
		activeTab := theme.StyleTitleActive()
		if p.TabGroupAsTabBar {
			toolbarStyle, prefixStyle, activeTab = theme.StyleTabBar(), theme.StyleTabBar(), theme.StyleTabBarActive()
		}
		if barStyle.GetBackground() != native.tabBar().BarView().BarStyle.GetBackground() {
			t.Fatal("Fabric chrome must reuse the native tab background")
		}
		_, selectedStyle, _ := sql.Get(native.tools.Cells[native.act.rateIdx].Rect.X+1, native.toolRect.Y)
		_, cellStyle, _ := sql.Get(native.tools.Cells[len(native.tools.Cells)-1].Rect.X+1, native.toolRect.Y)
		// The pool row is not tab chrome: under TabGroupAsTabBar its cells keep
		// ToolRow.Draw's own chip.
		poolCellStyle := cellStyle
		if p.TabGroupAsTabBar && p.ToolCellsAsTabs {
			poolCellStyle = theme.StyleMenuBar()
		}
		for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
			am.setTab(tab)
			for _, width := range []int{32, 110} {
				am.SetBounds(3, 2, width, 30)
				c := core.NewBuffer(width+6, 34)
				c.Fill('!', theme.StylePanel())
				am.Draw(c)
				titleStyle := theme.StylePanelTitle(am.active)
				if _, style, _ := c.Get(am.fabric.HeaderRect.X+1, am.fabric.HeaderRect.Y); style != titleStyle {
					t.Fatal("Fabric server name does not use emphasis matched to its shared background")
				}
				bar := am.tabBar()
				for i, segments := range bar.Segments() {
					want := barStyle
					if i == bar.Active {
						want = activeTab
					}
					_, style, _ := c.Get(segments[0].X, am.tabRect.Y)
					if style.GetBackground() != want.GetBackground() || style.GetForeground() != want.GetForeground() {
						t.Fatal("tab colors do not follow the current theme's base/active surfaces")
					}
				}
				for x := am.rect.X; x < am.rect.Right(); x++ {
					for _, y := range []int{am.fabric.HeaderRect.Y, am.tabRect.Y - 1} {
						if am.refreshTools.CellAt(x, y) >= 0 {
							continue
						}
						want := barStyle
						if y == am.fabric.HeaderRect.Y {
							want = titleStyle
						}
						if _, style, _ := c.Get(x, y); style.GetBackground() != want.GetBackground() {
							t.Fatal("the title row must use its panel style; lower chrome must keep the shared background")
						}
					}
					poolRect := am.fabric.PoolPicker.Bounds()
					if poolRect.H == 1 {
						_, style, _ := c.Get(x, poolRect.Y)
						want := poolBarStyle
						if am.fabric.PoolPicker.Row.CellAt(x, poolRect.Y) >= 0 {
							want = poolCellStyle
						} else if am.fabric.PoolPicker.Row.PrefixShown(poolRect) &&
							x > poolRect.X && x <= poolRect.X+core.DisplayWidth("Pool:") {
							want = poolPrefixStyle
						} else if am.fabric.NoteRect.Contains(x, poolRect.Y) {
							want = poolPrefixStyle
						}
						if style != want {
							t.Fatalf("%s width %d: pool row differs from tab content at column %d",
								amTabLabels[tab], width, x)
						}
					}
					want := toolbarStyle
					if i := am.tools.CellAt(x, am.toolRect.Y); i >= 0 {
						want = cellStyle
						if am.tools.Cells[i].Selected {
							want = selectedStyle
						}
					} else if am.tools.More.Rect.Contains(x, am.toolRect.Y) {
						want = cellStyle
					} else if am.tools.PrefixShown(am.toolRect) && x > am.toolRect.X && x <= am.toolRect.X+core.DisplayWidth(am.toolPrefix) {
						want = prefixStyle
					}
					if _, style, _ := c.Get(x, am.toolRect.Y); style != want &&
						!(x >= am.tools.TextEnd() && style == prefixStyle) {
						t.Fatalf("shared toolbar text/background differs at %s width %d column %d: got %v, want %v",
							amTabLabels[tab], width, x, style, want)
					}
				}
				wantContent := theme.StyleChartSection()
				if _, style, _ := c.Get(am.viewport().View.X, am.viewport().View.Y); style != wantContent {
					t.Fatal("tab content lost its separate panel surface")
				}
				heading := c.Row(am.rect.Y)
				am.fabric.Loading = make(chan struct{})
				am.Draw(c)
				if c.Row(am.rect.Y) != heading ||
					strings.TrimSpace(c.Row(am.rect.Y + 1)[am.rect.X:am.rect.Right()]) != "" {
					t.Fatal("loading must preserve the title and empty spacer")
				}
				if width >= 110 && !strings.Contains(c.Row(am.toolRect.Y), "Loading") {
					t.Fatal("loading text must appear in the toolbar")
				}
				am.fabric.Loading = nil
			}
		}
	}
}

func TestFabricMonitorHasOnlyApplicableTabsAndControls(t *testing.T) {
	am := newFabricActivityMonitor(t)
	if am.tab != amTabFabricPools || strings.Join(tabLabels(am), ",") != "Pool Activity,Warehouse Activity,Block" {
		t.Fatalf("initial tab = %v, visible tabs = %v", am.tab, tabLabels(am))
	}
	for _, tab := range amAllTabs {
		if tab == amTabBlock {
			continue // its read-only activation is exercised separately
		}
		am.setTab(tab)
		if !am.tab.fabricTab() {
			t.Fatalf("switched Fabric to unsupported %s", amTabLabels[tab])
		}
	}
	am.setTab(amTabFabricPools)
	if am.feed() != &am.fabric.amFeed || len(am.feeds()) != 1 {
		t.Fatal("Fabric dispatches to a native collector")
	}
	for _, text := range []string{"Pool Activity", "SELECT Pool Usage (%)", "SELECT Pool Vnodes Used"} {
		if !amRowsContain(amRender(am, 110, 30), text) {
			t.Errorf("missing %s from Fabric canvas", text)
		}
	}
	if len(am.canvas().PlotHits()) != 2 {
		t.Fatal("Pool Activity must show both charts for only the selected pool")
	}
	if amRowsContain(amRender(am, 110, 30), "CPU Allocation") {
		t.Fatal("warehouse charts leaked into the pool tab")
	}
	am.setTab(amTabFabricWarehouse)
	if rows := amRender(am, 110, 30); !amRowsContain(rows, "CPU Allocation") ||
		amRowsContain(rows, "Pool Usage (%)") {
		t.Fatal("warehouse tab did not isolate its charts")
	}
	for _, want := range []string{"5 min", "15 min", "30 min", "History: 24 h [v]"} {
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

func TestFabricRefreshButtonsDoNotRepeatRateInHeading(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.fabric.sampleTime = "12:34:56 +01:00"
	for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
		am.setTab(tab)
		for _, label := range []string{"5 min", "15 min", "30 min"} {
			clickFabricTool(t, am, label)
			rows := amRender(am, 160, 40)
			want := "Refresh time: 12:34:56 +01:00"
			if !strings.HasSuffix(strings.TrimSpace(rows[am.fabric.HeaderRect.Y]), want+" "+refreshButtonLabel) {
				t.Fatalf("refresh heading repeats the rate %q: %q", label, rows[am.fabric.HeaderRect.Y])
			}
			for i, cell := range am.tools.Cells[:len(amFabricRates)] {
				if cell.Selected != (amFabricRateLabels[i] == label) {
					t.Fatalf("refresh button selection does not follow %q", label)
				}
			}
			if am.fabricInterval() != 5*time.Minute {
				t.Fatal("refresh caption changed the selected data bucket")
			}
		}
	}
}

func TestFabricHistoryOffersFiveRangesAndNoBucketControl(t *testing.T) {
	for _, width := range []int{110, 32} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.SetBounds(0, 0, width, 30)
			for i, label := range []string{"1 h", "2 h", "6 h", "12 h", "24 h"} {
				clickFabricTool(t, am, "History: "+amFabricHistoryLabels[am.fabric.HistoryIndex]+" [v]")
				items := am.app.contextMenu.Items()
				if len(items) != 5 {
					t.Fatal("want five history choices")
				}
				for n, item := range items {
					if strings.TrimPrefix(item.Label, controls.ChoiceMark) != amFabricHistoryLabels[n] ||
						strings.HasPrefix(item.Label, controls.ChoiceMark) != (n == am.fabric.HistoryIndex) {
						t.Fatal("history dropdown choices or selected marker changed")
					}
				}
				chooseMenuItem(t, am.app, label)
				if am.fabric.HistoryIndex != i || am.fabricInterval() != 5*time.Minute {
					t.Fatal("history selection changed the fixed bucket")
				}
			}
			am.setFabricHistory(len(amFabricHistories))
			if amFabricHistories[am.fabric.HistoryIndex] != 24*time.Hour {
				t.Fatal("unsupported history was accepted")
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
				Pools:    []fabricdata.FabricPool{fabricTestPool("SELECT", []time.Time{time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)}, 50)},
				CPU:      []fabricdata.FabricSeries{{Name: "SELECT", Values: []float64{1e12}}},
				PoolRows: 1, RequestRows: 1,
			}
			for range 2 {
				s.Window.Interval = am.fabricInterval()
				am.applyFabricSnapshot(s)
			}
			snapshot, interval := am.fabric.Snapshot, am.fabricInterval()
			if snapshot == nil {
				t.Fatal("snapshot did not settle after measuring data-bearing axes")
			}
			for _, tab := range []amTab{amTabFabricWarehouse, amTabFabricPools} {
				am.setTab(tab)
				if am.fabric.Snapshot != snapshot || am.fabricInterval() != interval {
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
		if am.fabricInterval() != 5*time.Minute || am.fabricBuckets() != 288 {
			t.Fatalf("width %d: resize changed data resolution or range", width)
		}
	}
}

func TestFabricRefreshButtonsReuseNativeControlsAcrossTabsAndWidths(t *testing.T) {
	for _, width := range []int{240, 60, 30} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.SetBounds(0, 0, width, 30)
			am.fabric.collecting = true
			am.buildTools()
			if am.toolPrefix != "Refresh rate:" || am.toolRect.Y != am.tabRect.Y+1 {
				t.Fatal("Fabric refresh controls do not match the native toolbar")
			}
			for i, want := range []string{"Pause", "History: 24 h [v]"} {
				if got := am.tools.Cells[len(amFabricRates)+i].Label; got != want {
					t.Fatalf("want Pause, History in that order; got %q at offset %d", got, i)
				}
			}
			clickFabricTool(t, am, "5 min")
			if am.fabric.rate() != 5*time.Minute || amFabricHistories[am.fabric.HistoryIndex] != 24*time.Hour {
				t.Fatal("refresh button changed history or requested bucket")
			}
			clickFabricTool(t, am, "Pause")
			if !am.fabric.paused {
				t.Fatal("Pause did not pause the shared Fabric feed")
			}
			amKey(am, tcell.KeyTab)
			if am.tab != amTabFabricWarehouse || am.toolRect.Y != am.tabRect.Y+1 {
				t.Fatal("warehouse tab lost the shared refresh controls")
			}
			clickFabricTool(t, am, "Continue")
			if am.fabric.paused || am.fabric.rate() != 5*time.Minute {
				t.Fatal("Continue did not preserve the selected shared refresh rate")
			}
		})
	}
}

func TestFabricHistoryRemainsReachableAndOpensBelowItsControlWhilePaused(t *testing.T) {
	for _, width := range []int{32, 60, 78, 79, 80, 81, 82, 83, 84, 110} {
		for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
			am := newFabricActivityMonitor(t)
			am.SetBounds(4, 2, width, 34)
			am.setTab(tab)
			am.fabric.collecting = true
			for _, paused := range []bool{false, true, false} {
				am.fabric.paused = paused
				am.buildTools()
				history := am.tools.Cells[len(am.tools.Cells)-1]
				if !strings.HasPrefix(history.Label, "History:") ||
					am.tools.Cells[len(amFabricRates)].Rect.IsZero() {
					t.Fatalf("width %d, tab %v, paused %v: Pause/Continue lost priority", width, tab, paused)
				}
				anchor := history.Rect
				if anchor.IsZero() {
					anchor = am.tools.More.Rect
				}
				clickFabricTool(t, am, history.Label)
				items := am.app.contextMenu.Items()
				if !am.app.contextMenu.OverlayActive() || len(items) != 5 ||
					strings.TrimPrefix(items[0].Label, controls.ChoiceMark) != "1 h" {
					t.Fatal("History did not open the range choices")
				}
				c := core.NewBuffer(width+30, 40)
				c.Fill(' ', theme.StylePanel())
				am.app.contextMenu.DrawOverlay(c)
				for col := 0; col <= anchor.X; col++ {
					text, _, _ := c.Get(col, anchor.Bottom())
					if (text != " ") != (col == anchor.X) {
						t.Fatalf("width %d, paused %v: History menu did not stay under the dropdown", width, paused)
					}
				}
				am.app.contextMenu.Hide()
			}
		}
	}
}

func TestFabricHistoryRebindsAfterOwnerRoundTrip(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.SetBounds(0, 0, 240, 35)
	am.SetActive(true)
	amRender(am, 240, 35)
	history := am.tools.Cells[len(am.tools.Cells)-1]
	stale := history.Action
	am.SetActive(false)
	am.SetActive(true)
	amRender(am, 240, 35)
	stale()
	if am.app.contextMenu.OverlayActive() {
		t.Fatal("History revived an action captured before losing ownership")
	}
	clickFabricTool(t, am, history.Label)
	if !am.app.contextMenu.OverlayActive() {
		t.Fatal("fresh History click stayed disabled after owner return")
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
			clickFabricTool(t, am, "History: 24 h [v]")
			chooseMenuItem(t, am.app, "6 h")
			if amFabricHistories[am.fabric.HistoryIndex] != 6*time.Hour {
				t.Fatal("overflow did not change shared history")
			}
			openMore()
			chooseMenuItem(t, am.app, "5 min")
			if am.fabric.rate() != 5*time.Minute {
				t.Fatal("overflow did not expose the refresh buttons")
			}
		})
	}
}

func TestFabricFixedBucketsFitEveryHistoryWithoutHorizontalScrolling(t *testing.T) {
	for history, count := range []int{12, 24, 72, 144, 288} {
		t.Run(amFabricHistoryLabels[history], func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.setFabricHistory(history)
			for _, width := range []int{32, 110, 220} {
				am.SetBounds(0, 0, width, 30)
				cw, _ := am.canvas().CanvasSize()
				if cw != am.viewport().View.W || am.fabricBuckets() != count || am.fabricInterval() != 5*time.Minute {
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
	empty.fabric.status = "Connection failed: test dial failed"
	empty.buildTools()
	rows := strings.Join(amRender(empty, 110, 30), "\n")
	if strings.Count(rows, empty.fabric.status) != 1 || strings.Contains(rows, "Select a warehouse") {
		t.Fatal("missing scope guidance must not hide an actual connection failure")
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
			fabricTestPool("SELECT", []time.Time{now.Add(-time.Minute)}, math.NaN()),
			fabricTestPool("NONSELECT", []time.Time{now.Add(-time.Minute)}, math.NaN()),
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
		Pools:    []fabricdata.FabricPool{fabricTestPool("SELECT", []time.Time{time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)}, 50)},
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
		cell := am.fabric.PoolPicker.Row.Cells[0]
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

func TestFabricSnapshotOnBlockKeepsDashboardCollecting(t *testing.T) {
	for _, tab := range []amTab{amTabFabricPools, amTabFabricWarehouse} {
		t.Run(amTabLabels[tab], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				am := newFabricActivityMonitor(t)
				am.setTab(tab)
				am.blk.conn = am.conn
				runner := &fabricRunnerTest{started: make(chan struct{})}
				var emit func(fabricdata.FabricSnapshot)
				startFeed(am, &am.fabric.amFeed, t.Context(), "test Fabric tab switch",
					func(onSample func(fabricdata.FabricSnapshot), _ func(error)) amRunner {
						emit = onSample
						return runner
					}, am.applyFabricSnapshot)
				<-runner.started
				columns := am.fabric.Columns
				if columns <= 0 {
					t.Fatal("dashboard fixture has no plot capacity")
				}
				am.setTab(amTabBlock)
				if !am.viewport().View.IsZero() {
					t.Fatal("Block unexpectedly retained a dashboard viewport")
				}
				at := time.Now()
				emit(fabricdata.FabricSnapshot{At: at})
				am.app.drainPending()
				if am.fabric.Snapshot == nil || am.fabric.Snapshot.At != at ||
					am.fabric.runner != runner || !am.fabric.collecting || am.fabric.Columns != columns ||
					strings.HasPrefix(am.fabric.status, "Widen the panel") {
					t.Fatal("a snapshot on Block stopped collection or discarded dashboard capacity")
				}
				am.SetBounds(0, 0, 60, 30)
				am.setTab(tab)
				if am.fabric.Columns <= 0 || am.fabric.Columns >= columns ||
					am.fabric.runner != runner || !am.fabric.collecting {
					t.Fatal("dashboard activation did not recalculate capacity without restarting collection")
				}
			})
		})
	}
}

func TestFabricManualRefreshDoesNotResumePausedFeed(t *testing.T) {
	for _, width := range []int{240, 60} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.SetBounds(0, 0, width, 30)
			r := &fabricRunnerTest{}
			am.fabric.runner, am.fabric.collecting = r, true
			am.fabric.setSampleTime(time.Now())
			am.setPaused(true)
			if !amRune(am, 'r') || r.triggers != 1 || !am.fabric.paused {
				t.Fatal("manual Refresh must request one read without resuming")
			}
			clickFabricTool(t, am, "Refresh")
			if r.triggers != 2 || !am.fabric.paused || amFabricHistories[am.fabric.HistoryIndex] != 24*time.Hour ||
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
				fakeResponse{match: "queryinsights.sql_pool_insights", cols: 6,
					rows: [][]driver.Value{{"SELECT", to.Add(-2 * time.Hour), to, int64(50), int64(100), false}}},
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
				if strings.Contains(q.Text, "queryinsights.") && len(q.Args) > 0 {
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
			am.setFabricHistory(2)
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
					if strings.Contains(q.Text, "queryinsights.") && len(q.Args) > 0 {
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
	before := am.canvas().Render()
	p := saved
	p.ChartGreen = p.ChartRed
	theme.SetPalette(p)
	if am.canvas().Render() == before || am.canvas().PlotHits()[0].Series[0].Color != p.ChartGreen {
		t.Fatal("paused Fabric canvas retained its old colors")
	}
}

func TestFabricExpandedDailyPinsKeepOriginalDatesValuesAndDetails(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.setTab(amTabFabricWarehouse)
	am.setFabricHistory(4)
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
		hit := am.canvas().PlotHits()[0]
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
			if got := am.fabric.UTCSourceTime(label); got != []string{"10-26 00:15:00 (UTC)", "10-26 01:15:00 (UTC)"}[i] {
				t.Fatalf("UTC details selected the wrong repeated local time: %v", got)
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

func TestFabricRetryButtonReflectsUnavailableFeed(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.conn.Server.Close()
	am.refreshFabric()
	drainUntil(t, am.app, func() bool {
		return strings.HasPrefix(am.fabric.status, "Connection failed:")
	}, "initial failed dial")
	findRetry := func() controls.ToolCell {
		t.Helper()
		for _, item := range am.tools.Cells {
			if item.Label == "Pause" || item.Label == "Continue" {
				t.Fatal("unavailable feed offers Pause/Continue instead of Retry")
			}
			if item.Label == "Retry" {
				return item
			}
		}
		t.Fatal("unavailable feed has no Retry")
		return controls.ToolCell{}
	}
	retry := findRetry()
	if retry.Disabled {
		t.Fatal("failed dial cannot be retried")
	}
	am.fabric.status = "Waiting for menu retry"
	clickFabricTool(t, am, "Retry")
	drainUntil(t, am.app, func() bool {
		return strings.HasPrefix(am.fabric.status, "Connection failed:")
	}, "retrying the failed dial from its menu")
	am.fabric.started = true
	am.SetBounds(0, 0, 1, 30)
	retry = findRetry()
	if !retry.Disabled {
		t.Fatal("Retry remains enabled when no plot columns fit")
	}
}

func TestFabricConnectionStatusFitsWithoutResize(t *testing.T) {
	for _, width := range []int{80, 100} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.SetBounds(0, 0, width, 30)
			release := make(chan struct{})
			t.Cleanup(func() {
				select {
				case <-release:
				default:
					close(release)
				}
			})
			am.app.dialActivityMonitor(am, am.conn,
				func(ctx context.Context, _ config.Connection, _ db.Role) (*db.ServerConn, error) {
					select {
					case <-release:
					case <-ctx.Done():
					}
					return nil, errors.New("test redial failed")
				})
			drainUntil(t, am.app, func() bool { return am.fabric.Loading != nil }, "loading toolbar")
			if !strings.Contains(amRender(am, width, 30)[am.toolRect.Y], "Loading") {
				t.Fatal("loading disappeared without a resize")
			}
			close(release)
			drainUntil(t, am.app, func() bool {
				return !am.connecting && am.fabric.Loading == nil
			}, "failed redial and completed loading")
			if !strings.Contains(amRender(am, width, 30)[am.toolRect.Y],
				"Connection failed: test redial failed") {
				t.Fatal("connection failure disappeared after loading stopped without a resize")
			}
		})
	}
}

func TestFabricExtraControlsFollowToolbarOnLoadingFrame(t *testing.T) {
	am := newFabricActivityMonitor(t)
	for _, width := range []int{64, 80, 120} {
		am.SetBounds(0, 0, width, 30)
		for _, loading := range []bool{false, true, false} {
			am.fabric.Loading = nil
			if loading {
				am.fabric.Loading = make(chan struct{})
				am.fabric.LoadingAt = time.Now()
			}
			amRender(am, width, 30)
			r := am.tabBar().ActiveContent().(*amCanvasPage).extra
			if am.fabric.NoteRect.Y != r.Y || am.fabric.NoteRect.H != r.H {
				t.Fatal("Fabric controls escaped the component's extra row")
			}
			history := am.tools.Cells[len(am.tools.Cells)-1].Rect
			if !history.IsZero() && am.fabric.NoteRect.X != history.X+1 {
				t.Fatal("loading frame left the history note at the previous toolbar placement")
			}
		}
	}
}

func TestFabricToolbarKeepsStatusAtNarrowWidths(t *testing.T) {
	for _, width := range []int{64, 72, 99, 107, 113, 121, 130} {
		for i, status := range []string{"", "Connection failed: test dial failed",
			"Connection failed: " + strings.Repeat("warehouse unavailable ", 12)} {
			t.Run(fmt.Sprintf("%d/%s", width, []string{"guidance", "error", "long-error"}[i]), func(t *testing.T) {
				am := newFabricActivityMonitor(t)
				am.warehouse, am.fabric.status = "", status
				am.SetBounds(0, 0, width, 30)
				row := amRender(am, width, 30)[am.toolRect.Y]
				want := "Select a warehouse"
				if status != "" {
					want = "Connection failed:"
				}
				if !strings.Contains(row, want) {
					t.Fatalf("toolbar hid the status: %q", row)
				}
				full := am.collectionStatus()
				if core.DisplayWidth(full)+core.DisplayWidth(controls.Strings.More)+core.DisplayWidth("Retry")+8 <= width {
					if !strings.Contains(row, full) {
						t.Fatalf("toolbar clipped a status that fits: %q", row)
					}
				} else if !strings.Contains(row, "…") {
					t.Fatalf("long status must be visibly truncated: %q", row)
				}
			})
		}
	}
}

func TestFabricLongDialFailureKeepsRetryVisible(t *testing.T) {
	for _, width := range []int{64, 80, 100} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.SetBounds(0, 0, width, 30)
			am.app.dialActivityMonitor(am, am.conn,
				func(context.Context, config.Connection, db.Role) (*db.ServerConn, error) {
					return nil, errors.New(strings.Repeat("network timeout ", 6))
				})
			drainUntil(t, am.app, func() bool {
				return !am.connecting && am.fabric.Loading == nil
			}, "long failed dial")
			row := amRender(am, width, 30)[am.toolRect.Y]
			retry := slices.IndexFunc(am.tools.Cells, func(c controls.ToolCell) bool { return c.Label == "Retry" })
			if retry < 0 || am.tools.Cells[retry].Disabled || am.tools.Cells[retry].Rect.IsZero() {
				t.Fatal("a long failure must not hide the enabled recovery button in More")
			}
			if !strings.Contains(row, "Connection failed:") || !strings.Contains(row, "…") {
				t.Fatalf("the failure must remain visible and truncated alongside Retry: %q", row)
			}
		})
	}
}

func TestFabricLongStatusKeepsCollectionControlsVisible(t *testing.T) {
	for _, label := range []string{"Pause", "Continue"} {
		t.Run(label, func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.fabric.collecting, am.fabric.paused = true, label == "Continue"
			am.fabric.status = strings.Repeat("query insights unavailable ", 6)
			am.SetBounds(0, 0, 64, 30)
			row := amRender(am, 64, 30)[am.toolRect.Y]
			cell := slices.IndexFunc(am.tools.Cells, func(c controls.ToolCell) bool { return c.Label == label })
			if cell < 0 || am.tools.Cells[cell].Rect.IsZero() || !strings.Contains(row, label) ||
				!strings.Contains(row, "query insights") || !strings.Contains(row, "…") {
				t.Fatalf("collection control and truncated status must both stay visible: %q", row)
			}
		})
	}
}

func TestFabricRetryControlsTrackConnectionLifecycle(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.SetBounds(0, 0, 240, 30)
	has := func(label string) bool {
		for _, cell := range am.tools.Cells {
			if cell.Label == label {
				return true
			}
		}
		return false
	}
	if !has("Retry") {
		t.Fatal("a disconnected Fabric monitor must offer Retry")
	}
	am.fabric.setSampleTime(time.Now())
	release := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	am.app.dialActivityMonitor(am, am.conn,
		func(ctx context.Context, _ config.Connection, _ db.Role) (*db.ServerConn, error) {
			select {
			case <-release:
			case <-ctx.Done():
			}
			return nil, errors.New("test redial failed")
		})
	if !am.connecting || has("Retry") || !has("Pause") {
		t.Fatal("connecting monitor did not replace Retry with Pause")
	}
	am.app.statusText = "Connecting"
	amRune(am, 'r')
	clickFabricTool(t, am, "Refresh")
	if am.app.statusText != "Connecting" {
		t.Fatal("Refresh blamed the warehouse or panel width during a connection attempt")
	}
	close(release)
	drainUntil(t, am.app, func() bool {
		return !am.connecting && am.fabric.Loading == nil
	}, "failed redial toolbar")
	if !has("Retry") || has("Pause") || has("Continue") {
		t.Fatal("failed redial did not restore Retry")
	}
	rows := strings.Join(amRender(am, 240, 30), "\n")
	if strings.Count(rows, "Connection failed: test redial failed") != 1 {
		t.Fatal("failed connection status must appear once, in the shared toolbar")
	}
	for _, height := range []int{4, 5, 30} {
		am.SetBounds(0, 0, 110, height)
		rows = strings.Join(amRender(am, 110, height), "\n")
		if strings.Count(rows, "Connection failed: test redial failed") != 1 {
			t.Fatalf("height %d: unavailable or full toolbar hid or duplicated the connection failure", height)
		}
	}
}

func TestFabricLoadingDoesNotOverwriteScrolledPlots(t *testing.T) {
	for _, width := range []int{80, 110} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.SetBounds(0, 0, width, 24)
			am.setTab(amTabFabricWarehouse)
			amRender(am, width, 24)
			if !amKey(am, tcell.KeyPgDn) || am.viewport().Y == 0 {
				t.Fatal("test did not scroll into the warehouse charts")
			}
			before := amRender(am, width, 24)
			canvas, note := am.canvas().Buffer(), am.fabric.NoteRect
			stop := am.fabric.BeginLoad(context.Background())
			defer stop()
			drainUntil(t, am.app, func() bool { return am.fabric.Loading != nil }, "manual loading")
			after := amRender(am, width, 24)
			for y := am.viewport().View.Y; y < am.viewport().View.Bottom(); y++ {
				if after[y] != before[y] {
					t.Fatal("loading banner overwrote a scrolled chart row")
				}
			}
			if !strings.Contains(after[am.toolRect.Y], "Loading") || am.canvas().Buffer() != canvas ||
				after[am.rect.Y] != before[am.rect.Y] || strings.TrimSpace(after[am.rect.Y+1]) != "" {
				t.Fatal("loading must animate in the toolbar without changing the title, spacer or charts")
			}
			stop()
			drainUntil(t, am.app, func() bool { return am.fabric.Loading == nil }, "completed manual loading")
			after = amRender(am, width, 24)
			if after[am.toolRect.Y] != before[am.toolRect.Y] || am.fabric.NoteRect != note || am.canvas().Buffer() != canvas {
				t.Fatal("loading completion must restore toolbar geometry without rebuilding the charts")
			}
		})
	}
}

func TestFabricPinsRenderCompactValuesAndKeepFullDetails(t *testing.T) {
	am := newFabricActivityMonitor(t)
	at := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	am.fabric.Snapshot = &fabricdata.FabricSnapshot{
		Window: fabricdata.FabricWindow{Interval: am.fabricInterval()},
		Times:  []time.Time{at},
		Pools:  []fabricdata.FabricPool{fabricTestPool("SELECT", []time.Time{at}, 25)},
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
		for i := range len(am.canvas().PlotHits()) {
			am.tooltip = nil
			am.viewport().Y = max(0, am.canvas().PlotHits()[i].Plot.Y-2)
			am.viewport().Clamp()
			amRender(am, 90, 32)
			hit := am.canvas().PlotHits()[i]
			x, y := am.viewport().ToScreen(hit.Plot.X, hit.Plot.Y)
			amClick(am, x, y)
			if am.tooltip == nil {
				t.Fatalf("%s created no pin", hit.Title)
			}
			originalValue := am.tooltip.Rows[0].Value
			rows := amRender(am, 90, 32)
			if !amRowsContain(rows, "Press D for details") {
				t.Fatalf("%s rendered no compact readout at ordinary terminal width", hit.Title)
			}
			localRow := slices.IndexFunc(rows[am.viewport().View.Y:], func(row string) bool {
				return strings.Contains(row, at.Local().Format("02 Jan 15:04"))
			})
			utcRow := am.viewport().View.Y + localRow + 1
			if localRow < 0 || utcRow >= len(rows) || !strings.Contains(rows[utcRow], "12-26 12:00:00 (UTC)") {
				t.Fatalf("%s compact popup must show UTC immediately below local time: %v", hit.Title, rows)
			}
			localLine := rows[am.viewport().View.Y+localRow]
			localX := strings.Index(localLine, at.Local().Format("02 Jan 15:04"))
			utcX := strings.Index(rows[utcRow], "12-26 12:00:00 (UTC)")
			if core.DisplayWidth(localLine[:localX]) != core.DisplayWidth(rows[utcRow][:utcX]) {
				t.Fatal("UTC time must be left aligned with the local caption")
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
	hit := am.canvas().PlotHits()[1]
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
	d.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
	if got := d.SelectedText(); got != at.UTC().Format("01-06 15:04:05")+" (UTC)" {
		t.Fatalf("UTC time must be immediately below the local Time row, got %q", got)
	}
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

func TestFabricClickedAxisTimeMatchesSourceBucketWithoutMovingPin(t *testing.T) {
	for _, tc := range []struct {
		tab     amTab
		history int
	}{
		{amTabFabricWarehouse, 0}, {amTabFabricWarehouse, 1},
		{amTabFabricWarehouse, 2}, {amTabFabricWarehouse, 3},
		{amTabFabricWarehouse, 4},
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
				Pools: []fabricdata.FabricPool{fabricTestPool("SELECT", times, values...)},
				CPU:   []fabricdata.FabricSeries{{Name: "SELECT", Values: values}},
			}
			am.applyFabricSnapshot(snapshot)
			amRender(am, 110, 40)
			vp := am.viewport()
			if vp.ContentW != vp.View.W {
				t.Fatal("fixed history became horizontally scrollable")
			}
			hit := am.canvas().PlotHits()[0]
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
			want := times[bucketIndex].Local().Format("15:04")
			bucket := fabricui.BucketTime(snapshot.Times[bucketIndex], snapshot.Window.Interval)
			wantValue := charts.FormatValue(values[bucketIndex])
			for range 3 {
				rows := amRender(am, 110, 40)
				_, axisY := am.viewport().ToScreen(0, hit.TimeRow.Y)
				if am.tooltip == nil || !strings.Contains(rows[axisY], want) {
					t.Fatalf("clicked axis does not match the source bucket time %q: %v", want, rows)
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
			am.app.propsDialog().HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
			if got := am.app.propsDialog().SelectedText(); got != times[bucketIndex].UTC().Format("01-06 15:04:05")+" (UTC)" {
				t.Fatalf("Details UTC time does not identify the selected source bucket: %q", got)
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

func TestFabricPoolDetailsKeepUnknownSeparateFromZero(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		tab                    amTab
		chart                  int
		used, available, usage float64
		want                   string
	}{
		{"missing used usage", amTabFabricPools, 0, math.NaN(), 8, math.NaN(), "N/A"},
		{"missing used count", amTabFabricPools, 1, math.NaN(), 8, math.NaN(), "N/A"},
		{"missing limit usage", amTabFabricPools, 0, 6, math.NaN(), math.NaN(), "N/A"},
		{"missing limit count", amTabFabricPools, 1, 6, math.NaN(), math.NaN(), "6"},
		{"zero usage", amTabFabricPools, 0, 0, 8, 0, "0"},
		{"zero count", amTabFabricPools, 1, 0, 8, 0, "0"},
		{"above capacity usage", amTabFabricPools, 0, 12, 8, 150, "150"},
		{"warehouse unchanged", amTabFabricWarehouse, 0, math.NaN(), 8, math.NaN(), "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			am := newFabricActivityMonitor(t)
			am.setTab(tc.tab)
			at := time.Date(2026, 12, 3, 12, 0, 17, 0, time.UTC)
			am.fabric.Snapshot = &fabricdata.FabricSnapshot{
				Window: fabricdata.FabricWindow{From: at, To: at.Add(amFabricInterval), Interval: amFabricInterval},
				Times:  []time.Time{at},
				Pools: []fabricdata.FabricPool{{Name: "SELECT", Times: []time.Time{at},
					Usage: []float64{tc.usage}, Used: []float64{tc.used}, Available: []float64{tc.available}, CacheVnodes: []bool{false}}},
				CPU: []fabricdata.FabricSeries{{Name: "SELECT", Values: []float64{math.NaN()}}}, PoolRows: 1,
			}
			amRender(am, 110, 50)
			hit := am.canvas().PlotHits()[tc.chart]
			x, y := am.viewport().ToScreen(hit.Plot.Right()-1, hit.Plot.Y)
			amClick(am, x, y)
			if am.tooltip == nil || !am.showFabricPinDetails() {
				t.Fatal("event-backed measurement did not open Details")
			}
			dialog := am.app.propsDialog()
			dialog.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
			dialog.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
			if got := dialog.SelectedText(); got != tc.want {
				t.Fatalf("first Details measurement = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFabricPoolClickUsesExactNonDivisibleColumnBoundary(t *testing.T) {
	am := newFabricActivityMonitor(t)
	from := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	events := []time.Time{from.Add(-time.Hour), from.Add(400 * time.Second)}
	s := fabricdata.FabricSnapshot{
		Window: fabricdata.FabricWindow{From: from, To: from.Add(time.Hour), Interval: 5 * time.Minute},
		Pools: []fabricdata.FabricPool{{Name: "SELECT", Times: events,
			Usage: []float64{50, 75}, Used: []float64{4, 6}, Available: []float64{8, 8}, CacheVnodes: []bool{false, false}}},
		PoolRows: 2,
	}
	for i := range 12 {
		s.Times = append(s.Times, from.Add(time.Duration(i)*s.Window.Interval))
	}
	am.applyFabricSnapshot(s)
	am.SetBounds(0, 0, 89, 40)
	amRender(am, 89, 40)
	hit := am.canvas().PlotHits()[0]
	if hit.Plot.W != 81 {
		t.Fatalf("boundary fixture needs 81 actual columns, got %d", hit.Plot.W)
	}
	x, y := am.viewport().ToScreen(hit.Plot.X+8, hit.Plot.Y)
	amClick(am, x, y)
	wantTime := from.Add(400*time.Second - time.Nanosecond)
	if am.tooltip == nil || am.tooltip.Time != events[0].Format(time.RFC3339Nano) || !am.fabric.PinTime.Equal(wantTime) {
		t.Fatalf("click selected an event at its exclusive column boundary: pin=%+v time=%s", am.tooltip, am.fabric.PinTime)
	}
}

func TestFabricPoolPinKeepsEventIdentityUntilClickedInstantLeavesWindow(t *testing.T) {
	am := newFabricActivityMonitor(t)
	from := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	events := []time.Time{from.Add(-time.Hour), from.Add(17*time.Minute + 23*time.Second)}
	s := fabricdata.FabricSnapshot{
		Window: fabricdata.FabricWindow{From: from, To: from.Add(time.Hour), Interval: 5 * time.Minute},
		Pools: []fabricdata.FabricPool{{Name: "SELECT", Times: events,
			Usage: []float64{50, 75}, Used: []float64{4, 6}, Available: []float64{8, 8}, CacheVnodes: []bool{false, false}}},
		PoolRows: 2,
	}
	for i := range 12 {
		s.Times = append(s.Times, from.Add(time.Duration(i)*s.Window.Interval))
	}
	am.applyFabricSnapshot(s)
	amRender(am, 110, 40)
	hit := am.canvas().PlotHits()[1]
	x, y := am.viewport().ToScreen(hit.Plot.Right()-1, hit.Plot.Y)
	amClick(am, x, y)
	identity := events[1].Format(time.RFC3339Nano)
	if am.tooltip == nil || am.tooltip.Time != identity || am.tooltip.Rows[0].Value != charts.FormatValue(6) {
		t.Fatal("vnode pin did not identify the original irregular event")
	}
	advance := func(d time.Duration) {
		s.Window.From, s.Window.To = s.Window.From.Add(d), s.Window.To.Add(d)
		s.Times = slices.Clone(s.Times)
		for i := range s.Times {
			s.Times[i] = s.Times[i].Add(d)
		}
		am.applyFabricSnapshot(s)
		amRender(am, 110, 40)
	}
	advance(time.Minute)
	if am.tooltip == nil || am.tooltip.Time != identity || am.tooltip.Rows[0].Value != charts.FormatValue(6) {
		t.Fatal("sliding the history bucket origin changed an unchanged pool event")
	}
	advance(time.Hour)
	if am.tooltip != nil {
		t.Fatal("an old pin survived outside the window because its held event still exists")
	}
}

func TestFabricDetailsUTCIncludesSecondsAndUsesSourceDateAcrossYearBoundary(t *testing.T) {
	am := newFabricActivityMonitor(t)
	at := time.Date(2026, 1, 1, 0, 20, 37, 0, time.FixedZone("source", 2*60*60))
	am.fabric.Snapshot = &fabricdata.FabricSnapshot{
		Window: fabricdata.FabricWindow{From: at, To: at.Add(5 * time.Minute), Interval: 5 * time.Minute},
		Times:  []time.Time{at},
		Pools:  []fabricdata.FabricPool{fabricTestPool("SELECT", []time.Time{at}, 42)},
	}
	amRender(am, 110, 30)
	hit := am.canvas().PlotHits()[0]
	x, y := am.viewport().ToScreen(hit.Plot.Right()-1, hit.Plot.Y)
	amClick(am, x, y)
	if am.tooltip == nil || !am.showFabricPinDetails() {
		t.Fatal("source bucket click did not open Details")
	}
	d := am.app.propsDialog()
	if got := d.SelectedText(); got != at.Local().Format("02 Jan 15:04") {
		t.Fatalf("local Time changed: %q", got)
	}
	d.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
	if got := d.SelectedText(); got != "12-25 22:20:37 (UTC)" {
		t.Fatalf("wrong UTC source date, seconds, or format: %q", got)
	}
	if am.fabric.Snapshot.Times[0] != at || am.tooltip.Caption != at.Local().Format("02 Jan 15:04") {
		t.Fatal("UTC Details mutated the source or local pin caption")
	}
}

func TestFabricFittedChartsResolveTheirOwnPeaksAndDetails(t *testing.T) {
	end := time.Date(2026, 12, 3, 17, 25, 0, 0, time.Local)
	for _, history := range []int{0, 4} {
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
			hit := am.canvas().PlotHits()[chart]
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
			if got := d.SelectedText(); got != s.Times[source].UTC().Format("01-06 15:04:05")+" (UTC)" {
				t.Fatal("Details UTC time used a display-column time instead of the selected peak")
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
		}
		for i := range s.Times {
			s.Times[i] = at.Add(time.Duration(i) * s.Window.Interval)
		}
		s.Pools = []fabricdata.FabricPool{fabricTestPool("SELECT", s.Times, make([]float64, 12)...)}
		s.Pools[0].Usage[6] = 50
		am.applyFabricSnapshot(s)
		amRender(am, 110, 50)
		hit := am.canvas().PlotHits()[0]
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
		hit = am.canvas().PlotHits()[0]
		col = hit.Plot.X + slices.Index(am.fabric.Buckets[hit.Title], 7)
		x, y = am.viewport().ToScreen(col, hit.Plot.Y)
		s.Times = slices.Clone(s.Times)
		for i := range s.Times {
			s.Times[i] = s.Times[i].Add(time.Minute)
		}
		s.Pools[0].Times = s.Times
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
	for _, framed := range []bool{false, true} {
		t.Run(fmt.Sprint(framed), func(t *testing.T) {
			sc, inst := newGConnFabric(t, true,
				fakeResponse{match: "SELECT SYSUTCDATETIME(), DB_NAME()", cols: 2,
					rows: [][]driver.Value{{time.Now().UTC(), "dw"}}},
				fakeResponse{match: "queryinsights.sql_pool_insights", cols: 6},
				fakeResponse{match: "queryinsights.exec_requests_history", cols: 15})
			sc.Opts.Database = "dw"
			a := newTestApp()
			a.panels.SetFramed(framed)
			am := NewActivityMonitor(a, sc)
			a.panels.AddPanel(am)
			a.panels.SetBounds(0, 0, 110, 40)
			defer am.Close()
			am.startCollector(sc)
			drainUntil(t, a, func() bool { return am.fabric.Snapshot != nil }, "initial data")
			am.setPaused(true)
			a.panels.SetBounds(0, 0, 5, 40)
			<-am.fabric.done
			a.drainPending()
			before, snapshot := len(inst.Queries()), am.fabric.Snapshot
			a.panels.SetBounds(0, 0, 110, 40)
			if am.fabric.runner != nil || len(inst.Queries()) != before {
				t.Fatal("widening a paused feed restarted SQL reads")
			}
			am.refreshFabric()
			drainUntil(t, a, func() bool { return am.fabric.Snapshot != snapshot }, "manual paused refresh")
			if !am.fabric.paused || len(inst.Queries()) <= before {
				t.Fatal("manual refresh did not retain Pause or failed to read")
			}
		})
	}
}

func TestFabricFramedWorkspaceKeepsSourcePinThroughWidthChanges(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.setFabricHistory(0)
	am.setPaused(true)
	pm := am.app.panels
	pm.SetFramed(true)
	pm.SetBounds(2, 1, 112, 52)
	at := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	snapshot := fabricdata.FabricSnapshot{
		Window: fabricdata.FabricWindow{From: at, To: at.Add(time.Hour), Interval: 5 * time.Minute},
		Times:  make([]time.Time, 12),
	}
	for i := range snapshot.Times {
		snapshot.Times[i] = at.Add(time.Duration(i) * snapshot.Window.Interval)
	}
	snapshot.Pools = []fabricdata.FabricPool{fabricTestPool("SELECT", snapshot.Times, make([]float64, 12)...)}
	snapshot.Pools[0].Usage[6] = 50
	am.applyFabricSnapshot(snapshot)
	screen := core.NewBuffer(190, 60)
	pm.Draw(screen)
	hit := am.canvas().PlotHits()[0]
	column := slices.Index(am.fabric.Buckets[hit.Title], 6)
	if column < 0 {
		t.Fatal("source bucket is not represented in the initial framed plot")
	}
	x, y := am.viewport().ToScreen(hit.Plot.X+column, hit.Plot.Y)
	amClick(am, x, y)
	if am.tooltip == nil {
		t.Fatal("click did not pin the source through the frame inset")
	}
	identity := am.tooltip.Time
	for _, width := range []int{182, 62, 112} {
		pm.SetBounds(2, 1, width, 52)
		pm.Draw(screen)
		if am.tooltip == nil || am.tooltip.Time != identity {
			t.Fatal("frame resize moved or discarded a still-represented source pin")
		}
		cached := am.canvas().Buffer()
		pm.Draw(screen)
		if cached == nil || am.canvas().Buffer() != cached {
			t.Fatal("unchanged framed draw failed to reuse the current canvas")
		}
	}
	pm.SetBounds(2, 1, 5, 52)
	pm.Draw(screen)
	if am.fabric.Columns != 0 || am.tooltip != nil {
		t.Fatal("zero-column framed viewport kept a stale source pin")
	}
	pm.SetBounds(2, 1, 112, 52)
	pm.Draw(screen)
	if am.fabric.Columns == 0 || am.tooltip != nil || !am.fabric.paused {
		t.Fatal("widening the framed viewport failed to recover or resurrected an old pin")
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
		pool := fakeResponse{match: "queryinsights.sql_pool_insights", cols: 6}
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
				if strings.Contains(q.Text, "FROM queryinsights.sql_pool_insights") && len(q.Args) > 0 {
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
		fakeResponse{match: "queryinsights.sql_pool_insights", cols: 6},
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
		Times:  make([]time.Time, 288), Pools: []fabricdata.FabricPool{fabricTestPool("SELECT", []time.Time{from, from.Add(time.Hour)}, 100, 0)},
	}
	for i := range s.Times {
		s.Times[i] = from.Add(time.Duration(i) * s.Window.Interval)
	}
	am.applyFabricSnapshot(s)
	am.SetBounds(0, 0, 180, 50)
	amRender(am, 180, 50)
	hit := am.canvas().PlotHits()[0]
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
	_, axisY := am.viewport().ToScreen(0, am.canvas().PlotHits()[0].TimeRow.Y)
	if !strings.Contains(rows[axisY], from.Local().Format("15:04")) {
		t.Fatal("shrinking changed the selected source bucket's axis callout")
	}
	am.showFabricPinDetails()
	if am.app.propsDialog().SelectedText() != from.Local().Format("02 Jan 15:04") {
		t.Fatal("shrinking changed Details source time")
	}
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
					{Name: "SELECT", Times: []time.Time{at}, Usage: []float64{10}, Used: []float64{4}, Available: []float64{40}, CacheVnodes: []bool{false}},
					{Name: "NONSELECT", Times: []time.Time{at}, Usage: []float64{20}, Used: []float64{12}, Available: []float64{60}, CacheVnodes: []bool{false}},
					{Name: "SYSTEM", Times: []time.Time{at}, Usage: []float64{80}, Used: []float64{512}, Available: []float64{640}, CacheVnodes: []bool{false}},
				},
				PoolMetadata: map[string]fabricdata.FabricPoolMetadata{
					"SELECT": {OptimizedForReads: new(true), MaxResourcePercentage: new(float64(25))},
					"SYSTEM": {OptimizedForReads: new(false), MaxResourcePercentage: new(float64(80))},
				},
				PoolRows: 3,
			}
			am.applyFabricSnapshot(s)
			amRender(am, width, 35)
			if len(am.canvas().PlotHits()) != 2 || am.canvas().PlotHits()[0].Title != "SELECT Pool Usage (%)" ||
				am.canvas().PlotHits()[1].Title != "SELECT Pool Vnodes Used" || am.canvas().PlotHits()[1].Series[0].Values[0] != 4 {
				t.Fatal("SELECT must supply both initial pool charts")
			}
			before := am.fabric.Snapshot
			interval := am.fabricInterval()
			open := func() {
				t.Helper()
				cell := am.fabric.PoolPicker.Row.Cells[0]
				x, y := cell.Rect.X+1, cell.Rect.Y
				if !am.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0)) {
					t.Fatal("pool dropdown is not reachable")
				}
				am.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
				if !am.app.contextMenu.OverlayActive() {
					t.Fatal("clicking the selected pool did not open its menu")
				}
			}
			cell := am.fabric.PoolPicker.Row.Cells[0]
			if cell.Label != "SELECT [v]" || cell.Rect.X <= am.fabric.PoolPicker.Bounds().X+core.DisplayWidth("Pool:") ||
				cell.Rect.Y <= am.tabRect.Y || cell.Rect.Y >= am.viewport().View.Y {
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
			if len(am.canvas().PlotHits()) != 2 || am.canvas().PlotHits()[0].Title != "SYSTEM Pool Usage (%)" ||
				am.canvas().PlotHits()[0].Series[0].Values[0] != 80 || am.tooltip != nil ||
				am.canvas().PlotHits()[1].Title != "SYSTEM Pool Vnodes Used" || am.canvas().PlotHits()[1].Series[0].Values[0] != 512 {
				t.Fatal("choosing SYSTEM did not replace both charts and dismiss the old pin")
			}
			kpis := am.buildFabricView().PoolKPIs
			if len(kpis) != 2 || kpis[0].Value != "80%" || kpis[1].Value != "No" {
				t.Fatal("pool selection kept another pool's latest metadata")
			}
			if am.fabric.Snapshot != before || am.fabricInterval() != interval ||
				amFabricHistories[am.fabric.HistoryIndex] != 24*time.Hour || am.fabric.rate() != 15*time.Minute {
				t.Fatal("pool selection reloaded or changed the source history")
			}
			am.applyFabricSnapshot(s)
			if v := am.buildFabricView(); len(v.Pools) != 1 || v.Pools[0].Name != "SYSTEM" {
				t.Fatal("refresh forgot the selected pool")
			}
			before = am.fabric.Snapshot
			amKey(am, tcell.KeyTab)
			amRender(am, width, 50)
			if am.tab != amTabFabricWarehouse || len(am.canvas().PlotHits()) != 3 {
				t.Fatal("pool choice changed the warehouse charts")
			}
			if len(am.fabric.PoolPicker.Row.Cells) != 0 || amRune(am, 'v') {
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
				hit := am.canvas().PlotHits()[0]
				x, y := am.viewport().ToScreen(hit.Plot.X, hit.Plot.Y)
				pin := am.pinTooltip(x, y)
				if pin != nil {
					t.Fatalf("unobserved pool manufactured an event or measurement: %+v", pin)
				}
			}
		})
	}
}

func TestMonitorHeaderUsesSharedProfileHostAndEngineIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, server, instance, version string
		edition                         int
	}{
		{"SQL Server", `tcp:sql.corp.example\INSTANCE,1444`, `tcp:sql.corp.example\INSTANCE,1444`, "SQL Server 16.0.4085.2", 3},
		{"SQL Edge on-premises", "edge01.plant.corp.local,1433", "edge01.plant.corp.local,1433", "SQL Edge", 9},
		{"Azure SQL Database", "tcp:finance.database.windows.net,1433", "finance", "Azure SQL Database", 5},
		{"Managed Instance", "tcp:finance.abcd.database.windows.net,1433", "finance", "Azure SQL Managed Instance", 8},
		{"Fabric DW", "tcp:workspace.datawarehouse.fabric.microsoft.com,1433", "workspace", "Fabric DW", 11},
		{"Fabric SQL database", "database.database.fabric.microsoft.com", "database", "SQL database in Fabric", 12},
		{"Azure IPv4", "tcp:10.0.0.5,1433", "tcp:10.0.0.5,1433", "Azure SQL Database", 5},
		{"Managed Instance IPv6", "tcp:[2001:db8::1],1433", "tcp:[2001:db8::1],1433", "Azure SQL Managed Instance", 8},
		{"Azure mapped IPv6", "tcp:[::ffff:10.0.0.5],1433", "tcp:[::ffff:10.0.0.5],1433", "Azure SQL Database", 5},
		{"Fabric DW IPv4", "10.1.2.3", "10.1.2.3", "Fabric DW", 11},
		{"Metadata pending", "tcp:finance.database.windows.net,1433", "tcp:finance.database.windows.net,1433", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sc *db.ServerConn
			switch tc.edition {
			case 0:
				sc = &db.ServerConn{}
			case 3:
				sc, _ = newGConn(t)
			default:
				sc, _ = newGConnOnAzure(t, tc.edition)
			}
			sc.Opts = config.Connection{Server: tc.server, Name: tc.server, Database: "monitor-db"}
			am := NewActivityMonitor(newTestApp(), sc)
			defer am.Close()
			am.SetBounds(0, 0, 160, 30)
			checkHeader := func(instance string) {
				t.Helper()
				want := instance
				if tc.version != "" {
					want += " (" + tc.version + ")"
				}
				for _, tab := range append([]amTab{am.tab}, am.visibleTabs()...) {
					am.tab = tab
					if h := am.header(); h.Instance != instance || h.Version != tc.version {
						t.Fatalf("%s header = %q (%s), want %q (%s)", amTabLabels[tab], h.Instance, h.Version, instance, tc.version)
					}
					if row := amRender(am, 160, 30)[0]; !strings.Contains(row, want) {
						t.Fatalf("%s rendered header = %q, want %q (%s)", amTabLabels[tab], row, instance, tc.version)
					}
				}
			}
			checkHeader(tc.instance)
			for _, field := range []string{"database", "port", "user", "auth"} {
				other := am.conn.Opts
				other.Profile = "other-" + field
				switch field {
				case "database":
					other.Database = "other-db"
				case "port":
					other.Port = 1500
				case "user":
					other.User = "other-user"
				case "auth":
					other.AuthMethod = config.AuthWindows
				}
				am.app.cfg.AddOrUpdate(other)
			}
			am.conn.Opts.Profile = "stale-profile"
			checkHeader(tc.instance)
			am.conn.Opts.Profile = "finance.prod"
			am.app.cfg.AddOrUpdate(am.conn.Opts)
			checkHeader("finance.prod")
			if err := am.app.cfg.SetProfile(am.conn.Opts.GeneratedName(), "renamed-prod", config.AllowRead); err != nil {
				t.Fatal(err)
			}
			checkHeader("renamed-prod")
			if err := am.app.cfg.SetProfile(am.conn.Opts.GeneratedName(), "", config.AllowRead); err != nil {
				t.Fatal(err)
			}
			checkHeader(tc.instance)
			if am.conn.Opts.Server != tc.server {
				t.Fatal("display formatting changed the connection address")
			}
		})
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
					fakeResponse{match: "queryinsights.sql_pool_insights", cols: 6},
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
			fakeResponse{match: "queryinsights.sql_pool_insights", cols: 6},
			fakeResponse{match: "queryinsights.exec_requests_history", cols: 15})
		sc.Opts.Database = "dw"
		a := newTestApp()
		am := NewActivityMonitor(a, sc)
		a.panels.AddPanel(am)
		a.focusPanels()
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
	s.Pools = []fabricdata.FabricPool{fabricTestPool("SELECT", s.Times, values...)}
	am.applyFabricSnapshot(s)
	screen := core.NewBuffer(110, 30)
	am.Draw(screen)
	hit := am.canvas().PlotHits()[0]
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
					fakeResponse{match: "queryinsights.sql_pool_insights", cols: 6},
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
				canvas := am.canvas().Buffer()
				if !amRowsContain(before, "Loading") {
					t.Fatal("blocked first read shows empty graphs without a loading indicator")
				}
				time.Sleep(widgets.SpinnerDots3.Interval())
				synctest.Wait()
				a.drainPending()
				after := amRender(am, 110, 30)
				if strings.Join(before, "\n") == strings.Join(after, "\n") || am.canvas().Buffer() != canvas {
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
						{match: "queryinsights.sql_pool_insights", cols: 6},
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
				Pools:  []fabricdata.FabricPool{fabricTestPool(name, []time.Time{at}, 25)},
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
				hit := am.canvas().PlotHits()[0]
				want, other := "Vnodes used", "Warehouse diagnostic"
				if tab == amTabFabricWarehouse {
					hit = am.canvas().PlotHits()[i]
					want, other = "Warehouse diagnostic", "Pool diagnostic"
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
	hit := am.canvas().PlotHits()[1]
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
	if pin.Rows[0].Color != palette.ChartNeutral || pin.Rows[1].Color != palette.ChartYellow ||
		pin.Rows[2].Color != palette.ChartPurple {
		t.Fatal("remote, disk and memory readouts must use the shared neutral, yellow and purple roles")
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
	hit = am.canvas().PlotHits()[2]
	x, y = am.viewport().ToScreen(hit.Plot.X, hit.Plot.Y)
	pin = am.pinTooltip(x, y)
	if pin == nil || len(pin.Rows) == 0 || pin.Rows[0].Color != palette.ChartGreen {
		t.Fatalf("memory cache hit must use green: %+v", pin)
	}
}

// A window too short for the picker's row invalidates its choices; the open
// Pool menu must go with them, not stay up with every item disabled.
func TestFabricPoolMenuClosesWhenTheWindowHidesItsPicker(t *testing.T) {
	am := newFabricActivityMonitor(t)
	am.setTab(amTabFabricPools)
	open := func() {
		t.Helper()
		am.app.contextMenu.Hide()
		am.SetBounds(0, 0, 110, 30)
		amRender(am, 110, 30)
		if !amRune(am, 'v') || !am.app.contextMenu.OverlayActive() {
			t.Fatal("V did not open the pool menu")
		}
	}
	hidden, kept := 0, 0
	for h := 29; h >= 1; h-- {
		open()
		am.SetBounds(0, 0, 110, h)
		amRender(am, 110, h)
		shown := am.fabric.PoolPicker.Bounds().H == 1
		if shown {
			kept++
		} else {
			hidden++
		}
		if am.app.contextMenu.OverlayActive() != shown {
			t.Errorf("height %d: menu open = %v, picker shown = %v", h, !shown, shown)
		}
	}
	if hidden == 0 || kept == 0 {
		t.Fatalf("heights covered %d hidden and %d shown pickers, want both", hidden, kept)
	}
}
