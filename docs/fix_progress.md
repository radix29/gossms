# Fix progress

Log of the duplication and simplification loop started 2026-12-24 over gossms,
gosmo, tuikit and gokit. Commits are local, on `fix/duplicate_simplification`;
nothing is pushed.

## Fixed

| # | Repo | Issue | Fix | Verified |
|---|---|---|---|---|
| 1 | gosmo | 51 list reads repeated the same query-and-scan closure; the test that keeps writes out of the retrying reads did not look at `readByName` | One `readAll` helper; the test covers `readByName` and `readAll` | Suite; the test fails when a DELETE is put in a `readAll` |
| 2 | gosmo | About 35 row loops hand-wrote query error, close, scan error and `rows.Err` | `readRows`, `eachRow`, `collectRows` | Suite |
| 3 | gosmo | Ten row scans returned `v, scan(&v.X)`: Go does not say whether `v` is read before or after the scan, so a compiler change could return empty rows | Scan first, then return | Suite |
| 4 | gosmo | Two copies of the ON/OFF helper and nine more by hand; CLR DDL triggers, replica roles and symmetric key encryption each written twice | One of each | Suite |
| 5 | gosmo | About 50 single-row reads wrapped `row.Scan` in a closure | `Database.queryRowScan`, as `Server` had | Suite |
| 6 | gosmo | 50 loops only mapped one slice to another; the permission-name lists, SQL error number tests, columnstore order, mapped key name, NULL literal and wall clock helpers were each written two to five times | `mapSlice`, `quoteNames`, `anySlice`, `sortedNames`, `hasErrorNumber`; one copy of each other helper | Suite, live |
| 7 | gossms | About 380 such mapping loops, five "index in a list or a default" loops, 67 "if empty, use this" blocks | New `internal/slicex` (`Map`, `IndexOr`); `cmp.Or` | Suite, live, old and new command line compared |
| 8 | gossms | Pairs of identical helpers: role type, audit name, key provider, session fields, owner text, dotted name, plan lookup, Securables page, nullable text | One of each | Suite, live |

## Live results

Run on SQL Server 2016, 2017 and 2025, on throwaway objects.

- **gosmo** (rows 1 to 6): the live suite passes 311, 313 and 328 tests. Three
  tests failed, none because of these changes:
  - `TestLiveApplyPermissionEveryClassAndName` on 2016 and 2017: also fails on
    the old build. `UNMASK` on a schema is a syntax error there.
  - `TestLiveWrongValuesAgentJob` on 2017: also fails on the old build. SQL
    Server Agent is stopped on that instance.
  - `TestLivePolicyManagementReads` on 2017 and 2025: its cleanup could not drop
    a login that was still connected. Passes when run again.
- **gossms** (rows 7 and 8): the live tests pass, with none failing. Old and new
  builds give the same JSON for the read-only commands, apart from times and
  counters that move by themselves.

## Decisions taken

- **D1: live tests.** You asked for everything changed to be tested on a live
  server, so each batch is, and rows 1 to 5 were run after their commits.
- **D2: commits.** `CLAUDE.md` says only you commit; you asked for commits in
  this loop, so they are made locally and not pushed.
- **D3: `cmp.Or`.** Used only where the fallback is a constant or a plain field:
  it always evaluates the fallback, which the `if` it replaces did not.
- **D4: loops over unnamed struct types stay loops.** As a function argument the
  type would have to be spelled out again.

## Found, not fixed

- `UNMASK` on a schema needs SQL Server 2022.
  Whether gosmo should refuse it by version, or leave it to the server's error,
  is your call.

## Lines changed

Lines changed since the loop started, this file left out. Updated before each commit, and includes it.

| Repo | Added | Removed | Net |
|---|---:|---:|---:|
| gossms | 783 | 1449 | -666 |
| gosmo | 695 | 1496 | -801 |
| tuikit | 0 | 0 | +0 |
| gokit | 0 | 0 | +0 |
| **Total** | 1478 | 2945 | -1467 |
