package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/db"
)

// A distributed group's primary and replicas are the names of groups. Every
// path that follows a primary took them for servers.

const agDistName = "dist"

// agDistributedResponses is a distributed group over ag_a (primary) and ag_b,
// read from an instance of ag_a.
func agDistributedResponses() []fakeResponse {
	g := agGroupResponse()
	row := g.rows[0]
	row[1], row[2], row[3], row[4], row[5] = agDistName, "", "", "NONE", ""
	row[6], row[7], row[8] = int64(0), int64(0), int64(0)
	row[12], row[15] = true, "ag_a"
	r := agDropMembers("ag_a", "PRIMARY", "ag_a", "ag_b")
	dbs := agDatabasesResponse()
	dbs.rows = nil
	return []fakeResponse{g, r, dbs}
}

func newAGDistributed(t *testing.T) (*db.ServerConn, *gFake) {
	t.Helper()
	orig := agPeer
	t.Cleanup(func() { agPeer = orig })
	agPeer = func(_ *db.ServerConn, _ context.Context, server string) (*db.ServerConn, error) {
		t.Errorf("opened a connection to %q, which is a group", server)
		return nil, &db.PeerNotRegisteredError{}
	}
	return newGConnWith(t, func(i *gosmotest.Info) { i.HADREnabled = true }, agDistributedResponses()...)
}

func TestDistributedAGTreeIsReadLocallyAndReadOnly(t *testing.T) {
	sc, _ := newAGDistributed(t)
	l := loaderCtx{ctx: context.Background(), sc: sc}
	load := func(n *explorerNode) []*explorerNode {
		t.Helper()
		children, err := childLoaders[n.data.Type](l, n)
		if err != nil {
			t.Fatalf("expanding %q: %v", n.label, err)
		}
		return children
	}

	groups := load(l.node("Availability Groups", NodeAvailabilityGroups, "", "", ""))
	if len(groups) != 1 || groups[0].label != "dist (Distributed)" {
		t.Fatalf("groups = %v, want one labelled dist (Distributed)", groups)
	}
	withheld := func(n *explorerNode, items ...string) {
		t.Helper()
		labels := menuLabels(t, n)
		for _, item := range items {
			if !slices.Contains(labels, item+" [disabled]") {
				t.Errorf("menu of %q = %v, want %q disabled", n.label, labels, item)
			}
		}
	}
	withheld(groups[0], "Add Database...", "Add Replica...", "Add Listener...", "Delete Availability Group...", "Properties...")
	for _, item := range (&App{}).contextMenuItemsForNode(groups[0]) {
		if item.Label == "Properties..." && item.Note != "distributed group" {
			t.Errorf("Properties note = %q, want the reason", item.Note)
		}
	}

	folders := load(groups[0])
	withheld(folders[0], "Add Replica...")
	withheld(folders[1], "Add Database...")
	withheld(folders[2], "Add Listener...")

	replicas := load(folders[0])
	if len(replicas) != 2 {
		t.Fatalf("replicas = %d nodes, want the two groups and no note about an unreachable primary", len(replicas))
	}
	withheld(replicas[1], "Fail Over to This Replica...", "Force Failover to This Replica...", "Remove Replica from Group...")
}

func TestDistributedAGWritesAreRefusedAndDashboardReadsLocally(t *testing.T) {
	sc, f := newAGDistributed(t)
	ctx := context.Background()

	if _, err := agOnPrimary(ctx, sc, agDistName); err == nil || !strings.Contains(err.Error(), "distributed") {
		t.Errorf("agOnPrimary = %v, want a refusal naming the distributed group", err)
	}

	d := &AGDashboard{conn: sc, agName: agDistName}
	snap, err := d.read(ctx)
	if err != nil || snap.followed || len(snap.replicas) != 2 {
		t.Fatalf("dashboard = %+v, %v, want both replicas read locally", snap, err)
	}
	d.snap = snap
	if !strings.Contains(d.note(), "Distributed group") {
		t.Errorf("dashboard note = %q, want it to say what the replicas are", d.note())
	}
	all, err := (&AGDashboard{conn: sc}).readAllGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if row := agGroupRows(all.groups)[0]; row[0] != "dist (Distributed)" || row[6] != "" {
		t.Errorf("all-groups row = %q, want it marked distributed, with no issue", row)
	}

	ag, err := sc.Server.AvailabilityGroupByName(ctx, agDistName)
	if err != nil {
		t.Fatal(err)
	}
	drop, err := resolveAGDrop(ctx, sc, ag)
	if err != nil || drop.refusal == "" || drop.ag != nil {
		t.Errorf("delete = %+v, %v, want it refused", drop, err)
	}
	if w := f.Statements(); len(w) != 0 {
		t.Errorf("wrote %q", w)
	}
}
