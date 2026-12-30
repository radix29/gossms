# Catch up gossms and gosmo with pgms and pgmo (2026-12-30)

Compared: pgms `b6cd0ff..439e361` (33 commits, no merges) and pgmo `ad8326c..8088d3a` (7), against gossms
`b0081352` and gosmo `d810830`. The command lines, menus, settings and source files of both apps were also compared
as a whole, for older gaps. IDs continue from the 2026-12-28 plan; C40 and C41 are carried over from it. Delete this
file when the last item lands. The other direction is `docs/catchup-2026-12-30.md` in pgms.

**Evidence.** *test* = shown by a throwaway test on the current tree; *code* = read, not driven: reproduce it
first; *ask the server* = depends on SQL Server behaviour not checked yet.

## Port

- **C42 Select-list aliases in ORDER BY** (pgms `36613a3`) — M
  - `SELECT Total * 2 AS dbl … ORDER BY |` offers the table's columns and functions, never `dbl`; `ORDER BY d|` offers
    only functions (*test*). After `UNION`, it offers the last branch's columns instead of the first branch's names
    (*test*).
  - Model: pgms's `sqlparse/output_names.go`, `completion_output_names.go`.
  - Do not copy its rules: T-SQL's `GROUP BY` takes no alias and there is no `DISTINCT ON`. Alias as a whole item only,
    not inside an expression, a window's `ORDER BY` or `WITHIN GROUP` (*ask the server*, 13 and 17).
- **C43 A derived table's column-alias list** — M
  - `SELECT v.| FROM (VALUES (1,2)) AS v(x, y)` offers nothing (*test*); pgms offers `x` and `y` (*test*).
  - Already in `open-threads.md` § Could be built: IntelliSense; delete that entry when this lands.
  - Model: pgms's `TableRef.ColumnAliases` and `parseAliasColumns` (`sqlparse/query.go`). Fabric's `* EXCLUDE(|)` and
    `REPLACE(… AS |)` over it come with it.

## To decide

Not started until the author says so.

| ID | Feature | Size | Recommended |
|---|---|---|---|
| C40 | **Health Report** panel and `maint health` | L | Build |
| C41 | **SSH tunnel** on the Connect dialog | L | Build |
| C46 | **Follow** in the Log File Viewer | M | Build |
| C47 | **Progress** tab in Activity Monitor | M | Build, after C40 and C41 |

- **C40**: only the shell ports; every check is new T-SQL.
  - pgms's rules carry over: a check that could not run is a result of its own, a fix opens as a script and never
    runs, a failed run never replaces a whole report, thresholds are not options.
  - First checks: missing, unused and duplicate indexes, foreign keys without one, stale statistics, last backup and
    CHECKDB, VLF count, percentage autogrowth, identity columns near their limit, disabled or untrusted constraints.
    State the DMV reset time next to usage figures.
  - gosmo first: reuse its index usage, statistics, backup history and file reads; add the rest there, not in gossms.
  - From `bfa7cfb`: say why a value cannot be read (a secondary, say), not always "missing permission".
- **C41**: gosmo's `ConnectionOptions.Dialer` is the hook. It must implement `mssql.HostDialer`, so the bastion resolves the
  name.
  - SQL Browser is UDP and cannot go through SSH: a named instance needs its port. Refuse Entra and Windows sign-in at
    first. Adds `golang.org/x/crypto/ssh`.
  - Port the current files (`internal/db/ssh.go`, `ssh_conn.go`, `config/ssh.go`, `connect_dialog_ssh.go`), not the first
    commit: `a88c279` to `69100bc` fixed hangs, host keys, password resend and tunnel identity, and `0a78bdc` added
    keep-alive.
- **C46**: pgms's Server Log appends new lines as they are written. gossms has only Refresh (*code*).
  - Poll `xp_readerrorlog` with a start time from the last entry; the time is not unique, so drop repeats.
  - A cycle from outside must stop or re-anchor it, as `Load` already refuses a moved file (`decisions.md` § Log File
    Viewer). Not for merged selections or the mail log at first. Port `followID`: a press on a stale "Follow: On" must
    not start it again.
- **C47**: `percent_complete` and the estimated end from `sys.dm_exec_requests`: backup, restore, CHECKDB, shrink,
  index reorganize, rollback. Neither gossms nor gosmo reads it (*code*). The Locks tab was declined, so this one
  is asked first.

## Already here

- Toolbar keys by command ID (`6bdad02`), destructive-statement prompt, option lists, desktop file window (`990e7b6`),
  Generate Scripts by object (`6b94ef1`, pgmo `5666fd2`): they came from gossms.
- `8d2bd27`, `442ac35`, `bba5d6c`, `06dcf5b`: the same fixes went into both.
- A name's line break in a script comment (`b856094`): `tsql.CommentSafe` covers `dataload/load.go`.
- `--param` dates read by session settings (`86cc489`): `dateLiteral` takes ISO 8601 only.
- A batch delete that meets an object already dropped (`18a46cd`): `a7cfebc2` orders the drops; there is no CASCADE.

## Not applicable

- PostgreSQL only: `5bd72cf`, `b698d5b`, `73a1635`, `c38a5cc`, `0ecf48c`, `996d4ea`, `de04c99`, `b768407`, `a150e1c`, `72dc835`,
  `824408c`, `c1b848a`, `5421189`, `c3db5d8`; Replication Topology, Notifications, What-If and Suggest Indexes, `REPACK`,
  pg_cron, Globals.
- Tests, docs and release: `1b51f2c`, `3ed992b`, `4fd93f6`, `0a78bdc` (but its keep-alive), `439e361`.
- pgmo: `383ce0f`, `bd14919`, `b052e78`, `91935a3`, `f042c1b`, `8088d3a`. **gosmo has nothing to port** unless C40, C46 or C47 is
  accepted.
- Deferred or declined by the author: import into a new table (type guessing, `176475f`) and Copy Table To; backup history
  list; Locks tab.

## Order

1. C42, C43: both change `sqlparse/query.go`, so one after the other.
2. C46, C40, C41, C47, as accepted. C40's gosmo reads come before its panel.

## Checks

- A failing test first for each; the probes above are the first cases.
- C42: run each accepted and refused form on 13 and 17 before it goes in.
- C41: a bastion in Docker (pgms's `scripts/ssh_lab.docker.yaml`), an unknown, a changed and a revoked host key.
- `go vet`, `staticcheck`, `deadcode`, the full suite once, and a drive of the built binary.
