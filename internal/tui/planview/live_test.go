package planview

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/vt"
	"github.com/radix29/gossms/internal/showplan"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/theme"
	"github.com/radix29/tuikit/tuikittest"
)

// liveScreen is a mock terminal the size of the views below, so a test can
// read back what a frame drew.
func liveScreen(t *testing.T, w, h int) tcell.Screen {
	t.Helper()
	s, err := tcell.NewTerminfoScreenFromTty(vt.NewMockTerm(vt.MockOptSize{X: vt.Col(w), Y: vt.Row(h)}))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Fini)
	return s
}

// screenLine is row y of s as text, wide glyphs' trailing cells skipped.
func screenLine(s tcell.Screen, y int) string {
	w, _ := s.Size()
	var sb strings.Builder
	for x := 0; x < w; {
		str, _, cw := s.Get(x, y)
		sb.WriteString(str)
		x += max(cw, 1)
	}
	return sb.String()
}

// findOnScreen returns the first cell where text starts, or -1, -1.
func findOnScreen(s tcell.Screen, text string) (int, int) {
	_, h := s.Size()
	for y := range h {
		line := screenLine(s, y)
		if before, _, ok := strings.Cut(line, text); ok {
			return core.DisplayWidth(before), y
		}
	}
	return -1, -1
}

// liveCountersFor gives every operator of p's first statement except the
// root counters — the root left unreported, as Compute Scalars are by the
// DMV. Operators alternate done / running; the running ones sit at half
// their estimate.
func liveCountersFor(p *showplan.Plan) map[int]showplan.LiveCounters {
	st := p.Statements[0]
	m := map[int]showplan.LiveCounters{}
	for i, n := range st.Nodes() {
		if n == st.Root {
			continue
		}
		c := showplan.LiveCounters{NodeID: n.ID, PhysicalOp: n.PhysicalOp, EstRows: 1000, ElapsedMS: 1234, Timed: true}
		if i%2 == 0 {
			c.State, c.Rows = showplan.LiveDone, 1000
		} else {
			c.State, c.Rows = showplan.LiveRunning, 500
		}
		m[n.ID] = c
	}
	return m
}

// TestSetLiveKeepsTheViewAcrossPolls: new counters for the same plan repaint
// without moving the user's tab or selection; the next statement's plan resets
// the selection but keeps the tab; the actual plan arriving leaves live mode.
func TestSetLiveKeepsTheViewAcrossPolls(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 160, 40)
	p := loadTestPlan(t)
	v.SetLive(p, liveCountersFor(p))
	if !v.Live() || v.liveRect.H != 1 {
		t.Fatalf("after SetLive: Live() = %v, liveRect %+v; want live with a progress row", v.Live(), v.liveRect)
	}
	if h := v.graphSt.layout.tiles[0].rect.H; h != graphLiveTileH {
		t.Errorf("live tile height = %d, want %d", h, graphLiveTileH)
	}
	if v.tabs.Rects().Content.Y <= v.liveRect.Y {
		t.Errorf("content starts at row %d, want below progress and metrics rows (%d)", v.tabs.Rects().Content.Y, v.liveRect.Y)
	}

	v.setActiveTab(TabTree)
	for range 2 {
		v.handleTreeTabKey(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	}
	sel := v.selectedID
	v.SetLive(p, liveCountersFor(p))
	if v.activeTab() != TabTree || v.selectedID != sel {
		t.Errorf("a counters update moved the view: tab %v selection %d, want Tree / %d", v.activeTab(), v.selectedID, sel)
	}

	next := loadTestPlan(t)
	v.SetLive(next, nil)
	if v.activeTab() != TabTree {
		t.Errorf("a new statement's plan switched tab to %v, want Tree kept", v.activeTab())
	}
	if v.Plan() != next || v.selectedID != next.Statements[0].Root.ID {
		t.Errorf("new plan: selection %d, want the new root %d", v.selectedID, next.Statements[0].Root.ID)
	}

	v.SetPlan(loadTestPlan(t))
	if v.Live() || v.liveRect != (core.Rect{}) {
		t.Errorf("SetPlan left live mode on: Live() = %v, liveRect %+v", v.Live(), v.liveRect)
	}
	if h := v.graphSt.layout.tiles[0].rect.H; h != graphTileH {
		t.Errorf("tile height after SetPlan = %d, want %d", h, graphTileH)
	}
	if v.activeTab() != TabPlan {
		t.Errorf("the actual plan opened on %v, want Plan as any SetPlan does", v.activeTab())
	}
}

