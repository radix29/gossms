package planview

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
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

func TestDetailsPane_WheelScrolls(t *testing.T) {
	v := newTreeTabView(t)
	v.SetBounds(0, 0, 120, 8) // short enough that the details pane can't fit every line

	total := len(detailLines(v.selectedNode(), v.currentStatement(), nil))
	if total <= v.detailsContentRect.H {
		t.Fatalf("detail lines (%d) fit entirely in the pane (%d rows) — test needs an overflow to be meaningful", total, v.detailsContentRect.H)
	}

	mx, my := v.detailsPaneRect.X+1, v.detailsPaneRect.Y+1
	if !v.HandleMouse(tcell.NewEventMouse(mx, my, tcell.WheelDown, tcell.ModNone)) {
		t.Fatal("HandleMouse(WheelDown) over the details pane returned false")
	}
	if v.detailsPane.Scroll != 1 {
		t.Errorf("detailsPane.Scroll = %d after WheelDown, want 1", v.detailsPane.Scroll)
	}
	if !v.HandleMouse(tcell.NewEventMouse(mx, my, tcell.WheelUp, tcell.ModNone)) {
		t.Fatal("HandleMouse(WheelUp) over the details pane returned false")
	}
	if v.detailsPane.Scroll != 0 {
		t.Errorf("detailsPane.Scroll = %d after WheelUp, want back to 0", v.detailsPane.Scroll)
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

func TestDetailTooltipsShowEveryValueInBothTabs(t *testing.T) {
	for _, tab := range []Tab{TabTree, TabPlan} {
		t.Run(tabLabels[tab], func(t *testing.T) {
			v := newTreeTabView(t)
			v.selectedNode().Predicate = strings.Repeat("x", 90) + " UNIQUE_PREDICATE_TAIL"
			v.setActiveTab(tab)
			s := tuikittest.NewScreen(120, 40)
			kvs := detailKVs(v.selectedNode(), v.currentStatement(), nil)
			for row, kv := range kvs {
				t.Run(kv.Key, func(t *testing.T) {
					r, pane := v.detailsContentRect, &v.detailsPane
					if tab == TabPlan {
						r, pane = v.graphPropsRect, &v.graphPropsPane
					}
					pane.ScrollTo(row, len(kvs), r.H)
					v.Draw(s)
					lines := detailLines(v.selectedNode(), v.currentStatement(), nil)
					x := r.X + 1 + core.DisplayWidth(strings.SplitN(lines[row], " : ", 2)[0]) + 3
					y := r.Y + row - pane.Scroll
					v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
					if got := v.detailTooltipText(); got != kv.Value {
						t.Fatalf("tooltip = %q, want %q", got, kv.Value)
					}
					if v.OverlayActive() {
						t.Fatal("passive tooltip must not take input")
					}
					if kv.Key == "Predicate" {
						v.Draw(s)
						if strings.Contains(s.Snapshot(), "UNIQUE_PREDICATE_TAIL") {
							t.Fatal("fixture value must be clipped before the tooltip")
						}
						v.DrawOverlay(s)
						if !strings.Contains(s.Snapshot(), "UNIQUE_PREDICATE_TAIL") {
							t.Fatal("tooltip did not render the clipped value")
						}
					}
				})
			}
		})
	}
}

func TestDetailTooltipHitAreaAndScroll(t *testing.T) {
	v := newTreeTabView(t)
	v.SetBounds(3, 2, 120, 8)
	v.detailsPane.Scroll = 3
	v.Draw(tuikittest.NewScreen(130, 15))
	kvs := detailKVs(v.selectedNode(), v.currentStatement(), nil)
	r := v.detailsContentRect
	hover := func(x, y int) string {
		v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
		return v.detailTooltipText()
	}
	if got := hover(r.Right()-2, r.Y); got != kvs[v.detailsPane.Scroll].Value {
		t.Fatalf("scrolled tooltip = %q", got)
	}
	for _, p := range [][2]int{{r.X + 1, r.Y}, {r.Right() - 1, r.Y}, {r.X + 1, r.Y - 1}, {-1, -1}} {
		if got := hover(p[0], p[1]); got != "" {
			t.Fatalf("tooltip outside a value at %v = %q", p, got)
		}
	}
	v.SetBounds(0, 0, 120, 40)
	v.Draw(tuikittest.NewScreen(120, 40))
	if got := hover(v.detailsContentRect.Right()-2, v.detailsContentRect.Bottom()-1); got != "" {
		t.Fatalf("blank row tooltip = %q", got)
	}
}

func TestDetailTooltipDismissalAndDrag(t *testing.T) {
	for _, action := range []string{"key", "wheel", "tab", "resize", "selection", "plan", "focus", "drag"} {
		t.Run(action, func(t *testing.T) {
			v := newTreeTabView(t)
			v.Draw(tuikittest.NewScreen(120, 40))
			x, y := v.detailsContentRect.Right()-2, v.detailsContentRect.Y
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
			if v.detailTooltipText() == "" {
				t.Fatal("hover did not show a tooltip")
			}
			switch action {
			case "key":
				v.HandleKey(namedKey(tcell.KeyEscape))
			case "wheel":
				v.HandleMouse(tcell.NewEventMouse(x, y, tcell.WheelDown, tcell.ModNone))
			case "tab":
				v.setActiveTab(TabPlan)
			case "resize":
				v.SetBounds(0, 0, 100, 30)
			case "selection":
				v.selectNode(v.currentStatement().Nodes()[1].ID)
			case "plan":
				v.SetPlan(v.Plan())
			case "focus":
				v.SetActive(false)
			case "drag":
				v.HandleMouse(tcell.NewEventMouse(v.treePaneRect.X+1, v.treePaneRect.Y, tcell.Button1, tcell.ModNone))
				v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
				v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
			}
			if got := v.detailTooltipText(); got != "" {
				t.Fatalf("stale tooltip after %s: %q", action, got)
			}
		})
	}
	v := newSummaryTabView(t)
	rightClickSummary(t, v)
	v.HandleMouse(tcell.NewEventMouse(v.detailsContentRect.Right()-2, v.detailsContentRect.Y, tcell.ButtonNone, tcell.ModNone))
	if got := v.detailTooltipText(); got != "" {
		t.Fatalf("tooltip behind summary popup = %q", got)
	}
}

func TestDetailValueClickOpensFullCopyableViewer(t *testing.T) {
	for _, tab := range []Tab{TabTree, TabPlan} {
		t.Run(tabLabels[tab], func(t *testing.T) {
			v := newTreeTabView(t)
			full := strings.Repeat("long predicate value ", 100) + "FULL_VALUE_END"
			v.selectedNode().Predicate = full
			v.setActiveTab(tab)
			r, pane := v.detailsContentRect, &v.detailsPane
			if tab == TabPlan {
				r, pane = v.graphPropsRect, &v.graphPropsPane
			}
			kvs := detailKVs(v.selectedNode(), v.currentStatement(), nil)
			row := 0
			for i, kv := range kvs {
				if kv.Key == "Predicate" {
					row = i
				}
			}
			pane.ScrollTo(row, len(kvs), r.H)
			s := tuikittest.NewScreen(120, 40)
			v.Draw(s)
			x, y := r.Right()-2, r.Y+row-pane.Scroll
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
			v.DrawOverlay(s)
			if strings.Contains(s.Snapshot(), "FULL_VALUE_END") || !strings.Contains(s.Snapshot(), "…") {
				t.Fatal("long tooltip should be a bounded preview with an ellipsis")
			}
			if !v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone)) || !v.OverlayActive() {
				t.Fatal("click did not open Show Value")
			}
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
			v.Draw(s)
			v.DrawOverlay(s)
			if v.detailViewer.Text() != full || !strings.Contains(s.Snapshot(), "Show Value: Predicate") {
				t.Fatal("Show Value did not receive the untruncated value")
			}
			if v.CanCopy() || v.SelectedText() != "" {
				t.Fatal("unselected viewer must not fall through to copying operator details")
			}
			v.SelectAll()
			if !v.CanCopy() || v.SelectedText() != full {
				t.Fatal("copy did not preserve the full value")
			}
			v.HandleKey(keyRune('3'))
			if v.activeTab != tab {
				t.Fatal("viewer key changed the underlying plan tab")
			}
			v.HandleKey(namedKey(tcell.KeyEscape))
			if v.OverlayActive() {
				t.Fatal("Escape did not close the value viewer")
			}
		})
	}
}

