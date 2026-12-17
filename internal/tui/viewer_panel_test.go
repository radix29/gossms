package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/xevent"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
)

func TestViewerDetailsFollowSelection(t *testing.T) {
	viewers := []struct {
		name string
		new  func(*testing.T) (layout.Panel, *containers.GridDetailView)
	}{
		{"logs", func(t *testing.T) (layout.Panel, *containers.GridDetailView) {
			lv := NewLogViewer(newTestApp(), nil, gosmo.ErrorLogSQLServer, 0)
			lv.entries = testLogEntries()
			lv.applyFilter()
			return lv, lv.GridDetailView
		}},
		{"events", func(t *testing.T) (layout.Panel, *containers.GridDetailView) {
			v := newTestXEventViewer(t, 100)
			v.feed.autoScroll = false
			v.applyBatch(xeBatch{events: []xevent.Event{
				xeTestEvent("first", 1), xeTestEvent("second", 2), xeTestEvent("third", 3),
			}})
			return v, v.GridDetailView
		}},
	}
	mouse := func(r core.Rect, row int, button tcell.ButtonMask, mods tcell.ModMask) *tcell.EventMouse {
		return tcell.NewEventMouse(r.X+4, r.Y+2+row, button, mods)
	}
	cases := []struct {
		name       string
		input      func(layout.Panel, core.Rect) bool
		wantRow    int
		wantScroll int
		wantRows   []int
		handled    bool
	}{
		{"keyboard", func(p layout.Panel, _ core.Rect) bool {
			return p.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
		}, 1, 0, []int{1}, true},
		{"shift keyboard", func(p layout.Panel, _ core.Rect) bool {
			return p.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModShift))
		}, 1, 0, []int{0, 1}, true},
		{"press", func(p layout.Panel, r core.Rect) bool {
			return p.HandleMouse(mouse(r, 2, tcell.Button1, 0))
		}, 2, 0, []int{2}, true},
		{"shift press", func(p layout.Panel, r core.Rect) bool {
			return p.HandleMouse(mouse(r, 2, tcell.Button1, tcell.ModShift))
		}, 2, 0, []int{0, 1, 2}, true},
		{"held selection drag", func(p layout.Panel, r core.Rect) bool {
			p.HandleMouse(mouse(r, 0, tcell.Button1, 0))
			return p.HandleMouse(mouse(r, 2, tcell.Button1, 0))
		}, 2, 0, []int{0, 1, 2}, true},
		{"ctrl mark same row", func(p layout.Panel, r core.Rect) bool {
			return p.HandleMouse(mouse(r, 0, tcell.Button1, tcell.ModCtrl))
		}, 0, 0, nil, true},
		{"ctrl mark other row", func(p layout.Panel, r core.Rect) bool {
			return p.HandleMouse(mouse(r, 2, tcell.Button1, tcell.ModCtrl))
		}, 2, 0, []int{0, 2}, true},
		{"same row press", func(p layout.Panel, r core.Rect) bool {
			return p.HandleMouse(mouse(r, 0, tcell.Button1, 0))
		}, 0, 5, []int{0}, true},
		{"stationary held press", func(p layout.Panel, r core.Rect) bool {
			p.HandleMouse(mouse(r, 0, tcell.Button1, 0))
			return p.HandleMouse(mouse(r, 0, tcell.Button1, 0))
		}, 0, 5, []int{0}, true},
		{"horizontal navigation", func(p layout.Panel, _ core.Rect) bool {
			return p.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", 0))
		}, 0, 5, []int{0}, true},
		{"keyboard boundary", func(p layout.Panel, _ core.Rect) bool {
			return p.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", 0))
		}, 0, 5, []int{0}, false},
	}
	for _, viewer := range viewers {
		for _, tc := range cases {
			t.Run(viewer.name+"/"+tc.name, func(t *testing.T) {
				p, shell := viewer.new(t)
				p.SetBounds(0, 0, 160, 40)
				shell.Grid.SetColumnWidth(0, 40)
				shell.Grid.SetSelectedCell(0, 0)
				shell.Details.Scroll = 5
				if got := tc.input(p, shell.Grid.Bounds()); got != tc.handled {
					t.Errorf("handled = %v, want %v", got, tc.handled)
				}
				if row := shell.Grid.SelectedRow(); row != tc.wantRow {
					t.Errorf("selected row = %d, want %d", row, tc.wantRow)
				}
				if scroll := shell.Details.Scroll; scroll != tc.wantScroll {
					t.Errorf("detail scroll = %d, want %d", scroll, tc.wantScroll)
				}
				if rows := shell.Grid.SelectedRows(); len(rows) != len(tc.wantRows) {
					t.Fatalf("selected rows = %v, want %v", rows, tc.wantRows)
				} else {
					for i, row := range rows {
						if row != tc.wantRows[i] {
							t.Fatalf("selected rows = %v, want %v", rows, tc.wantRows)
						}
					}
				}
			})
		}
	}
}

