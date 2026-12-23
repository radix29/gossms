# Catch up gossms with pgms, pgmo and tuikit (2026-12-23)

Compared: pgms `8eecf85`, pgmo `02787a4`, tuikit `6314638`, gossms `66cb993`. Most valuable first.

- **C1** **Refuse a truncated `.jsonl` in `data import`** (pgms plan W72, not fixed there yet)
  - Reproduced in the file reader: a file whose `_summary` says `truncated: true`, status `error`, loads without an error, and a cut cell loads as `abc…[+1,234 chars]`.
  - `query run -o jsonl` keeps 200 rows by default, so with `--truncate-first` most of a table can be lost.
  - Refuse with exit 2, naming the line, before the TRUNCATE is sent; warn when there is no `_summary`. Update `docs/cli.md`.
- **C2** **Format Document must not touch sqlcmd lines** (pgms `950aa9a`)
  - Reproduced: `:r c:\in\select from.sql` is split over three lines and re-cased; `!!dir from where` is re-cased. The guard passes both.
  - Stop at a line starting with `:word` or `!!` and say where, as pgms does for psql. `::` (`SCHEMA::dbo`) is not one.
- **C3** **IntelliSense inside DDL** (pgms `6ca4cba`)
  - Reproduced: `DROP COLUMN`, `ALTER COLUMN`, `FOREIGN KEY (` and `REFERENCES t (` offer tables, not columns; `CREATE INDEX … ON` and its column list offer functions.
  - Offer the table's columns or constraints there, tables only after `ON` and `REFERENCES`, and nothing where the kind is unknown.
- **C4** **IntelliSense for `SET` options** (pgms `b8a5e9b`)
  - Reproduced: `SET ` and `ALTER DATABASE x SET ` offer tables; `SET NO` offers nothing.
  - Offer session options with their values, isolation levels, and database options by server version.
- **C5** **`job set` and `job delete` on the command line** (pgms `f5257c7`)
  - gossms can only read, start and stop jobs; gosmo already has `SetEnabled`, `Rename` and `Drop`. Class `admin`, with `--dry-run`. `job create` waits: Agent jobs need steps and schedules.
- **C6** **Left from the 2026-12-22 catch-up, still missing:** upgrade command for Homebrew and APT in Check for Updates; first item highlighted when a key opens the Object Explorer menu; `ReserveField` for the log viewer's filter.
- **C7** **Fix the red test:** `TestNoDanglingDocReference` fails because `docs/bug-fix-plan.md` lines 5 and 21 name gosmo's open-threads file by a path that does not exist here.

**Already here:** tuikit's pairs, underlining, tab handling, default-No confirmations and wrapped sheet messages; star expansion, join conditions, blocking-cycle handling. The grid scroll reset is item 6 of `docs/bug-fix-plan.md`.
**Left out:** PostgreSQL-only work (topology, PL/pgSQL, COPY, pg_dump, pgmo's scripter and role fixes).
**Release note:** gossms calls gokit's `fileutil.ReadFile`, which is not in v0.0.3; gokit needs a tag first.

**Checks:** a failing test first for C1–C4, then the full suite, vet, staticcheck and deadcode; drive the binary, and run C1 and C5 on the live server.
**Your call:** strike any of C6 you dropped on purpose. Order: C7, C1, C2, C3, C4, C5, C6.
