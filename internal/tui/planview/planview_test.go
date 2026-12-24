package planview

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/tuikittest"
)

func loadTestPlan(t *testing.T) *showplan.Plan {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "showplan", "testdata", "actual_plan.sqlplan"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	p, err := showplan.Parse(data)
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	return p
}

func keyRune(r rune) *tcell.EventKey {
	return tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone)
}

func TestNew_EmptyState(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 80, 24)
	if v.Plan() != nil {
		t.Error("Plan() should be nil before any load")
	}
	if v.HasSelection() {
		t.Error("HasSelection() should be false with no plan loaded")
	}
}

func TestSetPlanXML_InvalidReportsError(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 80, 24)
	if err := v.SetPlanXML("not xml at all"); err == nil {
		t.Fatal("SetPlanXML(garbage) returned nil error")
	}
	if v.Plan() != nil {
		t.Error("Plan() should stay nil after a failed SetPlanXML")
	}
}

func TestSetPlan_InstallsAndDefaultsToPlanTab(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 80, 24)
	v.SetPlan(loadTestPlan(t))
	if v.Plan() == nil {
		t.Fatal("Plan() is nil after SetPlan")
	}
	if v.activeTab() != TabPlan {
		t.Errorf("activeTab = %v, want TabPlan", v.activeTab())
	}
	// The fixture is a single-statement plan, so no statement bar.
	if v.stmtRect.H != 0 {
		t.Errorf("stmtRect.H = %d, want 0 for a single-statement plan", v.stmtRect.H)
	}
}

func TestColumnstoreScanDisplayName(t *testing.T) {
	for _, tt := range []struct {
		name, physical, storage, want string
	}{
		{"clustered columnstore", "Clustered Index Scan", `Storage="ColumnStore"`, "Columnstore Scan"},
		{"nonclustered columnstore", "Index Scan", `Storage="ColumnStore"`, "Columnstore Scan"},
		{"rowstore", "Clustered Index Scan", `Storage="RowStore"`, "Clustered Index Scan"},
		{"nonclustered rowstore", "Index Scan", `Storage="RowStore"`, "Index Scan"},
		{"unspecified storage", "Clustered Index Scan", "", "Clustered Index Scan"},
		{"seek", "Index Seek", `Storage="ColumnStore"`, "Index Seek"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			xmlDoc := fmt.Sprintf(`<ShowPlanXML><BatchSequence><Batch><Statements>
<StmtSimple StatementSubTreeCost="1"><QueryPlan>
<RelOp NodeId="0" PhysicalOp="%s" LogicalOp="%s"><IndexScan %s/></RelOp>
</QueryPlan></StmtSimple></Statements></Batch></BatchSequence></ShowPlanXML>`,
				tt.physical, tt.physical, tt.storage)
			v := New()
			v.SetBounds(0, 0, 160, 40)
			if err := v.SetPlanXML(xmlDoc); err != nil {
				t.Fatal(err)
			}
			n := v.currentStatement().Root
			for _, tab := range []Tab{TabPlan, TabTree} {
				v.setActiveTab(tab)
				s := tuikittest.NewScreen(160, 40)
				v.Draw(s)
				if _, _, found := s.Find("Columnstore Scan"); found != (tt.want == "Columnstore Scan") {
					t.Errorf("tab %v: Columnstore Scan present = %v", tab, found)
				}
			}
			if got := v.treeRowText(treeRow{node: n}); !strings.HasPrefix(got, "    "+tt.want+" (0%)") {
				t.Errorf("treeRowText = %q, want expander slot and %q", got, tt.want+" (0%)")
			}
			for _, query := range []string{tt.want, tt.physical} {
				if !nodeMatchesQuery(n, strings.ToLower(query)) {
					t.Errorf("operator search does not match %q", query)
				}
			}
			if n.PhysicalOp != tt.physical || n.LogicalOp != tt.physical || v.Plan().XML != xmlDoc {
				t.Error("display changed the original operator or XML")
			}
		})
	}
}

