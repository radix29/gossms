package tui

import (
	"context"
	"fmt"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
)

// alwayson_menu.go builds the Always On branch's context menus and runs their
// operations: add/remove databases, suspend/resume data movement, add/remove
// listener, remove replica, fail over. Deleting a group is in ag_delete.go.
//
// # Where an operation runs is part of what it means
//
//   - Membership changes (ADD/REMOVE DATABASE, REMOVE REPLICA, ADD/REMOVE
//     LISTENER) go to the primary, via agOnPrimary (opening a peer from a
//     secondary).
//   - Delete goes to the primary only if the primary still lists this instance,
//     else it drops this instance's own entry; see ag_delete.go.
//   - Suspend and resume act on the copy of the instance they run on, and each
//     copy keeps its own suspension: suspending on the primary stops movement to
//     every secondary, but resuming there does not resume a secondary that was
//     suspended itself. They use the tree's own connection, the menu offers the
//     one this copy's state calls for, and Resume names copies still suspended.
//   - Failover runs on the replica being promoted, so it's on the replica leaf,
//     through a connection to it.
//
// No cluster manager is invoked. Under EXTERNAL, SQL Server owns no failover,
// so the app says so and names the tool; see agFailoverRefusal.

// -- Context menus ---------------------------------------------------------

// alwaysOnRootMenuItems builds the Always On root's menu. Its "Show Dashboard"
// lists every group, unlike a group's.
func alwaysOnRootMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return []controls.MenuItem{
		newQuery,
		{Divider: true},
		{Label: "Show Dashboard", Action: func() { a.showAGDashboardFor(sc, "") }},
		{Divider: true},
		gate.Item(controls.MenuItem{Label: "New Database Mirroring Endpoint...",
			Action: func() { a.showNewEndpointDialog(sc, node) }}, sc, "", gate.AlterAnyEndpoint),
		{Divider: true},
		refresh,
	}
}

// agItem gates item on ALTER ANY AVAILABILITY GROUP, read against node's group
// so a DENY ALTER on that group withholds it too (gate.AlterAnyAG). None is
// offered on a distributed group.
func agItem(item controls.MenuItem, sc *db.ServerConn, node *explorerNode) controls.MenuItem {
	if node.data.AGDistributed {
		return agNotDistributed(item, node)
	}
	return gate.ItemOn(item, sc, "", "", node.data.AGName, gate.AlterAnyAG)
}

// agNotDistributed withholds item under a distributed group, saying so: every
// write and Properties go through the group's primary instance, and a
// distributed group's primary is another group.
func agNotDistributed(item controls.MenuItem, node *explorerNode) controls.MenuItem {
	if node.data.AGDistributed {
		item.Enabled = func() bool { return false }
		item.Note = "distributed group"
	}
	return item
}

// agGroupsFolderMenuItems builds the context menu for the Availability Groups
// folder.
func agGroupsFolderMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return folderMenu(newQuery, refresh,
		gate.Item(controls.MenuItem{Label: "New Availability Group...",
			Action: func() { a.showNewAGDialog(sc, node) }}, sc, "", gate.AlterAnyAG),
	)
}

// agGroupMenuItems builds the context menu for a NodeAvailabilityGroup.
func agGroupMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	ag := node.data.AGName
	return []controls.MenuItem{
		newQuery,
		{Divider: true},
		{Label: "Show Dashboard", Action: func() { a.showAGDashboardFor(sc, ag) }},
		{Divider: true},
		agItem(controls.MenuItem{Label: "Add Database...",
			Action: func() { a.showAGAddDatabaseDialog(sc, ag, node) }}, sc, node),
		agItem(controls.MenuItem{Label: "Add Replica...",
			Action: func() { a.showAGAddReplicaDialog(sc, ag, node) }}, sc, node),
		agItem(controls.MenuItem{Label: "Add Listener...",
			Action: func() { a.showAGAddListenerDialog(sc, ag, node) }}, sc, node),
		{Divider: true},
		refresh,
		agItem(controls.MenuItem{Label: "Delete Availability Group...",
			Action: func() { a.deleteAvailabilityGroup(sc, node) }}, sc, node),
		{Divider: true},
		agNotDistributed(controls.MenuItem{Label: "Properties...",
			Action: func() { a.showAGPropertiesFor(sc, ag) }}, node),
	}
}

