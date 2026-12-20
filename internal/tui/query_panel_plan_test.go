package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	mssql "github.com/microsoft/go-mssqldb"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/gossms/internal/tui/planview"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

// testPlanXML is the small synthetic single-line ShowPlanXML fixture also
// used by internal/showplan's own tests (internal/showplan/testdata/
// estimated_plan.xml) — one statement, no runtime info, valid enough for
// planview.PlanView.SetPlanXML to parse successfully.
const testPlanXML = `<?xml version="1.0" encoding="utf-8"?><ShowPlanXML xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" Version="1.599" Build="17.0.4055.5" xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan"><BatchSequence><Batch><Statements><StmtSimple StatementCompId="1" StatementEstRows="5" StatementId="1" StatementOptmLevel="FULL" StatementSubTreeCost="0.0065" StatementText="SELECT TOP (5) [DoctorID], [FirstName], [LastName] FROM [HealthClinic].[dbo].[Doctors] ORDER BY [LastName]" StatementType="SELECT" QueryHash="0x1122334455667788"><StatementSetOptions ANSI_NULLS="true" ANSI_PADDING="true" ANSI_WARNINGS="true" ARITHABORT="true" CONCAT_NULL_YIELDS_NULL="true" NUMERIC_ROUNDABORT="false" QUOTED_IDENTIFIER="true" /><QueryPlan DegreeOfParallelism="1" CachedPlanSize="32" CompileTime="4" CompileCPU="4" CompileMemory="256"><MemoryGrantInfo SerialRequiredMemory="512" SerialDesiredMemory="512" GrantedMemory="512" MaxUsedMemory="0" /><RelOp AvgRowSize="60" EstimateCPU="0.0000012" EstimateIO="0" EstimateRebinds="0" EstimateRewinds="0" EstimatedExecutionMode="Row" EstimateRows="5" LogicalOp="Top" NodeId="0" Parallel="false" PhysicalOp="Top" EstimatedTotalSubtreeCost="0.0065"><OutputList><ColumnReference Database="[HealthClinic]" Schema="[dbo]" Table="[Doctors]" Alias="[Doctors]" Column="DoctorID" /><ColumnReference Database="[HealthClinic]" Schema="[dbo]" Table="[Doctors]" Alias="[Doctors]" Column="FirstName" /><ColumnReference Database="[HealthClinic]" Schema="[dbo]" Table="[Doctors]" Alias="[Doctors]" Column="LastName" /></OutputList><Top RowCount="false" IsPercent="false" WithTies="false"><TopExpression><ScalarOperator ScalarString="(5)"><Const ConstValue="(5)" /></ScalarOperator></TopExpression><RelOp AvgRowSize="60" EstimateCPU="0.0001" EstimateIO="0.05" EstimateRebinds="0" EstimateRewinds="0" EstimatedExecutionMode="Row" EstimateRows="409" EstimatedRowsRead="409" LogicalOp="Clustered Index Scan" NodeId="1" Parallel="false" PhysicalOp="Clustered Index Scan" EstimatedTotalSubtreeCost="0.0064" TableCardinality="409"><OutputList><ColumnReference Database="[HealthClinic]" Schema="[dbo]" Table="[Doctors]" Alias="[Doctors]" Column="DoctorID" /><ColumnReference Database="[HealthClinic]" Schema="[dbo]" Table="[Doctors]" Alias="[Doctors]" Column="FirstName" /><ColumnReference Database="[HealthClinic]" Schema="[dbo]" Table="[Doctors]" Alias="[Doctors]" Column="LastName" /></OutputList><Warnings><ColumnsWithNoStatistics><ColumnReference Column="LastName" /></ColumnsWithNoStatistics></Warnings><IndexScan Ordered="true" ScanDirection="FORWARD" ForcedIndex="false" ForceScan="false" NoExpandHint="false" Storage="RowStore"><DefinedValues><DefinedValue><ColumnReference Database="[HealthClinic]" Schema="[dbo]" Table="[Doctors]" Alias="[Doctors]" Column="DoctorID" /></DefinedValue></DefinedValues><Object Database="[HealthClinic]" Schema="[dbo]" Table="[Doctors]" Index="[PK_Doctors]" Alias="[Doctors]" IndexKind="Clustered" Storage="RowStore" /></IndexScan></RelOp></Top></RelOp></QueryPlan></StmtSimple></Statements></Batch></BatchSequence></ShowPlanXML>`

// testPlanResult returns a successful query.ExecuteEstimatedPlan-shaped
// Result: one captured plan document, no errors.
func testPlanResult() *query.Result {
	return &query.Result{PlanXML: []string{testPlanXML}}
}