func TestHandleKey_TabSwitching(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 80, 24)
	v.SetPlan(loadTestPlan(t))

	for _, tab := range []Tab{TabTree, TabXML, TabSummary, TabPlan} {
		v.tabs.FocusContent(false)
		v.HandleKey(namedKey(tcell.KeyHome))
		for i := TabPlan; i < tab; i++ {
			v.HandleKey(namedKey(tcell.KeyRight))
		}
		if v.activeTab() != tab {
			t.Fatalf("tab strip selected %v, want %v", v.activeTab(), tab)
		}
		v.HandleKey(namedKey(tcell.KeyEnter))
	}
	for _, tab := range []Tab{TabPlan, TabTree} {
		v.setActiveTab(tab)
		for _, alias := range "123[]/nNwmpc rto" {
			if alias == ' ' {
				continue
			}
			if v.HandleKey(keyRune(alias)) || v.activeTab() != tab {
				t.Errorf("retired %q handled on %s surface", alias, tabLabels[tab])
			}
		}
	}
}

func TestHandleKey_UnhandledReturnsFalse(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 80, 24)
	v.SetPlan(loadTestPlan(t))
	// On the Plan tab (placeholder, no XML editor routing), an arbitrary
	// key must be refused so a host can route it elsewhere — see the
	// keyboard-conventions rule (tuikit widgets must return false for keys
	// they don't act on).
	if v.HandleKey(keyRune('z')) {
		t.Error("HandleKey('z') on the Plan tab returned true, want false")
	}
}

func TestXMLTab_SelectionAndCopy(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 80, 24)
	v.SetPlan(loadTestPlan(t))
	v.setActiveTab(TabXML)
	v.SetActive(true)

	v.xml.SelectAll()
	if !v.HasSelection() {
		t.Fatal("HasSelection() = false after SelectAll on the XML tab")
	}
	text := v.SelectedText()
	if text == "" {
		t.Error("SelectedText() is empty after SelectAll")
	}
	if got := v.Cut(); got != "" {
		t.Errorf("Cut() = %q on a read-only view, want \"\" (nothing cut)", got)
	}

	// The XML tab's own text selection must not leak into the Plan tab's
	// notion of "selection" — the Plan tab has a legitimate selection of
	// its own (the highlighted operator node), reported as that node's
	// details rather than the XML text.
	v.setActiveTab(TabPlan)
	if !v.HasSelection() {
		t.Error("HasSelection() = false on the Plan tab with a selected operator, want true")
	}
	if planText := v.SelectedText(); planText == text || planText == "" {
		t.Errorf("SelectedText() on the Plan tab = %q, want the selected operator's details, not the XML tab's leftover text", planText)
	}
}

func TestStatementSelector_MultiStatement(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 80, 24)
	plan := loadTestPlan(t)
	// Synthesize a second statement to exercise the multi-statement path
	// without needing a second real fixture.
	plan.Statements = append(plan.Statements, plan.Statements[0])
	v.SetPlan(plan)

	if v.stmtRect.H != 1 {
		t.Fatalf("stmtRect.H = %d, want 1 for a multi-statement plan", v.stmtRect.H)
	}
	if v.stmtIdx != 0 {
		t.Fatalf("stmtIdx = %d, want 0 right after load", v.stmtIdx)
	}
	v.stepStatement(1)
	if v.stmtIdx != 1 {
		t.Errorf("stmtIdx = %d, want 1 after ']'", v.stmtIdx)
	}
	v.stepStatement(1)
	if v.stmtIdx != 0 {
		t.Errorf("stmtIdx = %d, want 0 after wrapping past the last statement", v.stmtIdx)
	}
}

func TestStatementSelectorArrowsClickInNarrowPanes(t *testing.T) {
	for _, width := range []int{80, 8} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			v := New()
			v.SetBounds(0, 0, width, 24)
			plan := loadTestPlan(t)
			plan.Statements = append(plan.Statements, plan.Statements[0], plan.Statements[0])
			v.SetPlan(plan)
			s := tuikittest.NewScreen(width, 24)
			click := func(arrow string, want int) {
				t.Helper()
				v.Draw(s)
				x, y, ok := s.Find(arrow)
				if !ok || y != v.stmtRect.Y {
					t.Fatalf("%s is not drawn on the statement row %d:\n%s", arrow, v.stmtRect.Y, s.Snapshot())
				}
				v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
				v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
				if v.stmtIdx != want {
					t.Fatalf("clicking %s selected statement %d, want %d", arrow, v.stmtIdx, want)
				}
			}
			click("▶", 1)
			click("◀", 0)
			click("◀", 2)
			if width >= 40 {
				v.Draw(s)
				if y := s.RowOf("Statement 3/3"); y != v.stmtRect.Y {
					t.Fatalf("statement caption not on the statement row:\n%s", s.Snapshot())
				}
			}
		})
	}
}

