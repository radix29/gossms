# Availability group bugs: fix plan

Bug hunt of 2026-12-24 over gossms, gosmo and tuikit. Found 10 bugs: 1 in
gosmo, 6 in gossms, 3 across both; none in tuikit. Nothing is fixed yet.
Delete this file when the last item lands.

**How each was confirmed:** *app* = seen in the built gossms binary against
ubusql1/ubusql2 (SQL Server 2025); *server* = the statement was run there;
*test* = a throwaway unit test. All on disposable `CLUSTER_TYPE = NONE` groups,
except bug 3, which needed one Pacemaker failover of AAG1 and back. No WSFC
instance exists here, so nothing below is verified on WSFC.

## Destroys or misdirects

1. **Deleting a stale group drops the live one** (gossms, app).
   Remove Replica's confirmation says the removed instance keeps a stale entry
   "which only deleting the group there clears". Doing that ran `DROP
   AVAILABILITY GROUP` on the primary: the live group was gone, the stale entry
   stayed, and the status said "deleted". A second Delete fails with "not
   found", so gossms can never clear the entry.
   Cause: the removed instance still reports the old `primary_replica`, and
   `alwayson_menu.go:565` `deleteAvailabilityGroup` always follows it.
   Fix: before confirming, read the primary's replica list.
   - This instance is listed: today's behaviour, and name the primary the DROP
     runs on.
   - Not listed, or the primary has no such group: DROP on this instance, with
     a confirmation saying only the local entry goes.
   - Primary unreachable or not visible: refuse the cluster-wide delete, and
     offer the local one under its own wording.

2. **A distributed group breaks every group list** (both, app).
   `sys.availability_groups` has NULL settings for one, and gosmo scans them
   into `int`/`bool`: "converting NULL to int is unsupported".
   `availability_group.go:119` `agColumns`. With one distributed group present:
   - the Availability Groups folder shows only the error;
   - the Databases folder silently loses its synchronization labels;
   - `gossms db drop` fails for a database in no group;
   - `maint restore` over an existing database, New Availability Group and Add
     Database use the same read (from the code, not run).

   Fix in gosmo: `ISNULL` on `failure_condition_level`, `health_check_timeout`,
   `version`, `basic_features`, `dtc_support`, `db_failover`, `is_contained`.
   Fix in gossms, needed as soon as the read works: a distributed group's
   "replicas" and primary are *group* names. A build with only the gosmo fix
   offered to connect to a server called `aghunt_d1`. Label it "(Distributed)",
   never pass its primary to `Peer` (`resolveAGView`, `agOnPrimaryFollowed`),
   and disable the writes and Properties with a reason.

3. **After a failover, a listener connection believes it is still on the old
   instance** (both, app). Connected through `ubuaag`, both group labels were
   inverted after AAG1 moved, and the folder offered to connect to the instance
   it was already on.
   Cause: `Server.Name()` is read once at connect, but the pool reconnects to
   the new primary. `IsLocalPrimary` and `db.ServerConn.isSelf`
   (`peer.go:273`) both compare against it, so an operation meant for the old
   instance would run on the new one (from the code, not run).
   Fix: have the group read return the server's current name in the same query
   and use that in `IsLocalPrimary`; give `isSelf` a current name too. `info` is
   read from several goroutines, so do not overwrite it in place.

4. **Resume Data Movement reports success and does nothing** (gossms, app).
   One secondary suspended itself; on the primary the menu offered only Resume,
   which reported "Data movement resumed" while the copy stayed suspended. The
   reverse fails too (server): suspended on the primary, RESUME on a secondary
   has no effect. A forced failover leaves every old copy in this state.
   Cause: `explorer_alwayson.go:246` sets `AGSuspended` if *any* replica is
   suspended, but SUSPEND and RESUME act on the connected instance.
   Fix: choose the item from this instance's own row, read from the local
   connection as `agLocalDatabaseJoinState` does. Keep "Suspended" in the label
   and name the replica. After RESUME, re-read and report a copy still
   suspended.

## Wrong information

5. **"Est. data loss" is not zero on a synchronized replica** (gossms, app).
   With redo blocked by a reader, a SYNCHRONIZED secondary showed `1s`; it grows
   with the redo backlog. `last_commit_time` on a secondary follows redo, not
   the hardened log.
   Fix: `ag_dashboard.go:386` `agComputeDatabaseMetrics` returns a known zero
   when the state is SYNCHRONIZED.

6. **"Est. recovery" is `0s` for a replica that never connected** (gossms,
   app). An empty redo queue counts as "caught up" even with no data there.
   Fix: same function; zero is known only when the state is SYNCHRONIZED or
   SYNCHRONIZING, otherwise a dash. The "nothing queued" case in
   `ag_dashboard_test.go:419` sets no state and needs one.

7. **The group's label is stale after a failover** (gossms, app). The replica
   rows update, but the group above them still says "(Secondary)" on the new
   primary. `alwayson_menu.go:503` reloads only the replicas folder.
   Fix: reload the Availability Groups folder, keeping the group expanded.

## Refused by the server, or refused wrongly

8. **A configuration-only replica can never be created** (both; gosmo CREATE run
   live). Msg 47110: `FAILOVER_MODE` is not valid for one, and gosmo always
   writes it. The server accepted a replica with only `ENDPOINT_URL` and
   `AVAILABILITY_MODE`.
   Fix: `availability_group_create.go:137` `withClause` writes just those two
   for CONFIGURATION_ONLY. In New Availability Group and Add Replica, disable
   the other replica settings, skip the seeding grant, and allow the mode only
   for cluster type EXTERNAL (Msg 47114 otherwise).

9. **Properties offers a change to CONFIGURATION_ONLY** (gossms, server). ALTER
   refuses it for an existing replica, Msg 47113.
   Fix: `ag_props.go:264` offers the two commit modes; `SetChoices` still shows
   a replica that already is configuration-only. Correct
   `SetAvailabilityMode`'s comment in gosmo, but leave the method accepting it.

10. **Add Replica refuses an IPv6 endpoint URL** (gossms, test). SQL Server
    accepted `tcp://[fe80::1]:5022`; `ag_add_replica_dialog.go:224`
    `validateEndpointURL` cuts at the first colon and says "no usable port".
    Fix: `net.SplitHostPort` after the scheme.

## Order

1. Bug 1, on its own: it destroys a live group.
2. Bug 2, gosmo and gossms together. The gosmo half alone exposes the bad
   Connect prompt.
3. Bugs 3 and 4: both are about which instance an action runs on.
4. Bugs 5, 6, 7, then 8, 9, 10.

## Tests

- Each fix gets a unit test that fails without it. Bug 2: a `gosmotest` row with
  the NULLs, for the list and the by-name read. Bug 1: assert which connection
  received the DROP.
- Repeat each *app* case in the built binary, on disposable groups.
- When failing AAG1 over, wait until the new primary is promoted before `pcs
  resource clear`. Clearing early left it with no primary for about a minute
  during this hunt.
- Affected packages with `-race`, then the full suites of gosmo and gossms,
  `staticcheck`, and `deadcode` for gossms.

## Suspected, not counted

- WSFC: `applyAGReplicaEdits` (`ag_props.go:390`) writes the availability mode
  before the failover mode. Going from synchronous/automatic to
  asynchronous/manual in one Apply should fail, since asynchronous does not
  allow automatic failover. Needs a WSFC instance to confirm.
