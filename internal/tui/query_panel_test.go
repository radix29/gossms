package tui

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/vt"
	"github.com/radix29/gossms/internal/cli/output"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/theme"
)

func newTestResult(sets int, withError bool) *query.Result {
	r := &query.Result{}
	for range sets {
		r.Sets = append(r.Sets, query.ResultSet{Columns: []string{"c"}, Rows: [][]string{{"v"}}})
	}
	r.Messages = append(r.Messages, query.Message{Text: "(1 row affected)"})
	if withError {
		r.Messages = append(r.Messages, query.Message{Text: "boom", IsError: true})
	}
	return r
}

// The cell cap must not truncate the last column beside empty grid width.
func TestQueryResultsLastColumnFillsGrid(t *testing.T) {
	a := newTestApp()
	a.cfg.MaxCellLength = config.DefaultMaxCellLength
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 100, 30)
	scr, err := tcell.NewTerminfoScreenFromTty(vt.NewMockTerm(vt.MockOptSize{X: 100, Y: 30}))
	if err != nil {
		t.Fatal(err)
	}
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(scr.Fini)
	long := strings.Repeat("x", 80)
	qp.setResult(&query.Result{Sets: []query.ResultSet{{Columns: []string{"id", "xml"}, Rows: [][]string{{"1", long}}}}}, false)
	qp.Draw(scr) // the grid is sized by the panel's layout in Draw
	if w, capped := qp.results.ColumnWidth(1), config.DefaultMaxCellLength+2; w <= capped {
		t.Errorf("last column width = %d, want wider than the %d cap", w, capped)
	}
	if w := qp.results.ColumnWidth(0); w > config.DefaultMaxCellLength+2 {
		t.Errorf("first column width = %d, want within the cap", w)
	}
}

func TestQueryResultsTabGroupHostsAllViewsThroughApp(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	for _, mode := range []ResultsMode{ResultsModeGrid, ResultsModeText} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			a, screen := newStatusTestApp(t, 160, 40)
			a.cfg.MaxCellLength = config.DefaultMaxCellLength
			qp := NewQueryPanel(a, "Query")
			t.Cleanup(qp.Close)
			a.jumpToPanel(a.panels.AddPanel(qp))
			a.focusPanels()
			qp.editor.SetText("SELECT 1\nSELECT 2")
			res := newTestResult(2, false)
			res.Sets[0].Rows = [][]string{{"first-result"}, {"first-extra"}}
			res.Sets[1].Rows = [][]string{{"second-result"}, {"second-extra"}}
			res.Messages = []query.Message{{Text: "message-marker", Line: 2}}
			res.PlanXML = []string{testPlanXML}
			qp.setResult(res, false)
			qp.SetResultsMode(mode)
			a.layoutAll()
			want := []controls.TabContent{qp.results, qp.results, qp.planView, qp.messages}
			if mode == ResultsModeText {
				want[0], want[1] = qp.resultsText, qp.resultsText
			}
			group := qp.tabs
			for index, child := range want {
				if index > 0 {
					a.handleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
				}
				a.draw()
				rects := group.Rects()
				if qp.tabs != group || group.ActiveIndex() != index || group.ActiveContent() != child ||
					group.Bounds() != qp.splitter.SecondRect() || child.Bounds() != rects.Content {
					t.Fatalf("page %d was not the actual retained child in the group's content", index)
				}
				if qp.resultsFocused || !qp.editor.Focused() {
					t.Fatal("editor-focused paging moved the outer focus ring")
				}
				if ownStatus := mode == ResultsModeGrid && index < 2; (rects.Footer.H == 0) != ownStatus {
					t.Fatal("grid and non-grid pages did not use their respective status owners")
				}
				if index != 2 {
					marker := []string{"first-result", "second-result", "", "message-marker"}[index]
					var body strings.Builder
					for y := rects.Content.Y; y < rects.Content.Bottom(); y++ {
						for x := rects.Content.X; x < rects.Content.Right(); x++ {
							body.WriteRune(screen.RuneAt(x, y))
						}
					}
					if !strings.Contains(body.String(), marker) {
						t.Fatalf("page %d did not render its own populated body: %s", index, body.String())
					}
				}
				bar := group.BarView()
				x, y := bar.Segments()[index][0].X+1, bar.Bounds().Y
				for _, buttons := range []tcell.ButtonMask{tcell.Button1, tcell.ButtonNone} {
					a.handleMouse(tcell.NewEventMouse(x, y, buttons, 0))
				}
				if qp.resultsFocused || group.ActiveIndex() != index {
					t.Fatal("an active-strip click stole editor focus or changed selection")
				}
				x, y = rects.Content.X+5, rects.Content.Y+2+index
				for _, buttons := range []tcell.ButtonMask{tcell.Button1, tcell.ButtonNone} {
					a.handleMouse(tcell.NewEventMouse(x, y, buttons, 0))
				}
				target := child.(core.ClipboardTarget)
				if host, ok := child.(core.ClipboardHost); ok {
					target = host.FocusedClipboardTarget()
				}
				if !qp.resultsHasFocus() || !child.(core.Focusable).Focused() ||
					qp.editor.Focused() || target == nil || a.activeClipboardTarget() != target {
					t.Fatalf("page %d did not own content focus and the actual clipboard target", index)
				}
				x, y = bar.Segments()[index][0].X+1, bar.Bounds().Y
				for _, buttons := range []tcell.ButtonMask{tcell.Button1, tcell.ButtonNone} {
					a.handleMouse(tcell.NewEventMouse(x, y, buttons, 0))
				}
				if !child.(core.Focusable).Focused() || a.activeClipboardTarget() != target {
					t.Fatal("an active-strip click introduced a hidden inner focus stop")
				}
				if index == 2 {
					clickPlanViewTab(t, qp.planView, "XML", func(ev *tcell.EventMouse) bool {
						a.handleMouse(ev)
						return true
					})
					a.draw()
					if !strings.Contains(screen.Row(group.Rects().Content.Y+2), "<?xml") {
						t.Fatal("the hosted PlanView did not select or draw XML")
					}
				}
				if index == 3 {
					a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
					if row, _ := qp.editor.CursorPos(); row != 1 {
						t.Fatal("hosted Messages Enter did not navigate to the query line")
					}
				} else {
					a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
				}
				if qp.resultsFocused || !qp.editor.Focused() {
					t.Fatal("the hosted page did not return focus to the SQL editor")
				}
			}
			theme.SetPalette(theme.MCRetro)
			screen.SetSize(80, 20)
			a.layoutAll()
			a.draw()
			footer := group.Rects().Footer
			if group.ActiveContent() != qp.messages || qp.messages.Bounds() != group.Rects().Content ||
				screen.StyleAt(footer.X, footer.Y) != qp.resultsStatusStyle() {
				t.Fatal("narrow resize/theme change lost the active child or footer style")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyPgUp, "", tcell.ModCtrl))
			if group.ActiveContent() != qp.planView || qp.resultsFocused {
				t.Fatal("narrow editor-focused paging did not reach the hosted plan")
			}
		})
	}
}

func TestQueryResultsReplacementRetiresHeldPageInput(t *testing.T) {
	for _, replacement := range []string{"result", "text", "estimated"} {
		for _, overlay := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/overlay=%v", replacement, overlay), func(t *testing.T) {
				a, screen := newStatusTestApp(t, 160, 40)
				a.cfg.MaxCellLength = config.DefaultMaxCellLength
				qp := NewQueryPanel(a, "Query")
				t.Cleanup(qp.Close)
				a.jumpToPanel(a.panels.AddPanel(qp))
				a.focusPanels()
				res := newTestResult(1, false)
				res.Sets[0].Rows = [][]string{{"one"}, {"two"}, {"three"}, {"four"}}
				qp.setResult(res, false)
				a.draw()
				rect := qp.tabs.Rects().Content
				x, y := rect.X+5, rect.Y+2
				if overlay {
					qp.results.ShowText("Value", "query-held-popup")
					a.draw()
					y = -1
					for row := range 40 {
						if col := strings.Index(screen.Row(row), "query-held-popup"); col >= 0 {
							x, y = col+1, row
							break
						}
					}
					if y < 0 {
						t.Fatal("fixture did not draw the actual result overlay")
					}
				}
				a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
				switch replacement {
				case "result":
					next := newTestResult(1, false)
					next.Sets[0].Rows = res.Sets[0].Rows
					qp.setResult(next, false)
				case "text":
					qp.SetResultsMode(ResultsModeText)
				case "estimated":
					qp.setEstimatedPlan(testPlanResult(), false)
					a.handleKey(tcell.NewEventKey(tcell.KeyRune, "3", 0))
				}
				a.draw()
				beforeX, beforeY, beforeShown := screen.Cursor()
				rect = qp.tabs.Rects().Content
				a.handleMouse(tcell.NewEventMouse(rect.X+6, rect.Y+3, tcell.Button1, 0))
				a.draw()
				if replacement == "result" {
					if qp.results.SelectedRow() != 0 {
						t.Fatal("held input selected a row in the replacement result")
					}
				} else if cx, cy, shown := screen.Cursor(); cx != beforeX || cy != beforeY || shown != beforeShown {
					t.Fatal("held input moved the replacement text/plan caret")
				}
				bar := qp.tabs.BarView()
				last := len(bar.Labels) - 1
				x, y = bar.Segments()[last][0].X+1, bar.Bounds().Y
				a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
				if qp.tabs.ActiveIndex() != 0 {
					t.Fatal("held input activated a replacement tab")
				}
				a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
				a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
				a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
				if !qp.onMessagesTab() || qp.tabs.ActiveContent() != qp.messages {
					t.Fatal("fresh input did not resume after replacement and release")
				}
			})
		}
	}
}

func TestQueryResultsTextCompletionRetiresPlaceholderPress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestApp()
		qp := NewQueryPanel(a, "Query")
		t.Cleanup(qp.Close)
		qp.SetBounds(0, 0, 80, 24)
		qp.SetResultsMode(ResultsModeText)
		qp.setResult(largeTextResult(1), false)
		qp.SetActive(true)
		qp.setResultsFocused(true)
		rect := qp.resultsText.Bounds()
		qp.HandleMouse(tcell.NewEventMouse(rect.X+5, rect.Y, tcell.Button1, 0))
		synctest.Wait()
		a.drainPending()
		if qp.textFormatting() || qp.resultsText.Document().Len() < textSyncCells {
			t.Fatal("the queued formatting completion did not install populated text")
		}
		qp.HandleMouse(tcell.NewEventMouse(rect.X+8, rect.Y+3, tcell.Button1, 0))
		if row, col := qp.resultsText.CursorPos(); row != 0 || col != 0 {
			t.Fatal("a placeholder's held press moved the completed text caret")
		}
		qp.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
		qp.HandleMouse(tcell.NewEventMouse(rect.X+8, rect.Y+3, tcell.Button1, 0))
		qp.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
		if row, _ := qp.resultsText.CursorPos(); row != 3 {
			t.Fatal("fresh text input did not resume after completion and physical release")
		}
	})
}

