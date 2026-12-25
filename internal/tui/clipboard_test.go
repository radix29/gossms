package tui

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/loop"
	"github.com/radix29/tuikit/tuikittest"
)

// newClipboardTestApp is newTestApp plus the dialogs activeClipboardTarget
// dereferences on its way to the query panel.
func newClipboardTestApp() *App {
	a := newTestApp()
	installDialog(a, dialogs.NewFileDialog())
	installDialog(a, NewPropDialog(a))
	installDialog(a, NewConnectDialog(a))
	return a
}

// bracketedPaste feeds text to a's clipboard as a terminal bracketed paste:
// start marker, one key per rune, end marker.
func bracketedPaste(a *App, text string) {
	c := a.clip()
	c.HandleEvent(tcell.NewEventPaste(true))
	for _, r := range text {
		c.HandleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	c.HandleEvent(tcell.NewEventPaste(false))
}

// focusedQueryPanel builds a query panel whose execution left the results
// pane on the Messages tab (setResult with an error selects it — see
// TestMessagesErrorLinesColoredRed) and gives the panel focus, editor side.
func focusedQueryPanel(t *testing.T, a *App) *QueryPanel {
	t.Helper()
	qp := NewQueryPanel(a, "Query 1")
	a.panels.AddPanel(qp)
	qp.setResult(newTestResult(1, true), false)
	qp.SetBounds(0, 0, 80, 24)
	if !qp.onMessagesTab() {
		t.Fatal("setup: expected the results pane to land on the Messages tab")
	}
	a.focusPanels()
	qp.setResultsFocused(false)
	return qp
}

// TestClipboardTargetIsEditorWhileEditorFocused pins the fix for "Ctrl+V
// does nothing in the query editor": the Messages/plan/text views share the
// results half of the panel, so whichever is showing must only claim the
// clipboard while that half actually holds focus. Before the fix any
// execution that left the pane on Messages redirected Paste to that
// read-only view, which silently dropped it.
func TestClipboardTargetIsEditorWhileEditorFocused(t *testing.T) {
	a := newClipboardTestApp()
	qp := focusedQueryPanel(t, a)

	switch got := a.activeClipboardTarget(); got {
	case clipboardTarget(qp.editor):
	case clipboardTarget(qp.messages):
		t.Fatal("activeClipboardTarget() = the read-only Messages view while the SQL editor holds focus, want the editor")
	default:
		t.Fatalf("activeClipboardTarget() = %T, want the SQL editor", got)
	}
	a.activeClipboardTarget().Paste("SELECT 1")
	if got := qp.editor.Text(); got != "SELECT 1" {
		t.Fatalf("editor text after paste = %q, want %q", got, "SELECT 1")
	}
}

// TestClipboardTargetIsMessagesWhileResultsFocused is the other half of the
// gate above: clicking into the results pane while it shows Messages must
// still make that view the Copy target.
func TestClipboardTargetIsMessagesWhileResultsFocused(t *testing.T) {
	a := newClipboardTestApp()
	qp := focusedQueryPanel(t, a)
	qp.setResultsFocused(true)

	if got := a.activeClipboardTarget(); got != clipboardTarget(qp.messages) {
		t.Fatalf("activeClipboardTarget() = %T, want the Messages view", got)
	}
}

func TestClipboardWorkspaceFocusDropsPaste(t *testing.T) {
	for _, tc := range []struct {
		name     string
		terminal bool
	}{{"delayed native", false}, {"bracketed terminal", true}} {
		t.Run(tc.name, func(t *testing.T) {
			a := newClipboardTestApp()
			qp := focusedQueryPanel(t, a)
			const before = "SELECT old"
			qp.editor.SetText(before)
			target, token := a.activeClipboardTarget(), clipboardTargetToken(a.modals.Top())
			a.focusExplorer()
			if qp.active {
				t.Fatal("setup: QueryPanel must be inactive")
			}
			if tc.terminal {
				a.handleEvent(tcell.NewEventPaste(true))
				for _, r := range "STALE" {
					a.handleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
				}
				a.handleEvent(tcell.NewEventPaste(false))
			} else {
				a.clip().Deliver(target, token, "STALE")
			}
			if got := qp.editor.Text(); got != before {
				t.Errorf("paste with Explorer focus changed the inactive editor: %q", got)
			}
			if got := a.activeClipboardTarget(); got != nil {
				t.Errorf("Explorer clipboard target = %T, want nil", got)
			}
			a.focusPanels()
			a.clip().Deliver(a.activeClipboardTarget(), clipboardTargetToken(a.modals.Top()), "FRESH")
			if got := qp.editor.Text(); got != "FRESH"+before {
				t.Fatalf("first fresh paste after returning to the editor = %q", got)
			}
		})
	}
}

func TestClipboardPanelOverlayKeepsPriorityOutsideWorkspace(t *testing.T) {
	a := newClipboardTestApp()
	a.setScreen(tuikittest.NewScreen(80, 30))
	qp := focusedQueryPanel(t, a)
	qp.tabs.SetActiveIndex(0)
	qp.setResultsFocused(true)
	qp.Draw(a.screen)
	qp.results.ShowText("Value", "owned value")
	qp.Draw(a.screen)
	a.focusExplorer()
	if !a.panels.OverlayActive() {
		t.Fatal("setup: the actual panel value popup must remain open")
	}
	target := a.activeClipboardTarget()
	if target == nil {
		t.Fatal("the owned panel popup lost its clipboard target to Explorer")
	}
	target.SelectAll()
	if got, ok := core.ClipboardCopyText(target); !ok || got != "owned value" {
		t.Fatalf("popup clipboard text = %q, %v; want owned value", got, ok)
	}
}

func TestClipboardTabDropdownDoesNotExposePanel(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		t.Run(map[bool]string{false: "delayed native", true: "bracketed terminal"}[terminal], func(t *testing.T) {
			a := newClipboardTestApp()
			s := tuikittest.NewScreen(80, 30)
			a.setScreen(s)
			qp := focusedQueryPanel(t, a)
			const before = "SELECT old"
			qp.editor.SetText(before)
			target, token := a.activeClipboardTarget(), clipboardTargetToken(a.modals.Top())
			a.panels.SetFramed(true)
			a.panels.SetBounds(25, 2, 55, 26)
			a.panels.Draw(s)
			x, y, ok := s.Find("[v]")
			if !ok {
				t.Fatal("setup: the actual panel-list arrow is not drawn")
			}
			a.panels.HandleMouse(tuikittest.Press(x+1, y))
			a.panels.HandleMouse(tuikittest.Release(x+1, y))
			a.panels.Draw(s)
			if !a.panels.OverlayActive() || !strings.Contains(s.Row(y+1), "Query 1") {
				t.Fatal("setup: the actual panel-list dropdown is not drawn")
			}
			if terminal {
				a.handleEvent(tcell.NewEventPaste(true))
				for _, r := range "STALE" {
					a.handleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
				}
				a.handleEvent(tcell.NewEventPaste(false))
			} else {
				a.clip().Deliver(target, token, "STALE")
			}
			if got := qp.editor.Text(); got != before {
				t.Errorf("paste through the tab dropdown changed its background editor: %q", got)
			}
			if got := a.activeClipboardTarget(); got != nil {
				t.Errorf("tab dropdown exposed clipboard target %T", got)
			}
			a.panels.HandleKey(tuikittest.Key(tcell.KeyEscape))
			if a.panels.OverlayActive() {
				t.Fatal("Escape did not dismiss the panel-list dropdown")
			}
			a.clip().Deliver(a.activeClipboardTarget(), clipboardTargetToken(a.modals.Top()), "FRESH")
			if got := qp.editor.Text(); got != "FRESH"+before {
				t.Errorf("first fresh paste after closing the tab dropdown = %q", got)
			}
		})
	}
}

