package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

func TestAGDashboardFocusChangesBeforeDraw(t *testing.T) {
	d := &AGDashboard{
		app: newTestApp(), topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid(),
	}
	d.SetBounds(0, 0, 100, 24)
	d.SetActive(true)
	if !d.topGrid.Focused() || d.bottomGrid.Focused() {
		t.Fatal("activation waited for Draw to focus the top grid")
	}
	d.HandleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if d.topGrid.Focused() || !d.bottomGrid.Focused() {
		t.Fatal("Tab waited for Draw to transfer actual child focus")
	}
	d.SetActive(false)
	if d.topGrid.Focused() || d.bottomGrid.Focused() {
		t.Fatal("blur left an actual grid focused")
	}
	d.SetActive(true)
	d.SetBounds(0, 0, 100, 12)
	if !d.topGrid.Focused() || d.bottomGrid.Focused() {
		t.Fatal("resize left focus on the unavailable bottom grid")
	}
}

func TestAGDashboardClipboardFollowsFocusedGrid(t *testing.T) {
	a := newClipboardTestApp()
	a.menuBar = controls.NewMenuBar()
	d := &AGDashboard{app: a, topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid()}
	a.panels.AddPanel(d)
	a.panels.SetBounds(0, 0, 100, 24)
	d.topGrid.SetData([]string{"Name"}, [][]string{{"top"}})
	d.bottomGrid.SetData([]string{"Name"}, [][]string{{"bottom"}})
	a.focusPanels()
	for _, grid := range []*controls.DataGrid{d.topGrid, d.bottomGrid} {
		if got := a.activeClipboardTarget(); got != clipboardTarget(grid) {
			t.Fatalf("dashboard clipboard target = %T, want the focused grid", got)
		}
		a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", 0))
	}
	if a.panels.Focused() || a.activeClipboardTarget() != nil {
		t.Fatal("dashboard clipboard remained active after Tab returned to Explorer")
	}
}

func TestAGDashboardTabReturnsToExplorerAfterBothGrids(t *testing.T) {
	a := newTestApp()
	a.menuBar = controls.NewMenuBar()
	d := &AGDashboard{app: a, topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid()}
	a.panels.AddPanel(d)
	a.panels.SetBounds(0, 0, 100, 24)
	a.focusExplorer()
	for range 3 {
		a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
		if !a.panels.Focused() || d.regions.Selected() {
			t.Fatal("Tab did not enter the top Always On grid")
		}
		a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
		if !a.panels.Focused() || !d.regions.Selected() {
			t.Fatal("Tab did not reach the bottom Always On grid")
		}
		a.handleKey(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
		if a.panels.Focused() || d.regions.Selected() {
			t.Fatal("Always On trapped Tab instead of returning to Explorer")
		}
	}
	for _, tc := range []struct {
		name string
		key  *tcell.EventKey
	}{
		{"legacy", tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModNone)},
		{"advanced", tcell.NewEventKeyEx(tcell.KeyTab, "", tcell.ModShift, true, tcell.KeyTab, 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a.panels.SetBounds(0, 0, 100, 24)
			a.focusExplorer()
			for range 3 {
				a.handleKey(tc.key)
				if !a.panels.Focused() || !d.regions.Selected() {
					t.Fatal("Shift+Tab did not enter the bottom Always On grid from Explorer")
				}
				a.handleKey(tc.key)
				if !a.panels.Focused() || d.regions.Selected() {
					t.Fatal("Shift+Tab did not return to the top Always On grid")
				}
				a.handleKey(tc.key)
				if a.panels.Focused() {
					t.Fatal("Shift+Tab did not return from Always On to Explorer")
				}
			}
			for _, height := range []int{6, 12, 13, 14} {
				a.panels.SetBounds(0, 0, 100, height)
				d.topGrid.SetData([]string{"Name"}, [][]string{{"top one"}, {"top two"}})
				d.bottomGrid.SetData([]string{"Name"}, [][]string{{"bottom one"}, {"bottom two"}})
				d.regions.Select(true)
				a.focusExplorer()
				a.handleKey(tc.key)
				if !a.panels.Focused() || d.regions.Selected() {
					t.Fatal("Shift+Tab did not skip the bottom Always On grid without visible data rows")
				}
				a.handleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
				wantRow := 1
				if height == 6 {
					wantRow = 0
				}
				if d.topGrid.SelectedRow() != wantRow || d.bottomGrid.SelectedRow() != 0 {
					t.Fatal("Down did not navigate the top grid after compact reverse entry")
				}
				a.handleKey(tc.key)
				if a.panels.Focused() {
					t.Fatal("Shift+Tab did not return from Always On to Explorer")
				}
			}
		})
	}
}

func TestAGDashboardTabWrapsWhenExplorerHidden(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  *tcell.EventKey
	}{
		{"forward", tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone)},
		{"legacy-reverse", tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModNone)},
		{"advanced-reverse", tcell.NewEventKeyEx(tcell.KeyTab, "", tcell.ModShift, true, tcell.KeyTab, 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, bounds := range []struct {
				height     int
				wantBottom bool
			}{{8, false}, {12, false}, {13, false}, {14, false}, {15, false}, {16, true}, {24, true}} {
				t.Run(fmt.Sprint(bounds.height), func(t *testing.T) {
					a := newTestApp()
					a.menuBar = controls.NewMenuBar()
					a.explorerSplit = newVerticalSplitter()
					a.explorerSplit.SetCollapsed(layout.CollapseFirst)
					d := &AGDashboard{app: a, topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid()}
					a.panels.AddPanel(d)
					a.panels.SetBounds(0, 0, 100, bounds.height)
					a.focusPanels()
					for range 3 {
						a.handleKey(tc.key)
						if !a.panels.Focused() || d.regions.Selected() != bounds.wantBottom {
							t.Fatal("Tab did not select the next visible Always On grid")
						}
						a.handleKey(tc.key)
						if !a.panels.Focused() || d.regions.Selected() {
							t.Fatal("Tab did not wrap from the bottom to the top Always On grid")
						}
					}
				})
			}
		})
	}
}

func TestAGDashboardResizeKeepsFocusOnVisibleGrid(t *testing.T) {
	for _, tc := range []struct {
		height     int
		wantBottom bool
	}{{7, false}, {8, false}, {11, false}, {12, false}, {13, false}, {14, true}} {
		t.Run(fmt.Sprint(tc.height), func(t *testing.T) {
			d := &AGDashboard{topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid()}
			d.SetBounds(0, 0, 100, 24)
			d.regions.Select(true)
			d.SetBounds(0, 0, 100, tc.height)
			if d.regions.Selected() != tc.wantBottom {
				t.Fatal("resizing did not preserve focus on a grid with visible data rows")
			}
			d.SetBounds(0, 0, 100, 24)
			if d.regions.Selected() != tc.wantBottom {
				t.Fatal("growing the dashboard moved focus away from the visible grid")
			}
		})
	}
}

