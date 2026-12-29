package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// new_ag_pages.go builds New Availability Group's two pages. Both edit the same
// NewAGDialog state (the replica list in particular) because everything goes
// into one CREATE AVAILABILITY GROUP rather than a create followed by ALTERs.

// agClusterTypeItems are the CLUSTER_TYPE values in the order worth offering:
// EXTERNAL first because a Linux instance is where it must be chosen. WSFC is
// the server's default and the only one that works with none stated.
var agClusterTypeItems = []string{"EXTERNAL", "WSFC", "NONE"}

// agClusterTypeChoosable reports whether CREATE AVAILABILITY GROUP takes a
// CLUSTER_TYPE on this instance (unread, nil or Azure = newest). Before SQL
// Server 2017 the clause does not parse and WSFC is the only kind there is.
func agClusterTypeChoosable(info *gosmo.ServerInfo) bool {
	return info.AtLeast(gosmo.SQLServer2017)
}

// agContainedOffered reports whether a contained group can be created: SQL
// Server 2022+.
func agContainedOffered(info *gosmo.ServerInfo) bool {
	return info.AtLeast(gosmo.SQLServer2022)
}

func (d *NewAGDialog) buildPages(pf *newAGPrefetch) {
	d.databases = append([]newAGDatabase(nil), pf.databases...)
	d.replicas = nil
	if pf.blocker == "" {
		// The primary's failover mode is the one the default cluster type takes:
		// EXTERNAL where the type can be chosen (it is offered first), MANUAL on a
		// WSFC-only instance, which has no EXTERNAL mode either.
		failoverMode := agDefaultFailoverMode(agClusterTypeItems[0])
		if !agClusterTypeChoosable(pf.info) {
			failoverMode = agDefaultFailoverMode("WSFC")
		}
		d.replicas = []*newAGReplica{{
			name:             pf.primaryName,
			endpointURL:      pf.primaryEndpoint,
			availabilityMode: "SYNCHRONOUS_COMMIT",
			failoverMode:     failoverMode,
			seedingMode:      "AUTOMATIC",
			primaryRole:      "ALL",
			secondaryRole:    "NO",
			backupPriority:   50,
			sessionTimeout:   10,
			isPrimary:        true,
		}}
	}

	d.buildGeneralPage(pf)
	d.buildBackupPage(pf)

	d.objectName = func() string { return strings.TrimSpace(d.groupName) }
	// The request is built here on the UI goroutine and the step captures it; the
	// step runs on the pipeline's goroutine.
	var req gosmo.CreateAvailabilityGroupRequest
	d.preflight = func() error {
		if pf.blocker != "" {
			return fmt.Errorf("%s", pf.blocker)
		}
		if d.commitGeneralPage != nil {
			d.commitGeneralPage()
		}
		if err := validateNewAG(d.objectName(), d.clusterType, d.replicas, pf.existingGroups); err != nil {
			return err
		}
		var err error
		req, err = d.request()
		return err
	}
	d.applyFns[0] = func(ctx context.Context) error { return d.createGroup(ctx, req) }
}

