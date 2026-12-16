package planview

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/tuikittest"
)

func TestDetailLines_AlignedAndCurated(t *testing.T) {
	v := newTreeTabView(t)
	lines := detailLines(v.selectedNode(), v.currentStatement(), nil)
	if len(lines) == 0 {
		t.Fatal("detailLines returned nothing for the selected root")
	}

	col := strings.Index(lines[0], " : ")
	if col < 0 {
		t.Fatalf("line %q has no \" : \" separator", lines[0])
	}
	for _, l := range lines {
		if i := strings.Index(l, " : "); i != col {
			t.Errorf("line %q separator at column %d, want %d (labels must line up)", l, i, col)
		}
	}

	joined := strings.Join(lines, "\n")
	for _, want := range []string{"Physical Operator", "Estimated Rows", "Warnings"} {
		if !strings.Contains(joined, want) {
			t.Errorf("detailLines missing expected label %q; got:\n%s", want, joined)
		}
	}
}

// TestDetailKVs_IncludesCostPercent checks Cost % — folded in from the
// Plan tab's now-removed Operator Summary table — appears in the shared
// Properties field list for both tabs.
func TestDetailKVs_IncludesCostPercent(t *testing.T) {
	v := newTreeTabView(t)
	lines := detailLines(v.selectedNode(), v.currentStatement(), nil)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "Cost %") {
		t.Errorf("detailLines missing \"Cost %%\"; got:\n%s", joined)
	}
}

func TestDetailLines_NilNode(t *testing.T) {
	if lines := detailLines(nil, nil, nil); lines != nil {
		t.Errorf("detailLines(nil, nil, nil) = %v, want nil", lines)
	}
}

func focusDetailRow(t *testing.T, v *PlanView, label string) *propsheet.StaticRow {
	t.Helper()
	v.detailsFocused = true
	v.syncFocus()
	for ok := v.details.FocusFirst(); ok; ok = v.details.FocusNext() {
		if row := v.details.FocusedRow().(*propsheet.StaticRow); row.Label() == label {
			return row
		}
	}
	t.Fatalf("missing operator property %q", label)
	return nil
}

func TestOperatorDetailsFormSelectionAndCopy(t *testing.T) {
	for _, tab := range []Tab{TabTree, TabPlan} {
		t.Run(tabLabels[tab], func(t *testing.T) {
			v := newTreeTabView(t)
			v.setActiveTab(tab)
			v.SetActive(true)
			s := tuikittest.NewScreen(120, 40)
			v.Draw(s)
			var id, x, y int
			if tab == TabTree {
				id = v.treeSt.rows[1].node.ID
				x, y = v.treePaneRect.X+2, v.treePaneRect.Y+1
			} else {
				ids, pts := visibleTiles(v)
				found := false
				for i, candidate := range ids {
					if candidate != v.selectedID {
						id, x, y, found = candidate, pts[i][0], pts[i][1], true
						break
					}
				}
				if !found {
					t.Fatal("fixture has no visible non-selected operator")
				}
			}
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
			v.Draw(s)
			if v.selectedID != id {
				t.Fatal("operator click did not change selection")
			}
			r := v.details.Bounds()
			row := v.details.Rows()[0].(*propsheet.StaticRow)
			if row.Value() != v.selectedNode().PhysicalOp || !strings.Contains(rectText(s, r), row.Value()) {
				t.Fatal("operator selection did not bind and draw its StaticRows")
			}
			if got := s.RuneAt(r.X+18, r.Y); got != []rune(row.Value())[0] {
				t.Fatalf("auto-sized value starts with %q, want %q", got, row.Value())
			}
			if v.SelectedText() != formatDetailsText(v.selectedNode(), v.currentStatement(), nil) {
				t.Fatal("operator copy changed")
			}
			v.HandleMouse(tcell.NewEventMouse(r.X+18, r.Y, tcell.Button1, 0))
			v.HandleMouse(tcell.NewEventMouse(r.X+18, r.Y, tcell.ButtonNone, 0))
			if !v.details.Focused() || v.OverlayActive() || v.SelectedText() != row.Value() {
				t.Fatal("standard StaticRow click/focus/copy was not used")
			}
			v.HandleKey(namedKey(tcell.KeyDown))
			if v.selectedID != id || v.details.FocusedRow() == row {
				t.Fatal("Form navigation changed the operator instead of its focused row")
			}
		})
	}
}

