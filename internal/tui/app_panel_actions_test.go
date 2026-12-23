package tui

import (
	"context"
	"database/sql/driver"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/vt"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
)

func TestGeneratedPreviewConnectDoesNotExecuteLaterEditorIntent(t *testing.T) {
	for _, intent := range []string{
		"unchanged", "select-fragment", "edit",
		"file-mode", "file-mode-modal", "file-mode-background", "file-mode-explorer",
	} {
		t.Run(intent, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := newTestApp()
				qp := NewQueryPanel(a, "Generated preview")
				const sql = "SELECT TOP (100) *\nFROM [queryinsights].[future_view];"
				const edited = "SELECT 42 AS later_edit;"
				qp.editor.SetText(sql)
				a.panels.AddPanel(qp)
				a.focusPanels()
				defer func() {
					if strings.HasPrefix(intent, "file-mode") {
						a.fileDialog().Hide()
					}
					qp.Close()
					synctest.Wait()
					a.drainPending()
				}()
				state := fakeResponse{match: "@@TRANCOUNT", cols: 3,
					rows: [][]driver.Value{{int64(61), "master", int64(0)}}}
				sc, inst := newGConnFabric(t, true, state)
				a.dialQueryPanelUsing(t.Context(), qp, config.Connection{
					Server: "scripted-query",
				}, "", nil, nil, func() { qp.executeGenerated(sql) },
					func(context.Context, config.Connection, db.Role) (*db.ServerConn, error) {
						return sc, nil
					})
				synctest.Wait()
				inst.Rescript([]fakeResponse{state, {match: ""}})
				switch intent {
				case "edit":
					qp.editor.SetText(edited)
				case "select-fragment":
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyHome, "", tcell.ModCtrl))
					qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModShift))
					if selected := qp.editor.SelectedText(); selected == "" || selected == sql {
						t.Fatal("test did not select only a fragment")
					}
				case "file-mode", "file-mode-modal", "file-mode-background", "file-mode-explorer":
					a.setResultsMode(ResultsModeFile)
					if intent == "file-mode-modal" {
						a.alertDialog().ShowAlert("Newer action", "Keep this dialog in control")
					} else if intent == "file-mode-background" {
						a.panels.SetActiveIndex(a.panels.AddPanel(NewQueryPanel(a, "Newer query")))
					} else if intent == "file-mode-explorer" {
						a.focusExplorer()
					}
				}
				a.drainPending()
				synctest.Wait()
				a.drainPending()
				if !qp.connected() {
					t.Fatalf("successful-connect fixture did not connect: %s", a.statusText)
				}
				if len(inst.Reads(edited)) != 0 {
					t.Fatal("connection completion executed the later edit automatically")
				}
				wantRuns := 1
				if intent == "edit" {
					wantRuns = 0
					if qp.editor.Text() != edited {
						t.Fatal("connection completion overwrote the later edit")
					}
				}
				if strings.HasPrefix(intent, "file-mode") {
					wantRuns = 0
					if got, want := a.fileDialog().Visible(), intent == "file-mode"; got != want {
						t.Fatalf("generated file prompt visible = %v, want %v", got, want)
					}
				}
				if got := len(inst.Reads(sql)); got != wantRuns {
					t.Fatalf("generated full-query executions = %d, want %d", got, wantRuns)
				}
			})
		})
	}
}