// TestBracketedPasteAppliesAsOneEdit confirms keys arriving between the two
// EventPaste markers are buffered and applied through Paste rather than
// replayed as typing: a pasted newline must stay a newline. Replaying it as
// KeyEnter hands it to the open IntelliSense popup, which commits its
// selected candidate instead and rewrites the pasted text.
func TestBracketedPasteAppliesAsOneEdit(t *testing.T) {
	a := newClipboardTestApp()
	qp := focusedQueryPanel(t, a)

	a.handleEvent(tcell.NewEventPaste(true))
	for _, ev := range []*tcell.EventKey{
		tcell.NewEventKey(tcell.KeyRune, "a", tcell.ModNone),
		tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone),
		tcell.NewEventKey(tcell.KeyRune, "b", tcell.ModNone),
		// A key a terminal shouldn't send mid-paste: dropped, not acted on.
		tcell.NewEventKey(tcell.KeyF5, "", tcell.ModNone),
	} {
		a.handleEvent(ev)
	}
	a.handleEvent(tcell.NewEventPaste(false))

	if got := qp.editor.Text(); got != "a\nb" {
		t.Fatalf("editor text after bracketed paste = %q, want %q", got, "a\nb")
	}
	if consumed, _ := a.clip().HandleEvent(tcell.NewEventKey(tcell.KeyRune, "c", tcell.ModNone)); consumed {
		t.Fatal("still in paste mode after the end marker")
	}
	// One Paste call, so one undo step takes the whole paste back out.
	qp.editor.Undo()
	if got := qp.editor.Text(); got != "" {
		t.Fatalf("editor text after one Undo = %q, want it emptied by a single undo step", got)
	}
}

