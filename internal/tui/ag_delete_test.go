package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"

	"github.com/radix29/gosmo/gosmotest"
	"github.com/radix29/gossms/internal/db"
)

// Delete Availability Group runs one statement whose reach depends on the
// connection it goes to, so every case here asserts which of the two instances
// received the DROP, not only that one did.

const agDropStmt = "DROP AVAILABILITY GROUP [" + agFixtureName + "]"

// agDropGroup is the group read as one instance answers it.
func agDropGroup(id, cluster, primary string) fakeResponse {
	r := agGroupResponse()
	r.rows[0][0], r.rows[0][4], r.rows[0][15] = id, cluster, primary
	return r
}

// agDropMembers is the replica list as one instance answers it; local is that
// instance, with the role it reports for itself.
func agDropMembers(local, role string, names ...string) fakeResponse {
	r := agReplicasResponse()
	r.rows = nil
	for _, n := range names {
		row := agReplicaRow("rep-"+n, n, "ASYNCHRONOUS_COMMIT", "MANUAL", "NO", "MANUAL", "", 10, 50, "")
		row[14] = n == local
		if n == local {
			row[15] = role
		}
		r.rows = append(r.rows, row)
	}
	return r
}

// agDropPair is two instances: "removed", the tree's connection, and "live",
// the primary its entry names.
type agDropPair struct {
	a             *App
	sc            *db.ServerConn
	node          *explorerNode
	removed, live *gFake
	peerErr       error
}

func newAGDropPair(t *testing.T, removed, live []fakeResponse) *agDropPair {
	t.Helper()
	named := func(name string) func(*gosmotest.Info) {
		return func(i *gosmotest.Info) { i.Name = name }
	}
	p := &agDropPair{a: newTestApp()}
	p.sc, p.removed = newGConnWith(t, named("removed"), removed...)
	peer, liveFake := newGConnWith(t, named("live"), live...)
	p.live = liveFake
	orig := agPeer
	t.Cleanup(func() { agPeer = orig })
	agPeer = func(_ *db.ServerConn, _ context.Context, server string) (*db.ServerConn, error) {
		if server != "live" {
			t.Errorf("connected to %q, want the primary the entry names", server)
		}
		return peer, p.peerErr
	}
	p.node = opTestNode(p.sc, NodeAvailabilityGroup, "", agFixtureName, "")
	p.node.data.AGName = agFixtureName
	return p
}

// ask opens the question and returns its text.
func (p *agDropPair) ask(t *testing.T) string {
	t.Helper()
	p.a.deleteAvailabilityGroup(p.sc, p.node)
	drainUntil(t, p.a, p.a.confirmTypedDialog().Visible, "the delete confirmation")
	return p.a.confirmTypedDialog().Message()
}

// confirm types the group's name and waits for the outcome on the status line.
func (p *agDropPair) confirm(t *testing.T, wantStatus string) {
	t.Helper()
	d := p.a.confirmTypedDialog()
	for _, r := range agFixtureName {
		d.HandleKey(tcell.NewEventKey(tcell.KeyRune, string(r), tcell.ModNone))
	}
	d.HandleKey(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	drainUntil(t, p.a, func() bool { return !p.a.progressDialog().Running() && p.a.statusText != "" }, "the delete to finish")
	if !strings.Contains(p.a.statusText, wantStatus) {
		t.Errorf("status = %q, want it to contain %q", p.a.statusText, wantStatus)
	}
}

func (p *agDropPair) assertDrops(t *testing.T, onRemoved, onLive bool) {
	t.Helper()
	for _, c := range []struct {
		name string
		f    *gFake
		want bool
	}{{"the connected instance", p.removed, onRemoved}, {"the primary", p.live, onLive}} {
		var want []string
		if c.want {
			want = []string{agDropStmt}
		}
		if got := c.f.Statements(); !slices.Equal(got, want) {
			t.Errorf("%s ran %q, want %q", c.name, got, want)
		}
	}
}

var agDropOK = fakeResponse{match: "DROP AVAILABILITY GROUP"}

// staleSide is what an instance removed from the group still answers.
func staleSide(cluster string) []fakeResponse {
	return []fakeResponse{agDropOK, agDropGroup("ag-1", cluster, "live"), agDropMembers("removed", "SECONDARY", "live", "removed")}
}

func liveSide(cluster string, members ...string) []fakeResponse {
	return []fakeResponse{agDropOK, agDropGroup("ag-1", cluster, "live"), agDropMembers("live", "PRIMARY", members...)}
}

// The shipped bug: the removed instance's entry names the old primary, and
// Delete followed it and dropped the live group, leaving the entry behind.
func TestDeletingAStaleAGEntryLeavesTheLiveGroup(t *testing.T) {
	noGroup := agDropGroup("", "", "")
	noGroup.rows = nil
	otherGroup := agDropGroup("ag-2", "NONE", "live")
	movedOn := agDropGroup("ag-1", "NONE", "third")
	tests := []struct {
		name    string
		cluster string
		live    []fakeResponse
		peerErr error
		why     string
	}{
		{"not listed", "NONE", liveSide("NONE", "live", "third"), nil, "no longer a replica"},
		{"not listed, external", "EXTERNAL", liveSide("EXTERNAL", "live"), nil, "no longer a replica"},
		{"group gone", "NONE", []fakeResponse{noGroup}, nil, "no longer has the group"},
		{"group gone, WSFC", "WSFC", []fakeResponse{noGroup}, nil, "no longer has the group"},
		{"another group of that name", "NONE", []fakeResponse{otherGroup, agDropMembers("live", "PRIMARY", "live", "removed")}, nil, "a different one"},
		{"primary moved on", "NONE", []fakeResponse{movedOn, agDropMembers("live", "SECONDARY", "live", "removed")}, nil, "no longer the primary"},
		{"primary unreachable", "NONE", nil, errors.New("dial timeout"), "dial timeout"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newAGDropPair(t, staleSide(tt.cluster), tt.live)
			p.peerErr = tt.peerErr
			msg := p.ask(t)
			for _, want := range []string{"only removed's entry", tt.why} {
				if !strings.Contains(msg, want) {
					t.Errorf("confirmation = %q, want it to contain %q", msg, want)
				}
			}
			p.confirm(t, "removed's entry")
			p.assertDrops(t, true, false)
		})
	}
}