// TestResultsGridKnowsWhichCellsAreNull. The results grid is handed the set
// itself, so it reads the scan's NULL marks rather than matching the text: a
// SQL NULL and the string 'NULL' both read "NULL", and only the first is one.
func TestResultsGridKnowsWhichCellsAreNull(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	set := query.ResultSet{Columns: []string{"a", "b"}, Rows: [][]string{{"NULL", "NULL"}}}
	set.MarkNull(0, 0)
	qp.setResult(&query.Result{Sets: []query.ResultSet{set}}, false)
	if !qp.results.IsNull(0, 0) || qp.results.IsNull(0, 1) {
		t.Errorf("IsNull = %v, %v; want true for the NULL, false for the string 'NULL'",
			qp.results.IsNull(0, 0), qp.results.IsNull(0, 1))
	}
}

// TestMessagesErrorLinesColoredRed confirms the Messages tab tracks which
// rendered line came from an error message (query.Message.IsError) and
// that messagesHighlighter colors exactly those lines red — a plain
// message stays uncolored, an error message's line(s) don't.
func TestMessagesErrorLinesColoredRed(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.setResult(newTestResult(1, true), false) // "(1 row affected)" + error "boom"

	if !qp.onMessagesTab() {
		t.Fatalf("onMessagesTab() = false after a result with errors, want true (Messages selected)")
	}
	if len(qp.messageErrorLines) != 2 {
		t.Fatalf("messageErrorLines = %v, want 2 entries (one per message)", qp.messageErrorLines)
	}
	if qp.messageErrorLines[0] {
		t.Errorf("messageErrorLines[0] = true for a plain message, want false")
	}
	if !qp.messageErrorLines[1] {
		t.Errorf("messageErrorLines[1] = false for the error message, want true")
	}

	// A real Editor, since Document has no exported constructor — the
	// highlighter only reads Line(idx) off it.
	ed := editor.NewEditor(nil)
	ed.SetText("(1 row affected)\nboom")
	lines := ed.Document()
	if runs := qp.messagesHighlighter(lines, 0); runs != nil {
		t.Errorf("messagesHighlighter(0) = %v, want nil (not an error line)", runs)
	}
	runs := qp.messagesHighlighter(lines, 1)
	if len(runs) != 1 || runs[0].Start != 0 || runs[0].Len != len("boom") {
		t.Errorf("messagesHighlighter(1) = %v, want a single run covering the whole line", runs)
	}
}

// TestMessagesErrorLinesSpanMultipleLines confirms a single error message
// whose Text itself contains embedded newlines marks every line it
// produces as an error line, not just its first.
func TestMessagesErrorLinesSpanMultipleLines(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	res := &query.Result{Messages: []query.Message{
		{Text: "line one\nline two", IsError: true},
	}}
	qp.setResult(res, false)

	if len(qp.messageErrorLines) != 2 || !qp.messageErrorLines[0] || !qp.messageErrorLines[1] {
		t.Fatalf("messageErrorLines = %v, want [true true]", qp.messageErrorLines)
	}
	if got := qp.messages.Text(); got != "line one\nline two" {
		t.Fatalf("messages.Text() = %q, want %q", got, "line one\nline two")
	}
}

func TestResultTabsAndInitialSelection(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")

	if got := qp.resultTabs(); got != nil {
		t.Fatalf("resultTabs before any run = %v, want nil", got)
	}

	// Single result set: tab labels are "Results" + "Messages", grid selected.
	qp.setResult(newTestResult(1, false), false)
	tabs := qp.resultTabs()
	if len(tabs) != 2 || tabs[0] != "Results" || tabs[1] != "Messages" {
		t.Errorf("tabs = %v, want [Results Messages]", tabs)
	}
	if qp.tabs.ActiveIndex() != 0 {
		t.Errorf("activeTab = %d, want 0 (first grid)", qp.tabs.ActiveIndex())
	}

	// Multiple result sets: numbered labels.
	qp.setResult(newTestResult(2, false), false)
	tabs = qp.resultTabs()
	if len(tabs) != 3 || tabs[0] != "Results 1" || tabs[1] != "Results 2" || tabs[2] != "Messages" {
		t.Errorf("tabs = %v, want [Results 1, Results 2, Messages]", tabs)
	}

	// Errors select the Messages tab, like SSMS.
	qp.setResult(newTestResult(1, true), false)
	if qp.tabs.ActiveIndex() != 1 {
		t.Errorf("activeTab with errors = %d, want 1 (Messages)", qp.tabs.ActiveIndex())
	}

	// No result sets at all: Messages is the only sensible tab.
	qp.setResult(newTestResult(0, false), false)
	if qp.tabs.ActiveIndex() != 0 || len(qp.resultTabs()) != 1 {
		t.Errorf("activeTab/tabs with no sets = %d/%v, want 0/[Messages]", qp.tabs.ActiveIndex(), qp.resultTabs())
	}
}

func TestSetActiveTabBounds(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.setResult(newTestResult(2, false), false)

	qp.tabs.SetActiveIndex(2) // Messages
	if qp.tabs.ActiveIndex() != 2 {
		t.Errorf("activeTab = %d, want 2", qp.tabs.ActiveIndex())
	}
	qp.tabs.SetActiveIndex(3) // out of range — ignored
	if qp.tabs.ActiveIndex() != 2 {
		t.Errorf("activeTab after out-of-range = %d, want 2", qp.tabs.ActiveIndex())
	}
	qp.tabs.SetActiveIndex(-1) // out of range — ignored
	if qp.tabs.ActiveIndex() != 2 {
		t.Errorf("activeTab after negative = %d, want 2", qp.tabs.ActiveIndex())
	}
}

func TestResultsTabPagingOnlySelectsChangedTabs(t *testing.T) {
	for _, tc := range []struct {
		name          string
		active, count int
		key           tcell.Key
		mod           tcell.ModMask
		selected      int
		handled       bool
	}{
		{"next", 0, 3, tcell.KeyPgDn, tcell.ModCtrl, 1, true},
		{"previous", 2, 3, tcell.KeyPgUp, tcell.ModCtrl, 1, true},
		{"combined modifiers", 1, 3, tcell.KeyPgDn, tcell.ModCtrl | tcell.ModShift | tcell.ModAlt, 2, true},
		{"first boundary", 0, 3, tcell.KeyPgUp, tcell.ModCtrl, -1, true},
		{"last boundary", 2, 3, tcell.KeyPgDn, tcell.ModCtrl, -1, true},
		{"single tab", 0, 1, tcell.KeyPgDn, tcell.ModCtrl, -1, true},
		{"plain paging reaches editor", 0, 3, tcell.KeyPgDn, 0, -1, true},
		{"empty reaches editor", 0, 0, tcell.KeyPgDn, tcell.ModCtrl, -1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			qp := NewQueryPanel(newTestApp(), "Query")
			if tc.count > 0 {
				qp.setResult(newTestResult(tc.count-1, false), false)
				qp.tabs.SetActiveIndex(tc.active)
			}
			selected, calls := -1, 0
			bind := qp.tabs.OnSelect
			qp.tabs.OnSelect = func(i int) {
				selected, calls = i, calls+1
				bind(i)
			}
			handled := qp.HandleKey(tcell.NewEventKey(tc.key, "", tc.mod))
			if handled != tc.handled || selected != tc.selected || calls > 1 || (calls == 1) != (tc.selected >= 0) {
				t.Fatalf("handled %v, selected %d (%d calls); want %v, %d",
					handled, selected, calls, tc.handled, tc.selected)
			}
		})
	}
}

// TestQueryPanelCtrlUpDownReachesEditorByDefault pins down that Ctrl+Up/Down
// reaches the editor while it holds focus: giving the splitter first
// refusal of every key would resize instead of ever reaching the editor.
func TestQueryPanelCtrlUpDownReachesEditorByDefault(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.setResult(newTestResult(1, false), false)

	if qp.resultsFocused {
		t.Fatalf("resultsFocused = true by default, want false (editor)")
	}
	// A line above the caret, so Ctrl+Up moves it: on the first line the editor
	// acts on nothing and rightly answers false.
	qp.editor.SetText("select 1\nselect 2")
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyEnd, "", tcell.ModCtrl))
	before := qp.splitter.Ratio()
	if !qp.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModCtrl)) {
		t.Fatalf("Ctrl+Up not consumed")
	}
	if row, _ := qp.editor.CursorPos(); row != 0 {
		t.Errorf("caret on line %d after Ctrl+Up, want 0: the key did not reach the editor", row)
	}
	if qp.splitter.Ratio() != before {
		t.Errorf("splitter ratio changed %v -> %v while the editor was focused; Ctrl+Up leaked to the resize shortcut", before, qp.splitter.Ratio())
	}
}

// TestQueryPanelCtrlUpDownResizesWhenResultsFocused confirms the resize
// shortcut still works — just gated to when the results grid, not the
// editor, holds focus (mirrors the App-level explorer/panels splitter gate).
func TestQueryPanelCtrlUpDownResizesWhenResultsFocused(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.setResult(newTestResult(1, false), false)
	qp.setResultsFocused(true)

	before := qp.splitter.Ratio()
	if !qp.HandleKey(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModCtrl)) {
		t.Fatalf("Ctrl+Up not consumed while results focused")
	}
	if got := qp.splitter.Ratio(); got >= before {
		t.Errorf("splitter ratio = %v, want less than %v (Ctrl+Up should shrink the editor pane)", got, before)
	}
}

// TestQueryPanelEscapeReturnsFocusToEditor confirms Escape is the keyboard
// way back out of the results grid, since nothing else moves focus there
// except a mouse click.
func TestQueryPanelEscapeReturnsFocusToEditor(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.setResultsFocused(true)

	if !qp.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone)) {
		t.Fatalf("Escape not consumed while results focused")
	}
	if qp.resultsFocused {
		t.Errorf("resultsFocused still true after Escape")
	}
}