func TestOperatorFormKeyboardTraversal(t *testing.T) {
	v := newSummaryTabView(t)
	v.SetActive(true)
	id := v.selectedID
	rows := v.details.Rows()
	for _, field := range rows {
		if !v.HandleKey(namedKey(tcell.KeyTab)) || !v.details.Focused() || v.bottomFocused ||
			v.details.FocusedRow() != field || v.SelectedText() != field.(*propsheet.StaticRow).Value() ||
			v.selectedID != id {
			t.Fatal("Tab did not traverse the operator's property rows")
		}
	}
	if !v.HandleKey(namedKey(tcell.KeyTab)) || !v.bottomFocused || v.details.Focused() {
		t.Fatal("Tab after the last property did not reach Summary")
	}
	v.HandleKey(namedKey(tcell.KeyTab))
	if v.bottomFocused {
		t.Fatal("Tab did not return from Summary to the tree")
	}
	for i := len(rows) - 1; i >= 0; i-- {
		if !v.HandleKey(namedKey(tcell.KeyBacktab)) || !v.details.Focused() ||
			v.details.FocusedRow() != rows[i] || v.SelectedText() != rows[i].(*propsheet.StaticRow).Value() ||
			v.selectedID != id {
			t.Fatal("Shift+Tab did not traverse the property rows backwards")
		}
	}
	if v.HandleKey(namedKey(tcell.KeyBacktab)) || v.details.Focused() || v.bottomFocused {
		t.Fatal("Shift+Tab before the first property did not leave PlanView")
	}
}

func TestDetailsPane_WheelScrolls(t *testing.T) {
	for _, tab := range []Tab{TabTree, TabPlan} {
		t.Run(tabLabels[tab], func(t *testing.T) {
			v := newTreeTabView(t)
			v.setActiveTab(tab)
			v.SetBounds(0, 0, 120, 10)
			s := tuikittest.NewScreen(120, 10)
			v.Draw(s)
			r := v.details.Bounds()
			before := rectText(s, r)
			if !strings.Contains(before, "Physical Operator") {
				t.Fatal("initial Form row is not visible")
			}
			v.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.WheelDown, 0))
			v.Draw(s)
			if after := rectText(s, r); after == before || strings.Contains(after, "Physical Operator") {
				t.Fatal("wheel did not scroll the Form's visible rows")
			}
			v.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.WheelUp, 0))
			v.Draw(s)
			if rectText(s, r) != before {
				t.Fatal("wheel up did not restore the first rows")
			}
		})
	}
}

func TestOperatorDetailsDefaultTooltip(t *testing.T) {
	for _, tab := range []Tab{TabTree, TabPlan} {
		t.Run(tabLabels[tab], func(t *testing.T) {
			v := newTreeTabView(t)
			v.selectedNode().Predicate = strings.Repeat("long value ", 18) + "PREVIEW_END"
			v.rebuildDetails()
			v.setActiveTab(tab)
			v.SetBounds(0, 0, 66, 12)
			focusDetailRow(t, v, "Predicate")
			v.detailsFocused = false
			v.syncFocus()
			s := tuikittest.NewScreen(66, 12)
			v.Draw(s)
			x, y, ok := s.Find("Predicate")
			if !ok || !v.details.Bounds().Contains(x, y) || strings.Contains(s.Snapshot(), "PREVIEW_END") {
				t.Fatal("fixture needs a visible, clipped Predicate row")
			}
			v.HandleMouse(tcell.NewEventMouse(x+18, y, tcell.ButtonNone, 0))
			v.DrawOverlay(s)
			if !strings.Contains(s.Snapshot(), "PREVIEW_END") || v.OverlayActive() || v.details.Focused() {
				t.Fatal("clipped value did not receive the passive default tooltip")
			}
			v.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
			v.Draw(s)
			v.DrawOverlay(s)
			if strings.Contains(s.Snapshot(), "PREVIEW_END") {
				t.Fatal("tooltip survived pointer leave")
			}
			v.SetBounds(0, 0, 140, 60)
			s = tuikittest.NewScreen(140, 60)
			focusDetailRow(t, v, "Predicate")
			v.Draw(s)
			x, y, ok = s.Find("Predicate")
			if !ok || !strings.Contains(s.Snapshot(), "PREVIEW_END") {
				t.Fatal("fixture needs fully visible wrapping")
			}
			before := s.Snapshot()
			v.HandleMouse(tcell.NewEventMouse(x+18, y, tcell.ButtonNone, 0))
			v.DrawOverlay(s)
			if s.Snapshot() != before {
				t.Fatal("fully visible wrapped value drew a tooltip")
			}
		})
	}
}