// newConnectDialogApp opens the Connect dialog over a focused query panel,
// with no saved connections — the dialog opens on the most recent one when
// there is one, and these tests want an untouched form.
func newConnectDialogApp(t *testing.T) (*App, *QueryPanel) {
	t.Helper()
	a := newClipboardTestApp()
	a.setScreen(tuikittest.NewScreen(80, 30))
	qp := focusedQueryPanel(t, a)
	a.modals.Register(a.connectDialog())
	a.connectDialog().Show()
	a.modals.Sync()
	return a, qp
}

// A paste is aimed at one widget, and the clipboard read that feeds it is
// asynchronous — the native tool is shelled out to, the OSC 52 reply arrives
// as an event later still. If the dialog it was meant for has closed by then,
// the text must be dropped, not re-aimed at whatever is focused now: that is
// the same "silently edits the query editor behind the dialog" failure the
// ClipboardHost work removed from the read half.
func TestPasteIsDroppedWhenItsTargetIsNoLongerFocused(t *testing.T) {
	a, qp := newConnectDialogApp(t)
	target := a.activeClipboardTarget()
	token := clipboardTargetToken(a.modals.Top())
	if target != clipboardTarget(a.connectDialog().fServer) {
		t.Fatalf("setup: target = %T, want the Connect dialog's server field", target)
	}
	before := qp.editor.Text()

	// The read comes back after the user has closed the dialog.
	a.connectDialog().Hide()
	a.modals.Sync()
	a.clip().Deliver(target, token, "ubusql2")

	if got := a.connectDialog().fServer.Value(); got != "" {
		t.Errorf("server field = %q, want it untouched — the dialog was closed", got)
	}
	if got := qp.editor.Text(); got != before {
		t.Errorf("the paste landed in the query editor behind the dialog: %q", got)
	}
}

func TestConnectPendingPasteIsDroppedWhileConnecting(t *testing.T) {
	a, _ := newConnectDialogApp(t)
	d := a.connectDialog()
	target, token := a.activeClipboardTarget(), clipboardTargetToken(a.modals.Top())
	d.connecting = true
	a.clip().Deliver(target, token, "changed during attempt")
	if d.fServer.Value() != "" {
		t.Fatal("a pending clipboard paste changed the credentials during an attempt")
	}
}

func TestConnectPasteIsDroppedAfterPageSwitch(t *testing.T) {
	a, _ := newConnectDialogApp(t)
	d := a.connectDialog()
	target, token := a.activeClipboardTarget(), clipboardTargetToken(a.modals.Top())
	d.tabs.SetActiveIndex(connectTabString)
	before := d.fConnStrPreview.Text()
	a.clip().Deliver(target, token, "stale paste")
	if d.fServer.Value() != "" || d.fConnStrPreview.Text() != before {
		t.Fatal("a delayed field paste edited a detached page or its replacement")
	}
}

