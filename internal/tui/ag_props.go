package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
)

// ag_props.go holds Availability Group Properties: the page set, the General
// page, and pieces shared with Backup Preferences and Read-Only Routing.
//
// Every page goes through the primary: ALTER AVAILABILITY GROUP is rejected on
// a secondary, and a secondary sees mostly empty sys.dm_hadr_* columns.
// agOnPrimary is the chokepoint and, unlike resolveAGView, errors on an
// unreachable primary.

// agPropPages builds Availability Group Properties: General (group and replica
// settings), Backup Preferences, and Read-Only Routing.
//
// Adding/removing databases, replicas and listeners live on Object Explorer
// context menus; they're cluster-wide with their own confirmation and seeding
// concerns.
func agPropPages(sc *db.ServerConn, agName string) []propPage {
	return []propPage{
		// withRequiresOn, not withRequires: gate.AlterAnyAG's class-108 arm
		// needs the group named. Every apply here is ALTER AVAILABILITY GROUP,
		// which DENY ALTER on the group refuses.
		withRequiresOn(pageAGGeneral(sc, agName), "", "", agName, gate.AlterAnyAG),
		withRequiresOn(pageAGBackupPreferences(sc, agName), "", "", agName, gate.AlterAnyAG),
		withRequiresOn(pageAGReadOnlyRouting(sc, agName), "", "", agName, gate.AlterAnyAG),
	}
}

// agOnPrimary resolves an availability group by name through its primary,
// opening a peer via db.ServerConn.Peer when the tree is on a secondary.
//
// An unreachable primary is an error (unlike resolveAGView): a secondary-loaded
// page would offer edits the server rejects. So is a distributed group, whose
// primary is a group and not an instance to run anything on.
func agOnPrimary(ctx context.Context, sc *db.ServerConn, name string) (*gosmo.AvailabilityGroup, error) {
	ag, _, err := agOnPrimaryFollowed(ctx, sc, name)
	if err == nil && ag.IsDistributed {
		return nil, errors.New(agDistributedRefusal(name))
	}
	return ag, err
}

// agDistributedRefusal says why a distributed group is read-only here.
func agDistributedRefusal(name string) string {
	return fmt.Sprintf("%q is a distributed availability group: its replicas are availability groups, not instances. goSSMS shows it but does not change it — use T-SQL on the primary of the group concerned", name)
}

// agOnPrimaryFollowed is agOnPrimary plus whether a peer connection was needed,
// which the dashboard reports. A distributed group comes back as this instance
// sees it: there is no primary instance to follow.
func agOnPrimaryFollowed(ctx context.Context, sc *db.ServerConn, name string) (*gosmo.AvailabilityGroup, bool, error) {
	ag, err := sc.Server.AvailabilityGroupByName(ctx, name)
	if err != nil {
		return nil, false, err
	}
	if ag.IsDistributed || ag.IsLocalPrimary() {
		return ag, false, nil
	}
	if ag.PrimaryReplicaServerName == "" {
		return nil, false, fmt.Errorf("availability group %q has no primary replica visible from %s — its settings can only be read and changed on the primary", name, sc.Opts.Server)
	}
	peer, err := agPeer(sc, ctx, ag.PrimaryReplicaServerName)
	if err != nil {
		return nil, false, fmt.Errorf("connect to primary replica %s: %w", ag.PrimaryReplicaServerName, err)
	}
	ag, err = peer.Server.AvailabilityGroupByName(ctx, name)
	return ag, true, err
}

// Replica dropdown keywords, spelled as ALTER AVAILABILITY GROUP accepts them
// and the catalog's *_desc columns report them, so values need no translation
// (like Database Properties' recovery model).
var (
	agAvailabilityModeItems = []string{"SYNCHRONOUS_COMMIT", "ASYNCHRONOUS_COMMIT", "CONFIGURATION_ONLY"}
	agCommitModeItems       = agAvailabilityModeItems[:2]
	agFailoverModeItems     = []string{"MANUAL", "AUTOMATIC", "EXTERNAL"}
	agSeedingModeItems      = []string{"AUTOMATIC", "MANUAL"}
	agPrimaryRoleItems      = []string{"ALL", "READ_WRITE"}
	agSecondaryRoleItems    = []string{"NO", "READ_ONLY", "ALL"}
)