// TestLiveTilesShowRowsOfEstimateByState draws a live frame: a reported
// operator's tile gains its rows-of-estimate line and a state-coloured
// border; the unreported root shows a dash.
func TestLiveTilesShowRowsOfEstimateByState(t *testing.T) {
	const w, h = 300, 60
	s := liveScreen(t, w, h)
	v := New()
	v.SetBounds(0, 0, w, h)
	p := loadTestPlan(t)
	live := liveCountersFor(p)
	v.SetLive(p, live)
	v.Draw(s)

	if x, _ := findOnScreen(s, "Live  "); x < 0 {
		t.Error("no progress row drawn")
	}
	if x, _ := findOnScreen(s, "500 of 1000 (50%)"); x < 0 {
		t.Error("no running tile shows \"500 of 1000 (50%)\"")
	}
	if x, _ := findOnScreen(s, "1000 of 1000 (100%)"); x >= 0 {
		t.Error("a done tile's 19-column figure should have been compacted to fit 18")
	}

	pal := theme.Active()
	var sawRunning, sawDone bool
	for _, tl := range v.graphSt.layout.tiles {
		r := v.operators.graphRect
		x, y := v.graphSt.vp.ToScreen(tl.rect.X, tl.rect.Y)
		if !rectFullyIn(r, core.Rect{X: x, Y: y, W: tl.rect.W, H: tl.rect.H}) || tl.node.ID == v.selectedID {
			continue
		}
		_, st, _ := s.Get(x, y)
		c, ok := live[tl.node.ID]
		switch {
		case !ok:
			t.Errorf("unreported operator %d drawn as a tile other than the selected root", tl.node.ID)
		case c.State == showplan.LiveRunning:
			sawRunning = true
			if st.GetForeground() != pal.Info {
				t.Errorf("running operator %d border %v, want Info", tl.node.ID, st.GetForeground())
			}
		case c.State == showplan.LiveDone:
			sawDone = true
			if st.GetForeground() != pal.Success {
				t.Errorf("done operator %d border %v, want Success", tl.node.ID, st.GetForeground())
			}
		}
		if got := screenLine(s, y+5)[x+1 : x+1+len("—")]; !ok && got != "—" {
			t.Errorf("unreported operator %d rows line %q, want a dash", tl.node.ID, got)
		}
	}
	if !sawRunning || !sawDone {
		t.Fatalf("frame showed running %v, done %v; the fixture should give both on screen", sawRunning, sawDone)
	}
}

func TestLiveTreeInlineRows(t *testing.T) {
	const w, h = 300, 40
	s := liveScreen(t, w, h)
	v := New()
	v.propertiesShown = false
	v.SetBounds(0, 0, w, h)
	p := loadTestPlan(t)
	v.SetLive(p, liveCountersFor(p))
	v.setActiveTab(TabTree)
	v.Draw(s)

	r := v.operators.surfaceRect
	for i, tr := range v.treeSt.rows {
		if i >= r.H {
			break
		}
		c, ok := v.liveFor(tr.node)
		want := v.operatorRowsText(tr.node)
		line := screenLine(s, r.Y+i)
		if !strings.Contains(line, want) {
			t.Errorf("tree row %d (%s): inline metrics %q missing from %q", i, tr.node.PhysicalOp, want, line)
		}
		if ok && !strings.Contains(want, c.State.String()) {
			t.Errorf("row %d does not identify live state", i)
		}
	}
	if x, _ := findOnScreen(s, "Elapsed: "); x < 0 {
		t.Fatal("tree header not drawn")
	} else if _, y := findOnScreen(s, "Elapsed: —"); y < 0 {
		t.Error("tree header shows the in-flight plan's stale elapsed time in live mode, want a dash")
	}

	v.propertiesShown = true
	v.operators.split.SetRatio(0.2)
	v.layout()
	v.Draw(s)
	if v.treeView().MaxX() == 0 {
		t.Error("narrow Tree must allow horizontal access to inline counters")
	}
}