// TestQueryPanelBlockClickSelectsStatement: a gutter double-click or a
// triple-click in the query editor selects the statement there, as Ctrl+Enter
// does; a single gutter click selects the line, and single and double clicks on
// the text keep caret and word.
func TestQueryPanelBlockClickSelectsStatement(t *testing.T) {
	qp := NewQueryPanel(newTestApp(), "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.editor.SetText("SELECT 1;\nSELECT name\nFROM sys.objects;")
	r := qp.editor.Bounds()
	click := func(x, y int) {
		qp.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
		qp.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	}
	const want = "SELECT name\nFROM sys.objects;"

	click(r.X, r.Y+1) // gutter
	if got := qp.editor.SelectedText(); got != "SELECT name\n" {
		t.Fatalf("gutter click selected %q, want the line", got)
	}
	click(r.X, r.Y+1)
	if got := qp.editor.SelectedText(); got != want {
		t.Fatalf("gutter double-click selected %q, want %q", got, want)
	}
	x := r.X + 10 // inside "sys" on row 2
	click(x, r.Y+2)
	if qp.editor.HasSelection() {
		t.Fatalf("single click selected %q", qp.editor.SelectedText())
	}
	click(x, r.Y+2)
	if got := qp.editor.SelectedText(); got != "sys" {
		t.Fatalf("double-click selected %q, want the word", got)
	}
	click(x, r.Y+2)
	if got := qp.editor.SelectedText(); got != want {
		t.Fatalf("triple-click selected %q, want %q", got, want)
	}

	// An indented statement with no ';' before it: its line number, not the
	// statement above.
	qp.editor.SetText("SELECT 1\n    SELECT 2")
	click(r.X, r.Y+1)
	click(r.X, r.Y+1)
	if got := qp.editor.SelectedText(); got != "SELECT 2" {
		t.Fatalf("gutter double-click on an indented line selected %q, want %q", got, "SELECT 2")
	}

	// No statement on the line: the triple-click stays a plain press, whose
	// drag selects as usual.
	qp.editor.SetText("SELECT 1\nGO\n\nGO\nSELECT 2")
	click(x, r.Y+2)
	click(x, r.Y+2)
	qp.HandleMouse(tcell.NewEventMouse(x, r.Y+2, tcell.Button1, tcell.ModNone))
	qp.HandleMouse(tcell.NewEventMouse(x, r.Y+4, tcell.Button1, tcell.ModNone))
	qp.HandleMouse(tcell.NewEventMouse(x, r.Y+4, tcell.ButtonNone, tcell.ModNone))
	if !qp.editor.HasSelection() {
		t.Fatal("a triple-click with no statement under it swallowed the press's drag")
	}
}

// TestQueryPanelClickRoutesFocusBetweenEditorAndResults confirms a click is
// what actually moves focus between the two sub-regions — the only way in,
// besides the default, to reach the results grid.
func TestQueryPanelClickRoutesFocusBetweenEditorAndResults(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.setResult(newTestResult(1, false), false)

	resultsRect := qp.splitter.SecondRect()
	click := tcell.NewEventMouse(resultsRect.X+1, resultsRect.Y+2, tcell.Button1, tcell.ModNone)
	if !qp.HandleMouse(click) {
		t.Fatalf("click into results area not handled")
	}
	if !qp.resultsFocused {
		t.Errorf("resultsFocused = false after clicking into results, want true")
	}

	// The release between the two clicks is what makes the second one a
	// second click rather than the continuation of a drag out of the
	// results grid — see QueryPanel.dragZone, which would otherwise (quite
	// correctly) route it back to the grid.
	qp.HandleMouse(tcell.NewEventMouse(resultsRect.X+1, resultsRect.Y+2, tcell.ButtonNone, tcell.ModNone))

	editorRect := qp.splitter.FirstRect()
	click = tcell.NewEventMouse(editorRect.X+10, editorRect.Y, tcell.Button1, tcell.ModNone)
	if !qp.HandleMouse(click) {
		t.Fatalf("click into editor area not handled")
	}
	if qp.resultsFocused {
		t.Errorf("resultsFocused = true after clicking into editor, want false")
	}
}

func TestQueryPanelPlanPlaceholderClickFocusesResults(t *testing.T) {
	for _, mode := range []string{"waiting", "parse-error"} {
		for _, button := range []tcell.ButtonMask{tcell.Button1, tcell.Button2} {
			t.Run(fmt.Sprintf("%s/%d", mode, button), func(t *testing.T) {
				qp := NewQueryPanel(newTestApp(), "Query 1")
				qp.SetBounds(0, 0, 80, 24)
				qp.editor.SetText("SELECT 1")
				qp.planView = qp.newPlanView()
				if mode == "waiting" {
					qp.planView.SetLive(nil, nil)
				} else if err := qp.planView.SetPlanXML("bad"); err == nil {
					t.Fatal("invalid XML was accepted")
				}
				qp.resultsShown = true
				qp.bindResultTabs(0)
				r := qp.splitter.SecondRect()
				if !qp.HandleMouse(tcell.NewEventMouse(r.X+4, r.Y+4, button, tcell.ModNone)) || !qp.resultsFocused {
					t.Fatal("clicking the plan placeholder did not focus results")
				}
				qp.HandleMouse(tcell.NewEventMouse(r.X+4, r.Y+4, tcell.ButtonNone, tcell.ModNone))
				qp.HandleKey(tcell.NewEventKey(tcell.KeyRune, "2", tcell.ModNone))
				if qp.editor.Text() != "SELECT 1" {
					t.Fatal("plan navigation edited SQL after clicking the placeholder")
				}
			})
		}
	}
}

func TestQueryPanelShortSummaryClickFocusesResults(t *testing.T) {
	for _, button := range []tcell.ButtonMask{tcell.Button1, tcell.Button2} {
		t.Run(fmt.Sprint(button), func(t *testing.T) {
			qp := NewQueryPanel(newTestApp(), "Query 1")
			qp.SetBounds(0, 0, 80, 24)
			qp.editor.SetText("SELECT 1")
			qp.setEstimatedPlan(testPlanResult(), false)
			for _, key := range []string{"2", "o", "o"} {
				qp.planView.HandleKey(tcell.NewEventKey(tcell.KeyRune, key, tcell.ModNone))
			}
			qp.setResultsFocused(false)
			if !qp.HandleMouse(tcell.NewEventMouse(2, 20, button, tcell.ModNone)) || !qp.resultsFocused {
				t.Fatal("clicking the shortened Summary header did not focus results")
			}
			qp.HandleMouse(tcell.NewEventMouse(2, 20, tcell.ButtonNone, tcell.ModNone))
			qp.HandleKey(tcell.NewEventKey(tcell.KeyRune, "1", tcell.ModNone))
			if qp.editor.Text() != "SELECT 1" || qp.planView.OverlayActive() {
				t.Fatal("short Summary click edited SQL or opened an invisible overlay")
			}
		})
	}
}

// TestQueryPanelEditorDragDoesNotStealSplitterOrTabs pins down the gesture
// ownership QueryPanel.dragZone establishes: a text-selection drag started
// in the editor keeps every event until the button comes back up, even
// once the pointer has wandered down over the splitter bar and the results
// tab bar directly below it. Without it the splitter grabs the drag and
// resizes the panes mid-selection, and every motion event landing on the
// tab row flips the active results tab.
func TestQueryPanelEditorDragDoesNotStealSplitterOrTabs(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.editor.SetText("SELECT 1\nSELECT 2\nSELECT 3\n")
	// Two result sets, so there is more than one tab to switch between.
	qp.setResult(newTestResult(2, false), false)
	qp.tabs.SetActiveIndex(0)

	ratioBefore := qp.splitter.Ratio()
	editorRect := qp.splitter.FirstRect()
	barY := qp.splitter.SplitPos()

	qp.HandleMouse(tcell.NewEventMouse(editorRect.X+10, editorRect.Y, tcell.Button1, tcell.ModNone))
	if z, held := qp.dragZone.Owner(); !held || z != qZoneEditor {
		t.Fatalf("dragZone = %v (held %v) after pressing in the editor, want qZoneEditor", z, held)
	}
	// Drag on down across the splitter bar and the tab row below it.
	for _, y := range []int{barY - 1, barY, qp.tabs.Rects().Tabs.Y, qp.tabs.Rects().Tabs.Y + 2} {
		qp.HandleMouse(tcell.NewEventMouse(editorRect.X+10, y, tcell.Button1, tcell.ModNone))
	}
	qp.HandleMouse(tcell.NewEventMouse(editorRect.X+10, qp.tabs.Rects().Tabs.Y+2, tcell.ButtonNone, tcell.ModNone))

	if got := qp.splitter.Ratio(); got != ratioBefore {
		t.Errorf("splitter ratio = %v after an editor drag crossing the bar, want %v", got, ratioBefore)
	}
	if qp.tabs.ActiveIndex() != 0 {
		t.Errorf("activeTab = %d after an editor drag crossing the tab row, want 0", qp.tabs.ActiveIndex())
	}
	if qp.resultsFocused {
		t.Errorf("resultsFocused = true after a drag that started in the editor, want false")
	}
	if z, held := qp.dragZone.Owner(); held {
		t.Errorf("dragZone = %v after the release, want none held", z)
	}
}

// TestQueryPanelSwallowsWheelDuringADrag is the other half of that gesture
// ownership: a wheel tick isn't part of the drag, so it must be swallowed
// rather than fall through to the positional routing below, which would hand
// it to whichever sub-region the pointer has drifted over — scrolling the
// results grid out from under a text selection still in progress.
//
// App.handleMouse's gestureOwner happens to swallow this one level up today
// (it arms ownerPanels for any press in this column), so this pins the
// invariant where it belongs rather than relying on a caller to keep arming
// one.
func TestQueryPanelSwallowsWheelDuringADrag(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.editor.SetText("SELECT 1\nSELECT 2\nSELECT 3\n")
	// Enough rows that the grid genuinely has somewhere to scroll to —
	// newTestResult's one-row sets would make the assertion below vacuous.
	big := &query.Result{Sets: []query.ResultSet{{Columns: []string{"c"}}}}
	for range 200 {
		big.Sets[0].Rows = append(big.Sets[0].Rows, []string{"v"})
	}
	qp.setResult(big, false)
	qp.tabs.SetActiveIndex(0)

	editorRect := qp.splitter.FirstRect()
	qp.HandleMouse(tcell.NewEventMouse(editorRect.X+10, editorRect.Y, tcell.Button1, tcell.ModNone))
	if z, held := qp.dragZone.Owner(); !held || z != qZoneEditor {
		t.Fatalf("dragZone = %v (held %v) after pressing in the editor, want qZoneEditor", z, held)
	}
	scrollBefore := qp.results.ScrollRow()

	// Wheel, mid-drag, down over the results grid. Several ticks, so the
	// assertion doesn't depend on one being enough to move a short grid.
	for range 5 {
		if !qp.HandleMouse(tcell.NewEventMouse(editorRect.X+10, qp.tabs.Rects().Tabs.Y+3, tcell.WheelDown, tcell.ModNone)) {
			t.Fatal("HandleMouse returned false for a wheel tick during a drag; it must consume it")
		}
	}
	if got := qp.results.ScrollRow(); got != scrollBefore {
		t.Errorf("results grid scrolled %d -> %d during an editor drag, want it unchanged", scrollBefore, got)
	}
	if z, held := qp.dragZone.Owner(); !held || z != qZoneEditor {
		t.Errorf("dragZone = %v (held %v) after a mid-drag wheel, want it still qZoneEditor", z, held)
	}

	// The release ends the gesture, so the swallow is scoped to it.
	qp.HandleMouse(tcell.NewEventMouse(editorRect.X+10, qp.tabs.Rects().Tabs.Y+3, tcell.ButtonNone, tcell.ModNone))
	if z, held := qp.dragZone.Owner(); held {
		t.Errorf("dragZone = %v after the release, want none held", z)
	}
}

// TestQueryPanelResultsClickDoesNotAccumulateBlockSelection pins down that
// QueryPanel's HandleMouse forwards release events to the results grid, not
// only to the splitter/editor/messages: without that, DataGrid's
// mouseDragging flag (which distinguishes a fresh click from a continued
// drag) never resets, and every click after the first is mistaken for a
// drag continuing from that first click's anchor. Routing every click
// through qp.HandleMouse, including the release in between, rather than
// calling qp.results.HandleMouse directly, is what exercises that path.
func TestQueryPanelResultsClickDoesNotAccumulateBlockSelection(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	res := &query.Result{Sets: []query.ResultSet{{
		Columns: []string{"A", "B"},
		Rows: [][]string{
			{"a0", "b0"},
			{"a1", "b1"},
			{"a2", "b2"},
		},
	}}}
	qp.setResult(res, false)

	// Derived from QueryPanel.layoutChildren + DataGrid.Draw's own layout:
	// the results grid's rect starts one row below the results tab bar
	// (bottom.Y+1), then reserves its own header row and separator before
	// the first data row — so data row i sits at bottom.Y+3+i. The
	// row-number gutter (always on for the results grid) is 3 columns wide
	// for a single-digit row count (3 rows here): 1 digit + 2 padding.
	bottom := qp.splitter.SecondRect()
	row0Y := bottom.Y + 3
	row2Y := bottom.Y + 3 + 2
	colX := bottom.X + 4 // inside column 0, just past the 3-wide gutter

	if !qp.HandleMouse(tcell.NewEventMouse(colX, row0Y, tcell.Button1, tcell.ModNone)) {
		t.Fatal("first click into results not handled")
	}
	qp.HandleMouse(tcell.NewEventMouse(colX, row0Y, tcell.ButtonNone, tcell.ModNone))

	if !qp.HandleMouse(tcell.NewEventMouse(colX, row2Y, tcell.Button1, tcell.ModNone)) {
		t.Fatal("second click into results not handled")
	}
	if r0, c0, r1, c1 := qp.results.SelectionBounds(); r0 != r1 || c0 != c1 {
		t.Fatalf("SelectionBounds() = (%d,%d,%d,%d), want a single cell, not a block accumulated from the first click", r0, c0, r1, c1)
	}
	if row, col := qp.results.SelectedCell(); row != 2 || col != 0 {
		t.Fatalf("SelectedCell() after second click = (%d,%d), want (2,0)", row, col)
	}
}

// TestMessagesTabRendersPlainText confirms the Messages tab's content comes
// from qp.messages (a read-only Editor, filling the whole results pane) and
// not qp.results (the grid) — one line per message, joined with newlines.
func TestMessagesTabRendersPlainText(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)

	qp.setResult(newTestResult(1, true), false) // an error selects the Messages tab
	if !qp.onMessagesTab() {
		t.Fatal("expected Messages tab to be active after an error result")
	}
	want := "(1 row affected)\nboom"
	if got := qp.messages.Text(); got != want {
		t.Errorf("messages.Text() = %q, want %q", got, want)
	}
}

