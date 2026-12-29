package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
)

// explorer_alwayson.go holds the loaders for the "Always On High Availability"
// branch: Availability Groups, and under each group its Replicas, Databases and
// Listeners.
//
// # Reading from the primary
//
// Only sys.availability_groups and sys.availability_replicas are cluster-wide.
// The sys.dm_hadr_* DMVs describe what the connected instance sees, so a
// secondary reports empty roles, empty health and no per-database queue detail
// for every replica but itself. Every loader therefore resolves the group's
// primary and re-reads through db.ServerConn.Peer, falling back to the local
// partial view when the primary is unreachable rather than failing the
// expansion. agView carries which happened so labels can say so.

// loadAlwaysOnChildren returns the Always On root's children. Always On being
// disabled is reported as a node rather than an error: it is normal for most
// instances, and SSMS shows the folder regardless.
func loadAlwaysOnChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	if info := l.sc.Server.Info(); info != nil && !info.IsHADREnabled {
		return []*explorerNode{
			l.node("Always On is not enabled on this instance", NodeError, "", "", ""),
		}, nil
	}
	return []*explorerNode{
		l.node("Availability Groups", NodeAvailabilityGroups, "", "", ""),
	}, nil
}

// loadAvailabilityGroupsChildren lists the groups this instance participates
// in, labelling each with the local replica's role the way SSMS does.
func loadAvailabilityGroupsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return listChildren(
		func() ([]*gosmo.AvailabilityGroup, error) {
			return l.sc.Server.AvailabilityGroups(l.ctx)
		},
		func(ag *gosmo.AvailabilityGroup) *explorerNode {
			n := l.node(agGroupLabel(ag), NodeAvailabilityGroup, "", ag.Name, "")
			n.data.AGName = ag.Name
			n.data.AGDistributed = ag.IsDistributed
			return n
		})
}

// agLabel renders a group as "AAG1 (Primary)", the local replica's role as SSMS
// does. A group whose primary this instance cannot see is marked so explicitly:
// an empty primaryReplica means "unknown from here" (a resolving or
// disconnected group), and calling that "Secondary" would claim a healthy
// group. A distributed group has groups for replicas, so this instance has no
// role in it to name.
//
// Takes the values rather than the group because IsLocalPrimary depends
// on gosmo's unexported server back-pointer, which no test outside gosmo can
// populate.
func agLabel(name, primaryReplica string, isLocalPrimary, distributed bool) string {
	switch {
	case distributed:
		return name + " (Distributed)"
	case primaryReplica == "":
		return name + " (Not synchronizing)"
	case isLocalPrimary:
		return name + " (Primary)"
	default:
		return name + " (Secondary)"
	}
}

// agGroupLabel is agLabel for a group as read.
func agGroupLabel(ag *gosmo.AvailabilityGroup) string {
	return agLabel(ag.Name, ag.PrimaryReplicaServerName, ag.IsLocalPrimary(), ag.IsDistributed)
}

// refreshAGRole re-reads the role in a group node's label, then runs reload.
// The label belongs to the folder above, so reloading only what is under the
// group left "(Secondary)" over a replica list naming this instance the
// primary. The label is written before reload, so both change together; a group
// that cannot be read keeps the one it has.
func (a *App) refreshAGRole(n *explorerNode, reload func()) {
	sc := resolveConn(n)
	if sc == nil || sc.Server == nil {
		reload()
		return
	}
	name := n.data.AGName
	ctx, seq := n.stateLoad.BeginTimeout(sc.Server.Context(), childFetchTimeout)
	a.safegoRepair("refreshing an availability group's role", func() { n.stateLoad.Done(seq) }, func() {
		ag, err := sc.Server.AvailabilityGroupByName(ctx, name)
		a.postAndWake(func() {
			if !n.stateLoad.Done(seq) || n.Retired() {
				return
			}
			if err == nil && n.label != agGroupLabel(ag) {
				n.label = agGroupLabel(ag)
				a.explorer.rebuild()
				a.detailBrowser.Retitle(a, n)
				if n.Parent != nil {
					// The folder's Details rows carry the old label.
					a.detailBrowser.Invalidate(a, n.Parent)
				}
			}
			reload()
		})
	})
}

