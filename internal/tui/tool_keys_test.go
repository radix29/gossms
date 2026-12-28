package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/tuikit/controls"
)

// TestToolbarKeysNameTheirCommand: a key runs its command's cell by ID, so a
// row that gains or moves a cell does not hand the key to a neighbour. Each case
// puts a cell in front of the row and presses the key.
func TestToolbarKeysNameTheirCommand(t *testing.T) {
	f5 := tcell.NewEventKey(tcell.KeyF5, "", tcell.ModNone)
	rune_ := func(s string) *tcell.EventKey { return tcell.NewEventKey(tcell.KeyRune, s, tcell.ModNone) }
	check := func(t *testing.T, row *controls.ToolRow, label string, press func()) {
		t.Helper()
		i := slices.IndexFunc(row.Cells, func(c controls.ToolCell) bool { return strings.HasPrefix(c.Label, label) })
		if i < 0 {
			t.Fatalf("no %q cell", label)
		}
		fired := 0
		row.Cells[i].Action = func() { fired++ }
		row.Cells = append([]controls.ToolCell{{Label: "Decoy", Action: func() {}}}, row.Cells...)
		row.Disabled = func(int) bool { return false }
		press()
		if fired != 1 {
			t.Errorf("%q ran %d times, want 1", label, fired)
		}
	}

	t.Run("log viewer F5", func(t *testing.T) {
		lv := NewLogViewer(newTestApp(), nil, gosmo.ErrorLogSQLServer, 0)
		check(t, &lv.Tools, "Refresh", func() { lv.HandleKey(f5) })
	})
	t.Run("policy history F5", func(t *testing.T) {
		p := NewPolicyHistoryPanel(newTestApp(), nil, "")
		check(t, &p.Tools, "Refresh", func() { p.HandleKey(f5) })
	})
	t.Run("query store F5", func(t *testing.T) {
		p := NewQueryStorePanel(newTestApp(), nil, "db", "")
		check(t, &p.sel, "Refresh", func() { p.handleReportKey(f5) })
	})
	for _, c := range []struct{ key, label string }{
		{"+", "Zoom +"}, {"-", "Zoom -"}, {"f", "Fit"}, {"1", "1:1"}, {"m", "Mode:"},
		{"b", "Bright +"}, {"B", "Bright -"}, {"c", "Contrast +"}, {"C", "Contrast -"}, {"r", "Reset"},
	} {
		t.Run("picture "+c.key, func(t *testing.T) {
			pp := newPicturePanelShell(newTestApp(), "a.png")
			check(t, &pp.tools, c.label, func() { pp.HandleKey(rune_(c.key)) })
		})
	}
}
