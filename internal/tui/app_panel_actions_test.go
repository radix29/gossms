package tui

import (
	"context"
	"database/sql/driver"
	"fmt"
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
	"github.com/radix29/tuikit/tuikittest"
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
					switch intent {
					case "file-mode-modal":
						a.alertDialog().ShowAlert("Newer action", "Keep this dialog in control")
					case "file-mode-background":
						a.panels.SetActiveIndex(a.panels.AddPanel(NewQueryPanel(a, "Newer query")))
					case "file-mode-explorer":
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

// openThroughDialog runs File > Open and types names, each joined to dir and
// quoted, into the dialog's name field as a typed list, then confirms.
func openThroughDialog(t *testing.T, a *App, dir string, names ...string) {
	t.Helper()
	a.openQueryFile()
	a.handleEvent(tuikittest.Key(tcell.KeyTab)) // list -> name field
	var list []string
	for _, n := range names {
		list = append(list, `"`+filepath.Join(dir, n)+`"`)
	}
	for _, r := range strings.Join(list, " ") {
		a.handleEvent(tuikittest.Rune(r))
	}
	a.handleEvent(tuikittest.Key(tcell.KeyEnter))
	if a.fileDialog().Visible() {
		t.Fatal("the Open dialog stayed open")
	}
}

// writeQueryFiles writes name -> text files into a new temp dir.
func writeQueryFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// panelsFor returns the query panels showing dir's file name.
func panelsFor(a *App, dir, name string) []*QueryPanel {
	var out []*QueryPanel
	for i := range a.panels.Count() {
		if qp, ok := a.panels.PanelAt(i).(*QueryPanel); ok && qp.filePath == filepath.Join(dir, name) {
			out = append(out, qp)
		}
	}
	return out
}

// Keyboard only, through the App's key routing: Down to a.sql, Ctrl+Down
// twice keeps it picked while the cursor moves to c.sql, Space adds c.sql,
// and Enter opens the two, not b.sql between them.
func TestOpenQueryFileKeyboardPicksFilesApart(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 40)
	dir := writeQueryFiles(t, map[string]string{"a.sql": "SELECT 'a'", "b.sql": "SELECT 'b'", "c.sql": "SELECT 'c'"})
	a.openQueryFile()
	a.handleEvent(tuikittest.Key(tcell.KeyTab)) // list -> name field
	for _, r := range dir + string(filepath.Separator) {
		a.handleEvent(tuikittest.Rune(r))
	}
	a.handleEvent(tuikittest.Key(tcell.KeyEnter)) // enters dir, focuses the list on ".."
	a.handleEvent(tuikittest.Key(tcell.KeyDown))
	a.handleEvent(tuikittest.Key(tcell.KeyDown, tcell.ModCtrl))
	a.handleEvent(tuikittest.Key(tcell.KeyDown, tcell.ModCtrl))
	a.handleEvent(tuikittest.Rune(' '))
	a.handleEvent(tuikittest.Key(tcell.KeyEnter))
	if a.fileDialog().Visible() {
		t.Fatal("the Open dialog stayed open")
	}
	for name, want := range map[string]int{"a.sql": 1, "b.sql": 0, "c.sql": 1} {
		if n := len(panelsFor(a, dir, name)); n != want {
			t.Fatalf("%s open in %d panels, want %d; status %q", name, n, want, a.statusText)
		}
	}
}

func TestSQLScriptFolderOpenAndSave(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)
	root := writeQueryFiles(t, map[string]string{"existing.sql": "SELECT 1"})
	if err := os.WriteFile(filepath.Join(cwd, "existing.sql"), []byte("SELECT 2"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, setting, dir string }{
		{"unset", "", cwd},
		{"configured", root, root},
		{"deleted", filepath.Join(root, "gone"), cwd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newStatusTestApp(t, 120, 40)
			a.cfg.SQLScriptFolder = tc.setting
			// unset and deleted both save in cwd: start each without query.sql.
			if err := os.Remove(filepath.Join(tc.dir, "query.sql")); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			a.openQueryFile()
			a.handleEvent(tuikittest.Key(tcell.KeyDown))
			a.handleEvent(tuikittest.Key(tcell.KeyEnter))
			qp := a.activeQueryPanel()
			if want := filepath.Join(tc.dir, "existing.sql"); qp == nil || qp.filePath != want {
				t.Fatalf("Open did not load %q: %s", want, a.statusText)
			}
			a.saveQuery(false)
			if a.fileDialog().Visible() {
				t.Fatal("Save of an existing file prompted for a destination")
			}
			fresh := a.openQueryWithTextThen(nil, "", "SELECT 3", nil)
			a.saveQuery(false)
			a.handleEvent(tuikittest.Key(tcell.KeyEnter))
			want := filepath.Join(tc.dir, "query.sql")
			data, err := os.ReadFile(want)
			if err != nil || string(data) != "SELECT 3" || fresh.filePath != want {
				t.Fatalf("Save to %q: data=%q err=%v status=%q", want, data, err, a.statusText)
			}
		})
	}
}