func (d *NewAGDialog) buildGeneralPage(pf *newAGPrefetch) {
	if pf.blocker != "" {
		d.forms[0] = propsheet.NewForm(
			propsheet.Section("Availability group"),
			propsheet.Note(pf.blocker),
		)
		return
	}

	nameRow := propsheet.Text("Availability group name", "", 30)
	clusterRow := propsheet.Select("Cluster type", agClusterTypeItems, 0)
	requiredSyncRow := propsheet.Int("Required sync secondaries", 0, 0, 2, "")
	dbFailoverRow := propsheet.Check("Database level health detection", false)
	dtcRow := propsheet.Check("Per database DTC support", false)
	containedRow := propsheet.Check("Contained", false)

	// Rows an older instance cannot take are left off rather than disabled:
	// CREATE there is a syntax error for each, and the server's message names
	// only the keyword.
	choosable := agClusterTypeChoosable(pf.info)
	contained := agContainedOffered(pf.info)

	dbGridRow, includeRow, commitDatabases := d.databaseRows()
	replicaRows, commitReplicas := d.replicaRows(choosable)

	d.commitGeneralPage = func() {
		commitDatabases()
		commitReplicas()
		d.groupName = nameRow.Value()
		d.clusterType = "WSFC"
		d.requiredSync = nil
		if choosable {
			d.clusterType = clusterRow.Value()
			if n, err := requiredSyncRow.IntValue(); err == nil {
				d.requiredSync = new(int(n))
			}
		}
		d.dbFailover = dbFailoverRow.Checked()
		d.dtcSupport = dtcRow.Checked()
		d.contained = contained && containedRow.Checked()
	}
	rows := []propsheet.Row{propsheet.Section("Availability group"), nameRow}
	if choosable {
		rows = append(rows, clusterRow, requiredSyncRow)
	} else {
		rows = append(rows, propsheet.Static("Cluster type", "WSFC"))
	}
	rows = append(rows, dbFailoverRow, dtcRow)
	if contained {
		rows = append(rows, containedRow)
	}
	if choosable {
		rows = append(rows,
			propsheet.Note("Cluster type EXTERNAL is an externally managed cluster — Pacemaker on Linux, which then owns failover. NONE is a read-scale group with no cluster manager and only forced failover. WSFC needs a Windows Server Failover Cluster under the instance."),
			propsheet.Note("The cluster type fixes every replica's failover mode: EXTERNAL requires EXTERNAL, NONE requires MANUAL, WSFC takes MANUAL or AUTOMATIC. Set each replica's below to match."))
	} else {
		rows = append(rows, propsheet.Note("Before SQL Server 2017 every availability group runs on a Windows Server Failover Cluster: there is no cluster type to choose and no required-synchronized-secondaries setting. Each replica's failover mode is MANUAL or AUTOMATIC."))
	}
	rows = append(rows,
		propsheet.Section("Availability databases"),
		dbGridRow, includeRow,
		propsheet.Note("Each database must be in the FULL recovery model with a full backup taken since, read-write, multi-user, with AUTO_CLOSE off and no mirroring — one failing any is listed below rather than offered. Databases can also be added after the group exists."),
	)
	if len(pf.excluded) > 0 {
		rows = append(rows, propsheet.Section("Databases not offered"))
		for _, line := range pf.excluded {
			rows = append(rows, propsheet.Note(line))
		}
	}
	rows = append(rows, replicaRows...)
	d.forms[0] = propsheet.NewForm(rows...)
}

// validateNewAG rejects what the server would, with an explanation of why.
//
// The two cluster-type rules are caught here rather than left to CREATE: both
// follow from what the cluster type *means*, and the server's errors name
// neither the replica nor the reason.
func validateNewAG(name, clusterType string, replicas []*newAGReplica, existing *nameSet) error {
	if name == "" {
		return fmt.Errorf("availability group name is required")
	}
	if existing.Has(name) {
		return fmt.Errorf("an availability group named %q already exists on this instance", name)
	}
	if len(replicas) < 2 {
		return fmt.Errorf("an availability group needs at least one secondary replica — add one on the General page")
	}
	for _, r := range replicas {
		if r.endpointURL == "" {
			return fmt.Errorf("replica %s has no endpoint URL", r.name)
		}
		if r.availabilityMode == agConfigurationOnly {
			if !strings.EqualFold(clusterType, "EXTERNAL") {
				return fmt.Errorf("only cluster type EXTERNAL takes a %s replica — set the availability mode of %s to one of the commit modes", agConfigurationOnly, r.name)
			}
			continue // it has no failover mode
		}
		allowed, why := agFailoverModesFor(clusterType)
		if !slices.ContainsFunc(allowed, func(m string) bool { return strings.EqualFold(m, r.failoverMode) }) {
			return fmt.Errorf("cluster type %s %s, so %s cannot use failover mode %s — set it to %s",
				strings.ToUpper(orDefault(clusterType, "WSFC")), why, r.name, r.failoverMode,
				strings.Join(allowed, " or "))
		}
	}
	return nil
}

