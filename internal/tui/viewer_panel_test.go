package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/xevent"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
)

func TestViewerDetailsFollowSelection(t *testing.T) {
	viewers := []struct {
		name string
		new  func(*testing.T) (layout.Panel, *viewerPanel)
	}{
		{"logs", func(t *testing.T) (layout.Panel, *viewerPanel) {
			lv := NewLogViewer(newTestApp(), nil, gosmo.ErrorLogSQLServer, 0)
			lv.entries = testLogEntries()
			lv.applyFilter()
			return lv, &lv.viewerPanel
		}},
		{"events", func(t *testing.T) (layout.Panel, *viewerPanel) {
			v := newTestXEventViewer(t, 100)
			v.feed.autoScroll = false
			v.applyBatch(xeBatch{events: []xevent.Event{
				xeTestEvent("first", 1), xeTestEvent("second", 2), xeTestEvent("third", 3),
			}})
			return v, &v.viewerPanel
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
				shell.grid.SetColumnWidth(0, 40)
				shell.grid.SetSelectedCell(0, 0)
				shell.detail.Scroll = 5
				if got := tc.input(p, shell.gridRect); got != tc.handled {
					t.Errorf("handled = %v, want %v", got, tc.handled)
				}
				if row := shell.grid.SelectedRow(); row != tc.wantRow {
					t.Errorf("selected row = %d, want %d", row, tc.wantRow)
				}
				if scroll := shell.detail.Scroll; scroll != tc.wantScroll {
					t.Errorf("detail scroll = %d, want %d", scroll, tc.wantScroll)
				}
				if rows := shell.grid.SelectedRows(); len(rows) != len(tc.wantRows) {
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
		lv.grid.SetSelectedRow(2)
		lv.detail.Scroll = 5
		lv.filter.SetValue("recovery")
		lv.applyFilter()
		if row, ok := lv.selectedLogRow(); !ok ||
			!strings.Contains(row.entry.Text, "Recovery") || lv.detail.Scroll != 0 {
			t.Fatalf("filter left the wrong details: row %+v, scroll %d", row, lv.detail.Scroll)
		}
	})
	t.Run("events find", func(t *testing.T) {
		v := newTestXEventViewer(t, 100)
		v.feed.autoScroll = false
		v.applyBatch(xeBatch{events: []xevent.Event{
			xeTestEvent("first", 1), xeTestEvent("second", 2), xeTestEvent("third", 3),
		}})
		v.grid.SetSelectedRow(2)
		v.detail.Scroll = 5
		v.find = "second"
		v.findNext(1)
		if selectedName(v) != "second" || v.detail.Scroll != 0 {
			t.Fatalf("find left %q selected, scroll %d", selectedName(v), v.detail.Scroll)
		}
	})
}
