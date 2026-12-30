package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/activity"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
)

func newProgressMonitor(t *testing.T, rows ...gosmo.RequestProgress) *ActivityMonitor {
	t.Helper()
	a, _ := newStatusTestApp(t, 200, 40)
	am := NewActivityMonitor(a, &db.ServerConn{Opts: config.Connection{Server: "SQLDEMO01"}})
	t.Cleanup(am.Close)
	a.jumpToPanel(a.panels.AddPanel(am))
	am.setTab(amTabProgress)
	am.applySample(progressSample(rows...))
	am.SetBounds(0, 0, 200, 40)
	return am
}

func progressSample(rows ...gosmo.RequestProgress) activity.Sample {
	s := waitsSample(0)
	s.Progress = activity.Progress{At: waitsTestTime, Rows: rows}
	return s
}

func TestProgressTabRows(t *testing.T) {
	start := time.Date(2026, 12, 30, 23, 59, 0, 0, time.UTC)
	am := newProgressMonitor(t,
		gosmo.RequestProgress{SessionID: 61, Command: "BACKUP DATABASE", PercentComplete: 25.04, Remaining: 90 * time.Second,
			StartTime: start, Elapsed: 30 * time.Second, Status: "suspended", WaitType: "BACKUPIO", DatabaseName: "Sales",
			LoginName: "sa", ProgramName: "SSMS", Statement: "\n BACKUP DATABASE Sales"},
		gosmo.RequestProgress{SessionID: 62, Command: "DBCC", StartTime: start, Elapsed: time.Second, BlockingSessionID: 61})
	g := am.progress.grid
	if got, want := g.Row(0), []string{"61", "BACKUP DATABASE", "25.0", "00:01:30", "2026-12-31 00:01:00", "00:00:30", "Sales",
		"suspended", "BACKUPIO", "", "sa", "SSMS", "BACKUP DATABASE Sales"}; !slices.Equal(got, want) {
		t.Errorf("row = %q, want %q", got, want)
	}
	// Nothing reported yet is blank, not 0.0 and an end that has passed.
	if got := g.Row(1); got[2] != "" || got[3] != "" || got[4] != "" || got[9] != "61" {
		t.Errorf("row without a percentage = %q", got)
	}
	rows := amRender(am, 200, 40)
	for _, want := range []string{"Progress", "BACKUP DATABASE", "2 running", "Pause", "Refresh rate:"} {
		if !amRowsContain(rows, want) {
			t.Errorf("the tab does not show %q", want)
		}
	}
	if latest, _ := am.store.Latest(); latest.Progress.Rows != nil {
		t.Error("the store keeps the statement texts")
	}
	g.SetSelectedRow(1)
	if id, ok := am.progress.selectedSession(); !ok || id != 62 {
		t.Errorf("selected session %d, %v", id, ok)
	}
}

// A refresh must not take a selection being copied, nor go unsaid.
func TestProgressTabKeepsASelection(t *testing.T) {
	am := newProgressMonitor(t, gosmo.RequestProgress{SessionID: 61}, gosmo.RequestProgress{SessionID: 62})
	p := am.progress
	am.SetActive(true)
	am.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModShift))
	am.applySample(progressSample())
	if p.grid.Data().Rows.Len() != 2 || !strings.Contains(p.grid.Status(), waitsHeld) {
		t.Fatalf("%d rows, status %q", p.grid.Data().Rows.Len(), p.grid.Status())
	}
	p.grid.SetSelectedCell(0, 0)
	p.sync()
	if p.grid.Data().Rows.Len() != 0 || !strings.HasPrefix(p.grid.Status(), "No backup") {
		t.Errorf("let go: %d rows, status %q", p.grid.Data().Rows.Len(), p.grid.Status())
	}
}
