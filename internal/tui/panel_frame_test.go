package tui

// panel_frame_test.go checks the panels that draw a title row, through
// layout.TitleFrame or a containers.ReportRegions title node: the body bounds
// below the row, and the row's activation.

import (
	"testing"

	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/theme"
)

// checkTitledBodyBounds checks the rect a titled panel gives its body.
func checkTitledBodyBounds(t *testing.T, p layout.Panel, body func() core.Rect) {
	t.Helper()
	for _, tc := range []struct {
		name string
		w, h int
		want core.Rect
	}{
		{"normal", 40, 10, core.Rect{X: 3, Y: 6, W: 40, H: 9}},
		{"one row", 40, 1, core.Rect{X: 3, Y: 6, W: 40}},
		{"no rows", 40, 0, core.Rect{X: 3, Y: 5, W: 40}},
		{"no columns", 0, 10, core.Rect{X: 3, Y: 6, H: 9}},
		{"restored", 40, 10, core.Rect{X: 3, Y: 6, W: 40, H: 9}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p.SetBounds(3, 5, tc.w, tc.h)
			if got := body(); got != tc.want {
				t.Errorf("body bounds = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestTitleFramedPanelsGiveBodiesNoNegativeSize(t *testing.T) {
	a := newTestApp()
	qp := NewQueryPanel(a, "Query")
	t.Cleanup(qp.Close)
	t.Run("query", func(t *testing.T) { checkTitledBodyBounds(t, qp, qp.splitter.Bounds) })
	t.Run("query editor", func(t *testing.T) { checkTitledBodyBounds(t, qp, qp.editor.Bounds) })
	plan := loadTestPlan(t)
	pc := NewPlanComparePanel(a, "Compare", plan, plan)
	t.Run("compare", func(t *testing.T) { checkTitledBodyBounds(t, pc, pc.split.Bounds) })
	pp := readyPicturePanel(t, a, 40, 10)
	t.Run("picture", func(t *testing.T) {
		checkTitledBodyBounds(t, pp, func() core.Rect {
			r := pp.toolRect
			if pp.viewRect.Y != r.Y+r.H || pp.viewRect.W != r.W || pp.viewRect.H < 0 {
				t.Errorf("picture view %+v does not follow its toolbar %+v", pp.viewRect, r)
			}
			r.H += pp.viewRect.H
			return r
		})
	})
	qs := NewQueryStorePanel(a, nil, "db", "Query Store")
	t.Cleanup(qs.Close)
	for h := range 3 {
		qs.SetBounds(3, 5, 40, h)
		if r := qs.chartSplit.Bounds(); r.H != 0 || r.W != 40 {
			t.Errorf("Query Store at height %d gave its charts %+v", h, r)
		}
	}
}

// TestTitleFramedPanelsLightTitleWithPanelFocus checks the titles the panels
// now draw through TitleFrame follow App focus, and QueryPanel's follows only
// its editor.
func TestTitleFramedPanelsLightTitleWithPanelFocus(t *testing.T) {
	a, s := newStatusTestApp(t, 140, 35)
	plan := loadTestPlan(t)
	qp := NewQueryPanel(a, "Query")
	t.Cleanup(qp.Close)
	for _, tc := range []struct {
		name string
		p    layout.Panel
	}{
		{"query", qp},
		{"compare", NewPlanComparePanel(a, "Compare", plan, plan)},
		{"picture", readyPicturePanel(t, a, 40, 10)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a.jumpToPanel(a.panels.AddPanel(tc.p))
			a.focusPanels()
			a.layoutAll()
			a.draw()
			var r core.Rect
			switch p := tc.p.(type) {
			case *QueryPanel:
				r = p.frame.Bounds()
			case *PlanComparePanel:
				r = p.rect
			case *PicturePanel:
				r = p.frame.Bounds()
			}
			if s.StyleAt(r.X+1, r.Y) != theme.StyleTitleActive() {
				t.Fatalf("focused %s panel title is not active", tc.name)
			}
			if qp, ok := tc.p.(*QueryPanel); ok {
				qp.resultsFocused = true
				a.draw()
				if s.StyleAt(r.X+1, r.Y) != theme.StyleTitleInactive() {
					t.Fatal("query title stayed active with the results focused")
				}
				qp.resultsFocused = false
			}
			a.focusExplorer()
			a.draw()
			if s.StyleAt(r.X+1, r.Y) != theme.StyleTitleInactive() {
				t.Fatalf("%s panel title stayed active with Explorer focused", tc.name)
			}
		})
	}
}

func TestConnectionTitledPanelsPlaceBodiesBelowTheirHeader(t *testing.T) {
	a := newTestApp()
	sc, _ := newGConn(t)
	rm := NewReplicationMonitorPanel(a, sc)
	defer rm.Close()
	xe := NewXEventViewer(a, sc, xeProfilerKinds[0].session, "", true)
	t.Cleanup(xe.Close)
	db := NewDetailBrowser("Details")
	embedded := NewDetailBrowser("Embedded")
	embedded.setEmbedded(true)
	for _, tc := range []struct {
		name   string
		p      layout.Panel
		header func() int
		body   func() core.Rect
	}{
		// The replication title row, then its tool row, sit above the grids.
		{"replication", rm, func() int { return 2 }, rm.splits[0].Bounds},
		{"xevent", xe, func() int {
			if xe.profiler {
				return 1
			}
			return 0
		}, xe.frame.Body},
		{"details", db, func() int { return 1 }, db.grid.Bounds},
		{"embedded details", embedded, func() int { return 0 }, embedded.grid.Bounds},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, h := range []int{10, 2, 1, 0, 10} {
				tc.p.SetBounds(3, 5, 40, h)
				rows := min(tc.header(), h)
				want := core.Rect{X: 3, Y: 5 + rows, W: 40, H: h - rows}
				if got := tc.body(); got.H < 0 || got.Y != want.Y || got.H > want.H {
					t.Errorf("height %d: body %+v, want within %+v", h, got, want)
				}
			}
		})
	}
	xe.setProfiler(true)
	xe.SetBounds(3, 5, 40, 10)
	if b := xe.frame.Body(); b.Y != 6 || b.H != 9 {
		t.Fatalf("a Profiler viewer kept its body under the header: %+v", b)
	}
}