func TestAGDashboardCompactRegionsDoNotOverwriteHeaderOrHint(t *testing.T) {
	for _, height := range []int{7, 8, 9, 10} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			d := &AGDashboard{
				app: newTestApp(), conn: &db.ServerConn{Opts: config.Connection{Server: "fixture"}},
				topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid(),
				snap: agSnapshot{allGroup: true},
			}
			d.topGrid.SetData([]string{"Replica"}, [][]string{{"one"}})
			d.bottomGrid.SetData([]string{"Database"}, nil)
			d.SetBounds(0, 0, 100, height)
			top, bottom := d.topGrid.Bounds(), d.bottomGrid.Bounds()
			wantY, wantH := agDashHeaderRows+1, 4
			if height < 9 {
				wantY, wantH = agDashHeaderRows, height-agDashHeaderRows-1
			}
			if top.Y != wantY || top.H != wantH || top.Bottom() > height-1 ||
				bottom.Bottom() > height-1 || bottom.H != 0 || bottom.Y != height-1 {
				t.Fatalf("height %d overlaps reserved rows: top=%+v bottom=%+v", height, top, bottom)
			}
			s := tuikittest.NewScreen(100, height)
			d.Draw(s)
			if !strings.Contains(s.Snapshot(), "This instance has no availability groups.") {
				t.Fatal("a compact section title overwrote the actual header note")
			}
			if !strings.Contains(s.Snapshot(), "F5 Refresh") {
				t.Fatal("the compact grid overwrote the actual hint row")
			}
			if height >= 8 && !strings.Contains(s.Snapshot(), "one") {
				t.Fatal("a compact section title displaced the actual data row")
			}
		})
	}
}

func TestAGDashboardWithoutDataSpaceHasNoDataTarget(t *testing.T) {
	for _, height := range []int{0, 6, 7} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			a := newClipboardTestApp()
			a.menuBar = controls.NewMenuBar()
			d := &AGDashboard{app: a, topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid()}
			d.topGrid.SetData([]string{"Name"}, [][]string{{"one"}, {"two"}})
			d.bottomGrid.SetData([]string{"Name"}, [][]string{{"bottom one"}, {"bottom two"}})
			d.snap = agSnapshot{allGroup: true, groups: []agGroupRollup{
				{group: &gosmo.AvailabilityGroup{Name: "one"}},
				{group: &gosmo.AvailabilityGroup{Name: "two"}},
			}}
			a.panels.AddPanel(d)
			a.panels.SetBounds(0, 0, 100, height+2)
			a.focusPanels()
			a.handleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
			a.handleKey(tcell.NewEventKey(tcell.KeyEnd, "", 0))
			if d.topGrid.SelectedRow() != 0 || d.bottomGrid.SelectedRow() != 0 {
				t.Fatal("keys changed a hidden grid's remembered selection")
			}
			if a.activeClipboardTarget() != nil {
				t.Fatal("Copy resolved to hidden grid data")
			}
			if d.selectedGroup() != "" {
				t.Fatal("Enter could resolve an invisible group")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
			if a.panels.ActivePanel() != d {
				t.Fatal("Enter opened an invisible group")
			}
			a.panels.SetBounds(0, 0, 100, 25)
			if a.activeClipboardTarget() != clipboardTarget(d.topGrid) {
				t.Fatal("growing did not restore the visible grid target")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyDown, "", 0))
			if d.topGrid.SelectedRow() != 1 {
				t.Fatal("growing did not restore data navigation")
			}
		})
	}
}

func TestAGDashboardChromePressDoesNotBecomeGridPress(t *testing.T) {
	for _, area := range []string{"header", "top bar", "bottom bar", "hint"} {
		t.Run(area, func(t *testing.T) {
			a := newTestApp()
			d := &AGDashboard{app: a, topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid()}
			d.topGrid.SetData([]string{"Name"}, [][]string{{"top one"}, {"top two"}})
			d.bottomGrid.SetData([]string{"Name"}, [][]string{{"bottom one"}, {"bottom two"}})
			a.panels.AddPanel(d)
			a.panels.SetBounds(0, 0, 100, 25)
			y := map[string]int{
				"header": d.rect.Y, "top bar": d.topGrid.Bounds().Y - 1,
				"bottom bar": d.bottomGrid.Bounds().Y - 1, "hint": d.rect.Bottom() - 1,
			}[area]
			a.panels.HandleMouse(tcell.NewEventMouse(2, y, tcell.Button1, 0))
			x, y := d.bottomGrid.Bounds().X+2, d.bottomGrid.Bounds().Y+3
			a.panels.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			if d.regions.Selected() || d.topGrid.SelectedRow() != 0 || d.bottomGrid.SelectedRow() != 0 {
				t.Fatal("held chrome press became a fresh grid press")
			}
			a.panels.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
			a.panels.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			a.panels.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
			if !d.regions.Selected() || d.bottomGrid.SelectedRow() != 1 {
				t.Fatal("release did not restore fresh grid input")
			}
		})
	}
}

func TestAGDashboardMouseFocusSkipsGridsWithoutDataSpace(t *testing.T) {
	for _, button := range []tcell.ButtonMask{tcell.Button1, tcell.WheelUp} {
		for _, hidden := range []bool{false, true} {
			for _, height := range []int{13, 14} {
				t.Run(fmt.Sprintf("%d/hidden=%t/height=%d", button, hidden, height), func(t *testing.T) {
					a := newClipboardTestApp()
					a.menuBar = controls.NewMenuBar()
					a.explorerSplit = newVerticalSplitter()
					if hidden {
						a.explorerSplit.SetCollapsed(layout.CollapseFirst)
					}
					d := &AGDashboard{app: a, topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid()}
					d.topGrid.SetData([]string{"Name"}, [][]string{{"top one"}, {"top two"}})
					d.bottomGrid.SetData([]string{"Name"}, [][]string{{"bottom one"}, {"bottom two"}})
					a.panels.AddPanel(d)
					a.panels.SetBounds(0, 0, 100, height+2)
					a.focusPanels()
					x, y := d.bottomGrid.Bounds().X+2, d.bottomGrid.Bounds().Y+1
					d.HandleMouse(tcell.NewEventMouse(x, y, button, 0))
					d.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
					a.handleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
					target := d.topGrid
					if height == 14 {
						target = d.bottomGrid
					}
					if target.SelectedRow() != 1 {
						t.Fatal("Down did not reach the grid with visible data")
					}
					other := d.bottomGrid
					if target == d.bottomGrid {
						other = d.topGrid
					}
					if other.SelectedRow() != 0 {
						t.Fatal("mouse input redirected navigation to the wrong grid")
					}
					if a.activeClipboardTarget() != clipboardTarget(target) {
						t.Fatal("Copy did not retain the visible keyboard target")
					}
				})
			}
		}
	}
}

// Estimated data loss and recovery time are derived here, not reported by SQL
// Server, and a wrong value is one a DBA would act on.

func TestComputeDatabaseMetricsDataLossIsMeasuredAgainstThePrimary(t *testing.T) {
	base := time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC)
	dbs := []*gosmo.AvailabilityDatabase{
		{DatabaseName: "db1", ReplicaServerName: "p", IsPrimaryReplica: true, LastCommitTime: base},
		{DatabaseName: "db1", ReplicaServerName: "s", LastCommitTime: base.Add(-45 * time.Second)},
	}
	got := agComputeDatabaseMetrics(dbs)

	// The primary's data loss stays blank, not "the primary is losing data".
	if got[0].HasDataLoss {
		t.Errorf("primary row reports data loss %v", got[0].DataLoss)
	}
	if !got[1].HasDataLoss || got[1].DataLoss != 45*time.Second {
		t.Errorf("secondary data loss = %v (known=%v), want 45s", got[1].DataLoss, got[1].HasDataLoss)
	}
}

