# Fix progress

Log of the autonomous fix loop started 2026-12-24 over gossms, gosmo, tuikit
and gokit. Commits are local, on `fix/open_threads` in each repo; nothing is
pushed.

## Fixed

| # | Repo | Issue | Fix | Verified |
|---|---|---|---|---|
| 1 | tuikit | A click on the frame of an open drop-down list (Classic) closed the list and reached the widget under it | The frame belongs to the list: the press is claimed and the list stays open | Regression test, both directions, framed and frameless palettes |
| 2 | tuikit | Opening "More ▾" on a tool row whose cells had just been replaced by fewer panicked (index out of range) | Hidden cells the row no longer has are skipped; no menu when none are left | Found by a random-input harness; regression test; harness clean afterwards |
| 3 | gossms | Format Document's Lowercase style refused a script (safety check failed) with a dotted name starting `TOP.`, `ALL.` or `DISTINCT.` after SELECT | The layout no longer reads a part of a dotted name as SELECT's own keyword, as its guard already did not | Found by `FuzzFormatSQL`; both inputs kept as seeds; 7 more minutes (9.7M runs) clean |
| 4 | gossms | Extended Events viewer: a filter `= nan` passed every number, and 64-bit values past 2^53 that round to one float (two `query_hash`es) were filtered and grouped as equal | NaN is text; such integers compare by their exact digits, in the filter and the groups alike | Unit test over both, filter and group key agreeing |
| 5 | gossms | Classic highlighter: a `DBCC` command name or a `sys.` object on the next line lost its colour (open thread) | The walk is part of the cached line state, so it crosses line breaks, blank lines and comments | Test fails with the old highlighter |

## Decisions taken

- **D1: no live SQL Server.** Nothing here ran against a server.
- **D2: threads read and left as they are**, no wrong behavior found:
  the toolbar items (cells replaced in place already carry an ID; the rest are
  always the same command), the Messages gutter set while drawing, the second
  `DatabaseByName` read, `isDBCC` and `orColor`.
- **D3: the `TestReviewGenericChildTransientRecovery/16` thread stays open.** It
  passed 360 runs under the race detector, six at a time, so there is no cause
  to fix.

## Needs your decision

- **`docs/open-threads.md` has your uncommitted rewrite, so it was not edited.**
  Two Classic/Norton items are fixed and can go: the click on the drop-down
  frame, and `DBCC`/`sys.` across a line break (its other half, one run per
  punctuation token, stays).
- Norton drop-down lists have no frame: a look to choose, not a defect.
- RECOVERING is not retried until reselect or refresh: polling would add reads.
- From the previous log: run `TestLiveScriptDatabaseRoleHiddenMembers` (gosmo,
  `livedb`); it creates and drops one database and one login.

## Searched, nothing more found

- Full suites, vet and staticcheck in all four repos at the start, and the race
  suites after fix 4; suites and linters again in tuikit and gossms at the end.
- All 21 fuzz targets, plus temporary ones for event, deadlock and policy XML,
  showplan, configuration and cell parsing.
- Random keys and mouse on tuikit's widgets, on the app and on 16 panel setups,
  and every Object Explorer node type and context-menu item against a fake
  server. The race-detector runs reached their time limit without a finding.
- gokit read in full; parts of gosmo, tuikit and gossms.

## Not covered

This is not proof that no bugs are left. The fake server returns made-up rows, so
wrong T-SQL or wrong figures would not show. The app crawl reached about a third
of `internal/tui` and gosmo by statement. Open threads that need Azure, Fabric,
Synapse, a cluster or another edition, and IntelliSense in DDL (feature-sized),
were not worked on.