// agReplicasFolderMenuItems builds the context menu for the Availability
// Replicas folder.
func agReplicasFolderMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return folderMenu(newQuery, refresh,
		agItem(controls.MenuItem{Label: "Add Replica...",
			Action: func() { a.showAGAddReplicaDialog(sc, node.data.AGName, node) }}, sc, node),
	)
}

// agDatabasesFolderMenuItems builds the context menu for the Availability
// Databases folder.
func agDatabasesFolderMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return folderMenu(newQuery, refresh,
		agItem(controls.MenuItem{Label: "Add Database...",
			Action: func() { a.showAGAddDatabaseDialog(sc, node.data.AGName, node) }}, sc, node),
	)
}

// agDatabaseMenuItems builds one availability database's menu.
//
// Only one of Suspend/Resume is shown, by the state of this instance's own copy:
// the other would change nothing. Join/Unjoin follow AGLocalSecondary/AGLocalJoined; they
// act on the local copy, so neither appears on the primary. An unjoined copy
// has no movement to suspend either.
func agDatabaseMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	items := []controls.MenuItem{newQuery, {Divider: true}}

	if node.data.AGLocalSecondary && !node.data.AGLocalJoined {
		items = append(items, gate.Item(controls.MenuItem{
			Label:  "Join to Availability Group",
			Action: func() { a.joinAGDatabase(sc, node) },
		}, sc, "", gate.AlterAnyAG))
	} else {
		movement := controls.MenuItem{
			Label:  "Suspend Data Movement...",
			Action: func() { a.suspendAGDatabase(sc, node) },
		}
		if node.data.AGSuspended {
			movement = controls.MenuItem{
				Label:  "Resume Data Movement",
				Action: func() { a.resumeAGDatabase(sc, node) },
			}
		}
		items = append(items, gate.Item(movement, sc, "", gate.AlterAnyAG))
	}

	items = append(items, controls.MenuItem{Divider: true}, refresh)
	if node.data.AGLocalSecondary && node.data.AGLocalJoined {
		items = append(items, gate.Item(controls.MenuItem{
			Label:  "Remove Secondary Database from Group...",
			Action: func() { a.unjoinAGDatabase(sc, node) },
		}, sc, "", gate.AlterAnyAG))
	}
	// The only item here writing ALTER AVAILABILITY GROUP, so the only one the
	// group's class-108 DENY withholds; the others are ALTER DATABASE ... SET
	// HADR, which it doesn't affect (measured for Resume and Join).
	return append(items, agItem(controls.MenuItem{
		Label:  "Remove Database from Group...",
		Action: func() { a.removeAGDatabase(sc, node) },
	}, sc, node))
}

// agReplicaMenuItems builds one replica's menu.
//
// All three writes are gated on the replica not being primary: it can't fail
// over to itself, and REMOVE REPLICA on the primary fails (41190). Whether
// failover is possible depends on the cluster type, which the tree doesn't
// know, so that's checked on selection (see agFailoverRefusal).
func agReplicaMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	secondary := func() bool { return !node.data.AGIsPrimary }
	return []controls.MenuItem{
		newQuery,
		{Divider: true},
		agItem(controls.MenuItem{Label: "Fail Over to This Replica...", Enabled: secondary,
			Action: func() { a.failoverToReplica(sc, node, false) }}, sc, node),
		agItem(controls.MenuItem{Label: "Force Failover to This Replica...", Enabled: secondary,
			Action: func() { a.failoverToReplica(sc, node, true) }}, sc, node),
		{Divider: true},
		refresh,
		agItem(controls.MenuItem{Label: "Remove Replica from Group...", Enabled: secondary,
			Action: func() { a.removeAGReplica(sc, node) }}, sc, node),
	}
}

// agListenersFolderMenuItems builds the context menu for the Availability Group
// Listeners folder.
func agListenersFolderMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return folderMenu(newQuery, refresh,
		agItem(controls.MenuItem{Label: "Add Listener...",
			Action: func() { a.showAGAddListenerDialog(sc, node.data.AGName, node) }}, sc, node),
	)
}

