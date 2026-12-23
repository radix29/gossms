package planview

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/tuikittest"
)

func TestDetailLines_AlignedAndCurated(t *testing.T) {
	v := newTreeTabView(t)
	lines := detailLines(v.selectedNode(), v.currentStatement(), nil, false)
	if len(lines) == 0 {
		t.Fatal("detailLines returned nothing for the selected root")
	}

	col := strings.Index(lines[0], " : ")
	if col < 0 {
		t.Fatalf("line %q has no \" : \" separator", lines[0])
	}
	for _, l := range lines {
		if !strings.Contains(l, " : ") {
			continue
		}
		if i := strings.Index(l, " : "); i != col {
			t.Errorf("line %q separator at column %d, want %d (labels must line up)", l, i, col)
		}
	}

	joined := strings.Join(lines, "\n")
	for _, want := range []string{"Physical Operator", "Est. Rows", "Warnings"} {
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
	lines := detailLines(v.selectedNode(), v.currentStatement(), nil, false)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "Cost %") {
		t.Errorf("detailLines missing \"Cost %%\"; got:\n%s", joined)
	}
}

func TestDetailLines_NilNode(t *testing.T) {
	if lines := detailLines(nil, nil, nil, false); lines != nil {
		t.Errorf("detailLines(nil, nil, nil) = %v, want nil", lines)
	}
}

func focusDetailRow(t *testing.T, v *PlanView, label string) *propsheet.StaticRow {
	t.Helper()
	focusSide(v, sideDetails)
	for ok := v.operators.details.FocusFirst(); ok; ok = v.operators.details.FocusNext() {
		if row, ok := v.operators.details.FocusedRow().(*propsheet.StaticRow); ok && row.Label() == label {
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
				x, y = v.operators.surfaceRect.X+2, v.operators.surfaceRect.Y+1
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
			r := v.operators.details.Bounds()
			row := v.detailRows[0]
			if row.Value() != v.selectedNode().PhysicalOp || !strings.Contains(rectText(s, r), row.Value()) {
				t.Fatal("operator selection did not bind and draw its StaticRows")
			}
			x, y, found := findTextInRect(s, r, row.Value())
			if !found || !r.Contains(x, y) {
				t.Fatalf("auto-sized value %q is not drawn in Form", row.Value())
			}
			if v.SelectedText() != formatDetailsText(v.selectedNode(), v.currentStatement(), nil, false) {
				t.Fatal("operator copy changed")
			}
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
			if !v.operators.details.Focused() || v.OverlayActive() || v.SelectedText() != row.Value() {
				t.Fatal("standard StaticRow click/focus/copy was not used")
			}
			v.HandleKey(namedKey(tcell.KeyDown))
			if v.selectedID != id || v.operators.details.FocusedRow() == row {
				t.Fatal("Form navigation changed the operator instead of its focused row")
			}
		})
	}
}

