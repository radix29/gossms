package planview

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/tuikittest"
)

func TestFindCommandShowsAndTogglesExpandedState(t *testing.T) {
	for _, tab := range []Tab{TabPlan, TabTree} {
		for _, width := range []int{140, 40} {
			t.Run(fmt.Sprintf("%s/%d", tabLabels[tab], width), func(t *testing.T) {
				v := newTreeTabView(t)
				v.setActiveTab(tab)
				v.SetBounds(0, 0, width, 24)
				selected := v.selectedID
				command := func(open bool, activate bool) {
					t.Helper()
					mark := "[+]"
					if open {
						mark = "[-]"
					}
					label := "Find Operators " + mark
					s := tuikittest.NewScreen(width, 24)
					v.Draw(s)
					line := s.Row(v.tabs.Rects().Tools.Y)
					if !strings.Contains(line, label) && !strings.Contains(line, "Find "+mark) {
						t.Fatalf("Find's visible state is missing from %q", line)
					}
					if !activate {
						return
					}
					for _, cell := range v.commandTools().Cells {
						if cell.Label == label && cell.Rect.W > 0 {
							v.HandleMouse(tcell.NewEventMouse(cell.Rect.X, cell.Rect.Y, tcell.Button1, 0))
							v.HandleMouse(tcell.NewEventMouse(cell.Rect.X, cell.Rect.Y, tcell.ButtonNone, 0))
							return
						}
					}
					t.Fatalf("Find command %q is unreachable", label)
				}
				command(false, true)
				if !v.searchSt.active || v.findRect.H != 1 || focusOf(v) != "find" {
					t.Fatal("Find [+] did not open and focus the search field")
				}
				v.Paste("doctors")
				if len(v.searchSt.matches) == 0 {
					t.Fatal("fixture did not populate search matches")
				}
				command(true, true)
				if v.searchSt.active || v.findRect.H != 0 || v.find.Value() != "" ||
					len(v.searchSt.matches) != 0 || v.selectedID != selected {
					t.Fatal("Find [-] did not close and clear search without changing selection")
				}
				command(false, true)
				v.HandleKey(namedKey(tcell.KeyEscape))
				command(false, false)
			})
		}
	}
}

func TestFindInlineNavigation(t *testing.T) {
	for _, tab := range []Tab{TabPlan, TabTree} {
		t.Run(tabLabels[tab], func(t *testing.T) {
			v := newTreeTabView(t)
			v.setActiveTab(tab)
			v.openFind()
			initial := v.selectedID
			tools := v.findTools()
			for i, cell := range tools.Cells {
				if !cell.Disabled || cell.Rect.W == 0 {
					t.Fatal("empty Find must show disabled navigation buttons")
				}
				tools.RunCell(i)
			}
			if v.selectedID != initial || v.searchSt.idx != -1 {
				t.Fatal("disabled navigation changed the operator")
			}
			v.Paste("index")
			if len(v.searchSt.matches) < 2 {
				t.Fatal("fixture needs multiple matching operators")
			}
			tools = v.findTools()
			for _, cell := range tools.Cells {
				if cell.Disabled || !v.findRect.Contains(cell.Rect.X, cell.Rect.Y) {
					t.Fatal("matching Find did not enable its inline buttons")
				}
			}
			tools.RunCell(0)
			if v.searchSt.idx != len(v.searchSt.matches)-1 {
				t.Fatal("initial Previous did not select the last match")
			}
			next := tools.Cells[1].Rect
			for _, buttons := range []tcell.ButtonMask{tcell.Button1, tcell.ButtonNone} {
				v.HandleMouse(tcell.NewEventMouse(next.X+1, next.Y, buttons, 0))
			}
			if v.searchSt.idx != 0 || v.selectedID != v.searchSt.matches[0] {
				t.Fatal("inline Next did not select the first matching operator")
			}
			prev := v.findTools().Cells[0].Rect
			for _, buttons := range []tcell.ButtonMask{tcell.Button1, tcell.ButtonNone} {
				v.HandleMouse(tcell.NewEventMouse(prev.X+1, prev.Y, buttons, 0))
			}
			last := len(v.searchSt.matches) - 1
			if v.searchSt.idx != last || v.selectedID != v.searchSt.matches[last] {
				t.Fatal("inline Previous did not wrap to the last matching operator")
			}
			stale := tools.Cells[1].Action
			v.SetPlan(loadTestPlan(t))
			initial = v.selectedID
			stale()
			if v.selectedID != initial || len(v.searchSt.matches) != 0 || v.searchSt.active {
				t.Fatal("retired Find navigation affected the replacement plan")
			}
		})
	}
}

