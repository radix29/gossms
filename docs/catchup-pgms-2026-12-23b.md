# Catch up gossms and gosmo with pgms and pgmo (2026-12-23, second pass)

Compared: gossms `bb5e423`, gosmo `e4651f1`, pgms `96aa04a`, pgmo `5984b3f`,
tuikit `7118a28`. The first pass today compared pgms `8eecf85` and pgmo
`02787a4`; its items C1–C6 are in the tree and C7's test passes. This pass
covers what both gained since (19 pgms and 8 pgmo commits), plus pgms's notes
addressed to gossms. The other direction is the plan in pgms.

## To do, most valuable first

- **D1** [gosmo] **Done** (gosmo working tree): `sqlText` in `quoting.go`, used by both builders; checked live through gosmo and through New Index.
- **D2** [release] **Pass `--multiversion` to `dpkg-scanpackages`** (`release.yml:488`)
  - The comment above it promises every version; without the flag the index lists only the newest, so `apt-get install gossms=<old>` fails.
  - pgms passes it and shares the APT repository, so each gossms release would also drop older pgms versions.
  - Test: run the scan on a pool with two versions and expect both. Do it before the next tag.
- **D3** [gossms] **Activity Monitor: a pinned readout is not drawn in a short panel** (pgms `bb28269`)
  - Reproduced at 60x10: the box needs 7 rows, the view has 5, so the click shows nothing and the next one only dismisses it.
  - Fix: in `drawTooltip`, use `Pin.DrawFitted` only when `charts.ReadoutSize` exceeds the view. Used always, it moves boxes that fit. Fabric tabs already use it.
  - Test: port `TestActivityMonitorReadoutFitsASmallPanel`.
- **D4** [gossms] **Guard the completion parsers at every word** (pgms `5293fd0`)
  - No bug here: `DDLAt` and `SettingAt` survived 11 statements cut at every word. pgms panicked on the same code shape, on the UI goroutine.
  - Port `TestStatementsReadAtEveryWord` with T-SQL statements, PIVOT and APPLY included.
- **D5** [docs] **Close a stale thread**: `docs/open-threads.md` § CLI and catalog fixture failures. `internal/cli/...` and the three named `internal/tui` tests pass at `bb5e423`.

## Already here

Refusing a truncated `.jsonl`, sqlcmd lines in Format Document, DDL and `SET`
completion, `job set` / `job delete`, the upgrade command by install channel,
default-No deletes, F5 in Details, the fitted Details readout, `core.BoxArms`
connectors and unknown table names. tuikit's column-scroll fix is live through
`replace`.

## Not applicable

- pg_cron runs, COPY and psql handling, `pg_dump` switches, utility statements in EXPLAIN, partition MAINTAIN, Replication Topology, `jsonb` domains.
- Reloading a folder after an owner or grant change (pgms `f4353f2`): pgms gates menus on the owner and grants stored in each node; gossms asks the server for effective permissions.
- pgmo's COPY and database-pool fixes, checked in gosmo by reading: `BulkColumn.Converter` unwraps pointers and `Valuer`s first and refuses fractions; pools open under the lock and close outside it.
- `job create`: still waiting, since an Agent job needs steps and schedules.

## Order and checks

1. D2 before the next release. D3, D4 and D5 are independent.
2. For D3 write the failing test first.
3. Close with the full suites of gosmo and gossms, vet, staticcheck and deadcode. Drive the monitor at 60x10.
4. Delete this file when all are done.
