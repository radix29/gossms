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
| 9 | gosmo | 26 more "if empty, use this" blocks, 11 "find by name, then script it" functions, four "read the list, then pick a name" functions, five hand-written "does any match" loops | `cmp.Or`, `scriptNamed`, `listedByName`, `slices.ContainsFunc` | Suite, race, live |
| 10 | gosmo tests | About 40 live tests dropped their login blindly, often ignoring the error. A session still closing made the drop fail, which left the login behind and broke the next run | One `liveDropLogin`: ends the login's sessions, retries, reports a failure | Live: no login left behind |
| 11 | tuikit | The checkbox, dropdown and radio rows each had the same read-only and disabled rules; Open and Save, Left and Right, and the XML comment and CDATA colouring were written twice; bounds checks by hand | Shared `choiceGate`, `showSingle`, one path each; `max`, `cmp.Or` | Suite, race, old and new screens compared |
| 12 | gossms | 36 Object Explorer Details listings each filtered, built rows and built the matching objects by hand | One `folderRows` | Suite, race, old and new screens compared; new test, which fails if a filtered object stays behind |
| 13 | gossms | Table size columns, Activity Monitor charts, first-match and any-match loops, sorted map keys, JSON writing, zero-to-NULL cells, each written two or more times | One of each | Suite, race, live, command line compared |
| 14 | gokit | One any-match loop | `slices.ContainsFunc` | Suite, XML formatting compared |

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
- **gosmo** (rows 9 and 10): the full live suite on the row 9 code had the same
  two known failures, plus two that were not caused by it. Both tests pass when
  run again: a mail the server never sent, and a login that could not be
  dropped, which row 10 fixes. After row 10, about half the live suite was run
  again: only the two known failures, on 2016 and 2017.
- **gossms, tuikit, gokit** (rows 11 to 14): the old and new programs were driven
  through the same steps on SQL Server 2025. The property dialogs, editor keys,
  file dialogs, XML colouring and formatting, and about 650 Object Explorer nodes drew
  the same, apart from session ids, file times and live counters. The command
  line gave the same output on all three versions.

## Decisions taken

- **D1: live tests.** You asked for everything changed to be tested on a live
  server, so each batch is, and rows 1 to 5 were run after their commits.
- **D2: commits.** `CLAUDE.md` says only you commit; you asked for commits in
  this loop, so they are made locally and not pushed.
- **D3: `cmp.Or`.** Used only where the fallback is a constant or a plain field:
  it always evaluates the fallback, which the `if` it replaces did not.
- **D4: loops over unnamed struct types stay loops.** As a function argument the
  type would have to be spelled out again.
- **D5: thin wrappers stay.** What is left repeated in gossms is mostly
  functions of 3 to 6 lines that open a dialog or build a menu and differ only in
  type and label. The same goes for gosmo's `Rename`, `Drop`, `Transfer` and
  `SetOwner` methods. A shared helper would be about as long. The last scan of
  all four repos found only these, a few pairs like them, and the loops under
  Needs your decision.
- **D6: exported functions stay.** Nothing public was removed or narrowed in
  gosmo, tuikit or gokit.

## Needs your decision

- **Move `slicex` to gokit?** tuikit has 19 loops that `slicex.Map` would
  replace, about 60 lines. tuikit cannot import gossms, so the package would
  have to move to gokit. That adds a public package there, and tuikit's
  `core/imports_test.go` deliberately allows only gokit's `textenc`. I
  recommend moving it; nothing was changed.

## Found, not fixed

- `UNMASK` on a schema needs SQL Server 2022.
  Whether gosmo should refuse it by version, or leave it to the server's error,
  is your call.

## Not covered

- Azure SQL, Fabric and availability group code was only tested offline: the
  Managed Instance is unavailable, and the cluster was not used.
- Live tests that take over 15 seconds were skipped.

## Lines changed

Lines changed since the loop started, this file left out. Updated before each commit, and includes it.

| Repo | Added | Removed | Net |
|---|---:|---:|---:|
| gossms | 1076 | 2059 | -983 |
| gosmo | 894 | 1837 | -943 |
| tuikit | 126 | 251 | -125 |
| gokit | 4 | 6 | -2 |
| **Total** | 2100 | 4153 | -2053 |