// SQL Server leaves the ';' ending one statement at the start of the next one's
// text; the statement row does not show it.
func TestStatementRowDropsTheLeadingSeparator(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 80, 24)
	plan := loadTestPlan(t)
	second := *plan.Statements[0]
	second.Text = ";\r\nSELECT 42; SELECT 43"
	plan.Statements = append(plan.Statements, &second)
	v.SetPlan(plan)
	v.stepStatement(1)
	s := tuikittest.NewScreen(80, 24)
	v.Draw(s)
	if y := s.RowOf("%  SELECT 42; SELECT 43"); y != v.stmtRect.Y {
		t.Errorf("statement row:\n%s", s.Snapshot())
	}
}

func TestExpandButton_ClickNoopWithoutCallback(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 80, 24)
	v.SetPlan(loadTestPlan(t))
	// With OnExpand nil there is no button: a click where it would be must
	// be a harmless tab-bar click, not a panic.
	for _, cell := range v.commandTools().Cells {
		if cell.Label == openSourceCommand {
			t.Fatal("Open Source offered without host capability")
		}
	}
	if v.HandleMouse(newClick(72, 0)) == false {
		t.Fatal("HandleMouse on the tab bar row returned false, want true (tab click)")
	}
}

// TestExpandButton_ClickFiresCallback checks a click on the drawn Expand
// button calls OnExpand exactly once, and a search indicator replaces it.
func TestExpandButton_ClickFiresCallback(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 80, 24)
	v.SetPlan(loadTestPlan(t))
	calls := 0
	v.OnExpand = func() { calls++ }
	v.SetBounds(0, 0, 160, 24)
	v.openFind()
	var r core.Rect
	for _, cell := range v.commandTools().Cells {
		if cell.Label == openSourceCommand {
			r = cell.Rect
		}
	}
	if r.W == 0 {
		t.Fatal("Open Source lacks an independent visible command while Find is open")
	}
	v.HandleMouse(newClick(r.X+1, r.Y))
	if calls != 1 {
		t.Errorf("OnExpand called %d times, want 1", calls)
	}

	v.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, tcell.ButtonNone, 0))
}

func newClick(x, y int) *tcell.EventMouse {
	return tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone)
}

// twoStatementPlanXML is a batch of two statements whose NodeIds overlap, as
// SQL Server numbers them: per statement, from 0. Node 2 exists only in the
// second statement, under node 1.
const twoStatementPlanXML = `<?xml version="1.0"?>
<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.539" Build="16.0.1000.6">
 <BatchSequence><Batch><Statements>
  <StmtSimple StatementText="SELECT 1" StatementType="SELECT" StatementSubTreeCost="1">
   <QueryPlan DegreeOfParallelism="1">
    <RelOp NodeId="0" PhysicalOp="Nested Loops" LogicalOp="Inner Join" EstimateRows="1" EstimatedTotalSubtreeCost="1">
     <NestedLoops>
      <RelOp NodeId="1" PhysicalOp="Index Seek" LogicalOp="Index Seek" EstimateRows="1" EstimatedTotalSubtreeCost="0.5">
       <IndexScan><Object Database="[appdb]" Schema="[dbo]" Table="[orders]" Index="[IX_date]"/></IndexScan>
      </RelOp>
     </NestedLoops>
    </RelOp>
   </QueryPlan>
  </StmtSimple>
  <StmtSimple StatementText="SELECT 2" StatementType="SELECT" StatementSubTreeCost="3">
   <QueryPlan DegreeOfParallelism="1">
    <RelOp NodeId="0" PhysicalOp="Sort" LogicalOp="Sort" EstimateRows="9" EstimatedTotalSubtreeCost="3">
     <Sort>
      <RelOp NodeId="1" PhysicalOp="Hash Match" LogicalOp="Aggregate" EstimateRows="9" EstimatedTotalSubtreeCost="2">
       <Hash>
        <RelOp NodeId="2" PhysicalOp="Clustered Index Scan" LogicalOp="Clustered Index Scan" EstimateRows="90" EstimatedTotalSubtreeCost="1">
         <IndexScan><Object Database="[appdb]" Schema="[dbo]" Table="[lines]" Index="[PK_lines]"/></IndexScan>
        </RelOp>
       </Hash>
      </RelOp>
     </Sort>
    </RelOp>
   </QueryPlan>
  </StmtSimple>
 </Statements></Batch></BatchSequence>
</ShowPlanXML>`