func TestGeneratedPreviewDropsConnectAfterSourceDisconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestApp()
		qp := NewQueryPanel(a, "Generated preview")
		const sql = "SELECT TOP (100) *\nFROM [queryinsights].[future_view];"
		qp.editor.SetText(sql)
		a.panels.AddPanel(qp)
		defer func() {
			qp.Close()
			synctest.Wait()
			a.drainPending()
		}()
		source, _ := newGConnFabric(t, true)
		addTestConnOf(a, source)
		a.detailBrowser = NewDetailBrowser("Details")
		state := fakeResponse{match: "@@TRANCOUNT", cols: 3,
			rows: [][]driver.Value{{int64(61), "master", int64(0)}}}
		sc, inst := newGConnFabric(t, true, state)
		pool := sc.Server.DB()
		connectedCalls := 0
		a.dialQueryPanelUsing(source.Server.Context(), qp, config.Connection{
			Server: "scripted-query",
		}, "", nil, nil, func() {
			connectedCalls++
			qp.executeGenerated(sql)
		}, func(context.Context, config.Connection, db.Role) (*db.ServerConn, error) {
			return sc, nil
		})
		synctest.Wait()
		if pool.Stats().InUse != 1 {
			t.Fatal("fixture did not finish opening its session before disconnect")
		}
		inst.Rescript([]fakeResponse{state, {match: ""}})
		a.disconnect(source)
		a.drainPending()
		synctest.Wait()
		a.drainPending()
		if connectedCalls != 0 || len(inst.Reads(sql)) != 0 {
			t.Fatal("source disconnect allowed the queued preview to execute")
		}
		if qp.conn != nil || qp.session != nil || qp.connectingTo != "" {
			t.Fatal("source disconnect attached the queued connection or left its dial pending")
		}
		if sc.IsOpen() || pool.Stats().OpenConnections != 0 || pool.Stats().InUse != 0 {
			t.Fatalf("cancelled connection delivery leaked resources: %+v", pool.Stats())
		}
	})
}

func TestReviewLateScriptOpensDisconnected(t *testing.T) {
	a := newTestApp()
	sc, _ := opTestConn(t)
	sc.Opts.AuthMethod = -1
	sc.Opts.Server = "invalid-auth.no-network"
	sc.Close()
	qp := a.openQueryWithTextThen(sc, "appdb", "DROP TABLE [dbo].[Example]", nil)
	if qp.connectingTo != "" || qp.conn != nil {
		t.Fatal("late Script delivery scheduled a connection after Disconnect")
	}
	if qp.editor.Text() != "DROP TABLE [dbo].[Example]" {
		t.Fatal("late Script text was lost")
	}
}

// TestPanelHosted confirms panelHosted distinguishes a panel that's still
// in a.panels from one that's been removed — the check connectForQueryPanel
// relies on to avoid leaking a connection that resolves after its panel was
// already closed (see connectForQueryPanel's postEvent callback).
func TestPanelHosted(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	i := a.panels.AddPanel(qp)

	if !a.panelHosted(qp) {
		t.Fatal("panelHosted(qp) = false while qp is still in a.panels, want true")
	}

	a.panels.RemovePanel(i)
	if a.panelHosted(qp) {
		t.Error("panelHosted(qp) = true after qp was removed from a.panels, want false")
	}
}

// closePanelAt must cancel an in-flight query — otherwise it keeps running
// server-side after the panel (and its results UI) is gone. The completion
// goroutine's own postEvent callback still checks panelHosted before doing
// any UI work, but the query itself should stop, not just its display.
func TestClosePanelAtCancelsInFlightQuery(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	i := a.panels.AddPanel(qp)

	cancelled := false
	qp.executing = true
	qp.cancel = func() { cancelled = true }

	a.closePanelAt(i)

	if !cancelled {
		t.Error("closePanelAt did not cancel the in-flight query")
	}
}

// Closing a panel with no query running must not panic on a nil qp.cancel.
func TestClosePanelAtNoQueryRunningDoesNotPanic(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	i := a.panels.AddPanel(qp)

	a.closePanelAt(i)
}

// Closing a panel kicks off the background memory reclaim, and the guard that
// coalesces a burst of closes into one sweep must re-arm afterwards —
// otherwise the very first close disables the reclaim for the rest of the
// session.
func TestClosePanelAtReclaimGuardRearms(t *testing.T) {
	a := newTestApp()
	i := a.panels.AddPanel(NewQueryPanel(a, "Query 1"))
	a.closePanelAt(i)

	deadline := time.Now().Add(5 * time.Second)
	for a.reclaiming.Load() {
		if time.Now().After(deadline) {
			t.Fatal("a.reclaiming still set 5s after closing a panel, want the guard re-armed")
		}
		time.Sleep(time.Millisecond)
	}
}