// agFailoverModesFor is which failover modes a cluster type permits, and the
// clause explaining why, for the error message.
//
// Not a preference, and the server's errors don't name the replica:
// CLUSTER_TYPE = NONE is rejected with Msg 47101 ("only supports MANUAL failover
// mode"), and EXTERNAL requires the mode of the same name because the external
// cluster manager owns failover. Both verified against SQL Server 2025.
func agFailoverModesFor(clusterType string) (allowed []string, why string) {
	switch strings.ToUpper(clusterType) {
	case "EXTERNAL":
		return []string{"EXTERNAL"}, "hands failover to the external cluster manager"
	case "NONE":
		return []string{"MANUAL"}, "has no cluster manager to arbitrate a failover"
	default:
		return []string{"MANUAL", "AUTOMATIC"}, "is a Windows Server Failover Cluster, which arbitrates failover itself"
	}
}

// databaseRows builds the include-a-database grid and the checkbox that edits
// the selected row: the Properties pages' grid-plus-detail-row idiom, as
// propsheet has no multi-select row type.
func (d *NewAGDialog) databaseRows() (propsheet.Row, propsheet.Row, func()) {
	headers := []string{"Database name", "In the group"}
	rowsFor := func() [][]string {
		return slicex.Map(d.databases, func(db newAGDatabase) []string { return []string{db.name, boolStr(db.included)} })
	}
	grid := controls.NewDataGrid()
	grid.SetData(headers, rowsFor())
	grid.SetCellCursor(true)

	includeRow := propsheet.Check("Include the selected database", false)

	current := -1
	commit := func() {
		if current >= 0 && current < len(d.databases) {
			d.databases[current].included = includeRow.Checked()
		}
	}
	sync := func() {
		current = grid.SelectedRow()
		if current >= 0 && current < len(d.databases) {
			includeRow.SetChecked(d.databases[current].included)
		}
	}
	reload := propsheet.BindGridDetail(grid, headers, rowsFor, commit, sync)
	onDetailEdit([]propsheet.Row{includeRow}, func() {
		commit()
		redrawGrid(grid, headers, rowsFor())
	})

	// The inclusions the page opened with: nothing, since the group doesn't exist.
	// RevertFn needs its own baseline because the state it restores lives on the
	// dialog, not the grid: otherwise Ctrl+Z emptied the name field, said
	// "Reverted to the loaded values", and left every ticked database queued for
	// the CREATE.
	baseline := slices.Clone(d.databases)

	gridRow := propsheet.NewGridRow(grid, 7)
	// The grid mirrors state the checkbox owns, so redraw it from that state
	// whenever the checkbox is read back; the row is never edited in place.
	gridRow.DirtyFn = func() bool {
		commit()
		reload()
		return slices.ContainsFunc(d.databases, func(db newAGDatabase) bool { return db.included })
	}
	gridRow.RevertFn = func() {
		d.databases = slices.Clone(baseline)
		reload()
	}
	return gridRow, includeRow, commit
}