func TestNativePagesOwnActualChildren(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 120, 35)
	v.SetActive(true)
	v.SetPlan(loadTestPlan(t))
	for tab, child := range []controls.TabContent{v.operators, v.operators, v.xml, v.summarySt.grid} {
		v.setActiveTab(Tab(tab))
		if v.tabs.ActiveContent() != child || child.Bounds() != v.tabs.Rects().Content {
			t.Fatalf("%s does not host its actual child", tabLabels[tab])
		}
		if v.FocusedClipboardTarget() != child.(core.ClipboardTarget) {
			t.Fatalf("%s did not route clipboard to its actual child", tabLabels[tab])
		}
		for _, other := range []controls.TabContent{v.operators, v.xml, v.summarySt.grid} {
			if other != child && (other.Bounds() != (core.Rect{}) || other.(core.Focusable).Focused()) {
				t.Fatalf("%s retained an inactive child's bounds or focus", tabLabels[tab])
			}
		}
		v.HandleKey(namedKey(tcell.KeyBacktab))
		if v.FocusedClipboardTarget() != nil || v.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl)) ||
			v.activeTab() != Tab(tab) {
			t.Fatal("inner strip retained clipboard or consumed the outer Results shortcut")
		}
	}
}

func TestFindFocusSurvivesHeldToolbarPressAndYieldsToNativePage(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 150, 35)
	v.SetActive(true)
	v.SetPlan(loadTestPlan(t))
	s := core.NewBuffer(150, 35)
	v.Draw(s)
	r := v.tabs.Rects().Tools
	x := strings.Index(s.Row(r.Y), "Find Operators [+]")
	if x < 0 {
		t.Fatal("fixture has no actual Find command")
	}
	press := tcell.NewEventMouse(x+1, r.Y, tcell.Button1, 0)
	v.HandleMouse(press)
	v.HandleMouse(press)
	if !v.find.Focused() {
		t.Fatal("held command motion stole focus from the Find it opened")
	}
	v.HandleMouse(tcell.NewEventMouse(x+1, r.Y, tcell.ButtonNone, 0))
	for _, tab := range []Tab{TabPlan, TabTree, TabXML} {
		v.openFind()
		segment := v.tabs.BarView().Segments()[tab][0]
		y := v.tabs.Rects().Tabs.Y
		v.HandleMouse(tcell.NewEventMouse(segment.X+1, y, tcell.Button1, 0))
		v.HandleMouse(tcell.NewEventMouse(segment.X+1, y, tcell.ButtonNone, 0))
		if v.find.Focused() || !v.tabs.Focused() || v.activeTab() != tab {
			t.Fatal("a fresh native strip press retained Find's keyboard ownership")
		}
		v.HandleKey(namedKey(tcell.KeyEnter))
		if v.FocusedClipboardTarget() != v.tabs.ActiveContent().(core.ClipboardTarget) {
			t.Fatal("Enter did not enter the actual selected child after leaving Find")
		}
	}
}