// agConfigurationOnly is the availability mode of a replica that holds no
// databases and only votes on the group's configuration. It is chosen when the
// replica is added (Msg 47113 refuses a change to it), only under cluster type
// EXTERNAL (Msg 47114) and never for the primary (Msg 47121).
const agConfigurationOnly = string(gosmo.AvailabilityConfigurationOnly)

// agAvailabilityModesFor is the modes a replica being added to a group of this
// cluster type may take.
func agAvailabilityModesFor(clusterType string) []string {
	if strings.EqualFold(clusterType, string(gosmo.ClusterTypeExternal)) {
		return agAvailabilityModeItems
	}
	return agCommitModeItems
}

// agEnableReplicaSettings greys the settings a configuration-only replica has
// none of. The server takes only its session timeout: Msg 47110 on create,
// 47112 on alter.
func agEnableReplicaSettings(mode string, rows ...interface{ SetEnabled(bool) }) {
	for _, r := range rows {
		r.SetEnabled(mode != agConfigurationOnly)
	}
}

// agUnknownItem stands for a setting the server version doesn't report
// (SeedingMode before 2016); indexOf's 0 would show "AUTOMATIC" as fact.
// PreservedValue maps it to "", so it reads as unchanged.
const agUnknownItem = "(unknown)"

// agSelect builds a replica-detail dropdown over base, first item selected
// until SetChoices points it at a replica's stored value, widening the items
// for an unknown keyword so the dropdown never misreports the server.
func agSelect(label string, base []string) *propsheet.PreservingSelectRow {
	return propsheet.SelectPreserving(label, base, base[0], agUnknownItem)
}

// agFailureConditionItems describe FAILURE_CONDITION_LEVEL 1-5 in order (level
// = index + 1). The numbers stay in the text as the catalog and T-SQL use them.
var agFailureConditionItems = []string{
	"1 - Server down",
	"2 - Server unresponsive",
	"3 - Critical server errors",
	"4 - Moderate server errors",
	"5 - Any qualifying failure condition",
}

// agReplicaEdit is one replica's pending General state plus its loaded values.
// Originals are kept here because apply re-reads the group; diffing against
// fresh values would overwrite someone else's change.
type agReplicaEdit struct {
	name string

	availabilityMode string
	failoverMode     string
	primaryRole      string
	secondaryRole    string
	seedingMode      string
	sessionTimeout   int

	origAvailabilityMode string
	origFailoverMode     string
	origPrimaryRole      string
	origSecondaryRole    string
	origSeedingMode      string
	origSessionTimeout   int
}

func agReplicaEditFrom(r *gosmo.AvailabilityReplica) *agReplicaEdit {
	return &agReplicaEdit{
		name:             r.ReplicaServerName,
		availabilityMode: string(r.AvailabilityMode), origAvailabilityMode: string(r.AvailabilityMode),
		failoverMode: string(r.FailoverMode), origFailoverMode: string(r.FailoverMode),
		primaryRole: string(r.PrimaryRoleAllowConnections), origPrimaryRole: string(r.PrimaryRoleAllowConnections),
		secondaryRole: string(r.SecondaryRoleAllowConnections), origSecondaryRole: string(r.SecondaryRoleAllowConnections),
		seedingMode: string(r.SeedingMode), origSeedingMode: string(r.SeedingMode),
		sessionTimeout: r.SessionTimeout, origSessionTimeout: r.SessionTimeout,
	}
}

func (e *agReplicaEdit) dirty() bool {
	return e.availabilityMode != e.origAvailabilityMode ||
		e.failoverMode != e.origFailoverMode ||
		e.primaryRole != e.origPrimaryRole ||
		e.secondaryRole != e.origSecondaryRole ||
		e.seedingMode != e.origSeedingMode ||
		e.sessionTimeout != e.origSessionTimeout
}

// agReplicasByName indexes a fresh replica list so apply addresses replicas by
// loaded name, not position (which shifts if replicas change).
func agReplicasByName(replicas []*gosmo.AvailabilityReplica) map[string]*gosmo.AvailabilityReplica {
	byName := make(map[string]*gosmo.AvailabilityReplica, len(replicas))
	for _, r := range replicas {
		byName[strings.ToLower(r.ReplicaServerName)] = r
	}
	return byName
}