func TestDeletingAnAGFromAMemberRunsOnThePrimary(t *testing.T) {
	p := newAGDropPair(t, staleSide("NONE"), liveSide("NONE", "live", "removed"))
	if msg := p.ask(t); !strings.Contains(msg, "runs on the primary, live") || !strings.Contains(msg, "keeps its own entry") {
		t.Errorf("confirmation = %q, want it to name the primary and the entries left on secondaries", msg)
	}
	p.confirm(t, "deleted")
	p.assertDrops(t, false, true)
}

// The primary role comes from the replica's own state too: through a listener,
// Server.Name() is the instance connected to before a failover, and a "local"
// delete there would drop the whole group.
func TestDeletingAnAGOnThePrimaryNeverClaimsToBeLocal(t *testing.T) {
	p := newAGDropPair(t, []fakeResponse{agDropOK, agDropGroup("ag-1", "NONE", "newname"),
		agDropMembers("newname", "PRIMARY", "newname", "removed")}, nil)
	if msg := p.ask(t); !strings.Contains(msg, "ends the group for every replica") {
		t.Errorf("confirmation = %q, want the whole-group question", msg)
	}
	p.confirm(t, "deleted")
	p.assertDrops(t, true, false)
}

// Under WSFC a DROP on any node can reach the whole cluster, so a "local" delete
// is not offered while the group may still exist.
func TestDeletingAnAGUnderWSFCRefusesTheLocalForm(t *testing.T) {
	tests := []struct {
		name    string
		cluster string
		peerErr error
	}{
		{"unreachable", "WSFC", errors.New("dial timeout")},
		{"unreachable, before 2017", "", errors.New("dial timeout")},
		{"not listed", "WSFC", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newAGDropPair(t, staleSide(tt.cluster), liveSide(tt.cluster, "live"))
			p.peerErr = tt.peerErr
			p.a.deleteAvailabilityGroup(p.sc, p.node)
			drainUntil(t, p.a, p.a.alertDialog().Visible, "the refusal")
			if p.a.confirmTypedDialog().Visible() {
				t.Error("a confirmation is open behind the refusal")
			}
			p.assertDrops(t, false, false)
		})
	}
}

// The answer is to the question asked: if the instance was removed while it was
// open, the whole-group delete must not become a local one, nor the reverse.
func TestDeletingAnAGStopsWhenTheAnswerChanged(t *testing.T) {
	tests := []struct {
		name          string
		before, after []string
	}{
		{"removed meanwhile", []string{"live", "removed"}, []string{"live"}},
		{"rejoined meanwhile", []string{"live"}, []string{"live", "removed"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newAGDropPair(t, staleSide("NONE"), liveSide("NONE", tt.before...))
			p.ask(t)
			p.live.Rescript(liveSide("NONE", tt.after...))
			p.confirm(t, "nothing was deleted")
			p.assertDrops(t, false, false)
		})
	}
}