func TestNoPlanTransitionsClearOldControlsAndXML(t *testing.T) {
	for _, mode := range []string{"waiting", "parse-error"} {
		t.Run(mode, func(t *testing.T) {
			v := New()
			v.SetActive(true)
			v.SetBounds(0, 0, 40, 8)
			if err := v.SetPlanXML(twoStatementPlanXML); err != nil {
				t.Fatal(err)
			}
			v.setActiveTab(TabXML)
			v.SelectAll()
			if v.SelectedText() == "" {
				t.Fatal("fixture needs a previously loaded XML document")
			}
			v.setActiveTab(TabTree)
			if mode == "waiting" {
				v.SetLive(nil, nil)
			} else if err := v.SetPlanXML("bad"); err == nil {
				t.Fatal("invalid XML was accepted")
			}
			v.setActiveTab(TabXML)
			v.SelectAll()
			if v.SelectedText() != "" || v.selectedID != -1 || len(v.treeSt.rows) != 0 ||
				len(v.summarySt.source.nodes) != 0 || v.graphSt.layout != nil {
				t.Fatal("no-plan state retained the previous plan's document or derived controls")
			}
			for _, tab := range []Tab{TabPlan, TabTree, TabXML} {
				v.setActiveTab(tab)
				screen := tuikittest.NewScreen(40, 8)
				v.Draw(screen)
				if _, _, visible := screen.Cursor(); visible {
					t.Fatal("waiting/error placeholder exposed an invisible child's caret")
				}
				r := v.tabs.Rects().Content
				for _, button := range []tcell.ButtonMask{tcell.Button1, tcell.Button2} {
					if !v.HandleMouse(tcell.NewEventMouse(r.X, r.Y, button, tcell.ModNone)) {
						t.Fatal("waiting/error placeholder rejected click-to-focus")
					}
					if owner, held := v.operators.drag.Owner(); held && owner != pzNone {
						t.Fatal("waiting/error placeholder armed an invisible content drag")
					}
					v.HandleMouse(tcell.NewEventMouse(r.X, r.Y, tcell.ButtonNone, tcell.ModNone))
					if v.selectedID != -1 || v.treeSt.vp.X != 0 || v.treeSt.vp.Y != 0 ||
						v.graphSt.vp.X != 0 || v.graphSt.vp.Y != 0 || v.SelectedText() != "" {
						t.Fatal("waiting/error placeholder changed invisible content")
					}
				}
			}
		})
	}
}

func TestStatementSwitchResetsLocalSearchAndCollapseIDs(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 100, 30)
	if err := v.SetPlanXML(twoStatementPlanXML); err != nil {
		t.Fatal(err)
	}
	v.setActiveTab(TabTree)
	v.HandleKey(namedKey(tcell.KeyLeft))
	v.stepStatement(1)
	if len(v.treeSt.rows) != 3 {
		t.Error("the previous statement's collapsed root hid unrelated operators")
	}
	v.openFind()
	for _, r := range "clustered" {
		v.HandleKey(keyRune(r))
	}
	v.HandleKey(namedKey(tcell.KeyEnter))
	v.stepStatement(-1)
	v.jumpToMatch(1)
	if v.selectedNode() == nil || len(v.searchSt.matches) != 0 {
		t.Fatal("a stale statement-local search selected a missing operator")
	}
}

// TestSelectNodeSwitchesStatementAndRevealsTheOperator. SelectNode is how a host
// opens a plan at an operator, so it has to land on the right statement (NodeIds
// repeat across a batch) and show the operator in the Tree tab even when an
// ancestor is collapsed — otherwise the details pane names it and the tree
// highlights nothing.
func TestSelectNodeSwitchesStatementAndRevealsTheOperator(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 100, 30)
	if err := v.SetPlanXML(twoStatementPlanXML); err != nil {
		t.Fatal(err)
	}
	if len(v.Plan().Statements) != 2 {
		t.Fatalf("fixture parsed to %d statements, want 2", len(v.Plan().Statements))
	}
	v.setActiveTab(TabTree)
	v.treeSt.collapsed[1] = true // statement 2's Hash Match, the scan's parent

	if !v.SelectNode(1, 2) {
		t.Fatal("SelectNode(1, 2) = false, want the second statement's scan selected")
	}
	if v.stmtIdx != 1 {
		t.Errorf("stmtIdx = %d, want 1", v.stmtIdx)
	}
	if n := v.selectedNode(); n == nil || n.PhysicalOp != "Clustered Index Scan" {
		t.Errorf("selected %v, want the Clustered Index Scan", n)
	}
	if v.treeSt.collapsed[1] {
		t.Error("the scan's collapsed parent was left collapsed, so the Tree tab cannot show it")
	}
	found := false
	for _, r := range v.treeSt.rows {
		found = found || r.node.ID == 2
	}
	if !found {
		t.Error("the Tree tab's rows do not contain the selected operator")
	}
}