// agMissingReplicaErr is the error when an edited replica has left the group.
func agMissingReplicaErr(name string) error {
	return fmt.Errorf("replica %q is no longer part of this availability group — refresh the page and try again", name)
}

func pageAGGeneral(sc *db.ServerConn, agName string) propPage {
	return propPage{
		title: "General",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			ag, err := agOnPrimary(ctx, sc, agName)
			if err != nil {
				return nil, nil, err
			}
			replicas, err := ag.Replicas(ctx)
			if err != nil {
				return nil, nil, err
			}
			dbs, err := ag.Databases(ctx)
			if err != nil {
				return nil, nil, err
			}

			edits := slicex.Map(replicas, agReplicaEditFrom)

			// -- group-level rows --

			// Required synchronous secondaries can't exceed the replica count
			// less the primary.
			maxRequiredSync := max(int64(len(replicas)-1), 0)
			requiredSyncRow := propsheet.Int("Required sync secondaries", int64(ag.RequiredSynchronizedSecondariesToCommit), 0, maxRequiredSync, "")
			dbFailoverRow := propsheet.Check("Database level health detection", ag.DBFailover)
			dtcRow := propsheet.Check("Per database DTC support", ag.DTCSupport)
			failureLevelRow := propsheet.Select("Failure condition level", agFailureConditionItems,
				agFailureConditionIndex(ag.FailureConditionLevel))
			healthTimeoutRow := propsheet.Int("Health check timeout", int64(ag.HealthCheckTimeout), 15000, 4294967295, "ms")

			// -- databases grid (read-only) --

			dbGrid := controls.NewDataGrid()
			dbGrid.SetData([]string{"Database name", "Synchronization state"}, agDatabaseRows(dbs))

			// -- replica grid and its detail rows --

			replicaHeaders := []string{"Server instance", "Role", "Availability mode", "Failover mode",
				"Connections in primary role", "Readable secondary", "Seeding mode", "Session timeout (s)"}
			roleByName := map[string]string{}
			for _, r := range replicas {
				roleByName[strings.ToLower(r.ReplicaServerName)] = string(r.Role)
			}
			replicaRows := func() [][]string {
				return slicex.Map(edits, func(e *agReplicaEdit) []string {
					return []string{
						e.name, roleByName[strings.ToLower(e.name)],
						e.availabilityMode, e.failoverMode,
						e.primaryRole, e.secondaryRole, e.seedingMode,
						strconv.Itoa(e.sessionTimeout),
					}
				})
			}
			grid := controls.NewDataGrid()
			grid.SetData(replicaHeaders, replicaRows())
			grid.SetCellCursor(true)

			// Failover mode is constrained by cluster type: EXTERNAL accepts
			// only EXTERNAL, NONE only MANUAL (else Msg 47101). Narrowing the
			// dropdown is the gate; SetChoices re-widens it for an
			// already-illegal stored value so it can be seen and fixed.
			failoverModeItems, clusterWhy := agFailoverModesFor(string(ag.ClusterType))

			modeRow := agSelect("Availability mode", agCommitModeItems)
			failoverRow := agSelect("Failover mode", failoverModeItems)
			primaryRoleRow := agSelect("Connections in primary role", agPrimaryRoleItems)
			secondaryRoleRow := agSelect("Readable secondary", agSecondaryRoleItems)
			seedingRow := agSelect("Seeding mode", agSeedingModeItems)
			timeoutRow := propsheet.Int("Session timeout", 10, 5, 3600, "s")

			selected := func() *agReplicaEdit {
				i := grid.SelectedRow()
				if i < 0 || i >= len(edits) {
					return nil
				}
				return edits[i]
			}
			var current *agReplicaEdit
			// commitCurrent folds the detail rows into their replica before the
			// selection moves.
			commitCurrent := func() {
				if current == nil {
					return
				}
				current.availabilityMode = modeRow.PreservedValue()
				current.failoverMode = failoverRow.PreservedValue()
				current.primaryRole = primaryRoleRow.PreservedValue()
				current.secondaryRole = secondaryRoleRow.PreservedValue()
				current.seedingMode = seedingRow.PreservedValue()
				if n, err := timeoutRow.IntValue(); err == nil {
					current.sessionTimeout = int(n)
				}
			}
			syncFromSelection := func() {
				current = selected()
				if current == nil {
					return
				}
				// CONFIGURATION_ONLY shows on a replica that has it and is never
				// offered: neither changing to it nor from it is allowed.
				modeRow.SetChoices(agCommitModeItems, current.availabilityMode)
				failoverRow.SetChoices(failoverModeItems, current.failoverMode)
				primaryRoleRow.SetChoices(agPrimaryRoleItems, current.primaryRole)
				secondaryRoleRow.SetChoices(agSecondaryRoleItems, current.secondaryRole)
				seedingRow.SetChoices(agSeedingModeItems, current.seedingMode)
				timeoutRow.SetValue(strconv.Itoa(current.sessionTimeout))
				agEnableReplicaSettings(current.origAvailabilityMode, modeRow, failoverRow, primaryRoleRow, secondaryRoleRow, seedingRow)
			}
			reload := propsheet.BindGridDetail(grid, replicaHeaders, replicaRows, commitCurrent, syncFromSelection)
			detail := []propsheet.Row{modeRow, failoverRow, primaryRoleRow, secondaryRoleRow, seedingRow, timeoutRow}
			onDetailEdit(detail, func() {
				previewEdit(current, commitCurrent, func() { redrawGrid(grid, replicaHeaders, replicaRows()) })
			})

			gridRow := propsheet.NewGridRow(grid, 9)
			gridRow.DirtyFn = func() bool {
				return slices.ContainsFunc(edits, (*agReplicaEdit).dirty)
			}
			gridRow.RevertFn = func() {
				for i, r := range replicas {
					edits[i] = agReplicaEditFrom(r)
				}
				current = nil
				reload()
			}

			rows := []propsheet.Row{
				propsheet.Section("Availability group"),
				propsheet.Static("Name", ag.Name),
				propsheet.Static("Cluster type", orDefault(string(ag.ClusterType), "WSFC (not reported before SQL Server 2017)")),
				propsheet.Static("Primary replica", orDefault(ag.PrimaryReplicaServerName, "(not visible from here)")),
				propsheet.Static("Synchronization health", orDefault(string(ag.SynchronizationHealth), "(unknown)")),
				propsheet.Static("Basic availability group", boolStr(ag.BasicFeatures)),
				propsheet.Static("Contained", boolStr(ag.IsContained)),
			}
			// REQUIRED_SYNCHRONIZED_SECONDARIES_TO_COMMIT is SQL Server 2017+; before
			// it the row would only offer a SET the server cannot parse. Left off,
			// it is never dirty, so apply never sends it.
			if agClusterTypeChoosable(sc.Server.Info()) {
				rows = append(rows, requiredSyncRow)
			}
			rows = append(rows,
				dbFailoverRow,
				dtcRow,
				propsheet.Section("Health detection"),
				failureLevelRow,
				healthTimeoutRow,
			)
			if len(failoverModeItems) == 1 {
				rows = append(rows, propsheet.Note(fmt.Sprintf("Cluster type %s %s, so every replica's failover mode must be %s — the dropdown offers nothing else.",
					strings.ToUpper(orDefault(string(ag.ClusterType), "WSFC")), clusterWhy, failoverModeItems[0])))
			}
			if strings.EqualFold(string(ag.ClusterType), "EXTERNAL") {
				rows = append(rows, propsheet.Note("A resource agent may also maintain the required-synchronized-secondaries setting itself and reassert its own value."))
			}
			rows = append(rows,
				propsheet.Section("Availability databases"),
				propsheet.NewGridRow(dbGrid, 7),
				propsheet.Note("Databases are added to and removed from the group through the Availability Databases folder in Object Explorer."),
				propsheet.Section("Availability replicas"),
				gridRow,
				propsheet.Section("Selected replica"),
			)
			rows = append(rows, detail...)
			f := propsheet.NewForm(rows...)
			f.SetCommit(commitCurrent)

			apply := func(ctx context.Context) error {
				ag, err := agOnPrimary(ctx, sc, agName)
				if err != nil {
					return err
				}
				if requiredSyncRow.Dirty() {
					n, err := requiredSyncRow.IntValue()
					if err != nil {
						return err
					}
					if err := ag.SetRequiredSynchronizedSecondariesToCommit(ctx, int(n)); err != nil {
						return err
					}
				}
				if dbFailoverRow.Dirty() {
					if err := ag.SetDBFailover(ctx, dbFailoverRow.Checked()); err != nil {
						return err
					}
				}
				if dtcRow.Dirty() {
					if err := ag.SetDTCSupport(ctx, dtcRow.Checked()); err != nil {
						return err
					}
				}
				if failureLevelRow.Dirty() {
					if err := ag.SetFailureConditionLevel(ctx, failureLevelRow.Selected()+1); err != nil {
						return err
					}
				}
				if healthTimeoutRow.Dirty() {
					ms, err := healthTimeoutRow.IntValue()
					if err != nil {
						return err
					}
					if err := ag.SetHealthCheckTimeout(ctx, int(ms)); err != nil {
						return err
					}
				}
				return applyAGReplicaEdits(ctx, ag, edits)
			}
			return f, apply, nil
		},
	}
}