func TestComputeDatabaseMetricsDataLossEdgeCases(t *testing.T) {
	base := time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC)

	// A secondary commit after the primary's is clock skew, not negative loss.
	ahead := agComputeDatabaseMetrics([]*gosmo.AvailabilityDatabase{
		{DatabaseName: "db1", ReplicaServerName: "p", IsPrimaryReplica: true, LastCommitTime: base},
		{DatabaseName: "db1", ReplicaServerName: "s", LastCommitTime: base.Add(2 * time.Second)},
	})
	if !ahead[1].HasDataLoss || ahead[1].DataLoss != 0 {
		t.Errorf("secondary ahead of primary = %v, want a clamped 0", ahead[1].DataLoss)
	}

	// No commit time on either side is unknown, not zero.
	for _, tt := range []struct {
		name string
		dbs  []*gosmo.AvailabilityDatabase
	}{
		{"secondary has no commit time", []*gosmo.AvailabilityDatabase{
			{DatabaseName: "db1", ReplicaServerName: "p", IsPrimaryReplica: true, LastCommitTime: base},
			{DatabaseName: "db1", ReplicaServerName: "s"},
		}},
		{"primary has no commit time", []*gosmo.AvailabilityDatabase{
			{DatabaseName: "db1", ReplicaServerName: "p", IsPrimaryReplica: true},
			{DatabaseName: "db1", ReplicaServerName: "s", LastCommitTime: base},
		}},
		{"no primary row at all", []*gosmo.AvailabilityDatabase{
			{DatabaseName: "db1", ReplicaServerName: "s", LastCommitTime: base},
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := agComputeDatabaseMetrics(tt.dbs)
			last := got[len(got)-1]
			if last.HasDataLoss {
				t.Errorf("data loss reported as %v, want unknown", last.DataLoss)
			}
		})
	}

	// Data loss is per database; another database's primary mustn't supply the
	// reference.
	cross := agComputeDatabaseMetrics([]*gosmo.AvailabilityDatabase{
		{DatabaseName: "db1", ReplicaServerName: "p", IsPrimaryReplica: true, LastCommitTime: base},
		{DatabaseName: "db2", ReplicaServerName: "s", LastCommitTime: base.Add(-90 * time.Second)},
	})
	if cross[1].HasDataLoss {
		t.Error("db2's secondary took its reference commit time from db1's primary")
	}
}

// A synchronized secondary has every commit hardened; last_commit_time follows
// redo, so with redo blocked it trails without anything being at risk.
func TestSynchronizedReplicaHasNoDataLoss(t *testing.T) {
	base := time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC)
	loss := func(state gosmo.SynchronizationState, commit time.Time) agDatabaseMetrics {
		return agComputeDatabaseMetrics([]*gosmo.AvailabilityDatabase{
			{DatabaseName: "db1", ReplicaServerName: "p", IsPrimaryReplica: true, SynchronizationState: "SYNCHRONIZED", LastCommitTime: base},
			{DatabaseName: "db1", ReplicaServerName: "s", SynchronizationState: state, LastCommitTime: commit},
		})[1]
	}
	for _, commit := range []time.Time{base.Add(-time.Minute), {}} {
		if m := loss("SYNCHRONIZED", commit); !m.HasDataLoss || m.DataLoss != 0 {
			t.Errorf("synchronized, last commit %v: loss = %v, known %v; want a known zero", commit, m.DataLoss, m.HasDataLoss)
		}
	}
	if m := loss("SYNCHRONIZING", base.Add(-time.Minute)); m.DataLoss != time.Minute {
		t.Errorf("synchronizing: loss = %v, want the minute it trails by", m.DataLoss)
	}
}

func TestComputeDatabaseMetricsRecoveryTime(t *testing.T) {
	tests := []struct {
		name      string
		state     gosmo.SynchronizationState
		redoQueue int64
		redoRate  int64
		want      time.Duration
		known     bool
	}{
		{"draining", "SYNCHRONIZING", 1000, 250, 4 * time.Second, true},
		// Caught up (rate 0, queue 0) is a known zero; blank would look like a
		// stall.
		{"nothing queued", "SYNCHRONIZED", 0, 0, 0, true},
		{"nothing queued, asynchronous", "SYNCHRONIZING", 0, 0, 0, true},
		// Its queue is empty because no log ever arrived.
		{"never connected", "NOT SYNCHRONIZING", 0, 0, 0, false},
		{"not seeded", "", 0, 0, 0, false},
		// A queue with no rate can't be turned into a time: unknown, not
		// instant.
		{"queued but no rate", "SYNCHRONIZED", 5000, 0, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := agComputeDatabaseMetrics([]*gosmo.AvailabilityDatabase{
				{DatabaseName: "db1", ReplicaServerName: "s", SynchronizationState: tt.state, RedoQueueKB: tt.redoQueue, RedoRateKBps: tt.redoRate},
			})[0]
			if got.HasRecoveryTime != tt.known {
				t.Fatalf("known = %v, want %v", got.HasRecoveryTime, tt.known)
			}
			if tt.known && got.RecoveryTime != tt.want {
				t.Errorf("recovery time = %v, want %v", got.RecoveryTime, tt.want)
			}
		})
	}

	// The primary has no redo queue.
	primary := agComputeDatabaseMetrics([]*gosmo.AvailabilityDatabase{
		{DatabaseName: "db1", ReplicaServerName: "p", IsPrimaryReplica: true, RedoQueueKB: 900, RedoRateKBps: 300},
	})[0]
	if primary.HasRecoveryTime {
		t.Errorf("primary row reports a recovery time of %v", primary.RecoveryTime)
	}
}