// Choosing many files again stats each file once per Open, not every open
// panel's file once per chosen file (1,000 already-open files took 28s).
func TestOpenQueryFileManyAlreadyOpenIsNotQuadratic(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 40)
	dir := t.TempDir()
	var paths []string
	for i := range 400 {
		p := filepath.Join(dir, fmt.Sprintf("q%04d.sql", i))
		if err := os.WriteFile(p, []byte("SELECT 1"), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	a.openPaths(paths)
	start := time.Now()
	a.openPaths(paths)
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("re-choosing 400 open files took %v", took)
	}
	if a.statusText != "400 files already open" {
		t.Fatalf("status %q", a.statusText)
	}
}

// Up to manyFilesToOpen files open at once; more ask first, with No focused,
// so the Enter of a Ctrl+A in a big folder opens nothing by itself.
func TestOpenQueryFileAsksBeforeOpeningMany(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 40)
	files := map[string]string{}
	var names []string
	for i := range manyFilesToOpen + 1 {
		n := fmt.Sprintf("q%02d.sql", i)
		files[n] = "SELECT 1"
		names = append(names, n)
	}
	count := a.panels.Count()
	openThroughDialog(t, a, writeQueryFiles(t, files), names[:manyFilesToOpen]...)
	if a.confirmDialog().Visible() || a.panels.Count() != count+manyFilesToOpen {
		t.Fatalf("%d files: asked %v, panels %d -> %d", manyFilesToOpen, a.confirmDialog().Visible(), count, a.panels.Count())
	}

	count = a.panels.Count()
	dir := writeQueryFiles(t, files)
	openThroughDialog(t, a, dir, names...)
	if !a.confirmDialog().Visible() || !strings.Contains(a.confirmDialog().Message(), "Open 21 files?") {
		t.Fatalf("%d files did not ask: %q", len(names), a.confirmDialog().Message())
	}
	confirm := a.confirmDialog()
	confirm.HandleKey(tuikittest.Key(tcell.KeyEnter))
	if a.confirmDialog().Visible() || a.panels.Count() != count {
		t.Fatalf("Enter on the question: visible %v, panels %d -> %d", a.confirmDialog().Visible(), count, a.panels.Count())
	}

	openThroughDialog(t, a, dir, names...)
	confirm.HandleKey(tuikittest.Key(tcell.KeyLeft)) // No -> Yes
	confirm.HandleKey(tuikittest.Key(tcell.KeyEnter))
	if a.panels.Count() != count+len(names) || a.statusText != "Opened 21 files" {
		t.Fatalf("Yes: panels %d -> %d, status %q", count, a.panels.Count(), a.statusText)
	}
}

// File > Open takes several files at once: each opens in its own panel, the
// last one active, and the status line counts them; a file that fails to
// read is counted and named, not lost under a later "Opened".
func TestOpenQueryFileOpensSeveralFiles(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 40)
	dir := writeQueryFiles(t, map[string]string{"a.sql": "SELECT 'a'", "b.sql": "SELECT 'b'"})

	openThroughDialog(t, a, dir, "a.sql", "b.sql")
	qa, qb := panelsFor(a, dir, "a.sql"), panelsFor(a, dir, "b.sql")
	if len(qa) != 1 || len(qb) != 1 {
		t.Fatalf("opened a.sql %d times, b.sql %d times", len(qa), len(qb))
	}
	if qa[0].editor.Text() != "SELECT 'a'" || qb[0].editor.Text() != "SELECT 'b'" {
		t.Fatalf("texts %q, %q", qa[0].editor.Text(), qb[0].editor.Text())
	}
	if a.activeQueryPanel() != qb[0] {
		t.Fatal("the last chosen file is not the active panel")
	}
	if a.statusText != "Opened 2 files" {
		t.Fatalf("status %q", a.statusText)
	}

	openThroughDialog(t, a, dir, "missing.sql", "c.sql")
	if !strings.HasPrefix(a.statusText, "Opened 0 of 2 files; open failed:") || !strings.Contains(a.statusText, "missing.sql") {
		t.Fatalf("status %q", a.statusText)
	}

	// A plan that reads but does not parse opens nothing, so it is a failure,
	// not one of the files opened.
	if err := os.WriteFile(filepath.Join(dir, "bad.sqlplan"), []byte("not a plan"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "d.sql"), []byte("SELECT 'd'"), 0o644); err != nil {
		t.Fatal(err)
	}
	count := a.panels.Count()
	openThroughDialog(t, a, dir, "bad.sqlplan", "d.sql")
	if a.panels.Count() != count+1 {
		t.Fatalf("panels %d -> %d, want only d.sql added", count, a.panels.Count())
	}
	if !strings.HasPrefix(a.statusText, "Opened 1 of 2 files; open failed: could not parse bad.sqlplan") {
		t.Fatalf("status %q", a.statusText)
	}

	// A file that is not valid UTF-8 opens, and the summary keeps its warning
	// (saving rewrites the undecodable bytes) rather than replacing it.
	if err := os.WriteFile(filepath.Join(dir, "latin1.sql"), []byte("SELECT 'caf\xe9'"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "e.sql"), []byte("SELECT 'e'"), 0o644); err != nil {
		t.Fatal(err)
	}
	openThroughDialog(t, a, dir, "latin1.sql", "e.sql")
	if want := "Opened 2 files; 1 not valid UTF-8 (first latin1.sql): unreadable bytes shown as � (File > Reopen as Windows-1252)"; a.statusText != want {
		t.Fatalf("status %q, want %q", a.statusText, want)
	}
}