// TestSelectNodeRefusesAnOperatorTheStatementLacks — and changes nothing, so a
// stale (statement, node) pair cannot move the view to an unrelated operator.
func TestSelectNodeRefusesAnOperatorTheStatementLacks(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 100, 30)
	if err := v.SetPlanXML(twoStatementPlanXML); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ stmt, id int }{{0, 2}, {2, 0}, {-1, 0}} {
		if v.SelectNode(c.stmt, c.id) {
			t.Errorf("SelectNode(%d, %d) = true, want false", c.stmt, c.id)
		}
		if v.stmtIdx != 0 || v.selectedID != 0 {
			t.Errorf("SelectNode(%d, %d) moved the view to statement %d node %d",
				c.stmt, c.id, v.stmtIdx, v.selectedID)
		}
	}
	if New().SelectNode(0, 0) {
		t.Error("SelectNode on an empty view = true")
	}
}

// A right-click on the operators opens the host's plan menu once per press —
// a held button resends Button2 on every motion — and nowhere else: the XML
// tab's right-click is the editor's.
func TestRightClickOnOperatorsOpensTheHostMenuOncePerPress(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 100, 30)
	v.SetPlan(loadTestPlan(t))
	var at []core.Rect
	v.OnContextMenu = func(x, y int, _ []controls.MenuItem) { at = append(at, core.Rect{X: x, Y: y}) }

	c := v.operators.graphRect
	press := tcell.NewEventMouse(c.X+2, c.Y+1, tcell.Button2, tcell.ModNone)
	v.HandleMouse(press)
	v.HandleMouse(tcell.NewEventMouse(c.X+3, c.Y+1, tcell.Button2, tcell.ModNone)) // held, moved
	v.HandleMouse(tcell.NewEventMouse(c.X+3, c.Y+1, tcell.ButtonNone, tcell.ModNone))
	if len(at) != 1 || at[0].X != c.X+2 || at[0].Y != c.Y+1 {
		t.Fatalf("plan tab: OnContextMenu calls = %v, want one at the press", at)
	}

	v.setActiveTab(TabTree)
	v.HandleMouse(tcell.NewEventMouse(v.operators.surfaceRect.X+1, v.operators.surfaceRect.Y, tcell.Button2, tcell.ModNone))
	v.HandleMouse(tcell.NewEventMouse(v.operators.surfaceRect.X+1, v.operators.surfaceRect.Y, tcell.ButtonNone, tcell.ModNone))
	if len(at) != 2 {
		t.Fatalf("tree tab: OnContextMenu calls = %d, want 2", len(at))
	}

	v.setActiveTab(TabXML)
	v.HandleMouse(tcell.NewEventMouse(v.tabs.Rects().Content.X+1, v.tabs.Rects().Content.Y+1, tcell.Button2, tcell.ModNone))
	if len(at) != 2 {
		t.Error("a right-click in the XML tab opened the plan menu")
	}
}