func TestViewerProgrammaticChangesStillResetDetails(t *testing.T) {
	t.Run("logs", func(t *testing.T) {
		lv := NewLogViewer(newTestApp(), nil, gosmo.ErrorLogSQLServer, 0)
		lv.entries = testLogEntries()
		lv.applyFilter()
		lv.Grid.SetSelectedRow(2)
		lv.Details.Scroll = 5
		lv.filter.SetValue("recovery")
		lv.applyFilter()
		if row, ok := lv.selectedLogRow(); !ok ||
			!strings.Contains(row.entry.Text, "Recovery") || lv.Details.Scroll != 0 {
			t.Fatalf("filter left the wrong details: row %+v, scroll %d", row, lv.Details.Scroll)
		}
	})
	t.Run("events find", func(t *testing.T) {
		v := newTestXEventViewer(t, 100)
		v.feed.autoScroll = false
		v.applyBatch(xeBatch{events: []xevent.Event{
			xeTestEvent("first", 1), xeTestEvent("second", 2), xeTestEvent("third", 3),
		}})
		v.Grid.SetSelectedRow(2)
		v.Details.Scroll = 5
		v.find = "second"
		v.findNext(1)
		if selectedName(v) != "second" || v.Details.Scroll != 0 {
			t.Fatalf("find left %q selected, scroll %d", selectedName(v), v.Details.Scroll)
		}
	})
}

func TestViewerValuePopupReceivesTheAppCopyShortcut(t *testing.T) {
	for _, name := range []string{"logs", "events"} {
		t.Run(name, func(t *testing.T) {
			a := newClipboardTestApp()
			a.menuBar = controls.NewMenuBar()
			var panel layout.Panel
			var view *containers.GridDetailView
			if name == "logs" {
				v := NewLogViewer(a, nil, gosmo.ErrorLogSQLServer, 0)
				v.entries = testLogEntries()
				v.applyFilter()
				panel, view = v, v.GridDetailView
			} else {
				v := NewXEventViewer(a, nil, "s", "", true)
				v.applyBatch(xeBatch{events: []xevent.Event{xeTestEvent("first event", 1)}})
				panel, view = v, v.GridDetailView
			}
			a.panels.AddPanel(panel)
			a.focusPanels()
			panel.SetBounds(0, 1, 160, 35)
			view.Grid.SetSelectedCell(0, 0)
			value := view.Grid.Row(0)[0]
			view.Grid.ShowValue()
			for range 2 {
				a.handleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModShift))
			}
			want := string([]rune(value)[:2])
			if !view.OverlayActive() || view.Grid.SelectedText() != want {
				t.Fatal("setup did not select the actual popup text through App routing")
			}
			var copied []string
			a.clip().Go = func(_ string, fn func()) { fn() }
			a.clip().NativeWrite = func(text string) bool {
				copied = append(copied, text)
				return true
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyCtrlC, "", 0))
			if len(copied) != 1 || copied[0] != want {
				t.Fatalf("Ctrl+C copied %q, want only the selected popup text %q", copied, want)
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
			a.handleKey(tcell.NewEventKey(tcell.KeyCtrlC, "", 0))
			if view.OverlayActive() || len(copied) != 1 {
				t.Fatal("closing the popup exposed the underlying grid to App clipboard dispatch")
			}
		})
	}
}