// TestLiveDetailsReplaceTheActualFigures: in live mode the details carry the
// live block and drop the in-flight plan's partial Actual rows/CPU/duration.
func TestLiveDetailsReplaceTheActualFigures(t *testing.T) {
	p := loadTestPlan(t)
	st := p.Statements[0]
	var n *showplan.Node
	for _, c := range st.Nodes() {
		if c.Runtime != nil && c != st.Root {
			n = c
			break
		}
	}
	if n == nil {
		t.Fatal("fixture has no non-root operator with runtime counters")
	}
	live := showplan.LiveCounters{State: showplan.LiveRunning, Rows: 7781283, EstRows: 36000000, ElapsedMS: 898, CPUMS: 870, Threads: 4, Timed: true}
	text := strings.Join(detailLines(n, st, &live, true), "\n")
	for _, want := range []string{"Live State", "running", "7781283 of 36000000 (21%)", "0.898s", "870 ms"} {
		if !strings.Contains(text, want) {
			t.Errorf("live details lack %q:\n%s", want, text)
		}
	}
	for _, gone := range []string{"Actual Rows", "Actual CPU", "Actual Duration"} {
		if strings.Contains(text, gone) {
			t.Errorf("live details still show %q:\n%s", gone, text)
		}
	}
	if !strings.Contains(strings.Join(detailLines(n, st, nil, false), "\n"), "Actual Rows") {
		t.Error("without live counters the Actual figures should be back")
	}
}

func TestLiveDetailsFormRefreshKeepsRowsAndFocus(t *testing.T) {
	for _, tab := range []Tab{TabTree, TabPlan} {
		t.Run(tabLabels[tab], func(t *testing.T) {
			v := newTreeTabView(t)
			p := v.Plan()
			id := v.selectedID
			counters := map[int]showplan.LiveCounters{
				id: {NodeID: id, State: showplan.LiveRunning, Rows: 100, EstRows: 1000},
			}
			v.SetLive(p, counters)
			v.setActiveTab(tab)
			v.SetActive(true)
			row := focusDetailRow(t, v, "Live Rows")
			form := v.operators.details
			s := tuikittest.NewScreen(120, 40)
			v.Draw(s)
			if row.Value() != "100 of 1000 (10%)" || !strings.Contains(rectText(s, form.Bounds()), row.Value()) {
				t.Fatal("initial live value was not rendered")
			}
			counters = map[int]showplan.LiveCounters{
				id: {NodeID: id, State: showplan.LiveRunning, Rows: 800, EstRows: 1000},
			}
			v.SetLive(p, counters)
			v.Draw(s)
			if v.operators.details != form || form.FocusedRow() != row || !form.Focused() {
				t.Fatal("live refresh replaced the Form or lost its focused row")
			}
			if v.SelectedText() != "800 of 1000 (80%)" || !strings.Contains(rectText(s, form.Bounds()), v.SelectedText()) {
				t.Fatal("live refresh did not update rendered and copied values")
			}
			v.SetPlan(p)
			for _, field := range v.detailRows {
				if field == nil {
					continue
				}
				if strings.HasPrefix(field.Label(), "Live ") {
					t.Fatal("final actual plan retained a live field")
				}
			}
		})
	}
}