// The same paste applied while the dialog is still open goes in — to the
// field that was focused when the read started, and to no other. It used to
// be able to reach another: every edit site checked connectDialog.Visible()
// and re-ran the server lookup directly, so pasting a password popped the
// autocomplete list open over a server name nobody had touched. That list is
// gone (the History pane replaced it), but the targeting rule it exposed is
// what this pins.
func TestPasteLandsOnlyInTheFieldItWasAimedAt(t *testing.T) {
	a, _ := newConnectDialogApp(t)
	a.focusExplorer()
	a.clip().Deliver(a.activeClipboardTarget(), clipboardTargetToken(a.modals.Top()), "ubus")

	d := a.connectDialog()
	if got := d.fServer.Value(); got != "ubus" {
		t.Fatalf("server field = %q, want %q", got, "ubus")
	}

	d.focusWidget(d.fPassword)
	target := a.activeClipboardTarget()
	token := clipboardTargetToken(a.modals.Top())
	if target != clipboardTarget(d.fPassword) {
		t.Fatalf("setup: target = %T, want the password field", target)
	}
	a.clip().Deliver(target, token, "hunter2")

	if d.fPassword.Value() != "hunter2" {
		t.Fatalf("password field = %q, want the pasted text", d.fPassword.Value())
	}
	if got := d.fServer.Value(); got != "ubus" {
		t.Errorf("server field = %q — the password paste reached it too", got)
	}
}

// Quick copies reach the clipboard one at a time, and the last one wins (T71):
// with a goroutine each, a copy whose tool ran slow finished after the next
// one and left the older text on the clipboard. One superseded while it
// waited for the lock is not written at all.
func TestQuickCopiesLeaveTheLastOnTheClipboard(t *testing.T) {
	a := newTestApp()
	entered, release := make(chan struct{}), make(chan struct{})
	var mu sync.Mutex
	var writes []string
	done := make(chan struct{})
	old := clipboardWriter
	clipboardWriter = func(text string) bool {
		if text == "A" {
			close(entered)
			<-release
		}
		mu.Lock()
		writes = append(writes, text)
		mu.Unlock()
		if text == "C" {
			close(done)
		}
		return true
	}
	defer func() { clipboardWriter = old }()

	a.writeClipboard("A")
	<-entered // A's tool is running
	a.writeClipboard("B")
	a.writeClipboard("C")
	// Let B and C queue behind A. Fixed sleeps, not synctest: a goroutine
	// parked on the Dispatcher's write lock (a sync.Mutex) is not durably
	// blocked, so synctest.Wait would hang. Too short only weakens the test — B and C
	// arrive after A, and B is still superseded — it never fails it.
	time.Sleep(20 * time.Millisecond)
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("C never reached the clipboard")
	}
	time.Sleep(20 * time.Millisecond) // and B, if it is going to

	mu.Lock()
	defer mu.Unlock()
	if want := []string{"A", "C"}; !slices.Equal(writes, want) {
		t.Errorf("clipboard writes = %q, want %q: in order, the superseded B skipped", writes, want)
	}
}

// TestBracketedPasteDrawsOnceAtTheEnd pins B15: a frame per pasted key made a
// 10,001-line, 170 KB paste take ~6 minutes. The start marker may draw, the
// buffered keys must not, and the end marker draws the result — a constant
// number of frames whatever the paste's length.
func TestBracketedPasteDrawsOnceAtTheEnd(t *testing.T) {
	a := newClipboardTestApp()
	qp := focusedQueryPanel(t, a)

	frames := 0
	feed := func(ev tcell.Event) {
		t.Helper()
		quit, need := a.handleEvent(ev)
		if quit {
			t.Fatalf("%T quit the event loop", ev)
		}
		if need != loop.SkipFrame {
			frames++
		}
	}
	const lines = 1000
	feed(tcell.NewEventPaste(true))
	for range lines {
		feed(tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone))
		feed(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	}
	feed(tcell.NewEventPaste(false))

	if frames > 2 {
		t.Errorf("paste of %d keys drew %d frames, want at most 2 (start and end markers)", 2*lines, frames)
	}
	if got, want := qp.editor.Text(), strings.Repeat("x\n", lines); got != want {
		t.Errorf("editor holds %d bytes after the paste, want %d", len(got), len(want))
	}

	// A lost end marker must not freeze the screen: anything but a key
	// still draws.
	feed(tcell.NewEventPaste(true))
	before := frames
	feed(tcell.NewEventInterrupt(nil))
	if frames != before+1 {
		t.Error("a background result arriving mid-paste drew no frame")
	}
}