// TestNodePropsForDisplay_PrependsWarnings checks the bottom Properties
// section's own row list — separate from n.Props, which mirrors the plan
// XML's attributes literally and never contains Warnings (decodeWarnings
// consumes the <Warnings> element into n.Warnings instead) — surfaces a
// node's warning text as its first row.
func TestNodePropsForDisplay_PrependsWarnings(t *testing.T) {
	v := newTreeTabView(t)
	n := v.currentStatement().Nodes()[5]
	n.Warnings = []string{"Test Warning"}

	kvs := nodePropsForDisplay(n)
	if len(kvs) != len(n.Props)+1 {
		t.Fatalf("nodePropsForDisplay returned %d rows, want len(Props)+1 = %d", len(kvs), len(n.Props)+1)
	}
	if kvs[0].Key != "Warnings" || kvs[0].Value != "Test Warning" {
		t.Errorf("nodePropsForDisplay[0] = %+v, want {Warnings Test Warning}", kvs[0])
	}
}

// TestNodePropsForDisplay_NoWarningsIsJustProps checks a warning-free node
// gets exactly n.Props back, unmodified — no synthetic row, no copy.
func TestNodePropsForDisplay_NoWarningsIsJustProps(t *testing.T) {
	v := newTreeTabView(t)
	n := v.currentStatement().Nodes()[5]
	n.Warnings = nil

	kvs := nodePropsForDisplay(n)
	if len(kvs) != len(n.Props) {
		t.Fatalf("nodePropsForDisplay returned %d rows, want len(Props) = %d", len(kvs), len(n.Props))
	}
	for _, kv := range kvs {
		if kv.Key == "Warnings" {
			t.Errorf("nodePropsForDisplay includes a Warnings row for a node with none: %+v", kvs)
		}
	}
}

func TestNodePropsForDisplay_NilNode(t *testing.T) {
	if kvs := nodePropsForDisplay(nil); kvs != nil {
		t.Errorf("nodePropsForDisplay(nil) = %v, want nil", kvs)
	}
}

// TestBottomProperties_WheelScrolls checks the bottom Properties section's
// scroll offset is actually reachable: without a wheel handler driving
// propsPane.Scroll, any node with more attributes than the fixed-height
// bottom section is unreachable past the last visible row.
func TestBottomProperties_WheelScrolls(t *testing.T) {
	v := newTreeTabView(t)
	v.cycleBottomMode() // bottomHidden -> bottomProperties
	if v.bottomMode != bottomProperties {
		t.Fatalf("bottomMode = %v, want bottomProperties", v.bottomMode)
	}
	n := v.currentStatement().Nodes()[5]
	n.Warnings = []string{"Test Warning"}
	v.selectNode(n.ID)

	total := len(nodePropsForDisplay(v.selectedNode()))
	if total <= v.bottomRect.H {
		t.Fatalf("node has %d display rows, bottom section fits %d — test needs an overflow to be meaningful", total, v.bottomRect.H)
	}

	mx, my := v.bottomRect.X+1, v.bottomRect.Y+1
	if !v.HandleMouse(tcell.NewEventMouse(mx, my, tcell.WheelDown, tcell.ModNone)) {
		t.Fatal("HandleMouse(WheelDown) over the bottom Properties section returned false")
	}
	if v.propsPane.Scroll != 1 {
		t.Errorf("propsPane.Scroll = %d after WheelDown, want 1", v.propsPane.Scroll)
	}
	if !v.HandleMouse(tcell.NewEventMouse(mx, my, tcell.WheelUp, tcell.ModNone)) {
		t.Fatal("HandleMouse(WheelUp) over the bottom Properties section returned false")
	}
	if v.propsPane.Scroll != 0 {
		t.Errorf("propsPane.Scroll = %d after WheelUp, want back to 0", v.propsPane.Scroll)
	}
}