// reloadAfterFailover shows a failover of agName in sc's tree: the group's
// role, and its folders in place, so an expanded one stays expanded.
func (a *App) reloadAfterFailover(sc *db.ServerConn, agName string) {
	folders := func() {
		a.explorer.ReloadFolders(sc, func(d nodeData) bool {
			return d.AGName == agName &&
				(d.Type == NodeAvailabilityReplicas || d.Type == NodeAvailabilityDatabases || d.Type == NodeAGListeners)
		})
	}
	for _, r := range a.explorer.tree.Roots() {
		if r.data.conn != sc {
			continue
		}
		if n := findAGNode(r, agName); n != nil {
			a.refreshAGRole(n, folders)
			return
		}
	}
	folders()
}

// findAGNode is the node of group agName below n, or nil when not loaded.
func findAGNode(n *explorerNode, agName string) *explorerNode {
	for _, c := range n.Children {
		if c.data.Type == NodeAvailabilityGroup && c.data.AGName == agName {
			return c
		}
		if found := findAGNode(c, agName); found != nil {
			return found
		}
	}
	return nil
}

// loadAvailabilityGroupChildren returns one group's three folders.
func loadAvailabilityGroupChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	ag := node.data.Name
	folders := []struct {
		label string
		typ   NodeType
	}{
		{"Availability Replicas", NodeAvailabilityReplicas},
		{"Availability Databases", NodeAvailabilityDatabases},
		{"Availability Group Listeners", NodeAGListeners},
	}
	out := make([]*explorerNode, 0, len(folders))
	for _, f := range folders {
		n := l.node(f.label, f.typ, "", ag, "")
		n.data.AGName = ag
		n.data.AGDistributed = node.data.AGDistributed
		out = append(out, n)
	}
	return out, nil
}

// agView is one availability group resolved for reading, together with the
// connection it should be read through.
type agView struct {
	ag *gosmo.AvailabilityGroup

	// followed is true when sc is a peer connection to the primary rather
	// than the tree's own connection.
	followed bool

	// unreachable names the primary that could not be connected to, if following
	// was attempted and failed.
	unreachable string

	// unregistered is set with unreachable when the cause was Peer refusing a
	// primary with no registered connection, which the user can fix from the
	// note (ObjectExplorer.handleActivate) rather than a fault to wait out.
	unregistered bool
}

// resolveAGView looks up a group by name and, when the local instance is not its
// primary, re-reads it through a connection to the primary.
//
// A failure to reach the primary is deliberately not an error: the local view is
// incomplete but still worth showing, and an unreachable peer must not make the
// whole branch unexpandable. Callers surface view.unreachable instead.
//
// A distributed group is always read locally: its primary is the name of a
// group, and following it offered to connect to a server called that.
func resolveAGView(l loaderCtx, name string) (agView, error) {
	ag, err := l.sc.Server.AvailabilityGroupByName(l.ctx, name)
	if err != nil {
		return agView{}, err
	}
	if ag.IsDistributed || ag.IsLocalPrimary() || ag.PrimaryReplicaServerName == "" {
		return agView{ag: ag}, nil
	}

	primary := ag.PrimaryReplicaServerName
	peer, err := agPeer(l.sc, l.ctx, primary)
	if err != nil {
		_, unregistered := errors.AsType[*db.PeerNotRegisteredError](err)
		return agView{ag: ag, unreachable: primary, unregistered: unregistered}, nil
	}
	primaryAG, err := peer.Server.AvailabilityGroupByName(l.ctx, name)
	if err != nil {
		return agView{ag: ag, unreachable: primary}, nil
	}
	return agView{ag: primaryAG, followed: true}, nil
}

// followNote is the trailing node explaining where the data came from, or nil
// when it came from the primary the user is connected to. Without it a
// half-empty replica list from a secondary looks like a fault.
func (v agView) followNote(l loaderCtx) *explorerNode {
	switch {
	case v.unregistered:
		n := l.node(fmt.Sprintf("(partial — Enter to connect to %s)", v.unreachable), NodeError, "", "", "")
		n.data.UnregisteredPeer = v.unreachable
		return n
	case v.unreachable != "":
		return l.node(fmt.Sprintf("(partial — primary %s unreachable)", v.unreachable), NodeError, "", "", "")
	case v.followed:
		return l.node(fmt.Sprintf("(read from primary %s)", v.ag.PrimaryReplicaServerName), NodeLoading, "", "", "")
	}
	return nil
}