// TestMessagesTabKeysRouteToMessagesEditorNotGrid confirms that once the
// Messages tab is active, keys handed to the results sub-region land on
// qp.messages, not the (now hidden) qp.results grid — the same rect backs
// both, so misrouting would be invisible until Select All/Copy or scrolling
// silently acted on the wrong widget.
func TestMessagesTabKeysRouteToMessagesEditorNotGrid(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.setResult(newTestResult(1, true), false) // Messages tab active
	qp.setResultsFocused(true)

	if !qp.HandleKey(tcell.NewEventKey(tcell.KeyCtrlA, "", tcell.ModNone)) {
		t.Fatalf("Ctrl+A not consumed while on Messages tab")
	}
	if !qp.messages.HasSelection() {
		t.Errorf("expected Ctrl+A to select all in the messages editor")
	}
	if qp.results.HasSelection() {
		t.Errorf("results grid gained a selection; Ctrl+A should not have reached it")
	}
}

// TestResultsToTextRendersAlignedTable confirms Query > Results To Text
// renders into qp.resultsText (a read-only Editor) as a header row, a
// dashed separator, and one line per data row, each column padded to its
// widest value so they line up like a real table.
func TestResultsToTextRendersAlignedTable(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.resultsMode = ResultsModeText
	res := &query.Result{Sets: []query.ResultSet{{
		Columns: []string{"ID", "Name"},
		Rows: [][]string{
			{"1", "Alice"},
			{"22", "Bob"},
		},
	}}}
	qp.setResult(res, false)

	if qp.onMessagesTab() {
		t.Fatal("expected the Results tab, not Messages, to be active")
	}
	if !qp.textTabActive() {
		t.Fatal("expected textTabActive() = true in ResultsModeText")
	}
	want := "ID Name \n-- -----\n1  Alice\n22 Bob  "
	if got := qp.resultsText.Text(); got != want {
		t.Errorf("resultsText.Text() = %q, want %q", got, want)
	}
}

// Results to Text caps every column at Options' "Max characters per column
// (text)", header included, cutting a longer value with no ellipsis as SSMS
// does. Uncapped, one huge cell padded every row of its set to its width.
func TestResultsToTextCapsColumnWidth(t *testing.T) {
	a := newTestApp()
	a.cfg.MaxTextColumnLength = 4
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.resultsMode = ResultsModeText
	qp.setResult(&query.Result{Sets: []query.ResultSet{{
		Columns: []string{"ID", "Description"},
		Rows: [][]string{
			{"1", strings.Repeat("x", 1_000_000)},
			{"22", "ab"},
		},
	}}}, false)

	want := "ID Desc\n-- ----\n1  xxxx\n22 ab  "
	if got := qp.resultsText.Text(); got != want {
		t.Errorf("resultsText.Text() = %q, want %q", got, want)
	}
}

// The text rendering is memoised per result set, and the memo follows the
// result, the tab and the column cap. The rows are changed behind the panel's
// back to tell a reused rendering from a fresh one.
func TestResultsToTextMemo(t *testing.T) {
	a := newTestApp()
	a.cfg.MaxTextColumnLength = 10
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.resultsMode = ResultsModeText
	res := &query.Result{Sets: []query.ResultSet{
		{Columns: []string{"A"}, Rows: [][]string{{"first"}}},
		{Columns: []string{"B"}, Rows: [][]string{{"second"}}},
	}}
	qp.setResult(res, false)
	res.Sets[0].Rows[0][0] = "changed"

	qp.renderActiveTab()
	if got := qp.resultsText.Text(); !strings.Contains(got, "first") {
		t.Fatalf("same set re-rendered: %q, want the memoised text", got)
	}

	qp.tabs.SetActiveIndex(1)
	if got := qp.resultsText.Text(); !strings.Contains(got, "second") {
		t.Fatalf("second tab shows %q, want its own set", got)
	}

	qp.tabs.SetActiveIndex(0)
	a.cfg.MaxTextColumnLength = 3 // same result, same tab
	qp.renderActiveTab()
	if got, want := qp.resultsText.Text(), "A  \n---\ncha"; got != want {
		t.Fatalf("after the cap changed: %q, want %q", got, want)
	}

	qp.setResult(&query.Result{Sets: []query.ResultSet{{Columns: []string{"A"}, Rows: [][]string{{"new"}}}}}, false)
	if got, want := qp.resultsText.Text(), "A  \n---\nnew"; got != want {
		t.Fatalf("a new result: %q, want %q", got, want)
	}
}

// largeTextResult is a result whose sets are each just over textSyncCells, so
// Results to Text formats them off the UI goroutine. Set i's rows read
// "<i>-<row>".
func largeTextResult(sets int) *query.Result {
	res := &query.Result{}
	for i := range sets {
		set := query.ResultSet{Columns: []string{"V"}}
		for r := range textSyncCells + 1 {
			set.Rows = append(set.Rows, []string{fmt.Sprintf("%d-%d", i, r)})
		}
		res.Sets = append(res.Sets, set)
	}
	return res
}

// A set too large to format on the UI goroutine shows a placeholder and a
// status that says so, then the whole rendering once the run lands.
func TestResultsToTextFormatsALargeSetOffTheUIGoroutine(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.resultsMode = ResultsModeText
	qp.setResult(largeTextResult(1), false)

	if got := qp.resultsText.Text(); !strings.HasPrefix(got, "Formatting ") {
		t.Fatalf("resultsText while formatting = %q, want the placeholder", got)
	}
	if got := qp.resultsStatusText(); !strings.Contains(got, "Formatting as text") {
		t.Errorf("status while formatting = %q, want it to say so", got)
	}
	drainUntil(t, a, func() bool { return !qp.textFormatting() }, "the text rendering")

	doc := qp.resultsText.Document()
	if got, want := doc.Len(), textSyncCells+3; got != want {
		t.Fatalf("rendered %d lines, want header + separator + %d rows", got, textSyncCells+1)
	}
	if got := string(doc.Line(doc.Len() - 1)); strings.TrimSpace(got) != fmt.Sprintf("0-%d", textSyncCells) {
		t.Errorf("last line = %q, want the last row", got)
	}
	if got := qp.resultsStatusText(); strings.Contains(got, "Formatting") {
		t.Errorf("status after the rendering landed = %q, still formatting", got)
	}
}

