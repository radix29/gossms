# Replication bugs: fix plan

Bug hunt of 2026-12-24 over gossms, gosmo and tuikit. Found 12 bugs: 5 in
gosmo, 4 in gossms, 3 across both; none in tuikit. Fixed items are marked.
Delete this file when the last item lands.

**How each was confirmed:** *live* = seen on win10cli (17) or on a
two-publisher distributor on ubusql1/ubusql2; *test* = a throwaway unit test.
2016/2017 have no Replication feature and were not used.

## Wrong information in Replication Monitor

1. **FIXED (gosmo, uncommitted; unit test only).** **Merge warnings carry the
   wrong text** (gosmo, live).
   `replication_monitor.go:90` `monitorWarningBits`. Measured by enabling one
   threshold at a time:

   | Bit | Server means | gosmo says |
   |---|---|---|
   | 16 | run duration, fast link | run speed, fast link |
   | 32 | run duration, slow link | same (correct) |
   | 64 | run speed, fast link | run speed, slow link |
   | 128 | run speed, slow link | "warning 128" |

   Fix the table. Bits 4 and 8 never fired, even for an expired merge
   subscription; leave 4, let 8 read as its value until it is measured.
   `replication_test.go:90` uses 128 as its undocumented bit: pick another.

2. **Two publishers with the same database and publication name are mixed up**
   (gosmo, live). `sp_replmonitorhelppublication` without `@publisher`
   aggregates by database and name only: UBUSQL1's row listed UBUSQL2's
   Snapshot and Log Reader agents, and UBUSQL2 showed a subscription it does not
   have. Fix `MonitorPublications` (`replication_monitor.go:268`): when the
   result names more than one publisher, call again per publisher with
   `@publisher`. Not yet proven to give right figures; check it live first.
   Launch Replication Monitor also matches by database and name only
   (`pubIndexByName`): prefer the publisher the node's server is.

3. **A merge publication shows another database's Log Reader** (both, live).
   The procedure's cursor does not reset the agent names between rows, so
   `rb_z_merge` got `gossms_rb_tran`'s Log Reader. A snapshot publication gets
   its database's Log Reader too, which does not serve it. Fix: gosmo blanks
   `LogReaderAgent` for merge and snapshot; `joinReplication`
   (`replication_monitor_panel_load.go:179`) accepts an agent only if its
   publisher and database (Snapshot Agent: publication too) match.

4. **"Expires in" is 24 times too short for a merge retention in days** (gosmo,
   live). 14 days shows as `14 h`; the server adds a day-unit retention as
   hours. 2 weeks is right (336 h). Fix in `MonitorSubscriptions`: for a
   day-unit merge publication compute last sync + retention days.
   `MonitorPublication.RetentionUnit` (`:301`) is wrong for the same reason:
   the procedure never fills the unit, so 2 weeks reads as 2 days. Read it from
   `MSpublications`; if `replmonitor` may not, return nil/empty, not a guess.

5. **An expired subscription shows a negative time** (gossms, live):
   `-1822 h`, `-48 h`. `replication_monitor_panel_load.go:290`: say `Expired`
   when the value is 0 or less.

6. **A refresh moves the selected action, and a failed one loses the selected
   publication** (gossms, test). `applyActions` (`:695`) keeps the row index
   while new actions are added on top, so the cursor went from `b` to `c`.
   `applySnapshot` (`:409`) clears the snapshot on an error, so the next good
   read starts at row 0. Fix: restore the action by key (time + message);
   remember the last publication key across an error.

## Wrong or missing information in Object Explorer and Properties

7. **A login that cannot read a published database sees an empty Local
   Publications, with no reason** (both, live). The user is in the database but
   has no SELECT on `syspublications`, so `OBJECT_ID` is NULL and gosmo reads
   "none", while `Readable` says true. gosmo's comment "readable by any user of
   that database" (`replication.go:50`) is wrong. Fix: `Readable` also needs
   the replication tables to be visible in that database; gossms's existing
   "not visible" row then appears. Reword it to "no permission".

8. **Filters are missing** (both, live). Join filters
   (`sysmergesubsetfilters`) and manual filters (`sysarticles.filter`, a
   procedure) read as "(none)", and Filter Rows then claims "every row of every
   published table is replicated" (`replication_props.go:230`). Fix: gosmo adds
   the join filters and the filter procedure to `Article`; the Articles, Filter
   Rows and Details views show them.

9. **A subscription with a shared agent has no publication name** (both, live).
   With `independent_agent = false` the subscriber stores an empty name, so the
   tree ends in `: ` and Properties shows a blank. Fix: show "(all publications
   using the shared agent)" in the label, Details and Properties. Keep the
   empty name as the lookup key.

10. **A merge pull subscription shows Agent job "(none)"** (gosmo, live). The
    job exists; `MSsubscription_properties.job_step_uid` joined to
    `msdb.dbo.sysjobsteps.step_uid` finds it. Fix in
    `localMergeSubscriptionColumns` (`replication_subscription.go:220`). Where
    msdb is not readable, or for push, show "not recorded" instead of "(none)".

11. **An anonymous subscription says its agent runs at the Distributor
    (push)** (gossms, live). `replication_props.go:409` tests for Pull only;
    anonymous runs at the subscriber.

12. **A synonym article shows as "type 160"** (gosmo, live). Add
    `160: "synonym schema only"` to `articleTypeNames` (`replication.go:605`);
    only the merge map has it.

## Order of work

1. gosmo, small: 1, 12, 10.
2. gosmo, monitor: 2, 3, 4. Share one live run on two publishers.
3. gossms, small: 5, 11, 9, 6.
4. Both: 7, 8. New gosmo fields first, then the views.

## Verification

- A unit test per item that fails before the fix. 3, 5, 6, 9 and 11 fit the
  existing fakes in `replication_monitor_panel_test.go` and
  `replication_props_page_test.go`.
- Extend gosmo `testdata/replication/setup.sql` and `teardown.sql` with: a merge
  publication sorting after the transactional one, with a join filter and a
  retention in weeks; two publications sharing an agent; a synonym and a
  manual-filter article; an anonymous pull subscription.
- Item 2 needs two publishers: ubusql1 as distributor for itself and ubusql2.
  `sp_adddistributor` there needs `@encrypt_distributor_connection =
  'optional'` and `@trust_distributor_certificate = 'yes'`.
- Drive the built binary for every changed view, then run both suites.

## Smaller, not planned

- `Agents` reports latency 0 for a Distribution or Log Reader agent that has
  reported none (`replication_monitor.go:568`): use `intp`.
- An anonymous Distribution Agent's `SubscriberDB` probably keeps the `-<id>`
  suffix gosmo strips for merge only (from the procedure's source, not run).
- `MonitorPublishers` returned nothing, without an error, to a `replmonitor`
  member. gossms does not call it.