// appendNote adds v's provenance note to children, if there is one.
func (v agView) appendNote(l loaderCtx, children []*explorerNode) []*explorerNode {
	if n := v.followNote(l); n != nil {
		return append(children, n)
	}
	return children
}

func loadAvailabilityReplicasChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	view, err := resolveAGView(l, node.data.AGName)
	if err != nil {
		return nil, err
	}
	replicas, err := view.ag.Replicas(l.ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*explorerNode, 0, len(replicas)+1)
	for _, r := range replicas {
		n := l.node(replicaLabel(r), NodeAvailabilityReplica, "", r.ReplicaServerName, "")
		n.data.AGName = node.data.AGName
		n.data.AGDistributed = node.data.AGDistributed
		n.data.AGIsPrimary = r.Role == gosmo.ReplicaPrimary
		out = append(out, n)
	}
	return view.appendNote(l, out), nil
}

// replicaLabel renders "ubusql2 (Secondary, Synchronous commit)". The role is
// omitted when the DMV has no state row for the replica, which is what a
// secondary sees for its peers.
func replicaLabel(r *gosmo.AvailabilityReplica) string {
	parts := make([]string, 0, 2)
	if r.Role != "" {
		parts = append(parts, titleWord(r.Role))
	}
	if r.AvailabilityMode != "" {
		parts = append(parts, commitModeName(string(r.AvailabilityMode)))
	}
	if len(parts) == 0 {
		return r.ReplicaServerName
	}
	return r.ReplicaServerName + " (" + strings.Join(parts, ", ") + ")"
}

// commitModeName turns SYNCHRONOUS_COMMIT into "Synchronous commit", the
// wording SSMS's replica grid uses.
func commitModeName(mode string) string {
	switch strings.ToUpper(mode) {
	case "SYNCHRONOUS_COMMIT":
		return "Synchronous commit"
	case "ASYNCHRONOUS_COMMIT":
		return "Asynchronous commit"
	case "CONFIGURATION_ONLY":
		return "Configuration only"
	}
	return titleWord(mode)
}

// titleWord renders an all-caps SQL Server enum ("SECONDARY", "NOT
// SYNCHRONIZING") as "Secondary" / "Not synchronizing". It takes gosmo's
// typed state enums as they are.
func titleWord[S ~string](v S) string {
	s := strings.ReplaceAll(strings.ToLower(string(v)), "_", " ")
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func loadAvailabilityDatabasesChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	view, err := resolveAGView(l, node.data.AGName)
	if err != nil {
		return nil, err
	}
	dbs, err := view.ag.Databases(l.ctx)
	if err != nil {
		return nil, err
	}

	localSecondary, copies := agLocalDatabaseCopies(l, view, dbs, node.data.AGName)

	summaries := summarizeAGDatabases(dbs)
	out := make([]*explorerNode, 0, len(summaries)+1)
	for _, s := range summaries {
		n := l.node(agDatabaseLabel(s.Name, s.States, s.suspendedOn(), s.Unhealthy), NodeAvailabilityDatabase, "", s.Name, s.Name)
		n.data.AGName = node.data.AGName
		held, _ := copies.Get(s.Name)
		n.data.AGSuspended = held.suspended
		n.data.AGLocalSecondary = localSecondary
		n.data.AGLocalJoined = localSecondary && held.joined
		out = append(out, n)
	}
	return view.appendNote(l, out), nil
}

// agLocalCopy is the state of the copy of an availability database that the
// connected instance holds.
type agLocalCopy struct {
	joined, suspended bool
}

// agLocalName is the instance that answered ag's read, falling back to the
// connection's name for a group carrying none.
func agLocalName(ag *gosmo.AvailabilityGroup) string {
	if ag.LocalServerName != "" || ag.Server() == nil {
		return ag.LocalServerName
	}
	return ag.Server().Name()
}

