# Catch up gossms and gosmo with pgms and pgmo (2026-12-30)

Compared: pgms `b6cd0ff..439e361` (33 commits, no merges) and pgmo `ad8326c..8088d3a` (7), against gossms
`b0081352` and gosmo `d810830`. The command lines, menus, settings and source files of both apps were also compared
as a whole, for older gaps. IDs continue from the 2026-12-28 plan. Delete this
file when the last item lands. The other direction is the catch-up plan of the same date in pgms.

**Evidence.** *test* = shown by a throwaway test on the current tree; *code* = read, not driven: reproduce it
first; *ask the server* = depends on SQL Server behaviour not checked yet.

## To decide

Not started until the author says so.

| ID | Feature | Size | Recommended |
|---|---|---|---|
| C46 | **Follow** in the Log File Viewer | M | Build |
| C47 | **Progress** tab in Activity Monitor | M | Build |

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
- Tests, docs and release: `1b51f2c`, `3ed992b`, `4fd93f6`, `0a78bdc`, `439e361`.
- pgmo: `383ce0f`, `bd14919`, `b052e78`, `91935a3`, `f042c1b`, `8088d3a`. **gosmo has nothing to port** unless C46 or C47 is
  accepted.
- Deferred or declined by the author: import into a new table (type guessing, `176475f`) and Copy Table To; backup history
  list; Locks tab; Health Report (C40) and SSH tunnel (C41), `decisions.md` § Deferred scope.

## Order

C46, C47, as accepted.

## Checks

- A failing test first for each.
- `go vet`, `staticcheck`, `deadcode`, the full suite once, and a drive of the built binary.
