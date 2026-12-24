# Catch up gossms and gosmo with pgms and pgmo (2026-12-24)

Compared: gossms `e7521ad`, gosmo `ad1b968`, pgms `cef4f62`, pgmo `c13e954`,
tuikit `399d209`. The last pass (2026-12-23, second) read pgms to `96aa04a` and
pgmo to `5984b3f`; this one covers what both gained since, and compares the
command lines and F1 help. The other direction is the plan in pgms.

## To do, most valuable first

- **E1** (done) [gossms] **Completion offers columns after a comma that follows a JOIN's ON** (pgms `97b7914`)
  - Reproduced: for `SELECT * FROM a JOIN b ON a.x = b.x, ` `sqlparse.CurrentClause` answers `ClauseColumn`; for `FROM a, ` it answers `ClauseTable`. Tables should be offered in both.
  - Fix in `internal/tui/sqlparse/scope.go`: from a JOIN's ON to the end of the FROM clause, a comma at depth 0 starts the next FROM item. Only after a JOIN, so the ON of a MERGE, an index or a trigger keeps its meaning.
  - Leave out pgms's `USING` and `[ ]` handling: T-SQL has no join `USING` or arrays, and brackets are quoted names here.
  - Test: port the cases pgms added to `scope_test.go`, plus the columns of the ON itself, a `WHERE` after the comma, and a MERGE.
- **E2** (done) [gossms] **Two instances on one host look the same in the tab drop-down and the connection header**
  - Found while planning the port of `983324c`; pgms already keeps the port in its header (`a6e6d12`, `headerName`).
  - Reproduced: in the list (14 columns) `win10cli\SQL2016` and `win10cli\SQL2017` are both `win10cli\SQ...`. In the header (20 columns) `sqlprod01.corp.example.com,1433` and `,1434` are both `sqlprod01.corp.ex...`.
  - Fix in `internal/tui/query_panel_draw.go`: cut the host and keep the `\INSTANCE` or `,port` end. Cut the tail too only when it alone passes the limit. A profile name is cut as today. The Connect dialog's port, kept in `Opts.Port`, was missing altogether; it is shown now.
  - Test: the four names above stay distinct at both limits, and none is wider than its limit.
- **E3** [gossms] **Folder filters do not follow a rename, and outlive a drop** (pgms `21a70d0`)
  - By reading, not reproduced: `savedFilters` is keyed by database name and only `rememberFilter` writes it. After a rename the filters are lost; a new database with a dropped one's name opens filtered.
  - Fix: port `renameDatabaseFilters`; call it from `runRename` on success and from `runDeletes` for the objects that were dropped.
  - gossms's key also holds schema, table and resource pool, so do the same for a table's Triggers folder (Rename, Move to Schema, Delete) and a pool's Workload Groups. Compare database names as the server does, not byte for byte.
  - Test first: port `TestDatabaseRenameAndDropFollowTheFilters`, then a table and a pool case.

## Already here

- pgms `7fdff73` and `0177af9` came from gossms (`3fc8ac5`, `4add97b`); W87 to W93 too.
- money sorts by value (`b2819b8`). The XEvent feed's Start/Stop cell has an ID and is relabelled when the feed ends (`3f3fe62`).
- Activity Monitor's Sample names its bars in a legend, so nothing is cut (`2e6dcf2`).
- gosmo scripts a key's fill factor, pad index and data space, and a database's permissions with `IncludePermissions` (pgmo `b7eeadb`, `cb4ff4c`).

## Not applicable

- A LIMIT read as a bad estimate (`af43935`): `EstimateRows` below a TOP already carries the row goal.
- An invalid index after a failed concurrent build (`9acd7ad`): New Index offers no resumable build.
- `pg_dump` password files and command line, user mappings, CLUSTER, autovacuum signalling, `pg_reload_conf`, SASLprep, typed tables, identity sequences, dummy views, default privileges.
- Command line, pgms only: `maint vacuum`, `maint backup-globals`. `job create` still waits, since an Agent job needs steps and schedules.

## Order and checks

1. E1, E2 and E3 are independent. Write each failing test first.
2. gosmo and tuikit need no change.
3. Close with the full suite, vet, staticcheck and deadcode. Drive the binary: E1 in the editor, E2 with the two win10cli instances open, E3 on a throwaway database.
4. Delete this file when all are done.
