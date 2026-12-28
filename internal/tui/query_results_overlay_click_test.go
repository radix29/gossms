package tui

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/query"
)

// A press outside an open results overlay follows the overlay's own rule
// through App routing: a fresh left press closes the cell menu and is spent
// (the next click reaches the tab or cell), a right-click reopens the menu
// where it landed, and the Show Value popup swallows outside presses.
func TestQueryResultsOverlayOutsidePressThroughApp(t *testing.T) {
	cases := []struct {
		overlay, target string
		button          tcell.ButtonMask
	}{
		{"cell-menu", "messages-tab", tcell.Button1},
		{"cell-menu", "data-cell", tcell.Button1},
		{"cell-menu", "data-cell", tcell.Button2},
		{"value-popup", "data-cell", tcell.Button1},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%s/%s/%d", tc.overlay, tc.target, tc.button), func(t *testing.T) {
			a, screen := newStatusTestApp(t, 160, 40)
			a.cfg.MaxCellLength = config.DefaultMaxCellLength
			qp := NewQueryPanel(a, "Query")
			t.Cleanup(qp.Close)
			a.jumpToPanel(a.panels.AddPanel(qp))
			a.focusPanels()
			rows := make([][]string, 12)
			for i := range rows {
				rows[i] = []string{fmt.Sprintf("cell-%02d", i), "x"}
			}
			qp.setResult(&query.Result{
				Sets:     []query.ResultSet{{Columns: []string{"Value", "Other"}, Rows: rows}},
				Messages: []query.Message{{Text: "(12 rows affected)"}},
			}, false)
			a.layoutAll()
			a.draw()
			click := func(x, y int, button tcell.ButtonMask) {
				a.handleEvent(tcell.NewEventMouse(x, y, button, 0))
				a.handleEvent(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
				a.draw()
			}
			find := func(text string) (int, int) {
				for y := range 40 {
					if i := strings.Index(screen.Row(y), text); i >= 0 {
						return utf8.RuneCountInString(screen.Row(y)[:i]), y
					}
				}
				t.Fatalf("%q is not painted", text)
				return 0, 0
			}
			x, y := find("cell-01")
			click(x+1, y, tcell.Button1)
			if tc.overlay == "cell-menu" {
				click(x+1, y, tcell.Button2)
			} else {
				qp.results.ShowValue()
				a.draw()
			}
			if !qp.results.OverlayActive() {
				t.Fatal("results overlay did not open")
			}
			msgIndex := qp.messagesTabIndex()
			const targetRow = 11 // clear of the menu
			if tc.target == "messages-tab" {
				seg := qp.tabs.Segments()[msgIndex][0]
				x, y = seg.X+1, qp.tabs.BarView().Bounds().Y
				if !strings.HasPrefix(string([]rune(screen.Row(y))[seg.X:]), " Messages") &&
					!strings.HasPrefix(string([]rune(screen.Row(y))[seg.X:]), "Messages") {
					t.Fatalf("Messages label is not painted at its segment: %q", screen.Row(y))
				}
			} else {
				x, y = find(fmt.Sprintf("cell-%02d", targetRow))
				x++
			}
			click(x, y, tc.button)
			row, _ := qp.results.CursorCell()
			switch {
			case tc.overlay == "value-popup":
				if !qp.results.OverlayActive() || row != 1 {
					t.Fatalf("value popup open=%v cursor=%d, want the outside press swallowed", qp.results.OverlayActive(), row)
				}
				return
			case tc.button == tcell.Button2:
				if !qp.results.OverlayActive() || row != targetRow {
					t.Fatalf("menu open=%v cursor=%d, want the menu reopened on row %d", qp.results.OverlayActive(), row, targetRow)
				}
				return
			}
			if qp.results.OverlayActive() || qp.OverlayActive() || qp.tabs.ActiveIndex() != 0 || row != 1 {
				t.Fatalf("closing press: open=%v tab=%d cursor=%d, want closed and spent",
					qp.results.OverlayActive(), qp.tabs.ActiveIndex(), row)
			}
			click(x, y, tcell.Button1)
			if tc.target == "messages-tab" {
				if qp.tabs.ActiveIndex() != msgIndex {
					t.Fatalf("next click left tab %d active, want Messages", qp.tabs.ActiveIndex())
				}
			} else if row, _ := qp.results.CursorCell(); row != targetRow {
				t.Fatalf("next click left cursor on row %d, want %d", row, targetRow)
			}
		})
	}
}