// agListenerMenuItems builds the context menu for one listener.
func agListenerMenuItems(a *App, sc *db.ServerConn, node *explorerNode, _, refresh controls.MenuItem) []controls.MenuItem {
	return []controls.MenuItem{
		refresh,
		agItem(controls.MenuItem{Label: "Remove Listener...",
			Action: func() { a.removeAGListener(sc, node) }}, sc, node),
		{Divider: true},
		{Label: "Properties...", Action: func() {
			a.showAGListenerPropertiesFor(sc, node.data.AGName, node.data.Name)
		}},
	}
}

// -- Running an operation --------------------------------------------------

// agOperation is one Always On operation: what to run, where, and what to
// report and reload.
type agOperation struct {
	// title is the progress dialog's title, normally the confirmation's.
	title string
	// what names the operation in the failure status, e.g. "add database".
	what string
	// done is the status line on success.
	done string
	// doneText, when set, replaces done: called once the operation succeeded,
	// for a status that depends on what it found.
	doneText func() string
	// refresh is the node reloaded on success, usually the folder above; nil
	// skips it.
	refresh *explorerNode

	// onPrimary runs against the group resolved through its primary. Every
	// membership change is one.
	onPrimary func(context.Context, *gosmo.AvailabilityGroup) error

	// onLocal runs against the group as the tree's connection sees it, for
	// instance-scoped operations.
	onLocal func(context.Context, *gosmo.AvailabilityGroup) error
}

// runAGOperation resolves the group and runs op behind the progress dialog.
// Cancel works: each operation is one ALTER AVAILABILITY GROUP or ALTER
// DATABASE ... SET HADR, rolled back whole. Failover goes through
// confirmFailover instead.
func (a *App) runAGOperation(sc *db.ServerConn, agName string, op agOperation) {
	if !a.requireConn(sc) {
		return
	}
	a.runWithProgress(progressJob{
		title:   op.title,
		message: strings.ToUpper(op.what[:1]) + op.what[1:] + "...",
		what:    "running an Always On operation",
		sc:      sc,
	}, func(ctx context.Context, _ progressReport) error {
		run := op.onPrimary
		var ag *gosmo.AvailabilityGroup
		var err error
		if run != nil {
			ag, err = agOnPrimary(ctx, sc, agName)
		} else {
			run = op.onLocal
			ag, err = sc.Server.AvailabilityGroupByName(ctx, agName)
		}
		if err != nil {
			return err
		}
		return run(ctx, ag)
	}, func(err error, cancelled bool) {
		switch {
		case cancelled:
			// Reloaded anyway: the cancel may have arrived after the commit.
			a.setStatus(fmt.Sprintf("Cancelled: %s", op.what))
			a.explorer.ReloadFolders(sc, sameNodeAs(op.refresh))
		case err != nil:
			a.setStatus(fmt.Sprintf("Failed to %s: %v", op.what, err))
			// Refused before anything was written: the instance it needed
			// has no registered connection. The prompt only registers one —
			// a write the user confirmed against a dialog now gone is not
			// re-run behind a Connect, so they repeat it.
			a.offerPeerConnect(sc, err, func() {
				a.setStatus(fmt.Sprintf("Connected — run %s again", op.title))
			})
		default:
			if op.doneText != nil {
				op.done = op.doneText()
			}
			a.setStatus(op.done)
			a.explorer.ReloadFolders(sc, sameNodeAs(op.refresh))
		}
	})
}

// -- Databases -------------------------------------------------------------

// agMemberRemoval is one of the group's Remove commands — a database, replica
// or listener taken out of the group on its primary.
type agMemberRemoval struct {
	title string // the confirmation's and the operation's title
	kind  string // "database", "replica", "listener"
	// consequence is the confirmation's second paragraph: what is left behind.
	consequence string
	// typed asks for the member's name to be retyped.
	typed bool
	// remove is the gosmo method, as a method expression.
	remove func(ag *gosmo.AvailabilityGroup, ctx context.Context, name string) error
}

