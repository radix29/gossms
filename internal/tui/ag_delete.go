package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
)

// ag_delete.go deletes an availability group: everywhere, through its primary,
// or only this instance's entry for it.
//
// The two are one statement, DROP AVAILABILITY GROUP, told apart by where it
// runs. An instance removed from a group keeps an entry still naming the old
// primary, so following primary_replica, as every other membership change does,
// dropped the live group and left the stale entry behind. Only the primary's
// own replica list says whether this instance is still a member.

// agPeer opens a connection to another replica; a variable so tests can stand
// in a primary without a dial.
var agPeer = (*db.ServerConn).Peer

// agDrop is where deleting a group from one connection runs and what it
// reaches, resolved before the question is asked.
type agDrop struct {
	// ag is the group on the connection the DROP goes to.
	ag *gosmo.AvailabilityGroup

	// primary names the instance the DROP removes the whole group from; empty
	// when only the connected instance's entry goes.
	primary string

	// why says why a local-only delete is what is offered.
	why string

	// refusal, when set, is why neither form is offered; ag is then nil.
	refusal string

	// peerErr is why the primary could not be connected to, for
	// offerPeerConnect.
	peerErr error
}

// sameAs reports whether d still does what asked's confirmation said.
func (d agDrop) sameAs(asked agDrop) bool {
	return d.refusal == "" && strings.EqualFold(d.primary, asked.primary) &&
		// A local-only delete names the connected instance, which a listener can
		// move while the question is open.
		(d.primary != "" || strings.EqualFold(agLocalName(d.ag), agLocalName(asked.ag)))
}

// resolveAGDrop decides what deleting local, the group as sc sees it, may do.
func resolveAGDrop(ctx context.Context, sc *db.ServerConn, local *gosmo.AvailabilityGroup) (agDrop, error) {
	if local.IsDistributed {
		return agDrop{refusal: agDistributedRefusal(local.Name) + "."}, nil
	}
	here := agLocalName(local)
	replicas, err := local.Replicas(ctx)
	if err != nil {
		return agDrop{}, err
	}
	// The replica's own role as well as IsLocalPrimary, which compares names: a
	// primary mistaken for a member would have its live group dropped by a
	// "local" delete.
	isPrimary := local.IsLocalPrimary()
	for _, r := range replicas {
		isPrimary = isPrimary || r.IsLocal && r.Role == gosmo.ReplicaPrimary
	}
	if isPrimary {
		return agDrop{ag: local, primary: cmp.Or(local.PrimaryReplicaServerName, here)}, nil
	}

	primary := local.PrimaryReplicaServerName
	if primary == "" {
		return agLocalDrop(local, fmt.Sprintf("%s cannot see a primary for the group", here), nil), nil
	}
	unreadable := func(err error) (agDrop, error) {
		// Superseded, not unreachable: sc closed or the caller gave up.
		if errors.Is(err, context.Canceled) {
			return agDrop{}, err
		}
		return agLocalDrop(local, fmt.Sprintf("the primary, %s, could not be read (%v)", primary, err), err), nil
	}
	peer, err := agPeer(sc, ctx, primary)
	if err != nil {
		return unreadable(err)
	}
	remote, err := peer.Server.AvailabilityGroupByName(ctx, local.Name)
	switch {
	case errors.Is(err, gosmo.ErrNotFound):
		return agDrop{ag: local, why: fmt.Sprintf("%s, the primary it names, no longer has the group", primary)}, nil
	case err != nil:
		return unreadable(err)
	case !strings.EqualFold(remote.ID, local.ID):
		// Dropped and created again under the same name.
		return agDrop{ag: local, why: fmt.Sprintf("the group of that name on %s is a different one", primary)}, nil
	case !remote.IsLocalPrimary():
		// This entry's primary is out of date, so its replica list may be too.
		return agLocalDrop(local, fmt.Sprintf("%s, the primary it names, is no longer the primary", primary), nil), nil
	}
	members, err := remote.Replicas(ctx)
	if err != nil {
		return unreadable(err)
	}
	for _, r := range members {
		if strings.EqualFold(r.ReplicaServerName, here) {
			return agDrop{ag: remote, primary: primary}, nil
		}
	}
	return agLocalDrop(local, fmt.Sprintf("%s is no longer a replica of the group on its primary, %s", here, primary), nil), nil
}