func TestAGDurationRendersUnknownAsADash(t *testing.T) {
	if got := agDuration(0, false); got != "—" {
		t.Errorf("unknown duration = %q, want an em dash — %q would claim a fact", got, got)
	}
	for _, tt := range []struct {
		d    time.Duration
		want string
	}{
		{0, "0s"},
		{500 * time.Millisecond, "0s"},
		{45 * time.Second, "45s"},
		{90 * time.Second, "1m 30s"},
		{3*time.Hour + 4*time.Minute, "3h 04m"},
	} {
		if got := agDuration(tt.d, true); got != tt.want {
			t.Errorf("agDuration(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
}

func TestReplicaIssuesNamesWhatIsWrong(t *testing.T) {
	healthy := &gosmo.AvailabilityReplica{
		ReplicaServerName: "ubusql2", ConnectedState: "CONNECTED",
		RecoveryHealth: "ONLINE", SynchronizationHealth: "HEALTHY",
	}
	if got := agReplicaIssues(healthy, nil); got != "" {
		t.Errorf("healthy replica reports issues %q", got)
	}

	// A replica with no state row (a secondary's view of peers) has empty
	// fields, not an issue.
	if got := agReplicaIssues(&gosmo.AvailabilityReplica{ReplicaServerName: "ubusql1"}, nil); got != "" {
		t.Errorf("replica with no DMV state reports issues %q", got)
	}

	disconnected := &gosmo.AvailabilityReplica{
		ReplicaServerName: "ubusql2", ConnectedState: "DISCONNECTED",
		SynchronizationHealth: "NOT_HEALTHY",
	}
	got := agReplicaIssues(disconnected, nil)
	if !strings.HasPrefix(got, "Disconnected") {
		t.Errorf("issues = %q, want the connection state first — it explains everything below it", got)
	}
	if !strings.Contains(got, "Not healthy") {
		t.Errorf("issues = %q, want the synchronization health too", got)
	}

	suspended := agReplicaIssues(healthy, []agDatabaseMetrics{
		{DB: &gosmo.AvailabilityDatabase{ReplicaServerName: "ubusql2", IsSuspended: true}},
		{DB: &gosmo.AvailabilityDatabase{ReplicaServerName: "ubusql2"}},
		// Another replica's suspended database doesn't count.
		{DB: &gosmo.AvailabilityDatabase{ReplicaServerName: "ubusql1", IsSuspended: true}},
	})
	if suspended != "1 database(s) suspended" {
		t.Errorf("issues = %q, want exactly one suspended database counted", suspended)
	}

	// An old connect error is reported only when nothing current is.
	stale := &gosmo.AvailabilityReplica{
		ReplicaServerName: "ubusql2", ConnectedState: "DISCONNECTED", LastConnectErrorNumber: 35206,
	}
	if got := agReplicaIssues(stale, nil); strings.Contains(got, "35206") {
		t.Errorf("issues = %q, want the live problem alone while one exists", got)
	}
	quiet := &gosmo.AvailabilityReplica{
		ReplicaServerName: "ubusql2", ConnectedState: "CONNECTED", LastConnectErrorNumber: 35206,
	}
	if got := agReplicaIssues(quiet, nil); !strings.Contains(got, "35206") {
		t.Errorf("issues = %q, want the last connect error when nothing else is wrong", got)
	}
}

func TestReplicaSyncSummaryListsEveryDistinctState(t *testing.T) {
	r := &gosmo.AvailabilityReplica{ReplicaServerName: "ubusql2"}
	dbs := []agDatabaseMetrics{
		{DB: &gosmo.AvailabilityDatabase{ReplicaServerName: "ubusql2", SynchronizationState: "SYNCHRONIZED"}},
		{DB: &gosmo.AvailabilityDatabase{ReplicaServerName: "ubusql2", SynchronizationState: "SYNCHRONIZING"}},
		{DB: &gosmo.AvailabilityDatabase{ReplicaServerName: "ubusql2", SynchronizationState: "SYNCHRONIZED"}},
		{DB: &gosmo.AvailabilityDatabase{ReplicaServerName: "ubusql1", SynchronizationState: "NOT SYNCHRONIZING"}},
	}
	if got, want := agReplicaSyncSummary(r, dbs), "Synchronized, Synchronizing"; got != want {
		t.Errorf("summary = %q, want %q", got, want)
	}
}

// Updates of the same rows must not move scroll or cursor on a poll.
func TestSetRowsPreservesScrollWhenTheShapeIsUnchanged(t *testing.T) {
	d := &AGDashboard{topGrid: controls.NewDataGrid()}
	d.topGrid.SetBounds(0, 0, 80, 8)

	first := make([][]string, 20)
	for i := range first {
		first[i] = []string{fmt.Sprintf("r%02d", i), "old"}
	}
	d.setRows(d.topGrid, &d.topRows, []string{"Replica", "State"}, first, 1)
	d.topGrid.SetSelectedRow(15)
	scroll, sel := d.topGrid.ScrollRow(), d.topGrid.SelectedRow()
	if scroll == 0 {
		t.Fatal("test setup: selecting row 15 in an 8-row grid should have scrolled")
	}

	second := make([][]string, 20)
	for i := range second {
		second[i] = []string{fmt.Sprintf("r%02d", i), "new"}
	}
	d.setRows(d.topGrid, &d.topRows, []string{"Replica", "State"}, second, 1)

	if got := d.topGrid.ScrollRow(); got != scroll {
		t.Errorf("scroll moved from %d to %d on a same-shape refresh", scroll, got)
	}
	if got := d.topGrid.SelectedRow(); got != sel {
		t.Errorf("selection moved from %d to %d on a same-shape refresh", sel, got)
	}
	if got := d.topGrid.Row(15)[1]; got != "new" {
		t.Errorf("row 15 still reads %q — the refresh did not reach the grid", got)
	}

	// A shorter list clamps the scroll: all five rows fit.
	d.setRows(d.topGrid, &d.topRows, []string{"Replica", "State"}, second[:5], 1)
	if got := d.topGrid.ScrollRow(); got != 0 {
		t.Errorf("scroll = %d after the row count changed, want a reset to 0", got)
	}
}

// TestAGDashboardCursorFollowsItsRowAcrossRefreshes is C13: the cursor stayed on
// its index, so one replica leaving as another joined moved it to a different
// replica, and any change of row count sent it to row 0.
func TestAGDashboardCursorFollowsItsRowAcrossRefreshes(t *testing.T) {
	// Rows come in name order, as gosmo reads them. Each replica hosts two
	// databases whose names differ only by case.
	oneGroup := func(names ...string) agSnapshot {
		var replicas []*gosmo.AvailabilityReplica
		var dbs []*gosmo.AvailabilityDatabase
		for _, n := range names {
			replicas = append(replicas, &gosmo.AvailabilityReplica{ReplicaServerName: n})
		}
		for _, db := range []string{"App", "app"} {
			for _, n := range names {
				dbs = append(dbs, &gosmo.AvailabilityDatabase{DatabaseName: db, ReplicaServerName: n})
			}
		}
		return agSnapshot{group: &gosmo.AvailabilityGroup{Name: "AAG1"}, replicas: replicas, dbs: agComputeDatabaseMetrics(dbs)}
	}
	// Groups that share their replica names, so only the pair names a row.
	allGroups := func(names ...string) agSnapshot {
		snap := agSnapshot{allGroup: true}
		for _, n := range names {
			snap.groups = append(snap.groups, agGroupRollup{
				group:    &gosmo.AvailabilityGroup{Name: n},
				replicas: []*gosmo.AvailabilityReplica{{ReplicaServerName: "a"}, {ReplicaServerName: "b"}},
			})
		}
		return snap
	}
	for _, c := range []struct {
		name          string
		agName        string
		before, after agSnapshot
		top, bottom   []string // identity cells under each cursor
		// Set only where the row itself left: the cursor keeps its place.
		wantTop, wantBottom []string
	}{
		{"replica joins above", "AAG1", oneGroup("b", "c"), oneGroup("a", "b", "c"),
			[]string{"c"}, []string{"app", "c"}, nil, nil},
		{"replica above leaves", "AAG1", oneGroup("a", "b", "c"), oneGroup("b", "c"),
			[]string{"c"}, []string{"app", "c"}, nil, nil},
		{"one replaced by another above", "AAG1", oneGroup("a", "b", "c"), oneGroup("b", "c", "d"),
			[]string{"b"}, []string{"App", "b"}, nil, nil},
		{"selected replica leaves", "AAG1", oneGroup("a", "b", "c"), oneGroup("a", "c"),
			[]string{"b"}, []string{"App", "b"}, []string{"c"}, []string{"App", "c"}},
		{"group created above", "", allGroups("g2", "g3"), allGroups("g1", "g2", "g3"),
			[]string{"g3"}, []string{"g3", "a"}, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := hostedTestAGDashboard(t)
			d.agName = c.agName
			d.apply(c.before, nil)
			put := func(g *controls.DataGrid, rows [][]string, id []string) {
				i := slices.IndexFunc(rows, func(r []string) bool { return slices.Equal(r[:len(id)], id) })
				if i < 0 {
					t.Fatalf("test setup: no row %q", id)
				}
				g.SetSelectedRow(i)
			}
			put(d.topGrid, d.topRows, c.top)
			put(d.bottomGrid, d.bottomRows, c.bottom)

			d.apply(c.after, nil)

			check := func(which string, g *controls.DataGrid, want []string) {
				if got := g.Row(g.SelectedRow())[:len(want)]; !slices.Equal(got, want) {
					t.Errorf("%s cursor is on %q after the refresh, want %q", which, got, want)
				}
			}
			if c.wantTop == nil {
				c.wantTop, c.wantBottom = c.top, c.bottom
			}
			check("top", d.topGrid, c.wantTop)
			check("bottom", d.bottomGrid, c.wantBottom)
		})
	}
}

// The dashboard is reachable only from the AG node's context menu.
func TestAvailabilityGroupNodeOffersDashboard(t *testing.T) {
	a := &App{}
	node := &explorerNode{}
	node.data.Type = NodeAvailabilityGroup
	node.data.AGName = "AAG1"

	var labels []string
	for _, item := range a.contextMenuItemsForNode(node) {
		labels = append(labels, item.Label)
	}
	if !slicesContains(labels, "Show Dashboard") {
		t.Errorf("availability group context menu = %v, want a Show Dashboard item", labels)
	}
}

func TestAGLabelForDatabase(t *testing.T) {
	states := newNameMap[agDatabaseSummary]("SQL_Latin1_General_CP1_CI_AS")
	states.Set("testdb_1", agDatabaseSummary{Name: "testdb_1", States: []string{"SYNCHRONIZED"}})
	states.Set("testdb_2", agDatabaseSummary{Name: "testdb_2", States: []string{"NOT SYNCHRONIZING"}, Suspended: true})
	if got, want := agLabelForDatabase("testdb_1", states), "testdb_1 (Synchronized)"; got != want {
		t.Errorf("agLabelForDatabase = %q, want %q", got, want)
	}
	// Case-insensitive under a CI collation: sys.databases and the AG views
	// can disagree on case.
	if got, want := agLabelForDatabase("TESTDB_1", states), "TESTDB_1 (Synchronized)"; got != want {
		t.Errorf("agLabelForDatabase with different case = %q, want %q", got, want)
	}
	if got := agLabelForDatabase("testdb_2", states); !strings.Contains(got, "Suspended") {
		t.Errorf("suspended database label = %q, want it to say so", got)
	}
	// A database in no group keeps its plain name, as do all when there are no
	// groups (nil states).
	if got, want := agLabelForDatabase("other", states), "other"; got != want {
		t.Errorf("non-AG database = %q, want %q", got, want)
	}
	if got, want := agLabelForDatabase("testdb_1", nil), "testdb_1"; got != want {
		t.Errorf("with no AG states = %q, want %q", got, want)
	}
}

// The replica grid is sized from its rows, but first laid out with none;
// without a re-split on apply, a two-replica group showed one — cutting the
// primary's row.
func TestApplyResizesTheReplicaGridToFitEveryReplica(t *testing.T) {
	// agName must be set; empty means the all-groups view.
	d := hostedTestAGDashboard(t)
	before := d.topGrid.Bounds().H

	replicas := []*gosmo.AvailabilityReplica{
		{ReplicaServerName: "a", Role: "PRIMARY"},
		{ReplicaServerName: "b", Role: "SECONDARY"},
		{ReplicaServerName: "c", Role: "SECONDARY"},
		{ReplicaServerName: "d", Role: "SECONDARY"},
	}
	d.apply(agSnapshot{group: &gosmo.AvailabilityGroup{Name: "AAG1"}, replicas: replicas, at: time.Now()}, nil)

	if d.topGrid.Bounds().H < len(replicas)+agGridChrome {
		t.Errorf("replica grid is %d high for %d replicas (was %d before the reading); it needs %d",
			d.topGrid.Bounds().H, len(replicas), before, len(replicas)+agGridChrome)
	}
	if d.bottomGrid.Bounds().H <= 0 {
		t.Error("the database grid was squeezed out entirely")
	}
}

// -- all-groups view -------------------------------------------------------

func TestAllGroupsViewSwapsBothGridsContents(t *testing.T) {
	// Grids are named by position because their contents depend on mode; a
	// wrong pairing puts replica rows under group headers silently.
	one := &AGDashboard{agName: "AAG1"}
	all := &AGDashboard{}

	if all.allGroups() == one.allGroups() {
		t.Fatal("an empty agName must be the all-groups view and a set one must not")
	}
	if got := len(one.topColumns()); got != len(agReplicaColumns) {
		t.Errorf("one-group top grid has %d columns, want the replica columns", got)
	}
	if got := len(all.topColumns()); got != len(agGroupColumns) {
		t.Errorf("all-groups top grid has %d columns, want the group columns", got)
	}
	if len(all.bottomColumns()) != len(agReplicaColumns)+1 {
		t.Errorf("all-groups bottom grid has %d columns, want the replica columns plus the group name",
			len(all.bottomColumns()))
	}
	// Every row must match its header's width, or trailing cells are dropped.
	snap := agSnapshot{allGroup: true, groups: []agGroupRollup{{
		group:    &gosmo.AvailabilityGroup{Name: "AAG1", SynchronizationHealth: "HEALTHY"},
		replicas: []*gosmo.AvailabilityReplica{{ReplicaServerName: "a", ConnectedState: "CONNECTED"}},
	}}}
	for _, row := range all.topRowsFrom(snap) {
		if len(row) != len(agGroupColumns) {
			t.Errorf("group row has %d cells, want %d", len(row), len(agGroupColumns))
		}
	}
	for _, row := range all.bottomRowsFrom(snap) {
		if len(row) != len(all.bottomColumns()) {
			t.Errorf("replica row has %d cells, want %d", len(row), len(all.bottomColumns()))
		}
		if row[0] != "AAG1" {
			t.Errorf("replica row's first cell = %q, want the group it belongs to", row[0])
		}
	}
}

func TestAllGroupsReadFailuresAreNotHealthyEmptyResults(t *testing.T) {
	for _, failure := range []string{"replicas", "databases", "both", "group", "empty"} {
		t.Run(failure, func(t *testing.T) {
			one, healthy, list := agGroupResponse(), agGroupResponse(), agGroupResponse()
			one.arg = agFixtureName
			healthy.arg = "Healthy"
			healthy.rows[0][0], healthy.rows[0][1] = "ag-0002", "Healthy"
			list.rows = append(list.rows, healthy.rows[0])
			if failure == "group" {
				list.rows[0][15] = "" // A failed lookup must be visible even with no known primary.
			}
			base := []fakeResponse{one, healthy, list, agReplicasResponse(), agDatabasesResponse()}
			sc, inst := newGConn(t, base...)
			a := newTestApp()
			d := &AGDashboard{app: a, conn: sc, topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid()}
			a.panels.AddPanel(d)
			a.panels.SetBounds(0, 0, 180, 30)
			read := func() {
				t.Helper()
				snap, err := d.readAllGroups(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				d.apply(snap, nil)
			}
			read()
			if len(d.snap.groups) != 2 || len(d.bottomRows) != 6 || d.snap.groups[0].issues() != "" {
				t.Fatal("initial complete reading was not healthy")
			}
			refused := errors.New("detail read denied")
			var overrides []fakeResponse
			if failure == "replicas" || failure == "both" || failure == "empty" {
				r := agReplicasResponse()
				r.arg, r.err, r.rows = "ag-0001", refused, nil
				if failure == "empty" {
					r.err = nil
				}
				overrides = append(overrides, r)
			}
			if failure == "databases" || failure == "both" || failure == "empty" {
				r := agDatabasesResponse()
				r.arg, r.err, r.rows = "ag-0001", refused, nil
				if failure == "empty" {
					r.err = nil
				}
				overrides = append(overrides, r)
			}
			if failure == "group" {
				overrides = append(overrides, fakeResponse{match: one.match, arg: agFixtureName, err: refused})
			}
			inst.Rescript(append(overrides, base...))
			read()
			issue := d.topRows[0][6]
			screen := tuikittest.NewScreen(180, 32)
			d.Draw(screen)
			if failure == "empty" {
				if issue != "" || !strings.Contains(screen.Snapshot(), "all healthy") {
					t.Fatal("successful empty data was reported as a failure")
				}
			} else if !strings.HasPrefix(issue, "Partial") || !strings.Contains(issue, refused.Error()) ||
				strings.Contains(screen.Snapshot(), "all healthy") {
				t.Fatalf("failed read was not surfaced as partial data: %q", issue)
			}
			if len(d.snap.groups[1].replicas) != 3 || len(d.snap.groups[1].dbs) != 3 ||
				d.snap.groups[1].issues() != "" {
				t.Fatal("one failed group discarded another group's useful data")
			}
			inst.Rescript(base)
			read()
			if d.topRows[0][6] != "" || len(d.bottomRows) != 6 {
				t.Fatal("successful refresh did not recover from the partial reading")
			}
		})
	}
}

func TestGroupRollupIssuesLeadsWithAnUnreachablePrimary(t *testing.T) {
	// An unreachable primary replaces the other issues rather than joining
	// them.
	g := agGroupRollup{
		group:       &gosmo.AvailabilityGroup{Name: "AAG1", SynchronizationHealth: "NOT_HEALTHY"},
		unreachable: "ubusql2",
		replicas:    []*gosmo.AvailabilityReplica{{ReplicaServerName: "a", ConnectedState: "DISCONNECTED"}},
	}
	got := g.issues()
	if !strings.Contains(got, "ubusql2") || !strings.HasPrefix(got, "Partial") {
		t.Errorf("issues = %q, want it to lead with the unreachable primary", got)
	}
	if strings.Contains(got, "disconnected") {
		t.Errorf("issues = %q, want the consequences of not reaching the primary left out", got)
	}

	// A healthy group shows nothing.
	healthy := agGroupRollup{
		group:    &gosmo.AvailabilityGroup{Name: "AAG1", SynchronizationHealth: "HEALTHY"},
		replicas: []*gosmo.AvailabilityReplica{{ReplicaServerName: "a", ConnectedState: "CONNECTED"}},
	}
	if got := healthy.issues(); got != "" {
		t.Errorf("healthy group reports issues %q, want none", got)
	}

	// A suspended copy is an issue even though the group reports healthy
	// (suspension is a user action).
	suspended := agGroupRollup{
		group: &gosmo.AvailabilityGroup{Name: "AAG1", SynchronizationHealth: "HEALTHY"},
		dbs: []agDatabaseMetrics{
			{DB: &gosmo.AvailabilityDatabase{DatabaseName: "db1", IsSuspended: true}},
		},
	}
	if got := suspended.issues(); !strings.Contains(got, "suspended") {
		t.Errorf("issues = %q, want the suspended copy named", got)
	}
}

func TestDashboardRateSelectorStopsAtBothEnds(t *testing.T) {
	// setRate's result is HandleKey's; true at the list end would swallow +/-.
	d := &AGDashboard{agName: "AAG1", rateCh: make(chan struct{}, 1)}
	d.rateIdx.Store(agDashboardDefaultRate)

	if !d.setRate(0) {
		t.Fatal("setRate(0) refused a valid index")
	}
	if d.rate() != agDashboardRates[0] {
		t.Errorf("rate = %v, want %v", d.rate(), agDashboardRates[0])
	}
	if d.setRate(-1) {
		t.Error("setRate(-1) accepted an index before the start of the list")
	}
	if d.setRate(len(agDashboardRates)) {
		t.Error("setRate accepted an index past the end of the list")
	}
	if d.rate() != agDashboardRates[0] {
		t.Errorf("a refused index changed the rate to %v", d.rate())
	}
	if len(agDashboardRateLabels) != len(agDashboardRates) {
		t.Fatalf("%d labels for %d rates — the header indexes one by the other",
			len(agDashboardRateLabels), len(agDashboardRates))
	}
}

// hostedTestAGDashboard is a one-group dashboard with no refresh loop, hosted
// (apply ignores a closed panel) and laid out at 120×40.
func hostedTestAGDashboard(t *testing.T) *AGDashboard {
	t.Helper()
	// agName must be set; empty means the all-groups view.
	d := &AGDashboard{app: newTestApp(), agName: "AAG1", topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid()}
	d.app.panels.AddPanel(d)
	d.SetBounds(0, 0, 120, 40)
	return d
}

// agTestSnapshot is a reading of AAG1 with four replicas and one database row
// on each, so both grids have rows to click.
func agTestSnapshot() agSnapshot {
	var replicas []*gosmo.AvailabilityReplica
	var dbs []*gosmo.AvailabilityDatabase
	for i, n := range []string{"a", "b", "c", "d"} {
		role := gosmo.ReplicaSecondary
		if i == 0 {
			role = gosmo.ReplicaPrimary
		}
		replicas = append(replicas, &gosmo.AvailabilityReplica{ReplicaServerName: n, Role: role})
		dbs = append(dbs, &gosmo.AvailabilityDatabase{DatabaseName: "appdb", ReplicaServerName: n, IsPrimaryReplica: i == 0})
	}
	return agSnapshot{group: &gosmo.AvailabilityGroup{Name: "AAG1"}, replicas: replicas, dbs: agComputeDatabaseMetrics(dbs), at: time.Now()}
}

// TestAGDashboardDragFollowsTheGridThatClaimedThePress is T1: routing by
// position only, a column-resize drag started on the top grid's header and
// released over the bottom grid never reached the top grid again — it stayed
// latched, and its next press resized instead of selecting. The gesture now
// belongs to the press's grid until release, wherever the pointer drifts.
func TestAGDashboardDragFollowsTheGridThatClaimedThePress(t *testing.T) {
	d := hostedTestAGDashboard(t)
	d.apply(agTestSnapshot(), nil)
	top, bottom := d.topGrid.Bounds(), d.bottomGrid.Bounds()
	sep := top.X + d.topGrid.ColumnWidth(0) - 1 // first column's separator, on the header row
	w0 := d.topGrid.ColumnWidth(0)

	d.HandleMouse(tcell.NewEventMouse(sep, top.Y, tcell.Button1, 0))
	d.HandleMouse(tcell.NewEventMouse(sep+4, bottom.Y+2, tcell.Button1, 0)) // dragged over the bottom grid
	if d.topGrid.ColumnWidth(0) == w0 {
		t.Fatalf("the drag over the bottom grid did not reach the top grid (width still %d)", w0)
	}
	if d.regions.Selected() {
		t.Error("motion over the bottom grid moved keyboard focus mid-gesture")
	}
	d.HandleMouse(tcell.NewEventMouse(sep+4, bottom.Y+2, tcell.ButtonNone, 0))
	if d.regions.InteractionBusy() {
		t.Fatal("release left captured input")
	}
	// A fresh press on a top-grid row selects it rather than resizing.
	resized := d.topGrid.ColumnWidth(0)
	d.HandleMouse(tcell.NewEventMouse(top.X+2, top.Y+4, tcell.Button1, 0))
	d.HandleMouse(tcell.NewEventMouse(top.X+2, top.Y+4, tcell.ButtonNone, 0))
	if d.topGrid.ColumnWidth(0) != resized {
		t.Errorf("a fresh press resized the column (%d → %d): the grid was still latched", resized, d.topGrid.ColumnWidth(0))
	}
	if d.topGrid.SelectedRow() != 2 {
		t.Errorf("SelectedRow() = %d after clicking the third row, want 2", d.topGrid.SelectedRow())
	}
}

func TestAGDashboardRefreshWaitsForMouseRelease(t *testing.T) {
	t.Run("held-resize", testAGDashboardRefreshWaitsForHeldResize)
	t.Run("claimed-menu-press", testAGDashboardRefreshWaitsForClaimedMenuPress)
}

// A claimed menu press that closes the popup keeps the reading deferred
// until the physical release, which installs it once no overlay remains.
func testAGDashboardRefreshWaitsForClaimedMenuPress(t *testing.T) {
	d := hostedTestAGDashboard(t)
	d.topGrid.SetCellCursor(true)
	actions := 0
	d.topGrid.OnMenuItems = func() []controls.MenuItem {
		return []controls.MenuItem{{Label: "Count Action", Action: func() { actions++ }}}
	}
	d.apply(agTestSnapshot(), nil)
	r := d.topGrid.Bounds()
	d.HandleMouse(tcell.NewEventMouse(r.X+3, r.Y+2, tcell.Button2, 0))
	d.HandleMouse(tcell.NewEventMouse(r.X+3, r.Y+2, tcell.ButtonNone, 0))
	screen := tuikittest.NewScreen(120, 40)
	d.Draw(screen)
	x, y, ok := screen.Find("Count Action")
	if !d.topGrid.OverlayActive() || !ok {
		t.Fatal("setup: the right-click did not open and paint the cell menu")
	}
	fewer := agTestSnapshot()
	fewer.replicas = fewer.replicas[:2]
	d.apply(fewer, nil)
	if len(d.topRows) != 4 || d.deferred == nil {
		t.Fatal("setup: the reading was not deferred under the open menu")
	}
	if !d.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0)) {
		t.Fatal("the press on the menu action was not handled")
	}
	if actions != 1 || d.topGrid.OverlayActive() {
		t.Fatalf("after the press: actions=%d menu open=%t; want one action and a closed menu",
			actions, d.topGrid.OverlayActive())
	}
	if len(d.topRows) != 4 || d.deferred == nil {
		t.Fatal("the reading was installed before the physical release")
	}
	d.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	if len(d.topRows) != 2 || d.deferred != nil {
		t.Fatalf("after release: %d rows, deferred=%t; want the deferred reading's 2",
			len(d.topRows), d.deferred != nil)
	}
}

func testAGDashboardRefreshWaitsForHeldResize(t *testing.T) {
	d := hostedTestAGDashboard(t)
	d.apply(agTestSnapshot(), nil)
	top := d.topGrid.Bounds()
	width := d.topGrid.ColumnWidth(0)
	separator := top.X + width - 1
	d.HandleMouse(tcell.NewEventMouse(separator, top.Y, tcell.Button1, 0))
	smaller := agTestSnapshot()
	smaller.replicas = smaller.replicas[:3]
	d.apply(smaller, nil)
	if len(d.topRows) != 4 || d.deferred == nil {
		t.Fatal("refresh replaced data during an owned grid gesture")
	}
	d.HandleMouse(tcell.NewEventMouse(separator+4, top.Y+3, tcell.Button1, 0))
	if d.topGrid.SelectedRow() != 0 || d.topGrid.ColumnWidth(0) == width {
		t.Fatal("refresh changed a held resize into a new row press")
	}
	empty := agTestSnapshot()
	empty.replicas = nil
	d.apply(empty, nil)
	latest := agTestSnapshot()
	latest.replicas = latest.replicas[:2]
	d.apply(latest, nil)
	if len(d.topRows) != 4 {
		t.Fatal("later readings replaced the grid before release")
	}
	d.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
	if len(d.topRows) != 2 || d.deferred != nil {
		t.Fatal("release did not install only the latest deferred reading")
	}
	top = d.topGrid.Bounds()
	d.HandleMouse(tcell.NewEventMouse(top.X+2, top.Y+3, tcell.Button1, 0))
	d.HandleMouse(tcell.NewEventMouse(top.X+2, top.Y+3, tcell.ButtonNone, 0))
	if d.topGrid.SelectedRow() != 1 {
		t.Fatal("fresh row selection failed after the deferred refresh")
	}
}

// TestAGDashboardOpenCellMenuGetsFirstRefusal is T2: with a cell menu open,
// Enter drilled into the group instead of choosing the menu's item, and a
// refresh rebuilt the grid under the menu and closed it. Keys go to the open
// menu, and the reading waits until it closes.
func TestAGDashboardOpenCellMenuGetsFirstRefusal(t *testing.T) {
	d := hostedTestAGDashboard(t)
	// The dashboard's grids have no cell cursor today, so no menu opens on them
	// yet; the guards hold the rule for when one does (Copy, Show Value).
	d.topGrid.SetCellCursor(true)
	d.apply(agTestSnapshot(), nil)
	r := d.topGrid.Bounds()
	d.HandleMouse(tcell.NewEventMouse(r.X+3, r.Y+2, tcell.Button2, 0))
	d.HandleMouse(tcell.NewEventMouse(r.X+3, r.Y+2, tcell.ButtonNone, 0))
	if !d.topGrid.OverlayActive() {
		t.Fatal("setup: the right-click opened no cell menu")
	}

	// A reading with a different row count would resetGrid, closing the menu.
	fewer := agTestSnapshot()
	fewer.replicas = fewer.replicas[:2]
	d.apply(fewer, nil)
	if !d.topGrid.OverlayActive() {
		t.Fatal("a refresh closed the open cell menu")
	}
	if len(d.topRows) != 4 {
		t.Fatalf("top grid has %d rows under the open menu, want the old 4", len(d.topRows))
	}

	// Escape goes to the menu (closing it), not the panel; the deferred
	// reading lands as it closes.
	if !d.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0)) {
		t.Fatal("Escape with the menu open = false, want true")
	}
	if d.topGrid.OverlayActive() {
		t.Fatal("Escape left the menu open")
	}
	if len(d.topRows) != 2 || d.deferred != nil {
		t.Fatalf("after the menu closed: %d rows, deferred=%v; want the deferred reading's 2", len(d.topRows), d.deferred != nil)
	}
}