// TestQueryActionsReportWhenThereIsNoQueryPanel drives every Query-menu action
// and toolbar button that acts on the editor with no query panel active.
//
// The Enabled predicates gate these ahead of the click, so this is the second
// line: an action reached anyway must say why nothing happened rather than
// doing nothing (docs/ui-rules.md on context-gating). Each of the
// seven carried its own copy of the check, which is the arrangement where one
// gets added without it.
func TestQueryActionsReportWhenThereIsNoQueryPanel(t *testing.T) {
	actions := map[string]func(*App){
		"Execute":                (*App).executeActiveQuery,
		"Execute Selection":      (*App).executeSelectedQuery,
		"Display Estimated Plan": (*App).showEstimatedExecutionPlan,
		"Cancel Executing Query": (*App).cancelExecutingQuery,
		"Reconnect":              (*App).reconnectActiveQuery,
		"Refresh IntelliSense":   (*App).refreshCompletionCache,
		"Results To Grid":        func(a *App) { a.setResultsMode(ResultsModeGrid) },
	}
	for name, act := range actions {
		t.Run(name, func(t *testing.T) {
			a := newTestApp() // no panels at all, so no active query panel
			act(a)
			if a.statusText != noActiveQueryPanelMessage {
				t.Errorf("status after %s with no query panel = %q, want %q",
					name, a.statusText, noActiveQueryPanelMessage)
			}
		})
	}
}

// TestWithQueryPanelRunsOnTheActivePanel is the other half: a guard that
// refused everything would pass the table above.
func TestWithQueryPanelRunsOnTheActivePanel(t *testing.T) {
	a := newTestApp()
	other := NewQueryPanel(a, "Query 1")
	active := NewQueryPanel(a, "Query 2")
	a.panels.AddPanel(other)
	// Act on a panel that is not the first one added: a helper that reached
	// for a.panels[0] would pass with only one.
	a.panels.SetActiveIndex(a.panels.AddPanel(active))

	var got *QueryPanel
	a.withQueryPanel(func(qp *QueryPanel) { got = qp })

	if got != active {
		t.Errorf("withQueryPanel ran on %v, want the active panel", got)
	}
	if a.statusText != "" {
		t.Errorf("status = %q, want nothing said when there is a panel to act on", a.statusText)
	}
}

// A query window opened from Object Explorer (New Query, Script As) drew an
// empty results grid, a lone "|" header over a separator, before anything had
// run. Until the first run the editor takes the whole panel; the first run
// attempt, even one refused with a notice, brings the results pane in.
func TestQueryWindowHasNoResultsPaneBeforeItsFirstRun(t *testing.T) {
	s, err := tcell.NewTerminfoScreenFromTty(vt.NewMockTerm(vt.MockOptSize{X: 80, Y: 24}))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Fini)
	a := newTestApp()
	a.setScreen(s)
	a.openQueryWithText(nil, "", "SELECT 1")
	qp := a.activeQueryPanel()
	if qp == nil {
		t.Fatal("openQueryWithText left no active query panel")
	}
	qp.SetBounds(0, 0, 80, 24)
	screen := func() string {
		s.Clear()
		qp.Draw(s)
		var b strings.Builder
		for y := range 24 {
			for x := range 80 {
				str, _, _ := s.Get(x, y)
				b.WriteString(str)
			}
			b.WriteByte('\n')
		}
		return b.String()
	}

	if got := qp.editor.Bounds().H; got != 23 {
		t.Errorf("editor height before any run = %d, want 23 (everything below the title bar)", got)
	}
	if text := screen(); strings.Contains(text, "Results") || strings.Contains(text, "──────────") {
		t.Fatalf("results pane drawn before any run:\n%s", text)
	}
	// Where the splitter bar would be: the click belongs to the editor.
	qp.editor.SetText(strings.Repeat("SELECT 1\n", 20))
	bar := qp.splitter.SplitPos()
	qp.HandleMouse(tcell.NewEventMouse(5, bar, tcell.Button1, tcell.ModNone))
	qp.HandleMouse(tcell.NewEventMouse(5, bar, tcell.ButtonNone, tcell.ModNone))
	if qp.resultsFocused {
		t.Error("a click on the hidden splitter's row focused the results")
	}
	if row, _ := qp.editor.CursorPos(); row == 0 {
		t.Errorf("click on row %d left the editor caret on row 0; the editor didn't get it", bar)
	}

	qp.editor.SetText("")
	qp.Execute()
	text := screen()
	if !strings.Contains(text, "Results") || !strings.Contains(text, "No query to execute") {
		t.Fatalf("after a refused run, want the results pane with its notice:\n%s", text)
	}
	if got := qp.editor.Bounds().H; got >= 23 {
		t.Errorf("editor height after a run = %d, want it to share the panel", got)
	}
}