// TestCopyFromEmptyResultsGridLeavesClipboardAlone pins review plan X6: Ctrl+C
// in a results grid showing a set with no rows (`SELECT … WHERE 1 = 0`) indexed
// the missing row 0 and took the process down. It must neither panic nor write
// the clipboard (an empty write would blank whatever the user had copied).
func TestCopyFromEmptyResultsGridLeavesClipboardAlone(t *testing.T) {
	a := newClipboardTestApp()
	qp := NewQueryPanel(a, "Query 1")
	a.panels.AddPanel(qp)
	qp.setResult(&query.Result{Sets: []query.ResultSet{{Columns: []string{"c"}}}}, false)
	qp.SetBounds(0, 0, 80, 24)
	a.focusPanels()
	qp.setResultsFocused(true)
	if got := a.activeClipboardTarget(); got != clipboardTarget(qp.results) {
		t.Fatalf("setup: activeClipboardTarget() = %T, want the results grid", got)
	}

	status := a.statusText
	a.copySelection()
	if n := a.clip().Copies(); n != 0 {
		t.Errorf("copySelection wrote the clipboard %d time(s) from a grid with no rows", n)
	}
	if a.statusText != status {
		t.Errorf("status = %q, want it left at %q", a.statusText, status)
	}
}

func TestGridCopyAndEditMenuUseNativeClipboardContract(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*QueryPanel)
		want  string
		ok    bool
	}{
		{"cell", func(*QueryPanel) {}, "cell", true},
		{"empty cell", func(p *QueryPanel) {
			p.results.SetData([]string{"c"}, [][]string{{""}})
		}, "", true},
		{"empty grid", func(p *QueryPanel) {
			p.results.SetData([]string{"c"}, nil)
		}, "", false},
		{"unselected viewer", func(p *QueryPanel) {
			p.results.ShowText("Preview", "viewer")
		}, "cell", true},
		{"selected viewer", func(p *QueryPanel) {
			p.results.ShowText("Preview", "viewer")
			p.results.SelectAll()
		}, "viewer", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newClipboardTestApp()
			p := NewQueryPanel(a, "Query")
			a.panels.AddPanel(p)
			p.setResult(&query.Result{Sets: []query.ResultSet{{
				Columns: []string{"c"}, Rows: [][]string{{"cell"}},
			}}}, false)
			p.SetBounds(0, 0, 80, 24)
			a.focusPanels()
			p.setResultsFocused(true)
			tc.setup(p)
			var writes []string
			a.clip().Go = func(_ string, fn func()) { fn() }
			a.clip().NativeWrite = func(text string) bool {
				writes = append(writes, text)
				return true
			}
			a.copySelection()
			found := false
			for _, item := range a.buildMenus()[1].Items {
				if item.Label != "Copy" {
					continue
				}
				found = true
				if item.Enabled() != tc.ok {
					t.Fatal("Edit Copy availability disagrees with native Copy")
				}
				if tc.ok {
					item.Action()
				}
			}
			want := []string(nil)
			if tc.ok {
				want = []string{tc.want, tc.want}
			}
			if !found || !slices.Equal(writes, want) {
				t.Fatalf("shortcut/menu writes = %q, want %q", writes, want)
			}
		})
	}
}