// TestAGDashboardApplyIgnoresAClosedPanel: a read in flight when the panel
// closed must not touch it.
func TestAGDashboardApplyIgnoresAClosedPanel(t *testing.T) {
	d := &AGDashboard{app: newTestApp(), agName: "AAG1", topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid()}
	d.SetBounds(0, 0, 120, 40)
	d.apply(agTestSnapshot(), nil)
	if d.snap.ok() || len(d.topRows) != 0 {
		t.Fatal("apply installed a reading on a panel that is not hosted")
	}
}

func TestAGDashboardQueuedDriverFailureOnlyUpdatesAHostedPanel(t *testing.T) {
	for _, closed := range []bool{false, true} {
		t.Run(fmt.Sprint(closed), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := newTestApp()
				sc, inst := newGConnWith(t, func(info *gosmotest.Info) {
					info.EngineEdition = gosmo.EngineEnterprise
				})
				inst.OnFunc(func(q gosmotest.Query) bool {
					return strings.Contains(q.Text, "sys.availability_groups")
				}, gosmotest.Fail(errors.New("AG refresh driver failure")))
				d := NewAGDashboard(a, sc, "")
				idx := a.panels.AddPanel(d)
				defer d.Close()
				synctest.Wait()
				if a.wake.Pending() == 0 {
					t.Fatal("refresh failure did not actually queue its completion")
				}
				if closed {
					d.Close()
					a.panels.RemovePanel(idx)
					d.topGrid.SetStatus("closed target")
					d.bottomGrid.SetStatus("closed target")
				}
				a.drainPending()
				for _, g := range []*controls.DataGrid{d.topGrid, d.bottomGrid} {
					if closed && g.Status() != "closed target" {
						t.Fatal("queued failure updated a closed dashboard")
					}
					if !closed && g.Status() != "No data" {
						t.Fatal("hosted dashboard kept its loading placeholder after a failure")
					}
				}
				if !closed && (d.err == nil || !strings.Contains(d.err.Error(), "AG refresh driver failure")) {
					t.Fatal("hosted dashboard lost its driver failure diagnostic")
				}
			})
		})
	}
}