func TestPlanContextCopyUsesSelectionNotMouseTarget(t *testing.T) {
	for _, tab := range []Tab{TabPlan, TabTree} {
		t.Run(tabLabels[tab], func(t *testing.T) {
			v := newTreeTabView(t)
			v.SetBounds(0, 0, 120, 12)
			v.setActiveTab(tab)
			nodes := v.currentStatement().Nodes()
			target := nodes[len(nodes)-1]
			selected := v.selectedID
			var items []controls.MenuItem
			var copied string
			v.OnCopyRequest = func(text string) { copied = text }
			v.OnContextMenu = func(_, _ int, local []controls.MenuItem) { items = local }
			var x, y int
			if tab == TabTree {
				index := len(v.treeSt.rows) - 1
				vp := v.treeView()
				vp.EnsureVisible(core.Rect{Y: index, W: 1, H: 1})
				x, y = v.operators.surfaceRect.X+1, v.operators.surfaceRect.Y+index-vp.Y
				if vp.Y == 0 {
					t.Fatal("fixture did not scroll the tree")
				}
			} else {
				r := v.graphSt.layout.rects[target.ID]
				vp := v.graphView()
				vp.EnsureVisible(r)
				x, y = v.operators.graphRect.X+r.X-vp.X+1, v.operators.graphRect.Y+r.Y-vp.Y+1
				if vp.X == 0 && vp.Y == 0 {
					t.Fatal("fixture did not pan the graph")
				}
			}
			for _, buttons := range []tcell.ButtonMask{tcell.Button2, tcell.ButtonNone} {
				v.HandleMouse(tcell.NewEventMouse(x, y, buttons, 0))
			}
			if len(items) != 2 || items[0].Label != "Copy Operator Details" ||
				items[1].Label != "Copy Property Value" || items[1].Enabled() {
				t.Fatalf("clicked operator did not provide its copy action: %v", items)
			}
			items[0].Action()
			if copied != formatDetailsText(v.currentStatement().Root, v.currentStatement(), nil, false) || v.selectedID != selected {
				t.Fatal("plan context menu did not copy the existing selection, or right-click moved it")
			}
			stale := items[0].Action
			v.SetPlan(loadTestPlan(t))
			copied = ""
			stale()
			if copied != "" {
				t.Fatal("retired operator menu copied from the old source")
			}
		})
	}
}

func TestFocusTraversalRevealsCollapsedProperties(t *testing.T) {
	for _, tab := range []Tab{TabPlan, TabTree} {
		t.Run(tabLabels[tab], func(t *testing.T) {
			v := newTreeTabView(t)
			v.setActiveTab(tab)
			for _, width := range []int{40, 60, 40} {
				v.SetBounds(0, 0, width, 20)
				focusSide(v, sideSurface)
				visible := width == 60
				r := v.operators.details.Bounds()
				if got := r.W > 0 && r.H > 0; got != visible {
					t.Fatalf("width %d: unexpected Properties bounds %+v", width, r)
				}
				if !v.HandleKey(namedKey(tcell.KeyEnter)) ||
					focusOf(v) != "details" || !v.operators.details.Focused() {
					t.Fatal("Enter did not reveal and focus Properties")
				}
				r = v.operators.details.Bounds()
				if r.W <= 0 || r.H <= 0 {
					t.Fatal("focused Properties is not visible")
				}
				if !v.HandleKey(namedKey(tcell.KeyEscape)) || focusOf(v) != "surface" {
					t.Fatal("Escape did not leave Properties")
				}
				if r := v.operators.details.Bounds(); (r.W > 0 && r.H > 0) != visible {
					t.Fatal("Escape did not restore the surface layout")
				}
			}
		})
	}
}

func TestDistributedToolbarAndNativeOverflow(t *testing.T) {
	v := newTreeTabView(t)
	v.OnExpand = func() {}
	v.currentStatement().Root.Warnings = []string{"Review warning"}
	tools := v.commandTools()
	want := []string{propertiesOpenCommand, findCommand, "Next Warning (1)", openSourceCommand}
	if len(tools.Cells) != len(want) {
		t.Fatalf("toolbar has %d cells, want %d", len(tools.Cells), len(want))
	}
	for i, cell := range tools.Cells {
		if cell.Label != want[i] {
			t.Fatalf("toolbar command %d = %q, want %q", i, cell.Label, want[i])
		}
	}
	v.SetBounds(0, 0, 12, 24)
	r := v.commandTools().More.Rect
	v.HandleMouse(tcell.NewEventMouse(r.X, r.Y, tcell.Button1, 0))
	v.HandleMouse(tcell.NewEventMouse(r.X, r.Y, tcell.ButtonNone, 0))
	if !v.menu.OverlayActive() {
		t.Fatal("native toolbar overflow did not open")
	}
	for _, item := range v.menu.Items() {
		if item.Label == "Actions" || item.Label == "View" || item.Label == "Plan Actions..." {
			t.Fatal("overflow recreated the retired Actions aggregation")
		}
	}
	v.SetPlan(loadTestPlan(t))
	if v.menu.OverlayActive() {
		t.Fatal("replacement source retained toolbar overflow")
	}
}