// removeAGMember confirms r on node's member, then runs it on the primary.
func (a *App) removeAGMember(sc *db.ServerConn, node *explorerNode, r agMemberRemoval) {
	name, agName := node.data.Name, node.data.AGName
	msg := fmt.Sprintf("Remove %s %q from availability group %q?\n\n%s", r.kind, name, agName, r.consequence)
	run := func(confirmed bool) {
		if !confirmed {
			return
		}
		a.runAGOperation(sc, agName, agOperation{
			title:   r.title,
			what:    fmt.Sprintf("remove %s %q from %q", r.kind, name, agName),
			done:    fmt.Sprintf("%s%s %q removed from availability group %q", strings.ToUpper(r.kind[:1]), r.kind[1:], name, agName),
			refresh: node.listingParent(),
			onPrimary: func(ctx context.Context, ag *gosmo.AvailabilityGroup) error {
				return r.remove(ag, ctx, name)
			},
		})
	}
	if r.typed {
		a.confirmTypedDialog().ShowTypedConfirm(r.title, msg, name, run)
		return
	}
	a.confirmDialog().ShowConfirm(r.title, msg, run)
}

func (a *App) removeAGDatabase(sc *db.ServerConn, node *explorerNode) {
	a.removeAGMember(sc, node, agMemberRemoval{
		title:       "Remove Database from Group",
		kind:        "database",
		consequence: "The primary's copy stays online and read-write. Every secondary is left holding a copy that is in no role — unreachable until it is dropped or restored WITH RECOVERY.",
		remove:      (*gosmo.AvailabilityGroup).RemoveDatabase,
	})
}

// joinAGDatabase joins this instance's restored copy to the group — manual
// seeding's counterpart to Add Database, which only adds it on the primary.
//
// Runs on the tree's own connection: SET HADR AVAILABILITY GROUP acts on this
// instance's copy. A copy not in RESTORING is refused (35250 or 1408), reported
// in the status.
func (a *App) joinAGDatabase(sc *db.ServerConn, node *explorerNode) {
	dbName, agName := node.data.Name, node.data.AGName
	a.runAGOperation(sc, agName, agOperation{
		title:   "Join to Availability Group",
		what:    fmt.Sprintf("join database %q to %q", dbName, agName),
		done:    fmt.Sprintf("Database %q on %s joined availability group %q", dbName, sc.Opts.Server, agName),
		refresh: node.listingParent(),
		onLocal: func(ctx context.Context, ag *gosmo.AvailabilityGroup) error {
			return ag.JoinDatabase(ctx, dbName)
		},
	})
}

// unjoinAGDatabase removes this instance's copy from the group, leaving it
// RESTORING. The confirmation distinguishes it from Remove Database from Group
// (every replica), one item below.
func (a *App) unjoinAGDatabase(sc *db.ServerConn, node *explorerNode) {
	dbName, agName := node.data.Name, node.data.AGName
	a.confirmDialog().ShowConfirm("Remove Secondary Database from Group",
		fmt.Sprintf("Remove %s's copy of %q from availability group %q?\n\n"+
			"Only this replica's copy leaves the group; the database stays in it on the primary and on every other secondary. The copy here is left in the RESTORING state, and rejoining it needs a restore of the primary's log to catch up.",
			sc.Opts.Server, dbName, agName),
		func(confirmed bool) {
			if !confirmed {
				return
			}
			a.runAGOperation(sc, agName, agOperation{
				title:   "Remove Secondary Database from Group",
				what:    fmt.Sprintf("remove %s's copy of %q from %q", sc.Opts.Server, dbName, agName),
				done:    fmt.Sprintf("Database %q on %s removed from availability group %q", dbName, sc.Opts.Server, agName),
				refresh: node.listingParent(),
				onLocal: func(ctx context.Context, ag *gosmo.AvailabilityGroup) error {
					return ag.UnjoinDatabase(ctx, dbName)
				},
			})
		})
}

// suspendAGDatabase suspends data movement for one database. The confirmation
// states the scope, which depends on the connected instance: one secondary or
// all.
func (a *App) suspendAGDatabase(sc *db.ServerConn, node *explorerNode) {
	if !a.requireConn(sc) {
		return
	}
	dbName, agName := node.data.Name, node.data.AGName

	// The role must be read first; it changes the question.
	a.safego("reading an availability group's local role", func() {
		ctx, cancel := context.WithTimeout(sc.Server.Context(), childFetchTimeout)
		defer cancel()
		ag, err := sc.Server.AvailabilityGroupByName(ctx, agName)
		a.postAndWake(func() {
			if err != nil {
				a.setStatus(fmt.Sprintf("Failed to read availability group %q: %v", agName, err))
				return
			}
			a.confirmDialog().ShowConfirm("Suspend Data Movement",
				fmt.Sprintf("Suspend data movement for %q?\n\n%s\n\n"+
					"The primary keeps accepting writes while movement is suspended, and its log cannot be truncated — a long suspension fills the log drive.",
					dbName, agSuspendScope(agLocalName(ag), ag.IsLocalPrimary())),
				func(confirmed bool) {
					if !confirmed {
						return
					}
					a.runAGOperation(sc, agName, agOperation{
						title:   "Suspend Data Movement",
						what:    fmt.Sprintf("suspend data movement for %q", dbName),
						done:    fmt.Sprintf("Data movement suspended for %q on %s", dbName, sc.Opts.Server),
						refresh: node.listingParent(),
						onLocal: func(ctx context.Context, ag *gosmo.AvailabilityGroup) error {
							return ag.SuspendDatabase(ctx, dbName)
						},
					})
				})
		})
	})
}