// Names differing only in case are distinct databases on a case-sensitive
// server: each secondary pairs with its own primary and each is counted.
func TestAGCaseDistinctDatabasesStayDistinct(t *testing.T) {
	base := time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC)
	got := agComputeDatabaseMetrics([]*gosmo.AvailabilityDatabase{
		{DatabaseName: "Sales", ReplicaServerName: "p", IsPrimaryReplica: true, LastCommitTime: base},
		{DatabaseName: "sales", ReplicaServerName: "p", IsPrimaryReplica: true, LastCommitTime: base.Add(-time.Hour)},
		{DatabaseName: "Sales", ReplicaServerName: "s", LastCommitTime: base.Add(-10 * time.Second)},
		{DatabaseName: "sales", ReplicaServerName: "s", LastCommitTime: base.Add(-time.Hour - 20*time.Second)},
	})
	if got[2].DataLoss != 10*time.Second || got[3].DataLoss != 20*time.Second {
		t.Errorf("data loss = %v, %v; want 10s, 20s", got[2].DataLoss, got[3].DataLoss)
	}
	if n := agDistinctDatabases(got); n != 2 {
		t.Errorf("agDistinctDatabases = %d, want 2", n)
	}
}

// The dashboard re-reads on a timer, so a primary refused for want of a
// registered connection fails every tick: the Connect prompt opens once per
// showing, not again after it is declined. A good reading re-arms it, so a
// failover to another unregistered primary asks again.
func TestAGDashboardOffersPeerConnectOncePerShowing(t *testing.T) {
	d := hostedTestAGDashboard(t)
	d.kick = make(chan struct{}, 1)
	d.conn = &db.ServerConn{Opts: config.Connection{Server: "ubusql2"}}
	refusal := fmt.Errorf("connect to primary replica UBUSQL1: %w", &db.PeerNotRegisteredError{Server: "UBUSQL1"})
	cd := d.app.connectDialog()

	d.SetActive(false)
	d.apply(agSnapshot{}, refusal)
	if cd.Visible() {
		t.Fatal("a refusal behind another tab opened the prompt")
	}

	d.SetActive(true)
	d.apply(agSnapshot{}, refusal)
	if !cd.Visible() || cd.fServer.Value() != "UBUSQL1" {
		t.Fatal("a refused primary did not open the Connect prompt for it")
	}
	cd.peerThen()
	select {
	case <-d.kick:
	default:
		t.Error("connecting did not take a reading at once")
	}

	cd.Hide() // declined
	d.apply(agSnapshot{}, refusal)
	if cd.Visible() {
		t.Fatal("the next tick reopened a declined prompt")
	}

	d.apply(agTestSnapshot(), nil)
	d.apply(agSnapshot{}, refusal)
	if !cd.Visible() {
		t.Error("a refusal after a good reading did not prompt again")
	}
}