// replicaRows builds the replica grid, its per-replica detail rows, and the
// add/remove controls. clusterTypeChoosable is whether the instance has a
// cluster type to choose, without which no replica can be configuration-only.
func (d *NewAGDialog) replicaRows(clusterTypeChoosable bool) ([]propsheet.Row, func()) {
	headers := []string{"Server instance", "Role", "Availability mode", "Failover mode",
		"Seeding mode", "Connections in primary role", "Readable secondary", "Endpoint URL"}
	rowsFor := func() [][]string {
		rows := make([][]string, len(d.replicas))
		for i, r := range d.replicas {
			role := "Secondary"
			if r.isPrimary {
				role = "Primary"
			}
			rows[i] = []string{r.name, role, r.availabilityMode, r.failoverMode,
				r.seedingMode, r.primaryRole, r.secondaryRole, r.endpointURL}
			if r.availabilityMode == agConfigurationOnly {
				// Settings kept on the replica in case the mode is changed back,
				// but none of them is written.
				rows[i][3], rows[i][4], rows[i][5], rows[i][6] = "—", "—", "—", "—"
			}
		}
		return rows
	}
	grid := controls.NewDataGrid()
	grid.SetData(headers, rowsFor())
	grid.SetCellCursor(true)

	modeRow := agSelect("Availability mode", agCommitModeItems)
	failoverRow := agSelect("Failover mode", agFailoverModeItems)
	seedingRow := agSelect("Seeding mode", agSeedingModeItems)
	primaryRoleRow := agSelect("Connections in primary role", agPrimaryRoleItems)
	secondaryRoleRow := agSelect("Readable secondary", agSecondaryRoleItems)
	timeoutRow := propsheet.Int("Session timeout", 10, 5, 3600, "s")
	addNameRow := propsheet.Text("Instance to add", "", 30)
	addNameRow.SetValidate(propsheet.NotAdded("replica", "Add Replica"))

	enableSettings := func() {
		agEnableReplicaSettings(modeRow.Value(), failoverRow, seedingRow, primaryRoleRow, secondaryRoleRow)
	}

	current := -1
	commit := func() {
		if current < 0 || current >= len(d.replicas) {
			return
		}
		r := d.replicas[current]
		r.availabilityMode = modeRow.Value()
		r.failoverMode = failoverRow.Value()
		r.seedingMode = seedingRow.Value()
		r.primaryRole = primaryRoleRow.Value()
		r.secondaryRole = secondaryRoleRow.Value()
		if n, err := timeoutRow.IntValue(); err == nil {
			r.sessionTimeout = int(n)
		}
	}
	sync := func() {
		current = grid.SelectedRow()
		if current < 0 || current >= len(d.replicas) {
			return
		}
		r := d.replicas[current]
		// The cluster type is the row above's and may still change, so the mode is
		// offered on every secondary and validateNewAG holds the two together, as
		// for the failover modes.
		modes := agAvailabilityModeItems
		if r.isPrimary || !clusterTypeChoosable {
			modes = agCommitModeItems
		}
		modeRow.SetChoices(modes, r.availabilityMode)
		failoverRow.SetChoices(agFailoverModeItems, r.failoverMode)
		seedingRow.SetChoices(agSeedingModeItems, r.seedingMode)
		primaryRoleRow.SetChoices(agPrimaryRoleItems, r.primaryRole)
		secondaryRoleRow.SetChoices(agSecondaryRoleItems, r.secondaryRole)
		timeoutRow.SetValue(strconv.Itoa(r.sessionTimeout))
		enableSettings()
	}
	reload := propsheet.BindGridDetail(grid, headers, rowsFor, commit, sync)
	detail := []propsheet.Row{modeRow, failoverRow, seedingRow, primaryRoleRow, secondaryRoleRow, timeoutRow}
	onDetailEdit(detail, func() {
		enableSettings()
		if current >= 0 && current < len(d.replicas) {
			previewEdit(d.replicas[current], commit, func() { redrawGrid(grid, headers, rowsFor()) })
		}
	})

	addBtn := widgets.NewButton("Add Replica", func() {
		commit()
		d.addReplica(strings.TrimSpace(addNameRow.Value()), func() {
			addNameRow.SetValue("")
			reload()
		})
	})
	removeBtn := widgets.NewButton("Remove Replica", func() {
		commit()
		if current < 0 || current >= len(d.replicas) {
			return
		}
		if d.replicas[current].isPrimary {
			d.SetMessage("The primary replica is the instance the group is created on and cannot be removed.", true)
			return
		}
		d.replicas = append(d.replicas[:current], d.replicas[current+1:]...)
		current = -1
		reload()
	})

	// The replica list the page opened with. Same reason databaseRows keeps one:
	// otherwise Ctrl+Z reverted the visible rows but left added replicas and
	// committed per-replica modes in the request. It restores the whole list,
	// backup priorities included (set on the Backup Preferences page but stored on
	// these replicas; an unapplied dialog has no other baseline).
	baseline := cloneAGReplicas(d.replicas)

	gridRow := propsheet.NewGridRow(grid, 8)
	gridRow.DirtyFn = func() bool {
		commit()
		reload()
		return len(d.replicas) > 1
	}
	gridRow.RevertFn = func() {
		d.replicas = cloneAGReplicas(baseline)
		current = -1
		reload()
	}

	rows := []propsheet.Row{
		propsheet.Section("Availability replicas"),
		gridRow,
		propsheet.Section("Selected replica"),
	}
	rows = append(rows, detail...)
	if clusterTypeChoosable {
		rows = append(rows, propsheet.Note("CONFIGURATION_ONLY makes a secondary a witness: it stores the group's configuration and no databases, and has only a session timeout to set. It needs cluster type EXTERNAL."))
	}
	return append(rows,
		propsheet.Section("Add a replica"),
		addNameRow,
		propsheet.Buttons(addBtn, removeBtn),
		propsheet.Note("A replica is reached with its own saved connection; one without is offered a Connect prompt pre-filled from this connection. It must already have a started database mirroring endpoint that this instance can connect to."),
		propsheet.Note("AUTOMATIC seeding copies the databases over the endpoint; the secondary is granted CREATE ANY DATABASE for it. MANUAL means restoring each database there WITH NORECOVERY and joining it afterwards."),
	), commit
}