// Switching tabs mid-format supersedes the run: the first set's rendering,
// arriving late, must not replace the second's.
func TestResultsToTextDropsASupersededRendering(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.resultsMode = ResultsModeText
	qp.setResult(largeTextResult(2), false)
	qp.tabs.SetActiveIndex(1)
	drainUntil(t, a, func() bool { return !qp.textFormatting() }, "the second set's rendering")
	a.drainPending()

	doc := qp.resultsText.Document()
	if got := strings.TrimSpace(string(doc.Line(2))); got != "1-0" {
		t.Errorf("first row shown = %q, want the second set's", got)
	}
	if qp.textMemo.key.tab != 1 {
		t.Errorf("memo holds tab %d's rendering, want tab 1's", qp.textMemo.key.tab)
	}
}

// The run latches the placeholder and the status; a panic in it must still
// release them, or the tab reads "Formatting as text..." for the panel's life.
// A row wider than its columns is what panics here.
func TestResultsToTextRunReleasesItsLatchOnAPanic(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.resultsMode = ResultsModeText
	res := largeTextResult(1)
	res.Sets[0].Rows[5] = []string{"x", "a column the set does not have"}
	qp.setResult(res, false)

	drainUntil(t, a, func() bool { return !qp.textFormatting() }, "the latch to clear after the panic")
}

// TestResultsToTextKeysRouteToResultsTextNotGrid confirms that once Results
// To Text is active, keys handed to the results sub-region land on
// qp.resultsText, not the (now hidden) qp.results grid — the same rect
// backs both, so misrouting would be invisible until Select All/Copy or
// scrolling silently acted on the wrong widget (mirrors
// TestMessagesTabKeysRouteToMessagesEditorNotGrid).
func TestResultsToTextKeysRouteToResultsTextNotGrid(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.resultsMode = ResultsModeText
	qp.setResult(newTestResult(1, false), false)
	qp.setResultsFocused(true)

	if !qp.HandleKey(tcell.NewEventKey(tcell.KeyCtrlA, "", tcell.ModNone)) {
		t.Fatalf("Ctrl+A not consumed while on the Results To Text tab")
	}
	if !qp.resultsText.HasSelection() {
		t.Errorf("expected Ctrl+A to select all in the results-text editor")
	}
	if qp.results.HasSelection() {
		t.Errorf("results grid gained a selection; Ctrl+A should not have reached it")
	}
}

