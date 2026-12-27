# Implementation plan: five features

Items 1, 2, 3, 7 and 10 of `docs/feature-suggestions.md`. Written 2026-12-26;
A, B, D and E are built (2026-12-27); C is cancelled. Names of new files, functions and keys are proposals.

## Order

| Phase | Item | Size | Library work |
|---|---|---|---|
| A | 1. Open-transaction state | S | none |
| B | 10. Destructive-statement warning | S | none |
| C | 3. Query history and session restore | cancelled | |
| D | 2. Object search | M | gosmo |
| E | 7. Generate Scripts: selection and data | L | gosmo |

Each phase ships on its own. A and B touch the same run path, so do them
first and together. D and E need untagged gosmo (`dev-with-local-gosmo`).

Every phase ends with: `gofmt`, `go vet`, `staticcheck`, `deadcode -test`,
package tests (`-race` where goroutines are crossed), a drive of the built
binary (`docs/testing.md`), and F1 help for new keys or menu items.

## A. Open-transaction state (built)

`QueryPanel.tranCount` and `tranUnknown` are already kept
(`noteSessionState`); only the close, reconnect and quit prompts read them.

1. **Header:** add a highlighted segment to the connection row
   (`query_panel_draw.go`): `TRAN 1`, or `TRAN ?` when unknown. It must survive
   narrow widths ahead of the server name, and must not move the database
   picker's hit region without updating it.
2. **Tab drop-down:** add the same mark to `ListTitle`.
3. **Menu:** Query > Commit Transaction and Rollback Transaction, enabled when
   `hasOpenTransaction()` and nothing is running.
4. **Run:** reuse `endTransactions(commit, then)`, which already holds the run
   latch and handles a failed commit and a lost session. Rollback asks first,
   default No. With `tranUnknown`, call `recheckTransactions` before acting.
5. **After a run:** when the count goes from 0 to above 0, say so once in the
   status bar.

Tests: header text for 0, n and unknown; menu enablement; a live
`BEGIN TRAN` → commit and → rollback; nested `BEGIN TRAN`.

Left out: the doomed state (`XACT_STATE() = -1`), which needs another column in
`stateQuery`; add it only if wanted.

## B. Destructive-statement warning (built)

`internal/cli/safety.Classify` already splits and classifies a script with
gossms's own lexer. It does not report a missing `WHERE`.

1. **Detector** in `safety`: a `Destructive(script string)` returning line, verb
   and object for:
   - `UPDATE` or `DELETE` with no `WHERE` and no join condition on its target;
   - `TRUNCATE TABLE`, `DROP TABLE`, `DROP DATABASE`.
2. **Exempt:** temp tables, table variables, and module bodies
   (`CREATE PROCEDURE …` is one statement already).
3. **Do not change** `Classify`'s results: the command line depends on them.
4. **Hook:** in `runQuery`, before the results-file prompt and `startRun`.
   Estimated plans execute nothing and are not asked.
5. **Dialog:** default No; lists up to a few statements with line numbers,
   plus server and database. After Yes, re-check `connected()` and
   `executing`, and run the text captured before the dialog.
6. **Option:** Tools > Options > Query Editor, "Confirm destructive
   statements", **off by default**.

`ARCHITECTURE.md`: record that `tui` may import `cli/safety` (the reverse stays
forbidden), or move the package out of `cli` if that reads better.

Tests: a table covering subquery `WHERE` only, CTE + `DELETE`,
`WHERE CURRENT OF`, `UPDATE … FROM … JOIN`, keywords in comments and literals,
`GO` batches, `IF … DELETE`. Dynamic SQL is not seen; say so in the help.

## C. Query history and session restore (cancelled)

Cancelled by the author on 2026-12-27. Do not build it; the design is kept
for the record.

### History

1. **Store:** `history.jsonl` in `config.ConfigDir()`, mode 0600, appended
   under a lock and rotated by size, as the command line's audit log is.
2. **Record:** time, server, database, login, text, elapsed, rows, status
   (ok, error, cancelled), first error. Cap one entry's text (say 64 KB).
3. **Secrets:** do not store the text of a batch containing password or secret
   clauses (`PASSWORD =`, `SECRET =`, `IDENTITY_VALUE`, `KEY_SOURCE`, the
   password procedures). Detect with the lexer; store a placeholder.
4. **Hook:** the completion closure in `startRun`; write off the UI goroutine.
5. **UI:** Query > History: a filter box, a grid (time, server, database,
   status, first line), a preview, and Open in new window, Insert, Copy,
   Delete, Clear all. It never executes.
6. **Option:** history on/off, **off by default**, and size. While off,
   nothing is written; Query > History says how to turn it on. Update
   `docs/privacy.md`.

### Session restore

An option in Tools > Options, **off by default**. While off, nothing below is
written or restored, and the existing crash recovery works as today.

1. **Store:** tab order, active tab, per tab: title, file path, unsaved text,
   cursor, language, database and a reference to the saved connection. No
   passwords.