// addReplica resolves an instance name to a replica: connect to it (with its
// own saved credentials if any), read its endpoint, and append it.
//
// The connect is worth doing rather than taking the name on trust: the endpoint
// URL must come from the instance itself, and one unreachable now can't join
// later.
func (d *NewAGDialog) addReplica(name string, done func()) {
	if name == "" {
		d.SetMessage("Type the instance name to add first.", true)
		return
	}
	for _, r := range d.replicas {
		if strings.EqualFold(r.name, name) {
			d.SetMessage(fmt.Sprintf("%s is already a replica of this group.", name), true)
			return
		}
	}

	d.probeReplicaEndpoint("adding an availability replica", name,
		func(peer *db.ServerConn, ep *gosmo.DatabaseMirroringEndpoint) {
			// Seeding and failover default to the primary's, nearly always what a second
			// replica of the same group wants.
			primary := d.replicas[0]
			d.replicas = append(d.replicas, &newAGReplica{
				name:             peer.Server.Name(),
				endpointURL:      ep.URL(),
				availabilityMode: primary.availabilityMode,
				failoverMode:     primary.failoverMode,
				seedingMode:      primary.seedingMode,
				primaryRole:      primary.primaryRole,
				secondaryRole:    primary.secondaryRole,
				backupPriority:   50,
				sessionTimeout:   10,
			})
			d.SetMessage(fmt.Sprintf("Added %s (%s).", peer.Server.Name(), ep.URL()), false)
			done()
		}, nil)
}