func TestLiveDetailsReplacementRetiresHeldPress(t *testing.T) {
	for _, origin := range []string{"row", "scrollbar"} {
		t.Run(origin, func(t *testing.T) {
			v := newTreeTabView(t)
			p := v.Plan()
			v.SetLive(p, nil)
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
			old := v.operators.details
			v.selectedNode().Parallel = true
			v.SetLive(p, map[int]showplan.LiveCounters{
				v.selectedID: {NodeID: v.selectedID, State: showplan.LiveRunning, Rows: 100, EstRows: 1000, Threads: 2},
			})
			v.Draw(s)
			if v.operators.details == old || !strings.Contains(rectText(s, v.operators.details.Bounds()), v.selectedNode().PhysicalOp) {
				t.Fatal("additional Threads field did not replace and render operator Form")
			}
			before := rectText(s, v.operators.details.Bounds())
			focused := v.operators.details.FocusedRow()
			x, y := r.Right()-1, r.Bottom()-1
			if origin == "scrollbar" {
				x = r.X + 18
			}
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			v.Draw(s)
			if rectText(s, r) != before || v.operators.details.FocusedRow() != focused {
				t.Fatal("held press acquired a target in the replacement Form")
			}
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			v.Draw(s)
			if rectText(s, r) == before && v.operators.details.FocusedRow() == focused {
				t.Fatal("replacement Form ignored a fresh press after release")
			}
			v.HandleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
			row := focusDetailRow(t, v, "Live Rows")
			v.Draw(s)
			if row.Value() != "100 of 1000 (10%)" || v.SelectedText() != row.Value() ||
				!strings.Contains(rectText(s, r), row.Value()) {
				t.Fatal("replacement Form did not render and copy the new live field")
			}
		})
	}
}

func TestSetLiveWithoutAPlanWaits(t *testing.T) {
	s := liveScreen(t, 80, 10)
	v := New()
	v.SetBounds(0, 0, 80, 10)
	v.SetLive(nil, nil)
	v.Draw(s)
	if x, _ := findOnScreen(s, "Waiting for the running statement's plan"); x < 0 {
		t.Error("no waiting note before the first plan")
	}
	if x, _ := findOnScreen(s, "waiting for operator counters"); x < 0 {
		t.Error("progress row should say it has no counters yet")
	}
}

// C11-1: the progress row draws its bar with tuikit's DrawProgressBarStyled:
// done cells in the success colour, the rest in the border colour, then the
// percentage.
func TestLiveRowDrawsTheTuikitProgressBar(t *testing.T) {
	s := liveScreen(t, 160, 40)
	v := New()
	v.SetBounds(0, 0, 160, 40)
	p := loadTestPlan(t)
	v.SetLive(p, liveCountersFor(p))
	v.Draw(s)
	pal := theme.Active()
	var done, rest bool
	for x := range 60 {
		str, st, _ := s.Get(x, v.liveRect.Y)
		switch str {
		case "█":
			done = true
			if st.GetForeground() != pal.Success {
				t.Errorf("done cell %d fg = %v, want success", x, st.GetForeground())
			}
		case "░":
			rest = true
			if st.GetForeground() != pal.Border {
				t.Errorf("rest cell %d fg = %v, want border", x, st.GetForeground())
			}
		}
	}
	line := screenLine(s, v.liveRect.Y)
	if !done || !rest || !strings.Contains(line, "% ") || !strings.Contains(line, "running") {
		t.Errorf("progress row = %q, want done and rest cells, a percentage and the counts", line)
	}
}

// The host's note replaces the waiting texts: wrapped in full in the content
// area (it is longer than a line) and as a preview on the progress row.
// Leaving live mode drops it.
func TestSetLiveNoteExplainsWhyNothingIsComing(t *testing.T) {
	s := liveScreen(t, 40, 10)
	v := New()
	v.SetBounds(0, 0, 40, 10)
	v.SetLive(nil, nil)
	note := "No live statistics: the server refused the read. The actual plan still arrives."
	v.SetLiveNote(note)
	v.Draw(s)
	if x, _ := findOnScreen(s, "Waiting for the running"); x >= 0 {
		t.Error("the waiting note is still shown under the host's note")
	}
	if !strings.Contains(screenLine(s, v.liveRect.Y), "No live statistics:") {
		t.Errorf("progress row omitted unavailable explanation: %q", screenLine(s, v.liveRect.Y))
	}
	if x, _ := findOnScreen(s, "arrives."); x < 0 {
		t.Error("the note's end is not on screen — it was clipped, not wrapped")
	}

	v.SetPlanXML(twoStatementPlanXML)
	v.SetLive(v.Plan(), nil)
	if v.liveNote != "" {
		t.Errorf("liveNote = %q after leaving live mode, want it cleared", v.liveNote)
	}
}