// agSuspendScope says what suspending from this instance reaches.
func agSuspendScope(server string, isPrimary bool) string {
	if isPrimary {
		return fmt.Sprintf("%s is the primary, so this suspends the database on EVERY secondary.", server)
	}
	return fmt.Sprintf("%s is a secondary, so this suspends only its own copy.", server)
}

func (a *App) resumeAGDatabase(sc *db.ServerConn, node *explorerNode) {
	dbName, agName := node.data.Name, node.data.AGName
	// Written by onLocal, read by doneText after it has returned.
	var here string
	var still []string
	a.runAGOperation(sc, agName, agOperation{
		title:    "Resume Data Movement",
		what:     fmt.Sprintf("resume data movement for %q", dbName),
		doneText: func() string { return agResumeStatus(dbName, here, still) },
		refresh:  node.listingParent(),
		onLocal: func(ctx context.Context, ag *gosmo.AvailabilityGroup) error {
			here = agLocalName(ag)
			if err := ag.ResumeDatabase(ctx, dbName); err != nil {
				return err
			}
			still = agSuspendedReplicas(ctx, sc, ag, dbName)
			return nil
		},
	})
}

// agSuspendedReplicas names the replicas whose copy of dbName is suspended, as
// the primary sees them, or as this instance does when the primary cannot be
// reached. Best effort: the resume it follows has already succeeded.
func agSuspendedReplicas(ctx context.Context, sc *db.ServerConn, local *gosmo.AvailabilityGroup, dbName string) []string {
	ag, _, err := agOnPrimaryFollowed(ctx, sc, local.Name)
	if err != nil {
		ag = local
	}
	dbs, err := ag.Databases(ctx)
	if err != nil {
		return nil
	}
	var names []string
	for _, d := range dbs {
		if d.DatabaseName == dbName && d.IsSuspended {
			names = append(names, d.ReplicaServerName)
		}
	}
	return names
}

// agResumeStatus is Resume's status line. still are the replicas left suspended:
// data does not move to them, whatever this instance's own copy says.
func agResumeStatus(dbName, here string, still []string) string {
	msg := fmt.Sprintf("Data movement resumed for %q on %s", dbName, here)
	if len(still) == 0 {
		return msg
	}
	return msg + fmt.Sprintf(", but still suspended on %s — resume it there", strings.Join(still, ", "))
}

// -- Replicas --------------------------------------------------------------

func (a *App) removeAGReplica(sc *db.ServerConn, node *explorerNode) {
	a.removeAGMember(sc, node, agMemberRemoval{
		title:       "Remove Replica from Group",
		kind:        "replica",
		consequence: node.data.Name + " keeps its copies of the databases and a stale entry for the group, which only deleting the group there clears.",
		typed:       true,
		remove:      (*gosmo.AvailabilityGroup).RemoveReplica,
	})
}

// failoverToReplica promotes the menu's replica via a connection to it;
// FAILOVER is issued by the replica being promoted.
//
// The cluster type check happens here, not at menu build: the tree doesn't know
// it, and a vanishing item explains nothing.
func (a *App) failoverToReplica(sc *db.ServerConn, node *explorerNode, force bool) {
	if !a.requireConn(sc) {
		return
	}
	replica, agName := node.data.Name, node.data.AGName

	a.safego("checking whether an availability group can be failed over", func() {
		ctx, cancel := context.WithTimeout(sc.Server.Context(), childFetchTimeout)
		defer cancel()
		ag, err := sc.Server.AvailabilityGroupByName(ctx, agName)
		a.postAndWake(func() {
			if err != nil {
				a.setStatus(fmt.Sprintf("Failed to read availability group %q: %v", agName, err))
				return
			}
			if reason := agFailoverRefusal(string(ag.ClusterType), force); reason != "" {
				a.alertDialog().ShowAlert("Failover", reason)
				return
			}
			a.confirmFailover(sc, agName, replica, force)
		})
	})
}