func TestPlanStripFocusRecoversAfterResultsCollapse(t *testing.T) {
	a, _ := newStatusTestApp(t, 150, 40)
	q := NewQueryPanel(a, "Query")
	t.Cleanup(q.Close)
	a.jumpToPanel(a.panels.AddPanel(q))
	q.setEstimatedPlan(testPlanResult(), false)
	a.focusPanels()
	a.layoutAll()
	q.setResultsFocused(true)
	a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", 0))
	a.handleKey(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
	a.draw()
	view := q.planView
	if !q.resultsHasFocus() || !view.Focused() || view.FocusedClipboardTarget() != nil {
		t.Fatal("fixture did not focus the native PlanView strip")
	}
	for range 12 {
		a.handleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModCtrl))
		if view.Bounds().H == 1 {
			break
		}
	}
	if view.Bounds().H != 1 {
		t.Fatalf("native splitter did not leave only the view strip: %v", view.Bounds())
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyRight, "", 0))
	q.splitter.SetRatio(0.5)
	q.layoutChildren()
	r := view.Bounds()
	s := core.NewBuffer(150, 40)
	view.Draw(s)
	var content strings.Builder
	for row := r.Y; row < r.Bottom(); row++ {
		content.WriteString(s.Row(row))
		content.WriteByte('\n')
	}
	if !strings.Contains(content.String(), "[-]") {
		t.Fatal("collapsed results lost keyboard navigation to the Tree view")
	}
}

// TestSetEstimatedPlanSuccessInstallsPlan confirms a successful fetch
// replaces any Results tabs with exactly Execution Plan + Messages, selects
// the plan tab, and clears p.result.
func TestSetEstimatedPlanSuccessInstallsPlan(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.setEstimatedPlan(testPlanResult(), false)

	if qp.result != nil {
		t.Errorf("result = %v, want nil after a successful plan fetch", qp.result)
	}
	if !qp.planTabActive() {
		t.Errorf("planTabActive() = false after a successful plan fetch, want true")
	}
	tabs := qp.resultTabs()
	if len(tabs) != 2 || tabs[0] != "Execution Plan" || tabs[1] != "Messages" {
		t.Errorf("resultTabs() = %v, want [Execution Plan Messages]", tabs)
	}
	if qp.tabs.ActiveIndex() != 0 {
		t.Errorf("activeTab = %d, want 0 (Execution Plan)", qp.tabs.ActiveIndex())
	}
	if qp.planView.Plan() == nil {
		t.Errorf("planView.Plan() = nil, want the parsed plan")
	}
}

// TestSetEstimatedPlanReplacesExistingResults confirms an existing set of
// Results tabs is dropped once a plan is shown — "delete results if
// exists" is the explicit requirement this feature was built for.
func TestSetEstimatedPlanReplacesExistingResults(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.setResult(newTestResult(2, false), false)
	if len(qp.resultTabs()) != 3 {
		t.Fatalf("setup: resultTabs() = %v, want 3 entries before the plan fetch", qp.resultTabs())
	}

	qp.setEstimatedPlan(testPlanResult(), false)

	if qp.result != nil {
		t.Errorf("result = %v, want nil — Results tabs should be dropped", qp.result)
	}
	tabs := qp.resultTabs()
	if len(tabs) != 2 || tabs[0] != "Execution Plan" || tabs[1] != "Messages" {
		t.Errorf("resultTabs() = %v, want [Execution Plan Messages]", tabs)
	}
}

func TestSetEstimatedPlanReleasesPreviousResultData(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[failed], func(t *testing.T) {
			qp := NewQueryPanel(newTestApp(), "Query")
			t.Cleanup(qp.Close)
			res := newTestResult(1, false)
			res.PlanXML = []string{testPlanXML}
			qp.setResult(res, false)
			previousPlan := qp.planView
			qp.results.SortByColumn(0)
			qp.SetResultsMode(ResultsModeText)
			qp.SetResultsMode(ResultsModeGrid)
			if qp.results.SourceRow(0) < 0 || qp.resultsText.Text() == "" || qp.sorts.result != res {
				t.Fatal("fixture did not retain the old grid, text and sort data")
			}
			next := testPlanResult()
			if failed {
				next = &query.Result{Messages: []query.Message{{Text: "failed", IsError: true}}}
			}
			qp.setEstimatedPlan(next, false)
			if qp.results.SourceRow(0) >= 0 || qp.results.Data().Rows != nil {
				t.Fatal("an estimated-plan result retained the previous hidden grid source")
			}
			if qp.resultsText.Text() != "" || qp.textMemo.lines != nil ||
				qp.sorts.result != nil || len(qp.sorts.byTab) != 0 || qp.sortRunKey.result != nil {
				t.Fatal("an estimated-plan result retained the previous text or sort data")
			}
			if !failed && qp.planView != previousPlan {
				t.Fatal("retiring query data replaced the reusable plan control")
			}
		})
	}
}