// agLocalDatabaseCopies reports whether the instance the tree is connected to
// is a secondary for this group, and the state of its own copy of each of the
// group's databases.
//
// Read from the local connection even when the folder was read from the
// primary: joining, suspending and resuming are each an ALTER DATABASE against
// one copy, so what matters is what *this* instance holds. Offering Resume
// because some replica was suspended reported success on the primary and left
// the suspended secondary as it was. A database is in the group cluster-wide from the
// moment ADD DATABASE runs on the primary and appears here regardless; the
// local copy having no row in sys.dm_hadr_database_replica_states is what
// "restored but not joined yet" looks like.
//
// Both return values are the safe-and-silent ones on failure: a nil map gates
// Join and Unjoin off.
func agLocalDatabaseCopies(l loaderCtx, view agView, dbs []*gosmo.AvailabilityDatabase, agName string) (localSecondary bool, copies *nameMap[agLocalCopy]) {
	ag, local := view.ag, dbs
	if view.followed {
		// dbs came from the primary's connection, whose rows describe the
		// primary's view; re-read from this instance.
		var err error
		if ag, err = l.sc.Server.AvailabilityGroupByName(l.ctx, agName); err != nil {
			return false, nil
		}
		if local, err = ag.Databases(l.ctx); err != nil {
			return false, nil
		}
	}
	return !ag.IsLocalPrimary(), agCopiesOn(local, agLocalName(ag), serverCollation(l.sc))
}

// agCopiesOn maps a database name, under collation, to the state of localName's
// own copy. The replica name is a host name and compares case-insensitively
// whatever the collation.
//
// The test for joined is having a synchronization state at all. AvailabilityGroup.Databases
// cross-joins the cluster-wide database list with the replica list, so a database
// the local copy hasn't joined still produces a row, with every
// sys.dm_hadr_database_replica_states column empty. An empty state is "not joined
// here", not "unknown".
func agCopiesOn(dbs []*gosmo.AvailabilityDatabase, localName, collation string) *nameMap[agLocalCopy] {
	copies := newNameMap[agLocalCopy](collation)
	for _, d := range dbs {
		if strings.EqualFold(d.ReplicaServerName, localName) {
			copies.Set(d.DatabaseName, agLocalCopy{joined: d.SynchronizationState != "", suspended: d.IsSuspended})
		}
	}
	return copies
}

// agDatabaseSummary is one database of an availability group, collapsed across
// every replica that holds it.
type agDatabaseSummary struct {
	Name string

	// States is every distinct synchronization state the database is in across
	// replicas; more than one means the replicas disagree, which is the case
	// worth seeing.
	States    []string
	Suspended bool
	Unhealthy bool

	// SuspendedReplicas is every replica whose own copy is suspended. Each is
	// resumed only from itself.
	SuspendedReplicas []string
}

// suspendedOn is the label's "Suspended on ubusql2", or "" when no copy is.
func (s agDatabaseSummary) suspendedOn() string {
	if !s.Suspended {
		return ""
	}
	return "Suspended on " + strings.Join(s.SuspendedReplicas, ", ")
}

// summarizeAGDatabases collapses AvailabilityGroup.Databases' one row per
// (database, replica) into one entry per database, keeping the query's ordering:
// the first row seen fixes a database's position.
func summarizeAGDatabases(dbs []*gosmo.AvailabilityDatabase) []agDatabaseSummary {
	var out []agDatabaseSummary
	byName := map[string]int{}
	for _, d := range dbs {
		i, ok := byName[d.DatabaseName]
		if !ok {
			i = len(out)
			byName[d.DatabaseName] = i
			out = append(out, agDatabaseSummary{Name: d.DatabaseName})
		}
		s := &out[i]
		if d.IsSuspended {
			s.Suspended = true
			s.SuspendedReplicas = append(s.SuspendedReplicas, d.ReplicaServerName)
		}
		if d.SynchronizationHealth != "" && d.SynchronizationHealth != gosmo.SyncHealthy {
			s.Unhealthy = true
		}
		if st := string(d.SynchronizationState); st != "" && !slicesContains(s.States, st) {
			s.States = append(s.States, st)
		}
	}
	return out
}