func TestPropertyCopyUsesTheSharedPlanContextMenu(t *testing.T) {
	v := newTreeTabView(t)
	var copied string
	v.OnCopyRequest = func(text string) { copied = text }
	v.Draw(tuikittest.NewScreen(120, 40))
	r := v.operators.details.Bounds()
	for _, buttons := range []tcell.ButtonMask{tcell.Button2, tcell.ButtonNone} {
		v.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, buttons, 0))
	}
	items := v.menu.Items()
	if !v.menu.OverlayActive() || len(items) != 2 || items[1].Label != "Copy Property Value" || !items[1].Enabled() {
		t.Fatal("right-clicking a visible Form property did not enable its shared-menu copy")
	}
	want, ok := v.operators.details.CopyText()
	if !ok || want == "" {
		t.Fatal("fixture did not focus a populated property")
	}
	items[1].Action()
	if copied != want {
		t.Fatalf("property copy = %q, want %q", copied, want)
	}

	// A Surface context click keeps the operator and the property row.
	if !v.HandleKey(namedKey(tcell.KeyEscape)) || v.menu.OverlayActive() {
		t.Fatal("Escape did not close the first menu")
	}
	row, selected := v.operators.details.FocusedRow(), v.selectedID
	if !v.operators.details.Focused() || v.operators.split.Collapsed() != layout.CollapseNone {
		t.Fatal("fixture needs focused Details in a wide split")
	}
	x, y := v.operators.surfaceRect.X+2, v.operators.surfaceRect.Y+1
	if v.treeSt.rows[1].node.ID == selected {
		t.Fatal("fixture needs a different operator under the pointer")
	}
	for _, buttons := range []tcell.ButtonMask{tcell.Button2, tcell.ButtonNone} {
		v.HandleMouse(tcell.NewEventMouse(x, y, buttons, 0))
	}
	items = v.menu.Items()
	if !v.menu.OverlayActive() || len(items) != 2 || !items[1].Enabled() ||
		v.selectedID != selected || v.operators.details.FocusedRow() != row || !v.operators.details.Focused() {
		t.Fatal("a Surface context click moved the operator, the property row or Details focus")
	}
	copied = ""
	items[1].Action()
	if copied != want {
		t.Fatalf("property copy after Surface context click = %q, want %q", copied, want)
	}
	v.SetBounds(0, 0, 0, 0)
	copied = ""
	items[1].Action()
	if copied != "" {
		t.Fatal("retired property action copied from a hidden Form")
	}
}