2. **Write:** atomically, on quit and on a timer while something changed
   (about every 10 s). With the option on, this also covers power loss, which
   today's `EmergencySave` cannot.
3. **Several instances:** each writes its own file and touches it as a
   heartbeat. At start, adopt the newest file whose heartbeat is stale; leave
   live ones alone. No process checks, so no `GOOS` code.
4. **Restore:** panels open disconnected. The first Execute opens Connect
   pre-filled, as `runRefused` does today. Never connect or prompt at start.
5. **Files:** a clean file-backed tab reloads from disk. A dirty one keeps its
   text and its `fileStamp`, so Save still detects an outside change.
6. **Interplay:** `recovered/` stays as the last-resort path. `gossms x.sql`
   restores the session and then opens `x.sql`.

Tests: round trip; two instances; a corrupt or newer-format file is ignored and
kept; a missing source file; secret batches never reach disk.

## D. Object search (built)

`gossms object search` uses gosmo's `Search`, `SearchColumns` and
`SearchDefinitions`. `Search` covers tables, views, procedures, functions and
triggers only.

1. **gosmo:** add a search that also returns synonyms, sequences, types, CLR
   modules and, for a trigger, its parent table. A new method, so `Search` and
   the command line's output are unchanged. It needs a row limit.
2. **Dialog** (View > Search Objects, `Ctrl+P`; confirm with Key Diagnostics
   that terminals deliver it): text box, scope (this database or
   all), Name / Column / Definition, result grid.
3. **Running:** debounce name searches; Definition runs only on Enter. Use
   `latest` so a newer search supersedes an older one, and `postAndWake` to
   deliver. All databases: online and accessible ones, a few at a time,
   cancellable, with per-database failures listed.
4. **Go to node:** chain `ObjectExplorer.drillInto` from Databases to database,
   folder, (schema group), object. Handle system folders, Group by Schema,
   triggers under their table, and a folder filter that hides the target (say
   so and offer to clear it).
5. **Other actions:** Script as ALTER/CREATE and Select Top 1000 from a result.

Out of the first version: server objects (logins, jobs) and menu commands. The
dialog should not preclude becoming the command palette later.

Tests: every result kind reaches its node (table-driven); case-sensitive
collation; a login with limited visibility; a database of thousands of objects.

## E. Generate Scripts with selection and data (built)

Built as gosmo's `ListDatabaseObjects`, `ObjectScriptOptions.Select`,
`WriteTableData` and `WriteDatabaseObjectsWithData`, under
`scripting.WriteDatabase` and `generate_scripts_*.go`. What differs from the
text below: `docs/decisions.md` § Command-line plans, scripting
and data (Generate Scripts).

### E1. Object selection

1. **gosmo:** a method listing the objects `ScriptDatabaseObjectList` would
   script, without scripting them; and an `ObjectScriptOptions` selector.
   Unselected objects still take part in ordering, as excluded `Kinds` do.
2. **Warn** when a selected object depends on an unselected one.
3. **Dialog:** a second page with a checklist by kind, filter box, and select
   all or none. Default stays "everything", so today's behaviour is one press.

### E2. Table data

1. **gosmo:** a streaming data scripter writing to an `io.Writer`: multi-row
   `INSERT` (at most 1,000 rows each), `GO` between batches, and
   `SET IDENTITY_INSERT` where needed. Skip computed, `rowversion` and
   generated columns.
2. **Literals** must round-trip for every type: `float`/`real`, `decimal`,
   `money`, all date and time types, binary, Unicode text, `xml`, CLR types,
   `sql_variant`, NULL.
3. **Order:** with schema, data goes after tables and before foreign keys and
   triggers. Data alone sorts by foreign key; a cycle gets `NOCHECK` and
   `CHECK` with a warning, and triggers are called out.
4. **Special tables:** temporal history, memory-optimized, graph and ledger
   tables: script what replays, and name what was left out.
5. **Dialog:** Content = Schema / Data / Both. With data, default the output to
   File, choose the path before the run, write through an atomic temp file, and
   keep nothing on cancel or error. A query window only under a size cap.
6. **Consistency:** tables are read one after another, so a busy database can
   give data that disagrees. Say so in the dialog; a snapshot-isolation option
   can follow.
7. **Table menu:** Script Data as INSERT, on the same scripter.

Tests: a live round trip on the oldest and newest versions (script, replay into
an empty database, compare rows and checksums) over a table holding every type.

Command line: unchanged. `docs/decisions.md` § Command-line plans, scripting
and data keeps selection and data scripting out of `script db`.

## Decided (2026-12-26, author)

1. Query history is off by default (moot: C is cancelled).
2. Session restore is off by default (moot: C is cancelled).
3. The destructive-statement warning is off by default.
4. The warning covers `DROP` as well as `UPDATE`, `DELETE` and `TRUNCATE`.
5. Object search is on `Ctrl+P`.