// TestCSVSinkWritesHeaderRowsAndBlankLineBetweenSets pins the CSV shape
// Results To File relies on: one header + data rows per set, a blank line
// between sets. The expected bytes are unchanged from the buffer-everything
// writeCSV this replaced — the switch to streaming was meant to change when
// rows are written, not what ends up in the file.
func TestCSVSinkWritesHeaderRowsAndBlankLineBetweenSets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.csv")
	sets := []query.ResultSet{
		{Columns: []string{"a", "b"}, Rows: [][]string{{"1", "2"}, {"3", "4"}}},
		{Columns: []string{"x"}, Rows: [][]string{{"y"}}},
	}

	sink, err := newCSVSink(path, false)
	if err != nil {
		t.Fatalf("newCSVSink: %v", err)
	}
	n := 0
	for _, set := range sets {
		if err := sink.BeginSet(set.Columns); err != nil {
			t.Fatalf("BeginSet: %v", err)
		}
		for _, row := range set.Rows {
			if err := sink.Row(row, nil); err != nil {
				t.Fatalf("Row: %v", err)
			}
			n++
		}
		if err := sink.EndSet(len(set.Rows)); err != nil {
			t.Fatalf("EndSet: %v", err)
		}
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if n != 3 {
		t.Errorf("wrote %d data rows, want 3 (headers excluded)", n)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	want := "a,b\n1,2\n3,4\n\nx\ny\n"
	if string(data) != want {
		t.Errorf("file content = %q, want %q", data, want)
	}
}

// Results To File with formula neutralization on: the sink is a
// query.TypedRowSink, so a text cell starting = gets a ' and an int column's -5
// does not.
func TestCSVSinkNeutralizesFormulasByType(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.csv")
	sink, err := newCSVSink(path, true)
	if err != nil {
		t.Fatal(err)
	}
	var ts query.TypedRowSink = sink
	if err := ts.BeginTypedSet([]string{"s", "n"}, []string{"nvarchar(10)", "int"}, nil); err != nil {
		t.Fatal(err)
	}
	sink.Row([]string{"=1+1", "-5"}, nil)
	sink.EndSet(1)
	if err := sink.Close(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "s,n\n'=1+1,-5\n" {
		t.Errorf("file = %q", data)
	}
}

// A cell containing the delimiter, a quote, or a newline must come back out
// as the same value — csv.Writer quotes it, and the streaming path must not
// have bypassed that.
func TestCSVSinkQuotesAwkwardCells(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.csv")
	sink, err := newCSVSink(path, false)
	if err != nil {
		t.Fatalf("newCSVSink: %v", err)
	}
	if err := sink.BeginSet([]string{"col"}); err != nil {
		t.Fatalf("BeginSet: %v", err)
	}
	for _, cell := range []string{"a,b", `say "hi"`, "line1\nline2"} {
		if err := sink.Row([]string{cell}, nil); err != nil {
			t.Fatalf("Row(%q): %v", cell, err)
		}
	}
	if err := sink.EndSet(3); err != nil {
		t.Fatalf("EndSet: %v", err)
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatalf("reading back: %v", err)
	}
	want := [][]string{{"col"}, {"a,b"}, {`say "hi"`}, {"line1\nline2"}}
	if len(recs) != len(want) {
		t.Fatalf("read %d records, want %d: %q", len(recs), len(want), recs)
	}
	for i := range want {
		if recs[i][0] != want[i][0] {
			t.Errorf("record %d = %q, want %q", i, recs[i][0], want[i][0])
		}
	}
}

// TestCSVSinkKeepsNullEmptyAndTheStringNULLApart. Results To File used to
// write a SQL NULL as NULL, the same as the string 'NULL', and an empty string
// as the same nothing a NULL now gets. NULL is an empty field, ” is "", and
// the string 'NULL' is NULL. Every other field must come out byte-for-byte as
// encoding/csv wrote it before.
func TestCSVSinkKeepsNullEmptyAndTheStringNULLApart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.csv")
	sink, err := newCSVSink(path, false)
	if err != nil {
		t.Fatalf("newCSVSink: %v", err)
	}
	awkward := []string{"a,b", `say "hi"`, "line1\r\nline2", " lead", "\tlead", `\.`, "plain", "naïve"}
	if err := sink.BeginSet([]string{"null", "empty", "text"}); err != nil {
		t.Fatalf("BeginSet: %v", err)
	}
	if err := sink.Row([]string{"NULL", "", "NULL"}, []bool{true, false, false}); err != nil {
		t.Fatalf("Row: %v", err)
	}
	if err := sink.EndSet(1); err != nil {
		t.Fatalf("EndSet: %v", err)
	}
	if err := sink.BeginSet(awkward); err != nil {
		t.Fatalf("BeginSet: %v", err)
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want strings.Builder
	want.WriteString("null,empty,text\n" + `,"",NULL` + "\n\n")
	w := csv.NewWriter(&want)
	w.Write(awkward)
	w.Flush()
	if string(data) != want.String() {
		t.Errorf("file = %q\nwant   %q", data, want.String())
	}
}

// TestCSVSinkOneColumnNullRowSurvivesACSVReader. A lone NULL used to be the bare
// line "\n", which encoding/csv skips, so SELECT nullable_col lost every NULL row.
// It is now "", the separator between sets is still a blank line, and
// multi-column NULLs are unchanged.
func TestCSVSinkOneColumnNullRowSurvivesACSVReader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.csv")
	sink, err := newCSVSink(path, false)
	if err != nil {
		t.Fatalf("newCSVSink: %v", err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(sink.BeginSet([]string{"c"}))
	must(sink.Row([]string{"a"}, []bool{false}))
	must(sink.Row([]string{"NULL"}, []bool{true}))
	must(sink.Row([]string{""}, []bool{false}))
	must(sink.EndSet(3))
	must(sink.BeginSet([]string{"x", "y"}))
	must(sink.Row([]string{"NULL", "NULL"}, []bool{true, true}))
	must(sink.Close())
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "c\na\n\"\"\n\"\"\n\nx,y\n,\n"
	if string(data) != want {
		t.Errorf("file = %q\nwant   %q", data, want)
	}
	r := csv.NewReader(strings.NewReader(strings.SplitN(string(data), "\n\n", 2)[0] + "\n"))
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 { // header + 3 rows
		t.Errorf("csv reader saw %d records, want 4: %q", len(rows), rows)
	}
}

// TestReconnectNeverConnectedNoOp confirms Reconnect on a panel that never
// had a connection (p.conn == nil, e.g. "New Query" with nothing selected
// in Object Explorer) just reports status — there's no Opts to redial with,
// and nothing else about the panel should change.
func TestReconnectNeverConnectedNoOp(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")

	qp.Reconnect()

	if qp.conn != nil {
		t.Errorf("conn = %+v, want nil", qp.conn)
	}
	if a.statusText != "Nothing to reconnect — this query window was never connected" {
		t.Errorf("status = %q, want the never-connected notice", a.statusText)
	}
}

// TestReconnectWhileExecutingNoOp confirms Reconnect refuses to tear down
// the connection a query is actively running on.
func TestReconnectWhileExecutingNoOp(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	sc := &db.ServerConn{Opts: config.Connection{Server: "fake-server"}}
	qp.conn = sc
	qp.executing = true

	qp.Reconnect()

	if qp.conn != sc {
		t.Errorf("conn = %+v, want unchanged (sc)", qp.conn)
	}
	if !sc.IsOpen() {
		t.Error("sc was closed despite the panel still executing")
	}
	if a.statusText != "Cannot reconnect while a query is executing" {
		t.Errorf("status = %q, want the executing notice", a.statusText)
	}
}

// TestNotConnectedMessageDistinguishesNeverConnected confirms
// notConnectedMessage points at Query > Reconnect only when there's an
// actual (if now-closed) connection to redial with — a panel that was never
// connected at all has nothing for Reconnect to act on, so it still points
// at File > Connect.
func TestNotConnectedMessageDistinguishesNeverConnected(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")

	if got := qp.notConnectedMessage(); got != "Not connected — use File > Connect" {
		t.Errorf("notConnectedMessage() with nil conn = %q, want the File > Connect notice", got)
	}

	sc := &db.ServerConn{Opts: config.Connection{Server: "fake-server"}}
	sc.Close()
	qp.conn = sc
	if got := qp.notConnectedMessage(); got != "Not connected — use Query > Reconnect" {
		t.Errorf("notConnectedMessage() with a dropped conn = %q, want the Reconnect notice", got)
	}
}

// TestExecuteDisconnectedOpensConnectDialog: F5 in a window whose connection
// dropped used to say "use Query > Reconnect" and stop. It now opens the
// Connect dialog for that window, pre-filled with the connection it had in the
// database it was last in, and nothing else — no run, no Object Explorer root.
// Cancelling lets the dialog go back to connecting Object Explorer.
func TestExecuteDisconnectedOpensConnectDialog(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.editor.SetText("SELECT 1")
	sc := &db.ServerConn{Opts: config.Connection{Server: "fake-server", User: "sa", Database: "master"}}
	sc.Close()
	qp.conn = sc
	qp.database = "tempdb"

	qp.Execute()

	d := a.connectDialog()
	if !d.Visible() || d.target != qp || d.targetThen == nil {
		t.Fatalf("visible=%v target=%p then=%v, want the dialog open for qp with a retry",
			d.Visible(), d.target, d.targetThen != nil)
	}
	if got := d.fServer.Value(); got != "fake-server" {
		t.Errorf("server = %q, want fake-server", got)
	}
	if got := d.fDatabase.Value(); got != "tempdb" {
		t.Errorf("database = %q, want the window's current tempdb", got)
	}
	if d.focusedWidget() != d.fServer {
		t.Error("focus not on Server Name: Enter in History would replace the pre-filled form")
	}
	if qp.executing || len(a.connections) != 0 {
		t.Error("Execute without a connection started a run or added a connection")
	}

	d.Hide()
	if d.target != nil || d.targetThen != nil {
		t.Error("Hide left the dialog targeting the query window")
	}
}

// TestExecuteWhileConnectingSaysConnecting: Execute in the seconds a new
// window's connect is still in flight (an Entra token fetch makes them
// noticeable) used to report "No active connection — use File > Connect",
// and a Reconnect in that gap started a second dial. Both now say the
// connect is under way, and neither disturbs the panel.
func TestExecuteWhileConnectingSaysConnecting(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.editor.SetText("SELECT 1")
	qp.connectingTo = "t-qmi-01"
	want := "Still connecting to t-qmi-01 — try again once it connects"

	qp.Execute()
	if qp.resultsNotice != want {
		t.Errorf("resultsNotice = %q, want %q", qp.resultsNotice, want)
	}
	if qp.results.ColumnIndex("Message") >= 0 {
		t.Error(`results grid replaced with "No active connection" while connecting`)
	}
	qp.updateConnectionHeader()
	if h := qp.connectionHeader; h.Left != "Connecting to t-qmi-01..." || h.ActionLabel != "" || h.Badge != "" {
		t.Errorf("header = %+v, want only the connecting notice", h)
	}

	sc := &db.ServerConn{Opts: config.Connection{Server: "t-qmi-01"}}
	sc.Close()
	qp.conn = sc // a Reconnect's redial: the old, closed connection stays until the new one lands
	qp.Reconnect()
	if a.statusText != want {
		t.Errorf("Reconnect status = %q, want %q", a.statusText, want)
	}
	if qp.conn != sc || qp.connectingTo != "t-qmi-01" {
		t.Error("Reconnect while connecting started another connect")
	}
}

// The results status line used to live on the DataGrid, which isn't drawn
// on the Messages, Results To Text or Execution Plan tabs — so elapsed
// time, row counts and the live "Executing..." counter all vanished the
// moment the tab changed. Every tab has to produce one.
func TestResultsStatusTextOnEveryTab(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.setResult(newTestResult(1, false), false)

	// Results grid.
	qp.tabs.SetActiveIndex(0)
	if got := qp.resultsStatusText(); !strings.Contains(got, "1 rows") || !strings.Contains(got, "Row: 1") {
		t.Errorf("grid tab status = %q, want the row/column position and row count", got)
	}

	// Results To Text renders the same set through the editor instead.
	qp.SetResultsMode(ResultsModeText)
	if !qp.textTabActive() {
		t.Fatal("textTabActive() = false after switching to Results To Text")
	}
	if got := qp.resultsStatusText(); !strings.Contains(got, "1 rows") {
		t.Errorf("text tab status = %q, want the row count", got)
	}
	qp.SetResultsMode(ResultsModeGrid)

	// Messages.
	qp.tabs.SetActiveIndex(qp.messagesTabIndex())
	if got := qp.resultsStatusText(); !strings.Contains(got, "message") {
		t.Errorf("messages tab status = %q, want a message count", got)
	}
}

// A set Max fetch rows cut short leads the status line with an upper-case
// notice in the alert style, on its own tab and on Messages; a complete set's
// tab stays as it was.
func TestResultsStatusShoutsTruncatedSet(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	res := &query.Result{Sets: []query.ResultSet{
		{Columns: []string{"n"}, Rows: [][]string{{"1"}, {"2"}}, Truncated: true},
		{Columns: []string{"n"}, Rows: [][]string{{"1"}}},
	}}
	qp.setResult(res, false)
	const shout = "MORE ROWS NOT FETCHED - MAX FETCH ROWS IS 2"

	qp.tabs.SetActiveIndex(0)
	if got := qp.resultsStatusText(); !strings.HasPrefix(got, shout) || !strings.Contains(got, "2 rows") {
		t.Errorf("truncated set's status = %q, want it to lead with %q", got, shout)
	}
	if qp.resultsStatusStyle() == theme.StyleGridStatus() {
		t.Error("truncated set's status kept the routine style")
	}
	qp.tabs.SetActiveIndex(1)
	if got := qp.resultsStatusText(); strings.Contains(got, "MORE ROWS") {
		t.Errorf("complete set's status = %q, want no notice", got)
	}
	if qp.resultsStatusStyle() != theme.StyleGridStatus() {
		t.Error("complete set's status took the alert style")
	}
	qp.tabs.SetActiveIndex(qp.messagesTabIndex())
	if got := qp.resultsStatusText(); !strings.HasPrefix(got, shout) {
		t.Errorf("messages tab status = %q, want it to lead with %q", got, shout)
	}
}

// A Results To File run has no sets to mark; the cut is counted on the Result.
func TestResultsStatusShoutsTruncatedExport(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	res := &query.Result{SinkSetsTruncated: 1, MaxRows: 7}
	qp.setResult(res, false)
	if got := qp.resultsStatusText(); !strings.HasPrefix(got, "MORE ROWS NOT FETCHED - MAX FETCH ROWS IS 7") {
		t.Errorf("export status = %q, want the truncation notice", got)
	}
}

// While a query runs the status is the live elapsed counter, whichever tab
// is showing — that's the whole point of the elapsed-time ticker waking the loop.
func TestResultsStatusTextWhileExecuting(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.setResult(newTestResult(1, false), false)
	qp.SetResultsMode(ResultsModeText)
	qp.executing = true
	qp.execStart = time.Now()

	if got := qp.resultsStatusText(); !strings.Contains(got, "Executing") {
		t.Errorf("status while executing on the text tab = %q, want the elapsed/Executing counter", got)
	}
}

// The executing status also carries the live row count, so a long query shows
// progress rather than just a ticking clock. An estimated plan scans no rows
// and leaves p.progress nil, where the counter must stay off.
func TestResultsStatusTextExecutingRowCounter(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.executing = true
	qp.execStart = time.Now()

	if got := qp.resultsStatusText(); strings.Contains(got, "rows") {
		t.Errorf("status with no progress counter = %q, want no row count", got)
	}

	prog := &query.Progress{}
	qp.progress = prog
	if got := qp.resultsStatusText(); !strings.Contains(got, "0 rows") {
		t.Errorf("status at the start of a run = %q, want a 0 rows counter", got)
	}
	for range 7 {
		prog.AddRow()
	}
	if got := qp.resultsStatusText(); !strings.Contains(got, "7 rows") {
		t.Errorf("status after 7 scanned rows = %q, want a 7 rows counter", got)
	}
}

// setEstimatedPlan clears p.result; the previous run's row count must not
// be left sitting there describing a plan it has nothing to do with.
func TestResultsStatusTextNotStaleAfterEstimatedPlan(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.setResult(newTestResult(1, false), false)
	stale := qp.resultsStatusText()

	qp.result = nil
	qp.planView = qp.newPlanView()

	got := qp.resultsStatusText()
	if got == stale {
		t.Errorf("status still %q after the result was cleared", got)
	}
	if !strings.Contains(got, "Estimated") {
		t.Errorf("status with a plan but no result = %q, want it to say so", got)
	}
}

// The three non-grid tabs are laid out one row shorter so the status line
// has somewhere to go; the grid keeps the full height and draws its own.
func TestNonGridTabsReserveTheStatusRow(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.setResult(newTestResult(1, false), false)
	qp.SetBounds(0, 0, 80, 24)

	bottom := qp.splitter.SecondRect()
	if qp.tabs.Rects().Footer.H != 0 || qp.results.Bounds().Bottom() != bottom.Bottom() {
		t.Fatal("the grid lost its own status row to a second container footer")
	}
	qp.tabs.SetActiveIndex(qp.messagesTabIndex())
	if qp.tabs.Rects().Footer.H != 1 {
		t.Fatalf("statusRect.H = %d, want 1", qp.tabs.Rects().Footer.H)
	}
	if want := bottom.Bottom() - 1; qp.tabs.Rects().Footer.Y != want {
		t.Errorf("statusRect.Y = %d, want %d — the results area's own bottom row, the same one the grid puts its status on",
			qp.tabs.Rects().Footer.Y, want)
	}
	if qp.tabs.Rects().Footer.X != bottom.X || qp.tabs.Rects().Footer.W != bottom.W {
		t.Errorf("statusRect spans %d..%d, want the full results width %d..%d",
			qp.tabs.Rects().Footer.X, qp.tabs.Rects().Footer.X+qp.tabs.Rects().Footer.W, bottom.X, bottom.X+bottom.W)
	}
}

// Too short to spare a row: no status rather than a status where a line of
// content should be.
func TestNoStatusRowWhenResultsAreaIsTiny(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.setResult(newTestResult(1, false), false)
	qp.tabs.SetActiveIndex(qp.messagesTabIndex())
	qp.SetBounds(0, 0, 80, 3)
	if qp.tabs.Rects().Footer.H != 0 {
		t.Errorf("statusRect = %+v, want the zero rect in a results area with no row to spare", qp.tabs.Rects().Footer)
	}
	if qp.tabs.Rects().Tabs.H != 0 || qp.messages.Bounds().H != qp.splitter.SecondRect().H {
		t.Fatal("tiny results chrome took the Messages content row")
	}
}

// TestClearResultsEmptiesPreviousRun checks the results area is emptied
// before a new execution — the previous run's grid rows, tab bar, messages
// and plan must not sit there looking current while the query runs.
func TestClearResultsEmptiesPreviousRun(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.setResult(newTestResult(1, false), false)
	qp.tabs.SetActiveIndex(0)
	if qp.results.Row(0) == nil {
		t.Fatalf("grid has no rows after setResult, nothing for clearResults to clear")
	}

	qp.clearResults()

	if qp.result != nil {
		t.Errorf("result = %v, want nil", qp.result)
	}
	if qp.planView != nil {
		t.Error("planView is still set, want nil")
	}
	if got := qp.results.Row(0); got != nil {
		t.Errorf("grid row 0 = %v, want nil (grid cleared)", got)
	}
	if got := qp.messages.Text(); got != "" {
		t.Errorf("messages text = %q, want empty", got)
	}
	if qp.messageErrorLines != nil {
		t.Errorf("messageErrorLines = %v, want nil", qp.messageErrorLines)
	}
	if qp.tabCount() != 0 {
		t.Errorf("tabCount() = %d, want 0 (tab bar gone)", qp.tabCount())
	}
}

// Dirty is cached per document version (B10), so it must still answer right
// through typing, undo back to the saved text, and a save — and must not
// re-read the text while the version stands still.
func TestQueryPanelDirtyCachesPerVersion(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.editor.SetText("select 1")
	qp.markSaved()
	if qp.Dirty() {
		t.Fatal("Dirty after markSaved")
	}

	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone))
	if !qp.Dirty() {
		t.Fatal("not Dirty after typing")
	}

	// The cache answers while the version stands still: moving the baseline
	// behind markSaved's back must not change the answer.
	qp.savedText = qp.editor.Text()
	if !qp.Dirty() {
		t.Error("Dirty recomputed at an unchanged version; the cache isn't used")
	}
	qp.savedText = "select 1"

	qp.editor.Undo()
	if qp.Dirty() {
		t.Error("Dirty after undoing back to the saved text")
	}

	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, "y", tcell.ModNone))
	if !qp.Dirty() {
		t.Fatal("not Dirty after typing again")
	}
	qp.markSaved()
	if qp.Dirty() {
		t.Error("Dirty after a save at the same version; markSaved didn't clear the cache")
	}

	// A save in the middle of a word is a stop for Undo: the word typed on after
	// it must not take the saved half back with it.
	qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRune, "z", tcell.ModNone))
	qp.editor.Undo()
	if qp.Dirty() {
		t.Errorf("undo after a save mid-word left %q, want the saved %q", qp.editor.Text(), qp.savedText)
	}
}