// TestSetEstimatedPlanFetchErrorShowsInMessages confirms a capture failure
// (e.g. a syntax error surfaced through the driver) lands on the Messages
// tab with the same "Msg N, Level L..." formatting query.Execute itself
// uses, not the plan view — and that the Messages tab is now the panel's
// only tab (no stale/empty "Execution Plan" tab alongside it).
func TestSetEstimatedPlanFetchErrorShowsInMessages(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	res := &query.Result{Messages: query.ErrorMessages(mssql.Error{
		Number:  208,
		State:   1,
		Class:   16,
		LineNo:  4,
		Message: "Invalid object name 'foo'.",
	})}

	qp.setEstimatedPlan(res, false)

	if !qp.onMessagesTab() {
		t.Fatalf("onMessagesTab() = false after a fetch error, want true (Messages selected)")
	}
	tabs := qp.resultTabs()
	if len(tabs) != 1 || tabs[0] != "Messages" {
		t.Errorf("resultTabs() = %v, want [Messages] only — no stale Execution Plan tab", tabs)
	}
	if qp.tabs.ActiveIndex() != 0 {
		t.Errorf("activeTab = %d, want 0 (Messages, the only tab)", qp.tabs.ActiveIndex())
	}
	if qp.planView != nil {
		t.Errorf("planView = %v, want nil after a fetch error", qp.planView)
	}
	if len(qp.messageErrorLines) != 2 {
		t.Fatalf("messageErrorLines = %v, want 2 entries", qp.messageErrorLines)
	}
	if want := "Msg 208, Level 16, State 1, Line 4"; qp.messages.Text() == "" || qp.messages.Text()[:len(want)] != want {
		t.Errorf("messages.Text() = %q, want it to start with %q", qp.messages.Text(), want)
	}
}

// TestSetEstimatedPlanCancelledShowsFriendlyMessage confirms a cancelled
// fetch shows "Query was cancelled by user." instead of the raw wrapped
// context error, on the (only) Messages tab.
func TestSetEstimatedPlanCancelledShowsFriendlyMessage(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")

	qp.setEstimatedPlan(&query.Result{}, true)

	if qp.tabs.ActiveIndex() != 0 {
		t.Errorf("activeTab = %d, want 0 (Messages, the only tab)", qp.tabs.ActiveIndex())
	}
	if got := qp.messages.Text(); got != "Query was cancelled by user." {
		t.Errorf("messages.Text() = %q, want %q", got, "Query was cancelled by user.")
	}
	if a.statusText != "Query cancelled" {
		t.Errorf("status = %q, want %q", a.statusText, "Query cancelled")
	}
}

func TestSetEstimatedPlanEmptyResultIsInformational(t *testing.T) {
	for _, docs := range [][]string{
		nil,
		{`<ShowPlanXML Version="1.599"><BatchSequence><Batch><Statements /></Batch></BatchSequence></ShowPlanXML>`},
	} {
		t.Run(fmt.Sprintf("documents=%d", len(docs)), func(t *testing.T) {
			a := newTestApp()
			qp := NewQueryPanel(a, "Query")
			t.Cleanup(qp.Close)
			qp.setEstimatedPlan(testPlanResult(), false)
			res := &query.Result{PlanXML: docs}
			qp.setEstimatedPlan(res, false)
			if res.HasErrors() || qp.planView != nil || !qp.onMessagesTab() ||
				len(qp.resultTabs()) != 1 || qp.messages.Text() != "No execution plan was returned." ||
				a.statusText != "No estimated execution plan was returned" {
				t.Fatalf("empty estimated plan was not explained normally: errors=%v tabs=%v messages=%q status=%q",
					res.HasErrors(), qp.resultTabs(), qp.messages.Text(), a.statusText)
			}
		})
	}
}

// TestSetEstimatedPlanSuccessDespiteCancelFlag pins down cancelled/success
// precedence: like query.Execute's own res/cancelled split, a plan that did
// come back is still installed and shown even if the fetch raced a cancel
// signal.
func TestSetEstimatedPlanSuccessDespiteCancelFlag(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")

	qp.setEstimatedPlan(testPlanResult(), true)

	if !qp.planTabActive() {
		t.Errorf("planTabActive() = false, want true — a successful plan must still show even if cancelled raced true")
	}
	if qp.tabs.ActiveIndex() != 0 {
		t.Errorf("activeTab = %d, want 0 (Execution Plan)", qp.tabs.ActiveIndex())
	}
}

// TestSetEstimatedPlanSuccessClearsStaleMessages confirms a successful
// fetch after a previous failure clears the old error out of Messages —
// otherwise switching to Messages afterward would show stale content that
// renderActiveTab (a no-op in plan mode) would never refresh.
func TestSetEstimatedPlanSuccessClearsStaleMessages(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.setEstimatedPlan(&query.Result{Messages: query.ErrorMessages(errors.New("boom"))}, false)
	if qp.messages.Text() == "" {
		t.Fatalf("setup: messages.Text() empty after a fetch error")
	}

	qp.setEstimatedPlan(testPlanResult(), false)

	if qp.messages.Text() != "" {
		t.Errorf("messages.Text() = %q after a successful fetch, want empty", qp.messages.Text())
	}
	if len(qp.messageErrorLines) != 0 {
		t.Errorf("messageErrorLines = %v, want empty", qp.messageErrorLines)
	}
}

// TestSetEstimatedPlanReusesPlanView confirms repeated plan fetches reuse
// the same *planview.PlanView instance (so its OnStatus wiring survives)
// rather than recreating it every time.
func TestSetEstimatedPlanReusesPlanView(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.setEstimatedPlan(testPlanResult(), false)
	first := qp.planView

	qp.setEstimatedPlan(testPlanResult(), false)

	if qp.planView != first {
		t.Errorf("planView pointer changed across two successful fetches, want the same instance reused")
	}
}