func TestDetailsHeaderText_ShowsScrollIndicatorOnlyWhenNeeded(t *testing.T) {
	if got := detailsHeaderText("Operator Details", 40, false, false); got != "Operator Details" {
		t.Errorf("detailsHeaderText(no overflow) = %q, want plain title", got)
	}

	if got := detailsHeaderText("Operator Details", 40, false, true); !strings.Contains(got, "▼") {
		t.Errorf("detailsHeaderText(canDown) = %q, want a ▼ indicator", got)
	}
	if got := detailsHeaderText("Operator Details", 40, true, false); !strings.Contains(got, "▲") {
		t.Errorf("detailsHeaderText(canUp) = %q, want a ▲ indicator", got)
	}
	if got := detailsHeaderText("Properties", 40, true, true); !strings.HasPrefix(got, "Properties") {
		t.Errorf("detailsHeaderText(custom title) = %q, want it to start with the given title", got)
	}
}

func TestOperatorFormAndSummaryRightClickTransferFocus(t *testing.T) {
	v := newSummaryTabView(t)
	v.SetActive(true)
	s := tuikittest.NewScreen(120, 40)
	v.Draw(s)
	r := v.details.Bounds()
	v.HandleMouse(tcell.NewEventMouse(r.X+18, r.Y, tcell.Button1, 0))
	v.HandleMouse(tcell.NewEventMouse(r.X+18, r.Y, tcell.ButtonNone, 0))
	rightClickSummary(t, v)
	v.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
	v.HandleKey(namedKey(tcell.KeyEscape))
	if v.details.Focused() || v.detailsFocused || !v.bottomFocused {
		t.Fatal("Summary right-click left the Form owning keyboard focus")
	}
	row := v.summarySt.grid.SelectedRow()
	v.HandleKey(namedKey(tcell.KeyDown))
	if v.summarySt.grid.SelectedRow() != row+1 {
		t.Fatal("Down did not move the Summary cursor")
	}
	want := v.summarySt.rows[row+1].ID
	v.HandleKey(namedKey(tcell.KeyEnter))
	if v.selectedID != want || v.bottomFocused || v.detailsFocused {
		t.Fatal("Summary Enter did not select its operator and return to the tree")
	}
	focusSummary(t, v)
	v.Draw(s)
	v.HandleMouse(tcell.NewEventMouse(r.X+18, r.Y, tcell.Button2, 0))
	v.HandleMouse(tcell.NewEventMouse(r.X+18, r.Y, tcell.ButtonNone, 0))
	if !v.details.Focused() || !v.detailsFocused || v.bottomFocused {
		t.Fatal("Form right-click did not take focus back from Summary")
	}
}

func TestOperatorFormInterruptedPressKeepsItsOwner(t *testing.T) {
	for _, origin := range []string{"row", "scrollbar"} {
		for _, action := range []string{"key", "tab", "blur"} {
			t.Run(origin+"/"+action, func(t *testing.T) {
				v := newTreeTabView(t)
				v.SetActive(true)
				v.SetBounds(0, 0, 120, 12)
				s := tuikittest.NewScreen(120, 12)
				v.Draw(s)
				r := v.details.Bounds()
				x := r.X + 18
				if origin == "scrollbar" {
					x = r.Right() - 1
				}
				v.HandleMouse(tcell.NewEventMouse(x, r.Y, tcell.Button1, 0))
				switch action {
				case "key":
					v.HandleKey(namedKey(tcell.KeyDown))
				case "tab":
					v.HandleKey(keyRune('1'))
				case "blur":
					v.SetActive(false)
					v.SetActive(true)
				}
				v.Draw(s)
				r = v.details.Bounds()
				before := rectText(s, r)
				focused := v.details.FocusedRow()
				x, y := r.Right()-1, r.Bottom()-1
				if origin == "scrollbar" {
					x = r.X + 18
					if action == "key" {
						y = r.Y
					}
				}
				v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
				v.Draw(s)
				if rectText(s, r) != before || v.details.FocusedRow() != focused {
					t.Fatal("interrupted held press acquired a different Form target")
				}
				v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
				v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
				v.Draw(s)
				if rectText(s, r) == before && v.details.FocusedRow() == focused {
					t.Fatal("physical release did not allow a fresh press")
				}
				v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
			})
		}
	}
}