func TestNativeClipboardIntegrationPreservesProtectedFieldRefusal(t *testing.T) {
	a, _ := newConnectDialogApp(t)
	d := a.connectDialog()
	d.fPassword.SetValue("protected test value")
	d.focusWidget(d.fPassword)
	d.fPassword.SelectAll()
	before := a.statusText
	a.clip().Go = func(_ string, fn func()) { fn() }
	a.clip().NativeWrite = func(string) bool {
		t.Fatal("protected text reached the clipboard")
		return true
	}
	a.copySelection()
	a.cutSelection()
	if a.clip().Copies() != 0 || a.statusText != before || d.fPassword.Value() != "protected test value" {
		t.Fatal("native Copy fallback weakened protected-field refusal")
	}
}

func TestNativeClipboardIntegrationKeepsOrdinaryTextSelection(t *testing.T) {
	a := newClipboardTestApp()
	p := focusedQueryPanel(t, a)
	p.editor.SetText("selected text")
	p.editor.SelectAll()
	a.clip().Go = func(_ string, fn func()) { fn() }
	var copied string
	a.clip().NativeWrite = func(text string) bool { copied = text; return true }
	a.copySelection()
	if copied != "selected text" || a.clip().Copies() != 1 {
		t.Fatal("ordinary text selection did not reach the existing clipboard dispatcher")
	}
}

// osc52Screen is a screen whose DA1/XTVERSION replies are set by the test,
// for the OSC 52 fallback's status message.
type osc52Screen struct {
	tcell.Screen
	da52     bool
	termName string
	got      []byte
}

// EventQ is never sent to: the test sets a.screen alone, so a.wake has no
// screen and postAndWake only queues; the test drains a.wake itself.
func (s *osc52Screen) EventQ() chan tcell.Event   { return make(chan tcell.Event, 1) }
func (s *osc52Screen) SetClipboard(b []byte)      { s.got = b }
func (s *osc52Screen) HasClipboard() bool         { return s.da52 }
func (s *osc52Screen) Terminal() (string, string) { return s.termName, "" }

// A copy that fell back to OSC 52 says it may not have worked when the
// terminal neither advertised OSC 52 nor is tmux: VTE (xfce4-terminal,
// Terminator) answers DA1 with "?61;1;21;22;28c" and ignores the write, while
// tmux 3.6 answers "?1;2;4c" yet forwards it to the outer terminal.
func TestOSC52CopyStatusHedgesOnlyWhenUnadvertised(t *testing.T) {
	old := clipboardWriter
	clipboardWriter = func(string) bool { return false } // no native tool
	defer func() { clipboardWriter = old }()

	for _, tc := range []struct {
		name     string
		da52     bool
		termName string
		want     string
	}{
		{"VTE", false, "", "Copied via terminal (may be unsupported)"},
		{"advertises 52", true, "", "Copied to clipboard"},
		{"tmux", false, "tmux", "Copied to clipboard"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			s := &osc52Screen{da52: tc.da52, termName: tc.termName}
			a.screen = s // a stub: no dialog sizes against it
			a.copyWithStatus("SELECT 1")
			waitAndDrain(t, a)
			if string(s.got) != "SELECT 1" {
				t.Fatalf("OSC 52 write = %q, want the copied text", s.got)
			}
			if a.statusText != tc.want {
				t.Errorf("status = %q, want %q", a.statusText, tc.want)
			}
		})
	}
}

// TestPasteDropsBOMs: clip.exe leaves its input's BOM on the Windows clipboard
// as a U+FEFF, and a terminal paste (Windows Terminal's Ctrl+V) brought it into
// the editor, invisible, where SQL Server rejected it as a syntax error near a
// seemingly empty token. Pasted mid-line it lands mid-text, so every one goes, on both paths.
func TestPasteDropsBOMs(t *testing.T) {
	const in, want = "\uFEFFSELECT 1\uFEFF;", "SELECT 1;"

	a := newClipboardTestApp()
	qp := focusedQueryPanel(t, a)
	bracketedPaste(a, in)
	if got := qp.editor.Text(); got != want {
		t.Fatalf("editor text after bracketed paste = %q, want %q", got, want)
	}

	a = newClipboardTestApp()
	qp = focusedQueryPanel(t, a)
	a.clip().Deliver(a.activeClipboardTarget(), clipboardTargetToken(a.modals.Top()), in)
	if got := qp.editor.Text(); got != want {
		t.Fatalf("editor text after clipboard paste = %q, want %q", got, want)
	}
}