func TestHostedPlanHoverSurvivesEditorFocusedDraw(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query")
	t.Cleanup(qp.Close)
	qp.setEstimatedPlan(testPlanResult(), false)
	plan := qp.planView.Plan()
	plan.Statements[0].Root.Predicate = strings.Repeat("Name LIKE N'Clinic%' OR ", 9) +
		"VisitID > 0 /* HOVER_PREVIEW_END */"
	qp.planView.SetPlan(plan)
	const width, height = 120, 70
	qp.SetBounds(0, 0, width, height)
	qp.SetActive(true)
	qp.setResultsFocused(true)
	clickPlanViewTab(t, qp.planView, "Tree", qp.HandleMouse)
	qp.setResultsFocused(false)
	if !qp.editorHasFocus() || qp.FocusedClipboardTarget() != qp.editor {
		t.Fatal("fixture did not establish the SQL editor's keyboard and clipboard ownership")
	}

	s := core.NewBuffer(width, height)
	qp.DrawContent(s)
	if strings.Contains(strings.Join(s.Rows(), "\n"), "HOVER_PREVIEW_END") {
		t.Fatal("fixture needs a clipped Predicate")
	}
	x, y := -1, -1
	for row := range height {
		line := s.Row(row)
		if strings.Contains(line, "Predicate") {
			at := strings.Index(line, "Name")
			if at < 0 {
				t.Fatalf("no visible Predicate value on %q", line)
			}
			x, y = core.DisplayWidth(line[:at]), row
			break
		}
	}
	if x < 0 {
		t.Fatal("Predicate was not drawn")
	}
	qp.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	qp.Draw(s)
	if !strings.Contains(strings.Join(s.Rows(), "\n"), "HOVER_PREVIEW_END") {
		t.Fatal("normal hosted drawing lost the passive property preview")
	}
	if !qp.editorHasFocus() || qp.planView.Focused() || qp.FocusedClipboardTarget() != qp.editor {
		t.Fatal("passive hover transferred keyboard focus from the SQL editor")
	}
	for _, r := range []core.Rect{qp.editor.Bounds(), qp.tabs.Rects().Tabs, qp.tabs.Rects().Footer} {
		if r.W <= 0 || r.H <= 0 {
			t.Fatal("fixture needs an editor, strip and footer")
		}
		qp.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
		qp.Draw(s)
		qp.HandleMouse(tcell.NewEventMouse(r.X, r.Y, tcell.ButtonNone, tcell.ModNone))
		qp.Draw(s)
		if strings.Contains(strings.Join(s.Rows(), "\n"), "HOVER_PREVIEW_END") {
			t.Errorf("passive preview survived leaving the plan for %+v", r)
		}
	}
}

func TestHostedPlanPreservesPanAcrossResultsTabs(t *testing.T) {
	for _, tab := range []string{"Plan", "Tree"} {
		t.Run(tab, func(t *testing.T) {
			a := newTestApp()
			qp := NewQueryPanel(a, "Query")
			t.Cleanup(qp.Close)
			qp.setEstimatedPlan(testPlanResult(), false)
			plan := qp.planView.Plan()
			parent := plan.Statements[0].Root.Children[0]
			for id := range 26 {
				child := new(showplan.Node{ID: id + 2, PhysicalOp: "Index Scan", LogicalOp: "Index Scan"})
				parent.Children = []*showplan.Node{child}
				parent = child
			}
			qp.planView.SetPlan(plan)
			const width, height = 90, 30
			qp.SetBounds(0, 0, width, height)
			qp.SetActive(true)
			qp.setResultsFocused(true)
			clickPlanViewTab(t, qp.planView, tab, qp.HandleMouse)
			frame := func() string {
				s := core.NewBuffer(width, height)
				qp.DrawContent(s)
				return strings.Join(s.Rows(), "\n")
			}
			initial := frame()
			stmt, operator := qp.planView.SelectedOperator()
			r := qp.planView.Bounds()
			wheel := tcell.WheelRight
			if tab == "Tree" {
				wheel = tcell.WheelDown
			}
			for range 5 {
				qp.HandleMouse(tcell.NewEventMouse(r.X+1, r.Y+3, wheel, tcell.ModNone))
			}
			panned := frame()
			if panned == initial {
				t.Fatal("fixture did not pan away from the initial viewport")
			}
			qp.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
			if !qp.onMessagesTab() || qp.planView.Bounds().W != 0 {
				t.Fatal("paging did not hide the hosted plan")
			}
			qp.HandleKey(tcell.NewEventKey(tcell.KeyPgUp, "", tcell.ModCtrl))
			if !qp.planTabActive() {
				t.Fatal("paging did not return to the hosted plan")
			}
			if gotStmt, gotOperator := qp.planView.SelectedOperator(); gotStmt != stmt || gotOperator != operator {
				t.Fatal("panning or paging changed the selected operator")
			}
			if got := frame(); got != panned {
				t.Fatalf("returning to the plan changed its panned viewport:\nbefore:\n%s\nafter:\n%s", panned, got)
			}
		})
	}
}

