# Catch up gossms and gosmo with pgms and pgmo (2026-12-28)

Compared: pgms `03da7f9..b6cd0ff` and pgmo `0f3a31c..ad8326c`, against gossms `f842eab4` and gosmo
`4366e2c`. C28 to C39 are done. IDs continue from the 2026-12-26 plan (C20 to C27, closed). Delete this
file when the last item lands. The other direction is the plan `catchup-2026-12-28` in pgms's `docs/`.

**Evidence.** *test* = shown by a throwaway test on the current tree; *code* = read, not driven: reproduce it
first; *ask the server* = depends on SQL Server behaviour not checked yet.

## Features worth porting

pgms built these since the last review; gossms has neither. Not decided (§ To decide).

| ID | Feature | Size | What is already here |
|---|---|---|---|
| C40 | **Health Report** panel and `maint health` | L | Only the shell ports; every check is new T-SQL |
| C41 | **SSH tunnel** on the Connect dialog | L | gosmo's `ConnectionOptions.Dialer` |

Notes for the larger ones:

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

## Checks

- `go vet`, `staticcheck`, `deadcode`, the full suite once, and a drive of the built binary.
