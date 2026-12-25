package tui

import "testing"

// An index's own statistic is dropped and created with its index only (Msg
// 3739): Delete and the CREATE and DROP scripts are withheld, in the tree and the
// Details pane, and Update Statistics is not.
func TestAnIndexOwnedStatisticWithholdsDeleteAndScripts(t *testing.T) {
	sc, _ := newGConn(t)
	for _, owned := range []bool{false, true} {
		n := &explorerNode{data: nodeData{Type: NodeStatistic, DBName: "appdb", Schema: "dbo", TableName: "Orders",
			Name: "IX_Orders", IndexOwned: owned, conn: sc}}
		a := &App{}
		for _, it := range a.objectOpsMenuItems(n) {
			if want := it.Label != "Delete..." || !owned; itemEnabled(it) != want {
				t.Errorf("owned %v: %s enabled = %v, want %v", owned, it.Label, !want, want)
			}
		}
		for _, it := range a.scriptMenuItems(n)[0].Sub {
			if want := it.Label == statisticUpdateVerb.label || !owned; itemEnabled(it) != want {
				t.Errorf("owned %v: %s enabled = %v, want %v", owned, it.Label, !want, want)
			}
		}
		item := gateDeleteSelection(a.objectOpsMenuItems(n)[1], sc, []nodeData{n.data})
		if itemEnabled(item) == owned {
			t.Errorf("owned %v: the Details pane's Delete enabled = %v", owned, !owned)
		}
	}
}

// A trigger's rights are its table's: nothing can be granted on the trigger.
func TestATriggersOpsAreGatedOnItsTable(t *testing.T) {
	sc := objectProbedConn(t, "appdb", []string{"Sales.Orders"}, nil)
	for table, want := range map[string]bool{"Orders": true, "Customers": false} {
		n := &explorerNode{data: nodeData{Type: NodeTrigger, DBName: "appdb", Schema: "Sales", TableName: table, Name: "tr", conn: sc}}
		for _, it := range (&App{}).objectOpsMenuItems(n) {
			if itemEnabled(it) != want {
				t.Errorf("%s on a trigger of %s: enabled = %v, want %v", it.Label, table, !want, want)
			}
		}
	}
}