func TestHostedPlanRightClickAfterReleaseOnAnotherTab(t *testing.T) {
	for _, tab := range []string{"Plan", "Tree"} {
		t.Run(tab, func(t *testing.T) {
			a, _ := newStatusTestApp(t, 160, 40)
			qp := NewQueryPanel(a, "Query")
			t.Cleanup(qp.Close)
			a.jumpToPanel(a.panels.AddPanel(qp))
			a.focusPanels()
			qp.setEstimatedPlan(testPlanResult(), false)
			a.layoutAll()
			qp.setResultsFocused(true)
			clickPlanViewTab(t, qp.planView, tab, qp.HandleMouse)
			opens := 0
			openMenu := qp.planView.OnContextMenu
			qp.planView.OnContextMenu = func(x, y int, items []controls.MenuItem) {
				opens++
				openMenu(x, y, items)
			}
			r := qp.planView.Bounds()
			press := tcell.NewEventMouse(r.X+1, r.Y+3, tcell.Button2, tcell.ModNone)
			a.handleMouse(press)
			a.modals.Sync()
			if opens != 1 {
				t.Fatal("initial right press did not open the plan context menu")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
			a.modals.Sync()
			a.handleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
			if !qp.onMessagesTab() {
				t.Fatal("paging did not select Messages while the right button was held")
			}
			a.handleMouse(tcell.NewEventMouse(r.X+1, r.Y+3, tcell.ButtonNone, tcell.ModNone))
			a.handleKey(tcell.NewEventKey(tcell.KeyPgUp, "", tcell.ModCtrl))
			if !qp.planTabActive() {
				t.Fatal("paging did not return to the plan")
			}
			a.handleMouse(press)
			a.modals.Sync()
			if opens != 2 {
				t.Fatalf("first fresh right press opened the menu %d times, want 2 total", opens)
			}
			a.handleMouse(press)
			if opens != 2 {
				t.Fatal("holding the right button reopened the plan context menu")
			}
			a.handleMouse(tcell.NewEventMouse(r.X+1, r.Y+3, tcell.ButtonNone, tcell.ModNone))
			a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
			a.modals.Sync()
		})
	}
}

func TestHostedPlanRightClickAfterReleaseUnderAppMenu(t *testing.T) {
	for _, tab := range []string{"Plan", "Tree"} {
		t.Run(tab, func(t *testing.T) {
			a, _ := newStatusTestApp(t, 160, 40)
			qp := NewQueryPanel(a, "Query")
			t.Cleanup(qp.Close)
			a.jumpToPanel(a.panels.AddPanel(qp))
			a.focusPanels()
			qp.setEstimatedPlan(testPlanResult(), false)
			a.layoutAll()
			qp.setResultsFocused(true)
			clickPlanViewTab(t, qp.planView, tab, qp.HandleMouse)
			opens := 0
			openMenu := qp.planView.OnContextMenu
			qp.planView.OnContextMenu = func(x, y int, items []controls.MenuItem) {
				opens++
				openMenu(x, y, items)
			}
			r := qp.planView.Bounds()
			press := tcell.NewEventMouse(r.X+1, r.Y+3, tcell.Button2, tcell.ModNone)
			a.handleMouse(press)
			a.modals.Sync()
			a.handleMouse(tcell.NewEventMouse(r.X+1, r.Y+3, tcell.ButtonNone, tcell.ModNone))
			a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
			a.modals.Sync()
			if !qp.resultsHasFocus() || !qp.planView.Focused() || opens != 1 {
				t.Fatal("the plan did not remain visible and focused after dismissing its menu")
			}
			a.handleMouse(press)
			a.modals.Sync()
			if opens != 2 {
				t.Fatalf("stationary fresh right press opened the menu %d times, want 2 total", opens)
			}
			a.handleMouse(tcell.NewEventMouse(r.X+1, r.Y+3, tcell.ButtonNone, tcell.ModNone))
			a.handleKey(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
			a.modals.Sync()
		})
	}
}

func TestHostedPlanRestoresInnerFocusAcrossResultsTabs(t *testing.T) {
	for _, mode := range []string{"Plan", "Tree", "Summary"} {
		t.Run(mode, func(t *testing.T) {
			a, screen := newStatusTestApp(t, 160, 70)
			qp := NewQueryPanel(a, "Query")
			t.Cleanup(qp.Close)
			a.jumpToPanel(a.panels.AddPanel(qp))
			a.focusPanels()
			qp.setEstimatedPlan(testPlanResult(), false)
			a.layoutAll()
			qp.setResultsFocused(true)
			clickPlanViewTab(t, qp.planView, mode, qp.HandleMouse)
			summary := mode == "Summary"
			a.draw()
			label := "Physical Operator"
			if summary {
				label = "Cost %"
			}
			x, y, found := screen.Find(label)
			if !found {
				t.Fatalf("fixture did not draw %s", label)
			}
			if summary {
				x, y = x+1, y+2
			} else {
				x += core.DisplayWidth("Physical Operator") + 1
			}
			for _, buttons := range []tcell.ButtonMask{tcell.Button1, tcell.ButtonNone} {
				a.handleMouse(tcell.NewEventMouse(x, y, buttons, tcell.ModNone))
			}
			a.draw()
			style := screen.StyleAt(x, y)
			stmt, operator := qp.planView.SelectedOperator()
			text := qp.planView.SelectedText()
			target := a.activeClipboardTarget()
			if !summary && text != "Top" {
				t.Fatalf("fixture did not focus the Physical Operator row: %q", text)
			}
			if summary && (text == "" || strings.Contains(text, "\n")) {
				t.Fatal("fixture did not focus a native Summary cell")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
			a.draw()
			if !qp.onMessagesTab() || qp.planView.Focused() || any(a.activeClipboardTarget()) != qp.messages {
				t.Fatal("hidden plan retained effective keyboard or clipboard ownership")
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyPgUp, "", tcell.ModCtrl))
			a.draw()
			if !qp.planTabActive() || target == nil || a.activeClipboardTarget() != target {
				t.Fatal("paging did not restore the plan's actual inner clipboard owner")
			}
			if summary {
				if got := qp.planView.SelectedText(); got != text || screen.StyleAt(x, y) != style {
					t.Error("returning to the plan lost the native Summary cell and focus")
				}
			} else {
				if got := qp.planView.SelectedText(); got != text {
					t.Errorf("returning to the plan changed the copied property from %q to %q", text, got)
				}
				if screen.StyleAt(x, y) != style {
					t.Error("returning to the plan lost the focused property's styling")
				}
			}
			a.handleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
			if !summary {
				for range 2 {
					a.handleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
				}
				if got := qp.planView.SelectedText(); !strings.HasSuffix(got, "%") || strings.Contains(got, "\n") {
					t.Errorf("Down did not navigate to the property Cost row: %q", got)
				}
			}
			if gotStmt, gotOperator := qp.planView.SelectedOperator(); gotStmt != stmt || gotOperator != operator {
				t.Fatal("Down changed the operator instead of navigating the retained inner owner")
			}
		})
	}
}

func TestHostedPlanUsesNativeSummarySortInsteadOfHiddenTreeShortcuts(t *testing.T) {
	a, screen := newStatusTestApp(t, 160, 70)
	qp := NewQueryPanel(a, "Query")
	t.Cleanup(qp.Close)
	a.jumpToPanel(a.panels.AddPanel(qp))
	a.focusPanels()
	result := testPlanResult()
	result.PlanXML[0] = strings.ReplaceAll(testPlanXML, `="0.0065"`, `="0.1"`)
	qp.setEstimatedPlan(result, false)
	a.layoutAll()
	qp.setResultsFocused(true)
	clickPlanViewTab(t, qp.planView, "Tree", qp.HandleMouse)
	a.draw()
	x, y, found := screen.Find("Physical Operator")
	if !found {
		t.Fatal("fixture did not draw operator properties")
	}
	x += core.DisplayWidth("Physical Operator") + 1
	for _, buttons := range []tcell.ButtonMask{tcell.Button1, tcell.ButtonNone} {
		a.handleMouse(tcell.NewEventMouse(x, y, buttons, tcell.ModNone))
	}
	a.draw()
	style := screen.StyleAt(x, y)
	stmt, operator := qp.planView.SelectedOperator()
	if qp.planView.SelectedText() != "Top" {
		t.Fatal("fixture did not focus the Physical Operator row")
	}
	for _, key := range []string{"r", "c", "t", "o", "p", "n", "N", "1", "2", "3"} {
		a.handleKey(tcell.NewEventKey(tcell.KeyRune, key, tcell.ModNone))
		a.draw()
		if qp.planView.SelectedText() != "Top" || screen.StyleAt(x, y) != style {
			t.Errorf("retired %s changed property ownership", key)
		}
	}
	clickPlanViewTab(t, qp.planView, "Summary", qp.HandleMouse)
	a.draw()
	sortX, sortY, found := screen.Find("Cost %")
	if !found || !strings.Contains(screen.Row(sortY+2), "Top") {
		t.Fatalf("the actual native Summary header or first ranked operator is absent:\n%s", screen.Snapshot())
	}
	for _, first := range []string{"Clustered Index Scan", "Top"} {
		for _, buttons := range []tcell.ButtonMask{tcell.Button1, tcell.ButtonNone} {
			a.handleMouse(tcell.NewEventMouse(sortX, sortY, buttons, tcell.ModNone))
		}
		a.draw()
		if !strings.Contains(screen.Row(sortY+2), first) {
			t.Errorf("native header sort did not put %s first", first)
		}
	}
	if gotStmt, gotOperator := qp.planView.SelectedOperator(); gotStmt != stmt || gotOperator != operator {
		t.Fatal("sorting Summary changed the committed operator")
	}
}

func TestHostedPlanCopyFallsBackWhenPropertiesAreUnavailable(t *testing.T) {
	a, screen := newStatusTestApp(t, 160, 70)
	qp := NewQueryPanel(a, "Query")
	t.Cleanup(qp.Close)
	a.jumpToPanel(a.panels.AddPanel(qp))
	a.focusPanels()
	qp.setEstimatedPlan(testPlanResult(), false)
	a.layoutAll()
	qp.setResultsFocused(true)
	clickPlanViewTab(t, qp.planView, "Plan", qp.HandleMouse)
	a.draw()
	operatorText := qp.planView.SelectedText()
	operatorTarget := a.activeClipboardTarget()
	if !strings.Contains(operatorText, "\n") {
		t.Fatal("fixture did not provide full-operator copy")
	}
	x, y, found := screen.Find("Physical Operator")
	if !found {
		t.Fatal("fixture did not draw operator properties")
	}
	x += core.DisplayWidth("Physical Operator") + 1
	for _, buttons := range []tcell.ButtonMask{tcell.Button1, tcell.ButtonNone} {
		a.handleMouse(tcell.NewEventMouse(x, y, buttons, tcell.ModNone))
	}
	a.draw()
	style := screen.StyleAt(x, y)
	stmt, operator := qp.planView.SelectedOperator()
	if !qp.planView.HasSelection() || qp.planView.SelectedText() != "Top" {
		t.Fatal("fixture did not focus the Physical Operator row for copy")
	}
	for range 30 {
		a.handleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModCtrl))
	}
	a.draw()
	if r := qp.planView.Bounds(); r.W <= 0 || r.H != 4 {
		t.Fatalf("splitter did not leave the outer Plan page available with four rows: %v", r)
	}
	if _, _, found := screen.Find("Physical Operator"); found {
		t.Fatal("splitter did not make the inner property Form unavailable")
	}
	target := a.activeClipboardTarget()
	if target == nil || target != operatorTarget || !qp.planView.Focused() || !target.HasSelection() || !target.CanCopy() {
		t.Fatal("available Plan page lost its full-operator clipboard target")
	}
	if got := target.SelectedText(); got != operatorText {
		t.Errorf("unavailable property remained the copy owner: %q, want full operator %q", got, operatorText)
	}
	for range 30 {
		a.handleKey(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModCtrl))
	}
	a.draw()
	x, y, found = screen.Find("Physical Operator")
	if !found || qp.planView.SelectedText() != operatorText {
		t.Fatal("growing Results did not retain the repaired surface clipboard owner")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	a.draw()
	if !found || qp.planView.SelectedText() != "Top" ||
		screen.StyleAt(x+core.DisplayWidth("Physical Operator")+1, y) != style {
		t.Fatal("growing Results did not restore the saved property copy and highlight")
	}
	for range 3 {
		a.handleKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	}
	if got := qp.planView.SelectedText(); !strings.HasSuffix(got, "%") || strings.Contains(got, "\n") {
		t.Errorf("growing Results did not restore property-row navigation: %q", got)
	}
	if gotStmt, gotOperator := qp.planView.SelectedOperator(); gotStmt != stmt || gotOperator != operator {
		t.Fatal("splitter/copy restoration changed the selected operator")
	}
}