// agDatabaseLabel renders "testdb_1 (Synchronized)". Distinct states across
// replicas are all shown — "(Synchronized, Synchronizing)" — since collapsing
// them hides exactly the replica that is behind. suspended is the wording for a
// suspended database, "" for one that is not.
func agDatabaseLabel(name string, states []string, suspended string, unhealthy bool) string {
	parts := make([]string, 0, len(states)+1)
	for _, s := range states {
		parts = append(parts, titleWord(s))
	}
	if suspended != "" {
		parts = append(parts, suspended)
	}
	if unhealthy && suspended == "" {
		parts = append(parts, "Not healthy")
	}
	if len(parts) == 0 {
		return name
	}
	return name + " (" + strings.Join(parts, ", ") + ")"
}

func slicesContains(ss []string, s string) bool {
	return slices.Contains(ss, s)
}

// agLocalDatabaseStates maps a database name, under the server's collation, to
// the availability state of the copy *this* instance holds, for the Databases
// folder's labels.
//
// Local-only on purpose: the Availability Databases folder summarises a
// database across every replica because it is about the group, while the
// Databases folder lists this instance's own databases, where a peer's state
// would not be true of the database listed. SSMS makes the same distinction.
//
// Returns nil rather than an error on failure: this decorates a list that has
// to render with or without Always On, so a disabled instance, a group
// mid-failover and a failed query all leave the labels bare.
func agLocalDatabaseStates(l loaderCtx) *nameMap[agDatabaseSummary] {
	if !explorerSupport(l.sc).has(oeAlwaysOn) {
		return nil
	}
	if info := l.sc.Server.Info(); info == nil || !info.IsHADREnabled {
		return nil
	}
	groups, err := l.sc.Server.AvailabilityGroups(l.ctx)
	if err != nil || len(groups) == 0 {
		return nil
	}
	out := newNameMap[agDatabaseSummary](serverCollation(l.sc))
	for _, ag := range groups {
		dbs, err := ag.Databases(l.ctx)
		if err != nil {
			continue
		}
		local := make([]*gosmo.AvailabilityDatabase, 0, len(dbs))
		for _, d := range dbs {
			if d.IsLocal {
				local = append(local, d)
			}
		}
		for _, s := range summarizeAGDatabases(local) {
			out.Set(s.Name, s)
		}
	}
	return out
}

// agLabelForDatabase renders a Databases-folder label: the plain name, or the
// availability-group form when states has an entry for it. The fallback keeps it
// safe on an instance with no Always On, where states is nil.
func agLabelForDatabase(name string, states *nameMap[agDatabaseSummary]) string {
	s, ok := states.Get(name)
	if !ok {
		return name
	}
	suspended := ""
	if s.Suspended {
		suspended = "Suspended" // this instance's own copy: no replica to name
	}
	return agDatabaseLabel(name, s.States, suspended, s.Unhealthy)
}

func loadAGListenersChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	view, err := resolveAGView(l, node.data.AGName)
	if err != nil {
		return nil, err
	}
	listeners, err := view.ag.Listeners(l.ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*explorerNode, 0, len(listeners)+1)
	for _, li := range listeners {
		n := l.node(listenerLabel(li), NodeAGListener, "", li.DNSName, "")
		n.data.AGName = node.data.AGName
		out = append(out, n)
	}
	return view.appendNote(l, out), nil
}

// listenerLabel renders "ubuaag (192.168.178.99, port 1433)".
func listenerLabel(li *gosmo.AvailabilityGroupListener) string {
	ips := make([]string, 0, len(li.IPAddresses))
	for _, ip := range li.IPAddresses {
		if ip.IsDHCP {
			ips = append(ips, "DHCP")
			continue
		}
		if ip.IPAddress != "" {
			ips = append(ips, ip.IPAddress)
		}
	}
	detail := fmt.Sprintf("port %d", li.Port)
	if len(ips) > 0 {
		detail = strings.Join(ips, ", ") + ", " + detail
	}
	return fmt.Sprintf("%s (%s)", li.DNSName, detail)
}

// alwaysOnRootLabel is the Always On node's label — the literal string
// loadServerChildren inserts and any label refresh must match.
const alwaysOnRootLabel = "Always On High Availability"