// TestStartupFileOpensDisconnectedAndConnectsOnFirstConnect: a .sql named on
// the command line (a double-clicked file under the MSIX association) opens in
// a disconnected query panel before the Connect dialog, and the first server
// connected dials it once.
func TestStartupFileOpensDisconnectedAndConnectsOnFirstConnect(t *testing.T) {
	path := filepath.Join(t.TempDir(), "script.sql")
	if err := os.WriteFile(path, []byte("select 1;\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp()
	a.OpenAtStartup(path)
	a.openStartupFile()
	qp := a.activeQueryPanel()
	if qp == nil || qp != a.startupPanel {
		t.Fatalf("active query panel %p, startupPanel %p: want the startup file's panel", qp, a.startupPanel)
	}
	if qp.filePath != path || qp.editor.Text() != "select 1;\n" || qp.conn != nil {
		t.Errorf("panel: filePath %q, text %q, conn %v; want %q, the file's text, disconnected", qp.filePath, qp.editor.Text(), qp.conn, path)
	}

	sc, _ := newGConn(t)
	sc.Opts.Server = "127.0.0.1,1" // refused at once: only the dial's start is checked
	a.connectStartupPanel(sc)
	if qp.connectingTo != "127.0.0.1,1" {
		t.Errorf("connectingTo = %q after the first connect, want the server", qp.connectingTo)
	}
	if a.startupPanel != nil {
		t.Error("startupPanel kept after the first connect; a second would dial again")
	}
}

// TestStartupPanelClosedOrConnectedIsLeftAlone: a startup panel the user closed,
// or connected by hand, before the first connect is not dialled.
func TestStartupPanelClosedOrConnectedIsLeftAlone(t *testing.T) {
	sc, _ := newGConn(t)
	for _, tc := range []struct {
		name  string
		setup func(a *App, qp *QueryPanel)
	}{
		{"closed", func(a *App, qp *QueryPanel) { a.panels.RemovePanel(a.panels.ActiveIndex()) }},
		{"connecting by hand", func(a *App, qp *QueryPanel) { qp.connectingTo = "other" }},
	} {
		a := newTestApp()
		qp := NewQueryPanel(a, "Query 1")
		a.panels.SetActiveIndex(a.panels.AddPanel(qp))
		a.startupPanel = qp
		tc.setup(a, qp)
		a.connectStartupPanel(sc)
		if qp.connectingTo != "" && qp.connectingTo != "other" {
			t.Errorf("%s: dialled %q", tc.name, qp.connectingTo)
		}
		if a.startupPanel != nil {
			t.Errorf("%s: startupPanel kept", tc.name)
		}
	}
}

// A new query is Q1, Q2, …, short so more tabs fit; a file opened from disk is
// titled with its own name, whole.
func TestNewQueriesAreShortlyNumberedAndFilesKeepTheirName(t *testing.T) {
	a := newTestApp()
	a.newQueryPanel()
	a.newQueryPanel()
	if got := a.activeQueryPanel().Title(); got != "Q2" {
		t.Errorf("second new query = %q, want Q2", got)
	}
	path := filepath.Join(t.TempDir(), "monthly sales report.sql")
	if err := os.WriteFile(path, []byte("SELECT 1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if qp := a.openPath(path); qp == nil || qp.Title() != "monthly sales report.sql" {
		t.Errorf("opened file title = %v, want its file name", qp)
	}
}