// agFailoverRefusal explains why the cluster type forbids this failover, or "".
// Mirrors the server: EXTERNAL rejects both forms (47104), NONE rejects the
// lossless form (47122). The server still gates it if this is wrong.
func agFailoverRefusal(clusterType string, force bool) string {
	switch strings.ToUpper(clusterType) {
	case "EXTERNAL":
		return "This availability group has cluster type EXTERNAL, so failover belongs to the external cluster manager, not to SQL Server.\n\n" +
			"On Linux that is Pacemaker: use `crm resource move` (or `pcs resource move`) against the group's resource, and clear the constraint afterwards. " +
			"SQL Server rejects ALTER AVAILABILITY GROUP ... FAILOVER here with error 47104."
	case "NONE":
		if !force {
			return "This availability group has cluster type NONE — a read-scale group with no cluster manager to arbitrate, so SQL Server supports only forced failover on it (error 47122).\n\n" +
				"Use Force Failover to This Replica, which can lose transactions the target had not hardened."
		}
	}
	return ""
}

// confirmFailover confirms and runs the failover via the promoted replica.
func (a *App) confirmFailover(sc *db.ServerConn, agName, replica string, force bool) {
	// Uninterruptible: an abandoned failover can leave the group RESOLVING with
	// no primary.
	title := "Fail Over"
	if force {
		title = "Force Failover"
	}
	run := func() {
		a.runWithProgress(progressJob{
			title:           title,
			message:         fmt.Sprintf("Failing availability group %q over to %s...", agName, replica),
			what:            "failing over an availability group",
			sc:              sc,
			uninterruptible: uninterruptibleFailover,
		}, func(ctx context.Context, _ progressReport) error {
			return agFailover(ctx, sc, agName, replica, force)
		}, func(err error, _ bool) {
			if err != nil {
				a.setStatus(fmt.Sprintf("Failed to fail over %q to %s: %v", agName, replica, err))
				return
			}
			a.setStatus(fmt.Sprintf("Availability group %q failed over to %s", agName, replica))
			a.reloadAfterFailover(sc, agName)
		})
	}

	if force {
		a.confirmTypedDialog().ShowTypedConfirm(title,
			fmt.Sprintf("Force availability group %q over to %s, allowing data loss?\n\n"+
				"Every transaction %s had not hardened is lost, and the remaining secondaries have to be resumed — and may need reseeding — afterwards.",
				agName, replica, replica),
			replica,
			func(confirmed bool) {
				if confirmed {
					run()
				}
			})
		return
	}
	a.confirmDialog().ShowConfirm(title,
		fmt.Sprintf("Fail availability group %q over to %s?\n\n"+
			"%s becomes the primary. The target has to be a synchronous-commit replica in the SYNCHRONIZED state; SQL Server refuses rather than failing over with loss.",
			agName, replica, replica),
		func(confirmed bool) {
			if confirmed {
				run()
			}
		})
}

// agFailover issues the failover from replica, through Peer, which is the tree's
// own connection when that is where it is now.
func agFailover(ctx context.Context, sc *db.ServerConn, agName, replica string, force bool) error {
	target, err := agPeer(sc, ctx, replica)
	if err != nil {
		return fmt.Errorf("connect to replica %s: %w", replica, err)
	}
	ag, err := target.Server.AvailabilityGroupByName(ctx, agName)
	if err != nil {
		return err
	}
	if force {
		return ag.ForceFailoverAllowDataLoss(ctx)
	}
	return ag.Failover(ctx)
}

// -- Listeners -------------------------------------------------------------

func (a *App) removeAGListener(sc *db.ServerConn, node *explorerNode) {
	a.removeAGMember(sc, node, agMemberRemoval{
		title:       "Remove Listener",
		kind:        "listener",
		consequence: "Clients configured to reach the group through this name will no longer resolve it. Existing connections are not dropped.",
		remove:      (*gosmo.AvailabilityGroup).RemoveListener,
	})
}
