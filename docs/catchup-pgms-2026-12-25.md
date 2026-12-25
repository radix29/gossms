# Catch up gossms and gosmo with pgms and pgmo (2026-12-25)

Compared: pgms `6b84981` (108 commits since `8eecf85`), pgmo `732ebcc` (44 since
`02787a4`), against gossms `d02c317` and gosmo `836a0a1`. Nothing is fixed yet.
IDs continue from the 2026-12-23 plan (C1 to C7, all closed). Delete this file
when the last item lands.

**How each was confirmed:** *live* = reproduced on SQL Server 2025 with
read-only statements; *run* = seen in the built command line; *code* = read, not
driven. Reproduce a *code* item before fixing it.

## Bugs pgms fixed that gossms still has

- **C8 `data profile --top-values` fails on a column named `count`** (live; pgms `196458d`)
  - `ORDER BY COUNT_BIG(*) DESC, [count]` names the output alias twice: Msg 169, and the whole profile fails.
  - Fix in `topValuesStatement` (`internal/cli/cmd/data_profile.go:165`): order the value by position, `ORDER BY COUNT_BIG(*) DESC, 1`. That form was run live and works.
- **C9 `plan actual` accuses operators that were stopped early** (live; pgms `af43935`, `e789bc5`)
  - A merge join against two rows stopped reading its other input at row 42 of an estimated 1429. The scan, filter and aggregate below it all got `misestimate = 1`; the estimate was not shown to be wrong.
  - Fix in `misestimate` (`internal/cli/cmd/plan.go:576`): NULL when a parent may have stopped reading the node. Model: pgms `internal/explain/cut_short.go`.
  - `EXISTS` and `TOP` came out right in the two plans tried, since the optimizer applies a row goal. Do not port those cases without a failing plan.
- **C10 A negative number is taken for an option** (run; pgms `b212ee8`)
  - `server config set <name> -1` is "unknown option -1" unless it follows `--`.
  - Fix in `isOption` (`internal/cli/args/args.go:300`): a number is a value. `--` keeps working. Update the help in `server_config.go`, `docs/cli.md` and the schema golden.
- **C11 Menus keep the old rights after Properties changes a grant or an owner** (code; pgms `f4353f2`)
  - Object rights come from the cached database capabilities. Only Refresh and database state changes forget them (`ForgetDatabaseCapabilities`); an Apply does not.
  - Fix: after an Apply that ran GRANT, DENY, REVOKE or ALTER AUTHORIZATION, forget that database's answer and probe again. pgms detects it with a statement observer. No folder reload unless the node itself carries the owner.
- **C12 A list's grid row lags behind the fields below it** (code; pgms `b2a2968`, `8ea45e1`)
  - `BindGridDetail` redraws only when the selection moves, so a typed value shows late.
  - Fifteen call sites, among them job steps, database files, index columns, user mappings, extended properties and the availability group pages. Policy categories and Database Mail already follow each edit.
  - Fix with one helper like pgms `onDetailEdit` (`new_object_lists.go`). It takes over the rows' `SetOnChange`, which database files and New Statistics already use: chain those.
- **C13 The AG dashboard's cursor changes row on refresh** (code; found while reading gossms `37fc0a5`; pgms has it too, W94 there)
  - `AGDashboard.setRows` (`ag_dashboard.go:349`) goes to row 0 when the row count changes, and keeps the index, not the replica, when the order changes.
  - Fix: find the selected replica or database by name in the new rows, as the Replication Monitor now does.
- **C14 gosmo: a default ending in a `--` comment breaks CREATE TABLE** (code; pgmo `2be376a`)
  - `DEFAULT (%s)` (`table.go:541`) lets the comment swallow the closing bracket, so the server refuses the statement. Use `sqlText`, as `1fab197` did for filters.
  - The two audit predicates end their statement and need nothing.

## A check worth copying

- **C15 Compare every offered action with the server** (pgms `d47623d`, `f7a4f52`, `c91a17b`)
  - pgms ran every Delete, Rename, Move and Script As the tree offers, in transactions rolled back, as an administrator and as limited roles. It found six wrong gates.
  - gossms has live gate tests for policies only. Add a `livedb` test for tables' parts, modules, types and sequences in a throwaway database, on 2016 and 2025, as `sa` and as two limited users.
  - Leave out what cannot run in a transaction (databases, full-text). Respect `docs/decisions.md`: refusals on state that changes under an open tree are not gated.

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
2. C8, C10, C9: small, reproduced.
3. C13 with that plan's dashboard bugs (5 and 6), which touch the same file.
4. C11, C12, C14, then C15.
5. C19 on its own: it touches many files and changes no behaviour.
6. C16, the one new feature.

## Checks

- A failing test first for C8 to C14. C9 needs a saved plan with a merge join cut short.
- Drive C11, C12 and C13 in the built binary. C13 needs a disposable `CLUSTER_TYPE = NONE` group.
- Then the full suites of gossms and gosmo, `go vet`, `staticcheck` and `deadcode`.