// docEquals stands in for Text() == s, so it must agree with it on line
// breaks, multi-byte runes, and a difference in length either way.
func TestDocEqualsMatchesText(t *testing.T) {
	e := editor.NewEditor(nil)
	for _, text := range []string{"", "a", "a\nb", "\n", "héllo\n€ 1\n", "x\n\ny"} {
		e.SetText(text)
		doc := e.Document()
		for _, s := range []string{"", "a", "a\n", "a\nb", "a\nb\n", "\n", "héllo\n€ 1\n", "héllo\n€ 1", "x\n\ny", "x\ny", text} {
			if got, want := docEquals(doc, s), e.Text() == s; got != want {
				t.Errorf("docEquals(%q, %q) = %v, want %v", e.Text(), s, got, want)
			}
		}
	}
}

// goToLineResult is a run whose second batch failed on script line 4: a notice,
// then the error's header and text, both pointing at line 4.
func goToLineResult() *query.Result {
	return &query.Result{Messages: []query.Message{
		{Text: "a"},
		{Text: "Msg 8134, Level 16, State 1, Line 4", IsError: true, Line: 4},
		{Text: "Divide by zero error encountered.", IsError: true, Line: 4},
	}}
}

// Enter on an error's line in Messages moves the editor's caret to the line the
// error names and gives the editor focus; Enter on a notice does neither.
func TestMessagesEnterGoesToTheErrorsLine(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.editor.SetText("print 'a';\nselect 1\nGO\nselect 1/0;\nselect 2")
	qp.setResult(goToLineResult(), false)
	qp.setResultsFocused(true)
	if !qp.onMessagesTab() {
		t.Fatalf("a run with only messages should open on Messages")
	}
	enter := tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone)

	qp.HandleKey(enter) // on "a", a notice
	if row, _ := qp.editor.CursorPos(); row != 0 || !qp.resultsFocused {
		t.Fatalf("Enter on a notice: editor row %d, resultsFocused %v; want 0, true", row, qp.resultsFocused)
	}

	qp.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	qp.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone)) // the error's text line
	if !qp.HandleKey(enter) {
		t.Fatalf("Enter on an error line not handled")
	}
	if row, col := qp.editor.CursorPos(); row != 3 || col != 0 {
		t.Errorf("editor caret = (%d,%d), want (3,0): Line 4", row, col)
	}
	if qp.resultsFocused {
		t.Errorf("focus stayed on Messages, want the editor")
	}
}

// A double-click on an error's header line goes to its line too, and claims the
// click: the word under it is not selected.
func TestMessagesDoubleClickGoesToTheErrorsLine(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.editor.SetText("print 'a';\nselect 1\nGO\nselect 1/0;\nselect 2")
	qp.setResult(goToLineResult(), false)
	r := qp.messages.Bounds()
	x, y := r.X+r.W/2, r.Y+1 // the header line
	for range 2 {
		qp.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
		qp.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	}
	if row, _ := qp.editor.CursorPos(); row != 3 {
		t.Errorf("editor row = %d after double-clicking the error, want 3", row)
	}
	if qp.resultsFocused {
		t.Errorf("focus stayed on Messages, want the editor")
	}
	if qp.messages.HasSelection() {
		t.Errorf("the double-click also selected a word in Messages")
	}
}

// What Execute runs starts on the selection's top line, whichever way the
// selection was made, so error lines count from there (query.WithLineOffset).
func TestScriptToRunStartsOnTheSelectionsLine(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.SetBounds(0, 0, 80, 24)
	qp.editor.SetText("select 1\nselect 2\nselect 3\nselect 4")
	if text, first := qp.scriptToRun(); first != 0 || text != qp.editor.Text() {
		t.Fatalf("no selection: scriptToRun = %q, %d; want the whole text, 0", text, first)
	}
	down := tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone)
	shiftUp := tcell.NewEventKey(tcell.KeyUp, "", tcell.ModShift)
	qp.editor.HandleKey(down)
	qp.editor.HandleKey(down)
	qp.editor.HandleKey(down)    // row 3
	qp.editor.HandleKey(shiftUp) // select upwards to row 2
	if text, first := qp.scriptToRun(); first != 2 || text != "select 3\n" {
		t.Errorf("backward selection: scriptToRun = %q, %d; want %q, 2", text, first, "select 3\n")
	}
}

// Running a column selection reads it without copying it: a column copied before
// the run must still paste as a column, not as plain lines.
func TestRunningAColumnSelectionKeepsAColumnCopy(t *testing.T) {
	for name, run := range map[string]func(*QueryPanel){
		"execute or estimated plan": func(qp *QueryPanel) { qp.scriptToRun() },
		"execute selection":         (*QueryPanel).ExecuteSelection,
	} {
		t.Run(name, func(t *testing.T) {
			qp := NewQueryPanel(newTestApp(), "Query 1")
			qp.SetBounds(0, 0, 80, 24)
			qp.editor.SetText("ab\ncd")
			block := tcell.ModAlt | tcell.ModShift
			selectColumn := func() {
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyDown, "", block))
				qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", block))
			}
			selectColumn()
			clip := qp.editor.SelectedText()
			if clip != "a\nc" {
				t.Fatalf("setup: column copy %q", clip)
			}
			qp.editor.GoToLine(0)
			qp.editor.HandleKey(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModNone))
			selectColumn()
			if !qp.editor.HasBlockSelection() {
				t.Fatal("setup: no second column selected")
			}
			run(qp)
			qp.editor.GoToLine(0)
			qp.editor.Paste(clip)
			if got := qp.editor.Text(); got != "aab\nccd" {
				t.Errorf("Text() = %q, want the first column pasted as a column", got)
			}
		})
	}
}

// The editor holds LF whatever the file had; what Execute sends carries the
// opened file's own line ending back (forServer), so a literal spanning lines
// stores CRLF from a CRLF file, as SSMS and `query run` send it. A panel with
// no file sends LF.
func TestScriptToRunKeepsTheFilesLineEnding(t *testing.T) {
	for _, tt := range []struct{ name, file, want string }{
		{"crlf", "select 'a\r\nb'\r\nGO\r\n", "select 'a\r\nb'\r\nGO\r\n"},
		{"cr", "select 'a\rb'\r", "select 'a\rb'\r"},
		{"lf", "select 'a\nb'\n", "select 'a\nb'\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := newTestApp()
			installDialog(a, dialogs.NewFileDialog())
			path := filepath.Join(t.TempDir(), "q.sql")
			if err := os.WriteFile(path, []byte(tt.file), 0o644); err != nil {
				t.Fatal(err)
			}
			a.openQueryFile()
			a.fileDialog().OnChoose(path)
			qp := a.activeQueryPanel()
			if qp == nil {
				t.Fatal("no query panel opened")
			}
			if text, _ := qp.scriptToRun(); text != tt.want {
				t.Errorf("scriptToRun = %q, want %q", text, tt.want)
			}
			qp.SetBounds(0, 0, 80, 24)
			qp.editor.SelectAll()
			if text, _ := qp.scriptToRun(); text != tt.want {
				t.Errorf("selection: scriptToRun = %q, want %q", text, tt.want)
			}
		})
	}
	qp := NewQueryPanel(newTestApp(), "Query 1")
	qp.editor.SetText("select 'a\nb'")
	if text, _ := qp.scriptToRun(); text != "select 'a\nb'" {
		t.Errorf("no file: scriptToRun = %q, want LF", text)
	}
}