// Opening files that are already open does not give them a second editor:
// their panel is reused, unsaved edits and all, only the new file opens,
// and the status line says how many were open already. The same holds for
// one file, and for another path to the same file.
func TestOpenQueryFileDoesNotOpenAFileTwice(t *testing.T) {
	a, _ := newStatusTestApp(t, 120, 40)
	dir := writeQueryFiles(t, map[string]string{"a.sql": "SELECT 'a'", "b.sql": "SELECT 'b'", "c.sql": "SELECT 'c'"})
	openThroughDialog(t, a, dir, "a.sql", "b.sql")
	qa := panelsFor(a, dir, "a.sql")[0]
	qa.editor.SetText("SELECT 'edited'")
	count := a.panels.Count()

	openThroughDialog(t, a, dir, "a.sql", "b.sql", "c.sql")
	if got := a.panels.Count(); got != count+1 {
		t.Fatalf("panels %d -> %d, want only c.sql added", count, got)
	}
	for _, name := range []string{"a.sql", "b.sql", "c.sql"} {
		if n := len(panelsFor(a, dir, name)); n != 1 {
			t.Fatalf("%s is open in %d panels", name, n)
		}
	}
	if qa.editor.Text() != "SELECT 'edited'" {
		t.Fatalf("the open a.sql lost its edit: %q", qa.editor.Text())
	}
	if a.statusText != "Opened 1 of 3 files; 2 already open" {
		t.Fatalf("status %q", a.statusText)
	}

	openThroughDialog(t, a, dir, "a.sql")
	if a.panels.Count() != count+1 || a.activeQueryPanel() != qa {
		t.Fatalf("reopening a.sql: %d panels, active is a.sql %v", a.panels.Count(), a.activeQueryPanel() == qa)
	}
	if !strings.HasPrefix(a.statusText, "Already open:") {
		t.Fatalf("status %q", a.statusText)
	}
	openThroughDialog(t, a, dir, "a.sql", "b.sql")
	if a.statusText != "2 files already open" {
		t.Fatalf("reopening two open files: status %q", a.statusText)
	}

	// A second name for a.sql (a hard link) is the same file too.
	if err := os.Link(filepath.Join(dir, "a.sql"), filepath.Join(dir, "alias.sql")); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	openThroughDialog(t, a, dir, "alias.sql")
	if a.panels.Count() != count+1 || a.activeQueryPanel() != qa {
		t.Fatalf("alias.sql opened a new panel: %d panels", a.panels.Count())
	}
}

// The already-open check stats another panel's file only on the chosen
// file's own volume: a panel from a share that is now unreachable must not
// stall File > Open of a local file for the network timeout.
func TestMayBeSameFileOnlyOnOneVolume(t *testing.T) {
	if filepath.VolumeName(`C:\x.sql`) == "" {
		t.Skip("no volume names on this filesystem")
	}
	for _, tt := range []struct {
		a, b string
		want bool
	}{
		{`C:\temp\a.sql`, `c:\TEMP\A.sql`, true},
		{`C:\temp\a.sql`, `D:\temp\a.sql`, false},
		{`C:\temp\a.sql`, `\\fileserver\scripts\report.sql`, false},
		{`\\fileserver\scripts\a.sql`, `\\FILESERVER\Scripts\b.sql`, true},
		{`\\fileserver\scripts\a.sql`, `\\fileserver\other\a.sql`, false},
	} {
		if got := mayBeSameFile(tt.a, tt.b); got != tt.want {
			t.Errorf("mayBeSameFile(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}