// The hint row is a passive menu-bar strip: the whole row on the bar's ground,
// the key legend one column in and dimmed, nothing outside the row touched, and
// the legend following the panel's mode and pause state.
func TestAGDashboardHintRowIsADimLegendOnTheMenuBar(t *testing.T) {
	for _, all := range []bool{false, true} {
		d := &AGDashboard{topGrid: controls.NewDataGrid(), bottomGrid: controls.NewDataGrid()}
		if !all {
			d.agName = "ag1"
		}
		d.paused.Store(true)
		s := tuikittest.NewScreen(80, 3)
		r := core.Rect{X: 2, Y: 1, W: 70, H: 1}
		d.drawHint(s, r)

		bar := theme.StyleMenuBar()
		dim := bar.Foreground(theme.Active().TextDim)
		row := []rune(s.Rows()[r.Y])
		legend := string(row[r.X+1 : r.Right()-1])
		first := "F5 Refresh"
		if all {
			first = "Enter Open group"
		}
		if !strings.HasPrefix(legend, first) || !strings.Contains(legend, "P Resume") {
			t.Errorf("all=%v: legend %q, want it to start with %q and offer P Resume", all, legend, first)
		}
		for _, x := range []int{r.X, r.Right() - 1} {
			if str, st, _ := s.Get(x, r.Y); str != " " || st != bar {
				t.Errorf("all=%v: edge cell %d = %q %v, want the bar's blank ground", all, x, str, st)
			}
		}
		if _, st, _ := s.Get(r.X+1, r.Y); st != dim {
			t.Errorf("all=%v: legend style %v, want dim on the menu bar", all, st)
		}
		for _, x := range []int{r.X - 1, r.Right()} {
			if _, st, _ := s.Get(x, r.Y); st == bar {
				t.Errorf("all=%v: cell %d outside the row was painted", all, x)
			}
		}
	}
}