// agLocalDrop offers deleting only this instance's entry while the group may
// still exist elsewhere — or refuses, where the DROP would not stay local.
//
// Under WSFC (or an empty type: before 2017, which had no other) the group
// belongs to the Windows cluster, and DROP on any node can remove it from all
// of them. EXTERNAL and NONE keep it per instance.
func agLocalDrop(local *gosmo.AvailabilityGroup, why string, peerErr error) agDrop {
	switch strings.ToUpper(string(local.ClusterType)) {
	case "EXTERNAL", "NONE":
		return agDrop{ag: local, why: why, peerErr: peerErr}
	}
	return agDrop{peerErr: peerErr, refusal: fmt.Sprintf("Availability group %q was not deleted: %s.\n\n"+
		"The group belongs to a Windows failover cluster, where deleting it from an instance that is not its primary can remove it from every replica. "+
		"Connect to the current primary and delete it there.", local.Name, why)}
}

// confirmation is the question d asks, its title and success status, for group
// agName as deleted from the instance here.
func (d agDrop) confirmation(agName, here string) (title, message, done string) {
	if d.primary != "" {
		// Without a Windows cluster nothing carries the DROP to the secondaries
		// (seen live under NONE): each keeps an entry only a delete there clears.
		var leftover string
		switch strings.ToUpper(string(d.ag.ClusterType)) {
		case "EXTERNAL", "NONE":
			leftover = " Each secondary also keeps its own entry for the group until it is deleted there."
		}
		return "Delete Availability Group",
			fmt.Sprintf("Delete availability group %q?\n\n"+
				"The delete runs on the primary, %s, and ends the group for every replica. "+
				"The databases survive: the primary's copies stay online and read-write, and each secondary is left holding a copy that is in no role.%s "+
				"Under an externally managed cluster the cluster resource is not removed by this and has to be cleaned up separately.",
				agName, d.primary, leftover),
			fmt.Sprintf("Availability group %q deleted on %s", agName, d.primary)
	}
	return "Delete Local Availability Group Entry",
		fmt.Sprintf("Delete only %s's entry for availability group %q?\n\n"+
			"Reason: %s.\n\n"+
			"The delete runs on %s. The group is not deleted on any other instance; to delete all of it, delete it on its primary. "+
			"Copies of its databases on %s are left in no role: unreachable until dropped or restored WITH RECOVERY.",
			here, agName, d.why, here, here),
		fmt.Sprintf("%s's entry for availability group %q deleted", here, agName)
}

// deleteAvailabilityGroup asks to delete the group, saying whether that is the
// whole group or only this instance's entry (see resolveAGDrop).
func (a *App) deleteAvailabilityGroup(sc *db.ServerConn, node *explorerNode) {
	if !a.requireConn(sc) {
		return
	}
	agName := node.data.AGName
	a.setStatus(fmt.Sprintf("Checking where availability group %q can be deleted...", agName))
	a.safego("checking where an availability group can be deleted", func() {
		ctx, cancel := context.WithTimeout(sc.Server.Context(), childFetchTimeout)
		defer cancel()
		var drop agDrop
		ag, err := sc.Server.AvailabilityGroupByName(ctx, agName)
		if err == nil {
			drop, err = resolveAGDrop(ctx, sc, ag)
		}
		a.postAndWake(func() {
			if err != nil {
				a.setStatus(fmt.Sprintf("Failed to read availability group %q: %v", agName, err))
				return
			}
			a.setStatus("")
			a.confirmAGDrop(sc, node, drop)
		})
	})
}

// confirmAGDrop asks drop's question and runs it.
func (a *App) confirmAGDrop(sc *db.ServerConn, node *explorerNode, drop agDrop) {
	agName := node.data.AGName
	if drop.refusal != "" {
		if !a.offerPeerConnect(sc, drop.peerErr, func() { a.deleteAvailabilityGroup(sc, node) }) {
			a.alertDialog().ShowAlert("Delete Availability Group", drop.refusal)
		}
		return
	}
	title, message, done := drop.confirmation(agName, agLocalName(drop.ag))
	a.confirmTypedDialog().ShowTypedConfirm(title, message, agName, func(confirmed bool) {
		if !confirmed {
			return
		}
		a.runAGOperation(sc, agName, agOperation{
			title:   title,
			what:    fmt.Sprintf("delete availability group %q", agName),
			done:    done,
			refresh: node.listingParent(),
			// Resolved again: a failover or a rejoin while the question was open
			// would turn one kind of delete into the other.
			onLocal: func(ctx context.Context, ag *gosmo.AvailabilityGroup) error {
				now, err := resolveAGDrop(ctx, sc, ag)
				if err != nil {
					return err
				}
				if !now.sameAs(drop) {
					return errors.New("the group's replicas or primary changed since the confirmation; nothing was deleted, so delete it again to see what applies now")
				}
				return now.ag.Drop(ctx)
			},
		})
	})
}
