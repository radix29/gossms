package tui

import (
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

// Every panel with more than one focus stop picks its entry stop by Tab
// direction; App finds it only through core.FocusEntrant, so a panel losing
// the method silently enters wherever it last left off.
var (
	_ core.FocusEntrant = (*AGDashboard)(nil)
	_ core.FocusEntrant = (*DetailBrowser)(nil)
	_ core.FocusEntrant = (*PlanComparePanel)(nil)
	_ core.FocusEntrant = (*QueryStorePanel)(nil)
	_ core.FocusEntrant = (*ReplicationMonitorPanel)(nil)
)

// TestTabFromExplorerEntersPanelByDirection leaves each multi-grid panel at one
// end and comes back from Object Explorer at the other: a panel that kept its
// last selection would re-enter at the stop it left from.
func TestTabFromExplorerEntersPanelByDirection(t *testing.T) {
	tab := tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone)
	backtab := tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModNone)
	for _, kind := range []string{"compare", "query-store", "replication"} {
		t.Run(kind, func(t *testing.T) {
			a := newTestApp()
			a.menuBar = controls.NewMenuBar()
			var first, last func() bool
			var stops int
			switch kind {
			case "compare":
				plan := mustParsePlan(t, comparePlanXML("IX_date", 10, 1))
				p := NewPlanComparePanel(a, "Compare", plan, plan)
				a.panels.AddPanel(p)
				first, last, stops = func() bool { return !p.regions.Selected() }, p.regions.Selected, 2
			case "query-store":
				p := NewQueryStorePanel(a, nil, "appdb", "")
				a.panels.AddPanel(p)
				first = func() bool { return p.regions.Selected() == qsFocusReport }
				last = func() bool { return p.regions.Selected() == qsFocusPlans }
				stops = 2
			case "replication":
				p := NewReplicationMonitorPanel(a, nil)
				a.panels.AddPanel(p)
				first = func() bool { return p.regions.Selected() == rmFocusPubs }
				last = func() bool { return p.regions.Selected() == rmFocusActions }
				stops = int(rmFocusCount)
			}
			a.panels.SetBounds(0, 0, 120, 60)
			for range 2 {
				// Out forward through the last stop, back in reversed: the last stop.
				a.focusExplorer()
				a.handleKey(tab)
				if a.focus != focusOnPanels || !first() {
					t.Fatal("Tab from Explorer did not enter the first stop")
				}
				for range stops {
					a.handleKey(tab)
				}
				if a.focus != focusOnExplorer {
					t.Fatal("Tab past the last stop did not return to Explorer")
				}
				a.handleKey(backtab)
				if a.focus != focusOnPanels || !last() {
					t.Fatal("Shift+Tab from Explorer did not enter the last stop")
				}
				// Out reversed through the first stop, back in forward: the first.
				for range stops {
					a.handleKey(backtab)
				}
				if a.focus != focusOnExplorer {
					t.Fatal("Shift+Tab past the first stop did not return to Explorer")
				}
				a.handleKey(tab)
				if a.focus != focusOnPanels || !first() {
					t.Fatal("Tab from Explorer re-entered at the stop Shift+Tab left from")
				}
			}
		})
	}
}