// A plan can be replaced between a frame and the press on it. The press names
// the command painted under the pointer, for the plan it was painted for: on the
// replacement it does nothing until that is drawn too.
func TestToolPressIsForThePlanItWasPaintedFor(t *testing.T) {
	press := func(v *PlanView, r core.Rect) {
		for _, buttons := range []tcell.ButtonMask{tcell.Button1, tcell.ButtonNone} {
			v.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, buttons, 0))
		}
	}
	cell := func(v *PlanView, label string) core.Rect {
		t.Helper()
		for _, c := range v.commandTools().Cells {
			if c.Label == label && !c.Rect.IsZero() {
				return c.Rect
			}
		}
		t.Fatalf("no %q cell on the row", label)
		return core.Rect{}
	}
	for _, label := range []string{propertiesCommand, findCommand, openSourceCommand} {
		t.Run(label, func(t *testing.T) {
			v := New()
			opened := 0
			v.OnExpand = func() { opened++ }
			v.SetBounds(0, 0, 140, 30)
			v.SetPlan(loadTestPlan(t))
			v.setPropertiesShown(false)
			s := tuikittest.NewScreen(140, 30)
			acted := func() bool { return v.propertiesShown || v.searchSt.active || opened > 0 }
			v.Draw(s)
			r := cell(v, label)
			v.SetPlan(loadTestPlan(t))
			press(v, r)
			if acted() {
				t.Fatal("a press on the old plan's cell acted on the replacement")
			}
			v.Draw(s)
			press(v, cell(v, label))
			if !acted() {
				t.Fatal("the drawn cell does nothing")
			}
		})
	}
}

// The statement arrows are relative, so two quick clicks between frames both
// count.
func TestStatementArrowsTakeTwoPressesPerFrame(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 80, 24)
	plan := loadTestPlan(t)
	plan.Statements = append(plan.Statements, plan.Statements[0], plan.Statements[0])
	v.SetPlan(plan)
	v.Draw(tuikittest.NewScreen(80, 24))
	row, _ := v.statementTools()
	r := row.Cells[1].Rect
	for range 2 {
		v.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.Button1, 0))
		v.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.ButtonNone, 0))
	}
	if v.stmtIdx != 2 {
		t.Errorf("statement %d after two clicks, want 2", v.stmtIdx)
	}
}

func TestFindTabPreservesOuterChords(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  tcell.Key
		mod  tcell.ModMask
		exit bool
	}{
		{"tab", tcell.KeyTab, 0, true},
		{"backtab", tcell.KeyBacktab, 0, true},
		{"advanced shift-tab", tcell.KeyTab, tcell.ModShift, true},
		{"ctrl-tab", tcell.KeyTab, tcell.ModCtrl, false},
		{"alt-tab", tcell.KeyTab, tcell.ModAlt, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := newTreeTabView(t)
			v.openFind()
			v.Draw(tuikittest.NewScreen(v.rect.W, v.rect.H))
			if focusOf(v) != "find" || v.findRect.H <= 0 {
				t.Fatal("setup: visible Find must own focus")
			}
			ev := tcell.NewEventKeyEx(tc.key, "", tc.mod, true, 0, 1)
			if got := v.HandleKey(ev); got != tc.exit {
				t.Errorf("HandleKey consumed=%v, want %v", got, tc.exit)
			}
			want := "find"
			if tc.exit {
				want = "surface"
			}
			if focusOf(v) != want {
				t.Fatalf("focus=%v, want %v", focusOf(v), want)
			}
		})
	}
}