func TestOperatorFormKeyboardTraversal(t *testing.T) {
	v := newTreeTabView(t)
	v.tabs.FocusContent(false)
	if !v.HandleKey(namedKey(tcell.KeyTab)) || !v.tabs.ContentFocused() {
		t.Fatal("Tab did not enter the actual operator child")
	}
	id := v.selectedID
	if !v.HandleKey(namedKey(tcell.KeyEnter)) || !v.operators.details.Focused() {
		t.Fatal("Enter did not reveal Properties")
	}
	v.operators.details.FocusFirst()
	first := v.operators.details.FocusedRow()
	if !v.HandleKey(namedKey(tcell.KeyDown)) || v.operators.details.FocusedRow() == first || v.selectedID != id {
		t.Fatal("native Properties row navigation changed the operator or stayed on its first row")
	}
	if !v.HandleKey(namedKey(tcell.KeyEscape)) || focusOf(v) != "surface" || v.operators.details.Focused() {
		t.Fatal("Escape did not return from Properties to the operator")
	}
	if !v.HandleKey(namedKey(tcell.KeyBacktab)) || v.tabs.ContentFocused() || v.FocusedClipboardTarget() != nil {
		t.Fatal("Shift+Tab did not return to the native strip without a clipboard target")
	}
	if v.HandleKey(namedKey(tcell.KeyBacktab)) {
		t.Fatal("Shift+Tab before the strip did not leave for the host")
	}
	v.openFind()
	if !v.HandleKey(namedKey(tcell.KeyTab)) || focusOf(v) != "surface" || v.find.Focused() ||
		!v.searchSt.active || v.findRect.H != 1 {
		t.Fatal("Tab did not finish editing Find and return to content with Find open")
	}
	if v.HandleKey(namedKey(tcell.KeyTab)) {
		t.Fatal("Tab after content did not leave for the host")
	}

	// With Find still allocated and Surface focused, Enter opens Properties.
	if !v.HandleKey(namedKey(tcell.KeyEnter)) || focusOf(v) != "details" ||
		!v.operators.details.Focused() || !v.searchSt.active || v.findRect.H != 1 {
		t.Fatal("Enter did not move to Details with Find left open")
	}
	s := tuikittest.NewScreen(120, 40)
	v.Draw(s)
	fx, fy := v.find.Bounds().X+1, v.find.Bounds().Y
	v.HandleMouse(tcell.NewEventMouse(fx, fy, tcell.Button1, 0))
	v.HandleMouse(tcell.NewEventMouse(fx, fy, tcell.ButtonNone, 0))
	if !v.find.Focused() || v.operators.details.Focused() || v.FocusedClipboardTarget() != v.find {
		t.Fatal("a click on the painted Find field did not give it keyboard and clipboard ownership")
	}
	if !v.HandleKey(namedKey(tcell.KeyTab)) || !v.HandleKey(namedKey(tcell.KeyEnter)) ||
		focusOf(v) != "details" || !v.operators.details.Focused() {
		t.Fatal("Tab then Enter did not return to Details")
	}
	if !v.HandleKey(namedKey(tcell.KeyEscape)) || v.searchSt.active || v.findRect.H != 0 ||
		focusOf(v) != "details" || !v.operators.details.Focused() {
		t.Fatal("the first Escape did not close Find and leave Details focused")
	}
	if !v.HandleKey(namedKey(tcell.KeyEscape)) || focusOf(v) != "surface" || v.operators.details.Focused() {
		t.Fatal("the second Escape did not return to Surface")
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
			r := v.operators.details.Bounds()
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

func TestKeyboardNavigationDismissesOperatorPropertyPreview(t *testing.T) {
	v := newTreeTabView(t)
	v.selectedNode().Predicate = strings.Repeat("long value ", 12) + "PREVIEW_END"
	v.rebuildDetails()
	v.SetBounds(0, 0, 66, 12)
	focusDetailRow(t, v, "Predicate")
	focusSide(v, sideSurface)
	s := tuikittest.NewScreen(66, 12)
	v.Draw(s)
	_, y, ok := s.Find("Predicate")
	if !ok {
		t.Fatal("fixture did not reveal the clipped property")
	}
	v.HandleMouse(tcell.NewEventMouse(v.operators.details.Bounds().Right()-2, y, tcell.ButtonNone, 0))
	v.DrawOverlay(s)
	if !strings.Contains(s.Snapshot(), "PREVIEW_END") {
		t.Fatal("fixture did not show the passive value preview")
	}
	v.HandleKey(namedKey(tcell.KeyBacktab))
	if v.tabs.ContentFocused() {
		t.Fatal("Backtab did not reach the native tab strip")
	}
	s = tuikittest.NewScreen(66, 12)
	v.Draw(s)
	v.DrawOverlay(s)
	if strings.Contains(s.Snapshot(), "PREVIEW_END") {
		t.Fatal("passive property preview survived keyboard navigation")
	}
}

func TestOperatorDetailsDefaultTooltip(t *testing.T) {
	for _, tab := range []Tab{TabTree, TabPlan} {
		t.Run(tabLabels[tab], func(t *testing.T) {
			v := newTreeTabView(t)
			v.selectedNode().Predicate = strings.Repeat("long value ", 12) + "PREVIEW_END"
			v.rebuildDetails()
			v.setActiveTab(tab)
			v.SetBounds(0, 0, 66, 12)
			focusDetailRow(t, v, "Predicate")
			focusSide(v, sideSurface)
			s := tuikittest.NewScreen(66, 12)
			v.Draw(s)
			x, y, ok := s.Find("Predicate")
			if !ok || !v.operators.details.Bounds().Contains(x, y) || strings.Contains(s.Snapshot(), "PREVIEW_END") {
				t.Fatal("fixture needs a visible, clipped Predicate row")
			}
			v.HandleMouse(tcell.NewEventMouse(v.operators.details.Bounds().Right()-2, y, tcell.ButtonNone, 0))
			v.DrawOverlay(s)
			if !strings.Contains(s.Snapshot(), "PREVIEW_END") || v.OverlayActive() || v.operators.details.Focused() {
				t.Fatalf("clipped value did not receive passive tooltip\n%s", s.Snapshot())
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
			_, y, ok = s.Find("Predicate")
			if !ok || !strings.Contains(s.Snapshot(), "PREVIEW_END") {
				t.Fatal("fixture needs fully visible wrapping")
			}
			before := s.Snapshot()
			v.HandleMouse(tcell.NewEventMouse(v.operators.details.Bounds().Right()-2, y, tcell.ButtonNone, 0))
			v.DrawOverlay(s)
			if s.Snapshot() != before {
				t.Fatal("fully visible wrapped value drew a tooltip")
			}
		})
	}
}

// At the divider's far limit the labels alone are wider than the pane; the
// values must stay readable beside them.
func TestOperatorDetailsKeepValuesReadableInANarrowPane(t *testing.T) {
	for _, w := range []int{51, 60, 80, 100} {
		v := newTreeTabView(t)
		v.selectedNode().PhysicalOp = "Top"
		v.rebuildDetails()
		v.operators.split.SetRatio(0.8)
		v.SetBounds(0, 0, w, 24)
		s := tuikittest.NewScreen(w, 24)
		v.Draw(s)
		r := v.operators.details.Bounds()
		if v.operators.split.Collapsed() != layout.CollapseNone || r.W >= w/2 {
			t.Fatalf("width %d: fixture needs a narrow Properties pane, got %v", w, r)
		}
		text := rectText(s, r)
		first, _, _ := strings.Cut(text, "\n")
		if !strings.HasPrefix(first, "Phys") || !strings.Contains(first, "Top") {
			t.Errorf("width %d: first property lost its label or value:\n%s", w, text)
		}
	}
}

func TestCanonicalPropertiesIncludeWarningsOnce(t *testing.T) {
	v := newTreeTabView(t)
	n := v.currentStatement().Nodes()[5]
	n.Warnings = []string{"Test Warning"}

	kvs := detailKVs(n, v.currentStatement(), nil, false)
	count := 0
	for _, kv := range kvs {
		if kv.Key == "Warnings" && kv.Value == "Test Warning" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("canonical properties contain %d warning rows, want one", count)
	}
}

func TestCanonicalPropertiesDistinguishAbsentWarnings(t *testing.T) {
	v := newTreeTabView(t)
	n := v.currentStatement().Nodes()[5]
	n.Warnings = nil

	kvs := detailKVs(n, v.currentStatement(), nil, false)
	for _, kv := range kvs {
		if kv.Key == "Warnings" && kv.Value != "—" {
			t.Errorf("nodePropsForDisplay includes a Warnings row for a node with none: %+v", kvs)
		}
	}
}

func TestCanonicalPropertiesNilNode(t *testing.T) {
	if kvs := detailKVs(nil, nil, nil, false); kvs != nil {
		t.Errorf("nodePropsForDisplay(nil) = %v, want nil", kvs)
	}
}

func TestCanonicalPropertiesFullCopyIncludesVisibleAndRawValues(t *testing.T) {
	v := newTreeTabView(t)
	n := v.currentStatement().Nodes()[5]
	n.Warnings = []string{"Test Warning"}
	v.selectNode(n.ID)
	text := v.SelectedText()
	for _, row := range v.detailRows {
		if row == nil {
			continue
		}
		if !strings.Contains(text, row.Value()) {
			t.Errorf("full copy omitted visible %q", row.Label())
		}
	}
	for _, kv := range n.Props {
		if !strings.Contains(text, kv.Value) {
			t.Errorf("canonical properties omitted raw value %q", kv.Value)
		}
	}
}

func TestCanonicalPropertiesIncludeRootStatementFacts(t *testing.T) {
	v := newTreeTabView(t)
	text := v.SelectedText()
	for _, label := range []string{"Node ID", "Stmt"} {
		if !strings.Contains(text, label) {
			t.Errorf("root properties omitted %q\n%s", label, text)
		}

	}
}

func TestCanonicalPropertiesExactAliasesAndRepeatedUnknownAttributes(t *testing.T) {
	v := newTreeTabView(t)
	n := &showplan.Node{
		ID: 42, PhysicalOp: "Index Seek", EstRows: 2810.43, RelOpAttrCount: 3,
		Props: []showplan.KV{
			{Key: "NodeId", Value: "42"},
			{Key: "PhysicalOp", Value: "Index Seek"},
			{Key: "EstimateRows", Value: "2810.43"},
			{Key: "EstimateRows", Value: "nested literal"},
			{Key: "Unknown", Value: "same"},
			{Key: "Unknown", Value: "same"},
			{Key: "Unknown", Value: "different"},
		},
	}
	v.currentStatement().Root = n
	v.selectedID = n.ID
	v.rebuildDetails()
	counts, values := map[string]int{}, map[string]string{}
	for _, kv := range v.currentDetails() {
		counts[kv.Key]++
		values[kv.Key] = kv.Value
	}
	for label, want := range map[string]string{
		"Node ID": "42", "Physical Operator": "Index Seek", "Est. Rows": "2810.43",
		"Est.Rows": "nested literal", "Unknown": "same",
		"Unknown #2": "same", "Unknown #3": "different",
	} {
		if counts[label] != 1 || values[label] != want {
			t.Errorf("%s count=%d value=%q, want one exact %q", label, counts[label], values[label], want)
		}
	}
	if counts[additionalAttributes] != 1 || counts["PhysicalOp"] != 0 {
		t.Fatal("canonical Form duplicated direct alias or Additional XML attributes section")
	}
	text := v.SelectedText()
	for _, row := range v.detailRows {
		if row != nil && !strings.Contains(text, row.Value()) {
			t.Errorf("full operator copy omitted %q", row.Label())
		}
	}
}

func TestOperatorFormAndSummaryRightClickTransferFocus(t *testing.T) {
	v := newTreeTabView(t)
	v.SetActive(true)
	s := tuikittest.NewScreen(120, 40)
	v.Draw(s)
	r := v.operators.details.Bounds()
	v.HandleMouse(tcell.NewEventMouse(r.X+18, r.Y, tcell.Button1, 0))
	v.HandleMouse(tcell.NewEventMouse(r.X+18, r.Y, tcell.ButtonNone, 0))
	v.setActiveTab(TabSummary)
	rightClickSummary(t, v)
	v.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
	v.HandleKey(namedKey(tcell.KeyEscape))
	if v.operators.details.Focused() || focusOf(v) != "surface" {
		t.Fatal("Summary right-click left the Form owning keyboard focus")
	}
	row := v.summarySt.grid.SelectedRow()
	v.HandleKey(namedKey(tcell.KeyDown))
	if v.summarySt.grid.SelectedRow() != row+1 {
		t.Fatal("Down did not move the Summary cursor")
	}
	want := v.summarySt.source.nodes[v.summarySt.grid.SourceRow(row+1)].ID
	v.HandleKey(namedKey(tcell.KeyEnter))
	if v.selectedID != want || v.activeTab() != TabPlan || focusOf(v) != "surface" {
		t.Fatal("Summary Enter did not select its operator and return to Plan")
	}
	v.Draw(s)
	r = v.operators.details.Bounds()
	v.HandleMouse(tcell.NewEventMouse(r.X+18, r.Y, tcell.Button2, 0))
	v.HandleMouse(tcell.NewEventMouse(r.X+18, r.Y, tcell.ButtonNone, 0))
	if !v.operators.details.Focused() || focusOf(v) != "details" {
		t.Fatal("Form right-click did not take focus back from Summary")
	}
}

func TestOperatorFormRetirementPreservesRowsAndScroll(t *testing.T) {
	for _, tab := range []Tab{TabTree, TabPlan} {
		for _, action := range []string{"key", "tab", "blur", "resize"} {
			t.Run(tabLabels[tab]+"/"+action, func(t *testing.T) {
				v := newTreeTabView(t)
				v.setActiveTab(tab)
				v.SetBounds(2, 1, 120, 12)
				focusSide(v, sideDetails)
				v.operators.details.FocusLast()
				s := tuikittest.NewScreen(130, 20)
				v.Draw(s)
				r := v.operators.details.Bounds()
				v.HandleMouse(tcell.NewEventMouse(r.Right()-1, r.Bottom()-1, tcell.Button1, 0))
				v.Draw(s)
				form, row := v.operators.details, v.operators.details.FocusedRow()
				before := rectText(s, r)
				if row == nil || strings.Contains(before, "Physical Operator") {
					t.Fatal("fixture needs a retained focused row in a scrolled Form")
				}
				switch action {
				case "key":
					v.HandleKey(namedKey(tcell.KeyF12))
				case "tab":
					next := TabPlan
					if tab == TabPlan {
						next = TabTree
					}
					v.setActiveTab(next)
				case "blur":
					v.SetActive(false)
					v.SetActive(true)
				case "resize":
					v.SetBounds(3, 2, 120, 12)
				}
				v.Draw(s)
				if v.operators.details != form || form.FocusedRow() != row || rectText(s, form.Bounds()) != before {
					t.Fatal("retirement reset the retained operator Form, row or scroll")
				}
				r = form.Bounds()
				v.HandleMouse(tcell.NewEventMouse(r.Right()-1, r.Y, tcell.Button1, 0))
				v.Draw(s)
				if form.FocusedRow() != row || rectText(s, r) != before {
					t.Fatal("retired held input changed the operator Form")
				}
				v.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
				v.HandleMouse(tcell.NewEventMouse(r.Right()-1, r.Y, tcell.Button1, 0))
				v.Draw(s)
				if !strings.Contains(rectText(s, r), "Physical Operator") {
					t.Fatal("physical release did not allow a fresh Form scrollbar press")
				}
				v.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
			})
		}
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
				r := v.operators.details.Bounds()
				x := r.X + 18
				if origin == "scrollbar" {
					x = r.Right() - 1
				}

				v.HandleMouse(tcell.NewEventMouse(x, r.Y, tcell.Button1, 0))
				switch action {
				case "key":
					v.HandleKey(namedKey(tcell.KeyDown))
				case "tab":
					v.setActiveTab(TabPlan)
				case "blur":
					v.SetActive(false)
					v.SetActive(true)
				}
				v.Draw(s)
				r = v.operators.details.Bounds()
				before := rectText(s, r)
				focused := v.operators.details.FocusedRow()
				x, y := r.Right()-1, r.Bottom()-1
				if origin == "scrollbar" {
					x = r.X + 18
					if action == "key" {
						y = r.Y
					}
				}
				v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
				v.Draw(s)
				if rectText(s, r) != before || v.operators.details.FocusedRow() != focused {
					t.Fatal("interrupted held press acquired a different Form target")
				}
				v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
				v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
				v.Draw(s)
				if rectText(s, r) == before && v.operators.details.FocusedRow() == focused {
					t.Fatal("physical release did not allow a fresh press")
				}
				v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
			})
		}
	}
}

// W5: the Properties label column follows the widest label, so on a narrow
// terminal one long XML attribute name left every value 0-1 columns.
func TestOperatorDetailsKeepAValueColumnBesideALongAttribute(t *testing.T) {
	for _, width := range []int{60, 80} {
		v := newTreeTabView(t)
		node := v.selectedNode()
		node.Props = append(node.Props, showplan.KV{Key: strings.Repeat("LongAttribute", 5), Value: "x"})
		v.rebuildDetails()
		v.SetBounds(0, 0, width, 30)
		s := tuikittest.NewScreen(width, 30)
		v.Draw(s)
		r := v.operators.detailsContentRect
		// Ten columns: the first wrapped piece of the root's Output Columns.
		if _, _, ok := findTextInRect(s, r, "pt.Patient"); !ok {
			t.Errorf("width %d: no ten-column value in the %d-column Properties:\n%s", width, r.W, rectText(s, r))
		}
	}
}