func TestLiveRowsText(t *testing.T) {
	over := showplan.LiveCounters{State: showplan.LiveRunning, Rows: 8478846, EstRows: 3000}
	capped := showplan.LiveCounters{State: showplan.LiveRunning, Rows: 3000, EstRows: 3000}
	done := showplan.LiveCounters{State: showplan.LiveDone, Rows: 3, EstRows: 10}
	for _, tc := range []struct {
		c    showplan.LiveCounters
		w    int
		want string
	}{
		{over, 100, "8478846 of 3000 (over)"},
		{over, 18, "8.5M of 3000 over"},
		{showplan.LiveCounters{State: showplan.LiveRunning, Rows: 78_812, EstRows: 2926}, 18, "78.8K of 2926 over"},
		{over, 16, "8.5M of 3000"},
		{over, 10, "8.5M"},
		{capped, 18, "3000 of 3000 (99%)"},
		{done, 18, "3 of 10 (100%)"},
		{showplan.LiveCounters{EstRows: 50}, 18, "0 of 50 (0%)"},
	} {
		if got := liveRowsText(tc.c, tc.w); got != tc.want {
			t.Errorf("liveRowsText(%+v, %d) = %q, want %q", tc.c, tc.w, got, tc.want)
		}
	}
}

func TestCompactCount(t *testing.T) {
	for _, tc := range []struct {
		n    int64
		want string
	}{
		{0, "0"}, {9999, "9999"}, {10_000, "10K"}, {12_345, "12.3K"}, {999_499, "999K"},
		{999_500, "1M"}, {36_000_000, "36M"}, {8_478_846, "8.5M"}, {1_500_000_000, "1.5B"},
	} {
		if got := compactCount(tc.n); got != tc.want {
			t.Errorf("compactCount(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

func TestLiveElapsedText(t *testing.T) {
	for ms, want := range map[int64]string{0: "0.000s", 898: "0.898s", 59_999: "59.999s", 61_500: "1m01s", 3_600_000: "60m00s"} {
		if got := liveElapsedText(ms); got != want {
			t.Errorf("liveElapsedText(%d) = %q, want %q", ms, got, want)
		}
	}
}

// TestSetLiveOnTheShownPlan: handing SetLive the plan already on screen still
// enters live mode — the tiles grow their figures line and the progress row
// takes its place.
func TestSetLiveOnTheShownPlan(t *testing.T) {
	v := New()
	v.SetBounds(0, 0, 160, 40)
	p := loadTestPlan(t)
	v.SetPlan(p)
	v.SetLive(p, liveCountersFor(p))
	if v.liveRect.H != 1 || v.graphSt.layout.tiles[0].rect.H != graphLiveTileH {
		t.Errorf("liveRect %+v, tile height %d; want a progress row and %d-row tiles",
			v.liveRect, v.graphSt.layout.tiles[0].rect.H, graphLiveTileH)
	}
}

// An operator lightweight profiling counted but did not time shows dashes,
// not a measured 0.
func TestLiveUntimedShowsDashes(t *testing.T) {
	c := showplan.LiveCounters{State: showplan.LiveRunning, Rows: 5, EstRows: 10}
	v := newTreeTabView(t)
	v.liveOn = true
	v.live = map[int]showplan.LiveCounters{v.selectedID: c}
	if got := v.operatorRowsText(v.selectedNode()); !strings.HasSuffix(got, "—") {
		t.Errorf("inline metrics = %q, want a dash for elapsed", got)
	}
	for _, kv := range liveKVs(c) {
		if (kv.Key == "Live Elapsed" || kv.Key == "Live CPU") && kv.Value != "—" {
			t.Errorf("%s = %q, want —", kv.Key, kv.Value)
		}
	}
	if summarizeLive(map[int]showplan.LiveCounters{1: c}).timed {
		t.Error("summary of untimed counters claims a time")
	}
}