// applyAGReplicaEdits writes each changed replica setting as its own ALTER,
// against replicas re-read from the primary.
func applyAGReplicaEdits(ctx context.Context, ag *gosmo.AvailabilityGroup, edits []*agReplicaEdit) error {
	if !agAnyReplicaDirty(edits) {
		return nil
	}
	replicas, err := ag.Replicas(ctx)
	if err != nil {
		return err
	}
	byName := agReplicasByName(replicas)
	for _, e := range edits {
		if !e.dirty() {
			continue
		}
		r := byName[strings.ToLower(e.name)]
		if r == nil {
			return agMissingReplicaErr(e.name)
		}
		if err := applyAGReplicaModes(ctx, r, e); err != nil {
			return err
		}
		if e.primaryRole != e.origPrimaryRole {
			if err := r.SetPrimaryRoleAllowConnections(ctx, gosmo.AllowConnections(e.primaryRole)); err != nil {
				return err
			}
		}
		if e.secondaryRole != e.origSecondaryRole {
			if err := r.SetSecondaryRoleAllowConnections(ctx, gosmo.AllowConnections(e.secondaryRole)); err != nil {
				return err
			}
		}
		if e.seedingMode != e.origSeedingMode {
			if err := r.SetSeedingMode(ctx, gosmo.SeedingMode(e.seedingMode)); err != nil {
				return err
			}
		}
		if e.sessionTimeout != e.origSessionTimeout {
			if err := r.SetSessionTimeout(ctx, e.sessionTimeout); err != nil {
				return err
			}
		}
	}
	return nil
}