func TestHiddenPlanDoesNotTrackDetailHover(t *testing.T) {
	for _, mode := range []string{"estimated/messages", "actual/messages", "actual/results"} {
		t.Run(mode, func(t *testing.T) {
			a := newTestApp()
			qp := NewQueryPanel(a, "Query 1")
			planTab := 0
			if strings.HasPrefix(mode, "actual/") {
				res := newTestResult(1, false)
				res.PlanXML = []string{testPlanXML}
				qp.setResult(res, false)
				planTab = 1
				qp.tabs.SetActiveIndex(planTab)
			} else {
				qp.setEstimatedPlan(testPlanResult(), false)
			}
			plan := qp.planView.Plan()
			plan.Statements[0].Root.Predicate = strings.Repeat("Name LIKE N'Clinic%' OR ", 9) +
				"VisitID > 0 /* HOVER_PREVIEW_END */"
			qp.planView.SetPlan(plan)
			const width, height = 120, 70
			qp.SetBounds(0, 0, width, height)
			qp.SetActive(true)
			qp.setResultsFocused(true)
			clickPlanViewTab(t, qp.planView, "Tree", qp.HandleMouse)

			s := core.NewBuffer(width, height)
			qp.DrawContent(s)
			x, y := -1, -1
			for row := range height {
				line := s.Row(row)
				if strings.Contains(line, "Predicate") {
					at := strings.Index(line, "Name")
					if at < 0 {
						t.Fatalf("no visible Predicate value on %q", line)
					}
					x, y = core.DisplayWidth(line[:at]), row
					break
				}
			}
			if x < 0 {
				t.Fatal("Operator Details Predicate was not drawn")
			}
			if strings.Contains(strings.Join(s.Rows(), "\n"), "HOVER_PREVIEW_END") {
				t.Fatal("fixture needs a clipped Predicate value")
			}
			hasTooltip := func() bool {
				b := core.NewBuffer(width, height)
				qp.planView.DrawOverlay(b)
				return strings.Contains(strings.Join(b.Rows(), "\n"), "HOVER_PREVIEW_END")
			}
			hover := tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone)
			qp.HandleMouse(hover)
			if !hasTooltip() {
				t.Fatal("visible plan did not show a detail tooltip")
			}
			otherTab := qp.messagesTabIndex()
			if mode == "actual/results" {
				otherTab = 0
			}
			qp.tabs.SetActiveIndex(otherTab)
			qp.HandleMouse(hover)
			qp.tabs.SetActiveIndex(planTab)
			if hasTooltip() {
				t.Fatal("hover over another results tab armed a tooltip in the hidden plan")
			}
			qp.HandleMouse(hover)
			if !hasTooltip() {
				t.Fatal("returning to the plan must still allow fresh hover")
			}
		})
	}
}