func TestFocusedViewStripRetainsSelectedTabStyle(t *testing.T) {
	for _, height := range []int{1, 15} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			v := newTreeTabView(t)
			v.setActiveTab(TabXML)
			v.SetBounds(0, 0, 24, height)
			v.tabs.FocusContent(false)
			s := tuikittest.NewScreen(24, 15)
			v.Draw(s)
			segments := v.tabs.BarView().Segments()
			if len(segments) < 3 || v.activeTab() != TabXML {
				t.Fatal("fixture did not retain the selected XML tab")
			}
			_, inactive, _ := s.Get(segments[0][0].X+1, v.tabs.Rects().Tabs.Y)
			_, selected, _ := s.Get(segments[2][0].X+1, v.tabs.Rects().Tabs.Y)
			if inactive == selected {
				t.Fatal("focused strip rendered inactive Plan as selected XML")
			}
		})
	}
}

func TestToolbarOverflowAfterResizeRunsTheIntendedAction(t *testing.T) {
	for _, width := range []int{20, 24, 30} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			v := newTreeTabView(t)
			v.currentStatement().Root.Warnings = []string{"warning"}
			expanded := 0
			v.OnExpand = func() { expanded++ }
			v.SetBounds(0, 0, width, 24)
			s := tuikittest.NewScreen(width, 24)
			v.Draw(s)
			row := v.commandTools()
			r := row.More.Rect
			if r.W == 0 || v.tabs.Tools != row {
				t.Fatal("native TabGroup did not retain the actual overflow ToolRow")
			}
			shown := v.propertiesShown
			v.HandleMouse(tcell.NewEventMouse(r.X, r.Y, tcell.Button1, 0))
			v.HandleMouse(tcell.NewEventMouse(r.X, r.Y, tcell.ButtonNone, 0))
			if !v.menu.OverlayActive() || v.propertiesShown != shown {
				t.Fatal("overflow click changed Properties or failed to open the menu")
			}
			for _, item := range v.menu.Items() {
				if item.Label == openSourceCommand {
					item.Action()
				}
			}
			if expanded != 1 {
				t.Fatal("overflow did not retain the hidden Open Source action")
			}
		})
	}
}

func TestRightClickRemainsRetiredAcrossPlanTransitions(t *testing.T) {
	for _, transition := range []string{"resize", "replacement", "hide"} {
		t.Run(transition, func(t *testing.T) {
			v := newTreeTabView(t)
			v.OnCopyRequest = func(string) {}
			press := func(button tcell.ButtonMask) {
				r := v.operators.surfaceRect
				v.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y, button, 0))
			}
			press(tcell.Button2)
			if !v.menu.OverlayActive() {
				t.Fatal("fixture did not open the operator menu")
			}
			switch transition {
			case "resize":
				v.SetBounds(0, 0, 119, 40)
			case "replacement":
				v.SetPlan(loadTestPlan(t))
			case "hide":
				v.SetActive(false)
				v.SetActive(true)
			}
			if v.menu.OverlayActive() {
				t.Fatal("transition retained the old menu")
			}
			press(tcell.Button2)
			if v.menu.OverlayActive() {
				t.Fatal("retired right press reopened the menu")
			}
			press(tcell.ButtonNone)
			press(tcell.Button2)
			if !v.menu.OverlayActive() {
				t.Fatal("fresh right press did not open the menu after release")
			}
		})
	}
}

func TestOperatorMenuOpensOnEveryContextMenuKey(t *testing.T) {
	for _, ev := range []*tcell.EventKey{
		tcell.NewEventKey(tcell.KeyF10, "", tcell.ModShift),
		tcell.NewEventKey(tcell.KeyMenu, "", tcell.ModNone),
		tcell.NewEventKey(tcell.KeyRune, " ", tcell.ModCtrl),
	} {
		v := newTreeTabView(t)
		v.OnCopyRequest = func(string) {}
		if !v.HandleKey(ev) || !v.menu.OverlayActive() {
			t.Fatalf("%s did not open the operator menu", ev.Name())
		}
	}
}