// applyAGReplicaModes writes the availability and failover modes. AUTOMATIC
// failover is supported only with synchronous commit, so a replica leaving
// AUTOMATIC does that before its availability mode changes, and any other
// change writes the availability mode first.
func applyAGReplicaModes(ctx context.Context, r *gosmo.AvailabilityReplica, e *agReplicaEdit) error {
	setFailover := func() error {
		if e.failoverMode == e.origFailoverMode {
			return nil
		}
		return r.SetFailoverMode(ctx, gosmo.FailoverMode(e.failoverMode))
	}
	setAvailability := func() error {
		if e.availabilityMode == e.origAvailabilityMode {
			return nil
		}
		return r.SetAvailabilityMode(ctx, gosmo.AvailabilityMode(e.availabilityMode))
	}
	first, second := setAvailability, setFailover
	if e.origFailoverMode == string(gosmo.FailoverAutomatic) {
		first, second = setFailover, setAvailability
	}
	if err := first(); err != nil {
		return err
	}
	return second()
}

func agAnyReplicaDirty(edits []*agReplicaEdit) bool {
	return slices.ContainsFunc(edits, (*agReplicaEdit).dirty)
}

// agFailureConditionIndex maps a level to its row, clamped to the list.
func agFailureConditionIndex(level int) int {
	if level < 1 || level > len(agFailureConditionItems) {
		return 0
	}
	return level - 1
}

// agDatabaseRows renders the group's databases for General's read-only grid,
// one row per database with every distinct replica state (as agDatabaseLabel).
func agDatabaseRows(dbs []*gosmo.AvailabilityDatabase) [][]string {
	summaries := summarizeAGDatabases(dbs)
	rows := make([][]string, len(summaries))
	for i, s := range summaries {
		state := cmp.Or(strings.Join(s.States, ", "), "(not seeded on any replica)")
		if s.Suspended {
			state += " (suspended)"
		}
		rows[i] = []string{s.Name, state}
	}
	return rows
}