// TestSetResultAfterPlanRevertsToResultsTabs confirms a normal query
// execution after a plan was shown drops the plan and reverts the response
// area back to Results/Messages — the mutual-exclusion half of the
// contract (setEstimatedPlan clears p.result; setResult clears p.planView).
func TestSetResultAfterPlanRevertsToResultsTabs(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	qp.setEstimatedPlan(testPlanResult(), false)
	if !qp.planTabActive() {
		t.Fatalf("setup: planTabActive() = false after a plan fetch")
	}

	qp.setResult(newTestResult(1, false), false)

	if qp.planView != nil {
		t.Errorf("planView = %v, want nil after a normal Execute", qp.planView)
	}
	tabs := qp.resultTabs()
	if len(tabs) != 2 || tabs[0] != "Results" || tabs[1] != "Messages" {
		t.Errorf("resultTabs() = %v, want [Results Messages]", tabs)
	}
}

// TestSetEstimatedPlanNoPlanReturnedShowsInMessages covers a fetch that
// reports no error but also returns no plan XML at all (e.g. a script that
// only contains non-SELECT statements SQL Server didn't showplan) — this
// must still land on a reachable Messages tab, not a dead end.
func TestSetEstimatedPlanNoPlanReturnedShowsInMessages(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")

	qp.setEstimatedPlan(&query.Result{}, false)

	if !qp.onMessagesTab() {
		t.Fatalf("onMessagesTab() = false, want true — an empty result must still be reachable")
	}
	if qp.planView != nil {
		t.Errorf("planView = %v, want nil when no plan was returned", qp.planView)
	}
	if qp.messages.Text() == "" {
		t.Errorf("messages.Text() empty, want an explanation for the missing plan")
	}
}