func TestDetailValueViewerClosesOnEscapeWithZeroBounds(t *testing.T) {
	for _, tab := range []Tab{TabTree, TabPlan} {
		t.Run(tabLabels[tab], func(t *testing.T) {
			v := newTreeTabView(t)
			v.setActiveTab(tab)
			s := tuikittest.NewScreen(120, 40)
			v.Draw(s)
			r := v.detailsContentRect
			if tab == TabPlan {
				r = v.graphPropsRect
			}
			x, y := r.Right()-2, r.Y
			if kv, ok := v.detailValueAt(x, y); !ok || kv.Key != "Physical Operator" {
				t.Fatalf("click target = %+v, %v; want Physical Operator", kv, ok)
			}
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
			if !v.detailViewer.OverlayActive() {
				t.Fatal("viewer did not open")
			}
			v.SetBounds(0, 0, 0, 0)
			if !v.HandleKey(namedKey(tcell.KeyEscape)) || v.detailViewer.OverlayActive() {
				t.Fatal("active zero-bounds viewer did not receive Escape")
			}
		})
	}
}

func TestDetailValueViewerOwnsOpeningAndClosingGestures(t *testing.T) {
	v := newTreeTabView(t)
	x, y := v.detailsContentRect.Right()-2, v.detailsContentRect.Y
	v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
	s := tuikittest.NewScreen(120, 40)
	v.DrawOverlay(s)
	cx, cy, ok := s.Find("[ Close ]")
	if !ok {
		t.Fatal("viewer Close button was not drawn")
	}
	v.HandleMouse(tcell.NewEventMouse(cx, cy, tcell.Button1, tcell.ModNone))
	v.HandleMouse(tcell.NewEventMouse(cx, cy, tcell.ButtonNone, tcell.ModNone))
	if !v.OverlayActive() {
		t.Fatal("opening drag activated the new viewer's Close button")
	}
	v.HandleMouse(tcell.NewEventMouse(cx, cy, tcell.Button1, tcell.ModNone))
	if v.OverlayActive() {
		t.Fatal("fresh Close press did not close the viewer")
	}
	v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
	if v.OverlayActive() {
		t.Fatal("closing drag reopened the underlying detail value")
	}
	v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
	if !v.OverlayActive() {
		t.Fatal("fresh detail click did not reopen the viewer")
	}
	v.SetPlan(v.Plan())
	if v.OverlayActive() {
		t.Fatal("viewer survived replacement of its plan")
	}
}

func TestDetailTooltipPreviewWorkIsBounded(t *testing.T) {
	v := newTreeTabView(t)
	s := tuikittest.NewScreen(120, 40)
	n := v.selectedNode()
	n.Predicate = strings.Repeat("column = value OR ", 64)
	row := -1
	for i, kv := range detailKVs(n, v.currentStatement(), nil) {
		if kv.Key == "Predicate" {
			row = i
		}
	}
	if row < 0 {
		t.Fatal("missing predicate")
	}
	v.HandleMouse(tcell.NewEventMouse(v.detailsContentRect.Right()-2, v.detailsContentRect.Y+row, tcell.ButtonNone, tcell.ModNone))
	if v.detailTooltipText() != n.Predicate {
		t.Fatal("missing tooltip")
	}
	small := testing.AllocsPerRun(1, func() { v.drawDetailTooltip(s) })
	n.Predicate = strings.Repeat(n.Predicate, 2048)
	large := testing.AllocsPerRun(1, func() { v.drawDetailTooltip(s) })
	if large > 4*small {
		t.Fatalf("bounded tooltip allocations scale with the full value: small %.0f, large %.0f", small, large)
	}
}
