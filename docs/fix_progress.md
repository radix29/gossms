# Fix progress

Log of the autonomous fix loop started 2026-12-24 over gossms, gosmo, tuikit
and gokit. Commits are local, on `fix/open_threads` in each repo; nothing is
pushed. Open work stays in `docs/open-threads.md` and in gosmo's own open-threads
file.

## Fixed

| # | Repo | Issue | Fix | Verified |
|---|---|---|---|---|
| 1 | gosmo | `ScriptDatabaseRole` left out members the login cannot see without saying so; `ScriptDatabaseSecurity` had the same gap (not listed before) | A comment counts them per role, as `ScriptServerRole` does | Unit tests; `TestLiveScriptDatabaseRoleHiddenMembers` written, **not run** (D1) |
| 2 | gossms | IntelliSense: in `FROM a JOIN b ON …, c` the item `c` was never in scope | Both FROM parsers read on after a join's comma | Unit tests, `FuzzScope` 45 s |
| 3 | gossms | Details of a log archive showed another file's size and entries after an outside log cycle | Refused when the listed file no longer has that number | Unit test |
| 4 | gossms | Plan view's statement row showed a leading `;` | Shares Plan Compare's caption (`planview.StatementCaption`) | Unit test |
| 5 | gossms | Recent Connections cut `HOST\SQL2016` and `HOST\SQL2017` to the same text | The host is cut, the instance kept | Unit test |
| 6 | gossms | `TestResultsToTextFormatsALargeSetOffTheUIGoroutine` timed out intermittently | Cause: the test helpers' 2 s deadline (1 s in `waitAndDrain`), too short on a loaded machine; now 30 s | Reproduced 147/160 failures under load, 80/80 pass after; full tui race suite clean |
| 7 | gossms | One database state change dropped its cached access answer twice, discarding the probe just started | The drop moved out of `adoptDatabaseState`; each caller does it once | Unit test; the second `DatabaseByName` read on Refresh stays open (saves one query, no wrong result) |
| 8 | gossms | Plan view: a press painted for one plan (Properties, Find, Open Source, Find arrows) ran on the plan that replaced it | Cells are named for their plan, statement and tab; statement arrows only for the plan, so two quick clicks both count | Regression test, failed first |
| 9 | gossms | Activity Monitor: the Install/Update in master cell had no identity, so a stale More item could take another tab's | Named for the procedure and the write | Unit test |
| 10 | gokit | Releasing a lock gave up if one read of its token was refused, leaving the lock until it went stale; a possible cause of the Windows lock timeouts | The read is retried like the remove | Regression test, failed first; `fileutil` three times and the full gossms suite once on win11cli, clean |
| 11 | gokit | Formatting deeply nested XML could exhaust memory: indentation grows with the square of the depth | Refused past 10000 levels, as encoding/json does | Unit test |
| 12 | gossms | Format Document's Lowercase style refused two malformed scripts: a bare `SELECT` inside a `CASE`, and `SELECT TOP WITH …` with no count | The alias rewrite ends the select list where the guard does | Both fuzz inputs and a minimal form of each kept as seeds; `FuzzFormatSQL` then ran 7 minutes (23M runs) clean |

## Decisions taken

- **D1 — no live SQL Server writes.** Live gosmo tests create logins and
  databases on the shared test server, which is for when the user is present to
  authorize it. New live tests are written and compiled, not run.
- **D2 — toolbars with fixed cells keep unnamed cells.** Query Store, Log
  Viewer, Policy, Picture and Replication build their cells once, so a position
  is always the same command and an ID would change nothing.
- **D3 — the Windows lock-timeout thread stays open.** Fix 10 is a plausible
  cause, not a proven one, and one clean run does not close an intermittent
  failure.

## Needs your decision

- Run `TestLiveScriptDatabaseRoleHiddenMembers` (gosmo, `livedb`) on a test
  instance: it creates and drops one database and one login (D1).

## Not done

The loop was stopped at the user's request, so this is not "no issues left".

- **Open threads needing something not available here**: Azure SQL, Managed
  Instance, Fabric, Synapse, a case-sensitive server, EKM, a Standard or Express
  edition, macOS signing, or an upstream driver release.
- **Open threads not reached**: the rest of `docs/open-threads.md` § Toolbar and
  menu stale-command safety, § Classic/Norton themes, § Object Explorer
  Databases, § IntelliSense in DDL.
- **Search for unlisted bugs**: gokit was read in full. In tuikit, gosmo and
  gossms only analyzers and pattern searches ran, with nothing confirmed.
  `FuzzLexer` ran 150 s clean and `FuzzLexersAgree` about 2 minutes clean;
  `FuzzFormatSQL` found fix 12; the rest were not run, except
  `FuzzScope` (fix 2).
