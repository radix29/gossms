package tui

import (
	"database/sql/driver"
	"strings"
	"testing"

	"github.com/radix29/gossms/internal/db"
)

// What the tree does after a failover, and which copy Suspend and Resume are
// chosen for.

// agTestRow is the group as an instance called local reads it.
func agTestRow(primary, local string) []driver.Value {
	row := agGroupResponse().rows[0]
	row[15], row[18] = primary, local
	return row
}

// agCopyRow is one database copy, suspended or not.
func agCopyRow(replica string, primary, suspended bool) []driver.Value {
	row := agDatabasesResponse().rows[0]
	row[1], row[2], row[5], row[6], row[10] = "rep-"+replica, replica, primary, primary, suspended
	return row
}

func agCopies(primarySuspended, secondarySuspended bool) fakeResponse {
	r := agDatabasesResponse()
	r.rows = [][]driver.Value{agCopyRow(agPrimary, true, primarySuspended), agCopyRow(agSecondary, false, secondarySuspended)}
	return r
}

// The menu item is this instance's own copy's: with a secondary suspended, the
// primary offered Resume, which reported success and resumed nothing.
func TestAGSuspendIsChosenFromTheLocalCopy(t *testing.T) {
	for _, tt := range []struct {
		name               string
		primary, secondary bool
		wantItem, label    string
	}{
		{"another replica suspended", false, true, "Suspend Data Movement...", "Suspended on " + agSecondary},
		{"this copy suspended", true, false, "Resume Data Movement", "Suspended on " + agPrimary},
		{"both", true, true, "Resume Data Movement", "Suspended on " + agPrimary + ", " + agSecondary},
		{"neither", false, false, "Suspend Data Movement...", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sc, _ := newGConn(t, agGroupResponse(), agCopies(tt.primary, tt.secondary))
			folder := opTestNode(sc, NodeAvailabilityDatabases, "", agFixtureName, "")
			folder.data.AGName = agFixtureName
			nodes, err := loadAvailabilityDatabasesChildren(loaderCtx{ctx: t.Context(), sc: sc}, folder)
			if err != nil || len(nodes) != 1 {
				t.Fatalf("children = %v, %v; want the one database", nodes, err)
			}
			if labels := menuLabels(t, nodes[0]); !slicesContains(labels, tt.wantItem) {
				t.Errorf("menu = %v, want %q", labels, tt.wantItem)
			}
			if got := nodes[0].label; !strings.Contains(got, tt.label) || strings.Contains(got, "Suspended") != (tt.label != "") {
				t.Errorf("label = %q, want it to say %q", got, tt.label)
			}
		})
	}
}

// RESUME acts on one copy, so its status names the copies it left suspended.
func TestAGResumeReportsCopiesStillSuspended(t *testing.T) {
	for _, secondarySuspended := range []bool{true, false} {
		a := newTestApp()
		sc, inst := newGConn(t, fakeResponse{match: "SET HADR RESUME"}, agGroupResponse(), agCopies(false, secondarySuspended))
		node := opTestNode(sc, NodeAvailabilityDatabase, "", "appdb", "")
		node.data.AGName = agFixtureName
		a.resumeAGDatabase(sc, node)
		drainUntil(t, a, func() bool { return !a.progressDialog().Running() && a.statusText != "" }, "the resume to finish")
		if n := len(inst.Statements()); n != 1 {
			t.Fatalf("ran %d statements, want the one RESUME", n)
		}
		if !strings.Contains(a.statusText, "resumed for \"appdb\"") ||
			strings.Contains(a.statusText, "still suspended on "+agSecondary) != secondarySuspended {
			t.Errorf("secondary suspended %v: status = %q", secondarySuspended, a.statusText)
		}
	}
}

// agRoleTree is a loaded tree whose group node was labelled before a failover
// that has since made this instance the primary.
func agRoleTree(t *testing.T) (*App, *db.ServerConn, *explorerNode, *explorerNode) {
	t.Helper()
	a := newTestApp()
	group := agGroupResponse()
	group.rows[0] = agTestRow("moved", "moved") // not the connect-time name
	sc, _ := newGConn(t, group, agReplicasResponse())
	root := a.explorer.AddRoot("server", sc)
	groups := &explorerNode{label: "Availability Groups", data: nodeData{Type: NodeAvailabilityGroups, conn: sc}}
	ag := &explorerNode{label: agFixtureName + " (Secondary)", data: nodeData{Type: NodeAvailabilityGroup, Name: agFixtureName, AGName: agFixtureName, conn: sc}}
	replicas := &explorerNode{label: "Availability Replicas", data: nodeData{Type: NodeAvailabilityReplicas, Name: agFixtureName, AGName: agFixtureName, conn: sc}}
	a.explorer.SetChildren(root, []*explorerNode{groups})
	a.explorer.SetChildren(groups, []*explorerNode{ag})
	a.explorer.SetChildren(ag, []*explorerNode{replicas})
	for _, n := range []*explorerNode{root, groups, ag, replicas} {
		n.Loaded, n.Expanded = true, true
	}
	return a, sc, ag, replicas
}

// The group's own label carries this instance's role and is the folder above's
// to build, so both a failover and a Refresh of the group left it stale.
func TestAGLabelFollowsAFailover(t *testing.T) {
	want := agFixtureName + " (Primary)"

	a, sc, ag, replicas := agRoleTree(t)
	a.reloadAfterFailover(sc, agFixtureName)
	drainUntil(t, a, func() bool { return ag.label == want }, "the label after a failover")
	if ag.Retired() || !ag.Expanded || replicas.Retired() || !replicas.Expanded {
		t.Error("the failover's reload collapsed the group or its replicas")
	}
	drainUntil(t, a, func() bool { return len(replicas.Children) > 0 }, "the replicas folder to reload")

	a, _, ag, _ = agRoleTree(t)
	a.explorer.Reload(ag)
	drainUntil(t, a, func() bool { return ag.label == want && len(ag.Children) == 3 }, "the group's Refresh")
	if ag.Retired() || !ag.Expanded {
		t.Error("the group's Refresh replaced or collapsed it")
	}
}
