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

2. **FIXED (both, uncommitted; checked live).** **Two publishers with the same
   database and publication name are mixed up** (gosmo, live).
   `sp_replmonitorhelppublication` without `@publisher` aggregates by database
   and name only; the Log Reader by database alone, so a publication whose name
   only one publisher has gets the wrong one too. `MonitorPublications` calls
   again per publisher when the result names more than one; measured right,
   Queue Reader included. `pubIndexByName` prefers the node's own server (unit
   test only: live, the own server sorted first anyway).

3. **FIXED (both, uncommitted; checked live).** **A merge publication shows
   another database's Log Reader** (both, live). The procedure's cursor does not
   reset the agent names between rows, and looks a Log Reader up for every type.
   gosmo blanks `LogReaderAgent` for merge and snapshot; `joinReplication` drops
   an agent whose publisher and database (Snapshot Agent: publication too) are
   not the publication's.

4. **FIXED (gosmo, uncommitted; checked live).** **"Expires in" is 24 times too
   short for a merge retention in days** (gosmo, live). 14 days showed as
   `14 h`; weeks and months were right, and a retention of 0 (never expires)
   showed as `0 h` and falling. `MonitorSubscriptions` corrects days and returns
   nil for 0; `MonitorPublication.RetentionUnit`, which the procedure never
   fills, is read from `MSpublications`. `replmonitor` may not read that table,
   so there the unit is empty and "Expires in" blank for every merge
   subscription.

5. **FIXED (gossms, uncommitted; checked live).** **An expired subscription
   shows a negative time** (gossms, live): `-1822 h`, `-48 h`. "Expires in" says
   `Expired` when the value is 0 or less.

6. **FIXED (gossms, uncommitted; publication checked live, action by unit test
   only).** **A refresh moves the
   selected action, and a failed one loses the selected publication** (gossms,
   test). `applyActions` finds the action again by time and message (two alike
   are told apart by their place from the oldest end); `lastPub` remembers the
   publication across an error.

## Wrong or missing information in Object Explorer and Properties

7. **FIXED (both, uncommitted; checked live).** **A login that cannot read a
   published database sees an empty Local Publications, with no reason** (both,
   live). `Readable` now also needs SELECT on the database's publication
   tables, so the "not visible (offline, or no permission)" row appears. Also
   fixed: with VIEW DEFINITION but no SELECT there, `LocalPublications` failed
   for every database (Msg 229).

8. **FIXED (both, uncommitted; checked live).** **Filters are missing** (both,
   live). gosmo's `Article` gains `FilterProcedure`/`FilterObjectID` and
   `JoinFilters`; the Articles, Filter Rows and Details views show them. A
   procedure the login may not see still counts as a filter; a logical record
   alone does not.

9. **FIXED (gossms, uncommitted; checked live).** **A subscription with a
   shared agent has no publication name** (both, live). A push subscription to
   a publication with `independent_agent = false` is stored with an empty name
   (a pull one keeps its own); the tree label, Details and Properties show
   "(all publications using the shared agent)" through `subscribedPublication`.
   The empty name stays the lookup key.

10. **FIXED (both, uncommitted; checked live).** **A merge pull subscription
    shows Agent job "(none)"** (gosmo, live). `LocalSubscription.AgentJob` is
    now filled for merge too, through `MSsubscription_properties.job_step_uid`
    and msdb's `sysjobsteps`. Where msdb is not readable, or for push, it stays
    empty and `subscriptionAgentJob` says "not recorded", in Properties and
    Details, instead of "(none)".

11. **FIXED (gossms, uncommitted; checked live).** **An anonymous subscription
    says its agent runs at the Distributor (push)** (gossms, live). "Agent runs
    at" now reads `Subscriber (anonymous subscription)`, transactional and merge.

12. **FIXED (gosmo, uncommitted; checked live).** **A synonym article shows as
    "type 160"** (gosmo, live). `articleTypeNames` now has 160, as the merge map
    did, and 96, `aggregate schema only` (measured; merge refuses aggregates).
    `TestLiveReplicationArticleFilters` covers the synonym in both kinds.

## Order of work

1. gosmo, small: done (1, 10, 12).
2. gosmo, monitor: done (2, 3, 4).
3. gossms, small: done (5, 6, 9, 11).
4. Both: done (7, 8).

## Verification

- A unit test per item that fails before the fix. 3, 5, 6, 9 and 11 fit the
  existing fakes in `replication_monitor_panel_test.go` and
  `replication_props_page_test.go`.
- Extend gosmo `testdata/replication/setup.sql` and `teardown.sql` with: a merge
  publication sorting after the transactional one, with a retention in weeks;
  two publications sharing an agent; an anonymous pull subscription. (Item 8's
  filters and item 12's synonym have their own live test,
  `TestLiveReplicationArticleFilters`.)
- Two publishers: ubusql1 as distributor for itself and ubusql2.
  `sp_adddistributor` there needs `@encrypt_distributor_connection =
  'optional'` and `@trust_distributor_certificate = 'yes'`; run it on ubusql2
  only after `sp_adddistpublisher` has registered ubusql2. Then
  `TestLiveReplicationMonitorTwoPublishers` (gosmo) checks item 2.
- Drive the built binary for every changed view, then run both suites.

## Smaller, not planned

- `Agents` reports latency 0 for a Distribution or Log Reader agent that has
  reported none (`replication_monitor.go:568`): use `intp`.
- An anonymous Distribution Agent's `SubscriberDB` probably keeps the `-<id>`
  suffix gosmo strips for merge only (from the procedure's source, not run).
- `MonitorPublishers` returned nothing, without an error, to a `replmonitor`
  member. gossms does not call it.