func (d *NewAGDialog) buildBackupPage(pf *newAGPrefetch) {
	if pf.blocker != "" {
		d.forms[1] = propsheet.NewForm(propsheet.Note(pf.blocker))
		return
	}

	prefRow := propsheet.Radio("Where should backups occur?", agBackupPreferenceLabels(), 0)

	headers := []string{"Server instance", "Backup priority", "Excluded"}
	rowsFor := func() [][]string {
		return slicex.Map(d.replicas, func(r *newAGReplica) []string {
			if r.availabilityMode == agConfigurationOnly {
				return []string{r.name, "—", boolStr(true)} // it has no databases to back up
			}
			return []string{r.name, strconv.Itoa(r.backupPriority), boolStr(r.backupPriority == 0)}
		})
	}
	grid := controls.NewDataGrid()
	grid.SetData(headers, rowsFor())
	grid.SetCellCursor(true)

	priorityRow := propsheet.Int("Backup priority", 50, 0, 100, "")

	current := -1
	commit := func() {
		if current < 0 || current >= len(d.replicas) {
			return
		}
		if n, err := priorityRow.IntValue(); err == nil {
			d.replicas[current].backupPriority = int(n)
		}
	}
	sync := func() {
		current = grid.SelectedRow()
		if current >= 0 && current < len(d.replicas) {
			priorityRow.SetValue(strconv.Itoa(d.replicas[current].backupPriority))
			agEnableReplicaSettings(d.replicas[current].availabilityMode, priorityRow)
		}
	}
	reload := propsheet.BindGridDetail(grid, headers, rowsFor, commit, sync)
	onDetailEdit([]propsheet.Row{priorityRow}, func() {
		if current >= 0 && current < len(d.replicas) {
			previewEdit(d.replicas[current], commit, func() { redrawGrid(grid, headers, rowsFor()) })
		}
	})

	// Priorities are keyed by replica name rather than snapshotted as a slice,
	// unlike the General page's baseline: the replica list belongs to that page,
	// and a replica added there after this page was built must survive a revert
	// here. A name missing from the map is such a replica and keeps its priority.
	basePriority := map[string]int{}
	for _, r := range d.replicas {
		basePriority[r.name] = r.backupPriority
	}

	gridRow := propsheet.NewGridRow(grid, 8)
	// The replica list is the General page's, and a replica added there after this
	// page was built must show up here. Rebuilding on every dirty check keeps the
	// two in step without a change notification.
	gridRow.DirtyFn = func() bool {
		commit()
		reload()
		return false
	}
	gridRow.RevertFn = func() {
		for _, r := range d.replicas {
			if p, ok := basePriority[r.name]; ok {
				r.backupPriority = p
			}
		}
		current = -1
		reload()
	}

	d.commitBackupPage = func() {
		commit()
		d.backupPreference = agBackupPreferenceItems[prefRow.Selected()].keyword
	}

	d.forms[1] = propsheet.NewForm(
		propsheet.Section("Automated backups"),
		prefRow,
		propsheet.Note("The preference is advisory: SQL Server does not enforce it. A backup job honours it by testing sys.fn_hadr_backup_is_preferred_replica before running."),
		propsheet.Section("Replica backup priorities"),
		gridRow,
		propsheet.Section("Selected replica"),
		priorityRow,
		propsheet.Note("Priority runs 1 (lowest) to 100 (highest). 0 excludes the replica from automated backups entirely."),
	)
}

// replicaEndpoint reads an instance's database mirroring endpoint and refuses
// the two states that give a group that looks created and never connects: no
// endpoint, and one that is not started.
func replicaEndpoint(ctx context.Context, sc *db.ServerConn) (*gosmo.DatabaseMirroringEndpoint, error) {
	ep, err := sc.Server.DatabaseMirroringEndpoint(ctx)
	if errors.Is(err, gosmo.ErrNotFound) {
		return nil, fmt.Errorf("%s has no database mirroring endpoint — create one there first; a replica without one can never connect", sc.Server.Name())
	}
	if err != nil {
		return nil, err
	}
	if ep.State != gosmo.EndpointStarted {
		return nil, fmt.Errorf("%s's database mirroring endpoint %q is %s, not STARTED", sc.Server.Name(), ep.Name, ep.State)
	}
	return ep, nil
}