// TestRunEstimatedPlanGuards confirms the three early-return guards in
// runEstimatedPlan behave like runQuery's: empty text, no connection, and
// an already-executing panel all no-op instead of starting a fetch.
func TestRunEstimatedPlanGuards(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")

	qp.runEstimatedPlan("", 0)
	if qp.resultsNotice != "No query to execute" {
		t.Errorf("resultsNotice = %q, want %q for empty text", qp.resultsNotice, "No query to execute")
	}

	qp.editor.SetText("SELECT 1")
	qp.runEstimatedPlan(qp.editor.Text(), 0)
	if qp.resultsNotice != "Not connected — use File > Connect" {
		t.Errorf("resultsNotice = %q, want the not-connected notice", qp.resultsNotice)
	}
	if qp.executing {
		t.Errorf("executing = true, want false when not connected")
	}

	qp.conn = &db.ServerConn{Opts: config.Connection{Server: "fake"}}
	qp.session = new(query.Session)
	qp.executing = true
	qp.runEstimatedPlan("SELECT 1", 0)
	if a.statusText != "A query is already executing in this panel" {
		t.Errorf("status = %q, want the already-executing notice", a.statusText)
	}
}

// A plan view's XML tab ends on its horizontal scrollbar. In the Live
// Execution Plan panel the frame's bottom is the next row, so the track is ░;
// in a query panel's Live Query Statistics / Execution Plan tab it is the
// results status row, so ─ as on Messages (docs/ui-rules.md § Panels).
func TestPlanViewXMLTrackFollowsWhatIsBelow(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query 1")
	for _, tc := range []struct {
		name       string
		v          *planview.PlanView
		track, not string
	}{
		{"query panel", qp.newPlanView(), "─", "░"},
		{"live plan panel", newLivePlanPanel(a, nil, 57).planView, "░", "─"},
	} {
		const w, h = 40, 8
		tc.v.SetBounds(0, 0, w, h)
		if err := tc.v.SetPlanXML(testPlanXML); err != nil {
			t.Fatal(err)
		}
		clickPlanViewTab(t, tc.v, "XML", tc.v.HandleMouse)
		b := core.NewBuffer(w, h)
		tc.v.Draw(b)
		if line := b.Row(h - 1); !strings.Contains(line, tc.track) || strings.Contains(line, tc.not) {
			t.Errorf("%s: XML tab's last row %q, want a %s track", tc.name, line, tc.track)
		}
	}
}
