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

## Decisions taken

- **D1: no live SQL Server.** The gosmo changes keep every statement's text, so
  the offline suites, which compare it, are the check.
- **D2: commits.** `CLAUDE.md` says only you commit; you asked for commits in
  this loop, so they are made locally and not pushed.
