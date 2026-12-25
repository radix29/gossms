# Catch up gossms and gosmo with pgms and pgmo (2026-12-25)

Compared: pgms `6b84981` (108 commits since `8eecf85`), pgmo `732ebcc` (44 since
`02787a4`), against gossms `d02c317` and gosmo `836a0a1`. Done: C8 to C15.
IDs continue from the 2026-12-23 plan (C1 to C7, all closed). Delete this file
when the last item lands.

**How each was confirmed:** *live* = reproduced on SQL Server 2025 with
read-only statements; *run* = seen in the built command line; *code* = read, not
driven. Reproduce a *code* item before fixing it.

## Bugs pgms fixed that gossms still has

None left.

## Decided: slicex moves to gokit

- **C19 Move `internal/slicex` to gokit** (the author, 2026-12-25)
  - Move the package with its tests, point gossms's imports at it, and delete the copy here.
  - tuikit then replaces its 19 mapping loops. `core/imports_test.go` there allows only gokit's `textenc`, so it must allow `slicex` too.
  - pgms follows (W97 in its plan). gokit needs a new tag before any of the three is released.

## Decided: one feature from pgms (the author, 2026-12-25)

- **C16 Add `job create`** to the command line
  - One T-SQL step and an optional schedule. gosmo already has `CreateJob`, `AddStep` and `AddSchedule`.
  - Class `admin` with `--dry-run`, as `job set` and `job delete`. A failure after the job exists must say what was created.
  - Replace "There is no `job create`" in `docs/cli.md`; update the agent schema golden.
  - Test on a throwaway job: create, read back with `job show`, run, delete.
- **Declined:** a backup history list (C17) and a Locks tab (C18).

## Already here

- Tab names, tab previews, opening several files, the Connect dialog on short terminals, filters following a rename, plan view tool cells, colouring across lines: pgms took these from gossms.
- Exact money and decimal sorting, wrapped floats in bulk load, the setter guard test, blocking cycles.
- pgms's profile fix for types that do not sort: gossms picks aggregates by type.

## Not applicable

- PostgreSQL only: pgmo's scripter and pg_dump comparisons, procedure OUT arguments, partitions, sequences, operator families, SASLprep, VACUUM and REINDEX gates, USAGE on a schema, pg_cron, `search_path`, topology, password files, backup patterns, MERGE plan JSON, interval, address and WAL position sorting.
- pgms `fb95052` (a command line overriding a setting): `sp_configure` has no such layer.

## Order

1. Bugs 1 and 2 of `docs/availability-group-fix-plan.md` come before all of this: one drops a live group.
2. That plan's dashboard bugs (5 and 6).
3. C19 on its own: it touches many files and changes no behaviour.
4. C16, the one new feature.

## Checks

- The full suites of gossms and gosmo, `go vet`, `staticcheck` and `deadcode`.