// Results To File streams to a temp file and replaces the destination only on
// Close: a failed or stopped run (Abort) must leave an existing file untouched.
func TestCSVSinkAbortKeepsAnExistingFileAndCloseReplacesIt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "results.csv")
	if err := os.WriteFile(path, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	write := func() *csvSink {
		sink, err := newCSVSink(path, false)
		if err != nil {
			t.Fatalf("newCSVSink: %v", err)
		}
		sink.BeginSet([]string{"a"})
		sink.Row([]string{"1"}, nil)
		sink.EndSet(1)
		return sink
	}

	write().Abort()
	if got, _ := os.ReadFile(path); string(got) != "old\n" {
		t.Fatalf("after Abort file = %q, want it unchanged", got)
	}

	if err := write().Close(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "a\n1\n" {
		t.Errorf("after Close file = %q, want the new rows", got)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Errorf("directory holds %d entries, want only results.csv", len(ents))
	}
}

// finish decides commit versus abort for a Results To File run: a stopped or
// failed run keeps the old file and reports it kept; a clean one replaces it.
func TestCSVSinkFinishKeepsTheFileOnStopOrError(t *testing.T) {
	cases := []struct {
		name      string
		cancelled bool
		res       *query.Result
		wantKept  bool
		want      string
	}{
		{"clean run replaces", false, &query.Result{}, false, "a\n1\n"},
		{"stopped run keeps", true, &query.Result{}, true, "old\n"},
		{"batch error keeps", false, &query.Result{Messages: query.ErrorMessages(errors.New("boom"))}, true, "old\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "results.csv")
			if err := os.WriteFile(path, []byte("old\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			sink, err := newCSVSink(path, false)
			if err != nil {
				t.Fatal(err)
			}
			sink.BeginSet([]string{"a"})
			sink.Row([]string{"1"}, nil)
			sink.EndSet(1)
			kept, err := sink.finish(tc.cancelled, tc.res)
			if err != nil || kept != tc.wantKept {
				t.Fatalf("finish = %v, %v; want kept=%v, nil", kept, err, tc.wantKept)
			}
			if got, _ := os.ReadFile(path); string(got) != tc.want {
				t.Errorf("file = %q, want %q", got, tc.want)
			}
		})
	}
}

// Results To File and the command line's --out-file .csv (query run, data
// export) write the same bytes for the same rows (docs/cli.md § csv and tsv):
// both are export.RecordWriter, and this pins that neither side adds
// anything of its own — a header option, a BOM, a line ending.
func TestCSVSinkMatchesCommandLineOutFile(t *testing.T) {
	type row struct {
		cells  []string
		isNull []bool
	}
	sets := []struct {
		cols []string
		rows []row
	}{
		{[]string{"id", "name", "note"}, []row{
			{[]string{"1", "NULL", ""}, []bool{false, true, false}},
			{[]string{"2", "NULL", "a,\"b\"\r\nc"}, []bool{false, false, false}},
			{[]string{"3", "żółw 🐢", " lead"}, nil},
		}},
		{[]string{"only"}, []row{
			{[]string{"NULL"}, []bool{true}},
			{[]string{""}, []bool{false}},
			{[]string{"x"}, []bool{false}},
		}},
		{[]string{"empty"}, nil},
	}
	dir := t.TempDir()
	tuiPath, cliPath := filepath.Join(dir, "tui.csv"), filepath.Join(dir, "cli.csv")

	ts, err := newCSVSink(tuiPath, false)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := output.NewSink(io.Discard, output.Options{Format: output.FormatJSON, OutFile: cliPath})
	if err != nil {
		t.Fatal(err)
	}
	for _, set := range sets {
		ts.BeginSet(set.cols)
		cs.BeginTypedSet(set.cols, nil, nil)
		for _, r := range set.rows {
			ts.Row(r.cells, r.isNull)
			cs.Row(r.cells, r.isNull)
		}
		ts.EndSet(len(set.rows))
		cs.EndSet(len(set.rows))
	}
	if err := ts.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cs.Finish(&output.Result{}, false); err != nil {
		t.Fatal(err)
	}
	tuiData, _ := os.ReadFile(tuiPath)
	cliData, _ := os.ReadFile(cliPath)
	if len(tuiData) == 0 || string(tuiData) != string(cliData) {
		t.Errorf("Results To File %q\n--out-file      %q", tuiData, cliData)
	}
}

// The query panel's editors sit against the panel frame's side (and the SQL
// editor above the results bar or the frame's bottom): a │ or ─ scrollbar
// track there drew a second line beside the border (docs/ui-rules.md §
// Panels). The results views keep a ─ track, since the status row is below.
func TestQueryPanelEditorsShadeTracksAgainstTheFrame(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	text := strings.Repeat("wide ", 20) + strings.Repeat("\nx", 30)
	for _, tc := range []struct {
		name           string
		ed             *editor.Editor
		vTrack, hTrack string
	}{
		{"editor", qp.editor, "░", "░"},
		{"messages", qp.messages, "░", "─"},
		{"resultsText", qp.resultsText, "░", "─"},
	} {
		const w, h = 30, 8
		tc.ed.SetBounds(0, 0, w, h)
		tc.ed.SetText(text)
		b := core.NewBuffer(w, h)
		tc.ed.Draw(b)
		if got, _, _ := b.Get(w-1, h-2); got != tc.vTrack {
			t.Errorf("%s: vertical track = %q, want %q", tc.name, got, tc.vTrack)
		}
		if got, _, _ := b.Get(w-2, h-1); got != tc.hTrack {
			t.Errorf("%s: horizontal track = %q, want %q", tc.name, got, tc.hTrack)
		}
	}
}

// The results grid's last row is the frame's bottom border's neighbour: its
// horizontal scrollbar drew a ─ track directly above that border.
func TestResultsGridHorizontalTrackIsShadedAboveTheFrame(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	var cols, row []string
	for i := range 12 {
		cols = append(cols, fmt.Sprintf("Column%02d", i))
		row = append(row, "value")
	}
	const w, h = 40, 6
	qp.results.SetBounds(0, 0, w, h)
	qp.results.SetData(cols, [][]string{row})
	b := core.NewBuffer(w, h)
	qp.results.Draw(b)
	// The track runs left from the status text; its thumb starts at the left.
	line := b.Row(h - 1)
	if !strings.Contains(line, "░") || strings.Contains(line, "─") {
		t.Errorf("results status row %q: want a ░ track, no ─", line)
	}
}

// F5, Ctrl+Enter and Ctrl+R are the panel's even with suggestions showing: the
// editor has no use for them, and Ctrl+Enter there would type a line break.
func TestQueryPanelRunKeysPassTheCompletionPopup(t *testing.T) {
	for name, ev := range map[string]*tcell.EventKey{
		"F5":               tcell.NewEventKey(tcell.KeyF5, "", tcell.ModNone),
		"Ctrl+R":           tcell.NewEventKey(tcell.KeyCtrlR, "", tcell.ModCtrl),
		"Ctrl+Enter":       tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModCtrl),
		"Ctrl+Enter (VTE)": tcell.NewEventKey(tcell.KeyCtrlJ, "", tcell.ModCtrl),
	} {
		qp := NewQueryPanel(newTestApp(), "Query 1")
		qp.SetBounds(0, 0, 80, 24)
		qp.editor.SetCompletionProvider(func(editor.CompletionRequest) ([]editor.CompletionItem, int) {
			return []editor.CompletionItem{{Text: "select", Label: "select"}}, 0
		})
		qp.HandleKey(tcell.NewEventKey(tcell.KeyRune, "s", tcell.ModNone))
		if !qp.editor.OverlayActive() {
			t.Fatalf("%s: completion popup did not open", name)
		}
		if !qp.HandleKey(ev) {
			t.Errorf("%s not handled with the popup open", name)
		}
		if qp.editor.OverlayActive() {
			t.Errorf("%s left the popup open", name)
		}
		if got := qp.editor.Text(); got != "s" {
			t.Errorf("%s changed the text to %q", name, got)
		}
		if core.IsCtrlEnter(ev) && qp.editor.SelectedText() != "s" {
			t.Errorf("%s selected %q, want the statement", name, qp.editor.SelectedText())
		}
	}
}

// Classic's Messages pane is plain text, as SSMS's is: no line-number gutter.
// Default keeps its gutter.
func TestMessagesGutterFollowsPalette(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	for _, p := range []theme.Palette{theme.Default, theme.Classic} {
		theme.SetPalette(p)
		a, screen := newStatusTestApp(t, 120, 30)
		qp := NewQueryPanel(a, "Query")
		a.panels.SetActiveIndex(a.panels.AddPanel(qp))
		qp.setEstimatedPlan(&query.Result{Messages: []query.Message{{Text: "Commands completed successfully."}}}, false)
		a.draw()
		if !qp.onMessagesTab() {
			t.Fatal("fixture did not select Messages")
		}
		x, _, ok := screen.Find("Commands completed")
		if !ok {
			t.Fatal("message not drawn")
		}
		if indented := x > qp.messages.Bounds().X; indented == p.HideOutputLineNumbers {
			t.Errorf("HideOutputLineNumbers=%v: message at x=%d, pane at x=%d", p.HideOutputLineNumbers, x, qp.messages.Bounds().X)
		}
	}
}

// A theme switch reaches the Messages pane of a query already open, before the
// next draw.
func TestThemeSwitchUpdatesOpenMessagesGutter(t *testing.T) {
	saved := *theme.Active()
	t.Cleanup(func() { theme.SetPalette(saved) })
	theme.SetPalette(theme.Default)
	a, screen := newStatusTestApp(t, 120, 30)
	qp := NewQueryPanel(a, "Query")
	a.panels.SetActiveIndex(a.panels.AddPanel(qp))
	qp.setEstimatedPlan(&query.Result{Messages: []query.Message{{Text: "Commands completed successfully."}}}, false)
	for _, tc := range []struct {
		theme  config.ColorTheme
		gutter bool
	}{{config.ThemeClassic, false}, {config.ThemeDark, true}} {
		a.setColorTheme(tc.theme)
		a.draw()
		x, _, ok := screen.Find("Commands completed")
		if !ok {
			t.Fatal("message not drawn")
		}
		if got := x > qp.messages.Bounds().X; got != tc.gutter {
			t.Errorf("theme %v: gutter = %v, want %v", tc.theme, got, tc.gutter)
		}
	}
}

// The editor ends a line at a lone CR and a CRLF too: split at LF alone, the
// error colour and go-to-line maps fell behind the text after PRINT
// 'a'+CHAR(13)+'b'.
func TestMessageLineMapsFollowEveryLineEnding(t *testing.T) {
	qp := NewQueryPanel(newTestApp(), "Query 1")
	qp.setMessages([]query.Message{
		{Text: "a\rb\r\nc\nd"},
		{Text: "boom", IsError: true, Line: 7},
	})
	if got, want := qp.messages.Text(), "a\nb\nc\nd\nboom"; got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
	if got, want := qp.messageErrorLines, []bool{false, false, false, false, true}; !slices.Equal(got, want) {
		t.Errorf("messageErrorLines = %v, want %v", got, want)
	}
	if got, want := qp.messageLines, []int{0, 0, 0, 0, 7}; !slices.Equal(got, want) {
		t.Errorf("messageLines = %v, want %v", got, want)
	}
}