// The Find row's parts stay inside it at every width, and the tools never
// squeeze the box below two columns: at one, its end caret hid every typed
// character, and the tools ended a column past the row (widths 11-22).
func TestFindRowFitsItsPartsAtEveryWidth(t *testing.T) {
	v := newTreeTabView(t)
	v.openFind()
	typeString(v, "seek")
	for w := 10; w <= 140; w++ {
		v.SetBounds(0, 0, w, 24)
		row, field, tools := v.findRect, v.find.Bounds(), v.findToolsRect
		if row.W < 10 {
			continue
		}
		if field.X < row.X || field.Right() > row.Right() {
			t.Errorf("width %d: field %+v outside row %+v", w, field, row)
		}
		if tools.W > 0 {
			if tools.X <= field.Right() || tools.Right() > row.Right() {
				t.Errorf("width %d: tools %+v overlap the field %+v or leave row %+v", w, tools, field, row)
			}
			if v.find.Width() < findMinBox {
				t.Errorf("width %d: box = %d columns beside the tools, want >= %d", w, v.find.Width(), findMinBox)
			}
		}
	}
}

// typeString feeds each rune of s through HandleKey, as if typed.
func typeString(v *PlanView, s string) {
	for _, r := range s {
		v.HandleKey(keyRune(r))
	}
}

func TestSearch_FindsAndJumpsToMatch(t *testing.T) {
	v := newTreeTabView(t)
	v.openFind()
	if !v.searchSt.active {
		t.Fatal("Find command did not open the native field")
	}
	typeString(v, "specialization")
	if v.selectedID != v.currentStatement().Root.ID {
		t.Fatal("editing Find moved selection before committing")
	}
	if !v.HandleKey(namedKey(tcell.KeyEnter)) {
		t.Fatal("HandleKey(Enter) returned false")
	}
	if focusOf(v) != "surface" || !v.searchSt.active {
		t.Error("confirming Find must retain the field and return to the surface")
	}
	if len(v.searchSt.matches) == 0 {
		t.Fatal("no matches found for \"specialization\", want at least one (Object.Table Specializations)")
	}
	n := v.selectedNode()
	if n == nil || n.Object.Table != "Specializations" {
		t.Errorf("selected node = %+v, want the Specializations operator", n)
	}
}

func TestSearch_NoMatchesReportsStatus(t *testing.T) {
	v := newTreeTabView(t)
	var status string
	v.OnStatus = func(msg string) { status = msg }
	v.openFind()
	typeString(v, "nonexistentoperator")
	v.HandleKey(namedKey(tcell.KeyEnter))
	if len(v.searchSt.matches) != 0 {
		t.Fatalf("matches = %v, want none", v.searchSt.matches)
	}
	if status == "" {
		t.Error("OnStatus was never called to report no matches")
	}
}

func TestSearch_EscapeCancelsWithoutMovingSelection(t *testing.T) {
	v := newTreeTabView(t)
	start := v.selectedID
	v.openFind()
	typeString(v, "doctors")
	if !v.HandleKey(namedKey(tcell.KeyEscape)) {
		t.Fatal("HandleKey(Escape) returned false while searching")
	}
	if v.searchSt.active {
		t.Error("searchSt.active = true after Escape, want false")
	}
	if v.selectedID != start {
		t.Errorf("selectedID changed to %d after cancelling search, want unchanged %d", v.selectedID, start)
	}
}

func TestSearch_DigitDuringSearchDoesNotSwitchTabs(t *testing.T) {
	v := newTreeTabView(t)
	v.openFind()
	typeString(v, "123[]/nNwmpcrot")
	if v.activeTab() != TabTree {
		t.Errorf("activeTab = %v after typing '1' during search, want it to stay TabTree", v.activeTab())
	}
	if v.find.Value() != "123[]/nNwmpcrot" {
		t.Errorf("Find did not preserve command characters as text: %q", v.find.Value())
	}
}