// Edit > Undo and Redo act on a focused field as on the query editor.
func TestEditMenuUndoReachesAnInputField(t *testing.T) {
	d := twoPaneConnectDialog(t)
	a := d.app
	a.modals.Register(d)
	a.modals.Sync()
	d.focusWidget(d.fServer)
	d.fServer.SetValue("srv")
	for _, r := range "01" {
		d.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	if got := d.fServer.Value(); got != "srv01" {
		t.Fatalf("typing left %q in the field, want %q", got, "srv01")
	}
	a.editorUndo()
	if got := d.fServer.Value(); got != "srv" {
		t.Errorf("Edit > Undo left %q, want %q", got, "srv")
	}
	a.editorRedo()
	if got := d.fServer.Value(); got != "srv01" {
		t.Errorf("Edit > Redo left %q, want %q", got, "srv01")
	}
}

// The CUA clipboard keys, as SSMS has them: Shift+Delete cuts, Ctrl+Insert
// copies, Shift+Insert pastes, in the editor and in a dialog's field.
// Shift+Delete with nothing selected, and every other modifier, is not a
// clipboard key.
func TestCUAClipboardKeys(t *testing.T) {
	for _, target := range []string{"editor", "field"} {
		for _, tc := range []struct {
			name     string
			key      tcell.Key
			mod      tcell.ModMask
			selected bool
			want     string
			copied   []string
		}{
			{"Shift+Delete cuts", tcell.KeyDelete, tcell.ModShift, true, "", []string{"abc"}},
			{"Shift+Delete without a selection", tcell.KeyDelete, tcell.ModShift, false, "bc", nil},
			{"Delete", tcell.KeyDelete, tcell.ModNone, true, "", nil},
			{"Ctrl+Insert copies", tcell.KeyInsert, tcell.ModCtrl, true, "abc", []string{"abc"}},
			{"Ctrl+Insert without a selection", tcell.KeyInsert, tcell.ModCtrl, false, "abc", nil},
			{"Shift+Insert pastes", tcell.KeyInsert, tcell.ModShift, true, "PASTED", nil},
			{"Insert", tcell.KeyInsert, tcell.ModNone, true, "abc", nil},
			{"Ctrl+Shift+Insert", tcell.KeyInsert, tcell.ModCtrl | tcell.ModShift, true, "abc", nil},
		} {
			t.Run(target+"/"+tc.name, func(t *testing.T) {
				var a *App
				var text func() string
				if target == "editor" {
					a = newClipboardTestApp()
					a.setScreen(tuikittest.NewScreen(80, 30))
					qp := focusedQueryPanel(t, a)
					qp.editor.SetText("abc")
					text = qp.editor.Text
				} else {
					a, _ = newConnectDialogApp(t)
					d := a.connectDialog()
					d.fServer.SetValue("abc")
					d.focusWidget(d.fServer)
					a.handleKey(tuikittest.Key(tcell.KeyHome, tcell.ModNone))
					text = d.fServer.Value
				}
				a.menuBar = a.newMenuBar()
				want := tc.copied
				if target == "editor" && tc.mod == tcell.ModCtrl && !tc.selected {
					want = []string{"abc\n"} // as Ctrl+C: the line
				}
				if tc.selected {
					a.activeClipboardTarget().SelectAll()
				}
				var copied []string
				a.clip().Go = func(_ string, fn func()) { fn() }
				a.clip().NativeWrite = func(s string) bool { copied = append(copied, s); return true }
				a.clip().NativeRead = func() (string, bool) { return "PASTED", true }
				a.clip().Post = a.wake.Queue // the test screen has no event queue to wake

				a.handleKey(tuikittest.Key(tc.key, tc.mod))
				a.wake.Drain()

				if got := text(); got != tc.want {
					t.Errorf("text = %q, want %q", got, tc.want)
				}
				if !slices.Equal(copied, want) {
					t.Errorf("copied %q, want %q", copied, want)
				}
			})
		}
	}
}

// Edit > Undo, Redo, Cut and Paste are grey while they would do nothing: no
// history that way, or text the user can't edit.
func TestEditMenuGreysWhatWouldDoNothing(t *testing.T) {
	check := func(a *App, when string, want ...string) {
		t.Helper()
		var got []string
		for _, m := range a.buildMenus() {
			for _, it := range m.Items {
				if m.Label == "Edit" && slices.Contains([]string{"Undo", "Redo", "Cut", "Paste"}, it.Label) && it.Enabled() {
					got = append(got, it.Label)
				}
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: enabled %v, want %v", when, got, want)
		}
	}

	a := newClipboardTestApp()
	qp := focusedQueryPanel(t, a)
	qp.editor.SetText("SELECT 1;")
	check(a, "editor, no history", "Cut", "Paste")
	qp.editor.Paste("-- note\n")
	check(a, "editor, edited", "Undo", "Cut", "Paste")
	qp.editor.Paste("x")
	a.editorUndo()
	check(a, "editor, one of two undone", "Undo", "Redo", "Cut", "Paste")
	qp.editor.SelectAll()
	qp.editor.SetReadOnly(true)
	check(a, "editor, read-only with a selection")

	d := twoPaneConnectDialog(t)
	a = d.app
	a.modals.Register(d)
	a.modals.Sync()
	d.focusWidget(d.fServer)
	d.fServer.SetValue("srv")
	check(a, "field, no history", "Paste")
	d.fServer.Paste("1")
	check(a, "field, edited", "Undo", "Paste")
	a.editorUndo()
	check(a, "field, undone", "Redo", "Paste")
	d.focusWidget(d.fPassword)
	d.fPassword.SetValue("hunter2")
	d.fPassword.SelectAll()
	check(a, "password with a selection", "Paste")
}

// Ctrl+C and Ctrl+X with nothing selected take the caret's line, from the keys
// and from the Edit menu; read-only text is only copied from, and an empty
// editor or a one-line field gives up nothing.
func TestCopyAndCutTakeTheLineWithNothingSelected(t *testing.T) {
	edit := func(a *App, label string) controls.MenuItem {
		for _, m := range a.buildMenus() {
			for _, it := range m.Items {
				if m.Label == "Edit" && it.Label == label {
					return it
				}
			}
		}
		t.Fatalf("no Edit > %s", label)
		return controls.MenuItem{}
	}
	for _, tc := range []struct {
		name, text    string
		readOnly      bool
		copyTo, cutTo string
		left          string
	}{
		{"line", "aa\nbb", false, "aa\n", "aa\n", "bb"},
		{"read-only", "aa\nbb", true, "aa\n", "", "aa\nbb"},
		{"empty", "", false, "", "", ""},
	} {
		for _, menu := range []bool{false, true} {
			a := newClipboardTestApp()
			a.setScreen(tuikittest.NewScreen(80, 30))
			qp := focusedQueryPanel(t, a)
			qp.editor.SetText(tc.text)
			qp.editor.SetReadOnly(tc.readOnly)
			a.menuBar = a.newMenuBar()
			var copied []string
			a.clip().Go = func(_ string, fn func()) { fn() }
			a.clip().NativeWrite = func(s string) bool { copied = append(copied, s); return true }
			run := func(label string, key tcell.Key, want string) {
				t.Helper()
				copied = nil
				if item := edit(a, label); menu && item.Enabled() != (want != "") {
					t.Errorf("%s: Edit > %s enabled = %v", tc.name, label, item.Enabled())
				} else if menu {
					item.Action()
				} else {
					a.handleKey(tuikittest.Key(key, tcell.ModCtrl))
				}
				if got := strings.Join(copied, "|"); got != want {
					t.Errorf("%s: %s (menu %v) copied %q, want %q", tc.name, label, menu, got, want)
				}
			}
			run("Copy", tcell.KeyCtrlC, tc.copyTo)
			run("Cut", tcell.KeyCtrlX, tc.cutTo)
			if got := qp.editor.Text(); got != tc.left {
				t.Errorf("%s: text %q, want %q", tc.name, got, tc.left)
			}
		}
	}
}
