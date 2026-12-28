# Catch up gossms and gosmo with pgms and pgmo (2026-12-28)

Compared: pgms `03da7f9..b6cd0ff` and pgmo `0f3a31c..ad8326c`, against gossms `f842eab4` and gosmo
`4366e2c`. C28 to C31 (completion scopes) are done. IDs continue from the 2026-12-26 plan (C20 to C27, closed). Delete this
file when the last item lands. The other direction is the plan `catchup-2026-12-28` in pgms's `docs/`.

**Evidence.** *test* = shown by a throwaway test on the current tree; *code* = read, not driven: reproduce it
first; *ask the server* = depends on SQL Server behaviour not checked yet.

## Bugs

- **C32 A COMMIT whose answer was lost is called rolled back** (*code*; pgms `eddd43c`)
  - `endTransactionsFailed` (`query_panel_exec.go:268`) and the command line's `endTransaction` (`cmd/query.go`)
    both say the server rolled back. It may have committed before the connection broke.
  - Port `ErrCommitUnknown`: the window says to check the data; the CLI answers `transaction: unknown`
    (new value: `docs/cli.md`). `sessionLostMessage` should say the running statement may have finished.
  - A failed `confirmCommitted` read on a lost session is the same case.
- **C33 The owner is changed before the rest of the page** (*code*, *ask the server*; pgms `6d44e92`)
  - Database Properties sets the owner, then the recovery model (`database_props.go:211`). A role sets the owner, then
    renames (`role_general_page.go:128`). A login whose rights came from ownership may lose the second write.
  - Check pages too: General runs before Permissions. But a new owner can drop explicit permissions, so moving the
    owner last may undo grants just made: settle the order on 2016 and 2025 before changing any.
- **C34 Versions sort as text in Details** (*code*, small; pgms `1a1596e`)
  - Cryptographic Providers' Version puts `1.10` before `1.5`. Set `GridData.Compare`; pgms's `compareVersionText` ports as is.

## Features worth porting

pgms built these since the last review; gossms has none of them. C35 to C39 are accepted (the author,
2026-12-28); C40 and C41 are not decided (§ To decide).

| ID | Feature | Size | What is already here |
|---|---|---|---|
| C35 | **Copy As** on the results grid: INSERT, `IN (…)` list, Markdown | S | The runs are recorded; port `query_panel_copy_as.go` |
| C36 | **Filter** on Activity Monitor's Sessions and Block tabs (`/`, `column:term`) | S | Sorting works; port `activity_monitor_filter.go` |
| C37 | **Object search extras**: a definition hit opens at the match; Properties on a hit | S | Search Objects has Go To, Script, Top 1000 |
| C38 | **Import Data** and **Export Data** from Object Explorer | M | `data import` and `data export` do the loading |
| C39 | **Deadlock viewer**: who waited for which lock, held by whom, running what | M | gosmo's `DecodeDeadlockReport`, `monitor deadlocks` |
| C40 | **Health Report** panel and `maint health` | L | Only the shell ports; every check is new T-SQL |
| C41 | **SSH tunnel** on the Connect dialog | L | gosmo's `ConnectionOptions.Dialer` |

Notes for the larger ones:

- **C35**: `N'…'` for Unicode, `0x…` for binary, and at most 1,000 rows per `VALUES`. gosmo's data literals
  (`scripter_data_literals.go`) already know each type; use them rather than a second set.
- **C38**: move the CLI's file reader and column plan to a headless package, as pgms's `internal/dataload`, so the
  dialog and `data import` share them. **The first version loads into existing tables only** (the author, 2026-12-28): no
  type guessing. The encoding is never guessed, as in pgms. Import into a new table and pgms's Copy Table To are
  left out; record them in `docs/open-threads.md` when C38 lands.
- **C39**: a details pane for `xml_deadlock_report` events in the XEvent viewer, plus an entry point that reads
  `system_health`. Reuse `readDeadlockEvents` and `decodeDeadlocks`, moved out of `cli/cmd`.
- **C40**: pgms's rules carry over: a check that could not run is a result of its own, a fix opens as a script and
  never runs, thresholds are not options. Checks to start with: missing, unused and duplicate indexes, foreign keys
  without one, stale statistics, last backup and CHECKDB, VLF count, percentage autogrowth, identity columns near
  their limit, disabled or untrusted constraints. State the DMV reset time next to usage figures.
- **C41**: the dialer must implement `mssql.HostDialer`, so the bastion resolves the name. SQL Browser is UDP and
  cannot go through SSH: a named instance needs its port. Refuse Entra and Windows sign-in at first, as pgms
  refuses Entra. Adds `golang.org/x/crypto/ssh`. Take pgms's later fixes with it (`a88c279` to `69100bc`): host key
  handling, password resend, agent cancel, telling servers behind different bastions apart.

## Already here

- Find Object (Search Objects, all databases too), Commit and Rollback, theme on the Connect dialog.
- Completion after DDL ending in `NULL`, `DEFAULT` or `ALL` with no `;`; `VALUES` rows; `WINDOW` definitions (*test*).
- Connection failures say why in the status bar.

## Not applicable or declined

- PostgreSQL only: partitions, `REPACK`, `LISTEN`/`NOTIFY`, HypoPG's What-If and Suggest Indexes, topology,
  foreign servers, `lc_monetary`, `quote_all_identifiers`, `SQL_ASCII` exports.
- pgmo's fixes since `0f3a31c`: almost all are about scripting partitions and default privileges; none has a
  counterpart in gosmo.
- Declined by the author on 2026-12-25: backup history list, Locks tab.

## To decide

- C40 Health Report and C41 SSH tunnel: build or decline. Recommended: both, after v1.1.0. Neither is started
  until the author says so.

## Order

1. C32, then C34.
2. C33 after the server checks.
3. C35, C36, C37: small and independent.
4. C38: the headless package first, with the CLI moved onto it and its output unchanged; then Export Data, then
   Import Data.
5. C39.

## Checks

- A failing test first for C32 to C34.
- C32: a fake driver that drops the connection after COMMIT is sent, for the window and the CLI.
- C33: live on win10cli's 2016 and 2025 instances with throwaway logins and databases, dropped afterwards.
- C35: paste the copied INSERT and `IN` list back into a query window and run them, over every type.
- C38: the CLI's import and export tests pass unchanged after the move; round trip a table through both dialogs.
- C39: a real deadlock made on a throwaway database, compared with `monitor deadlocks`.
- Then `go vet`, `staticcheck`, `deadcode`, the full suite once, and a drive of the built binary.