func TestSearch_NextPreviousCycle(t *testing.T) {
	v := newTreeTabView(t)
	v.openFind()
	typeString(v, "clustered index seek") // matches 4 leaf operators in the fixture
	v.HandleKey(namedKey(tcell.KeyEnter))
	if len(v.searchSt.matches) < 2 {
		t.Fatalf("matches = %v, want at least 2 to test cycling", v.searchSt.matches)
	}
	first := v.selectedID
	v.jumpToMatch(1)
	if v.selectedID == first {
		t.Error("Next Match did not advance selection")
	}
	v.jumpToMatch(-1)
	if v.selectedID != first {
		t.Errorf("Previous Match selected %d, want back to %d", v.selectedID, first)
	}
}

func TestJumpToWarning_MovesToWarnedOperator(t *testing.T) {
	v := newTreeTabView(t)
	// Force a warning onto a specific node so the test doesn't depend on
	// the fixture happening to carry one.
	target := v.currentStatement().Nodes()[5]
	target.Warnings = []string{"Test Warning"}
	v.jumpToWarning(1)
	if v.selectedID != target.ID {
		t.Errorf("Next Warning selected %d, want %d (the only warned operator)", v.selectedID, target.ID)
	}

}

func TestSearchNativeClipboardAndReadonlyOperatorSurface(t *testing.T) {
	v := newTreeTabView(t)
	v.openFind()
	v.Paste("specialization")
	if v.find.Value() != "specialization" || len(v.searchSt.matches) == 0 {
		t.Fatal("native paste did not update Find results")
	}
	v.SelectAll()
	if !v.CanCut() || v.SelectedText() != "specialization" || v.Cut() != "specialization" {
		t.Fatal("Find did not own standard selection and cut")
	}
	if v.find.Value() != "" || len(v.searchSt.matches) != 0 {
		t.Fatal("cut left stale query or matches")
	}
	v.Paste("doctors")
	v.HandleKey(namedKey(tcell.KeyEnter))
	before := v.SelectedText()
	if v.CanCut() || v.CanPaste() || v.Cut() != "" {
		t.Fatal("operator surface must remain read-only")
	}
	v.Paste("must not edit plan")
	if v.SelectedText() != before {
		t.Fatal("paste changed read-only operator data")
	}
	v.HandleKey(namedKey(tcell.KeyEscape))
	if v.find.Value() != "" || len(v.searchSt.matches) != 0 || v.findRect.H != 0 {
		t.Fatal("Escape did not clear and close Find")
	}
}

func TestRetiredEstimateToggleDoesNotChangeRows(t *testing.T) {
	v := newTreeTabView(t)
	n := v.currentStatement().Nodes()[0]
	if n.Runtime == nil {
		t.Fatal("fixture's first node has no Runtime — test assumption broken")
	}
	before := v.tileRowsText(n)
	if v.HandleKey(keyRune('p')) {
		t.Fatal("retired estimate alias was handled")
	}
	after := v.tileRowsText(n)
	if before != after {
		t.Errorf("readonly row caption changed: %q -> %q", before, after)
	}
}

// TestSearch_BackspaceRemovesWholeCharacter pins E3: Backspace used to cut
// one byte, leaving half of a multi-byte character in the query.
func TestSearch_BackspaceRemovesWholeCharacter(t *testing.T) {
	v := newTreeTabView(t)
	v.openFind()
	typeString(v, "xé")
	v.HandleKey(namedKey(tcell.KeyBackspace2))
	if v.find.Value() != "x" || !utf8.ValidString(v.find.Value()) {
		t.Errorf("query after Backspace = %q, want \"x\"", v.find.Value())
	}
	v.HandleKey(namedKey(tcell.KeyBackspace2))
	if v.find.Value() != "" {
		t.Errorf("query after second Backspace = %q, want empty", v.find.Value())
	}
}
